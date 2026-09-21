# ADR-016: Delegated authorization for background AI services outside authenticated contexts

- **Status:** draft (subject to review; no implementation tickets may start before `accepted`)
- **Tags:** backend, security, ai
- **Date:** 2026-09-10
- **Author:** Supervisor (direct user instruction — no ticket required for review-stage ADR)
- **Runtime owner:** Core (`G`) — Go authority owns the delegation grant contract; AI (`P`, `apps/ai`) consumes it.
- **Related ADRs:** ADR-001 (e2ee/key hierarchy), ADR-002 (Temporal/workflows), ADR-004 (RBAC/RLS), ADR-009 (outbox), ADR-015 (hexagonal Go core), auth.md (§1 invariants, §5 no break-glass), temporal-workflows.md (`csprng-ai` namespace)

## Context

The platform has a Python AI runtime (`P`) that owns inference, intelligence, and assistance (`read.txt`: `P = Python: Own AI authority, inference, intelligence, assistance`). It runs outside any interactive user session — no JWT bearer session, no Fiber/gRPC request from an authenticated client. Yet it must act on user-authorized scope: for example, performing vector/graph-based search intelligence over tenant-scoped embeddings (`pgvector` + Apache AGE per ADR-003) to produce ranked results, generate contextual embeddings, or trigger downstream workflow steps in the `csprng-ai` Temporal namespace (ADR-002).

This is not a generic cron job. The AI service performs tasks that require user-level authorization: it reads tenant-scoped vectors, applies user-defined filters, writes inference artifacts back to user-owned L2 storage, and may trigger compensation-aware Temporal sagas. Doing this without a user present violates nothing in the architecture if the authorization is explicit, time-bound, auditable, and non-impersonating. Doing it with a standing service account or break-glass impersonation violates ADR-001, auth.md §1 (`no standing decryption or impersonation right`), and ADR-004 (RBAC/RLS enforcement).

The current architecture has no mechanism for this. The Go core (`G`) mints short-lived JWTs scoped by `aud` (auth.md §1: _short access lifetime with aud scoping_). Temporal workers use exact-`kid`-prefix subjects for namespace identity (ADR-002 §Namespace Topology), but that identity is machine-level — it carries no user authorization context. The hexagonal core (ADR-015) separates domain contracts (`MembershipRepository`, `TenantContext`) from adapters; no adapter in Core imports AI SDKs, and the AI runtime does not import JWT mechanics or the membership contract. There is no delegation port.

This ADR defines the architecture for allowing background services (initially `P`, generalizable to `N` gateway workers, `CS` ops workflows, or `R` control-plane tasks) to perform authorized tasks on behalf of a user without holding the user's session token, without standing impersonation rights, and without violating disclosure rules.

## Scope boundary

- **In scope:** design of the delegation contract between user (or user-authorized agent) and background service; identity model for background workers; authorization envelope shape; audit and revocation; interaction with `csprng-ai`; relationship to hexagonal core ports; license-gate requirements.
- **Out of scope:** AI model architecture, embedding pipeline details, vector DB schema design (ADR-003), Temporal saga compensation mechanics (ADR-002), Keycloak migration timeline (auth.md §4), specific inference algorithms, or the implementation of the Python-side adapter.
- **Explicit exclusions (rejected at design time):** service-account impersonation (see §Rejected alternatives); standing decryption rights; break-glass; long-lived bearer tokens for background use; direct user JWT reuse by the AI runtime.

## Decision

### D1 — Delegation is a grant, not an impersonation

No background service gains a standing decryption or impersonation right (auth.md §1 invariant preserved). The AI service never holds a user JWT, never receives `sub` as its own identity, and never calls APIs with a user-bearer `Authorization` header. Instead, the user (or a user-authorized workflow) creates a **delegation grant** — a time-bound, aud-scoped, revocable authorization record that names:

- the delegating user (`sub`, opaque, stable per auth.md §1);
- the delegated service identity (machine identity: exact `kid`-prefixed subject per ADR-002 namespace identity model);
- the scope of authorization (`aud` value: `csprng-ai`, plus optional fine-grained actions such as `search:read`, `inference:run`, `embedding:write` mapped through ADR-004's role/action/permission matrix);
- the grant lifetime (short, bounded by the shorter of: access-token lifetime per auth.md §1, Temporal workflow window, or user-configured ceiling);
- the delegation event fingerprint (`hash` of user consent + scope + time bound, signed by the Go authority).

The delegation grant is not a JWT in the user's session chain. It is a separate authorization envelope (see D4) that the background service presents when it acts. The Go authority validates the envelope: checks the signature, verifies the grant has not expired or been revoked, verifies the service identity matches the exact `kid`-prefix, verifies the requested `aud` and actions are within the grant, and checks the user's membership/enablement state at validation time (auth.md §1: _Revocation at exchange time_). Only then does the adapter convert the grant into a temporary `TenantContext` + `Claims`-derived authorization context for the operation.

**Reasoning:** Impersonation breaks the authentication boundary — the service would be the user, which contradicts ADR-001 (key hierarchy: user keys never leave user custody), auth.md §5 (no decryption right granted to any party), and the hexagonal core's port contract (domain owns identity; adapters translate, not assume). A delegation grant preserves identity separation while allowing authorization flow.

### D2 — Service identity uses Temporal worker identity + namespace isolation

The AI runtime (`P`, `apps/ai`) runs inside the `csprng-ai` Temporal namespace (ADR-002 §Namespace Topology). Its identity is the worker identity assigned by the Temporal control plane: exact-`kid`-prefix subjects, machine-scoped, never recycled. This identity is registered in the delegation contract (D1) as the allowed recipient — only grants naming this exact identity are valid. A grant naming a different `kid`, namespace, or service identity is rejected by the Go authority adapter.

Worker identity does not equal user authorization. The worker identity is the **subject** of the delegation envelope; user authorization provides the **scope** (aud + actions). Both must match at validation time.

**Reasoning:** Reusing Temporal's existing identity model avoids inventing a second machine-identity system. ADR-002 already requires exact-`kid`-prefix subjects for namespace isolation; aligning delegation with that system keeps identity topology consistent and audit-traceable. It also means the AI service does not hold static secrets that could outlive a user revocation — revocation operates at the grant layer, not the identity layer.

### D3 — Delegation grants have three lifecycle phases

Each delegation grant moves through a state machine owned by the Go core (`G`) adapter layer (hexagonal rule: contract in domain/adapter boundary; no Temporal SDK import in domain per ADR-015 D1):

1. **Issued:** user (or user-authorized workflow) creates the grant through a driving adapter (HTTP handler or Temporal workflow activity). The adapter validates user session/token, verifies membership (`MembershipRepository` port, ADR-015 D2), writes the grant record (via outbox + DB adapter per ADR-009), and returns an opaque grant handle (not the envelope contents) to the requesting agent.
2. **Active:** background service holds the grant handle. It presents the envelope (derived from the handle) with each request. The Go authority validates: signature, time bound, revocation status (TTL-bound denylist per auth.md §1), user membership/state, scope (`aud` + actions), and exact identity match. If any check fails: deny, no fallback, no break-glass.
3. **Revoked / Expired:** grants expire automatically at the time bound. Revocation can be explicit (user action, membership revocation per ADR-015 D1, workflow compensation trigger per ADR-002) or implicit (grant TTL bound to access lifetime; denylist entry survives only as long as the canceled access lifetime, per auth.md §1). After expiration/revocation, the envelope is rejected; the AI service must request a new grant through an authorized channel (not silently renew).

**Reasoning:** The three-phase lifecycle matches auth.md's existing token rotation and revocation model (short life + denylist + reuse detection). Keeping revocation at the adapter/authority layer (not inside the AI runtime) preserves the no-break-glass invariant: the AI service has no mechanism to override a revocation.

### D4 — Delegation envelope shape (authorization contract, not session token)

The delegation envelope is a signed authorization artifact (not a JWT session token). It carries:

- `grant_ref`: opaque handle (random UUID v4, `google/uuid` per ADR-015 D1 license-gate clearance).
- `delegator_sub`: opaque user `sub` (stable, never reassigned, per auth.md §1).
- `delegate_identity`: exact `kid`-prefixed machine identity (Temporal worker identity, ADR-002).
- `scope`: `aud` value (`csprng-ai`) plus action allow-list (`search:read`, `inference:run`, `embedding:write`, etc.), aligned with ADR-004's role/action/permission matrix.
- `time_bounds`: `nbf` (not before) and `exp` (not after), bounded by the shorter of: access-token lifetime, Temporal workflow window, or user-configured ceiling (e.g., 15 minutes for inference, 4 hours for embedding pipeline).
- `fingerprint`: `hash(user_consent + scope + time_bounds + delegate_identity)` signed by Go authority minting key.
- `revocation_check`: reference to TTL-bound denylist entry; absence = active; presence = revoked.

The envelope is not encrypted under the user's L1 key. It is an authorization artifact, not a session artifact — it does not grant decryption rights, only authorization to call specific adapter interfaces (`MembershipRepository`, `SearchPathSetter`, and any future AI-adapter ports). Disclosure rules (auth.md §0) remain unchanged: no party gains a standing decryption or impersonation right.

The envelope is validated by a driving adapter in the Go core (`G`) — the AI runtime (`P`) never parses JWT claims, never validates signatures, and never imports `jwt` or `crypto` packages for authorization. Per ADR-015 D5 split, JWT mechanics stay in driving adapters; the delegation envelope follows the same split: envelope construction and parsing are adapter concerns; the authorization contract (`scope`, `time_bounds`, `delegate_identity`) is defined in the domain layer and exposed through a port.

**Reasoning:** Separating authorization envelope from session token preserves ADR-001's key hierarchy: user session keys stay in the session chain; delegation keys (authority minting keys) are separate. The envelope carries authorization, not identity — the AI service's identity is its machine identity; the user's identity is referenced but never transferred.

### D5 — New port: `DelegationGrantPort` (domain-owned interface)

Following ADR-015 D2 (ports are domain-owned interfaces), the delegation authorization contract is declared as a port in the hexagonal core:

```
// apps/core/internal/authz/delegation_port.go (suggested site; exact file per Seam 2/3)
// Domain owns the contract; adapter implements validation.

type DelegationGrantPort interface {
    // Issue creates a grant record and returns an opaque handle.
    Issue(ctx TenantContext, delegate DelegationIdentity, scope DelegationScope, ttl time.Duration) (DelegationHandle, error)

    // Validate checks the envelope against the grant record: signature, time, revocation, identity, scope, user state.
    // Returns a validated authorization context or typed errors (ErrDelegationExpired, ErrDelegationRevoked, ErrDelegationIdentityMismatch, ErrDelegationScopeViolation, ErrDelegationUserNotActive).
    Validate(ctx TenantContext, envelope DelegationEnvelope) (DelegationContext, error)

    // Revoke marks the grant revoked (writes denylist entry with TTL = remaining access lifetime) and logs to audit.
    Revoke(ctx TenantContext, handle DelegationHandle, reason string) error
}
```

The adapter implementation (`DelegationGrantAdapter`) lives outside the domain and imports the JWT/envelope library, the database adapter (`BunMembershipRepository` or its successor), the outbox adapter (ADR-009), and the audit adapter. The AI runtime (`P`) does not implement this port — it consumes it through the `csprng-ai` Temporal namespace interface or through an HTTP/gRPC adapter that validates grants on its behalf.

**Reasoning:** A domain-owned port prevents adapter drift (ADR-015 D6 fitness check: mechanical import-graph test plus checklist). Without a port, the authorization contract would live only in the AI adapter, making revocation and scope changes impossible without AI-runtime deployment. With a port, the Go authority owns the contract; the AI adapter translates.

### D6 — Audit trail: every delegation event is self-auditing

Every delegation lifecycle event (issue, validate, revoke, deny) is written to the audit trail adapter (`docs/architecture/audit-trails.md`). The audit record includes:

- event type (`delegation.issued`, `delegation.validated`, `delegation.revoked`, `delegation.denied`);
- delegator `sub` (opaque);
- delegate identity (exact `kid`-prefix);
- `aud` scope and action allow-list hash (not plaintext actions if the scope is user-sensitive; hash only);
- time bounds (`nbf`, `exp`);
- fingerprint reference (for correlation, not the full envelope);
- result (success / failure with typed error code);
- source namespace/workflow ID (for `csprng-ai` correlation with ADR-002 history).

Audit records are retained per tenant retention policy; purge is enforced at the application layer (not Postgres TTL alone), matching `audit-trails.md` §Retention. The audit adapter is driven by the `DelegationGrantPort`; it does not import AI SDKs.

**Reasoning:** Delegation creates authorization events that outlive the session. Auditing matches auth.md's disclosure rule: every authorization action is recorded. The fingerprint/hash approach avoids exposing user-sensitive scope details in the audit trail if those details are covered by L2 encryption rules.

### D7 — License-first gate for new authorization SDK / envelope format

Before any new authorization envelope format, signing library, or delegation SDK is adopted: a license-policy row must exist in `docs/architecture/license-policy.md` (ADR-010 / TKT-010 convention; ADR-015 D1 license-first rule). The envelope format does not invent a new crypto construction — it uses the existing authority minting keys (ADR-001 L3/L4 key hierarchy) and the standard JWT library (`jwt/v5`, already in `go.mod`). If a different signing mechanism is proposed (e.g., Macaroon-style caveats, or a new envelope standard), the ADR amendment must include a license-policy row and a security review.

**Reasoning:** The delegation mechanism touches authorization and security. The house rules (license-first) apply; ADR-015 established the precedent that even `google/uuid` needed a recorded row before domain admission.

## Consequences

Positive:

- Background AI (`P`) and other non-interactive runtimes (`N`, `CS`, `R`) can perform user-authorized tasks without session tokens, without impersonation, and without break-glass.
- The authorization contract is domain-owned (`DelegationGrantPort`) and adapter-implemented — hexagonal core discipline preserved (ADR-015).
- Revocation aligns with existing token revocation (TTL-bound denylist, auth.md §1); no new revocation infrastructure.
- Audit correlation with Temporal history (`csprng-ai`) is possible without exposing PII in workflow arguments (ADR-002 §History Privacy, opaque envelopes only).
- No new identity topology: worker identity uses ADR-002's exact-`kid`-prefix model; user identity stays opaque `sub`.

Negative / costs:

- A new domain port (`DelegationGrantPort`) increases the interface surface — any change requires ADR amendment (ADR-015 D2: port surface frozen; additions need ticket + ADR amendment).
- The AI adapter (`P`) must implement a translation layer (envelope presentation + validation response parsing) — mapping tax, accepted per ADR-015 negative/consequences.
- The Go authority adapter must validate grants at every call, adding latency. This is acceptable for inference/search (not real-time interactive); if it becomes a bottleneck, a caching adapter (ADR-014 resilience, breaker on data path) can be added in a follow-up ADR amendment, not here.

## Alternatives rejected (and why)

| Alternative                                                              | Why rejected                                                                                                                                                                                                                        |
| ------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Standing service account with user JWT reuse                             | Violates auth.md §1 (no standing decryption/impersonation); violates ADR-001 key hierarchy (user session keys must not leave session chain); contradicts hexagonal core split (JWT mechanics stay in driving adapters, ADR-015 D5). |
| Service account impersonates user (`sub` reassigned to service)          | Violates auth.md §1 stable opaque `sub` (never reassigned, never recycled); breaks RBAC (ADR-004: `current_tenant` pattern requires real user/tenant mapping).                                                                      |
| Break-glass / admin override for AI inference                            | Explicitly excluded by auth.md §1 (`No break-glass`). Overrides cannot be audited as user-authorized actions; creates a standing impersonation path.                                                                                |
| Long-lived bearer tokens for AI runtime                                  | Violates auth.md §1 (short access lifetime + revocation at exchange time). Long-lived tokens outlive user revocation; denylist TTL must match canceled access lifetime.                                                             |
| AI runtime validates its own grants (no Go authority adapter)            | Violates hexagonal core rule (domain owns authorization contract, adapters implement; AI adapter would own both sides). Also breaks audit isolation — AI would audit itself.                                                        |
| Direct Temporal workflow identity as authorization (skip grant layer)    | Temporal worker identity is machine-scoped; it carries no user authorization. Skipping the grant layer would mean any `csprng-ai` worker could act for any user — violates ADR-004 RBAC enforcement.                                |
| Envelope format invents new crypto (not JWT/envelope over existing keys) | License-first gate (D7) applies; no justification for new crypto over existing L3/L4 minting keys (ADR-001).                                                                                                                        |

## Related

- ADR-002 (Temporal/workflows; `csprng-ai` namespace, history privacy, exact-`kid` identity)
- ADR-004 (RBAC/RLS; role/action/permission matrix, `current_tenant`)
- ADR-009 (Outbox pattern; grant record persistence + audit correlation)
- ADR-015 (Hexagonal Go core; port ownership, adapter split, fitness check, license-first)
- ADR-001 (E2EE key hierarchy; authority minting keys separate from user session keys)
- `docs/architecture/auth.md` (§1 invariants: stable `sub`, short lifetime, revocation, no break-glass; §5 Keycloak migration boundary)
- `docs/architecture/temporal-workflows.md` (namespace topology, opaque envelopes, history purge)
- `docs/architecture/module-subsystem.md` (port/adapters relationship)
- `docs/architecture/audit-trails.md` (retention, purge, self-auditing)

## Open constructions (deferred to follow-up ADR or implementation ticket)

- Exact file placement of `DelegationGrantPort` (Seam 2/3 of TKT-053 hexagonal rollout, or new slice).
- Envelope serialization format (JSON + base64 signature vs. compact JWT-style; decision deferred to security review of ADR draft).
- Action allow-list vocabulary mapping to ADR-004 permission matrix (needs RBAC lead review).
- Integration test shape for `csprng-ai` Temporal workflow that consumes delegation grants (needs Temporal SDK adapter design).
- Performance budget for validation adapter (needs measurement before breaker adoption).
- Migration path for any existing AI service that holds long-lived secrets (requires audit + revocation ceremony design).

## Verification notes (for reviewers)

- Confirm `auth.md` §1 invariant `No break-glass` is preserved by every proposal in D1–D7.
- Confirm ADR-015 hexagonal rules are respected: domain port (`DelegationGrantPort`) owns contract; adapter owns implementation; no AI SDK import in domain; JWT/envelope mechanics stay in adapter (D5 split matches D5 of ADR-015).
- Confirm ADR-002 identity model (`exact-`kid`-prefix subjects`) is reused without modification.
- Confirm ADR-009 outbox pattern applies (grant record persistence + audit correlation).
- Confirm license-first (D7) is satisfied: no new SDK proposed; envelope uses existing `jwt/v5` and `google/uuid`.
- Confirm ADR-001 key hierarchy is not violated: user session keys stay in session chain; delegation uses authority minting keys.
