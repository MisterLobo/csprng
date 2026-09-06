# Ticket: Deploy Temporal + Web UI to dev infrastructure

- **Type:** feature
- **Tags:** devops
- **Status:** in-progress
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
  - Temporal Web UI on HTTPS (port 443 → 8080)
  - Persistence: use existing postgres (same `postgres.csprng.svc:5432`)
  - Namespaces: create `default` on startup
  - Kustomize manifests under `infrastructure/kustomize/infra/temporal/`
  - TLS for Web UI (self-signed dev cert)
  - Port-forwards in Tiltfile: 7233 (frontend), 8080 (web HTTP), 8443 (web HTTPS)
  - Tiltfile update
- Out of scope / non-goals:
  - Production-grade TLS (dev self-signed acceptable)
  - Schema setup job (namespace creation via init container or admin-tools)
  - Multiple history shards beyond dev default (numHistoryShards: 1)
  - mTLS between Temporal services (internode TLS)

## Plan

1. Create `infrastructure/kustomize/infra/temporal/` with hand-written manifests
   - Namespace manifest
   - ServiceAccount for Temporal
   - ConfigMap for Temporal server config (persistence pointing to postgres, no cassandra)
   - 4 StatefulSets/Deployments: frontend, history, matching, worker
   - ClusterIP Services for each
   - Web UI Deployment + Service + Ingress (HTTPS self-signed)
   - Init container or admin-tools Job to create `default` namespace
2. Add TLS secret for web UI HTTPS
3. Update `infrastructure/kustomize/infra/kustomization.yaml` to include temporal
4. Update Tiltfile with temporal resources and port-forwards
5. Apply and verify all pods Running, Web UI accessible at `https://localhost:8443`

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.

| Date       | Decision                               | Reasoning                                                                               | Alternatives rejected (and why)          |
| ---------- | -------------------------------------- | --------------------------------------------------------------------------------------- | ---------------------------------------- |
| 2026-09-06 | Use postgres for Temporal persistence  | Dev cluster already has postgres; avoid adding another database                         | Cassandra rejected (too heavy for dev)   |
| 2026-09-06 | numHistoryShards: 1 for dev            | Cannot change after initial deploy; 1 is sufficient for dev; 512 is production-only     | 512 rejected (irreversible)              |
| 2026-09-06 | Self-signed TLS for Web UI HTTPS       | Dev environment; mkcert or openssl-generated cert is sufficient; no cert-manager needed | Let's Encrypt rejected (not local)       |
| 2026-09-06 | Hand-written Kustomize manifests       | Dev infra is Helm-free (TKT-038); Temporal helm chart not usable without Helm           | Temporal operator rejected (too complex) |
| 2026-09-06 | admin-tools Job for namespace creation | Preferred over init container (one-shot vs every startup); runs after frontend is ready | Init container rejected (runs every pod) |

## Acceptance criteria

- [ ] All 5 Temporal pods (frontend, history, matching, worker, web) are Running
- [ ] Temporal Web UI accessible at `https://localhost:8443` (self-signed cert accepted)
- [ ] `default` namespace created in Temporal
- [ ] Tiltfile updated with temporal port-forwards
- [ ] `kubectl kustomize infrastructure/kustomize/overlays/infra` succeeds

## Verification

```
kubectl get pods -n csprng -l app=temporal
# Should show: temporal-frontend, temporal-history, temporal-matching, temporal-worker, temporal-web — all Running

curl -k https://localhost:8443
# Should return Temporal Web UI HTML
```

## Dependencies

- postgres (already in infra) — Temporal uses it for persistence
- TLS certs (generate with openssl or use existing infra CA)

## Follow-ups

- Wire core/ai/ops workers to connect to Temporal frontend:7233
- Add remaining namespaces: `csprng-saga`, `csprng-onboarding`, `csprng-ops`, `csprng-ai`
