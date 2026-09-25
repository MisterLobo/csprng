package recordingconsent

// TKT-180 live-Postgres tests for the consent interim's DB-clock
// guarantees.
//
// CONTRACT: same fail-loudly rule as the other integration tests in this
// repo — these tests REQUIRE the dev DB
// (postgres://csprng:csprng@localhost:5432/csprng?sslmode=require) and
// FAIL EXPLICITLY when it is unreachable. Never t.Skip: a silent skip
// would leave the 24h timeout unenforced while reporting green. Scratch
// schemas only, dropped in Cleanup.
//
// WHAT ONLY A REAL DATABASE CAN PROVE: the hermetic tests in
// consent_db_test.go assert the grant/sweep statements *mention* now();
// this file proves the database *acts* on it. Specifically:
//
//   - a grant issued after the deadline does not land, and the row is
//     forced to declined in the same call (the 24h timeout → declined
//     interim, end to end);
//   - a grant issued inside the window lands and playback then allows;
//   - withdrawal after a grant flips playback to deny (revocation blocks
//     playback) and the row cannot be re-granted;
//   - the sweeper resolves every deadline-passed pending row to declined.
//
// The DB clock is the reference: the test never passes its own clock into
// the SQL guards, which is exactly the property under test.

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/models"
)

// liveDBURL is the dev-DB DSN, hardcoded like the existing integration
// precedents (no env indirection, no fallback).
const liveDBURL = "postgres://csprng:csprng@localhost:5432/csprng?sslmode=require"

// openLiveDB opens the admin (unscoped) Bun handle and fails LOUDLY when
// the dev DB is unreachable.
func openLiveDB(t *testing.T, ctx context.Context) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pgx", liveDBURL)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	if err := sqldb.PingContext(ctx); err != nil {
		_ = sqldb.Close()
		t.Fatalf("dev database unreachable at the hardcoded DSN (fail loudly, never Skip): %v", err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// newLiveTenantSchema provisions a scratch tenant schema carrying the
// consent table. It returns a TENANT-SCOPED handle (search_path set to the
// scratch schema, exactly as production calls these functions — the
// writers carry no schema qualification) plus the admin handle and schema
// name for direct DDL/inspection. The schema is dropped in Cleanup, so
// runs are re-runnable.
func newLiveTenantSchema(t *testing.T, ctx context.Context) (tenantDB, adminDB *bun.DB, schema string) {
	t.Helper()
	adminDB = openLiveDB(t, ctx)
	slug := "itest-" + uuid.NewString()[:8]
	schema, err := models.SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	if err := models.EnsureTenantSchema(ctx, adminDB, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", slug, err)
	}
	t.Cleanup(func() {
		if _, err := adminDB.ExecContext(context.Background(), `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`); err != nil {
			t.Errorf("drop scratch schema %q: %v", schema, err)
		}
	})
	tenantDB, err = models.NewTenantDB(liveDBURL, slug)
	if err != nil {
		t.Fatalf("NewTenantDB(%q): %v", slug, err)
	}
	t.Cleanup(func() { _ = tenantDB.Close() })
	return tenantDB, adminDB, schema
}

// consentRow re-reads one consent row by id for assertions, through the
// tenant-scoped handle.
func consentRow(t *testing.T, ctx context.Context, db *bun.DB, id uuid.UUID) *models.RecordingArtifact {
	t.Helper()
	row := &models.RecordingArtifact{}
	if err := db.NewSelect().Model(row).Where("id = ?", id).Scan(ctx); err != nil {
		t.Fatalf("read consent row %s: %v", id, err)
	}
	return row
}

// TestLiveGrantInsideWindowAllowsThenWithdrawalBlocks is the positive path
// plus revocation: prompt → pending denies, grant → allows, withdraw →
// denies again, and the withdrawn row refuses a re-grant.
func TestLiveGrantInsideWindowAllowsThenWithdrawalBlocks(t *testing.T) {
	ctx := context.Background()
	db, _, _ := newLiveTenantSchema(t, ctx)
	sessionID := uuid.New()
	sub := "sub-live-grant"

	row, err := CreatePrompt(ctx, db, sessionID, sub, time.Now())
	if err != nil {
		t.Fatalf("CreatePrompt: %v", err)
	}
	if row.ConsentStatus != models.RecordingConsentPending {
		t.Errorf("new prompt status = %q, want %q", row.ConsentStatus, models.RecordingConsentPending)
	}
	// The deadline is anchored to the prompt: ~24h out, not now()+something
	// the caller chose.
	if remaining := time.Until(row.ConsentExpiresAt); remaining < 23*time.Hour || remaining > ConsentTimeout {
		t.Errorf("prompt deadline is %v away, want ~24h (anchored to the prompt)", remaining)
	}

	// Unanswered denies, even though the row is inside its window.
	verdict, err := AuthorizePlayback(ctx, db, sessionID, sub, time.Now())
	if err != nil {
		t.Fatalf("AuthorizePlayback (pending): %v", err)
	}
	if verdict.Allow || verdict.Reason != ReasonDeniedPending {
		t.Errorf("pending verdict = %+v, want deny/%s", verdict, ReasonDeniedPending)
	}

	// Grant inside the window lands.
	granted, err := ApplyDecision(ctx, db, row.ID, models.RecordingConsentGranted)
	if err != nil {
		t.Fatalf("ApplyDecision(granted): %v", err)
	}
	if granted.ConsentStatus != models.RecordingConsentGranted {
		t.Fatalf("status after grant = %q, want %q", granted.ConsentStatus, models.RecordingConsentGranted)
	}
	if granted.ConsentedAt == nil {
		t.Error("granted row has no consented_at — a grant without a recorded timestamp must not allow playback")
	}
	verdict, err = AuthorizePlayback(ctx, db, sessionID, sub, time.Now())
	if err != nil {
		t.Fatalf("AuthorizePlayback (granted): %v", err)
	}
	if !verdict.Allow || verdict.Reason != ReasonGranted {
		t.Errorf("granted verdict = %+v, want allow/%s", verdict, ReasonGranted)
	}

	// Withdrawal blocks playback.
	withdrawn, err := ApplyDecision(ctx, db, row.ID, models.RecordingConsentWithdrawn)
	if err != nil {
		t.Fatalf("ApplyDecision(withdrawn): %v", err)
	}
	if withdrawn.ConsentStatus != models.RecordingConsentWithdrawn {
		t.Fatalf("status after withdrawal = %q, want %q", withdrawn.ConsentStatus, models.RecordingConsentWithdrawn)
	}
	verdict, err = AuthorizePlayback(ctx, db, sessionID, sub, time.Now())
	if err != nil {
		t.Fatalf("AuthorizePlayback (withdrawn): %v", err)
	}
	if verdict.Allow || verdict.Reason != ReasonDeniedWithdrawn {
		t.Errorf("withdrawn verdict = %+v, want deny/%s", verdict, ReasonDeniedWithdrawn)
	}

	// A withdrawn consent cannot be re-granted, and the row is unchanged.
	if _, err := ApplyDecision(ctx, db, row.ID, models.RecordingConsentGranted); !errors.Is(err, ErrTransitionIllegal) {
		t.Errorf("re-granting a withdrawn row = %v, want ErrTransitionIllegal", err)
	}
	if got := consentRow(t, ctx, db, row.ID); got.ConsentStatus != models.RecordingConsentWithdrawn {
		t.Errorf("status after the illegal re-grant = %q, want it unchanged at %q", got.ConsentStatus, models.RecordingConsentWithdrawn)
	}
}

// TestLiveGrantAfterDeadlineIsDeclined is the 24h timeout interim, end to
// end: a grant that arrives after the deadline must NOT land, must return
// ErrConsentExpired, and must leave the row in the terminal deny state
// (declined) — never in a limbo where a later call could still grant it.
//
// TWO FIXTURES, because the deadline offset decides the tripwire's
// sensitivity (K6). A grant lands iff the stored deadline beats the
// (possibly widened) guard, i.e. iff the guard's widening exceeds how far
// the fixture was aged:
//
//   - "at the DB-clock instant" (aged by 0s) is the SENSITIVITY fixture.
//     Every widening of any width — 1ms, 1s, 1h — beats it, so it is the
//     live counterpart of the hermetic no-arithmetic pins and is what
//     makes a sub-second widening detectable against a real database. It
//     is deterministic in the deny direction: the deadline is exactly the
//     aging statement's transaction timestamp, and a later statement's
//     now() is never earlier, so `deadline > now()` is false even if the
//     two statements somehow shared a timestamp.
//   - "aged by 1 hour" is the DEEP-EXPIRY fixture: a row far past its
//     deadline must deny too, whatever the guard's exact offset, and a
//     widening measured in hours cannot smuggle a grant past it.
//
// The old fixture aged by exactly `interval '1 second'`, which is the
// worst case for both: a 1s widening lands within measurement noise of
// the fixture, so the mutation's outcome depended on how fast the test
// machine was rather than on the code.
func TestLiveGrantAfterDeadlineIsDeclined(t *testing.T) {
	for _, tc := range []struct {
		name  string
		ageTo string
	}{
		{"deadline at the DB-clock instant", "now()"},
		{"deadline aged by 1 hour", "now() - interval '1 hour'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			db, adminDB, schema := newLiveTenantSchema(t, ctx)
			sessionID := uuid.New()
			sub := "sub-live-expired"

			row, err := CreatePrompt(ctx, db, sessionID, sub, time.Now())
			if err != nil {
				t.Fatalf("CreatePrompt: %v", err)
			}

			// Move the deadline into the past on the DB clock: the test
			// may not pass a caller timestamp into the guard, so it ages
			// the stored row.
			aged, err := adminDB.ExecContext(ctx,
				`UPDATE "`+schema+`".recording_artifacts SET consent_expires_at = `+tc.ageTo+` WHERE id = ?`, row.ID)
			if err != nil {
				t.Fatalf("age the consent deadline: %v", err)
			}
			if n, _ := aged.RowsAffected(); n != 1 {
				t.Fatalf("aged %d rows, want 1", n)
			}

			// The grant must be refused.
			if _, err := ApplyDecision(ctx, db, row.ID, models.RecordingConsentGranted); !errors.Is(err, ErrConsentExpired) {
				t.Errorf("grant after the deadline = %v, want ErrConsentExpired", err)
			}

			// The row is now declined — the terminal deny state.
			got := consentRow(t, ctx, db, row.ID)
			if got.ConsentStatus != models.RecordingConsentDeclined {
				t.Errorf("status after the expired grant = %q, want %q", got.ConsentStatus, models.RecordingConsentDeclined)
			}
			if got.ConsentedAt != nil {
				t.Error("an expired grant recorded consented_at — a refused grant must leave no grant timestamp")
			}
			verdict, err := AuthorizePlayback(ctx, db, sessionID, sub, time.Now())
			if err != nil {
				t.Fatalf("AuthorizePlayback (declined): %v", err)
			}
			if verdict.Allow || verdict.Reason != ReasonDeniedDeclined {
				t.Errorf("declined verdict = %+v, want deny/%s", verdict, ReasonDeniedDeclined)
			}

			// Terminal: no later grant can revive it.
			if _, err := ApplyDecision(ctx, db, row.ID, models.RecordingConsentGranted); !errors.Is(err, ErrTransitionIllegal) {
				t.Errorf("granting an expired-then-declined row = %v, want ErrTransitionIllegal", err)
			}
			if after := consentRow(t, ctx, db, row.ID); after.ConsentStatus != models.RecordingConsentDeclined {
				t.Errorf("status after the second grant = %q, want it to stay %q", after.ConsentStatus, models.RecordingConsentDeclined)
			}
		})
	}
}

// TestLiveSweepResolvesTimeoutToDeclined proves the sweeper: every
// deadline-passed pending row flips to declined, rows inside their window
// are untouched, and re-running is a no-op (idempotent).
func TestLiveSweepResolvesTimeoutToDeclined(t *testing.T) {
	ctx := context.Background()
	db, adminDB, schema := newLiveTenantSchema(t, ctx)

	expiredRow, err := CreatePrompt(ctx, db, uuid.New(), "sub-sweep-expired", time.Now())
	if err != nil {
		t.Fatalf("CreatePrompt (expired): %v", err)
	}
	freshRow, err := CreatePrompt(ctx, db, uuid.New(), "sub-sweep-fresh", time.Now())
	if err != nil {
		t.Fatalf("CreatePrompt (fresh): %v", err)
	}
	if _, err := adminDB.ExecContext(ctx,
		`UPDATE "`+schema+`".recording_artifacts SET consent_expires_at = now() - interval '1 hour' WHERE id = ?`, expiredRow.ID); err != nil {
		t.Fatalf("age the sweep fixture: %v", err)
	}

	swept, err := SweepExpired(ctx, db)
	if err != nil {
		t.Fatalf("SweepExpired: %v", err)
	}
	if swept != 1 {
		t.Errorf("SweepExpired flipped %d rows, want 1", swept)
	}
	if got := consentRow(t, ctx, db, expiredRow.ID); got.ConsentStatus != models.RecordingConsentDeclined {
		t.Errorf("expired pending status = %q, want %q", got.ConsentStatus, models.RecordingConsentDeclined)
	}
	if got := consentRow(t, ctx, db, freshRow.ID); got.ConsentStatus != models.RecordingConsentPending {
		t.Errorf("in-window pending status = %q, want it untouched at %q", got.ConsentStatus, models.RecordingConsentPending)
	}

	// Idempotent: a second sweep finds nothing left to flip.
	again, err := SweepExpired(ctx, db)
	if err != nil {
		t.Fatalf("SweepExpired (re-run): %v", err)
	}
	if again != 0 {
		t.Errorf("re-run of SweepExpired flipped %d rows, want 0", again)
	}
}

// TestLiveTiedCreatedAtResolvesToDeterministicLatest is the F1 regression
// against a REAL database: two prompts for the same (session, participant)
// written in ONE transaction, which is what makes created_at tie — it
// defaults to now(), the transaction timestamp, so both rows carry the
// identical value to the microsecond. Duplicate pairs are legal by design
// (no idempotency key on CreatePrompt), so the tie is reachable.
//
// Before the fix the gate ordered by created_at DESC alone, so the winner
// of this pair was whichever row the plan handed back first: if the
// granted row came back, playback was ALLOWED — a fail-open on the one
// gate that decides distribution. The order key is now consent_seq, the
// DB-owned per-insert sequence, so "latest" is total and reproducible.
//
// Both directions are asserted because "always deny" would also pass a
// fail-closed-looking test while breaking consent:
//   - grant then decline (the hazardous direction) → deny: the newer
//     decline must not be undone by the older grant;
//   - decline then grant (the mirror) → allow: the newer grant is the
//     participant's actual latest decision.
func TestLiveTiedCreatedAtResolvesToDeterministicLatest(t *testing.T) {
	ctx := context.Background()
	db, _, _ := newLiveTenantSchema(t, ctx)
	hazardSession, mirrorSession := uuid.New(), uuid.New()

	// All four prompts in ONE transaction: every row of the pair shares
	// the same created_at, exactly as a saga retry or a double prompt
	// send would produce.
	olderGrant, newerDecline := &models.RecordingArtifact{}, &models.RecordingArtifact{}
	olderDecline, newerGrant := &models.RecordingArtifact{}, &models.RecordingArtifact{}
	err := db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		prompt := func(row *models.RecordingArtifact, sessionID uuid.UUID, sub string) error {
			expiresAt, err := ExpiryFor(time.Now())
			if err != nil {
				return err
			}
			*row = models.RecordingArtifact{
				ID:               uuid.New(),
				SessionID:        sessionID,
				ParticipantSub:   sub,
				ConsentStatus:    models.RecordingConsentPending,
				ConsentExpiresAt: expiresAt,
			}
			_, err = tx.NewInsert().Model(row).Exec(ctx)
			return err
		}
		if err := prompt(olderGrant, hazardSession, "sub-f1-hazard"); err != nil {
			return err
		}
		if err := prompt(newerDecline, hazardSession, "sub-f1-hazard"); err != nil {
			return err
		}
		if err := prompt(olderDecline, mirrorSession, "sub-f1-mirror"); err != nil {
			return err
		}
		return prompt(newerGrant, mirrorSession, "sub-f1-mirror")
	})
	if err != nil {
		t.Fatalf("insert the tied prompt pairs in one transaction: %v", err)
	}

	// The F1 precondition, asserted rather than assumed: created_at ties
	// exactly, and consent_seq is what separates the rows.
	stored := func(row *models.RecordingArtifact) *models.RecordingArtifact {
		return consentRow(t, ctx, db, row.ID)
	}
	hazardOlder, hazardNewer := stored(olderGrant), stored(newerDecline)
	if !hazardOlder.CreatedAt.Equal(hazardNewer.CreatedAt) {
		t.Fatalf("fixture did not reproduce the F1 tie: created_at %v vs %v", hazardOlder.CreatedAt, hazardNewer.CreatedAt)
	}
	if hazardNewer.ConsentSeq <= hazardOlder.ConsentSeq {
		t.Fatalf("insert sequence did not advance within the transaction: %d then %d", hazardOlder.ConsentSeq, hazardNewer.ConsentSeq)
	}
	// And the sequence is strictly increasing per insert on its own:
	// consent_seq must never be supplied by the caller, and two inserts
	// in one transaction still get distinct values.
	if hazardOlder.ConsentSeq == 0 || hazardNewer.ConsentSeq == 0 {
		t.Fatalf("consent_seq was not assigned by the database: %d, %d", hazardOlder.ConsentSeq, hazardNewer.ConsentSeq)
	}

	// Decide the pair: the older row is granted, then the newer declines.
	// The decline is the participant's latest word and must govern.
	if _, err := ApplyDecision(ctx, db, olderGrant.ID, models.RecordingConsentGranted); err != nil {
		t.Fatalf("ApplyDecision(older granted): %v", err)
	}
	if _, err := ApplyDecision(ctx, db, newerDecline.ID, models.RecordingConsentDeclined); err != nil {
		t.Fatalf("ApplyDecision(newer declined): %v", err)
	}
	verdict, err := AuthorizePlayback(ctx, db, hazardSession, "sub-f1-hazard", time.Now())
	if err != nil {
		t.Fatalf("AuthorizePlayback (hazard pair): %v", err)
	}
	if verdict.Allow || verdict.Reason != ReasonDeniedDeclined {
		t.Errorf("tied-created_at pair verdict = %+v, want deny/%s — a tied pair must never resolve to the granted row (F1)", verdict, ReasonDeniedDeclined)
	}

	// The mirror pair, same tie, opposite decision order: the newer grant
	// governs, so a real consent is not swallowed.
	if _, err := ApplyDecision(ctx, db, olderDecline.ID, models.RecordingConsentDeclined); err != nil {
		t.Fatalf("ApplyDecision(older declined): %v", err)
	}
	if _, err := ApplyDecision(ctx, db, newerGrant.ID, models.RecordingConsentGranted); err != nil {
		t.Fatalf("ApplyDecision(newer granted): %v", err)
	}
	verdict, err = AuthorizePlayback(ctx, db, mirrorSession, "sub-f1-mirror", time.Now())
	if err != nil {
		t.Fatalf("AuthorizePlayback (mirror pair): %v", err)
	}
	if !verdict.Allow || verdict.Reason != ReasonGranted {
		t.Errorf("tied-created_at mirror verdict = %+v, want allow/%s — the latest insert governs, not the oldest", verdict, ReasonGranted)
	}

	// Stable across repeats: the same pair must not flip between reads,
	// which is what "reproducible" means for an order that used to be a
	// plan-dependent coin flip.
	for i := 0; i < 5; i++ {
		repeat, err := AuthorizePlayback(ctx, db, hazardSession, "sub-f1-hazard", time.Now())
		if err != nil {
			t.Fatalf("AuthorizePlayback (repeat %d): %v", i, err)
		}
		if repeat.Allow || repeat.Reason != ReasonDeniedDeclined {
			t.Fatalf("repeat %d verdict = %+v, want a stable deny/%s", i, repeat, ReasonDeniedDeclined)
		}
	}
}

// TestLiveAmbiguousInsertOrderDenies is the fail-closed backstop, live: a
// pair whose two newest rows share consent_seq cannot be ordered at all,
// so the gate must deny instead of taking one of them — the granted one
// among them is precisely the F1 fail-open. The writer cannot produce this
// state (the column is NOT NULL UNIQUE and database-assigned), so the test
// forces it the only way it could ever happen: raw SQL that copies one
// row's sequence onto the other, which is what a restored dump or a
// hand-written insert looks like.
func TestLiveAmbiguousInsertOrderDenies(t *testing.T) {
	ctx := context.Background()
	db, adminDB, schema := newLiveTenantSchema(t, ctx)
	sessionID := uuid.New()
	sub := "sub-f1-ambiguous"

	older, err := CreatePrompt(ctx, db, sessionID, sub, time.Now())
	if err != nil {
		t.Fatalf("CreatePrompt (older): %v", err)
	}
	newer, err := CreatePrompt(ctx, db, sessionID, sub, time.Now())
	if err != nil {
		t.Fatalf("CreatePrompt (newer): %v", err)
	}
	if _, err := ApplyDecision(ctx, db, older.ID, models.RecordingConsentGranted); err != nil {
		t.Fatalf("ApplyDecision(older granted): %v", err)
	}
	// Sanity: with distinct sequences the pair is decidable, and the
	// pending newest row denies. Otherwise the forced tie below would
	// prove nothing.
	verdict, err := AuthorizePlayback(ctx, db, sessionID, sub, time.Now())
	if err != nil {
		t.Fatalf("AuthorizePlayback (before the tie): %v", err)
	}
	if verdict.Allow || verdict.Reason != ReasonDeniedPending {
		t.Fatalf("precondition: verdict = %+v, want deny/%s for the newest pending prompt", verdict, ReasonDeniedPending)
	}

	// Force the tie. consent_seq is NOT NULL UNIQUE, so the database
	// itself guarantees the order the gate needs and this state is
	// unreachable while that constraint stands — which is the point.
	// To simulate the two ways it could still happen (a restored dump, a
	// hand-written insert on a schema whose constraint was never
	// applied), the scratch schema drops the constraint first. The scratch
	// schema is dropped in Cleanup, so nothing leaks.
	if _, err := adminDB.ExecContext(ctx,
		`ALTER TABLE "`+schema+`".recording_artifacts DROP CONSTRAINT IF EXISTS recording_artifacts_consent_seq_key`); err != nil {
		t.Fatalf("drop the consent_seq uniqueness on the scratch schema: %v", err)
	}
	newerSeq := storedConsentSeq(t, ctx, db, newer.ID)
	forced, err := adminDB.ExecContext(ctx,
		`UPDATE "`+schema+`".recording_artifacts SET consent_seq = ? WHERE id = ?`, newerSeq, older.ID)
	if err != nil {
		t.Fatalf("force a duplicate consent_seq: %v", err)
	}
	if n, _ := forced.RowsAffected(); n != 1 {
		t.Fatalf("forced tie touched %d rows, want 1", n)
	}
	tiedOlder, tiedNewer := storedConsentSeq(t, ctx, db, older.ID), storedConsentSeq(t, ctx, db, newer.ID)
	if tiedOlder != tiedNewer {
		t.Fatalf("fixture did not tie: consent_seq %d vs %d", tiedOlder, tiedNewer)
	}

	// Now the pair is unorderable. A granted row is present; the gate
	// must still deny, and must not report an allow for a row it cannot
	// identify as the latest.
	verdict, err = AuthorizePlayback(ctx, db, sessionID, sub, time.Now())
	if err != nil {
		t.Fatalf("AuthorizePlayback (tied pair): %v", err)
	}
	if verdict.Allow {
		t.Fatal("gate allowed playback for a pair it cannot order — a tied insert order must deny")
	}
	if verdict.Reason != ReasonDeniedAmbiguous {
		t.Errorf("tied-pair verdict = %+v, want deny/%s", verdict, ReasonDeniedAmbiguous)
	}
}

// storedConsentSeq reads one row's insert sequence directly, through the
// tenant-scoped handle.
func storedConsentSeq(t *testing.T, ctx context.Context, db *bun.DB, id uuid.UUID) int64 {
	t.Helper()
	var seq int64
	if err := db.NewSelect().Model((*models.RecordingArtifact)(nil)).
		Column("consent_seq").Where("id = ?", id).Scan(ctx, &seq); err != nil {
		t.Fatalf("read consent_seq for %s: %v", id, err)
	}
	return seq
}

// TestLiveLatestPromptSupersedesOlderGrant pins latest-governs: a
// re-issued prompt (pending) for the same pair denies even though an older
// granted row exists — the default-deny direction for re-prompting. The
// two prompts are separate transactions here (so created_at would not
// tie); TestLiveTiedCreatedAtResolvesToDeterministicLatest covers the
// same rule in the harder, tied case.
func TestLiveLatestPromptSupersedesOlderGrant(t *testing.T) {
	ctx := context.Background()
	db, _, _ := newLiveTenantSchema(t, ctx)
	sessionID := uuid.New()
	sub := "sub-live-reprompt"

	first, err := CreatePrompt(ctx, db, sessionID, sub, time.Now())
	if err != nil {
		t.Fatalf("CreatePrompt (first): %v", err)
	}
	if _, err := ApplyDecision(ctx, db, first.ID, models.RecordingConsentGranted); err != nil {
		t.Fatalf("ApplyDecision(granted): %v", err)
	}
	verdict, err := AuthorizePlayback(ctx, db, sessionID, sub, time.Now())
	if err != nil {
		t.Fatalf("AuthorizePlayback (granted): %v", err)
	}
	if !verdict.Allow {
		t.Fatalf("expected allow on the granted pair, got %+v", verdict)
	}

	// A fresh prompt for the same pair must not inherit the old grant.
	if _, err := CreatePrompt(ctx, db, sessionID, sub, time.Now()); err != nil {
		t.Fatalf("CreatePrompt (re-prompt): %v", err)
	}
	verdict, err = AuthorizePlayback(ctx, db, sessionID, sub, time.Now())
	if err != nil {
		t.Fatalf("AuthorizePlayback (re-prompted): %v", err)
	}
	if verdict.Allow || verdict.Reason != ReasonDeniedPending {
		t.Errorf("re-prompted verdict = %+v, want deny/%s (a stale grant must not outlive a fresh prompt)", verdict, ReasonDeniedPending)
	}
}

// TestLiveCheckRejectsBogusStatus proves the stored CHECK on the real
// table: a status outside the four-state vocabulary cannot be written even
// by a caller that bypasses the writer (raw SQL), so default-deny cannot
// be defeated by inserting an allow-shaped value directly.
func TestLiveCheckRejectsBogusStatus(t *testing.T) {
	ctx := context.Background()
	_, adminDB, schema := newLiveTenantSchema(t, ctx)

	insert := func(status string) error {
		_, err := adminDB.ExecContext(ctx,
			`INSERT INTO "`+schema+`".recording_artifacts (session_id, participant_sub, consent_status, consent_expires_at) `+
				`VALUES (?, ?, ?, now() + interval '24 hours')`, uuid.New(), "sub-check", status)
		return err
	}

	// Positive control first: a legal status must go through on this exact
	// statement, otherwise the negative cases below could pass merely
	// because the statement is malformed rather than because the CHECK
	// fired.
	for _, status := range models.RecordingConsentStatuses {
		if err := insert(status); err != nil {
			t.Fatalf("positive control: legal consent_status %q rejected: %v", status, err)
		}
	}

	for _, status := range []string{"approved", "GRANTED", "allow", "granted ", "expired"} {
		err := insert(status)
		if err == nil {
			t.Errorf("raw INSERT of consent_status %q succeeded, want a CHECK violation", status)
			continue
		}
		// Name the constraint: an unrelated failure (bad SQL, missing
		// table) must not be mistaken for enforcement.
		if !strings.Contains(err.Error(), "recording_artifacts_consent_status_chk") {
			t.Errorf("consent_status %q: error %q does not name the consent_status CHECK — the row may have failed for another reason", status, err)
		}
	}
}

// TestLiveUnknownParticipantDenies proves the unknown cell against a real
// table: a pair with no consent row at all denies with the missing reason
// and no error.
func TestLiveUnknownParticipantDenies(t *testing.T) {
	ctx := context.Background()
	db, _, _ := newLiveTenantSchema(t, ctx)

	verdict, err := AuthorizePlayback(ctx, db, uuid.New(), "sub-never-prompted", time.Now())
	if err != nil {
		t.Fatalf("AuthorizePlayback (no row) returned an error, want deny without error: %v", err)
	}
	if verdict.Allow || verdict.Reason != ReasonDeniedMissing {
		t.Errorf("verdict for an unprompted participant = %+v, want deny/%s", verdict, ReasonDeniedMissing)
	}
}

// TestLiveDeclineIsTerminal proves an explicit decline denies and cannot
// be upgraded to a grant.
func TestLiveDeclineIsTerminal(t *testing.T) {
	ctx := context.Background()
	db, _, _ := newLiveTenantSchema(t, ctx)
	sessionID := uuid.New()
	sub := "sub-live-declined"

	row, err := CreatePrompt(ctx, db, sessionID, sub, time.Now())
	if err != nil {
		t.Fatalf("CreatePrompt: %v", err)
	}
	if _, err := ApplyDecision(ctx, db, row.ID, models.RecordingConsentDeclined); err != nil {
		t.Fatalf("ApplyDecision(declined): %v", err)
	}
	verdict, err := AuthorizePlayback(ctx, db, sessionID, sub, time.Now())
	if err != nil {
		t.Fatalf("AuthorizePlayback (declined): %v", err)
	}
	if verdict.Allow || verdict.Reason != ReasonDeniedDeclined {
		t.Errorf("declined verdict = %+v, want deny/%s", verdict, ReasonDeniedDeclined)
	}
	if _, err := ApplyDecision(ctx, db, row.ID, models.RecordingConsentGranted); !errors.Is(err, ErrTransitionIllegal) {
		t.Errorf("granting a declined row = %v, want ErrTransitionIllegal", err)
	}
	if got := consentRow(t, ctx, db, row.ID); got.ConsentStatus != models.RecordingConsentDeclined {
		t.Errorf("status after the illegal grant = %q, want it unchanged at %q", got.ConsentStatus, models.RecordingConsentDeclined)
	}
}
