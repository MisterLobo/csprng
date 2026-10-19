<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: gate-onboarding-frozen.mjs over-broad matcher — scope to frozen paths or retire

- **Type:** bugfix
- **Priority:** P4
- **Tags:** devops, security
- **Status:** open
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

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-19 | Ticket number 278 taken after verifying it is free | Verified free at cut: no `TKT-278-*.md` file exists anywhere in the repo (0 find matches), no index row in `docs/tickets/README.md` references it, and no other ticket references TKT-278. The highest existing ticket is TKT-277 (cut earlier the same day). | Taking 279 (rejected: 278 is free and is the next sequential number); leaving the number unverified (rejected: in a shared tree, an unverified number is how two lanes collide) |

## Acceptance criteria

Each AC carries its own pass bar — one command or one observable check with its expected output/exit code.

- [ ] AC1 — the gate script no longer contains the over-broad `p.includes('onboarding')` matcher. Pass bar: `grep -c "p.includes('onboarding')" scripts/gate-onboarding-frozen.mjs` → prints `0`; exit 0. (If the gate was retired/deleted, the file does not exist and the bar is satisfied by the file's absence — record that case explicitly. If the gate was repaired, the matcher is gone.)
- [ ] AC2 — a staged change to a path UNDER the frozen directories still trips the gate. Pass bar: `echo "test" >> docs/design/onboarding/README.md && git add docs/design/onboarding/README.md && node scripts/gate-onboarding-frozen.mjs; echo "EXIT:$?"; git reset -q HEAD docs/design/onboarding/README.md && git checkout -- docs/design/onboarding/README.md` → prints `GATE-ONBOARDING-FROZEN` and exits `1`. (The freeze's strength is preserved for the actual frozen paths — the gate still trips on a real frozen-path change.)
- [ ] AC3 — a staged change to a path containing "onboarding" but NOT under the frozen directories does NOT trip the gate. Pass bar: `echo "test" > docs/tickets/onboarding-test-file.md && git add docs/tickets/onboarding-test-file.md --intent-to-add && node scripts/gate-onboarding-frozen.mjs; echo "EXIT:$?"; git reset -q HEAD docs/tickets/onboarding-test-file.md && rm -f docs/tickets/onboarding-test-file.md` → prints `GATE-ONBOARDING-FROZEN PASS` and exits `0`. (The over-broad matcher is gone — a file whose name contains "onboarding" but is outside the frozen tree no longer trips the gate.)
- [ ] AC4 — the expiry decision is recorded. Pass bar: `grep -c "expiry\|retire\|TKT-277" docs/tickets/TKT-278-frozen-gate-matcher.md` → prints ≥ 1; exit 0. (The decision log records whether the gate was retired or repaired, and the reasoning references TKT-277's expiry condition.)

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-19 | project-manager | Ticket cut: scope + command-based ACs + owner stated | gates run pre-commit; see `## Verification`; landing SHA appended at close |

## Risks / open questions

- **The expiry decision depends on TKT-277's status.** TKT-277 was cut `open` as a parent ticket with 7 slices. Its implementation may not have landed yet. The implementer of THIS ticket must check TKT-277's current status before deciding whether to retire or repair the gate. If TKT-277 is still in flight, repair the matcher (don't retire). If TKT-277 is done, retire the gate.
- **Shared tree.** The working tree carries other lanes' uncommitted work. The implementer must stage only `scripts/gate-onboarding-frozen.mjs` (and `.husky/pre-commit` if retiring) by explicit pathspec.
- **The gate script is untracked.** `scripts/gate-onboarding-frozen.mjs` shows as untracked (`??`) in `git status`. The implementer must `git add` it explicitly — it is not yet in the index.

## Files touched (TKT-278)

- `scripts/gate-onboarding-frozen-gate-matcher.md` — new ticket (this file) + index row; landing SHA recorded at landing.
- `scripts/gate-onboarding-frozen.mjs` — matcher repaired or gate retired (depends on expiry decision).
- `docs/tickets/README.md` — index row added (status `open`, priority P4).
