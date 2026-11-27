<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-410d — Surface socket connect_error immediately and abort the pending caps request

- **Type:** fix
- **Priority:** P1
- **Tags:** frontend, backend, booking
- **Status:** draft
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
- **Output-reading rule (pinned).** Each Jest bar captures both streams with `FORCE_COLOR=0 ... 2>&1`, then asserts the literal `Test Suites: 1 passed, 1 total`, a padding-tolerant `Tests:.*1 passed` regex, a `✓ <case>` count of exactly 1, and zero uppercase `FAIL` lines. No history scan, no env census, no bare `-t` filter matching zero tests.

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

## Acceptance criteria

- [ ] **AC1 — Session: an unauthorized connect_error rejects join before the caps timeout (R1).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^unauthorized connect error rejects join before the caps timeout$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ unauthorized connect error rejects join before the caps timeout')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC2 — Conference: an unauthorized connect_error rejects join before the caps timeout (R1).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='conference/room-connect-error.spec.tsx' --testNamePattern='^unauthorized connect error rejects join before the caps timeout$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ unauthorized connect error rejects join before the caps timeout')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC3 — Session: no router caps emit after a terminal connect_error (R2).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^no router caps emit after a terminal connect error$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ no router caps emit after a terminal connect error')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC4 — Conference: no router caps emit after a terminal connect_error (R2).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='conference/room-connect-error.spec.tsx' --testNamePattern='^no router caps emit after a terminal connect error$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ no router caps emit after a terminal connect error')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC5 — connect_error copy is actionable and distinct from the generic failure (R3).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^connect error copy is actionable and distinct from the generic failure$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ connect error copy is actionable and distinct from the generic failure')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC6 — No token, claim, or PII in the copy or logs (R3).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-connect-error.spec.tsx' --testNamePattern='^connect error copy and logs carry no token claim or PII$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ connect error copy and logs carry no token claim or PII')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC7 — The 401 envelope copy is byte-identical (R4).** Pass bar: `test -s apps/web/src/app/api/rtc/join-ticket/route.ts && rg -Fq "Session expired or invalid. Please sign in again." apps/web/src/app/api/rtc/join-ticket/route.ts && echo OK` → exit 0, output `OK`.
- [ ] **AC8 — The TKT-207j pinned invite copy is byte-identical (R4).** Pass bar: `test -s 'apps/web/src/app/session/[roomId]/page.tsx' && rg -Fq "This invite link is invalid or expired." 'apps/web/src/app/session/[roomId]/page.tsx' && echo OK` → exit 0, output `OK`.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1–AC6 → FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns=<spec> --testNamePattern=<case> --verbose --runInBand --skip-nx-cache → exit 0 + OK
AC7–AC8 → literal source needles → exit 0 + OK
```

The two named fixture files are absent at cut by design, so AC1–AC6 are necessarily RED until the implementer creates them; that is the fail-closed anchor. Cut-time read-only gates: doc-integrity `--quiet` REGRESSION=0, ticket-uniqueness 0 duplicates, ticket-index-order 0 violations, required-sections PASS, scope-clarity `--staged --quiet` REGRESSION=0, session stamp order/future PASS. No box is ticked at cut.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: scoped Jest suites with coverage | <exit 0 + summary> |
| <YYYY-MM-DD> | <QA agent> | Static gate: scoped `tsc --noEmit` + `eslint` | <exit 0, no findings> |
| <YYYY-MM-DD> | <frontend-lead> | **Code review (QA stage) — grade A or A+** | <per-criterion findings with evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <frontend-lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, Status → done> |

## Files touched (TKT-410d)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-410d-socket-connect-error-ux.md | 2026-11-27 | <short SHA at landing> |
| docs/tickets/README.md | 2026-11-27 | `9a80d16f` — the shared index-row commit, carrying all three sibling rows under `Refs: TKT-410b` |

## Risks / open questions

- The new `connect-refused` kind touches an error surface but not auth, tenant isolation, schema, or a wire format; the full QA-stage code review applies because the change exceeds a few lines across two pages and two specs.
- The full web suite has known foreign reds in unrelated files at cut; the bars are file-scoped to this ticket's own specs and do not claim a green corpus-wide suite.
- Foreign uncommitted paths remain in the shared tree at cut; only the two paths in `## Files touched` are staged, and any interleave is escalated rather than reverted.
- No dispatch, pre-flight promotion, ADR change, or push is authorized by this cut; Status stays `draft` and every AC stays unticked.
