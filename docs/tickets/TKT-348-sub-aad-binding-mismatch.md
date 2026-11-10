<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-348 — Client wrap/unwrap `sub` binding mismatch (enroll email echo staged, JWT subject unwrapped) — decision ticket

- **Type:** bugfix
- **Priority:** P2
- **Tags:** crypto, frontend, architecture
- **Status:** draft
- **Responsible agent:** security (AAD ruling owner)
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending — only after the Decision-log ruling); frontend-qa (QA, pending); frontend-lead (closer, pending); security (consulted — ruling owner, pending)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`

## Goal

The client-side key-hierarchy pipeline binds an **unruled, inconsistent** `sub` across its four enrollment-time wraps and its login-time unwraps. This ticket exists to record that state precisely (including the partial mitigation landed by TKT-261), obtain a **binding ruling on the AAD `sub` referent** from security, and — only after the ruling — fix the binding so wrap and unwrap speak the same value on **every** call site, with the already-provisioned dev rows accounted for. Implementation is **blocked on the ruling** (recorded in the Decision log); no code change lands before it.

## Background / context

All findings below were verified against HEAD on 2026-11-10 by reading the named files (the tree is dirty with foreign lanes, but every cited path reads as cited). `file:line` citations are exact as of this cut, with one standing caveat: **this defect was found by code inspection, not by execution** — no live login was replayed to observe the failure, and no failing unwrap was captured. The failure mode is silent by design (see below), so its live frequency is unknown and must not be asserted. Where TKT-261 materially changed the tree, the change is recorded explicitly rather than asserted from memory.

### The ceremony ctx and the staged `sub`

- Enrollment stages the **enroll-finish echo** as the ceremony `sub`: `stageEnrollmentExportKey(exportKey, enrollFinish.sub)` at `apps/web/src/app/auth/register/page.tsx:107` (consumer path) and `apps/web/src/app/provider/join/provider-join-wizard-component.tsx:432` (provider-join wizard). `enrollFinish.sub` is the **enroll-start echo**, which is the email: the register page calls enroll-start/finish with `email.trim()` (`apps/web/src/app/auth/register/page.tsx:57`, also `:66-68`), and the wizard carries `ceremonyEmail` the same way (`provider-join-wizard-component.tsx:382,393`).
- The handoff stores it as `StagedEnrollmentExportKey.sub` with the doc comment "The tenant-local `sub` echoed by enroll-finish — the ceremony AAD input (TKT-125k line 73: 'what the client knows; what ceremony AAD needs')" — `apps/web/src/lib/crk/handoff.ts:196-205`. In fact the echoed value is the presented registration **email**, not a tenant-local sub.
- The birth wraps with it: `runPostEnrollmentCeremony(..., { tenantId, sub: stagedExportKey.sub }, salt)` at `apps/web/src/lib/auth/post-join-ceremony.ts:253-257` (birth path); the sealed path's CRK recovery uses the same binding at `:224-240` (`loginUnwrap(backend, { tenantId: input.tenantId, sub: stagedExportKey.sub }, …)`). Both call sites consume `takeEnrollmentExportKey()` at `:173` — the **in-memory staged value**, whatever it currently holds.
- `deriveRootKekWrapKek(backend, exportKey, rootKekWrapSalt, ctx.tenantId, ctx.sub)` → HKDF info `LP("csprng-rootkek-wrap-kek-v1") || LP(tenant) || LP(sub)` (`apps/web/src/lib/crk/ceremony.ts:774-803`; info builder `:464-471`; label `:240`). The CRK/KEK_identity/own-data legs carry the same `LP(tenant) || LP(sub)` tuple shape (see the inventory in `## Implementation details`). Provider KEK: `deriveProviderKek(... tenantId, sub)` with info `LP("csprng-provider-kek-v1") || LP(tenant) || LP(sub)` (`apps/web/src/lib/crk/ceremony.ts:413-425` (builder `:419-425`); label `:234`; `apps/web/src/lib/crk/provider-kek.ts:57-66`) and wrap AAD `LP(wrap_kid) || LP("provider-privkey-wrap") || LP("v1") || LP(tenant) || LP(sub)` (`ceremony.ts:439-453`, consumed at `provider-kek.ts:93-113`), called from `provision-provider-keys.ts:76-82` via `booking-leg.ts:239` (`wrapProviderLongTermPrivkey`) at the wizard's post-join leg (`post-join-ceremony.ts:334-341`).
- The own-data leg, the CRK wrap and the KEK_identity wrap all bind the same tuple shape at birth (`ceremony.ts:853`, `:914`, `:966`).

### The gateway echoes the presented email verbatim

- `apps/gateway/src/auth/auth.service.ts:384-435` — `enrollFinish` returns `sub: out.sub` where `out` returns `sub: input.sub`, i.e. the presented registration email (nothing tenant-local is minted for the email at this point; the bootstrap credential is a fresh `randomUUID()` minted separately at `:408-411`).
- `apps/gateway/src/auth/auth.controller.ts:136-182` — the `enroll` route returns `{ enrolled: true, sub: out.sub, tenant_id: '', … }` for the finish leg.
- So `enrollFinish.sub` == the presented email, on both populations.

### The JWT subject at login is a tenant-local user id

- `apps/core/internal/authz/signal_envelope.go:364` — `MintCoreJWT(ident.UserID.String(), tenantID, roles, mint)`: the JWT `sub` is the tenant-local user id. `DeriveTenancy` / `deriveTenancyInChannel` confirm the mint derivation source (`apps/core/internal/authz/mint.go:726` and `:766`).
- The mint for the provider population (the post-TKT-335 `ExchangeAssertion` replacement at `apps/core/internal/server/auth_grpc.go:223-247`) re-mints `sub = auto-release-derived id` (row A in TKT-347); consumers' JWT `sub` = row B (the anchor-derived id). See [TKT-347](TKT-347-provider-journey-duplicate-tenant-user-rows.md) for the row-A/row-B split. TKT-347's ruling may change **which** id a population's JWT carries; it does **not** repair this crypto binding.
- The login page unwraps with `{ tenantId: tokenResult.tenant_id, sub: tokenResult.subject }` — `apps/web/src/app/auth/login/page.tsx:164-169` (the unwrap ctx), and the own-data store handle binds the same at `:201-205`. Same tuple for the sealed-path CRK recovery in `post-join-ceremony.ts:224-240` — which uses the **staged** sub there, inconsistent with the login page (see below).

### TKT-261 (done 2026-10-12) already masked the consumer path — partially

This is the finding that narrows the brief's headline, and it is recorded here rather than asserted away:

- TKT-261 (`docs/tickets/TKT-261-ceremony-wrap-sub-mismatch.md`) cut the original wrap/unwrap mismatch as a P1 and **its ruling B landed the login-page re-stage**: at `apps/web/src/app/auth/login/page.tsx:136-139` the login flow re-stages the export key with `sub: tokenResult.subject` (the JWT subject), overwriting the email-bound staging from the register page before the dashboard post-join ceremony consumes it. The wrap on the **login surface** therefore binds the JWT subject by construction, matching the login-page unwrap, and TKT-261's ceremony-level pins make that re-stage load-bearing (`apps/web/src/lib/crk/login-unwrap-wiring.spec.ts`, the `sub`-binding block; negative pin at `:420-448`: email-shaped wrap vs UUID-shaped unwrap → `crk: unwrap failed`).
- **The provider-join wizard path did NOT get the re-stage.** The wizard stages email-bound at `provider-join-wizard-component.tsx:432` and then calls `runPostJoinCeremonyAndStore({ token, subject: tokenResult.subject, tenantId: tokenResult.tenant_id, provisionProviderKeys: true })` directly at `:482-487` — no `stageEnrollmentExportKey` re-bind in between. Inside the helper, `takeEnrollmentExportKey()` at `post-join-ceremony.ts:173` consumes the **email-bound** staging, so the birth wrap (`:253-257`), the sealed-path CRK recovery (`:224-240`), and the provider-KEK leg (`:334-341`, and `provision-provider-keys.ts:76-82` through `booking-leg.ts:239`) all bind the **email**, while `user_id` written to the store uses `input.subject` (the JWT subject, `:288`) and every login-time unwrap binds `tokenResult.subject`. For wizard-enrolled (provider-journey) users, the bundle birth is unopenable by the next login — and the wizard population is exactly the population of TKT-343 / TKT-345 / TKT-346 / TKT-347.
- The same gap applies to any surface that stages at enrollment and runs the ceremony in a page lifetime where the login re-stage never ran (a reload wipes the staging; a second visit stages afresh). The login surface is **masked by construction**; the wizard surface is **not**.
- TKT-261's pins cover the login page and the ceremony primitives. They pin the **current** re-stage mechanism, not the referent itself — under this ticket's ruling the masking mechanism may be replaced, strengthened, or kept; that is the ruling's call, not this ticket's.

### Why every unwrap fails closed — and silently

- `sub` enters both the HKDF `info` (derivation) and the AEAD `AAD` (binding) on both sides of every leg. Any divergence fails the GCM tag check and throws a generic `crk: unwrap failed`.
- The login page swallows the throw into `setCeremony('deferred')` (`apps/web/src/app/auth/login/page.tsx:209-212`) — indistinguishable, everywhere in the product, from "not yet wrapped". The wizard call is fire-and-forget with every failure swallowed inside the helper by design. Failures are invisible unless someone instruments `ceremony`.
- No path wires both sides with the same `sub` **for the wizard population**. Hermetic specs either feed the same ctx to wrap and unwrap by construction (they cannot see the mismatch), or — after TKT-261 — pin the login-page re-stage. No e2e exercises wizard-enroll → login with server-assigned values. The one primitive-level mismatch pin in the tree (`login-unwrap-wiring.spec.ts:420-448`) asserts the failure mode fails closed; it never drives the two call sites whose divergence is the production defect on the wizard path.

### ADR-026 tension

- [ADR-026:125](../adr/ADR-026-recording-key-hierarchy.md#L125) — verbatim: "**`user_id` scope:** every `user_id` in KDF info / storage rows is the **tenant-local `sub`** (opaque per-enrollment identifier), never a global user id or email. Rationale: global/email identifiers correlate tenancies at rest (backups included) and violate ADR-025 unlinkability (§2)."
- Landed code violates this on at least one side today: the wizard-path wrap binds an **email** (forbidden referent), and the unwrap binds the **JWT subject** (a tenant-local user id — plausibly the legal referent, but never equal to the email the birth bound). The consumer path post-TKT-261 binds the JWT subject on both sides, which is *closer* to ADR-026, but the referent was never **ruled**, and the enrollment staging still labels an email as `sub` at both staging sites.

### Found by inspection

This defect was found by reading the tree on 2026-11-10, not by execution. Every cited line was read; no unwrap was observed failing, no live replay was run. The failure mode is silent by design, so absence of a report is not evidence of absence. Treat the live frequency as unknown; treat the code paths as binding.

## Scope

- In scope:
  - **(a) Recording the diagnosis** — done in this file; this ticket is the tracking artifact the state lacked (TKT-261 masked the consumer surface without ruling the referent).
  - **(b) Obtaining and recording the ruling** — the AAD `sub` referent, owner: **security** (recorded in the Decision log with owner + reasoning + citations). This ticket **BLOCKS** implementation on it. The implementer MUST NOT pick.
  - **(c) Executing the ruling** — patching the call sites so wrap and unwrap speak the ruled `sub` on **every** surface (register, dashboard, login, provider-join wizard, sealed-path recovery, provider-KEK leg), plus pins that fail if the two sides diverge again (exact bars pinned at ruling time, see ACs).
  - **(d) Backfill disposition for already-landed rows** — the dev venue (`tenant_ggwp`) holds rows wrapped under email-bound `sub` (every wizard-birth bundle) plus, possibly, bundles from before TKT-261 on the consumer path. Their disposition (re-enroll / dev-data wipe / accepted residue with documentation) is stated at ruling time; execution touches dev infrastructure only with explicit user authorization.
- Out of scope / non-goals:
  - Implementing any option **before** the ruling lands (dispatching a dev lane earlier is a gate violation).
  - TKT-125r (KEK_identity storage/transport — separate close bar); the placeholder rootKEK / `CRK_ROOTKEK_UNPINNED` gate (ADR-017 / TKT-070); the `wrappedKekIdentity` DTO gap (TKT-125r); TKT-347's row-A/row-B convergence (interlinks, does not repair this binding — see the boundary table).
  - Changing ADR-026 itself — the ADR lane owns ADR edits; this ticket only records the tension and the ruling.
  - Any live dev-cluster execution without explicit user authorization recorded in the Decision log.

### Scope boundary (interfaces consumed)

| Interface / ticket | This ticket owns | Other ticket owns |
|---|---|---|
| TKT-261 login-page re-stage (`login/page.tsx:136-139`) | **Consumed as landed** — the referent ruling may keep, replace, or strengthen it; this ticket pins the referent, not the mechanism | TKT-261 is `done`; its re-stage and pins stand as landed until the ruling says otherwise |
| TKT-125i login unwrap wiring (`loginUnwrap`, `login/page.tsx:164-169`) | Nothing in the unwrap construction — the ctx **value** is what the ruling changes | TKT-125i is `done`; the wiring stands as landed |
| TKT-125l client ceremony write wiring (`post-join-ceremony.ts`) | The ctx binding inside the birth/sealed paths (`:173`, `:224-240`, `:253-257`, `:334-341`) per the ruling | TKT-125l is `done`; the store transport stands as landed |
| TKT-347 row A / row B convergence | Nothing — interlinks: converging identities does **not** repair this crypto binding; naming the interplay, not depending on it | TKT-347 (draft) owns identity convergence; this ticket never edits its scope |
| TKT-331p wizard wrapped-keys provisioning (`provider-join-wizard-component.tsx:432`, `:482-487`) | The wizard staging/call-site binding per the ruling — the exact surface where the residual live defect sits | TKT-331p is `done`; the call-site wiring stands as landed; this ticket re-binds `sub` only |
| TKT-331k store `user_id == JWT sub` cross-check | Unchanged — the ruling must not break the server's `user_id` cross-check | Server-side check stands |
| ADR-026:125 | Records the tension and the ruling's reading of it; **never edits the ADR** | ADR lane owns ADR edits |
| Live dev-cluster rows wrapped under email | Backfill/disposition decision at ruling time; execution per ruling | Dev-cluster execution only with explicit user authorization |

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce (wizard path — the residual live defect)**

1. On the dev stack, as a provider-journey user: submit an intake, reach the provider-join wizard, complete the password stage — the wizard stages the export key with `sub = enrollFinish.sub` == the presented email (`provider-join-wizard-component.tsx:432`), and the gateway echoes the email verbatim (`apps/gateway/src/auth/auth.service.ts:384-435`, `auth.controller.ts:168-181`).
2. At accept time the wizard calls `runPostJoinCeremonyAndStore({ token, subject: tokenResult.subject, …, provisionProviderKeys: true })` (`:482-487`) without re-staging; the helper consumes the email-bound staging (`post-join-ceremony.ts:173`) and births the bundle with ctx `sub = <email>` (`:253-257`).
3. Log in on a fresh page lifetime: the login page re-stages the export key with `sub = tokenResult.subject` (a tenant-local v5 user id; `login/page.tsx:136-139`), then the unwrap binds the same value (`:164-169`).
4. The stored bundle's wraps (HKDF info + AEAD AAD) bind the email; the unwrap binds the user id → GCM tag check fails → generic `crk: unwrap failed` → login catch → `setCeremony('deferred')` (`:209-212`). Nothing is surfaced; the user sees a normal successful login.

**Expected:** wrap and unwrap bind the same `sub` (whatever the security ruling pins), so the birth is openable at the next login.

**Actual:** wrap binds the enrollment-time email echo (the wizard never re-stages); unwrap binds the JWT subject; every wizard-birth bundle is unopenable, silently.

**Reproduces on:** HEAD on 2026-11-10 by inspection (all cited lines read this cut). Not executed live — no login was replayed; the consumer path is masked by the TKT-261 login re-stage, so the live population that exhibits this is the wizard/provider-journey one.

**The fix** — **NOT YET CHOSEN.** This is a decision ticket: the fix direction is the ruling this ticket obtains. The candidate fixes are enumerated with trade-offs in the Decision log (row dated 2026-11-10, "three ruling options"). Any option touches crypto/key handling → the **full QA-stage code review** applies regardless of line count. Note the existing primitive-level fail-closed pin (`login-unwrap-wiring.spec.ts:420-448`) is necessary but not sufficient: it drives `ceremony.ts` directly and never the two divergent call sites.

## Implementation details

This section pins the **ruling space**, not the fix. Each option names its steps, its verification bar, and its rollback. A detail the ticket does not fix is explicitly deferred to the ruling; the ticket is not dispatchable until the ruling lands.

**Common claim bars (runnable now, all must hold):**

- `rg -n "stageEnrollmentExportKey\(exportKey, enrollFinish.sub\)" apps/web/src` → exit 0, ≥ 2 hits (the two enrollment staging sites);
- `rg -n "sub: tokenResult.subject" apps/web/src/app/auth/login/page.tsx` → exit 0, ≥ 2 hits (unwrap ctx + own-data handle);
- `rg -n "sub: stagedExportKey.sub" apps/web/src/lib/auth/post-join-ceremony.ts` → exit 0, ≥ 3 hits (sealed recovery + birth + nothing else);
- `rg -in "email" apps/web/src/lib/crk/ceremony.ts apps/web/src/lib/crk/provider-kek.ts apps/web/src/lib/crk/booking-leg.ts` → matches are comment/doc-only, zero tuple bindings (AC4's referent).

**AAD/info tuple inventory (every `LP(...)|| LP(tenant) || LP(sub)` construction in the client pipeline, with file:line):**

| # | Construction | Info/AAD builder | Binding sites (file:line) |
|---|---|---|---|
| 1 | `csprng-rootkek-wrap-kek-v1` HKDF info (registry row R5a) | `buildRootKekWrapKekInfo` — `ceremony.ts:464-471` (label `:240`) | derive `:781` (`deriveRootKekWrapKek`); wrap-site `:1174` (birth), `:1510` (unwrap) |
| 2 | `rootkek-wrap` AAD | `buildRootKekWrapAad` — `ceremony.ts:481-495` | consumed inside `wrapRootKek` / `unwrapRootKek` (CRK root, row R5a) |
| 3 | `identity-crk-wrap` AAD (KEK_identity row 5) | `buildIdentityWrapAad` — `ceremony.ts:524-540` (purpose `:254` `IDENTITY_WRAP_PURPOSE`) | seal `:853-861` (`runCrkCeremony`); open `unwrapKekIdentity` `:1240-1260` |
| 4 | `wrapped-crk` AAD (CRK under KEK_identity, row 6) | `buildCrkWrapAad` — `ceremony.ts:614-648` | seal `:904-930` (`wrapCrkUnderKekIdentity`); open `:1272-1290` (`unwrapCrkUnderKekIdentity`) |
| 5 | `csprng-own-data-kek-v1` HKDF info (row 8 / S5.1) | `buildOwnDataKekInfo` — `ceremony.ts:554-557` (label `:277`) | derive `:966` (`deriveOwnDataKek`) |
| 6 | own-data wrap AAD (row 8 / S5.2) | `buildOwnDataWrapAad` — `ceremony.ts:570-578` → `buildCrkWrapAad` | seal inside `runOwnDataLeg` (called `:875`) |
| 7 | `csprng-provider-kek-v1` HKDF info (row 7) | `buildProviderKekInfo` — `ceremony.ts:419-425` (label `:234`) | derive `provider-kek.ts:57-66` (`deriveProviderKek`); wrap `provider-kek.ts:93-113` |
| 8 | `provider-privkey-wrap` AAD (row 7) | `buildProviderWrapAad` — `ceremony.ts:440-453` (purpose `:437` `PROVIDER_WRAP_PURPOSE`) | seal `provider-kek.ts:93-113`; open `provider-kek.ts:118-135` |
| 9 | provider leg call site | `wrapProviderLongTermPrivkey` — `booking-leg.ts:239` | `provision-provider-keys.ts:76-82` → wizard `post-join-ceremony.ts:334-341` |

All nine carry the identical `LP(tenant) || LP(sub)` tail. The ruling re-binds `sub` in **all nine** — anything less leaves at least one leg unopenable.

### Option A — Enroll-finish echoes the tenant-local `sub`

Steps: (i) gateway `enrollFinish` contract change — `out.sub` becomes the caller's tenant-local `sub` (bound to the caller, not an oracle; the caller created it); the exact value and the derivation point (anchor-derived v5 computed at enroll-finish vs at ceremony) are **pinned by security at ruling time** — today no tenant-local `sub` exists at enroll-finish for either population, so this option implies creating/deriving it there (or an ADR-noted contract change); (ii) both staging sites and the handoff carry that value as before (no client change to the staging shape); (iii) JWT-subject-based unwrap ctx and the own-data ctx switch to the new convention; (iv) intake/provider population: row A exists from auto-release — interaction with TKT-347's ruling is real and must be stated in the ruling row; (v) store/read cross-checks (`user_id == JWT sub`) unchanged; (vi) venue/hermetic bars pinned at ruling time.
Migration cost for already-landed ggwp rows: all bundles wrapped under email are stranded; disposition required (re-enroll / dev wipe) at ruling time.
Rollback: revert gateway commit + client commits; blobs sealed under the new convention stay bound to it (forward-only; dev wipe for pre-ruling rows).
Call sites that change: gateway `auth.service.ts` (enroll-finish), `auth.controller.ts` (enroll), core enroll-finish wiring if the value is derived there, both staging sites' **value source** (not shape), `login/page.tsx` unwrap ctx + own-data handle, `post-join-ceremony.ts` (ctx now consumes input.subject / staged re-bind per ruling), provider-KEK leg, store cross-check documentation, fixtures.
Best fit for ADR-026:125's text. Largest contract surface: one server-side change + every client call site.

### Option B — Bind both sides to the JWT subject (`user_id`)

Steps: (i) the birth ctx consumes `input.subject` (the JWT subject available in `runPostJoinCeremonyAndStore` on **every** surface — dashboard `useEffect` at `dashboard/page.tsx:110-124`, wizard `:482-487`) instead of `stagedExportKey.sub`; the login re-stage (`login/page.tsx:136-139`) becomes redundant and may be kept as belt-and-braces or removed per the ruling; (ii) the sealed-path recovery (`post-join-ceremony.ts:224-240`) switches to `input.subject`; (iii) the provider-KEK leg (`:334-341`, `provision-provider-keys.ts:76-82`) switches likewise; (iv) two staging sites keep staging but their `sub` field stops being the ctx source (or staging narrows to exportKey-only — ruling picks); (v) no server change.
Migration cost for already-landed ggwp rows: everything wrapped under email on the wizard path is stranded (identical to A); disposition at ruling time.
Rollback: revert client commits; dev rows re-enroll/wipe.
Call sites that change: `post-join-ceremony.ts` (`:173`, `:224-240`, `:253-257`, `:288` is already `input.subject`, `:334-341`), `provision-provider-keys.ts` (parameter semantics), `login/page.tsx` (re-stage retained or removed per ruling), both staging sites (field kept for compat or narrowed), fixtures/specs (TKT-261's pins re-asserted or superseded).
Smallest code delta; no server change; the subject IS available at every post-join call site (verified: dashboard `:110-124`, wizard `:482-487`; register→login→dashboard order confirmed). Unlinkability impact slightly worse or equal (user id is still opaque and per-tenant). Available **today** with no contract change — that is its real advantage. The JWT-sub for the provider population is row A (mint re-mint, `auth_grpc.go:223-247`) and for consumers is row B — the ruling must state which is bound, and note the TKT-347 interplay.

### Option C — Bind both sides to the email

Steps: both sides bind `enrollFinish.sub` (email) — staging unchanged; login unwrap ctx + own-data handle switch to a recoverable email (it is **not** recoverable from the JWT at unwrap time today — the JWT carries the user id, not the email; this option implies server-side exposure of the email in the login response or a lookup, another contract change).
Migration cost: rows wrapped under email remain openable (zero migration).
Rollback: n/a (no migration).
KDF tuples would carry plaintext email at rest in tenant schemas — direct ADR-025/ADR-026 unlinkability violation (cross-tenant correlation at rest, backups included). **Record and reject unless security overrules.** Its only virtue is zero migration cost, and that is not a security property.

**All options — backfill cost for already-landed ggwp rows:**
- A/B: every bundle birthed on the wizard path (and any consumer bundle birthed before TKT-261's re-stage) is unrecoverable; venue 15432 proves the new binding first; the **dev** cluster backfill (if any) requires explicit user authorization recorded in the Decision log — otherwise the disposition is dev-data wipe / re-enroll, stated at ruling time.
- C: no backfill; accepted epilogue is ADR-025/ADR-026 amendment (rejected unless security overrules).

ACs are parameterized on the ruling outcome. AC1, AC2, AC4, AC5 are mechanically checkable from this cut. AC1's and AC3's exact bars are pinned once the ruling lands — that is this ticket's **documented blocker**, not vagueness: until then the ticket is not dispatchable. The plan below is structured ruling-first so promotion review can grade it.

## Prerequisites

- No infra required for the hermetic reproduction/pins (Jest over the WASM crypto backend; the suite is infra-free).
- Any **live** replay on the dev venue (ggwp) requires explicit user authorization, recorded in the Decision log first — the lane never improvises dev-cluster access, and never points isolation-relevant assertions at the durable cluster (pgtest 15432 is the only venue, and this ticket's crypto proof does not use it).

## Plan

1. **PM cut** (this slice): cut this ticket from the template, paste the verified findings, mirror the README index row, append the session section, gates green, one atomic commit `Refs: TKT-348`.
2. **Obtain the security ruling** on options A/B/C (**BLOCKED — recorded as such in the Decision log**). No dev lane is dispatched before the ruling row lands. If a ruling lands, the execution bars (test names, fixture shapes, backfill disposition, AC1/AC3 pinning) are recorded in it in the same change.
3. **Implement per the ruling** across every leg in the inventory (all nine rows), with the re-bind plus pins that fail if the two sides diverge again; record the executed bar in the Decision log in the same change as the landing commit(s).
4. **Backfill disposition** for already-landed ggwp rows — stated explicitly at ruling time and carried out per the ruling (or explicitly waived/accepted in it); never executed without the recorded authorization.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suites with coverage (`pnpm nx run @csprng/web:test --testPathPatterns='(crk|post-join-ceremony|dashboard|provider)' …`), run static analysis (`npx tsc --noEmit`, `npx eslint <paths>`), and **have the team lead (frontend-lead) perform the code review** — crypto/key-handling risk class, seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit`; flip `Status` and mirror the README index row in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-10 | Cut TKT-348 as a **decision ticket** (draft, bugfix, P2, owner security) recording the client-side wrap/unwrap `sub` binding mismatch; implementation **blocked** on a binding ruling recorded here before any code change lands | The fix direction is a crypto-contract decision — which referent the AAD/HKDF tuples bind (email echo vs JWT subject vs a tenant-local sub the enroll-finish would mint) — with unlinkability consequences (ADR-026:125), migration consequences for already-landed dev rows, and a server-contract option on the table. An implementer must not invent that contract. The finding came from code inspection on 2026-11-10; a wrong binding shipped under time pressure is worse than an unsigned binding. Same reasoning as TKT-347. | Fixing inline under TKT-261 — rejected: TKT-261 is `done` and fixed the login surface only. Folding into TKT-125r — rejected: it owns the KEK_identity storage/transport leg, not the referent. Folding into TKT-331p — rejected: WIP-wired wizard call site, not the contract. Any implementation before the ruling — rejected: that is this ticket's recorded blocker; dispatching a dev lane early is a gate violation. |
| 2026-11-10 | **Partial mitigation recorded: TKT-261's login-page re-stage masks the consumer path by construction; the wizard path remains exposed.** The original headline ("every wrapped key is unopenable") is corrected to the residual truth: (i) `login/page.tsx:136-139` re-stages the export key with `tokenResult.subject` at login, so consumer-population wraps and unwraps both bind the JWT subject in one page lifetime; (ii) the provider-join wizard stages email-bound (`provider-join-wizard-component.tsx:432`) and calls `runPostJoinCeremonyAndStore` directly (`:482-487`) without re-staging, so wizard-birth bundles and wizard sealed-path recoveries bind the email while the next login's unwrap binds the user id; (iii) the AAD referent has still never been **ruled**, and ADR-026:125's text ("never … email") is violated by the wizard birth regardless of the consumer masking. | The tree changed under the inspection that produced the original framing, and the ticket must be true of the tree it ships against — a decision ticket that overstates the blast radius invites the wrong fix (e.g. reverting TKT-261's masking as "the cause"). Recording the residual precisely scopes the ruling: it must cover the wizard surface, the sealed path, the provider-KEK leg and the staging-site semantics, not just the login page. The staging sites still label an email as `sub` — that, not only the wrap ctx, is part of what the ruling must decide. | Leaving the headline as "everything is broken" — rejected: false against HEAD since 2026-10-12; would misdirect the ruling and double-fix a masked surface. Treating TKT-261 as the fix — rejected: it is a mechanism, not a referent ruling; it binds the JWT subject *today* on one surface and nothing constrains the next surface, which is how the wizard leaked through. |
| 2026-11-10 | Three ruling options on the table — **no winner picked; the ruling is this ticket's deliverable.** **(A) Enroll-finish echoes the tenant-local `sub`** — gateway contract change; best textual fit for ADR-026:125; largest surface (server + all client call sites); requires pinning when/where the tenant-local sub first exists per population; migration = stranded ggwp rows (re-enroll/wipe). **(B) Bind both sides to the JWT subject** — smallest delta, no server change, executable today (subject is present at every post-join call site: dashboard `:110-124`, wizard `:482-487`); keeps the TKT-261 masking semantics everywhere; unlinkability equal or slightly worse; the provider population binds row A's id, consumers row B's — the ruling states that explicitly and names the TKT-347 interplay. **(C) Bind both sides to the email** — zero migration cost; plaintext email in every KDF/AAD tuple at rest; direct ADR-025/ADR-026 unlinkability violation; requires the email to become recoverable server-side at unwrap time; record and reject unless security overrules. Each option lists rollback; all three require dev-row disposition at ruling time. **RULING: pending** (owner: security; this row is the blocker record) | The referent is the security contract this ticket exists to pin. Cutting without the options would force the ruling into chat; picking a winner at cut time would usurp the security ruling. The migration cost is unavoidable under every honest option except C, so the disposition of already-landed ggwp rows must be ruled together with the binding, not after. | Picking B at cut time (it is the "obvious" one) — rejected: the obviousness is exactly what a ruling exists to ratify or reject, and B's row-A/row-B semantics under TKT-347's pending ruling are not self-evident. A fourth option (mint a per-enrollment opaque "wrap sub" unrelated to both) — not pinned here because it adds a new identifier domain with no consumer (the store and JWT already bind the tenant-local sub) and would strand every existing row; security may raise it at ruling time. |

## Acceptance criteria

<!-- Draft. AC1 and AC3 pin their exact bar at ruling time — the documented blocker
     (same pattern as TKT-347 AC3). AC2, AC4, AC5 are mechanically checkable now. -->

- [ ] AC1 — **Reproduction recorded.** Either a hermetic red test at the **wiring** level (birth via the wizard call shape — email-staged staging, JWT-subject store `user_id` — unwrap with JWT-subject ctx → AEAD fails on the current wiring) or one live replay on the dev venue (**user-authorized only**) showing `ceremony('deferred')` with no decrypt on a freshly enrolled ggwp email. **The exact bar is pinned at ruling time — until then AC1 is not tickable; that is this ticket's documented blocker.** Note: the existing primitive pin (`login-unwrap-wiring.spec.ts:420-448`) does **not** satisfy AC1 — it never drives the call sites.
- [ ] AC2 — **Ruling recorded with owner + reasoning:** `rg -n "RULING: \*\*(A|B|C)" docs/tickets/TKT-348-sub-aad-binding-mismatch.md` matches a dated Decision-log row whose reasoning cell names the owner (security), the why, the citations (ADR-026:125 et al.), the dev-row disposition for already-landed ggwp rows, and the exact bars pinning AC1/AC3/AC4. (The `RULING: pending` marker in this cut becomes the concrete option only when the ruling lands — this AC is untickable until then.)
- [ ] AC3 — **Post-ruling red→green:** the reproduction in AC1 passes with the ruling applied — exact command pinned at ruling time (expected shape: `pnpm nx run @csprng/web:test --testPathPatterns='(post-join-ceremony|login-unwrap-wiring|provider)' …` → exit 0 with the named test green and no new failures). Pinned at ruling time; until then, untickable.
- [ ] AC4 — **Unlinkability bar:** no plaintext email appears in any AAD/info tuple construction — `rg -in "email" apps/web/src/lib/crk/ceremony.ts apps/web/src/lib/crk/provider-kek.ts apps/web/src/lib/crk/booking-leg.ts` matches comment/doc text only; zero tuple bindings carry an email-shaped value; no fixture stamps an email-shaped literal as the `sub` bound by a **live** code path (pinned exactly at ruling time).
- [ ] AC5 — **Doc integrity:** `node scripts/gate-doc-integrity.mjs` exits 0 (REGRESSION 0) after all edits for this ticket.

## Verification

Cut-time gates (this slice, 2026-11-10) are recorded in `## Audit` and the session log; the implementation-time verification block is pinned at ruling time and pasted here by the implementer:

```
AC2  rg -n "RULING: \*\*(A|B|C)" docs/tickets/TKT-348-sub-aad-binding-mismatch.md  → exit 0 (after ruling lands)
AC4  rg -in "email" apps/web/src/lib/crk/ceremony.ts apps/web/src/lib/crk/provider-kek.ts apps/web/src/lib/crk/booking-leg.ts  → comments only
AC5  node scripts/gate-doc-integrity.mjs  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-10 | project-manager | Ticket cut: `docs/tickets/TKT-348-sub-aad-binding-mismatch.md` | draft; findings verified against HEAD at cut by reading (register/page.tsx:57,66-68,107; provider-join-wizard-component.tsx:382,393,432,482-487; handoff.ts:196-205; post-join-ceremony.ts:173,224-240,253-257,288,334-341; login/page.tsx:136-139,164-169,201-205,209-212; dashboard/page.tsx:110-124; ceremony.ts:234,240,254,277,419-425,439-453,464-471,481-495,524-540,554-557,570-578,614-648,774-803,:853,:904,:966,:1174,:1240,:1272,:1510; provider-kek.ts:7,50-66,93-135; booking-leg.ts:239; login-unwrap-wiring.spec.ts:420-448; gateway auth.service.ts:384-435, auth.controller.ts:136-182; core signal_envelope.go:364, mint.go:726,766, auth_grpc.go:223-247; ADR-026:125 verbatim); TKT-261 re-stage verified at login/page.tsx:136-139; no code, no ACs ticked; implementation blocked on the security ruling |

## Risks / open questions

- **Priority rationale (P2, recorded per the priority directive).** Impact if live: total loss of unwrapped key material for every wizard-birthed bundle (provider journey) and, pre-TKT-261, consumers — but the failure is **fail-closed denial**, never exposure or corruption: no data is destroyed, no wrong answer is returned, no isolation boundary is crossed, and the consumer surface is currently masked. It is a data-integrity-class risk in landed code, not an active breach (P0) and not a wrong committed answer to a real caller (P1); if the ruling reveals a live-population exposure (e.g. email recoverable in logs or responses), re-level at ruling time.
- **Silent total loss, indistinguishable from "not yet wrapped".** The login catch defers (`login/page.tsx:209-212`); the wizard swallows; the store read re-births only on a 404; no telemetry fires. Any fix must keep the failure closed and — at ruling time — decide whether the deferral gains a signal (never a silent success claim).
- **TKT-261 masking is load-bearing and fragile.** The consumer path depends on a same-lifetime, in-memory re-stage surviving from login to dashboard. A reload between login and the ceremony, a second authenticated surface visiting the ceremony, or a future refactor of the staging sites re-exposes the consumer path without any code "breaking". The ruling should state whether the re-stage is kept as redundancy once the referent is fixed.
- **Sealed-path recovery inconsistency.** `post-join-ceremony.ts:224-240` unwraps with the **staged** sub while the login page unwraps with the JWT subject; even today, on a lifetime where the re-stage ran, these agree — remove the re-stage (or re-stage differently) and they silently diverge.
- **Hermetic blindness.** Every existing spec either shares one ctx value between wrap and unwrap or pins the re-stage mechanism; none pins the referent contract against the two call sites. The AC1/AC3 bars must close that hole, not just add another shared-ctx test.
- **ADR-026:125 tension.** The two sides of the wrap both violate or strain the rule today (email on the wizard birth; an unruled JWT subject on the unwrap). The ruling's reading of ADR-026:125 is load-bearing for every future AAD tuple in the recording/booking hierarchies, not just this leg.
- **TKT-347 interplay.** TKT-347's row A / row B convergence ruling changes **which** id the provider population's JWT `sub` carries; it does not repair this crypto binding, and this ticket does not repair the identity duplication. Conversely, ruling B here binds the JWT subject — whatever it is on the day — so TKT-347's outcome propagates cleanly; ruling A binds a tenant-local sub the gateway would mint — also TKT-347-clean, but the derivation point (enroll-finish vs ceremony) must be coordinated with the TKT-347 ruling so both tickets pin the same value.
- **Dev rows already landed.** ggwp holds bundles wrapped under email-bound ctx (every wizard-birth). Options A/B strand them; option C (rejected) would not. Disposition is a ruling-time decision; execution on the dev cluster requires explicit user authorization — absent it, the lane stops and records the missing path.
- **Review class.** Any option touches crypto/key handling → the full QA-stage code review applies regardless of line count (A floor, frontend-lead, `## Audit`, `L8`).
- Open question for the ruling: should the staging handoff narrow to exportKey-only (the `sub` field becomes vestigial), or keep `sub` for the (ruled) referent? The implementer must not decide this.
- Open question for the ruling: does the fix keep the login re-stage as belt-and-braces, or remove it once the birth ctx binds the JWT subject directly?

## Files touched (TKT-348)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-348-sub-aad-binding-mismatch.md | New ticket (this file) | — |
| docs/tickets/README.md | Index row appended (draft, P2) | — |
| docs/sessions/2026-11-10.md | Session section appended | — |
