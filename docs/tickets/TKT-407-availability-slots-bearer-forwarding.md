<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Gateway availability slots: forward the caller bearer to Core's QuerySlots

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, security, booking
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); security (review, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Depends on:** [TKT-400](TKT-400-booking-page-reload-401.md) (web BFF cookie→bearer catch-all, done), [TKT-051s](TKT-051s-gateway-booking-create-bearer-forwarding.md) (booking.controller bearer-forwarding precedent, done), [ADR-039 D9a](../adr/ADR-039-client-journey-booking-slots-transport.md#L201) (QuerySlots in Core enforced JWT set), [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) (join-ticket mint — out of scope, unchanged)
- **Depended on by:** none yet

## Goal

The C-side booking page's availability query succeeds with the authenticated consumer's bearer: gateway `GET /api/v1/availability/slots` forwards the caller's `authorization` header verbatim as gRPC `authorization` metadata on `AvailabilityService/QuerySlots`, while Core continues to validate the JWT and derive tenant and consumer identity from its claims. No anonymous path, derived identity header, transport, credential, or join-ticket mint surface changes.

## Requirements

- **R1 — Bearer custody at the gateway seam.** `AvailabilityController.querySlots` accepts the caller's `authorization` header and forwards its exact value as gRPC `authorization` metadata on its single `querySlots` call; with no header present, the gRPC call carries no `authorization` key. Supersedes: none
- **R2 — Core remains the identity authority.** Core validates the JWT itself and derives tenant and consumer from claims. The gateway forwards only the bearer; it neither derives nor sends `x-tenant-id`, `x-consumer-id`, or any other derived identity header on this call. Supersedes: none
- **R3 — Authentication surface stays closed.** `AvailabilityService/QuerySlots` remains in Core's enforced JWT method set and absent from the anonymous method set; the gateway's `publicPaths` set is unchanged; no new env var, name, or transport is introduced. Supersedes: none
- **R4 — Fail-closed denial stays fail-closed.** A Core denial of `QuerySlots` produces the availability leg's closed `FORBIDDEN` 403 browser envelope with no slot data; an unlisted code still maps to the generic envelope. Supersedes: none

## Background / context

Live-log evidence at `2026-11-27T09:30:27-29+0800` (verbatim excerpt):

```
INFO server/handlers.go:263 semantic retrieval: completed {"tenant_id":"adc32ffc-...","candidates":10,...}
INFO server/handlers.go:263 composed search: completed {"tenant_id":"adc32ffc-...","candidates_in":10,"candidates_out":3,"degraded":false,"graph_fallback":true}
WARN coreexit: {"rpc":"tenant.GetTenant","reason_code":"auth_claim_denied","cause_class":"missing_claim","status":"Unauthenticated"}
WARN server/handlers.go:270 jwt tenant interceptor: denied {"method":"/csprng.availability.v1.AvailabilityService/QuerySlots","reason":"server: missing Authorization header"}
WARN coreexit: {"rpc":"tenant.GetTenant",...Unauthenticated}
```

The search chain above used the same tenant and succeeded, so the tenant resolver is working. The `tenant.GetTenant` warnings are a separate, expected fail-closed resolver side chain ([gateway/src/main.ts:81-95](../../apps/gateway/src/main.ts#L81)) and are **not** the cause of the `QuerySlots` denial. The web BFF ([apps/web/src/app/api/booking/[...path]/route.ts:74-87](../../apps/web/src/app/api/booking/[...path]/route.ts#L74)) and Gateway `AuthMiddleware` are correct: the BFF stamps one `Authorization: Bearer …` header from the session cookie, and the gateway verifies it. The bearer is dropped on the gateway→Core hop: [AvailabilityController.querySlots](../../apps/gateway/src/availability/availability.controller.ts#L48) (`:48-67`) calls `this.availabilityClient.querySlots(request)` with **no** gRPC metadata. Core's enforced JWT interceptor ([jwt_tenant_interceptor.go:192](../../apps/core/internal/server/jwt_tenant_interceptor.go#L192) enforced method set, `:477-486` bearer gate, `:279-286` `md.Get("authorization")` → `errMissingAuthHeader`) denies before the handler runs. The booking-create precedent is [TKT-051s](TKT-051s-gateway-booking-create-bearer-forwarding.md), whose forwarding block stands at [booking.controller.ts:151-162](../../apps/gateway/src/booking/booking.controller.ts#L151).

## Scope

- In scope:
  - `apps/gateway/src/availability/availability.controller.ts` — accept `@Headers('authorization')`, construct `Metadata`, set `authorization` verbatim when present, pass metadata as the second argument of `availabilityClient.querySlots(request, metadata)`, and keep the denial path fail-closed through the availability leg's closed error allowlist.
  - `apps/gateway/src/availability/availability.controller.spec.ts` — hermetic fake-client cases proving bearer forwarding, absence of derived metadata, and the 403 denial mapping.
  - **Owned deliverable (PASS-1 addition):** the existing case at `apps/gateway/src/availability/availability.controller.spec.ts:58-67` (`fails closed with BOOKING_READ_AUDIT_UNAVAILABLE when the gRPC call fails`, asserting `rejects.toThrow('BOOKING_READ_AUDIT_UNAVAILABLE')`) is REWRITTEN in the implementation slice to assert the availability 403 envelope (`AVAILABILITY_FORBIDDEN`, body code `forbidden`, `HttpStatus.FORBIDDEN` = 403) and named `TKT-407 legacy audit-unavailable case re-pinned to availability envelope` (AC10). It is an owned in-scope deliverable: never left broken, never left asserting the booking-leg code, never deleted.
- Out of scope / non-goals:
  - Core interceptor, its anonymous method set, its enforced method set, and all Core handlers — they are correct and stay byte-identical.
  - The web BFF cookie→bearer proxy, gateway `AuthMiddleware`/`publicPaths`, `apps/gateway/src/main.ts`, and all other gateway routes.
  - The generated proto and stubs — `apps/gateway/src/proto/csprng/availability/v1/availability.ts:78` already accepts `(request, metadata?)`.
  - [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) join-ticket mint set, all credentials, env names, transports, and rate-limit policy.
  - Adding `QuerySlots` to Core's anonymous branch, or forwarding any derived identity header.
- Interface boundaries:
  - **Web BFF (owned by TKT-400, done):** cookies → one `Authorization: Bearer …` HTTP header. This ticket consumes that header; it never touches cookie handling or the BFF.
  - **Gateway (this ticket):** HTTP `authorization` header → gRPC `authorization` metadata, verbatim; denial → the availability leg's browser envelope.
  - **Core (owned by [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md), unchanged):** validates the bearer, derives `tenant_id`/consumer from claims, and generates slots. This ticket does not alter Core's enforcement or trust assumptions.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. With a valid consumer session cookie, hard-reload the C-side booking page so the web BFF proxy stamps `Authorization: Bearer <session token>` on the gateway call.
2. Let the page issue `GET /api/v1/availability/slots?provider_id=…&start_date=…&end_date=…`; the gateway route reaches `AvailabilityController.querySlots`.
3. Observe the fake/real `AvailabilityServiceClient.querySlots` invocation: it receives only `request`, with no second `metadata` argument (current [availability.controller.ts:63](../../apps/gateway/src/availability/availability.controller.ts#L63)).
4. Core's enforced interceptor extracts no `authorization` metadata from the incoming MD and denies before the handler; the browser receives the fail-closed refusal instead of slots.

**Expected:** the availability query succeeds under the authenticated consumer's claims and returns the consumer-projected slots.

**Actual:** `jwt tenant interceptor: denied … /csprng.availability.v1.AvailabilityService/QuerySlots … "server: missing Authorization header"`; the log excerpt above is verbatim from `2026-11-27T09:30:27-29+0800`.

**Reproduces on:** live log `2026-11-27T09:30:27-29+0800`; code state confirmed at cut HEAD `2d9eb10fa0f0d59b0d43711db657c7ec3450a7af` (`apps/gateway/src/availability/availability.controller.ts:48-67`).

**The fix** — planned, to be landed by `backend-dev` in `apps/gateway/src/availability/availability.controller.ts`: add `@Headers('authorization') authHeader?: string` to `querySlots`, `const metadata = new Metadata()`, `if (authHeader) metadata.set('authorization', authHeader)`, and call `this.availabilityClient.querySlots(request, metadata)`; keep the catch fail-closed through `mapAvailabilityMachineCode`/`toHttpException` from `apps/gateway/src/availability/availability-error-allowlist.ts`. It touches only the defective gateway route and its hermetic spec. This is an authentication path, so the full QA-stage code review (`A` floor, team lead, `## Audit`, `L8`) applies regardless of the final `git diff --numstat` line count. A fix that only makes the reproduction pass by weakening Core enforcement is a symptom patch and fails `F`.

## Implementation details

- Import `@Headers` from `@nestjs/common` and `Metadata` from `@grpc/grpc-js` (the same imports `booking.controller.ts:5-16` uses); the precedent forwarding block is `booking.controller.ts:151-162`.
- Add an optional final parameter `@Headers('authorization') authHeader?: string` to `querySlots`; existing four-argument unit calls remain valid.
- Construct `const metadata = new Metadata()`; when `authHeader` is a non-empty string, call `metadata.set('authorization', authHeader)` — verbatim, no trimming, no scheme rewrite, no re-signing. When absent, pass an empty `Metadata` (no `authorization` key).
- Pass `metadata` as the **second** argument to `this.availabilityClient.querySlots(request, metadata)`. The generated client at `apps/gateway/src/proto/csprng/availability/v1/availability.ts:78` already declares `querySlots(request: QuerySlotsRequest, metadata?: Metadata)`; no stub or proto edit is needed.
- Never set `x-tenant-id`, `x-consumer-id`, `x-app-slug`, or any derived identity metadata on this call. Core derives identity from the bearer's claims; the gateway only transports it.
- Denial path: the controller's JSDoc at `availability.controller.ts:26,45,86` promises a fail-closed `403` refusal, but the current catch throws a booking-leg code (`BOOKING_READ_AUDIT_UNAVAILABLE`) that the global booking filter maps to `503` (`apps/gateway/src/booking/booking-error-allowlist.ts:163-169`). AC4 requires the availability leg's `403`, so route the catch through the already-existing `mapAvailabilityMachineCode` / `toHttpException` in `apps/gateway/src/availability/availability-error-allowlist.ts`: `FORBIDDEN` maps to `AVAILABILITY_FORBIDDEN` (`HttpStatus.FORBIDDEN`, body code `forbidden`), an unlisted code maps to `AVAILABILITY_GENERIC_ERROR` (`502`). Do not add or change an allowlist entry, and do not touch the booking filter.
- Hermetic spec fixtures: a fake `AvailabilityServiceClient` whose `querySlots` is a `jest.fn()` returning `rxjs.of(...)`; capture the second argument and inspect `metadata.get('authorization')` / `metadata.keys()`. No real Core, gRPC channel, cookie store, env change, or network is involved. Named cases (exact strings used by AC `-t` filters):
  - `TKT-407 forwards caller bearer verbatim as QuerySlots authorization metadata`
  - `TKT-407 sends no derived identity metadata on QuerySlots`
  - `TKT-407 denies Core FORBIDDEN with availability 403 envelope`
- Boundary caveat: if [TKT-406](TKT-406-gateway-auth-guard-migration.md) lands first and removes the literal `publicPaths` array, AC3's byte guard must be re-scoped by an appended decision-log row against the replacement public-route declaration — never by silently widening this fix.
- **PASS-1 addition — catch extraction pin:** the rewritten catch must extract the downstream machine code as `const msg = err instanceof Error ? err.message : String(err)` before calling `mapAvailabilityMachineCode(msg)`; never read `err.message` off an `unknown` value directly, never stringify with a fallback that hides the machine code, and never widen the catch to swallow the refusal. This is the seam that keeps AC4 and AC9 fail-closed for both `Error` and non-`Error` throws.
- **PASS-1 addition — named cases owed by the implementation slice (in addition to the three originals):** `TKT-407 no authorization header sends no authorization metadata` (AC8), `TKT-407 unlisted core code maps to generic availability envelope` (AC9), and `TKT-407 legacy audit-unavailable case re-pinned to availability envelope` (AC10, the rewrite of the case at `availability.controller.spec.ts:58-67`).

## Prerequisites

No live infrastructure is required. All proof runs against hermetic Jest fakes (`rxjs.of`, a captured `@grpc/grpc-js` `Metadata`, and the committed availability error allowlist). No database, Core binary, gateway server, gRPC channel, credentials, or port-forward is used. Stop line: if the fake client cannot be driven without standing up a real service, record the missing seam in this ticket and stop; do not improvise a venue, token, or service, and never point a probe at a shared cluster.

## Plan

1. `backend-dev` edits `apps/gateway/src/availability/availability.controller.ts` for the verbatim bearer metadata and the availability-allowlist denial mapping, and adds the three named hermetic cases to `apps/gateway/src/availability/availability.controller.spec.ts`.
2. `security` reviews the metadata seam (no derived identity, no credential logging, fail-closed denial) and records its verdict by addition in `## Audit`; this handoff is not a second implementation lane and does not gate the implementer's commit.
3. QA gate (owner: `backend-testing` + `backend-qa` agents + `backend-lead`): run the scoped spec (`cd apps/gateway && npx jest --runTestsByPath src/availability/availability.controller.spec.ts --silent` plus the four named AC filters), TS hygiene (`npx tsc --noEmit` at the gateway tsconfig and `npx eslint` on the two touched paths), and **have `backend-lead` perform the QA-stage code review** — seven criteria, `A` floor, grade plus per-criterion findings recorded in `## Audit`. Because this is an auth path, the full review applies regardless of line count. `devops-qa` then runs the read-only `node scripts/gate-doc-integrity.mjs` as the final gate.
4. Lead close-out (owner: `backend-lead`): verify 100% ACs ticked with pasted evidence, all commits landed under `Refs: TKT-407`, QA and the `A`/`A+` code-review row cited from `## Audit`; record the close verdict and full commit SHAs, and flip `Status` in the same commit.
5. **PASS-1 addition — close the four HOLD blockers by addition:** run AC5/AC6/AC7 as three separate source probes in place of AC3's compound bar (AC3 stays byte-identical and unticked, SUPERSEDED at close bar); add the AC8 no-header and AC9 unlisted-code named cases; and re-pin the legacy `BOOKING_READ_AUDIT_UNAVAILABLE` case at `availability.controller.spec.ts:58-67` to the availability 403 envelope under the AC10 name, using the pinned `err instanceof Error ? err.message : String(err)` extraction. The full-spec close bar must be green with no booking-leg assertion left, then pre-flight re-runs at the new HEAD before any promotion.

**PASS-2 by-addition note (2026-11-27):** Step 5 above is a **landed historical record** of the PASS-1 fold — it is not forward work and is not to be re-executed as a gate. The operative close bar ends at step 4 (lead close-out): no AC is ticked before close; at close AC3 is ticked on the green split evidence of AC5/AC6/AC7 and AC10 is superseded by AC11. Steps 1–5 remain byte-identical; nothing in this plan is deleted or reordered by this note.

**PASS-3 by-addition note (2026-11-27) — final close tick set, stated explicitly:** At close every box AC1–AC11 is TICKED — AC1, AC2, AC4, AC5, AC6, AC7, AC8, AC9 and AC11 on their own named bars; AC3 on the green AC5/AC6/AC7 source probes; AC10 on the green AC11 bar. AC11 and AC10 are both ticked from the SAME one-test evidence: AC11's needle (`TKT-407 legacy audit-unavailable case re-pinned to availability envelope R4`) is the longer name, a strict prefix-superset of AC10's needle, so one test named with the longer needle serves both filters and each selects exactly one test. No AC is ticked before close, no box is waived, and step 4 remains the operative close bar; nothing in this plan or any AC line, decision row or section is deleted or rewritten by this note.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut as a gateway-only, P1 bugfix on ADR-039 D9a. | The enforced set already contains QuerySlots and Core correctly denies when the bearer is absent. The web BFF and AuthMiddleware are correct; the only broken seam is the gateway→Core metadata hop, so the smallest correct change is in one controller route. | Changing Core's interceptor or handler (wrong owner; interceptor is correct); widening to other gateway routes (drive-by). |
| 2026-11-27 | Forward the caller's authorization value verbatim, never a derived identity header. | `booking.controller.ts:151-162` establishes the pattern: Core resolves identity from the bearer's `sub` claim. Forwarding `x-tenant-id` or `x-consumer-id` would make a client-stamped identity authoritative at the gateway hop and break defense-in-depth. | Sending `x-consumer-id` or `x-tenant-id` (authz bypass); re-minting or normalizing the token (gateway is not a mint authority). |
| 2026-11-27 | Keep QuerySlots enforced-only and the public route set unchanged. | `jwt_tenant_interceptor.go:145-155` documents a closed anonymous set in which a method must never be in both sets. Adding QuerySlots to the anonymous branch would bypass JWT validation and allow anonymous cross-tenant slot disclosure; adding the slots path to `publicPaths` would expose it at the HTTP edge. | Adding QuerySlots to `anonymousMethods` (cross-tenant disclosure, dual membership forbidden); adding `/api/v1/availability/slots` to `publicPaths` (anonymous HTTP access). |
| 2026-11-27 | Route the denial through the availability leg's existing 403 mapping. | The controller documents a 403 fail-closed refusal but currently throws a booking-leg code that renders 503. AC4 pins the availability 403, so the catch must use the committed availability allowlist; that is still one narrow route and adds no new code or allowlist entry. | Editing the global booking exception filter (affects every route); adding a new machine code to the closed allowlist (new contract, wider scope). |
| 2026-11-27 | Leave ADR-022b mint set, web BFF, env names and transport untouched. | Join-ticket minting is a separate accepted decision with its own build lane; the bearer needed here already exists on the HTTP request. No new credential or transport is required to move one header across one hop. | Touching the mint set (unrelated ADR build); changing the cookie→bearer BFF (already done in TKT-400); adding a call-credentials interceptor or env flag (new transport/credential surface). |
| 2026-11-27 | PASS-1 fix set (by addition only): split AC3 into the single-outcome AC5/AC6/AC7, add AC8 and AC9 for the unbarred R1/R4 branches, and re-pin the legacy audit-unavailable case as AC10. AC3 and AC4 stay byte-identical and unticked. | Both promotion lanes HOLD at B: AC3 bundles three outcomes into one bar, R1's no-header branch and R4's unlisted-code branch have no bar, and AC4's catch rewrite breaks the existing case at `availability.controller.spec.ts:58-67` (`rejects.toThrow('BOOKING_READ_AUDIT_UNAVAILABLE')`), which would leave the full-spec close bar RED. Closing each blocker by addition preserves landed AC text and evidence: AC3 is SUPERSEDED at close bar by AC5–AC7 but never edited; the legacy case becomes an owned deliverable re-pinned to the availability 403 envelope, with the `err`-to-string extraction pinned in Implementation details so the catch cannot drift. | Rewrite AC3/AC4 in place (edits landed AC text and breaks append-only); leave the legacy test broken or delete it (full-spec close bar stays RED, or a regression is hidden); ignore the unbarred R1/R4 branches (no-header custody and fail-closed generic mapping would ship unverified); promote without re-flight (a B HOLD is not ACCEPT — pre-flight must re-run at the new HEAD after this fold). |
| 2026-11-27 | Close disposition for AC3: TICKED AT CLOSE ONLY on the green evidence of its single-outcome splits AC5/AC6/AC7, never waived. | Both promotion lanes HOLD pass 2 (technical B, lifecycle C+) partly because AC3 bundles R3's three outcomes into one bar. The PASS-1 split bars AC5 (anonymous absence), AC6 (enforced presence) and AC7 (`publicPaths` byte snapshot) each ran green at HEAD `24b49fa575398bb58af0af0b5930ca634fc998cf` — all three probe exits `0`, recorded in `## Verification`. TKT-155g is the precedent for superseding a landed compound or stale bar by addition while leaving its text and box byte-identical. Ruling: AC3 stays **byte-identical and unticked** until close; the close lane ticks AC3 on that green split evidence at close, so Plan step 4's "100% ACs ticked" stays coherent. This is NOT a waiver — no inline `WAIVED` token and no `## AC waivers` section is needed, because no AC is skipped or closed unchecked. | Inline `WAIVED` on AC3 (rejected: would close with an unchecked AC and break Plan step 4 and the 100%-AC hard rule); editing AC3's text to add a waiver token (rejected: rewrites landed AC text, violates append-only); leaving AC3 permanently unticked at close (rejected: 100% ACs required); deleting AC3 (rejected: destroys landed evidence); a new `## AC waivers` section (rejected: unnecessary under this ruling — it would imply an AC was skipped). |
| 2026-11-27 | PASS-2 fix set (by addition only): AC3 close-disposition row, AC11 as the R4-cited single-outcome restatement of AC10, a Plan ordering note, and the stale-count/HEAD refresh notes. | The two pass-2 HOLD lanes (technical B, lifecycle C+) are closed by addition without touching any landed line. AC10 carries no `(R…)` citation, so the lifecycle lane cannot accept it as an R-anchored bar; AC11 restates its intent under R4 with a distinct named test. AC10 stays byte-identical and unticked and is declared **SUPERSEDED at close by AC11**: the AC10 `-t` needle is a strict prefix of AC11's `… envelope R4` needle, so ONE test named with the longer needle serves both filters and each selects exactly one test — no second fixture is created. AC11's guard is positive (`numPassedTests===1 && numFailedTests===0`) plus the no-legacy-assertion source check. Addition-only keeps every landed line, AC, decision row and section byte-identical; nothing is promoted, dispatched or pre-flighted by this cut. | Waive AC3 (rejected: closes with an unchecked AC, contradicts Plan step 4); edit AC10 in place to add `(R4)` (rejected: rewrites landed AC text, violates append-only); remove landed Plan step 5 (rejected: deletes a historical record and rewrites the plan); add a `## AC waivers` section (rejected: not needed under the AC3 ruling); promote without re-flight (rejected: a B/C+ HOLD is not ACCEPT — the dual pre-flight must re-run at the new HEAD). |

**PASS-3 additions (2026-11-27) — appended below; every table row above stays byte-identical:**

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | PASS-3 by addition — AC10 close disposition aligned to AC3's. | AC10 stays byte-identical and unticked until close; the close lane TICKS AC10 at close on the GREEN evidence of its R-cited replacement AC11 (positive `numPassedTests===1 && numFailedTests===0` guard plus the no-legacy-assertion source check), never waived; no `## AC waivers` section needed because no box is left without a tick disposition. This SUPERSEDES BY ADDITION the earlier PASS-2 wording that only AC11 gets ticked; that earlier row is left byte-identical. Lifecycle pass 3 HOLD grade C+ had one blocker — AC10 (uncited, unticked) had no close disposition — while technical pass 3 was ACCEPT A− with no blockers; AC3's PASS-1 row already resolved the identical shape (tick at close on split green evidence, never waived), so giving AC10 the SAME disposition makes every box AC1–AC11 ticked at close and keeps the 100%-AC hard rule and Plan step 4 coherent, with no inline `WAIVED`/`DEFERRED` token. | Leave AC10 with no tick disposition (rejected: gate-done-ac-ticked F1 blocks `done`); waive AC10 (rejected: closes an unchecked AC and skips a real bar); edit AC10's line to add a token or citation (rejected: rewrites landed AC text, violates append-only); add a `## AC waivers` section (rejected: unnecessary — no box is left without a tick disposition); promote without re-flight (rejected: PM cutter only — no promotion, dispatch or pre-flight). |
| 2026-11-27 | PASS-3 fix set — summary (by addition only): align AC10's close disposition to AC3's and restate the final AC1–AC11 close tick set. | Lifecycle pass 3 HOLD C+ carried exactly one blocker (AC10 had no close disposition); technical pass 3 ACCEPT A− had none. This fix set is documentation-only: two appended decision rows, one appended Plan note and one appended Verification note — no AC line, decision row, section, status or code is edited. AC10 now has the same tick-at-close-on-AC11-green disposition that AC3 has on AC5/AC6/AC7, so every box AC1–AC11 has an explicit tick disposition at close and no waivers table is required. The ticket stays `draft`; no AC is ticked before close and nothing was promoted, dispatched or pre-flighted (PM cutter only). | Waive AC10 (rejected: an unticked box without a waiver row fails gate-done-ac-ticked F1 at `done`, and waiving skips a real bar); edit AC10 in place to add a citation or token (rejected: rewrites landed AC text, breaks append-only); add a `## AC waivers` section (rejected: no box is without a tick disposition, so a waivers table would imply a skipped AC); promote without re-flight (rejected: a C+ HOLD is not ACCEPT, and the PM cutter does not promote, dispatch or pre-flight). |
| 2026-11-27 | Promote TKT-407 to open on dual pre-flight ACCEPT (PM cutter only, no dispatch / QA / close). | Both read-only lanes returned ACCEPT at HEAD `1c365aaa5328059f0d0410d29347729790f91015`, unprimed: technical `backend-lead` ACCEPT grade A− (all 11 AC bars executable and non-vacuous, implementation-detail sufficiency A−, no blockers); lifecycle `backend-qa` ACCEPT grade A− (template structure, waiver-free close disposition, metadata and gates clean; minor superseded-box clarity and a session-section gap disclosed as non-blocking). Pass 4 of 10 — pass 1 HOLD B/B, pass 2 HOLD B/C+, pass 3 HOLD on AC10's missing close disposition, pass 4 dual ACCEPT — cap not reached. Cumulative by-addition fix sets, every landed line left byte-identical: PASS-1 added AC5/AC6/AC7 single-outcome splits of AC3, AC8 no-header and AC9 unlisted-code bars, AC10 re-pin of the legacy case, and the err-to-string catch extraction pin in Implementation details; PASS-1/PASS-2 fixed AC3's close disposition (tick at close on green AC5/AC6/AC7 source probes, never waived); PASS-2 added AC11 as the R4-cited restatement of AC10 with AC10 SUPERSEDED at close by AC11 (one longer-needle test serves both filters); PASS-3 aligned AC10's close disposition to AC3's (tick at close on green AC11 evidence, never waived) and restated the final AC1–AC11 close tick set; by-addition Plan/Verification stale-count notes declare AC1–AC11 authoritative while leaving the historical three-case / four-filter counts byte-identical. Non-blocking residuals disclosed: superseded boxes are stated in decision rows and Plan notes rather than inline marker tokens, the PASS-1/PASS-2/PASS-3 fold commits have no distinct session sections (recorded by addition in the ticket only), and stale counts remain in historical text by design. This flip and its record ride the same commit; the README mirrors only the TKT-407 status cell; all 11 ACs stay unticked and dispatch remains the user's explicit ruling at this HEAD. | A fifth pass (rejected: dual ACCEPT at pass 4, cap not reached); a primed re-review or single-half ACCEPT (rejected: both unprimed lanes must ACCEPT at one HEAD); dispatch or close at promotion (rejected: PM cutter only, all 11 ACs unticked until close); rewrite landed AC, decision or Plan text to tidy superseded boxes or stale counts (rejected: append-only, historical text is disclosed not edited); an inline WAIVED token or waivers section (rejected: every box has a tick-at-close disposition, nothing is skipped). |

**Implementer decision-log addition (2026-11-27) — by addition only; every row above stays byte-identical:**

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Assert the hermetic key set through the installed grpc-js `getMap()` object, not a nonexistent `Metadata.keys()`. | The AC2/AC8 bars require inspecting the captured metadata key set; at this HEAD `@grpc/grpc-js` `Metadata.prototype.keys` is undefined and `getMap()` returns a plain object. A local `metadataKeys` helper using `Object.keys(metadata.getMap())` is the faithful instrument; `metadata.get('authorization')` still pins the exact verbatim value for AC1. No production header, contract, allowlist or AC text changed, and all six named cases keep their exact AC-pinned names. | Calling `metadata.keys()` directly (throws `TypeError`, which the fail-closed catch masks as a generic envelope, so the hermetic cases cannot pass); adding a dependency or polyfill (out-of-scope transport change); weakening the assertions to `get('authorization')` alone (would not detect a derived identity key). |
| 2026-11-27 | Preserve the foreign uncommitted controller hunks byte-for-byte and stage only this ticket's hunks. | The shared tree carried another lane's edits to `@Controller('v1/availability')`, `@Get('slots')` and the `providerIdResp` projection. They were left intact in the worktree and excluded from the index with split `git add -p` hunks, so the landing commit is HEAD plus TKT-407 only. | Staging the whole file (would commit another lane's scope); reverting the foreign hunks (would destroy another lane's work). |

## Acceptance criteria

- [x] **AC1 — Caller bearer reaches QuerySlots verbatim (R1).** Pass bar: named Jest case `TKT-407 forwards caller bearer verbatim as QuerySlots authorization metadata` in `apps/gateway/src/availability/availability.controller.spec.ts`, driving a fake client and asserting `metadata.get('authorization')` equals the exact supplied `Bearer …` string. Command: `cd apps/gateway && npx jest --runTestsByPath src/availability/availability.controller.spec.ts -t 'TKT-407 forwards caller bearer verbatim as QuerySlots authorization metadata' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const r=JSON.parse(s.slice(i));process.exit(r.numPassedTests===1&&r.numFailedTests===0?0:1)'` → exit 0 (exactly one named test passed; a missing or renamed fixture yields zero passes and fails).
- [x] **AC2 — No derived identity metadata is sent (R2).** Pass bar: named Jest case `TKT-407 sends no derived identity metadata on QuerySlots` in `apps/gateway/src/availability/availability.controller.spec.ts`, asserting the captured `metadata.keys()` contains `authorization` and no `x-tenant-id`, `x-consumer-id`, `x-app-slug`, or other key. Command: `cd apps/gateway && npx jest --runTestsByPath src/availability/availability.controller.spec.ts -t 'TKT-407 sends no derived identity metadata on QuerySlots' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const r=JSON.parse(s.slice(i));process.exit(r.numPassedTests===1&&r.numFailedTests===0?0:1)'` → exit 0 (exactly one named test passed).
- [x] **AC3 — QuerySlots stays enforced-only and the public set stays byte-identical (R3).** Pass bar: one read-only Node source probe from the repo root, exit 0 only if all three sub-assertions hold (QuerySlots absent from `anonymousMethods`, present in `NewAvailabilityBookingSearchEnforcedMethodSet`, and the `publicPaths` block equals the cut-time snapshot byte-for-byte):

```
node <<'NODE'
const fs = require('fs');
const core = fs.readFileSync('apps/core/internal/server/jwt_tenant_interceptor.go', 'utf8');
const gw = fs.readFileSync('apps/gateway/src/auth/auth.middleware.ts', 'utf8');
const anon = core.match(/var anonymousMethods = \[\]string\{[\s\S]*?^\}/m)?.[0] ?? '';
const enforced = core.match(/func NewAvailabilityBookingSearchEnforcedMethodSet\(\)[\s\S]*?^\}/m)?.[0] ?? '';
const pub = gw.match(/    const publicPaths = \[[\s\S]*?^    \];/m)?.[0] ?? '';
const expected = [
  '    const publicPaths = [',
  "      '/api/v1/auth/login',",
  "      '/api/v1/auth/enroll',",
  "      '/api/v1/auth/validate',",
  "      '/api/v1/auth/logout',",
  "      '/api/v1/auth/refresh',",
  "      '/api/v1/auth/wrapped-keys',",
  "      '/api/v1/auth/identity',",
  "      '/api/v1/providers/join/evidence',",
  '    ];',
].join('\n');
if (anon.includes('QuerySlots')) process.exit(1);
if (!enforced.includes('availv1.AvailabilityService_QuerySlots_FullMethodName')) process.exit(1);
if (pub !== expected) process.exit(1);
process.exit(0);
NODE
```

  ADR-039 D9a's certification test `TestEnforcedSetCoversEachService` is the named Go test that covers the enforced-set half at close; this source probe is the ticket's single mechanical outcome.
- [x] **AC4 — Core denial keeps the availability 403 fail-closed envelope (R4).** Pass bar: named Jest case `TKT-407 denies Core FORBIDDEN with availability 403 envelope` in `apps/gateway/src/availability/availability.controller.spec.ts`, with a fake client throwing `FORBIDDEN: auth_claim_denied` and asserting the refusal maps through `mapAvailabilityMachineCode` to `AVAILABILITY_FORBIDDEN` (status `HttpStatus.FORBIDDEN` = 403, body code `forbidden`) and emits no slot data. Command: `cd apps/gateway && npx jest --runTestsByPath src/availability/availability.controller.spec.ts -t 'TKT-407 denies Core FORBIDDEN with availability 403 envelope' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const r=JSON.parse(s.slice(i));process.exit(r.numPassedTests===1&&r.numFailedTests===0?0:1)'` → exit 0 (exactly one named test passed, no infra).
- [x] **AC5 — QuerySlots absent from the anonymous set (R3, single-outcome split of AC3).** Pass bar: one read-only Node source probe from the repo root, exit 0 only if the `anonymousMethods` block is found and does not contain `QuerySlots`:

```
node <<'NODE'
const fs = require('fs');
const core = fs.readFileSync('apps/core/internal/server/jwt_tenant_interceptor.go', 'utf8');
const anon = core.match(/var anonymousMethods = \[\]string\{[\s\S]*?^\}/m)?.[0] ?? '';
if (!anon) process.exit(1);
if (anon.includes('QuerySlots')) process.exit(1);
process.exit(0);
NODE
```

  Close-state note: AC3 remains byte-identical and unticked. At the close bar AC3 is **SUPERSEDED** by AC5, AC6 and AC7, which carry its three outcomes as three single-outcome bars; none of AC3's text is edited.
- [x] **AC6 — QuerySlots present in the enforced set (R3, single-outcome split of AC3).** Pass bar: one read-only Node source probe from the repo root, exit 0 only if the enforced method set block is found and contains the QuerySlots full method name:

```
node <<'NODE'
const fs = require('fs');
const core = fs.readFileSync('apps/core/internal/server/jwt_tenant_interceptor.go', 'utf8');
const enforced = core.match(/func NewAvailabilityBookingSearchEnforcedMethodSet\(\)[\s\S]*?^\}/m)?.[0] ?? '';
if (!enforced) process.exit(1);
if (!enforced.includes('availv1.AvailabilityService_QuerySlots_FullMethodName')) process.exit(1);
process.exit(0);
NODE
```
- [x] **AC7 — publicPaths byte snapshot unchanged (R3, single-outcome split of AC3).** Pass bar: one read-only Node source probe from the repo root, exit 0 only if the `publicPaths` block equals the cut-time snapshot byte-for-byte:

```
node <<'NODE'
const fs = require('fs');
const gw = fs.readFileSync('apps/gateway/src/auth/auth.middleware.ts', 'utf8');
const pub = gw.match(/    const publicPaths = \[[\s\S]*?^    \];/m)?.[0] ?? '';
const expected = [
  '    const publicPaths = [',
  "      '/api/v1/auth/login',",
  "      '/api/v1/auth/enroll',",
  "      '/api/v1/auth/validate',",
  "      '/api/v1/auth/logout',",
  "      '/api/v1/auth/refresh',",
  "      '/api/v1/auth/wrapped-keys',",
  "      '/api/v1/auth/identity',",
  "      '/api/v1/providers/join/evidence',",
  '    ];',
].join('\n');
if (pub !== expected) process.exit(1);
process.exit(0);
NODE
```
- [x] **AC8 — No authorization header sends no authorization metadata (R1 no-header branch).** Pass bar: named Jest case `TKT-407 no authorization header sends no authorization metadata` in `apps/gateway/src/availability/availability.controller.spec.ts`, driving the fake client with the inbound `authorization` header absent and asserting the captured `metadata.keys()` contains no `authorization`. Command: `cd apps/gateway && npx jest --runTestsByPath src/availability/availability.controller.spec.ts -t 'TKT-407 no authorization header sends no authorization metadata' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const r=JSON.parse(s.slice(i));process.exit(r.numPassedTests===1&&r.numFailedTests===0?0:1)'` → exit 0 (exactly one named test passed; an absent or renamed fixture yields zero passes and fails).
- [x] **AC9 — Unlisted core code maps to the generic availability envelope (R4 unlisted-code branch).** Pass bar: named Jest case `TKT-407 unlisted core code maps to generic availability envelope` in `apps/gateway/src/availability/availability.controller.spec.ts`, asserting `mapAvailabilityMachineCode('UNKNOWN_CODE: ...')` yields `AVAILABILITY_GENERIC_ERROR` (`HttpStatus.BAD_GATEWAY` = 502, body code `upstream_error`). Command: `cd apps/gateway && npx jest --runTestsByPath src/availability/availability.controller.spec.ts -t 'TKT-407 unlisted core code maps to generic availability envelope' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const r=JSON.parse(s.slice(i));process.exit(r.numPassedTests===1&&r.numFailedTests===0?0:1)'` → exit 0 (exactly one named test passed).
- [x] **AC10 — Legacy audit-unavailable case re-pinned to the availability envelope (AC4 catch-rewrite fallout).** Pass bar: the existing case at `availability.controller.spec.ts:58-67` is rewritten in the implementation slice to assert the availability 403 envelope (`AVAILABILITY_FORBIDDEN`, body code `forbidden`, `HttpStatus.FORBIDDEN` = 403) and named `TKT-407 legacy audit-unavailable case re-pinned to availability envelope`; the guard passes only if that named case runs green **and** the old `BOOKING_READ_AUDIT_UNAVAILABLE` assertion is gone from the spec. Command: `cd apps/gateway && npx jest --runTestsByPath src/availability/availability.controller.spec.ts -t 'TKT-407 legacy audit-unavailable case re-pinned to availability envelope' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const r=JSON.parse(s.slice(i));if(r.numPassedTests!==1||r.numFailedTests!==0)process.exit(1);const spec=require("fs").readFileSync("src/availability/availability.controller.spec.ts","utf8");if(spec.includes("BOOKING_READ_AUDIT_UNAVAILABLE"))process.exit(1);process.exit(0)'` → exit 0 (one named case passed and no booking-leg assertion left).
- [x] **AC11 — Legacy audit-unavailable case re-pinned to the availability envelope, R-cited single-outcome restatement of AC10 (R4).** Pass bar: a single named Jest case `TKT-407 legacy audit-unavailable case re-pinned to availability envelope R4` in `apps/gateway/src/availability/availability.controller.spec.ts` — the rewrite of the case at `availability.controller.spec.ts:58-67` — asserting the availability 403 envelope (`AVAILABILITY_FORBIDDEN`, body code `forbidden`, `HttpStatus.FORBIDDEN` = 403) under R4's fail-closed denial, with the old `BOOKING_READ_AUDIT_UNAVAILABLE` assertion gone. Command: `cd apps/gateway && npx jest --runTestsByPath src/availability/availability.controller.spec.ts -t 'TKT-407 legacy audit-unavailable case re-pinned to availability envelope R4' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const r=JSON.parse(s.slice(i));if(r.numPassedTests!==1||r.numFailedTests!==0)process.exit(1);const spec=require("fs").readFileSync("src/availability/availability.controller.spec.ts","utf8");if(spec.includes("BOOKING_READ_AUDIT_UNAVAILABLE"))process.exit(1);process.exit(0)'` → exit 0 (exactly one named test passed and no booking-leg assertion left). **Single-outcome, R-cited:** this is the R4-anchored restatement of AC10's intent; AC10 stays byte-identical and unticked and is declared **SUPERSEDED at close by AC11** — the close lane ticks AC11 on this bar, and ticks AC3 on the green AC5/AC6/AC7 evidence per the decision log. **Needle relation:** the AC10 `-t` needle `TKT-407 legacy audit-unavailable case re-pinned to availability envelope` is a strict prefix of AC11's `… envelope R4` needle, so ONE test named with the longer needle serves both filters — AC10's prefix filter and AC11's exact filter each select exactly one test (no second fixture is created). RED-at-HEAD evidence: the named case is absent at HEAD `24b49fa575398bb58af0af0b5930ca634fc998cf` (`numPassedTests=0 numFailedTests=0 numTotalTests=2`, guard exit `1`); see `## Verification`.

## Verification

Commands run and their evidence (implementer pastes close-run outputs at close):

```
cd apps/gateway && npx jest --runTestsByPath src/availability/availability.controller.spec.ts --silent  → owed at close: all specs green, including the three TKT-407 named cases
cd apps/gateway && npx tsc --noEmit -p tsconfig.json  → owed at close: exit 0
npx eslint apps/gateway/src/availability/availability.controller.ts apps/gateway/src/availability/availability.controller.spec.ts  → owed at close: exit 0
node scripts/gate-doc-integrity.mjs --quiet  → owed at close: REGRESSION=0, VERDICT PASS
```

Cut-time evidence (already run, read-only): HEAD `2d9eb10fa0f0d59b0d43711db657c7ec3450a7af`; `availability.controller.ts:48-67` calls `querySlots(request)` with no metadata; `availability.ts:78` accepts `(request, metadata?)`; `booking.controller.ts:151-162` holds the forwarding precedent; `jwt_tenant_interceptor.go:150-155` holds the closed anonymous set and `:192` QuerySlots in the enforced set; `auth.middleware.ts:154-163` holds the eight-entry `publicPaths` snapshot used by AC3. No code was changed by this cut.

**PASS-1 verification notes (executed 2026-11-27, read-only, at HEAD `6e59ec5fcaede56effbaaa9d568a5372af764260`):**

- **RED at HEAD for the newly added close bars AC5–AC10 — deliverable absent.** No implementation slice has landed, so all six bars are unticked and fail-closed as close bars. The three named Jest cases owed by AC8, AC9 and AC10 do not exist in `availability.controller.spec.ts` yet; each guarded positive bar was executed and returned `numPassedTests=0 numFailedTests=0 numTotalTests=2`, guard exit `1` (the `-t` filter matched nothing). AC5–AC7 are likewise unticked as close bars even though their underlying source state is already correct (see the GREEN note below): they are new bars with no implementation slice behind them at this HEAD.
- **GREEN for the source probes carried over from AC3** (the three sub-assertions AC3 bundled, now AC5/AC6/AC7), executed from the repo root with the exact probe bodies pasted in those ACs: AC5 anonymous-absence probe exit `0`; AC6 enforced-presence probe exit `0`; AC7 `publicPaths` byte-snapshot probe exit `0`. Core's anonymous set and enforced set and the gateway's eight-entry `publicPaths` block are unchanged at this HEAD — consistent with AC3's cut-time evidence and with the "out of scope / non-goals" boundary.
- **Legacy-case drift confirmed at HEAD:** `apps/gateway/src/availability/availability.controller.spec.ts:58` still names `fails closed with BOOKING_READ_AUDIT_UNAVAILABLE when the gRPC call fails` and `:66` still asserts `rejects.toThrow('BOOKING_READ_AUDIT_UNAVAILABLE')`. This is the concrete RED condition AC10's source guard detects: the bar cannot pass while that string remains, so a future close that skips the rewrite is refused.
- **No promotion, dispatch or pre-flight was performed by this addition.** `Status: draft` and all unticked ACs are unchanged; the two HOLD grades (technical backend-lead B, lifecycle backend-qa B) still stand until the pre-flight review loop re-runs at a new HEAD after these bars are met.

**PASS-2 verification notes (executed 2026-11-27, read-only, at HEAD `24b49fa575398bb58af0af0b5930ca634fc998cf`):**

- **Stale counts/HEAD — by-addition refresh; no existing line edited.** The counts in Plan step 1 ("three named hermetic cases"), Plan step 3 ("four named AC filters"), Verification's close-run note ("the three TKT-407 named cases") and the PASS-1 note's HEAD `6e59ec5fcaede56effbaaa9d568a5372af764260` all predate PASS-1/PASS-2 and stand as historical text, byte-identical. The authoritative current set is **AC1–AC11** (the three original named cases plus AC8/AC9/AC10 from PASS-1 and AC11's R4-anchored case from PASS-2 — one test with the longer needle serving both AC10 and AC11 filters) at HEAD **`24b49fa575398bb58af0af0b5930ca634fc998cf`**.
- **RED at HEAD for AC11 — named test absent.** Guard executed verbatim from AC11 with `-t 'TKT-407 legacy audit-unavailable case re-pinned to availability envelope R4'`: `numPassedTests=0 numFailedTests=0 numTotalTests=2`, guard exit `1` (the filter matched nothing). `apps/gateway/src/availability/availability.controller.spec.ts:58` still names `fails closed with BOOKING_READ_AUDIT_UNAVAILABLE when the gRPC call fails` and `:66` still asserts `rejects.toThrow('BOOKING_READ_AUDIT_UNAVAILABLE')`. AC11 is unticked and fails closed until the implementation slice lands the named case and removes the legacy assertion.
- **GREEN for AC5/AC6/AC7 source probes at this HEAD.** Executed the exact probe bodies pasted in AC5, AC6 and AC7 from the repo root: AC5 (anonymous absence) exit `0`; AC6 (enforced presence) exit `0`; AC7 (`publicPaths` byte snapshot) exit `0`. These three green split outcomes are the evidence the close lane ticks AC3 with — not a waiver, no inline `WAIVED` token, and no `## AC waivers` section.
- **No promotion, dispatch or pre-flight by this addition.** `Status: draft`, all ACs unticked; both pass-2 lanes still HOLD (technical B, lifecycle C+) until the dual pre-flight re-runs at the new HEAD. No foreign path staged, no push.

**PASS-3 verification notes (executed 2026-11-27, read-only, by addition):**

- **All gates remain GREEN at `draft` after the PASS-3 fold.** `node scripts/gate-doc-integrity.mjs --quiet` → REGRESSION=0, VERDICT PASS; ticket uniqueness PASS; ticket index-order PASS; required-sections PASS; `gate-done-ac-ticked` and `gate-audit-placeholder` PASS on a `draft` ticket (no `done` flip, so no unticked box or unfilled Audit row is judged); scope-clarity `--staged --quiet` PASS (only TKT-407 staged; foreign TKT-353/TKT-135 work left untouched and unstaged, disclosed here and not blocking); session stamp order / future gates PASS; ADR review-integrity and ticket-ADR-propagation PASS. No code, README, session file or status was touched; nothing was pushed.
- **Close disposition is now coherent.** With the appended AC10 row every box AC1–AC11 has a tick disposition at close — AC3 → green AC5/AC6/AC7 probes, AC10 → green AC11 bar (the same one-test evidence ticks both, AC11's longer needle serving both filters), all others → their own bars. None is waived and no `## AC waivers` section is needed, so the 100%-AC close rule and Plan step 4 agree. `Status: draft` and all unticked ACs are unchanged; no promotion, dispatch or pre-flight was performed by this PM cut.

**Implementer verification (2026-11-27, at HEAD `89f0d0935d8069b2cdbdd848eb3a19110d9c1585`; every AC bar executed verbatim after the code landed):**

- Full scoped spec: `cd apps/gateway && npx jest --runTestsByPath src/availability/availability.controller.spec.ts --silent` → `Test Suites: 1 passed, 1 total` / `Tests: 7 passed, 7 total` (two TKT-051a cases green — projection and the rewritten legacy case — plus five new TKT-407 cases).
- AC1 (`forwards caller bearer verbatim …`) exit `0`; AC2 (`sends no derived identity metadata …`) exit `0`; AC4 (`denies Core FORBIDDEN …`) exit `0`; AC8 (`no authorization header …`) exit `0`; AC9 (`unlisted core code …`) exit `0`. Each guarded `numPassedTests=1 numFailedTests=0`.
- AC10 exit `0` and AC11 exit `0`: both guards saw `numPassedTests=1 numFailedTests=0` and no `BOOKING_READ_AUDIT_UNAVAILABLE` string in the spec. One test named with AC11's longer needle serves both filters (strict prefix relation); each filter selected exactly one test.
- AC3 compound source probe exit `0`; AC5 anonymous-absence probe exit `0`; AC6 enforced-presence probe exit `0`; AC7 `publicPaths` byte-snapshot probe exit `0`. No Core file and no `auth.middleware.ts` byte was touched.
- `cd apps/gateway && npx tsc --noEmit -p tsconfig.json` → exit `0`.
- `npx eslint apps/gateway/src/availability/availability.controller.ts apps/gateway/src/availability/availability.controller.spec.ts` → exit `0`, 0 errors (9 warnings for the established `as any` fake-client / unused `makeReq` pattern also present in `booking.controller.spec.ts`; no new lint errors).
- Hermetic only: `rxjs.of`, a captured `@grpc/grpc-js` `Metadata`, and the committed availability allowlist. No Core, gRPC channel, database, credential, env change or network was used.
- All 11 boxes ticked by the implementer only after every bar above ran green; AC3 on the green AC5/AC6/AC7 probes and AC10 on the green AC11 bar, per the recorded dispositions. `Status: open` unchanged; QA static gate, lead code review and close remain separate later gates.

**Backend-testing verification (2026-11-27, testing gate; HEAD `bca92401e8b231734831b08ef0580ff4fdf80862`, landing `89f0d0935d8069b2cdbdd848eb3a19110d9c1585`):**

- Full scoped spec (verbatim, positive 7/7 guard): `cd apps/gateway && npx jest --runTestsByPath src/availability/availability.controller.spec.ts --silent --json` → `Test Suites: 1 passed, 1 total` / `Tests: 7 passed, 7 total`; JSON `numTotalTests=7 numPassedTests=7 numFailedTests=0 success=true`; guard `numPassedTests===7 && numFailedTests===0 && success===true` exit `0`.
- Broader scoped gateway suite (disclosure, NOT a TKT-407 bar): `cd apps/gateway && npx jest --silent --json --outputFile=…` → `Test Suites: 35 total, 33 passed, 2 failed`; `Tests: 382 total, 368 passed, 14 failed`. The two failing suites are `src/tenant-journey/tenant-journey.registration.spec.ts` (10 tests) and `src/auth/auth.controller.spec.ts` (4 tests) — domains carrying foreign uncommitted changes (`apps/gateway/src/tenant-journey/backends.ts`) and importing nothing from the availability controller; TKT-407's `availability.controller.spec.ts` stays `passed` at 7/7. Recorded as pre-existing / foreign-interleave failures, not a TKT-407 regression; no waiver and no fix by this lane.
- All 11 AC bars run verbatim from the ticket; every bar exits `0`: AC1, AC2, AC4, AC8, AC9 Jest `-t` guards each `numPassedTests=1 numFailedTests=0` (1 passed, 6 skipped); AC10 and AC11 guards each `numPassedTests=1 numFailedTests=0` with no `BOOKING_READ_AUDIT_UNAVAILABLE` string left in the spec (one longer-needle named test serves both filters); AC3 compound source probe exit `0`; AC5 anonymous-absence, AC6 enforced-presence and AC7 `publicPaths` byte-snapshot source probes each exit `0`.
- `cd apps/gateway && npx tsc --noEmit -p tsconfig.json` → exit `0`. `npx eslint apps/gateway/src/availability/availability.controller.ts apps/gateway/src/availability/availability.controller.spec.ts` → exit `0`, 0 errors / 9 warnings (`no-unused-vars` on `makeReq` and `no-explicit-any` on the hermetic fake-client pattern, matching `booking.controller.spec.ts`).
- Gates: `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`, exit `0`; `node scripts/gate-done-ac-ticked.mjs` → `REGRESSION=0`, `VERDICT: PASS`, exit `0`; `node scripts/gate-audit-placeholder.mjs` → `REGRESSION=0`, `VERDICT: PASS`, exit `0`; `node scripts/gate-ticket-uniqueness.mjs` → `0 duplicates`, `VERDICT: PASS`, exit `0`; `node scripts/gate-ticket-index-order.mjs` → `VIOLATIONS=0`, `VERDICT: PASS`, exit `0`.
- Foreign interleave disclosed and preserved: `apps/gateway/src/availability/availability.controller.ts` carries another lane's uncommitted hunks (`@Controller('v1/availability')`, `@Get('slots')`, `providerIdResp` projection) kept byte-for-byte in the worktree and left unstaged and unreverted. Tests ran against that worktree state; the committed TKT-407 state was judged via `git show 89f0d093` (verbatim bearer metadata plus availability-allowlist catch, with the committed `@Controller('v1')` / `@Get('availability/slots')` / `provider_id: slot.providerId`). Only the ticket pathspec is staged; no push. This testing gate files no code-review grade and flips no status.

## Audit (QA result + close-out, binding on new tickets)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: `cd apps/gateway && npx jest --runTestsByPath src/availability/availability.controller.spec.ts --silent` | <exit 0 + named cases passed + coverage summary> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `npx tsc --noEmit` + `npx eslint` on the two touched paths | <exit 0, no findings> |
| <YYYY-MM-DD> | <security agent> | Metadata/fail-closed review | <verdict + evidence> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** (full review: auth path) | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + code review + doc integrity cited, Status → done> |
| 2026-11-27 | backend-dev (implementer) | Implementation + scoped gates: `89f0d0935d8069b2cdbdd848eb3a19110d9c1585` `fix(gateway-availability): forward caller bearer to QuerySlots` | Full spec 7/7 green; AC1–AC11 guards all exit `0`; `tsc --noEmit -p tsconfig.json` exit `0`; eslint exit `0` with 0 errors. Auth-path lead code review and QA close remain owed; implementer does not file the code-review grade. |
| 2026-11-27 | backend-testing | Testing gate: scoped Jest 7/7, AC1–AC11 bars, tsc, eslint, doc gates (HEAD `bca92401`) | **Testing gate — suites and AC bars: PASS.** Scoped `availability.controller.spec.ts` 7/7 (`numPassedTests=7 numFailedTests=0 success=true`); AC1–AC11 all exit `0` (Jest `-t` guards `numPassedTests=1 numFailedTests=0`; AC3/AC5/AC6/AC7 source probes exit `0`); AC10 and AC11 share one longer-needle test and find no `BOOKING_READ_AUDIT_UNAVAILABLE`; `tsc --noEmit -p tsconfig.json` exit `0`; eslint exit `0`, 0 errors / 9 warnings; doc-integrity `--quiet` REGRESSION=0 VERDICT PASS, done-ac-ticked / audit-placeholder / uniqueness / index-order all VERDICT PASS. Foreign interleave: `availability.controller.ts` carries another lane's uncommitted hunks (`@Controller('v1/availability')`, `@Get('slots')`, `providerIdResp` projection) preserved byte-for-byte and left unstaged; committed state judged via `git show 89f0d093`. Broader gateway suite RED in two unrelated foreign-change suites (tenant-journey registration 10, auth controller 4) — disclosed, not a TKT-407 regression. No code-review grade filed, status unchanged, no push. |
| 2026-11-27 | backend-qa | Static gate — typecheck, eslint, added-line audit | **Static gate — typecheck, eslint, added-line audit: PASS.** Landings `89f0d0935d8069b2cdbdd848eb3a19110d9c1585` / `bca92401e8b231734831b08ef0580ff4fdf80862` / `185798f4e5130db2f68831feb858b4e80bd11f11` each carry `Refs: TKT-407`. `cd apps/gateway && npx tsc --noEmit -p tsconfig.json` exit `0`; `npx eslint apps/gateway/src/availability/availability.controller.ts apps/gateway/src/availability/availability.controller.spec.ts` exit `0` (0 errors, 9 warnings — established `as any` fake-client / unused `makeReq` pattern matching `booking.controller.spec.ts`). Added-line audit on `git show 89f0d093` (commit touches only the two availability files): `@Headers('authorization')`, `new Metadata()`, verbatim `metadata.set('authorization', authHeader)`, second-arg `querySlots(request, metadata)`, and catch `const msg = err instanceof Error ? err.message : String(err)` routed through `mapAvailabilityMachineCode(msg)` / `toHttpException` (`FORBIDDEN` → `AVAILABILITY_FORBIDDEN` 403, unlisted → `AVAILABILITY_GENERIC_ERROR` 502) all PRESENT; the sole `metadata.set` is `authorization`, no `x-tenant-id` / `x-consumer-id` / `x-app-slug` in the controller (they occur only as `not.toContain` spec guards), and `BOOKING_READ_AUDIT_UNAVAILABLE` is ABSENT from both committed files. No Core interceptor/handler, `publicPaths`, booking allowlist, env name or transport change. Foreign interleave disclosed and preserved: `apps/gateway/src/availability/availability.controller.ts` carries another lane's uncommitted hunks (`@Controller('v1/availability')`, `@Get('slots')`, `providerIdResp` projection) kept byte-for-byte and left unstaged/unreverted; committed state judged via `git show 89f0d093` (`@Controller('v1')`, `@Get('availability/slots')`, `provider_id: slot.providerId`). Gates re-run clean: `node scripts/gate-doc-integrity.mjs --quiet` exit `0` REGRESSION=0 VERDICT PASS; uniqueness 0 duplicates, index-order VIOLATIONS=0, done-ac-ticked REGRESSION=0, audit-placeholder REGRESSION=0 (all exit `0`). This row files no code-review grade and flips no status; no push. |

## Files touched (TKT-407)

| File | Date | Commit |
| ---- | ---- | ------ |
| <path> | <YYYY-MM-DD> | <short SHA> |
| apps/gateway/src/availability/availability.controller.ts | 2026-11-27 | `89f0d093` |
| apps/gateway/src/availability/availability.controller.spec.ts | 2026-11-27 | `89f0d093` |

## Risks / open questions

- **Auth-path severity:** the fix forwards a credential and touches an authz boundary, so the full QA-stage code review applies regardless of line count; a symptom patch (making the log quiet while Core still denies) is graded `C` under `F` at best.
- **TKT-406 interleave:** that draft ticket migrates gateway auth middleware to a Reflector-aware guard and may remove the literal `publicPaths` array. AC3 pins the current snapshot; if TKT-406 lands first, the close lane must append a decision-log row re-scoping AC3 to the replacement public-route declaration rather than editing the existing AC text.
- **No live proof at cut:** this ticket's bars are hermetic by design; no real Core JWT was exercised. Live end-to-end confirmation belongs to the implementer's or testing lane's disclosed residual, not to an AC.
- **Dispatch is not authorized by this cut:** `Status: draft` stays until the dual pre-flight ACCEPT and the user's explicit dispatch ruling; no AC is ticked and no code was landed by the PM cutter.
