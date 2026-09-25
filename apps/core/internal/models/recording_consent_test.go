package models

// TKT-180 hermetic tests for the recording consent interim contract.
//
// The interim is only enforceable if the consent table actually exists
// on REAL tenant schemas and the consent_status CHECK is really applied,
// so these tests pin three things hermetically:
//  1. the model is registered in TenantModels (migration-policy §1
//     stage 2 — an unregistered model is a table no tenant ever gets);
//  2. model ≡ SQL parity against the effective tenant template (the
//     recording half of the sole TKT-154 gate);
//  3. the 000022 migration carries the Go CHECK/index single source
//     verbatim, so the transcription cannot drift.
//
// Live-Postgres enforcement of the CHECK (a real INSERT of a bogus
// consent_status must be rejected on a scratch tenant schema) lives in
// recording_consent_integration_test.go, DB-gated like the TKT-149 /
// TKT-090 integration tests. Everything here runs without a database.

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/csprng/core/internal/testutil/ddlparity"
)

// recordingConsentModel is the single TKT-180 tenant model with its SQL
// table name. TenantModels order is asserted by
// TestQualifiedTenantTableNames in models_test.go.
var recordingConsentModel = struct {
	model any
	table string
}{
	(*RecordingArtifact)(nil),
	"recording_artifacts",
}

// TestRecordingArtifactInTenantModels pins migration-policy §1 stage 2:
// RecordingArtifact MUST be registered in TenantModels or EnsureTenantSchema
// never materialises recording_artifacts on a tenant schema and the whole
// 24h default-deny interim has no table to enforce against.
func TestRecordingArtifactInTenantModels(t *testing.T) {
	registered := false
	for _, m := range TenantModels() {
		if reflect.TypeOf(m) == reflect.TypeOf(recordingConsentModel.model) {
			registered = true
			break
		}
	}
	if !registered {
		t.Errorf("%T is not registered in TenantModels() — EnsureTenantSchema would not create the consent table", recordingConsentModel.model)
	}
}

// TestRecordingConsentChecksRegisteredAtRuntime pins that the
// consent_status CHECK is applied by EnsureTenantSchema, not only written
// in the template migration. An unregistered check means a tenant schema
// accepts any consent_status string and default-deny is a Go-side
// convention rather than a stored constraint.
func TestRecordingConsentChecksRegisteredAtRuntime(t *testing.T) {
	registered := map[string]bool{}
	for _, chk := range tenantExtraChecks() {
		registered[chk.Name] = true
	}
	for _, chk := range RecordingConsentChecks {
		if !registered[chk.Name] {
			t.Errorf("CHECK %q is not in tenantExtraChecks() — EnsureTenantSchema would not apply it to tenant schemas", chk.Name)
		}
	}
	idxRegistered := map[string]bool{}
	for _, idx := range tenantExtraIndexes() {
		idxRegistered[idx.Name] = true
	}
	for _, idx := range RecordingConsentIndexes {
		if !idxRegistered[idx.Name] {
			t.Errorf("index %q is not in tenantExtraIndexes() — EnsureTenantSchema would not apply it to tenant schemas", idx.Name)
		}
	}
}

// TestRecordingArtifactNoTenantOrOrgColumn pins the tenant-scope rules
// the shape was corrected to at birth: no tenant_id (rbac-rls.md §3.3 —
// the schema is the boundary) and no org_id (TKT-142 decision (b)
// precedent). Both would leak scope into the consent row and fail the
// structural gates in models_test.go.
func TestRecordingArtifactNoTenantOrOrgColumn(t *testing.T) {
	if hasFieldNamed(recordingConsentModel.model, "TenantID") || hasFieldNamed(recordingConsentModel.model, "TenantId") {
		t.Error("recording_artifacts must not declare a tenant_id field per rbac-rls.md §3.3")
	}
	if hasFieldNamed(recordingConsentModel.model, "OrgID") || hasFieldNamed(recordingConsentModel.model, "OrgId") {
		t.Error("recording_artifacts must not declare an org_id field per TKT-142 decision (b)")
	}
	db := openRenderDB(t)
	table := db.Table(indirectTypeOf(recordingConsentModel.model))
	if table == nil {
		t.Fatalf("Bun did not register %T", recordingConsentModel.model)
	}
	for _, column := range []string{"tenant_id", "org_id"} {
		if _, ok := table.FieldMap[column]; ok {
			t.Errorf("recording_artifacts Bun FieldMap must not contain %q", column)
		}
	}
}

// TestRecordingArtifactColumnTypes pins the DDL types the 000022 SQL was
// transcribed from (UUID entity keys, TEXT participant sub, TIMESTAMPTZ
// deadline) plus the 000023 insert-order column. It guards the
// transcription source: a drifted tag here fails the parity test below
// too, but this one names the exact column.
func TestRecordingArtifactColumnTypes(t *testing.T) {
	db := openRenderDB(t)
	buf, err := db.NewCreateTable().Model(recordingConsentModel.model).AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatalf("CreateTable %T: %v", recordingConsentModel.model, err)
	}
	ddl := string(buf)
	for _, want := range []string{
		`"session_id" UUID NOT NULL`,
		`"participant_sub" TEXT NOT NULL`,
		`"consent_status" TEXT NOT NULL DEFAULT 'pending'`,
		`"consented_at" TIMESTAMPTZ`,
		`"consent_expires_at" TIMESTAMPTZ NOT NULL`,
		`"created_at" TIMESTAMPTZ NOT NULL DEFAULT now()`,
		`"updated_at" TIMESTAMPTZ NOT NULL DEFAULT now()`,
		// 000023: the insert-order key. BIGSERIAL means Postgres creates
		// and owns the sequence, so the value is DB-assigned per INSERT
		// and strictly increasing — unlike created_at (now(), the
		// transaction timestamp), which ties inside a transaction. A
		// caller-supplied `type:` tag here would suppress the serial
		// rendering and leave the column with no default at all.
		`"consent_seq" BIGSERIAL NOT NULL`,
		"PRIMARY KEY",
	} {
		if !strings.Contains(strings.ToUpper(ddl), strings.ToUpper(want)) {
			t.Errorf("recording_artifacts DDL missing %q — got:\n%s", want, ddl)
		}
	}
	// The deadline is NOT NULL: a prompt with no window grants nothing,
	// and the interim refuses to store one (recordingconsent.ExpiryFor).
	if !strings.Contains(ddl, `"consent_expires_at" TIMESTAMPTZ NOT NULL`) {
		t.Errorf("consent_expires_at must be NOT NULL — got:\n%s", ddl)
	}
	// The order key is UNIQUE: the database, not just the writer, must
	// guarantee two rows can never share an insert sequence. Without it,
	// "latest wins" could degenerate to a tie the gate has to guess at.
	if !strings.Contains(strings.ToUpper(ddl), `UNIQUE ("CONSENT_SEQ")`) {
		t.Errorf("consent_seq must be UNIQUE so the insert order is total — got:\n%s", ddl)
	}
	// It must NOT carry a caller-visible default: the value is assigned
	// by the sequence at INSERT time, never written by a writer.
	if strings.Contains(strings.ToUpper(ddl), `"CONSENT_SEQ" BIGSERIAL NOT NULL DEFAULT`) {
		t.Errorf("consent_seq must take its value from the sequence, not from a DEFAULT — got:\n%s", ddl)
	}
}

// TestRecordingArtifactModelSQLParity is the recording half of the sole
// TKT-154 model≡SQL gate: the Bun model versus the effective
// post-migration tenant template, both directions, including normalized
// type, nullability, default, and PK membership.
func TestRecordingArtifactModelSQLParity(t *testing.T) {
	db := openRenderDB(t)
	table, columns, err := ddlparity.FromBun(db, recordingConsentModel.model)
	if err != nil {
		t.Fatalf("model catalog for %T: %v", recordingConsentModel.model, err)
	}
	if table != recordingConsentModel.table {
		t.Fatalf("model %T renders table %q, want %q", recordingConsentModel.model, table, recordingConsentModel.table)
	}
	modelCatalog := ddlparity.NewCatalog()
	modelCatalog.Tables[table] = columns
	sqlCatalog := effectiveTemplateCatalog(t, table)
	for _, difference := range ddlparity.Compare(modelCatalog, sqlCatalog) {
		t.Error(difference)
	}
}

// readRecordingConsentMigration loads the 000022 up/down SQL. The relative
// path holds because this test runs with CWD = the models package dir.
func readRecordingConsentMigration(t *testing.T) (up, down string) {
	t.Helper()
	dir := filepath.Join("..", "..", "migrations")
	upBytes, err := os.ReadFile(filepath.Join(dir, "000022_recording_consent.up.sql"))
	if err != nil {
		t.Fatalf("read 000022 up.sql: %v", err)
	}
	downBytes, err := os.ReadFile(filepath.Join(dir, "000022_recording_consent.down.sql"))
	if err != nil {
		t.Fatalf("read 000022 down.sql: %v", err)
	}
	return string(upBytes), string(downBytes)
}

// TestRecordingConsentInsertSeqMigrationIsAdditive pins the 000023
// disclosure: the insert-order column arrives as its own additive
// migration (applied history is never rewritten — 000022 is left exactly
// as it landed), the statement is the model≡SQL shape, and the rollback
// drops the column and nothing else.
func TestRecordingConsentInsertSeqMigrationIsAdditive(t *testing.T) {
	up, down := readRecordingConsentInsertSeqMigration(t)
	normalized := collapseWhitespace(up)
	want := collapseWhitespace(
		"ALTER TABLE tenant_template.recording_artifacts ADD COLUMN IF NOT EXISTS consent_seq BIGSERIAL NOT NULL UNIQUE;")
	if !strings.Contains(normalized, want) {
		t.Errorf("000023 up.sql missing the additive column statement\n want: %s\n  got: %s", want, normalized)
	}
	for _, header := range []string{"000023_recording_consent_insert_seq", "TKT-180", "WHY", "F1", "000022"} {
		if !strings.Contains(up, header) {
			t.Errorf("000023 up.sql missing disclosure %q", header)
		}
	}
	// Additive means additive: no row rewrite, no status/deadline change,
	// no dropped constraint. A statement that touched anything beyond the
	// new column would be a rewrite dressed as an ALTER.
	for _, forbidden := range []string{
		"UPDATE ", "DELETE ", "DROP COLUMN", "DROP CONSTRAINT", "ALTER COLUMN",
		"DROP INDEX", "TRUNCATE",
	} {
		if strings.Contains(strings.ToUpper(up), forbidden) {
			t.Errorf("000023 up.sql must be a single additive ADD COLUMN, but contains %q", forbidden)
		}
	}
	// The rollback drops the column (and, by ownership, its sequence) and
	// nothing else: consent state must survive a rollback of the ordering
	// column.
	if !strings.Contains(down, "DROP COLUMN IF EXISTS consent_seq") {
		t.Error("000023 down.sql missing DROP COLUMN IF EXISTS consent_seq")
	}
	if !strings.Contains(down, "WHY") {
		t.Error("000023 down.sql must carry a WHY comment (migration-policy §1)")
	}
	for _, forbidden := range []string{"DROP TABLE", "DROP SEQUENCE", "DROP CONSTRAINT", "TRUNCATE", "DELETE "} {
		if strings.Contains(strings.ToUpper(down), forbidden) {
			t.Errorf("000023 down.sql must drop nothing but consent_seq, but contains %q", forbidden)
		}
	}
}

// collapseWhitespace flattens SQL to single-spaced tokens so a statement
// can be matched without depending on the file's line wrapping.
func collapseWhitespace(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

// readRecordingConsentInsertSeqMigration loads the 000023 up/down SQL. The
// relative path holds because this test runs with CWD = the models
// package dir.
func readRecordingConsentInsertSeqMigration(t *testing.T) (up, down string) {
	t.Helper()
	dir := filepath.Join("..", "..", "migrations")
	upBytes, err := os.ReadFile(filepath.Join(dir, "000023_recording_consent_insert_seq.up.sql"))
	if err != nil {
		t.Fatalf("read 000023 up.sql: %v", err)
	}
	downBytes, err := os.ReadFile(filepath.Join(dir, "000023_recording_consent_insert_seq.down.sql"))
	if err != nil {
		t.Fatalf("read 000023 down.sql: %v", err)
	}
	return string(upBytes), string(downBytes)
}

// TestRecordingConsentMigrationCarriesChecksAndIndexes pins the normative
// extras in the migration file: every RecordingConsentChecks expr and
// RecordingConsentIndexes definition must appear verbatim (they are the Go
// single source — this test fails if the SQL transcription drifts), plus
// the four-state CHECK and the WHY header.
func TestRecordingConsentMigrationCarriesChecksAndIndexes(t *testing.T) {
	up, down := readRecordingConsentMigration(t)
	for _, chk := range RecordingConsentChecks {
		want := "CONSTRAINT " + chk.Name + " CHECK (" + chk.Expr + ")"
		if !strings.Contains(up, want) {
			t.Errorf("up.sql missing %q", want)
		}
	}
	for _, idx := range RecordingConsentIndexes {
		if !strings.Contains(up, "CREATE INDEX IF NOT EXISTS "+idx.Name) {
			t.Errorf("up.sql missing CREATE INDEX for %q", idx.Name)
		}
		want := "tenant_template." + idx.Table + " " + idx.Columns
		if !strings.Contains(up, want) {
			t.Errorf("up.sql missing index target %q", want)
		}
	}
	for _, want := range []string{
		"000022_recording_consent",
		"TKT-180",
		"WHY",
		"consent_status  TEXT NOT NULL DEFAULT 'pending'",
		"consent_expires_at TIMESTAMPTZ NOT NULL",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("up.sql missing %q", want)
		}
	}
	// The interim stores consent state only: no ciphertext, no wrapped key
	// blob, no object ref, no deleter/tombstone/reconciler columns. Those
	// land with the full lifecycle (TKT-180, after the interim).
	block := strings.ToLower(migrationTableBlock(up, "recording_artifacts"))
	for _, forbidden := range []string{
		"ciphertext", "wrapped_key", "object_ref", "tombstone",
		"deleted_at", "purge", "sealed", "dek", "kek", "trk",
	} {
		if strings.Contains(block, forbidden) {
			t.Errorf("up.sql recording_artifacts block must not mention %q — interim stores consent state only", forbidden)
		}
	}
	// Down migration drops exactly the consent table, nothing else.
	if !strings.Contains(down, "DROP TABLE IF EXISTS tenant_template.recording_artifacts") {
		t.Error("down.sql missing DROP for recording_artifacts")
	}
	for _, line := range strings.Split(strings.ToLower(down), "\n") {
		if strings.Contains(line, "drop") && !strings.Contains(line, "recording_artifacts") && !strings.HasPrefix(strings.TrimSpace(line), "--") {
			t.Errorf("down.sql must not drop anything but recording_artifacts: %q", line)
		}
	}
}

// TestRecordingConsentStatusesMatchCheck pins that the Go vocabulary and
// the stored CHECK cannot disagree: every constant appears in the CHECK
// expression and the CHECK admits nothing else. A status a writer can
// produce but the CHECK rejects (or vice versa) is a fail-open seam.
func TestRecordingConsentStatusesMatchCheck(t *testing.T) {
	if len(RecordingConsentStatuses) != 4 {
		t.Fatalf("RecordingConsentStatuses has %d entries, want 4", len(RecordingConsentStatuses))
	}
	if len(RecordingConsentChecks) != 1 {
		t.Fatalf("RecordingConsentChecks has %d entries, want 1 (consent_status)", len(RecordingConsentChecks))
	}
	expr := RecordingConsentChecks[0].Expr
	for _, status := range RecordingConsentStatuses {
		if !strings.Contains(expr, "'"+status+"'") {
			t.Errorf("CHECK expr %q does not admit status %q", expr, status)
		}
	}
	// Count the literals: exactly the four spellings, nothing else. Each
	// SQL string literal contributes two quote characters.
	if got := strings.Count(expr, "'") / 2; got != len(RecordingConsentStatuses) {
		t.Errorf("CHECK expr %q carries %d literals, want %d — an unlisted status would be admitted by the DB but denied (or not) by Go", expr, got, len(RecordingConsentStatuses))
	}
	// The constants themselves are the single spelling source.
	for status, want := range map[string]string{
		RecordingConsentPending:   "pending",
		RecordingConsentGranted:   "granted",
		RecordingConsentDeclined:  "declined",
		RecordingConsentWithdrawn: "withdrawn",
	} {
		if status != want {
			t.Errorf("consent status constant = %q, want %q", status, want)
		}
	}
}
