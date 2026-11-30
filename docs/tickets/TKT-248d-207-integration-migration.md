# Ticket: 207 integration and migration to DR (posture-dependent)

- **Type:** feature
- **Priority:** P4
- **Tags:** backend, frontend, security
- **Status:** open — cut 2026-10-08; migration posture ruled Branch A 2026-10-14 (re-cut 207e to DR now; the posture start gate is closed — Decision log row 2026-10-14). Stays draft until the promotion review loop ACCEPTs (pass 2 REQUEST-CHANGES applied 2026-10-14); TKT-248a/b/c `done` and posture ruled — both start conditions met. No code is authorised until open.
- **Responsible agent:** backend-lead (integration DRI, mirroring TKT-207g)
- **Agents (lifecycle):** author/cutter: Supervisor (cut 2026-10-08); implementer: backend-dev (pending); implementer: frontend-dev (pending); testing: devops-qa (pending — runs the loop on the live venue, per the TKT-207g precedent); QA: backend-qa (pending); doc-integrity: devops-qa (pending); closer: backend-lead (pending)
- **Created:** 2026-10-08
- **Linked sessions:** `docs/sessions/2026-10-08.md`
- **Parent:** [TKT-248](TKT-248-dr-media-keys-implementation.md)
- **Depends:** [TKT-248a](TKT-248a-client-one-to-one-chain.md), [TKT-248b](TKT-248b-small-group-chain.md), [TKT-248c](TKT-248c-signal-dh-transport.md) (all `done`); user posture ruling (satisfied — Branch A ruled 2026-10-14; see Decision log); TKT-207g (a condition, not a status claim: its done-state binds the migration branch only; the ruled re-cut branch does not wait on it)

## Goal

The DR construction meets the 207 pipeline exactly once, under exactly one ruled posture: either 207e is re-cut to DR now (interim E2EE replaced, interim-deny re-scoped, loop proves DR), or 207 ships interim first and a recorded migration moves the proven loop to DR after (migration plan plus execution). Either way the same close bar holds — a 1-1 DR-secured session connects on the 207 venue with media both ways under epoch keys and clean teardown — and the run evidence feeds parent AC5.

## Background / context

TKT-207 builds the pipeline against ADR-022's interim posture (ephemeral keys, no L1 reachability, enforced by the interim-deny job); TKT-248a/b/c build the production DR construction hermetically. Exactly one of them must own the live client path, and choosing is a product call, not an agent call — hence this ticket stays draft until ruled (ruled Branch A 2026-10-14 — see Decision log). Both branches converge on one close bar (a DR-secured loop on the 207 venue), which is why they share one ticket instead of two: the branch changes the route, never the destination. The 207b/c/d/f internals are untouched under both branches.

## Scope

- In scope:
  - Recording the ruled posture as a dated decision-log row (user + date + branch + reasoning carried from the ruling).
  - Branch A (re-cut now): 207e ACs re-pointed to the DR construction; 207a interim-deny re-scoped to the DR allowlist (L1 auth-only imports permitted, recorded); 207g E2EE assertions re-pinned to the DR frame; loop proves DR.
  - Branch B (migrate later): recorded cutover plan (what flips, in what order, rollback story); execution after 207g `done`; same re-pointing and re-pinning as the landing state.
  - Either branch: composed DR loop run feeding parent AC5 (two peers, DH exchange over the ticket channel, media both ways with epoch advance observed on both chains, rotation healing shown, teardown with zeroized material and revoked credential).
- Out of scope / non-goals:
  - TKT-207b/c/d/f internals (untouched under both branches).
  - DR chain or transport internals (248a/b/c own them; drift is a handoff).
  - SFrame, OOB confirmation, LT delegation (future work, named in Risks).
  - Choosing the posture here (user-only; this ticket records the ruling, never makes it).

## Prerequisites

- **Live venue for the loop proof:** the repo dev cluster (k3d via `setup-local` + Tilt) with the 207 single-replica signal pod, the coturn Service, and signaling cookie affinity from TKT-207f.
- **How to reach it:** `bash scripts/setup-local.sh` then `tilt up`; probe `curl -k https://signal.dev.csprng.example/healthz` and `curl -k https://signal.dev.csprng.example/readyz` — only on the user's explicit instruction to run services (`docs/house-rules.md` hard rule 5).
- **Who provisions it:** devops-deploy (manifests in TKT-207f, outside both families).
- **STOP LINE:** if the venue is unreachable, run every hermetic suite, record the affected ACs **not-run** with the exact missing path/port/credential, and **stop** — never improvise access, never point a probe at a shared venue, never mark a box. A loop that closes on "the cluster was down" has closed on nothing.

## Plan

1. Record the ruled posture as a dated decision-log row in the parent and here; open this ticket on the ruled branch only.
2. Execute the branch (re-cut 207e + re-scope 207a + re-pin 207g assertions, OR run the recorded cutover after 207g done).
3. Run the composed DR loop on the live venue (devops-qa); paste the run in `## Verification` here and in the parent for AC5.
4. QA gate (owners: devops-qa + backend-qa): scoped suites green with coverage where the lane tooling produces it, static gates per lane (cargo clippy and fmt for signal paths, typecheck and lint for web paths); record results in `## Audit`.
5. Lead close-out (owner: backend-lead): verify 100 percent ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict plus commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-08 | Cut as one posture-gated integration ticket (not two branch tickets) with a single close bar: a DR-secured loop on the 207 venue | Both branches converge on the same destination (DR loop proven on 207 venue) and differ only in route and timing. Two tickets would share one close condition and violate one ticket one close bar; the branch is chosen once by the user and recorded, after which the unchosen route is simply not taken (Refs: TKT-248, TKT-207) | Branch-A and branch-B tickets (rejected: shared close bar, and the loser would close as merged-or-superseded paperwork instead of work) |
| 2026-10-08 | Priority P4 | Same band as the family: accepted-but-unenforced crypto integration, no live exposure (see parent row) | Higher bands (rejected: nothing broken, nothing exposed) |
| 2026-10-08 | Stays draft until the posture is ruled; the ruling is recorded, never made, here | AC STANDARD forbids boxes satisfiable only by opening another ticket, and re-cut vs migrate changes what this ticket's ACs point at — an open ticket on an unruled branch promises scope its owner cannot keep. Draft is the honest state | Opening on an assumed branch (rejected: pre-empts the user's product call; a wrong assumption strands the evidence and forces a re-cut of the ticket itself) |
| 2026-10-08 | 207b/c/d/f internals explicitly untouched under both branches | The pipeline's SFU, signaling, gRPC, and infra are key-agnostic under the unchanged blindness boundary (see the staleness analysis in the 2026-10-08 session) — touching them would widen integration into a rebuild with no close bar | Bundling pipeline changes (rejected: scope without a close condition) |
| 2026-10-08 | Composed loop run feeds parent AC5 per SUBTICKET EXECUTION rule 1 (subticket produces the run, parent DRI checks the box) | One file never plays and referees: the testing lane runs the loop here with venue, command, and pasted output, and the parent DRI checks AC5 against that paste | Checking parent AC5 from this ticket's boxes (rejected: boxes prove parts; only the composed run proves the whole) |
| 2026-10-14 | Record user ruling 2026-10-14: migration posture Branch A — re-cut 207e to DR now (interim E2EE replaced, interim-deny re-scoped, loop proves DR); supersedes the unruled posture | User ruled Branch A 2026-10-14 with carried reasoning: zero implementation landed anywhere in 207e/c/b/g so re-cut costs AC text not code; avoids double implementation plus migration project plus dual security reviews; avoids shipping weaker interim crypto to real sessions; 248a/b/c done and ADR-033 accepted so the dependency is ready; guardrail — seam design (207e to DR consumption contract plus 207g DR-frame assertions plus interim-deny rescope) is timeboxed, fallback to Branch B if it stalls | Branch B interim-first plus later DR migration (not taken: retained as the fallback if the timeboxed seam design stalls; its AC2 sub-conditions stay as the not-taken route) |
| 2026-10-16 | Supervisor, on direct user instruction — begin TKT-248d under Branch A: scope the re-cut of TKT-207e to the DR construction and the interim-deny rescope (AC1/AC2) as the first increment; AC3/AC4 and any live-loop proof remain gated on `TKT-207g` readiness and the venue STOP LINE, which is currently unreachable (signal host, Core ticket issuance, chromium absent; nx-native crash). Work proceeds on hermetic code + docs only until the venue lands | The user said 'start 248d'; the ticket was already promotion-open; the AC1/AC2 contract edits and the DR seam design are code/docs hermetic and should not block on a venue. AC3/AC4 cannot be pasted as real run evidence without a runnable 207 venue + the Core ticket-issuance path, both out of agents' remit, so they are explicitly deferred to the STOP LINE, not papered over. Branch B fallback stays recorded and untouched. | Re-running the verdict-grade-only opening (rejected, nothing to grade); starting full live-loop work now (rejected: venue denied, would stall behind a false AC4); reopening unruled branches (rejected, posture settled) |

## Acceptance criteria

- [ ] **AC1** — posture ruled and recorded. Pass bar: `rg 'posture' docs/tickets/TKT-248-dr-media-keys-implementation.md` exits 0 on a dated decision-log row naming the user, the date, the chosen branch, and the carried reasoning.
- [ ] **AC2** — interim posture reconciled per the ruled branch. Pass bar (branch A — ruled): `rg '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \|.*rtc-interim-deny.*DR allowlist' docs/tickets/TKT-207a-precode-gates.md` exits 0 on a dated decision-log row recording the re-scoped `rtc-interim-deny` job with the DR allowlist (row-anchored per repo convention, so it can match only a real decision-log row — false today, true only after the re-scope lands), AND `rg -F 'DR construction' docs/tickets/TKT-207e-web-client.md` exits 0 on 207e ACs pointing at the DR construction (literal the re-cut introduces; chosen over `rg -n 'ADR-033|TKT-248'` because "DR construction" is the exact term this ticket's Scope uses for the re-cut target and needs no AC-section scoping), with both outputs pasted here; (branch B — not taken): the recorded cutover plan is committed with order and rollback, executed after 207g `done` (retained as the not-taken route; its sub-conditions are not executed under Branch A). Either branch pastes its evidence here.
- [ ] **AC3** — 207 loop E2EE assertions re-pinned to the DR frame. Pass bar: `npx nx run @csprng/web-e2e:e2e --skip-nx-cache --grep=rtc-session` exits 0 and its output shows the Amendment frame fields `sender`, `epoch`, `counter` with no `KID` observed at the SFU boundary and `ciphertext-only` payloads, pasted here.
- [ ] **AC4** — composed DR loop green on the live venue. Pass bar: `npx nx run @csprng/web-e2e:e2e --skip-nx-cache --grep=rtc-session` exits 0 and its output shows two peers on one `router_id` with non-zero inbound and outbound RTP counters on both, an epoch increment on both chains, rotation healing shown, and post-teardown zero rooms plus rejected TURN credential; per the STOP LINE, an unreachable venue is recorded not-run with the exact missing path and this box stays unchecked.

## Verification

_(filled at close — commands and outputs pasted here and in `## Audit`; the AC4 run is also pasted in the parent for AC5)_

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-14 | backend-lead | Promotion verdict: `Status` draft-to-open on pre-flight pass-3 double ACCEPT | backend-qa ACCEPT (fail-closed probes exit 1, no vacuous pass) plus architect ACCEPT (all stale posture lines reconciled); ruling SHA `e124d733` + reconciliation SHA `b113784f`. Dispatch proceeds on Branch A — timeboxed seam design (207e→DR consumption contract, 207g DR-frame assertions, interim-deny rescope) first; Branch-B fallback if it stalls. |
| pending | devops-qa | QA gate: loop run + scoped suites | pending |
| pending | backend-qa | Static gate: per-lane clippy+fmt and typecheck+lint | pending |
| pending | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | pending |
| pending | backend-lead | Close verdict + commits | pending — verify AC1–AC4 ticked, QA + doc integrity cited, Status to done |

## Risks / open questions

- **Start gate closed (Branch A ruled 2026-10-14).** The posture ruling is made and recorded (Decision log 2026-10-14, this file and TKT-248); TKT-248a/b/c `done` — both start conditions are met. Residual risk: the timeboxed seam design (207e→DR consumption contract, 207g DR-frame assertions, interim-deny rescope) stalls — the ruling's guardrail falls back to Branch B (interim-first 207 plus recorded later DR migration). 248a/b/c are unaffected and proceed regardless.
- **207 concurrent lanes.** Assume interleaved edits across both families at all times; explicit pathspecs only; escalate irreconcilable interleaves to the Supervisor per the concurrency protocol, never revert.
- **Venue weather.** The STOP LINE governs; a loop closed on cluster-down is not a loop.
- **OOB, LT delegation, SFrame stay future.** Named here so no lane absorbs them silently; each needs its own owner and trigger.
