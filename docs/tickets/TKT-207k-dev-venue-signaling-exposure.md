<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207k — Dev venue signaling exposure (port 33001) + dev issuer + TURN secret wiring

- **Type:** feature
- **Priority:** P1
- **Tags:** devops, backend
- **Status:** draft (pre-flight review pending)
- **Responsible agent:** devops-deploy (parent TKT-207)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-10-20); devops-deploy (implementer, pending); devops-qa (testing + doc-integrity, pending); devops-lead (closer, pending)
- **Created:** 2026-10-20 (lettered into the TKT-207 family per user direction; re-cut from a same-day-freed precursor family — see the [parent row 20](TKT-207-live-session-connect.md) and `docs/sessions/2026-10-20.md`)
- **Linked sessions:** `docs/sessions/2026-10-20.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207i](TKT-207i-signal-join-ticket-plane.md) (dev-mint fixes land in the same signal binary the overlay exposes), [TKT-207j](TKT-207j-web-join-ticket-wiring.md) (the client's mint URL needs the exposed venue) — sequencing: i ∥ k may run in parallel waves per the max-2 rule

## Goal

The dev venue actually serves the signal socket.io plane and arms the dev mint, so the repaired flow (207i/207j) can run against the dev stack: port 33001 reachable from the dev web client, `CSPRNG_DEV_ISSUER=1` present in the dev overlay only, TURN secret wired so the post-auth join ack cannot fail on an empty secret, and every touched env documented.

## Background / context

Diagnosis (carried from the defect report via the freed precursor family; full evidence in [parent row 20](TKT-207-live-session-connect.md) and `docs/sessions/2026-10-20.md`): `infrastructure/kustomize/base/signal.yaml` exposes only `PORT` (8080); the socket.io plane binds `SOCKETIO_PORT` (default 33001, `initialize_socketio.rs:59-101`) and nothing exposes it (Service 8080 only; Tilt forwards 8081 at `Tiltfile:249-252`); `CSPRNG_DEV_ISSUER` is set nowhere (dev `/mint` 403s); `SignalingConfig::default()` has an empty `turn_secret` (`mod.rs:104`) with no env wiring, so every post-auth join ack fails `Error { error: "empty secret" }` (`turn_mint.rs:89-91`).

## Scope

- In scope:
  - Dev overlay (kustomize + Tiltfile): expose the socket.io plane (Service port 33001 named `socketio`, Tilt port-forward), set `CSPRNG_DEV_ISSUER=1` (dev overlay only).
  - `CSPRNG_TURN_SECRET` wiring: injected into the signal deployment AND the coturn deployment (dev overlay) with the TKT-207a-recorded TURN contract values.
  - `apps/signal/env.example`: document `CSPRNG_DEV_ISSUER`, `SOCKETIO_PORT`, `CSPRNG_TURN_SECRET`.
  - Static/mechanical verification only (bars; no cluster mutations by the agent).
- Out of scope / non-goals:
  - Production overlay rollout (parent non-goal).
  - Signal rust code (207i), web code (207j), mint-authority design (207l).
  - Running/mutating cluster resources (hard rule 5 — applying is the user's tilt-up).
  - TURN algorithm/quota/rotation contract values — read from [TKT-207a](TKT-207a-precode-gates.md) rows verbatim.
- Boundary statements:
  - Consumes the env names/semantics of 207i (`CSPRNG_DEV_ISSUER` gate, `SOCKETIO_PORT`) and [TKT-207a](TKT-207a-precode-gates.md)'s TURN rows — owns only the deployment/env plumbing.
  - Consumes `docs/runbooks/turn-lifecycle.md` and TKT-207f's landed coturn manifest for where the coturn-side env lands.

## Implementation details

- **Service port (pinned):** `base/signal.yaml` Service gains `name: socketio, port: 33001, targetPort: socketio-port`; container gains `SOCKETIO_PORT: "33001"` + matching containerPort.
- **Tilt exposure (pinned):** `Tiltfile` adds a 33001 port-forward on the signal resource (beside the 8081 forward), so the dev web client reaches `http://localhost:33001`.
- **Dev overlay env (pinned — dev overlay only, never base):** `CSPRNG_DEV_ISSUER: "1"` on signal; `CSPRNG_TURN_SECRET` sourced from the TKT-207a `G-TURN-LIFECYCLE`/`TURN-LIFECYCLE` recorded secret contract (same value both sides: signal + coturn deployments).
- **env.example (pinned):** three entries, one-line comments each: `CSPRNG_DEV_ISSUER` (dev-only socketio issuer gate), `SOCKETIO_PORT` (socket.io plane bind port, default 33001), `CSPRNG_TURN_SECRET` (TURN static-auth secret shared with coturn).
- **Web env note (pinned):** the dev web client's signal URL (`NEXT_PUBLIC_SIGNAL_URL` vs loop-debug's `NEXT_PUBLIC_DEV_ISSUER_URL`) is reconciled by 207j's decision log — this child documents whichever name that choice lands on in the Tilt/env wiring.

## Plan

1. Manifest/service/Tiltfile edits (AC1–AC2).
2. Dev overlay env + TURN secret wiring (AC3).
3. env.example docs (AC4).
4. devops-qa verification + doc-integrity gate; devops-lead close-out with SHAs.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-20 | **Re-cut from the same-day-freed precursor family's devops child: the `CSPRNG_ROOM_TICKET_SECRET` shared-k8s-Secret wiring is DELETED; kept — port 33001 exposure, `CSPRNG_DEV_ISSUER=1`, `CSPRNG_TURN_SECRET`, env docs** | The current implementation has no cross-service consumer to share a room-ticket secret with (signal is the only minter); provisioning a secret with no consumer would invite accidental reuse. Any production ticket-secret wiring follows [TKT-207l](TKT-207l-mint-authority-adr.md)'s ADR outcome (which may confirm the Core-mints posture and re-introduce it under its own cut). The exposure/arming problem itself is unchanged. | Keep the secret provisioned one-sided (rejected: speculative configuration with no consumer in any decided design; the ADR outcome drives any re-add) |
| 2026-10-20 | Wire `CSPRNG_TURN_SECRET` here even though auth is the reported symptom | Parent Risks measured the join ack failing `Error { error: "empty secret" }` immediately after auth passes; leaving it unwired would trade the unauthorized for a join failure during the composed proof (parent AC50) and double round-trips. | Defer to TKT-207g (rejected: 207g observes, does not wire) |
| 2026-10-20 | Production values never enter base manifests; dev posture only | The TKT-207 child tree's consistent rule: base is posture-neutral; dev-only dev-issuer gates and dev secrets live in the overlay. | Dev-only values in base (rejected: arms a dev mint in any non-dev compose of signal) |

## Acceptance criteria

- [ ] **AC1** — Service exposes socket.io: base `signal.yaml` carries a named `socketio` port on 33001 and the deployment carries `SOCKETIO_PORT`. Pass bar: `rg -n 'socketio|SOCKETIO_PORT' infrastructure/kustomize/base/signal.yaml` exits 0 with a port entry and an env entry.
- [ ] **AC2** — Tilt forwards 33001 on the signal resource. Pass bar: `rg -n '33001' Tiltfile` exits 0.
- [ ] **AC3** — Dev overlay env: `CSPRNG_DEV_ISSUER=1` on signal; `CSPRNG_TURN_SECRET` injected into signal + coturn (dev overlay paths). Pass bar: `rg -n 'CSPRNG_DEV_ISSUER|CSPRNG_TURN_SECRET' infrastructure/kustomize/` exits 0 with matches in dev-overlay paths.
- [ ] **AC4** — env.example documents all three envs: `rg -c 'CSPRNG_DEV_ISSUER|SOCKETIO_PORT|CSPRNG_TURN_SECRET' apps/signal/env.example` exits 0 with count ≥ 3.
- [ ] **AC5** — Gates: `node scripts/gate-doc-integrity.mjs` exits 0 (no new REGRESSION); a mechanical yaml parse of touched manifests exits 0 (named in Verification). Pass bar as written.

## AC waivers

## Verification

## Files touched (TKT-207k)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207k-dev-venue-signaling-exposure.md | cut 2026-10-20 (this file) | TBD |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- Base-vs-overlay split: the socketio port in base must stay posture-neutral; if `signal.yaml` has no overlay structure, record the base-change rationale (port exposure ONLY) in the decision log.
- Applying manifests is the user's tilt-up; composed proof rides parent AC50.
