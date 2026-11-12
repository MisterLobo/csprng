<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Tenant-admin journey transport ADR

- **Type:** docs
- **Priority:** P3
- **Tags:** architecture, backend, security
- **Status:** in-progress
- **Responsible agent:** architect
- **Agents (lifecycle):** architect (author/cutter); (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-08
- **Linked sessions:** `docs/sessions/2026-11-08.md`

## Goal

Land a draft ADR-041 that decides the tenant-admin journey's end-to-end carrier and tenant-authority rule: `apps/admin` on the tenant origin calls `apps/ops` REST under `/v1/*`, `apps/ops` translates to core gRPC, core remains the sole domain authority, tenant scope is derived from the server-validated tenant session rather than the slug, and tenant admins receive a narrow post-accept operation allowlist. The ADR is submitted to security, backend-lead, and frontend-lead for review; no implementation ticket built on the transport decision starts until the ADR is accepted by the user.

## Background / context

- ADR-027 decides the admin-surface split and, by amendment, moves tenant onboarding to the admin surface served by `apps/ops` with separate operator and tenant origins.
- ADR-039 decides the analogous carrier for the client journey: browser REST on the gateway, core gRPC on `:50051`.
- ADR-011 decides tenant provisioning lifecycle and slug/infrastructure context.
- ADR-025 decides B2 tenant-admin enrollment and invite scope.
- The tenant-admin design spec fixes `b2.org_admin`, tenant session, tenant origin, no bootstrap credential, and the pre-configured versus tenant-supplied split.
- TKT-316 and children TKT-316a–d already cover the mockup family and build slices; TKT-328 is the missing transport ADR, not another page slice.
- Existing implementation evidence: `apps/admin/src/lib/tenant-journey/api.ts` calls the ops REST surface under `/v1/*`; `apps/ops/TenantJourney/TenantJourneyEndpoints.cs` maps the frozen journey routes; `apps/ops/TenantJourney/TenantJourneyService.cs` is a thin proxy to core; core registers `TenantJourneyService` on `:50051`.
- Current ops auth still lets bootstrap-journey method+path calls with a bearer bypass the session-cookie check for the B1 provisioning leg; this ticket's ADR must distinguish that leg from the tenant-admin leg instead of treating all `/v1/tenants/...` calls as one journey.

## Scope

- In scope:
  - Draft `docs/adr/ADR-041-tenant-admin-journey-transport.md` from `docs/adr/TEMPLATE.md`, with Purpose, Audience, Context, numbered Decisions, Alternatives rejected, Consequences, Deferred, References, Review rubric, Review record, and an append-only Decision log.
  - Add the ADR-041 row to `docs/adr/README.md` mirroring the ADR file's `draft` status.
  - Add this ticket and one row to `docs/tickets/README.md`.
  - Append one session section to `docs/sessions/2026-11-08.md` recording the draft cut.
  - Run the doc-integrity gate and ticket-uniqueness gate.
- Out of scope / non-goals:
  - No production code in `apps/` changes in this ticket.
  - No change to ADR-011, ADR-025, ADR-027, ADR-039, the tenant-admin design spec, TKT-316a–d, or any existing ticket status.
  - No claim that ADR-041 is accepted or reviewed; `accepted` is the user's decision alone.
  - No implementation of integrations, branding, certifications, public directory, consent, live dashboard, payment capture, or provisioning-lifecycle enforcement here — those are deferred follow-ups named in the ADR.
- Scope boundary vs consumed interfaces: this ticket consumes ADR-027, ADR-039, ADR-011, ADR-025, the tenant-admin spec, TKT-316 family, the admin tenant-journey client, the ops TenantJourney endpoints/service, and core TenantJourney registration as read-only evidence. This ticket's half is the decision record and the linked-ticket/index/session pointers. The implementation half — splitting ops auth predicates, adding paired REST+gRPC operations, and wiring page slices — belongs to follow-up implementation tickets cut after ADR-041 is accepted.

## Reproduction (bugfix tickets — REQUIRED)

Not a bugfix. There is no defective code path to reproduce; the defect this ticket addresses is a missing decision record.

**Steps to reproduce**

1. Read ADR-027, ADR-039, ADR-011, and ADR-025.
2. Try to name the tenant-admin journey's browser edge, core carrier, tenant-scope source, and allowed post-accept operations from those records alone.
3. The carrier and allowlist are not stated as one decision.

**Expected:** this ticket lands ADR-041 as the single decision record for those four questions.

**Actual:** before this ticket, the answer had to be assembled from a surface ADR, a client-journey ADR, a design spec, and code comments.

**Reproduces on:** current `develop` documentation tree at ticket cut.

**The fix** — land `docs/adr/ADR-041-tenant-admin-journey-transport.md` as `draft`, mirror it in `docs/adr/README.md`, and link it from this ticket.

## Implementation details

- ADR filename: `docs/adr/ADR-041-tenant-admin-journey-transport.md`.
- Linked ticket: this file, `docs/tickets/TKT-328-tenant-admin-journey-adr.md`.
- ADR header: `Status: draft`, `Tags: architecture, backend, security`, `Date: 2026-11-08`, `Author: architect`, `Reviewers: security, backend-lead, frontend-lead`.
- Decision shape: numbered `D1`–`D8` covering browser edge, core domain authority, tenant-session scope rule, operation allowlist, mutation discipline, fail-closed behavior, pre-configured versus tenant-supplied values, and the bootstrap passthrough boundary.
- Evidence style: every load-bearing tree-state claim cites an existing ADR, spec, ticket, or `file:line`; no new contract is invented from the browser client alone.
- Index mirror: the ADR README row copies the ADR file's tags and `draft` status; it does not set `reviewed` or `accepted`.
- Ticket number: TKT-328 is the next free top-level number after TKT-327; the numeric uniqueness gate must pass.

## Plan

1. Draft ADR-041 from `docs/adr/TEMPLATE.md`, grounded in ADR-027, ADR-039, ADR-011, ADR-025, the tenant-admin spec, TKT-316, the admin tenant-journey client, the ops TenantJourney surface, and core TenantJourney registration.
2. Add the ADR-041 row to `docs/adr/README.md` and this TKT-328 row to `docs/tickets/README.md`.
3. Append the session section to `docs/sessions/2026-11-08.md` with the exact local write timestamp.
4. Run `node scripts/gate-doc-integrity.mjs --quiet` and `node scripts/gate-ticket-uniqueness.mjs`; both must exit `0`.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped checks plus the doc-integrity gate, and have the team lead perform the doc-quality review — for this docs-only decision ticket the review grades the ADR's implementation-detail quality (house scale, `B−` floor) rather than shipped code; grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-11-08 | Cut TKT-328 as the linked ticket for a new ADR-041, rather than attaching the ADR to TKT-316a–d | TKT-316a–d are page/build slices with their own close bars; the missing work is the cross-cutting transport decision those slices assume. A separate linked ticket keeps the ADR's acceptance gate visible and prevents page tickets from closing on an undecided carrier | Attach to TKT-316 parent (rejected: the parent governs the mockup/build family, not the ADR review loop, and its close bar is child-slice completion); attach to TKT-316a (rejected: would make Slice A the owner of a decision that also binds Slices B–D and future tenant-admin operations) |
| 2026-11-08 | Priority P3 | ADR-027 is accepted and tenant-admin build slices already assume an ops-backed surface, so this decision enables live work while other work waits; nothing is currently broken, so it is not P0–P2 | P6 record-correctness (rejected: this is not a bookkeeping repair; it gates implementation choices on an active family); P1 (rejected: no production defect or blocked incident is claimed) |
| 2026-11-08 | Status `draft`, not `open` or `in-progress` | The ADR is cut and the ticket scope is settled, but the review loop has not run and `accepted` is the user's decision alone. `draft` states that honestly; the ticket promotes only when the review loop and user acceptance actually happen | `open` (rejected: implies the decision work is ready for implementation dispatch, but ADR-041 is still a draft awaiting summoned reviewers); `in-progress` (rejected: no reviewer verdict exists yet) |
| 2026-11-11 | AC1 amended: the well-formedness status grep now asserts `Status: reviewed` (was `draft`); no other AC text changed | The ADR was promoted `draft` → `reviewed` on 2026-11-11 on the unanimous pass-3 ACCEPT. The `draft` token in AC1 described the cut state, not this ticket's legally reachable end state; leaving it would make AC1 unsatisfiable by the very process this ticket exists to run. Recorded here per the append-only rule. AC6 (`git show --name-only HEAD` apps/ check) stays unticked: this ticket has no landing commit yet — the ADR and this ticket are untracked at HEAD — so its bar is verifiable only at landing; it is not weakened, only not yet verifiable | Leaving AC1 as-written and unticked (rejected: an AC that can never pass after the mandated promotion is a defect, not rigor); weakening AC6 to a HEAD-tree check (rejected: AC6's bar is scoped to the landing commit by its own text; substituting a weaker bar to force a tick defeats the QA gate) |
| 2026-11-11 | Pass 3: unanimous ACCEPT (security B+ · backend-lead A− · frontend-lead A−); ADR-041 promoted `draft` → `reviewed`; Ticket Status `draft` → `in-progress`, NOT `done` | The review loop ran three rounds: pass 1 all-REQUEST-CHANGES (security C+ · backend-lead C · frontend-lead C+), fix pass + pass-2 re-review dispositions applied once, pass 3 unanimous ACCEPT with non-blocking ride-alongs folded in (token-authorized citation corrected; Enforcement `Idempotency-Key` scope widened to POST/PUT/PATCH/DELETE; unknown-origin phrasing aligned to the two-layer semantics; structured-`tenant_id` Deferred row gained the slug-compare design requirement). `reviewed` clears the review pass bar only — `accepted` remains the user's decision alone. Blocking close honestly: (1) the user's acceptance of ADR-041; (2) this ticket's own QA step (testing + team-lead doc-quality grade recorded in `## Audit`, Plan step 5 — `## Audit` is empty at this writing); (3) AC6 verification at the landing commit | Flipping to `done` (rejected: user acceptance has not happened and the QA step is unrun — `done` without both is false); `qa` (rejected: the QA step has not been dispatched; entering `qa` claims a gate not yet run); keeping Status `draft` (rejected: misstates a reviewed, ACCEPT-cleared ADR) |
| 2026-11-12 | User ruling: user instruction `accept ADR` (recorded 2026-11-12) promoted ADR-041 `reviewed` to `accepted`; AC1 amended to assert `Status: accepted` (supersedes the `reviewed` assertion at the 2026-11-11 promotion). Deferred rows remain open and unowned; QA step does not run by this row | User instruction; the 2026-11-11 session gate ("no acceptance until the journey proceeds smoothly") is superseded by the same author at the same authority | Marking acceptance honestly: agents may not set `accepted` themselves; recording it lists what it does and does not close; Holding `reviewed` (rejected: user instructed the promotion); leaving AC1 asserting `reviewed` after the flip (rejected: unsatisfiable) |
| 2026-11-12 | ADR-041 amended in place as `D13` — the admin surface never calls the gateway; the accept ceremony moves to ops as a thin relay of `startRegistration` to Signal; browser keeps all PAKE math; availability re-anchors to ops with the fail-closed posture; `admin-surface-never-calls-gateway` pinned | The user ruling (2026-11-11, recorded in the ADR's Review record + Decision log, commit `4643120d`) retires the D8 accept-ceremony-gateway-dependency pin and the `apps/admin` Enforcement-surfaces clause naming `/api/v1/auth/enroll`, and pins everything else out of scope. D13 promotion pre-flight: pass 1 — security ACCEPT (B+) / backend-lead REQUEST-CHANGES (B) / frontend-lead REQUEST-CHANGES (B+) — one consolidated fix set applied (one-network-leg reality, relay CSRF/limiter/origin-class pinned, three Deferred rows added, `.env` deletion pinned, route family `POST /v1/invitations/{token}/enroll/start` pinned, spec rewrites named, three-rubric-snapshot marker); pass 2 — backend-lead ACCEPT (A−), frontend-lead ACCEPT (A−), security REQUESTED-CHANGES on the D8 supersede pointer's residual two-leg wording; pass 3 — security ACCEPT (A−); all three ACCEPT. Gates green at the landing commit: doc-integrity `REGRESSION=0`, adr-review-integrity `PASS`. D13 refines HOW the accept ceremony runs; it does not touch the 401 root cause (D3 bundle remains Deferred) | Flipping ticket Status (rejected: user acceptance has not happened; acceptance is the users' act, not the reviewers'); leaving the amendment undocumented in this ticket (rejected: the ticket is the ADR's acceptance gate of record; the amendment is acceptance-relevant and must be traceable here) |

## Acceptance criteria

- [x] AC1 — ADR draft exists and is well-formed: `test -f docs/adr/ADR-041-tenant-admin-journey-transport.md && grep -c '^# ADR-041:' docs/adr/ADR-041-tenant-admin-journey-transport.md` prints `1`, `grep -c '^- \*\*Status:\*\* accepted' docs/adr/ADR-041-tenant-admin-journey-transport.md` prints `1` (token amended `reviewed` → `accepted` 2026-11-12 at user instruction; supersedes the `reviewed` assertion recorded at the 2026-11-11 promotion; see Decision log), and `grep -c 'docs/tickets/TKT-328-tenant-admin-journey-adr.md' docs/adr/ADR-041-tenant-admin-journey-transport.md` prints `>= 1`.
- [x] AC2 — Required ADR structure present: `grep -c '^## Purpose' docs/adr/ADR-041-tenant-admin-journey-transport.md` prints `1`, and the same grep for `## Audience`, `## Context`, `## Alternatives rejected`, `## Consequences`, `## Deferred`, `## References`, `## Review rubric`, `## Review record`, and `## Decision log (append-only)` each prints `1`; `grep -c '^## Decision$' docs/adr/ADR-041-tenant-admin-journey-transport.md` prints `1`.
- [x] AC3 — Decision substance present: `grep -c 'D1 —' docs/adr/ADR-041-tenant-admin-journey-transport.md` prints `1`, and the same grep for `D2 —` through `D8 —` each prints `1`.
- [x] AC4 — ADR index mirrored: `grep -c 'ADR-041-tenant-admin-journey-transport.md' docs/adr/README.md` prints `1` and `grep -c 'Tenant-admin journey transport' docs/adr/README.md` prints `1`.
- [x] AC5 — Ticket index mirrored: `grep -c 'TKT-328-tenant-admin-journey-adr.md' docs/tickets/README.md` prints `1`.
- [ ] AC6 — No production code in this ticket's commit: `git show --name-only --format= HEAD | grep -c '^apps/' || true` prints `0` on the landing commit.
- [x] AC7 — Doc-integrity gate green: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION 0` (HISTORICAL-DISCLOSED counts are reported, never rewritten).
- [x] AC8 — Ticket uniqueness green: `node scripts/gate-ticket-uniqueness.mjs` exits `0` with `0 duplicates`.

## Verification

```bash
test -f docs/adr/ADR-041-tenant-admin-journey-transport.md && grep -c '^# ADR-041:' docs/adr/ADR-041-tenant-admin-journey-transport.md  → 1
grep -c 'docs/tickets/TKT-328-tenant-admin-journey-adr.md' docs/adr/ADR-041-tenant-admin-journey-transport.md  → >= 1
grep -c '^## Decision' docs/adr/ADR-041-tenant-admin-journey-transport.md  → 1
grep -c 'ADR-041-tenant-admin-journey-transport.md' docs/adr/README.md  → 1
grep -c 'TKT-328-tenant-admin-journey-adr.md' docs/tickets/README.md  → 1
node scripts/gate-doc-integrity.mjs --quiet  → exit 0, REGRESSION 0
node scripts/gate-ticket-uniqueness.mjs  → exit 0
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| --- | ----- | ------------- | ------------- |

## Risks / open questions

- ADR-041 is `reviewed` (pass-3 unanimous ACCEPT, 2026-11-11), NOT `accepted` — user acceptance is outstanding; implementation tickets (TKT-316a) must not treat it as accepted and must not dispatch, and TKT-316a is additionally gated on the ADR's Deferred rows (predicates-split, structured `tenant_id` + slug compare, core-half).
- The ADR may force follow-up enforcement work because the current ops journey surface is broader than the tenant-admin allowlist, especially around bootstrap-journey passthrough predicates.
- Integrations, branding, certifications, public directory, consent, live dashboard, and payment capture remain deferred; this ADR names their landing shape but does not build them.

## Files touched (TKT-328)

- `docs/adr/ADR-041-tenant-admin-journey-transport.md` — the draft ADR (created).
- `docs/tickets/TKT-328-tenant-admin-journey-adr.md` — this ticket (created).
- `docs/adr/README.md` — one ADR-041 index row mirroring `draft`.
- `docs/tickets/README.md` — one TKT-328 index row.
- `docs/sessions/2026-11-08.md` — appended session section (append-only).
