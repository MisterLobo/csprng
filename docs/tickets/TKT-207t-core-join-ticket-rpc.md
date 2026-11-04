<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207t — Core join-ticket mint surface (`IssueSessionTicket` RPC)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** open
- **Responsible agent:** project-manager (next action: dispatch)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-11-04); backend-lead (implementer lane, pending); backend-auth (consulted on surface shape, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-11-04
- **Linked sessions:** `docs/sessions/2026-11-04.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) `accepted` 2026-10-22 (Deferred row 1); [TKT-207v](TKT-207v-auth-provenance-bounds.md) (TTL/skew values this RPC stamps)

## Goal

Core can mint a wave-1 join ticket through one new `AuthService` RPC — `IssueSessionTicket` — that carries the standing check (principal's tenant + roles against the request's tenant) and the mint-side decision record in the same call, returning exactly a ticket string and its expiry, so the prod mint path (TKT-207x → TKT-207y) has a real authority to call.

## Background / context

[ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) D1 decides the mint authority is Core and Deferred row 1 owns this surface: "the new `IssueSessionTicket`-class RPC (the mint + the authorization decision in one surface), its proto, its Core handler, and its claim shape", reusing the claim-validation shape Core already runs (`apps/core/internal/server/auth_grpc.go:429`, `:697`) and reading the tenant from the claims (`:440-443`), never from the request body. The response shape is pinned there: "`ticket: string` and `expires_at: <unix seconds>` — and nothing else". Wave-1 context (D2): the ticket is signed with the dedicated `CSPRNG_JOIN_TICKET_SECRET` (kid `join-ticket-phase1-hs256`, in the kid grammar of `apps/core/internal/authz/mint.go:58` — `DefaultCoreKid = "phase1-hs256"`), distinct from the global `CSPRNG_JWT_SECRET`; the secret's delivery into signal is [TKT-207u](TKT-207u-join-ticket-key-provisioning.md). The mint request's three fields are pinned in D1: tenant identifier, room id, peer handle. The tenant identifier's source (gateway-resolved `tenantId` via `x-tenant-id`) is a named build dependency on TKT-129 (Deferred row 13) — until it resolves, D1's absent-operand rule refuses every mint, fail-closed.

## Scope

- In scope:
  - Proto: one new RPC on `proto/csprng/auth/v1/auth.proto` `AuthService` (today eight RPCs at `proto/csprng/auth/v1/auth.proto:45-119`, none mints a join ticket).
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

- RPC shape (pinned): `IssueSessionTicket` on `AuthService`. Request carries exactly three fields: `tenant_id` (string — the tenant placeholder, sourced from the call's `x-tenant-id` metadata; never a client-supplied tenant in the body), `room_id` (string), `peer_id` (string — the fresh per-mint opaque handle minted at the mint edge). Response carries exactly two fields: `ticket` (string) and `expires_at` (int64, unix seconds). Nothing else — no tenant, no peer handle, no principal, no room id, no key material. The verbatim wire contract the implementer copies into `proto/csprng/auth/v1/auth.proto` is:

```proto
// IssueSessionTicket — Core mints a wave-1 join ticket (TKT-207t).
// The mint + the standing check (principal's tenant + roles against
// the request tenant) in one surface (ADR-022b D1, Deferred row 1).
service AuthService {
  rpc IssueSessionTicket(IssueSessionTicketRequest) returns (IssueSessionTicketResponse);
}
message IssueSessionTicketRequest {
  // Tenant placeholder: the gateway-resolved tenant, sourced from
  // the call's `x-tenant-id` metadata; never a client-supplied
  // tenant in the body.
  string tenant_id = 1;
  // Room the peer joins (becomes the ticket's `aud`).
  string room_id = 2;
  // Fresh per-mint opaque peer handle (becomes the ticket's `sub`).
  string peer_id = 3;
}
message IssueSessionTicketResponse {
  // HS256 join ticket (kid `join-ticket-phase1-hs256`).
  string ticket = 1;
  // Ticket expiry, unix seconds.
  int64 expires_at = 2;
}
```

  Claim shape (pinned, matches signal's landed `TicketClaims` in `apps/signal/src/rtc/signaling/auth.rs:20-33`): `sub` = request `peer_id`; `aud` = request `room_id`; `tenant` = the validated principal's tenant (never the request body); `jti` = fresh v4 UUID per mint; `iat`/`exp` from the TKT-207v TTL. Error/denial semantics: every standing-check refusal (mismatch, absent tenant, empty/unknown roles, invalid/expired bearer) carries the surface's single generic denial (`UNAUTHENTICATED`, "invalid or expired token" — no enumeration by cause); a missing `CSPRNG_JOIN_TICKET_SECRET` fails closed (refuse to mint, never a default).
- Standing check (pinned): validate the bearer from the call metadata (`journeyBearerFromMetadata` shape, `apps/core/internal/server/journey_grpc.go:253`); read the principal's tenant and roles from the validated claims only; compare the principal's tenant against the request's tenant. Three outcomes only: match → mint; mismatch → refuse; absent request tenant → refuse. The check is tenant + roles — never a roster read (Core owns no live-room participant store).
- Ticket claims (pinned): `sub` = the request's `peer_id`; `aud` = the request's `room_id`; `tenant` = the validated principal's tenant (never the request body); `jti` = fresh v4 UUID per mint; `iat`/`exp` from the TKT-207v TTL; `kid` = `join-ticket-phase1-hs256` (in the kid grammar of `apps/core/internal/authz/mint.go:58`); HS256 with `CSPRNG_JOIN_TICKET_SECRET` from Core's env (no default — contrast Core's global secret, which still carries a source-controlled dev default at `apps/core/internal/server/server.go:616`; the join-ticket secret must not grow one).
- Roles check (pinned): the standing check also requires the principal's roles from the validated claims to be non-empty and each a known role (`authz.ParseRole` shape) — an empty or unknown-role principal is refused on the same generic denial. Roles are read from the claims only, never from the request.
- Request-tenant operand (pinned): the handler reads the request tenant from the `x-tenant-id` gRPC metadata (`metadata.FromIncomingContext` shape, the same incoming-context pattern as `journeyBearerFromMetadata` at `apps/core/internal/server/journey_grpc.go:253`); the gateway forwards the structurally resolved tenant as `x-tenant-id` (`apps/gateway/src/tenant-context.middleware.ts:83`). The proto request's `tenant_id` (field 1) is the wire carrier of that metadata-sourced operand; the handler treats the metadata value as authoritative — a client-supplied body tenant is never trusted.
- Mint-side decision record (pinned): the handler records principal, tenant, room and the verdict decided. In wave 1 the ticket itself is forgeable (signal holds the secret), so the record at Core — not the ticket — is the audit artefact. Seam: the existing `audit.AuditLogger` emitter (`apps/core/internal/audit`, `AuditLogger.Log`) — `AuthGRPCServer` gains an `Audit audit.AuditLogger` field mirroring `apps/core/internal/server/record_grpc.go:137` and `apps/core/internal/server/journey_grpc.go:74`; every outcome (mint, mismatch-refuse, absent-refuse) emits one entry with action `auth.join_ticket.<verdict>` (`minted` / `denied`), actor = the principal's subject, resource = the room id, and metadata carrying tenant + verdict. No new store, no new emitter family — `audit.EmitBookingTransition` is booking-scoped and is not used. A nil `Audit` logger is a no-op (the record/journey pattern), never a mint blocker.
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
2. Implement the Core handler: bearer validation via the existing shape, tenant+roles standing check (match/mismatch/absent), HS256 mint with `CSPRNG_JOIN_TICKET_SECRET`, decision record via the pinned `audit.AuditLogger` seam, fail-closed errors.
3. Handler tests in `apps/core/internal/server/auth_grpc_join_ticket_test.go` (new file): match → ticket; mismatch → refuse; absent tenant → refuse; roles refuse; kid/HS256; decision-record emission; response carries exactly two fields.
4. QA gate (owner: testing + QA agents + team lead): `go build ./apps/core/...` + `go vet ./apps/core/...` + `go test ./apps/core/internal/server/... -coverprofile=coverage.out` (+ `go tool cover -func=coverage.out`), and the team-lead code review (seven criteria, `A` floor, grade + per-criterion findings in `## Audit`).
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-04 | **Cut as TKT-207t under TKT-207, the first wave-1 child: ADR-022b Deferred row 1 (Core mint surface).** | The parent's production trigger (ADR-022:151) fires only when Core-minted contents exist; row 1 is the root of the wave-1 mint path (rows 3/5/10/11/12 consume it). Lettered child per the family convention (TEMPLATE child rule; the uniqueness gate excludes lettered children by design). | Number it 309 (rejected: the family's children are lettered; a non-lettered ID inside the family would break the discipline) |
| 2026-11-04 | **Priority P3 and `draft` status at cut.** | Enabling work on an accepted decision (ADR-022b `accepted` 2026-10-22) that other work waits on, with nothing currently broken (README P3 band). `draft` because no implementer has taken it up yet. | P4 (rejected: P4 is hardening with no current exposure; this is the mint authority the production path waits on) |
| 2026-11-04 | **F1 — Go bars prefixed with `apps/core/` (AC3–AC11 + Plan step 4).** | The module lives at `apps/core/go.mod`; from the repo root `./internal/server/...` fails under `go.work` ("directory prefix internal/server does not contain modules listed in go.work"), so every root-relative Go bar was unresolvable by construction. Re-run as written from the repo root, exit codes recorded in the supervisor return report. | Leave the bars as-is (rejected: a bar that cannot resolve from the root is not a bar) |
| 2026-11-04 | **F2 — AC3–AC5 pinned to positive per-outcome assertions.** | The old bars ran one shared `-run 'TestIssueSessionTicket'` filter with no `-v` and no `--- PASS` grep, so an absent test or a single green subcase passed all three ACs (vacuous green). Each AC now names the implementer's file `apps/core/internal/server/auth_grpc_join_ticket_test.go` and greps its own `--- PASS` line; per `gate-adr-review-integrity.mjs` F3, each bar also carries a `-list` existence assertion (`grep -cE '^Test(...)$'`, output ≥ 1) so a `-run` pattern cannot close green with its test never written. | Keep the shared run (rejected: one run cannot prove three outcomes) |
| 2026-11-04 | **F3 — AC2 split into AC2a (positive) and AC2b (negative), both scoped to the response message body.** | The old AC2 joined two outcomes with "and" and probed the whole proto file, so a `tenant` field on the request message would false-fail it and a missing `expires_at` could hide behind `ticket`. The `sed` range `/message IssueSessionTicketResponse/,/^}/p` scopes both probes to the response body. | Keep the compound AC2 (rejected: compound, and file-scoped rather than message-scoped) |
| 2026-11-04 | **F4 — Citations corrected to HEAD (evidence: `sed`/`grep` at HEAD 1110c816).** | Old claim "today six RPCs" → verified **eight RPCs**, `proto/csprng/auth/v1/auth.proto:45-119` (first `rpc` :45, last :119, `grep -c '  rpc '` = 8). Old claim `auth_grpc.go:406` → verified `ValidateClaims` at **`auth_grpc.go:429`** (`:697` verified correct — second `ValidateClaims` call). Old claim tenant read `:417` → verified **`auth_grpc.go:440-443`** (`claims.TenantID` empty-check + `uuid.Parse`). Kid grammar: the ticket's `join-ticket-phase1-hs256` kid is pinned as following `apps/core/internal/authz/mint.go:58` (`DefaultCoreKid = "phase1-hs256"`); the ADR's `mint.go:54` citation is stale by the same drift. Global secret default: `apps/core/internal/server/server.go:418` (ADR-022b's citation) → verified **`server.go:616`** (`GetEnv("CSPRNG_JWT_SECRET", "csprng-dev-secret-do-not-use-in-prod")`). | Keep the cut-time numbers (rejected: a factual error in Background is a HOLD blocker — promotion-review §8/§10) |
| 2026-11-04 | **F5 — Decision-record seam pinned; roles/kid/no-default/`x-tenant-id` bars added.** | `AuthGRPCServer` (`apps/core/internal/server/auth_grpc.go:40`) carries no audit field today; the existing emitter is `audit.AuditLogger.Log` (`apps/core/internal/audit`), wired as an `Audit` field on `record_grpc.go:137` / `journey_grpc.go:74` — so the seam is an `Audit audit.AuditLogger` field on `AuthGRPCServer` with action `auth.join_ticket.<verdict>` (AC7), no new store, `audit.EmitBookingTransition` explicitly not used (booking-scoped). Roles refusal (AC8), kid/HS256 (AC9), no-default-secret (AC10), and `x-tenant-id` metadata read (AC11) each get a single-outcome mechanical bar; the pinned details live in `## Implementation details`. | Leave the seam as "records the decision" (rejected: an unspecified seam is free to drift from the ACs); record via core log only (rejected: the audit artefact must outlive the ticket — a log line is not the audit record ADR-022b requires) |
| 2026-11-04 | **F6 — Linked-sessions pointer: no 207t section exists; supervisor owes one.** | `grep -n 'TKT-207t' docs/sessions/2026-11-04.md` returns exactly one hit (line 706), inside a foreign lane's ADR-022c verification note — the file carries no TKT-207t session section, and no other session file names this ticket. The pointer is left as-is; this fix lane does not edit the supervisor-owned session log. | Edit the session file from this lane (rejected: session log is supervisor-owned) |
| 2026-11-04 | **Migration policy read; not engaged.** | `docs/architecture/migration-policy.md` binds schema/model/migration change. This ticket touches proto + handler + tests only — no `apps/core/internal/models/`, no `apps/core/migrations/` — so the Go-first chain does not apply and no AC cites it. | n/a |
| 2026-11-04 | **Verbatim proto contract added to `## Implementation details` (user directive).** | The wire contract is now written in the ticket word-for-word — service stub, request/response messages with field numbers, types and comments — so the implementer copies it and nothing about the wire is left to invention (claim shape + error/denial semantics already pinned, restated against signal's landed `TicketClaims`). | n/a |
| 2026-11-04 | **Promoted `draft` -> `open` on pass-2 dual ACCEPT (technical grade A, lifecycle ACCEPT); promotion loop closes 2 of max 10.** | Pass-2 review is dual ACCEPT: technical lane ACCEPT grade A and lifecycle lane ACCEPT, satisfying the draft-ticket promotion gate (TKT-258 two-lane pre-flight); the loop closes at 2 of max 10, so no further pass is owed. Supervisor's session-section condition applies: the supervisor's promotion-review section in `docs/sessions/2026-11-04.md` is the record of this promotion. | Keep `draft` (rejected: pass-2 dual ACCEPT clears the promotion criteria — leaving a cleared ticket in `draft` under-reports its state) |
| 2026-11-04 | **Implementation slice landed by backend-lead (implementer lane): proto + handler + tests.** | Verbatim proto block copied into `proto/csprng/auth/v1/auth.proto` (RPC + request/response messages, response exactly `ticket` + `expires_at`); Core stubs regenerated via `make proto` (sanctioned generator, no hand-edits to generated code). Handler `IssueSessionTicket` in new `apps/core/internal/server/auth_grpc_join_ticket.go`: bearer via `journeyBearerFromMetadata`, `ValidateClaims`, roles check (non-empty + `authz.ParseRole`), tenant compare metadata (`x-tenant-id`) vs claims, HS256 mint kid `join-ticket-phase1-hs256` TTL 600s (TKT-207v), secret `CSPRNG_JOIN_TICKET_SECRET` via `os.Getenv` with NO default (unset -> Unavailable, refuse to mint). `AuthGRPCServer` gains `Audit audit.AuditLogger` (record/journey seam); every post-validation outcome emits one `auth.join_ticket.<verdict>` entry (actor=principal subject, resource=room id, metadata tenant+verdict); nil Audit = no-op. JWT never logged/persisted. | Audit via core log only (rejected: the record must outlive the forgeable ticket — ADR-022b) / reading the request tenant from the proto body (rejected: ticket pins metadata as authoritative) / `config.GetEnv` with a fallback (rejected: no default in any profile — `os.Getenv` can never grow one) |
| 2026-11-04 | **AC7 metadata assertion shape.** | From the `server` package the `audit.Option` metadata is opaque (`logOptions` unexported), so the decision-record test's spy asserts action/actor/resource per outcome plus a non-empty options count (metadata attached via `audit.WithMetadata`); the verdict is also encoded in the action. This matches the repo's existing `mockAuditLogger` precedent (`audit_injection_test.go`). | Exporting a metadata reader from the `audit` package (rejected: new production surface for a test-only need) |
| 2026-11-04 | **Migration policy read; not engaged.** | This ticket touches proto + handler + tests only — no `apps/core/internal/models/`, no `apps/core/migrations/` — so the Go-first chain does not apply (same conclusion as the cut-time row, re-confirmed by the implementer lane). | n/a |

## Acceptance criteria

- [x] **AC1** — Proto carries the RPC. Pass bar: `rg -n 'IssueSessionTicket' proto/csprng/auth/v1/auth.proto` → exit 0, one match.
- [x] **AC2a** — Response message carries ticket + expires_at. Pass bar: `sed -n '/message IssueSessionTicketResponse/,/^}/p' proto/csprng/auth/v1/auth.proto | rg -n 'ticket|expires_at'` → exit 0, both `ticket` and `expires_at` named inside the response message body.
- [x] **AC2b** — Response message carries nothing else. Pass bar: `sed -n '/message IssueSessionTicketResponse/,/^}/p' proto/csprng/auth/v1/auth.proto | rg -n 'tenant|peer|principal|key'` → exit 1 (no match inside the response message body).
- [x] **AC3** — Standing check: match mints (single outcome). Pass bar: `go test ./apps/core/internal/server/... -list 'TestIssueSessionTicket_Match' | grep -cE '^Test(IssueSessionTicket_Match)$'` → exit 0, output ≥ 1 (the subcase exists in `apps/core/internal/server/auth_grpc_join_ticket_test.go`); and `go test ./apps/core/internal/server/... -run 'TestIssueSessionTicket_Match' -count=1 -v 2>&1 | rg -n -- '--- PASS: TestIssueSessionTicket_Match'` → exit 0 (the match subcase asserts a non-empty ticket).
- [x] **AC4** — Standing check: mismatch refuses (single outcome). Pass bar: `go test ./apps/core/internal/server/... -list 'TestIssueSessionTicket_Mismatch' | grep -cE '^Test(IssueSessionTicket_Mismatch)$'` → exit 0, output ≥ 1 (the subcase exists in `apps/core/internal/server/auth_grpc_join_ticket_test.go`); and `go test ./apps/core/internal/server/... -run 'TestIssueSessionTicket_Mismatch' -count=1 -v 2>&1 | rg -n -- '--- PASS: TestIssueSessionTicket_Mismatch'` → exit 0 (the mismatch subcase asserts an error and no ticket).
- [x] **AC5** — Standing check: absent request tenant refuses (single outcome). Pass bar: `go test ./apps/core/internal/server/... -list 'TestIssueSessionTicket_AbsentTenant' | grep -cE '^Test(IssueSessionTicket_AbsentTenant)$'` → exit 0, output ≥ 1 (the subcase exists in `apps/core/internal/server/auth_grpc_join_ticket_test.go`); and `go test ./apps/core/internal/server/... -run 'TestIssueSessionTicket_AbsentTenant' -count=1 -v 2>&1 | rg -n -- '--- PASS: TestIssueSessionTicket_AbsentTenant'` → exit 0 (the absent subcase asserts an error and no ticket).
- [x] **AC6** — Build + vet green. Pass bar: `go build ./apps/core/... && go vet ./apps/core/...` → exit 0 (run from the repo root; the `apps/core/` prefix is load-bearing — the module lives at `apps/core/go.mod` and root `./internal/server/...` does not resolve under `go.work`).
- [x] **AC7** — Mint-side decision record emitted (single outcome). Pass bar: `go test ./apps/core/internal/server/... -list 'TestIssueSessionTicket_DecisionRecord' | grep -cE '^Test(IssueSessionTicket_DecisionRecord)$'` → exit 0, output ≥ 1 (the subcase exists in `apps/core/internal/server/auth_grpc_join_ticket_test.go`); and `go test ./apps/core/internal/server/... -run 'TestIssueSessionTicket_DecisionRecord' -count=1 -v 2>&1 | rg -n -- '--- PASS: TestIssueSessionTicket_DecisionRecord'` → exit 0 (the subcase injects a mock `audit.AuditLogger` and asserts one entry per outcome with action `auth.join_ticket.<verdict>`, actor = principal subject, resource = room id, metadata carrying tenant + verdict).
- [x] **AC8** — Roles check refuses an empty/unknown-role principal (single outcome). Pass bar: `go test ./apps/core/internal/server/... -list 'TestIssueSessionTicket_Roles' | grep -cE '^Test(IssueSessionTicket_Roles)$'` → exit 0, output ≥ 1 (the subcase exists in `apps/core/internal/server/auth_grpc_join_ticket_test.go`); and `go test ./apps/core/internal/server/... -run 'TestIssueSessionTicket_Roles' -count=1 -v 2>&1 | rg -n -- '--- PASS: TestIssueSessionTicket_Roles'` → exit 0.
- [x] **AC9** — Minted ticket carries kid `join-ticket-phase1-hs256` and HS256 (single outcome). Pass bar: `go test ./apps/core/internal/server/... -list 'TestIssueSessionTicket_KidHS256' | grep -cE '^Test(IssueSessionTicket_KidHS256)$'` → exit 0, output ≥ 1 (the subcase exists in `apps/core/internal/server/auth_grpc_join_ticket_test.go`); and `go test ./apps/core/internal/server/... -run 'TestIssueSessionTicket_KidHS256' -count=1 -v 2>&1 | rg -n -- '--- PASS: TestIssueSessionTicket_KidHS256'` → exit 0.
- [x] **AC10** — Join-ticket secret has no default (single outcome). Pass bar: `rg -n 'GetEnv\(.CSPRNG_JOIN_TICKET_SECRET., .[^"]' apps/core/internal/server/` → exit 1 (no read of `CSPRNG_JOIN_TICKET_SECRET` supplies a non-empty default).
- [x] **AC11** — Request tenant is read from `x-tenant-id` metadata (single outcome). Pass bar: `go test ./apps/core/internal/server/... -list 'TestIssueSessionTicket_TenantMetadata' | grep -cE '^Test(IssueSessionTicket_TenantMetadata)$'` → exit 0, output ≥ 1 (the subcase exists in `apps/core/internal/server/auth_grpc_join_ticket_test.go`); and `go test ./apps/core/internal/server/... -run 'TestIssueSessionTicket_TenantMetadata' -count=1 -v 2>&1 | rg -n -- '--- PASS: TestIssueSessionTicket_TenantMetadata'` → exit 0.

## AC waivers

## Verification

Cut-time baseline (2026-11-04), run by the cutter:

```
rg -n 'IssueSessionTicket' proto/csprng/auth/v1/auth.proto → exit 1 (absent, as expected)
rg -n 'JoinTicket' apps/core apps/gateway → exit 1 (absent, as expected)
```

Implementer-lane run (2026-11-04), every AC bar as written from the repo root:

```
AC1  (rg IssueSessionTicket proto/.../auth.proto) -> exit 0 (rpc + 2 message names found)
AC2a (response-body ticket|expires_at probe)      -> exit 0 (both named)
AC2b (response-body tenant|peer|principal|key probe) -> exit 1 (absent, as required)
AC3  -list count=1, --- PASS: TestIssueSessionTicket_Match   -> exit 0 / PASS
AC4  -list count=1, --- PASS: TestIssueSessionTicket_Mismatch -> exit 0 / PASS
AC5  -list count=1, --- PASS: TestIssueSessionTicket_AbsentTenant -> exit 0 / PASS
AC6  go build ./apps/core/... && go vet ./apps/core/... -> exit 0
AC7  -list count=1, --- PASS: TestIssueSessionTicket_DecisionRecord -> exit 0 / PASS (spy: one entry per outcome, action auth.join_ticket.<verdict>, actor=principal subject, resource=room id, metadata option attached)
AC8  -list count=1, --- PASS: TestIssueSessionTicket_Roles (empty_roles + unknown_role subcases) -> exit 0 / PASS
AC9  -list count=1, --- PASS: TestIssueSessionTicket_KidHS256 -> exit 0 / PASS (kid join-ticket-phase1-hs256, HS256 verified under the join-ticket secret, sub/aud/tenant/jti/iat/exp + 600s TTL asserted)
AC10 (rg GetEnv-default probe over apps/core/internal/server/) -> exit 1 (no default; handler reads os.Getenv)
AC11 -list count=1, --- PASS: TestIssueSessionTicket_TenantMetadata -> exit 0 / PASS (body-foreign+metadata-match mints; body-match+metadata-foreign refuses)
Plan step 4: go test ./apps/core/internal/server/... -coverprofile=coverage.out -> package total 71.9% (new file: IssueSessionTicket 78.7%, joinTicketAudit 80.0%, joinTicketTenantFromMetadata 85.7%); package FAIL is 4 PRE-EXISTING foreign failures (TestStoreWrappedKeysJWTLiveVenueStores, TestStoreWrappedKeysLiveVenue, TestComposedSearchDenialWritesOneDenyPathAuditRecord, TestComposedSearchWritesAuditRow — dirty foreign files + CSPRNG_RLS_TEST_DATABASE_URL unset), untouched by this slice. gofmt clean on the three touched Go files. go vet ./apps/core/... exit 0.
```


## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | supervisor (author/cutter) | Cut: ticket filed, no code landed | Status `draft`; QA gates pending (`pending` roster) |
| 2026-11-04 | backend-lead (implementer lane) | AC1-AC11 bars + build/vet/coverage, run by the implementer lane (this slice) | All bars exit as expected (see Verification); landing commits `2fdbe23b` (proto/) + this commit (apps/core/ + this ticket), each `Refs: TKT-207t`. This row records the implementer lane's own run only — no testing/QA-agent run is fabricated; backend-testing suite, backend-qa static, team-lead code review (A floor) and devops-qa doc-integrity remain pending. Status stays open (close-out is the backend-lead closer after QA). |
| 2026-11-04 | backend-lead | Promotion: pass-2 dual ACCEPT, promotion loop closes 2 of max 10 | Promotion verdict ACCEPT (technical ACCEPT grade A; lifecycle ACCEPT); Status `draft` -> `open`; supervisor session section condition recorded |
| 2026-11-04 | backend-testing (independent testing gate, commits `2fdbe23b`/`b3ee5179`) | Every AC bar as written from repo root + scoped suite + coverage + full `internal/server` package, run independently (implementer evidence not adopted) | AC1 exit 0; AC2a exit 0; AC2b exit 1 (required); AC3 list 1/run PASS exit 0; AC4 list 1/run PASS exit 0; AC5 list 1/run PASS exit 0; AC6 `go build && go vet ./apps/core/...` exit 0; AC7 list 1/run PASS exit 0; AC8 list 1/run PASS (empty_roles+unknown_role) exit 0; AC9 list 1/run PASS exit 0; AC10 exit 1 (required, no default); AC11 list 1/run PASS exit 0. Scoped `go test ./apps/core/internal/server/ -run TestIssueSessionTicket -count=1 -v` exit 0: 9/9 tests PASS (Match, Mismatch, AbsentTenant, Roles/empty+unknown, KidHS256, NoDefaultSecretRefuses, TenantMetadata, ShapeAndBearer, DecisionRecord). Coverage full package 72.0% of statements (>60% floor); new file `auth_grpc_join_ticket.go`: IssueSessionTicket 78.7%, joinTicketAudit 80.0%, joinTicketTenantFromMetadata 85.7%. Full package `go test ./apps/core/internal/server/ -count=1` FAIL (exit 1) solely on 4 foreign failures, none in the 2fdbe23b..b3ee5179 slice (slice = proto, 2 generated pb, auth_grpc.go, auth_grpc_join_ticket.go/_test.go, this ticket): TestStoreWrappedKeysJWTLiveVenueStores (auth_grpc_store_jwt_test.go:244), TestStoreWrappedKeysLiveVenue (auth_grpc_store_test.go:383, dirty foreign file), TestComposedSearchDenialWritesOneDenyPathAuditRecord (deny_path_telemetry_test.go:71), TestComposedSearchWritesAuditRow (pipeline_wiring_observability_test.go:124) — the latter two fail only because `CSPRNG_RLS_TEST_DATABASE_URL` is unset. Foreign red reported, not fixed. This row left uncommitted for the QA/close sequence. |
| 2026-11-04 | backend-qa | Static QA gate on 2fdbe23b + b3ee5179 (independent rerun, not implementer evidence) | go build ./apps/core/... exit 0; go vet ./apps/core/... exit 0; gofmt -l on the 5 touched Go files (auth.pb.go, auth_grpc.pb.go, auth_grpc.go, auth_grpc_join_ticket.go, auth_grpc_join_ticket_test.go) exit 0 with no output (clean); staticcheck available on PATH, go tool staticcheck -checks SA1019 ./apps/core/internal/server/... exit 1 with one foreign pre-existing finding only at apps/core/internal/server/provider_embeddings_writer.go:187 (bun.In deprecated, untouched by this slice), zero SA1019 in the TKT-207t touched files; hygiene scan of git show 2fdbe23b + b3ee5179 — JWT never logged (logs carry only TokenFingerprint sha256 at auth_grpc_join_ticket.go:115,120), no prod secret literal or default (only a test-fixture secret in the test file), no ignored errors, no SELECT-star or DB access (proto/handler only), no PII beyond the pinned audit subject/room/tenant, no dead code in the slice (generated pb Deprecated Descriptor comments are protoc-gen standard) |

## Files touched (TKT-207t)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207t-core-join-ticket-rpc.md | cut (this file) | this commit |
| docs/tickets/README.md | index rows (PM-owned; mirrored in the same pass) | this commit |
| docs/tickets/TKT-207-live-session-connect.md | parent subticket-map rows | this commit |
| proto/csprng/auth/v1/auth.proto | verbatim `IssueSessionTicket` RPC + request/response messages (ticket + expires_at only) | `2fdbe23b` (Refs: TKT-207t) |
| apps/core/internal/grpc/pb/csprng/auth/v1/auth.pb.go + auth_grpc.pb.go | regenerated via `make proto` (sanctioned generator) | this commit |
| apps/core/internal/server/auth_grpc.go | `Audit audit.AuditLogger` field on AuthGRPCServer (record/journey seam) | this commit |
| apps/core/internal/server/auth_grpc_join_ticket.go | new `IssueSessionTicket` handler (ValidateClaims, standing check 3 outcomes, HS256 mint kid join-ticket-phase1-hs256 TTL 600s, no-default secret, decision record) | this commit |
| apps/core/internal/server/auth_grpc_join_ticket_test.go | per-outcome tests (Match/Mismatch/AbsentTenant/Roles/KidHS256/NoDefaultSecretRefuses/TenantMetadata/DecisionRecord/ShapeAndBearer) | this commit |
| docs/tickets/TKT-207t-core-join-ticket-rpc.md | implementation slice: AC ticks on executed evidence, decision-log + Audit + Verification rows, Files-touched SHAs | this commit |

## Risks / open questions

- **Placeholder tenant is refused until TKT-129 lands.** While the gateway's `TENANT_RESOLVER` is unwired, `x-tenant-id` never reaches Core and D1's absent-operand rule refuses every mint — the RPC will be correct but unreachable for real mints until Deferred row 13 lands. This is a named handoff, never an AC (AC STANDARD rule 3).
- **TTL/skew values are TKT-207v's.** This ticket consumes them; if 207v is not yet landed, the handler must take the values from the recorded bounds, never invent them.
