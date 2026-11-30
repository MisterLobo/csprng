# Platform Ports

Source of truth for all network ports bound by services in the csprng platform.

> **All agents must check this document before assigning port-forward, ingress,
> or service ports. Do not use ports already claimed by another component.**

## Port layers (read this first)

Rows mix three layers — the Notes column always names which one applies:

- **host** — Tilt `port_forwards` or native `dev.sh` defaults on the developer machine.
- **in-cluster** — container/Service ports inside k8s (all app runtimes bind `8080` in-cluster on distinct ClusterIPs — same number, no conflict).
- **code default** — what the binary binds with no env set (fresh clone / CI).

`PORT` controls HTTP for core/signal/gateway/ai/ops/web; `GRPC_PORT` controls gRPC for core/signal/gateway/ai/ops. Native `dev.sh` scripts may hardcode either (noted per row). Sources: Tiltfile, `infrastructure/kustomize/**/service*.yaml`, app configs — audited 2026-10-20 (TKT-134, coturn + infra additions). Live-cluster drift can't be checked from configs alone.

## Port Map

| Port                                         | Protocol | Service / Resource                        | Purpose                                                                                           | Notes                                                                                                   |
| -------------------------------------------- | -------- | ----------------------------------------- | ------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------- |
| 80                                           | TCP      | pgadmin                                   | HTTP admin UI (container + Service; host via Tilt 5050)                                           | `PGADMIN_LISTEN_PORT=80`; host alias 5050                                                               |
| 3000                                         | TCP      | gateway (+ web native, grafana container) | Gateway HTTP in-cluster + Tilt host fwd; web `next dev` native; grafana container (svc 80)        | `PORT` (gateway); Tilt fullstack fwd                                                                    |
| 3001                                         | TCP      | gateway                                   | NestJS HTTP native-dev only (infra-only mode; fullstack host uses 3000)                           | Env `PORT`, default 3001; in-cluster 3000                                                               |
| 3030                                         | TCP      | grafana (host)                            | Tilt host alias → svc 80; Tilt fwd in fullstack and infra-only                                    | host 3030 → container 3000 / included in shared infra                                                   |
| 3100                                         | TCP      | loki / tempo                              | HTTP metrics/API per service (distinct ClusterIPs)                                                | Internal; no Tilt fwd                                                                                   |
| 31311                                        | TCP      | nui (host via Tilt)                       | NUI web UI                                                                                        | Host fwd 31311 / in-cluster Service 31311                                                               |
| 3478                                         | UDP      | coturn                                    | TURN/STUN server (primary) — NAT traversal for WebRTC                                              | In-cluster Service; no Tilt fwd (proof pod uses 3479)                                                   |
| 3478                                         | TCP      | coturn                                    | TURN/STUN server (primary) — fallback TCP for TURN allocation                                     | In-cluster Service; no Tilt fwd                                                                         |
| 3479                                         | TCP      | coturn (proof pod)                        | TURN lifecycle proof pod (TKT-207a AC73-AC79) — ephemeral, Tilt forward 3479                        | Ephemeral; Tilt fwd only for proof                                                                      |
| 4222                                         | TCP      | nats                                      | NATS client connections                                                                           | Tilt fwd 4222; `NATS_URL`                                                                               |
| 4317                                         | TCP      | otel-collector / tempo                    | OTLP gRPC ingest — Collector → Tempo (traces) and Loki (logs)                                     | Env `OTEL_EXPORTER_OTLP_ENDPOINT`; Tilt fwd in fullstack and infra-only                                 |
| 4318                                         | TCP      | otel-collector / tempo                    | OTLP HTTP ingest (all apps' OTEL endpoint)                                                        | Tilt fwd fullstack only                                                                                  |
| 5000                                         | TCP      | k3d registry                              | Image registry Tilt pushes to (host)                                                              | Reserved; not a service                                                                                 |
| 5050                                         | TCP      | pgadmin (host)                            | Tilt host alias → container 80                                                                    | Host-only; container stays 80                                                                           |
| 5432                                         | TCP      | postgres                                  | PostgreSQL client connections                                                                     | Tilt fwd 5432; `DATABASE_URL`                                                                           |
| 6222                                         | TCP      | nats                                      | Cluster route (reserved, clustering disabled)                                                     | Internal; do not reuse                                                                                  |
| 6379                                         | TCP      | valkey                                    | Plaintext, dev/debug only (`valkey-cli -p 6379`)                                                  | Mate TLS 6380; Tilt fwds both                                                                           |
| 6380                                         | TCP      | valkey-tls                                | TLS client — canonical app path (`rediss://`)                                                     | Env `VALKEY_ADDR`/`VALKEY_URL`; Tilt fwd                                                                |
| 6831-6832                                    | UDP      | tempo                                     | Jaeger thrift ingest (internal)                                                                   | No Tilt fwd; fullstack only                                                                             |
| 7233                                         | TCP      | temporal                                  | Temporal gRPC frontend (Tilt fwds this one only)                                                  | Split statefulsets (frontend/history/matching/worker); plaintext, mTLS via certs                        |
| 7234                                         | TCP      | temporal                                  | Temporal history service                                                                          | Internal only                                                                                           |
| 7235                                         | TCP      | temporal                                  | Temporal matching service                                                                         | Internal only                                                                                           |
| 7239                                         | TCP      | temporal                                  | Temporal worker service                                                                           | Internal only                                                                                           |
| 7946                                         | TCP      | loki / mimir                              | Memberlist gossip (internal)                                                                      | No Tilt fwd                                                                                             |
| 8080                                         | TCP      | core (+ signal/ai/ops/mimir containers)   | Core HTTP; other runtimes share the container number on distinct ClusterIPs                       | Env `PORT`; Tilt core fwd 8080                                                                          |
| 8080                                         | TCP      | mimir (Service)                           | Mimir HTTP API (own ClusterIP Service, distinct from core)                                          | In-cluster Service; no Tilt fwd                                                                          |
| 8081                                         | TCP      | ai                                        | FastAPI HTTP code default only (`PORT`); host fwd is 8082, native dev.sh hardcodes 8082           | Stale "signal 8081" rationale — signal is 8080 in-cluster / 58088 native-dev                            |
| 8082                                         | TCP      | ops                                       | ASP.NET HTTP code default only; host fwd + native dev.sh use 8083                                 | Code default 8082 vs Tilt/dev.sh 8083                                                                   |
| 8083                                         | TCP      | ops (host)                                | Tilt host alias → pod 8080; native dev.sh hardcoded (`ASPNETCORE_URLS`)                           | Not env-overridable in dev.sh                                                                           |
| 8088                                         | TCP      | temporal-web                              | HTTP Service 8088 → container 8080                                                                | Tilt fwd; container is 8080                                                                             |
| 8200                                         | TCP      | openbao                                   | HTTPS-only API+UI (TLS terminates at OpenBao; no `tls_disable`)                                   | Env `OPENBAO_ADDR` (must be `https://`); Tilt fwd; `OPENBAO_CACERT` = `infrastructure/certs/dev-ca.crt` |
| 8201                                         | TCP      | openbao                                   | Raft cluster (internal)                                                                           | Do not reuse                                                                                            |
| 8222                                         | TCP      | nats                                      | HTTP monitor `/varz` (probes; internal)                                                           | No Tilt fwd                                                                                             |
| 8333                                         | TCP      | seaweedfs-s3                              | S3-compatible API (ADR-010 endpoint)                                                              | Mate master 9333; Tilt fwd                                                                              |
| 8443                                         | TCP      | temporal-web (nginx sidecar)              | TLS termination at pod nginx → `localhost:8080`; no Ingress exists                                | Tilt fwd; cert via `temporal-frontend-tls` secret                                                       |
| 8889                                         | TCP      | otel-collector                            | Prometheus metrics exporter (internal)                                                            | In-cluster; no Tilt fwd                                                                                  |
| 8999                                         | TCP      | core (Delve)                              | Debug only via `dev.sh --debug`                                                                   | Never in-cluster                                                                                        |
| 9094                                         | TCP+UDP  | grafana                                   | Memberlist gossip (internal)                                                                      | No Tilt fwd                                                                                             |
| 9095                                         | TCP      | loki / mimir                              | gRPC/internal API (distinct ClusterIPs; no Tilt fwd)                                              | Internal                                                                                                |
| 9333                                         | TCP      | seaweedfs-master                          | Master HTTP/status (peers dial it)                                                                | Env `SEAWEEDFS_MASTER`; Tilt fwd                                                                        |
| 19333, 8080-vol, 18080, 8888, 18888          | TCP      | seaweedfs (pod-local)                     | Inter-role localhost only (master-gRPC, volume, filer), no Services                               | Do not reuse cluster-wide without check                                                                 |
| 9411, 14250, 14268, 4318, 55678, 55680-55681 | TCP      | tempo                                     | Trace-receiver matrix: zipkin/jaeger-grpc/jaeger-http/otlp-http/opencensus/otlp-legacy (internal) | No Tilt fwd; fullstack only                                                                             |
| 50051                                        | TCP      | core (+ signal in-cluster)                | Core AuthService/OpaqueRecord/TenantJourney (mesh-internal, ADR-005); signal code default         | Env `GRPC_PORT`; never on HTTP face                                                                     |
| 50053                                        | TCP      | ai                                        | FastAPI in-process gRPC (health + Signal proxy)                                                   | Env `GRPC_PORT`; pod exposes HTTP only                                                                  |
| 50054                                        | TCP      | ops                                       | ASP.NET in-process gRPC (health + Signal proxy)                                                   | Env `GRPC_PORT`                                                                                         |
| 55005                                        | TCP      | gateway                                   | NestJS gRPC face (health + Signal proxy), code default                                            | Env `GRPC_PORT` (default 55005 since `8a2935c`; replaces 50052; `env.example` 50052 stale)              |
| 58088                                        | TCP      | signal (host)                             | Native `dev.sh` HTTP default only (overrides yaml 8080)                                           | Env `PORT`; dev-only (usage comment claiming 8081 is stale)                                             |
| 61666                                        | TCP      | signal (host)                             | Native-dev gRPC (`dev.sh`/`.env`); gateway dial default `SIGNAL_GRPC_URL`                         | Fractured vs in-cluster 50051 — layer explicit; ai/ops still default 50051 (`verify` follow-up)         |
| 30080                                        | TCP      | k3d load-balancer (local venue, host)     | Local HTTP front door: host `30080` → container `80` on the k3d load balancer                     | HOST, local-only override; `HTTP_HOST_PORT` (default `30080`) in `setup-local.sh`. Not a prod value      |
| 30443                                        | TCP      | k3d load-balancer (local venue, host)     | Local HTTPS front door: host `30443` → container `443` on the k3d load balancer                   | HOST, local-only override; `HTTPS_HOST_PORT` (default `30443`) in `setup-local.sh`. Not a prod value     |

**Local venue front door (rootless).** `setup-local.sh` maps the k3d load balancer to high host ports (`30080:80@loadbalancer`, `30443:443@loadbalancer`) instead of privileged `80`/`443`, because a rootless host cannot bind ports below `ip_unprivileged_port_start` (typically 1024). Both host ports are env-overridable via `HTTP_HOST_PORT` / `HTTPS_HOST_PORT`. These are **local-development host bindings only** — they are not production ingress values, and no in-cluster Service port changes with them.

## Port Allocation Rules

1. **No port reuse** — each port may only be used by one service (same container number on distinct ClusterIPs is fine — see 8080, 3100, 9095)
2. **Name the layer** — every new row must say host, in-cluster, or code default, plus the env var that overrides it
3. **gRPC** — Temporal frontend on 7233 (plaintext), configure mTLS via certs
4. **No host binding conflicts** — if a port is in use, the pod fails to start

## Service Internal Ports (not exposed outside cluster)

| Port | Service  | Purpose                    |
| ---- | -------- | -------------------------- |
| 6933 | temporal | Membership port — frontend |
| 6934 | temporal | Membership port — history  |
| 6935 | temporal | Membership port — matching |
| 6939 | temporal | Membership port — worker   |

## Known inconsistencies (docs-only; changes need their own tickets)

- `SIGNAL_GRPC_URL` defaults disagree (`localhost:61666` gateway vs `localhost:50051` ai/ops) — pick one mesh default.
- `signal/env.example` `PORT=8081` stale vs yaml default 8080 (TKT-077 revert).
- Gateway/ai/ops/signal dev.sh + env.examples still default `OPENBAO_ADDR=http://` vs HTTPS-only listener (TKT-089 tracks; signal fixed in TKT-133).
- Gitignored local `.env` overrides (e.g. signal `PORT=53002`) are intentionally undocumented.

## How to Update This Document

When adding a new service or changing a port:

1. Update this document **before** applying changes to the cluster
2. Run `kubectl get svc -n csprng` to verify port availability
3. Update `Tiltfile` port-forwards if applicable
4. Update ingress annotations if applicable
5. Commit with message `docs(ports): add <service> on port <N>`

## References

- Tiltfile: `port_forwards` declarations
- Ingress definitions: `infrastructure/kustomize/infra/*/ingress*.yaml`
- Service definitions: `infrastructure/kustomize/infra/*/service*.yaml`
