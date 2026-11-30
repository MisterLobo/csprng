<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: gate-onboarding-frozen.mjs over-broad matcher — scope to frozen paths or retire

- **Type:** bugfix
- **Priority:** P4
- **Tags:** devops, security
- **Status:** done
- **Responsible agent:** project-manager
- **Agents (lifecycle):** project-manager (author/cutter)
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`

## Goal

`scripts/gate-onboarding-frozen.mjs` freezes the onboarding pages/UI mockups until the apps/ops migration lands, but its path matcher at lines 32–33 tests `p.includes('onboarding')` against the WHOLE path — so ANY staged or modified path containing the substring `onboarding` trips the gate, including ticket filenames, documentation, or unrelated source files. The matcher must be scoped to the actual frozen paths, or the gate retired if its expiry condition is met.

## Background / context

**The defect.** `scripts/gate-onboarding-frozen.mjs:32-33`:

```js
const hits = staged.filter(p => ONBOARDING_PATHS.some(b => p.startsWith(b.replace(/\/$/, '')) || p.includes('onboarding')));
const hitsMod = modified.filter(p => ONBOARDING_PATHS.some(b => b => p.startsWith(b.replace(/\/$/, '')) || p.includes('onboarding')));
```

The `|| p.includes('onboarding')` clause is a whole-path substring test. It is redundant with the `ONBOARDING_PATHS` prefix check for paths that start with the frozen directories, and it is over-broad for any path that merely CONTAINS the substring `onboarding` anywhere in its name. The gate's intent is to freeze the onboarding pages/UI mockups — `docs/design/onboarding/` and two files under `docs/design/auth/` — not to reject any file whose name happens to contain the word "onboarding".

**Reproduction.** Staging any file whose path contains the substring `onboarding` but is NOT under the frozen directories trips the gate. Concrete example: the TKT-277 ticket file `docs/tickets/TKT-277-adr027-admin-surface-replacement.md` — its filename does NOT contain "onboarding", so it was unaffected, but a hypothetical `TKT-XXX-tenant-onboarding-replacement.md` would be. More directly: `git add docs/design/onboarding/README.md` works (matches the prefix), but `git add some/other/onboarding-notes.md` also trips the gate despite being outside the frozen tree. The gate's own PASS message reads "enforced until apps/ops migration lands" — TKT-277 IS the apps/ops migration, so the expiry condition may now be met.

**The frozen paths.** `ONBOARDING_PATHS` (lines 8–12) lists:
- `docs/design/onboarding/`
- `docs/design/auth/provider-invite-accept.html`
- `docs/design/auth/sso-login.html`

**The expiry interaction.** The gate's PASS message (line 45): "enforced until apps/ops migration lands." TKT-277 (accepted ADR-027) is the apps/ops migration — it moves the tenant onboarding lane to `apps/ops` and `apps/admin`. The question for whoever picks up this ticket: is the freeze's expiry condition now met? If TKT-277's implementation lands the onboarding migration, the gate should be retired (removed from `.husky/pre-commit`), not just repaired. If TKT-277 is still in flight, the gate stays but its matcher is fixed.

## Scope

In scope:
  - Fix the over-broad matcher in `scripts/gate-onboarding-frozen.mjs:32-33` so it only trips on paths under the actual frozen directories/files listed in `ONBOARDING_PATHS`.
  - Decide whether the gate's expiry condition ("until apps/ops migration lands") is met by TKT-277's acceptance. If met, retire the gate (remove from `.husky/pre-commit` and delete or archive the script). If not yet met, repair the matcher and keep the gate.
  - The freeze itself must NOT be weakened: the onboarding pages/UI mockups under `docs/design/onboarding/` and the two `docs/design/auth/` files remain frozen until the gate is retired or the freeze is formally lifted.

Out of scope / non-goals:
  - Any change to the onboarding mockup content itself — the gate freezes the mockups; this ticket fixes the gate's matcher, not the mockups.
  - Any change to TKT-277's scope or implementation — TKT-277 is the apps/ops migration that may trigger the expiry.
  - Any other gate script — this is scoped to `gate-onboarding-frozen.mjs` only.

## Implementation details

The fix direction depends on the expiry decision:

**If the expiry condition IS met (TKT-277's migration has landed):** retire the gate. Remove the `node scripts/gate-onboarding-frozen.mjs` line from `.husky/pre-commit`. Archive or delete the script. Record the retirement in the decision log with the reasoning.

**If the expiry condition is NOT yet met (TKT-277 still in flight):** repair the matcher. Replace the `|| p.includes('onboarding')` clause with a proper path-prefix check that only matches paths under the `ONBOARDING_PATHS` entries. The `startsWith` check already does this correctly — the `|| p.includes('onboarding')` is the defect. The fix is to remove the `|| p.includes('onboarding')` from both lines 32 and 33, leaving only the `startsWith` prefix test. This preserves the freeze's full strength for the actual frozen paths while no longer rejecting unrelated files whose names happen to contain "onboarding".

## Plan

1. **Decide the expiry condition.** Check whether TKT-277's apps/ops migration has landed (status `done` or implementation complete). If landed → retire the gate. If not → repair the matcher.
2. **Apply the chosen fix.** Either remove the gate from `.husky/pre-commit` (retire) or remove the `|| p.includes('onboarding')` clauses from lines 32–33 (repair).
3. **QA gate (owner: testing + QA agents):** run the ticket's scoped suite — the gate script's exit codes for both a frozen-path change (should trip) and a non-frozen-path change containing "onboarding" (should NOT trip). Record results in `## Audit`.
4. **Lead close-out (owner: team lead):** verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

**Outcome (2026-10-22) — the "retire" branch was NOT taken; the "repair" branch was, and the freeze was EXTENDED.** Step 1's premise ("if TKT-277's migration has landed → retire") is superseded by the user's 2026-10-22 directive: the tenant onboarding lane is to be "frozen and removed only if the new home in ops proves it preserves the path. no removal without explicit authorization from user". The migration landing is therefore NOT the expiry condition — the freeze lifts only when the new home has proven it preserves the path AND the user has explicitly authorized the removal, and that authorization does not exist. The repair landed in [TKT-277h](TKT-277h-tenant-onboarding-freeze-enforcement.md) (`7d933965` + `d7ad4cd8`); this ticket's slice is DOCS-ONLY and records the close. **The 2026-10-22 directive is NOT the removal authorization.** See the decision log and `## Audit`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-19 | Ticket number 278 taken after verifying it is free | Verified free at cut: no `TKT-278-*.md` file exists anywhere in the repo (0 find matches), no index row in `docs/tickets/README.md` references it, and no other ticket references TKT-278. The highest existing ticket is TKT-277 (cut earlier the same day). | Taking 279 (rejected: 278 is free and is the next sequential number); leaving the number unverified (rejected: in a shared tree, an unverified number is how two lanes collide) |
| 2026-10-22 | The substance of this ticket is DELIVERED by [TKT-277h](TKT-277h-tenant-onboarding-freeze-enforcement.md): the matcher is repaired and the freeze is EXTENDED, not retired | This ticket recorded one defect (the whole-path matcher `p.includes('onboarding')`) and one open question ("retire the gate, or repair the matcher?"). Both are now answered and landed. The repair: `7d933965` (`feat(scripts): freeze the tenant onboarding lane and require an unfreeze waiver`) rewrote the gate — path-anchored prefix matching over four frozen prefixes, a named `apps/admin/` exemption, the `Onboarding-Unfreeze: user-authorized YYYY-MM-DD TKT-NNN` waiver with its corroboration rule, the `--message` / `--advisory` / `--selftest` modes, and a fail-open-on-internal-error posture; `d7ad4cd8` (`chore(hooks): enforce the onboarding freeze at commit time`) wired the hooks (pre-commit advisory, commit-msg fail-closed); `654572a2` (`docs(tickets): record TKT-277h's implementation and gate evidence`) recorded TKT-277h's own evidence. The expiry question is answered by the user's 2026-10-22 directive — "tenant onboarding must be frozen and removed only if the new home in ops proves it preserves the path. no removal without explicit authorization from user" — which requires the lane to stay FROZEN until the new home has proven it preserves the path AND the user has authorized the removal. The migration landing is therefore neither sufficient nor necessary on its own, and the gate's PASS message was corrected to say exactly that. TKT-277h's own decision log records the same conclusion with its reasoning and its rejected alternatives. | Closing as a duplicate WITHOUT a pointer to the delivery (rejected: the reader would lose the route to the commits that actually repaired the matcher and the reason the freeze was extended); leaving the ticket open (rejected: a delivered defect that still reads as live sends the next lane to redo work that has landed, and the open question keeps inviting a retirement the user's directive forbids); retiring the gate here (rejected: the directive requires the freeze to hold until the path-preservation proof lands AND the user authorizes the removal — neither has happened, and the 2026-10-22 directive is NOT the removal authorization); repairing the matcher in this slice (rejected: the repair landed in TKT-277h, which owns `scripts/` and `.husky/`; this slice is DOCS-ONLY and must not touch another lane's delivered code) |
| 2026-10-22 | AC1's pass bar is REWRITTEN so that it reads the CODE with the comment lines filtered out; AC1's text is otherwise unchanged | The original bar was `grep -c "p.includes('onboarding')" scripts/gate-onboarding-frozen.mjs` → prints `0`. The loose matcher IS gone from the code, but the string survives in two explanatory COMMENTS in the repaired script — the header comment at `scripts/gate-onboarding-frozen.mjs:24` and the `isFrozenPath` doc comment at `:182` — which document what the old matcher did and why it was replaced. The bar cannot distinguish "the code does it" from "a comment records that it used to": a bar whose shape cannot match the artifact it targets is the TKT-277 lesson, recorded there in its own decision log as "AC pass-bar audit: 3 defective bars rewritten (AC3 bar1, AC3 bar2, AC4)". The rewritten bar filters the comment lines out first, so it measures the code. This is disclosed the same way TKT-277's own AC3/AC4 bar rewrites were disclosed. | Leaving the bar as it was and closing on a waiver (rejected: that would hide a genuinely defective bar — the ticket would close carrying a pass bar that correct code can never satisfy, and a later reader would think the matcher might still be present); deleting the two comments so the original bar passes (rejected: the comments ARE the record of what the repair changed — they are how a reader tells the path-anchored matcher from the old whole-path one, and erasing them to satisfy a grep destroys evidence to make a test green); filtering out every non-code line rather than just the comment lines (rejected: the bar must still catch a matcher that appears in a string or a template literal, and the comment-line filter does not remove those) |
| 2026-10-22 | The rewritten AC1 bar's expected exit status is recorded as `1` — grep's no-match status — and not `0` | The closure brief stated the rewritten bar as "prints `0`; exit 0". The observed behaviour is that `grep -c` exits `1` when it selects no lines, so the printed count `0` and the exit status `1` are the SAME fact: a zero count is reported as a no-match status. The printed count is the assertion, and a surviving matcher would print `N` and exit `0` — the failure direction. Recording "exit 0" would state an exit code the command cannot produce, which is the same class of defect (a bar whose stated expectation contradicts the artifact it targets) that this rewrite was made to cure. | Writing "exit 0" because the brief said so (rejected: it is false, and an agent running the bar would see exit 1 and read a passing bar as failing); appending `\|\| true` to the command so the exit status is `0` (rejected: that makes the exit code vacuous — the command would exit `0` whether the count is `0` or `5`, so the bar's exit status would carry no information at all); adding a `; test $? -eq 1` suffix to map grep's status onto `0` (rejected: it works, but it is opaque, and the mapping it performs is exactly what the AC text now states in words) |

## Acceptance criteria

Each AC carries its own pass bar — one command or one observable check with its expected output/exit code.

- [x] AC1 — the gate script no longer contains the over-broad `p.includes('onboarding')` matcher. Pass bar — reads the CODE with the comment lines filtered out, so a comment that documents the removed clause is not counted as the clause: `grep -vE '^\s*(//|\*|/\*)' scripts/gate-onboarding-frozen.mjs | grep -c "includes('onboarding')"` → prints `0`; the command's exit status is `1` — grep's no-match status, which is how a zero count is reported — so the PRINTED COUNT is the pass signal (a surviving matcher would print `N` and exit `0`, which is the failure direction). (If the gate was retired/deleted, the file does not exist and the bar is satisfied by the file's absence — record that case explicitly. If the gate was repaired, the matcher is gone.) The case that applied here: the gate was REPAIRED, not retired — the repair landed in TKT-277h (`7d933965`). This bar was REWRITTEN on 2026-10-22, because the original one could not tell code from a comment documenting the removed clause; the rewrite is disclosed with its reasoning and its rejected alternatives in the decision log.
- [x] AC2 — a staged change to a path UNDER the frozen directories still trips the gate. Pass bar: `echo "test" >> docs/design/onboarding/README.md && git add docs/design/onboarding/README.md && node scripts/gate-onboarding-frozen.mjs; echo "EXIT:$?"; git reset -q HEAD docs/design/onboarding/README.md && git checkout -- docs/design/onboarding/README.md` → prints `GATE-ONBOARDING-FROZEN` and exits `1`. (The freeze's strength is preserved for the actual frozen paths — the gate still trips on a real frozen-path change.) Run inside a THROWAWAY DETACHED WORKTREE (`<scratch>/tkt278-verify`), never in the shared tree — the bar appends to a FROZEN path and stages it.
- [x] AC3 — a staged change to a path containing "onboarding" but NOT under the frozen directories does NOT trip the gate. Pass bar: `echo "test" > docs/tickets/onboarding-test-file.md && git add docs/tickets/onboarding-test-file.md --intent-to-add && node scripts/gate-onboarding-frozen.mjs; echo "EXIT:$?"; git reset -q HEAD docs/tickets/onboarding-test-file.md && rm -f docs/tickets/onboarding-test-file.md` → prints `GATE-ONBOARDING-FROZEN PASS` and exits `0`. (The over-broad matcher is gone — a file whose name contains "onboarding" but is outside the frozen tree no longer trips the gate.) Run inside the same THROWAWAY WORKTREE, never in the shared tree — the bar creates a file in the shared `docs/tickets/` corpus and stages it. The PASS message is now LONGER than at cut (it states the real expiry condition), but it still BEGINS with `GATE-ONBOARDING-FROZEN PASS`, which is what this bar greps for.
- [x] AC4 — the expiry decision is recorded. Pass bar: `grep -c "expiry\|retire\|TKT-277" docs/tickets/TKT-278-frozen-gate-matcher.md` → prints ≥ 1; exit 0. (The decision log records whether the gate was retired or repaired, and the reasoning references TKT-277's expiry condition.) The decision recorded here: REPAIRED, and the freeze EXTENDED rather than retired — see the decision log.

## Verification

All four AC bars re-run against the landed implementation (2026-10-22, project-manager lane). The cut-state block is superseded by these observations.

**AC2 and AC3 MUTATE the tree** — AC2 appends to a FROZEN path (`docs/design/onboarding/README.md`) and stages it, and AC3 creates a file in the shared `docs/tickets/` corpus and stages it. Both were therefore run VERBATIM inside a THROWAWAY DETACHED WORKTREE (`git worktree add --detach <scratch>/tkt278-verify HEAD`), never in the shared tree. The shared tree's index, working tree and HEAD were never staged, modified or reset by this slice. The worktree was removed afterwards (`git worktree remove --force <scratch>/tkt278-verify`, then `git worktree prune`).

```
=== AC1 — the REWRITTEN bar (the code, with the comment lines filtered out) ===
$ grep -vE '^\s*(//|\*|/\*)' scripts/gate-onboarding-frozen.mjs | grep -c "includes('onboarding')"
0
exit:1
PASS [AC1] — the exit status is grep's no-match status; the PRINTED COUNT `0` is the pass signal (a surviving matcher would print `N` and exit `0`). The two surviving occurrences of the string are BOTH comment lines — the header comment at scripts/gate-onboarding-frozen.mjs:24 and the isFrozenPath doc comment at :182 — which is exactly why the original bar could not tell code from a comment.

=== AC2 — a staged change UNDER a frozen directory still trips the gate ===
(run inside <scratch>/tkt278-verify)
$ echo "test" >> docs/design/onboarding/README.md && git add docs/design/onboarding/README.md && node scripts/gate-onboarding-frozen.mjs; echo "EXIT:$?"; git reset -q HEAD docs/design/onboarding/README.md && git checkout -- docs/design/onboarding/README.md
================================================================ ONBOARDING-FREEZE GATE — BLOCKED (exit 1) ================================================================
  The tenant-onboarding lane is FROZEN. Nothing was written; the
  index, the working tree and HEAD are exactly as you left them.

GATE-ONBOARDING-FROZEN: staged change(s) to a frozen path:
  docs/design/onboarding/README.md  (M)

  the commit message carries no `Onboarding-Unfreeze` waiver line. The required form is:
         Onboarding-Unfreeze: user-authorized <YYYY-MM-DD> <TKT-NNN>
       The waiver must be in the message BODY, not the subject line, and it must name a ticket that records the user's authorization (a table row whose `Authorizer` cell is exactly `user`).

  The 2026-10-22 directive is NOT the removal authorization. It froze the lane;   it did not authorize the removal. Until the user authorizes it, and the new
  home has proven it preserves the path, the lane stays as it is.

================================================================

EXIT:1
PASS [AC2] — the refusal banner names GATE-ONBOARDING-FROZEN and the exit status is 1: the freeze's strength is preserved for the actual frozen paths.

=== AC3 — a staged path merely CONTAINING "onboarding" but outside the frozen tree does NOT trip the gate ===
(run inside <scratch>/tkt278-verify)
$ echo "test" > docs/tickets/onboarding-test-file.md && git add docs/tickets/onboarding-test-file.md --intent-to-add && node scripts/gate-onboarding-frozen.mjs; echo "EXIT:$?"; git reset -q HEAD docs/tickets/onboarding-test-file.md && rm -f docs/tickets/onboarding-test-file.md
GATE-ONBOARDING-FROZEN PASS: the tenant-onboarding lane is frozen (no staged change to a frozen path).
  The freeze lifts only when the new home has PROVEN it preserves the path AND the
  user has authorized the removal — the migration landing is not the expiry any more.
  A removal needs a commit-message waiver:
      Onboarding-Unfreeze: user-authorized <YYYY-MM-DD> <TKT-NNN>
  naming a ticket that records the user's authorization (a table row whose
  `Authorizer` cell is exactly `user`).
EXIT:0
PASS [AC3] — the message still BEGINS with `GATE-ONBOARDING-FROZEN PASS`; it is longer than the cut-state message because it now states the real expiry condition.

=== AC4 — the expiry decision is recorded ===
$ grep -c "expiry\|retire\|TKT-277" docs/tickets/TKT-278-frozen-gate-matcher.md
33
exit:0
PASS [AC4] — the expiry decision is recorded: the gate was REPAIRED and the freeze was EXTENDED, not retired. (The count is the file's own, as it stands at close — the bar only has to be ≥ 1, and the rows above and below it only add to it.)

=== the throwaway worktree, cleaned up ===
$ git worktree remove --force <scratch>/tkt278-verify && git worktree prune
$ git worktree list
<the repository checkout>  654572a2 [develop]
(the throwaway worktree is gone — the list shows only the main checkout; the shared tree's index, working tree and HEAD were never touched by this slice. The worktree's absolute scratch path is machine-local and is therefore recorded here in the house's `<scratch>` placeholder form, the same form `AGENTS.md` uses for scratch artifacts)
```

The close-out gates, run on the tree carrying this close:

```
$ node scripts/gate-done-ac-ticked.mjs
done-ticket AC gate — 403 ticket files, 232 `done`, 66 unticked AC box(es)

TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59
VERDICT: PASS
(exit 0 — all four of TKT-278's AC boxes are ticked, and no unwaived unticked box was found)

$ node scripts/gate-audit-placeholder.mjs
done-ticket audit/verification gate — 403 ticket files, 232 `done`, 32 audit placeholder row(s), 232 Verification section(s) examined

TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43
VERDICT: PASS
(exit 0 — this ticket's `## Audit` row is real evidence and its `## Verification` section is no longer a template)

$ node scripts/gate-doc-integrity.mjs --quiet
TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=263  PLACEHOLDER=1  UNDATED=0
VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
(exit 0 — and, on the index mirror this close-out had to keep in step: "L2 coverage: 403/403 ticket files have an index row, and the index status column mirrors the ticket header on 403 of the 403 rows comparable")

$ node scripts/gate-ticket-uniqueness.mjs
PASS — 403 ticket files, 283 unique numeric IDs, 0 duplicates
VERDICT: PASS
(exit 0)

$ node scripts/gate-session-stamp-order.mjs
VERDICT: PASS — all session stamps are in chronological order; 0 violation(s) across the corpus
(exit 0 — no violation names this slice's stamp)

$ node scripts/gate-session-stamp-future.mjs
TOTALS AHEAD=0 (no stamp is ahead of the local clock; this slice's stamp is not named)
VERDICT: PASS
(exit 0)
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-19 | project-manager | Ticket cut: scope + command-based ACs + owner stated | gates run pre-commit; see `## Verification`; landing SHA appended at close |
| 2026-10-22 | project-manager | Close verdict + commits: `7d93396514272130bc3895616f601e09318b46b9` (the gate repair — `feat(scripts): freeze the tenant onboarding lane and require an unfreeze waiver`), `d7ad4cd8f8b676ab4dcd83b316efb6cc8cb49475` (the hook wiring — `chore(hooks): enforce the onboarding freeze at commit time`), `654572a21d6a4679e51e1b01ab9c65bd28675ee2` (TKT-277h's own record — `docs(tickets): record TKT-277h's implementation and gate evidence`) | Close verdict: **all 4 ACs ticked, and every bar observed PASSING.** AC1 → the REWRITTEN bar prints `0` (the code carries no `includes('onboarding')`; the exit status is grep's no-match status, and the printed count is the pass signal) — the original bar was rewritten because it could not distinguish code from a comment documenting the removed clause, and the rewrite is disclosed in the decision log with its rejected alternatives. AC2 → the refusal banner prints `GATE-ONBOARDING-FROZEN` and the exit status is `1`: the freeze still holds on a frozen path. AC3 → the PASS message prints `GATE-ONBOARDING-FROZEN PASS` and the exit status is `0`: the over-broad matcher is gone. AC4 → the expiry decision is recorded. **The expiry question is ANSWERED: the freeze is EXTENDED, not retired** — the user's 2026-10-22 directive requires the tenant onboarding lane to stay frozen until the new home in `apps/ops` has proven it preserves the path AND the user has explicitly authorized the removal; that directive is NOT the removal authorization, and no removal is authorized by this close. AC2 and AC3 mutate the tree, so they were run VERBATIM inside a throwaway detached worktree (`<scratch>/tkt278-verify`), which was removed and pruned afterwards; the shared tree was never staged, modified or reset by this slice. Gates on this close: `node scripts/gate-done-ac-ticked.mjs` → exit 0, VERDICT: PASS; `node scripts/gate-audit-placeholder.mjs` → exit 0, VERDICT: PASS; `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, VERDICT: PASS with REGRESSION=0 and the index status mirroring this ticket's header status; `node scripts/gate-ticket-uniqueness.mjs` → exit 0; `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs` → exit 0, no violation naming this slice's stamp. The delivery SHAs are cited above; this row's own SHA cannot be known before the commit object exists, so it is appended to this ticket's `## Files touched` list by the FOLLOW-UP commit — the `docs(sessions):` commit that carries this slice's session section. |

## Risks / open questions

- **The expiry decision depends on TKT-277's status.** TKT-277 was cut `open` as a parent ticket with 7 slices. Its implementation may not have landed yet. The implementer of THIS ticket must check TKT-277's current status before deciding whether to retire or repair the gate. If TKT-277 is still in flight, repair the matcher (don't retire). If TKT-277 is done, retire the gate.
- **Shared tree.** The working tree carries other lanes' uncommitted work. The implementer must stage only `scripts/gate-onboarding-frozen.mjs` (and `.husky/pre-commit` if retiring) by explicit pathspec.
- **The gate script is untracked.** `scripts/gate-onboarding-frozen.mjs` shows as untracked (`??`) in `git status`. The implementer must `git add` it explicitly — it is not yet in the index.
- **RESOLVED (2026-10-22) — the expiry decision.** The first risk above asked the implementer to check TKT-277's status and to retire the gate if TKT-277 were done. That branch was NOT taken, and the reason is the user's 2026-10-22 directive: the tenant onboarding lane is to be "frozen and removed only if the new home in ops proves it preserves the path. no removal without explicit authorization from user". The migration landing does not lift the freeze — the path-preservation proof together with an explicit user authorization do, and the authorization does not exist. The freeze is EXTENDED and the matcher is REPAIRED; see the decision log.
- **RESOLVED (2026-10-22) — the cut-time "the gate script is untracked" risk above is stale, and the shared-tree risk above was honoured.** The gate script is tracked and landed (`7d933965`), and this slice staged nothing outside its own three paths: `docs/tickets/TKT-278-frozen-gate-matcher.md`, TKT-278's row in `docs/tickets/README.md`, and `docs/sessions/2026-10-22.md`.
- **CARRIED FORWARD as OPEN by TKT-277h — the ORACLE freeze for `apps/gateway/src/tenant-journey/`.** The frozen NestJS module is the reference oracle for TKT-277g's differential path-preservation proof, so it deserves the same protection as the `apps/web` lane. TKT-277h DEFERS it for a coordination reason: a foreign lane has uncommitted work in that directory right now, and a freeze that refuses that lane's commits would block a lane that is not party to this family. The follow-up's owner is `devops-ci` (TKT-277h's implementer) and it is recorded in TKT-277h's `## Risks / open questions`; it is NOT dropped, and this ticket does not close it.
- **CARRIED FORWARD as OPEN by TKT-277h — `apps/web/src/components/NavMenu.tsx` remains uncovered by the path freeze.** The file is SHARED (it carries the marketplace links as well as the `/onboarding` link), so freezing it would freeze the whole navigation. The `/onboarding` link removal is bound instead by TKT-277c's AC3 and by the `Onboarding-Unfreeze:` waiver's corroboration rule, not by the path freeze. TKT-277h records this as a known limitation; this ticket does not close it.
- **The user's removal authorization does not exist.** TKT-277h creates the MECHANISM for it — the waiver syntax and its corroboration rule — not the authorization. No `Authorizer`-`user` row exists anywhere in the corpus at this close, so TKT-277c's authorization criterion still FAILS and the trim cannot land. That is the intended behaviour, not a defect, and this close does not change it.

## Files touched (TKT-278)

- `scripts/gate-onboarding-frozen-gate-matcher.md` — new ticket (this file) + index row; landing SHA recorded at landing.
- `scripts/gate-onboarding-frozen.mjs` — matcher repaired or gate retired (depends on expiry decision).
- `docs/tickets/README.md` — index row added (status `open`, priority P4).
- **Close-out (2026-10-22), this slice — `docs/tickets/TKT-278-frozen-gate-matcher.md`:** the ticket file itself. The close-out flipped `Status` to `done`, ticked all four ACs, rewrote AC1's pass bar, appended the decision-log rows, the `## Verification` observations, the `## Audit` close verdict, the `## Risks / open questions` entries and these `## Files touched` entries. The close-out's own SHA is appended in the follow-up commit.
- **Close-out (2026-10-22), this slice — `docs/tickets/README.md`:** TKT-278's index row only — status `open` → `done`, priority P4 unchanged. Flipped in the SAME commit as the ticket header, because the doc-integrity gate's L2/C13 check compares the two.
- **Close-out (2026-10-22), this slice — `docs/sessions/2026-10-22.md`:** this slice's session section (the close-out's decisions, the four observed bars, the worktree path and its cleanup, the gates and the commit SHAs).
- **The DELIVERY, landed by TKT-277h and cited here for traceability (this slice touched none of these files):** `scripts/gate-onboarding-frozen.mjs` — the matcher repair: path-anchored prefix matching over four frozen prefixes, the named `apps/admin/` exemption, the `Onboarding-Unfreeze:` waiver with its corroboration rule, the `--message` / `--advisory` / `--selftest` modes, and the fail-open posture — `7d93396514272130bc3895616f601e09318b46b9`; `.husky/pre-commit` and `.husky/commit-msg` — the hook wiring (advisory in pre-commit, fail-closed in commit-msg) — `d7ad4cd8f8b676ab4dcd83b316efb6cc8cb49475`; `docs/tickets/TKT-277h-tenant-onboarding-freeze-enforcement.md` — TKT-277h's own implementation record — `654572a21d6a4679e51e1b01ab9c65bd28675ee2`.
- **Correction (2026-10-22), superseding the cut-time entry's path without rewriting that entry (the entries are append-only):** the FIRST entry above names `scripts/gate-onboarding-frozen-gate-matcher.md`. The ticket file was cut at, and lives at, `docs/tickets/TKT-278-frozen-gate-matcher.md` — the cut-time path in that entry is a typo, corrected here by this superseding entry rather than by rewriting the original row.
- **The closure commit (2026-10-22): `b615338fa76d36d57efe6563c5aa54aea2296814`** — `docs(tickets): close TKT-278 against the TKT-277h matcher repair`. It carries the `## Audit` close verdict above, the `Status` flip to `done`, all four ticked ACs, the rewritten AC1 bar, the three decision-log rows, the `## Verification` observations, the `## Risks` entries, and TKT-278's index row (`open` → `done`, priority P4 unchanged) in the SAME commit — the doc-integrity gate's L2/C13 check compares the index status against the ticket header, so the two must move together. The follow-up `docs(sessions):` commit appends this SHA here and carries the slice's session section.
