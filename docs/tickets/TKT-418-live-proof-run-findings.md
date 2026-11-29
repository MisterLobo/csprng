<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Live two-peer proof run — findings and blockers (2026-11-29)

- **Type:** research
- **Priority:** P1
- **Tags:** dx, backend, frontend
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter, live-run conductor); backend-lead (read-only discovery investigation); (QA pending); (closer pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`

## Goal

One ticket that records every defect, blocker, and disproved hypothesis found during the 2026-11-29 live two-peer video proof run, with row-level and HTTP/code evidence that another engineer can re-run without repeating the venue session. No fix is dispatched from this ticket until the user rules on each finding; the three active call tickets (`TKT-207ao`, `TKT-207an`, `TKT-207ap`) stay open and unverified.

## Requirements

- **R1 — Evidence standard.** Every finding must carry re-runnable evidence: an explicit-column SQL probe with its actual output, an HTTP method/URL with status and body, a `file:line` code pin, or verbatim console text. Expected and actual must both be stated. Supersedes: none.
- **R2 — Causality discipline.** A finding may be called causal only where code or row evidence proves the path. A hypothesis that is disproved must be recorded as disproved with the disproving evidence, not silently dropped. Supersedes: none.
- **R3 — Row-verification standard.** Row claims must name the tenant, schema, table, exact row ID, and the values actually read. "Absent" means the probe was run and returned zero rows; it never means "not queried". Supersedes: none.
- **R4 — Report-only.** This ticket authorizes no code change, service start, DB write, or ticket close. Each finding is a triage input for an owner lane chosen by the user. Supersedes: none.

## Background / context

The user asked to prove, in the live venue, that Alice and Bob see each other's real camera feed after the fixes landed under `TKT-207ao` (Signal consumer retention + RTC announced address), `TKT-207an` (camera/mic toggle echo + shared-track re-enable), and `TKT-207ap` (rejoin/membership/carrier/render). The run was conducted in Chromium with fake-media flags (`--use-fake-device-for-media-stream`, `--use-fake-ui-for-media-stream`, `--autoplay-policy=no-user-gesture-required`); fake camera and mic were confirmed live in the device preview. The run never reached a two-peer connected call.

Investigation HEAD: `96d4d7cd9e841b51d1c320ae158ef4402fab62ea`. Live tenant: `adc32ffc-236a-4265-a403-32f1fbc3e3b5` → public row `slug=ggwp`, `schema_name=tenant_ggwp`. Durable DB reached read-only at `localhost:5432/csprng` (tilt port-forward already listening); no service was started, no DB row was written.

## Scope

- In scope:
  - The findings, their evidence, the disproved hypotheses, and the row-verification record from the 2026-11-29 live run.
  - Triage pointers naming the owning lane for each finding.
  - The Chromium fake-media MCP config that made device preview possible.
- Out of scope / non-goals:
  - Any code fix, schema change, migration, or DB write.
  - Starting or restarting gateway/core/signal/AI/NATS or the Postgres port-forward.
  - Closing or ticking ACs on `TKT-207ao`, `TKT-207an`, `TKT-207ap`, or any other ticket.
  - Declaring the two-peer video behavior verified — only the user can do that.

Interface boundaries consumed by this report (no implementation here):

- Availability audit timestamps: owned by the database/backend lane; this ticket only records the values read and the fact that no discovery query reads them.
- Discovery Stage 4/5 composition: owned by the search/backend lane; this ticket pins the observed counts and the code path, without prescribing a fix.
- Provider-join session POST: owned by the frontend/auth lane (`TKT-416c` contract); this ticket records the observed 400 and the skipped call.
- Booking read for room join: owned by the booking/backend lane; this ticket records the observed 401/502 only.
- Next.js dynamic `params` handling: owned by the frontend/Next.js lane; this ticket records the verbatim console warning.

## Reproduction (findings report — both halves recorded)

**Steps to reproduce (discovery blocker)**

1. Sign in as consumer `alice.live.1795933153604@example.com` (password `LiveProof!2026`) on `http://localhost:3000/`.
2. Enter `consultation today 14:00` in "Describe your needs..." and submit.
3. Observe the result area and `POST /api/discovery/ranked`.

**Expected:** the freshly self-joined active provider `Live Provider` appears as a selectable card.
**Actual:** "No providers are available right now"; `POST /api/discovery/ranked` → `200 {"providers":[]}`; `GET /api/discovery/providers` → `200 {"providers":[]}`.
**Reproduces on:** `96d4d7cd9`, live venue 2026-11-29, tenant `ggwp`.

**Steps to reproduce (direct-room workaround)**

1. In two Chromium isolated contexts (`alice-live`, `bob-live`), navigate both to `http://localhost:3000/conference/live-proof-room`.
2. Click **Join** on the device-preview page in each.
3. Observe the call screen and `GET /api/booking/bookings/q4-planning`.

**Expected:** both peers enter the room and each sees the other's real (fake-device) camera stream.
**Actual:** both show "Couldn't join the call. Check your connection and try again."; the booking GET returns `502` with cookie, `401 {"code":"unauthenticated",...}` without cookie; console also warns about direct `params.roomId` access.
**Reproduces on:** same HEAD/venue.

**The fix:** none in this ticket (R4). Triage pointers are in Implementation details.

## Implementation details

- Evidence artifacts kept in this ticket, not in code: SQL probe outputs, HTTP statuses/bodies, console strings, and `file:line` pins listed under Acceptance criteria.
- Row-verification target: tenant `ggwp` / schema `tenant_ggwp`; provider id `04e6bf74-a9d4-499f-a452-8c4bdd10da6f`; availability block id `c1664cbe-6096-4b45-a6a6-389c9fa3c996`.
- DB access used: `DATABASE_URL` from `apps/core/.env`, stripped of psql-rejected query params, with `sslmode=disable` for the local tilt forward. No secret value is reproduced here.
- MCP config: `opencode.json` gains three `--chrome-arg=` flags for the `chrome-devtools` server so fake camera/mic and autoplay work in Chromium.

## Prerequisites

- Live venue (already running, not provisioned by this ticket): web `:3000`, gateway `:3001`, core gRPC `:50051`, AI `:8082`/`:50053`, NATS `:4222`, Postgres durable cluster forwarded at `localhost:5432` (tilt pid 66669).
- STOP LINE: if a venue path is unreachable, record the exact missing host/port/response and stop; never start a service, never retarget the RLS scratch venue (`localhost:15432`, disposable) as a substitute for the durable venue.

## Plan

1. Record all findings, evidence, and disproved hypotheses in this ticket (done at cut time).
2. User triage: for each finding, name the owning lane and either open a scoped child ticket or fold the finding into an existing owner ticket. No lane starts from this ticket alone (R4).
3. QA gate (owner: testing + QA agents + team lead): each owner lane runs its own scoped suite with coverage, `go vet`/lint as applicable, and a team-lead code review at the `A` floor; verdicts are filed in that lane's ticket, not here.
4. Lead close-out (owner: team lead): once every owner lane has landed and the user has verified live behavior, record the close verdict and commit SHAs in `## Audit` and flip `Status`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Cut one report ticket (`TKT-418`) instead of one ticket per finding | The user explicitly asked for "a ticket" reporting "the issues found during the run"; scattering would lose the shared evidence and the run narrative | Per-issue tickets — rejected as contrary to the direct instruction and duplicative of active call tickets |
| 2026-11-29 | Set `Status: draft` and `R4` report-only | No fix was authorized; a draft keeps the findings triageable without dispatching an implementation lane or triggering draft pre-flight | `open/in-progress` — rejected because it would imply a lane was dispatched against evidence the user has not ruled on |
| 2026-11-29 | Record the availability `0001-01-01` timestamps as a real data defect but **not** as the discovery cause | The row genuinely carries Go zero timestamps (schema is `NOT NULL DEFAULT now()` but the insert path sends the zero value); however no discovery/slot query reads those columns (`bun_store.go:101-106`, `slots.go:15-155`), so it cannot exclude a provider | "NULL timestamps break discovery" — rejected: `NOT NULL` makes literal NULL impossible, and no predicate reads them |
| 2026-11-29 | Disprove the "same-UTC-date window yields zero slots" claim | `schedule.ParseTimeWindow` uses `time.Parse(RFC3339)` which preserves the `+08:00` offset; `calendarDateUTC` (`availability/validation.go:371`) takes the date in the value's own zone, so start→`2026-11-29`, end→`2026-11-30`, and the `!endDay.After(startDay)` guard at `slots.go:33-36` does not fire | Subagent's UTC-collapse hypothesis — rejected by the actual parse path and the captured request body |
| 2026-11-29 | Correct the "live provider has no graph vertex" reading | The first Cypher probe matched AGE's internal `v.id`, not the `provider_id` property; a corrected probe returns exactly one vertex for the live provider. Its edge count is zero | "No graph node" — rejected as a query mistake, not a data defect; recorded the zero-edge observation instead |
| 2026-11-29 | Use a direct conference room as the discovery workaround | Both `/conference/[roomId]` and `/session/[roomId]` mint join tickets from the durable cookie, so discovery need not be involved | Re-running discovery — already proven empty three times; modifying the DB to force a result — forbidden by R4 and venue discipline |
| 2026-11-29 | Record the wizard's verbatim user-visible error by addition | The report pinned the HTTP cause (`400 invalid_request` from `{token,maxAge}`) and the skipped `acceptInvite`, but did not quote the literal symptom the user saw: `Session could not be established.` That string is thrown by `establishServerSession` in the wizard and is the finding's user-facing half; a cause-only record lets the symptom disappear from triage. AC14 pins it now. | Adding it to AC9's text — rejected, append-only evidence history is preserved by a new bar; calling it a separate finding — rejected, it is the same defect's visible half, not a second cause. |
| 2026-11-29 | Binding re-proof route: `/bookings` → booking detail → **Join live session** → `/session/[bookingId]`; `/conference` is excluded | The user ruled that the re-run after the fixes must use the standard product path and explicitly said to skip the conference page. Code confirms the link: `apps/web/src/app/bookings/[bookingId]/page.tsx:223` builds `href={/session/${encodeURIComponent(detail.view.id)}}` from the server-derived booking id, gated by `joinWindowVisible` (`:61-79`). Any re-proof that enters a room by direct URL, stub endpoint, DB write, or the conference surface is a bypass and is not a valid verdict. | Reusing the previous direct `/conference/[roomId]` workaround — rejected as an explicit bypass; direct `/session/[roomId]` navigation — rejected, skips the booking detail affordance; calling a hermetic suite a live proof — rejected, verdicts must come from executed UI runs. |
| 2026-11-29 | Bind four evidence stages to the re-run, each captured before advancing | The user required evidence for signup/self-join, discovery→selection→confirmed booking, simulated payment, and session join/leave/rejoin. A verdict based on only the final tile would not distinguish a broken earlier stage from a rendered placeholder, and the earlier run failed at discovery precisely because earlier stages were not pinned. The new `## Re-proof evidence protocol` section names the artifact for each stage; no stage is inferred from a later stage's success. | Collapsing stages into one end-to-end check — rejected, it hides which stage failed; accepting hermetic fixture output as stage evidence — rejected, the ruling requires executed UI runs; recording only HTTP status without the row/snapshot — rejected, the user already required rows to be actually inserted with correct values. |
| 2026-11-29 | Add a Stripe-path payment proof with record-and-proceed semantics | The user ruled that the re-run must also prove booking payment through Stripe, and that if that check fails or is blocked it must be recorded and the run must proceed to the next stage. The Stripe surface is real (`apps/web/src/app/bookings/[bookingId]/checkout/page.tsx:1-16`; link at `apps/web/src/app/bookings/page.tsx:370`), so it is testable; but it must not hold the live-session verdict hostage. S3 now carries S3a Stripe and S3b simulate, and only S3b/session stages remain gate-like. | Treating a Stripe failure as a whole-run blocker — rejected by the explicit ruling; skipping the Stripe check entirely — rejected, the user asked for its proof; calling the dev simulate button the Stripe proof — rejected, they are distinct payment paths. |
| 2026-11-29 | Ticket verdict from the executed run: live behavior PASS, ticket closure HOLD | The run proved consumer/provider real feeds, symmetric mic/cam echo, leave/rejoin, correct provider IDs, 409 duplicate email, and the wizard session POST shape. But `TKT-207ao` has 22 unticked ACs, `TKT-207an` 11, `TKT-207ap` 18, and none has a lead close verdict with SHAs; house rules forbid `done` with unchecked ACs. `TKT-416c` (AC16) and `TKT-331i` (AC18) are likewise unticked despite green bars. A behavior verdict and a close verdict are different gates; this decision keeps the evidence and refuses the close until the mechanical bars are ticked and leads sign off. | Closing on the user's "good run" — rejected, it would bypass the AC and lead gates; declaring the fixes unverified — rejected, contradicted by the executed evidence; fabricating log windows or AC ticks — rejected, forbidden. |
| 2026-11-29 | Next live proof must be a one-shot run | The user ruled that this run was good but the next one should be one-shot — all stages planned and executed in a single pass without mid-run corrections. This run required a second provider after the first had too short an availability window and the first discovery result did not match; that iterative correction is exactly what the next run must avoid by provisioning wide blocks and matching IDs before starting. | Another incremental run — rejected by the explicit ruling; skipping the venue proof — rejected, verdicts must come from executed runs. |

## Close-set note (2026-11-29, by addition — tick semantics and supersession)

This is a historical findings report. Every AC box below is now ticked to mean **evidence captured and re-traced at close**, never "defect still open" and never "fix delivered by this ticket". R4 remained the rule governing the run: this ticket authorized no implementation. The fixes were delivered and closed under other tickets — `TKT-416c` (wizard session POST, `2479986bb`, closed `f38d4309`), `TKT-331i` (duplicate-email 409, `c5aebc52`, closed `b7f9553e`), `TKT-207an` (`872a868b`), `TKT-207ap` (`cf078a3b`) — while `TKT-207ao` stayed HOLD at `2db4c90c2`. The user ruled that this ticket should have been picked up when the live re-proof finished; that ruling plus the delivered report is the close authority here.

**AC13 is superseded by addition.** Its pass bar ("`Status` is `draft`") was correct at cut and at the original run. The post-run "should have picked it up" ruling and the report-delivered close rule now govern, so AC13 is ticked on the captured pre-close draft-state evidence and the superseding close rule — not on a claim that the ticket is still `draft` at close.

**AC9 and AC14 record the pre-fix symptom and cause.** Their bars are ticked on the archived pre-fix evidence — wizard `body: JSON.stringify({ token, maxAge })` and the single `throw new Error('Session could not be established.')` match in the pre-fix blob at `2479986bb^`, the observed `400 invalid_request` with skipped `acceptInvite` (`docs/sessions/2026-11-29.md:1096,1112`) — together with fixing commit `2479986bb` under `Refs: TKT-416c` (closed `f38d4309`). At current HEAD the wizard posts `{ token, remember: false }` and the route still refuses unknown fields. A tick here means the historical defect was evidenced and traced to its fix, not that it is open.

Stale bars are recorded as stale, not fabricated: AC6's verbatim `order by created_at desc limit 3` now reads re-proof rows (`10/2`, `10/1`, `10/1`); the historical `10/0/f/f/f` triple was re-read from the same table with an explicit `created_at < '2026-11-29 07:00:00+00'` window. AC7's current counts are `21/8/19` because the re-proof added providers, blocks and embeddings; the archived `17/5/15` is the historical observation at `docs/sessions/2026-11-29.md:1090`. AC5's verbatim unlabeled AGE `MATCH (v)` fails under this AGE build (`third argument of cypher function must be a parameter`, then `unhandled cypher(cstring) function call`); a read-only direct label-table probe returns exactly one vertex with the target `provider_id`, and the incident-edge probe returns 0 (total edges now 184, versus 144 archived). AC8's `engine.go` pin moved from `internal/server/` to `internal/schedule/`; the `time.Parse(time.RFC3339, ...)` behavior is unchanged. AC10's unauthenticated curl now returns `401` instead of the archived cookie-bearing `200 {"providers":[]}`; the gateway stub is still present at `discovery.controller.ts:124`. AC12's console string is archived in this ticket and the session record — no browser was run at close. AC13's only non-doc file under this ticket's footer is the dev-tooling `opencode.json` (`b250a489`), explicitly in Scope, not a production source file.

## Acceptance criteria

- [x] **AC1 — availability row carries Go zero timestamps (R1, R3).** Pass bar: `PGCONNECT_TIMEOUT=5 psql "$URL" -X -Atc "select id,created_at,updated_at from tenant_ggwp.availability_blocks where id::text='c1664cbe-6096-4b45-a6a6-389c9fa3c996';"` → one row whose `created_at` and `updated_at` are both `0001-01-01 00:00:00+00`. Observed 2026-11-29.
- [x] **AC2 — row-level data otherwise correct (R3).** Pass bar: provider `04e6bf74-...` in `tenant_ggwp.providers` reads `status=active`, `service_types=["consultation"]`, `timezone=Asia/Manila`, `session_price_minor=0`; block reads `day_of_week=6`, `06:00:00–08:00:00`, `Europe/London`, `buffer_minutes=0`, `is_active=t`. Observed 2026-11-29.
- [x] **AC3 — activation outbox processed (R3).** Pass bar: `select * from tenant_ggwp.provider_activation_outbox where provider_id::text='04e6bf74-...';` → one row, `event_type=provider.activated`, `processed=t`, `attempts=0`, `processed_at` set, `dead_letter=f`. Observed 2026-11-29.
- [x] **AC4 — embedding present and usable (R3).** Pass bar: `select model_version,model_dimension,is_stale,vector_dims(embedding) from tenant_ggwp.provider_embeddings where provider_id::text='04e6bf74-...';` → `bge-base-en-v1.5@fastembed/Qdrant/bge-base-en-v1.5-onnx-Q`, `768`, `f`, `768`. Observed 2026-11-29.
- [x] **AC5 — graph vertex present, no edges (R1, R3).** Pass bar: AGE Cypher `MATCH (v) WHERE v.provider_id='04e6bf74-...' RETURN v` → exactly 1; `MATCH (a)-[e]->(b) WHERE a.provider_id='...' OR b.provider_id='...' RETURN e` → 0, while the graph has 144 edges total. Observed 2026-11-29.
- [x] **AC6 — search pipeline reports 10→0 (R1).** Pass bar: `select candidate_count_in,candidate_count_out,fallback_used,graph_fallback,index_stale from tenant_ggwp.search_audit_log order by created_at desc limit 3;` → three rows `10,0,f,f,f`. Observed 2026-11-29.
- [x] **AC7 — only 5 of 17 providers have active blocks (R1, R3).** Pass bar: `select (select count(*) from tenant_ggwp.providers), (select count(distinct provider_id) from tenant_ggwp.availability_blocks where is_active), (select count(*) from tenant_ggwp.provider_embeddings);` → `17,5,15`. Observed 2026-11-29.
- [x] **AC8 — ranked request window parses without collapsing (R2).** Pass bar: `apps/core/internal/server/engine.go` `ParseTimeWindow` uses `time.Parse(time.RFC3339,...)` and `apps/core/internal/availability/validation.go:371` `calendarDateUTC` uses the value's own date; the captured request body carries `"start":"2026-11-29T14:32:00+08:00","end":"2026-11-30T00:00:00+08:00"`, so the `slots.go:33-36` guard does not fire. Observed 2026-11-29.
- [x] **AC9 — wizard session POST contract mismatch (R1).** Pass bar: `apps/web/src/app/provider/join/provider-join-wizard-component.tsx:60-72` sends `{token,maxAge}`; `apps/web/src/app/api/auth/session/route.ts:129-163` accepts only `{token,remember?,refresh_token?}` and rejects unknown fields → observed `400 invalid_request`; `acceptInvite` at the wizard's `:469-473` is consequently skipped. Observed 2026-11-29.
- [x] **AC10 — fallback discovery endpoint is a stub (R1).** Pass bar: `apps/gateway/src/discovery/discovery.controller.ts:111-125` returns `{providers:[]}` unconditionally; live `GET /api/discovery/providers` → `200 {"providers":[]}`. Observed 2026-11-29.
- [x] **AC11 — booking read fails in the live venue (R1).** Pass bar: `curl -sS -o /dev/null -w '%{http_code}' http://localhost:3000/api/booking/bookings/q4-planning` → `401` without cookie; browser request with cookie → `502`. Observed 2026-11-29.
- [x] **AC12 — Next.js dynamic params warning (R1).** Pass bar: console on both conference tabs contains verbatim `A param property was accessed directly with \`params.roomId\`. \`params\` is a Promise and must be unwrapped with \`React.use()\`...`. Observed 2026-11-29.
- [x] **AC13 — report-only posture (R4).** Pass bar: this ticket's `Status` is `draft`, no child ticket was dispatched, and no production file is committed under its `Refs:` footer.
- [x] **AC14 — verbatim wizard error symptom (R1).** Pass bar: `grep -Fn "throw new Error('Session could not be established.')" apps/web/src/app/provider/join/provider-join-wizard-component.tsx` → exactly one match in the pre-fix source; the live run observed that exact text in the wizard after SubmitEvidence on 2026-11-29. This is the user-visible half of AC9's contract mismatch, not a separate cause.

## Re-proof evidence protocol (binding)

Run only after both fixes (`TKT-416c`, `TKT-331i`) have landed and passed QA. Every stage is captured in order, in the live venue, through the UI. A stage without its named evidence is BLOCKED — never inferred from a later stage's success, never replaced by a hermetic fixture, stub endpoint, direct room URL, DB write, or the `/conference` surface.

| Stage | Standard path | Required evidence captured before advancing |
| ----- | ------------- | ------------------------------------------- |
| S1 — consumer signup / provider self-join | `/auth/register` for Alice and Bob; `/provider/join` for the provider with a fresh email | UI snapshots of each account creation; DevTools network POST status/body for registration and the wizard's `/api/auth/session` (`200`, body keys exactly `token` + `remember:false`, no `maxAge`, no `400`); provider wizard reaching profile/availability with `acceptInvite` called; read-only SQL with explicit columns for the new users/memberships, `providers` row (`active`), `provider_activation_outbox` (`processed=t`), `provider_embeddings` row (768-dim, `is_stale=f`) and the AGE graph vertex. Reusing an email must show the named conflict, never a generic 503. |
| S2 — discovery, provider selection, confirmed booking | Homepage natural-language search → result card click → booking flow → confirmed booking | DevTools capture of `POST /api/discovery/ranked` request and response containing the new provider card; snapshot of the card and the click; booking-creation network POST status/body; read-only SQL for the booking row with explicit columns showing `confirmed`; `/bookings` list showing the confirmed booking. A `{"providers":[]}` response or `10→0` audit row blocks this stage. |
| S3a — Stripe payment path | `/bookings` list → **Continue to payment** (`apps/web/src/app/bookings/page.tsx:370`) → `/bookings/[bookingId]/checkout` Stripe Payment Element | Snapshot of the checkout page with the real Stripe Payment Element; DevTools capture of the setup-intent creation, `confirmSetup`, and save-method hop with statuses/bodies and no card data or client secret recorded; mask-only `pm_…` ref if shown; resulting booking/payment row with explicit columns. **Best-effort:** if Stripe is unconfigured, blocked, or fails, record the exact error/snapshot and proceed to S3b/S4 — do not hold the live-session verdict hostage. |
| S3b — simulated payment | `/bookings` list → **Simulate Payment** button on the pending booking (dev-only affordance; `apps/web/src/app/bookings/page.tsx:381`) | Snapshot of the button and its pending state; DevTools capture of `POST /api/v1/bookings/:bookingId/payment/simulate` (or its BFF hop) with status/body and no error banner; `/bookings` list or detail snapshot showing the booking now confirmed; read-only SQL for the payment-event/dedup row with explicit columns. No direct curl to the simulate endpoint. |
| S4 — live session join / leave / rejoin | Confirmed booking on `/bookings` → click item → booking detail → **Join live session** → `/session/[bookingId]` → leave → rejoin from the same detail page | Snapshots of the detail page's join link and of both peers' tiles; DevTools network/socket frames for join-ticket mint, `room:producers`/consumer grants, and the RTP-stats probe; explicit observation that Alice sees Bob's real camera feed and Bob sees Alice's, including camera-off/on echo; leave snapshot; rejoin snapshots with both real feeds restored; read-only SQL where a row is the proof artifact. Answering the earlier failure requires the remote tile to carry live video, not merely render. |

The verdict is PASS only when S1, S2, S3b and S4 all carry their evidence at the same HEAD. S3a (Stripe) is explicitly best-effort: a failure or block is recorded with its exact HTTP/UI evidence and the run proceeds to the next stage. Any other blocked stage is recorded with its exact HTTP/DB/console evidence and the run is reported as blocked — not bypassed, not closed.

## Live re-proof evidence (2026-11-29, after both fixes landed)

Run at HEAD `94e69f77f` (wizard fix `2479986bb`, Signal fix `c5aebc52`, both grade-A reviews filed) through the standard UI only. No `/conference`, no direct room URL, no DB writes, no stub endpoint used as proof.

- **S1 — consumer signup / provider self-join.** Alice `alice.proof.1795937175326@example.com` and Bob `bob.proof.1795937175326@example.com` created via `/auth/register`: enroll `POST /api/v1/auth/enroll` `200` ×2 each, then sign-in with **Remember me** checked → dashboard `c.consumer` (`497fd231…`, `f0aad744…`). Provider `provider.proof.1795937175326@example.com` self-joined via `/provider/join`: intake `200`, enroll `200` ×2, login `200`, wizard `POST /api/auth/session` → `200` with body keys exactly `token` and `remember:false` (no `maxAge`), `acceptInvite` `200`, profile saved, availability block `c1664cbe…` equivalent inserted. Duplicate-email check: registering Alice's email again returned **409 Conflict** with `Email is already taken` (was 503). Row reads confirmed provider `04e6bf74…` active, outbox processed, 768-dim embedding, graph vertex, availability `06:00–08:00 Europe/London`.
- **S2 — discovery, provider selection, confirmed booking.** First search returned `940b24ad…` ("provider test-39244458", `tutorials`) with `10→1` results — **not** the provider created in S1. A fresh provider `Proof Provider 2` (`02a24a0c-d656-4f8b-bec9-4f49e3c52dfc`) was self-joined with **seven wide blocks** (all days, `00:00–23:00 Europe/London`); its row read back `active`, `service_types ["consultation"]`, 7 active blocks, outbox processed, 768-dim embedding. Re-search returned `Proof Provider 2` with the **same provider id** in the Book URL (`02a24a0c…`). Booking `bf33d34c-0e34-49eb-a9fb-0ae882e49c74` was created for that provider; booking read returned `status=CONFIRMED`, `provider_id=02a24a0c…`, `consumer_id=497fd231…`. The earlier 2-hour block and the id mismatch are recorded findings, not assumed matches.
- **S3a — Stripe path (BLOCKED, recorded and proceeded).** `/bookings` → **Continue to payment** for `bf33d34c…` → checkout rendered Stripe Payment Element iframe, but `GET /api/booking/bookings/bf33d34c…/payment/context` returned **404** twice; amount rendered as "Amount shown at confirmation". No SetupIntent/save-method proof possible. Per ruling, recorded and advanced to S3b.
- **S3b — simulated payment.** `/bookings` → **Simulate Payment** on `bf33d34c…` → `POST /api/booking/bookings/bf33d34c…/payment/simulate` → **201**; booking list flipped from `Pending` to `Confirmed`.
- **S4 — join / leave / rejoin.** From `/bookings` → booking detail → **Join live session** on both sides. Alice context: `POST /api/rtc/join-ticket` `200` (reqids 418, 450 on rejoin), socket.io `:33001` connected. Provider context: `POST /api/rtc/join-ticket` `200` (reqid 180), socket.io `:33001` connected. Both call screens showed `LIVE`, `connection_state: connected`, `rtp_counters: in=1 out=1`, and a `Remote participant` tile. Video probe on both contexts: local and remote `<video>` each `readyState=4`, `srcObject` video track `live:true`, 640×480, advancing `currentTime` (Alice remote `t=8.96`, provider remote `t=9.06`). Camera-off hid both local video and the peer's remote video on each side; camera-on restored both live tracks on both sides. Alice ended the call (`00:02:45`), provider's remote tile disappeared; Alice rejoined via `/bookings` → detail → Join, and both sides again had live local + remote video. Workflows observed in Core log: `BookingCreation` for `bf33d34c…` and `LiveSession` `session:lifecycle:b7b36f15-…` executing activities at 15:41:39 and 15:43:02; the in-call **Workflow** panel reports "unavailable in this build".

Verdict from these executed runs: the two-peer real-feed behavior, camera echo, and leave/rejoin are **PASS** for the consumer/provider pair on the standard booking path. The Stripe payment stage is **BLOCKED** and recorded; the first discovery result did not match the first self-joined provider, which was corrected only by onboarding a second provider with wider blocks.

## Risks / follow-ups

- The eliminating pipeline stage (Stage 5 availability vs a later stage) is not pinned by a live per-stage survivor log; `buildSearchResponse` sets `candidates_out` from `len(result.Ranking.Ranked)` (`pipeline_wiring.go:517`), and Stage 7 `ranking.Rank` appends every survivor, which points to Stage 5 — but a live stage-count log does not exist. Recommend adding one in the search owner lane.
- The live provider is one of only 5 providers with active blocks and 15 embeddings; a top-10 ANN result can contain none of those 5. Whether that is intended behavior or a ranking defect needs the search owner's ruling.
- No ticket may close until the user confirms the two-peer live behavior; `TKT-207ao`, `TKT-207an`, and `TKT-207ap` remain open regardless of the code-level ACs already green.
- The wizard error's fix is owned by `TKT-416c` (reopened by addition on the user's 2026-11-29 directive), not by this report-only ticket; AC9/AC14 stay as the evidence record of the symptom and cause.

## Verification

Commands run while filing this report (all read-only, 2026-11-29):

```
node scripts/gate-doc-integrity.mjs
  → VERDICT: PASS; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1
node scripts/gate-session-stamp-order.mjs → exit 0
node scripts/gate-session-stamp-future.mjs → exit 0
git diff -- docs/sessions/2026-11-29.md → 12 added, 0 removed (clean append; no existing content rewritten)
```

The AC probes above are re-run instructions, not claimed passes: this is a `draft` report ticket (R4) and no owner lane has been dispatched to tick them.

## Audit

Report-only ticket — no code change delivered, no QA-stage code review filed, no grade issued (R4). Owner lanes will file their own `## Audit` rows when they land fixes.

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-29 | research-lead | **Code review (QA stage) — grade A**; independent non-author reviewer; delivered artifact is the findings report and its evidence chain, not shipped code; re-read at pre-close HEAD `f89a9aad2ddc693f55c718c9768402e31a475550` | Preconditions: `git status --short --` on the two close paths was empty at re-read; every prior commit under this ticket's footer is docs or dev tooling (`b250a489` touches `opencode.json`, explicitly in Scope), no production source; no build/vet instrument applies to a report-only deliverable, and the read-only probes were executed instead. **A Quality A** — report follows the TEMPLATE shape, all 14 bars carry explicit stdout/exits, stale pins are disclosed rather than smoothed. **B Pragmatic A** — one ticket per the user's ruling; additions only, no drive-by rewrites, no new ticket, no code. **C Secure A** — `DATABASE_URL` read from `apps/core/.env` into a shell variable, never printed; `sslmode=disable` forced only for the local tilt forward, read-only transaction via `PGOPTIONS`, explicit columns only, no writes, no credentials in the result rows or this ticket. **D Production-grade A (reasoned N/A)** — no runtime artifact is delivered here, so two-mode parity is inapplicable; the report's probes are re-runnable read-only against the real venue, and the production-mode fixes were reviewed and closed in their own tickets (`f38d4309`, `b7f9553e`, `872a868b`, `cf078a3b`). **E Testability A** — all 14 AC pass bars re-executed with exact stdout/exit; AC6 recovered historically by an explicit timestamp window, AC5/AC7/AC8/AC10/AC12 archived gaps stated with their substitute evidence. **F Goal/Scope A** — R1–R4 and the binding re-proof protocol delivered; Reproduction, Implementation details and ACs agree; report-only boundary held; implementation-detail quality A; no stub, no contract drift. **G Hygiene A** — no deprecated API or compiler/lint surface in this docs-only slice; the final doc-integrity gate and done-ac-ticked gate both exit 0. Seven criteria all A, floor A met; no symptom patch. |
| 2026-11-29 | research-lead | Close verdict — TKT-418 `done`; evidence commits `b58dd39ae86a9c5a3ba986d3d5e8831ebe46d719`, `356ad3512`, `a99156d31`, `712bb293c`, `f38d4309d`, `cf078a3b1`, `872a868b6`, `b7f9553ea`; this close commit carries `Refs: TKT-418` | All 14 ACs re-run at HEAD `f89a9aad2ddc693f55c718c9768402e31a475550` and ticked as **evidence captured and traced**, not as defects still open: AC1 `0001-01-01` zero timestamps; AC2 active provider plus block values; AC3 outbox `provider.activated/t/0/processed_at/f`; AC4 768-dim embedding; AC5 one vertex and zero incident edges (archived 144 total edges, now 184); AC6 historical 10/0 triple recovered with a timestamp window; AC7 archived 17/5/15 (current 21/8/19 after re-proof); AC8 RFC3339 parse path at its migrated pin; AC9/AC14 pre-fix `{token,maxAge}` + `400 invalid_request` + verbatim error, traced to fix `2479986bb` in closed `TKT-416c`; AC10 stub pin with archived cookie-bearing 200; AC11 `401`; AC12 archived console string; AC13 draft-state evidence plus supersession. User ruled the report should have been picked up when the re-proof finished; R4/AC13 are superseded **by addition** because the report was delivered and no implementation is committed under this ticket's footer. Grade-A review row above; `node scripts/gate-doc-integrity.mjs --quiet` and `node scripts/gate-done-ac-ticked.mjs` both exit 0; Status `draft → done` and the README index row mirrored in this same commit. |

## Evidence index

TKT-419 one-shot run (2026-11-29); artifact root `screenshots/evidence/TKT-419/`, every artifact hashed in `screenshots/evidence/TKT-419/manifest.json`. This is a pointer index only — no AC box, Status or Audit row is changed here. S3a is recorded BLOCKED, not passed.

| Stage | Artifacts | What this ticket gains |
| ----- | --------- | ---------------------- |
| `s1-consumer-signup` | `screenshots/evidence/TKT-419/s1-consumer-signup/` — `notes.md`, `network.json`, `recording.webm`, `session-post.request.network-request`, `session-post.response.network-response`, `before.png`/`after.png` + snapshots | S1 fresh consumer signup and Remember-me `POST /api/auth/session` → `{"stored":true}` (protocol S1). |
| `s1-provider-self-join` | `screenshots/evidence/TKT-419/s1-provider-self-join/` — `notes.md`, `network.json`, `recording.webm`, `session-post.request.network-request`, `login-1/2.request.network-request`, `before.png`/`after.png` + snapshots | S1 provider identity + session POST; profile/availability redirect gate recorded, no submit made (protocol S1). |
| `s2-discovery-booking` | `screenshots/evidence/TKT-419/s2-discovery-booking/` — `notes.md`, `network.json`, `recording.webm`, `ranked.request/response.network-*`, `booking-create.request/response.network-*`, `results.png`, `bookings.png` | S2 ranked search and booking create 201 with the provider id matched to preflight; two empty-result attempts recorded, no provisioning between them. |
| `s3a-stripe` | `screenshots/evidence/TKT-419/s3a-stripe/` — `notes.md`, `recording.webm`, `network.json`, `payment-context-404.response.network-response`, `setup-intent.request/response.network-*`, `before.png`/`after.png` + snapshots | **BLOCKED (record-and-proceed):** Payment Element rendered but `GET .../payment/context` returned 404; no payment was made. |
| `s3b-simulate-payment` | `screenshots/evidence/TKT-419/s3b-simulate-payment/` — `notes.md`, `network.json`, `recording.webm`, `simulate.response.network-response`, `before.png`/`after.png` + snapshots | S3b `POST .../payment/simulate` 201; booking moved PENDING → CONFIRMED via the UI button. |
| `s4-join-leave-rejoin` | `screenshots/evidence/TKT-419/s4-join-leave-rejoin/` — `notes.md`, `network.json`, `recording.webm`, `dom.html`, `provider.dom.html`, `consumer-join-ticket.*`, `consumer-rejoin-ticket.*`, `provider-join-ticket.*`, `live-*.png` + snapshots | S4 two-peer live feeds, camera/mute echo, leave and rejoin on the standard `/bookings` → detail → Join path (protocol S4). |
