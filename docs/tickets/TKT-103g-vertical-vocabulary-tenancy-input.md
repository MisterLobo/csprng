<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-103g — The closed vertical catalogue, the controlled `tenants.industry`, and the tenancy-bound policy engine

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database, security
- **Status:** draft
- **Responsible agent:** backend-auth
- **Agents (lifecycle):** supervisor (author/cutter); backend-auth (implementer, pending); database-lead (implementer, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-22
- **Linked sessions:** `docs/sessions/2026-10-22.md`
- **Parent:** [TKT-103 Vertical-keyed entry policy + provider approval workflow](TKT-103-vertical-policy-approval.md) (`open`) — this is `TKT-103g`, a lettered child of that parent.
- **Depends on:** [TKT-103a](TKT-103a-policy-core.md) (`done` — the shipped vocabulary, state machine, precedence engine and predicate clause this slice reworks); [ADR-038](../adr/ADR-038-vertical-policy-subject.md) (`draft` — D1-D6 plus the bound product ruling; **it must be `reviewed`/`accepted` before this slice implements**, `docs/adr/README.md:12-13`).
- **Blocks:** [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) (consumes the catalogue and the tenancy-scoped resolution); [TKT-103f](TKT-103f-requirement-driven-intake-form.md) (the catalogue endpoint feeds the tenant onboarding surface).

## Goal

Turn the shipped, inert policy vocabulary into a **closed, enforceable catalogue** and make the platform's own vertical declaration the input it was always meant to be: the eight-vertical catalogue with its typed requirement lists and strictness tiers, a controlled `public.tenants.industry` whose every stored value resolves (and whose empty value is invalid), a policy engine keyed by **(tenancy, vertical)** so one tenancy's override stops being every tenancy's override, the four fail-open fixes in the shipped package, the corrected read-path predicate column name, the tenancy-level audit of every declaration and requirement-list change, and the legal re-verification edge a tightening tenancy triggers.

## Background / context

- **The vocabulary shipped inert.** TKT-103a landed `apps/core/internal/policy/vertical.go` with three verticals (`general`, `healthcare`, `legal`), typed requirement lists, a licence-shaped fallback and the `IsRegulated`/`Requirements` disagreement. Measured 2026-10-22: `Requirements`, `IsRegulated` and `ParseVertical` have **zero non-test callers**; the one live consumer of the package holds **every** provider for human review (`apps/core/internal/authz/policy_verification_hook.go:27-31`).
- **The platform's own vertical declaration resolves to almost nothing.** The tenant onboarding offers six industries — `Tutoring`, `Consulting`, `Legal`, `Coaching`, `Healthcare`, `Other` (`apps/web/src/app/onboarding/organization/page.tsx`, `INDUSTRIES`; default `'Tutoring'`) — and `ParseVertical` recognises only `general`/`unregulated`/``, `healthcare`/`health`/`medical`, `legal`/`law` (`policy/vertical.go:88-98`). **Four of the six offered values — including `Other`, the explicit "none of these" answer — resolve UNKNOWN**, and unknown resolves to the licence-shaped `defaultRegulated` (`policy/vertical.go:56-60`): a tutor would be asked for a professional licence number. `tenants.industry` is free text (`apps/core/internal/models/tenants_bun.go:21`), written at `apps/core/internal/journey/service.go:385,470` and read by nothing policy-wise.
- **The subject and the posture are now ruled.** [ADR-038](../adr/ADR-038-vertical-policy-subject.md) D1-D6 fix the subject (the requirement set is the TENANCY's; the vertical is the TENANT's declared vertical; the provider's declared practice is inform-only; the `ind_` scope is never a policy subject) and the structural consequences; the bound product ruling fixes the release criterion (automatic release, tenancy-scoped, iff the tenancy's resolved list is EMPTY; no release outside a tenancy), the catalogue's first release, the `Expires` meaning, the fallback, the growth path and the tightening rule. This ticket implements them; it does not re-rule them.
- **Four fail-opens and one broken contract are in the shipped package**, and this slice closes all five: (i) `IsRegulated` reads the raw map while `Requirements` falls back, so an unknown vertical is "unregulated" by one reader and regulated by the other (`policy/vertical.go:62-82`); (ii) `ParseVertical("")` returns the unregulated vertical — a fail-**open** on a column that becomes a policy input (`policy/vertical.go:88-98`); (iii) the fallback is licence-shaped; (iv) each shipped regulated list marks **TWO** requirements `Expires: true` — `license_number` and `license_expiry`; `certification_body` carries no flag (`policy/vertical.go:42-51`) — and the **fallback** `defaultRegulated` marks **three** (`:56-60`), while the validation rule date-parses every flagged requirement, so a licence *number* would have to parse as a date; (v) the read-path predicate names a column that will never exist — it reads `verification_state` while the ruled column set is `verification_status` (`policy/predicate.go:14`).
- **The engine's maps are keyed by vertical alone.** `Engine{Defaults map[Vertical]RequirementSet; Overrides map[Vertical]RequirementSet}` (`policy/precedence.go:52-59`), written without a tenancy in the key (`:87-92`) and read without one (`:99-107`): one tenancy's override is every tenancy's override, and `SetOverride` trusts the actor string without checking it (`:82-95`).
- **The product corpus is wider than any fixed list** (`docs/non-mentioned-industries.md`: 8 industries in the source product definition + 13 "not mentioned"), which is why the catalogue is code-level with a product-ruled growth path rather than a data table — and why the requirement list is what carries the policy, not the vertical's name.

## Scope

- In scope:
  - **The catalogue**: the eight verticals with their tenant-facing labels and requirement lists; the five shipped named requirement lists with their keys, labels and expiry flags; the strictness tiers; the retired-label alias map for the six current onboarding labels; and a **read-only catalogue endpoint** serving the tenant-facing list with each vertical's one-sentence consequence, so the onboarding form stops carrying its own copy of the vocabulary.
  - **The controlled `public.tenants.industry`**: NOT NULL plus a CHECK constraint against the closed key set; the legacy backfill (the six current labels to their keys, anything else and every NULL to `general`); the write path accepting a canonical key or a retired alias and rejecting anything else, naming the valid keys; the Bun model and the journey service read/write updated to the new domain; the stored value always a key, never a display label; the column name retained for this release with the rename named as a later cleanup.
  - **The tenancy-bound policy engine**: resolution for a tenancy rather than for a vertical; the override key carrying the tenancy alongside the vertical; the tenant's override selecting a SHIPPED named list, never a tenant-authored key list; the permission-class rules for relaxation (`general_evidence` to move from business down to none; `regulated_evidence` to move from a credential-bearing tier down to any lower tier) with a fail-closed refusal and an audit entry when the class is absent; and the tenancy-level audit entries (actor, vertical before and after, requirement list before and after, permission class, timestamp).
  - **The four fail-open fixes and the predicate correction**: `IsRegulated` and `Requirements` read the same fallback; the empty value is not a recognised vertical; the licence-shaped fallback is replaced by the generic-proof fallback; at most one requirement per list carries `Expires`, meaning "this value is the lapse date"; and `policy.PredicateClause` reads `verification_status`.
  - **The re-verification mechanics for a tightening tenancy**: the new legal edge `verified → registered` with the cleared verification fields, and the automatic sweep when a tenancy's resolved list tightens — moving only the providers whose evidence does not satisfy the new list, with no grace window and existing bookings completing.
- Out of scope / non-goals:
  - **The release criterion and the release edge** — [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) owns the seam, the `AutoRelease` edge and the release decision. This slice makes the engine's resolution tenancy-scoped and the catalogue available; it does not wire the ceremony.
  - **The intake form** — [TKT-103f](TKT-103f-requirement-driven-intake-form.md) owns the page.
  - **The `public.memberships` verification columns** — [TKT-103e](TKT-103e-verification-columns.md) owns the schema; this slice owns the `tenants.industry` schema and the predicate string that must match it.
  - **The tenant onboarding form's UI replacement of the six-button list** — the endpoint and the legacy-alias acceptance land here; the page is a separate frontend slice, and the form keeps working unchanged through the transition.
  - **The provider-journey transport** (gateway controller, core routes, the `x-enroll-audience` plumb-through) — named and uncut, owned by the Supervisor.
  - **The tenant console's requirement-list management UI** ([TKT-103b](TKT-103b-console-inbox.md)) and the T2 join-policy review surface ([TKT-103c](TKT-103c-t2-join-policy-review.md)).
  - **The marketplace provider-identity relation** — the relation is DECIDED by ADR-038 D5, but the mechanism that creates the row is ADR-038's Deferred item 2 (owner architect with backend-lead) and is not this slice.
  - **Provider-facing and tenant-facing copy**, evidence upload/storage/wrapping/retention, and any assertion about whether a vertical is legally regulated (product/legal own the `verify` items in `docs/research/compliance-readiness.md`).

### Boundary rule for every interface this ticket consumes

| Interface | This ticket's half | The owning ticket's half |
| --------- | ------------------ | -------------------------- |
| `policy.RequirementSet` / `Engine` / `Vertical` (`apps/core/internal/policy/`) | reworks the engine to tenancy-scoped and the catalogue to the closed set | [TKT-103a](TKT-103a-policy-core.md) (`done`) owns the shapes; this slice changes them under ADR-038's ruling |
| `policy.PredicateClause` (`policy/predicate.go:14-16`) | corrects the column NAME only | the clause's shape (one clause, tenant scope in the same clause, no join) is settled and unchanged |
| `policy.VerificationState` / the state machine (`policy/verification.go`) | adds the `verified → registered` edge | TKT-103a owns the machine; [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) adds `AutoRelease` beside it |
| `public.memberships` | does not touch it | [TKT-103e](TKT-103e-verification-columns.md) owns the five columns this slice's predicate must name |
| `public.tenants.industry` (`models/tenants_bun.go:21`) | changes its DOMAIN, adds the CHECK constraint and the backfill | the journey service's tenant create/update contract is consumed here; the tenant journey's own slices are not reworked |
| The tenant onboarding form (`apps/web/src/app/onboarding/organization/page.tsx`) | publishes the catalogue endpoint it consumes | the form's own replacement is a separate frontend slice |

## Implementation details

The details this ticket COMMITS TO. A detail not fixed here is a detail free to drift.

### 1. The catalogue (eight verticals, five named lists, strictness tiers)

**The verticals** (canonical key → tenant-facing label → requirement list):

| Key | Tenant-facing label | Requirement list (key → label) | Expiring |
| --- | ------------------- | ------------------------------ | -------- |
| `general` | General / other services | `business_registration` "Business registration number" · `registering_authority` "Registering authority" · `registered_practitioner_name` "Practitioner name as registered" | none |
| `tutoring` | Tutoring & lessons | *(empty)* | — |
| `coaching` | Coaching & mentoring | *(empty)* | — |
| `consulting` | Consulting | *(empty)* | — |
| `recruiting` | Recruiting | *(empty)* | — |
| `healthcare` | Healthcare | `license_number` "Professional license number" · `certification_body` "Issuing certification body" · `license_expiry` "License expiry date" | `license_expiry` only |
| `legal` | Legal | `license_number` "Bar admission / license number" · `certification_body` "Issuing bar authority" · `license_expiry` "Admission expiry date" | `license_expiry` only |
| `counselling` | Counselling | `credential_type` "Credential type (licence, registration or certification)" · `credential_number` "Credential number" · `credential_body` "Issuing body" | none |

**The five shipped named requirement lists** (what a tenancy may select as its own requirement list — the tenant's tightening lever): `none` (empty, strictness 0) · `business` (the `general` triple, strictness 1) · `professional_credential` (the `counselling` triple, strictness 2) · `professional_license` (the `healthcare` triple, strictness 3) · `legal_admission` (the `legal` triple, strictness 3). **Strictness tiers** are `none` = 0, `business` = 1, `professional_credential` = 2, `professional_license` = 3, `legal_admission` = 3.

**The retired-label alias map** (accepted on the write path for one release; the stored value is always the canonical key): `Tutoring` → `tutoring` · `Consulting` → `consulting` · `Legal` → `legal` · `Coaching` → `coaching` · `Healthcare` → `healthcare` · `Other` → `general`. The alias list is exactly these six; any further legacy spelling must be enumerated against the corpus before the migration runs.

**The `Expires` rule**: at most ONE requirement in any list carries `Expires: true`, and its value is the LAPSE DATE (it must parse as a date). Every other requirement carries `Expires: false` and its value is not date-parsed. **The shipped count, corrected (ADR-038 revision round 1):** there are **TWO** shipped regulated lists (`healthcare`, `legal`), each marking **TWO** requirements `Expires: true` (`license_number`, `license_expiry` — `certification_body` carries no flag, `policy/vertical.go:42-51`), and the fallback `defaultRegulated` marks **THREE** (`:56-60`). The cut-time "three per shipped regulated list" was wrong.

**The fallback**: an unmappable value resolves to the **generic proof set** (`business_registration`, `registering_authority`, `registered_practitioner_name`) — never the empty list, never the licence triple.

**The growth path**: a vertical is added by a **product ruling** naming its key, tenant-facing label, requirement list and strictness tier, landed as **one change** — the catalogue entry, the `CHECK` constraint on `tenants.industry`, and the catalogue read endpoint together. A vertical may ship with an EMPTY requirement list **only** when the product owner has recorded that the platform is willing to ask nothing of that market's providers, with the legal question left open and tagged `verify`. A tenant admin may **tighten** within a shipped list and may **never add** a vertical.

### 2. The controlled `public.tenants.industry`

- The column keeps its NAME and changes its DOMAIN: nullable `TEXT` today (`models/tenants_bun.go:21`; `migrations/000006_tenant_journey_checks.up.sql:43`) becomes NOT NULL with a CHECK constraint against the **eight CANONICAL KEYS ONLY**. The six retired aliases are accepted by the **write path** (Go), which canonicalises before the write and never stores an alias — so "every stored value is a vertical" holds, and the alias handling lives in one place, not two.
- **A companion column: `public.tenants.industry_source`** holds the pre-migration free text. Without it, a floored tenancy (whose original industry was unmappable) is indistinguishable from one that legitimately declared `general` — and the "record a fallback resolution" rule and the one-time notice could never be produced from the row (ADR-038 D6a, revision round 1). The backfill writes the resolved key into `industry` and the original text into `industry_source`.
- **A second companion column: `public.tenants.requirement_list`** (ADR-038 D6h) holds the tenancy's SELECTED requirement list — the catalogue key of the named list the tenant chose. **NULL means "the catalogue entry's own list"** — never "the empty list"; the empty list is the explicit value `none`. This is what the tightening sweep compares against.
- **The operation is a REWRITING UPDATE, then `SET NOT NULL`, then the CHECK** — the repo's precedent on this exact table is `apps/core/migrations/000004_tenant_slug_notnull.up.sql` (the backfill `UPDATE` at `:84`, the `SET NOT NULL` at `:135-136`, and the explicit "the backfill is intentionally non-reversible" note at `:62-66`); the repo runs PostgreSQL 18.4 (`infrastructure/helm/postgres-values.yaml:12-15`). `SET NOT NULL` and `ADD CONSTRAINT … CHECK` take ACCESS EXCLUSIVE on `public.tenants` and (PG12+) scan the table. The backfill is **non-reversible**, and the WHY comment says so.
- The **legacy backfill**: the six current labels map to their keys; anything else and every NULL becomes `general`.
- The **write path** (`journey/service.go:385,470`) accepts a canonical key or a retired alias and rejects anything else, naming the valid keys. The stored value is always the canonical key — never a display label, never an alias.
- **The parity surface gains public-table support, and `public.tenants` has exactly ONE Bun model** (ADR-038 D6i, revision round 1). The shipped `ddlparity` helper **cannot** serve a public table as-is: `Catalog.Apply` skips every table that is not `tenant_template.*` by construction (`apps/core/internal/testutil/ddlparity/catalog.go:83-88,476-483`, and the helper's own test asserts "public table leaked into tenant catalog", `catalog_test.go:25,42-44`), and the model key is schema-qualified (`bun:"table:public.tenants"`) while the SQL key is schema-stripped (`catalog.go:485-488`). The helper therefore gains a **public-table mode**, and the source-of-truth model is **`models.Tenant`** (registered in `PublicModels()`, `apps/core/internal/models/public.go:57-74,98`) — which is currently **missing `admin_email`** (added by `000036`) and whose `status` default (`'active'`) must be reconciled with the SQL (`apps/core/migrations/000001_init.up.sql:33`). **`models.TenantBun`** (`apps/core/internal/models/tenants_bun.go:11-33`, NOT registered, `status` default `'wizard_in_progress'`) is reconciled with it — two models that disagree on the same table is a drift this slice must close, not carry.
- The **read path** floors a legacy or retired value to the generic proof set and records the resolution as a fallback; the tenancy is shown a one-time notice that its marketplace was set to `general` because the old setting could not be read.
- The Go-first chain per `docs/architecture/migration-policy.md`: Bun model → registration in `PublicModels()` → render-and-transcribe → reviewed `.up.sql` + `.down.sql` with a WHY on each, **model and SQL in the same commit**. The parity gate is the same hermetic `ddlparity` comparison [TKT-103e](TKT-103e-verification-columns.md) adds for `public.memberships`, applied to `public.tenants`.

### 3. The tenancy-bound policy engine

- **The key is COMPOSITE `(tenancy, vertical)` for overrides, and global for the platform defaults** (ADR-038 D6b, revision round 1). A **per-tenancy engine instance** is rejected: it would copy the platform default into every tenancy and make "the platform default" a per-tenant artifact.
- **The actor must be BOUND to the tenancy being acted on.** `SetOverride(actor, class, v, reqs)` **refuses an actor whose tenancy is not the engine's tenancy** — fail-closed, the denial recorded in the audit, mirroring `ErrInsufficientPermissionClass` (`policy/precedence.go:82-95`). The shipped code does NOT enforce this: the `b2:<tenant-id>` rule is a doc comment (`precedence.go:78-81`), the actor string is never parsed, and `SetOverride` validates only the permission class.
- **The actor format is PINNED: `"b2:" + <tenancy uuid>`.** An actor that does not parse as `b2:<uuid>` is **REFUSED** (fail-closed) and audited. The shipped test's `"b2:tenant-1"` (`apps/core/internal/policy/policy_test.go:153`) is a fixture that must be updated.
- The override selects a **shipped named requirement list**, never a tenant-authored key list: a tenant-invented key would inject arbitrary strings into a provider-facing form (the form renders the server's labels).
- **The permission class follows the RESOLVED LIST, not the vertical** (ADR-038 D6b, revision round 1). The shipped engine class-gates by vertical and never compares the new list to the old one, so a regulated list can be set to empty. The class check therefore follows the **resolved requirement list's strictness tier**: `general_evidence` moves a tenancy from `business` down to `none`; `regulated_evidence` moves a credential-bearing tier down to any lower tier. Relaxation is refused without the class and audited when granted. **Tightening** (any move to a strictly higher tier) needs no platform action and no new vocabulary.
- **INTERIM RULE — the permission class is a self-asserted PARAMETER, not a capability** (ADR-038 D6b, revision round 1). Nothing calls `SetOverride` today (zero non-test construction sites for `policy.Engine`), and the class is a caller-supplied argument the engine never verifies. **Until the grant procedure exists (ADR-038 Deferred item 1), `SetOverride` must not be reachable from any request path** — and that is a rule with a test bar, not an aspiration: a test asserts no handler routes to it.
- The **tenancy-level audit**: every declaration and every requirement-list change records the actor, the vertical before and after, the requirement list before and after, the permission class and the timestamp. The per-provider routing record ([TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md)) does not carry this and is not changed by it.

### 4. The catalogue endpoint

A read-only endpoint serving the tenant-facing list: each vertical's canonical key, its tenant-facing label, its requirement list with keys and labels, its strictness tier, and **one sentence stating its consequence** (whether an administrator of that tenancy reviews providers). The onboarding form consumes it instead of carrying its own copy — the six-button list is exactly how four of six offered values became unresolvable.

### 5. The four fail-open fixes and the predicate correction

- `IsRegulated(v)` is derived from the **effective** requirement list, so it agrees with `Requirements(v)` on the unknown case, and the **empty value is not a recognised vertical** (`ParseVertical("")` must stop returning the unregulated bucket). **Consequence of the ruled catalogue: `IsRegulated(general)` is TRUE** — `general` carries the generic-proof triple, so the shipped test that asserts the old semantics (`apps/core/internal/policy/policy_test.go:32-37`) must be updated; leaving it would fail this slice's own gate.
- The licence-shaped fallback is replaced by the generic-proof fallback.
- At most one requirement per list carries `Expires`, meaning "this value is the lapse date".
- `policy.PredicateClause` reads `verification_status = 'verified'`, not `verification_state` — the clause's **shape** is unchanged (one clause, tenant scope in the same clause, no join), and the correction is paired with [TKT-103e](TKT-103e-verification-columns.md)'s AC3 so the two cannot drift apart.

### 6. The re-verification edge for a tightening tenancy

- A new legal edge `verified → registered` in `apps/core/internal/policy/verification.go`, clearing the verification fields. No such edge exists today (`SubmitEvidence` starts from `registered` or `rejected` only).
- When a tenancy's resolved list TIGHTENS, the platform **automatically** moves every provider in that tenancy whose evidence does not already satisfy the new list from `verified` back to `registered`: they lose bookability, discovery visibility and payability immediately, their existing bookings run to completion, and they resubmit against the new list. **No grace window.** A provider whose evidence already satisfies the new list is untouched, and a **relaxation un-verifies nobody**.
- **The sweep is WRITE-TIME and SYNCHRONOUS, in the same transaction as the resolved-list change** (ADR-038 D6h, revision round 1). Fail-closed says synchronous: an async sweep leaves a window in which the tenancy's standard is not enforced.
- **The sweep compares the VERIFICATION STATE against the list — it never compares evidence values, because no evidence values are stored.** The verification row records **the requirement-list key it was verified against** (the sixth column, [TKT-103e](TKT-103e-verification-columns.md)); the predicate is "the NEW resolved list's requirement-key set is **not a superset** of the verified list's requirement-key set" → that provider must re-verify.
- The provider-facing notice is a named dependency on the frontend and doc lanes; the behaviour is fixed here.

## Prerequisites

- **No live infrastructure is required for the gates.** The parity gate is hermetic (an unreachable DSN; the migration files parsed), the catalogue and engine changes are package-level, and the endpoint's own route is part of the transport slice this ticket does not own — its bar is the handler's own test over the catalogue, not a live server.
- A **live apply** of the `tenants.industry` migration is optional and NOT gating, for the reason [TKT-103e](TKT-103e-verification-columns.md) records: the migrate venue must be a scratch venue named by `CSPRNG_MIGRATE_TEST_DATABASE_URL`, never the `csprngtest` venue.

## Plan

1. **product + architect (DONE 2026-10-22):** the vertical-subject ruling (ADR-038 D1-D6) and the product ruling (the release criterion, the catalogue's first release, the `Expires` meaning, the fallback, the growth path, the tightening rule) are landed and recorded in [ADR-038](../adr/ADR-038-vertical-policy-subject.md). The catalogue contents in Implementation details §1 are transcribed from that ruling.
2. **backend-auth:** the catalogue (eight verticals, five named lists, strictness tiers, alias map, `Expires` rule) in the `policy` package, with the fail-open fixes (§5) and their tests.
3. **backend-auth:** the tenancy-bound engine — the tenancy in the key, the actor check, the named-list selection, the relaxation permission classes, and the tenancy-level audit (§3).
4. **database-lead:** the controlled `tenants.industry` — the Bun model change, the CHECK constraint, the legacy backfill, the write-path validation, and the hermetic parity gate (§2).
5. **backend-auth + database-lead:** the catalogue endpoint (§4) and the corrected `policy.PredicateClause` column name (§5).
6. **backend-auth:** the `verified → registered` edge and the automatic tightening sweep (§6), with the transition-legality tests.
7. **backend-testing / backend-qa:** run the scoped gates below; record the implementation-detail grade and the results in `## Audit`.
8. **devops-qa:** the doc-integrity gate — the FINAL gate, read-only.
9. **Lead close-out (owner: team lead):** verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-22 | Cut as `TKT-103g`, the seventh lettered child of TKT-103, carrying the catalogue + the controlled `tenants.industry` + the tenancy-bound engine + the fail-open fixes + the re-verification edge | The rulings are landed (ADR-038), but the tree change they require is a different lane from the ceremony work (TKT-103d) and from the schema work (TKT-103e): a `policy`-package rework plus a `public.tenants` migration plus an endpoint. One ticket = one lane, one close bar. The three defects that make the shipped package inert — the engine keyed by vertical alone, the free-text industry column, and the fail-opens — are all in one coherent change, and splitting them would leave the engine tenancy-bound with nothing to bind. | Fold into TKT-103d (rejected: two lanes, one close bar; the catalogue would gate the ceremony on a schema change); fold into TKT-103e (rejected: TKT-103e is `public.memberships` and the columns are unchanged by this work); leave the tree unchanged and let the ceremony read a free-text industry (rejected: that is the fail-closed defect the ruling closes) |
| 2026-10-22 | The catalogue is code-level in the `policy` package, not a data table, for this release | The vocabulary is eight verticals, growth is rare, the package already holds the table, and TKT-103a is closed with its bar met. A data table would add a repository, seeding, cache invalidation and a read path for eight rows, and would reopen a closed ticket's API. The catalogue is served to the tenant-facing form by an endpoint, so the form stops carrying its own copy — which is the actual defect (the six-button list) rather than a nicety. | A data table now (rejected: heavier than the problem at eight rows, and it reopens TKT-103a for no present benefit); a bare Go enum with no server-served list (rejected: the form would carry its own copy of the vocabulary again and drift again, exactly as it did) |
| 2026-10-22 | The `general` bucket carries the GENERIC PROOF triple, not an empty list | `Other` cannot survive as a value — it resolves unknown — and unknown must floor to a generic set rather than open to the empty list. Making `general` carry business-registration proof keeps the closed vocabulary honest: a tenant in an unenumerated industry still gets a check by its own administrator, instead of a marketplace that demands nothing of anyone. | `general` as an empty list (rejected: the catch-all would be the most permissive vertical, so an unenumerated regulated marketplace could claim the platform's least demanding posture); keeping `Other` as a value (rejected: it resolves unknown, so it would be a generic-proof tenancy wearing a friendly label) |
| 2026-10-22 | The tenant's tightening lever selects a SHIPPED named requirement list, never a tenant-authored key list | The intake form renders the server's labels, so a tenant-invented key would inject arbitrary strings into a provider-facing form. The price is that a tenancy cannot demand a proof the catalogue does not carry — and the growth path for that is the same product ruling that adds a requirement type. | Tenant-authored requirement keys (rejected: arbitrary strings reach a provider-facing form); a single boolean "strict mode" (rejected: it cannot express which proof is demanded, so the audit could not answer what the tenancy required) |
| 2026-10-22 | The tightening sweep is AUTOMATIC and has no grace window | A provider who entered under a laxer list is exactly the one the tighter list was written for. The mechanism is expressible today (`verification_expires_at`, `policy.NeedsReverification`), but the state machine has NO edge that returns a verified provider to the attestation states — so this needs one new legal edge rather than an expiry write, which would strand the provider as verified-and-expired with no legal path back. A grace window would mean the platform knowingly runs a marketplace below its own declared standard. | An expiry write instead of a state edge (rejected: it strands the provider with no legal edge back into attestation); a grace window (rejected: it runs a marketplace knowingly below its declared standard); a per-provider re-verification queue (rejected: it makes enforcement depend on an administrator noticing, which is the failure the automatic sweep removes) |

## Acceptance criteria

- [ ] **AC1 — the catalogue exists as data, with the ruled contents.** Pass bar: `cd apps/core && go test ./internal/policy/ -run 'TestVerticalCatalogue' -count=1` → exit 0; *(new)* `TestVerticalCatalogueHasEightVerticals` asserts exactly the eight canonical keys of Implementation details §1 exist, each mapping to a requirement list; *(new)* `TestCatalogueRequirementListsMatchTheRuling` asserts each list's exact keys and labels; *(new)* `TestCatalogueHasFiveNamedLists` asserts the five shipped named lists and their strictness tiers.
- [ ] **AC2 — the fail-opens are closed.** Pass bar: `cd apps/core && go test ./internal/policy/ -run 'TestIsRegulated|TestRequirements|TestParseVertical' -count=1` → exit 0; *(new)* `TestIsRegulatedAgreesWithRequirementsOnUnknown` asserts the two readers agree for an unknown vertical; *(new)* `TestEmptyVerticalIsNotRecognised` asserts the empty string does not resolve to a vertical; *(new)* `TestUnmappableResolvesGenericProof` asserts the fallback is exactly `business_registration` + `registering_authority` + `registered_practitioner_name` — not the licence triple and not the empty list.
- [ ] **AC3 — the `Expires` rule holds, and only one requirement per list expires.** Pass bar: `cd apps/core && go test ./internal/policy/ -run 'TestExpires' -count=1` → exit 0 **with the test present** (`go test ./internal/policy/ -list 'TestExpires' | grep -c 'TestExpires'` → exit 0, output ≥ 1 — Go exits 0 on a pattern that matches nothing, so the existence assertion is part of the bar); *(new)* `TestAtMostOneExpiringRequirementPerList` asserts every list in the catalogue carries at most one `Expires: true` requirement, and asserts the ruled contents: the **two** shipped regulated lists (`healthcare`, `legal`) each mark `license_number` and `license_expiry` and NOT `certification_body`, and the fallback `defaultRegulated` marks three.
- [ ] **AC4 — the engine is tenancy-bound and refuses a foreign actor.** Pass bar: `cd apps/core && go test ./internal/policy/ -run 'TestEngine' -count=1` → exit 0; *(new)* `TestOverrideFromAnotherTenantIsRefused` asserts an actor whose tenant id is not the engine's tenancy is refused with a fail-closed error and an audit entry; *(new)* `TestResolveIsTenancyScoped` asserts two engines for two tenancies resolve different requirement sets.
- [ ] **AC5 — the tenant's list is a shipped list, and relaxation is class-gated.** Pass bar: `cd apps/core && go test ./internal/policy/ -run 'TestRequirementListSelection' -count=1` → exit 0; *(new)* `TestTenantSelectsAShippedList` asserts a selection naming a tenant-authored key is refused; *(new)* `TestRelaxationRequiresThePermissionClass` asserts a relaxation without the matching class is refused and audited, and that tightening needs no class.
- [ ] **AC6 — `tenants.industry` is controlled, and the write path rejects what it does not carry.** Pass bar: `cd apps/core && go test ./internal/models/ ./internal/journey/ -run 'TestTenantIndustry' -count=1` → exit 0; *(new)* `TestTenantIndustryRejectsUnknownValue` asserts an unknown value is refused, naming the valid keys; *(new)* `TestTenantIndustryAcceptsRetiredAlias` asserts a retired alias is accepted and stored as its canonical key; *(new)* `TestTenantIndustryIsNotNull` asserts the column is NOT NULL.
- [ ] **AC7 — the migration is model-equal-SQL, hermetically, and the backfill is specified.** Pass bar: `cd apps/core && go test ./internal/models/ -run 'TestTenantIndustryColumnsMatchSQL' -count=1` → exit 0 with the test present; the test compares the Bun model against the parsed migration files **through the `ddlparity` helper's new PUBLIC-TABLE mode** (the shipped helper skips every non-`tenant_template.*` table by construction — `apps/core/internal/testutil/ddlparity/catalog.go:83-88,476-483` — and its model/SQL keys do not match for a schema-qualified table, `:485-488`), against an unreachable DSN. The comparison is made against **`models.Tenant`** (the registered source of truth, `apps/core/internal/models/public.go:57-74,98`), and `models.TenantBun` is reconciled with it. Pass bar: `test -f apps/core/migrations/0000*_tenant_industry_controlled.up.sql && test -f apps/core/migrations/0000*_tenant_industry_controlled.down.sql && echo PAIR_EXISTS` → exit 0, output `PAIR_EXISTS`. Pass bar: `grep -c "WHY" apps/core/migrations/0000*_tenant_industry_controlled.up.sql` → exit 0, output ≥ 1.
- [ ] **AC8 — the predicate names the column the schema lands.** Pass bar: `grep -c "verification_status" apps/core/internal/policy/predicate.go` → exit 0, output ≥ 1; `grep -c "verification_state" apps/core/internal/policy/predicate.go` → exit 0, output **0**.
- [ ] **AC9 — the catalogue endpoint serves the tenant-facing list.** Pass bar: `cd apps/core && go test ./internal/policy/ -run 'TestCatalogueEndpoint' -count=1` → exit 0; *(new)* `TestCatalogueEndpointServesKeysLabelsAndConsequences` asserts the served payload carries, for every vertical, its canonical key, its tenant-facing label, its requirement list with keys and labels, its strictness tier, and a non-empty one-sentence consequence.
- [ ] **AC10 — the re-verification edge is legal and the sweep moves only the affected providers.** Pass bar: `cd apps/core && go test ./internal/policy/ -run 'TestTightening' -count=1` → exit 0; *(new)* `TestVerifiedToRegisteredIsLegal` asserts the new edge exists and clears the verification fields; *(new)* `TestTighteningMovesOnlyUnsatisfiedProviders` asserts a provider whose evidence satisfies the new list is untouched and one that does not is moved back to `registered`; *(new)* `TestRelaxationUnverifiesNobody`.
- [ ] **AC11 — scoped static + test gates, and the doc-integrity gate.** Pass bar: `cd apps/core && go vet ./internal/policy/ ./internal/models/ ./internal/journey/` → exit 0, no diagnostics. Pass bar: `cd apps/core && go test ./internal/policy/ ./internal/models/ -count=1 -coverprofile=coverage.out; go tool cover -func=coverage.out` → ≥60% statement coverage on every touched `internal/` package, and no `--- FAIL` line outside the foreign live-DB integration set named in [TKT-050's AC8](TKT-050-provider-journey-impl.md). Pass bar: `node scripts/gate-doc-integrity.mjs` → exit 0 for this ticket's own findings.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

Every `-run '<pattern>'` bar below carries a **test-existence assertion** alongside it (`go test <pkg> -list '<Pattern>' | grep -c '<TestName>'` → exit 0, output ≥ 1): Go exits 0 on a pattern that matches nothing — measured, `cd apps/core && go test ./internal/policy/ -run 'TestNoSuchThingZZZ' -count=1` → `ok … [no tests to run]`, exit 0 — so an existence assertion is part of every bar.

```bash
cd apps/core && go vet ./internal/policy/ ./internal/models/ ./internal/journey/
cd apps/core && go test ./internal/policy/ ./internal/models/ -count=1 -coverprofile=coverage.out
cd apps/core && go tool cover -func=coverage.out
cd apps/core && go test ./internal/policy/ -run 'TestVerticalCatalogue|TestIsRegulated|TestEngine|TestTightening' -count=1
grep -c "verification_status" apps/core/internal/policy/predicate.go ; grep -c "verification_state" apps/core/internal/policy/predicate.go
node scripts/gate-doc-integrity.mjs
```

## Files touched (TKT-103g)

| File | Change | Commit |
| ---- | ------ | ------ |
| (filled at close, with the 40-char SHAs) | | |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (QA rows in gate order: test → static → doc integrity → close) | | | |

## Risks / open questions

- **ADR-038 must be `reviewed`/`accepted` before this slice implements.** It is `draft` (`docs/adr/ADR-038-vertical-policy-subject.md:5`), its reviewers (`security`, `backend-lead`) are summoned and have returned nothing, and `accepted` is the user's decision alone (`docs/adr/README.md:12-13`). Until then this ticket is `draft` and nothing may be dispatched against it.
- **The catalogue endpoint's route is the transport's.** The handler and its payload are this slice; the route and the gateway wiring are the uncut provider-journey transport slice (the Supervisor's). The tenant onboarding form keeps its six-button list working unchanged through the transition, so the endpoint's absence does not break onboarding.
- **The legacy backfill needs the alias list to be complete.** The alias map is exactly the six labels the current form offers; any further legacy spelling must be enumerated against the corpus before the migration runs, or a live tenancy's marketplace silently becomes `general`. The read-path fallback records the resolution, so a miss is visible rather than silent.
- **The `tenants.industry` rename is deferred.** The column keeps its name for this release; renaming it to `tenants.vertical` is a named cleanup owned by `database-lead`, so the wire contract and the onboarding form do not break in the same release the vocabulary becomes controlled.
- **The marketplace provider-identity relation is decided but not built** (ADR-038 D5, Deferred item 2 — owner architect with backend-lead). Until it lands, an unattached independent has no provider identity row in any tenancy, and therefore — by the product ruling — no release: they may hold an account, a profile and availability, but they are not discoverable, not bookable and not payable.
- **`providers.user_id` is not landed** (TKT-208b), so the provider row cannot yet point at the tenant-scoped identity. That linkage is load-bearing for the marketplace relation above.
- **The workspace is dirty with other lanes' work; stage only owned files** (path-scoped `git add`, never a swept index).
