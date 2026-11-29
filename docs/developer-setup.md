# Local Development Setup

Guide for setting up a local development environment using k3d + Tilt.

> For the current, canonical cluster setup and deploy procedure (Tilt modes, registry pin, PVC durability, OpenBao token handoff), see [Local k3d cluster setup and deploy](./local-k8s-setup-and-deploy.md).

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

### OpenBao (init-once, file custody, sidecar-owned loop, TKT-072)

OpenBao runs in server mode (single-node raft on the tilt-safe
`openbao-data` PVC) with init-once semantics and file-based custody. The
root token is generated ONCE at sidecar init into
`/openbao/unseal/openbao-init.json` (shares fate with raft data on the
same PVC) and stays stable across restarts — it changes only when the
`openbao-data` PVC is deleted and the next start re-inits.

Who does what:

- Pod-side — `openbao-init` sidecar owns the ENTIRE loop with the `bao`
  CLI only: init once iff uninitialized + key file absent → write the key
  file → auto-unseal every start → enable `transit/` + `secret/` (KVv2) if
  missing.
- Host-side — Tilt `openbao-token` (`fetch-openbao-token.sh`) copies the
  token key-file → `apps/core/.env` (`OPENBAO_TOKEN=` single line,
  `VAULT_TOKEN` left untouched); `setup-local.sh` step 8 is an echo-only
  pointer (`run openbao-status.sh…`, never writes `.env`, never prints the
  token); `openbao-status.sh` is the read-only fallback/debug surface
  (status + exact `export OPENBAO_TOKEN=…` line, writes nothing).

Lifecycle:

- First start: uninitialized + key file absent → the sidecar inits once
  (single-node Shamir 1×1), writes the key file, unseals, and enables
  `transit/` + `secret/` if missing; the host copies the token into
  gitignored `apps/core/.env` once the key file appears.
- Restart (pod restart): init is skipped (already initialized), the sidecar
  unseals from the key file automatically, already-enabled engines are
  skipped, `.env` is re-synced, and data is preserved — no manual init /
  unseal needed.
- `tilt down` → `tilt up`: the `openbao-data` PVC lives in
  `infrastructure/kustomize/data/` (outside Tilt's managed set), so it
  survives the cycle — same as a restart, no re-init. Stock image only: no
  Dockerfile, no `docker` invocation in setup.

Token arrival is async and Tilt-owned: `openbao-token` polls (~10 min)
and syncs `.env` when the key file appears, so the UI is never blocked.
Never commit `.env` — it holds live token material. Re-init happens ONLY
when the `openbao-data` PVC is deleted — the next start generates a NEW
token, so refresh `.env` (re-run `openbao-token` or copy the export line
from `openbao-status.sh`).

- `openbao-token` red in Tilt UI = sidecar loop failed. Check server +
  sidecar logs: `kubectl logs --namespace=csprng deploy/openbao --all-containers`.
- Symptom 403 pre-green (before `openbao-token` goes green) = token not
  yet copied. Fix: wait for green, or click re-run on `openbao-token` in
  the Tilt UI.
- Symptom 403 post-green (everywhere after green) = stale token after a
  re-init (happens only if the `openbao-data` PVC was deleted). Fix:
  re-run `openbao-token` in the Tilt UI (or copy the export line from
  `openbao-status.sh`) to refresh `OPENBAO_TOKEN`, then retry. Rule of
  thumb: pre-green → wait/fetch; post-green → refresh `.env`.
- Symptom sealed errors: the sidecar is still unsealing from the key file
  after a restart. Fix: wait a few seconds and retry — no manual unseal
  needed.
- Server log `tls: unknown certificate` from 127.0.0.1 = a CLIENT
  (in-pod or port-forwarded — almost always a host Go CLI or other HTTPS
  client without the dev CA) rejected the server cert — NOT server misconfig
  (server cert verified against the dev CA 2026-09-10). Fix is client-side:
  trust `infrastructure/certs/dev-ca.crt` (`BAO_CACERT`/`VAULT_CACERT` for
  the `bao` CLI, CA flag for HTTPS clients, system trust or `SSL_CERT_FILE`
  for Go) — never change server TLS for this. Note: `apps/core/env.example`
  carries no `OPENBAO_CACERT` entry (verified 2026-09-10), so point the
  client at the dev CA file directly.
- Symptom hard error "initialized but key file missing": raft data exists
  without `/openbao/unseal/openbao-init.json`. The keys are unrecoverable —
  the only copy is gone, and the sidecar rightly refuses to re-init over
  initialized raft data. Reset and let the sidecar re-init fresh:

  ```bash
  kubectl -n csprng scale deploy/openbao --replicas=0
  kubectl -n csprng delete pvc openbao-data
  sudo ./infrastructure/scripts/setup-local.sh
  ```

  Scale to zero first — it stops the Deployment recreating a deleted pod
  within seconds and hanging the PVC delete on its protection finalizer.

  After the deletes, re-run setup (above) to start fresh — the sidecar
  re-inits and the host re-syncs `OPENBAO_TOKEN` into `apps/core/.env`:
  re-init rotates the token. (`fetch-openbao-token.sh --reset` is the
  equivalent dev-only escape hatch — wipe of pod + PVC, then a fresh
  sidecar init; unchanged.)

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
