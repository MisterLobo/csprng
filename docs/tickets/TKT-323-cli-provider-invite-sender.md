<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: CLI command for sending tenant-local provider invite links

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) implementer; (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`

## Goal

An operator can send a tenant-local provider invite link for one tenant by running a new subcommand of the Core admin CLI (`apps/core/cmd/admin`), which creates-or-reuses a pending tenant invitation for role `c.provider` in that tenant's scope, builds the provider accept URL (`/providers/invite/accept?token=<token>`) from the tenant record, and delivers it through the existing journey email-delivery seam — with no new token store, no plaintext email storage, and fail-closed refusal when the tenant, provider/recipient, or origin cannot be resolved. This ticket is the CLI wrapper only; the Core invitation service and the email transport already exist and are consumed, not rebuilt (see Scope boundary).

## Background / context

- [TKT-315](TKT-315-admin-b1-resend-invite-cli.md) (done) is the closest existing ticket and does **not** cover this work: it built `admin b1 send-invite` for platform-global `public.pending_admin_invites` rows, role `b2.org_admin` only. Its `--role` allowlist is exactly `{b2.org_admin}` and it explicitly refuses `c.provider` (`apps/core/cmd/admin/send_invite.go:90-95`, `send_invite.go:183-186`). A provider invite is a different population (tenant invitation, role `c.provider`), so a new ticket is required; TKT-315 is precedent for the CLI shape, not a substitute scope.
- Provider invitations already exist as a Core service: `Service.CreateInvitation` implements `POST /v1/tenants/{slug}/invitations` (`apps/core/internal/journey/service.go:714-717`), gated by `IsIssuableInviteRole` against the allowlist `{"c.provider", "b2.org_admin", "b2.org_member"}` (`apps/core/internal/journey/model.go:115-119`), mints a 32-byte crypto-random base64-URL token (`apps/core/internal/authz/membership.go:990-997`, `newInvitationToken`), persists via the membership repository (`apps/core/internal/authz/bun_repo.go:668-705`, `BunMembershipRepository.CreateInvitation`, INSERT into `public.invitations` with the RLS wrapper at `bun_repo.go:690-695`), and sends exactly one delivery attempt through `journey.EmailSender` (`service.go:767-790`). The token is never returned in the API response (`service.go:714-717` header comment; token-free `InvitationView`, `model.go:100-110`).
- The provider accept link shape is pinned: `journey.DefaultInviteAcceptPath = "/providers/invite/accept"` (`apps/core/internal/journey/email.go:37-42`) and `journey.InviteAcceptURL` builds `<base>/providers/invite/accept?token=<url-escaped token>` (`email.go:109-118`). TKT-315 deliberately did **not** reuse this path for b2 admins (`send_invite.go:205-211`); this ticket is the first CLI that *should* use it.
- Sending transport today is the env-gated noop/silent seam, not real SMTP: `journey.NewNoopEmailSenderFromEnv` returns the printing `NoopEmailSender` in dev and `SilentEmailSender` in production unless `CSPRNG_EMAIL_NOOP_FORCE=1` (`email.go:87-118` region, package header `email.go:1-35`; TKT-099/TKT-070 credential-adjacency rule — tokens must never print in prod logs). Recipient resolution is encrypted-only: `encrypted_email` decrypted via the Transit `pii-email` key at the send boundary, fail-closed on NULL/undecryptable, never a plaintext fallback (`service.go:773-790`, TKT-128 boundary).
- "Tenant-local" has two candidate meanings in the tree and the ticket must not guess between them (see Open question Q1): (a) tenant-schema tables opened via `TenantDBOpener` — "the schema IS the boundary", no RLS wrapper (`apps/core/internal/authz/tenant_identity_bun.go:60-70`); the tenant model `TenantInvitation` (`tenant.invitations`) exists but "No code populates this table yet — model + table only" (`apps/core/internal/models/tenant_identity.go:393-397`); or (b) the journey/governance rows in `public.invitations` scoped by `tenant_id` and protected by RLS (`bun_repo.go:690-695`, TKT-129). The CLI entry points are cobra groups in `apps/core/cmd/admin`: root `newRootCmd` (`admin.go:19-44`), the `tenant` group (`admin.go:57-73`, holding `create`/`rm`/`seed`/`backfill-columns`), and the `b1` group (`b1.go:32-76`, holding `grant`/`mint-bootstrap`/`send-invite`). TKT-315 precedent: DB-direct operator posture, hermetic fake-DB tests, `RunE` handlers returning errors instead of `os.Exit` (`send_invite.go:115-141`).
- Authorization surface today: the journey path requires a bootstrap session bound to the tenant row (`authorizeRow`, `service.go:210-228` — 401 without a credential, 403 when `BoundTenantID` mismatches the tenant). The admin CLI has no HTTP/gRPC surface and no per-operator auth — it is a DB-direct operator tool with the same trust as the migrate CLI (`send_invite.go:3-8`). Who may run this new CLI command, and whether any audit row is written, are open questions (Q5, Q6), not decided here. No audit logger is wired into `cmd/admin` today (grep for `AuditLogger` in `apps/core/cmd/admin/*.go` and `internal/journey/service.go` returns nothing); the audit layer for TKT-315 was explicitly deferred as a named follow-up ([TKT-315](TKT-315-admin-b1-resend-invite-cli.md) Risks).

## Scope

- In scope:
  - One new cobra subcommand of `apps/core/cmd/admin` (proposed path in Implementation details; final path is Open question Q2) that, given a tenant identifier and a provider/recipient identifier, ensures a pending tenant invitation for role `c.provider` exists in that tenant's scope and delivers the provider accept link once through `journey.EmailSender`.
  - Input validation (fail-closed, non-zero exit, no row written, no send on any invalid input), tenant/provider resolution, origin derivation from the tenant record (mirroring TKT-315's `resolveSendInviteBaseURL` precedence, `send_invite.go:231-278`), link generation via `journey.InviteAcceptURL`, and a stdout result line that carries no token and no plaintext recipient email.
  - Hermetic tests with a fake DB seam (mirroring `send_invite_test.go` dispatching on query constants), a stub blind-index sealer, a fake Transit encrypt/decrypt cipher, and a fake `journey.EmailSender` capturing `(to, subject, body)`.
- Out of scope / non-goals:
  - The Core invitation service itself (`journey.Service.CreateInvitation`, `service.go:717`) and its HTTP/gRPC transport — consumed, not modified, unless Q1 forces a tenant-schema writer that does not exist yet (see Q1 consequence below).
  - Real SMTP/SES/vendor email transport — owned by the journey email-delivery seam (TKT-099); this ticket only calls `Send` (in production today that is the silent noop, so a prod send currently delivers nothing until real transport lands).
  - Invite accept/decline behaviour (`AcceptInvitation`, `bun_repo.go` accept path; `AcceptInvite`/`tenant_invite.go`) — untouched.
  - Schema or migration changes — none planned; if Q1 selects the unpopulated `tenant.invitations` table, a writer + tests are needed but the table/model already exist, so the migration-policy Go-first chain (`docs/architecture/migration-policy.md` §1) is not triggered unless a new column/constraint is required. If implementation discovers a schema change is needed, it stops and follows the Go-first chain (model → register in `TenantModels()`/`PublicModels()` → `migrate diff` → model + SQL in the same commit, ERD refresh) rather than hand-writing SQL.
  - Audit logging of CLI send operations — deferred follow-up unless Q6 decides otherwise (same sequencing as TKT-315).

<!-- Scope boundary: for every consumed interface, which half is this ticket's
  and which half belongs to the owning ticket. -->

| Consumed interface | This ticket owns | Owning ticket/lane owns |
| ------------------ | ---------------- | ----------------------- |
| `journey.Service.CreateInvitation` / membership `CreateInvitation` (invitation persistence + token mint) | The CLI calls it (or its repository seam) exactly once per send; owns flag parsing, validation, and the one-line stdout result | The journey/authz lane owns invitation semantics, idempotency/replay, and the token-free response contract |
| `tenant.invitations` (tenant schema, via `TenantDBOpener`) **or** `public.invitations` (RLS, `tenant_id`-scoped) — whichever Q1 selects | The lookup/insert for this tenant's provider invite, scoped to the single resolved tenant; never a cross-tenant query | The authz lane owns the table shape, RLS policies, and (for `tenant.invitations`) the fact that no writer exists yet |
| `journey.EmailSender` + `journey.InviteAcceptURL` | Building the accept-URL body and calling `Send` once per successful send | The journey email-delivery lane owns the sender implementations and transport |
| `authz.BlindIndexer` (email → `email_lookup` tag) + Transit `pii-email` encrypt/decrypt | Sealing the recipient to the tag before lookup and decrypting `encrypted_email` at the send boundary only; never caching/logging plaintext | The blind-index / OpenBao lane owns tag derivation and the key/client |
| Tenant record (`public.tenants`: slug, subdomain, website) for origin derivation | Reading the resolved tenant's row to derive the accept-link origin; fail-closed when no origin is derivable | The tenancy lane owns the tenant record and slug resolution |
| `AcceptInvitation` / accept flow | Nothing — not called, not modified | The invite-accept lane owns accept semantics |

## Implementation details

<!-- Details this ticket COMMITS TO where the survey proves them; every
  proposed-but-undecided detail is contingent on the Open questions below
  and must be re-pinned by a dated Decision-log row once answered. -->

- **Command path (proposed, contingent on Q2):** `admin tenant send-invite` — child of the existing `tenant` group in `admin.go:57-73`, alongside `seed` and `backfill-columns`, because the invite is tenant-scoped state, not a platform-global B1 row (contrast TKT-315, which put `send-invite` under `b1` precisely because `pending_admin_invites` is platform-global). Alternative `admin b1 send-provider-invite` is rejected as primary (implies platform-global B1 state) but remains the fallback if Q2 so rules.
- **Flags (proposed, contingent on Q2/Q3):** `--tenant-slug` (string, required, non-empty after trim; resolved against `public.tenants` by slug, mirroring `sendQTenantsOrigin` `send_invite.go:158`), `--email` (string, required, normalized via `authz.NormalizeEmail`, must contain `@`, folded then sealed to the blind index — same contract as `validateSendInviteOptions`, `send_invite.go:347-362`), `--app-base-url` (string, optional; explicit operator override, highest precedence), `--role` (string, optional; **only `c.provider` permitted**, validated fail-closed before any lookup/insert/seal/send — any other value, including `b2.org_admin`, `c.consumer`, `c.independent`, `b1.platform_admin`, exits non-zero with zero rows and zero sends, mirroring the TKT-315 allowlist pattern `sendInviteAllowedRoles`, `send_invite.go:183-199`). Whether the provider is identified by email alone (Q3) or by an additional provider id/slug is undecided; if Q3 adds an identifier flag, it is `--provider <id>` (string, required when Q3 so rules) and it must resolve within the same tenant (fail-closed on cross-tenant or missing provider).
- **Token + link (fixed by existing code, not invented):** 32-byte crypto-random base64-URL token (`authz.newInvitationToken`, `membership.go:990-997`); link built by `journey.InviteAcceptURL(baseURL, token)` = `<base>/providers/invite/accept?token=<url-escaped token>` (`email.go:109-118`). The token appears ONLY inside the email body handed to `EmailSender`; never in stdout/stderr, never in an API response, never in logs (TKT-070 credential-adjacency rule, `email.go:1-35`).
- **Idempotency (proposed, mirroring TKT-315's ensure semantics, contingent on Q4):** a live (unexpired, unaccepted) invitation for `(tenant, email_lookup, role=c.provider)` is REUSED — its existing token is re-delivered, no duplicate row; an expired row is deleted and replaced with a fresh invite (expiry `now + inviteTTL`, mirroring the journey `s.Cfg.inviteTTL()` at `service.go:746`); no row → a fresh invite is created. Insert races resolve via the per-tenant `UNIQUE(email_lookup)` (`tenant_identity.go:93`) with `ON CONFLICT DO NOTHING` + re-lookup reuse (TKT-315 precedent, `send_invite.go:173-176`). If Q4 instead rules re-delivery-only, the missing/expired paths fail closed and the existence/expired cases are removed — the Decision log must record which semantics landed.
- **Origin precedence (fixed pattern, from TKT-315, `send_invite.go:231-278`):** explicit `--app-base-url` wins; else the tenant record — `subdomain` joined with the platform domain (host of `CSPRNG_APP_BASE_URL`) as `<subdomain>.<platform-domain>` over HTTPS (http only for localhost), falling back to `tenants.website` when set and parseable; else fail closed (non-zero exit, no row written, no send, never a localhost link). The origin is resolved BEFORE any lookup/delete/insert so a refusal writes zero rows.
- **Seams (fixed shape, mirroring `sendPendingInvite`, `send_invite.go:383-489`):** core logic `sendProviderInvite(ctx, db <seam>, opts, blind authz.BlindIndexer, cipher <encrypt+decrypt seam>, mail journey.EmailSender, now time.Time) (result, error)` with `now` injected for deterministic expiry tests; handler uses `RunE` returning errors (never `os.Exit`) so wiring is testable. Explicit column lists in every query (never `SELECT *`); query text as package constants so the test fake dispatches on them (repo convention, `bun_repo.go`/`send_invite.go`).
- **Output (fixed shape):** exactly one stdout line on success: `invite sent: tenant_slug=<slug> role=c.provider status=<created|reused|regenerated> expires_at=<RFC3339>` (same shape as TKT-315's `send_invite.go:138-139`; status vocabulary collapses to created/reused if Q4 rules re-delivery-only). The result struct carries no token and no recipient email, so the handler cannot print either. Any refusal exits non-zero with the reason on stderr and zero sends.
- **Production delivery caveat (fixed, must appear in help text):** the default sender is the env-gated noop/silent seam (`journey.NewNoopEmailSenderFromEnv`, `send_invite.go:567-571`); in production it is silent unless `CSPRNG_EMAIL_NOOP_FORCE=1`, so a prod CLI send currently delivers nothing until real transport lands. The help text states this verbatim; this ticket does not wire a real transport.
- **No schema change (planned):** migration policy chain not triggered. If Q1 selects `tenant.invitations` and implementation needs a writer for it, that writer is in-scope here only as a tenant-scoped repository function; if it needs a new column/constraint, implementation stops and the Go-first chain applies (see Out of scope).

## Plan

1. Cut this ticket + index row; record decisions (below); obtain user answers to the Open questions (Q1–Q6) and re-pin every contingent detail with a dated Decision-log row before implementing.
2. Implement the cobra subcommand in `apps/core/cmd/admin/` (new file, e.g. `send_provider_invite.go`), register it under the group Q2 selects, add the root help line in `admin.go`, and implement the core function behind the seams above.
3. Hermetic tests (fake DB dispatching on query constants, stub sealer, fake Transit cipher, fake `EmailSender`): happy path (exactly one send, body contains `journey.InviteAcceptURL` of the stored/provided token, result carries no token/email), reuse-live, create-missing, regenerate-expired (or fail-closed equivalents per Q4), missing tenant, invalid flags, wrong `--role` refusal (zero rows, zero sends), empty/undecryptable `encrypted_email` refusal, send-error failure, nil seams, cobra wiring test that `<group> send-invite --help` resolves.
4. Run `go test ./cmd/admin/...`, `go vet ./cmd/admin/...`, `gofmt -l` on touched files from `apps/core`; record evidence in `## Verification` and `## Audit`.
5. Append session section to `docs/sessions/YYYY-MM-DD.md` stamped with the exact local time at completion; commit atomically with explicit pathspec and `Refs: TKT-323`.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./cmd/admin/... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./cmd/admin/...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | Cut a new ticket (TKT-323) rather than reopening TKT-315 | TKT-315 (done) covers `admin b1 send-invite` for platform-global `public.pending_admin_invites`, role `b2.org_admin` only, and explicitly refuses `c.provider` (`send_invite.go:90-95,183-186`); a tenant-local provider invite is a different table/population/role, so reusing TKT-315's number would misattribute scope | Reopen TKT-315: rejected — its Goal, role allowlist, and accept path (`/accept/invite`, admin surface) are all admin-specific; the provider accept path is `/providers/invite/accept` (`email.go:42`) |
| 2026-11-06 | Single ticket for the CLI wrapper; no lettered split into core-sender vs CLI halves | The "core sender" already exists as a service (`journey.Service.CreateInvitation`, `service.go:717`) plus the `journey.EmailSender` seam — there is no second half to build or own. Splitting would produce a child with nothing to implement. If Q1 selects `tenant.invitations`, the missing tenant-scoped writer becomes a named in-scope item of this ticket (or a prereq child if it exceeds one lane) — recorded as a Decision-log row when Q1 is answered | Lettered subtickets (sender vs CLI): rejected — the sender half is already built and owned by the journey lane; a child ticket for it would be bureaucracy, not decomposition |
| 2026-11-06 | Priority P3 | Enabling work on an accepted decision: provider onboarding is decided and built (TKT-050, journey invite endpoint live), and an operator CLI is the standard tool for delivering those invites — but nothing is currently broken, no live caller is blocked, and there is no security/data-integrity consequence, so it sits below P0–P2. Matches the P3 given to the analogous operator tool TKT-315 | P4 (hardening with no exposure): rejected — this is new capability, not enforcement of an existing control; P2 (data-integrity risk in landed code): rejected — no landed code is at risk |
| 2026-11-06 | Status `draft`, not `open`: six open questions (Q1–Q6) must be answered before implementation | The brief and the ticket-clarity rule both forbid inventing contract decisions: the tenant-local target table (Q1), command path (Q2), provider identifier (Q3), ensure-vs-redeliver semantics (Q4), authorization (Q5), and audit (Q6) each change the implementation shape. A draft with the questions recorded is honest; an `open` ticket with invented answers is not | Cut as `open` with proposed values as decided: rejected — the proposed values above are explicitly contingent and re-pinned by Decision-log row once answered |
| 2026-11-06 | No schema change planned; migration-policy chain not triggered at cut time | Both candidate tables exist (`public.invitations` via `bun_repo.go:668`; `tenant.invitations` model at `tenant_identity.go:393-397`) and no new column/constraint is planned, so `docs/architecture/migration-policy.md` §1 (Go-first chain) is out of scope for the cut. Recorded here so implementation cannot silently hand-write SQL if it discovers a gap — it must stop and follow the chain | Assume a migration is needed: rejected — no evidence in the survey; inventing schema work would widen the slice without a decision |

## Acceptance criteria

<!-- Each AC carries its own mechanically checkable pass bar (exact command +
  expected exit/output). Bars that depend on an unanswered Open question are
  written against the proposed value and are re-pinned by Decision-log row
  when the question is answered — they are not satisfiable until then. -->

- [ ] AC1 — `cd apps/core && go test ./cmd/admin/... -count=1` → exit 0, all tests PASS (including the new `TestSendProviderInvite*` cases).
- [ ] AC2 — `cd apps/core && go vet ./cmd/admin/...` → exit 0, no findings.
- [ ] AC3 — `cd apps/core && gofmt -l cmd/admin/send_provider_invite.go cmd/admin/send_provider_invite_test.go cmd/admin/admin.go` (plus any other touched files, listed in `## Files touched`) → empty output, exit 0. Pre-existing gofmt dirt in untouched files (e.g. `b1_test.go`, recorded in TKT-315) is out of scope and recorded as a follow-up, not swept in.
- [ ] AC4 — `cd apps/core && go run ./cmd/admin tenant send-invite --help` (path per Q2) → exit 0, output contains `send-invite`, `--tenant-slug`, `--email`, and the production-delivery caveat text.
- [ ] AC5 — `cd apps/core && go test ./cmd/admin/ -run 'TestSendProviderInvite' -v -count=1` → exit 0; PASS lines include happy path (exactly one send, body contains the `/providers/invite/accept?token=` URL for the stored token, result carries no token/email), missing-tenant refusal, invalid-flag refusal, wrong-`--role` refusal (each asserting zero sends), decrypt-failure refusal, send-error failure, and nil-seam refusal.
- [ ] AC6 — `cd apps/core && go build ./cmd/admin/` → exit 0.
- [ ] AC7 — `node scripts/gate-ticket-uniqueness.mjs` (repo root) → exit 0, PASS (323 maps to exactly one non-lettered file).
- [ ] AC8 — `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, REGRESSION 0; `node scripts/gate-ticket-scope-clarity.mjs --quiet` → exit 0, REGRESSION 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```
<implementer pastes outputs at close, e.g.>
cd apps/core && go test ./cmd/admin/... -count=1   → exit 0 (ok ...)
cd apps/core && go vet ./cmd/admin/...             → exit 0, no findings
gofmt -l <touched files>                           → empty (exit 0)
cd apps/core && go run ./cmd/admin tenant send-invite --help → exit 0, shows Use/flags/examples
node scripts/gate-ticket-uniqueness.mjs            → exit 0, PASS
node scripts/gate-doc-integrity.mjs --quiet        → exit 0, REGRESSION 0
node scripts/gate-ticket-scope-clarity.mjs --quiet → exit 0, REGRESSION 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | (pending) testing | QA gate: `go test ./cmd/admin/... -coverprofile=coverage.out` + `go tool cover -func=coverage.out` | pending |
| — | (pending) QA | Static gate: `go vet ./cmd/admin/...` | pending |
| — | (pending) team lead | **Code review (QA stage) — grade <A\|A+>** | pending — per-criterion findings with evidence |
| — | (pending) devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | pending |
| — | (pending) team lead | Close verdict + commits: `<full SHA> <subject>` | pending — ACs x/y ticked, QA + doc integrity cited, Status → done |

## Files touched (TKT-323)

| Date | File | Change | Commit |
| ---- | ---- | ------ | ------ |
| 2026-11-06 | `docs/tickets/TKT-323-cli-provider-invite-sender.md` | This ticket (cut) | <SHA at commit> |
| 2026-11-06 | `docs/tickets/README.md` | Index row for TKT-323 | <SHA at commit> |
| 2026-11-06 | `docs/sessions/2026-11-06.md` | Session section appended at completion | <SHA at commit> |

## Risks / open questions

- **Q1 — What does "tenant-local" mean here?** Two candidate homes: (a) tenant-schema `tenant.invitations` (via `TenantDBOpener`, `tenant_identity_bun.go:60-70`; model exists, no writer exists — `tenant_identity.go:393-397`), or (b) `public.invitations` scoped by `tenant_id` under RLS (the journey path today, `bun_repo.go:668-705`). The CLI writes whichever Q1 selects; if (a), a tenant-scoped writer must be built (in-scope here or as a prereq child if it exceeds one lane). **Owner: user. Blocks implementation.**
- **Q2 — Command path and flags?** Proposed `admin tenant send-invite` with `--tenant-slug/--email/--role/--app-base-url` (see Implementation details). Confirm or rule an alternative (e.g. under `admin b1`). **Owner: user. Blocks implementation.**
- **Q3 — How is the provider identified?** Email alone (the journey endpoint takes `email` + `role`, `contracts_draft.go:220-223`), or email plus a provider id/slug that must resolve within the tenant? If an id, which table/column is authoritative? **Owner: user. Blocks implementation.**
- **Q4 — Ensure (create/reuse/regenerate) or re-deliver-only?** Proposed: ensure semantics mirroring TKT-315 (`send_invite.go:8-17`). Or fail-closed on missing/expired like TKT-315's original slice? **Owner: user. Blocks implementation.**
- **Q5 — Who may run this command?** The admin CLI is a DB-direct operator tool with no per-operator auth (same trust as `admin b1 grant`, `b1.go:1-10`); the journey HTTP path requires a tenant-bound bootstrap credential (`authorizeRow`, `service.go:210-228`). Confirm: any holder of CLI+DB access, or a named role/credential check in the CLI? **Owner: user. Blocks implementation.**
- **Q6 — Audit logging?** No audit logger is wired into `cmd/admin` today; TKT-315 deferred its audit layer as a follow-up. Should this ticket write an audit row per send, defer to the same follow-up, or record a named handoff? **Owner: user. Blocks implementation.**
- **Production delivery is silent today:** the default sender is the env-gated silent noop in production (`email.go:87-118`), so a prod CLI send "succeeds" (exit 0) while delivering nothing until real SMTP/SES transport lands on the journey seam. The CLI help states this; the ticket does not wire a real transport. Owner: journey email-delivery lane.
- **Legacy rows with NULL `encrypted_email` are unreachable:** the send boundary is fail-closed on missing ciphertext (`service.go:777-790`); a backfill-pending row reports "no send" and must be re-issued, not sent via a plaintext fallback. Recorded, not solved here.
- **Accept/send race:** an accept can consume the invitation between lookup and `Send`; the email then carries a dead token and the accept path denies generically. Harmless (no security consequence) — recorded, not solved; a `FOR UPDATE` transaction is not justified for a best-effort delivery tool (TKT-315 precedent).
