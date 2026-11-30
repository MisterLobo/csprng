<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-368f — `deleted` purge executor (child of TKT-368)

- **Type:** feature
- **Priority:** P3
- **Tags:** security, backend, database
- **Status:** draft
- **Responsible agent:** security + backend-lead (co-owners; dispatch pointer moves at dispatch); database-lead (schema drops)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); (pending) backend-dev (implementation); (pending) security (co-owner; dual-control/sign-off review); (pending) database-lead (schema drops co-review); (pending) backend-testing; (pending) QA; (pending) backend-lead (code review, A floor); (pending) closer
- **Created:** 2026-11-16
- **Parent:** [TKT-368 — Tenant grace-lifecycle Temporal family (ADR-011a)](TKT-368-tenant-grace-lifecycle-temporal-family.md)
- **Linked sessions:** `docs/sessions/2026-11-16.md`
- **Linked ADRs:** [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) (accepted; D7/D9/D5(iii) binding) · [ADR-001](../adr/ADR-001-e2ee-key-hierarchy.md) (Posture O, `:108-109` — dual-control escrow-then-destroy) · [ADR-002](../adr/ADR-002-temporal-workflows.md) (`:41` shared `csprng-onboarding` namespace; `:26-29` history privacy) · [ADR-045](../adr/ADR-045-data-privacy-and-retention.md) (purge is not backup erasure, `:153`) · [ADR-011](../adr/ADR-011-tenant-provisioning.md) (accepted; §4 `deleted_at`) · [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) (`:292`) · [ADR-012](../adr/ADR-012-premium-feature-gating.md) (D6 audit)
- **Linked tickets:** TKT-368a/368b/368c/368d/368e (siblings) · TKT-049 (done) · TKT-316h (draft)
- **Depends on:** TKT-368a (visibility read) and TKT-368b (machine + `deleted` token); TKT-368c (produces the purge-request this executor consumes). **No dispatch until the user rules it.**

> **Priority justification (P3).** Enabling work on accepted rulings — the purge leg is the lifecycle's terminal act, gated by the one human sign-off the whole design turns on. Not P2 (nothing destroyed at HEAD; the gate holds); not P4+ (ruled, named consumers, dual-control security content — the highest-ceremony ticket in the family).

## Goal

The D7 executor contract exists and is fail-closed at every step, in order, inside the **shared `csprng-onboarding` namespace** (never per-tenant):

1. **Preconditions** — tenant row `status='deleted'`; no `purge_executed` row in `public.platform_audit_log`; **workflow-terminal** (zero Running/Open executions visibility-read by tenant-tagged workflow id prefix) — else refuse;
2. **Pre-destruction steps** — Stripe **endpoint** delete (the tenant's webhook endpoint only — never the platform account; out-of-contract to touch the platform account, its keys, or its webhook config beyond the tenant endpoint), SeaweedFS enumeration→delete, Valkey flush, session/refresh revocation — any failure refuses the purge;
3. **Key-destroy — dual-control escrow-then-destroy (Posture O, ADR-001 `:108-109`)** — **refusing fail-closed until `D-Escrow-Window` (N) is ruled** by product (+ security at destruction) **at this ticket's dispatch; no number is invented, proposed, calculated, or assumed; purging cannot pass this step at all until then**;
4. `DROP SCHEMA … CASCADE` (once key material is destroyed);
5. public-schema row cleanup;
6. `purge_executed` rows (locus `public.platform_audit_log`).

**The purge NEVER executes on a timer alone.** At T+90 the workflow emits a purge-request record and WAITS for recorded operator sign-off (staff `actor_id`; one row per purge execution, `purge_signoff`); if none is recorded, the tenant stays `deleted` indefinitely; re-request on a bounded cadence; never escalates by timeout. Restore legs remain possible **before** purge only, via operator-assisted restore with three fail-closed conjuncts (D5); once purging starts, never. Backup-residue caveat (ADR-045 — purge is not backup erasure) is printed in the sign-off checklist.

## Background / context (measured at cut, 2026-11-16, HEAD `2db94b6c`)

- [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) accepted at `:5`. **D7 (binding):** timer owner = journey workflow in `csprng-onboarding`; the purge never executes on a timer alone; the sign-off gate recorded at the ADR cut binds this build; acceptance of the ADR is **not** a purge approval — **each individual purge executes under its own recorded sign-off**.
- **D7 executor contract (binding, in order, every step fail-closed — any unreadable/absent read ⇒ refuse, nothing later executes)** — restated in Scope above; this ticket IS that contract as code + fixtures + the operator sign-off ceremony.
- **`D-Escrow-Window` (N) — UNRULED (binding):** "The escrow window N — the duration the key remains escrowed before dual-control destruction — is NOT ruled at this ADR; **the purge leg refuses at the key-destroy step until N is ruled** — fail-closed permanent until that moment." Owner: **product** (co-owner: **security** at destruction); trigger: **this ticket's dispatch**. **No number is invented, proposed, calculated, or assumed anywhere in this ticket, its build, or its review.** The key-destroy step is permanently inert until the ruling exists; the rest of the contract is plannable and testable up to (but never past) that step.
- **D9 (binding):** purge/restore rows — locus `public.platform_audit_log` (`000019_platform_audit_log.up.sql:26`, `action TEXT NOT NULL`, no CHECK); classes `purge_signoff` (operator decision row; staff `actor_id` required; `actor_type='user'`; opaque action-enum references only; never amounts/ids-that-are-PII), `purge_executed` (after executor completion), `restore_accepted` / `restore_refused` (one row per restore action); **payload mask-only `(tenant_id, class, effect, verdict)`; `metadata={}`** — no freeform.
- **D5 (restore legs, binding):** `deleted` (post-T+60) ⇒ **operator-assisted restore only**; preconditions (i) payment confirmed (ii) purge not started (absence of `purge_executed` + the TRK-existence probe) (iii) workflow-terminal && schema-exists && key-material-exists (shared `csprng-onboarding` namespace) — **any unreadable ⇒ refuse**; best-effort, **no SLA**; the exact landing state and operator procedure are `D-2` (owner product + backend-lead + security; trigger: first restore rehearsal or the design pass). **In purge: never.** The restore leg's invocation is NOT this ticket's build (its edge exists in the 368b machine; the operator runbook rides `D-2`) — this ticket owns the purge leg only; restore appears here only as an audit class and a precondition read ("purge not started").
- **D-1 (notice copy):** irrelevant to this ticket except that no notice exists for purge here either — the sign-off request emit is 368c's; this ticket consumes it.
- **ADR-045 (`:153`):** purge is not backup erasure — configured deletion ≠ backup erasure; the operator checklist must print this; the value (D-4 there) is unowned at HEAD (product/legal + ops); this ticket prints the caveat, never rules the bound.
- **Re-measured at cut:** no purge executor exists at HEAD; no `purge_signoff`/`purge_executed`/`restore_accepted`/`restore_refused` writer exists at HEAD (`git grep -in -E 'purge_signoff|purge_executed|restore_accepted|restore_refused'` ⇒ zero hits); `public.platform_audit_log` exists (action TEXT NOT NULL, no CHECK — the classes are minted by this build's review/ruling at dispatch, never silently); migration tip `000051`; `000048` reserved by TKT-316h.
- **TKT-087 (in-progress)** — namespace-stall adjacency: the precondition visibility read and the residue discipline ride `csprng-onboarding`; if the stall persists at dispatch, this ticket fails closed — never re-points at another namespace.
- **TKT-316h (draft)** — the confirm seam lane; irrelevant to purge-step mechanics except as upstream context for `D-3`; no dependency.

## Scope

- In scope:
  - **The D7 executor contract as code**, in order, every step fail-closed (any failure refuses; nothing later executes):
    1. **Precondition reads** — (a) tenant row exists with `status='deleted'`; (b) no `purge_executed` row in `public.platform_audit_log`; (c) **workflow-terminal** — zero Running/Open executions for the tenant in `csprng-onboarding`, visibility-read by tenant-tagged workflow id prefix (the 368a read seam); unreadable any ⇒ refuse. Plus the restore-side conjunct (no purge started ⇒ restore remains possible; read for the checklist print, not for action).
    2. **Pre-destruction steps** — (a) Stripe **endpoint** delete — the tenant's webhook endpoint object only (enumeration-by-tenant-tag/lookup seam named at dispatch; never the platform account, never account-level config, never any other tenant's endpoint); (b) SeaweedFS enumeration→delete (tenant-prefixed enumeration; empty enumeration is success; an unreadable enumeration refuses); (c) Valkey flush (tenant prefix); (d) session/refresh revocation; any failure refuses the purge.
    3. **Key-destroy** — dual-control escrow-then-destroy per Posture O verbatim: escrow MUST succeed first (escrow failure aborts with TRK not destroyed); ≥2 distinct, non-empty approver (staff) identities verified and recorded before any destructive step; destroy under dual control — **never unilateral, never on a timer, not at sign-off alone**. **BLOCKED: refuses fail-closed until `D-Escrow-Window` (N) is ruled; no number invented; the step does not execute at all until the ruling is recorded.**
    4. `DROP SCHEMA … CASCADE` once key material is destroyed (if and only if step 3 completed; **never reached while blocked**).
    5. **Public-schema row cleanup** — the public-schema `tenants` row (and named public-schema residue rows enumerated at dispatch) removed through the model path.
    6. **`purge_executed` rows** — written after executor completion (mask-only; staff `actor_id` accountability rides the row, not customer material).
  - **The sign-off gate (binding):** no execution without a recorded `purge_signoff` row (staff `actor_id`; one row per purge execution; recorded *before* step 1 runs — the executor refuses if absent); the gate is checked first, always; absent sign-off ⇒ refuse; the workflow-side re-request cadence is 368c's.
  - **Backup-residue caveat printed** in the operator sign-off checklist (ADR-045 — purge is not backup erasure) — the checklist carries the sentence; no attestation of backup-erasure is ever minted here.
  - **Restore classes wired for audit** — `restore_accepted`/`restore_refused` action strings minted at emit sites (the restore *invocation* is D-2's lane; the classes and the refused-restore audit row are this ticket's, one row per restore action).
  - **Rehearsal before first production dispatch** — FD-Rehearsal (owner backend-lead; one rehearsal on the dev venue exercising the sequence + the refusal paths) — owed by this ticket's close, **blocking the first production purge**, never production.
- Out of scope / non-goals:
  - **Automated timer destruction — never** (D7); destruction requires the recorded sign-off; no cadence, flag, config, or env relaxes this.
  - **Self-serve restore** — never; restore is operator-assisted, best-effort, no SLA, or nothing.
  - **SLA / restore shape** — `D-2` (product + backend-lead + security); not built here.
  - **ADR-030 / notices** — no notice fires from this ticket; the sign-off request is 368c's.
  - **The first rehearsal's production arm** — dev venue only; production arming is the user's act.
  - **Backup erasure** — never performed, never attested here; the caveat is printed, the value is unowned.
  - **The `pending_accept` reaper** — 368e's; disjoint; this ticket never reaches empty tenants in that leg.
  - `apps/web`/`apps/admin`/`apps/ops`; the payment-gate bypass; Stripe platform account in any form.

<!-- SCOPE BOUNDARY RULE satisfied: consumed — the 368a visibility seam, the 368b machine (`deleted`), 368c's purge-request, ADR-011a D7/D9, Posture O. Produced — the executor + the sign-off ceremony; nothing else consumes it (terminal act). -->

## Implementation details

- **Executor shape (pinned):** single ordered pipeline; each step returns (verify, err); **any err ⇒ abort everything later**; preconditions re-verified at run time, never from cache; the run is idempotent on re-invocation after crash — each step's postcondition is checked before proceeding; completed steps are not re-executed destructively (endpoint already deleted ⇒ recorded, not re-deleted blindly; enumeration re-run is safe; schema drop guarded by existence read; key-destroy guarded by escrow state).
- **Sign-off binding (pinned):** step 0 — read `purge_signoff` for this tenant: present, staff `actor_id`, not superseded by a later `restore_accepted` (a post-sign-off restore acceptance voids the pending purge authority — refuse); absent ⇒ refuse before any other read.
- **Endpoint delete (pinned):** enumerates this tenant's webhook endpoint (binding lookup seam — named at dispatch; expected carrier: the `whp_<uuid>` registry per ADR-039 `:292`/ADR-041 D12 row 1a); a resolved endpoint is deleted; **an unresolvable endpoint refuses the purge** (never "nothing to delete, proceed" — unreadable is refuse); deletion is verified by re-read; verification failure refuses.
- **SeaweedFS (pinned):** enumeration by the tenant's storage prefix; delete enumerated keys; re-enumerate ⇒ zero; any list error refuses.
- **Session/refresh revocation (pinned):** tenant-scoped session + refresh-token store flush via the auth lane's seam; partial failure refuses.
- **Key-destroy (pinned, Posture O verbatim):** escrow call(s) first — escrow failure ⇒ ABORT, TRK intact, refusal; after escrow success and ≥2 distinct approver verification, destroy under dual control; approver identities recorded; **this step returns `blocked_pending_escrow_window_ruling` until `D-Escrow-Window` is ruled — that is a refusal class, not an error, and it never advances.**
- **Schema drop (pinned):** reached only after key-destroy completed (or the row purge path when keys were absent-if-ruled — never reached while blocked); `DROP SCHEMA … CASCADE` for the tenant schema; recorded verdict.
- **Audit (pinned):** `purge_executed` written once per execution after step 6; mask-only; staff accountability in `actor_id`; `metadata={}`; `purge_signoff` written by the sign-off actor (operator lane), bound here for reading only; `restore_accepted`/`restore_refused` minted at the restore seam (or at this ticket's refusal audit if co-ruled at dispatch).
- **Operator checklist (pinned):** a runbook doc section (ops doc, not code) printing: the three D5 conjuncts; the ADR-045 caveat verbatim ("purge is not backup erasure"); the Posture-O ceremony roles; the refusal-path table; the never-timeout clause. Reviewed in this ticket; arming is out of scope.

## Plan

1. Dispatch intake: re-measure HEAD (seams, stores, `000019`, `000048` reservation, 368a/b/c SHAs); record `D-Escrow-Window` status (unruled ⇒ the key-destroy step ships as a hard refusal class) — dated rows; product + security named as co-owners of the ruling.
2. Sign-off binding (step 0) + precondition reads + fixtures (absent sign-off; `status≠'deleted'`; existing `purge_executed`; Running execution ⇒ refuse).
3. Pre-destruction steps + per-step fixtures (endpoint resolve/delete/verify; SeaweedFS enumerate/delete/re-enumerate; Valkey flush; session revocation; each failure ⇒ refusal).
4. Key-destroy behind the `D-Escrow-Window` gate — implementation builds the **refusal** path and the Posture-O skeleton; the live destroy path lands only after the ruling (same ticket, later commit, recorded).
5. Schema drop + public-schema cleanup + `purge_executed` row; crash/re-entry fixtures.
6. FD-Rehearsal on dev venue (owner backend-lead) — refusal paths + sequence; recorded before any production thought.
7. QA gate (owner: backend-testing + QA + backend-lead A-floor + security co-review + database-lead schema-drop review): suite + coverage ≥60% new logic; `go vet ./...`; staticcheck SA1019; backend-lead A-floor; doc-integrity FINAL.
8. Lead close-out (owner: security + backend-lead jointly per dispatch): ACs ticked; SHAs in `## Audit`; `Status` flip in the close commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-16 | **Cut as TKT-368f under the TKT-368 family; draft only; no dispatch; the purge refuses at key-destroy until `D-Escrow-Window` (N) is ruled — no number invented anywhere** | The user's 2026-11-16 instruction cut the family as drafts; ADR-011a D7/Deferred `D-Escrow-Window` binds: "the purge leg refuses at the key-destroy step until N is ruled" — fail-closed permanent until that moment, owner product (co-owner security), trigger this ticket's dispatch. Purging cannot pass step 3 at all until then. | Proposing N (rejected: never invented, proposed, calculated, or assumed — any number here would be an invention); proceeding to schema drop without key destruction (rejected: D7 order is binding; step 4 requires step 3 complete); building a "temporary" single-control destroy "to test" (rejected: never unilateral; test paths use refusal classes and dev-venue escrow with dual control). |
| 2026-11-16 | **The purge NEVER executes on a timer alone; operator sign-off (staff `actor_id`, `purge_signoff` row) is required before any step; re-request bounded; never escalates by timeout** | D7 verbatim — the sign-off gate was recorded at the ADR cut precisely so no build could automate it; each purge executes under its own recorded sign-off; ADR-011a acceptance is not a purge approval. | A "reduction" to auto-destroy after N days (rejected: never at an automated timer alone); treating the 2026-11-16 user instruction as a purge approval (rejected: acceptance/cut authorises nothing operationally; the gate is per-purge); skipping the sign-off for "empty-looking" deleted tenants (rejected: empty is 368e's leg; 368f assumes non-empty law by default and refuses accordingly). |
| 2026-11-16 | **Stripe scope = the tenant's webhook endpoint object only — never the platform account; endpoint unresolvable ⇒ refuse; the platform account is out-of-contract entirely** | D7 step (2) names "Stripe endpoint delete" for the tenant lane (`whp_<uuid>` routing token, ADR-039 `:292`); the platform account, its keys, its webhook config are never in any tenant-lane blast radius; unreadable endpoint ⇒ refuse, never "nothing to delete". | Deleting the platform endpoint/account (rejected: out-of-contract; catastrophic); skipping endpoint deletion when unresolvable (rejected: unreadable refuses, always); revoking platform keys (rejected: never, at any leg). |
| 2026-11-16 | **Restore stays possible only before purge; in purge: never; `restore_accepted`/`restore_refused` are audit classes minted here; the restore *procedure* is `D-2`'s** | D5 verbatim — operator-assisted restore only, no SLA, three fail-closed conjuncts; the procedure/landing-state is `D-2` (product + backend-lead + security), never invented here; once purging starts, restore is impossible forever. | Self-serve restore (rejected: never); inventing the landing state here (rejected: D-2 exists for exactly this); reusing `restore_accepted` as a purge token (rejected: distinct classes, distinct acts). |
| 2026-11-16 | **FD-Rehearsal on the dev venue is owed by this ticket and blocks the first production purge — fail-closed reads never run are paper controls** | ADR-011a Deferred FD-Rehearsal verbatim: owner backend-lead; one rehearsal exercising the sequence and refusal paths before any production dispatch; production arming remains the user's act. | Waiving rehearsal for "simple" executors (rejected: the class of bug this catches is exactly the one paper review misses); rehearsing in production (rejected: dev venue only). |

## Acceptance criteria

- [ ] **AC1 — Sign-off gate binds first.** Pass bar: fixtures — absent `purge_signoff` ⇒ refuse before any other read; `purge_signoff` superseded by a later `restore_accepted` ⇒ refuse; staff `actor_id` + `actor_type='user'` asserted on the row fixture; no step executes on refusal.
- [ ] **AC2 — Precondition (c): workflow-terminal via visibility read.** Pass bar: fixture with a Running execution by the tenant prefix ⇒ refuse; zero Running/Open ⇒ proceed; unreadable visibility ⇒ refuse (never default-allow).
- [ ] **AC3 — Precondition (a)+(b).** Pass bar: `status≠'deleted'` ⇒ refuse; existing `purge_executed` row ⇒ refuse; both rows mask-only.
- [ ] **AC4 — Stripe endpoint delete is tenant-scoped and verified.** Pass bar: fixtures — endpoint resolved via the `whp_<uuid>` seam ⇒ deleted + re-read verified; unresolvable ⇒ refuse; platform-account client construction asserted absent (`grep -inE 'PlatformStripeAPIKey|AccountRef.*platform' <this ticket's files>` ⇒ zero hits).
- [ ] **AC5 — SeaweedFS enumeration→delete re-enumerates zero; any failure refuses.** Pass bar: fixtures for enumerate/delete/re-enumerate; an enumeration error refuses; zero-key outcome is success.
- [ ] **AC6 — Valkey flush + session/refresh revocation fail-closed.** Pass bar: fixtures per leg; any failure refuses; partial outcomes impossible (refusal short-circuits).
- [ ] **AC7 — Key-destroy refuses fail-closed until `D-Escrow-Window` is ruled; no number exists in the tree.** Pass bar: at cut-dispatch HEAD, `grep -inE 'escrow.*(day|hour|[0-9]+)|N *= *[0-9]' <this ticket's files>` ⇒ zero hits; the step returns the `blocked_pending_escrow_window_ruling` class; after a recorded ruling (product + security, in the decision log verbatim), the Posture-O path is enabled and its fixtures (escrow-abort; ≥2 approvers; TRK never destroyed on escrow failure) pass.
- [ ] **AC8 — `DROP SCHEMA … CASCADE` reachable only post-key-destroy.** Pass bar: call-order fixture (step 4 unreachable while step 3 refuses/blocks); existence-guarded drop; recorded verdict.
- [ ] **AC9 — Public-schema row cleanup + `purge_executed` mask-only.** Pass bar: post-pass the `tenants` row is gone (recorded verbatim); the `purge_executed` row matches `(tenant_id, class, effect, verdict)`; `metadata={}`; `grep -inE 'pan|amount|email|slug|invoice|subscription_id' <this ticket's files>` ⇒ zero hits.
- [ ] **AC10 — Purge never on a timer.** Pass bar: `grep -rinE 'Sleep|schedule|ticker|cron|timer' <this ticket's files>` ⇒ zero executable hits (the re-request cadence is 368c's; comment citations acceptable); no config flag arms destruction.
- [ ] **AC11 — FD-Rehearsal recorded on the dev venue before close.** Pass bar: the close evidence names the rehearsal run (venue, date, sequence results, refusal-path results) — or records its explicit deferral as a blocking follow-up with owner (backend-lead) and trigger (first production purge dispatch); no production purge is implied by close either way.
- [ ] **AC12 — Gates exit 0** (doc-integrity; uniqueness; scope-clarity `--staged`; `go vet`; staticcheck SA1019; coverage ≥60% new logic; backend-lead A-floor + security co-review + database-lead schema-drop review filed in `## Audit`). Pasted.
- [ ] **AC13 — Backup-residue caveat printed.** Pass bar: `grep -in 'backup' docs/runbooks/<this ticket's runbook>` (or the named checklist location) carries the ADR-045 sentence verbatim.

## AC waivers

None — draft ticket; no AC is ticked.

## Verify at dispatch (all `verify`-tagged)

1. **`D-Escrow-Window` (N)** — owner product (co-owner security at destruction); the ruling is a precondition for step 3 to ever execute; absent ⇒ the build ships the refusal class and closes only with the step permanently inert, recorded.
2. The exact tenant-endpoint lookup seam (the `whp_<uuid>` registry carrier — ADR-039 `:292`/ADR-041 row 1a) — measured at dispatch.
3. SeaweedFS/Valkey prefix conventions at HEAD — measured.
4. Session/refresh revocation seam (auth lane) — measured.
5. `purge_signoff` writer identity (who records it — operator lane; where it lives — `public.platform_audit_log` per D9) — named at dispatch.
6. 368a/368b/368c SHAs; the visibility-read API surface; the `deleted` token in the widened machine.
7. `000048` reservation status; migration head at dispatch (no migration owed by this ticket — recorded if one becomes necessary, never silently added).
8. Whether `restore_accepted`/`restore_refused` are minted here or at D-2's lane — ruled at dispatch, recorded; never silently minted in both.
9. The FD-Rehearsal venue plan — named at dispatch.
10. The runbook location for the operator checklist + backup-residue caveat — named at dispatch.

## Verification

Owed at close; nothing has been run yet (draft). Commands owed in gate order: package suite with coverage ≥60%; `go vet ./...`; `go tool staticcheck -checks SA1019 <touched packages>`; doc-integrity; uniqueness; scope-clarity `--staged`; backend-lead A-floor; security + database-lead co-reviews. Evidence pastes here and in `## Audit`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | QA gate: package suite + coverage | owed at dispatch |
| (pending) | (pending) | Static gate: `go vet ./...` + staticcheck SA1019 | owed at dispatch |
| (pending) | (pending) | **Code review (QA stage) — grade pending** | owed; `A` floor; backend-lead only |
| (pending) | (pending) | **Security review: sign-off binding + Posture-O key-destroy + endpoint scope — verdict pending** | owed; no verdict issued from this draft |
| (pending) | (pending) | **Database co-review: schema drop + public-schema cleanup — verdict pending** | owed; no verdict issued from this draft |
| (pending) | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | owed; exit 0 |
| (pending) | (pending) | Close verdict + commits | owed; `Status` flips only in the close commit |

## Files touched (TKT-368f)

| File | Change | Commit |
| ---- | ------ | ------ |
| `apps/core/internal/journey/<purge executor files>.go` (NEW) | ordered pipeline + sign-off binding + Posture-O key-destroy gate | pending |
| `apps/core/internal/journey/*_test.go` | precondition/refusal/call-order/crash/sign-off fixtures | pending |
| `docs/runbooks/<operator sign-off checklist>.md` (NEW or EXT) | runbook + ADR-045 caveat + refusal table | pending |
| this file + `docs/tickets/README.md` + session log | lifecycle rows per gate | as landed |

## Risks / open questions

- **R1 — `D-Escrow-Window` never ruled.** The key stays escrowed forever; the purge never passes step 3; that is the designed, permanent fail-closed steady state — not a defect; the ticket may close with the step inert recorded, never with it bypassed.
- **R2 — Sign-off recorded for the wrong tenant.** The binding reads the tenant row + row's existence at run time; `purge_signoff` for tenant A never authorises tenant B (fixture asserts).
- **R3 — Endpoint deletion misses the registry binding.** Enumerate-by-registry is the pin; a miss ⇒ unreadable ⇒ refuse; never "deleted nothing, proceed".
- **R4 — Crash between key-destroy (escrow done) and schema drop.** Re-entry re-verifies; escrow state read before any re-destroy; the double-escrow is refused by the idempotency guard; `purge_executed` exactly once per epoch.
- **R5 — Backup residue discovered post-purge.** The caveat was printed in the checklist (AC13); the value remains unowned (ADR-045 D-4); this ticket neither attests nor erases backups; escalation routes to ADR-045's owners, never improvised here.
- **R6 — Rehearsal reveals a refusal-path defect.** Fix lands as a defect-fix under this ticket (or a successor ruling) before close; FD-Rehearsal exists to catch exactly this.

## Honesty constraints (restated from the cut — binding on this ticket)

- ADR-011a accepted ≠ build authorised; `draft` until pre-flight ACCEPT plus the user's dispatch ruling.
- No AC is ticked at cut; the key-destroy step is permanently inert until `D-Escrow-Window` is ruled; no number exists or will be invented.
- No purge has ever run; nothing is destroyed by this cut; acceptance of ADR-011a is not a purge approval.
- Every restore is operator-assisted, no SLA; in purge: never; backup erasure is never attested.
- The payment-gate bypass is untouched; the platform Stripe account is out-of-contract; no notice rides this lane.
- Every `verify`-tagged row is unproven until its owner/trigger discharges it.

## Refs

- [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) · [ADR-001](../adr/ADR-001-e2ee-key-hierarchy.md) · [ADR-002](../adr/ADR-002-temporal-workflows.md) · [ADR-045](../adr/ADR-045-data-privacy-and-retention.md) · [ADR-011](../adr/ADR-011-tenant-provisioning.md) · [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) · [ADR-012](../adr/ADR-012-premium-feature-gating.md) · [TKT-368](TKT-368-tenant-grace-lifecycle-temporal-family.md) · [TKT-368a](TKT-368a-temporal-sdk-swap-and-worker.md) · [TKT-368b](TKT-368b-lifecycle-machine-widening-migration.md) · [TKT-368c](TKT-368c-lifecycle-sweep-timers.md) · [TKT-368e](TKT-368e-empty-tenant-pending-accept-reaper.md) · `apps/core/migrations/000019_platform_audit_log.up.sql:26` · `apps/core/internal/audit/platform_logger.go` · `docs/sessions/2026-11-16.md` · `docs/tickets/README.md`
