<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Local k3d cluster staging deployment guide

- **Type:** docs
- **Priority:** P5
- **Tags:** devops, docs, dx
- **Status:** done
- **Responsible agent:** devops-doc
- **Agents (lifecycle):** supervisor (author/cutter); devops-doc (implementer); devops-lead (QA/reviewer); supervisor (closer)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`

## Goal

A contributor-facing guide documents the current, working procedure for setting up the local k3d cluster and deploying the **staging environment** to it (`setup-local.sh --staging` → Tilt `staging` mode → `infrastructure/kustomize/overlays/staging`), so a contributor can bring up a staging-shaped deployment on the local cluster without guessing flags or following dev-centric steps. The guide reflects the tree at this HEAD (staging was wired into Tilt by [TKT-386](TKT-386-staging-mode-tilt-setup-local.md)); the `fullstack` and `infra-only` dev modes appear only as context, never as the subject.

## Requirements

- **R1 — Source-of-truth accuracy.** Every command, flag, port, overlay path, and mode name in the guide MUST be traceable to a byte in the repo at this HEAD (named `file:line` in the guide's source notes or in Verification). Supersedes: none.
- **R2 — No live-infra execution by agents.** All research and verification for this ticket is read-only: no `kubectl`, `k3d`, `tilt`, `helm`, `docker`, port-forward, or `sudo` invocation. Reproduction of deploy steps is documented for the user to run, not executed by an agent. Supersedes: none.
- **R3 — Safe/unsafe boundary is explicit.** The guide MUST state which operations are destructive (`--recreate`, PVC deletion, `openbao-data` re-init) and which are safe to repeat (idempotent `setup-local.sh`, `tilt down`/`tilt up`, re-apply), with the sanctioned recovery path for each. Supersedes: none.
- **R4 — Staging path accuracy.** The guide MUST center on the staging path: the `--staging` flag, the `tilt up -- --mode=staging` equivalent, the manual `kubectl apply -k infrastructure/kustomize/overlays/staging` alternative, the same-cluster/no-second-cluster rule, the `:staging` image tags and `environment: staging` labels, the fact that staging registers five Tilt app resources with **no** Tilt port-forwards (host access via `kubectl port-forward`), and that `--staging` and `--infra-only` are mutually exclusive. Supersedes: none.
- **R5 — No secrets in the guide.** No live token, key, password, or `.env` value may be committed; credentials are described by their delivery mechanism and env-var name only. Supersedes: none.
- **R6 — Projection, not mutation.** This ticket creates/updates documentation only; it does not change cluster manifests, scripts, or runtime code. Supersedes: none.

## Background / context

`docs/developer-setup.md` already describes a k3d + Tilt setup, but its "Quick Start" deploy steps are stale relative to the current tree:

- It presents `kubectl apply -k infrastructure/kustomize/overlays/dev` and `docker buildx bake --load` as the deploy path; the canonical path at this HEAD is `setup-local.sh` provisioning infra and then executing into `tilt up -- --mode=<mode>` (`infrastructure/scripts/setup-local.sh:308-357`, `Tiltfile:1-13`).
- It does not mention the three Tilt modes, the in-cluster registry pin, the PVC durability rule, or the current OpenBao token handoff (`setup-local.sh:301-306` echo-only, `openbao-status.sh` manual).

Related tickets already present in the index but none is a setup/deploy guide: [TKT-014](TKT-014-local-infra-cluster.md) (built the cluster), [TKT-031](TKT-031-tilt-managed-dev.md), [TKT-032](TKT-032-tilt-in-setup-local.md), [TKT-033](TKT-033-infra-only-setup.md), [TKT-038](TKT-038-helmfree-dev-infra.md), [TKT-071](TKT-071-tilt-down-data-survival.md), [TKT-386](TKT-386-staging-mode-tilt-setup-local.md) (built the pieces this guide documents). Cut as a new docs ticket rather than reopening any of those done tickets.

## Scope

- In scope:
  - One new staging-focused guide file under `docs/` covering prerequisites, cluster creation via `setup-local.sh --staging`, what the script provisions (shared local cluster, namespace, PVCs, certs, `overlays/infra` first), the Tilt `staging` handoff, the staging overlay's contents and behavior, image/registry behavior, how to reach the five app workloads (Tilt UI logs + `kubectl port-forward`, since staging declares no Tilt forwards), health verification, idempotence vs destructive operations, cleanup, and troubleshooting grounded in the repo's recorded failure modes.
  - Explicit statement that staging runs on the **same** local k3d cluster (no second cluster/registry/namespace/PVCs) and inherits the dev PVCs, certs and data — a staging-*shaped* local mode, not an isolated environment ([TKT-386](TKT-386-staging-mode-tilt-setup-local.md) R1 and Risks).
  - Source notes in the guide (or its Verification record) naming the `file:line` for each material claim.
  - A short pointer from `docs/developer-setup.md` to the new guide; the pointer is additive and does not rewrite existing prose.
- Out of scope / non-goals:
  - Running any cluster command, starting/stopping services, or applying manifests (hard rule 5; user runs the documented steps).
  - Changing `Tiltfile`, `setup-local.sh`, Kustomize manifests, Dockerfiles, or any runtime code (R6).
  - Rewriting `docs/developer-setup.md` beyond the additive pointer.
  - Provisioning a remote staging cluster or a second local cluster — the user ruled staging runs on the same local k3d cluster.
  - Fullstack / `infra-only` dev workflows as the guide's subject (they appear only as context for flags and provisioning).
  - Production deployment.
  - Fixing the stale steps in `developer-setup.md` (recorded as a follow-up decision, not repaired here).

## Implementation details

- Guide file path stays `docs/local-k8s-setup-and-deploy.md` (already created by the first slice; flat `docs/` root matches `developer-setup.md`, `how-to-run-tests.md` convention). The follow-up slice REWRITES its content to staging scope; no rename, no delete.
- Canonical staging commands the guide MUST carry, copied from source (not invented):
  - `sudo ./infrastructure/scripts/setup-local.sh --staging` — `setup-local.sh:8-10, 81-84, 101, 112, 156-163`.
  - `tilt up -- --mode=staging` (equivalent direct invocation) — `Tiltfile:5, 19, 22-26, 374-384`.
  - `kubectl apply -k infrastructure/kustomize/overlays/staging` (manual alternative) — `overlays/staging/kustomization.yaml:5-8`.
  - `kubectl -n csprng port-forward svc/<app> <local>:<port>` for host access — staging registers five app resources with **no** Tilt forwards (`Tiltfile:374-384`); resolve the real Service names/ports from `infrastructure/kustomize/base`.
  - `sudo ./infrastructure/scripts/setup-local.sh --recreate` (destructive: deletes cluster first) — `setup-local.sh:11, 58-60, 187-200`.
  - `sudo ./infrastructure/scripts/setup-local.sh --mtls` — `setup-local.sh:14-15, 245`.
  - `infrastructure/scripts/openbao-status.sh` for manual token delivery — `setup-local.sh:301-306`.
  - `infrastructure/scripts/generate-certs.sh` is invoked by the script, not by the user — `setup-local.sh:242-245`.
- Staging overlay facts to document: resources `../../base` + `../../infra`; `environment: staging` via `labels` with `includeSelectors: false` (TKT-040 selector-safe pattern); image `newTag: staging` for all five apps — `overlays/staging/kustomization.yaml:12-37`.
- Same-cluster rule and inherited data come from [TKT-386](TKT-386-staging-mode-tilt-setup-local.md) R1 (`setup-local.sh` provisions one cluster, no second registry/namespace/PVCs) and Risks (staging inherits dev PVCs/certs/data).
- Infra port-forwards come from `Tiltfile:87-258`; note staging has no app forwards (`Tiltfile:379-384`). PGTest venue is 15432 and the durable PG is 5432 — `Tiltfile:128-154`.
- Registry pin is `10.43.109.94:5000` with node mirror from `infrastructure/scripts/k3d-registries.yaml:1-45`.
- Boundary: this ticket consumes `setup-local.sh`, `Tiltfile`, and the Kustomize overlays as read-only interfaces; the implementation half is the doc file only, the script/manifest half is owned by the tickets named in Background. No changes cross that boundary (R6).

## Plan

1. Research slice (read-only, devops-doc): read `infrastructure/scripts/setup-local.sh`, `Tiltfile`, `infrastructure/scripts/k3d-registries.yaml`, `overlays/staging/kustomization.yaml` plus `overlays/dev|infra` and `infra/kustomization.yaml` for contrast, [TKT-386](TKT-386-staging-mode-tilt-setup-local.md), `docs/developer-setup.md`, and the infra README; extract the exact staging commands/flags/labels/ports with `file:line` evidence. No cluster commands (R2).
2. Rewrite slice (devops-doc): REPLACE the first slice's dev-centric content in `docs/local-k8s-setup-and-deploy.md` with the staging-focused guide from that evidence; keep the one-line pointer in `developer-setup.md`; commit the slice atomically with a `Refs: TKT-420` footer (R1, R3, R4, R5, R6). The first slice's commit `d1665c6a17e54284e99f49854bfcdc7e9920e615` is retained as history; this slice supersedes its content.
3. Independent review (devops-lead): grade the written doc on accuracy against source, coverage of R1–R6, and absence of secrets; file the verdict in `## Audit` with `grade A`/`A+` and evidence.
4. QA gate (owner: supervisor + devops-lead): run the read-only doc-integrity and doc-governance checks (no cluster commands) and cite results in `## Audit`.
5. Lead close-out (owner: supervisor): verify 100% ACs ticked, all commits landed, review grade and doc-integrity cited; flip `Status` to `done` in the close commit and mirror the index row.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Cut TKT-420 instead of editing `developer-setup.md` alone | The user asked for a doc on properly setting up and deploying to the local cluster; `developer-setup.md` has a stale deploy section and omits the three modes, registry pin, PVC durability, and current OpenBao handoff. A dedicated accurate guide plus an additive pointer preserves the existing doc while giving contributors one canonical path. | Rewriting `developer-setup.md` in place (rejected: would mix a trust repair into other lanes' shared tree and erase the record of what changed); no ticket (rejected: the repo's `commit-msg` gate requires a `Refs: TKT-NNN` footer for any committed slice). |
| 2026-11-29 | Start `in-progress`, not `draft` | The user directly instructed the Supervisor to write the doc, which is the dispatch authorization; the draft pre-flight promotion loop (TKT-258) applies to draft tickets awaiting dispatch, not to a directly-ordered docs slice. | `draft` + full two-lane pre-flight (rejected: unnecessary gate for a user-dispatched docs slice; would delay the requested deliverable without adding evidence). |
| 2026-11-29 | Priority P5 (venue enablement, no product behavior change) | The guide is local-cluster venue documentation and changes no runtime behavior; P5 ("build, CI, and venue enablement") is the closest band. P8 would imply the doc describes code not yet written, which is false here. | P8 (rejected: guide describes existing HEAD, not future code); P6 (rejected: no record-correctness defect is being fixed). |
| 2026-11-29 | Research and verification are read-only; no cluster commands | Hard rule 5 forbids agents from running `kubectl`/`k3d`/`tilt`/`docker`/port-forwards or other services without an explicit user action request. The user asked for a doc, not a live deploy, so all claims are sourced from files at HEAD. | Running a live `setup-local.sh` to "verify" (rejected: violates hard rule 5 and would touch a shared venue). |
| 2026-11-29 | New guide at `docs/local-k8s-setup-and-deploy.md` | Flat `docs/` root matches the existing contributor docs (`developer-setup.md`, `how-to-run-tests.md`); no `docs/devops/` directory exists to slot into. | `docs/runbooks/` (rejected: this is a setup guide, not an incident runbook); `docs/architecture/` (rejected: design/spec-only, not binding how-to). |
| 2026-11-29 | **User correction: the guide is for STAGING deployment, not dev — rewrite the first slice's dev-centric content around `setup-local.sh --staging` → Tilt `staging` → `overlays/staging`.** | The user clarified the intended subject after the first slice landed. The repo has an exact staging path wired by [TKT-386](TKT-386-staging-mode-tilt-setup-local.md); the first slice documented all three modes with fullstack as the default and staging as a minor variant, which does not answer "how to deploy staging". Keep the same file path (no rename/delete churn) and supersede its content by addition. | Discard the first slice and cut a new ticket (rejected: same deliverable, same number, needless re-index); keep the dev-centric guide and add a staging appendix (rejected: user said the doc is for staging, not dev — staging must be the subject, not an afterthought); rename the file (rejected: churn with no benefit, and the additive pointer would need repair). |
| 2026-11-29 | **Disclosed attribution anomaly — the staging rewrite's bulk bytes landed in `e946a4461d3c49db23208b73b42793649bc7af84` (`docs(tickets): fix TKT-419 pass2 blockers`, footer `Refs: TKT-419`), which swept the staged `docs/local-k8s-setup-and-deploy.md` (324 changed lines) alongside `TKT-419-structured-one-shot-live-proof-evidence.md`.** No amend/rebase/revert of that commit was performed; the owning lane re-touched the file with its own footer in `0df54c0a`, `5f19242a` and `c89d4fd`. | A concurrent lane's commit swept the staged guide while another commit was reset away. Protocol forbids amending or rebasing a commit that is not HEAD-and-yours, and forbids reverting another lane's work, so the honest resolution is disclosure plus subsequent owner-footered commits — not history rewriting. The independent reviewer judged this a disclosed process event, not a scope defect, and did not downgrade the grade. This row names the exact SHA/subject/footer/swept paths so `git log` can reconcile the true landing. | Amending `e946a4461` to add a TKT-420 footer (rejected: not HEAD-and-ours, rewrites another lane's commit); reverting the sweep (rejected: destroys the concurrent lane's TKT-419 evidence fix); silently ignoring it (rejected: `git log --grep=TKT-420` would not find the rewrite's true landing). |
| 2026-11-29 | **Post-close user correction (by addition): staging builds Docker images for deployment, with no live reload / watch mode from local dev services — BUT Tilt is still used to watch the deployed workloads' logs in the web UI.** Amend the guide's "Deploy/watch path" framing to an explicit image-build/deploy statement, state that no `apps/*/scripts/dev.sh` host dev service runs in staging, and preserve the Tilt web-UI log-watching role; keep the ticket `done` and record the correction with a fresh review row. | The user clarified the semantic after close. The Tiltfile's staging branch calls `runtime_images()` (`docker_build` outputs from `infrastructure/dockerfiles/*.Dockerfile`) and registers five `k8s_resource(workload=...)` calls (`Tiltfile:371-384`) — those registrations are what stream container logs in the Tilt UI. No `apps/*/scripts/dev.sh` host dev service is started; that path belongs to `infra-only` (`setup-local.sh:5-7`, `Tiltfile:386-402`). A by-addition amendment preserves landed history without reopen/index churn. | Reopening `done → in-progress` for a one-paragraph clarification (rejected: by-addition amendment is the repo's established shape for post-close corrections); claiming staging has no `docker_build` (rejected: false — `runtime_images()` is called in the staging branch); dropping Tilt UI log watching (rejected: the user explicitly said it still applies); claiming live reload from local dev services (rejected: the user ruled this out; dev-host scripts are `infra-only` only). |

## Acceptance criteria

- [x] **AC1 — Guide exists (R1).** `docs/local-k8s-setup-and-deploy.md` exists and is non-empty. Pass bar: `test -s docs/local-k8s-setup-and-deploy.md` → exit 0.
- [x] **AC2 — Staging-focused (R4).** The guide's title and primary procedure are staging. Pass bar: first heading contains `Staging`; `grep -Fc -- '--staging'` ≥ 1, `grep -Fc 'mode=staging'` ≥ 1, and `grep -Fc 'overlays/staging'` ≥ 1 in the guide.
- [x] **AC3 — Canonical staging commands documented (R1).** The guide contains the exact literals `sudo ./infrastructure/scripts/setup-local.sh --staging`, `tilt up -- --mode=staging`, and `kubectl apply -k infrastructure/kustomize/overlays/staging`. Pass bar: `grep -F` each literal → exit 0.
- [x] **AC4 — Staging boundaries documented (R3, R4).** The guide states staging uses the same local cluster with no second cluster (and inherits dev PVCs/certs/data), that `--staging` and `--infra-only` are mutually exclusive, that staging app resources have no Tilt port-forwards (use `kubectl port-forward`), and that `--recreate` is destructive while `tilt down`/`tilt up` is safe for data. Pass bar: devops-lead review confirms each statement with a source anchor.
- [x] **AC5 — No secrets committed (R5).** No live token/key/password value or `.env` content appears in the guide. Pass bar: `grep -nE 'OPENBAO_TOKEN=[^<[:space:]]|postgres-password|base64 -d' docs/local-k8s-setup-and-deploy.md` → exit 1 (no match); reviewer confirms by reading.
- [x] **AC6 — Source notes present (R1).** Every material claim maps to a `file:line` source note in the guide or in `## Verification`, including the staging overlay and TKT-386 boundaries. Pass bar: devops-lead spot-checks ≥ 6 anchors against HEAD.
- [x] **AC7 — No code/manifest changes (R6).** Each slice commit in this ticket contains only documentation paths. Pass bar: commit pathspec review by Supervisor over both slice commits.
- [x] **AC8 — Docs review passed (R1, R5).** devops-lead filed an independent `## Audit` review row with `grade A` or `A+` and per-criterion evidence, against the **staging** rewrite; doc-integrity gate exits 0. Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0.

## Verification

Executed read-only (no cluster/service command, no sudo). Agent runs reproduced by the Supervisor and the independent reviewer:

```
test -s docs/local-k8s-setup-and-deploy.md                  → exit 0
head -1 docs/local-k8s-setup-and-deploy.md                  → "# Deploying Staging to the Local k3d Cluster"  (contains Staging)
grep -Fc -- '--staging'                                     → 12
grep -Fc 'mode=staging'                                     → 6
grep -Fc 'overlays/staging'                                 → 9
grep -F 'sudo ./infrastructure/scripts/setup-local.sh --staging'  → exit 0
grep -F 'tilt up -- --mode=staging'                         → exit 0
grep -F 'kubectl apply -k infrastructure/kustomize/overlays/staging' → exit 0
grep -nE 'OPENBAO_TOKEN=[^<[:space:]]|postgres-password|base64 -d' docs/local-k8s-setup-and-deploy.md → exit 1 (no match; only <dev-password>/<token> placeholders)
grep -n 'Go 1\.' docs/local-k8s-setup-and-deploy.md         → "Go 1.26+"; grep -n 'go.mod:3' → N35
grep -n '172-180' docs/local-k8s-setup-and-deploy.md        → line 222 (N25 TLS anchor)
git status --short -- docs/local-k8s-setup-and-deploy.md docs/developer-setup.md → empty
node scripts/gate-doc-integrity.mjs --root . --quiet        → exit 0; REGRESSION=0; HISTORICAL-DISCLOSED=308; PLACEHOLDER=1; UNDATED=1
```

Source-anchor spot-checks at HEAD by devops-lead: N1, N2, N3, N4, N16, N17, N21, N22, N24, N28, N29, N35 — all resolved to the cited bytes; the first pass's four defects (wrong PVC/token anchor, stale Go version, wrong signal host-port claim, contradictory `.env` anchor) were each confirmed fixed in pass 2.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-29 | devops-doc | Docs slice (first, dev-centric): `d1665c6a17e54284e99f49854bfcdc7e9920e615` | Landed with `Refs: TKT-420`; content superseded by the user's staging correction. |
| 2026-11-29 | devops-doc | Staging rewrite landings: `0df54c0a50d97bfadbce5181fb9d7e34cf266105`, `5f19242a917cc41f8534cd0f36fc3458b884a098`, `c89d4fd12a83462ea7322215b05746fb2607857f` | Doc-only paths, each `Refs: TKT-420`; guide clean at HEAD. Bulk rewrite bytes landed in disclosed `e946a4461` (footer `Refs: TKT-419`) — see Decision log row 2026-11-29; no amend/rebase performed. |
| 2026-11-29 | devops-doc | Mechanical AC bars (test -s; grep counts; exact-literal greps; secret grep; gate-doc-integrity `--root .`) | All green — see `## Verification`; no test suite/coverage applies to a docs-only slice. |
| 2026-11-29 | devops-lead | **Code review (QA stage) — grade A** | Independent second pass of the staging doc at HEAD. Preconditions: doc paths clean; TKT-420 footers present on owner commits; all checks run read-only. A Quality: 35 source notes, all four first-pass defects resolved. B Pragmatic: same path, additive pointer, no drive-by. C Secure: secret grep exit 1, destructive ops flagged. D Production-grade: staging path deployable as written, same-cluster/inherited-data/no-app-forwards verified against source. E Testability: AC1–AC7 bars re-run green, 10+ anchors spot-checked. F Goal & Scope: staging is the subject, no stub, no code drift. G Hygiene: Go 1.26+, N25 TLS anchor tightened, links resolve. Attribution anomaly disclosed, not downgraded. |
| 2026-11-29 | supervisor | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | Exit 0; `REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`; no REGRESSION names TKT-420; nothing under `docs/` rewritten by the gate. |
| 2026-11-29 | supervisor | Close verdict + commits (`3e349854841aaf081424cef6efda84e488765a8b`) | ACs 8/8 ticked with recorded evidence; QA code review `grade A` by devops-lead; final doc-integrity gate PASS; attribution anomaly disclosed in Decision log; Status → done. |
| 2026-11-29 | devops-lead | **Code review (QA stage, post-close corrections) — grade A+** | Independent re-review of `6dc3736e`, `96e77f4f`, `658a9b43`, `b50f3cd`. Interim A− on one categorical "only watch / not source hot-reload" sentence; fixed by `b50f3cd` (excludes only the host-side `apps/*/scripts/dev.sh` loop, notes Tilt `live_update` syncs gateway/ai source at `Tiltfile:280-282`, `318-320`), re-checked A+ with no new finding. All four user corrections verified: image-build deploy, no local dev-service watch, Tilt web-UI log watching retained, in-place overwrite of dev workloads with data preserved; plus the explicit "never destroy the dev cluster" warning. |
| 2026-11-29 | supervisor | Post-close doc-integrity gate re-run (read-only) | `node scripts/gate-doc-integrity.mjs --quiet` → exit 0; `REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`; no REGRESSION names TKT-420; nothing under `docs/` rewritten by the gate. |

## Files touched (TKT-420)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-420-local-k8s-setup-deploy-doc.md` | 2026-11-29 | this close commit |
| `docs/local-k8s-setup-and-deploy.md` | 2026-11-29 | d1665c6a, 0df54c0a, 5f19242a, c89d4fd (bulk bytes in disclosed e946a4461, footer TKT-419) |
| `docs/developer-setup.md` (one-line pointer) | 2026-11-29 | d1665c6a |
| `docs/tickets/README.md` (index row) | 2026-11-29 | this close commit |
| `docs/sessions/2026-11-29.md` | 2026-11-29 | 986428396 (concurrent lane swept the TKT-420 section in by addition; content preserved, no rewrite) |
| `docs/local-k8s-setup-and-deploy.md` (post-close corrections) | 2026-11-29 | 6dc3736e, 96e77f4f, 658a9b43, b50f3cde |
| `docs/sessions/2026-11-29.md` (addendum section) | 2026-11-29 | this addendum commit |

## Risks / open questions

- `docs/developer-setup.md` remains stale in its Quick Start deploy steps; this ticket only adds a pointer (R6 limits scope). Follow-up: a separate docs ticket to repair or retire that section.
- No live deploy proof is possible under hard rule 5; the guide is validated against source bytes and the lead's read-only review, which is the recorded substitution for a user-run live proof.
- Concurrent lanes have extensive uncommitted work in the shared tree; only the paths listed in `## Files touched` are staged by this ticket's slices.
