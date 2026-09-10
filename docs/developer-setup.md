# Local Development Setup

Guide for setting up a local development environment using k3d + Tilt.

## Prerequisites

- Docker (with Buildx)
- kubectl
- helm (optional — only to refresh vendored upstream renders per `infrastructure/kustomize/infra/README.md`; never invoked in the dev loop)
- k3d
- Tilt
- Go 1.23+
- Rust 1.81+
- Python 3.12+
- .NET 10 SDK

### Optional cluster tools

| Tool                 | Purpose                      |
| -------------------- | ---------------------------- |
| Lens                 | Kubernetes IDE (desktop GUI) |
| Kubernetes Dashboard | Web-based cluster UI         |
| k9s                  | Terminal-based cluster UI    |

## Quick Start

### 1. Create Cluster and Install Infra

```bash
sudo ./infrastructure/scripts/setup-local.sh
```

This creates a k3d cluster with:

- Percona Server for PostgreSQL 18 (operator + cluster, applied via Kustomize)
- NATS with JetStream (static manifest)
- Valkey 8 (in-memory cache, Redis-compatible)
- OpenBao (key management, dev mode)
- Kubernetes Dashboard (optional)

### 2. Build Container Images

```bash
# Build all images for linux/amd64
docker buildx bake -f infrastructure/docker-bake.hcl --load

# Or build for all platforms
docker buildx bake -f infrastructure/docker-bake.hcl
```

### 3. Deploy Runtimes

```bash
# Deploy dev overlay
kubectl apply -k infrastructure/kustomize/overlays/dev

# Check status
kubectl get pods -n csprng
```

### 4. Alternative: Use Tilt for Live Reload

```bash
tilt up
```

This provides:

- Live code reloading
- Unified logs
- Port forwards
- Resource status

## Verify Deployment

```bash
# Check all pods
kubectl get pods -n csprng

# Check services
kubectl get svc -n csprng

# Port forward to gateway
kubectl port-forward -n csprng svc/gateway 3000:80

# Test health endpoint
curl http://localhost:3000/health
```

## Cluster Tools

### Access Valkey

```bash
# Via CLI
kubectl exec -n csprng deploy/valkey -- valkey-cli

# Example commands
kubectl exec -n csprng deploy/valkey -- valkey-cli SET test "hello"
kubectl exec -n csprng deploy/valkey -- valkey-cli GET test
```

### Access PostgreSQL

```bash
# Get password
kubectl get secret -n csprng postgresql -o jsonpath='{.data.postgres-password}' | base64 -d

# Connect
kubectl exec -n csprng deploy/postgresql -- psql -U csprng
```

### OpenBao (init-once, TKT-072)

OpenBao runs in server mode (single-node raft on the tilt-safe
`openbao-data` PVC) with init-once semantics:

- First start: `operator init` runs (single-node Shamir 1×1), the unseal
  key + initial root token land in Secret `openbao-init`, and `transit/` +
  `secret/` (KVv2) are enabled.
- Restart (pod restart): init is skipped (already initialized), the sidecar
  unseals automatically, already-enabled engines are skipped, and data is
  preserved — no manual `operator init` / `unseal` needed.
- `tilt down` → `tilt up`: the `openbao-data` PVC lives in
  `infrastructure/kustomize/data/` (outside Tilt's managed set), so it
  survives the cycle — same as a restart, no re-init.

Root token: the source of truth is Secret `openbao-init`. The token
lands async via the Tilt-owned `openbao-token` resource
(`resource_deps=['openbao']`), which runs
`infrastructure/scripts/fetch-openbao-token.sh` — it polls the Secret up
to 10min and create-or-updates the single `OPENBAO_TOKEN=<token>` line in
gitignored `apps/core/.env` (`VAULT_TOKEN` left untouched). Never commit
`.env` — it holds live token material. `setup-local.sh` keeps only a
millisecond fast-path: Secret present → write now; absent → print a
pending notice and continue immediately (never gates Tilt UI, so the UI is
never blocked). On reruns with the Secret already present, the fast-path
writes the token synchronously.

- `openbao-token` red in Tilt UI = init failed. Check the sidecar logs:
  `kubectl logs --namespace=csprng -l app=openbao -c openbao-init`.
- Symptom 403s before `openbao-token` goes green = token not yet fetched.
  Fix: wait for green, or click re-run on `openbao-token` in the Tilt UI.
- Symptom 403 everywhere after green: stale token after a re-init (happens
  only if the `openbao-data` PVC was deleted). Fix: re-run
  `sudo ./infrastructure/scripts/setup-local.sh` (fast-path refreshes
  `OPENBAO_TOKEN`) or re-run `openbao-token` in the Tilt UI, then retry.
- Symptom sealed errors: the sidecar is still unsealing after a restart.
  Fix: wait a few seconds and retry — no manual unseal needed.

Note: live-cluster restart + tilt-cycle → no re-init, data-intact proof is
a user-verified follow-up (see TKT-072 Verification); not asserted here.

### Kubernetes Dashboard

```bash
# Access dashboard
kubectl port-forward -n kubernetes-dashboard svc/kubernetes-dashboard 8443:443
# Open: https://localhost:8443
```

### Lens (recommended GUI)

```bash
# Install Lens from https://k8slens.dev
# Add cluster: k3d-csprng (import from kubeconfig)
```

### k9s (terminal UI)

```bash
# Install: https://k9scli.io
k9s --context k3d-csprng
```

## Project Structure

```
infrastructure/
  dockerfiles/          # Dockerfiles for each runtime
    gateway.Dockerfile
    core.Dockerfile
    signal.Dockerfile
    ai.Dockerfile
    ops.Dockerfile
  kustomize/           # Kustomize overlays
    base/           # Base resources
      gateway.yaml
      core.yaml
      signal.yaml
      ai.yaml
      ops.yaml
      valkey.yaml
    overlays/dev/    # Dev overlay
    overlays/infra/  # Infra overlay (no Helm in dev)
    infra/           # Vendored + hand-written infra manifests (no Helm in dev)
      valkey/ nats/ openbao/ percona/ observability/
  scripts/
    setup-local.sh  # Cluster setup script
  docker-bake.hcl     # Multi-platform build config
Tiltfile            # Tilt dev config
```

## Runtime Ports

| Runtime | Port | URL                                       |
| ------- | ---- | ----------------------------------------- |
| gateway | 3000 | http://localhost:3000                     |
| core    | 8080 | http://localhost:8080                     |
| signal  | 8081 | http://localhost:8081                     |
| ai      | 8082 | http://localhost:8082                     |
| ops     | 8083 | http://localhost:8083                     |
| Valkey  | 6379 | localhost:6379 (via kubectl port-forward) |

## Troubleshooting

### Helm-to-Kustomize migration (first apply onto a cluster with Helm-installed infra)

If you previously installed infra via Helm on this cluster and now see
`spec.selector ... field is immutable` or `Forbidden: updates to statefulset
spec for fields other than 'replicas'...` errors, this is expected — Helm does
not set the `kubectl.kubernetes.io/last-applied-configuration` annotation that
`kubectl apply` needs for its three-way merge. The fix is `--force`:

```bash
sudo ./infrastructure/scripts/setup-local.sh --recreate   # first run only
```

`--force` replaces the Helm-created objects with kustomize-managed ones and
establishes the annotation for all subsequent non-forced applies. After the
first run, the cluster is fully Kustomize-native and subsequent runs need no
special flags.

Optional cleanup of stale Helm state after migration (harmless to run):

```bash
# Remove Helm release metadata (optional — these are just release records)
kubectl delete secret -l "owner=helm" -n csprng 2>/dev/null || true

# Remove any leftover "dev-"-prefixed objects from the old overlay
kubectl delete -k github.com/k8s-at-home/manifests/flux/infra/overlays/dev 2>/dev/null || true
```

### DB wiped after restart (`tilt down` / pod restart)

Cause: pre-TKT-071, Tilt managed the whole infra overlay including the
`postgres-data` PVC, so `tilt down` deleted the PVC along with everything
else and the next `tilt up` provisioned an empty volume (postgres entrypoint
ran `initdb`). The same wipe class hit every other stateful store Tilt
managed. `setup-local.sh --recreate` also wipes by design — it deletes the
cluster.

Fix status (TKT-071): `tilt down` is now safe — all PVCs live in
`infrastructure/kustomize/data/` (applied by `setup-local.sh`, never in
Tilt-managed kustomize), so Tilt cycles and pod restarts keep data.
`--recreate` is still destructive by design (opt-in only).

Recovery: if the DB is already empty, re-run the DB migrations
(`migrate up`) — they re-apply schemas onto the empty database.

Note: live-cluster `tilt down` → `tilt up` → data-present proof is a
user-verified follow-up (see TKT-071 Verification).

## Cleanup

```bash
# Delete cluster
k3d cluster delete csprng

# Remove infra (keeps the cluster)
kubectl delete -k infrastructure/kustomize/overlays/infra
```
