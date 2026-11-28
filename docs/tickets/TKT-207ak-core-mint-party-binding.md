<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207ak — Core mint binds the verified subject to the server-resolved party id

- **Type:** fix
- **Priority:** P1
- **Tags:** backend, security, booking
- **Status:** closed — Superseded/closed 2026-11-28 — the Core mint-party binding it would implement contradicts ADR-052 D5 (STANDING-only, participant binding rejected in v1) and ADR-022c S1; ADR-022d D1b–D1e withdrawn as operative by the 2026-11-28 user ruling; any future binding requires a product ruling then ADR-052's own lettered amendment.
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-lead (lead/review, pending); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (static/QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`

## Goal

The Core join-ticket mint accepts a caller only when the caller's verified
subject resolves server-side to the booked party: a Provider presents the
booking's `provider_id` resolved through `providers.user_id → providers.id`, an
owning Consumer presents its subject-equal `consumer_id`, and a second entitled
provider presenting the booked id is refused with the unchanged
`grpcAuthDenied`. The minted `peer_id` is that server-derived party id, so the
byte-frozen presence verifier keeps working with no new request field, claim or
envelope change. Proof is hermetic against a fake `BookingReadPort` with no
venue, service start or credential.

## Requirements

- **R1 — Booking reader at the mint.** A server-sourced `BookingReadPort`
  (`session/service.go:303-308`) is threaded into `AuthGRPCServer`
  (`auth_grpc.go:41-75`) and used by the mint at
  `auth_grpc_join_ticket.go:136,163-178,230`. Absence of the port or of the
  verified row means no mint. Supersedes: none.
- **R2 — Provider is resolved, not compared raw.** For a Provider caller the
  party id is resolved server-side from `claims.Subject` through
  `providers.user_id → providers.id` (`booking_wiring.go:96-109`,
  `auth_grpc.go:592-594`) and that resolved id is compared to
  `row.ProviderID` (`session/adapters.go:270-274`). A raw subject equality here
  is a false-denial defect. Supersedes: [ADR-022d](../adr/ADR-022d-producer-advertisement-carrier.md) D1d(a) literal `claims.Subject == row.ProviderID`, via accepted D1e (2026-11-28 user acceptance, HEAD `47221241`).
- **R3 — Consumer arm stays subject-equal.** The owning Consumer arm remains
  exactly `claims.Subject == row.ConsumerID` (`booking_wiring.go:82-95`), with
  ADR-039a D1's owning-Consumer role-and-row condition. Supersedes: none.
- **R4 — Server-derived mint operand.** The minted `peer_id` is the resolved
  party id, never a free client-supplied value; the request operand at
  `auth_grpc_join_ticket.go:136` cannot select it. Supersedes: [ADR-022d](../adr/ADR-022d-producer-advertisement-carrier.md) D1d(b) mint-operand wording, via accepted D1e(b) (2026-11-28 user acceptance).
- **R5 — Fail-closed with unchanged denial.** A subject/party mismatch, unknown
  role, absent port or row, or an org-admin/platform-admin principal yields no
  `sub` and the unchanged `grpcAuthDenied`; no new denial envelope, status or
  log line. Supersedes: none.
- **R6 — Closed request and claims.** `IssueSessionTicketRequest`
  (`auth.pb.go:1186-1198`) and `authz.Claims` (`claims.go:29-69`) stay
  byte-identical: no new request field and no new claim. Supersedes: none.
- **R7 — Presence verifier frozen.** The byte-frozen presence verifier at
  `live_session_trigger.go:584-596` stays unchanged; the minted `sub` equals the
  party id that verifier compares. Supersedes: none.
- **R8 — Hermetic proof.** The suite runs on a fake `BookingReadPort` and a
  fake subject→providers-row resolver with no database, port, credential or
  service start, and covers the negative second-entitled-provider case.
  Supersedes: none.
- **R9 — ADR-052 reconciliation is a named handoff, not an override.**
  `ADR-052:67` pins the Core tenant+roles check and discloses that a non-party
  tenant principal can mint for the room id. R1–R5 narrow that by addition;
  they do **not** silently override it. The lettered amendment of ADR-052 is
  owned by `architect`, triggered by the product/paired-party ruling;
  `security + backend-lead` own the ruling. ADR-052 itself is not edited here
  and no agent sets `accepted`. Supersedes: none (handoff, no pin is overridden).

## Background / context

Accepted [ADR-022d](../adr/ADR-022d-producer-advertisement-carrier.md) D1c–D1e
settles this half after five review rounds: D1c supplied the carrier but not
the caller→party binding; D1d bound `claims.Subject` to the party id, which is
a different identifier space from the providers-row id; D1e resolved that
identifier-space defect by requiring server-side resolution. Parent:
[TKT-207](TKT-207-live-session-connect.md). The user's 2026-11-28 ruling
"cut two more 207 children; narrow this one" moved the Core-mint half out of
[TKT-207ai](TKT-207ai-late-joiner-remote-tile.md), which is now the web slice
only. The Signal advertisement half is
[TKT-207aj](TKT-207aj-signal-producer-advertisement.md). No AC here waits on
either sibling.

## Scope

- **In scope:**
  - Core `AuthGRPCServer` mint path: `BookingReadPort` threading, subject→party
    resolution, Provider and Consumer party comparisons, minted `peer_id`
    binding, unchanged refusal envelope, and the four hermetic Go fixtures.
- **Out of scope / non-goals:**
  - Signal advertisement and the `room:producers` carrier (owned by TKT-207aj).
  - Web role derivation, `consume` wiring and tile rendering (owned by
    TKT-207ai).
  - Any edit to ADR-052, ADR-039/039a, the Join ack, `room:peers`, the auth
    envelope, the 401 path or the presence verifier bytes.
  - Editing ADR-052:67 in place; that narrowing is a named lettered-amendment
    handoff (R9), not an override by this ticket.
- **Interface boundary:** this ticket owns the mint-side half of ADR-022d D1e —
  the booking-read port, the resolver and the mint operand. The accepted ADR's
  Signal carrier is consumed by TKT-207ai through a fake socket and is owned by
  TKT-207aj; this ticket's ACs do not depend on either landing.

## Reproduction

**Steps to reproduce** (contract-level reproduction from accepted ADR-022d D1d,
confirmed against the code at HEAD `47221241`):

1. Bob books an appointment with Alice; the booking's `provider_id` is Alice's
   providers-row id.
2. A second principal `c.provider`, entitled to read bookings in the tenant,
   authenticates with a verified subject that is **not** Alice's user id and
   reads `provider_id` from the entitled detail projection
   (`apps/gateway/src/booking/booking.controller.ts:468`).
3. That principal calls `IssueSessionTicket` for the booked room, presenting
   Alice's `provider_id` as the request `peer_id`
   (`auth_grpc_join_ticket.go:136`; request shape at `auth.pb.go:1186-1198`).
4. The generic role check passes (`c.provider` is a known role) and the mint
   signs `sub` as the presented id at `auth_grpc_join_ticket.go:230`.

**Expected:** refusal — no `sub` minted, unchanged `grpcAuthDenied`, because the
verified subject does not resolve to the booked party.

**Actual:** the mint succeeds and issues a ticket whose `sub` is the booked
provider's id, which the byte-frozen presence verifier then accepts as Alice.

**Reproduces on:** HEAD `47221241c612144739ecb03d10c420703dc2b3cf` (contract
level; the same call path is exercised by the hermetic fixture in AC5 after the
fix). The companion false-denial case is a legitimate Provider whose stable
user subject differs from the providers-row id: comparing them literally
(`booking_wiring.go:96-109`, `session/adapters.go:270-274`) denies a valid
caller.

**The fix** — thread `BookingReadPort` into `AuthGRPCServer`
(`apps/core/internal/server/auth_grpc.go:41-75`), resolve the caller's provider
id server-side from `claims.Subject` via `providers.user_id → providers.id`
(`apps/core/internal/server/booking_wiring.go:96-109`,
`apps/core/internal/server/auth_grpc.go:592-594`), compare the resolved id to
`row.ProviderID` (`apps/core/internal/session/adapters.go:270-274`) while
keeping the Consumer arm subject-equal (`booking_wiring.go:82-95`), and mint
`peer_id` as that derived party id (`apps/core/internal/server/auth_grpc_join_ticket.go:136,163-178,230`).
No production code is changed by this cutter ticket; the fix is the
implementation slice's work, and the exact locations are pinned here so the
line count is auditable at close.

## Implementation details

- Injection point: the existing in-package resolver / `ProviderRowLookup`
  seam named in accepted ADR-022d's round-6 non-blocking note — no new port is
  invented for the subject→providers-row lookup; `BookingReadPort` itself is
  the existing `session.BookingReadPort` (`session/service.go:303-308`).
- `LoadBooking(ctx, tenantScope, bookingID)` takes the server-derived room id
  as the `bookingID` operand (`ADR-052:73`); no new request field and no
  client-supplied booking id.
- Test seam: `apps/core/internal/server/core_mint_party_binding_test.go`
  (new) carries exactly the four functions named in the ACs, each logging its
  marker line. The fake port returns a controlled `session.BookingSnapshot`;
  the fake resolver maps subjects to providers-row ids without a database.
- Byte guards: baseline HEAD `47221241c612144739ecb03d10c420703dc2b3cf` for
  `auth.pb.go:1186-1198`, `claims.go:29-69` and
  `live_session_trigger.go:584-596`. These files are frozen for this ticket;
  no new constant, enum, claim or verifier branch is added.
- Consumed interface boundary: ADR-052's tenant+roles check and ADR-039a's
  emit gate are consumed byte-for-byte; this ticket adds the party binding at
  the mint only. The ADR-052:67 narrowing is a named lettered-amendment handoff
  owned by `architect`, not an in-place edit and not a silent override.
- Risk class: this is an authz fix touching authentication, so the ≤5-line
  narrow path never applies — the full `A`-floor team-lead code review,
  `## Audit` row and `L8` gate are required regardless of the final line count.

## Plan

1. Verify the frozen bytes at baseline HEAD and pin the four fixture names.
2. Thread `BookingReadPort` into `AuthGRPCServer`, add the server-side subject
   resolution, bind the mint operand and leave the denial path unchanged.
3. Add the four hermetic Go fixtures including the negative
   second-entitled-provider case; run every AC bar verbatim and paste outputs
   into `## Verification`.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped
   suite with coverage (`go test ./... -coverprofile=coverage.out`,
   `go tool cover -func=coverage.out`), run static analysis
   (`go vet ./...`), and **have the team lead perform the code review** —
   seven criteria, `A` floor, grade + per-criterion findings recorded in
   `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits
   landed, QA green cited from `## Audit`; record the close verdict +
   commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Cut the Core-mint half as its own lettered child of TKT-207 | The user ruled "cut two more 207 children; narrow this one"; the mint is a Go/authz lane while 207ai is web and 207aj is Signal, so each needs its own reproduction, fixture and close bar. | Folding it into 207ai (cross-language ACs and an unowned handoff), folding it into 207aj (authz mixed with wire advertisement), a numeric ticket (breaks 207 family numbering). |
| 2026-11-28 | Resolve the Provider party id from the verified subject instead of comparing the raw subject | `claims.Subject` is a stable opaque user id while `row.ProviderID` is a providers-row id (`claims.go:19-23,33`; `session/adapters.go:270-274`); literal comparison false-denies a legitimate Provider. Accepted ADR-022d D1e pins the server-side resolution through `providers.user_id → providers.id`. | Literal subject equality (false denial), a client-supplied party field (impersonation and a request-shape change), a new claim (claims shape is frozen). |
| 2026-11-28 | Keep the Consumer arm subject-equal and keep `grpcAuthDenied` unchanged | `booking_wiring.go:82-95` already makes `claims.Subject == row.ConsumerID` correct; changing the denial envelope would break byte-frozen clients and create a second contract amendment. | A symmetric resolver for Consumer (invented behavior), a new denial code (envelope drift). |
| 2026-11-28 | Reconcile ADR-052:67 by a named lettered-amendment handoff, not by overriding it | ADR-052:67 is an accepted, byte-frozen pin; the narrowing needs a product/paired-party ruling and an `architect`-owned lettered amendment with `security + backend-lead` owning the ruling. Silently rewriting it would break the ADR amendment protocol. | Editing ADR-052 here (foreign scope and no agent sets `accepted`), treating D1e as an override (misstates authority), deferring the handoff entirely (leaves the ruling unowned). |
| 2026-11-28 | Pin four named hermetic fixtures rather than a live Core path | Draft pre-flight executes every AC bar mechanically; a venue-backed bar cannot run on a clean machine and a bar with no positive assertion ticks green on an absent file. | Live cluster test (venue dependency), prose-only verification (not mechanically checkable), one compound fixture (cannot isolate a failed rule). |
| 2026-11-28 | Close this ticket as superseded — the Core-mint party binding is not implementable against standing accepted ADR rulings, and its ADR-022d source rules were withdrawn | The user ruled "Yes — withdraw mint rules, drop 207ak (Recommended)". The binding R1–R5 would add a participant binding at the Core mint, but [ADR-052](../adr/ADR-052-live-session-ownership.md):67 D5 pins Join admission to the ADR-022b **STANDING-only** check with no amendment owed and discloses the non-party-principal residual; :261 records the standing decision row "D5 STANDING-only mint; no ADR-022b amendment owed … Participant binding in v1 — rejected"; :132 Deferred row 2 assigns session-bound mint authorization to `security + backend-lead` with trigger "Product ruling, then its own lettered amendment". [ADR-022c](../adr/ADR-022c-signal-core-action-validation.md):63 D3 pins standing from the validated claims only with the `(tenant, room, peer)` binding signal-asserted; :179 S1 drops `sub` == peer equality and states "nothing reads a handle as a principal". With the 2026-11-28 user ruling, ADR-022d D1b–D1e are withdrawn as operative rules by addition (the text stays byte-identical as history), so no operative ADR contract remains for this slice to implement. The binding may be revisited only after a product ruling and ADR-052's own lettered amendment, owned by `architect` with `security + backend-lead` owning the ruling. This row is by addition: every landed requirement, reproduction, AC, decision row and section above stays byte-identical. | Dispatching it (would implement a binding two standing accepted ADRs reject in v1), leaving it `draft` (an empty draft whose requirements were withdrawn), rewriting the landed requirements or the ADRs (forbidden by addition-only), and folding the mint half into TKT-207ai or TKT-207aj (cross-language ACs plus a withdrawn contract). |

## Acceptance criteria

- [ ] **AC1 — Booking reader reaches the mint. (R1, R8)** Pass bar: `d=apps/core/internal/server/auth_grpc_join_ticket.go; test -f "$d" && test "$(grep -cF 'BookingReadPort' "$d")" -ge 1 && out=$(cd apps/core && go test ./internal/server -run '^TestCoreMintPartyBindingProviderResolved$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'CORE_MINT_PROVIDER_OK' && printf '%s\n' "$out" | grep -Eq '^ok  ' && echo OK`.
- [ ] **AC2 — Provider id resolved from the verified subject. (R2, R8)** Pass bar: `d=apps/core/internal/server/booking_wiring.go; test -f "$d" && test "$(grep -cF 'providers.user_id' "$d")" -ge 1 && test "$(grep -cF 'SELECT id FROM providers WHERE user_id' "$d")" -ge 1 && out=$(cd apps/core && go test ./internal/server -run '^TestCoreMintPartyBindingProviderResolved$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'CORE_MINT_PROVIDER_OK' && printf '%s\n' "$out" | grep -Eq '^ok  ' && echo OK`.
- [ ] **AC3 — Consumer arm is subject-equal. (R3, R8)** Pass bar: `d=apps/core/internal/server/booking_wiring.go; test -f "$d" && test "$(grep -cF 'ConsumerID: ti.UserID.String()' "$d")" -ge 1 && out=$(cd apps/core && go test ./internal/server -run '^TestCoreMintPartyBindingConsumerSubjectEqual$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'CORE_MINT_CONSUMER_OK' && printf '%s\n' "$out" | grep -Eq '^ok  ' && echo OK`.
- [ ] **AC4 — Minted `peer_id` is the server-derived party id. (R4, R8)** Pass bar: `d=apps/core/internal/server/auth_grpc_join_ticket.go; test -f "$d" && test "$(grep -cF 'peer_id' "$d")" -ge 1 && out=$(cd apps/core && go test ./internal/server -run '^TestCoreMintClosedShapesAndVerifierParity$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'CORE_MINT_CLOSED_SHAPES_OK' && printf '%s\n' "$out" | grep -Eq '^ok  ' && echo OK`.
- [ ] **AC5 — Second entitled provider refused. (R5, R8)** Pass bar: `d=apps/core/internal/server/auth_grpc.go; test -f "$d" && test "$(grep -cF 'grpcAuthDenied' "$d")" -ge 1 && out=$(cd apps/core && go test ./internal/server -run '^TestCoreMintPartyBindingSecondEntitledProviderRefused$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'CORE_MINT_REFUSAL_OK' && printf '%s\n' "$out" | grep -Eq '^ok  ' && echo OK`.
- [ ] **AC6 — Request and claims stay closed. (R6, R8)** Pass bar: `head=47221241c612144739ecb03d10c420703dc2b3cf; p=apps/core/internal/grpc/pb/csprng/auth/v1/auth.pb.go; c=apps/core/internal/authz/claims.go; test -f "$p" && test -f "$c" && test "$(git show "$head:$p" | sed -n '1186,1198p' | git hash-object --stdin)" = "$(sed -n '1186,1198p' "$p" | git hash-object --stdin)" && test "$(git show "$head:$c" | sed -n '29,69p' | git hash-object --stdin)" = "$(sed -n '29,69p' "$c" | git hash-object --stdin)" && echo OK`.
- [ ] **AC7 — Presence verifier byte-frozen. (R7, R8)** Pass bar: `head=47221241c612144739ecb03d10c420703dc2b3cf; m=apps/core/internal/server/live_session_trigger.go; test -f "$m" && test "$(git show "$head:$m" | sed -n '584,596p' | git hash-object --stdin)" = "$(sed -n '584,596p' "$m" | git hash-object --stdin)" && echo OK`.
- [ ] **AC8 — Hermetic suite with the negative case. (R8)** Pass bar: `d=apps/core/internal/server/core_mint_party_binding_test.go; test -f "$d" && test "$(grep -cF 'TestCoreMintPartyBindingSecondEntitledProviderRefused' "$d")" -ge 1 && test "$(grep -cF '15432' "$d")" = 0 && out=$(cd apps/core && go test ./internal/server -run 'TestCoreMint' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'CORE_MINT_REFUSAL_OK' && printf '%s\n' "$out" | grep -Eq '^ok  ' && echo OK`.

## AC waivers

None.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

- AC1–AC8 verbatim bars — outputs pasted here at close with exit 0 and `OK`.
- `cd apps/core && go test ./internal/server -run 'TestCoreMint' -count=1 -v -coverprofile=coverage.out` → exit 0, four named fixtures green, coverage recorded.
- `cd apps/core && go vet ./...` → exit 0, no findings in the touched packages.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | — | — | Pending. |
| 2026-11-28 | project-manager | Close verdict (by addition): supersede TKT-207ak | Close — contradictory to standing ADR ruling. User ruling "Yes — withdraw mint rules, drop 207ak (Recommended)"; ADR-052 D5 / Deferred row 2 and ADR-022c S1 reject participant binding in v1, and ADR-022d D1b–D1e are withdrawn as operative by addition. Status `draft → closed`; README index row mirrored in the same commit. No grade — no code was delivered by this ticket and this is not a QA or code-review row. |

## Files touched (TKT-207ak)

| File | Date | Commit |
| ---- | ---- | ------ |
| apps/core/internal/server/auth_grpc.go | pending | pending |
| apps/core/internal/server/auth_grpc_join_ticket.go | pending | pending |
| apps/core/internal/server/core_mint_party_binding_test.go | pending | pending |

## Risks / open questions

- Authz fix: the full `A`-floor team-lead code review is mandatory regardless
  of final line count; the ≤5-line narrow path does not apply.
- `grpcAuthDenied` must stay byte-identical; a new denial shape would widen the
  contract beyond this fix.
- ADR-052:67 remains an open narrowing owned by `architect` on the
  product/paired-party ruling; this ticket does not close that handoff.
- No AC here depends on TKT-207ai or TKT-207aj landing; dispatch of a web or
  Signal lane is a separate user ruling.
