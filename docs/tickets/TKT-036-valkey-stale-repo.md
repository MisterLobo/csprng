# Ticket: Valkey repo still missing on real run (stale client state)

- **Type:** bugfix
- **Tags:** devops, dx
- **Status:** done
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

`./infrastructure/scripts/setup-local.sh` succeeds on a machine that previously ran the pre-fix script (or hand-added repos): stale `valkey → https://valkey.io/charts` client entries are reconciled to the corrected URL, and no client-state combination can reach the install steps with a missing/broken repo.

## Background / context

User re-reports `Error: repo valkey not found` AFTER TKT-034 landed (correct URL + check-then-add + fail-fast, committed). TKT-034 proved the old URL 404s and fixed the script for fresh state — but the failure happens on the USER'S machine, which carries history the sandbox never sees. Prime suspect: the user's helm client config still pins `valkey → https://valkey.io/charts` (dead) from an earlier manual add or older helm behavior; TKT-034's `ensure_helm_repo` checks the repo NAME only, so a stale-but-listed entry skips the re-add and preserves the dead URL. (If the name were absent, the corrected add + fail-fast loop would have caught it — the late install-time error means step 3 passed with a bad or missing entry.) Related: TKT-034 (URL proof + hardening), TKT-030 (missing repos), TKT-014 (cluster setup).

## Scope

- In scope:
  - Reproduce the stale-entry mechanism in scratch-HOME helm state (proves the hole in check-by-name-only).
  - Harden step 3 to RECONCILE: compare the listed URL against the expected URL; on mismatch `helm repo remove` + re-add (loud); keep idempotency (matching entry skipped) and loud failures.
  - Prove each required repo resolves a chart before proceeding (scoped `helm repo update <name>` and/or `helm search repo <name>/` as the gate, not just list-membership).
  - Record the exact user-machine evidence/commands for confirmation (`helm repo list`, `helm version`).
- Out of scope / non-goals:
  - Chart versions, values, install flags, Tiltfile, other scripts, real cluster runs (sudo; user runs it).

## Plan

1. DevOps slice: reproduce stale mechanism + implement reconcile + proof-gate.
2. Supervisor: verify whole (read-back, bash -n, safe paths), owner commits own scope, index + session updated.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                                                                                                          | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | Alternatives rejected (and why)                                                                                                                                                                                      |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-06 | Ticket opened (not a TKT-034 reopen)                                                                                                                                                              | TKT-034 is done and correct for fresh state; this is a NEW defect (stale-state blindness in check-by-name-only) on user history the sandbox cannot observe — distinct root cause, distinct fix                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | Reopening TKT-034 (rejected: rewrites a closed gate; the fresh-state fix stands as proven)                                                                                                                           |
| 2026-09-06 | (Supervisor) Prime suspect: stale client entry `valkey → dead URL` preserved by name-only check                                                                                                   | The corrected add + fail-fast loop provably catch absent entries (TKT-034 stub proofs); a late install-time "repo not found" therefore implies step 3 saw a listed-but-wrong entry and skipped it — the only path through the current guards                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     | Assuming the user ran stale code (rejected: same checkout; and blaming the reporter without a mechanism is poor triage — the stale-entry path must be closed regardless since any user with repo history can hit it) |
| 2026-09-06 | (devops-deploy) Mechanism CONFIRMED in scratch HOME (helm v4.2.0, isolated HELM\_\*\_HOME): name-only check skips stale pin, dead URL preserved, late resolution fails                            | `helm repo add valkey https://valkey.io/charts` is refused by validating helm (404, exit 1), so the stale pin was hand-seeded into repositories.yaml (schema copied from a live file — simulates an entry from when the URL served, or a hand edit). Verbatim current `ensure_helm_repo` then prints `helm repo 'valkey' already registered; skipping add.` and `helm repo list` still shows the dead URL. Late mode: full `helm repo update` exits 1 naming the dead URL (aborts under set -e on this helm), while `helm search repo valkey/` → `No results found` (exit 0!) and `helm template valkey valkey/valkey` → `Error: no cached repo found` — the install-time failure class. The old name-only fail-fast loop reports all four `listed`, i.e. blind to the wrong URL | Theorising without running (rejected: helm's exact exit codes/messages decide the fix shape — e.g. search exiting 0 on empty forced the NR>1 gate instead of relying on exit codes)                                  |
| 2026-09-06 | (devops-deploy) Fix shape: reconcile by listed-URL via `helm repo list -o yaml`, mismatch → loud `remove` + re-add; gate = full update + per-repo `helm search` non-empty (not scoped re-updates) | `-o yaml` is structural (`- name:` / `  url:` keys; verified stable on helm 4.2.0, `-o json` also exists) — key-based awk beats the old column-position parse and needs no jq/python. `remove` (not in-place edit) because helm offers no repo-set-url; both mutating commands stay loud under set -e, probes carry `                                                                                                                                                                                                                                                                                                                                                                                                                                                            |                                                                                                                                                                                                                      | true`so a probe failure degrades to "attempt the add" rather than aborting a fresh machine. Gate choice: full`helm repo update`already exits 1 if ANY index is unfetchable (proven), so per-repo scoped re-updates would double index fetches every run for zero new information;`helm search repo <name>/` from cache is exactly the resolution path installs use, and the NR>1 awk gate catches the exit-0-on-empty trap | Scoped `helm repo update <name>` per repo (rejected: 4 redundant network fetches per run; full update + search covers the same ground cheaper). Keeping the old name-membership loop alongside (rejected: subsumed — an unlisted repo also yields `No results found`, one loop stays small) |

## Acceptance criteria

- [x] Stale-entry mechanism reproduced in scratch HOME (evidence in ticket)
- [x] Listed-URL-vs-expected reconciliation implemented (mismatch → remove + re-add, loud)
- [x] Per-repo resolve proof gates step 7 (no repo reaches install unresolvable)
- [x] Reruns safe; `bash -n` clean; install steps untouched
- [x] Owner commit (atomic, scoped) after gates; ticket done; index + session updated

## Verification

- Repro (scratch HOME, real network, helm v4.2.0): direct add of dead URL refused (404/exit 1) → hand-seeded pin accepted and listed → verbatim old logic skips (`already registered`) with dead URL preserved → `helm repo update` exit 1 on the dead URL; `helm search repo valkey/` → `No results found` (exit 0); `helm template valkey valkey/valkey` → `Error: no cached repo found`; old name-loop reports all `listed`.
- Fix proofs (new block extracted verbatim, `bash -euo pipefail`, real helm): stale seed → `helm repo 'valkey' points at 'https://valkey.io/charts' (expected 'https://valkey.io/valkey-helm/'); removing and re-adding...` → removed + re-added; post-update `helm repo list` shows `valkey → https://valkey.io/valkey-helm/`; search-gate loop exit 0 silent. Rerun → all four `already registered (<url>); skipping add.`, exit 0. Negative: valkey cache file deleted → `Error: helm repo 'valkey' (https://valkey.io/valkey-helm/) serves no charts after 'helm repo update'.`, exit 1.
- Static/safe: `bash -n` clean; `--help` exit 0; `--bogus-flag` exit 2. Transient network timeouts hit 3 unrelated repos mid-session (deadline exceeded on ingress-nginx/openbao/nats fetches); retry succeeded — loud abort-and-retry is the correct behavior, recorded as evidence the path is exercised, not hidden.
- Scope: only `M infrastructure/scripts/setup-local.sh` (step-3 block) + this ticket file; install steps/flags/Tiltfile/values untouched; no commit/push (Supervisor coordinates).

## User-machine confirmation (paste back)

Run these on the machine that failed (note: the script runs under `sudo`, so ALSO run the list with sudo — root and user have separate helm configs):

```
helm version --short
helm repo list
helm search repo valkey/
sudo helm repo list
```

A stale pin shows as `valkey  https://valkey.io/charts` in either list. Expected after the fix: `valkey  https://valkey.io/valkey-helm/` and `helm search repo valkey/` listing `valkey/valkey`.

## One-shot remediation (if they want it now, before re-running the script)

```
helm repo remove valkey
helm repo add valkey https://valkey.io/valkey-helm/
helm repo update valkey
helm search repo valkey/
```

(Repeat with `sudo` if the stale entry lives in root's config.) Then re-run `sudo ./infrastructure/scripts/setup-local.sh` — with the TKT-036 block, the script itself reconciles this automatically, so the manual steps are belt-and-braces only.

## Risks / open questions

- Same staleness bites Tilt runs too (Tilt shares the user's helm client config) — the reconcile habit belongs in the troubleshooting note, not more code.
- User-machine confirmation still needed (`helm repo list` showing the stale pin would close the loop).
