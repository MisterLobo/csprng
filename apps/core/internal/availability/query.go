package availability

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/csprng/core/internal/bookingconfig"
)

type slotView uint8

const (
	bookableView slotView = iota
	fullOwnView
)

// CallerLimiter enforces the amended Counter dimensions (ADR-028,
// TKT-206b): the caller-tier sustained bucket is always charged
// first; the caller-tier burst bucket rides on the same request
// when a Burst counter is configured; the caller×target (L2)
// buckets are charged after target resolution (see
// checkTargetLimit). A burst bucket is never charged without its
// sustained sibling — burst can only ever tighten.
//
// Sustained is mandatory. Burst is optional and, when supplied,
// must be a genuinely distinct counter/key namespace; the amended
// port additionally separates windows by key identity, so sharing
// one Counter instance for both fields charges two distinct
// buckets.
const maxLimiterResetEntries = 4096

// L2 (caller×target) ceilings per TKT-147 §2 (L2 row: 30/min +
// 8/10s; L3/L4 owner headroom: 120/min + 30/10s), ratified
// unchanged by TKT-205 — NO retune, NO L5. They live here rather
// than beside the L1 limits in ports.go because AC13 freezes
// ports.go's threshold/window constants (any diff to that file
// fails the bar); the values are identical to the ratified table.
const (
	l2ConsumerSustainedLimit = int64(30)
	l2ConsumerBurstLimit     = int64(8)
	l2OwnerSustainedLimit    = int64(120)
	l2OwnerBurstLimit        = int64(30)
)

type CallerLimiter struct {
	Sustained Counter
	Burst     Counter
	Metrics   RateLimitMetrics

	mu            sync.Mutex
	previous      map[string]int64
	previousOrder []string
}

// NewCallerLimiter constructs a caller limiter. A nil sustained counter
// is retained as an explicit unavailable state and denies requests.
func NewCallerLimiter(sustained, burst Counter, metrics RateLimitMetrics) *CallerLimiter {
	if metrics == nil {
		metrics = NopRateLimitMetrics{}
	}
	return &CallerLimiter{
		Sustained:     sustained,
		Burst:         burst,
		Metrics:       metrics,
		previous:      make(map[string]int64),
		previousOrder: make([]string, 0, maxLimiterResetEntries),
	}
}

// Check consumes the caller's sustained and (when configured) burst
// counters. Any port error is a fail-closed 429, as is a zero
// count or an unarmed reset — counter state that cannot be trusted
// is never reported as "over limit". The caller identity is passed
// as raw tenant+subject on a caller-tier key; provider material
// travels on CounterKey.Target, never smuggled through Subject
// (TKT-153:100 disposition, upheld by ADR-028 D1). L2
// (caller×provider) is charged separately after target resolution
// (checkTargetLimit); L5 (anonymous source IP) is withdrawn from
// this endpoint (ADR-028 D9).
func (l *CallerLimiter) Check(ctx context.Context, caller Caller, owner bool) *APIError {
	if l == nil || l.Sustained == nil {
		return rateUnavailable(nil)
	}
	limit := ConsumerSustainedLimit
	burstLimit := ConsumerBurstLimit
	if owner {
		limit = OwnerSustainedLimit
		burstLimit = OwnerBurstLimit
	}
	key := CounterKey{Tenant: caller.Kid, Subject: caller.UserID}
	sustainedWindow := Window{TTL: SustainedWindow}
	sustained, err := l.Sustained.Incr(ctx, key, sustainedWindow)
	if err != nil || sustained.Count <= 0 {
		return rateUnavailable(err)
	}
	l.observeReset(key, sustainedWindow, sustained.Count)
	if sustained.ResetIn <= 0 {
		return rateUnavailable(nil)
	}
	if sustained.Count > limit {
		return rateLimited(retryAfterFromReset(sustained.ResetIn))
	}
	if l.Burst != nil {
		burstWindow := Window{Name: "burst", TTL: BurstWindow}
		burst, burstErr := l.Burst.Incr(ctx, key, burstWindow)
		if burstErr != nil || burst.Count <= 0 {
			return rateUnavailable(burstErr)
		}
		l.observeReset(key, burstWindow, burst.Count)
		if burst.ResetIn <= 0 {
			return rateUnavailable(nil)
		}
		if burst.Count > burstLimit {
			return rateLimited(retryAfterFromReset(burst.ResetIn))
		}
	}
	return nil
}

// CheckAuthenticated applies the limiter before target resolution. The
// role is the only identity fact available before the resolver/DB seam,
// so provider/org-admin/platform callers receive the owner headroom
// provisionally; the post-resolution authorization decision still
// controls what data they may see. This keeps the counter gate before
// any database or resolver work without smuggling provider/IP material
// into the frozen Counter sub field.
func (l *CallerLimiter) CheckAuthenticated(ctx context.Context, caller Caller) *APIError {
	return l.Check(ctx, caller, callerHasOwnerRole(caller))
}

// checkTargetLimit charges the L2 caller×target buckets after the
// snapshot returns (ADR-028 D8): L2 sustained, then L2 burst when a
// Burst counter is configured. L2 bounds responses, not row reads —
// the schedule read already happened inside the snapshot. The call
// site places this after the provider-ID match and before
// authorizeQuery, so a resolved-but-denied (403) target still
// consumes its per-target budget — that is the anti-enumeration
// point — while an unresolved target (422/403 without a snapshot)
// charges L1 only, keeping D7's "keys exist only for real targets"
// bound. A zero count or an unarmed reset denies as unavailable,
// never as over-limit (B6 carried across the widening).
func (l *CallerLimiter) checkTargetLimit(ctx context.Context, caller Caller, owner bool, target string) *APIError {
	if l == nil || l.Sustained == nil {
		return rateUnavailable(nil)
	}
	limit := l2ConsumerSustainedLimit
	burstLimit := l2ConsumerBurstLimit
	if owner {
		limit = l2OwnerSustainedLimit
		burstLimit = l2OwnerBurstLimit
	}
	key := CounterKey{Tenant: caller.Kid, Subject: caller.UserID, Target: target}
	sustainedWindow := Window{TTL: SustainedWindow}
	sustained, err := l.Sustained.Incr(ctx, key, sustainedWindow)
	if err != nil || sustained.Count <= 0 {
		return rateUnavailable(err)
	}
	l.observeReset(key, sustainedWindow, sustained.Count)
	if sustained.ResetIn <= 0 {
		return rateUnavailable(nil)
	}
	if sustained.Count > limit {
		return rateLimited(retryAfterFromReset(sustained.ResetIn))
	}
	if l.Burst != nil {
		burstWindow := Window{Name: "burst", TTL: BurstWindow}
		burst, burstErr := l.Burst.Incr(ctx, key, burstWindow)
		if burstErr != nil || burst.Count <= 0 {
			return rateUnavailable(burstErr)
		}
		l.observeReset(key, burstWindow, burst.Count)
		if burst.ResetIn <= 0 {
			return rateUnavailable(nil)
		}
		if burst.Count > burstLimit {
			return rateLimited(retryAfterFromReset(burst.ResetIn))
		}
	}
	return nil
}
func callerHasOwnerRole(caller Caller) bool {
	switch caller.Role {
	case bookingconfig.RoleProvider, bookingconfig.RoleOrgAdmin, bookingconfig.RolePlatformAdmin:
		return true
	default:
		return false
	}
}

// observeReset records the approximation signal for Valkey LRU
// eviction: a counter unexpectedly returning to one after having
// been higher. The observation is keyed by identity ⊕ target ⊕
// window name, so a burst-only reset increments the signal exactly
// once and leaves the sustained tier's observation intact.
//
// Sensitivity limit (security C8, stated not resolved): the
// per-process map is capped at maxLimiterResetEntries, while the
// key space grows callers × targets × 2 windows — the cap thins
// the very signal the D7 launch gate relies on. The gate stays a
// gate; this is a sensitivity limit on its instrument.
func (l *CallerLimiter) observeReset(key CounterKey, window Window, count int64) {
	mapKey := IdentityHash(key.Tenant, key.Subject) + "\x00" + key.Target + "\x00" + window.Name
	l.mu.Lock()
	previous, exists := l.previous[mapKey]
	if !exists {
		l.previousOrder = append(l.previousOrder, mapKey)
	}
	l.previous[mapKey] = count
	for len(l.previousOrder) > maxLimiterResetEntries {
		oldest := l.previousOrder[0]
		l.previousOrder = l.previousOrder[1:]
		delete(l.previous, oldest)
	}
	l.mu.Unlock()
	if count == 1 && previous > 1 && l.Metrics != nil {
		l.Metrics.ObserveCounterReset()
	}
}

// retryAfterFromReset derives the truthful Retry-After (ADR-028
// D5): ceil of the remaining window in seconds, minimum 1. Callers
// must only reach here with a positive reset; an unarmed reset
// denies as RATE_LIMIT_UNAVAILABLE, never as over-limit.
func retryAfterFromReset(resetIn time.Duration) int {
	secs := int64(resetIn / time.Second)
	if resetIn%time.Second != 0 {
		secs++
	}
	if secs < 1 {
		secs = 1
	}
	return int(secs)
}

func rateLimited(retryAfter int) *APIError {
	return &APIError{
		Status:     429,
		Code:       "RATE_LIMITED",
		Message:    "availability query rate limit exceeded",
		RetryAfter: retryAfter,
	}
}

func rateUnavailable(cause error) *APIError {
	return &APIError{
		Status:     429,
		Code:       "RATE_LIMIT_UNAVAILABLE",
		Message:    "availability rate limiter is unavailable",
		RetryAfter: RetryAfterSeconds,
		Cause:      cause,
	}
}

// ServiceConfig contains the query service's testable seams. Store,
// Limiter, and a non-Nop Audit sink are required for a successful
// authenticated query; Cursor may be nil, in which case only first-page
// requests are usable and any supplied cursor fails closed.
type ServiceConfig struct {
	Store            Store
	IdentityResolver IdentityResolver
	Limiter          *CallerLimiter
	Cursor           *CursorCodec
	Audit            AuditSink
	// RequireAsyncAudit makes the service wrap any injected downstream
	// sink in the bounded sampled worker before it can touch the request
	// path. Production wiring sets this even though it normally supplies
	// an AsyncAuditSink directly; focused unit tests may leave it false
	// to use a deterministic recording sink.
	RequireAsyncAudit bool
	Clock             func() time.Time
	Metrics           RateLimitMetrics

	// allowNopAudit is intentionally package-private. Hermetic tests in
	// this package may opt into a no-op sink explicitly; production
	// wiring cannot set the escape hatch through Deps or an HTTP input.
	allowNopAudit bool
}

// QueryService is the availability-query application service. HTTP/Fiber
// concerns stay in internal/server; this layer owns validation, rate
// checks, authZ, cursor sequencing, generation, and response shaping.
type QueryService struct {
	store            Store
	identityResolver IdentityResolver
	limiter          *CallerLimiter
	cursor           *CursorCodec
	audit            AuditSink
	now              func() time.Time
	auditAsync       bool
	auditNop         bool
	constructionErr  error
}

// NewQueryService constructs a service with explicit fail-closed
// defaults. It does not open a cache or database connection. A nil or
// denial-only audit sink is a construction error; there is no implicit
// Nop fallback that can be reached through a production dependency.
func NewQueryService(cfg ServiceConfig) *QueryService {
	now := cfg.Clock
	if now == nil {
		now = time.Now
	}
	if cfg.Limiter != nil && cfg.Limiter.Metrics == nil {
		cfg.Limiter.Metrics = cfg.Metrics
	}
	audit := cfg.Audit
	auditNop := isNopAuditSink(audit)
	var constructionErr error
	if audit == nil {
		constructionErr = errors.New("availability: durable audit sink is required")
	} else if isNopAuditSink(audit) && !cfg.allowNopAudit {
		constructionErr = errors.New("availability: no-op audit sink is not permitted")
	} else if isDenialOnlyAuditSink(audit) {
		constructionErr = errors.New("availability: denial-only audit sink cannot carry availability outcomes")
	} else if cfg.RequireAsyncAudit && !isAsyncAuditSink(audit) {
		// Bound even an accidentally synchronous production dependency.
		// The worker owns downstream calls; required outcomes use their
		// reserved queue and allowed-hit volume may be sampled.
		audit = NewAsyncAuditSink(audit, 256, 100)
	}
	_, async := audit.(interface{ IsAsyncAuditSink() })
	return &QueryService{
		store:            cfg.Store,
		identityResolver: cfg.IdentityResolver,
		limiter:          cfg.Limiter,
		cursor:           cfg.Cursor,
		audit:            audit,
		now:              now,
		auditAsync:       async,
		auditNop:         auditNop,
		constructionErr:  constructionErr,
	}
}

// AuditReadyForProduction reports whether the service has a non-no-op,
// asynchronous audit path. Server wiring uses this before accepting an
// injected Deps.Availability service, so that seam cannot bypass the
// construction guard.
func (s *QueryService) AuditReadyForProduction() bool {
	return s != nil && s.constructionErr == nil && s.audit != nil && !s.auditNop && s.auditAsync
}

func (s *QueryService) serviceConstructionError() error {
	if s == nil {
		return errors.New("availability: query service unavailable")
	}
	return s.constructionErr
}

// Query executes one bounded availability query. The request must have
// already passed raw query-key/body validation (ParseQueryInput).
func (s *QueryService) Query(ctx context.Context, caller Caller, req QueryRequest) (QueryResponse, *APIError) {
	if !caller.Authenticated {
		return QueryResponse{}, unauthenticatedError()
	}
	if s == nil {
		return QueryResponse{}, storeUnavailableError(nil)
	}
	if err := s.serviceConstructionError(); err != nil {
		return QueryResponse{}, storeUnavailableError(err)
	}

	// The caller counter is the first target-facing operation. Unknown
	// providers, cross-tenant targets, and forged-but-authenticated calls
	// therefore consume L1 before the resolver or store can be hammered.
	// The role-derived tier is provisional; authorization below still
	// decides the response view.
	if apiErr := s.checkCallerLimit(ctx, caller, "availability.query", req.ProviderID); apiErr != nil {
		return QueryResponse{}, apiErr
	}

	// Complete every database-independent request check before touching the
	// store. In particular, raw dates are reduced to a bounded provisional
	// interval and a cursor is authenticated/decoded here; a forged cursor
	// or an unbounded range cannot make the database do work first.
	prepared, apiErr := s.prepareQuery(caller, req)
	if apiErr != nil {
		s.recordValidationRefusal(caller, "availability.query", req.ProviderID, apiErr)
		return QueryResponse{}, apiErr
	}
	if s.store == nil {
		return QueryResponse{}, storeUnavailableError(nil)
	}
	snapshotter, snapshotOK := s.store.(ScheduleSnapshotStore)
	var (
		schedule       Schedule
		resolvedCaller = caller
		loadErr        error
	)
	if snapshotOK {
		// The caller identity and provider/schedule rows are resolved and
		// read in one store snapshot. The returned caller is the only
		// identity passed to authorizeQuery; no earlier resolver result is
		// mixed into the decision.
		schedule, resolvedCaller, loadErr = snapshotter.LoadScheduleWithCaller(
			ctx, req.ProviderID, prepared.scheduleStart, prepared.scheduleEnd, caller, s.identityResolver,
		)
	} else if caller.Role == bookingconfig.RoleProvider || caller.Role == bookingconfig.RoleOrgAdmin {
		// A legacy store cannot safely resolve privileged ownership. Fail
		// closed rather than falling back to the old TOCTOU path.
		return QueryResponse{}, storeUnavailableError(errors.New("availability: snapshot store unavailable"))
	} else {
		// Consumer/platform callers have no ownership resolution to mix;
		// retain compatibility with simple read fakes while preserving the
		// Store contract's atomic provider/schedule read.
		schedule, loadErr = s.store.LoadSchedule(ctx, req.ProviderID, prepared.scheduleStart, prepared.scheduleEnd)
	}
	caller = resolvedCaller
	if loadErr != nil {
		if errors.Is(loadErr, ErrSnapshotIdentityUnavailable) {
			apiErr := s.identityUnavailableError(caller, loadErr)
			s.recordDenial(caller, apiErr.Denial)
			return QueryResponse{}, apiErr
		}
		if errors.Is(loadErr, ErrProviderNotFound) {
			// A tenant-scoped store cannot distinguish a cross-kid
			// target from an unknown opaque id. Collapse both to 403
			// rather than exposing a tenant/provider existence oracle.
			apiErr := s.deny(caller, Provider{ID: req.ProviderID}, "cross-tenant")
			s.recordDenial(caller, apiErr.Denial)
			return QueryResponse{}, apiErr
		}
		return QueryResponse{}, storeUnavailableError(loadErr)
	}
	provider := schedule.Provider
	if provider.ID == "" || provider.ID != req.ProviderID {
		return QueryResponse{}, storeUnavailableError(errors.New("availability: schedule provider mismatch"))
	}

	// L2 caller×target is charged after the snapshot returns and
	// before authorization (ADR-028 D8, ruled post-resolution): the
	// target is proven real, so the charge keeps D7's "keys exist
	// only for real targets" bound, and a resolved-but-denied (403)
	// target still consumes its per-target budget. L2 bounds
	// responses, not the row reads the snapshot already performed.
	if apiErr := s.checkTargetLimit(ctx, caller, "availability.query", provider.ID); apiErr != nil {
		return QueryResponse{}, apiErr
	}

	view, apiErr := s.authorizeQuery(caller, provider)
	if apiErr != nil {
		s.recordDenial(caller, apiErr.Denial)
		return QueryResponse{}, apiErr
	}

	window, apiErr := ValidateWindow(req, provider.Timezone, prepared.now)
	if apiErr != nil {
		s.recordValidationRefusal(caller, "availability.query", provider.ID, apiErr)
		return QueryResponse{}, apiErr
	}
	if window.ProviderID != provider.ID {
		apiErr := newAPIError(422, "INVALID_WINDOW", "provider binding failed")
		s.recordValidationRefusal(caller, "availability.query", provider.ID, apiErr)
		return QueryResponse{}, apiErr
	}

	pageSize, offset := prepared.pageSize, prepared.offset

	slots, genErr := GenerateSlots(schedule, window.Start, window.End)
	if genErr != nil {
		return QueryResponse{}, storeUnavailableError(genErr)
	}
	if offset > len(slots) {
		apiErr := invalidCursorError()
		s.recordValidationRefusal(caller, "availability.query", provider.ID, apiErr)
		return QueryResponse{}, apiErr
	}
	endOffset := offset + pageSize
	if endOffset > len(slots) {
		endOffset = len(slots)
	}
	page := slots[offset:endOffset]
	response := QueryResponse{
		ProviderID:     provider.ID,
		Slots:          shapeSlots(page, view == fullOwnView),
		WindowAdjusted: window.WindowAdjusted,
	}
	if endOffset < len(slots) {
		if s.cursor == nil {
			apiErr := invalidCursorError()
			s.recordValidationRefusal(caller, "availability.query", provider.ID, apiErr)
			return QueryResponse{}, apiErr
		}
		next, encodeErr := s.cursor.Encode(CursorPayload{
			Version:          1,
			Kid:              caller.Kid,
			ProviderID:       provider.ID,
			StartDate:        window.StartDate,
			EndDate:          window.EndDate,
			PageSize:         pageSize,
			Offset:           endOffset,
			RequestStartDate: req.StartDate,
			RequestEndDate:   req.EndDate,
		})
		if encodeErr != nil {
			return QueryResponse{}, storeUnavailableError(encodeErr)
		}
		response.NextCursor = next
	}

	action := "availability.query"
	if caller.Role == bookingconfig.RolePlatformAdmin {
		action = "availability.query.read"
	}
	s.record(AuditEvent{
		Action:       action,
		ActorID:      auditActorID(caller.Kid, caller.UserID),
		Role:         string(caller.Role),
		ResourceType: "availability",
		ResourceID:   provider.ID,
		Outcome:      "success",
		Status:       200,
		Kid:          auditScopeHash(caller.Kid),
		TenantID:     caller.Kid,
	})
	return response, nil
}

// RejectQuery charges an authenticated caller before returning a
// boundary-level query validation refusal. The HTTP adapter uses this
// for parser failures that never construct a service request.
func (s *QueryService) RejectQuery(ctx context.Context, caller Caller, resourceID string, apiErr *APIError) *APIError {
	if !caller.Authenticated {
		return unauthenticatedError()
	}
	if err := s.serviceConstructionError(); err != nil {
		return storeUnavailableError(err)
	}
	if rateErr := s.checkCallerLimit(ctx, caller, "availability.query", resourceID); rateErr != nil {
		return rateErr
	}
	s.recordValidationRefusal(caller, "availability.query", resourceID, apiErr)
	return apiErr
}

// RejectDirectRequest is the direct-row equivalent of RejectQuery.
func (s *QueryService) RejectDirectRequest(ctx context.Context, caller Caller, action, resourceID string, apiErr *APIError) *APIError {
	if !caller.Authenticated {
		return unauthenticatedError()
	}
	if err := s.serviceConstructionError(); err != nil {
		return storeUnavailableError(err)
	}
	if rateErr := s.checkCallerLimit(ctx, caller, action, resourceID); rateErr != nil {
		return rateErr
	}
	s.recordValidationRefusal(caller, action, resourceID, apiErr)
	return apiErr
}

// ReadOverride applies the direct-row reader guard. It is deliberately
// separate from Query: a provider-other caller may browse bookable slots
// (200) but may not read a private override row (403).
func (s *QueryService) ReadOverride(ctx context.Context, caller Caller, overrideID string) (map[string]any, *APIError) {
	if !caller.Authenticated {
		return nil, unauthenticatedError()
	}
	if s == nil {
		return nil, storeUnavailableError(nil)
	}
	if err := s.serviceConstructionError(); err != nil {
		return nil, storeUnavailableError(err)
	}
	if apiErr := s.checkCallerLimit(ctx, caller, "availability.override_read", overrideID); apiErr != nil {
		return nil, apiErr
	}
	if s.store == nil {
		return nil, storeUnavailableError(nil)
	}
	if validateOpaqueID(overrideID) != nil {
		apiErr := newAPIError(422, "UNKNOWN_PARAM", "invalid override id")
		s.recordValidationRefusal(caller, "availability.override_read", overrideID, apiErr)
		return nil, apiErr
	}
	snapshotter, snapshotOK := s.store.(OverrideSnapshotStore)
	var (
		record         OverrideRecord
		resolvedCaller = caller
		err            error
	)
	if snapshotOK {
		record, resolvedCaller, err = snapshotter.ReadOverrideWithCaller(ctx, overrideID, caller, s.identityResolver)
	} else if caller.Role == bookingconfig.RoleProvider || caller.Role == bookingconfig.RoleOrgAdmin {
		return nil, storeUnavailableError(errors.New("availability: override snapshot store unavailable"))
	} else {
		record, err = s.store.ReadOverride(ctx, overrideID)
	}
	caller = resolvedCaller
	if err != nil {
		if errors.Is(err, ErrSnapshotIdentityUnavailable) {
			apiErr := s.identityUnavailableError(caller, err)
			s.recordDenial(caller, apiErr.Denial)
			return nil, apiErr
		}
		if errors.Is(err, ErrOverrideNotFound) {
			return nil, newAPIError(404, "OVERRIDE_NOT_FOUND", "override was not found")
		}
		return nil, storeUnavailableError(err)
	}
	bcCaller := bookingconfig.Caller(caller)
	owner := bookingconfig.ReasonOwner{
		ProviderID: record.Provider.ID,
		OrgID:      record.Provider.OrgID,
		Kid:        record.Provider.Kid,
		ResourceID: "availability_overrides/" + record.Override.ID,
	}
	decision := bookingconfig.AuthorizeReasonRead(bcCaller, owner)
	if !decision.Allow {
		apiErr := denialAPIError(decision, "availability.override_read")
		s.recordDenial(caller, decision.Denial)
		return nil, apiErr
	}
	if decision.AuditRead {
		s.record(AuditEvent{
			Action:       "availability.override_read",
			ActorID:      auditActorID(caller.Kid, caller.UserID),
			Role:         string(caller.Role),
			ResourceType: "availability_overrides",
			ResourceID:   record.Override.ID,
			Outcome:      "success",
			Status:       200,
			Kid:          auditScopeHash(caller.Kid),
			TenantID:     caller.Kid,
		})
	}
	return bookingconfig.ShapeOverride(bookingconfig.Override{
		ID:         record.Override.ID,
		ProviderID: record.Override.ProviderID,
		StartDate:  record.Override.StartDate,
		EndDate:    record.Override.EndDate,
		StartLocal: record.Override.StartLocal,
		EndLocal:   record.Override.EndLocal,
		Timezone:   record.Override.Timezone,
		IsBlocking: record.Override.IsBlocking,
		Reason:     record.Override.Reason,
	}, true), nil
}

// ReadBlock applies the same direct-row reader guard to a weekly block
// row. It is optional at the Store seam so query fakes that do not expose
// management rows remain valid; a production BunStore does implement it.
func (s *QueryService) ReadBlock(ctx context.Context, caller Caller, blockID string) (map[string]any, *APIError) {
	if !caller.Authenticated {
		return nil, unauthenticatedError()
	}
	if s == nil {
		return nil, storeUnavailableError(nil)
	}
	if err := s.serviceConstructionError(); err != nil {
		return nil, storeUnavailableError(err)
	}
	if apiErr := s.checkCallerLimit(ctx, caller, "availability.block_read", blockID); apiErr != nil {
		return nil, apiErr
	}
	if s.store == nil {
		return nil, storeUnavailableError(nil)
	}
	if validateOpaqueID(blockID) != nil {
		apiErr := newAPIError(422, "UNKNOWN_PARAM", "invalid block id")
		s.recordValidationRefusal(caller, "availability.block_read", blockID, apiErr)
		return nil, apiErr
	}
	snapshotter, snapshotOK := s.store.(BlockSnapshotStore)
	var (
		record         BlockRecord
		resolvedCaller = caller
		err            error
	)
	if snapshotOK {
		record, resolvedCaller, err = snapshotter.ReadBlockWithCaller(ctx, blockID, caller, s.identityResolver)
	} else if caller.Role == bookingconfig.RoleProvider || caller.Role == bookingconfig.RoleOrgAdmin {
		return nil, storeUnavailableError(errors.New("availability: block snapshot store unavailable"))
	} else {
		reader, readerOK := s.store.(BlockReader)
		if !readerOK {
			return nil, storeUnavailableError(errors.New("availability: block reader unavailable"))
		}
		record, err = reader.ReadBlock(ctx, blockID)
	}
	caller = resolvedCaller
	if err != nil {
		if errors.Is(err, ErrSnapshotIdentityUnavailable) {
			apiErr := s.identityUnavailableError(caller, err)
			s.recordDenial(caller, apiErr.Denial)
			return nil, apiErr
		}
		if errors.Is(err, ErrBlockNotFound) {
			return nil, newAPIError(404, "BLOCK_NOT_FOUND", "block was not found")
		}
		return nil, storeUnavailableError(err)
	}
	if record.Block.ProviderID == "" {
		record.Block.ProviderID = record.Provider.ID
	}
	owner := bookingconfig.ReasonOwner{
		ProviderID: record.Provider.ID,
		OrgID:      record.Provider.OrgID,
		Kid:        record.Provider.Kid,
		ResourceID: "availability_blocks/" + record.Block.ID,
	}
	decision := bookingconfig.AuthorizeReasonRead(bookingconfig.Caller(caller), owner)
	if !decision.Allow {
		apiErr := denialAPIError(decision, "availability.block_read")
		s.recordDenial(caller, decision.Denial)
		return nil, apiErr
	}
	if decision.AuditRead {
		s.record(AuditEvent{Action: "availability.block_read", ActorID: auditActorID(caller.Kid, caller.UserID), Role: string(caller.Role), ResourceType: "availability_blocks", ResourceID: record.Block.ID, Outcome: "success", Status: 200, Kid: auditScopeHash(caller.Kid), TenantID: caller.Kid})
	}
	return map[string]any{
		"id":             record.Block.ID,
		"provider_id":    record.Block.ProviderID,
		"name":           record.Block.Name,
		"day_of_week":    record.Block.DayOfWeek,
		"start_local":    record.Block.StartLocal,
		"end_local":      record.Block.EndLocal,
		"timezone":       record.Block.Timezone,
		"buffer_minutes": record.Block.BufferMinutes,
		"is_active":      record.Block.IsActive,
	}, nil
}

// checkCallerLimit is the only limiter entry point used by the query and
// direct-row services. Keeping it here makes the ordering invariant
// explicit: authenticated identity is charged before resolver/store work,
// and every rate outcome is auditable through the same sampled queue.
func (s *QueryService) checkCallerLimit(ctx context.Context, caller Caller, action, resourceID string) *APIError {
	var apiErr *APIError
	if s == nil || s.limiter == nil {
		apiErr = rateUnavailable(nil)
	} else {
		apiErr = s.limiter.CheckAuthenticated(ctx, caller)
	}
	if apiErr == nil {
		return nil
	}
	auditAction := action + ".rate_limited"
	outcome := "rate-limited"
	if apiErr.Code == "RATE_LIMIT_UNAVAILABLE" {
		auditAction = action + ".rate_limiter_unavailable"
		outcome = "unavailable"
	}
	s.record(AuditEvent{
		Action:       auditAction,
		ActorID:      auditActorID(caller.Kid, caller.UserID),
		Role:         string(caller.Role),
		ResourceType: "availability",
		ResourceID:   resourceID,
		Reason:       apiErr.Code,
		Status:       apiErr.Status,
		Outcome:      outcome,
		Kid:          auditScopeHash(caller.Kid),
		TenantID:     caller.Kid,
	})
	return apiErr
}

func (s *QueryService) checkTargetLimit(ctx context.Context, caller Caller, action, resourceID string) *APIError {
	var apiErr *APIError
	if s == nil || s.limiter == nil {
		apiErr = rateUnavailable(nil)
	} else {
		apiErr = s.limiter.checkTargetLimit(ctx, caller, callerHasOwnerRole(caller), resourceID)
	}
	if apiErr == nil {
		return nil
	}
	auditAction := action + ".rate_limited"
	outcome := "rate-limited"
	if apiErr.Code == "RATE_LIMIT_UNAVAILABLE" {
		auditAction = action + ".rate_limiter_unavailable"
		outcome = "unavailable"
	}
	s.record(AuditEvent{
		Action:       auditAction,
		ActorID:      auditActorID(caller.Kid, caller.UserID),
		Role:         string(caller.Role),
		ResourceType: "availability",
		ResourceID:   resourceID,
		Reason:       apiErr.Code,
		Status:       apiErr.Status,
		Outcome:      outcome,
		Kid:          auditScopeHash(caller.Kid),
		TenantID:     caller.Kid,
	})
	return apiErr
}

func (s *QueryService) recordValidationRefusal(caller Caller, action, resourceID string, apiErr *APIError) {
	if s == nil || apiErr == nil {
		return
	}
	s.record(AuditEvent{
		Action:       action + ".validation_rejected",
		ActorID:      auditActorID(caller.Kid, caller.UserID),
		Role:         string(caller.Role),
		ResourceType: "availability",
		ResourceID:   resourceID,
		Reason:       apiErr.Code,
		Status:       apiErr.Status,
		Outcome:      "rejected",
		Kid:          auditScopeHash(caller.Kid),
		TenantID:     caller.Kid,
	})
}

// preparedQuery is the complete database-independent portion of a query.
// It is built before the store seam so malformed dates, page sizes, and
// cursors cannot trigger tenant/database work.
type preparedQuery struct {
	now           time.Time
	scheduleStart time.Time
	scheduleEnd   time.Time
	pageSize      int
	offset        int
}

func (s *QueryService) prepareQuery(caller Caller, req QueryRequest) (preparedQuery, *APIError) {
	if err := validateOpaqueID(req.ProviderID); err != nil {
		return preparedQuery{}, newAPIError(422, "UNKNOWN_PARAM", "invalid provider_id")
	}
	now := s.now()
	scheduleStart, scheduleEnd, apiErr := provisionalScheduleBounds(req, now)
	if apiErr != nil {
		return preparedQuery{}, apiErr
	}
	if req.PageSizeError != "" {
		message := "page_size must be a positive integer"
		if req.PageSizeError == "PAGE_TOO_LARGE" {
			message = "page_size exceeds the maximum"
		}
		return preparedQuery{}, newAPIError(422, req.PageSizeError, message)
	}
	pageSize := req.PageSize
	if !req.PageSizeSet && pageSize == 0 {
		pageSize = DefaultPageSize
	}
	if pageSize < 1 || pageSize > MaxPageSize {
		return preparedQuery{}, newAPIError(422, "PAGE_TOO_LARGE", "page_size exceeds the maximum")
	}

	prepared := preparedQuery{
		now:           now,
		scheduleStart: scheduleStart,
		scheduleEnd:   scheduleEnd,
		pageSize:      pageSize,
	}
	if !req.CursorSet {
		return prepared, nil
	}
	if s.cursor == nil {
		return preparedQuery{}, invalidCursorError()
	}
	payload, err := s.cursor.Decode(req.Cursor)
	if err != nil {
		return preparedQuery{}, invalidCursorError()
	}
	// Scope, raw request-window, and page-size binding are all checked
	// before the provider lookup. Query-issued cursors carry the raw dates
	// inside the encrypted payload, so P5's provider-local adjustment does
	// not force a second, post-DB binding decision.
	if payload.Kid != caller.Kid || payload.ProviderID != req.ProviderID || payload.RequestStartDate != req.StartDate || payload.RequestEndDate != req.EndDate {
		return preparedQuery{}, invalidCursorError()
	}
	if req.PageSizeSet && payload.PageSize != req.PageSize {
		return preparedQuery{}, invalidCursorError()
	}
	if !req.PageSizeSet {
		prepared.pageSize = payload.PageSize
	}
	if prepared.pageSize < 1 || prepared.pageSize > MaxPageSize || payload.Offset < 0 || payload.Offset > cursorMaxOffset {
		return preparedQuery{}, invalidCursorError()
	}
	cursorStart, cursorErr := parseCalendarDate(payload.StartDate, time.UTC)
	if cursorErr != nil {
		return preparedQuery{}, invalidCursorError()
	}
	cursorEnd, cursorErr := parseCalendarDate(payload.EndDate, time.UTC)
	if cursorErr != nil || cursorEnd.Before(cursorStart) || cursorEnd.Sub(cursorStart) > (MaxWindowDays+2)*24*time.Hour {
		return preparedQuery{}, invalidCursorError()
	}
	// The final encrypted window is also sanity-checked before the store.
	// End dates are not adjusted by P5; the start may be the provider-local
	// today instead of the raw request date, so accept only that bounded
	// one-day UTC calendar difference.
	if payload.EndDate != req.EndDate || (payload.StartDate != req.StartDate && !cursorStart.Equal(calendarDateUTC(now).AddDate(0, 0, -1)) && !cursorStart.Equal(calendarDateUTC(now)) && !cursorStart.Equal(calendarDateUTC(now).AddDate(0, 0, 1))) {
		return preparedQuery{}, invalidCursorError()
	}
	prepared.offset = payload.Offset
	return prepared, nil
}

// provisionalScheduleBounds gives a store a bounded read interval before
// the provider-local timezone is known. It applies a conservative UTC
// approximation of P5/P6, then adds two calendar days for every real IANA
// offset. The final provider-local validation remains authoritative.
func provisionalScheduleBounds(req QueryRequest, now time.Time) (time.Time, time.Time, *APIError) {
	start, err := parseCalendarDate(req.StartDate, time.UTC)
	if err != nil {
		return time.Time{}, time.Time{}, newAPIError(422, "INVALID_DATE", "dates must be calendar dates")
	}
	end, err := parseCalendarDate(req.EndDate, time.UTC)
	if err != nil {
		return time.Time{}, time.Time{}, newAPIError(422, "INVALID_DATE", "dates must be calendar dates")
	}
	today := calendarDateUTC(now)
	// A provider-local today can differ from UTC by at most one calendar
	// day in the IANA zones accepted by the application; two days of
	// margin keep the preliminary read conservative without making the
	// response cap depend on the store timezone.
	const marginDays = 2
	maxEnd := today.AddDate(0, 0, MaxWindowDays+marginDays)
	if end.After(maxEnd) {
		return time.Time{}, time.Time{}, newAPIError(422, "WINDOW_TOO_WIDE", "requested window exceeds the future ceiling")
	}
	effectiveStart := start
	if effectiveStart.Before(today) {
		effectiveStart = today
	}
	effectiveEnd := end
	if effectiveEnd.Before(effectiveStart) {
		// A malformed or fully historical range is still bounded to one
		// day for the provider read; ValidateWindow supplies the final
		// P5/P6 result after the snapshot.
		effectiveEnd = effectiveStart
	}
	if effectiveEnd.Sub(effectiveStart) > (MaxWindowDays+marginDays)*24*time.Hour {
		return time.Time{}, time.Time{}, newAPIError(422, "WINDOW_TOO_WIDE", "requested window exceeds 30 days")
	}
	margin := time.Duration(marginDays) * 24 * time.Hour
	return effectiveStart.Add(-margin), effectiveEnd.Add(margin), nil
}

func (s *QueryService) identityUnavailableError(caller Caller, cause error) *APIError {
	ev := &bookingconfig.DenialEvent{
		Action:       "availability.query.denied",
		ActorID:      auditActorID(caller.Kid, caller.UserID),
		Role:         string(caller.Role),
		ResourceType: "availability",
		ResourceID:   "",
		Reason:       "identity-unavailable",
		Status:       403,
		Kid:          auditScopeHash(caller.Kid),
	}
	return &APIError{Status: 403, Code: "FORBIDDEN", Message: "availability access is forbidden", Denial: SanitizeDenialEvent(ev), Cause: cause}
}

func (s *QueryService) authorizeQuery(caller Caller, provider Provider) (slotView, *APIError) {
	if caller.Kid == "" || provider.Kid == "" || caller.Kid != provider.Kid {
		return bookableView, s.deny(caller, provider, "cross-tenant")
	}
	switch caller.Role {
	case bookingconfig.RolePlatformAdmin:
		return fullOwnView, nil
	case bookingconfig.RoleOrgAdmin:
		if caller.OrgID == "" || provider.OrgID == "" || caller.OrgID != provider.OrgID {
			return bookableView, s.deny(caller, provider, "org-mismatch")
		}
		return fullOwnView, nil
	case bookingconfig.RoleProvider:
		if caller.ProviderID != "" && caller.ProviderID == provider.ID {
			return fullOwnView, nil
		}
		// A3: same-kid provider-other browsing is explicitly allowed,
		// but response shaping is still bookable-only.
		return bookableView, nil
	case bookingconfig.RoleConsumer:
		return bookableView, nil
	default:
		return bookableView, s.deny(caller, provider, "role-denied")
	}
}

func (s *QueryService) deny(caller Caller, provider Provider, reason string) *APIError {
	ev := &bookingconfig.DenialEvent{
		Action:       "availability.query.denied",
		ActorID:      auditActorID(caller.Kid, caller.UserID),
		Role:         string(caller.Role),
		ResourceType: "availability",
		ResourceID:   provider.ID,
		Reason:       reason,
		Status:       403,
		Kid:          auditScopeHash(caller.Kid),
	}
	return &APIError{
		Status:  403,
		Code:    "FORBIDDEN",
		Message: "availability access is forbidden",
		Denial:  SanitizeDenialEvent(ev),
		Cause:   errors.New(reason),
	}
}

func (s *QueryService) recordDenial(caller Caller, event *bookingconfig.DenialEvent) {
	event = SanitizeDenialEvent(event)
	if event == nil {
		return
	}
	s.record(AuditEvent{
		Action:       event.Action,
		ActorID:      event.ActorID,
		Role:         event.Role,
		ResourceType: event.ResourceType,
		ResourceID:   event.ResourceID,
		Reason:       event.Reason,
		Status:       event.Status,
		Outcome:      "denied",
		Kid:          event.Kid,
		TenantID:     caller.Kid,
	})
}

func denialAPIError(decision bookingconfig.Decision, action string) *APIError {
	message := "availability access is forbidden"
	if decision.Reason != "" {
		message = "availability access is forbidden"
	}
	return &APIError{
		Status:  decision.Status,
		Code:    "FORBIDDEN",
		Message: message,
		Denial:  SanitizeDenialEvent(decision.Denial),
		Cause:   errors.New(action + ":" + decision.Reason),
	}
}

func (s *QueryService) record(event AuditEvent) {
	if s != nil && s.audit != nil {
		s.audit.Record(SanitizeAuditEvent(event))
	}
}

func unauthenticatedError() *APIError {
	return newAPIError(401, "AUTH_REQUIRED", "authentication is required")
}

func storeUnavailableError(cause error) *APIError {
	return &APIError{
		Status:  503,
		Code:    "AVAILABILITY_UNAVAILABLE",
		Message: "availability data is temporarily unavailable",
		Cause:   cause,
	}
}

func invalidCursorError() *APIError {
	return &APIError{Status: 422, Code: "INVALID_CURSOR", Message: "cursor is invalid", Cause: ErrInvalidCursor}
}

func shapeSlots(slots []Slot, full bool) []map[string]any {
	if !full {
		bookable := make([]Slot, 0, len(slots))
		for _, slot := range slots {
			if slot.Bookable {
				bookable = append(bookable, slot)
			}
		}
		slots = bookable
	}
	entries := make([]map[string]any, 0, len(slots))
	for _, slot := range slots {
		entry := map[string]any{
			"provider_id": slot.ProviderID,
			"start_utc":   slot.Start.UTC().Format(time.RFC3339Nano),
			"end_utc":     slot.End.UTC().Format(time.RFC3339Nano),
		}
		if full {
			entry["status"] = slot.Status
			entry["bookable"] = slot.Bookable
			if slot.HoldID != "" {
				entry["hold_id"] = slot.HoldID
			}
			if slot.Name != "" {
				entry["name"] = slot.Name
			}
			entry["is_blocking"] = slot.IsBlocking
			if slot.Reason != nil {
				entry["reason"] = *slot.Reason
			}
		}
		entries = append(entries, entry)
	}
	if !full {
		// Keep the bookingconfig shaper in the production path as the
		// defense-in-depth reason stripper, then enforce the exact
		// consumer key set at this boundary.
		entries = bookingconfig.ShapeFeedForConsumer(entries)
		for _, entry := range entries {
			for key := range entry {
				switch key {
				case "provider_id", "start_utc", "end_utc":
				default:
					delete(entry, key)
				}
			}
		}
	}
	return entries
}

// SortedCursorOffsets is kept small and deterministic for tests/tools
// that need to inspect generated sequences without exposing slot IDs.
func SortedCursorOffsets(slots []Slot) []int {
	offsets := make([]int, 0, len(slots))
	for i := range slots {
		offsets = append(offsets, i)
	}
	sort.Ints(offsets)
	return offsets
}

// FormatRetryAfter is a small adapter for HTTP handlers that want the
// fixed value without duplicating the decision constant.
func FormatRetryAfter(err *APIError) string {
	if err == nil || err.RetryAfter <= 0 {
		return ""
	}
	return strconv.Itoa(err.RetryAfter)
}
