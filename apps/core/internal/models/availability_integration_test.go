package models

// TKT-149 live-Postgres tests for the availability slice.
//
// CONTRACT: same as tenant_integration_test.go — these tests REQUIRE the
// dev DB (postgres://csprng:csprng@localhost:5432/csprng?sslmode=require)
// and FAIL EXPLICITLY when it is unreachable. Scratch schemas only,
// dropped in Cleanup. Helpers (openItestDB, randomScratchSlug,
// dropScratchSchemaAfter, quoteIdent) live in tenant_integration_test.go.

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// availabilityConstraintNames mirrors AvailabilityChecks (table → names)
// so failures name the exact missing constraint.
var availabilityConstraintNames = map[string][]string{
	"availability_blocks": {
		"availability_blocks_day_of_week_chk",
		"availability_blocks_end_after_start_chk",
		"availability_blocks_buffer_nonneg_chk",
		"availability_blocks_name_len_chk",
	},
	"availability_overrides": {
		"availability_overrides_end_date_chk",
	},
}

// availabilityIndexNames mirrors AvailabilityIndexes (index → table).
var availabilityIndexNames = map[string]string{
	"availability_blocks_provider_active_idx":   "availability_blocks",
	"availability_overrides_provider_dates_idx": "availability_overrides",
}

// TestAvailabilityChecksAndIndexesEnforcedLive proves the R1/R2 normative
// extras exist on REAL per-tenant tables (not just the template file):
// EnsureTenantSchema must create the constraints + indexes, and the
// database must reject rows violating each CHECK.
func TestAvailabilityChecksAndIndexesEnforcedLive(t *testing.T) {
	ctx := context.Background()
	db := openItestDB(t, ctx)
	slug := randomScratchSlug(t)
	schema, err := SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	dropScratchSchemaAfter(t, ctx, db, slug)

	if err := EnsureTenantSchema(ctx, db, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", slug, err)
	}
	qs := quoteIdent(schema)
	providerID := uuid.New()
	provider := &Provider{
		ID:          providerID,
		Slug:        "itest-" + providerID.String(),
		DisplayName: "Availability Fixture",
		Status:      "active",
		KYCStatus:   "pending",
		Credentials: []byte(`[]`),
	}
	qualifiedProviders := quoteIdent(schema) + "." + quoteIdent("providers")
	if _, err := db.NewInsert().Model(provider).ModelTableExpr(qualifiedProviders).Exec(ctx); err != nil {
		t.Fatalf("insert UUID provider fixture: %v", err)
	}

	// (a) Every declared CHECK exists in pg_constraint.
	for table, names := range availabilityConstraintNames {
		for _, name := range names {
			var n int
			q := `SELECT count(*) FROM pg_constraint c JOIN pg_class t ON t.oid = c.conrelid ` +
				`JOIN pg_namespace n ON n.oid = t.relnamespace ` +
				`WHERE c.conname = ? AND n.nspname = ? AND t.relname = ?`
			if err := db.QueryRowContext(ctx, q, name, schema, table).Scan(&n); err != nil {
				t.Fatalf("probe constraint %q: %v", name, err)
			}
			if n != 1 {
				t.Errorf("pg_constraint count for %q on %s.%s = %d, want 1", name, schema, table, n)
			}
		}
	}

	// (b) Both indexes exist in pg_indexes on the right tables.
	for idx, table := range availabilityIndexNames {
		var got string
		if err := db.QueryRowContext(ctx,
			`SELECT tablename FROM pg_indexes WHERE schemaname = ? AND indexname = ?`,
			schema, idx).Scan(&got); err != nil {
			t.Fatalf("probe index %q: %v", idx, err)
		}
		if got != table {
			t.Errorf("index %q lives on %q, want %q", idx, got, table)
		}
	}

	// (c) CHECK negative cases: each violating INSERT must fail.
	badBlocks := []struct {
		name string
		sql  string
	}{
		{"end<=start", `INSERT INTO ` + qs + `.availability_blocks (provider_id, name, day_of_week, start_local, end_local, timezone) VALUES (?, 'AM', 1, '17:00', '09:00', 'UTC')`},
		{"end==start", `INSERT INTO ` + qs + `.availability_blocks (provider_id, name, day_of_week, start_local, end_local, timezone) VALUES (?, 'AM', 1, '09:00', '09:00', 'UTC')`},
		{"buffer<0", `INSERT INTO ` + qs + `.availability_blocks (provider_id, name, day_of_week, start_local, end_local, timezone, buffer_minutes) VALUES (?, 'AM', 1, '09:00', '10:00', 'UTC', -1)`},
		{"name empty", `INSERT INTO ` + qs + `.availability_blocks (provider_id, name, day_of_week, start_local, end_local, timezone) VALUES (?, '', 1, '09:00', '10:00', 'UTC')`},
		{"name >120", `INSERT INTO ` + qs + `.availability_blocks (provider_id, name, day_of_week, start_local, end_local, timezone) VALUES (?, '` + strings.Repeat("n", 121) + `', 1, '09:00', '10:00', 'UTC')`},
		{"day_of_week 7", `INSERT INTO ` + qs + `.availability_blocks (provider_id, name, day_of_week, start_local, end_local, timezone) VALUES (?, 'AM', 7, '09:00', '10:00', 'UTC')`},
	}
	for _, tc := range badBlocks {
		if _, err := db.ExecContext(ctx, tc.sql, providerID); err == nil {
			t.Errorf("blocks negative case %q: INSERT succeeded, want CHECK violation", tc.name)
		} else if !strings.Contains(err.Error(), "violates check constraint") {
			t.Errorf("blocks negative case %q: error %q does not mention check-constraint violation", tc.name, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO `+qs+`.availability_overrides (provider_id, start_date, end_date, timezone) VALUES (?, '2026-10-02', '2026-10-01', 'UTC')`, providerID); err == nil {
		t.Errorf("overrides negative case end<start: INSERT succeeded, want CHECK violation")
	} else if !strings.Contains(err.Error(), "violates check constraint") {
		t.Errorf("overrides negative case: error %q does not mention check-constraint violation", err)
	}

	// (d) Valid rows succeed (defaults fire), including a full-day
	// override with NULL times and a 120-char name (boundary).
	if _, err := db.ExecContext(ctx,
		`INSERT INTO `+qs+`.availability_blocks (provider_id, name, day_of_week, start_local, end_local, timezone) VALUES (?, 'Monday AM', 0, '09:00', '12:00', 'UTC')`, providerID); err != nil {
		t.Fatalf("valid block insert: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO `+qs+`.availability_blocks (provider_id, name, day_of_week, start_local, end_local, timezone) VALUES (?, '`+strings.Repeat("n", 120)+`', 0, '09:00', '12:00', 'UTC')`, providerID); err != nil {
		t.Fatalf("120-char name insert: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO `+qs+`.availability_overrides (provider_id, start_date, end_date, timezone) VALUES (?, '2026-10-01', '2026-10-02', 'UTC')`, providerID); err != nil {
		t.Fatalf("full-day override insert: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO `+qs+`.provider_settings (provider_id, timezone) VALUES (?, 'UTC')`, providerID); err != nil {
		t.Fatalf("provider_settings insert: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO `+qs+`.org_booking_policies (org_id) VALUES ('o1')`); err != nil {
		t.Fatalf("org_booking_policies insert: %v", err)
	}
	// §7-literal defaults are what the row carries.
	var pending, confirm, slot, grace int
	if err := db.QueryRowContext(ctx,
		`SELECT slot_duration_minutes, booking_pending_timeout_minutes, confirmation_timeout_hours FROM `+qs+`.provider_settings WHERE provider_id = ?`, providerID).Scan(&slot, &pending, &confirm); err != nil {
		t.Fatalf("read provider_settings defaults: %v", err)
	}
	if slot != 60 || pending != 15 || confirm != 48 {
		t.Errorf("provider_settings defaults = (%d,%d,%d), want (60,15,48)", slot, pending, confirm)
	}
	if err := db.QueryRowContext(ctx,
		`SELECT no_show_grace_minutes FROM `+qs+`.org_booking_policies WHERE org_id = 'o1'`).Scan(&grace); err != nil {
		t.Fatalf("read org_booking_policies defaults: %v", err)
	}
	if grace != 15 {
		t.Errorf("no_show_grace_minutes = %d, want 15", grace)
	}

	// (e) Idempotency: re-run is a no-op — same constraints/indexes,
	// rows survive.
	if err := EnsureTenantSchema(ctx, db, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q) re-run: %v", slug, err)
	}
	for _, table := range []string{"availability_blocks", "availability_overrides", "provider_settings", "org_booking_policies"} {
		var n int
		if err := db.QueryRowContext(ctx,
			`SELECT count(*) FROM `+qs+`.`+quoteIdent(table)).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		want := 1
		if table == "availability_blocks" {
			want = 2
		}
		if n != want {
			t.Errorf("%s row count after re-run = %d, want %d", table, n, want)
		}
	}
}
