package relay

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
)

// B1AuditStore consumes audit events from JetStream and persists them
// to public.b1_audit_events for platform admin cross-tenant queries.
//
// B1 = "Break-glass 1" — per audit-trails.md §4, cross-tenant audit
// queries use the JetStream-backed store instead of breaking into tenant
// schemas. This avoids the dual-control ceremony for routine reads.
type B1AuditStore struct {
	db        *sql.DB
	js        nats.JetStreamContext
	consumer  *nats.Subscription
	stream    string
}

// B1AuditEvent is a persisted audit record in the B1 cross-tenant store.
type B1AuditEvent struct {
	ID           uuid.UUID `db:"id"`
	TenantID     string    `db:"tenant_id"`
	OccurredAt   time.Time `db:"occurred_at"`
	Action       string    `db:"action"`
	ActorType    string    `db:"actor_type"`
	ActorID      *string   `db:"actor_id"`
	ResourceType string    `db:"resource_type"`
	ResourceID   string    `db:"resource_id"`
	Outcome      string    `db:"outcome"`
	Signature    string    `db:"signature"`
	SignerKID    string    `db:"signer_kid"`
	RawData      []byte    `db:"raw_data"`
}

// NewB1AuditStore creates a B1 store backed by db with a JetStream
// pull consumer on the AUDIT stream. The consumer is durable (survives
// restarts) so unacked messages are redelivered.
func NewB1AuditStore(db *sql.DB, js nats.JetStreamContext, stream, consumerName string) (*B1AuditStore, error) {
	if db == nil {
		return nil, fmt.Errorf("relay: db is nil")
	}
	if js == nil {
		return nil, fmt.Errorf("relay: jetstream context is nil")
	}

	// Ensure the consumer exists. PullSubscribe with a durable name
	// creates the consumer on first use if it doesn't exist.
	sub, err := js.PullSubscribe(
		StreamSubjects[0], // "audit.>"
		consumerName,
		nats.Durable(consumerName),
		nats.Description("B1 audit store consumer"),
		nats.AckExplicit(),
		nats.MaxDeliver(3),
		nats.AckWait(30*time.Second),
	)
	if err != nil {
		return nil, fmt.Errorf("relay: pull subscribe: %w", err)
	}

	return &B1AuditStore{
		db:       db,
		js:       js,
		consumer: sub,
		stream:   stream,
	}, nil
}

// Close drains the consumer subscription.
func (s *B1AuditStore) Close() {
	if s.consumer != nil {
		_ = s.consumer.Drain()
	}
}

// ConsumeAndStore fetches messages from the JetStream consumer, stores
// them, and acks. Returns the number of messages processed.
//
// Processing semantics:
//   - Fetch up to batchSize messages (blocking for wait duration)
//   - Store each to public.b1_audit_events
//   - Ack successful stores
//   - Failed stores are NOT acked → redelivered per MaxDeliver policy
func (s *B1AuditStore) ConsumeAndStore(ctx context.Context, batchSize int, wait time.Duration) (int, error) {
	if batchSize <= 0 {
		batchSize = 50
	}
	if wait <= 0 {
		wait = 5 * time.Second
	}

	msgs, err := s.consumer.Fetch(batchSize, nats.MaxWait(wait))
	if err != nil {
		return 0, fmt.Errorf("relay: fetch messages: %w", err)
	}

	processed := 0
	for _, msg := range msgs {
		if err := s.storeMessage(ctx, msg); err != nil {
			return processed, fmt.Errorf("relay: store message %s: %w", msg.Subject, err)
		}
		if err := msg.Ack(); err != nil {
			return processed, fmt.Errorf("relay: ack message: %w", err)
		}
		processed++
	}
	return processed, nil
}

// storeMessage parses and persists a JetStream message as a B1 event.
func (s *B1AuditStore) storeMessage(ctx context.Context, msg *nats.Msg) error {
	event, err := ParseB1Event(msg)
	if err != nil {
		return fmt.Errorf("relay: parse event: %w", err)
	}

	const insertSQL = `
		INSERT INTO b1_audit_events (
			id, tenant_id, occurred_at, action, actor_type, actor_id,
			resource_type, resource_id, outcome, signature, signer_kid, raw_data
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (id) DO NOTHING`

	_, err = s.db.ExecContext(ctx, insertSQL,
		event.ID, event.TenantID, event.OccurredAt, event.Action,
		event.ActorType, event.ActorID, event.ResourceType, event.ResourceID,
		event.Outcome, event.Signature, event.SignerKID, event.RawData,
	)
	if err != nil {
		return fmt.Errorf("relay: insert b1_audit_events: %w", err)
	}
	return nil
}

// ParseB1Event extracts a B1AuditEvent from a JetStream message.
// The message headers carry tenant_id and event_type; the data is
// the audit log payload.
func ParseB1Event(msg *nats.Msg) (*B1AuditEvent, error) {
	tenantID := msg.Header.Get("Tenant-Id")
	if tenantID == "" {
		// Extract from subject: audit.<slug>.<event_type>
		tenantID = extractTenantFromSubject(msg.Subject)
	}

	var rawData []byte
	if len(msg.Data) > 0 {
		rawData = msg.Data
	}

	event := &B1AuditEvent{
		TenantID:  tenantID,
		Signature: msg.Header.Get("Signature"),
		SignerKID: msg.Header.Get("Signer-Kid"),
		RawData:   rawData,
	}

	return event, nil
}

// extractTenantFromSubject parses audit.<slug>.<event_type> to get slug.
// This is a best-effort fallback — the header is the authoritative source.
func extractTenantFromSubject(subject string) string {
	prefix := SubjectPrefix
	if len(subject) <= len(prefix) {
		return ""
	}
	rest := subject[len(prefix):]
	for i, c := range rest {
		if c == '.' {
			return rest[:i]
		}
	}
	return rest
}

// EnsureB1Table creates the public.b1_audit_events table if it doesn't exist.
// Called at startup by the relay/store process.
func EnsureB1Table(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS public.b1_audit_events (
			id              UUID PRIMARY KEY,
			tenant_id       TEXT NOT NULL,
			occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
			action          TEXT NOT NULL DEFAULT '',
			actor_type      TEXT NOT NULL DEFAULT '',
			actor_id        TEXT,
			resource_type   TEXT NOT NULL DEFAULT '',
			resource_id     TEXT NOT NULL DEFAULT '',
			outcome         TEXT NOT NULL DEFAULT '',
			signature       TEXT NOT NULL DEFAULT '',
			signer_kid      TEXT NOT NULL DEFAULT '',
			raw_data        JSONB NOT NULL DEFAULT '{}',
			consumed_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
			jetstream_seq   BIGINT
		);
		CREATE INDEX IF NOT EXISTS idx_b1_audit_tenant_time
			ON public.b1_audit_events (tenant_id, occurred_at DESC);
		CREATE INDEX IF NOT EXISTS idx_b1_audit_action
			ON public.b1_audit_events (action, occurred_at DESC);
		CREATE INDEX IF NOT EXISTS idx_b1_audit_resource
			ON public.b1_audit_events (resource_type, resource_id);
	`)
	return err
}
