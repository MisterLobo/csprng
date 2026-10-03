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
- Per-app scripts (each runnable standalone):
  `apps/gateway/scripts/dev.sh`, `apps/web/scripts/dev.sh`,
  `apps/core/scripts/dev.sh`, `apps/signal/scripts/dev.sh`,
  `apps/ai/scripts/dev.sh`, `apps/ops/scripts/dev.sh`.
- `Tiltfile --mode=fullstack|infra-only` supervises these per-app scripts
  via `serve_cmd` in `infra-only` mode (one Tilt `local_resource` per
  runtime); the old `native-dev-info` manual steps are retired.
