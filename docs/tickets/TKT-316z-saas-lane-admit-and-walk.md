<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316z — ADR-027a consuming build: the SaaS-lane own-row perimeter admit + the end-to-end admin `/onboarding/*` walk (child of TKT-316)

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, frontend, security
- **Status:** draft
- **Responsible agent:** project-manager (cutter) — **dispatch owed to the user; nothing below dispatches at this file's HEAD**
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-19); (pending) backend-dev (ops-edge carrier); (pending) backend-dev (core ValidateBootstrap RPC); (pending) frontend-dev (SaaS-wizard copy/wiring as required by the ruling-A lane); (pending) testing; (pending) QA-static + code review; (pending) team lead (close verdict)
- **Created:** 2026-11-19
- **Linked ADRs:** [ADR-027a](../adr/ADR-027a-saas-bootstrap-on-tenant-origin.md) — **`reviewed` 2026-11-19 at `e9817097`; both halves ACCEPT (security B @ `d72def8e`; backend-lead B+ @ `1f18c9b5`); `accepted` is the user's alone — this ticket dispatches only on the user's word** · [ADR-027](../adr/ADR-027-b1-admin-surface-separation.md) — the two-origin discipline · [ADR-004b](../adr/ADR-004b-ephemeral-first-admin-scope.md) — the FA passport discipline (accept-to-flip) · [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) — the two-phase machine · [ADR-0012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) / [ADR-012d](../adr/ADR-012d-platform-stripe-catalog-provisioning.md) — the catalogue substrate · [ADR-008a](../adr/ADR-008a-connect-adoption-tenant-marketplace.md) — the marketplace settlement seam
- **Linked tickets:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) (parent family, draft lane) · [TKT-277g](TKT-277-adr027-admin-surface-replacement.md) (frozen-web-lane path-preservation proof) · [TKT-316o](TKT-316o-ephemeral-passport-session.md) (the accept-to-mint passport ride; this lane binds at the accept boundary) · [TKT-316p](TKT-316p-live-e2e-harness.md) (downstream still NOT dispatched at this cut)
- **Linked sessions:** `docs/sessions/2026-11-19.md`

## Goal

Deliver the consuming lane for ADR-027a: after this ticket closes, `apps/admin/:3002/onboarding/*` runs its walk end-to-end against the frozen-web-lane-equivalent `tenantJourneyApi` with **bootstrap-credential bearer discipline** (founder-side Phase-1), mint+accept the first-admin via the same accept-to-flip seam TKT-316o just built, and reach provisioning green under `complete`.

No other gate or lane is widened. The perimeter at `localhost:3002` stays split-by-operator-of-step per the ADR-027a scope pin; the founder never becomes tenant-scope; the FA rides the tenant lane only.

This ticket is **draft**. It authorises no build until the user's dispatch word at a recorded HEAD.

## Requirements (binding implementation rules)

- **R1 — Bootstrap admission is exactly the nine-route own-row set.** The admin-edge predicate `IsBootstrapJourneyForOrigin` (`apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs:207`) is widened by **one OR** — `origin == AdminSurfaceOrigin.Tenant` in addition to `Operator` — never a second class, never widened set, never widened method. Supersedes: none.
- **R2 — The perimeter keeps and inherits byte-identical 404.** Every eight-lane seam admits or refuses to the same `Generic404Body` byte (D4 pin); no 403-vs-404 differential at any seam (edge, handler, CompleteStageGate, core). Supersedes: none.
- **R3 — Own-row own-row compare is the authorization predicate, never a role.** On the own-row set, sessionless calls pass only if the validated credential's `BoundTenantId` ordinal-equals the slug-resolved row (via `GetTenant`) at the core seam; unbound passes only at `POST /v1/tenants`; wrong-slug refuses. Supersedes: none.
- **R4 — `/complete` admits the sessionless own-row-bound founder iff the bound-row compare passes AND the tenant stage is `{wizard_in_progress, provisioning}`; the session-bound path is unchanged at every byte.** (Ruling A, 2026-11-19 verbatim: "the sessionless bound founder topology admits; session-bound unchanged".) Supersedes: none.
- **R5 — The handler is never unguarded.** Each own-row handler calls `RequireMatchingTenant` (or its extension) **before any domain work**; the extension admits the bound founder's rows; the rejection path writes exactly one audit row and returns byte-identical 404. Supersedes: none.
- **R6 — Audit residue is honest.** Every admitted request carries exactly one gate row (`IAdminJourneyAuditSink.Record`) and, once `Audit()` is extended to the carrier, exactly one handler row; no double-write; `binding=bound|orphan|unbound` + `authorizer=bearer|session` discipline; no role ever named for the founder pre-accept. `Audit()` null-session early-return stays; the **extension is a binding acceptance criterion of this ticket — it does not close without it**. Supersedes: none.
- **R7 — The frozen lane is never edited.** No byte of `apps/web/src/app/onboarding/*` changes; no mirror/copy/"parity fix" of admin-specific divergence is performed; parity is caller-visible only and proven at TKT-277g; the admin lane carries the own-wired-but-different `tenantJourneyApi` shape verified by the 277g path-preservation proof. Supersedes: none.
- **R8 — First-admin surface stays scoped.** The FA admission is unchanged from HEAD: `IsTenantAdminRouteFor` allowlist, `/tenant-onboard/*` only; everywhere else, 401/404 byte-identical; never widened. Supersedes: none.
- **R9 — No backfills, no rewrites.** No migration of existing tenants; no retroactive widening; schema/model edits happen only at a carry-lane (`PublicModels()`→`migrate diff`) per Go-first rules at the consuming ticket; this ticket does **not** cut migrations. Supersedes: none.
- **R10 — `/complete` stage window is read via `GetTenantAsync` + `journeySession`-to-`authorizeRow` at core.** The edge does NOT re-implement the registry compare; the gate's own-row proof is core's existing `authorizeRow` pass-through; any exception is caught and maps to byte-identical 404; the session-less branch never reads a session row that does not exist. Supersedes: none.
- **R11 — `tenants.class ∈ {1, 2}` closed two-value enum on the tenants row, bound at `CreateTenant`.** `1 = tenant-as-org`, `2 = tenant-market-operator`; never NULL; never a default; CHECK `IN (1,2)`; the discriminant rides `GetTenant`/`GetStatus`; no extra join on any read path; routing never reads a separate carrier at any own-row seam. Supersedes: none.
- **R12 — `tenant_{tid}.orgs.tenants_row` sentinel is atomic with the create; no third value permitted.** Every `public.tenants` row minted through this lane carries a matching `tenant_{tid}.orgs` row at the same `CreateTenant` commit with `tenant_id = uuid.Nil`; the table CHECK stays `tenant_id IS NULL OR tenant_id = '00000000-0000-0000-0000-000000000000'`; `NULL` rows are member-provider participants (FA lane, never this lane); a third value is forbidden by the CHECK. Cross-carrier drift refuses at the gate/write seam — one carrier holds the discriminant (`tenants.class`), the other (`orgs` sentinel) holds the invariant proof and is never a join key to `public.tenants`. Supersedes: none (extends ADR-038a D7/D8 by addition, never edit).

- **R13 — The contract-acknowledgement act is rendered inside the SaaS-lane wizard walk as a named step; never outside it.** The act is a ceremonial, single-bit byte affirming the platform-services agreement is settled and executed-in-fact on behalf of this tenant; the page renders only after `team` (all seats accounted for) and before `complete` dispatch; the act never admits independently of the wizard's own-row own-bound admits set; its render never grants admission alone — the `/complete` gate is the sole admission path; the page's refusal renders the ADR-041 D6 recovery affordance. Supersedes: none.
- **R14 — The contract-acknowledged byte is single-bit, single-source, never reverts TRUE→FALSE; `complete` admits only on TRUE; never a free-form string, never a multi-enum, never duplicated onto the FA side of the walk; never settable by the operator-of-step class that cannot execute the SaaS-lane obligation (the B1 founder / tenant admin with `b2.org_admin_first`).** Supersedes: none.

## Background / context

ADR-027a (upper-bounded scope: the SaaS admit at the admin edge) was cut 2026-11-19 as a lettered sibling of ADR-027; both halves ACCEPT at `d72def8e`/`1f18c9b5`; the feature rides admissions the admin SaaS lane requires for what the web frozen lane already does: create a tenant and provision real resources through the bootstrap credential path. The paste-the-cred → wizard-walk → tenant row live-verify is the end-of-lane behaviour bar this ticket drives.

At HEAD at this cut: `TenantOrigin_BootstrapBypassAbsent_*` tests pin the current refusal (the inverted expectations of the admit); `ValidateBootstrap` does not exist on `TenantJourneyService`; `Items[BootstrapSessionItemKey]` does not exist on the edge; the SaaS-lane wizard page carries the pinned shape (org/billing/team/…); no byte of `apps/web/src/app/onboarding/*` changes; per the user ruling recorded verbatim in `docs/sessions/2026-11-19.md`:

> `public.plans` already landed and exists in durable venue … the journey steps (org, billing, team, etc) … drop the participant-org. retain the rest … not retroactive/no backfill … adopt verdict.

## Scope

- In scope:
  1. Edge admission: `IsBootstrapJourneyForOrigin` widening + CSRF/auth legs + re-pinned `TenantOrigin_BootstrapBypassAbsent_*` three positive tests (after the flip) + deny subtests.
  2. Edge `/v1/passport/refresh` path untouched — passport discipline is not in scope of this cut.
  3. Handler seam: `RequireMatchingTenant` extension at `AdminEdgeMiddleware.cs:368`; `AdminTenantScope` predicate extension carrying the bound-row admit; new `Items[BootstrapSessionItemKey]` carrier next to `AdminSessionItemKey`; the `Audit()` extension to route founder admits through the carrier (binding AC).
  4. Core: new `TenantJourneyService.ValidateBootstrap` RPC (`proto/csprng/tenant/v1/tenant.proto:37`): empty request; bearer via gRPC metadata; response `subject, jti, bound_tenant_id, expiry_unix, issued_at_unix`; max 5s deadline, no retries, fail-closed; calls existing `authz.ValidateBootstrapCredential` (registry-wired).
  5. Gate: `CompleteStageGate.RequireCompleteStageWindowAsync` bound-row branch admit (R4/R10): carrier non-null ⇒ (2 ordinal-match) ⇒ stage window check; catch ⇒ byte-identical 404; no `AdminSessionItemKey` consult.
  6. Vendored clients: `apps/admin/src/lib/bootstrap-tenant-journey/api.ts` — bearer-carrying wrapper; ops base = same origin; `tenantJourneyApi` unchanged as a call-shape carrier; the SaaS wizard ends at `/complete`.
  7. Contract-signing wizard step (S4): `apps/admin/src/app/onboarding/contract` — new page; renders only after `team`; enriches a ceremonial acknowledgement affirming settlement of the platform-services agreement; rides only the SaaS-lane own-row own-bound admits via D3; carries zero dispatch of signed artefacts outbound from the walk.
  8. Contract-acknowledgement single-bit byte (S5): a single BOOLEAN (or single `SMALLINT`) on `public.tenants`' own surface; never copied, never re-minted elsewhere, never inverted by anyone, never set false→true twice; gate on the `/complete` admit (R14); false render vs true render both ADR-041 D6-byte mapped.
  9. Doc-signing platform integration — **deferred explicitly** (S6); ruling owed to the user at dispatch; not authored here; integration with any outbound provider (Xendemy/HelloSign/DocuSign class) is its own lettered ticket after your ruling, never rides this lane; binding to the `/complete` gate untouched by its absence.
  10. Operator-of-step discipline on the checkbox byte rides through the same carrier the D3 admit pins (the Founder/b2.org_admin_first tenants-row PATCH at `PATCH /v1/tenants/{slug}` in R8's own-row admit set; never a separate seam).
- Out of scope / non-goals:
  - **No edits anywhere to `apps/web/src/app/onboarding/*`** (byte-frozen; TKT-277h enforces).
  - **No widening of the SaaS out-of-band admit beyond the nine-route set** (that requires a sibling ADR).
  - **No mint change at the invite-accept boundary** (TKT-316o carries it); no passport-lifetime changes; no flip semantics re-ruled.
  - **No new audit class; no new bucket** (`b2.org_admin` carries both phases); never a "founder bucket" column.
  - **No backfills, no migrations, no tenant-row rewrites for pre-existing tenants.**
  - **No re-introduction of `participant-org` as a third class** (2026-11-19 user ruling, item 3).
  - **No market-catalog wiring, no Stripe changes** (those ride their own TKT-3NN lanes — TKT-316q/316w/316y/316h are out of this cut).
  - **No ceremonial `Audit()` additions for refusal rows at the handler seam** beyond what R6 pins.

## Acceptance criteria

- [ ] **AC1a — Edge admission widened and re-pinned** (R1): `IsBootstrapJourneyForOrigin` returns `true` for `origin == AdminSurfaceOrigin.Tenant` for exactly the nine method+path combos; `BootstrapOriginScopedTests` `TenantOrigin_BootstrapBypassAbsent_*` three tests inverted to admit (Tenant-only); the four deny subtests (unbound non-create, wrong-slug, origin outside D1) pinned.
- [ ] **AC1b — CSRF/auth leg admits for the widen class** (R1): the two secret legs share the predicate; the CSRF leg must not exceed the D1 admit; the fuzz xfail set recorded in the harness; failing tests named.
- [ ] **AC2 — Handler seam admits bound-row founders** (R2, R3): a sessionless bounded credential at own-row is admitted; the session-bound caller is byte-identical at HEAD; a wrong-slug or unbound caller returns byte-identical 404 + exactly one audit row.
- [ ] **AC3 — `RequireMatchingTenant` extension is fail-closed** (R2): unknown slug, absent bearer, unbound POST on non-create path, out-of-scope role class (e.g. `b2.org_member`) — all byte-identical 404/no-oracle.
- [ ] **AC4 — `ValidateBootstrap` RPC is present and fail-closed** (R3): empty request; bearer transits metadata; ≥5s deadline never; no retries; registry wired (not nil); every unparsable response shape denies; never carries claims payload.
- [ ] **AC5 — `Items` carrier + `Audit()` extension land the pair** (R6): admitted founder yields one gate row + one handler row per call after the extension lands; zero rows post-extension is a defect; pre-extension refusal paths yield one gate row each; `binding=` name/orphan/unbound is honest per class.
- [ ] **AC6 — `/complete` bound-row admit** (R4, R10): `CompleteStageGate` admits the sessionless own-row-bound founder iff D3 bound-compare passes AND stage ∈ {`wizard_in_progress`,`provisioning`}; refuses byte-identically otherwise; session-bound path unchanged at every byte; exception caught and mapped to 404.
- [ ] **AC7 — The `/complete` transition visible smoke test runs green on the venue** (R4): paste(mint)→`/onboarding/0rganization` → team → billing → complete; `?slug` routes resolve; the tenant transitions `wizard_in_progress → provisioning`; `/status` reports the stage; the provisioned artifacts (namespace `csprng-onboarding`, `tenant_{slug}` schema, OpenBao mount, transit KEKs) exist on the venue.
- [ ] **AC8 — Invite landing → passport → FA lane holds** (R8): the minted invite ticket, at accept, mints the passport session (riding TKT-316o); the FA resumes at `/tenant-onboard/welcome`; the founder's B1 bearer becomes inadmissible from the moment of accept.
- [ ] **AC9 — The frozen lane is byte-untouched** (R7): `git diff <HEAD~>..HEAD -- apps/web/src/app/onboarding/` is empty; the 277g path-preservation proof (if re-run) passes unchanged.
- [ ] **AC10 — No production-side backfill, no migration, no pre-existing row touched** (R9): the diff shows no file under `apps/core/migrations/`; existing tenants' rows are read-identical on the venue after this ticket lands.
- [ ] **AC11 — Two tenant-class pins only** (R-pin 2026-11-19 item-3 user ruling): the taxonomy is **tenant-as-org** and **tenant-market-operator**; `participant-org` does not appear anywhere in the diff (`git grep` at the close commit shows zero hits); the ADR-027a scope stays.
- [ ] **AC12 — The five line items from the user's 2026-11-19 ruling are named and dischargeable in this ticket's close commit SHAs** (binding line items quoted verbatim: item 1 catalogue substrate; item 2 journey-step order org → team → billing → complete; item 3 two classes; item 4 no-backfill; item 5 verdicts-adopted ruling, no dispatch-dependent steps here).
- [ ] **AC13 — `tenants.class` live on every SaaS-lane tenant after create** (R11): `SELECT count(*) FROM public.tenants WHERE class IS NULL OR class NOT IN (1,2)` returns 0 after the wizard lands a new tenant on the venue (pgtest, 000051_plan_manifest venue pin).
- [ ] **AC14 — `orgs` sentinel holds per every SaaS-lane tenant** (R12): every `public.tenants` row with `class IN (1,2)` has its matching `tenant_{slug}.orgs` row with `tenant_id = '00000000-0000-0000-0000-000000000000'`; no third value present (`SELECT count(*) FROM tenant_{slug}.orgs WHERE tenant_id NOT IN (NULL,'00000000-0000-0000-0000-000000000000')` returns 0 for every tenant the build lands).
- [ ] **AC15 — class readable without extra join; no sentinel touch** (R11, R12): `/v1/tenants/{slug}` response carries the discriminant; no gate decision in this ticket joins `tenant_{slug}.orgs`; the read path that admits/denies at any seam never requires the join.

- [ ] **AC16 — Contract-acknowledgement step exists and renders only after `team` renders.** (R13) `apps/admin/src/app/onboarding/contract/page.tsx` exists; the page mounts; it renders only after `team` renders read true; the page's Gate=true / Gate=false states visibly differ; it never opens outside this lane; mounting it cannot mint a tenant; the fixture proves an unauthorised mount is refused byte-identically. Evidence: `git diff <sha-landing> -- apps/admin/src/app/onboarding/contract/page.tsx` adds a route; `curl -i https://<host>/onboarding/contract -H 'Authorization: Bearer <bootstrap-tok>'` with a seeded own-row-bound credential returns 200 (workspace fixture); `curl ... -H 'Authorization: Bearer <foreign-tok>'` returns byte-identical 404.
- [ ] **AC17 — Contract-agreement byte is single-bit.** (R14) `migrated` column `public.tenants.contract_settled` (nullable=FALSE) or a richer NOT-NULL byte with exactly two values; the CHECK admits exactly two states; never a third; never NULL; the `/complete` gate reads it via the same `GetTenantAsync` result it uses for the stage read — no second read.
- [ ] **AC18 — `/complete` refuses when the agreement byte is FALSE; admits when TRUE.** (R14) `curl -i -X POST https://<host>/v1/tenants/{slug}/complete -H 'Idempotency-Key: ...' -d '{}'  -H 'Authorization: Bearer <bootstrap-tok>'` against a row pre-created with `contract_settled = FALSE` returns byte-identical 404 (D4 pin); same row with `contract_settled = TRUE` returns 202 + provisioning flip evidence on the ops fixture.
- [ ] **AC19 — Doc-signing is explicitly deferred and never pinned here.** (ruled 2026-11-19, S6) `grep -n -E 'splice|hellosign|docusign|hellosign|sign_envelope|contract_sign' apps/admin/src/app/onboarding/contract/` at the build merge commit returns zero hits; the deferred state is named in this ticket's Decision log + the build never dispatches a vendor signup without an explicit user ruling.
- [ ] **AC20 — None of the S7 stubs landed yet.** (ruled 2026-11-19, S7) At this build's HEAD: `git grep -n -E 'data_portability_ack|dsar_route_preference|renewal_price_anchor|market_operator_ack'` returns zero hits; each stub-name is listed-as-non-birth in the ticket under `## Stub suggestions (never implements in this build)` and is owed a future user ruling before any dispatch.

## Implementation details

- **Carrier order, in the build:** D1 (edge predicate) → D3 (handler + `RequireMatchingTenant` extension) → D5 (audit gate row) → D4 (byte-identical 404 trace helper if not already present) → D6 (bound-row `/complete` admit).
- **Audit carrier:** `Items[BootstrapSessionItemKey]` lives next to `AdminSessionItemKey` (`AdminEdgeApplicationBuilderExtensions.cs:152`); the founder rides it as the `founder` identity bucket per ADR-020 / D5 amendment; handler rows ride it per `## R6`.
- **`ValidateBootstrap` RPC shape:** `proto/csprng/tenant/v1/tenant.proto:37` service; response 5 fields; `authz.ValidateBootstrapCredential` at `apps/core/internal/authz/bootstrap.go:411-507`; `journeyBearerFromMetadata` at `journey_grpc.go:510` is the only bearer-extraction seam on the RPC path.
- **The gate wiring**: `CompleteStageGate.RequireCompleteStageWindowAsync` at `CompleteStageGate.cs:46` reads `Items[BootstrapSessionItemKey]` when non-null (carrier check) then `journey.GetTenantAsync(slug, ctx)` (`({StatusCode=NotFound||FailedPrecondition} => Generic404) at map invariant) ⇒ stage pred; any exception is caught → Generic404.
- **Manifest-weaving boundary:** this ticket never edits `OrderedSteps`, `WorkflowFn`, or the `ProvisionStarter` interface — the milestone steps are landed at build; the SaaS-lane wizard is the caller, the own-row Grain rails the calls.
- **Testing boundaries:** unit tests at the seam (founderAdmitMatch etc.); integration path exercised on pgtest venue ADR-011a A19/TKT-316p — `Up-to 000051_plan_manifest` per TKT-316p's venue pin (no live-prod); live-replay paste smoke runs only at this ticket's acceptance bar; never automatable here — live only at the venue.

## Plan

1. Cut the ticket to draft -> open on the user's dispatch word (Status flip only, same commit; `Refs: TKT-316z` footer).
2. Build the seam carrier extensions (edge admit + handler admit + gate admit) in three commits; each with the re-pinned tests.
3. Add `ValidateBootstrap` RPC with Go-to-pb parity.
4. Re-pin `BootstrapOriginScopedTests` (three admit round-trips + four denies).
5. Extend `Audit()` to the `Items[BootstrapSessionItemKey]` carrier; verify gate + handler row land (`Tests/…`).
6. Run the venue smoke on the pgtest venue (never `5432`): paste credential → four-page walk → `/complete` → transition visible; artifacts listed.
7. QA + code review + doc-integrity per house gate; team lead close verdict; commit SHAs recorded in `## Audit`.
8. **QA gate (owner: testing + QA + lead):** 0 coverage regressions on touched packages; `go test ./... -coverprofile=coverage.out`; `go vet ./...`; team lead code review (`A` floor); doc-integrity exit 0. **Lead close-out (owner: team lead):** ACs ticked incl. AC12; `Status` → `done` only in the same commit that files the verdict.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-19 | **cut at `draft` — hold dispatch** | User ruling C ("cut the ticket now — your word needed on dispatch", verbatim): dispatch belongs to the user; the ticket is drafted but takes no build action until dispatched. | Opening as `open` now (rejected — overruns the user's ruling); deferring the file (rejected — drafting costs this session, and pin-1 dilution) |
| 2026-11-19 | **class discriminant pinned — `tenants.class = 1` (tenant-as-org) / `2` (tenant-market-operator), CHECK `IN (1,2)`; pre-spec steps added — "chooses their class" (wizard actor) + "operator pins it" (own-row own-bound admit; explicit carrier pin owed at dispatch)** | User rulings (verbatim): "tenant chooses their class then operator pins it; scan the ADRs for other steps" then "A — inside the wizard (pre-team or pre-billing); A+B. A = class = 1 for tenant-as-org 2 for market-operator-only. B = orgs sentinel." · R11 + R12 bound by addition; sentinel CHECK never widened: the `orgs` row exists atomically, carries no discriminant (never a join key), and is never the routing carrier; the discriminant rides the parent's own row — the only fast, per-read, fail-closed carrier available at HEAD without widening. | Widening the sentinel CHECK to a third value (rejected — sentinel means exactly one thing, org-as-tenant, and a third value dissolves the exhaustive mapping ADR-038a D7/D8 pinned as its safety property); a `kind` column beside the sentinel (rejected — two sources of truth, an exact repeat of the alternative ADR-038a rejected loudly); member-provider participants on this lane (rejected — participant-org dropped 2026-11-19; member-providers ride the FA lane) |
| 2026-11-19 | **Pre-spec two-step set added (S1/S2/S3) — the wizard carries the class-choose step pre-team or pre-billing (page positioning pending user ruling at dispatch); the operator pin step is inside the same own-row admit walk; seven ADR-experienced pinned steps still require a dedicated corpus sweep before build dispatch** | The combination that most plausibly meets the ruling A — both steps inside the wizard walk: the founder selects the class at a step before or after org-entry and the operator B1 pins at the own-row admit gate (or at the wizard's terminal action) — but the exact page order and which own-row own-bound write carries the pin are not yet pinned, so they are recorded not invented: S1 `class` page (pre-billing at the latest feasible render point), S2 operator-pin page (inside the walk; operator-side admission pin at the same own-row seam), S3 two-carrier obligation. | Inlining the pin to `complete` (rejected — the class must be readable at first render); stripping the orgs sentinel into a read carrier (rejected — ADR-038a door rule forbids); `kind` column on a sibling table (rejected — two sources of truth) |
| 2026-11-19 | **the five line items verbatim as AC12 + binding** | User rulings 2026-11-19 (`public.plans` venue-known; journey steps org/billing/team; drop `participant-org`; no backfill; adopt verdict) pin this lane's scope class; never-widened discipline — the ADR-027a own-row admission applies exactly and only to what is named. | Re-cutting from scratch (rejected — ADR-027a's full-seam admit already pins this); editing ADR-027a retroactively to "add the lanes" (rejected — reviewed ADRs never edit; pinning belongs in this ticket's ACs) |
| 2026-11-19 | **`participant-org` dropped** | User ruling item 3 dropped the third class outright — the founder (B1) and the first-admin (B2) are the only operator-of-step classes in a TOJ; a third class would create a lane that fails every blast-radius check and every perimeter-hook this ADR bakes in. | Keeping a loose third class (rejected — drift surface) |
| 2026-11-19 | **contract-signing step pinned as S4 (by addition, run no other flows); checkbox carrier pinned as S5; doc signing explicitly deferred as S6; stubs recorded as S7 — never lands from this lane** | User rulings verbatim (2026-11-19): "also add a contract signing step" / "checkbox that confirms the contract agreement is settled" / "integration with doc signing platform (deferred)" / "suggest other steps added (stubbed for now)". The S4 step meets the platform-services-acceptance weld the SaaS lane owes the platform before a tenant ever advances (procommitment at phase-1; never matched at phase-2); the S5 checkbox is one byte on the tenants row (`public.tenants`) never copied, never set true by anyone but the SaaS-lane own-row caller, never reverted; the S6 integration is deferred wholesale — an outbound provider ride is a new vendor with a new DPA and new custody pins (ks-wrapped or plain, unpinned) and is owed a lettered sibling review before ever landing; the S7 stubs are the author's candid "if at all" set, each pinned 'in this same wizard walk' and never inventing new lanes holders of this build's pass; none of them lands from this lane — each is an explicit future user ruling; all carry owner+trigger. | Folding S4 into S5 (rejected — the ceremonial act is one page-column pairing; collapsing loses half the public point); implementing S6 in this lane (rejected — S6 needs its own vendor, its own DPA, its own review pass, never folded); implementing the stubs on your behalf (rejected — no stub is ruled in; installing one silently is drift of exactly the class the corpus forbids); pinning the exact column name `contract_settled` as permanent here (rejected — the consuming build owns column naming via Go-first discipline; the ticket names the carrier's byte class, not the column spelling) |
| 2026-11-19 | **Corpus-wide step scan recorded — ~120 step-name hits enumerated verbatim in `docs/sessions/2026-11-19.md`; every step outside this build's named rails (organisation, team, billing, complete, S1, S2, S4, S5) belongs to its own carrier; no step never otherwise exists may land in this build** | User ruling 2026-11-19: "scan the ADRs for other steps". The sweep returns, for every walk's lanes (directory lanes, settlement lanes, provider lane, offboarding lane, payment lifecycle lanes, auth ceremony, notification phases, rate-limit legs, saga steps), exactly which ADR carries each — this build contract is to mint none of them and re-rule none of them; any step a reviewer names that is missing from this build's named rail set is declared named-out-of-scope at dispatch and handed back with ownership to its owning lane. Everything discovered flows with the ADR carrier pinned in the session log section, never re-authored here. | Copying the full inventory into this ticket (rejected — bloats the build contract; every entry lives under its citing ADR as the authoritative carrier); guessing step order at this cut (rejected — placement decisions are dispatch-owed; S1 placement and S2 admit-step placement both carry second user rulings at this cut) |

## Acceptance criteria (tail — lettered line binds)

See **## Requirements** and **## Acceptance criteria** above; this file is the binding contract.

## AC waivers

None.

## Stub suggestions (never implements in this build — ruling owed to the user at dispatch)

Listed per the user's 2026-11-19 ruling "suggest other steps added (stubbed for now)". **None of these may land from this lane without a fresh user ruling; each stub is a name and a deliverable-shape, nothing else.**

| Id | Stub | Owner + trigger | Never here because |
|----|------|----------------|--------------------|
| S7a | Export / DSAR acknowledgement — founder names the erasure contact class inside the same wizard walk (hooking ADR-045's erasure-always-wins discipline into the founder's own acknowledgement at this lane) | product + user ruling at dispatch | It carries no new data — it is a ceremonial acknowledgement naming a recipient for erasure duties; adding it expands the byte budget without law obligation; it never needs to render for the admission chain |
| S7b | Data-portability acknowledgement — ceremonial stub that off-board export is owed by this tenant under the ADR-011b offboarding route | backend-lead + product at offboarding dispatch | It belongs to ADR-011b's lane only; the acknowledgement is parent-side, the export mechanics ride the offboarding journey; ceremony here without the offboarding lane lands a no-meaning leg |
| S7c | Compliance routing preference — inbox vs contact-center vs dedicated mailbox path for compliance queries for regulated verticals | product + legal at dispatch | It is a configuration preference of the tenant, not a platform binding; never falsify routing legally; undefined until the platform-legal lane decides how regulated tenants classify |
| S7d | Support channel preference — email-only vs dedicated-maintenance contact offered at the wizard's terminus | product at dispatch | It is commercial; the wizard never binds a commercial variable at this seed corpus; no requirement exists in any pinned ADR for it |
| S7e | Market-operator acknowledgement — only when `tenants.class = 2`: the marketplace operator's consenting acknowledgment of future member/provider dispute-routing ownership under the marketplace-settlement lane | product + security at settlement dispatch | It is a settlement-lane contractual term, not a SaaS administrative agreement; belongs in the settlement lane's cut, not here; its acceptance leg needs the settlement lane to be first-established |
| S7f | Price-at-renewal acknowledgement — ceremony pin acknowledging the renewal list price is the venue-billing list, never the first quote | product at dispatch | Commercial again; the wizard never binds renewal pricing; would be ceremony-for-list-price with no enforcement surface — every other leg of the corpus refuses to pin commercial variables at this scope |

## Verification

```
<build green at the dispatch commit — recorded then>
```

## Audit (QA result + close-out)

To be written at build. Template present.

## Files touched (TKT-316z)

| File | Date | Commit |
| ---- | ---- | ------ |
| <path> | <YYYY-MM-DD> | <short SHA at landing> |

## Risks / open questions

- The `IsBootstrapJourneyForOrigin` widening is one OR — any future widening is out of this ticket's lane; a sibling ADR required.
- `Audit()` extension requires bytes in the request path that the build must land before its test is meaningful; if the feature-flag shadow is needed mid-build, it rides the `Status: done` flip, never an unreviewed main-branch landing.
- The pgtest canary (`000051_plan_manifest`) runs are the only venue for this ticket's evidence; any prod-side verification is the live-stadium host's act, never this build's.
- `ValidateBootstrap` should never reappear on any consumer path — if a future act needs it elsewhere, it refuses by construction per D3's empty-response discipline.
