<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: admin b1 resend-invite CLI — re-deliver a pending b2.org_admin invite

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** in-progress
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** backend-dev (author/cutter); backend-dev (implementer); (pending) testing; (pending) QA; (pending) closer; backend-dev (implementer, reopened slice 2026-11-05); backend-dev (implementer, reopened slice 2026-11-05, b2 accept link fix)
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`

## Goal

An operator can re-deliver an existing, still-valid pending B1 first-admin invite (`public.pending_admin_invites`, role `b2.org_admin`) to its bound email by running `admin b1 resend-invite --tenant-slug <slug> --email <email>` from the admin CLI, reusing the row's existing bearer token and the journey email-delivery seam — with no new token store, no token rotation, and fail-closed refusal when the invite is missing, expired, or already accepted (destroyed).

## Reopen addendum (2026-11-05 — rename to send-invite + idempotent ensure)

This ticket is REOPENED (was `done` at close verdict 2026-11-05).
The original sections above are preserved verbatim for history; the
reopened slice SUPERSEDES the original Goal semantics as follows —
the command is renamed from `resend-invite` to `send-invite` and its
behaviour changes from re-deliver-only to idempotent ensure:

- Pending row exists and is not expired → REUSED: the existing token
  is re-delivered, no duplicate row is created (the `email_lookup`
  UNIQUE constraint is respected; the fresh insert carries
  `ON CONFLICT (email_lookup) DO NOTHING` so a lookup→insert race
  reuses the winner's row instead of failing).
- Pending row exists but is expired → the expired row is DELETED and
  replaced by a fresh invite (new crypto-random 32-byte token in the
  membership-token shape, expiry `now + 7d` mirroring the issuance
  door's `pendingInviteTTL`).
- No pending row (never issued, or already accepted — accepted rows
  are destroyed at accept) → a fresh invite is created.

Flags are unchanged (`--tenant-slug`, `--email`, `--app-base-url`).
Files `resend_invite.go` / `resend_invite_test.go` are renamed to
`send_invite.go` / `send_invite_test.go`; core symbols are renamed
(`newSendInviteCmd`, `runSendInvite`, `sendPendingInvite`,
`sendInviteOptions`, `sendInviteResult`, `sendQ*` constants); the
result gains a `Status` field (`created` / `reused` / `regenerated`)
and the stdout line becomes
`invite sent: tenant_slug=<slug> role=b2.org_admin status=<status> expires_at=<RFC3339>`.
No schema or migration change: the table, columns and UNIQUE
constraints already exist, so the migration-policy chain is not
triggered.

## Role option addendum (2026-11-05 — `--role` flag, b2-admin-only)

User ruling 2026-11-05: the send-invite CLI should have an option to
specify the invitee, but the invite is ONLY for b2 admins. This slice
supersedes the current hardcode in `apps/core/cmd/admin/send_invite.go`
(`sendInviteRole` const pinning `b2.org_admin`) as follows: `admin b1
send-invite` gains a `--role` flag (string, optional, default
`b2.org_admin`). The flag value is validated fail-closed against a
b2-admin-only allowlist containing exactly `{b2.org_admin}` before any
lookup, insert, seal, or send: any other value — including
`c.provider`, `c.consumer`, `c.independent`, `b1.platform_admin`, and
any unknown value — is refused with a non-zero exit, no pending row
written, and no email sent. The allowlist deliberately excludes
`b2.org_member` and `b2.org_viewer`: they are non-admin seats, and
admitting them would let this B1 first-admin tool mint non-admin
invites outside the user ruling. When `--role` is absent, behaviour is
unchanged from the current default (`b2.org_admin`).

## B2 accept link fix addendum (2026-11-05 — `/accept/invite` on the admin surface)

This ticket is REOPENED (was `done` at close verdict 2026-11-05, reopened
slice). The original sections above are preserved verbatim for history; the
reopened slice SUPERSEDES the email-body accept URL as follows — the
B2-admin invite email built by this CLI currently links to
`/providers/invite/accept` (`journey.DefaultInviteAcceptPath`, the TKT-050
provider path), but the invite is for b2 admins. The correct landing is
`/accept/invite` on the admin surface
(`apps/admin/src/app/accept/invite/page.tsx`, TKT-277e — verified present
2026-11-05; it serves `b2.org_admin` and the first-admin audiences). The
exact fix: the CLI builds the accept URL with the `/accept/invite` path;
the journey service provider flow (`apps/core/internal/journey/service.go`,
TKT-050 org-member invites) is untouched — this CLI's
`pending_admin_invites` flow must not reuse the provider path.

## Background / context

- User instruction 2026-11-05: "add admin cli cmd that resends invite to b2.admin then add the audit layer afterwards" — this slice is ONLY the resend CLI; the audit layer is a deferred follow-up (see Risks).
- B1-issued first-admin invites live platform-global in `public.pending_admin_invites` (`apps/core/internal/models/pending_admin_invite.go`), are consumed AND DESTROYED at accept (`apps/core/internal/authz/tenant_identity_bun.go` `deletePendingAdminInviteSQL`), and are accepted via `AcceptInvite` (`apps/core/internal/authz/tenant_invite.go`). There is no operator path today to re-send the invite email if the original delivery was lost.
- Delivery seam: `journey.EmailSender` + `journey.InviteAcceptURL` (`apps/core/internal/journey/email.go`); the journey service's SMTP boundary resolves recipients ONLY via `encrypted_email` + Transit decrypt, fail-closed on NULL (`apps/core/internal/journey/service.go` CreateInvitation). CLI precedent: `admin b1 grant` / `admin b1 mint-bootstrap` (`apps/core/cmd/admin/b1.go`, `mint_bootstrap.go`) — DB-direct operator posture, hermetic fake-DB tests (`b1_test.go`, `mint_bootstrap_test.go`).

## Scope

- In scope:
  - New cobra subcommand `admin b1 resend-invite` under `apps/core/cmd/admin/`, mirroring the `b1` group (`newB1Cmd` in `b1.go`): flags `--tenant-slug` (required), `--email` (required), `--app-base-url` (optional).
  - Lookup of the pending row by `(tenant_slug, email_lookup, role = 'b2.org_admin')` via the existing `b1DB` seam (`*pgx.Conn` satisfies it).
  - Recipient resolution at the send boundary only: `encrypted_email` decrypted via the OpenBao Transit `pii-email` key (same posture as the journey SMTP boundary); NULL/empty ciphertext or decrypt failure fails closed — never falls back to any plaintext column, never logs the plaintext.
  - Delivery through the existing `journey.EmailSender` seam (`journey.NewNoopEmailSenderFromEnv()` in production) with the body built by `journey.InviteAcceptURL`, mirroring the journey `CreateInvitation` subject/body shape.
  - Fail-closed refusal (no send) when: flags invalid, blind-index sealer unavailable/empty tag, no pending row (covers missing AND already-accepted, since accepted rows are destroyed), row expired (`expires_at <= now`), token empty, decrypt fails, or `Send` errors.
- Out of scope / non-goals:
  - Audit layer (audit rows for resend operations) — explicitly deferred to a follow-up ticket per the user instruction; see Risks.
  - Token rotation or expiry extension — re-issuance is owned by the B1 provisioning/sales door (`CreatePendingAdminInvite`); this ticket re-delivers, it does not re-issue.
  - Real SMTP/SES transport — owned by the journey email-delivery seam; this ticket only calls `Send` (in production today that is the env-gated noop/silent sender).
  - Invite accept/decline behaviour — owned by `AcceptInvite`/`DeclineInvite` (`tenant_invite.go`); untouched.
  - Schema or migration changes — none; the table and columns already exist (migration policy: no schema change, chain not triggered).

<!-- Scope boundary: for every consumed interface, which half is this ticket's
  and which half belongs to the owning ticket. -->

| Consumed interface | This ticket owns | Owning ticket/lane owns |
| ------------------ | ---------------- | ----------------------- |
| `public.pending_admin_invites` row + `b1DB` query seam | The `(tenant_slug, email_lookup, role)` lookup, expiry gate, and read of `token`/`encrypted_email`/`expires_at` for re-delivery | The invite-accept lane owns consume-and-destroy at accept; the B1 provisioning door owns `CreatePendingAdminInvite` (issuance/re-issuance) |
| `authz.BlindIndexer` (email → `email_lookup` tag) | Sealing `--email` to the tag before lookup, fail-closed when unavailable | The blind-index lane owns the HMAC tag derivation |
| Transit `pii-email` decrypt (`openbao.TransitClient.DecryptEmail`) | Decrypting `encrypted_email` at the send boundary only; never caching/logging plaintext | The OpenBao/Transit lane owns the key and client |
| `journey.EmailSender` + `journey.InviteAcceptURL` | Building the accept-URL body and calling `Send` once per resend | The journey email-delivery lane owns the sender implementations and transport |
| `AcceptInvite` / `AcceptPendingAdminInvite` | Nothing — not called, not modified | The invite-accept lane owns accept semantics |

## Implementation details

<!-- Details this ticket COMMITS TO — command name, flags, seams, output shape.
  A detail not fixed here is free to drift from the ACs; these are fixed. -->

- **Command path (fixed):** `admin b1 resend-invite` — child of the existing `b1` group alongside `grant` and `mint-bootstrap` (the pending table is B1-issued; the `tenant` group manages tenant schemas, not platform-global pending rows).
- **Flags (fixed):** `--tenant-slug` (string, required, non-empty after trim), `--email` (string, required, normalized via `authz.NormalizeEmail`, must contain `@`), `--app-base-url` (string, optional; empty → `CSPRNG_APP_BASE_URL` env → `journey.DefaultInviteAppBaseURL` via `journey.InviteAcceptURL`'s own fallback). No `--role` flag: the role is fixed to `b2.org_admin` (`authz.RoleOrgAdmin`) — a row with any other role is not resendable by this tool.
- **Lookup (fixed):** one query, explicit column list (never `SELECT *`):
  `SELECT id::text, tenant_slug, role, token, expires_at, encrypted_email FROM public.pending_admin_invites WHERE tenant_slug = $1 AND email_lookup = $2 AND role = $3`, with `$2` the blind-index tag of the folded email and `$3 = 'b2.org_admin'`. The query text is a package constant (`resendQPendingInvite`) so the test fake dispatches on the constant, mirroring `b1Q*`.
- **Seams (fixed):** core logic `resendPendingInvite(ctx, db b1DB, opts resendInviteOptions, blind authz.BlindIndexer, dec emailDecryptor, mail journey.EmailSender, now time.Time) (resendInviteResult, error)` where `emailDecryptor` is the local interface `{ DecryptEmail(ctx context.Context, ciphertext string) (string, error) }` satisfied by extending `b1TransitEncryptor` (b1.go) with a `DecryptEmail` method over its existing `*openbao.TransitClient`. `b1DB`, `authz.BlindIndexer`, and `journey.EmailSender` are reused unchanged. `now` is injected so expiry tests are deterministic; the handler passes `time.Now()`.
- **Send shape (fixed):** subject `"Invitation to join " + tenant_slug`; body mirrors the journey shape: `"You have been invited to join " + slug + " as b2.org_admin.\n\nAccept your invitation:\n" + acceptURL + "\n\nThis link expires on " + expires_at.RFC3339 + ".\n"`, where `acceptURL = journey.InviteAcceptURL(appBaseURL, token)`. Exactly one `Send` per successful resend; a `Send` error is a command failure (exit 1).
- **Output (fixed):** on success exactly one line to stdout: `invite resent: tenant_slug=<slug> role=b2.org_admin expires_at=<RFC3339>`. The token never appears in stdout/stderr (it appears ONLY inside the email body handed to `EmailSender`, same as the journey path); the recipient plaintext email never appears in stdout/stderr either. `resendInviteResult` carries only `{TenantSlug, Role, ExpiresAt}` — it has no token/email field, so the handler cannot print one.
- **Registration (fixed):** `newResendInviteCmd()` in new file `apps/core/cmd/admin/resend_invite.go`, added to the `b1` group via one `b1Cmd.AddCommand(newResendInviteCmd())` line in `newB1Cmd` (b1.go), and one line in the root `Long` help in `admin.go` listing `admin b1 resend-invite`. Handler uses `RunE` (mint-bootstrap idiom), returning errors instead of `os.Exit` so the wiring is testable.
- **No schema change:** migration policy chain (§1) is not triggered — no model, migration, or RLS change in this ticket.

## Plan

1. Cut this ticket + index row; record decisions (below).
2. Implement `apps/core/cmd/admin/resend_invite.go` (`newResendInviteCmd`, handler, `resendPendingInvite` core, query constant), extend `b1TransitEncryptor` with `DecryptEmail` (b1.go), register under `b1` (b1.go) + root help line (admin.go).
3. Hermetic tests `apps/core/cmd/admin/resend_invite_test.go` with fake `b1DB` (dispatching on `resendQPendingInvite`), stub sealer (reuse `stubB1Sealer`), fake decryptor, and fake `journey.EmailSender` capturing `(to, subject, body)`: happy path (one send, body contains `InviteAcceptURL` of the stored token, result carries no token), missing row, expired row, empty ciphertext, decrypt error, send error, nil seams, invalid flags, wrong-role row unreachable (query predicate), plus cobra wiring test that `b1 resend-invite --help` resolves.
4. Run `go test ./cmd/admin/...`, `go vet ./cmd/admin/...`, `gofmt -l cmd/admin/` from `apps/core`; record evidence in `## Verification` and `## Audit`.
5. Append session section to `docs/sessions/2026-11-05.md` stamped with the exact local time at completion; commit atomically with explicit pathspec and `Refs: TKT-315`.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./cmd/admin/... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./cmd/admin/...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-05 | Command lives under `admin b1` (`admin b1 resend-invite`), not under `admin tenant` | `public.pending_admin_invites` is platform-global and B1-issued (ADR-025:51); the `b1` group already holds the operator DB-direct tools (`grant`, `mint-bootstrap`), and the `tenant` group manages tenant schemas — a pending first-admin invite is not tenant-schema state | `admin tenant resend-invite`: rejected — implies tenant-scoped state and splits the B1 operator tools across two groups |
| 2026-11-05 | Resend re-delivers the SAME token; no rotation, no expiry extension | Resend is re-delivery of a lost email, not re-issuance: rotating would invalidate links already delivered and silently break the "same capability" property the accept path relies on; expiry extension would resurrect a capability past its operator-set lifetime. Both are re-issuance, owned by the B1 provisioning door (`CreatePendingAdminInvite`) | Rotate token on resend: rejected — invalidates outstanding delivered links, needs a new issuance contract; extend `expires_at`: rejected — operator-set lifetime is a security bound, not a delivery convenience |
| 2026-11-05 | Expired invite → fail closed, no send, no auto-renew | An expired first-admin capability must not be resurrected by a delivery tool; the operator re-issues via the provisioning door, which is where lifetime is decided | Auto-extend on resend: rejected — delivery tool quietly widening a security bound |
| 2026-11-05 | Missing row covers both "never issued" and "already accepted" | Accepted pending rows are DESTROYED at accept (`deletePendingAdminInviteSQL`), so an accepted invite is indistinguishable from a missing one at lookup — and that is exactly the fail-closed outcome (no send). No accepted-state column exists to check, and none is added (no schema change in this slice) | Add an `accepted_at` check: rejected — the column does not exist by design (consume-and-destroy), and adding it is a schema change outside this slice |
| 2026-11-05 | Recipient resolved ONLY via `encrypted_email` + Transit decrypt; NULL/empty ciphertext fails closed | Mirrors the journey SMTP boundary (TKT-128): plaintext must not be cached or logged, and there is no plaintext fallback — a row whose ciphertext is backfill-pending must not be emailed to an address read from a plaintext column | Use the row's plaintext `email` column: rejected — it bypasses the L3 ciphertext control and the journey boundary's fail-closed precedent |
| 2026-11-05 | Role fixed to `b2.org_admin` with no `--role` flag | The task targets the B2 org-admin seat; a flag would let an operator resend invites for roles this tool's contract does not cover (e.g. member invites live in tenant schemas, not this table). The `$3` predicate pins it in SQL | `--role` flag: rejected — widens the contract beyond the tasked seat and invites querying the wrong population |
| 2026-11-05 | Audit layer deferred to a follow-up ticket (not in this slice) | User instruction 2026-11-05 sequences it AFTER the resend CLI ("then add the audit layer afterwards"); bundling it here would widen the slice and delay the operator tool. Recorded in Risks as a named handoff | Include audit rows now: rejected — explicitly sequenced after this slice by the user; also the audit substrate is its own design surface |
| 2026-11-05 | AC3 bar superseded: scoped to this ticket's touched files | `gofmt -l cmd/admin/` is NOT empty at HEAD — `b1_test.go` is gofmt-dirty in the committed tree (zero working-tree diff, untouched by this lane). Holding this ticket to a directory-wide clean bar would either fail a true implementation or force a drive-by reformat of another lane's file. The bar is therefore scoped to the four files this ticket touches; the pre-existing dirt is recorded here as a follow-up, not swept into this commit | Directory-wide bar (original AC3): rejected — unsatisfiable without drive-by churn; format b1_test.go inside this commit: rejected — out-of-slice file, own commit/follow-up |
| 2026-11-05 | REOPENED: this done ticket is reopened for the send-invite rename + idempotent ensure slice (status done → in-progress, index mirrored) | The user correction 2026-11-05 directs reopening the existing ticket rather than cutting a new one, so no new TKT number exists and no TKT-317 was invented; the original done verdict and its AC1–AC7 evidence remain in history below and the reopened slice is proven by the new AC8–AC12 appended to the criteria list | Cut a new ticket: rejected — the user correction forbids inventing a new TKT number when the existing ticket covers resend-invite/send-invite |
| 2026-11-05 | Command renamed `resend-invite` → `send-invite` (files, cobra Use, help text, error prefixes, symbols, root help line in admin.go, b1.go registration) | The user asked for the simpler name; `resend` described a re-delivery-only tool that this slice supersedes — the tool now ensures an invite exists, so the old name misleads operators into expecting a missing/expired invite to fail | Keep `resend-invite` as an alias: rejected — two names for one operator tool is ambiguity, and no caller in the tree references the old name (verified by grep over apps/core) |
| 2026-11-05 | Idempotent ensure SUPERSEDES the original 're-issuance belongs to the B1 provisioning door' and 'expired → fail closed' decisions: live row reused as-is; expired row deleted then replaced; missing row (never issued / already accepted-and-destroyed) created fresh | The original contract forced operators into a second tool for the two shapes that dominate real use (invite never sent; invite expired) — an operator CLI that fails on both is not idempotent and not simple: one command that always leaves a live invite and delivers it matches the user's stated intent. Reuse still never rotates a live token and never extends a live expiry — the original no-rotation reasoning stands for the live path and is only superseded for expired/missing rows, where there is no live capability to protect | Keep fail-closed for missing/expired and point operators at CreatePendingAdminInvite: rejected — that door is not an operator CLI, and the reopen instruction explicitly requires create/reuse/regenerate semantics |
| 2026-11-05 | Fresh invite shape mirrors the issuance door exactly: same column list as insertPendingAdminInviteSQL (id, tenant_slug, email, email_lookup, encrypted_email, role, token, expires_at, created_by, created_at), 32-byte crypto-rand base64-raw-url token (membership newInvitationToken shape), expiry now+7d (pendingInviteTTL), encrypted_email sealed from the folded --email via the Transit pii-email key | Converging on the issuance door's shape keeps one invite-row contract: accept, peek, and any future audit read the same columns with the same semantics; inventing a second shape would fork the pending-invite contract across two writers | Write a minimal row (skip the plaintext email column or the ciphertext): rejected — email is NOT NULL and encrypted_email is the only recipient resolution the send path accepts (TKT-128 boundary), so both are mandatory |
| 2026-11-05 | Insert race handled by ON CONFLICT (email_lookup) DO NOTHING + re-lookup reuse, and expired-row replacement is delete-then-insert (not UPDATE in place) | email_lookup is UNIQUE platform-wide, so a concurrent send for the same (slug, email) can win between lookup and insert; DO NOTHING turns the loser into a reuse of the winner's live row instead of a unique-violation crash. Delete-then-insert (vs UPDATE token/expires_at in place) keeps row identity honest: the stale row's token dies with the row, and the new row is indistinguishable from a provisioning-door issuance | Plain INSERT without conflict handling: rejected — a duplicate-key error under concurrency, violating idempotency; UPDATE-in-place on expiry: rejected — silently mutates a capability row instead of issuing a fresh one, and masks the regeneration in audit |
| 2026-11-05 | Live-row degradation preserved: live row with empty encrypted_email, undecryptable ciphertext, or empty token still fails closed (no send, no regeneration) | Regeneration is only for expired/missing rows: a live row whose ciphertext is backfill-pending must not be silently re-sealed from the operator's --email because that would bypass the TKT-128 decrypt-boundary decision the original ticket recorded; an undeliverable live invite is an operator-visible error, not a silent rotation | Re-seal/replace a live-but-undeliverable row: rejected — rotates a live capability without an expiry trigger and bypasses the ciphertext control |
| 2026-11-05 | Add `--role` flag to `admin b1 send-invite` (default `b2.org_admin`), validated fail-closed against a b2-admin-only allowlist containing exactly `{b2.org_admin}`; all other values refused with non-zero exit, no row written, no send | User ruling 2026-11-05: the operator may specify the invitee, but the invite is ONLY for b2 admins. The flag makes the invitee explicit (default preserves current `sendInviteRole` behaviour) while the allowlist enforces the ruling mechanically — the smallest allowlist that satisfies it is the single admin role already hardcoded. `b2.org_member` and `b2.org_viewer` are deliberately NOT admitted: they are non-admin seats, so admitting them would let this B1 first-admin tool mint invites outside the ruling the flag exists to honour. Validation runs before any lookup/insert/seal/send so a refusal can never write a row or deliver mail | No flag (hardcoded `sendInviteRole` only): rejected — user explicitly directed an option to specify the invitee. Allowlist including `b2.org_member`/`b2.org_viewer`: rejected — non-admin roles, outside the "ONLY for b2 admins" ruling. Silent defaulting or coercing an unsupported role to `b2.org_admin`: rejected — an operator typo must fail loudly with no row written, not issue an invite for a role nobody asked for |
| 2026-11-05 | Email-skip slice: the fresh-invite insert writes the empty string to the plaintext `email` column ($2) instead of the folded plaintext address; recipient resolution is exclusively via `encrypted_email` plus the `email_lookup` sealed tag | Plaintext email must never be stored by this CLI: the empty string satisfies the column's NOT NULL constraint with no schema or migration change, so the migration-policy chain is not triggered, while `encrypted_email` (Transit-sealed from the folded --email) and `email_lookup` (blind-index tag) carry everything the send and accept flows need. This supersedes the earlier minimal-row rejection in the fresh-invite-shape row, which treated writing the plaintext column as mandatory; writing empty preserves NOT NULL without storing the address. The accept flow resolves the recipient from `encrypted_email` at the send boundary, never from `email`, so no behaviour is lost | Write the folded plaintext to `email`: rejected — stores exactly the PII this slice exists to keep out of the column. Write NULL: rejected — violates NOT NULL and would require a schema change. Drop the `email` column from the insert: rejected — breaks the NOT NULL column and the issuance-door column shape |
| 2026-11-05 | REOPENED: this done ticket is reopened for the b2 accept link fix slice (status done → in-progress, index mirrored) | The B2-admin invite email links to `/providers/invite/accept` (`journey.DefaultInviteAcceptPath`), which belongs to the TKT-050 provider path — the journey service's org-member invite flow (`apps/core/internal/journey/service.go`); the CLI's `pending_admin_invites` flow invites b2 admins, whose accept landing is `/accept/invite` on the admin surface (`apps/admin/src/app/accept/invite/page.tsx`, TKT-277e, verified present 2026-11-05, serving `b2.org_admin` and first-admin audiences). The CLI must build its accept URL with the `/accept/invite` path and must not reuse the provider path; the journey service provider flow is untouched | Cut a new ticket: rejected — same reopen precedent as the rename slice; the CLI send-invite flow already owns this email body. Change the journey `DefaultInviteAcceptPath` constant: rejected — that path is correct for TKT-050 provider org-member invites and changing it would break the provider flow |
| 2026-11-05 | App base URL for send-invite is tenant-derived from `public.tenants` at send time, not from `--app-base-url` / env / localhost fallback: resolve the origin from the tenant row — `subdomain` (unique, e.g. `acme`) joined with the configured base/brand domain via the same `slug.base_domain` pattern `DeriveTenancy` uses, using HTTPS in production, with `tenants.website` as fallback when set; keep `--app-base-url` only as an explicit operator override; fail closed (refuse to send, no localhost link) when the tenant row has neither a usable subdomain base nor a website and no override is given; the CLI query is updated to read `tenants` (explicit columns `subdomain`, `website`) alongside the pending-row lookup | The tenant record is the source of truth for where that tenant's accept link must point: deriving the origin at send time from the row already in the DB keeps the email link on the tenant's own subdomain/website instead of a global env value that can drift from the tenant record or silently fall back to localhost. `slug.base_domain` reuses the established tenancy pattern, HTTPS matches production, `website` only fills the when-set fallback, and `--app-base-url` survives solely as an explicit operator override; with neither source nor override, sending a localhost link would be wrong, so refusal is the only safe outcome | env/`--app-base-url` as primary source: rejected — drifts from the tenant record and can point one tenant's invite at another deployment's origin. Parse plaintext `website` as the origin by default: rejected — `website` is free-text and unreliable as a base URL (may lack scheme/host shape), so it is a fallback only, not the default derivation |

## Acceptance criteria

- [x] AC1 — `cd apps/core && go test ./cmd/admin/...` → exit 0, all tests PASS (including the new `TestResendInvite*` cases).
- [x] AC2 — `cd apps/core && go vet ./cmd/admin/...` → exit 0, no findings.
- [x] AC3 — `cd apps/core && gofmt -l cmd/admin/resend_invite.go cmd/admin/resend_invite_test.go cmd/admin/b1.go cmd/admin/admin.go` → empty output (exit 0). Bar scoped to touched files per the 2026-11-05 supersession decision row (`b1_test.go` is gofmt-dirty at HEAD, pre-existing, untouched).
- [x] AC4 — `cd apps/core && go run ./cmd/admin b1 resend-invite --help` → exit 0, output contains `resend-invite` and `--tenant-slug`.
- [x] AC5 — `cd apps/core && go test ./cmd/admin/ -run 'TestResendInvite' -v` → exit 0; PASS lines include happy-path (exactly one send, body contains the accept URL), missing-row refusal, expired refusal, decrypt-failure refusal, send-error failure, and nil-seam refusal — each asserting zero sends where refusal is required.
- [x] AC6 — `cd apps/core && go build ./cmd/admin/` → exit 0.
- [x] AC7 — `node scripts/gate-ticket-uniqueness.mjs` (repo root) → exit 0, PASS (315 maps to exactly one non-lettered file).
- [x] AC8 — `cd apps/core && go test ./cmd/admin/ -run 'TestSendInvite' -v -count=1` → exit 0; PASS lines include ReusesLiveInvite (status reused, stored token unchanged, exactly one row), CreatesFreshInvite (status created, expiry now+7d), AlreadyAcceptedCreatesFresh (destroyed row → created), RegeneratesExpiredInvite (status regenerated, stale token gone, one row), IdempotentAcrossRuns (created then reused, one row, identical bodies), and InsertRaceReusesWinner (status reused with the winner's token).
- [x] AC9 — `cd apps/core && go run ./cmd/admin b1 send-invite --help` → exit 0, output contains `send-invite` and `--tenant-slug`; `go run ./cmd/admin b1 resend-invite --help` → the old name no longer resolves.
- [x] AC10 — `cd apps/core && go test ./cmd/admin/... -count=1` → exit 0, all tests PASS; `go vet ./cmd/admin/...` → exit 0; `gofmt -l cmd/admin/send_invite.go cmd/admin/send_invite_test.go cmd/admin/b1.go cmd/admin/admin.go` → empty output.
- [x] AC11 — `node scripts/gate-doc-integrity.mjs` → exit 0, REGRESSION 0; `node scripts/gate-ticket-uniqueness.mjs` → exit 0 (315 still maps to exactly one non-lettered file).
- [x] AC12 — `cd apps/core && go run ./cmd/admin b1 send-invite --help` → exit 0, output contains `--role` with default `b2.org_admin`.
- [x] AC13 — `cd apps/core && go test ./cmd/admin/ -run 'TestSendInvite' -v -count=1` → exit 0; PASS lines include role cases: default/absent `--role` issues `b2.org_admin`, explicit `--role b2.org_admin` accepted, and each of `--role c.provider`, `--role c.consumer`, `--role c.independent`, `--role b1.platform_admin`, and an unknown `--role` value exits non-zero with zero rows written and zero sends.
- [x] AC14 — `cd apps/core && go test ./cmd/admin/... -count=1` → exit 0, all tests PASS; `go vet ./cmd/admin/...` → exit 0; `gofmt -l cmd/admin/send_invite.go cmd/admin/send_invite_test.go cmd/admin/b1.go cmd/admin/admin.go` → empty output.
- [ ] AC15 — `cd apps/core && go run ./cmd/admin b1 send-invite --help` → exit 0, output shows the admin accept path `/accept/invite` in the CLI email-body description, and the CLI email body built for a b2 invite contains `/accept/invite?token=` and does NOT contain `/providers/invite/accept`.
- [ ] AC16 — `cd apps/core && go test ./cmd/admin/ -run 'TestSendInvite' -v -count=1` → exit 0; a `TestSendInvite` case asserts the sent body contains `/accept/invite?token=` and does NOT contain `/providers/invite/accept`.
- [ ] AC17 — `cd apps/core && go test ./cmd/admin/... -count=1` → exit 0, all tests PASS; `go vet ./cmd/admin/...` → exit 0; `gofmt -l cmd/admin/send_invite.go cmd/admin/send_invite_test.go cmd/admin/b1.go cmd/admin/admin.go` → empty output.
- [ ] AC18 — `cd apps/core && go test ./cmd/admin/ -run 'TestSendInvite' -v -count=1` → exit 0; a `TestSendInvite` case where the tenant row provides subdomain/website asserts the email body uses that tenant-derived origin.
- [ ] AC19 — `cd apps/core && go test ./cmd/admin/ -run 'TestSendInvite' -v -count=1` → exit 0; a `TestSendInvite` case where the tenant row has neither a usable subdomain base nor a website and no `--app-base-url` override is given asserts a non-zero exit with zero sends.
- [ ] AC20 — `cd apps/core && go test ./cmd/admin/... -count=1` → exit 0, all tests PASS; `go vet ./cmd/admin/...` → exit 0; `gofmt -l cmd/admin/send_invite.go cmd/admin/send_invite_test.go cmd/admin/b1.go cmd/admin/admin.go` → empty output.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```
cd apps/core && go test ./cmd/admin/...           → exit 0 (ok github.com/csprng/core/cmd/admin 5.267s)
cd apps/core && go vet ./cmd/admin/...            → exit 0, no findings
cd apps/core && gofmt -l <touched files>          → empty (exit 0); directory-wide gofmt lists only pre-existing b1_test.go (untouched, zero diff)
cd apps/core && go run ./cmd/admin b1 resend-invite --help → exit 0, shows Use/flags/examples
cd apps/core && go test ./cmd/admin/ -run 'TestResendInvite' -v → exit 0, 12/12 PASS (HappyPath, MissingRow, WrongRoleUnreachable, Expired, EmptyCiphertext, DecryptError, SendError, NilSeams, InvalidOptions, EmptyToken, RoleMismatchDefense, CmdWiring)
cd apps/core && go build ./cmd/admin/             → exit 0
node scripts/gate-ticket-uniqueness.mjs           → exit 0, PASS (474 files, 307 unique IDs, 0 duplicates)
node scripts/gate-doc-integrity.mjs --quiet       → exit 0, REGRESSION 0 (HISTORICAL-DISCLOSED 287 reported, untouched) — run read-only as implementer evidence; final gate remains with devops-qa
node scripts/gate-ticket-scope-clarity.mjs        → exit 0, REGRESSION 0
cd apps/core && go test ./cmd/admin/ -run 'TestSendInvite' -v -count=1 → exit 0, 15/15 PASS (ReusesLiveInvite, CreatesFreshInvite, AlreadyAcceptedCreatesFresh, RegeneratesExpiredInvite, IdempotentAcrossRuns, InsertRaceReusesWinner, WrongRoleUnreachable, EmptyCiphertextLiveRow, DecryptError, SendError, NilSeams, InvalidOptions, EmptyTokenLiveRow, RoleMismatchDefense, CmdWiring)
cd apps/core && go test ./cmd/admin/... -count=1     → exit 0 (ok github.com/csprng/core/cmd/admin 6.484s)
cd apps/core && go vet ./cmd/admin/...               → exit 0, no findings
cd apps/core && go build ./cmd/admin/                → exit 0
cd apps/core && go run ./cmd/admin b1 send-invite --help    → exit 0, shows Use/flags/examples with send-invite semantics
cd apps/core && go run ./cmd/admin b1 resend-invite --help  → old name no longer resolves (prints b1 parent help)
cd apps/core && go run ./cmd/admin b1 send-invite --help     → exit 0, output contains `--role string  Invite role; only b2.org_admin is allowed (default b2.org_admin) (default "b2.org_admin")`
cd apps/core && go test ./cmd/admin/... -count=1          → exit 0 (ok github.com/csprng/core/cmd/admin 6.808s), 19/19 TestSendInvite PASS
cd apps/core && go test ./cmd/admin/ -run 'TestSendInvite' -v -count=1 → exit 0, 19/19 PASS incl. TestSendInviteInsertSkipsPlaintextEmail, TestSendInviteRoleDefaultAbsentAccepted, TestSendInviteRoleExplicitB2OrgAdminAccepted, TestSendInviteRoleRefused
cd apps/core && go vet ./cmd/admin/...                     → exit 0, no findings
gofmt -l cmd/admin/send_invite.go cmd/admin/send_invite_test.go cmd/admin/b1.go cmd/admin/admin.go → empty output (exit 0)
node scripts/gate-doc-integrity.mjs --quiet                → exit 0, REGRESSION 0
node scripts/gate-ticket-uniqueness.mjs                   → exit 0, PASS
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-05 | backend-dev | Implementation: `go test ./cmd/admin/...` + `go vet ./cmd/admin/...` | exit 0 / exit 0; 12 new TestResendInvite* cases PASS; doc-integrity + uniqueness + scope-clarity gates exit 0 read-only (final gates remain with QA/devops-qa) |
| 2026-11-05 | backend-dev | Landing commit: `9308a694b305dd1b587378bfbde7b909652f0ab0 feat(admin): add b1 resend-invite CLI for pending b2.org_admin invites` | 7 files, atomic, explicit pathspec, Refs: TKT-315; hooks green (atomic-commit, stamp gates, doc-integrity, scope-clarity) |
| 2026-11-05 | testing | QA gate: `go test ./cmd/admin/... -count=1 -coverprofile=cmd/admin/tmp/tkt315-coverage.out` (from `apps/core`) + `go tool cover -func=cmd/admin/tmp/tkt315-coverage.out`; AC bars AC1, AC3–AC7 re-run verbatim (AC2 `go vet` not run — QA lane) | PASS — exit 0 (`ok github.com/csprng/core/cmd/admin 7.305s`, coverage 61.2% of statements; `cover -func` total 63.0%); 41/41 PASS, 0 FAIL (verbose re-run, exit 0); `TestResendInvite*` 12/12 PASS (AC5 exit 0); `resend_invite.go`: `resendPendingInvite` 95.8%, `newResendInviteCmd` 100%, `validateResendInviteOptions` 100%; AC3 gofmt empty exit 0, AC4 help exit 0 (contains `resend-invite` + `--tenant-slug`), AC6 build exit 0, AC7 uniqueness PASS (474 files, 307 IDs, 0 dup, exit 0); coverage/log/build artifacts removed from `cmd/admin/tmp/` |
| 2026-11-05 | QA | Static gate: `go vet ./cmd/admin/...` + `gofmt -l cmd/admin/resend_invite.go cmd/admin/resend_invite_test.go cmd/admin/b1.go cmd/admin/admin.go` + `go tool staticcheck -checks SA1019 ./cmd/admin/...` (from `apps/core`) | PASS — `go vet` exit 0; `gofmt` exit 0 (empty output); `staticcheck SA1019` exit 0 (tool available locally, no install); no findings — no file:line findings in touched paths |
| — | (pending) QA | Static gate: `go vet ./cmd/admin/...` | pending |
| 2026-11-05 | backend-lead | **Code review (QA stage) — grade A (PASS, A floor)** | Preconditions hold for the graded artifact: `git status --short` on the four production paths (`resend_invite.go`, `resend_invite_test.go`, `b1.go`, `admin.go`) is empty; the only dirty ticket path is this ticket file's testing/QA Audit rows (evidence, not code). Landing commit `9308a694b305dd1b587378bfbde7b909652f0ab0` carries `Refs: TKT-315` (7 files). Toolchain re-run by reviewer: `go test ./cmd/admin/... -count=1` ok 4.844s, `go vet` exit 0, `gofmt -l` on touched files empty, `go tool staticcheck -checks SA1019 ./cmd/admin/...` exit 0, `go build ./cmd/admin/` exit 0. A Quality A — mirrors `mint_bootstrap.go` RunE/validate/blind-gate-before-dial pattern (`resend_invite.go:46-100` vs `mint_bootstrap.go:38-113`), explicit wrapped errors, no dead code. B Pragmatic A — 278+351 new lines, 16+1 touched, no drive-by, no speculative surface (no `--role` flag). C Secure A — fail-closed on every seam (`resend_invite.go:156-225`), role pinned in SQL `:110` plus Go defense `:190-192`, explicit column list, token only in email body `:217-222`, result struct carries no token/email `:130-136`, handler prints slug/role/expiry only `:97-98`; `DATABASE_URL` default `:240` mirrors siblings (`b1.go:100`, `mint_bootstrap.go:260`). D Production-grade A — test mode (in-memory fakes behind `b1DB`/`BlindIndexer`/`emailDecryptor`/`EmailSender` seams) exercised by 12 tests; prod mode uses the same real constructors as grant/mint behind overridable vars `:232-268`, env-configured, dev/prod sender gate in `internal/journey/email.go:87-96` (prod silent unless `CSPRNG_EMAIL_NOOP_FORCE=1`); prod delivery is deliberately noop until the journey lane lands transport — reason recorded in ticket Risks and help text, transport owned by the journey lane per the scope table, so not a D deduction. E Testability A — deterministic injected `now`, behavior assertions (exact-one-send, body contains `InviteAcceptURL`, no-leak checks); reviewer cover run: `resendPendingInvite` 95.8%, `newResendInviteCmd` 100%, `validateResendInviteOptions` 100%, package 61.2%. F Goal&Scope A — read-only (no INSERT/UPDATE/DELETE in `resend_invite.go`), same token, no rotation/expiry extension, no schema/accept changes, audit deferral honored. G Hygiene A — build/vet/staticcheck/gofmt clean on touched paths (executed); pre-existing `b1_test.go` gofmt dirt is untouched and recorded as follow-up. Ticket implementation-detail quality: A — fixed command/flags/SQL/seams/send-shape/output/registration all verified true of the tree (`:46-278`), scope boundary table holds per consumed interface, ACs executable and agreeing with the stated details. |
| — | (pending) devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | pending |
| 2026-11-05 | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` and `node scripts/gate-doc-integrity.mjs --quiet` | PASS — VERDICT: PASS, exit 0; REGRESSION=0, HISTORICAL-DISCLOSED=287, PLACEHOLDER=1, UNDATED=0; no findings naming TKT-315 |
| 2026-11-05 | backend-lead | Close verdict (team-lead close) | VERDICT: CLOSE — 100% ACs ticked (7/7, AC1–AC7; evidence in ## Verification and the testing/QA/code-review rows); landing commits with full SHAs: 9308a694b305dd1b587378bfbde7b909652f0ab0 feat(admin) 7 files Refs TKT-315, 2499b3d752929e354c48437b1a619c6a7ddbc64e SHA recorded in Files touched and Audit, 6f88c5f846d650d916ae4e3a7b36a809dc919699 pending cells restored; testing QA PASS (41/41, 12/12 resend, coverage 61.2%), QA static PASS (go vet, gofmt, staticcheck SA1019 exit 0), backend-lead code review grade A (PASS, A floor), devops-qa doc-integrity FINAL PASS (exit 0, REGRESSION=0); audit layer remains a deferred follow-up per Risks and Decision log and does not block close. Status flipped to done and index mirrored in this commit. Never pushed. |
| 2026-11-05 | backend-dev | Reopen: rename + idempotent ensure implemented; `go test ./cmd/admin/... -count=1` + `go vet ./cmd/admin/...` + `go build ./cmd/admin/` | exit 0 / exit 0 / exit 0; 15 TestSendInvite* cases PASS (AC8, AC10 evidence); help verified for send-invite and old-name removal (AC9); gates re-run read-only below — final QA gates remain with testing/QA/devops-qa |
| 2026-11-05 | backend-dev | Landing commit: 013ba493399d565c100b826e8ec6b570b4fd8441 `feat(admin): rename b1 resend-invite to idempotent send-invite` | Atomic commit with explicit pathspec and Refs: TKT-315; SHA appended to this row and Files touched once landed |
| 2026-11-05 | backend-lead | **Code review (QA stage) — grade A (PASS, A floor) for the role and email slices** | Preconditions hold for the graded artifact: `git status --short` scoped to `apps/core/cmd/admin/send_invite.go` and `apps/core/cmd/admin/send_invite_test.go` is empty; commits `f8a2a7bbc4ed3cea093e134a4467b877c94f214c` (role flag) and `1d0b9db09c30cd594acf5fa2048e373d0acb0ed7` (email skip) both carry `Refs: TKT-315` in the message body and touch only the two scoped files; toolchain re-run by reviewer from `apps/core`: `go test ./cmd/admin/... -count=1` exit 0, `go vet ./cmd/admin/...` exit 0, `gofmt -l cmd/admin/send_invite.go cmd/admin/send_invite_test.go` empty exit 0, `go tool staticcheck -checks SA1019 ./cmd/admin/...` exit 0. A Quality A — role validation is a single named helper `validatedSendInviteRole` (`send_invite.go:165-174`) called from both validation and the core path, explicit wrapped errors throughout, no dead code or debug leftovers in either diff. B Pragmatic A — two commits scoped to the two files only, no drive-by refactors; the role slice threads one validated value through lookup, insert and race-reuse rather than inventing a second role path. C Secure A — plaintext email is never stored: the insert writes the empty string as `$2` (`send_invite.go:402-404`) with the reasoning at `send_invite.go:140-151`, the sealed blind-index tag is the only lookup key (`send_invite.go:272-278`), the recipient is resolved only from `encrypted_email` decrypted at the send boundary (`send_invite.go:329-339`), the result struct carries no token or email (`send_invite.go:204-210`), and the token appears only inside the email body (`send_invite.go:344-350`); role refusal happens before any lookup, insert, seal or send (`send_invite.go:230-232` and `send_invite.go:267-270`). D Production-grade A — the slices change no seam or transport: the same in-memory-fake test mode behind `b1DB` exercised by the suite and the same real production constructors; prod delivery remains the recorded env-gated silent noop (reason in ticket Risks and help text at `send_invite.go:79-82`), not a deduction for these slices. E Testability A — deterministic injected `now`, role cases assert default, explicit accept, and seven refused values with zero rows and zero sends (`send_invite_test.go:552-611`), and the email skip is asserted both by a dedicated test and by the fake refusing any non-empty `$2` on every insert (`send_invite_test.go:76-95`, `send_invite_test.go:269-293`). F Goal and Scope A — the role addendum is met exactly: `--role` optional with default `b2.org_admin` (`send_invite.go:92`), allowlist exactly `{b2.org_admin}` excluding `b2.org_member` and `b2.org_viewer` (`send_invite.go:158-161`); the email slice meets the plaintext-never-stored requirement with no schema change per the new Decision log row. G Hygiene A — `gofmt`, `go vet` and `staticcheck SA1019` all clean on the touched package, no deprecated API introduced. AC boxes and Status deliberately not changed in this review commit |
| 2026-11-05 | backend-lead | Close verdict (team-lead close, reopened slice) | VERDICT: CLOSE — 100% ACs ticked (14/14, AC1–AC14; evidence in ## Verification and the testing/QA/code-review rows); landing commits: 9308a694b305dd1b587378bfbde7b909652f0ab0 feat(admin) original, 013ba493399d565c100b826e8ec6b570b4fd8441 rename to send-invite, f8a2a7bbc4ed3cea093e134a4467b877c94f214c --role flag, 1d0b9db09c30cd594acf5fa2048e373d0acb0ed7 plaintext-email skip, 6ab50f50 doc slice, e0518a54 review; backend-lead code review grade A (PASS, A floor, Audit row 2026-11-05); `go test ./cmd/admin/...` exit 0 with 19/19 TestSendInvite PASS, `go vet` exit 0, gofmt clean, help output contains `--role` with default `b2.org_admin`, InsertSkipsPlaintextEmail PASS, doc gate exit 0 REGRESSION 0, uniqueness exit 0. Status flipped to done and index mirrored in this commit. Never pushed. |

## Files touched (TKT-315)

| Date | File | Change | Commit |
| ---- | ---- | ------ | ------ |
| 2026-11-05 | `docs/tickets/TKT-315-admin-b1-resend-invite-cli.md` | This ticket | 9308a694b305dd1b587378bfbde7b909652f0ab0 |
| 2026-11-05 | `docs/tickets/README.md` | Index row for TKT-315 | 9308a694b305dd1b587378bfbde7b909652f0ab0 |
| 2026-11-05 | `apps/core/cmd/admin/resend_invite.go` | New: `admin b1 resend-invite` cobra command + `resendPendingInvite` core | 9308a694b305dd1b587378bfbde7b909652f0ab0 |
| 2026-11-05 | `apps/core/cmd/admin/resend_invite_test.go` | New: hermetic fake-DB/email-seam tests | 9308a694b305dd1b587378bfbde7b909652f0ab0 |
| 2026-11-05 | `apps/core/cmd/admin/b1.go` | Add `DecryptEmail` to `b1TransitEncryptor`; register `newResendInviteCmd()` under `b1` | 9308a694b305dd1b587378bfbde7b909652f0ab0 |
| 2026-11-05 | `apps/core/cmd/admin/admin.go` | Root help line for `admin b1 resend-invite` | 9308a694b305dd1b587378bfbde7b909652f0ab0 |
| 2026-11-05 | `docs/sessions/2026-11-05.md` | Session section appended at completion | 9308a694b305dd1b587378bfbde7b909652f0ab0 |
| 2026-11-05 | `apps/core/cmd/admin/send_invite.go` | Renamed from resend_invite.go: `admin b1 send-invite` cobra command + idempotent `sendPendingInvite` (reuse live / delete+replace expired / create missing, ON CONFLICT insert) | 013ba493399d565c100b826e8ec6b570b4fd8441 |
| 2026-11-05 | `apps/core/cmd/admin/send_invite_test.go` | Renamed from resend_invite_test.go: 15 hermetic TestSendInvite* cases incl. reuse/create/accepted/regenerate/idempotent-across-runs/insert-race | 013ba493399d565c100b826e8ec6b570b4fd8441 |
| 2026-11-05 | `apps/core/cmd/admin/b1.go` | Register newSendInviteCmd() under b1; send-invite error prefixes in DecryptEmail | 013ba493399d565c100b826e8ec6b570b4fd8441 |
| 2026-11-05 | `apps/core/cmd/admin/admin.go` | Root help line: admin b1 send-invite | 013ba493399d565c100b826e8ec6b570b4fd8441 |
| 2026-11-05 | `docs/tickets/TKT-315-admin-b1-resend-invite-cli.md` | Reopened (done → in-progress): addendum, decision-log rows, AC8–AC12, verification/audit/files-touched appends | 013ba493399d565c100b826e8ec6b570b4fd8441 |
| 2026-11-05 | `docs/tickets/README.md` | Index status mirrored done → in-progress for TKT-315 | 013ba493399d565c100b826e8ec6b570b4fd8441 |
| 2026-11-05 | `docs/sessions/2026-11-05.md` | Session section appended for the reopened slice | 013ba493399d565c100b826e8ec6b570b4fd8441 |

## Risks / open questions

- **Audit layer deferred (named handoff):** per user instruction 2026-11-05, the audit layer lands AFTER this slice in a follow-up ticket. Until then, resends are observable only via CLI stdout and the email sender's own output; the accept path's audit substrate is untouched. Owner: whoever cuts the follow-up; it must not retro-claim coverage of resends that happened before it.
- **Production delivery is silent today:** `journey.NewNoopEmailSenderFromEnv()` is `SilentEmailSender` in production (token-printing guard, TKT-099/TKT-070). A prod resend therefore "succeeds" (exit 0) while delivering nothing until the journey lane lands real SMTP/SES transport. The CLI help states this; the ticket does not wire a real transport.
- **Legacy rows with NULL `email_lookup` are unreachable:** lookup keys on the blind-index tag; a pending row issued before the tag column was backfilled will report "no pending invite" and must be re-issued via the provisioning door. No backfill in this slice.
- **Accept/send race:** an accept can destroy the row between lookup and `Send`; the email then carries a dead token and the accept path denies generically. Harmless (no security consequence) — recorded, not solved; a `FOR UPDATE` transaction is not justified for a best-effort re-delivery.
- **No per-operator attribution:** until the audit follow-up lands, there is no record of WHICH operator resent an invite. Accepted for this slice by the user's sequencing; flagged here so the follow-up is not treated as optional indefinitely.
