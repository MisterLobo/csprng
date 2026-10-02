package availability

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/uptrace/bun"
)

const queryTestNow = "2026-09-25T12:00:00Z"

func testQueryCaller(role Role, id, kid, providerID, orgID string) Caller {
	return Caller{Authenticated: true, Role: role, UserID: id, Kid: kid, ProviderID: providerID, OrgID: orgID}
}

func testResolver() MapIdentityResolver {
	return MapIdentityResolver{
		"kid-A\x00u_p1":      {ProviderID: "P1", OrgID: "org-A"},
		"kid-A\x00u_p2":      {ProviderID: "P2", OrgID: "org-A"},
		"kid-A\x00u_admin_a": {ProviderID: "", OrgID: "org-A"},
		"kid-A\x00u_admin_b": {ProviderID: "", OrgID: "org-B"},
	}
}

func testStore() *MemoryStore {
	store := NewMemoryStore()
	store.PutProvider(Provider{ID: "P1", Kid: "kid-A", OrgID: "org-A", Timezone: "UTC", SlotDurationMinutes: 60})
	store.PutProvider(Provider{ID: "P2", Kid: "kid-A", OrgID: "org-A", Timezone: "UTC", SlotDurationMinutes: 60})
	store.PutProvider(Provider{ID: "P4", Kid: "kid-A", OrgID: "org-B", Timezone: "UTC", SlotDurationMinutes: 60})
	store.PutProvider(Provider{ID: "P3", Kid: "kid-B", OrgID: "org-B", Timezone: "UTC", SlotDurationMinutes: 60})
	blocks := make([]Block, 0, 7)
	for day := 0; day < 7; day++ {
		blocks = append(blocks, Block{Name: "office", DayOfWeek: day, StartLocal: "09:00", EndLocal: "17:00", Timezone: "UTC", IsActive: true})
	}
	store.PutBlocks("P1", blocks)
	store.PutBlocks("P2", blocks)
	store.PutBlocks("P4", blocks)
	store.PutBlocks("P3", blocks)
	reason := "handover note"
	start, end := "18:00", "19:00"
	store.PutOverrides("P1", []Override{{ID: "ovr-1", ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-09-25", StartLocal: &start, EndLocal: &end, Timezone: "UTC", IsBlocking: false, Reason: &reason}})
	store.PutOverride(OverrideRecord{Override: Override{ID: "ovr-1", ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-09-25", StartLocal: &start, EndLocal: &end, Timezone: "UTC", IsBlocking: false, Reason: &reason}, Provider: Provider{ID: "P1", Kid: "kid-A", OrgID: "org-A"}})
	return store
}

func testService(store Store, resolver IdentityResolver, audit AuditSink, sustained, burst Counter) *QueryService {
	now, _ := time.Parse(time.RFC3339, queryTestNow)
	codec, _ := NewCursorCodec([]byte("0123456789abcdef0123456789abcdef"))
	allowNop := false
	if audit == nil {
		audit = NopAuditSink{}
		allowNop = true
	}
	return NewQueryService(ServiceConfig{
		Store: store, IdentityResolver: resolver, Audit: audit,
		Limiter: NewCallerLimiter(sustained, burst, nil), Cursor: codec,
		Clock: func() time.Time { return now }, allowNopAudit: allowNop,
	})
}

func legalTestRequest() QueryRequest {
	return QueryRequest{ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: 100}
}

func TestQueryAuthZViewsAndShape(t *testing.T) {
	store := testStore()
	resolver := testResolver()
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")
	providerOther := testQueryCaller(RoleProvider, "u_p2", "kid-A", "P2", "org-A")
	providerOwn := testQueryCaller(RoleProvider, "u_p1", "kid-A", "P1", "org-A")
	admin := testQueryCaller(RoleOrgAdmin, "u_admin_a", "kid-A", "", "org-A")
	platform := testQueryCaller(RolePlatformAdmin, "PLAT", "kid-A", "", "")

	for name, tc := range map[string]struct {
		caller    Caller
		wantFull  bool
		wantSlots bool
	}{
		"consumer":       {caller: consumer, wantSlots: true},
		"provider-other": {caller: providerOther, wantSlots: true},
		"owner":          {caller: providerOwn, wantFull: true, wantSlots: true},
		"org-admin":      {caller: admin, wantFull: true, wantSlots: true},
		"platform":       {caller: platform, wantFull: true, wantSlots: true},
	} {
		t.Run(name, func(t *testing.T) {
			audit := &RecordingAuditSink{}
			svc := testService(store, resolver, audit, NewInMemoryCounter(), nil)
			got, apiErr := svc.Query(context.Background(), tc.caller, legalTestRequest())
			if apiErr != nil {
				t.Fatalf("query error: %+v", apiErr)
			}
			if tc.wantSlots && len(got.Slots) == 0 {
				t.Fatalf("slots=%d, want nonempty", len(got.Slots))
			}
			if tc.wantFull {
				if tc.caller.Role == RolePlatformAdmin {
					events := audit.Events()
					if len(events) == 0 || events[len(events)-1].Action != "availability.query.read" {
						t.Fatalf("platform read was not audit-marked: %+v", events)
					}
				}
				foundReason := false
				for _, slot := range got.Slots {
					if _, ok := slot["reason"]; ok {
						foundReason = true
					}
				}
				if !foundReason {
					t.Fatalf("privileged view omitted seeded reason: %+v", got.Slots)
				}
			} else {
				for _, slot := range got.Slots {
					if len(slot) != 3 {
						t.Fatalf("consumer slot has extra keys: %+v", slot)
					}
					for _, key := range []string{"provider_id", "start_utc", "end_utc"} {
						if _, ok := slot[key]; !ok {
							t.Fatalf("consumer slot missing %q: %+v", key, slot)
						}
					}
					for _, forbidden := range []string{"reason", "name", "status", "is_blocking", "hold_id", "bookable"} {
						if _, ok := slot[forbidden]; ok {
							t.Fatalf("consumer slot leaked %q: %+v", forbidden, slot)
						}
					}
				}
			}
		})
	}
}

func TestQueryCrossTenantAndCrossOrgDenyWithAudit(t *testing.T) {
	store := testStore()
	resolver := testResolver()
	audit := &RecordingAuditSink{}
	svc := testService(store, resolver, audit, NewInMemoryCounter(), nil)

	cases := []struct {
		name   string
		caller Caller
		req    QueryRequest
	}{
		{
			name:   "same-kid cross-org admin",
			caller: testQueryCaller(RoleOrgAdmin, "u_admin_a", "kid-A", "", "org-A"),
			req:    QueryRequest{ProviderID: "P4", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: 100},
		},
		{
			name:   "consumer cross-kid",
			caller: testQueryCaller(RoleConsumer, "C1", "kid-A", "", ""),
			req:    QueryRequest{ProviderID: "P3", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: 100},
		},
		{
			name:   "platform cross-kid",
			caller: testQueryCaller(RolePlatformAdmin, "PLAT", "kid-A", "", ""),
			req:    QueryRequest{ProviderID: "P3", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: 100},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := len(audit.Events())
			_, apiErr := svc.Query(context.Background(), tc.caller, tc.req)
			if apiErr == nil || apiErr.Status != 403 || apiErr.Denial == nil {
				t.Fatalf("query = %+v, want 403 + denial event", apiErr)
			}
			events := audit.Events()
			if len(events) != before+1 || events[len(events)-1].Outcome != "denied" {
				t.Fatalf("denial audit events = %+v", events)
			}
			event := events[len(events)-1]
			if event.ActorID != IdentityHash(tc.caller.Kid, tc.caller.UserID) {
				t.Fatalf("denial actor fingerprint=%q, want IdentityHash(kid, sub)", event.ActorID)
			}
			if event.Kid == tc.caller.Kid || event.Kid == "" {
				t.Fatalf("denial tenant scope was not fingerprinted: %q", event.Kid)
			}
		})
	}
}

func TestA3BrowsingAndDirectRowReadAreSeparate(t *testing.T) {
	store := testStore()
	svc := testService(store, testResolver(), &RecordingAuditSink{}, NewInMemoryCounter(), nil)
	other := testQueryCaller(RoleProvider, "u_p2", "kid-A", "P2", "org-A")

	got, apiErr := svc.Query(context.Background(), other, legalTestRequest())
	if apiErr != nil || len(got.Slots) == 0 {
		t.Fatalf("provider-other browse = %+v, err=%+v; want 200 bookable view", got, apiErr)
	}
	_, apiErr = svc.ReadOverride(context.Background(), other, "ovr-1")
	if apiErr == nil || apiErr.Status != 403 || apiErr.Denial == nil {
		t.Fatalf("provider-other direct row = %+v, want 403 + denial", apiErr)
	}
}

func TestDirectOverrideReaderSet(t *testing.T) {
	store := testStore()
	svc := testService(store, testResolver(), &RecordingAuditSink{}, NewInMemoryCounter(), nil)
	owner := testQueryCaller(RoleProvider, "u_p1", "kid-A", "P1", "org-A")
	row, apiErr := svc.ReadOverride(context.Background(), owner, "ovr-1")
	if apiErr != nil || row["reason"] != "handover note" {
		t.Fatalf("owner direct read = %+v, err=%+v", row, apiErr)
	}
	for _, caller := range []Caller{
		testQueryCaller(RoleConsumer, "C1", "kid-A", "", ""),
		testQueryCaller(RoleProvider, "u_p2", "kid-A", "P2", "org-A"),
	} {
		if _, apiErr := svc.ReadOverride(context.Background(), caller, "ovr-1"); apiErr == nil || apiErr.Status != 403 {
			t.Fatalf("direct read by %s = %+v, want 403", caller.Role, apiErr)
		}
	}
	platform := testQueryCaller(RolePlatformAdmin, "PLAT", "kid-A", "", "")
	if row, apiErr := svc.ReadOverride(context.Background(), platform, "ovr-1"); apiErr != nil || row["reason"] != "handover note" {
		t.Fatalf("same-kid platform direct read = %+v, err=%+v", row, apiErr)
	}
	block, apiErr := svc.ReadBlock(context.Background(), owner, "P1-block-0")
	if apiErr != nil || block["provider_id"] != "P1" {
		t.Fatalf("owner direct block read = %+v, err=%+v", block, apiErr)
	}
	if _, apiErr := svc.ReadBlock(context.Background(), platform, "P1-block-0"); apiErr != nil {
		t.Fatalf("same-kid platform direct block read = %+v", apiErr)
	}
	if _, apiErr := svc.ReadBlock(context.Background(), testQueryCaller(RoleConsumer, "C1", "kid-A", "", ""), "P1-block-0"); apiErr == nil || apiErr.Status != 403 {
		t.Fatalf("consumer direct block read = %+v, want 403", apiErr)
	}
}

func TestQueryAuthorizesAgainstSingleScheduleSnapshot(t *testing.T) {
	base := testStore()
	store := &authoritativeSnapshotStore{
		MemoryStore: base,
		// This is the metadata committed in the schedule transaction.
		// The resolver/earlier lookup fixture is deliberately different.
		scheduleProvider: Provider{ID: "P1", Kid: "kid-A", OrgID: "org-B", Timezone: "UTC", SlotDurationMinutes: 60},
		earlyProvider:    Provider{ID: "P1", Kid: "kid-A", OrgID: "org-A", Timezone: "UTC", SlotDurationMinutes: 60},
	}
	svc := testService(store, testResolver(), nil, NewInMemoryCounter(), nil)
	caller := testQueryCaller(RoleOrgAdmin, "u_admin_a", "kid-A", "", "org-A")
	_, apiErr := svc.Query(context.Background(), caller, legalTestRequest())
	if apiErr == nil || apiErr.Status != 403 || apiErr.Denial == nil {
		t.Fatalf("stale ownership snapshot = %+v, want 403 from authoritative metadata", apiErr)
	}
	if store.resolveCalls != 0 || store.loadCalls != 1 {
		t.Fatalf("snapshot calls resolve=%d load=%d, want no early resolve and one schedule read", store.resolveCalls, store.loadCalls)
	}
}

type authoritativeSnapshotStore struct {
	*MemoryStore
	scheduleProvider Provider
	earlyProvider    Provider
	resolveCalls     int
	loadCalls        int
}

func (s *authoritativeSnapshotStore) ResolveProvider(ctx context.Context, providerID string) (Provider, error) {
	s.resolveCalls++
	if providerID != s.earlyProvider.ID {
		return Provider{}, ErrProviderNotFound
	}
	return s.earlyProvider, nil
}

func (s *authoritativeSnapshotStore) LoadSchedule(context.Context, string, time.Time, time.Time) (Schedule, error) {
	s.loadCalls++
	return Schedule{Provider: s.scheduleProvider}, nil
}

func (s *authoritativeSnapshotStore) LoadScheduleWithCaller(ctx context.Context, _ string, _, _ time.Time, caller Caller, resolver IdentityResolver) (Schedule, Caller, error) {
	s.loadCalls++
	resolved, err := resolveCallerInSnapshot(ctx, bun.Tx{}, caller, resolver)
	if err != nil {
		return Schedule{}, resolved, err
	}
	return Schedule{Provider: s.scheduleProvider}, resolved, nil
}

func TestQueryPrevalidatesBeforeSnapshotStore(t *testing.T) {
	store := &authoritativeSnapshotStore{
		MemoryStore:      testStore(),
		scheduleProvider: Provider{ID: "P1", Kid: "kid-A", OrgID: "org-A", Timezone: "UTC", SlotDurationMinutes: 60},
		earlyProvider:    Provider{ID: "P1", Kid: "kid-A", OrgID: "org-A", Timezone: "UTC", SlotDurationMinutes: 60},
	}
	svc := testService(store, testResolver(), nil, NewInMemoryCounter(), nil)
	caller := testQueryCaller(RoleProvider, "u_p1", "kid-A", "P1", "org-A")
	cases := []struct {
		name string
		req  QueryRequest
		code string
	}{
		{"malformed date", QueryRequest{ProviderID: "P1", StartDate: "2026-02-30", EndDate: "2026-03-01", PageSize: 50}, "INVALID_DATE"},
		{"future range", QueryRequest{ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2027-01-01", PageSize: 50}, "WINDOW_TOO_WIDE"},
		{"page cap", QueryRequest{ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: MaxPageSize + 1, PageSizeError: "PAGE_TOO_LARGE"}, "PAGE_TOO_LARGE"},
		{"forged cursor", QueryRequest{ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: 50, Cursor: "v1.primary.forged", CursorSet: true}, "INVALID_CURSOR"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := store.loadCalls
			_, apiErr := svc.Query(context.Background(), caller, tc.req)
			if apiErr == nil || apiErr.Code != tc.code {
				t.Fatalf("query=%+v, want %s", apiErr, tc.code)
			}
			if store.loadCalls != before {
				t.Fatalf("invalid query reached snapshot store: before=%d after=%d", before, store.loadCalls)
			}
		})
	}
}

func TestCallerLimiterGatesUnknownAndDirectRowsBeforeResolution(t *testing.T) {
	store := testStore()
	resolver := &countingIdentityResolver{identity: Identity{ProviderID: "P1", OrgID: "org-A"}}
	counter := &recordingCounter{count: make(map[string]int64)}
	svc := testService(store, resolver, nil, counter, nil)
	provider := testQueryCaller(RoleProvider, "u_p1", "kid-A", "P1", "org-A")
	missing := QueryRequest{ProviderID: "missing", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: 50}

	for i := 0; i < int(OwnerSustainedLimit); i++ {
		_, apiErr := svc.Query(context.Background(), provider, missing)
		if apiErr == nil || apiErr.Status != 403 {
			t.Fatalf("missing-provider request %d = %+v, want pre-resolution 403", i+1, apiErr)
		}
	}
	_, apiErr := svc.Query(context.Background(), provider, missing)
	if apiErr == nil || apiErr.Code != "RATE_LIMITED" {
		t.Fatalf("at-limit missing-provider request = %+v, want 429", apiErr)
	}
	if got := resolver.count(); got != int(OwnerSustainedLimit) {
		t.Fatalf("resolver calls=%d, want no call for the at-limit request", got)
	}

	crossCounter := &recordingCounter{count: make(map[string]int64)}
	crossSvc := testService(store, testResolver(), nil, crossCounter, nil)
	crossCaller := testQueryCaller(RoleConsumer, "C2", "kid-A", "", "")
	crossReq := QueryRequest{ProviderID: "P3", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: 50}
	// P3 resolves (same store, different kid) but denies in
	// authorizeQuery — and the L2 charge sits between the snapshot
	// and authorization (TKT-206b choice on D8's open seam), so a
	// resolved-but-denied target still consumes its per-target
	// budget: 30× 403, 31st RATE_LIMITED. Unresolvable targets
	// never reach L2 (L1 only — see the missing-provider section).
	for i := 0; i < 30; i++ {
		_, apiErr := crossSvc.Query(context.Background(), crossCaller, crossReq)
		if apiErr == nil || apiErr.Status != 403 {
			t.Fatalf("cross-tenant request %d = %+v, want 403", i+1, apiErr)
		}
	}
	_, apiErr = crossSvc.Query(context.Background(), crossCaller, crossReq)
	if apiErr == nil || apiErr.Code != "RATE_LIMITED" {
		t.Fatalf("at-limit cross-tenant request = %+v, want 429", apiErr)
	}

	// A fresh direct-row identity gets the same early gate; a denied
	// management row must not become an unthrottled enumeration path.
	directCounter := &recordingCounter{count: make(map[string]int64)}
	directSvc := testService(store, testResolver(), nil, directCounter, nil)
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")
	for i := 0; i < int(ConsumerSustainedLimit); i++ {
		_, apiErr := directSvc.ReadOverride(context.Background(), consumer, "ovr-1")
		if apiErr == nil || apiErr.Status != 403 {
			t.Fatalf("direct override request %d = %+v, want 403", i+1, apiErr)
		}
	}
	_, apiErr = directSvc.ReadOverride(context.Background(), consumer, "ovr-1")
	if apiErr == nil || apiErr.Code != "RATE_LIMITED" {
		t.Fatalf("at-limit direct override = %+v, want 429", apiErr)
	}
	directCounter.mu.Lock()
	if len(directCounter.calls) != int(ConsumerSustainedLimit)+1 {
		t.Fatalf("direct override limiter calls=%d, want %d", len(directCounter.calls), ConsumerSustainedLimit+1)
	}
	directCounter.mu.Unlock()

	blockCounter := &recordingCounter{count: make(map[string]int64)}
	blockSvc := testService(store, testResolver(), nil, blockCounter, nil)
	for i := 0; i < int(ConsumerSustainedLimit); i++ {
		_, apiErr := blockSvc.ReadBlock(context.Background(), consumer, "P1-block-0")
		if apiErr == nil || apiErr.Status != 403 {
			t.Fatalf("direct block request %d = %+v, want 403", i+1, apiErr)
		}
	}
	_, apiErr = blockSvc.ReadBlock(context.Background(), consumer, "P1-block-0")
	if apiErr == nil || apiErr.Code != "RATE_LIMITED" {
		t.Fatalf("at-limit direct block = %+v, want 429", apiErr)
	}
}

type countingIdentityResolver struct {
	mu       sync.Mutex
	calls    int
	identity Identity
}

func (r *countingIdentityResolver) Resolve(context.Context, string, string) (Identity, error) {
	r.mu.Lock()
	r.calls++
	r.mu.Unlock()
	return r.identity, nil
}

func (r *countingIdentityResolver) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

func TestCallerLimiterL1BurstOwnerAndFailClosed(t *testing.T) {
	ctx := context.Background()
	store := testStore()
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")
	provider := testQueryCaller(RoleProvider, "u_p1", "kid-A", "P1", "org-A")

	t.Run("sustained", func(t *testing.T) {
		// L1 at the limiter level: 60 pass, 61st denies with the
		// PTTL-derived Retry-After (≈ the 60s sustained window).
		limiter := NewCallerLimiter(NewInMemoryCounter(), nil, nil)
		for i := 0; i < int(ConsumerSustainedLimit); i++ {
			if apiErr := limiter.Check(ctx, consumer, false); apiErr != nil {
				t.Fatalf("request %d rejected early: %+v", i+1, apiErr)
			}
		}
		apiErr := limiter.Check(ctx, consumer, false)
		if apiErr == nil || apiErr.Status != 429 || apiErr.Code != "RATE_LIMITED" || apiErr.RetryAfter != RetryAfterSeconds {
			t.Fatalf("61st request = %+v", apiErr)
		}
	})

	t.Run("sustained-query-binds-L2-first", func(t *testing.T) {
		// Through Query, the per-target L2 ceiling (30/min) binds
		// before L1 (60/min) on a single target: 30 pass, 31st
		// denies as RATE_LIMITED with a derived Retry-After.
		svc := testService(store, testResolver(), nil, NewInMemoryCounter(), nil)
		for i := 0; i < 30; i++ {
			if _, apiErr := svc.Query(ctx, consumer, legalTestRequest()); apiErr != nil {
				t.Fatalf("request %d rejected early: %+v", i+1, apiErr)
			}
		}
		_, apiErr := svc.Query(ctx, consumer, legalTestRequest())
		if apiErr == nil || apiErr.Status != 429 || apiErr.Code != "RATE_LIMITED" || apiErr.RetryAfter <= 0 {
			t.Fatalf("31st request = %+v, want L2 RATE_LIMITED with derived Retry-After", apiErr)
		}
	})

	t.Run("burst", func(t *testing.T) {
		// L1 burst at the limiter level: 15 pass, 16th denies.
		limiter := NewCallerLimiter(NewInMemoryCounter(), NewInMemoryCounter(), nil)
		for i := 0; i < int(ConsumerBurstLimit); i++ {
			if apiErr := limiter.Check(ctx, consumer, false); apiErr != nil {
				t.Fatalf("burst request %d rejected early: %+v", i+1, apiErr)
			}
		}
		if apiErr := limiter.Check(ctx, consumer, false); apiErr == nil || apiErr.Code != "RATE_LIMITED" {
			t.Fatalf("16th burst request = %+v", apiErr)
		}
	})

	t.Run("burst-query-binds-L2-burst-first", func(t *testing.T) {
		// Through Query, the per-target L2 burst ceiling (8/10s)
		// binds before the caller L1 burst (15/10s): 8 pass, 9th
		// denies as RATE_LIMITED.
		svc := testService(store, testResolver(), nil, NewInMemoryCounter(), NewInMemoryCounter())
		for i := 0; i < 8; i++ {
			if _, apiErr := svc.Query(ctx, consumer, legalTestRequest()); apiErr != nil {
				t.Fatalf("burst request %d rejected early: %+v", i+1, apiErr)
			}
		}
		_, apiErr := svc.Query(ctx, consumer, legalTestRequest())
		if apiErr == nil || apiErr.Code != "RATE_LIMITED" {
			t.Fatalf("9th burst request = %+v, want L2-burst RATE_LIMITED", apiErr)
		}
	})

	t.Run("owner headroom", func(t *testing.T) {
		svc := testService(store, testResolver(), nil, NewInMemoryCounter(), nil)
		for i := 0; i < int(ConsumerSustainedLimit); i++ {
			if _, apiErr := svc.Query(ctx, provider, legalTestRequest()); apiErr != nil {
				t.Fatalf("owner request %d rejected: %+v", i+1, apiErr)
			}
		}
	})

	t.Run("backend fail closed", func(t *testing.T) {
		svc := testService(store, testResolver(), nil, &DisabledCounterForTest{}, nil)
		_, apiErr := svc.Query(ctx, consumer, legalTestRequest())
		if apiErr == nil || apiErr.Status != 429 || apiErr.Code != "RATE_LIMIT_UNAVAILABLE" {
			t.Fatalf("counter outage = %+v", apiErr)
		}
	})
}

// DisabledCounterForTest is local to this package's tests; it keeps the
// production Counter surface untouched while injecting an error.
type DisabledCounterForTest struct{}

func (DisabledCounterForTest) Incr(context.Context, CounterKey, Window) (Sample, error) {
	return Sample{}, errors.New("counter unavailable")
}
func (DisabledCounterForTest) Close() error { return nil }

type recordingCounter struct {
	mu    sync.Mutex
	calls []counterCall
	count map[string]int64
	err   error
}

// counterCall records the widened port shape while keeping the B3-a
// raw-identity contract: the caller tier passes raw kid/sub only
// (never a pre-hashed or target-decorated identity), and Target
// arrives on its own field, never smuggled into Subject.
type counterCall struct {
	kid, sub string
	target   string
	window   Window
}

func (c *recordingCounter) Incr(_ context.Context, key CounterKey, window Window) (Sample, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, counterCall{kid: key.Tenant, sub: key.Subject, target: key.Target, window: window})
	if c.err != nil {
		return Sample{}, c.err
	}
	mapKey := key.Tenant + "\x00" + key.Subject + "\x00" + key.Target + "\x00" + window.Name
	c.count[mapKey]++
	return Sample{Count: c.count[mapKey], ResetIn: window.TTL}, nil
}
func (c *recordingCounter) Close() error { return nil }

func TestLimiterPassesOnlyRawTenantSubjectIdentity(t *testing.T) {
	counter := &recordingCounter{count: make(map[string]int64)}
	limiter := NewCallerLimiter(counter, nil, nil)
	caller := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")
	if apiErr := limiter.Check(context.Background(), caller, false); apiErr != nil {
		t.Fatal(apiErr)
	}
	counter.mu.Lock()
	defer counter.mu.Unlock()
	if len(counter.calls) != 1 || counter.calls[0].kid != "kid-A" || counter.calls[0].sub != "C1" {
		t.Fatalf("counter identity calls = %+v, want raw kid/sub only", counter.calls)
	}
	if strings.Contains(counter.calls[0].sub, "P1") || strings.Contains(counter.calls[0].sub, "provider") {
		t.Fatalf("provider material was smuggled into sub: %+[1]q", counter.calls[0].sub)
	}
}

func TestAtLimitP95Budget(t *testing.T) {
	store := testStore()
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")
	svc := testService(store, testResolver(), nil, NewInMemoryCounter(), nil)
	// Exhaust the legal sustained window, then measure the at-limit
	// branch. The branch must not add synchronous audit work.
	for i := 0; i < int(ConsumerSustainedLimit); i++ {
		_, _ = svc.Query(context.Background(), consumer, legalTestRequest())
	}
	samples := make([]time.Duration, 128)
	for i := range samples {
		start := time.Now()
		_, apiErr := svc.Query(context.Background(), consumer, legalTestRequest())
		samples[i] = time.Since(start)
		if apiErr == nil || apiErr.Code != "RATE_LIMITED" {
			t.Fatalf("sample %d = %+v, want at-limit 429", i, apiErr)
		}
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	p95 := samples[int(float64(len(samples))*0.95)-1]
	t.Logf("NT-Q16 at-limit p95=%s budget=%s samples=%d", p95, AtLimitP95Budget, len(samples))
	if p95 > AtLimitP95Budget {
		t.Fatalf("at-limit p95=%s, budget=%s", p95, AtLimitP95Budget)
	}
}

func TestConsumerViewFiltersHeldAndBookedSlots(t *testing.T) {
	store := testStore()
	heldStart := time.Date(2026, 9, 25, 9, 0, 0, 0, time.UTC)
	store.PutBookings("P1", []BookingMarker{{ProviderID: "P1", Start: heldStart, End: heldStart.Add(time.Hour), Status: "held", HoldID: "hold-1"}})
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")
	owner := testQueryCaller(RoleProvider, "u_p1", "kid-A", "P1", "org-A")
	consumerSvc := testService(store, testResolver(), nil, NewInMemoryCounter(), nil)
	consumerGot, apiErr := consumerSvc.Query(context.Background(), consumer, legalTestRequest())
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	for _, slot := range consumerGot.Slots {
		if slot["start_utc"] == "2026-09-25T09:00:00Z" {
			t.Fatal("consumer view returned a held slot")
		}
	}
	ownerSvc := testService(store, testResolver(), nil, NewInMemoryCounter(), nil)
	ownerGot, apiErr := ownerSvc.Query(context.Background(), owner, legalTestRequest())
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	foundHeld := false
	for _, slot := range ownerGot.Slots {
		if slot["status"] == "held" && slot["hold_id"] == "hold-1" {
			foundHeld = true
		}
	}
	if !foundHeld {
		t.Fatalf("owner view omitted held marker: %+v", ownerGot.Slots)
	}
}

func TestValidationRefusalIsAuditedWithoutRawIdentity(t *testing.T) {
	audit := &RecordingAuditSink{}
	svc := testService(testStore(), testResolver(), audit, NewInMemoryCounter(), nil)
	caller := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")
	_, apiErr := svc.Query(context.Background(), caller, QueryRequest{
		ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: MaxPageSize + 1,
	})
	if apiErr == nil || apiErr.Code != "PAGE_TOO_LARGE" {
		t.Fatalf("oversized page result=%+v, want PAGE_TOO_LARGE", apiErr)
	}
	events := audit.Events()
	if len(events) != 1 || events[0].Outcome != "rejected" {
		t.Fatalf("validation audit events=%+v, want one rejection", events)
	}
	if events[0].ActorID != IdentityHash(caller.Kid, caller.UserID) || events[0].Kid == caller.Kid {
		t.Fatalf("validation audit identity=%+v, want fingerprints", events[0])
	}
}

func TestQueryOpaqueCursorRoundTripAndTamper422(t *testing.T) {
	store := testStore()
	svc := testService(store, testResolver(), &RecordingAuditSink{}, NewInMemoryCounter(), nil)
	consumer := testQueryCaller(RoleConsumer, "C1", "kid-A", "", "")
	first, apiErr := svc.Query(context.Background(), consumer, QueryRequest{ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: 1})
	if apiErr != nil || len(first.Slots) != 1 || first.NextCursor == "" {
		t.Fatalf("first page = %+v, err=%+v", first, apiErr)
	}
	secondReq := QueryRequest{ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: 1, PageSizeSet: true, Cursor: first.NextCursor, CursorSet: true}
	second, apiErr := svc.Query(context.Background(), consumer, secondReq)
	if apiErr != nil || len(second.Slots) != 1 || second.Slots[0]["start_utc"] == first.Slots[0]["start_utc"] {
		t.Fatalf("second page = %+v, err=%+v", second, apiErr)
	}
	omitted, apiErr := svc.Query(context.Background(), consumer, QueryRequest{ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: DefaultPageSize, Cursor: first.NextCursor, CursorSet: true})
	if apiErr != nil || len(omitted.Slots) != 1 || omitted.Slots[0]["start_utc"] != second.Slots[0]["start_utc"] {
		t.Fatalf("omitted page_size continuation = %+v, err=%+v", omitted, apiErr)
	}
	tampered := secondReq
	tampered.Cursor = first.NextCursor[:len(first.NextCursor)-1] + "x"
	if _, apiErr := svc.Query(context.Background(), consumer, tampered); apiErr == nil || apiErr.Status != 422 || apiErr.Code != "INVALID_CURSOR" {
		t.Fatalf("tampered cursor = %+v, want 422 INVALID_CURSOR", apiErr)
	}
	forged := secondReq
	forged.Cursor = "v1.forged.signature"
	if _, apiErr := svc.Query(context.Background(), consumer, forged); apiErr == nil || apiErr.Status != 422 {
		t.Fatalf("forged cursor = %+v, want 422", apiErr)
	}
}

func TestEmptyPastWindowIsAdjustedAndEmpty(t *testing.T) {
	store := testStore()
	svc := testService(store, testResolver(), nil, NewInMemoryCounter(), nil)
	got, apiErr := svc.Query(context.Background(), testQueryCaller(RoleConsumer, "C1", "kid-A", "", ""), QueryRequest{ProviderID: "P1", StartDate: "2026-09-01", EndDate: "2026-09-02", PageSize: 50})
	if apiErr != nil || !got.WindowAdjusted || len(got.Slots) != 0 {
		t.Fatalf("past query = %+v, err=%+v", got, apiErr)
	}
}

func TestFiveMinuteDurationLoadMeasurement(t *testing.T) {
	now := time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC)
	blocks := make([]Block, 0, 7)
	for day := 0; day < 7; day++ {
		blocks = append(blocks, Block{DayOfWeek: day, StartLocal: "00:00", EndLocal: "12:00", Timezone: "UTC", IsActive: true})
		blocks = append(blocks, Block{DayOfWeek: day, StartLocal: "12:00", EndLocal: "23:55", Timezone: "UTC", IsActive: true})
	}
	schedule := Schedule{Provider: Provider{ID: "P5", Timezone: "UTC", SlotDurationMinutes: 5}, Blocks: blocks}
	start := time.Now()
	slots, err := GenerateSlots(schedule, now, now.AddDate(0, 0, 30))
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	rowsPerSecond := float64(len(slots)) / elapsed.Seconds()
	t.Logf("NT-Q17 5-minute generation: rows=%d elapsed=%s rows/sec=%.0f", len(slots), elapsed, rowsPerSecond)
	if len(slots) < 8000 || rowsPerSecond <= 0 {
		t.Fatalf("unexpected 5-minute generation result rows=%d rows/sec=%.0f", len(slots), rowsPerSecond)
	}
}
