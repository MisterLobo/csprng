<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-293g — Core SubmitEvidence production wiring: pjDeps (Verification/Engine/OpenTenant) + service-identity interceptor exemption (child of TKT-293)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Parent:** [TKT-293](TKT-293-provider-journey-transport.md) (provider-journey transport; parent stays `open`)
- **Depends on:** [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) (`done` — the `SubmitEvidence` RPC, `evidence.go` handler, interceptor enforced entry, and `bun_verification.go` the production writer the wiring attaches); [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) (`done` — the gateway route that calls this RPC with no bearer today)
- **Blocks:** the production end-to-end evidence path (a live gateway `SubmitEvidence` call cannot succeed until Core is wired and exempted — sibling [TKT-293h](TKT-293h-submit-evidence-response-shape-e2e.md), cut in parallel, is the response-shape reconciliation + live e2e proof slice and is **blocked on TKT-293g landing first**; this ticket names the dependency, it does not carry the e2e proof)
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** backend-doc (author/cutter); backend-dev (implementer) (pending); backend-testing (testing) (pending); backend-qa (QA) (pending); backend-lead (closer) (pending)
- **Created:** 2026-11-07
- **Linked sessions:** `docs/sessions/2026-11-07.md`

## Goal

Make the landed Core `SubmitEvidence` RPC ([TKT-293d](TKT-293d-core-submit-evidence-rpc.md), `done`) reachable in production by wiring its three deferred `Deps` — `Verification`, `Engine`, and `OpenTenant` — into the `pjDeps` construction in `apps/core/internal/server/server.go` and by giving the tenant interceptor a service-identity exemption path for this RPC, so a service-identity call no longer fails closed `UNAVAILABLE` / unauthenticated before reaching the handler.

## Background / context

- [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) landed the Core half of the deferred evidence contract (contract 16): the `SubmitEvidence` RPC in `proto/csprng/provider/v1/provider.proto`, the handler `apps/core/internal/providerjourney/evidence.go`, the `SubmitEvidence` entry in the JWT tenant interceptor enforced set (`apps/core/internal/server/jwt_tenant_interceptor.go:162`), and the production verification writer `apps/core/internal/providerjourney/bun_verification.go`.
- The production writer exists and is the landed `VerificationWriter` implementation — but [TKT-293d](TKT-293d-core-submit-evidence-rpc.md)'s `Files touched` fixes its own slice and deliberately excludes `apps/core/internal/server/server.go`. The `pjDeps` construction at `server.go:1470-1477` wires only `Store/Blocks/Overrides/Settings/Subject`; `Verification/Engine/OpenTenant` are **never wired**, so in production the handler's nil-dep guard (`evidence.go:69-71`) returns `codes.Unavailable` ("evidence intake unavailable") for every `SubmitEvidence` call. The fail-closed behavior is the specified nil-dep rule — it is correct, and it is also a dead prod path.
- Additionally, [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) §6.4 settles the tenancy model as **interceptor tenancy governs this RPC**: the handler resolves tenancy from the JWT-claims interceptor's `TenantContext` and reads the `tenant_{tid}.memberships` row through the tenant handle. The gateway route ([TKT-293e](TKT-293e-gateway-submit-evidence-route.md)) calls `SubmitEvidence` with `bearerToken: undefined` — no bearer — and the interceptor denies no-bearer calls on enforced methods (`jwt_tenant_interceptor.go:290-296` → `codes.Unauthenticated`). So even with `pjDeps` wired, today's production call is rejected before the handler. Session evidence: `docs/sessions/2026-11-07.md` (the 293d implementer and 293d/293e close sections record both residuals).
- The `Deps` seam is already defined: `apps/core/internal/providerjourney/service.go:34-59` carries `Verification VerificationWriter`, `Engine *policy.Engine`, and `OpenTenant func(tenantID string) (*bun.DB, error)`; the `VerificationWriter` interface (`LoadVerification` / `SaveVerification`) is at `service.go:71-74`, and the production implementation is `BunVerificationWriter` (`bun_verification.go:22`, compile-time conformance at `bun_verification.go:26`).

## Scope

### In scope

- Wiring `Verification`, `Engine`, and `OpenTenant` into `pjDeps` at `apps/core/internal/server/server.go:1470-1477` (§Implementation details 1), so the nil-dep guard at `evidence.go:69-71` is satisfied in production.
- The Core-side service-identity exemption in the interceptor path for `SubmitEvidence` (§Implementation details 2) — the decision seam this ticket carries for ruling, pinned to the codebase's existing service-identity precedent.
- Tests proving the wired path: a server-wiring test (or grep-level assertion, per the tester/QA lane's call) that `pjDeps` carries non-nil `Verification/Engine/OpenTenant` in the production construction, and a test that a service-identity call passes the interceptor for `SubmitEvidence` while a no-identity no-bearer call still fails closed.

### Out of scope / non-goals

- **The gateway caller identity / live call.** The gateway route already exists ([TKT-293e](TKT-293e-gateway-submit-evidence-route.md), `done`) and calls no-bearer today. Changing what the gateway presents on the wire is exercised by the live e2e proof in sibling [TKT-293h](TKT-293h-submit-evidence-response-shape-e2e.md) (which is blocked on this ticket); any gateway edit that half requires is 293h's (or a follow-up 293h names) — this ticket wires the Core side that **accepts** a service identity and never edits the gateway.
- **The web transport** ([TKT-293f](TKT-293f-web-submit-evidence-transport.md), `done`).
- **Any proto, handler, or `Deps` reshaping.** The `VerificationWriter` interface, the three `Deps` fields, and the `evidence.go` nil-guard are landed by 293d and are consumed as-is. If the ruling in §Implementation details 2 requires an `evidence.go` change (e.g. how tenancy attaches on the service-identity path), that change is named in the decision log as a 293d-owned follow-up, not smuggled into this slice.
- **Any schema change** — no model, no column, no migration. The six verification columns are [TKT-103e](TKT-103e-verification-columns.md)'s (`done`); this ticket writes through them via the landed writer and lands none.

### Boundary rule for every interface this ticket consumes

| Interface | This ticket's half (293g) | The owning ticket's half |
| --- | --- | --- |
| `providerjourney.Deps` + the `VerificationWriter` seam ([TKT-293d](TKT-293d-core-submit-evidence-rpc.md)) | **constructs and assigns** the three fields in `pjDeps` at `server.go:1470-1477`, using the exact pinned providers in §Implementation details 1 | 293d owns the `Deps` struct, the interface, the handler, the nil-guard semantics, and the writer implementation — none re-decided here |
| The gateway `SubmitEvidence` call ([TKT-293e](TKT-293e-gateway-submit-evidence-route.md), `done`) | **accepts** a service-identity call on the Core side once the exemption lands (this ticket's half) | The live call (web → gateway → Core response-shape proof) belongs to sibling [TKT-293h](TKT-293h-submit-evidence-response-shape-e2e.md), which depends on this ticket landing first; the gateway route itself (controller, DTO, seam, adapter) stays 293e's |
| The JWT tenant interceptor enforced set ([TKT-293d](TKT-293d-core-submit-evidence-rpc.md) §6.1; `jwt_tenant_interceptor.go:162`) | **adds the exemption path** for this one RPC (§Implementation details 2); the other enforced methods keep the JWT-claims rule unchanged | 293d owns the enforced-set membership; this ticket owns the exemption mechanism for `SubmitEvidence` only — no other method's authz changes |
| The production `VerificationWriter` (`bun_verification.go`, 293d's production writer) | **instantiates** it in the wiring (§Implementation details 1) | 293d owns the writer's load/save semantics; this ticket adds no writer method |

## Reproduction

**Steps to reproduce**

1. Boot Core with the production `pjDeps` construction (`apps/core/internal/server/server.go:1470-1477`).
2. Call `csprng.provider.v1.ProviderJourneyService/SubmitEvidence` with a valid evidence map.
3. Observe the handler's nil-dep guard (`apps/core/internal/providerjourney/evidence.go:69-71`): `Verification`, `Engine`, and `OpenTenant` are all nil in `pjDeps`, so every call returns `codes.Unavailable` ("evidence intake unavailable") before any validation or write.
4. Separately, call `SubmitEvidence` with no bearer (as the [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) gateway does today): the interceptor's bearer extraction (`jwt_tenant_interceptor.go:290-296`) denies with `codes.Unauthenticated` before the handler runs.

**Expected:** a service-identity call to `SubmitEvidence` reaches the handler with the three deps non-nil and proceeds through the §4 status mapping ([TKT-293d](TKT-293d-core-submit-evidence-rpc.md) §4); a call with neither JWT nor service identity still fails closed.

**Actual:** every production `SubmitEvidence` call fails closed `UNAVAILABLE` (nil deps), and every no-bearer call — including the gateway's — fails `Unauthenticated` at the interceptor. The RPC is unreachable in prod.

**Reproduces on:** HEAD at cut time (2026-11-07), per the 293d close record and the session evidence cited above.

## Implementation details

### 1. The `pjDeps` wiring (pinned providers — verified against the tree at cut time)

In `apps/core/internal/server/server.go`, inside the `pjDeps` construction block at `server.go:1442-1477`, extend the `providerjourney.Deps{...}` literal at `server.go:1470` with three fields, each from the provider named below. The types must match the `Deps` fields exactly (`service.go:47-58`):

- **`Verification`:** `&providerjourney.BunVerificationWriter{}` — the landed production writer (`bun_verification.go:22`, compile-time conformance `var _ VerificationWriter = (*BunVerificationWriter)(nil)` at `bun_verification.go:26`). The `VerificationWriter` interface is `LoadVerification(ctx, handle, userID, role)` + `SaveVerification(ctx, handle, userID, role, state)` over the tenant-scoped `*bun.DB` handle (`service.go:71-74`); hermetic tests keep injecting the fake (`evidence_test.go`'s `fakeVerification`).
- **`Engine`:** `policy.NewEngine()` — the single global tenancy-bound engine (`policy.NewEngine() *Engine` at `apps/core/internal/policy/precedence.go:98`). The existing call site is `apps/core/internal/server/enrollment_wiring.go:330` (`Policy: policy.NewEngine()`); the wiring reuses that construction shape. Whether the wiring shares the enrollment instance or constructs a second `policy.NewEngine()` is the implementer's call to record in the decision log — the engine is stateless-by-contract for `Resolve` (the resolved `RequirementSet` per call), but the choice is recorded, not silent.
- **`OpenTenant`:** `tenantDBOpener(ctx, cfg.DatabaseURL, tenantDir)` — the exact opener the production wiring already builds (`func tenantDBOpener(ctx, databaseURL, tenantDir) func(tenantID string) (*bun.DB, error)` at `server.go:856`). The returned func's type matches `Deps.OpenTenant` (`func(tenantID string) (*bun.DB, error)`, `service.go:58`) exactly. The profile-store precedent at `server.go:1486` passes this same opener; the SubmitEvidence wiring does the same. The handler opens the tenant handle per call and closes it (`evidence.go:98-102`); the writer never sees a public/shared handle — retained, not re-decided.

**Nil-guard behavior (unchanged, now satisfied in prod):** `evidence.go:69-71` — any nil `Verification`/`Engine`/`OpenTenant` returns `codes.Unavailable` ("evidence intake unavailable"). This ticket does not modify the guard; after wiring, the guard is satisfied in the production construction and still fails closed in any construction that leaves a field nil. A wiring test must fail if any of the three fields is left nil in `pjDeps` (AC1).

### 2. The interceptor exemption shape — pinned precedent, with one ruling owed

**Pinned precedent (verified at cut time).** The codebase already has a service-identity auth shape: **mTLS peer-identity allowlist**, in `apps/core/internal/server/record_grpc.go`:

- `PeerAllowlist` config field — "the mTLS Signal-identity allowlist (expected: `["signal"]` or the mesh SPIFFE IDs). Empty identities never match (fail-closed)" (`record_grpc.go:108-111`).
- `peerIdentityFromTLS(ctx)` — extracts the caller identity from the gRPC context's TLS client cert (first DNS SAN, else URI SAN, else CommonName; empty when no TLS identity) (`record_grpc.go:140-165`).
- `peerAllowed(identity)` — listed identities pass; empty identity passes only under the `AllowPlaintext` dev-only escape hatch (`record_grpc.go:195-208`); `AllowPlaintext` defaults false, fail-closed (`record_grpc.go:113-118`).

The interceptor's own contract already names the pass-through principle for non-enforced methods (health probes, opaque-record mTLS, token-minting services pass through with the context untouched — `jwt_tenant_interceptor.go:259-264`), and `SubmitEvidence` is in the enforced set (`jwt_tenant_interceptor.go:162`), so today it takes the JWT path and denies no-bearer (`jwt_tenant_interceptor.go:290-296`).

**The ruling owed (not invented here).** Extending the record-service shape to this RPC raises one question the interceptor's JWT path answers with JWT claims and the service-identity path does not: **how tenancy attaches on the service-identity path.** 293d §6.4 settled that interceptor tenancy governs this RPC's persistence (the `tenant_{tid}.memberships` write requires a resolved tenancy handle), and the handler's `authorize()` requires a `TenantContext` (`service.go:100-104`). The ruling must pick one of:

- **(a)** the service-identity call carries the tenancy for the interceptor to attach (e.g. a service-identity JWT minted for the gateway, or a tenancy claim on the service-identity credential), reusing the JWT-claims tenancy attach with a service-identity issuer; or
- **(b)** the exemption attaches a tenancy derived by another ruled source (e.g. the target tenancy asserted by the gateway and validated server-side), recorded with its own oracle analysis.

The ruling is recorded as a dated decision-log row (backend-lead, with security) **before implementation**; whichever option is ruled, the fail-closed properties are fixed: an unlisted or empty peer identity never reaches the handler (the `peerAllowed` precedent), the exemption covers `SubmitEvidence` only, and every other enforced method keeps the JWT rule. If the ruling requires an `evidence.go` tenancy change, it is recorded as a 293d-owned follow-up (§Scope), not made here. No principal, no tenancy, no handler — in that order.

## Plan

1. Rule the §Implementation details 2 tenancy-attachment question (backend-lead + security) and record the dated decision; the exemption shape follows the ruled option.
2. Extend `pjDeps` at `apps/core/internal/server/server.go:1470` with `Verification`, `Engine`, and `OpenTenant` per §Implementation details 1 (pinned providers); record the shared-vs-second engine choice in the decision log.
3. Land the interceptor service-identity exemption for `SubmitEvidence` per the ruling (§Implementation details 2), reusing the `peerIdentityFromTLS` / `peerAllowed` precedent shape.
4. Add tests: (i) production `pjDeps` carries non-nil `Verification/Engine/OpenTenant`; (ii) a service-identity call passes the interceptor for `SubmitEvidence`; (iii) a no-identity no-bearer call still fails closed.
5. Run the scoped suite `cd apps/core && go test ./internal/server/ ./internal/providerjourney/ -count=1` and `cd apps/core && go vet ./internal/server/ ./internal/providerjourney/`; run the grep bars in the ACs.
6. QA gate (owner: backend-testing + backend-qa + backend-lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-07 | Cut as `TKT-293g`, a lettered child of `TKT-293`, at **P3**, for the Core half of the deferred evidence contract's production path (siblings 293d/e/f are `done`; 293h, cut in parallel, is the gateway half; parent stays `open`). | The unwired `pjDeps` and the no-bearer interceptor denial are the recorded residuals of 293d's close and 293e's close — they were excluded from 293d's `Files touched` by design (the wiring lane was named but never cut), so they need their own ticket with their own close bar rather than a reopening of a `done` child. P3 is the family band (293d/e/f all P3): enabling work on decided contracts where the repo's own record (the 293d close verdict, the session evidence) shows the prod RPC fails closed — nothing is live-broken on an exposed surface, and the fail-closed state is the specified nil-dep behavior, not an outage. | **A new sequential number** (rejected: permission — tickets stay under the same family; lettered children share the parent numeric ID per AGENTS.md, following the TKT-293a–f pattern); **P1** (rejected: P1 is the parent's own band for a live wrong answer with a real caller today — this RPC fails closed `UNAVAILABLE`, the specified behavior, so it must not jump the dispatch queue ahead of the parent's own close bar); **folding the wiring into 293d** (rejected: 293d's `Files touched` expressly excludes `server.go` and a `done` ticket is not reopened); **claiming the exemption shape without a ruling** (rejected: the tenancy-attachment question in §Implementation details 2 is a security decision — the ticket names the precedent and the options, it does not invent the answer) |
| 2026-11-07 | The fail-closed state today (`UNAVAILABLE` in prod, `Unauthenticated` for the gateway's no-bearer call) is recorded as **correct, and unchanged by this cut** — this ticket exists to wire past it, not to relax it. | The nil-dep guard (`evidence.go:69-71`) is the specified 293d behavior (nil dep → `UNAVAILABLE`, never a miss, never a no-op), and the interceptor's no-bearer denial is the specified JWT rule. Until §1 and §2 land, the honest production answer for this RPC is "not yet wired", said in a status code the gateway already maps. | **Relaxing the nil-guard or the interceptor now** (rejected: either would convert a specified fail-closed into a silent pass-through — the exact defect class the 293d decision log names); **leaving the wiring ownerless** (rejected: the residual has now been carried across two closes — named, ticketed, and scheduled, not just noted) |
| 2026-11-07 | **Commit HOLD (gate red on another lane's in-flight file):** the cut landed no commit on the first attempt — `node scripts/gate-doc-integrity.mjs` was exit 0 (REGRESSION=0) at the pre-commit check, but by commit time the doc-integrity gate (fail-closed, pre-commit line 178) reported REGRESSION=2, both findings on the sibling lane's untracked draft `TKT-293h-submit-evidence-response-shape-e2e.md` (L2/C4 + L2/C6: ticket file with no `docs/tickets/README.md` row — orphaned until the sibling lane indexes it). This slice's own files carry zero findings. The slice stays staged and uncommitted; retry after the sibling's index row lands in the tree. | Committing red is forbidden (house-rules hard rule 2 / QA gate), and repairing the orphan means editing the sibling lane's index ownership — "never another lane's scope". The hold is recorded here per the autonomous-commit protocol (gate red = one of the two legitimate hold reasons). | **Committing with `--no-verify`** (rejected: the forbidden escape that skips every hook including commitlint and leaves no record); **adding the 293h README row from this slice** (rejected: another lane's atomically-owned row — a duplicate/collision risk in the shared tree); **queueing a note and moving on silently** (rejected: an unrecorded hold violates the protocol) |

## Acceptance criteria

- [ ] **AC1 — `pjDeps` wires all three evidence deps in the production construction.** Bar: `test "$(sed -n '1470,1483p' apps/core/internal/server/server.go | grep -cE 'Verification:|Engine:|OpenTenant:')" -eq 3` → exit 0. (The line window covers the `pjDeps = providerjourney.Deps{...}` literal at `server.go:1470-1477` as cut; if the literal moves, the AC bar is re-pinned at dispatch to the new location with a dated superseding row, never silently.)
- [ ] **AC2 — the providers are the pinned ones.** Bar: `test "$(grep -cE 'BunVerificationWriter' apps/core/internal/server/server.go)" -ge 1 && test "$(grep -cE 'policy.NewEngine\(\)' apps/core/internal/server/server.go)" -ge 1 && test "$(grep -cE 'tenantDBOpener\(ctx, cfg.DatabaseURL, tenantDir\)' apps/core/internal/server/server.go)" -ge 2` → exit 0. (`tenantDBOpener(ctx, cfg.DatabaseURL, tenantDir)` appears twice: the pre-existing profile-store precedent at `server.go:1486` and the new `OpenTenant` assignment.)
- [ ] **AC3 — the existing specs still pass (the wiring fits the construction).** Bar: `cd apps/core && go build ./internal/server/ ./internal/providerjourney/` → exit 0. (A wiring type mismatch against `Deps` fails the build — the AC is fail-closed on the exact field types.)
- [ ] **AC4 — the nil-guard is intact: an unwired construction still fails closed UNAVAILABLE.** Bar: `test "$(cd apps/core && go test ./internal/providerjourney/ -run 'TestSubmitEvidence' -count=1 2>&1 | grep -c '^ok')" -eq 1` → exit 0. (The seven 293d handler tests, which include the nil-dep and no-tenancy fail-closed cases, must still pass unchanged; this ticket changes no handler behavior.)
- [ ] **AC5 — the interceptor exemption exists for SubmitEvidence only.** Bar: `test "$(grep -cE 'SubmitEvidence' apps/core/internal/server/jwt_tenant_interceptor.go)" -ge 1` → exit 0, and the ruled exemption mechanism's pass bar (named in the ruling decision row) is exercised by the step-4 test. (The mechanism-specific bar is fixed by the ruling; this AC pins only that the exemption lands on this RPC and no other enforced method's JWT rule changes — a global bypass would fail the review, criterion C.)
- [ ] **AC6 — static analysis and coverage are green, fail-closed per leg.** Bar: `cd apps/core && go vet ./internal/server/ ./internal/providerjourney/ && go test ./internal/server/ ./internal/providerjourney/ -count=1 -coverprofile=cover-293g.out && test "$(go tool cover -func=cover-293g.out | grep -c '^total:')" -eq 1 && go tool cover -func=cover-293g.out | awk '/^total:/{v=$NF; sub(/%/,\"\",v); exit !(v>=60)}'` → exit 0. The `total:` count guard asserts the line exists exactly once before the awk threshold, so awk cannot exit 0 on no input (293d's AC11 pattern).
- [ ] **AC7 — this ticket has at least one implementation landing commit.** Bar: `test "$(git log --grep='Refs: TKT-293g' --format='%H' -- apps/core/internal/server/server.go apps/core/internal/server/jwt_tenant_interceptor.go | wc -l)" -ge 1` → exit 0. Scoped to implementation commits touching the wiring paths only; documentation-only commits do not satisfy this bar (293d's AC9 pattern).
- [ ] **AC8 — the doc-integrity gate is green.** Bar: `node scripts/gate-doc-integrity.mjs` → exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

_(implementer pastes command outputs at close; cut-time RED state: `pjDeps` at `server.go:1470-1477` wires only `Store/Blocks/Overrides/Settings/Subject` — `grep -cE 'Verification:|Engine:|OpenTenant:'` over the literal returns 0; `SubmitEvidence` is in the enforced set with no exemption; a prod call returns `UNAVAILABLE` (nil deps) or `Unauthenticated` (no bearer). Re-verified at dispatch.)_

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-293g)

| File | Change the implementation will make |
| ---- | ----------------------------------- |
| `apps/core/internal/server/server.go` | Extend the `pjDeps = providerjourney.Deps{...}` literal (`server.go:1470`) with `Verification`, `Engine`, and `OpenTenant` from the pinned providers (§Implementation details 1) |
| `apps/core/internal/server/jwt_tenant_interceptor.go` | The service-identity exemption path for `SubmitEvidence` per the ruling (§Implementation details 2); no other enforced method's rule changes |
| `apps/core/internal/server/<wire test>.go` | Tests: production `pjDeps` non-nil; service-identity call passes for `SubmitEvidence`; no-identity call still fails closed (§Plan step 4) |
| `docs/tickets/TKT-293g-core-submit-evidence-pjdeps-wiring.md` | This ticket (the doc artifact of this slice, with commit SHA) |

## Risks / open questions

- **The tenancy question on the service-identity path is the ruling this ticket carries.** 293d §6.4 settles interceptor tenancy for the JWT path; a service-identity call has no JWT claims to attach. Until the ruling lands (§Implementation details 2), the implementer does not guess — and the exemption lands only with the ruled attachment.
- **The peer-allowlist shape is Signal-precedented, not gateway-precedented.** `record_grpc.go`'s allowlist names `["signal"]` / mesh SPIFFE IDs; the gateway's service identity (minted how, by whom, for which tenancy) is the sibling 293h's half. 293g must not hardcode a gateway identity string into Core — the allowlist entry for the gateway is configured/owned per the ruling, and its name is recorded in the ruling row, not invented at implementation.
- **Two engines or one.** `policy.NewEngine()` is called per construction site today (enrollment at `enrollment_wiring.go:330`); whether submit-evidence reuses a shared instance or constructs its own is recorded by the implementer (step 2). If `Resolve` proves stateful across calls, sharing becomes a correctness question — a reason to record, not to assume.
- **The 293h dependency is a handoff, not an AC.** A production end-to-end success needs both halves (293g Core acceptance + 293h gateway presentation). This ticket's ACs close on the Core half alone; the end-to-end proof is the handoff to 293h, named here so it is not lost, never inside an AC box (per the AC standard).
