# Ticket: ADR-022 pre-code gates — license rows, interim enforcement, auth provenance, base image

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, devops, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter (pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)

## Goal

All nine ADR-022 pre-code gates are recorded, implemented, and green before any RTC code is admitted: `G-RTC-LICENSE-ROWS`, `G-INTERIM-RTC-ENFORCEMENT`, `G-SIGNAL-AUTH-PROVENANCE`, `G-SIGNAL-BASE-IMAGE`, `G-COTURN-IMAGE`, `G-TURN-LIFECYCLE`, `G-RTC-ISOLATION`, `G-RENOVATE-WAIVER`, `G-OPENBAO-PROVENANCE`.

## Background / context

ADR-022 is `accepted` (2026-09-25) but explicitly defers nine pre-code/pre-production gates (`ADR-022:355-363`). These gates block RTC code admission per `ADR-022:322-328`. TKT-207 Phase A owns clearing them; this ticket is that phase as an independently-landable child so each gate's owner can work and close their slice without waiting on the full pipeline.

## Scope

- In scope:
  - **G-RTC-LICENSE-ROWS** (research-lead): Add missing registry rows for `socketioxide`, `socketioxide-redis`, `socket.io-client`, `mediasoup-client`, `libopus`, `libvpx`, `OpenH264`, `coturn-delta`, `openbao` Rust crate (`ADR-022:359`).
  - **G-INTERIM-RTC-ENFORCEMENT** (devops-ci): Commit `testdata/rtc/interim-vectors.json` + `testdata/rtc/interim-env-allowlist.txt`; land `rtc-interim-deny` CI job with negative fixtures (`ADR-022:362`).
  - **G-SIGNAL-AUTH-PROVENANCE** (backend-auth): Record numeric JWKS max-age, revocation-propagation bound, unauthenticated-socket deadline (`ADR-022:363`).
  - **G-SIGNAL-BASE-IMAGE** (devops-deploy): Dockerfile Rust ≥1.94 bump (`ADR-022:356`).
  - **G-COTURN-IMAGE** (devops-deploy): Resolve registry digest for `coturn/coturn:4.18.0-r0` (`ADR-022:357`).
  - **G-TURN-LIFECYCLE** (devops-deploy): Record five TURN lifecycle values — TTL, revocation, username grammar, rotation, quotas (`ADR-022:361`).
  - **G-RTC-ISOLATION** (devops-deploy): Prove parent/worker CPU, memory, queue, rate, panic-supervision controls (`ADR-022:360`).
  - **G-RENOVATE-WAIVER** (Supervisor): Record AGPL waiver approval (`ADR-022:358`).
  - **G-OPENBAO-PROVENANCE** (research-lead): Record publisher-status verify (`ADR-022:355`).
- Out of scope:
  - Any RTC implementation code (mediasoup, socketioxide, Insertable Streams).
  - Proto reconciliation (owned by TKT-207 parent).
  - CI host selection (devops-ci decision, recorded as handoff).

## Plan

1. research-lead adds missing license registry rows through the license flow.
2. devops-ci commits interim vectors + env allowlist, lands `rtc-interim-deny` CI job with negative fixtures.
3. backend-auth records numeric auth bounds (JWKS max-age, revocation bound, socket deadline).
4. devops-deploy bumps base image, resolves coturn digest, records TURN lifecycle values, proves isolation controls.
5. Supervisor records Renovate waiver status.
6. research-lead records OpenBao provenance verify result.
7. QA gate: verify all gates green.
8. Lead close-out.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Cut as TKT-207a child of TKT-207 | User directive 2026-10-07: "cut execution tickets for the whole ADR-022 pipeline." Pre-code gates are the first phase and must clear before any RTC code; making them independently landable lets each gate's owner work in parallel. | Keeping gates inside TKT-207's phase map (rejected: not independently landable; gates block all other children). |

## Acceptance criteria

- [ ] **AC1** — `G-RTC-LICENSE-ROWS`: All missing registry rows exist in `license-policy.md`. Pass bar: `rg -F 'socketioxide' docs/architecture/license-policy.md` exits 0, `rg -F 'socket.io-client' docs/architecture/license-policy.md` exits 0, `rg -F 'mediasoup-client' docs/architecture/license-policy.md` exits 0, `rg -F 'libopus' docs/architecture/license-policy.md` exits 0, `rg -F 'libvpx' docs/architecture/license-policy.md` exits 0, `rg -F 'OpenH264' docs/architecture/license-policy.md` exits 0.
- [ ] **AC2** — `G-INTERIM-RTC-ENFORCEMENT`: `testdata/rtc/interim-vectors.json` committed, valid JSON, no secrets. Pass bar: `git ls-files --error-unmatch testdata/rtc/interim-vectors.json` exits 0; `python3 -m json.tool testdata/rtc/interim-vectors.json > /dev/null` exits 0; `rg -i 'BEGIN [A-Z ]*PRIVATE KEY' testdata/rtc/` exits 1.
- [ ] **AC3** — `G-INTERIM-RTC-ENFORCEMENT`: `testdata/rtc/interim-env-allowlist.txt` committed, no wildcards. Pass bar: `git ls-files --error-unmatch testdata/rtc/interim-env-allowlist.txt` exits 0; `rg '[\*\?]' testdata/rtc/interim-env-allowlist.txt` exits 1.
- [ ] **AC4** — `G-INTERIM-RTC-ENFORCEMENT`: `rtc-interim-deny` CI job exists and is required. Pass bar: `rg -F 'rtc-interim-deny' <ci-config-path>` exits 0.
- [ ] **AC5** — `G-SIGNAL-AUTH-PROVENANCE`: Numeric JWKS max-age, revocation-propagation bound, and unauthenticated-socket deadline recorded. Pass bar: this ticket's decision log carries all three values with units.
- [ ] **AC6** — `G-SIGNAL-BASE-IMAGE`: Dockerfile on Rust ≥1.94. Pass bar: `rg 'rust:1\.(9[4-9]|[1-9][0-9])' infrastructure/dockerfiles/signal.Dockerfile` exits 0; `rg -F 'rust:1.81' infrastructure/dockerfiles/signal.Dockerfile` exits 1.
- [ ] **AC7** — `G-COTURN-IMAGE`: coturn digest resolved and committed. Pass bar: `rg -F '@sha256:' infrastructure/kustomize/base/turn.yaml` exits 0.
- [ ] **AC8** — `G-TURN-LIFECYCLE`: All five values recorded. Pass bar: this ticket's decision log carries TTL, revocation mechanism, username grammar, rotation story, and quota values.
- [ ] **AC9** — `G-RTC-ISOLATION`: Load/fault evidence recorded. Pass bar: this ticket's Verification names the evidence.
- [ ] **AC10** — `G-RENOVATE-WAIVER`: Waiver status recorded. Pass bar: this ticket's decision log records the approval or the continued block.
- [ ] **AC11** — `G-OPENBAO-PROVENANCE`: Publisher-status verify recorded. Pass bar: this ticket's decision log records the result.

## Verification

<To be filled by implementer>

## Audit (QA result + close-out)

<To be filled by QA>

## Risks / open questions

- No CI host exists in this repo today; devops-ci must select one before AC4 can be fully green.
- G-TURN-LIFECYCLE values require product/security input; the accountable owners must supply them.
