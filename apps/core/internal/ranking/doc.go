// Package ranking implements the Stage 7 rubric ranking composition
// stage (TKT-106e) as a pure-Go engine: no AI/ML scoring surface, only
// deterministic weighted-axis arithmetic over candidate facts the
// pipeline already holds.
//
// Composition contract (search-pipeline.md Stage 7):
//
//	EST_score → rubric_weighted_axes → diversity_re_rank →
//	tenant_policy_filter → final_rank
//
// Upstream contract: consumes the TKT-106d outputs as rubric inputs —
// per-candidate affinity features (RelationScore/HasSignal), the
// single-valued degraded:graph-fallback flag (carried through
// untouched, never merged into this stage's own flag), and the opaque
// rubric_version (round-tripped into the audit record; values stay
// opaque).
//
// Isolation posture: the tenant id is resolved from the authenticated
// authz.TenantContext ONLY. There is no parameter that selects another
// tenant's overrides — Options.TenantOverride exists only to reject an
// override attempt loudly. Every override read carries its tenant_id
// predicate (asserted by the mutation-style predicate test and by the
// non-skippable cross-tenant negative on the sanctioned venue).
package ranking
