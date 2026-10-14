# scripts

Dev helper scripts (no secrets, no sudo).

- `dev-native.sh` — thin orchestrator that runs app dev servers natively on
  host by delegating to per-app scripts; complements
  `Tiltfile --mode=infra-only` (infra in k8s, apps on host).
  See `./scripts/dev-native.sh --help`.
- `gate-pristine.sh` — pristine-HEAD gate: detached worktree at HEAD,
  cross-runtime gate inside it, guaranteed teardown, gate's exit code
  propagated; never touches the caller's worktree. `--gate <cmd>` is a
  test-only seam. See `docs/runbooks/pristine-gate.md`.
- `gate-ticket-uniqueness.mjs` — READ-ONLY gate asserting ticket numbers are unique (lettered subtickets excluded). Exit 0 = unique, 1 = duplicate, 2 = usage error. Wired into `.husky/pre-commit`.
- `gate-session-stamp-future.mjs` — READ-ONLY session-stamp future gate (TKT-246). Asserts no `## YYYY-MM-DDTHH:MM:SS±HH:MM` heading stamp in `docs/sessions/*.md` is AHEAD of the local system clock, which `gate-session-stamp-order.mjs` cannot see (a future stamp in ascending position is "ordered") and `gate-doc-integrity.mjs` S1-S3 cannot see (a same-day future stamp is conformant). Clock-skew allowance 120s by default (`--skew <seconds>`). Exemptions, printed never silent: a disclosed `(est.)` estimate stamp (a declared non-reading, which the append-only rule bars anyone from correcting), and a stamp in a non-local offset (not comparable to the local clock — a cross-zone compare is the false positive the same-offset rule avoids). No baseline and no date cutoff: the corpus carried 0 stamps ahead of the clock at adoption, so the gate blocks from its first run. Exit 0 = none ahead, 1 = at least one ahead, 2 = usage error. Fail-closed in `.husky/pre-commit`; `--root <dir>` for hermetic fixtures, `--self-test` for the built-in cases, `--help` for the rule. It never writes — no `--fix`, no repair path.
- `gate-done-ac-ticked.mjs` — READ-ONLY done-ticket AC gate (TKT-244). Asserts a ticket whose `Status` is `done` carries no unticked acceptance-criteria box (`- [ ]`) unless the box is waived, and a waiver counts only when recorded twice: an inline UPPERCASE `WAIVED`/`DEFERRED` token on the AC line AND a row in the ticket's `## AC waivers` section (`| AC | Reason | Approver | Date |`) with a reason, an approver and a date. Nine pre-existing offenders are pinned HISTORICAL-DISCLOSED, so the gate is green at adoption and blocks NEW violations only. Checks F1 (unticked, no waiver), F2 (inline token, no row), F3 (row, no inline token), F4 (row names no unticked box), F5 (bad row shape), F6/F7/F8 (empty reason / approver / bad date). Exit 0 = no REGRESSION, 1 = REGRESSION, 2 = usage error. Fail-closed in `.husky/pre-commit`; `--root <dir>` for hermetic fixtures, `--self-test` for the built-in cases, `--help` for the waiver convention. It never writes — no `--fix`, no repair path.
- `gate-audit-placeholder.mjs` — READ-ONLY done-ticket audit/verification evidence gate (TKT-264). Asserts a `done` ticket carries no `## Audit` row still filled with its template tokens and a `## Verification` section that is present and non-empty. A placeholder is a cell or line whose ENTIRE trimmed content is an angle-bracket token (`<YYYY-MM-DD>`, `<testing/qa agent>`, `<command>`, `<exit 0 + summary, coverage %>`) — angle brackets inside real evidence prose (e.g. `columns named <missing>`) are NOT placeholders, which is what separates the unfilled template from an honest gate record. Checks F1 (audit row with a `<...>` whole cell), F2 (no `## Verification` section), F3 (empty outside HTML comments), F4 (every content line a placeholder). Scope is `done` tickets only (user directive 2026-10-12); `closed` is exempt for the same reason gate-done-ac-ticked.mjs exempts it. Twenty pre-existing offenders (43 findings, measured 2026-10-12) are pinned HISTORICAL-DISCLOSED per ticket by COUNT, so a NEW unfilled row on a pinned ticket still blocks. Exit 0 = no REGRESSION, 1 = REGRESSION, 2 = usage error. Fail-closed in `.husky/pre-commit`; `--root <dir>` for hermetic fixtures, `--self-test` for the built-in cases (14), `--help` for the rule. It never writes — no `--fix`, no repair path.
- `gate-ticket-scope-clarity.mjs` — READ-ONLY ticket scope-clarity gate (TKT-269), STRUCTURAL FLOOR ONLY. Asserts a ticket whose `- **Created:**` is >= 2026-10-15 (the rule-adoption date; pre-rule tickets are HISTORICAL-DISCLOSED, reported never rewritten) carries a `## Scope` section with both an In-scope and an Out-of-scope list, and a `## Implementation details` section with a non-placeholder body. A placeholder is a whole-line `<...>` token after a list-marker strip — angle brackets inside real prose never fire; F6 fires on ANY leftover placeholder line. The gate encodes no grade and no quality heuristic: whether the stated details are sufficient to implement without inventing contract decisions, whether stated boundaries are true of the tree, and whether the ACs and the stated details agree is graded by QA/review (scale A+..F, B− floor, audit-the-grade duty), never by the gate. Checks F1 (no `## Scope`), F2 (no In-scope list), F3 (no Out-of-scope list), F4 (no `## Implementation details`), F5 (empty body), F6 (placeholder body). Green by measurement: zero post-rule tickets at adoption (347 files, 0 gated), so no pin and no suppression. A ticket with no parseable Created is grandfathered below 200 and gated fail-closed from 200 up. Exit 0 = no REGRESSION, 1 = REGRESSION, 2 = usage error. Fail-closed in `.husky/pre-commit` (`--staged`); `--root <dir>` for hermetic fixtures, `--self-test` for the built-in cases (12), `--help` for the rule. It never writes — no `--fix`, no repair path.
- `gate-decision-log-table.mjs` — READ-ONLY decision-log table-structure gate (TKT-236). Asserts D1 (table continuity), D2 (escape-aware cell counts), D3 (ascending dated rows) across `docs/tickets/*.md`. Read-only; exit 0 = intact, 1 = regression, 2 = usage error. All agents must run this before committing any edit to a ticket's `## Decision log`.
- `gate-atomic-commit.mjs` — READ-ONLY commit-time gate (TKT-219b), runs in
  `.husky/pre-commit`: refuses a staged set spanning more than one scope
  root (E2), a blanket add that swept the whole tree while unrelated paths
  exist (E3), and a message with no `Refs: TKT-NNN` footer (E1). Reports
  other lanes' dirty paths so the committing lane sees what it is not
  sweeping, without blocking on them. Waived for cross-cutting commits by a
  `Gate-Override: <reason>` line in the commit body, greppable with
  `git log --grep=Gate-Override`. Fails CLOSED on a finding and OPEN on its
  own internal error, because `core.hooksPath` makes the hook a shared
  resource. E1 and E4 need the message, which `pre-commit` cannot supply —
  see `--help` and the ticket's 2026-10-05 decision rows. `--self-test`
  proves every case in throwaway repos under the OS temp dir.
  See `./scripts/gate-atomic-commit.mjs --help`.
- Per-app scripts (each runnable standalone):
  `apps/gateway/scripts/dev.sh`, `apps/web/scripts/dev.sh`,
  `apps/core/scripts/dev.sh`, `apps/signal/scripts/dev.sh`,
  `apps/ai/scripts/dev.sh`, `apps/ops/scripts/dev.sh`.
- `Tiltfile --mode=fullstack|infra-only` supervises these per-app scripts
  via `serve_cmd` in `infra-only` mode (one Tilt `local_resource` per
  runtime); the old `native-dev-info` manual steps are retired.
