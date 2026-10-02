package availability

import (
	"context"
	"fmt"
	"sort"
	"testing"
	"time"
)

// TestCounterDimensions proves the amended port basics on the fake:
// all four D3 buckets over one identity are distinct counters, and
// every Sample carries the count plus an armed reset.
func TestCounterDimensions(t *testing.T) {
	f := NewInMemoryCounter()
	ctx := context.Background()
	key := CounterKey{Tenant: "kid-A", Subject: "C1"}
	targeted := CounterKey{Tenant: "kid-A", Subject: "C1", Target: "P1"}
	sustained := Window{TTL: time.Minute}
	burst := Window{Name: "burst", TTL: 10 * time.Second}

	for _, tc := range []struct {
		name   string
		key    CounterKey
		window Window
	}{
		{"caller sustained", key, sustained},
		{"caller burst", key, burst},
		{"caller x target", targeted, sustained},
		{"caller x target burst", targeted, burst},
	} {
		s, err := f.Incr(ctx, tc.key, tc.window)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if s.Count != 1 {
			t.Fatalf("%s: count = %d, want 1 (distinct bucket)", tc.name, s.Count)
		}
		if s.ResetIn <= 0 || s.ResetIn > tc.window.TTL {
			t.Fatalf("%s: ResetIn = %s, want armed (0, ttl]", tc.name, s.ResetIn)
		}
	}
	// The sustained bucket advances alone; the other three are
	// untouched.
	s, err := f.Incr(ctx, key, sustained)
	if err != nil {
		t.Fatal(err)
	}
	if s.Count != 2 {
		t.Fatalf("second sustained = %d, want 2", s.Count)
	}
}

// TestInMemoryCounterDistinguishesWindowAndTarget proves C5: the
// fake keys on identity ⊕ target ⊕ Window.Name. It MUST fail
// against the pre-amendment fake (keyed on IdentityHash alone),
// where the burst charge would silently share the sustained
// bucket.
func TestInMemoryCounterDistinguishesWindowAndTarget(t *testing.T) {
	f := NewInMemoryCounter()
	ctx := context.Background()
	key := CounterKey{Tenant: "kid-A", Subject: "C1"}
	sustained := Window{TTL: time.Minute}
	burst := Window{Name: "burst", TTL: 10 * time.Second}

	if _, err := f.Incr(ctx, key, sustained); err != nil {
		t.Fatal(err)
	}
	got, err := f.Incr(ctx, key, burst)
	if err != nil {
		t.Fatal(err)
	}
	if got.Count != 1 {
		t.Fatalf("burst over charged sustained identity = %d, want 1 (separate bucket)", got.Count)
	}
	targeted := CounterKey{Tenant: "kid-A", Subject: "C1", Target: "P1"}
	got, err = f.Incr(ctx, targeted, sustained)
	if err != nil {
		t.Fatal(err)
	}
	if got.Count != 1 {
		t.Fatalf("L2 over charged sustained identity = %d, want 1 (separate bucket)", got.Count)
	}
	if n := len(f.counts); n != 3 {
		t.Fatalf("fake holds %d buckets, want 3 distinct", n)
	}
}

// dimensionsService builds a QueryService with controllable clocks
// for both the request window and the counter fake, so windowed
// proofs advance time deterministically instead of sleeping.
func dimensionsService(sustained, burst Counter, svcNow *time.Time, counterNow *time.Time) *QueryService {
	if sc, ok := sustained.(*InMemoryCounter); ok && counterNow != nil {
		sc.now = func() time.Time { return *counterNow }
	}
	if bc, ok := burst.(*InMemoryCounter); ok && counterNow != nil {
		bc.now = func() time.Time { return *counterNow }
	}
	codec, _ := NewCursorCodec([]byte("0123456789abcdef0123456789abcdef"))
	return NewQueryService(ServiceConfig{
		Store: testStore(), IdentityResolver: testResolver(),
		Audit: NopAuditSink{}, Limiter: NewCallerLimiter(sustained, burst, nil),
		Cursor: codec, Clock: func() time.Time { return *svcNow }, allowNopAudit: true,
	})
}

func dimensionsRequest(provider string) QueryRequest {
	return QueryRequest{ProviderID: provider, StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: 100}
}

// TestNTQ1 proves the L1 sustained tier admits 60/min spread over a
// minute with the full dimension set live: 60 requests cycle
// P1/P2/P4 0.8s apart (inside one 60s window, ~13 per 10s burst
// window and ~20 per target, so no tighter tier binds first), and
// the 61st denies as RATE_LIMITED with a derived Retry-After.
func TestNTQ1(t *testing.T) {
	svcNow, _ := time.Parse(time.RFC3339, queryTestNow)
	counterNow := svcNow
	svc := dimensionsService(NewInMemoryCounter(), NewInMemoryCounter(), &svcNow, &counterNow)
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")
	targets := []string{"P1", "P2", "P4"}

	ctx := context.Background()
	for i := 0; i < int(ConsumerSustainedLimit); i++ {
		if _, apiErr := svc.Query(ctx, consumer, dimensionsRequest(targets[i%len(targets)])); apiErr != nil {
			t.Fatalf("spread request %d rejected: %+v", i+1, apiErr)
		}
		svcNow = svcNow.Add(800 * time.Millisecond)
		counterNow = counterNow.Add(800 * time.Millisecond)
	}
	_, apiErr := svc.Query(ctx, consumer, dimensionsRequest(targets[0]))
	if apiErr == nil || apiErr.Code != "RATE_LIMITED" {
		t.Fatalf("61st spread request = %+v, want RATE_LIMITED", apiErr)
	}
	if apiErr.RetryAfter <= 0 {
		t.Fatalf("61st Retry-After = %d, want derived positive window", apiErr.RetryAfter)
	}
}

// TestNTQ2 proves the burst tier: 16 requests inside 10s deny on
// the 16th at the limiter level, and through Query the tighter
// per-target burst (8/10s) binds first at the 9th.
func TestNTQ2(t *testing.T) {
	ctx := context.Background()
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")

	t.Run("limiter-burst-16th", func(t *testing.T) {
		limiter := NewCallerLimiter(NewInMemoryCounter(), NewInMemoryCounter(), nil)
		for i := 0; i < int(ConsumerBurstLimit); i++ {
			if apiErr := limiter.Check(ctx, consumer, false); apiErr != nil {
				t.Fatalf("burst request %d rejected early: %+v", i+1, apiErr)
			}
		}
		if apiErr := limiter.Check(ctx, consumer, false); apiErr == nil || apiErr.Code != "RATE_LIMITED" {
			t.Fatalf("16th burst request = %+v, want RATE_LIMITED", apiErr)
		}
	})

	t.Run("query-L2-burst-binds-first", func(t *testing.T) {
		store := testStore()
		svc := testService(store, testResolver(), nil, NewInMemoryCounter(), NewInMemoryCounter())
		for i := 0; i < 8; i++ {
			if _, apiErr := svc.Query(ctx, consumer, legalTestRequest()); apiErr != nil {
				t.Fatalf("burst request %d rejected early: %+v", i+1, apiErr)
			}
		}
		_, apiErr := svc.Query(ctx, consumer, legalTestRequest())
		if apiErr == nil || apiErr.Code != "RATE_LIMITED" {
			t.Fatalf("9th rapid request = %+v, want L2-burst RATE_LIMITED", apiErr)
		}
	})
}

// TestNTQ3 proves per-target isolation: exhausting P1's L2 ceiling
// denies the 31st while P2 still serves and the caller (L1) bucket
// is untouched.
func TestNTQ3(t *testing.T) {
	ctx := context.Background()
	store := testStore()
	svc := testService(store, testResolver(), nil, NewInMemoryCounter(), nil)
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")

	for i := 0; i < 30; i++ {
		if _, apiErr := svc.Query(ctx, consumer, dimensionsRequest("P1")); apiErr != nil {
			t.Fatalf("P1 request %d rejected early: %+v", i+1, apiErr)
		}
	}
	_, apiErr := svc.Query(ctx, consumer, dimensionsRequest("P1"))
	if apiErr == nil || apiErr.Code != "RATE_LIMITED" {
		t.Fatalf("31st P1 request = %+v, want L2 RATE_LIMITED", apiErr)
	}
	got, apiErr := svc.Query(ctx, consumer, dimensionsRequest("P2"))
	if apiErr != nil {
		t.Fatalf("P2 request after P1 exhaustion = %+v, want 200", apiErr)
	}
	if len(got.Slots) == 0 {
		t.Fatal("P2 request returned no slots, want the full bookable view")
	}
}

// TestNTQ16FourBucketWorstCase re-measures the at-limit evidence
// budget at the production key count: every sample is a full
// allow-path Query with all four D3 buckets live — 2 charges
// pre-snapshot (L1 sustained + caller burst) + 2 post-snapshot
// (L2 sustained + L2 burst) — plus slot generation and audit.
// Fresh counters per sample keep every sample on the identical
// 4-charge allow path; p95 over 256 samples must hold the 50ms
// hermetic evidence budget (ports.go:57-59 — explicitly not a
// production SLO, per TKT-153:106).
func TestNTQ16FourBucketWorstCase(t *testing.T) {
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")
	const samples = 256
	latencies := make([]time.Duration, 0, samples)
	for i := 0; i < samples; i++ {
		svc := testService(testStore(), testResolver(), nil, NewInMemoryCounter(), NewInMemoryCounter())
		start := time.Now()
		_, apiErr := svc.Query(context.Background(), consumer, legalTestRequest())
		latencies = append(latencies, time.Since(start))
		if apiErr != nil {
			t.Fatalf("sample %d rejected: %+v", i, apiErr)
		}
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p95 := latencies[int(float64(len(latencies))*0.95)-1]
	t.Logf("NT-Q16 four-bucket worst case: p95=%s budget=%s samples=%d split=2-pre(L1s+burst)+2-post(L2s+L2b)", p95, AtLimitP95Budget, len(latencies))
	if p95 > AtLimitP95Budget {
		t.Fatalf("four-bucket p95=%s, budget=%s", p95, AtLimitP95Budget)
	}
}

// TestNTQ13SweepBoundByGlobal proves the ADV-3 sweep bound: walking
// three providers at 20 queries each completes inside every
// per-target ceiling, then the L1 global binds the next query no
// matter which target it names.
func TestNTQ13SweepBoundByGlobal(t *testing.T) {
	ctx := context.Background()
	store := testStore()
	store.PutProvider(Provider{ID: "P5", Kid: "kid-A", OrgID: "org-A", Timezone: "UTC", SlotDurationMinutes: 60})
	blocks := make([]Block, 0, 7)
	for day := 0; day < 7; day++ {
		blocks = append(blocks, Block{Name: "office", DayOfWeek: day, StartLocal: "09:00", EndLocal: "17:00", Timezone: "UTC", IsActive: true})
	}
	store.PutBlocks("P5", blocks)
	svc := testService(store, testResolver(), nil, NewInMemoryCounter(), nil)
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")

	for _, target := range []string{"P1", "P2", "P4"} {
		for i := 0; i < 20; i++ {
			if _, apiErr := svc.Query(ctx, consumer, dimensionsRequest(target)); apiErr != nil {
				t.Fatalf("sweep %s request %d rejected: %+v", target, i+1, apiErr)
			}
		}
	}
	_, apiErr := svc.Query(ctx, consumer, dimensionsRequest("P5"))
	if apiErr == nil || apiErr.Code != "RATE_LIMITED" {
		t.Fatalf("post-sweep 4th-provider query = %+v, want L1-global RATE_LIMITED", apiErr)
	}
}

// TestNTQ11 proves fail-closed: a limiter backend error denies with
// 429 RATE_LIMIT_UNAVAILABLE — never 200 — on the sustained and on
// the burst position alike.
func TestNTQ11(t *testing.T) {
	ctx := context.Background()
	store := testStore()
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")

	t.Run("sustained-error", func(t *testing.T) {
		svc := testService(store, testResolver(), nil, &DisabledCounterForTest{}, nil)
		_, apiErr := svc.Query(ctx, consumer, legalTestRequest())
		if apiErr == nil || apiErr.Status != 429 || apiErr.Code != "RATE_LIMIT_UNAVAILABLE" {
			t.Fatalf("counter outage = %+v, want 429 RATE_LIMIT_UNAVAILABLE", apiErr)
		}
	})

	t.Run("burst-error", func(t *testing.T) {
		svc := testService(store, testResolver(), nil, NewInMemoryCounter(), &DisabledCounterForTest{})
		_, apiErr := svc.Query(ctx, consumer, legalTestRequest())
		if apiErr == nil || apiErr.Status != 429 || apiErr.Code != "RATE_LIMIT_UNAVAILABLE" {
			t.Fatalf("burst outage = %+v, want 429 RATE_LIMIT_UNAVAILABLE", apiErr)
		}
	})
}

// scriptedCounter returns a fixed Sample sequence (last repeats),
// so reset/no-reset shapes are provable without timing.
type scriptedCounter struct {
	samples []Sample
	index   int
	err     error
}

func (c *scriptedCounter) Incr(context.Context, CounterKey, Window) (Sample, error) {
	if c.err != nil {
		return Sample{}, c.err
	}
	if c.index >= len(c.samples) {
		return c.samples[len(c.samples)-1], nil
	}
	s := c.samples[c.index]
	c.index++
	return s, nil
}
func (c *scriptedCounter) Close() error { return nil }

// TestRetryAfterFromReset proves D5: RATE_LIMITED carries
// ceil(reset) seconds, and a bucket with no armed TTL denies as
// RATE_LIMIT_UNAVAILABLE — never as over-limit, never 200.
func TestRetryAfterFromReset(t *testing.T) {
	ctx := context.Background()
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")

	t.Run("derived-ceil", func(t *testing.T) {
		over := &scriptedCounter{samples: []Sample{{Count: ConsumerSustainedLimit + 1, ResetIn: 47500 * time.Millisecond}}}
		limiter := NewCallerLimiter(over, nil, nil)
		apiErr := limiter.Check(ctx, consumer, false)
		if apiErr == nil || apiErr.Code != "RATE_LIMITED" {
			t.Fatalf("over-limit = %+v, want RATE_LIMITED", apiErr)
		}
		if apiErr.RetryAfter != 48 {
			t.Fatalf("Retry-After = %d, want ceil(47.5s) = 48", apiErr.RetryAfter)
		}
	})

	t.Run("subsecond-floor", func(t *testing.T) {
		over := &scriptedCounter{samples: []Sample{{Count: ConsumerSustainedLimit + 1, ResetIn: 500 * time.Millisecond}}}
		limiter := NewCallerLimiter(over, nil, nil)
		apiErr := limiter.Check(ctx, consumer, false)
		if apiErr == nil || apiErr.Code != "RATE_LIMITED" || apiErr.RetryAfter != 1 {
			t.Fatalf("subsecond over-limit = %+v, want RATE_LIMITED Retry-After 1", apiErr)
		}
	})

	t.Run("unarmed-reset-is-unavailable", func(t *testing.T) {
		untrusted := &scriptedCounter{samples: []Sample{{Count: ConsumerSustainedLimit + 1}}}
		limiter := NewCallerLimiter(untrusted, nil, nil)
		apiErr := limiter.Check(ctx, consumer, false)
		if apiErr == nil || apiErr.Code != "RATE_LIMIT_UNAVAILABLE" {
			t.Fatalf("unarmed over-limit = %+v, want RATE_LIMIT_UNAVAILABLE", apiErr)
		}
		if apiErr.RetryAfter != RetryAfterSeconds {
			t.Fatalf("unavailable Retry-After = %d, want fixed %d", apiErr.RetryAfter, RetryAfterSeconds)
		}
	})
}

// TestLimiterChargesSustainedBeforeAnyOtherBucket proves the D4
// charge-order invariant that is only atomic in the rejected
// multi-key form: sustained → burst → L2 sustained → L2 burst, a
// short-circuit when sustained denies, 429 UNAVAILABLE on an
// injected error at each position, and never a 200 with a missing
// charge.
func TestLimiterChargesSustainedBeforeAnyOtherBucket(t *testing.T) {
	ctx := context.Background()
	store := testStore()
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")

	t.Run("order", func(t *testing.T) {
		shared := &recordingCounter{count: make(map[string]int64)}
		svc := testService(store, testResolver(), nil, shared, shared)
		if _, apiErr := svc.Query(ctx, consumer, legalTestRequest()); apiErr != nil {
			t.Fatal(apiErr)
		}
		shared.mu.Lock()
		defer shared.mu.Unlock()
		want := []counterCall{
			{kid: "kid-A", sub: "C1", target: "", window: Window{TTL: SustainedWindow}},
			{kid: "kid-A", sub: "C1", target: "", window: Window{Name: "burst", TTL: BurstWindow}},
			{kid: "kid-A", sub: "C1", target: "P1", window: Window{TTL: SustainedWindow}},
			{kid: "kid-A", sub: "C1", target: "P1", window: Window{Name: "burst", TTL: BurstWindow}},
		}
		if len(shared.calls) != len(want) {
			t.Fatalf("charge calls = %+v, want %d in order", shared.calls, len(want))
		}
		for i, w := range want {
			if shared.calls[i] != w {
				t.Fatalf("charge %d = %+v, want %+v", i, shared.calls[i], w)
			}
		}
	})

	t.Run("sustained-deny-short-circuits", func(t *testing.T) {
		shared := &recordingCounter{count: map[string]int64{
			"kid-A\x00C1\x00\x00": ConsumerSustainedLimit,
		}}
		svc := testService(store, testResolver(), nil, shared, shared)
		_, apiErr := svc.Query(ctx, consumer, legalTestRequest())
		if apiErr == nil || apiErr.Code != "RATE_LIMITED" {
			t.Fatalf("at-limit query = %+v, want RATE_LIMITED", apiErr)
		}
		shared.mu.Lock()
		defer shared.mu.Unlock()
		if len(shared.calls) != 1 {
			t.Fatalf("denied sustained charged %d buckets, want exactly 1 (no burst, no L2)", len(shared.calls))
		}
	})

	t.Run("error-at-each-position", func(t *testing.T) {
		for failAt := 0; failAt < 4; failAt++ {
			counter := &failAtCounter{failAt: failAt, count: make(map[string]int64)}
			svc := testService(store, testResolver(), nil, counter, counter)
			_, apiErr := svc.Query(ctx, consumer, legalTestRequest())
			if apiErr == nil || apiErr.Code != "RATE_LIMIT_UNAVAILABLE" {
				t.Fatalf("failAt=%d: query = %+v, want 429 RATE_LIMIT_UNAVAILABLE", failAt, apiErr)
			}
			if n := counter.calls(); n != failAt+1 {
				t.Fatalf("failAt=%d: %d charges ran, want %d (no charge skipped, none extra)", failAt, n, failAt+1)
			}
		}
	})
}

// failAtCounter errors on the failAt-th Incr (0-based) and counts
// every other bucket normally, so per-position error injection is
// deterministic.
type failAtCounter struct {
	callsN int
	failAt int
	count  map[string]int64
}

func (c *failAtCounter) Incr(_ context.Context, key CounterKey, window Window) (Sample, error) {
	n := c.callsN
	c.callsN++
	if n == c.failAt {
		return Sample{}, context.DeadlineExceeded
	}
	mapKey := key.Tenant + "\x00" + key.Subject + "\x00" + key.Target + "\x00" + window.Name
	c.count[mapKey]++
	return Sample{Count: c.count[mapKey], ResetIn: window.TTL}, nil
}
func (c *failAtCounter) Close() error { return nil }
func (c *failAtCounter) calls() int   { return c.callsN }

// TestZeroCountDeniesUnavailable proves the B6 guard across the
// widening: a zero count denies as 429 RATE_LIMIT_UNAVAILABLE —
// never 200, never RATE_LIMITED — on both tiers, with the
// nil-Counter case asserted alongside.
func TestZeroCountDeniesUnavailable(t *testing.T) {
	ctx := context.Background()
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")
	zero := &scriptedCounter{samples: []Sample{{ResetIn: time.Minute}}}

	for _, tc := range []struct {
		name    string
		limiter *CallerLimiter
	}{
		{"sustained-zero", NewCallerLimiter(zero, nil, nil)},
		{"burst-zero", NewCallerLimiter(&scriptedCounter{samples: []Sample{{Count: 1, ResetIn: time.Minute}}}, zero, nil)},
		{"nil-counter", NewCallerLimiter(nil, nil, nil)},
	} {
		if apiErr := tc.limiter.Check(ctx, consumer, false); apiErr == nil || apiErr.Code != "RATE_LIMIT_UNAVAILABLE" {
			t.Fatalf("%s: check = %+v, want 429 RATE_LIMIT_UNAVAILABLE", tc.name, apiErr)
		}
	}
}

// countingMetrics is a hermetic RateLimitMetrics.
type countingMetrics struct {
	n int
}

func (m *countingMetrics) ObserveCounterReset() { m.n++ }

// TestObserveResetKeysByWindowAndTarget proves B7: the reset signal
// is keyed by identity ⊕ target ⊕ Window.Name — a burst-only reset
// increments ObserveCounterReset exactly once while the sustained
// tier stays silent, and a sustained reset still signals.
func TestObserveResetKeysByWindowAndTarget(t *testing.T) {
	ctx := context.Background()
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")
	steady := Sample{Count: 5, ResetIn: time.Minute}

	t.Run("burst-only-reset", func(t *testing.T) {
		metrics := &countingMetrics{}
		sustained := &scriptedCounter{samples: []Sample{steady, steady, steady}}
		burst := &scriptedCounter{samples: []Sample{steady, steady, {Count: 1, ResetIn: 10 * time.Second}}}
		limiter := NewCallerLimiter(sustained, burst, metrics)
		for i := 0; i < 3; i++ {
			if apiErr := limiter.Check(ctx, consumer, false); apiErr != nil {
				t.Fatalf("check %d: %+v", i, apiErr)
			}
		}
		if metrics.n != 1 {
			t.Fatalf("reset observations = %d, want exactly 1 (burst-only)", metrics.n)
		}
	})

	t.Run("sustained-reset-intact", func(t *testing.T) {
		metrics := &countingMetrics{}
		sustained := &scriptedCounter{samples: []Sample{steady, {Count: 1, ResetIn: time.Minute}}}
		burst := &scriptedCounter{samples: []Sample{steady, steady}}
		limiter := NewCallerLimiter(sustained, burst, metrics)
		for i := 0; i < 2; i++ {
			if apiErr := limiter.Check(ctx, consumer, false); apiErr != nil {
				t.Fatalf("check %d: %+v", i, apiErr)
			}
		}
		if metrics.n != 1 {
			t.Fatalf("reset observations = %d, want exactly 1 (sustained)", metrics.n)
		}
	})
}

// TestEmptyTenantDeniesUnavailable proves the N4/C7 empty-Tenant
// outcome: a token without a tenant_id lands on empty-Tenant
// rejection → permanent 429 RATE_LIMIT_UNAVAILABLE (fail-closed
// and collision-free — no bucket is ever hashed from an empty
// identity — but a mislabeled denial; see the R1 statement in the
// ticket Verification).
func TestEmptyTenantDeniesUnavailable(t *testing.T) {
	ctx := context.Background()
	tenantless := Caller{Authenticated: true, Role: RolePlatformAdmin, UserID: "admin-1", Kid: ""}

	limiter := NewCallerLimiter(NewInMemoryCounter(), nil, nil)
	if apiErr := limiter.Check(ctx, tenantless, true); apiErr == nil || apiErr.Code != "RATE_LIMIT_UNAVAILABLE" {
		t.Fatalf("empty-tenant check = %+v, want 429 RATE_LIMIT_UNAVAILABLE", apiErr)
	}

	svc := testService(testStore(), testResolver(), nil, NewInMemoryCounter(), nil)
	if _, apiErr := svc.Query(ctx, tenantless, legalTestRequest()); apiErr == nil || apiErr.Code != "RATE_LIMIT_UNAVAILABLE" {
		t.Fatalf("empty-tenant query = %+v, want 429 RATE_LIMIT_UNAVAILABLE", apiErr)
	}
}

// TestResetSignalCapAcrossTiers proves the N4/C8 reset-signal cap
// holds as the window/target key space grows: observations stay
// bounded at maxLimiterResetEntries across sustained, burst, and
// per-target buckets, and the signal still fires once capped.
func TestResetSignalCapAcrossTiers(t *testing.T) {
	metrics := &countingMetrics{}
	limiter := NewCallerLimiter(NewInMemoryCounter(), NewInMemoryCounter(), metrics)
	sustainedWindow := Window{TTL: time.Minute}
	burstWindow := Window{Name: "burst", TTL: 10 * time.Second}

	for i := 0; i < maxLimiterResetEntries+256; i++ {
		key := CounterKey{Tenant: "kid-A", Subject: fmt.Sprintf("C-%d", i), Target: "P1"}
		window := sustainedWindow
		if i%3 == 0 {
			window = burstWindow
		}
		if i%5 == 0 {
			key.Target = ""
		}
		limiter.observeReset(key, window, 2)
	}
	limiter.mu.Lock()
	got := len(limiter.previous)
	limiter.mu.Unlock()
	if got > maxLimiterResetEntries {
		t.Fatalf("reset tracking entries=%d, want <=%d across tiers", got, maxLimiterResetEntries)
	}
	// The signal still fires once capped: a burst-only reset on a
	// fresh identity observes exactly once.
	fresh := CounterKey{Tenant: "kid-A", Subject: "fresh", Target: "P9"}
	limiter.observeReset(fresh, sustainedWindow, 5)
	limiter.observeReset(fresh, burstWindow, 5)
	limiter.observeReset(fresh, burstWindow, 1)
	if metrics.n != 1 {
		t.Fatalf("post-cap reset observations = %d, want 1", metrics.n)
	}
}
