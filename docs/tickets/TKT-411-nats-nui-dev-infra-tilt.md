<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-411 — Add nats-nui (NUI) to dev infra and Tilt

- **Type:** feature
- **Priority:** P3
- **Tags:** devops, backend, security
- **Status:** draft
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** project-manager (author/cutter); devops-deploy (implementer, pending); devops-qa (testing + doc-integrity gate, pending); devops-lead (QA/code review and closer, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`

## Goal

A developer running the existing Tilt dev loop gets a self-hosted NATS/JetStream management GUI (NUI) alongside the existing `nats` workload: a static Kustomize manifest under `infrastructure/kustomize/infra/nats/` declares the NUI Deployment and Service at the digest-pinned `ghcr.io/nats-nui/nui` image, the infra kustomization registers that manifest, and one declarative `k8s_resource` stanza in the `Tiltfile` exposes `31311` beside `nats`. NUI's state directory is an `emptyDir` (so `tilt down` leaves no stale PVC), and its NATS connection is supplied as a file-mounted CLI-context JSON plus the existing `nats-tls` Secret CA — never as an unsupported environment variable. No Helm chart, no application code, no schema/migration, no credential, and no live service start is added by this ticket; all proof bars are hermetic file/grep/gate checks.

## Requirements

- **R1 — NUI is declared as a static Kustomize resource in the existing Helm-free infra set, and that declaration is registered.** The deliverable is a non-empty static manifest under `infrastructure/kustomize/infra/nats/` carrying a `kind: Deployment` and a `kind: Service` named `nui`, and exactly one new resource entry in `infrastructure/kustomize/infra/kustomization.yaml` pointing at that manifest. No Helm chart, `helm` invocation, or templating step is introduced; the [TKT-038](../tickets/TKT-038-helmfree-dev-infra.md) static-manifest posture stays intact. Supersedes: none.
- **R2 — Tilt gains exactly one declarative NUI registration beside the existing NATS resource.** A `k8s_resource(workload='nui', ...)` stanza carries `port_forwards=['31311']` and `resource_deps=['nats']`; no other Tilt resource, build, overlay, or port-forward line is changed. Supersedes: none.
- **R3 — The dev NUI posture is hermetic and fail-closed.** The NUI Service exposes port `31311`, the workload carries a `GET /health` probe, `/db` is backed by an `emptyDir` (never a `persistentVolumeClaim` or `claimName` in the Tilt-managed manifest), the workload runs as uid `1001`, the NATS connection comes from a file-mounted CLI-context JSON whose URL is `nats://nats.csprng.svc.cluster.local:4222` with `ca` at `/nats-ca/ca.crt`, and the CA is mounted from the existing `nats-tls` Secret. No NATS URL environment variable is assumed — the binary exposes no such setting. Supersedes: none.
- **R4 — The image is pinned by digest and the license classification is consumed, not re-cut.** The manifest image reference contains the exact digest `sha256:879b64b2f2fa4c3298681ed0bebfbcfd80cae281ff787a10c404bbd62160d18a` and contains no `latest`-only tag reference. The GREEN/Unlicense classification is read from the already-landed [license registry row 165](../architecture/license-policy.md#L165) and [changelog entry 206](../architecture/license-policy.md#L206); those two lines are not edited by this ticket, and no waiver is needed. Supersedes: none.
- **R5 — Verification is declarative and service-free.** The Tilt registration contains no `cmd=`, `local_resource`, or other startup hook, and no acceptance criterion in this ticket requires a running cluster, port-forward, container, or service start. The read-only documentation-integrity gate is a close bar. Supersedes: none.

## Background / context

The user's explicit ruling was "add nats-nui to infra and Tilt". License-first research and classification landed before the cut; this ticket is the implementation carrier that was missing. All facts below were pinned from primary sources at cut time (2026-11-27) and are recorded so the implementer needs no contract decisions.

- **Local state (read-only, verified at cut):** [nats.yaml](../../infrastructure/kustomize/infra/nats/nats.yaml) declares the NATS ServiceAccount, `nats-config` ConfigMap (client `4222`, monitoring `8222`, `tls { verify: false }`), Deployment with the `nats-tls` Secret mounted at `/tls`, and the `nats` Service (DNS `nats.csprng.svc.cluster.local`). [kustomization.yaml](../../infrastructure/kustomize/infra/kustomization.yaml) registers `nats/nats.yaml` at line 21. [Tiltfile:58-62](../../Tiltfile#L58) warns that Tilt deletes everything it applies on `tilt down` and that all PVCs live in `infrastructure/kustomize/data/` outside Tilt; [Tiltfile:190-194](../../Tiltfile#L190) holds the existing `nats` resource stanza.
- **Image and digest:** user reference `ghcr.io/nats-nui/nui:latest`. A live OCI registry probe on 2026-11-27 returned `docker-content-digest: sha256:879b64b2f2fa4c3298681ed0bebfbcfd80cae281ff787a10c404bbd62160d18a` for **both** `latest` and `0.10.0`, content type `application/vnd.oci.image.index.v1+json` (linux/amd64 + linux/arm64). Because `latest` is mutable, the manifest pins the digest. Sources: [GHCR manifest endpoint](https://ghcr.io/v2/nats-nui/nui/manifests/latest), [image repository](https://github.com/nats-nui/nui/pkgs/container/nui).
- **License:** Unlicense public-domain dedication, classified **GREEN by analogy to MIT** by research-lead with no waiver; registry row and changelog are already landed under commit `ef1c7de046561d463c9d724765708151b30beafb` (`Refs: TKT-411`). Primary sources: [upstream LICENSE](https://raw.githubusercontent.com/nats-nui/nui/main/LICENSE), [GitHub API license field](https://api.github.com/repos/nats-nui/nui), [GitHub repository](https://github.com/nats-nui/nui). Recorded in the [2026-11-27 session, research-lead classification](../sessions/2026-11-27.md).
- **Runtime (primary sources read at cut):** [Dockerfile](https://raw.githubusercontent.com/nats-nui/nui/main/Dockerfile) exposes `31311/tcp`, creates uid/gid `1001` (`nui`), and sets `/entrypoint.sh`; [entrypoint.sh](https://raw.githubusercontent.com/nats-nui/nui/main/docker/entrypoint.sh) forces `ARGS="--db-path=/db --proto-schemas-path=/protoschemas/default --cddl-schemas-path=/cddlschemas/default ${@}"` and execs `/cmd/nui-web` directly under uid `1001`. `GET /health` returning `200` is part of the verified research record. There is **no environment variable for the NATS URL**: a connection is a row in `/db` created in the UI, or auto-imported from NATS CLI context JSON files via `--nats-cli-contexts=<dir>`.
- **Context shape:** [clicontext.go](https://raw.githubusercontent.com/nats-nui/nui/main/pkg/clicontext/clicontext.go) defines the CLI context fields (`url`, `ca`, `cert`, `key`, `token`, …) and the importer reads every `*.json` in the supplied directory; the [CLI-import doc](https://raw.githubusercontent.com/nats-nui/nui/main/frontend/docs/entities/connection/def/nats-cli-import.md) confirms the import shape. The research note cites a "nats-nui k8s README" that is **not resolvable at current `main`** (verified against the upstream tree API at cut); the concrete shape pinned here is `{"url":"nats://nats.csprng.svc.cluster.local:4222","ca":"/nats-ca/ca.crt"}`, sourced from the research record plus the resolvable files above, and the import behavior is tagged `verify` in `## Risks / open questions`.
- **TLS gotcha:** the NATS ConfigMap sets `verify: false`, but NUI's Go client still verifies the server certificate; a CA-only context import may not enable TLS because the upstream importer sets `Enabled=(cert&&key)` (`verify`). The plan mounts the `nats-tls` Secret CA (and cert/key where required) and leaves UI-side TLS configuration as the fallback. Cert SAN coverage for `nats.csprng.svc.cluster.local` is `verify`.

## Scope

- In scope:
  - One new static manifest under `infrastructure/kustomize/infra/nats/` declaring the NUI ServiceAccount/Deployment/Service (names `nui`), digest-pinned image, `31311` Service port, `/health` probes, uid `1001`, `emptyDir` for `/db`, CLI-context Secret/ConfigMap mount, and `nats-tls` CA mount.
  - One added resource line in `infrastructure/kustomize/infra/kustomization.yaml` registering the new manifest.
  - One added `k8s_resource` stanza in the `Tiltfile` for workload `nui`, with `port_forwards=['31311']` and `resource_deps=['nats']`.
  - This ticket's Decision log, index row, and session section.
- Out of scope / non-goals:
  - Application code, Go/Rust/TS/.NET changes, protobuf contracts, schema, Bun models, SQL migrations, RLS policy, and any change to `docs/architecture/license-policy.md` (the registry row/changelog already landed and are read-only consumed here).
  - Helm charts, `helm` invocations, upstream forks or patches, image rebuilds, and digest re-pins.
  - PVCs, changes under `infrastructure/kustomize/data/`, or any change to the existing `nats` ConfigMap, Deployment, Service, or TLS Secret.
  - Starting or stopping services: no `tilt up`, `kubectl apply`, port-forward, pod exec, container run, or UI login is authorized by this ticket's bars (house rule 5). A live visual/TLS proof requires a separate explicit user instruction.
  - NATS subject-level authorization, JetStream configuration, credential issuance, and production rollout.
- Interface boundaries for consumed interfaces (which half is whose):
  - NATS Service DNS `nats.csprng.svc.cluster.local:4222` from [nats.yaml](../../infrastructure/kustomize/infra/nats/nats.yaml) — **read-only consumed**: this ticket writes only the NUI-side context JSON pointing at that DNS name; the NATS Service, listener, and ConfigMap stay byte-identical.
  - `nats-tls` Secret from [nats.yaml](../../infrastructure/kustomize/infra/nats/nats.yaml) — **read-only consumed**: this ticket adds a mount reference in the NUI pod, does not create, rotate, or edit the Secret or its certificate content.
  - Infra kustomization and overlay composition — **this ticket's half is the one new `nats/nui.yaml` resource line**; overlay/staging composition and the `labels` transformer are untouched.
  - Tilt infra YAML load and the existing `nats` resource — **read-only consumed**: this ticket adds the adjacent `nui` stanza only; the `kustomize(...)` call, `default_registry`, and the `nats` stanza's own port-forward/dependency are unchanged.
  - PVC discipline ([Tiltfile:58-62](../../Tiltfile#L58), [TKT-071](../tickets/TKT-071-tilt-down-data-survival.md)) — **owned by the data/overlay lane**: this ticket adds no PVC and does not touch `infrastructure/kustomize/data/`.
  - License registry/changelog ([license-policy.md](../architecture/license-policy.md)) — **owned by research-lead**: consumed as landed evidence; no byte edited here.
  - Upstream NUI image and CLI-context importer — **read-only consumed**: pinned by digest, unmodified, no fork/patch and no upstream change asserted.

## Interface boundaries (consumed)

| Interface | This ticket's half | Owner's half |
| --------- | ------------------ | ------------ |
| `nats` Service (DNS + port 4222) | NUI context JSON URL only | nats.yaml Service/ConfigMap/Deployment unchanged |
| `nats-tls` Secret | NUI pod mount reference + CA path | Secret creation, rotation, cert content unchanged |
| Infra kustomization | One `nats/nui.yaml` resource line | Overlay composition, namespace, labels transformer |
| Tilt infra resources | One `nui` `k8s_resource` stanza | `kustomize(...)` call, `nats` stanza, app builds |
| PVC/data venue | No PVC in the Tilt-managed manifest | `infrastructure/kustomize/data/` owned by setup-local |
| License registry row + changelog | Read-only evidence | research-lead owns the landed bytes |
| Upstream NUI image + CLI context | Digest pin, mount shape | Upstream binary, entrypoint, importer (unmodified) |

## Implementation details

- **Image pin (pinned):** `image: ghcr.io/nats-nui/nui@sha256:879b64b2f2fa4c3298681ed0bebfbcfd80cae281ff787a10c404bbd62160d18a`. The user's `:latest` reference and tag `0.10.0` carried that same OCI index digest at access 2026-11-27; no `latest`-only ref may land. `imagePullPolicy` is left at the cluster default (`IfNotPresent` matches the sibling NATS manifest); no local build, registry mirror, or image rebuild is in scope.
- **Port and health (pinned):** Service `port: 31311` and matching `targetPort: 31311`; container port `31311`; both liveness and readiness probes use `httpGet.path: /health` on that port. Nothing else listens in the container.
- **State volume (pinned):** `volumes: - name: nui-db; emptyDir: {}` mounted at `/db`; no `persistentVolumeClaim:` or `claimName:` anywhere in the Tilt-managed NUI manifest. `securityContext.runAsUser: 1001` and `fsGroup: 1001` keep the volume writable by the image's `nui` user (entrypoint also chowns `/db` when it can).
- **Entrypoint flags (pinned, read-only consumed):** the upstream entrypoint forces `--db-path=/db --proto-schemas-path=/protoschemas/default --cddl-schemas-path=/cddlschemas/default`; the manifest must not override those paths and must supply `/db`. Any additional CLI argument is named in `## Risks / open questions`, not invented here.
- **NATS connection (pinned):** no `NATS_URL` or equivalent environment variable is set. The connection is a row in `/db` created in the UI or auto-imported from a mounted directory of `*.json` files via `--nats-cli-contexts=<dir>`. The manifest supplies a Secret (or ConfigMap) whose `stringData`/`data` contains exactly one JSON file: `{"url":"nats://nats.csprng.svc.cluster.local:4222","ca":"/nats-ca/ca.crt"}`, mounted read-only at that contexts directory. No token, user, password, or credential file is committed.
- **CA and TLS material (pinned):** the existing `nats-tls` Secret is mounted with its `ca.crt` available at `/nats-ca/ca.crt`; cert/key from the same Secret may additionally be mounted at a read-only path for the `verify` case described below. No new TLS Secret is created and no certificate bytes are written to the repo.
- **Tilt stanza (pinned, beside the `nats` stanza at `Tiltfile:190-194`):** `k8s_resource(workload='nui', port_forwards=['31311'], resource_deps=['nats'])`. Declarative only — no `local_resource`, `cmd=`, or shell hook.
- **Kustomization (pinned):** one new line `- nats/nui.yaml` in the `resources:` list of `infrastructure/kustomize/infra/kustomization.yaml`, adjacent to `- nats/nats.yaml`; no other line in that file changes.
- **Boundary with the license row:** the registry row and changelog are consumed as landed evidence under `Refs: TKT-411`; a digest re-pin or any fork/patch re-opens the re-check-on-adoption rule — record that as a new decision, never as a silent edit to `docs/architecture/license-policy.md`.
- **Shell form for ACs (pinned):** every pass bar is a file read, `grep`, `test`, or read-only gate command with an explicit exit expectation; negative greps carry a `test -s` guard so a missing file cannot pass vacuously. No AC invokes a service, port-forward, pod, container, or live venue.

## Prerequisites

- **No live infrastructure is required for verification.** All acceptance criteria run against repository files and the read-only doc-integrity gate. No cluster, DSN, port, Tilt context, credential, container, or service start is needed or authorized.
- **STOP LINE:** if a bar would require a live venue or a foreign lane's uncommitted file, record that exact path/blocker in `## Risks / open questions` and stop rather than improvising access or staging another lane's work. A manual Tilt/TLS visual proof is a separate user-instructed task, not a gate for this ticket.
- **Not a dispatch authorization:** `Status: draft` and all AC boxes stay unticked at cut. Draft pre-flight, promotion, and implementation dispatch remain later decisions at the user's ruling.

## Plan

1. Cut this ticket from [TEMPLATE.md](TEMPLATE.md) with the pinned image digest, port, probe, emptyDir, context shape, and hermetic AC bars; mirror one row into the tickets index and append the session section. Draft pre-flight is a separate later gate.
2. Implementer (`devops-deploy`): add `infrastructure/kustomize/infra/nats/nui.yaml` with the pinned Deployment/Service/context/Secret references; add the single `- nats/nui.yaml` line to `infrastructure/kustomize/infra/kustomization.yaml`; add the one `nui` `k8s_resource` stanza beside the `nats` stanza in `Tiltfile`. Commit that slice under `Refs: TKT-411` by explicit pathspec.
3. Run every AC below as written and paste outputs into `## Verification`; do not start any service.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. For this docs/infra-only ticket the scoped Go suite is reported as not applicable with the reason recorded, and the hermetic shell/grep bars plus the doc-integrity gate are the evidence.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut a feature ticket for the user's ruling "add nats-nui to infra and Tilt" before any implementation | Ticket-first is binding for new infra tool adoption; the user named both destinations (infra and Tilt), so one scoped lane covers both files without leaving an unowned half. | Editing the manifests directly with no ticket violates ticket-first; a design-only ticket would not carry the implementation bars the user asked for. |
| 2026-11-27 | Use the landed Unlicense GREEN classification with no waiver | Unlicense is a public-domain dedication, strictly more permissive than MIT; research-lead landed the registry row and changelog under this ticket's ref, so no adoption gate remains open. | YELLOW or an ORANGE waiver implies copyleft or a network clause that Unlicense does not have; a new license tier would add noise without changing the disposition; editing the registry row here would duplicate a landed lane's scope. |
| 2026-11-27 | Pin the image by OCI index digest, not by `latest` | A live registry probe returned the same digest for `latest` and `0.10.0`, but `latest` is mutable; a digest pin makes the manifest reproducible and matches the repo's container pinning convention. | `latest`-only would drift on upstream publish; a version tag alone would reintroduce the same mutability; building from source or forking the image would re-open the license re-check and add an unowned build path. |
| 2026-11-27 | Declare NUI as a static Kustomize manifest with one `nats/nui.yaml` resource line | Dev infra is Helm-free by TKT-038; the existing `nats` manifest shows the established static-manifest pattern, and one resource line keeps the blast radius to the infra kustomization. | A Helm chart or `helm template` refresh would reintroduce the tooling TKT-038 removed; a new sub-kustomization would need a second composition change for no benefit. |
| 2026-11-27 | Use an `emptyDir` for `/db` in the Tilt-managed manifest | Tilt deletes everything it applies on `tilt down`, so a PVC in this set would come back empty or leave an orphaned claim; an ephemeral GUI database is the honest dev posture and keeps all ACs hermetic. | A PVC under `infra/` contradicts the Tiltfile warning; a PVC under `infrastructure/kustomize/data/` would survive `tilt down` but needs setup-local provisioning and a live venue, which this ticket's bars deliberately avoid. |
| 2026-11-27 | Supply the NATS connection by file-mounted CLI-context JSON, not an environment variable | The binary has no NATS URL env var; the verified upstream importer reads `*.json` from a directory supplied by `--nats-cli-contexts`, so a file mount is the supported seam and the URL stays a plain cluster-local DNS name. | A `NATS_URL` env assumption invents a setting the binary does not read; committing credentials or CLI creds files into the repo would violate the no-secrets rule and is unnecessary for dev TLS. |
| 2026-11-27 | Mount the `nats-tls` Secret CA and plan cert/key or UI-side TLS configuration, with a `verify` tag | Our NATS config sets `verify: false` but the NUI Go client still verifies the server certificate, and the upstream importer appears to enable TLS only when both cert and key are present; mounting the existing CA (plus cert/key where required) is the smallest fail-closed posture. | Assuming a CA-only context import enables TLS would risk a silently broken connection; generating a new CA would fork the existing dev TLS trust; editing the NATS ConfigMap to disable client verification weakens the shared venue for every other service. |
| 2026-11-27 | Keep the Tilt registration declarative and all bars hermetic; no service start | House rule 5 forbids starting services without a direct user instruction, and a static manifest plus one `k8s_resource` line needs no live venue to verify. | A live Tilt/TLS smoke proof would require cluster, port-forward, and UI login, making the close bar non-hermetic and another lane's venue state a dependency. |

## Acceptance criteria

- [ ] **AC1 — The NUI static manifest exists and is non-empty (R1).** Pass bar: `test -s infrastructure/kustomize/infra/nats/nui.yaml` → exit 0, no output.
- [ ] **AC2 — The manifest declares a Deployment (R1).** Pass bar: `f=infrastructure/kustomize/infra/nats/nui.yaml; test -s "$f" && grep -Eq '^kind: Deployment$' "$f"` → exit 0.
- [ ] **AC3 — The manifest declares a Service (R1).** Pass bar: `f=infrastructure/kustomize/infra/nats/nui.yaml; test -s "$f" && grep -Eq '^kind: Service$' "$f"` → exit 0.
- [ ] **AC4 — The kustomization registers the new manifest (R1).** Pass bar: `grep -Eq '^[[:space:]]*-[[:space:]]+nats/nui\.yaml[[:space:]]*$' infrastructure/kustomize/infra/kustomization.yaml` → exit 0.
- [ ] **AC5 — Tilt registers workload `nui` (R2).** Pass bar: `grep -Eq "workload=['\"]nui['\"]" Tiltfile` → exit 0.
- [ ] **AC6 — Tilt forwards port 31311 for NUI (R2).** Pass bar: `grep -Fq "port_forwards=['31311']" Tiltfile` → exit 0.
- [ ] **AC7 — The NUI Tilt resource depends on NATS (R2).** Pass bar: `grep -Fq "resource_deps=['nats']" Tiltfile` → exit 0.
- [ ] **AC8 — The manifest pins the exact OCI index digest (R4).** Pass bar: `grep -Fq 'ghcr.io/nats-nui/nui@sha256:879b64b2f2fa4c3298681ed0bebfbcfd80cae281ff787a10c404bbd62160d18a' infrastructure/kustomize/infra/nats/nui.yaml` → exit 0.
- [ ] **AC9 — No `latest`-only image reference landed (R4).** Pass bar: `f=infrastructure/kustomize/infra/nats/nui.yaml; test -s "$f" && ! grep -Eq '^[[:space:]]*image:[[:space:]]*ghcr\.io/nats-nui/nui:latest[[:space:]]*$' "$f"` → exit 0.
- [ ] **AC10 — The Service exposes port 31311 (R1, R3).** Pass bar: `grep -Eq '^[[:space:]]*(port|targetPort):[[:space:]]*31311[[:space:]]*$' infrastructure/kustomize/infra/nats/nui.yaml` → exit 0.
- [ ] **AC11 — A `/health` HTTP probe is declared (R3).** Pass bar: `grep -Fq 'path: /health' infrastructure/kustomize/infra/nats/nui.yaml` → exit 0.
- [ ] **AC12 — `/db` is backed by an `emptyDir` (R3).** Pass bar: `grep -Fq 'emptyDir:' infrastructure/kustomize/infra/nats/nui.yaml` → exit 0.
- [ ] **AC13 — The Tilt-managed manifest has no PVC reference (R3).** Pass bar: `f=infrastructure/kustomize/infra/nats/nui.yaml; test -s "$f" && ! grep -Eq 'persistentVolumeClaim:|claimName:' "$f"` → exit 0.
- [ ] **AC14 — The pinned CLI-context JSON shape is present (R3).** Pass bar: `grep -Fq '{"url":"nats://nats.csprng.svc.cluster.local:4222","ca":"/nats-ca/ca.crt"}' infrastructure/kustomize/infra/nats/nui.yaml` → exit 0.
- [ ] **AC15 — The existing `nats-tls` Secret is mounted by NUI (R3).** Pass bar: `grep -Fq 'secretName: nats-tls' infrastructure/kustomize/infra/nats/nui.yaml` → exit 0.
- [ ] **AC16 — The workload runs as uid 1001 (R3).** Pass bar: `grep -Fq 'runAsUser: 1001' infrastructure/kustomize/infra/nats/nui.yaml` → exit 0.
- [ ] **AC17 — The NUI Tilt stanza is declarative, with no startup hook (R5).** Pass bar: `sed -n '/workload=.nui./,/^)/p' Tiltfile | grep -q 'workload' && test -z "$(sed -n '/workload=.nui./,/^)/p' Tiltfile | grep -E 'cmd=|local_resource')" && echo OK` → prints `OK`, exit 0.
- [ ] **AC18 — The read-only doc-integrity gate is clean (R5).** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, output contains `REGRESSION=0` and `VERDICT: PASS`.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

| Command | Expected | Owner | Status |
| ------- | -------- | ----- | ------ |
| AC1–AC17 bars above, in order | Each exit 0 (AC17 prints `OK`) | devops-deploy → devops-qa | Owed at close |
| `node scripts/gate-doc-integrity.mjs --quiet` | Exit 0, `REGRESSION=0`, `VERDICT: PASS` | devops-qa | Owed at close |
| `node scripts/gate-ticket-uniqueness.mjs` | Exit 0, zero duplicate ticket IDs | devops-qa | Owed at close |
| `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` | Exit 0 over this ticket's staged path | devops-qa | Owed at close |
| Team-lead code review (seven criteria, `A` floor) | Grade `A` or `A+` with per-criterion evidence in `## Audit` | devops-lead | Owed at close |

```
<command>  → <exit 0 + summary>   (filled by the implementer/QA lanes at close)
```

No command above starts, stops, or probes a service; a live Tilt/TLS proof is explicitly out of scope and needs a separate user instruction.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-411)

| File | Date | Commit |
| ---- | ---- | ------ |
| infrastructure/kustomize/infra/nats/nui.yaml | <YYYY-MM-DD> | <short SHA> |
| infrastructure/kustomize/infra/kustomization.yaml | <YYYY-MM-DD> | <short SHA> |
| Tiltfile | <YYYY-MM-DD> | <short SHA> |

## Risks / open questions

- **`verify` — TLS enablement for the CLI-context import.** Our NATS config sets `verify: false`, but NUI's Go client still verifies the server certificate; the upstream importer appears to set `Enabled=(cert&&key)`, so a CA-only context JSON may not enable TLS at all. Plan: mount the `nats-tls` Secret CA at `/nats-ca/ca.crt` and add cert/key from that Secret to the context (or configure TLS in the NUI UI). No live proof is run here; the implementer records which path was used.
- **`verify` — cert SAN coverage for `nats.csprng.svc.cluster.local`.** If the dev CA's server cert lacks that SAN, the Go client will reject the connection even with the CA mounted. A live Tilt check is out of scope; escalate to the devops/SSL lane if observed.
- **`verify` — upstream "k8s README" path.** The research note cites a k8s README that is not present at current `main` (checked against the upstream tree API at cut). The context shape is pinned from the research record plus the resolvable `clicontext.go` and CLI-import doc; re-check the upstream repo before adding any new field.
- **`verify` — CLI context directory flag.** `--nats-cli-contexts=<dir>` is pinned from the verified research record; confirm the exact flag spelling against the upstream binary at implementation time and record drift instead of inventing a compatible setting.
- **Digest mutability.** The pin is the digest observed at access 2026-11-27; any future re-pin is a new adoption under the license policy's re-check-on-adoption rule, not a silent tag edit.
- **No live proof in this ticket.** Whether NUI actually renders JetStream state against the dev NATS pod remains unverified here by design; a separate user-instructed live session is required for that claim.
- **Shared-tree hazard.** The three implementation paths and this ticket file may be touched by other lanes; stage by explicit pathspec and escalate an irreconcilable interleave rather than reverting a foreign hunk.
