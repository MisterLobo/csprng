// PlatformOutboxRow mirrors public.platform_audit_log_outbox. It is the
// shape the platform relay reads and publishes.
package relay

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

type PlatformOutboxRow struct {
	bun.BaseModel `bun:"table:platform_audit_log_outbox"`

	ID           uuid.UUID  `bun:"id,pk,type:uuid"`
	AuditLogID   uuid.UUID  `bun:"audit_log_id"`
	TenantID     *string    `bun:"tenant_id"`
	EventType    string     `bun:"event_type"`
	Payload      []byte     `bun:"payload"`
	CreatedAt    time.Time  `bun:"created_at"`
	Processed    bool       `bun:"processed"`
	ProcessedAt  *time.Time `bun:"processed_at"`
	Attempts     int        `bun:"attempts"`
	LastError    *string    `bun:"last_error"`
}

// PlatformOutboxQuerier fetches unprocessed platform_audit_log_outbox rows
// and marks them processed. Implemented by *bun.DB scoped to the public
// schema.
type PlatformOutboxQuerier interface {
	FetchPlatformOutbox(ctx context.Context, limit int) ([]PlatformOutboxRow, error)
	MarkPlatformOutboxProcessed(ctx context.Context, id uuid.UUID) error
}

// bunPlatformOutboxQuerier adapts a *bun.DB (public schema) to
// PlatformOutboxQuerier.
type bunPlatformOutboxQuerier struct {
	db *bun.DB
}

// FetchPlatformOutbox returns pending platform outbox rows ordered by created_at.
func (b *bunPlatformOutboxQuerier) FetchPlatformOutbox(ctx context.Context, limit int) ([]PlatformOutboxRow, error) {
	var rows []PlatformOutboxRow
	err := b.db.NewSelect().
		Model(&rows).
		Where("processed = ?", false).
		Order("created_at ASC").
		Limit(limit).
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// MarkPlatformOutboxProcessed sets processed = true for a platform outbox row.
func (b *bunPlatformOutboxQuerier) MarkPlatformOutboxProcessed(ctx context.Context, id uuid.UUID) error {
	_, err := b.db.NewUpdate().
		Model((*PlatformOutboxRow)(nil)).
		Set("processed = ?", true).
		Set("processed_at = ?", time.Now().UTC()).
		Where("id = ?", id).
		Exec(ctx)
	return err
}
