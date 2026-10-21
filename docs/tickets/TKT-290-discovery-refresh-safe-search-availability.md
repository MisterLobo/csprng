<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-290 — Discovery: refresh-safe provider search + bookable availability on the provider card

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend, backend
- **Status:** draft
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** author/cutter supervisor; implementer(s) (pending); testing (pending); QA (pending); closer (pending)
- **Created:** 2026-10-21
- **Linked sessions:** `docs/sessions/2026-10-21.md`
- **Build:** children — [TKT-290a](TKT-290a-web-discovery-refresh-safe-transport.md) (web transport), [TKT-290b](TKT-290b-ranked-row-name-and-bookable-slots.md) (backend contract), [TKT-290c](TKT-290c-web-provider-card-availability-render.md) (web card render)

## Goal

When this ticket is done, the provider search on the landing page works for a logged-in user **after a hard page refresh** (no 401), and every provider card it renders carries the provider's **bookable availability slots** for the search window — the name, the state (available / unavailable / unknown), the slot count, and the bookable slot instants — instead of the bare name the card shows today.

## Background / context

Two user-reported symptoms on the landing page's "Search providers" button (`apps/web/src/app/page-pipeline-demo.tsx:259`):

1. **"logs in, searches — ok; refreshes the page, searches again — 401."**
2. **"logs in, searches — ok; non-empty result but no info about bookable availability slots."**

### Symptom 1 — the 401 after a refresh (root cause, verified)

The page builds its `Authorization` header from the TKT-070 **in-memory** token cache:

- [`apps/web/src/app/page-pipeline-demo.tsx:78-81`](../../apps/web/src/app/page-pipeline-demo.tsx#L78) — `discoveryHeaders()` reads `getCachedToken()`.
- [`apps/web/src/lib/token-store.ts:11`](../../apps/web/src/lib/token-store.ts#L11) — `let cachedToken: string | null = null;` — a module-level variable. Its own header comment states the design: the cache "survives page navigation but not hard refreshes".
- The gateway fails closed when the bearer carries no `tenant_id` claim: [`apps/gateway/src/discovery/backends.ts:233-244`](../../apps/gateway/src/discovery/backends.ts#L233) `tenantFor()` → `readCallerTenantId` → `undefined` → `HttpException(…, HttpStatus.UNAUTHORIZED)`.

So after a hard refresh the module re-evaluates, `cachedToken` is `null`, the request goes out **header-less**, and the gateway answers 401. The durable `csprng_auth_token` HttpOnly cookie **does** survive the refresh — but it is invisible to JS by construction ([`apps/web/src/app/api/auth/session/route.ts:14-16`](../../apps/web/src/app/api/auth/session/route.ts#L14)), so the browser cannot recover the bearer from it.

The dashboard already solved this shape: [TKT-115](TKT-115-dashboard-refresh-session.md) landed `GET /api/auth/session`, which reads the cookie **server-side** and returns session state **without ever echoing the token** ([`apps/web/src/app/api/auth/session/route.ts:90-102`](../../apps/web/src/app/api/auth/session/route.ts#L90)). Its decision log explicitly **rejected** making the token JS-readable ("undoes TKT-112's HttpOnly property"). The discovery page never received that treatment, and `GET /api/auth/session` cannot help it: it deliberately returns no token, and the discovery call needs a *bearer*, not a boolean.

### Symptom 2 — no bookable availability on the card (root cause, verified)

The card shape the web renders and the shape the gateway sends do not match:

- The web reads `entry.availability` and falls back to the literal `'Availability unknown'`: [`apps/web/src/app/page-pipeline-demo.tsx:104-120`](../../apps/web/src/app/page-pipeline-demo.tsx#L104).
- The gateway's `ProviderCard` carries only `{name, provider_id, score}` — **no availability field at all**: [`apps/gateway/src/discovery/dto.ts:77-85`](../../apps/gateway/src/discovery/dto.ts#L77), built by [`toProviderCard`](../../apps/gateway/src/discovery/dto.ts#L277).

So the field the web reads is **never sent**, and every card renders `'Availability unknown'`.

Two deeper facts decide the fix:

- **The slots are computed and thrown away.** Stage 5 calls `availability.GenerateSlots(...)` per candidate and keeps only the surviving candidate list — the generated slots are discarded: [`apps/core/internal/schedule/engine.go:106-114`](../../apps/core/internal/schedule/engine.go#L106). `schedule.FilterResult` carries `{Candidates, Degraded, Notice}` and no slots: [`apps/core/internal/schedule/engine.go:35-46`](../../apps/core/internal/schedule/engine.go#L35).
- **The card renders no card at all today.** Core never populates `RankedCandidate.display_name`: [`apps/core/internal/server/pipeline_wiring.go:482-489`](../../apps/core/internal/server/pipeline_wiring.go#L482) sets only `ProviderId`, `FinalScore`, `SemanticScore`, `Rank`. The gateway maps `name: candidate.displayName` ([`dto.ts:279`](../../apps/gateway/src/discovery/dto.ts#L279)), so `name` is `''`, and the web **drops** the card on an empty name ([`page-pipeline-demo.tsx:108-109`](../../apps/web/src/app/page-pipeline-demo.tsx#L108)). The ranked path therefore yields zero cards and the page falls through to the direct-supply stub — which returns `{providers: []}` ([`apps/gateway/src/discovery/discovery.controller.ts:122-125`](../../apps/gateway/src/discovery/discovery.controller.ts#L122)) — and renders the empty state. The display name **does** exist at Stage 4 ([`apps/core/internal/server/semantic_retrieval_grpc.go:256-259`](../../apps/core/internal/server/semantic_retrieval_grpc.go#L256)) and dies at the transport-mapping seam.

Consequence: **an availability-only fix would be invisible.** The display-name gap must land in the same slice.

### Why the slots ride the ranked row (the transport ruling)

The gateway reaches core over **gRPC only**. The **committed** gateway contains **no** non-spec `fetch(` call at all, and core is reached only through `CORE_GRPC_URL` / `SEARCH_GRPC_URL` ([`apps/gateway/src/discovery/backends.ts:138`](../../apps/gateway/src/discovery/backends.ts#L138)); there is no gateway→core HTTP client and no core HTTP base-URL env var. Core's HTTP (Fiber) availability surface exists ([`apps/core/internal/server/availability_handler.go:14-35`](../../apps/core/internal/server/availability_handler.go#L14)) but the gateway has no route to it.

So the options are: carry the already-computed slots on the gRPC ranked row, or build a **new** gateway→core HTTP transport (new client, new base URL, new bearer story) to re-derive data core already had in memory. The ruling and the rejected alternatives are in the Decision log.

## Scope

### In scope

- **The refresh-safe transport (child [TKT-290a](TKT-290a-web-discovery-refresh-safe-transport.md)).** A Next.js route handler on the web origin that reads the `csprng_auth_token` HttpOnly cookie **server-side**, attaches `Authorization: Bearer <cookie>` and forwards to the gateway. The browser never holds the JWT; the HttpOnly property is preserved; the existing in-memory cache is no longer on the discovery path.
- **The ranked-row contract (child [TKT-290b](TKT-290b-ranked-row-name-and-bookable-slots.md)).** The proto `RankedCandidate` carries the provider's display name (already a proto field, never populated) and its bookable slots; core populates them at the transport-mapping seam; the gateway's `ProviderCard` carries the availability object.
- **The card render (child [TKT-290c](TKT-290c-web-provider-card-availability-render.md)).** The web card renders the name and the availability state with the pinned copy.

### Out of scope / non-goals

- **Making the Core JWT readable by JS** (localStorage, a non-HttpOnly cookie, echoing the token from `GET /api/auth/session`). Rejected by [TKT-115](TKT-115-dashboard-refresh-session.md)'s decision log and by the HttpOnly property itself.
- **The Stage-5 survival predicate.** Stage 5 admits a provider when it has **any** slot in the window, including a booked one ([`apps/core/internal/schedule/engine.go:112`](../../apps/core/internal/schedule/engine.go#L112)), so a provider with zero *bookable* slots can appear. Changing that predicate changes which providers appear — a product/ranking decision. This slice **reports** the case (`state: "unavailable"`) and does not change the predicate. Named follow-up in Risks.
- **The relative "Next available: Today" label** from the [TKT-044](../../docs/design/onboarding/client-discovery.html) mockup. "Today" must be computed against the **server-composed** window start (`[today 00:00:00Z, +7d)`, [`apps/gateway/src/discovery/dto.ts:229-234`](../../apps/gateway/src/discovery/dto.ts#L229)), not the browser clock — a browser in UTC+8 at 08:00 local is on the previous UTC day. The window is not on the wire, so the relative label cannot be rendered correctly without a separate wire change. Named follow-up in Risks.
- **The direct-supply stub.** `GET /v1/discovery/providers` stays the documented DEV-ONLY stub returning `{providers: []}` ([`discovery.controller.ts:111-125`](../../apps/gateway/src/discovery/discovery.controller.ts#L111)). It shares the card type, which the extended type satisfies vacuously.
- **The standalone `FilterByAvailability` RPC.** It keeps its current contract and does not carry slots; nothing in the gateway calls it.
- **The `providers` table's `display_name` provenance, the AI service, and any migration.** No schema change, no new dependency, no change under `apps/ai/`.

## Implementation details

### The card contract (fixed here; the children implement it)

**The proto** — [`proto/csprng/search/v1/search.proto`](../../proto/csprng/search/v1/search.proto), a new `TimeSlot` message and a new `AvailabilityState` enum, placed immediately before `RankedCandidate` (which begins at line 304):

```proto
// TimeSlot is one bookable availability slot, as a UTC instant range.
//
// Consumer view: a slot carries its instants and NOTHING else. No hold
// id, no block name, no override reason, no booking status — the same
// key allowlist core's consumer availability path enforces. A booked
// slot is never emitted: it would expose another consumer's booking.
message TimeSlot {
  // Slot start, RFC 3339, UTC ("2026-10-21T09:00:00Z").
  //
  // The wire format is time.RFC3339Nano over the UTC instant: a slot
  // whose instants carry no sub-second part renders exactly as
  // "2026-10-21T09:00:00Z", and one that does is never truncated. This
  // is the same format core's HTTP consumer availability path emits
  // (query.go:1068-1069), so the two surfaces cannot drift.
  string start_utc = 1;

  // Slot end, RFC 3339, UTC. Half-open [start_utc, end_utc).
  string end_utc = 2;
}

// AvailabilityState is the per-row bookable-availability state of one
// ranked provider.
//
// The values are NOT interchangeable. UNAVAILABLE is a verified negative
// ("no bookable slot in the window"); UNKNOWN is an absence of evidence
// ("availability could not be read"). Conflating them is the defect this
// contract exists to close.
enum AvailabilityState {
  // Unset. Consumers MUST treat this as UNKNOWN — never as AVAILABLE and
  // never as UNAVAILABLE.
  AVAILABILITY_STATE_UNSPECIFIED = 0;

  // At least one bookable slot exists inside the search window.
  AVAILABILITY_STATE_AVAILABLE = 1;

  // Availability WAS read and there is NO bookable slot in the window.
  AVAILABILITY_STATE_UNAVAILABLE = 2;

  // Availability could NOT be read (Stage 5 degraded). No slot was
  // verified for this row or any other.
  AVAILABILITY_STATE_UNKNOWN = 3;
}
```

**`RankedCandidate` gains three fields** — 6, 7, 8 (1–5 are taken). `display_name` (field 2) is **not** added; it already exists and is simply never populated:

```proto
  // Bookable slots inside the search window, earliest first, bookable
  // only. At most 5 entries (the producer caps; the cap is a wire bound,
  // not a claim that no further slot exists). Empty when the row has no
  // bookable slot, or when availability could not be read —
  // `availability_state` disambiguates those two.
  repeated TimeSlot slots = 6;

  // The row's bookable-availability state.
  AvailabilityState availability_state = 7;

  // Total number of bookable slots in the window, BEFORE the cap.
  // Equal to slots.size() when that count is <= 5.
  int32 slot_count = 8;
```

**Core** — three files:

- [`apps/core/internal/availability/ports.go`](../../apps/core/internal/availability/ports.go): a new `BookableSlot` struct (`Start`, `End` — **no** `HoldID`, `Name`, `Reason`, `Status`, `IsBlocking`) and a `ShapeBookableSlots(slots []Slot) []BookableSlot` projector that **drops** non-bookable slots. The consumer key allowlist then has exactly one owner, in the module that already owns it ([`query.go:1091-1098`](../../apps/core/internal/availability/query.go#L1091)), so the pipeline cannot drift from the HTTP consumer path.
- [`apps/core/internal/schedule/engine.go`](../../apps/core/internal/schedule/engine.go): `FilterResult` gains `Slots map[string][]availability.BookableSlot` (provider id → the bookable slots Stage 5 verified). `Engine.Filter` populates it **after** `GenerateSlots` succeeds, alongside the existing `len(slots) > 0` append — the survival predicate is **unchanged**. The degraded path returns **before** any `GenerateSlots` call, so `Slots` stays nil there: no slot was verified for anyone.
- **The map key is the same provider-id string the ranked row carries.** The key is the candidate's `ProviderId` verbatim — the canonical lowercase UUID string Stage 4 emits (`row.ProviderID.String()`, [`semantic_retrieval_grpc.go:256`](../../apps/core/internal/server/semantic_retrieval_grpc.go#L256)) — and it is the **same string domain** as `ranking.RankedCandidate.ProviderID`, because both come from that one Stage-4 value. The join at the seam is therefore a plain string lookup on an identical domain. The implementer must not re-format, re-case, or re-parse the key on either side: a mismatch here is a **silent empty-slot list**, not an error.
- [`apps/core/internal/server/pipeline_wiring.go`](../../apps/core/internal/server/pipeline_wiring.go): a new `const MaxSlotsPerCard = 5` (a **wire** bound, not a semantic claim), and `buildSearchResponse` joins the two facts onto each ranked row: the **display name** from `result.Retrieval.GetCandidates()` (Stage 4's output is the name's owner and is a superset of the survivors, so a miss cannot happen) and the **slots** from `result.Availability.Slots`. **The name is matched on the SAME provider-id key as the slot map** — the candidate's `ProviderId` string, verbatim — so both joins are plain string lookups on one domain, and neither is a second place for a key mismatch to hide. `ranking.RankedCandidate` ([`apps/core/internal/ranking/ranking.go:76-93`](../../apps/core/internal/ranking/ranking.go#L76)) is **unchanged** — `ranking` stays free of any dependency on the `availability` domain, and the join happens at the seam that already composes two stages' outputs.

**The state table** — fixed in core, in the one function that owns the degraded mapping:

| condition | `availability_state` | `slots` | `slot_count` |
| --- | --- | --- | --- |
| `result.Availability == nil` | `UNKNOWN` | `[]` | `0` |
| `result.Availability.Degraded == true` | `UNKNOWN` | `[]` | `0` |
| not degraded, ≥ 1 bookable slot | `AVAILABLE` | first 5, earliest first | total bookable |
| not degraded, 0 bookable slots | `UNAVAILABLE` | `[]` | `0` |

**The gateway** — [`apps/gateway/src/discovery/dto.ts`](../../apps/gateway/src/discovery/dto.ts): `ProviderCard` gains an `availability` object of shape `{state, slot_count, slots[]}` where `state` is `'available' | 'unavailable' | 'unknown'` and each slot is `{start_utc, end_utc}`. The **TypeScript declarations are fixed here**, so the implementer writes no naming decision:

```ts
/** One bookable slot on a provider card. Instants only — never a hold
 *  id, a block name, a reason, or a booking status. */
export interface ProviderSlot {
  readonly start_utc: string;
  readonly end_utc: string;
}

/** The card's bookable-availability state. */
export type ProviderAvailabilityState = 'available' | 'unavailable' | 'unknown';

/** Bookable availability for one provider, inside the search window. */
export interface ProviderAvailability {
  /** 'available' = at least one bookable slot; 'unavailable' = read and
   *  none; 'unknown' = could not be read. 'unavailable' and 'unknown'
   *  are different facts and must never share a rendering. */
  readonly state: ProviderAvailabilityState;
  /** Total bookable slots in the window, before the wire cap. */
  readonly slot_count: number;
  /** The bookable slots, earliest first, at most 5. */
  readonly slots: readonly ProviderSlot[];
}
```

`ProviderCard` gains `readonly availability: ProviderAvailability`. `toProviderCard` stays a **1:1 pure per-row mapper** with an unchanged signature, so [`discovery.controller.ts:108`](../../apps/gateway/src/discovery/discovery.controller.ts#L108) (`out.ranked.map(toProviderCard)`) is **unchanged**. The mapping: `AVAILABILITY_STATE_AVAILABLE` → `'available'`; `AVAILABILITY_STATE_UNAVAILABLE` → `'unavailable'`; **everything else, including `AVAILABILITY_STATE_UNSPECIFIED`, → `'unknown'`** — fail-safe, so a core that omits the field can never produce a false `'available'`.

The generated TS names, which the implementer must confirm from the regenerated file rather than transcribe from here: ts-proto turns `availability_state` into `availabilityState`, `slot_count` into `slotCount`, `start_utc` into `startUtc`, `end_utc` into `endUtc`, and emits `export enum AvailabilityState { AVAILABILITY_STATE_UNSPECIFIED = 0, ... }`.

**The JSON the browser receives** (the fixture both layer specs assert against):

```json
{
  "providers": [
    {
      "name": "Maya Rodriguez",
      "provider_id": "0199b0a2-3c4d-7e5f-8a9b-0c1d2e3f4a5b",
      "score": 0.91,
      "availability": {
        "state": "available",
        "slot_count": 3,
        "slots": [
          { "start_utc": "2026-10-21T09:00:00Z", "end_utc": "2026-10-21T10:00:00Z" },
          { "start_utc": "2026-10-22T11:00:00Z", "end_utc": "2026-10-22T12:00:00Z" },
          { "start_utc": "2026-10-24T15:00:00Z", "end_utc": "2026-10-24T16:00:00Z" }
        ]
      }
    }
  ]
}
```

Zero bookable slots (read, none free) → `"availability": {"state": "unavailable", "slot_count": 0, "slots": []}`. Availability unread (Stage 5 degraded) → `"availability": {"state": "unknown", "slot_count": 0, "slots": []}`. Capped (40 bookable slots) → `slots` holds 5 entries and `slot_count` is 40; the card never claims "these are all the slots".

### The web transport contract (fixed here; child 290a implements it)

- The page calls the **web origin** at the relative paths `/api/discovery/ranked` (POST) and `/api/discovery/providers` (GET). The gateway origin is no longer resolved by the browser for these calls.
- Two Next.js route handlers under `apps/web/src/app/api/discovery/`: `ranked/route.ts` (POST) and `providers/route.ts` (GET). Each reads the `csprng_auth_token` cookie **server-side**, attaches `Authorization: Bearer <cookie value>`, and forwards to `${gatewayBase()}/api/v1/discovery/...` where `gatewayBase()` reads `NEXT_PUBLIC_GATEWAY_URL` — the same env var and the same server-side read the existing session route uses ([`apps/web/src/app/api/auth/session/route.ts:116`](../../apps/web/src/app/api/auth/session/route.ts#L116)).
- The cookie value is **never** echoed to the browser, never logged, and never placed in the response body.
- A missing cookie → the route answers **401** with the **gateway's** generic error envelope shape, `{code, message}` — the same shape the gateway's own `ErrorEnvelope` uses ([`apps/gateway/src/discovery/dto.ts:50-55`](../../apps/gateway/src/discovery/dto.ts#L50)), so the browser sees one error shape for one failure regardless of which layer produced it. The body is `{code: 'unauthenticated', message: 'Session expired or invalid. Please sign in again.'}`. It does **not** carry the session route's own `authenticated: false` field — that is a different endpoint's response shape, and the web proxy is not the session endpoint.
- `SameSite=Lax` on the cookie is what keeps this safe: a cross-site POST does not carry a Lax cookie, so the proxy is not a CSRF surface. The cookie's attributes are **not** changed by this ticket.
- The page keeps `getCachedToken` available for the other surfaces that use it ([`apps/web/src/lib/auth/api.ts:333`](../../apps/web/src/lib/auth/api.ts#L333), [`apps/web/src/components/NavMenu.tsx:45`](../../apps/web/src/components/NavMenu.tsx#L45), the dashboard); it is simply **off the discovery path**.

### The card copy (pinned here so no implementer decides it)

| state | rendered line |
| --- | --- |
| `available` | `Next available: ` + the **absolute** date-time of `slots[0].start_utc`, rendered with `Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })` in the browser's locale and timezone |
| `unavailable` | `No open slots in the search window` |
| `unknown` | `Availability unknown` — the existing string, unchanged ([`page-pipeline-demo.tsx:116`](../../apps/web/src/app/page-pipeline-demo.tsx#L116)), now used **only** for the genuinely-unknown case |

The `unavailable` line is window-agnostic on purpose: the card carries no window.

## Prerequisites

**The scratch Postgres venue at port 15432 — and nothing else.** The core `internal/server` package's suite contains two tests that **fail, never skip**, when `CSPRNG_RLS_TEST_DATABASE_URL` is unset (`deny_path_telemetry_test.go:67`), so AC4's go clause needs the sanctioned venue:

- **What** — the dedicated scratch venue at `localhost:15432`, role `csprngtest_app`, database `csprngtest` (`NOSUPERUSER` + `NOBYPASSRLS`).
- **How to reach it** — `CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable'`, exactly as `docs/house-rules.md` → "Test database venues" records. The venue is disposable by design (a pod-scoped `emptyDir`); recreating the pod is the reset button.
- **Who provisions it** — the infrastructure lane owns the venue; **this ticket does not provision it and does not create a role, a database, or a port of its own.**
- **Stop line** — if `pg_isready -h localhost -p 15432` does not answer, the lane **records the missing path and stops**; it never improvises access, never points the suite at the durable cluster on 5432 (a superuser there makes an RLS assertion vacuous), and never invents a private venue.

No running service, no cluster, no port-forward is needed. The repo's hard rule 5 forbids an agent from starting services without an explicit instruction, so the composed proof is a **contract-level** one (the three layers' own suites plus a cross-layer key-name agreement check), not a live-venue browser walk.

## Plan

1. **Child [TKT-290a](TKT-290a-web-discovery-refresh-safe-transport.md) lands** — the web transport. It is independent of the backend contract and fixes the 401 on its own.
2. **Child [TKT-290b](TKT-290b-ranked-row-name-and-bookable-slots.md) lands** — the proto, the core Go, and the gateway DTO. It owns the regenerated gateway TS proto, so no other lane regenerates it.
3. **Child [TKT-290c](TKT-290c-web-provider-card-availability-render.md) lands** — the card render. It codes against the JSON contract fixed above and touches the card component that 290a extracted, plus that component's spec and the page spec's card fixtures.
4. **Parent-owned composed proof** — the three layers' suites green together, plus the cross-layer field-name agreement check (AC4, AC5).
5. QA gate (owner: testing + QA agents): run the ticket's **scoped** suite with coverage — `CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable' go test ./apps/core/internal/server/... ./apps/core/internal/schedule/... ./apps/core/internal/availability/... -count=1 -coverprofile=coverage.out` then `go tool cover -func=coverage.out` — and static analysis (`go vet ./apps/core/...`); grade the ticket's implementation-detail quality on the A+…F scale (B− floor); record results in `## Audit`. **The Go forms are scoped and run from the repo root**: `go test ./...` does not resolve there (`pattern ./...: directory prefix . does not contain modules listed in go.work`), and the corpus-wide run is red for reasons outside this family, so the corpus-wide `go test ./...` is a **recorded baseline, not a gate** (the `TKT-106t` / `TKT-106y` precedent: a scoped green, not a corpus-wide green).
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Child map

| Child | Scope | Owner | Status | Landing commit SHA |
| --- | --- | --- | --- | --- |
| [TKT-290a](TKT-290a-web-discovery-refresh-safe-transport.md) | The web transport — the server-side bearer proxy and the card component extraction | frontend-dev | draft | (pending) |
| [TKT-290b](TKT-290b-ranked-row-name-and-bookable-slots.md) | The backend contract — the proto, the core Go, the gateway DTO | backend-dev | draft | (pending) |
| [TKT-290c](TKT-290c-web-provider-card-availability-render.md) | The card render — the availability parser and the three-state rendering | frontend-dev | draft | (pending) |

**Sequencing.** 290a and 290b are independent and may run in parallel. 290c needs 290a's component to exist and 290b's contract to render, so it starts after both.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-21 | **Cut as a `bugfix` at P1, decomposed into three children (290a web transport, 290b backend contract, 290c card render).** | Two committed defects are live: the discovery call returns the wrong status (401) for a caller that exists today, and the card drops the field the caller reads (`availability`) — both are the README's P1 shape ("committed code returning the wrong status / dropping a field … for a caller that exists today") with no security, data-integrity, or money consequence. The work spans three apps and three lenses (web transport, Go+proto, TS DTO, web render), so the README's decomposition rule requires one ticket per lane and one close bar each; the parent keeps the goal, the contract, and the composed proof. | **P0** (rejected: P0 is "data is exposed, destroyed, or moved incorrectly right now, with no mitigating control standing between it and a real party". Nothing is exposed — the 401 is a fail-closed denial, the card gap drops a field rather than leaking one, and a mitigating control exists: the session cookie is intact and a re-login restores the flow. The symptom is a live-path correctness defect, which is P1's own wording); **one ticket** (rejected: it would put the web transport, the proto/core/Go change, the gateway DTO, and the web render in one close bar, which is exactly the multi-lane coupling the README's decomposition rule forbids); **P2** (rejected: P2 is "data-integrity risk in landed code" — no data is at risk; this is a wrong-answer defect). |
| 2026-10-21 | **The bookable slots ride the gRPC ranked row (the pipeline-authoritative route), not a gateway→core availability lookup.** | The slots are already computed at Stage 5 ([`engine.go:106`](../../apps/core/internal/schedule/engine.go#L106)) and discarded; the only question is where they are *stored*. Carrying them on the row adds **no** transport, **no** extra I/O, and **no** second source of truth — the card shows exactly the slots that admitted the provider, inside the window the gateway composed. The gateway reaches core over gRPC only, so the alternative would first require inventing a gateway→core HTTP client, a base-URL env var, and a bearer story. | **Gateway-side lookup of core's `GET /api/v1/availability/slots`** (rejected: the gateway has no HTTP client to core — its only outbound `fetch` calls are to the OpenBao vault agent — so this needs a new transport, a new base URL, and a new authz story; and it is an N+1 of up to `DEFAULT_TOP_N`=10 extra calls inside a 5 s gateway deadline; and it re-derives the window in a different unit — core's HTTP surface takes calendar dates, not the composed UTC instant window — so the card could show slots that are not the slots that justified the match); **a new core batch endpoint** (rejected: every objection above, plus a new public core HTTP contract to design, version, and authorize, for data that already exists in-process); **web → core HTTP directly** (rejected: it adds a second backend origin against the gateway-is-the-only-origin rule stated at [`page-pipeline-demo.tsx:31-36`](../../apps/web/src/app/page-pipeline-demo.tsx#L31), plus an N+1 from the browser); **slots on the proto `Candidate`** (rejected: it widens the Stage-4 carrier and the standalone `FilterByAvailability` request contract for a stage whose public RPC keeps its current shape). |
| 2026-10-21 | **The display-name gap is in scope, not a follow-up.** | Core never populates `RankedCandidate.display_name` ([`pipeline_wiring.go:488-495`](../../apps/core/internal/server/pipeline_wiring.go#L488)), so the gateway sends `name: ''` and the web **drops** the card ([`page-pipeline-demo.tsx:108-109`](../../apps/web/src/app/page-pipeline-demo.tsx#L108)). The availability fix would therefore be invisible — the page would still show the empty state. The name already exists at Stage 4 and is one join away at the seam that already composes two stages' outputs, so it is cheap and it is the difference between "cards with availability" and "no cards at all". | **A follow-up ticket** (rejected: the slot work would land with no observable effect, and the parent ACs could not be met); **threading the name through `ranking.Candidate` → `ranking.RankedCandidate`** (rejected: it adds a presentation field to a scoring module and widens `ranking`'s surface for a fact Stage 4 already produced; the transport-mapping seam is the right place for the join). |
| 2026-10-21 | **The card renders an ABSOLUTE date-time, not the mockup's relative "Next available: Today".** | "Today" must be computed against the **server-composed** window start (`[today 00:00:00Z, +7d)`, [`dto.ts:229-234`](../../apps/gateway/src/discovery/dto.ts#L229)), not the browser clock: a browser in UTC+8 at 08:00 local is on the previous UTC day and would render the wrong "Today". The window is not on the wire, so the relative label cannot be rendered correctly without a separate wire change (echoing `TimeWindow` on `SearchResponse`), which needs the orchestrator's parsed window and a new export of the module-private `composeTimeWindow` — a bigger change than the defect it serves. An absolute instant needs no window and has no clock-skew bug. | **Relative labels now** (rejected: wrong against the server's day boundary, as above); **echo the window on `SearchResponse` and compute "Today" against it** (rejected as out of scope — it needs a proto change to the response, the orchestrator's window plumbed onto `pipeline.Result`, and a new export of `composeTimeWindow`, i.e. three more contracts for a cosmetic label; named as a follow-up in Risks). |
| 2026-10-21 | **The refresh fix is a server-side proxy, not a token handed back to the browser.** | The browser cannot read the HttpOnly cookie, so the only way for the page to send a bearer after a refresh without weakening the cookie is for a server-side handler to attach it. [TKT-115](TKT-115-dashboard-refresh-session.md) already established this pattern and already **rejected** the alternatives ("making the token JS-readable e.g. localStorage/cookie echo (rejected: undoes TKT-112's HttpOnly property)"). `GET /api/auth/session` cannot serve the need because it deliberately returns no token, and the discovery endpoint needs a bearer rather than a boolean. | **Rehydrate the in-memory cache from a new endpoint that returns the token** (rejected: it undoes the HttpOnly property, by TKT-115's own recorded reasoning); **store the token in `sessionStorage`/`localStorage`** (rejected: same, and it widens the XSS exposure); **make the root page a protected route so the proxy guard re-validates** (rejected: the guard only authenticates the page; the discovery call still needs its own bearer, and the landing page is deliberately public); **have the gateway accept the cookie directly** (rejected: the gateway is a separate origin and CORS-with-credentials would make the cookie a cross-origin credential — a larger, riskier change than a same-origin proxy). |
| 2026-10-21 | **No ADR gates this ticket; the transport ruling is recorded here, and an ADR is named as a follow-up.** | The decision this ticket makes is an **additive** proto field plus a join at an **existing** transport-mapping seam: no new transport, no new endpoint, no new dependency, no module-boundary change (`ranking` stays clean), no change to a trust boundary, no custody model, no service topology. The template's Decision log is where a decision with its reasoning belongs, and the repo's ADR gate is for decisions of that weight (compare [TKT-289](TKT-289-asymmetric-jwt-signing-transit.md), whose ADR is about JWT **signing custody** — a trust boundary, a different kind of thing). The ticket also records the rejected alternatives with reasons above, so the reasoning is not lost. | **Cut an ADR and gate the implementation on its `accepted` status** (rejected: `accepted` is user-only ([AGENTS.md](../../AGENTS.md)), so gating a live P1 defect fix on a user round-trip stalls the fix for a decision that adds no transport and no boundary; the architect's recommendation to cut one is recorded as a follow-up in Risks for the user to take or decline). |
| 2026-10-21 | **The card component is extracted into its own file in child 290a, so 290c never touches `page-pipeline-demo.tsx`.** | 290a changes the page's fetch targets and 290c changes the card's rendering. If both owned `page-pipeline-demo.tsx`, two lanes would edit the same lines in a shared tree — an irreconcilable-interleave hazard. The extraction is behavior-preserving and matches the repo's own shape (the discovery surface already has `apps/web/src/app/discovery/components/degraded-notice.tsx`). It also gives the card contract a named, independently testable unit. | **Both children own `page-pipeline-demo.tsx`** (rejected: concurrent edits to the same file in one shared tree — the interleave the concurrency protocol exists to prevent); **merge 290a and 290c into one web child** (rejected: it would make the P1 auth fix wait on the proto/core/gateway work, inverting the priority order). |
| 2026-10-21 | **The previous row is REFINED, not replaced: 290c never touches `page-pipeline-demo.tsx` — the COMPONENT — but it DOES touch `page-pipeline-demo.spec.tsx`, because the page spec's card fixtures carry `availability` as a STRING and the new parser treats a non-object as malformed.** | The promotion review's technical lane proved the defect with the file's own bytes: `apps/web/src/app/page-pipeline-demo.spec.tsx:86,87,91,92` hold `{ name: 'Maya Rodriguez', availability: 'Next available: Today' }` and lines 214, 215 and 237 assert those strings are rendered. Under 290c's fail-safe parse a string `availability` is malformed, so the card would render `Availability unknown` and those three assertions would fail — with the file owned by neither child. The row above is therefore true for the `.tsx` and false for the `.spec.tsx`. **The two lanes are SEQUENTIAL** (290c starts only after 290a has landed), so the two edits to the spec file are not a concurrent interleave. | **Leaving the spec file unowned** (rejected: it makes 290c's close bar unmeetable inside its own scope and re-creates the interleave the extraction was meant to remove); **making 290a's extraction rewrite the card fixtures** (rejected: 290a's extraction is behavior-preserving by contract, and converting the fixtures there would put the new card contract into a slice that does not own it); **making the parser accept a string `availability`** (rejected: it would preserve a shape the wire no longer produces, and the string's meaning — a pre-rendered label — is exactly the presentation concern 290c owns). |
| 2026-10-21 | **The ADR follow-up is now NAMED IN `## Risks`, with an owner, a decision and a link** — the row above said "recorded as a follow-up in Risks" while Risks named no ADR, which is a droppable queue. | The promotion review's lifecycle lane checked the claim against the file and found the only occurrence of the string "ADR" in the whole ticket was inside the decision row that made the claim. A queued item with no owner and no enforcement point is exactly the droppable-queue defect the promotion procedure names. The Risks section now carries the bullet, and the **architect** owns cutting it if the user wants the decision recorded canonically. | **Deleting the ADR question entirely** (rejected: the architect raised it, and dropping a raised question without recording why is how a decision quietly goes unrecorded); **cutting the ADR now** (rejected: `accepted` is user-only, so gating a live P1 defect fix on a user round-trip stalls the fix for a decision that adds no transport and no boundary — the reasoning stands, and the ADR question is now visible rather than implicit). |
| 2026-10-21 | **The parent's AC bars are re-anchored after the promotion review's pass 1: AC1 to AC3 read each CHILD's own `Status: done` and that child's row in the child map; AC4 is scoped to the family's own suites and carries the sanctioned venue DSN; AC5 pins the EXACT key names on both sides.** | The pass-1 technical lane measured AC1 to AC3 as **green at cut time with all three children `draft`** — the old bars grepped the parent's own prose for the string `TKT-290b`, which the parent mentions seven times — and measured AC5's gateway clause as green on two DOC-COMMENT hits (`availability.GenerateSlots` in a prose block), with no `availability` field on the card at all. A bar that is green before any work is not a close bar. The new bars are all red at cut and can only go green on the real thing: `grep -c 'Status:\*\* done'` on the child file, a 40-hex SHA on that child's child-map row, the exact literals `availability: ProviderAvailability`, `slot_count` and `start_utc` (all measured at **0 hits** in both files today), and the family's own `--testPathPatterns` suites rather than two whole projects. | **Keeping the old bars** (rejected: they are green before the work, so they measure nothing); **naming a pre-existing-red baseline and keeping whole-project runs** (rejected: the family must not be gated on suites it cannot produce — the gateway's `auth.controller.spec.ts` and the web's `booking.spec.tsx` are red at HEAD for reasons outside this family, and a close bar a slice cannot meet is not a close bar); **a shared JSON fixture consumed by both layer specs** (rejected for now: it would put a fixture file in two apps' import graphs for a check the exact-key greps already make, and it would create a second place for the contract to live). |
| 2026-10-21 | **The gateway's TypeScript TYPE NAMES are now fixed in this ticket's `## Implementation details` — `ProviderSlot`, `ProviderAvailabilityState` and `ProviderAvailability` — and the earlier row's `pipeline_wiring.go:488-495` citation stands as written (the committed-tree range is `482-489`).** | The promotion review's pass-2 technical lane found that the parent's AC5 and 290b's AC6 pinned the literals `availability: ProviderAvailability` and `ProviderAvailabilityState`, while the **contract** fixed only the JSON shape — so an implementer who followed 290b's instruction to read the contract would have named the interface `Availability` or `CardAvailability`, satisfied every contract clause, and still failed both ACs. That is the promotion procedure's class-1 detail defect: a detail the ticket does not fix is free to drift from the ACs that grade it. The type declarations are now in the contract, verbatim. Separately, the line range for `buildSearchResponse`'s ranked-row block is **`482-489` in the committed tree**; the working tree shows it 7 lines lower because a foreign lane's uncommitted hunk in that file shifts it, so the committed range is the durable one. **The earlier decision row is not rewritten** — decision logs are append-only — and this row supersedes its citation. | **Relaxing AC5 and 290b's AC6 to a regex that accepts any identifier** (rejected: the type names are a naming decision an implementer should not have to make, and a loose regex would have let the two layers drift apart in the very way the AC exists to catch); **rewriting the earlier decision row's citation** (rejected: decision logs are append-only — the correction goes in a new dated row). |
| 2026-10-21 | **The display name is matched on the SAME provider-id key as the slot map, and the parent's `## Implementation details` now says so — recorded here because the rule was added to the contract without a row.** | The promotion review's pass-5 lanes both flagged it: the contract fixes the name's SOURCE (`result.Retrieval.GetCandidates()`) and pins the provider-id string domain for the SLOT map, but never said in words that the **name** is matched on the same key. That is a material join rule whose failure mode is a **silent empty-name list** — the card would render with a blank name and be dropped by the web's name guard, with no error anywhere. The parent ticket's `## Implementation details` now states it, and this row records the ruling and its reasoning (decision logs are append-only, so the contract text was extended and the reasoning is added here rather than folded into an earlier row). | **Leaving the key implicit** (rejected: it is a one-line inference from the adjacent pin, but a silent-failure inference is exactly the kind that gets implemented differently by two lanes); **threading the name through `ranking`** (rejected: the same reasoning as the slot map — `ranking` must stay free of the availability domain, and the name is a presentation concern). |

## Acceptance criteria

- [ ] **AC1** — Child [TKT-290a](TKT-290a-web-discovery-refresh-safe-transport.md) is closed, and its landing commit SHA is recorded in this ticket's child map.
  - Bar: `grep -c 'Status:\*\* done' docs/tickets/TKT-290a-web-discovery-refresh-safe-transport.md` = 1 AND `grep -E '^\| \[TKT-290a\]' docs/tickets/TKT-290-discovery-refresh-safe-search-availability.md | grep -cE '[0-9a-f]{40}'` = 1.
- [ ] **AC2** — Child [TKT-290b](TKT-290b-ranked-row-name-and-bookable-slots.md) is closed, and its landing commit SHA is recorded in this ticket's child map.
  - Bar: `grep -c 'Status:\*\* done' docs/tickets/TKT-290b-ranked-row-name-and-bookable-slots.md` = 1 AND `grep -E '^\| \[TKT-290b\]' docs/tickets/TKT-290-discovery-refresh-safe-search-availability.md | grep -cE '[0-9a-f]{40}'` = 1.
- [ ] **AC3** — Child [TKT-290c](TKT-290c-web-provider-card-availability-render.md) is closed, and its landing commit SHA is recorded in this ticket's child map.
  - Bar: `grep -c 'Status:\*\* done' docs/tickets/TKT-290c-web-provider-card-availability-render.md` = 1 AND `grep -E '^\| \[TKT-290c\]' docs/tickets/TKT-290-discovery-refresh-safe-search-availability.md | grep -cE '[0-9a-f]{40}'` = 1.
- [ ] **AC4** — The three layers' own suites are green together, on the committed tree.
  - Bar: `npx nx run gateway:test -- --testPathPatterns=discovery --silent && npx nx run @csprng/web:test -- --testPathPatterns=page-pipeline-demo --silent && npx nx run @csprng/web:test -- --testPathPatterns=provider-card --silent && npx nx run @csprng/web:test -- --testPathPatterns=api/discovery --silent && CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable' go test ./apps/core/internal/server/... ./apps/core/internal/schedule/... ./apps/core/internal/availability/... -count=1` → exit 0.
- [ ] **AC5** — The three layers agree on the **exact** availability key names — core emits them on the proto row, the gateway maps them onto the card, and the web reads them.
  - Bar: `grep -c 'AvailabilityState' apps/core/internal/grpc/pb/csprng/search/v1/search.pb.go` ≥ 1 AND `grep -c 'availability: ProviderAvailability' apps/gateway/src/discovery/dto.ts` = 1 AND `grep -c 'slot_count' apps/gateway/src/discovery/dto.ts` ≥ 1 AND `grep -c 'start_utc' apps/gateway/src/discovery/dto.ts` ≥ 1 AND `grep -c 'slot_count' apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1 AND `grep -c 'start_utc' apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1.
- [ ] **AC6** — The corpus gates are green on the committed tree.
  - Bar: `node scripts/gate-doc-integrity.mjs && node scripts/gate-ticket-uniqueness.mjs && node scripts/gate-ticket-scope-clarity.mjs && node scripts/gate-session-stamp-order.mjs && node scripts/gate-session-stamp-future.mjs` → all exit 0.
- [ ] **AC7** — This ticket's `Status` is `done`, with the children's commit SHAs and the QA + doc-integrity rows cited in `## Audit`.
  - Bar: `grep -c 'Status:\*\* done' docs/tickets/TKT-290-discovery-refresh-safe-search-availability.md` = 1.

## Verification

- **Symptom 1 reproduced at the source, not in the browser.** The 401 is a property of the code path, and the code path is pinned by file and line: `getCachedToken()` reads a module-level `let` ([`token-store.ts:11`](../../apps/web/src/lib/token-store.ts#L11)) that a hard refresh resets, and the gateway answers 401 on a bearer with no `tenant_id` ([`backends.ts:233-244`](../../apps/gateway/src/discovery/backends.ts#L233)). Child 290a's own spec proves the fixed path: the browser sends **no** `Authorization` header, and the route handler attaches `Bearer <cookie>` server-side.
- **Symptom 2 reproduced at the source.** The gateway's `ProviderCard` has no `availability` field ([`dto.ts:77-85`](../../apps/gateway/src/discovery/dto.ts#L77)); the web reads `entry.availability` and falls back to `'Availability unknown'` ([`page-pipeline-demo.tsx:110-117`](../../apps/web/src/app/page-pipeline-demo.tsx#L110)). Child 290b's gateway spec proves the mapping; child 290c's component spec proves the three rendered lines.
- **The card-is-dropped defect proved from the source.** `buildSearchResponse` never sets `DisplayName` ([`pipeline_wiring.go:482-489`](../../apps/core/internal/server/pipeline_wiring.go#L482)); the web drops a card with an empty name ([`page-pipeline-demo.tsx:108-109`](../../apps/web/src/app/page-pipeline-demo.tsx#L108)). Child 290b's core test asserts a non-empty name on the ranked row.
- **Composed proof.** AC4 runs the three layers' own suites together; AC5 pins the cross-layer key-name agreement on the **exact** literals (`availability: ProviderAvailability`, `slot_count`, `start_utc`), each of which measured **0 hits** in both files at the promotion review.
- **The bars were executed before they were written.** Every command form in this ticket's ACs was run against the tree on 2026-10-21: `npx nx run @csprng/web:test -- --testPathPatterns=page-pipeline-demo --silent` → exit 0, `1 suite / 8 tests passed`; `npx nx run gateway:test -- --testPathPatterns=discovery --silent` → exit 0, `1 suite / 25 tests passed`; `go test ./apps/core/internal/schedule/... -count=1` → exit 0; `CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable' go test ./apps/core/internal/server/... -count=1` → exit 0, `ok github.com/csprng/core/internal/server 14.809s`; `pg_isready -h localhost -p 15432` → `accepting connections`. The two remaining forms in AC4 were executed at the promotion review and are **red for the right reason** — the files they select do not exist yet: `npx nx run @csprng/web:test -- --testPathPatterns=provider-card --silent` → `No tests found, exiting with code 1` (`Pattern: provider-card - 0 matches`), and `npx nx run @csprng/web:test -- --testPathPatterns=api/discovery --silent` → exit 1 (`Pattern: api/discovery - 0 matches`). Both exit **1**, so both bars are fail-closed.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-21 | supervisor (cutter) | Cut commit: `199ef5970ab65391319d78263dd82667092d82f5` | TKT-290 + three children cut; the four index rows landed in the same commit; five corpus gates green for this slice (uniqueness/scope-clarity/stamp-order/stamp-future PASS; doc-integrity REGRESSION=0 after the one blank-line split in TKT-290b's decision-log table was removed) |
| (pending) | testing | QA gate: `CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable' go test ./apps/core/internal/server/... ./apps/core/internal/schedule/... ./apps/core/internal/availability/... -count=1 -coverprofile=coverage.out` + `npx nx run gateway:test -- --testPathPatterns=discovery --silent` + `npx nx run @csprng/web:test -- --testPathPatterns='page-pipeline-demo|provider-card|api/discovery' --coverage` | (pending) |
| (pending) | QA | Static gate: `go vet ./...` + impl-detail grade (A+…F, B− floor) | (pending) |
| (pending) | devops-qa | **Doc-integrity gate (FINAL gate, read-only):** `node scripts/gate-doc-integrity.mjs` | (pending) |
| (pending) | team lead | Close verdict + commits | (pending — ACs x/y ticked, Status → done) |

## Risks / open questions

- **The ADR follow-up is named here, with an owner.** The architect's recommendation was to cut an ADR recording the "slots ride the ranked row" ruling. This ticket declines to gate on it (see the Decision log) and records the ruling in the Decision log instead. The ADR question is **open and owned**: an ADR under `docs/adr/` that records the ranked-row slot contract and the rejected gateway-to-core HTTP lookup would be cut as its own ticket by the **architect**, if the user wants the decision recorded canonically. Until then the Decision log below is the record. No lane is expected to cut it as part of this family.
- **The Stage-5 predicate admits providers with no bookable availability.** Stage 5's survival test is `len(slots) > 0` over **all** slots, including booked ones ([`engine.go:112`](../../apps/core/internal/schedule/engine.go#L112)), so a provider whose every in-window slot is taken still appears in the results with `state: "unavailable"`. This slice **reports** that fact and does not change the predicate. Follow-up (owner: product + backend-lead; needs a product ruling): should Stage 5 require at least one **bookable** slot? Changing it changes which providers appear.
- **The relative "Next available: Today" label stays out.** It needs the search window on the wire to be computed against the server's day boundary rather than the browser's. Follow-up (owner: backend-lead + frontend-lead): echo `TimeWindow` on `SearchResponse` and export the module-private `composeTimeWindow`.
- **The display-name join is a behaviour change.** Cards that have never rendered before will start rendering. It is the intent of this ticket, but it is a visible change and the parent's ACs are what prove it.
- **The Stage-5 degraded path reports `unknown`, not `unavailable`.** `Engine.Filter` returns before any `GenerateSlots` call when the schedule store is unavailable ([`engine.go:89-99`](../../apps/core/internal/schedule/engine.go#L89)), so no slot was verified for anyone — "unknown" is the honest state and the search-level `degraded` / `notice` still ride alongside on the response.
- **A REPO-STATE DEPENDENCY gates this family's close, and it belongs to another lane.** `docs/tickets/TKT-291-tenant-slug-resolution.md` was committed **without its index row**, so the canonical doc-integrity gate reports **2 REGRESSION-class findings** (L2/C4 "no row in `docs/tickets/README.md`", L2/C6 "orphaned"). Those findings are **entirely TKT-291's** — `grep -c 'TKT-290' <gate output>` is **0**, so this family contributes no finding of any class — **but this ticket's AC6 runs that gate**, so the family's close is gated on that row existing. **Owner: project-manager** (the index owner) together with the TKT-291 lane. **Unblock: add TKT-291's index row**; the gate returns to exit 0. This ticket does **not** edit TKT-291's file or its index row — that is the other lane's slice.
- **Pre-existing committed reds, measured at the promotion review, are NOT this family's.** The pass-1 technical lane ran both whole projects and found five suites red at HEAD for reasons outside this family: the gateway's `apps/gateway/src/auth/auth.controller.spec.ts` (3 failures — "proxy transparency", traced to commit `188aeb7d`), and the web's `apps/web/src/app/booking/booking.spec.tsx` (3 failures — `toBeInTheDocument` with no `jest-dom` setup), `apps/web/src/lib/auth/search-pipeline/hf-intent-parser.spec.ts` (2), `apps/web/src/lib/crk/login-unwrap-wiring.spec.ts` (1), and `apps/web/src/lib/rtc/interim.spec.ts` (1). Every one of those files is clean in the working tree, so they are committed-tree reds owned by other lanes. **AC4 is therefore scoped to the family's own `--testPathPatterns` suites** — a close bar a slice cannot meet is not a close bar. The reds are recorded here so a future reader does not mistake them for a regression this family caused.
- **A shared tree is in use.** `git status` at cut time showed 289 modified paths belonging to other lanes. Every child stages by explicit pathspec; no blanket add, no stash, no restore.
- **The proto regeneration is a single-owner hazard.** 290b owns the regenerated `apps/gateway/src/proto/**`; 290c and 290a must NOT run `npm run proto:generate`. If the regenerated file lacks the new fields, that is an interleave — escalate, do not regenerate.

## Files touched (TKT-290)

- `docs/tickets/TKT-290-discovery-refresh-safe-search-availability.md` — this ticket (`199ef597`; this edit)
- `docs/tickets/TKT-290a-web-discovery-refresh-safe-transport.md` — child: the web transport (`199ef597`)
- `docs/tickets/TKT-290b-ranked-row-name-and-bookable-slots.md` — child: the backend contract (`199ef597`)
- `docs/tickets/TKT-290c-web-provider-card-availability-render.md` — child: the card render (`199ef597`)
- `docs/tickets/README.md` — index rows for TKT-290 and its three children (`199ef597`)
- `docs/sessions/2026-10-21.md` — the cut session section (`199ef597`)
