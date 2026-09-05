# Waiver: AGPL Observability Stack (Grafana / Loki / Tempo / Mimir)

- **Type:** research
- **Tags:** license, observability, waiver
- **Status:** draft
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Obtain user approval to adopt Grafana, Loki, Tempo, and Mimir (all AGPL-3.0-only) for internal development observability, under the unmodified-use carve-out documented in license-policy.md § "White-label network-clause warning."

## Background / context

The Tiltfile was written to include Grafana + Loki + Tempo + Mimir as the observability stack for local development (`tilt up -- --mode=infra`). Helm values files were created (loki-values.yaml, tempo-values.yaml, mimir-values.yaml, grafana-values.yaml). However, all four are AGPL-3.0-only, flagged `waiver-needed` in license-policy.md lines 74-76. The waiver flow is required before adoption.

Per license-policy.md line 28, the AGPL tripwire trigger is _modifying_ the covered work and _conveying it to users over a network_. Our use case:

- Run **unmodified** upstream official Docker images
- Internal development infra, k3d cluster, team-only access
- No end users, no customer-facing exposure
- No modifications to upstream source

## Scope

- In scope:
  - Waiver request for Grafana (AGPL-3.0-only)
  - Waiver request for Loki (AGPL-3.0-only)
  - Waiver request for Tempo (AGPL-3.0-only)
  - Waiver request for Mimir (AGPL-3.0-only)
- Out of scope / non-goals:
  - Modifying any of the above
  - Exposing to end users or customers
  - Production deployment (separate waiver if needed)

## Plan

1. Document use case and risk posture in this ticket
2. Await user/legal approval response in this ticket
3. On approval: update license-policy.md registry rows to `waiver-approved` for all four components
4. Merge Tiltfile + helm values changes

## Decision log (reasoning required)

| Date       | Decision                                  | Reasoning                                                                 | Alternatives rejected (and why)                                                                                                                                                                                                  |
| ---------- | ----------------------------------------- | ------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-06 | Filed waiver for Grafana/Loki/Tempo/Mimir | All AGPL-3.0-only; unmodified upstream images for internal dev infra only | Perses (Apache-2.0) available for dashboards but lacks tracing UI; Prometheus (Apache-2.0) available for metrics but no distributed tracing alternative with openCypher/graph; switching would mean no tracing capability in dev |

## Risk posture

- **Network clause trigger:** LOW — unmodified upstream images, internal-only k3d cluster, no user-facing exposure
- **Modification obligation:** LOW — no modifications to upstream source
- **Source disclosure obligation:** LOW — not triggered by internal use of unmodified binaries
- **Future risk:** If observability stack is later exposed to customers or end users over a network, the waiver would need to be revisited and a production-specific approval obtained

## Acceptance criteria

- [ ] User approves the waiver request (comment in this ticket)
- [ ] license-policy.md updated: all four registry rows changed from `waiver-needed` to `waiver-approved`
- [ ] Tiltfile helm_resource entries for loki, tempo, mimir, grafana unblocked
- [ ] Session 2026-09-06 recorded

## Verification

N/A — this is a policy/approval ticket, not a code-change ticket.

## Risks / open questions

- If the team later wants to expose Grafana dashboards to customers, a new waiver for that specific exposure is required
- Tempo (distributed tracing) has no cleared Apache-2.0 alternative with comparable functionality; the waiver is the only path unless tracing is dropped from dev infra
- Perses could replace Grafana dashboards (Apache-2.0 cleared) but lacks the tracing visualization that Tempo provides; the tradeoff is accepted for now
