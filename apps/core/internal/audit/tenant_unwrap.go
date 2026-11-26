// Per-unwrap custody receipt for the market-mint lane (TKT-316n;
// M-UnwrapClass, security ruling 2026-11-17). This adapter forwards one
// payments.MarketUnwrapAuditRow onto the house audit pipeline as action
// ActionTenantUnwrapOp — public.platform_audit_log via PlatformAuditLogger
// (or any AuditLogger), the repo-discoverable house emission path.
//
// Pinned payload (closed allowlist; nothing else is emitted):
//   - tenant_id      — the opaque public.tenants.id; never a slug
//   - kid            — the full market kid `tenant/{tid}/kek/market/v{n}`;
//     log-safe by contract; never material
//   - verdict        — { unwrapped | unwrap-refused } — closed, mask-only
//   - scope          — "tenant_market" (constant)
//   - policy_version — "auction_shape_v1" (the ratified literal; refusing
//     anything else fail-closed is deliberate)
//   - tag            — the closed callsite tag set (M-TagCeiling ruling
//     2026-11-17: market-mint | market-verify | market-reconcile, plus
//     consumer-payment added by TKT-402 for the tenant MoR unwrap, one
//     tag per row)
//
// Plaintext is never accepted here: the struct has no field for it. An
// unwrap that cannot be receipted is never granted by the caller
// (internal/payments/market_port.go:unwrapKey is fail-closed on sink error).
package audit

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/csprng/core/internal/payments"
)

// tenantUnwrapMarketKIDPattern re-pins the full market kid grammar at the
// audit boundary (dual enforcement with internal/payments/market_port.go's
// marketKidPattern and internal/openbao/market_unwrap.go's
// marketUnwrapKidPattern). A kid outside it is refused, never emitted.
var tenantUnwrapMarketKIDPattern = regexp.MustCompile(`^tenant/[A-Za-z0-9_-]{1,64}/kek/market/v[1-9][0-9]{0,6}$`)

// tenantUnwrapMarketScope pins the scope literal for this class.
const tenantUnwrapMarketScope = "tenant_market"

// tenantUnwrapPolicyVersion pins the ratified policy literal for this
// class (auction_shape_v1). Emitting any other literal under
// ActionTenantUnwrapOp is refused fail-closed.
const tenantUnwrapPolicyVersion = "auction_shape_v1"

// TenantUnwrapMarketScope and TenantUnwrapPolicyVersion are the exported
// literals other production call sites must use when receipting a tenant
// key unwrap (TKT-402 consumer-payment resolver). They name the SAME pinned
// values; nothing here widens the closed payload.
const (
	TenantUnwrapMarketScope   = tenantUnwrapMarketScope
	TenantUnwrapPolicyVersion = tenantUnwrapPolicyVersion
)

// tenantUnwrapVerdicts is the closed verdict set for this class.
const (
	TenantUnwrapVerdictUnwrapped     = "unwrapped"
	TenantUnwrapVerdictUnwrapRefused = "unwrap-refused"
)

// tenantUnwrapTags is the closed callsite tag set (M-TagCeiling ruling,
// 2026-11-17; consumer-payment added by TKT-402 for the tenant MoR
// customer/SetupIntent unwrap). One tag per row; anything else refuses
// fail-closed.
var tenantUnwrapTags = map[string]struct{}{
	"market-mint":      {},
	"market-verify":    {},
	"market-reconcile": {},
	"consumer-payment": {},
}

// TenantUnwrapAuditSink forwards market-mint unwrap receipts onto an
// AuditLogger. Logger is required; a nil Logger fails closed (every call
// errors — the caller refuses the unwrap).
type TenantUnwrapAuditSink struct {
	Logger AuditLogger
}

// compile-time pin: the sink satisfies the payments seam exactly.
var _ payments.MarketUnwrapAuditSink = TenantUnwrapAuditSink{}

// WriteMarketUnwrap writes exactly one audit row for one unwrap attempt.
// It refuses (non-nil error, zero rows) on any pinned-payload violation.
func (s TenantUnwrapAuditSink) WriteMarketUnwrap(ctx context.Context, row payments.MarketUnwrapAuditRow) error {
	if s.Logger == nil {
		return errors.New("audit: tenant unwrap receipt requires a non-nil AuditLogger")
	}
	if err := validateTenantUnwrapRow(row); err != nil {
		return err
	}
	return EmitTenantUnwrapOp(ctx, s.Logger, row)
}

// validateTenantUnwrapRow fail-closes on any field outside the pinned
// payload. No partial writes: a violation emits nothing.
func validateTenantUnwrapRow(row payments.MarketUnwrapAuditRow) error {
	tid := strings.TrimSpace(row.TenantID)
	if tid == "" || len(tid) > 64 {
		return errors.New("audit: tenant_unwrap_op requires an opaque tenant_id (1-64 bytes)")
	}
	for i := 0; i < len(tid); i++ {
		switch c := tid[i]; {
		case c >= 'a' && c <= 'z':
		case c >= 'A' && c <= 'Z':
		case c >= '0' && c <= '9':
		case c == '_' || c == '-':
		default:
			return errors.New("audit: tenant_unwrap_op tenant_id carries an inadmissible character")
		}
	}
	if tid != row.TenantID || strings.TrimLeft(row.TenantID, " \t\r\n") != row.TenantID || strings.TrimRight(row.TenantID, " \t\r\n") != row.TenantID {
		return errors.New("audit: tenant_unwrap_op tenant_id carries leading/trailing whitespace")
	}
	if !tenantUnwrapMarketKIDPattern.MatchString(row.KID) {
		return errors.New("audit: tenant_unwrap_op kid is outside the pinned market grammar")
	}
	switch row.Verdict {
	case TenantUnwrapVerdictUnwrapped, TenantUnwrapVerdictUnwrapRefused:
	default:
		return fmt.Errorf("audit: tenant_unwrap_op verdict %q is outside the closed set", row.Verdict)
	}
	if row.Scope != tenantUnwrapMarketScope {
		return fmt.Errorf("audit: tenant_unwrap_op scope %q is not %q", row.Scope, tenantUnwrapMarketScope)
	}
	if row.PolicyVersion != tenantUnwrapPolicyVersion {
		return fmt.Errorf("audit: tenant_unwrap_op policy_version %q is not %q", row.PolicyVersion, tenantUnwrapPolicyVersion)
	}
	if _, ok := tenantUnwrapTags[row.Tag]; !ok {
		return fmt.Errorf("audit: tenant_unwrap_op tag %q is outside the closed callsite set", row.Tag)
	}
	return nil
}

// tenantUnwrapMetaKeys is the exact closed allowlist for this class's
// signed metadata. Nothing else may ride a tenant_unwrap_op row. The
// booking emitter's never-list does not apply here: the M-UnwrapClass
// ruling pins precisely tenant_id + kid (opaque, log-safe by contract —
// never a slug, never material) plus the closed verdict/scope/policy
// literals and the closed callsite tag (the ruling's ids[] ≡ [kid, tag]).
var tenantUnwrapMetaKeys = map[string]struct{}{
	"tenant_id":      {},
	"kid":            {},
	"verdict":        {},
	"scope":          {},
	"policy_version": {},
	"tag":            {},
}

// EmitTenantUnwrapOp writes one tenant_unwrap_op row via logger. It
// re-validates the closed payload and emits nothing on violation.
// Outcome is success for verdict=unwrapped, failed for unwrap-refused.
func EmitTenantUnwrapOp(ctx context.Context, logger AuditLogger, row payments.MarketUnwrapAuditRow) error {
	if logger == nil {
		return errors.New("audit: EmitTenantUnwrapOp requires a non-nil AuditLogger")
	}
	if err := validateTenantUnwrapRow(row); err != nil {
		return err
	}
	md := map[string]interface{}{
		"tenant_id":      row.TenantID,
		"kid":            row.KID,
		"verdict":        row.Verdict,
		"scope":          row.Scope,
		"policy_version": row.PolicyVersion,
		"tag":            row.Tag,
	}
	for k := range md {
		if _, ok := tenantUnwrapMetaKeys[k]; !ok {
			return fmt.Errorf("audit: tenant_unwrap_op metadata key %q is outside the pinned payload", k)
		}
	}
	outcome := "success"
	if row.Verdict == TenantUnwrapVerdictUnwrapRefused {
		outcome = "failed"
	}
	return logger.Log(ctx, ActionTenantUnwrapOp,
		Actor{Type: ActorTypeService, ID: "market-mint"},
		Resource{Type: tenantUnwrapMarketScope, ID: row.KID},
		WithOutcome(outcome), WithMetadata(md))
}
