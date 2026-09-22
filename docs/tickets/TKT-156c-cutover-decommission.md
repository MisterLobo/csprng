# Ticket: Payments cutover + dev-fake decommission

- **Type:** feature
- **Tags:** backend, devops
- **Status:** draft
- **Responsible agent:** backend-lead
- **Created:** 2026-09-23
- **Depends on:** `docs/tickets/TKT-156b-stripe-adapter-live.md` (live-tested adapter + dedup table), `docs/tickets/TKT-156-payment-live-money-movement.md` (parent sequencing)
- **Linked sessions:** `docs/sessions/2026-09-23.md`

## Goal

Live Stripe traffic is cut over deliberately — announced, monitored, and reversible — then the dev-fake is deleted so no stub code path can ever serve production: secrets rotated in, contract suite green against live-testmode, prod boot-gated on live config, first live transaction verified, rollback plan proven.

## Background / context

156a built the port + fake; 156b proved the adapter against Stripe testmode in staging. What remains is the highest-blast-radius step: pointing production at real funds and removing the fake so thoroughly that silent fallback is impossible. The parent explicitly forbids silent cutover.

## Scope

- In scope:
  - Credential/secret rotation-in (live keys via platform secret store; testmode keys retired from staging-active use per plan).
  - Contract-suite green against live-testmode immediately pre-cutover.
  - Stub decommissioning: delete the tag-gated dev-fake code path (not just its env selection).
  - Prod boot refusal without complete live config (fail-closed).
  - First-live-transaction verification (authorize → capture → settle trace) + rollback plan (key revocation, traffic revert, reconciliation query).
  - Announced, monitored cutover (window, watchers, metrics/alerts armed).
- Out of scope / non-goals:
  - Adapter behavior changes (156b owns the adapter; bugs found here file follow-ups, they do not expand this ticket).
  - Subscription/tax/FX (still deferred).

## Plan

1. Rotate live secrets into the platform store; verify staging-testmode suite green on the final pre-cutover build.
2. Announce cutover (window, owner, watchers, abort criteria); arm alerts (webhook failure rate, capture/refund error rate, payout-hold depth).
3. Cut over production traffic; verify first live transaction end-to-end (PI authorize → capture → HELD → settlement trace) with amounts reconciled against Stripe dashboard.
4. Delete the dev-fake implementation + its build tag + selection branch; prod boot asserts `PAYMENTS_BACKEND=stripe` with complete live config or refuses to start.
5. Prove rollback: revocation + revert procedure documented and dry-run (or exercised if the cutover aborts); reconciliation query covers in-flight intents across the window.
6. Close parent TKT-156 on this ticket's completion.

## Decision log (reasoning required)

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-09-23 | Delete the fake, don't just disable it | Dead vendor-mimicking code next to live money flow is a confusion and resurrection risk; deletion is the only proof it cannot serve prod | Env-disable only (rejected: one misconfig re-arms a fake that mints `fake_` refs into live flows) |
| 2026-09-23 | Prod refuses boot without live config (fail-closed) | A payments service that starts degraded silently captures no deposits while reporting healthy; loud refusal routes to rollback, not to silent loss | Warn-and-run degraded (rejected: silent money loss) |
| 2026-09-23 | Announced + monitored + reversible cutover with abort criteria | First-funds risk is unbounded without a defined abort; pre-armed alerts + reconciliation make "revert or proceed" a 5-minute decision | Silent flip / big-bang without abort bar (rejected: undetectable partial failure) |

## Acceptance criteria

- [ ] Live secrets rotated in via platform store; no live key ever in repo, logs, or chat artifacts (grep-verified).
- [ ] Contract suite green against live-testmode on the exact cutover build.
- [ ] Cutover announced in advance (window + owner + watchers + abort criteria recorded in this ticket before the flip).
- [ ] First live transaction verified end-to-end with Stripe-dashboard reconciliation (IDs + amounts cited in Verification).
- [ ] Dev-fake code path deleted (files + tag + selection branch); tree greps clean for `devfake` / `fake_` minting outside historical tests.
- [ ] Prod boot without complete live config exits non-zero with an actionable error (tested).
- [ ] Rollback plan documented AND dry-run: revocation steps, traffic revert, in-flight reconciliation query; abort criteria would have triggered rollback within the window.
- [ ] Monitoring armed through the window (webhook failures, capture/refund errors, payout holds) with evidence linked.
- [ ] QA gate: `go test ./...` green + `go vet ./...` clean + coverage ≥60% for touched `internal/` packages (post-deletion tree).
- [ ] Schema: no new tables expected; if any cutover-driven schema need appears, Go-first chain applies (cite `docs/architecture/migration-policy.md`).

## Verification

<Pre-cutover suite output; cutover announcement ref; first-live-transaction IDs + dashboard reconciliation; deletion diff stat + clean greps; boot-refusal log; rollback dry-run evidence; monitoring snapshots.>

## Risks / open questions

- In-flight PaymentIntents straddling the cutover window need the reconciliation query to be exact — draft it against testmode data before the window.
- Secret-store choice (OpenBao KVv2 vs env-injected) must match platform convention; confirm with devops before rotation day.
- Dispute/payout paths verified in testmode may behave differently with real funds velocity — heightened watch on payout-hold depth for the first settlement batch.
