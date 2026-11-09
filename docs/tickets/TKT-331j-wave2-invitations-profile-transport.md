<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331j — Wave-2 invitations + provider profile transport

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, frontend
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

The wave-2 transport lands: the five `NOT_YET_SERVED` client calls in `apps/web/src/lib/provider-journey/api.ts` — invitations GET/POST ×3 (`getInviteContext`, `acceptInvite`, `declineInvite`) and provider-profile GET/PUT ×2 (`getProfile`, `saveProfile`) — are served end-to-end through the web proxy → gateway → Core existing handlers, and every `NOT_YET_SERVED` marker plus the proxy deferred-path entries for them are removed.

## Background / context

Verified at cut: `apps/web/src/lib/provider-journey/api.ts` carries exactly five `NOT_YET_SERVED` markers — `:191` (`getInviteContext`, GET `/invitations/<token>`), `:197` (`acceptInvite`, POST `/invitations/<token>/accept`, `body: {}`), `:207` (`declineInvite`, POST `/invitations/<token>/decline`), `:219` (`getProfile`, GET `/provider/profile`), `:225` (`saveProfile`, PUT `/provider/profile`) — the count-5 wave-2 deferral per TKT-293/TKT-293f/TKT-293i AC9. The web proxy (`apps/web/src/app/api/provider-journey/[...path]/route.ts`) answers deferred paths 404 `not_yet_served` without forwarding: `isDeferredPath` matches `/invitations/*`, `/providers/*`, and `/provider/profile`.

Landed handlers the transport wires through (verified at cut): Core tenant-journey `AcceptInvitation` RPC (`apps/core/internal/server/pending_admin_invite_grpc.go:244`) forwards the client-produced OPAQUE envelope to `authz.AcceptInvite` via the `AcceptInviteFn` seam, wired in production at `apps/core/internal/server/server.go:1406` (note: the brief's `:1339` is stale at HEAD — the wire is `:1406`); the gateway team-invite surface `POST/GET tenants/:slug/invitations` already exists (`apps/gateway/src/tenant-journey/tenant-journey.controller.ts:233,263`) but no token-scoped invitation route exists, so the gateway additions here are thin transport forwarders, not new Core semantics. Provider profile: the store landed via TKT-050b — `authz.ProviderProfile` (`apps/core/internal/authz/profile.go:15`), `ProfileStore` Get/Upsert, `BunProfileStore` (`profile_bun.go`), and the `profileStoreRouter` (`apps/core/internal/server/profile_wiring.go`) — but no Core profile RPC handler exists at HEAD, so the gateway→Core profile carrier is a new thin handler over the existing store, named in Implementation details, inventing no profile semantics. Parent: [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md).

## Scope

- In scope:
  - Remove all five `NOT_YET_SERVED` markers in `api.ts` (`:191,197,207,219,225`) once each call is served; the client request/response shapes stay byte-identical to the landed interfaces (`InviteContext { tenant_name, role }`, `{ accepted }`, `{ declined }`, `ProviderProfile`).
  - Proxy: remove `/invitations/*` and `/provider/profile` from `isDeferredPath` so they forward; the `/providers/*` entry stays (evidence path already bypasses via `EVIDENCE_PATH`; no other `/providers/*` route is this ticket's).
  - Gateway: token-scoped invitation routes (GET context, POST accept, POST decline) as thin forwarders to the landed Core handlers; provider-profile GET/PUT routes as thin forwarders to the new Core profile carrier over the TKT-050b store.
  - Request shapes pinned vs the landed handlers (see Implementation details): the gateway adapts the client shape to the Core RPC shape and back; no handler's semantics change.
- Out of scope / non-goals:
  - OPAQUE ceremony layering under `acceptInvite` + the gateway redemption route consuming `provider_redemption_tokens` — TKT-331i owns those; this ticket removes the marker on `acceptInvite` but never changes its body shape.
  - Core `authz.AcceptInvite` / `AcceptInvitation` handler semantics, invitation minting, and the profile store itself — landed; consumed unchanged.
  - `/auth/provider-invite-accept` page UI and URL posture — landed by TKT-331f, untouched.
  - Any new Core RPC for invitations — the `AcceptInvitation` RPC exists; this ticket adds gateway transport only (plus the named thin profile carrier).

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| Core `AcceptInvitation` RPC (`pending_admin_invite_grpc.go:244`, wired `server.go:1406`) | Gateway forwarder: client shape → RPC shape (`token`, `email`, `record`) → client shape | Auth/Core lane owns the RPC + `authz.AcceptInvite`; this ticket never changes handler semantics |
| Gateway `tenants/:slug/invitations` POST/GET (`tenant-journey.controller.ts:233,263`) | Nothing — read as the existing team-invite precedent for validation/error-envelope patterns | Tenant-journey lane owns those routes; no edit here |
| Profile store (TKT-050b: `authz/profile.go`, `profile_bun.go`, `profile_wiring.go`) | New thin Core carrier calling store Get/Upsert + gateway forwarders + proxy path | TKT-050b owns the store; this ticket adds no profile fields and no store semantics |
| `acceptInvite` in `api.ts` | Removing its `NOT_YET_SERVED` marker | TKT-331i owns its body shape (OPAQUE record); marker-removal and body-shape land independently |
| Proxy `isDeferredPath` | `/invitations/*` + `/provider/profile` removals | TKT-331i owns the redemption route path removal; `/providers/*` stays |

## Implementation details

- **Client shapes (committed, unchanged):** `getInviteContext(token)` → GET `/invitations/<token>` → `InviteContext { tenant_name: string; role: string }`; `acceptInvite(token)` → POST `/invitations/<token>/accept` → `{ accepted: boolean }`; `declineInvite(token)` → POST `/invitations/<token>/decline` → `{ declined: boolean }`; `getProfile()` → GET `/provider/profile` → `ProviderProfile`; `saveProfile(profile)` → PUT `/provider/profile` with the full `ProviderProfile` body → `ProviderProfile`. The only client-side edit is marker removal (and TKT-331i's body-shape edit on `acceptInvite`, which this ticket does not make).
- **Gateway invitation forwarders (committed):** three thin routes matching the client paths exactly. Context GET forwards to Core without a token-table read (invite context serves the org name + role for the token the page presents). Accept POST adapts `{ record }` → `AcceptInvitationRequest { token, email, record }` (the RPC's landed request shape: token + normalized email + OPAQUE record, `pending_admin_invite_grpc.go:244-266`) and maps the RPC's `{ accepted }` straight back; RPC denial collapses to the landed generic shape (the handler already collapses denial to `InvalidArgument`, `pending_admin_invite_grpc_test.go:168`). Decline POST forwards analogously and maps `{ declined }`.
- **Gateway profile forwarders + Core carrier (committed):** GET `/provider/profile` → Core carrier → `ProfileStore.Get(ctx, tenantID, providerID)`; PUT `/provider/profile` → Core carrier → `ProfileStore.Upsert(ctx, tenantID, profile)` with the body pinned field-for-field to `authz.ProviderProfile` (`apps/core/internal/authz/profile.go:15`: display name, service types, and the remaining landed fields — no field added, none dropped). The carrier is a NEW thin handler (named at landing: providerjourney profile carrier over the existing `profileStoreRouter`); it invents no profile semantics because the store and its Bun implementation are landed.
- **Proxy (committed):** `isDeferredPath` loses the `/invitations/` prefix branch and the `/provider/profile` equality branch; the `/providers/` branch and the `EVIDENCE_PATH` bypass stay. All five paths then forward with the existing success-unwrap + error-envelope pass-through.
- **Boundary restated:** request shapes are pinned against the landed handlers above; wherever a handler already exists (invitations) this ticket adds only the forwarder, and wherever only a store exists (profile) it adds only the named thin carrier over that store. The marker count after landing is zero in `api.ts`.

## Plan

1. Gateway invitation forwarders (context/accept/decline) pinned to the `AcceptInvitation` RPC shape; gateway jest specs for shape adaptation + denial collapse.
2. Gateway profile forwarders + thin Core carrier over the TKT-050b store; specs pinning the `ProviderProfile` field set.
3. Proxy deferred-path removals + all five `NOT_YET_SERVED` marker removals; proxy jest specs asserting forward-not-404 for each of the five paths.
4. QA gate (owner: testing + QA agents + team lead): scoped per runtime — Go: `go test ./apps/core/internal/server/ -run 'TestAcceptInvitation' -coverprofile=coverage.out` + `go tool cover -func=coverage.out` + `go vet ./apps/core/internal/server/ ./apps/core/internal/providerjourney/`; TS: `npx tsc --noEmit` (apps/web + apps/gateway) + `npx jest src/lib/provider-journey src/app/api/provider-journey` (apps/web) + `npx jest src/provider-journey src/tenant-journey` (apps/gateway) + `npx eslint apps/web/src/lib/provider-journey/ apps/web/src/app/api/provider-journey/ apps/gateway/src/provider-journey/`; then **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Cut as TKT-331j, lettered child of parent TKT-331 (next free letter after 331i) | `ls docs/tickets` at cut shows 331h as the highest lettered child and this cut files two children (331i + 331j); lettered children share numeric 331 by design (uniqueness gate excludes them) and wave-2 transport is the remaining unbuilt hop in the family | Top-level TKT-NNN — rejected: loses family sequencing and the parent's composed close bar. Merging into TKT-331i — rejected: one ticket = one lane, one close bar; wave-2 invitations/profile is a distinct lane from redemption transport |
| 2026-11-09 | Gateway additions are thin forwarders; profile gets a new thin Core carrier over the TKT-050b store | Verified at cut: the `AcceptInvitation` RPC + `authz.AcceptInvite` wire exist (`pending_admin_invite_grpc.go:244`, `server.go:1406`) so invitations need only transport; for profile only the store exists (`profile_bun.go`, `profile_wiring.go`) with no RPC handler, so the carrier is new but names the landed store and adds no profile semantics — the alternative (a new Core invitation RPC) would duplicate the landed one, and leaving profile without a carrier would leave `getProfile`/`saveProfile` unservable | New Core invitation RPC — rejected: duplicates the landed `AcceptInvitation`. Profile via a different store — rejected: TKT-050b's store is the landed one; a second store forks the profile truth |
| 2026-11-09 | Brief's `server.go:1339` anchor corrected to `:1406` | `grep` at cut: `AcceptInviteFn` production wire is `server.go:1406` (`RegisterTenantJourneyServiceServer`); the `:1339` line at HEAD is inside an unrelated test-setup block. The ticket cites the verified wire, never the stale anchor | Citing `:1339` verbatim — rejected: a wrong anchor sends the implementer to the wrong code and fails the "verify handlers exist" bar |
| 2026-11-09 | Priority P3, Type feature, Tags backend/frontend, Status draft | README bands: P3 = enabling work on an accepted decision, nothing currently broken; matches the whole TKT-331 family (parent + 331a–331h all P3). Draft because this cut is unreviewed — promotion runs the pre-flight loop, never this commit | P1 — rejected: no live-path defect. Open — rejected: draft blocks dispatch until the promotion loop accepts |

## Acceptance criteria

- [ ] AC1 — All five markers gone: `grep -c 'NOT_YET_SERVED' apps/web/src/lib/provider-journey/api.ts` → exit 0 with output `0`.
- [ ] AC2 — Proxy defers none of the five paths: `grep -n 'isDeferredPath' -A 8 apps/web/src/app/api/provider-journey/\[...path\]/route.ts` → exit 0 and the printed body contains no `/invitations/` branch and no `/provider/profile` branch (the `/providers/` branch and `EVIDENCE_PATH` remain).
- [ ] AC3 — Proxy forwards invitations + profile: `npx jest 'src/app/api/provider-journey/[...path]/route.spec.ts' -t 'forwards wave-2 paths'` (run from `apps/web`) → exit 0 with exactly 1 PASS line; the test asserts each of the five paths is forwarded upstream, not answered 404.
- [ ] AC4 — Gateway invitation accept adaptation: `npx jest src/provider-journey/provider-invitation.controller.spec.ts -t 'accept'` (run from `apps/gateway`) → exit 0 with exactly 1 PASS line; the test asserts `{ record }` adapts to the `AcceptInvitationRequest` shape and denial collapses to the generic shape.
- [ ] AC5 — Gateway profile field pin: `npx jest src/provider-journey/provider-profile.controller.spec.ts` (run from `apps/gateway`) → exit 0 with all tests PASS; specs assert GET/PUT forward the `ProviderProfile` field set unchanged (no field added, none dropped).
- [ ] AC6 — Core accept handler still green: `go test ./apps/core/internal/server/ -run 'TestAcceptInvitation' -count=1 -v` (run from `apps/core`) → exit 0 with exactly 3 PASS lines (delegates-and-returns, rejects-empty-record, denial-collapses).
- [ ] AC7 — Client shapes unchanged: `grep -n 'Promise<InviteContext>\|Promise<{ accepted\|Promise<{ declined\|Promise<ProviderProfile>' apps/web/src/lib/provider-journey/api.ts` → exit 0 with ≥4 matches.
- [ ] AC8 — Static gates: `go vet ./apps/core/internal/server/ ./apps/core/internal/providerjourney/` run from the repo root → exit 0; `npx tsc --noEmit` (apps/web) → exit 0; `npx tsc --noEmit` (apps/gateway) → exit 0.

## Verification

```
AC1  grep -c 'NOT_YET_SERVED' api.ts  → exit 0, output 0
AC2  grep isDeferredPath body route.ts  → exit 0, no /invitations/ or /provider/profile branch
AC3  jest route.spec.ts -t 'forwards wave-2 paths' (apps/web)  → exit 0, exactly 1 PASS line
AC4  jest provider-invitation.controller.spec.ts -t 'accept' (apps/gateway)  → exit 0, exactly 1 PASS line
AC5  jest provider-profile.controller.spec.ts (apps/gateway)  → exit 0, all PASS
AC6  go test ./internal/server/ -run 'TestAcceptInvitation' (apps/core)  → exit 0, exactly 3 PASS lines
AC7  grep client return shapes api.ts  → exit 0, ≥4 matches
AC8  go vet ./apps/core/internal/server/ ./apps/core/internal/providerjourney/ → exit 0; npx tsc --noEmit (apps/web, apps/gateway) → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331j-wave2-invitations-profile-transport.md` + parent map row + index row | draft; doc-integrity gate run before commit (see session log); commit SHA recorded at close |

## Risks / open questions

- **Token-scoped context vs team-invite list.** The gateway already lists team invitations per slug (`tenants/:slug/invitations`); the new token-scoped context GET is a different surface (bearer-token context for the link page) and must not be conflated with the authenticated team list — no auth model changes here.
- **Profile carrier is new code.** It is the one non-forwarder in this ticket; its review bar is that it adds no field and no semantics beyond store Get/Upsert — AC5 pins the field set, and the lead review grades the carrier's thinness.
- **Overlap with TKT-331i on `acceptInvite`.** This ticket removes the marker; TKT-331i owns the body shape. Neither close blocks the other (template rule 3); whichever lands second rebases its hunk.
- **`/providers/*` deferred entry stays.** Only `/invitations/*` and `/provider/profile` leave `isDeferredPath`; any other `/providers/*` path remains not-yet-served and is a separate ticket's scope.

## Files touched (TKT-331j)

| File | Change | Commit |
| --- | ------ | ------ |
| `docs/tickets/TKT-331j-wave2-invitations-profile-transport.md` | New draft ticket (this file) | pending (draft cut commit) |
| `docs/tickets/README.md` | Index row mirrored (draft, P3) | pending (draft cut commit) |
| `docs/tickets/TKT-331-adr040-unauthenticated-provider-intake-parent.md` | Subticket map gains the 331j row | pending (draft cut commit) |
| `docs/sessions/2026-11-09.md` | Cut section appended | pending (draft cut commit) |
| `apps/web/src/lib/provider-journey/api.ts` | Remove 5 NOT_YET_SERVED markers (planned — AC1/AC7) | pending |
| `apps/web/src/app/api/provider-journey/[...path]/route.ts` | Drop invitations/profile from `isDeferredPath` (planned — AC2) | pending |
| `apps/web/src/app/api/provider-journey/[...path]/route.spec.ts` | Forward-not-404 assertions (planned — AC3) | pending |
| `apps/gateway/src/provider-journey/provider-invitation.controller.ts` | Token-scoped invitation forwarders (planned) | pending |
| `apps/gateway/src/provider-journey/provider-invitation.controller.spec.ts` | Shape-adaptation specs (planned — AC4) | pending |
| `apps/gateway/src/provider-journey/provider-profile.controller.ts` | Profile GET/PUT forwarders (planned) | pending |
| `apps/gateway/src/provider-journey/provider-profile.controller.spec.ts` | Field-pin specs (planned — AC5) | pending |
| `apps/core/internal/providerjourney/profile_carrier.go` | NEW thin carrier over TKT-050b store (planned) | pending |
| `apps/core/internal/providerjourney/profile_carrier_test.go` | Carrier tests (planned) | pending |
