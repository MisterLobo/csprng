<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Pending-admin invite accept compares the bound email via the blind index

- **Type:** fix
- **Priority:** P1
- **Tags:** backend
- **Status:** draft
- **Responsible agent:** project-manager
- **Agents (lifecycle):** project-manager (author/cutter); (pending) implementer; (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-06
- **Linked sessions:** none — no session file covers this ticket's cutting

## Goal

Pending-admin invite accept (`AcceptPendingAdminInvite`) compares the bound email via the blind index (`email_lookup`), not the plaintext `row.Email` column — the CLI writes `email=""`, so the current `EqualFold(row.Email, boundEmail)` comparison always misses and every CLI-issued invite fails accept with `ErrInvitationNotFound`.

## Background / context

- B2 admin CLI `send-invite` seals the email (`encrypted_email`) and writes `email=""` to the plaintext column (`apps/core/cmd/admin/send_invite.go:167-172` region), while the blind-index tag `email_lookup` is written by the model from the sealed email (`pending_admin_invite.go` model `EmailLookup` field).
- Core `AcceptPendingAdminInvite` compares `EqualFold(row.Email, boundEmail)` (`apps/core/internal/authz/tenant_identity_bun.go:767`, `apps/core/internal/authz/tenant_identity.go:872/898`) — for CLI-shaped rows `row.Email` is empty, so the comparison fails.
- The decrypt path (`decryptPendingEmail` in `pending_admin_invite_grpc.go:124`) exists only at the gRPC boundary, not inside the accept transaction — the accept comparison cannot decrypt without Transit in the transaction.

## Scope

- In scope:
  - `AcceptPendingAdminInvite` — Bun store (`tenant_identity_bun.go:767`) and InMemory mirror (`tenant_identity.go:872/898`).
  - `BlindIndexer` wiring into `BunTenantIdentityStore` (construct the sealer where the store is built; no other store gains a sealer).
  - CLI-shaped test fixtures: rows with `email=""` and a populated `email_lookup` tag, exercising the accept path end to end.
- Out of scope / non-goals:
  - The CLI writer (`send_invite.go`) — it correctly writes `email=""`; untouched.
  - The email-sealing design (Transit `pii-email` key, ciphertext shape) — untouched.
  - The Ops adapter / token-store production adapter — untouched.
  - The `DeclineInvite` stub — separate ticket.
  - Adapter poll staleness — separate ticket.

<!-- Scope boundary: for every consumed interface, which half is this ticket's
  and which half belongs to the owning ticket. -->

| Consumed interface | This ticket owns | Owning ticket/lane owns |
| ------------------ | ---------------- | ----------------------- |
| `AcceptPendingAdminInvite` (Bun + InMemory) | Replacing the plaintext `EqualFold(row.Email, boundEmail)` comparison with the blind-index comparison; fail-closed on missing/unavailable tag | The authz lane owns the accept semantics beyond the comparison (token check, row destruction) |
| `authz.BlindIndexer` (`BlindIndexEmailLookup`) | Deriving the comparison tag from `NormalizeEmail(BoundEmail)` inside the accept path; nil/unavailable sealer fails closed | The blind-index lane owns the HMAC tag derivation and `NormalizeEmail` semantics |
| `public.pending_admin_invites` row (`email_lookup` column) | Reading `row.EmailLookup` as the comparison target; empty tag fails closed as a generic miss | The invite-issuance lane owns writing the tag (CLI `send-invite`, provisioning door) |
| `decryptPendingEmail` (`pending_admin_invite_grpc.go:124`) | Nothing — not called, not moved into the accept path | The gRPC boundary lane owns the decrypt-at-boundary seam |

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**
1. B2 admin CLI `send-invite` issues a pending invite (row written with `email=""`, sealed `encrypted_email`, populated `email_lookup` tag).
2. Ops view renders the invite OK.
3. Enroll OK.
4. Core `AcceptPendingAdminInvite` runs `EqualFold(row.Email="", boundEmail)` → no match → `ErrInvitationNotFound`.
5. Ops surfaces 404 `invite_not_found`.

**Expected:** accept succeeds for the bound email.
**Actual:** `ErrInvitationNotFound` → Ops 404 `invite_not_found`.
**Reproduces on:** investigation-verified path (files: `tenant_identity_bun.go:767`, `tenant_identity.go:872/898`, `send_invite.go:167-172`, `pending_admin_invite.go` model `EmailLookup` field, `decryptPendingEmail` `pending_admin_invite_grpc.go:124`).

**The fix** — `AcceptPendingAdminInvite` (Bun + InMemory mirrors): compare `BlindIndexer.BlindIndexEmailLookup(NormalizeEmail(BoundEmail))` against `row.EmailLookup` instead of `EqualFold(row.Email, boundEmail)`; fail closed (nil/unavailable tag, empty `EmailLookup` → generic miss, no oracle). Keep or drop the plaintext fallback per backfill state — check `email_lookup IS NULL` rows first and record the decision in the Decision log before implementing.

## Implementation details

- **Comparison (fixed):** `NormalizeEmail(BoundEmail)` → `BlindIndexer.BlindIndexEmailLookup(...)` → compare to `row.EmailLookup`. The tag derivation must match the CLI's tag derivation byte-for-byte (normalization is the single source: `authz.NormalizeEmail`).
- **Fail closed (fixed):** nil/unavailable `BlindIndexer` → generic miss; empty `row.EmailLookup` → generic miss; wrong tag → generic miss. No error variant distinguishes "no row" from "tag mismatch" (no oracle).
- **Plaintext fallback (decision recorded in Decision log):** keep or drop the `row.Email` fallback based on the `email_lookup IS NULL` backfill check — run the check first, record the result, then apply the rule. The decision row names the query and the outcome.
- **InMemory mirror (fixed):** same rule as the Bun store — blind-index comparison, same fail-closed shape. The mirror must not keep a plaintext-only path the Bun store drops.
- **Sealer wiring (fixed):** `BlindIndexer` is injected into `BunTenantIdentityStore` at construction (same constructor seam the blind-index lane owns); the store fails closed when it is nil.
- **No schema change:** the `email_lookup` column and the `EmailLookup` model field already exist; the migration-policy chain is not triggered.

## Plan

1. Cut this ticket + index row; record decisions (below).
2. Check `email_lookup IS NULL` rows; record the plaintext-fallback decision in the Decision log.
3. Implement: `AcceptPendingAdminInvite` blind-index comparison (Bun + InMemory mirrors), `BlindIndexer` wiring into `BunTenantIdentityStore`, CLI-shaped fixtures.
4. Run the scoped suite with coverage and `go vet`; record evidence in `## Verification` and `## Audit`.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. The fix touches authz, so the full review runs regardless of size.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | Compare via the blind index (`NormalizeEmail(BoundEmail)` → `BlindIndexEmailLookup` → `row.EmailLookup`), not via decrypting the row email inside accept | No Transit in the accept transaction — decrypt (`decryptPendingEmail`, `pending_admin_invite_grpc.go:124`) lives only at the gRPC boundary, and moving Transit into the store transaction widens the unit of work and the failure surface. The tag is already written by the CLI writer, so the comparison needs no new crypto surface. | Decrypt-in-accept: rejected — Transit inside the store transaction, and the decrypt seam is owned by the gRPC boundary lane. Restore plaintext `email` writes in the CLI: rejected — stores exactly the PII the sealed-column design keeps out. |

## Acceptance criteria

- [ ] AC1 — CLI-shaped row accept succeeds: a fixture row with `email=""` and a populated `email_lookup` tag accepts via the blind-index comparison. Bar: `cd apps/core && go test ./internal/authz/ -run TestAcceptPendingAdminInviteBlindIndex -count=1 -v 2>&1 | grep -F -- '--- PASS: TestAcceptPendingAdminInviteBlindIndex'` → exit 0, literal PASS line printed.
- [ ] AC2 — Wrong email is a generic miss: a fixture row accepted with a non-bound email returns `ErrInvitationNotFound` (no distinguishable variant). Bar: `cd apps/core && go test ./internal/authz/ -run TestAcceptPendingAdminInviteWrongEmailGenericMiss -count=1 -v 2>&1 | grep -F -- '--- PASS: TestAcceptPendingAdminInviteWrongEmailGenericMiss'` → exit 0, literal PASS line printed.
- [ ] AC3 — Tag-less row fails closed: a row with empty `email_lookup` returns the generic miss without calling the sealer into an oracle. Bar: `cd apps/core && go test ./internal/authz/ -run TestAcceptPendingAdminInviteTaglessFailsClosed -count=1 -v 2>&1 | grep -F -- '--- PASS: TestAcceptPendingAdminInviteTaglessFailsClosed'` → exit 0, literal PASS line printed.
- [ ] AC4 — `go vet` clean over the touched packages. Bar: `cd apps/core && go vet ./internal/authz/...` → exit 0, no findings.
- [ ] AC5 — Coverage ≥ 60% on the touched packages. Bar: `cd apps/core && go test ./internal/authz/... -coverprofile=coverage.out && go tool cover -func=coverage.out | grep -F 'total:'` → exit 0, total coverage line ≥ 60%.
- [ ] AC6 — Doc-integrity gate exit 0. Bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, REGRESSION 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-318)

| Date | File | Change | Commit |
| ---- | ---- | ------ | ------ |
| 2026-11-06 | `docs/tickets/TKT-318-pending-invite-accept-blind-index.md` | This ticket | pending |
| 2026-11-06 | `docs/tickets/README.md` | Index row for TKT-318 | pending |

## Risks / open questions

- **Normalization must match the CLI tag derivation byte-for-byte:** the accept-side `NormalizeEmail` + `BlindIndexEmailLookup` must produce exactly the tag the CLI writer stored. A mismatch is a silent generic miss, indistinguishable from a wrong email — the CLI-shaped fixture (AC1) exists to pin this.
- **Plaintext-fallback decision is open until the backfill check runs:** the Decision log records the `email_lookup IS NULL` check and its outcome before implementation; the check result, not preference, decides keep-vs-drop.
- **Known adjacents (not this ticket):** the `DeclineInvite` stub and adapter poll staleness / adapter resurrection are separate tickets; this fix does not touch them.
