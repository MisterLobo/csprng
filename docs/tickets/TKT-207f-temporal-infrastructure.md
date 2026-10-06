# Ticket: Temporal + Infrastructure — Rtc gRPC client, room lifecycle, k8s, coturn, ingress affinity

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, devops
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter (pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207a](TKT-207a-precode-gates.md), [TKT-207d](TKT-207d-signal-rtc-grpc-turn.md)

## Goal

Temporal drives room lifecycle via the `Rtc` gRPC client. The signal runtime is deployed on k8s with parent/worker CPU + memory reservations, cookie affinity on ingress, and coturn deployed with per-session HMAC credentials. The multi-pod adapter mesh is configured for cross-node signaling.

## Background / context

ADR-022 D6 establishes Temporal as the orchestrator driving room lifecycle via `Rtc` gRPC (`ADR-022:264-279`). D5 establishes coturn with per-session HMAC credentials (`ADR-022:238-263`). The deployment impact section (`ADR-022:340-348`) specifies k8s topology, ingress affinity, and multi-pod adapter requirements. This ticket implements the Temporal client and infrastructure. It depends on TKT-207a (pre-code gates, especially `G-TURN-LIFECYCLE`, `G-COTURN-IMAGE`, `G-SIGNAL-BASE-IMAGE`, `G-RTC-ISOLATION`) and TKT-207d (the `Rtc` gRPC service Temporal calls).

## Scope

- In scope:
  - Temporal `LiveSessionWorkflow` — Rtc gRPC client calling `CreateRoom`/`DestroyRoom`.
  - coturn Deployment + Service at exact `coturn/coturn:4.18.0-r0` + committed digest.
  - Signal runtime k8s Deployment with parent/worker CPU + memory reservations.
  - Ingress cookie affinity for the signaling Service.
  - `socketioxide-redis` adapter mesh for multi-pod signaling.
  - HPA on mediasoup-worker CPU + active-session count; drain-on-scale-in (`preStop` + PDB).
- Out of scope:
  - SFU core (TKT-207b).
  - socket.io signaling (TKT-207c).
  - `Rtc` gRPC service implementation (TKT-207d).
  - Web client (TKT-207e).
  - End-to-end loop close (TKT-207g).

## Plan

1. Implement Temporal `LiveSessionWorkflow` with Rtc gRPC client.
2. Write coturn manifest at exact tag + digest.
3. Write signal runtime k8s Deployment with parent/worker reservations.
4. Configure ingress cookie affinity.
5. Configure `socketioxide-redis` adapter mesh.
6. Configure HPA + PDB + drain-on-scale-in.
7. QA gate: `go test`, `go vet`, `kubectl apply --dry-run=client`.
8. Lead close-out.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Cut as TKT-207f child of TKT-207 | User directive 2026-10-07. Temporal and infrastructure are distinct from the signal runtime implementation; they have their own Go code, k8s manifests, and deployment concerns. | Keeping Temporal+infra inside TKT-207 Phase E (rejected: not independently landable; different lane, different close bar). |

## Acceptance criteria

- [ ] **AC1** — Temporal `LiveSessionWorkflow` calls `CreateRoom`/`DestroyRoom` via Rtc gRPC. Pass bar: `go test ./... -run TestLiveSessionWorkflow` exits 0 and its output shows both RPCs called.
- [ ] **AC2** — coturn manifest pins exact image tag + committed digest. Pass bar: `rg -F 'coturn/coturn:4.18.0-r0' infrastructure/kustomize/` exits 0, `rg -F '@sha256:' infrastructure/kustomize/base/turn.yaml` exits 0, `rg -F ':latest' infrastructure/kustomize/base/turn.yaml` exits 1.
- [ ] **AC3** — Signal runtime image on Rust ≥1.94 Alpine base. Pass bar: `rg 'rust:1\.(9[4-9]|[1-9][0-9])' infrastructure/dockerfiles/signal.Dockerfile` exits 0 and `rg -F 'rust:1.81' infrastructure/dockerfiles/signal.Dockerfile` exits 1.
- [ ] **AC4** — Signaling Service has cookie affinity. Pass bar: `rg -F 'affinity: cookie' infrastructure/` exits 0.
- [ ] **AC5** — Deployment carries parent/worker CPU + memory reservations. Pass bar: `rg -F 'resources' infrastructure/kustomize/base/signal.yaml` exits 0 with worker reservation visibly distinct from parent share.
- [ ] **AC6** — HPA configured on worker CPU + active-session count. Pass bar: `rg -F 'autoscaling' infrastructure/kustomize/base/signal.yaml` exits 0.
- [ ] **AC7** — `socketioxide-redis` adapter mesh configured. Pass bar: `rg -F 'socketioxide-redis' infrastructure/` exits 0 or `rg -F 'adapter' apps/signal/Cargo.toml` exits 0.

## Verification

<To be filled by implementer>

## Audit (QA result + close-out)

<To be filled by QA>

## Risks / open questions

- `G-TURN-LIFECYCLE` must record all five values before the coturn manifest exists.
- `G-COTURN-IMAGE` must resolve the digest.
- `G-SIGNAL-BASE-IMAGE` must bump the Dockerfile.
- `G-RTC-ISOLATION` requires load/fault evidence.
- Multi-pod failover is unproven at MVP (single-replica dev); affinity is pinned but failover behavior is H1-class.
