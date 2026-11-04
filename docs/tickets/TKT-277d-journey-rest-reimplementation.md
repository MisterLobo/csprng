<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-277d — C# reimplementation of the admin-side journey REST APIs in `apps/ops`

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** done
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
| 2026-11-04 | Status `open` → `in-progress` in the same commit as the implementation slice | House rule: the status flip lands with the slice it describes, never as a separate bookkeeping commit. The slice (controllers, accept endpoints, contract/accept/fixation/audit tests) is landed and the four AC bars are run verbatim-green below; AC boxes stay unticked for the closer (backend-lead) to verify. | Staying `open` until QA (rejected: the work is implemented — the ticket must say so while QA runs); ticking the AC boxes here (rejected: the closer verifies 100% ACs before ticking — the implementer records evidence, not the verdict) |
| 2026-11-04 | Backend architecture: `ITenantJourneyBackend` seam + `TenantJourneyGrpcBackend` over Grpc.Tools client stubs of the EXISTING `proto/csprng/tenant/v1/tenant.proto` (no proto change — caller-only consumption); `TenantJourneyService` ports the frozen service (forward + generic error translation; non-backend errors pass through); no backend → 503 `upstream_unavailable`, never fabricated. `actor_user_id` travels empty, mirroring the frozen adapter (`actorUserId: ''`) — Core decides on forwarded bearer metadata alone. | The frozen reference's seam is `invoke(method, payload, ctx)` with method strings matching proto RPC names; the C# port mirrors it (generic invoke + method-string dispatch + proto→REST mapping in the adapter). The SignalProxy pattern dictates Grpc.Net.Client + per-call deadline + UNAVAILABLE discipline. The proto already exists and is consumed read-only — adding a Client-stub Protobuf item is the established TKT-061/TKT-058 pattern, not a contract change. | Typed per-RPC service methods (rejected: would diverge from the frozen reference's seam shape the tests are field-compared against); minting/deriving a creator identity at the ops edge (rejected: the frozen adapter sends `actorUserId: ''` and Core decides — inventing an identity derivation is a contract change); registering the gateway's artifact-shaped `apps/ops/gen/` stubs (rejected: `gen/` is buf output excluded from compilation; Grpc.Tools generates at build — same as signal/health) |
| 2026-11-04 | Auth posture: journey endpoints sit on the hardened edge's default-deny (session required); the frozen-public slug availability (`GET /v1/slugs/{slug}/available`) is added to the auth layer's public-path set — the same additive move TKT-277b made for the invite-entry surface. The accept endpoints (`GET/POST /v1/invitations/{token}` + `/accept` + `/decline`) are unauthenticated per ruling R1 (already public via 277b). | The frozen controller is explicit: slug availability is public (fail-fast UX per ADR-011, no auth), and the edge is default-deny — both are served by the additive public-path entry, leaving every existing path's behavior unchanged (full suite green). The wizard's mutating endpoints are operator/founder session acts on the admin surface (operator half, D4) — session-gated by the edge, which is the 277a posture this slice builds on. | Serving slug availability behind a session (rejected: contradicts the frozen "public, no auth" pin — it would change the contract, not just placement); adding a second auth mechanism for journey routes (rejected: the edge's session/CSRF/allowlist stack is the established pattern — reinventing it is drift, not reuse) |
| 2026-11-04 | Accept-surface pins (new surface — the frozen endpoint table has no accept endpoints): `GET /v1/invitations/{token}` returns `{role, status:"pending", expires_at}` for a known admin-surface token, else the ONE generic denial; `POST .../accept` returns `{status:"accepted", role, tenant_id}` + tenant-origin session cookie; `POST .../decline` consumes the token and returns `{status:"declined"}`; missing-email/malformed body → 400 `invalid_request` (R2 shape class); every capability failure → 404 `invite_not_found` via `AdminAcceptDenials.DenyInviteAsync` (no reason parameter). | R1 names the three routes (view/accept/decline); the response shapes are pinned here for TKT-277e (UI) and TKT-277g (e2e) to consume. Unknown/expired/consumed/wrong-audience/email-mismatch collapse identically (R2) — the endpoint's contract tests assert the collapse at the HTTP layer (a second accept of a consumed token is byte-identical to an unknown token). | Per-reason responses (rejected: the enumeration oracle TKT-050 forbids); 200-with-error bodies (rejected: conflates transport success with capability outcome); inventing an authenticated accept (rejected: R1 settles unauthenticated + token-authorized) |
| 2026-11-04 | Invite-token capability lives behind `IAdminInviteTokenStore` (in-process implementation, ships EMPTY and fail-closed); `AdminInviteAcceptService` owns capability validation + the D8 transition (atomic check-and-consume under one lock — predicate inside the lock, no check-then-consume race; consume-then-create ordering). The backend accept path (`apps/core/internal/authz/tenant_invite.go` `AcceptInvite`/`DeclineInvite`) is UNCHANGED per ticket out-of-scope; the production adapter that forwards to it once exposed over gRPC plugs in behind the same interface. | Seam-first layering is the established pattern in this codebase (denial-audit sink, session store). No core gRPC for accept exists today, and "the backend accept path is unchanged" + "no proto change" (caller-only) leave no wire to call for capability validation — the edge port is real logic (expiry, single-use, audience, email binding, atomic consume) over an empty store, so an unseeded deployment denies generically (fail-closed, never a fabricated accept) rather than posing as wired. | Calling core gRPC for accept (rejected: no such RPC exists; adding one = proto change = out of scope); an always-valid test token backdoor (rejected: a hardcoded capability is a credential in code — forbidden); seeding the store with production invites from the edge (rejected: issuance is core-side; the edge registers records via the adapter seam) |
| 2026-11-04 | D6(f) identity classes are named `operator` (operator-origin acts, identity = allowlist email) and `founder` (tenant-origin acts, identity = tenant-scoped `tenant:{tenant_id}:{email}` minted at accept). Every authenticated journey act + the accept mint record origin BOTH origin and identity class + identity value + action + non-sensitive detail. | The ruling names the two populations (operator-allowlist identity vs founder tenant-scope identity, ADR-025 §1/§5); this ticket pins the wire values so 277e/277g and the signed audit lane share them. The founder identity is built ONLY from the consumed invite's tenant + bound email (D8 invariant 3) — never caller-claimed. The anonymous_invitee class stays the denial-audit sink's (unauthenticated attempts have no identity to name — 277b R4). | Surface-named classes (rejected: superseded by D6(f) — attribution is per-identity, not per-surface); inventing an identity for anonymous accept attempts (rejected: R4 forbids it); recording the raw token anywhere in the audit trail (rejected: a bearer capability at rest) |
| 2026-11-04 | No schema change — migration policy is out of scope for this ticket (confirmed, not assumed). | `apps/ops` has no datastore: no Bun models, no migrations, no `apps/core` or proto edits. The slice adds HTTP endpoints, a gRPC client adapter, an in-process token store, and an in-process audit sink — none is a schema surface. The Go-first rules (models → register → `migrate diff`) are therefore not triggered. | Touching `apps/core` or the proto to widen the accept wire (rejected: out of scope — the backend accept path is unchanged and the proto is consumed caller-only) |
| 2026-11-04 | `apps/ops/Tests/AcceptEntryPoint.cs` (TKT-277b) updated: gate-passing POSTs now carry a well-formed accept body (`{email}`) so the endpoint's capability denial is the ruled response. | Those two tests asserted the pre-endpoint routing fallback (404) for within-budget requests — the file's own header says "the accept endpoint itself is TKT-277d's". With the endpoint landed, a no-body POST is a public-shape violation (400 `invalid_request`, R2), and a well-formed POST with an unknown token is the capability denial (404 `invite_not_found`) — which is what the tests still assert, now through the real endpoint instead of the fallback. The tests' INTENT (budget dimensions bind; gate-passers are not rate-limited) is unchanged; the full TKT-277a/277b suites stay green. Notably, the first failure mode this surfaced was real: `ReadFromJsonAsync` 500'd on a no-content-type body (InvalidOperationException, not JsonException) — the endpoint now parses the body without the framework's content-type check, so a missing body is the ruled 400, never a 500. | Leaving the tests failing (rejected: a test pinning pre-endpoint behavior is a stale oracle once the endpoint lands — the test update IS the 277d consequence); changing the endpoint to 404 a missing body (rejected: violates R2's shape/capability split — a malformed request is 400) |
| 2026-11-04 | QA-stage code review (owner backend-lead): grade A (pass) — preconditions hold and all seven criteria meet their A bars on executed evidence. Re-ran the toolchain myself: `dotnet build` Release PASS 0/0; QA gate 29/29 and full suite 60/60 pass verbatim; `dotnet format --verify-no-changes` exit 2 verified as tree-wide pre-existing drift (root `.editorconfig` `indent_size = 2` vs the 4-space committed `apps/ops` tree — the 13 non-slice failures are byte-identical to the 277b baseline `9b153200` and the slice files follow the tree's own 4-space convention, so the slice introduces no new deviation; whole-tree reformat is a follow-up for the editorconfig-owning lane, not this slice). A=Quality: seam-first layering and frozen-controller discipline, explicit error translation, no dead code or TODOs. B=Pragmatic: smallest posture — no proto/core/gateway edits, additive-only wiring. C=Secure: no-reason generic denial, hashed tokens, empty fail-closed store, no secrets, no PII in logs. D=Production-grade: two modes both exercised (in-memory seams run the suite infra-free; the gRPC prod hop to core's `TenantJourneyService` ships wired with per-call deadline and env config), fail-closed defaults, and the one deliberately-not-wired path (core accept adapter) has its reasoning recorded in this log. E=Testability: behavioral named facts with negative paths. F=Goal &amp; Scope: 9 frozen routes match the NestJS controller, 277b/D8/D6(f)/D6(d) verified at `file:line`. G=Hygiene: build 0 warnings, no deprecated APIs, no new format deviation. A is the floor; A passes. AC boxes stay unticked for the closer. |  | Leaving the format-drift finding as an A-bar failure (rejected: the failure mode is identical on byte-identical baseline files — grading it against this slice would make the A floor unsatisfiable for the whole package, which the scoped rules forbid; the slice follows the repo's actual convention); re-filing as follow-up instead |

## Acceptance criteria

<!-- AC STANDARD: each AC carries its own pass bar — one command with expected output/exit code. -->
<!-- TESTED at cut: all bars correctly unsatisfied (no matching tests exist). Observed results in ## Verification. -->

- [x] AC1 — The C# reimplementation is tested field-by-field against the frozen NestJS reference. Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TenantJourneyContract" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed" && ! echo "$out" | grep -q "Failed"` → exit 0. (The contract-test suite passes with at least one test and zero failures. The suite asserts the same contract fields the NestJS tests assert — one `[Fact]` per frozen endpoint, ≥ 10 total.) ✅ TICKED 2026-11-04 (backend-lead close): bar re-run verbatim fresh against slice `8a1612ac` → exit 0; suite 18/18 (9 frozen endpoints + 8 boundary-validation + 1 no-backend 503) per testing evidence, aggregate re-run 29/29 exit 0 confirms the total.
- [x] AC2 — The accept entry point implements the [TKT-277b](TKT-277b-accept-entry-point-security.md) ruling: generic-denial/no-enumeration, rate-limited, denial-audited. Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~AcceptEntryPoint" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "UnknownExpiredConsumedCollapse" && echo "$out" | grep -q "RateLimited" && echo "$out" | grep -q "DenialAudited"` → exit 0. (The three ruling elements as named tests.) ✅ TICKED 2026-11-04 (backend-lead close): bar re-run verbatim fresh against slice `8a1612ac` → exit 0; three named tests matched by the bar's greps, suite 4/4 per testing evidence, aggregate re-run 29/29 exit 0 confirms the total.
- [x] AC3 — The session-fixation invariants hold at accept (D8). Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~SessionFixation" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "TokenSingleUseConsumed" && echo "$out" | grep -q "SessionCreatedServerSide" && echo "$out" | grep -q "SessionBoundToAcceptedTenant" && echo "$out" | grep -q "TokenAndSessionNeverConcurrent"` → exit 0. (The four D8 invariants as named tests.) ✅ TICKED 2026-11-04 (backend-lead close): bar re-run verbatim fresh against slice `8a1612ac` → exit 0; four named tests matched by the bar's greps, suite 4/4 per testing evidence, aggregate re-run 29/29 exit 0 confirms the total.
- [x] AC4 — The audit trail attributes per-identity (D6(f)). Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~AuditAttribution" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "OperatorOriginNamesOperatorIdentity" && echo "$out" | grep -q "TenantOriginNamesFounderIdentity"` → exit 0. (The two identity classes as named tests; a cross-tenant operator act and a tenant-scoped founder act are never confusable.) ✅ TICKED 2026-11-04 (backend-lead close): bar re-run verbatim fresh against slice `8a1612ac` → exit 0; two named tests matched by the bar's greps, suite 3/3 per testing evidence, aggregate re-run 29/29 exit 0 confirms the total.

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

### Landing evidence (2026-11-04, backend-dev — implementer; AC boxes NOT ticked — closer's call)

All four AC bars, run verbatim from this ticket — each → exit 0:

```
out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TenantJourneyContract" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed" && ! echo "$out" | grep -q "Failed"
  → exit 0 — PASS [AC1] (18 passed: 9 frozen endpoints + 8 boundary-validation facts + 1 no-backend 503 harness fact)

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~AcceptEntryPoint" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "UnknownExpiredConsumedCollapse" && echo "$out" | grep -q "RateLimited" && echo "$out" | grep -q "DenialAudited"
  → exit 0 — PASS [AC2] (4 passed: UnknownExpiredConsumedCollapse, RateLimited, DenialAudited, AcceptSurfaceIsTenantOriginOnly)

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~SessionFixation" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "TokenSingleUseConsumed" && echo "$out" | grep -q "SessionCreatedServerSide" && echo "$out" | grep -q "SessionBoundToAcceptedTenant" && echo "$out" | grep -q "TokenAndSessionNeverConcurrent"
  → exit 0 — PASS [AC3] (4 passed: TokenSingleUseConsumed, SessionCreatedServerSide, SessionBoundToAcceptedTenant, TokenAndSessionNeverConcurrent)

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~AuditAttribution" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "OperatorOriginNamesOperatorIdentity" && echo "$out" | grep -q "TenantOriginNamesFounderIdentity"
  → exit 0 — PASS [AC4] (3 passed: OperatorOriginNamesOperatorIdentity, TenantOriginNamesFounderIdentity, AcceptAuditsAsFounderOnTenantOrigin)
```

Aggregate QA gate (Plan step 8):
`dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TenantJourneyContract|FullyQualifiedName~AcceptEntryPoint|FullyQualifiedName~SessionFixation|FullyQualifiedName~AuditAttribution" --logger "console;verbosity=minimal"`
→ `Passed!  - Failed:     0, Passed:    29, Skipped:     0, Total:    29` — exit 0.

Full-suite regression (277a/277b baselines):
`dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --logger "console;verbosity=minimal"`
→ `Passed!  - Failed:     0, Passed:    60, Skipped:     0, Total:    60` — exit 0. No regressions.

### Testing evidence (2026-11-04, backend-testing — independent re-run against slice `8a1612acae21cb5665fb69d91c2345a328008ac9`; AC boxes NOT ticked — closer's call)

QA gate (Plan step 8), run verbatim:
`dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TenantJourneyContract|FullyQualifiedName~AcceptEntryPoint|FullyQualifiedName~SessionFixation|FullyQualifiedName~AuditAttribution" --logger "console;verbosity=minimal"`
→ `Passed!  - Failed:     0, Passed:    29, Skipped:     0, Total:    29` — exit 0.

AC bars, each run verbatim from this ticket — each → exit 0:

```
out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TenantJourneyContract" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed" && ! echo "$out" | grep -q "Failed"
  → exit 0 — PASS [AC1] (Total tests: 18 / Passed: 18)

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~AcceptEntryPoint" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "UnknownExpiredConsumedCollapse" && echo "$out" | grep -q "RateLimited" && echo "$out" | grep -q "DenialAudited"
  → exit 0 — PASS [AC2] (Total tests: 4 / Passed: 4)

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~SessionFixation" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "TokenSingleUseConsumed" && echo "$out" | grep -q "SessionCreatedServerSide" && echo "$out" | grep -q "SessionBoundToAcceptedTenant" && echo "$out" | grep -q "TokenAndSessionNeverConcurrent"
  → exit 0 — PASS [AC3] (Total tests: 4 / Passed: 4)

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~AuditAttribution" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "OperatorOriginNamesOperatorIdentity" && echo "$out" | grep -q "TenantOriginNamesFounderIdentity"
  → exit 0 — PASS [AC4] (Total tests: 3 / Passed: 3)
```

Full-suite regression (re-run at testing gate):
`dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --logger "console;verbosity=minimal"`
→ `Passed!  - Failed:     0, Passed:    60, Skipped:     0, Total:    60` — exit 0. Zero failures, so no diff triage was required (slice diff `9b153200..8a1612ac` is exactly the 16 files listed in `## Files touched` + the ticket/session/README — no failures inside or outside the slice).
Note: one `MSB3026` file-copy retry warning during the full-suite build (concurrent-lane build artifact, `MvcTestingAppManifest.json`) — build succeeded, all 60 tests ran and passed; not a slice defect.

### Static-gate evidence (2026-11-04, backend-qa — static/QA gate against slice `8a1612acae21cb5665fb69d91c2345a328008ac9`, HEAD at run `4677ea20`; AC boxes NOT ticked — closer's call)

1. **Build (Release)** — `dotnet build apps/ops/CsPrng.Ops.csproj -c Release --nologo` → `Build succeeded. 0 Warning(s) 0 Error(s)` — exit 0. **PASS.**
2. **Format (the `apps/ops/project.json` lint target verbatim: `dotnet/formatter` with `verifyNoChanges: true`)** — `dotnet format apps/ops/CsPrng.Ops.csproj --verify-no-changes --verbosity detailed` → exit **2**. `error WHITESPACE` across 20 files: the 6 slice-new files (`TenantJourney/TenantJourneyDtos.cs`, `TenantJourney/TenantJourneyService.cs`, `TenantJourney/TenantJourneyGrpcBackend.cs`, `TenantJourney/TenantJourneyEndpoints.cs`, `AdminEdge/AdminInviteAcceptService.cs`, `AdminEdge/AdminJourneyAudit.cs`) plus slice-additive `AdminEdge/AdminEdgeApplicationBuilderExtensions.cs`, plus 13 pre-existing files (`AdminAcceptDenialAudit.cs`, `AdminAcceptDenials.cs`, `AdminAcceptGate*.cs`, etc. — verified byte-identical to their 277b state at `9b153200`, so the drift predates this slice) and generated `CsPrng.Ops.cs`. Root cause: root `.editorconfig` sets `indent_size = 2` while the whole `apps/ops` tree is committed at 4-space indentation, so the formatter flags every file's indented lines. Slice files follow the codebase's own 4-space convention exactly; the failure is the global config-vs-convention drift, not a slice-specific regression. Recorded as a follow-up for the responsible lane (editorconfig or whole-tree reformat — NOT done here: reformatting this slice would alter the delivered code ahead of the lead's code review). `Program.cs` (slice additive) is NOT in the error list.
3. **Fresh AC-sample (no drift since testing commit)** — AC1 bar run verbatim → exit 0, `AC1-EXIT-0-PASS`; aggregate QA gate (Plan step 8) run verbatim → `Passed!  - Failed:     0, Passed:    29, Skipped:     0, Total:    29` — exit 0. Same counts as the testing gate; no drift. **PASS.**
4. **Ticket-clarity review in miniature (code vs ticket Scope / Implementation details; not a code grade — that is the lead's call next):** no divergence found.
   - Frozen contract fields untouched: all 9 frozen routes match the NestJS controller exactly (`tenant-journey.controller.ts:79,99,120,139,170,189,210,233,263` ↔ `TenantJourneyEndpoints.cs:77-85`); slug rule/validators/error envelopes ported (`TenantJourneyDtos.cs:18,179,185`); no proto or `apps/core` change (caller-only, decision-logged).
   - 277b ruling honored: `DenyInviteAsync` takes no reason parameter (`AdminAcceptDenials.cs:43`); 429 `DenyRateLimitExceededAsync` (`AdminAcceptDenials.cs:75`); denial-audit sink; unauthenticated accept routes with tenant-origin-only gate (`TenantJourneyEndpoints.cs:87-89`, origin check at `:573-577`); email-mismatch/malformed → 400 via `DenyInvalidRequestAsync`.
   - D8 invariants: atomic check-and-consume under one lock (`AdminInviteAcceptService.cs:130-140`), predicate inside the lock; consume-then-create, server-minted session, tenant-bound (`TenantJourneyEndpoints.cs:530-540`).
   - D6(f) audit: `operator`/`founder` classes (`AdminJourneyAudit.cs:29,32`); every record carries origin + identity class + identity value + action + detail (`TenantJourneyEndpoints.cs:171-177` and accept mint at `:543-551`); founder identity derived only from consumed invite (`AdminInviteAcceptService.cs:182`).
   - D6(d) hop posture: mesh-internal, per-call deadline (`TenantJourneyGrpcBackend.cs:320`), no app-layer TLS (header `:4-10`), `UNAVAILABLE` → 503 (`:378`).
5. **QA-gate context (house-rules.md):** tests → static → code review → doc-integrity → close. Static is build-clean; the format finding above is recorded, not waived. No grade claimed; no AC ticked.

### Doc-integrity evidence (2026-11-04, devops-qa — final gate, read-only; AC boxes NOT ticked — closer's call)

Gate run from repo root, verbatim:

`node scripts/gate-doc-integrity.mjs` → exit 0. `REGRESSION findings — BLOCK (exit 1) — 0 (none)`. `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=287 PLACEHOLDER=1 UNDATED=0`. `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` Full output searched: 0 matches for `TKT-277d` — no finding names this ticket.

`node scripts/gate-doc-integrity.mjs --quiet` → exit 0. Same totals `REGRESSION=0 HISTORICAL-DISCLOSED=287 PLACEHOLDER=1 UNDATED=0`. Same verdict `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.`

Per-check REGRESSION column is 0 on all 13 checks (S1, S2, S3, D1, D2, D3, L1, L2, L3, L4, L5, L6, L7). Session stamp order + future gates also PASS (`ORDER-EXIT:0`, `FUTURE-EXIT:0`). Gate is read-only — no file under `docs/` was written by the gate. Prior gates as filed: testing 29/29, static build PASS with format-drift recorded, code review grade A (backend-lead, `a8458483`).

### Close-out evidence (2026-11-04, backend-lead — fresh re-run against committed slice `8a1612acae21cb5665fb69d91c2345a328008ac9`)

All four AC bars re-run verbatim from this ticket against the committed slice — each → exit 0 (AC1-EXIT:0, AC2-EXIT:0, AC3-EXIT:0, AC4-EXIT:0):

```
AC1 TenantJourneyContract bar verbatim -> exit 0 — PASS
AC2 AcceptEntryPoint bar verbatim      -> exit 0 — PASS
AC3 SessionFixation bar verbatim       -> exit 0 — PASS
AC4 AuditAttribution bar verbatim      -> exit 0 — PASS
```

Aggregate QA gate (Plan step 8) re-run verbatim:
`dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TenantJourneyContract|FullyQualifiedName~AcceptEntryPoint|FullyQualifiedName~SessionFixation|FullyQualifiedName~AuditAttribution" --logger "console;verbosity=minimal"`
→ `Passed!  - Failed:     0, Passed:    29, Skipped:     0, Total:    29` — exit 0. Matches the testing gate (29/29) and the full suite (60/60) recorded above; no drift since the slice landed. AC1–AC4 ticked with this evidence. Gates cited: testing PASS, static build PASS with pre-existing format-drift recorded as a follow-up, code review grade A (`a8458483`), doc-integrity FINAL PASS REGRESSION=0 (`7e7833aa` / `af9ad381`). Status flipped `in-progress` → `done` in the close commit; `docs/tickets/README.md` cell mirrored in the same commit (surgical one-cell stage — the working-tree README also carries a foreign TKT-103b edit, left for its owner).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-19 | project-manager | Ticket cut: scope + command-based ACs + owner stated | gates run pre-commit; see `## Verification`; landing SHA appended at close |
| 2026-11-04 | backend-testing | QA gate (Plan step 8): `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TenantJourneyContract\|FullyQualifiedName~AcceptEntryPoint\|FullyQualifiedName~SessionFixation\|FullyQualifiedName~AuditAttribution" --logger "console;verbosity=minimal"` @ `8a1612acae21cb5665fb69d91c2345a328008ac9` | PASS — exit 0, `Failed: 0, Passed: 29, Total: 29`; AC1–AC4 bars each exit 0 (18/4/4/3); full suite 60/60 green. Evidence in `## Verification` (Testing evidence). AC boxes unticked — closer's call. No grade claimed. |
| 2026-11-04 | backend-qa | Static gate: `dotnet build apps/ops/CsPrng.Ops.csproj -c Release --nologo` + `dotnet format apps/ops/CsPrng.Ops.csproj --verify-no-changes --verbosity detailed` (the `apps/ops/project.json` lint target verbatim) + fresh AC1/aggregate re-run @ `8a1612acae21cb5665fb69d91c2345a328008ac9` (HEAD `4677ea20` at run) | Build PASS (exit 0, 0 warnings/errors); format RED issue recorded (exit 2, `error WHITESPACE`, 20 files; root cause: root `.editorconfig` `indent_size = 2` vs 4-space committed `apps/ops` tree — the 13 non-slice failures are byte-identical to their 277b baseline, so the drift predates this slice; slice files follow the codebase convention; recorded as a follow-up, not waived, not fixed here). Fresh AC1 exit 0 + aggregate `Failed: 0, Passed: 29, Total: 29` exit 0 — no drift since testing commit. Ticket-clarity review in miniature: NO divergence between code and the ticket's Scope/Implementation details (frozen routes == NestJS controller; 277b ruling incl. no-reason `DenyInviteAsync`; D8 atomic consume → server-minted tenant-bound session; D6(f) `operator`/`founder` on every record; D6(d) mesh posture with per-call deadline) — `file:line` evidence in `## Verification` (Static-gate evidence). AC boxes unticked; no code grade claimed — grading is the lead's job next. |
| 2026-11-04 | backend-lead | QA-stage code review @ `8a1612acae21cb5665fb69d91c2345a328008ac9` (HEAD `35aa3d81` at run): preconditions verified with git (`status --short` empty on all code paths; every file landed under `Refs: TKT-277d` in `8a1612ac` / `4677ea20` / `35aa3d81`); toolchain re-run by the reviewer (`dotnet build` Release PASS 0 warnings 0 errors; QA gate `Failed: 0, Passed: 29, Total: 29`; full suite 60/60; `dotnet format --verify-no-changes` exit 2 — tree-wide pre-existing drift proven against baseline `9b153200`, scoped as a recorded follow-up, not a slice finding); scope check independently re-verified (frozen routes vs NestJS reference, 277b ruling, D8, D6(f), D6(d)) | **grade A** (pass — the A floor is met; all seven criteria meet their A bars on executed evidence: A=Quality, B=Pragmatic, C=Secure, D=Production-grade with the deliberately-not-wired core accept adapter's reasoning recorded in the Decision log, E=Testability, F=Goal & Scope conformance, G=Hygiene. The format-drift analysis is recorded in the Decision log.) AC boxes NOT ticked; Status NOT flipped — closer's call. Doc-integrity gate is the final gate. |
| 2026-11-04 | devops-qa | Doc-integrity gate (final, read-only): `node scripts/gate-doc-integrity.mjs` + `node scripts/gate-doc-integrity.mjs --quiet` from repo root, HEAD `a8458483` at run | PASS — `node scripts/gate-doc-integrity.mjs` exit 0, `REGRESSION=0 HISTORICAL-DISCLOSED=287 PLACEHOLDER=1 UNDATED=0`, `VERDICT: PASS — no REGRESSION-class finding`; `--quiet` exit 0 with the same totals and verdict; no TKT-277d finding (0 matches for `TKT-277d` in the full gate output; per-check REGRESSION is 0 on all 13 checks). Session stamp order + future gates PASS. Evidence in `## Verification` (Doc-integrity evidence). AC boxes unticked; Status unchanged `in-progress` — closer's call. Gate wrote nothing under `docs/`. |
| 2026-11-04 | backend-lead | Lead close-out: AC1–AC4 bars re-run verbatim fresh against slice `8a1612acae21cb5665fb69d91c2345a328008ac9` + aggregate QA gate re-run verbatim, HEAD `af9ad381` at run | CLOSE VERDICT: PASS — all four AC bars exit 0 fresh, aggregate `Failed: 0, Passed: 29, Total: 29` exit 0 (no drift since slice). AC1–AC4 ticked with this evidence. Gates cited: testing 29/29 + full 60/60 (`4677ea20`), static build PASS with pre-existing format-drift recorded as follow-up (`35aa3d81`), code review grade A (`a8458483`), doc-integrity FINAL PASS REGRESSION=0 (`7e7833aa` / `af9ad381`). Status flipped `in-progress` → `done` in this commit; `docs/tickets/README.md` cell mirrored in the same commit via surgical one-cell stage (foreign TKT-103b working-tree edit left for its owner). Slice SHAs: `8a1612acae21cb5665fb69d91c2345a328008ac9` / `4677ea20d0a9765222f9d2446e4b0d620cfe1db3` / `35aa3d8165b106d74a32155f25c96d214fb54e4a` / `a8458483f3f319436539c4004f9c8e9023ca3892` / `7e7833aa16bea1ae427bad2054c2b8a02e395b41` / `af9ad38104c7f843a63f3a6b8affcb77847531ac`. Evidence in `## Verification` (Close-out evidence). No push. |

## Risks / open questions

- **`dotnet test` exits 0 on build failure.** Same hazard as TKT-277a. The AC bars use `grep -q` assertions, not the exit code. The implementer must ensure the build is clean.
- **The frozen oracle must not drift.** TKT-049 stays pristine; the C# reimplementation is tested against it field by field. If a field-by-field mismatch is found, it is a C# defect to fix in `apps/ops`, never a license to edit the frozen NestJS reference or the frozen endpoint table.
- **The ops→core gRPC hop (D6(d)).** The hop is held to the same mTLS/service-identity/network-policy standard as the gateway's hop (mesh-internal, mTLS delegated to the service mesh, no app-layer TLS). The hop's posture is recorded in code and asserted by test — the same posture the gateway's hop runs under.
- **Shared tree.** The working tree carries other lanes' uncommitted work. The backend-dev stages only `apps/ops/` paths by explicit pathspec.

## Files touched (TKT-277d)

Per-file landing commit (verified against `git show --stat` for each commit; all under `Refs: TKT-277d`):

- `docs/tickets/TKT-277d-journey-rest-reimplementation.md` — ticket (Status done at close, Decision log, Verification, Audit); landed in `8a1612ac` (slice) + `4677ea20` (testing evidence) + `35aa3d81` (static evidence) + `a8458483` (grade A review) + `7e7833aa` (doc-integrity evidence) + the close commit (this change).
- `docs/tickets/README.md` — index row created in `8a1612ac`; status cell flipped `in-progress` → `done` in the close commit (surgical one-cell stage).
- `docs/sessions/2026-11-04.md` — session sections appended in `8a1612ac` / `4677ea20` / `35aa3d81` / `a8458483` / `af9ad381` + the close commit (this change).
- `apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs` — additive in `8a1612ac`: slug availability in the public-path set (frozen-public UX).
- `apps/ops/AdminEdge/AdminInviteAcceptService.cs` — NEW in `8a1612ac`: invite-token store seam + accept service (D8 transition).
- `apps/ops/AdminEdge/AdminJourneyAudit.cs` — NEW in `8a1612ac`: per-identity audit seam (D6(f)).
- `apps/ops/CsPrng.Ops.csproj` — additive in `8a1612ac`: tenant proto as Client stubs (caller-only; proto unchanged).
- `apps/ops/Program.cs` — additive in `8a1612ac`: wiring `AddTenantJourney` + `MapTenantJourneyEndpoints`.
- `apps/ops/TenantJourney/TenantJourneyDtos.cs` — NEW in `8a1612ac`: frozen DTOs + boundary validators (port of the frozen `dto.ts`).
- `apps/ops/TenantJourney/TenantJourneyEndpoints.cs` — NEW in `8a1612ac`: 9 journey endpoints + 3 accept endpoints + DI registration (`AddTenantJourney`).
- `apps/ops/TenantJourney/TenantJourneyGrpcBackend.cs` — NEW in `8a1612ac`: ops→core gRPC adapter (port of the frozen `backends.ts`; Grpc.Tools client stubs of the existing tenant proto) + `TenantJourneyOptions`.
- `apps/ops/TenantJourney/TenantJourneyService.cs` — NEW in `8a1612ac`: `ForwardContext`, `ITenantJourneyBackend` seam, generic error translation (port of the frozen service).
- `apps/ops/Tests/AcceptEntryPoint.cs` — updated in `8a1612ac`: gate-passing POSTs carry a well-formed accept body (endpoint now exists; see Decision log).
- `apps/ops/Tests/AuditAttribution.cs` — NEW in `8a1612ac`: 3 D6(f) facts.
- `apps/ops/Tests/SessionFixation.cs` — NEW in `8a1612ac`: 4 D8 invariant facts.
- `apps/ops/Tests/TenantJourneyContract.cs` — NEW in `8a1612ac`: 18 contract facts (9 endpoints + validation + no-backend 503).
