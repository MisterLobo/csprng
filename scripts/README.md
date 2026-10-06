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
