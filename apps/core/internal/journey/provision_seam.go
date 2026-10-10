// Provision trigger seam (TKT-049 Slice A → Slice B).
//
// The completion TRIGGER MECHANISM is Slice B's: a Temporal
// TenantProvisioning workflow that calls the shared
// provision.Provisioner unit in-process (frozen 2026-09-12 — NOT
// CLI exec). This slice must return 202 + provisioning state
// without doing infra itself, so the Service depends on this
// seam interface and Slice B injects the Temporal wiring.
//
// Seam name (recorded in the TKT-049 Decision log):
//
//	journey.ProvisionStarter / Service.Provisioner
package journey

import "context"

// TenantRef is the minimal tenant identity Slice B needs to start
// the TenantProvisioning workflow. ID is canonical (tenants.id);
// Slug derives every infra artifact name (Temporal namespace,
// tenant_{slug} schema, OpenBao path, Valkey prefix). CreatorUserID
// is the wizard founder (bootstrap session subject at POST
// …/complete) receiving the Org-Admin grant — empty defers the seed
// step visibly (SeedDeferred) instead of failing provisioning; the
// invited-user path (TKT-050) never populates it. AdminEmail is the
// wizard founder's contact address (000036, TKT-125n): the seed
// derivation input, read from the persisted tenants row by
// Complete/RetryTenant. It travels this non-history seam struct only —
// it never enters ProvisionWorkflowInput (TKT-008: never PII in
// workflow history). Empty defers the seed step visibly, like an
// empty CreatorUserID.
type TenantRef struct {
	ID            string
	Slug          string
	SchemaName    string
	CreatorUserID string
	AdminEmail    string
}

// ProvisionStarter starts async provisioning for a tenant. It MUST
// be fast and non-blocking (enqueue / start-workflow only): the
// Complete/Retry handlers return 202 immediately and T4 polls
// GetStatus. Implementations must be idempotent on the workflowID
// tenant-provision-{tenants.id} (ADR-011 §6 dedup).
type ProvisionStarter interface {
	StartProvisioning(ctx context.Context, tenant TenantRef) error
}

// NoopProvisionStarter is the Slice-A default: records the call and
// succeeds without touching infra. Slice B replaces it with the
// Temporal TenantProvisioning starter; the handler slice must
// inject a real implementation before going live.
type NoopProvisionStarter struct {
	// Started accumulates every StartProvisioning call for tests.
	Started []TenantRef
}

// StartProvisioning implements ProvisionStarter.
func (n *NoopProvisionStarter) StartProvisioning(_ context.Context, tenant TenantRef) error {
	n.Started = append(n.Started, tenant)
	return nil
}
