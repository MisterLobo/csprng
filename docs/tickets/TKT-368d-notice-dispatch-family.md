<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-368d — Notice dispatch family (child of TKT-368)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead (dispatch pointer moves at dispatch)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); (pending) backend-dev (implementation); (pending) backend-testing; (pending) QA; (pending) backend-lead (code review, A floor); (pending) security (dispatch-gate review); (pending) closer
- **Created:** 2026-11-16
- **Parent:** [TKT-368 — Tenant grace-lifecycle Temporal family (ADR-011a)](TKT-368-tenant-grace-lifecycle-temporal-family.md)
- **Linked sessions:** `docs/sessions/2026-11-16.md`
- **Linked ADRs:** [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) (accepted; D6/D9/D11-(viii) binding) · [ADR-030](../adr/ADR-030-notification-subsystem.md) (**reviewed, NOT accepted** — the email carrier is cited; if ADR-030 changes at acceptance, the channel re-binds; acceptance is the user's alone; the anchors and fail-closed dispatch survive any re-bind) · [ADR-011](../adr/ADR-011-tenant-provisioning.md) (accepted) · [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) (banner surface row) · [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) (`:292`)
- **Linked tickets:** TKT-368a/368b/368c/368e/368f (siblings) · TKT-365 (catalogue family — banner adjacency only) · TKT-316h (draft)
- **Depends on:** TKT-368c (the anchor schedulers this dispatcher consumes) — **it must land first** (or its anchor seam, at dispatch's discretion, in the same family dispatch). **No dispatch until the user rules it.**

> **Priority justification (P3).** Enabling work on accepted decisions — the notices are ruled carriers of the lifecycle's human-facing contract; nothing ships until copy is certified and this lane dispatches. Not P2 (no tenant harmed by absence); not P4+ (ruled channels, named consumers).

## Goal

Two disjoint notice series exist and are fail-closed: **(1) the `past_due` series** — T+0 · T+7 · T+15 · T+27 · T+57 · T+87, anchored off T+0 (the `past_due` entry instant, dunning exhaustion when entry is from `waiting_for_payment`) — and **(2) the `waiting_for_payment` payment-request cadence series** — anchored at the payment-request event, day+1 first reminder ("no answer" class), spacing/count/threshold **explicitly unruled** (`product` at dispatch, **never here**), culminating at `past_due` entry, independent of series (1) — disjoint by construction (one anchor each: payment-request vs exhaustion), one anchor each, never flips state. Both series ride **closed channels only**: ADR-030 transactional email (`EmailSender`, `apps/core/internal/journey/email.go:53-54`) + the billing-surface banner — **no SMS, no push, no IM, no in-app-store promotion**. Any undeliverable notice ⇒ a `(tenant_id, notice-anchor, dispatch-verdict)` audit row + alert — **never a skip, never a silent drop, never a blocked timer**. **Notice bodies are legally uncertified — no strings exist anywhere in this ticket or its build; the dispatch gate refuses empty/placeholder/uncertified bodies fail-closed.**

## Background / context (measured at cut, 2026-11-16, HEAD `2db94b6c`)

- [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) accepted at `:5`. **D6 (six notices, binding):** T+0 (entry) · T+7 (first reminder) · T+15 (midpoint) · T+27 (pre-de-provision) · T+57 (pre-soft-delete) · T+87 (pre-purge) — channels closed: transactional email (ADR-030 MVP carrier, `docs/adr/ADR-030-notification-subsystem.md:151-152`, on the `EmailSender` seam `apps/core/internal/journey/email.go:53-54` — verified at cut) + **billing-surface banner** only. **No SMS/push/IM/in-app-store promotion.** Required-content shape (only): (a) a payment did not succeed; (b) lifecycle position + next anchored deadline (mask-only — no date arithmetic re-derived by the client); (c) consequence class of the next anchor; (d) reactivation path for the current leg; (e) where the tenant-admin confirms payment. **No amounts, no PAN, no strings pinned.**
- **D6 fail-closed at dispatch (binding):** an undeliverable notice — ESP refusal, unresolvable recipient, banner unservable — is **an alert, never a skip**; a missed notice is a paged event and an audit row, not a logged line; **notices never block the lifecycle timers**; the lifecycle never silently skips a notice.
- **Copy blocked (binding, sequencing ruling verbatim, 2026-11-14):** legal skipped — "notice copy remains uncertified; ADR does not unblock copy". **No string is ruled anywhere in ADR-011a and none may ship from this ticket.** Every body is owed by product against a legal certification that does not exist at HEAD; until it does, the six anchors (and this ticket's cadence series) are anchors with unrenderable bodies, and the dispatch gate refuses an empty or placeholder body (fail-closed — an uncertified or missing body is an alert, never a send of invented text).
- **The payment-request cadence (D11 (viii), binding):** the `waiting_for_payment` phase carries its own platform-side notice cadence, anchored at the **payment-request event** — never calendar boundaries, never "days since signup". First reminder lands **day+1 after the request** ("no answer" framing); spacing explicitly **not pinned**; subsequent reminders at product's chosen spacing; the series **culminates at `past_due` entry** and is **independent of** the T+0…T+87 series. Cadence values — spacing, count, threshold — **are product's to rule at dispatch; never in this ticket, never in the ADR**; the owner boundary is explicit: product owns the cadence at the consuming build, a **distinct row** from `D-Dunning-Cadence` (the Stripe-side exhaustion wiring) — the two are not to be merged.
- **Same discipline for both series (D6 + D11 (viii)):** same carriers; copy blocked until legal unskips; an undeliverable notice is an alert, never a skip; fail-closed at any unreadable precondition; **notices never flip state**; the two cadences stay disjoint by construction; **notices never gate or advance the lifecycle clocks** — a dead ESP never freezes or advances the machine.
- **Re-measured at cut:** no notice carrier exists at HEAD — no notification worker, no notice store, no reminder emitter wired for this purpose (ADR-030 `:60-70`); `EmailSender` exists as the delivery seam (interface + `NoopEmailSender` console-print default, explicitly never prod); the billing banner surface (the tenant-admin billing step's surface) exists as an ADR-041 D9-row surface — rendering/placement/dismissal are **not pinned by the ADR and are out of this ticket** (banner rendering is product/frontend work, not built here).
- **ADR-030 is `reviewed`, not accepted** (`:3`); acceptance is the user's alone (D-7). If ADR-030 is rejected or its email carrier changes at acceptance, the build re-binds the channel — **the anchors and the fail-closed dispatch rule survive the re-bind.**
- `waiting_for_payment` carries **no grace timer**; this series is a notice cadence, never a lifecycle clock — no enum, no dwell value, no threshold is minted here.

## Scope

- In scope:
  - **Series (1) — the `past_due` series:** consume the six anchor facts emitted by 368c (T+0/T+7/T+15/T+27/T+57/T+87); for each, dispatch transactional email (via the ADR-030 carrier bound at dispatch) + set/emit the billing-surface banner notice; audit `(tenant_id, notice-anchor, dispatch-verdict)`; undeliverable ⇒ alert + row, never a skip; never blocks the timer.
  - **Series (2) — the payment-request cadence:** anchor = the payment-request event fact (carrier named at dispatch — the payment-request fact is emitted by the lane that raises the request, ride-along or seam; never re-derived from Stripe directly here; corroborated per ADR-012a/ADR-011a D11); day+1 first reminder class; subsequent reminders at product's ruled spacing (ruling recorded at dispatch — **never invented here**; if product rules nothing at dispatch, the series ships with the day+1 anchor and all spacing `verify`-skipped, recorded, never defaulted); culminates at `past_due` entry (entry terminal for series (2) — no reminders after exhaustion; the T+0 notice of series (1) takes over); independent of series (1); never flips state; disjoint anchors by construction.
  - **Channels closed (both series):** ADR-030 transactional email + billing-surface banner only; **no SMS/push/IM/in-app-store promotion**; any addition requires a new ADR, never an amendment here.
  - **Fail-closed dispatch gate:** before any send, the gate asserts a **non-empty, non-placeholder, certified body** for the anchor; uncertified/missing/placeholder ⇒ **alert + refusal audit row, never a send**; undeliverable (ESP refusal/unresolvable recipient/banner unservable) ⇒ alert + `(tenant_id, notice-anchor, dispatch-verdict)` row; **never a skip, never a retry storm (bounded retry per the ADR-030 discipline measured at dispatch), never a block on timers**.
  - **Notices never flip state** — no path from this ticket to a lifecycle transition; the lifecycle advances only at the ADR-011a seams (368b/368c).
  - **One anchor each, disjoint by construction** — series (2) keys off payment-request; series (1) keys off exhaustion; no shared clock, no shared counter.
  - Audit rows mask-only per D9; row per dispatch verdict (sent/refused/undeliverable), never with body content.
- Out of scope / non-goals:
  - **Banner rendering** — product/frontend; this ticket emits the banner notice fact/carrier only (surface, placement, dismissal, interaction unpinned).
  - **Copy — all of it** — no subject, no body, no locale string, no placeholder text exists in this ticket; bodies land only behind legal certification, at a later ruling, in the product lane.
  - **In-app store promotion** — product Q2 call, out of ADR-011a entirely.
  - **SMS/push/IM** — rejected by ruling (D6).
  - **Any counter/dashboard beyond dispatch-verdict alerting** — deferred at altitude; only the alert seam and the audit row exist here.
  - **The timer family** — 368c owns anchors scheduling; this ticket dispatches.
  - **The `past_due` entry or any state flip** — corroborate, never flip (D2/ADR-012a).
  - `apps/web`/`apps/admin`/`apps/ops` edits; the payment bypass (`payment*.go`); Stripe artefacts; the banner surface.

<!-- SCOPE BOUNDARY RULE satisfied: consumed — 368c's anchor facts, the ADR-030 carrier (cited, never accepted), EmailSender (owner: the journey lane). Produced — two fail-closed notice series consumed by nobody (terminal side-effects); timers read nothing from here. -->

## Implementation details

- **Dispatcher shape (pinned):** one dispatcher per series, both behind a shared `NoticeDispatcher` seam bound at dispatch (the concrete ADR-030 email carrier + banner emitter); the seam is injected — no global/env-only send path; test fixtures fake it.
- **Dispatch gate (pinned, fail-closed):** `certifiedBody != empty && !placeholder(certifiedBody)` (placeholder class list fixed at dispatch; never defaulted to "send anyway") else refuse: alert + audit row `verdict=refused_uncertified_body`.
- **Recipient resolution (pinned):** recipient = the tenant's admin-class binding resolved at dispatch per the ADR-030 carrier discipline (never entered ad hoc; never PII in the audit row — `(tenant_id, anchor, verdict)` only).
- **Cadence (pinned):** series (2) — `firstReminder = paymentRequestAt + 24h` (day+1, UTC); `subsequent = product ruling` (recorded at dispatch; unruled ⇒ series holds at the day+1 anchor with everything past it `verify`-skipped and logged — never invented intervals); `terminal = past_due entry` (corroborated fact consumed read-only).
- **Disjointness (pinned):** series (1) slots key off `T0` recorded at `past_due` entry; series (2) keys off `paymentRequestAt`; a tenant in `waiting_for_payment` receives series (2) only; at exhaustion, series (2) terminates and series (1) begins at its T+0.
- **Retry (pinned):** bounded retry with backoff per the ADR-030 fail-closed discipline measured at dispatch; exhaustion ⇒ alert + row verdict=undeliverable; **no infinite retry, no drop**.
- **Audit (pinned):** one row per dispatch attempt with terminal verdict; `(tenant_id, notice-anchor, dispatch-verdict)`; mask-only; no body, no recipient, no amounts.
- **No strings (pinned):** every body/subject/template cell in the build is either empty-by-refusal or loaded from the certified-copy carrier named at dispatch; **this ticket commits no literal customer-facing string anywhere**.

## Plan

1. Dispatch intake: re-measure HEAD anchors (368c landed state; EmailSender; banner surface row; ADR-030 status); record product's cadence ruling (or its absence, verbatim) — dated rows.
2. Dispatcher seam + dispatch gate (certified-body refusal) + fixtures (empty/placeholder/uncertified ⇒ refuse + alert + row).
3. Series (1): consume six anchor facts; email + banner emits; audit; fail-closed fixtures.
4. Series (2): payment-request anchor; day+1; product-ruled spacing or held at day+1 with verify-skipped record; past_due-entry termination; disjointness fixtures.
5. Retry/alert/audit fixtures; notice-independence cross-check with 368c (timer proceeds under 100% dispatch failure).
6. QA gate (owner: backend-testing + QA + backend-lead + security review of the gate): suite + coverage ≥60% new logic; `go vet ./...`; staticcheck SA1019; backend-lead A-floor review; doc-integrity FINAL.
7. Lead close-out (owner: backend-lead): ACs ticked; SHAs in `## Audit`; `Status` flip in the close commit; parent map row flips with it.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-16 | **Cut as TKT-368d under the TKT-368 family; draft only; no dispatch; no strings anywhere** | The user's 2026-11-16 instruction cut the family as drafts; copy is legally uncertified (sequencing ruling verbatim); the dispatch gate refuses uncertified bodies by construction — this ticket can build the carrier and the gate, never the copy. | Pinning "reasonable default" copy (rejected: ships uncertified copy with ticket authority — the failure the ruling forecloses); blocking the ticket on legal forever (rejected: seam + gate build is honest and complete without bodies); dispatching with placeholder bodies (rejected: placeholder ⇒ refuse, per D6). |
| 2026-11-16 | **Two series, disjoint anchors, never merged; the payment-request cadence culminates at `past_due` entry; cadence values are product's at dispatch — never invented here** | D11 (viii) verbatim — one anchor each (payment-request vs exhaustion); independence by construction; the two are not merged with `D-Dunning-Cadence` (distinct rows, distinct owners). | One unified reminder schedule (rejected: collapses the two clocks; a dead ESP on one leg would silence both); pinning spacing/count/threshold at cut (rejected: never invented; product rules at dispatch); anchoring series (2) at first failed attempt (rejected: the anchor is the payment-request event, never failure telemetry). |
| 2026-11-16 | **Fail-closed dispatch only — undeliverable ⇒ alert + audit row, never a skip; notices never block or advance any timer; ADR-030 cited as reviewed-only — re-bind at acceptance survives anchors and fail-closed** | D6/D11 (viii) discipline; a dead ESP must not freeze de-provision; ADR-030's acceptance is the user's act and may re-bind the carrier — anchors and the refusal discipline are carrier-independent. | Fail-open skip (rejected: a missed notice is a paged event, never a logged line); blocking timers on dispatch failure (rejected: anchor≠dispatcher; independence is the design); treating ADR-030 as accepted at cut (rejected: it is `reviewed`; acceptance is the user's alone). |
| 2026-11-16 | **Channels closed: ADR-030 transactional email + billing-surface banner; no SMS/push/IM/in-app-store promotion; banner rendering stays out** | D6 verbatim — channels are closed; the banner's rendering is product/frontend work, not this lane; the in-app store is a product Q2 call, out of ADR-011a. | Adding SMS "as a fallback channel" (rejected: ruled out; needs a new ADR); building the banner UI here (rejected: surface unpinned; product/frontend lane); building counters/dashboards (rejected: deferred at altitude; dispatch-verdict alerting only). |

## Acceptance criteria

- [ ] **AC1 — Dispatch gate refuses uncertified bodies.** Pass bar: fixtures — empty body ⇒ refuse + alert + `refused_uncertified_body` row; placeholder body (fixed class list) ⇒ same; certified-body-absent ⇒ no send attempted (fake ESP records zero calls).
- [ ] **AC2 — Series (1) dispatches the six anchors; never on a timer itself.** Pass bar: with mocked anchor facts (T+0/T+7/T+15/T+27/T+57/T+87), each fires email + banner emit; audit row per anchor; this file's diff contains zero timer/clock constructions (`grep -inE 'Sleep|schedule|ticker|cron' <this ticket's files>` ⇒ zero hits).
- [ ] **AC3 — Series (2) anchored at payment-request; day+1 first; terminal at `past_due` entry; product-ruled spacing recorded.** Pass bar: fixture — paymentRequestAt + 24h ⇒ one reminder; at `past_due` entry ⇒ series (2) emits nothing further; spacing fixture matches the dispatch-recorded product ruling verbatim (or the held-at-day+1 verify-skip posture is recorded verbatim if product ruled nothing).
- [ ] **AC4 — Disjointness by construction.** Pass bar: fixtures show no code path where a series (2) send occurs for a tenant in `past_due`, and no series (1) send before exhaustion; the two anchors are independent keys in the dispatcher.
- [ ] **AC5 — Notices never flip state.** Pass bar: `grep -rinE 'AllowedTransitions|StatusPastDue|StatusSuspended|applyTransition|flip' <this ticket's files>` ⇒ zero hits; a fixture running full dispatch of both series leaves machine state untouched.
- [ ] **AC6 — Notices never block timers.** Pass bar: cross-check fixture with the 368c seam — 100% dispatch failure ⇒ anchor consumption (and the timers' receipt of the fact) unaffected; pass documented in the close evidence alongside 368c's AC6.
- [ ] **AC7 — Undeliverable ⇒ alert + row, never a skip.** Pass bar: fake ESP refusing 100% ⇒ per-anchor alert fired + `undeliverable` verdict rows; zero drops without a row; bounded retry observed (fixture ends at the ruled bound).
- [ ] **AC8 — Channels closed.** Pass bar: `grep -rinE 'sms|push|im\b|in.?app.?store|notif.*store' <this ticket's files>` ⇒ zero hits (comment citations of the rejection acceptable, never a channel); only the email carrier seam + banner emitter seam are referenced.
- [ ] **AC9 — Audit mask-only, one row per dispatch verdict.** Pass bar: row fixtures per verdict class; zero substrings `pan|amount|email@|@|invoice|subscription_id|body|subject` in any emitted row (the recipient never rides the row).
- [ ] **AC10 — No strings committed.** Pass bar: `git diff <base>..HEAD` over the ticket's files contains no customer-facing literal (reviewer scan for full sentences ≥ 6 words ending in punctuation); every body cell is empty-by-refusal or loaded from the certified-copy carrier named at dispatch.
- [ ] **AC11 — Gates exit 0** (doc-integrity; uniqueness; scope-clarity `--staged`; `go vet`; staticcheck SA1019; coverage ≥60% new logic; backend-lead A-floor review; security review of the dispatch gate filed in `## Audit`). Pasted.
- [ ] **AC12 — ADR-030 posture honest.** Pass bar: the close evidence names ADR-030's status at close (`reviewed`, or `accepted` if the user acted) and quotes the D-7 row; if accepted-and-changed, the re-bind is recorded verbatim.

## AC waivers

None — draft ticket; no AC is ticked.

## Verify at dispatch (all `verify`-tagged)

1. Product's cadence ruling for series (2) — verbatim, at dispatch; absent ⇒ held at day+1 with a recorded verify-skip, never invented.
2. The certified-copy carrier's existence — if legal has not certified, the gate stays closed and the ticket ships the seam only; recorded verbatim.
3. 368c landed state; the anchor-fact carrier format (jointly named with 368c's dispatch, never improvised).
4. ADR-030 status at dispatch (`reviewed`/`accepted`) and the email carrier's concrete binding (`EmailSender` implementation) — measured, never assumed.
5. The banner notice fact/carrier 368d emits (payload shape, placement contract pointer) — named at dispatch with product/frontend, never defaulted.
6. Retry bound per the ADR-030 discipline — measured at dispatch.
7. The payment-request fact's source lane and its corroboration law (ADR-011a D11 / ADR-012a) — measured at dispatch.
8. Recipient-resolution rule for the admin-class binding — named at dispatch; never ad-hoc.

## Verification

Owed at close; nothing has been run yet (draft). Commands owed in gate order: package suite with coverage ≥60%; `go vet ./...`; `go tool staticcheck -checks SA1019 <touched packages>`; doc-integrity; uniqueness; scope-clarity `--staged`; backend-lead A-floor review; security gate review. Evidence pastes here and in `## Audit`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | QA gate: package suite + coverage | owed at dispatch |
| (pending) | (pending) | Static gate: `go vet ./...` + staticcheck SA1019 | owed at dispatch |
| (pending) | (pending) | **Code review (QA stage) — grade pending** | owed; `A` floor; backend-lead only |
| (pending) | (pending) | **Security review: dispatch gate (certified-body refusal; recipient hygiene; audit mask-only) — verdict pending** | owed; no verdict issued from this draft |
| (pending) | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | owed; exit 0 |
| (pending) | (pending) | Close verdict + commits | owed; `Status` flips only in the close commit |

## Files touched (TKT-368d)

| File | Change | Commit |
| ---- | ------ | ------ |
| `apps/core/internal/journey/<notice dispatcher files>.go` (NEW) | dispatch gate + two series behind the seam | pending |
| `apps/core/internal/journey/*_test.go` | gate/series/disjointness/fail-closed fixtures | pending |
| this file + `docs/tickets/README.md` + session log | lifecycle rows per gate | as landed |

## Risks / open questions

- **R1 — Copy never gets certified.** The gate stays closed forever; the seam remains complete, tested, and refusing — that is the designed fail-closed steady state, never a workaround license.
- **R2 — Product rules series (2) spacing generously.** Values ruled are values used; the ticket carries no opinion and no recommendation on spacing.
- **R3 — ADR-030 re-binds at acceptance.** Carrier re-bind recorded; anchors and fail-closed dispatch survive; 368d re-measures at its dispatch.
- **R4 — Banner carrier never materialises.** The banner emit fails undeliverable ⇒ alert + row; the email leg proceeds; independence between the two channel legs is fail-closed per leg.
- **R5 — Series conflation by a future lane.** The disjointness fixtures (AC4) and the "one anchor each" pin are the guard; any merge is a defect.

## Honesty constraints (restated from the cut — binding on this ticket)

- ADR-011a accepted ≠ build authorised; `draft` until pre-flight ACCEPT plus the user's dispatch ruling.
- No AC is ticked at cut; **no string exists in this ticket or its future build without legal certification and a product ruling.**
- ADR-030 is `reviewed`, not accepted; acceptance is the user's alone.
- Notices never flip state, never block timers, never skip silently.
- Channels are closed; additions require a new ADR, never an amendment here.
- Every `verify`-tagged row is unproven until its owner/trigger discharges it.

## Refs

- [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) · [ADR-030](../adr/ADR-030-notification-subsystem.md) (reviewed-only) · [ADR-011](../adr/ADR-011-tenant-provisioning.md) · [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) · [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) · [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) · [TKT-368](TKT-368-tenant-grace-lifecycle-temporal-family.md) · [TKT-368c](TKT-368c-lifecycle-sweep-timers.md) · `apps/core/internal/journey/email.go:53-54` · `apps/core/migrations/000019_platform_audit_log.up.sql:26` · `docs/sessions/2026-11-16.md` · `docs/tickets/README.md`
