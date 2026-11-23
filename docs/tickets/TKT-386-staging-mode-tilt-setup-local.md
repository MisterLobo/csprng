<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Staging mode — wire the staging overlay into Tilt behind an optional `--staging` setup-local flag

- **Type:** feature
- **Priority:** P5
- **Tags:** devops, dx
- **Status:** done
- **Responsible agent:** devops-lead
- **Agents (lifecycle):** supervisor (author/cutter); devops-deploy (implementer, pending); devops-qa (testing, pending); devops-lead (QA, pending); devops-lead (closer, pending)
- **Created:** 2026-11-23
- **Linked sessions:** `docs/sessions/2026-11-23.md`

## Goal

Running `./infrastructure/scripts/setup-local.sh --staging` provisions the normal local k3d cluster and hands off to Tilt in a new `staging` mode that applies `infrastructure/kustomize/overlays/staging` and exposes the staging workloads (gateway, core, signal, ai, ops) as Tilt resources, so their container logs appear in the Tilt web UI. The default (`fullstack`) and `--infra-only` paths are byte-for-byte unchanged in behavior; staging is additive and opt-in.

## Requirements

- **R1 — Single local cluster.** The staging mode MUST run on the existing k3d cluster named by `CLUSTER_NAME` (default `csprng`). No second cluster, no new registry, no new namespace, and no new persistent volumes may be introduced. `Supersedes: none`
- **R2 — Optional, mutually exclusive flag.** `--staging` MUST be an optional flag on `setup-local.sh`; omitting it MUST leave `TILT_MODE="fullstack"` and `--infra-only` MUST still select `infra-only`. Passing both `--staging` and `--infra-only` MUST fail with the exact message `Error: --staging and --infra-only are mutually exclusive` and exit 2 before any cluster command. `Supersedes: none`
- **R3 — Selector-safe overlay apply.** The staging overlay MUST apply against the objects `setup-local.sh` already applied (namespace, PVCs, TLS certs, `overlays/infra`) without an immutable-selector failure. The overlay MUST carry `labels` with `includeSelectors: false` (the TKT-040 pattern) rather than `commonLabels`. `Supersedes: none`
- **R4 — Tilt UI log visibility.** In staging mode each of the five runtime workloads MUST be registered as a Tilt resource via `k8s_resource(workload=<name>)` so Tilt streams its container logs in the web UI. `Supersedes: none`
- **R5 — No new credentials.** The change MUST NOT introduce any secret, credential, token, or password into the Tiltfile, the setup script, the staging overlay, or any committed manifest. `Supersedes: none`
- **R6 — Static gates green.** `bash -n` on the setup script MUST exit 0 and every AC pass bar in this ticket MUST produce its stated expected exit code (exit 0 for AC1–AC10 and AC12; exit 1 for AC11, where no match is the required result). No AC in this ticket contacts a cluster. `Supersedes: none`

## Background / context

`infrastructure/kustomize/overlays/staging/kustomization.yaml` exists on disk (header: "Staging overlay - pre-production cluster") and is applied manually with `kubectl apply -k ...`; its own header says it is "NOT wired into Tilt". It is currently **untracked** with no git history, so this ticket must add it to the index under its own `Refs:` footer (AC12 checks the committed state). A prior investigation found no provisioned staging cluster, and TKT-156b records the 2026-11-13 user ruling that "The HEAD has no staging environment". The user has now explicitly ruled that this ticket runs the staging overlay on the **same local k3d cluster** as dev, exposed as an **optional flag** on `setup-local.sh`.

`setup-local.sh` provisions one k3d cluster (`csprng`), applies namespace/PVCs/certs/`overlays/infra`, then `exec`s `tilt up -- --mode=<fullstack|infra-only>`. The `Tiltfile` accepts only `fullstack` and `infra-only` today; it loads `kustomize('infrastructure/kustomize/overlays/infra')` unconditionally at line 59 and registers infra `k8s_resource(...)` panels, then conditionally builds runtime images and applies `kustomize('infrastructure/kustomize/base')` under `fullstack`.

The staging overlay currently uses deprecated `commonLabels: environment: staging`; `kubectl kustomize ...` renders with two deprecation warnings. The infra overlay and the infra-only overlay already use `labels` with `includeSelectors: false` (TKT-040) specifically so re-applying on the same cluster does not trip immutable selectors. The dev overlay still uses `commonLabels` (a TKT-040 follow-up) and is unchanged by this ticket.

## Scope

- In scope:
  - Add `--staging` parsing, help text, mutual-exclusion guard, and `TILT_MODE="staging"` derivation to `infrastructure/scripts/setup-local.sh`.
  - Add a third `staging` value to the Tiltfile `--mode` config, make the infra overlay load conditional so staging loads the staging overlay instead, keep all infra `k8s_resource(...)` panels, and register the five runtime workloads in staging mode.
  - Replace `commonLabels` with `labels: - pairs: environment: staging; includeSelectors: false` in `infrastructure/kustomize/overlays/staging/kustomization.yaml`.
- Out of scope / non-goals:
  - Provisioning a second cluster, a second registry, or a remote staging environment.
  - Changing the default `fullstack` or `--infra-only` provisioning steps or their Tilt behavior.
  - Adopting any CI/CD system (Argo Workflows, Tekton, etc.) — that is TKT-199's separate path.
  - Changing any image tag in a committed manifest beyond what Tilt's existing `docker_build`/`default_registry` rewriting already does.
  - **Provisioning a cluster, applying the overlay, starting Tilt, or contacting any cluster.** The user ruled "do not provision or run the overlay": this ticket changes files only. All verification is static/offline (`bash -n`, grep, file reads).

**Interface boundaries (consumed):** this ticket consumes the staging overlay's existing `kustomization.yaml` contract (base + infra resources, `:staging` image tags) and the Tiltfile's existing `--mode` config seam; the half this ticket owns is the new mode value, the conditional overlay load, and the runtime resource registration. The half owned by TKT-199 (in-cluster CI runner) is untouched. The namespace, PVC, cert, and `overlays/infra` application in `setup-local.sh` is owned by the existing script and is reused unchanged by this ticket.

## Prerequisites

Local tools `kubectl` and `tilt` are present on the host (verified 2026-11-23). The actual runtime mode requires the local k3d cluster that `setup-local.sh` itself provisions; AC verification is static (render + grep + `bash -n`) and needs no live cluster, so no lane may improvise a cluster context. If a future live check is needed, the owner is the user running `./infrastructure/scripts/setup-local.sh --staging`; STOP LINE — if the cluster is unreachable, record the missing context and do not point at any shared venue.

## Implementation details

- `setup-local.sh`: declare `STAGING="false"` beside the other flag defaults; add a `--staging)` case arm setting it true and `shift`; parse before step 1; if `STAGING=true` and `INFRA_ONLY=true`, print exactly `Error: --staging and --infra-only are mutually exclusive` to stderr and `exit 2`; derive `TILT_MODE="staging"` when `STAGING=true`; add `--staging` to `print_usage` and to the example list; the step-9 handoff command remains `tilt up -- --mode="$TILT_MODE"` unchanged.
- `Tiltfile`: extend the validation tuple to `('fullstack', 'infra-only', 'staging')`. Keep all existing infra `k8s_resource(...)` registrations outside any mode conditional. Overlay loading is mutually exclusive: `fullstack` and `infra-only` keep `k8s_yaml(kustomize('infrastructure/kustomize/overlays/infra'))`; `staging` loads `k8s_yaml(kustomize('infrastructure/kustomize/overlays/staging'), allow_duplicates=True)` **instead** — never both, because the staging overlay already contains base + infra. Factor the five existing `docker_build(...)` calls into a helper `def runtime_images():` and call it from both the `fullstack` and `staging` branches, so Tilt builds and rewrites the app images in staging without duplicating the definitions. Keep the observability block, the `k8s_yaml(kustomize('infrastructure/kustomize/base'), allow_duplicates=True)` apply, and its five port-forward `k8s_resource` registrations inside `if mode == 'fullstack'` only. Add a section marked exactly `# STAGING MODE RESOURCES` containing **five explicit consecutive** `k8s_resource(workload='<app>')` calls — one each for `gateway`, `core`, `signal`, `ai`, `ops`, with no blank line between the marker and the last call and no loop (AC9 counts these textual calls).
- `infrastructure/kustomize/overlays/staging/kustomization.yaml`: replace the `commonLabels:` block with `labels: - pairs: environment: staging` and `includeSelectors: false`, matching `infrastructure/kustomize/infra/kustomization.yaml`.
- No other files may be modified.

## Plan

1. Edit `infrastructure/scripts/setup-local.sh` per Implementation details (flag, guard, mode derivation, help).
2. Edit `Tiltfile` per Implementation details (mode value, conditional overlay load, staging resource block, docker_build reuse).
3. Edit `infrastructure/kustomize/overlays/staging/kustomization.yaml` per Implementation details (label fix).
4. Run every AC pass bar (all static/offline — do not provision a cluster, apply the overlay, start Tilt, or contact any cluster) and paste the outputs into `## Verification`.
5. QA gate (owner: testing + QA agents + team lead). **Gate class: static/wiring ticket — there is no unit-test suite or coverage tool for a shell script, a Starlark Tiltfile or a kustomization, so suite/coverage is N/A by recorded exemption; verification is AC1 `bash -n` plus AC2–AC12 and read-only file inspection.** The team lead still performs the code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-23 | **Run staging on the existing local k3d cluster, exposed as an optional `--staging` flag.** | The user explicitly chose "Staging mode, same cluster" and "either as optional flag". The repo has no staging cluster (TKT-156b, 2026-11-13), so a separate venue would be a fiction; an opt-in flag keeps the default dev workflow byte-identical. | **Separate staging k3d cluster** (rejected: no such cluster exists and the user chose same-cluster). **Replacing dev mode with staging** (rejected: would break the default workflow). **Manual `kubectl apply` only** (rejected: the user asked for Tilt handoff and UI logs). |
| 2026-11-23 | **Replace `commonLabels` with `labels` + `includeSelectors: false` in the staging overlay.** | `setup-local.sh` already applies `overlays/infra` with `includeSelectors: false`; applying a `commonLabels` overlay on the same objects would rewrite immutable selectors. The infra and infra-only overlays already use the TKT-040 pattern; the dev overlay still uses `commonLabels` (a TKT-040 follow-up) and is unchanged by this ticket. `kubectl kustomize` warns that `commonLabels` is deprecated. | **Keep `commonLabels`** (rejected: deprecation warning + immutable-selector hazard on the same cluster). **Drop the staging label entirely** (rejected: the overlay's `environment: staging` identity is its purpose). |
| 2026-11-23 | **The lane changes files only — it does not provision a cluster, apply the overlay, start Tilt, or contact any cluster.** | The user explicitly ruled "do not provision or run the overlay" at cut time. The deliverable is wiring, not a live venue; every AC is therefore static/offline. A lane that starts a cluster or applies manifests would violate the ruling and risk the shared tree/live venue. | **Run `setup-local.sh --staging` to prove the mode live** (rejected: user ruling; no live execution). **`kubectl apply -k ...` as a smoke test** (rejected: same ruling; AC10 is a file-content check instead). |
| 2026-11-23 | **PASS-2 pre-flight rulings ADOPTED (both lanes HOLD on the same AC12): use a committed-state bar `test "$(git ls-files -- <three paths> | wc -l)" -eq 3`; disclose that the staging file is currently untracked and must be committed under this ticket; pin the Audit QA row to the static instruments.** | Re-verified: `git status --porcelain -- <three paths> \| wc -l` returned 1 at draft (only the untracked staging file) and would return 0 after the required commits, so AC12 could never be re-run at close; `git ls-files -- ...` returns 2 now and 3 once the file is committed. The untracked-file framing was verified with `git cat-file -e HEAD:...` → 128. These are settled ticket-text rulings, not open questions. | **Keep `git status --porcelain` and scope it as implementer-only** (rejected: QA/lead could not reproduce the green). **Leave the untracked file undisclosed** (rejected: false "existing committed contract" framing). **Leave `<command>` in the Audit QA row** (rejected: a closer could fill it with an incoherent Go gate). |
| 2026-11-23 | **PASS-3 promotion pre-flight: ACCEPT on both halves at the same HEAD — technical impl-details grade A, lifecycle clean; ticket flips `draft → open` with the README index mirror in this same change.** | Three capped review passes were used (HOLD 5 → HOLD 1 → ACCEPT). Both final lanes executed all 12 AC bars: AC1/AC6/AC11 green as meaningful invariants, AC2–AC10 red solely for absent deliverables (§2a), AC12 red for the disclosed untracked staging file. No unaccepted ADR dependency, no vacuous bar, no manual/live check. Per the standing auto-promotion ruling the flip needs no separate dispatch instruction; ACs stay unticked and implementation dispatch rests on the user's explicit instruction ("wire it to Tilt", "either as optional flag", "do not provision or run the overlay"). | **Promote without the loop** (rejected: standing pre-flight directive). **Promote on one lane's ACCEPT** (rejected: both halves must ACCEPT at one HEAD). **Tick ACs at promotion** (rejected: ACs are close gates on the built slice). |
| 2026-11-23 | **Tilt gets a third `--mode` value rather than a separate Tiltfile.** | A third mode reuses the existing config seam, infra registrations, and `docker_build` definitions; a separate file would duplicate them and drift. | **Separate `Tiltfile.staging`** (rejected: duplication and drift). **Environment-variable switch** (rejected: the established seam is `--mode`). |

## Acceptance criteria

- [x] **AC1 — Setup script syntax is valid. (R6)**
      Pass bar: `bash -n infrastructure/scripts/setup-local.sh` → exit 0.
- [x] **AC2 — `--staging` is parsed. (R2)**
      Pass bar: `grep -Fq -- '--staging)' infrastructure/scripts/setup-local.sh` → exit 0.
- [x] **AC3 — Staging derives the Tilt mode. (R2)**
      Pass bar: `grep -Fq 'TILT_MODE="staging"' infrastructure/scripts/setup-local.sh` → exit 0.
- [x] **AC4 — Help advertises the flag. (R2)**
      Pass bar: `test "$(bash infrastructure/scripts/setup-local.sh --help | grep -c -- '--staging')" -ge 1` → exit 0.
- [x] **AC5 — Mutual exclusion is enforced with the pinned message. (R2)**
      Pass bar: `grep -Fq 'Error: --staging and --infra-only are mutually exclusive' infrastructure/scripts/setup-local.sh` → exit 0.
- [x] **AC6 — Default mode is unchanged. (R2)**
      Pass bar: `grep -Fq "mode = cfg.get('mode', 'fullstack')" Tiltfile` → exit 0.
- [x] **AC7 — Tilt accepts the staging mode. (R1)**
      Pass bar: `grep -Fq "('fullstack', 'infra-only', 'staging')" Tiltfile` → exit 0.
- [x] **AC8 — Tilt loads the staging overlay. (R1)**
      Pass bar: `grep -Fq "kustomize('infrastructure/kustomize/overlays/staging')" Tiltfile` → exit 0.
- [x] **AC9 — Staging mode registers five Tilt resources for UI logs. (R4)**
      Pass bar: `test "$(awk '/# STAGING MODE RESOURCES/,/^$/' Tiltfile | grep -c 'k8s_resource(')" -eq 5` → exit 0.
- [x] **AC10 — Staging overlay uses selector-safe labels. (R3)**
      Pass bar: `grep -Fq 'includeSelectors: false' infrastructure/kustomize/overlays/staging/kustomization.yaml` → exit 0.
- [x] **AC11 — No credentials added. (R5)**
      Pass bar: `grep -riE 'password:|token:|secret:' infrastructure/kustomize/overlays/staging/kustomization.yaml Tiltfile infrastructure/scripts/setup-local.sh` → exit 1.
- [x] **AC12 — All three in-scope deliverables are committed to the change. (R1)**
      Pass bar: `test "$(git ls-files -- Tiltfile infrastructure/scripts/setup-local.sh infrastructure/kustomize/overlays/staging/kustomization.yaml | wc -l)" -eq 3` → exit 0. This is a committed-state bar: it is green at QA/close when the tree is clean and red while the staging file is untracked.

## AC waivers

(none — leave the table out; no unticked boxes on a done ticket)

## Verification

Implementer run — all 12 AC bars executed exactly as pinned, static/offline only (no cluster, no `kubectl apply`, no Tilt, no `setup-local.sh` invocation beyond the AC4 `--help` path). Final run at the staged-state (AC12 green once all three deliverables are in the index; committed as `da2dc7c54`):

```
=== AC1 ===
$ bash -n infrastructure/scripts/setup-local.sh
exit: 0 (expected: 0)
output: (empty)

=== AC2 ===
$ grep -Fq -- '--staging)' infrastructure/scripts/setup-local.sh
exit: 0 (expected: 0)
output: (empty)

=== AC3 ===
$ grep -Fq 'TILT_MODE="staging"' infrastructure/scripts/setup-local.sh
exit: 0 (expected: 0)
output: (empty)

=== AC4 ===
$ test "$(bash infrastructure/scripts/setup-local.sh --help | grep -c -- "--staging")" -ge 1
exit: 0 (expected: 0)
output: (empty)

=== AC5 ===
$ grep -Fq 'Error: --staging and --infra-only are mutually exclusive' infrastructure/scripts/setup-local.sh
exit: 0 (expected: 0)
output: (empty)

=== AC6 ===
$ grep -Fq "mode = cfg.get('mode', 'fullstack')" Tiltfile
exit: 0 (expected: 0)
output: (empty)

=== AC7 ===
$ grep -Fq "('fullstack', 'infra-only', 'staging')" Tiltfile
exit: 0 (expected: 0)
output: (empty)

=== AC8 ===
$ grep -Fq "kustomize('infrastructure/kustomize/overlays/staging')" Tiltfile
exit: 0 (expected: 0)
output: (empty)

=== AC9 ===
$ test "$(awk '/# STAGING MODE RESOURCES/,/^$/' Tiltfile | grep -c 'k8s_resource(')" -eq 5
exit: 0 (expected: 0)
output: (empty)

=== AC10 ===
$ grep -Fq 'includeSelectors: false' infrastructure/kustomize/overlays/staging/kustomization.yaml
exit: 0 (expected: 0)
output: (empty)

=== AC11 ===
$ grep -riE 'password:|token:|secret:' infrastructure/kustomize/overlays/staging/kustomization.yaml Tiltfile infrastructure/scripts/setup-local.sh
exit: 1 (expected: 1 — no match is the required result)
output: (empty)

=== AC12 ===
$ test "$(git ls-files -- Tiltfile infrastructure/scripts/setup-local.sh infrastructure/kustomize/overlays/staging/kustomization.yaml | wc -l)" -eq 3
exit: 0 (expected: 0)
output: (empty)
```

Supporting detail (read-only):
- AC4 matched three help lines: `Usage: ... [--infra-only] [--staging] [--recreate]`, `  --staging`, and the `sudo ... --staging  # staging on the local cluster` example.
- AC9 awk range resolved to the marker plus the five consecutive calls `gateway`, `core`, `signal`, `ai`, `ops` (count 5, no loop).
- Extra offline sanity check: `python3 -c "compile(open('Tiltfile').read(),'Tiltfile','exec')"` → exit 0, `Tiltfile parses OK` (syntax parse only, no execution).
- Pre-commit observation: AC12 exited 1 while the staging overlay was untracked; it turned green after the explicit `git add` of the three paths and stayed green after commit (as the ticket's committed-state bar predicts).
- No secret/credential/token/password string introduced in any of the three files (AC11 no-match).
- Commit gate output at landing: atomic-commit gate `PASS staged=3 roots=(top-level files)|infrastructure dirty=349`; doc-integrity `REGRESSION=0` / `VERDICT: PASS`; session stamp order + future gates `PASS`.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-23 | devops-lead | QA gate: AC1 `bash -n` + AC2–AC12 static bars (static/wiring ticket — unit suite + coverage N/A by recorded exemption, Plan step 5) | exit 0 / all stated expected exits; 12/12 green (AC11 exit 1 = no match), no findings — bars re-run in the code review of `da2dc7c54` + `24c1053f`; see grade-A row below and `## Verification` |
| 2026-11-23 | devops-lead | Static gate: `bash -n infrastructure/scripts/setup-local.sh` + AC1–AC12 bars + Starlark / YAML syntax parse | exit 0 / stated expected exits; `bash -n` clean, `python3 -c "compile(open('Tiltfile').read(),'Tiltfile','exec')"` parse OK, staging kustomization YAML parse OK; no findings |
| 2026-11-23 | devops-lead | **Code review (QA stage) — grade A** | Independent review of `da2dc7c54` (code) and `24c1053f` (evidence). Preconditions PASS: ticket paths clean; all 5 in-scope paths carry `Refs: TKT-386`; AC1–AC12 re-run 12/12 green (AC11 exit 1 as required), `bash -n` clean, Starlark and YAML parse clean. **A Quality:** staging overlay matches sibling TKT-040 pattern (`infra/kustomization.yaml:68-71` vs `staging/kustomization.yaml:22-25`); explicit stderr plus exit 2 guard (`setup-local.sh:149-153`), `fail()` on bad mode (`Tiltfile:25`); no dead code — `runtime_images()` called at `Tiltfile:326` and `:366`. **B Pragmatic:** 3 code files only, no drive-by; helper extraction is required by the impl details. **C Secure:** AC11 no credential match; fail-closed `fullstack` default (`Tiltfile:24`); mutual exclusion exits 2 before any cluster command. **D Production-grade:** opt-in files-only mode by explicit user ruling (Decision log 2026-11-23, Scope, Risks) — no live run permitted, so no prod-mode exercise is expected; fail-closed default is the unchanged fullstack path; reasoning recorded. **E Testability:** suite/coverage N/A by recorded exemption (no harness for shell/Starlark/kustomize); 12 deterministic pinned bars cover every new path incl. negative AC11, plus Starlark/YAML parse checks. **F Goal & Scope:** all in-scope items delivered, impl details matched exactly (marker plus 5 consecutive calls `Tiltfile:368-373` with no blank line and no loop; 11 infra `k8s_resource` registrations still unconditional at `:87-223`); no stub, no contract drift, no vacuous AC. **G Hygiene:** deprecated `commonLabels` key removed (replaced at `staging/kustomization.yaml:22-25`); `bash -n` and parse clean; no trailing whitespace. Grade **A** — no REQUESTED-CHANGES. |
| 2026-11-23 | devops-qa | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs`** | exit 0; `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=302  PLACEHOLDER=1  UNDATED=1`; `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` No REGRESSION finding names TKT-386 — the gate emitted 0 REGRESSION findings and TKT-386 appears nowhere in its output. L8 `codeReviewRecord()` returns true for the 2026-11-23 devops-lead tier-A review row at :192 (Code review token + `-lead` owner + passing `grade A` token on one row). |
| 2026-11-23 | devops-lead | **Close verdict + commits** | **ACs 12/12 ticked** with executed evidence in `## Verification` (AC1–AC10 + AC12 exit 0; AC11 exit 1 as required); Status → done; README index cell mirrored; no AC waived. QA-stage code review graded **A** by devops-lead (row above, `116270841`); final read-only doc-integrity gate PASS (exit 0, `REGRESSION=0 HISTORICAL-DISCLOSED=302 PLACEHOLDER=1 UNDATED=1`, no REGRESSION naming TKT-386, `986e4641`). All five TKT-386 SHAs: `da2dc7c54a1e342383e1b53888cb8195bcb63f1c` (implementation — Tiltfile, setup-local.sh, staging kustomization), `24c1053f876e6e54308ed5f18a604f9655dbf07d` (verification evidence + session), `1103e2f8` (draft→open promotion), `1162708416b21eac9a9fc226bc7a048f78056f27` (QA code-review grade A), `986e4641e99eb1e2938bd7641f3eadfcee466a38` (final doc-integrity gate). Files-only change — no cluster contacted, no overlay applied, no push. |

## Files touched (TKT-386)

| File | Date | Commit |
| ---- | ---- | ------ |
| Tiltfile | 2026-11-23 | da2dc7c54 |
| infrastructure/scripts/setup-local.sh | 2026-11-23 | da2dc7c54 |
| infrastructure/kustomize/overlays/staging/kustomization.yaml | 2026-11-23 | da2dc7c54 |
| docs/sessions/2026-11-23.md | 2026-11-23 | 1103e2f8, 24c1053f, 1162708, 986e464 |
| docs/tickets/TKT-386-staging-mode-tilt-setup-local.md | 2026-11-23 | 1103e2f8, 24c1053f, 1162708, 986e464 |

## Risks / open questions

- Applying the staging overlay and the `overlays/infra` overlay to the same cluster means staging inherits the dev PVCs, certs, and data; it is a staging-*shaped* local mode, not an isolated environment. This is the user's explicit ruling and is not a defect.
- Tilt `down` deletes everything Tilt applies (TKT-071). The staging overlay contains no PVCs, so durable data applied by `setup-local.sh` survives.
- Two modes applying different `environment` labels to the same objects could still conflict if a future overlay reintroduces selector-affecting labels; AC10 pins the current fix.
- No live "logs appear in UI" AC is included because it requires a running cluster and manual observation; AC9 is the mechanical proxy that the resources are registered.
