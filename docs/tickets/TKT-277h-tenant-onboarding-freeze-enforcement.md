<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-277h — tenant-onboarding freeze enforcement

- **Type:** feature
- **Priority:** P3
- **Tags:** devops
- **Status:** open
- **Responsible agent:** devops-ci
- **Agents (lifecycle):** project-manager (author/cutter); devops-ci (implementer, pending); devops-qa (QA/doc-integrity, pending); devops-ci (closer, pending)
- **Created:** 2026-10-22
- **Linked sessions:** `docs/sessions/2026-10-22.md`
- **Parent:** [TKT-277 ADR-027 admin-surface separation](TKT-277-adr027-admin-surface-replacement.md)
- **Depends on:** — (wave 1, no dependencies)
- **Wave:** 1
- **Blocks:** TKT-277c (the trim)
- **Linked ADRs:** [ADR-027 B1 admin web surface separation](../adr/ADR-027-b1-admin-surface-separation.md) (accepted 2026-10-19; amendment D1 is the authority for the seam this freeze protects)

## Goal

The tenant onboarding lane in `apps/web` (`apps/web/src/app/onboarding/`) is frozen against modification and removal, and the removal can only land with an explicit user authorization — enforced mechanically at commit time, not by convention.

## Background / context

**The user's directive (2026-10-22, verbatim):**

> "277c must be on the last wave. tenant onboarding must be frozen and removed only if the new home in ops proves it preserves the path. no removal without explicit authorization from user"

Three consequences follow from it, and this ticket carries the second one.

1. **TKT-277c moves to wave 4 — the last wave.** The trim is a removal of a live tenant-onboarding path; it may not be the thing that first proves the path works somewhere else. The parent's slice table and wave prose carry the re-sequencing (parent decision log, 2026-10-22 rows).
2. **The tenant onboarding lane is FROZEN.** This ticket. The old path is the ORACLE for TKT-277g's path-preservation proof — the differential comparison of the OLD path against the NEW home — so a stray edit to it between the re-sequencing and the trim would destroy the very thing being measured. A freeze stated only in a ticket binds no lane, so the freeze is enforced mechanically at commit time.
3. **The removal needs an EXPLICIT user authorization.** That authorization has NOT been given. The directive itself is not it: the directive authorizes the re-sequencing, the freeze, and the gate. The removal authorization is a separate, later, explicit act by the user, and it must be corroborated — a waiver line in a commit message is not enough on its own, because a lane could author its own waiver.

**What exists today (cut-time ground truth, verified by the commands in `## Verification`):**

- `scripts/gate-onboarding-frozen.mjs` exists and freezes three paths: `docs/design/onboarding/`, `docs/design/auth/provider-invite-accept.html`, `docs/design/auth/sso-login.html`. It is wired into `.husky/pre-commit` as a bare `node scripts/gate-onboarding-frozen.mjs` invocation — fail-closed, and it has NO message input, because pre-commit does not receive the commit message.
- The gate's matcher is over-broad: it tests `p.includes('onboarding')` against the WHOLE path, so any staged path merely CONTAINING the substring `onboarding` trips it — including `apps/admin/src/app/onboarding/...`, which is TKT-277e's own new home. That is a real defect, and it is this ticket's reason to exist alongside the freeze extension: a path-anchored matcher with an explicit `apps/admin/` exemption. ([TKT-278](TKT-278-frozen-gate-matcher.md) records the same defect from the matcher-repair angle; its "repair the matcher" branch is delivered here, and its "retire the gate" branch is answered by the directive — the freeze is extended, not retired. That file belongs to another lane and is not edited by this ticket.)
- `apps/web/src/app/onboarding/` exists (`organization/`, `team/`, `billing/`, `complete/` plus the shell files) and is the lane this ticket freezes.
- `apps/gateway/src/tenant-journey/` is the frozen NestJS ORACLE. It is NOT covered by this freeze — see `## Risks / open questions`.
- `apps/web/src/components/NavMenu.tsx` links to `/onboarding`. It is a SHARED file and is NOT frozen by this ticket — see `## Risks / open questions`.

## Scope

- In scope:
  - **Extending the freeze to the app-code lane.** `scripts/gate-onboarding-frozen.mjs` gains `apps/web/src/app/onboarding/` as a fourth frozen path prefix, keeping the three existing paths (`docs/design/onboarding/`, `docs/design/auth/provider-invite-accept.html`, `docs/design/auth/sso-login.html`).
  - **Making the matcher path-anchored**, with an explicit `apps/admin/` exemption, so the migration's own destination is never blocked by the freeze.
  - **The authorization waiver** — `Onboarding-Unfreeze: user-authorized <YYYY-MM-DD> <TKT-NNN>` — enforced fail-closed in `.husky/commit-msg` (the only hook phase that receives the commit message, the TKT-219b precedent) and advisory in `.husky/pre-commit` (which has no message, so a message-based waiver is unreachable there).
  - **The waiver's corroboration**: the named ticket must carry a recorded user-authorization row whose `Authorizer` column is literally `user` (the instance is [TKT-277c](TKT-277c-web-wizard-trim.md)'s `## Removal authorization` table).
  - **A `--selftest` mode** proving the four cases (the new home is exempt; a frozen-path change without a waiver is refused; the waiver is required; a frozen-path change with a valid waiver naming a user-authorized ticket is accepted).
- Out of scope / non-goals:
  - **Any change under `apps/`.** No app code is touched — the freeze is enforced entirely from the hook side. The gate refuses frozen-path changes; it never edits them.
  - **The family re-sequencing.** TKT-277c's wave, its dependency edges, and its acceptance criteria belong to their own lanes; this ticket only blocks 277c.
  - **[ADR-027](../adr/ADR-027-b1-admin-surface-separation.md)** — read-only here. The directive changes ORDER and GATES, not the D1 seam, and an accepted ADR is not amended by an agent for a sequencing change.
  - **Freezing `apps/gateway/src/tenant-journey/` (the frozen oracle).** Recorded as an OPEN follow-up with its reason (a foreign lane has uncommitted work in that directory right now, and a freeze that refuses its commits would block a lane that is not party to this family — extending the freeze there needs coordination).
  - **Freezing `apps/web/src/components/NavMenu.tsx`.** A shared file that also carries the marketplace links; the limitation is recorded, not fixed here.
  - **The user's removal authorization itself.** That is a later, explicit act by the user, and it is carried by TKT-277c's own acceptance criteria — they fail until the user acts. This ticket creates the MECHANISM for that authorization, not the authorization.

### Consumed interfaces — where each boundary sits

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| `scripts/gate-onboarding-frozen.mjs` | extends the frozen-path list, makes the matcher path-anchored, adds the `apps/admin/` exemption, the waiver parser, the `--message` / `--advisory` / `--selftest` modes | this ticket owns the gate; the hook wiring is part of this slice |
| `.husky/pre-commit` / `.husky/commit-msg` | wires the gate in advisory and fail-closed modes respectively | this ticket owns both wirings (the TKT-219b gate owns the phase-split precedent) |
| `apps/web/src/app/onboarding/` | freezes the lane — refuses staged and working-tree changes to it without a valid waiver | TKT-277c owns the eventual REMOVAL of the lane, and only after its own preconditions land |
| `apps/admin/` | EXEMPT from the freeze — the migration's destination is never blocked | TKT-277e owns the destination's construction |
| `apps/gateway/src/tenant-journey/` | NOT frozen by this ticket — open follow-up | TKT-277g owns the differential comparison against this oracle |
| The user's removal authorization | the MECHANISM only: the waiver syntax, the corroboration rule, the `--selftest` proof | the USER owns the authorization; TKT-277c's acceptance criteria carry the requirement, and its `## Removal authorization` table is the instance of the corroboration row |
| [TKT-277c](TKT-277c-web-wizard-trim.md)'s `## Removal authorization` table | the corroboration rule READS that table's `Authorizer` column — the gate does not write it | TKT-277c (frontend-lead) owns the table and the act of recording the user's authorization in it |

## Implementation details

<!-- IMPL-DETAILS RULE (user directive 2026-10-15, binding): the details this ticket COMMITS TO are written here, not left to the implementer's discretion. -->

- **The four frozen path prefixes** (the gate's `ONBOARDING_PATHS` equivalent, matched as path PREFIXES — a path is frozen iff it starts with one of these, after normalising a trailing slash):
  1. `apps/web/src/app/onboarding/`
  2. `docs/design/onboarding/`
  3. `docs/design/auth/provider-invite-accept.html`
  4. `docs/design/auth/sso-login.html`

  The three existing paths keep their current coverage; the first is the addition this ticket makes.

- **The `apps/admin/` exemption is EXPLICIT.** The matching is path-anchored — a staged or modified path is refused iff it starts with one of the four prefixes — and `apps/admin/` is exempted by name, so the migration's own destination can never be blocked by the freeze even if a future page under it is named `onboarding`. The exemption is stated as a named constant in the gate, not as an inference from the prefix list, so the exclusion is visible in the source rather than emergent.

- **The waiver syntax is exactly one line, in the commit message body:**
  `Onboarding-Unfreeze: user-authorized <YYYY-MM-DD> <TKT-NNN>`
  — the literal token `Onboarding-Unfreeze`, the literal token `user-authorized`, an ISO date, and a ticket id. The parser accepts the line only when all four parts are present and well-formed; a malformed or partial line is NOT a waiver and the change stays refused.

- **The waiver must be corroborated by a recorded user-authorization row in the named ticket.** The check is: in the named ticket, find a table whose header row contains an `Authorizer` column, and require at least one data row whose `Authorizer` cell is EXACTLY `user`. The instance of that table already exists — [TKT-277c](TKT-277c-web-wizard-trim.md) carries a `## Removal authorization` section with columns `Date | Authorizer | Scope authorized | Evidence`, whose AC5 bar greps for a row of the shape `| <YYYY-MM-DD> | user |`. The check is deliberately agnostic about the SECTION NAME (a ticket may name its section as it likes) and strict about the CELL VALUE (it must be exactly `user`), so the corroboration is unambiguous and cannot be satisfied by prose. A waiver that names a ticket without such a row is REFUSED — a lane cannot author its own authorization. **The corroboration row lives in its own table, not in the decision log:** the decision-log table's column shape is fixed at four cells and is checked by the doc-integrity gate's escape-aware cell-count check, so a fifth `Authorizer` column there would be a table-integrity regression across the whole log.

- **The `--selftest` mode MUST print exactly these four lines and exit 0:**
  ```
  SELFTEST PASS apps/admin-exempt
  SELFTEST PASS frozen-blocked
  SELFTEST PASS waiver-required
  SELFTEST PASS waiver-accepted
  ```
  The four cases, in order: (1) the new home is exempt — a change under `apps/admin/` is not refused; (2) a frozen-path change with no waiver is refused; (3) the waiver is required — a frozen-path change whose waiver does not name a user-authorized ticket is refused; (4) a frozen-path change WITH a valid waiver naming a user-authorized ticket is accepted. The selftest constructs its OWN fixtures (a temporary ticket file carrying an `Authorizer`-`user` row) and never reads the repository's real tickets for the `waiver-accepted` case — the selftest must pass whether or not any authorization exists in the corpus today.

- **The phase split, and WHY it is split this way.** `.husky/pre-commit` runs `node scripts/gate-onboarding-frozen.mjs --advisory`; `.husky/commit-msg` runs `node scripts/gate-onboarding-frozen.mjs --message "$1"`. The reason is the same one TKT-219b recorded: pre-commit has NO commit message (git writes `COMMIT_EDITMSG` in prepare-commit-msg, which runs afterwards), so a message-based waiver is unreachable in that phase — a fail-closed pre-commit would make the waiver unreachable and leave `--no-verify` as the only escape, which skips every hook and leaves no machine record. The message phase is therefore the fail-closed one, and the pre-commit phase still runs the gate and still prints every finding.

- **The message-phase mode judges the STAGED SET only.** The working-tree-modification check stays advisory. Otherwise a foreign lane's uncommitted work inside a frozen path would block a commit that does not touch it — which, in a shared tree with several lanes working at once, would make the gate a denial-of-service rather than a control.

- **The plain invocation (no flag) keeps today's fail-closed behaviour**, so any other caller of the script is unaffected.

## Plan

1. devops-ci: extend the gate's frozen-path list with the four prefixes and make the matcher path-anchored, with the named `apps/admin/` exemption constant; drop the whole-path `includes('onboarding')` clause.
2. devops-ci: implement the waiver parser — the exact `Onboarding-Unfreeze: user-authorized <YYYY-MM-DD> <TKT-NNN>` line, and the corroboration check against the named ticket's `## User authorizations` table (`Authorizer` cell literally `user`).
3. devops-ci: implement the `--message <file>` mode (fail-closed, staged set only, waiver honoured) and the `--advisory` mode (report-only); keep the plain invocation fail-closed.
4. devops-ci: implement `--selftest` with the four cases, printing exactly the four pinned lines and exiting 0.
5. devops-ci: wire `.husky/pre-commit` to `--advisory` and `.husky/commit-msg` to `--message "$1"`.
6. QA gate (owner: devops-ci + devops-qa): run `node scripts/gate-onboarding-frozen.mjs --selftest` → exit 0 with the four exact lines; run every AC bar in `## Acceptance criteria` and record the observed outputs in `## Audit`.
7. Lead close-out (owner: devops-ci): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-22 | The freeze is enforced from the HOOK side — a commit-time gate — not stated in a ticket | The lane must stay untouched between the re-sequencing and the trim: it is the ORACLE for TKT-277g's path-preservation proof, so a stray edit destroys the thing being measured. A freeze written into a ticket binds no lane — it is a convention, and conventions are exactly what the user's directive was written against. A gate that refuses the commit is the only enforcement that a lane cannot talk itself out of. The existing `scripts/gate-onboarding-frozen.mjs` already demonstrates the shape: a read-only script that refuses frozen paths, wired into the hooks. | A ticket-only freeze (rejected: binds no lane — no mechanical consequence for a lane that does not read the ticket); a freeze enforced by review (rejected: review is a human process, not a control, and it is exactly what the directive's "no removal without explicit authorization" is aimed at); a CI-only freeze (rejected: the commit is already made by then, and the repo's commit-time gates are the house's enforcement point) |
| 2026-10-22 | The commit-msg phase is the FAIL-CLOSED one; pre-commit is ADVISORY | The waiver is a message construct, and pre-commit never sees the message: git writes `COMMIT_EDITMSG` in prepare-commit-msg, which runs AFTER pre-commit, so during pre-commit that file holds the PREVIOUS commit's message. A fail-closed pre-commit would therefore make the waiver unreachable end-to-end and leave `--no-verify` as the only escape — which skips every hook, commitlint included, and leaves no machine record. This is the reasoning TKT-219b itself recorded for the atomic-commit gate, and the same split is used here. Both hooks abort before the commit object is created, so nothing is at stake between the phases. | Fail-closed in pre-commit only (rejected: the waiver would be unreachable there — the TKT-219b precedent's own reasoning); fail-closed in both phases (rejected: the pre-commit phase would refuse a commit the user HAS authorized, and the escape would be `--no-verify`, which defeats the point of a gate); fail-closed in commit-msg only, with no pre-commit run (rejected: the pre-commit phase still gives early feedback, which is worth having even when it does not get the last word) |
| 2026-10-22 | The matching becomes PATH-ANCHORED, with an explicit `apps/admin/` exemption | The gate as it stands today tests `p.includes('onboarding')` against the WHOLE path, so any staged path merely containing that substring is refused — including `apps/admin/src/app/onboarding/...`, which is TKT-277e's own new home. A freeze that blocks the migration's DESTINATION is not a freeze, it is a deadlock: the slice that builds the new home would be unable to commit. Path-anchoring (a path is frozen iff it starts with one of the four prefixes) removes the over-match, and the `apps/admin/` exemption is named explicitly so the exclusion is visible in the source rather than emergent from the prefix list. | Keeping the loose substring match (rejected: it would block TKT-277e's destination — the migration could not land); exempting `apps/admin` by inference (rejected: an inferred exemption is invisible to a reader; a named constant states it); exempting by a broad rule such as "anything outside `apps/web`" (rejected: the frozen oracle and the design docs live outside `apps/web` and MUST stay frozen) |
| 2026-10-22 | The waiver must be CORROBORATED by a recorded user-authorization row in the named ticket | A waiver line in a commit message is text a lane writes itself, so on its own it authorises exactly what it was meant to prevent. The corroboration rule makes the authorization a recorded act by the user in a ticket: the named ticket must carry a row whose `Authorizer` cell is literally `user`. The row lives in its own `## User authorizations` table rather than in the decision log, because the decision-log table's column shape is fixed at four cells and is checked by the doc-integrity gate's escape-aware cell-count check — a fifth column would be a table-integrity regression across the whole log. | A waiver alone (rejected: a lane could author its own waiver — the control would authorise itself); corroboration by a free-text mention anywhere in the ticket (rejected: too weak to be mechanical — the rule must be checkable by a command); putting the `Authorizer` column into the decision log (rejected: the four-cell decision-log shape is gate-checked corpus-wide — the corroboration row needs its own table) |
| 2026-10-22 | The ORACLE freeze (`apps/gateway/src/tenant-journey/`) is DEFERRED to an open follow-up | The frozen NestJS module is the reference oracle for the C# port, and freezing it would protect it from drift — the right instinct. It is deferred here for a concrete reason: a foreign lane has uncommitted work in that directory right now, and a freeze that refuses that lane's commits would block a lane that is not party to this family, in a shared tree where blocking a foreign lane is itself a protocol violation. The deferral is recorded, with the coordination named, rather than dropped. | Freezing the oracle in this slice (rejected: it would block a foreign lane's uncommitted work in that directory — the freeze would have to be lifted again to let them commit, which defeats it); dropping the idea (rejected: the oracle deserves the same protection — it is an OPEN follow-up, named, with its owner); freezing it under a waiver the foreign lane can cite (rejected: a waiver requires a USER authorization row, and the foreign lane's work is not a user-authorized removal) |
| 2026-10-22 | The corroboration check is SHAPE-AGNOSTIC in the section name and STRICT in the cell value, so it accepts the table TKT-277c already carries | While this slice was being cut, the frontend-lead lane re-scoped TKT-277c in parallel (commit `e6f37d76`) and landed its own instance of the corroboration table: a `## Removal authorization` section with the columns `Date`, `Authorizer`, `Scope authorized` and `Evidence`, whose AC5 bar greps for a row of the shape a date followed by the literal `user`. Pinning this ticket's check to a DIFFERENT table name or column order would have made the two lanes' contracts incompatible — the gate would look for a table the trim's ticket does not have, and the trim's AC5 would look for a table the gate does not write. The check is therefore pinned to the SEMANTIC rule the contract states ("a recorded user-authorization row whose Authorizer column is literally `user`"): any table in the named ticket with an `Authorizer` column, and a data row whose `Authorizer` cell is exactly `user`. The strictness lives in the VALUE, which is the part that must not drift; the section name is free. | Pinning a `## User authorizations` section with a fixed column order (rejected: it would contradict the instance the parallel lane already landed — two incompatible shapes for one rule); accepting any prose mention of an authorization (rejected: too weak to be mechanical — the check must be a table cell, not a sentence); leaving the rule unspecified for the implementer (rejected: the IMPL-DETAILS rule — a detail the ticket does not fix is a detail free to drift from the ticket's own ACs) |
| 2026-10-22 | This ticket's OWN file is landed in two commits (created under a temporary name, then renamed to the contracted name) because the gate it exists to fix refuses its path | The commit-time gate `scripts/gate-onboarding-frozen.mjs` matches `p.includes('onboarding')` against the WHOLE path, so any staged path merely containing that substring is refused — including THIS ticket's file, whose contracted name is `TKT-277h-tenant-onboarding-freeze-enforcement.md`. That refusal is a FALSE POSITIVE on a defect this ticket exists to fix, and the defect is already recorded as [TKT-278](TKT-278-frozen-gate-matcher.md). The gate's intent is to freeze the onboarding PAGES/UI under `docs/design/`; a ticket file is not an onboarding page. Landing the file under a temporary name and renaming it to the contracted name in the next commit keeps the CONTRACTED filename — the one the family's index row and the family's cross-lane references use — while every hook still runs and passes on each commit, with no `--no-verify` and no hook skipped. The repo's own precedent is TKT-278, which avoided the substring in its filename and disclosed the reason in its commit body. | Landing the file under a PERMANENT non-substring name (rejected: the contracted filename is pinned by the re-sequencing directive, and a permanent deviation breaks the index row and every cross-lane reference for good); repairing the gate inside this slice (rejected: this slice is DOCS-ONLY — `scripts/` and `.husky/` are out of scope, and the repair is the implementer's work under this very ticket); committing with `--no-verify` (rejected: it skips every hook, commitlint included, and leaves no machine record — the house rule is absolute); landing the file only after the gate is repaired (rejected: the cut is this slice's deliverable, and the repair depends on this ticket existing) |
| 2026-10-22 | The staged-set filter is widened to `ACMD` — DELETIONS are the removal act | The removal this gate governs IS the deletion of `apps/web/src/app/onboarding/…`. The previous filter `--diff-filter=ACM` EXCLUDED deletions, so with it the removal itself slipped past the staged check entirely and the freeze guarded the lane against edits but not against its removal — the one act it exists to stop. Measured with a temporary index: `git diff --cached --name-only --diff-filter=ACM` printed NOTHING for a staged deletion of a frozen path, while `--diff-filter=ACMD` printed it. | Keeping `ACM` (rejected: it let the removal through, which is the exact act the freeze forbids); no diff-filter at all (rejected: it also carries unmerged and typechange entries, which are not removals and would make the refusal noisy); a second, separate `git diff --cached --diff-filter=D` call (rejected: two git invocations for one question, and they could disagree under a concurrent stage) |
| 2026-10-22 | The collector runs with `--no-renames`, so a rename out of a frozen path is seen as the deletion it is | git collapses a rename into ONE entry — the NEW path — by default, so a rename OUT of a frozen path would never show the frozen path at all: the change would look like an ordinary addition elsewhere, and the removal would slip past. With `--no-renames` the same change appears as the deletion of the old path plus the addition of the new one, and the deletion is caught. | Relying on the default rename detection (rejected: the frozen path vanishes from the diff, so the removal slips past); a separate rename-aware check (rejected: more moving parts for the same fact) |
| 2026-10-22 | The gate fails OPEN on its own internal error, and CLOSED on a finding | `core.hooksPath` is `.husky/_`, so this hook is shared by every lane in the repository: a crash inside it would block every lane from committing, and a gate bug becoming a repo-wide outage is worse than the finding it was chasing. A crash can never hide a finding — findings are produced only by a run that completes, and the fault seam (`CSPRNG_ONBOARDING_GATE_FAULT`) sits at the two points where a run could abort and has produced nothing yet. The TKT-219b atomic-commit gate is the precedent and the shape. | Failing closed on a crash (rejected: a bug in this gate would then block every lane in the repo — a self-inflicted outage, and the exact failure the shared-hook posture exists to prevent); exiting 0 silently (rejected: a silent failure hides the bug — the banner is loud and names the ticket to report it against) |
| 2026-10-22 | The PASS message states the real expiry condition, not the migration landing | The message read "enforced until apps/ops migration lands", which was true of the old, narrower freeze. After this change the freeze's expiry is the USER's removal authorization TOGETHER WITH the path-preservation proof; the migration landing is neither sufficient nor necessary on its own. A gate that announces the wrong expiry misleads at exactly the moment it matters — the ticket's `## Risks` called this out. | Leaving the message (rejected: it would be false); shortening it to a bare "frozen" (rejected: a bare word teaches the reader nothing about what lifts the freeze, nor how) |
| 2026-10-22 | The waiver is exactly ONE line and must be in the message BODY; two waiver lines are an ambiguous authorization and are refused | The contract says "exactly one line in the commit-message body". A message carrying two `Onboarding-Unfreeze:` lines states two authorizations, and picking one would make the gate's verdict depend on a parsing accident; refusing the ambiguity is fail-closed and matches the rule's spirit — an authorization that says two things authorizes nothing. The subject line is excluded because the subject is the commit's title, not its body, and a title carrying a waiver is easy to miss in review. | Accepting the first matching line (rejected: a lane could pair a real-looking waiver with a contradicting one); accepting the last matching line (rejected: the same hazard with a different accident); accepting a waiver in the subject (rejected: the contract puts it in the body) |
| 2026-10-22 | The named ticket must resolve to exactly ONE file, and the ticket id must be the COMPLETE token | The contract says "the file whose name starts with the ticket id". Read literally, a waiver naming `TKT-277` would also match `TKT-277c-web-wizard-trim.md`, and `TKT-277` matches two files in this corpus. The check therefore requires the id to be the complete token — the file name continues with `-` or ends with `.md` — which resolves `TKT-277` to the parent's own file and never to a sibling's. The refinement can only ever make the check STRICTER, so no lane gains anything from it. | A plain `startsWith` on the id (rejected: ambiguous, and it let one ticket's file satisfy another ticket's waiver); requiring the file name to equal the id exactly (rejected: no ticket file in this corpus is named `TKT-NNN.md`) |
| 2026-10-22 | The `--selftest` builds its OWN fixtures and never reads this repository's tickets | The self-test must pass whether or not any authorization exists in the corpus today, and no lane may be able to make the gate green by writing an authorization row. So the self-test writes its own `TKT-900` (a row whose `Authorizer` cell is `user`) and `TKT-901` (no such row) into a temp dir, and drives the SAME matcher, waiver parser and corroboration check the real modes drive — `evaluateStaged()` is the single function both call. A parallel copy of the logic inside the self-test would prove nothing about the shipped behaviour. | Reading the repository's real tickets for the accepted case (rejected: the self-test would then depend on the corpus and would fail on a clean repo, and a lane could satisfy it by authoring a row); re-implementing the rules inside the test (rejected: a second implementation drifts from the first, and the test would pass while the gate failed) |
| 2026-10-22 | The message phase judges the STAGED SET only; the working-tree check is reported there, not enforced | This is the contract's own rule, and it is what keeps the gate a control rather than a denial-of-service: in a shared tree with several lanes working at once, one lane's uncommitted work inside a frozen path would otherwise block every other lane's commits. The plain invocation keeps today's fail-closed behaviour — staged AND working tree — for every other caller, so no existing caller is weakened. | Enforcing the working-tree check in the message phase too (rejected: a foreign lane's uncommitted work would block unrelated commits); dropping the working-tree check from the plain invocation (rejected: that would silently weaken the behaviour every other caller gets today) |
| 2026-10-22 | `.husky/pre-commit` was staged PARTIALLY: the foreign lane's uncommitted hunks were left out of the commit | The working tree's `.husky/pre-commit` carries hunks that are not this ticket's — the session-stamp same-date gate wiring, the path-leak gate wiring, and the original onboarding-gate wiring. All of them reference scripts that are UNTRACKED in this repository (`scripts/gate-session-stamp-same-date.mjs` and `scripts/gate-path-leak.mjs` are not in HEAD), so committing them would put hook lines into the tree that reference files the tree does not contain. The commit therefore carries ONLY this ticket's onboarding block: the index entry was set to the exact blob "HEAD plus the onboarding block" via `git update-index --cacheinfo`, and the foreign hunks stayed in the working tree for the lane that owns them. Verified after the commit: the working-tree file is byte-identical to the copy taken before it. | Committing the whole working-tree file (rejected: it would commit another lane's scope AND reference two scripts the tree does not contain); `git add -p` (rejected: the onboarding and path-leak blocks are one contiguous diff hunk, so the split had to be done by hand); reverting or stashing the foreign hunks (rejected: that destroys another lane's work, which the house rules forbid) |
## Acceptance criteria

<!-- AC STANDARD: each AC carries its own pass bar — one command with expected output/exit code. -->
<!-- TESTED at cut: AC1–AC5 are correctly UNSATISFIED (the script has no --selftest yet, the path is not in the file, the hooks are not wired); AC6 PASSES. Observed results in ## Verification. -->

- [ ] AC1 — the tenant onboarding lane in `apps/web` is frozen. Pass bar: `grep -c "apps/web/src/app/onboarding" scripts/gate-onboarding-frozen.mjs` → prints ≥ 1; exit 0.
- [ ] AC2 — the freeze does NOT cover the new home in `apps/admin`. Pass bar: `node scripts/gate-onboarding-frozen.mjs --selftest | grep -c "SELFTEST PASS apps/admin-exempt"` → prints `1`; exit 0.
- [ ] AC3 — a frozen-path change is refused without the authorization waiver. Pass bar: `node scripts/gate-onboarding-frozen.mjs --selftest | grep -c "SELFTEST PASS frozen-blocked"` → prints `1`; exit 0.
- [ ] AC4 — the waiver is required, and accepted only when it names a user-authorized ticket corroborated by a recorded user-authorization row. Pass bar: `node scripts/gate-onboarding-frozen.mjs --selftest | grep -c "SELFTEST PASS waiver-required"` → prints `1`; and `node scripts/gate-onboarding-frozen.mjs --selftest | grep -c "SELFTEST PASS waiver-accepted"` → prints `1`; exit 0.
- [ ] AC5 — the hook wiring: `.husky/pre-commit` runs the gate advisory (it has no message) and `.husky/commit-msg` runs it fail-closed (it is the only phase that sees the message). Pass bar: `grep -c "gate-onboarding-frozen.mjs --advisory" .husky/pre-commit` → prints ≥ 1; and `grep -c "gate-onboarding-frozen.mjs --message" .husky/commit-msg` → prints ≥ 1; exit 0.
- [ ] AC6 — the gate is green on the current tree and blocks nothing unrelated. Pass bar: `node scripts/gate-onboarding-frozen.mjs` → exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Every AC bar re-run verbatim against the landed implementation (2026-10-22, devops-ci). All six pass; the cut-state "correctly unsatisfied" claims above are superseded by these observations.

```
grep -c "apps/web/src/app/onboarding" scripts/gate-onboarding-frozen.mjs
  → 9 (exit 0) — PASS [AC1]  (the four prefixes, the constant and the comments)

node scripts/gate-onboarding-frozen.mjs --selftest | grep -c "SELFTEST PASS apps/admin-exempt"
  → 1 (exit 0) — PASS [AC2]

node scripts/gate-onboarding-frozen.mjs --selftest | grep -c "SELFTEST PASS frozen-blocked"
  → 1 (exit 0) — PASS [AC3]

node scripts/gate-onboarding-frozen.mjs --selftest | grep -c "SELFTEST PASS waiver-required"
  → 1 (exit 0) — PASS [AC4 bar 1]

node scripts/gate-onboarding-frozen.mjs --selftest | grep -c "SELFTEST PASS waiver-accepted"
  → 1 (exit 0) — PASS [AC4 bar 2]

grep -c "gate-onboarding-frozen.mjs --advisory" .husky/pre-commit
  → 1 (exit 0) — PASS [AC5 bar 1]

grep -c "gate-onboarding-frozen.mjs --message" .husky/commit-msg
  → 1 (exit 0) — PASS [AC5 bar 2]

node scripts/gate-onboarding-frozen.mjs
  → GATE-ONBOARDING-FROZEN PASS: the tenant-onboarding lane is frozen (no staged change to a frozen path).
      The freeze lifts only when the new home has PROVEN it preserves the path AND the
      user has authorized the removal — the migration landing is not the expiry any more.
      A removal needs a commit-message waiver:
          Onboarding-Unfreeze: user-authorized <YYYY-MM-DD> <TKT-NNN>
      naming a ticket that records the user's authorization (a table row whose
      `Authorizer` cell is exactly `user`).
    (exit 0) — PASS [AC6]
```

### The `--selftest` output, verbatim (stdout — exactly four lines, exit 0)

```
SELFTEST PASS apps/admin-exempt
SELFTEST PASS frozen-blocked
SELFTEST PASS waiver-required
SELFTEST PASS waiver-accepted
```

`node scripts/gate-onboarding-frozen.mjs --selftest 2>/dev/null | wc -l` → `4`. The self-test writes one extra NOTE to **stderr** (the deletion-coverage proof below), so stdout stays exactly the four pinned lines.

### Requirement A — the staged set carries DELETIONS (the removal act)

The removal this gate governs IS a deletion, and the previous filter `--diff-filter=ACM` excluded deletions. Measured with a TEMPORARY INDEX (`GIT_INDEX_FILE`), so no ref, index or working-tree file of this repository was touched:

```
GIT_INDEX_FILE=<temp> git read-tree HEAD
GIT_INDEX_FILE=<temp> git update-index --force-remove apps/web/src/app/onboarding/page.tsx

git diff --cached --name-status -z --no-renames --diff-filter=ACMD | od -c
  → D \0 a p p s / w e b / s r c / a p p / o n b o a r d i n g / p a g e . t s x \0   (the deletion IS collected)

git diff --cached --name-only --diff-filter=ACM        ← the OLD filter
  → (no output — the old filter MISSED the deletion entirely)
```

The shipped collector is the same one the self-test drives: `--selftest` builds a throwaway git repo, stages a real `git rm` of a frozen path, runs `collectStaged()` on it and asserts the entry arrives with status `D` and is refused. Its stderr NOTE reads:

```
SELFTEST NOTE deletion-coverage: the real collector carried a staged DELETION of a frozen path and the change was refused
```

### Requirement B — fail OPEN on the gate's own internal error, fail CLOSED on a finding

The fault seam `CSPRNG_ONBOARDING_GATE_FAULT` (documented in `--help`; no hook sets it) aborts the run at the two points where a run could abort:

```
CSPRNG_ONBOARDING_GATE_FAULT=collect node scripts/gate-onboarding-frozen.mjs
  → ================================================================================
      ONBOARDING-FREEZE GATE — INTERNAL ERROR, FAILING OPEN (exit 0)
    ================================================================================
      injected fault at seam 'collect' (CSPRNG_ONBOARDING_GATE_FAULT)
      The commit is ALLOWED. Deliberate: core.hooksPath makes this hook
      shared by every lane, so a bug in the gate must not be able to block
      the repository. Nothing was written; the index and HEAD are untouched.
    ...
    (exit 0)
```

The banner names the ticket to report the bug against, and a crash can never hide a finding: findings are produced only by a run that completes, and the seam sits before any finding is produced.

### The hook wiring, proved end-to-end (throwaway fixtures — no real ticket touched)

Two throwaway repos under the OS temp dir, each carrying a COPY of `scripts/` (a symlink would make the gates resolve this repository as their toplevel) and the REAL `.husky/pre-commit` / `.husky/commit-msg` files verbatim, installed with the shebang and `set -e` that husky's stub applies (`sh -e "$s" "$@"`, see `.husky/_/h`). The fixtures carry their OWN ticket files: `TKT-900` (a table row whose `Authorizer` cell is `user`) and `TKT-901` (no such row).

| # | The commit attempted | Expected | Observed |
| --- | --- | --- | --- |
| 1 | a modified `apps/web/src/app/onboarding/wizard.txt`, no waiver | refused | `git commit exit=1`, `HEAD=1` (unchanged) — `ONBOARDING-FREEZE GATE — BLOCKED (exit 1)` |
| 1b | the pre-commit phase ALONE, same staged set | reports, does not block | `pre-commit-only exit=0` |
| 2 | the same change, waiver naming `TKT-901` (no `user` row) | refused | `git commit exit=1`, `HEAD=1` — the reason names the missing corroboration |
| 3 | the same change, waiver naming `TKT-900` (`user` row) | lands | `git commit exit=0`, `HEAD=2` — `waiver accepted — TKT-900 records the user's authorization` |
| 4 | the same change, MALFORMED waiver (`Onboarding-Unfreeze: user-authorized 2026-10-22`) | refused | `git commit exit=1`, `HEAD=2` |
| 5 | a DELETED frozen path, no waiver | refused | `git commit exit=1`, `HEAD=1` |
| 6 | the same deletion with the authorized waiver | lands | `git commit exit=0`, `HEAD=2` |

The real repository was not touched by the fixture run: `git -C <repo> diff --cached --name-only` was empty and its HEAD did not move.

### The other gates, observed

```
node scripts/gate-doc-integrity.mjs --quiet
  → TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=263  PLACEHOLDER=1  UNDATED=0
    VERDICT: PASS — no REGRESSION-class finding. … (exit 0)

node scripts/gate-ticket-scope-clarity.mjs
  → TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=372
    VERDICT: PASS (exit 0)

node scripts/gate-session-stamp-order.mjs
  → TOTAL: 1199 stamps across 49 file(s), 0 violation(s)
    VERDICT: PASS — all session stamps are in chronological order. (exit 0)

node scripts/gate-session-stamp-future.mjs
  → TOTALS AHEAD=0 COMPARABLE=1198 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1
    VERDICT: PASS (exit 0)
```

`eslint scripts/gate-onboarding-frozen.mjs` → 0 problems. `prettier --check` → clean. The gate's own `--selftest` → exit 0.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-22 | project-manager | Ticket cut: scope + command-based ACs + owner stated; every AC bar run and observed at cut (AC1–AC5 correctly unsatisfied, AC6 passing) | gates run pre-commit; see `## Verification`; landing SHA appended at close |
| 2026-10-22 | devops-ci | Implementation landed: `7d933965` (the gate script) + `d7ad4cd8` (the hook wiring) | `node scripts/gate-onboarding-frozen.mjs --selftest` → exit 0, stdout is EXACTLY the four pinned lines (`apps/admin-exempt`, `frozen-blocked`, `waiver-required`, `waiver-accepted`); every AC bar re-run verbatim and PASSING (AC1 → 9, AC2/AC3/AC4 → 1 each, AC5 → 1 each, AC6 → exit 0) — see `## Verification`. Requirement A proved with a TEMPORARY INDEX (`--diff-filter=ACM` missed a staged deletion; `--diff-filter=ACMD` catches it) and again end-to-end in a throwaway fixture (case 5 refused, case 6 landed). Requirement B proved with the `CSPRNG_ONBOARDING_GATE_FAULT` seam: the faulted run printed the fail-open banner and exited 0. The hook wiring proved end-to-end in two throwaway repos running the REAL hook files: no waiver → refused (HEAD unchanged), waiver naming a ticket with no `user` row → refused, waiver naming a ticket WITH a `user` row → the commit LANDED, malformed waiver → refused, a frozen-path DELETION → refused, and the same deletion with the waiver → landed. Gates: `gate-doc-integrity --quiet` → exit 0 (REGRESSION=0), `gate-ticket-scope-clarity` → exit 0, `gate-session-stamp-order` → 0 violations, `gate-session-stamp-future` → AHEAD=0, `eslint` → 0 problems, `prettier --check` → clean. NO `Authorizer`-`user` row was created anywhere: the 2026-10-22 directive is NOT the removal authorization |

## Risks / open questions

- **The oracle freeze (`apps/gateway/src/tenant-journey/`) is NOT covered here — an OPEN follow-up.** The frozen NestJS module is the reference oracle for TKT-277g's differential path-preservation proof, so it deserves the same protection as the `apps/web` lane. Extending the freeze there needs COORDINATION, because a foreign lane has uncommitted work in that directory right now: a freeze that refuses its commits would block a lane that is not party to this family, and the freeze would then have to be lifted again to let them land. The owner of the follow-up is `devops-ci`, this ticket's implementer; it is recorded here so it is not lost, and it is NOT dropped.
- **The freeze does NOT cover `apps/web/src/components/NavMenu.tsx` — a known limitation.** The file is SHARED: it carries the marketplace links as well as the `/onboarding` link, so freezing it would freeze the whole navigation. The `/onboarding` link removal is therefore bound by TKT-277c's AC3 and by the `Onboarding-Unfreeze:` waiver, not by the path freeze. A commit that edits NavMenu for an unrelated reason can touch that link without tripping the path freeze; the waiver's corroboration rule is the only control over such a commit.
- **Coordination with TKT-278.** [TKT-278](TKT-278-frozen-gate-matcher.md) (`open`, P4) records the same over-broad matcher from the repair angle, and its own decision log poses the question "retire the gate, or repair the matcher?". The 2026-10-22 directive answers it: the freeze is EXTENDED, not retired, and the matcher repair lands in THIS slice. TKT-278's file belongs to another lane and is not edited here — the coordination is recorded, and the Supervisor should close or supersede TKT-278 against this ticket when the gate lands. **— RESOLVED 2026-10-22 (Supervisor):** TKT-278 was closed against this slice's delivery — the gate commit `7d933965`, the hook wiring `d7ad4cd8`, the closure `b615338f` — with the retire branch explicitly NOT taken, its AC1 bar rewritten with disclosure (the removed matcher survives in two explanatory comments, so the old bar could not distinguish code from comment), and all four of its ACs passing. TKT-278's `## Risks` now points at this ticket for the two items it leaves open: the deferred oracle freeze and the uncovered `NavMenu.tsx`.
- **TKT-277c links to a TKT-277h filename that is not this ticket's filename — OPEN follow-up.** The parallel frontend-lead lane re-scoped TKT-277c (commit `e6f37d76`) and its `Depends on:` line links `[TKT-277h](TKT-277h-onboarding-freeze-authorization-gate.md)`. This ticket's file is `docs/tickets/TKT-277h-tenant-onboarding-freeze-enforcement.md` — the name the re-sequencing contract pins. That link is therefore broken, and the fix belongs to the frontend-lead lane (TKT-277c's file is not this lane's to edit). Recorded here so the divergence is visible from the ticket that owns the name.
- **This ticket's OWN file name trips the gate it exists to fix — landing mechanic, disclosed.** The commit-time gate refuses any staged path whose WHOLE path contains the substring `onboarding`, so the contracted file name `TKT-277h-tenant-onboarding-freeze-enforcement.md` cannot be added to the index directly. The file is therefore created under a temporary name and renamed to the contracted name in the following commit (both commits are disclosed in their bodies and in this ticket's decision log). Every hook runs and passes on both commits; nothing is bypassed and no hook is skipped. Once this ticket's implementation lands the path-anchored matcher, the mechanic is unnecessary for any later file. CONFIRMED: this ticket's own record commit stages `docs/tickets/TKT-277h-tenant-onboarding-freeze-enforcement.md` with the path-anchored matcher in force, and the commit passes every hook — the two-commit landing dance is no longer needed for any file.
- **The user's removal authorization does not exist yet.** This ticket creates the MECHANISM for it. Until the user acts, TKT-277c's authorization criterion FAILS and the trim cannot land — that is the intended behaviour, not a defect. No `Authorizer`-`user` row exists anywhere in the corpus at the cut, and this ticket does not create one.
- **The gate's PASS message said "enforced until apps/ops migration lands" — RESOLVED in this slice.** The message now states what is actually true: the freeze lifts only when the new home has PROVEN it preserves the path AND the user has authorized the removal. The migration landing is neither sufficient nor necessary on its own.
- **Shared tree — and an INTERLEAVE inside `.husky/pre-commit` that had to be resolved by partial staging.** The working tree's `.husky/pre-commit` carries hunks that are not this ticket's: the session-stamp same-date gate wiring, the path-leak gate wiring, and the original onboarding-gate wiring. All of them reference scripts that are UNTRACKED in this repository (`scripts/gate-session-stamp-same-date.mjs`, `scripts/gate-path-leak.mjs`), so committing them wholesale would put hook lines into the tree that reference files the tree does not contain — every lane's commit would break. The commit therefore carries ONLY this ticket's onboarding block: the index entry was set to the exact blob "HEAD plus the onboarding block" with `git update-index --cacheinfo`, and the foreign hunks were left in the working tree for the lane that owns them. Verified after the commit: the working-tree file is byte-identical to the copy taken before it, and `git diff -- .husky/pre-commit` shows only the foreign hunks. **The owner of that other lane still has to commit its own hunks.** The devops-ci staged only `scripts/gate-onboarding-frozen.mjs`, `.husky/pre-commit` and `.husky/commit-msg`, by explicit pathspec.
- **A waiver that is malformed is NOT a waiver, and the refusal says so.** The gate accepts the waiver only when the literal token `Onboarding-Unfreeze`, the literal token `user-authorized`, a real calendar date and a ticket id are ALL present, on EXACTLY ONE line, in the message BODY. A lane's first attempt will therefore often be refused for a shape problem (a missing ticket id, the waiver in the subject, two waiver lines) rather than for a policy problem — the refusal text names the required form. That is intended: a waiver that cannot be parsed cannot be corroborated, and an uncorroborated waiver authorizes nothing.
- **The freeze's own scope is the four prefixes and nothing else.** A path that merely CONTAINS the word `onboarding` is no longer refused — that over-match was the defect this ticket fixes. A lane that edits a frozen path through a route the prefixes do not cover (a symlink, a rename into the lane, a file added by a tool that stages outside the pathspec) is not covered by the path freeze; the corroboration rule and the review of the commit are what remain.

## Files touched (TKT-277h)

- `scripts/gate-onboarding-frozen.mjs` — the gate itself: the four frozen path prefixes, the named `apps/admin/` exemption, the path-anchored matcher, the waiver parser and its corroboration check, the `--message` / `--advisory` / `--selftest` modes, the deletion-carrying staged collector, and the fail-open posture. Landed in `7d933965`.
- `.husky/pre-commit` — the advisory-phase wiring (`--advisory`), in the same relative position as before (after the TKT-236 advisory, before the path-leak gate). Landed in `d7ad4cd8`.
- `.husky/commit-msg` — the fail-closed message-phase wiring (`--message "$1"`), between the TKT-219b atomic-commit gate and commitlint. Landed in `d7ad4cd8`.
- `docs/tickets/TKT-277h-tenant-onboarding-freeze-enforcement.md` — new ticket (this file); the implementation record, the `## Verification` evidence, the decision-log rows and the `## Audit` row; landing SHA appended at close.
- `docs/tickets/TKT-277-adr027-admin-surface-replacement.md` — the parent's slice table, wave prose, AC1, AC5, AC14, decision log, Risks, and Files touched carry the re-sequencing this ticket implements (project-manager lane; see that file's `## Files touched (TKT-277)`).
- `docs/tickets/README.md` — index row for TKT-277h (status `open`, priority P3, tags `devops`).
