<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-410d — Surface socket connect_error immediately and abort the pending caps request

- **Type:** fix
- **Priority:** P1
- **Tags:** frontend, backend, booking
- **Status:** done
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Child of:** [TKT-410](TKT-410-live-session-peer-discovery.md) — the parent live-session work. This is a LETTERED CHILD of TKT-410 (like TKT-410a): TKT-410 owns browser join/room membership, `room:peers` discovery, and the authoritative participant operand; this ticket owns ONLY the `connect_error` failure path and its copy.
- **Adjacent:** [TKT-410a](TKT-410a-real-media-negotiation.md) (real media, child of TKT-410 — no shared scope); [TKT-410b](TKT-410b-signal-disconnect-presence.md) and [TKT-410c](TKT-410c-signal-join-key-hardening.md) (server-side siblings — no shared paths); [TKT-207j](TKT-207j-web-join-ticket-wiring.md) (the pinned copy and 401 contract, consumed byte-identically); [TKT-407](TKT-407-availability-slots-bearer-forwarding.md) (adjacent bearer-forwarding fix — no shared scope).

## Goal

A terminal socket `connect_error` (for example `unauthorized`) rejects `handleJoin` immediately with a distinct, actionable error instead of falling through to the generic 3-second `requestRouterCaps` timeout and `JoinError`. No `get-router-caps` emit is attempted after a terminal connect error, the pending caps request is aborted, and neither the error copy nor any log line contains a ticket, claim, or PII. The 401 envelope and the [TKT-207j](TKT-207j-web-join-ticket-wiring.md) pinned copy contract stay byte-identical. All bars are hermetic fake-socket tests; no live venue is required.

## Requirements

- **R1 — Immediate distinct rejection.** A terminal `connect_error` rejects `handleJoin` with a new distinct error kind before the 3-second caps timeout elapses; the generic `join-failed` / `COPY_JOIN_FAILED` path remains for genuine join failures only. Supersedes: none.
- **R2 — Abort the caps request.** After a terminal connect error, no `get-router-caps` emit is attempted and any pending caps promise is settled by the error path, not by the timeout. Supersedes: none.
- **R3 — Actionable and clean copy.** The user-visible copy names the refusal plainly and differs verbatim from the generic "Check your connection and try again" message; no token, claim, tenant id, or PII appears in the copy or in any log line added by this fix. Supersedes: none.
- **R4 — Byte-identity of the security surface.** The 401 envelope, the [TKT-207j](TKT-207j-web-join-ticket-wiring.md) pinned copy contract, join-ticket signing, and the socket auth payload shape are unchanged; no new transport surface is introduced. Supersedes: none.

## Background / context

All pins below were read-only verified at cut HEAD `857fde6f8` on 2026-11-27.

- `apps/web/src/app/session/[roomId]/page.tsx:658-660`: the `connect_error` handler only calls `console.error(...)`.
- `apps/web/src/app/conference/[roomId]/page.tsx:724-730`: same shape in the conference page.
- `apps/web/src/app/session/[roomId]/page.tsx:205-210`: `requestRouterCaps` waits 3000 ms and resolves `null` on timeout; `:244` then throws the generic `new JoinError('join-failed', COPY_JOIN_FAILED)`.
- `COPY_JOIN_FAILED` at `session/[roomId]/page.tsx:85-87` is `"Couldn't join the call. Check your connection and try again."`; `COPY_TICKET_INVALID` at `:87` is the [TKT-207j](TKT-207j-web-join-ticket-wiring.md) pinned "This invite link is invalid or expired." and is not changed here.
- `JoinError` at `session/[roomId]/page.tsx:154-159` currently carries only `ticket-invalid | join-failed`; a distinct kind is required so the error surface can show actionable copy without repurposing the pinned ticket-invalid branch.
- [TKT-207j](TKT-207j-web-join-ticket-wiring.md) explicitly ruled that routing a raw server error string into user copy is a new error channel outside its scope; this ticket adds a fixed, sanitized copy constant rather than surfacing the server string.
- The server-side causes are owned by siblings: [TKT-410c](TKT-410c-signal-join-key-hardening.md) for missing key material / stale kids and [TKT-410b](TKT-410b-signal-disconnect-presence.md) for disconnect presence. This ticket repairs only the browser failure UX.
- **PASS-1 pin re-verification (2026-11-28, by addition — every pin above stays byte-identical).** Re-read by bytes at HEAD `cbb65810b1f98835e30c52287f16571e8c030a75`: session `connect_error` handler `session/[roomId]/page.tsx:737-738` (was `:658-660`); conference handler `conference/[roomId]/page.tsx:767-768` (was `:724-730`); session `requestRouterCaps` `:229-252` with the 3000 ms timer at `:239` and the generic throw at `:273` (old pins `:205-210` and `:244`); `COPY_JOIN_FAILED` / `COPY_TICKET_INVALID` at `:90-92` (was `:85-87`); `JoinError` class `:183-186` with its kind union `:184-185` (was `:154-159`). The 3000 ms figure belongs to the **session page only**: the conference page's caps timeout is **800 ms** at `conference/[roomId]/page.tsx:245` (emit at `:247`), not 3000 ms — the earlier generic-3-second claim is corrected here by addition. Also verified: conference `failJoin(ErrorKind, string)` at `:632-640` and no `JoinError` class in the conference file; session `ErrorKind` union at `:436-440`, conference union at `:220-225`, session catch/mapping at `:872-877`, conference catch/mapping at `:892-898`. The full old→new ledger with evidence sits in one dated Decision-log row below.

## Scope

- In scope:
  - Both room pages: a terminal `connect_error` handler that rejects the pending `handleJoin` immediately with a distinct kind and aborts the caps request.
  - A single fixed, actionable copy constant per page; error and log output sanitized to the error class only.
  - Two hermetic Jest fixtures named in `## Implementation details`, plus this ticket's Decision log and index row.
- Out of scope / non-goals:
  - The 401 envelope, [TKT-207j](TKT-207j-web-join-ticket-wiring.md) pinned copy, join-ticket signing, socket `auth` payload shape, and the gateway bearer forwarding owned by [TKT-407](TKT-407-availability-slots-bearer-forwarding.md) — all byte-identical.
  - Live venue runs, Tilt/K8s, port-forwards, credentials, and any test requiring a running Signal server.
  - Browser join emit, `room:peers`, `remoteParticipants`, provider/consumer tiles ([TKT-410](TKT-410-live-session-peer-discovery.md)), mediasoup negotiation ([TKT-410a](TKT-410a-real-media-negotiation.md)), Signal startup posture ([TKT-410c](TKT-410c-signal-join-key-hardening.md)), and disconnect presence ([TKT-410b](TKT-410b-signal-disconnect-presence.md)).
  - Changing the generic `COPY_JOIN_FAILED` copy or the 3000 ms timeout constant used for genuine join failures.
- Interface boundaries (which half is whose):
  - `requestRouterCaps` (`session/[roomId]/page.tsx:205-210`) — **this ticket's half** is the abort-on-terminal-error seam and its test; the success/ack contract and the 3000 ms timeout for genuine failures stay as-is.
  - `JoinError` kind union (`session/[roomId]/page.tsx:154-159`) — **this ticket's half** is one added distinct kind; the `ticket-invalid` branch and its pinned copy are byte-identical ([TKT-207j](TKT-207j-web-join-ticket-wiring.md) owns them).
  - `SignalingSocket` (`apps/web/src/lib/rtc/transport.ts`) — **read-only consumed**: no transport-class change; the fake socket in the fixtures implements the same listener surface.
  - Conference page error surface — **this ticket's half** is the connect-error rejection and copy; the callscreen chrome and mock-conformance surface stay with TKT-207h.

## Reproduction

**Steps to reproduce**

1. In a venue where Signal refuses the join ticket (for example the missing-secret posture in [TKT-410c](TKT-410c-signal-join-key-hardening.md)), the socket emits `connect_error` with `unauthorized`.
2. The page's `connect_error` handler logs the error and returns; `handleJoin` continues into `requestRouterCaps`.
3. No caps ack arrives, so the 3000 ms timer at `session/[roomId]/page.tsx:205-210` resolves `null` and `:244` throws the generic `join-failed` copy.
4. The user sees "Couldn't join the call. Check your connection and try again." with no indication that the server refused the ticket; a caps emit is left pending.

**Expected:** immediate rejection with distinct actionable copy and zero caps emits after the terminal error.
**Actual:** 3-second delay, generic copy, no abort of the caps request.
**Reproduces on:** cut HEAD `857fde6f8`, hermetic fake-socket fixture (no venue needed).

**The fix** — add a terminal-error promise seam to both pages' `connect_error` handlers that rejects the in-flight `handleJoin` with a new distinct error kind and settles the caps promise without emitting `get-router-caps`; render a fixed sanitized copy. The generic timeout path and pinned copy constants stay unchanged.

## Implementation details

- **Error kind (pinned).** One new `JoinError` kind, `connect-refused`, added to the existing union at `session/[roomId]/page.tsx:154-159`; the `ticket-invalid` and `join-failed` branches and their copy stay byte-identical. The copy for `connect-refused` is a fixed literal that never interpolates the socket error object, ticket, claims, or tenant.
- **Handler shape (pinned).** The pages register a `connect_error` listener that records a terminal flag, rejects the pending join promise, and settles the caps promise; `requestRouterCaps` checks that flag and returns without emitting when it is set. No `console.error` of the raw error object is added; the existing generic handler log is not widened.
- **Hermetic fixtures (pinned).** New `apps/web/src/app/session/room-connect-error.spec.tsx` with top-level `it(...)` calls named exactly `unauthorized connect error rejects join before the caps timeout`, `no router caps emit after a terminal connect error`, `connect error copy is actionable and distinct from the generic failure`, `connect error copy and logs carry no token claim or PII`. New `apps/web/src/app/conference/room-connect-error.spec.tsx` with top-level `it(...)` calls named exactly `unauthorized connect error rejects join before the caps timeout`, `no router caps emit after a terminal connect error`. Both use fake sockets and Jest fake timers; no real socket, fetch, env, or venue.
- **Output-reading rule (pinned; PASS-1 replacement at 2026-11-28 — the superseded byte text is quoted verbatim in the Decision log).** Each Jest bar captures both streams with `FORCE_COLOR=0 ... 2>&1` and fails closed on a nonzero command exit (`|| { printf '%s\n' "$out"; exit 1; }`), then requires the literal `Test Suites: 1 passed, 1 total`, a padding-tolerant `Tests:.*1 passed` regex, zero uppercase `FAIL` lines, and exactly one four-space-indented fixture-printed marker line (`grep -cFx -- '    <MARKER>'` = 1), in the proven form of TKT-410/TKT-410a. The cases stay **top-level `it(...)`** with their original names: an anchored `--testNamePattern` skips `describe`-wrapped cases (verified by the technical lane), so wrapping a case changes the selected outcome and is not permitted. No `✓ <case>` count: Nx consumes `--verbose` and `apps/web/jest.config.cts` has no `reporters` key, so the runner emits no per-test `✓`/`PASS` — the technical lane proved this with four controls (Nx single test, direct Jest with `--verbose`, multi-test spec, anchored top-level `it`). No history scan, no env census, no bare `-t` filter matching zero tests.
- **PASS-1 markers (pinned by addition, 2026-11-28).** The six fixture cases keep their top-level names verbatim (hermetic-fixtures bullet above) and each prints exactly one distinctive FAIL-free marker with `console.log('<MARKER>')` after its assertions; Jest indents that printed line four spaces. Mapping: AC1 session `AC410D_SESSION_REJECT_OK`; AC2 conference `AC410D_CONFERENCE_REJECT_OK`; AC3 session `AC410D_SESSION_NO_CAPS_EMIT_OK`; AC4 conference `AC410D_CONFERENCE_NO_CAPS_EMIT_OK`; AC5 session `AC410D_COPY_DISTINCT_OK`; AC6 session `AC410D_NO_SECRET_LEAK_OK`. No marker literal contains uppercase `FAIL`, so the zero-`FAIL` guard cannot reject a correct fixture. The conference cases AC2/AC4 also assert the exact actionable copy literal, its verbatim difference from `COPY_JOIN_FAILED`, and that no added log carries a token, claim, tenant id or PII — the conference equivalents of AC5/AC6 are therefore **in scope and carried by AC2/AC4**, not deferred to a separate box (recorded in the Decision log).
- **PASS-1 terminal-error seam (pinned by addition, 2026-11-28; per-instance, never a module global).** `session/[roomId]/page.tsx:737-739` and `conference/[roomId]/page.tsx:767-769` replace the log-only `connect_error` listener with one that writes a per-instance `useRef<boolean>` terminal flag (`connectRefusedRef`, set `true`, reset to `false` at the start of each join attempt) and invokes a per-instance pending-join reject ref. Only the boolean class is stored: the socket error object, message, ticket, claims and tenant id are never stored, interpolated or logged, and the existing generic handler log is not widened. The handler rejects the in-flight `handleJoin` with `new JoinError('connect-refused', COPY_CONNECT_REFUSED)` on the session page and settles the pending caps promise through a per-instance reject ref so neither the 3000 ms session timer (`:239`) nor the 800 ms conference timer (`conference:245`) can resolve it. `requestRouterCaps` checks the flag before its `get-router-caps` emit (`session:241`, `conference:247`) and throws/returns without emitting when it is set. Terminal throw on the session page: `throw new JoinError('connect-refused', COPY_CONNECT_REFUSED)`. The conference page has no `JoinError` class, so its terminal throw is `throw new Error(COPY_CONNECT_REFUSED)`, mapped by the catch at `conference:892-899` through `failJoin('connect-refused', COPY_CONNECT_REFUSED)` — never a raw server string and never the regex-derived `message` at `conference:894`.
- **PASS-1 late-IIFE cancellation (pinned by addition, 2026-11-28).** The session `joined` IIFE at `session:776-853` runs `await requestRouterCaps` (`:778`) → `await awaitJoinAck` (`:781`) → `await createMediaPlane` (`:787`) → `setPhaseBoth('in-call')` (`:835`) and is raced at `:855-863`. The terminal-error reject must be one of that race's reject sources so the catch at `:864-879` wins before those steps execute; add explicit `if (connectRefusedRef.current) throw new JoinError('connect-refused', COPY_CONNECT_REFUSED);` guards immediately before `createMediaPlane` (`:787`) and before `setPhaseBoth('in-call')` (`:835`). Do **not** set `cancelJoinRef.current` on this path: the catch's `:868-871` early return would send the user back to lobby instead of the error screen. The catch maps `err.kind === 'connect-refused'` to `setErrorKind('connect-refused')` with the fixed copy, so a terminal refusal cannot be followed by a late in-call flip.
- **PASS-1 UI surface (pinned by addition, 2026-11-28).** Add `'connect-refused'` exactly once to the session `ErrorKind` union (`type ErrorKind` at `session:436`, variants `:437-440`; the supplied `:434-439` overlaps this block) and exactly once to the conference `ErrorKind` union (`conference:220-225`, byte-verified). Extend the session catch/mapping at `:872-877` with a `connect-refused` branch that sets `setErrorKind('connect-refused')` and uses the fixed copy, leaving the `ticket-invalid` branch byte-identical. Extend the conference catch/mapping at `:892-898` with `failJoin('connect-refused', COPY_CONNECT_REFUSED)`; `failJoin(ErrorKind, string)` at `:632-640` already tears down silently and sets the error phase. Exact actionable copy literal (pinned, fixed, no interpolation): `const COPY_CONNECT_REFUSED = 'The call server refused this join. Ask the host for a fresh invite and try again.';` — verbatim distinct from `COPY_JOIN_FAILED` (`session:90-91`) and from the TKT-207j pinned `COPY_TICKET_INVALID` (`session:92`), carrying no token, claim, tenant id or PII.

- **PASS-2 render surface (pinned by addition, 2026-11-28; DECISION: the existing fallback is the intended surface — NO new `CallBannerVariant` member).** The `connect-refused` render branch is explicit on BOTH pages, inserted ahead of each page's existing fallback: session `session/[roomId]/page.tsx:1170-1177` (ahead of the `join-failed` fallback in the error-kind ternary at `:1157-1179`) and conference `conference/[roomId]/page.tsx:1278-1288` (ahead of the `room-full` fallback in `renderError`). Both branches render `<CallBanner variant="join-failed" detail={COPY_CONNECT_REFUSED} ... />` with the existing Rejoin / Back-to-list action. The shared `CallBannerVariant` union at `apps/web/src/components/call/CallBanner.tsx:5-11` and its `COPY` record at `:28-52` are NOT changed; the page-local `detail` prop is the established carrier of page-specific actionable copy (the same mechanism the `ticket-invalid` branch uses at `session:1157-1161` and `conference:1261-1276`). Exact actionable literal, fixed on both pages: `const COPY_CONNECT_REFUSED = 'The call server refused this join. Ask the host for a fresh invite and try again.';` — verbatim distinct from `COPY_JOIN_FAILED` (`session:90-91`) and the TKT-207j pinned `COPY_TICKET_INVALID` (`session:92`). The branch passes only that literal: no socket error object, ticket, claim, tenant id, token or PII is interpolated, stored or logged, and no log line is added. Interface boundary: this ticket's half of `CallBanner` is the `detail` string only; the variant set, tone/role logic and CSS stay with TKT-207h and are byte-identical. Rejected: a new `connect-refused` variant (third production file and a shared-interface change on TKT-207h's surface) and fallthrough with no branch (generic copy survives, fails R3).
- **PASS-2 stale-pin ledger (2026-11-28, by addition — no landed text above is edited; every old→new pair byte-verified at HEAD `2557d4603bf96c04eae848040aab964394a6aaf8`).** `## Scope :52-53`: `requestRouterCaps` at `session/[roomId]/page.tsx:205-210` → `:229-252`; `JoinError` at `:154-159` → `:183-186` (its kind union is `:184-185`). `## Reproduction :63`: the 3000 ms timer at `session/[roomId]/page.tsx:205-210` → `:239`; the generic throw at `:244` → `:273`. `## Implementation details :74`: the union at `session/[roomId]/page.tsx:154-159` → `:184-185`. This note supersedes those three line pins at their locations; all other landed bytes stay untouched.

## Plan

1. Implementer lands the two page handlers, the new error kind, and the fixed copy under `Refs: TKT-410d` with explicit pathspecs; no reformatting of untouched page code.
2. Implementer adds the two named Jest fixtures in the same logical slice and pastes outputs into `## Verification`.
3. Implementer runs AC1–AC8 locally; testing agent re-runs the scoped suites with coverage; QA runs static analysis and the non-author review.
4. QA gate (owner: testing + QA agents + team lead): run the scoped Jest suites with coverage, scoped `npx tsc --noEmit -p apps/web/tsconfig.json`, and scoped `npx eslint` over the touched paths, then have `frontend-lead` (non-author) perform the QA-stage code review — seven criteria, `A` floor, grade plus per-criterion findings recorded in `## Audit`. `devops-qa` then runs `node scripts/gate-doc-integrity.mjs --quiet` as the FINAL read-only gate.
5. Lead close-out (owner: `frontend-lead`): verify 100% ACs ticked, all commits landed with `Refs: TKT-410d`, QA and the `A`/`A+` review row cited from `## Audit`; record the verdict and full commit SHAs, and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. Rows are append-only: new dated rows supersede, never rewrite existing rows.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut as sibling `TKT-410d` (fix, P1), NOT folded into TKT-410 and NOT a TKT-207 lettered child; fixed sanitized copy instead of the server error string | User ruling 2026-11-27: "not necessarily 410 but could be sibling ticket instead". The `connect_error` handlers at `session:658-660` and `conference:724-730` only log, so `requestRouterCaps` (`session:205-210`) times out and `:244` throws the generic `join-failed` copy. P1 matches a live-path correctness defect for a real caller. [TKT-207j](TKT-207j-web-join-ticket-wiring.md) ruled that routing raw server strings into user copy is a new error channel; a fixed constant avoids that while remaining actionable. | Folding into TKT-410 rejected: different close bar and the user explicitly allowed siblings. Surfacing the raw `connect_error` message rejected: new error channel and a token or claim could ride on it. Reusing the pinned `ticket-invalid` copy rejected: it would mislabel a socket refusal as an expired invite and change TKT-207j's contract. Waiting for the full 3 s timeout rejected: that is the reported defect. |
| 2026-11-27 | Scope boundary: sibling of TKT-410; no change to 401 envelope, TKT-207j copy, or Signal server files | The browser can fail fast on a terminal socket error without changing what the server emits or what the 401 route renders; keeping those bytes identical preserves the security surface and TKT-207j's pinned contract. | Editing `apps/signal/**` here rejected: owned by TKT-410b and TKT-410c. Editing the gateway bearer path rejected: owned by TKT-407. Touching TKT-411 (another lane's nats-nui ticket at `7ba83829f`) rejected: unrelated scope. Renumbering TKT-410's ACs or changing its Status rejected: no folding was committed in this session. |
| 2026-11-27 | **Rename by addition — numeric ID released for reuse:** this ticket is now `TKT-410d`, a lettered child of TKT-410; the former numeric ID `TKT-414` is deliberately released for reuse under the user's 2026-11-27 ruling that "412, 413, 414 should be renamed so can be reused for other purposes" | `git mv` preserved the cut history as a rename; the only content edits are the ID/title, header cross-references and this appended row — every other landed byte is unchanged. TKT-410's reciprocal cross-reference is owned by a separate pre-flight lane during this pass and is not claimed as updated here. | Keeping a closed `TKT-414` file rejected: the uniqueness gate maps every non-lettered TKT-NNN file to an ID, so the number would stay occupied. Rewriting landed rows rejected: append-only. Editing TKT-410 rejected: another lane owns it. |
| 2026-11-28 | **PASS-1 pre-flight fix set (PM cutter, by addition; Status stays `draft`, every AC stays unticked, no implementation, dispatch, promotion, QA, close or push).** B1: the six AC `✓ <case>` guard fragments and the pinned Output-reading rule were replaced in place by the runner-emitted marker form; their exact prior bytes are quoted here so nothing is lost from the record. B2: every stale Background/Plan anchor was re-verified by bytes and corrected by addition. B3: by-addition terminal-seam, late-IIFE and UI-surface details, plus one new single-outcome union AC. | Technical pass-1 HOLD (implementation-detail C+) named three blockers. **B1** — this repo's Jest 30.2 with `@nx/jest/preset` never emits per-test `✓` or `PASS`: Nx consumes `--verbose`, `apps/web/jest.config.cts` has no `reporters` key, and the technical lane ran four controls (Nx single test, direct Jest with `--verbose`, multi-test spec, anchored top-level `it`) that all showed `✓` count 0. The superseded guard fragment was `test "$(printf ... grep -cF -- '✓ <case>')" = 1` chained ahead of the `FAIL` guard; the superseded rule read in full: `Each Jest bar captures both streams with FORCE_COLOR=0 ... 2>&1, then asserts the literal Test Suites: 1 passed, 1 total, a padding-tolerant Tests:.*1 passed regex, a ✓ <case> count of exactly 1, and zero uppercase FAIL lines. No history scan, no env census, no bare -t filter matching zero tests.` Both now require literal `Test Suites: 1 passed, 1 total`, padding-tolerant `Tests:.*1 passed`, zero uppercase `FAIL`, and exactly one four-space fixture-printed marker via `grep -cFx`; no marker contains `FAIL`. Top-level `it(...)` is retained because an anchored `--testNamePattern` skips `describe`-wrapped cases (verified). All six rewritten bars were executed verbatim from the repo root and are RED solely because the named fixtures are absent. **B2** byte evidence at HEAD `cbb65810b1f98835e30c52287f16571e8c030a75`: session handler old `:658-660` to `:737-738`; conference old `:724-730` to `:767-768`; session `requestRouterCaps` old `:205-210` to `:229-252`, timer old `:205-210` to `:239`, generic throw old `:244` to `:273`; copy constants old `:85-87` to `:90-92`; `JoinError` old `:154-159` to `:183-186` with union `:184-185`. The 3000 ms figure is session-only: conference caps timeout is 800 ms at `conference:245`, not 3000. Also verified: session union `type ErrorKind` `:436` variants `:437-440`, conference union `:220-225`, session catch `:872-877`, conference catch `:892-898`, conference `failJoin(ErrorKind, string)` `:632-640` and no conference `JoinError`. **B3** now pins a per-instance terminal flag and reject refs, the pre-emit throw, race rejection plus pre-`createMediaPlane` and pre-`setPhaseBoth` guards so the late IIFE cannot reach `in-call`, and both unions plus the exact fixed `COPY_CONNECT_REFUSED` literal. Conference equivalents of AC5/AC6 are **in scope**, carried by AC2/AC4 assertions rather than extra boxes. AC7/AC8 stay presence-only needles; making the 401-envelope and TKT-207j-copy byte-identity literal would need blob-hash bars, recorded **advisory, not blocking**. | Keeping `✓` counts rejected: proven absent on this toolchain, so those bars can never go green. Rewriting landed decision rows, Background pins or links rejected: append-only, so corrections ride by addition with old bytes quoted. Ignoring stale pins rejected: an implementer would edit the wrong lines. Leaving the late-IIFE race rejected: a post-error `setPhaseBoth('in-call')` would report a false call state. Closing with ungreenable bars rejected: pre-flight executes every bar. Promotion, dispatch, QA, close and push rejected: PM cutter only at this stage. |
| 2026-11-28 | **PASS-2 pre-flight fix set (PM cutter; by addition except the AC9 operative bar, replaced as instructed. Status stays `draft`, all 10 ACs unticked; no implementation, dispatch, promotion, QA, close or push).** B1: AC9 becomes a bounded per-file union guard. B2: the render surface is pinned on both pages and a single-outcome AC10 is added. B3: three stale line pins are corrected in one by-addition ledger note. | Technical pass-2 HOLD (implementation-detail C+) named three blockers. **B1** — the old AC9 used a `sed` range ending at a standalone semicolon; the unions close on a variant line instead, so the range never terminated. Executed at the current HEAD it extracted 3027 lines (the entire remainder of both files) and reported zero variants, yet two variants anywhere in that remainder would have satisfied `= 2` and ticked the box — a false-green. The bounded `,+12p` bar was executed verbatim at HEAD `2557d4603bf96c04eae848040aab964394a6aaf8` → exit 1 (RED); green control with one bounded variant per file → exit 0 + OK; negatives with two-in-one/zero-in-other, one/zero, and a stray variant outside the union → exit 1. Exact superseded bytes are quoted in `## Verification`. **B2** — the render surface was left to invent; it is now pinned to the existing-fallback surface on both pages with the exact fixed literal, and AC10 was executed RED at cut with a green control plus three negatives proving it ticks only on the intended mapping. **B3** — three stale line pins were byte-verified at the current HEAD and corrected by addition, never by rewriting landed text. | Loose unterminated sed range rejected: 3027-line false-green, cannot discriminate union variants. Fallthrough render with no explicit branch rejected: generic copy survives, fails R3. Ignoring the stale pins rejected: reviewers would follow obsolete line numbers. Closing the draft with the contract invented rejected: Status `draft`, unticked ACs and no dispatch are binding; this fix set only makes the bars checkable. A new `CallBannerVariant` member rejected: a third production file and a shared-interface change on TKT-207h's surface, when the existing `detail` carrier already implements page-specific actionable copy. |
| 2026-11-28 | **PASS-3 dual pre-flight ACCEPT → draft-to-open promotion (PM cutter, by addition. Status draft → open; README TKT-410d status cell mirrored in the same commit; all 10 AC boxes unticked; no implementation, dispatch, QA, close, ADR change or push).** Both read-only lanes returned ACCEPT at HEAD `7a6fdfc058d84922a13036c5d548ec9ffc694248`: technical `frontend-lead` ACCEPT, implementation-detail grade **A−**; lifecycle `frontend-qa` ACCEPT, grade **A−**. Pass count **3 of 10**. | Pre-flight history: pass 1 dual HOLD (technical and lifecycle C+ each); pass 2 technical C+ HOLD; pass 3 dual ACCEPT after `2557d4603bf96c04eae848040aab964394a6aaf8` and `7769485ae` landed the fix set. The pass-1 set replaced the six impossible `✓ <case>` runner needles with four-space fixture-printed marker guards (`grep -cFx`) plus `Test Suites` / `Tests` / zero-`FAIL` guards and pinned the per-instance terminal-error seam, late-IIFE guards and UI surface; the pass-2 set bounded the AC9 union guard to `,+12p` (replacing the unterminated sed range), pinned the single-outcome `connect-refused` render/copy branch as AC10, and byte-verified the three superseded line pins by addition. Non-blocking residuals carried forward, not repaired: AC7 and AC8 are presence-only literal needles in the 401 envelope and TKT-207j invite copy; the AC10 no-variant prose (no shared `CallBannerVariant` change) is not mechanically asserted by the bar; historical superseded line pins remain in landed text with ±1 tail ranges that the by-addition ledgers supersede. Both grades clear their floors (A− ≥ B− for implementation detail) and every operative bar stays executable and fail-closed, so promotion is authorized. Dispatch of the build remains a separate user ruling; ADR acceptance stays user-only. | Closing or dispatching an unreviewed draft rejected: all-ACCEPT at one HEAD is the sole promotion condition and dispatch is not part of it. Repairing residuals rejected: non-blocking at these grades and out of scope for a PM cutter. Rewriting landed decision rows or line pins rejected: append-only; supersede by addition. Sweeping foreign dirty paths rejected: stage only the ticket and its README status cell by explicit pathspec; no push. |

## Acceptance criteria

- [x] **AC1 — Session: an unauthorized connect_error rejects join before the caps timeout (R1).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^unauthorized connect error rejects join before the caps timeout$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC410D_SESSION_REJECT_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC2 — Conference: an unauthorized connect_error rejects join before the caps timeout (R1).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='conference/room-connect-error.spec.tsx' --testNamePattern='^unauthorized connect error rejects join before the caps timeout$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC410D_CONFERENCE_REJECT_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC3 — Session: no router caps emit after a terminal connect_error (R2).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^no router caps emit after a terminal connect error$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC410D_SESSION_NO_CAPS_EMIT_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC4 — Conference: no router caps emit after a terminal connect_error (R2).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='conference/room-connect-error.spec.tsx' --testNamePattern='^no router caps emit after a terminal connect error$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC410D_CONFERENCE_NO_CAPS_EMIT_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC5 — connect_error copy is actionable and distinct from the generic failure (R3).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^connect error copy is actionable and distinct from the generic failure$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC410D_COPY_DISTINCT_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC6 — No token, claim, or PII in the copy or logs (R3).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^connect error copy and logs carry no token claim or PII$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC410D_NO_SECRET_LEAK_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC7 — The 401 envelope copy is byte-identical (R4).** Pass bar: `test -s apps/web/src/app/api/rtc/join-ticket/route.ts && rg -Fq "Session expired or invalid. Please sign in again." apps/web/src/app/api/rtc/join-ticket/route.ts && echo OK` → exit 0, output `OK`.
- [x] **AC8 — The TKT-207j pinned invite copy is byte-identical (R4).** Pass bar: `test -s 'apps/web/src/app/session/[roomId]/page.tsx' && rg -Fq "This invite link is invalid or expired." 'apps/web/src/app/session/[roomId]/page.tsx' && echo OK` → exit 0, output `OK`.
- [x] **AC9 — Both `ErrorKind` unions declare `connect-refused` (R1/R3; PASS-1 B3, by addition).** Single-outcome positive source guard: extract only the two `type ErrorKind` blocks and require exactly one `  | 'connect-refused'` variant in each, so a stray declaration elsewhere cannot satisfy the bar. Pass bar:
  ```
  s='apps/web/src/app/session/[roomId]/page.tsx'; c='apps/web/src/app/conference/[roomId]/page.tsx'; test -f "$s" && test -f "$c" && test "$(sed -n '/^type ErrorKind =/,+12p' "$s" | grep -cF -- "  | 'connect-refused'")" -eq 1 && test "$(sed -n '/^type ErrorKind =/,+12p' "$c" | grep -cF -- "  | 'connect-refused'")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`. RED at cut because neither union declares the kind; green only when both do, once each. Static source guard, not a fixture bar.
  **PASS-2 B1 (2026-11-28, by addition).** The superseded bar used `sed -n '/^type ErrorKind =/,/^;/p'`: the unions close on a variant line (`  | 'reconnect-failed';`) with no standalone `;`, so the range never terminated and extracted the entire remainder of both files (3027 lines at cut). Two variants anywhere in that remainder would satisfy `= 2` — a false-green. The bounded `,+12p` form above requires exactly one variant inside EACH bounded union, with `test -f` guards. Exact superseded bytes and executed controls are recorded in `## Verification`.

- [x] **AC10 — Both pages render the `connect-refused` branch with the pinned actionable copy (R3; PASS-2 B2, single-outcome static source guard).** Assert that each page has exactly one `errorKind === 'connect-refused'` render branch whose bounded 8-line window maps to `variant="join-failed"` with `detail={COPY_CONNECT_REFUSED}`, and that each page defines the exact fixed literal — with no shared `CallBannerVariant` change. Pass bar:
  ```
  s='apps/web/src/app/session/[roomId]/page.tsx'; c='apps/web/src/app/conference/[roomId]/page.tsx'; test -f "$s" && test -f "$c" && test "$(grep -cF -- "errorKind === 'connect-refused'" "$s")" -eq 1 && test "$(grep -cF -- "errorKind === 'connect-refused'" "$c")" -eq 1 && sb=$(sed -n "/errorKind === 'connect-refused'/,+8p" "$s") && cb=$(sed -n "/errorKind === 'connect-refused'/,+8p" "$c") && printf '%s\n' "$sb" | grep -Fq -- 'variant="join-failed"' && printf '%s\n' "$sb" | grep -Fq -- 'detail={COPY_CONNECT_REFUSED}' && printf '%s\n' "$cb" | grep -Fq -- 'variant="join-failed"' && printf '%s\n' "$cb" | grep -Fq -- 'detail={COPY_CONNECT_REFUSED}' && grep -Fq -- "const COPY_CONNECT_REFUSED = 'The call server refused this join. Ask the host for a fresh invite and try again.';" "$s" && grep -Fq -- "const COPY_CONNECT_REFUSED = 'The call server refused this join. Ask the host for a fresh invite and try again.';" "$c" && echo OK
  ```
  → exit 0, output `OK`. RED at cut: neither page has the render branch or the fixed literal. Greenability control and three negatives are recorded in `## Verification`. Static source guard (no fixture marker); the rendered copy is the fixed literal, never the socket error object, ticket, claims or PII.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1–AC6 → FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns=<spec> --testNamePattern=<case> --verbose --runInBand --skip-nx-cache → exit 0 + OK
AC7–AC8 → literal source needles → exit 0 + OK
```

The two named fixture files are absent at cut by design, so AC1–AC6 are necessarily RED until the implementer creates them; that is the fail-closed anchor. Cut-time read-only gates: doc-integrity `--quiet` REGRESSION=0, ticket-uniqueness 0 duplicates, ticket-index-order 0 violations, required-sections PASS, scope-clarity `--staged --quiet` REGRESSION=0, session stamp order/future PASS. No box is ticked at cut.

**PASS-1 fix-pass evidence (PM, 2026-11-28, executed verbatim from the repo root at HEAD `cbb65810b1f98835e30c52287f16571e8c030a75`; by addition — the cut-time sentence above stays byte-identical):**

```
AC1  AC410D_SESSION_REJECT_OK           -> exit 1  No tests found, exiting with code 1 / Pattern: session/room-connect-error.spec.tsx - 0 matches
AC2  AC410D_CONFERENCE_REJECT_OK        -> exit 1  No tests found, exiting with code 1 / Pattern: conference/room-connect-error.spec.tsx - 0 matches
AC3  AC410D_SESSION_NO_CAPS_EMIT_OK     -> exit 1  No tests found, exiting with code 1 / Pattern: session/room-connect-error.spec.tsx - 0 matches
AC4  AC410D_CONFERENCE_NO_CAPS_EMIT_OK  -> exit 1  No tests found, exiting with code 1 / Pattern: conference/room-connect-error.spec.tsx - 0 matches
AC5  AC410D_COPY_DISTINCT_OK            -> exit 1  No tests found, exiting with code 1 / Pattern: session/room-connect-error.spec.tsx - 0 matches
AC6  AC410D_NO_SECRET_LEAK_OK           -> exit 1  No tests found, exiting with code 1 / Pattern: session/room-connect-error.spec.tsx - 0 matches
AC9  static union guard                 -> exit 1  zero connect-refused variants in the two ErrorKind blocks at cut
```

Each RED is the named fixture's absence, not an unmeetable guard. Greenability control: each of the six rewritten guards was run against a synthetic captured output containing the literal `Test Suites: 1 passed, 1 total`, `Tests:       1 passed, 1 total` and exactly one four-space-indented marker — all six returned exit 0 + `OK`. Negative control: the same output with a duplicate marker line and an uppercase `FAIL` line returned exit 1, so a canned marker cannot tick a box. AC census after this pass: 9 unticked boxes, 0 ticked; `✓` survives only in the explanatory rule and the historical decision-row quote, in no operative bar.

**PASS-2 fix-pass evidence (PM, 2026-11-28, executed verbatim from the repo root at HEAD `2557d4603bf96c04eae848040aab964394a6aaf8`; by addition — every line above stays byte-identical except the AC9 operative bar replaced per the instruction):**

Superseded AC9 bar, quoted verbatim so nothing is lost from the record:

```
out=$(sed -n '/^type ErrorKind =/,/^;/p' 'apps/web/src/app/session/[roomId]/page.tsx'; sed -n '/^type ErrorKind =/,/^;/p' 'apps/web/src/app/conference/[roomId]/page.tsx') && test "$(printf '%s\n' "$out" | grep -cF -- "  | 'connect-refused'")" = 2 && echo OK
```

Its falsification: at the current HEAD the `sed` range never terminates (no standalone `;` after either union), extracting 3027 lines and reporting `connect-refused` count 0 — but any two matching lines anywhere in the two file remainders satisfy `= 2`.

```
AC9 bounded bar, cut                 -> exit 1   zero bounded variants in either union
AC9 green control (1 variant/file)   -> exit 0   OK
AC9 neg: two in one / zero in other  -> exit 1
AC9 neg: one / zero                  -> exit 1
AC9 neg: stray outside union         -> exit 1
AC10 render/copy bar, cut            -> exit 1   no connect-refused render branch or literal on either page
AC10 green control (both mapped)     -> exit 0   OK
AC10 neg: conference copy missing    -> exit 1
AC10 neg: generic literal            -> exit 1
AC10 neg: no render branch           -> exit 1
```

Both are static source guards, not fixture bars, so neither needs a marker; both are RED solely because the implementation is absent. The rendered-copy guard is hermetic by construction (fixed literal, no socket error object, no PII/token). AC census after this pass: 10 unticked boxes, 0 ticked. The Plan's "AC1–AC8 locally" line is not rewritten; AC9 and AC10 run alongside it at close.

**Implementer close evidence (frontend-dev, 2026-11-28, by addition — every landed line above stays byte-identical):**

Landing commit `1a6381eb410cbf1534848d08ee3d08e288d860eb` — `fix(web): surface socket connect_error immediately and abort caps request` — footer `Refs: TKT-410d`. Four files, staged by explicit pathspec, no others:

| File | Role |
| ---- | ---- |
| `apps/web/src/app/session/[roomId]/page.tsx` | session page: terminal seam, distinct kind, late-IIFE guards, render branch |
| `apps/web/src/app/conference/[roomId]/page.tsx` | conference page: terminal seam, `failJoin` mapping, render branch |
| `apps/web/src/app/session/room-connect-error.spec.tsx` | NEW — four hermetic top-level fixtures (AC1/AC3/AC5/AC6) |
| `apps/web/src/app/conference/room-connect-error.spec.tsx` | NEW — two hermetic top-level fixtures (AC2/AC4) |

All 10 pass bars re-run verbatim from the repo root by `frontend-dev` at the landing commit (HEAD `1a6381eb…`); every bar executed on its own, each exit 0, output `OK`. Bars quoted verbatim from the AC section:

```
AC1  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^unauthorized connect error rejects join before the caps timeout$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
     printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC410D_SESSION_REJECT_OK')" = 1 && echo OK
     -> exit 0, output OK; marker AC410D_SESSION_REJECT_OK (exactly one four-space-indented line)

AC2  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='conference/room-connect-error.spec.tsx' --testNamePattern='^unauthorized connect error rejects join before the caps timeout$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
     printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC410D_CONFERENCE_REJECT_OK')" = 1 && echo OK
     -> exit 0, output OK; marker AC410D_CONFERENCE_REJECT_OK

AC3  ... --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^no router caps emit after a terminal connect error$' ... | grep -cFx -- '    AC410D_SESSION_NO_CAPS_EMIT_OK' ... && echo OK
     -> exit 0, output OK; marker AC410D_SESSION_NO_CAPS_EMIT_OK

AC4  ... --testPathPatterns='conference/room-connect-error.spec.tsx' --testNamePattern='^no router caps emit after a terminal connect error$' ... | grep -cFx -- '    AC410D_CONFERENCE_NO_CAPS_EMIT_OK' ... && echo OK
     -> exit 0, output OK; marker AC410D_CONFERENCE_NO_CAPS_EMIT_OK

AC5  ... --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^connect error copy is actionable and distinct from the generic failure$' ... | grep -cFx -- '    AC410D_COPY_DISTINCT_OK' ... && echo OK
     -> exit 0, output OK; marker AC410D_COPY_DISTINCT_OK

AC6  ... --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^connect error copy and logs carry no token claim or PII$' ... | grep -cFx -- '    AC410D_NO_SECRET_LEAK_OK' ... && echo OK
     -> exit 0, output OK; marker AC410D_NO_SECRET_LEAK_OK

AC7  test -s apps/web/src/app/api/rtc/join-ticket/route.ts && rg -Fq "Session expired or invalid. Please sign in again." apps/web/src/app/api/rtc/join-ticket/route.ts && echo OK
     -> exit 0, output OK

AC8  test -s 'apps/web/src/app/session/[roomId]/page.tsx' && rg -Fq "This invite link is invalid or expired." 'apps/web/src/app/session/[roomId]/page.tsx' && echo OK
     -> exit 0, output OK

AC9  s='apps/web/src/app/session/[roomId]/page.tsx'; c='apps/web/src/app/conference/[roomId]/page.tsx'; test -f "$s" && test -f "$c" && test "$(sed -n '/^type ErrorKind =/,+12p' "$s" | grep -cF -- "  | 'connect-refused'")" -eq 1 && test "$(sed -n '/^type ErrorKind =/,+12p' "$c" | grep -cF -- "  | 'connect-refused'")" -eq 1 && echo OK
     -> exit 0, output OK

AC10 s='apps/web/src/app/session/[roomId]/page.tsx'; c='apps/web/src/app/conference/[roomId]/page.tsx'; test -f "$s" && test -f "$c" && test "$(grep -cF -- "errorKind === 'connect-refused'" "$s")" -eq 1 && test "$(grep -cF -- "errorKind === 'connect-refused'" "$c")" -eq 1 && sb=$(sed -n "/errorKind === 'connect-refused'/,+8p" "$s") && cb=$(sed -n "/errorKind === 'connect-refused'/,+8p" "$c") && printf '%s\n' "$sb" | grep -Fq -- 'variant="join-failed"' && printf '%s\n' "$sb" | grep -Fq -- 'detail={COPY_CONNECT_REFUSED}' && printf '%s\n' "$cb" | grep -Fq -- 'variant="join-failed"' && printf '%s\n' "$cb" | grep -Fq -- 'detail={COPY_CONNECT_REFUSED}' && grep -Fq -- "const COPY_CONNECT_REFUSED = 'The call server refused this join. Ask the host for a fresh invite and try again.';" "$s" && grep -Fq -- "const COPY_CONNECT_REFUSED = 'The call server refused this join. Ask the host for a fresh invite and try again.';" "$c" && echo OK
     -> exit 0, output OK
```

AC1/AC2/AC3/AC4/AC5/AC6 each ran with `--runInBand --skip-nx-cache`, `FORCE_COLOR=0`, both streams captured via `2>&1`, and each required `Test Suites: 1 passed, 1 total`, `Tests:.*1 passed`, zero uppercase `FAIL`, and exactly one four-space-indented fixture marker. AC census after this pass: 10 ticked boxes, 0 unticked.

**Seam details (read from the landing commit's diff):**

- Per-instance terminal ref + reject refs, never a module global: each page adds `const connectRefusedRef = useRef(false)`, `capsRejectRef = useRef<PendingReject | null>(null)` (session also `pendingJoinRejectRef`). All three are reset (`false`/`null`) at the start of each join attempt. The `connect_error` listener sets only the boolean class (`connectRefusedRef.current = true`) and calls the per-instance reject refs; the socket error object, message, ticket, claims and tenant id are never stored, interpolated or logged.
- Fixed class-only error log: session `console.error('[session socket connect_error] terminal refusal')`, conference `console.error('[conference socket connect_error] terminal refusal')` — the parameter is gone (`(e) =>` → `() =>`), so no raw error is widened into any log line.
- `requestRouterCaps` fails closed before emit: both pages check `if (isRefused())` and throw the fixed copy (`new JoinError('connect-refused', COPY_CONNECT_REFUSED)` session; `new Error(COPY_CONNECT_REFUSED)` conference) before `socket.emit('get-router-caps', …)`; a second `isRefused()` check after `registerReject` settles any pending caps promise via the reject ref (clearing the 3000 ms session / 800 ms conference timer) so neither timer can resolve it.
- Session late-IIFE guards: `if (connectRefusedRef.current) throw new JoinError('connect-refused', COPY_CONNECT_REFUSED);` immediately before `createMediaPlane({...})` and immediately before `setPhaseBoth('in-call')`, so the race catch wins before either step; `cancelJoinRef.current` is deliberately NOT set on this path (its early return would drop the user to lobby instead of the error screen).
- Conference mapping: catch adds `if (connectRefusedRef.current) { failJoin('connect-refused', COPY_CONNECT_REFUSED); return; }` ahead of the regex-derived `message` branch — `failJoin(ErrorKind, string)` tears down silently and sets the error phase with the fixed copy; no raw server string and no derived message.
- Exact render branches: session error-kind ternary adds an `errorKind === 'connect-refused'` branch ahead of the `join-failed` fallback; conference `renderError` adds `if (errorKind === 'connect-refused')` ahead of the `room-full` fallback. Both render `<CallBanner variant="join-failed" detail={COPY_CONNECT_REFUSED} … />` with the existing Rejoin / Back actions. No `CallBannerVariant` change: `apps/web/src/components/call/CallBanner.tsx` is not in the commit's four files; the `detail` prop is the sole carrier.
- The exact fixed literal is defined on one line on each page behind a `// prettier-ignore` guard: `const COPY_CONNECT_REFUSED = 'The call server refused this join. Ask the host for a fresh invite and try again.';`

**Byte-identity (R4):**

- 401 envelope: `apps/web/src/app/api/rtc/join-ticket/route.ts` carries `Session expired or invalid. Please sign in again.` verbatim (AC7 green); the file is not among the commit's four files.
- TKT-207j pinned invite copy: `This invite link is invalid or expired.` (AC8 green) is unchanged in the session-page diff.
- Parent `join` emit / `room:peers` listener: both fixtures assert `socket.count('join') === 1` (session AC3, conference AC4); the diffs do not touch the parent browser join emit or the `room:peers` listener.
- TKT-410a media path: `createMediaPlane` / `apps/web/src/lib/rtc/media-negotiation.ts` are not touched by the commit (the session page only adds a guard before the existing call). A foreign uncommitted `M apps/web/src/lib/rtc/media-negotiation.ts` exists in the shared tree and is outside this ticket's scope — left untouched and not staged.

**Gates (all re-run by `frontend-dev` at the landing commit):**

- `bunx tsc --noEmit -p apps/web/tsconfig.json` → exit 0.
- `bunx eslint` over the four touched paths → exit 0 (the `.eslintignore` migration notice is a pre-existing config warning, not a finding).
- `bunx prettier --check` over the four touched paths → clean ("All matched files use Prettier code style!").
- `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, REGRESSION 0.
- `node scripts/gate-done-ac-ticked.mjs` → PASS (exit 0); `node scripts/gate-audit-placeholder.mjs` → PASS (exit 0).
- `node scripts/gate-ticket-uniqueness.mjs` → PASS (exit 0, no duplicate TKT IDs); `node scripts/gate-ticket-index-order.mjs` → PASS (exit 0, no violations).

**Disclosures:**

- Full web suite shows two pre-existing foreign callscreen stale-mock failures (2 failed / 39 passed), reported by the implementer; they are unrelated to this ticket's file-scoped bars and are left untouched.
- No live venue used: every bar is hermetic (fake socket + Jest fake timers); no Signal server, env, credentials, port-forward or Tilt resource.
- `// prettier-ignore` guards above `COPY_CONNECT_REFUSED` on both pages protect the pinned single-line literal that AC10 greps verbatim — the literal must not be reflowed.

**Frontend-testing gate evidence (frontend-testing, 2026-11-28, by addition — every line above stays byte-identical; no code changed, no AC or Status edit by this gate).** Run from the repo root at HEAD `3dfc9f357cf5d1738eee1bbb6f707177591938c6` (implementer evidence commit `3dfc9f357`, landing commit `1a6381eb410cbf1534848d08ee3d08e288d860eb`).

Full named suites (verbatim commands, both streams captured):

```
FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-connect-error.spec.tsx'
  -> exit 0; Test Suites: 1 passed, 1 total; Tests: 4 passed, 4 total; Snapshots: 0 total;
     markers AC410D_SESSION_REJECT_OK, AC410D_SESSION_NO_CAPS_EMIT_OK, AC410D_COPY_DISTINCT_OK, AC410D_NO_SECRET_LEAK_OK each exactly once (four-space-indented); zero uppercase FAIL lines.
FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='conference/room-connect-error.spec.tsx'
  -> exit 0; Test Suites: 1 passed, 1 total; Tests: 2 passed, 2 total; Snapshots: 0 total;
     markers AC410D_CONFERENCE_REJECT_OK and AC410D_CONFERENCE_NO_CAPS_EMIT_OK each exactly once; zero uppercase FAIL lines.
```

Each of the six fixture cases was run individually through its anchored ticket `--testNamePattern` bar (AC1–AC6 below); every one exited 0 with output `OK` and its single four-space marker. All 10 AC bars were executed verbatim, each in its own subshell, with these results:

```
AC1  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^unauthorized connect error rejects join before the caps timeout$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
     printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC410D_SESSION_REJECT_OK')" = 1 && echo OK
     -> exit 0, output OK
AC2  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='conference/room-connect-error.spec.tsx' --testNamePattern='^unauthorized connect error rejects join before the caps timeout$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
     printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC410D_CONFERENCE_REJECT_OK')" = 1 && echo OK
     -> exit 0, output OK
AC3  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^no router caps emit after a terminal connect error$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
     printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC410D_SESSION_NO_CAPS_EMIT_OK')" = 1 && echo OK
     -> exit 0, output OK
AC4  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='conference/room-connect-error.spec.tsx' --testNamePattern='^no router caps emit after a terminal connect error$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
     printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC410D_CONFERENCE_NO_CAPS_EMIT_OK')" = 1 && echo OK
     -> exit 0, output OK
AC5  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^connect error copy is actionable and distinct from the generic failure$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
     printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC410D_COPY_DISTINCT_OK')" = 1 && echo OK
     -> exit 0, output OK
AC6  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^connect error copy and logs carry no token claim or PII$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
     printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC410D_NO_SECRET_LEAK_OK')" = 1 && echo OK
     -> exit 0, output OK
AC7  test -s apps/web/src/app/api/rtc/join-ticket/route.ts && rg -Fq "Session expired or invalid. Please sign in again." apps/web/src/app/api/rtc/join-ticket/route.ts && echo OK
     -> exit 0, output OK  (401 envelope byte-identity guard green)
AC8  test -s 'apps/web/src/app/session/[roomId]/page.tsx' && rg -Fq "This invite link is invalid or expired." 'apps/web/src/app/session/[roomId]/page.tsx' && echo OK
     -> exit 0, output OK  (TKT-207j pinned invite-copy byte-identity guard green)
AC9  s='apps/web/src/app/session/[roomId]/page.tsx'; c='apps/web/src/app/conference/[roomId]/page.tsx'; test -f "$s" && test -f "$c" && test "$(sed -n '/^type ErrorKind =/,+12p' "$s" | grep -cF -- "  | 'connect-refused'")" -eq 1 && test "$(sed -n '/^type ErrorKind =/,+12p' "$c" | grep -cF -- "  | 'connect-refused'")" -eq 1 && echo OK
     -> exit 0, output OK  (bounded per-file ErrorKind source guard green)
AC10 s='apps/web/src/app/session/[roomId]/page.tsx'; c='apps/web/src/app/conference/[roomId]/page.tsx'; test -f "$s" && test -f "$c" && test "$(grep -cF -- "errorKind === 'connect-refused'" "$s")" -eq 1 && test "$(grep -cF -- "errorKind === 'connect-refused'" "$c")" -eq 1 && sb=$(sed -n "/errorKind === 'connect-refused'/,+8p" "$s") && cb=$(sed -n "/errorKind === 'connect-refused'/,+8p" "$c") && printf '%s\n' "$sb" | grep -Fq -- 'variant="join-failed"' && printf '%s\n' "$sb" | grep -Fq -- 'detail={COPY_CONNECT_REFUSED}' && printf '%s\n' "$cb" | grep -Fq -- 'variant="join-failed"' && printf '%s\n' "$cb" | grep -Fq -- 'detail={COPY_CONNECT_REFUSED}' && grep -Fq -- "const COPY_CONNECT_REFUSED = 'The call server refused this join. Ask the host for a fresh invite and try again.';" "$s" && grep -Fq -- "const COPY_CONNECT_REFUSED = 'The call server refused this join. Ask the host for a fresh invite and try again.';" "$c" && echo OK
     -> exit 0, output OK  (render-branch + pinned-literal source guard green)
```

Scoped regression on touched pages/RTC libs — `FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='(src/app/session/|src/app/conference/|src/lib/rtc/)' --skip-nx-cache` → `Test Suites: 3 failed, 26 passed, 29 total`; `Tests: 3 failed, 100 passed, 103 total`. The six ticket fixtures are green inside this run. The three reds are foreign/pre-existing and are disclosed, not fixed:

```
src/app/session/room.callscreen.spec.tsx    callscreen session room (TKT-207h Slice B) › join wires Device/Transport/E2EE... prints CALLSCREEN_JOIN_WIRED  -> expected "ticket-stub-1", received undefined (stale mock)
src/app/conference/room.callscreen.spec.tsx conference call screen (TKT-207h Slice C) › join wires Device/Transport/E2EE... prints CALLSCREEN_JOIN_WIRED  -> expected "ticket-stub-conf-1", received undefined (stale mock)
src/lib/rtc/interim.spec.ts                 AC3 › no rtc source performs an environment lookup (allowlist is empty) -> src/lib/rtc/config.ts:2 process.env.NEXT_PUBLIC_SIGNAL_URL; config.ts is clean at HEAD 3dfc9f357 and not in this ticket's scope
```

The two callscreen stale-mock failures are the pair disclosed by `frontend-dev` in the implementer evidence above; all three come from files this ticket did not touch and are left untouched. Full web corpus at this dirty shared-tree HEAD (`FORCE_COLOR=0 bunx nx test @csprng/web --skip-nx-cache`) → `Test Suites: 14 failed, 87 passed, 101 total`; `Tests: 20 failed, 833 passed, 853 total` — the wider red set is foreign shared-tree drift, not introduced by TKT-410d. A foreign uncommitted `apps/web/src/lib/rtc/media-negotiation.ts` edit (one added `console.log('ack value:', value)` in `awaitJoinAck`) is present in the tree and was left untouched and unstaged.

Coverage (informational only; no numeric floor pinned for web): the two connect-error specs run with `--coverage` → `All files` Statements 27.67% (745/2692), Branches 12.6% (211/1674), Functions 16.45% (91/553), Lines 30.25% (720/2380), from `coverage/apps/web/index.html`.

Gates re-run at this HEAD (all read-only): `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`; `node scripts/gate-done-ac-ticked.mjs` → exit 0 PASS; `node scripts/gate-audit-placeholder.mjs` → exit 0 PASS; `node scripts/gate-ticket-uniqueness.mjs` → exit 0 PASS (702 ticket files, 402 unique numeric IDs, 0 duplicates); `node scripts/gate-ticket-index-order.mjs` → exit 0 PASS (`VIOLATIONS=0`). AC census at gate: 10 ticked, 0 unticked; Status remains `open`; no code changed by this gate.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-28 | frontend-testing | QA gate: scoped Jest suites with coverage | exit 0; session 4/4, conference 2/2, all six markers, zero uppercase FAIL — full evidence in the detailed row below and commit `ebb0eb92e686a46acda8ec8e6e49e3699ed46a64` |
| 2026-11-28 | frontend-qa | Static gate: scoped `tsc --noEmit` + `eslint` | exit 0, no findings — full evidence in the detailed row below and commit `45c9e1637cfde0edaa5c82293af1af7ef6effa61` |
| 2026-11-28 | frontend-lead | **Code review (QA stage) — grade A** | grade A; per-criterion findings with evidence in the detailed row below and commit `615d9945f0a1f75d7382eb8cb6c2a20b19524f39` |
| 2026-11-28 | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | exit 0; REGRESSION 0 — full evidence in the detailed row below and commit `8fb666b3022633cd86733b3a8fd9e42ce071c32d` |
| 2026-11-28 | frontend-lead | Close verdict + commits: `8fb666b3022633cd86733b3a8fd9e42ce071c32d` (final gate) plus the nine earlier TKT-410d SHAs enumerated in the verdict row below | ACs 10/10 ticked, Status open → done — see the close-verdict row immediately below |
| 2026-11-28 | frontend-dev | Implementation commit `1a6381eb410cbf1534848d08ee3d08e288d860eb` — `fix(web): surface socket connect_error immediately and abort caps request` | Implementation — connect_error UX; four files (2 pages + 2 new specs), footer `Refs: TKT-410d`; all 10 AC bars re-run exit 0 / OK; tsc, eslint, prettier, doc-integrity, uniqueness and index-order clean. Implementer evidence only — no QA verdict. |
| 2026-11-28 | frontend-testing | Testing gate — web suites and all 10 AC bars | Both full named specs green (session 4/4, conference 2/2, all six markers, zero FAIL, exit 0); all AC1–AC10 bars verbatim exit 0 / OK (AC7/AC8 byte-identity, AC9/AC10 source guards green); scoped regression 26/29 suites green with three disclosed foreign reds (2 callscreen stale-mock, 1 pre-existing interim env-lookup); coverage informational only at `coverage/apps/web/index.html`; doc-integrity REGRESSION=0, done-ac-ticked / audit-placeholder / uniqueness / index-order PASS (exit 0). No code changed; Status stays `open`; AC census 10/10. Evidence in `## Verification`. |
| 2026-11-28 | frontend-qa | Static gate — TS/eslint and added-line audit | `cd apps/web && bunx tsc --noEmit -p tsconfig.json` exit 0; scoped `bunx eslint` over the four touched paths with `@typescript-eslint/no-deprecated` at error level exit 0 (the `.eslintignore` ESLintIgnoreWarning is a pre-existing flat-config migration notice, disclosed not fixed); `bunx prettier --check` over the four touched paths exit 0 ("All matched files use Prettier code style!"). Added-line audit PASS on all nine items: `connect-refused` added once to each ErrorKind union; exact `COPY_CONNECT_REFUSED` literal plus `// prettier-ignore` once per page; per-instance terminal refs reject pending join/caps immediately and suppress the caps emit; session late-IIFE guards immediately before `createMediaPlane` and `setPhaseBoth('in-call')`; conference `failJoin('connect-refused', COPY_CONNECT_REFUSED)` ahead of the derived-message branch; explicit render branches with `variant="join-failed"` and `detail={COPY_CONNECT_REFUSED}` on both pages; class-only fixed console.error log (no raw error, token, claim or tenant id); byte-identical 401 envelope, TKT-207j copy, parent `join` emit and `room:peers` listener, and TKT-410a media path; no new env var or credential in added production lines. AC1–AC10 bars re-executed verbatim: each exit 0 / OK. Gates: doc-integrity `--quiet` exit 0 REGRESSION=0 (HISTORICAL-DISCLOSED=308), done-ac-ticked PASS, audit-placeholder PASS, ticket-uniqueness PASS (402 unique IDs, 0 duplicates), ticket-index-order PASS (VIOLATIONS=0). Three foreign red specs disclosed and not fixed (2 callscreen stale-mock, 1 pre-existing interim env-lookup); foreign uncommitted `apps/web/src/lib/rtc/media-negotiation.ts` edit left untouched and unstaged. No grade issued; Status stays `open`; AC census 10/10. Refs: TKT-410d. |
| 2026-11-28 | frontend-lead | **Code review (QA stage) — grade A**; landing `1a6381eb4` (footer Refs: TKT-410d); evidence `3dfc9f35`, testing `ebb0eb92`, static `45c9e163` | Verdict **A** (pass; A floor met). Preconditions 3/3 held: the four scoped paths are clean, `Refs: TKT-410d` is on landing commit `1a6381eb4`, and the toolchain is green (scoped `tsc --noEmit`, `eslint`, `prettier --check` all exit 0; fixture suites re-run green 4/4 session and 2/2 conference at current HEAD). A Quality: established patterns kept (per-instance `useRef` seams, distinct `JoinErrorKind`, `CallBanner` `detail` carrier); no dead code or debug leftovers; added class-only logs at session:785 and conference:806. B Pragmatic: only two pages plus two specs, no drive-by refactor or speculative generality. C Secure: added `connect_error` listeners take no error parameter and log only a fixed class string (session:772-785, conference:798-806); no raw error, token, claim, tenant id or PII stored, interpolated or logged; the PII fixtures inject such markers and find none in copy or logs; 401 envelope and TKT-207j pinned copy byte-identical (AC7, AC8 green). D Production-grade: hermetic no-infra mode via the existing injected `SignalingConnector` fake socket; the real socket path is unchanged and registers the same handler; no live venue by scope (TKT-207g owns that proof); reasoning stated. E Testability: six deterministic top-level fixtures under fake timers assert behavior, including rejection with no timer advance, zero caps emits, and no secret leak; AC9/AC10 source guards had verified green and negative controls in pre-flight. F Goal & Scope: immediate distinct rejection on both pages, pending caps settled before emit (session:242,259; conference:247,264), exactly one union variant and one render branch per page with the exact `COPY_CONNECT_REFUSED` literal (session:95,467,1230; conference:178,228,1326), conference `failJoin` mapping (conference:939), and session late-IIFE guards before `createMediaPlane` and `setPhaseBoth('in-call')` (session:840,890) close the race; parent join/room:peers and TKT-410a media path untouched and `CallBanner.tsx` not in the commit — verified by diff. G Hygiene: tsc/eslint/prettier clean; three pre-existing foreign red specs and the uncommitted `media-negotiation.ts` edit disclosed as outside touched paths. Non-blocking pre-flight residuals (AC7/AC8 presence-only needles; AC10 no-variant prose not mechanically asserted) do not lower the grade — the substance was independently verified by diff. No new credential or env var. Refs: TKT-410d. |
| 2026-11-28 | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` and `node scripts/gate-doc-integrity.mjs --quiet` — run at HEAD `615d9945f0a1f75d7382eb8cb6c2a20b19524f39` (Status `open`, unchanged) | Both exits 0; `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`; `VERDICT: PASS — no REGRESSION-class finding`; zero REGRESSION findings, so no file attributed a REGRESSION. Read-only: no docs rewritten, no AC / decision-row / session / Status edit; no mark done. Refs: TKT-410d. |
| 2026-11-28 | frontend-lead | Close verdict — full SHAs from `git log --format='%H %s' --grep='Refs: TKT-410d'`: `2557d4603bf96c04eae848040aab964394a6aaf8` (pass-1 fix set), `7769485ae3198efcc7177967123ff0f2eefc25ba` (pass-2 fix set), `da5c31c89e040dc0187058c37159e835ccf83496` (draft→open promotion), `bed917b945fe4387dd7e9349294ec197c42937a9` (promotion session record), `1a6381eb410cbf1534848d08ee3d08e288d860eb` (implementation landing), `3dfc9f357cf5d1738eee1bbb6f707177591938c6` (implementer evidence + AC tick), `ebb0eb92e686a46acda8ec8e6e49e3699ed46a64` (testing gate), `45c9e1637cfde0edaa5c82293af1af7ef6effa61` (static gate), `615d9945f0a1f75d7382eb8cb6c2a20b19524f39` (code review grade A), `8fb666b3022633cd86733b3a8fd9e42ce071c32d` (final doc-integrity gate) | Grade **A** re-affirmed from the review row above (not re-graded). ACs 10/10 ticked, 0 unticked; Status open → done. Close-time gates re-run: `node scripts/gate-doc-integrity.mjs --quiet` exit 0, REGRESSION=0, VERDICT PASS; `node scripts/gate-done-ac-ticked.mjs` exit 0, REGRESSION=0, PASS; `node scripts/gate-audit-placeholder.mjs` exit 0, REGRESSION=0, PASS. Outcome: `connect_error` on both pages rejects the pending `handleJoin` immediately with a distinct actionable `COPY_CONNECT_REFUSED`, suppresses the caps emit, settles the pending caps promise, logs only a sanitized error class, and renders explicit branches with the existing `CallBanner` `variant="join-failed"` / `detail` carrier; the session late-IIFE guard closes the race; the 401 envelope, TKT-207j pinned copy, parent `join` emit / `room:peers` listener and the TKT-410a media path remain byte-identical. Residuals (pre-existing or foreign, not fixed here): three foreign red specs — two callscreen stale-mock failures and the pre-existing interim env-lookup; no live venue proof (owned by TKT-207g); AC7/AC8 presence-only literal needles and the AC10 no-variant prose remain the disclosed pre-flight residuals; a foreign uncommitted `apps/web/src/lib/rtc/media-negotiation.ts` edit stays untouched and unstaged in the shared tree. Refs: TKT-410d. |

## Files touched (TKT-410d)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-410d-socket-connect-error-ux.md | 2026-11-28 | `8fb666b3022633cd86733b3a8fd9e42ce071c32d` (close verdict; full landed-SHA list in `## Audit`) |
| docs/tickets/README.md | 2026-11-27 | `9a80d16f` — the shared index-row commit, carrying all three sibling rows under `Refs: TKT-410b` |

## Risks / open questions

- The new `connect-refused` kind touches an error surface but not auth, tenant isolation, schema, or a wire format; the full QA-stage code review applies because the change exceeds a few lines across two pages and two specs.
- The full web suite has known foreign reds in unrelated files at cut; the bars are file-scoped to this ticket's own specs and do not claim a green corpus-wide suite.
- Foreign uncommitted paths remain in the shared tree at cut; only the two paths in `## Files touched` are staged, and any interleave is escalated rather than reverted.
- No dispatch, pre-flight promotion, ADR change, or push is authorized by this cut; Status stays `draft` and every AC stays unticked.
