<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-040: Unauthenticated provider intake — anonymous end-to-end, gateway-config-forced tenancy, pre-attach pending submission record, approval as sole producer of the membership row

- **Status:** draft
- **Tags:** security, backend, architecture — max 3, most-specific first
- **Date:** 2026-11-08
- **Linked ticket:** none — design-first; implementation follow-up tickets are named as ticket consequences below and are cut after acceptance
- **Author:** architect · **Reviewers:** security, backend-lead — the `security` tag routes the exposure and anonymity half to `security`, the `backend` tag routes the buildability half to `backend-lead`; the authoring agent may not be the sole reviewer of its own ADR (`docs/adr/README.md:9`)

## Purpose

The provider-journey evidence submission path — `POST /api/v1/providers/join/evidence` (web) → gateway → Core `SubmitEvidence` — exists today only behind an authenticated service-identity chain (TKT-293g/293j, both `done`), yet its contract is the **no-token solo self-join intake**: the applicant has no account, no provider row, and no identity the platform could check (`docs/tickets/TKT-293d-core-submit-evidence-rpc.md`, Goal: "a no-token solo self-join evidence bundle"). The landed chain authenticates a hop that is intended to be anonymous, and the handler it feeds still treats "no membership row" as `NOT_FOUND` — a miss shape that presumes a row which, for this path's primary caller, cannot exist before approval. This ADR settles the intake model before implementation follows it: who authenticates (nobody), where tenancy comes from (gateway config), what submission persists (a pending record, not a membership), and what approval alone may mint.

## Audience

- **architect:** owns this ADR — the anonymity ruling, the config-forced tenancy shape, the pending-record obligation, and the extension of ADR-038 backwards to the solo intake; author.
- **security:** reviews the `security` half — the anonymous exposure surface, the caller-spoofing guardrail on config-forced tenancy, the removed service-identity surface, and the absence-as-non-oracle rule.
- **backend-lead:** reviews the `backend` half — buildability of the pending-record persistence and its Go-first migration obligation, the handler/interceptor changes, the removal surface, and the response-shape rename.
- **product (PM):** owns the follow-up ticket cuts named under Ticket consequences; no ticket is cut by this ADR.

## Context

**The landed path authenticates end-to-end, and every hop exists.** The gateway controller mounts `POST providers/join/evidence` under `v1` (`apps/gateway/src/provider-journey/provider-join-evidence.controller.ts:48`) and acquires a Core service JWT via `ServiceIdentityProvider`, forwarding it as `bearerToken` on the `SubmitEvidence` call only (`:52-58`); the controller header states the contract this ADR changes — "Auth: the Core service identity (TKT-293j)… What changes is what the gateway PRESENTS downstream" (`:24-30`). The Core side accepts that identity through the service-identity exemption: `ServiceIdentityIssuers` is read from `CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS` (default `spiffe://mesh/gateway`) in `apps/core/internal/server/server.go:1271-1274`, and the interceptor exempts only `ProviderJourneyService_SubmitEvidence` (`apps/core/internal/server/jwt_tenant_interceptor.go:89-97,177-179`). The service credential carries tenancy, "the interceptor reuses the JWT-claims attach" (`docs/tickets/TKT-293j-gateway-service-identity-presentation.md:16,34`). Minting lives in the `authz` service-identity seam (`apps/core/internal/authz/mint.go`, `mint_service_identity_test.go`) with the Transit-signed, mesh-internal mint handler (`apps/core/internal/server/auth_grpc.go`).

**The handler it feeds presumes a row the solo caller cannot have.** `SubmitEvidence` (`apps/core/internal/providerjourney/evidence.go:48-136`) resolves tenancy from the interceptor's `TenantContext` (`:63-67` → generic `NOT_FOUND` "not found"), requires a provider-side role (`:73-82`), loads the verification row through the `Verification` seam keyed `(tenant, subject, role)` (`:110-114`), advances `policy.SubmitEvidence` → `policy.BeginReview` (`:118-135`), and returns `membership_id` (`:136`). Its status map (:48-53) already records the decisive fact: no row is `NOT_FOUND` (generic miss, no oracle). The `authorizeSubmitEvidence` variant (`:163-173`, TKT-293j §5 ruling (ii)) drops the `Subject.ResolveProviderBySubject` binding because "resolving the subject would deny every service call" — the applicant's binding does not exist yet — but tenancy and provider-side role still gate.

**The row-ordering defect is real.** Today the membership row (`tenant_{tid}.memberships`, the TKT-103e columns' home — `docs/tickets/TKT-103e-verification-columns.md:11-14`, `done`) is the record submission advances state on. But ADR-038 already rules that the membership/provider row is created by the **attach** at release, never before: D5 (attach creates the per-tenancy provider identity row), D6d (release decision at attach), and D6g (only the release decision writes `active`; the attach creates the row with a non-`active` status) (`docs/adr/ADR-038-vertical-policy-subject.md:122-124,192-199`). ADR-038 is cited here, never rewritten: this ADR extends its contract **backwards** to the solo intake, so the state submission needs before attach has a home that is not the membership row. No such persistence exists today: `grep -rn "EvidenceSubmission\|evidence_submission\|PendingSubmission" apps/core --include="*.go"` → zero hits, and no model under `apps/core/internal/models/` names a submission record.

**There is no caller identity to check, by construction.** The parent contract is auth **none** (`docs/tickets/TKT-293d-core-submit-evidence-rpc.md`, Background contract 16; `apps/web/src/lib/provider-journey/api.ts:411-415`, response `{membershipId: string}`). The applicant is anonymous: no bearer, no account, no provider row. Tenancy therefore cannot come from a token (there is none) and must not come from the caller (see Alternatives (ii)).

**Numbering.** ADR-040 is the next free number: `ls docs/adr/` shows no `ADR-040-*` file and `grep ADR-040 docs/adr/README.md` → zero hits; the latest ADR file is `ADR-039-client-journey-booking-slots-transport.md`. No sibling claims 040.

## Decision

**D1 — The evidence submission path is UNAUTHENTICATED END-TO-END on the `SubmitEvidence` leg.** The caller presents no identity (no bearer required, none verified); the gateway presents none to Core; Core checks none. The `SubmitEvidence` RPC is removed from the JWT tenant interceptor's enforced set and from the service-identity exemption path — the path stays publicized, not authenticated. This is scoped to `SubmitEvidence` only (D5); every other `ProviderJourneyService` RPC keeps its landed authenticated behavior.

_Reasoning:_ the contract is a no-token intake. Authenticating a hop the caller is definitionally unable to satisfy does not raise the bar — it re-imposes a credential the edge (gateway deployment) holds on the applicant's behalf, i.e. a service account standing in for an anonymous person. Per the user's ruling, the test is the caller's capability, not the hop's convenience: if the caller cannot present identity, the chain must not require it. Failure mode is fail-closed at the data layer instead: the pending record (D3) is not a grant, and approval (D4) is the only producer of the grant.

**D2 — Tenancy on the Core side is forced by the gateway's DEPLOYMENT CONFIG, never by a token and never caller-declared.** The gateway is configured with exactly one tenant id for this intake (deployment config, not request input), attaches it to the `SubmitEvidence` call as part of its own context, and Core reads tenancy from that forced context — the same way `TenantContext` reaches the handler today, minus the token that carried it. Two guardrails are load-bearing and fail-closed:

1. **The caller cannot choose or spoof the tenant.** No request field, header, body member, or URL segment may declare, override, or echo a tenant on this path; a request that attempts one is refused (fail-closed `INVALID_ARGUMENT`) or the field is ignored for tenancy purposes. The trust boundary is the **deployment/edge** — the gateway's config and the network path that delivers it — one step removed from the caller.
2. **The mesh channel is insecure mesh-internal by design.** The gateway→Core leg carries no mTLS/SPIFFE credentials (`apps/gateway/src/provider-journey/backends.ts:49-50`, recorded in TKT-293j's Background). This ADR does not change that posture: the forced-tenancy context is bound by deployment, not by transport authentication, and the exposure that follows from that choice is stated, not hidden (Consequences).

_Reasoning:_ without a token there is no authenticated tenancy source, and caller-declared tenancy is a tenant-isolation bypass (Alternatives (ii)). Deployment config is the source the gateway operator already controls for every other deployment-scoped knob (`PROVIDER_JOURNEY_SERVICE_*`'s neighbours in `provider-journey.module.ts`), so it is the narrowest source that is neither caller-reachable nor token-derived.

**D3 — Submission is PRE-ATTACH: it creates a PENDING SUBMISSION RECORD, not a membership row.** `SubmitEvidence` creates one row in a new tenant-scoped persistence entity — named here **`ProviderEvidenceSubmission`** (Go Bun model `models.ProviderEvidenceSubmission`, a `tenant_template` table registered in `TenantModels()`) — carrying the evidence-bundle outcome and the `policy.SubmitEvidence` → `policy.BeginReview`-equivalent state for the pre-release period. Obligations:

1. **Go-first migration chain** (`docs/architecture/migration-policy.md`): Bun model → `TenantModels()` registration → rendered `migrate diff` SQL → model + SQL in the same commit, plus the parity gate's migration-list entry (the `tenant_template` parity precedent, `apps/core/internal/provision/tenant_tables_test.go:214-235`); schema isolation is by `search_path` (the tenant handle), never RLS — the same isolation as `tenant_template.memberships` (`docs/adr/ADR-038-vertical-policy-subject.md:90`).
2. **No row for the record may exist without its tenant binding**: the tenant schema is the isolation; a record read outside its tenant handle surfaces nothing (never "everything").
3. Evidence **values** are validated and discarded, exactly as today (`evidence.go:3-10`, TKT-050a AC3's `evidence_ref` ban stands) — the pending record stores state and outcome, never values.

_Reasoning:_ pre-attach, there is no membership row to advance state on (D4), and no other row type in the tree carries submission state. The pending record is the only shape that lets submission persist something reviewable without minting the row approval must mint.

**D4 — Approval/release is the SOLE producer of the membership/provider row.** The `tenant_{tid}.memberships` row and the `tenant_{tid}.providers` row may not exist before the release decision (ADR-038 D5/D6d/D6g, cited). The pending record is consumed at approval: the release transaction reads the pending record and **creates** the membership/provider row (with a non-`active` status, per D6g's attach output rule) in the same transaction as the verification-state write — and only that transaction may write `active`. Until the pending record exists, its absence is the expected state, never an oracle (D6).

_Reasoning:_ this ADR extends ADR-038's attach contract backwards to the solo intake rather than restating it: ADR-038 says the row's existence is the verdict of approval; D4 says the solo submission that precedes approval therefore may not create it.

**D5 — Scoping discipline: the relaxation lives on ONE path.** Only `SubmitEvidence` becomes anonymous and config-forced (D1, D2). The other `ProviderJourneyService` RPCs (`ListAvailability`, `GetProviderSettings`, `PutProviderSettings`, the block/override CRUDs, `GetIntakeRequirements` — `proto/csprng/provider/v1/provider.proto:73-105`) keep their landed authenticated behavior, including the shared `authorize()` provider-row binding (`apps/core/internal/providerjourney/service.go:100-124`); no change to `authorize()` is authorized by this ADR. The mint handler's security posture (Transit-signed, mesh-internal) stays as a **general pattern**; this ADR removes the mint from this endpoint's path only, it does not deprecate the mint.

**D6 — "No row" stops being a miss for the pre-release state.** The 293d rule "no membership row → `NOT_FOUND`" is reversed into "no membership row is the expected pre-release state; absence is not an oracle". Post-release reads (the approval edge) keep the generic miss shape, byte-identical to the no-tenancy miss; the distinction this ADR introduces is load-bearing where it matters: a caller probing whether a provider row exists pre-release learns nothing, because the pending record's presence is submission evidence, not grant evidence, and the response's `membership_id` is renamed to the pending record's id (Consequences (b)).

## Alternatives rejected

- **(i) Service-JWT authenticating the gateway (293j as built)** — rejected per user ruling: it authenticates a hop that is intended anonymous; the gateway's service account stands in for a caller that cannot hold one, and the row-ordering defect (submission advancing state on a membership row that approval must create) is left in place.
- **(ii) Caller-declared tenancy** — rejected: tenant-isolation bypass. Any caller asserts any tenant; that is the exact class RLS exists to prevent, and no validation the caller passes through can close it because the caller is the attacker.
- **(iii) Membership row created at submission (post-enroll upsert)** — rejected: evidence submission would mint the row whose existence is the verdict of approval (user's ruling; ADR-038 D5/D6g). A row minted at submission collapses "applied" into "admitted".
- **(iv) Keep "no row → `NOT_FOUND`" and require a prior enrollment step** — rejected: the solo intake has no such step; it makes the OK path unreachable for the endpoint's primary caller, the anonymous applicant.

## Consequences

**What becomes true.** `SubmitEvidence` is callable by an anonymous applicant against the deployment-forced tenant; submission persists a pending record, never a membership; the membership/provider row is minted only by the release transaction; the generic `NOT_FOUND` miss survives only as the post-release probe shape.

**Cost and trust assumptions, stated.** The anonymous surface accepts unauthenticated submissions and must therefore be abused — throttled, validated, and rate-limited at the edge (not decided here). Tenancy is bound by deployment, not transport: a deployment that points the gateway at the wrong tenant misdirects every submission, and the mesh channel remains insecure mesh-internal. The pending record is not a grant; no read path may treat its presence as verification.

### Ticket consequences (named, not cut — the Supervisor/PM cuts them)

1. **TKT-293j is superseded whole.** Its `MintServiceIdentity` RPC, the gateway acquisition/cache (`ServiceIdentityProvider`, `provider-journey.module.ts`'s `PROVIDER_JOURNEY_SERVICE_*` env surface), and the Core issuer allowlist (`CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS`, `server.go:1274`) are replaced by anonymous + config-forced tenancy. The 293j code is removed or kept per the amendment's implementer decision; the mint handler itself stays as the general Transit-signed pattern (D5).
2. **TKT-293d's contract is reversed** — "no row → `NOT_FOUND`" becomes the D6 rule; response shape `membership_id` is renamed to the pending record id. This is a **named consequence for the 293e/gateway/web surface** (293e's `{membership_id}`, the web `api.ts:411-415` contract): flagged here, not implemented here.
3. **TKT-103e's verification columns stay** — they name state transitions on the eventual membership row at release; the pre-release state lives on the pending record, and the release transaction writes the 103e columns when it creates the membership row.
4. **TKT-293g's interceptor exemption is removed** for `SubmitEvidence` (the exemption and the service-identity attach it feeds); the `pjDeps` wiring of `Verification/Engine/OpenTenant` stays, re-keyed to the pending-record seams.
5. **The mint handler's removal from this endpoint is mechanical**: no implementation ticket may re-add a service-identity requirement on this RPC without a new ADR.

## Deferred

| Item | Owner | Blocks | Trigger to revisit |
| ---- | ----- | ------ | ------------------ |
| Anonymous-intake abuse controls (edge throttling/rate limits) | security | acceptance of the intake's exposure statement | when the intake's abuse profile is measured |
| Explicit config key name and CLI/config surface for the forced tenant id | backend-lead | the implementation tickets' gateway half | the first implementation ticket's cut |
| The pending record's exact column set beyond the D3 obligations | backend-lead (schema half) | the Go-first migration pair | the schema ticket's cut |
| Whether the 293j removal deletes the mint RPC or leaves it unused-but-landed | backend-lead | the removal diff's size | the removal ticket's cut |

## References

- [ADR-038](ADR-038-vertical-policy-subject.md) — D5 (attach creates the per-tenancy provider identity row), D6d (release at attach), D6g (release as only writer of `active`); accepted, cited, never rewritten
- [TKT-293d](docs/tickets/TKT-293d-core-submit-evidence-rpc.md) — the `SubmitEvidence` contract this ADR re-models (`done`)
- [TKT-293g](docs/tickets/TKT-293g-core-submit-evidence-pjdeps-wiring.md) — the interceptor exemption this ADR removes (`done`)
- [TKT-293j](docs/tickets/TKT-293j-gateway-service-identity-presentation.md) — the service-identity chain this ADR supersedes whole (`done`)
- [TKT-103e](docs/tickets/TKT-103e-verification-columns.md) — the six verification columns the release writes (`done`)
- [architecture/migration-policy.md](docs/architecture/migration-policy.md) — the Go-first chain D3 binds

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades the ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`, with **`B−` as the floor**. Each reviewer grades **its own domain's half** and names that half; the overall grade is the **lowest** half grade.

One row per criterion the reviewer graded. **A bare letter with no finding is not a grade** — the third column is the evidence that sets it, and the reviewer audits its own grade.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context | <A+..F> | <the tree-state reason that is cited, or the one that is re-derived> |
| B — Goal | <A+..F> | <how the decision is stated, or what is implicit> |
| C — Substance | <A+..F> | <the rule that is unreachable or inexpressible, or why none is> |
| D — Alternatives | <A+..F> | <the rejection with no reason, or why each has one> |
| E — Deferred | <A+..F> | <the open item with no owner or trigger, or why each has one> |
| F — Exposure | <A+..F> | <the rule that fails open, or why each fails closed> |

**Halves and the overall grade:** security — <half> — <grade>; backend-lead — <half> — <grade>. **Overall: <grade>** (the lowest half grade; the floor is `B−`).

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-08 | architect (author) | Draft cut submitted | — |
| 2026-11-08 | backend-lead | REQUEST-CHANGES — buildability half, grade C (house floor B−) | EXPRESS ×2, REACH ×1, MECHANIC ×1, PROPAGATE ×1 — A: B — every tree-state claim cited file:line and re-verified at HEAD (controller `apps/gateway/src/provider-journey/provider-join-evidence.controller.ts:48,52-58`, interceptor `jwt_tenant_interceptor.go:89-97,177-179`, `server.go:1271-1274`, ADR-038 `accepted` header + D5/D6d/D6g at `:122,192,198`, 293d/293g/293j `Status: done`, zero-hit `EvidenceSubmission` grep under `apps/core`, parity list `tenant_tables_test.go:214-235` carrying `000043_membership_verification_columns`) except one anchor that does not resolve: `apps/web/src/lib/provider-journey/api.ts:411-415` holds `IntakeResponse` and `grep -n membership api.ts` = zero hits — MECHANIC (wrong anchor, premise independently verified via `TKT-293d` Goal + controller header). B: A — D1–D6 state shape, invariant, and boundary so done-ness is knowable. C: C — three rules lack a specified seam/carrier. R1 EXPRESS: D2 names no Core attach for the forced tenant — no metadata key on `metadataForProviderJourney` (`apps/gateway/src/provider-journey/backends.ts:94-114`), no Core reader/attacher beside the JWT-claims attach (`jwt_tenant_interceptor.go:271-272`, `authz/context.go:74`), and no `TenantContext` construction (`context.go:17-36` requires `UserID`+`Roles`) while the handler gates on a provider-side role and keys `LoadVerification` on `(tenant, subject, role)` (`evidence.go:73-82`, `service.go:71-74`) — an implementer must invent the anonymous subject. Fix: specify the metadata key, the Core attach point, and the exact `TenantContext` field values (and the handler role-gate change) in D2. R2 REACH: D4's release transaction has no carrier — no approval/release handler is named in the tree, and `VerificationWriter` (`service.go:71-74`) only loads/saves the membership row; ADR-038 itself defers the attach mechanism. Fix: name the release-transaction file/seam or defer D4's mechanism with owner + trigger as ADR-038 does for the attach. R3 PROPAGATE: consequence 2's rename ripple omits the proto field (`proto/csprng/provider/v1/provider.proto:255`) and the 293f web transport that converts `membership_id` → `membershipId`; consequence 4 says `pjDeps` is re-keyed without naming the new `Deps` field/writer. Fix: add both to the consequence lists. R4 MECHANIC: correct the `api.ts:411-415` anchor to `proto/.../provider.proto:255` + `dto.ts:176` + `backends.ts:574`. D: A — all four rejections argued, including caller-declared tenancy (isolation bypass) and submission-time mint (collapses applied into admitted, ADR-038 D5/D6g). E: A — every Deferred row carries owner, Blocks, and Trigger (verified against the table). F: B (buildability half) — fail-closed mechanics are stated (nil-dep `UNAVAILABLE`, empty enforced-set refusal at `jwt_tenant_interceptor.go` constructor, pending record not a grant) but the D2 construction gap leaves one failure mode implementation-defined, so not A. No contradiction with ADR-038 D5/D6d/D6g (cited, never rewritten; D4's non-`active` attach output matches D6g) or with 293g's landed refusal mechanics at the seam being removed. Lowest half (this half) = C, below the B− floor. |
| 2026-11-08 | security | ACCEPT — security half, grade B (house floor B−) | DESIGN ×2, MECHANIC ×1 — non-blocking; per-criterion evidence in docs/sessions/2026-11-08.md ## 2026-11-08T20:22:57+08:00. MECHANIC ×1: Context's `apps/web/src/lib/provider-journey/api.ts:411-415` anchor for `{membershipId: string}` does not resolve — those lines hold `IntakeResponse` (`vertical/requirements/missing/attached`) and `grep -n membershipId apps/web/src/lib/provider-journey/api.ts` returns zero hits; the underlying no-token contract is verified independently (TKT-293d Goal `docs/tickets/TKT-293d-core-submit-evidence-rpc.md:18`, controller header `provider-join-evidence.controller.ts:24-30`), so this is a wrong anchor, not a wrong premise — correct the anchor in a follow-up pass. DESIGN ×1: D2's caller-spoof guardrail is stated as a disjunction ("is refused (fail-closed `INVALID_ARGUMENT`) **or** the field is ignored for tenancy purposes") — both disjuncts are tenancy-safe, but no single failure mode is pinned, so an implementer picks the behavior; pin one in the implementation ticket. DESIGN ×1: D6 does not state the duplicate/second-submission behavior (new pending row vs idempotent return vs conflict) or how the pending record is keyed without caller identity — a second submission's observable response must not leak the first submission's existence; the implementation ticket must name the keying and the duplicate response shape. Overall grade is the lowest half grade; the backend-lead (buildability) half is the other reviewer's and is not graded here. |

Append one row per review round. `Status: reviewed` requires an ACCEPT row here.

## Decision log (append-only)

Record each material decision as a new dated row; never rewrite, reorder, or delete an existing row — supersede with a new row naming what it replaces.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-08 | Cut ADR-040 (not an amendment): the question is a new model (anonymous intake + pending record), not a correction to an accepted text — the template's reviewer loop and the user-only acceptance gate require an ADR before the follow-up tickets implement it. | The user required the model recorded with alternatives considered; ADR-038 is accepted and byte-frozen, so extending it backwards needs its own ADR citing it, not editing it. | Re-deciding inside ADR-038 — rejected: it would rewrite an accepted ADR. |
| 2026-11-08 | Number 040; sibling-claims check: no `ADR-040-*` file exists in `docs/adr/` and `grep ADR-040 docs/adr/README.md` → zero hits; the latest ADR file is ADR-039. | Next free number, no reservation to honor; taking a claimed number would force another lane to renumber (the ADR-034→035 precedent). | — |
| 2026-11-08 | D1 anonymous end-to-end, D2 gateway-config-forced tenancy, D3 pending submission record, D4 approval as sole producer of the membership row, D5 SubmitEvidence-only scoping, D6 absence-is-not-an-oracle. | The user's rulings, encoded as numbered decisions D1–D6, with the guardrails the rulings require stated in the Decision (config-forced tenancy cannot be caller-chosen; trust boundary is the deployment/edge; mesh channel insecure mesh-internal by design). | Alternatives (i)–(iv) in the Alternatives section. |
| 2026-11-08 | Corrections to the brief's premises, recorded rather than silently carried: (1) ADR-038's status at HEAD is `accepted` (`ADR-038-vertical-policy-subject.md:5`, revision round 15, accepted by the user 2026-11-01) — 293d's header line calling it "reviewed (round 14, grade B) — NOT accepted" is stale relative to the file's own header and is not evidence either way; the accepted status stands on the ADR file. (2) 293d/293g/293j are all `Status: done` at HEAD, confirmed against each ticket header. (3) The §5 option-(ii) scoping discipline is TKT-293j §5 ruling (ii) (`TKT-293j:117`, also cited at `evidence.go:65-70`) — the relaxation for `authorizeSubmitEvidence` scoped to `SubmitEvidence` only — and D5 mirrors it. (4) No pending-submission schema exists today: the zero-hit grep in Context is the measured claim. | The audit discipline: a brief claim the tree contradicts is corrected in the Decision log with reasoning, never inherited silently. | — |
