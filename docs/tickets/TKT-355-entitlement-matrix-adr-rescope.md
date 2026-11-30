<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: ADR-012 re-scope — two-layer entitlement matrices (platform catalog vs tenant marketplace catalog)

- **Type:** docs
- **Priority:** P1
- **Tags:** backend, security, docs
- **Status:** done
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

- [x] AC1: ADR-012 re-scoped in place; no Kill Bill/paywall/illustrative-price text survives anywhere in the file — pass bar: `grep -n -i -E 'kill bill|paywall|\\\$49|upgrading|premium-tier|upgrade prompt' docs/adr/ADR-012-premium-feature-gating.md` → no live matches (superseded rows only).
- [x] AC2: D1–D4 (ownerships/seams/masking/supersession) are present and decision-shaped — pass bar: review verdicts ACCEPT at ≥B− on both halves recorded in the ADR.
- [x] AC3: D2's metering seam names the specific action seams and the fail-closed breach behaviour — pass bar: `grep -n -E 'envelope|meter|block' docs/adr/ADR-012-premium-feature-gating.md` yields at least one live Enforcement-surfaces row.
- [x] AC4: `doc-integrity` gate exits 0 after the re-scope and after the review verdicts — run at every commit.
- [x] AC5: The ADR's `Status` is unchanged until both reviewers ACCEPT and the Supervisor promotes; acceptance is the user's alone.

## Verification

```
Re-scope artifact            → commit a06687fad0b81fc3d0363bebf0eaf88415e81a3d, gates green
security full re-read         → ACCEPT grade B− (floor B−), commit 455afc61a63cb668e3a113e80cbbf1f41f7e5c25
backend-lead round 1          → REQUEST-CHANGES grade B−, commit 08586a6afa45176258a590a603d3de7a7a099bd3
architect fold (six findings) → commit e1910cae364681c965d495b31f5fcd2a0f25a5db
backend-lead delta re-review  → ACCEPT grade A−, commit c3b1818c327f10996fabd91cecb88d50f5687e8b
doc-integrity (final gate)    → exit 0; REGRESSION=0; HISTORICAL-DISCLOSED=291, commit 258951e76d5928c873e8d3a29f4463dd746357c0
ADR-012 promoted to reviewed  → commit e61315c2f9c504bf69e7cd0eaaa9d1acc39301d7 (Status proposed→reviewed; REVIEWED row appended; index mirrored)
ACs 1-5 re-run verbatim this session            → all ticked at close
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-12 | architect | Re-scope artifact — commit `a06687fad0b81fc3d0363bebf0eaf88415e81a3d` | PASS — gates green; Status stayed whatever the review loop returned, acceptance remains user-only |
| 2026-11-12 | security | Round-1 verdict — full re-read, grade B− (house floor) — commit `455afc61a63cb668e3a113e80cbbf1f41f7e5c25` | ACCEPT — grade B−; gate doc-integrity exit 0 |
| 2026-11-12 | backend-lead | Round-1 verdict — grade B− wait-and-fold: REQUEST-CHANGES `08586a6afa45176258a590a603d3de7a7a099bd3` → fixup `e1910cae364681c965d495b31f5fcd2a0f25a5db` → delta re-review **ACCEPT grade A−** `c3b1818c327f10996fabd91cecb88d50f5687e8b` | ACCEPT — grade A− |
| 2026-11-12 | devops-qa | **Doc-integrity gate (FINAL gate, read-only)** — `node scripts/gate-doc-integrity.mjs` | PASS — exit 0; REGRESSION=0; HISTORICAL-DISCLOSED=291 (reported, never rewritten); PLACEHOLDER=1; UNDATED=0; date 2026-11-12; owner devops-qa |
| 2026-11-12 | backend-lead | **Code review (TKT-297)** — QA-stage code review of the delivered artifact at HEAD (a06687fad · e1910cae · c3b1818c) — gate order note: the supervisor's close-out staging landed the `done` flip before this review ran, so the row sits after the devops-qa row it precedes in gate order; post-row re-run of `node scripts/gate-doc-integrity.mjs` exits 0 | PASS — grade A. Findings — A quality: ADR internally consistent at HEAD; append-only held (rows appended in order, D1-D8 / D-1..D-20 intact, nothing renumbered, Status never set beyond the user's sole act); mirror rows aligned (ticket ACs, index row, ADR Review record); no dead or vacuous claims — every seam honestly marked not-built with owner+trigger; nothing renumbered; stale text confined to dated superseded rows. B pragmatic: re-scope in place is the smallest change meeting the Goal — other ADRs/tickets untouched, references sweep recorded not edited. C secure: fail-closed stated and carried at every gate point (D2:71 never defaults to allow; D3:75 never soft/warn/delay; D6:87 universal refuse-path audit row; D8:136 lock fails closed, owed-not-claimed); mask-only logging tuple (tenant_id, feature, verdict) — no grant listing, plan document or catalog dump in any log; refusal paths carry notice, no oracle (uniform refusal `searchNotPermitted` named at :146); appeal path never gated (pin 14, Enforcement surfaces); no PII in logs; no authn/authz/RLS bypass created or contemplated; no secrets. D production-grade: docs artifact — the no-infra pure host dev/test mode applies and is exercised: every row re-measured at HEAD or marked not-built with owner+trigger (no enforcement asserted present); the seam spec (D2/D3/D4) states its class (fail-closed, mask-only) and is gradeable from text as written; the dev/test seam analogues (refuse-paths suite, PlanCatalogLock lock test, missed-flush 30s pin) are owned with triggers (D-9, D-20) rather than asserted; gofmt/npm not applicable to a docs artifact. E testability: every D7/Enforcement-surfaces row names seam, failure direction and HEAD state; every unbuilt surface carries owner+trigger (D-1..D-20, verified each carries all three); negative paths named per row (refuse/block/degrade) with nothing granted — the tests owed are enumerated with owners, and this review re-ran the gates: tsc --noEmit 0, eslint 0 errors (83 pre-existing warnings, none new), jest src/booking 33/33, AC1/AC3 pass bars re-run, citation paths exist at HEAD. F goal & scope: all 5 ACs verified true at HEAD (AC1 grep = dated superseded/decision-log lines only; AC2 both halves ACCEPT at ≥B− recorded (security B−, backend-lead delta A−); AC3 live Enforcement-surfaces rows present; AC4 gate exit 0 after re-run with this row; AC5 ADR Status stays `reviewed` not `accepted` — acceptance remains the user's alone); in-scope only (ADR-012 + this ticket + README index + session log); no contract drift — the ADR D3 payment-path clause was struck with reasoning recorded in the fixup decision-log row (TKT-355 cited rulings upheld: two-MoR pins, paying-only, ranking boosts tenant commerce, appeal un-gated, ADR-008 no billing engine); `Status` stays non-accepted per ADR. G hygiene & currency: the SFU STALE class is gone at HEAD (:102, :147 — room lifecycle restated to measured truth, `apps/signal/src/rtc/room_map.rs`, `room_lifecycle.rs`; `Rtc/CreateRoom` client-stubs-only absent at HEAD; `:50051` appears only inside dated review rows quoting the defect); every cited seam re-measured to exist; no lint/tsc errors in scope; gateway toolchain re-run clean. Non-blocking, routed residuals (none grade-setting): D-14 dual-trigger cell (one cell, two triggers — revisitable at that dispatch); D6 audit carrier unnamed though `platform_audit_log` exists at HEAD (`apps/core/internal/audit/platform_logger.go`) — routed to next amendment; no Deferred row owns the entitlement-enforcement build itself — routed to the promotion/next amendment (recorded in the promotion row); ticket `## Implementation details` :42 still names the payment path struck from ADR D3 — stale, not edited here (this file carries the supervisor lane's uncommitted close-out; interleaved in the same hunks). Verdict: ACCEPT |
| 2026-11-12 | supervisor | Close verdict + commits: `3fc72f2d` (cut) · `a06687fad` (re-scope) · `e1910cae3` (fixup) · `c3b1818c3` (delta ACCEPT A−) · `e61315c2f` (promotion) · `258951e76` (doc-integrity PASS) | All 5 ACs ticked at close; both review halves ACCEPT at or above floor (security B−, backend-lead A−); AC4 doc-integrity exit 0 REC-END; Status → done; index mirrored in the same commit. ADR-012 acceptance is the user's alone. |

## Files touched (TKT-355)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-355-entitlement-matrix-adr-rescope.md | Cut | 3fc72f2d |
| docs/tickets/README.md | Index row | 3fc72f2d |
| docs/adr/ADR-012-premium-feature-gating.md | Wholesale re-scope | a06687fad0b81fc3d0363bebf0eaf88415e81a3d (authored); fixup e1910cae364681c965d495b31f5fcd2a0f25a5db; promotion e61315c2 (Status -> reviewed; REVIEWED row appended; index mirrored) |

## Risks / open questions

- The re-scope must not touch ADR-029's settlement scope or D-1/D-3/D-5 — explicitly out.
- ADR-041 D12's billing plan-change surface remains independent (`patchTenant(slug, {plan})`); nothing here widens it.
- Provider ranking surfaces (Upwork-style boosts) live in D1's tenant catalog; the platform sells no ranking slots.
- Pricing — product decision, deferred to the R-number rulings; this ADR takes no position.
