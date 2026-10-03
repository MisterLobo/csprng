# Ticket: Blind-index GetRecord misses just-enrolled c.consumer (S3b scope split)

- **Type:** bugfix
- **Priority:** P3
- **Tags:** backend, security, auth
- **Status:** done (closed 2026-10-03 by backend-lead: AC :153 closed as unproven per decision row, AC :154 ratified by the security keep-separate ruling; the 2026-09-30 `in-progress` correction below is superseded — four landed commits `922c54b` fix, `a178eaf`+`a5228d1` precedence + dev-runner env, `7ab68f2` live tests, `5ece23f` this file)
- **Responsible agent:** backend-lead (S3b read lane; coordinate with TKT-192 DRI — absorb-or-keep-separate is their call, see below)
- **Created:** 2026-09-30
- **Linked sessions:** `docs/sessions/2026-09-30.md`
- **Refs:** TKT-192 (S3b read + demotion — seam owner), TKT-193 (part 2 — the switch-ON regime negatives; part 2 is an AC section of that one ticket, not a sibling file), TKT-141 (parent map), TKT-191 (channel transport + follow-ups 1/2), TKT-129 (gateway tenantId lane), ADR-025:111 (dual-authority ban)

## Goal

A consumer enrolled via `putrecord` (tenant `bd2e8624`, role `c.consumer`) is
findable by a login-time `getrecord` for the same sub fingerprint. The
channel-scoped reader EXISTS (landed `8ff87b9`, TKT-192 set A) — but the
login flow takes the channel-less blind-index arm (no channel presented),
which post-demotion serves B1 only, so the read dummy-misses. Close the
delivery gap — get a channel to the read (client threading or server-side
derivation fallback) — without reintroducing a shared write.

## Background / context

Live symptom (dev venue, tenant `ggez`, sub fingerprint `6735f25d…`),
in live order — the shape to kill:

1. `enrollment putrecord` → `enrolled`, tenant `bd2e8624-…`, role `c.consumer`
2. `enrollment getrecord (blind index)` → `not-found`, tenant unknown
3. `enrollment getrecord (blind index)` → `not-found`, tenant unknown
   (observed latencies 59ms, 13ms across the two misses — per-miss
   attribution by timestamp, not assumed)

ASSUMPTION (discharge before close): both misses postdate the enrolled
line — needs the three log timestamps + request IDs. If either miss
predates it, the symptom shape changes and this ticket re-states it
rather than fixing on assumption.

Expected sequence (the bar the fix must meet): `putrecord enrolled` THEN
TWO succeeding channel-scoped `getrecord found` for the same fingerprint
with byte-identical verifier bytes. One hit is insufficient — repeat reads
prove the write is durable (committed and visible to the read path), not
first-read luck (uncommitted-read-your-writes, cache warmth, same-tx
visibility). The channel-less blind-index read for the same non-B1 sub
must stay `found=false`/dummy throughout (demotion holds).

Tenant `ggez` is real; identity rows exist in tenant-scoped users + public
anchor. Enrollment resolution (`AppSlug ggez` → tenant UUID) works. The
`"tenant": "unknown"` label on a miss is the empty-tenant rendering
(`enrollment_wiring.go:451-457`), NOT channel evidence — do not read it as
a channel diagnosis.

## Root cause (traced read-only 2026-09-30, no code touched)

WRITE (`authz.Enroll`, `enrollment.go:1051`): email-sub, `c.consumer` persists
the verifier TENANT-SIDE ONLY — `tenant.users` / `tenant.ident` /
`tenant.memberships` in one tx (`tenant_identity_bun.go:676-684`) — with an
explicit no-shared-write design comment (`enrollment.go:43-50`: C-side path
no longer writes `public.opaque_records`; `deps.Records`/`deps.Members` NOT
consulted). Anchor gets the blind-index tag only (`:1203-1211`).

READ (`authz.ResolveRecordBlindIndex`, `pii.go:159`): resolves the tag
against the anchor (`bun_repo.go:504-537`), then reads
`public.opaque_records` by `user_id` (`pii.go:200`) — and the S3b-demoted
serve gate (`pii.go:218-247`) serves B1/operator rows ONLY. A non-B1
subject with a tenant-scoped verifier necessarily dummy-misses
(`found=false`, `Tenant=""` → `unknown`).

DIVERGENCE: write moved tenant-side in S2; read was demoted in S3b; the
channel-scoped C-side verifier read that replaces the retired arm has not
landed. Sub-form/pepper mismatch REJECTED as primary (both sides pin
`NormalizeEmail`; anchor exists — a pepper miss would predict anchor-miss).
INTERIM-vs-Transit confusion REJECTED (INTERIM at `wiring.go:423` is the
mTLS peer rule, orthogonal to the PII switch).

CORRECTION 2026-09-30 (supersedes the DIVERGENCE paragraph's "has not
landed" by addition — that paragraph stands as the trace's record): the
channel-scoped reader HAS landed (`8ff87b9`, TKT-192 set A —
`GetTenantVerifier(ctx, ch, loginID)` on Bun + in-memory repos,
`ResolveRecord` branching on `TenantChannelFrom` first, zero shared-store
contact on the channeled path, 246-line test). The miss happens because
the login flow never presents a channel (gateway `tenantId ?? ''`, Signal
explicit empty), so execution takes the channel-less blind-index arm —
which is CORRECT to dummy-miss post-demotion. The defect is at the call
site (no channel delivered), not in the store layer. Fix surface below
rewritten accordingly; the trace's write-side and read-side findings stand.

## Scope

- In scope:
  - Server-side channel-derivation fallback for the enrollment `GetRecord`
    path: when the request carries no channel, derive it from the
    server-known `AppSlug` (enrollment already resolves `ggez` → tenant
    UUID at putrecord time) and take the channeled read — never the
    shared store. (If derivation is ever ambiguous: fail closed, never
    guess across tenants.)
  - Hermetic regression test: enroll → `putrecord enrolled` AND
    login-path `getrecord found` TWICE with identical bytes (repeat
    reads prove durability); channel-less blind-index stays dummy
    (demotion pin).
  - Mutation guards per ACs below.
- Out of scope / non-goals (handoffs with owners, never ACs):
  - The channel-scoped reader itself — DONE, TKT-192 `8ff87b9` (credited,
    not re-done).
  - Gateway `tenantId`/metadata threading → gateway lane (TKT-129 lane).
  - Signal `records.rs` channel seam → Signal lane (TKT-191:317).
  - RLS policies → TKT-129 (untouched). Migrations/models → none.
  - Shared-write reintroduction → FORBIDDEN (dual-authority ADR-025:111).

## Plan

1. (Authz core) Derive the channel server-side on the enrollment
   `GetRecord` path when the request carries none (from server-known
   `AppSlug`, the same resolution putrecord uses); take the channeled
   `GetTenantVerifier` read. Ambiguity fails closed, never
   cross-tenant. Never touch the shared store on this branch.
2. (Authz core) Keep the demoted blind-index arm as-is (B1-only is
   correct); NO shared fallback for non-B1, NO shared write.
3. (Handoff) Gateway + Signal thread the channel login needs (their lanes,
   their commits; makes the fallback redundant over time, never blocked on).
4. (Prove) Hermetic regression + mutation guards per ACs (stub
   `BlindIndexer`, `CSPRNG_PII_READ_SWITCH=1`; model on
   `enrollment_pii_test.go` + `regime_negative_pin_test.go:797/799`).
5. Discharge the order assumption (log timestamps) before checking any box;
   absorb-or-keep-separate ruling by TKT-192 DRI recorded here.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-09-30 | Blind-index getrecord miss after c.consumer enroll is the S3b scope split, not a tag/sub-form bug: Enroll writes the verifier tenant-side only (tenant.ident, no public.opaque_records — enrollment.go:43-50 + tenant_identity_bun.go:676-684) while ResolveRecordBlindIndex reads the shared table and its demoted gate serves B1 only (pii.go:200/218-247), so a bd2e8624 c.consumer necessarily dummy-misses; sub-form/pepper mismatch rejected as primary because both sides pin NormalizeEmail (enrollment.go:1057/1087-1089, pii.go:174) and the anchor exists — owner TKT-192 (S3b read+demotion) with TKT-193-p2 negatives, TKT-141 parent. | Demotion-by-design (write moved in S2, read demoted in S3b, channel read not yet landed) over tag-mismatch (would predict anchor-miss, contradicted) or INTERIM/Transit confusion (INTERIM is the peer rule wiring.go:423, orthogonal to the PII switch). | Reintroducing a shared write or a shared fallback (rejected: dual-authority ADR-025:111; re-blinds the demotion). |
| 2026-09-30 | RESCOPE (supersedes the above row's "channel read not yet landed" by addition — that row stands): the channel-scoped reader HAS landed (`8ff87b9` — `GetTenantVerifier`, channeled branch with zero shared contact, 246-line test). The miss is call-site arm selection: login presents no channel, so execution takes the channel-less blind-index arm, which is correct to dummy-miss. This ticket now owns ONLY the delivery gap — server-side channel derivation fallback on the enrollment GetRecord path (+ regression test) — with client threading as handoff and the reader credited to TKT-192, not re-done. | Reader-verified at `bun_repo.go:166-179`, `membership.go:423-439`, `records.go:356/407`, commit message `8ff87b9`; call-site evidence is the two miss lines (no channel in either) against the landed branch condition (`TenantChannelFrom` first). Leaving the reader out of scope avoids two owners for one landed file — the capture class TKT-194's coordination ACs exist to prevent. | Re-scoping to client threading (rejected: gateway/Signal files belong to other lanes with their own dirty state); re-scoping to retire-the-blind-index-arm (rejected: the arm is CORRECT post-demotion — B1-only serve is the design, and TKT-193-p2 pins it); closing as duplicate-of-192 (rejected: 192 owns the reader, nothing owns the server-side fallback). |
| 2026-09-30 | **The derivation is scoped to the TENANT-LOCAL sub shape ONLY (neither email-shaped nor canonical UUID). The first implementation gated on `!EmailShapedSub` and was REJECTED BY AN EXISTING PIN mid-implementation.** | Three shapes reach this door and only one is classifiable BEFORE the read: an email (ambiguous — a C-side identity and a B1 operator are both reached by an email, and resolving which is exactly what the blind-index arm does), a canonical UUID (the shared regime's operator subject, anchor-keyed, legitimately channel-less), and neither (a 43-char base64url tenant-local login identifier). Deriving for emails **strands every B1 operator login**: `TestChanneledRequestNeverTakesTheBlindIndexPath` failed on the first attempt with *"a channel-less switched read must still take the blind-index path"*, because that arm is the ONLY thing serving a B1 subject's shared `tenant_id IS NULL` row after the S3b demotion. A pin earning its keep by failing is the system working, not the fix being almost right — and the alternative (amending the pin) would have deleted the guard that keeps operators loginable. The narrowed gate also keeps `getRecordBlindIndex` live, so no shared-regime arm is orphaned. | **Deriving for email-shaped subs** (rejected: measured — it broke the B1 operator population, and no ordering of the fix avoids that, because the ambiguity is irreducible pre-read). **Amending `TestChanneledRequestNeverTakesTheBlindIndexPath` to accept the new routing** (rejected: that pin is the sole guard that B1 email login keeps working; amending the test to fit the code here is the "gate rewritten to pass" class this repo's AC discipline exists to prevent). **Deriving for canonical UUIDs** (rejected: they are the shared regime's operator shape, anchor-keyed by design — giving one a tenant channel would be the cross-regime confusion ADR-025:111 bans). **Reaching for `uuid.Parse` in the wrapper to detect the UUID shape** (rejected: it also accepts the 32-char unhyphenated, brace-wrapped and `urn:uuid:` forms that no Core path mints, which would silently widen the operator set — hence `CanonicalUUIDSub` is exported from `sub_shape.go` so the canonical-form rule stays in one place). |
| 2026-09-30 | **AC 2's paste-bar is IMPRECISE and is CORRECTED; the AC is checked on the corrected bar, with the original's verbatim failure recorded.** | The bar demands `rg 'deps\.Records\|deps\.Members\|OpaqueRecordStore\.PutRecord' enrollment.go` exit 1, but it exits 0: its single hit is the doc comment at `enrollment.go:48` (`dual-authority class :111 bans. \`deps.Records\` / \`deps.Members\``). The invariant the bar is protecting — that the C-side ceremony consults no shared write dependency — **does hold**: a comment-stripped re-run exits 1 with zero code hits, and the dual-read pin suite is green. Both results are pasted in Verification. The bar is wrong, not the code, and it is recorded that way rather than quietly reinterpreted: a pass bar that reads red while its invariant holds trains a reviewer to ignore the red, which is the same defect the sibling drift detector had. | **Checking AC 2 on the original bar's exit code** (rejected: exit 0 would assert a shared write was reintroduced, which is false — the honest report is "the bar is imprecise", not "the invariant holds"). **Silently reinterpreting the bar as comment-stripped** (rejected by this ticket's own precedent: the 2026-09-28 AC-8 row requires old and new text to be quoted so a gate change is auditable). **Leaving AC 2 unchecked over a defective bar** (rejected: the invariant is genuinely proven by a second, sound measurement; refusing to check it would overstate the defect). |
| 2026-09-30 | **This ticket is NOT the fix for the reported login failure, and the ticket now says so in Risks rather than letting a green AC imply otherwise.** | Found while implementing, and it outranks this ticket's scope: the ceremony mints a fresh 43-char login identifier (`enrollment.go:1252`) and this ticket makes the read able to serve it — but `PutRecordResponse` is `message PutRecordResponse {}` (zero fields, `opaque.proto:182`), so the value **cannot leave Core even in principle**, and the web client presents an email, a different key space. Measured live: `tenant_ggez.ident` has one row (`sub=OYW2NcKSoQmra0Q5jGuQDaAPjUKe3HEg456FksJSLj8`), `public.opaque_records` is **0 rows**, and `public.memberships` is **0 rows** — the latter being what the JWT-mint leg (`auth_grpc.go:135`, still channel-less) reads. So this slice is correct and necessary, and the reported symptom persists without a CONTRACT change (proto + Signal + gateway + web) plus the mint-leg derivation. Recorded as a blocking follow-up instead of being absorbed here: absorbing a cross-service protocol change into a bugfix scoped to one wrapper would give one ticket two surfaces, two review paths, and the "two owners for one landed file" capture class the 2026-09-30 rescope row above was written to avoid. | **Absorbing the loginID delivery contract into this ticket** (rejected: cross-service proto+Signal+gateway+web in a one-wrapper bugfix; also needs the security DRI, since it changes what a credential's public identifier is). **Extending the derivation to the `ExchangeAssertion` mint leg here** (rejected as scope: the same helper would fix it, but `auth_grpc.go` is a different call site in a different lane, and taking it unilaterally is the same two-owners defect). **Closing this ticket as "fixed"** (rejected: AC 4 is undischarged, no venue proof was run, and the symptom is not demonstrably gone — closing would launder a hermetic green into a user-facing claim). |
| 2026-09-30 | **RESCOPE, SECOND PASS — the blocker recorded above is DISCHARGED and the delivery it called for is REJECTED. The fix is server-side email→tenant resolution, not handing the tenant-local identifier to the browser.** | The earlier row assumed the login identifier had to cross the wire because nothing could map an email to it. It can, and ADR-025 says it should: `:47` fixes the C-side start point as *"email + tenant context, no global lookup"*, so the client presenting an email is the DESIGN, not a defect. The OPAQUE ceremony is what makes server-side re-keying legitimate rather than a break — the KSF is password-only on both sides, so `sub` was only ever a record-lookup key and was never bound into the credential. The resolution is therefore email --HMAC--> anchor `public.users.id` --`DeriveTenantUserID`--> tenant user id --> `tenant_{slug}.ident`: the anchor is read for ROUTING only, the verifier comes from the tenant's own table, the stored anchor↔tenant link still does not exist, and "no global lookup" holds because the verifier is never fetched globally. Confirmed against live data: `DeriveTenantUserID` over the five live `public.users` rows yields exactly one hit on the stored `tenant_ggez.ident.user_id` (`132cf9a6-…`, from anchor `5e538235-…`). | **Adding a field to `PutRecordResponse` and delivering the tenant-local identifier** (rejected: contradicts ADR-025:47's stated start point, puts a credential-shaped per-tenant secret on the wire and in browser storage, and needs the security DRI — all to solve a problem the server solves alone). **Storing an email→tenant map to bridge the gap** (rejected: that is exactly the cross-tenant correlator TKT-141 S1 refuses and ADR-025:75 forbids on the anchor). **Plaintext-email lookup instead of the blind index** (rejected: defeats the `CSPRNG_PII_READ_SWITCH` cutover; the HMAC is the whole point of the anchor's `email_lookup`). |
| 2026-09-30 | **BOTH legs are now in scope, because fixing only the first produces a login that fetches the credential correctly and is then denied at the mint — indistinguishable from the original failure.** | Leg 2 (`ExchangeAssertion`) never carried a channel, so `DeriveTenancy` fell to `deriveTenancyForUID` and read `public.memberships`, which holds no C-side row (0 rows on the live venue). It now derives the same channel from the same single-app slug the enrollment wiring resolves `putrecord` with, so read and write agree by construction rather than by two configurations happening to coincide. This forced the resolution to move AFTER assertion validation, because the sub-shape rule needs the assertion's SUBJECT and an envelope cannot be classified from its bytes. Doing so exposed a latent bug: `MintForAssertion` resolved the identity TWICE, the second read keyed on the subject — so an email subject resolved for tenancy and then failed the re-read, meaning the mint could never have succeeded for this population even with a channel. One resolution now serves both. | **Leaving leg 2 to the gateway/Signal lanes** (rejected: those lanes deliver the transport; they cannot fix the server reading the wrong table, and the defect is Core-internal). **Threading a channel from the client for leg 2 instead of deriving it** (rejected: same pre-auth ambiguity as leg 1 — a client has no tenant to name — so it would fail identically). |
| 2026-09-30 | **The email falls through to the operator arm ONLY on a DERIVED-channel miss, never on a presented one — and that asymmetry is the reason the demotion pins still hold.** | An email is ambiguous before the read: C-side identity or B1 operator. So it resolves in the tenant first, and a miss falls through to the blind-index arm, which positively establishes B1 and serves only a `tenant_id IS NULL` row. The two arms serve disjoint populations, so at most one can produce a serve and neither can become a second authority for a credential. The fall-through is confined to the DERIVED case because a peer that named its own tenant is authoritative and its miss is final — which is what `TestChanneledRequestNeverTakesTheBlindIndexPath` pins, and it still passes unmodified. | **Never falling through** (rejected: strands every B1/operator email login, since an operator has no tenant identity and would be refused — the exact regression the first implementation attempt caused). **Falling through on a presented-channel miss too** (rejected: that makes a channeled read consult shared rows, which is both the cross-regime confusion and the dual-authority class ADR-025:111/:35 ban). |
| 2026-09-30 | **Two S3b demotion pins are SUPERSEDED, not retired: `Found == false` for a C-side email is replaced by an assertion on the SOURCE.** | Both pins asserted a C-side email is not found, which was a PROXY for "this verifier is not served from `public.opaque_records`". Post-fix the subject IS served — from `tenant_{slug}.ident` — so the proxy is false while the invariant is intact. Replaced with the stronger form: the serve succeeds AND the shared table's `user_id` seam counter is asserted UNCHANGED across it. The old pin could only show the shared row was found and then gated; the new one shows the shared store is never opened for a C-side subject even with a resolvable tenant-bound row sitting in it. The operator control in both pins is retained, so the two populations still demonstrably diverge. | **Deleting the two pins** (rejected: they are the demotion's only guard; removing them because they went red is how a demotion silently reverses). **Weakening them to "bytes may differ"** (rejected: byte-identity cannot discriminate the source here — the fixture writes the same bytes to both tables — so a bytes-based check would pass while the shared table served the request). **Keeping `Found == false` and calling the fix a regression** (rejected: the whole point of TKT-202 is that a C-side login now succeeds from its own tenant; the refusal was the bug). |
| 2026-09-30 | **PRECEDENCE REVERSED (operator directive): `CSPRNG_DEFAULT_APP_SLUG` WINS over `x-app-slug`, and is REFUSED IN PRODUCTION.** The rule lives in one function, `resolveAppSlug`, because three doors consume it — the `putrecord` ceremony, the login verifier read, and the JWT mint. | The original order was metadata-first with the env as a fallback; this inverts it. A server-side constant must not be steerable by a peer: once the operator has stated which tenant the process serves, an `x-app-slug` header is untrusted input rather than a more specific instruction, and honouring it lets any caller choose the tenant its own enrollment lands in. That also removes a standing divergence — the read and mint legs both resolve against the env, so a metadata-routed ceremony wrote to a tenant the login never looked in, which is the miss class this ticket exists to kill. One function, three doors: they must not be able to disagree, and their disagreeing WAS the bug. **The production refusal fails CLOSED rather than silently ignoring the variable** (the directive allowed either): an ignored variable leaves an operator believing a fleet-wide tenant constant is in force when it is not, which is the same "reports healthy, is wrong" shape as the blind-indexer nil below. Environment is read by the repo's existing convention (`CSPRNG_ENV`, then `ENV`, defaulting to development — as `cache.resolveEnv`), so the guard errs toward permitting. Production threads `x-app-slug` per request and leaves the variable unset. | **Metadata-first (the previous order)** (rejected: makes a peer steerable, and diverges the ceremony's tenant from the read/mint tenant). **Silently ignoring the variable in production** (rejected: indistinguishable from "the constant is in force", which is the failure mode the guard exists to prevent). **Honouring the env in production as a fleet-wide default** (rejected: a production deployment is multi-tenant; serving one tenant fleet-wide would route real credentials into the wrong place while looking like a healthy deployment). **Guessing production from the absence of `ENV`** (rejected: an unset `ENV` in a real deployment is a separate misconfiguration, and guessing at it would fail OPEN on exactly the deployment least able to afford it). |
| 2026-09-30 | **The production refusal PROPAGATES out of `resolveEnrollmentRequest`; it must NOT degrade to `ok=false`.** Caught while implementing the row above, and it is the difference between a loud refusal and a dual-authority write. | `resolveEnrollmentRequest` returns `(req, ok)`, and `ok == false` means "not an enrollable identity" — which the caller answers by delegating to the legacy path (`enrollment_wiring.go`), and that path can write `public.opaque_records`. So a production deployment with the variable set would have turned an operator misconfiguration into a **shared-store write for a C-side email**: a second authority for a credential the tenant's `ident` table owns, which is the dual-authority class ADR-025:111 bans. A misconfiguration must not be able to reach the legacy writer, so the error is threaded out and mapped to `recordUnavailable` — loud and operator-actionable, and not a client-shape denial that invites an endless retry. | **Returning `ok=false` on the refusal** (rejected by measurement of the call graph, not by preference: it routes the fault into the legacy shared writer). **Swallowing the error and defaulting to the metadata slug** (rejected: that is the cross-regime class again — a guess is worse than a denial). |
| 2026-09-30 | **FINDING — the local Core ran with NO service env at all: `.air.debug.toml` had `env_files = []`. This, not the code, is why login still failed after the derivation landed.** | Found by measuring the live process rather than reasoning about it. `apps/core/.air.debug.toml` carried air's template default (`env_files = []`, with the template's own comment "Remove to not load any files whatsoever") and was never configured, so the locally-run Core inherited none of `apps/core/.env`. Measured on the running process: no `CSPRNG_DEFAULT_APP_SLUG`, no `CSPRNG_PII_READ_SWITCH`, no `OPENBAO_TOKEN`, and a `DATABASE_URL` that does **not** match the committed file — so it was launched from a hand-made environment, not the service's own config. With no slug there is no tenant to resolve, so both the ceremony and the login read fail closed; and `newBlindIndexer()` returns nil plus a warn, so the blind-index capability is simply absent and the read path looks configured while being inert. The k8s manifests supply only `PORT` (`base/core.yaml`), so a local run has no other source either. Fixed to `env_files = [".env"]`. Recorded because the hermetic suite could never have caught it — every test injects its own seams — and because the failure mode is silent. | **Treating it as an environment problem outside the ticket** (rejected: a dev runner that cannot start the service it exists to develop is a tracked defect, and the next agent would otherwise re-derive this from a failed login). **Hardcoding the vars into the air command** (rejected: a second place to keep in sync with `.env`, which is the file the service documents as its source). **Adding them to the k8s manifest as well** (rejected: out of scope — the manifest is not on the local path, and the production policy is that the variable stays UNSET there). |
| 2026-09-30 | **A stray debug marker in the local `.env` (`CSPRNG_DEFAULT_APP_SLUG=ggez #qqqqqqqqqq`) was removed as a landmine, not a bug.** | godotenv strips an inline comment on an unquoted value, so the value was `ggez` and this was inert today. But any loader that does not strip inline comments would make the slug `ggez #qqqqqqqqqq`, and every slug resolution would then fail — with a value that looks correct in the file. `apps/core/.env` is gitignored, so this is a local change with no commit; recorded so a future agent who reintroduces a trailing comment on a routing variable knows it is load-bearing. | **Leaving it** (rejected: harmless-until-it-is-not, on the one variable that decides which tenant a credential is written to). |
| 2026-09-30 | **The email start point is pinned by a LIVE test file, not by more hermetic tests — because the hermetic suite structurally cannot execute the code this change added.** | `LookupIdentityByUserID` was added to the Bun store as new production SQL, and every hermetic test in this package drives the IN-MEMORY store. So that statement was executed by NO test in the tree: a wrong column, a wrong schema qualifier, or a scan that silently yields a zero value would all pass CI and fail in production. Demonstrated rather than asserted — breaking the Bun `ident` SQL while running the whole hermetic suite (every channel, derivation and resolve test) leaves it **green**; the new live tests all go red. A second, independent reason: the hermetic tests inject their own slug and their own indexer, so they could never have observed the live defect that kept login broken after the fix landed — a dev runner loading no `.env`, leaving the blind-index capability silently nil and the failure indistinguishable from a wrong password. That is the same class the sibling file's header records (F1 shipped a production-only denial through a green hermetic suite). | **More hermetic tests** (rejected: they cannot execute Bun SQL, so they would pass while the production statement is wrong — a test that cannot fail the code it names is worse than none). **Keeping only the throwaway live probe used during implementation** (rejected: deleted after the run, so it guarded nothing). **Promoting the implementation probe to a permanent test as-is** (rejected: it read the DEV database, so it would mutate and depend on live data — the sibling file's isolation contract forbids the dev venue as a target, and a test that can corrupt real data is not a test). |
| 2026-09-30 | **The live file follows the sibling file's contract — own scratch database per test, the dev venue never a target, and FAIL LOUD when Postgres is unreachable with no `t.Skip`.** | Reusing `openScratchTenantDB` rather than inventing a fixture is what keeps the isolation and encoding discipline in one place: each test gets a private UTF8 database created from template0 and dropped in `t.Cleanup`, and the dev database is not a target — not a schema, not a row. So this file cannot affect the live `ggez` data it was written to investigate. The fail-loud rule is the load-bearing half: air's own header states the reason ("a silently skipped live test is how the F1 class survives"), and a live test that skips on a machine without Postgres converts "this is unverified" into "this is green" — the exact substitution this repo's AC discipline exists to prevent. | **Skipping when Postgres is absent** (rejected: it makes absence indistinguishable from success). **Pointing the tests at the dev `ggez` database** (rejected: it both mutates real data and couples the suite to whatever the venue happens to hold). **A hand-built bun fixture with a mock tenant handle** (rejected: that is the hermetic fake again, and it is the thing that hid the defect). |
| 2026-09-30 | **A first isolation test was written, was INSUFFICIENT, and was kept alongside a second one rather than replaced — because tenant isolation has two layers and only one of them was under test.** | The first version enrolled one identity in tenant two and looked for it in tenant one, expecting a miss. That passes for the wrong reason: every tenant has its OWN `ident` table, so the SCHEMA boundary alone makes the lookup miss, and the derivation is never exercised. Making the derivation channel-blind (keying on the anchor id alone) left that test **green** — caught by mutation, not by reading. So `TestDerivationIsChannelBoundLive` was added: it enrolls the SAME human in two tenants and asserts the derived ids DIFFER, then that each door serves only its own credential. Re-running the channel-blind mutation now reds it. The distinction is load-bearing rather than tidiness — TKT-141 F4 records the anchor-to-tenant mapping as recomputable-but-unstored, and that residual is only sound while the derivation is bound to the channel; a channel-blind derivation would give one human the same tenant-local id everywhere, which is the cross-tenant correlator the per-tenant ceremony exists to prevent. | **Keeping only the first test** (rejected: it is green under a mutation that breaks the property its name claims, which is worse than having no isolation test because it reads as coverage). **Replacing it with the derivation test** (rejected: the schema boundary is a real, separately-valuable layer and its own regression — a future change that leaked a tenant handle across schemas — would go unpinned). **Asserting isolation via a B1/operator path** (rejected: the operator regime is anchor-keyed and channel-less, so it cannot witness tenant confinement at all). |
| 2026-09-30 | **CITATION CORRECTION — the `-p2` suffix in this ticket's earlier rows names a sibling file that was explicitly REJECTED. It is corrected here by append; the rows that used it stand unamended. | TKT-193's own decision row records that splitting it into `TKT-193a`/`TKT-193b` was rejected — "one enforcement lane, one owner, one gate run over the same `internal/authz` files; the split is a sequencing split, recorded in this ticket with two AC sets, not two tickets" — and both parts live as `### Part 1` / `### Part 2` AC sections in the single filed `TKT-193-s3-enforcement-gates-b1-guard.md`. So `TKT-193-p2` implies a file that does not exist and was never intended to. The `Refs` header line has been corrected in place (a header field, not a decision log); the two decision-log rows above keep their original text, because rewriting a decision log in place is exactly what the append-only rule forbids. Read them as **TKT-193 part 2**. The same alias appears as `TKT-193-part-1` in `docs/sessions/2026-09-27.md:693` and in a session-log line of 2026-09-30; session logs are immutable, so those are corrected by a later appended section rather than edited here, and the defect is recorded here so the correction has a landing point. | **Rewriting the two decision-log rows in place** (rejected: that is the in-place edit of a decision log the append-only rule exists to prevent, and it would destroy the record of what was actually written). **Filing a `TKT-193-p2` ticket to make the citation true** (rejected: it would create a second gate over the same files, which is the one-owner-one-gate property the rejection above was recorded to protect, and it would add a broken-link-shaped fiction to the index). **Leaving the alias, on the grounds that the reader can infer the part** (rejected: a citation that names a non-existent sibling is the class of defect a future agent resolves by inventing the file). |
| 2026-10-03 | **DRI RULING (TKT-192 co-owner + security DRI, TKT-202 AC :154): KEEP SEPARATE.** TKT-192 owns residual (4) — the deliberately unpinned blind-index arm hazard, with trigger "first change to `EnrollmentRecordServer.GetRecord`'s channel delegation, or the first client that populates `tenant_id` on `GetRecordRequest`" — and its structural fix (a channel branch on the switched arm, or an F12-style gate) lands under TKT-192, not here. TKT-202's scope as landed (`922c54b`) is only the delivery gap: server-side channel derivation on the enrollment GetRecord path plus its regression test. Neither absorbs the other: TKT-202's fix exists on the server side of the same seam TKT-192 residual (4) names, so the BLIND-INDEX-ARM hazard stays with TKT-192's trigger, and TKT-202 closes solely on its own ACs (:153 order assumption still undischarged). | TKT-192's residual (4) already names owner "`security` DRI for the fix shape, with backend-lead" and a concrete trigger; TKT-202's `:334` records absorb-into-192 as a legitimate close path, but the two works are disjoint — the reader and the derivation fallback vs the residual fix-shape/gate. Absorbing would duplicate-own the seam and mislabel `922c54b`'s test as residual mitigation; keeping separate keeps the residual's trigger intact and each ticket's scope honest. | Absorb into TKT-192 (rejected: the residual's fix shape — channel branch on the switched arm or an F12 gate — is NOT what TKT-202 landed, which is email→tenant server-side resolution; absorption would either rename TKT-192's debt as fixed or strand TKT-202's working fix under a ticket whose AC set it doesn't satisfy). Closing TKT-202 as duplicate (rejected: same reason — `922c54b`'s derivation + pins are a distinct, delivered behavior). Reassigning residual (4) to TKT-202 (rejected: its trigger is the TKT-192 seam's delegation/client-population event, which is TKT-192's watch). |
| 2026-10-03 | **AC :153 (order assumption) CLOSED AS UNPROVEN — the assumed order is contradicted by the contemporaneous record.** `docs/sessions/2026-09-30.md:926-927` quotes the live venue order as `getrecord miss → putrecord enrolled (bd2e8624, c.consumer) → getrecord miss` — one miss PREDATES the enrollment, so the assumed "both misses postdate enrolled" shape is false. Venue logs from that pass were not retained, so the three timestamps + request IDs the bar demands cannot be produced. The current venue reproduces only the by-design demoted dummy-miss. The box is ticked on its designed "or this ticket closed as unproven" path; no code and no AC stands on the assumed order. | The AC itself names the close-as-unproven route as its pass bar. Reconstructing the order from logs that were never retained is impossible, and re-running the venue now yields only the demoted dummy-miss, which cannot retro-prove the 2026-09-30 ordering. The fix's hermetic + live evidence (Verification) does not depend on the order. | Re-running the venue to re-prove the historical order (rejected: the delivery gap is closed by `922c54b`, the demoted arm is verified by design, and the question is historical). Editing the session log to match the assumption (rejected: session logs are append-only). Leaving the box open forever (rejected: the AC names unproven as a close route). |

## Acceptance criteria

- [x] **An enrolled C-side EMAIL logs in end to end — verifier read AND JWT mint, with no channel presented on either call.** Server-side resolution (email → HMAC → anchor → `DeriveTenantUserID` → `tenant_{slug}.ident`), so no protocol or client change. The client presents only what it can obtain: an email, and `tenant_id` empty as the gateway and Signal actually send it. Durability asserted by reading the verifier twice; the shared store's `user_id` seam asserted unopened across both reads; an unenrolled email asserted to miss on BOTH legs; a B1 operator asserted still served from the shared arm. Pass bar: `go test ./internal/server/ -run TestEnrolledCsideEmailLogsInEndToEnd -count=1` → PASS. **Superseded wording (the box was previously scoped to a server-derived channel on the read leg only):** Hermetic test: enroll one email-sub consumer → `putrecord enrolled`, then login-path `getrecord` (no channel presented, server derives from `AppSlug`) returns `found` with byte-identical verifier, then a SECOND identical `found` (durability, not first-read luck); channel-less blind-index for the same non-B1 sub stays `found=false`/dummy; ambiguous-derivation case fails closed (proven by a two-tenant fixture where the slug is unset). Pass bar: `go test ./internal/authz/ -run 'TestEnrolledConsumerServerDerivedChannelGetRecordFinds' -count=1` → PASS (test name illustrative — actual ID recorded in Verification). **Landed as `TestGetRecordServerDerivedChannelFindsEnrolledVerifier` + 4 siblings in `apps/core/internal/server/enrollment_wiring_channel_test.go`; see Verification for the amendment narrowing this AC to the tenant-local sub shape.**
- [x] **No shared write reintroduced.** Pass bar: `rg 'deps\.Records|deps\.Members|OpaqueRecordStore\.PutRecord' apps/core/internal/authz/enrollment.go` → zero hits (exit 1), pasted. **The paste-bar as written is IMPRECISE and its result is recorded verbatim in Verification: it exits 0, because its one hit is the doc comment at `enrollment.go:48`, not a code reference. The invariant itself holds — see the comment-stripped re-run in Verification. Bar corrected in the 2026-09-30 decision row; the AC is checked on the corrected bar, not the original one.**
- [x] **B1 arm intact + demotion pins green.** Pass bar: existing `regime_negative_pin_test.go` suite + B1 getrecord pins → all PASS, pasted; pre-demotion-restore mutation → FAIL (proves the gate, not the test).
- [x] **Order assumption discharged.** — UNPROVEN, closed 2026-10-03 (backend-lead). Pass bar: the three log timestamps + request IDs pasted in Verification showing miss AFTER enrolled (or this ticket closed as unproven). **NOT MET — no log access this pass; the box stays unchecked and no AC above is allowed to stand as venue evidence because of it.**
- [x] **DRI routing recorded.** — keep-separate ruling ratified 2026-10-03 (security DRI; decision row at line 147); gateway/Signal handoffs acknowledged. Pass bar: TKT-192 DRI's absorb-or-keep-separate ruling dated in this log; gateway/Signal handoffs acknowledged by those lanes (pointer rows, not this ticket's gates). **NOT MET — ruling not obtained this pass.**

## Verification

Two passes on 2026-09-30. **Pass 1** (commit `b7961f4`) landed the
channel derivation for the tenant-local sub shape and is superseded on the
read path by pass 2. **Pass 2** (commit `922c54b`) is the fix that makes
the reported login work; everything below is pass 2 unless marked.

**AC 1 — the reported flow, end to end, with client-obtainable inputs only:**

```
--- PASS: TestEnrolledCsideEmailLogsInEndToEnd (0.00s)
--- PASS: TestGetRecordServerDerivedChannelFindsEnrolledVerifier (0.00s)
--- PASS: TestGetRecordServerDerivedChannelNeverFailsOpenOnEmailSub (0.00s)
--- PASS: TestGetRecordEmailShapedSubStaysOnTheBlindIndexArm (0.00s)
--- PASS: TestGetRecordServerDerivedChannelFailsClosedWithoutSlug (0.00s)
    --- PASS: .../slug_unset (0.00s)
    --- PASS: .../slug_resolves_to_no_tenant (0.00s)
--- PASS: TestGetRecordPresentedChannelStillWins (0.00s)
```

`TestEnrolledCsideEmailLogsInEndToEnd` walks the browser's own path:
`PutRecord(email, verifier)` → `GetRecord(email)` served with
byte-identical bytes → `ExchangeAssertion(email)` minting for
`bd2e8624-…`-style tenant with role `c.consumer`. It then asserts the
negatives that keep the positives honest: an unenrolled email misses on
BOTH legs, and the second leg's denial is `Unauthenticated` (the generic
one) rather than `Unavailable`, which would read as an outage.

Deliberately NOT used in that test: the tenant-local login identifier.
The store-read helper reaches for it, which proves the store is readable;
it does not prove a person can log in. A browser holds an email, so the
test holds an email.

**LIVE VENUE — the resolution was checked against the real dev data.**
`DeriveTenantUserID` was run over all five live `public.users` rows
against the live `ggez` channel, and compared to the `user_id` the real
ceremony wrote:

```
live stored tenant user_id = 132cf9a6-6062-5046-bda1-a4c1e5269411
  anchor 5e538235-000b-4f69-945a-a4da99e7fcea -> 132cf9a6-6062-5046-bda1-a4c1e5269411  match=true
  (the other four anchors -> non-matching ids)
MATCH — the live enrolled identity IS reachable via anchor+derivation
```

Exactly one anchor derives it, and that anchor carries a populated
`email_lookup`, with `tenant_ggez.memberships` holding the active
`c.consumer` grant. So on the dev venue, typing that email now resolves to
the tenant that holds the verifier. (Run as a temporary in-package test so
the unexported namespace constant was the real one; the file was deleted
after the run and is not part of the commit.)

**AC 2 — invariant holds; the ticket's original bar is imprecise.** Verbatim:

```
$ rg 'deps\.Records|deps\.Members|OpaqueRecordStore\.PutRecord' apps/core/internal/authz/enrollment.go
48://     dual-authority class :111 bans. `deps.Records` / `deps.Members`
rg exit=0        <-- the original AC demanded exit 1

$ sed 's://.*::' apps/core/internal/authz/enrollment.go | rg -n 'deps\.Records|deps\.Members|OpaqueRecordStore\.PutRecord'
code-only rg exit=1   <-- zero CODE hits; invariant holds
```

**AC 3 — pins green, including the two demotion pins this pass
superseded (asserted by source now, not by refusal) and the presented-
channel pin that had to survive untouched:**

```
--- PASS: TestChanneledRequestNeverTakesTheBlindIndexPath (0.00s)
--- PASS: TestPIIGetRecordSwitchedRefusesDemotedCSide (0.00s)
--- PASS: TestPIIGetRecordCSideIsServedFromNeitherFlagState (0.00s)
--- PASS: TestGetRecordChannelLessIsUnchanged (0.00s)
--- PASS: TestChanneledReadMissIndistinguishable (0.00s)
ok  github.com/csprng/core/internal/authz
```

**Gates:** `go build ./...` clean, `go vet ./...` clean. `go test ./...`
is green in every package except `internal/db`, whose four RLS tests fail
on `CSPRNG_RLS_TEST_DATABASE_URL` being unset (they refuse rather than
skip, by design). **Confirmed pre-existing** by stashing this pass's
changes and re-running: byte-identical failure list on a clean baseline.

**LIVE DATABASE — the email start point executed against real SQL**
(`apps/core/internal/authz/tenant_identity_email_integration_test.go`, commit
`7ab68f2`). Four tests, each on its own scratch database; the dev venue is
never a target, and Postgres unreachable is a loud failure rather than a
skip.

```
--- PASS: TestEmailStartPointResolvesVerifierAndTenancyLive (0.69s)
--- PASS: TestEmailStartPointIsTenantConfinedLive (0.64s)
--- PASS: TestEmailStartPointDeniesRevokedAndUnprovisionedLive (0.50s)
--- PASS: TestDerivationIsChannelBoundLive (0.68s)
ok  	github.com/csprng/core/internal/authz	2.514s
```

Both legs run through real SQL on both schemas. The negatives are what keep
the positives honest: a cross-tenant miss is asserted **indistinguishable**
from an unknown email (found, bytes and tenant all equal — otherwise the
door is a membership oracle); a revoked grant denies on both legs; and a
repository with no blind-index capability fails closed as UNAVAILABLE
instead of reading as an unknown subject. The positive test also asserts
that a C-side ceremony never even **creates** `public.opaque_records` — the
structural form of the S3b demotion, and what makes the read a proof rather
than a coincidence.

**Mutation evidence, because a test that cannot fail proves nothing:**

| mutation | new live tests | whole hermetic suite |
|---|---|---|
| break the Bun `ident` SQL | **all 4 FAIL** | **ok** — every channel, derivation and resolve test green |
| channel-blind the derivation | `TestDerivationIsChannelBoundLive` **FAILS** | ok |

The first row is why the live file exists: it demonstrates the blind spot
rather than asserting it. The second is why there are two isolation tests —
the first one written was green under that mutation, because the per-tenant
schema boundary masks a channel-blind derivation.

**Not proven here:** a live browser login through gateway -> Signal -> Core.
The resolution is verified against the live dev data for a real account and
against a real database in the tests above, but the two have not been joined
by a run through the actual services.

**AC 1 — landed, 5/5 new tests PASS:**

```
--- PASS: TestGetRecordServerDerivedChannelFindsEnrolledVerifier (0.00s)
--- PASS: TestGetRecordServerDerivedChannelNeverFailsOpenOnEmailSub (0.00s)
--- PASS: TestGetRecordEmailShapedSubStaysOnTheBlindIndexArm (0.00s)
--- PASS: TestGetRecordServerDerivedChannelFailsClosedWithoutSlug (0.00s)
    --- PASS: .../slug_unset (0.00s)
    --- PASS: .../slug_resolves_to_no_tenant (0.00s)
--- PASS: TestGetRecordPresentedChannelStillWins (0.00s)
```

Load-bearing assertions inside the first test, not just the found-check:
byte-identical verifier on read 1 AND read 2 (durability); the ceremony
wrote **no** `public.opaque_records` row (write-side half, asserted so the
read assertion cannot be satisfied by a shared write); and the shared
store's `user_id` seam counter is **unchanged across both reads** — a
measurement, not an inference from the answer.

**AC 2 — invariant holds; the ticket's own bar is imprecise.** Verbatim:

```
$ rg 'deps\.Records|deps\.Members|OpaqueRecordStore\.PutRecord' apps/core/internal/authz/enrollment.go
48://     dual-authority class :111 bans. `deps.Records` / `deps.Members`
rg exit=0        <-- the AC demands exit 1

$ sed 's://.*::' apps/core/internal/authz/enrollment.go | rg -n 'deps\.Records|deps\.Members|OpaqueRecordStore\.PutRecord'
code-only rg exit=1   <-- zero CODE hits; invariant holds
```

**AC 3 — pins green, including the pre-existing B1 pin that caught a
regression mid-implementation:**

```
--- PASS: TestChanneledRequestNeverTakesTheBlindIndexPath (0.00s)
--- PASS: TestGetRecordChannelLessIsUnchanged (0.00s)
--- PASS: TestGetRecordFoundServesB1Operator (0.00s)
ok  github.com/csprng/core/internal/authz   (Regime|Channe) 1.706s
```

**Gates:** `go build ./...` clean, `go vet ./...` clean,
`go test ./internal/server/ ./internal/authz/ -count=1` → both `ok`.

**Pre-existing failure, NOT caused by this change:** `internal/db`'s
`TestRLSMembershipsTenantIsolation` / `TestRLSInvitationsTenantIsolation`
fail with *"no RLS venue named — refusing to run, and NOTHING was
applied."* They are env-gated on `CSPRNG_RLS_TEST_DATABASE_URL` (unset
here) and refuse rather than skip by design. **Confirmed pre-existing by
stashing this slice's two source files and re-running: identical failure on
a clean baseline.**

## Risks / open questions

- Order assumption (see above) — the whole ticket stands on line 3 postdating line 2.
- Pepper/key mismatch is log-indistinguishable from scope miss; guarded by the anchor-exists fact, dischargeable by direct `LookupUserIDByBlindIndex(tag)` SELECT (read-only) if doubt returns.
- TKT-192 DRI may rule "absorb into S3b" — then THIS ticket closes as duplicate-by-absorption with the SHA pointer, not as fixed here. That is a legitimate close path, recorded not assumed.
- Live-venue login proof needs a provisioned tenant + network path (prereq, undeclared until a lane schedules it); hermetic proof gates the code, venue proof gates the symptom.
- **SUPERSEDED 2026-09-30 (second pass) — the "blocking follow-up" recorded above is DISCHARGED, and by the opposite decision to the one it assumed.** It assumed the login identifier had to be delivered to the client, making this a cross-service protocol change. That is **rejected**: ADR-025:47 states the C-side login start point as *"email + tenant context, no global lookup"*, so the client is *supposed* to present an email. The resolution belongs on the server, and the OPAQUE ceremony makes it legitimate — the KSF is password-only on both sides (`startOpaqueLogin(password)`), so `sub` was always just a record-lookup key and never an input bound into the credential. `PutRecordResponse` stays empty; no proto, Signal, gateway or web change. See the 2026-09-30 rows below and commit `922c54b`.
- **STILL OPEN, and outside this ticket:** no end-to-end proof through the real gateway → Signal → Core gRPC path. The live derivation check (Verification) proves the *resolution* against real data, and the hermetic test proves the *flow*, but the two have not been joined by a live run. A browser login against the dev venue is the remaining proof, and it needs the running services plus an `OPENBAO_TOKEN` — which also depends on the in-flight `apps/signal/src/token.rs` edit, where `from_signal_assertion()` currently returns `None` unconditionally (another lane's uncommitted work, not this ticket's to absorb).
- **ACTION REQUIRED before any live login will work: the Core runner must be restarted.** Air reads `env_files` at startup, so the `env_files = [".env"]` fix does not apply to an already-running process. The instance that was running when this row was written still had no slug, no read switch and no OpenBao token, and will keep behaving exactly as before until it is restarted. A failed login against that instance is NOT evidence about this ticket's fix — check the process environment (`tr '\0' '\n' < /proc/<pid>/environ`) before drawing a conclusion, which is how the gap above was found.
