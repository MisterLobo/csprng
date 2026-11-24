<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-347 — Provider journey materializes two tenant-local `users` rows per human (auto-release vs ceremony identity) — decision ticket

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, architecture, security
- **Status:** draft
- **Responsible agent:** architect (ruling owner)
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending — only after the Decision-log ruling); backend-qa (QA, pending); backend-lead (closer, pending); architect (consulted — ADR-038/ADR-040 touch, pending)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`

## Goal

The provider journey today materializes **two distinct tenant-local `users` rows for one human** after registration — the auto-release identity (row A) and the anchor-derived ceremony identity (row B). This ticket exists to record that state, obtain a binding ruling, and execute it — merge/converge the identities, or make the duplicate an accepted, documented state. Implementation is **blocked on the ruling** (recorded in the Decision log); no code, ADR, or migration change lands before it.

## Background / context

All findings below were verified against HEAD on 2026-11-10 by reading the named files. `file:line` citations are exact as of this cut.

### Row A — the auto-release identity (written at anonymous `SubmitEvidence`, empty requirement set)

- `INSERT INTO users` executes at `apps/core/internal/providerjourney/auto_release.go:216` (SQL const at `:73-77`), inside the single release transaction.
- Row id = `DeriveAutoReleaseUserID(tenantID, emailLookup)` = `uuid.FromBytes(sha256(tenantID+"\x00"+emailLookup)[:16])` (`apps/core/internal/authz/tenant_provider_identity.go:39-43`; delegating wrapper at `apps/core/internal/providerjourney/auto_release.go:166`).
- The same transaction writes: memberships (`c.independent`, TKT-103e `verified` columns — `auto_release.go:219`), the `providers` row (created `pending` — `:222`), the sole `'active'` write on this path (`autoReleaseActivateProviderSQL`, `:227`), and the `provider_activation_outbox` row (`:252`, same transaction — the TKT-331q producer).
- **No ident row, no anchor row.** The pending record carries `email_lookup`/`encrypted_email` only; the anchor binding is the email_lookup tag, never a minted anchor (`auto_release.go:21-27`; `tenant_provider_identity.go:17-30`).

### Row B — the ceremony identity (written at link click)

- `INSERT INTO users` executes at `apps/core/internal/authz/tenant_identity_bun.go:1119`, inside `BunTenantIdentityStore.EnsureIdentity`.
- Row id = `DeriveTenantUserID(anchorID, ch)` = `uuid.NewSHA1(uuid.NameSpaceOID, []byte("csprng-tenant-identity:"+anchorID.String()+"|"+ch.ScopeKey()))` (`apps/core/internal/authz/tenant_identity.go:422-431`; namespace constant `tenantIdentityNamespace` at `:355`).
- `req.UserID` is set at `apps/core/internal/authz/enrollment.go:1400` (path is `authz/enrollment.go`, not `authz/enroll.go`), from the anchor id minted moments earlier by `GetOrCreateUser` (`enrollment.go:1340` → Bun impl `enrollment_bun.go:184`, insert executed at `:236`).
- Row B is written **with an ident row** (`tenant_identity_bun.go:1122` — the only place the OPAQUE verifier is stored), memberships (`c.consumer`, `:1125`), and a **consumers party row** (`:1146`; triple + party row span `:1119-1154`).

### The anchor (public.users)

- The `public.users` anchor row is written **exactly once**, at enroll finish (`insertUserSQL`, `enrollment_bun.go:60-64`; insert executed at `:236`).

### Why the two rows cannot converge

- The two derivations are different functions (SHA-256 truncated vs SHA-1 v5) over different inputs — and the anchor id is a **fresh random UUID** per anchor (`uuid.New()`, `enrollment_bun.go:234`), not the (tenant, email_lookup) pair. `ON CONFLICT (id) DO NOTHING` (`auto_release.go:76`, `tenant_identity_bun.go:113`) can therefore **never** converge rows A and B.
- **No merge/delete path exists anywhere in the tree** for tenant-local `users` rows.

### Flow order and the consumer-grant asymmetry

- Journey order: step 4 anonymous submission (auto-release, row A) precedes anchor creation at step 7 (enroll) and row B at step 9 (ceremony). Row A exists *before* row B.
- The wizard path carries **no `x-invite-token`** (`apps/core/internal/server/enrollment_wiring.go:417-421` resolves `AudienceConsumer` for the self-join), so the ceremony grants **consumer, not provider** — the provider grant exists **only on row A**.

### Live consequences (verified this session and at TKT-335/TKT-345 time)

- TKT-335 fixed the **login mint hop** to replace the consumer mint with the provider mint (mint `sub` = row A), leaving row B as an **unreferenced ghost identity** (consumer membership + consumer party row + ident row holding the OPAQUE verifier). Live trace: [TKT-335 §Live re-diagnosis](TKT-335-independent-login-derivation.md) (`docs/tickets/TKT-335-independent-login-derivation.md:259`); hermetic covering tests `TestAutoReleasedProviderMintReplacesConsumerMint` and `TestIndependentEmailLogsInEndToEnd` (`apps/core/internal/server/independent_login_test.go:36,128`).
- TKT-345 session evidence (`docs/sessions/2026-11-10.md`, 2026-11-10T08:39:30+08:00): every `providers.user_id` in `tenant_ggwp` matches a `c.independent` membership row (row A).
- Live ggwp rows already hold **both ids** for every wizard-completed intake (row A at release, row B at click).

### Acknowledged, but UNTRACKED until this ticket

The state is recorded in prose, but no dedicated ticket existed:

- `apps/core/internal/authz/tenant_provider_identity.go:1-16` (file header — "a SECOND tenant-local user id derived from (tenant, email_lookup)");
- `apps/core/internal/providerjourney/auto_release.go:21-27` ("no anchor row is created here");
- `docs/tickets/TKT-335-independent-login-derivation.md:259-336` (§Live re-diagnosis);
- `docs/sessions/2026-11-09.md:452` (live re-diagnosis paragraph).

Parent ruling pinned: [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md) decision-log row dated 2026-11-09 (`TKT-331-adr040-unauthenticated-provider-intake-parent.md:63`) pins the (tenant, email_lookup) derivation + **no anchor at release** — the recorded **deviation from ADR-040 D7 Part 2**. [ADR-040](../adr/ADR-040-unauthenticated-provider-intake.md#L96):96 says the anchor identity row is created in the release transaction ("the anchor identity row is created bound to the record's email … that click is the identity event"), while [ADR-040](../adr/ADR-040-unauthenticated-provider-intake.md#L104):104 (D7 Step 3) establishes the anchor via `GetOrCreateUser` at the **click** — the implementation shipped the Step 3 shape; the D7 Part 2 / D4 round-9 text and the landed code are out of agreement by design, and the Step 3 text governs the as-built path.

### Residual mismatch (doc comment vs reality)

`DeriveTenantUserID`'s doc comment claims "one identity per (human, tenant) … so a tenant never accumulates a second account for one human" (`tenant_identity.go:392-396`). **That is false for the intake population as of ADR-040** — and the falsehood is live in `tenant_ggwp`.

## Scope

- In scope:
  - **(a) Recording the diagnosis** — done in this file; this ticket is the tracking artifact the state lacked.
  - **(b) Obtaining and recording the ruling** — the ruling itself (owner: user/architect; recorded in the Decision log with owner + reasoning). This ticket **BLOCKS** implementation on it.
  - **(c) Executing the ruling** — code + tests for option 1/2, or ADR/docs edits + the `tenant_identity.go:392-396` doc-comment fix for option 3 (exact bars pinned at ruling time, see ACs).
  - **(d) Backfill disposition for already-landed live rows** — the live ggwp rows derived pre-click (both ids present) get an explicit disposition stated at ruling time: re-key (option 1), forward-only fix + accept the residue (option 2), or accept as-is with documentation (option 3). "Stated explicitly" is a close bar, not a maybe.
- Out of scope / non-goals:
  - Implementing any option **before** the ruling lands (the ruling is the deliverable of step 2; dispatching a dev lane earlier is a gate violation).
  - Onboarding; TKT-125 (L1 client root key); TKT-331g/331l/331i scopes (see boundary table).
  - Changing ADR-040 itself — that stays with the **ADR lane**; this ticket only **proposes amendment text** if option 3 is ruled, and never edits the ADR.

### Scope boundary (interfaces consumed)

| Interface / ticket | This ticket owns | Other ticket owns |
|---|---|---|
| TKT-335 login mint (mint `sub` = row A) | Nothing — **unchanged**; AC4 is the regression bar | TKT-335 is `done`; the mint-hop fix stands as landed |
| TKT-331l general release carrier (non-empty D4) | Consumed if option 2 is ruled; otherwise untouched | TKT-331l (draft) owns the carrier; this ticket never builds it |
| TKT-331i redemption / ceremony transport | The ceremony/accept path is the candidate re-key site under options 1/2; otherwise untouched | TKT-331i is `done`; ceremony layering stands as landed |
| TKT-335 follow-up (the duplicate-row defect) | This ticket — none existed | — |
| ADR-038 / ADR-040 text | Propose amendment text **only** if option 3 is ruled | ADR lane owns ADR edits; this ticket never edits ADRs |
| Live ggwp rows (pre-click, both ids) | Backfill/disposition decision at ruling time; execution per ruling | Dev-cluster execution only with explicit user authorization (see Prerequisites) |

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. As an anonymous visitor on a fresh email, submit an empty-requirement provider intake on a tenant (e.g. `ggwp`): `SubmitEvidence` with an empty resolved requirement set → auto-release fires (`auto_release.go:216-252`).
2. Inspect the tenant schema: a `users` row exists with id `DeriveAutoReleaseUserID(tenant, email_lookup)`, a `c.independent` membership, a `providers` row (`active`), a `provider_activation_outbox` row; no `ident` row; no `public.users` anchor involvement.
3. Complete the wizard password stage → enroll: the ceremony writes a **second** `users` row (`tenant_identity_bun.go:1119`) with id `DeriveTenantUserID(anchorID, ch)`, an `ident` row, a `c.consumer` membership, a `consumers` party row; the anchor lands in `public.users` (`enrollment_bun.go:236`).
4. Log in: the TKT-335 mint-hop fix mints `sub` = row A with `roles=["c.independent"]` (live: JWT `sub=dfb93262-…`, tenant ggwp, 2026-11-09).
5. Inspect again: **two tenant-local `users` rows for one human**; row B is unreferenced by the provider path; the provider grant lives only on row A.

**Expected:** the invariant the code documents — one human holds one tenant-local identity per tenant (`tenant_identity.go:392-396`; `DeriveTenantUserID` convergence on `ident.user_id` UNIQUE).

**Actual:** two distinct tenant-local `users` rows for one human (row A auto-release, row B ceremony); row B is a designed-but-unreferenced consumer identity; the documented invariant is false for the intake population.

**Reproduces on:** dev stack, 2026-11-09 live trace (tenant `ggwp`), recorded in [TKT-335 §Live re-diagnosis](TKT-335-independent-login-derivation.md) and `docs/sessions/2026-11-09.md:452`; verified against HEAD on 2026-11-10 (citations above).

**The fix** — **NOT YET CHOSEN.** This is a decision ticket: the fix direction is the ruling this ticket obtains. The three candidate fixes are enumerated with trade-offs in the Decision log (row dated 2026-11-10, "three ruling options"). The 5-line bugfix threshold is assessed per the executed option at implementation time; any option touching authz/key-handling/tenant-identity derivation takes the **full QA-stage code review** regardless of size.

## Implementation details

This section pins the **ruling space**, not the fix. Each option below names its exact steps, its verification bar, and its rollback. A detail the ticket does not fix is not left to the implementer — it is explicitly deferred to the ruling, and the ticket is not dispatchable until the ruling lands.

**Common claim bars (runnable now, all must hold):**

- `rg -n "second tenant-local user id" apps/core/internal/authz/tenant_provider_identity.go` → exit 0 (acknowledgment header present);
- `rg -n "no anchor row is created" apps/core/internal/providerjourney/auto_release.go` → exit 0;
- `rg -n "so a tenant never accumulates a second account" apps/core/internal/authz/tenant_identity.go` → exit 0 (the residual mismatch this ticket tracks; fixed under option 3, or explicitly superseded/annotated under option 1/2 at ruling time);
- `rg -n "DeriveAutoReleaseUserID|DeriveTenantUserID" docs/tickets/TKT-347-provider-journey-duplicate-tenant-user-rows.md` → exit 0, ≥ 4 hits.

**Verification venue (all options):** the sanctioned scratch Postgres — DSN `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`, assert `15432` is open before use — never the durable cluster on 5432, never superuser/BYPASSRLS venues for isolation claims. **Touching the dev/durable cluster to backfill live ggwp rows requires explicit user authorization, recorded in this ticket's Decision log; absent that authorization the lane stops and records the missing path.**

### Option 1 — Converge at click

Steps: (i) at ceremony completion (accept path / `EnsureIdentity` success, or immediately after the TKT-331i ceremony in `AcceptRedemption`), detect the auto-release row A for (tenant, email_lookup) via the `TenantProviderIdentityForEmailInChannel` read shape; (ii) in **one tenant-handle transaction**, re-key row A's `providers` / `memberships` / `provider_activation_outbox` (and any other `user_id`-keyed tenant rows) onto row B's id — or, the inverse variant pinned at ruling time, migrate the grant onto row A and re-key `ident`; (iii) keep `ON CONFLICT` idempotence and the TKT-335 mint replacement working unchanged (mint reads provider-side roles; after re-key they live under row B); (iv) venue test on pgtest 15432 — placeholder name `TestCeremonyRekeysAutoReleaseRows` (final name set at ruling time): seed intake-derived rows A-shape + ceremony row B, run the ceremony completion path, assert single-identity grant visible under the ceremony id and zero rows left under A; (v) live ggwp backfill **only with explicit user authorization** (see venue note); rollback = reverse re-key transaction (both ids deterministic, so A↔B swap is mechanical) or redeploy the pre-ruling core image; forward-fix only if partial re-key is detected.
Mechanical costs: a re-key step on **every intake+click pair** (idempotent, keyed by the pair (A,B)); idempotence on re-click (already re-keyed → no-op); rollback story; fork risk for live identities that already hold both ids.

### Option 2 — Converge at release

Steps: (i) make the ceremony **not** create row B when the ceremony is reaching an intake-derived provider grant (or create row A with anchor inputs) — concretely, anchor creation must move to intake/release time so one derivation wins; (ii) requires an **ADR-040 amendment** (round-9 email_lookup binding rationale / pre-hijacking ruling: minting identity from an unverified anonymous email is refused) — this ticket only proposes the amendment text; the ADR lane owns the ADR; (iii) venue test — placeholder name `TestReleaseCreatesAnchorBoundIdentity` (final name set at ruling time): intake creates the anchor-bound identity in one transaction; the click path then finds no second row to write and resumes/converges; (iv) rollback = revert commit; rows created under the new rule keep a single identity (forward-only). Existing ggwp rows keep both ids and still need an option-1-style re-key or an option-3-style accepted-residue ruling — **option 2 does not heal history**.
Blocked by design on ADR grounds: creating the anchor at intake contradicts the round-9 email_lookup binding rationale (mailbox possession is proven only at click; minting identity from an unverified anonymous email is pre-hijacking).

### Option 3 — Accept + document

Steps: (i) fix the `tenant_identity.go:392-396` doc comment to state the intake-population exception (a provider-side auto-release grant for the same (tenant, email) yields a second tenant-local user row by design as of ADR-040); (ii) rule the **consumer-grant fate** at the ceremony for emails holding a provider-side grant: keep (row B remains the consumer login identity for any future consumer-facing surface) vs suppress (skip the `consumers` party row / `c.consumer` membership when a provider-side grant exists for the same (tenant, email)) — the ruling picks one, and the seam change is pinned there; (iii) docs reconciliation: ADR-038/ADR-040 pointer row + a house note (docs/architecture/ or house-rules reference), proposed here, applied by the ADR lane; (iv) verification = `rg` bars over the edited docs + `node scripts/gate-doc-integrity.mjs` exit 0; rollback = revert the doc commit.
Cost: **zero writes** for existing ggwp rows (they stay dual-identity, accepted as-is); the only code touch is the doc comment (optionally the party-row suppression branch).

**All options — backfill cost for already-landed live ggwp rows (derived pre-click):**

- Option 1: one transaction per affected (A,B) pair, re-keying `providers`/`memberships`/`provider_activation_outbox` (+ any `user_id`-keyed stragglers); venue-proven on 15432 first; dev-cluster backfill only with explicit user authorization.
- Option 2: no backfill of history (forward-only); pre-click rows keep both ids and need a recorded disposition (accept-as-is, or an option-1-style one-off).
- Option 3: no backfill at all; the residue is documented as accepted.

**ACs are parameterized on the ruling outcome.** AC1, AC2, AC4, AC5 are mechanically checkable from this cut. AC3's exact bar is pinned once the ruling lands — that is this ticket's **documented blocker**, not vagueness: until then the ticket is not dispatchable and AC3 is not tickable. The plan below is structured ruling-first so promotion review can grade it.

## Prerequisites

- Venue: pgtest scratch Postgres at `localhost:15432` (DSN above) — no provisioning by this ticket; probe it open before any venue test. If closed, record it and stop; never substitute 5432.
- Live dev-cluster access for any ggwp backfill: **explicit user authorization required and recorded here first**; the lane never improvises it.
- ADR lane availability for option 2/3 amendment text (proposal only; the ADR lane applies ADR edits).

## Plan

1. **PM cut** (this slice): cut this ticket from the template, paste the verified findings, mirror the README index row, append the session section, gates green, one atomic commit `Refs: TKT-347`.
2. **Obtain the user/architect ruling** on options 1/2/3 (**BLOCKED — recorded as such in the Decision log**). No dev lane is dispatched before the ruling row lands. If option 3 is ruled, the ADR lane applies the ADR pointer/amendment; this ticket proposes text only. If option 1/2 is ruled, the execution bar (test names, backfill disposition) is pinned in the ruling row in the same change.
3. **Implement per the ruling** (steps under the ruled option above); record the executed bar in the Decision log in the same change as the landing commit(s).
4. **Backfill disposition for already-landed live ggwp rows** — stated explicitly at ruling time and carried out per the ruling (or explicitly waived/accepted in it); never executed without the recorded authorization.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./internal/server/ ./internal/authz/ ./internal/providerjourney/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./internal/server/ ./internal/authz/ ./internal/providerjourney/`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit`; flip `Status` and mirror the README index row in the same commit; docs (ADR-040/ADR-038 pointer row) per the ruling.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-10 | Cut TKT-347 as a **decision ticket** (draft, bugfix, P2, owner architect) recording the provider-journey duplicate tenant-user-row defect; implementation **blocked** on a binding ruling recorded here before any code/ADR/migration change lands | The fix direction is a real contract decision — re-key the provider grant onto the ceremony identity vs document the duplicate as accepted state — with security and data-integrity consequences (ident rows holding OPAQUE verifiers, unlinkability pins, live dual-identity ggwp rows, consumer-facing counts). An implementer must not invent that contract, and the deviation from ADR-040 D7 Part 2 is already shipped, so the repo needs one owned place for the ruling. User steered 2026-11-10 that this gets a decision ticket before any fix. | Fixing inline under TKT-335 — rejected: TKT-335 fixed only the login mint hop and is `done`. Folding into TKT-331l — rejected: 331l owns the non-empty release carrier, not the identity model. Folding into TKT-331i — rejected: 331i owns the redemption transport/ceremony layering, `done`. Any implementation before the ruling — rejected: that is this ticket's recorded blocker; dispatching a dev lane early is a gate violation. |
| 2026-11-10 | Three ruling options on the table — **no winner picked; the ruling is this ticket's deliverable.** **(1) Converge at click** — re-key row A's provider/membership/outbox rows onto row B's id (or migrate the grant onto row A; direction pinned at ruling): mechanical cost is a re-key on every intake+click pair, idempotence on re-click, an A↔B rollback path, fork risk for live rows holding both ids; backfill = one transaction per affected pair on 15432 first, dev cluster only with explicit user authorization. **(2) Converge at release** — make the ceremony NOT create row B / create row A with anchor inputs: requires anchor existence at intake, directly contradicting the ADR-040 round-9 email_lookup binding rationale and the pre-hijacking ruling (identity from an unverified anonymous email); backfill = none forward, history keeps both ids (accept or one-off option-1-style re-key). **(3) Accept + document** — row B stays a designed-but-unreferenced consumer identity; fix the `tenant_identity.go:392-396` doc comment; rule the consumer-grant fate (keep vs suppress the `consumers` party row / `c.consumer` membership for provider-side-grant emails); reconcile docs (ADR-038/ADR-040 pointer + house note, applied by the ADR lane); backfill = zero writes, ggwp dual-identity rows accepted as-is. **RULING: pending** (owner: user + architect; this row is the blocker record) | Option choice changes the security posture (which row carries the verifier-bound ident), the migration risk (live identities fork vs forward-only vs none), and the ADR contract (D7 Part 2 / Step 3, round 9). Cutting the ticket without recording the options would force the ruling into chat, where it is not traceable; picking a winner at cut time would usurp the user/architect ruling the defect needs. | Picking option 1/2/3 at cut time — rejected: the ruling is the user's/architect's, not the cutter's. Deferring the options to implementation — rejected: the implementer would invent the contract this ticket exists to pin. A fourth option (e.g. drop row B's ident/verifier) — not pinned here because the verifier is the only stored OPAQUE material and dropping it orphans the row instead of resolving the identity question; may be raised at ruling time. |
| 2026-11-10 | Live ggwp evidence (user's own DB query, reported by the user 2026-11-10; NOT re-executed by this lane — no dev-cluster reads were authorized; pgtest venue 15432 holds no tenant schemas) confirms the two-row state exactly: (1) the auto-release inserts the tenant `users` row A with all bundle columns NULL plus a `c.independent` membership row; (2) after the enrollment ceremony, row A's bundle columns are filled (updated); (3) after the ceremony another `users` row (row B) is inserted with NULL bundle columns and a `c.consumer` membership row. Consistent with the code trace above: row A is inserted before registration runs (intake), its bundle cols are filled by the post-login wrapped-key store whose `user_id` comes from the login response subject — the JWT subject, which for the provider population (TKT-335 post-mint replacement) IS row A's id — so the store cross-checks JWT subject and upserts row A; row B (anchor-derived) lands as a sibling row with the ceremony's ident. Live-data view of the mint replacement working as TKT-335 designed, and of the two rows coexisting with divergent bundle state. Applies to option analysis 1 vs 3 directly (dual-identity rows at rest, per-row divergent wrapped material). Recorded as user report — the AC bars for the implementation still require 15432 proof (or explicit user authorization for the dev cluster). | The row-B/A split visible in data, not just code: proves (i) the store call is landing on row A (not on row B as a reader of the 125k handoff doc might expect — confirms the TKT-335 replacement dominates the store path), (ii) bundle columns diverge between the two sibling rows, (iii) the "convergence" this ticket debates is now a live data-integrity state, not a hypothetical. A ruling made without this row would under-count the live blast radius. The risk section of this ticket now has empirical anchors for its two-rows claim. | Treating the sighting as unverified and unactionable — rejected: the user performed the query; it is recorded as their evidence, with the verification deferred to the implementing lane's 15432 proof (or user-authorized dev read), not discarded. Re-running the query against 5432 casually — rejected: dev-cluster reads are not authorized for this lane; the implementer's venue bar stands. |
| 2026-11-10 | TKT-348 cut (aa4b9b98) for the AAD-`sub` binding mismatch — the CRK/rootKEK/KEK_identity/own-data/provider-KEK derivation tuples wrap with the OPAQUE registration email echoed at enroll-finish, while every unwrap at login binds `sub: tokenResult.subject` (JWT subject = tenant-local user id); consumer path is masked by the TKT-261 login re-stage (identical-ctx masking), the wizard/provider-journey population is the residual defect. Interlock with this ticket: on the provider population, the store deposits the wrapped bundle on row A keyed by the login subject, but the birth crypto binds AAD to the email — so a row-A↔row-B convergence (option 1/2 here) still does NOT make those bundles openable. The AAD referent ruling is TKT-348's deliverable (owner security); this ticket's options 1 and 2 both interact with it. This ticket stays design-of-identity; TKT-348 stays design-of-KDF-binding; neither may be resolved without the other's ruling for the provider population. | The sub-AAD mismatch is a crypto defect, not an identity-topology defect; folding it into this ticket would blur two rulings that have different owners (user/architect for identity topology, security for the AAD binding) and different ADR anchors (ADR-040 D7 / ADR-026). Recorded separately with TKT-348 per the user's instruction on 2026-11-10. Option 1's backfill analysis and option 3's document-and-accept disposition both now misdescribe the world if the crypto binding is not fixed in tandem — the ruling rows must cross-reference each other. | Folding the two defects into one ticket — rejected (user ruling: separate ticket). Choosing this ticket's option 3 first and deferring the AAD fix "somehow later" — rejected for the same interlock reason; the two rulings must land together for the provider population, even if the code changes land in different tickets. |
| 2026-11-10 | RULING — universal derivation for every C-side enrollment. The tenant-local user id SHALL be `DeriveAutoReleaseUserID(tenant, email_lookup tag)` (the sha256(tenant, tag) convergence key already used by the auto-release writer) for **both `c.consumer` and `c.independent`**; the enrollment ceremony writes `ident` bound to that id; `DeriveTenantUserID` (the v5 anchor-derived id) is retired as the general derivation and kept only as the legacy/migration fallback for pre-existing rows (its full retirement, if ever, is the backfill decision below, not this row's). Resolution becomes uniform for both roles: email → HMAC tag → sha256(tenant, tag) → `ident.user_id`; the anchor read drops off the auth path on the sha branch; the ceremony binds both audiences under one rule; per-population binding is rejected. The row-A/row-B duplicate class dies structurally for every new enrollment. User ruled on 2026-11-10 (choice A in the Supervisor's two-reading question). | The two-derivation design is the defect's root — a ceremony-side id for consumers and a release-side id for providers of the same email, with ON CONFLICT (id) unable to converge them. One universal derivation removes the class rather than special-casing it, keeps `ident.user_id` as the tenant-local opaque sub ADR-026:125 already pins, and reuses the derivation the auto-release already single-sources (`tenant_provider_identity.go`) — no new convergence key, no second discipline. It also dissolves the same-human two-identities-per-tenant state instead of tolerating it, which is what option 3 (accept + document) would have left standing. The anchor's routing-only role (ADR-025 §6) is untouched. Consequences: the anchor lookup leaves the sha resolution path (the tag suffices); the TKT-335 post-mint replacement reduces to legacy fallback coverage; both login legs and the ceremony collapse onto one lookup rule; the resolver's "unknown email ≡ known anchor without a grant" indistinguishability requirement MUST be preserved on both branches (fail-closed precedence, no oracle). The unlinkability residual class stays the same shape as the recorded TKT-141 F4 v5 residual (anchor-row holders can compute either id) — no new exposure class is created, and (with v5 gone on the sha path) it is one derivation to residual-model instead of two. | Universal derivation chosen over preserving v5 for consumers + sha for intake (the two-reading B option) — rejected: two derivations stay on the resolution path forever, the resolver precedence rung never retires, and the "one identity per (human, tenant)" invariant keeps an exception forever for zero added security (both derivations are recomputable from public inputs + the tag; the F4 residual exists today on both). Universal derivation over "keep v5, bind only intake at ceremony" — rejected for the same reason. Universal derivation over "accept + document the duplicate" (option 3) — rejected by the user's ruling row above; the binding question is decided, not deferred. Backfill disposition (migration of existing v5 rows to sha-derived ids vs permanent v5 fallback) and the dev-cluster execution require the user's explicit authorization and are NOT ruled in this row — they are the implementation slice's first gate, recorded here as pending. |
| 2026-11-10 | **Lettered children cut under this parent — TKT-347a (write path), TKT-347b (read path), TKT-347c (legacy v5 backfill migrator), TKT-347d (docs/ADRs/comments/derivation residual sync).** All four cut 2026-11-10 as `draft` bugfix tickets (347d = P3; a/b/c = P2), Type bugfix, Status draft, project-manager cutter + pending lifecycle rosters, each one-line-linked to this parent. Why lettered: the family convention for lettered children (share the parent numeric ID; ticket-uniqueness gate excludes them by design; `ls docs/tickets/TKT-347*` showed only this parent before the cut; TKT-050/TKT-125 families set the precedent); standalone numbered tickets would orphan the family and waste numbers. Why this breakdown: the ruling splits into two code lanes with different risk classes and close bars — **a** (a pure binding flip at the ceremony, `enrollment.go`/`tenant_identity_bun.go`) and **b** (the PRIMARY auth boundary: sha-first resolution + v5 legacy fallback on both login legs with byte-indistinguishable misses — mandatory security review, never the implementer) — so they must not share a diff or a review; **c** is a one-way door for live identities (re-key `ident`/`memberships`/`consumers`/`providers`/`users` in one tenant transaction per (anchor × tenant)) and therefore its own gated lane carrying TWO hard blockers — (1) a + b landed and closed, (2) explicit user authorization for anything beyond pgtest 15432 — and is explicitly NOT dispatchable until both are recorded; **d** only syncs prose (the false `tenant_identity.go:392-396` invariant, ADR-025 §6 / ADR-026:125 pointer addenda, TKT-335 superseded-replacement row, TKT-141 F4 residual re-model of equal class) and trails a/b so its content reflects their landing decisions. **Ordering: a and b are independent (parallel-by-default; the resolver reads correctly against rows written either way); both precede c; d trails a/b and may land before or after c.** | The parent's deliverable is now **"ruling + implementation orchestration"** — the ruling itself landed 2026-11-10. **The parent stays OPEN (Status: `draft`) until the ruling is executed and its ACs are green: no ACs ticked by this cut, Status unchanged; the execution ACs (AC3 parameterized bar) pin on the executed bars at the children's close, and the ticket is then re-read and converted into the execution carrier (author rules) — not closed, because dual-row live identities persist in `ggwp` until a/b land and c is authorized.** | Implementing inside the parent — rejected: the parent is a decision ticket; its AC3 is explicitly parameterized on the ruling and mixing code lanes into it defeats the review separation (a pure binding vs the auth-boundary resolver). Four standalone numbered tickets — rejected: breaks the lettered-child rule and family lineage. Folding the backfill into TKT-347b — rejected: a one-way door for live identities needs its own user-authorization gate and its own close bar; folding it into the read path would let live re-keying ride an auth-boundary change. Closing the parent at the ruling — rejected: the ruling is decided but not executed; closing now would record the duplicate-row class as resolved while dual-row live identities remain in `ggwp`. |
| 2026-11-24 | Promotion pre-flight pass 1 verdict: HOLD (both read-only lanes). Technical lane graded implementation details C+ (below the B− floor); lifecycle lane HOLD. | Two unprimed lanes at HEAD 378d1a335; the Supervisor re-verified the load-bearing blockers with executed commands (literal-bar 1 hit vs alternation 11; dead ruling regex exit 1; no-tests-to-run vacuous green; rg --include error; nonexistent symbol; stale line pins). | ACCEPT rejected: the close bars are unmeetable or vacuous by construction, so promotion would dispatch a lane whose grading bar is a lottery. |
| 2026-11-24 | SETTLED R1 — parent AC1 bar: replace the literal backslash-pipe with the alternation form. | Re-verified: `rg -c 'DeriveAutoReleaseUserID\|DeriveTenantUserID'` returned 1 hit while the plain alternation returned 11; the AC claims at least 4. Byte-checked with od -c and grep -cF (protocol section 2 item 4), so this is a file-bytes defect, not a transport artifact. | Rejected: keeping the literal bar and weakening the claimed count — that would pin an AC that cannot assert what its own text says. |
| 2026-11-24 | SETTLED R2 — parent AC2: re-pin to the recorded ruling text and split the compound owner/reasoning/backfill limbs. | Re-verified: the AC regex `RULING: \*\*(1\|2\|3)` exits 1; the landed ruling is the row-174 `RULING — universal derivation`, which superseded options 1/2/3. No expression of the record as option 1/2/3 is possible without falsifying it. | Rejected: treating the ruling as option 1/2/3 — the record explicitly chose universal derivation over all three. |
| 2026-11-24 | SETTLED R3 — parent AC3: re-pin to the executed universal-derivation bars with real test names and counts; state backfill authorization plus children closed as the remaining blocker. | Re-verified: options 1/2 exited 0 with `no tests to run` (vacuous green), and the option-3 rg for `intake population` exited 1. The ruling landed on 2026-11-10, so AC3's claim that the ruling is pending is stale. | Rejected: leaving the literal placeholder test name — it passes before any implementation exists. |
| 2026-11-24 | SETTLED R4 — parent AC1: split the three semicolon-joined rg checks into three single-outcome boxes. | Section 3a of the review reference makes compound boxes unsound: the bar passes when only one branch is true. | Rejected: one combined box — it cannot grade its three claims independently. |
| 2026-11-24 | SETTLED R5 — parent detail bar at line 118: use a case-insensitive flag or the exact recorded capitalization. | Re-verified: `rg -n 'second tenant-local user id'` exited 1 while the file says `SECOND tenant-local user id`. The claim is a case mismatch, not a missing pattern. | Rejected: dropping the bar — the common-claim check is load-bearing. |
| 2026-11-24 | SETTLED R6 — parent: re-verify and correct every stale file-line citation against HEAD 378d1a335, with one append-only correction row per finding. | The 2026-11-23/24 TKT-396 commits moved the cited code: DeriveTenantUserID is now at 429-437 (not 422-431), namespace const at 362 (not 355), auto_release.go SQL and insert sites shifted (86/233/236/251), tenant_identity_bun.go execs at 1237/1240/1243 (not 1119/1122/1125), enrollment.go at 1404/1521, enrollment_bun.go at 266/268. The diagnosis itself survives. | Rejected: redesigning the ticket — only the citations are stale; the ruling and scope stand. |
| 2026-11-24 | SETTLED R7 — parent and child: fix Files-touched column header to Date and place the section before Risks; backfill the Requirements section at dispatch (grandfathered at cut). | Lifecycle lane found template deviations that are minor individually but part of the same fix set; combining them avoids a second review cycle. | Rejected: treating grandfathered Requirements as a pre-flight blocker — the template's own applicability clause defers it to dispatch. |

## Acceptance criteria

- [ ] AC1 — **Cut contents exist (runnable now):** `rg -n "DeriveAutoReleaseUserID\|DeriveTenantUserID" docs/tickets/TKT-347-provider-journey-duplicate-tenant-user-rows.md` exits 0 with ≥ 4 hits; `rg -n "^- \*\*(Type|Priority|Tags|Status|Responsible agent|Agents):\*\*" docs/tickets/TKT-347-provider-journey-duplicate-tenant-user-rows.md` shows Type=`bugfix`, Priority=`P2`, Tags=`backend, architecture, security`, Status=`draft`; `rg -c "^\| 2026-11-10 \|" docs/tickets/TKT-347-provider-journey-duplicate-tenant-user-rows.md` prints ≥ 2.
- [ ] AC2 — **Ruling recorded with owner + reasoning:** `rg -n "RULING: \*\*(1|2|3)" docs/tickets/TKT-347-provider-journey-duplicate-tenant-user-rows.md` matches a dated Decision-log row whose reasoning cell names the owner (user/architect) and the why, and states the backfill disposition for already-landed live ggwp rows. (The `RULING: pending` marker in this cut becomes the concrete option only when the ruling lands — this AC is untickable until then.)
- [ ] AC3 — **Execution per the ruling:** the ruled option's pinned bar passes — option 1/2: `go test ./internal/server/ ./internal/authz/ ./internal/providerjourney/ -run '<test pinned in the ruling row>' -count=1 -v` exits 0 with the pass count the ruling row names, or placeholder test names `TestCeremonyRekeysAutoReleaseRows` / `TestReleaseCreatesAnchorBoundIdentity` recorded there; option 3: the doc-comment hunk at `tenant_identity.go:392-396` + the doc/ADR pointer artifacts land, proven by `rg -n "intake population" apps/core/internal/authz/tenant_identity.go` exiting 0 (or the wording pinned in the ruling row) and `node scripts/gate-doc-integrity.mjs` exiting 0. **The exact bar is pinned once the ruling lands — that is this ticket's documented blocker, not vagueness; AC3 stays unticked until then.**
- [ ] AC4 — **No regression on the TKT-335 mint path:** `cd apps/core && go test ./internal/server/ -run '^(TestAutoReleasedProviderMintReplacesConsumerMint|TestIndependentEmailLogsInEndToEnd)$' -count=1 -v` exits 0 with exactly 2 `--- PASS` lines.
- [ ] AC5 — **Doc integrity:** `node scripts/gate-doc-integrity.mjs` exits 0 (REGRESSION 0) after all edits for this ticket.

## Verification

Cut-time gates (this slice, 2026-11-10) are recorded in `## Audit` and the session log; the implementation-time verification block is pinned at ruling time and pasted here by the implementer:

```
AC2  rg -n "RULING: \*\*(1|2|3)" docs/tickets/TKT-347-provider-journey-duplicate-tenant-user-rows.md  → exit 0 (after ruling lands)
AC4  cd apps/core && go test ./internal/server/ -run '^(TestAutoReleasedProviderMintReplacesConsumerMint|TestIndependentEmailLogsInEndToEnd)$' -count=1 -v  → exit 0, 2 PASS lines
AC5  node scripts/gate-doc-integrity.mjs  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-10 | project-manager | Ticket cut: `docs/tickets/TKT-347-provider-journey-duplicate-tenant-user-rows.md` | draft; findings verified against HEAD at cut (auto_release.go:216/219/222/227/252, tenant_identity_bun.go:1119/1122/1125/1146, tenant_identity.go:355/392-396/422-431, enrollment.go:1340/1400, enrollment_bun.go:60-64/184/234/236, enrollment_wiring.go:417-421, ADR-040:96/104, TKT-331:63); no code, no ACs ticked; implementation blocked on the ruling |
| 2026-11-10 | Supervisor | Appended the user's live ggwp DB-report evidence + the TKT-348 interlock row to the Decision log; append-only | no ACs ticked, no ruling picked; the implement-side verification bars unchanged; interlock recorded so the identity ruling and the AAD-binding ruling land as one consistent contract for the provider population |
| 2026-11-10 | Supervisor | Recorded the user's 2026-11-10 ruling (universal sha256(tenant, tag) derivation for both roles) into the Decision log; audit bookkeeping | no ACs ticked; backfill disposition + dev-cluster authorization explicitly pending; the recorded blocker now covers only the backfill/migration gate, not the direction |

## Lettered subtickets

Cut 2026-11-10, implementing the universal-derivation ruling (Decision-log row dated 2026-11-10). Children share this parent's numeric ID (child convention; the uniqueness gate excludes lettered children). No landing SHAs yet — every child is `draft`; each child's close appends its SHA here in the same commit as its close evidence. One lane per child; one close bar each. Ordering: **347a/347b independent** (parallel-by-default — the resolver reads correctly against rows written either way) and **both precede 347c**; **347d trails 347a/347b** (its content depends on their landing decisions) and may land before or after 347c. Parent stays open (`draft`) until all four close and this ticket's ACs are re-pinned to the executed bars and green.

| Child | Type | Status | Priority | One-line scope | Clearest ADR ref |
| ----- | ---- | ------ | -------- | -------------- | ---------------- |
| [TKT-347a](TKT-347a-write-bind.md) | bugfix | draft | P2 | Write path: enrollment ceremony binds `DeriveAutoReleaseUserID(tenant, tag)` (sha256(tenant, tag)) for `c.consumer` and `c.independent`; `DeriveTenantUserID` stops being called on the enroll path (legacy read fallback → 347b) | ADR-025 §6 (routing-only untouched); [ADR-026:125](../adr/ADR-026-recording-key-hierarchy.md#L125) |
| [TKT-347b](TKT-347b-read-fallback.md) | bugfix | draft | P2 | Read path: sha-first resolution with v5 anchor derivation as legacy fallback ONLY for pre-existing rows; both login legs (`GetRecord` email arm + `ExchangeAssertion`) + resolver call sites; indistinguishability preserved both branches; mandatory security review at close | [ADR-025:105](../adr/ADR-025-tenant-isolated-identity.md#L105); [ADR-026:125](../adr/ADR-026-recording-key-hierarchy.md#L125) |
| [TKT-347c](TKT-347c-backfill.md) | bugfix | draft | P2 | Legacy v5 identity backfill migrator: per (anchor × tenant) one transaction re-keys v5-bound `users`/`ident`/`memberships`/`consumers`/`providers` onto sha ids; dry-run default; BLOCKED on 347a+347b closed AND explicit user authorization for anything beyond pgtest 15432 | [ADR-026:125](../adr/ADR-026-recording-key-hierarchy.md#L125); ADR-025 §6 |
| [TKT-347d](TKT-347d-docs-residual-sync.md) | bugfix | draft | P3 | Docs/residual sync: fix the false `DeriveTenantUserID` invariant doc comment (`tenant_identity.go:392-396`); ADR-025 §6 + ADR-026:125 pointer addenda (statuses unchanged); TKT-335 superseded-replacement row; TKT-141 F4 residual re-model (equal class); conditional TKT-125k/125l provenance rows; append-only | [ADR-025 §6](../adr/ADR-025-tenant-isolated-identity.md#6-shared-anchor-doctrine); [ADR-026:125](../adr/ADR-026-recording-key-hierarchy.md#L125) |

Parent-of-record for sequencing: TKT-347a and TKT-347b are wave 1 (both may run now, after their draft pre-flight loops accept); TKT-347c is wave 2 (starts only after both close + the user's explicit execution authorization); TKT-347d is wave 2 as well (starts after 347a/347b land). The parent's own close still requires children-closed + ONE parent-owned end-to-end AC, re-pinned to the executed bars at that time.

## Risks / open questions

- **Live ggwp rows already hold both ids** (row A from auto-release, row B from the ceremony). Any re-key (option 1) may fork live identities — login `sub` and every `user_id`-keyed tenant row must move together in one transaction per pair, venue-proven on pgtest 15432 **before** any dev-cluster step, and the dev/durable cluster is off-limits without explicit user authorization.
- **ADR-040 deviation already shipped** — implementation creates the anchor at click (D7 Step 3, ADR-040:104), not in the release transaction (D7 Part 2 / D4 round 9, ADR-040:96); parent ruling TKT-331:63 pins the as-built shape. Option 2 re-litigates that recorded ruling; options 1/3 leave it standing.
- **"Ghost" row B consumers party row** may break consumer-facing counts (intake providers counted as consumers via `consumers` party rows / `c.consumer` memberships) — the option-3 consumer-grant-fate ruling must address it explicitly.
- **The verifier's only home is row B's ident row** — any option that orphans or drops row B must state what happens to the stored OPAQUE verifier (the login credential); option 1 re-keys around it, option 2 avoids it forward-only, option 3 keeps it.
- **Unfixed doc comment risk (option 3)** — if option 3 is chosen, `tenant_identity.go:392-396` asserts a false invariant until fixed; future lanes may rely on it.
- Open question for the ruling: does the option-1 re-key direction (A→B vs B→A) change the TKT-335 mint hop (mint reads provider-side roles post-replacement)? Expected no — the mint replacement is id-agnostic — but the executor confirms against `TestAutoReleasedProviderMintReplacesConsumerMint` (AC4).

## Files touched (TKT-347)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-347-provider-journey-duplicate-tenant-user-rows.md | New ticket (this file) | — |
| docs/tickets/README.md | Index row appended (draft, P2) | — |
| docs/sessions/2026-11-10.md | Session section appended | — |
| docs/tickets/TKT-347a-write-bind.md | New lettered child — universal derivation on the write path | — |
| docs/tickets/TKT-347b-read-fallback.md | New lettered child — universal derivation on the read path (sha-first + v5 fallback) | — |
| docs/tickets/TKT-347c-backfill.md | New lettered child — legacy v5 backfill migrator (blocked: a+b closed + user authorization) | — |
| docs/tickets/TKT-347d-docs-residual-sync.md | New lettered child — docs/ADRs/comments/derivation residual sync | — |
