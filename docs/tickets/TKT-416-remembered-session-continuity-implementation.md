<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-416 — ADR-017b remembered-session continuity implementation family (parent)

- **Type:** feature
- **Priority:** P1
- **Tags:** security, backend, frontend
- **Status:** in-progress
- **Responsible agent:** project-manager (pre-flight routing and dispatch pointer; no implementation in the parent)
- **Agents (lifecycle):** project-manager (author/cutter); backend-lead (closer, pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md` (this cut); `docs/sessions/2026-11-28.md` (user acceptance of ADR-017b)
- **Depends on:** [ADR-017b-remembered-session-continuity.md](../adr/ADR-017b-remembered-session-continuity.md) — `Status: accepted` recorded 2026-11-28; no other build gate. Every child is independently buildable with hermetic fakes; the OPEN lifetime ratification is a production-configuration gate only.

## Goal

The accepted ruling of [ADR-017b](../adr/ADR-017b-remembered-session-continuity.md#decision) (D1–D9, `accepted` 2026-11-28) is implemented by four independently landable scoped children, one per lane, with every named D8 enforcement surface owned by exactly one child acceptance criterion and one parent-owned composed end-to-end proof. This parent carries the acceptance link, the family map, the two-wave sequencing, the R1–R9 ↔ D1–D9 traceability and the composed proof; **it implements no code and dispatches nothing**.

## Requirements

- **R1 — ADR acceptance link.** The family traces to `ADR-017b` at `accepted`, with its dated user-acceptance decision-log row intact; no child may claim an ADR value that the ADR leaves OPEN. Supersedes: none.
- **R2 — One surface, one carrier.** Every D8 surface in [ADR-017b D8](../adr/ADR-017b-remembered-session-continuity.md#decision) is carried by exactly one child AC with a mechanical, hermetic pass bar; no surface is shared or left to a reviewer's eyeball. Supersedes: none.
- **R3 — Family shape.** Four children only — 416a backend-auth, 416b database+backend, 416c web BFF, 416d frontend client — one lane and one close bar each; no fifth child is cut because the four cover all D8 surfaces. Supersedes: none.
- **R4 — Wave discipline.** At most two children run at once: wave 1 = 416a + 416c, wave 2 = 416b + 416d. Forward order constrains START, never CLOSE. Supersedes: none.
- **R5 — TTL boundary.** No ticket in this family pins a numeric access-JWT lifetime, remembered refresh TTL or denylist sizing; production configuration of any remembered duration is forbidden until the ADR-017 §3/§7 values are ratified through a lettered ADR-017 sibling authored by `architect`, reviewed, and accepted by the user. Prerequisites named by the ADR evidence: [TKT-239](TKT-239-jwt-validator-rotation-rehearsal.md) and [TKT-243](TKT-243-enrollment-revocation-sizing.md). Supersedes: none.
- **R6 — Composed proof.** The parent closes on four close-time evidence lines `- Evidence: COMPOSED_416X_OK <sha>` (one per child, 7–40 lowercase hex close-commit SHA) pasted into the four children's `## Verification` sections; a token in an owed-evidence table, requirement or implementation note cannot satisfy it. Supersedes: none.
- **R7 — Draft posture.** All five tickets are cut at `draft` with every AC unticked; dispatch, status flips and ADR edits are separate user rulings. Supersedes: none.
- **R8 — Gate order.** Each child follows dev → testing with coverage → static → non-author `A`-floor code review → read-only doc-integrity gate → lead close; the parent follows its children. Supersedes: none.
- **R9 — Deferred carry.** Every child records the ADR Deferred items it touches: OPEN TTL numbers (TKT-239/TKT-243), ADR-023 Valkey promotion, formal SESSION timing pin, ADR-042 TLS transport auth, and the named single-flight lock seam. Supersedes: none.
- **R4 amendment (2026-11-29, by addition):** Wave 3 is [TKT-416e](TKT-416e-durable-auth-session-rows.md), a single child fired by the user's conversion ruling after this parent closed; it is not retrofitted into wave 1 or wave 2. Forward order constrains START, never CLOSE, and the at-most-two-in-flight ceiling still holds (wave 3 runs one child). The original R4 row above is preserved as landed history and superseded by this line. Supersedes: none.
- **R6 amendment (2026-11-29, by addition):** The composed proof is now FIVE close-time evidence lines `- Evidence: COMPOSED_416X_OK <sha>` (7–40 lowercase hex), adding `- Evidence: COMPOSED_416E_OK <sha>` pasted into TKT-416e's `## Verification`; a token in an owed-evidence table, requirement or implementation note cannot satisfy it. The original four-line R6 row above is preserved as landed history and superseded by this line. Supersedes: none.

## Background / context

[ADR-017b](../adr/ADR-017b-remembered-session-continuity.md) was accepted by the user on 2026-11-28 (recorded in its Review record and Decision log, and mirrored in [docs/adr/README.md](../adr/README.md)). Its Consequences name enforcement surfaces but assign carriers only to post-acceptance tickets. The 2026-11-28 session acceptance section states explicitly that consuming build tickets may now be cut and that the Supervisor / PM cuts them; implementation dispatch remains a separate user ruling. The two specialist rulings consumed here are (a) the OPEN access JWT / remembered refresh TTL values are **BLOCKED by both owners** — `backend-lead` as DRI and `security` as acceptor, with TKT-239 / TKT-243 as evidence prerequisites and the ratification vehicle a lettered ADR-017 sibling; and (b) the `session.*` wire contract is ruled — stream `SESSION`, filter `session.>`, durable `session-revocation-core`, subject `session.<tenant-slug>.<event_type>` — with `security` ACCEPT B+ carrying residual R1 (validating subject helper, reserved `platform` rejected, no wildcard or dot in the slug, pinned consumer segment index) and residual R2 (family revocation is N × per-`sid` `revoked` from committed family state). Both residuals are carried as child ACs, not deferred to implementer discretion.

## Scope

- In scope:
  - This parent file: acceptance link, family map, wave plan, R1–R9 ↔ D1–D9 traceability, composed-proof AC and its token list.
  - README index rows for the parent and the four children.
  - One session section in `docs/sessions/2026-11-29.md` recording the cut.
- Out of scope / non-goals:
  - All implementation code, migration SQL, NATS manifests, cookie code and client code — owned by 416a–416d after their own pre-flight and dispatch.
  - Any ADR edit, any status flip beyond `draft`, any dispatch instruction, any numeric TTL value.
  - A fifth child: a re-evaluation of the D8 surfaces found 416a (rotation, reuse, revoked `sid`), 416b (store, schema, replication, boot config, NATS bridge, `session.*` contract, multi-replica negatives), 416c (cookie attributes, boolean contract, tenancy, cross-site refresh) and 416d (D9 trigger, sign-out, step-up, limiter, disclosure) cover every listed surface.
- Boundary with consumed interfaces: the parent consumes the ADR only; it emits no code contract. The 416c ↔ 416d boundary is fixed here — 416c's BFF emits `code: 'access_token_expired'` on an access-token-expiry 401, and 416d triggers on that code alone; 416a's `sid`/`jti` profile is consumed by 416b's store/bridge as data, with the claim validation itself owned by 416a.

## Implementation details

- The `## Subtickets` table below is the single family map. Each row names the child file, its scope, its lane, its status at cut (`draft`) and its landing SHA (`TBD` until the child closes). Each closing lane appends its short SHA to its own row in the same commit as its close evidence.
- Wave 1 is 416a + 416c: both define the claim and cookie halves no other child can invent. Wave 2 is 416b + 416d: the store/bridge consumes the `sid`/`jti` profile, and the client consumes the BFF refresh endpoint. A wave fires on the first close of the previous wave; order within a wave follows the README tie-break.
- The OPEN lifetime ratification gate blocks **production configuration only**. All four children prove their behavior with hermetic fakes and no duration constants; no child is held for the lettered ADR-017 sibling.
- The composed proof is four close-time evidence lines, one per child: `- Evidence: COMPOSED_416A_OK <sha>`, `- Evidence: COMPOSED_416B_OK <sha>`, `- Evidence: COMPOSED_416C_OK <sha>`, `- Evidence: COMPOSED_416D_OK <sha>`. Each child pastes its own line into its own `## Verification` at close; the parent AC reads only those four sections and requires the exact line with a 7–40 hex SHA, never a bare token.
- **By addition (2026-11-29):** the token list is five lines under the reopened five-child contract — the four above plus `- Evidence: COMPOSED_416E_OK <sha>` from TKT-416e's `## Verification`. The four-token sentence above is preserved as landed history and superseded by this line; the parent AC reads only the five children's `## Verification` sections.
- Priority P1 is used at this cut because the accepted ADR names an auth-perimeter correctness gap on a live login path; the level orders selection and never waives a gate, an AC or the QA review.

## Plan

1. Pre-flight every child (two read-only lanes, every AC bar executed, fix → re-review, max 10 passes) before any dispatch; the parent ACs are checked in the same pass.
2. Run wave 1 (416a + 416c), then wave 2 (416b + 416d) on first wave-1 close; max two in flight.
3. QA gate (owner: testing + QA agents + team lead): run each child's scoped suite with coverage, run static analysis, and have the team lead perform the code review — seven criteria, `A` floor, grade and per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit. The parent's last AC is checked by the parent DRI after all four children close.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Cut one parent plus four lettered children (416a–416d) from the accepted ADR-017b, all `draft`, no dispatch. | The ADR is `accepted` since 2026-11-28 and names D8 surfaces but assigns no carriers; the acceptance section routes the cut to the PM. Four lanes match the four distinct implementation surfaces and keep one close bar per ticket. | **A fifth testing/dummy child** (rejected: all D8 surfaces are already owned by the four; a fifth would be a lane without a surface). **One monolithic ticket** (rejected: one lane, one close bar; the ADR spans backend-auth, database, BFF and client). **Cutting at `open`** (rejected: draft pre-flight is a gate that has not run). |
| 2026-11-29 | Use tokens `COMPOSED_416A_OK` / `COMPOSED_416B_OK` / `COMPOSED_416C_OK` / `COMPOSED_416D_OK`, scoped to each child's `## Verification`. | TKT-404's composed-proof precedent shows a whole-file grep can be satisfied by a mere Implementation-details mention; section-scoped reads are the auditable carrier. Four children means four tokens. | **Five tokens** (rejected: there are four children; a fifth token would have no owner and make the parent AC unmeetable). **A Parent-DRI-minted token** (rejected: the parent would play and referee its own proof). |
| 2026-11-29 | Waves: 416a + 416c, then 416b + 416d; at most two in flight. | Contract-first: the claim profile and cookie contract must be fixed before the store/bridge and client consume them. Two-wide respects the template's WIP ceiling and the shared-tree concurrency protocol. | **All four in parallel** (rejected: exceeds the max-2 wave rule and lets consumers invent the contract). **Strictly sequential** (rejected: 416a and 416c have no dependency on each other). |
| 2026-11-29 | Treat the OPEN TTL values as a production-configuration gate only, with TKT-239 / TKT-243 as the named evidence prerequisites and a lettered ADR-017 sibling as the ratification vehicle. | Both owners BLOCKED the values; the ADR Deferred table names the artifacts and the acceptor, and no numeric figure exists in the record. Hermetic fakes let every child build and prove its behavior without one. | **Pin 15min/24h from `caching.md:23`** (rejected: non-binding, contradicted by `InterimAccessTTL=1h`, and the ADR forbids invented values). **Hold all children until ratification** (rejected: the ADR gates production configuration, not build and test). |
| 2026-11-29 | Fix the 416c ↔ 416d boundary at `code: 'access_token_expired'`. | A contract left to either implementer drifts; D9 requires refresh on expiry-caused 401 only, so the trigger needs one byte-stable discriminator emitted by the BFF and consumed by the client. | **Client inspects the raw 401 with no code** (rejected: would refresh on every 401, forbidden by D9). **Client reads cookie `exp`** (rejected: the refresh cookie is HttpOnly — D3/D9). |
| 2026-11-29 | Wave-1 pre-flight fix: require each child's close-time evidence line `- Evidence: COMPOSED_416X_OK <sha>` and have the parent AC match that exact line with a 7–40 hex SHA. | Executed evidence: the old four-token loop exited 0 at cut because the children's owed-evidence table rows themselves contained the literal tokens — a vacuous green on the parent's load-bearing composed proof. The evidence-line form exits 1 at cut with `MISSING EVIDENCE: COMPOSED_416A_OK in docs/tickets/TKT-416a-sid-claim-and-refresh-rotation.md` (executed), and each line ties the token to a landing commit SHA. | **Keep the bare-token section loop** (rejected: vacuous green at cut). **Parent-DRI-minted evidence** (rejected: the parent would play and referee its own proof). **Whole-file token grep** (rejected: any mention, including implementation notes, would pass). |
| 2026-11-29 | Wave-1 pre-flight fix: record the actual per-bar exits at cut instead of a blanket "nothing is green" claim. | Executed at cut: parent AC1–AC5 and AC8 exit 0 with their named stdout; AC6 now exits 1 with the missing-evidence marker; AC7 exits 1 because children are not done. A blanket RED claim is false of the tree and hides which bars are genuine metadata invariants. | **Leave the blanket claim** (rejected: contradicted by executed exits). **Rewrite the green bars to force RED** (rejected: they verify real ADR/index/trace facts). |
| 2026-11-29 | Promote and close the parent `draft → done` in one close-out commit on the user's explicit "promote and close parent" ruling, ticking all 8 ACs. | The dual pre-flight returned ACCEPT grade A on both halves at HEAD `8ba6f0aa74edaa90367d909e9972a4edeaa283b4`, and all eight parent bars were re-run verbatim at close with exit 0. AC6/AC7 were RED at cut (no evidence lines; children not done) and are now green through the four children's pasted close-time evidence lines and `done` statuses; R2's parent-owned composed end-to-end proof, not children-closed alone, is the bar. Promotion and close are both user-authorized here, so one close-out commit carries both; the cut-time RED record is preserved in the earlier decision rows and `## Verification`. | **Flip to `open` and defer close** (rejected: the user ruled both promotion and close, and every bar is green — deferral would leave an end-to-end proof unrecorded). **Close without a grade-A `-lead` Audit row** (rejected: L8 REGRESSION blocks `done`). **Close on children-closed alone** (rejected: R2 requires the parent's own composed proof; children-closed never auto-closes the parent). |
| 2026-11-29 | User ruling: convert the standalone session-row work to `TKT-416e`, a lettered child of this accepted ADR-017b family; reopen this parent `done → in-progress`, add the fifth `## Subtickets` row and R4 wave 3 / R6 five-line composed proof by addition, extend AC2/AC3/AC6/AC7 to five-child bars and mirror the status flip in the README index. | The missing durable write path is a continuation of the accepted family and consumes the already-landed 416a/416b interfaces; the lettered child keeps family cohesion and makes this parent's composed proof the single end-to-end carrier. R3's original "Four children only" is superseded by this ruling by addition, not rewritten. Children-closed never auto-closes the parent: AC6/AC7 stay RED until 416e pastes its `- Evidence: COMPOSED_416E_OK <sha>` line and reaches `done`, and this parent is re-closed only after that evidence lands and both pre-flight halves pass again at one HEAD. | **Keep standalone TKT-417** (rejected: the user ruled the conversion, it collides numerically with the foreign Grafana file and would sit outside the family proof). **Reopen 416a or 416b** (rejected: both are `done` with grade-A audits and closed ruled contracts). **Leave this parent `done` with an unmapped fifth draft** (rejected: the composed proof would no longer describe the family and index/status would disagree). **Amend the ADR to name a ticket** (rejected: architect owns ADR authoring and no ticket ID may be written into an ADR). |

## Acceptance criteria

- [x] **AC1 — ADR-017b acceptance link resolves. (R1)** Pass bar: `bash -c "grep -Fq -- '- **Status:** accepted' docs/adr/ADR-017b-remembered-session-continuity.md && grep -Fq 'User acceptance recorded' docs/adr/ADR-017b-remembered-session-continuity.md && echo ADR_ACCEPTED"` → exit 0, stdout `ADR_ACCEPTED` (either grep missing exits 1).
- [ ] **AC2 — Family map has exactly five child rows with resolvable files. (R3)** Pass bar: `bash -c 'n=0; for f in docs/tickets/TKT-416{a,b,c,d,e}-*.md; do test -f "$f" || exit 1; n=$((n+1)); done; test "$n" -eq 5 && echo FIVE_CHILDREN_RESOLVE'` → exit 0, stdout `FIVE_CHILDREN_RESOLVE`; at the 2026-11-29 reopen this metadata bar is already green (all five files resolve), but the box stays unticked until the parent's close verdict.
- [ ] **AC3 — `## Subtickets` carries child, scope, lane, status and SHA cells for all five. (R3, R7)** Pass bar: `bash -c 'awk "/^## Subtickets/{v=1;next} /^## /{v=0} v" docs/tickets/TKT-416-remembered-session-continuity-implementation.md | grep -c "^| \[TKT-416[abcde]\]"'` → exit 0, stdout `5`; green at the 2026-11-29 reopen because the 416e row has been added, but unticked until the parent's close verdict.
- [x] **AC4 — Wave plan names two waves of two with the max-2 rule and the TTL gate. (R4, R5)** Pass bar: `bash -c 'f=docs/tickets/TKT-416-remembered-session-continuity-implementation.md; grep -Fq "Wave 1 is 416a + 416c" "$f" && grep -Fq "Wave 2 is 416b + 416d" "$f" && grep -Fq "at most two in flight" "$f" && grep -Fq "production configuration only" "$f" && echo WAVES_OK'` → exit 0, stdout `WAVES_OK`.
- [x] **AC5 — R1–R9 trace to D1–D9 and to a named child carrier. (R2, R9)** Pass bar: `bash -c 'f=docs/tickets/TKT-416-remembered-session-continuity-implementation.md; for n in 1 2 3 4 5 6 7 8 9; do grep -Fq "| R$n ↔ D$n |" "$f" || exit 1; done; echo TRACE_COMPLETE'` → exit 0, stdout `TRACE_COMPLETE`.
- [ ] **AC6 — Composed end-to-end proof from the five children's evidence sections. (R6)** Pass bar: this exact command reads only each child's `## Verification` section and requires the explicit pasted-evidence line with a 7–40 hex SHA, so a token in a table, requirement or implementation note cannot satisfy it: `bash -c 'for pair in "docs/tickets/TKT-416a-sid-claim-and-refresh-rotation.md:COMPOSED_416A_OK" "docs/tickets/TKT-416b-auth-sessions-and-subject-bridge.md:COMPOSED_416B_OK" "docs/tickets/TKT-416c-refresh-cookie-and-bff-consumer.md:COMPOSED_416C_OK" "docs/tickets/TKT-416d-single-flight-refresh-and-signout.md:COMPOSED_416D_OK" "docs/tickets/TKT-416e-durable-auth-session-rows.md:COMPOSED_416E_OK"; do f=${pair%%:*}; t=${pair#*:}; awk "/^## Verification/{v=1;next} /^## /{v=0} v" "$f" | grep -Eq "^- Evidence: $t [0-9a-f]{7,40}$" || { echo "MISSING EVIDENCE: $t in $f"; exit 1; }; done; echo COMPOSED_EVIDENCE_COMPLETE'`. At the 2026-11-29 reopen this exits 1 with `MISSING EVIDENCE: COMPOSED_416E_OK in docs/tickets/TKT-416e-durable-auth-session-rows.md` (executed) — RED because 416e has not pasted its close-time evidence line; at the parent's close it must exit 0 with stdout `COMPOSED_EVIDENCE_COMPLETE`. The cut-time four-child marker is preserved in `## Verification` as landed history.
- [ ] **AC7 — All children closed before the parent verdict. (R8)** Pass bar: `bash -c 'for n in a b c d e; do f=$(printf "docs/tickets/TKT-416%s-*.md" "$n"); grep -Fq -- "- **Status:** done" $f || { echo "CHILD NOT DONE: $n"; exit 1; }; done; echo CHILDREN_CLOSED'` → exit 0, stdout `CHILDREN_CLOSED`; at the 2026-11-29 reopen it exits 1 with `CHILD NOT DONE: e` (executed), RED until 416e closes.
- [x] **AC8 — No numeric TTL value entered the family's binding sections. (R5)** Pass bar: `bash -c 'for f in docs/tickets/TKT-416*.md; do awk "/^## (Scope|Requirements|Implementation details|Acceptance criteria|Risks)/{v=1;next} /^## /{v=0} v" "$f"; done | grep -niE "[0-9]+[[:space:]]*(minute|hour|min|sec|h|m)\b" && exit 1; echo NO_NUMERIC_TTL'` → exit 0, stdout `NO_NUMERIC_TTL`; any digit-plus-time-unit in a binding section exits 1. Decision-log rows that name a rejected figure are excluded because they are recorded rejections, not pins.

## Subtickets

| Child | Scope | Lane | Status | Landing SHA |
| ----- | ----- | ---- | ------ | ----------- |
| [TKT-416a](TKT-416a-sid-claim-and-refresh-rotation.md) | `sid` claim, `sid`-keyed denylist, single-use `jti` family-reuse revocation, `ExchangeAssertion` refresh mode | backend-auth | done | TBD |
| [TKT-416b](TKT-416b-auth-sessions-and-subject-bridge.md) | Durable replicated `auth_sessions` in `tenant_{id}`, Go-first chain, `session.*` NATS bridge and ruled subject contract, error-deny / replica-deny | database + backend | done  | TBD |
| [TKT-416c](TKT-416c-refresh-cookie-and-bff-consumer.md) | Boolean-only `remember`, separate HttpOnly refresh cookie, tenancy negatives, POST-only same-origin `POST /api/auth/refresh` | frontend / web BFF | done  | TBD |
| [TKT-416d](TKT-416d-single-flight-refresh-and-signout.md) | D9 expiry-only single-flight client, sign-out and Core revoke path, disclosure copy, step-up and limiter negatives | frontend | done  | TBD |
| [TKT-416e](TKT-416e-durable-auth-session-rows.md) | Durable `auth_sessions` row writes and durable refresh-family state (wave 3, user conversion ruling) | backend, database, security | draft | TBD |

Handoff (2026-11-29, TKT-416a close): first wave-1 close fires wave 2 → [TKT-416b](TKT-416b-auth-sessions-and-subject-bridge.md) enters at `draft` (still needs its own dual pre-flight ACCEPT + the user's explicit dispatch ruling; no implementation authorization from this line). Close evidence: `- Evidence: COMPOSED_416A_OK 1b1f6b3d4` pasted in TKT-416a `## Verification`, implementation commit `1b1f6b3d4a67077d40204ac8625e8a9426fc1782`, close commit: this commit; all 12 ACs ticked, grade-A code review in `## Audit`. Per parent R4 rule 6, the handoff fires wave 2 on the first wave-1 close; 416c closes on its own ACs and does not gate 416b's start. Parent itself stays `draft` (R7: status flips beyond draft are a separate user ruling).

Handoff (2026-11-29, TKT-416c close): second wave-1 close fires wave 2 → [TKT-416d](TKT-416d-single-flight-refresh-and-signout.md) enters at `draft` (still needs its own dual pre-flight ACCEPT + the user's explicit dispatch ruling; no implementation authorization from this line). Close evidence: `- Evidence: COMPOSED_416C_OK 5dfe24ef0` pasted in TKT-416c `## Verification`, implementation commit `5dfe24ef0c005238713a18542b9ded4f8f3bf0b1`, close commit: this commit; 15/15 ACs ticked, grade-A code review in `## Audit`. 416b was fired by the 416a close; 416c closes on its own ACs and does not gate 416b's start. Parent stays `draft` (R7).

Handoff (2026-11-29, TKT-416b close): wave-2 first close — no new ticket fired (416d is the other wave-2 child and was fired by the 416c close). Close evidence: `- Evidence: COMPOSED_416B_OK 5e0f588ab` pasted in TKT-416b `## Verification`, implementation `5e0f588ab3eca09bdc7fe5c111874df8da2b2363`, close commit: this commit; 17/17 ACs ticked, grade-A code review in `## Audit`. Parent AC6 still awaits the 416d evidence line (and 416d close) before the parent's own end-to-end verdict; parent stays `draft` (R7).

Handoff (2026-11-29, TKT-416d close): last child closed — all four composed-evidence lines now exist (416a/416b/416c/416d). Close evidence: `- Evidence: COMPOSED_416D_OK 3c51c7e1` pasted in TKT-416d `## Verification`, implementation `3c51c7e13a56bdf881bfd132bd1c8284d302d496`, close commit: this commit; 11/11 ACs ticked, grade-A code review in `## Audit`. Parent AC6 (section-scoped four-line loop) and AC7 (four-status loop) are now checkable; the parent's own end-to-end verdict and status flip remain a separate user ruling under parent R7, and children-closed never auto-closes it.

Handoff (2026-11-29, TKT-416e close): fifth and final child of the reopened family closes — all FIVE composed-evidence lines now exist (416a/416b/416c/416d/416e). Close evidence: `- Evidence: COMPOSED_416E_OK dc04dbd9` pasted in TKT-416e `## Verification`, implementation `dc04dbd9fbd268f7391d15f9b9f4a94761df5de4`, fold `8df9f4d6ad31d726d95471253820cbc59b3d8f62`, close commit: this commit; 12/12 ACs ticked, grade-A code review in `## Audit`. Parent AC6 (five-line loop) and AC7 (five-status loop) are now checkable; parent re-close is owned by the lead under the user's conversion ruling (children-closed never auto-closes).

## R1–R9 ↔ D1–D9 traceability

| Requirement | ADR decision | Owning child | Child surface / AC |
| ----------- | ------------ | ------------ | ------------------ |
| R1 ↔ D1 | Refresh-only "Remember me", no client TTL | TKT-416c | AC2 boolean-only and no numeric lifetime |
| R2 ↔ D2 | `sid` claim, `sid` denylist, single-use `jti` reuse revocation | TKT-416a | AC1, AC2, AC4 |
| R3 ↔ D3 | Separate HttpOnly refresh cookie, server-issued | TKT-416c | AC1 cookie attributes, AC4 no JS-readable storage |
| R4 ↔ D4 | Durable replicated store, named Core writer, `session.*` seam | TKT-416b | AC1 Go-first, AC2 boot, AC3 error-deny, AC4/AC5 bridge |
| R5 ↔ D5 | Sign-out clears both cookies and reaches Core; narrow disclosure | TKT-416d | AC5 sign-out and disclosure, AC6 CRK span |
| R6 ↔ D6 | Rejected alternatives refused at the seam | TKT-416a, TKT-416c, TKT-416d | 416a AC5, 416c AC5, 416d AC5/AC6 |
| R7 ↔ D7 | Fail-closed exposure, boot refusal, generic errors, no bypass | TKT-416b, TKT-416c, TKT-416d | 416b AC2/AC3, 416c AC3, 416d AC6 |
| R8 ↔ D8 | Named enforcement surfaces and their carriers | all four | one AC per owned surface in each child; parent AC6 |
| R9 ↔ D9 | Reactive single-flight expiry-only refresh | TKT-416d | AC1 trigger, AC2 single-flight, AC3 no-replay |

## Verification

Commands run and their evidence. At cut (executed 2026-11-29): AC1 `ADR_ACCEPTED`, AC2 `FOUR_CHILDREN_RESOLVE`, AC3 `4`, AC4 `WAVES_OK`, AC5 `TRACE_COMPLETE` and AC8 `NO_NUMERIC_TTL` exit 0 — these are metadata invariants, not implementation evidence; AC6 exits 1 with the missing-evidence marker and AC7 exits 1 with `CHILD NOT DONE: a`. Every owed row below is still unmet and no box is ticked.

| AC | Owner | Command | Owed evidence at close |
| -- | ----- | ------- | ---------------------- |
| AC1–AC5 | project-manager | the exact shell bars in the AC lines | exit 0 with the named stdout, pasted verbatim |
| AC6 | project-manager (DRI) | the section-scoped five-evidence-line loop (416a–416e) | exit 0, stdout `COMPOSED_EVIDENCE_COMPLETE` |
| AC7 | team lead | the five-status loop (416a–416e) | exit 0, stdout `CHILDREN_CLOSED` |
| AC8 | project-manager | the no-numeric-TTL grep | exit 0, stdout `NO_NUMERIC_TTL` |

A bare `bash -c 'true'` → exit 0 is **not** evidence; the exits above are recorded per bar rather than claimed blanket RED. The parent remains `draft`.

Close-time re-run (2026-11-29, backend-lead): all eight AC pass bars executed verbatim from the AC lines at HEAD `8ba6f0aa74edaa90367d909e9972a4edeaa283b4`; the earlier cut-time "remains `draft`" statement is preserved above as landed history and superseded by this close record by addition.

| AC | Exit | stdout |
| -- | ---- | ------ |
| AC1 | 0 | `ADR_ACCEPTED` |
| AC2 | 0 | `FOUR_CHILDREN_RESOLVE` |
| AC3 | 0 | `4` |
| AC4 | 0 | `WAVES_OK` |
| AC5 | 0 | `TRACE_COMPLETE` |
| AC6 | 0 | `COMPOSED_EVIDENCE_COMPLETE` |
| AC7 | 0 | `CHILDREN_CLOSED` |
| AC8 | 0 | `NO_NUMERIC_TTL` |

Reopen re-run (2026-11-29, by addition): after the user's conversion ruling this parent was reopened `done → in-progress` with a five-child contract and all eight pass bars were executed verbatim from the AC lines: AC1 exit 0 `ADR_ACCEPTED`; AC2 exit 0 `FIVE_CHILDREN_RESOLVE`; AC3 exit 0 `5`; AC4 exit 0 `WAVES_OK`; AC5 exit 0 `TRACE_COMPLETE`; AC6 exit 1 `MISSING EVIDENCE: COMPOSED_416E_OK in docs/tickets/TKT-416e-durable-auth-session-rows.md`; AC7 exit 1 `CHILD NOT DONE: e`; AC8 exit 0 `NO_NUMERIC_TTL`. Truthfulness note: AC2 and AC3 are metadata bars that are GREEN at reopen (all five files and five rows resolve) yet stay unticked because house rule 38 ticks an AC only at the parent's close verdict; AC6 and AC7 are genuinely RED until 416e pastes its close-time evidence line and reaches `done`. The all-green close-time table above is preserved as landed history for the four-child contract and is superseded by this line for the five-child contract. The four tokens remain in the table above only as the original landed evidence; the parent is re-closed only after `COMPOSED_416E_OK` lands and both pre-flight halves pass again at one HEAD.

## Audit (QA result + close-out, binding on new tickets)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-29 | backend-lead | QA gate: all 8 parent AC bars verbatim | exit 0 on all; ADR accepted, four children resolve, waves/TTL constraints green, section-scoped four-evidence-line loop COMPOSED_EVIDENCE_COMPLETE, four-status loop CHILDREN_CLOSED |
| 2026-11-29 | backend-lead | **Code review (QA stage) — grade A** | Parent is docs/family-only (no code); independently reviewed the composed proof: four section-scoped evidence lines with real implementation SHAs (416a 1b1f6b3d4, 416b 5e0f588ab, 416c 5dfe24ef0, 416d 3c51c7e1), four children done with 12/17/15/11 ACs ticked and grade-A -lead Audit rows, four handoffs with correct wave semantics, no numeric TTL, ADR-017b accepted. Traceability table AC-number staleness recorded as non-blocking PM follow-up. Not a symptom patch: proof reads the delivered children's Verification sections, not a token in prose. |
| 2026-11-29 | devops-qa | Doc-integrity gate (FINAL, read-only): node scripts/gate-doc-integrity.mjs --quiet | exit 0; REGRESSION=0, HISTORICAL-DISCLOSED=308 at pre-close draft HEAD 8ba6f0aa7 |
| 2026-11-29 | backend-lead | Close verdict — TKT-416 done on user ruling; parent commits `5f094d595` (cut), `8c9a9e8e7` (wave-1 fix), `54754d940` (children promotion), this close commit, all `Refs: TKT-416` | ACs 8/8 ticked; all 8 bars exit 0; composed proof + four grade-A child audits cited; Status draft → done; README parent row mirrored; children-closed did NOT auto-close — the user's ruling and the parent's own end-to-end AC did |

## Files touched (TKT-416)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-416-remembered-session-continuity-implementation.md | 2026-11-29 | <short SHA> |
| docs/tickets/README.md (TKT-416 row) | 2026-11-29 | <short SHA> |

## Risks / open questions

- **TTL numbers BLOCKED by both owners.** ADR-017 §3 access-JWT lifetime and §7 remembered-refresh TTL / denylist sizing are OPEN; prerequisites [TKT-239](TKT-239-jwt-validator-rotation-rehearsal.md) and [TKT-243](TKT-243-enrollment-revocation-sizing.md) must land, and a lettered ADR-017 sibling (architect-authored, reviewed, user-accepted) must ratify values before any production configuration. No ticket in this family invents one.
- **ADR-023 Valkey promotion.** No `session:token:{token}` cache key may be written until the four conditions land and an ADR-023 lettered amendment is accepted; this family uses a durable store with a TTL-bound cache seam only.
- **Formal SESSION timing pin.** The propagation bound for the `session.*` bridge is not numerically pinned; children prove ordering with fakes, not a made-up duration.
- **TLS transport auth (ADR-042).** The bridge is dev-rule only; no non-local deployment until ADR-042's TLS transport auth gate is satisfied.
- **Single-flight lock seam.** The per-tab client lock chosen in 416d cannot coalesce cross-tab 401s; a per-instance BFF lock would not coalesce across replicas. Recorded with reasoning in 416d's Decision log, not left to the implementer.
- **Draft posture.** Dispatch and any status flip beyond `draft` remain a separate user ruling; neither this cut nor any child pre-flight authorizes a dev lane.
