# Ticket: Independent-provider model reference + product glossary (jargon → canonical)

- **Type:** docs
- **Tags:** architecture, docs
- **Status:** done (supervisor-verified 2026-09-15; see Verification)
- **Responsible agent:** architect (independent-model doc), ui-ux-design (glossary)
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Related tickets:** TKT-097 (term map source for glossary), TKT-096 (front-door copy), TKT-050 (P0 branch), TKT-052 (RBAC matrix), TKT-093 (settlement), TKT-044/045/046 (reviewed copy vocabulary)

## Goal

Two new reference docs, user-approved 2026-09-15: (1) a consolidated Independent-provider model reference pinning the org-less design end-to-end; (2) a product glossary mapping tech jargon to canonical user-facing terms for all future copy work.

## Background / context

Session 2026-09-15 established: (a) no doc states Independents are single-person orgs — the record consistently models them org-less (`rbac-rls.md:37`, `table-schemas.md:339-341`, `monetization.md:105-110`, key-hierarchy disjoint namespace, TKT-050 P0 branch), but the pieces are scattered across six arch docs with no single home and the single-person-org rejection rationale lives only in chat; (b) TKT-097 swept front-door jargon with a 14-row term map that currently lives only in that ticket — future copy work (onboarding/auth recurrences, `apps/web` build) needs it as a standing reference.

## Scope

- In scope — Doc A (architect): `docs/architecture/independent-provider-model.md` consolidating: org-less status + self-onboarding, `ind_{provider_id}` schema, `org_id = provider:{provider_id}` namespace, key path (rides org DEK path, disjoint tag), pricing (individual rate, 0% fee, individual subscription), P0 entry branch; link-not-restate the six sources (cite file:line, do not duplicate DDL/matrix text); record the single-person-org rejection with the five reasons from session (provisioning weight, ceremony mismatch, pricing break, matrix security surface, revision cost); list open gaps (entry path unbuilt, settlement specifics under TKT-093, approval/verification for regulated verticals).
- In scope — Doc B (ui-ux-design): product glossary mapping jargon → canonical term + usage note + source, seeded from the TKT-097 term map (console→workspace/account, tenant*→organization*, org_admin→Organization admin, provision\*→set up/prepare…, OAuth→dropped, async→automatic…, dashboard KEEP, SMB KEEP, T1/P0 codes KEEP) plus the audience vocabulary (B1/B2/C actors, Org-employed vs Independent, org admin/provider/client labels); placement at agent's recorded choice (suggested `docs/design/glossary.md`; must not invent conflicting authority — glossary defers to TKT-046 CTA vocabulary and arch docs on conflicts, record that rule in the doc).
- Out of scope / non-goals:
  - Changing the model (both docs pin the status quo; single-person-org stays rejected, not reopened).
  - Sweeping further copy (TKT-097 follow-up patch is separate).
  - Production code changes.

## Plan

1. architect: Doc A per scope (work under this ticket, append decisions with reasoning to Decision log).
2. ui-ux-design: Doc B per scope (same ticket, own Decision-log rows).
3. Supervisor: verify (link integrity, no duplicated DDL, glossary covers TKT-097 map, prettier), one owner commit per file, index, session.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                                                                                           | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | Alternatives rejected (and why)                                                                                                                                                                                                              |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-15 | (Supervisor) One ticket, two slices, one commit per file                                                                                                                           | Both docs were approved in the same user turn, share context (canonical-terms thread), and each has a clean single owner; separate tickets would double ceremony for two small references. One-commit-per-file preserves atomic scope.                                                                                                                                                                                                                                                                                              | Two tickets (rejected: overhead without traceability gain — slices are independent files, commits separate them) / folding into TKT-097 (rejected: that ticket is done/committed; new deliverables get their own ticket)                     |
| 2026-09-15 | (architect) Doc A as link-not-restate consolidation at `docs/architecture/independent-provider-model.md`                                                                           | The six aspects already exist and agree across six sources; restating DDL, matrix rows, or pricing tables would create a second authority that drifts. One quoted line (the org-less role definition) plus file:line citations keeps a single home without a second truth. Header/ownership/crossrefs style follows `table-schemas.md` and `marketplace-settlement-model.md` conventions.                                                                                                                                           | Duplicating DDL/matrix/pricing into the new doc (rejected: dual authority, guaranteed drift) / new ADR (rejected: no decision is made — this pins the status quo)                                                                            |
| 2026-09-15 | (architect) Single-person-org recorded as decided-and-closed with the five session reasons; "self-onboarded" read as role shape, not open signup                                   | The rejection rationale lived only in chat and risked relitigation; writing the five reasons (provisioning weight, ceremony mismatch, pricing break, matrix security surface, revision cost) into §7 with an ADR-to-reopen bar closes it. The glossary-adjacent tension (`rbac-rls.md:37` "self-onboarded" vs TKT-050 invite-only) is resolved in §§1/6: self-onboarded means no org manages them, entry still requires an invite token — and the `ind_`-scope creation path itself is listed as gap §8.1 rather than implied done. | Reopening the model question (rejected: out of scope — ticket pins the status quo) / silently dropping the invite-only nuance (rejected: would read as open signup, contradicting TKT-050:57)                                                |
| 2026-09-15 | (ui-ux-design) Doc B placed at `docs/design/glossary.md`, confirming the suggested path                                                                                            | Glossary is a design-owned user-facing copy reference sitting alongside the mockups it governs (`front-door/`, `onboarding/`, `auth/`); placing it under `docs/architecture/` would mix display guidance with precision authority and invite conflicts the deference rule exists to prevent.                                                                                                                                                                                                                                        | `docs/architecture/*` (rejected: arch docs are the precision authority this glossary defers to — co-locating display guidance there blurs the hierarchy) / ticket-only (rejected: the TKT-097 map is undiscoverable as a standing reference) |
| 2026-09-15 | (ui-ux-design) All 14 TKT-097 Decision-log rows promoted: 12 jargon→canonical entries + keeps table + exemptions/scope provenance                                                  | Every mapped family (console, tenant\* incl. scope/audit/isolation sub-rows, org_admin/b2.org_admin/c.provider, provision\*, OAuth, standalone org, async, ADR-011, dashboard/SMB/journey-code keeps, SSO triage note, data-\*/filename exemptions, front-door-only scoping) appears with canonical replacement, one-line usage note, and source citation — checklist-verified before return.                                                                                                                                       | Selective carry-over (rejected: dropping "minor" rows re-creates the scattered-source problem this ticket exists to fix)                                                                                                                     |
| 2026-09-15 | (ui-ux-design) Audience vocabulary added as a second table (B1/B2/C, Organization, Organization admin/Provider/Client, Org-employed vs Independent, Workspace/Account, Enterprise) | TKT-097 mapped jargon→replacement but never stated the positive vocabulary — future copy work needs the canonical actor/label set with display forms (e.g. never render "B1", never shorten to "Admin") sourced to overview.md:22, monetization.md:105-110, TKT-049/050 conventions.                                                                                                                                                                                                                                                | Jargon table only (rejected: tells writers what not to say without telling them what to say)                                                                                                                                                 |
| 2026-09-15 | (ui-ux-design) Explicit conflict-deference rule: TKT-046 CTAs + arch docs win                                                                                                      | Glossary authority conflicts were the ticket's flagged risk (copy convenience vs arch precision, e.g. SSO/SAML enterprise vocabulary); the rule makes the hierarchy unambiguous — CTAs are a reviewed contract, arch docs own precision, this file is display guidance only. Code/identifier carve-out included so no one "plain-languages" JWT claims or data attributes.                                                                                                                                                          | Silent convention (rejected: the exact failure mode the ticket warned about)                                                                                                                                                                 |

## Acceptance criteria

- [ ] Doc A exists at the agreed path, covers all six aspects + rejection rationale + open gaps, cites sources file:line, duplicates no DDL/matrix text.
- [ ] Doc B exists at the agreed path, covers the full TKT-097 map + audience vocabulary, states the conflict-deference rule (TKT-046 CTAs + arch docs win).
- [ ] Both docs prettier-clean; cross-links resolve (no dead file refs).
- [ ] One atomic commit per file, each with `Refs: TKT-098`, no push.

## Verification

Supervisor-verified 2026-09-15:

- Doc A (`docs/architecture/independent-provider-model.md`, 8.5KB): spot-citations resolve (`rbac-rls.md:37` self-onboarded line, `monetization.md:110` Independent row, `overview.md:22` actors); grep confirms no `CREATE` DDL / copied pricing-matrix rows (link-not-restate holds); §§7–8 present (rejection closed + gaps).
- Doc B (`docs/design/glossary.md`, 12.8KB, 27 table rows): all TKT-097 families + audience vocabulary present; deference rule present.
- `prettier --check` clean on both new files.
- Commits (one per file, owners): `18f2466` (Doc A, architect) + `d2b5e7b` (Doc B, ui-ux-design), each `Refs: TKT-098`. No push.

## Risks / open questions

- Glossary authority conflicts (copy convenience vs arch precision, e.g. SSO/SAML enterprise vocabulary) — the deference rule must be explicit in Doc B.
- Workspace is dirty with other slices' work; stage only owned files.
