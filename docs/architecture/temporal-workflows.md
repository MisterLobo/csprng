# Temporal Workflow Journeys

> **Ownership**: G (Go) — owns workflow definitions, saga logic, and compensation.
> **Crossrefs**: `tech-stacks.md` (Temporal adoption), `tenancy-data.md` (booking state machine), `monetization.md` (payment flows), `consumer-discovery.md` (discovery pipeline).
> **ADR**: ADR-002 (Temporal namespaces, worker identity, history purge)

---

## 0. Background

Temporal is a durable execution platform for long-running, fault-tolerant workflows. The platform uses Temporal for **saga-based compensation workflows** (booking lifecycle, refunds, payouts) and **sequential pipelines** (consumer discovery stages). All workflows are **tenant-scoped** — workflow IDs encode `tenant_id` and workers enforce tenant isolation.

---

## 1. Candidate Journeys

### 1.1 Booking Lifecycle (Saga) — ✅ Strong fit

**Workflow type**: Compensating saga  
**Stages**: Create booking → Reserve slot → Charge consumer → Confirm booking → (on failure: rollback)  
**Compensation actions**: Release slot, refund payment, notify parties  
**Temporal fit**: High — multi-step with clear compensation, long-running (up to session date), high failure diversity (payment decline, provider unavailable, timeout)

Key saga steps:

1. `CreateBooking` — write `booking` record with `status=PENDING`
2. `ReserveSlot` — hold provider's calendar slot (30-minute hold window)
3. `ChargeConsumer` — call payment processor; on failure → compensate all prior steps
4. `ConfirmBooking` — update `status=CONFIRMED`, notify provider
5. _(on any failure)_ `Compensate` — release slot, refund if charged, emit `BookingFailed` event

> Compensation is forward-rolling: each step registers its undo action. If step N fails, steps 1..N-1 are compensated in reverse order.

### 1.2 Refund Flow (Saga) — ✅ Strong fit

**Workflow type**: Compensating saga  
**Trigger**: Consumer requests cancellation, provider cancels, or platform-initiated (policy violation)  
**Stages**: Validate refund eligibility → Process refund → Update booking status → Notify parties  
**Temporal fit**: High — idempotent, auditable, long-running (refund can take days with payment processor)

### 1.3 Subscription Lifecycle (Saga) — ✅ Strong fit

**Workflow type**: Lifecycle saga  
**Stages**: Create subscription → Activate billing cycle → Charge recurring fee → (on failure: suspend/cancel)  
**Temporal fit**: Medium-high — recurring billing with payment processor webhooks; Temporal handles scheduling + failure recovery

### 1.4 Payout to Provider (Saga) — ✅ Strong fit

**Workflow type**: Compensating saga  
**Stages**: Calculate earnings → Apply platform fee → Initiate payout → Confirm payout → (on failure: retry/flag)  
**Temporal fit**: Medium-high — financial correctness required, idempotent operations, webhook-driven confirmation

### 1.5 Consumer Discovery Pipeline (Sequential) — ✅ Good fit

**Workflow type**: Sequential pipeline (fan-out/fan-in)  
**Stages**: Semantic search (P) → Schedule filter (G) → Graph enrichment (Go module) → EST ranking (folded into G rubric stage per ADR-018a D1a) → Core ranking (G) → Audit (G) → Encrypt result (G)  
**Temporal fit**: High — sequential stages with data passing, timeout handling per stage, retry on transient failure

The discovery pipeline is already defined as sequential in `consumer-discovery.md` §2.2. Temporal fits well because:

- Each stage has a defined input/output contract
- Stages can timeout independently
- Results can be cached mid-pipeline for resume
- Full audit trail of stage outputs

### 1.6 Live Session Lifecycle (Saga) — ✅ Good fit

**Workflow type**: Lifecycle + compensating saga  
**Stages**: Pre-session (setup room, exchange keys) → Active session (manage state) → Post-session (close room, trigger recording consent) → (on no-show: notify, trigger refund flow)  
**Temporal fit**: Medium — long-running session with real-time events (not all in Temporal), but pre/post-session setup is a good fit

### 1.7 Provider Onboarding (Saga) — ⚠️ Consider carefully

**Workflow type**: Multi-step with human approval  
**Stages**: Submit application → KYC/identity verification → Background check → Org approval (or self-activation for independent) → Activate profile  
**Temporal fit**: Medium — human approval steps don't fit Temporal's long-running timer model well; consider hybrid: Temporal for machine steps + external approval system

### 1.8 Session Recording Disclosure (Saga) — ✅ Strong fit

**Workflow type**: Consent + processing saga  
**Stages**: Session ends → Prompt consumer for recording consent → (if consented) process recording → (if declined) delete raw media → Notify provider  
**Temporal fit**: High — clear state transitions, consent is a durable decision, recording processing can be async  
**Architecture**: client-side capture, per-recording DEK, L2-wrapped storage, pre-signed URL playback. Documented in `docs/architecture/session-recording.md`.

---

## 2. Journeys Unsuitable for Temporal

| Journey                            | Reason                                                                         |
| ---------------------------------- | ------------------------------------------------------------------------------ |
| Real-time media transport (WebRTC) | Temporal cannot handle sub-second real-time; use MediaSoup directly            |
| User authentication / OPAQUE login | Single-shot HTTP round-trip; not a long-running workflow                       |
| Slot availability checking         | Short-lived read operation; not a workflow                                     |
| Chat message delivery              | Pub/sub via NATS; Temporal adds unnecessary overhead for at-most-once delivery |
| Metrics/telemetry emission         | Fire-and-forget; not a workflow                                                |

---

## 3. Workflow Naming Convention

```
{tenant_id}:{entity}:{action}:{id}

Examples:
t_9f3k:booking:create:bk_abc123
t_9f3k:subscription:activate:sub_def456
t_9f3k:discovery:pipeline:qry_ghi789
```

- Workflow ID is deterministic from entity keys
- Tenant ID is always the first segment
- All workflow IDs are loggable without PII (IDs are opaque)

---

## 4. Tenant Isolation in Temporal

| Concern           | Approach                                                                           |
| ----------------- | ---------------------------------------------------------------------------------- |
| Workflow data     | Search/signal calls always pass `tenant_id`; workflows reject cross-tenant signals |
| Namespaces        | Per-tenant namespaces (`tenant-{tenant_id}`) — deferred to ADR-002                 |
| Worker identity   | Workers authenticate with mTLS; `kid` prefixed by `tenant_id`                      |
| History retention | Tenant-scoped retention policies; history purge enforced per namespace             |
| Secrets           | Vault/OpenBao for workflow credentials; injected at worker startup                 |

---

## 5. Open Items

| #   | Item                                               | Owner | Blocking | Notes                                            |
| --- | -------------------------------------------------- | ----- | -------- | ------------------------------------------------ |
| 1   | Temporal namespaces per tenant vs shared namespace | G     | Yes      | ADR-002                                          |
| 2   | Idempotency keys for payment saga steps            | G     | Yes      | Prevents double-charge on retry                  |
| 3   | Workflow versioning strategy (schema drift)        | G     | No       | Per-signal versioning vs per-workflow versioning |
| 4   | Temporal Web UI access control (Keycloak RBAC)     | G     | No       | Phase 2                                          |

---

## 6. Summary

| Journey                     | Type       | Temporal fit |
| --------------------------- | ---------- | ------------ |
| Booking lifecycle           | Saga       | ✅ Strong    |
| Refund flow                 | Saga       | ✅ Strong    |
| Subscription lifecycle      | Saga       | ✅ Strong    |
| Provider payout             | Saga       | ✅ Strong    |
| Consumer discovery pipeline | Sequential | ✅ Good      |
| Live session (pre/post)     | Lifecycle  | ✅ Good      |
| Session recording consent   | Saga       | ✅ Strong    |
| Provider onboarding         | Hybrid     | ⚠️ Careful   |

Core principle: **Temporal owns the coordination layer; services own the data**. Workflow state is minimal (booking ID, status, compensation receipts); actual domain data lives in Postgres/G, accessed by activities.

---

_Last updated: 2026-09-06_
