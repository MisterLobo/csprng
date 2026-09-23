package provision

// TKT-090: tenant-table creation wired into the shared postgres step.
// All tests are hermetic: unreachable DSNs, substituted package-var
// seams, and DB-free DDL rendering (the models_test.go no-op *sql.DB
// pattern). No live database is ever touched.

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/models"
)

const unreachableDSN = "postgres://u:p@127.0.0.1:1/db?connect_timeout=1&sslmode=disable"

// stubStepSeams replaces both halves of the postgres step with
// recorders; the returned pointer captures call order and args. Callers
// must defer the cleanup func to restore the real implementations.
func stubStepSeams(schemaErr, tablesErr error) (*[]string, func()) {
	prevSchema, prevTables := ensurePostgresSchemaFunc, ensureTenantTablesFunc
	var calls []string
	ensurePostgresSchemaFunc = func(_ context.Context, databaseURL, slug string) error {
		calls = append(calls, "schema:"+databaseURL+":"+slug)
		return schemaErr
	}
	ensureTenantTablesFunc = func(_ context.Context, databaseURL, slug string) error {
		calls = append(calls, "tables:"+databaseURL+":"+slug)
		return tablesErr
	}
	return &calls, func() {
		ensurePostgresSchemaFunc, ensureTenantTablesFunc = prevSchema, prevTables
	}
}

func TestTenantSchemaNameMatchesSlugNamer(t *testing.T) {
	// The executable form of the TKT-090 identity proof: for every
	// legal slug, the models namer (EnsureTenantSchema path) and the
	// provision namer (CREATE SCHEMA path) resolve to the identical
	// string, so tenantSchemaName can only ever yield tenant_<slug>.
	slugs := []string{"a", "acme", "acme-1", "a1-b2-c3", "123456", strings.Repeat("a", 64)}
	for _, slug := range slugs {
		got, err := tenantSchemaName(slug)
		if err != nil {
			t.Errorf("tenantSchemaName(%q): %v", slug, err)
			continue
		}
		if want := SchemaNameForSlug(slug); got != want {
			t.Errorf("tenantSchemaName(%q) = %q, want %q", slug, got, want)
		}
		if want := "tenant_" + slug; got != want {
			t.Errorf("tenantSchemaName(%q) = %q, want %q", slug, got, want)
		}
	}
}

func TestTenantSchemaNameRejectsInvalidSlug(t *testing.T) {
	for _, slug := range []string{"", "-leading", "trailing-", "UPPERCASE", "has space", "a_b", "a.b", strings.Repeat("a", 65)} {
		if _, err := tenantSchemaName(slug); err == nil {
			t.Errorf("tenantSchemaName(%q) = nil, want error", slug)
		} else if !strings.Contains(err.Error(), "invalid slug") {
			t.Errorf("tenantSchemaName(%q) error %v should mention invalid slug", slug, err)
		}
	}
}

func TestQuoteSchemaIdent(t *testing.T) {
	// The pgx half interpolates the schema into DDL (identifiers ride
	// no bind params), so quoting is load-bearing for hyphenated slugs
	// (`tenant_wired-stack` parses `-` as an operator when bare —
	// SQLSTATE 42601 live). Slug-shape validation already forbids
	// quotes; the escape is defense in depth, same pattern as
	// models.quoteIdent.
	for _, tc := range []struct{ in, want string }{
		{"tenant_acme", `"tenant_acme"`},
		{"tenant_wired-stack", `"tenant_wired-stack"`},
		{`tenant_a"b`, `"tenant_a""b"`},
	} {
		if got := quoteSchemaIdent(tc.in); got != tc.want {
			t.Errorf("quoteSchemaIdent(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestProvisionPostgresSchemaValidatesSlugBeforeIO(t *testing.T) {
	// The guard runs before any dial: with an unreachable DSN, an
	// invalid slug must surface as a validation error, never as a
	// connect error.
	err := provisionPostgresSchema(context.Background(), unreachableDSN, "-bad-")
	if err == nil {
		t.Fatal("expected validation error")
	}
	if !strings.Contains(err.Error(), "invalid slug") {
		t.Errorf("error should mention invalid slug, got: %v", err)
	}
}

func TestProvisionPostgresSchemaSequencesSchemaThenTables(t *testing.T) {
	calls, restore := stubStepSeams(nil, nil)
	defer restore()

	if err := provisionPostgresSchema(context.Background(), "db-url", "acme"); err != nil {
		t.Fatalf("provisionPostgresSchema: %v", err)
	}
	want := []string{"schema:db-url:acme", "tables:db-url:acme"}
	if len(*calls) != len(want) {
		t.Fatalf("calls = %v, want %v", *calls, want)
	}
	for i := range want {
		if (*calls)[i] != want[i] {
			t.Fatalf("calls = %v, want %v", *calls, want)
		}
	}
}

func TestProvisionPostgresSchemaSkipsTablesWhenSchemaFails(t *testing.T) {
	calls, restore := stubStepSeams(errors.New("boom"), nil)
	defer restore()

	err := provisionPostgresSchema(context.Background(), "db-url", "acme")
	if err == nil {
		t.Fatal("expected schema error")
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Errorf("schema error should propagate, got: %v", err)
	}
	for _, c := range *calls {
		if strings.HasPrefix(c, "tables:") {
			t.Errorf("tables half must not run after schema failure, calls = %v", *calls)
		}
	}
}

func TestProvisionPostgresSchemaWrapsTablesError(t *testing.T) {
	_, restore := stubStepSeams(nil, errors.New("boom"))
	defer restore()

	err := provisionPostgresSchema(context.Background(), "db-url", "acme")
	if err == nil {
		t.Fatal("expected tables error")
	}
	if !strings.Contains(err.Error(), "create tenant tables") {
		t.Errorf("tables error should carry the step prefix, got: %v", err)
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Errorf("tables error should wrap the cause, got: %v", err)
	}
}

func TestEnsureTenantTablesRejectsInvalidSlugWithoutIO(t *testing.T) {
	// Unreachable DSN proves no connection was attempted: a connect
	// failure would mention "connect", not "invalid slug".
	err := ensureTenantTables(context.Background(), unreachableDSN, "-bad-")
	if err == nil {
		t.Fatal("expected validation error")
	}
	if !strings.Contains(err.Error(), "invalid slug") {
		t.Errorf("error should mention invalid slug, got: %v", err)
	}
}

func TestEnsureTenantTablesConnectFailure(t *testing.T) {
	// Valid slug + unreachable DSN: validation passes, the Bun open
	// then fails at PingContext with the step's connect taxonomy.
	err := ensureTenantTables(context.Background(), unreachableDSN, "acme")
	if err == nil {
		t.Fatal("expected connect error for unreachable DB")
	}
	if !strings.Contains(err.Error(), "connect") {
		t.Errorf("error should mention connect: %v", err)
	}
}

// TestTenantModelsParityWithTenantTemplate asserts — without a database
// — that every Bun tenant model renders DDL for the table and columns
// the 000001 migration's tenant_template defines. Column lists mirror
// migrations/000001_init.up.sql:87-170; if either side gains a column,
// this test fails until the ticket's parity section reconciles it.
// Secondary indexes are intentionally NOT asserted: the Bun path
// creates none (reported TKT-090 drift, follow-up), so asserting them
// here would fail by design.
func TestTenantModelsParityWithTenantTemplate(t *testing.T) {
	// Deliberately unreachable DSN; we never Ping, so no connection is
	// established — bun only renders SQL from the dialect.
	sqldb, err := sql.Open("pgx", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()

	want := map[string][]string{
		"bookings": {
			"id", "org_id", "provider_id", "consumer_id", "session_id",
			"status", "idempotency_key", "slot_start", "slot_end",
			"confirmed_at", "cancelled_at", "cancel_reason",
			"created_by", "created_at",
		},
		"sessions": {
			"id", "booking_id", "provider_id", "consumer_id", "status",
			"lobby_entered_at", "live_started_at", "ended_at",
			"end_reason", "consent_receipt", "created_at",
		},
		"providers": {
			"id", "org_id", "display_name", "status",
			"kyc_status", "credentials", "created_at", "updated_at",
		},
		"consumers":    {"id", "display_name", "status", "created_at", "updated_at"},
		"org_settings": {"id", "org_id", "key", "value", "updated_at"},
		// provider_schedules was missing from this map while registered
		// in TenantModels (pre-existing gap surfaced by the TKT-149
		// count assertion); listed here to close it.
		"provider_schedules": {
			"id", "provider_id", "name", "description", "is_default",
			"weekly_schedule", "valid_from", "valid_until",
			"created_at", "updated_at",
		},
		"audit_log": {
			"id", "occurred_at", "version", "action", "actor_type", "actor_id",
			"actor_ip_hash", "session_id", "resource_type", "resource_id",
			"outcome", "failure_reason", "envelope_hash", "rubric_version", "stage",
			"metadata", "signature", "signer_kid",
		},
		"audit_log_outbox": {
			"id", "audit_log_id", "tenant_id", "event_type", "payload",
			"created_at", "processed", "processed_at", "attempts", "last_error",
		},
		// TKT-149: the availability slice adds four tables. Column lists
		// mirror 000020_availability_ddl.up.sql; the Bun side is the
		// structs in models/availability.go (FieldMap keys). CHECKs and
		// secondary indexes are intentionally NOT asserted here — the Bun
		// CreateTable path renders neither (see the comment above); they
		// are pinned by models/availability_test.go (file parity) and
		// models/availability_integration_test.go (live enforcement via
		// EnsureTenantSchema extras).
		"availability_blocks": {
			"id", "provider_id", "name", "day_of_week", "start_local",
			"end_local", "timezone", "buffer_minutes", "is_active",
			"created_at", "updated_at",
		},
		"availability_overrides": {
			"id", "provider_id", "start_date", "end_date", "start_local",
			"end_local", "timezone", "is_blocking", "reason", "created_at",
		},
		"provider_settings": {
			"provider_id", "slot_duration_minutes",
			"booking_pending_timeout_minutes", "confirmation_timeout_hours",
			"timezone", "created_at", "updated_at",
		},
		"org_booking_policies": {
			"org_id", "consumer_cancel_refund_48h",
			"consumer_cancel_refund_24h",
			"consumer_cancel_no_refund_under_24h",
			"no_show_grace_minutes", "created_at", "updated_at",
		},
	}

	models := models.TenantModels()
	if len(models) != len(want) {
		t.Fatalf("TenantModels() has %d models, want %d parity entries", len(models), len(want))
	}
	seen := map[string]bool{}
	for _, m := range models {
		buf, err := db.NewCreateTable().Model(m).AppendQuery(db.QueryGen(), nil)
		if err != nil {
			t.Fatalf("CreateTable %T: %v", m, err)
		}
		sql := string(buf)
		matched := ""
		for table, cols := range want {
			if seen[table] {
				continue
			}
			if strings.Contains(sql, `"`+table+`"`) {
				matched = table
				for _, col := range cols {
					if !strings.Contains(sql, `"`+col+`"`) {
						t.Errorf("CREATE TABLE %s missing column %q — got:\n%s", table, col, sql)
					}
				}
				break
			}
		}
		if matched == "" {
			t.Errorf("model %T renders unknown table — got:\n%s", m, sql)
		} else {
			seen[matched] = true
		}
	}
	for table := range want {
		if !seen[table] {
			t.Errorf("no TenantModels() entry renders table %q", table)
		}
	}
}
