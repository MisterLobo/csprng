package ranking

// TKT-106y: the G-side authz gate (ADR-018b).
//
// ADR-018b reorders the discovery request path from N→P→G→N to
// N→G→P→G→N and puts ONE authorization decision point in front of the
// embedding hop: a denied search must skip P's embedding work entirely
// (ADR-018b:15). This file is that decision point.
//
// WHAT THIS GATE DECIDES — the tenant-visibility half of ADR-018b:47,
// re-specified by ADR-018b Amendment 2 (2026-10-20) as V1, THE SCOPE
// ASSERTION: the search runs under the verified tenant's scope, and the
// gate ASSERTS that scope against the verified tenant id instead of
// trusting it.
//
// WHAT THIS GATE DOES NOT DECIDE:
//
//   - The role-permission half of ADR-018b:47. The authz matrix carries
//     TEN actions and none of them is a search permission, so
//     authz.Permission cannot express one. The deferral is recorded in
//     TKT-106y's decision log with its owner (architect with product).
//   - The candidate-visibility predicate (V2′). It is a read-level
//     predicate, not a pre-embed gate, and it is a separate build.
//
// WHY THIS FILE IS IN `ranking`: `ranking` already imports `authz`
// (weights.go), so `authz` cannot import `ranking` without an import
// cycle — and putting the gate on the `ranking` side of that boundary
// keeps the module that owns the ranking stage in charge of the decision
// that governs it. ADR-018b:49's "single authorization decision point" is
// then structural rather than a convention.
//
// WHY THE GATE DOES NOT BIND TO `ranking.Policy`: Policy is the
// tenant-POLICY axis (the org-level provider allow/deny lists), it runs
// at Stage 7 — AFTER the embedding hop, so it cannot be the pre-embed
// gate — and it admits everything when its lists are empty. A gate
// labelled as an authorization decision that cannot deny is worse than an
// inert filter. See TKT-106y's decision log.
//
// THE FAIL-CLOSED RULE: every condition below is a DENIAL, never an
// allow. The gate has no allow path that a malformed input can reach.

import (
	"context"
	"strings"

	"github.com/csprng/core/internal/authz"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/google/uuid"
)

// The gate's denial causes. They are INTERNAL-ONLY: they go to the
// server log for audit and never to the caller, whose denial reason is
// the single opaque value ADR-018b:47 names. They are exported so the
// server can log them without string-matching and so a test can assert
// WHICH condition denied a search.
const (
	// GateCauseNoVerifiedTenant is the cause when the verified tenant
	// context carries no tenant id at all.
	GateCauseNoVerifiedTenant = "no_verified_tenant"

	// GateCauseMalformedVerifiedTenant is the cause when the verified
	// tenant id is not a UUID. It is a DENIAL and never a panic:
	// uuid.MustParse would panic, and the gRPC recovery interceptor
	// would turn that panic into codes.Internal — a different signal
	// from a decision.
	GateCauseMalformedVerifiedTenant = "malformed_verified_tenant_id"

	// GateCauseUnresolvedScope is the cause when the tenant scope the
	// search would run under was never resolved (no id).
	GateCauseUnresolvedScope = "unresolved_tenant_scope"

	// GateCauseEmptySchema is the cause when the resolved scope carries
	// no schema name. An empty schema is not a scope.
	GateCauseEmptySchema = "empty_tenant_schema"

	// GateCauseScopeMismatch is the cause when the resolved scope's own
	// tenant id is not the verified tenant id — the directory answered
	// with a row that is not the row that was asked for.
	GateCauseScopeMismatch = "tenant_scope_mismatch"

	// GateCauseUnreadableRequest is the cause when a request fact the
	// gate judges cannot be read (no structured envelope).
	GateCauseUnreadableRequest = "unreadable_request_fact"

	// GateCauseContextCancelled is the cause when the request context is
	// already done — an unreadable fact, so a denial.
	GateCauseContextCancelled = "request_context_done"
)

// GateRequest carries the facts about the SPECIFIC search the gate
// judges.
//
// It carries NO tenant field, and that absence is the rule rather than an
// oversight: the tenant is read from the verified context, never from a
// request body (module-subsystem.md:69).
type GateRequest struct {
	// Envelope is the search's structured intent envelope — the request
	// fact the gate reads to know WHICH search is being judged. It
	// carries no free-form text (ADR-035 Option G), so reading it
	// discloses nothing.
	Envelope *searchv1.StructuredEnvelope

	// TopN bounds the search's result set — the second request fact.
	TopN int32

	// Scope is the RESOLVED tenant scope the search will run under: the
	// tenant directory's own row for the verified tenant, carrying the
	// row's OWN id and the row's OWN schema name.
	//
	// It arrives as a FACT because the verified context cannot answer a
	// scope question: authz.TenantContext carries {UserID, TenantID,
	// Roles, RequestID} and no scope (authz/context.go). The gate
	// ASSERTS this scope against the verified tenant id; it never
	// trusts it, and a scope that was never resolved (the zero value)
	// is a denial.
	Scope authz.TenantResolution
}

// Decision is the gate's verdict on one search.
//
// It is a DECISION, not a ranking.Policy: a Policy is a candidate-filter
// value the ranking stage consumes, and a gate that returns a filter
// value has no allow/deny of its own to return, let alone a cause.
type Decision struct {
	// Allowed reports whether the search may proceed to the embedding
	// hop. It is the only field the caller acts on.
	Allowed bool

	// Cause is the INTERNAL-ONLY reason a search was denied. It goes to
	// the server log for audit and NEVER to the caller: ADR-018b:47
	// requires one opaque caller-visible reason for every denial
	// cause, and a per-cause string is the oracle the rule exists to
	// prevent. It is empty on an allow.
	Cause string
}

// allow is the one allow decision. It carries no cause: an allow has
// nothing to disclose.
func allow() Decision {
	return Decision{Allowed: true}
}

// deny builds a denial with its internal-only cause.
func deny(cause string) Decision {
	return Decision{Allowed: false, Cause: cause}
}

// SearchGate decides whether ONE search may proceed to the embedding
// hop.
//
// The decision is the scope assertion (V1): the search runs under the
// verified tenant's scope, and the scope the search will run under —
// GateRequest.Scope — must BE the verified tenant's own scope.
//
// The verified tenant id is parsed with uuid.Parse, NEVER uuid.MustParse:
// a malformed id is a DENIAL, not a panic. A panic is not a fail-closed
// decision — the gRPC recovery interceptor turns it into codes.Internal,
// which is a different signal and not a decision at all.
//
// EVERY failure below is a denial:
//
//   - a request context that is already done;
//   - a verified tenant context with no tenant id;
//   - a verified tenant id that is not a UUID;
//   - a scope that was never resolved (no id);
//   - a resolved scope with an empty schema;
//   - a resolved scope whose OWN id is not the verified tenant id;
//   - a request fact the gate cannot read (no envelope).
//
// The returned error is non-nil only for an operational failure that
// stopped the gate from deciding at all (a cancelled context). Every
// authorization outcome is a Decision with a nil error, so a caller that
// treats a non-nil error as fatal and a false Allowed as a denial
// behaves identically on both.
func SearchGate(ctx context.Context, tc authz.TenantContext, req GateRequest) (Decision, error) {
	// The request context must still be live: a done context is an
	// unreadable fact, and the gate fails closed on it.
	if ctx != nil && ctx.Err() != nil {
		return deny(GateCauseContextCancelled), ctx.Err()
	}

	// (1) The request fact. Without the envelope the gate cannot know
	// WHICH search it is judging, so it cannot judge it.
	if req.Envelope == nil {
		return deny(GateCauseUnreadableRequest), nil
	}

	// (2) The verified tenant id. The gate NEVER reads a tenant from
	// the request — only from the verified context.
	tenantID := strings.TrimSpace(tc.TenantID)
	if tenantID == "" {
		return deny(GateCauseNoVerifiedTenant), nil
	}

	// (3) The verified tenant id, parsed SAFELY. A malformed id is a
	// denial, never a panic.
	verified, err := uuid.Parse(tenantID)
	if err != nil {
		return deny(GateCauseMalformedVerifiedTenant), nil
	}

	// (4) The scope the search will run under must be a resolved scope:
	// it must carry an id of its own.
	scope := req.Scope
	if scope.ID == uuid.Nil {
		return deny(GateCauseUnresolvedScope), nil
	}

	// (5) The scope must carry a schema. The schema IS the tenant
	// boundary in this repo (ADR-004), so an empty one is not a scope.
	if strings.TrimSpace(scope.SchemaName) == "" {
		return deny(GateCauseEmptySchema), nil
	}

	// (6) The assertion: the resolved row's OWN id must be the verified
	// tenant id. A directory that answers with a row that is not the
	// row that was asked for is a misconfiguration, and a search that
	// ran under it would address a tenant the caller never named. This
	// is the same defence authz.ResolveTenantChannelByID applies
	// (authz/tenant_channel.go).
	if scope.ID != verified {
		return deny(GateCauseScopeMismatch), nil
	}

	return allow(), nil
}
