<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207t — Core join-ticket mint surface (`IssueSessionTicket` RPC)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** project-manager (next action: dispatch)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-11-04); backend-lead (implementer lane, pending); backend-auth (consulted on surface shape, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-11-04
- **Linked sessions:** `docs/sessions/2026-11-04.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) `accepted` 2026-10-22 (Deferred row 1); [TKT-207v](TKT-207v-auth-provenance-bounds.md) (TTL/skew values this RPC stamps)

## Goal

Core can mint a wave-1 join ticket through one new `AuthService` RPC — `IssueSessionTicket` — that carries the standing check (principal's tenant + roles against the request's tenant) and the mint-side decision record in the same call, returning exactly a ticket string and its expiry, so the prod mint path (TKT-207x → TKT-207y) has a real authority to call.

## Background / context

[ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) D1 decides the mint authority is Core and Deferred row 1 owns this surface: "the new `IssueSessionTicket`-class RPC (the mint + the authorization decision in one surface), its proto, its Core handler, and its claim shape", reusing the claim-validation shape Core already runs (`apps/core/internal/server/auth_grpc.go:406`, `:697`) and reading the tenant from the claims (`:417`), never from the request body. The response shape is pinned there: "`ticket: string` and `expires_at: <unix seconds>` — and nothing else". Wave-1 context (D2): the ticket is signed with the dedicated `CSPRNG_JOIN_TICKET_SECRET` (kid `join-ticket-phase1-hs256`), distinct from the global `CSPRNG_JWT_SECRET`; the secret's delivery into signal is [TKT-207u](TKT-207u-join-ticket-key-provisioning.md). The mint request's three fields are pinned in D1: tenant identifier, room id, peer handle. The tenant identifier's source (gateway-resolved `tenantId` via `x-tenant-id`) is a named build dependency on TKT-129 (Deferred row 13) — until it resolves, D1's absent-operand rule refuses every mint, fail-closed.

## Scope

- In scope:
  - Proto: one new RPC on `proto/csprng/auth/v1/auth.proto` `AuthService` (today six RPCs, none mints a join ticket).
  - Core handler: validate the presented Core JWT (existing `ValidateClaims` shape), read the principal's tenant + roles from the validated claims, compare against the request tenant — mismatch → refuse, absent → refuse; on match, mint the join ticket and record the decision (principal, tenant, room, verdict).
  - Claim shape: the landed `TicketClaims` shape signal verifies (`sub` = peer id, `aud` = room id, `tenant`, `jti`, `iat`, `exp`) signed HS256 with `CSPRNG_JOIN_TICKET_SECRET`.
  - Unit/integration tests of the handler (match → mint; mismatch → refuse; absent tenant → refuse; response carries ticket + expires_at only).
- Out of scope / non-goals:
  - The gateway route and backend method (TKT-207x), the app route (TKT-207y), signal's room keying (TKT-207w), the secret's delivery into signal (TKT-207u), numeric TTL/skew values (TKT-207v — consumed here, not set here).
  - Wave-2 asymmetric signing (`purpose` discriminator, Transit scope) — Deferred row 6, not wave 1.
  - Any per-connect Core call — mint-only per ADR-022:147.
- Boundary statements:
  - Proto `csprng/auth/v1/auth.proto` — this ticket owns the new RPC message + handler; the gateway's regenerated client is TKT-207x's (regeneration, not a new proto-dependency build — `apps/gateway/buf.gen.yaml` compiles the whole repo-root `proto/`).
  - Core claim validation (`auth_grpc.go`) — this ticket owns the new handler; the existing `ValidateClaims`/`FetchWrappedKeys`/`StoreWrappedKeys` shape is consumed as the security baseline, never modified here.
  - `CSPRNG_JOIN_TICKET_SECRET` — Core reads the secret from its own env for signing (this ticket); its provisioning into signal's kid-cache and the prod secret-store delivery are TKT-207u's. The secret has no default in any profile (TKT-207u's posture; Core must not grow one either).
  - Tenant identifier — this ticket consumes the request tenant as the `x-tenant-id` placeholder operand; the resolution that produces it is TKT-129's (Deferred row 13). A placeholder tenant is refused per D1's absent-operand rule until the resolution lands — the placeholder is a wire field, never a bypass.
  - TTL/skew — this ticket consumes the values [TKT-207v](TKT-207v-auth-provenance-bounds.md) records; it sets none.

## Implementation details

- RPC shape (pinned): `IssueSessionTicket` on `AuthService`. Request carries exactly three fields: `tenant_id` (string — the tenant placeholder, sourced from the call's `x-tenant-id` metadata; never a client-supplied tenant in the body), `room_id` (string), `peer_id` (string — the fresh per-mint opaque handle minted at the mint edge). Response carries exactly two fields: `ticket` (string) and `expires_at` (int64, unix seconds). Nothing else — no tenant, no peer handle, no principal, no room id, no key material.
- Standing check (pinned): validate the bearer from the call metadata (`journeyBearerFromMetadata` shape, `apps/core/internal/server/journey_grpc.go:253`); read the principal's tenant and roles from the validated claims only; compare the principal's tenant against the request's tenant. Three outcomes only: match → mint; mismatch → refuse; absent request tenant → refuse. The check is tenant + roles — never a roster read (Core owns no live-room participant store).
- Ticket claims (pinned): `sub` = the request's `peer_id`; `aud` = the request's `room_id`; `tenant` = the validated principal's tenant (never the request body); `jti` = fresh v4 UUID per mint; `iat`/`exp` from the TKT-207v TTL; `kid` = `join-ticket-phase1-hs256`; HS256 with `CSPRNG_JOIN_TICKET_SECRET` from Core's env (no default).
- Mint-side decision record (pinned): the handler records principal, tenant, room and the verdict decided. In wave 1 the ticket itself is forgeable (signal holds the secret), so the record at Core — not the ticket — is the audit artefact.
- Hygiene (pinned): the auth JWT is never logged, never persisted; the only credential Core reads is the bearer in call metadata.

## Reproduction

**Steps to reproduce**

1. `rg -n 'IssueSessionTicket' proto/csprng/auth/v1/auth.proto` → exit 1 (no RPC exists).
2. `rg -n 'JoinTicket' apps/core apps/gateway` → exit 1 (no mint path).

**Expected:** this ticket lands the RPC; the same probes find `IssueSessionTicket` and handler tests prove match/mismatch/absent outcomes.

**Actual:** today the only join-ticket minter is signal's dev-gated test-vector `GET /mint`; no Core mint path exists, so production join traffic has no Core-minted contents and ADR-022:151's trigger cannot fire.

**Reproduces on:** HEAD at cut (2026-11-04).

**The build** — the proto addition, handler, claim shape, standing check and decision record described under Implementation details, with `Refs: TKT-207t` on the landing commit.

## Plan

1. Add the RPC to `proto/csprng/auth/v1/auth.proto` (`IssueSessionTicket` + request/response messages, response exactly `ticket` + `expires_at`); regenerate Core stubs.
2. Implement the Core handler: bearer validation via the existing shape, tenant+roles standing check (match/mismatch/absent), HS256 mint with `CSPRNG_JOIN_TICKET_SECRET`, decision record, fail-closed errors.
3. Handler tests: match → ticket; mismatch → refuse; absent tenant → refuse; response carries exactly two fields.
4. QA gate (owner: testing + QA agents + team lead): `go build ./...` + `go vet ./...` + `go test ./internal/server/... -coverprofile=coverage.out` (+ `go tool cover -func=coverage.out`), and the team-lead code review (seven criteria, `A` floor, grade + per-criterion findings in `## Audit`).
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-04 | **Cut as TKT-207t under TKT-207, the first wave-1 child: ADR-022b Deferred row 1 (Core mint surface).** | The parent's production trigger (ADR-022:151) fires only when Core-minted contents exist; row 1 is the root of the wave-1 mint path (rows 3/5/10/11/12 consume it). Lettered child per the family convention (TEMPLATE child rule; the uniqueness gate excludes lettered children by design). | Number it 309 (rejected: the family's children are lettered; a non-lettered ID inside the family would break the discipline) |
| 2026-11-04 | **Priority P3 and `draft` status at cut.** | Enabling work on an accepted decision (ADR-022b `accepted` 2026-10-22) that other work waits on, with nothing currently broken (README P3 band). `draft` because no implementer has taken it up yet. | P4 (rejected: P4 is hardening with no current exposure; this is the mint authority the production path waits on) |

## Acceptance criteria

- [ ] **AC1** — Proto carries the RPC. Pass bar: `rg -n 'IssueSessionTicket' proto/csprng/auth/v1/auth.proto` → exit 0, one match.
- [ ] **AC2** — Response shape is exactly ticket + expires_at. Pass bar: `rg -n 'ticket|expires_at' proto/csprng/auth/v1/auth.proto` → the response message names `ticket` and `expires_at` and no tenant/peer/principal/key field is declared on it.
- [ ] **AC3** — Standing check: match mints. Pass bar: `go test ./internal/server/... -run 'TestIssueSessionTicket' -count=1` → exit 0; the match case asserts a non-empty ticket.
- [ ] **AC4** — Standing check: mismatch refuses. Pass bar: the same test run → exit 0; the mismatch case asserts an error and no ticket.
- [ ] **AC5** — Standing check: absent request tenant refuses. Pass bar: the same test run → exit 0; the absent case asserts an error and no ticket.
- [ ] **AC6** — Build + vet green. Pass bar: `go build ./... && go vet ./...` → exit 0.

## AC waivers

## Verification

Cut-time baseline (2026-11-04), run by the cutter:

```
rg -n 'IssueSessionTicket' proto/csprng/auth/v1/auth.proto → exit 1 (absent, as expected)
rg -n 'JoinTicket' apps/core apps/gateway → exit 1 (absent, as expected)
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | supervisor (author/cutter) | Cut: ticket filed, no code landed | Status `draft`; QA gates pending (`pending` roster) |

## Files touched (TKT-207t)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207t-core-join-ticket-rpc.md | cut (this file) | this commit |
| docs/tickets/README.md | index rows (PM-owned; mirrored in the same pass) | this commit |
| docs/tickets/TKT-207-live-session-connect.md | parent subticket-map rows | this commit |

## Risks / open questions

- **Placeholder tenant is refused until TKT-129 lands.** While the gateway's `TENANT_RESOLVER` is unwired, `x-tenant-id` never reaches Core and D1's absent-operand rule refuses every mint — the RPC will be correct but unreachable for real mints until Deferred row 13 lands. This is a named handoff, never an AC (AC STANDARD rule 3).
- **TTL/skew values are TKT-207v's.** This ticket consumes them; if 207v is not yet landed, the handler must take the values from the recorded bounds, never invent them.
