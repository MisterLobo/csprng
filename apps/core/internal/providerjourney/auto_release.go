// Automatic release for unregulated verticals (ADR-040 D4/D6,
// policy.ReleaseDecision, TKT-331 parent decision row).
//
// SubmitEvidence on an EMPTY resolved requirement set (tutoring /
// ListNone) is the designed automatic-release trigger: no evidence
// is required, so no human review can add anything — the submission
// is released inline instead of sitting in pending_review forever.
// A NON-empty set keeps the pending_review path exactly as before.
//
// The release is ONE transaction on the tenant handle: create the
// tenant-local user row, the memberships row (six TKT-103e columns,
// verified_requirement_list copied from the pending record's
// requirement_set_key), the providers row (created non-active per
// ADR-038 D6g, then written 'active' in the SAME transaction —
// this transaction is the only writer of 'active' on this path, and
// no other path writes 'active' for an auto-released provider), and
// hard-delete the pending row (no tombstone, no 'released' status).
// Any step failing rolls the whole transaction back: the pending
// row survives untouched and the submission stays reviewable.
//
// Identity: the tenant-local user id is derived deterministically
// from (tenant, email_lookup) so a duplicate submission converges
// on the same membership/provider instead of minting a second pair
// (ON CONFLICT DO NOTHING + idempotent active write). The anchor
// binding is the email_lookup tag carried by the approval-send
// token row (ADR-040 D7 Step 1 store): no anchor row is created
// here — the applicant's mailbox possession is proven only at
// link click (D7 Step 3 ceremony), never at anonymous submission.
// Plaintext email never reaches this file.
package providerjourney

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// AutoReleaseInput is the release transaction's read shape of one
// pending record: only the key, the requirement-set key, and the
// email tag the identity derivation keys on. Evidence values were
// discarded at submission (ADR-040 D3 obligation 3) and are never
// read here.
type AutoReleaseInput struct {
	TenantID          string
	SubmissionKey     string
	RequirementSetKey string
	EmailLookup       string
}

// AutoReleaseWriter is the empty-set release seam: it consumes one
// pending_review record and creates the membership/provider rows
// in a single tenant-handle transaction. A nil writer fails the
// empty-set path closed (UNAVAILABLE) — never silently pending.
type AutoReleaseWriter interface {
	AutoRelease(ctx context.Context, handle *bun.DB, in AutoReleaseInput) error
}

// SQL mirrors the landed enrollment writer in
// authz/tenant_identity_bun.go (insertTenantUserSQL,
// insertTenantMembershipSQL, insertProviderPartyRowSQL) with the
// TKT-103e verified columns added on the membership arm and the
// D6g sole-writer active write on the provider arm. Unqualified
// tenant tables on the tenant-scoped handle; explicit column
// lists; never SELECT *.
const (
	autoReleaseInsertUserSQL = `
INSERT INTO users (id, created_at, updated_at)
VALUES (?, NOW(), NOW())
ON CONFLICT (id) DO NOTHING
`

	autoReleaseInsertMembershipSQL = `
INSERT INTO memberships (user_id, role, granted_at, verification_status, verified_at, verified_requirement_list)
VALUES (?, ?, NOW(), 'verified', ?, ?)
ON CONFLICT (user_id, role) DO NOTHING
`

	autoReleaseInsertProviderSQL = `
INSERT INTO providers (id, user_id, slug, display_name, status, created_at, updated_at)
VALUES (gen_random_uuid(), ?, ?, ?, 'registered', NOW(), NOW())
ON CONFLICT (user_id) DO NOTHING
`

	// The D6g sole-writer rule: this UPDATE, inside the release
	// transaction and nowhere else on this path, writes
	// providers.status = 'active'. Idempotent by user_id, so a
	// duplicate release converges instead of double-minting.
	autoReleaseActivateProviderSQL = `
UPDATE providers
SET status = 'active', updated_at = NOW()
WHERE user_id = ?
`

	autoReleaseDeletePendingSQL = `
DELETE FROM provider_evidence_submissions
WHERE submission_key = ? AND status = 'pending_review'
`
)

// DeriveAutoReleaseUserID derives the tenant-local user id for an
// auto-released submission from (tenant, email_lookup). The tag is
// the server-side HMAC of the applicant's email (sealed at
// intake): deriving from it — never from plaintext — keeps one
// provider per (tenant, email) across duplicate submissions, which
// is what makes duplicate-key behavior idempotent with no double
// membership. The derivation is a convergence key only; the
// anchor ceremony at link click (ADR-040 D7 Step 3) remains the
// identity event.
//
// Delegates to authz.DeriveAutoReleaseUserID, the single source: the
// login mint reproduces this same derivation to find the
// auto-released grant (tenant_provider_identity.go).
func DeriveAutoReleaseUserID(tenantID, emailLookup string) uuid.UUID {
	return authz.DeriveAutoReleaseUserID(tenantID, emailLookup)
}

// autoReleaseSlugForUser mirrors authz.providerSlugForUser
// (tenant_identity_bun.go): 'p_' + the first 12 hex digits of the
// derived user id. Deterministic, so a converged re-release
// derives the same slug and the UNIQUE constraint cannot collide
// with itself.
func autoReleaseSlugForUser(userID uuid.UUID) string {
	const digits = "0123456789abcdef"
	var hex []byte
	for _, b := range userID {
		hex = append(hex, digits[b>>4], digits[b&0x0f])
	}
	return "p_" + string(hex[:12])
}

// BunAutoReleaseWriter is the production AutoReleaseWriter: the
// single-transaction release on the tenant handle, following the
// BunVerificationWriter pattern (tenant-scoped handle, explicit
// columns, errors wrapped as store-unavailable).
type BunAutoReleaseWriter struct{}

// Compile-time conformance: the bun writer satisfies the seam.
var _ AutoReleaseWriter = (*BunAutoReleaseWriter)(nil)

// AutoRelease executes the release transaction: users →
// memberships (verified) → providers (registered, then active in
// the same transaction) → hard-delete the pending record. Any
// failure rolls back everything and returns the error; a pending
// record that is not consumable (absent or not pending_review)
// fails the transaction rather than succeeding as a no-op.
func (w *BunAutoReleaseWriter) AutoRelease(ctx context.Context, handle *bun.DB, in AutoReleaseInput) error {
	if handle == nil {
		return ErrVerificationStoreUnavailable
	}
	if in.SubmissionKey == "" || in.EmailLookup == "" {
		return fmt.Errorf("providerjourney: auto-release needs a submission key and email tag")
	}
	userID := DeriveAutoReleaseUserID(in.TenantID, in.EmailLookup)
	now := time.Now().UTC()

	tx, err := handle.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("providerjourney: auto-release begin: %w", err)
	}
	// Roll back on any failure path below; Commit clears this.
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.NewRaw(autoReleaseInsertUserSQL, userID).Exec(ctx); err != nil {
		return fmt.Errorf("providerjourney: auto-release user: %w", err)
	}
	if _, err := tx.NewRaw(autoReleaseInsertMembershipSQL, userID, string(authz.RoleIndependent), now, in.RequirementSetKey).Exec(ctx); err != nil {
		return fmt.Errorf("providerjourney: auto-release membership: %w", err)
	}
	if _, err := tx.NewRaw(autoReleaseInsertProviderSQL, userID, autoReleaseSlugForUser(userID), "pending").Exec(ctx); err != nil {
		return fmt.Errorf("providerjourney: auto-release provider: %w", err)
	}
	// D6g: the release decision writes 'active' — this
	// transaction is the sole writer of 'active' on this path.
	if _, err := tx.NewRaw(autoReleaseActivateProviderSQL, userID).Exec(ctx); err != nil {
		return fmt.Errorf("providerjourney: auto-release activate: %w", err)
	}
	res, err := tx.NewRaw(autoReleaseDeletePendingSQL, in.SubmissionKey).Exec(ctx)
	if err != nil {
		return fmt.Errorf("providerjourney: auto-release consume pending: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("providerjourney: auto-release consume pending count: %w", err)
	}
	if affected == 0 {
		return errors.New("providerjourney: auto-release pending record not consumable")
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("providerjourney: auto-release commit: %w", err)
	}
	return nil
}
