# Deploying Staging to the Local k3d Cluster

Contributor guide for the current, working procedure that brings up a **staging-shaped deployment on the local k3d cluster**. The canonical path is `setup-local.sh --staging` → Tilt `staging` mode → `infrastructure/kustomize/overlays/staging`. Every command, flag, port, and overlay path below is sourced from the tree at this HEAD — see [Source notes](#source-notes). Production deployment is out of scope.

**What "staging" means here.** This is a staging-_shaped local mode_, not an isolated environment and not a remote staging cluster. It runs on the **same** local k3d cluster as the default dev workflow (default cluster `csprng`, namespace `csprng`): there is **no second cluster, no second registry, no new namespace, and no new PVCs**. Because the staging overlay is applied on top of the objects `setup-local.sh` already applied, **staging inherits the dev PVCs, certs, and data** — this is the user's explicit ruling captured in [TKT-386](./tickets/TKT-386-staging-mode-tilt-setup-local.md) R1 and Risks (N1, N2).

The `fullstack` and `infra-only` dev modes appear below only as context — for example, to explain which flags are mutually exclusive or where the shared registry pin comes from. They are **not** the subject of this guide.

**Switching modes overwrites the dev workloads in place — it does not recreate the cluster or wipe data.** Staging applies the same `../../base` + `../../infra` resources with `environment: staging` labels and `:staging` image tags onto the shared cluster, so the dev-configured `gateway`, `core`, `signal`, `ai`, `ops` workloads are replaced by staging-configured ones. No cluster, namespace, registry, or PVC is recreated, and no data is deleted. To return to dev, re-run `./infrastructure/scripts/setup-local.sh` (default `fullstack`) or `tilt up -- --mode=fullstack`: Tilt rebuilds the runtime images and re-applies the dev-labeled `overlays/infra` + `base` workloads onto the same cluster. The manual alternative `kubectl apply -k infrastructure/kustomize/overlays/dev` applies the `:dev` image tags declared in that overlay (N37).

> Every command below is for **the user to run**. Automation agents must not run cluster or service commands (`kubectl`, `k3d`, `tilt`, `helm`, `docker`, port-forwards) under house rule 5. Nothing here was executed by an agent; the steps are documented from source bytes.

## The three staging entry points

| Path                            | Command                                                      | When to use                                                                                   |
| ------------------------------- | ------------------------------------------------------------ | --------------------------------------------------------------------------------------------- |
| Canonical (provision + Tilt UI) | `./infrastructure/scripts/setup-local.sh --staging`          | From a clean machine, or to reuse the existing cluster and hand off to Tilt staging mode (N3) |
| Direct Tilt handoff             | `tilt up -- --mode=staging`                                  | Cluster already provisioned; you launch Tilt yourself as a non-root user (N15)                |
| Manual overlay apply            | `kubectl apply -k infrastructure/kustomize/overlays/staging` | Re-apply the staging workloads on an already-provisioned cluster without Tilt (N16, N17)      |

The manual `kubectl apply -k` path applies only the overlay's resources (base + infra); it does **not** provision the cluster, the `kustomize/data` PVCs, or the TLS certs. For a from-scratch setup use the canonical `setup-local.sh --staging` path first (N10, N11, N17).

> **`--staging` and `--infra-only` are mutually exclusive.** Passing both prints the exact error `Error: --staging and --infra-only are mutually exclusive` to stderr and exits with code **2 before any cluster command runs**. The mode flags only select the Tilt handoff mode — cluster provisioning is identical in every mode (N4, N5).

## Prerequisites

| Tool            | Why it is needed                                                                                                                                                                        |
| --------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Rootless Docker | Backing engine for k3d nodes; `DOCKER_HOST` must point to a socket owned by you and the daemon must report `rootless` (preflight)                                                       |
| `kubectl`       | Cluster inspection; used by the setup script for its applies                                                                                                                            |
| `helm`          | **Optional** — only to refresh vendored upstream renders per `infrastructure/kustomize/infra/README.md`; never invoked in the staging loop                                              |
| k3d             | Local cluster plus the in-cluster registry                                                                                                                                              |
| Tilt            | Builds the remaining host images and deploys them in staging, and streams deployed workloads' container logs in the web UI; `setup-local.sh` execs into it as the current non-root user |
| Go 1.26+        | `core` runtime and native host dev                                                                                                                                                      |
| Rust 1.81+      | `signal` runtime                                                                                                                                                                        |
| Python 3.12+    | `ai` runtime                                                                                                                                                                            |
| .NET 10 SDK     | `ops` runtime                                                                                                                                                                           |

Optional GUI/terminal viewers: Lens (IDE), Kubernetes Dashboard (web UI) and k9s (terminal UI). The Dashboard is **not** provisioned by `setup-local.sh`; it is only a host-side access convenience (N2).

## 1. Canonical staging setup

```bash
./infrastructure/scripts/setup-local.sh --staging
```

Run it as your normal non-root user with your rootless Docker socket exported in `DOCKER_HOST` (N3). The script may be invoked from any CWD; it resolves the repo root itself.

**Rootless preflight (fail-closed, before any cluster command).** The script refuses to continue unless all of these hold: it is **not** running as root; `DOCKER_HOST` is set to a `unix://` socket that exists and is **owned by the invoking user**; and `docker info --format '{{.SecurityOptions}}'` reports a **rootless** daemon. Any failure prints an `Error:` line to stderr and exits **2** before `k3d`, `kubectl`, or `tilt` is called (R1/R5). No privilege escalation or user-switch re-exec is involved: Tilt is launched directly as the current user and inherits `DOCKER_HOST`.

The `--staging` flag sets `STAGING="true"`, which derives `TILT_MODE="staging"`. Everything before the handoff is the same provisioning the dev modes use; the flag selects only how Tilt is launched (N5, N6). What it does, in the order it prints (`[1/9]` … `[6/9]`, then `[6b/9]`, `[8/9]`, `[9/9]` — there is no step 7 label):

1. **Ensure the k3d cluster.** Creates `csprng` (override with `CLUSTER_NAME`) with `--registry-create localhost:5000`, `--registry-config infrastructure/scripts/k3d-registries.yaml`, and `--k3s-arg` disables for `traefik` and `metrics-server`. Load-balancer host ports are **high ports**, not privileged ones: `HTTP_HOST_PORT` (default `30080`) → container `80` and `HTTPS_HOST_PORT` (default `30443`) → container `443`, both overridable by environment variables. A healthy existing cluster is reused; creation/deletion happens only with `--recreate` (N7).
2. **Wait for the cluster, pin the context.** Runs `kubectl cluster-info` and pins current-context to `k3d-csprng`. k3d writes the cluster entry into the invoking user's own `KUBECONFIG`; because the same non-root user creates the cluster and runs Tilt, there is **no kubeconfig merge and no user/HOME rewrite** (N8).
3. **Namespace.** Applies `infrastructure/kustomize/infra/namespace.yaml` (`csprng`) (N9).
4. **Persistent data volumes.** Applies `infrastructure/kustomize/data` with a **plain** `kubectl apply -k` — never `--force`. These PVCs live **outside Tilt** so `tilt down` cannot delete them; re-applying an identical name/namespace/spec is a server-side no-op (N10). **Staging uses these same PVCs — there are no staging-specific volumes** (N2, N27).
5. **TLS certs.** Calls `infrastructure/scripts/generate-certs.sh` (with `--mtls` when requested). All infra services use server TLS; `--mtls` additionally mints per-service client certs. Cert generation is guarded on the durable set in `infrastructure/certs` (N11). **Staging reuses these certs** (N2).
6. **Core infra overlay.** Applies `infrastructure/kustomize/overlays/infra` with `--force` — needed when migrating from Helm or when live objects were created by a prior kustomize run with different transforms. The overlay brings up the registry, Percona Postgres, the `pgtest` venue, Valkey, NATS/NUI, OpenBao, SeaweedFS, pgAdmin, Temporal and the observability stack (N12).
   6b. **Non-blocking role/extension re-assert.** If `deploy/postgres` reports a ready replica, it pipes the same idempotent `role-init.sql` and `ext-init.sql` used by the ConfigMap init mounts into the live database. If postgres is **not** ready (for example `ImagePullBackOff` while the registry is still empty), both re-asserts are **deferred, never failed**, and setup continues to the Tilt handoff. Re-run setup after Tilt reports postgres Ready to complete them (N13).
7. **OpenBao token handoff notice.** Echo-only: run `infrastructure/scripts/openbao-status.sh` and export the token as shown. No automation writes `.env` here, ever (N14, N25).
8. **Hand off to Tilt in staging mode.** From the repo root, `exec tilt up -- --mode=staging` directly as the current non-root user, inheriting the validated `DOCKER_HOST`. Tilt blocks by design and replaces the script (N3, N15).

Other setup flags, for context (none is the subject of this guide):

- `--recreate` is **destructive**: deletes the existing cluster first, then creates it fresh. Omitting it reuses a healthy cluster (N7, N28).
- `--mtls` enables mutual TLS (services verify peers' certificates). TLS is always enabled; mTLS takes longer to start (N31).
- `--observability` is **deprecated / a no-op** — Loki, Tempo, Mimir and Grafana are always on (N32).
- `-h` / `--help` prints usage and exits; an unknown flag exits with code 2 (N33).

## 2. Tilt staging mode

If the cluster is already provisioned and you launch Tilt yourself as a non-root user, the equivalent direct invocation is:

```bash
tilt up -- --mode=staging
```

Tilt accepts exactly three `--mode` values — `fullstack`, `infra-only`, `staging` — and rejects anything else at config parse time (N15). In staging mode:

- **Overlay selection.** Tilt loads `k8s_yaml(kustomize('infrastructure/kustomize/overlays/staging'), allow_duplicates=True)` **instead of** `overlays/infra`. The staging overlay already contains `base + infra`, so the two overlays are **never loaded together** (N16, N17).
- **Image builds.** `runtime_images()` is shared with `fullstack`, but it no longer declares five host `docker_build`s. Only **`gateway` and `ops`** remain host `docker_build`s; **`core`, `signal` and `ai` are built in-cluster by Kaniko Jobs** through the guarded `core-image`, `signal-image` and `ai-image` local_resources (`ensure-core-image.sh`, `ensure-app-image.sh signal|ai`), because the rootless host dockerd cannot push to the in-cluster registry. `pgtest` uses the same in-cluster Kaniko pattern (`pgtest-image`). `default_registry(host='localhost:5000', host_from_cluster='10.43.109.94:5000')` rewrites each `localhost:5000/csprng/...` image ref to the pinned in-cluster ClusterIP for kubelet pulls (N18, N19, N20).

**Staging is an image-build deploy path, with Tilt web-UI log watching — not a local dev watch loop.** The surviving host `docker_build`s build `gateway` and `ops` from `infrastructure/dockerfiles/*.Dockerfile`; `core`, `signal`, `ai` and `pgtest` are built by in-cluster Kaniko Jobs that push straight to the pinned registry (`Tiltfile:99-145`, `Tiltfile:325-365`, `Tiltfile:374-377`). **No local dev services and no live-reload/watch mode from them:** `apps/*/scripts/dev.sh` (the native host, hot-reloading dev path) belongs exclusively to `infra-only` (`setup-local.sh:5-7`; `Tiltfile:386-402`), and staging starts none of them. **Tilt web-UI log watching still applies:** the five `k8s_resource(workload=...)` calls at `Tiltfile:374-384` put `gateway`, `core`, `signal`, `ai`, `ops` in the Tilt UI and stream their container logs. Tilt web-UI log watching is the UI watch in staging; the excluded path is the host-side hot-reload loop from `apps/*/scripts/dev.sh` (`infra-only` only). Note that Tilt `live_update` still syncs `apps/gateway/src` (`Tiltfile:280-282`) and `apps/ai/src` (`Tiltfile:318-320`) into the deployed containers (N36).

- **App resources.** Tilt registers **five** app resources for UI log visibility — `gateway`, `core`, `signal`, `ai`, `ops` — with **no `port_forwards`** (N21). See [Reaching the app workloads](#4-reaching-the-app-workloads).

### Registry pin and the pgtest image hook

The k3d node cannot resolve `*.svc.cluster.local` and defaults to HTTPS, so image refs use the pinned in-cluster `10.43.109.94:5000` ClusterIP; `k3d-registries.yaml` installs the matching insecure HTTP mirror on the node. `--registry-config` applies **only at `k3d cluster create` time** — an existing cluster does not pick up a changed mirror until the next `--recreate`, or until a user manually applies the same mirror stanza to the node and restarts k3s/containerd (root-owned path — user-run, not agent-run) (N19).

The `pgtest` database image is **not** built by Tilt. It is built in-cluster by a Kaniko Job pushing to `10.43.109.94:5000/csprng/pgtest:latest`. The `pgtest-image` local resource runs `ensure-pgtest-image.sh`: it probes `/v2/csprng/pgtest/manifests/latest`, does nothing on HTTP 200, and only on 404 creates/updates the ConfigMap and recreates the Job. `postgres` gates on `pgtest-image` through `resource_deps`, so it is not expected to pull until the image exists. The registry itself is PVC-backed: it survives pod/Tilt/node restarts but **not** cluster deletion — a fresh cluster binds an empty registry, hence the hook (N20).

### Supporting local resources

`pgtest-kaniko-logs` is a read-only log watcher with no gate; `postgres-role-status` is a read-only role/owner drift check gated on postgres; `openbao-token` copies the token to gitignored `apps/core/.env` and deliberately has **no** `resource_deps` because waiting on the seal-gated `openbao` workload would deadlock the handoff (N25).

## 3. The staging overlay (manual alternative)

```bash
kubectl apply -k infrastructure/kustomize/overlays/staging
```

This applies the staging workloads without Tilt, on a cluster that `setup-local.sh` has already provisioned. The overlay's contents:

- **Namespace:** `csprng`.
- **Resources:** `../../base` (the five runtime apps) **and** `../../infra` (the shared data plane) (N17).
- **Labels:** `environment: staging` via `labels` with `includeSelectors: false` (the TKT-040 selector-safe pattern) — deliberately **not** `commonLabels`. This keeps the marker on pods/services but out of Deployment/StatefulSet selectors, so applying alongside `overlays/infra` (which labels `environment: dev`) does not trip `spec.selector field is immutable` (N17, N34). On the shared cluster the staging label supersedes the dev label on those objects; selectors on both overlays stay stable.
- **Images:** `newTag: staging` for all five apps — `csprng/gateway`, `csprng/core`, `csprng/signal`, `csprng/ai`, `csprng/ops` (N17).

The overlay contains **no PVCs** — durable volumes are applied by `setup-local.sh` from `kustomize/data`, outside Tilt and outside this overlay (N10, N27).

## 4. Reaching the app workloads

**Staging declares no Tilt app port-forwards** — the five `k8s_resource(workload=...)` calls carry no `port_forwards` argument (N21). For host access, use `kubectl port-forward` against the real Services in `infrastructure/kustomize/base` (namespace `csprng`) (N22). The local ports below mirror the familiar `fullstack` Tilt numbers; any free local port works.

| App     | Service       | Service port (target)             | Example host forward                                              |
| ------- | ------------- | --------------------------------- | ----------------------------------------------------------------- |
| gateway | `svc/gateway` | `80` → target `3000`              | `kubectl -n csprng port-forward svc/gateway 3000:80`              |
| core    | `svc/core`    | `8080` → target `8080`            | `kubectl -n csprng port-forward svc/core 8080:8080`               |
| signal  | `svc/signal`  | `8080` (http), `33001` (socketio) | `kubectl -n csprng port-forward svc/signal 8081:8080 33001:33001` |
| ai      | `svc/ai`      | `8080` → target `8080`            | `kubectl -n csprng port-forward svc/ai 8082:8080`                 |
| ops     | `svc/ops`     | `8080` → target `8080`            | `kubectl -n csprng port-forward svc/ops 8083:8080`                |

These forwards are separate from Tilt's **infra** port-forwards, which are still registered in staging mode (`Tiltfile:87-258`, N23): postgres `localhost:5432`, pgtest `localhost:15432`, openbao `localhost:8200`, valkey `6379`/`6380`, nats `4222`, nui `31311`, pgadmin `5050`, Temporal `7233`/`8088`/`8443`, SeaweedFS `8333`/`9333`, OTLP `4317`, and Grafana `3030`. The app forwards are the only ones staging omits (N21).

> **RLS venue warning — 15432, never 5432.** `pgtest` is a throwaway Postgres on an `emptyDir`; recreating its pod is a full reset. Its `csprngtest_app` role is `NOSUPERUSER NOBYPASSRLS`, which is what makes it a real RLS venue — PostgreSQL does not evaluate RLS policies for superuser or `BYPASSRLS` roles. Point the suite at it with `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:<dev-password>@localhost:15432/csprngtest?sslmode=disable`. A silent fallback to 5432 runs isolation tests against the durable cluster as a privileged role and asserts nothing (N24).

## 5. Verify

```bash
kubectl config current-context        # expect: k3d-csprng
kubectl get pods -n csprng            # all infra + staging app workloads Running/Ready
kubectl get svc -n csprng

# app health, after a port-forward (read-only probes)
curl -sS http://localhost:3000/healthz   # gateway; expect: ok
curl -sS http://localhost:8080/healthz   # core; expect: ok
```

The platform health paths are `/healthz` and `/readyz` (both return `ok`), mounted without the global `api` prefix; `/health` in the older doc is stale (N26). The Tilt UI should show the five staging app resources (`gateway`, `core`, `signal`, `ai`, `ops`) streaming their container logs, alongside the infra resources (N21).

**OpenBao token handoff.** The token is delivered manually, never written to a committed file:

```bash
infrastructure/scripts/openbao-status.sh
```

That script is read-only: it prints `Initialized` / `Sealed` state and, once the key file exists, its final line is `export OPENBAO_TOKEN=<token>` — copy that export into your own shell. Separately, the Tilt `openbao-token` local resource runs `fetch-openbao-token.sh`, which overwrites a single `OPENBAO_TOKEN=<token>` entry in gitignored `apps/core/.env` (mode 600) once the key file appears; it never prints the token. `setup-local.sh` only prints a pointer. **Never commit `.env`** (N14, N25).

## 6. Idempotence vs destructive operations

| Operation                                                               | Safe to repeat?                     | Effect / sanctioned recovery                                                                                                                                                                                                                                  |
| ----------------------------------------------------------------------- | ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `./infrastructure/scripts/setup-local.sh --staging` (no `--recreate`)   | **Yes**                             | Reuses a healthy cluster; PVC apply is a no-op; cert generation skips when the durable cert set is complete; overlay `--force` apply is declarative/idempotent (N7, N10, N11)                                                                                 |
| `tilt down` / `tilt up -- --mode=staging`                               | **Yes, for data**                   | Tilt deletes only what it applies. The staging overlay contains no PVCs and all PVCs live in `kustomize/data` outside Tilt, so databases/state survive. Observability uses `emptyDir` and is ephemeral by design (N27)                                        |
| `kubectl apply -k infrastructure/kustomize/overlays/staging` (re-apply) | **Yes**                             | Identical resources/labels/images → server-side no-op; selector-safe labels avoid immutable-selector failures (N17, N34)                                                                                                                                      |
| `--recreate`                                                            | **NO — destructive**                | Deletes the cluster first. k3d local-path PVC data and the registry cache are gone; the fresh cluster binds an empty registry and the Kaniko hook repopulates the pgtest image. OpenBao re-inits with a **new** token — re-sync the token (N7, N20, N28, N29) |
| Deleting a PVC from `kustomize/data`                                    | **NO — destructive**                | Wipes the bound volume. If Postgres data is gone, re-run the DB migrations (`migrate up`) to re-apply schemas onto the empty database (N10)                                                                                                                   |
| Deleting the `openbao-data` PVC                                         | **NO — destructive, rotates token** | Raft data and the key file share fate; the next start re-inits and generates a new token. Refresh the handoff by re-running the Tilt `openbao-token` resource or copying the `openbao-status.sh` export line (N29)                                            |

The boundary to remember: **`--recreate` destroys the cluster and its data; `tilt down`/`tilt up -- --mode=staging` do not** (N27, N28).

> **Never destroy the dev cluster to switch modes or deploy staging.** Mode switching does not require it. `--recreate`, `k3d cluster delete csprng`, deleting any PVC from `infrastructure/kustomize/data`, or deleting `openbao-data` destroys local-path PVC data (and rotating the OpenBao token on the last one) with no recovery path. Staging and dev share the same data; losing it loses the dev venue (N10, N28, N29).

**OpenBao unrecoverable-key recovery** (`initialized but key file missing`): the keys are gone and the sidecar refuses to re-init over initialized raft data. Scale to zero **first** so the Deployment stops recreating a deleted pod and hanging the PVC delete on its protection finalizer, then re-run setup:

```bash
kubectl -n csprng scale deploy/openbao --replicas=0
kubectl -n csprng delete pvc openbao-data
./infrastructure/scripts/setup-local.sh --staging
```

The sidecar re-inits fresh and the host re-syncs the token; re-init rotates it. `fetch-openbao-token.sh --reset` is the equivalent dev-only wipe-and-reinit escape hatch (N29).

**Helm-to-Kustomize first apply.** If you see `spec.selector ... field is immutable` or `Forbidden: updates to statefulset spec ...`, that is the expected Helm-annotation gap — the first Kustomize apply needs `--force`. Step 6 already applies the infra overlay with `--force`; on a badly drifted cluster the documented first-run alternative is `./infrastructure/scripts/setup-local.sh --recreate`. After the first successful apply, subsequent runs need no special flag (N12).

## 7. Cleanup

```bash
# Delete the whole cluster (destructive: local-path PVC data goes with it)
k3d cluster delete csprng

# Remove infra + staging workloads but keep the cluster
kubectl delete -k infrastructure/kustomize/overlays/staging
```

Do **not** casually run `kubectl delete -k infrastructure/kustomize/data` — those are the durable PVCs shared with dev, and deleting them destroys the data (N10, N30).

## 8. Troubleshooting

- **`--staging` plus `--infra-only` exits 2.** These modes are mutually exclusive; the exact error is `Error: --staging and --infra-only are mutually exclusive`. Pick one (N4).
- **Image pull failures / `ImagePullBackOff` with DNS or HTTPS errors.** The k3d node cannot resolve `*.svc.cluster.local` and defaults to HTTPS. Image refs must use the pinned `10.43.109.94:5000` ClusterIP, with the node-side insecure mirror from `k3d-registries.yaml`. `--registry-config` applies **only at `k3d cluster create` time**: an existing cluster does not pick up a changed mirror until the next `--recreate`, or until a user manually applies the same mirror stanza to the node and restarts k3s/containerd (root-owned path — user-run). Keep the mirror endpoint in sync with the pinned ClusterIP (N19).
- **`pgtest` pod in `ImagePullBackOff` on a fresh cluster.** Expected until the registry is repopulated: the registry PVC is durable across pod/Tilt/node restarts but not cluster deletion. Wait for the `pgtest-image` Tilt resource to probe the registry and let the Kaniko Job rebuild; `postgres` is deliberately gated behind it. Setup's step 6b defers the role/extension re-asserts during this window — re-run setup once postgres is Ready (N13, N20).
- **Staging workload logs not appearing in Tilt.** Confirm you launched `tilt up -- --mode=staging` (or used `--staging`); the five app resources are registered only in that mode (N21). If you applied the overlay manually with `kubectl apply -k`, there is no Tilt UI — use `kubectl logs -n csprng deploy/<app>` instead (N16).
- **Cannot reach an app from the host.** Staging has no Tilt app forwards; set up your own `kubectl -n csprng port-forward svc/<app> <local>:<port>` using the real service ports in the table above (N21, N22).
- **OpenBao sealed / 403 on first bring-up.** Sealed errors right after a restart mean the sidecar is still unsealing from the key file — wait a few seconds and retry. A 403 **before** `openbao-token` goes green means the token has not been copied yet: wait or re-run that Tilt resource. A 403 **after** green means a stale token following a PVC-delete re-init: refresh the token from `openbao-status.sh` (or re-run `openbao-token`) and retry (N25, N29).
- **`tls: unknown certificate` from `127.0.0.1`.** This is a _client_ rejecting the server cert (typically a host CLI without the dev CA), not server misconfiguration. Trust `infrastructure/certs/dev-ca.crt` via the client's CA setting — never change server TLS for this (N25).
- **RLS tests "pass" but prove nothing.** They are pointed at 5432 (durable/superuser) instead of the 15432 `pgtest` venue. Re-point `CSPRNG_RLS_TEST_DATABASE_URL` at 15432 (N24).
- **Setup exits 2 at the rootless preflight.** Confirm you are a non-root user, that `DOCKER_HOST` is exported to a socket you own, and that `docker info --format '{{.SecurityOptions}}'` reports `rootless` (N3, N15). The error line names the failed check; no cluster command ran.

## Source notes

Material claims above map to these files at HEAD. Path-only anchors are relative to the repo root. `file:line` anchors were read directly while writing this guide.

| Note | Claim                                                                                                                                 | Source                                                                                                                                                                                |
| ---- | ------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| N1   | Staging is the subject; `fullstack`/`infra-only` are context only                                                                     | ticket `TKT-420` §Goal/Scope; `setup-local.sh:8-10`, `81-84`, `101`, `112`; `Tiltfile:2-5`, `19`, `22-26`, `371-384`                                                                  |
| N2   | Same local cluster; no second cluster/registry/namespace/PVCs; inherits dev data; staging-_shaped_, not isolated                      | `TKT-386:20` (R1), `TKT-386:208-211` (Risks); `setup-local.sh:51-52`, `172-200`                                                                                                       |
| N3   | Canonical `./... setup-local.sh --staging`; rootless preflight; direct Tilt handoff as current user                                   | `setup-local.sh:3-4`, `73-76`, `170-209`, `341-360`                                                                                                                                   |
| N4   | `--staging` / `--infra-only` mutual exclusion, exact error, exit 2 before cluster commands                                            | `setup-local.sh:149-154`                                                                                                                                                              |
| N5   | Mode switches select only the Tilt handoff; `TILT_MODE="staging"` derivation                                                          | `setup-local.sh:18-22`, `54-63`, `156-163`                                                                                                                                            |
| N6   | Provisioning steps before the staging Tilt handoff                                                                                    | `setup-local.sh:218-360`                                                                                                                                                              |
| N7   | Cluster create flags, high ports with env overrides; reuse vs `--recreate` delete-first                                               | `setup-local.sh:221-236` (`HTTP_HOST_PORT`/`HTTPS_HOST_PORT` defaults `30080`/`30443`)                                                                                                |
| N8   | Wait, context pin; same-user kubeconfig, no merge/user switch                                                                         | `setup-local.sh:248-259`                                                                                                                                                              |
| N9   | Namespace apply                                                                                                                       | `setup-local.sh:230-232`                                                                                                                                                              |
| N10  | `kustomize/data` PVCs outside Tilt; plain apply; no-op reruns                                                                         | `setup-local.sh:234-240`; `infrastructure/kustomize/data/kustomization.yaml:1-21`; `infrastructure/kustomize/infra/README.md:63-85`                                                   |
| N11  | Cert generation via `generate-certs.sh`, `--mtls`, guarded rerun                                                                      | `setup-local.sh:14-15`, `242-245`; `infrastructure/scripts/generate-certs.sh`                                                                                                         |
| N12  | Infra overlay applied with `--force`; Helm migration rationale                                                                        | `setup-local.sh:24-32`, `247-251`; `infrastructure/kustomize/infra/kustomization.yaml:68-71`                                                                                          |
| N13  | Non-blocking role/extension re-assert; deferral on postgres not Ready                                                                 | `setup-local.sh:253-299`                                                                                                                                                              |
| N14  | Echo-only OpenBao handoff notice; no `.env` automation                                                                                | `setup-local.sh:301-306`                                                                                                                                                              |
| N15  | Tilt accepts exactly three modes; invalid mode rejected                                                                               | `Tiltfile:2-5`, `19`, `22-26`                                                                                                                                                         |
| N16  | Staging loads `overlays/staging` instead of `overlays/infra`, `allow_duplicates`; manual apply path                                   | `Tiltfile:28-34`, `63-68`; `infrastructure/kustomize/overlays/staging/kustomization.yaml:5-8`                                                                                         |
| N17  | Staging overlay = `../../base` + `../../infra`; `environment: staging` with `includeSelectors: false`; `newTag: staging` for all five | `infrastructure/kustomize/overlays/staging/kustomization.yaml:12-37`                                                                                                                  |
| N18  | Runtime images shared by fullstack and staging via `runtime_images()`                                                                 | `Tiltfile:260-330`, `336-342`, `374-377`                                                                                                                                              |
| N19  | Registry pin, node mirror, create-time-only caveat                                                                                    | `Tiltfile:13`; `infrastructure/scripts/k3d-registries.yaml:1-45`; `infrastructure/kustomize/infra/registry/registry.yaml:31`, `100`                                                   |
| N20  | pgtest Kaniko path, hook probe, gate, registry durability                                                                             | `Tiltfile:36-56`, `89-93`, `128-133`                                                                                                                                                  |
| N21  | Staging registers five app resources with **no** port-forwards                                                                        | `Tiltfile:371-384`                                                                                                                                                                    |
| N22  | Real Service names/ports for the five apps                                                                                            | `infrastructure/kustomize/base/gateway.yaml:59-70`; `core.yaml:56-66`; `signal.yaml:65-83`; `ai.yaml:54-64`; `ops.yaml:54-64`                                                         |
| N23  | Infra port-forwards still present in staging                                                                                          | `Tiltfile:87-258`                                                                                                                                                                     |
| N24  | pgtest 15432; durable 5432; RLS venue role                                                                                            | `Tiltfile:128-154`; `docs/house-rules.md:137-141`                                                                                                                                     |
| N25  | OpenBao 8200 forward; token delivery; 403/sealed/TLS triage                                                                           | `Tiltfile:156-174`; `infrastructure/scripts/openbao-status.sh:2-7`, `33-57`; `infrastructure/scripts/fetch-openbao-token.sh:72-89`; `docs/developer-setup.md:172-180`                 |
| N26  | `/healthz` and `/readyz` health contract; `/health` stale                                                                             | `apps/gateway/src/health/health.controller.ts:3-18`; `apps/gateway/src/main.ts:39`; `docs/developer-setup.md:86-87`                                                                   |
| N27  | `tilt down` data survival; staging overlay has no PVCs; observability ephemeral                                                       | `TKT-386:209`; `Tiltfile:58-62`; `infrastructure/kustomize/infra/README.md:63-85`, `129-137`                                                                                          |
| N28  | `--recreate` destructive                                                                                                              | `setup-local.sh:11`, `58-60`, `187-200`                                                                                                                                               |
| N29  | PVC delete consequences; OpenBao re-init rotates token; `--reset` escape hatch                                                        | `infrastructure/kustomize/infra/README.md:87-125`; `infrastructure/scripts/fetch-openbao-token.sh:29-39`, `104-110`                                                                   |
| N30  | Cleanup commands                                                                                                                      | `docs/developer-setup.md:312-320`                                                                                                                                                     |
| N31  | `--mtls` semantics                                                                                                                    | `setup-local.sh:14-15`, `91-93`, `124-126`, `242-245`                                                                                                                                 |
| N32  | `--observability` deprecated/no-op                                                                                                    | `setup-local.sh:13`, `61-62`, `120-122`                                                                                                                                               |
| N33  | Help and unknown-flag handling                                                                                                        | `setup-local.sh:66-104`, `106-147`                                                                                                                                                    |
| N34  | TKT-040 selector-safe label pattern                                                                                                   | `infrastructure/kustomize/overlays/staging/kustomization.yaml:18-25`; `infrastructure/kustomize/infra/kustomization.yaml:68-71`; `TKT-386:22` (R3)                                    |
| N35  | Go 1.26+ prerequisite for the `core` runtime                                                                                          | `apps/core/go.mod:3` (binding `go 1.26.0`); `apps/core/scripts/dev.sh:166-172` (best-effort version check warns below 1.25)                                                           |
| N36  | Staging = Docker image build + deploy; no local dev-service hot-reload loop; Tilt UI streams logs of deployed workloads               | `Tiltfile:267-330`; `Tiltfile:374-384`, `280-282`, `318-320`; `setup-local.sh:5-7`; `Tiltfile:386-402`                                                                                |
| N37  | Applying staging replaces dev workloads in place; shared cluster/data preserved; return via dev mode                                  | `infrastructure/kustomize/overlays/staging/kustomization.yaml:12-37`; `infrastructure/kustomize/overlays/dev/kustomization.yaml:7-38`, `28-38`; `Tiltfile:336-342`; `TKT-386:208-211` |
