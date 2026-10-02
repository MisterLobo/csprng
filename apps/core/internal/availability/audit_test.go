package availability

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/bookingconfig"
)

type blockingAuditSink struct {
	mu      sync.Mutex
	calls   int
	release chan struct{}
}

func (s *blockingAuditSink) Record(AuditEvent) {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	<-s.release
}

func (s *blockingAuditSink) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func TestAuditIdentityFieldsAreFingerprinted(t *testing.T) {
	event := SanitizeAuditEvent(AuditEvent{
		ActorID: "user@example.test",
		Kid:     "tenant-raw",
	})
	if event.ActorID != IdentityHash("tenant-raw", "user@example.test") {
		t.Fatalf("actor fingerprint=%q, want IdentityHash(kid, sub)", event.ActorID)
	}
	if event.Kid == "tenant-raw" || event.Kid == "" {
		t.Fatalf("tenant scope was not fingerprinted: %q", event.Kid)
	}
	if strings.Contains(event.ActorID, "user@example.test") || strings.Contains(event.Kid, "tenant-raw") {
		t.Fatalf("raw identity survived sanitization: %+v", event)
	}
	routed := SanitizeAuditEvent(AuditEvent{ActorID: "user@example.test", Kid: "tenant-raw", TenantID: "tenant-raw"})
	if routed.TenantID != "tenant-raw" {
		t.Fatalf("platform routing tenant was unexpectedly rewritten: %+v", routed)
	}

	denial := SanitizeDenialEvent(&bookingconfig.DenialEvent{ActorID: "sub-raw", Kid: "kid-raw"})
	if denial.ActorID != IdentityHash("kid-raw", "sub-raw") || denial.Kid == "kid-raw" {
		t.Fatalf("denial identity sanitization=%+v", denial)
	}
}

func TestDenialSinkAdapterUsesBookingconfigContract(t *testing.T) {
	recording := &bookingconfig.RecordingSink{}
	adapter := DenialSinkAdapter{Sink: recording}
	adapter.Record(AuditEvent{Outcome: "success", Action: "hit"})
	if recording.Count() != 0 {
		t.Fatal("success hit was emitted as a denial")
	}
	adapter.Record(AuditEvent{Outcome: "denied", Action: "availability.query.denied", ActorID: "C1", Role: "consumer", ResourceType: "availability", ResourceID: "P1", Reason: "cross-tenant", Status: 403, Kid: "kid-A"})
	if recording.Count() != 1 {
		t.Fatalf("denial sink count=%d, want 1", recording.Count())
	}
}

func TestDenialSinkAdapterCanForwardFullOutcomeSet(t *testing.T) {
	full := &RecordingAuditSink{}
	adapter := DenialSinkAdapter{Full: full}
	adapter.Record(AuditEvent{Outcome: "success", Action: "hit", ActorID: "C1", Kid: "kid-A"})
	adapter.Record(AuditEvent{Outcome: "denied", Action: "denied", ActorID: "C1", Kid: "kid-A"})
	if got := len(full.Events()); got != 2 {
		t.Fatalf("full-outcome adapter events=%d, want success + denial", got)
	}
}

func TestQueryServiceRejectsImplicitNopAudit(t *testing.T) {
	if svc := NewQueryService(ServiceConfig{}); svc.serviceConstructionError() == nil {
		t.Fatal("nil audit sink must not silently construct a usable service")
	}
	if svc := NewQueryService(ServiceConfig{Audit: NopAuditSink{}}); svc.serviceConstructionError() == nil {
		t.Fatal("explicit production Nop sink must be rejected")
	}
	if svc := NewQueryService(ServiceConfig{Audit: NopAuditSink{}, allowNopAudit: true}); svc.serviceConstructionError() != nil {
		t.Fatalf("package test escape hatch failed: %v", svc.serviceConstructionError())
	}
}

func TestRequireAsyncAuditBoundsSynchronousInjectedSink(t *testing.T) {
	downstream := &blockingAuditSink{release: make(chan struct{})}
	svc := NewQueryService(ServiceConfig{Audit: downstream, RequireAsyncAudit: true})
	async, ok := svc.audit.(*AsyncAuditSink)
	if !ok {
		t.Fatalf("production audit sink=%T, want AsyncAuditSink", svc.audit)
	}
	done := make(chan struct{})
	go func() {
		svc.record(AuditEvent{Action: "hit", Outcome: "success"})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("synchronous audit blocked service record")
	}
	close(downstream.release)
	if err := async.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCallerLimiterResetTrackingIsBounded(t *testing.T) {
	limiter := NewCallerLimiter(NewInMemoryCounter(), nil, nil)
	for i := 0; i < maxLimiterResetEntries+128; i++ {
		caller := Caller{Authenticated: true, Role: RoleConsumer, UserID: string(rune(i + 1)), Kid: "kid-A"}
		if apiErr := limiter.Check(context.Background(), caller, false); apiErr != nil {
			t.Fatalf("check %d: %+v", i, apiErr)
		}
	}
	limiter.mu.Lock()
	got := len(limiter.previous)
	limiter.mu.Unlock()
	if got > maxLimiterResetEntries {
		t.Fatalf("reset tracking entries=%d, want <=%d", got, maxLimiterResetEntries)
	}
}

func TestAsyncRateLimitMetricsPrometheusName(t *testing.T) {
	metrics := &AsyncRateLimitMetrics{}
	metrics.ObserveCounterReset()
	var out bytes.Buffer
	if err := metrics.WritePrometheus(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), ValkeyEvictionRateMetricName) || !strings.Contains(out.String(), " 1\n") {
		t.Fatalf("metric output=%q", out.String())
	}
	if err := metrics.WritePrometheus(nil); err == nil {
		t.Fatal("nil metrics writer must fail")
	}
}

func TestAsyncAuditSinkDoesNotBlockRequestPath(t *testing.T) {
	downstream := &blockingAuditSink{release: make(chan struct{})}
	sink := NewAsyncAuditSink(downstream, 2, 1)
	defer sink.Close()

	done := make(chan struct{})
	go func() {
		sink.Record(AuditEvent{Action: "test", Status: 200})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("Record blocked on downstream audit")
	}

	// The worker may not have started yet; release it before closing so
	// the test cannot leak a goroutine.
	close(downstream.release)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := sink.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if downstream.count() != 1 {
		t.Fatalf("downstream calls=%d, want 1", downstream.count())
	}
}

func TestAsyncAuditSinkSamplesAndAggregates(t *testing.T) {
	recording := &RecordingAuditSink{}
	sink := NewAsyncAuditSink(recording, 8, 3)
	for i := 0; i < 9; i++ {
		sink.Record(AuditEvent{Action: "hit", Status: 200})
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := sink.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if err := sink.Close(); err != nil {
		t.Fatal(err)
	}
	if got := len(recording.Events()); got != 4 {
		t.Fatalf("sampled events=%d, want 4 (first + every third)", got)
	}
	if sink.Dropped() == 0 {
		t.Fatal("sampled events must be counted as dropped")
	}
}

func TestAsyncAuditSinkNeverSamplesDenialsOrValidationRefusals(t *testing.T) {
	recording := &RecordingAuditSink{}
	sink := NewAsyncAuditSink(recording, 32, 3)
	for i := 0; i < 9; i++ {
		sink.Record(AuditEvent{Action: "availability.query.denied", Outcome: "denied", Status: 403})
		sink.Record(AuditEvent{Action: "availability.query.validation_rejected", Outcome: "rejected", Status: 422})
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := sink.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if err := sink.Close(); err != nil {
		t.Fatal(err)
	}
	if got := len(recording.Events()); got != 18 {
		t.Fatalf("required audit events=%d, want 18", got)
	}
	if sink.Dropped() != 0 {
		t.Fatalf("required outcomes were sampled/dropped: %d", sink.Dropped())
	}
}

func TestAsyncRateLimitMetricsAndResetObservation(t *testing.T) {
	metrics := &AsyncRateLimitMetrics{}
	counter := &resetCounter{counts: []int64{1, 2, 1}}
	limiter := NewCallerLimiter(counter, nil, metrics)
	caller := Caller{Authenticated: true, Role: RoleConsumer, UserID: "C1", Kid: "kid-A"}
	for i := 0; i < 3; i++ {
		if apiErr := limiter.Check(context.Background(), caller, false); apiErr != nil {
			t.Fatalf("check %d: %+v", i, apiErr)
		}
	}
	if got := metrics.Snapshot(); got != 1 {
		t.Fatalf("counter reset observations=%d, want 1", got)
	}
}

type resetCounter struct {
	counts []int64
	index  int
}

func (c *resetCounter) Incr(context.Context, CounterKey, Window) (Sample, error) {
	if c.index >= len(c.counts) {
		return Sample{Count: c.counts[len(c.counts)-1], ResetIn: time.Minute}, nil
	}
	n := c.counts[c.index]
	c.index++
	return Sample{Count: n, ResetIn: time.Minute}, nil
}
func (c *resetCounter) Close() error { return nil }
