<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Production deployment guide (target-state, isolated cluster)

- **Type:** docs
- **Priority:** P5
- **Tags:** devops, docs, dx
- **Status:** in-progress
- **Responsible agent:** devops-doc
- **Agents (lifecycle):** supervisor (author/cutter); devops-doc (implementer, pending); devops-lead (QA/reviewer, pending); supervisor (closer — deferred until prod-ready)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`

## Goal

An operator-facing production deployment guide exists that specifies the **target-state** prod topology: a separate, isolated cluster with its own PVCs and data, two replicas per stateless app workload, and a blue/green cutover with rollback — while stating plainly that no prod overlay or manifests exist at HEAD and that implementing this topology is follow-on DevOps work, not something the guide can perform today.

**Status contract (user ruling 2026-11-29):** this ticket stays `in-progress` **until prod-ready** is ruled by the user. A complete, reviewed guide does not by itself close the ticket; the close verdict and `Status → done` are deferred to that ruling (R6).

## Requirements

- **R1 — Source-cited.** Every material claim MUST map to a `file:line` in the repo or a linked doc at HEAD; no invented commands, flags, ports, or manifests. Supersedes: none.
- **R2 — Read-only research.** No `kubectl`, `k3d`, `tilt`, `helm`, `docker`, port-forward, or `sudo` invocation; no provisioning or applying anything. The user runs any future live steps. Supersedes: none.
- **R3 — No secrets.** No token, key, password, or `.env` value in the guide; credentials are named by env var / delivery mechanism only. Supersedes: none.
- **R4 — Target-state honesty.** The guide MUST state that at HEAD there is no `overlays/prod`, all committed workloads are `replicas: 1`, and blue/green is documented only as an upgrade method in `docs/architecture/single-tenant-deployment.md` §6.4. It MUST NOT present target steps as runnable against a committed prod overlay. Supersedes: none.
- **R5 — Isolation boundary.** Prod MUST be a separate cluster with its own namespace, registry, PVCs and data; it MUST NOT share dev/staging clusters, PVCs, or data, and no step may destroy the dev venue. Supersedes: none.
- **R6 — Status hold.** `Status` stays `in-progress` until the user rules prod-ready; no `done` flip, no close verdict, regardless of guide completeness or review grade. Supersedes: none.
- **R7 — Docs-only.** No manifests, scripts, code, or config may be added or changed by this ticket. Supersedes: none.

## Background / context

The user asked for a prod deployment guide that "minimally mirrors prod behavior" — blue/green deployment, two replicas per workload, and a separate isolated cluster and PVCs. Research at cut time found:

- No prod overlay exists: `infrastructure/kustomize/overlays/` contains only `dev`, `infra`, `staging`.
- All committed app and infra workloads declare `replicas: 1` (`infrastructure/kustomize/base/{gateway,core,signal,ai,ops}.yaml:10`, infra deployments accordingly).
- Blue/green is listed only as an upgrade method in [single-tenant-deployment.md §6.4](../architecture/single-tenant-deployment.md) ("Parallel deployment, switch traffic"), alongside compute sizing (3 nodes minimum, 5+ recommended) and node/storage requirements in §3.
- Existing prod-hardening docs ([prod-hardening-full-stack.md](../architecture/prod-hardening-full-stack.md), [prod-hardening-email-encryption.md](../architecture/prod-hardening-email-encryption.md)) cover PII-at-rest and deploy-gate checks, not cluster topology or rollout.

This is therefore a **design/target-state** guide: it records the intended prod shape so implementation can be scoped into later DevOps tickets, and it is explicit about the gap between target and HEAD. No existing ticket covers this guide: [TKT-420](TKT-420-local-k8s-setup-deploy-doc.md) documents the local staging path on the shared dev cluster, and TKT-386 wired staging into Tilt; neither specifies prod topology.

## Scope

- In scope:
  - One new target-state guide at `docs/prod-deployment.md`.
  - Isolation model (separate prod cluster, namespace, registry, PVCs, kubeconfig context; no shared data; no dev destruction).
  - Replica model (two replicas per stateless app workload; stateful stores called out as needing their own HA strategy rather than a blanket 2).
  - Blue/green rollout shape (two parallel colors, readiness/smoke gates, traffic cutover, rollback to previous color, no early teardown), with the caveat that no prod overlay implements it yet.
  - Prod deploy gates already documented elsewhere (TLS/mTLS, RLS `FORCE ROW LEVEL SECURITY`, migrations, OpenBao/Transit, observability, backup/restore) as pointers, not redefinitions.
  - A "what exists at HEAD / what must be built" gap table and source notes.
  - An implementation worklist naming the manifests/overlays to create (prod namespace + isolated PVC set, `overlays/prod/kustomization.yaml` and patches, separate cluster/registry config, immutable image build/push, migration/backup job, cutover/rollback runbook, observability config).
  - A configuration/env-var matrix with exact sourced variable names, purposes, and which HEAD values are dev-only and must be replaced in prod.
  - Recommended DNS, load-balancer and proxy setup for tenant subdomain resolution (wildcard DNS, wildcard TLS Secret, ingress/LB host routing that preserves `Host`/`X-Forwarded-*`, tenant-resolution contract with fail-closed unknown-subdomain behavior, and blue/green traffic flip at that layer), grounded in the subdomain-provisioning tickets; unverified behavior tagged `verify`.
- Out of scope / non-goals:
  - Creating `overlays/prod`, prod manifests, Helm charts, or any code/config (R7).
  - Provisioning a cluster, applying manifests, starting services, or any live command (R2).
  - Local dev/staging guides (TKT-420 owns staging; `developer-setup.md` owns dev).
  - Declaring the platform prod-ready; that is the user's ruling and the condition for closing this ticket (R6).

## Implementation details

- Guide path: `docs/prod-deployment.md` (flat `docs/` root, matching `developer-setup.md`, `prod-hardening-*.md`). No `docs/runbooks/` placement (this is a deployment guide, not an incident runbook).
- Opening banner MUST say "target state", that it is **not deployable as written at HEAD**, and point to the gap table.
- Isolation section: separate cluster name (context) distinct from `k3d-csprng`, separate namespace, registry, PVC set and data; staging/dev data never shared; no `--recreate`/`k3d cluster delete` against the dev venue. Do **not** invent a concrete cluster name or command as if implemented — mark names as placeholders to be pinned when prod infra is built.
- Replica section: `replicas: 2` for the five stateless app workloads (`gateway`, `core`, `signal`, `ai`, `ops`), each with pod anti-affinity and readiness/liveness probes as the target shape; explicitly state stateful components (Postgres/Percona, OpenBao, Temporal, Valkey/NATS, SeaweedFS) need an HA design of their own and are **not** covered by the blanket "2 replicas".
- Blue/green section: two complete color stacks, deploy inactive color, wait readiness + smoke, flip ingress/Service selector, observe, keep previous color for rollback until sign-off; cite `docs/architecture/single-tenant-deployment.md` §6.4 and `docs/architecture/reliable-resilient-durable.md` where applicable. Mark as target design only.
- Gap table: HEAD facts (no prod overlay; `replicas: 1`; dev/staging overlays only; blue/green prose-only) vs target artifacts to build, each with a source anchor.
- Boundary: this ticket consumes architecture docs and HEAD manifests as read-only interfaces; the implementation half is the guide file only, the manifest/cluster half belongs to future DevOps tickets. No byte crosses that boundary (R7).

## Plan

1. Research slice (read-only, devops-doc): read the architecture docs named in Background, the base/infra manifests for replica counts and workload names, the dev/staging overlays for contrast, and `docs/tickets/TKT-420-local-k8s-setup-deploy-doc.md`; record `file:line` evidence. No cluster commands (R2).
2. Write slice (devops-doc): create `docs/prod-deployment.md` from that evidence; commit atomically with a `Refs: TKT-421` footer (R1, R3, R4, R5, R7).
3. Independent review (devops-lead): grade the guide on the seven criteria with `A` floor; file the verdict in `## Audit`. Ticket remains `in-progress` (R6).
4. QA gate (supervisor + devops-lead): run mechanical AC bars and the read-only doc-integrity gate; record results in `## Audit`. No live cluster contact.
5. Lead status ruling (deferred): **the ticket stays `in-progress` until the user rules prod-ready.** Only then may a lead file the close verdict, tick the close row, and flip `Status → done` with commit SHAs. No agent may flip it early (R6).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Cut TKT-421 as a new docs ticket (next free number after TKT-420) | The user asked for a prod deployment guide; no existing ticket covers prod cluster topology, and TKT-420 is scoped to the local staging path on the shared dev cluster. | Reopening TKT-420 (rejected: different venue and scope); no ticket (rejected: repo `commit-msg` gate requires a `Refs: TKT-NNN` footer for committed slices). |
| 2026-11-29 | **Status stays `in-progress` until prod-ready (user ruling)** | The user explicitly directed this after the guide request. A doc can be complete and graded A while production infrastructure is still unbuilt; `done` would falsely imply readiness. | Closing on guide completion (rejected: contradicted by the user's explicit hold); `qa` status (rejected: no close gate is in progress — the ticket waits on an external prod-ready ruling, so `in-progress` is the honest state). |
| 2026-11-29 | Write a **target-state** guide, not a current-state runbook | There is no `overlays/prod`, all workloads are `replicas: 1`, and blue/green is prose-only at HEAD. A guide that reads as deployable today would mislead an operator and invent contract decisions. | Inventing a prod overlay in the doc (rejected: no such manifests exist; would be fabrication); omitting the guide until prod exists (rejected: the guide is what scopes the implementation work). |
| 2026-11-29 | Prod gets its own cluster, namespace, registry, PVCs and data | The user ruled "separate and isolated cluster and pvc". Sharing the dev/staging venue would repeat the data-loss hazard the user called out for TKT-420 and would not mirror prod isolation. | Reusing the dev cluster (rejected: user ruling + shared-data risk); a second cluster sharing dev PVCs (rejected: not isolated). |
| 2026-11-29 | Two replicas for stateless apps; stateful components explicitly out of the blanket rule | "2 replica per pod" applies cleanly to the five app Deployments; applying it to Postgres/OpenBao/Temporal/Valkey/NATS/SeaweedFS without an HA design would be unsafe and contradicts the single-tenant sizing doc. | `replicas: 2` everywhere (rejected: stateful HA is a separate design); leaving replica counts unstated (rejected: the user asked for them explicitly). |
| 2026-11-29 | Priority P5 (venue enablement, no product behavior change) | The guide defines production venue enablement and changes no runtime behavior. P8 would imply a purely speculative reference doc, but this guide is the prerequisite for concrete prod work the user intends to pursue. | P8 (rejected: the guide is actionable target-state work, not idle reference); P1 (rejected: no live-path defect at HEAD). |
| 2026-11-29 | **User additions (by addition):** the guide must also list the manifests/overlays needed for deployment and the configs/env vars that must be set, and recommend DNS/LB/proxy steps for tenant subdomain resolution | The user asked for these after the guide was dispatched. They are the implementation-facing half of a target-state guide: without an artifact worklist, a config matrix, and a networking contract, the doc could not scope the prod build work. All three stay target-state and source-cited; no concrete hostnames, IPs, certs, or values are invented. | Leaving the guide as topology-only (rejected: user explicitly asked for the actionable lists); inventing prod values/manifests (rejected: no prod overlay exists at HEAD — would fabricate contract decisions). |
| 2026-11-29 | **User's nine prod conditions (by addition), with correction: condition 9 is multi-NODE VM-based nodes, not multi-cluster.** The guide must cover tenant subdomain resolution, standard ingress config, Envoy mTLS, LAN/internet-reachable ingress with a non-localhost hostname, blue/green, GitOps (ArgoCD), in-cluster CI/CD (Job + CronJob, no new CI platform), and multi-node VM-based worker nodes. | Each condition maps to a documented target or an honestly recorded gap: ArgoCD is recommended in `tech-stacks.md:149` with a cleared license row (`license-policy.md:175`); in-cluster CI is the user-chosen `Job` + `CronJob` shape from TKT-199 (no new CI system); Envoy has NO in-tree mesh (`TKT-292c:48`) so it is a target adoption requiring a license-first check; VM nodes use Packer (`tech-stacks.md:152`, no image builds yet). The user corrected "multi-cluster" to "multi-node" — the prod cluster stays a single isolated cluster with 3+ (5+ recommended) VM nodes, not several clusters. | Multiple prod clusters (rejected: user correction; would also complicate the isolation/PVC model); adopting Tekton/Jenkins/etc. (rejected: TKT-199 explicitly rules them out); claiming Envoy is already deployed (rejected: zero in-tree hits — would fabricate current state). |
| 2026-11-29 | Independent review graded the first guide A− on ONE invalid source anchor (`docs/sessions/2026-11-28.md:768`, a file of 542 lines; the token is at `2026-11-27.md:768`), appearing in the env matrix and N24; fix dispatched, re-review pending. | R1 requires every material claim to map to a real `file:line`. A broken citation is a review blocker even when the `verify` tag is honest. The fix changes only the two anchor strings; no contract decision changes. Ticket stays `in-progress` (R6). | Downgrading for honestly `verify`-tagged gaps (rejected: those are disclosed, not defects); filing an A/A+ Audit row before the fix lands (rejected: floor not met). |
| 2026-11-29 | **Final user ruling on topology: keep ONE isolated prod cluster with multiple VM nodes as the baseline (C9); record multi-cluster on VMs as a `verify`-tagged future option (C9b), not the baseline.** | The user was unsure between multi-node and multi-cluster and asked for a recommendation. Multi-node satisfies the earlier "separate isolated cluster + PVC" and HA requirements with far less operational surface; all supporting mechanisms at HEAD (blue/green, in-cluster CI, ArgoCD recommendations) are single-cluster. Multi-cluster earns its place only for hard tenant/regional isolation, blast-radius containment, or DR with an independent control plane — recorded as a phase-2 option with its build list, without changing the baseline. | Making multi-cluster the baseline (rejected: contradicts the single isolated cluster ruling and would multiply control planes, PVC/data sets, DNS/LB routing and GitOps/CI footprint); omitting it entirely (rejected: user wanted the possibility recorded). |
| 2026-11-29 | Independent re-review of the corrected guide graded **A** (A floor met); ticket stays `in-progress`. | All AC1–AC11 green, citation fixed, C9/C9b wording correct, no invented values, status hold honored. Grade A satisfies the review floor; the user's prod-ready ruling — not the review — remains the condition for `done` (R6). | Filing a close verdict (rejected: R6 hold; no prod-ready ruling); leaving the A− verdict as final (rejected: the blocking defect was fixed and re-reviewed). |

## Acceptance criteria

- [ ] **AC1 — Guide exists (R1).** `docs/prod-deployment.md` exists and is non-empty. Pass bar: `test -s docs/prod-deployment.md` → exit 0.
- [ ] **AC2 — Target-state disclaimer (R4).** The guide states it is target state / not deployable at HEAD and names the missing prod overlay and `replicas: 1` baseline. Pass bar: `grep -Fc 'target state'`, `grep -Fc 'overlays/prod'`, `grep -Fc 'replicas: 1'` each ≥ 1.
- [ ] **AC3 — Blue/green + replicas documented (R1).** The guide contains `blue/green` (or `blue-green`) and `replicas: 2`. Pass bar: `grep -Eic 'blue.?green'` ≥ 1 and `grep -Fc 'replicas: 2'` ≥ 1.
- [ ] **AC4 — Isolation documented (R5).** The guide states a separate cluster, PVCs and data, and that dev data is never shared/destroyed. Pass bar: devops-lead review confirms with evidence.
- [ ] **AC5 — No secrets (R3).** No token/key/password/.env value. Pass bar: `grep -nE 'OPENBAO_TOKEN=[^<[:space:]]|postgres-password|base64 -d' docs/prod-deployment.md` → exit 1.
- [ ] **AC6 — Source notes present (R1).** Material claims map to `file:line` or linked docs. Pass bar: devops-lead spot-checks ≥ 6 anchors.
- [ ] **AC7 — Docs-only slice (R7).** The slice commit touches only `docs/prod-deployment.md`. Pass bar: commit pathspec review by Supervisor.
- [ ] **AC8 — Independent review passed (R1, R4).** devops-lead filed an `## Audit` row with `grade A` or `A+` and per-criterion evidence; doc-integrity gate exits 0. Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0.
- [ ] **AC9 — Status hold honored (R6).** After AC1–AC8 are green the ticket header still reads `in-progress`; no close verdict filed. Pass bar: `grep -Fq -- '- **Status:** in-progress' docs/tickets/TKT-421-prod-deployment-guide.md` → exit 0.
- [ ] **AC10 — Implementation worklist present (R1, R4).** The guide lists the manifests/overlays to build and the config/env-var matrix. Pass bar: `grep -Fc 'overlays/prod'` ≥ 1, `grep -Fc 'data-prod'` ≥ 1, `grep -Fc 'OPENBAO_ADDR'` ≥ 1, and devops-lead confirms the matrix is sourced with dev-only values flagged.
- [ ] **AC11 — Tenant subdomain networking present (R1, R5).** The guide covers wildcard DNS, wildcard TLS Secret, ingress/LB host routing preserving `Host`/`X-Forwarded-*`, fail-closed unknown-subdomain behavior, and blue/green cutover at that layer. Pass bar: `grep -Fc 'DNS'` ≥ 1, `grep -Fc 'load balancer'` ≥ 1, `grep -Fc 'subdomain'` ≥ 1, and devops-lead spot-checks the subdomain ticket links.

## Verification

Executed read-only (no cluster/service command, no sudo) by the implementing lane and re-run by the independent reviewer:

```
test -s docs/prod-deployment.md                          → exit 0 (332+ lines)
grep -Fc 'target state' / 'overlays/prod' / 'replicas: 1'  → 4 / 4 / 5
grep -Eic 'blue.?green' → 12 ; grep -Fc 'replicas: 2' → 7
grep -Fc 'overlays/prod' / 'data-prod' / 'OPENBAO_ADDR'   → 4 / 2 / 5
grep -Fc 'DNS' / 'load balancer' / 'subdomain' / 'X-Forwarded' → 15 / 3 / 16 / 3
grep -nE 'OPENBAO_TOKEN=[^<[:space:]]|postgres-password|base64 -d' docs/prod-deployment.md → exit 1 (no secrets)
grep -n '2026-11-28.md:768' docs/prod-deployment.md      → exit 1 (broken anchor fixed)
grep -n '2026-11-27.md:768' docs/prod-deployment.md      → 2 (env matrix + N24, verify tag retained)
grep -ic 'multi-cluster' docs/prod-deployment.md         → 3, all in C9b future-option context; C9 baseline "not multiple clusters" unchanged
grep -n 'C9b' / 'kustomization-managed'                  → present
node scripts/gate-doc-integrity.mjs --quiet              → exit 0; REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1
33/33 relative links resolve; all #L bounds in range
```

Source-anchor spot-checks: N2 (`base/*.yaml:10` replicas:1), N15 (`overlays/staging/kustomization.yaml:18-25`), N4 (`single-tenant-deployment.md` §6.4 blue-green), N24 (corrected session anchor), N25 (TKT-047/048), N28–N30 (gateway subdomain/tenant-context middleware, `tenancy-data.md`), N33–N42 (TKT-291, signal Ingress, TKT-292c/ADR-041 Envoy, ArgoCD/license, TKT-199 CI, Packer/license, absence census, C8 nit, C9b option). All resolved at HEAD.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-29 | devops-doc | Docs slices: `842439787cbb751a08773c5422e4fb6c365d700c`, `caaab2869422461e193f104f4b44da8642ce7af5`, `18bc3941486e5d38a11e2ff0386a86a1cc548395`, `a3aa158d386355731c5c8f0082662b52700a86c0`, `31946bb1425d48b1f20657cd8fbbc0adb991b3e5` | All doc-only, each `Refs: TKT-421`; guide clean at HEAD. |
| 2026-11-29 | devops-lead | **Code review (QA stage) — grade A** | First pass A− on one invalid session anchor; fixed and re-reviewed **A** with A–G findings. Quality A, Pragmatic A, Secure A, Production-grade A (target-state honesty, isolation, replicas, blue/green, nine conditions), Testability A, Scope A, Hygiene A. C9 multi-node baseline and C9b future option correctly distinguished; no invented values; status hold honored. AC1–AC11 all pass on the corrected guide. |
| 2026-11-29 | supervisor | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | Exit 0; `REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`; no REGRESSION names TKT-421; gate wrote nothing under `docs/`. |
| 2026-11-29 | supervisor | Status ruling | `in-progress` retained per R6 / AC9; **no close verdict filed, no `done` flip** — the ticket closes only on the user's prod-ready ruling. |

## Files touched (TKT-421)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-421-prod-deployment-guide.md` | 2026-11-29 | this bookkeeping commit |
| `docs/prod-deployment.md` | 2026-11-29 | 84243978, caaab286, 18bc3941, a3aa158d, 31946bb |
| `docs/tickets/README.md` (index row) | 2026-11-29 | 84243978-era index addition; status remains `in-progress` |
| `docs/sessions/2026-11-29.md` | 2026-11-29 | 85e9199a (TKT-420 section earlier swept into 986428396 by a concurrent lane) |

## Risks / open questions

- "Prod-ready" is not yet defined beyond the user's hold; the close condition is an explicit user ruling, not a mechanical gate. The guide's gap table is the input to that decision.
- No prod cluster, overlay, PVC set or registry exists at HEAD; implementing the target state requires new DevOps tickets. This guide intentionally does not invent their commands.
- Stateful HA (Postgres/Percona, OpenBao, Temporal, Valkey/NATS, SeaweedFS) is named as a required separate design, not solved here.
- Concurrent lanes have extensive uncommitted work in the shared tree; only the paths in `## Files touched` are staged by this ticket's slices.
