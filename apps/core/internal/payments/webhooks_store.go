package payments

// TKT-316i (S2) — the raw-SQL persistence seam for the webhook ingress.
//
// Arm discipline (R5/F-6; ADR-041 D10.1):
//   - Hint resolution (ResolveByHint / ResolveByConnectedAccount) runs
//     under the service (B1) arm — current_setting('app.is_b1_admin') =
//     'true' — because the owning tenant is unknown at resolve time;
//     the platform-lane rows are refused by the caller (never an
//     oracle). No other limb reads cross-tenant.
//   - Event insert (InsertEventAbsent) runs under the caller's armed
//     tenant context — app.current_tenant = <tid> — with the RLS
//     WITH-CHECK binding the row's tenant_id. A tid mismatch fails at
//     the policy (42501) and surfaces as a refusal.
//
// The 000058 tables are FORCE ROW LEVEL SECURITY with USING-only
// policies; the dedup key is unique(event_id, mode, lane).

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/google/uuid"
)

// WebhookSQLStore is the production store (current cut: raw SQL over the
// server's public-schema *sql.DB pool).
type WebhookSQLStore struct {
	db *sql.DB
}

// NewWebhookSQLStore fails closed on a nil handle.
func NewWebhookSQLStore(db *sql.DB) (*WebhookSQLStore, error) {
	if db == nil {
		return nil, errors.New("refusing to build: webhook store requires a non-nil *sql.DB")
	}
	return &WebhookSQLStore{db: db}, nil
}

const webhookEndpointCols = `tenant_id, mode, type, we_id, secret_ciphertext, kid, connected_account_id, active_status`

func scanWebhookEndpoint(row *sql.Row) (*WebhookEndpointRecord, error) {
	var tenantArg sql.NullString
	var connected sql.NullString
	rec := &WebhookEndpointRecord{}
	if err := row.Scan(&tenantArg, &rec.Mode, &rec.Type, &rec.WeID, &rec.SecretCiphertext, &rec.Kid, &connected, &rec.ActiveStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if tenantArg.Valid && strings.TrimSpace(tenantArg.String) != "" {
		v, err := uuid.Parse(strings.TrimSpace(tenantArg.String))
		if err != nil {
			return nil, err
		}
		rec.TenantID = &v
	}
	if connected.Valid {
		v := connected.String
		rec.ConnectedAccountID = &v
	}
	return rec, nil
}

// ResolveByHint reads the custody row by hint under the service arm.
// (nil, nil) = miss; never an error for the miss class.
func (s *WebhookSQLStore) ResolveByHint(ctx context.Context, hint uuid.UUID) (*WebhookEndpointRecord, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.is_b1_admin', 'true', true)`); err != nil {
		return nil, err
	}
	rec, err := scanWebhookEndpoint(tx.QueryRowContext(ctx,
		`SELECT `+webhookEndpointCols+` FROM public.webhook_endpoints WHERE whp_uuid = $1`, hint))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return rec, nil
}

// ResolveByConnectedAccount reads the custody row by enrolled
// connected_account_id under the service arm. (nil, nil) = miss.
func (s *WebhookSQLStore) ResolveByConnectedAccount(ctx context.Context, account string) (*WebhookEndpointRecord, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.is_b1_admin', 'true', true)`); err != nil {
		return nil, err
	}
	rec, err := scanWebhookEndpoint(tx.QueryRowContext(ctx,
		`SELECT `+webhookEndpointCols+` FROM public.webhook_endpoints WHERE connected_account_id = $1`, account))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return rec, nil
}

// InsertEventAbsent performs the dedup INSERT under the armed tenant
// context; ON CONFLICT (event_id, mode, lane) DO NOTHING. Returns true
// when this call inserted the row (the one winner); false on conflict
// (the redelivery no-op).
func (s *WebhookSQLStore) InsertEventAbsent(ctx context.Context, tenantID *uuid.UUID, row WebhookEventInsert) (bool, error) {
	if tenantID == nil {
		return false, errors.New("webhook store refuses an absent tenant context (platform lane is TKT-316ac's door)")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.current_tenant', $1, true)`, tenantID.String()); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO public.webhook_events (event_id, mode, lane, tenant_id, event_type)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (event_id, mode, lane) DO NOTHING`,
		row.EventID, row.Mode, row.Lane, *tenantID, row.EventType)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return n == 1, nil
}
