package relay

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/csprng/core/internal/models"
)

// PlatformRelay publishes unprocessed platform_audit_log_outbox rows to
// NATS JetStream (subject audit.platform.>) and marks them processed on
// acknowledgment. It implements the transactional outbox pattern (ADR-009)
// for the platform-level audit table.
type PlatformRelay struct {
	nats     NATSClient
	querier  PlatformOutboxQuerier
	batch    int
	delay    time.Duration
}

// NewPlatformAuditRelay creates a PlatformRelay that polls
// public.platform_audit_log_outbox via querier and publishes to NATS.
func NewPlatformAuditRelay(natsClient NATSClient, querier PlatformOutboxQuerier, batchSize int) (*PlatformRelay, error) {
	if natsClient == nil {
		return nil, errors.New("platform relay: nats client is required")
	}
	if querier == nil {
		return nil, errors.New("platform relay: querier is required")
	}
	if batchSize <= 0 {
		batchSize = 100
	}
	return &PlatformRelay{
		nats:    natsClient,
		querier: querier,
		batch:   batchSize,
		delay:   100 * time.Millisecond,
	}, nil
}

// Close drains the NATS connection.
func (r *PlatformRelay) Close() {
	if r.nats != nil {
		r.nats.Close()
	}
}

// PollAndPublish fetches up to r.batch unprocessed platform outbox rows,
// publishes each to JetStream on subject audit.platform.<event_type>,
// and marks processed on acknowledgment. Returns the number published.
func (r *PlatformRelay) PollAndPublish(ctx context.Context) (int, error) {
	rows, err := r.querier.FetchPlatformOutbox(ctx, r.batch)
	if err != nil {
		return 0, fmt.Errorf("platform relay: fetch: %w", err)
	}
	if len(rows) == 0 {
		return 0, nil
	}

	published := 0
	for i := range rows {
		if err := r.publishRow(ctx, &rows[i]); err != nil {
			return published, fmt.Errorf("platform relay: publish row %s: %w", rows[i].ID, err)
		}
		if err := r.querier.MarkPlatformOutboxProcessed(ctx, rows[i].ID); err != nil {
			return published, fmt.Errorf("platform relay: mark processed %s: %w", rows[i].ID, err)
		}
		published++
	}
	return published, nil
}

// publishRow sends a single platform outbox row to JetStream.
// Subject: audit.platform.<event_type>
// Nats-Msg-Id = outbox.id for dedup.
func (r *PlatformRelay) publishRow(ctx context.Context, row *models.PlatformAuditLogOutbox) error {
	subject := PlatformSubjectFor(row.EventType)

	msg := &nats.Msg{
		Subject: subject,
		Data:    row.Payload,
		Header: nats.Header{
			"Nats-Msg-Id": []string{row.ID.String()},
			"Event-Type":  []string{row.EventType},
		},
	}
	// Carry tenant_id in header if present (platform events may have one).
	if row.TenantID != nil && *row.TenantID != "" {
		msg.Header.Set("Tenant-Id", *row.TenantID)
	}

	ack, err := r.nats.PublishMsg(msg)
	if err != nil {
		return err
	}
	if ack.Duplicate {
		// Expected during recovery — not an error.
		return nil
	}
	return nil
}

// SleepDuration returns the configured inter-poll delay.
func (r *PlatformRelay) SleepDuration() time.Duration {
	return r.delay
}
