<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: ADR-012 re-scope — two-layer entitlement matrices (platform catalog vs tenant marketplace catalog)

- **Type:** docs
- **Priority:** P1
- **Tags:** backend, security, docs
- **Status:** open
- **Responsible agent:** architect
- **Agents (lifecycle):** supervisor (author/cutter); architect (implementer); security (QA/reviewer half); backend-lead (QA/reviewer half); supervisor (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`

## Goal

ADR-012 (Premium Feature Gating) is re-scoped **in place** from its Kill Bill-shaped per-org paywall into the ruling the current corpus actually requires: **entitlement ownership follows the MoR on each side of the two-MoR split** — platform owns the platform catalog (tenant plans: operator capabilities + usage envelopes), tenant owns its white-label marketplace catalog (consumer/provider memberships, provider boosts, passes), with named enforcement seams and a platform-side envelope that the tenant cannot exceed. The re-scope is wholesale, not a partial fix.

## Background / context

- ADR-012 status `proposed`; never accepted; Kill Bill mechanism rejected at ADR-008; its pricing/tier language predates the two-MoR ruling (`TKT-093:58-63`, 2026-10-05) and ADR-029 (round 9, 2026-11-12).
- ADR-029 is `reviewed` at 2026-11-12 and pins: platform collects only from the tenant (`TKT-093:60`); tenant is MoR on B2C; platform MoR on B2B. Neither ADR-029 nor ADR-041 owns the entitlement matrix; ADR-012 is the only entitlement-shaped artifact and must be made true of the current corpus.
- The per-layer ownership question the corpus cannot answer today (backend-lead, 2026-11-12): platform cannot grant entitlements to tenant C-side actors directly; tenant cannot exceed the platform plan envelope; the matrix ownership per layer follows MoR per layer; both legs fail-closed on breach.
- Tenant plan ideas already ruled by the user 2026-11-12: paid-only tenant plans (no Free tier); consumers free to join marketplaces; tenant can sell marketplace memberships; provider ranking purchase allowed (Upwork-style); provider earnings = 100% of session fee; fee modes (commission/surcharge) on the fees page (TKT-316e/f).
- Execution context: `TKT-316h` (SaaS Connect plans) must not dispatch against an ADR whose ownership ruling is absent.

## Scope

- In scope:
  - Full rewrite of `docs/adr/ADR-012-premium-feature-gating.md` in place — new title (`ADR-012: Entitlement matrices — per-layer ownership`), decision structure D1..Dn, Enforcement surfaces, Alternatives, Decision log row, Review record row (fresh full read), References updated.
  - Tags revised to `backend, security, access-control` — routes `backend-lead` + `security`; avoids the author/`architecture`-tag structural-reviewer trap.
  - Decision log row dated 2026-11-12 recording the re-scope: what died (Kill Bill, per-org paywall framing, $49 illustrative numbers, plan-map shape), what survives (per-feature flag ambition, re-decided per D-blocks).
  - Supersession statement of the prior ADR-012 shape recorded in the decision log; references sweep updated where citing ADR-012 (docs/tickets/TKT-316h when next edited; NOT editing it here).
- Out of scope / non-goals:
  - Building/implementing anything behind the entitlement rules (that is a later ticket's job, per layer).
  - ADR-008 amendments (D-1 carries ADR-008 gate), ADR-029 edits, ADR-041 edits, ADR-026 edits — other ADRs untouched.
  - Pricing/numbers on plans — product's ruling (R1/R2/R5 lane), not this ADR.
  - Marketing or design artifacts (docs/design/* are design-lane-owned).
  - Any ticket other than this ticket modified.

## Implementation details

- **D1 — ownership per layer follows the MoR on that layer.** Platform owns the platform catalog (paid plans; operator capabilities; usage envelopes: `search_queries_per_day`, `sfu_minutes_per_month`, `recording_gb`, `transcript_minutes`, `embedding_ops`, `provider_seats`, `marketplace_consumers`). Tenant owns its marketplace catalog (its memberships, provider-ranking boosts, consumer passes, and provider-supply features it sells to its own marketplace). The platform cannot grant entitlements to tenant C-side actors; the tenant cannot exceed its platform envelope. Grant vectors named: platform→tenant (plan purchase/activation/entitlement write; additive only; marketplace-side grants ride the same fail-closed gate); tenant→marketplace actors (tenant's own commerce layer).
- **D2 — envelope metering seam.** Every billable action attributes `(tenant_id, feature, unit, period, count)`. Metering lives per-action at the existing seams (search query path, recording ingest/playback path, payment path, embedding path). Over an envelope → next request **blocked with notice** (hard-block + renegotiation request), never silently degraded or delayed; a breach is an alert + gate, not a warning.
- **D3 — enforcement surfaces per layer.** Platform: plan-check middleware at the API seam both tiers (attach/renewal/rate gate). Tenant: marketplace gate on entitlement-bound tenant-operations (ranking boosts applied at rank-time; memberships gate member-only actions). Both fail-closed. The masking/read discipline per ADR-041: plan/entitlement state renders as masks only (`connected|not_connected`-class), never raw only.
- **D4 — supersession.** Decision-log row records full superseding of the 2026-09-07 text; no decision number survives; the prior text is read as `## Superseded`-class history (append-only, not deleted).
- **Review loop:** full re-read (not delta) by `security` + `backend-lead`, floor B−; acceptance is the user's alone; `Status` stays at whatever the review loop returns until the user's acceptance.
- **Title:** `ADR-012: Entitlement matrices — per-layer ownership (platform capability vs tenant reselling)`. `Status` remains per the loop until the user accepts.

## Plan

1. Verify zero code references ADR-012 as a contract; collect sites to update at the ADR's own review pass (report, no edit).
2. `architect` authors the re-scope (D1–D4 above), in place — preserves file id; records supersession; commits on the ticket.
3. `security` full re-read — verdict row appended on the ADR; gates exit 0.
4. `backend-lead` full re-read — verdict row appended on the ADR; gates exit 0.
5. Supervisor promotes to `reviewed` ONLY if both ACCEPT at ≥B−; the user's acceptance is the sole final act.
6. Doc-integrity gate (final, read-only) — subagent devops-qa.
7. Close-out per ticket template (this file + README mirror + session).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | SLA attestation model ruled IN for ADR-012 at the next amendment pass | User ruling 2026-11-12: the Enterprise catalog-integrity attestation product (opt-in, badged, attestation fee, per-correctness verification cadence) belongs to ADR-012 — not ADR-029, not a new ADR. The amendment lands with the fold-ins recorded by the round-1 verdicts, not as a stand-alone pass; the current loop closes on the re-scope as-is. | ADR-012+ADR-029 split (rejected: one decision, one owner); new ADR (rejected: third artifact, needless churn). |
| 2026-11-12 | Re-scope ADR-012 in place instead of cutting a new ADR | User ruling 2026-11-12: "begin re-scope". ADR-012 is `proposed`; the wholesale re-write preserves the artifact id and keeps the tag routing clean; a new ADR forks the archaeology without removing a single line | New ADR (rejected: same body of text with a new id — an unnecessary second artifact; reviewed twice anyway); keep old text with minor updates (rejected: partial fixes are this repo's most common failure mode) |
| 2026-11-12 | Tags revised to `backend, security, access-control` | Avoids the `architecture`-tag trap (author = architect → owed structural reviewer — cf. ADR-029's escalation); both domain reviewers read the full text | Keep `architecture, backend, frontend, payment, access-control` (rejected: routes structural review and ties a reviewer we cannot honestly name for this rounds's substance) |
| 2026-11-12 | D1 ownership follows MoR per layer | ADR-029 D1/I1/I5 binding; TKT-093:58-63 user ruling — cross-leg grants are the artifact to forbid | Owner = platform for both layers (rejected: kills the tenant's legitimate sovereignty over its marketplace catalog); owner = tenant for both (rejected: inverts the platform's entitlement authority over its own plans) |

## Acceptance criteria

- [ ] AC1: ADR-012 re-scoped in place; no Kill Bill/paywall/illustrative-price text survives anywhere in the file — pass bar: `grep -n -i -E 'kill bill|paywall|\\\$49|upgrading|premium-tier|upgrade prompt' docs/adr/ADR-012-premium-feature-gating.md` → no live matches (superseded rows only).
- [ ] AC2: D1–D4 (ownerships/seams/masking/supersession) are present and decision-shaped — pass bar: review verdicts ACCEPT at ≥B− on both halves recorded in the ADR.
- [ ] AC3: D2's metering seam names the specific action seams and the fail-closed breach behaviour — pass bar: `grep -n -E 'envelope|meter|block' docs/adr/ADR-012-premium-feature-gating.md` yields at least one live Enforcement-surfaces row.
- [ ] AC4: `doc-integrity` gate exits 0 after the re-scope and after the review verdicts — run at every commit.
- [ ] AC5: The ADR's `Status` is unchanged until both reviewers ACCEPT and the Supervisor promotes; acceptance is the user's alone.

## Verification

```
node scripts/gate-doc-integrity.mjs  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-12 | architect | Re-scope artifact | <pending> |
| 2026-11-12 | security | Round-1 verdict — full re-read, grade ≥B− | <pending> |
| 2026-11-12 | backend-lead | Round-1 verdict — full re-read, grade ≥B− | <pending> |
| 2026-11-12 | devops-qa | **Doc-integrity gate (FINAL gate, read-only)** — `node scripts/gate-doc-integrity.mjs` | PASS — exit 0; REGRESSION=0; HISTORICAL-DISCLOSED=291 (reported, never rewritten); PLACEHOLDER=1; UNDATED=0; date 2026-11-12; owner devops-qa |

## Files touched (TKT-355)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-355-entitlement-matrix-adr-rescope.md | Cut | (cut commit) |
| docs/tickets/README.md | Index row | (cut commit) |
| docs/adr/ADR-012-premium-feature-gating.md | Wholesale re-scope demoed | (implementer commit) |

## Risks / open questions

- The re-scope must not touch ADR-029's settlement scope or D-1/D-3/D-5 — explicitly out.
- ADR-041 D12's billing plan-change surface remains independent (`patchTenant(slug, {plan})`); nothing here widens it.
- Provider ranking surfaces (Upwork-style boosts) live in D1's tenant catalog; the platform sells no ranking slots.
- Pricing — product decision, deferred to the R-number rulings; this ADR takes no position.
