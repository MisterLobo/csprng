<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-038b — Org-id referential discipline for `tenant.org_booking_policies` and `tenant.org_settings`

- **Status:** draft
- **Date:** 2026-11-13
- **Tags:** database, backend, architecture
- **Linked ticket:** `docs/tickets/TKT-317-orgs-schema-carrier.md` (`done`) — the carrier that binds the target table; this lettered sibling carries **no ticket of its own**, per the user's 2026-11-13 directive (a pin first, an implementation/build ticket only on user acceptance of this ADR alone). Parent: [ADR-038](ADR-038-vertical-policy-subject.md) (`accepted`, 2026-11-01), amended by [ADR-038a](ADR-038a-vertical-policy-subject.review-backend-r15.md) (`accepted`, 2026-11-06) — **both parents untouched**.
- **Author:** architect · **Reviewers:** database-lead, backend-lead — the `database` tag routes the schema/FK half to `database-lead` and the `backend` tag routes the org-deletion seam half to `backend-lead`; the `architecture` tag would normally route to `architect`, and because the authoring agent **is** the architect, that side is carried by `backend-lead`'s structural review plus the user's acceptance. The authoring agent may not be the sole reviewer of its own ADR (`docs/adr/README.md:9`). **security is deliberately not summoned**: this ruling narrows neither an authz boundary nor a tenant-isolation boundary — the same-schema rule it stands on is cited (C3), not widened — and the only fail-closed surface it touches is a database-integrity refusal, which is `database-lead`'s half.
- **Measurement HEAD:** `c28042bc2e9db088ce843ca9a93292216b6b3ed6` (2026-11-13). Every `file:line` below was re-measured against it.

## Purpose

Two tenant-local configuration tables — `tenant.org_booking_policies` and `tenant.org_settings` — point at `orgs` by an unenforced `org_id` TEXT column with **no foreign key at HEAD**, while the org carrier itself (`tenant_{tid}.orgs`) now exists (TKT-317, `done`). An org DELETE at HEAD is therefore **not** refused by the database when config rows exist: the rows silently dangle, and neither the detach discipline ADR-038a D9 ruled for providers (`ON DELETE SET NULL`, status re-evaluation) nor any rule at all covers config rows. The user ruled on 2026-11-13 that this be pinned **in an ADR, for now** — not as an implementation/build ticket. This ADR pins exactly that, and nothing else.

## Audience

- **architect:** owns this ADR — the referential-discipline ruling (D1–D4) and its scope fence; author.
- **database-lead:** reviews the database half — buildability of the two FKs against the tenant template shape at HEAD, the RESTRICT semantics on org deletion, and the no-retype/no-reshape fences (D3, D4).
- **backend-lead:** reviews the backend half — the org-deletion seam's refusal class (an `org_id`-RESTRICT violation must surface as a refusal, never as detachment/cascade/silent detach) and the interplay with `DeleteOrg`'s existing detach audit.
- **devops-qa / database-qa (via the carrier ticket, not here):** own the future migration lane — explicitly **not started** by this ADR; see Deferred D-1.
- **project-manager:** owns the ADR index row in `docs/adr/README.md` (not edited here; this slice writes one file).

## Context

**C1 — The user's 2026-11-13 directives, verbatim.** (1) "pinned in an ADR, for now (NOT an implementation/build ticket at this stage)"; (2) "the orgs.tenant_id is either sentinel zeroed UUID or NULL"; (3) "orgs.id is the column the tenant-local tables point their org_id FKs at"; (4) "ON DELETE should RESTRICT when config rows exist". This ADR decides exactly these, against the corpus at HEAD; anything beyond them is out of scope by construction.

**C2 — The orgs carrier landed and is sound at HEAD.** `tenant_template.orgs` is created by `000042_orgs_schema_carrier.up.sql:77-84` (`id TEXT PRIMARY KEY`, `tenant_id UUID` nullable, sentinel CHECK `orgs_tenant_id_sentinel_chk` at `:83`); the Bun model `Orgs` is `apps/core/internal/models/orgs.go:31-37` (`ID string` `bun:"id,pk,type:text"`), registered in `TenantModels()` (`apps/core/internal/models/tenant.go:403`); per-tenant materialisation runs through `EnsureTenantSchema` (`apps/core/internal/models/tenant.go:667` — `ensureTenantForeignKeys` call site). TKT-317 is `done` (`docs/tickets/TKT-317-orgs-schema-carrier.md:7`), and its Audit record carries the grade-A code review and the doc-integrity exit 0. The `orgs` table does **not** come from `000025_tenant_identity.up.sql` (that migration carries the tenant-scoped `memberships` carrier; `grep -n 'orgs' apps/core/migrations/000025_tenant_identity.up.sql` → no matches) — it lands via `000042` (template) and `EnsureTenantSchema` (runtime), which is the honest reading of "the orgs template".

**C3 — The same-schema rule is a cited constraint, not re-ruled here.** ADR-038 (accepted) point 9 states: "Since both `providers` and `orgs` live in the same tenant schema (`tenant_{tid}`), the FK is same-schema and does not violate the tenant-isolation rule (no tenant-to-public FK)" (`docs/adr/ADR-038-vertical-policy-subject.md:746`). ADR-038a (accepted) states the same for its D9 (`docs/adr/ADR-038a-vertical-policy-subject.review-backend-r15.md:60`). This ADR stands on that rule: both target tables live in the **same** tenant schema as `orgs`, so both FKs are same-schema and the isolation constraint is satisfied by construction. This ADR neither widens nor narrows that rule.

**C4 — The sentinel rule (carried from ADR-038a, cited not re-ruled).** `orgs.tenant_id` is exactly `NULL` or `uuid.Nil` (`'00000000-0000-0000-0000-000000000000'`), exhaustive over the mapping and enforced by the database CHECK `orgs_tenant_id_sentinel_chk` (`apps/core/migrations/000042_orgs_schema_carrier.up.sql:83-84`; single source `OrgsChecks`, `apps/core/internal/models/orgs.go:51-54`; Bun cannot render CHECKs from tags — `availability.go:20`). A third value is not storable (`docs/adr/ADR-038a-vertical-policy-subject.review-backend-r15.md:50`, sentinel mapping; TKT-317 AC6, `docs/tickets/TKT-317-orgs-schema-carrier.md:97`). `tenant_id = uuid.Nil` is intra-row metadata, never a resolvable FK to `public.tenants` (ADR-038 point 7, `ADR-038-vertical-policy-subject.md:742`; ADR-038a D7, `ADR-038a:50`).

**C5 — `orgs.id` is TEXT, deliberately.** `orgs.id` is `TEXT PRIMARY KEY` (`000042_orgs_schema_carrier.up.sql:80`; Bun model `bun:"id,pk,type:text"`, `apps/core/internal/models/orgs.go:33`), matching the established TEXT natural keys of the tenant config tables (`docs/tickets/TKT-317-orgs-schema-carrier.md:49`, Implementation details — "`Orgs` … `bun:"id,pk,type:text"`"; recorded in the TKT-317 decision log, the 2026-11-06 row "Round-15 fix 4 (EXPRESS FK)"). This ADR does not retype it (see Alternatives rejected).

**C6 — The two target tables at HEAD, re-measured.**

- **`tenant.org_booking_policies`.** Template `CREATE TABLE tenant_template.org_booking_policies` at `apps/core/migrations/000020_availability_ddl.up.sql:121-129` — `org_id TEXT PRIMARY KEY` at `:122`. Bun model `OrgBookingPolicies` at `apps/core/internal/models/availability.go:111-121` (`OrgID string` `bun:"org_id,pk,type:text"` at `:114`), registered in `TenantModels()` at `apps/core/internal/models/tenant.go:387`. No FK, no `REFERENCES` clause anywhere: `grep -n 'REFERENCES' apps/core/migrations/*.up.sql | grep -i 'org_booking_policies'` → no matches. Rows: none seeded.
- **`tenant.org_settings`.** Template `CREATE TABLE tenant_template.org_settings` at `apps/core/migrations/000001_init.up.sql:161-167` — `id UUID PRIMARY KEY DEFAULT gen_random_uuid()` at `:162`, `org_id TEXT NOT NULL` at `:163`, plus `org_settings_org_idx` at `:169-171`. Bun model `OrgSetting` at `apps/core/internal/models/tenant.go:354-362` (`OrgID string` `bun:"org_id,notnull,type:text"` at `:358`), registered in `TenantModels()` at `apps/core/internal/models/tenant.go:380`. No FK: `grep -n 'REFERENCES' apps/core/migrations/*.up.sql | grep -i 'org_settings'` → no matches. Rows: none seeded.
- **Zero-row status, honestly stated.** The in-tree corpus carries no production seed path into either table at HEAD: the only `INSERT` into `org_booking_policies` anywhere is a test fixture (`apps/core/internal/models/availability_integration_test.go:145`, `INSERT INTO <schema>.org_booking_policies (org_id) VALUES ('o1')`); no seed, migration, fixture or infra script `INSERT`s into `org_settings` (`grep -rniE 'insert into.*(org_booking_policies|org_settings)' apps/ infrastructure/ scripts/ docs/` → the one test hit above, nothing else). The template creates both tables empty. **No live database was queried for this ADR; the zero-row claim is an in-tree statement, and the scratch venue was not touched.** Both tables are therefore empty of rows at HEAD, and an empty referenced set does not change D1/D2.
- **ERD agrees.** `docs/architecture/schema-erd.md:356-364` (`tenant_org_booking_policies`), `:303-308` (`tenant_org_settings`), `:365-370` (`tenant_orgs`); the only org-FK relation drawn at HEAD is `tenant_orgs ||--o{ tenant_providers` at `:467`.

**C7 — Nothing enforces org-referential integrity on config rows at HEAD.** Neither table carries an FK to `orgs(id)` (C6), so `DELETE FROM tenant_{tid}.orgs` is **not refused by the database** while config rows exist: config rows dangle with no detection, no detach, no refusal. The shipped org-FK discipline (C8) covers only `providers`. This is the gap this ADR pins shut.

**C8 — The one shipped org-FK rule stands, and this ADR does not re-rule it.** `providers.org_id → orgs(id)` with `ON DELETE SET NULL`, applied to every materialised tenant schema at runtime by `EnsureTenantSchema` from the single-source descriptor `OrgsForeignKeys` (`apps/core/internal/models/orgs.go:76-78`; registry `tenantExtraForeignKeys` at `apps/core/internal/models/tenant.go:689-691`; applier `ensureTenantForeignKeys` at `:901`; template deliberately carries no FK — disclosed deviation, TKT-317 decision log 2026-11-06, `docs/tickets/TKT-317-orgs-schema-carrier.md:87`). Pinned by ADR-038 point 9 (`ADR-038-vertical-policy-subject.md:746`), ADR-038a D9 (`ADR-038a:60`), and TKT-317 (`done`). **This ADR neither relitigates nor widens it.**

**C9 — The directives to pin, and what is deliberately not decided.** The user ruled on 2026-11-13 that the discipline be **pinned in an ADR, for now** — the pin is the deliverable; implementation (migration, constraint names, tests, deletion-path behaviour) lands only on user acceptance of this ADR alone, as a lettered sibling/implementation ticket cut by the lane in Deferred D-1. No build is authorised and none starts.

## Decision

**D1 — Both `tenant.org_booking_policies.org_id` and `tenant.org_settings.org_id` carry FKs targeting `tenant_{tid}.orgs(id)`, same-schema.**

Each FK is declared in the tenant schema's own scope, against `tenant_{tid}.orgs(id)` — never against a `public` carrier, never cross-schema. The FK target is `orgs.id` because that is the column the tenant-local tables point their `org_id` FKs at (user directive (3), C1), and it is `TEXT → TEXT` (C5).

*Reasoning:* both tables name the org they govern by the same TEXT natural key `orgs.id` carries; the same-schema rule (C3) is satisfied by construction; and the config row's referent is the org row, so the FK expresses exactly the row-level truth that is currently unenforced (C7). Alternatives to the FK-per-table shape were considered and rejected below.

**D2 — ON DELETE is `RESTRICT` whenever a config row exists.**

The FK's referential action is `ON DELETE RESTRICT`. **Whenever a dependent config row exists, the FK engine refuses the org `DELETE` — no detachment, no cascade, no silent detach.** A `tenant.org_booking_policies` row (`org_id` PK, at most one per org — `000020_availability_ddl.up.sql:122`) or any `tenant.org_settings` row (`org_id TEXT NOT NULL`, one per key per org — `000001_init.up.sql:163`) naming the org makes the `DELETE FROM tenant_{tid}.orgs` fail at the statement, by the database's own referential engine, before any row is removed. There is no service-layer detachment for these carriers, no cascade, and no path that leaves config rows pointing at a missing org.

*Reasoning:* config rows are the org's configuration authority — a booking-policy row or a settings KV entry is meaningless without the org it governs, and silently detaching or cascading it destroys the very reference the RESTRICT exists to protect. The fail-closed direction is refusal: the operator (or the org-deletion seam) must resolve the config rows — delete them, archive them, or re-home them — before the org can be deleted, and the refusal makes that resolution mandatory and observable rather than optional. `RESTRICT` is named deliberately over `NO ACTION`: the user ruled the action by name (C1 directive (4)), and `RESTRICT` is never deferrable — the refusal cannot be postponed to a deferred-constraint check in a transaction that later commits the delete. This is the same fail-closed posture ADR-038a ruled for the detach audit's absence (audit alone is not the rule, `ADR-038a:60`) and TKT-317's detach re-evaluation enforces for providers — applied here at the database engine instead of the service layer, because config rows have no status flag to re-evaluate and detaching them would be a lie about what they configure.

**D3 — Scope fence: only the two named carriers.**

This ruling binds **exactly** `tenant.org_booking_policies.org_id` and `tenant.org_settings.org_id`. Any other tenant-local table with an org-referencing column joins this class only by amendment to this ADR, by an accepted ADR that names it — never by an implementer's judgement, a migration that rides along, or a "while we're here" widening of the carrier ticket.

*Reasoning:* the user's directive names these two (C1); the class boundary is what makes the rule fail-closed in the sense that matters for review — every member of the class must carry the RESTRICT, so an unlisted table must never acquire the FK silently, and a new table must not take the detach shape by analogy.

**D4 — The shipped `providers.org_id` `ON DELETE SET NULL` rule stands, and is not re-ruled, widened, or narrowed by this ADR.**

`providers.org_id → orgs(id) ON DELETE SET NULL` (C8) remains exactly as ADR-038 point 9, ADR-038a D9 and TKT-317 ruled and shipped it. This ADR does not convert it to RESTRICT, does not extend it to config tables, does not touch its detach audit, and does not touch its status re-evaluation. The asymmetry is deliberate: a detached **provider** remains a bookable independent (ADR-038's amendment, bookable on `providers.status`), while a detached **config row** has no fallback meaning at all (D2) — the two carriers differ in what a detach would destroy, so they differ in referential action.

*Reasoning:* one rule per carrier, each fail-closed on its own failure mode. Conflating them would either weaken the provider detach (forcing org deletion to fail while providers exist — an offboarding impossibility) or weaken the config RESTRICT (silently orphaning configuration). Naming the standing rule here keeps a future reader from "fixing" the asymmetry by inspection.

## Alternatives rejected

- **Keep the status quo (no FK on either table).** Rejected — it is the gap (C7): an org DELETE leaves config rows dangling with no detection, and the user ruled the discipline (C1).
- **`ON DELETE SET NULL` on the config tables (mirror the provider detach).** Rejected — a config row detached from its org loses the only thing it configures; the detach would be silent (no status to re-evaluate, no meaningful audit) and is exactly the "silent detach" D2 forbids.
- **`ON DELETE CASCADE`.** Rejected — deleting an org would delete its booking policy and settings rows, destroying configuration history an auditor may need and violating the no-silent-detach rule in the opposite direction.
- **`NO ACTION` (the default, deferrable) instead of `RESTRICT`.** Rejected — `NO ACTION` permits the check to be deferred to transaction end and can be silenced by a constraint trigger; `RESTRICT` (not deferrable — C2/D2) cannot. The user ruled the action by name (C1 directive (4)); the ADR does not soften the named ruling.
- **A service-layer guard in `DeleteOrg` instead of (or in addition to) the FK.** Rejected as the *mechanism* of record — the seam is not in the database, and `DeleteOrg` (`apps/core/internal/models/orgs_detach.go`) is the provider detach path only. A service-layer refusal alone is one missed call away from not running; the FK is enforced by the engine on every path that deletes. A service-layer surfacing of the refusal class is required at implementation (Deferred D-1) — as the **error class**, not as a second authority.
- **Broaden the class to every tenant table with an `org_id` column.** Rejected — D3; only the two named tables are ruled; anything else is an amendment.
- **Retype `orgs.id` (e.g. `UUID`) or reshape `tenant.orgs` to carry a kind/type column.** Rejected — `orgs.id` is TEXT by deliberate ruling (C5); no retype, no reshaping, no `kind` column (ADR-038a D7's rejection stands).
- **Change the owners/hearing mechanics pinned at the `orgs` table carrier (TKT-317): model layout, CHECK shape, `EnsureTenantSchema` application, detach audit, status re-evaluation.** Rejected — this ADR pins D1–D4 only; the carrier's recorded mechanics are untouched.
- **Author the migration now, or cut the carrier ticket now.** Rejected — user directive (C1 directive (1)): pinned in an ADR, for now; implementation lands only on user acceptance of **this** ADR alone, via Deferred D-1.
- **Treat the zero-row state (C6) as a licence to defer the FK.** Rejected — emptiness is not a contract; the unenforced column is a defect today, and the RESTRICT is cheap while both tables are empty.

## Consequences

- **What becomes true (on implementation, not before):** every materialised `tenant_{tid}` schema gains two FKs `… org_id → orgs(id) ON DELETE RESTRICT`; an org `DELETE` with a `org_booking_policies` or any `org_settings` row present is refused by the database, unconditionally, on every path (service, admin tool, console); a dependent row blocks the org delete until it is explicitly removed, archived, or re-homed.
- **What becomes harder:** org offboarding gains a mandatory config-resolution step; an org cannot be deleted while any config row exists, and the refusal is loud, not silent. This is accepted deliberately — fail-closed over convenience — and the escape hatch is an amendment to this ADR, not a session decision.
- **What changes for readers at HEAD:** nothing — this ADR authors no migration, no model, no test (Purpose; C9). The FK shape is pinned; the shipping mechanism is Deferred D-1.
- **Trust assumptions carried forward, not newly introduced:** the schema boundary is a naming convention, not a privilege boundary — the refs (`search_path` default resolution) bind at the door; the FK is the one control the database itself enforces (ADR-038 trust assumption (x), `ADR-038-vertical-policy-subject.md:391`; D2's corrected statement at `:256`). The FK narrows nothing about cross-tenant isolation; it adds a same-schema referential invariant.
- **Cost accepted:** two FKs per materialised schema; a deliberate asymmetry with the provider detach (D4) that a skimming reader may misread as inconsistency — D4 exists to prevent exactly that misreading.
- **Non-goals restated:** no migration; no retype; no reshaping; no widening beyond the two carriers; no build dispatch; no ticket cut; no edit to ADR-038, ADR-038a or TKT-317.

## Enforcement surfaces

- **The referential engine is the enforcement.** D2 is carried by the FK declaration itself — `ON DELETE RESTRICT` in the tenant schema's DDL, emitted and applied through the same single-source `TableForeignKey` descriptor discipline the provider FK already uses (`apps/core/internal/models/orgs.go:56-78`; registry `tenantExtraForeignKeys`, `apps/core/internal/models/tenant.go:689-691`; runtime application in `EnsureTenantSchema`'s `ensureTenantForeignKeys` pass, `:901`; the scratch-venue tests pin the exact rendered statement — see TKT-317 `Files touched` and decision log `:87,:89`). The database refuses the org `DELETE`; no application code path is needed to "remember" to check.
- **Config-row-aware delete refusal (the contract):** when a dependent row exists at delete time, the org-deletion seam (and any other caller) receives the engine's refusal — SQLSTATE `23503` (foreign-key violation) — and must surface it as a **refusal class** (uniform shape, no oracle, never "removed anyway", never detached). It must never be mapped to success, never result in a deleted org, and never in a silently detached or cascaded config row (D2). Whether a human-facing refusal mentions *which* table blocked the delete is the implementation lane's call (`Deferred D-1`); the stated minimum is that the failure is a refusal, fail-closed.
- **Exactly two declarations, no more.** The class set for this enforcement is the two named carriers (D3); an enforcement entry for a third table is a defect of this ADR's fence, not an improvement.
- **What carries the rule after acceptance:** the `TableForeignKey` descriptor pair + `EnsureTenantSchema` (runtime shape) + template SQL (`000020`/`000001` successor or amendment, per the Go-first chain in `docs/architecture/migration-policy.md`) + the carrier ticket's parity and FK behaviour tests — all owned by Deferred D-1, none authored here. This ADR names the mechanism so the carrier is reachable; it does not write it.
- **ADR-038a/TKT-317 surfaces are consumed read-only:** the detach audit and status re-evaluation remain providers-only (D4) and are not re-tested, re-scoped or re-asserted here.

## Deferred

| Item | Owner | What it blocks | Trigger to revisit |
| ---- | ----- | -------------- | ------------------ |
| **D-1 — Implementation migration lane and carrier-ticket cut:** the `000043`-class successor migration (or in-place amendments per `docs/architecture/migration-policy.md`, Go-first — model → `TenantModels()` → `migrate diff` SQL → same commit), the two FKs, their runtime application through `tenantExtraForeignKeys()`, the org-deletion seam's refusal class for SQLSTATE `23503`, and the tests (FK existence in a materialised schema; org DELETE refused with a config row present; org DELETE succeeds with none; refusal surfaced as the named class; `providers.org_id` SET NULL unchanged). | backend-dev + database-lead + backend-qa | Both FKs landing; the config-row-aware refusal in production; any migration touching either table | **User acceptance of this ADR alone.** Not a green review, not a team-lead close, not a schedule — the user's `accepted` flip (This ADR alone; the parent ADRs are already accepted and do not substitute for it). |

## References

- [ADR-038 — Vertical-policy subject and the tenancy scope of provider entry policy](ADR-038-vertical-policy-subject.md) — parent, `accepted` 2026-11-01. Point 5 `:738` (org-as-tenant vs non-tenant decided at org-creation); point 7 `:742` (sentinel convention; no tenant-to-public FK); point 8 `:744` (orgs table required, ship-together); point 9 `:746` (`providers.org_id` FK, same-schema, `ON DELETE SET NULL`; the same-schema constraint this ADR stands on); point 7 intra-row note `:781`; trust assumption (x) `:391`. **Cited, never edited.**
- [ADR-038a — Independents bookable, ind_ schema retired, orgs table introduced](ADR-038a-vertical-policy-subject.review-backend-r15.md) — lettered amendment, `accepted` 2026-11-06. D7 `:50` (sentinel mapping NULL / uuid.Nil; CHECK); D8 `:56` (table creation; ship-together); D9 `:60` (`providers.org_id` FK, `ON DELETE SET NULL`; detach audit + status re-evaluation). **Cited, never edited.**
- [TKT-317 — Orgs schema carrier](../tickets/TKT-317-orgs-schema-carrier.md) — `done` (2026-11-06); the carrier owning the target table's implementation pattern: Go-first chain, `OrgsChecks`/`OrgsForeignKeys` single-source descriptors, `EnsureTenantSchema` runtime application, detach seam, Audit (grade A) `:137`, close verdict `:142`. Cited as the binding carrier for `orgs`; the FK placement supersession `:87` is honoured (runtime application, not template FK).
- [ADR-007 — Booking and scheduling engine](ADR-007-booking-scheduling-engine.md) — §7 DDL source for `org_booking_policies` (`:636-644` as minted verbatim in `000020_availability_ddl.up.sql:121-129`).
- `apps/core/migrations/000020_availability_ddl.up.sql:121-129` — `tenant_template.org_booking_policies` at HEAD; `:122` `org_id TEXT PRIMARY KEY`.
- `apps/core/migrations/000001_init.up.sql:161-171` — `tenant_template.org_settings` at HEAD; `:163` `org_id TEXT NOT NULL`; `:169-171` `org_settings_org_idx`.
- `apps/core/migrations/000042_orgs_schema_carrier.up.sql:77-84` — `tenant_template.orgs` at HEAD; `:80` `id TEXT PRIMARY KEY`; `:83-84` sentinel CHECK.
- `apps/core/internal/models/orgs.go:31-37,51-54,56-78` — `Orgs` model, `OrgsChecks`, `TableForeignKey`/`OrgsForeignKeys` (the SET NULL descriptor this ADR cites and D1–D2 precede).
- `apps/core/internal/models/tenant.go:354-362` (`OrgSetting`), `:380` (`OrgSetting` registered), `:387` (`OrgBookingPolicies` registered), `:403` (`Orgs` registered), `:667` (`EnsureTenantSchema` FK pass call site), `:689-691` (`tenantExtraForeignKeys`), `:901` (`ensureTenantForeignKeys`).
- `apps/core/internal/models/availability.go:111-121` — `OrgBookingPolicies` at HEAD; `:114` `OrgID` PK; `:20` (Bun cannot render CHECKs from tags).
- `apps/core/internal/models/availability_integration_test.go:145` — the only `INSERT` into `org_booking_policies` in the in-tree corpus (test fixture; proves no seed exists).
- `docs/architecture/schema-erd.md:303-308,356-364,365-370,467` — ERD at HEAD; `:467` the only org-FK edge drawn (`tenant_providers`).
- `docs/architecture/migration-policy.md` — the Go-first chain the D-1 lane must follow.
- [House rules / doc-integrity and ADR-review-integrity gates](../../scripts/gate-doc-integrity.mjs) — run on this cut; see Decision log.
- [ADR-041a — Tenant configuration settings](ADR-041a-tenant-configuration-settings.md) — sibling lettered ADR documenting the same house pattern; cited for form only, never edited.

## Review rubric

The rubric ([docs/adr/README.md](README.md) → *The review rubric and the round cap*) grades the six criteria on the house scale, **`B−` floor**, one half per reviewer; the **overall grade is the lowest half grade**, and `accepted` is the user's decision alone.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context | PENDING (database-lead) · PENDING (backend-lead) | Not graded — the review has not run |
| B — Goal | PENDING (database-lead) · PENDING (backend-lead) | Not graded — the review has not run |
| C — Substance | PENDING (database-lead) · PENDING (backend-lead) | Not graded — the review has not run |
| D — Alternatives | PENDING (database-lead) · PENDING (backend-lead) | Not graded — the review has not run |
| E — Deferred | PENDING (database-lead) · PENDING (backend-lead) | Not graded — the review has not run |
| F — Exposure | PENDING (database-lead) · PENDING (backend-lead) | Not graded — the review has not run |

**Halves and the overall grade:** database-lead — database half — **PENDING**; backend-lead — backend half — **PENDING**. **Overall: PENDING** (floor: `B−`; `accepted` is the user's alone; no grade is issued by this cut).

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-13 | `database-lead` | PENDING | NONE — No review has run. The reviewer is summoned per the `database` tag; `accepted` is the user's decision alone, and `B−` is the floor both halves must clear. No grade issued; none fabricated. |
| 2026-11-13 | `backend-lead` | PENDING | NONE — No review has run. The reviewer is summoned per the `backend` tag; `accepted` is the user's decision alone, and `B−` is the floor both halves must clear. No grade issued; none fabricated. |

`Status: reviewed` requires an ACCEPT row from each summoned reviewer (`docs/adr/README.md`, review loop steps 3–4); `accepted` is the user's decision alone (`docs/adr/README.md:13`). The author may not be the sole reviewer of its own ADR.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-13 | Cut ADR-038b as the lettered sibling of ADR-038 (parent `accepted`), carrying exactly the user's four 2026-11-13 directives: an ADR pin, now, not an implementation/build ticket (C1); both target tables' FKs target `tenant_{tid}.orgs(id)` same-schema (D1); `ON DELETE RESTRICT` whenever a config row exists, engine-enforced, no detach/cascade/silent detach (D2); scope fence — only `org_booking_policies` and `org_settings` (D3); shipped `providers.org_id` `ON DELETE SET NULL` cited out, not re-ruled (D4). | The user directed the pin verbatim and limited the class; ADR-038/ADR-038a/TKT-317 had already ruled the carrier and the provider-detach asymmetry, leaving config rows unruled — the one gap this closes. Cutting implementation now would bypass the user's acceptance gate and the pre-flight; the pin is additive and touches no existing artifact. | Implementation lane now — rejected: user directive pins an ADR only. Broadening the class — rejected: the directive names two. Retyping/reshaping `orgs` — rejected: `orgs.id` TEXT is deliberate. Editing parents — rejected: lettered siblings never edit an accepted parent. |
| 2026-11-13 | Zero-row status of both tables is recorded as an in-tree statement (C6): the only INSERT into `org_booking_policies` is a test fixture (`availability_integration_test.go:145`); no seed path writes either table; no live database was queried and the scratch venue was not touched. | The honest measurement is the in-tree corpus; asserting a live-zero-row claim would fabricate verification this slice did not perform. The CHECK/FK discipline (D2) is meaningful regardless of row count. | Querying the venue for zero rows — rejected: out of scope for a docs-only pin; the claim must not outrun the evidence. |
