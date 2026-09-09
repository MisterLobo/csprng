# Platform Ports

Source of truth for all network ports bound by services in the csprng platform.

> **All agents must check this document before assigning port-forward, ingress,
> or service ports. Do not use ports already claimed by another component.**

## Port Map

| Port  | Protocol | Service / Resource     | Purpose                                                | Notes                                                      |
| ----- | -------- | ---------------------- | ------------------------------------------------------ | ---------------------------------------------------------- |
| 80    | TCP      | pgadmin                | HTTP admin UI                                          | Internal k8s only                                          |
| 4222  | TCP      | nats                   | NATS client connections                                |                                                            |
| 5432  | TCP      | postgres               | PostgreSQL client connections                          |                                                            |
| 6379  | TCP      | valkey                 | Redis/Valkey client connections                        |                                                            |
| 7233  | TCP      | temporal               | Temporal gRPC (frontend)                               | All Temporal services in one pod; configure mTLS via certs |
| 7234  | TCP      | temporal               | Temporal history service                               | Internal only                                              |
| 7235  | TCP      | temporal               | Temporal matching service                              | Internal only                                              |
| 7239  | TCP      | temporal               | Temporal worker service                                | Internal only                                              |
| 8088  | TCP      | temporal-web           | Temporal Web UI HTTP                                   | 8080 reserved for core service                             |
| 8200  | TCP      | openbao                | Vault HTTP API                                         |                                                            |
| 8443  | TCP      | temporal-web (Ingress) | TLS termination point                                  | Ingress handles TLS, routes to 8088                        |
| 3001  | TCP      | gateway                | NestJS HTTP (REST + /healthz, /readyz, /metrics)       | TKT-059; Tilt convention                                   |
| 50052 | TCP      | gateway                | NestJS in-process gRPC (health + Signal proxy)         | TKT-059; 50051 taken by core/signal defaults               |
| 8081  | TCP      | ai                     | FastAPI HTTP (REST + /healthz, /readyz, /metrics)      | TKT-060; collision-free from signal 8081 via env isolation |
| 50053 | TCP      | ai                     | FastAPI in-process gRPC (health + Signal proxy)        | TKT-060; 50051/50052 taken by signal/gateway               |
| 8082  | TCP      | ops                    | ASP.NET Core HTTP (REST + /healthz, /readyz, /metrics) | TKT-061; collision-free from core 8080, ai 8081            |
| 50054 | TCP      | ops                    | ASP.NET Core in-process gRPC (health + Signal proxy)   | TKT-061; 50051/50052/50053 taken by signal/gateway/ai      |

## Port Allocation Rules

1. **No port reuse** — each port may only be used by one service
2. **Ingress aware** — HTTPS (8443) is TLS termination at ingress level, routes to 8088
3. **gRPC** — Temporal frontend on 7233 (plaintext), configure mTLS via certs
4. **No host binding conflicts** — if a port is in use, the pod fails to start

## Service Internal Ports (not exposed outside cluster)

| Port | Service  | Purpose                    |
| ---- | -------- | -------------------------- |
| 6933 | temporal | Membership port — frontend |
| 6934 | temporal | Membership port — history  |
| 6935 | temporal | Membership port — matching |
| 6939 | temporal | Membership port — worker   |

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
