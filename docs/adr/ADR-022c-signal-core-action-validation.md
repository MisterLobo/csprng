# ADR-022c — Signal → Core in-session action validation — scoped amendment to ADR-022b's never-transits-signal rule

- **Status:** draft
- **Tags:** security, backend
- **Date:** 2026-11-04
- **Amends (by reference; body untouched):** [ADR-022b-join-ticket-mint-authority.md](./ADR-022b-join-ticket-mint-authority.md) (`accepted` 2026-10-22) — the absolute M2 never-transits-signal sentences at `ADR-022b:61` and `ADR-022b:73` are narrowed to the MINT hop; Deferred row 2 (`ADR-022b:224`, the signal → Core gRPC client tombstone) is un-tombstoned for the action hop only. **ADR-022b's body is untouched (append-only); this ADR records the amendment, it does not rewrite ADR-022b.** Nothing in ADR-022b's Decisions D1–D3, its room ↔ tenant binding, its wave-1/wave-2 custody, or its production trigger is superseded except as named here.
- **Linked ticket:** none at draft cut (the build ticket follows acceptance; no build ticket is cut by this ADR)
- **Author:** architect · **Reviewers:** security, backend-lead — the tags name them; the author may not be the sole reviewer

## Purpose

ADR-022b's M2 ruling — the auth JWT never transits signal (`ADR-022b:61`, `:73`) — was stated in absolute form: signal has no Core client at all, and no Core hop exists outside mint. That absolute form is too broad: a live session's consequential actions (screen share, chat, recording start/stop) need a Core verdict per action, and the tree today has no owner for that check. This ADR scopes the never-transits-signal rule to the mint hop and records the M1-shaped in-session action hop it leaves room for, so the mint posture stays exactly as ADR-022b decided while the action hop gets a named authority, contract, and hygiene — now, before implementers invent one of their own.

## Audience

- **architect:** owns this ADR's text and the review routing
- **security:** reviews the action-hop credential hygiene, the tier split, and the fail-open/fail-closed posture
- **backend-lead:** reviews the contract fit against the landed `AuthService` surface and the buildability of the signal → Core hop
- **backend-dev:** implements the post-acceptance builds named in `## Deferred` (the new RPC, the signal → Core client, the tier enforcement)
- **frontend-dev:** implements the UI rule that only the Core verdict renders (no optimistic flip) for Tier 2/3 actions

## Context

**What ADR-022b decided (the baseline this amendment scopes).** ADR-022b (`accepted` 2026-10-22) decides D1: the join-ticket mint authority is Core; signal verifies the join ticket locally at the handshake; the fork is M2 — the auth JWT never transits signal (M2 paragraph at `ADR-022b:61`, credential-role paragraph at `:73`). The Core hop is at mint only, never on the connect or reconnect path, upholding `ADR-022:147`'s per-connect rejection. Deferred row 2 (`ADR-022b:224`) records the signal → Core gRPC client as a tombstone: "Signal → Core gRPC client — NOT REQUIRED under the decided M2… signal needs no Core client at all." Measured against the tree today: signal compiles no Core auth proto — `apps/signal/build.rs` compiles only `signal.proto`, `opaque.proto`, and `health.proto` (`apps/signal/build.rs:8-10, 25-32`); `rg -n 'AuthorizeSessionAction' apps/ proto/` → exit 1 (no action-validation RPC exists).

**The contract count is verified.** `proto/csprng/auth/v1/auth.proto` carries 8 RPCs today (`ExchangeAssertion`, `RevokeToken`, `MintBootstrapCredential`, `FetchWrappedKeys`, `StoreWrappedKeys`, `StoreProviderWrappedKeys`, `ReadCallerIdentity`, `FetchProviderPubkey` — `proto/csprng/auth/v1/auth.proto:45-119`). The ninth is the mint RPC `IssueSessionTicket` (TKT-207t scope; `rg -n 'IssueSessionTicket' proto/csprng/auth/v1/auth.proto` → exit 1 at draft cut — the RPC is not yet landed). The RPC this ADR adds is therefore the tenth.

**The join ticket is admission-only.** The ticket's freshness is bounded: join-ticket TTL 600 s, clock-skew tolerance 60 s (TKT-207v, Status `done`, bounds table rows `join-ticket TTL | 600 | s | new` and `clock-skew tolerance | 60 | s` as carried/new — `docs/tickets/TKT-207v-auth-provenance-bounds.md:53-56`), reconciled as `jti_cache_ttl_secs` 660 = 600 + 60 at `apps/signal/src/rtc/signaling/mod.rs:140`. The ticket carries no roles and is forgeable in wave 1 (ADR-022b D2 records the cost, not hidden) — it asserts admission, not standing. So any action whose effect outlives the requesting client cannot rest on the ticket alone.

**The parent's per-connect rejection is normative.** `ADR-022:147` ("Verify locally, authorize at mint") rejects per-connect Core calls because they "couple signaling availability to Core liveness on the flakiest path." ADR-022b upholds it. This amendment must not re-open it: the action hop is a per-action cadence, never a per-connect cadence.

**Core's existing validation shape.** Core already validates a presented Core JWT on `FetchWrappedKeys` and `StoreWrappedKeys` (`apps/core/internal/server/auth_grpc.go:395`, `:406`, `:417`; `:649`, `:697`; read by ADR-022b's Context and cited at `ADR-022b:27`, `:223`) — the new RPC is a new surface on a capability Core already has, not a new capability.

## Decision

**D1 — The never-transits-signal rule is scoped to the MINT hop; the mint posture itself is unchanged.** The mint stays M2 (gateway edge, one route + one method, signal never sees the JWT for admission). Requests that route the auth JWT to signal for the mint hop remain rejected under ADR-022b's M2: the narrowed scope changes which hops the rule covers, not the mint hop's edge. **Authorised verdict-flow:** web → signal (WSS, join ticket already admitted) → Core (RPC, opaque auth JWT per action) → verdict → signal enforces + broadcasts authoritative state. The action hop is per-action, never per-connect and never per-message. Deferred row 2 (`ADR-022b:224`) is un-tombstoned for this hop only — the signal → Core gRPC client returns for the action hop and for no other hop; the M2 mint posture, its tombstone rationale for the mint hop, and the numbering disclosure at `ADR-022b:224` stand.

**Unchanged invariants — stated explicitly so they are not re-litigated:**

- **F21 holder set stays `{Core, P}`.** Signal never verifies a Core JWT locally and holds no JWT secret. The action hop forwards the JWT opaquely; the verdict is what crosses back, never a locally-asserted identity.
- **Per-connect Core-call rejection stands** (`ADR-022:147`). The action hop is per-ACTION cadence; speculatively adding a Core call to the connect or reconnect path is forbidden by this ADR.
- **Join ticket admission-only.** It carries no roles, is forgeable in wave 1 (ADR-022b D2's honest cost), and expires at the recorded 600 s TTL (TKT-207v). It suffices to admit, never to authorize a consequential action.
- **No roster anywhere.** Core checks the principal's permissions per action as sole authority, from the validated claims only — never from a request body, never from a roster read. Core's live-room participation set stays signal's (ADR-022b D1; ADR-022a D1), and signal answers "who is in this room" while Core answers "does this principal have standing for this action."

**D2 — The in-session action tiers (new; user-directed 2026-11-04).** Three tiers, with the governing rule: *if the action's effect outlives the requesting client, Core authorises it.*

- **Tier 1 — local-only:** mic, camera, reactions, hand, view, devices. No Core authorization; the admitted join ticket suffices. Effects are confined to the requesting client's media state.
- **Tier 2 — room-affecting:** screen share, chat, annotate, transcript toggle, end-for-all, eject/move, lock. **Core verdict required** before signal enforces and broadcasts.
- **Tier 3 — consent-affecting:** recording start/stop, transcript start/stop. **Core verdict required plus a durable consent record** per ADR-026 (`ADR-026-recording-key-hierarchy.md`, Status `accepted`) — the consent record is a Core-side durable artefact, not a signal-local flag.

**D3 — Contract: one new RPC on `AuthService`.** Name (recommended, see the recommendation note below): `AuthorizeSessionAction`. Request carries an action descriptor plus the room/session binding; the bearer travels in gRPC metadata (`authorization`) per the existing `AuthService` pattern (`apps/gateway/src/auth/backends.ts:283-287` `metadataFor`; Core reads the bearer from metadata at `apps/core/internal/server/journey_grpc.go:253`). Response carries the verdict only. **The action varies as a parameter, not a method** — one RPC, not one RPC per action. This is the tenth RPC on the service (8 current + `IssueSessionTicket` (9th, TKT-207t) + this one (10th)). The RPC's parameterised shape keeps `ADR-022b`'s standing-check pattern ("tenant + roles" from the validated claims, mismatch → refuse, absent operand → refuse) generalised from "may mint a ticket" to "may perform this action."

### Recommendation note — RPC name

**Recommended value:** `AuthorizeSessionAction`

**Reasoning:** brief-supplied `e.g.` name on `AuthService`, following the existing RPC naming grammar (verb-first, `IssueSessionTicket` precedent from TKT-207t).

**Explicit flag:** This is a recommendation, not a pinned value. Inferring it as fact would violate the "never invent a construction" rule (ADR-026:45). A formal pin + security review + user sign-off is required before this value is in force.

### Recommendation note — request/response field names

**Recommended value:** request fields `action` (the descriptor), `room_id`, `session_id` (the binding); response field `allow` (the verdict)

**Reasoning:** the concept-level shape (action descriptor + room/session binding, verdict only) is pinned in D3; the field names follow mechanically from the mint RPC's pinned three-field request (`tenant_id`, `room_id`, `peer_id` — TKT-207t) and its two-field response (`ticket`, `expires_at`) one-to-one.

**Explicit flag:** This is a recommendation, not a pinned value. Inferring it as fact would violate the "never invent a construction" rule (ADR-026:45). A formal pin + security review + user sign-off is required before this value is in force.

**D4 — Pins: opaque hygiene, verdict-only rendering, and the fail-open/fail-closed position.** Signal forwards the auth JWT to Core **opaquely** — never logged, never persisted, never parsed for any identity or authority. The UI renders the Core verdict only: **no optimistic flip** on Tier 2/3 actions — the failure mode is named in the brief's recording discussion: the UI claiming not-recording while recording continues. Signal enforces the verdict and broadcasts authoritative state; the client asserts nothing about a Tier 2/3 action's effect until Core's verdict returns. **Fail-open/fail-closed on Core-unreachable mid-session is left OPEN as a named decision** — neither fail-open nor fail-closed is silently designed around here; it is carried as Deferred row 1 for the reviewers to rule (with a hard default the implementer must hold until ruled: Tier 3 consent-affecting actions fail closed, because a consent decision that times out ambiguously cannot be recorded as consented; Tier 2 follows the same verdict until the reviewers rule otherwise). The pin the reviewers must settle: when Core is unreachable, does the action proceed, is it refused, or does it proceed with a post-hoc audit record — that is open, recorded as Deferred row 1, and must not be papered over.

## Alternatives rejected

| Alternative | Why rejected |
| --- | --- |
| Keep ADR-022b's absolute never-transits-signal form (no signal → Core hop at all) | Leaves Tier 2/3 actions with no authority: an admission-only, wave-1-forgeable ticket cannot authorize an effect that outlives the client, and "no hop" would silently make signal the authorizer of recording, eject, and end-for-all. The narrowest honest scope is the one D1 records. |
| One RPC per action (one method per Tier 2/3 action) | Re-creates the "contract surface for a two-case question" defect: each new action grows the contract, and Core's standing check would be copy-pasted per method. The action varies as a parameter (D3) so the contract is fixed at one RPC. |
| Signal verifies the auth JWT locally (a signal-side Core-JWT validation path) | Re-opens the rejected shape ADR-022b's Alternatives table already refuses (the `159f9f14` amendment, corrected 2026-10-22): it widens the F21 holder set {Core, P} → {Core, P, signal} for a pre-filter that is not an authority. Core remains the sole validator and sole authority. |
| M1 semantics for the mint hop too (admit the auth JWT on the mint hop via signal) | Re-opens the decided fork on its decided side: M1 was rejected under M2 because it puts a Core credential back on the media plane's transit path for no gain the gateway seam does not already provide (ADR-022b M1 paragraph, `ADR-022b:65`). The mint hop stays M2; only the action hop is new. |
| Per-connect or per-message Core calls for Tier 1 (local-only) actions | Couples signaling availability to Core liveness on the flakiest path — the rejected shape at ADR-022:147, upheld unchanged. Tier 1 needs no verdict; a per-action hop for a mic toggle is cost without authority. |
| Optimistic UI on Tier 2/3 (flip locally, reconcile on verdict) | The bounded failure is asymmetric and dangerous for Tier 3: the UI claiming not-recording while recording continues is the exact failure D4 names. Consent-affecting effects must not render before the verdict. |
| A Core roster / session-membership store to answer the action check | Rejected at ADR-022b's Alternatives table: Core owns no live-room participant store, and duplicating signal's room lifecycle contradicts ADR-022a D1. The check is a standing/per-action check on the principal, per D1. |

## Consequences

- **The mint posture is untouched.** M2's one route + one method via the gateway edge stands; no mint-path build is added, removed, or re-scoped by this ADR. ADR-022b's Deferred rows 1–16 stand as written except row 2, which D1 un-tombstones for the action hop only (its numbering disclosure travels with it).
- **Signal gains a client for exactly one direction.** The un-tombstoned build is signal → Core gRPC over the action RPC, consuming the tenth `AuthService` RPC. No new signal-side verification path, no new secret, no F21 widening.
- **The Tier 2/3 cost is per-action latency.** Every room-affecting and consent-affecting action pays one Core round-trip before signal enforces and broadcasts; Tier 1 is free. This is deliberately not cached or windowed here — a TTL-window cache of the verdict is the kind of deferral ADR-022b row 8 records as an option for its own surface; for this hop, the fail-open/fail-closed pin (Deferred row 1) is how latency failure is handled, not a cache.
- **Trust assumptions:** Core's verdict plus the validated principal is authoritative (the existing HS256 `ValidateClaims` shape); the JWT is carried opaquely and never read by signal; Tier 3 consent records live under ADR-026's authority.
- **Enforcement surfaces:** the proto contract (the tenth RPC), signal's client (the un-tombstoned row-2 build for the action hop), Core's standing/per-action check, and the UI's verdict-only rendering. Each Deferred row below names the build that carries it.
- **What becomes harder:** recording's consent claims now depend on Core liveness per start/stop — a Core outage mid-session is a consent-recording outage, not a silent pass, and Deferred row 1 is where that trade is decided rather than here.

## Deferred

| # | Item | Owner | Blocks | Revisit trigger |
| --- | --- | --- | --- | --- |
| 1 | **DECISION** — **Fail-open / fail-closed when Core is unreachable mid-session.** The implementer holds Tier 3 (and Tier 2 until ruled) fail-closed; the reviewers must record whether Core-unreachable means refuse, proceed, or proceed with a post-hoc audit record. This is the named open decision the brief requires: left open explicitly, not designed around. | security (decider) + backend-lead | The signal → Core action-hop build (row 2) — its failure branch cannot be written until this is ruled | This ADR's `reviewed` promotion — the reviewers rule on the open decision in the first review round |
| 2 | **BUILD** — **Signal → Core gRPC client for the action hop** (ADR-022b Deferred row 2, un-tombstoned for this hop only): the client, the call-construction that carries the bearer opaquely in metadata, and the verdict-enforcement + broadcast wiring on signal. | backend-dev (signal lane) | Row 3's verdict enforcement for Tier 2/3 actions | This ADR's `accepted` (then the build ticket) |
| 3 | **BUILD** — **Core `AuthService` action-validation surface** — the tenth RPC (D3): proto, Core handler, the standing/per-action check from the validated claims (mismatch → refuse, absent operand → refuse), and the verdict-only response. | backend-lead (backend-auth consulted on the surface's shape) | Row 2's client (the contract must land first) | This ADR's `accepted` (then the build ticket) |
| 4 | **BUILD** — **Tier enforcement on signal + verdict-only rendering on the client** — signal refuses to enforce and broadcast a Tier 2/3 action before the verdict returns; the web app never flips a Tier 2/3 affordance on the local attempt. | backend-dev (signal lane) + frontend-dev (client lane) | Production Tier 2/3 actions | This ADR's `accepted`; rows 2 and 3 landing |
| 5 | **BUILD** — **Tier 3 durable consent record** — the Core-side durable consent artefact for recording/transcript start/stop under ADR-026's authority, written with the verdict. | backend-dev (core lane, ADR-026 owner consulted) | Tier 3 actions in production | This ADR's `accepted` |
| 6 | **DECISION** — **Pin the recommended names** (`AuthorizeSessionAction`; the field names in the recommendation note) with a formal pin + security review + user sign-off. | security | Rows 3 and 2 (the proto shape) | Row 1's ruling or this ADR's `accepted`, whichever the reviewers direct |

## References

- [ADR-022b — Join-ticket mint authority](./ADR-022b-join-ticket-mint-authority.md) — the amended ADR: the M2 fork at `:61`, the credential-role paragraph at `:73`, Deferred row 2's tombstone at `:224`; body untouched, amended by reference
- [ADR-022 — WebRTC SFU + signaling](./ADR-022-webrtc-sfu-signaling.md) — the accepted parent: the per-connect rejection at `:147` ("Per-connect Core calls are rejected") and the auth block at `:142-151`, UPHELD by this amendment
- [ADR-022a — RTC control plane](./ADR-022a-rtc-control-plane.md) — D1 room-lifecycle ownership (live roster stays signal's); `Amends (by reference)` header precedent
- [ADR-026 — Recording key hierarchy](./ADR-026-recording-key-hierarchy.md) — Tier 3's durable consent record authority
- [TKT-207t — Core join-ticket mint surface](../tickets/TKT-207t-core-join-ticket-rpc.md) — the ninth RPC `IssueSessionTicket`, the mint RPC whose three-field request and two-field response the D3 shape mirrors
- [TKT-207v — Auth-provenance bounds](../tickets/TKT-207v-auth-provenance-bounds.md) — join-ticket TTL 600 s, skew 60 s
- [proto/csprng/auth/v1/auth.proto](../../proto/csprng/auth/v1/auth.proto) — `AuthService`, 8 current RPCs (`:45-119`)
- [apps/signal/build.rs](../../apps/signal/build.rs) — the protos signal compiles today (`:8-10`); no Core auth proto among them
- [apps/gateway/src/auth/backends.ts](../../apps/gateway/src/auth/backends.ts) — `metadataFor`'s opaque bearer forwarding (`:283-287`); `CoreAuthGrpcBackend` (`:488-503`)
- [apps/core/internal/server/journey_grpc.go](../../apps/core/internal/server/journey_grpc.go) — `journeyBearerFromMetadata` (`:253`): Core reads the forwarded bearer from metadata
- [apps/core/internal/server/auth_grpc.go](../../apps/core/internal/server/auth_grpc.go) — Core's existing Core-JWT validation (`:395`, `:406`, `:417`, `:649`, `:697`)

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades the ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`, with **`B−` as the floor**. Each reviewer grades **its own domain's half** and names that half; the overall grade is the **lowest** half grade.

Not yet graded — the review loop has not been dispatched (per the brief, the supervisor dispatches reviewers after the draft lands). `Status` stays `draft`.

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-04 | architect (author) | Draft cut submitted | Submitted to security and backend-lead per the tags. Asks the reviewers to decide: D1's scoping of the never-transits-signal rule to the MINT hop and the un-tombstoning of ADR-022b Deferred row 2 for the action hop; D2's three-tier split; the single parametric RPC (D3); and the open fail-open/fail-closed decision (Deferred row 1). `Status` stays `draft`; `accepted` is the user's decision alone. No review loop started. |

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-04 | **Draft cut: D1 scopes the M2 never-transits-signal rule to the MINT hop (the absolute `:61`/`:73` form narrowed; Deferred row 2 un-tombstoned for the action hop only); D2 the three-tier action split with the outlives-the-client rule; D3 one parametric `AuthService` RPC (action as parameter, verdict only); D4 opaque hygiene + verdict-only rendering + the fail-open/fail-closed decision left open as Deferred row 1 (Tier 3 fail-closed until ruled).** | The supervisor ruling of 2026-11-04 (verbatim intent, verified against the tree claim-by-claim, not adopted blindly): every claim re-measured — the 8 current RPCs vs the planned 9th `IssueSessionTicket` (TKT-207t) at `proto/csprng/auth/v1/auth.proto:45-119`, ADR-022:147's per-connect rejection at `docs/adr/ADR-022-webrtc-sfu-signaling.md:147`, signal's no-Core-proto build at `apps/signal/build.rs:8-10`, the 600 s TTL / 60 s skew from TKT-207v (Status `done`). The amendment sits in the 022 family (022, 022a, 022b → 022c) per the user correction, not a new top-level number. Unchanged invariants are stated explicitly because an unnamed invariant is a re-litigable one. | (a) Keep the absolute never-transits-signal form — rejected: leaves Tier 2/3 actions without an authority. (b) One RPC per action — rejected: contract growth per action. (c) Signal-side Core-JWT verification — rejected: F21 widening for a pre-filter. (d) M1-for-mint — rejected: re-opens the decided fork. (e) Optimistic UI — rejected: the not-recording-while-recording failure. |
