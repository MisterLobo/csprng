<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-286d — Dev venue signaling exposure + shared secret wiring + env docs

- **Type:** feature
- **Priority:** P1
- **Tags:** devops, backend
- **Status:** draft
- **Responsible agent:** devops-deploy (implementer; parent TKT-286)
- **Agents (lifecycle):** supervisor (author/cutter); devops-deploy (implementer, pending); devops-qa (testing, pending); devops-lead (closer, pending)
- **Created:** 2026-10-20
- **Linked sessions:** `docs/sessions/2026-10-20.md`
- **Parent:** [TKT-286](TKT-286-join-ticket-issuance.md)

## Goal

The dev venue actually exposes the signal socket.io plane and provides both ends the room-ticket credentials, so the repaired flow ([TKT-286a](TKT-286a-core-session-ticket-mint.md)/[TKT-286b](TKT-286b-web-join-ticket-wiring.md)/[TKT-286c](TKT-286c-signal-room-ticket-provisioning.md)) can run against the dev stack: port 33001 reachable, `CSPRNG_DEV_ISSUER=1` and `CSPRNG_ROOM_TICKET_SECRET` present in the dev overlay only, TURN secret wired so the post-auth join ack cannot fail on an empty secret, and every new env documented.

## Background / context

Parent diagnosis: [TKT-286](TKT-286-join-ticket-issuance.md) Background §3 and Risks (next failure). At HEAD: `infrastructure/kustomize/base/signal.yaml` exposes only `PORT` (8080); the socket.io plane binds `SOCKETIO_PORT` (default 33001, `initialize_socketio.rs:59-101`) and nothing exposes it (Service 8080 only; Tilt forwards 8081 at `Tiltfile:249-252`; no Ingress for 33001); `CSPRNG_DEV_ISSUER` is set nowhere (dev `/mint` 403s without it); `CSPRNG_ROOM_TICKET_SECRET` does not exist yet at all; `SignalingConfig::default()` has an empty `turn_secret` (`apps/signal/src/rtc/signaling/mod.rs:104`) with no env wiring (`initialize_socketio.rs:67`) so every join ack fails `Error { error: "empty secret" }` (`turn_mint.rs:89-91`) even after auth passes.

## Scope

- In scope:
  - Dev overlay (kustomize + Tiltfile): expose the socket.io plane (Service port 33001 named `socketio`, Tilt port-forward resource/entry), and set `CSPRNG_DEV_ISSUER=1` in the dev overlay only.
  - Shared secret wiring: one k8s Secret carrying `CSPRNG_ROOM_TICKET_SECRET` (and `CSPRNG_TURN_SECRET` with the TKT-207a-recorded values for the TURN contract) injected as env into BOTH the signal deployment and the core deployment (dev overlay).
  - `apps/signal/env.example`: document `CSPRNG_DEV_ISSUER`, `SOCKETIO_PORT`, `CSPRNG_ROOM_TICKET_SECRET`, `CSPRNG_TURN_SECRET` with the values the parent pins.
  - Static/mechanical verification of the manifest changes (bars below; no cluster mutations by the agent).
- Out of scope / non-goals:
  - Production overlay rollout (parent non-goal) — changes are dev-overlay-scoped; base manifests are touched ONLY where the change is posture-neutral and required for the overlay to compose.
  - Signal rust code (286c), Core/gateway code (286a), web (286b).
  - Running/mutating cluster resources or Tilt sessions (hard rule 5: no running services without the user's explicit instruction — implementation is file-level; applying is the user's tilt-up).
  - TURN algorithm/quota/rotation contract values — read from [TKT-207a](TKT-207a-precode-gates.md) rows verbatim, never re-derived here.
- Boundary statements:
  - Consumes the env names and semantics pinned by the parent's Implementation details and [TKT-286a](TKT-286a-core-session-ticket-mint.md)/[TKT-286c](TKT-286c-signal-room-ticket-provisioning.md) implementations (`CSPRNG_ROOM_TICKET_SECRET`, kid `room-ticket-v1`; `CSPRNG_TURN_SECRET`; `SOCKETIO_PORT`) — owns only the deployment/env exposure half; the consumers own their code paths.
  - Consumes the TKT-207a `TURN-LIFECYCLE` rows and `docs/runbooks/turn-lifecycle.md` for the TURN secret's contract — the turn-coturn trust relationship (matching `static-auth-secret`/realm) is that gate's provenance; this child wires the env plumbing only.

## Implementation details

- **Service port (pinned):** `infrastructure/kustomize/base/signal.yaml` Service gains a second port: `name: socketio, port: 33001, targetPort: socketio-port`; the container gains `SOCKETIO_PORT: "33001"` in env, plus the matching containerPort declaration if the deployment schema carries one.
- **Tilt exposure (pinned):** `Tiltfile` adds a port-forward for 33001 on the signal resource (beside the existing 8081 forward at `Tiltfile:249-252`), so the web client's `NEXT_PUBLIC_SIGNAL_URL` can reach `http://localhost:33001` in dev.
- **Dev overlay env (pinned — dev overlay only, never base):**
  - `CSPRNG_DEV_ISSUER: "1"` on the signal deployment.
  - Shared k8s Secret `room-ticket-secret` with `CSPRNG_ROOM_TICKET_SECRET` (generate at overlay apply or checked-in dev placeholder — pin ONE of the two in the ticket at implementation and record the choice in the decision log; a checked-in dev value must be explicitly labeled dev-only in the Secret manifest comment, never a production-grade value).
  - `CSPRNG_TURN_SECRET` sourced from the TKT-207a-recorded `G-TURN-LIFECYCLE` secret contract (the dev coturn's `static-auth-secret` value — same value both sides), injected into the signal deployment AND the coturn deployment so both hold the same dev secret.
- **env.example (pinned):** four entries added with one-line comments each: `CSPRNG_DEV_ISSUER` (dev-only socketio issuer gate), `SOCKETIO_PORT` (socket.io plane bind port, default 33001), `CSPRNG_ROOM_TICKET_SECRET` (HS256 room-ticket signing secret shared with core), `CSPRNG_TURN_SECRET` (TURN static-auth secret shared with coturn).

## Plan

1. Manifest/service/Tiltfile edits (bars AC1–AC2 hermetic: grep/yaml parse).
2. Dev overlay env + Secret wiring (AC3).
3. env.example docs (AC4).
4. devops-qa verification of bars + doc-integrity gate; devops-lead close-out with SHAs.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-20 | Wire `CSPRNG_TURN_SECRET` in this child even though auth is the reported symptom | The parent Risks row measured that a join ack fails `Error { error: "empty secret" }` right after auth passes; leaving it unwired would trade an unauthorized for a join failure during the composed AC2 proof and double the round-trips through the parent. | Defer to TKT-207g (rejected: 207g observes; it does not wire) / defer to 286c (rejected: turn config is deployment env, the devops lane's surface) |
| 2026-10-20 | Dev-only values may be checked-in placeholders explicitly labeled dev-only | Dev overlay secrets are throwaway by design (the pgtest venue's precedent: disposable, pod-scoped) and a generated-at-apply secret adds provisioning machinery no consumer asked for; the check-in is safe because the file is dev-overlay-scoped and fail-closed code (286a/c) refuses a weak/wrong secret into nothing dangerous — it just denies. | Generated-at-apply Secret (rejected: extra machinery; dev residue tracking problem) / reuse the coturn dev secret for room tickets (rejected: one key two purposes collapses purpose separation the parent pins) |

## Acceptance criteria

- [ ] **AC1** — Service exposes socket.io: `infrastructure/kustomize/base/signal.yaml` carries a named `socketio` service port on 33001 and the deployment carries `SOCKETIO_PORT`. Pass bar: `rg -n 'socketio|SOCKETIO_PORT' infrastructure/kustomize/base/signal.yaml` exits 0 with a socketio port entry and a SOCKETIO_PORT env entry in its output.
- [ ] **AC2** — Tilt forwards 33001: `Tiltfile` contains a port-forward resource/entry for 33001 on the signal resource. Pass bar: `rg -n '33001' Tiltfile` exits 0 with a port-forward context line in its output.
- [ ] **AC3** — Dev overlay env: the dev overlay sets `CSPRNG_DEV_ISSUER=1` on signal and injects the shared secret env (`CSPRNG_ROOM_TICKET_SECRET`, `CSPRNG_TURN_SECRET`) into signal + core (+ coturn for the TURN one). Pass bar: `rg -n 'CSPRNG_DEV_ISSUER|CSPRNG_ROOM_TICKET_SECRET|CSPRNG_TURN_SECRET' infrastructure/kustomize/` exits 0 with matches scoped to the dev overlay paths plus the base/containerPort-neutral touch where required.
- [ ] **AC4** — env.example documents all four envs: `rg -c 'CSPRNG_DEV_ISSUER|SOCKETIO_PORT|CSPRNG_ROOM_TICKET_SECRET|CSPRNG_TURN_SECRET' apps/signal/env.example` exits 0 with count ≥ 4.
- [ ] **AC5** — Gates: `node scripts/gate-doc-integrity.mjs` exits 0 (no new REGRESSION); yaml files under `infrastructure/` parse (spot-run the repo's manifest validation if one exists, else `kubectl apply --dry-run=client -f` is NOT run without user instruction — a python/yq parse or equivalent mechanical check suffices and is named in Verification). Pass bar: doc-integrity exit 0; the mechanical yaml check recorded with its exit code.

## AC waivers

## Verification

## Files touched (TKT-286d)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-286d-dev-venue-signaling-exposure.md | child cut (this file) | TBD |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- Base-vs-overlay split: signal.yaml's socketio port may be posture-neutral enough for base, but `CSPRNG_DEV_ISSUER` and dev secrets MUST land in the dev overlay only — if the file has no overlay structure, the implementer records the base change rationale in the decision log (posture-neutral port exposure ONLY).
- Applying manifests to the cluster is the user's tilt-up (hard rule 5); the child's bars are static/mechanical and composed verification rides the parent AC2/TKT-207g lane.
