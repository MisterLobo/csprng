<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: admin b1 resend-invite CLI — re-deliver a pending b2.org_admin invite

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** in-progress
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** backend-dev (author/cutter); backend-dev (implementer); (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`

## Goal

An operator can re-deliver an existing, still-valid pending B1 first-admin invite (`public.pending_admin_invites`, role `b2.org_admin`) to its bound email by running `admin b1 resend-invite --tenant-slug <slug> --email <email>` from the admin CLI, reusing the row's existing bearer token and the journey email-delivery seam — with no new token store, no token rotation, and fail-closed refusal when the invite is missing, expired, or already accepted (destroyed).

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

## Acceptance criteria

- [x] AC1 — `cd apps/core && go test ./cmd/admin/...` → exit 0, all tests PASS (including the new `TestResendInvite*` cases).
- [x] AC2 — `cd apps/core && go vet ./cmd/admin/...` → exit 0, no findings.
- [x] AC3 — `cd apps/core && gofmt -l cmd/admin/resend_invite.go cmd/admin/resend_invite_test.go cmd/admin/b1.go cmd/admin/admin.go` → empty output (exit 0). Bar scoped to touched files per the 2026-11-05 supersession decision row (`b1_test.go` is gofmt-dirty at HEAD, pre-existing, untouched).
- [x] AC4 — `cd apps/core && go run ./cmd/admin b1 resend-invite --help` → exit 0, output contains `resend-invite` and `--tenant-slug`.
- [x] AC5 — `cd apps/core && go test ./cmd/admin/ -run 'TestResendInvite' -v` → exit 0; PASS lines include happy-path (exactly one send, body contains the accept URL), missing-row refusal, expired refusal, decrypt-failure refusal, send-error failure, and nil-seam refusal — each asserting zero sends where refusal is required.
- [x] AC6 — `cd apps/core && go build ./cmd/admin/` → exit 0.
- [x] AC7 — `node scripts/gate-ticket-uniqueness.mjs` (repo root) → exit 0, PASS (315 maps to exactly one non-lettered file).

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
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-05 | backend-dev | Implementation: `go test ./cmd/admin/...` + `go vet ./cmd/admin/...` | exit 0 / exit 0; 12 new TestResendInvite* cases PASS; doc-integrity + uniqueness + scope-clarity gates exit 0 read-only (final gates remain with QA/devops-qa) |
| 2026-11-05 | backend-dev | Landing commit: `9308a694b305dd1b587378bfbde7b909652f0ab0 feat(admin): add b1 resend-invite CLI for pending b2.org_admin invites` | 7 files, atomic, explicit pathspec, Refs: TKT-315; hooks green (atomic-commit, stamp gates, doc-integrity, scope-clarity) |
| — | (pending) testing | QA gate: scoped suite + coverage | 9308a694b305dd1b587378bfbde7b909652f0ab0 |
| — | (pending) QA | Static gate: `go vet ./cmd/admin/...` | 9308a694b305dd1b587378bfbde7b909652f0ab0 |
| — | (pending) backend-lead | **Code review (QA stage) — grade pending** | pending — seven criteria, `A` floor |
| — | (pending) devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | 9308a694b305dd1b587378bfbde7b909652f0ab0 |
| — | (pending) team lead | Close verdict + commits | 9308a694b305dd1b587378bfbde7b909652f0ab0 |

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

## Risks / open questions

- **Audit layer deferred (named handoff):** per user instruction 2026-11-05, the audit layer lands AFTER this slice in a follow-up ticket. Until then, resends are observable only via CLI stdout and the email sender's own output; the accept path's audit substrate is untouched. Owner: whoever cuts the follow-up; it must not retro-claim coverage of resends that happened before it.
- **Production delivery is silent today:** `journey.NewNoopEmailSenderFromEnv()` is `SilentEmailSender` in production (token-printing guard, TKT-099/TKT-070). A prod resend therefore "succeeds" (exit 0) while delivering nothing until the journey lane lands real SMTP/SES transport. The CLI help states this; the ticket does not wire a real transport.
- **Legacy rows with NULL `email_lookup` are unreachable:** lookup keys on the blind-index tag; a pending row issued before the tag column was backfilled will report "no pending invite" and must be re-issued via the provisioning door. No backfill in this slice.
- **Accept/send race:** an accept can destroy the row between lookup and `Send`; the email then carries a dead token and the accept path denies generically. Harmless (no security consequence) — recorded, not solved; a `FOR UPDATE` transaction is not justified for a best-effort re-delivery.
- **No per-operator attribution:** until the audit follow-up lands, there is no record of WHICH operator resent an invite. Accepted for this slice by the user's sequencing; flagged here so the follow-up is not treated as optional indefinitely.
