# Ticket: Session-log coordination — session-families rule + recovery skill

- **Type:** docs
- **Priority:** P6
- **Tags:** process, docs, dx
- **Status:** draft
- **Responsible agent:** devops-doc
- **Agents (lifecycle):** project-manager (author/cutter); supervisor (implementer, rule landing — pending); devops-doc (implementer, skill authoring — pending); testing (pending); QA (pending); devops-lead (closer — pending)
- **Created:** 2026-10-09
- **Linked sessions:** `docs/sessions/2026-10-09.md`

## Goal

Concurrent lanes stop destroying each other's session-log appends: a session-families rule lands in `docs/house-rules.md` (supervisor-owned parent daily log plus dispatcher-assigned lettered children, one lane each), a break-glass session-log-recovery skill exists with a proven dry run, and the whole change verifies with green gates and zero rewrites of the existing corpus.

## Background / context

Three lanes appending to one append-only daily log cannot each commit it alone: the working tree holds a continuous run of foreign plus own lines with no separable hunk, so correct per-lane staging discipline does not prevent swept-index commits. This already happened repeatedly in the [2026-10-06 session, swept-commit incidents :915/:1270/:1814/:1892](../sessions/2026-10-06.md#L915), where lanes absorbed each other's uncommitted session sections into commits behind unrelated `Refs:` footers. The standing format-vs-append-only governance conflict ([house-rules.md:36](../house-rules.md#L36) vs [AGENTS.md:136](../../AGENTS.md#L136)) stays REPORTED, NOT RESOLVED — this ticket changes neither side of it. Grandfathering precedent for landing a rule prospectively without rewriting history follows the [ADR-026](../adr/ADR-026-recording-key-hierarchy.md) bundle pattern (relettered sections updated inbound anchors in the same commit; existing records left alone). The stamp-order and stamp-future gates ([gate-session-stamp-order.mjs](../../scripts/gate-session-stamp-order.mjs), [gate-session-stamp-future.mjs](../../scripts/gate-session-stamp-future.mjs)) need no changes: families keep every existing invariant (ascending stamps, file-date match, coverage), so there is nothing for the gates to learn.

Depends: user + supervisor decision of 2026-10-09 (rule shape, skill adoption, verification bar) — recorded in `docs/sessions/2026-10-09.md`.

References: [house-rules.md:36](../house-rules.md#L36); [ADR-026](../adr/ADR-026-recording-key-hierarchy.md); [2026-10-06 session](../sessions/2026-10-06.md#L915); [gate-session-stamp-order.mjs](../../scripts/gate-session-stamp-order.mjs); [gate-session-stamp-future.mjs](../../scripts/gate-session-stamp-future.mjs); [gate-doc-integrity.mjs](../../scripts/gate-doc-integrity.mjs).

## Scope

- In scope:
  - Land the session-families rule paragraph in `docs/house-rules.md` (parent daily log supervisor-owned; lettered children `YYYY-MM-DD<a…>-slug.md` one-lane-each; dispatcher assigns the letter; TEMPLATE section shape; mandatory Owner/Slice/Parent header; lanes touch only their letter; gates unchanged; coverage unchanged; forward-only; fused piles resolved by recovery, not extraction).
  - Author the session-log-recovery break-glass skill: runbook `docs/runbooks/session-log-recovery.md` plus a fail-closed helper script (`scripts/session-log-recovery.mjs`), authored in parallel by devops-doc.
  - Verification: rule present verbatim-approved, skill runbook exists, script `--dry-run` exits 0 on a fixture, gates green, zero edits to existing session/daily files.
- Out of scope / non-goals:
  - Touching, reordering, reformatting, or rewriting any existing daily/session file.
  - Rewriting history (swept commits stay recorded, never re-authored).
  - Teaching the stamp or doc-integrity gates new globs or checks.
  - Resolving the house-rules:36 vs [AGENTS.md:136](../../AGENTS.md#L136) governance conflict.

## Plan

1. Supervisor lands the session-families rule in `docs/house-rules.md` (verbatim-approved text, this turn): parent daily log supervisor-owned plus lettered children `YYYY-MM-DD<a…>-slug.md` one-lane-each, dispatcher assigns the letter, TEMPLATE section shape, mandatory Owner/Slice/Parent header, lanes touch only their letter, gates unchanged, coverage unchanged, forward-only, fused piles resolved by recovery not extraction.
2. devops-doc authors the break-glass skill in parallel: runbook `docs/runbooks/session-log-recovery.md` plus fail-closed helper script `scripts/session-log-recovery.mjs`; runbook names the script path, the `--dry-run` bar, and the fixture it runs against.
3. Verification (owner: devops-doc, witness: supervisor): rule paragraph present verbatim-approved; runbook exists; script `--dry-run` exits 0 on the runbook-named fixture; stamp gates plus doc-integrity gate green; implementation commits touch no `docs/sessions/` path.
4. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-09 | Type is `docs` (template has no `process` type; `process` rides in Tags) | Both close bars are governance prose — a house-rules paragraph and a runbook — plus a fail-closed helper that exists only to serve the runbook; no runtime behaviour changes, which the P6 record-correctness band corroborates. | `feature`: rejected — ships no product capability and would mislead dispatch into the build lanes. `patch`: rejected — fixes no defect in committed code. |
| 2026-10-09 | `Responsible agent` is devops-doc; supervisor named in Plan step 1, not in the pointer | The pointer names the single lane accountable for the NEXT committable action after the cut: the supervisor's rule landing happens inside the cutting turn itself, outside this ticket's commit sequence, so the first action this ticket must drive is devops-doc authoring the skill. | Pointing at supervisor: rejected — the field type is agent-name for the lane that acts next on the ticket, and the supervisor's landing is already decided and in flight, not driven by this ticket. Pointing at project-manager: rejected — cutter owns the index row, not the implementation. |
| 2026-10-09 | Rule shape is lettered children (`YYYY-MM-DDa-slug.md`) assigned by the dispatcher, not per-lane fragments or end-of-day merge duty | Letters keep every append committable without a waiver (one lane, one file, explicit pathspec stages cleanly); reuse the TKT-106a lettering convention lanes already read; no fragment registry to duplicate or drift; lettered files sort and discover next to their parent. | Per-lane fragment files with free names: rejected — uncoordinated names collide and need a registry, which is a second source of truth. End-of-day merge by one owner: rejected — freezes don't scale and the owner becomes the nightly blocker. |
| 2026-10-09 | Recovery skill ships as break-glass (runbook + fail-closed helper), not as steady-state tooling | Fused piles are the exception, not the flow: once lettered children land, nothing fuses, so steady-state tooling would be dead code guarding a shape the rule already prevents; break-glass keeps the recovery path written, dry-runnable, and out of the daily path. | Steady-state merge/split tooling: rejected — normalises the failure it should obsolete and needs maintenance against gate changes. Runbook-only with no helper: rejected — an untested prose procedure is the unverifiable step this repo's fast-lane minimums forbid. |
| 2026-10-09 | No subtickets: one ticket, two named slices (supervisor rule landing, devops-doc skill), single composed close bar | Both slices are atomic and parallel with no phase dependency, and the rule landing completes in the cutting turn; splitting would manufacture parent/child bookkeeping around work that closes in one verification pass. | Parent-plus-letters split: rejected — bureaucracy, not decomposition; each slice is already one lane with one close bar named in the Plan. |
| 2026-10-10 | Break-glass recovery attempted as dry-run only on docs/sessions/2026-10-09.md; --execute REFUSED, file left untouched | Dry-run BLOCK on 36 findings (34 multi-ticket ambiguous blocks plus 2 ticketless blocks 31 and 32); stamps themselves ascend (order gate PASS 702/0) so the FAIL is attribution-driven, not order-driven; runbook trigger unmet (all gates green, so per-lane commits are inconvenient not blocked) and hand-splitting 36 blocks needs lane-owner adjudication, not a unilateral rewrite. | --execute with waiver or hand-assigned Refs: rejected, would fabricate lane attribution against the atomic-commit gate and break append-only content rules. |
| 2026-10-10 | Max 2 concurrent lanes on shared-tree work (user ruling 2026-10-10, effective immediately for Supervisor dispatch; queued as an addition to the AC1 house-rules landing, not landed there in this slice) | The 10-09 fused pile (42 uncommitted headings, 36 attribution findings) scales with writer count; a cap of 2 bounds interleave probability, keeps git add -p separable, and keeps any future freeze blast radius small. 2, not 1, preserves parallel progress for genuinely disjoint slices. | Landing the cap in house-rules.md inside this slice: rejected, would collide with the pending verbatim-approved session-families paragraph (AC1); recorded here and effective via dispatch immediately instead. Unlimited lanes: rejected, recreates the 10-09 fusion shape. |
| 2026-10-10 | Runbook backup venue should be /var/tmp, not /tmp (follow-up owned by devops-doc; staged runbook left untouched in this slice) | Verified this machine: /tmp is tmpfs (RAM-backed, reboot wipes it), so a /tmp backup is one reboot from nonexistence; /var/tmp is POSIX reboot-persistent, on local btrfs disk, and still outside the repo. Standalone backup of 2026-10-09.md taken at /var/tmp/session-recovery/2026-10-09.md, sha256 1f7c9529d43ad727a18c9b9c6d8551dab7e9b2a9f9facddbf6ee5de63ef96f84, live-pre equals live-post equals backup (no drift). | Editing the staged runbook here: rejected, it is devops-doc's uncommitted scope. In-repo backup copy: rejected, duplicates 55 headings into gate-scanned corpus and risks sweep into a foreign commit. |
| 2026-10-10 | Live --execute refused with zero writes; repair needs (i) a skill scoping fix for 9 committed-prefix findings plus (ii) a user-approved Refs mapping for 26 uncommitted findings; finding count corrected to 35 (33 multi-ticket plus 2 ticketless), superseding the hand-counted 36 and 34 recorded earlier | --execute prints REFUSED and stops before quiesce, backup, and reset (live hash still 1f7c9529 after the attempt). The script inventories the whole file including committed blocks 5 to 13, whose 9 findings are immutable history no operator may edit; and it takes no mapping input, so the 26 uncommitted findings need adjudication outside it. Mechanical recount (37 FINDING-mentioning lines minus 2 meta lines) overrules the earlier hand count; content corrections arrive by new row, never by rewrite. | Hand-editing the committed prefix to clear its 9 findings: rejected, rewriting committed history. Manual replay without an approved mapping: rejected, the unilateral attribution fabrication already refused twice. |
| 2026-10-10 | Backed up the other 10 uncommitted session files to /var/tmp/session-recovery (drift-checked, all VERIFIED); 10-09 live hash re-confirmed unchanged | User-directed expansion of the 10-09 backup: 5 modified-tracked deltas plus 5 never-tracked files (1215 lines, no HEAD blob, the live copy was the sole copy) now have a reboot-safe second copy. Tracked count 33 versus 37 gate-scanned proves the gates enumerate by filesystem glob, so the five never-tracked files are gate-covered, not invisible. | Per-file replay or adjudication: still needs the approved mapping from the prior row; this slice copies bytes only, touches no content, and stages no foreign path. |
| 2026-10-10 | Landed the staged skill pair as 51dd6fc9 per the lane's recorded handoff, with a Gate-Override waiver for the two-root shape; the 106e slice then committed itself as 6b0cb665 | The 23:08:44 section named the Supervisor to commit rule-plus-skill, and the staged pair blocked every commit corpus-wide (the atomic gate scans the whole index, not just the pathspec). One deliverable spanning AC2 plus AC3 is one logical change, so the waiver documents the shape instead of manufacturing two commits; AC1 rule text stays pending and untouched. The dev lane was resumable and owned its commit, so only the index blockage was cleared, never its scope. | Splitting the skill into two single-root commits: rejected, two commits for one logical change. Committing the dev slice on its behalf: rejected, its lane owned it and was resumable. |

## Acceptance criteria

- [ ] AC1: Session-families rule paragraph is present in `docs/house-rules.md` in its user-verbatim-approved wording (carries the `session-famil` token). Pass bar: `grep -n "session-famil" docs/house-rules.md` exits 0; output pasted in `## Verification`.
- [ ] AC2: Recovery runbook exists at `docs/runbooks/session-log-recovery.md` and names the helper script path, the `--dry-run` bar, and its fixture. Pass bar: `test -f docs/runbooks/session-log-recovery.md && echo RUNBOOK_PRESENT` prints `RUNBOOK_PRESENT`.
- [ ] AC3: Helper script dry-runs green on the runbook-named fixture. Pass bar: `node scripts/session-log-recovery.mjs --dry-run <runbook-named fixture>` exits 0; output pasted in `## Verification`.
- [ ] AC4: Doc-integrity gate is green on the landing. Pass bar: `node scripts/gate-doc-integrity.mjs` exits 0; totals line pasted in `## Audit`.
- [ ] AC5: Session stamp gates are green on the landing. Pass bar: `node scripts/gate-session-stamp-order.mjs` exits 0 and `node scripts/gate-session-stamp-future.mjs` exits 0; verdict lines pasted in `## Audit`.
- [ ] AC6: No implementation commit of this ticket touches a `docs/sessions/` path (rule lands only in house-rules; skill adds only new files). Pass bar: for every landing SHA in `## Audit`, `git show --name-only --format='' <SHA> | grep -E '^docs/sessions/'` exits 1 (no match).

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Cut-time free-proof (2026-10-09): max numeric TKT on disk = 251 (`ls docs/tickets/TKT-*.md | sed -E 's/.*TKT-([0-9]+).*/\1/' | sort -n | tail -5` → 251); max in index = 251 (same extraction over `docs/tickets/README.md` → 251); `ls docs/tickets/TKT-252*` → no match. Next free: 252. Stamp gates pre-cut: `node scripts/gate-session-stamp-order.mjs` → `VERDICT: PASS` (700 stamps, 0 violations); `node scripts/gate-session-stamp-future.mjs` → `VERDICT: PASS` (AHEAD=0).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-09 | project-manager | Cut ticket + index row | Filed `docs/tickets/TKT-252-session-log-coordination.md`, Status draft, Priority P6; index row added; commit SHA pending (same commit as index row) |

## Risks / open questions

- Lanes keep appending to the parent daily file out of habit after the rule lands, re-fusing the pile the rule was built to prevent. Mitigations: every dispatch brief names the assigned letter-file explicitly; the coverage chase names files, not "the session log"; first fused pile after landing is recovered via the new skill and its cause recorded here, not silently extracted.
- Supervisor rule landing and devops-doc skill authoring interleave in one shared tree (both touch `docs/`). Mitigation: strict slice separation — supervisor stages only `docs/house-rules.md`, devops-doc only new runbook/script paths — both by explicit pathspec, neither `git add -A` nor amend.
- Open: exact helper-script CLI shape (`--dry-run` fixture argument form) is devops-doc's call at authoring time; AC3 binds the bar, not the flags — any rename updates AC3 in the same commit.
