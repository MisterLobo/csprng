# Ticket: S5 re-registration campaign (TKT-218c)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, database
- **Status:** draft
- **Responsible agent:** backend-auth
- **Agents (lifecycle):** database-lead (author/cutter); backend-auth (implementer, pending); product (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`
- **Parent:** `docs/tickets/TKT-218-s5-brownfield-migration.md` (S5 brownfield migration — this ticket is the execution lane; TKT-218b is the procedure lane)
- **Depends:** TKT-218b (the split procedure must be built and rehearsed green before the first human tenancy is touched); TKT-103 (provider re-registrations re-enter its approval states); TKT-099 (campaign notices ride the existing email surface)

## Goal

Every human behind a legacy shared identity holds a working per-tenant enrollment reached through that tenant's own channel — no human locked out by S2's channel-less deny, no campaign surface revealing that the same human holds another tenancy, and the S0 inventory populations reading zero shared rows when the campaign closes.

## Background / context

S2's channel-less deny is by-design posture, not a defect — but it leaves every legacy shared identity unable to log in until S5 splits it (TKT-141:108, TKT-141:361). TKT-218b builds the split procedure (fresh `sub`s per tenancy, verifier re-registration, no data move); this ticket runs it against real humans, tenant by tenant. The 218a disposition design (recorded in TKT-218b's Decision log, consumed here not re-decided): machine rows (dead-tenant `vault:v1` rows, synthetic seed doubles) delete without ceremony; human rows split per (person, tenant) with fresh ceremonies; legacy shared rows delete only after the new triple serves a channel login; the anchor `public.users` row stays as routing plus SMTP only (ADR-025 section 6).

Constraints consumed, not re-decided: observational unlinkability on every campaign surface (ADR-025 section 2 — login, signup, reset, error messages, emails, no tenancy-revealing content); no persisted or logged cross-tenant correlator (ADR-025 section 8 — the campaign builds no human-to-tenancies map); existing enrollment and email surfaces only, no new credential UX (ADR-025:119 Deferred, TKT-099 noop sender); provider approval re-entry per TKT-103 (re-registration restores access, never bookability — bookable supply still requires passing the approval gates).

## Scope

- In scope:
  - Tenant-by-tenant execution order with a recorded per-tenant cutover (contact through tenant-local roster plus anchor email, one tenant fully cut before the next starts).
  - Per-human re-registration through the existing tenant-channel registration surface, with servability confirmation before legacy-row deletion.
  - Unlinkability negatives held green for the whole campaign (generic errors, no cross-tenant listing, recovery flows that do not disclose other tenancies).
  - TKT-103 handoff: re-registered providers land in approval states and re-pass the gates; nothing self-asserts bookable.
  - Closing census: the S0-inventory queries re-run to zero shared rows.
- Out of scope / non-goals:
  - Building or changing the split procedure itself (TKT-218b owns it — defects found mid-campaign route back there, never patched inline).
  - New enrollment, recovery, or notification UX (ADR-025:119 Deferred — the campaign uses what exists).
  - Production enablement cutover (TKT-129 gateway plus Signal threading, TKT-141:137).
  - S6 rewrites (TKT-052, TKT-070, TKT-051, TKT-125) — separate lane, runs after or alongside.

## Prerequisites

- WHAT infra: the target database carrying the legacy shared rows, plus the existing tenant-channel registration and email surfaces the campaign drives.
- HOW to reach it: through the TKT-218b procedure only — no hand-run SQL against shared tables, no ad-hoc enrollment writes.
- WHO provisions it: TKT-218b lands first (rehearsal green); a named operator owns the first production application of 000027 where still unapplied (TKT-192 residual 6) before any campaign step.
- STOP LINE: if TKT-218b is not rehearsed green, or 000027 is unapplied on the target, the campaign does not start — record the blocker and stop, never run the procedure by hand around the preflight.

## Plan

1. backend-auth plus product: publish the tenant order with the cutover record format (tenant, roster source, contact count, cutover timestamp, closing census) — machine rows already gone via TKT-218b, so this order covers human rows only.
2. backend-auth: per tenant, contact members through the tenant-local roster plus anchor email only (never a cross-tenant recipient list), drive re-registration through the existing tenant-channel surface, confirm each new triple serves a channel login, then release the legacy shared rows for procedure deletion.
3. backend-auth: hold the unlinkability negatives green across the campaign — every notice, error, and recovery flow keeps generic wording with no tenancy disclosure; any new surface gets a negative test before it sends.
4. backend-auth plus product: route every re-registered provider through the TKT-103 approval states (pending approval until the tenant admin passes the gates); verify no re-registration lands bookable without approval.
5. backend-auth: closing census — re-run the S0-inventory queries to zero shared rows and paste the outputs.
6. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-04 | Campaign runs tenant-by-tenant with one tenant fully cut before the next starts, contacted via tenant-local roster plus anchor email | Blast-radius containment (a defect in one tenant's cutover cannot strand another's members) plus unlinkability by construction — the campaign never needs the global human-to-tenancies map, so it never builds the correlator section 8 forbids. Anchor email is the contact key the anchor already holds for routing plus SMTP, which keeps contact tenant-scoped without inventing a new directory | Human-by-human sweep across tenancies (rejected: requires resolving every tenancy each human holds — the persisted correlator this migration exists to destroy — and a single message naming two tenancies violates section 2 on its face); all-tenants-at-once blast (rejected: couples every tenancy's cutover to the slowest human response and turns one defect into a platform-wide lockout) |
| 2026-10-04 | No campaign surface names, lists, or implies another tenancy — generic errors and tenancy-silent notices throughout, each new surface negatively tested before it sends | Section 2 binds every surface including emails and error messages, and the campaign is almost entirely surfaces (notices, resets, confirmations) — a reset email saying an address holds further tenancies is an enumeration oracle. Behavioral negatives assert the property without pinning message strings, per the ADR's own testability note | Disclosing tenancies to the address owner for convenience (rejected: owner-visible linkage is the operator trust assumption only — product surfaces stay silent, and convenience here is enumeration); pinning exact message strings instead of behavioral negatives (rejected: brittle to copy changes owned by product, and the property is the silence, not the wording) |
| 2026-10-04 | Existing registration and email surfaces only — no new enrollment UX, no campaign-specific recovery flow | ADR-025:119 Deferrs N-credential UX to a later decision and TKT-099 owns the email seam — the campaign is an execution lane, not a design lane, and new surfaces would need their own unlinkability review. Driving the surfaces S2 already built keeps the review surface at the negatives, which already exist | Bespoke migration enrollment flow (rejected: a second enrollment path is a second authority for identity creation — the dual-authority class ADR-025:111 bans — plus an unreviewed surface carrying section 2 obligations); waiting for new recovery UX first (rejected: blocks the migration on Deferred scope with no acceptance gate, stranding denied logins indefinitely) |
| 2026-10-04 | Re-registered providers re-enter TKT-103 approval states and nothing self-asserts bookable | TKT-103 governs bookable supply per vertical with tenant-admin approval — a migration that restores bookability by fiat would bypass the safety gates the vertical policies exist to enforce. Re-registration restores access (the login), approval restores supply (the booking) — the two are different properties owned by different tickets | Auto-approving migrated providers (rejected: converts the migration into an approval bypass, and regulated verticals would gain bookable supply no admin ever reviewed); skipping approval for previously-approved providers (rejected: approval attaches to the membership the migration replaces — carrying it over is a data move by another name, and the approving admin context may have changed) |
| 2026-10-04 | Procedure defects found mid-campaign route back to TKT-218b, never patched inline in the campaign | One procedure, one owner — inline patches fork the rehearsed artifact from the executed one, which voids the rehearsal evidence the campaign's safety rests on. The campaign pauses, 218b fixes plus re-rehearses, the campaign resumes on the green build | Hot-fixing the procedure mid-tenant (rejected: the executed procedure would no longer be the rehearsed one, and the per-tenant cutover records could not distinguish which tenants ran which variant); absorbing procedure ownership into the campaign (rejected: collapses the two-lane decomposition the parent exists to enforce) |
| 2026-10-04 | Priority P3 | Same standing as the parent and the procedure lane — enabling work on the accepted ADR-025 that unblocks S6 and login routing, with the deny as designed posture rather than live breakage | P1 (rejected: the denied logins are the designed posture pending this migration, not a wrong answer on a committed path); P4 (rejected: this is not hardening of a ruled control, it is the migration the accepted decision requires) |
| 2026-10-04 | Status draft as cut | The campaign cannot start until TKT-218b is rehearsed green, so draft records cut-not-startable — dispatch to open waits on the 218b dependency, never on a date | Cut as open (rejected: open would invite execution against an unbuilt procedure, the exact start the Prerequisites section forbids) |

## Acceptance criteria

- [ ] Tenant order published with cutover records, one tenant fully cut before the next starts — pass bar: campaign log in `## Verification` shows per-tenant contact count, cutover timestamp, and closing census with no interleaved tenant executions.
- [ ] No human-to-tenancies map built by campaign tooling — pass bar: code gate or negative test (`go test` in `apps/core`, `-run S5CampaignNoCrossTenantMap`, `-count=1`) exit 0 proving roster reads stay tenant-local.
- [ ] Every campaign notice keeps unlinkability — pass bar: behavioral negatives (`go test` in `apps/core`, `-run S5CampaignUnlinkability`, `-count=1`) exit 0 exercising notice, error, and recovery flows with no tenancy disclosure.
- [ ] Re-registered providers land in approval states with zero self-asserted bookable supply — pass bar: TKT-103 state query over re-registered providers shows none bookable without a recorded tenant-admin approval.
- [ ] No human from the split set remains denied by the legacy shape — pass bar: each cutover record carries a channel-login servability confirmation for every re-registered tenancy.
- [ ] Closing census reads zero shared rows — pass bar: `select user_id, count(distinct tenant_id) from public.memberships group by user_id having count(distinct tenant_id) > 1;` returns 0 rows, `select sub, count(*) from public.opaque_records group by sub having count(*) > 1;` returns 0 rows, `select count(*) from public.opaque_records where sub like 'vault:v1:%';` returns 0, outputs pasted in `## Verification`.
- [ ] QA gate green with coverage recorded — pass bar: `go test ./... -coverprofile=coverage.out` exit 0 with `internal/` coverage at or above 60%, `go vet ./...` exit 0, both pasted in `## Audit`.
- [ ] Doc-integrity gate green as the final gate — pass bar: `node scripts/gate-doc-integrity.mjs` exit 0 with zero REGRESSION findings on this ticket, pasted in `## Audit`.

## Verification

Not yet run.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-04 | database-lead | Cut (author/cutter) | Ticket cut from TEMPLATE.md consuming the 218a disposition design via TKT-218b; backend-auth plus product implement, testing plus QA gate, backend-lead closes — all pending |
| — | backend-testing | QA gate: `go test ./... -coverprofile=coverage.out` | pending |
| — | backend-qa | Static gate: `go vet ./...` | pending |
| — | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | pending |
| — | backend-lead | Close verdict + commits | pending |

## Risks / open questions

- Slowest-human coupling: per-tenant cutover waits on that tenant's members re-registering — product owns the nudge cadence and the definition of campaign-complete for unresponsive members (no lockout by surprise, no indefinite stall).
- TKT-103 is open — if its approval states are unbuilt when a provider-heavy tenant cuts over, the campaign pauses for that tenant rather than inventing interim bookability.
- Prod census is unknown — the campaign plan must size contact and support load from the target's actual inventory, not the illustrative dev numbers.
- Password reuse across a human's tenancies stays holder behavior (no shared-password oracle per ADR-025) — the campaign may nudge, never enforce, distinct passwords.
