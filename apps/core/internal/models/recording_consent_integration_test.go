package models

// TKT-180 live-Postgres tests for the recording consent interim.
//
// CONTRACT: same as tenant_integration_test.go — these tests REQUIRE the
// dev DB (postgres://csprng:csprng@localhost:5432/csprng?sslmode=require)
// and FAIL EXPLICITLY when it is unreachable. Scratch schemas only,
// dropped in Cleanup. Helpers (openItestDB, randomScratchSlug,
// dropScratchSchemaAfter, quoteIdent) live in tenant_integration_test.go.
//
// WHAT THIS BUYS over the hermetic tests in recording_consent_test.go:
// the hermetic tests can only prove the Go CHECK/index *declarations*
// are wired into EnsureTenantSchema. This file proves the database
// actually rejects a bogus consent_status and accepts the four legal
// ones on a REAL tenant schema — i.e. that default-deny is a stored
// constraint, not a Go-side convention. If the model were left
// unregistered in TenantModels, every assertion here fails on the
// missing table.

import (
	"context"

	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// recordingConsentConstraintNames mirrors RecordingConsentChecks so a
// failure names the exact missing constraint.
var recordingConsentConstraintNames = map[string][]string{
	"recording_artifacts": {
		"recording_artifacts_consent_status_chk",
	},
}

// TestRecordingConsentCheckAndIndexesEnforcedLive proves the interim
// contract exists on a REAL per-tenant table: the consent_status CHECK is
// present and rejects every unlisted spelling, all four legal statuses are
// accepted, a NULL deadline is rejected, and both indexes exist.
func TestRecordingConsentCheckAndIndexesEnforcedLive(t *testing.T) {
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

	// (a) The table the whole interim depends on actually exists on the
	// tenant schema — the regression this slice's registration fixes.
	if !listTables(t, ctx, db, schema)["recording_artifacts"] {
		t.Fatalf("schema %q has no recording_artifacts table; TenantModels registration is missing", schema)
	}
	assertPublicHasNoTenantTables(t, ctx, db)

	// (b) Every declared CHECK exists in pg_constraint.
	for table, names := range recordingConsentConstraintNames {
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

	// (c) Both indexes exist in pg_indexes on the right table.
	for _, idx := range RecordingConsentIndexes {
		var got string
		if err := db.QueryRowContext(ctx,
			`SELECT tablename FROM pg_indexes WHERE schemaname = ? AND indexname = ?`,
			schema, idx.Name).Scan(&got); err != nil {
			t.Fatalf("probe index %q: %v", idx.Name, err)
		}
		if got != idx.Table {
			t.Errorf("index %q lives on %q, want %q", idx.Name, got, idx.Table)
		}
	}

	insert := func(t *testing.T, status string) error {
		t.Helper()
		_, err := db.ExecContext(ctx,
			`INSERT INTO `+qs+`.recording_artifacts (session_id, participant_sub, consent_status, consent_expires_at) `+
				`VALUES (?, ?, ?, now() + interval '24 hours')`,
			uuid.New(), "sub-negative", status)
		return err
	}

	// (d) Every legal status is accepted — a CHECK that rejected a
	// legitimate state would be a self-inflicted denial of service.
	for _, status := range RecordingConsentStatuses {
		if err := insert(t, status); err != nil {
			t.Errorf("legal consent_status %q rejected by the database: %v", status, err)
		}
	}

	// (e) Every UNLISTED status is rejected. This is the fail-closed
	// proof at the storage layer: default-deny is enforced by the
	// database, so a writer bug cannot store an allow-shaped value.
	for _, status := range []string{
		"approved", "GRANTED", "granted ", "granted;", "allow", "deny",
		"expired", "unknown", "consented", "revoked", "",
	} {
		err := insert(t, status)
		if err == nil {
			t.Errorf("consent_status %q was accepted, want CHECK violation", status)
			continue
		}
		if !strings.Contains(err.Error(), "violates check constraint") {
			t.Errorf("consent_status %q: error %q does not mention a check-constraint violation", status, err)
		}
	}

	// (f) A NULL deadline is rejected: a prompt with no window grants
	// nothing, so the column is NOT NULL (recordingconsent.ExpiryFor
	// refuses to write one).
	if _, err := db.ExecContext(ctx,
		`INSERT INTO `+qs+`.recording_artifacts (session_id, participant_sub, consent_status, consent_expires_at) `+
			`VALUES (?, 'sub-nulldeadline', 'pending', NULL)`, uuid.New()); err == nil {
		t.Error("consent_expires_at NULL was accepted, want NOT NULL violation")
	} else if !strings.Contains(err.Error(), "null value") {
		t.Errorf("NULL deadline: error %q does not mention a NOT NULL violation", err)
	}

	// (g) The default is pending — a row inserted without an explicit
	// status is unanswered, therefore denied, never implicitly granted.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO `+qs+`.recording_artifacts (session_id, participant_sub, consent_expires_at) `+
			`VALUES (?, 'sub-default', now() + interval '24 hours')`, uuid.New()); err != nil {
		t.Fatalf("insert row relying on the status default: %v", err)
	}
	var defaultStatus string
	if err := db.QueryRowContext(ctx,
		`SELECT consent_status FROM `+qs+`.recording_artifacts WHERE participant_sub = ?`,
		"sub-default").Scan(&defaultStatus); err != nil {
		t.Fatalf("read defaulted consent_status: %v", err)
	}
	if defaultStatus != RecordingConsentPending {
		t.Errorf("defaulted consent_status = %q, want %q (a row must never default to consent)", defaultStatus, RecordingConsentPending)
	}
}

// TestRecordingConsentInsertSeqAssignedPerInsertLive proves on a REAL
// tenant schema that the ordering column (000023, BIGSERIAL) behaves as
// the playback gate depends on: the database assigns it per INSERT, the
// values strictly increase, two inserts in ONE transaction — which is
// where created_at ties — still get distinct values, and the UNIQUE
// constraint rejects a duplicate outright.
//
// This is the live half of the model≡SQL transcription: Bun renders
// BIGSERIAL from struct tags, and only a real CREATE TABLE can show
// whether the column came out with a working sequence default, a
// NOT NULL, and a uniqueness guarantee. A drift here (for example a
// user `type:` tag suppressing the serial rendering) leaves the column
// default-less, and every insert that omits it fails.
func TestRecordingConsentInsertSeqAssignedPerInsertLive(t *testing.T) {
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

	// Two inserts in one transaction, created_at identical by
	// construction: this is the F1 condition, and consent_seq is what
	// separates the rows.
	type inserted struct {
		id        uuid.UUID
		createdAt time.Time
		seq       int64
	}
	rows := make([]inserted, 0, 2)
	qualified := qs + "." + quoteIdent("recording_artifacts")
	err = db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for i := 0; i < 2; i++ {
			row := &RecordingArtifact{
				ID:               uuid.New(),
				SessionID:        uuid.New(),
				ParticipantSub:   "sub-seq",
				ConsentStatus:    RecordingConsentPending,
				ConsentExpiresAt: time.Now().Add(24 * time.Hour),
			}
			// The admin handle has no tenant search_path, so the insert is
			// schema-qualified exactly as EnsureTenantSchema writes it.
			if _, err := tx.NewInsert().Model(row).ModelTableExpr(qualified).Returning("consent_seq").Exec(ctx); err != nil {
				return err
			}
			rows = append(rows, inserted{id: row.ID, createdAt: row.CreatedAt, seq: row.ConsentSeq})
		}
		return nil
	})
	if err != nil {
		t.Fatalf("insert two prompts in one transaction: %v", err)
	}
	if !rows[0].createdAt.Equal(rows[1].createdAt) {
		t.Errorf("fixture did not tie created_at (%v vs %v) — the F1 condition must be reproduced here", rows[0].createdAt, rows[1].createdAt)
	}
	if rows[0].seq == 0 || rows[1].seq == 0 {
		t.Errorf("consent_seq was not assigned by the database: %d, %d", rows[0].seq, rows[1].seq)
	}
	if rows[1].seq <= rows[0].seq {
		t.Errorf("consent_seq did not strictly increase per insert: %d then %d", rows[0].seq, rows[1].seq)
	}

	// The stored shape, straight from the catalog: BIGINT NOT NULL with a
	// nextval default and a UNIQUE constraint. This is what makes the
	// gate's ordering total rather than a coin flip.
	var dataType, columnDefault, nullable string
	if err := db.QueryRowContext(ctx,
		`SELECT data_type, is_nullable, column_default FROM information_schema.columns
		 WHERE table_schema = ? AND table_name = 'recording_artifacts' AND column_name = 'consent_seq'`,
		schema).Scan(&dataType, &nullable, &columnDefault); err != nil {
		t.Fatalf("probe the consent_seq column: %v", err)
	}
	if dataType != "bigint" {
		t.Errorf("consent_seq data_type = %q, want %q", dataType, "bigint")
	}
	if nullable != "NO" {
		t.Errorf("consent_seq is_nullable = %q, want %q — an unorderable row has no place in a total order", nullable, "NO")
	}
	if !strings.Contains(columnDefault, "nextval") {
		t.Errorf("consent_seq column_default = %q, want a nextval(...) sequence default", columnDefault)
	}
	var uniqueCount int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM pg_constraint c JOIN pg_class t ON t.oid = c.conrelid
		 JOIN pg_namespace n ON n.oid = t.relnamespace
		 WHERE n.nspname = ? AND t.relname = 'recording_artifacts' AND c.contype = 'u'
		   AND pg_get_constraintdef(c.oid) LIKE '%consent_seq%'`,
		schema).Scan(&uniqueCount); err != nil {
		t.Fatalf("probe the consent_seq uniqueness: %v", err)
	}
	if uniqueCount != 1 {
		t.Errorf("UNIQUE constraints covering consent_seq = %d, want 1 (the database must reject a duplicate insert order)", uniqueCount)
	}

	// And the constraint bites: forcing a duplicate is refused outright,
	// so the gate's ambiguity branch is a backstop, not the normal path.
	if _, err := db.ExecContext(ctx,
		`UPDATE `+qs+`.recording_artifacts SET consent_seq = ? WHERE id = ?`,
		rows[1].seq, rows[0].id); err == nil {
		t.Error("a duplicate consent_seq was accepted, want a unique-constraint violation")
	} else if !strings.Contains(err.Error(), "recording_artifacts_consent_seq_key") &&
		!strings.Contains(err.Error(), "duplicate key value") {
		t.Errorf("duplicate consent_seq error %q does not name the unique constraint", err)
	}
}
