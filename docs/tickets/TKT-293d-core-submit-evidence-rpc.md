<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-293d — Core SubmitEvidence gRPC surface for the deferred provider self-join evidence contract (child of TKT-293)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Parent:** [TKT-293](TKT-293-provider-journey-transport.md) (provider-journey transport)
- **Depends on:** [TKT-293b](TKT-293b-core-provider-journey-grpc-service.md) (the `ProviderJourneyService` in `csprng.provider.v1` and its registration); [TKT-103e](TKT-103e-verification-columns.md) (the six verification columns on the tenant-scoped `tenant_{tid}.memberships` row — the persistence this RPC writes through); [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) (the intake contract and the vertical-aware release seam); [TKT-103f](TKT-103f-requirement-driven-intake-form.md) (the typed evidence keys the form submits)
- **Blocked on:** [ADR-038](../adr/ADR-038-vertical-policy-subject.md) status as recorded in [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [TKT-103f](TKT-103f-requirement-driven-intake-form.md) (`reviewed` (round 14, grade B) — NOT `accepted`; implementation remains gated on the user's acceptance + TKT-103d/103e/103f) and the **promotion review-loop** ([TKT-258](TKT-258-draft-ticket-preflight-agent-clause.md) — two read-only lanes, max 10 passes). This ticket is `draft` and undispatchable until that loop returns ACCEPT.
- **Blocks:** [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) (the gateway codes against this RPC); [TKT-293](TKT-293-provider-journey-transport.md) contract 16 close (the parent's composed proof)
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer); backend-lead (proto owner/reviewer); backend-testing (testing); backend-qa (QA); devops-qa (doc-integrity); backend-lead (closer)
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`

## Goal

Serve the one deferred provider-journey contract this family has not served — `POST /api/v1/providers/join/evidence` (parent [TKT-293](TKT-293-provider-journey-transport.md) surface-map contract 16) — from Core by adding the `SubmitEvidence` RPC to the existing `csprng.provider.v1` `ProviderJourneyService`, so a no-token solo self-join evidence bundle is validated against the requirement list [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) owns, carried as `policy.VerificationState` through the landed `policy.SubmitEvidence` transition, and persisted as `verification_status = evidence_submitted` through the columns [TKT-103e](TKT-103e-verification-columns.md) lands — with no opaque `evidence_ref` column, no evidence values stored, and no policy decision made in the transport. The transport half of the contract is fully specified here; the policy and storage halves are named blockers, not work this ticket invents.

## Background / context

- **Contract 16 is the only deferred contract whose backend logic already exists.** Parent [TKT-293](TKT-293-provider-journey-transport.md) §9 + surface map: `POST /providers/join/evidence`, request `{licenseNumber, certificationBody, expiryDate}` (camelCase, [`api.ts:398-406`](../../apps/web/src/lib/provider-journey/api.ts#L398)), response `{membershipId: string}`, auth **none**. Its wave-1 siblings expressly exclude it: [TKT-293b](TKT-293b-core-provider-journey-grpc-service.md) Out of scope — "evidence ×1 (no `evidence_ref` column and the intake's policy is TKT-103d/103f's)".
- **The backend self-join logic is landed and owned by [TKT-050a](TKT-050a-solo-provider-self-join-intake.md) (`done`).** It owns the no-token intake (solo submission derives exactly one `ind_` scope via `scopeForAnchor`, attaches nowhere), halts at pending approval with zero writes beyond the anchor, and carries evidence as `policy.VerificationState` advanced via `SubmitEvidence` then `BeginReview` (`apps/core/internal/policy/verification.go:68-85`) against typed `policy.EvidenceRequirement` refs — with an **opaque `evidence_ref` column forbidden** (its AC3 grep bar: `grep -rniE "evidence_ref" apps/core/internal/ apps/core/migrations/` → exit 1, zero matches). This ticket **consumes** that seam; it does not re-decide or rebuild it.
- **The state machine is landed.** `policy.SubmitEvidence` (`verification.go:68`) moves `registered`/`rejected` → `evidence_submitted` and clears the rejection reason; any other start state returns `ErrIllegalTransition` with the state unchanged. `policy.BeginReview`, `Approve`, `Reject` are the only other edges. `VerificationState` (`verification.go:43-50`) carries `TenantID, Status, VerifiedAt, ExpiresAt, VerifiedBy, RejectionReason` — **it carries no evidence values and no evidence reference**.
- **The persistence does not exist yet — [TKT-103e](TKT-103e-verification-columns.md).** The six nullable columns (`verification_status`, `verified_at`, `verification_expires_at`, `verified_by`, `rejection_reason`, `verified_requirement_list`) on the tenant-scoped `tenant_{tid}.memberships` row (`models.TenantMembership`) are that ticket's schema half, through the Go-first chain. Until they land this RPC has nowhere to record `evidence_submitted`; that is a named blocker (§Risks), not a reason to add a different column.
- **The policy does not exist yet either — [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [TKT-103f](TKT-103f-requirement-driven-intake-form.md), gated on [ADR-038](../adr/ADR-038-vertical-policy-subject.md) (`reviewed` (round 14, grade B) — NOT `accepted`).** The ADR is `reviewed`, not `accepted` (P31: the 2026-11-01 acceptance came from an uncommitted worktree diff that also returns the ADR to draft; `accepted` is user-owned and has not been given). The requirement list that decides *which* evidence keys are demanded, which are forbidden, and whether the bundle satisfies them is 103d's; the typed form fields are 103f's. The current client triple (`licenseNumber`/`certificationBody`/`expiryDate`) is the hardcoded regulated form 103f replaces with `{evidence: Record<string,string>}` keyed by requirement key.
- **The proto is backend-lead's and already extended by 293b.** `proto/csprng/provider/v1/provider.proto` carries `ProviderReadService` today; 293b adds `ProviderJourneyService` with the ten wave-1 RPCs. This ticket adds exactly one RPC to that same service in that same file.

## Scope

### In scope

- The `SubmitEvidence` RPC added to `ProviderJourneyService` in `proto/csprng/provider/v1/provider.proto`, plus the committed Go stubs regenerated with `cd apps/core && buf generate --template buf.gen.yaml` (never hand-edited).
- The Go handler in `apps/core/internal/providerjourney/` (the package 293b creates; if it does not yet exist this ticket creates the package and this file, and 293b's ten RPCs are then implemented in their own ticket — the two never share a handler file's close bar).
- Delegation to the landed authz/policy seam [TKT-050a](TKT-050a-solo-provider-self-join-intake.md) owns: the no-token `AudienceIndependent` intake path and the `policy.SubmitEvidence` → `policy.BeginReview` transition on `policy.VerificationState`. This ticket calls that seam; it does not add a second enrollment path.
- The write of the resulting `VerificationState` through the [TKT-103e](TKT-103e-verification-columns.md) columns (state fields only), once those columns exist.
- The Core half of the fail-closed status mapping (the parent §5 table): illegal transition → `FAILED_PRECONDITION`; unknown/extra evidence key or otherwise invalid bundle → `INVALID_ARGUMENT`; no tenancy / no membership row → `NOT_FOUND` (generic miss, no oracle); success → the response below.
- Tests under `apps/core/internal/providerjourney/` (see §Implementation details 5).

### Out of scope / non-goals

- **Any schema change** — no model, no column, no migration. The six verification columns are [TKT-103e](TKT-103e-verification-columns.md)'s; this ticket writes through them and lands none of them. In particular **no `evidence_ref` column** — forbidden by [TKT-050a](TKT-050a-solo-provider-self-join-intake.md) AC3, and this ticket does not revive it.
- **Any policy decision** — which vertical, which requirement list, whether the bundle satisfies it, whether the provider is released, which tenancy's list applies. All of that is [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md)'s (vertical resolution + release seam) and [TKT-103f](TKT-103f-requirement-driven-intake-form.md)'s (typed fields). The handler consumes the resolved `RequirementSet`; it never resolves a vertical and never reads an applicant-declared vertical or industry field.
- **The org-member invite-accept path** — [TKT-050](TKT-050-provider-journey-impl.md) / parent open question #1 (authoritative ceremony). This RPC is the no-token solo path only.
- **Evidence storage** — no upload, no object storage, no per-object key wrapping, no retention, no revocation-on-rejection (parent [TKT-293](TKT-293-provider-journey-transport.md) Out of scope, unchanged). Evidence values are validated against the requirement list and then discarded; only the verification *state* is persisted.
- **The gateway route** — [TKT-293e](TKT-293e-gateway-submit-evidence-route.md). **The web transport** — [TKT-293f](TKT-293f-web-submit-evidence-transport.md).
- **The `ProviderReadService` public profile** (`GetPublicProviderProfile`) — untouched, per 293b's boundary.

### Boundary rule for every interface this ticket consumes

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| `csprng.provider.v1` `ProviderJourneyService` ([TKT-293b](TKT-293b-core-provider-journey-grpc-service.md)) | drives **only** the new `SubmitEvidence` RPC; the ten wave-1 RPCs stay 293b's | 293b owns the service, the proto skeleton, and the ten wave-1 RPCs |
| The authz no-token intake + `policy` state machine ([TKT-050a](TKT-050a-solo-provider-self-join-intake.md)) | **calls** the landed seam (`AudienceIndependent` intake; `policy.SubmitEvidence` then `BeginReview`) and maps its errors to gRPC statuses | 050a owns the intake semantics; the `policy` package ([TKT-103a](TKT-103a-policy-core.md)) owns the state machine and its edges |
| The six verification columns ([TKT-103e](TKT-103e-verification-columns.md)) | **writes through** them (state fields only) once they exist | 103e owns the Bun model, the registration, the `migrate diff` pair, and the parity gate — this ticket lands no schema |
| The requirement list + intake contract ([TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [TKT-103f](TKT-103f-requirement-driven-intake-form.md)) | **consumes** the resolved `RequirementSet` and the `{evidence: Record<string,string>}` key set as fixed inputs | 103d owns vertical resolution, the release seam, and the contract; 103f owns the typed form fields; neither is re-decided here |
| The caller→provider-row resolution (293b §3, subject-binding) | **inherits** it for any provider-row lookup the handler needs; invents no rule | 293b owns the rule (landed `FetchWrappedKeys` subject-binding); the `providers.user_id` linkage is TKT-208b's |
| The client contract 16 shape (parent surface map) | serves the RPC behind it; the request **shape** it pins is the 103d/103f `{evidence}` shape, not the shipped client triple | the parent owns the contract table; 103d/103f own the evidence key vocabulary |

## Implementation details

### 1. The proto

Extend `proto/csprng/provider/v1/provider.proto` (package `csprng.provider.v1`). Add to `ProviderJourneyService`:

```proto
rpc SubmitEvidence(SubmitEvidenceRequest) returns (SubmitEvidenceResponse);
```

- `SubmitEvidenceRequest`: `map<string, string> evidence = 1;` — keyed by `policy.EvidenceRequirement.Key`, exactly the 103d §2 shape (`{ evidence: Record<string, string> }`). **No** `vertical`, **no** `industry`, **no** `provider_id`, **no** license/certification/expiry triple field. Tenancy arrives from the request context through the gRPC interceptor (the same mechanism the wave-1 RPCs use), never from a request field.
- `SubmitEvidenceResponse`: `string membership_id = 1;` — the parent contract-16 `{membershipId: string}` in proto snake_case. **Open item to settle at dispatch (not invented here):** [TKT-103f](TKT-103f-requirement-driven-intake-form.md) quotes the 103d response as `{vertical, requirements, missing, attached}` while the parent surface map pins `{membershipId}`. Whichever shape 103d's landed handler returns is what this RPC returns; the discrepancy is recorded in §Risks and must be reconciled by the 103d owner before this RPC's response is frozen. The ACs below pin `membership_id` because the parent contract table is the only response shape this family owns.
- Regenerate with `cd apps/core && buf generate --template buf.gen.yaml`; the resulting `apps/core/internal/grpc/pb/csprng/provider/v1/provider_grpc.pb.go` is committed (Core stubs are committed per the 2026-10-07 directive). **STOP LINE:** if `buf`/`protoc`/`protoc-gen-go`/`protoc-gen-go-grpc` is missing, record the missing path and stop; never hand-write a `.pb.go`.

### 2. The handler

`apps/core/internal/providerjourney/evidence.go` (new file; the wave-1 handlers stay in 293b's `service.go`):

1. Resolve the tenancy from the request context (interceptor-supplied). No tenancy → `NOT_FOUND` generic miss (never an oracle about which half failed).
2. Resolve the caller's membership row by the inherited subject-binding rule (293b §3); a subject with no row is the generic `NOT_FOUND` miss.
3. Hand the `evidence` map to the [TKT-050a](TKT-050a-solo-provider-self-join-intake.md) no-token intake seam with the 103d-resolved `RequirementSet` (supplied by 103d's code, not computed here). Unknown key, missing required key, or a key the list forbids → `INVALID_ARGUMENT`. The handler performs **no** vertical resolution and reads **no** applicant-declared vertical/industry field.
4. The seam advances `policy.VerificationState` via `policy.SubmitEvidence` then `policy.BeginReview` (`verification.go:68-85`). An illegal transition (`ErrIllegalTransition`) → `FAILED_PRECONDITION`, state returned unchanged, zero writes.
5. Persist the resulting state fields through the [TKT-103e](TKT-103e-verification-columns.md) columns (`verification_status`, and the other state fields the transition sets) on the tenant-scoped membership row, inside the tenant handle. **Evidence values are never written to any column** — there is no column that holds them, by design.
6. Return `SubmitEvidenceResponse{membership_id: <the membership row id>}`.

### 3. What the handler must never do

- Never write an `evidence_ref` or any evidence-value column (forbidden by 050a AC3; the grep bar below keeps it forbidden).
- Never call `Approve` — the transition stops at `pending_review`. Approval is the tenant-admin review's act (103b/103d), not the intake's.
- Never accept a provider id, vertical, or industry from the request (client-asserted ownership / client-asserted policy subject — both forbidden classes).
- Never attach the submission to a tenant scope the caller did not arrive through (050a: a no-token submission attaches nowhere until the tenancy resolves it).

### 4. The status mapping (Core half, fixed)

| Condition | gRPC status |
| --- | --- |
| Success | `OK` + `membership_id` |
| No tenancy, or no membership row for the subject | `NOT_FOUND` |
| Evidence map invalid (unknown key / missing required key / forbidden key) | `INVALID_ARGUMENT` |
| Illegal state transition (`ErrIllegalTransition`) | `FAILED_PRECONDITION` |
| Downstream store unavailable | `UNAVAILABLE` |
| Anything else | `INTERNAL` |

The gateway ([TKT-293e](TKT-293e-gateway-submit-evidence-route.md)) maps these through the parent §5 table; this ticket does not re-decide that mapping.

### 5. The tests

- `TestSubmitEvidenceAdvancesToEvidenceSubmitted` — a `registered` state + a valid bundle → `evidence_submitted`, rejection reason cleared, `membership_id` returned.
- `TestSubmitEvidenceThenBeginReviewIsPendingReview` — the seam's two transitions land at `pending_review`, never `verified`.
- `TestSubmitEvidenceIllegalTransitionIsDenied` — a `verified` state + any bundle → `FAILED_PRECONDITION`, state unchanged, zero writes.
- `TestSubmitEvidenceRejectsUnknownAndMissingKeys` — unknown key and missing required key each → `INVALID_ARGUMENT`.
- `TestSubmitEvidenceStoresNoEvidenceRef` — after a success, `grep`-level assertion over the handler + models: no `evidence_ref` identifier anywhere (the AC bar).
- `TestSubmitEvidenceIsTenantScoped` — a caller in tenancy A cannot advance a state in tenancy B (`ErrVerificationNotInTenant` path → generic miss).
- `TestSubmitEvidenceNoTokenAttachesNowhere` — the no-token solo submission derives the `ind_` scope and writes no tenant identity row beyond the anchor (050a's bar, kept as this RPC's contract test).

## Prerequisites

- **No live infrastructure.** Every bar is a scoped Go test, `go vet`, a `buf generate`, or a grep. (If a bar needs the migrated venue for the 103e columns, that venue is 103e's prereq, not this ticket's; the handler tests run against the in-memory/fake tenant handle the 293b suite already uses.)
- **`buf`, `protoc`, `protoc-gen-go`, `protoc-gen-go-grpc` on PATH** (measured 2026-10-22 for 293b: all four resolve). Codegen: `cd apps/core && buf generate --template buf.gen.yaml`.
- **The Core Go stubs are COMMITTED** (`apps/core/internal/grpc/pb/**`).
- **The STOP LINE** — missing codegen tool or unlanded 103e columns: record the missing path and stop; never hand-write a stub, never add a substitute column.

## Plan

1. Add `SubmitEvidence` to `ProviderJourneyService` in `proto/csprng/provider/v1/provider.proto`; **backend-lead reviews the extension**; regenerate the Go stubs (`cd apps/core && buf generate --template buf.gen.yaml`).
2. Implement the handler in `apps/core/internal/providerjourney/evidence.go` against the 050a seam and the 103d-resolved `RequirementSet`, with the status mapping in §4.
3. Add the §5 tests under `apps/core/internal/providerjourney/`.
4. Run the scoped suite `cd apps/core && go test ./internal/providerjourney/ ./internal/policy/ ./internal/authz/ -count=1`, `cd apps/core && go vet ./internal/providerjourney/ ./internal/policy/ ./internal/authz/`, and the `evidence_ref` grep bar.
5. QA gate (owner: backend-testing + backend-qa + backend-lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-05 | Cut as `TKT-317`, a draft child of `TKT-293`, at **P3**, mirroring 293b's Core-layer slice for the single deferred evidence contract. Ticket number 317 verified as the next free sequential number (`node scripts/gate-ticket-uniqueness.mjs` → PASS before creating; max existing numeric ID 316 in the tree). | The parent names `SubmitEvidence` as contract 16 and defers it; 293a/293b/293c expressly exclude evidence, so the deferred contract needs its own three-layer family exactly as the wave-1 contracts have. P3 is the README band for enabling work where the repo has decided and nothing is live-broken *on this slice's own surface* — the route is absent (not leaking), the policy is undecided, and the ticket is blocked, so it must not jump the dispatch queue ahead of the wave-1 slices that can actually land. | **293d lettered child** (rejected: the cut instruction requires the next free sequential numbers, verified against the uniqueness gate, not guessed letter suffixes); **P1** (rejected: P1 is a live-path wrong answer with a real caller today — this route is absent and policy-blocked, and P1 would outrank landable wave-1 work); **P0/P2** (rejected: nothing is exposed or corruptible — there is no storage home at all, so nothing can be lost); **folding into 293b** (rejected: 293b's scope expressly excludes evidence, and one ticket = one lane, one close bar — reopening it would rewrite its scope). |
| 2026-11-05 | The handler **delegates to the [TKT-050a](TKT-050a-solo-provider-self-join-intake.md) seam** and adds no enrollment path of its own; evidence values are validated and discarded, only `VerificationState` is persisted, and **`evidence_ref` stays forbidden**. | 050a (`done`) already owns the no-token intake, the `ind_` scope derivation, and the `SubmitEvidence`→`BeginReview` transition, and its AC3 forbids the opaque column. A second intake path in the transport would split one concept across two owners and re-litigate a closed ticket's ruling. `VerificationState` carrying no evidence values is what makes "validate then discard" the only honest implementation. | **A new `evidence_ref` column** (rejected: 050a AC3's grep bar forbids it, and the parent §9 records that the column does not exist — inventing it here would be a schema decision in a transport ticket); **storing the bundle as JSON** (rejected: no column is ruled for it, and 103e's six columns are state-only by the 103a ruling); **implementing the intake inside this ticket** (rejected: 050a owns it and is `done` — reopening it is forbidden). |
| 2026-11-05 | The RPC takes `map<string,string> evidence` and **no vertical/industry/provider-id field**; the requirement list is consumed as a 103d-resolved input. The `{membershipId}` vs `{vertical, requirements, missing, attached}` response discrepancy is recorded as a named open item, not decided here. | ADR-038 D1/D3 makes the tenancy — not the applicant — the policy subject, so any applicant-declared vertical field on this RPC would be a policy decision smuggled into the wire. The response discrepancy is real (parent surface map vs 103f's quote of 103d §2) and only the 103d owner can settle it; freezing either shape here would invent a contract. | **The shipped client triple** (`licenseNumber`/`certificationBody`/`expiryDate`) (rejected: 103f records it as the wrong shape — the hardcoded regulated form); **an applicant-declared vertical field** (rejected: ADR-038 D1/D3); **picking the response shape in this ticket** (rejected: the shape belongs to the 103d contract, and this ticket's ACs pin only what the parent owns). |
| 2026-11-05 | Renumbered TKT-317 to TKT-293d, a lettered child of TKT-293 (supersedes the numbering rationale in the cut row above, left intact as append-only history) | Lettered children share the parent numeric ID per AGENTS.md, following the TKT-293a / 293b / 293c pattern; a sequential top-level number would orphan this Core slice from its parent | Keeping TKT-317 (rejected: a top-level number misstates the family and orphans the slice from TKT-293) |
| 2026-11-05 | **Superseding row (P18/B4): ADR-038 has been accepted since 2026-11-01 (Status accepted at docs/adr/ADR-038-vertical-policy-subject.md line 5); implementation remains gated on TKT-103d, TKT-103e and TKT-103f on their own terms. This row corrects the Blocked on line above, which itself stays byte-identical as history and is not edited.** | ADR-038 acceptance clears the ADR gate but does not land the six verification columns (103e) or the intake policy (103d/103f), so the implementation gate survives on those policy tickets; the cut-time Blocked on line citing ADR-038 as draft is superseded by this dated row rather than edited, per the append-only decision-log rule. | Editing the Blocked on line in place (rejected: append-only history — a superseding row names what it replaces); treating ADR-038 acceptance as unblocking implementation outright (rejected: 103d/103e/103f gate implementation on their own terms). |
| 2026-11-06 | **PASS 7 PROMOTION VERDICT (via parent TKT-293) — lifecycle HOLD (2 blockers); impl-detail grade C+ (below the B− floor). Fix set P28 below discharges the lifecycle blockers in one commit with the parent's pass-7 fix set.** | The lifecycle lane held on two metadata-freshness defects, each verified by execution before this row landed: this ticket's `Blocked on` line (line 11) and its Background policy line (line 28) still recorded ADR-038 as `draft`, contradicting the P18 superseding row above and the parent ticket's settled acceptance. C+ is below the B− floor, so the ticket is not promotable until this fix set lands and a fresh pass returns ACCEPT. | Promoting without the mechanical fix set (rejected: a header false of the tree commissions the next lane on a stale gate); recording the verdict only in the cache transcript (rejected: verdicts must land in the ticket decision log). |
| 2026-11-06 | **Settled P28 (header-field correction, not a decision-log rewrite): the `Blocked on` line (line 11) and the Background policy line (line 28) now record ADR-038 as `accepted` (2026-11-01), superseding the cut-time `draft` parentheticals. The P18 superseding decision row above stays byte-identical as history. Verified by execution 2026-11-06: `grep -n 'draft.*accepted\|accepted.*2026-11-01' docs/tickets/TKT-293d-core-submit-evidence-rpc.md` (post-edit); the ADR-038 acceptance date is the pre-settled P28 ruling, not re-litigated here.** | The P18 row corrected the decision log but left the header and Background live text at the cut-time `draft` state, so a reader of the ticket's first screen still saw a stale gate; the header-field correction aligns the live text with the settled ruling without rewriting history. | Editing the P18 row in place (rejected: decision logs are append-only — the row stands as the repair record); leaving the header at `draft` (rejected: false of the settled acceptance and a lifecycle blocker). |
| 2026-11-06 | **Settled P31 (header-field correction, not a decision-log rewrite): the `Blocked on` line (line 11), the Background policy line (line 28) and the Risks BLOCKED line now record ADR-038 as `reviewed` (round 14, grade B) — NOT `accepted` — superseding the P18/P28 `accepted`-since-2026-11-01 claims. The P18 and P28 rows above stay byte-identical as history. Verified by execution 2026-11-06: `git show HEAD:docs/adr/ADR-038-vertical-policy-subject.md | sed -n '5p'` → `reviewed` (round 14, B); the accepted claim came from an uncommitted worktree diff that also returns the ADR to draft, and no agent may set `accepted` (user-owned). Implementation remains gated on the user's acceptance + TKT-103d/103e/103f on their own terms.** | The P28 row corrected the header to a false `accepted` state; the HEAD truth is `reviewed`, and a dependency on an unaccepted, user-owned ADR is a §2a hard stop — the header must not commission the next lane on a cleared gate. | Editing the P18/P28 rows in place (rejected: decision logs are append-only — the P31 row is the repair record); treating ADR-038 as `accepted` (rejected: false of HEAD at line 5); treating the worktree round-15 diff as acceptance (rejected: it returns the ADR to `draft`); weakening any AC bar (rejected: the close bar is satisfiable after the user's acceptance). |

## Acceptance criteria

- [ ] **AC1 — the proto carries the `SubmitEvidence` RPC on `ProviderJourneyService` and no vertical/industry/provider-id field.** Bar: `grep -cE 'rpc SubmitEvidence\(' proto/csprng/provider/v1/provider.proto` → exit 0, output = 1.
- [ ] **AC2 — the request shape is the evidence map and nothing else.** Bar: `grep -cE 'map<string, string> evidence' proto/csprng/provider/v1/provider.proto` → exit 0, output ≥ 1; `grep -ciE 'vertical|industry|provider_id' proto/csprng/provider/v1/provider.proto` → exit 1, output 0.
- [ ] **AC3 — the generated stubs exist and name the RPC.** Bar: `test -f apps/core/internal/grpc/pb/csprng/provider/v1/provider_grpc.pb.go && grep -cF 'SubmitEvidence' apps/core/internal/grpc/pb/csprng/provider/v1/provider_grpc.pb.go` → exit 0, output ≥ 1.
- [ ] **AC4 — the handler exists in the providerjourney package and delegates to the policy seam.** Bar: `test -f apps/core/internal/providerjourney/evidence.go` → exit 0; `grep -cF 'policy.SubmitEvidence' apps/core/internal/providerjourney/evidence.go` → exit 0, output ≥ 1.
- [ ] **AC5 — the state tests exist.** Bar: `cd apps/core && go test ./internal/providerjourney/ -list 'TestSubmitEvidence' | grep -cE '^TestSubmitEvidence(AdvancesToEvidenceSubmitted|ThenBeginReviewIsPendingReview|IllegalTransitionIsDenied|RejectsUnknownAndMissingKeys|StoresNoEvidenceRef|IsTenantScoped|NoTokenAttachesNowhere)$'` → exit 0, output = 7.
- [ ] **AC6 — the state tests pass.** Bar: `cd apps/core && go test ./internal/providerjourney/ -run 'TestSubmitEvidence' -count=1` → exit 0.
- [ ] **AC7 — no `evidence_ref` anywhere on the evidence path.** Bar: `grep -rniE 'evidence_ref' apps/core/internal/providerjourney/ apps/core/internal/policy/ apps/core/internal/models/ apps/core/migrations/` → exit 1, output 0.
- [ ] **AC8 — the handler never approves.** Bar: `grep -cF 'policy.Approve' apps/core/internal/providerjourney/evidence.go` → exit 1, output 0.
- [ ] **AC9 — this ticket changes no migration and no model.** Bar: `test "$(git log --grep='Refs: TKT-293d' --format='%H' | wc -l)" -ge 1 && git log --grep='Refs: TKT-293d' --format='%H' | xargs -r -I{} git diff-tree --no-commit-id --name-only -r {} | grep -E '^apps/core/(migrations|internal/models)/'` → exit 1, zero matches.
- [ ] **AC10 — static analysis and coverage are green, fail-closed per leg.** Bar: `cd apps/core && go vet ./internal/providerjourney/ ./internal/policy/ ./internal/authz/ && go test ./internal/providerjourney/ -count=1 -coverprofile=cover-pj.out && go tool cover -func=cover-pj.out | awk '/^total:/{v=$NF; sub(/%/,"",v); exit !(v>=60)}'` → exit 0.
- [ ] **AC11 — the doc-integrity gate is green.** Bar: `node scripts/gate-doc-integrity.mjs` → exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

_(implementer pastes command outputs at close; the cut-time RED state — `SubmitEvidence` absent from the proto, `apps/core/internal/providerjourney/` absent, `evidence_ref` grep already exit 1 — is recorded in the parent's measured evidence and re-verified at dispatch)_

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

_(QA + doc-integrity verdicts and the close evidence are recorded here at close)_

## Files touched (TKT-293d)

| File | Change the implementation will make |
| ---- | ----------------------------------- |
| `proto/csprng/provider/v1/provider.proto` | Add `SubmitEvidence` to `ProviderJourneyService` (`map<string,string> evidence` request, `membership_id` response) |
| `apps/core/internal/grpc/pb/csprng/provider/v1/provider.pb.go` | Generated stubs (regenerated via `buf generate`, never hand-edited) |
| `apps/core/internal/grpc/pb/csprng/provider/v1/provider_grpc.pb.go` | Generated gRPC stubs for `SubmitEvidence` (regenerated via `buf generate`, never hand-edited) |
| `apps/core/internal/providerjourney/evidence.go` | New handler: tenancy + subject-binding resolution, 050a-seam delegation, `policy.SubmitEvidence`→`BeginReview`, write-through of state fields, status mapping |
| `apps/core/internal/providerjourney/evidence_test.go` | The seven §5 tests: `TestSubmitEvidenceAdvancesToEvidenceSubmitted`, `TestSubmitEvidenceThenBeginReviewIsPendingReview`, `TestSubmitEvidenceIllegalTransitionIsDenied`, `TestSubmitEvidenceRejectsUnknownAndMissingKeys`, `TestSubmitEvidenceStoresNoEvidenceRef`, `TestSubmitEvidenceIsTenantScoped`, `TestSubmitEvidenceNoTokenAttachesNowhere` |

## Risks / open questions

- **BLOCKED on [TKT-103e](TKT-103e-verification-columns.md) (storage).** Until the six columns land on `tenant_{tid}.memberships`, the handler has nowhere to record `evidence_submitted`. Owner: database-lead. This ticket must not invent a substitute column.
- **BLOCKED on [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [TKT-103f](TKT-103f-requirement-driven-intake-form.md) (policy) and [ADR-038](../adr/ADR-038-vertical-policy-subject.md) `reviewed` (round 14, grade B) — NOT `accepted` (gated on the user's acceptance; P31).** The requirement list, the release seam, and the typed key vocabulary do not exist in implementable form until the ADR is accepted by the user. Owner: the ADR-038 family + the user.
- **OPEN — response shape discrepancy.** Parent surface map pins `{membershipId}`; 103f quotes 103d's response as `{vertical, requirements, missing, attached}`. The 103d owner reconciles before this RPC's response is frozen; this ticket does not pick one.
- **The transition stops at `pending_review`.** No `Approve` call — a transport that verified would be a policy surface. Tenant-admin review is 103b/103d's act.
- **The tenancy question on the no-token path is 103d's.** ADR-038 D4/D5: the chain applies at attach, not at the independent's own enrollment. If the tenancy cannot be resolved, the handler refuses (`NOT_FOUND`/`INVALID_ARGUMENT` per §4) — it never maps "unresolvable" to the empty list, because the empty list is the automatic-release trigger.
