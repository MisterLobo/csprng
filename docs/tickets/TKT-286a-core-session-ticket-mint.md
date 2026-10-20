<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-286a — Core `IssueSessionTicket` RPC + gateway join-ticket route

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-dev (implementer; parent TKT-286)
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-10-20
- **Linked sessions:** `docs/sessions/2026-10-20.md`
- **Parent:** [TKT-286](TKT-286-join-ticket-issuance.md)

## Goal

Core offers an authenticated gRPC method that mints a Core-signed, `(tenant, room, peer)`-bound, single-use, short-TTL HS256 join ticket, and the gateway serves it at `POST /api/v1/sessions/:roomId/join-ticket` for any logged-in caller, so the web client has a real issuance path to consume ([ADR-022](../adr/ADR-022-webrtc-sfu-signaling.md) "authorize at mint" posture).

## Background / context

Parent diagnosis: [TKT-286](TKT-286-join-ticket-issuance.md) Background §1. No Core/gateway endpoint mints join tickets at HEAD (`rg 'JoinTicket|IssueTicket|join_ticket' apps/core apps/gateway` → zero); the web pages are paste-only; the only minters are signal-dev-only. This child supplies the issuance half for the [TKT-207g](TKT-207g-integration-loop-close.md) mint gap in Core's and the gateway's own halves.

## Scope

- In scope:
  - Proto: `IssueSessionTicket` added to `csprng.auth.v1.AuthService` (`proto/csprng/auth/v1/auth.proto`), go + ts codegen per the TKT-058 per-runtime pattern.
  - Core: mint implementation `apps/core/internal/authz/room_ticket.go`; handler on the existing auth gRPC server; service/config wiring to read `CSPRNG_ROOM_TICKET_SECRET`.
  - Gateway: new `sessions` module (controller + service + `backends.ts` Core dial) serving `POST /api/v1/sessions/:roomId/join-ticket` behind the existing core-JWT auth path.
  - Hermetic tests pinning the ticket shape, identity sourcing, secret-omission fail-closed behavior, and the gateway route contract.
- Out of scope / non-goals:
  - Signal-side changes (286c), web client wiring (286b), manifest exposure (286d) — boundary pinned in the parent.
  - Any change to the Core JWT mint/validate surfaces (`mint.go`, `auth_grpc.go` validate paths) beyond adding the new method.
  - TURN credential minting (`IssueSessionTicket` returns ONLY the join ticket; the TURN credential stays the signal layer's [TKT-207c](TKT-207c-signal-socketio.md) AC9 work at room join).
  - Deny-list propagation (Core↔Signal revocation push) — out of this family entirely.
- Boundary statements:
  - Consumes the landed `AuthService` gRPC surface + handler registry (`apps/core/internal/server/auth_grpc.go`) — this child ADDS a method to the existing service file/proto contract, owning its new method's handler, mint function and tests; it does not modify existing methods.
  - Consumes the gateway's grpc module + `backends.ts` thin-client + `mapError` pattern (TKT-059/TKT-081 landed interfaces) and the core-JWT auth middleware — owns the new sessions module only.
  - The wire contract of the ticket (claims, kid, TTL) is pinned by the parent's Implementation details — this child implements, never re-derives.

## Implementation details

- **Proto (pinned):**
  ```proto
  rpc IssueSessionTicket(IssueSessionTicketRequest) returns (IssueSessionTicketResponse);
  message IssueSessionTicketRequest { string room_id = 1; }
  message IssueSessionTicketResponse { string ticket = 1; int32 ttl_seconds = 2; }
  ```
  Regenerate go (module `apps/core`) and ts stubs (gateway) in the same commit as the proto.
- **Ticket shape (pinned by parent):** header `{"alg":"HS256","typ":"JWT","kid":"room-ticket-v1"}` (JSON with those three members, key order irrelevant to the validator); claims `{sub, aud, tenant, jti, iat, exp}`; `aud` = `room_id`, `sub` = caller's JWT subject, `tenant` = caller's JWT tenant claim, `jti` = fresh UUID (crypto/rand) per call — never derived from time alone; `exp − iat` = TTL seconds. Default TTL 3600; TTL is config-driven (`CSPRNG_ROOM_TICKET_TTL_SECS` with default 3600) so ops can shorten without code change. Signing: `HMAC-SHA256` over `header_b64.payload_b64` with the raw secret bytes (base64url, no padding — same encoding as `mint.go`/`auth.rs:395-411` use).
- **Identity sourcing (pinned):** `sub`/`tenant` strictly from the validated Core JWT claims the gRPC interceptor/middleware already exposes; the request carries ONLY `room_id`. A request that also carries identity fields is not honored — no extra fields are added to `IssueSessionTicketRequest` at all (proto shape enforces it).
- **Fail-closed behavior (pinned):** secret unset → generic `UNAVAILABLE` denial "session ticket unavailable" (server misconfiguration class, TKT-104's empty-slug precedent), warn log naming the missing env once; empty `room_id` → generic `INVALID_ARGUMENT` "invalid request"; the two denials stay distinct shape categories (misconfig vs client error) with no internal detail leaked.
- **Gateway route (pinned):** `POST /api/v1/sessions/:roomId/join-ticket`; request body empty; auth = existing core-JWT guard (bearer); forwards `room_id` from the path, identity from the validated token; response `{"ticket": string, "room_id": string, "ttl_seconds": number}`; errors by existing `mapError` translation (identity absence → 401; Core down → 502/503 generic family; no new codes, no message rewriting beyond the existing cause-chain parsing).
- **Key material:** `CSPRNG_ROOM_TICKET_SECRET` read via the Core config loader; never logged, never echoed in responses or errors; the gateway never touches the secret (Core signs, gateway proxies).

## Plan

1. Proto + codegen (go/ts) — one commit-slice with the mint function skeleton.
2. Core: `room_ticket.go` mint + handler + fail-closed seams; hermetic tests (AC1–AC3 bars).
3. Gateway: sessions module + route + dial + jest specs (AC4 bar).
4. Per-child scoped suite + coverage + `go vet` (testing/QA), evidence to `## Audit`.
5. QA gate: `go test ./... -coverprofile=coverage.out` for touched packages, `go vet ./...`, gateway `tsc --noEmit` + eslint + jest.
6. Lead close-out: verify ACs, record SHAs, flip Status in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-20 | Home `IssueSessionTicket` on the existing `csprng.auth.v1.AuthService` rather than a new proto package | MintBootstrapCredential precedent (TKT-080): credential minting already lives on AuthService and its handler registry is wired; a new pkg/ service adds module codegen + wiring for one RPC. | New `csprng.session.v1` package (rejected: new package, new registration, new gateway dial for one method; revisit when session services multiply) |
| 2026-10-20 | `jti` = fresh crypto/rand UUID per mint, not time-derived | The dev `/mint`'s `dev-{unix-seconds}` collision (two mints in one second share a jti → second ticket refused as replay) is exactly the failure class a clock-derived id produces; single-use semantics require uniqueness independent of time. | Seconds-since-epoch id (rejected: collision under same-second mints, the live defect) |
| 2026-10-20 | Secret unset = UNAVAILABLE misconfig denial, not silent fallback to any other key | An issuer that signs with a fallback key the validator does not hold produces tickets that are guaranteed "unauthorized" downstream — the exact reported symptom; failing closed with a warn is louder and safer (TKT-104 precedent). | Fallback to CSPRNG_SIGNAL_HMAC_SECRET (rejected: two credentials sharing one key collapses purpose separation for zero benefit) |

## Acceptance criteria

- [ ] **AC1** — Core mints a validator-conformant ticket: a Go test signs via the new mint path and asserts the 3-segment shape, header `kid` = `room-ticket-v1`, alg ∈ HS256, claims `{sub,aud,tenant,jti,iat,exp}` with `exp−iat` = TTL and unique jti across two calls. Pass bar: `cd apps/core && go test ./internal/authz/ -run TestRoomTicketShape -count=1` exits 0 with `TestRoomTicketShape` in its output.
- [ ] **AC2** — Signature verifies with the fallback-free HMAC: the same test round-trips the ticket through the exact `verify_signature` algorithm (HMAC-SHA256 over `header_b64.payload_b64`, constant-time compare) with `CSPRNG_ROOM_TICKET_SECRET` bytes and accepts a tampered-claims variant as failing. Pass bar: `cd apps/core && go test ./internal/authz/ -run TestRoomTicketSignature -count=1` exits 0 with `TestRoomTicketSignature` in its output.
- [ ] **AC3** — Fail-closed: with the secret env unset the handler denies generically (no ticket minted, no panic); with empty `room_id` the handler denies `INVALID_ARGUMENT`-family. Pass bar: `cd apps/core && go test ./internal/server/ -run TestIssueSessionTicketDenials -count=1` exits 0 with `TestIssueSessionTicketDenials` in its output.
- [ ] **AC4** — Gateway route live behind auth: jest spec asserts unauthenticated → 401-family; authenticated → calls Core with `{room_id}` only and returns `{ticket, room_id, ttl_seconds}`; Core-dial failure → 502/503-family generic. Pass bar: `cd apps/gateway && npx jest src/sessions --silent` exits 0.
- [ ] **AC5** — Identity not client-asserted: the proto `IssueSessionTicketRequest` carries only `room_id` (structural), and the gateway controller forwards no identity fields. Pass bar: `rg -n 'tenant|peer|sub' proto/csprng/auth/v1/auth.proto | rg -i IssueSessionTicket -A2 -B2` shows no added field and `cd apps/gateway && npx tsc --noEmit` exits 0.
- [ ] **AC6** — Gates: `cd apps/core && go vet ./...` exit 0; coverage of `internal/authz` ≥ 60%; `cd apps/gateway && npx tsc --noEmit && npx eslint src/sessions --max-warnings=0` exit 0. Pass bar: run the three commands; all exit 0; `go tool cover -func` total for `internal/authz` ≥ 60 recorded in Verification.

## AC waivers

## Verification

## Files touched (TKT-286a)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-286a-core-session-ticket-mint.md | child cut (this file) | TBD |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- The auth gRPC server's tenant-context interceptor method allowlist (cf. `jwt_tenant_interceptor.go` enforced-method sets) must include `IssueSessionTicket` for identity resolution — implementer verifies actual wiring at the composition root rather than assuming.
- If the transport slice's token hygiene applies (bearer-only, never URL), the mint ticket itself must follow the same rule — the route is the only transport for the ticket value; never a query param (ADR-022:147).
