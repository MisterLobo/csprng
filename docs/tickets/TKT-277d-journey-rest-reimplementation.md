<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-277d — C# reimplementation of the admin-side journey REST APIs in `apps/ops`

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`
- **Parent:** [TKT-277 ADR-027 admin-surface separation](TKT-277-adr027-admin-surface-replacement.md)
- **Depends on:** [TKT-277a](TKT-277a-ops-edge-foundation.md) (ops edge foundation — auth/CORS/rate-limit/session/allowlist); [TKT-277b](TKT-277b-accept-entry-point-security.md) (security ruling on the accept entry point)
- **Wave:** 2
- **Blocks:** TKT-277e (admin UI), TKT-277g (end-to-end verification), TKT-277c (the trim)
- **Linked ADRs:** [ADR-027 B1 admin web surface separation](../adr/ADR-027-b1-admin-surface-separation.md) (accepted 2026-10-19; amendment D4/D5/D6(e)/D6(f)/D7/D8 is the authority); [ADR-025 tenant-isolated identity](../adr/ADR-025-tenant-isolated-identity.md) (§1 operator trust function, §5 accept-branches-by-audience); [ADR-017 OPAQUE-first auth](../adr/ADR-017-auth-constructions.md) (pinned auth construction); [TKT-049 tenant journey implementation](TKT-049-tenant-journey-impl.md) (owns the frozen endpoint table — the reference oracle)

## Goal

The admin-side endpoints from TKT-049's frozen endpoint table are reimplemented in C# in `apps/ops`, tested field-by-field against the frozen NestJS reference (`apps/gateway/src/tenant-journey/`). The admin-surface accept endpoints (`b2.org_admin` / `b2.org_member` / B1 first-admin) are built to the [TKT-277b](TKT-277b-accept-entry-point-security.md) ruling and the D8 session-fixation invariants. Per-identity audit attribution (D6(f)) is implemented.

## Background / context

Parent [TKT-277](TKT-277-adr027-admin-surface-replacement.md) cuts the admin-surface re-placement into seven slices. This is slice 277d — the wave-2 C# reimplementation.

Per amendment D4, the admin-side journey REST APIs are reimplemented in C# in `apps/ops`, tested field-by-field against the frozen NestJS implementation. The frozen NestJS module (`apps/gateway/src/tenant-journey/`) is the reference spec — it remains on the gateway serving the participant half (provider accept, provider-facing reads). D7 supersedes the TKT-049 2026-09-12 placement decision for admin-surface traffic only; the frozen contract fields stand.

The frozen endpoint table (TKT-049's Risks section, 10 endpoints): `slugs/:slug/available`, `tenants` POST/GET/PATCH, `tenants/:slug/status`, `tenants/:slug/complete`, `tenants/:slug/retry`, `tenants/:slug/invitations` POST/GET. The admin-side endpoints are the operator half (tenant CRUD, provisioning status/retry, invite create/list, wizard, completion) + the admin-surface accept endpoints (D5). The participant half (provider accept, provider-facing reads) stays on the gateway.

The NestJS reference at cut: `apps/gateway/src/tenant-journey/` contains `tenant-journey.controller.ts` (the frozen controller with all 10 endpoints), `tenant-journey.service.ts`, `backends.ts`, `dto.ts`, `tenant-journey.controller.spec.ts`, `tenant-journey.registration.spec.ts`, `backends.spec.ts`, `jwt-hook.ts`. The core contracts are in `apps/core/internal/journey/contracts_draft.go` and `apps/core/internal/journey/service.go`.

## Scope

- In scope:
  - The admin-side endpoints from TKT-049's frozen endpoint table, reimplemented in C# in `apps/ops`: tenant create/read/update, provisioning status/retry, invite create/list (operator half + b2.org_admin/b2.org_member), the org/team/billing wizard surface, completion.
  - The admin-surface accept endpoints (`b2.org_admin` / `b2.org_member` / B1 first-admin) built to the [TKT-277b](TKT-277b-accept-entry-point-security.md) ruling (generic-denial/no-enumeration, rate-limit, denial-audit sink) and the D8 session-fixation invariants.
  - Field-by-field contract tests against the frozen NestJS reference — the C# tests assert the same contract fields the NestJS tests assert.
  - Per-identity audit attribution (D6(f)): every admin-edge audit record names BOTH origin and identity class.
  - The ops→core gRPC hop held to the same mTLS/service-identity/network-policy standard as the gateway's hop (D6(d)).
- Out of scope / non-goals:
  - Any change to the frozen contract fields — slug rule, idempotency keys, token-free views, state machine, error codes, status-code translation, `ErrorEnvelope` shapes. Placement only (D7).
  - The backend accept path (`apps/core/internal/authz/tenant_invite.go` `AcceptInvite`/`DeclineInvite`) — unchanged.
  - The gateway's participant half — provider accept, provider-facing reads, the frozen NestJS reference itself.
  - The `apps/admin` Next.js UI (owned by [TKT-277e](TKT-277e-admin-nextjs-ui.md)).
  - The ops edge foundation (owned by [TKT-277a](TKT-277a-ops-edge-foundation.md)) — this slice builds on it.
  - Host routing / edge wiring (owned by [TKT-277f](TKT-277f-host-routing-edge-wiring.md)).

### Consumed interfaces — where each boundary sits

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| Frozen endpoint table / contract fields | read-only reference; the C# tests assert against it; no edits | [TKT-049](TKT-049-tenant-journey-impl.md) owns the frozen contract (pristine oracle) |
| `apps/core` `TenantJourneyService` gRPC + `AcceptInvite`/`DeclineInvite` | caller over gRPC (ops→core hop held to the same mTLS standard as the gateway's hop, D6(d)); no proto or core change | core owns the service; gateway's hop is the posture precedent |
| `apps/ops` edge foundation (277a) | consumer — the reimplementation builds on the hardened edge | TKT-277a owns the edge foundation |
| `apps/ops` runtime (TKT-061) | gains the admin HTTP journey controllers + contract tests | TKT-061 owns the runtime's health/metrics/Signal-proxy baseline |
| `apps/gateway` `tenant-journey` module | read-only reference — the NestJS module remains the reference spec and serves the participant half | gateway keeps the participant half + the reference spec |
| [TKT-277b](TKT-277b-accept-entry-point-security.md) ruling | consumer — the accept endpoints are built to the ruling | TKT-277b owns the ruling |

## Implementation details

- **The reference oracle is TKT-049 + the frozen NestJS module.** The C# reimplementation is tested field-by-field against `apps/gateway/src/tenant-journey/` (controller + specs), TKT-049's frozen endpoint table and state machine, and `apps/core/internal/journey/contracts_draft.go`. Contract drift is a testable property: the C# tests assert the same contract. If a field-by-field mismatch is found, it is a C# defect to fix in `apps/ops`, never a license to edit the frozen NestJS reference or the frozen endpoint table.
- **What is reimplemented (D4):** the admin-side endpoints from TKT-049's frozen endpoint table — tenant create/read/update, provisioning status/retry, invite create/list (operator half), the org/team/billing wizard, completion, and the admin-surface accept endpoints (D5). The NestJS module remains the reference spec and serves the participant half on the gateway.
- **Test naming convention.** Tests live under the `TenantJourneyContract`, `AcceptEntryPoint`, `SessionFixation`, and `AuditAttribution` filters in `apps/ops/Tests/`. The parent's AC7–AC10 run these filters at the aggregate level; this ticket's ACs are the individual component bars.
- **Session-fixation invariants (D8):** single-use token consumed at accept; session created server-side with no client-supplied identifier; session bound to the tenant established by accept; token-exchange and session never concurrently valid on one origin.
- **Audit attribution (D6(f)):** per-identity — operator-origin acts carry the operator-allowlist identity; tenant-origin acts carry the founder tenant-scope identity (`tenant_id`-scoped per ADR-025). Every admin-edge audit record names BOTH origin and identity class.
- **Recommendation-note values are NOT pinned.** Hosts `admin.csprng.io` / `tenant.csprng.io`; ports `:8082` code / `:8083` host; path prefix `/v1/...` (no gateway `api` prefix). Treat as recommendations pending pin + security review.

## Plan

1. backend-dev: pin the admin-side endpoint contracts from the frozen NestJS reference (`apps/gateway/src/tenant-journey/tenant-journey.controller.ts` + specs + TKT-049's frozen endpoint table) as read at implement time — never transcribed on trust from this ticket's prose.
2. backend-dev: implement the C# controllers for the admin-side endpoints in `apps/ops/` — tenant create/read/update, provisioning status/retry, invite create/list, wizard, completion.
3. backend-dev: implement the admin-surface accept endpoints built to the [TKT-277b](TKT-277b-accept-entry-point-security.md) ruling (generic-denial/no-enumeration, rate-limit, denial-audit sink) and the D8 session-fixation invariants.
4. backend-dev: write field-by-field contract tests against the frozen NestJS reference under the `TenantJourneyContract` filter — one `[Fact]` per frozen endpoint (≥ 10).
5. backend-dev: write accept-entry-point tests under the `AcceptEntryPoint` filter — `UnknownExpiredConsumedCollapse`, `RateLimited`, `DenialAudited`.
6. backend-dev: write session-fixation tests under the `SessionFixation` filter — `TokenSingleUseConsumed`, `SessionCreatedServerSide`, `SessionBoundToAcceptedTenant`, `TokenAndSessionNeverConcurrent`.
7. backend-dev: write audit-attribution tests under the `AuditAttribution` filter — `OperatorOriginNamesOperatorIdentity`, `TenantOriginNamesFounderIdentity`.
8. QA gate (owner: backend-testing + backend-qa): run `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TenantJourneyContract|FullyQualifiedName~AcceptEntryPoint|FullyQualifiedName~SessionFixation|FullyQualifiedName~AuditAttribution" --logger "console;verbosity=minimal"` → exit 0, all tests pass; record results in `## Audit`.
9. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-19 | Cut as TKT-277d, wave 2, deps 277a + 277b | The C# reimplementation is gated on the edge foundation (277a) — the admin endpoints build on the hardened edge — and the security ruling (277b) — the accept endpoints are built to the ruling. Wave 2 because both wave-1 slices must land first. | Wave 1 (rejected: 277a and 277b gate this slice — the edge and the ruling must exist before the reimplementation); wave 3 (rejected: 277e and 277g are gated on this slice — delaying it delays the UI and the end-to-end proof) |
| 2026-10-19 | Status cut `open` (not `draft`) | The README's open bar is met at cut: scope is stated with both boundary lists + the consumed-interfaces boundary table, every AC carries a command-based pass bar, the responsible agent is named, and the work may land. The reimplementation's substrate exists: the frozen NestJS reference, the core contracts, the ops runtime, and the test project. | `draft` (rejected: the open bar is met — the reference oracle is frozen, the runtime exists, the test project exists) |
| 2026-10-19 | AC bars use `dotnet test --filter "FullyQualifiedName~<Suite>"` + grep for `Passed` | The TKT-277 lesson applied: bars must be anchored to real artifacts and mechanically satisfiable. The `dotnet test` exit code alone is NOT reliable (verified: exits 0 on build failure). The `FullyQualifiedName~<Suite>` filter scopes each AC to its test class. The aggregate filter spanning all four suites (TenantJourneyContract, AcceptEntryPoint, SessionFixation, AuditAttribution) is the QA gate, not an individual AC. | Relying on `dotnet test` exit code alone (rejected: vacuous — exits 0 on build failure); using file-existence bars for the controllers (rejected: a file with no behavior asserts nothing — the contract tests are the real evidence) |
| 2026-10-19 | 4 ACs — one per test suite (TenantJourneyContract, AcceptEntryPoint, SessionFixation, AuditAttribution) | Each suite tests a distinct concern: the frozen-contract reimplementation, the accept entry point (built to 277b's ruling), the session-fixation invariants (D8), and the per-identity audit attribution (D6(f)). One AC per suite forces each concern to be independently verified. The parent's AC7–AC10 run the same filters at the aggregate level — this ticket's ACs are the component bars. | A single "reimplementation complete" AC (rejected: vacuous — one green test would pass it); per-endpoint ACs (rejected: the contract-test suite is the natural granularity — the field-by-field tests are already in the suite, and per-endpoint ACs would duplicate the suite's internal structure) |

## Acceptance criteria

<!-- AC STANDARD: each AC carries its own pass bar — one command with expected output/exit code. -->
<!-- TESTED at cut: all bars correctly unsatisfied (no matching tests exist). Observed results in ## Verification. -->

- [ ] AC1 — The C# reimplementation is tested field-by-field against the frozen NestJS reference. Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TenantJourneyContract" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed" && ! echo "$out" | grep -q "Failed"` → exit 0. (The contract-test suite passes with at least one test and zero failures. The suite asserts the same contract fields the NestJS tests assert — one `[Fact]` per frozen endpoint, ≥ 10 total.)
- [ ] AC2 — The accept entry point implements the [TKT-277b](TKT-277b-accept-entry-point-security.md) ruling: generic-denial/no-enumeration, rate-limited, denial-audited. Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~AcceptEntryPoint" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "UnknownExpiredConsumedCollapse" && echo "$out" | grep -q "RateLimited" && echo "$out" | grep -q "DenialAudited"` → exit 0. (The three ruling elements as named tests.)
- [ ] AC3 — The session-fixation invariants hold at accept (D8). Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~SessionFixation" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "TokenSingleUseConsumed" && echo "$out" | grep -q "SessionCreatedServerSide" && echo "$out" | grep -q "SessionBoundToAcceptedTenant" && echo "$out" | grep -q "TokenAndSessionNeverConcurrent"` → exit 0. (The four D8 invariants as named tests.)
- [ ] AC4 — The audit trail attributes per-identity (D6(f)). Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~AuditAttribution" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "OperatorOriginNamesOperatorIdentity" && echo "$out" | grep -q "TenantOriginNamesFounderIdentity"` → exit 0. (The two identity classes as named tests; a cross-tenant operator act and a tenant-scoped founder act are never confusable.)

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence at cut (all correctly unsatisfied — no matching tests exist):

```
out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TenantJourneyContract" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed" && ! echo "$out" | grep -q "Failed"
  → exit 1 — FAIL (correctly unsatisfied) [AC1]

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~AcceptEntryPoint" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "UnknownExpiredConsumedCollapse" && echo "$out" | grep -q "RateLimited" && echo "$out" | grep -q "DenialAudited"
  → exit 1 — FAIL (correctly unsatisfied) [AC2]

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~SessionFixation" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "TokenSingleUseConsumed" && echo "$out" | grep -q "SessionCreatedServerSide" && echo "$out" | grep -q "SessionBoundToAcceptedTenant" && echo "$out" | grep -q "TokenAndSessionNeverConcurrent"
  → exit 1 — FAIL (correctly unsatisfied) [AC3]

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~AuditAttribution" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "OperatorOriginNamesOperatorIdentity" && echo "$out" | grep -q "TenantOriginNamesFounderIdentity"
  → exit 1 — FAIL (correctly unsatisfied) [AC4]
```

Note: `dotnet test` exits 0 even when no tests match the filter. The `grep -q` assertions are the load-bearing checks, not the exit code.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-19 | project-manager | Ticket cut: scope + command-based ACs + owner stated | gates run pre-commit; see `## Verification`; landing SHA appended at close |

## Risks / open questions

- **`dotnet test` exits 0 on build failure.** Same hazard as TKT-277a. The AC bars use `grep -q` assertions, not the exit code. The implementer must ensure the build is clean.
- **The frozen oracle must not drift.** TKT-049 stays pristine; the C# reimplementation is tested against it field by field. If a field-by-field mismatch is found, it is a C# defect to fix in `apps/ops`, never a license to edit the frozen NestJS reference or the frozen endpoint table.
- **The ops→core gRPC hop (D6(d)).** The hop is held to the same mTLS/service-identity/network-policy standard as the gateway's hop (mesh-internal, mTLS delegated to the service mesh, no app-layer TLS). The hop's posture is recorded in code and asserted by test — the same posture the gateway's hop runs under.
- **Shared tree.** The working tree carries other lanes' uncommitted work. The backend-dev stages only `apps/ops/` paths by explicit pathspec.

## Files touched (TKT-277d)

- `docs/tickets/TKT-277d-journey-rest-reimplementation.md` — new ticket (this file); landing SHA appended at close.
