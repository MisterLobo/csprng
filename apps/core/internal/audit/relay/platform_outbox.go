// PlatformOutboxQuerier fetches unprocessed platform_audit_log_outbox rows
// and marks them processed.
package relay

import (
	"context"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/models"
)

// PlatformOutboxQuerier fetches unprocessed platform_audit_log_outbox rows
// and marks them processed. Implemented by *bun.DB scoped to the public
// schema.
type PlatformOutboxQuerier interface {
	FetchPlatformOutbox(ctx context.Context, limit int) ([]models.PlatformAuditLogOutbox, error)
	MarkPlatformOutboxProcessed(ctx context.Context, id uuid.UUID) error
}
