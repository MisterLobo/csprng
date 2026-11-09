package providersync

import (
	"context"
	"errors"
	"fmt"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// OutboxRow is one unprocessed provider_activation_outbox row.
type OutboxRow struct {
	ID         uuid.UUID
	ProviderID uuid.UUID
	TenantID   string
	Attempts   int32
}

// OutboxStore is the seam the poller drains through. Production code
// uses BunOutboxStore; tests use a fake.
type OutboxStore interface {
	ListPending(ctx context.Context, tenantID string, limit int) ([]OutboxRow, error)
	MarkProcessed(ctx context.Context, id uuid.UUID) error
	RecordFailure(ctx context.Context, id uuid.UUID, attempts int32, lastError string, deadLetter bool) error
}

// PollOnce drains one batch of pending outbox rows for deps.TenantID.
// It returns the number of rows handled. The graph is prepared once
// per batch (AGE check, then CreateGraph + EnsureSchema), never per
// provider. Row marking lives here and only here: nil → processed;
// ErrProviderNotActive → processed with no attempts increment (no
// retry); any other error → attempts+1, and at attempts >= MaxAttempts
// dead_letter + processed. A failure never reaches registration —
// this worker has no registration caller.
func PollOnce(ctx context.Context, deps Deps) (int, error) {
	if deps.Outbox == nil {
		return 0, errors.New("outbox store is nil")
	}
	if deps.TenantID == "" {
		return 0, errors.New("tenant id is empty")
	}
	// Per-batch graph preparation: AGE check, then CreateGraph +
	// EnsureSchema — the placement cmd/sync uses once per run.
	graphReady := true
	if deps.AgeChecker != nil {
		if err := deps.AgeChecker.CheckAge(ctx); err != nil {
			logLine("graph batch for tenant %s skipped: AGE unavailable (%v)", deps.TenantID, err)
			graphReady = false
		}
	}
	if graphReady && deps.GraphPrepare != nil {
		if err := deps.GraphPrepare.PrepareGraph(ctx, deps.TenantID); err != nil {
			if errors.Is(err, ErrAgeUnavailable) {
				logLine("graph batch for tenant %s skipped: %v", deps.TenantID, err)
			} else {
				return 0, fmt.Errorf("prepare graph for tenant %s: %w", deps.TenantID, err)
			}
		}
	}

	limit := deps.BatchSize
	if limit <= 0 {
		limit = 100
	}
	rows, err := deps.Outbox.ListPending(ctx, deps.TenantID, limit)
	if err != nil {
		return 0, fmt.Errorf("list pending outbox rows for tenant %s: %w", deps.TenantID, err)
	}

	handled := 0
	for _, row := range rows {
		syncErr := SyncProvider(ctx, deps, deps.TenantID, row.ProviderID)
		switch {
		case syncErr == nil:
			if err := deps.Outbox.MarkProcessed(ctx, row.ID); err != nil {
				return handled, fmt.Errorf("mark outbox row %s processed: %w", row.ID, err)
			}
			handled++
		case errors.Is(syncErr, ErrProviderNotActive):
			// Processed-no-retry: no attempts increment.
			if err := deps.Outbox.MarkProcessed(ctx, row.ID); err != nil {
				return handled, fmt.Errorf("mark outbox row %s processed: %w", row.ID, err)
			}
			handled++
		default:
			newAttempts := row.Attempts + 1
			deadLetter := newAttempts >= MaxAttempts
			if err := deps.Outbox.RecordFailure(ctx, row.ID, newAttempts, syncErr.Error(), deadLetter); err != nil {
				return handled, fmt.Errorf("record failure for outbox row %s: %w", row.ID, err)
			}
			if deadLetter {
				logLine("outbox row %s for provider %s dead-lettered after %d attempts: %v",
					row.ID, row.ProviderID, newAttempts, syncErr)
			} else {
				logLine("outbox row %s for provider %s attempt %d failed: %v",
					row.ID, row.ProviderID, newAttempts, syncErr)
			}
			handled++
		}
	}
	return handled, nil
}

// BunOutboxStore drains provider_activation_outbox over a
// tenant-scoped *bun.DB. Statement shapes mirror the ticket's pinned
// UPDATEs exactly.
type BunOutboxStore struct{ DB *bun.DB }

func (s BunOutboxStore) ListPending(ctx context.Context, tenantID string, limit int) ([]OutboxRow, error) {
	rows := make([]OutboxRow, 0)
	err := s.DB.NewSelect().
		Column("id", "provider_id", "tenant_id", "attempts").
		Model((*models.ProviderActivationOutbox)(nil)).
		Where("processed = false").
		Where("dead_letter = false").
		Order("created_at", "id").
		Limit(limit).
		Scan(ctx, &rows)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (s BunOutboxStore) MarkProcessed(ctx context.Context, id uuid.UUID) error {
	_, err := s.DB.NewUpdate().
		Model((*models.ProviderActivationOutbox)(nil)).
		Set("processed = true").
		Set("processed_at = now()").
		Where("id = ?", id).
		Exec(ctx)
	return err
}

func (s BunOutboxStore) RecordFailure(ctx context.Context, id uuid.UUID, attempts int32, lastError string, deadLetter bool) error {
	q := s.DB.NewUpdate().
		Model((*models.ProviderActivationOutbox)(nil)).
		Set("attempts = ?", attempts).
		Set("last_error = ?", lastError).
		Where("id = ?", id)
	if deadLetter {
		q = q.Set("dead_letter = true").
			Set("processed = true").
			Set("processed_at = now()")
	}
	_, err := q.Exec(ctx)
	return err
}
