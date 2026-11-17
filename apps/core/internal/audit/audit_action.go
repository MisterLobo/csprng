// Package-level audit action vocabulary for the market mint lane.
// & ruling: M-UnwrapClass (TKT-316n, 2026-11-17 dispatch pre-flight — security); payload pinned: tenant_id, kid, verdict {unwrapped|unwrap-refused}, tags[]=[kid, callsite tag], scope=tenant_market, policy_version=auction_shape_v1; one row per unwrap, written BEFORE any wire call; receipt failure refuses the unwrap; mask-only, never key material.
package audit

// ActionTenantUnwrapOp is the per-unwrap custody receipt class for the
// market-mint lane (TKT-316n; M-UnwrapClass, security ruling 2026-11-17).
// One row per unwrap attempt — success or refusal. Never re-purposed,
// never re-used from another lane; never carries key material.
const ActionTenantUnwrapOp = "tenant_unwrap_op"
