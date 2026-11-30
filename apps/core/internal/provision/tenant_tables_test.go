package provision

// TKT-090: tenant-table creation wired into the shared postgres step.
// All tests are hermetic: unreachable DSNs, substituted package-var
// seams, and DB-free DDL rendering (the models_test.go no-op *sql.DB
// pattern). No live database is ever touched.

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/csprng/core/internal/testutil/ddlparity"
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

// TestTenantModelsParityWithTenantTemplate is the all-tenant half of the
// sole TKT-154 model≡SQL gate. It applies the reviewed migration chain in
// order and compares every TenantModels() table bidirectionally against the
// effective post-migration template: table/column presence, normalized base
// type, nullability, default, PK membership, and SQL-declared FKs.
//
// The reviewed template has no REFERENCES clauses for the TKT-148 logical FK
// inventory; those references remain logical (not synthetic test constraints).
// CHECKs and secondary indexes remain the two TKT-149 mechanisms because Bun
// v1.2.18 cannot render either from struct tags.
func TestTenantModelsParityWithTenantTemplate(t *testing.T) {
	// Deliberately unreachable DSN; no Ping means no network I/O.
	sqldb, err := sql.Open("pgx", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()

	modelCatalog := ddlparity.NewCatalog()
	for _, model := range models.TenantModels() {
		table, columns, err := ddlparity.FromBun(db, model)
		if err != nil {
			t.Fatalf("model catalog for %T: %v", model, err)
		}
		modelCatalog.Tables[table] = columns
	}

	sqlCatalog := ddlparity.NewCatalog()
	migrationsDir := filepath.Join("..", "..", "migrations")
	for _, name := range []string{
		"000001_init.up.sql",
		"000017_audit_template.up.sql",
		"000020_availability_ddl.up.sql",
		"000021_entity_id_uuid_convergence.up.sql",
		"000022_recording_consent.up.sql",
		"000023_recording_consent_insert_seq.up.sql",
		"000025_tenant_identity.up.sql",
		"000028_bookings_session_nullable.up.sql",
		"000029_payment_event_dedup_ledger.up.sql",
		"000030_bookings_slot_exclusion.up.sql",
		"000031_l1_ciphertext_columns.up.sql",
		"000032_provider_embeddings.up.sql",
		"000033_l1_key_fetch_columns.up.sql",
		"000034_search_audit_log_graph_fallback.up.sql",
		"000035_bootstrap_subject_link.up.sql",
		"000037_l1_kek_identity_columns.up.sql",
		"000038_provider_embeddings_dimension.up.sql",
		"000039_envelope_booking_id.up.sql",
		"000040_party_row_linkage.up.sql",
		"000041_provider_profile_columns.up.sql",
		"000042_orgs_schema_carrier.up.sql",
		"000043_membership_verification_columns.up.sql",
		"000044_tenant_industry_controlled.up.sql",
		"000045_provider_evidence_submissions.up.sql",
		"000046_provider_redemption_tokens.up.sql",
		"000047_provider_activation_outbox.up.sql",
		"000052_market_catalogue.up.sql",
		// TKT-207aa: the confirm-outbox carrier's rendered up SQL. The
		// named list is the model≡SQL gate; omitting this file would
		// report a false missing-table difference for the new model.
		"000065_booking_confirmed_outbox.up.sql",
		// TKT-404c: the capability carrier (000068) and the per-device
		// wrapped-rootKEK registry (000069) must be reviewed by this gate;
		// omitting either basename would leave its model≡SQL drift unchecked.
		"000068_passkey_credential_prf_capability.up.sql",
		"000069_passkey_device_bundles.up.sql",
		"000057_ephemeral_passport_session.up.sql",
		// TKT-368b: the status CHECK widening. All statements target
		// public.tenants, which template-mode ddlparity skips; CHECKs are not
		// part of the model≡SQL compare. BA-AC18c asserts this pair's CHECK
		// vocabulary in a dedicated fixture instead.
		"000061_tenant_status_lifecycle_widening.up.sql",
		// TKT-416b: the durable auth_sessions carrier must be covered by
		// this model≡SQL gate; omitting it hides its model drift.
		"000070_auth_sessions.up.sql",
		// TKT-416b: the dedup-key ledger (000071) is this child's second
		// tenant model; omitting its carrier would leave its model≡SQL
		// drift unchecked and report a false missing-table difference.
		"000071_auth_session_dedup.up.sql",
		// TKT-416e: the durable jti → family/sid rotation-state table
		// must ride the model≡SQL gate; omitting its carrier would leave
		// its model drift unchecked and report a false missing-table
		// difference for the registered model.
		"000072_auth_refresh_family.up.sql",
	} {
		contents, err := os.ReadFile(filepath.Join(migrationsDir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if err := sqlCatalog.Apply(string(contents)); err != nil {
			t.Fatalf("apply %s to effective tenant template: %v", name, err)
		}
	}
	for _, difference := range ddlparity.Compare(modelCatalog, sqlCatalog) {
		t.Error(difference)
	}

	// The generated conversion inventory has a lossless reverse statement in
	// the paired down migration. This pins both WHY comments and every
	// table/column direction without adding a third parity test.
	upBytes, err := os.ReadFile(filepath.Join(migrationsDir, "000021_entity_id_uuid_convergence.up.sql"))
	if err != nil {
		t.Fatalf("read 000021 up: %v", err)
	}
	downBytes, err := os.ReadFile(filepath.Join(migrationsDir, "000021_entity_id_uuid_convergence.down.sql"))
	if err != nil {
		t.Fatalf("read 000021 down: %v", err)
	}
	up := normalizeSQLWhitespace(string(upBytes))
	down := normalizeSQLWhitespace(string(downBytes))
	if !strings.Contains(up, "WHY:") || !strings.Contains(down, "WHY:") {
		t.Fatal("000021 up/down must both carry WHY comments")
	}
	for _, conversion := range models.TenantEntityIDTypeConversions {
		upWant := "ALTER TABLE tenant_template." + conversion.Table + " ALTER COLUMN " + conversion.Column + " TYPE UUID USING " + conversion.Column + "::uuid;"
		downWant := "ALTER TABLE tenant_template." + conversion.Table + " ALTER COLUMN " + conversion.Column + " TYPE TEXT USING " + conversion.Column + "::text;"
		if !strings.Contains(up, upWant) {
			t.Errorf("000021 up missing generated conversion %q", upWant)
		}
		if !strings.Contains(down, downWant) {
			t.Errorf("000021 down missing reverse conversion %q", downWant)
		}
	}
	if !strings.Contains(up, "CREATE TABLE IF NOT EXISTS tenant_template.provider_schedules") {
		t.Error("000021 up missing coexistence provider_schedules table")
	}
	if !strings.Contains(down, "DROP TABLE IF EXISTS tenant_template.provider_schedules") {
		t.Error("000021 down missing provider_schedules rollback")
	}

	// The 000037 identity-wrap pair needs the same explicit up/down
	// coverage the 000021 block above provides, for the reason AC1
	// records: the pair's DROP COLUMN statements CANNOT enter the
	// cumulative allowlist fed to sqlCatalog.Apply — ddlparity's
	// catalog (apps/core/internal/testutil/ddlparity/catalog.go:168-241)
	// has no DROP COLUMN case and its default branch returns
	// `unsupported ALTER TABLE operation`. The down migration is
	// therefore invisible to the model≡SQL diff, so without this block
	// 000037's rollback direction would be asserted nowhere.
	up037Bytes, err := os.ReadFile(filepath.Join(migrationsDir, "000037_l1_kek_identity_columns.up.sql"))
	if err != nil {
		t.Fatalf("read 000037 up: %v", err)
	}
	down037Bytes, err := os.ReadFile(filepath.Join(migrationsDir, "000037_l1_kek_identity_columns.down.sql"))
	if err != nil {
		t.Fatalf("read 000037 down: %v", err)
	}
	up037 := normalizeSQLWhitespace(string(up037Bytes))
	down037 := normalizeSQLWhitespace(string(down037Bytes))
	if !strings.Contains(up037, "WHY") || !strings.Contains(down037, "WHY") {
		t.Fatal("000037 up/down must both carry WHY comments")
	}
	if !strings.Contains(up037, "GENERATION") {
		t.Error("000037 up must record the engine path in its GENERATION header (migration-policy §1 stage 4)")
	}
	// The two columns the models add, in the engine's own up order, and
	// the exact reverse in the down — pinned as statements so a
	// hand-written or reordered file fails here.
	for _, column := range []string{"wrapped_kek_identity_nonce", "wrapped_kek_identity"} {
		upWant := `ALTER TABLE tenant_template.users ADD COLUMN "` + column + `" bytea;`
		if !strings.Contains(up037, upWant) {
			t.Errorf("000037 up missing generated column %q", upWant)
		}
		downWant := `ALTER TABLE tenant_template.users DROP COLUMN "` + column + `";`
		if !strings.Contains(down037, downWant) {
			t.Errorf("000037 down missing reverse statement %q", downWant)
		}
	}
	// NULLABLE, NO DEFAULT — the 000033 nullability ruling, restated for
	// the identity leg. A `NOT NULL` or a default on either column would
	// force a dummy wrap value for every row sealed before this ticket.
	//
	// Comment lines are stripped first: the header legitimately names
	// both words while explaining why they are absent, so the check
	// applies to the STATEMENTS, exactly what ddlparity parses.
	up037Statements := stripLineComments(up037)
	if strings.Contains(up037Statements, "NOT NULL") {
		t.Error("000037 up must not carry NOT NULL on the identity-wrap columns")
	}
	if strings.Contains(up037Statements, "DEFAULT") {
		t.Error("000037 up must not carry a DEFAULT on the identity-wrap columns")
	}

	// The 000040 party-linkage migration needs the same explicit up/down
	// coverage the 000037 block above provides: the down direction is
	// invisible to the model≡SQL diff (the catalog never applies
	// .down.sql files), so without this block its reverse statements and
	// WHY comments would be asserted nowhere. The up direction IS in the
	// cumulative catalog above (000040 is in the applied list), and the
	// bidirectional Compare there already fails on: a missing user_id
	// ADD, a NOT NULL / DEFAULT slip on it, a surviving users.display_name
	// (the model's TenantUser no longer declares it — the DROP COLUMN
	// case in ddlparity.catalog is what lets the up file's DROP reach
	// the catalog at all), or any REFERENCES clause (logical-only pin).
	up040Bytes, err := os.ReadFile(filepath.Join(migrationsDir, "000040_party_row_linkage.up.sql"))
	if err != nil {
		t.Fatalf("read 000040 up: %v", err)
	}
	down040Bytes, err := os.ReadFile(filepath.Join(migrationsDir, "000040_party_row_linkage.down.sql"))
	if err != nil {
		t.Fatalf("read 000040 down: %v", err)
	}
	up040 := normalizeSQLWhitespace(string(up040Bytes))
	down040 := normalizeSQLWhitespace(string(down040Bytes))
	if !strings.Contains(up040, "WHY") || !strings.Contains(down040, "WHY") {
		t.Fatal("000040 up/down must both carry WHY comments")
	}
	if !strings.Contains(up040, "GENERATION") {
		t.Error("000040 up must record the engine path in its GENERATION header (migration-policy §1 stage 4)")
	}
	// The exact statements, in the engine's own up order, and the exact
	// reverse in the down — pinned so a hand-written or reordered file
	// fails here. The up DROP of users.display_name is the Q3 home move.
	for _, upWant := range []string{
		`ALTER TABLE tenant_template.consumers ADD COLUMN "user_id" uuid UNIQUE;`,
		`ALTER TABLE tenant_template.providers ADD COLUMN "user_id" uuid UNIQUE;`,
		`ALTER TABLE tenant_template.users DROP COLUMN "display_name";`,
	} {
		if !strings.Contains(up040, upWant) {
			t.Errorf("000040 up missing statement %q", upWant)
		}
	}
	for _, downWant := range []string{
		`ALTER TABLE tenant_template.users ADD COLUMN "display_name" text NOT NULL DEFAULT 'pending';`,
		`ALTER TABLE tenant_template.providers DROP COLUMN "user_id";`,
		`ALTER TABLE tenant_template.consumers DROP COLUMN "user_id";`,
	} {
		if !strings.Contains(down040, downWant) {
			t.Errorf("000040 down missing reverse statement %q", downWant)
		}
	}
	// NULLABLE, NO DEFAULT on the linkage columns — the nullability
	// ruling restated for the party leg. A NOT NULL would force a
	// phantom party row for every member who is not a consumer /
	// provider; a DEFAULT would fabricate a linkage value. Applied to
	// STATEMENTS (comments stripped from the RAW text first — the
	// whitespace-normalized form is one line, so stripping after
	// normalizing would drop the whole file), for the same reason as
	// 000037.
	up040Statements := normalizeSQLWhitespace(stripLineComments(string(up040Bytes)))
	for _, table := range []string{"consumers", "providers"} {
		needle := "ALTER TABLE tenant_template." + table + " ADD COLUMN \"user_id\""
		idx := strings.Index(up040Statements, needle)
		if idx < 0 {
			t.Errorf("000040 up missing %s ADD COLUMN statement", table)
			continue
		}
		rest := up040Statements[idx:]
		if end := strings.Index(rest, ";"); end >= 0 {
			rest = rest[:end]
		}
		if strings.Contains(rest, "NOT NULL") {
			t.Errorf("000040 up must not carry NOT NULL on %s.user_id", table)
		}
		if strings.Contains(rest, "DEFAULT") {
			t.Errorf("000040 up must not carry a DEFAULT on %s.user_id", table)
		}
	}
	// LOGICAL-ONLY: no REFERENCES anywhere in the up statements (the
	// bidirectional Compare already fails this via the ForeignKeys
	// inventory, but a file-level pin keeps the pin readable without
	// running the whole gate).
	if strings.Contains(strings.ToUpper(up040Statements), "REFERENCES") {
		t.Error("000040 up must carry no REFERENCES clause — the party linkage is logical-only")
	}
}

func normalizeSQLWhitespace(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

// stripLineComments drops `--` comment lines so a textual assertion can
// apply to STATEMENTS rather than to the header prose that names the same
// words. Newline structure is preserved (a comment line becomes empty),
// so the result is still whitespace-normalizable and still greppable for
// statement text.
func stripLineComments(value string) string {
	var out []string
	for _, line := range strings.Split(value, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			out = append(out, "")
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
