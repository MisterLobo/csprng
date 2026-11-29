# Production deployment guide (target state)

> **TARGET STATE — NOT DEPLOYABLE AS WRITTEN AS OF THIS HEAD.** This guide records the intended production topology and the work required to build it. At HEAD there is **no `infrastructure/kustomize/overlays/prod`**, only `dev`, `infra` and `staging` overlays exist ([overlays tree](./../infrastructure/kustomize/overlays)), every committed workload declares `replicas: 1`, and blue/green is documented only as an _upgrade method_ in [single-tenant-deployment.md §6.4](./architecture/single-tenant-deployment.md#L215-L221). Nothing below is a runbook for a cluster that exists today; it is the target shape for future DevOps tickets. See the [gap table](#gap-table-head-vs-target) for the exact HEAD facts and the artifacts that must be built.
>
> No operator command is executed by this document's authors. All live steps, if and when the target artifacts exist, are for the operator to run. Ticket [TKT-421](./tickets/TKT-421-prod-deployment-guide.md) remains `in-progress` until the user rules the platform prod-ready; this guide does not declare readiness.

## 1. Isolation model

Production is a **separate, isolated venue** — not a mode of the local k3d cluster described in [local-k8s-setup-and-deploy.md](./local-k8s-setup-and-deploy.md#L5). The target shape, with all concrete identifiers treated as **placeholders to be pinned when prod infrastructure is built**:

| Element                      | Target shape (placeholder)                                     | Constraint                                                                                                                                                                                 |
| ---------------------------- | -------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Cluster / kubeconfig context | `<prod-cluster>` / `<prod-context>`                            | Distinct from the local dev cluster (`csprng`, `setup-local.sh`) and from any staging venue.                                                                                               |
| Namespace                    | `<prod-namespace>`                                             | Dedicated; do not reuse the `csprng` dev namespace (`infrastructure/kustomize/base/kustomization.yaml:7`).                                                                                 |
| Registry                     | `<prod-registry>`                                              | Isolated from the local in-cluster registry; see the registry notes in §"Manifests and overlays to build".                                                                                 |
| PVC set                      | `<prod-data-directory>` (e.g. a future `kustomize/data-prod/`) | Dedicated volumes for Postgres/Percona, OpenBao, Valkey, NATS, Temporal, SeaweedFS and the registry. Never bind the dev PVC set (`infrastructure/kustomize/data/kustomization.yaml:1-21`). |
| Data                         | `<prod-data>`                                                  | Prod data is never shared with dev or staging data.                                                                                                                                        |

**Hard data-loss boundary (from [TKT-420](./tickets/TKT-420-local-k8s-setup-deploy-doc.md) / [the staging guide](./local-k8s-setup-and-deploy.md#L161-L161)):** never run `--recreate`, `k3d cluster delete csprng`, a `kustomize/data` PVC deletion, or an `openbao-data` deletion against the dev venue in order to prepare, switch to, or roll back prod. Staging today shares the dev cluster, PVCs and data by design ([local-k8s-setup-and-deploy.md:5](./local-k8s-setup-and-deploy.md#L5), [:54](./local-k8s-setup-and-deploy.md#L54)); prod does not inherit that arrangement. The prod cluster must be provisioned alongside the dev cluster, never over it.

**Tenant isolation inside prod** remains the documented schema-per-tenant model (`search_path = tenant_{tid}`, tenant-scoped cache/queue namespaces) — see [single-tenant-deployment.md §5](./architecture/single-tenant-deployment.md#L152-L166). Cluster isolation does not replace RLS; see the [deploy gates](#5-prod-deploy-gates-pointers-only).

## 2. Replica model (target shape)

At HEAD all five stateless app Deployments declare `replicas: 1`:

| Workload  | HEAD manifest                                   | Target        |
| --------- | ----------------------------------------------- | ------------- |
| `gateway` | `infrastructure/kustomize/base/gateway.yaml:10` | `replicas: 2` |
| `core`    | `infrastructure/kustomize/base/core.yaml:10`    | `replicas: 2` |
| `signal`  | `infrastructure/kustomize/base/signal.yaml:10`  | `replicas: 2` |
| `ai`      | `infrastructure/kustomize/base/ai.yaml:10`      | `replicas: 2` |
| `ops`     | `infrastructure/kustomize/base/ops.yaml:10`     | `replicas: 2` |

Target shape for each: two replicas, pod anti-affinity so the two pods land on different nodes, and readiness plus liveness probes. Probe paths and ports are **not** invented here — the manifests already carry liveness/readiness probe stubs (`gateway.yaml:38,44`, `core.yaml:35,41`, `signal.yaml:44,50`, `ai.yaml:39`, `ops.yaml:39`); the prod specific thresholds are a patch to be authored with the prod overlay.

**Stateful components are explicitly NOT covered by a blanket 2.** Postgres/Percona, OpenBao, Temporal, Valkey/NATS and SeaweedFS each need their own HA design (quorum, replication, failover, backup/restore) before prod is declared ready. The reliability doc pins separate expectations — Percona "3 nodes minimum" with semi-synchronous replication (`reliable-resilient-durable.md:103-115`), NATS JetStream `replicas=3` (`:117-128`), OpenBao Raft "3 nodes minimum" (`:130-138`), Valkey master-replica with promotion (`:140-148`). Those are inputs to a stateful-HA design ticket, not a replica-count patch on this guide's five stateless Deployments. The compute sizing reference is 3 nodes minimum / 5+ recommended ([single-tenant-deployment.md §3.1](./architecture/single-tenant-deployment.md#L89-L96)).

## 3. Blue/green rollout shape (target design only)

Source: [single-tenant-deployment.md §6.4](./architecture/single-tenant-deployment.md#L215-L221), which lists "Blue-green — Parallel deployment, switch traffic" as one upgrade method among Helm rolling update and manual execution. That prose is the _only_ blue/green material at HEAD; no color stacks, selectors or cutover manifests exist.

Target sequence, for an operator at a future HEAD where the prod overlay exists:

1. Maintain **two complete color stacks** (blue and green) in the prod namespace — each stack carries the full app workload set, its own ConfigMaps/Secrets references and its own service endpoints. Both stacks are the same version at rest.
2. **Deploy to the inactive color only.** Apply the prod overlay with the inactive color's selectors; leave the live color untouched. Wait for readiness on every pod in the inactive stack.
3. **Smoke gate.** Run the documented smoke checks (health endpoints, one authenticated request per app, one booking/journey path, signaling/TURN handshake, DB and Transit reachability) against the inactive color _before_ any traffic shift. No smoke, no flip.
4. **Flip traffic at the ingress/Service selector** from the live color to the inactive color. This is the single cutover point; it is a selector change, not a rebuild of the live color.
5. **Observe** at the gates in [single-tenant-deployment.md §6.1](./architecture/single-tenant-deployment.md#L190-L199): gateway 5xx/latency, booking success and payment latency, signaling connection loss, Postgres replication lag, OpenBao seal status.
6. **Keep the previous color running for rollback until sign-off.** Rollback is the selector flip back to the previous color. **No early teardown** — the previous color is not deleted, scaled to zero or GC'd before the observation window and explicit sign-off have passed.

Stateful durability and backup/restore expectations that a cutover must respect are in [reliable-resilient-durable.md §3](./architecture/reliable-resilient-durable.md#L101-L161). That document describes reliability, resilience and durability patterns; it does **not** define a rollback procedure, so no rollback command is asserted here.

## 4. Blue/green versus the local staging path

The local staging path is explicitly **not** a prod rehearsal: it runs on the same k3d cluster as dev, inherits dev PVCs/certs/data, and applies the staging overlay in place ([local-k8s-setup-and-deploy.md:5](./local-k8s-setup-and-deploy.md#L5), [:9](./local-k8s-setup-and-deploy.md#L9), [:108](./local-k8s-setup-and-deploy.md#L108)). Production gets its own cluster, PVCs and data, so its rollout, migration and rollback behavior cannot be validated by a staging-mode run. Treat a staging run as config/parse validation only.

## 5. Prod deploy gates (pointers only)

These gates are already specified elsewhere. This guide points to them; it does not redefine them.

| Gate                                                                                                    | Reference                                                                                                                                                                                                                                                                                                                                                 |
| ------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| TLS/mTLS (external TLS, internal mTLS)                                                                  | [single-tenant-deployment.md §3.3](./architecture/single-tenant-deployment.md#L105-L112), [dos-and-donts.md §Security](./dos-and-donts.md#L63-L71)                                                                                                                                                                                                        |
| RLS `FORCE ROW LEVEL SECURITY` on the protected tables                                                  | [prod-hardening-full-stack.md:40](./architecture/prod-hardening-full-stack.md#L40), [:390](./architecture/prod-hardening-full-stack.md#L390); tenant context (`app.current_tenant`) discipline under [migration-policy.md](./architecture/migration-policy.md) and [single-tenant-deployment.md §5](./architecture/single-tenant-deployment.md#L152-L166) |
| Read-path PII switch `CSPRNG_PII_READ_SWITCH` (off by default, strict `== "1"`)                         | [prod-hardening-full-stack.md:116-128](./architecture/prod-hardening-full-stack.md#L116-L128), [:326-343](./architecture/prod-hardening-full-stack.md#L326-L343), [:410](./architecture/prod-hardening-full-stack.md#L410)                                                                                                                                |
| OpenBao / Transit keys, key type pin, CA path                                                           | [prod-hardening-full-stack.md §3](./architecture/prod-hardening-full-stack.md#L139-L171), [:404](./architecture/prod-hardening-full-stack.md#L404), [:391](./architecture/prod-hardening-full-stack.md#L391); [prod-hardening-email-encryption.md §1.1](./architecture/prod-hardening-email-encryption.md#L11-L27)                                        |
| `go vet ./...` clean, `internal/` coverage ≥ 60%                                                        | [prod-hardening-full-stack.md:392](./architecture/prod-hardening-full-stack.md#L392), [:402-403](./architecture/prod-hardening-full-stack.md#L402-L403)                                                                                                                                                                                                   |
| Migration discipline (Go-first models → `migrate diff` → same-commit SQL; sanctioned `cmd/migrate` CLI) | [migration-policy.md](./architecture/migration-policy.md) (§1, §3, §4)                                                                                                                                                                                                                                                                                    |
| Observability / alerting                                                                                | [single-tenant-deployment.md §6.1](./architecture/single-tenant-deployment.md#L190-L199); ADR-006a and the `infrastructure/kustomize/infra/observability/` stack (see source notes)                                                                                                                                                                       |
| Backup / restore and DR                                                                                 | [single-tenant-deployment.md §6.2-6.3](./architecture/single-tenant-deployment.md#L200-L214); [reliable-resilient-durable.md §3](./architecture/reliable-resilient-durable.md#L101-L161)                                                                                                                                                                  |

## 6. Gap table: HEAD vs target

<a id="gap-table-head-vs-target"></a>

| #   | HEAD fact (source)                                                                                                                                                                                               | Target artifact to build (not present at HEAD)                                                                              |
| --- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| 1   | `infrastructure/kustomize/overlays/` contains only `dev`, `infra`, `staging` (directory listing at this HEAD; [staging overlay header](./../infrastructure/kustomize/overlays/staging/kustomization.yaml#L1-L8)) | `infrastructure/kustomize/overlays/prod/kustomization.yaml` plus prod patches. The path `overlays/prod` does not exist yet. |
| 2   | All five app Deployments declare `replicas: 1` (`infrastructure/kustomize/base/{gateway,core,signal,ai,ops}.yaml:10`)                                                                                            | Prod patches setting `replicas: 2` on those five Deployments, with anti-affinity and probe thresholds.                      |
| 3   | Blue/green appears only as prose: "Parallel deployment, switch traffic" ([single-tenant-deployment.md:215-221](./architecture/single-tenant-deployment.md#L215-L221))                                            | Two complete color stacks, an ingress/Service selector cutover, smoke gate, observation window, and rollback-by-selector.   |
| 4   | Local staging shares dev's cluster, namespace, PVCs and data ([local-k8s-setup-and-deploy.md:5](./local-k8s-setup-and-deploy.md#L5), [:54](./local-k8s-setup-and-deploy.md#L54)); no prod venue exists           | A separate prod cluster/context, namespace, registry and PVC set; no shared volumes or data.                                |
| 5   | Durable volumes are the dev `kustomize/data` set, applied outside Tilt (`infrastructure/kustomize/data/kustomization.yaml:1-21`)                                                                                 | A dedicated prod PVC directory/set with an isolated storage class/pool.                                                     |
| 6   | Dev image tags `:dev` (`overlays/dev/kustomization.yaml:28-38`) and staging tags `:staging` (`overlays/staging/kustomization.yaml:27-37`) are the only overlay image pins                                        | Immutable prod image pins (digest or release tag) pushed to the isolated prod registry.                                     |

## 7. Source notes

Read-only anchors used in this guide. Paths are relative to the repo root; links resolve to the file at HEAD.

| #   | Claim                                                    | Anchor                                                                                                                                                                                                                   |
| --- | -------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| N1  | No prod overlay; only dev/infra/staging overlays         | `infrastructure/kustomize/overlays/` directory listing; [staging overlay](./../infrastructure/kustomize/overlays/staging/kustomization.yaml#L1-L8)                                                                       |
| N2  | Five app Deployments at `replicas: 1`                    | `infrastructure/kustomize/base/gateway.yaml:10`, `core.yaml:10`, `signal.yaml:10`, `ai.yaml:10`, `ops.yaml:10`                                                                                                           |
| N3  | Liveness/readiness probe stubs exist in base             | `infrastructure/kustomize/base/gateway.yaml:38,44`; `core.yaml:35,41`; `signal.yaml:44,50`; `ai.yaml:39`; `ops.yaml:39`                                                                                                  |
| N4  | Blue/green is prose-only                                 | [single-tenant-deployment.md:215-221](./architecture/single-tenant-deployment.md#L215-L221)                                                                                                                              |
| N5  | Node sizing 3 min / 5+ recommended; storage; mTLS        | [single-tenant-deployment.md:89-112](./architecture/single-tenant-deployment.md#L89-L112)                                                                                                                                |
| N6  | Schema-per-tenant isolation                              | [single-tenant-deployment.md:152-166](./architecture/single-tenant-deployment.md#L152-L166)                                                                                                                              |
| N7  | Monitoring, backups, DR                                  | [single-tenant-deployment.md:188-214](./architecture/single-tenant-deployment.md#L188-L214)                                                                                                                              |
| N8  | Stateful durability expectations; no rollback procedure  | [reliable-resilient-durable.md:101-161](./architecture/reliable-resilient-durable.md#L101-L161); heading census of that file (§§1-6)                                                                                     |
| N9  | RLS FORCE / read switch / OpenBao / vet + coverage gates | [prod-hardening-full-stack.md:40](./architecture/prod-hardening-full-stack.md#L40), [:116-128](./architecture/prod-hardening-full-stack.md#L116-L128), [:390-404](./architecture/prod-hardening-full-stack.md#L390-L404) |
| N10 | Go-first migrations and sanctioned CLI                   | [migration-policy.md:9-72](./architecture/migration-policy.md#L9-L72)                                                                                                                                                    |
| N11 | Dev PVC set outside Tilt                                 | `infrastructure/kustomize/data/kustomization.yaml:1-21`                                                                                                                                                                  |
| N12 | Staging on shared cluster/data; no second cluster        | [local-k8s-setup-and-deploy.md:5](./local-k8s-setup-and-deploy.md#L5), [:54](./local-k8s-setup-and-deploy.md#L54), [:161](./local-k8s-setup-and-deploy.md#L161)                                                          |
| N13 | TKT-420 no-destruction constraint                        | [TKT-420:21-25](./tickets/TKT-420-local-k8s-setup-deploy-doc.md#L21-L25); [staging guide:161](./local-k8s-setup-and-deploy.md#L161)                                                                                      |
| N14 | TKT-421 target-state hold                                | [TKT-421:16-18](./tickets/TKT-421-prod-deployment-guide.md#L16-L18), [:27](./tickets/TKT-421-prod-deployment-guide.md#L27)                                                                                               |

---

_Target-state guide for [TKT-421](./tickets/TKT-421-prod-deployment-guide.md). It is not a deployable runbook: no prod overlay, prod manifests or prod cluster exist at HEAD, and implementing them is follow-on DevOps work. Ticket status remains `in-progress` pending the user's prod-ready ruling._
