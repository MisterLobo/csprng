<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-293h — Submit-evidence response-shape reconciliation + live e2e proof (child of TKT-293)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, backend
- **Status:** draft
- **Parent:** [TKT-293](TKT-293-provider-journey-transport.md) (provider-journey transport)
- **Depends on:** [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md) (Core `pjDeps` wiring + tenant-interceptor no-bearer fix — being cut in parallel by the sibling lane; cite it by number, do not block on the file existing on disk); [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) (Core `SubmitEvidence` RPC returning `membership_id`); [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) (gateway `POST /api/v1/providers/join/evidence` serving `{membership_id}`); [TKT-293f](TKT-293f-web-submit-evidence-transport.md) (web proxy relaying the gateway body unchanged while the client parses landed `IntakeResponse`); [TKT-103f](TKT-103f-requirement-driven-intake-form.md) (landed client `IntakeResponse` and `submitIntakeEvidence`)
- **Blocked on:** [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md) landing first (Core `pjDeps` unwired → `UNAVAILABLE` fail-closed; tenant interceptor denies no-bearer calls) — no live e2e claim until 293g is `done`; the promotion review-loop ([TKT-258](TKT-258-draft-ticket-preflight-agent-clause.md)) before dispatch
- **Blocks:** [TKT-293](TKT-293-provider-journey-transport.md) contract 16 live proof (the parent stays `open`; this child is the family's composed-proof slice for contract 16)
- **Refs:** [TKT-293f](TKT-293f-web-submit-evidence-transport.md) P36/R4 (proxy relay-unchanged pin; gateway `dto.ts` comment marked stale), [TKT-050a](TKT-050a-solo-provider-self-join-intake.md) (the no-token intake the page serves)
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** frontend-doc (author/cutter); frontend-dev (implementer, pending); backend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-07
- **Linked sessions:** `docs/sessions/2026-11-07.md`

## Goal

Reconcile the response-shape mismatch on the landed evidence path and prove it live: the gateway serves `{membership_id}` (snake_case, [TKT-293e](TKT-293e-gateway-submit-evidence-route.md)) while the landed web client parses `IntakeResponse {vertical, requirements, missing, attached}` ([TKT-103f](TKT-103f-requirement-driven-intake-form.md), `apps/web/src/lib/provider-journey/api.ts:414`) with **no conversion anywhere** — so a live `submitIntakeEvidence` call today returns a body its own typed caller cannot read. When this ticket is done, `submitIntakeEvidence` returns a real `IntakeResponse` derived from the gateway's `{membership_id}` by a conversion this ticket pins, the stale gateway comment assigning that conversion to [TKT-293f](TKT-293f-web-submit-evidence-transport.md) is corrected, and one live call against running infra proves the whole chain (web proxy → gateway → Core, after [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md)).

## Background / context

- **Every segment is built and stub-tested; the chain is not proven e2e.** [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) (Core RPC), [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) (gateway route) and [TKT-293f](TKT-293f-web-submit-evidence-transport.md) (web transport) are all `done`, but the session's E2E honesty assessment ([`docs/sessions/2026-11-07.md:179-181`](docs/sessions/2026-11-07.md#L179)) records that a live call would still fail: Core `pjDeps` unwired (fails closed `UNAVAILABLE`) plus the tenant interceptor denying no-bearer calls (owned by [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md)), and the `{membership_id}` vs `IntakeResponse` mismatch with no conversion.
- **The mismatch, measured.** `SubmitEvidenceResponse { membership_id: string }` (`apps/gateway/src/provider-journey/dto.ts:175-177`, snake_case REST matching the Core proto `membership_id` at `proto/csprng/provider/v1/provider.proto:250`) vs `IntakeResponse {vertical: string; requirements: IntakeRequirements[]; missing: string[]; attached: boolean}` (`api.ts:414-419`). `submitIntakeEvidence` (`api.ts:435-442`) does `return request<IntakeResponse>(INTAKE_PATH, { method: 'POST', body: intakeRequest })` — the gateway's `{membership_id}` body is handed to the caller as if it were an `IntakeResponse`. [TKT-293f](TKT-293f-web-submit-evidence-transport.md) **P36** pins the proxy to relay the gateway body unchanged and expressly assigns any `membership_id` → `IntakeResponse` conversion to the 103d/103f lane — this ticket is that lane's receipt.
- **The stale gateway comment.** `apps/gateway/src/provider-journey/dto.ts:171-173` comments that "TKT-293f's web transport converts `membership_id` → its client-facing `membershipId` (not this ticket's file)". That is false of both landed sides: 293f converts nothing (P36) and neither side has a bare `membershipId` response type. [TKT-293f](TKT-293f-web-submit-evidence-transport.md) pass-2 fix R4 already marks the comment stale but does not edit the gateway file (outside 293f's slice). **This ticket corrects the comment in this slice** (backend handoff, §Scope).
- **What the page actually reads.** `apps/web/src/app/provider/join/page.tsx:45` calls `submitIntakeEvidence({ evidence })`; the post-submit read is only `res.missing` (`page.tsx:46-49` — non-empty `missing` keeps the user on the form, empty routes to `/provider/profile`). The page never reads `res.vertical` or `res.requirements` after submit. That fact constrains what the pinned conversion may honestly return (§Implementation details).
- **What Core success entails.** The [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) handler runs `policy.Resolve` fail-closed (`INVALID_ARGUMENT` on an unresolved bundle) before `policy.SubmitEvidence` + `BeginReview`, advancing the membership to `evidence_submitted` and returning `membership_id`. A 200 therefore entails a validated, attached bundle — the conversion's only truthful source for `missing`/`attached` (§Implementation details).

## Scope

### In scope

- The response-shape conversion on the web client: `apps/web/src/lib/provider-journey/api.ts` — `submitIntakeEvidence` (`api.ts:435-442`) converts the gateway's `{membership_id}` success body into the landed `IntakeResponse` (`api.ts:414`), via a named converter in that file (§Implementation details pins the mapping). The landed `IntakeResponse` interface itself is **not** changed.
- Correcting the stale comment at `apps/gateway/src/provider-journey/dto.ts:171-173` to name this ticket ([TKT-293h](TKT-293h-submit-evidence-response-shape-e2e.md)) as the conversion owner. **Backend handoff:** the edit lands in this slice but is executed by `backend-dev` and reviewed by `backend-lead` (gateway file, not the frontend lane's slice); the frontend lane does not edit it.
- Stub tests for the conversion (scoped jest over `lib/provider-journey`, the suite [TKT-293f](TKT-293f-web-submit-evidence-transport.md) extended) and the parent-owned live e2e pass bar (§Acceptance criteria, AC10).
- The `provider/join` page call site is verification-only: it already calls `submitIntakeEvidence({ evidence })` and reads `res.missing`; this ticket makes no page change unless the converter's return would break that read (it does not — `missing` stays a real field).

### Out of scope / non-goals

- **The Core RPC and the gateway route's response contracts** — [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) / [TKT-293e](TKT-293e-gateway-submit-evidence-route.md), both `done`. This ticket reopens neither; the gateway keeps serving `{membership_id}`.
- **The proxy** — [TKT-293f](TKT-293f-web-submit-evidence-transport.md) P36 stands: the proxy relays the gateway body unchanged. No proxy edit.
- **Serving the GET intake route** (`fetchIntakeRequirements`, `api.ts:428`, still `NOT_YET_SERVED` per the 103f marker at `api.ts:426`) — the 103f uncut transport slice, not this ticket. The conversion therefore does **not** depend on a GET (§Decision log).
- **Core `pjDeps` wiring / interceptor no-bearer fix** — [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md)'s slice. This ticket depends on it (§Prerequisites) and does not implement it.
- **Any policy decision** — which keys, whether the bundle satisfies them, whether the provider is released. The client sends the map the form collected; it never narrows the requirement set.

### Boundary rule for every interface this ticket consumes

| Interface | This ticket's half | The owning ticket's half |
| --------- | ------------------ | ------------------------ |
| The web client `submitIntakeEvidence` + `IntakeResponse` ([TKT-103f](TKT-103f-requirement-driven-intake-form.md), `api.ts:414/435`) | owns the `membership_id` → `IntakeResponse` conversion inside `submitIntakeEvidence` (this ticket's deliverable); the interface shape is consumed as fixed | 103f owns the landed `IntakeResponse` shape and the requirement-driven form; this ticket changes neither the interface nor the form |
| The same-origin proxy ([TKT-293f](TKT-293f-web-submit-evidence-transport.md)) | drives it unchanged; the proxy keeps relaying the gateway body verbatim (P36) | 293f owns the proxy and the relay-unchanged pin; this ticket adds no conversion there and no second parser |
| The gateway route + `SubmitEvidenceResponse {membership_id}` ([TKT-293e](TKT-293e-gateway-submit-evidence-route.md), `dto.ts:175-177`) | consumes the `{membership_id}` body as the converter's input; corrects only the stale comment naming the conversion owner (backend handoff) | 293e owns the route, the DTO, and the status mapping; the wire shape stays snake_case `{membership_id}` |
| The Core `SubmitEvidence` RPC ([TKT-293d](TKT-293d-core-submit-evidence-rpc.md)) | consumes its success semantics (200 entails a validated bundle, `evidence_submitted`) as the converter's truth source | 293d owns the RPC, the policy check, and the state transition |
| The live chain (web → gateway → Core) | proves it with one live call **after** [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md) lands | 293g owns the `pjDeps` wiring and the interceptor fix that make the call reachable at all |
| The `provider/join` page ([TKT-050a](TKT-050a-solo-provider-self-join-intake.md)) | verification only — confirms the call site and the `res.missing` read still hold | 050a owns the intake surface; 103f owns its requirement-driven form |

## Implementation details

### 1. The pinned conversion (the deliverable)

- **Owner and location (pinned, not open):** the **web client** owns the conversion, in `apps/web/src/lib/provider-journey/api.ts`, inside `submitIntakeEvidence` (`api.ts:435-442`), via a named converter function in that file (e.g. `toIntakeResponse`). The conversion is owned by `frontend-dev` (this ticket's implementer) under `frontend-lead`. It is **not** in the proxy (293f P36 forbids it), **not** in the gateway (293e's `{membership_id}` contract is done and unchanged), and **not** in Core (293d's RPC is done and unchanged).
- **The converter's contract:** `submitIntakeEvidence` first performs the landed POST (`request` to `INTAKE_PATH`, body `{ evidence }`), then converts a 200 body of `{ membership_id: string }` into the landed `IntakeResponse`. Non-200 bodies keep flowing through the existing single envelope parser — no second parser, no new error shape.
- **The pinned mapping** (success body → `IntakeResponse`), committed here so no implementer invents it:
  - `membership_id` → consumed as the success proof; it is **not** copied into any `IntakeResponse` field (the interface has no slot for it, and 293f forbids reintroducing a bare `membershipId` type).
  - `missing` → `[]`. Entailed by Core's validated success: the 293d handler fails closed (`INVALID_ARGUMENT`) on an unresolved bundle, so a 200 means nothing is missing. The page's `res.missing.length > 0` branch then correctly routes to `/provider/profile`.
  - `attached` → `true`. Entailed by the same success: Core advanced the membership to `evidence_submitted`.
  - `vertical` → `''` (empty). **Not** derivable: contract 16 carries no vertical (the parent surface map pins `{membershipId}`; the 103d §2 `{vertical, …}` quote is the recorded discrepancy). Recorded as uncarried, with a code comment saying so — never a fabricated vertical.
  - `requirements` → `[]`. **Not** derivable from `membership_id` for the same reason; and harmless: the page never reads `res.requirements` post-submit (verified `page.tsx:46-49` reads `res.missing` only), and the page's requirement list comes from the pre-submit intake state, not from the submit result. Recorded as uncarried, with the same comment discipline.
- **What is deliberately not done:** no POST+GET composition (the GET intake route is the unserved 103f slice — a converter that required it would fail live), no gateway enrichment (the gateway has no `vertical`/`requirements` source), no Core full-shape return (a proto change reopening 293d), no synthesized vertical.

### 2. The stale gateway comment (backend handoff)

- `apps/gateway/src/provider-journey/dto.ts:171-173` is rewritten to state that **TKT-293h's web client** (`apps/web/src/lib/provider-journey/api.ts`, `submitIntakeEvidence`) converts `membership_id` → `IntakeResponse`, superseding the "TKT-293f's web transport converts … to its client-facing `membershipId`" claim, which P36/R4 already marks stale. No DTO field, interface, or wire shape changes. Executed by `backend-dev`, reviewed by `backend-lead`, landed in this ticket's slice.

### 3. Tests

- `TestSubmitIntakeEvidenceConvertsMembershipId` — stub the POST to return `{ membership_id: 'm-1' }`; assert `submitIntakeEvidence({ evidence })` resolves to exactly `{ vertical: '', requirements: [], missing: [], attached: true }`.
- `TestSubmitIntakeEvidenceStillPostsEvidenceMapOnly` — the captured POST body is `{ evidence }` only (no triple field, no vertical/industry key) — the 293f client bar, kept green.
- The scoped suite `lib/provider-journey|api/provider-journey` stays green — the converter change must not regress the proxy tests or the seventeen-contract test.

## Prerequisites

- **Live infrastructure (exact):** the dev stack serving **gateway `:3001`** (`POST /api/v1/providers/join/evidence`, [TKT-293e](TKT-293e-gateway-submit-evidence-route.md)) and **Core gRPC** behind it, with the database venue Core needs, reached over the repo's Tilt/dev topology (web `:3000`, gateway `:3001` per the [TKT-293](TKT-293-provider-journey-transport.md) parent's transport facts). **Who provisions it:** the dev-stack operator / the [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md) lane (which needs the same venue to prove its wiring) — **not** this ticket; this ticket provisions no venue inline. Venue is asserted before use (probe the ports), never assumed.
- **Dependency (hard):** [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md) must be `done` before the live pass bar can go green — without the `pjDeps` wiring the call fails closed `503 upstream_unavailable`, and without the interceptor fix the no-bearer call is denied. 293g is being cut in parallel by the sibling lane; cite it by number and do not block on its file existing on disk.
- **The STOP LINE:** if [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md) is not `done`, or the live endpoints are unreachable, the lane **records the missing path and stops**. Stub-only evidence (scoped jest green with no live call) does **not** close this ticket — the live AC (AC10) is a close bar, not an optional extra.
- **The web app's jest setup** (`@csprng/web:test`) and `npx tsc --noEmit -p apps/web` for the stub bars.

## Plan

1. Implement the pinned converter in `submitIntakeEvidence` (`apps/web/src/lib/provider-journey/api.ts`) with the §1 mapping and its two stub tests; verify the `provider/join` call site and `res.missing` read need no change.
2. Correct the stale `dto.ts:171-173` comment (backend handoff: `backend-dev` implements, `backend-lead` reviews) — same slice, no DTO/wire change.
3. Run the scoped jest suite, `npx tsc --noEmit -p apps/web`, and eslint on the touched paths.
4. Run the live e2e probe (AC10) against the running stack **only after** [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md) is `done`; paste the exact command output.
5. QA gate (owner: frontend-testing + frontend-qa + frontend-lead, TypeScript gate): run the ticket's scoped jest suite with coverage (`npx nx run @csprng/web:test -- --testPathPatterns='lib/provider-journey|api/provider-journey' --coverage`), `npx tsc --noEmit -p apps/web`, eslint on the touched paths (`apps/web/src/lib/provider-journey`, `apps/gateway/src/provider-journey/dto.ts`), then **have the team lead perform the code review** — seven criteria (A–G), `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-07 | Cut as `TKT-293h`, a lettered child of `TKT-293`, at P3, `draft`, with parent `TKT-293` staying `open` — supersedes the brief's original `TKT-328` numbering by user direction. | Lettered children share the parent numeric ID (AGENTS.md, the TKT-293a–f pattern), so the reconciliation + e2e-proof slice reads as the same family as the 293d/e/f slices it closes. P3 matches the 293d/293e/293f siblings: enabling proof on an accepted-but-unproven contract — nothing is currently broken at the stub level, but the live chain cannot be claimed. The original brief's `TKT-328`/`TKT-327` numbers would orphan the slice from its parent and waste sequential numbers; the user correction renumbers them `TKT-293h`/TKT-293g. | Keeping `TKT-328` (rejected: a top-level number misstates the family and orphans the slice from `TKT-293`); P1 (rejected: stub suites are green — there is no live wrong answer on a path any caller can reach today, since Core is unwired); folding the proof into [TKT-293f](TKT-293f-web-submit-evidence-transport.md) (rejected: one ticket = one lane, one close bar — 293f is `done` on its own bars). |
| 2026-11-07 | **Pinned conversion owner: the web client, `apps/web/src/lib/provider-journey/api.ts`, `submitIntakeEvidence` (frontend-dev under frontend-lead).** Grounded in the landed code: `IntakeResponse` is client-owned (`api.ts:414`, 103f-landed) and `submitIntakeEvidence` (`api.ts:435`) is the typed caller that must return it; 293f P36 pins the proxy to relay the gateway body unchanged (no conversion in transit); 293d/293e are `done` with landed `{membership_id}` contracts; the gateway has no `vertical`/`requirements` source to convert from. | The conversion must live where the typed return lives. Every other candidate either contradicts a done ticket's pin (proxy, gateway, Core) or has no data to convert from (gateway enrichment). The client is the only lane that owns `IntakeResponse` and consumes `membership_id` — one interface, one owner. | Gateway-side conversion (rejected: reopens done 293e's contract and the gateway still has no `vertical`/`requirements` source); Core full-shape return (rejected: proto change reopening done 293d, and policy fields are 103d/103f's to compute); proxy conversion (rejected: directly contradicts 293f P36's relay-unchanged pin); leaving it unowned (rejected: that is the current defect — the brief for this ticket forbids an open question here). |
| 2026-11-07 | **Pinned mapping `{membership_id}` → `IntakeResponse{vertical: '', requirements: [], missing: [], attached: true}`**, with `vertical`/`requirements` recorded in code as uncarried-by-contract. | `missing: []` / `attached: true` are **entailed** by Core's validated success (293d handler fails closed on an unresolved bundle, then advances to `evidence_submitted`) — consequences, not inventions. `vertical`/`requirements` have no source in contract 16 (parent pins `{membershipId}`), so they are carried as empty with an explicit comment rather than fabricated; the effect is nil because the page reads only `res.missing` post-submit (`page.tsx:46-49`, verified). | Fabricating a `vertical` (rejected: no source — an invented vertical is a lie in the response); POST+GET composition (rejected: the GET intake route is the unserved 103f slice, `NOT_YET_SERVED` at `api.ts:426` — the converter would fail live); a new bare `membershipId` return type (rejected: 293f P36 expressly forbids reintroducing it, and the page's `res.missing` read would break). |
| 2026-11-07 | The stale gateway comment (`dto.ts:171-173`) is corrected **in this slice** as a named backend handoff (`backend-dev` implements, `backend-lead` reviews). | 293f R4 marks the comment stale but leaves the gateway file untouched (outside 293f's slice); the comment now names the wrong owner and a non-existent `membershipId` type, and this ticket is where the true owner is pinned — the correction belongs with the pin, not in a later drive-by. | Leaving the comment (rejected: a live false owner in the gateway file is exactly how the next lane re-opens the conversion question); the frontend lane editing it (rejected: gateway file is the backend lane's slice — handoff by name, not by reach). |
| 2026-11-07 | The live e2e proof is this ticket's **own close bar** (AC10), not a follow-up — stub suites do not satisfy it. | The session's E2E honesty note (`docs/sessions/2026-11-07.md:179-181`) is the record: every segment stub-tested, the chain unproven, a live call still failing. Green stubs per segment are precisely how "N green parts pass as a working whole" happens (TEMPLATE parent-close rule); the composed proof is what this child exists to file. | Closing on scoped jest alone (rejected: it re-proves 293d/e/f segments and adds one stub — the live chain, including 293g's wiring, would remain unproven while the ticket claims e2e); a separate e2e ticket (rejected: one ticket = one lane, one close bar — the conversion and its live proof are one close bar, and splitting them re-created the unowned-proof gap). |
| 2026-11-07 | The live bar takes the key-independent domain-answer form: POST empty `evidence` → `400` + `invalid_argument` envelope code (AC10), rather than a 200 `{membership_id}` on a valid bundle. | The bar must distinguish "live chain" from "unwired" **deterministically, without knowing a valid requirement key for the live tenant**: an unwired chain answers `503 upstream_unavailable` (no backend / `UNAVAILABLE`), a live chain answers the domain `400 invalid_argument` (293e's `INVALID_ARGUMENT` mapping). A 200 bar would be key-dependent and unmechanizable at promotion. A 200 `{membership_id}` on a valid bundle, if the venue is seeded, is recorded as stronger evidence but is not the AC bar. | A 200-only bar (rejected: depends on live-tenant requirement keys the ticket cannot pin — unmechanizable, fails pre-flight); asserting "not 503" (rejected: a bare negative is not a pass bar — status 400 + code is exact). |

## Acceptance criteria

- [ ] **AC1 — the converter consumes the gateway's `membership_id`.** Bar: `grep -c 'membership_id' apps/web/src/lib/provider-journey/api.ts` → exit 0, output ≥ 1.
- [ ] **AC2 — no bare `membershipId` response type is introduced.** Bar: `grep -c 'membershipId' apps/web/src/lib/provider-journey/api.ts` → exit 1, output 0.
- [ ] **AC3 — the landed `IntakeResponse` interface is unchanged.** Bar: `grep -cE 'vertical: string|requirements: IntakeRequirements\[\]|missing: string\[\]|attached: boolean' apps/web/src/lib/provider-journey/api.ts` → exit 0, output = 4.
- [ ] **AC4 — the converter's pinned mapping is stub-proven.** Bar: `npx nx run @csprng/web:test -- --testPathPatterns='lib/provider-journey' --silent` → exit 0, with `TestSubmitIntakeEvidenceConvertsMembershipId` present and green.
- [ ] **AC5 — the client still posts the evidence map only.** Bar: `npx nx run @csprng/web:test -- --testPathPatterns='lib/provider-journey' --silent` → exit 0, with `TestSubmitIntakeEvidenceStillPostsEvidenceMapOnly` present and green.
- [ ] **AC6 — the proxy suite stays green (relay-unchanged pin untouched).** Bar: `npx nx run @csprng/web:test -- --testPathPatterns='api/provider-journey' --silent` → exit 0.
- [ ] **AC7 — the stale conversion-owner claim is gone from the gateway comment.** Bar: `grep -c "TKT-293f's web transport converts" apps/gateway/src/provider-journey/dto.ts` → exit 1, output 0.
- [ ] **AC8 — the gateway comment names this ticket as the conversion owner.** Bar: `grep -c 'TKT-293h' apps/gateway/src/provider-journey/dto.ts` → exit 0, output ≥ 1.
- [ ] **AC9 — types are clean.** Bar: `npx tsc --noEmit -p apps/web` → exit 0.
- [ ] **AC10 — one live call proves the chain (parent-owned end-to-end bar; runs only after [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md) is `done`).** Bar: `curl -s -w '\n%{http_code}' -X POST http://localhost:3001/api/v1/providers/join/evidence -H 'Content-Type: application/json' -d '{"evidence":{}}'` → exit 0, last line `400`, body envelope `code` = `invalid_argument` (a live domain answer; an unwired chain answers `503 upstream_unavailable`).
- [ ] **AC11 — the doc-integrity gate is green.** Bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
grep -c 'membership_id' apps/web/src/lib/provider-journey/api.ts  → <exit 0 + count>
npx nx run @csprng/web:test -- --testPathPatterns='lib/provider-journey|api/provider-journey' --silent  → <exit 0 + summary>
npx tsc --noEmit -p apps/web  → <exit 0>
curl -s -w '\n%{http_code}' -X POST http://localhost:3001/api/v1/providers/join/evidence -H 'Content-Type: application/json' -d '{"evidence":{}}'  → <exit 0 + 400 invalid_argument>
node scripts/gate-doc-integrity.mjs --quiet  → <exit 0>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: `<scoped jest command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `npx tsc --noEmit -p apps/web` + eslint on touched paths | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-293h)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-293h-submit-evidence-response-shape-e2e.md` | This ticket (cut) | <SHA at close> |
| `apps/web/src/lib/provider-journey/api.ts` | `submitIntakeEvidence` converts `{membership_id}` → `IntakeResponse` via a named converter (pinned mapping, §Implementation details) | <SHA at close> |
| `apps/web/src/lib/provider-journey/api.spec.ts` (or the provider-journey spec) | Converter + evidence-map-only stub tests | <SHA at close> |
| `apps/gateway/src/provider-journey/dto.ts` | Stale `dto.ts:171-173` comment corrected to name TKT-293h as conversion owner (backend handoff; no DTO/wire change) | <SHA at close> |
| `docs/tickets/README.md` | Index row for TKT-293h | <SHA at close> |

## Risks / open questions

- **Depends on [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md) (cut in parallel).** Until 293g lands, AC10 cannot go green — the call fails closed `503`. If 293g's scope differs from the cited `pjDeps` + interceptor fix, the STOP LINE applies: record and stop, never claim e2e from stubs.
- **The GET intake route stays unserved** (`NOT_YET_SERVED` at `api.ts:426`, 103f's slice). The page's initial `fetchIntakeRequirements` on mount still cannot be served live; this ticket's live bar proves the POST chain only, and the converter deliberately does not depend on the GET. A future ticket serving GET intake would let the converter carry real `vertical`/`requirements` — named here so the empty carries are not mistaken for final.
- **`vertical: ''` / `requirements: []` are carries, not claims.** If any consumer beyond `provider/join/page.tsx` starts reading `res.vertical`/`res.requirements` post-submit, the pinned mapping must be revisited — AC3/AC4 pin the current shape, and the page-read fact (`page.tsx:46-49`) is the evidence behind it.
- **Interleave on `dto.ts`:** the comment correction is a gateway-file edit in a shared tree; if another lane's hunks entangle the same lines, escalate per the concurrency protocol rather than reverting.
- **No open question is left on the conversion owner or the mapping** — both are pinned above and in the Decision log. If implementation finds the pinned mapping unimplementable, that is a superseding decision-log row by `frontend-lead`, not a silent drift.
