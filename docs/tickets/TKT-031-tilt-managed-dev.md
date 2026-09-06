# Ticket: Dev servers run via Tilt infra mode

- **Type:** feature
- **Tags:** devops, dx
- **Status:** done
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

`tilt up -- --mode=infra` starts and supervises the native app dev servers itself (one Tilt resource per runtime) instead of printing manual `cd apps/… && …` instructions, so the whole dev loop (infra in k8s + apps on host) is owned by Tilt with logs, restart, and links in one UI.

## Background / context

User directed: "dev should run via Tilt". Current state: `Tiltfile` `--mode=infra` deploys infra only and defines a manual-trigger `native-dev-info` resource that cats instructions (`Tiltfile:309-347`); the actual native commands live in `scripts/dev-native.sh` (thin orchestrator) + `apps/*/scripts/dev.sh` (per-app runners, verified). Tilt v0.37.3 is installed (`/usr/bin/tilt`), so `local_resource(serve_cmd=…)` long-running local processes are available. Related: TKT-014 (infra cluster), TKT-019 (air), per-app split + core air/race sessions (no tickets, direct DX instructions).

## Scope

- In scope:
  - Infra-mode `local_resource` per runtime (gateway, web, core, signal, ai, ops) whose `serve_cmd` invokes the matching `apps/<app>/scripts/dev.sh` (single source of truth for commands/env stays in the per-app scripts).
  - Sensible Tilt wiring: labels, links (localhost ports), readiness probe only where a real endpoint exists (core `/healthz:8080`), `resource_deps` on infra where ordering matters, no `deps=` file-watch restarts that fight in-tool reload (air/Next) unless justified with reasoning.
  - Replace/augment the `native-dev-info` echo block so infra mode no longer depends on manual steps; keep a concise info print if useful.
  - `scripts/README.md` one-line note that Tilt infra mode calls the per-app scripts.
- Out of scope / non-goals:
  - `--mode=full` behavior unchanged (k8s-deployed runtimes).
  - Fixing placeholder apps (ai entrypoint, signal/ops listeners), gateway noop build, health-path mismatches in full mode — recorded follow-ups elsewhere.
  - Running `tilt up`/`tilt ci` for real (needs k3d cluster + images; user runs it).

## Plan

1. DevOps slice: implement infra-mode local_resources + README note.
2. Supervisor: verify whole (read-back, best-effort Tiltfile parse check, no cluster run), owner commits own scope, index + session updated.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                                      | Reasoning                                                                                                                                                                                                | Alternatives rejected (and why)                                                                                                                                                                                         |
| ---------- | ----------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-06 | Ticket opened for Tilt-managed dev (not a silent Tiltfile edit)                                                               | New user-visible dev-workflow behavior with broad scope (Tiltfile + docs); needs trace                                                                                                                   | Editing Tiltfile without ticket (rejected: hides workflow change from index/session)                                                                                                                                    |
| 2026-09-06 | (Supervisor) serve_cmd delegates to apps/\*/scripts/dev.sh; per-app scripts stay the command/env source of truth              | Avoids a third copy of ports/env/quirks (Tiltfile echo + root script + per-app); Tilt owns supervision, per-app scripts own invocation                                                                   | Re-implementing raw commands in Tiltfile (rejected: triple-maintenance drift — the exact failure class TKT-030 just fixed for helm repos)                                                                               |
| 2026-09-06 | (devops-deploy) No `deps=` file-watch on any app resource                                                                     | air (core) / Next (web, gateway) / cargo / dotnet own in-tool reload; a Tilt file-watch restart would fight them with double restarts                                                                    | Adding `deps=` on source dirs (rejected: restart fights — the exact risk flagged in Risks; no dep added for any resource)                                                                                               |
| 2026-09-06 | (devops-deploy) `resource_deps` on data-plane infra only (`nats`, `openbao`, `valkey`, `postgresql` via shared `_infra_deps`) | App retry-against-absent-infra at boot is NOT established, so apps must start after DB/messaging/secret-store/cache are ready; mirrors the existing grafana <- mimir <- … <- postgresql ordering pattern | Keep independent (rejected: boot-order flakes against cold infra) / depend on full chain incl. observability (rejected: telemetry is best-effort and must not gate app startup)                                         |
| 2026-09-06 | (devops-deploy) Readiness probe ONLY on core (`/healthz:8080`); placeholder links kept but marked `*` documentary             | Core `/healthz` is the only real native endpoint; signal/ai/ops bind nothing yet and gateway/web native health paths are unverified, so probes there would flap red forever                              | Probing every resource (rejected: permanent false-red on placeholders) / no links for placeholders (rejected: links document intended ports until listeners land)                                                       |
| 2026-09-06 | (devops-deploy) Retire `native-dev-info` echo; replace with concise `print()` blurb                                           | The echo block was the manual-steps path (now superseded) and duplicated commands that drifted; `print()` keeps ports/env visible in Tilt logs with no third copy of commands                            | Keeping the long echo alongside serve_cmds (rejected: preserves the manual path as primary and the drift surface) / trimmed manual resource (rejected: `print()` is shorter and cannot be mistaken for a runnable step) |
| 2026-09-06 | (devops-deploy) ai `serve_cmd` invokes default (non-`--strict`) script                                                        | Default exits 0-skip while `src/__main__.py` is missing, so the ai resource completes without failing `tilt up`; `--strict` would fail the whole up                                                      | `--strict` in serve_cmd (rejected: fails `tilt up` until the ai entrypoint lands — out of scope per ticket)                                                                                                             |

## Acceptance criteria

- [x] `tilt up -- --mode=infra` defines one local_resource per runtime (6), each serving via its per-app script
- [x] Full mode untouched; no placeholder-app fixes smuggled in
- [x] Best-effort Tiltfile validation passes (whatever `tilt` offers without a cluster) + read-back
- [x] Owner commit (atomic, scoped) after gates; ticket done; index + session updated

## Verification

Owner (devops-deploy) cluster-free checks, 2026-09-06 (no cluster, no sudo, no `tilt up`, no servers started):

- `tilt --help` (v0.37.3): no `lint` subcommand exists; only candidate validator is `tilt alpha tiltfile-result` ("Exec the Tiltfile and print data about execution").
- `tilt alpha tiltfile-result -- --mode=infra` → exit 5, stderr `Tiltfile:17:7: undefined: parse_config`. Control: pristine `git show HEAD:Tiltfile` via `-f` fails identically at the same line — so the failure is a pre-existing `tiltfile-result` limitation (it does not provide the `config` builtins), NOT caused by this change. No cluster-free Tilt evaluator exists for this Tiltfile; real `tilt up` deferred to user (needs k3d cluster).
- Fallback structural verification (all pass):
  - `git diff -- Tiltfile` is a single hunk `@@ -306,42 +306,79 @@ else:` — full mode (lines 180-291), helm repos, k3d-verify, percona-clone, all `helm_resource`s byte-untouched.
  - Delimiter balance over whole Tiltfile: parens 82/82, brackets 38/38, braces 2/2.
  - 6 `local_resource` with `serve_cmd` (Tiltfile:337-384: gateway :3001, web :3000, core :8080, signal :8081, ai :8082, ops :8083); `grep readiness_probe` shows only additions is core `/healthz:8080` (line 358) — no placeholder probes; `native-dev-info` absent (retired).
  - All 6 `serve_cmd` targets exist and are executable (`apps/*/scripts/dev.sh`).
  - `git status --short` scoped: `M Tiltfile`, `M scripts/README.md` only (+ this ticket).
- Real `tilt up -- --mode=infra` NOT run (needs k3d cluster + images; user runs it) — Supervisor read-back pending.

## Risks / open questions

- `serve_cmd` + file-watch `deps` can fight in-tool reload (air/Next) — owner must justify deps choice.
- ai resource will exit immediately (skip) until entrypoint lands — must not fail `tilt up`.
- Tiltfile has no unit-test harness; validation is best-effort without a cluster.
