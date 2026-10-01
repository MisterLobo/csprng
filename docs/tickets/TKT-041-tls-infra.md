# Ticket: TLS on all infra services

- **Type:** feature
- **Tags:** devops, security, infrastructure
- **Status:** in-progress
- **Responsible agent:** devops-lead
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

postgres, nats, valkey, and openbao accept TLS connections in dev. Self-signed certs generated at setup time, stored as k8s Secrets, mounted into pods.

## Background / context

Per the security model (ADR-001, ADR-003), infra services should not communicate over plaintext. Currently all infra services accept unencrypted connections. This ticket covers infra only — apps connecting to these services are out of scope.

## Scope

- In scope:
  - **postgres**: SSL mode `require` (or `verify-full` with CA cert)
  - **nats**: TLS for client connections
  - **valkey**: TLS for client connections
  - **openbao**: TLS already supported; enable and configure
  - Cert generation script (self-signed CA or per-service certs)
  - Secrets wired into pod specs
  - Tiltfile updated to reflect TLS port changes if any
- Out of scope:
  - loki, tempo, mimir, grafana (follow-up ticket)
  - Apps (they'll be updated separately)
  - Cert rotation (dev setup; certs are ephemeral)
  - Service mesh (Istio/Linkerd)

## Plan

1. Design: where do certs live, how are they generated, how do services consume them
2. Cert generation script (dev CA or per-service self-signed)
3. postgres: update Deployment with TLS args + CA secret mount
4. nats: update StatefulSet with TLS config
5. valkey: update Deployment with TLS config
6. openbao: enable TLS (already supported; just configure)
7. loki/tempo/mimir: HTTPS config
8. grafana: HTTPS config
9. Verify: `kubectl get pods -n csprng` all healthy; services reachable over TLS

## Decision log (reasoning required)

| Date       | Decision                            | Reasoning                                                                                  | Alternatives rejected (and why) |
| ---------- | ----------------------------------- | ------------------------------------------------------------------------------------------ | ------------------------------- |
| 2026-09-06 | Self-signed certs, not cert-manager | cert-manager adds CRD overhead; dev infra is ephemeral; self-signed sufficient for dev TLS | see Decision + Reasoning cells — cert-manager (rejection reason lives inline) |

## Acceptance criteria

- [ ] postgres accepts SSL connections
- [ ] nats accepts TLS connections
- [ ] valkey accepts TLS connections
- [ ] openbao serves over HTTPS
- [ ] Certs stored as k8s Secrets
- [ ] Tilt loads cleanly

## Risks / open questions

- Apps connecting to infra will need CA certs injected — follow-up ticket
- openbao TLS vs mTLS (openbao itself uses TLS; service-to-service mTLS separate)
