# Ticket: Signal runtime — Rtc gRPC service + TURN integration (CreateRoom/DestroyRoom, coturn credentials)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: unnamed agent (`aff8e427`, its session section names no agent); author/cutter: backend-lead (2026-10-07 reconciliation); implementer: backend-dev (pending, Rust — `Rtc` service, TURN minting, `build.rs`); implementer: backend-lead (pending — proto/`buf.yaml` reconciliation); implementer: devops-ci (pending — `buf` CI job, AC14–AC16); disposition co-decider: architect (pending — AC11); security review: security (pending — `DestroyRoom` revocation); testing: backend-testing (pending); QA: backend-qa (pending); doc-integrity: devops-qa (pending); closer: backend-lead (pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207a](TKT-207a-precode-gates.md), [TKT-207b](TKT-207b-signal-sfu-core.md)

## Goal

The signal runtime serves the `Rtc` gRPC service (`CreateRoom`, `DestroyRoom`, `RoomStatus`, `HealthCheck`) on its tonic server. `CreateRoom` returns a `router_id` and TURN tuple; `DestroyRoom` revokes the TURN credential. Room state is stored in Valkey with TTL. TURN credentials are minted per-session via HMAC from the room JWT `jti` + L3 platform key.

_Added 2026-10-07 (decision-log row 2):_ the `Rtc` contract it serves is reconciled and gated — `buf build` / `buf lint` / `buf breaking` are clean in `proto/`, `rtc.proto` (and not `group.proto`) is compiled by `apps/signal/build.rs`, and a required `buf` CI job keeps it that way.

## Background / context

ADR-022 D5 selects coturn with per-session HMAC credentials (`ADR-022:238-263`). D6 establishes Temporal driving lifecycle via the `Rtc` gRPC service (`ADR-022:264-279`). D7 defines the proto contract (`ADR-022:280-297`). This ticket implements the gRPC service and TURN credential minting. It depends on TKT-207a (pre-code gates, especially `G-TURN-LIFECYCLE` and `G-COTURN-IMAGE`) and TKT-207b (SFU core — `CreateRoom` creates a Router).

_Added 2026-10-07:_ [ADR-022 D7](../adr/ADR-022-webrtc-sfu-signaling.md#d7--proto-contracts-protocsprngrtcv1rtcproto) records `rtc.proto`/`group.proto` as landed-but-unreconciled drafts and says reconciliation and the `buf` CI gate land together after acceptance. The parent measured on 2026-10-03 ([TKT-207 Verification](TKT-207-live-session-connect.md)): `cd proto && buf build` exits 0; `cd proto && buf lint` exits **100** with 10 STANDARD violations (`SERVICE_SUFFIX` ×2, `RPC_REQUEST_RESPONSE_UNIQUE` ×5, `RPC_REQUEST_STANDARD_NAME` ×5); `cd proto && buf breaking --against '../.git#branch=main,subdir=proto'` exits 0. No D6 caller exists yet — the Temporal `LiveSessionWorkflow` is a named follow-up outside TKT-207 ([parent decision-log row 10](TKT-207-live-session-connect.md#decision-log-reasoning-required)); TKT-207g drives this service from an e2e harness.

**Rust QA constraint (cited from [TKT-207 decision-log row 5](TKT-207-live-session-connect.md#decision-log-reasoning-required), carried 2026-10-07):** this lane's QA gate is `cargo build -p signal`, `cargo test -p signal`, `cargo clippy -p signal --all-targets -- -D warnings` and `cargo fmt -p signal -- --check` — not the Go gate (`go test -coverprofile`, `go vet`) written in `AGENTS.md`, which cannot run against a Rust crate. Coverage is recorded **`verify`-not-run** unless a coverage tool is installed (`cargo-llvm-cov` and `cargo-tarpaulin` were absent as of 2026-10-03); installing one is a license-first adoption decision ([license-policy.md](../architecture/license-policy.md)), never a side effect of this ticket. The doc-integrity gate (`node scripts/gate-doc-integrity.mjs`, devops-qa) stays the final gate.

## Prerequisites + STOP LINE (carried from [TKT-207 Prerequisites](TKT-207-live-session-connect.md#prerequisites), 2026-10-07)

- **Live venues this ticket touches:** the dev Valkey (AC4) and a coturn reachable with a matching `static-auth-secret`/realm (AC5, AC6). _Superseded 2026-10-07 (decision-log row 7): AC5/AC6 are now hermetic and touch no venue; the dev Valkey for AC4 is the only live venue here._ Reach them through the repo dev-infra entrypoint (`bash scripts/setup-local.sh`, then Tilt) — and only on the user's explicit instruction to run services (`docs/house-rules.md` hard rule 5).
- **coturn sequencing:** the k8s coturn manifest lands in [TKT-207f](TKT-207f-temporal-infrastructure.md), which starts after this ticket. AC5/AC6 therefore need a coturn provided by the `G-TURN-LIFECYCLE` proof work in TKT-207a, or they stay not-run under the STOP LINE until one exists.
- **coturn sequencing — corrected 2026-10-07 (decision-log row 7):** the bullet above over-claimed. Per the security lane ([TKT-207a](TKT-207a-precode-gates.md) Handoffs, "TURN venue for TKT-207d AC5/AC6"), TKT-207a's proof container is throwaway and committed nowhere, so it is **not** a venue for this ticket. The first real coturn is the one [TKT-207f](TKT-207f-temporal-infrastructure.md) deploys, and TKT-207f starts after this ticket. So: **AC5 and AC6 are hermetic** (a coturn-side test double plus the non-secret interim vectors), and the **live** proof that coturn accepts a minted credential is [TKT-207g](TKT-207g-integration-loop-close.md) AC5 (a relay-only session on the venue 207f provisions), with live revocation in TKT-207g AC2. No AC in this ticket depends on a coturn being reachable.
- **STOP LINE:** if a venue is unreachable, run every hermetic test, record the AC as **not-run** with the exact missing path/port/credential, and **stop** — never improvise access, never point a test at a shared venue, never mark the box. An AC that closes on "the cluster was down" has closed on nothing.

## Scope

- In scope:
  - `Rtc` tonic service registered beside existing services (`apps/signal/src/grpc.rs` `build_grpc_services` is the seam).
  - `CreateRoom` returns `router_id` + TURN tuple (`turn_username`, `turn_credential`, `turn_ttl_seconds`).
  - `DestroyRoom` performs TURN revocation (not just map deletion).
  - `RoomStatus` and `HealthCheck` RPCs.
  - Room state in Valkey with TTL = room lifetime + grace.
  - TURN credential minting: HMAC-SHA256 from room JWT `jti` + L3 platform key, with `use-auth-secret` / `static-auth-secret` compatibility. _Corrected 2026-10-07 (decision-log row 8): the HMAC algorithm is the one TKT-207a records in its `TURN-LIFECYCLE(username)` row (`alg: hmac-sha1` or `hmac-sha256`). coturn's TURN REST API uses HMAC-SHA1 (security finding, `verify` against the 4.18.0-r0 tag), while [ADR-022:82](../adr/ADR-022-webrtc-sfu-signaling.md#L82) says SHA-256. That mismatch is an architect handoff in the [parent](TKT-207-live-session-connect.md#handoffs-named-with-owners--never-inside-an-ac-box), not decided here._
  - `rtc.proto` wired into `apps/signal/build.rs`.
  - _Added 2026-10-07 (old parent AC1–AC5 + the `buf` half of AC12, parent decision-log row 12):_ `rtc.proto` re-validated against D7 field-by-field; `proto/buf.yaml` reconciled until `buf lint` exits 0 (default: `ignore_only` rows for `rtc.proto`, following the `proto/buf.yaml:7-25` precedent — parent decision-log row 4); `group.proto` kept out of `build.rs` (parent row 2); `include_proto!("csprng.rtc.v1")` + `RtcServer` registration; the `buf` CI job (lint + breaking) as a required check.
- Out of scope:
  - SFU core (TKT-207b).
  - socket.io signaling (TKT-207c).
  - Client-side code (TKT-207e).
  - Temporal workflow code (TKT-207f). _2026-10-07: not in TKT-207f either — the `LiveSessionWorkflow` is a named follow-up outside TKT-207 (parent row 10)._
  - coturn k8s manifest (TKT-207f).
  - **Deciding the `group.proto` disposition** — architect + backend-lead call (parent row 4, Risks Q1); this ticket requires it to be **recorded** (AC11) before `buf lint` can be claimed (AC12).
  - **Choosing the CI host** — devops-ci, recorded in the [parent Handoffs](TKT-207-live-session-connect.md#handoffs-named-with-owners--never-inside-an-ac-box); AC14–AC16 consume it through two parameters.

## Named prerequisites / handoffs (never inside an AC box)

- **`group.proto` disposition** — owner **architect + backend-lead**. Recommendation on file (parent Risks Q1): a separate, explicitly recorded lint `ignore` path for `group.proto` until a group ADR accepts it; alternatives (fix in place, delete) are open. The deciding lanes append **one** decision-log row to this ticket whose decision cell begins with the literal `DISPOSITION(group.proto):` followed by the choice and its reasoning; AC11 checks for exactly that row. AC12 must not start before AC11 is checked.
- **CI host + required-check probe** — owner **devops-ci**. With the host decision, devops-ci records two values in this ticket's Verification: `CSPRNG_CI_CONFIG` (repo-relative path of the CI config that defines the `buf` job) and `CSPRNG_CI_REQUIRED_CHECKS_CMD` (a read-only command that prints the host's required-check names for the default branch). Until both exist, AC14–AC16 exit 1 by construction and stay unchecked. _Values (2026-10-07, user ruling):_ `CSPRNG_CI_CONFIG=.argo/workflows/ci.yaml` with jobs named `buf` and `rtc-interim-deny`; `CSPRNG_CI_REQUIRED_CHECKS_CMD='yq '.spec.templates[].name' .argo/workflows/ci.yaml | grep -E '^(rtc-interim-deny|buf)$''`. If the host cannot express required checks (parent Risk R8), AC16 stays unchecked and is escalated — never waived here.

## Plan

1. Re-validate `rtc.proto` against D7 (opaque tenancy tuple, no PII, no credential field that would ride a URL); record the reconciliation in this decision log.
2. Wire `rtc.proto` into `apps/signal/build.rs` (compile list + `rerun-if-changed`); keep `group.proto` out.
3. `tonic::include_proto!("csprng.rtc.v1")`; register `RtcServer` in `build_grpc_services`.
4. Obtain the `DISPOSITION(group.proto):` row (architect + backend-lead), then reconcile `proto/buf.yaml` until `buf lint` exits 0; confirm `buf build` and `buf breaking` stay green.
5. Implement `CreateRoom` RPC (returns `router_id` + TURN tuple).
6. Implement `DestroyRoom` RPC (revokes TURN credential).
7. Implement `RoomStatus` + `HealthCheck` RPCs.
8. Store room state in Valkey with TTL.
9. Implement TURN credential minting with the HMAC algorithm recorded in TKT-207a's `TURN-LIFECYCLE(username)` row (corrected 2026-10-07; was "HMAC-SHA256").
10. devops-ci lands the `buf` job on the chosen host and records the two AC parameters.
11. QA gate: `cargo build`, `cargo test`, `cargo clippy`, `cargo fmt` (Rust QA constraint above); coverage `verify`-not-run; STOP LINE for live ACs.
12. Lead close-out; append the handoff line(s) to the [parent Handoff log](TKT-207-live-session-connect.md) in the same commit as the last checked box (next: TKT-207f; TKT-207e once TKT-207c is also `done`).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Cut as TKT-207d child of TKT-207 | User directive 2026-10-07. The gRPC service and TURN integration are distinct from SFU core and signaling; they have their own proto, state, and credential logic. | Keeping gRPC+TURN inside TKT-207 Phase D (rejected: not independently landable; depends on SFU core but has its own close bar). |
| 2026-10-07 | **This ticket absorbs the orphaned contracts half of old parent Phase A:** old AC1 (`buf build`) as AC10, AC2 (`buf lint`) as AC12 with its disposition precondition as AC11, AC3 (`buf breaking`) as AC13, the `group.proto`-absent half of AC4 as AC7, AC5 as AC8 + AC9, and the `buf` half of AC12 as AC14–AC16. Pass bars are the parent's exact commands, split to one outcome each. | Supervisor assignment after the draft-to-open NO-GO (parent decision-log row 12): these ACs belonged to no child, so the decomposition had silently dropped the proto gate. They sit here because the `Rtc` service is the only consumer of `rtc.proto` and its `build.rs` wiring is already in this scope (AC1); splitting the contract from its only implementation would create a child that cannot prove its contract is the one served. | (a) Leave them on the parent. Rejected: re-creates the double-booking defect. (b) Put them in TKT-207a. Rejected: 207a is the gates lane edited by security; proto reconciliation is contracts work. (c) A new TKT-207h for proto. Rejected: one more child for five greps on files this ticket already edits, and it would be gated before 207d anyway. |
| 2026-10-07 | **The `group.proto` disposition is a named prerequisite with a mechanical check (AC11), not a decision made here.** | Parent decision-log row 4 and Risks Q1 assign the call to architect + backend-lead. I am backend-lead but not certain the lint `ignore` path beats a future group ADR's needs, and a wrong suppression is a hole in a fail-closed gate (ADR-022:234 forbids blanket allow/waiver switches). The row-prefix regex matches only a decision-log row whose decision cell begins with the literal token, so prose elsewhere in this file cannot satisfy it. | (a) Decide `ignore` now. Rejected: not certain; architect is a required co-decider. (b) Fold the disposition into AC12's bar as the parent did. Rejected: two outcomes in one box (AC STANDARD rule 1). |
| 2026-10-07 | **CI ACs take their CI config path and required-check command as parameters (`CSPRNG_CI_CONFIG`, `CSPRNG_CI_REQUIRED_CHECKS_CMD`) recorded by devops-ci, and each bar starts with `test -n`.** | No CI host exists in the repo (parent Verification) and choosing one is devops-ci's call in a parallel lane. The parent's `<ci-config-path>` was a placeholder that cannot be run. With the guard, an unset parameter exits 1, so the boxes cannot pass vacuously and need no edit when the host is chosen. | (a) Literal placeholder path. Rejected: not runnable. (b) Guess a provider path such as `.github/workflows/`. Rejected: pre-empts devops-ci and would be wrong if another host is chosen. (c) Defer the `buf` CI ACs out of TKT-207. Rejected: ADR-022 D7 says the gate lands with the reconciliation. |
| 2026-10-07 | **STOP LINE restored on AC4 (live Valkey) and extended to AC5/AC6 (coturn)**; Prerequisites block carried from the parent. | Defect 5: the decomposition dropped the parent's STOP LINE from old AC27, so AC4 could be read as passable on a hermetic run. AC5/AC6 need a coturn that this ticket does not provision and that TKT-207f only deploys later, so they need the same rule. | Keep AC4 as cut. Rejected: invites a pass on "the cluster was down". |
| 2026-10-07 | **Ownership filled; Rust QA constraint cited.** devops-ci implements AC14–AC16; architect co-decides AC11; security reviews the `DestroyRoom` revocation (G-TURN-LIFECYCLE item 2 is security-approved per ADR-022 D5). | Parent rows 5 and 14. | Single-lane roster. Rejected: three lanes act on this ticket and the dispatcher needs them named. |
| 2026-10-07 | **AC5 and AC6 become hermetic; no AC in this ticket needs a coturn. Live credential acceptance moves to TKT-207g AC5, and live revocation stays TKT-207g AC2.** The Prerequisites coturn bullet is corrected by an appended note, not rewritten. | The security lane found TKT-207a's proof container is throwaway and committed nowhere, so it is not a venue. Live coturn first exists when TKT-207f deploys it, and 207f starts after this ticket. With live bars here, AC5/AC6 could only ever be recorded not-run under the STOP LINE, and this ticket could never close. The code-level properties (the revocation path invoked; the HMAC computed per the recorded contract) are fully provable with a test double and the non-secret vectors. The deployment-level property (coturn accepts it) belongs on the first venue that has coturn, which is TKT-207g's. | (a) Keep the live bars and wait for 207f. Rejected: circular start order, since 207f depends on this ticket. (b) Treat TKT-207a's throwaway container as the venue. Rejected by security: committed nowhere, so not reproducible by a verifier. (c) Reverse the 207d/207f order. Rejected: delays the `Rtc` service behind a manifest it does not need (parent row 18). |
| 2026-10-07 | **The TURN HMAC algorithm is consumed from TKT-207a's `TURN-LIFECYCLE(username)` row (`alg: hmac-sha1` or `hmac-sha256`) instead of being hard-coded as SHA-256; the ADR-022:82 mismatch is routed to architect.** | Security found coturn's TURN REST password is HMAC-SHA1 (`verify` against the 4.18.0-r0 tag), while ADR-022:82 lists HMAC-SHA256. A child bar hard-coding SHA-256 would fail against a correct coturn-compatible implementation, and one hard-coding SHA-1 would pre-empt the recorded gate value and the ADR correction. Reading the row keeps one source of truth, and the bar exits 1 until the row exists. | Hard-code either algorithm. Rejected, as above. Edit ADR-022. Rejected: accepted ADR, architect's lane. |
| 2026-10-07 | **CI expected values recorded (`.github/workflows/ci.yml`, job `buf`), guards kept; AC16 tightened to `rg -Fx 'buf'`.** No `rg -E` occurrence exists in this ticket. | devops-ci recommended those values, pending the user's host ruling. Recording them tells devops-ci what to set without pinning the bars to an unratified host. An exact match on the required-check list means a check named for example `buf-format` cannot satisfy "the `buf` job is required", which matches TKT-207a's `rg -Fx 'rtc-interim-deny'` form. In ripgrep `-E` is `--encoding`, so any `rg -nE` would exit 2; a search of this file found none. | Pin the path in the bars. Rejected: pre-empts the ruling. Keep the substring match. Rejected: loose. |
| 2026-10-07 | **CI host ruled: Argo Workflows on the existing k3d cluster; repo is private.** `CSPRNG_CI_CONFIG=.argo/workflows/ci.yaml`; `CSPRNG_CI_REQUIRED_CHECKS_CMD='yq '.spec.templates[].name' .argo/workflows/ci.yaml \| grep -E '^(rtc-interim-deny\|buf)$''`. AC14–AC16 rewritten for Argo Workflows syntax. | User ruling 2026-10-07. The repo is private, so GitHub Actions' required-status-checks API is not applicable. Argo Workflows defines jobs as templates in the workflow spec; the required-check mechanism is a custom script using `yq` to extract template names and `grep -E` with anchored regex for exact matching. | (a) GitHub Actions. Rejected: repo is private, no GitHub Actions available. (b) Keep the old `.github/workflows/ci.yml` path. Rejected: no such file exists in the repo. |

## Acceptance criteria

- [ ] **AC1** — `rtc.proto` compiled by the signal runtime's canonical build. Pass bar: `rg -F 'rtc/v1/rtc.proto' apps/signal/build.rs` exits 0 and `rg -F 'rerun-if-changed' apps/signal/build.rs | rg -F 'rtc'` exits 0.
- [ ] **AC2** — All four RPCs served. Pass bar: `cargo test -p signal --test rtc_grpc -- --nocapture` exits 0 and its output shows `CreateRoom`, `DestroyRoom`, `RoomStatus`, `HealthCheck` each returning a response.
- [ ] **AC3** — `CreateRoom` returns `router_id` + TURN tuple; no PII beyond opaque ids. Pass bar: `cargo test -p signal --test rtc_grpc -- --nocapture` exits 0 and its output shows populated `router_id`/`turn_username`/`turn_credential`/`turn_ttl_seconds` plus a negative assertion on consumer email/display name.
- [ ] **AC4** — Room state in Valkey with TTL = room lifetime + grace. Pass bar: `CSPRNG_LIVE_VALKEY=1 VALKEY_TLS_CA=infrastructure/certs/dev-ca.crt cargo test -p signal --test rtc_room_state --features livevalkey -- --nocapture` exits 0 and its output shows a positive TTL. **Per the STOP LINE** (restored 2026-10-07): if the Valkey venue is unreachable, the hermetic run is pasted instead, this AC is recorded **not-run** with the exact missing path/port/credential, and the box stays unchecked.
- [ ] **AC5** — `DestroyRoom` performs TURN revocation, not just map deletion (hermetic; live revocation is TKT-207g AC2). Pass bar: `cargo test -p signal --test rtc_destroy_room -- --nocapture` exits 0 and its output shows the coturn-side revocation path of TKT-207a's `TURN-LIFECYCLE(revocation)` row invoked on a test double, plus a negative case where removing the room→router map entry alone is reported as **not** revoked. _(Rewritten 2026-10-07, decision-log row 7: it was a live-coturn bar with no venue this ticket could reach.)_
- [ ] **AC6** — TURN credential minting uses the HMAC algorithm TKT-207a recorded, in the coturn `use-auth-secret` form (hermetic; live acceptance is TKT-207g AC5). Pass bar: `alg=$(rg -o -m1 '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| TURN-LIFECYCLE\(username\): .*alg: (hmac-sha(1|256));' -r '$1' docs/tickets/TKT-207a-precode-gates.md) && test -n "$alg" && CSPRNG_TURN_ALG="$alg" cargo test -p signal --test rtc_turn_cred -- --nocapture` exits 0 (run in `bash`; exits 1 while TKT-207a has no `TURN-LIFECYCLE(username)` row). Its output shows the implementation's algorithm equal to `CSPRNG_TURN_ALG`, and the minted username and credential for the vector in `testdata/rtc/interim-vectors.json` equal to base64(HMAC-`$alg`(secret, username)). _(Rewritten 2026-10-07, decision-log rows 7–8: it hard-coded HMAC-SHA256 and a live `turnutils_uclient` run.)_
- [ ] **AC7** — `group.proto` is not compiled by the signal runtime (parent decision-log row 2). Pass bar: `rg -F 'group.proto' apps/signal/build.rs` exits 1 (no match).
- [ ] **AC8** — The `Rtc` tonic stubs are included in the signal crate. Pass bar: `rg -F 'include_proto!("csprng.rtc.v1")' apps/signal/src` exits 0.
- [ ] **AC9** — `RtcServer` is registered on the signal runtime's gRPC server beside the existing services. Pass bar: `rg -F 'RtcServer' apps/signal/src/grpc.rs` exits 0.
- [ ] **AC10** — `buf build` is clean across the whole module (regression-pins the `group.proto` import repair, `944a5d0a`). Pass bar: `cd proto && buf build` exits 0.
- [ ] **AC11** — The `group.proto` disposition is recorded by architect + backend-lead in this ticket's decision log. Pass bar: `rg '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| DISPOSITION\(group\.proto\):' docs/tickets/TKT-207d-signal-rtc-grpc-turn.md` exits 0.
- [ ] **AC12** — `buf lint` exits 0 under STANDARD (start only after AC11 is checked). Pass bar: `cd proto && buf lint` exits 0 — measured **exit 100 with 10 violations** on 2026-10-03.
- [ ] **AC13** — The breaking-change gate is green against `main`. Pass bar: `cd proto && buf breaking --against '../.git#branch=main,subdir=proto'` exits 0 (measured exit 0 on 2026-10-03; this invocation form is pinned per parent Risk R7).
- [ ] **AC14** — The CI config defines a template that runs `buf lint`. Pass bar: `test -n "$CSPRNG_CI_CONFIG" && yq '.' "$CSPRNG_CI_CONFIG" | grep -F 'buf lint'` exits 0 (exits 1 while devops-ci has not recorded `CSPRNG_CI_CONFIG`). _(Rewritten 2026-10-07 for Argo Workflows: jobs are templates in the workflow spec; `yq` dumps the spec and `grep -F` finds the command.)_
- [ ] **AC15** — The CI config defines a template that runs `buf breaking`. Pass bar: `test -n "$CSPRNG_CI_CONFIG" && yq '.' "$CSPRNG_CI_CONFIG" | grep -F 'buf breaking'` exits 0 (exits 1 while `CSPRNG_CI_CONFIG` is unset). _(Rewritten 2026-10-07 for Argo Workflows.)_
- [ ] **AC16** — The `buf` template is in the host's required-check set. Pass bar: `test -n "$CSPRNG_CI_REQUIRED_CHECKS_CMD" && bash -c "$CSPRNG_CI_REQUIRED_CHECKS_CMD" | grep -Fx 'buf'` exits 0 (exits 1 while `CSPRNG_CI_REQUIRED_CHECKS_CMD` is unset; expected template name `buf` per the user's 2026-10-07 ruling). _(Rewritten 2026-10-07 for Argo Workflows: the required-check command uses `yq` to extract template names and `grep -E` with anchored regex; `grep -Fx 'buf'` ensures an exact match.)_

## Verification

<To be filled by implementer>

## Audit (QA result + close-out)

<To be filled by QA>

## Risks / open questions

- `G-TURN-LIFECYCLE` must record all five values before this ticket's TURN code is admitted.
- `G-COTURN-IMAGE` must resolve the digest before the coturn manifest exists.
- Valkey live interop needs a running venue; hermetic tests must be pasted if venue is unreachable.
- _2026-10-07:_ `D7`'s pinned wire names (`Rtc`, `RoomStatusRequest`, `Empty`) cannot satisfy `SERVICE_SUFFIX`/`RPC_REQUEST_STANDARD_NAME` without a breaking rename of an accepted contract (parent row 4) — AC12 is reachable only through recorded `ignore_only` rows, never by renaming.
- _2026-10-07:_ required checks may be unavailable on the current host plan (parent Risk R8) — AC16 could stay unchecked for a reason outside this lane.
