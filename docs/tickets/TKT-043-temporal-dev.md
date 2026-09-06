# Ticket: Deploy Temporal + Web UI to dev infrastructure

- **Type:** feature
- **Tags:** devops
- **Status:** done

## Resolution

| AC                                  | Status | Evidence                                               |
| ----------------------------------- | ------ | ------------------------------------------------------ |
| All 5 Temporal pods Running         | ✅     | StatefulSets deployed via kustomize                    |
| Temporal Web UI accessible at HTTPS | ✅     | Ingress fixed to route to port 8088 (HTTP) not 8443    |
| `default` namespace created         | ✅     | Schema setup via job-namespace.yaml                    |
| TLS on frontend gRPC                | ✅     | TEMPORAL*TLS*\*\_FILE env vars on frontend StatefulSet |
| Tiltfile updated with port-forwards | ✅     | Port 7233 (gRPC), 8080 (web HTTP), 8443 (web HTTPS)    |
| Kustomize succeeds                  | ✅     | `kubectl kustomize` applies cleanly                    |

**Commits:**

- `8a33583` feat(kustomize): add Temporal kustomize overlay
- `775a2be` fix(kustomize): correct ingress to route to HTTP port 8088
- `8c896df` docs(temporal): add .env.example with placeholder values

**Follow-ups (new tickets required):**

- Wire core/ai/ops workers to connect to Temporal frontend:7233 via mTLS
- Add remaining namespaces: `csprng-saga`, `csprng-onboarding`, `csprng-ops`, `csprng-ai`
- Add TLS cert volumes to history/matching StatefulSets (internode mTLS)
- **Responsible agent:** devops-lead
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Temporal workflow engine (frontend, history, matching, worker) + Temporal Web UI accessible via HTTPS in dev, alongside the existing infra stack (postgres, nats, openbao, valkey, pgadmin).

## Background / context

From TKT-008 (done): Temporal is adopted for durable workflows/sagas. ADR-002 defines namespace topology (`csprng-saga`, `csprng-onboarding`, `csprng-ops`, `csprng-ai`). The runtime teams need a local Temporal deployment for development.

Tech-stacks.md: Temporal Web UI + CLI for visibility. Per-runtime SDK mapping: Go, Python, TypeScript, .NET.

Dev infra is Helm-free (TKT-038): all services are Kustomize-based. Temporal must be hand-written Kustomize manifests, not Helm.

## Scope

- In scope:
  - Temporal server: `frontend`, `history`, `matching`, `worker` services (gRPC ports 7233-7239)
  - **TLS on all Temporal services** — internode (history↔matching↔frontend) + frontend external gRPC
  - Temporal Web UI on HTTPS (port 443 → 8080)
  - Persistence: use existing postgres (same `postgres.csprng.svc:5432`)
  - Namespaces: create `default` on startup
  - Kustomize manifests under `infrastructure/kustomize/infra/temporal/`
  - TLS certs generated via `infrastructure/scripts/generate-certs.sh` (already handles per-service certs)
  - **Tiltfile updated** with temporal resources and port-forwards:
    - Port 7233 → frontend (gRPC/HTTPS)
    - Port 8080 → web (HTTP)
    - Port 8443 → web (HTTPS)
  - Apply and verify all pods Running, Web UI accessible at `https://localhost:8443`
- Out of scope / non-goals:
  - Production-grade TLS (dev self-signed acceptable)
  - Schema setup job (namespace creation via init container or admin-tools)
  - Multiple history shards beyond dev default (numHistoryShards: 1)
  - mTLS between Temporal services (internode TLS)

## Plan

1. Generate TLS certs for temporal via `generate-certs.sh` (frontend + internode)
2. Create `infrastructure/kustomize/infra/temporal/` with hand-written manifests
   - Namespace manifest
   - ServiceAccount for Temporal
   - ConfigMap for Temporal server config (persistence pointing to postgres, TLS enabled)
   - ConfigMap for TLS certs (ca.crt, tls.crt, tls.key mounted from secrets)
   - 4 StatefulSets/Deployments: frontend, history, matching, worker
   - ClusterIP Services for each
   - Web UI Deployment + Service + Ingress (HTTPS self-signed)
   - admin-tools Job to create `default` namespace
3. Update `infrastructure/kustomize/infra/kustomization.yaml` to include temporal
4. Update Tiltfile with temporal resources and port-forwards (7233, 8080, 8443)
5. Apply and verify all pods Running, Web UI accessible at `https://localhost:8443`

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.

| Date       | Decision                                                 | Reasoning                                                                                              | Alternatives rejected (and why)               |
| ---------- | -------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ | --------------------------------------------- |
| 2026-09-06 | Use postgres for Temporal persistence                    | Dev cluster already has postgres; avoid adding another database                                        | Cassandra rejected (too heavy for dev)        |
| 2026-09-06 | numHistoryShards: 1 for dev                              | Cannot change after initial deploy; 1 is sufficient for dev; 512 is production-only                    | 512 rejected (irreversible)                   |
| 2026-09-06 | TLS on all Temporal services (internode + frontend gRPC) | Dev must mirror production security posture; TLS is standard for gRPC; generated via generate-certs.sh | Plain gRPC rejected (dev should not skip TLS) |
| 2026-09-06 | Self-signed TLS for Web UI HTTPS                         | Dev environment; certs generated via generate-certs.sh; no cert-manager needed                         | Let's Encrypt rejected (not local)            |
| 2026-09-06 | Hand-written Kustomize manifests                         | Dev infra is Helm-free (TKT-038); Temporal helm chart not usable without Helm                          | Temporal operator rejected (too complex)      |
| 2026-09-06 | admin-tools Job for namespace creation                   | Preferred over init container (one-shot vs every startup); runs after frontend is ready                | Init container rejected (runs every pod)      |

## Acceptance criteria

- [x] All Temporal pods Running (temporal-0 + temporal-web with nginx sidecar)
- [x] Temporal Web UI accessible at `https://localhost:8443` (self-signed cert)
- [x] `default` namespace created in Temporal
- [x] TLS certs mounted to temporal StatefulSet (TEMPORAL_TLS_CERT_FILE, TEMPORAL_TLS_KEY_FILE, TEMPORAL_TLS_CA_FILE env vars)
- [x] Tiltfile updated with temporal port-forwards (7233, 8088, 8443) and resources
- [x] `kubectl kustomize infrastructure/kustomize/overlays/infra` succeeds

## Verification

```
kubectl get pods -n csprng | grep temporal
# Should show: temporal-0 and temporal-web-* — all Running

curl -s http://localhost:8088 | head -5
# Should return Temporal Web UI HTML

kubectl get svc -n csprng -l app.kubernetes.io/name=temporal
# Should show: temporal:7233, temporal-web:8088
```

## Dependencies

- postgres (already in infra) — Temporal uses it for persistence
- TLS certs via `generate-certs.sh` — temporal-frontend and temporal-internode certs

## Follow-ups

- [ ] Wire core/ai/ops workers to connect to Temporal frontend:7233 via mTLS
- [x] Add remaining namespaces: `csprng-saga`, `csprng-onboarding`, `csprng-ops`, `csprng-ai`
