// Plan-confirm action strings (TKT-316h, ADR-012a D8 / D-9).
//
// The two and only two audit actions this slice registers. They land
// as Go constants at the emit site (journey.Service — the confirm
// seam's strictly-before core-side emission); platform_audit_log.action
// is TEXT NOT NULL with no CHECK (000019_platform_audit_log.up.sql),
// so no migration is owed by these constants.
//
// Payload discipline (ADR-012a D8): mask-only tuple
// (tenant_id, plan_key-or-"unresolved", verdict[, refusal_class]) plus
// the human-meaningful slug. Never a Stripe subscription id, a Price
// id, an amount, an interval, card/PAN material, and never a freeform
// Metadata{kind:'saas'} bucket. Refusal rows name the class only.
//
// The ops-side counterpart (apps/ops/TenantJourney) carries the
// literal strings — the ops audit sink is fire-and-forget and cannot
// import Go constants; it names this file.

package audit

const (
	// ActionTenantPlanConfirmed is written on every admitted plan
	// confirm/change — strictly before the tenant-record write, so an
	// audit-write failure refuses the confirm (fail-closed, ADR-012a D8).
	ActionTenantPlanConfirmed = "TenantPlanConfirmed"
	// ActionTenantPlanConfirmedFailed is written on every refusal —
	// before any response is returned.
	ActionTenantPlanConfirmedFailed = "TenantPlanConfirmedFailed"
)
