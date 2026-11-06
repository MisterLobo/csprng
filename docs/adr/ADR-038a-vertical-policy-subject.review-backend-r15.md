<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-038a — independents bookable, ind_ schema retired, orgs table introduced

- **Status:** draft
- **Tags:** architecture, backend, security — max 3, most-specific first
- **Date:** 2026-11-03
- **Amends (by reference; body untouched):** [ADR-038-vertical-policy-subject.md](./ADR-038-vertical-policy-subject.md) D4 and the bound-dependency product ruling (amendment section, revision round 15) — ADR-038's text is cited, never rewritten
- **Supersedes:** [ADR-004](ADR-004-rbac-rls.md) `ind_` schema provisions only (lines 26, 63); [ADR-025](ADR-025-rbac-rls.md) `ind_` schema portion only (per amendment text)
- **References:** [ADR-004 — RBAC/RLS](./ADR-004-rbac-rls.md) (`ind_` schema provisions, lines 26, 63); [ADR-025](./ADR-025-rbac-rls.md) (`ind_` schema portion); [ADR-036 — opt-in public tenant directory](./ADR-036-tenant-directory.md) (draft vehicle); [`apps/core/internal/booking/saga.go`](../../apps/core/internal/booking/saga.go) (guard, line 1006); [`service.go`](../../apps/core/internal/booking/service.go) (guard, lines 485-489)
- **Related tickets:** [TKT-103](../tickets/TKT-103-vertical-policy-approval.md) (parent); [TKT-103d](../tickets/TKT-103d-non-regulated-entry-vertical-resolution.md) (carrier for the guard work); new carrier tickets named as absent in the amendment's "What remains open" items are listed in Deferred
- **Linked ticket:** `docs/tickets/TKT-103-vertical-policy-approval.md` (parent — this amendment must be `accepted` before that ticket implements it)
- **Author:** architect · **Reviewers:** backend-lead, security — the tags name them; the author may not be the sole reviewer

## Purpose

The bound-dependency product ruling ([ADR-038](./ADR-038-vertical-policy-subject.md), line 223) states: "The platform releases NOBODY outside a tenancy" and that an unattached independent "holds no provider identity row, therefore no resolved requirement set and therefore no release", concluding that independents are "not discoverable, not bookable, not payable."

**This premise is wrong.** Independents are NOT outside every tenancy. They are C-side actors who operate within a marketplace tenancy they do not own or administer. Their `ind_` scope (`ind_{provider_id}`) is an identity and schema artifact (ADR-004, ADR-025) — it exists for isolation, not for marketplace participation. The independent's marketplace participation (discovery, booking, payment, verification) goes through the marketplace tenancy they operate in, not through the `ind_` scope. This amendment decides now because the ticket family (TKT-103 and its children) cannot proceed on a false premise, and the `orgs` table it requires is a required artifact of the decision, not an optional follow-up.

## Audience

- **architect:** owns this amendment — the premise correction, the retirement decision, the orgs table and sentinel convention, and the `providers.org_id` FK shape; author
- **backend-lead:** reviews the `backend` half — buildability of the orgs table, the sentinel convention, and the FK; owns TKT-103d, the carrier for the guard work in Deferred item 2
- **security:** reviews the `security` half — the sentinel guard (Deferred item 4) and the fail-closed property of org deletion (Deferred item 5); verdict PENDING (no security review of the amendment exists yet)
- **backend-auth:** implements TKT-103d — vertical resolution, the release decision, the booking-gate guard reconciliation (Deferred item 2), and the audit record
- **ADR-004 owner:** records the narrowed supersession in ADR-004's own decision log (Deferred item 6)

## Context

Independents are inside the marketplace tenancy, not outside it. The `ind_` scope is their identity artifact, not their marketplace tenancy: it exists for isolation, not for marketplace participation. The independent's marketplace participation — discovery, booking, payment, verification — goes through the marketplace tenancy they operate in. Amending ADR-038's D4 and the bound-dependency product ruling requires deciding what changes and what does not (see Decision and "What this amendment does NOT change" below), because the current ruling conflates the `ind_` scope (an identity artifact) with the independent's marketplace tenancy.

Two enforcement surfaces currently refuse independents, and the tree is already part-way to this amendment's ruling: in `apps/core/internal/booking/saga.go:1006` the guard is `if !provider.Active /*|| provider.OrgID == ""*/` — the OrgID clause is already commented out — while `service.go:485-489` still contains an active `if provider.OrgID == ""` refusal (`internalInvariant("booking: provider row has no org scope")`). That surface is called out in Deferred item 2.

## Decision

**D1 — Premise correction.** "Releases NOBODY outside a tenancy" does not apply to independents, because independents are NOT outside a tenancy. They are inside a marketplace tenancy as C-side actors. The `ind_` scope is their identity artifact, not their marketplace tenancy.

**D2 — Withdraw "never booked / not discoverable, not bookable, not payable" for independents as marketplace participants.** Since independents operate within a marketplace tenancy, they are subject to that tenancy's release decision (which may be automatic if the tenancy's requirement list is empty). They CAN hold `providers.status = 'active'` because the marketplace tenancy's release decision sets it. They CAN be booked because the booking gate admits `'active'` providers. They CAN be discovered and paid because those are C-side marketplace capabilities.

**D3 — WITHDRAWN.** "Never released / never verified for the `ind_` scope as a policy subject" is WITHDRAWN — superseded by the `ind_` scope retirement decision (D6 below). The `ind_` scope no longer exists as a concept, so the clause is moot. The release happens at the marketplace-tenancy level for all C-side actors, independents included. D4's "the `ind_` scope is never a policy subject" is withdrawn with the scope itself.

**D4 — Unresolvable scope is a REFUSAL, never an empty list — preserved.** A scope that resolves to no tenancy (a lookup failure) still produces a REFUSAL, never an automatic release. This is unchanged.

**D5 — Org-as-tenants distinguished from non-tenant orgs, decided before the org exists.** An org-as-tenant is an organisation that owns a tenancy: it has a `public.tenants` row, declares an `industry` (controlled vocabulary, D6a), carries a resolved requirement list (D6b/D6h), and governs the providers within it as its B2 admin. A non-tenant org is an organisation that participates in another tenancy as a provider without owning one — it holds a provider identity row in that tenancy (D5) and is subject to that tenancy's release decision, but declares no industry of its own and carries no requirement set. Presence or absence of a `public.tenants` row carries the distinction: an org with a tenant row is a tenant; an org without one is a non-tenant participant. This distinction is decided at org-creation time, before the org exists in the platform — the onboarding flow determines whether the org creates a tenancy (becoming an org-as-tenant) or joins an existing marketplace tenancy (becoming a non-tenant org). A non-tenant org that later needs its own tenancy creates one through the onboarding flow (the same path any new tenant takes), at which point it becomes an org-as-tenant with its own vertical and requirement set. Promotion of a non-tenant org to org-as-tenant status (autonomy) is a future implementation/UX improvement and is NOT in scope of this amendment. This amendment covers only the offboarding-then-reboarding of a non-tenant org within its existing tenancy scope — it does not design, authorize, or implement the promotion path.

**D6 — Independents and org-affiliated providers are the same class of actor.** Both are C-side actors who live inside a tenant. Neither has its own schema. The `ind_` scope is therefore a rejected concept — it is retired, not merely deprecated or deferred. There is no "independent tenant" and no "independent schema"; an independent is a C-side actor inside a marketplace tenancy, subject to that tenancy's release decision, exactly as an org-affiliated provider is. The only difference between them is whether they hold an org affiliation within that tenancy (org-affiliated) or not (independent) — not whether they are inside a tenant.

**D7 — Orgs table is tenant-local with a sentinel convention.** Every org — whether non-tenant or org-as-tenant — has its own row in the `orgs` table. The table lives in the tenant schema (`tenant_{tid}.orgs`), NOT in `public`. Tenant-to-public FKs are forbidden (to preserve tenant isolation), so `orgs.tenant_id` cannot reference `public.tenants.id`. Non-tenant orgs have `tenant_id = NULL` (no owned tenancy); org-as-tenants have `tenant_id = uuid.Nil` (the zeroed UUID, meaning "this org owns its tenant schema"). The sentinel is the zeroed UUID — a well-known constant, not a magic literal — and appears only for org-as-tenants; every other org row carries `NULL`. `tenant_id = uuid.Nil` is intra-row metadata (not a resolvable FK) — only meaningful within that row's own tenant schema and must not be resolved as a foreign key to `public.tenants`. This design is downstream (no `orgs` table exists yet) and is recorded here as a constraint + convention for the future ticket that creates it.

**D8 — The `orgs` table is created by this amendment's implementation.** The `orgs` table is not deferred — it is a required artifact of this amendment because the org-as-tenant vs non-tenant-org distinction (D5) cannot be enforced without it. The table is created in the tenant schema (`tenant_{tid}.orgs`) as part of the amendment's implementation ticket, following the sentinel convention (D7). No org may be created without a corresponding `orgs` row; the onboarding flow writes the row at org-creation time (deciding `tenant_id = NULL` vs `tenant_id = uuid.Nil` based on whether the org creates a tenancy or joins an existing one). The table's creation, the sentinel convention, and the onboarding-flow decision are one atomic unit — they ship together or not at all.

**D9 — `providers.org_id` references `orgs.id` as a foreign key.** Since both `providers` and `orgs` live in the same tenant schema (`tenant_{tid}`), the FK is same-schema and does not violate the tenant-isolation rule (no tenant-to-public FK). `providers.org_id` is nullable: an independent (no org affiliation) has `org_id = NULL`; an org-affiliated provider has `org_id` pointing to its org's `orgs.id` row. The FK is `ON DELETE SET NULL` so that deleting an org does not cascade-delete its providers — it simply detaches them (they become independent). This FK is created as part of the same amendment implementation that creates the `orgs` table (D8) — they ship together.

## What this amendment does NOT change

- ADR-004's `ind_` schema isolation model — **RETIRED by this amendment (ind_ schema provisions only).** Independents do not need their own schema; they live in the tenant schema. The `ind_` scope (`ind_{provider_id}`) is an identity artifact that is retired; independents use the tenant schema (`tenant_{tid}`) like every other provider. The booking path already resolves the tenant schema via `AvailabilityScopeResolver` — no `ind_` resolution needed. This decision **supersedes ADR-004's `ind_`-schema provisions only** (ADR-004 lines 26, 63) — ADR-004's RBAC role grants and RLS policy language are untouched. ADR-036 (opt-in public tenant directory) is in **draft** status and is the vehicle for the tenant-directory side of this retirement; this amendment records the retirement decision itself. Retiring the `ind_` schema is now IN SCOPE of this amendment, not deferred.
- ADR-025's identity scope (synthetic `org_id = provider:{id}` + own `ind_` schema) — **the `ind_` schema portion is retired** by this amendment; the identity-scope provisions (per-tenant C-side identity, one enrollment per tenancy) remain.
- D1, D2, D3, D5, D6a–D6i (subject, placement, inform-only, attach, tenancy-bound engine, etc.) — UNCHANGED.
- D4 — **partially superseded.** D4's "unresolvable scope is a REFUSAL, never an empty list" is PRESERVED (D4 above). D4's "the `ind_` scope is never a policy subject / never released / never verified / never booked" is WITHDRAWN — the `ind_` scope no longer exists (D6 above), so those clauses are moot.
- D6g's enforced gate (`providers.status = 'active'` is the only booking gate, release is its only writer) — UNCHANGED. Independents become bookable because the marketplace tenancy's release decision sets their status to `'active'`, not because the gate is bypassed.
- D6c's read-path predicate (demands `verified`) — UNCHANGED. Discovery of independents follows the same predicate; an independent who has not been verified by the marketplace tenancy's release process is not discoverable.
- The "platform releases NOBODY outside a tenancy" rule — UNCHANGED. Independents are not outside a tenancy; they are inside one.

## Why this resolves the contradiction

The claim "independents are bookable" was previously contradictory with "never released" because the ADR conflated two things:

- **The `ind_` scope** (identity artifact) — **WITHDRAWN by this amendment (D6).** The scope no longer exists; there is no "independent tenant" and no "independent schema." An independent is a C-side actor inside a marketplace tenancy.
- **The independent as a marketplace participant** (C-side actor inside a marketplace tenancy, subject to that tenancy's release decision) — this is what becomes bookable.

"Never released" applied to the `ind_` scope as a policy subject, which no longer exists. The independent's marketplace participation (booking, discovery, payment) is governed by the marketplace tenancy, which CAN release them (auto-release if the tenancy's requirement list is empty, or manual release by the B2 admin).

## Alternatives considered

- **Keep never-booked (status quo):** rejected by the user — independents should be bookable marketplace participants.
- **Relocate independents into a tenant schema (no `ind_` scope): ADOPTED by this amendment.** The `ind_` scope is retired; independents use the tenant schema (`tenant_{tid}`) like every other provider. The booking path already resolves the tenant schema via `AvailabilityScopeResolver`. This supersedes ADR-004's `ind_`-schema provisions. ADR-036 (draft) is the vehicle for the tenant-directory side of this retirement.
- **Amend D6g to add an independent-specific booking gate:** rejected — unnecessary. The existing gate (`providers.status = 'active'`) works as-is once the independent is released by the marketplace tenancy.

## Consequences

- Independents inside a marketplace tenancy become bookable, discoverable, and payable: they CAN hold `providers.status = 'active'` (set by the marketplace tenancy's release decision), the booking gate admits `'active'` providers, and discovery and payment are C-side marketplace capabilities (D2). The `verified` predicate (D6c) and the enforced gate (D6g) are unchanged — independents become bookable because the marketplace tenancy's release decision sets their status, not because any gate is bypassed ("What this amendment does NOT change" above).
- The `ind_` scope is retired, not deprecated: ADR-004's `ind_`-schema provisions (lines 26, 63) and ADR-025's `ind_` schema portion are superseded, while ADR-004's RBAC role grants and RLS policy language and ADR-025's identity-scope provisions stand. The retirement decision is ADR-level (D6); the code change — removing the OrgID guard, retiring schema references — is downstream (Deferred item 1), and ADR-036 (draft) is the vehicle for the tenant-directory side.
- The org-as-tenant vs non-tenant-org distinction is decided at org-creation time by the onboarding flow (D5), and the `orgs` table (D7/D8) plus the `providers.org_id` FK (D9) are required, atomic implementation artifacts — they ship together or not at all. Because of the tenant-isolation rule (no tenant-to-public FKs), the sentinel convention carries the distinction instead of a cross-schema reference. Deferred items 3–5 carry the enforcement work (DDL parity, FK behavior, sentinel guard, deletion audit) with named test bars.
- The remaining enforcement surface is two guards: `saga.go:1006` (OrgID clause already commented out in the tree) and `service.go:485-489` (active refusal). The amendment takes position (a) in Deferred item 2 — remove/relax the `service.go` guard for independents with `status = 'active'`, refusing on `!provider.Active` only — and names TKT-103d (or a new ticket) as carrier. An org deletion that detaches providers must write a tenancy-level audit entry (Deferred item 5).

## Deferred

1. **`ind_` schema retirement (ADR-level decision recorded here; code change downstream).** Independents live inside a tenant (not their own `ind_` schema). The `ind_` scope (`ind_{provider_id}`) is an identity artifact that is retired; independents use the tenant schema (`tenant_{tid}`) like every other provider. The booking path already resolves the tenant schema via `AvailabilityScopeResolver` — no `ind_` resolution needed. The retirement **decision** is ADR-level (D6 above, superseding ADR-004's `ind_`-schema provisions). The **code change** (remove OrgID guard, retire schema references) is downstream. ADR-036 (opt-in public tenant directory, draft) is the vehicle for the tenant-directory side. **Owner:** architect (decision) / TKT-103d lane (code). **Carrier:** a ticket is needed. No ticket exists yet.
2. **OrgID guard in ReserveSlot (`saga.go:1006`) and in the booking service (`service.go:485-489`).** Two enforcement surfaces exist. In `saga.go` the guard is `if !provider.Active /*|| provider.OrgID == ""*/` — the OrgID clause is **already commented out**. But `service.go:485-489` still contains an **active** `if provider.OrgID == ""` refusal returning `internalInvariant("booking: provider row has no org scope")`. An independent (`org_id = NULL`) would be refused at the booking service layer even with `status = 'active'`, directly contradicting "independents are bookable." The amendment takes position (a): remove/relax it for independents with `status = 'active'` (refuse on `!provider.Active` only, treating `OrgID == ""` as a legitimate independent state). Remaining work: (i) confirm the commented-out state in `saga.go` is intentional and matches this ADR's ruling, or revert; (ii) remove/relax the `service.go:485-489` guard for independents; (iii) add test bars. **Test bars:** (a) a test asserts that an independent (`org_id = NULL`, `status = 'active'`) is admitted by the booking gate at BOTH `saga.go` and `service.go` layers; (b) a test asserts that an inactive provider is refused regardless of org affiliation. **Owner:** backend-auth (TKT-103d lane). **Carrier:** TKT-103d (or a new ticket). No ticket exists yet.
3. **Orgs table + sentinel + FK (new schema artifacts).** The `orgs` table (`tenant_{tid}.orgs`), the `uuid.Nil` sentinel convention, and the `providers.org_id` FK (`ON DELETE SET NULL`) are created by this amendment's implementation (D7–D9). **Test bars:** (a) DDL parity gate entry for `orgs` in the tenant-model parity gate (`tenant_tables_test.go:193`); (b) a migration test asserting FK behavior on org deletion (SET NULL, providers detached not deleted); (c) a test asserting the sentinel (`uuid.Nil`) appears only for org-as-tenants and `NULL` for all other org rows; (d) a test asserting no org is created without a corresponding `orgs` row. **Owner:** backend-lead (migration lane). **Carrier:** a new ticket (no ticket exists yet).
4. **Sentinel guard (security).** `uuid.Nil` as "this org owns its tenant schema" must not be mistaken for a real tenant id by any mis-scoped handle or cross-tenant aggregation. The schema boundary is a naming convention, not a privilege boundary (ADR-038:191, :391), so the sentinel's meaning must be enforced at the door, not by the database. **Test bar:** a test asserts that a handle resolving `tenant_id = uuid.Nil` is refused as a cross-tenant read, and that the sentinel is never used as a join key to `public.tenants`. **Owner:** security. **Carrier:** same ticket as item 3.
5. **FK fail-closed on org deletion (security).** `ON DELETE SET NULL` converts org-affiliated providers to independents. This transition must be auditable — an org deletion that detaches providers must write a tenancy-level audit entry recording which providers were detached and the actor. **Test bar:** a test asserts that org deletion writes an audit entry listing detached providers. **Owner:** security. **Carrier:** same ticket as item 3.
6. **ADR-004 supersession scope.** This amendment supersedes ADR-004's `ind_`-schema provisions only (lines 26, 63). ADR-004's RBAC role grants and RLS policy language are untouched. The supersession should be recorded in ADR-004's own decision log (append-only) by the ADR-004 owner. **Owner:** ADR-004 owner.
7. **Intra-row metadata clarification.** `tenant_id = uuid.Nil` for org-as-tenants is intra-row metadata (not a resolvable FK) — only meaningful within that row's own tenant schema. An implementer must not try to resolve it as a foreign key to `public.tenants`. This is stated here so the sentinel convention is not misread as a cross-schema reference. **Owner:** architect (stated in D7 above).

## References

- [ADR-038 — Vertical-policy subject and the tenancy scope of provider entry policy](./ADR-038-vertical-policy-subject.md) — amended by this ADR: D4 and the bound-dependency product ruling (amendment section, revision round 15); D6g and D6c stand; body untouched, cited by reference
- [ADR-004 — RBAC/RLS](./ADR-004-rbac-rls.md) — `ind_` schema provisions superseded (lines 26, 63); RBAC role grants and RLS policy language untouched
- [ADR-025](./ADR-025-rbac-rls.md) — `ind_` schema portion superseded; identity-scope provisions remain
- [ADR-036 — Opt-in public tenant directory](./ADR-036-tenant-directory.md) — draft vehicle for the tenant-directory side of the `ind_` retirement
- [ADR-022a — RTC control plane](./ADR-022a-rtc-control-plane.md) — lettered amendment ADR form reference
- [TKT-103](../tickets/TKT-103-vertical-policy-approval.md) — parent ticket
- [TKT-103d](../tickets/TKT-103d-non-regulated-entry-vertical-resolution.md) — carrier for the guard work (Deferred item 2)
- [`apps/core/internal/booking/saga.go`](../../apps/core/internal/booking/saga.go) — OrgID guard surface (line 1006, OrgID clause commented out)
- [`service.go`](../../apps/core/internal/booking/service.go) — active OrgID refusal (lines 485-489)
- `tenant_tables_test.go:193` — tenant-model parity gate, the DDL parity entry home for `orgs`

## Review rubric

The six criteria, the house scale, the B− floor, and the one-half-per-reviewer rule live in `docs/adr/README.md` → *The review rubric and the round cap*. Each reviewer grades its own domain's half; **the overall grade is the lowest half grade**.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context | B+ | The forcing problem (ind_ scope is identity artifact, not marketplace tenancy) is named and the saga citation is given. However the citation `saga.go:1002` is inaccurate: the guard is at `apps/core/internal/booking/saga.go:1006` (`if !provider.Active /*|| provider.OrgID == ""*/`), and the OrgID clause is already commented out in the tree. So the amendment's "What remains open" item 2 describes a code state that has already been partially applied. Either the amendment should acknowledge the code is already in the desired state (and only the citation needs correcting), or the tree edit should be reverted to match the ADR's narrative. As written, a reader cannot tell which is authoritative. |
| B — Goal | A | Clear: independents are C-side marketplace participants, not outside a tenancy; ind_ schema retired; orgs table + providers.org_id FK introduced. |
| C — Substance | B− | Buildability: the orgs table + providers.org_id FK are implementable (same tenant schema, nullable FK, ON DELETE SET NULL). No tenant-to-public FK violation. Reachable. ind_ retirement supersedes ADR-004's ind_ schema provisions (ADR-004 lines 26, 63). The supersession scope should be narrowed to "ind_ schema provisions only" — ADR-004 also carries RBAC role grants and RLS policy language that this amendment does not touch. As written ("supersedes ADR-004") it reads as full supersession. Orgs table sentinel convention (uuid.Nil for org-as-tenants, NULL otherwise) is expressible and consistent with the tenant-isolation rule. One open question: an org-as-tenant's org row lives in its own tenant schema (`tenant_{tid}.orgs`), so `tenant_id = uuid.Nil` is only meaningful within that row's own schema — the sentinel is intra-row metadata, not a cross-schema reference. That is fine but should be stated explicitly so an implementer does not try to resolve it as a FK. `providers.org_id` FK to `orgs.id`: buildable only after orgs table exists. The amendment correctly bundles them ("ship together"). Good. |
| D — Alternatives | A | Three alternatives considered, rejection reasons given. |
| E — Deferred | B | "What remains open" lists three items but (1) and (3) overlap ("ind_ schema retired" vs "carrier ticket needed"), and (2)'s guard is already commented out in code. The scoping between "in scope of this amendment" (item 1) and "downstream, not ADR-level" (header of the section) is contradictory — the section header says downstream/not ADR-level, but item 1 says the retirement is in scope. Reconcile: either the retirement decision is ADR-level (in the amendment) and only the code change is downstream, or move the retirement decision into the body. |
| F — Exposure | B− | The OrgID guard split (refuse on `!provider.Active` only) is fail-closed on the active-status dimension. However, no test bar is specified for: (a) the sentinel convention (uuid.Nil vs NULL), (b) the providers.org_id FK (nullable, ON DELETE SET NULL), (c) the onboarding-flow decision writing the orgs row atomically. Recommend adding a carrier test bar: DDL parity gate entry for `orgs`, a migration test asserting FK behavior on org deletion (SET NULL), and a test that an independent (org_id NULL) is bookable when active. |

**Halves and the overall grade:** backend-lead — backend half — B− (REQUEST-CHANGES, house floor B−); security — security half — PENDING (no security review of the amendment exists yet; none is recorded or fabricated here). **Overall: B−** (the lowest half grade; security half pending — the overall grade is provisional until the security half is graded).

### Required changes before ACCEPT (backend verdict, verbatim)

1. Correct citation: `saga.go:1006` (not 1002); acknowledge the OrgID clause is already commented out, or state the intended tree state.
2. Narrow supersession language: "supersedes ADR-004's ind_ schema provisions" (not ADR-004 wholesale).
3. Reconcile "What remains open" scoping: ADR-level decision vs downstream code change; remove overlap between items 1 and 3.
4. Add a test bar for the new schema artifacts (orgs table, sentinel, FK).
5. Clarify that `tenant_id = uuid.Nil` is intra-row metadata (not a resolvable FK) for org-as-tenants.

**Evidence (backend verdict, verbatim):**

- `apps/core/internal/booking/saga.go:1006` — guard location (OrgID clause commented out)
- `docs/adr/ADR-004-rbac-rls.md:26,63` — ind_ schema provisions being superseded
- `docs/adr/ADR-038-vertical-policy-subject.md:631,633,635` — orgs table / FK design
- `docs/adr/ADR-038-vertical-policy-subject.md:655-659` — "What remains open"

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-03 | `backend-lead` | REQUEST-CHANGES — backend half, grade B− (house floor B−) | EXPRESS ×3, STALE ×1 — the five required changes before ACCEPT and the per-criterion findings (A B+, B A, C B−, D A, E B, F B−) are recorded verbatim in ## Review rubric above, with the evidence. The verdict and grades are unchanged by this conversion; required changes are NOT yet addressed — this file stays `draft`. |
| 2026-11-03 | `security` | PENDING | No security review of the amendment exists yet — no security verdict is recorded or fabricated here. The security half is summoned for review; `accepted` is the user's decision alone. |
| 2026-11-06 | `architect` | Draft cut: conversion to amendment ADR | This file was converted from the backend review file into the amendment ADR: the decision body is extracted from [ADR-038-vertical-policy-subject.md](./ADR-038-vertical-policy-subject.md) lines 605–681 (revision round 15), and the backend review verdict above was moved verbatim into ## Review rubric / Review record. Form follows [ADR-022a](./ADR-022a-rtc-control-plane.md). |

`reviewed` requires an ACCEPT row here from each summoned reviewer (backend-lead and security); `accepted` is the user's decision alone. At HEAD, ADR-038's committed Status is `reviewed`; the amendment section's claims of acceptance in ADR-038-vertical-policy-subject.md:605-681 are uncommitted worktree text — this amendment inherits none of them and stays `draft`.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | Converted this file from the backend review file (backend-lead REQUEST-CHANGES, grade B−, round 15) into the amendment ADR ADR-038a, in the lettered amendment pattern of ADR-022a. The backend verdict moves verbatim into ## Review rubric / Review record. Status stays `draft` pending review; the amendment section's accepted claims (ADR-038-vertical-policy-subject.md:605-681) are uncommitted worktree text and are NOT inherited — ADR-038 at HEAD is `reviewed`. | The user ruling is that ADR-038a IS the ADR-038 amendment (a lettered amendment ADR like ADR-022a), NOT a review file. Keeping the review verdict only in this file left the decision body stranded inside ADR-038's body; making the amendment its own ADR lets both halves of the review loop run against it. The verdict is preserved verbatim so no review signal is lost in conversion. | Keeping the file as a pure review file — rejected: the user ruling is that ADR-038a is the amendment ADR, and the verdict is its Review record. Renaming or moving the file — rejected: the lettered filename is already cited; the conversion happens in place. |
