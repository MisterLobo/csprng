<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Pending-admin invite accept compares the bound email via the blind index

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend
- **Status:** done
- **Responsible agent:** project-manager
- **Agents (lifecycle):** project-manager (author/cutter); (pending) implementer; (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-06
- **Linked sessions:** docs/sessions/2026-11-06.md (implementation lane section)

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
**Reproduces on:** HEAD `13107bc3` (verified `git log -1 --format=%h` at fix time); static code-path investigation only — no DB venue was used and no test run was made (deliverable absent at HEAD). Files: `tenant_identity_bun.go:767`, `tenant_identity.go:872/898`, `send_invite.go:167-172`, `pending_admin_invite.go` model `EmailLookup` field, `decryptPendingEmail` `pending_admin_invite_grpc.go:124`.

**The fix** — `AcceptPendingAdminInvite` (Bun + InMemory mirrors): compare `BlindIndexer.BlindIndexEmailLookup(NormalizeEmail(BoundEmail))` against `row.EmailLookup` instead of `EqualFold(row.Email, boundEmail)`; fail closed (nil/unavailable tag, empty `EmailLookup` → generic miss, no oracle). Keep or drop the plaintext fallback per backfill state — check `email_lookup IS NULL` rows first and record the decision in the Decision log before implementing.

## Implementation details

- **Comparison (fixed):** `NormalizeEmail(BoundEmail)` → `BlindIndexer.BlindIndexEmailLookup(...)` → compare to `row.EmailLookup`. The tag derivation must match the CLI's tag derivation byte-for-byte (normalization is the single source: `authz.NormalizeEmail`).
- **Fail closed (fixed):** nil/unavailable `BlindIndexer` → generic miss; empty `row.EmailLookup` → generic miss; wrong tag → generic miss. No error variant distinguishes "no row" from "tag mismatch" (no oracle).
- **Plaintext fallback (decision recorded in Decision log):** keep or drop the `row.Email` fallback based on the `email_lookup IS NULL` backfill check — run the check first, record the result, then apply the rule. The decision row names the query and the outcome.
- **InMemory mirror (fixed):** same rule as the Bun store — blind-index comparison, same fail-closed shape. The mirror must not keep a plaintext-only path the Bun store drops.
- **Sealer wiring (fixed):** field-injection precedent — `BunTenantIdentityStore` gains a `BlindIndex BlindIndexer` field (`tenant_identity_bun.go:480`), set post-construction by the wiring, exactly like `BunMembershipRepository.BlindIndex` (`bun_repo.go:82`), `BunUserDirectory.BlindIndex` (`enrollment_bun.go:141`), and `EnrollmentDeps.BlindIndex` (`enrollment.go:954`); `NewBunTenantIdentityStore` (`tenant_identity_bun.go:490`) keeps its `(db, openTenant)` signature and the store fails closed when `BlindIndex` is nil. InMemory mirror: `InMemoryTenantIdentityStore` gains the same `BlindIndex BlindIndexer` field (`tenant_identity.go:439`), set post-construction; fix sites are `ConsumePendingAdminInvite` (`tenant_identity.go:856`) and `AcceptPendingAdminInvite` (`tenant_identity.go:884`) — the ticket's earlier `:872/:898` citations verified at HEAD as `:856/:884`.
- **No schema change:** the `email_lookup` column and the `EmailLookup` model field already exist; the migration-policy chain is not triggered.

## Plan

1. Cut this ticket + index row; record decisions (below).
2. Check `email_lookup IS NULL` rows; record the plaintext-fallback decision in the Decision log.
3. Implement: `AcceptPendingAdminInvite` blind-index comparison (Bun + InMemory mirrors), `BlindIndexer` wiring into `BunTenantIdentityStore`, CLI-shaped fixtures.
4. Run the scoped suite with coverage and `go vet`; record evidence in `## Verification` and `## Audit`.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./internal/authz/ -count=1 -skip 'Live|Census' -coverprofile=coverage.out` from `apps/core`, then `go tool cover -func=coverage.out` with the AC5 awk ≥60% enforcement), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. The fix touches authz, so the full review runs regardless of size.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | Compare via the blind index (`NormalizeEmail(BoundEmail)` → `BlindIndexEmailLookup` → `row.EmailLookup`), not via decrypting the row email inside accept | No Transit in the accept transaction — decrypt (`decryptPendingEmail`, `pending_admin_invite_grpc.go:124`) lives only at the gRPC boundary, and moving Transit into the store transaction widens the unit of work and the failure surface. The tag is already written by the CLI writer, so the comparison needs no new crypto surface. | Decrypt-in-accept: rejected — Transit inside the store transaction, and the decrypt seam is owned by the gRPC boundary lane. Restore plaintext `email` writes in the CLI: rejected — stores exactly the PII the sealed-column design keeps out. |
| 2026-11-06 | Pass-1 technical lane: HOLD, grade B- | Both lanes converged on HOLD: the AC5 bar was grep-only (not fail-closed below 60%) and the sealer-wiring claim contradicted the tree (constructor seam vs the field-injection precedent). B- is the lowest acceptable grade; findings F1–F6 are the fix set. Append-only — pre-existing rows byte-identical. | Promoting as-is: rejected — bars must be executable and impl-detail boundaries true of the tree before dispatch. |
| 2026-11-06 | Pass-1 lifecycle lane: HOLD, grade B- | Lifecycle lane held on Type vocabulary (`fix` vs `bugfix`), on Status promotion riding in the fix commit, and on `Reproduces on:` missing a HEAD anchor. Same grade scale, same fix set F1–F6. | Separate promotion commit: rejected — promotion rides in the fix commit per procedure §6. |
| 2026-11-06 | F1 settled: Type `fix` → `bugfix` in the ticket header and the README Type cell | Bugfix tickets carry the reproduction + narrow-fix requirements this ticket already satisfies via its `## Reproduction` section; `bugfix` is the correct vocabulary. | Keep `fix`: rejected — vocabulary mismatch against the bugfix section this ticket carries. |
| 2026-11-06 | F2 settled: AC5 rescoped to `-short` unit-scope with mechanical ≥60% enforcement (`total:` line through awk, exit non-zero below); profile `coverage.out` (gitignored, removed after the run) | The venue-dependent census test (`memberships_census_bun_integration_test.go`) hard-fails without the Tilt Postgres venue on 5432, so a full-package bar is an environmental lottery, not a gate; `-short` scopes the run to unit tests, the awk bar fails closed below 60% and on a missing `total:` line, and the profile stays out of the repo. Plan step 5 mirrors the same command. | Grep-only `total:` line: rejected — exits 0 below 60%. Per-file FAIL attribution: rejected — the ruling chose short/unit-scope. `coverage.out` in-repo: rejected — binary-adjacent artifact must not land in the repo. |
| 2026-11-06 | F3 settled: `Reproduces on:` now names HEAD `13107bc3` (verified `git log -1 --format=%h`) and records no venue | The investigation was static code-path reading only — no DB venue was used and no test run was made (deliverable absent at HEAD); the record must say exactly that. | Claiming a venue: rejected — none was used. Leaving the anchor off: rejected — a bugfix reproduction without a commit anchor is not followable. |
| 2026-11-06 | F4 settled: sealer wiring corrected to the field-injection precedent, with InMemory wiring named | Verified by grep at HEAD: `BunMembershipRepository.BlindIndex` (`bun_repo.go:82`), `BunUserDirectory.BlindIndex` (`enrollment_bun.go:141`), `EnrollmentDeps.BlindIndex` (`enrollment.go:954`) are all fields set post-construction; `NewBunTenantIdentityStore` (`tenant_identity_bun.go:490`) sets only `DB`/`OpenTenant`. InMemory mirror gains the same field (`tenant_identity.go:439`); fix sites `ConsumePendingAdminInvite` (`:856`) and `AcceptPendingAdminInvite` (`:884`) — the ticket's earlier `:872/:898` citations verified stale against HEAD. | Constructor-seam claim: rejected — contradicted by all three precedents and by the constructor body. Keeping `:872/:898`: rejected — byte-verified stale at HEAD. |
| 2026-11-06 | F5 settled (confirmed, no text change): Plan step 2 backfill-check-before-implement ordering and the Decision-log recording requirement were already explicit | Confirmed present in Plan step 2, the plaintext-fallback Implementation-details bullet, the Repro `The fix` paragraph, and `## Risks`; the requirement to record the `email_lookup IS NULL` check outcome before implementing is already stated in four places. | Rewording: rejected — the requirement is explicit; a redundant edit adds churn without changing the obligation. |
| 2026-11-06 | F6 settled: Status `draft` → `open` in the ticket header and the README Status cell, in the same commit as the fixes | Promotion rides in the fix commit per procedure §6; the index mirror carries the same Status and the F1 Type change. | Separate promotion commit: rejected — splits the fix set from the verdict it answers. |
| 2026-11-06 | F2 corrected (supersedes the `-short` mechanism in the F2 row above): AC5 now unit-scopes with `-skip 'Live\|Census'` | Executed proof: under `-short` the census test still ran and failed on the venue role (`role "csprng_rls_test" does not exist`), so `-short` does not exclude the venue tests in this package (no `testing.Short` checks). `-skip 'Live\|Census'` names them mechanically — every live-venue test ends in `Live`, plus the `...Census...` census, grep-verified across the three `*_integration_test.go` files. Coverage total and awk enforcement unchanged. | Keeping `-short` as the mechanism: rejected — executed evidence shows the census under `-short`. `-run` inclusion list: rejected — fragile against new unit tests; `-skip` exclusion is additive-safe. |
| 2026-11-06 | PASS 2 FINAL ACCEPT - technical ACCEPT (grade B+), lifecycle ACCEPT (no blockers), promotion loop complete in 2 passes, Status open stands, next step backend-dev implementation | Both lanes ACCEPT on pass 2 on the pass-1 fix set F1-F6 as corrected; no blockers remain, so the promotion loop closes in 2 passes with Status open standing for backend-dev implementation. Append-only — pre-existing rows byte-identical. | Reopening the pass-1 fix set: rejected — both lanes ACCEPTed it. Holding for a third pass: rejected — no blockers remain. |
| 2026-11-06 | Backfill check (Plan step 2): KEEP the plaintext fallback for tag-less rows; the blind index is authoritative whenever row.EmailLookup is present | Check query named: SELECT id FROM public.pending_admin_invites WHERE email_lookup IS NULL. In-tree evidence only (no venue improvised, no DB state fabricated): migration 000026 creates email_lookup nullable UNIQUE and no later migration backfills pending_admin_invites; cmd/backfill-pii covers only public.users, public.invitations and opaque_records, not this table; CreatePendingAdminInvite writes the tag only when the caller sets EmailLookup (tenant_identity_bun.go:849-852, tenant_identity.go:975+) and no production caller in the tree sets it, while the CLI send-invite writes email empty with a tag. NULL-tag rows are therefore a designed reachable shape with no backfill, so dropping the fallback would orphan provisioning-door rows at accept. Fail-closed shape: tag present means blind-index only (nil indexer, indexer error, empty computed tag or mismatch all return ErrInvitationNotFound, no oracle); tag absent means the legacy EqualFold fallback, and a CLI-shaped tag-less row (email empty) still misses without invoking the sealer, which AC3 pins. | Drop the fallback: rejected, it orphans tag-less provisioning rows the tree shows are issuable. Query a live venue for the NULL count: rejected, the brief forbids improvising DB state and the tree evidence already decides the rule. |
| 2026-11-06 | QA-stage code review (backend-lead reviewer, not the implementer): grade A — all seven criteria A; verdict recorded in ## Audit | Preconditions held: code paths clean (git status --short over the five touched Go files + ticket file empty), implementation commit 357aa77c carries Refs: TKT-318 (plus follow-up a904144e for sessions), toolchain re-verified (go vet ./internal/authz/... ./internal/server/... exit 0; go build exit 0; gofmt -l empty; scoped staticcheck SA1019 on authz exit 0). A Quality: shared matchPendingInviteEmail (pii.go:300) mirrors the BunUserDirectory/BunMembershipRepository field-injection precedent, explicit fail-closed branches, no dead code. B Pragmatic: prod diff 37+16/3+23/1+8 lines confined to the accept path + one wiring field; no out-of-scope files. C Secure: tag present = blind-index only with constant-time compare, nil/error/empty all collapse to ErrInvitationNotFound (no oracle, no PII logging); tag-less legacy fallback retained per the recorded backfill decision. D Production-grade: two modes behind the BlindIndexer seam (InMemory no-infra store exercised by the suite; Bun prod store wired in enrollment_wiring.go:250), nil sealer fails closed in both. E Testability: five deterministic tests re-run PASS (AC1/AC2/AC3/nil-indexer/fallback), behaviour assertions on ErrInvitationNotFound + zero sealer calls. F Goal & Scope: CLI-shaped accept fixed at the cause (comparison, not decrypt-in-accept), CLI writer/sealing/Ops untouched per scope. G Hygiene: gofmt/vet clean scoped to touched paths; the single SA1019 hit (provider_embeddings_writer.go:187, untouched file) is recorded as a follow-up, not this ticket's finding. | Requested-changes: rejected — no criterion below A. |

## Acceptance criteria

- [x] AC1 — CLI-shaped row accept succeeds: a fixture row with `email=""` and a populated `email_lookup` tag accepts via the blind-index comparison. Bar: `cd apps/core && go test ./internal/authz/ -run TestAcceptPendingAdminInviteBlindIndex -count=1 -v 2>&1 | grep -F -- '--- PASS: TestAcceptPendingAdminInviteBlindIndex'` → exit 0, literal PASS line printed.
- [x] AC2 — Wrong email is a generic miss: a fixture row accepted with a non-bound email returns `ErrInvitationNotFound` (no distinguishable variant). Bar: `cd apps/core && go test ./internal/authz/ -run TestAcceptPendingAdminInviteWrongEmailGenericMiss -count=1 -v 2>&1 | grep -F -- '--- PASS: TestAcceptPendingAdminInviteWrongEmailGenericMiss'` → exit 0, literal PASS line printed.
- [x] AC3 — Tag-less row fails closed: a row with empty `email_lookup` returns the generic miss without calling the sealer into an oracle. Bar: `cd apps/core && go test ./internal/authz/ -run TestAcceptPendingAdminInviteTaglessFailsClosed -count=1 -v 2>&1 | grep -F -- '--- PASS: TestAcceptPendingAdminInviteTaglessFailsClosed'` → exit 0, literal PASS line printed.
- [x] AC4 — `go vet` clean over the touched packages. Bar: `cd apps/core && go vet ./internal/authz/...` → exit 0, no findings.
- [x] AC5 — Coverage ≥ 60% on the touched package, unit-scoped off the venue-dependent census/integration tests. Bar: `cd apps/core && go test ./internal/authz/ -count=1 -skip 'Live|Census' -coverprofile=coverage.out && go tool cover -func=coverage.out | awk '/^total:/ {gsub(/%/,"",$NF); ok=($NF+0>=60)} END {exit ok?0:1}'` → exit 0 only when the `total:` line reads ≥ 60%; any lower value or a missing `total:` line exits non-zero (fail-closed). `-skip 'Live|Census'` unit-scopes the run off the venue-dependent tests (every live-venue test in the package ends in `Live`, plus the `...Census...` census — verified by grep of `func Test` in the three `*_integration_test.go` files); `-short` alone does not exclude them (executed: the census ran under `-short` and failed on the venue role). The profile is `coverage.out` (gitignored; remove it after the run — it must never be committed).
- [x] AC6 — Doc-integrity gate exit 0. Bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, REGRESSION 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```
cd apps/core && go test ./internal/authz/ -run TestAcceptPendingAdminInviteBlindIndex -count=1 -v 2>&1 | grep -F -- '--- PASS: TestAcceptPendingAdminInviteBlindIndex'  → exit 0; --- PASS: TestAcceptPendingAdminInviteBlindIndex (0.00s)
cd apps/core && go test ./internal/authz/ -run TestAcceptPendingAdminInviteWrongEmailGenericMiss -count=1 -v 2>&1 | grep -F -- '--- PASS: TestAcceptPendingAdminInviteWrongEmailGenericMiss'  → exit 0; --- PASS: TestAcceptPendingAdminInviteWrongEmailGenericMiss (0.00s)
cd apps/core && go test ./internal/authz/ -run TestAcceptPendingAdminInviteTaglessFailsClosed -count=1 -v 2>&1 | grep -F -- '--- PASS: TestAcceptPendingAdminInviteTaglessFailsClosed'  → exit 0; --- PASS: TestAcceptPendingAdminInviteTaglessFailsClosed (0.00s)
cd apps/core && go vet ./internal/authz/...  → exit 0, no findings (also vet ./internal/server/... clean; go build ./... exit 0)
cd apps/core && go test ./internal/authz/ -count=1 -skip 'Live|Census' -coverprofile=coverage.out  → ok github.com/csprng/core/internal/authz 9.535s coverage: 71.6% of statements; awk bar exit 0; total: 71.6% ≥ 60%; coverage.out removed, never committed
gofmt -l on the five touched Go files  → no output (clean)
node scripts/gate-doc-integrity.mjs --quiet  → exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=288 PLACEHOLDER=1; VERDICT: PASS
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-06 | backend-lead | **Code review (QA stage) — grade A** | Preconditions: touched Go paths + ticket file clean (git status --short empty); impl commit 357aa77c05b549262c368462869a58deb6de1dd9 + follow-up a904144e965e7147f2482adb7840986c74b93561 both carry Refs: TKT-318; toolchain re-verified (go vet ./internal/authz/... ./internal/server/... exit 0, go build exit 0, gofmt -l empty, staticcheck SA1019 scoped to authz exit 0). A Quality: shared matchPendingInviteEmail (pii.go:300) follows the field-injection precedent, explicit branches, no dead code. B Pragmatic: prod diff confined to accept path + wiring, no out-of-scope files. C Secure: blind-index-only on tagged rows, constant-time compare, all misses collapse to ErrInvitationNotFound, no PII logs; tag-less fallback per recorded backfill decision. D Production-grade: InMemory (suite) + Bun (enrollment_wiring.go:250) behind BlindIndexer seam, nil sealer fails closed in both modes. E Testability: 5 tests re-run PASS (AC1/AC2/AC3 + nil-indexer + legacy fallback), behaviour assertions. F Goal & Scope: cause fixed (comparison via blind index), CLI writer/sealing/Ops untouched. G Hygiene: clean on touched paths; SA1019 hit in untouched server/provider_embeddings_writer.go:187 recorded as follow-up. |
| 2026-11-06 | backend-lead | Close verdict + commits: 357aa77c05b549262c368462869a58deb6de1dd9 fix(authz): pending invite accept via blind index; a904144e965e7147f2482adb7840986c74b93561 docs(sessions): record TKT-318 implementation evidence; a94fc787cab53ce556b383c2d02389ed921c1ae9 docs(tickets): record tkt-318 code review; e29e03197a1ec231264a743ff67ca407d145ca3d docs(tickets): record tkt-318 pass two accept | ACs 6/6 ticked with evidence (AC1-AC6); testing 5/5 targeted PASS re-verified + full unit-scope coverage 71.6% ≥ 60% (AC5 awk bar exit 0); QA static PASS (go vet ./internal/authz/... exit 0); code review grade A (backend-lead Audit row above); doc-integrity exit 0 REGRESSION=0 (re-run at close). Status open → done. |

## Files touched (TKT-318)

| Date | File | Change | Commit |
| ---- | ---- | ------ | ------ |
| 2026-11-06 | `docs/tickets/TKT-318-pending-invite-accept-blind-index.md` | This ticket | pending |
| 2026-11-06 | `docs/tickets/README.md` | Index row for TKT-318 | pending |
| 2026-11-06 | `apps/core/internal/authz/pii.go` | matchPendingInviteEmail shared comparison rule (blind index authoritative on tagged rows, legacy EqualFold fallback on tag-less rows) | this commit |
| 2026-11-06 | `apps/core/internal/authz/tenant_identity_bun.go` | BunTenantIdentityStore gains BlindIndex field; AcceptPendingAdminInvite compares via matchPendingInviteEmail | this commit |
| 2026-11-06 | `apps/core/internal/authz/tenant_identity.go` | InMemoryTenantIdentityStore gains BlindIndex field; Consume + Accept use matchPendingInviteEmail | this commit |
| 2026-11-06 | `apps/core/internal/server/enrollment_wiring.go` | tenantIdent.BlindIndex = blind field injection at construction | this commit |
| 2026-11-06 | `apps/core/internal/authz/tenant_identity_blindindex_test.go` | CLI-shaped fixtures: AC1 blind-index accept, AC2 wrong-email generic miss, AC3 tag-less fail-closed without sealer, nil-indexer fail-closed, legacy plaintext fallback pin | this commit |
| 2026-11-06 | `docs/sessions/2026-11-06.md` | Implementation-lane session section (follow-up docs commit: the shared session file held another lane's staged section at commit time, so this lane committed only its own paths) | follow-up commit |

## Risks / open questions

- **Normalization must match the CLI tag derivation byte-for-byte:** the accept-side `NormalizeEmail` + `BlindIndexEmailLookup` must produce exactly the tag the CLI writer stored. A mismatch is a silent generic miss, indistinguishable from a wrong email — the CLI-shaped fixture (AC1) exists to pin this.
- **Plaintext-fallback decision is open until the backfill check runs:** the Decision log records the `email_lookup IS NULL` check and its outcome before implementation; the check result, not preference, decides keep-vs-drop.
- **Known adjacents (not this ticket):** the `DeclineInvite` stub and adapter poll staleness / adapter resurrection are separate tickets; this fix does not touch them.
