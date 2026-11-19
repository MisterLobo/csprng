// Decrypt-attribution receipt for the Stripe Webhooks lane (TKT-316i;
// F-12/B-3/S-5 pins; AC6). This adapter forwards one
// payments.IntegrationAttribution onto the house audit pipeline as
// action IntegrationAttribution — public.platform_audit_log via
// PlatformAuditLogger (or any AuditLogger), the repo-discoverable house
// emission path, the ActionTenantUnwrapOp receipt pattern.
//
// Pinned payload (closed allowlist; nothing else is emitted):
//   - lane             — "tenant" | "platform" (closed set)
//   - scope            — the tenant lane: the opaque public.tenants.id
//     (never a slug); the platform lane: "platform"
//   - integration_type — "stripe" (closed set at this cut)
//   - event_id         — the provider event id (evt_*); 1-255 bytes of
//     [A-Za-z0-9._-]; never body bytes, never a secret
//
// Plaintext key material and body bytes are never accepted here: the
// struct has no field for them. A decrypt that cannot be receipted is
// never acknowledged by the caller (receipt-before-wire: the payments
// seam refuses the delivery on sink error — no 200, no dedup row).
package audit

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/csprng/core/internal/payments"
)

// integrationAttributionLane is the closed lane set.
var integrationAttributionLanes = map[string]struct{}{
	"tenant":   {},
	"platform": {},
}

// integrationAttributionType is the closed integration set at this cut.
var integrationAttributionTypes = map[string]struct{}{
	"stripe": {},
}

// integrationScopePattern pins the scope grammar: the opaque
// public.tenants.id (uuid) or the literal "platform".
var integrationScopePattern = regexp.MustCompile(`^([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}|platform)$`)

// integrationEventIDPattern pins the event id grammar (provider event
// ids: evt_*-class tokens). No whitespace, no control bytes, no
// structure characters beyond [._-].
var integrationEventIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,255}$`)

// IntegrationAttributionSink forwards decrypt receipts onto an
// AuditLogger. Logger is required; a nil Logger fails closed (every
// call errors — the caller refuses the delivery).
type IntegrationAttributionSink struct {
	Logger AuditLogger
}

// compile-time pin: the sink satisfies the payments seam exactly.
var _ payments.IntegrationAttributionSink = IntegrationAttributionSink{}

// WriteIntegrationAttribution writes exactly one attribution row for
// one decrypt-at-verify-time. It refuses (non-nil error, zero rows) on
// any pinned-payload violation.
func (s IntegrationAttributionSink) WriteIntegrationAttribution(ctx context.Context, row payments.IntegrationAttribution) error {
	if s.Logger == nil {
		return errors.New("audit: integration attribution requires a non-nil AuditLogger")
	}
	if err := validateIntegrationAttribution(row); err != nil {
		return err
	}
	return EmitIntegrationAttribution(ctx, s.Logger, row)
}

// validateIntegrationAttribution fail-closes on any field outside the
// pinned payload. No partial writes: a violation emits nothing.
func validateIntegrationAttribution(row payments.IntegrationAttribution) error {
	if _, ok := integrationAttributionLanes[row.Lane]; !ok {
		return fmt.Errorf("audit: integration_attribution lane %q is outside the closed set", row.Lane)
	}
	if !integrationScopePattern.MatchString(row.Scope) {
		return errors.New("audit: integration_attribution scope is outside the pinned grammar")
	}
	// Lane/scope coherence: tenant lane carries a uuid scope; platform
	// lane carries the literal "platform".
	if row.Lane == "tenant" && row.Scope == "platform" {
		return errors.New("audit: integration_attribution tenant lane carries the platform scope")
	}
	if row.Lane == "platform" && row.Scope != "platform" {
		return errors.New("audit: integration_attribution platform lane carries a tenant scope")
	}
	if _, ok := integrationAttributionTypes[row.IntegrationType]; !ok {
		return fmt.Errorf("audit: integration_attribution integration_type %q is outside the closed set", row.IntegrationType)
	}
	if !integrationEventIDPattern.MatchString(row.EventID) {
		return errors.New("audit: integration_attribution event_id is outside the pinned grammar")
	}
	return nil
}

// integrationAttributionMetaKeys is the exact closed allowlist for this
// class's signed metadata. Nothing else may ride an
// integration_attribution row.
var integrationAttributionMetaKeys = map[string]struct{}{
	"lane":             {},
	"scope":            {},
	"integration_type": {},
	"event_id":         {},
}

// EmitIntegrationAttribution writes one attribution row via logger. It
// re-validates the closed payload and emits nothing on violation.
func EmitIntegrationAttribution(ctx context.Context, logger AuditLogger, row payments.IntegrationAttribution) error {
	if logger == nil {
		return errors.New("audit: EmitIntegrationAttribution requires a non-nil AuditLogger")
	}
	if err := validateIntegrationAttribution(row); err != nil {
		return err
	}
	md := map[string]interface{}{
		"lane":             row.Lane,
		"scope":            row.Scope,
		"integration_type": row.IntegrationType,
		"event_id":         row.EventID,
	}
	for k := range md {
		if _, ok := integrationAttributionMetaKeys[k]; !ok {
			return fmt.Errorf("audit: integration_attribution metadata key %q is outside the pinned payload", k)
		}
	}
	return logger.Log(ctx, ActionIntegrationAttribution,
		Actor{Type: ActorTypeService, ID: "stripe-webhook"},
		Resource{Type: row.IntegrationType, ID: row.EventID},
		WithOutcome("success"), WithMetadata(md))
}
