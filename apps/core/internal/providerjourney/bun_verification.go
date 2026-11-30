package providerjourney

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/policy"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// BunVerificationWriter is the production VerificationWriter: the
// tenant-scoped memberships row (models.TenantMembership) through
// the six TKT-103e columns, on the caller-supplied tenant handle
// (schema tenant_{tid} — the handle IS the tenancy boundary, so no
// tenant_id predicate ever appears). State fields only: evidence
// values have no column and are never written. Statements carry
// explicit column lists, never SELECT *.
type BunVerificationWriter struct{}

// Compile-time conformance: the bun writer satisfies the seam. A
// signature drift fails the build here.
var _ VerificationWriter = (*BunVerificationWriter)(nil)

// LoadVerification reads the memberships row keyed by (user_id,
// role) on the tenant handle and returns its verification state
// plus the membership identifier (the row's user_id — the stable
// half of the composite key; the row carries no surrogate id). A
// missing row is ErrVerificationNotInTenant. A row predating
// verification (NULL verification_status) reads as the registered
// start state.
func (w *BunVerificationWriter) LoadVerification(ctx context.Context, handle *bun.DB, userID, role string) (policy.VerificationState, string, error) {
	if handle == nil {
		return policy.VerificationState{}, "", ErrVerificationStoreUnavailable
	}
	uid, err := uuid.Parse(userID)
	if err != nil {
		return policy.VerificationState{}, "", fmt.Errorf("providerjourney: parse user id: %w", err)
	}
	var row models.TenantMembership
	err = handle.NewSelect().
		Model(&row).
		Column("user_id", "role", "verification_status", "verified_at", "verification_expires_at", "verified_by", "rejection_reason").
		Where("user_id = ? AND role = ?", uid, role).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return policy.VerificationState{}, "", ErrVerificationNotInTenant
	}
	if err != nil {
		return policy.VerificationState{}, "", fmt.Errorf("providerjourney: load verification: %w", err)
	}
	state := policy.VerificationState{
		VerifiedAt:      row.VerifiedAt,
		ExpiresAt:       row.VerificationExpiresAt,
		VerifiedBy:      row.VerifiedBy,
		RejectionReason: row.RejectionReason,
	}
	if row.VerificationStatus == nil || *row.VerificationStatus == "" {
		state.Status = policy.VerificationRegistered
	} else {
		state.Status = policy.VerificationStatus(*row.VerificationStatus)
	}
	return state, row.UserID.String(), nil
}

// SaveVerification writes the transition's state fields onto the
// memberships row keyed by (user_id, role). verified_requirement_list
// is not written: the transition does not set it, so the recorded
// list key is left exactly as the row carries it. Zero rows affected
// means the row vanished mid-call — the generic miss, so a racing
// revocation can never be written through.
func (w *BunVerificationWriter) SaveVerification(ctx context.Context, handle *bun.DB, userID, role string, state policy.VerificationState) error {
	if handle == nil {
		return ErrVerificationStoreUnavailable
	}
	uid, err := uuid.Parse(userID)
	if err != nil {
		return fmt.Errorf("providerjourney: parse user id: %w", err)
	}
	status := string(state.Status)
	res, err := handle.NewUpdate().
		Model((*models.TenantMembership)(nil)).
		Set("verification_status = ?", status).
		Set("verified_at = ?", state.VerifiedAt).
		Set("verification_expires_at = ?", state.ExpiresAt).
		Set("verified_by = ?", state.VerifiedBy).
		Set("rejection_reason = ?", state.RejectionReason).
		Where("user_id = ? AND role = ?", uid, role).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("providerjourney: save verification: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("providerjourney: save verification rows: %w", err)
	}
	if affected == 0 {
		return ErrVerificationNotInTenant
	}
	return nil
}
