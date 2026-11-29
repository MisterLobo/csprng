// Package server provides the core HTTP+gRPC server for csprng/core.
package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/booking"
	"github.com/csprng/core/internal/cache"
	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/db"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	availv1 "github.com/csprng/core/internal/grpc/pb/csprng/availability/v1"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	catalogadminv1 "github.com/csprng/core/internal/grpc/pb/csprng/catalog_admin/v1"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"

	tenantv1 "github.com/csprng/core/internal/grpc/pb/csprng/tenant/v1"
	webhookv1 "github.com/csprng/core/internal/grpc/pb/csprng/webhook/v1"
	"github.com/csprng/core/internal/journey"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/observability"
	"github.com/csprng/core/internal/openbao"
	"github.com/csprng/core/internal/passport"
	"github.com/csprng/core/internal/payments"
	"github.com/csprng/core/internal/policy"
	"github.com/csprng/core/internal/providerjourney"
	"github.com/csprng/core/internal/provision"
	"github.com/csprng/core/internal/session"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/golang-jwt/jwt/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	// Side-effect import: registers the "pg" database/sql driver.
	_ "github.com/uptrace/bun/driver/pgdriver"
	"github.com/uptrace/bun/migrate"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.27.0"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health/grpc_health_v1"
)

var log *zap.Logger

// mustListen creates a TCP listener on the given address. It exits on failure.
func mustListen(addr string) net.Listener {
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal("failed to listen", zap.String("addr", addr), zap.Error(err))
	}
	return lis
}

// ---------------------------------------------------------------------------
// OTEL tracer
// ---------------------------------------------------------------------------

// healthServer implements grpc_health_v1.HealthServer with a no-op Check.
type healthServer struct {
	grpc_health_v1.UnimplementedHealthServer
}

func (h *healthServer) Check(_ context.Context, _ *grpc_health_v1.HealthCheckRequest) (*grpc_health_v1.HealthCheckResponse, error) {
	return &grpc_health_v1.HealthCheckResponse{
		Status: grpc_health_v1.HealthCheckResponse_SERVING,
	}, nil
}

func initTracer(ctx context.Context, cfg *config.Config) (*sdktrace.TracerProvider, error) {
	exporter, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(cfg.OtelEndpoint),
		otlptracegrpc.WithInsecure(),
	)
	if err != nil {
		return nil, fmt.Errorf("create OTEL exporter: %w", err)
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName("csprng-core"),
			semconv.ServiceVersion("0.1.0"),
		)),
	)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))
	return tp, nil
}

// ---------------------------------------------------------------------------
// TKT-054 shutdown helpers
// ---------------------------------------------------------------------------

// defaultShutdownTimeout is the shared bound for the ordered drain
// (HTTP Shutdown + gRPC GracefulStop race). 10s preserves the
// pre-TKT-054 behaviour so existing shutdown tests hold.
const defaultShutdownTimeout = 10 * time.Second

// resolveShutdownTimeout returns the shared shutdown budget. The knob
// is env-only (CSPRNG_SHUTDOWN_TIMEOUT, fallback SHUTDOWN_TIMEOUT):
// config.Config lives in another package owned outside this slice's
// disjoint-file contract, so a cfg struct field would race ownership;
// the env var is read here at shutdown time. Accepts Go durations
// ("2s", "1500ms") and bare seconds ("3"). Empty/invalid/non-positive
// falls back to defaultShutdownTimeout.
func resolveShutdownTimeout() time.Duration {
	for _, key := range []string{"CSPRNG_SHUTDOWN_TIMEOUT", "SHUTDOWN_TIMEOUT"} {
		raw := strings.TrimSpace(os.Getenv(key))
		if raw == "" {
			continue
		}
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			return d
		}
		if secs, err := strconv.Atoi(raw); err == nil && secs > 0 {
			return time.Duration(secs) * time.Second
		}
	}
	return defaultShutdownTimeout
}

// readinessHandlerWithDrain wraps handleReadinessWithCheckers without
// changing its signature: once stopping flips (shutdown has begun),
// /readyz short-circuits to 503 degraded instead of reporting 200
// while the server is draining. The body keeps the readyResponse
// shape with a synthetic "shutdown" probe so dashboards parsing the
// services map keep working.
func readinessHandlerWithDrain(checkers []HealthChecker, stopping *atomic.Bool) fiber.Handler {
	inner := handleReadinessWithCheckers(checkers)
	return func(c fiber.Ctx) error {
		if stopping != nil && stopping.Load() {
			return c.Status(fiber.StatusServiceUnavailable).JSON(&readyResponse{
				Status: "degraded",
				Services: map[string]*probeResult{
					"shutdown": {Status: "fail", Latency: "0s", Error: "server is shutting down"},
				},
			})
		}
		return inner(c)
	}
}

// grpcStopper is the minimal stop surface stopGRPCGracefully needs.
// The narrow interface (not *grpc.Server) keeps the race helper
// unit-testable with a fake blocker per the Seam 1 injectable rule.
type grpcStopper interface {
	GracefulStop()
	Stop()
}

// stopGRPCGracefully races GracefulStop against timeoutCtx (the shared
// shutdown budget): GracefulStop blocks until in-flight RPCs finish,
// so without the race the bound would be fiction. On expiry it calls
// Stop to abort the remaining RPCs, then waits for the GracefulStop
// goroutine to return so no goroutine leaks.
func stopGRPCGracefully(s grpcStopper, timeoutCtx context.Context, logger *zap.Logger) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.GracefulStop()
	}()
	select {
	case <-done:
	case <-timeoutCtx.Done():
		if logger != nil {
			logger.Warn("gRPC graceful stop timed out; forcing stop")
		}
		s.Stop()
		<-done
	}
}

// ---------------------------------------------------------------------------
// Server entry point
// ---------------------------------------------------------------------------

// Deps is the injectable dependency set for RunWithDeps (TKT-053
// Seam 1). Zero values mean "build the production default": nil
// Checkers resolve to DefaultCheckers(cfg), a nil
// MembershipRepository triggers the best-effort openServerDB path,
// and a nil SearchPathSetter leaves tenant-scoped handlers on
// their own construction. The setter is carried here (reserved)
// so Seam 2 handlers can accept it from the server root instead
// of building it per-request; RunWithDeps does not consume it
// yet.
type Deps struct {
	// Checkers is the readiness probe set served at /readyz.
	// Nil selects DefaultCheckers(cfg).
	Checkers []HealthChecker

	// MembershipRepository powers the two-source B1 admin rule
	// in the JWT middleware. Nil selects the best-effort
	// openServerDB path (warn-and-continue with JWT-claim-only
	// authorizer when the DB is unreachable).
	MembershipRepository authz.MembershipRepository

	// SearchPathSetter is reserved for Seam 2 tenant-scoped
	// handlers. Carried, not yet consumed.
	SearchPathSetter db.SearchPathSetter

	// Enrollment, when non-nil, replaces the production enrollment
	// wiring (Bun directories over the server DB) with the caller's
	// instance — hermetic injection for tests (Seam 1). Nil builds
	// the production default from the opened DB handle (TKT-104).
	Enrollment *EnrollmentWiring

	// SignalAssertionKey, when non-nil, replaces the production live
	// Transit ensure+export-read for the Signal-assertion HMAC key
	// (TKT-138) with the caller's bytes — hermetic injection for
	// tests (Seam 1). Nil builds the production default: construct
	// the Transit client from cfg.OpenBaoAddr, ensure the
	// signal-assertion key exists, read it back, and abort boot
	// loudly (fail-closed) on any error.
	SignalAssertionKey []byte

	// Audit, when non-nil, injects a pre-built AuditLogger into the
	// gRPC servers (journey, record, enrollment) so provisioning
	// state transitions, record access, and enrollment events are
	// written to the signed audit trail. Nil disables structured
	// audit logging (legacy ad-hoc logging only).
	//
	// This logger targets the tenant-scoped audit_log (tenant_{slug}
	// schema). For journey handlers, the chicken-and-egg problem
	// (tenant schema does not exist during the call) is resolved by
	// injecting a PlatformAuditLogger via PlatformAudit instead —
	// both may be set simultaneously.
	Audit audit.AuditLogger

	// PlatformAudit, when non-nil, injects a pre-built AuditLogger
	// that writes to public.platform_audit_log for cross-tenant
	// lifecycle events (tenant.created, tenant.provisioning_started,
	// tenant.provisioning_completed). This logger uses the platform
	// Transit signing key (transit/keys/platform-audit-signing) and
	// is used by Journey handlers where the tenant schema may not yet
	// exist. Nil disables platform audit logging for the journey
	// service.
	PlatformAudit audit.AuditLogger

	// StripeWireRequest, when non-nil, unlocks the composed platform
	// Stripe construction at the composition root (TKT-316j/k seam,
	// extended by TKT-316g): WireStripe builds the per-account port
	// instances and the journey payment seams (Payment, Subscriptions)
	// plus the ordinary SaaS PlanConfirm binding from the platform leg.
	// Nil means construction is not exercised and the journey service
	// keeps its fail-closed defaults — the honest backend-absent state.
	// The request is assembled by Run() from the pinned platform-leg
	// custody venue (TKT-316g, 2026-11-15 custody rulings): prod always
	// binds the two user-authorised Transit paths, dev may populate the
	// two dev-only env names — names only, never values, never
	// committed. The pinned WireStripe guard order is unchanged (prod
	// refuses before the dev opt-in is consulted), and RunWithDeps never
	// assembles one itself — tests inject directly.
	StripeWireRequest *StripeWireRequest

	// TenantPaymentPorts, when non-nil, replaces the production tenant MoR
	// consumer-payment resolver with a caller-supplied carrier (hermetic
	// injection for tests). Nil builds the real resolver at the composition
	// root from DATABASE_URL + OPENBAO_ADDR + the platform audit logger;
	// a missing custody atom leaves the consumer RPCs fail-closed.
	TenantPaymentPorts TenantPaymentPortResolver

	// Cache, when non-nil, injects the pooled Valkey rate-limit
	// counter backend (TKT-163: internal/cache adapter over the
	// availability.Counter port). The field is interface-typed so
	// tests inject availability.InMemoryCounter (or
	// cache.DisabledCounter for explicit fail-closed) with no
	// network, and the pool lifecycle (Close) is owned here at
	// shutdown. Nil means unconfigured: every counter op is
	// unavailable, so consumers MUST treat a nil Cache as an error
	// source (deny downstream, never allow). RunWithDeps itself
	// does not construct a live client — the production entry point
	// Run does (cache.LoadConfigFromEnv → cache.Dial →
	// cache.NewRateLimitCounter) and passes the resolved counter
	// through this field. Tests inject directly; production boot
	// dials Valkey by design (fail-closed: deny on miss, never
	// allow).
	Cache availability.Counter

	// Availability, when non-nil, injects a fully wired availability
	// query service. Nil builds the production-shaped service from the
	// opened Bun handle + Cache. Tests normally inject the service so
	// they can use MemoryStore and InMemoryCounter without a database.
	Availability *availability.QueryService

	// AvailabilityStore and AvailabilityIdentityResolver are optional
	// server-side seams for the production-shaped service. The resolver
	// must derive provider/org ownership from authenticated membership
	// data; request fields never populate these values.
	AvailabilityStore            availability.Store
	AvailabilityIdentityResolver availability.IdentityResolver

	// AvailabilityScopeResolver is the tenant-scope seam the
	// availability store reads (TKT-291): it resolves the authenticated
	// tenant id into the tenant ROW's own schema name.
	//
	// Nil selects the production default — the same closure the gRPC
	// server's scope seam uses, over the same tenant directory — so the
	// long-lived HTTP-surface store and the composed search path resolve
	// the tenant row through ONE source. A resolver that fails, or a row
	// with no schema name, fails the read closed (ErrStoreUnavailable).
	AvailabilityScopeResolver availability.ScopeResolver

	// ProfileStore is the tenant-scoped provider-profile persistence
	// seam (TKT-050b). Carried by composition for the profile routes'
	// consumers (TKT-293/TKT-293b): the durable Bun store over the
	// providers table's profile columns.
	//
	// Nil selects the production build when a database handle is
	// available (the router over the tenant opener in
	// profile_wiring.go). With no database, development/test boots
	// with a nil store — consumers fail closed, and the in-memory
	// store is never constructed on this path, so it can never serve
	// production traffic — while a production boot without a
	// database-backed store is refused loudly (criterion D).
	ProfileStore authz.ProfileStore

	// AvailabilityAudit is an optional downstream sink for the service's
	// async sampled query audit queue. When nil, buildAvailabilityService
	// prefers the durable PlatformAudit logger and falls back to the
	// legacy tenant Audit logger; it never silently installs NopAuditSink.
	// Any injected sink is still wrapped in the bounded async queue.
	AvailabilityAudit availability.AuditSink

	// AvailabilityMetrics receives the Valkey counter-reset observation
	// and is exposed through /metrics when the production-shaped service
	// is built. Nil allocates one owned by the service.
	AvailabilityMetrics *availability.AsyncRateLimitMetrics

	// AvailabilityCursorSecret is the operator-supplied stable secret used
	// to derive the opaque cursor AEAD key. Production must provide a
	// value of at least 16 bytes; the wiring never silently substitutes a
	// process-random secret in production.
	AvailabilityCursorSecret []byte

	// AvailabilityCursorKeyID identifies the current cursor key in the
	// envelope. It is safe to expose to operators and must be stable for
	// the lifetime of a key.
	AvailabilityCursorKeyID string

	// AvailabilityCursorPreviousSecrets is the bounded overlap key ring
	// used during rotation. At most MaxCursorKeyOverlap previous keys are
	// accepted by the codec.
	AvailabilityCursorPreviousSecrets map[string][]byte

	// AvailabilityCursorEphemeral is an explicit test/development marker
	// permitting a random process-local cursor key when no secret is
	// supplied. It is ignored in production.
	AvailabilityCursorEphemeral bool

	// WorkflowClient, when non-nil, wires the Temporal client used by
	// the BookingGRPCServer to start BookingCreationWorkflow for
	// CreateBooking (TKT-188e). Nil disables the Temporal path and
	// the booking gRPC server is not registered.
	WorkflowClient client.Client

	// WebhookDecrypter injects the verify-time Transit decrypt seam for
	// the Stripe Webhooks ingress (TKT-316i). Nil at this cut: the
	// Transit path shape for the whsec is pinned at the endpoint-creation
	// lane (TKT-316ad), so no production wiring exists yet — the route
	// fails closed with the uniform refusal class on every delivery.
	// Tests inject the seam directly.
	WebhookDecrypter payments.WebhookSecretDecrypter

	// WebhookAttributionSink injects the decrypt-attribution sink
	// (payments.IntegrationAttributionSink) for the webhook ingress
	// (TKT-316i; AC6 receipt-before-wire). Nil fails closed with the
	// uniform refusal class on every delivery.
	WebhookAttributionSink payments.IntegrationAttributionSink
}

// Run starts the HTTP+gRPC server with production defaults.
// The provided context is used for cancellation and tracer shutdown.
//
// Thin compat wrapper over RunWithDeps: loads cfg from the
// environment and resolves every dependency to its production
// default. Existing callers and tests keep calling Run.
func Run(ctx context.Context) {
	cfg := config.LoadConfig()
	initLogger()
	deps := Deps{}
	deps.Cache = buildCacheCounter(ctx, cfg)
	// TKT-316i test seam: under APP_ENV=test (never any production posture),
	// wire the in-envelope decrypter + stderr attribution receipt so the
	// canned-envelope dispatch handshake can exercise the webhook route
	// end-to-end without Transit/OpenBao. Production posture wires nothing
	// here — the ingress refuses every delivery until TKT-316ad pins the
	// Transit path shape for the whsec.
	if strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "test") {
		deps.WebhookDecrypter = payments.TestPlainDecrypter{}
		if deps.WebhookAttributionSink == nil {
			deps.WebhookAttributionSink = payments.TestLoggingAttributionSink{}
		}
	}
	// TKT-316g custody: assemble the platform-leg Stripe venue at boot
	// when one exists. Prod binds the two user-authorised Transit paths
	// (never env, regardless of CSPRNG_STRIPE_DEV_WIRE — and the pinned
	// WireStripe guard still refuses construction in a prod process
	// before the dev opt-in is consulted). Dev assembles only when both
	// dev-only env names are present, and construction stays behind the
	// pinned dev opt-in. Absent or misconfigured custody stays nil —
	// the honest fail-closed default; the process still starts.
	deps.StripeWireRequest = assemblePlatformStripeWireRequest(cfg, nil)
	RunWithDeps(ctx, cfg, deps)
}

// coreCacheSlug is the Valkey key-namespace slug for the platform
// rate-limit counter (ADR-023: core service binds all counter keys
// under {slug}: — see cache.RateLimitKey). Platform-level, not
// tenant-scoped: tenant scoping happens per-key inside the adapter.
const coreCacheSlug = "csprng-core"

// initLogger creates the package-level zap logger from the DEBUG env
// var, mirroring RunWithDeps' convention. Called from Run before
// cache construction so buildCacheCounter can emit diagnostics.
// RunWithDeps re-initializes below (harmless — both write to stderr).
func initLogger() {
	var err error
	if os.Getenv("DEBUG") == "1" {
		log, err = zap.NewDevelopment()
	} else {
		log, err = zap.NewProduction()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create logger: %v\n", err)
		os.Exit(1)
	}
}

// buildCacheCounter constructs the production Valkey rate-limit counter
// for the platform-level availability limiter (TKT-163). Called from
// Run before RunWithDeps' logger initialization takes over.
//
// Failure behavior:
//   - Production: log.Fatal (os.Exit(1)) — Valkey must be reachable;
//     a missing/unreachable cache is a hard boot gate, not fail-open.
//   - Development: warn and return nil — RunWithDeps translates nil
//     Cache into an explicit fail-closed DisabledCounter (deny, never
//     allow).
func buildCacheCounter(ctx context.Context, cfg *config.Config) availability.Counter {
	cacheCfg, err := cache.LoadConfigFromEnv(coreCacheSlug)
	if err != nil {
		if isProductionEnvironment(cfg.Env) {
			log.Fatal("server: refusing production boot without a valid Valkey cache configuration", zap.Error(err))
		}
		log.Warn("server: Valkey cache configuration invalid; rate limiting will fail closed (deny)", zap.Error(err))
		return nil
	}
	client, err := cache.Dial(ctx, cacheCfg)
	if err != nil {
		if isProductionEnvironment(cfg.Env) {
			log.Fatal("server: refusing production boot: Valkey cache dial failed", zap.Error(err))
		}
		log.Warn("server: Valkey cache dial failed; rate limiting will fail closed (deny)", zap.Error(err))
		return nil
	}
	counter, err := cache.NewRateLimitCounter(client)
	if err != nil {
		if isProductionEnvironment(cfg.Env) {
			log.Fatal("server: refusing production boot: rate-limit counter construction failed", zap.Error(err))
		}
		log.Warn("server: rate-limit counter construction failed; rate limiting will fail closed (deny)", zap.Error(err))
		_ = client.Close()
		return nil
	}
	log.Info("server: Valkey rate-limit counter configured",
		zap.String("slug", cacheCfg.Slug),
		zap.Bool("valkey_dev_fallback", cacheCfg.UsingDevDefault))
	return counter
}

// ---------------------------------------------------------------------------
// TKT-070 Phase 1 auth wiring
// ---------------------------------------------------------------------------

// splitEnvList parses a comma-separated environment value into
// trimmed, non-empty entries. A missing/blank value yields nil so
// callers can distinguish "unset" (fall back to defaults) from
// "set" (explicit list, enforced as-is).
func splitEnvList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// mintTransitEnv opts the Core JWT mint path into OpenBao Transit
// asymmetric signing (TKT-289a).
const mintTransitEnv = "CSPRNG_MINT_TRANSIT"

// mintPubKeyTargets pairs each platform mint key with the Valkey key its
// public half is cached under for verifier provisioning (TKT-289a). One entry
// per credential class: ADR-037 gives each credential type its own keypair
// ("blast-radius isolation: a compromised bootstrap key does not compromise
// Core credential signing and vice versa"), so each has its own public key and
// its own cache entry. Every key named here is DECLARED in
// openbao/mint_signing.go and mapped from a kid in
// authz.mintTransitKeyForKid — the two lists are the same two keys, so no
// credential class is left without provisioned trust material.
var mintPubKeyTargets = []struct {
	keyName  string
	cacheKey string
}{
	{openbao.MintSigningKeyName, provision.MintPubKeyCacheKey},
	{openbao.MintBootstrapSigningKeyName, provision.MintBootstrapPubKeyCacheKey},
}

// bootMintTransitClient arms the Core JWT mint path and primes the
// verifier pub-key cache — boot-time only, no HTTP route (TKT-289a):
//
//  1. build the OpenBao Transit client (platform mount; OPENBAO_ADDR /
//     OPENBAO_TOKEN / OPENBAO_CACERT via the provision helper),
//  2. for EACH mint key (mintPubKeyTargets): ensure the non-exportable key
//     exists at transit/keys/<key-name> and read its latest SPKI public key
//     (PEM "PUBLIC KEY", stored verbatim — no re-serialization),
//  3. cache each public key in Valkey under its own well-known key for
//     verifier provisioning, and
//  4. return the client so MintConfig.Transit routes signing through
//     Transit instead of the HS256 secret.
//
// Opt-in and fail-closed in BOTH directions:
//
//   - Off (default) — production REFUSES to boot (the HS256
//     symmetric-secret residual lets any Core-assertion holder mint
//     accepted credentials; a silent fallback is forbidden), while
//     development keeps the legacy CSPRNG_JWT_SECRET mint path.
//   - On — every step must succeed: in production any failure aborts
//     boot loudly; in development it logs a warning and returns nil,
//     which leaves minting on the HS256 secret path (dev default) for
//     THIS boot only.
//
// Returns nil when minting is not armed; callers pass it to
// MintConfig.Transit as-is.
func bootMintTransitClient(env, openbaoAddr, valkeyAddr string) *openbao.TransitClient {
	if config.GetEnv(mintTransitEnv, "") != "1" {
		if isProductionEnvironment(env) {
			log.Fatal("server: refusing production boot on the HS256 mint fallback; set " + mintTransitEnv + "=1 to mint via OpenBao Transit (TKT-289a)")
		}
		return nil
	}
	prod := isProductionEnvironment(env)
	client, err := provision.NewOpenBaoTransitClient(openbaoAddr, 30*time.Second)
	if err != nil {
		if prod {
			log.Fatal("server: refusing production boot: mint transit client build failed", zap.Error(err))
		}
		log.Warn("server: mint transit client build failed; Core JWT minting falls back to the HS256 secret path (development only)", zap.Error(err))
		return nil
	}
	for _, target := range mintPubKeyTargets {
		pubKey, err := client.EnsureAndReadMintPublicKey(target.keyName)
		if err != nil {
			if prod {
				log.Fatal("server: refusing production boot: mint public key ensure/read failed",
					zap.String("key", target.keyName), zap.Error(err))
			}
			log.Warn("server: mint public key ensure/read failed; Core JWT minting falls back to the HS256 secret path (development only)",
				zap.String("key", target.keyName), zap.Error(err))
			return nil
		}
		// The store is bounded by its own dial budget (3s) plus this op
		// deadline: 10s mirrors the cache-plane op-timeout posture. The
		// Transit RPCs above are bounded by the client's own 30s HTTP
		// timeout instead, so no ambient deadline is needed.
		cacheCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err = provision.StorePubKeyInValkey(cacheCtx, valkeyAddr, target.cacheKey, pubKey)
		cancel()
		if err != nil {
			if prod {
				log.Fatal("server: refusing production boot: mint public key cache write failed",
					zap.String("valkey_key", target.cacheKey), zap.Error(err))
			}
			log.Warn("server: mint public key cache write failed; Core JWT minting falls back to the HS256 secret path (development only)",
				zap.String("valkey_key", target.cacheKey), zap.Error(err))
			return nil
		}
		log.Info("server: OpenBao mint public key cached for verifier provisioning",
			zap.String("key", target.keyName), zap.String("valkey_key", target.cacheKey))
	}
	return client
}

// newAuthService builds the Core JWT authority from the environment
// plus the Transit-read Signal-assertion HMAC key (TKT-138 Phase 1).
// Every trust-relevant value is configuration, never code — rotation
// and issuer changes need no rebuild:
//
//	CSPRNG_JWT_ISSUER    Core `iss` minted + trusted (default csprng-core)
//	CSPRNG_JWT_ISSUERS   Core issuer allowlist, comma-separated
//	                     (default: CSPRNG_JWT_ISSUER alone)
//	CSPRNG_JWT_AUDIENCE  Core `aud` minted + checked (default csprng-core)
//	CSPRNG_JWT_KID       Core mint `kid` (default phase1-hs256)
//	CSPRNG_JWT_SECRET    Core HS256 mint/verify secret (dev default)
//	CSPRNG_SIGNAL_ISSUERS Signal issuer allowlist, comma-separated
//	                     (default csprng-signal; Repair R5)
//	CSPRNG_SIGNAL_AUDIENCE Assertion `aud` Core expects
//	                     (default: the Core audience — assertions are
//	                     presented to Core)
//	CSPRNG_SIGNAL_KID    Signal assertion `kid` (default signal-phase1-hs256)
//	signalKey            Signal assertion HMAC bytes read back from
//	                     OpenBao Transit (mount transit/, key
//	                     signal-assertion) by the RunWithDeps boot
//	                     wiring BEFORE this constructor runs. It keys
//	                     BOTH Exchange secret slots (the HS256 KeyFunc
//	                     kid entry AND SignalHMACKey) — today's default
//	                     already keyed both from one value, so wiring
//	                     both from the Transit bytes preserves behavior
//	                     exactly while making Transit the single source.
//
// TKT-138 deprecation note (kept here so the env names stay
// discoverable): CSPRNG_SIGNAL_SECRET and CSPRNG_SIGNAL_HMAC_SECRET
// are NO LONGER READ for keying — Transit is now the source of the
// assertion trust root. The old "empty disables HMAC" path dies with
// the env read: with Transit bytes always present at boot, the HMAC
// envelope form is always enabled; disable semantics, if ever needed,
// become a future explicit flag, not an inherited accident.
//
//	CSPRNG_BOOTSTRAP_SECRET Bootstrap registration-session mint
//	                     secret (TKT-080; falls back to
//	                     CSPRNG_JWT_SECRET when unset — override
//	                     to rotate bootstrap minting
//	                     independently of Core JWTs)
//	CSPRNG_BOOTSTRAP_AUDIENCE Bootstrap `aud` minted + checked
//	                     (default csprng-bootstrap; must stay
//	                     distinct from CSPRNG_JWT_AUDIENCE)
//	CSPRNG_BOOTSTRAP_SESSION_TTL Bootstrap registration-session
//	                     lifetime, Go duration string (TKT-088;
//	                     default 30m — the prod default stands
//	                     whenever unset; dev.sh exports 8760h).
//	                     Empty, garbage, zero, or negative values
//	                     fail closed to 30m (never longer).
//
// TKT-289a mint wiring (see bootMintTransitClient for the full
// contract):
//
//	CSPRNG_MINT_TRANSIT  "1" turns the OpenBao Transit asymmetric
//	                     mint path on; production refuses to boot
//	                     without it, development keeps the legacy
//	                     HS256 secret path.
//	OPENBAO_ADDR         OpenBao server address (mirrors the
//	                     config.LoadConfig default,
//	                     https://localhost:8200).
//	OPENBAO_TOKEN        OpenBao Transit auth token.
//	OPENBAO_CACERT       OpenBao CA PEM path (fail-closed).
//	VALKEY_ADDR          host:port for the verifier pub-key cache
//	                     (mirrors config.LoadConfig, localhost:6380
//	                     TLS-only per TKT-091).
//
// Core JWT verification uses kid dispatch over the single-entry map
// {CSPRNG_JWT_KID: CSPRNG_JWT_SECRET} (fail-closed on unknown kid)
// while the middleware's AllowedIssuers enforces the allowlist —
// the two halves of the auth.md §1 MUST, wired from day one.
//
// signalKey must be non-empty: RunWithDeps guarantees this via the
// fail-closed Transit ensure+read (boot aborts before this runs when
// the trust root is unavailable). An empty key fails closed
// behaviorally (every assertion denies), never open.
func newAuthService(repo authz.MembershipRepository, signalKey []byte, cfgs ...*config.Config) *AuthService {
	// TKT-416f / ADR-017c D4: the access lifetime is a configured
	// value, never an inline literal at the mint call site. The
	// composition root passes the already-loaded config; hermetic
	// callers keep the two-argument form and get the same fail-closed
	// env-derived defaults through the house helper (no dotenv read).
	cfg := &config.Config{
		AccessTokenTTL:  config.GetDurationEnv("CSPRNG_ACCESS_TOKEN_TTL", authz.DefaultAccessTTL),
		RefreshTokenTTL: config.GetDurationEnv("CSPRNG_REFRESH_TOKEN_TTL", authz.DefaultRefreshTTL),
	}
	if len(cfgs) > 0 && cfgs[0] != nil {
		cfg = cfgs[0]
	}
	coreIssuer := config.GetEnv("CSPRNG_JWT_ISSUER", authz.DefaultCoreIssuer)
	coreAudience := config.GetEnv("CSPRNG_JWT_AUDIENCE", authz.DefaultCoreAudience)
	coreKid := config.GetEnv("CSPRNG_JWT_KID", authz.DefaultCoreKid)
	coreSecret := []byte(config.GetEnv("CSPRNG_JWT_SECRET", "csprng-dev-secret-do-not-use-in-prod"))

	signalIssuers := splitEnvList(config.GetEnv("CSPRNG_SIGNAL_ISSUERS", authz.DefaultSignalIssuer))
	signalAudience := config.GetEnv("CSPRNG_SIGNAL_AUDIENCE", coreAudience)
	signalKid := config.GetEnv("CSPRNG_SIGNAL_KID", authz.DefaultSignalKid)
	// TKT-138: BOTH Exchange secret slots key from the Transit-read
	// bytes (see doc comment above — env secret vars deprecated).

	// CoreIssuers defaults to the single minted issuer so a fresh
	// deployment enforces exactly what it mints; extending
	// CSPRNG_JWT_ISSUERS (comma-separated) rotates without a
	// rebuild. The middleware allowlist and the revoke handler
	// both consume this one list — Validate.ExpectedIssuer stays
	// empty so the allowlist is the single enforcement point.
	coreIssuers := splitEnvList(config.GetEnv("CSPRNG_JWT_ISSUERS", coreIssuer))

	// Bootstrap mint reuses the Core issuer (Core mints this
	// credential) but carries the dedicated bootstrap audience +
	// kid so it is never confusable with a Core JWT. The secret
	// falls back to the Core secret unless overridden — rotation
	// independence is configuration, never code.
	bootstrapSecret := []byte(config.GetEnv("CSPRNG_BOOTSTRAP_SECRET", config.GetEnv("CSPRNG_JWT_SECRET", "csprng-dev-secret-do-not-use-in-prod")))
	bootstrapAudience := config.GetEnv("CSPRNG_BOOTSTRAP_AUDIENCE", authz.DefaultBootstrapAudience)
	// Session lifetime, parsed once here and threaded into BOTH
	// halves together: the mint TTL below AND the registry
	// horizon. Threading only the mint would issue tokens whose
	// records purge in 30m (lookup miss → unbound → 403 again),
	// so the two must never drift. Fail-closed default 30m.
	bootstrapTTL := config.GetDurationEnv("CSPRNG_BOOTSTRAP_SESSION_TTL", authz.BootstrapSessionTTL)
	bootstrapSessions := authz.NewBootstrapRegistry()
	bootstrapSessions.SessionTTL = bootstrapTTL

	// TKT-289a: OpenBao Transit mint wiring. Opt-in via CSPRNG_MINT_TRANSIT
	// (fail-closed: production refuses the HS256 fallback; see the helper
	// doc). On success the mint key is ensured, its SPKI public key is
	// cached in Valkey for verifiers, and Mint.Transit routes signing
	// through the non-exportable Transit key.
	env := config.GetEnv("ENV", "development")
	mintTransit := bootMintTransitClient(env,
		config.GetEnv("OPENBAO_ADDR", "https://localhost:8200"),
		config.GetEnv("VALKEY_ADDR", "localhost:6380"))
	// TKT-289a: when the Transit mint path is armed the mint config carries
	// NO symmetric secret. The armed path must not hold the HS256 material
	// at all — the residual TKT-289/TKT-106z F21 closes is a HOLDER-SET
	// property, not only a code-path property — and MintClaims takes the
	// Transit branch whenever Transit is non-nil, so a nil Secret changes
	// nothing about behaviour while removing the key from the armed mint
	// surface. coreSecret is still read above and still keys the VERIFIER
	// map (Validate.KeyFunc) and the bootstrap credential's own config:
	// those are the verification side and the (still-HS256) bootstrap mint
	// path, both outside this ticket's mint-side migration.
	mintSecret := coreSecret
	if mintTransit != nil {
		mintSecret = nil
	}
	// TKT-309: the bootstrap mint rides the SAME armed Transit client
	// (same core-jwt-bootstrap keypair, ensured + cached by
	// bootMintTransitClient above). When armed the bootstrap config
	// carries NO symmetric mint secret, mirroring mintSecret above;
	// verification of new RS256 credentials goes through the
	// TKT-289b Valkey seam (core:pubkey-bootstrap), and HS256 remains
	// only as a legacy verify fallback for in-flight tokens minted
	// before this wiring landed.
	bootstrapMintSecret := bootstrapSecret
	if mintTransit != nil {
		bootstrapMintSecret = nil
	}
	var bootstrapVerificationKeyFunc func(kid string) (any, error)
	if mintTransit != nil {
		bootstrapVerificationKeyFunc = func(kid string) (any, error) {
			pem, err := provision.ReadPubKeyFromValkey(context.Background(), config.GetEnv("VALKEY_ADDR", "localhost:6380"), provision.MintBootstrapPubKeyCacheKey)
			if err != nil {
				return nil, err
			}
			return jwt.ParseRSAPublicKeyFromPEM(pem)
		}
	}
	return &AuthService{
		Exchange: authz.ExchangeConfig{
			AllowedIssuers:   signalIssuers,
			KeyFunc:          authz.KeyFuncForSecrets(map[string][]byte{signalKid: signalKey}),
			ExpectedAudience: signalAudience,
			SignalHMACKey:    signalKey,
		},
		Mint: authz.MintConfig{
			Issuer:   coreIssuer,
			Audience: coreAudience,
			Kid:      coreKid,
			Secret:   mintSecret,
			TTL:      cfg.AccessTokenTTL,
			Transit:  mintTransit,
			VerificationKeyFunc: (func() func(kid string) (any, error) {
				if mintTransit == nil {
					return nil
				}
				return func(kid string) (any, error) {
					cacheKey := provision.MintPubKeyCacheKey
					if kid == authz.DefaultBootstrapKid || kid == "bootstrap-phase1-hs256" {
						cacheKey = provision.MintBootstrapPubKeyCacheKey
					}
					pem, err := provision.ReadPubKeyFromValkey(context.Background(), config.GetEnv("VALKEY_ADDR", "localhost:6380"), cacheKey)
					if err != nil {
						return nil, err
					}
					return jwt.ParseRSAPublicKeyFromPEM(pem)
				}
			})(),
		},
		Validate: authz.ValidateConfig{
			ExpectedAudience: coreAudience,
			KeyFunc: func(kid string) (any, error) {
				if mintTransit == nil {
					// unarmed: HS256 path
					s, ok := map[string][]byte{coreKid: coreSecret}[kid]
					if !ok || len(s) == 0 {
						return nil, fmt.Errorf("authz: unknown kid %q", kid)
					}
					return s, nil
				}
				// armed: RS256/SPKI from Valkey
				cacheKey := provision.MintPubKeyCacheKey
				if kid == authz.DefaultBootstrapKid || kid == "bootstrap-phase1-hs256" {
					cacheKey = provision.MintBootstrapPubKeyCacheKey
				}
				pem, err := provision.ReadPubKeyFromValkey(context.Background(), config.GetEnv("VALKEY_ADDR", "localhost:6380"), cacheKey)
				if err != nil {
					return nil, err
				}
				return jwt.ParseRSAPublicKeyFromPEM(pem)
			},
		},
		CoreIssuers: coreIssuers,
		Repo:        repo,
		Denied:      authz.NewDenylist(),
		Seen:        authz.NewSeenJTIs(),
		Bootstrap: authz.BootstrapConfig{
			Issuer:              coreIssuer,
			Audience:            bootstrapAudience,
			Kid:                 authz.DefaultBootstrapKid,
			Secret:              bootstrapMintSecret,
			TTL:                 bootstrapTTL,
			Transit:             mintTransit,
			VerificationKeyFunc: bootstrapVerificationKeyFunc,
		},
		BootstrapSessions: bootstrapSessions,
	}
}

// signalAssertionKeySource is the minimal Transit surface the boot
// wiring needs (TKT-138): ensure the assertion key exists, read the
// latest version's bytes back. *openbao.TransitClient satisfies it;
// tests inject Deps.SignalAssertionKey bytes instead (Seam 1) so no
// test path touches live OpenBao.
type signalAssertionKeySource interface {
	EnsureAndReadSignalAssertionKey() ([]byte, error)
}

// compile-time assertion: *openbao.TransitClient implements signalAssertionKeySource.
var _ signalAssertionKeySource = (*openbao.TransitClient)(nil)

// loadSignalAssertionKey resolves the assertion trust root: the
// injected test bytes win (Seam 1 hermetic path); otherwise ensure +
// export-read from the live client. Errors fail closed — the caller
// aborts boot loudly.
func loadSignalAssertionKey(client signalAssertionKeySource) ([]byte, error) {
	return client.EnsureAndReadSignalAssertionKey()
}

// newAuthGRPCServer is the SINGLE production composition of the
// csprng.auth.v1 surface (TKT-070 / TKT-191 / TKT-202 / TKT-253).
// The composition root (RunWithDeps) and the composition test both
// call it, so the test pins the real wiring rather than a copy that
// can silently drift from it.
//
// TenantDBOpener is the tenant-schema handle seam the fetch/store
// legs (auth_grpc.go) resolve via the channel — without it both fail
// closed UNAVAILABLE ("no tenant opener wired").
//
// The opener receives a SCHEMA NAME, not a tenant id: all three auth
// call sites — fetch (auth_grpc.go:415), store (auth_grpc.go:633) and
// identity (auth_grpc.go:754) — pass the tenant directory row's
// res.SchemaName, which is `tenant_<slug>`. models.NewTenantDB would
// re-derive that through SchemaName→ValidateTenantID, whose charset
// rejects the underscore, so every production leg would fail closed
// ("tenant handle failed") even with the opener wired. The
// semantic-retrieval wiring passes an already-validated tenant id, so
// it is a DIFFERENT contract and keeps NewTenantDB.
//
// A nil opener leaves every channel-less flow untouched and fails a
// channeled one closed. cfg supplies the configured DSN and may be nil
// for a channel-less caller.
func newAuthGRPCServer(cfg *config.Config, authSvc *AuthService, tenantDir authz.TenantDirectory) *AuthGRPCServer {
	dsn := ""
	if cfg != nil {
		dsn = cfg.DatabaseURL
	}
	// TKT-416e: the durable row writer and the committed-state family
	// adapter are the real production seams, constructed from the loaded
	// DSN and tenant directory. A missing DSN/directory leaves both
	// fail-closed inside their own guards; no in-memory fake can reach
	// the production handler.
	writer := authz.NewPgAuthSessionWriter(dsn, tenantDir)
	scope := ""
	if tenantDir != nil {
		if slug := enrollmentDefaultSlug(); slug != "" {
			scope = authz.ChannelSchemaName(slug)
		}
	}
	families := authz.NewDurableRefreshFamily(scope, authz.NewPgRefreshFamilyBackend(dsn))
	// TKT-416f: the refresh leg's TTL and pinned audience come from
	// the already-loaded config — no duration literal here. An absent
	// config, service or TTL leaves the carrier unset, so every
	// pre-416f caller keeps the exact fields 1-6 response (fail-closed).
	var refreshIssue *authz.RefreshIssueConfig
	if cfg != nil && authSvc != nil && cfg.RefreshTokenTTL > 0 {
		refreshIssue = &authz.RefreshIssueConfig{
			Validate:        authz.RefreshExchangeValidate(authSvc.Validate),
			RefreshTokenTTL: cfg.RefreshTokenTTL,
		}
	}
	srv := &AuthGRPCServer{
		Svc:            authSvc,
		Tenants:        tenantDir,
		DefaultAppSlug: enrollmentDefaultSlug(),
		RefreshIssue:   refreshIssue,
		// schema = tenant directory row's res.SchemaName
		// (tenant_<slug>), NOT a tenant id — see the doc above.
		TenantDBOpener: func(schema string) (*bun.DB, error) {
			return models.NewSchemaScopedDB(dsn, schema)
		},
		AuthSessions: writer,
		AuthFamilies: families,
	}
	if authSvc != nil {
		// The refresh branch consumes the SAME real seams as the login
		// path; no production caller leaves Writer/Families nil.
		authSvc.Exchange.RefreshExchange = &authz.RefreshExchangeConfig{
			Validate: authz.RefreshExchangeValidate(authSvc.Validate),
			Denied:   authSvc.Denied,
			Seen:     authSvc.Seen,
			Families: families,
			Writer:   writer,
		}
	}
	return srv
}

// tenantDBOpener builds the composed search path's tenant-scoped handle
// seam (TKT-291).
//
// The resolution is CONSUMED, not discarded: the handle is opened with
// the tenant ROW's own schema_name, verbatim. The previous implementation
// resolved the row and threw the resolution away, then opened the handle
// with the literal tenant_<slug> — a placeholder that names no real
// schema, so provider_embeddings and the other tenant tables were
// invisible.
//
// The tenant id stays the IDENTITY key: it is what the directory is
// asked about, never what a resource is named after.
//
// A directory without the id-keyed capability (TenantIDDirectory is
// optional, TKT-191) fails closed with ErrEnrollmentUnavailable, so the
// caller degrades gracefully rather than silently querying the wrong
// schema.
func tenantDBOpener(ctx context.Context, databaseURL string, tenantDir authz.TenantDirectory) func(tenantID string) (*bun.DB, error) {
	return func(tenantID string) (*bun.DB, error) {
		// Resolve tenant ID → slug + schema (tenant_<slug>) via the
		// tenant directory.
		if td, ok := tenantDir.(authz.TenantIDDirectory); ok {
			scope, err := td.ResolveTenantByID(ctx, uuid.MustParse(tenantID))
			if err != nil {
				return nil, fmt.Errorf("resolve tenant by ID: %w", err)
			}
			// Use the tenant's own schema_name (tenant_<slug>), not
			// an ID-derived schema. This ensures search_path resolves
			// provider_embeddings, users, etc. in the correct schema.
			scoped, _ := models.NewSchemaScopedDB(databaseURL, scope.SchemaName)
			return scoped, nil
		}
		// Fallback: the tenant directory does not support ID resolution
		// (TenantIDDirectory is optional, TKT-191). Return an error so the
		// caller can handle it — e.g. return UNAVAILABLE so the search
		// endpoint degrades gracefully rather than silently querying the
		// wrong schema.
		return nil, authz.ErrEnrollmentUnavailable
	}
}

// RunWithDeps starts the HTTP+gRPC server with injected cfg and
// deps. A nil cfg loads from the environment. This is the
// Seam 1 injection point: tests pass fake HealthCheckers (no
// network) and an in-memory MembershipRepository to exercise the
// full wiring hermetically.
func RunWithDeps(ctx context.Context, cfg *config.Config, deps Deps) {
	var err error
	if cfg == nil {
		cfg = config.LoadConfig()
	}

	checkers := deps.Checkers
	if len(checkers) == 0 {
		checkers = DefaultCheckers(cfg)
	}

	if os.Getenv("DEBUG") == "1" {
		log, err = zap.NewDevelopment()
	} else {
		log, err = zap.NewProduction()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create logger: %v\n", err)
		os.Exit(1)
	}
	defer log.Sync()

	// TKT-409 slice 1: latch the single DEBUG gate from cfg.Debug, then
	// refuse boot FATALLY when DEBUG=1 is set in a production environment.
	// This is a GLOBAL gate (not the live-session trigger's venue gate) and
	// sits before every production gate and before any listener, relay or
	// consumer starts. `return` keeps an injected fatal recorder from
	// falling through into a partial service start; production's default
	// fatal exits the process before it is reached.
	configureDebugLogging(cfg)
	if reason := debugBootRefusalReason(cfg); reason != "" {
		debugBootFatal("server: refusing production boot with DEBUG=1", zap.String("reason", reason))
		return
	}

	// TKT-414a: attach the OTLP export leg to the package logger. The
	// level filter lives on the exported core, so DEBUG never leaves the
	// process. A missing/malformed endpoint or a failed exporter is a
	// boot gate: one generic diagnostic, no fallback, no warn-and-continue
	// (ADR-006a D7). The endpoint is the one Core already reads (R2).
	logSink, err := observability.NewLogSink(cfg.OtelEndpoint)
	if err != nil {
		fmt.Fprintln(os.Stderr, observability.BootDiagnostic)
		os.Exit(1)
		return
	}
	defer func() { _ = logSink.Close() }()
	otlpCore, ok := observability.CoreOf(logSink)
	if !ok {
		fmt.Fprintln(os.Stderr, observability.BootDiagnostic)
		os.Exit(1)
		return
	}
	log = log.WithOptions(zap.WrapCore(func(c zapcore.Core) zapcore.Core {
		return observability.TeeCore(c, otlpCore)
	}))

	// TKT-316o: the invite-accept decision is made in authz
	// (AcceptInvite), not in the ops edge. Wire the same core logger into
	// that path so the exact rejection is visible server-side; nil in
	// hermetic tests, where the core.accept.* helpers are no-ops.
	authz.SetAcceptLog(log)

	// Production cursor configuration is a boot invariant, not a
	// route-registration fallback. Validate it before opening external
	// dependencies so a missing/short stable secret cannot be hidden by
	// an unrelated startup failure.
	if isProductionEnvironment(cfg.Env) {
		if err := validateAvailabilityCursorForBoot(deps, cfg.Env); err != nil {
			log.Fatal("server: refusing production boot without a stable availability cursor secret", zap.Error(err))
		}
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	tp, err := initTracer(ctx, cfg)
	if err != nil {
		// Explicit ordered shutdown below closes the tracer; nil
		// here means "nothing to close".
		tp = nil
		log.Warn("OTEL tracer init failed, continuing without tracing", zap.Error(err))
	}

	// Dev-only AutoMigrate. Wired behind CSPRNG_AUTO_MIGRATE because
	// the migration runner mutates schema directly without producing
	// versioned SQL files; per docs/architecture/table-schemas.md and
	// the migrate CLI's role, production deploys apply migrations via
	// `core migrate up` and must never reach this path. The gate is
	// intentionally off-by-default; developers must opt in by setting
	// the env var, and CI / staging / production environments must
	// leave it unset.
	if os.Getenv("CSPRNG_AUTO_MIGRATE") == "1" {
		if err := runDevAutoMigrate(ctx, cfg.DatabaseURL); err != nil {
			log.Warn("dev AutoMigrate failed; continuing without schema sync",
				zap.Error(err))
		} else {
			log.Info("dev AutoMigrate complete (public schema)")
		}
	}

	// TKT-262a dev tenant backfill. Immediately after the
	// CSPRNG_AUTO_MIGRATE block it converges the default tenant's
	// schema (CSPRNG_DEFAULT_TENANT_SLUG) through the same models
	// pass the admin CLI calls. Dev-only: production refuses loudly
	// (unversioned DDL at boot is the migration-policy
	// anti-pattern; the CLI is the production door), and a dev
	// failure warns and continues — a dev convenience never blocks
	// boot.
	if cfg.DefaultTenantSlug != "" {
		if shouldRunDevTenantBackfill(os.Getenv("CSPRNG_AUTO_MIGRATE"), cfg.Env, cfg.DefaultTenantSlug) {
			if err := runDevTenantBackfill(ctx, cfg.DatabaseURL, cfg.DefaultTenantSlug); err != nil {
				log.Warn("dev tenant backfill failed; continuing without convergence",
					zap.String("slug", cfg.DefaultTenantSlug),
					zap.Error(err))
			} else {
				log.Info("dev tenant backfill complete",
					zap.String("slug", cfg.DefaultTenantSlug))
			}
		} else if isProductionEnvironment(cfg.Env) {
			log.Warn("dev tenant backfill skipped in production environment",
				zap.String("slug", cfg.DefaultTenantSlug))
		}
	}

	// TKT-054 readiness drain flag. Flipped the moment shutdown
	// begins (after the select below); the /readyz wrapper
	// short-circuits to 503 from then on.
	var stopping atomic.Bool

	app := fiber.New(fiber.Config{
		AppName:      "csprng/core",
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	})

	// TKT-054 recovery slice wiring: per-request panic recovery
	// first, before any route, so no handler can kill a worker.
	app.Use(Recovery())

	app.Get("/healthz", handleLiveness)
	app.Get("/readyz", readinessHandlerWithDrain(checkers, &stopping))

	// TKT-052 step 4: wire the JWT-claims middleware on the
	// B1 platform admin probe endpoint. The middleware
	// extracts the Bearer JWT, validates it against the
	// configured HS256 secret, and attaches a TenantContext
	// to the request's context.Context. The MembershipRepository
	// powers the two-source B1 admin rule (JWT claim OR repo
	// row). The repo handle is built from the same *sql.DB
	// pool the dev AutoMigrate used — sharing the pool keeps
	// connection management simple; if the pool is nil (DB
	// unavailable at startup), the middleware falls back to
	// JWT-claim-only authorizer.
	//
	// The DB-open attempt is best-effort: a missing DATABASE_URL
	// or an unreachable Postgres logs a warning and continues
	// with a nil repo. The server is still healthy from the
	// /healthz and /readyz perspectives; only the B1
	// admin-via-repo fallback path is unavailable. The
	// /readyz/admin endpoint's authz.RequireRole still works
	// against JWT-claim-only B1 grants, so a token that
	// already lists RoleB1PlatformAdmin can still pass.
	// /readyz/admin endpoint's authz.RequireRole still works
	// against JWT-claim-only B1 grants, so a token that
	// already lists RoleB1PlatformAdmin can still pass.
	//
	// Seam 1 injection: an explicitly provided
	// deps.MembershipRepository wins and the best-effort DB
	// open (plus B1 bootstrap, which needs the *sql.DB handle)
	// is skipped — the caller owns the repo lifecycle.
	// TKT-054: hoisted to function scope so the ordered shutdown
	// below can close the DB after the tracer (servers → tracer →
	// DB → logger). The deferred fallback covers early returns
	// before the ordered close; the ordered close nils the handle
	// so the fallback double-close is a no-op. Close errors are
	// ignored on both paths (best-effort pool teardown at exit).
	var serverDB *sql.DB
	defer func() {
		if serverDB != nil {
			_ = serverDB.Close()
		}
	}()
	repo := deps.MembershipRepository
	// recordStore serves the OPAQUE verifier records (TKT-070
	// A-narrow). It derives from the same pool as the membership
	// repo; nil (DB unavailable) fails every GetRecord closed
	// (UNAVAILABLE) — a missing store must never read as
	// "unknown user".
	var recordStore authz.OpaqueRecordStore
	// bunDBHandle is the shared Bun handle for the production stores
	// above plus the TKT-104 enrollment directories below. Hoisted (not
	// block-scoped) so the enrollment wiring reuses the same pool instead
	// of opening a second one; nil when the DB was unreachable.
	var bunDBHandle *bun.DB
	if repo == nil {
		var dbErr error
		if serverDB, dbErr = openServerDB(ctx, cfg.DatabaseURL); dbErr != nil {
			serverDB = nil
			log.Warn("server: failed to open DB for JWT middleware; B1 fallback disabled",
				zap.Error(dbErr))
			log.Warn("server: record store unavailable; OpaqueRecordService.GetRecord will fail closed")
		} else {
			db := bun.NewDB(serverDB, pgdialect.New())
			bunDBHandle = db
			repo = authz.NewBunMembershipRepository(db)
			recordStore = authz.NewBunOpaqueRecordRepository(db)

			// Bootstrap B1 platform admins from
			// CSPRNG_B1_ADMIN_USER_IDS. The list is
			// comma-separated UUIDs; an empty value skips
			// the bootstrap silently per the slice brief.
			if raw := os.Getenv("CSPRNG_B1_ADMIN_USER_IDS"); raw != "" {
				userIDs, parseErr := authz.ParseB1AdminEnv(raw)
				if parseErr != nil {
					log.Warn("server: CSPRNG_B1_ADMIN_USER_IDS parse failed",
						zap.Error(parseErr))
				} else if bootErr := authz.BootstrapB1Admins(ctx, db, userIDs); bootErr != nil {
					log.Warn("server: B1 admin bootstrap failed",
						zap.Error(bootErr))
				} else if len(userIDs) > 0 {
					log.Info("server: B1 admin bootstrap complete",
						zap.Int("count", len(userIDs)))
				}
			}
		}
	}

	// /readyz/admin requires B1 platform admin via the JWT
	// middleware. The endpoint is intentionally under a
	// separate path so the JWT middleware can be attached
	// only to the routes that need it (keeping /healthz,
	// /readyz, /metrics unauthenticated for probe tooling).
	//
	// TKT-070 Phase 1: the shared AuthService owns the Core JWT
	// authority (Signal-assertion exchange + revocation). It is
	// built once here so the AuthService gRPC server and the JWT
	// middleware share one denylist instance (exchange-time
	// revocation is only real when the minter, the revoker, and
	// the validator consult the same set).
	// TKT-138: Core owns the Signal-assertion HMAC key in OpenBao
	// Transit (mount transit/, key signal-assertion). Ensure it
	// exists (create if missing) and read the raw bytes back BEFORE
	// the auth authority below is built, so the assertion-exchange
	// path can never serve with a wrong or missing key. The client
	// construction mirrors newJourneyService (provision seam over
	// OPENBAO_TOKEN/OPENBAO_CACERT).
	//
	// Fail-LOUD (log.Fatal): this deliberately breaks this file's
	// warn-and-continue convention (DB, tracer, bootstrap) because
	// the assertion trust root must never boot wrong-keyed — a
	// silent fallback here would wedge every login while looking
	// healthy, the exact failure mode being removed. RunWithDeps
	// returns void, so loud means log.Fatal/exit inside boot.
	// Tests inject Deps.SignalAssertionKey (Seam 1) and never reach
	// the live path.
	signalKey := deps.SignalAssertionKey
	if signalKey == nil {
		transitClient, transitErr := provision.NewOpenBaoTransitClient(cfg.OpenBaoAddr, 30*time.Second)
		if transitErr != nil {
			log.Fatal("server: openbao transit client build failed; refusing to boot without the assertion trust root",
				zap.Error(transitErr))
		}
		liveKey, ensureErr := loadSignalAssertionKey(transitClient)
		if ensureErr != nil {
			log.Fatal("server: signal assertion key ensure/read failed; refusing to boot without the assertion trust root",
				zap.Error(ensureErr))
		}
		signalKey = liveKey
	}
	authSvc := newAuthService(repo, signalKey, cfg)

	// TKT-049b: Platform-level audit logger for cross-tenant lifecycle events.
	// Uses the platform Transit signing key (transit/keys/platform-audit-signing).
	// This must be created BEFORE the journey handler wiring because the
	// handler uses deps.PlatformAudit for tenant lifecycle events.
	if deps.PlatformAudit == nil && serverDB != nil {
		var transitClient *openbao.TransitClient
		tc, tErr := provision.NewOpenBaoTransitClient(cfg.OpenBaoAddr, 30*time.Second)
		if tErr != nil {
			log.Warn("server: platform audit transit client build failed; platform audit logging disabled",
				zap.Error(tErr))
		} else {
			transitClient = tc
		}
		if transitClient != nil {
			if ensureErr := transitClient.EnsurePlatformAuditSigningKey(); ensureErr != nil {
				log.Warn("server: platform audit signing key ensure failed; platform audit logging disabled",
					zap.Error(ensureErr))
			} else {
				if pLogger, pErr := audit.NewPlatformAuditLogger(serverDB, transitClient); pErr != nil {
					log.Warn("server: platform audit logger build failed; platform audit logging disabled",
						zap.Error(pErr))
				} else {
					deps.PlatformAudit = pLogger
				}
			}
		}
	}
	jwtConfig := JWTConfig{
		Validate:             authSvc.Validate,
		MembershipRepository: repo,
		AllowedIssuers:       authSvc.CoreIssuers,
		Denied:               authSvc.IsDenied,
	}
	adminChain := JWT(jwtConfig)
	app.Get("/readyz/admin", adminChain, handleAdminProbe)

	// The tenant directory — the tenant ROW's own id, slug and schema
	// name. It is hoisted here (it used to be built further down, next to
	// the gRPC server) because it is the ONE resolution source every
	// tenant-scoped consumer reads (TKT-291).
	var tenantDir authz.TenantDirectory
	if bunDBHandle != nil {
		tenantDir = authz.NewBunTenantDirectory(bunDBHandle)
	}

	// The tenant-scope resolver seam (TKT-291). ONE closure over the
	// tenant directory, consumed by every tenant-scoped consumer: the
	// availability stores, the enrichment path, and the tenant-scoped DB
	// opener. The values it returns are the tenant ROW's own schema name
	// and slug — never a name derived from the authenticated id, which is
	// the defect this seam exists to close.
	scopeResolver := func(ctx context.Context, tenantID string) (authz.TenantResolution, error) {
		td, ok := tenantDir.(authz.TenantIDDirectory)
		if !ok {
			// The directory does not support ID resolution
			// (TenantIDDirectory is optional, TKT-191). An
			// unresolvable scope is a denial, never an allow.
			return authz.TenantResolution{}, authz.ErrEnrollmentUnavailable
		}
		id, err := uuid.Parse(tenantID)
		if err != nil {
			return authz.TenantResolution{}, fmt.Errorf("resolve tenant by ID: %w", err)
		}
		return td.ResolveTenantByID(ctx, id)
	}
	// The availability HTTP surface holds the seam itself: its
	// long-lived store resolves per operation through the SAME
	// directory, under the same fail-closed default.
	if deps.AvailabilityScopeResolver == nil {
		deps.AvailabilityScopeResolver = scopeResolver
	}

	// TKT-153: register the availability query/direct-row surfaces on
	// the same validated JWT boundary. The service builder is
	// deliberately non-dialing; an absent Cache becomes an explicit
	// fail-closed counter rather than an allow-all limiter.
	availabilitySvc, availabilityAudit, availabilityMetrics := buildAvailabilityServiceForEnv(deps, bunDBHandle, cfg.Env)
	if availabilityAudit != nil {
		log.Warn("availability routes disabled: no durable audit sink configured")
	}
	// TKT-106v: the pipeline metrics handle — the deny-path counter's
	// instrument (ADR-018b Deferred #3).
	//
	// It is built over the GLOBAL meter provider. No MeterProvider is
	// installed anywhere in this tree, so the global provider is a no-op
	// and NewMetrics therefore never fails on it — the meter is never
	// nil. On an error the handle is SKIPPED: the error is logged, no
	// handle is assigned, and the /metrics route then serves the
	// availability writer alone.
	//
	// The SAME handle is installed in three seats below: the gRPC
	// server's Metrics field, the /metrics route, and the deny-path
	// write seam.
	pipelineMetrics, metricsErr := observability.NewMetrics(otel.GetMeterProvider().Meter(observability.MeterName))
	if metricsErr != nil {
		log.Error("server: pipeline metrics construction failed — the deny-path counter will not be observable",
			zap.Error(metricsErr))
	}
	app.Get("/metrics", func(c fiber.Ctx) error {
		return handleMetricsWithAvailability(c, availabilityMetrics, pipelineMetrics)
	})

	// TKT-070 auth surface: gRPC-only (csprng.auth.v1.AuthService on
	// :50051, registered below alongside grpc.health.v1). The Fiber
	// POST /api/v1/auth/validate + /revoke routes were retired — domain
	// auth on the external probe port contradicted the ADR-005 trust
	// boundary. No auth routes remain on HTTP; /healthz, /readyz,
	// /metrics stay unauthenticated for probe tooling.

	fiberHandler := adaptor.FiberApp(app)
	otelHandler := otelhttp.NewMiddleware("csprng-core")(fiberHandler)

	addr := fmt.Sprintf(":%s", cfg.Port)
	srv := &http.Server{
		Addr:         addr,
		Handler:      otelHandler,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	// gRPC server with OTEL instrumentation plus the TKT-054
	// recovery interceptors (panic → codes.Internal, connection
	// survives), the TKT-127 tenant context interceptor
	// (CSPRNG_DEFAULT_APP_SLUG → tenant_id for RLS on the OPAQUE
	// login path) and the TKT-106s JWT claims tenant interceptor
	// (Core bearer → authz + db tenant context, enforced method set
	// only).
	grpcAddr := fmt.Sprintf(":%s", cfg.GRPCPort)
	grpcServer := grpc.NewServer(
		grpc.StatsHandler(otelgrpc.NewServerHandler(
			otelgrpc.WithTracerProvider(otel.GetTracerProvider()),
		)),
		grpc.ChainUnaryInterceptor(
			// Recovery stays FIRST so a panic inside either tenant
			// interceptor is converted to codes.Internal rather than
			// killing the connection.
			UnaryRecoveryInterceptor(),
			// TKT-127: slug → tenant_id for RLS on the OPAQUE login
			// path. Unchanged by TKT-106s — enrollment resolution is
			// not this slice's business.
			NewTenantContextInterceptor(tenantDir),
			// TKT-106s: Core bearer JWT → the authz tenant context
			// Search reads (pipeline_wiring.go:91-93) PLUS the db/RLS
			// scope, for the enforced method set only. Config comes
			// from the SAME authSvc values the Fiber JWT middleware
			// consumes above, so both paths enforce one issuer
			// allowlist and one denylist.
			NewJWTClaimsTenantInterceptor(JWTClaimsInterceptorConfig{
				Validate:       authSvc.Validate,
				AllowedIssuers: authSvc.CoreIssuers,
				Denied:         authSvc.IsDenied,
				Enforced:       NewAvailabilityBookingSearchEnforcedMethodSet(),
				// TKT-332: anonymous SubmitEvidence slug → tenant id,
				// resolved in-process against public.tenants via
				// BunTenantStore.FindBySlug (never GetTenant, which
				// requires a bootstrap bearer the anonymous path
				// lacks). Not-found and any error both fail closed
				// to ("", false); the error is logged, never surfaced.
				// Amendment: when cfg.DefaultTenantSlug is set it takes
				// precedence over the Host slug (dev provided context).
				DefaultTenantSlug: cfg.DefaultTenantSlug,
				TenantSlugResolver: func(ctx context.Context, slug string) (string, bool) {
					if bunDBHandle == nil {
						return "", false
					}
					t, err := journey.NewBunTenantStore(bunDBHandle).FindBySlug(ctx, slug)
					if errors.Is(err, journey.ErrTenantNotFound) {
						return "", false
					}
					if err != nil {
						log.Warn("tenant slug resolution failed", zap.String("slug", slug), zap.Error(err))
						return "", false
					}
					return t.ID, true
				},
			}),
		),
		grpc.ChainStreamInterceptor(StreamRecoveryInterceptor()),
	)
	grpc_health_v1.RegisterHealthServer(grpcServer, &healthServer{})

	// TKT-070 Phase 1 follow-up: AuthService (csprng.auth.v1) on
	// :50051, mesh-internal only (ADR-005 trust boundary — never on
	// the external HTTP probe port). The shared AuthService built
	// above backs it so the exchanger, the revoker, and the JWT
	// middleware consult one denylist instance. Phase 3 owns the
	// Gateway dial of this endpoint; Web never dials Core directly.
	// TKT-191: the same directory the RLS interceptor above resolves
	// with now backs the IDENTITY channel: a request that presents an
	// opaque `tenant_id` is resolved through it to the row's own slug +
	// schema (F3 cross-check). Nil (no DB handle) leaves every
	// channel-less flow untouched and fails a channeled one closed.
	// TKT-202: DefaultAppSlug is the same single-app slug the enrollment
	// wiring resolves `putrecord` with, so a channel-LESS C-side login
	// derives the SAME tenant the write used — read and write agree by
	// construction rather than by two configurations happening to match.
	// TKT-253: the whole surface — Svc, Tenants, DefaultAppSlug AND
	// the TenantDBOpener seam the fetch/store legs (auth_grpc.go)
	// resolve via the channel (without it both fail closed UNAVAILABLE,
	// "no tenant opener wired") — is built by newAuthGRPCServer, so the
	// composition test pins this exact wiring instead of a copy.
	authGRPC := newAuthGRPCServer(cfg, authSvc, tenantDir)
	authv1.RegisterAuthServiceServer(grpcServer, authGRPC)

	// TKT-070 A-narrow: OpaqueRecordService
	// (csprng.signal.v1) on :50051, mesh-internal only (same
	// ADR-005 trust boundary as AuthService above — never on the
	// external HTTP probe port). Signal dials GetRecord with a
	// sub-only request; Core resolves sub→tenant→record
	// server-side. The store is nil when the DB was unreachable
	// at startup — the handler fails those calls closed
	// (UNAVAILABLE), never as found=false.
	//
	// TKT-104: the registered server routes C1 register writes
	// (email-shaped subs) through the enrollment unit (users +
	// membership + bound record triple) with entry-channel resolution
	// per enrollment_wiring.go; non-email subs keep the legacy
	// record-only write. deps.Enrollment overrides the production
	// wiring hermetically (Seam 1); nil builds Bun directories over
	// the shared pool with the CSPRNG_DEFAULT_APP_SLUG default.
	// TKT-191: same directory, same rule, on the record read — the two
	// identity surfaces share one channel resolution (see
	// tenant_channel_wire.go).
	recordSvc := newRecordService(repo, recordStore)
	recordSvc.Tenants = tenantDir
	if recordSvc.AllowPlaintext {
		log.Warn("server: CSPRNG_RECORD_ALLOW_PLAINTEXT=1 — record peer check permits plaintext (INTERIM dev-only, never in production)")
	}
	// TKT-396: one production capability codec, shared by the auto-release
	// mint (pjDeps.EnrollmentCapability) and the Enroll verify seam
	// (EnrollmentDeps.EnrollmentCapability). It derives its key from the
	// same CSPRNG_JWT_SECRET source as the Core JWT minter, domain-separated
	// so a capability can never be accepted as a session token. An unset
	// secret leaves the key empty and both halves fail closed; no key
	// material is logged or persisted.
	capabilityCodec := authz.NewJWTCapabilityCodec([]byte(config.GetEnv("CSPRNG_JWT_SECRET", "csprng-dev-secret-do-not-use-in-prod")), nil)
	enrollWire := deps.Enrollment
	if enrollWire == nil {
		// TKT-050a F1/F2: the solo routing record and the
		// anonymous-intake edge gate ride the production availability
		// ports built above: the async audit sink and the Valkey
		// counter. A typed-nil *AsyncAuditSink would be a non-nil
		// interface, so the conversion is guarded — without a durable
		// sink the solo path fails closed and the edge gate stays
		// unwired with the legacy Global/SubLimiter gates as the
		// defense (see newEnrollmentWiring); likewise a nil Cache
		// leaves the edge gate unwired rather than denying every
		// email enrollment.
		var soloSink availability.AuditSink
		if availabilityAudit != nil {
			soloSink = availabilityAudit
		}
		enrollWire = newEnrollmentWiring(bunDBHandle, recordStore, repo, enrollmentDefaultSlug(), soloSink, deps.Cache, capabilityCodec)
	}
	if enrollWire != nil {
		slug := enrollWire.DefaultAppSlug
		if slug == "" {
			slug = "(none — x-app-slug metadata only)"
		}
		log.Info("server: enrollment wiring active (C1 register routes through Enroll)",
			zap.String("default_app_slug", slug))
	} else {
		log.Warn("server: enrollment wiring unavailable; OpaqueRecordService serves the legacy record-only path")
	}
	// TKT-352e / ADR-041 D3: the production composition-root wiring of the
	// tenant-assertion carrier seams (deferred by TKT-352b, row 2026-11-12).
	// All four or none are set; the journey gate is fail-closed (Unavailable)
	// on any nil leg, so this stays an all-or-silent deployment state rather
	// than a partially-wired gate.
	var tenantAssertionDirectory authz.TenantDirectory
	if tenantDir != nil {
		tenantAssertionDirectory = tenantDir
	}
	var tenantAssertionIndexer authz.BlindIndexer
	if enrollWire != nil && enrollWire.BlindIndex != nil {
		tenantAssertionIndexer = enrollWire.BlindIndex
	}
	var tenantAssertionAnchors authz.BlindIndexUserResolver
	if bunRepo, ok := repo.(*authz.BunMembershipRepository); ok {
		tenantAssertionAnchors = bunRepo
	} else {
		log.Warn("server: membership repository is not the Bun production store; tenant assertion gate anchors stay unwired (fails closed Unavailable, by design)")
	}
	var tenantAssertionRoles authz.TenantRolesByUserIDStore
	if enrollWire != nil && enrollWire.Deps.TenantIdent != nil {
		if roles, ok := enrollWire.Deps.TenantIdent.(authz.TenantRolesByUserIDStore); ok {
			tenantAssertionRoles = roles
		} else {
			log.Warn("server: tenant identity store does not implement the assertion roles read; tenant assertion gate roles stay unwired (fails closed Unavailable, by design)")
		}
	}
	signalv1.RegisterOpaqueRecordServiceServer(grpcServer, withAudit(withEnrollment(&RecordGRPCServer{Svc: recordSvc, Audit: deps.PlatformAudit}, enrollWire), deps.PlatformAudit))

	// TKT-081: TenantJourneyService (csprng.tenant.v1) on :50051,
	// mesh-internal only (same ADR-005 trust boundary as AuthService
	// above — never on the external HTTP probe port). Thin adapter
	// over journey.Service (memstore stack; see newJourneyService):
	// the gateway translates REST↔gRPC and owns HTTP statuses, while
	// the bootstrap registry + mint config are shared with the
	// AuthService so bindings and validation never drift.
	journeySvc := newJourneyService(authSvc.BootstrapSessions, cfg, deps.PlatformAudit)
	// TKT-049b: terminal settle (provisioning_completed/failed) runs on a
	// detached context inside the journey executor; attach the platform
	// audit emission here where deps.PlatformAudit is in scope.
	attachJourneySettleAudit(journeySvc, deps.PlatformAudit)
	// TKT-316h: the plan-confirm seam writes its TenantPlanConfirmed /
	// TenantPlanConfirmedFailed rows strictly before the tenant-record
	// write; wire the same platform carrier here where it is in scope.
	journeySvc.PlanAudit = deps.PlatformAudit
	// TKT-316g: attach the platform sibling ports when the composed
	// construction seam unlocked and succeeded (dispatch-corrections
	// rulings 2 and 3). Unlocked construction sets journeySvc.Payment,
	// journeySvc.Subscriptions and the ordinary SaaS PlanConfirm binding;
	// anything else leaves the fail-closed defaults untouched (a nil
	// PlanConfirm selects FailClosedPlanConfirmSeam — every confirm
	// refuses, no verdict is fabricated). A refusal is class-named in the
	// warn line, never a value.
	// Run() assembles the platform-leg custody venue (TKT-316g custody
	// rulings) and passes it through deps.StripeWireRequest: dev binds
	// the dev venue when the names are present and the pinned opt-in is
	// set; a prod process always assembles the Transit-bound request but
	// the pinned guard refuses construction before the opt-in is
	// consulted; absent custody stays nil — the fail-closed defaults
	// stand. RunWithDeps itself never assembles one; tests inject
	// directly.
	if ok, werr := wireStripeJourney(ctx, journeySvc, deps.StripeWireRequest); werr != nil {
		log.Warn("server: stripe wiring refused; journey payment path stays fail-closed", zap.Error(werr))
	} else if !ok {
		log.Info("server: stripe wiring not unlocked; journey payment path stays fail-closed")
	}
	// TKT-277k: AcceptInvitation delegates to authz.AcceptInvite over
	// the production enrollment deps (nil when the enrollment wiring is
	// unavailable — the RPC then fails closed Unavailable).
	var acceptInviteFn func(ctx context.Context, token, email string, record []byte) (*authz.InviteAcceptResult, error)
	if enrollWire != nil {
		acceptDeps := enrollWire.Deps
		acceptInviteFn = func(ctx context.Context, token, email string, record []byte) (*authz.InviteAcceptResult, error) {
			return authz.AcceptInvite(ctx, acceptDeps, authz.InviteAcceptRequest{Token: token, Email: email, Record: record})
		}
	}
	// TKT-331j: DeclineInvitation delegates to authz.DeclineInvite
	// over the same production enrollment deps (nil when the
	// enrollment wiring is unavailable — the RPC then fails closed
	// Unavailable). The channel arrives pre-resolved from the
	// pending row's tenant slug (handler-side).
	var declineInviteFn func(ctx context.Context, ch authz.TenantChannel, token, email string) error
	if enrollWire != nil {
		declineDeps := enrollWire.Deps
		declineInviteFn = func(ctx context.Context, ch authz.TenantChannel, token, email string) error {
			return authz.DeclineInvite(ctx, declineDeps, ch, token, email)
		}
	}
	tenantv1.RegisterTenantJourneyServiceServer(grpcServer, &JourneyGRPCServer{Svc: journeySvc, Bootstrap: authSvc.Bootstrap, Audit: deps.PlatformAudit, PendingDB: bunDBHandle, AcceptInviteFn: acceptInviteFn, DeclineInviteFn: declineInviteFn,
		TenantAssertionDirectory: tenantAssertionDirectory,
		TenantAssertionIndexer:   tenantAssertionIndexer,
		TenantAssertionAnchors:   tenantAssertionAnchors,
		TenantAssertionRoles:     tenantAssertionRoles})

	// TKT-316o: PassportService (csprng.tenant.v1) on :50051,
	// mesh-internal only (same ADR-005 trust boundary as the other
	// domain services). apps/ops holds NO direct database access — the
	// ops edge reaches the 000057 passport substrate exclusively
	// through these four RPCs (2026-11-18 user ruling; the service is
	// new, never a widening of TenantJourneyService). Postgres access
	// lives in internal/passport and nowhere else. A nil DB handle
	// (serverDB unavailable) leaves the service registered but
	// fail-closed (UNAVAILABLE) per call, never unwired, never an
	// in-memory fallback (M-Record-Side ruling).
	passportStore := passport.NewStore(serverDB, log)
	tenantv1.RegisterPassportServiceServer(grpcServer, &PassportGRPCServer{Store: passportStore, Logger: log})
	webhookIngress := buildWebhookIngress(serverDB, deps)
	webhookv1.RegisterWebhookIngressServiceServer(grpcServer, &WebhookIngressGRPCServer{Ingress: webhookIngress})

	// TKT-316n Stage C-2a: CatalogAdminService
	// (csprng.catalog_admin.v1) on :50051, mesh-internal only (same
	// ADR-005 trust boundary as the other domain services). The ops
	// edge forwards the session-bound tenant-origin Save server-side;
	// the handler reuses the tenant-admin assertion gate (the SAME
	// four seams the TenantJourneyService carries — one resolution
	// serves authorization AND the tenancy binding) and commits
	// through internal/catalog.CommitOverrides (Stage C-1b, landed) —
	// never Stripe, all-or-nothing. A nil DB handle leaves the
	// service registered but fail-closed (UNAVAILABLE) per call,
	// never unwired; the assertion seams nil likewise fail closed.
	catalogadminv1.RegisterCatalogAdminServiceServer(grpcServer, &CatalogAdminGRPCServer{
		DSN:                cfg.DatabaseURL,
		AssertionDirectory: tenantAssertionDirectory,
		AssertionIndexer:   tenantAssertionIndexer,
		AssertionAnchors:   tenantAssertionAnchors,
		AssertionRoles:     tenantAssertionRoles,
	})

	// TKT-106j: SemanticRetrieval (csprng.search.v1) on :50051,
	// mesh-internal only (same ADR-005 trust boundary as AuthService
	// above — never on the external HTTP probe port). The server
	// receives {envelope, int8_vector, model_version} from the Python
	// P runtime and runs ANN retrieval over the tenant-scoped pgvector
	// index. Tenant isolation is structural: the tenant_id selects
	// the schema, and the query runs inside that schema.
	// TKT-106y (ADR-018b): the G→P embedding client. The dial is LAZY,
	// so an unreachable P never fails the startup — the composed search
	// degrades to an empty result with a notice instead.
	embeddingClient, embeddingConn, embeddingErr := newEmbeddingServiceClient(cfg.AIGRPCURL)
	if embeddingErr != nil {
		log.Error("server: embedding client construction failed — composed searches will degrade", zap.Error(embeddingErr))
	}

	searchv1.RegisterSemanticRetrievalServer(grpcServer, &SemanticRetrievalGRPCServer{
		EmbeddingClient: embeddingClient,
		// TKT-106v: the pipeline metrics handle — the SAME handle the
		// /metrics route renders. The orchestrator reads it back through
		// NewComposedSearchPipeline, so the per-stage instruments are
		// live in production too.
		Metrics: pipelineMetrics,
		// TKT-106v: the DENY-PATH WRITE SEAM. The composed Search
		// handler calls it exactly once on the authz gate's deny branch,
		// carrying the verified tenant id and the gate's INTERNAL cause.
		// The cause never reaches the caller (ADR-018b:47).
		DenyPathRecorder: func(ctx context.Context, tenantID, cause string) {
			pipelineMetrics.RecordDeniedSearch(ctx, tenantID, cause)
		},
		// TKT-106y: the scope seam the authz gate asserts against. It
		// resolves through the SAME tenant directory the TenantDBOpener
		// closure below uses, so the gate and the tenant-scoped read
		// resolve through ONE directory — a second directory would be a
		// second source of truth about the tenant.
		//
		// TKT-291: it is also the seam every tenant-scoped CONSUMER
		// reads (the availability store, the enrichment path), so the
		// tenant's slug reaches the resources named by it.
		ScopeResolver:  scopeResolver,
		TenantDBOpener: tenantDBOpener(ctx, cfg.DatabaseURL, tenantDir),
	})

	// ProviderReadService (csprng.provider.v1) on :50051, mesh-internal
	// only (same ADR-005 trust boundary as the other domain services).
	// Thin adapter over tenant-scoped provider + provider_settings reads:
	// only display_name, service_types, avatar_url, slot_duration_minutes
	// are projected; key material, KYC status, and org_id are never
	// emitted on this wire.
	providerv1.RegisterProviderReadServiceServer(grpcServer, &ProviderReadGRPCServer{
		TenantDBOpener: tenantDBOpener(ctx, cfg.DatabaseURL, tenantDir),
	})

	// TKT-293b: ProviderJourneyService (csprng.provider.v1) on :50051,
	// mesh-internal only (same ADR-005 trust boundary as the other
	// domain services). The ten wave-1 RPCs are on the JWT-claims
	// enforced method set, so tenancy arrives via the authz
	// TenantContext; the caller's provider row is subject-bound
	// (providers.user_id = claims.Subject). The store follows the
	// same precedence as the availability surface: the injected
	// deps.AvailabilityStore, else an availability.NewBunStore over
	// the already-open handle. A nil handle leaves the service
	// registered but fail-closed (UNAVAILABLE), never unwired.
	// TKT-331j: select the production durable ProfileStore BEFORE
	// the pjDeps literal so the wave-2 profile carrier
	// (providerjourney.Deps.Profiles) is wired at construction.
	// TKT-050b selection semantics unchanged: router over the same
	// tenant opener when a database handle is available; refuse a
	// production boot with no database-backed store (criterion D —
	// the no-infra mode never serves production). Carried on deps
	// for the profile routes' consumers (TKT-293/TKT-293b).
	profileStore, profileStoreErr := resolveProfileStore(deps.ProfileStore, bunDBHandle != nil, cfg.Env, tenantDBOpener(ctx, cfg.DatabaseURL, tenantDir))
	if profileStoreErr != nil {
		log.Fatal("server: refusing production boot without a durable profile store", zap.Error(profileStoreErr))
	}
	deps.ProfileStore = profileStore

	pjStore := deps.AvailabilityStore
	if pjStore == nil && bunDBHandle != nil {
		pjStore = availability.NewBunStore(bunDBHandle, deps.AvailabilityScopeResolver)
	}
	var pjDeps providerjourney.Deps
	{
		var store providerjourney.Store
		if pjStore != nil {
			store, _ = pjStore.(providerjourney.Store)
		}
		var blocks availability.BlockWriter
		if pjStore != nil {
			blocks, _ = pjStore.(availability.BlockWriter)
		}
		var overrides availability.OverrideWriter
		if pjStore != nil {
			overrides, _ = pjStore.(availability.OverrideWriter)
		}
		var settings interface {
			availability.SettingsReader
			availability.SettingsWriter
		}
		if pjStore != nil {
			settings, _ = pjStore.(interface {
				availability.SettingsReader
				availability.SettingsWriter
			})
		}
		var subject availability.SubjectProviderResolver
		if pjStore != nil {
			subject, _ = pjStore.(availability.SubjectProviderResolver)
		}
		// TKT-331h: build the seal seam ONCE at startup (never
		// per-request). A construction error leaves SealEmail
		// nil and SubmitEvidence fails closed (UNAVAILABLE).
		var sealEmail func(ctx context.Context, email string) (emailLookup string, encryptedEmail string, err error)
		if transitClient, tErr := openbao.NewTransitClient(openbao.TransitClientConfig{Addr: os.Getenv("OPENBAO_ADDR"), Token: os.Getenv("OPENBAO_TOKEN"), CACertPath: os.Getenv("OPENBAO_CACERT"), Timeout: 10 * time.Second}); tErr == nil {
			if blindSvc, bErr := openbao.NewBlindIndexService(); bErr == nil {
				sealEmail = func(ctx context.Context, normalized string) (string, string, error) {
					ciphertext, eErr := transitClient.EncryptEmail([]byte(normalized))
					if eErr != nil {
						return "", "", eErr
					}
					tag, bErr := blindSvc.BlindIndexEmailLookup(ctx, normalized)
					if bErr != nil {
						return "", "", bErr
					}
					return tag, ciphertext, nil
				}
			}
		}
		var tenantIndustry providerjourney.TenantIndustryReader
		if td, ok := tenantDir.(providerjourney.TenantIndustryReader); ok {
			tenantIndustry = td
		}
		pjDeps = providerjourney.Deps{
			Store:          store,
			Blocks:         blocks,
			Overrides:      overrides,
			Settings:       settings,
			Subject:        subject,
			Verification:   &providerjourney.BunVerificationWriter{},
			Engine:         policy.NewEngine(),
			OpenTenant:     tenantDBOpener(ctx, cfg.DatabaseURL, tenantDir),
			SealEmail:      sealEmail,
			TenantIndustry: tenantIndustry,
			// TKT-331j: wave-2 profile carrier over the TKT-050b store.
			Profiles: profileStore,
			// TKT-331 parent: empty-set automatic release.
			// SendApprovalLink is the production hook
			// (TKT-331k): it resolves the tenant from the
			// call's TenantContext, opens the tenant-scoped
			// handle through the same opener, and drives
			// journey.SendApprovalLink over the Bun
			// approval-send stores — so the auto-release
			// response carries the minted redemption token
			// in prod instead of an empty field. Nil
			// decrypt/mailer select the journey production
			// defaults (Transit decrypt, env-gated mailer).
			SendApprovalLink: providerjourney.NewProductionSendApprovalLink(tenantDBOpener(ctx, cfg.DatabaseURL, tenantDir), nil, nil),
			AutoRelease:      &providerjourney.BunAutoReleaseWriter{},
			// TKT-396: the same codec instance Enroll verifies with mints
			// the signed capability on the auto-release path; without it
			// the response's redemption-token slot stays byte-identical.
			EnrollmentCapability: capabilityCodec,
		}
	}
	providerv1.RegisterProviderJourneyServiceServer(grpcServer, providerjourney.NewService(pjDeps))

	// TKT-051j: register AvailabilityService.QuerySlots on the mesh-internal
	// gRPC server (:50051). The handler derives its caller from the authz
	// TenantContext the JWT-claims interceptor injects (QuerySlots is on its
	// enforced method set, see NewAvailabilityBookingSearchEnforcedMethodSet),
	// so the boundary is a single validated Core bearer JWT. When no durable
	// audit sink was available at boot the service is nil — QuerySlots fails
	// closed (codes.Unavailable) via the nil-service guard rather than being
	// left unwired.
	availv1.RegisterAvailabilityServiceServer(grpcServer, NewAvailabilityGRPCServer(availabilitySvc))

	// TKT-188e: BookingJourneyService (csprng.booking.v1) on :50051,
	// mesh-internal only (same ADR-005 trust boundary as the other domain
	// services). The handler runs BookingCreationWorkflow end-to-end via
	// the Temporal client when one is supplied; without a client or DB
	// handle the service is silently omitted (the gRPC method set is
	// enforced by the JWT interceptor and a missing server returns
	// UNIMPLEMENTED, not an internal error).
	var bookingWorker worker.Worker
	// TKT-207z: the live-session worker shares the booking Temporal client
	// but owns its own task queue (session.WorkflowTypeLiveSession).
	var liveSessionWorker worker.Worker
	// TKT-368a: the onboarding worker is a separate worker on a separate
	// namespace-bound client; both stop from the same tear-down below.
	var onboardingWorker worker.Worker
	if deps.WorkflowClient == nil && cfg.TemporalAddr != "" {
		// client.Dial is the non-deprecated entry point (NewClient
		// is kept only for backward compat; see SA1019 gate).
		temporalClient, tErr := client.Dial(client.Options{
			HostPort:  cfg.TemporalAddr,
			Namespace: "csprng-saga",
		})
		if tErr != nil {
			log.Fatal("server: Temporal client creation failed", zap.Error(tErr))
		}
		deps.WorkflowClient = temporalClient
	}
	// TKT-207ah: the live-session read service is the authoritative source
	// for the opaque participant pair. Declared outside the worker block so
	// the JetStream consumer can wire its narrow verifier from the SAME
	// service the workflow activities use; nil stays fail-closed when the
	// worker block is not entered.
	var liveSessionSvc *session.LiveSessionService
	if bunDBHandle != nil && deps.WorkflowClient != nil {
		// TKT-299: the booking store resolves the tenant schema through the
		// SAME row/directory-backed seam the bookingIdentityResolver
		// consumes below (deps.AvailabilityScopeResolver) — never a
		// derivation from the kid. The kid here is a tenant UUID; the
		// authoritative schema name is the tenants ROW's schema_name
		// column. The adapter resolves verbatim (the store owns the
		// empty/error classification), and the resolved schema value never
		// leaves this call path: kid names in error text are opaque ids
		// (ADR-039) and the schema string stays inside the store.
		bookingStore := booking.NewBunStore(bunDBHandle, booking.WithSchemaResolver(
			func(ctx context.Context, kid string) (string, error) {
				if deps.AvailabilityScopeResolver == nil {
					// Fail closed: no directory, no schema (mirrors the
					// bookingIdentityResolver's own nil-scope guard).
					return "", fmt.Errorf("booking: scope resolver not configured")
				}
				scope, err := deps.AvailabilityScopeResolver(ctx, kid)
				if err != nil {
					return "", fmt.Errorf("booking: resolve tenant scope for kid %s: %w", kid, err)
				}
				return scope.SchemaName, nil
			}))
		// TKT-156h dev deposit wiring
		// TKT-156h: the durable store needs a deposit expectation for A1's
		// amount assertion. In dev behind the explicit noop gate, attach the
		// deterministic in-process resolver and writer to this SAME store
		// value before it is handed to the saga service, the read service and
		// the advance selector. Production never enters this block and the
		// construction above stays byte-identical. Applying the exported
		// BunStoreOption functions to the already-built pointer is exactly
		// what NewBunStore does with them; no second store is constructed.
		if checkBookingPaymentNoopGate() == nil && !isProdBookingPaymentEnv() {
			devDeposits := NewDevDepositExpectation()
			booking.WithDepositResolver(devDeposits)(bookingStore)
			booking.WithDepositWriter(devDeposits.Set)(bookingStore)
		}
		// TKT-156h dev deposit wiring end
		// TKT-302 (ADR-039 D20b): the saga service gets the schedule-aware
		// production SlotChecker, wired by construction through
		// buildBookingSagaService. The checker store follows the same
		// precedence as buildAvailabilityServiceForEnv so the saga and the
		// slots endpoint read the same view: the injected
		// deps.AvailabilityStore, else an availability.NewBunStore over the
		// already-open handle.
		checkerStore := deps.AvailabilityStore
		if checkerStore == nil {
			checkerStore = availability.NewBunStore(bunDBHandle, deps.AvailabilityScopeResolver)
		}
		sagaSvc := buildBookingSagaService(bookingStore, checkerStore)

		// The READ leg is served by booking.NewService, not the saga service
		// (ADR-039 D6d: the saga has no Get). The readService satisfies the
		// bookingReader seam. The read-audit sink is wired here; the adapter's
		// GetBooking runs the D30e audit-capability precondition before store.Get.
		readSvc := booking.NewService(bookingStore)

		// Register and start the csprng-saga Temporal worker for the booking
		// creation saga. DisableRegistrationAliasing is required: the workflow
		// and activities are registered by string name (ActivityNamePrefix),
		// per workflow.go:89-94 and the header comment.
		bookingWorker = worker.New(
			deps.WorkflowClient, booking.WorkflowTypeCreate,
			worker.Options{DisableRegistrationAliasing: true},
		)
		booking.RegisterBookingCreationWorker(bookingWorker, sagaSvc)
		go func() {
			if wErr := bookingWorker.Run(nil); wErr != nil {
				log.Error("booking Temporal worker stopped", zap.Error(wErr))
			}
		}()

		// TKT-207z: the live-session saga worker. Same fail-closed schema
		// resolver as the booking store, same already-open DB handle, and
		// the same DisableRegistrationAliasing posture: both registrations
		// are string-named and must not resolve to a wrong binding.
		sessionSchemaResolver := func(ctx context.Context, kid string) (string, error) {
			if deps.AvailabilityScopeResolver == nil {
				return "", fmt.Errorf("live session: scope resolver not configured")
			}
			scope, err := deps.AvailabilityScopeResolver(ctx, kid)
			if err != nil {
				return "", fmt.Errorf("live session: resolve tenant scope: %w", err)
			}
			return scope.SchemaName, nil
		}
		grace, graceErr := session.GraceFromEnv()
		if graceErr != nil {
			// The product value is TBD; zero means immediate teardown. A
			// malformed value is never replaced with an invented literal.
			grace = 0
			log.Warn("server: live session grace period product value unavailable; using immediate teardown",
				zap.Error(graceErr))
		}
		liveSessionSvc = session.NewLiveSessionService(
			session.NewBunSessionStore(bunDBHandle, sessionSchemaResolver),
			session.NewBunBookingReader(bunDBHandle, sessionSchemaResolver, func() time.Duration { return grace }),
			// The payment lane owns money movement. Its exported trigger
			// port is plugged here when wired; until then every money
			// branch fails closed rather than moving funds without it.
			nil,
			&session.LogEventSink{EmitFunc: func(_ context.Context, event session.SessionEvent) error {
				log.Info("server: live.session lifecycle trigger",
					zap.String("kind", event.Kind), zap.String("tenant", event.TenantScope),
					zap.String("session", event.SessionID), zap.String("booking", event.BookingID))
				return nil
			}},
			session.WithLiveSessionConfig(session.LiveSessionConfig{GracePeriod: grace}),
		)
		liveSessionWorker = worker.New(
			deps.WorkflowClient, session.WorkflowTypeLiveSession,
			worker.Options{DisableRegistrationAliasing: true},
		)
		session.RegisterLiveSessionWorker(liveSessionWorker, liveSessionSvc)
		go func() {
			if wErr := liveSessionWorker.Run(nil); wErr != nil {
				log.Error("live session Temporal worker stopped", zap.Error(wErr))
			}
		}()

		// Production identity + read-audit seams (ADR-039 D25/D30a).
		identity := &bookingIdentityResolver{
			db:    bunDBHandle,
			scope: deps.AvailabilityScopeResolver,
		}
		auditSink := &readAuditSink{
			logger: log,
			audit:  deps.PlatformAudit,
		}

		tenantDir := tenantDir.(authz.TenantIDDirectory)

		bookingSrv := NewBookingGRPCServerWithSeams(sagaSvc, readSvc, identity, auditSink, tenantDir, adaptWorkflowClient(deps.WorkflowClient))
		// TKT-156e: the ONLY composition-root call to the dev-only advance
		// selector. It fails closed in production (no adapter, no timer
		// override) and requires CSPRNG_BOOKING_PAYMENT_NOOP=1 elsewhere.
		// In prod the refusal is expected and silent; outside prod a missing
		// opt-in or signing key is reported without blocking the server.
		adv, err := selectBookingPaymentAdvance(bookingSrv, bookingStore, deps.WorkflowClient)
		if err != nil && !isProdBookingPaymentEnv() {
			log.Warn("server: dev booking payment advance not wired; money path stays unchanged", zap.Error(err))
		}
		// TKT-156f: install the advance carrier only outside prod. In prod
		// the selector fails closed and returns a nil adapter, so the field
		// stays nil and the handler answers Unavailable even if the env
		// gate is bypassed.
		if !isProdBookingPaymentEnv() && adv != nil {
			bookingSrv.SetBookingPaymentAdvance(adv)
		}
		bookingv1.RegisterBookingJourneyServiceServer(grpcServer, bookingSrv)
		log.Info("server: booking journey service registered with Temporal workflow client")

		// TKT-307c / TKT-402: C-side consumer card-collection RPCs. Same
		// identity and tenant seams as the booking read path. The tenant is
		// MoR on the consumer charge: both Stripe verbs come from a tenant
		// account hop, never from the platform leg wired onto journeySvc.
		// The real resolver is composed here from the process DSN, the
		// OpenBao Transit client and the platform audit logger — no new env
		// name or Vault path. A missing atom leaves the carrier nil, so the
		// handlers refuse honestly with the generic envelope. Fake mode is
		// an explicit opt-in and is refused in production at construction.
		tenantPorts := deps.TenantPaymentPorts
		if tenantPorts == nil {
			transit, tcErr := provision.NewOpenBaoTransitClient(cfg.OpenBaoAddr, 30*time.Second)
			if tcErr != nil {
				log.Warn("server: tenant consumer payment custody unavailable (transit client); RPCs fail closed", zap.Error(tcErr))
			} else if built, bErr := NewTenantPaymentPortResolver(cfg.DatabaseURL, transit, deps.PlatformAudit); bErr != nil {
				log.Warn("server: tenant consumer payment custody unavailable (custody atom); RPCs fail closed", zap.Error(bErr))
			} else {
				tenantPorts = built
			}
		}
		consumerPaymentSrv, cpErr := NewConsumerPaymentGRPCServer(ConsumerPaymentConfig{
			Identity:    identity,
			TenantDir:   tenantDir,
			Read:        readSvc,
			Backend:     consumerPaymentBackendFromEnv(),
			TenantPorts: tenantPorts,
		})
		if cpErr != nil {
			log.Warn("server: consumer payment path refused; C-side checkout stays fail-closed", zap.Error(cpErr))
		} else {
			bookingv1.RegisterConsumerPaymentServiceServer(grpcServer, consumerPaymentSrv)
			log.Info("server: consumer payment service registered")
		}
	}

	// TKT-368a — the real onboarding execution substrate. The namespace is
	// read from the config seam (cfg.TemporalNamespace): never a literal at
	// the worker, never a dev fallback. An unreadable namespace or a failed
	// dial is FATAL — the process refuses to serve rather than silently
	// running the in-process stand-in as the live path (failure posture :66).
	if strings.TrimSpace(cfg.TemporalNamespace) == "" {
		log.Fatal("server: Temporal namespace unconfigured; refusing to serve (TKT-368a fail-closed)")
	}
	onboardingClient, dialErr := client.Dial(client.Options{
		HostPort:  cfg.TemporalAddr,
		Namespace: cfg.TemporalNamespace,
	})
	if dialErr != nil {
		log.Fatal("server: onboarding Temporal client dial failed", zap.String("namespace", cfg.TemporalNamespace), zap.Error(dialErr))
	}
	defer onboardingClient.Close()

	onboardingCfg := journey.TemporalWorkflowConfig{
		Namespace:    cfg.TemporalNamespace,
		TaskQueue:    journey.OnboardingTaskQueue,
		WorkflowType: journey.WorkflowName,
	}
	acts := &journey.Activities{Deps: journeySvc.TemporalDeps}
	acts.Deps.ApplyTransition = journeySvc.ApplyLifecycleTransition
	onboardingWorker = worker.New(
		onboardingClient, journey.OnboardingTaskQueue,
		worker.Options{DisableRegistrationAliasing: true},
	)
	journey.RegisterOnboardingWorker(onboardingWorker, acts)
	go func() {
		if wErr := onboardingWorker.Run(nil); wErr != nil {
			log.Error("server: onboarding Temporal worker stopped", zap.Error(wErr))
		}
	}()

	// Client swap at the invoke seam: both live ports are the Temporal
	// adapters. The in-process executor remains a test/dev fixture only and
	// is NO LONGER the completion handler's live path (AC4/AC14).
	temporalExec, execErr := journey.NewTemporalWorkflowExecutor(onboardingClient, onboardingCfg)
	if execErr != nil {
		log.Fatal("server: onboarding Temporal executor wiring failed", zap.Error(execErr))
	}
	temporalCarrier, carrierErr := journey.NewTemporalCarrier(onboardingClient, onboardingCfg, journey.OnboardingTaskQueue)
	if carrierErr != nil {
		log.Fatal("server: onboarding lifecycle carrier wiring failed", zap.Error(carrierErr))
	}
	journeySvc.Provisioner = &journey.WorkflowProvisionStarter{Exec: temporalExec}
	journeySvc.Exec = temporalExec
	journeySvc.Carrier = temporalCarrier
	// TKT-379: retry reconciliation reads the terminal provisioning result
	// through the same Temporal executor (GetWorkflow(provision-kind).Get).
	journeySvc.TerminalResults = temporalExec
	log.Info("server: onboarding Temporal worker + carrier wired (fail-closed namespace binding)",
		zap.String("namespace", cfg.TemporalNamespace), zap.String("task_queue", journey.OnboardingTaskQueue))

	// TKT-331q: ProviderActivated relay + consumer goroutines in this
	// process (durable consumer provider-activated-core on the PROVIDER
	// stream), reusing the already-built embedding gRPC client as the
	// generation seam. Best-effort startup: a nil DB handle or
	// unreachable NATS logs a warning and the server boots without them
	// (outbox rows stay unprocessed until the relay runs — delayed,
	// never lost).
	providerActivatedStop := startProviderActivated(ctx, cfg, bunDBHandle, embeddingClient, authSvc.Mint)

	// TKT-207ab: live-session trigger relay + durable consumer in this
	// process, registered beside the provider lane with the same already-open
	// DB handle, config and deferred teardown. The id-keyed tenant directory
	// is the F3 seam the consumer uses before any job write. The tenant
	// scope opener is built here from the already-loaded cfg.DatabaseURL
	// (same seam as provider_activated.go), so real deliveries run the
	// verified bun adapter chain rather than the test-only nil-opener
	// fail-closed branch.
	liveSessionDeps := liveSessionTriggerDepsForRun(cfg, tenantDir, liveSessionTriggerDeps{})
	// TKT-207ah: production participant re-verification rides the same
	// tenant-scoped LoadBooking service as the workflow, with no new read
	// path. A missing service leaves the verifier nil and the bridge
	// fail-closed (no presence signal).
	if liveSessionSvc != nil {
		liveSessionDeps.verifyPresenceParticipant = presenceVerifierFromService(liveSessionSvc)
	}
	liveSessionTriggerStop := startLiveSessionTrigger(ctx, cfg, bunDBHandle, adaptWorkflowClient(deps.WorkflowClient), nil, liveSessionDeps)

	// TKT-416b: the session revocation relay + durable consumer in this
	// process, registered beside the provider and live-session lanes with
	// the same config and deferred teardown. The deps builder fills the
	// real Postgres store and one-fresh-transaction-per-revoke factory
	// from the already-loaded cfg.DatabaseURL; production NATS and stream
	// operations run through startSessionBridge's own connection. No new
	// process, venue, DSN or numeric TTL is introduced.
	sessionDeps := sessionBridgeDepsForRun(cfg, tenantDir, authGRPC.AuthFamilies, sessionBridgeDeps{})
	sessionBridgeStop := startSessionBridge(ctx, cfg, authSvc, &sessionDeps)

	go func() {
		log.Info("gRPC server starting", zap.String("addr", grpcAddr))
		if err := grpcServer.Serve(mustListen(grpcAddr)); err != nil {
			log.Error("gRPC server error", zap.Error(err))
			cancel()
		}
	}()

	go func() {
		log.Info("HTTP server starting", zap.String("addr", addr))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("server error", zap.Error(err))
			cancel()
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(quit)
	select {
	case <-quit:
	case <-ctx.Done():
	}

	// TKT-054 ordered, bounded shutdown: stop accepting → drain
	// HTTP+gRPC under one shared budget → tracer → DB → logger.
	// Triggers stay ctx.Done + SIGINT/SIGTERM.
	//
	// Order matters: the readiness drain flag flips first so
	// /readyz fails while the drain is in progress; the HTTP and
	// gRPC drains share shutdownCtx (one budget, not two); the
	// tracer shuts down on a FRESH Background timeout ctx — the
	// Run ctx is cancelled by now, and reusing it would abort the
	// export flush (or hang on an expired deadline). The DB pool
	// closes after the tracer so late spans can still flush
	// against a live pool; log.Sync stays deferred so it runs
	// last and captures the whole shutdown.
	stopping.Store(true)
	log.Info("shutting down servers...")
	shutdownTimeout := resolveShutdownTimeout()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer shutdownCancel()

	httpErrCh := make(chan error, 1)
	go func() {
		httpErrCh <- srv.Shutdown(shutdownCtx)
	}()
	stopGRPCGracefully(grpcServer, shutdownCtx, log)
	if err := <-httpErrCh; err != nil {
		log.Error("HTTP server forced shutdown", zap.Error(err))
	}

	if tp != nil {
		tracerCtx, tracerCancel := context.WithTimeout(context.Background(), shutdownTimeout)
		if err := tp.Shutdown(tracerCtx); err != nil {
			log.Warn("tracer shutdown error", zap.Error(err))
		}
		tracerCancel()
	}

	// Availability audit delivery is asynchronous by design. Drain the
	// bounded queue before closing the DB/audit dependencies; a full or
	// slow downstream sink cannot hold the request path open.
	if availabilityAudit != nil {
		availability.AuditFlushTimeout(availabilityAudit)
		if err := availabilityAudit.Close(); err != nil {
			log.Warn("availability audit sink close error", zap.Error(err))
		}
	}

	// TKT-188e: stop the booking Temporal worker before closing the
	// DB pool it may still be draining work against.
	if bookingWorker != nil {
		bookingWorker.Stop()
	}
	// TKT-207z: stop the live-session worker before the DB pool closes.
	if liveSessionWorker != nil {
		liveSessionWorker.Stop()
	}
	// TKT-368a: same for the onboarding worker (separate namespace client).
	if onboardingWorker != nil {
		onboardingWorker.Stop()
	}

	// TKT-331q: close the ProviderActivated NATS connection after the
	// servers drain; the relay/consumer goroutines observe ctx
	// cancellation and exit before this runs.
	providerActivatedStop()
	// TKT-207ab: close the live-session trigger NATS connection after the
	// servers drain; its relay/consumer goroutines observe ctx cancellation.
	liveSessionTriggerStop()
	// TKT-416b: close the session bridge NATS connection after the other
	// lanes; its consumer observes the same ctx cancellation. No sibling
	// stop call is moved or reordered.
	sessionBridgeStop()

	if serverDB != nil {
		_ = serverDB.Close()
		serverDB = nil
	}
	// TKT-106y: the G→P embedding connection is process-owned, so it
	// closes with the other process-owned handles above.
	if embeddingConn != nil {
		_ = embeddingConn.Close()
	}
	// TKT-163: the injected cache pool (if any) closes with the
	// process-owned handles above. Best-effort teardown; Close
	// errors are ignored (cache pool teardown at exit).
	if deps.Cache != nil {
		_ = deps.Cache.Close()
	}
	log.Info("servers stopped")
}

// openServerDB opens a *sql.DB against the configured
// DATABASE_URL via pgdriver. The returned handle is
// caller-owned — Run() defers Close on the path that opens
// it. Errors are wrapped with context so the caller can log
// without unwrapping.
//
// We use sql.Open + PingContext rather than pgdriver.WithDSN
// directly because sql.Open defers the parse to the first
// connection (matching the migrate CLI's pattern in
// cmd/migrate/migrate.go). The DB handle is the substrate
// for the MembershipRepository and the B1 admin bootstrap;
// AutoMigrate / per-handle work uses the same pool via
// bun.NewDB on top of this *sql.DB.
func openServerDB(ctx context.Context, databaseURL string) (*sql.DB, error) {
	if databaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is not set")
	}
	sqldb, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	if err := sqldb.PingContext(ctx); err != nil {
		_ = sqldb.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	return sqldb, nil
}

// runDevAutoMigrate applies the public-schema models to the connected
// database via Bun's AutoMigrator. It is invoked only when the env gate
// CSPRNG_AUTO_MIGRATE=1 is set; see Run() for the gate's rationale.
//
// The function opens a fresh *bun.DB on each call rather than reusing
// the readiness probe connection, so a transient DB outage during the
// dev hot-reload does not cascade into the long-running server. Errors
// are returned wrapped so the caller can log with full context.
//
// Tenant-scoped models are intentionally excluded: the per-tenant shape
// lives in tenant_template (via migrations) and is materialised per
// tenant by models.EnsureTenantSchema, not by an O(tenants) AutoMigrate
// cycle on every server start.
// newAutoMigrateTempDir creates an ephemeral directory for Bun's
// AutoMigrator SQL files (TKT-086). Bun's AutoMigrator writes
// <timestamp>_<schema>_auto.{up,down}.sql via os.WriteFile into the
// migrations directory BEFORE applying, and defaults that directory to
// the caller's source dir when no directory option is set — which
// spammed a new file pair into apps/core/internal/server/ on every
// dev boot with a recurring diff. Pointing it at a temp dir keeps the
// repo clean while still letting bun write/apply/track normally.
// The caller must defer the returned cleanup.
func newAutoMigrateTempDir() (string, func(), error) {
	dir, err := os.MkdirTemp(os.TempDir(), "csprng-automigrate-*")
	if err != nil {
		return "", nil, fmt.Errorf("create automigrate temp dir: %w", err)
	}
	return dir, func() { _ = os.RemoveAll(dir) }, nil
}

// autoMigratorOptions builds the AutoMigrator options used by
// runDevAutoMigrate. Split out (rather than inlined) so unit tests can
// assert the wiring — ephemeral dir, never the source tree — without a
// live DB: option construction touches no network.
func autoMigratorOptions(dir string) []migrate.AutoMigratorOption {
	return []migrate.AutoMigratorOption{
		migrate.WithSchemaName("public"),
		migrate.WithModel(models.PublicModels()...),
		migrate.WithMigrationsDirectoryAuto(dir),
	}
}

// shouldRunDevTenantBackfill is the pure gate for the TKT-262a dev
// boot auto-backfill: it runs only when CSPRNG_AUTO_MIGRATE=1, a
// default slug is configured, and the environment is not
// production. Pure (no I/O, no globals) so unit tests can pin every
// arm of the gate.
func shouldRunDevTenantBackfill(autoMigrate, env, slug string) bool {
	return autoMigrate == "1" && slug != "" && !isProductionEnvironment(env)
}

// runDevTenantBackfill converges one tenant's schema at dev boot
// through the same models pass the admin CLI calls
// (models.EnsureTenantColumns — one implementation, two callers).
// It opens a fresh handle per call, mirroring runDevAutoMigrate, so
// a transient DB outage during dev hot-reload does not cascade
// into the long-running server. Errors are returned wrapped; the
// caller warns and continues — a dev convenience never blocks boot.
func runDevTenantBackfill(ctx context.Context, databaseURL, slug string) error {
	if databaseURL == "" {
		return fmt.Errorf("DATABASE_URL is not set")
	}
	sqldb, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer sqldb.Close()

	if err := sqldb.PingContext(ctx); err != nil {
		return fmt.Errorf("ping: %w", err)
	}

	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()

	return models.EnsureTenantColumns(ctx, db, slug)
}

func runDevAutoMigrate(ctx context.Context, databaseURL string) error {
	if databaseURL == "" {
		return fmt.Errorf("DATABASE_URL is not set")
	}
	sqldb, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer sqldb.Close()

	if err := sqldb.PingContext(ctx); err != nil {
		return fmt.Errorf("ping: %w", err)
	}

	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()

	// Ephemeral scratch dir for bun's generated *_auto.{up,down}.sql
	// files (TKT-086). Deferred best-effort RemoveAll: the Migrator
	// tracks applied state in the DB (bun_migrations table), so the
	// files are not needed after apply — and this dev path only ever
	// runs Migrate (up), never Rollback (down), which is the sole
	// consumer that would re-read them. Keeping them would reintroduce
	// accumulation (now in /tmp instead of the repo), so delete.
	autoDir, cleanup, err := newAutoMigrateTempDir()
	if err != nil {
		return err
	}
	defer cleanup()
	if log != nil {
		log.Debug("dev AutoMigrate using ephemeral migrations dir",
			zap.String("dir", autoDir))
	}

	am, err := migrate.NewAutoMigrator(db, autoMigratorOptions(autoDir)...)
	if err != nil {
		return fmt.Errorf("init auto-migrator: %w", err)
	}
	if _, err := am.Migrate(ctx); err != nil {
		return fmt.Errorf("apply auto-migrate: %w", err)
	}
	return nil
}
