package bookingconfig

import (
	"fmt"

	"github.com/csprng/core/internal/authz"
)

// Role is the ADR-004 role vocabulary used by the TKT-145 writer matrix:
// platform:admin (cross-tenant support/debug), org:admin (own tenant org
// users + settings), provider (own bookings/sessions/earnings), consumer
// (own bookings/preferences/history).
type Role string

const (
	RolePlatformAdmin Role = "platform:admin"
	RoleOrgAdmin      Role = "org:admin"
	RoleProvider      Role = "provider"
	RoleConsumer      Role = "consumer"
)

// IsValid reports whether r is a known ADR-004 config role. Unknown roles
// deny-by-default in AuthorizeWrite / AuthorizeReasonRead.
func (r Role) IsValid() bool {
	switch r {
	case RolePlatformAdmin, RoleOrgAdmin, RoleProvider, RoleConsumer:
		return true
	}
	return false
}

// RoleFromAuthz maps a typed authz.Role onto the ADR-004 config role used
// by the TKT-145 matrix. b2.org_member, b2.org_viewer and unknown roles
// return ok=false: TKT-145 grants config writes to no such role, so
// callers must treat !ok as deny-by-default (never as a zero-value role).
func RoleFromAuthz(r authz.Role) (Role, bool) {
	switch r {
	case authz.RoleB1PlatformAdmin:
		return RolePlatformAdmin, true
	case authz.RoleOrgAdmin:
		return RoleOrgAdmin, true
	case authz.RoleProvider, authz.RoleIndependent:
		return RoleProvider, true
	case authz.RoleConsumer:
		return RoleConsumer, true
	}
	return "", false
}

// Surface is one TKT-145 §1 writer-matrix row (config surface).
type Surface int

const (
	// SurfaceTimeouts (S1): booking_pending_timeout_minutes,
	// confirmation_timeout_hours — typed provider_settings.
	SurfaceTimeouts Surface = 1
	// SurfaceRefundFlags (S2): consumer_cancel_refund_48h,
	// consumer_cancel_refund_24h, consumer_cancel_no_refund_under_24h —
	// typed org_booking_policies.
	SurfaceRefundFlags Surface = 2
	// SurfacePolicyKeys (S3): no_show_grace_minutes,
	// min_booking_notice_minutes, max_advance_book_days, industry,
	// reminder_tiers (org keys, typed org_booking_policies) plus
	// service_slot_durations (provider-owned, provider_settings JSONB).
	// The written key travels in Target.S3Key so provider-own writes can
	// be split from org-level writes per the matrix row.
	SurfacePolicyKeys Surface = 3
	// SurfaceBlocks (S4): availability_blocks weekly pattern (no org_id
	// column per TKT-142 (b); org scope via providers.org_id join).
	SurfaceBlocks Surface = 4
	// SurfaceOverrides (S5): availability_overrides ad-hoc incl. reason
	// write (reason READ is §2 / AuthorizeReasonRead, not this matrix).
	SurfaceOverrides Surface = 5
	// SurfaceProviderSettings (S6): slot_duration_minutes, timezone (+
	// S1/S3 provider-owned keys).
	SurfaceProviderSettings Surface = 6
	// SurfaceOrgKV (S7): org_settings KV overflow — untyped future keys
	// ONLY (forbidden-duplicate rule: no shadowing of typed S1–S3/S6
	// columns; enforced in ValidateBody, not here).
	SurfaceOrgKV Surface = 7
)

// surfaceName is the resource_type carried on denial audits.
func (s Surface) surfaceName() string {
	switch s {
	case SurfaceTimeouts:
		return "booking_config.timeouts"
	case SurfaceRefundFlags:
		return "booking_config.refund_flags"
	case SurfacePolicyKeys:
		return "booking_config.policy_keys"
	case SurfaceBlocks:
		return "booking_config.availability_blocks"
	case SurfaceOverrides:
		return "booking_config.availability_overrides"
	case SurfaceProviderSettings:
		return "booking_config.provider_settings"
	case SurfaceOrgKV:
		return "booking_config.org_settings"
	}
	return "booking_config.unknown"
}

// Caller is the authenticated (or unauthenticated) actor attempting a
// config write. provider_id / org_id targets are server-derived from the
// authenticated caller (path + membership join per the A3 rule), never
// client-supplied — so Caller carries the server-side identity and Target
// carries the server-resolved row scope; the enforcer only compares them.
type Caller struct {
	// Authenticated is false when no token was presented. Any write with
	// Authenticated=false is 401 (NT-R7), never 403, with no denial audit.
	Authenticated bool
	// Role is the ADR-004 caller role (use RoleFromAuthz to derive it).
	Role Role
	// UserID is the tenant-local opaque sub (audit actor id, never a
	// global-sub join per TKT-143 actor mapping).
	UserID string
	// ProviderID is the caller's own provider_id (provider role only,
	// server-derived from the authenticated caller).
	ProviderID string
	// OrgID is the caller's own org (org:admin / provider roles).
	OrgID string
	// Kid is the token kid (tenant scope, ADR-004 enforcement flow).
	Kid string
}

// Target is the server-resolved scope of the row being written.
type Target struct {
	// Kid is the tenant schema the row lives in.
	Kid string
	// OrgID is the owning org (for provider-scoped rows: the
	// providers.org_id join result per TKT-142 (b)).
	OrgID string
	// ProviderID is the owning provider (provider-scoped surfaces).
	ProviderID string
	// ResourceID correlator for the denial audit (row id, path, or key).
	ResourceID string
	// S3Key is the policy key being written on SurfacePolicyKeys
	// (e.g. "service_slot_durations" vs org-level keys). Ignored on
	// other surfaces.
	S3Key string
}

// slotDurationsKey is the ONLY S3 key a provider may write (own row).
// Every other S3 key is org-level (TKT-145 §1 S3).
const slotDurationsKey = "service_slot_durations"

// Decision is the enforcement outcome. Allow=true means Status 200-class
// (proceed). Allow=false carries Status 401/403/422 + a machine-readable
// Reason code; 403/422 also carry a non-nil Denial for the denial audit,
// 401 never does (rate-limit log only).
type Decision struct {
	Allow     bool
	Status    int
	Reason    string
	Denial    *DenialEvent
	AuditRead bool // set on platform:admin same-kid reason READ (NT-D5: read-only, audit-logged)
}

// DenialEvent is the denial-audit payload the caller must emit via a
// DenialSink. Real emitter wiring + TKT-126 signing live in TKT-150;
// this struct records WHAT must be emitted so tests can prove emission.
type DenialEvent struct {
	Action       string // e.g. "booking_config.write.denied"
	ActorID      string
	Role         string
	ResourceType string
	ResourceID   string
	Reason       string
	Status       int
	Kid          string
}

// DenialSink receives denial audits. Production wiring (TKT-150) forwards
// to the TKT-126 signed sink; tests use RecordingSink.
type DenialSink interface {
	RecordDenial(DenialEvent)
}

// RecordingSink is the in-memory DenialSink test fake. It is a testable
// seam per the ticket's fakeable-store requirement (no clock or DB).
type RecordingSink struct {
	Events []DenialEvent
}

// RecordDenial implements DenialSink.
func (s *RecordingSink) RecordDenial(e DenialEvent) {
	s.Events = append(s.Events, e)
}

// Count returns the number of recorded denials.
func (s *RecordingSink) Count() int { return len(s.Events) }

// deny builds a 403 Decision + DenialEvent (denial audit required).
func deny(c Caller, resourceType, resourceID, reason string) Decision {
	return Decision{
		Allow:  false,
		Status: 403,
		Reason: reason,
		Denial: &DenialEvent{
			Action:       "booking_config.write.denied",
			ActorID:      c.UserID,
			Role:         string(c.Role),
			ResourceType: resourceType,
			ResourceID:   resourceID,
			Reason:       reason,
			Status:       403,
			Kid:          c.Kid,
		},
	}
}

// AuthorizeWrite enforces the TKT-145 §1 writer matrix S1–S7:
// caller==owning party of the action (A3 rule) + role permits it +
// tenant scope matches; deny-by-default; break-glass NONE (platform:admin
// is DENY on all tenant rows — read-only support/debug per ADR-004).
//
// Owner checks compare server-derived identities only: provider-own means
// Target.ProviderID == Caller.ProviderID; org scope means
// Target.OrgID == Caller.OrgID (the providers.org_id join result for
// provider-scoped rows per TKT-142 (b)).
func AuthorizeWrite(c Caller, t Target, s Surface) Decision {
	if !c.Authenticated {
		// NT-R7: unauthenticated → 401, no denial audit.
		return Decision{Allow: false, Status: 401, Reason: "unauthenticated"}
	}
	if s < SurfaceTimeouts || s > SurfaceOrgKV {
		return deny(c, "booking_config.unknown", t.ResourceID, "unknown-surface")
	}
	// Cross-tenant rule (all rows): token kid != row schema kid → 403.
	if t.Kid == "" || c.Kid != t.Kid {
		return deny(c, s.surfaceName(), t.ResourceID, "cross-tenant")
	}
	if !c.Role.IsValid() {
		return deny(c, s.surfaceName(), t.ResourceID, "role-denied")
	}

	// Break-glass: NONE. platform:admin is DENY on every tenant-row
	// surface (NT-R4 proves no break-glass write path). The single
	// platform-writable knob (platform.no_show_grace_minutes /
	// public.platform_config) lives outside tenant schemas and is out
	// of scope for this enforcer.
	if c.Role == RolePlatformAdmin {
		return deny(c, s.surfaceName(), t.ResourceID, "platform-read-only")
	}
	// Consumers never write config (NT-R2, NT-R8).
	if c.Role == RoleConsumer {
		return deny(c, s.surfaceName(), t.ResourceID, "role-denied")
	}

	ownProvider := c.ProviderID != "" && c.ProviderID == t.ProviderID
	ownOrg := c.OrgID != "" && c.OrgID == t.OrgID

	// Org-admin of another org (same kid): the providers.org_id join
	// scopes org writes, so a wrong-org write is an org-mismatch deny
	// (NT-R6) — distinct from role-denied so emitters can tell "right
	// role, wrong org" from "no grant at all".
	if c.Role == RoleOrgAdmin && !ownOrg {
		return deny(c, s.surfaceName(), t.ResourceID, "org-mismatch")
	}

	switch s {
	case SurfaceTimeouts: // S1
		// org:admin ALLOW own org; provider ALLOW-within-org-policy on
		// OWN row only (value strictness is TKT-103-enforced, cited not
		// enforced here); provider-other DENY.
		if c.Role == RoleOrgAdmin && ownOrg {
			return Decision{Allow: true, Status: 200, Reason: "ok"}
		}
		if c.Role == RoleProvider && ownProvider && ownOrg {
			return Decision{Allow: true, Status: 200, Reason: "ok"}
		}
		if c.Role == RoleProvider && !ownProvider {
			return deny(c, s.surfaceName(), t.ResourceID, "not-owning-party")
		}
		return deny(c, s.surfaceName(), t.ResourceID, "role-denied")
	case SurfaceRefundFlags: // S2
		// Org policy: org:admin ALLOW own org; providers DENY even on
		// own rows (NT-R3); refund tiers are org policy, not provider
		// preference.
		if c.Role == RoleOrgAdmin && ownOrg {
			return Decision{Allow: true, Status: 200, Reason: "ok"}
		}
		if c.Role == RoleProvider {
			return deny(c, s.surfaceName(), t.ResourceID, "not-owning-party")
		}
		return deny(c, s.surfaceName(), t.ResourceID, "role-denied")
	case SurfacePolicyKeys: // S3
		// org:admin ALLOW on org keys (own org). Provider ALLOW on OWN
		// service_slot_durations only; DENY on all org-level keys.
		if c.Role == RoleOrgAdmin && ownOrg {
			return Decision{Allow: true, Status: 200, Reason: "ok"}
		}
		if c.Role == RoleProvider {
			if ownProvider && ownOrg && t.S3Key == slotDurationsKey {
				return Decision{Allow: true, Status: 200, Reason: "ok"}
			}
			return deny(c, s.surfaceName(), t.ResourceID, "not-owning-party")
		}
		return deny(c, s.surfaceName(), t.ResourceID, "role-denied")
	case SurfaceBlocks, SurfaceOverrides, SurfaceProviderSettings: // S4, S5, S6
		// org:admin ALLOW for any provider in own org (target
		// provider_id from path, membership-checked, never body);
		// provider ALLOW own rows only (S5 includes own reason write
		// ≤500 chars — length enforced in ValidateBody, not here).
		if c.Role == RoleOrgAdmin && ownOrg {
			return Decision{Allow: true, Status: 200, Reason: "ok"}
		}
		if c.Role == RoleProvider {
			if ownProvider && ownOrg {
				return Decision{Allow: true, Status: 200, Reason: "ok"}
			}
			return deny(c, s.surfaceName(), t.ResourceID, "not-owning-party")
		}
		return deny(c, s.surfaceName(), t.ResourceID, "role-denied")
	case SurfaceOrgKV: // S7
		// org:admin ALLOW non-shadowing keys (own org; shadowing →
		// 422 at the allowlist layer); provider DENY (no org-KV grant).
		if c.Role == RoleOrgAdmin && ownOrg {
			return Decision{Allow: true, Status: 200, Reason: "ok"}
		}
		if c.Role == RoleProvider {
			return deny(c, s.surfaceName(), t.ResourceID, "not-owning-party")
		}
		return deny(c, s.surfaceName(), t.ResourceID, "role-denied")
	}
	return deny(c, s.surfaceName(), t.ResourceID, "role-denied")
}

// EmitDenial forwards d.Denial to sink when present. It is a no-op for
// allow and 401 Decisions (no denial audit). Callers MUST invoke it on
// every 403/422 before returning to the client so denial audits are
// never silently dropped.
func EmitDenial(sink DenialSink, d Decision) {
	if sink == nil || d.Denial == nil {
		return
	}
	ev := *d.Denial
	sink.RecordDenial(ev)
}

// describe renders a Decision for failure messages (never leaks tokens,
// tenant internals, or reason-site content — codes only).
func describe(d Decision) string {
	return fmt.Sprintf("allow=%v status=%d reason=%q", d.Allow, d.Status, d.Reason)
}
