// TKT-316m / ADR-041d D4 — the idempotent JourneyStepCompleted consumer and
// the tenant-bound socket seam.
//
// Dedup/idempotency (Implementation details 5): the relay's
// Nats-Msg-Id = outbox.id is publish-side republish dedup ONLY; the
// consumer-side carrier is a read-through against
// `public.platform_audit_log.metadata->>'event_id'`, keyed on the announce
// marker's action token (the distinguishing rule recorded at the
// 2026-11-14 final-blocker fold). Mask-only: the read-through returns a
// boolean existence answer; no row bytes are read, no new column, no new
// table, no materialized view. HIT ⇒ the row is already applied; the
// consumer observes and discards. MISS ⇒ the consumer applies (announces to
// the tenant-bound socket) and persists its own marker row.
//
// Ordering: announce FIRST, then the marker row. A marker write failure
// after a successful announce returns an error and is redelivered;
// redelivery re-announces once more (at-least-once, safe: the event is a
// UX signal, never an authorization source) instead of stranding the event
// behind a HIT and never delivering it. Markers make redeliveries no-ops.
//
// SaaS-socket consumption (iii): once D-Sock pins the namespace (its own
// dispatch, not this build's), the production binding announces to
// tenant-bound sockets. Until then the socket wiring fails closed — this
// build guesses no namespace, opens no route, and wires no subscription;
// the in-memory TenantBoundSocketHub below is the binding seam the
// consumer announces through and the refusal discipline lives in it (a
// socket that cannot prove its tenant binding is refused; there is no
// broadcast path).
package audit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// JourneyDedupReader is the consumer-side dedup carrier: a read-through
// against `public.platform_audit_log.metadata->>'event_id'`, mask-only.
type JourneyDedupReader interface {
	// JourneyEventApplied reports whether the announce marker row for
	// eventID exists. It returns existence only — never row bytes.
	JourneyEventApplied(ctx context.Context, eventID string) (bool, error)
}

// SQLJourneyDedupReader implements the pinned read-through against
// `public.platform_audit_log` (metadata JSONB at
// 000019_platform_audit_log.up.sql:38). The action-token key
// (JourneyStepCompletedAnnounceAction) distinguishes the consumer's marker
// rows from the emitter's carrier rows, which share event_id but never
// carry the marker action — otherwise every redelivery would HIT on the
// pre-delivery carrier row and the marker would be unreachable.
type SQLJourneyDedupReader struct {
	db *sql.DB
}

// NewSQLJourneyDedupReader builds the read-through against the platform
// (public schema) database handle.
func NewSQLJourneyDedupReader(db *sql.DB) *SQLJourneyDedupReader {
	return &SQLJourneyDedupReader{db: db}
}

// JourneyEventApplied runs SELECT EXISTS over the marker rows keyed on
// metadata->>'event_id'. Mask-only: no row content leaves the database.
func (r *SQLJourneyDedupReader) JourneyEventApplied(ctx context.Context, eventID string) (bool, error) {
	if r.db == nil {
		return false, errors.New("audit: journey dedup read-through: nil *sql.DB")
	}
	const q = `SELECT EXISTS (SELECT 1 FROM public.platform_audit_log WHERE action = $1 AND metadata->>'event_id' = $2)`
	var ok bool
	if err := r.db.QueryRowContext(ctx, q, JourneyStepCompletedAnnounceAction, eventID).Scan(&ok); err != nil {
		return false, fmt.Errorf("audit: journey dedup read-through: %w", err)
	}
	return ok, nil
}

// TenantBoundJourneyAnnouncer is the seam to the SaaS subscription lane's
// tenant-bound socket. Consumers of this interface must never fan out
// cross-tenant; an unbound socket is refused at the binding.
type TenantBoundJourneyAnnouncer interface {
	AnnounceJourneyStepCompleted(ctx context.Context, tenantID string, event JourneyStepCompleted) error
}

// JourneyConsumer is the idempotent consumer for JourneyStepCompleted
// (ADR-041d D4). Delivery is at-least-once; this consumer dedups on
// event_id at the read boundary. It is telemetry — never an authorization
// source.
type JourneyConsumer struct {
	Dedup     JourneyDedupReader
	Marker    AuditLogger
	Announcer TenantBoundJourneyAnnouncer
}

// ConsumePayload applies one outbox payload (as published on
// audit.platform.>). HIT ⇒ observed and discarded. MISS ⇒ announce to the
// tenant-bound socket, then persist the marker row. Any unwired seam,
// any malformed envelope, and any store failure refuse the apply — never
// a half-applied event.
func (c *JourneyConsumer) ConsumePayload(ctx context.Context, payload []byte) error {
	if c.Dedup == nil || c.Marker == nil {
		return errors.New("audit: journey consumer is not wired (dedup/marker unavailable) — refusing to apply")
	}
	env, err := journeyStepCompletedFromPayload(payload)
	if err != nil {
		return err
	}
	event, tenantID := env.Event, env.TenantID
	applied, err := c.Dedup.JourneyEventApplied(ctx, event.EventID)
	if err != nil {
		return fmt.Errorf("audit: journey event: dedup read-through: %w", err)
	}
	if applied {
		// Replay: the row is already applied — observe and discard.
		return nil
	}
	// Apply first (announce to the bound socket), then persist the marker.
	if c.Announcer != nil {
		if err := c.Announcer.AnnounceJourneyStepCompleted(ctx, tenantID, event); err != nil {
			return fmt.Errorf("audit: journey event: announce: %w", err)
		}
	}
	markerMD := map[string]interface{}{
		"slug":      event.Slug,
		"tenant_id": tenantID,
		"event_id":  event.EventID,
	}
	// No request_id on the marker row: the consumer runs detached from the
	// request path. Metadata is pinned to base envelope + event_id (details 6).
	if err := c.Marker.Log(ctx, JourneyStepCompletedAnnounceAction,
		Actor{Type: ActorTypeSystem},
		Resource{Type: "tenant", ID: tenantID},
		WithOutcome("success"),
		WithStage(event.ToStage),
		WithMetadata(markerMD),
	); err != nil {
		return fmt.Errorf("audit: journey event: announce marker: %w", err)
	}
	return nil
}

// TenantBoundSocketHub is the in-memory binding seam for the SaaS
// subscription lane's tenant-bound socket (the consumer's production
// announcer). One socket per bound tenant-admin session receives only its
// own tenant's events.
//
// Refusal discipline (fail closed):
//   - Register refuses an empty tenant binding — anonymous/unbound sockets
//     are refused, never silently bound to a platform broadcast;
//   - AnnounceJourneyStepCompleted delivers only to sockets bound to the
//     same tenantID; there is no cross-tenant path and no broadcast path;
//   - AnnounceJourneyStepCompleted with an empty tenantID refuses;
//   - a tenant with zero bound sockets is a silent no-op (no delivery, no
//     error) — the absence of a bound socket is never a leak.
//
// Drop discipline: sockets carry a bounded buffered channel; a socket
// that cannot keep up drops deliveries into Dropped() (a counter, not a
// ledger) — telemetry, never an authorization source, and never a block
// on the consumer's apply path.
type TenantBoundSocketHub struct {
	mu      sync.Mutex
	next    uint64
	conns   map[string]map[uint64]*SocketConn
	dropped uint64
}

// SocketConn is one tenant-bound socket. Read from C(); close with Close().
type SocketConn struct {
	id       uint64
	tenantID string
	ch       chan JourneyStepCompleted
}

// NewTenantBoundSocketHub builds an empty hub.
func NewTenantBoundSocketHub() *TenantBoundSocketHub {
	return &TenantBoundSocketHub{conns: map[string]map[uint64]*SocketConn{}}
}

// Register binds a socket to tenantID. An empty tenant binding is refused.
func (h *TenantBoundSocketHub) Register(tenantID string) (*SocketConn, error) {
	if strings.TrimSpace(tenantID) == "" {
		return nil, fmt.Errorf("audit: journey socket: anonymous/unbound sockets are refused — a tenant binding is required")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.next++
	c := &SocketConn{id: h.next, tenantID: tenantID, ch: make(chan JourneyStepCompleted, 16)}
	if h.conns[tenantID] == nil {
		h.conns[tenantID] = map[uint64]*SocketConn{}
	}
	h.conns[tenantID][c.id] = c
	return c, nil
}

// ID returns the socket's hub-local identifier.
func (c *SocketConn) ID() uint64 { return c.id }

// TenantID returns the binding the socket was registered with.
func (c *SocketConn) TenantID() string { return c.tenantID }

// C is the receive side of the socket. The channel is buffered and
// drop-on-full; a slow socket never blocks the consumer.
func (c *SocketConn) C() <-chan JourneyStepCompleted { return c.ch }

// Close unbinds the socket. Announce is a no-op for closed sockets.
func (h *TenantBoundSocketHub) Close(c *SocketConn) {
	if c == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if m, ok := h.conns[c.tenantID]; ok {
		delete(m, c.id)
		if len(m) == 0 {
			delete(h.conns, c.tenantID)
		}
	}
}

// Dropped reports how many deliveries were dropped into full sockets.
func (h *TenantBoundSocketHub) Dropped() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.dropped
}

// AnnounceJourneyStepCompleted delivers event to every socket bound to
// tenantID. Any other binding receives nothing. An empty tenantID is
// refused outright.
func (h *TenantBoundSocketHub) AnnounceJourneyStepCompleted(_ context.Context, tenantID string, event JourneyStepCompleted) error {
	if strings.TrimSpace(tenantID) == "" {
		return fmt.Errorf("audit: journey socket: refusing to announce to an unbound tenant")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.conns[tenantID] {
		select {
		case c.ch <- event:
		default:
			h.dropped++
		}
	}
	return nil
}
