// Package recordingconsent owns the TKT-180 interim: 24h default-deny
// for recording consent (ADR-001 exception (c) conditions, ADR-026 §4
// bounds).
//
// Consent timeout → declined, withdrawn blocks playback, and every
// other non-granted state (pending, declined, unknown, missing row)
// denies. The package has two halves:
//
//   - DecidePlayback / Transition: pure verdict logic, no I/O — the
//     executable definition of default-deny. Any future playback or
//     distribution path MUST route its consent verdict through
//     DecidePlayback (via AuthorizePlayback for the stored shape) so
//     there is exactly one authority (TKT-180 risk: dual authorities).
//   - CreatePrompt / ApplyDecision / SweepExpired / AuthorizePlayback:
//     the consent_status writer against a tenant-scoped *bun.DB. All
//     expiry comparisons run on the DB clock (now()), never on a
//     caller-supplied timestamp, so caller clock skew cannot widen the
//     24h grant window. "Latest prompt wins" is decided by consent_seq
//     (a DB-owned per-insert sequence), not by created_at, which ties
//     within a transaction. Every error path denies: DB errors
//     propagate and AuthorizePlayback maps them to deny.
//
// Fail-closed summary: unknown status → deny; missing row → deny;
// zero times → deny; expired pending grant → row forced to declined +
// ErrConsentExpired; concurrent terminal move → ErrTransitionIllegal;
// CHECK violation at the DB → error, never a silent allow; a pair whose
// newest rows cannot be ordered → deny (denied:ambiguous-order).
package recordingconsent

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/models"
)

// ConsentTimeout is the interim consent-response window: a pending
// consent prompt expires 24h after it is issued, and expiry flips the
// row to declined (default-deny). Named owner of the full lifecycle
// (TKT-180) may narrow this per vertical later; widening it beyond 24h
// weakens the ADR-001(c) interim and needs its own decision row.
const ConsentTimeout = 24 * time.Hour

var (
	// ErrConsentNotFound means no consent row exists for the addressed
	// record. Callers MUST treat this as deny, never as "not yet asked".
	ErrConsentNotFound = errors.New("recordingconsent: consent record not found")

	// ErrTransitionIllegal means the requested consent_status move is
	// not in the interim transition map (including any move out of a
	// terminal state). The row is unchanged.
	ErrTransitionIllegal = errors.New("recordingconsent: illegal consent transition")

	// ErrConsentExpired means a grant landed on a pending row at/past
	// its 24h deadline. The row is forced to declined (terminal deny
	// state) in the same call — there is no limbo state in which an
	// expired pending could later be granted.
	ErrConsentExpired = errors.New("recordingconsent: consent window expired")
)

// allowedTransitions is the interim transition map. granted and
// withdrawn and declined are terminal except granted → withdrawn
// (revocation blocks playback per ADR-026 §4). A pending row may move
// to withdrawn directly (withdraw-before-decision is still deny).
var allowedTransitions = map[string]map[string]bool{
	models.RecordingConsentPending: {
		models.RecordingConsentGranted:   true,
		models.RecordingConsentDeclined:  true,
		models.RecordingConsentWithdrawn: true,
	},
	models.RecordingConsentGranted: {
		models.RecordingConsentWithdrawn: true,
	},
	models.RecordingConsentDeclined:  {},
	models.RecordingConsentWithdrawn: {},
}

// Transition reports whether a consent_status move is legal under the
// interim map. Unknown statuses on either side are illegal (fail
// closed: an unrecognised stored value can never move toward granted).
func Transition(from, to string) error {
	nexts, ok := allowedTransitions[from]
	if !ok {
		return fmt.Errorf("%w: unknown current status %q", ErrTransitionIllegal, from)
	}
	switch to {
	case models.RecordingConsentPending,
		models.RecordingConsentGranted,
		models.RecordingConsentDeclined,
		models.RecordingConsentWithdrawn:
	default:
		return fmt.Errorf("%w: unknown target status %q", ErrTransitionIllegal, to)
	}
	if !nexts[to] {
		return fmt.Errorf("%w: %q -> %q", ErrTransitionIllegal, from, to)
	}
	return nil
}

// Verdict is the deny-by-default playback decision. Allow is true in
// exactly one case (granted with a recorded grant timestamp); every
// other input denies with a machine-readable Reason.
type Verdict struct {
	Allow  bool
	Reason string
}

// Deny reasons. Allow carries ReasonGranted.
const (
	ReasonGranted         = "granted"
	ReasonDeniedPending   = "denied:pending"
	ReasonDeniedExpired   = "denied:expired"
	ReasonDeniedDeclined  = "denied:declined"
	ReasonDeniedWithdrawn = "denied:withdrawn"
	ReasonDeniedUnknown   = "denied:unknown-status"
	ReasonDeniedMissing   = "denied:not-found"
	ReasonDeniedBadTime   = "denied:invalid-time"
	// ReasonDeniedAmbiguous is returned when the newest rows for a pair
	// cannot be ordered at all (they share the insert-sequence value, so
	// "latest wins" has no answer). Refusing is the only safe reading:
	// picking one of them could be the granted one by luck.
	ReasonDeniedAmbiguous = "denied:ambiguous-order"
)

// DecidePlayback is the single authority for "may this recording be
// distributed/played back". Default-deny: only granted (with a
// non-zero grant timestamp proving the grant was recorded) allows.
// Pending denies even inside the 24h window — unanswered is ungranted.
// Expired pending, declined, withdrawn, unknown statuses, missing
// grant timestamps, and unusable clock readings all deny.
//
// now is explicit for testability; production callers pass the server
// clock (AuthorizePlayback does). A zero now denies rather than
// falling back to wall time — fail closed on clock failure.
func DecidePlayback(status string, consentedAt, expiresAt, now time.Time) Verdict {
	if now.IsZero() {
		return Verdict{Reason: ReasonDeniedBadTime}
	}
	switch status {
	case models.RecordingConsentGranted:
		if consentedAt.IsZero() {
			return Verdict{Reason: ReasonDeniedBadTime}
		}
		return Verdict{Allow: true, Reason: ReasonGranted}
	case models.RecordingConsentPending:
		if expiresAt.IsZero() || !now.Before(expiresAt) {
			return Verdict{Reason: ReasonDeniedExpired}
		}
		return Verdict{Reason: ReasonDeniedPending}
	case models.RecordingConsentDeclined:
		return Verdict{Reason: ReasonDeniedDeclined}
	case models.RecordingConsentWithdrawn:
		return Verdict{Reason: ReasonDeniedWithdrawn}
	default:
		return Verdict{Reason: ReasonDeniedUnknown}
	}
}

// Expired reports whether a pending consent row is at/past its 24h
// deadline at now. Non-pending rows are never "expired" (their fate is
// already terminal); a zero deadline on a pending row counts as
// expired — a prompt with no window grants nothing.
func Expired(status string, expiresAt, now time.Time) bool {
	if status != models.RecordingConsentPending {
		return false
	}
	return expiresAt.IsZero() || !now.Before(expiresAt)
}

// ExpiryFor returns the deadline for a prompt issued at promptedAt.
// A zero promptedAt is a caller bug: it returns the zero time (which
// Expired/DecidePlayback treat as expired/deny) plus an error, so the
// writer refuses to store an open-ended prompt.
func ExpiryFor(promptedAt time.Time) (time.Time, error) {
	if promptedAt.IsZero() {
		return time.Time{}, fmt.Errorf("recordingconsent: prompt time is zero")
	}
	return promptedAt.Add(ConsentTimeout), nil
}

// CreatePrompt stores a pending consent prompt for one (session,
// participant) pair with a 24h deadline derived from promptedAt. The
// caller supplies promptedAt (the saga's prompt-send time) so the
// window is anchored to the prompt, not to the INSERT clock.
func CreatePrompt(ctx context.Context, db *bun.DB, sessionID uuid.UUID, participantSub string, promptedAt time.Time) (*models.RecordingArtifact, error) {
	if db == nil {
		return nil, fmt.Errorf("recordingconsent: nil DB")
	}
	if sessionID == uuid.Nil {
		return nil, fmt.Errorf("recordingconsent: session id is zero")
	}
	if participantSub == "" {
		return nil, fmt.Errorf("recordingconsent: participant sub is empty")
	}
	expiresAt, err := ExpiryFor(promptedAt)
	if err != nil {
		return nil, err
	}
	row := &models.RecordingArtifact{
		ID:               uuid.New(),
		SessionID:        sessionID,
		ParticipantSub:   participantSub,
		ConsentStatus:    models.RecordingConsentPending,
		ConsentExpiresAt: expiresAt,
	}
	if _, err := db.NewInsert().Model(row).Exec(ctx); err != nil {
		return nil, fmt.Errorf("recordingconsent: insert prompt: %w", err)
	}
	return row, nil
}

// ApplyDecision moves one consent row to the target status. The update
// is compare-and-swap on (id, current status) so a concurrent terminal
// move cannot be overwritten; zero affected rows surface as
// ErrTransitionIllegal (fail closed, row unchanged).
//
// The grant path enforces the 24h window on the DB clock
// (consent_expires_at > now() in the UPDATE predicate), so caller
// clock skew cannot widen it. A grant landing on an expired pending
// flips the row to declined in the same call and returns
// ErrConsentExpired — the row ends in a terminal deny state, never in
// limbo. Grant and terminal-move timestamps come from the DB clock
// (now()), same source as the guard.
func ApplyDecision(ctx context.Context, db *bun.DB, id uuid.UUID, to string) (*models.RecordingArtifact, error) {
	if db == nil {
		return nil, fmt.Errorf("recordingconsent: nil DB")
	}
	if id == uuid.Nil {
		return nil, fmt.Errorf("recordingconsent: consent id is zero")
	}
	current := &models.RecordingArtifact{ID: id}
	if err := db.NewSelect().Model(current).Where("id = ?", id).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrConsentNotFound
		}
		return nil, fmt.Errorf("recordingconsent: load consent: %w", err)
	}
	if err := Transition(current.ConsentStatus, to); err != nil {
		return nil, err
	}

	if to == models.RecordingConsentGranted {
		res, err := grantUnexpiredQuery(db, id).Exec(ctx)
		if err != nil {
			return nil, fmt.Errorf("recordingconsent: grant consent: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return nil, fmt.Errorf("recordingconsent: grant consent rows: %w", err)
		}
		if affected == 1 {
			return loadConsent(ctx, db, id)
		}
		// Zero rows: the pending expired (or raced to terminal) under
		// the DB clock. Re-read to tell the two apart; either way the
		// grant did NOT land.
		after, err := loadConsent(ctx, db, id)
		if err != nil {
			return nil, err
		}
		if after.ConsentStatus == models.RecordingConsentPending {
			if _, err := expirePendingQuery(db, id).Exec(ctx); err != nil {
				return nil, fmt.Errorf("recordingconsent: expire consent: %w", err)
			}
			return nil, ErrConsentExpired
		}
		return nil, fmt.Errorf("%w: row moved to %q", ErrTransitionIllegal, after.ConsentStatus)
	}

	res, err := moveStatusQuery(db, id, current.ConsentStatus, to).Exec(ctx)
	if err != nil {
		return nil, fmt.Errorf("recordingconsent: move consent to %q: %w", to, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("recordingconsent: move consent rows: %w", err)
	}
	if affected != 1 {
		return nil, fmt.Errorf("%w: concurrent move", ErrTransitionIllegal)
	}
	return loadConsent(ctx, db, id)
}

// SweepExpired flips every pending row at/past its deadline to
// declined on the DB clock and returns the flipped count. Idempotent:
// re-runs match zero rows. The background reconciler (full lifecycle,
// TKT-180) calls this; the interim may also call it after each saga
// timeout so no expired pending lingers.
func SweepExpired(ctx context.Context, db *bun.DB) (int64, error) {
	if db == nil {
		return 0, fmt.Errorf("recordingconsent: nil DB")
	}
	res, err := sweepExpiredQuery(db).Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("recordingconsent: sweep expired: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("recordingconsent: sweep expired rows: %w", err)
	}
	return n, nil
}

// AuthorizePlayback loads the latest consent row for one (session,
// participant) pair and returns its DecidePlayback verdict. Latest
// governs: a re-issued prompt supersedes an older row (a stale granted
// under a fresh pending denies — default-deny direction). No row →
// deny (ReasonDeniedMissing), nil error: unknown is denied, not
// errored. Any DB error → deny PLUS the error: the caller must not
// play back and must surface the failure.
//
// "Latest" is decided by consent_seq, the DB-owned per-insert sequence
// (BIGSERIAL): strictly increasing per insert, so it is a total order
// even when created_at ties (created_at is the TRANSACTION timestamp,
// so two prompts written in one transaction tie exactly — F1). Two rows
// that share a consent_seq value cannot be ordered at all, so instead
// of picking one — which could be the granted one by luck — the gate
// denies with ReasonDeniedAmbiguous. The sequence is UNIQUE, so the
// writer cannot produce that state; the branch is the fail-closed
// backstop for a forced duplicate (hand-written SQL, a restored dump).
//
// A tenant schema that predates the 000023 column is fail-closed too:
// the lookup errors on the missing column, and every error path here
// denies and surfaces the failure rather than falling back to an
// unordered read.
func AuthorizePlayback(ctx context.Context, db *bun.DB, sessionID uuid.UUID, participantSub string, now time.Time) (Verdict, error) {
	if db == nil {
		return Verdict{Reason: ReasonDeniedBadTime}, fmt.Errorf("recordingconsent: nil DB")
	}
	if sessionID == uuid.Nil || participantSub == "" {
		return Verdict{Reason: ReasonDeniedMissing}, nil
	}
	rows := []*models.RecordingArtifact{}
	if err := authorizePlaybackQuery(db, sessionID, participantSub).Scan(ctx, &rows); err != nil {
		return Verdict{Reason: ReasonDeniedBadTime}, fmt.Errorf("recordingconsent: load consent: %w", err)
	}
	if len(rows) == 0 {
		return Verdict{Reason: ReasonDeniedMissing}, nil
	}
	// Ambiguity check: the query returns the two newest rows so a tied
	// insert order is visible. rows[0] is the latest (ORDER BY
	// consent_seq DESC); an equal consent_seq means "latest" is
	// undefined, and the only safe verdict is deny.
	if len(rows) > 1 && rows[0].ConsentSeq == rows[1].ConsentSeq {
		return Verdict{Reason: ReasonDeniedAmbiguous}, nil
	}
	row := rows[0]
	var consentedAt time.Time
	if row.ConsentedAt != nil {
		consentedAt = *row.ConsentedAt
	}
	return DecidePlayback(row.ConsentStatus, consentedAt, row.ConsentExpiresAt, now), nil
}

// loadConsent re-reads one row by id (fail-closed helper: any error,
// including disappearance mid-call, propagates and the caller denies).
func loadConsent(ctx context.Context, db *bun.DB, id uuid.UUID) (*models.RecordingArtifact, error) {
	row := &models.RecordingArtifact{ID: id}
	if err := db.NewSelect().Model(row).Where("id = ?", id).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrConsentNotFound
		}
		return nil, fmt.Errorf("recordingconsent: reload consent: %w", err)
	}
	return row, nil
}

// The query builders below are factored so hermetic tests pin the
// exact SQL (DB-clock guards, CAS predicates) without a database; the
// Exec paths above use them verbatim.

// grantUnexpiredQuery grants a pending row only while the DB clock is
// still inside the 24h window; expiry is enforced by the predicate,
// not by any caller timestamp.
func grantUnexpiredQuery(db *bun.DB, id uuid.UUID) *bun.UpdateQuery {
	return db.NewUpdate().
		Model((*models.RecordingArtifact)(nil)).
		Set("consent_status = ?", models.RecordingConsentGranted).
		Set("consented_at = now()").
		Set("updated_at = now()").
		Where("id = ?", id).
		Where("consent_status = ?", models.RecordingConsentPending).
		Where("consent_expires_at > now()")
}

// moveStatusQuery is the CAS terminal move (decline/withdraw): exactly
// one row only if it still holds the observed status.
func moveStatusQuery(db *bun.DB, id uuid.UUID, from, to string) *bun.UpdateQuery {
	return db.NewUpdate().
		Model((*models.RecordingArtifact)(nil)).
		Set("consent_status = ?", to).
		Set("updated_at = now()").
		Where("id = ?", id).
		Where("consent_status = ?", from)
}

// expirePendingQuery forces an expired pending to declined (the
// ErrConsentExpired path and the sweeper share it).
func expirePendingQuery(db *bun.DB, id uuid.UUID) *bun.UpdateQuery {
	return moveStatusQuery(db, id, models.RecordingConsentPending, models.RecordingConsentDeclined)
}

// sweepExpiredQuery flips every deadline-passed pending to declined on
// the DB clock.
func sweepExpiredQuery(db *bun.DB) *bun.UpdateQuery {
	return db.NewUpdate().
		Model((*models.RecordingArtifact)(nil)).
		Set("consent_status = ?", models.RecordingConsentDeclined).
		Set("updated_at = now()").
		Where("consent_status = ?", models.RecordingConsentPending).
		Where("consent_expires_at <= now()")
}

// authorizePlaybackQuery selects the newest row for one (session,
// participant) pair — newest by consent_seq, the DB-owned per-insert
// sequence, which is strictly increasing and therefore a TOTAL order
// (created_at is the transaction timestamp and ties within a
// transaction: F1). It returns the two newest rows, not one, so
// AuthorizePlayback can see a tied insert order and fail closed on it
// instead of taking the first row the plan happens to hand back.
func authorizePlaybackQuery(db *bun.DB, sessionID uuid.UUID, participantSub string) *bun.SelectQuery {
	return db.NewSelect().
		Model((*models.RecordingArtifact)(nil)).
		Where("session_id = ?", sessionID).
		Where("participant_sub = ?", participantSub).
		Order("consent_seq DESC").
		Limit(2)
}
