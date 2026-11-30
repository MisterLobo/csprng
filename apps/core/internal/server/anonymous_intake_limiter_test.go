package server

import (
	"context"
	"errors"
	"testing"

	"github.com/csprng/core/internal/availability"
	"google.golang.org/grpc/metadata"
)

func testIntakeLimiter(sustained, burst availability.Counter) *AnonymousIntakeLimiter {
	return &AnonymousIntakeLimiter{
		Sustained: sustained,
		Burst:     burst,
		Audit:     &availability.RecordingAuditSink{},
	}
}

func TestAnonymousIntakeLimiterAllowsUnderCeilings(t *testing.T) {
	limiter := testIntakeLimiter(availability.NewInMemoryCounter(), availability.NewInMemoryCounter())
	if err := limiter.Check(context.Background(), "iph-test-1"); err != nil {
		t.Fatalf("first intake check = %v, want allow", err)
	}
}

func TestAnonymousIntakeLimiterBurstBindsFirst(t *testing.T) {
	// Mirrors the consumer precedent (TestNTQ2): the 10s burst tier
	// binds before the 60/min sustained tier on rapid intake flood.
	limiter := testIntakeLimiter(availability.NewInMemoryCounter(), availability.NewInMemoryCounter())
	ctx := context.Background()
	for i := 0; i < int(availability.ConsumerBurstLimit); i++ {
		if err := limiter.Check(ctx, "iph-flood"); err != nil {
			t.Fatalf("burst request %d denied early: %v", i+1, err)
		}
	}
	if err := limiter.Check(ctx, "iph-flood"); !errors.Is(err, errIntakeRateLimited) {
		t.Fatalf("burst+1 check = %v, want rate-limited deny", err)
	}
}

func TestAnonymousIntakeLimiterSustainedBinds(t *testing.T) {
	// Burst disabled: the sustained tier alone admits exactly
	// ConsumerSustainedLimit then denies (the NT-Q1 shape, minus L2).
	limiter := testIntakeLimiter(availability.NewInMemoryCounter(), nil)
	ctx := context.Background()
	for i := 0; i < int(availability.ConsumerSustainedLimit); i++ {
		if err := limiter.Check(ctx, "iph-sustained"); err != nil {
			t.Fatalf("sustained request %d denied early: %v", i+1, err)
		}
	}
	if err := limiter.Check(ctx, "iph-sustained"); !errors.Is(err, errIntakeRateLimited) {
		t.Fatalf("sustained+1 check = %v, want rate-limited deny", err)
	}
}

func TestAnonymousIntakeLimiterIsPerSource(t *testing.T) {
	// Exhausting one source hash never touches another source's
	// buckets: per-source isolation is the anti-flood point.
	limiter := testIntakeLimiter(availability.NewInMemoryCounter(), nil)
	ctx := context.Background()
	for i := 0; i < int(availability.ConsumerSustainedLimit); i++ {
		if err := limiter.Check(ctx, "iph-noisy"); err != nil {
			t.Fatalf("noisy request %d denied early: %v", i+1, err)
		}
	}
	if err := limiter.Check(ctx, "iph-noisy"); !errors.Is(err, errIntakeRateLimited) {
		t.Fatalf("noisy exhausted = %v, want deny", err)
	}
	if err := limiter.Check(ctx, "iph-quiet"); err != nil {
		t.Fatalf("quiet source after noisy exhaustion = %v, want allow", err)
	}
}

type errorCounter struct{ err error }

func (c *errorCounter) Incr(context.Context, availability.CounterKey, availability.Window) (availability.Sample, error) {
	return availability.Sample{}, c.err
}
func (c *errorCounter) Close() error { return nil }

func TestAnonymousIntakeLimiterFailClosed(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name    string
		limiter *AnonymousIntakeLimiter
		hash    string
	}{
		{"nil limiter", nil, "iph-x"},
		{"nil sustained counter", &AnonymousIntakeLimiter{Audit: &availability.RecordingAuditSink{}}, "iph-x"},
		{"empty hash buckets nothing", testIntakeLimiter(availability.NewInMemoryCounter(), nil), ""},
		{"sustained outage", testIntakeLimiter(&errorCounter{err: context.DeadlineExceeded}, nil), "iph-x"},
		{"burst outage", testIntakeLimiter(availability.NewInMemoryCounter(), &errorCounter{err: context.DeadlineExceeded}), "iph-x"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.limiter.Check(ctx, c.hash)
			if !errors.Is(err, errIntakeLimiterUnavailable) {
				t.Fatalf("Check = %v, want fail-closed unavailable deny (never allow, never rate-limited)", err)
			}
		})
	}
}

func TestAnonymousIntakeLimiterDeniesAreAudited(t *testing.T) {
	sink := &availability.RecordingAuditSink{}
	limiter := &AnonymousIntakeLimiter{Sustained: availability.NewInMemoryCounter(), Audit: sink}
	ctx := context.Background()
	for i := 0; i <= int(availability.ConsumerSustainedLimit); i++ {
		_ = limiter.Check(ctx, "iph-audited")
	}
	events := sink.Events()
	if len(events) != 1 {
		t.Fatalf("denial audit events = %d, want exactly 1 (allows are silent)", len(events))
	}
	ev := events[0]
	if ev.Status != 429 || ev.IPHash != "iph-audited" {
		t.Errorf("denial event = %+v, want 429 carrying the source hash", ev)
	}
	if ev.Reason == "" || ev.Action == "" {
		t.Errorf("denial event = %+v, want action + reason dimensions", ev)
	}
}

func TestAnonymousIntakeIPHashPrefersForwardedClient(t *testing.T) {
	mdCtx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-forwarded-for", "203.0.113.7, 10.0.0.1"))
	got := anonymousIntakeIPHash(mdCtx)
	want := availability.IdentityHash(anonymousIntakeKeyNamespace, "203.0.113.7")
	if got != want {
		t.Errorf("forwarded hash = %q, want first-hop hash %q", got, want)
	}
	if got == "203.0.113.7" {
		t.Errorf("raw IP survived hashing")
	}
}

func TestAnonymousIntakeIPHashEmptyWithoutSource(t *testing.T) {
	if got := anonymousIntakeIPHash(context.Background()); got != "" {
		t.Errorf("sourceless hash = %q, want empty (Check denies it fail-closed)", got)
	}
}
