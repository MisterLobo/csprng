package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	coreaudit "github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/cache"
	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

func handlerAvailabilityFixture(counter availability.Counter, audit availability.AuditSink) *availability.QueryService {
	store := availability.NewMemoryStore()
	store.PutProvider(availability.Provider{ID: "P1", Kid: "11111111-1111-4111-8111-111111111111", OrgID: "org-a", Timezone: "UTC", SlotDurationMinutes: 60})
	store.PutProvider(availability.Provider{ID: "P2", Kid: "11111111-1111-4111-8111-111111111111", OrgID: "org-b", Timezone: "UTC", SlotDurationMinutes: 60})
	blocks := make([]availability.Block, 0, 7)
	for day := 0; day < 7; day++ {
		blocks = append(blocks, availability.Block{DayOfWeek: day, StartLocal: "09:00", EndLocal: "17:00", Timezone: "UTC", IsActive: true})
	}
	store.PutBlocks("P1", blocks)
	store.PutBlocks("P2", blocks)
	reason := "private"
	start, end := "18:00", "19:00"
	store.PutOverride(availability.OverrideRecord{
		Override: availability.Override{ID: "ovr-1", ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-09-25", StartLocal: &start, EndLocal: &end, Timezone: "UTC", Reason: &reason},
		Provider: availability.Provider{ID: "P1", Kid: "11111111-1111-4111-8111-111111111111", OrgID: "org-a"},
	})
	resolver := availability.MapIdentityResolver{
		"11111111-1111-4111-8111-111111111111\x00provider-1": {ProviderID: "P1", OrgID: "org-a"},
		"11111111-1111-4111-8111-111111111111\x00provider-2": {ProviderID: "P2", OrgID: "org-b"},
		"11111111-1111-4111-8111-111111111111\x00org-admin":  {OrgID: "org-a"},
	}
	codec, _ := availability.NewCursorCodec([]byte("0123456789abcdef0123456789abcdef"))
	if audit == nil {
		audit = &availability.RecordingAuditSink{}
	}
	now, _ := time.Parse(time.RFC3339, "2026-09-25T12:00:00Z")
	return availability.NewQueryService(availability.ServiceConfig{
		Store: store, IdentityResolver: resolver, Audit: audit,
		Limiter: availability.NewCallerLimiter(counter, nil, nil), Cursor: codec,
		Clock: func() time.Time { return now },
	})
}

func handlerAvailabilityOneSlotPerDayFixture(counter availability.Counter, audit availability.AuditSink) *availability.QueryService {
	store := availability.NewMemoryStore()
	const tenant = "11111111-1111-4111-8111-111111111111"
	store.PutProvider(availability.Provider{ID: "P1", Kid: tenant, OrgID: "org-a", Timezone: "UTC", SlotDurationMinutes: 60})
	blocks := make([]availability.Block, 0, 7)
	for day := 0; day < 7; day++ {
		blocks = append(blocks, availability.Block{DayOfWeek: day, StartLocal: "09:00", EndLocal: "10:00", Timezone: "UTC", IsActive: true})
	}
	store.PutBlocks("P1", blocks)
	resolver := availability.MapIdentityResolver{}
	codec, _ := availability.NewCursorCodec([]byte("0123456789abcdef0123456789abcdef"))
	now, _ := time.Parse(time.RFC3339, "2026-09-25T12:00:00Z")
	if audit == nil {
		audit = &availability.RecordingAuditSink{}
	}
	return availability.NewQueryService(availability.ServiceConfig{
		Store: store, IdentityResolver: resolver, Audit: audit,
		Limiter: availability.NewCallerLimiter(counter, nil, nil), Cursor: codec,
		Clock: func() time.Time { return now },
	})
}

func availabilityToken(t *testing.T, sub, tenant string, role authz.Role) string {
	t.Helper()
	return mintTestJWT(t, authz.Claims{
		Subject: sub, TenantID: tenant, Roles: []string{string(role)}, Kid: "jwt-signing-key-id",
	})
}

func TestAvailabilityHandlerMapsTenantIDNotJWTKeyID(t *testing.T) {
	counter := &handlerRecordingCounter{count: make(map[string]int64)}
	svc := handlerAvailabilityFixture(counter, &availability.RecordingAuditSink{})
	app := fiber.New()
	RegisterAvailabilityRoutes(app, JWTConfig{Validate: defaultValidateConfig()}, svc)

	req := httptest.NewRequest("GET", "/api/v1/availability?provider_id=P1&start_date=2026-09-25&end_date=2026-09-26", nil)
	req.Header.Set("Authorization", "Bearer "+availabilityToken(t, "consumer-1", "11111111-1111-4111-8111-111111111111", authz.RoleConsumer))
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status=%d body=%s", resp.StatusCode, body)
	}
	_ = resp.Body.Close()
	counter.mu.Lock()
	defer counter.mu.Unlock()
	if len(counter.calls) != 2 {
		t.Fatalf("counter calls=%+v, want L1 sustained + L2 sustained", counter.calls)
	}
	first, second := counter.calls[0], counter.calls[1]
	if first.kid != "11111111-1111-4111-8111-111111111111" || first.sub != "consumer-1" || first.target != "" {
		t.Fatalf("L1 call=%+v, want raw TenantContext.TenantID/sub with empty target", first)
	}
	if second.kid != "11111111-1111-4111-8111-111111111111" || second.sub != "consumer-1" || second.target != "P1" {
		t.Fatalf("L2 call=%+v, want raw TenantContext.TenantID/sub with target on its own field", second)
	}
	for _, call := range counter.calls {
		if call.kid == "jwt-signing-key-id" {
			t.Fatal("JWT signing-key kid leaked into the availability tenant scope")
		}
		if strings.Contains(call.sub, "P1") || strings.Contains(call.sub, "provider") {
			t.Fatalf("provider material was smuggled into sub: %+v", call)
		}
	}
}

type handlerCounterCall struct {
	kid, sub string
	target   string
	window   availability.Window
}

type handlerRecordingCounter struct {
	mu    sync.Mutex
	calls []handlerCounterCall
	count map[string]int64
}

func (c *handlerRecordingCounter) Incr(_ context.Context, key availability.CounterKey, window availability.Window) (availability.Sample, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, handlerCounterCall{kid: key.Tenant, sub: key.Subject, target: key.Target, window: window})
	key2 := key.Tenant + "\x00" + key.Subject + "\x00" + key.Target + "\x00" + window.Name
	c.count[key2]++
	return availability.Sample{Count: c.count[key2], ResetIn: window.TTL}, nil
}
func (c *handlerRecordingCounter) Close() error { return nil }

func TestAvailabilityHandlerValidationAndRateErrorHeaders(t *testing.T) {
	t.Run("422 no-store", func(t *testing.T) {
		svc := handlerAvailabilityFixture(availability.NewInMemoryCounter(), nil)
		app := fiber.New()
		RegisterAvailabilityRoutes(app, JWTConfig{Validate: defaultValidateConfig()}, svc)
		req := httptest.NewRequest("GET", "/api/v1/availability?provider_id=P1&start_date=2026-09-25&end_date=2026-09-26&foo=1", nil)
		req.Header.Set("Authorization", "Bearer "+availabilityToken(t, "consumer-1", "11111111-1111-4111-8111-111111111111", authz.RoleConsumer))
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 422 || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("status=%d cache-control=%q", resp.StatusCode, resp.Header.Get("Cache-Control"))
		}
		_ = resp.Body.Close()
	})

	t.Run("422 window before page", func(t *testing.T) {
		svc := handlerAvailabilityFixture(availability.NewInMemoryCounter(), nil)
		app := fiber.New()
		RegisterAvailabilityRoutes(app, JWTConfig{Validate: defaultValidateConfig()}, svc)
		req := httptest.NewRequest("GET", "/api/v1/availability?provider_id=P1&start_date=2026-09-25&end_date=2026-11-01&page_size=10000", nil)
		req.Header.Set("Authorization", "Bearer "+availabilityToken(t, "consumer-1", "11111111-1111-4111-8111-111111111111", authz.RoleConsumer))
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 422 || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("status=%d cache=%q", resp.StatusCode, resp.Header.Get("Cache-Control"))
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if !strings.Contains(string(raw), "WINDOW_TOO_WIDE") {
			t.Fatalf("precedence body=%s, want WINDOW_TOO_WIDE", raw)
		}
	})

	t.Run("429 retry-after and no-store", func(t *testing.T) {
		svc := handlerAvailabilityFixture(&cache.DisabledCounter{}, nil)
		app := fiber.New()
		RegisterAvailabilityRoutes(app, JWTConfig{Validate: defaultValidateConfig()}, svc)
		req := httptest.NewRequest("GET", "/api/v1/availability?provider_id=P1&start_date=2026-09-25&end_date=2026-09-26", nil)
		req.Header.Set("Authorization", "Bearer "+availabilityToken(t, "consumer-1", "11111111-1111-4111-8111-111111111111", authz.RoleConsumer))
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 429 || resp.Header.Get("Retry-After") != "60" || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("status=%d retry=%q cache=%q", resp.StatusCode, resp.Header.Get("Retry-After"), resp.Header.Get("Cache-Control"))
		}
		_ = resp.Body.Close()
	})
}

func TestNTQ21EndpointClampFirstReturnsAdjustedTwentyDayWindow(t *testing.T) {
	svc := handlerAvailabilityOneSlotPerDayFixture(availability.NewInMemoryCounter(), nil)
	app := fiber.New()
	RegisterAvailabilityRoutes(app, JWTConfig{Validate: defaultValidateConfig()}, svc)
	req := httptest.NewRequest("GET", "/api/v1/availability?provider_id=P1&start_date=2026-09-05&end_date=2026-10-15&page_size=100", nil)
	req.Header.Set("Authorization", "Bearer "+availabilityToken(t, "consumer-q21", "11111111-1111-4111-8111-111111111111", authz.RoleConsumer))
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("NT-Q21 status=%d body=%s, want 200 clamp-first outcome", resp.StatusCode, raw)
	}
	var body struct {
		WindowAdjusted bool `json:"window_adjusted"`
		Slots          []struct {
			StartUTC string `json:"start_utc"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode NT-Q21 response: %v body=%s", err, raw)
	}
	if !body.WindowAdjusted || len(body.Slots) != 20 {
		t.Fatalf("NT-Q21 body=%+v, want adjusted=true and exactly 20 daily slots", body)
	}
	if body.Slots[0].StartUTC < "2026-09-25T00:00:00Z" || body.Slots[len(body.Slots)-1].StartUTC >= "2026-10-15T00:00:00Z" {
		t.Fatalf("NT-Q21 slots escaped adjusted 20-day window: first=%q last=%q", body.Slots[0].StartUTC, body.Slots[len(body.Slots)-1].StartUTC)
	}
}

func TestAvailabilityHandlerAnonymousAndGETBodyRejection(t *testing.T) {
	svc := handlerAvailabilityFixture(availability.NewInMemoryCounter(), nil)
	app := fiber.New()
	RegisterAvailabilityRoutes(app, JWTConfig{Validate: defaultValidateConfig()}, svc)

	anon, err := app.Test(httptest.NewRequest("GET", "/api/v1/availability?provider_id=P1&start_date=2026-09-25&end_date=2026-09-26", nil))
	if err != nil {
		t.Fatal(err)
	}
	if anon.StatusCode != 401 {
		t.Fatalf("anonymous status=%d, want 401", anon.StatusCode)
	}
	_ = anon.Body.Close()

	bodyReq := httptest.NewRequest("GET", "/api/v1/availability?provider_id=P1&start_date=2026-09-25&end_date=2026-09-26", strings.NewReader(`{"provider_id":"P2"}`))
	bodyReq.Header.Set("Authorization", "Bearer "+availabilityToken(t, "consumer-1", "11111111-1111-4111-8111-111111111111", authz.RoleConsumer))
	bodyResp, err := app.Test(bodyReq)
	if err != nil {
		t.Fatal(err)
	}
	if bodyResp.StatusCode != 422 || bodyResp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("body status=%d cache=%q", bodyResp.StatusCode, bodyResp.Header.Get("Cache-Control"))
	}
	_ = bodyResp.Body.Close()
}

func TestAvailabilityHandlerA3DualEnforcement(t *testing.T) {
	audit := &availability.RecordingAuditSink{}
	svc := handlerAvailabilityFixture(availability.NewInMemoryCounter(), audit)
	app := fiber.New()
	RegisterAvailabilityRoutes(app, JWTConfig{Validate: defaultValidateConfig()}, svc)
	token := availabilityToken(t, "provider-2", "11111111-1111-4111-8111-111111111111", authz.RoleProvider)

	queryReq := httptest.NewRequest("GET", "/api/v1/availability?provider_id=P1&start_date=2026-09-25&end_date=2026-09-26", nil)
	queryReq.Header.Set("Authorization", "Bearer "+token)
	queryResp, err := app.Test(queryReq)
	if err != nil {
		t.Fatal(err)
	}
	if queryResp.StatusCode != 200 {
		t.Fatalf("provider-other query status=%d, want 200", queryResp.StatusCode)
	}
	queryBody, _ := io.ReadAll(queryResp.Body)
	_ = queryResp.Body.Close()
	if strings.Contains(string(queryBody), `"reason"`) || strings.Contains(string(queryBody), `"status"`) {
		t.Fatalf("provider-other browse leaked privileged keys: %s", queryBody)
	}

	rowReq := httptest.NewRequest("GET", "/api/v1/availability/overrides/ovr-1", nil)
	rowReq.Header.Set("Authorization", "Bearer "+token)
	rowResp, err := app.Test(rowReq)
	if err != nil {
		t.Fatal(err)
	}
	if rowResp.StatusCode != 403 {
		t.Fatalf("provider-other direct row status=%d, want 403", rowResp.StatusCode)
	}
	_ = rowResp.Body.Close()

	blockReq := httptest.NewRequest("GET", "/api/v1/availability/blocks/P1-block-0", nil)
	blockReq.Header.Set("Authorization", "Bearer "+token)
	blockResp, err := app.Test(blockReq)
	if err != nil {
		t.Fatal(err)
	}
	if blockResp.StatusCode != 403 {
		t.Fatalf("provider-other direct block status=%d, want 403", blockResp.StatusCode)
	}
	_ = blockResp.Body.Close()
}

func TestAvailabilityDirectRoutesConsumeCallerLimiter(t *testing.T) {
	counter := &handlerRecordingCounter{count: map[string]int64{
		"11111111-1111-4111-8111-111111111111\x00consumer-1\x00\x00": availability.ConsumerSustainedLimit,
	}}
	svc := handlerAvailabilityFixture(counter, nil)
	app := fiber.New()
	RegisterAvailabilityRoutes(app, JWTConfig{Validate: defaultValidateConfig()}, svc)
	token := availabilityToken(t, "consumer-1", "11111111-1111-4111-8111-111111111111", authz.RoleConsumer)
	for _, path := range []string{
		"/api/v1/availability/overrides/ovr-1",
		"/api/v1/availability/blocks/P1-block-0",
	} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != fiber.StatusTooManyRequests {
			t.Fatalf("%s status=%d, want 429", path, resp.StatusCode)
		}
		_ = resp.Body.Close()
	}
	counter.mu.Lock()
	defer counter.mu.Unlock()
	if len(counter.calls) != 2 {
		t.Fatalf("direct route limiter calls=%d, want one per route", len(counter.calls))
	}
}

func TestAvailabilityHandlerCrossOrgAdminDenialBody(t *testing.T) {
	audit := &availability.RecordingAuditSink{}
	svc := handlerAvailabilityFixture(availability.NewInMemoryCounter(), audit)
	app := fiber.New()
	RegisterAvailabilityRoutes(app, JWTConfig{Validate: defaultValidateConfig()}, svc)
	req := httptest.NewRequest("GET", "/api/v1/availability?provider_id=P2&start_date=2026-09-25&end_date=2026-09-26", nil)
	req.Header.Set("Authorization", "Bearer "+availabilityToken(t, "org-admin", "11111111-1111-4111-8111-111111111111", authz.RoleOrgAdmin))
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 403 {
		t.Fatalf("cross-org admin status=%d, want 403", resp.StatusCode)
	}
	var body map[string]map[string]string
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err := json.Unmarshal(raw, &body); err != nil || body["error"]["code"] != "FORBIDDEN" {
		t.Fatalf("error body=%s err=%v", raw, err)
	}
	if len(audit.Events()) == 0 || audit.Events()[len(audit.Events())-1].Outcome != "denied" {
		t.Fatalf("denial audit events=%+v", audit.Events())
	}
}

func TestBuildAvailabilityServiceIsExplicitlyFailClosed(t *testing.T) {
	service, audit, _ := buildAvailabilityService(Deps{AvailabilityAudit: &availability.RecordingAuditSink{}, AvailabilityCursorSecret: []byte("0123456789abcdef0123456789abcdef")}, nil)
	if service == nil || audit == nil {
		t.Fatal("production-shaped service/async audit sink was not built")
	}
	caller := availability.Caller{Authenticated: true, Role: availability.RoleConsumer, UserID: "C1", Kid: "11111111-1111-4111-8111-111111111111"}
	_, apiErr := service.Query(context.Background(), caller, availability.QueryRequest{ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: 50})
	if apiErr == nil || apiErr.Status != 429 || apiErr.Code != "RATE_LIMIT_UNAVAILABLE" {
		t.Fatalf("missing store result=%+v, want fail-closed limiter 429", apiErr)
	}
	if err := audit.Close(); err != nil {
		t.Fatal(err)
	}
}

type recordingAvailabilityAuditLogger struct {
	calls int
}

func (l *recordingAvailabilityAuditLogger) Log(context.Context, string, coreaudit.Actor, coreaudit.Resource, ...coreaudit.Option) error {
	l.calls++
	return nil
}

func (l *recordingAvailabilityAuditLogger) Verify(context.Context, uuid.UUID) (bool, error) {
	return true, nil
}

func TestAvailabilityAuditLoggerForwardsAllOutcomes(t *testing.T) {
	logger := &recordingAvailabilityAuditLogger{}
	sink := &availabilityAuditLoggerSink{logger: logger}
	sink.Record(availability.AuditEvent{Action: "hit", Outcome: "success", ActorID: "hash", Kid: "scope", ResourceType: "availability", ResourceID: "P1"})
	sink.Record(availability.AuditEvent{Action: "denied", Outcome: "denied", ActorID: "hash", Kid: "scope", ResourceType: "availability", ResourceID: "P1", Reason: "cross-tenant", Status: 403})
	if logger.calls != 2 {
		t.Fatalf("durable availability audit calls=%d, want success + denial", logger.calls)
	}
}

func TestBuildAvailabilityServiceRequiresDurableAuditByDefault(t *testing.T) {
	service, async, metrics := buildAvailabilityService(Deps{AvailabilityAudit: availability.NopAuditSink{}}, nil)
	if service != nil || async != nil {
		t.Fatal("availability wiring must fail closed when a no-op audit sink is supplied")
	}
	service, async, metrics = buildAvailabilityService(Deps{}, nil)
	if service != nil || async != nil {
		t.Fatal("availability wiring must fail closed when no durable audit logger is available")
	}
	if metrics == nil {
		t.Fatal("availability metrics should still be constructible for /metrics")
	}

	logger := &recordingAvailabilityAuditLogger{}
	service, async, _ = buildAvailabilityService(Deps{Audit: logger, AvailabilityCursorSecret: []byte("0123456789abcdef0123456789abcdef")}, nil)
	if service == nil || async == nil {
		t.Fatal("durable audit logger did not produce the production-shaped service")
	}
	if err := async.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestAvailabilityCursorConfigurationAndAuditPrecedence(t *testing.T) {
	stable := []byte("0123456789abcdef0123456789abcdef")
	if _, err := buildAvailabilityCursor(Deps{}, "production"); err == nil {
		t.Fatal("production cursor construction accepted a missing secret")
	}
	if err := validateAvailabilityCursorForBoot(Deps{}, "production"); err == nil {
		t.Fatal("production boot validation accepted a missing secret")
	}
	if _, err := buildAvailabilityCursor(Deps{AvailabilityCursorEphemeral: true}, "production"); err == nil {
		t.Fatal("production cursor construction accepted the dev ephemeral marker")
	}
	if _, err := buildAvailabilityCursor(Deps{AvailabilityCursorEphemeral: true}, "test"); err != nil {
		t.Fatalf("explicit test marker did not permit ephemeral cursor: %v", err)
	}
	if _, err := buildAvailabilityCursor(Deps{AvailabilityCursorSecret: stable, AvailabilityCursorKeyID: "key-1"}, "production"); err != nil {
		t.Fatalf("stable production cursor secret rejected: %v", err)
	}

	fixed := &recordingAvailabilityAuditLogger{}
	platform := &recordingAvailabilityAuditLogger{}
	service, async, _ := buildAvailabilityServiceForEnv(Deps{
		Audit: fixed, PlatformAudit: platform, AvailabilityCursorSecret: stable,
	}, nil, "test")
	if service == nil || async == nil {
		t.Fatal("durable audit precedence did not construct the service")
	}
	_, apiErr := service.Query(context.Background(), availability.Caller{Authenticated: true, Role: availability.RoleConsumer, UserID: "C1", Kid: "tenant-a"}, availability.QueryRequest{ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: 50})
	if apiErr == nil || apiErr.Code != "RATE_LIMIT_UNAVAILABLE" {
		t.Fatalf("precedence probe=%+v, want limiter failure audit", apiErr)
	}
	if err := async.Close(); err != nil {
		t.Fatal(err)
	}
	if platform.calls != 1 || fixed.calls != 0 {
		t.Fatalf("audit precedence calls platform=%d fixed=%d, want platform-only", platform.calls, fixed.calls)
	}

	metadata := availabilityAuditMetadata(availability.AuditEvent{Kid: "scope-hash", TenantID: "tenant-a"}, true)
	if metadata["tenant_id"] != "tenant-a" || metadata["scope_hash"] != "scope-hash" {
		t.Fatalf("platform audit metadata=%v, want tenant routing + scope hash", metadata)
	}
	metadata = availabilityAuditMetadata(availability.AuditEvent{Kid: "scope-hash", TenantID: "tenant-a"}, false)
	if _, ok := metadata["tenant_id"]; ok {
		t.Fatalf("tenant-scoped logger metadata unexpectedly carries platform tenant_id: %v", metadata)
	}
}

func TestAvailabilityRoleMappingPriority(t *testing.T) {
	role, ok := availabilityRole([]authz.Role{authz.RoleConsumer, authz.RoleB1PlatformAdmin, authz.RoleOrgAdmin})
	if !ok || role != availability.RolePlatformAdmin {
		t.Fatalf("role=%q ok=%v, want platform admin", role, ok)
	}
	if _, ok := availabilityRole([]authz.Role{authz.RoleOrgViewer}); ok {
		t.Fatal("org viewer unexpectedly mapped to an availability role")
	}
}

func TestBuildAvailabilityServiceForEnvProductionIsSustainedOnly(t *testing.T) {
	stable := []byte("0123456789abcdef0123456789abcdef")
	counter := &handlerRecordingCounter{count: make(map[string]int64)}
	service, async, _ := buildAvailabilityServiceForEnv(Deps{
		Cache: counter, AvailabilityAudit: &availability.RecordingAuditSink{}, AvailabilityCursorSecret: stable,
	}, nil, "production")
	if service == nil || async == nil {
		t.Fatal("production wiring did not construct the service")
	}
	defer func() {
		if err := async.Close(); err != nil {
			t.Fatal(err)
		}
	}()
	caller := availability.Caller{Authenticated: true, Role: availability.RoleConsumer, UserID: "C1", Kid: "11111111-1111-4111-8111-111111111111"}
	_, _ = service.Query(context.Background(), caller, availability.QueryRequest{ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: 50})
	counter.mu.Lock()
	defer counter.mu.Unlock()
	if len(counter.calls) == 0 {
		t.Fatal("production wiring charged no limiter bucket, want sustained fail-closed path intact")
	}
	for _, call := range counter.calls {
		if call.window.Name == "burst" {
			t.Fatalf("production wiring charged burst window %+v, want sustained-only (nil burst) at launch", call)
		}
	}
	sustained := false
	for _, call := range counter.calls {
		if call.window.Name == "" {
			sustained = true
		}
	}
	if !sustained {
		t.Fatalf("production wiring calls=%+v, want at least one sustained-window charge", counter.calls)
	}
}
