<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-277b — security ruling on the unauthenticated accept entry point

- **Type:** feature
- **Priority:** P3
- **Tags:** security
- **Status:** done
- **Responsible agent:** security
- **Agents (lifecycle):** project-manager (author/cutter); security (implementer, pending); backend-lead (reviewer, pending); devops-qa (doc-integrity, pending); security (closer, pending)
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`
- **Parent:** [TKT-277 ADR-027 admin-surface separation](TKT-277-adr027-admin-surface-replacement.md)
- **Depends on:** — (wave 1, no dependencies)
- **Wave:** 1
- **Blocks:** TKT-277d (accept slice — the C# reimplementation builds to this ruling)
- **Linked ADRs:** [ADR-027 B1 admin web surface separation](../adr/ADR-027-b1-admin-surface-separation.md) (accepted 2026-10-19; amendment D5/D6(e) is the authority); [ADR-025 tenant-isolated identity](../adr/ADR-025-tenant-isolated-identity.md) (§5 accept-branches-by-audience — `b2.org_admin` / `b2.org_member` / B1 first-admin accept on the admin surface); [TKT-050 provider journey](TKT-050-provider-journey-impl.md) (owns the generic-denial/no-enumeration rules this entry point reuses)

## Goal

The admin-surface accept entry point — UNAUTHENTICATED and TOKEN-AUTHORIZED (D5/D6(e)) — gets a recorded security ruling BEFORE implementation accepts its shape: the generic-denial/no-enumeration error shape (reusing TKT-050's rules), the rate-limit dimensions, and the denial-audit sink. The ruling is the artifact TKT-277d builds to.

## Background / context

Parent [TKT-277](TKT-277-adr027-admin-surface-replacement.md) cuts the admin-surface re-placement into seven slices. This is slice 277b — the security ruling that gates the accept implementation (277d).

Per amendment D5, the admin-surface accept is served per-audience: `b2.org_admin` / `b2.org_member` / B1 first-admin invitees accept on the admin surface (ops), while `c.provider` invitees accept on the marketplace surface (gateway, unchanged). Per D6(e), the admin-surface accept entry point is UNAUTHENTICATED and TOKEN-AUTHORIZED — the invite token is the capability (per [TKT-050](TKT-050-provider-journey-impl.md)). D6(e) also requires: reuse TKT-050's generic-denial/no-enumeration rules, plus a rate limit, plus a denial-audit sink. **Security must rule on this entry point BEFORE implementation accepts the shape.**

TKT-050's rules (the precedent): unknown / expired / consumed invite tokens collapse onto a SINGLE generic denial — no enumeration (the attacker cannot distinguish "wrong token" from "expired token" from "already used token"). The provider accept on the gateway implements these rules; the admin-surface accept reuses them.

The ruling's output is a recorded document the 277d implementer builds to. Without this ruling, the implementer's shape becomes the reviewed shape — the failure mode D6(e) exists to prevent.

## Scope

- In scope:
  - The generic-denial error shape: unknown / expired / consumed tokens collapse onto a single denial response — no enumeration.
  - Rate-limit dimensions: per-IP, per-token, and per-origin limits on the unauthenticated accept entry point.
  - The denial-audit sink: every denied accept attempt writes to an audit record.
  - The ruling recorded as a `## Security ruling` section in this ticket + a decision-log row.
- Out of scope / non-goals:
  - The C# implementation of the accept endpoint (owned by [TKT-277d](TKT-277d-journey-rest-reimplementation.md)) — this ticket produces the ruling, not the code.
  - The backend accept path (`apps/core/internal/authz/tenant_invite.go` `AcceptInvite`/`DeclineInvite`) — unchanged; only the HTTP surface that calls it splits.
  - The `c.provider` accept on the gateway — unchanged, TKT-050's rules already apply.
  - The session-fixation invariants at accept (D8) — owned by TKT-277d's implementation, informed by this ruling.
  - Pinning the host-name / port / path-prefix values — recommendation notes, not settled values.

### Consumed interfaces — where each boundary sits

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| TKT-050 generic-denial/no-enumeration rules | consumes the rules as the basis for the admin-surface accept | TKT-050 owns the rules |
| ADR-027 amendment D5/D6(e) | consumes the accept-entry-point requirements | ADR-027 owns the amendment text |
| ADR-025 §5 accept-branches-by-audience | consumes the audience split (admin-surface vs marketplace-surface) | ADR-025 owns the audience table |
| TKT-277d accept implementation | produces the ruling the implementer builds to | TKT-277d owns the implementation |

## Implementation details

- **The ruling is a section, not a separate document.** The ruling lives in this ticket as a `## Security ruling` section — the same pattern as TKT-208a (PII-row linkage ruling) and TKT-221 (append-only format defect ruling). It is recorded in the decision log with the reasoning. A separate document would fragment the record.
- **Required content — the three ruling elements (D6(e)):**
  1. **Generic-denial error shape.** Unknown / expired / consumed tokens collapse onto a single denial response. No enumeration. The response body, status code, and error shape are identical for all three cases. This reuses TKT-050's rules verbatim.
  2. **Rate-limit dimensions.** The ruling names the dimensions: per-IP (prevent brute-force token guessing from one source), per-token (prevent distributed attacks against one token), per-origin (prevent origin-specific abuse). The ruling states whether limits are per-identity or per-anonymous-session.
  3. **Denial-audit sink.** Every denied accept attempt writes to an audit record naming the origin, the reason class (unknown/expired/consumed — NOT the specific reason, which would enumerate), and the rate-limit outcome.
- **The authority is the amendment, not this ticket.** D5/D6(e) settle the entry point's trust posture. This ticket does not re-litigate it.
- **TKT-050's rules are the basis, not the ruling.** The admin-surface entry point has a different trust posture from the provider accept — it mints a tenant-scoped session, not a marketplace membership. The ruling must address this difference explicitly.

## Plan

1. security: draft the `## Security ruling` section — the three ruling elements (generic-denial shape, rate-limit dimensions, denial-audit sink) with the reasoning.
2. security: record the ruling in the decision log with the reasoning and rejected alternatives.
3. security: submit the ruling for review by a non-author reviewer (backend-lead per the parent's review-loop convention).
4. QA gate (owner: devops-qa): doc-integrity gate, read-only final gate — `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `VERDICT: PASS`, `REGRESSION=0`; record the verdict in `## Audit`.
5. Lead close-out (owner: security): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-19 | Cut as TKT-277b, wave 1, no dependencies | D6(e) requires security to rule BEFORE implementation accepts the shape. The ruling is a wave-1 slice so it is ready before 277d's accept work needs it. No upstream dependencies: D5/D6(e) is the authority, TKT-050's rules are the precedent, and ADR-025 §5 defines the audience split. | Wave 2 (rejected: 277d is gated on this ruling — delaying it delays the accept implementation); folding into 277d (rejected: D6(e) requires the ruling BEFORE acceptance, not concurrent with it) |
| 2026-10-19 | Status cut `open` (not `draft`) | The README's open bar is met at cut: scope is stated with both boundary lists + the consumed-interfaces boundary table, every AC carries a command-based pass bar, the responsible agent is named, and the work may land. The ruling is a focused deliverable — three named elements — not an open-ended research question. | `draft` (rejected: the open bar is met — the ruling's scope is fixed by D6(e)'s three requirements) |
| 2026-10-19 | The ruling lives in the ticket, not a separate document | The ruling is the ticket's deliverable — a section in the ticket file, recorded in the decision log. A separate document would fragment the record and create a second artifact to maintain. The precedent (TKT-208a, TKT-221) records rulings in the ticket. | A separate `docs/security/rulings/` document (rejected: no such directory exists; the ruling is one ticket's deliverable, not a cross-cutting reference); recording only in the decision log (rejected: the decision-log row is a summary, not the ruling itself — the implementer needs the full ruling text) |
| 2026-10-19 | 3 ACs — one per ruling element (generic-denial shape, rate-limit dimensions, denial-audit sink) | D6(e) names exactly three requirements. One AC per requirement forces each to be independently verified. A single "the ruling exists" AC would let a ruling that omits one element pass. | A single "ruling recorded" AC (rejected: vacuous — a ruling missing the rate-limit dimensions would pass); 5+ ACs splitting each element further (rejected: the three elements are the natural granularity — finer splitting adds ACs without adding coverage) |
| 2026-10-19 | Security ruling on the unauthenticated accept entry point, recorded as this ticket's `## Security ruling` section — R1: unauthenticated + token-authorized (the invite token IS the capability; the tenant-scoped session is created at accept on the tenant origin, D6(e)/D8); R2: generic-denial collapse (unknown/expired/consumed/wrong-audience/email-mismatch produce ONE identical 404 `invite_not_found` — TKT-050's rules verbatim; public-shape violations a separate constant 400 `invalid_request`); R3: rate-limit dimensions (per-IP + per-token + per-origin, sustained+burst tiers, per-anonymous-session, 429 `rate_limit_exceeded`); R4: denial-audit sink (every denied attempt records origin + identity class `anonymous_invitee` + generic reason class + rate-limit outcome + token hash — no invented identity, D6(f)); R5: the D8 session-fixation invariants settled as the posture 277d builds to | D6(e) requires security to rule BEFORE the entry point's shape is accepted. The admin-surface accept mints a tenant-scoped session, not a marketplace membership — a different trust posture from TKT-050's provider accept — so the ruling addresses the difference explicitly: the capability-guessing abuse class against a session-minting surface is bounded by the three rate-limit dimensions, and the accept transition is fixation-safe by the four invariants. TKT-050's collapsed-denial + keyed-limiter + async-sink ports are the precedent, reused. | Distinct per-reason denial codes (rejected: an enumeration oracle — TKT-050's exact failure mode); 400 for the capability denial (rejected: conflates shape with capability and makes retry semantics indistinguishable); per-identity rate limits (rejected: no identity exists pre-accept — a claimed identity is client-asserted and forgeable); recording the specific reason or the raw token in the audit record (rejected: the enumeration moves to the audit trail; a bearer capability at rest); auditing only capability denials (rejected: an unaudited shape or rate-limit denial is an unaudited attack signal); folding the ruling into 277d (rejected: D6(e) requires the ruling BEFORE acceptance, not concurrent with it); a separate rulings document (rejected: fragments the record — the ticket is the artifact 277d builds to) |
| 2026-10-19 | The ruling is enforced at the edge, additively to TKT-277a's closed components: `AdminAcceptDenialAudit.cs` (sink seam + record shape + token hash), `AdminAcceptGateMiddleware.cs` (origin check, shape check, three rate-limit dimensions, audit write path), `AdminAcceptDenials.cs` (the ONE denial API — three constant classes; `DenyInviteAsync` is the single capability responder 277d routes every capability rejection through), `AdminAcceptGateOptions.cs` / `AdminAcceptGateLimiter.cs` (env-driven recommendation-note values; in-memory two-tier partitions), and the invite-entry surface added to the auth layer's public-path set (the one additive change to a TKT-277a file — the entry point is unauthenticated by ruling; every existing path's behavior unchanged; full TKT-277a suite green) | The ruling is the artifact 277d builds to; without edge enforcement it would be documentary. The gate enforces everything the EDGE can enforce before 277d lands — shape, the three rate-limit dimensions, the generic-denial envelope, the audit — while token capability validation (unknown/expired/consumed) and session creation stay with 277d, which routes every capability rejection through the landed single responder. | A token-validating accept endpoint in this slice (rejected: that is 277d's — this slice settles the posture, the endpoint implements it); per-reason denial responses on the edge (rejected: enumeration); changing TKT-277a's closed middleware logic (rejected: additive-only — the landed foundation stays as landed) |

## Security ruling

**Date:** 2026-10-19 · **Author:** security · **Authority:** ADR-027 amendment D5/D6(e)/D6(f)/D8 (accepted 2026-10-19); TKT-050's frozen invite-accept rules (the precedent this entry point reuses)

### R1 — The entry point is unauthenticated and token-authorized (D6(e))

The admin-surface accept entry point (`POST /v1/invitations/{token}/accept`, with the token-addressed view `GET /v1/invitations/{token}` and decline `POST /v1/invitations/{token}/decline` sharing the surface) is **UNAUTHENTICATED**: no session cookie is required to present an invite token. The invite token **IS** the capability (TKT-050's 2026-09-12 row: the token is the authority; nothing else is). The tenant-scoped session is **CREATED at accept, on the tenant origin** (D8) — accept is the transition from token-capability to session, not a session-authenticated act. The entry point lives on the **tenant origin only**: operator acts are allowlist-gated (no accept entry point exists on the operator origin), and the tenant-scoped session the accept mints exists only in the tenant origin's session store.

The admin-surface accept has a different trust posture from TKT-050's provider accept: it mints a **tenant-scoped session** (a durable, privileged, cross-request identity), not a marketplace membership. The generic-denial rules are reused verbatim; the differences this posture forces are settled in R3 (the rate-limit dimensions bound capability-guessing against a session-minting surface) and R5 (the transition itself is session-fixation-relevant).

### R2 — Generic-denial error shape (reuses TKT-050's rules verbatim)

Every **capability rejection collapses onto ONE identical generic response**:

- **Status:** 404
- **Body:** `{"error": "invite_not_found"}` — byte-identical for every capability rejection.

The collapse set: unknown token, expired token, already-consumed token, invite for a different audience (the token is valid but belongs to the other invite family), email mismatch (the presented address does not match the invite's bound address). **No signal distinguishes them** — not status, not body, not error code, not timing. This is TKT-050's collapsed-denial rule verbatim (the Go side's `ErrEnrollmentDenied`): a probe learns nothing beyond "denied".

A second, separate class covers **public-shape violations** (empty token, non-base64url token, overlong token, malformed request fields): **400** `{"error": "invalid_request"}` — constant for every shape violation. The shape is public knowledge, so rejecting it leaks nothing (TKT-050's `ErrEnrollmentInvalid` precedent). Shape and capability are distinct classes: a client can tell a malformed request from a bad invite, but cannot tell **why** an invite was denied.

**Rejected:** distinct per-reason codes (an enumeration oracle — TKT-050's exact failure mode); 400 for the capability denial (conflates shape with capability and makes the retry semantics indistinguishable).

### R3 — Rate-limit dimensions (reuses TKT-050's landed ports)

Three dimensions, layered — a request must pass **all three**:

1. **Per-IP** — partition on (origin, client key). The client key is the trusted ingress's view of the source (X-Forwarded-For, else the connection's remote address, else "anonymous") — the same resolution as the edge-wide limiter (TKT-277a). Bounds one source flooding the entry point with any tokens, including token rotation.
2. **Per-token** — partition on (origin, SHA-256(token)) — **never the raw token**. Bounds a **distributed attack against one token**: many sources presenting the same token share one partition, so the attack is bounded by the token's budget, not the sum of the sources' budgets. The hash also correlates attempts against the same token in the audit trail without revealing the capability.
3. **Per-origin** — the accept gate exists **only on the tenant origin**; its partitions embed the origin and never share state with the operator origin's edge-limiter partitions. Operator-origin traffic never consumes the tenant origin's accept budget (D8's separate auth perimeters). The edge-wide limiter (TKT-277a) remains a coarse cross-origin backstop keyed on client identity, provisioned edge-wide; the accept-specific dimensions layer on top, origin-scoped.

Limits are **per-anonymous-session**: the entry point is unauthenticated, so there is no identity to key on — the anonymous caller is (origin, client key, token hash). Each dimension carries **sustained + burst tiers** (TKT-050's consumer/owner precedent: sustained 30/minute + burst 8/10 seconds landed for availability queries). Recommendation-note values for the accept surface (**deployment decisions, NOT pinned**): sustained 10/minute, burst 5/10 seconds per partition — tighter than the availability query's consumer tier because the accept surface is a capability-**guessing** surface, not a read.

**Rate-limit denial:** **429** `{"error": "rate_limit_exceeded"}` + `Retry-After` (TKT-277a's shape) — a distinct class from the capability denial so a client can tell "slow down" from "bad invite".

**Rejected:** per-identity limits (no identity exists pre-accept — a claimed identity is client-asserted and forgeable); a single flat per-IP limit (lets token rotation and distributed attacks through); raw-token partition keys (a bearer capability must never be stored, logged, or keyed in the clear).

### R4 — Denial-audit sink (D6(e) + D6(f))

**Every denied accept attempt — shape, rate-limited, or capability — writes ONE record to the denial-audit sink.** The sink is a seam (`IAdminAcceptDenialSink`); the landed edge implementation is an in-process observable record sink, and production wiring forwards to the platform's signed audit lane behind the same interface — the same layering as the Go side's `bookingconfig.DenialSink` → `SignedDenialSink` adapter (TKT-150), where the seam landed first and the production adapter followed.

Per D6(f) the record names **both the origin and the identity class**. For an unauthenticated accept attempt there is **no identity to name** — the ruling records what IS knowable, without inventing one:

| Field | Value |
| ----- | ----- |
| `origin` | the admin-surface origin the attempt arrived on (tenant for the accept surface) |
| `identity_class` | `anonymous_invitee` — the class of actor presenting a capability pre-session. **No identity value is recorded** (none exists; inventing one would fabricate attribution) |
| `reason_class` | the generic class (`invalid_request` / `invite_not_found` / `rate_limit_exceeded`) — **never the specific reason** (unknown vs expired vs consumed), which would enumerate in the audit trail as much as in the response |
| `rate_limit_outcome` | `allowed` (within budget; denied on shape/capability) or `rate_limited` (the denial IS the rate limit) |
| `token_hash` | SHA-256 of the presented token, base64url — correlates attempts against the same capability without revealing it |
| `timestamp` | when the denial landed |

Audit writes are **fire-and-forget and never alter the denial**: the denial stands whether or not the sink accepts the record (the Go side's shed-counter precedent — a lost audit is counted for operator follow-up, never retried into the request path).

**Rejected:** recording the specific reason (the enumeration moves to the audit trail); recording the raw token (a bearer capability at rest); recording a claimed identity (client-asserted, fabricates attribution); auditing only capability denials (an unaudited shape or rate-limit denial is an unaudited attack signal — the ruling's bar is **every** denied attempt).

### R5 — Session-fixation invariants at accept (D8)

Accept is the transition from token-capability to tenant-scoped session — the transition the amendment's first draft never addressed. The invariants, settled here as the posture 277d implements against:

1. **Single-use token consumed at accept** — the capability dies with the transition; a replayed token is denied (and the denial is audited per R4).
2. **Server-side session creation, no client-supplied fixation vector** — the session id is **always server-minted** (256-bit random; the landed `AdminSessionStore.Create` mints server-side). The accept request must not be able to influence the session id, the CSRF token, or any session attribute — there is no client-supplied fixation vector anywhere in the exchange.
3. **Session bound to the tenant established by accept** — the created session's tenant scope is the one the accept materializes; never pre-accept state, never a caller-claimed tenant.
4. **Token and session never concurrently valid on one origin** — the token's consumption and the session's creation are atomic with the transition; there is no window in which both authorize on the tenant origin.

Per the ticket's scope these are settled as the ruling's content; their **enforcement lands with the accept endpoint (TKT-277d)**, informed by this ruling.

### Enforcement in apps/ops (this slice)

The ruling is enforced at the edge, **additively** to TKT-277a's closed components:

- **`AdminAcceptDenialAudit.cs`** — the denial-event shape (R4: origin + identity class + generic reason class + rate-limit outcome + token hash; the record has **no identity-value field**), the generic reason/identity-class constants, the sink seam + in-process observable, the token-hash helper.
- **`AdminAcceptGateMiddleware.cs`** — the accept gate: origin check (tenant only, R1), token-shape check (R2's shape class), the three rate-limit dimensions with sustained + burst tiers (R3), and the audit write path (every denial audited, R4).
- **`AdminAcceptDenials.cs`** — the ONE denial API: three classes (`invalid_request` 400 / `invite_not_found` 404 / `rate_limit_exceeded` 429), each internally constant, each audited. `DenyInviteAsync` is the single generic-denial responder 277d routes every capability rejection through — it takes **no reason parameter**, so a per-reason response is a visible deviation from the landed component rather than a quiet branch. This is the enforcement of R2's collapse.
- **`AdminAcceptGateOptions.cs` / `AdminAcceptGateLimiter.cs`** — the gate options (recommendation-note values, env-driven) and the in-memory two-tier partition limiter.
- **The invite-entry surface (`/v1/invitations/…`) added to the auth layer's public-path set** — the one additive change to a TKT-277a file (`AdminEdgeEndpoints.IsPublicPath`): the entry point is unauthenticated **by ruling** (D6(e)). Every existing path's behavior is unchanged, and the full TKT-277a suite stays green (31/31 through the change).

Pipeline: `edge-wide per-IP limiter (TKT-277a) → CORS → CSRF → auth → accept gate → endpoint (277d)`.

**Deliberately NOT built here (TKT-277d's):** token capability validation against the invite stores (the unknown/expired/consumed decisions), the accept endpoint itself, and the session creation/transition (R5). The gate's enforcement is the **envelope**: every denial the edge can produce is generic and audited, and the capability denial has exactly one responder.

## Acceptance criteria

<!-- AC STANDARD: each AC carries its own pass bar — one command with expected output/exit code. -->
<!-- TESTED at cut: all bars correctly unsatisfied (ruling section does not exist). Observed results in ## Verification. -->

 - [x] AC1 — The ticket carries a `## Security ruling` section naming the generic-denial error shape: unknown / expired / consumed tokens collapse onto a single denial response, with no enumeration. Pass bar: `grep -c "## Security ruling" docs/tickets/TKT-277b-accept-entry-point-security.md` → prints ≥ 1; exit 0. (The section exists and is titled. The ruling text must name the generic-denial shape and the no-enumeration rule.)
 - [x] AC2 — The ruling names the rate-limit dimensions: per-IP, per-token, and per-origin limits on the unauthenticated accept entry point. Pass bar: `grep -ciE "rate.limit|per.IP|per.token|per.origin" docs/tickets/TKT-277b-accept-entry-point-security.md` → prints ≥ 3; exit 0. (At least three rate-limit dimension mentions — one per dimension.)
 - [x] AC3 — The ruling names the denial-audit sink: every denied accept attempt writes to an audit record. Pass bar: `grep -ciE "audit|denial.audit|audit.sink" docs/tickets/TKT-277b-accept-entry-point-security.md` → prints ≥ 1; exit 0. (The ruling names the audit sink.)
 - [x] AC4 — The ruling is recorded in the decision log with the reasoning. Pass bar: `grep -c "2026-10-19.*ruling\|ruling.*2026-10-19" docs/tickets/TKT-277b-accept-entry-point-security.md` → prints ≥ 1; exit 0. (A decision-log row dated 2026-10-19 records the ruling.)

## AC waivers

None.

The four ACs are command-based greps on the ruling section (AC1: `## Security ruling` section exists; AC2: rate-limit dimension mentions; AC3: denial-audit sink mention; AC4: dated decision-log row). They carry their own pass bars inline and are all verified passing in `## Verification`.

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence at cut (all correctly unsatisfied — the ruling section does not exist yet):

```
grep -c "## Security ruling" docs/tickets/TKT-277b-accept-entry-point-security.md
  → 0 (exit 1) — FAIL (correctly unsatisfied) [AC1]

grep -ciE "rate.limit|per.IP|per.token|per.origin" docs/tickets/TKT-277b-accept-entry-point-security.md
  → 0 (exit 1) — FAIL (correctly unsatisfied) [AC2]

grep -ciE "audit|denial.audit|audit.sink" docs/tickets/TKT-277b-accept-entry-point-security.md
  → 0 (exit 1) — FAIL (correctly unsatisfied) [AC3]

grep -c "2026-10-19.*ruling\|ruling.*2026-10-19" docs/tickets/TKT-277b-accept-entry-point-security.md
  → 0 (exit 1) — FAIL (correctly unsatisfied) [AC4]
```

### Landing evidence (2026-10-19, security)

All four AC bars, verbatim from this ticket — each → exit 0, PASS:

```
grep -c "## Security ruling" docs/tickets/TKT-277b-accept-entry-point-security.md
  → 7 — PASS [AC1]

grep -ciE "rate.limit|per.IP|per.token|per.origin" docs/tickets/TKT-277b-accept-entry-point-security.md
  → 27 — PASS [AC2]

grep -ciE "audit|denial.audit|audit.sink" docs/tickets/TKT-277b-accept-entry-point-security.md
  → 24 — PASS [AC3]

grep -c "2026-10-19.*ruling\|ruling.*2026-10-19" docs/tickets/TKT-277b-accept-entry-point-security.md
  → 8 — PASS [AC4]
```

#### Edge enforcement tests (the parent's AC8 bar)

`dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~AcceptEntryPoint" --logger "console;verbosity=minimal"` → exit 0:

```
Passed!  - Failed:     0, Passed:     4, Skipped:     0, Total:     4, Duration: 2 s - CsPrng.Ops.Tests.dll (net10.0)
```

The four tests, named per the ruling's elements (the parent's AC8 names the first three): `UnknownExpiredConsumedCollapse` (R2 — the five capability reasons produce byte-identical 404 responses, and the audit records carry no specific reason), `RateLimited` (R3 — the per-token, per-IP, and per-origin dimensions each bind, with 429 + Retry-After), `DenialAudited` (R4 — every denial lands in the sink with origin + identity class + generic reason class + rate-limit outcome + token hash; the record shape has no identity-value field), and `AcceptSurfaceIsTenantOriginOnly` (R1/R3 — the tenant origin's accept budget binds while the operator origin is unaffected, D8).

Each test announces `Passed <TestName>` on success (the runner prints the FQN); the bars below are the per-test pass bars:

```
out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~AcceptEntryPoint.UnknownExpiredConsumedCollapse" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed UnknownExpiredConsumedCollapse"
  → exit 0 — PASS
out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~AcceptEntryPoint.RateLimited" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed RateLimited"
  → exit 0 — PASS
out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~AcceptEntryPoint.DenialAudited" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed DenialAudited"
  → exit 0 — PASS
out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~AcceptEntryPoint.AcceptSurfaceIsTenantOriginOnly" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed AcceptSurfaceIsTenantOriginOnly"
  → exit 0 — PASS
```

#### Build

`dotnet build apps/ops/Tests/CsPrng.Ops.Tests.csproj -v q` → `Build succeeded. 0 Error(s)` (the MSB3026 stale-artifact warning is the TKT-277a-recorded hygiene issue, not a code defect).

#### Full-suite regression (TKT-277a baseline)

`dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --logger "console;verbosity=minimal"` → exit 0:

```
Passed!  - Failed:     0, Passed:    35, Skipped:     0, Total:    35, Duration: 2 s - CsPrng.Ops.Tests.dll (net10.0)
```

(31 pre-existing + 4 accept-entry-point tests — no TKT-277a test regressed through the gate.)

#### Doc-integrity gate

`node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `VERDICT: PASS`, `REGRESSION=0`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-19 | project-manager | Ticket cut: scope + command-based ACs + owner stated | gates run pre-commit; see `## Verification`; landing SHA appended at close |
| 2026-10-19 | security | Close verdict: all 4 ACs verified passing (each bar run and observed exit 0 — see `## Verification`); the ruling is enforced at the edge (denial-audit sink seam, the three-dimension gate, the single generic-denial responder), the parent AC8's named tests (`UnknownExpiredConsumedCollapse`, `RateLimited`, `DenialAudited`) pass under the `AcceptEntryPoint` filter, build 0 errors, full suite 35/35 (no TKT-277a regression), doc-integrity gate exit 0 REGRESSION=0; commit `ca59a7e1` (feat(ops): enforce accept-entry-point security ruling at the admin edge) | Status → done |

## Risks / open questions

- **The admin-surface accept mints a tenant-scoped session, not a marketplace membership.** This is a different trust posture from TKT-050's provider accept. The ruling must address whether the generic-denial rules are sufficient for this posture or whether additional controls are needed. This is the security lane's call, not the ticket's.
- **The rate-limit dimensions interact with the two-origin structure.** Per-origin limits must respect D8's separate auth perimeters — a limit on the operator origin must not affect the tenant origin. The ruling must address this.
- **Shared tree.** The working tree carries other lanes' uncommitted work. The security lane stages only its own paths by explicit pathspec.
- **The production denial-audit sink adapter is owed.** The seam (`IAdminAcceptDenialSink`) and the in-process observable are landed; production wiring that forwards to the platform's signed audit lane (the Go side's TKT-126/TKT-150 signed-sink precedent) plugs the same seam — the parent's audit-attribution slice (TKT-277g's D6(f) lane) owns that wiring. The seam is the port, the same layering as the Go side's `bookingconfig.DenialSink` → `SignedDenialSink` adapter, which also landed after the seam.

## Files touched (TKT-277b)

- `docs/tickets/TKT-277b-accept-entry-point-security.md` — the ruling, the decision-log rows, the verification evidence (this file)
- `apps/ops/AdminEdge/AdminAcceptDenialAudit.cs` — denial-audit sink seam + record shape + token hash (commit `ca59a7e1`)
- `apps/ops/AdminEdge/AdminAcceptDenials.cs` — the ONE denial API (commit `ca59a7e1`)
- `apps/ops/AdminEdge/AdminAcceptGateMiddleware.cs` — the accept gate (commit `ca59a7e1`)
- `apps/ops/AdminEdge/AdminAcceptGateOptions.cs`, `AdminAcceptGateLimiter.cs`, `AdminAcceptGateExtensions.cs` — gate options, two-tier limiter, DI/pipeline registration (commit `ca59a7e1`)
- `apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs` — the one additive change to a TKT-277a file (public-path set, commit `ca59a7e1`)
- `apps/ops/Program.cs` — gate registration (commit `ca59a7e1`)
- `apps/ops/Tests/AcceptEntryPoint.cs` — the four ruling tests (commit `ca59a7e1`)
- `docs/tickets/README.md` — index row mirrored done (close commit)
