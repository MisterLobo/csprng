<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-317a — the whole-carrier flip: `orgs.id` TEXT → UUID (own arc; sibling of TKT-317)

- **Type:** feature
- **Priority:** P4
- **Tags:** backend, database, security
- **Status:** draft
- **Responsible agent:** project-manager (cutter at 2026-11-19 standing user ruling) — dispatch owed to the user; nothing below dispatches
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-19); (pending) backend-dev (implementer); (pending) backend-testing (testing); (pending) backend-qa (QA); (pending) backend-lead (closer)
- **Created:** 2026-11-19
- **Linked sessions:** `docs/sessions/2026-11-19.md`
- **Linked ADRs:** [ADR-038a](../adr/ADR-038a-vertical-policy-subject.review-backend-r15.md) — accepted (the orgs carrier decision D7–D9) · [ADR-038b](../adr/ADR-038b-org-id-referential-discipline.md) — accepted (`orgs.id` TEXT natural key, FK discipline) · [ADR-038c](../adr/ADR-038c-universal-tenant-org-sentinel.md) — accepted (the uuid.Nil sentinel carrier, door rule) · [ADR-050](../adr/ADR-050-bun-go-first-model-discipline.md) — accepted (Bun model layer as migration carrier; never handwritten SQL for model-carried types) · [ADR-027a](../adr/ADR-027a-saas-bootstrap-on-tenant-origin.md) — accepted (TKT-316z dispatch rulings recorded here ride this arc, never at TKT-316z's lane)
- **Linked tickets:** [TKT-317](TKT-317-orgs-schema-carrier.md) (parent — done) · [TKT-103](TKT-103-vertical-policy-approval.md) (parent family) · [TKT-316z](TKT-316z-saas-lane-admit-and-walk.md) (the lane whose dispatch rulings commissioned this arc)

## Goal

Re-type the `orgs.id` carrier from TEXT to UUID, carrying every participating carrier in this one arc: the sentinel mark stays `tenant_id = uuid.Nil` (never the `id` cell); the `id` cell becomes a uuid with `gen_random_uuid()` at mint per the user's three-stage ruling 2026-11-19 at the TKT-316z dispatch (see Decision log rows below, verbatim); the Bun model layer is the migration carrier (never handwritten SQL for the model-carried carrier per the same ruling + ADR-050); accepted ADRs are never edited — this ticket is the lettered carrier for dispatch, and where the arc cannot land without amending an accepted ADR byte it escalates, it does not edit.

## Requirements (binding implementation rules)

- **R1 — The Bun model is the migration carrier.** `Orgs` (`apps/core/internal/models/orgs.go`) retypes `ID` to `uuid.UUID` with `bun:"id,pk,type:uuid,default:gen_random_uuid()"`; `TenantModels()` registration unchanged; migration SQL for the carrier type change derives from the model layer (hand-reviewed pair at the dispatch, per house migration-policy; the carrier type change is never a silent schema drift); no byte of accepted ADR-038a/b/c/050 is edited by hand. Supersedes: none.
- **R2 — The FK web re-types in the same arc.** Every carrier column in the participating TEXT family retypes in one commit family: `providers.org_id`, `org_settings.org_id`, `org_booking_policies.org_id` — TEXT → UUID; the `providers_org_id_fk` stays canonical name if byte-identical (verify FK type match at ensure); every `ON DELETE SET NULL`, door-rule, sentinel CHECK stays verbatim. Supersedes: none.
- **R3 — The sentinel is untouched in substance.** `OrgsSentinel` stays `"00000000-0000-0000-0000-000000000000"`; the `Checks` registry (`OrgsChecks`) carries the identical exhaustive `{NULL, uuid.Nil}` predicate verbatim; `IsOrgAsTenant`/`ResolveOrgTenantSchema` behavior unchanged; the sentinel never a join key to `public.tenants`; id-cell never uuid.Nil; no `NOT NULL` on `tenant_id`; no third value; CHECK never widened. Supersedes: none.
- **R4 — uuid-typed id cells carry DB-side default + app mint discipline.** `Orgs.ID` carries `default:gen_random_uuid()`; at ensure/provision time the sentinel row mints at the schema-creation transaction with no app-side uuid minting for the id cell (the prior app-minted uuid-as-TEXT carrier at TKT-316z dispatch is retired by addition to this arc, not by silent swap). Supersedes: TKT-316z dispatch pin `uuid.New()`-as-TEXT (F-DISPATCH-3 binding reading at that cut — superseded by this arc only at dispatch of this arc; never at TKT-316z).
- **R5 — Migration number owed at dispatch.** The migration pair cannot claim `000058` (webhook-owned at HEAD, `de2894433`/`TKT-316i`) nor `000059` (`000059_plan_prices` reused by the TKT-316z consuming build per its dispatch binding); the arc re-pins to the next free slot at dispatch; venue-state evidence (`pg15432/csprngtest`) read at dispatch; never hardcoded now. Supersedes: none.
- **R6 — Existing tenant schemas: zero-touch, never improvised.** At this cut `pg15432/csprngtest` carries no provisioned tenant schemas with participating rows. If any existing tenant schema is found to carry participating data at the build moment, STOP: disposition requires an explicit user ruling — a backfill across already-provisioned tenant schemas is never improvised inside this arc; it is either the empty path (nothing to flip) or a dispatch-blocking escalation recorded in this file. Supersedes: none.
- **R7 — Frozen lanes never move.** No byte of `apps/web/src/app/onboarding/*`, `apps/web/src/lib/tenant-journey/`, `apps/admin/src/tenant-onboard/*`, `apps/admin/src/app/onboarding/*`, `apps/gateway/src/tenant-journey/` changes in this arc; `apps/ops/` untouched except where a carrier call is strictly needed and its handler lane permits (2026-11-19 ruling lineage: functional parity never byte parity). Supersedes: none.
- **R8 — Per-tenant copies ride `EnsureTenantSchema`.** Template (`tenant_template.orgs`) re-types in the migration pair; `EnsureTenantSchema` creates per-tenant copies at the same type; the runtime carrier at `tenantExtraChecks()`/`OrgsChecks` carries its uuid shape; parity test proves template-vs-runtime identical (the TKT-317 pattern, verbatim). Supersedes: none.
- **R9 — A-floor code review mandatory.** Schema/migration + RLS-adjacent/touches-no-tenant rows: team-lead review is always required regardless of size; `## Audit` row with `grade A`/`A+`; doc-integrity exit 0; deletion of natural-key TEXT is a full-review change class at any size. Supersedes: none.
- **R10 — No ADR byte is edited; lettered sibling owed to the user at dispatch.** Where this arc's carrier change contradicts an accepted ADR byte (ADR-038a/b/c D7–D9, ADR-050 D2), it does not edit the byte — it escalates per ADR-discipline; a lettered sibling ADR (ADR-038d carrier re-date) rides TKT-317a only at the user's explicit dispatch word (per ADR-discipline; never automatic). Supersedes: none.

## Scope

- In scope:
  - The `orgs.id` TEXT→UUID carrier flip, all participating columns in the same commit family.
  - The `Orgs` Bun model re-type and the `EnsureTenantSchema`/template carrier riders as R8.
  - The "no handwritten SQL" carrier discipline: Bun model → registration → migration pair; the model rides first.
  - The sentinel mint arc: default-minted sentinel row at schema creation per R4.
  - Venue read-out at `pg15432`; TEXT columns carrying org ids across the corpus are re-typed or refused-named at this arc's dispatch.
- Out of scope / non-goals:
  - Anything at TKT-316z, any frozen lane, any ADR byte, any platform routing decision, any backfill of participating data at any venue (escalation requires user ruling only).
  - Any new admission class, any FA allowlist widening, any tenant-lane evidence for TKT-316z, any carrier vote on `tenant_id` (untouched, uuid.Nil forever), any widening of the `{NULL, uuid.Nil}` CHECK.

## Implementation details

- **Bun seam:** `Orgs` becomes `{ bun.BaseModel `bun:"table:orgs"`; ID uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`; TenantID *uuid.UUID `bun:"tenant_id,nullzero,type:uuid"`; CreatedAt time.Time `bun:"created_at,notnull,default:now()"` }`; `OrgsSentinel`/`OrgsChecks` byte-identical; `TenantModels()` registration line unchanged (cursor at `models/tenant.go:403`-class registry sites re-pinned by fetch at dispatch, never hardcoded now).
- **Template seam:** `tenant_template.orgs` re-types via the hand-reviewed migration pair at the dispatch-numbered slot; `EnsureTenantSchema()` materializes the per-tenant copy with the same definition; parity assertion is the runtime-vs-template type equality byte check.
- **FK seam:** `providers_org_id_fk` — the discriminant is column-type equality (already TEXT→TEXT at HEAD; becomes UUID→UUID at this arc without a name change) at both template and per-tenant copies; FK recreation rides the ensure phase, never deferred post-provision.
- **Migration seam:** `0000NN_orgs_id_uuid.up.sql` carries the cast (`USING id::uuid` where the carrier is TEXT — the only SAFE direction is TEXT→UUID cast for empty tables and the empty-venue case; per-tenant schema copies are re-created fresh at this venue); `down` re-types back to TEXT only if the venue shows zero participating data, else it refuses with the recorded reason.
- **Sentinel mint seam:** at `EnsureTenantSchema`, the schema-creation transaction INSERTs the org-as-tenant sentinel row with id default; no app-side uuid mint anywhere at this cut and beyond once this arc lands.
- **Venue seam:** `pg15432/csprngtest` — venue first via `templates` probe (`pg_class` + `pg_attribute`); the disposable venue means re-verify at dispatch; zero participating rows is a precondition; non-empty ⇒ STOP.
- **Gate seam:** direction-law `registry_models_test.go` / `rel_tags_test.go`, parity suite (`EnsureTenantSchema`-class tests), `go vet`, migration up/down cycle on the venue; A-floor code review at close.

## Acceptance criteria

- [ ] AC1 — Bun model re-typed: `Orgs.ID` `uuid.UUID` with `gen_random_uuid()` default; `TenantModels()` registration unchanged; direction-law and registry gates green (`registry_models_test.go`, `rel_tags_test.go`); `OrgsChecks` byte-identical to the cut carrier. (R1, R3, R4)
- [ ] AC2 — Migration pair named and numbered at dispatch (`0000NN_orgs_id_uuid.{up,down}.sql`, never `000058`, never `000059`); up applies clean on pg15432 venue chain; down rolls back clean on the same venue; the pair closes at the commit with the model (`go build ./cmd/core`, `go vet ./internal/...`). (R1, R5, R8)
- [ ] AC3 — FK web re-typed: `providers.org_id`, `org_settings.org_id`, `org_booking_policies.org_id` all `UUID`; FK created/verified between matching uuid columns at `EnsureTenantSchema`; `ON DELETE SET NULL` honored; FK name preserved if byte-identical (else re-pinned by addition with the migration seam named). (R2, R8)
- [ ] AC4 — Sentinel discipline preserved at uuid carriers: exhaustive CHECK `{NULL, uuid.Nil}`; sentinel row mints at the schema-creation transaction with default (no uuid mint code); a third value refused at the boundary; `IsOrgAsTenant` unchanged in behavior; `ResolveOrgTenantSchema` door rule unchanged; never a join key. (R3, R4, R8)
- [ ] AC5 — No TEXT natural key escapes: grep at close across migrations, Bun models, and non-test production `.go` for TEXT-typed carriers referencing `orgs.id` is empty; per-tenant runtime tests (`EnsureTenantSchema`-class) carry the uuid carrier end-to-end; `tenantExtraChecks()` asserted to carry only uuid-typed checks. (R1, R2, R8)
- [ ] AC6 — Venue evidence at pg15432: `tenant_template.orgs` re-typed ONCE at the migration pair; a freshly-provisioned tenant schema at the fixture `EnsureTenantSchema` carries uuid `id` with sentinel row minted by default; CHECK refusal for third value proven; down migration verified on the same venue. (R4, R5, R8, R10)
- [ ] AC7 — Existing tenant schemas: zero participating rows at this cut (pg15432 venue read-out recorded) — or the STOP-ruling path recorded in this file with the user's verdict; never improvised; never backfilled at this arc. (R6)
- [ ] AC8 — Frozen lanes byte-untouched: the close diff carries no path under `apps/web/src/app/onboarding/`, `apps/web/src/lib/tenant-journey/`, `apps/admin/src/tenant-onboard/`, `apps/admin/src/app/onboarding/`, `apps/gateway/src/tenant-journey/`; the frozen-lane freeze pins at the ADR-027a `F-DISPATCH-3` + ADR-027a D14 unchanged. (R7)
- [ ] AC9 — ADR byte discipline: accepted ADR-038a/b/c/050 bytes touched at zero paths in the close diff; if and only if this carrier change cannot land without an accepted-ADR amendment, the arc STOPS and a lettered sibling ADR (ADR-038d) cut is owed at the user's dispatch word — never automatic. (R10)
- [ ] AC10 — A-floor gates: team-lead code review (`A`/`A+`, audit row filed per L8), `go test ./... -coverprofile=coverage.out` for touched packages, `go vet ./...`, `node scripts/gate-doc-integrity.mjs` exit 0, `## Audit` row filed before `done`. (R9)

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-19 | **TKT-317a cut at `draft`; dispatch owed to user; whole-carrier flip scope** | User rulings 2026-11-19 (three-stage, verbatim, at the TKT-316z dispatch): (i) "the sentinel id should be uuid.Nil in tenant_id not ID cell. the ID cell should also be uuid.UUID with default"; (ii) carrier truth at `tenant_template.orgs` = `id TEXT PRIMARY KEY` with org-id TEXT natural keys everywhere (`providers.org_id` / `org_settings.org_id` / `org_booking_policies.org_id`; `providers_org_id_fk` TEXT→TEXT per TKT-317 / ADR-038a/b/c) — a TEXT→UUID re-type at TKT-316z would orphan that FK web at `EnsureTenantSchema`; (iii) final ruling, verbatim: **"Whole carrier flip (own arc)"**, and at the carrier's mechanism: **"update the Bun model not handwrite SQL migration"** (ADR-050 carrier discipline verbatim). Follow-on confirmation same evening, verbatim: "fine. TEXT now UUID later". TKT-316z's lane carries the app-minted uuid-as-TEXT pin at this cut (`F-DISPATCH-3`); this arc is the UUID-later that pin promises. Cut per AGENTS ticket-first; pre-flight owed at pick-up (both halves, cap 10) before any promotion; nothing dispatches here. | Doing the re-type inside TKT-316z (rejected at F-DISPATCH-3 and at this ruling — widens the consuming build's fence and orphans the FK web); re-typing `tenant_template.orgs` only without the participating FK web (rejected — a per-schema TEXT/UUID chimera breaks `EnsureTenantSchema` parity); a lettered ADR cut inside this ticket without the user's word (rejected — lettered siblings ride dispatch rulings, never automatic); silently superseding TKT-317 at this cut (rejected — TKT-317 is a done ticket at a named HEAD; this arc is its successor, never a rewrite) |

## Files touched (plan)

`apps/core/internal/models/orgs.go`, `orgs_detach.go`, `models/tenant.go` (registry anchors), `internal/provision/` (EnsureTenantSchema seam where the schema carrier changes), `apps/core/migrations/0000NN_orgs_id_uuid.{up,down}.sql` (number owed at dispatch), close-out docs and session log. Frozen paths: never.

## Risks / open questions

- Existing tenant schemas at any host carrying participating data — dispatch-blocking escalation only; never improvised.
- FK name continuity: `providers_org_id_fk` byte re-typed; verify FK stability at ensure.
- Template migration ordering: the template re-type commits before `EnsureTenantSchema` begins re-creating per-tenant copies — never re-typed mid-provision.

## Verification

To be filled at the consuming build's dispatch and at this arc's close — evidence rides here, never above.

```
<venue read-out at dispatch; up/down migration cycle at 15432; sentinel mint + third-value refusal at the per-tenant copy; down/up cycle check; gate exits>
```

## Audit (QA result + close-out)

To be written at this ticket's build close — kept present and empty at cut (the pre-flight gate never fills it; neither may the build review; team lead files the grade).

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-19 | Cut | project-manager (cutter) | n/a (draft; dispatch owed to user) | — | D-labelled lettered sibling of TKT-317; never dispatched at cut. |
