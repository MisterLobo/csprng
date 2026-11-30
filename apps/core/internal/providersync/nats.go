// Package providersync — NATS JetStream delivery of provider.activated
// (TKT-331q).
//
// This file retires the TKT-331g poller (PollOnce, deleted) and replaces
// its delivery with durable JetStream delivery, following the landed
// audit-relay precedent (internal/audit/relay): a PROVIDER stream ensured
// at startup, a publisher relay that publishes committed outbox rows and
// marks them processed only after the JetStream PubAck, and a durable
// consumer goroutine in the existing Core service that runs the landed
// SyncProvider per message. The outbox row remains the committed-activation
// record the relay publishes from (the release transaction that inserts it
// is NOT PRESENT — TKT-331l); this ticket publishes only.
//
// Preserved TKT-331g contracts, pinned by nats_test.go against the
// consumer, not the retired poller:
//   - idempotency: UNIQUE(provider_id) on the outbox row, mirrored by the
//     Nats-Msg-Id dedup header provider.activated:<provider_id> at the
//     stream, plus SyncProvider's own idempotence on redelivery;
//   - dead-letter at 3 deliveries (MaxDeliver: 3) — a poison message is
//     terminated (logged once with provider_id + error), never acked
//     silently and never blocking registration;
//   - skip-and-log per leg: embedding/graph failures never reach
//     registration (SyncProvider semantics, unchanged);
//   - active-only gate: a non-active or missing provider is acked with no
//     retry (processed-no-retry, the TKT-331g rule).
package providersync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/uptrace/bun"
)

// StreamName is the JetStream stream carrying provider.activated events.
// Per-stream, mirroring audit/relay's AUDIT stream: the PROVIDER stream is
// created/updated idempotently via EnsureStream at Core startup and never
// widens the AUDIT stream.
const StreamName = "PROVIDER"

// StreamSubjects is the subject filter for the PROVIDER stream: every
// tenant-scoped provider event, provider.<slug>.provider.activated.
var StreamSubjects = []string{"provider.>"}

// ConsumerName is the durable consumer on the PROVIDER stream. The
// consumer goroutine lives in the existing Core service (no separate
// Deployment, no new binary).
const ConsumerName = "provider-activated-core"

// EventType is the TKT-331g event contract, byte-identical.
const EventType = "provider.activated"

// NatsMsgIDHeader is the JetStream dedup header.
const NatsMsgIDHeader = "Nats-Msg-Id"

// TenantIDHeader carries the row's tenant id on every message.
const TenantIDHeader = "tenant_id"

// StreamConfig returns the PROVIDER stream configuration — the
// StreamConfig values at audit/relay/stream.go, per-stream.
func StreamConfig() *nats.StreamConfig {
	return &nats.StreamConfig{
		Name:       StreamName,
		Subjects:   StreamSubjects,
		Storage:    nats.FileStorage,
		Retention:  nats.LimitsPolicy,
		MaxAge:     7 * 24 * time.Hour,
		MaxBytes:   5 * 1024 * 1024 * 1024,
		MaxMsgSize: 8 * 1024 * 1024,
		Discard:    nats.DiscardOld,
		Duplicates: 2 * time.Minute,
		Replicas:   1,
	}
}

// ConsumerConfig returns the durable consumer configuration for
// provider-activated-core — mirroring ConsumerConfig at
// audit/relay/stream.go: explicit ack, MaxDeliver 3, 30s AckWait,
// DeliverAllPolicy.
func ConsumerConfig() *nats.ConsumerConfig {
	return &nats.ConsumerConfig{
		Durable:       ConsumerName,
		Description:   "ProviderActivated consumer (TKT-331q)",
		AckPolicy:     nats.AckExplicitPolicy,
		MaxDeliver:    3,
		AckWait:       30 * time.Second,
		DeliverPolicy: nats.DeliverAllPolicy,
		ReplayPolicy:  nats.ReplayInstantPolicy,
	}
}

// SubjectFor builds the NATS subject for a tenant slug, per the SubjectFor
// pattern at audit/relay/nats.go: provider.<slug>.provider.activated.
func SubjectFor(slug string) string {
	return "provider." + slug + "." + EventType
}

// MsgID is the Nats-Msg-Id dedup value mirroring UNIQUE(provider_id):
// provider.activated:<provider_id>. JetStream collapses a redelivery
// (including the publish-then-mark crash window) at the stream.
func MsgID(providerID uuid.UUID) string {
	return EventType + ":" + providerID.String()
}

// NATSClient is the testable seam for NATS operations, mirroring
// audit/relay's NATSClient. Production is audit/relay's client over a
// *nats.Conn; tests inject a fake.
type NATSClient interface {
	JetStream(opts ...nats.JSOpt) (nats.JetStreamContext, error)
	PublishMsg(msg *nats.Msg, opts ...nats.PubOpt) (*nats.PubAck, error)
	Close()
}

// ActivatedMessage is the per-message seam the consumer handler acts on.
// *nats.Msg takes variadic ack options, so the production adapter below
// wraps it; tests use a fake recording ack/nak/term.
type ActivatedMessage interface {
	Data() []byte
	Header() nats.Header
	Ack() error
	Nak() error
	Term() error
	Metadata() (*nats.MsgMetadata, error)
}

// natsActivatedMessage adapts *nats.Msg to ActivatedMessage.
type natsActivatedMessage struct{ m *nats.Msg }

func (a natsActivatedMessage) Data() []byte        { return a.m.Data }
func (a natsActivatedMessage) Header() nats.Header { return a.m.Header }
func (a natsActivatedMessage) Ack() error          { return a.m.Ack() }
func (a natsActivatedMessage) Nak() error          { return a.m.Nak() }
func (a natsActivatedMessage) Term() error         { return a.m.Term() }
func (a natsActivatedMessage) Metadata() (*nats.MsgMetadata, error) {
	return a.m.Metadata()
}

// ---------------------------------------------------------------------------
// Outbox store (moved from poller.go; PollOnce itself is deleted)
// ---------------------------------------------------------------------------

// OutboxRow is one unprocessed provider_activation_outbox row. Payload is
// the row's stored payload verbatim — the relay publishes it byte-identical
// to the TKT-331g contract {"provider_id": ..., "tenant_id": ...}.
type OutboxRow struct {
	ID         uuid.UUID
	ProviderID uuid.UUID
	TenantID   string
	Payload    []byte
	Attempts   int32
}

// OutboxStore is the seam the relay publishes through and the consumer
// never touches. Production uses BunOutboxStore; tests use a fake.
type OutboxStore interface {
	ListPending(ctx context.Context, tenantID string, limit int) ([]OutboxRow, error)
	MarkProcessed(ctx context.Context, id uuid.UUID) error
	RecordFailure(ctx context.Context, id uuid.UUID, attempts int32, lastError string, deadLetter bool) error
}

// BunOutboxStore drains provider_activation_outbox over a tenant-scoped
// *bun.DB. ListPending now also selects payload (the relay publishes it
// verbatim); MarkProcessed/RecordFailure keep the poller's pinned shapes.
type BunOutboxStore struct{ DB *bun.DB }

func (s BunOutboxStore) ListPending(ctx context.Context, tenantID string, limit int) ([]OutboxRow, error) {
	rows := make([]OutboxRow, 0)
	err := s.DB.NewSelect().
		Column("id", "provider_id", "tenant_id", "payload", "attempts").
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

// TenantDiscoveryQuery is the active-tenant discovery the relay runs per
// pass (moved verbatim from cmd/provider-sync).
const TenantDiscoveryQuery = "SELECT slug FROM public.tenants WHERE status = 'active' AND deleted_at IS NULL ORDER BY created_at, slug"

// DiscoverTenantSlugs returns every active tenant slug, oldest first.
func DiscoverTenantSlugs(ctx context.Context, db *bun.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, TenantDiscoveryQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var slugs []string
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return nil, err
		}
		slugs = append(slugs, slug)
	}
	return slugs, rows.Err()
}

// ---------------------------------------------------------------------------
// Publisher relay: outbox rows → JetStream, mark after PubAck
// ---------------------------------------------------------------------------

// PublishPending publishes up to limit unprocessed rows for tenantID to
// JetStream and marks each processed only after its PubAck. A publish
// failure leaves the row unprocessed for the next relay pass (never
// marked, never dropped). It returns the number of rows published.
func PublishPending(ctx context.Context, client NATSClient, store OutboxStore, tenantID string, limit int) (int, error) {
	if client == nil {
		return 0, errors.New("providersync: nats client is nil")
	}
	if store == nil {
		return 0, errors.New("providersync: outbox store is nil")
	}
	if limit <= 0 {
		limit = 100
	}
	rows, err := store.ListPending(ctx, tenantID, limit)
	if err != nil {
		return 0, fmt.Errorf("providersync: list pending outbox rows for tenant %s: %w", tenantID, err)
	}
	published := 0
	for _, row := range rows {
		if err := publishRow(client, row); err != nil {
			return published, fmt.Errorf("providersync: publish outbox row %s: %w", row.ID, err)
		}
		if err := store.MarkProcessed(ctx, row.ID); err != nil {
			return published, fmt.Errorf("providersync: mark outbox row %s processed: %w", row.ID, err)
		}
		published++
	}
	return published, nil
}

// publishRow sends one outbox row to JetStream. The subject's slug is
// derived from the row's own tenant context, never a caller-supplied slug.
// The payload is the row's stored payload verbatim; a row without one
// (only reachable from fakes/legacy rows — the column is NOT NULL) falls
// back to the TKT-331g contract shape.
func publishRow(client NATSClient, row OutboxRow) error {
	payload := row.Payload
	if len(payload) == 0 {
		built, err := json.Marshal(map[string]string{
			"provider_id": row.ProviderID.String(),
			"tenant_id":   row.TenantID,
		})
		if err != nil {
			return fmt.Errorf("marshal provider.activated payload: %w", err)
		}
		payload = built
	}
	msg := &nats.Msg{
		Subject: SubjectFor(row.TenantID),
		Data:    payload,
		Header: nats.Header{
			NatsMsgIDHeader: {MsgID(row.ProviderID)},
			TenantIDHeader:  {row.TenantID},
		},
	}
	ack, err := client.PublishMsg(msg)
	if err != nil {
		return err
	}
	if ack != nil && ack.Duplicate {
		// Expected after a crash between publish and mark: the stream
		// collapsed the duplicate; marking processed is still correct.
		logLine("outbox row %s duplicate publish collapsed by dedup", row.ID)
	}
	return nil
}

// RunRelay is the publisher goroutine body: per pass, discover active
// tenants, open each tenant's outbox store, publish its pending rows. It
// returns when ctx is cancelled (graceful drain). Errors are logged and
// never fatal: the next pass retries.
func RunRelay(ctx context.Context, client NATSClient, discover func(ctx context.Context) ([]string, error), openStore func(tenantID string) (OutboxStore, func(), error), interval time.Duration, batch int) {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	for {
		slugs, err := discover(ctx)
		if err != nil {
			logLine("relay tenant discovery failed: %v", err)
		} else {
			for _, slug := range slugs {
				store, cleanup, openErr := openStore(slug)
				if openErr != nil {
					logLine("relay tenant %s: open outbox store: %v", slug, openErr)
					continue
				}
				n, pubErr := PublishPending(ctx, client, store, slug, batch)
				cleanup()
				if pubErr != nil {
					logLine("relay tenant %s: %v", slug, pubErr)
				} else if n > 0 {
					logLine("relay tenant %s: published %d row(s)", slug, n)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// ---------------------------------------------------------------------------
// Consumer: JetStream messages → SyncProvider, explicit ack
// ---------------------------------------------------------------------------

// activatedPayload is the TKT-331g wire contract, byte-identical.
type activatedPayload struct {
	ProviderID string `json:"provider_id"`
	TenantID   string `json:"tenant_id"`
}

// HandleProviderActivated runs one message through SyncProvider and
// settles it explicitly:
//   - nil → Ack (only after SyncProvider returned nil);
//   - ErrProviderNotActive → Ack with no retry (processed-no-retry);
//   - any other error → Nak for redelivery, and at the third delivery
//     (MaxDeliver) the message is Term'd, logged once with provider_id
//     and the error — never acked silently, never blocking registration.
func HandleProviderActivated(ctx context.Context, deps Deps, msg ActivatedMessage) error {
	if msg == nil {
		return errors.New("providersync: message is nil")
	}
	var payload activatedPayload
	if err := json.Unmarshal(msg.Data(), &payload); err != nil {
		// A malformed payload can never succeed: term it, don't retry.
		logLine("provider.activated malformed payload termed: %v", err)
		return msg.Term()
	}
	providerID, err := uuid.Parse(strings.TrimSpace(payload.ProviderID))
	if err != nil {
		logLine("provider.activated bad provider_id termed: %v", err)
		return msg.Term()
	}
	tenantID := strings.TrimSpace(payload.TenantID)
	if tenantID == "" {
		tenantID = msg.Header().Get(TenantIDHeader)
	}
	if tenantID == "" {
		logLine("provider.activated missing tenant_id termed for provider %s", providerID)
		return msg.Term()
	}
	// Per-message graph preparation, mirroring the poller's per-batch
	// prep: AGE check, then CreateGraph + EnsureSchema. Prep failures
	// other than AGE-unavailable nack for redelivery; AGE-unavailable
	// skips the graph leg inside SyncProvider itself.
	if deps.GraphPrepare != nil {
		if err := deps.GraphPrepare.PrepareGraph(ctx, tenantID); err != nil {
			if errors.Is(err, ErrAgeUnavailable) {
				logLine("graph batch for tenant %s skipped: %v", tenantID, err)
			} else {
				return settleError(msg, providerID, fmt.Errorf("prepare graph for tenant %s: %w", tenantID, err))
			}
		}
	}
	syncErr := SyncProvider(ctx, deps, tenantID, providerID)
	switch {
	case syncErr == nil:
		return msg.Ack()
	case errors.Is(syncErr, ErrProviderNotActive):
		logLine("provider %s in tenant %s not active: acked no-retry", providerID, tenantID)
		return msg.Ack()
	default:
		return settleError(msg, providerID, syncErr)
	}
}

// settleError nacks for redelivery, or terms at MaxDeliver deliveries
// (dead-letter), logged once with provider_id and the error.
func settleError(msg ActivatedMessage, providerID uuid.UUID, err error) error {
	delivered := 1
	if md, mdErr := msg.Metadata(); mdErr == nil && md != nil && md.NumDelivered > 0 {
		delivered = int(md.NumDelivered)
	}
	if delivered >= MaxAttempts {
		logLine("provider.activated for provider %s dead-lettered after %d deliveries: %v", providerID, delivered, err)
		return msg.Term()
	}
	logLine("provider.activated for provider %s delivery %d failed: %v", providerID, delivered, err)
	return msg.Nak()
}

// consumerJS is the minimal JetStream surface RunConsumer needs: ensure
// the durable consumer, then bind it as a pull subscription. It deliberately
// has no Subscribe method, so a push bind against the pull consumer no
// longer compiles. nats.JetStreamContext satisfies it.
type consumerJS interface {
	AddConsumer(stream string, cfg *nats.ConsumerConfig, opts ...nats.JSOpt) (*nats.ConsumerInfo, error)
	UpdateConsumer(stream string, cfg *nats.ConsumerConfig, opts ...nats.JSOpt) (*nats.ConsumerInfo, error)
	PullSubscribe(subj, durable string, opts ...nats.SubOpt) (*nats.Subscription, error)
}

// pullSubscription is the minimal pull-subscription surface the fetch loop
// needs. *nats.Subscription satisfies it.
type pullSubscription interface {
	Fetch(batch int, opts ...nats.PullOpt) ([]*nats.Msg, error)
	Drain() error
}

// runPullLoop is the pull fetch loop: it fetches one message at a time and
// dispatches each to handle. ErrTimeout (no message within the wait) just
// continues the loop; any other fetch error is returned. It returns nil
// once ctx is cancelled, after draining the subscription.
func runPullLoop(ctx context.Context, sub pullSubscription, handle func(*nats.Msg)) error {
	for {
		select {
		case <-ctx.Done():
			if err := sub.Drain(); err != nil {
				logLine("provider.activated consumer drain: %v", err)
			}
			return nil
		default:
		}
		msgs, err := sub.Fetch(1, nats.MaxWait(1*time.Second))
		if err != nil {
			if errors.Is(err, nats.ErrTimeout) {
				continue
			}
			return fmt.Errorf("providersync: fetch %q: %w", ConsumerName, err)
		}
		for _, m := range msgs {
			handle(m)
		}
	}
}

// RunConsumer is the consumer goroutine body: it ensures the durable
// consumer provider-activated-core on the PROVIDER stream, binds it as a
// pull subscription, and fetches each message to HandleProviderActivated
// with fresh Deps from newDeps. It returns when ctx is cancelled
// (subscription drained).
func RunConsumer(ctx context.Context, js consumerJS, newDeps func(ctx context.Context, tenantID string) (Deps, func(), error)) error {
	if js == nil {
		return errors.New("providersync: jetstream context is nil")
	}
	if newDeps == nil {
		return errors.New("providersync: deps constructor is nil")
	}
	cfg := ConsumerConfig()
	if _, err := js.AddConsumer(StreamName, cfg); err != nil {
		if _, updateErr := js.UpdateConsumer(StreamName, cfg); updateErr != nil {
			return fmt.Errorf("providersync: ensure consumer %q: %w", ConsumerName, updateErr)
		}
	}
	sub, err := js.PullSubscribe(StreamSubjects[0], ConsumerName, nats.BindStream(StreamName))
	if err != nil {
		return fmt.Errorf("providersync: subscribe %q: %w", ConsumerName, err)
	}
	return runPullLoop(ctx, sub, func(m *nats.Msg) {
		deps, cleanup, depsErr := newDepsDeps(ctx, m, newDeps)
		if depsErr != nil {
			logLine("provider.activated deps build failed: %v", depsErr)
			_ = m.Nak()
			return
		}
		_ = HandleProviderActivated(ctx, deps, natsActivatedMessage{m: m})
		cleanup()
	})
}

// newDepsDeps peeks the message's tenant (payload first, header second)
// to build per-tenant Deps. A malformed message still gets Deps built so
// HandleProviderActivated terms it deterministically.
func newDepsDeps(ctx context.Context, m *nats.Msg, newDeps func(ctx context.Context, tenantID string) (Deps, func(), error)) (Deps, func(), error) {
	var payload activatedPayload
	tenantID := ""
	if err := json.Unmarshal(m.Data, &payload); err == nil {
		tenantID = strings.TrimSpace(payload.TenantID)
	}
	if tenantID == "" {
		tenantID = m.Header.Get(TenantIDHeader)
	}
	return newDeps(ctx, tenantID)
}
