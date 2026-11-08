<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-293j — Gateway service-identity presentation + authorize provider-leg (child of TKT-293)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Parent:** [TKT-293](TKT-293-provider-journey-transport.md) (provider-journey transport)
- **Depends on:** [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md) (Core acceptance of the service-identity JWT — iss allowlist, mirrored `spiffe://mesh/gateway` naming, ruling (a): the service JWT carries tenancy, the interceptor reuses the JWT-claims attach, `SubmitEvidence` only)
- **Blocks:** [TKT-293h](TKT-293h-submit-evidence-response-shape-e2e.md) live bar (a domain `400` on the live chain is unreachable while the gateway presents no identity — today it answers `Unauthenticated`)
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** backend-doc (author/cutter); backend-dev (implementer) (pending); gateway/frontend lanes (pending); backend-testing (testing) (pending); backend-qa (QA) (pending); backend-lead (closer) (pending)
- **Created:** 2026-11-07
- **Linked sessions:** `docs/sessions/2026-11-07.md`

## Goal

The gateway presents a Core-accepted service identity when it calls `SubmitEvidence`, so a live call reaches the Core handler; callers with no bearer still fail closed at the interceptor.

## Background / context

- [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md) (`open`, implementation landing) wires the Core half: `pjDeps` (`Verification`/`Engine`/`OpenTenant`) plus the service-identity interceptor exemption for `SubmitEvidence` only — iss allowlist, mirrored `spiffe://mesh/gateway` naming, ruling (a): the service JWT carries tenancy, the interceptor reuses the JWT-claims attach unchanged, handler untouched. Nobody owns the other half: the gateway presenting that identity.
- Today the gateway calls `SubmitEvidence` with `bearerToken: undefined` (`apps/gateway/src/provider-journey/provider-join-evidence.controller.ts:46`), so `backends.ts` sets no `authorization` metadata on that call, and the provider-journey gRPC channel is insecure mesh-internal with no mTLS/SPIFFE credentials (`apps/gateway/src/provider-journey/backends.ts:49-50`). Even after 293g lands, the gateway's live call is denied `Unauthenticated` at the interceptor — Core accepts an identity nobody presents.
- The 293g ruling permits two presentation shapes: (i) a service JWT minted by AuthService for the gateway, or (ii) an mTLS client cert once the channel carries TLS. It also names a 293d-owned follow-up: the service credential must satisfy `authorize()` as landed (provider-side role plus a subject resolvable via `Subject.ResolveProviderBySubject`, `apps/core/internal/providerjourney/service.go:100-124`), else relaxing that leg is 293d's ruling. 293d is `done`, so that relaxation decision has no owner; it belongs here.
- [TKT-293h](TKT-293h-submit-evidence-response-shape-e2e.md)'s live bar expects a domain `400` (live chain), which an unpresented identity can never produce — it answers `Unauthenticated`. 293h's scope expressly excludes gateway enrichment, so this half cannot be folded there.

## Scope

- In scope:
  - **Gateway presentation:** token/cert acquisition and `authorization` metadata attachment on the `SubmitEvidence` call only (`provider-join-evidence.controller.ts`, `provider-journey.service.ts`, `backends.ts`) — the service-identity seam, the configured issuer/identity name source, and the gateway config surface (`PROVIDER_JOURNEY_GRPC_URL` / `CORE_GRPC_URL` neighbours in `provider-journey.module.ts`).
  - **The mint seam (preferred, pinned in §Implementation details 1):** the Core `authz` service-identity mint, exercised by tests at the Core side and consumed by the gateway acquisition path.
  - **The authorize() provider-leg clearing:** the service credential carries a provider-side role and a subject resolvable via `Subject.ResolveProviderBySubject`, or the 293d-relaxation is ruled inside this slice with its own oracle analysis (decision-log row, not smuggled).
  - Fail-closed properties and their tests (mis-match, missing, wrong-issuer identities denied; no-bearer callers unchanged).
- Out of scope / non-goals:
  - **Core acceptance** is [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md)'s — this ticket never widens Core's exemptions, never touches the interceptor's allowlist mechanics, and never adds another method to the exemption.
  - The live e2e proof is [TKT-293h](TKT-293h-submit-evidence-response-shape-e2e.md)'s close bar; this ticket's close is stub/grep-provable presentation (metadata attaches, Core accepts, identity mis-match fails closed). No live-cluster AC.
  - Web client conversion (`membership_id` → `IntakeResponse`) is 293h's; gateway response shape stays 293e's `{membership_id}`.
  - Migration policy (`docs/architecture/migration-policy.md`): no schema change is planned in this slice; if the authorize-leg clearing needs a model/migration, that is a recorded scope change with the Go-first chain, never an inline add.

<!-- SCOPE BOUNDARY RULE (user directive 2026-10-15, binding on new tickets):
  For every interface this ticket CONSUMES, the Scope must state where
  the boundary sits: which half is this ticket's work and which half
  belongs to the ticket that owns the interface. Naming a dependency is
  not enough — "driven against the TKT-207b primitives" without saying
  WHICH primitives this ticket drives leaves the driver unowned (that is
  how the media plane went unbuilt under 16 green ACs, TKT-207c).
  Enforced structurally by `scripts/gate-ticket-scope-clarity.mjs`
  (fail-closed in `.husky/pre-commit`): F2/F3 require both lists to be
  present. The TRUTH of the stated boundaries is graded by QA/review,
  never by the gate. -->

| Interface consumed | This ticket's half | Owning ticket's half |
| ------------------ | ------------------ | -------------------- |
| Core service-identity acceptance (iss allowlist, JWT-claims tenancy attach, `SubmitEvidence`-only exemption) | **Presents** the identity the acceptance expects: mints/acquires the credential, attaches it on the `SubmitEvidence` call | [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md) owns acceptance and the allowlist config (`CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS`, default `spiffe://mesh/gateway`, `apps/core/internal/server/server.go:1274`) — this ticket never edits the interceptor |
| `authz` mint seam (`MintCoreJWT`, `MintClaims`) | Adds/consumes the service-identity mint wrapper (§Implementation details 1) | The existing user-JWT mint paths (`ExchangeAssertion` / `MintForAssertion`) are untouched |
| `providerjourney.Service.authorize()` | Clears the provider leg for the service credential (carries role + resolvable subject) or rules the relaxation with oracle analysis | [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) (`done`) owns the landed `authorize()` rule; the relaxation decision (if any) is ruled inside this slice, never silently |
| Gateway `SubmitEvidence` route (293e) | Changes only what the gateway presents on the wire for that one call | 293e owns the route/DTO/seam/adapter shape and `{membership_id}`; the no-bearer callers' HTTP surface is unchanged |
| Live e2e chain (web → gateway → Core) | Stub/grep-provable presentation only | [TKT-293h](TKT-293h-submit-evidence-response-shape-e2e.md) owns the live proof |

## Implementation details

<!-- IMPL-DETAILS RULE (user directive 2026-10-15, binding on new tickets):
  The details this ticket COMMITS TO — event names, message shapes,
  struct layout, protocol variants, the seam's trait boundary — are
  written in the ticket, not left to the implementer's discretion. A
  detail the ticket does not fix is a detail free to drift from the
  ticket's own ACs.
  For every interface this ticket CONSUMES, state where the boundary
  sits (which half is this ticket's work, which half belongs to the
  owning ticket) — the same boundary rule as Scope, applied to the
  details.
  This section is a STRUCTURAL FLOOR target: the gate proves the
  section is present and non-placeholder. It does not grade quality —
  whether the stated details are sufficient to implement without
  inventing contract decisions is graded by QA/review (scale A+..F,
  B− floor; see docs/house-rules.md, AGENTS.md, and
  .hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md
  §2b). -->

1. **Mint mechanism (pin).** Preferred shape, verified by grep at cut time: the codebase has **no** gateway/service-identity mint wrapper today — the only Core mint seams are `authz.MintCoreJWT(sub, tenantID, roles, MintConfig)` (`apps/core/internal/authz/mint.go:110`) and `authz.MintClaims` (`apps/core/internal/authz/claims.go:406`), both user-JWT profiles. This ticket therefore adds `MintServiceIdentity` (exact name) in `apps/core/internal/authz/mint.go`: a thin wrapper over `MintCoreJWT` that takes `(sub, tenantID, roles, issuer, MintConfig)`, sets `cfg.Issuer = issuer` (the configured `spiffe://mesh/gateway` name, never a literal), and otherwise inherits the landed signing/TTL/Transit discipline. The **mTLS client-cert alternate** is named and kept: if the AuthService mint path cannot be wired for the gateway (see Risks), this ticket picks the mTLS client-cert shape instead — gateway channel TLS with a client cert whose SPIFFE ID is `spiffe://mesh/gateway`, presented as peer identity to the same 293g allowlist — and names its owner in the decision log. One shape lands; the other is recorded rejected with the reason. The ruling that selects between them is this ticket's §Implementation details 1, recorded at implementation time as a dated decision-log row (not invented now).
2. **Configured identity name source (never hardcoded).** The gateway reads its service-identity issuer/name from config (new env, e.g. `PROVIDER_JOURNEY_SERVICE_ISSUER`, defaulting alongside the existing `CORE_GRPC_URL`/`PROVIDER_JOURNEY_GRPC_URL` reads in `provider-journey.module.ts`); the Core side already reads `CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS` (`server.go:1274`). The two must carry the same value (`spiffe://mesh/gateway`); a mismatch is a deployment configuration error, surfaced as fail-closed denial, never a code literal on either side.
3. **Gateway attachment (SubmitEvidence only).** `ProviderJoinEvidenceController.submitEvidence` builds its context with the acquired service token as `bearerToken` (replacing `bearerToken: undefined` for this route only); `metadataForProviderJourney` (`backends.ts`) already sets `authorization: Bearer <token>` when `ctx.bearerToken` is present and omits it entirely when absent — that helper is consumed as-is for this call, and the `submitEvidence` adapter path (`backends.ts:558`) is the only call site that gains the identity. Every other provider-journey call keeps its existing bearer behaviour. The token is never logged (`auth=${ctx.bearerToken ? 'bearer' : 'none'}` remains the only log shape).
4. **Fail-closed properties.** (a) No token available → the call carries no `authorization` metadata and Core denies `Unauthenticated` (today's behaviour); the gateway never fabricates a token. (b) Wrong-issuer / unlisted / expired service JWT → the 293g interceptor's single generic denial, handler never invoked (293g's mechanism, this ticket's test). (c) A service credential whose `sub` resolves to no provider row → handler's generic miss (`NOT_FOUND`, no oracle), per `authorize()` as landed. (d) No method other than `SubmitEvidence` gains the exemption.
5. **Authorize provider-leg decision.** Two ruled options, decided in the decision log at implementation: **(i)** the minted service JWT carries a provider-side role and a `sub` that `Subject.ResolveProviderBySubject` resolves (the gateway's service identity is bound to a real provider row), satisfying `authorize()` unchanged; or **(ii)** the 293d-relaxation — `SubmitEvidence`'s `authorize()` leg relaxed for the service-identity path — with its own oracle analysis (why no oracle: tenancy comes from validated claims, the provider row is reached via the same generic-miss path, and no new distinguishable error is introduced). Option (ii) is a decision row with reasoning, never a silent code change.
6. **Gateway config surface.** New gateway env alongside `provider-journey.module.ts` reads: the service-issuer name (§2), the token acquisition source (mint endpoint / file / env per §1), and — only under the mTLS alternate — the client-cert/key paths and the channel TLS switch. All env-driven; no K8s service names or identity strings hardcoded (house-rules forbidden rule).

## Plan

1. Confirm the 293g ruling against the landed tree (interceptor allowlist `CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS`, `spiffe://mesh/gateway` default, JWT-claims attach) and pin any drift as a decision-log row.
2. Land the Core mint seam (§Implementation details 1): `MintServiceIdentity` in `mint.go` + unit tests (issuer override, no-literal, inherits signing discipline).
3. Land the gateway presentation (§Implementation details 3, 6): service-identity context on the `SubmitEvidence` route only, configured identity name source, no-token fail-closed unchanged.
4. Clear the authorize provider leg (§Implementation details 5): ruled option (i) or (ii) with its decision-log row and tests — service credential passes `authorize()`; mis-match/unknown-subject denied without an oracle.
5. Add the tests named in the ACs; run the scoped suites (`apps/core/internal/providerjourney`, `apps/core/internal/authz`, gateway provider-journey jest) and `go vet` on touched packages.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-07 | Cut as `TKT-293j`, a lettered child of `TKT-293`, at **P3**, `draft` (letter `j`: `i` is the parallel GET-intake ticket). | Acceptance (293g) and presentation are two sides of one seam — the ruling itself splits them ("presenting it ... is the 293h half" in 293g erred: the gateway half is this ticket, named `j` to avoid colliding with the sibling `i` lane). P3 is the family band (293d/e/f/g/h all P3): enabling work on a decided contract whose prod path fails closed by specification, not an outage. | A new sequential number (rejected: permission — lettered children share the parent numeric ID, following the TKT-293a–h pattern); **293i** (rejected: the GET-intake ticket is being cut in parallel under `i`); **P1** (rejected: nothing live-broken is exposed — the RPC fails closed, the specified behaviour) |
| 2026-11-07 | Why separate from 293g. | 293g owns Core acceptance and "never edits the gateway" by its own boundary row; the gateway presentation half needs its own close bar (metadata attaches, Core accepts, mis-match fails closed) and its own lane. One ticket = one lane, one close bar. | Folding into 293g (rejected: reopens 293g's boundary and its File-touched discipline); leaving the gateway half unowned (rejected: that is the current defect — the 293g ruling names the presentation half but no ticket carries it) |
| 2026-11-07 | Why not fold into 293h. | 293h's scope expressly excludes gateway enrichment and its live bar assumes the identity already works; this ticket is the stub/grep-provable presentation half that 293h's live `400` bar depends on. | Folding into 293h (rejected: 293h is the response-shape + live-proof slice with a different close bar; a second lane inside it violates one-ticket-one-lane) |
| 2026-11-07 | The 293d authorize follow-up is taken here (unowned otherwise). | The 293g ruling names the follow-up "for 293d to rule"; 293d is `done`, so the relaxation decision has no owner unless this ticket takes it. §Implementation details 5 rules it inside this slice with its own oracle analysis. | Leaving it with 293d (rejected: a `done` ticket cannot take new rulings); smuggling the relaxation into the implementation (rejected: it is a security decision, recorded as a decision-log row) |
| 2026-11-07 | Mint pin: `MintServiceIdentity` wrapper over `MintCoreJWT` (grep-verified: no gateway mint seam exists at cut time). | `MintCoreJWT` (`mint.go:110`) is the landed Core mint seam; a wrapper that only overrides the issuer inherits its signing/TTL/Transit discipline for free and keeps the JWT-claims attach 293g ruled. | Inventing a new mint profile (rejected: a second profile is a second audit surface); naming the mTLS client-cert shape as primary (rejected: the channel is insecure today and carries no TLS at all — the JWT shape needs no channel change) |
| 2026-11-07 | **HOLD on the doc-integrity gate at cut time:** `node scripts/gate-doc-integrity.mjs --quiet` → exit 1, REGRESSION=2 — both findings are `L2/C4`+`L2/C6` on the sibling lane's untracked `docs/tickets/TKT-293i-provider-join-intake-get-transport.md` (ticket file with no README index row yet), not on this ticket. Neither finding names a file this slice owns. Per the cut brief, the sibling lane's index row is not edited here; the gate is re-run after the sibling lands and this row is superseded by the green result. | The orphan is the sibling `i` lane's in-flight file (created minutes before this ticket, untracked at gate time). Committing red is forbidden (house-rules hard rule), and "fixing" the orphan by adding the sibling's row would be committing another lane's scope. | Adding the 293i index row here (rejected: another lane's scope — the sibling cuts its own row with its own commit); committing red (rejected: hard rule 2); ignoring the findings (rejected: the gate is the final gate and the HOLD must be recorded, not waved) |
| 2026-11-07 | **HOLD superseded — gate green on retry:** after the sibling 293i lane landed its ticket + index row, `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, REGRESSION=0 (HISTORICAL-DISCLOSED=289, PLACEHOLDER=1). This ticket's slice commits on that result. | The HOLD row above recorded the sibling-caused red; the re-run proves the red was entirely the sibling orphan and this slice's files are gate-clean. | Committing on the red run (rejected: hard rule 2); editing the sibling's row (rejected: another lane's scope — untouched) |
| 2026-11-07 | **Interleave escalation (recorded, not resolved by revert):** this slice's staged files (`docs/tickets/TKT-293j-gateway-service-identity-presentation.md` + the 293j row in `docs/tickets/README.md`) were swept into the sibling lane's commit `5b62dbe7e` ("cut TKT-293i", footer `Refs: TKT-293i`) via the shared index. The content landed byte-identical (HEAD version verified: HOLD + supersede rows present), but the commit carries the sibling's footer, so AC7's bar as written (`git log --grep='Refs: TKT-293j'` over the implementation paths) does not match it. Not amended or reverted (never amend another lane's commit); handed to the Supervisor per the concurrency protocol, with the follow-up AC7 re-pin to be ruled at implementation dispatch. | The sweep is the shared-index hazard the concurrency protocol names; the content is correct and complete, only the attribution/footer is wrong. A doc-only follow-up commit cannot satisfy AC7 by design, and rewriting the sibling's commit is forbidden. | Amending `5b62dbe7e` (rejected: not HEAD-and-yours — history rewrite of another lane's commit); silently ticking AC7 (rejected: the bar as written fails and must be re-pinned by row, not waved) |
| 2026-11-07 | **Interleave repair (HEAD-and-yours amend):** the first follow-up commit (`0c5592b2`) itself swept foreign files via lint-staged restaging (sibling `TKT-293i` create, a `TKT-293g` line, the sibling README row) under this ticket's footer. Repaired by soft-resetting that commit (it was HEAD-and-yours), unstaging every foreign path (left intact in the working tree for their owning lanes), and recommitting only this slice's file + the 293j README row. No other lane's content was edited or reverted. | A HEAD-and-yours amend is the protocol-sanctioned repair; leaving the swept commit would misattribute the sibling's ticket to `Refs: TKT-293j` and break the sibling's own AC7-equivalent bar. | Leaving `0c5592b2` as-is (rejected: misattribution of another lane's scope); `git reset --hard` to clean the tree (rejected: destroys other lanes' work) |
| 2026-11-08 | **Promotion pre-flight pass 1: HOLD (technical lane HOLD, impl-detail grade C+; lifecycle lane ACCEPT).** Verified by execution at HEAD (Supervisor): `grep -c 'bearerToken: undefined'` on the controller = 4 (`:23` and `:59` comments, `:46` live SubmitEvidence, `:72` live GET added by TKT-293i, which is now `done`); the file is 610 lines and the `submitEvidence` adapter is at `backends.ts:560` (ticket pins `:558`); `ls go.mod` at the repo root → absent (Plan step 6's `go test ./...` / `go vet ./...` run from root cannot work; from `apps/core` they are corpus-wide and contradict step 5's scoped suites, and the step omits the TS gate — no tsc/jest/eslint/gofmt); AC6's bare `go test -run` exits 0 when the filter matches nothing (test exists at `evidence_test.go:258`); AC2/AC3/AC4/AC5/AC7 are RED from absent deliverable (section 2a, not blockers — executable, non-vacuous); §Implementation details pins the Core mint wrapper exactly but leaves the gateway acquisition contract open (§6's "mint endpoint / file / env per §1") with no TTL/cache/refresh rule despite Risks naming token lifetime/rotation — the C+ sufficiency deficit. Lifecycle census passed (comment, header order, section set, single-outcome bars, README row 497 draft/P3, interleave rows coherent). AC7's promised re-pin ruling does not exist yet as a row; AC7 as written is satisfiable by a future implementation commit, so it is not a promotion blocker — the ruling lands with the fix pass. Numbered fix set: S1 re-pin AC1 to the SubmitEvidence site only (bar asserts the live `undefined` in `submitEvidence` is gone while the GET site remains, prose count updated); S2 rewrite Plan step 6 (scoped suites with `apps/core` cwd pinned: `go test ./internal/providerjourney/ ./internal/authz/ -coverprofile`, `go vet` on touched packages, `gofmt -l`, plus gateway scoped jest + `npx tsc --noEmit` + eslint); S3 make AC6 positively asserted (`grep -c '^--- PASS: TestSubmitEvidenceNoTokenAttachesNowhere'` `-eq 1`, mirroring AC4/AC5); S4 re-pin `backends.ts:558` → `:560` (or symbol anchor); S5 pin the gateway acquisition contract (acquisition source per §1 + cache/expiry rule: token cached until expiry minus margin, expired token fails closed, never a stale retry) so impl-detail sufficiency clears the B− floor; S6 record the AC7 re-pin ruling; S7 correct the Background's stale 293g "`open`, implementation landing" claim to `done`. | Both lanes' blocks and grades are as recorded; re-verified by execution before recording (Supervisor). AC1 as written is unsatisfiable without violating Scope/§3 (the GET route must keep `undefined`), so S1 is the load-bearing fix. | Promoting draft as-is (rejected: C+ is below the B− floor and AC1 cannot pass); weakening any bar (rejected: bars must go green through implementation, not edits that lower the bar); leaving the acquisition contract open to implementation (rejected: that is exactly the C+ insufficiency the grading grades). |

## Acceptance criteria

- [ ] **AC1 — the gateway's `SubmitEvidence` route no longer presents no identity.** Bar: `test "$(grep -c 'bearerToken: undefined' apps/gateway/src/provider-journey/provider-join-evidence.controller.ts)" -eq 0` → exit 0. (RED at HEAD: count is 2 — the import-comment mention plus the live `bearerToken: undefined` at `:46`.)
- [ ] **AC2 — the service identity is a named, configured seam in the gateway provider-journey module.** Bar: `test "$(grep -rc 'serviceIdentity' apps/gateway/src/provider-journey/ | awk -F: '{s+=$2} END {print s}')" -ge 1 && test "$(grep -rc 'process.env.*IDENTITY' apps/gateway/src/provider-journey/ | awk -F: '{s+=$2} END {print s}')" -ge 1` → exit 0. (RED at HEAD: both counts are 0.)
- [ ] **AC3 — the Core mint seam exists and inherits the landed signing discipline.** Bar: `test "$(grep -c 'func MintServiceIdentity' apps/core/internal/authz/mint.go)" -eq 1` → exit 0. (RED at HEAD: count is 0 — no gateway/service mint wrapper exists; only `MintCoreJWT`/`MintClaims`.)
- [ ] **AC4 — the service credential clears the authorize() provider leg (or the relaxation is ruled).** Bar: `test "$(cd apps/core && go test ./internal/providerjourney/ -run 'TestSubmitEvidenceServiceIdentityAuthorize' -v -count=1 2>&1 | grep -c '^--- PASS: TestSubmitEvidenceServiceIdentityAuthorize')" -eq 1` → exit 0. (RED at HEAD: test absent, count 0.)
- [ ] **AC5 — an identity mis-match fails closed without an oracle.** Bar: `test "$(cd apps/core && go test ./internal/providerjourney/ -run 'TestSubmitEvidenceServiceIdentityMismatchDenied' -v -count=1 2>&1 | grep -c '^--- PASS: TestSubmitEvidenceServiceIdentityMismatchDenied')" -eq 1` → exit 0. (RED at HEAD: test absent, count 0.)
- [ ] **AC6 — the no-token denial is unchanged (regression guard).** Bar: `cd apps/core && go test ./internal/providerjourney/ -run 'TestSubmitEvidenceNoTokenAttachesNowhere' -count=1` → exit 0. (GREEN at HEAD — verified this cut; guards the fail-closed default this ticket must not relax.)
- [ ] **AC7 — this ticket has at least one implementation landing commit.** Bar: `test "$(git log --grep='Refs: TKT-293j' --format='%H' -- apps/gateway/src/provider-journey/ apps/core/internal/authz/mint.go apps/core/internal/providerjourney/ | wc -l)" -ge 1` → exit 0. Scoped to implementation commits touching the presentation/mint/authorize paths only; documentation-only commits do not satisfy this bar (293d's AC9 pattern).

## AC waivers

| AC | Reason | Approver | Date |

## Verification

Commands run and their evidence (implementer pastes outputs at close; RED state at cut below):

```
grep -c 'bearerToken: undefined' apps/gateway/src/provider-journey/provider-join-evidence.controller.ts → 2 (RED, AC1)
grep -rc 'serviceIdentity' apps/gateway/src/provider-journey/ → 0 (RED, AC2)
grep -c 'func MintServiceIdentity' apps/core/internal/authz/mint.go → 0 (RED, AC3)
cd apps/core && go test ./internal/providerjourney/ -run 'TestSubmitEvidenceNoTokenAttachesNowhere' -count=1 → exit 0 (GREEN, AC6 regression guard)
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| _pending_ | _pending_ | _pending_ | _pending_ |

## Files touched (TKT-293j)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-293j-gateway-service-identity-presentation.md` | This ticket (draft) | _pending_ |
| `docs/tickets/README.md` | Index row adjacent to 293h | _pending_ |

## Risks / open questions

- **The biggest: the token minting needs the Core mint path.** If AuthService/Core has no usable gateway-mint seam at implementation time (the cut-time grep found only the user-JWT `MintCoreJWT`/`MintClaims`), `MintServiceIdentity` must be wired into an actual mint endpoint the gateway can call — if that cannot be done in this slice, the ticket picks the mTLS client-cert alternate (§Implementation details 1) and names its owner in the decision log. The presentation half must not ship a token acquisition that only works in tests.
- **The authorize-leg relaxation (option ii) is the security-sensitive half.** Relaxing `authorize()` for the service path must carry its own oracle analysis in the decision log; a silent relaxation is exactly the defect class 293d's generic-miss rule exists to prevent.
- **Token lifetime / rotation.** The gateway must not cache a service token past its expiry; expired-token presentation must fail closed, not retry with a stale credential.
- **293g dependency.** This ticket's AC4/AC5 tests assume 293g's interceptor acceptance shape (allowlist + JWT-claims attach); if 293g's final shape drifts, the tests re-pin against the landed interceptor, never by widening the exemption.
