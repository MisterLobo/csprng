package availability

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/csprng/core/internal/bookingconfig"
)

// DenialSinkAdapter bridges query denial events to the existing
// bookingconfig.DenialSink contract. It is intentionally an adapter, not
// a second audit schema; wrap it in AsyncAuditSink for request-path use.
type DenialSinkAdapter struct {
	Sink bookingconfig.DenialSink
	// Full, when supplied, receives every outcome. Sink remains the
	// legacy bookingconfig denial-only bridge; production availability
	// wiring uses a durable full-outcome sink instead of silently dropping
	// successful/rate events through this adapter.
	Full AuditSink
}

// Record implements AuditSink.
func (a DenialSinkAdapter) Record(event AuditEvent) {
	event = SanitizeAuditEvent(event)
	if a.Full != nil {
		a.Full.Record(event)
		return
	}
	if a.Sink == nil || event.Outcome != "denied" {
		return
	}
	a.Sink.RecordDenial(bookingconfig.DenialEvent{
		Action:       event.Action,
		ActorID:      event.ActorID,
		Role:         event.Role,
		ResourceType: event.ResourceType,
		ResourceID:   event.ResourceID,
		Reason:       event.Reason,
		Status:       event.Status,
		Kid:          event.Kid,
	})
}

// AuditDownstreamIsNop makes nested Nop sinks visible to construction
// guards, including the case where a Nop sink is wrapped by an adapter.
func (a DenialSinkAdapter) AuditDownstreamIsNop() bool {
	return a.Full == nil || isNopAuditSink(a.Full)
}

func isNopAuditSink(sink AuditSink) bool {
	switch value := sink.(type) {
	case NopAuditSink, *NopAuditSink:
		return true
	case interface{ AuditDownstreamIsNop() bool }:
		return value.AuditDownstreamIsNop()
	default:
		return false
	}
}

func isAsyncAuditSink(sink AuditSink) bool {
	_, ok := sink.(interface{ IsAsyncAuditSink() })
	return ok
}

func isDenialOnlyAuditSink(sink AuditSink) bool {
	switch adapter := sink.(type) {
	case DenialSinkAdapter:
		return adapter.Full == nil
	case *DenialSinkAdapter:
		return adapter == nil || adapter.Full == nil
	default:
		return false
	}
}

func auditActorID(kid, sub string) string {
	if kid == "" && sub == "" {
		return ""
	}
	return IdentityHash(kid, sub)
}

func auditScopeHash(kid string) string {
	if kid == "" {
		return ""
	}
	return IdentityHash(kid, "availability.tenant")
}

// SanitizeAuditEvent enforces the event identity contract at the sink
// boundary. The query service constructs events from raw caller fields,
// while adapters and async workers may receive events from other
// callers; sanitizing in both places prevents a future call site from
// accidentally reintroducing raw sub/tenant values.
func SanitizeAuditEvent(event AuditEvent) AuditEvent {
	if event.ActorID == "" && event.Kid == "" {
		return event
	}
	if isFingerprint(event.ActorID) && (event.Kid == "" || isFingerprint(event.Kid)) {
		return event
	}
	rawActor := event.ActorID
	rawKid := event.Kid
	if rawActor != "" && !isFingerprint(rawActor) {
		rawActor = event.ActorID
	}
	if rawKid != "" && !isFingerprint(rawKid) {
		rawKid = event.Kid
	}
	if rawActor != "" || rawKid != "" {
		event.ActorID = auditActorID(rawKid, rawActor)
	}
	if rawKid != "" {
		event.Kid = auditScopeHash(rawKid)
	}
	return event
}

func isFingerprint(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// SanitizeDenialEvent applies the same identity discipline to the
// bookingconfig event carried inside an APIError.
func SanitizeDenialEvent(event *bookingconfig.DenialEvent) *bookingconfig.DenialEvent {
	if event == nil {
		return nil
	}
	copyEvent := *event
	sanitized := SanitizeAuditEvent(AuditEvent{
		Action:       copyEvent.Action,
		ActorID:      copyEvent.ActorID,
		Role:         copyEvent.Role,
		ResourceType: copyEvent.ResourceType,
		ResourceID:   copyEvent.ResourceID,
		Reason:       copyEvent.Reason,
		Status:       copyEvent.Status,
		Outcome:      "denied",
		Kid:          copyEvent.Kid,
	})
	copyEvent.ActorID = sanitized.ActorID
	copyEvent.Kid = sanitized.Kid
	return &copyEvent
}

// RecordingAuditSink is a deterministic test sink. Production code
// should use AsyncAuditSink so a request never waits for the downstream
// emitter.
type RecordingAuditSink struct {
	mu     sync.Mutex
	events []AuditEvent
}

// Record implements AuditSink.
func (s *RecordingAuditSink) Record(event AuditEvent) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.events = append(s.events, event)
	s.mu.Unlock()
}

// Events returns a copy of the recorded events.
func (s *RecordingAuditSink) Events() []AuditEvent {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]AuditEvent, len(s.events))
	copy(out, s.events)
	return out
}

// Reset clears the recording sink.
func (s *RecordingAuditSink) Reset() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.events = nil
	s.mu.Unlock()
}

type auditCommand struct {
	event *AuditEvent
}

// AsyncAuditSink decouples audit emission from the request path and
// samples/aggregates allowed-hit volume before it reaches the downstream
// sink. Denials and validation refusals use a separate reserved queue and
// bypass sampling; they are never treated as disposable hit volume. A full
// required queue is still counted and dropped rather than blocking the
// request path, but normal allowed-hit traffic cannot consume its slots.
type AsyncAuditSink struct {
	downstream    AuditSink
	requiredQueue chan auditCommand
	allowedQueue  chan auditCommand
	sampleEvery   uint64
	seen          atomic.Uint64
	dropped       atomic.Uint64
	accepted      atomic.Uint64
	processed     atomic.Uint64
	closed        atomic.Bool

	mu sync.Mutex
	wg sync.WaitGroup
}

// IsAsyncAuditSink marks the worker-backed sink for production wiring
// checks. It is intentionally a marker only; the queue and sampling
// behavior remain encapsulated.
func (*AsyncAuditSink) IsAsyncAuditSink() {}

// AuditDownstreamIsNop lets construction guards see through an async
// wrapper so wrapping a Nop sink cannot turn it into a seemingly durable
// production dependency.
func (s *AsyncAuditSink) AuditDownstreamIsNop() bool {
	return s != nil && isNopAuditSink(s.downstream)
}

// NewAsyncAuditSink starts one bounded worker. sampleEvery <= 1 keeps
// every allowed hit; a larger value keeps the first allowed hit and then
// every Nth allowed hit as a volume sample. Required security outcomes
// bypass that sampler. The downstream sink is called only by the worker
// goroutine.
func NewAsyncAuditSink(downstream AuditSink, queueSize int, sampleEvery uint64) *AsyncAuditSink {
	if queueSize < 1 {
		queueSize = 256
	}
	if sampleEvery == 0 {
		sampleEvery = 1
	}
	sink := &AsyncAuditSink{
		downstream:    downstream,
		requiredQueue: make(chan auditCommand, queueSize*2),
		allowedQueue:  make(chan auditCommand, queueSize),
		sampleEvery:   sampleEvery,
	}
	sink.wg.Add(1)
	go sink.run()
	return sink
}

func (s *AsyncAuditSink) run() {
	defer s.wg.Done()
	required := s.requiredQueue
	allowed := s.allowedQueue
	for required != nil || allowed != nil {
		// Prefer security outcomes whenever one is already queued. The
		// second select still waits for new work when both queues are
		// empty and lets either channel close independently.
		select {
		case command, ok := <-required:
			if !ok {
				required = nil
				continue
			}
			s.process(command)
			continue
		default:
		}
		select {
		case command, ok := <-required:
			if !ok {
				required = nil
				continue
			}
			s.process(command)
		case command, ok := <-allowed:
			if !ok {
				allowed = nil
				continue
			}
			s.process(command)
		}
	}
}

func (s *AsyncAuditSink) process(command auditCommand) {
	if command.event != nil && s.downstream != nil {
		s.downstream.Record(*command.event)
	}
	s.processed.Add(1)
}

// Record implements AuditSink without waiting for the downstream emitter.
func (s *AsyncAuditSink) Record(event AuditEvent) {
	if s == nil || s.closed.Load() {
		return
	}
	event = SanitizeAuditEvent(event)
	required := auditOutcomeRequired(event)
	if !required {
		seen := s.seen.Add(1)
		if s.sampleEvery > 1 && seen != 1 && seen%s.sampleEvery != 0 {
			s.dropped.Add(1)
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed.Load() {
		return
	}
	queue := s.allowedQueue
	if required {
		queue = s.requiredQueue
	}
	select {
	case queue <- auditCommand{event: &event}:
		s.accepted.Add(1)
	default:
		// Required outcomes bypass sampling but remain bounded under
		// downstream failure; the drop counter makes saturation visible.
		s.dropped.Add(1)
	}
}

func auditOutcomeRequired(event AuditEvent) bool {
	return event.Outcome == "denied" || event.Outcome == "rejected"
}

// Dropped returns the number of sampled/full-queue events not handed to
// the downstream sink.
func (s *AsyncAuditSink) Dropped() uint64 {
	if s == nil {
		return 0
	}
	return s.dropped.Load()
}

// Flush waits until all commands accepted before the barrier have been
// processed. It takes an atomic accepted/processed snapshot instead of
// holding the enqueue mutex while waiting, so a full queue or a slow
// downstream cannot block concurrent request-path Record calls. It is
// intended for orderly shutdown/tests, not request handling.
func (s *AsyncAuditSink) Flush(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	if s.closed.Load() {
		s.mu.Unlock()
		return nil
	}
	target := s.accepted.Load()
	s.mu.Unlock()

	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for s.processed.Load() < target {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// Close stops accepting events and drains accepted commands with a
// bounded wait. A downstream AuditSink has no context-aware Record
// method, so a permanently blocked emitter must not turn process
// shutdown into an unbounded wait; the timeout is reported to the
// caller and the worker is left to finish if the emitter eventually
// unblocks.
func (s *AsyncAuditSink) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.closed.Swap(true) {
		s.mu.Unlock()
		return nil
	}
	close(s.requiredQueue)
	close(s.allowedQueue)
	s.mu.Unlock()

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("availability: async audit close: %w", ctx.Err())
	}
}

// ValkeyEvictionRateMetricName is the counter operators can rate() to
// observe the LRU-reset approximation. It intentionally says
// "observed_total": the Counter port cannot prove whether Valkey evicted
// a key or the fixed window simply expired.
const ValkeyEvictionRateMetricName = "csprng_availability_valkey_eviction_reset_observed_total"

// AsyncRateLimitMetrics is a minimal atomic metric holder for the
// counter-reset observation. It deliberately does not claim that every
// reset was an LRU eviction; Valkey's allkeys-lru behavior makes this an
// approximation signal.
type AsyncRateLimitMetrics struct {
	CounterResets atomic.Uint64
}

// ObserveCounterReset implements RateLimitMetrics.
func (m *AsyncRateLimitMetrics) ObserveCounterReset() {
	if m != nil {
		m.CounterResets.Add(1)
	}
}

// Snapshot returns a point-in-time metric value.
func (m *AsyncRateLimitMetrics) Snapshot() uint64 {
	if m == nil {
		return 0
	}
	return m.CounterResets.Load()
}

// WritePrometheus emits the metric in Prometheus text format. A rate
// query (for example, rate(<name>[5m])) is the operator-facing view;
// the counter itself remains cheap and lock-free on the request path.
func (m *AsyncRateLimitMetrics) WritePrometheus(w io.Writer) error {
	if w == nil {
		return fmt.Errorf("availability: nil metrics writer")
	}
	_, err := fmt.Fprintf(w, "# HELP %s Valkey counter resets observed after a prior non-zero count (LRU approximation, not proof).\n# TYPE %s counter\n%s %d\n", ValkeyEvictionRateMetricName, ValkeyEvictionRateMetricName, ValkeyEvictionRateMetricName, m.Snapshot())
	return err
}

// AuditFlushTimeout is a bounded shutdown helper for callers that do
// not want to wait indefinitely on a downstream sink.
func AuditFlushTimeout(sink *AsyncAuditSink) {
	if sink == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = sink.Flush(ctx)
}
