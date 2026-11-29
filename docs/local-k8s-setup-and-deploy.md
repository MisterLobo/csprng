# Local k3d Cluster: Setup and Deploy

Contributor guide for the current, working path from a clean machine to a healthy local deployment. Scope is the **local k3d cluster only** (`k3d-csprng`, namespace `csprng`); production deployment is out of scope.

**Tilt is the deploy path at this HEAD.** `setup-local.sh` provisions the cluster and data-plane infra, then hands off to Tilt. The older `docker buildx bake --load` + `kubectl apply -k infrastructure/kustomize/overlays/dev` flow in [developer-setup.md](./developer-setup.md) is historical — see [Source notes](#source-notes) N1.

> Every command below is for **the user to run**. Automation agents must not run cluster or service commands (`kubectl`, `k3d`, `tilt`, `helm`, `docker`, port-forwards) under house rule 5.

## Prerequisites

| Tool                 | Why it is needed                                                                                                                       |
| -------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| Docker (with Buildx) | Backing engine for k3d nodes and Tilt image builds                                                                                     |
| `kubectl`            | Cluster inspection; used by the setup script for its applies                                                                           |
| `helm`               | **Optional** — only to refresh vendored upstream renders per `infrastructure/kustomize/infra/README.md`; never invoked in the dev loop |
| k3d                  | Local cluster plus the in-cluster registry                                                                                             |
| Tilt                 | Deploy/watch path; `setup-local.sh` execs into it and refuses to run it as root                                                        |
| Go 1.23+             | `core` runtime and native host dev                                                                                                     |
| Rust 1.81+           | `signal` runtime                                                                                                                       |
| Python 3.12+         | `ai` runtime                                                                                                                           |
| .NET 10 SDK          | `ops` runtime                                                                                                                          |

Optional GUI/terminal viewers: Lens (IDE), Kubernetes Dashboard (web UI) and k9s (terminal UI). The Dashboard is **not** provisioned by `setup-local.sh`; it is only a host-side access convenience (N2).

## 1. Canonical setup (fullstack default)

```bash
sudo ./infrastructure/scripts/setup-local.sh
```

Run it via `sudo` as a normal user: under sudo the script re-execs Tilt as `$SUDO_USER` and refuses to hand off if no non-root invoking user exists (N3). The script may be invoked from any CWD; it resolves the repo root itself.

What it does, in the order it prints (`[1/9]` … `[6/9]`, then `[6b/9]`, `[8/9]`, `[9/9]` — there is no step 7 label):

1. **Ensure the k3d cluster.** Creates `csprng` (override with `CLUSTER_NAME`) with `--registry-create localhost:5000`, `--registry-config infrastructure/scripts/k3d-registries.yaml`, load-balancer ports `80:80` and `443:443`, and `--k3s-arg` disables for `traefik` and `metrics-server`. A healthy existing cluster is reused; creation/deletion happens only with `--recreate` (N4).
2. **Wait for the cluster, pin the context, share kubeconfig.** Runs `kubectl cluster-info`, pins current-context to `k3d-csprng`, and merges the kubeconfig into the invoking (non-root) user's `~/.kube/config` so plain, non-sudo `kubectl` and Tilt target the right cluster (N5).
3. **Namespace.** Applies `infrastructure/kustomize/infra/namespace.yaml` (`csprng`) (N6).
4. **Persistent data volumes.** Applies `infrastructure/kustomize/data` with a **plain** `kubectl apply -k` — never `--force`. These PVCs live **outside Tilt** so `tilt down` cannot delete them; re-applying an identical name/namespace/spec is a server-side no-op (N7).
5. **TLS certs.** Calls `infrastructure/scripts/generate-certs.sh` (with `--mtls` when requested). All infra services use server TLS; `--mtls` additionally mints per-service client certs. Cert generation is guarded on the durable set in `infrastructure/certs` (N8).
6. **Core infra overlay.** Applies `infrastructure/kustomize/overlays/infra` with `--force` — needed when migrating from Helm or when live objects were created by a prior kustomize run with different transforms. The overlay brings up the registry, Percona Postgres, the `pgtest` venue, Valkey, NATS/NUI, OpenBao, SeaweedFS, pgAdmin, Temporal and the observability stack (N9).
   6b. **Non-blocking role/extension re-assert.** If `deploy/postgres` reports a ready replica, it pipes the same idempotent `role-init.sql` and `ext-init.sql` used by the ConfigMap init mounts into the live database. If postgres is **not** ready (for example `ImagePullBackOff` while the registry is still empty), both re-asserts are **deferred, never failed**, and setup continues to the Tilt handoff. Re-run setup after Tilt reports postgres Ready to complete them (N10).
7. **OpenBao token handoff notice.** Echo-only: run `infrastructure/scripts/openbao-status.sh` and export the token as shown. No automation writes `.env` here, ever (N11).
8. **Hand off to Tilt.** From the repo root, `exec tilt up -- --mode=<mode>` as the invoking non-root user (`runuser`/`sudo -u`, with the user's HOME and Docker socket). Tilt blocks by design and replaces the script (N3).

## 2. Modes and flags

The mode flags select **only** the Tilt handoff mode; cluster provisioning is identical in every mode. Dev always runs through Tilt — there is no skip-Tilt path (N12).

| Mode                  | `setup-local.sh` flag | Equivalent direct Tilt invocation | Behavior                                                                                                                            |
| --------------------- | --------------------- | --------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| `fullstack` (default) | none                  | `tilt up -- --mode=fullstack`     | Tilt watch-builds runtime images into k8s and loads `overlays/infra` + `base`                                                       |
| `infra-only`          | `--infra-only`        | `tilt up -- --mode=infra-only`    | Infra in k8s; apps run natively on the host through localhost port-forwards via `apps/*/scripts/dev.sh`. Tilt builds no app images. |
| `staging`             | `--staging`           | `tilt up -- --mode=staging`       | Staging overlay on this **same** local cluster; five app resources in the Tilt UI                                                   |

Recommended manual equivalents, if you provision separately and launch Tilt yourself:

```bash
tilt up -- --mode=fullstack
tilt up -- --mode=infra-only
tilt up -- --mode=staging
```

Rules and other flags:

- `--staging` and `--infra-only` are **mutually exclusive** — combining them exits with code 2 before any cluster command runs (N13).
- `fullstack` is the default when neither mode flag is given; Tilt itself rejects any other `--mode` value (N14).
- `--recreate` is **destructive**: deletes the existing cluster first, then creates it fresh. Omitting it reuses a healthy cluster (N4).
- `--mtls` enables mutual TLS (services verify peers' certificates). TLS is always enabled; mTLS takes longer to start (N15).
- `--observability` is **deprecated / a no-op** — Loki, Tempo, Mimir and Grafana are always on (N16).
- `-h` / `--help` prints usage and exits; an unknown flag exits with code 2 (N17).

For `infra-only`, start each app you need from its own script in a separate shell, for example `apps/core/scripts/dev.sh` (HTTP 8080, gRPC 50051, health at `http://localhost:8080/healthz`) or `apps/gateway/scripts/dev.sh` (PORT 3001), `apps/signal/scripts/dev.sh` (8081), `apps/ai/scripts/dev.sh` (8082), `apps/ops/scripts/dev.sh` (8083). These scripts default to the localhost infra port-forwards listed below and are the documented host-side path for that mode (N18).

## 3. How deployment works (Tilt)

- **Registry rewrite.** `default_registry(host='localhost:5000', host_from_cluster='10.43.109.94:5000')` rewrites each `localhost:5000/csprng/...` image ref declared by `docker_build` to the **pinned in-cluster ClusterIP** `10.43.109.94:5000` for kubelet pulls. The k3d node cannot resolve `*.svc.cluster.local` and defaults to HTTPS, so image refs use the IP directly; `k3d-registries.yaml` installs the matching insecure HTTP mirror on the node (N19).
- **Image builds.** `docker_build` declarations cover `gateway`, `core`, `signal`, `ai` and `ops`, with `only:` path filters. `gateway` and `ai` use `live_update` (`sync(..., /app/src)`); the others rebuild the image on source change (N20).
- **Manifests.** `fullstack` and `infra-only` load `overlays/infra`; `staging` loads `overlays/staging` **instead** (that overlay already contains base + infra — the two are never loaded together); `fullstack` additionally loads `base` (N21).
- **pgtest image hook.** The `pgtest` database image is **not** built by Tilt. It is built in-cluster by a Kaniko Job pushing to `10.43.109.94:5000/csprng/pgtest:latest`. The `pgtest-image` local resource runs `ensure-pgtest-image.sh`: it probes `/v2/csprng/pgtest/manifests/latest`, does nothing on HTTP 200, and only on 404 creates/updates the ConfigMap and recreates the Job. `postgres` gates on `pgtest-image` through `resource_deps`, so it is not expected to pull until the image exists. The registry itself is PVC-backed: it survives pod/Tilt/node restarts but **not** cluster deletion — a fresh cluster binds an empty registry, hence the hook (N22).
- **Supporting local resources.** `pgtest-kaniko-logs` is a read-only log watcher with no gate; `postgres-role-status` is a read-only role/owner drift check gated on postgres; `openbao-token` copies the token to `.env` and deliberately has **no** `resource_deps` because waiting on the seal-gated `openbao` workload would deadlock the handoff (N23).

## 4. Port-forwards and endpoints

Tilt supplies these host endpoints; all live in namespace `csprng`.

| Component          | Host endpoint                                    | Mode / note                                    | Source |
| ------------------ | ------------------------------------------------ | ---------------------------------------------- | ------ |
| postgres (durable) | `localhost:5432`                                 | all Tilt modes                                 | N24    |
| pgtest (RLS venue) | `localhost:15432`                                | all Tilt modes; disposable                     | N24    |
| openbao            | `localhost:8200`                                 | all Tilt modes                                 | N25    |
| valkey             | `localhost:6379`, `localhost:6380`               | all Tilt modes (6380 is TLS)                   | N26    |
| nats               | `localhost:4222`                                 | all Tilt modes                                 | N27    |
| nui                | `localhost:31311`                                | all Tilt modes                                 | N27    |
| pgadmin            | `localhost:5050` → container `:80`               | all Tilt modes                                 | N28    |
| coturn-proof       | `localhost:3479`                                 | proof pod                                      | N29    |
| temporal           | `localhost:7233`                                 | all Tilt modes                                 | N30    |
| temporal-web       | `localhost:8088`, `localhost:8443`               | all Tilt modes                                 | N30    |
| seaweedfs          | `localhost:8333` (S3), `localhost:9333` (master) | all Tilt modes                                 | N31    |
| otel-collector     | `localhost:4317`                                 | all Tilt modes (OTLP)                          | N32    |
| grafana            | `localhost:3030` → container `:3000`             | all Tilt modes                                 | N33    |
| coturn             | `localhost:3478`                                 | `infra-only` only                              | N34    |
| gateway            | `localhost:3000`                                 | `fullstack` only                               | N35    |
| core               | `localhost:8080`                                 | `fullstack` only (also native in `infra-only`) | N35    |
| signal             | `localhost:8081`, `localhost:33001`              | `fullstack` only                               | N35    |
| ai                 | `localhost:8082`                                 | `fullstack` only                               | N35    |
| ops                | `localhost:8083`                                 | `fullstack` only                               | N35    |

In `staging`, the app resources are declared without Tilt port-forwards; use `kubectl port-forward` yourself if you need host access (N36).

> **RLS venue warning — 15432, never 5432.** `pgtest` is a throwaway Postgres on an `emptyDir`; recreating its pod is a full reset. Its `csprngtest_app` role is `NOSUPERUSER NOBYPASSRLS`, which is what makes it a real RLS venue — PostgreSQL does not evaluate RLS policies for superuser or `BYPASSRLS` roles. Point the suite at it with `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:<dev-password>@localhost:15432/csprngtest?sslmode=disable`. A silent fallback to 5432 runs isolation tests against the durable cluster as a privileged role and asserts nothing (N37).

## 5. Verify

```bash
kubectl config current-context        # expect: k3d-csprng
kubectl get pods -n csprng            # all infra workloads Running/Ready
kubectl get svc -n csprng

# fullstack gateway (read-only health probes)
curl -sS http://localhost:3000/healthz   # expect: ok
curl -sS http://localhost:8080/healthz   # core; native host in infra-only: ok
```

The platform health paths are `/healthz` and `/readyz` (both return `ok`), mounted without the global `api` prefix; `/health` in the older doc is stale (N38).

**OpenBao token handoff.** The token is delivered manually, never written to a committed file:

```bash
infrastructure/scripts/openbao-status.sh
```

That script is read-only: it prints `Initialized` / `Sealed` state and, once the key file exists, its final line is `export OPENBAO_TOKEN=<token>` — copy that export into your own shell. Separately, the Tilt `openbao-token` local resource runs `fetch-openbao-token.sh`, which overwrites a single `OPENBAO_TOKEN=<token>` entry in gitignored `apps/core/.env` (mode 600) once the key file appears; it never prints the token. `setup-local.sh` only prints a pointer. **Never commit `.env`** (N11, N39).

## 6. Idempotence vs destructive operations

| Operation                                                               | Safe to repeat?                     | Effect / sanctioned recovery                                                                                                                                                                                                                                    |
| ----------------------------------------------------------------------- | ----------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `sudo ./infrastructure/scripts/setup-local.sh` (no `--recreate`)        | **Yes**                             | Reuses a healthy cluster; kubeconfig share re-merges; PVC apply is a no-op; cert generation skips when the durable cert set is complete; overlay `--force` apply is declarative/idempotent (N4, N7, N8).                                                        |
| `tilt down` / `tilt up`                                                 | **Yes, for data**                   | Tilt deletes only what it applies. All PVCs live in `kustomize/data` outside Tilt, so databases/state survive. Observability uses `emptyDir` and is ephemeral by design (N40).                                                                                  |
| `kubectl apply -k infrastructure/kustomize/overlays/infra` / `.../data` | **Yes**                             | Identical name/namespace/spec → server-side no-op; PVCs are applied plain, never `--force` (N7).                                                                                                                                                                |
| `--recreate`                                                            | **NO — destructive**                | Deletes the cluster first. k3d local-path PVC data and the registry cache are gone; the fresh cluster binds an empty registry and the Kaniko hook repopulates the pgtest image. OpenBao re-inits with a **new** token — re-sync `OPENBAO_TOKEN` (N4, N22, N41). |
| Deleting a PVC from `kustomize/data`                                    | **NO — destructive**                | Wipes the bound volume. If Postgres data is gone, re-run the DB migrations (`migrate up`) to re-apply schemas onto the empty database (N7, N42).                                                                                                                |
| Deleting the `openbao-data` PVC                                         | **NO — destructive, rotates token** | Raft data and the key file share fate; the next start re-inits and generates a new token. Refresh the handoff by re-running the Tilt `openbao-token` resource or copying the `openbao-status.sh` export line (N41).                                             |

**OpenBao unrecoverable-key recovery** (`initialized but key file missing`): the keys are gone and the sidecar refuses to re-init over initialized raft data. Scale to zero **first** so the Deployment stops recreating a deleted pod and hanging the PVC delete on its protection finalizer, then re-run setup:

```bash
kubectl -n csprng scale deploy/openbao --replicas=0
kubectl -n csprng delete pvc openbao-data
sudo ./infrastructure/scripts/setup-local.sh
```

The sidecar re-inits fresh and the host re-syncs `OPENBAO_TOKEN`; re-init rotates the token. `fetch-openbao-token.sh --reset` is the equivalent dev-only wipe-and-reinit escape hatch (N43).

**Helm-to-Kustomize first apply.** If you see `spec.selector ... field is immutable` or `Forbidden: updates to statefulset spec ...`, that is the expected Helm-annotation gap — the first Kustomize apply needs `--force`. Step 6 already applies the infra overlay with `--force`; on a badly drifted cluster the documented first-run alternative is `sudo ./infrastructure/scripts/setup-local.sh --recreate`. After the first successful apply, subsequent runs need no special flag (N9, N44).

## 7. Cleanup

```bash
# Delete the whole cluster (destructive: local-path PVC data goes with it)
k3d cluster delete csprng

# Remove infra but keep the cluster
kubectl delete -k infrastructure/kustomize/overlays/infra
```

Do **not** casually run `kubectl delete -k infrastructure/kustomize/data` — those are the durable PVCs and deleting them destroys the data (N7, N45).

## 8. Troubleshooting

- **Image pull failures / `ImagePullBackOff` with DNS or HTTPS errors.** The k3d node cannot resolve `*.svc.cluster.local` and defaults to HTTPS. Image refs must use the pinned `10.43.109.94:5000` ClusterIP, with the node-side insecure mirror from `k3d-registries.yaml`. `--registry-config` applies **only at `k3d cluster create` time**: an existing cluster does not pick up a changed mirror until the next `--recreate`, or until a user manually applies the same mirror stanza to the node and restarts k3s/containerd (root-owned path — user-run, not agent-run). Keep the mirror endpoint in sync with the pinned ClusterIP in `registry/registry.yaml` (N19, N46).
- **`pgtest` pod in `ImagePullBackOff` on a fresh cluster.** Expected until the registry is repopulated: the registry PVC is durable across pod/Tilt/node restarts but not cluster deletion. Wait for the `pgtest-image` Tilt resource to probe the registry and let the Kaniko Job rebuild; `postgres` is deliberately gated behind it. Setup's step 6b defers the role/extension re-asserts during this window — re-run setup once postgres is Ready (N10, N22).
- **OpenBao sealed / 403 on first bring-up.** Sealed errors right after a restart mean the sidecar is still unsealing from the key file — wait a few seconds and retry. A 403 **before** `openbao-token` goes green means the token has not been copied yet: wait or re-run that Tilt resource. A 403 **after** green means a stale token following a PVC-delete re-init: refresh `OPENBAO_TOKEN` from `openbao-status.sh` (or re-run `openbao-token`) and retry (N39, N43).
- **`tls: unknown certificate` from `127.0.0.1`.** This is a _client_ rejecting the server cert (typically a host CLI without the dev CA), not server misconfiguration. Trust `infrastructure/certs/dev-ca.crt` via the client's CA setting — never change server TLS for this (N39).
- **RLS tests "pass" but prove nothing.** They are pointed at 5432 (durable/superuser) instead of the 15432 `pgtest` venue. Re-point `CSPRNG_RLS_TEST_DATABASE_URL` at 15432 (N37).
- **Tilt refuses to start under `sudo`.** Run setup via `sudo` as a normal user so an invoking `$SUDO_USER` exists, or launch Tilt yourself from the repo root as that user (N3).

## Source notes

Material claims above map to these files at HEAD. Path-only anchors are relative to the repo root.

| Note | Claim                                                                 | Source                                                                                                                                                                             |
| ---- | --------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| N1   | Tilt is the deploy path; older buildx/overlay flow is stale           | `Tiltfile:1-13`; `docs/developer-setup.md:41-65`; ticket `TKT-420` §Goal/Background                                                                                                |
| N2   | Prerequisites and optional GUI tools                                  | `docs/developer-setup.md:5-23`                                                                                                                                                     |
| N3   | Canonical sudo command; Tilt handoff as non-root; refuses root        | `infrastructure/scripts/setup-local.sh:1-16`, `308-357`                                                                                                                            |
| N4   | Cluster create flags; reuse vs `--recreate` delete-first              | `setup-local.sh:11-12`, `51-52`, `172-200`                                                                                                                                         |
| N5   | Wait, context pin, kubeconfig sharing with `$SUDO_USER`               | `setup-local.sh:202-228`                                                                                                                                                           |
| N6   | Namespace apply                                                       | `setup-local.sh:230-232`                                                                                                                                                           |
| N7   | `kustomize/data` PVCs outside Tilt; plain apply; no-op reruns         | `setup-local.sh:234-240`; `infrastructure/kustomize/data/kustomization.yaml:1-21`; `infrastructure/kustomize/infra/README.md:63-85`                                                |
| N8   | Cert generation via `generate-certs.sh`, `--mtls`, guarded rerun      | `setup-local.sh:242-245`; `infrastructure/scripts/generate-certs.sh:1-13`, `55-83`                                                                                                 |
| N9   | Infra overlay applied with `--force`; Helm migration rationale        | `setup-local.sh:24-32`, `247-251`; `docs/developer-setup.md:265-280`                                                                                                               |
| N10  | Non-blocking role/extension re-assert; deferral on postgres not Ready | `setup-local.sh:253-299`                                                                                                                                                           |
| N11  | Echo-only OpenBao handoff notice; no `.env` automation                | `setup-local.sh:301-306`                                                                                                                                                           |
| N12  | Mode flags only select Tilt handoff; no skip-Tilt path                | `setup-local.sh:18-22`, `54-63`, `156-163`                                                                                                                                         |
| N13  | `--staging` / `--infra-only` mutual exclusion (exit 2)                | `setup-local.sh:149-154`                                                                                                                                                           |
| N14  | Default mode; invalid mode rejected by Tilt config                    | `setup-local.sh:156-163`; `Tiltfile:22-26`                                                                                                                                         |
| N15  | `--mtls` semantics                                                    | `setup-local.sh:14-15`, `91-93`, `124-126`, `242-245`                                                                                                                              |
| N16  | `--observability` deprecated/no-op                                    | `setup-local.sh:13`, `61-62`, `88-90`, `120-122`                                                                                                                                   |
| N17  | Help and unknown-flag handling                                        | `setup-local.sh:66-104`, `106-147`                                                                                                                                                 |
| N18  | Native host dev scripts and their ports                               | `apps/core/scripts/dev.sh:3-9`, `33-49`; `apps/gateway/scripts/dev.sh:3-6`, `29-30`; `apps/signal/scripts/dev.sh:39-40`; `apps/ai/scripts/dev.sh:42`; `apps/ops/scripts/dev.sh:39` |
| N19  | Registry pin, node mirror, create-time-only caveat                    | `Tiltfile:13`; `infrastructure/scripts/k3d-registries.yaml:4-45`; `infrastructure/kustomize/infra/registry/registry.yaml:31`, `100`                                                |
| N20  | Runtime image builds and live_update                                  | `Tiltfile:260-330`                                                                                                                                                                 |
| N21  | Overlay loading per mode                                              | `Tiltfile:28-34`, `63-68`, `336-342`, `374-384`                                                                                                                                    |
| N22  | pgtest Kaniko path, hook probe, gate, registry durability             | `Tiltfile:36-56`, `89-93`, `128-133`                                                                                                                                               |
| N23  | Supporting local resources and openbao-token deadlock rationale       | `Tiltfile:95-126`, `161-182`                                                                                                                                                       |
| N24  | Postgres 5432; pgtest 15432 port-forwards                             | `Tiltfile:128-154`                                                                                                                                                                 |
| N25  | OpenBao 8200 forward                                                  | `Tiltfile:156-160`                                                                                                                                                                 |
| N26  | Valkey 6379/6380 forward                                              | `Tiltfile:184-188`                                                                                                                                                                 |
| N27  | NATS 4222; NUI 31311                                                  | `Tiltfile:190-200`                                                                                                                                                                 |
| N28  | pgAdmin `5050:80`                                                     | `Tiltfile:202-206`                                                                                                                                                                 |
| N29  | coturn-proof 3479                                                     | `Tiltfile:208-213`                                                                                                                                                                 |
| N30  | Temporal 7233; temporal-web 8088/8443                                 | `Tiltfile:215-226`                                                                                                                                                                 |
| N31  | SeaweedFS 8333/9333                                                   | `Tiltfile:228-233`; `infrastructure/kustomize/infra/README.md:35-40`                                                                                                               |
| N32  | OTLP collector 4317                                                   | `Tiltfile:241-247`                                                                                                                                                                 |
| N33  | Grafana `3030:3000`                                                   | `Tiltfile:254-258`                                                                                                                                                                 |
| N34  | coturn 3478 in `infra-only`                                           | `Tiltfile:386-402`                                                                                                                                                                 |
| N35  | App port-forwards in `fullstack`                                      | `Tiltfile:344-368`                                                                                                                                                                 |
| N36  | Staging app resources have no forwards                                | `Tiltfile:379-384`                                                                                                                                                                 |
| N37  | RLS venue role, 15432 rule, `CSPRNG_RLS_TEST_DATABASE_URL`            | `Tiltfile:135-150`; `docs/house-rules.md:137-141`                                                                                                                                  |
| N38  | `/healthz` and `/readyz` health contract                              | `apps/gateway/src/health/health.controller.ts:3-18`; `apps/core/scripts/dev.sh:6`, `48`; `docs/developer-setup.md:86-87` (stale `/health`)                                         |
| N39  | OpenBao status script, token delivery, 403/sealed/TLS error triage    | `infrastructure/scripts/openbao-status.sh:2-7`, `32-57`; `docs/developer-setup.md:122-178`                                                                                         |
| N40  | `tilt down` data survival; PVC rule; observability ephemeral          | `Tiltfile:58-62`; `infrastructure/kustomize/infra/README.md:63-85`, `129-137`                                                                                                      |
| N41  | PVC delete consequences; OpenBao re-init rotates token                | `infrastructure/kustomize/infra/README.md:87-125`; `setup-local.sh:187-200`                                                                                                        |
| N42  | Re-run migrations after DB wipe                                       | `docs/developer-setup.md:292-310`                                                                                                                                                  |
| N43  | OpenBao unrecoverable-key recovery; `--reset` escape hatch            | `docs/developer-setup.md:179-197`; `infrastructure/scripts/fetch-openbao-token.sh:27-39`, `104-110`                                                                                |
| N44  | Helm migration remedy recorded                                        | `docs/developer-setup.md:265-280`                                                                                                                                                  |
| N45  | Cleanup commands                                                      | `docs/developer-setup.md:312-320`                                                                                                                                                  |
| N46  | Existing-cluster node mirror application; IP sync rule                | `infrastructure/scripts/k3d-registries.yaml:25-35`; `setup-local.sh:40-49`                                                                                                         |
