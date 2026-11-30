<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Agent scratch venue guide (one-shot live proofs)

- **Type:** docs
- **Priority:** P5
- **Tags:** devops, dx, docs
- **Status:** in-progress
- **Responsible agent:** devops-doc
- **Agents (lifecycle):** supervisor (author/cutter); devops-doc (implementer, pending); devops-lead (QA/reviewer, pending); supervisor (closer, deferred until user rules the venue ready)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`

## Goal

A contributor/agent-facing guide exists that specifies a **two-venue model** and the concrete configuration and user-run spin-up procedure for the scratch venue: the **durable k3d cluster** stays up for the user's manual runs and smoke tests, while a **disposable single-node k3s VM** gives agents an isolated venue for one-shot live proofs where env vars may be overridden and services restarted freely. The guide is target-state (`verify`): it does not provision anything and grants no agent permission to run cluster commands.

## Requirements

- **R1 — Source-cited.** Every material claim maps to a `file:line` or linked doc at HEAD; no invented cluster names, IPs, ports, tokens, or provider license statuses. Supersedes: none.
- **R2 — No live execution by agents.** Read-only research; no `kubectl`, `k3d`, `k3s`, `tilt`, `docker`, `helm`, `sudo`, port-forward, or service/provisioning command. Commands in the guide are explicitly **user-run**. Supersedes: none.
- **R3 — Authorization boundary.** The guide MUST state hard rule 5 (no agent may start/stop services or provision infrastructure without an explicit, per-action user instruction) and that a scratch venue defines *where* agents work, not autonomous access. Supersedes: none.
- **R4 — Durable/scratch isolation.** Scratch MUST be a separate cluster/context with its own PVC set, registry and ports; never share dev/staging/prod data; never point at the durable cluster or 5432. Return-to-dev and the durable user workflow must be unaffected by scratch runs. Supersedes: none.
- **R5 — Meaningful DB venue.** Isolation/RLS proofs MUST use a `NOSUPERUSER NOBYPASSRLS` venue equivalent to `pgtest` (15432), never the durable `csprng` bootstrap superuser role (TKT-196 is `open`; `pgtest/role-init.sql:48` records that superusers bypass RLS). Supersedes: none.
- **R6 — Evidence contract.** Scratch proofs follow TKT-419: one-shot run, preflight-verified IDs, committed evidence under `screenshots/evidence/<ticket-ID>/`, manifest and evidence index; the venue itself is disposable and no state is kept. Supersedes: none.
- **R7 — Config + spin-up included.** The guide MUST include a concrete configuration template (placeholders only) and user-run spin-up/reset/teardown steps for the scratch VM venue, plus the env-override mechanism that makes restarts safe there. Supersedes: none.
- **R8 — License-first.** Hypervisor, providers and any new tool carry license-first gates; no cleared status asserted without a registry row and primary-source verification. Supersedes: none.
- **R9 — Docs-only.** No manifests, scripts, cluster changes, or config files created by this ticket. Supersedes: none.

## Background / context

The user ruled the two venues have different jobs:
- **Durable (k3d-csprng)**: their manual runs and smoke tests; the app stays up while agents work. Its PVCs in `kustomize/data` survive `tilt down`; only `--recreate`/PVC deletion destroys data (TKT-420, `docs/local-k8s-setup-and-deploy.md`).
- **Scratch (single k3s VM)**: agents run one-shot live proofs; env vars can be overridden (`CSPRNG_PII_READ_SWITCH`, DEBUG posture, `CSPRNG_RLS_*`, OTLP endpoint, router/test flags) and services restarted without disrupting the user's session.

This mirrors the existing `pgtest` (ephemeral RLS venue, emptyDir, 15432, `csprngtest_app NOSUPERUSER NOBYPASSRLS`, pod recreate = clean venue) vs durable `postgres` (PVC, 5432) split — at cluster granularity. `pgtest/pgtest.yaml:1-20` records why the durable cluster is unsuitable for isolation tests: reachable only as a superuser and ledger drift; TKT-196 shows the bootstrap role cannot be demoted and the `NOSUPERUSER` app role swap is not complete.

The user rejected a two-VM host-control + scratch/durable split for this purpose: no HA is needed for proofs, so one disposable k3s VM suffices. They also rejected using k3d as scratch — k3d is the durable venue.

No existing ticket covers this: TKT-418 and TKT-419 cover live proof *findings/evidence*, TKT-316p covers one tenant-admin proof on pgtest only, TKT-267 covers per-suite venue isolation. This ticket owns the venue guide.

## Scope

- In scope:
  - One new guide at `docs/agent-scratch-venue.md`.
  - Two-venue model diagram/table: durable k3d (user) vs scratch k3s VM (agents), lifecycle and isolation boundaries.
  - Scratch VM configuration template: unique cluster/context/namespace names, host port plan non-colliding with k3d's 80/443, VM sizing (2 vCPU / 8 GiB), local disk/PVC set, registry/mirror config, non-superuser DB venue.
  - Config→CLI spin-up: Packer golden image → OpenTofu `.tf` + libvirt provider → cloud-init k3s install/join → kubeconfig export → Kustomize/ArgoCD add-ons. Hypervisor-neutral requirements with KVM/QEMU via libvirt as the Linux-host recommendation; license gates tagged `verify`.
  - Env-override mechanism: how a proof changes env vars and restarts only scratch workloads (e.g. a scratch Kustomize overlay / `kubectl set env`), with fail-closed rules (no durable data, no 5432, no production-shaped flags silently serving data).
  - Reset/teardown and evidence handoff per TKT-419.
  - Explicit "agents may not run these commands without your instruction" callout.
- Out of scope / non-goals:
  - Creating any venue, VM, cluster, manifest, script, or starting services (R2, R9).
  - Changing the durable k3d cluster, `setup-local.sh`, `Tiltfile`, or the staging overlay (TKT-420/TKT-386 own those).
  - Production deployment (TKT-421 owns that guide).
  - Autonomously granting agents access; this guide only documents a venue model.

## Implementation details

- Guide path: `docs/agent-scratch-venue.md` (flat `docs/` root, matching `developer-setup.md`, `local-k8s-setup-and-deploy.md`, `prod-deployment.md`).
- Opening must state target-state/`verify` and the hard rule 5 authorization boundary (R3) before any command.
- Config template must use placeholders only: `<scratch-cluster>`, `<scratch-context>`, `<scratch-namespace>`, `<scratch-vm-ip>`, `<scratch-registry-ip>`, `<scratch-db-url>`, `<ticket-ID>` — never real values or committed credentials.
- Spin-up steps are **user-run**: Packer template → `packer build`; OpenTofu `.tf` with libvirt provider → `tofu init && tofu apply`; cloud-init installs k3s (single node, server+agent) and sets hostname/static IP; kubeconfig exported to a separate context; Kustomize/ArgoCD installs ingress/registry/DB venue. Cite the license-cleared tools from `license-policy.md` (Packer cleared-with-note :177, OpenTofu cleared :179, ArgoCD cleared :175) and gate the libvirt provider as unregistered/`verify`.
- DB venue: provision a disposable non-superuser role equivalent to `csprngtest_app` (`NOSUPERUSER NOBYPASSRLS`) in the scratch cluster; point isolation suites there; forbid 5432/durable fallbacks. Cite `pgtest/role-init.sql:24-48`, `pgtest/pgtest.yaml:1-20`, house-rules venue table.
- Env override example must be sourced from real env names in `apps/*/env.example` / `scripts/dev.sh` / prod-hardening docs and shown as scratch-scoped only, with a restart step for the affected scratch workload.
- Evidence: link TKT-419 and the `screenshots/evidence/<ticket-ID>/` convention; no binary artifacts beyond that path's narrow ruling.
- Boundary: this ticket consumes existing docs/manifests as read-only interfaces; the implementation half is the guide file only. Any future automation is a separate ticket (R9).

## Plan

1. Research slice (read-only, devops-doc): read the durable/staging guide, `pgtest` manifests/role SQL, house-rules venue rules, TKT-418/419 evidence protocol, license registry, and the prod guide's VM/bootstrap sections for reusable source anchors. No live commands (R2).
2. Write slice (devops-doc): create `docs/agent-scratch-venue.md` with the two-venue model, config template, user-run spin-up/reset/teardown, env-override mechanism, DB venue, evidence handoff, and authorization callout. Commit atomically with a `Refs: TKT-422` footer (R1, R3–R8).
3. Independent review (devops-lead): grade on the seven criteria with `A` floor; file the verdict in `## Audit`.
4. QA gate (supervisor + devops-lead): mechanical AC bars and the read-only doc-integrity gate; record results in `## Audit`.
5. Status ruling (deferred): the ticket stays `in-progress` until the user rules the scratch venue ready; only then may a lead file the close verdict and flip `Status → done` with commit SHAs.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Cut TKT-422 as a new docs ticket (next free number after TKT-421) | The user asked for a guide with the scratch-venue configuration and spin-up; no existing ticket owns this venue. | Extending TKT-419 (rejected: evidence protocol, not venue); extending TKT-420 (rejected: that documents the durable/staging venue, closed). |
| 2026-11-29 | **Status stays `in-progress` until the user rules the venue ready** | The venue is target-state; a complete guide does not mean the scratch VM has been provisioned or authorized. | Closing on doc completion (rejected: would imply a live, authorized venue). |
| 2026-11-29 | Durable k3d = user manual runs/smoke tests; scratch single k3s VM = agent one-shot proofs | User ruling; the durable app must stay usable while agents overwrite env and restart services. Agents need a place where config changes are free. | k3d for scratch (rejected: user said it is durable); reusing the durable cluster for agent proofs (rejected: disrupts user and risks shared data). |
| 2026-11-29 | One disposable VM, not host-control + scratch/durable VMs | User said HA is not a priority; proofs need isolation and disposability, not failover. | Two-VM split (rejected: overbuilt for one-shot proofs); multi-node (rejected: same). |
| 2026-11-29 | pgtest-at-cluster-granularity model with `NOSUPERUSER NOBYPASSRLS` DB venue | Durable `csprng` is the OID-10 bootstrap superuser (cannot be demoted; TKT-196 open); RLS proofs there are false-green. `pgtest` is the sanctioned disposable venue. | Durable postgres/5432 (rejected: superuser bypasses RLS; house rules forbid fallback). |
| 2026-11-29 | Target-only, no live commands by agents, license-first tool choices | Hard rule 5 forbids agent-run services without explicit instruction; unregistered providers/hypervisors need license review. | Autonomous agent provisioning (rejected: hard rule 5); asserting provider licenses (rejected: no primary-source verification). |
| 2026-11-29 | Priority P5 (venue enablement, no product behavior change) | The guide defines a scratch venue and proof workflow; no runtime behavior changes. | P8 (rejected: actionable enablement, not speculative reference). |

## Acceptance criteria

- [x] **AC1 — Guide exists (R1).** `docs/agent-scratch-venue.md` exists and is non-empty. Pass bar: `test -s docs/agent-scratch-venue.md` → exit 0.
- [x] **AC2 — Authorization boundary present (R3).** Guide states hard rule 5 and that commands are user-run only. Pass bar: `grep -Fc 'hard rule 5'` = 3, `grep -Fc 'user-run'` = 6.
- [x] **AC3 — Two-venue model present (R4).** Guide distinguishes durable k3d (user smoke tests) from scratch k3s VM (agent proofs) with separate data/ports/context. Pass bar: `durable`=19, `scratch`=68, `pgtest`=13.
- [x] **AC4 — Configuration included (R7).** Placeholder config template with cluster/context/namespace/IP/registry/DB names. Pass bar: `<scratch-cluster>`=3, `<scratch-db-url>`=4.
- [x] **AC5 — Spin-up/reset/teardown included (R7).** Guide contains Packer → OpenTofu/libvirt → cloud-init → kubeconfig → Kustomize/ArgoCD spin-up and explicit reset/teardown. Pass bar: `tofu apply`=2, `packer build`=1, `teardown`=5.
- [x] **AC6 — DB venue correct (R5).** Guide requires `NOSUPERUSER NOBYPASSRLS` scratch DB and forbids 5432 fallback. Pass bar: `NOSUPERUSER NOBYPASSRLS`=5, `5432`=11; framing confirmed against `pgtest/role-init.sql:24-48` and `house-rules.md:137`.
- [x] **AC7 — Evidence contract linked (R6).** Guide links TKT-419 and `screenshots/evidence/<ticket-ID>/`. Pass bar: `screenshots/evidence/`=5; WebM contract current per TKT-419 R8.
- [x] **AC8 — No secrets, docs-only (R9).** Secret grep → exit 1; slice commits touch only the guide path. Pass bar: secret grep exit 1; commit pathspec review (`6e3bca0`, `677aabe`).
- [x] **AC9 — Independent review (R1).** devops-lead filed an `## Audit` row with `grade A` and per-criterion evidence; doc-integrity gate exits 0. Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0.
- [x] **AC10 — Status hold (deferred close).** After AC1–AC9 green, ticket header still reads `in-progress`. Pass bar: status header confirmed `in-progress`; no close row filed.

## Verification

Executed read-only by the implementing lane and re-run by the independent reviewer:

```
test -s docs/agent-scratch-venue.md                     → exit 0 (333 lines)
grep -Fc: hard rule 5=3, user-run=6, durable=19, scratch=68, pgtest=13
grep -Fc: <scratch-cluster>=3, <scratch-db-url>=4, tofu apply=2, packer build=1, teardown=5
grep -Fc: NOSUPERUSER NOBYPASSRLS=5, 5432=11, screenshots/evidence/=5
secret grep (OPENBAO_TOKEN=…|postgres-password|base64 -d) → exit 1
155 markdown links, 0 broken; British-spelling scan → no matches
node scripts/gate-doc-integrity.mjs --quiet             → exit 0; REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1
```

Source anchors verified at HEAD: `pgtest/pgtest.yaml:1-20,120-125`, `pgtest/role-init.sql:24-48`, `house-rules.md:129-141,181,185`, `TKT-196:5,72-87,368`, `TKT-419:16,26-31,56-75`, `license-policy.md:175-181,187`, `prod-deployment.md:72-103,159,348`, `setup-local.sh:40-49,183-184,209,231-232`, `namespace.yaml:4`, `tech-stacks.md:149-154`, `prod-hardening-full-stack.md:116-128`, `apps/core/env.example:7-56`. Two line anchors corrected by `677aabe` (`setup-local.sh:209`, `namespace.yaml:4`).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-29 | devops-doc | Docs slice: `6e3bca04621d166f847085b87a40b91eb7c0420a` and anchor fix `677aabe09b28390ddfbc9fd9587fca54dff27bd1` | One doc path each, `Refs: TKT-422`; guide clean at HEAD. |
| 2026-11-29 | devops-lead | **Code review (QA stage) — grade A** | Preconditions pass (clean path, own footer, checks run). A Quality (333 lines; 155 links, 0 broken), B Pragmatic (single doc, no code/manifest), C Secure (secret grep exit 1; hard rule 5 before commands; fail-closed rules), D Production-grade (target-state with two operational modes documented; N/A by R2/R9 with reasoning), E Testability (all AC bars re-run; 12+ anchors), F Scope (R1–R9 delivered, status hold honored), G Hygiene (US English, links, gate PASS). Two non-blocking line-anchor imprecisions fixed by `677aabe`. |
| 2026-11-29 | supervisor | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | Exit 0; `REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`; no REGRESSION names TKT-422. |
| 2026-11-29 | supervisor | Status ruling | `in-progress` retained per R9; **no close verdict filed, no `done` flip** — the ticket closes only on the user's "venue ready" ruling. |

## Files touched (TKT-422)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-422-agent-scratch-venue.md` | 2026-11-29 | this bookkeeping commit |
| `docs/agent-scratch-venue.md` | 2026-11-29 | 6e3bca0, 677aabe |
| `docs/tickets/README.md` (index row) | 2026-11-29 | this bookkeeping commit |
| `docs/sessions/2026-11-29.md` | 2026-11-29 | this bookkeeping commit |

## Risks / open questions

- The scratch VM is target-only; no venue exists at HEAD and no agent may provision one without explicit user authorization (hard rule 5).
- Hypervisor/provider licensing is unverified; adoption needs primary-source checks and registry rows.
- Capacity: the durable k3d node and one scratch VM must coexist on the same 8C/16T/32 GiB desktop; heavy proofs and browser smoke tests should not run simultaneously (`verify`).
- "Venue ready" is the user's ruling, not a mechanical gate; the guide's config template is the input to that decision.
