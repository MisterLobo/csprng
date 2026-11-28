<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Late joiner cannot see the first participant's remote tile

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend, backend, dx
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** supervisor (author/cutter); frontend-lead (research/lead, pending); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-lead (QA review, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`

## Goal

In a 1-1 booked session, the participant who joins second (Bob) must render a tile
for the participant who joined first (Alice), with a real remote media stream —
not a placeholder, not an absent tile. Both participants must see each other.

## Requirements

- **R1 — Reproduction is recorded** with the exact join order and the observed
  asymmetry, in `## Reproduction`, with `file:line` pointers to the responsible
  client and/or Signal path.
- **R2 — Symmetric 1-1 visibility.** After both participants have joined, each
  client renders exactly one remote tile for the other participant, carrying a
  real remote `MediaStream` (no fabricated stream, no `stream: null` placeholder
  standing in for media).
- **R3 — Fail-closed identity.** No remote tile is invented from an unverified
  alias. The tile's identity still comes from the authoritative peer carrier
  (TKT-410 R3/R4, TKT-410e `consumer_id`), never from a guess or a display name.
- **R4 — No regression in the established seams.** TKT-410/410a/410e pinned seams
  (join emit before caps, `room:peers` listener, real-media module exports) stay
  byte-identical. No change to the Join ticket, auth envelope, or 401 path.
- **R5 — Hermetic proof.** A single-outcome Jest fixture drives the exact join
  order (first joiner produces; second joiner joins) and asserts the late joiner
  renders the first joiner's tile with a real stream. No venue, no service start.
- **R6 — Honest streaming.** The fix must wire real `produce`/`consume` and the
  tagged `clientmessage` transport/producer/consumer actions. No hardcoded media,
  no stub tile, no timeout extension as a symptom patch.

## Background / context

User-reported on 2026-11-28, immediately after the TKT-412 join deadlock fix
(`90000feb8b`) landed. TKT-412 removed a premature `waitForConnected` gate from
`apps/web/src/app/session/[roomId]/page.tsx`; that fix unblocked joining but did
not by itself establish two-way media. The earlier investigation already showed
the page has no `produce(` / `consume(` call in its own join path, while
`apps/web/src/app/conference/[roomId]/page.tsx` still carries a
`waitForConnected` gate and builds remote tiles from `room:peers` aliases with
`stream: null`.

A documented constraint may be relevant and must be resolved, not bypassed:
TKT-410 R4/AC24 states that only the Provider renders server-backed peers and
that a Consumer must not turn a display alias into a tile. If Bob is the
Consumer role, Bob's missing tile may be the current intended behavior rather
than a defect — the investigation must say which, with evidence, before any
implementation is dispatched.

## Scope

- **In scope:** the web client's remote-participant/tile path and the real
  `produce`/`consume` wiring for both the session and conference room pages;
  Signal's peer/producer advertisement to a late joiner, if the evidence shows
  the client is not at fault.
- **Out of scope:** TKT-412 (Signal debug diagnostics and the join deadlock) —
  that ticket is being closed separately; display-name carrier and persistent
  mic/camera prefs (TKT-410f); auth envelope / ticket minting; infra or venue
  changes.
- **Interface boundary:** this ticket owns the web-side consumption of the
  existing Join ack and `room:peers` event. The Signal join/peer-set contract is
  owned by the Signal lanes; if the defect is there, this ticket records the
  finding and hands off rather than changing Signal unilaterally.

## Reproduction (bugfix tickets — REQUIRED)

Reported by the user on 2026-11-28:

1. Alice books an appointment with Bob.
2. Alice joins the room first.
3. Bob joins the room second.
4. **Expected:** Alice sees Bob's tile and Bob sees Alice's tile; both remote
   tiles carry real media.
5. **Actual:** Alice can see Bob, but Bob cannot see Alice — there is no remote
   tile for Alice on Bob's client.

Environment: local dev stack (Signal + web), real Join ack path. The exact
page/route used and the participants' assigned roles (Provider vs Consumer)
are to be confirmed by the investigation lane and recorded here with `file:line`
evidence.

## Implementation details

Not yet pinned: the investigation lane must identify the actual break (client
tile rendering, missing producer/consumer wiring, role-based tile suppression,
or Signal's late-joiner peer advertisement) and record the mechanism in the
Decision log before implementation is dispatched. The fix must respect R3–R6.

## Plan

1. Investigation (read-only): trace the remote-tile path in both room pages,
   the `produce`/`consume` calls, and Signal's peer advertisement; identify the
   exact break with `file:line`; decide whether it is a defect or the documented
   TKT-410 R4 behavior.
2. Pin the fix and single-outcome ACs by addition to this ticket.
3. Draft-ticket pre-flight (two read-only lanes) → dispatch only on ACCEPT.
4. Dev → testing → static → independent `A`-floor lead review → final doc gate →
   close.

## Decision log (reasoning required)

| Date | Decision | Reasoning / alternatives rejected |
| ---- | -------- | --------------------------------- |
| 2026-11-28 | Cut a separate bugfix ticket rather than fold this into the TKT-412 close | TKT-412 has its own CLOSE STOP LINE and is mid-close with QA gates in flight; a new symptom with a different code path deserves its own reproduction, ACs and review. Rejected: reopening TKT-412 again (would erase its review trail) or fixing silently with no ticket (violates ticket-first). |

## Acceptance criteria

- [ ] **AC1 — Mechanism pinned.** An investigation note in `## Verification`
      records the exact break with `file:line` evidence and states whether the
      missing tile is a defect or the documented TKT-410 R4 Consumer behavior.
      Pass bar: `grep -Fq 'MECHANISM_PINNED=1' docs/tickets/TKT-413-late-joiner-remote-tile.md && echo OK`.
- [ ] **AC2 — Hermetic late-joiner fixture.** A single-outcome Jest case drives
      first-joiner-then-second-joiner and prints `LATE_JOINER_TILE=1` after
      asserting the late joiner renders the first joiner's tile with a real
      stream. Pass bar: `out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/late-joiner-tile.spec.tsx' --testNamePattern='LATE_JOINER_TILE' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    LATE_JOINER_TILE=1')" = 1 && echo OK`.
- [ ] **AC3 — Seam byte identity.** TKT-410/410a/410e pinned seams stay
      unchanged. Pass bar: `set -e; head=380a3a98788f32b61d9108b0ec1a068557b5300b; f='apps/web/src/app/session/[roomId]/page.tsx'; m=apps/web/src/lib/rtc/media-negotiation.ts; test "$(git show "$head:$f" | sed -n '726,851p' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | git hash-object --stdin)" || exit 1; test "$(git show "$head:$m" | grep '^export ' | git hash-object --stdin)" = "$(grep '^export ' "$m" | git hash-object --stdin)" || exit 1; test "$(git rev-parse "$head:apps/web/src/lib/rtc/device.ts")" = "$(git hash-object apps/web/src/lib/rtc/device.ts)" || exit 1; echo OK`.
- [ ] **AC4 — No fabricated media.** The fix introduces no hardcoded stream,
      no `stream: null` placeholder standing in for the remote participant, and
      no timeout extension. Pass bar: a scoped source assertion plus the AC2
      fixture, with evidence pasted in `## Verification`.

## AC waivers

None.

## Verification

Investigation and QA evidence to be appended by the owning lanes.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | — | — | Pending. |

## Files touched (TKT-413)

None yet.

## Risks / open questions

- The TKT-410 R4/AC24 Consumer-tile rule may mean Bob's missing tile is intended
  for the Consumer role. This must be resolved with evidence before implementation.
- Both `session/[roomId]` and `conference/[roomId]` pages exist with different
  join paths; the user's exact route must be confirmed before the fix is scoped.
- The TKT-412 fix removed the pre-in-call gate only on the session page; the
  conference page still has one. If the user's flow uses the conference page,
  that gate may still block joining there and must be handled in this ticket or
  explicitly handed off.
