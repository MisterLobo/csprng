<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-347b — Universal derivation on the read path: sha-first resolution with v5 legacy fallback (child of TKT-347)

> Child of [TKT-347](TKT-347-provider-journey-duplicate-tenant-user-rows.md) — the universal-derivation ruling recorded in its Decision log on 2026-11-10.

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, authz, security
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending — auth boundary; security may pin as reviewer at implementation); security (consulted — close review mandatory, pending)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`

## Goal

Both C-side login legs resolve email → tenant-user-id with the **sha derivation FIRST** and the **v5 anchor derivation as the legacy fallback ONLY for pre-existing rows**:

1. The `GetRecord` email arm — `authz.ResolveRecordEmailInChannel` and its chain (`TenantIdentityForEmailInChannel` in `apps/core/internal/authz/tenant_identity_email.go`, wired at `apps/core/internal/server/enrollment_wiring.go:802,844`).
2. `ExchangeAssertion` — `apps/core/internal/server/auth_grpc.go:150` (the `TenantIdentityInChannel` resolution + mint leg, `apps/core/internal/authz/mint.go:786`; the email-shaped branch at `mint.go:796-806`; the post-mint provider-side replacement at `auth_grpc.go:223-245`).

Plus the four production `DeriveTenantUserID` call sites classified in the Decision log (`tenant_identity_email.go:124` — this ticket flips; `enrollment.go:1464` — 347a's write path; `tenant_invite.go:436` — invite acceptance, out of scope; `journey_grpc.go:536` — tenant-assertion membership, fallback-kept, out of scope) and any infra-visible resolver touchpoint that reaches the email→id resolution (see `## Implementation details` for the enumeration rule — the implementer enumerates against HEAD, not from this list). `ResolveTenantChannelByEmail` does **not** exist in this tree and is removed from the enumeration.

Indistinguishability is preserved on **both branches**: unknown-email ≡ known-anchor-without-grant, byte-for-byte and at constant-time cost; fail-closed precedence; **no membership oracle**. This is the primary auth-boundary change of the ruling — the full seven-criterion security review at close is mandatory. After this ticket, rows written EITHER way (sha-bound by TKT-347a, or legacy v5) resolve correctly; both this ticket and [TKT-347a](TKT-347a-write-bind.md) must land for [TKT-347c](TKT-347c-backfill.md).

## Background / context

Verified against HEAD on 2026-11-10. The resolution chain today (both legs, one shape):

- `TenantIdentityForEmailInChannel` (`tenant_identity_email.go:79-150`): email → HMAC tag (`BlindIndexEmailLookup`, `:100`) → `LookupUserIDByBlindIndex` (anchor row; routing only; `:109`) → **v5 derive** `DeriveTenantUserID(anchorID, ch)` (`:124`) → `LookupIdentityByUserID(ch, tenantUserID)` (`:130`) → roles; empty roles or any miss collapses onto `ErrTenantIdentityNotFound` (`:146`), failures onto `ErrTenancyUnavailable` — a revoked/never-granted identity is indistinguishable from an unknown one, and an outage fails closed as UNAVAILABLE, never as "unknown".
- Callers: `ResolveRecordEmailInChannel` (`tenant_identity_email.go:174` — OPAQUE verifier served from the tenant's own `ident` table; dummy-found=false path at constant-time cost), wired in `enrollment_wiring.go:802` (and `:844` for the `ind_`-scope independent channel, via `independentChannelForEmail` in `internal/server/tenant_channel_wire.go:109`); `TenantIdentityInChannel` (`mint.go:786`) for email-shaped subs in `ExchangeAssertion`/`MintForAssertion`, with the TKT-335 derived-channel retry (`auth_grpc.go:219-223`) and the provider-side post-mint replacement (`auth_grpc.go:223-245`, `claimsHaveProviderSideRole` gate) hanging off the same resolution.
- The sha derivation already exists as the auto-release's single-sourced convergence key: `DeriveAutoReleaseUserID(tenantID, emailLookup string)` at `tenant_provider_identity.go:39-43`, read side at `TenantProviderIdentityForEmailInChannel` (`tenant_provider_identity.go:78`) with its `TenantRolesByUserIDStore` fallback memberships read — precisely because a sha-bound row carries NO ident row and the ident-keyed reads cannot see it.

The 2026-11-10 ruling consequence this ticket executes: resolution becomes uniform — email → HMAC tag → `sha256(tenant, tag)` → `ident.user_id` — with the anchor read OFF the sha branch for new rows; the v5 anchor derivation survives ONLY as the legacy fallback for pre-existing rows until TKT-347c re-keys them. The anchor's routing-only role (ADR-025 §6) is untouched on the fallback branch. ADR-025:105 pins the cross-tenant independence bar (same email in another tenant resolves independently).

## Scope

- In scope:
  - Sha-first resolution in `TenantIdentityForEmailInChannel` (or its successor used by both legs): tag → `DeriveAutoReleaseUserID(ch.TenantID.String(), tag)` → `LookupIdentityByUserID(ch, shaID)` FIRST. On miss, the v5 legacy branch runs ONLY as the fallback for pre-existing rows: anchor lookup (`LookupUserIDByBlindIndex`) → `DeriveTenantUserID(anchorID, ch)` → `LookupIdentityByUserID`. Both branches collapse onto the identical denial on every miss/failure shape (`ErrTenantIdentityNotFound` byte-identical from the caller's perspective; `ErrTenancyUnavailable` for transport faults only).
  - `ResolveRecordEmailInChannel`: unchanged contract to callers; gains the sha-first behavior through the shared resolver. Dummy/constant-time path retained.
  - `ExchangeAssertion` / mint leg: resolution via the shared sha-first resolver; the TKT-335 post-mint replacement is **reduced to a legacy-belt** — the `claimsHaveProviderSideRole` gate survives at `auth_grpc.go:223` but fires only for rows the v5 fallback resolved. Removal is not an accepted outcome at this pre-flight (AC6a requires the gate to survive with exit 0); the exact reason for the reduction is recorded in the Decision log. Silence is a rejection.
  - Enumerate and classify every production call site reaching the email→id resolution with the exact `-g '*.go'` command pinned in `## Implementation details`; the four `DeriveTenantUserID` sites are pre-classified there (only `tenant_identity_email.go:124` is flipped by this ticket). Also enumerate infra-visible touchpoints under a glob that resolves real files — `infrastructure/**/*.yaml` plus `Tiltfile` (there is **no** `docker-compose*.yml` in this tree) — and record the enumeration in the Decision log. A missed call site is a review-blocking finding.
  - Hermetic verification tests (bars (a)–(f) in `## Implementation details`); venue proof optional.
- Out of scope / non-goals:
  - Backfill/re-key of pre-existing v5 rows — [TKT-347c](TKT-347c-backfill.md).
  - The write-path binding change — [TKT-347a](TKT-347a-write-bind.md).
  - ADR text edits — [TKT-347d](TKT-347d-docs-residual-sync.md).
  - Any change to the B2 anchored regime, operator regime, invite acceptance, or founder seed paths.
  - No wire/proto/contract change; `PutRecordResponse` and the login envelope stay field-identical.

### Scope boundary (interfaces consumed)

| Interface / ticket | This ticket owns | Other ticket owns |
|---|---|---|
| `TenantIdentityForEmailInChannel` (shared resolver) | The sha-first + v5-fallback resolution rule; indistinguishability on both branches | TKT-347a owns NOTHING here; TKT-347c owns the DATA re-key |
| `ResolveRecordEmailInChannel` (OPAQUE verifier read) | Behavior via the shared resolver only | TKT-347a (write path) |
| `ExchangeAssertion` post-mint TKT-335 replacement | Reduce to legacy-belt OR remove with recorded reason | TKT-347a may have reduced it already — coordinate in the Decision log |
| v5 derivation `DeriveTenantUserID` | Read-path fallback use ONLY | TKT-347c (retires it for existing rows by re-keying); TKT-347a (write-path stop) |
| ADR-025 §6 / ADR-026:125 | Respect as pins; no edits | TKT-347d (pointer addenda) |

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. Enroll a fresh consumer via `/auth/register` (writes row B today, v5 id — pre-347a) or a fresh provider intake (writes row A today, sha id — no ident row).
2. Log in with the same email: the `GetRecord` email arm and/or `ExchangeAssertion` resolve email → id via the **v5 anchor derivation only**; a sha-bound row A (provider population) is invisible to the ident-keyed read — the TKT-335 post-mint replacement exists precisely to compensate for that blindness.
3. Consequences today: (i) two code paths carry the resolution (ident-keyed v5 + mint-hop replacement); (ii) a sha-bound direct ident resolution cannot happen even after TKT-347a lands a sha write; (iii) the TKT-335 replacement mints `sub = row A` only as a special case, so the consumer population keeps an id no resolution path can derive uniformly.

**Expected:** email → tag → `DeriveAutoReleaseUserID` → `ident.user_id` resolves the sha-bound identity directly on BOTH legs; the v5 anchor derivation runs only as a legacy fallback for pre-existing rows; unknown-email ≡ known-anchor-without-grant on both branches; the minted roles are read from memberships for the resolved id (`c.consumer` for consumer, `c.independent` for provider-intake) with a digest identical to today's TKT-335 outcome.

**Actual:** resolution is v5-only on the direct path; sha-bound rows are invisible without the mint-hop special case; after TKT-347a the write path produces sha-bound rows the read path cannot find.

**Reproduces on:** HEAD on 2026-11-10 (citations above); live ggwp dual-row evidence recorded on [TKT-347](TKT-347-provider-journey-duplicate-tenant-user-rows.md); TKT-335 §Live re-diagnosis.

**The fix** — steps taken, with `file:line`: rework `TenantIdentityForEmailInChannel` (`tenant_identity_email.go:79-150`) into sha-first + v5-fallback with identical failure collapses; keep `ResolveRecordEmailInChannel`'s dummy path constant-time; route `ExchangeAssertion` through the same resolver; reduce the TKT-335 replacement to legacy-belt (`auth_grpc.go:223-245`, gate survives) with the reason recorded; flip the one resolver call site this ticket owns (`tenant_identity_email.go:124`) and leave the three pre-classified out-of-scope sites untouched. The change sits on the auth boundary — the close carries the **full seven-criterion security review, A floor** (mandatory regardless of size). No implementation lands before the draft pre-flight loop accepts.

## Implementation details

- **Resolution order (the contract):** `email → NormalizeEmail → HMAC tag (BlindIndexEmailLookup) → DERIVE-SHA` where `shaID = DeriveAutoReleaseUserID(ch.TenantID.String(), tag)` → `store.LookupIdentityByUserID(ch, shaID)`. On `ErrTenantIdentityNotFound` from the sha branch ONLY: `anchor lookup (LookupUserIDByBlindIndex) → v5ID = DeriveTenantUserID(anchorID, ch) → LookupIdentityByUserID(ch, v5ID)`. On any transport failure at ANY step: `ErrTenancyUnavailable` (fail closed, never "unknown"). On total miss (neither branch finds an ident with active roles, or the anchor is absent): `ErrTenantIdentityNotFound` — identical to today's denial on every axis the caller can observe (sentinel, dummy bytes, timing shape).
- **The sha branch never consults the anchor.** The tag suffices; the anchor lookup runs only on the fallback. This is the "anchor read drops off the auth path on the sha branch" clause of the ruling.
- **Indistinguishability requirements (both branches, load-bearing):**
  - unknown email ≡ known anchor without an active grant in THIS tenant — same sentinel, same dummy `(found=false, no bytes, no tenant)` shape from `ResolveRecordEmailInChannel`, same constant-time cost profile;
  - a revoked/empty-roles identity ≡ no identity ≡ unknown email;
  - transport failure ≠ not-found, ever — outages fail as UNAVAILABLE;
  - no branch may reveal WHICH branch resolved the id (no telemetry, log, or error distinguishing sha-vs-v5 success to the caller);
  - the fallback's extra lookup happens only after the sha miss and must not widen the timing oracle beyond the documented class (the anchor lookup already happens on every C-side email resolution today; the fallback is the same shape).
- **Mint roles (bar (e)):** the roles minted for the resolved id are read from memberships for THAT id — `c.consumer` for the consumer population, `c.independent` for provider-intake — with the token digest identical to today's TKT-335 outcome; `TestAutoReleasedProviderMintReplacesConsumerMint` and `TestIndependentEmailLogsInEndToEnd` (`apps/core/internal/server/independent_login_test.go:36,128`) MUST stay green (they pin the digest class, not just PASS/FAIL).
- **TKT-335 post-mint replacement (bar (f)):** either reduced to explicit legacy-belt coverage (it fires only when resolution took the v5 fallback and the replacement adds provider-side roles for that id — sha-resolved rows already ride the shared resolver and need no belt), or removed; the reason is recorded as a Decision row. A silent deletion is a rejection.
- **Call-site enumeration rule (runnable; `-g` not `--include`):** at implementation time, `cd apps/core && rg -n -g '*.go' 'DeriveTenantUserID|ResolveRecordEmailInChannel|TenantIdentityForEmailInChannel|TenantIdentityInChannel|independentChannelForEmail|TenantProviderIdentityForEmailInChannel' internal/authz internal/server` is the enumeration — 82 hits at HEAD 26fe8a5a3, exit 0. Every hit is classified (sha-first flip / fallback-kept / unrelated) and recorded in the Decision log; the four production `DeriveTenantUserID` sites are pre-classified in the Decision log dated 2026-11-24. `ResolveTenantChannelByEmail` does not exist in this tree and is not enumerated.
- **Infra touchpoint enumeration (real glob, non-vacuous):** `rg --files -g '*.yaml' infrastructure | wc -l` resolves 67 real files at HEAD (exit 0, ≥ 1 required); there is no `docker-compose*.yml` anywhere in the tree. The content scan `rg -n -g '*.yaml' -e 'resolver' -e 'email' -e 'ident' infrastructure Tiltfile` prints the touchpoints (0 at HEAD) and its output — including an honest zero — is recorded in the Decision log. Never redirect a no-match away with `2>/dev/null`.
- **Order:** this ticket may land BEFORE or AFTER [TKT-347a](TKT-347a-write-bind.md); the resolver reads correctly against rows written either way (fallback). Both must land for [TKT-347c](TKT-347c-backfill.md). Parallel-by-default with 347a; no interlock on code, only on 347c.
- **Venue:** hermetic tests are the bar; pgtest 15432 optional and probed first. Never 5432.
- **Verification bars (draft bars pinned at pre-flight; final names + counts pinned there):**
  - (a) sha-resolved fresh enroll mints/verifies: placeholder `TestShaFirstFreshEnrollmentResolvesAndMints`;
  - (b) legacy v5 row mints/verifies unchanged: placeholder `TestLegacyV5RowStillResolvesAndMints`;
  - (c) same email in another tenant resolves independently (ADR-025:105): placeholder `TestSameEmailOtherTenantResolvesIndependently`;
  - (d) unknown email indistinguishable from anchor-without-grant byte-for-byte: placeholder `TestUnknownEmailMatchesAnchorWithoutGrantByteForByte`;
  - (e) mint roles for the resolved id match the TKT-335 outcome digest: placeholder `TestMintReadsResolvedIDMembershipsDigest` + `TestAutoReleasedProviderMintReplacesConsumerMint` + `TestIndependentEmailLogsInEndToEnd` all green;
  - (f) TKT-335 replacement reduced to legacy-belt with a recorded reason: `rg -n 'claimsHaveProviderSideRole' apps/core/internal/server/auth_grpc.go` exits 0 (1 hit at HEAD) and the Decision log carries the exact token `TKT-335 post-mint replacement reduced to legacy-belt` (1 hit at close).
  - **Run bars (vacuity-guarded, positive pass counts):** each name below is pinned as the final test name the implementer creates; a zero-match run exits 1, never green.
    - (a) `cd apps/core && set -o pipefail && go test ./internal/server/ ./internal/authz/ -run '^TestShaFirstFreshEnrollmentResolvesAndMints$' -count=1 -v 2>&1 | grep -c -- '--- PASS'` → `1`
    - (b) `cd apps/core && set -o pipefail && go test ./internal/server/ ./internal/authz/ -run '^TestLegacyV5RowStillResolvesAndMints$' -count=1 -v 2>&1 | grep -c -- '--- PASS'` → `1`
    - (c) `cd apps/core && set -o pipefail && go test ./internal/authz/ -run '^TestSameEmailOtherTenantResolvesIndependently$' -count=1 -v 2>&1 | grep -c -- '--- PASS'` → `1`
    - (d) `cd apps/core && set -o pipefail && go test ./internal/server/ ./internal/authz/ -run '^TestUnknownEmailMatchesAnchorWithoutGrantByteForByte$' -count=1 -v 2>&1 | grep -c -- '--- PASS'` → `1`
    - (e) `cd apps/core && set -o pipefail && go test ./internal/server/ -run '^(TestAutoReleasedProviderMintReplacesConsumerMint|TestIndependentEmailLogsInEndToEnd|TestMintReadsResolvedIDMembershipsDigest)$' -count=1 -v 2>&1 | grep -c -- '--- PASS'` → `3` (the two existing TKT-335 tests plus the new implementer-created test).

## Prerequisites

- Venue (optional): pgtest scratch Postgres 15432, probed open; never 5432.
- Reviewer pinned at implementation time: backend-lead OR security performs the close security review (auth boundary) — whoever is pinned, the author never reviews.
- Promotion pre-flight loop runs before dispatch; ACs are not tickable until it accepts.

## Plan

1. **PM cut** (this slice): file this ticket, mirror parent map/index/session, gates green, one atomic commit `Refs: TKT-347`. No code.
2. **Promotion pre-flight** on this draft (two read-only lanes, fix→re-review, max 10 passes); pin final test names + pass counts; set the reviewer (backend-lead or security).
3. **Implement** the sha-first + v5-fallback resolver; flip enumerated call sites; record the enumeration + the (f) outcome in the Decision log in the same change as the landing commit(s).
4. **Handoff** line appended to the parent subticket map in the same commit as close evidence (next: [TKT-347c](TKT-347c-backfill.md) once both 347a/347b are closed).
5. QA gate (owner: testing + QA agents + team lead): run the scoped suite with coverage (`cd apps/core && go test ./internal/server/ ./internal/authz/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), static analysis (`go vet ./internal/server/ ./internal/authz/`), and **have the team lead (or the pinned security reviewer) perform the code review** — seven criteria, `A` floor, grade + per-criterion findings in `## Audit`; **mandatory at close (auth boundary)**.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit`; flip `Status` and mirror the README index row in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-10 | Cut TKT-347b as the **read-path** child of TKT-347: sha-first resolution with the v5 anchor derivation as the legacy fallback ONLY for pre-existing rows; both login legs (`GetRecord` email arm + `ExchangeAssertion`) plus enumerated resolver call sites; indistinguishability preserved on both branches; full security review at close | The 2026-11-10 ruling makes resolution uniform (email → tag → sha256 → ident.user_id) but existing rows are v5-bound, so a hard flip orphans them — the fallback is the ruling's own "legacy/migration fallback" clause, and it keeps this ticket landable independent of TKT-347a and before TKT-347c. One lane for the read path so the indistinguishability/no-oracle bars — the primary auth-boundary properties — get their own security review instead of riding a two-purpose diff. Lettered child per the family convention; auth-boundary class → full review mandatory. | Big-bang resolver replacement (no fallback) — rejected: pre-347c it orphans every existing v5-bound identity (login outage for the landed population). Keeping v5 first and sha as "new-role" fallback — rejected: inverts the ruling (sha is the canonical derivation; v5 is legacy), doubles the anchor read for new rows, and enshrines the two-derivation state the ruling retires. Folding into TKT-347a — rejected: one ticket = one lane; the write binding and the auth-boundary read path carry different risk classes and different reviewers. Widening `TenantIdentityForEmailInChannel` callers' contract instead of fixing resolution — rejected: the TKT-335 evidence shows resolver-widening-for-one-population is how the mint-hop special case accreted. |
| 2026-11-24 | Promotion pre-flight pass 1 verdict: HOLD (both read-only lanes). Technical lane graded implementation details C+ (below the B− floor); lifecycle lane HOLD. | Same two-lane pass at HEAD 378d1a335; all load-bearing blockers re-verified by the Supervisor. The contract itself (resolution order, indistinguishability axioms, mint role source, ordering versus 347a) graded A−; the AC-bar layer and stale citations set C+. | ACCEPT rejected: placeholder-named test bars pass with zero tests, and the enumeration command is un-runnable as written. |
| 2026-11-24 | SETTLED R1 — 347b AC1 through AC4 and AC5 third name: pin real test names at pre-flight, require a positive pass-line count, and exit non-zero when zero tests match. | Re-verified: each placeholder run exited 0 with `testing: warning: no tests to run`; AC5 produced 2 PASS lines against three names, with its count still unpinned. | Rejected: accepting exit 0 as a pass — it proves the deliverable is absent, not present. |
| 2026-11-24 | SETTLED R2 — 347b AC7: replace rg --include with the -g form, locate the real compose files, and give the classification table an exact command. | Re-verified: `rg ... --include='*.go'` errors with unrecognized flag; the -g form returns 48 hits for DeriveTenantUserID alone. The compose glob matched nothing and the redirect made it silently vacuous. | Rejected: keeping the broken CLI form — the enumeration is a close bar and must be executable. |
| 2026-11-24 | SETTLED R3 — 347b AC6: split into two single-outcome boxes, one for the surviving code shape and one for the Decision-log row with an exact command. | The current box joins an rg check with a prose assertion that has no command; only the first half is checkable. | Rejected: one compound box — section 3a forbids it. |
| 2026-11-24 | SETTLED R4 — 347b AC5: pin the exact pass count at pre-flight. | With three names and two existing tests, an unpinned count lets a partial bar pass. | Rejected: leaving 'count pinned at pre-flight' unresolved when pre-flight is now running. |
| 2026-11-24 | SETTLED R5 — 347b: re-verify and correct stale or nonexistent citations against HEAD 378d1a335. | Resolver definition is at 79 not 77, BlindIndexEmailLookup at 100 not 108, LookupUserIDByBlindIndex at 109 not 112, enrollment_wiring.go wiring at 802 and 844 not 779 and 821, independentChannelForEmail lives in internal/server/tenant_channel_wire.go, and ResolveTenantChannelByEmail does not exist in the tree. | Rejected: treating nonexistent symbols as deliverable-absent — an implementer cannot open them. |
| 2026-11-24 | SETTLED R6 — 347b AC8: add an exact grep scoped to the Audit table with the owner and grade tokens. | Re-verified that the only grade A occurrence is the AC's own line 135, so the current phrasing can tick while no Audit row exists. | Rejected: an eyeball check as a close bar — the house rule requires an exact command. |
| 2026-11-24 | SETTLED R7 — 347b: fix Files-touched column header to Date and place the section before Risks; backfill Requirements at dispatch. | Same lifecycle finding as the parent, part of one coherent fix set. | Rejected: splitting these into a second lane — they share the same file and would create a path dependency. |
| 2026-11-24 | FIX F8 — AC1-AC5 pinned to the exact implementer-created test names with a `grep -c '--- PASS'` vacuity guard; AC5 count pinned at 3. | Executed at HEAD 26fe8a5a3: each placeholder-name run prints `testing: warning: no tests to run` and exits 0, but the guarded form prints `0` and exits **1** (`set -o pipefail`). AC5's three names currently yield 2 PASS lines; the implementer adds `TestMintReadsResolvedIDMembershipsDigest`, so the pinned close count is exactly **3**. | Rejected: exit 0 on zero tests — it proves the deliverable is absent, not present; and an unpinned multi-name count lets a partial bar pass. |
| 2026-11-24 | FIX F9 — enumeration switched from the unrecognized `--include='*.go'` to `-g '*.go'`; the empty compose glob replaced by a real-file glob with an explicit ≥ 1 file guard. `INFRA RESOLVER TOUCHPOINT ENUMERATION` is the exact token the implementation-time Decision row must carry. | Executed: `cd apps/core && rg -n -g '*.go' 'DeriveTenantUserID\|ResolveRecordEmailInChannel\|TenantIdentityForEmailInChannel\|TenantIdentityInChannel\|independentChannelForEmail\|TenantProviderIdentityForEmailInChannel' internal/authz internal/server` exits 0 with 82 hits. `rg --files -g '*.yaml' infrastructure \| wc -l` resolves **67** real files (exit 0, ≥ 1 required); `docker-compose*.yml` matches zero files anywhere in the tree, so it is removed. The content scan's honest zero is recorded rather than redirected away. | Rejected: keeping a broken CLI form or a glob over an empty list — both make the close bar vacuous or un-runnable. |
| 2026-11-24 | FIX F10 — AC6 split into two single-outcome boxes (surviving gate shape; Decision-log reduction row), and the accepted outcomes narrowed to reduction-to-legacy-belt only. | `rg -n 'claimsHaveProviderSideRole' apps/core/internal/server/auth_grpc.go` exits 0 with 1 hit at HEAD (`auth_grpc.go:223`). A removal outcome would make AC6a unmeetable while AC6b still greps a reason row, so the pre-flight pins the reduction: the gate survives and is narrowed to v5-fallback rows, with the exact token `TKT-335 post-mint replacement reduced to legacy-belt` required at close. | Rejected: one compound box with a prose-only second half; and leaving two mutually inconsistent accepted outcomes behind two independent bars. |
| 2026-11-24 | FIX F11 — all stale and nonexistent citations re-verified against HEAD 26fe8a5a3 and corrected; `ResolveTenantChannelByEmail` removed from the enumeration. | Executed with `grep -n` / `sed -n`: resolver 79-150 (not 77-153), BlindIndexEmailLookup 100 (not 108), LookupUserIDByBlindIndex 109 (not 112), denial 146, enrollment_wiring.go 802/844 (not 779/821), mint.go 786 / email branch 796-806 (not 774 / 815-829), auth_grpc.go 219-223 / 223-245, independentChannelForEmail in `internal/server/tenant_channel_wire.go:109`. Zero matches for `ResolveTenantChannelByEmail`. Earlier Decision-log rows are byte-identical; this row supersedes. | Rejected: adopting the ruling's numbers blindly — mint.go and auth_grpc.go shifts were found in addition to the listed ones. |
| 2026-11-24 | FIX F12 — NEW RULING: classify all four production `DeriveTenantUserID` call sites, explicitly including `journey_grpc.go:536`. `tenant_identity_email.go:124` → **sha-first flip (this ticket owns it)** — the C-side login resolver the ruling retires v5 on. `enrollment.go:1464` → **fallback-kept for this ticket / owned by 347a** — the ceremony write path; 347a flips the derivation, 347b never writes it. `tenant_invite.go:436` → **fallback-kept, explicitly out of scope** — invite acceptance seeds v5 ceremonies; changing it is an invite/B2-regime change excluded by `## Scope`. `server/journey_grpc.go:536` → **fallback-kept (v5-only), explicitly out of scope** — the tenant-assertion `b2.org_admin` membership read; the code comment at `:511` records the TKT-352b 2026-11-12 decision that v5, NOT sha, is pinned because org-admin seats are enrollment-seeded on the v5 plane; flipping it would break B2 operator-regime membership reads, which `## Scope` excludes. | `rg -n -g '*.go' 'DeriveTenantUserID' apps/core/internal/authz apps/core/internal/server` lists exactly these four production call sites at 124/1464/436/536 (the remaining hits are comments or the definition). Classifying each prevents a missed-site review finding; the journey site is called out because it is a live v5 reader that must NOT be flipped under this ruling. | Rejected: leaving `journey_grpc.go:536` unclassified, or flipping it — TKT-352b's v5 pin and this ticket's explicit B2/operator-regime exclusion both forbid that. |
| 2026-11-24 | FIX F13 — AC8 pinned to an exact grep scoped to the `## Audit` table with an owner token and a `grade A`/`grade A+` token. | `rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| (backend-lead\|security) \| .*grade A\+?' docs/tickets/TKT-347b-read-fallback.md` prints 0 and exits 1 at HEAD (no close row yet); it prints 1 and exits 0 when the review row lands. The old phrasing could tick off the AC's own line 135 text. | Rejected: an eyeball check or an unscoped `grade A` grep — both can pass with no Audit row. |
| 2026-11-24 | FIX F14 — `## Files touched (TKT-347b)` header changed to `File / Date / Commit` and the section moved before `## Risks / open questions`; Requirements deliberately not added (grandfathered, cut 2026-11-10). | Template lines 468-472 mandate both the Date column and the placement; the two files' fixes share one coherent change set. | Rejected: adding a placeholder Requirements section before dispatch, or splitting the header fix into a second lane on the same file. |
| 2026-11-24 | FIX F15 — the reduction-reason and infra-enumeration token bars are scoped to Decision-log rows (`rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \|.*<token>'`). | Self-check after the first edit pass: unscoped `rg -cF` counted 4 and 3 hits respectively because the AC, Verification and Decision-log text repeat the tokens; row-scoping leaves one genuine F10/F9 row each and prevents the AC's own prose from ticking the bar. AC7/AC10 now assert a Decision row, not a string anywhere in the file. | Rejected: unscoped greps — they turn a close bar into a self-referential tautology. |
| 2026-11-24 | FIX F16 — AC1-AC5's positive pass-count bars wrapped in `test "$(...)" -eq N` (N = 1/1/1/1/3). | Verified at HEAD: the inner `grep -c` prints 0 for the four placeholder names and 2 for AC5's three names; bare `grep -c` exits 0 on the AC5 count of 2, so the AC's stated count of 3 was not mechanically enforced. The wrapper exits 1 at HEAD for all five bars and will exit 0 only at the exact pinned counts. | Rejected: an exact count stated in prose but asserted by a command that only checks "at least one". |

## Acceptance criteria

- [ ] AC1 — **Sha-resolved fresh enroll (hermetic):** `test "$(cd apps/core && set -o pipefail && go test ./internal/server/ ./internal/authz/ -run '^TestShaFirstFreshEnrollmentResolvesAndMints$' -count=1 -v 2>&1 | grep -c -- '--- PASS')" -eq 1` exits 0 with empty stdout. `TestShaFirstFreshEnrollmentResolvesAndMints` is the pinned final name the implementer creates; `grep -c` prints 0 and exits 1 on zero matches, and the `test -eq 1` guard also rejects a wrong count.
- [ ] AC2 — **Legacy v5 row still resolves (hermetic):** `test "$(cd apps/core && set -o pipefail && go test ./internal/server/ ./internal/authz/ -run '^TestLegacyV5RowStillResolvesAndMints$' -count=1 -v 2>&1 | grep -c -- '--- PASS')" -eq 1` exits 0 with empty stdout (pinned final name; same guard).
- [ ] AC3 — **Cross-tenant independence (ADR-025:105):** `test "$(cd apps/core && set -o pipefail && go test ./internal/authz/ -run '^TestSameEmailOtherTenantResolvesIndependently$' -count=1 -v 2>&1 | grep -c -- '--- PASS')" -eq 1` exits 0 with empty stdout (pinned final name; same guard).
- [ ] AC4 — **Unknown email ≡ anchor-without-grant, byte-for-byte:** `test "$(cd apps/core && set -o pipefail && go test ./internal/server/ ./internal/authz/ -run '^TestUnknownEmailMatchesAnchorWithoutGrantByteForByte$' -count=1 -v 2>&1 | grep -c -- '--- PASS')" -eq 1` exits 0 with empty stdout (pinned final name; same guard).
- [ ] AC5 — **Mint digests match the TKT-335 outcome:** `test "$(cd apps/core && set -o pipefail && go test ./internal/server/ -run '^(TestAutoReleasedProviderMintReplacesConsumerMint|TestIndependentEmailLogsInEndToEnd|TestMintReadsResolvedIDMembershipsDigest)$' -count=1 -v 2>&1 | grep -c -- '--- PASS')" -eq 3` exits 0 with empty stdout — the two existing TKT-335 tests plus `TestMintReadsResolvedIDMembershipsDigest`, the pinned new test. At HEAD the inner `grep -c` prints 2, so the guard exits 1 (RED by construction); a bare `grep -c` would exit 0 on 2, which is why the `test -eq 3` wrapper is load-bearing.
- [ ] AC6 — **TKT-335 gate survives at the pinned site (code shape):** `rg -n 'claimsHaveProviderSideRole' apps/core/internal/server/auth_grpc.go` exits 0 with **1** hit (at `:223` at HEAD). This pins reduction-to-legacy-belt; removal is not an accepted outcome.
- [ ] AC7 — **Reduction reason recorded:** `rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \|.*TKT-335 post-mint replacement reduced to legacy-belt' docs/tickets/TKT-347b-read-fallback.md` exits 0 printing **≥ 1** — scoped to Decision-log rows so the AC's own text cannot tick it (F10's row satisfies it now; an implementation-time row must keep it).
- [ ] AC8 — **Four call sites classified:** `test "$(rg -o -F -e 'tenant_identity_email.go:124' -e 'enrollment.go:1464' -e 'tenant_invite.go:436' -e 'journey_grpc.go:536' docs/tickets/TKT-347b-read-fallback.md | sort -u | wc -l)" -eq 4` exits 0 with empty stdout — all four production `DeriveTenantUserID` sites named with a classification in the 2026-11-24 Decision row (including the explicit `journey_grpc.go:536` fallback-kept ruling).
- [ ] AC9 — **Infra enumeration is non-vacuous:** `test "$(rg --files -g '*.yaml' infrastructure | wc -l)" -ge 1` exits 0 with empty stdout — 67 real files resolve at HEAD; no `docker-compose*.yml` glob over an empty list.
- [ ] AC10 — **Infra enumeration recorded:** `rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \|.*INFRA RESOLVER TOUCHPOINT ENUMERATION' docs/tickets/TKT-347b-read-fallback.md` exits 0 printing **≥ 1** — the implementation-time Decision-log row must carry this exact token with the content scan's output (an honest zero included); row-scoped so this AC's own text cannot tick it.
- [ ] AC11 — **Mandatory security review at close:** `rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| (backend-lead|security) \| .*grade A\+?' docs/tickets/TKT-347b-read-fallback.md` exits 0 printing **1** — a `-lead`/security owner in the `## Audit` table with `grade A` or `grade A+` (A floor; never the author). RED at HEAD (0 hits); an unscoped `grade A` grep is insufficient.
- [ ] AC12 — **Doc integrity:** `node scripts/gate-doc-integrity.mjs` exits 0 (REGRESSION 0) after this ticket's edits.

## Verification

Cut-time gates (this slice, 2026-11-10) are recorded in `## Audit` and the session log. Every bar below was executed once at the pre-flight fix HEAD 26fe8a5a3; the RED bars are deliverable-absent, never vacuous. The implementation-time block is pasted here by the implementer at close:

```
AC1  test "$(cd apps/core && set -o pipefail && go test ./internal/server/ ./internal/authz/ -run '^TestShaFirstFreshEnrollmentResolvesAndMints$' -count=1 -v 2>&1 | grep -c -- '--- PASS')" -eq 1   → exit 1 at HEAD (0), 0 at close
AC2  test "$(cd apps/core && set -o pipefail && go test ./internal/server/ ./internal/authz/ -run '^TestLegacyV5RowStillResolvesAndMints$' -count=1 -v 2>&1 | grep -c -- '--- PASS')" -eq 1         → exit 1 at HEAD (0), 0 at close
AC3  test "$(cd apps/core && set -o pipefail && go test ./internal/authz/ -run '^TestSameEmailOtherTenantResolvesIndependently$' -count=1 -v 2>&1 | grep -c -- '--- PASS')" -eq 1                 → exit 1 at HEAD (0), 0 at close
AC4  test "$(cd apps/core && set -o pipefail && go test ./internal/server/ ./internal/authz/ -run '^TestUnknownEmailMatchesAnchorWithoutGrantByteForByte$' -count=1 -v 2>&1 | grep -c -- '--- PASS')" -eq 1 → exit 1 at HEAD (0), 0 at close
AC5  test "$(cd apps/core && set -o pipefail && go test ./internal/server/ -run '^(TestAutoReleasedProviderMintReplacesConsumerMint|TestIndependentEmailLogsInEndToEnd|TestMintReadsResolvedIDMembershipsDigest)$' -count=1 -v 2>&1 | grep -c -- '--- PASS')" -eq 3 → exit 1 at HEAD (2), 0 at close
AC6  rg -n 'claimsHaveProviderSideRole' apps/core/internal/server/auth_grpc.go                                                          → exit 0, 1 hit
AC7  rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \|.*TKT-335 post-mint replacement reduced to legacy-belt' docs/tickets/TKT-347b-read-fallback.md → exit 0, 1 (F10 row)
AC8  test "$(rg -o -F -e 'tenant_identity_email.go:124' -e 'enrollment.go:1464' -e 'tenant_invite.go:436' -e 'journey_grpc.go:536' docs/tickets/TKT-347b-read-fallback.md | sort -u | wc -l)" -eq 4 → exit 0
AC9  test "$(rg --files -g '*.yaml' infrastructure | wc -l)" -ge 1                                                                      → exit 0 (67 files)
AC10 rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \|.*INFRA RESOLVER TOUCHPOINT ENUMERATION' docs/tickets/TKT-347b-read-fallback.md       → exit 0, 1 (F9 row)
AC11 rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| (backend-lead|security) \| .*grade A\+?' docs/tickets/TKT-347b-read-fallback.md       → exit 1 (0), 1 at close
AC12 node scripts/gate-doc-integrity.mjs                                                                                                → exit 0 (REGRESSION 0)
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-10 | project-manager | Ticket cut: `docs/tickets/TKT-347b-read-fallback.md` | draft; findings verified against HEAD at cut (then-current pins: tenant_identity_email.go:77/108/112/124/130/145/174, mint.go:774/786/815-829, enrollment_wiring.go:779/821, auth_grpc.go:150/215-247, tenant_channel_wire.go:109, tenant_provider_identity.go:39-43/78, independent_login_test.go:36/128). Citations re-verified 2026-11-24 against HEAD 26fe8a5a3 and corrected (Decision-log rows F11/F12); as-built pins are tenant_identity_email.go:79-150/100/109/124/130/146/174, mint.go:786/796-806, enrollment_wiring.go:802/844, auth_grpc.go:150/219-223/223-245. No code, no ACs ticked; execution blocked on promotion pre-flight |

## Files touched (TKT-347b)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-347b-read-fallback.md | 2026-11-10 | — |
| docs/tickets/README.md | 2026-11-10 | — |
| docs/sessions/2026-11-10.md | 2026-11-10 | — |
| docs/tickets/TKT-347b-read-fallback.md | 2026-11-24 | — |

## Risks / open questions

- **Membership oracle regression** — the single worst failure mode. Any divergence between the sha-branch and v5-branch denial shapes (bytes, timing class, sentinel) turns the login door into a tenant-membership oracle. AC4 pins byte-for-byte equality; the review grades it explicitly.
- **Fallback keeps the anchor read alive** — deliberate (legacy rows), and the anchor was already read on every C-side email resolution pre-ruling; the fallback must not ADD a second anchor read on the sha-miss path (compute anchor exactly once, reuse for both v5-derivation attempt and logging-free denial).
- **Order vs TKT-347a** — either order is safe by construction; landing b before a leaves the write path v5 while the read path is sha-first — correctness holds via the v5-on-write/sha-miss-then-fallback reads until a lands. No gate either direction; both required for 347c.
- **TKT-335 belt fat-trimming** — the belt exists for rows the fallback resolves; AC6 pins that the `claimsHaveProviderSideRole` gate survives and AC7 pins the recorded reduction reason. Deleting it outright fails AC6 and is a rejection.
- **Infra touchpoints** — dev-stack config under `infrastructure/**/*.yaml` and `Tiltfile` may pin resolver behavior indirectly (mock servers, auth stubs); the non-vacuous enumeration rule above is binding because a missed stub is an invisible second contract. There is no `docker-compose*.yml` in this tree; AC9 asserts the real glob resolves 67 files.
- **TKT-348 interlock** — unchanged: AAD referent is TKT-348's; this ticket neither helps nor hurts bundle openability.
