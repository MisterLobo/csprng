# Ticket: Fix silent valkey helm repo failure in setup-local

- **Type:** bugfix
- **Tags:** devops, dx
- **Status:** done
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

`./infrastructure/scripts/setup-local.sh` no longer fails late at the valkey install with `Error: repo valkey not found` — the valkey repo registers reliably, and any registration failure aborts early with a clear message instead of surfacing steps later.

## Background / context

User's real run (post-TKT-030 fix) progressed past openbao, then failed at valkey: `Release "valkey" does not exist. Installing it now.` → `Error: repo valkey not found`. Triage: the valkey registration line is `helm repo add valkey https://valkey.io/charts 2>/dev/null || true` (`setup-local.sh:37`) — stderr suppressed AND failure swallowed, so a failed add (bad URL, transient network, helm quirk) is invisible; `helm repo update` then succeeds over the remaining repos and the failure only surfaces at install time. The TKT-030 nats/openbao lines copied the same `|| true` pattern, so the defect class is now in 3 lines. Related: TKT-030 (missing repos), TKT-014 (cluster setup).

## Scope

- In scope:
  - Empirically check the valkey repo URL (helm repo add/update/search — no cluster/sudo needed); correct it ONLY if proven wrong, with reasoning + evidence.
  - Harden the step-3 repo block: idempotent adds without blind failure-swallowing (tolerate only the already-registered case), plus a fail-fast check after `helm repo update` that aborts with a clear missing-repo message. Apply consistently to all repo adds in the block (same defect class), keeping URLs unchanged unless proven wrong.
- Out of scope / non-goals:
  - Chart versions, values files, install flags, Tiltfile, ingress logic, tilt-mode/infra-only flags.
  - Running k3d/cluster for real (sudo; user runs it).

## Plan

1. DevOps slice: diagnose URL + harden repo block.
2. Supervisor: verify whole (read-back, bash -n, safe arg paths), owner commits own scope, index + session updated.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                                                                  | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | Alternatives rejected (and why)                                                                                                                                                                                                                           |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 2026-09-06 | Ticket opened as bugfix (not a silent edit)                                                                                                               | Second user-facing setup failure in the same script block; needs trace                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | Silent edit (rejected: repeats the untracked-change pattern that let TKT-030's class survive)                                                                                                                                                             |
| 2026-09-06 | (Supervisor) Prime suspect: `2>/dev/null \|\| true` on the valkey add hides the real failure; URL correctness is open, not asserted                       | File evidence shows suppression; helm semantics (failed add → absent from repo list → update exits 0 → install fails late) exactly produce the reported output sequence; URL may be fine with a transient cause, so no URL change without proof                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | Asserting the URL is wrong and swapping it blind (rejected: could trade a transient failure for a wrong-but-confident URL)                                                                                                                                |
| 2026-09-06 | (devops-deploy) URL verdict: `https://valkey.io/charts` is PROVEN WRONG; replaced with `https://valkey.io/valkey-helm/`                                   | Empirical, helm v4.2.0 in scratch HOME (never touched user helm state): `helm repo add valkey https://valkey.io/charts` → `Error: ... failed to fetch https://valkey.io/charts/index.yaml : 404 Not Found` (exit 1), and `curl -sI` confirms HTTP 404; controls `nats`/`openbao`/`ingress-nginx` adds all exit 0, proving network+method healthy so the 404 is real, not transient. Corrected URL adds exit 0, `helm repo update valkey` → `Successfully got an update`, `helm search repo valkey/` lists `valkey/valkey 0.12.0` (+operator/resources). Triple-sourced (https://valkey.io/valkey-helm usage page, valkey-io/valkey-helm README TL;DR, 2026-01-06 valkey.io blog) — all agree on `https://valkey.io/valkey-helm/` | Bitnami/community mirrors (rejected: unofficial, license churn per the valkey.io blog; official repo is the maintained path). Leaving the 404 URL + only hardening (rejected: every run would fail loudly at add time — correct URL is proven, so fix it) |
| 2026-09-06 | (devops-deploy) Hardening shape: `ensure_helm_repo` check-then-add via `helm repo list` + post-update fail-fast loop; zero `2>/dev/null` on any helm line | Check-then-add tolerates ONLY the already-registered case (exact `grep -qFx` on list names; any real add failure propagates via `set -e` with full stderr) — strictly narrower than `                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |                                                                                                                                                                                                                                                           | true`. Listing is left unsuppressed so even list errors stay visible (worst case: noise, then the add attempt surfaces the truth). Post-update loop names the missing repo AND its URL (`missing helm repo '<name>' (<url>)`) because the original failure mode's pain was a late, URL-less `repo valkey not found`. Applied to all four repos: the nats/openbao lines share the defect class per ticket scope; ingress-nginx included so the block has one uniform contract instead of two idioms | Add-then-grep-stderr for "already exists" (rejected: string-matches helm's human output, brittle across helm versions; list-check is structural). Keeping ingress-nginx on the old bare `helm repo add` (rejected: bare add aborts on rerun when already registered — actually LESS idempotent than the new helper; uniformity wins) |

## Acceptance criteria

- [x] Valkey repo URL verified empirically or explicitly flagged unverifiable with a user check step
- [x] Repo-add failures (other than already-registered) abort loudly; post-update check fails fast naming the missing repo
- [x] Reruns stay safe (idempotent adds); `bash -n` clean; install steps untouched
- [x] Owner commit (atomic, scoped) after gates; ticket done; index + session updated

## Verification

- URL evidence (helm v4.2.0, scratch `HELM_CONFIG/CACHE/DATA_HOME`, real network):
  - `helm repo add valkey https://valkey.io/charts` → `Error: ... failed to fetch https://valkey.io/charts/index.yaml : 404 Not Found`, exit 1; `curl -sI` → HTTP/2 404.
  - Controls same method: `nats` / `openbao` / `ingress-nginx` adds → exit 0 (network+method healthy).
  - `helm repo add valkey https://valkey.io/valkey-helm/` → exit 0; `helm repo update valkey` → `Successfully got an update`, exit 0; `helm search repo valkey/` → `valkey/valkey 0.12.0`, `valkey-operator 0.6.0`, `valkey-resources 0.1.3`.
- Static/safe paths: `bash -n` clean; `--help` exit 0; `--bogus-flag` and `--tilt-mode=bogus` exit 2 with usage errors (untouched arg parsing).
- Stub-PATH dry runs (stateful stub helm in `/tmp/opencode/t34stubs`, real script, `--tilt-mode=none`, no cluster/sudo):
  - Add failure (`FAIL_ADD=valkey`) → loud stderr + abort at step 3, exit 1 (no swallowing).
  - Add-OK-but-missing-at-verify (`HIDE_FROM_LIST=valkey`) → `Error: missing helm repo 'valkey' (https://valkey.io/valkey-helm/) after 'helm repo update'.`, exit 1.
  - Happy path → exit 0; immediate rerun → all four `already registered; skipping add.`, exit 0 (idempotent).
- Scope: `git status --short` shows only `M infrastructure/scripts/setup-local.sh` from this slice (other entries pre-existing/other scopes); install steps/flags/Tiltfile/values untouched; no commit/push (Supervisor coordinates).
- Grep sweep for `2>/dev/null || true` on helm commands repo-wide: only remaining hit is `setup-local.sh:128` `k3d cluster delete ... || true` (best-effort pre-delete, NOT helm — out of scope, left as-is); `scripts/dev-native.sh:193,195` hits are `kill`/`wait` cleanup idiom (not helm — noted only). Same wrong valkey URL also lives at `Tiltfile:51` (`url='https://valkey.io/charts'`) — out of scope, NOT touched; needs a follow-up ticket since Tilt-managed runs use it.

## Risks / open questions

- Sandbox may lack network — then URL verdict stays open and the user confirms with one command (record it).
- Same swallowing pattern may exist in other scripts — grep and note, don't expand scope.
