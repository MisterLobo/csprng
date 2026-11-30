<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-369a — bfcache/re-mount re-submit residual for the already-succeeded class — manual rehearsal evidence

- **Type:** task
- **Priority:** P4
- **Tags:** frontend, testing, security
- **Status:** draft
- **Responsible agent:** user (rehearsal owner) — frontend-lead co-owns the evidence review; no agent flips the ticket; the user closes it on their own word.
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); user (author of the evidence); frontend-lead (evidence review — read-only); devops-qa + doc-integrity FINAL — owed at close if any docs changed
- **Created:** 2026-11-16
- **Created at HEAD:** `d622ad09e52c9baa3d8b3638abf59fb29b615d2e` (2026-11-16, measuring at cut)

> **Priority justification (P4).** Residual evidence, born of the honest jsdom-expressibility cap in TKT-369 (AC6(b)); no defect is claimed or measured; the rehearsal is an observation, not a build. Not P3+ (no exposure), not P5+ (blocks closure-adjacent verification of TKT-369 if any closure-adjacent verifier asks for it; also the only source of live evidence on the rails the doc's §6.b names).

## Goal

Record live, user-run evidence that a browser back-navigation to `/tenant-onboard/payment` (post-save hand-off) + re-submit lands on the idempotent-completion path — **or** fails with a named capture set — for the already-succeeded class that TKT-369 ships. Nothing is fixed in this ticket; nothing is changed; this ticket records what is observed, once, in a **testmode** rehearsal venue **only**.

## Scope

In scope:
1. This ticket file only — the user pastes evidence into `## Evidence` cells, the rehearsal is a live browser session in testmode.

Out of scope (never part of this ticket):
1. No code changes anywhere (`apps/admin`, `apps/core`, ops rules — all untouched).
2. No Stripe/live-run configuration changes; no migration; no new venue.
3. Nothing in the TKT-369 build itself; the idempotent-completion code path is a black box here.

## Implementation details

- This is an evidence task, not a build. No agent implements anything. The user runs the rehearsal at the dev venue in Stripe testmode and pastes: (i) the devtools Network tab subset covering the re-submit; (ii) the page outcome (done banner, refusal class, or any second-subscription attempt observed).
- AC1 expected outcome: zero `subscriptions`-path calls after re-submit; page reaches `done`.
- If ANY second-subscription attempt is observed, AC2 requires capturing its timestamp + request id verbatim — the verdict is a finding, not a fix; this ticket does not repair.
- The jsdom cap this exists for: TKT-369's AC6(b) — the stale-mount restore of the Payment page cannot be expressed in the harness (`page.spec.tsx` mocks history/navigation).
- Venue discipline: testmode keys only; nothing on the durable cluster; mask-only evidence (no PAN, no amount, no email in pasted captures).

## Acceptance criteria

- [ ] **AC1 — rehearsal executed (user at the keyboard).** In testmode (Stripe test account bound to the venue key; venue = dev venue only): mount the page with a tenant that has an already-succeeded SetupIntent and its subscription anchor persisted; back-navigate from the organization page to `/tenant-onboard/payment?slug=…`; re-submit with the same (empty) form. **Expected:** the already-succeeded class fires; no second `subscription_create`/`activate` network call to Stripe (the user's browser devtools Network log lists zero `payment_intents.create`/`subscriptions` timestamps after re-submit) and the page reaches `done` without any card re-entry or second charge. **Paste:** the devtools Network tab (subset) + the page's UI outcome (done state banner or the refusal class rendered) as `## Evidence` cells in this ticket, or the honest verdict of the step with both outcomes documented in separate dated rows.
- [ ] **AC2 — negative capture (if observed).** If any network call to Stripe's subscriptions path fires (or any second charge lands), the verdict is recorded in this ticket **verbatim** with its timestamp, the Stripe request id, and the page state, tied to the TKT-369 ruling: no advance, no second subscription, no silent pass. If the observation is the expected idempotent outcome, this AC is trivially satisfied by the AC1 paste.
- [ ] **AC3 — no code changes.** This task is evidence-recording only; no path outside this ticket file is touched; `git status --short -- <everywhere else>` remains empty at close.

## Notes

- The jsdom residual this addresses is named at TKT-369 `## Notes` (AC6(b)): "jsdom cannot emulate the browser's history-restore of the stale mount faithfully" — the named rehearsal step is *"dressed rehearsal: navigate back from post-save hand-off with the same mounted client_secret; re-submit ⇒ the idempotent-completion path must fire; no second subscription fires; the ref count stays 1"*.
- The venue is testmode only; the timers and the tenant row are whatever the dev venue carries for this tenant's rehearsal id — this ticket does not authorize any change to the live run.
- Ownership of the final verdict and the close of this ticket is the **user's alone** (who runs the rehearsal); this ticket records outputs only — no verdict is authored by an agent.

## Verification

- [ ] Rehearsal run at the dev venue in **Stripe testmode** only (no live venue, no durable cluster), by the user at the keyboard.
- [ ] Evidence pasted into this ticket as dated `## Evidence` cells: (i) devtools Network subset for the re-submit (zero subscriptions-path calls expected); (ii) the page outcome (done banner / refusal class / any anomaly verbatim).
- [ ] `doc-integrity FINAL` exit 0 if any docs change beyond this ticket's own evidence cells at close; else record the ruling explicitly.
- [ ] No code change anywhere in the tree at any commit touching this ticket (`git diff --stat` empty on close commit).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | No gates owed at cut — evidence-recording only; if any docs change at close: doc-integrity FINAL exit 0 owed then | owed at close |
| (pending) | (pending) | Commit landing this ticket | owed at close |

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-16 | **Cut as TKT-369a (ruled by the user 2026-11-16: family letters assign in sequence from `a`; the dispatch vocabulary's inherited `b` was a AC6(b)-pairing artifact, not a deliberate skip) to house the AC6(b) residual from TKT-369** | The jsdom expressibility cap (browser-history restore of a stale mount) is named but cannot be cleared in the harness by any harness artefact; the residual needs one live rehearsal run to either dispel or diagnose. Without a ticket this defers silently — the alternative is TKT-369 closing with an undischarged named residual; not acceptable. | Muting the residual (rejected — named honestly in TKT-369 notes); holding TKT-369 open for it (rejected — independent from the build; evidence-only task); doing rehearsal-in-the-build (rejected — harness cap is a harness cap; never a reason to fake a venue). |
