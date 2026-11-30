package server

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/cache"
	"github.com/csprng/core/internal/config"
	"github.com/uptrace/bun"
	"go.uber.org/zap"
)

const (
	availabilityCursorSecretEnv    = "CSPRNG_AVAILABILITY_CURSOR_SECRET"
	availabilityCursorKeyIDEnv     = "CSPRNG_AVAILABILITY_CURSOR_KEY_ID"
	availabilityCursorEphemeralEnv = "CSPRNG_AVAILABILITY_CURSOR_EPHEMERAL"
	defaultAvailabilityCursorKeyID = "primary"
)

// buildAvailabilityService creates the production-shaped query service
// without dialing external infrastructure. Valkey construction remains an
// injected Deps.Cache concern (the route fails closed when nil), while
// the Bun store is safe to construct from the already-opened handle.
// The returned async sink is owned by RunWithDeps and drained at
// shutdown. A missing durable audit dependency disables this optional
// surface; it is never replaced with a silent no-op.
func buildAvailabilityService(deps Deps, db *bun.DB) (*availability.QueryService, *availability.AsyncAuditSink, *availability.AsyncRateLimitMetrics) {
	return buildAvailabilityServiceForEnv(deps, db, config.GetEnv("ENV", "development"))
}

func buildAvailabilityServiceForEnv(deps Deps, db *bun.DB, environment string) (*availability.QueryService, *availability.AsyncAuditSink, *availability.AsyncRateLimitMetrics) {
	metrics := deps.AvailabilityMetrics
	if metrics == nil {
		metrics = &availability.AsyncRateLimitMetrics{}
	}
	if deps.Availability != nil {
		// An injected service is still subject to the same construction
		// guard. This prevents Deps.Availability from becoming a bypass
		// around the durable/async audit requirement.
		if !deps.Availability.AuditReadyForProduction() {
			return nil, nil, metrics
		}
		return deps.Availability, nil, metrics
	}

	store := deps.AvailabilityStore
	if store == nil && db != nil {
		// The long-lived store holds the tenant-scope seam itself
		// (TKT-291): it resolves the authenticated tenant id into the
		// tenant ROW's own schema name per operation, through the same
		// tenant directory the composed search path reads. Without it
		// every read fails closed (ErrStoreUnavailable) — a schema is
		// never derived from the tenant id.
		store = availability.NewBunStore(db, deps.AvailabilityScopeResolver)
	}
	counter := deps.Cache
	if counter == nil {
		// Explicit fail-closed construction. A nil Counter is never
		// passed to the consumer, and no request is silently allowed.
		counter = &cache.DisabledCounter{}
	}
	limiter := availability.NewCallerLimiter(counter, nil, metrics)

	cursor, cursorErr := buildAvailabilityCursor(deps, environment)
	if cursorErr != nil {
		if log != nil {
			log.Warn("availability routes disabled: invalid cursor key configuration", zap.Error(cursorErr))
		}
		return nil, nil, metrics
	}

	var asyncAudit *availability.AsyncAuditSink
	if deps.AvailabilityAudit != nil {
		if isUnavailableAvailabilityAudit(deps.AvailabilityAudit) {
			return nil, nil, metrics
		}
		// Even an explicitly injected implementation is bounded by the
		// sampled, bounded worker queue. Production wiring therefore
		// cannot turn a slow synchronous sink into a per-request wait.
		asyncAudit = availability.NewAsyncAuditSink(deps.AvailabilityAudit, 256, 100)
	} else {
		// One precedence is deliberate: an explicit availability sink
		// wins; otherwise the platform logger wins over the legacy
		// fixed-tenant logger. The platform path carries tenant_id in
		// metadata, while the tenant logger supplies its own slug.
		var (
			logger   audit.AuditLogger
			platform bool
		)
		if deps.PlatformAudit != nil {
			logger = deps.PlatformAudit
			platform = true
		} else if deps.Audit != nil {
			logger = deps.Audit
		}
		if logger == nil {
			// Availability is an audited security surface. If neither
			// durable sink is available, leave the route unregistered
			// rather than pretending Nop emission is acceptable.
			return nil, nil, metrics
		}
		asyncAudit = availability.NewAsyncAuditSink(&availabilityAuditLoggerSink{logger: logger, platform: platform}, 256, 100)
	}
	service := availability.NewQueryService(availability.ServiceConfig{
		Store:             store,
		IdentityResolver:  deps.AvailabilityIdentityResolver,
		Limiter:           limiter,
		Cursor:            cursor,
		Audit:             asyncAudit,
		RequireAsyncAudit: true,
	})
	if !service.AuditReadyForProduction() {
		_ = asyncAudit.Close()
		return nil, nil, metrics
	}
	return service, asyncAudit, metrics
}

func buildAvailabilityCursor(deps Deps, environment string) (*availability.CursorCodec, error) {
	secret := append([]byte(nil), deps.AvailabilityCursorSecret...)
	if len(secret) == 0 {
		secret = []byte(config.GetEnv(availabilityCursorSecretEnv, ""))
	}
	keyID := strings.TrimSpace(deps.AvailabilityCursorKeyID)
	if keyID == "" {
		keyID = strings.TrimSpace(config.GetEnv(availabilityCursorKeyIDEnv, defaultAvailabilityCursorKeyID))
	}
	if keyID == "" {
		keyID = defaultAvailabilityCursorKeyID
	}
	if len(secret) < 16 {
		if isProductionEnvironment(environment) || !availabilityEphemeralAllowed(deps) {
			return nil, fmt.Errorf("availability cursor secret must be at least 16 bytes")
		}
		secret = make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return nil, fmt.Errorf("generate ephemeral availability cursor secret: %w", err)
		}
	}
	return availability.NewCursorCodecWithKeyRing(keyID, secret, deps.AvailabilityCursorPreviousSecrets)
}

func availabilityEphemeralAllowed(deps Deps) bool {
	return deps.AvailabilityCursorEphemeral || config.GetEnv(availabilityCursorEphemeralEnv, "") == "1"
}

func isProductionEnvironment(environment string) bool {
	switch strings.ToLower(strings.TrimSpace(environment)) {
	case "prod", "production", "staging":
		return true
	default:
		return false
	}
}

// validateAvailabilityCursorForBoot is the loud production gate. The
// regular builder still returns nil for a bad non-production test config,
// but a production process must not silently start with route-level cursor
// failure. RunWithDeps calls this before registering the optional surface.
func validateAvailabilityCursorForBoot(deps Deps, environment string) error {
	if deps.Availability != nil {
		if !deps.Availability.AuditReadyForProduction() {
			return fmt.Errorf("injected availability service lacks a durable async audit sink")
		}
		return nil
	}
	secret := append([]byte(nil), deps.AvailabilityCursorSecret...)
	if len(secret) == 0 {
		secret = []byte(config.GetEnv(availabilityCursorSecretEnv, ""))
	}
	if len(secret) >= 16 {
		keyID := strings.TrimSpace(deps.AvailabilityCursorKeyID)
		if keyID == "" {
			keyID = strings.TrimSpace(config.GetEnv(availabilityCursorKeyIDEnv, defaultAvailabilityCursorKeyID))
		}
		if keyID == "" {
			keyID = defaultAvailabilityCursorKeyID
		}
		if _, err := availability.NewCursorCodecWithKeyRing(keyID, secret, deps.AvailabilityCursorPreviousSecrets); err != nil {
			return err
		}
		return nil
	}
	if isProductionEnvironment(environment) || !availabilityEphemeralAllowed(deps) {
		return fmt.Errorf("availability cursor secret must be at least 16 bytes")
	}
	return nil
}

func isUnavailableAvailabilityAudit(sink availability.AuditSink) bool {
	switch value := sink.(type) {
	case availability.NopAuditSink, *availability.NopAuditSink:
		return true
	case availability.DenialSinkAdapter:
		return value.Full == nil
	case *availability.DenialSinkAdapter:
		return value == nil || value.Full == nil
	default:
		return false
	}
}

// availabilityAuditLoggerSink adapts availability's narrow, fingerprinted
// event to the existing signed/transactional audit logger. It forwards
// every outcome (success, denied, rejected, and rate events); the old
// bookingconfig denial-only adapter remains available for older callers
// but is not the production availability default.
type availabilityAuditLoggerSink struct {
	logger   audit.AuditLogger
	platform bool
}

func availabilityAuditMetadata(event availability.AuditEvent, platform bool) map[string]any {
	metadata := map[string]any{}
	if event.Kid != "" {
		metadata["scope_hash"] = event.Kid
	}
	if platform {
		// PlatformAuditLogger extracts tenant_id from metadata when it
		// writes public.platform_audit_log. TenantID is a routing field,
		// separate from the fingerprinted Kid; the fallback keeps direct
		// adapter tests/events non-NULL without weakening the service path.
		tenantID := event.TenantID
		if tenantID == "" {
			tenantID = event.Kid
		}
		if tenantID != "" {
			metadata["tenant_id"] = tenantID
		}
	}
	return metadata
}

func (s *availabilityAuditLoggerSink) Record(event availability.AuditEvent) {
	if s == nil || s.logger == nil {
		return
	}
	event = availability.SanitizeAuditEvent(event)
	action := event.Action
	if action == "" {
		action = "availability.audit"
	}
	resourceType := event.ResourceType
	if resourceType == "" {
		resourceType = "availability"
	}
	resourceID := event.ResourceID
	if resourceID == "" {
		resourceID = "availability"
	}
	actorType := audit.ActorTypeUser
	if event.Role == "system" {
		actorType = audit.ActorTypeSystem
	}
	outcome := event.Outcome
	if outcome == "" {
		outcome = "success"
	}
	opts := []audit.Option{audit.WithOutcome(outcome)}
	if event.Reason != "" && outcome != "success" {
		opts = append(opts, audit.WithFailureReason(event.Reason))
	}
	metadata := availabilityAuditMetadata(event, s.platform)
	if len(metadata) > 0 {
		opts = append(opts, audit.WithMetadata(metadata))
	}
	if err := s.logger.Log(context.Background(), action,
		audit.Actor{Type: actorType, ID: event.ActorID},
		audit.Resource{Type: resourceType, ID: resourceID}, opts...); err != nil && log != nil {
		// AuditSink cannot return an error without making the request
		// path synchronous. Keep the failure observable while the async
		// queue continues to bound request latency.
		log.Error("availability audit emission failed", zap.String("action", action), zap.Error(err))
	}
}
