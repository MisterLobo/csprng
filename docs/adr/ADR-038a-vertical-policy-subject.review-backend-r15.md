<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-038a — Vertical-policy subject amendment, backend review round 15

- **Status:** draft
- **Tags:** backend
- **Date:** 2026-11-03
- **Amends (by reference; body untouched):** [ADR-038-vertical-policy-subject.md](./ADR-038-vertical-policy-subject.md) amendment section, lines 605–670 (revision round 15) — cited, never rewritten
- **References:** [ADR-038-vertical-policy-subject.md](./ADR-038-vertical-policy-subject.md) amendment section (revision round 15)
- **Related tickets:** [TKT-103](../tickets/TKT-103-vertical-policy-approval.md)
- **Linked ticket:** `docs/tickets/TKT-103-vertical-policy-approval.md`
- **Author:** architect · **Reviewers:** backend-lead — the tags name them; the author may not be the sole reviewer; the review verdict REQUEST-CHANGES grade B− lives in the body below

## Backend-tagged review — ADR-038 amendment (revision round 15)

**Reviewer:** backend-lead (backend half only)
**Scope:** amendment section, lines 605–670 of `docs/adr/ADR-038-vertical-policy-subject.md`
**Verdict:** REQUEST-CHANGES
**Grade:** B− (house floor B−)

## Per-criterion findings

**A — Context (cited from record):** B+. The forcing problem (ind_ scope is identity artifact, not marketplace tenancy) is named and the saga citation is given. However the citation `saga.go:1002` is inaccurate: the guard is at `apps/core/internal/booking/saga.go:1006` (`if !provider.Active /*|| provider.OrgID == ""*/`), and the OrgID clause is already commented out in the tree. So the amendment's "What remains open" item 2 describes a code state that has already been partially applied. Either the amendment should acknowledge the code is already in the desired state (and only the citation needs correcting), or the tree edit should be reverted to match the ADR's narrative. As written, a reader cannot tell which is authoritative.

**B — Goal:** A. Clear: independents are C-side marketplace participants, not outside a tenancy; ind_ schema retired; orgs table + providers.org_id FK introduced.

**C — Substance (correct, reachable, expressible):** B−.
- Buildability: the orgs table + providers.org_id FK are implementable (same tenant schema, nullable FK, ON DELETE SET NULL). No tenant-to-public FK violation. Reachable.
- ind_ retirement supersedes ADR-004's ind_ schema provisions (ADR-004 lines 26, 63). The supersession scope should be narrowed to "ind_ schema provisions only" — ADR-004 also carries RBAC role grants and RLS policy language that this amendment does not touch. As written ("supersedes ADR-004") it reads as full supersession.
- Orgs table sentinel convention (uuid.Nil for org-as-tenants, NULL otherwise) is expressible and consistent with the tenant-isolation rule. One open question: an org-as-tenant's org row lives in its *own* tenant schema (`tenant_{tid}.orgs`), so `tenant_id = uuid.Nil` is only meaningful within that row's own schema — the sentinel is intra-row metadata, not a cross-schema reference. That is fine but should be stated explicitly so an implementer does not try to resolve it as a FK.
- `providers.org_id` FK to `orgs.id`: buildable only after orgs table exists. The amendment correctly bundles them ("ship together"). Good.

**D — Alternatives:** A. Three alternatives considered, rejection reasons given.

**E — Deferred:** B. "What remains open" lists three items but (1) and (3) overlap ("ind_ schema retired" vs "carrier ticket needed"), and (2)'s guard is already commented out in code. The scoping between "in scope of this amendment" (item 1) and "downstream, not ADR-level" (header of the section) is contradictory — the section header says downstream/not ADR-level, but item 1 says the retirement is in scope. Reconcile: either the retirement decision is ADR-level (in the amendment) and only the code change is downstream, or move the retirement decision into the body.

**F — Exposure (fail-closed):** B−. The OrgID guard split (refuse on `!provider.Active` only) is fail-closed on the active-status dimension. However, no test bar is specified for: (a) the sentinel convention (uuid.Nil vs NULL), (b) the providers.org_id FK (nullable, ON DELETE SET NULL), (c) the onboarding-flow decision writing the orgs row atomically. Recommend adding a carrier test bar: DDL parity gate entry for `orgs`, a migration test asserting FK behavior on org deletion (SET NULL), and a test that an independent (org_id NULL) is bookable when active.

## Required changes before ACCEPT
1. Correct citation: `saga.go:1006` (not 1002); acknowledge the OrgID clause is already commented out, or state the intended tree state.
2. Narrow supersession language: "supersedes ADR-004's ind_ schema provisions" (not ADR-004 wholesale).
3. Reconcile "What remains open" scoping: ADR-level decision vs downstream code change; remove overlap between items 1 and 3.
4. Add a test bar for the new schema artifacts (orgs table, sentinel, FK).
5. Clarify that `tenant_id = uuid.Nil` is intra-row metadata (not a resolvable FK) for org-as-tenants.

## Evidence
- `apps/core/internal/booking/saga.go:1006` — guard location (OrgID clause commented out)
- `docs/adr/ADR-004-rbac-rls.md:26,63` — ind_ schema provisions being superseded
- `docs/adr/ADR-038-vertical-policy-subject.md:631,633,635` — orgs table / FK design
- `docs/adr/ADR-038-vertical-policy-subject.md:655-659` — "What remains open"
