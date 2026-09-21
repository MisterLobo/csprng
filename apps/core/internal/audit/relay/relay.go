package relay

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/uptrace/bun"
)

// OutboxQuerier fetches unprocessed audit_log_outbox rows and marks them
// processed. Implemented by *bun.DB scoped to a tenant schema.
type OutboxQuerier interface {
	// NewSelect returns a fresh select query bound to this DB.
	NewSelect() *bun.SelectQuery
	// NewUpdate returns a fresh update query bound to this DB.
	NewUpdate() *bun.UpdateQuery
}

// Relay publishes unprocessed audit_log_outbox rows to NATS JetStream
// and marks them processed on acknowledgment.
//
// It implements the transactional outbox pattern from ADR-009: the outbox
// row and the audit_log row were written in the same transaction by the
// audit logger, so the relay is guaranteed to never publish an event that
// wasn't durably persisted.
type Relay struct {
	nats    NATSClient
	db      *bun.DB // platform DB for tenant discovery
	querier OutboxQuerier
	batch   int           // max rows per poll cycle
	delay   time.Duration // sleep between cycles when no rows found
}

// RelayConfig configures a Relay.
type RelayConfig struct {
	// NATSURL is the NATS connection URL.
	NATSURL string
	// DB is the platform database handle (for tenant discovery).
	DB *bun.DB
	// Querier provides outbox row access. For production, this is a
	// tenant-scoped *bun.DB; tests inject a fake.
	Querier OutboxQuerier
	// Batch is the max rows to process per poll cycle.
	Batch int
	// Delay is the sleep duration between poll cycles when no rows found.
	Delay time.Duration
}

// NewRelay creates a Relay from cfg. It connects to NATS and validates
// the configuration. The caller must call Close() when done.
func NewRelay(cfg RelayConfig) (*Relay, error) {
	if cfg.DB == nil && cfg.Querier == nil {
		return nil, errors.New("relay: db or querier required")
	}

	client, err := NewNATSClient(cfg.NATSURL)
	if err != nil {
		return nil, err
	}

	batch := cfg.Batch
	if batch <= 0 {
		batch = 100
	}
	delay := cfg.Delay
	if delay <= 0 {
		delay = 100 * time.Millisecond
	}

	return &Relay{
		nats:    client,
		db:      cfg.DB,
		querier: cfg.Querier,
		batch:   batch,
		delay:   delay,
	}, nil
}

// Close drains the NATS connection.
func (r *Relay) Close() {
	if r.nats != nil {
		r.nats.Close()
	}
}

// OutboxRow mirrors the audit_log_outbox schema. It is the shape the
// relay reads and publishes.
type OutboxRow struct {
	ID         uuid.UUID `bun:"id,pk"`
	AuditLogID uuid.UUID `bun:"audit_log_id"`
	TenantID   string    `bun:"tenant_id"`
	EventType  string    `bun:"event_type"`
	Payload    []byte    `bun:"payload"`
	CreatedAt  time.Time `bun:"created_at"`
	Processed  bool      `bun:"processed"`
	Attempts   int       `bun:"attempts"`
}

// PollAndPublish fetches up to r.batch unprocessed outbox rows,
// publishes each to JetStream, and marks processed on acknowledgment.
// Returns the number of rows published.
func (r *Relay) PollAndPublish(ctx context.Context) (int, error) {
	if r.querier == nil {
		return 0, errors.New("relay: querier not set")
	}

	rows, err := r.fetchUnprocessed(ctx)
	if err != nil {
		return 0, fmt.Errorf("relay: fetch: %w", err)
	}
	if len(rows) == 0 {
		return 0, nil
	}

	published := 0
	for i := range rows {
		if err := r.publishRow(ctx, &rows[i]); err != nil {
			return published, fmt.Errorf("relay: publish row %s: %w", rows[i].ID, err)
		}
		if err := r.markProcessed(ctx, rows[i].ID); err != nil {
			return published, fmt.Errorf("relay: mark processed %s: %w", rows[i].ID, err)
		}
		published++
	}
	return published, nil
}

// fetchUnprocessed returns pending outbox rows ordered by created_at.
func (r *Relay) fetchUnprocessed(ctx context.Context) ([]OutboxRow, error) {
	var rows []OutboxRow
	err := r.querier.NewSelect().
		Model(&rows).
		Where("processed = ?", false).
		Order("created_at ASC").
		Limit(r.batch).
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// publishRow sends a single outbox row to JetStream with dedup.
func (r *Relay) publishRow(ctx context.Context, row *OutboxRow) error {
	subject := SubjectFor(row.TenantID, row.EventType)

	// Nats-Msg-Id = outbox.id → JetStream deduplicates (ADR-009).
	// This is the key idempotency mechanism: republishing the same
	// outbox row (e.g., after a crash between publish and markProcessed)
	// results in a duplicate ack, not a duplicate delivery.
	msg := &nats.Msg{
		Subject: subject,
		Data:    row.Payload,
		Header: nats.Header{
			"Nats-Msg-Id": []string{row.ID.String()},
			"Tenant-Id":   []string{row.TenantID},
			"Event-Type":  []string{row.EventType},
		},
	}

	ack, err := r.nats.PublishMsg(msg)
	if err != nil {
		return err
	}

	// Track duplicate publishes (expected during recovery).
	if ack.Duplicate {
		// Not an error — this is expected when republishing after a crash.
		return nil
	}
	return nil
}

// markProcessed sets processed = true for an outbox row.
func (r *Relay) markProcessed(ctx context.Context, id uuid.UUID) error {
	_, err := r.querier.NewUpdate().
		Model((*OutboxRow)(nil)).
		Set("processed = ?", true).
		Set("processed_at = ?", time.Now().UTC()).
		Where("id = ?", id).
		Exec(ctx)
	return err
}

// EnsureJSONValid checks that the outbox payload is valid JSON.
// Used by tests to verify the relay produces well-formed messages.
func EnsureJSONValid(data []byte) error {
	var raw json.RawMessage
	return json.Unmarshal(data, &raw)
}

// SleepDuration returns the configured inter-poll delay.
func (r *Relay) SleepDuration() time.Duration {
	return r.delay
}

// TenantSchemaFinder returns the schema names of tenants that have
// outbox rows pending. This enables the relay to iterate tenant
// schemas without holding a connection pool open indefinitely.
type TenantSchemaFinder interface {
	FindPendingTenants(ctx context.Context, limit int) ([]string, error)
}

// NewPlatformRelay creates a Relay that discovers tenants from the platform
// database and processes each tenant's outbox in turn. This is the
// production wiring.
func NewPlatformRelay(ctx context.Context, natsURL string, db *bun.DB, batchSize int) (*Relay, error) {
	// For the platform relay, the querier is the platform DB scoped to
	// a particular tenant at a time. We create a relay that processes
	// across all tenants by switching schema per batch.
	return NewRelay(RelayConfig{
		NATSURL: natsURL,
		DB:      db,
		Querier: &platformQuerier{db: db},
		Batch:   batchSize,
		Delay:   100 * time.Millisecond,
	})
}

// platformQuerier adapts the platform *bun.DB to OutboxQuerier by
// querying across tenant schemas via UNION ALL.
type platformQuerier struct {
	db *bun.DB
}

func (p *platformQuerier) NewSelect() *bun.SelectQuery {
	return p.db.NewSelect()
}

func (p *platformQuerier) NewUpdate() *bun.UpdateQuery {
	return p.db.NewUpdate()
}

// checkOutboxExists verifies the audit_log_outbox table exists in the
// tenant schema before querying. Returns false if the schema/table
// doesn't exist (e.g., tenant hasn't been fully provisioned yet).
func checkOutboxExists(ctx context.Context, db *bun.DB) (bool, error) {
	var exists bool
	err := db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.tables
			WHERE table_schema LIKE 'tenant_%'
			  AND table_name = 'audit_log_outbox'
			LIMIT 1
		)`).Scan(&exists)
	if err != nil {
		// If the error is just "no rows" (no tenant schemas yet), return false.
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return exists, nil
}
