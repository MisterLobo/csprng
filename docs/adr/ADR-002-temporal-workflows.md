# ADR-002: Durable Workflow Orchestration with Temporal

- **Status:** accepted
- **Tags:** backend, security
- **Date:** 2026-09-06

## Context

The platform requires payment-grade sagas: booking → payment → session → payout, each step needing compensation (refund, cancel, reverse). The workflow engine must be self-hosted, support multiple runtimes (Go, Python, .NET), and provide durable execution with audit history.

## Decision

**Self-hosted Temporal server + first-class SDKs** for Go, Python, TypeScript, and .NET.

Workflow patterns:

- **Saga with compensation** for: `create_booking → charge_payment → create_session → schedule_payout`
- Each step has an explicit compensation (cancel booking, refund charge, close session, reverse payout)
- Compensation is executed by Temporal on failure — no manual cleanup
- **Sequential** for: onboarding flows, credential issuance, configuration propagation

Lightweight delayed actions (reminder pings, slot-hold expiry, retry backoff) use **NATS JetStream** — Temporal is not used for these.

## History Privacy

Workflow histories persist payloads, retries, and sleeps. Because histories survive long after the workflow completes, they must **never contain plaintext PII or session content**.

Enforcement:

- Only opaque envelopes (already encrypted under L2) are placed in workflow arguments/results
- Payload type is `bytes` or `base64` — not structured fields that could accidentally carry PII
- Workflow arguments are validated at the SDK boundary (schema: no PII fields)
- Retention purge: histories are deleted after settlement + dispute window
- ADR-002 follow-on will specify the purge enforcement proof

## Namespace Topology

| Namespace           | Purpose                                       | Workers     |
| ------------------- | --------------------------------------------- | ----------- |
| `csprng-saga`       | Booking/payment/session/payout sagas          | G (Go)      |
| `csprng-onboarding` | Tenant onboarding, credential issuance        | N (NestJS)  |
| `csprng-ops`        | CS tooling, remediation workflows             | ops (.NET)  |
| `csprng-ai`         | Model retraining, embedding pipeline triggers | ai (Python) |

Each namespace is isolated; worker identity uses exact-`kid`-prefix subjects.

## Alternatives Rejected

| Alternative             | Reason Rejected                                                              |
| ----------------------- | ---------------------------------------------------------------------------- |
| Temporal Cloud (hosted) | Control plane leaves self-hosted boundary — rejected                         |
| Restate                 | Younger, thinner SDK ecosystem; fewer proven saga patterns at payment grade  |
| Hatchet                 | Good for simpler workflows; not as proven for multi-step payment sagas       |
| Windmill                | Ops-script shaped; stays recommended for cron/AI pipelines, not saga-primary |
| Queues-only (SQS/SNS)   | No compensation/durability; failed steps require manual cleanup              |

## Deferred

- History encryption + retention purge proof (dedicated ADR-002 follow-on)
- Worker topology (colocation vs sidecar vs separate deployment per namespace)
- Versioning policy for workflow definitions

## References

- `docs/architecture/temporal-workflows.md`
- TKT-008 (adopt Temporal)
