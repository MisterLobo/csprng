<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-410e — Authoritative `ConsumerID` carrier for the Consumer's verified booking read

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend, backend, booking
- **Status:** draft
- **Responsible agent:** architect (owns the NEW lettered-sibling ADR-039a narrow amendment — the hard prerequisite and FIRST build act, gated by AC6; dispatch of the carrier build is a later user ruling)
- **Agents (lifecycle):** project-manager (author/cutter); architect (ADR-039 narrow amendment author, pending); backend-dev (proto + gateway carrier, pending); frontend-dev (web read + Consumer operand, pending); backend-testing (testing, pending); frontend-testing (testing, pending); frontend-lead (QA and closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Child of:** [TKT-410](TKT-410-live-session-peer-discovery.md) — the parent live-session work. This is a LETTERED CHILD (`e` is the next free slot after 410a–410d). TKT-410 owns browser join, room reachability, `room:peers`, and the Provider operand; it now records the Consumer role as **fail-closed** and hands this ticket the positive Consumer carrier.
- **Prerequisite (hard gate):** an architect-authored narrow amendment in a NEW lettered sibling [ADR-039a](../adr/ADR-039a-consumer-id-read-carrier.md) (next free letter verified by bytes: no `ADR-039a` bytes exist under `docs/adr` or `docs/tickets`, and `git ls-tree -r HEAD -- docs/adr` carries only the parent) must be filed at `reviewed` with recorded reviewer **ACCEPT**s from the non-author reviewers ADR-039's tags name (`security` and `backend-lead`) before any carrier implementation. ADR-039 stays `accepted` and byte-frozen; the sibling's user-only `accepted` is not required by this ticket and is not claimed by any agent.
- **Depends on:** the landed, `reviewed` ADR-022b N-b amendment at `6c1dcdfc20c` (reviewer ACCEPT from `security` and `backend-lead`; consumed byte-identically, not re-authored).
- **Depended on by:** [TKT-410](TKT-410-live-session-peer-discovery.md) — its AC24 fail-closed refusal bar stays RED-by-design for the positive Consumer path until this child lands.

## Goal

The Consumer's verified booking read carries an authoritative, server-derived `consumer_id` from the booking BFF to the browser, so the Consumer join in [TKT-410](TKT-410-live-session-peer-discovery.md) can supply a verified participant id as its mint `peer_id` instead of failing closed. The carrier never violates [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) D7 (no money crosses the create RPC) or D9c (actor ids are derived server-side and never request-carried): no client-supplied actor id is accepted, no mint predicate or new claim is added, and the 401 envelope, join-ticket signing, tenant key, and gateway bearer forwarding stay byte-identical. Every bar is hermetic (fake booking client, fake socket, fake fetch); no live venue, pod, credential, or port-forward is needed.

## Requirements

- **R1 — Authoritative response-side carrier.** `consumer_id` may cross only on a verified, entitled booking **read**, sourced from the booking row's server-derived consumer identity; it is never a request field, never caller-asserted, and never a mint authority. Supersedes: ADR-039 D9c/D6, via the reviewed lettered-sibling fold [ADR-039a](../adr/ADR-039a-consumer-id-read-carrier.md) (the parent stays byte-frozen; the sibling narrows only the response side). The landed ADR-022b N-b amendment is consumed byte-identically, not superseded.
- **R2 — Fail-closed absent carrier.** With no verified carrier, the Consumer join issues no mint request, uses no random or mocked participant id, and prints the exact refusal marker; a mocked `consumer_id` is not a pass condition. Supersedes: none.
- **R3 — Byte-identity of the security surface.** D7's no-money create envelope, D9c's server-side actor derivation, the 401 envelope, join-ticket signing, Core's standing verifier, the `(tenant, room)` key, and the gateway bearer hop are unchanged. Supersedes: none.
- **R4 — Reviewed ADR prerequisite before build.** The architect's narrow amendment in the lettered sibling ADR-039a — permitting the response-side `consumer_id` carrier while leaving ADR-039 D7 and D9c byte-identical — must carry `reviewed` and dated reviewer ACCEPTs from `security` and `backend-lead` before any implementation commit; filing the amendment is the FIRST build act. No agent sets user-only acceptance. Supersedes: none.
- **R5 — Hermetic proof and clean toolchain.** Every AC runs in-process with fake adapters; Jest bars use `FORCE_COLOR=0` with suite/tests/`FAIL`/fixture-marker guards and no history scans; the scoped TypeScript toolchain and the read-only doc-integrity gate are clean. Supersedes: none.

## Background / context

All pins below were read-only verified at cut HEAD `9451ae14e` on 2026-11-27.

- [TKT-410](TKT-410-live-session-peer-discovery.md) originally pinned the Consumer operand carrier to the create echo `createBooking()` (`apps/web/src/lib/booking/api.ts:308-315`). That pin is **false of the tree** and was withdrawn by addition in that ticket's PASS-2 fix.
- `apps/gateway/src/booking/booking.controller.ts:254-282` returns only `booking_id`, `status`, `created_at` (plus optional `expires_at`) from create; `apps/gateway/src/booking/booking.controller.spec.ts:112` asserts exactly the three original keys. The gateway detail projection at `:454-461` carries `provider_id` but deliberately omits `consumer_id`; the same-origin BFF `apps/web/src/app/api/booking/[...path]/route.ts:139` forwards the upstream body verbatim and invents no field. The TypeScript `BookingView.consumer_id` declaration (`apps/web/src/lib/booking/api.ts:164-178`) is a cast, not a carrier.
- [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) D6 sketches `BookingView` with `consumer_id = 3`, but the landed `proto/csprng/booking/v1/booking.proto` `BookingView` has `optional string org_id = 3` and **no `consumer_id` field**; D7 keeps money off the create RPC; D9c forbids request-carried actor ids; D19 records the `(kid, sub) → consumer_id` derivation seam as unbuilt with a named owner. The acceptance therefore needs a **narrow amendment** reconciling the response-side carrier with those pins, not an implementer's invention.
- [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) N-b's reviewer recorded this exact gap at `:392`: "until it does, the Consumer role fails closed" (owner `frontend-lead`, trigger `TKT-410 implementation / AC5 for the Consumer role`). TKT-410 superseded that trigger with "ADR-039 amendment + carrier build" and handed the build here.
- No existing ticket owns the carrier: TKT-410's AC24 asserts only the fail-closed refusal, and TKT-410a owns the media leg. This child closes the owned residual without changing TKT-410's Provider bars.

## Scope

- In scope:
  - The architect's narrow amendment in the NEW lettered sibling ADR-039a (a document, not implementation; FIRST build act, gated by AC6), then the response-side `consumer_id` carrier: `BookingView` proto field and regenerated stubs, the gateway's verified entitled-read projection, the same-origin web BFF pass-through, and the Consumer join operand in the web session fixture.
  - Hermetic fixtures named in `## Implementation details`, with one printed refusal/success marker per case, plus this ticket's Decision log, index row, and ADR prerequisite bar.
- Out of scope / non-goals:
  - Create-envelope fields, money amounts, currency, tenant id, role claims, join-ticket signing, the 401 envelope, Core's standing verifier, tenant key, gateway bearer forwarding, schema, migrations, and service restarts — all byte-identical.
  - A client-supplied `consumer_id` on any request, a mint predicate, a new claim, or a random/mocked participant id. D9c's refusal posture stays intact.
  - Live venue runs, Tilt/K8s, port-forwards, credentials, and any test requiring a running gateway, Core, or Signal pod.
  - [TKT-410](TKT-410-live-session-peer-discovery.md)'s Provider join/room-membership/`room:peers` slice, [TKT-410a](TKT-410a-real-media-negotiation.md)'s media leg, and the other lettered siblings — no shared close bar.
  - Setting ADR-039 or the amendment to user-only `accepted`; promoting or dispatching this draft.
- Interface boundaries (which half is whose):
  - `proto/csprng/booking/v1/booking.proto` `BookingView` — **this ticket's half** is one response-side `consumer_id` field plus regenerated stubs under the reviewed amendment; request messages stay byte-identical. The server-side row value is existing booking data; no new derivation seam is built here.
  - Gateway `getBooking` read projection (`apps/gateway/src/booking/booking.controller.ts:454-461`) — **this ticket's half** is the entitled-read `consumer_id` field; bearer forwarding, status translation, and the create envelope (`:254-282`) stay as-is.
  - Web BFF `apps/web/src/app/api/booking/[...path]/route.ts:139` — **read-only consumed**: it forwards verbatim; no web-side field injection.
  - Web `BookingView` client (`apps/web/src/lib/booking/api.ts:164-178`) — **this ticket's half** is consuming the carrier as the Consumer mint operand; no new type assertion that fabricates a field the read did not carry.
  - Core presence verifier (`apps/core/internal/server/live_session_trigger.go:584-596`) and ADR-022b N-b — **read-only consumed**, byte-identical.

## Implementation details

- **ADR prerequisite (pinned — lettered sibling, not in-place).** The architect authors a NEW sibling file `docs/adr/ADR-039a-consumer-id-read-carrier.md` (next free letter; verified by bytes: no `ADR-039a` in `docs/adr` or `docs/tickets`, and `git ls-tree -r HEAD -- docs/adr` lists only the parent). ADR-039 stays byte-frozen `accepted`, including the D9c literal at `ADR-039:209` and the D6 sketch; the sibling reaches them by reference only. The sibling carries exactly these greppable literals: `- **Status:** reviewed`, ``- **Amendment status:** `reviewed` `` (the landed ADR-022b N-b precedent at `ADR-022b:363`; not an invented bare phrase), `### Review record — ConsumerID read carrier amendment`, `- **Reviewer verdict (security):** ACCEPT — ConsumerID read carrier amendment`, and `- **Reviewer verdict (backend-lead):** ACCEPT — ConsumerID read carrier amendment`. ADR-039's tags are `architecture, backend, security`; the architect is the AUTHOR and never the sole reviewer, so the two non-author reviewers its tags name — `security` and `backend-lead` — supply the verdicts, each with its grade and half per `docs/adr/README.md:27-29`. The sibling must state: ADR-039 D7 and all request-side D9c rules are unchanged; D6/D9c are narrowed to permit a server-derived `consumer_id` ONLY on a verified, entitled READ response, never on a request; no mint predicate, new claim, client-supplied actor id or money on create; no user-only `accepted` is claimed. Its exact narrowing lines are `The request shapes still carry no consumer_id` and `a verified, entitled read may carry a server-derived consumer_id` (AC8 greps both). Filing this sibling is the FIRST build act: AC6 must be green at one HEAD before any carrier implementation commit under `Refs: TKT-410e`.
- **Proto carrier (pinned).** One `string consumer_id = <next free field number>` on `BookingView` in `proto/csprng/booking/v1/booking.proto`; request messages gain no field. Regenerated stubs are EXACTLY the three tracked generated paths: `apps/core/internal/grpc/pb/csprng/booking/v1/booking.pb.go` and `apps/core/internal/grpc/pb/csprng/booking/v1/booking_grpc.pb.go` (Core `buf.gen.yaml`, `protoc-gen-go` + `protoc-gen-go-grpc`, `paths=source_relative`) and `apps/gateway/src/proto/csprng/booking/v1/booking.ts` (gateway `buf.gen.yaml`, local `ts-proto`, `out: src/proto`). The gateway TS stub IS tracked at HEAD — `git ls-tree -r HEAD -- apps/gateway/src/proto/csprng/booking/v1/booking.ts` returns blob `e1ededc70fe6f17e744c9bd111283297c3e3fec0`; no gitignore claim about it is made or needed. `apps/web` has NO generated booking stub (`git ls-tree -r HEAD -- apps/web | grep -E 'proto|\.pb\.'` is empty); the web consumes the same-origin BFF JSON directly. Stubs regenerate in the same commit as the proto change. No hand-written SQL or migration is involved.
- **Gateway read (pinned).** `getBooking`'s projection adds `consumer_id` only for a verified, entitled read of that booking; an unentitled or unverified caller gets the existing refusal/envelope with no carrier field. The create envelope at `booking.controller.ts:254-282` stays a closed `booking_id`/`status`/`created_at` (+ optional `expires_at`) object.
- **Web consumer path (pinned).** `getBooking()` (`apps/web/src/lib/booking/api.ts:319-325`) yields `consumer_id` only when the read actually carried it; the Consumer join passes that exact value as the mint `peer_id` (the operand Core compares at `live_session_trigger.go:595`). With no carrier, no join emit and no mint attempt: the fixture prints `AC410E_CONSUMER_REFUSAL_OK` and no success marker.
- **Hermetic fixtures (pinned).** THREE fixture files carry SIX named cases/markers (not five files): gateway `apps/gateway/src/booking/consumer-id-carrier.spec.ts` — top-level `it(...)` names exactly `verified consumer read carries the authoritative consumer id`, `unverified read carries no consumer id`, and `create response still omits consumer id and money`; markers `AC410E_GATEWAY_READ_CARRIER_OK`, `AC410E_GATEWAY_REFUSAL_OK`, `AC410E_CREATE_ENVELOPE_UNCHANGED_OK` (three cases). Web `apps/web/src/lib/booking/consumer-id-carrier.spec.ts` — top-level name `web booking read forwards the consumer id verbatim`, marker `AC410E_WEB_FORWARD_OK` (one case). Web `apps/web/src/app/session/consumer-carrier.spec.tsx` — top-level names `consumer mints with the authoritative carrier` and `consumer join fails closed without an authoritative carrier`, markers `AC410E_CONSUMER_MINT_OK` and `AC410E_CONSUMER_REFUSAL_OK` (two cases). All use fake booking clients, fake fetch, and fake sockets; no DB, port, credential, or venue.
- **Shell form (pinned).** Every Jest bar captures its whole output with `FORCE_COLOR=0 ... 2>&1`, fails closed on a nonzero command exit (`|| { printf '%s\n' "$out"; exit 1; }`), then `&&`-chains a single decisive guard: `Test Suites: 1 passed, 1 total`, a `Tests:.*1 passed` regex, zero uppercase `FAIL`, and exactly one whitespace-indented fixture-emitted marker (`grep -cE '^[[:space:]]+<MARKER>$' = 1`). The fail-closed bar adds a `grep -vE` half that requires zero mint/success markers in the remaining output; that half is part of the SAME decisive guard chain, not a second condition. No bare `go test | grep -q`, no `--verbose`-dependent `✓` count, no history scan, and no skipped-only green.

## Prerequisites

- **No live infrastructure.** All bars run in-process; no DSN, port 15432, pod, Tilt context, credential, or service start is authorized.
- **ADR gate (hard STOP LINE).** R4/AC6 must first go green with the architect's lettered-sibling ADR-039a at `reviewed` plus both non-author reviewer ACCEPTs at one HEAD. If the sibling is not filed or is rejected, record the missing marker and stop; never implement a carrier against an unreviewed contract, never edit byte-frozen ADR-039, and never set a user-only status.
- **Not a dispatch authorization.** Status stays `draft`; all ACs stay unticked at cut. Draft pre-flight and dispatch remain later decisions.

## Plan

1. Architect authors the narrow amendment as the NEW lettered sibling `docs/adr/ADR-039a-consumer-id-read-carrier.md` (document only; FIRST build act) and submits it to `security` and `backend-lead`, the non-author reviewers ADR-039's tags name; fold every requested change and re-submit until both return ACCEPT, then record `reviewed` and their dated verdicts. ADR-039 stays byte-frozen. No agent sets user-only `accepted`.
2. After AC6 is green, backend-dev lands the proto field + regenerated stubs and the gateway entitled-read projection; frontend-dev lands the web BFF consumption and Consumer operand; each in separate logical commits under `Refs: TKT-410e` with explicit pathspecs and green gates before commit.
3. Implementers land the three named fixtures and run AC1–AC10 locally, pasting outputs into `## Verification`; testing agents re-run the scoped suites with coverage.
4. QA gate (owner: testing + QA agents + team lead): run the scoped Jest suites with coverage, scoped `npx tsc --noEmit` over the touched projects and scoped `npx eslint` over the touched paths, then have `frontend-lead` (non-author) perform the QA-stage code review — seven criteria, `A` floor, grade plus per-criterion findings recorded in `## Audit`. `devops-qa` then runs `node scripts/gate-doc-integrity.mjs --quiet` as the FINAL read-only gate.
5. Lead close-out (owner: `frontend-lead`): verify 100% ACs ticked, all commits landed with `Refs: TKT-410e`, QA and the `A`/`A+` review row cited from `## Audit`; record the verdict and full commit SHAs, and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. Rows are append-only: new dated rows supersede, never rewrite existing rows.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut as lettered child `TKT-410e` (feature, P1) of TKT-410, with a hard architect-authored ADR-039 narrow-amendment prerequisite before any carrier build | TKT-410's PASS-2 fix proved the pass-1 carrier pin false: gateway create returns only `booking_id`/`status`/`created_at` (`booking.controller.ts:254-282`, spec `:112`), detail omits `consumer_id` (`:454-461`), the BFF forwards verbatim (`route.ts:139`), and ADR-022b `:392` already owns the fail-closed residual. The accepted ADR-039 D6 sketch names `consumer_id` but the landed proto omits it, while D7 and D9c forbid money and request-carried actor ids; only a reviewed amendment can authorize a response-side carrier without an implementer inventing a contract. P1 matches a live-path correctness defect for a real Consumer caller. | Folding the carrier into TKT-410 rejected: its AC24 is deliberately a fail-closed refusal bar and the carrier is a second lane with its own close bar. Keeping the `createBooking()` pin rejected: false of the tree and it licenses a mocked success. Sending a client-carried `consumer_id` rejected: D9c forbids it and `AuthorizeRead` grants on that id. Dispatching before the amendment is `reviewed` with reviewer ACCEPT rejected: that would leave a contract decision to the implementer. Setting any ADR status to user-only `accepted` rejected: that power is the user's alone. |
| 2026-11-28 | **PASS-1 draft pre-flight fix set (PM cutter, by addition to the decision log): greenable AC5, lettered-sibling ADR prerequisite, explicit R1 supersession, truthful fixture and generated-stub counts.** This row supersedes by addition only the 2026-11-27 cut row's in-place-ADR and fail-closed-marker pins; that row and every other landed row and section remain byte-identical, `Status` stays `draft`, and all ten AC boxes stay unticked. | Both pass-1 lanes returned HOLD (technical implementation-detail C+, lifecycle C+). **B1:** `AC410E_CONSUMER_FAIL_CLOSED_OK` contained uppercase `FAIL`, which its own zero-`FAIL` guard counts, so AC5 was RED BY CONSTRUCTION even with a perfect fixture; the marker was renamed to `AC410E_CONSUMER_REFUSAL_OK` at every operative location and the old marker's falsification recorded (`grep -cF -- 'FAIL'` = 1 against a perfect old-marker fixture, mirroring TKT-410 PASS-3). AC5 was executed VERBATIM at this HEAD: exit 1 with `No tests found` (fixture absent). Control A: the renamed guard against a synthetic perfect output → exit 0 + `OK`. Control B: the same output plus `AC410E_CONSUMER_MINT_OK` → exit 1 via the retained `grep -vE` half. **B2:** `docs/adr/README.md:3` requires verdict-level amendments to an accepted ADR to be LETTERED SIBLINGS and treats in-file `## Amendment N` sections as grandfathered only; AC6, Implementation details and Files touched now pin `docs/adr/ADR-039a-consumer-id-read-carrier.md` at `- **Status:** reviewed` and the landed ADR-022b `- **Amendment status:**` form at `ADR-022b:363`, with ACCEPTs from `security` and `backend-lead` (ADR-039's non-author reviewers; architect is author and never sole reviewer), filed as the FIRST build act gated by AC6; user-only `accepted` is not asserted. **B3:** R1 now carries `Supersedes: ADR-039 D9c/D6, via the reviewed lettered-sibling fold`, and AC8 pairs the byte-frozen parent D9c literal with the sibling's response-side narrowing, so no unsatisfiable pair remains. **B4:** counts corrected to THREE fixture files / six named cases and markers; the byte-verified generated-stub split is listed (two tracked Core `.pb.go` stubs plus the TRACKED gateway `booking.ts`, no web generated stubs, no gitignore assertion). | Keeping the FAIL-containing marker rejected: ungreenable by construction. An in-file amendment on an accepted ADR rejected: the ADR README requires a lettered sibling. Ignoring the ADR README rule rejected: it is canonical. False supersession rejected: the parent stays byte-frozen while only the sibling narrows it. The stale five-file count and an invented gitignore claim rejected: both contradicted by the tree. In-place rewrites of landed decision rows, session logs or index history rejected: append-only; only the named operative AC, Requirement and prose lines were re-pinned, as TKT-410 PASS-3 did. |

## Acceptance criteria

- [ ] **AC1 — A verified Consumer read carries the authoritative `consumer_id` (R1).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test gateway --testPathPatterns='booking/consumer-id-carrier.spec.ts' --testNamePattern='verified.*authoritative' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410E_GATEWAY_READ_CARRIER_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: the entitled read's carrier field.
- [ ] **AC2 — An unverified read carries no `consumer_id` (R1, R2).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test gateway --testPathPatterns='booking/consumer-id-carrier.spec.ts' --testNamePattern='unverified.*no consumer' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410E_GATEWAY_REFUSAL_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: the refusal carries no carrier.
- [ ] **AC3 — The web BFF read forwards the carrier verbatim (R1).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='lib/booking/consumer-id-carrier.spec.ts' --testNamePattern='web.*forwards' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410E_WEB_FORWARD_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: byte-exact pass-through, no web-side fabrication.
- [ ] **AC4 — The Consumer join mints with the authoritative carrier (R1).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/consumer-carrier.spec.tsx' --testNamePattern='consumer.*authoritative' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410E_CONSUMER_MINT_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: the positive Consumer mint operand.
- [ ] **AC5 — With no carrier the Consumer join fails closed and never mints (R2).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/consumer-carrier.spec.tsx' --testNamePattern='consumer.*fails.*closed' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410E_CONSUMER_REFUSAL_OK$')" = 1 && test "$(printf '%s\n' "$out" | grep -vE -- '^[[:space:]]+AC410E_CONSUMER_REFUSAL_OK$' | grep -cE -- 'AC410E_CONSUMER_MINT_OK')" = 0 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: one homogeneous artifact state — the Consumer join fails closed and never mints (`AC410E_CONSUMER_REFUSAL_OK` present, zero mint markers in the remainder). The zero-`FAIL` guard and the `grep -vE` no-mint half are parts of ONE decisive guard chain, not separate conditions; no `FAIL` substring survives in the marker name.
- [ ] **AC6 — The ADR-039a narrow amendment is `reviewed` with recorded reviewer ACCEPTs (R4).** Pass bar:
  ```
  test -s docs/adr/ADR-039a-consumer-id-read-carrier.md && rg -Fq -- '- **Status:** reviewed' docs/adr/ADR-039a-consumer-id-read-carrier.md && rg -Fq -- '- **Amendment status:** `reviewed`' docs/adr/ADR-039a-consumer-id-read-carrier.md && rg -Fq -- '### Review record — ConsumerID read carrier amendment' docs/adr/ADR-039a-consumer-id-read-carrier.md && rg -Fq -- '- **Reviewer verdict (security):** ACCEPT — ConsumerID read carrier amendment' docs/adr/ADR-039a-consumer-id-read-carrier.md && rg -Fq -- '- **Reviewer verdict (backend-lead):** ACCEPT — ConsumerID read carrier amendment' docs/adr/ADR-039a-consumer-id-read-carrier.md && echo OK
  ```
  → exit 0, output `OK`. Single outcome: one homogeneous artifact state — the lettered-sibling prerequisite file at `reviewed` carrying both non-author reviewer ACCEPTs. No user-only status is asserted, and byte-frozen ADR-039 is not a grep target here.
- [ ] **AC7 — The create response still omits `consumer_id` and money (R3).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test gateway --testPathPatterns='booking/consumer-id-carrier.spec.ts' --testNamePattern='create response still omits' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cE -- '^[[:space:]]+AC410E_CREATE_ENVELOPE_UNCHANGED_OK$')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: ADR-039 D7 byte-identity.
- [ ] **AC8 — ADR-039 D9c's request-side ban survives the amendment (R3).** Pass bar:
  ```
  test -s docs/adr/ADR-039-client-journey-booking-slots-transport.md && rg -Fq -- 'D9c — The actor ids are derived server-side, never carried on the wire.' docs/adr/ADR-039-client-journey-booking-slots-transport.md && test -s docs/adr/ADR-039a-consumer-id-read-carrier.md && rg -Fq -- 'The request shapes still carry no consumer_id' docs/adr/ADR-039a-consumer-id-read-carrier.md && rg -Fq -- 'a verified, entitled read may carry a server-derived consumer_id' docs/adr/ADR-039a-consumer-id-read-carrier.md && echo OK
  ```
  → exit 0, output `OK`. Single outcome: one coherent artifact state — D9c's literal stays byte-identical in byte-frozen ADR-039 while the lettered sibling narrows it to the response side only; the parent-guard and sibling-guard halves are parts of ONE decisive guard chain, so the two bars are not an unsatisfiable pair.
- [ ] **AC9 — The scoped TypeScript toolchain is clean (R5).** Pass bar: `out=$(cd apps/gateway && bunx tsc --noEmit -p tsconfig.json 2>&1); g=$?; out2=$(cd apps/web && bunx tsc --noEmit -p tsconfig.json 2>&1); w=$?; printf '%s\n' "$out"; printf '%s\n' "$out2"; test "$g" = 0 && test "$w" = 0 && echo OK` → exit 0, output `OK`. Single outcome: both touched projects typecheck with no errors.
- [ ] **AC10 — The read-only doc-integrity gate reports no regression (R5).** Pass bar:
  ```
  out=$(node scripts/gate-doc-integrity.mjs --quiet 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'REGRESSION=0' && echo OK
  ```
  → exit 0, output `OK`.

## Verification

Cut-time evidence (PM, 2026-11-27): every bar below was executed verbatim from the repo root via `bash -c`; exits are exact. Implementer pastes post-implementation outputs at close.

```
CONTROL — gateway Jest mechanism proof on an existing spec (not a ticket bar):
  FORCE_COLOR=0 bunx nx test gateway --testPathPatterns='booking/booking.status-translation.spec.ts' --testNamePattern='refuses an unset status' --runInBand --skip-nx-cache
  → exit 0, `Test Suites: 1 passed, 1 total`, `Tests:       2 skipped, 1 passed, 3 total`; a skipped-only pattern exit 0 with `Test Suites: 1 skipped, 0 of 1 total`, which the 1-passed guard rejects.
AC1–AC5, AC7 → exit 1 each — `No tests found` / absent named fixtures by design (gateway spec absent for AC1/AC2/AC7; web specs absent for AC3–AC5)
AC6 → exit 1 — at cut the old in-file ADR-039 literals were absent by design; at the 2026-11-28 fix-pass HEAD the RE-SPECIFIED sibling bar was re-run verbatim: exit 1 because `docs/adr/ADR-039a-consumer-id-read-carrier.md` is absent. ADR-039 stays byte-frozen.
AC8 → exit 0, output OK at cut (D9c unchanged in the accepted ADR); at the 2026-11-28 fix-pass HEAD the RE-SPECIFIED bar (parent D9c literal + sibling response-side narrowing) was re-run verbatim: exit 1 because the sibling is absent while the parent D9c literal is still present.
AC9 → exit 0, output OK (`g=0 w=0`; both touched projects typecheck clean at cut)
AC10 → exit 0, output OK with REGRESSION=0
```

The THREE fixture files with their SIX named cases/markers are absent at cut, so AC1–AC5 and AC7 are necessarily RED until the implementer creates them; that is the fail-closed anchor, not a vacuous green. No bar greps git history, no bar relies on a `✓` line, and no bar uses a bare `go test | grep`.

PASS-1 fix evidence (PM, 2026-11-28): AC5 was executed **verbatim** from the repo root via `bash -c` at this HEAD with the renamed `AC410E_CONSUMER_REFUSAL_OK` marker → **exit 1**, `No tests found, exiting with code 1` (`session/consumer-carrier.spec.tsx` absent), not an unsatisfiable bar. Control A: the identical renamed guard against a SYNTHETIC perfect Jest output (shell variable, no file, fixture, venue or service) containing `Test Suites: 1 passed, 1 total`, `Tests:       1 passed, 1 total` and one whitespace-indented `AC410E_CONSUMER_REFUSAL_OK` line → **exit 0, output `OK`**. Control B: that same output plus a mocked `AC410E_CONSUMER_MINT_OK` line → **exit 1** (the retained `grep -vE` no-mint half rejects it). Control C: the SUPERSEDED old-marker guard against a perfect old-marker fixture (`AC410E_CONSUMER_FAIL_CLOSED_OK`) → **exit 1**, with `printf '%s\n' "$out" | grep -cF -- 'FAIL'` returning **1** on that marker line — the red-by-construction falsification, recorded as TKT-410 PASS-3 did. All three controls use the identical guard text; none needed a fixture to exist. The generated-stub split was byte-verified: `git ls-tree -r HEAD -- apps/gateway/src/proto/csprng/booking/v1/booking.ts` returns tracked blob `e1ededc70fe6f17e744c9bd111283297c3e3fec0`; Core's two `booking.pb.go` / `booking_grpc.pb.go` stubs are tracked; `apps/web` has no generated booking stubs.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: scoped Jest suites with coverage | <exit 0 + summary> |
| <YYYY-MM-DD> | <QA agent> | Static gate: scoped `tsc --noEmit` + `eslint` | <exit 0, no findings> |
| <YYYY-MM-DD> | <frontend-lead> | **Code review (QA stage) — grade A or A+** | <per-criterion findings with evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <frontend-lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, Status → done> |

## Files touched (TKT-410e)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-410e-consumer-participant-carrier.md | 2026-11-27 | <short SHA at landing> |
| docs/tickets/README.md | 2026-11-27 | <short SHA at landing> |
| docs/adr/ADR-039-client-journey-booking-slots-transport.md | pending | pending — architect's narrow amendment, `reviewed` before build |
| docs/adr/ADR-039a-consumer-id-read-carrier.md | pending | pending — NEW lettered sibling, architect-authored, `reviewed` + `security` and `backend-lead` ACCEPTs; FIRST build act, AC6 gate; parent ADR-039 stays byte-frozen |
| proto/csprng/booking/v1/booking.proto | pending | pending — response-side `consumer_id` field, no request field |
| apps/core/internal/grpc/pb/csprng/booking/v1/booking.pb.go | pending | pending — regenerated Go stub (Core `buf.gen.yaml`), same commit as proto |
| apps/core/internal/grpc/pb/csprng/booking/v1/booking_grpc.pb.go | pending | pending — regenerated Go gRPC stub (Core `buf.gen.yaml`), same commit as proto |
| apps/gateway/src/proto/csprng/booking/v1/booking.ts | pending | pending — regenerated ts-proto stub (gateway `buf.gen.yaml`); TRACKED at HEAD blob `e1ededc70fe6f17e744c9bd111283297c3e3fec0`, no gitignore assertion |
| apps/gateway/src/booking/booking.controller.ts | pending | pending — entitled-read projection only; create envelope byte-identical |
| apps/gateway/src/booking/consumer-id-carrier.spec.ts | pending | pending — gateway hermetic fixture (new) |
| apps/web/src/lib/booking/api.ts | pending | pending — consume the carrier only when read actually carried it |
| apps/web/src/lib/booking/consumer-id-carrier.spec.ts | pending | pending — BFF pass-through fixture (new) |
| apps/web/src/app/session/consumer-carrier.spec.tsx | pending | pending — Consumer mint and fail-closed fixtures (new) |

**Supersession note (2026-11-28, by addition):** the ADR-039 row above is retained byte-identically as cut evidence and is SUPERSEDED by the ADR-039a sibling row — this ticket never modifies ADR-039, whose D6 sketch and D9c literal stay byte-frozen. The three generated-stub rows above name every regenerated path verified by bytes; `apps/web` has none.

## Risks / open questions

- **Hard ADR gate:** no carrier implementation may land before AC6 is green at one HEAD; the amendment's reviewer ACCEPT is required, and no agent may set user-only acceptance. A `draft` pre-flight that runs AC6 against the unamended ADR correctly returns RED.
- **Server-side derivation seam:** ADR-039 D19 still records the `(kid, sub) → consumer_id` derivation as unbuilt in Core; this ticket consumes the row's authoritative consumer id for an entitled read and does not invent a new derivation or accept a client-carried id (D9c). If the amendment rules otherwise, stop and escalate rather than widening scope.
- **Fail-closed is the default posture:** until this child lands, TKT-410's AC24 refuses the Consumer join; no mocked `consumer_id` may be used to tick any positive box here.
- **Foreign worktree:** unrelated paths are dirty at cut; only this ticket file and its README row are staged by explicit pathspec, and any interleave is escalated rather than reverted.
- **PASS-1 sibling pin (2026-11-28, by addition):** the amendment artifact is the lettered sibling ADR-039a at `reviewed` with both non-author ACCEPTs, never an in-file amendment to byte-frozen ADR-039; AC6 and AC8 both stay RED until that sibling lands, which is the intended gate before any carrier commit.
- No dispatch, pre-flight promotion, status flip, AC tick, or push is authorized by this cut.
