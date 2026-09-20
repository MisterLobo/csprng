# Infra-core manifests (Kustomize, no Helm in dev)

Static manifests for the dev infrastructure core: NATS, Valkey, OpenBao,
and Percona Operator for PostgreSQL. Applied via Kustomize
(`kubectl apply -k`, Tilt `k8s_yaml(kustomize(...))`) — no `helm`
invocation in the dev loop.

- `namespace.yaml` — `csprng` Namespace (pattern copy of
  `infrastructure/kustomize/base/namespace.yaml`).
- `kustomization.yaml` — overlay entrypoint: resource order
  (namespace, valkey, nats, openbao, percona crds→operator→cluster→alias,
  observability loki→tempo→mimir→grafana), `namespace: csprng`,
  `environment: dev` labels, `grafana-admin` secretGenerator (hash disabled —
  the Grafana Deployment references the literal secret name).
- `valkey/valkey.yaml` — hand-written from
  `infrastructure/kustomize/base/valkey.yaml`, plus keyspace events,
  rename-command guards, pod security context, ServiceAccount.
- `nats/nats.yaml` — hand-written single-node NATS + JetStream
  (JetStream file store at `/data` is PVC-backed via `../data/`; see
  Storage below).
- `openbao/openbao.yaml` — hand-written OpenBao server (dev only,
  single-node raft; raft data + `/openbao/unseal/openbao-init.json` key file
  share fate on the tilt-safe `openbao-data` PVC via `../data/` — see
  Storage below; stock `openbao/openbao:2.6.2` image for server + sidecar
  (no Dockerfile, no `docker` invocation in setup); `openbao-init` sidecar
  owns the ENTIRE loop with the `bao` CLI only (init once iff uninitialized
  and keyless → key file → auto-unseal every start → `transit/` + `secret/`
  (KVv2) enable-if-missing); host never inits/unseals/enables — Tilt
  `openbao-token` (`fetch-openbao-token.sh`) copies key-file → `.env`,
  setup prints a pointer notice only (echo-only, never writes `.env`);
  `openbao-status.sh` is the read-only fallback/debug surface; `--reset`
  unchanged. Dev-only posture — the key file holds live unseal +
  root-token material on the volume, do not promote to prod as-is (no HA,
  no KMS auto-unseal).
- `seaweedfs/seaweedfs.yaml` — hand-written single-replica SeaweedFS
  (master + volume + filer + S3 gateway in one Deployment, ADR-010);
  ClusterIP Services `seaweedfs-s3:8333` + `seaweedfs-master:9333`;
  S3 endpoint `http://localhost:8333` (path-style, region `us-east-1`),
  keys from `SEAWEEDFS_ACCESS_KEY` / `SEAWEEDFS_SECRET_KEY`;
  volume store is PVC-backed via `../data/` (see Storage below).
- `percona/crds.yaml` — vendored verbatim copy of the pg-operator chart
  `crds/crd.yaml` (hand-writing operator CRDs risks subtle breakage).
- `percona/operator.yaml` — vendored `pg-operator` chart render
  (post-processed: `namespace:` fields, `# Source:` comments and
  release-tracking labels removed, `managed-by` set to `kustomize`).
- `percona/cluster.yaml` — vendored `pg-db` chart render with
  `infrastructure/helm/postgres-values.yaml`.
- `percona/postgresql-alias.yaml` — hand-written ExternalName
  `postgresql` → `postgresql-pg-db-primary:5432` (keeps the historic host
  working with zero app changes; see TKT-038 decision log).
- `observability/loki.yaml`, `tempo.yaml` — vendored chart renders
  (post-processed: `# Source:` comments and `namespace:` fields stripped).
- `observability/mimir.yaml` — hand-written single-binary Mimir (no such
  upstream chart; see file header).
- `observability/grafana.yaml` — vendored chart render (same
  post-processing); admin credentials come from the `grafana-admin`
  secretGenerator (`observability/grafana-admin.env`), not baked in.

Conventions: no `namespace:` fields in manifests (the consuming
kustomization owns the namespace), no `namePrefix` assumptions, bare
Service names (`valkey`, `nats`, `openbao`), no plaintext secrets.

## Storage: what survives `tilt down` (TKT-071)

Rule: ALL PVCs live in `infrastructure/kustomize/data/` (`namespace:
csprng`, never referenced by Tilt), applied once by `setup-local.sh`
(plain `kubectl apply -k`, idempotent) after the namespace step and before
the overlay. Never add a PVC to Tilt-managed kustomize (`overlays/infra`,
`infra/`, `infra/observability`, `base/`): Tilt deletes everything it
applies on `tilt down`, so a PVC inside its set is wiped with it, and the
next `tilt up` provisions an empty volume. Workloads in the Tilt set keep
only `claimName:` references to the `data/` claims.

Per-service survival (TKT-071 inventory):

| Service       | Store (TKT-071)                          | Survives `tilt down`? | Survives pod restart? | Why                                         |
| ------------- | ---------------------------------------- | --------------------- | --------------------- | ------------------------------------------- |
| postgres      | PVC `postgres-data` 5Gi (`data/`)        | Yes                   | Yes                   | PVC outside Tilt set; same `claimName`      |
| pgadmin       | PVC `pgadmin-data` 128Mi (`data/`)       | Yes                   | Yes                   | Same as above                               |
| nats          | PVC `nats-data` 1Gi (`data/`, `/data`)   | Yes                   | Yes                   | Was `emptyDir`; now PVC-backed              |
| seaweedfs     | 3× PVCs (`data/`, master/volume/filer)   | Yes                   | Yes                   | Were `emptyDir`s; now PVC-backed            |
| valkey        | PVC `valkey-data` 1Gi (`data/`, `/data`) | Yes                   | Yes                   | `dir /data` + `appendonly yes`; AOF replays |
| temporal      | None (stateless; state in postgres)      | Yes                   | Yes                   | Via `postgres-data`                         |
| openbao       | PVC `openbao-data` 10Gi (`data/`)        | Yes                   | Yes                   | Raft + key file share fate; unseal at start |
| observability | `emptyDir` (opt-in stack)                | No                    | No                    | Excluded, documented ephemeral (see below)  |

OpenBao init-once (TKT-072, file custody, sidecar-owned loop):
`openbao.yaml` runs a server-mode OpenBao (single-node raft file storage on
the tilt-safe `openbao-data` PVC in `data/`). Custody is file-based: the
unseal key + root token live in `/openbao/unseal/openbao-init.json` on the
same PVC, so raft data and key material share fate — deleting the PVC
re-inits with a NEW token (refresh `OPENBAO_TOKEN` in gitignored
`apps/core/.env` by re-running the Tilt `openbao-token` resource or copying
the export line from `openbao-status.sh`). Both containers run the stock
`openbao/openbao:2.6.2` image (no Dockerfile, no custom image, no `docker`
invocation anywhere in setup). Who does what: pod-side — `openbao-init`
sidecar owns the ENTIRE loop with the `bao` CLI only (init once iff
uninitialized and keyless → write key file → auto-unseal every start →
`transit/` + `secret/` (KVv2) enable-if-missing); host-side — Tilt
`openbao-token` (`fetch-openbao-token.sh`) copies key-file → `.env`
(`OPENBAO_TOKEN=` single line), `setup-local.sh` step 8 is an echo-only
pointer (`run openbao-status.sh…`, never writes `.env`, never prints the
token), `openbao-status.sh` is the read-only fallback/debug surface. The
root token is generated ONCE at sidecar init into the key file and stays
stable across restarts; it changes only when the `openbao-data` PVC is
deleted and the next start re-inits. Lifecycle: first start (uninitialized +
keyless) → sidecar inits once, writes the key file, unseals, enables if
missing, host copies token to `.env`; restart → init skipped, sidecar
unseals from the key file, present engines skipped, `.env` re-synced;
`tilt down`/`up` is the same as a restart (PVC outside the Tilt set). Error
reading: on sealed, wait for the sidecar to finish unsealing from the key
file and retry; on uninitialized, expect the sidecar init path; on
unreachable, check the server and network; on initialized data with a
missing key file, the flow hard-fails (the keys are unrecoverable — the
only copy is gone; recover with `kubectl -n csprng scale deploy/openbao
--replicas=0` then `kubectl -n csprng delete pvc openbao-data`, re-run
setup, and the sidecar re-inits while the host re-syncs `.env` since re-init
rotates the token; scale to zero first — it stops the Deployment recreating
a deleted pod within seconds and hanging the PVC delete on its protection
finalizer; `fetch-openbao-token.sh --reset` is the equivalent dev-only wipe
plus fresh-sidecar-init path, unchanged). 403s split pre-green (token not yet
copied — wait for / re-run Tilt `openbao-token`) vs post-green (stale token
after a PVC-delete re-init — refresh `OPENBAO_TOKEN` in `apps/core/.env`).
Dev-only single-node posture — the key file is plaintext key material on a
dev volume, do not promote to prod as-is (no HA, no KMS auto-unseal).
Live-cluster pod-restart + `tilt down`/`up` → no re-init, data-intact proof
is a user-verified follow-up (see TKT-072 Verification); not asserted here.

Observability exclusion: the opt-in stack (`observability/`, plus the
fullstack-mode `k8s_yaml` in the Tiltfile) stays `emptyDir` everywhere
(loki `storage` + `tmp`, tempo `storage`, mimir `storage`, grafana
`storage`; see `mimir.yaml` header). Metrics/logs loss is acceptable dev
posture — out of scope for TKT-071.

Notes: `--recreate` deletes the cluster and is destructive by design (not
covered by this rule). Live-cluster `tilt down` → `tilt up` → data-present
proof is a user-verified follow-up (see TKT-071 Verification).

## Dev Postgres data location + host-restart survival (TKT-085)

Datadir: PVC `postgres-data` 5Gi (`infrastructure/kustomize/data/`),
mounted at `/var/lib/postgresql/data`, live datadir at
`PGDATA=/var/lib/postgresql/data/pgdata` (subdir convention — the Percona
image default `/data/db` is ephemeral container FS; do not revert).

- Survives: pod recreation (`kubectl delete pod`), host reboot +
  `setup-local.sh` rerun WITHOUT `--recreate` (PVC outside the Tilt set,
  idempotent re-apply).
- Does NOT survive (slice B `--volume` host bind still pending — k3d
  local-path backing is container-local): `setup-local.sh --recreate` /
  `k3d cluster delete`, `docker rm` of the k3d node, volume prune.
- Canary check: write a row → `kubectl delete pod -l app=postgres -n csprng`
  → row survives (then host reboot + rerun without `--recreate` → row
  survives).

## Provenance

| Component        | Upstream source                                                                                      | Chart version + repo SHA                                          | Image pin + digest (amd64)                                                                                                                                                                                                                                                                                                                                                                                         | Regen command                                                                                                                                                                                                                                                       | Date       |
| ---------------- | ---------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------- |
| Valkey           | hand-written (`base/valkey.yaml` + `helm/valkey-values.yaml` settings)                               | n/a                                                               | `valkey/valkey:8.0` `sha256:74e6b7278f1aaa77d56689505404c5b0d7ffd6d4c0b8e308ea08fb7325341714`                                                                                                                                                                                                                                                                                                                      | n/a (hand-written)                                                                                                                                                                                                                                                  | 2026-09-06 |
| NATS             | hand-written (`helm/nats-values.yaml` settings)                                                      | n/a                                                               | `nats:2.10-alpine` `sha256:7e2f895a12d5bc4586191452f5dd20968e8c800d53622073a2730c38d6b0eccb`                                                                                                                                                                                                                                                                                                                       | n/a (hand-written)                                                                                                                                                                                                                                                  | 2026-09-06 |
| OpenBao          | hand-written (`helm/openbao-values.yaml` settings)                                                   | n/a                                                               | `openbao/openbao:2.6.2` `sha256:e29524ba7c3f20d01f562c481e3eccbad6c91df45a2f2531433da4951e408cff`                                                                                                                                                                                                                                                                                                                  | n/a (hand-written)                                                                                                                                                                                                                                                  | 2026-09-06 |
| Percona CRDs     | `percona-helm-charts/charts/pg-operator/crds/crd.yaml`                                               | pg-operator 3.0.0, SHA `b12baa962eafa7a8d60d0ce731490df49dc07845` | n/a (CRDs, no images)                                                                                                                                                                                                                                                                                                                                                                                              | `cp charts/pg-operator/crds/crd.yaml infrastructure/kustomize/infra/percona/crds.yaml` (from a fresh clone; verify `sha256sum` match)                                                                                                                               | 2026-09-06 |
| Percona operator | `percona-helm-charts/charts/pg-operator` release `pg-operator`                                       | pg-operator 3.0.0, SHA `b12baa962eafa7a8d60d0ce731490df49dc07845` | `docker.io/percona/percona-postgresql-operator:3.0.0` `sha256:3bcbaec261b2e67c81b3812a4b220c859434b6791c53ee1fb7ecb66bd179de56`                                                                                                                                                                                                                                                                                    | `helm template pg-operator ./charts/pg-operator --namespace csprng` then strip `# Source:` comments, `namespace:` fields, `helm.sh/chart` + `meta.helm.sh/*` labels, set `managed-by: kustomize`                                                                    | 2026-09-06 |
| Postgres cluster | `percona-helm-charts/charts/pg-db` release `postgresql` + `infrastructure/helm/postgres-values.yaml` | pg-db 3.0.1, SHA `b12baa962eafa7a8d60d0ce731490df49dc07845`       | `docker.io/percona/percona-distribution-postgresql:18.4-1` `sha256:ca25cc5e291cf2307d9ec4c29811c6f6d93171f98dd2cb4c69d2036f07517a7d`; pgbouncer `docker.io/percona/percona-pgbouncer:1.25.2-1` `sha256:25881754364b7a2aaad716bfc77d292a7a0f145c200162cc392874e09bae7918`; pmm-client `docker.io/percona/pmm-client:3.7.1` `sha256:8b98629a469bf6360b14eb3ea121687737870261296f64e4587f6a6723a6845b` (pmm disabled) | `helm template postgresql ./charts/pg-db --namespace csprng -f infrastructure/helm/postgres-values.yaml` then same post-processing as operator                                                                                                                      | 2026-09-06 |
| Postgres alias   | hand-written (`percona/postgresql-alias.yaml`)                                                       | n/a                                                               | n/a (ExternalName, no images)                                                                                                                                                                                                                                                                                                                                                                                      | n/a (hand-written)                                                                                                                                                                                                                                                  | 2026-09-06 |
| Loki             | `grafana/loki` chart, release `loki`                                                                 | loki 6.7.0 (app 3.0.0)                                            | `docker.io/grafana/loki:3.0.0` `sha256:451563d761403fd66fdf7abef934f8712e864d47ef88f7b64e8ca52852fdaf28`                                                                                                                                                                                                                                                                                                           | `helm template loki grafana/loki --version 6.7.0 --namespace csprng -f infrastructure/helm/loki-values.yaml` then strip `# Source:` comments and `namespace:` fields                                                                                                | 2026-09-06 |
| Tempo            | `grafana/tempo` chart, release `tempo`                                                               | tempo 1.12.0 (app 2.5.0)                                          | `docker.io/grafana/tempo:2.5.0` `sha256:be9fb28c0479e90e1e3d65bf94578e312c55d708250b2f018c1f6bb4c1e56788`                                                                                                                                                                                                                                                                                                          | `helm template tempo grafana/tempo --version 1.12.0 --namespace csprng -f infrastructure/helm/tempo-values.yaml` then strip `# Source:` comments and `namespace:` fields                                                                                            | 2026-09-06 |
| Mimir            | hand-written (`observability/mimir.yaml`; no single-binary Mimir chart exists upstream)              | n/a (app 2.13.0)                                                  | `docker.io/grafana/mimir:2.13.0` `sha256:9c04432d58eee9cba662c731995a02d61ddd01796ae913e6acaf430891c7d15b`                                                                                                                                                                                                                                                                                                         | n/a (hand-written; content derived from `infrastructure/helm/mimir-values.yaml` — see file header)                                                                                                                                                                  | 2026-09-06 |
| Grafana          | `grafana/grafana` chart, release `grafana`                                                           | grafana 8.5.1 (app 11.2.0)                                        | `docker.io/grafana/grafana:11.2.0` `sha256:37a5d8860aef847dfa09f5f8947f010f6479f98cf7820b5186f9c6314b44be60`; aux `docker.io/curlimages/curl:7.85.0` `sha256:f4821d304c3d1fa06dcea4feb2be79f98ff012a8fa3a51943b94e333f69b0098` (dashboard-download initContainer)                                                                                                                                                  | `helm template grafana grafana/grafana --version 8.5.1 --namespace csprng -f infrastructure/helm/grafana-values.yaml` then strip `# Source:` comments and `namespace:` fields; admin credentials via `secretGenerator` (`grafana-admin`, hash disabled) not `--set` | 2026-09-06 |

Digests retrieved pull-free via `docker manifest inspect` (registry query
only, no `docker pull`); re-verify with the same command before pinning
by digest. Chart repo: `https://github.com/percona/percona-helm-charts`,
cloned fresh to a user-owned dir (never root-owned `/tmp` state).
Grafana/Loki/Tempo charts render from the `grafana` Helm repo
(`https://grafana.github.io/helm-charts`), version-pinned per row.

## Observability vendoring notes

- Releases are `loki` / `tempo` / `mimir` / `grafana` (match the
  `app.kubernetes.io/instance` labels in the manifests).
- The `--set` overrides used at vendoring time are folded into the committed
  manifests. `infrastructure/helm/*-values.yaml` files are retained SOLELY as
  vendoring inputs for the regen commands — nothing applies them (dev applies
  Kustomize only). Refresh = re-run the row's `helm template` command,
  re-apply the post-processing, `diff` against the committed file.
- Storage is `emptyDir` everywhere in observability (loki `storage` + `tmp`
  volumes, tempo `storage`, mimir `storage`, grafana `storage`): dev state is
  ephemeral and no storageClass provisioner is needed on k3d/kind.
- gnetId parity: Grafana pre-provisions the same three community dashboards
  as the old Helm values (logs 15195, traces 15545, metrics 15101), fetched by
  the `curlimages/curl:7.85.0` initContainer at pod start.
