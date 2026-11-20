// TKT-368g / ADR-049 D4(iii)/(vi) — the production TransitionStore over one
// Bun handle. Every statement (CAS, receipt insert, outbox insert, signer call)
// uses the CALLER's context: a request deadline or cancellation reaches the
// whole transaction. The CAS predicate below is the seam's own single-handle
// definition; the site named in the ticket (store_bun_adapter.go) is untouched.
package journey

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/uptrace/bun"
)

// casStatusSQL is the byte-pinned predecessor predicate of the combined seam.
//
//	UPDATE tenants SET status = $new WHERE id = $id AND status = $predecessor
const casStatusSQL = `UPDATE public.tenants SET status = ?, updated_at = now() WHERE id = ? AND status = ?`

const insertD9AuditSQL = `
INSERT INTO public.platform_audit_log (
    version, action, actor_type, actor_id, resource_type, resource_id,
    outcome, metadata, signature, signer_kid, tenant_id
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id`

const insertD9OutboxSQL = `
INSERT INTO public.platform_audit_log_outbox (audit_log_id, tenant_id, event_type, payload)
VALUES (?, ?, ?, ?)`

// AuditSigner signs a mask-only receipt row inside the producing transaction.
// The composition root wires the platform Transit signer; a nil signer is a
// wiring error and the store refuses to boot (fail-closed, no unsigned row).
type AuditSigner func(ctx context.Context, row D9AuditRow) (signature, kid string, err error)

// BunTransitionStore is the production TransitionStore over one *bun.DB. Each
// Begin opens a single bun.Tx that carries both the CAS status write and the
// mask-only receipt rows through Commit.
type BunTransitionStore struct {
	db   *bun.DB
	sign AuditSigner
}

var _ TransitionStore = (*BunTransitionStore)(nil)

// NewBunTransitionStore constructs the production seam. A nil db or signer is
// refused — an unsigned receipt is not an audit row.
func NewBunTransitionStore(db *bun.DB, sign AuditSigner) (*BunTransitionStore, error) {
	if db == nil {
		return nil, fmt.Errorf("journey: BunTransitionStore: nil db")
	}
	if sign == nil {
		return nil, fmt.Errorf("journey: BunTransitionStore: nil audit signer")
	}
	return &BunTransitionStore{db: db, sign: sign}, nil
}

func (s *BunTransitionStore) Begin(ctx context.Context) (TransitionTx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &bunTransitionTx{tx: tx, sign: s.sign}, nil
}

type bunTransitionTx struct {
	tx     bun.Tx
	sign   AuditSigner
	staged []D9AuditRow
	done   bool
}

func (tx *bunTransitionTx) CASStatus(ctx context.Context, tenantID string, from, to TenantStatus) (int64, error) {
	res, err := tx.tx.ExecContext(ctx, casStatusSQL, to, tenantIDToUUID(tenantID), from)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (tx *bunTransitionTx) AppendAudit(_ context.Context, row D9AuditRow) error {
	tx.staged = append(tx.staged, row)
	return nil
}

// Commit writes every staged receipt on the same handle and then commits the
// transaction. ctx is the caller's — the signer and both INSERTs see it.
func (tx *bunTransitionTx) Commit(ctx context.Context) error {
	if tx.done {
		return fmt.Errorf("journey: tx already closed")
	}
	for _, row := range tx.staged {
		signature, kid, err := tx.sign(ctx, row)
		if err != nil {
			_ = tx.tx.Rollback()
			tx.done = true
			return fmt.Errorf("journey: sign D9 receipt: %w", err)
		}
		action := ActionTenantStatusTransition
		if row.Verdict == VerdictRefused {
			action = ActionTenantStatusTransitionRefused
		}
		meta, err := json.Marshal(map[string]string{
			"tenant_id": row.TenantID,
			"class":     row.Class,
			"effect":    row.Effect,
			"verdict":   row.Verdict,
		})
		if err != nil {
			_ = tx.tx.Rollback()
			tx.done = true
			return err
		}
		var auditID string
		if err := tx.tx.QueryRowContext(ctx, insertD9AuditSQL,
			"1", action, "system", nil, "tenant", row.TenantID, "success",
			string(meta), signature, kid, row.TenantID).Scan(&auditID); err != nil {
			_ = tx.tx.Rollback()
			tx.done = true
			return fmt.Errorf("journey: insert D9 receipt: %w", err)
		}
		if _, err := tx.tx.ExecContext(ctx, insertD9OutboxSQL,
			auditID, row.TenantID, "audit.record_created", "{}"); err != nil {
			_ = tx.tx.Rollback()
			tx.done = true
			return fmt.Errorf("journey: insert D9 outbox: %w", err)
		}
	}
	if err := tx.tx.Commit(); err != nil {
		tx.done = true
		return err
	}
	tx.done = true
	return nil
}

func (tx *bunTransitionTx) Rollback(context.Context) error {
	if tx.done {
		return nil
	}
	tx.done = true
	return tx.tx.Rollback()
}
