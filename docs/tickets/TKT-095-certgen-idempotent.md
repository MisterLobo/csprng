# Ticket: generate-certs.sh regenerates the dev CA on every setup-local run

- **Type:** bugfix
- **Tags:** devops, dx
- **Status:** done
- **Responsible agent:** devops-deploy
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Related tickets:** TKT-094 (live incident this caused — CA-rotation skew, stale valkey pod), TKT-041 (TLS infra), TKT-072 (openbao-tls via this script)

## Goal

`infrastructure/scripts/generate-certs.sh` is idempotent: with existing certs it skips generation (re-applies secrets + re-exports files only); it mints a fresh CA solely on first run (empty output dir) or explicit request.

## Background / context

User-reported 2026-09-15: "certs get overwritten everytime setup-local runs". Supervisor-confirmed mechanism (static read, no code changed):

- The script already HAS a skip guard (`generate-certs.sh:50-57`): skip iff `$CERTS_OUT_DIR/dev-ca.crt` AND `$CERTS_DIR/ca.crt` both exist.
- But `CERTS_DIR` defaults to ephemeral `/tmp/csprng-certs`, and the EXIT trap (`:59-68`) does `rm -rf "$CERTS_DIR"` on every success — so the second conjunct is never true on a fresh run and the guard never fires. Every `setup-local` run = fresh CA + reissued service certs + `kubectl apply`, while running pods keep serving the previous generation → x509 skew (exactly the TKT-094 live incident: valkey served yesterday's leaf against today's CA).
- The skip path already restores staging from the output dir (`:83-90`) so secrets-apply + export still run — the restore logic is correct, only the guard condition is keyed on the wrong (ephemeral) state.

## Scope

- In scope:
  - Re-key the skip guard on durable state: the expected file set under `CERTS_OUT_DIR` (dev CA + each service crt/key in the effective `SERVICES` list; include `-client` pairs when `--mtls` is active). Full set present → skip generation, restore staging from output (existing `:83-90` path), still apply secrets + exports (idempotent; covers fresh-cluster-with-old-files).
  - Incomplete set → full regen (documented in-script comment: no incremental signing because `ca.key` is deliberately never persisted — rotation-only model).
  - A `--force` (or `--rotate`) escape hatch for intentional rotation (expiry, compromise, SAN changes), documented with the warning that serving pods must then be rolled (cite TKT-094).
  - Keep `set -euo pipefail`, keep `|| true` apply semantics (or surface a decision with reasoning if changed), keep `CERTS_DIR`/`CERTS_OUT_DIR`/`NAMESPACE`/`MTLS` overrides working.
- Out of scope / non-goals:
  - Persisting `ca.key` for incremental issuance (rejected unless the agent records a security rationale — dev-only key material already lives in a gitignored dir alongside service keys, but widening that set needs an explicit decision).
  - Changing rotation-rollout behavior of consumers (separate follow-up: "regen ⇒ rollout restart" discipline).
  - Touching provisioner/probe code, manifests, or live cluster certs.

## Plan

1. devops-deploy: implement + test per scope (work under this ticket, append decisions with reasoning to Decision log).
2. Supervisor: safe verification (stubbed-kubectl sandbox, never against live cluster state), owner commit, index, session.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                             | Reasoning                                                                                                                                                                                                                                                                                                                                                                                      | Alternatives rejected (and why)                                                                                                                                                                                                                                                |
| ---------- | -------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| 2026-09-15 | (Supervisor) New TKT-095; guard keyed on durable output, all-or-nothing regen, `--force` hatch                       | User reported the overwrite directly; root cause is a precise two-line-class defect (ephemeral conjunct in the guard), not a redesign. All-or-nothing keeps the no-persisted-`ca.key` model; `--force` preserves the only legitimate regen paths (expiry/compromise/SAN change).                                                                                                               | Folding into TKT-094 (rejected: TKT-094 is probe/CA-skew response, done except suite triage; this is preventive tooling with its own verification) / incremental issuance via persisted ca.key (rejected for now: new key-management surface; needs its own security decision) |
| 2026-09-15 | (devops-deploy) Incomplete set → full regen, not actionable error                                                    | `ca.key` is deliberately never persisted, so a missing leaf cannot be incrementally re-signed by the lost CA; a partial top-up is cryptographically impossible without a new CA. Erroring would break legitimate flows (adding a service to `--services`, first `--mtls` run after non-mTLS) and force manual `--force`. Full regen keeps rotation-only model and matches ticket scope option. | Actionable-error alternative (rejected: worse DX, blocks service-add/mtls-toggle flows that should just rotate with a clear log line) / persisting ca.key for incremental signing (rejected: new key-management surface, needs its own security decision per scope)            |
| 2026-09-15 | (devops-deploy) Extended restore + export to round-trip mTLS `-client` pairs (not just the guard)                    | Guard alone was insufficient: pre-fix export never wrote `-client` pairs to `CERTS_OUT_DIR` and restore never copied them back, so an mTLS skip path could never see a complete durable set and could not apply `${service}-tls` secrets (which require client files when MTLS=true). Durable set must round-trip for skip+apply to work. `ca.key` still never exported.                       | Guard-only change (rejected: mTLS second run would always see "incomplete" → perpetual regen, same bug class)                                                                                                                                                                  |
| 2026-09-15 | (devops-deploy) `--force` + `--rotate` aliases, `FORCE` env override, rotation warning citing TKT-094                | Two spellings cover muscle memory (`--force` generic, `--rotate` intent-revealing); env override matches existing `CERTS_DIR`/`CERTS_OUT_DIR`/`NAMESPACE`/`MTLS` pattern. Warning is mandatory because new CA while pods serve old leaves reproduces the exact TKT-094 x509 skew — operator must roll pods after rotation.                                                                     | Single flag spelling only (rejected: trivial cost, both spellings obvious) / silent force (rejected: hides the skew hazard)                                                                                                                                                    |
| 2026-09-15 | (devops-deploy) Kept `\|\| true` on all `kubectl apply` paths unchanged                                              | Ticket scope marks the `                                                                                                                                                                                                                                                                                                                                                                       |                                                                                                                                                                                                                                                                                | true`masking (noted in TKT-094) as out of scope unless surfaced with reasoning; changing failure semantics would alter`setup-local` tolerance and needs its own ticket/test. Idempotent apply still runs on the skip path. | Failing hard on apply errors (rejected: scope creep, changes setup-local contract without coverage) |
| 2026-09-15 | (devops-deploy) Sandbox verification via stub `kubectl` + temp `CERTS_DIR`/`CERTS_OUT_DIR`, never live cluster/files | Script shells out to real `kubectl apply`; only safe harness is a PATH-prepended stub (log args, exit 0) with temp dirs, per ticket SAFETY-CRITICAL constraint. Live `infrastructure/certs/*` mtimes/checksums captured before/after to prove untouched.                                                                                                                                       | Dry-run flag or live-cluster test (rejected: script has no dry-run mode; live apply would rotate dev secrets)                                                                                                                                                                  |

## Acceptance criteria

- [x] Second consecutive run with unchanged inputs prints skip (no `Generating dev CA`), leaves `CERTS_OUT_DIR` mtimes/content identical, and still applies secrets + exports without error. (Sandbox RUN 2: skip message, checksums identical, 6 stub calls.)
- [x] First run into an empty output dir still generates the full set (CA + all service certs, mTLS pairs when flagged). (Sandbox RUN 1 + RUN 5.)
- [x] `--force` regenerates even when certs exist (with rotation warning in output). (Sandbox RUN 3 + `--rotate` variant.)
- [x] Partial/missing set triggers documented behavior (regen or actionable error — agent's recorded choice). (Full regen with `missing:` log line; RUN 4 + mTLS-toggle case.)
- [x] No live-cluster mutation during verification (stubbed kubectl sandbox only); live files untouched. (Before/after `ls`+`sha256sum` identical; supervisor reconfirmed mtimes 15:09 + `/readyz` all green.)

## Verification

devops-deploy sandbox (stub-kubectl, temp dirs; sandbox `/tmp/certgen-t095-twcAh9`, stub `bin/kubectl` logging args + `cat >/dev/null`, exit 0, PATH-prepended inline per-run; `CERTS_DIR`/`CERTS_OUT_DIR`/`NAMESPACE` pointed at temp dirs):

- `bash -n infrastructure/scripts/generate-certs.sh` → CLEAN.
- RUN 1 (empty out-dir, `--services postgres,valkey`): `No existing certs found; generating new dev CA + service certs...` + `Generating dev CA...`; out-dir = 5 files (`dev-ca.crt`, `postgres.crt/key`, `valkey.crt/key`); 6 stub-kubectl calls (3 create + 3 apply).
- RUN 2 (consecutive, same inputs): `Certs already exist in $CERTS_OUT_DIR; skipping generation.` (no `Generating dev CA`); `sha256sum` run1 vs run2 diff empty → IDENTICAL bytes; 6 stub-kubectl calls still invoked (skip path still applies secrets + exports).
- RUN 3 (`--force`): both `WARNING: --force/--rotate requested...` + `WARNING: serving pods still hold the previous generation — roll/restart them after apply (see TKT-094 CA-rotation skew)` + `Generating dev CA...`; checksums run2 vs run3 all differ → REGENERATED.
- RUN 4 (partial: deleted `valkey.key`): `Incomplete set ... (missing: valkey.key); regenerating full set (no incremental signing — ca.key is never persisted).` + `Generating dev CA...`; `valkey.key` restored; no `ca.key` in out-dir (never persisted).
- RUN 5 (mTLS): first `--services postgres --mtls` run exports 5 files incl. `postgres-client.crt/key`; second identical run skips with identical checksums (4 stub calls: tls-ca + postgres-tls + temporal remap absent since temporal excluded); toggle test (non-mTLS files → `--mtls` run) prints `Incomplete set ... (missing: postgres-client.crt postgres-client.key); regenerating full set...`; `--rotate` alias prints same WARNING pair as `--force`.
- Live state: `ls -l --time-style=full-iso infrastructure/certs/` + `sha256sum` before vs after identical (all 20 files, e.g. `dev-ca.crt` mtime `2026-09-15 15:09:40.651119227 +0800`, checksum `1ba1604...` unchanged); `which kubectl` = `/usr/local/bin/kubectl`, stub never leaked to PATH.

Supervisor check (2026-09-15, read-only): `bash -n` clean; `git diff` single file +58/−7 as specced; live `infrastructure/certs/` mtimes still `2026-09-15 15:09:40` (untouched); `curl -s localhost:8080/readyz` all six services `ok`. Owner commit `31d1baf` (`fix(devops): generate dev certs once, skip when present`, `Refs: TKT-095`) — script file only, `bash -n` re-passed pre-commit, no push. All ACs checked → ticket `done`.

## Risks / open questions

- `--mtls` toggling changes the expected set: a later `--mtls` run after a non-mTLS run sees an "incomplete" set → full regen → new CA → same skew class as TKT-094 (document the ordering requirement or handle explicitly).
- `|| true` on every `kubectl apply` still masks delivery failures (noted in TKT-094); out of scope here unless the agent chooses to surface it with reasoning.
- Workspace is dirty with other slices' work; stage only owned files.
