// Production Bun adapters for the ADR-040 D7 Step 2 approval-send
// seams (TKT-331f interfaces, TKT-331k production wiring).
//
// ApprovalSubmissions and ApprovalTokens are tenant-schema tables
// (provider_evidence_submissions, TKT-331a; provider_redemption_tokens,
// TKT-331e) with no tenancy column of their own: the schema-scoped
// *bun.DB handle IS the tenancy boundary, exactly as in
// providerjourney's BunVerificationWriter / BunAutoReleaseWriter.
// Every statement carries an explicit column list, never SELECT *.
// The token store commits rotation + fresh-row insert in ONE
// transaction, after the caller's successful send (stage-then-commit
// in approval_send.go): prior unconsumed rows for the
// submission_key get consumed_at = now and exactly one fresh row
// lands with consumed_at NULL. Only the SHA-256 hex hash is stored —
// the bare token never reaches this file.
package journey

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/csprng/core/internal/models"
	"github.com/uptrace/bun"
)

// BunApprovalSubmissionStore is the production ApprovalSubmissionStore:
// one pending record read on the tenant handle.
type BunApprovalSubmissionStore struct{ db *bun.DB }

// NewBunApprovalSubmissionStore binds the store to a tenant-scoped
// handle (the caller closes it).
func NewBunApprovalSubmissionStore(db *bun.DB) *BunApprovalSubmissionStore {
	return &BunApprovalSubmissionStore{db: db}
}

// Compile-time conformance: the bun store satisfies the seam.
var _ ApprovalSubmissionStore = (*BunApprovalSubmissionStore)(nil)

// FindPendingSubmission reads the pending record named by
// submissionKey. A missing record is (nil, nil) — the send unit
// treats it as a no-op, never an error and never an oracle.
func (s *BunApprovalSubmissionStore) FindPendingSubmission(ctx context.Context, submissionKey string) (*PendingSubmission, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("journey: approval-send store unavailable")
	}
	var row models.ProviderEvidenceSubmission
	err := s.db.NewSelect().
		Model(&row).
		Column("submission_key", "email_lookup", "encrypted_email", "status").
		Where("submission_key = ?", submissionKey).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("journey: approval-send read pending: %w", err)
	}
	pending := &PendingSubmission{
		SubmissionKey:  row.SubmissionKey,
		EncryptedEmail: row.EncryptedEmail,
		Status:         row.Status,
	}
	if row.EmailLookup != nil {
		pending.EmailLookup = *row.EmailLookup
	}
	return pending, nil
}

// BunApprovalTokenStore is the production ApprovalTokenStore: the
// single-transaction rotation + insert and the minted-row list.
type BunApprovalTokenStore struct{ db *bun.DB }

// NewBunApprovalTokenStore binds the store to a tenant-scoped
// handle (the caller closes it).
func NewBunApprovalTokenStore(db *bun.DB) *BunApprovalTokenStore {
	return &BunApprovalTokenStore{db: db}
}

// Compile-time conformance: the bun store satisfies the seam.
var _ ApprovalTokenStore = (*BunApprovalTokenStore)(nil)

// SQL mirrors providerjourney's auto_release.go raw-SQL shape:
// unqualified tenant tables on the tenant-scoped handle, explicit
// column lists, never SELECT *. The INSERT copies submission_key /
// email_lookup ONLY (TKT-331f pin, ADR-040 round-15: the pending
// record stays the sole requirement-set carrier).
const (
	bunApprovalRotateSQL = `
UPDATE provider_redemption_tokens
SET consumed_at = ?
WHERE submission_key = ? AND consumed_at IS NULL
`
	bunApprovalInsertTokenSQL = `
INSERT INTO provider_redemption_tokens (id, submission_key, email_lookup, token_hash, expires_at, consumed_at, created_at)
VALUES (gen_random_uuid(), ?, ?, ?, ?, NULL, ?)
`
)

// CommitApprovalToken consumes every prior unconsumed row for
// token.SubmissionKey and inserts the one fresh row, atomically.
// A store error rolls back both — no half-rotated state.
func (s *BunApprovalTokenStore) CommitApprovalToken(ctx context.Context, token ApprovalToken, now time.Time) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("journey: approval-send store unavailable")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("journey: approval-send commit begin: %w", err)
	}
	// Roll back on any failure path below; Commit clears this.
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.NewRaw(bunApprovalRotateSQL, now, token.SubmissionKey).Exec(ctx); err != nil {
		return fmt.Errorf("journey: approval-send rotate: %w", err)
	}
	if _, err := tx.NewRaw(bunApprovalInsertTokenSQL, token.SubmissionKey, token.EmailLookup, token.TokenHash, token.ExpiresAt, now).Exec(ctx); err != nil {
		return fmt.Errorf("journey: approval-send insert token: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("journey: approval-send commit: %w", err)
	}
	return nil
}

// TokensForSubmission lists the rows minted for a submission_key
// (test seam; production parity check), oldest first.
func (s *BunApprovalTokenStore) TokensForSubmission(ctx context.Context, submissionKey string) ([]ApprovalToken, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("journey: approval-send store unavailable")
	}
	var rows []models.ProviderRedemptionToken
	err := s.db.NewSelect().
		Model(&rows).
		Column("submission_key", "email_lookup", "token_hash", "expires_at", "consumed_at").
		Where("submission_key = ?", submissionKey).
		Order("created_at ASC").
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("journey: approval-send list tokens: %w", err)
	}
	out := make([]ApprovalToken, 0, len(rows))
	for _, row := range rows {
		out = append(out, ApprovalToken{
			SubmissionKey: row.SubmissionKey,
			EmailLookup:   row.EmailLookup,
			TokenHash:     row.TokenHash,
			ExpiresAt:     row.ExpiresAt,
			ConsumedAt:    row.ConsumedAt,
		})
	}
	return out, nil
}
