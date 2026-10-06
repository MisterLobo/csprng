# Ticket: S5 re-registration campaign (TKT-218c)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, database
- **Status:** open (promoted from `draft` 2026-10-06 — the as-cut precondition "TKT-218b is rehearsed green" is satisfied: 218b closed 2026-10-05 at 10/10 and the ledger probe below shows `s5split.Preflight`'s three gates all pass on the sanctioned venue)
- **Responsible agent:** backend-testing (next action: the QA gate — `go test ./... -coverprofile=coverage.out` + `go vet ./...`, recorded in `## Audit`; then database-qa, devops-qa, and backend-lead to close)
- **Agents (lifecycle):** database-lead (author/cutter); Supervisor (promotion + scope ruling, 2026-10-06); product (sequencing rulings, decided 2026-10-06); backend-auth (implementer, 2026-10-06 — AC-1..AC-6 evidenced, AC-7/AC-8 left to their owners); backend-testing (testing, pending); database-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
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
| 2026-10-06 | **The target population DOES NOT EXIST — measured, and it changes what this ticket can prove.** Read-only census of the only target in this repo (`csprng` @ 5432): multi-tenant `user_id` rows in `public.memberships` = 0; duplicate `sub` rows in `public.opaque_records` = 0; `vault:v1:` rows = 0; and the whole population is `opaque_records=0, users=6, memberships=0, invitations=234`. TKT-141's S0 inventory, run live 2026-09-26, recorded **53 opaque / 53 memberships / 54 users / 93 invitations** on that same database | The populations this campaign exists to migrate were re-provisioned away between 2026-09-26 and 2026-10-06 — a census of 0 with ZERO opaque_records and ZERO memberships reads as a re-provision, not as a completed split (a completed split would leave the machine rows deleted and the human rows replaced by per-tenant triples, not an empty table). So there is no human to re-register and AC-1/AC-3/AC-4/AC-5 have nothing to exercise; AC-6's census already reads 0 for free, which is the vacuous-green shape that produced F4 and F5 in TKT-218b | Reading the zero census as "the migration already succeeded" (rejected: an empty `opaque_records` is not the post-split state, and dev is AutoMigrate-managed so it never ran the chain at all); writing the campaign against dev anyway (rejected: `s5split.Preflight` reads `public.schema_migrations`, which dev does not have, so it refuses that target by construction — see the next row) |
| 2026-10-06 | **The dev database is structurally INELIGIBLE, not merely un-migrated.** `s5split.Preflight` gates on `SELECT count(*) FROM public.schema_migrations WHERE name LIKE '000027%'` (`apps/core/internal/s5split/split.go:33`). Dev carries only Bun's AutoMigrate ledger `public.bun_migrations` (20 rows, every one named `<timestamp>_public_auto`) and has **no `schema_migrations` table at all**; the query verbatim returns `ERROR: relation "public.schema_migrations" does not exist`, which `Preflight` wraps as `ErrPreflightRefused`. An earlier Supervisor claim that this was "an operator should apply 000027" was WRONG and is corrected here: on an AutoMigrate-managed target the chain is never applied, so the 000027 gate is unsatisfiable there permanently, by provisioning model | The 000027 gate is asking "has the demotion+erasure migration run here", and on this target that question has no answer because the runner that would answer it never ran. TKT-141's own S2 Verification already recorded the fact ("the dev DB has no `schema_migrations` ledger — it is AutoMigrate/dev-managed, not runner-managed"); the correction is to what it means for this ticket | Provisioning the chain on dev (rejected: `000003` cannot run there at all — it expects `public.users.email`, and dev's AutoMigrate-built table has the post-anchor shape `email_lookup`/`encrypted_email`, which is TKT-216's materialized-schema drift, not this ticket's defect); hand-applying 000027's SQL to dev to satisfy the gate (rejected: fakes the gate rather than satisfying it, and hand-running SQL against shared tables is forbidden by the Prerequisites' own STOP LINE) |
| 2026-10-06 | **SCOPE RULING — the campaign is built and proved against a SEEDED population on the sanctioned chain-managed venue, and the live dev estate is recorded as read-only evidence of its absence.** TKT-233 (`9ff2241`) unblocked `cmd/migrate` on this cluster by opening pgx instead of Bun pgdriver, so the committed chain now applies through the SANCTIONED CLI on `csprngtest` @ 15432. Verified 2026-10-06 on that venue: `schema_migrations` carries a `000027` row, `public.opaque_records` holds 0 tenant-bound `user_id` rows (with `app.current_tenant` + `app.is_b1_admin` set, per `s5split/venue_test.go:98-99`), and the role is `rolsuper=f, rolbypassrls=f` — **`s5split.Preflight`'s three gates all pass**, so the procedure is executable there and nowhere else in this repo | This is not a compromise forced by the empty dev estate; it is the only venue on which S5 CAN run, and 218b already rehearsed on it with the same discipline (chain-built through the sanctioned runner, five-population fixture, census asserted). Option (A) — park the four execution ACs behind a trigger — was considered and rejected as the answer to "finish S5": it closes nothing, leaves 4/8 ACs unticked, and leaves `s5split` with no in-tree consumer (QA's N3 already flagged that). Option (C) — re-seed dev and run for real — is off the table: `Preflight` refuses that target permanently per the row above | Seeding the dev database with a synthetic brownfield estate and running there (rejected: writes fabricated legacy data into a database other lanes use, against a target the procedure refuses by construction); closing 218c on the zero census as "nothing to migrate" (rejected: that is option (A) under a different name — it asserts a success the ticket never demonstrated, which is the vacuous-green failure TKT-218b's F4/F5 already documented); running the campaign against pgtest WITHOUT seeding (rejected: `validatePlan` refuses a plan naming nothing — "plan names nothing — refusing a vacuous run" (`split.go:232-234`) — and the census would read 0 without any run having happened) |
| 2026-10-06 | The seeded population is the 218a disposition set — the five populations, unchanged: P1 multi-tenant `user_id` (fresh `sub` per tenancy, legacy C-side grant rows deleted post-confirmation, anchor retained for routing+SMTP), P2 shared-`sub` verifier (fresh ceremony-only verifier, legacy shared row deleted post-confirmation), P3 dual-tenant seed doubles (deleted outright, deterministic re-seed where needed), P4 `vault:v1` dead-tenant rows (deleted outright, no ceremony), P5 `user_id` values NOT re-erased (procedure preflights on 000027 applied and refuses otherwise). Campaign order stays machine rows first then human rows tenant-by-tenant, never human-by-human | 218a's dispositions are the per-population contract and are CONSUMED here, not re-decided; 218b already encodes them and rehearses all five. Re-deciding them in the campaign lane would fork the procedure's contract from its execution | Re-deriving dispositions from the current venue state (rejected: the venue is a fixture, so its state is whatever the fixture seeds — deriving dispositions from it would make the contract a function of the test) |
| 2026-10-06 | **218b's carried QA residuals N1 and N6 land in this ticket's FIRST commit, per QA's own written recommendation.** N1 (LOW-MEDIUM): the "before ANY write" ordering is undefended against the machine pass — `bindingCasePlan` names no machine lists, so moving `bindAnchors` after `runMachinePass` leaves the whole package green, and on a real campaign plan (which ALWAYS carries machine lists) that reordering would purge vault and seed rows and only then refuse, exactly the property F1 claims to establish; QA verified the one-edit remedy kills it (adding `MachineScopes`/`VaultPurgeSubs` to the refusal plan). N6 (LOW-MEDIUM): the F2 policy pin reads ONE historical migration file (`000011_rls_enforcement.up.sql`), so it cannot fail on a LATER migration granting `public.memberships` a bypass, contradicting its own comment; the bypass direction is still caught by the VENUE (the rehearsal handle carries `app.is_b1_admin=true`), so this is an early-warning gap rather than a live hole | QA named both residuals and assigned them here by name in 218b's close row; a campaign plan is exactly the "real plan" N1's test gap failed to model, so N1's blind spot becomes a live defect the moment this ticket executes one. Fixing them here — not in 218b, which is closed — is the disposition QA asked for and keeps the closed lane's commits immutable | Deferring N1/N6 as "218b's problem" (rejected: 218b is closed; leaving a known blind spot in the ordering that guards every irreversible write, now that a real plan exists, is the failure mode the ticket exists to prevent); fixing them in a fresh 218b commit (rejected: re-opening a closed lane's slice to fix test gaps that only matter under this lane's execution) |
| 2026-10-06 | **PRODUCT — cutover record format: Plan step 1's loose list ("tenant, roster source, contact count, cutover timestamp, closing census") is now exact. ONE record per tenant, written EXACTLY ONCE at that tenant's terminal event, appended to the campaign log AC-1 already designates (this ticket's `## Verification`). Sixteen fields, no seventeenth, no per-member row.** Field names and types, for `backend-auth` to code against: `campaign_run_id string`; `tenant_slug string`; `roster_source string` (closed enum, exactly two values — `tenant_memberships_scoped` or `tenant_local_directory`); `provider_members_present bool`; `contacts_planned int`; `contacts_attempted int`; `contacts_completed int`; `contacts_suppressed int`; `contacts_unresponsive int`; `legacy_rows_retained int`; `cutover_opened_at time.Time` and `cutover_closed_at time.Time` (RFC 3339, UTC); `notice_attempts_max int`; `notice_window_days int`; `terminal_state string` (closed enum, exactly three values — `complete`, `complete_with_retained_legacy`, `blocked_pending_tkt_103a`); `closing_census struct{ multi_tenant_user_ids int; shared_subs int; vault_v1_rows int; tenant_bound_user_ids int }`, all four census ints run SCOPED to this one tenant. `contacts_completed` and `legacy_rows_retained` derive from `s5split.Result` per tenant scope (`TriplesCreated`, `LegacyRowsDeleted`); `contacts_attempted`, `contacts_suppressed` and `contacts_unresponsive` are campaign-side counters, because `internal/s5split` has no notion of a notice and must not grow one | **Per field, why it is there and what it is FORBIDDEN to contain.** `campaign_run_id`: ties a record to the run so a tenant cut under one procedure build is distinguishable from one cut under another — the 2026-10-04 row's own stated reason for banning inline procedure patches ("the per-tenant cutover records could not distinguish which tenants ran which variant") applies identically to a cadence revision. The same leak constraint 218b enforces transfers verbatim: the id must not embed any sub, anchor id, email, tenancy slug or tenant id (`s5split/split.go:305-330`, `runIDLeak`), and it is stamped into every tenant's `audit_log`, so a leaky label is a correlator in a string. `tenant_slug`: self-labelling, so a reader of the tenant's own record knows which cutover it is. NOT any other tenancy's slug, id or display name, and NOT a count of other tenancies — 218b already ruled that exact shape ("a count of how many tenancies one human holds, written into a tenant-local log, is exactly that correlator in a single integer"). `roster_source`: records WHICH tenant-local surface the contact list was read from, so tenant-locality is auditable from the record alone. NOT the query text, SQL, table path, or a roster snapshot: a stored query naming `public.memberships` with a cross-tenant group-by is the forbidden map in query form (218b: "a discovery query would build it"), and a snapshot IS the map. `provider_members_present`: one boolean read from this tenant's own roster role column, feeding the approval-sequencing ruling below. NOT the provider count, names, emails, or anything about whether any of them holds another tenancy. `contacts_planned`: the denominator that makes every other number interpretable and the anti-vacuity check — a count reading 0 for two opposite reasons asserts nothing (218b's F4/F5 lesson, verbatim). NOT any breakdown of it, by role, by outcome, or by any property finer than "this tenant's members". `contacts_attempted`: proves the window's contact budget was actually spent rather than silently skipped. NOT per-person sends, per-person timestamps, or per-person outcomes. `contacts_completed`: the count that proves how many servability confirmations were obtained BEFORE any legacy row was released — 218a P1/P2's delete interlock, counted. NOT per-person confirmation rows in this record; those belong to the tenant-local audit trail 218b already built (`AuditActionHumanConfirmed` keyed to that tenant's own fresh `sub`), which is structurally tenant-local, so duplicating them into a central record would move evidence from a tenant-local store into a cross-tenant one for no gain. `contacts_suppressed`: the members whose notice was withheld because the anchor already carried this campaign's window bit (the cadence ruling). NOT which anchor, how many notices that address received across the campaign, or in what order — one bit, no multiplicity, no tenancy. `contacts_unresponsive`: the terminal count from the completion ruling, whose legacy rows are RETAINED. NOT their identities, emails, or their retained `sub`s — pairing a retained `sub` with anything is the correlator. `legacy_rows_retained`: without it the closing census is unreadable, because a non-zero `multi_tenant_user_ids` and a tenant where nothing needed retaining look identical from the census alone. NOT which rows, which anchor, which `sub`. `cutover_opened_at`/`cutover_closed_at`: AC-1 requires a cutover timestamp, and the one-tenant-fully-cut rule is auditable only from intervals. NOT per-attempt times, and NOT granularity fine enough to interleave one human's activity across two tenants. `notice_attempts_max` and `notice_window_days`: pin which cadence revision governed this tenant, the same variant-distinguishability job `campaign_run_id` does. NOT a per-member schedule. `terminal_state`: the enum is what makes "no indefinite stall" decidable by a rule rather than by an operator's patience. NOT free-form reason text — operator prose is the natural place to name another tenancy, so any reason lives as an operator-authored note in the tenant-local audit entry and the record carries the enum alone. NOT an operator name. `closing_census`: four ints, each the AC-6 probe run scoped to this tenant, because an unscoped `public.memberships` count reads 0 whether or not rows survive (218b's F4, and its AC3 rule: "a global membership census is unservable under strict isolation"). NOT a cross-scope total, a sum across tenants, or a per-scope breakdown — the first aggregate over tenancies is the first correlator in the record. **HOW THE RECORD SET AVOIDS IMPLYING A JOIN (the tension the brief names, answered directly).** `contacts_planned`, `contacts_attempted`, `contacts_completed`, `contacts_suppressed`, `contacts_unresponsive` and `legacy_rows_retained` are all tenant-local AND unkeyed, and the tension is real: a record set that counts the same human twice across two tenants is a correlator, because two records each saying "one of your tenancies has exactly one member" let an operator test a hypothesis about that member. Three properties kill it. (1) NO KEY REPEATS ACROSS ROWS. The only value appearing in more than one record is `campaign_run_id`, a run label. `tenant_slug` names a tenancy, not a human, and appears in exactly one row. Aligning two records needs a shared value and there is none, so the set supports "tenant X cut on date D with N members" and cannot support "this human holds X and Y". (2) THE PERSON KEY IS ABSENT AT EVERY GRANULARITY — no per-member rows, no member ids, no emails, no anchor ids, no legacy `sub`s, no per-person outcome columns. Summing the integers across tenants counts tenancy-membership PAIRS with no person attached; a map is pairs WITH the person key, so what the record holds is cardinality without linkage. (3) THE RECORD IS WRITTEN ONCE, AT THE TERMINAL EVENT — no mid-window per-tenant progress number is persisted or logged anywhere, so the campaign cannot be differenced into per-member timelines across tenants. While a window is open the operator's live view is the tenant-local roster under ADR-025 section 8's own rule (dual-control, self-logged access) and the campaign persists nothing. **PRESERVED PROPERTY: section 8's "no persisted or logged cross-tenant correlator", and section 2's cross-tenant-linkage silence. OBSERVABLE VIOLATION SURFACE: the campaign log itself** — there is no product surface in this ruling, so the disqualifying-field test is applied to the record set directly: any reader who can see two cutover records (a support operator, a leaked internal document, a commit) must not be able to align them. A field that would permit that alignment is disqualifying regardless of what it is for | Recording the Plan step 1 prose as-is (rejected: "contact count" and "roster source" are ambiguous about granularity, and an implementer who reads "contact count" as per-member naturally writes per-member rows, which is the map); a per-member campaign record (rejected: it is the human-to-tenancies map verbatim, and it is what the 2026-10-04 tenant-by-tenant row exists to avoid); a central per-tenant campaign TABLE in the platform schema rather than an appended log (rejected: a table invites queries, and the first cross-tenant query written against it is the correlator, whereas an appended per-tenant record is structurally un-queryable as a join); storing the roster query text for reproducibility (rejected: the text names the shared table and the group-by that would build the map — reproducibility is served by the closed `roster_source` enum instead); free-form `notes` on the record (rejected: operator prose is exactly where a tenancy name gets written, and the record outlives the operator); a mid-window progress counter (rejected: a mid-window count plus a terminal count per tenant is a difference that reveals outstanding members, and a sequence of such differences over a common window is a differencing surface on pair counts); summing the census across tenants in one record field (rejected: it is the one field that would aggregate over tenancies) |
| 2026-10-06 | **PRODUCT — "campaign-complete" for a tenant with unresponsive members: 3 notices per member at T+0, T+7, T+14 within a 21-day window from that tenant's `cutover_opened_at`; the terminal state is `unresponsive`; the member's legacy row is RETAINED, never deleted, by this campaign. A member is complete when it holds ANY terminal state — `re-registered` or `unresponsive` — and the clock alone never completes one.** "No lockout by surprise" is satisfied because `unresponsive` is a state the operator sees and the human is told nothing false; "no indefinite stall" is satisfied because the tenant's terminal state is reached by a rule at window close, not by an operator's patience. The window bounds the CAMPAIGN's obligation to chase, never the human's eligibility to finish: a member who completes on day 30 counts as migrated and its legacy rows delete then, because ADR-025 section 4 makes registration succeed in every tenant the participant joins, so eligibility is open indefinitely by design | **WHY RETENTION, WHICH IS THE FAITHFUL ANSWER TO "deleted or retained".** 218a's P1 and P2 delete arms are gated on a per-tenancy servability confirmation, and 218b's procedure deletes only after the ceremony's triple serves a channel login (`TKT-218b-split-procedure-build.md:62-63`, and this ticket's Background consuming it). An unresponsive member has no confirmation, so the arm does not fire — retention is the disposition's own fail-safe declining to trigger, not a competing product decision I am entitled to make, and the campaign does not get to waive an interlock guarding an irreversible delete. The cost analysis then runs one way only: retention costs the human NOTHING, because they are already denied by S2 (this ticket's own premise), the anchor `public.users` row survives per ADR-025 section 6 as routing plus SMTP, and section 4's self-serve enrollment means they can enroll in that tenant unprompted at any later time. Deletion buys them no access and costs the tenant the fact that they were ever a member — for zero interlock satisfaction. Retention is the reversible choice, and reversibility is the entire thing the confirmation interlock exists to buy. **AGAINST SECTION 2 — stated where it actually lives, because the obvious argument is the wrong one.** Deleting versus retaining is NOT observable to the human through any product surface: either way they are refused at the channel-less door, and recovery is per-tenant and tenancy-silent (2026-10-04 row). So section 2 does not separate the two dispositions, and claiming otherwise would be a fabricated citation. What section 2 DOES bind is the shape of what the campaign says while the member sits in `unresponsive`, and there the retention branch is the one that has to hold two properties at once: the terminal notice must be tenancy-silent (no tenancy named, no count of tenancies, no "your access ends" phrasing, because a tenancy-naming sentence is a sentence whose truth differs per tenancy and a holder can use it to infer which tenancies the campaign is acting on), and the tenant-local outstanding list the operator sees must carry the tenant's OWN identity reference only — never the anchor id, never the email, never the legacy `sub`. That keeps section 6's named residual where ADR-025 put it, which is B1/operators with anchor access and not every tenant admin, and the list is deleted at the tenant's terminal state because it is a campaign artefact, not a product surface. **AGAINST THE OPERATIONAL HARM OF THE ALTERNATIVE (deletion):** it is irreversible, it has no servability proof behind it, it fires on a human who did not ask to be migrated, and it converts a bounded campaign obligation into an unappealable loss of a tenant's record of its own member. The harm is not the lockout — the lockout exists either way — it is the destruction of a membership record by a migration, with no confirmation, on the strength of three unanswered emails. **THE OPERATOR SEES:** one tenant-local outstanding list (no emails, no anchor ids, no legacy subs), and in the cutover record the pair `contacts_unresponsive` and `legacy_rows_retained` so a non-zero closing census is explainable rather than alarming. **THE CENSUS CONSEQUENCE, STATED AS A CONFLICT AND NOT PAPERED OVER:** AC-6's first probe is `select user_id, count(distinct tenant_id) from public.memberships group by user_id having count(distinct tenant_id) > 1;` returning 0 rows, and a retained multi-tenant unresponsive member's legacy C-side `public.memberships` rows make that probe return a row by construction. So a tenant with any such member closes as `complete_with_retained_legacy`, never as `complete`, and its `closing_census.multi_tenant_user_ids` is NON-ZERO and must be recorded as such. **AC-6 as written and this ruling cannot both be satisfied on a tenant that has a retained multi-tenant unresponsive member — flagged to the Supervisor as an AC-text conflict, not resolved by rewriting the box.** What product owns is the census's MEANING, and it is this: the closing census's zero is a zero over MIGRATED pairs plus a NAMED, COUNTED, PERMANENTLY-EXCEPTIONAL residue of retained legacy rows; the residue is acceptable only because it is bounded by construction (it is exactly the members the campaign failed to reach, it is never created for a member the campaign did reach, and it is not a set the campaign can grow by re-running) and only because it is inert — 000027 already erased those rows' `user_id` values and no channeled read consults them post-S2, which is why retention costs servability nothing. **PRESERVED PROPERTY: section 2's silence and section 6's operator-only anchor residual, plus 218a's confirmation-before-delete interlock. OBSERVABLE VIOLATION SURFACE: the terminal notice email and the tenant-admin outstanding list** — those are the two surfaces on which a section 2 breach would actually appear | Deleting the unresponsive member's legacy rows anyway (rejected: irreversible with no servability proof, waives the 218a interlock on the strength of three unanswered emails, destroys the tenant's record of its own member, and forecloses nothing for the human because self-serve enrollment stays open — this is the decision whose harm is invisible until it is irreversible); keeping the member pending indefinitely so the census reaches zero (rejected: that is the "indefinite stall" the Risk names, and it converts a data-protection residue into a permanently locked human to satisfy a probe); the campaign re-offering to unresponsive members forever with rising attempt counts (rejected: each attempt is another send through the TKT-099 seam carrying section 2 obligations, and past three the marginal yield is unevidenced — better to stop and let section 4's open self-serve door carry the remainder); a second, harsher cadence for non-responders (rejected: pressure on a human who has not consented to be migrated, plus a differentiated wording that leaks that this address is being chased, which is the section 2 class); deleting the member's legacy `opaque_records` verifier row but retaining the grant row (rejected: it splits the 218a disposition's arm across two halves on no principle, and AC-6's first probe reads `public.memberships`, not `opaque_records`, so it would forfeit the interlock without buying the census); recording the retained residue as a per-member list in the campaign log (rejected: that is the human-to-tenancies map, and the count is the whole of what the record needs) |
| 2026-10-06 | **PRODUCT — provider approval sequencing: a tenant whose own roster contains at least one provider-kind membership MUST NOT be cut while `EnrollmentDeps.StatusHook` is nil or is `ActiveMembershipHook`. The deferral unit is the TENANT, not the member and not the campaign: such a tenant's terminal state is `blocked_pending_tkt_103a`, its cutover record is written with all `contacts_*` counts zero and the census fields zero, and the published tenant order places provider-containing tenants LAST so a provider-heavy tenant never blocks the other tenants.** Provider-FREE tenants proceed normally, in order. TKT-103a merged and its hook proven is the unblock condition, asserted as a probe per tenant: `StatusHook` non-nil, not `ActiveMembershipHook`, and for that tenant's provider roles the hook returns `Active=false`, run tenant-scoped with no PII in the probe's output | **The rule is forced by measured code, not by preference.** `EnrollmentDeps.hook()` returns `ActiveMembershipHook{}` when `StatusHook` is nil (`apps/core/internal/authz/enrollment.go:950-953`), and `ActiveMembershipHook.InitialState` always answers active, which enrollment then records as `MembershipStatusActive = "active"` on every written membership (`enrollment.go:322`). So with TKT-103a unbuilt — and it is unbuilt: 0/5 ACs ticked, `StatusHook` is the seam "TKT-103 drives", and TKT-103a records that no `Industry`/`Vertical` vocabulary exists anywhere in `internal/` (`TKT-103a-policy-core.md:12,18,46`) — a re-registered provider's membership lands ACTIVE. TKT-103's governing rule is that the bookable flag is derived from approval and never self-asserted, and the booking path already refuses an unbookable target (`internal/booking/workflow.go:652`), which means an active membership IS bookable supply granted by a migration with no admin review. That is exactly the "interim bookability" the Risks forbid, and it would make AC-4's zero-self-asserted-supply bar unprovable in the opposite direction: supply self-asserted by a default hook rather than by the campaign. **WHY THE UNIT IS THE TENANT AND NOT THE MEMBER.** There is no representable non-active initial state today, so a single provider cannot be parked: a campaign-supplied hook answering non-active makes `Enroll` fail with `ErrEnrollmentPendingApproval` and write NOTHING (`enrollment.go:149-153`), so the only reachable outcomes for a provider are active (unsafe) or refuse (which locks a member out of a tenant they were already locked out of and gains nothing). There is no third answer, so per-member deferral is not expressible in today's code. The whole-tenant unit is also the only one the campaign can compute without the forbidden map: a roster read is tenant-local, but deciding that a specific CONSUMER is safe to cut would require asking whether that human is a provider in some other tenancy, which is the human-to-tenancies lookup section 8 forbids — so the only computable and only safe unit is the tenant. **WHY A DEFERRED TENANT IS CHEAP.** Nothing was contacted, so there is no half-migrated tenant; the humans in it are exactly where they were before the campaign (denied by S2, anchor retained, self-serve enrollment open per section 4), which is why TKT-103a landing late is a scheduling inconvenience and not an escalation, and why the order puts these tenants last rather than stopping the campaign. **IF A PROVIDER TENANT WAS EVER STARTED UNDER THE DEFAULT HOOK**, that is an incident and not a state: the remedy is TKT-103a's own demotion for that tenant, the campaign refuses to close until it has run, and the refusal is logged. Recorded here so the branch is met with a rule rather than improvised. **PRESERVED PROPERTY: not an unlinkability property directly — this ruling protects TKT-103's "never self-asserted bookable supply" and AC-4's zero-supply bar, and the unlinkability consequence is NEGATIVE and is the reason the unit is the tenant: a per-member exemption would have required the cross-tenant provider lookup, so the safe unit is also the only computable one.** The observable violation surface for the supply half is the booking path (`workflow.go:652` refusing a target the campaign created); the observable surface for the unlinkability half would be any roster read that answers "is this human a provider elsewhere" | Pausing the WHOLE campaign for a provider-heavy tenant (rejected: the Risk's phrasing "the campaign pauses for that tenant" is about the tenant, and a global pause means one unbuilt approval engine blocks every consumer-only tenancy's logins for as long as TKT-103a takes — that is the slowest-human coupling the first Risk names, in a new form); letting the provider's membership land active and reverting bookability later (rejected: bookable supply with no admin review existed in the marketplace in the interim, which is the harm TKT-103 exists to prevent, and "revert later" is unenforced against a booking that already happened); letting the provider re-register but marking only THAT member non-bookable by campaign fiat (rejected: not expressible — no non-active initial state exists, so this either self-asserts bookable or refuses the whole ceremony with nothing written); requiring TKT-103a before the campaign starts at all (rejected: TKT-103a is a different lane with its own ACs and gates; a sequencing dependency is not a licence to block work the campaign can complete, and TKT-103a's own ticket already records that 218c's close bar waits on it — so the dependency is honoured at the close and at the provider tenants, not by freezing consumer-only work); carrying the previously-approved provider's approval across the migration (rejected: already the decided 2026-10-04 rejection — approval attaches to the membership the migration replaces, and carrying it is a data move by another name) |
| 2026-10-06 | **PRODUCT — notice cadence: at most ONE notice per anchor per campaign window, enforced by a single unnamed TTL bit in the EPHEMERAL store class (Valkey or memory, never a durable table, never a log), TTL equal to the window plus its grace and destroyed at close; the bit carries NO tenant id, NO count and NO per-tenant breakdown. Within a tenant's window a member's own cadence is T+0, T+7, T+14 (3 attempts max) and the window closes at T+21.** The cadence is ruled in terms of the completion rule above, not in wall-clock terms alone: a member's cadence is COMPLETE the moment it holds a terminal state — `re-registered`, `unresponsive`, or `suppressed_by_prior_notice` — and reaching day 21 completes the window, never a member that is still `pending`. | **The per-anchor suppression is the load-bearing part, because without it the decided contact path is itself a section 2 violation.** Contact is tenant-local roster plus anchor email (2026-10-04 row), so the same human cut in two tenancies receives two notices, each tenancy-silent by the same row's decision. Two tenancy-silent notices at one address tell that human they hold more than one tenancy — and section 2 says the HUMAN cannot observe linkage between their tenancies, so a human is in scope for the property, not merely bystanders. The campaign would therefore be the oracle. It cannot be fixed by deduping inside one tenant, because the campaign cannot know which addresses recur across tenants without the human-to-tenancies map section 8 forbids; the only tenant-blind key it already holds is the anchor row itself, which ADR-025 section 6 exists for (routing plus SMTP) and which is global by construction. **WHY THE BIT IS NOT A CORRELATOR.** It answers "was this anchor contacted during window W" and nothing more: no tenancy, no count, no ordering, no per-tenant record. Multiplicity is destroyed at write time, so no quantity of reads recovers a tenancy set — that is what separates a suppressor from the map. It is not persisted and not logged: ADR-025 section 7 already blesses memory/Valkey with TTL as the ephemeral store class excluded from the anchor schema test, and section 8's ban is on PERSISTED or LOGGED correlators, which a TTL bit with no tenant attached is not. **THE COST, PAID DELIBERATELY AND NAMED.** A suppressed member gets no notice from the second tenancy, so their chance of a prompt re-registration there falls to whatever section 4's open self-serve door achieves unprompted. The campaign pays that for the property, because the alternative is a notice stream that discloses multiplicity to the very person the property protects — and the payment is bounded, not open-ended: suppression is recorded as `contacts_suppressed`, the member ends `unresponsive` at window close like any other non-completer, and their legacy rows are RETAINED per the completion ruling, so nothing is destroyed by the suppression either. **THE NUMBERS.** Three attempts is the smallest count that separates "never received" from "received and deferred": one attempt is indistinguishable from a bounce and two is indistinguishable from one attempt plus one bounce. Twenty-one days is the shortest window containing three weekly attempts plus a seven-day tail, chosen so the tail of locked-out humans is bounded in weeks — a quarter-long window is a quarter of the marketplace invisible. Not five attempts: each is another send through the TKT-099 seam carrying section 2 obligations with no evidence of marginal yield. Not ninety days: the Risk names "no indefinite stall" as the failure mode, and a quarterly chase is that failure with better manners. **NO ESCALATION AND NO DIFFERENTIATION:** the final notice uses the same tenancy-silent shape as the first, never a "last chance" or deadline phrasing, and there is no fourth attempt at any interval. **PRESERVED PROPERTY: section 2 — the holder's own observability of cross-tenant linkage, which the tenant-silent-notice decision alone does NOT protect, since silencing each message does not stop the message COUNT from disclosing multiplicity.** OBSERVABLE VIOLATION SURFACE: the recipient's own mailbox — two notices at one address inside one window is where a human observes the linkage, and no product surface is needed for the breach | Nudging each tenancy independently with no suppression (rejected: directly violates section 2 by making the campaign the multiplicity oracle, and no amount of generic wording repairs it — the count is the disclosure); suppressing by email address rather than by anchor row (rejected: it would make plaintext email the campaign's dedup key and would reintroduce the plaintext contact as a stored correlator; the anchor row is the same key already held as routing plus SMTP per section 6, in blind-index form); storing the suppression state durably so a restarted campaign honours it (rejected: a durable suppression table is a persisted per-human campaign history, and per section 7 the ephemeral TTL store is the sanctioned class for exactly this); suppressing globally forever, so a human is contacted at most once in their life (rejected: it is the right property with the wrong scope — a per-campaign-window bit is enough to protect the property, and a lifetime bit would silently make every later migration unable to reach anyone); escalating attempts for non-responders (rejected: pressure on a human who never consented to be migrated, plus differentiated wording that leaks that this address is being chased); four-plus attempts inside the same 21-day window (rejected: more emails through the TKT-099 seam for no evidenced gain, and the window is already the shape that bounds the stall) |
| 2026-10-06 | **(Supervisor, CONFLICT ADJUDICATION — product's `unresponsive` retention is SUPERSEDED ON THE ROW-DISPOSITION HALF ONLY; AC-6 stands verbatim and the legacy cross-tenant rows are DELETED at window close even for an unresponsive member.)** Product's 2026-10-06 completion ruling retains the member's legacy row and reported a direct conflict with AC-6, which is correct on both sides: AC-6's probe `select user_id, count(distinct tenant_id) from public.memberships group by user_id having count(distinct tenant_id) > 1` cannot return 0 while a multi-tenant member's legacy C-side grant rows are retained. Neither row is rewritten; this row adjudicates between them. **The census wins, on the parent's own bar.** TKT-218's Goal (`:15`) is explicit that "the S0 inventory populations read zero shared rows and no shared row survives as a cross-tenant correlator" — AC-6 is that sentence as a probe, not an over-specified bar to be relaxed to fit a disposition. ADR-025 §8 forbids a persisted correlator, and a `public.memberships` row whose `user_id` spans two tenant_ids IS a correlator by value, regardless of who can read it; retention preserves exactly the object the migration exists to destroy. Retention was also never a 218a disposition — 218a's P1 deletes legacy C-side grant rows post-confirmation — so product's instinct was a safety addition, not an inherited rule. | **PRODUCT'S OWN ANALYSIS ANSWERS THE RETENTION CASE AGAINST RETENTION, which is why this is an adjudication and not an override.** The ruling establishes that retention buys no operability: the human is ALREADY denied by S2's channel-less deny (TKT-141:108), the anchor survives per §6, and §4's self-serve enrollment (TKT-141:45-47) is their path back unprompted. So retention preserves no access, no evidence a tenant can act on, and no recovery path — it preserves only the correlator, which is the one thing §8 forbids and AC-6 measures. **THE COST IS REAL AND IS PRODUCT'S TO OWN, NOT A REASON TO KEEP THE ROW:** deleting makes the lockout permanent for a member who never re-registers, leaving self-serve enrollment as the only route back. That cost is already priced by the cadence ruling (3 notices at T+0/T+7/T+14 across a 21-day window) and is an operational fact about the window, not a licence to persist a cross-tenant identifier. **PRODUCT'S OTHER THREE RULINGS ARE UNAFFECTED** — the sixteen-field cutover record, the provider-approval deferral keyed on the tenant, and the notice cadence all stand; this row touches only what happens to a retained legacy row at window close | Rewording AC-6 to admit a named residue (rejected: AC-6 mirrors the parent's Goal sentence, and relaxing a probe so a disposition can pass is inverting the relationship between the bar and the work); keeping retention and closing AC-6 as an understood exception (rejected: an exception with no recorded owner and no expiry is how a correlator outlives the migration that was cut to remove it); escalating to the user before dispatching (rejected as a stall on a question the ADR and the parent's own Goal already answer — but the lockout-permanence cost is surfaced in the final report rather than decided silently here) |
| 2026-10-06 | **(backend-auth, implementer) The suppression bit is CAMPAIGN-scoped, destroyed at the campaign's close — NOT per-tenancy-window.** The cadence ruling's "at most ONE notice per anchor per campaign window" and its "Within a tenant's window a member's own cadence is T+0/T+7/T+14" are two different scopes, and reading the bit's scope as the tenancy's window inverts the property. The bit is consulted once per member per tenancy at that tenancy's FIRST attempt (so a member's own three notices are never self-suppressed — they are one tenancy's cadence and disclose nothing), and it is released only when the whole campaign closes | The decisive evidence is the ruling's OWN cost analysis, which says a suppressed member "gets no notice from the second tenancy" and that "the member ends `unresponsive` at window close like any other non-completer". Both halves only hold if the bit outlives the first tenancy's window. A tenancy-scoped bit released at each close would hand the second tenancy a fresh claim and produce exactly the disclosure the ruling exists to prevent | Releasing the bit at each tenancy's close (implemented first, mutation-checked as M1b, and reverted: it turns `S5CampaignUnlinkability` red with 6 notices at one anchor instead of 3); a lifetime bit (rejected in the ruling itself — it would silently make every later migration unable to reach anyone, and `suppressionRelease` at the campaign's close plus a 7-day grace tail is the scoped compromise); consulting the bit on every attempt (rejected: it would suppress a member's own T+7 and T+14, leaving the cadence at one send and the ruling's three-attempt budget unspent) |
| 2026-10-06 | **(backend-auth) The window-close arm is CAMPAIGN-OWNED, plan-named, scope-pinned and audit-first — and it is recorded as a finding for TKT-218b rather than smuggled through the procedure's P3 arm.** The 2026-10-06 adjudication requires an unresponsive member's legacy cross-tenant rows to be deleted at window close. `s5split` has no arm for it: `PersonSplit` requires one fresh ceremony per tenancy (running one would mint an identity the human never consented to), and `SeedDoubleUserIDs` deletes the rows mechanically but under the action name `s5.split.seed_double_deleted`, which would put a false fact about a PERSON into a signed tenant-local audit log | The arm obeys every structural boundary `s5split` obeys and differs only in which package holds the statement: plan-named anchors, plan-named scopes, one `SET LOCAL` per scope under strict RLS with no bypass, a tenant-local audit entry under its own accurate action name (`s5.campaign.unconfirmed_legacy_deleted`) emitted and committed BEFORE any delete (emit-first, so a crash between the two converges on re-run instead of leaving rows gone with no entry), no LIKE sweep, no discovery read. A false label in signed evidence is worse than a scoped statement in another package, and the alternative — inlining the arm into a closed lane — is what the 2026-10-04 row forbids | Inlining the arm into `s5split` (rejected: re-opening a closed lane's slice, and the rehearsed artifact must stay the rehearsed one); routing unresponsive members through `SeedDoubleUserIDs` (rejected: `s5.split.seed_double_deleted` means "synthetic seed double, deleted outright" — writing it about a human who declined to re-register makes the tenancy's own audit log lie about what the migration did to them); retaining the rows and closing AC-6 as an understood exception (rejected: already adjudicated the other way on 2026-10-06) |
| 2026-10-06 | **(backend-auth) A PROVIDER-KIND member's legacy grants are RETAINED unconditionally — the window-close arm excludes them — and the tenancy then closes `complete_with_retained_legacy`.** Found while implementing AC-4's third arm: `s5split.runPersonSplit` hardcodes `Audience: authz.AudienceConsumer`, so this lane cannot create a provider identity AT ALL, and the invite/approval door that would belongs to TKT-103a | The window-close arm destroys a tenancy's record of its own member. That is defensible for a CONSUMER because the campaign created a servable replacement triple in that tenancy and the human has ADR-025 §4's open self-serve door. Neither holds for a provider here: there is no replacement identity this lane can build, so deleting would strand a person in a tenancy they were already locked out of, with no record of the relationship anywhere — strictly worse than the lockout the migration exists to end. Retention is the reversible choice, and reversibility is the entire thing the confirmation interlock buys | Deleting provider grants anyway (rejected: destroys the only record, creates nothing, and forecloses nothing for the human — the lockout is identical either way); blocking the whole provider tenancy permanently (rejected: over-corrects — the deferral is about bookable supply, and once TKT-103a lands the tenancy may be cut, contacted and recorded, only with its provider grants intact); inventing a campaign-side provider ceremony (rejected: a second enrollment path is a second authority for identity creation, the dual-authority class ADR-025:111 bans) |
| 2026-10-06 | **(backend-auth) The notice carries no link and names no tenancy: "There is an action waiting for your account. Sign in as you normally would to continue."** The cadence ruling requires a tenancy-silent terminal notice — "no tenancy named, no count of tenancies, no 'your access ends' phrasing" — and a per-tenant link would be a tenancy name in a different encoding | A tenancy-naming sentence is a sentence whose truth differs per tenancy, so a holder can use it to infer which tenancies the campaign is acting on; the disclosure the campaign must not be. The cost is real and is NOT hidden: a tenancy-silent notice is not actionable without the recipient already knowing where their door is, so the campaign leans on §4's open self-serve door. That is the price of the property, and the ticket's own cost analysis already accepts a version of it | A link carrying the tenancy's slug (rejected: a slug in a URL is a tenancy name, and the holder receives one link per tenancy — the disclosure with extra steps); naming the tenancy in the body (rejected: same, and the ruling forbids it outright); a generic link to a platform-wide account page (rejected: that page would have to list tenancies to be useful, which is the enumeration oracle ADR-025 §2 bans) |
| 2026-10-06 | **(backend-auth) The census reader reads its pinned scope back and REFUSES if it does not match the tenancy under test.** Found by mutation M7, which did NOT kill: removing the census's `SET LOCAL` left the whole package green | This is F4/F5 reproduced inside the package written to prevent it, and the cause is measurable. On the campaign's operator handle the `opaque_records` probes carry 000011's operator bypass, so a scope change is invisible to them; and `multi_tenant_user_ids` over `public.memberships` is structurally zero under ANY scope because isolation hides every other tenancy. The pin therefore had no observable consequence and no test could see it. Reading `current_setting('app.current_tenant')` back is the only place the pin is testable, and refusing turns it into a gate | Trusting the pin and documenting the vacuity (rejected: a pin nothing can observe is a comment, and the parent records F6 precisely because "run exit 0 is not authoritative"); opening a second non-b1 handle for the census so the opaque probes become observably scoped (rejected: it would make the census read a DIFFERENT world than the writes it is auditing — the census must observe what the campaign's own handle observes); dropping the membership census field (rejected: the format rules it, and dropping it here is not this lane's call) |
| 2026-10-06 | **(backend-auth) AC-2's static leg exempts the four census probes by EXACT literal match, and the test feeds its own scanner a synthetic offender to prove the scanner can reject.** AC-2's bar is "a real gate over roster reads staying tenant-local, not a comment" | An exact-match exemption is the only kind that stays true: a MODIFIED census probe stops matching and goes straight back under the scan, which the self-test demonstrates with a probe differing by one character. Without the self-test the static leg could pass over an empty finding set and nobody would know | A shape-based exemption for "queries inside a scoped reader" (rejected: it would re-admit exactly the cross-tenant aggregate the gate exists to refuse, because the shape and the scope live in different places); no exemption and a narrower shape list (rejected: the ruled format requires those probes verbatim); a runtime-only gate with no static leg (rejected: a runtime gate only covers the paths the tests happen to exercise, and this lane adds SQL routinely) |
| 2026-10-06 | **(backend-auth) The named inventory is cross-checked against the tenancy's own scoped roster and the cut REFUSES on any disagreement in EITHER direction** — a named anchor the tenancy does not hold, an omitted anchor it does, or a stale role | Naming a stranger would contact someone through a tenancy they were never a member of, which is a tenancy disclosure delivered to the wrong person; omitting a member would close the tenancy `complete` with a person uncounted, which is the half-migration the whole tenant-by-tenant order exists to prevent. Both are silent if unchecked, and both are cheaper to catch before the window opens than after | Trusting the operator's inventory (rejected: the roster is the tenancy's own truth and is one scoped read — the cheapest possible check against the two most damaging bookkeeping errors); refusing only the "named but absent" direction (rejected: the omission is the more likely operator error and the worse outcome); discovering the population instead of naming it (rejected: a discovery read across the shared table IS the correlator TKT-218b ruled is the thing this migration exists to destroy) |
| 2026-10-06 | **(backend-auth) `s5split` and `s5campaign` must be run SERIALIZED (`go test -p 1`) when both suites execute on the shared 15432 venue.** `s5split`'s `TestS5SplitPreflight` snapshots `SELECT count(*) FROM public.opaque_records` and `public.users` VENUE-WIDE to prove a refused run touched zero rows, so a concurrently-seeding suite changes those totals mid-test and turns a correct proof red | Measured, not theorised: `go test ./internal/s5campaign/ ./internal/s5split/` in one command fails `TestS5SplitPreflight` with `refused run touched rows: before=map[memberships:1 opaque:8 users:7] after=map[memberships:1 opaque:7 users:7]`, and the same command under `-p 1` passes both. `go test` runs package binaries concurrently by default | Serialising inside either suite with an advisory lock (rejected: it only helps if BOTH sides take it, and `s5split` is a closed lane); narrowing the snapshot to the fixture's own keys (rejected: that is the right fix, but it belongs to the closed lane and rewriting its rehearsal here is exactly the inline-patch the 2026-10-04 row bans — recorded as a finding instead). The ticket's own AC-2/AC-3 bars are unaffected: `-run` matches no `s5split` test, so that binary runs nothing |
| 2026-10-06 | **(Supervisor, DRI — AC-6 AND AC-7 ARE BOTH REWORDED; NEITHER IS TICKABLE AS WRITTEN. backend-testing measured the vacuity, so this is a bar correction, not a scope change.)** **(a) AC-6's first probe is structurally incapable of failing.** `select user_id, count(distinct tenant_id) from public.memberships group by user_id having count(distinct tenant_id) > 1` returned **0 rows with a KNOWN multi-tenant `user_id` seeded** (`…0ac6ff` holding grants in `…0ac601` and `…0ac602`), in every session state the venue offers: `app.current_tenant`=A / =B / =chain-zero-uuid, and the operator handle `is_b1_admin=true`+tenant=A. In the two unscoped states it does not return 0 — it ERRORS (`unrecognized configuration parameter "app.current_tenant"`, and `invalid input syntax for type uuid: ""`). Cause is 000011: `memberships` carries `USING (tenant_id = current_setting('app.current_tenant')::uuid)` with `rolforcerowsecurity=t` and **no `is_b1_admin` bypass** (contrast `opaque_records`, which has one), so `HAVING count(distinct tenant_id) > 1` is unsatisfiable under isolation; only `BYPASSRLS`/superuser could see rows, and the venue posture assertion forbids both. **Worse, the vacuity is PINNED as an invariant** — `campaign_cutover_test.go:519-521` asserts `MultiTenantUserIDs == 0` on every record, so the suite currently enforces the meaningless read. **(b) The deferred tenancy's zeros are `not measured` wearing the same zero as `measured zero`.** The provider tenancy `s5camp-prov` defers at `run.go`'s `if blocked` BEFORE `Census.Census` is called, so its four zeros are unmeasured — and would have read zero anyway. This is the population AC-6 calls zero. **(c) AC-7's bar is unsatisfiable as written.** Unarmed `go test ./...` fails 4 packages including `internal/s5campaign` (which was omitted from the known-red list), and armed WITHOUT `-p 1` the documented race reds both suites — so the named command cannot pass in either state. | **WHY THIS IS A BAR CORRECTION AND NOT A RELAXATION.** A census that reads zero because isolation makes its `HAVING` unsatisfiable is not a weaker bar — it is a bar measuring nothing, and this repo's F4/F5/F6 lineage is exactly that failure shipped as green. backend-testing ran the positive control the ticket never ran: the harness's per-scope union returns **2** for the same seeded user (scope A sees `…0ac601`, scope B sees `…0ac602`), proving a genuine cross-tenant read exists and is simply not what AC-6 names. **THE REPLACEMENT IS THE UNION THE HARNESS ALREADY COMPUTES AND THE RECORD DOES NOT CARRY:** per anchor, `DISTINCT tenant_id` read under EACH tenancy's own `SET LOCAL` and unioned OUTSIDE SQL (union-in-SQL is still one scope), reported per population (`cut anchor: 0`; `deferred anchor: exactly 1`), with the record distinguishing `not_measured` from `measured_zero` on a deferred tenancy, plus a positive control proving the read can fail. **AC-7 becomes:** scoped `-p 1` suite green + `go vet` clean + the `internal/` aggregate at or above 60% — the bar names what this slice owns instead of a module-wide command that reaches 5432 through `internal/journey`'s unguarded DSN and races itself without `-p 1`. **PROCEDURE DEFECT, NOT PATCHED HERE:** `s5split` hardcodes `AudienceConsumer`, so a provider ceremony is inexpressible and a provider's legacy grants must be RETAINED — which is in direct tension with this ticket's adjudication above. Per the 2026-10-04 row, procedure defects route back to TKT-218b and are never patched inline; backend-auth recorded it (`:81`) and the tension is carried here unresolved for the closer and the user, NOT silently reconciled | Rewording AC-6's probe to something that can fail (rejected: that is what this row does); keeping AC-6 and recording the vacuity only in `## Audit` (rejected: an AC a later reader reads as verified while it measures nothing is precisely the defect class this repo documents as F4/F5); relaxing AC-6 to the two probes that DO work (shared `sub` and `vault:v1`) (rejected: those two are structurally near-zero too — `sub` is the PK — so dropping the one probe with real content makes the census weaker, not stronger); bumping AC-7 to a module-wide green (rejected: it cannot pass, and chasing it would mean editing `internal/journey`'s venue guard — another lane's slice, and unrelated to this ticket) |
| 2026-10-06 | **(backend-auth, fix round) The census reader's first field becomes a MEASUREMENT, not an int: `closing_census.multi_tenant_user_ids` is `MultiTenantCensus{measured, anchors_sampled, anchors_multi_tenancy, max_anchor_tenancies}`, and `CensusReader.Census` now takes a `CensusRequest{tenant, anchors, scopes}`.** The measurement is per ANCHOR: for each anchor the order names, `DISTINCT tenant_id` is sampled under EACH tenancy's own `SET LOCAL` and the samples are joined in Go. The old single-scope probe constant is DELETED, and `campaign_cutover_test.go`'s `MultiTenantUserIDs == 0` pin is REMOVED (it enforced the vacuity) | The DRI's measured defect is that the quoted probe is structurally incapable of failing, so the alternative to replacing the measurement was deleting the assertion and keeping a field that can only ever read 0 — which is F4/F5 with the comment removed. A field that can be non-zero is what makes a zero mean something: `max_anchor_tenancies` is 2 for a seeded two-tenancy anchor and 0 after removal, so a green campaign's zero is a fact about the campaign. The record stays at exactly SIXTEEN top-level fields (the census sub-struct is one of them); the JSON key `multi_tenant_user_ids` is kept so the ruled field name survives, and the change of type is recorded here and in the field's doc comment. `max_anchor_tenancies` takes the max over ALL sampled anchors, not only violators, because AC-6 reports per population and "deferred anchor: exactly 1" is the reading of a clean anchor | Keeping the probe and asserting 0 (rejected: that is the vacuity the DRI row forbids, and the pin is exactly what made it survive review); asserting the probe returns 0 as an anti-vacuity arm (rejected: it is a vacuous read asserted as a fact, and the reader's own depth reading beside it is the honest form); computing the union inside one SQL statement over switched scopes (rejected: a union inside a statement is still one scope — that IS the shape the vacuity took); dropping the field and keeping the number only in the test harness (rejected: then the record's census is three ints and the campaign's own evidence is not on the artefact the campaign writes) |
| 2026-10-06 | **(backend-auth, fix round) `not_measured` is a FLAG cross-checked against the terminal state, and a census that measures nothing is REFUSED rather than reported as zero.** `MultiTenantCensus.Measured=false` with zero sampled anchors is what a deferred tenancy's record carries; `finishRecord` refuses a deferred record that claims a measurement, refuses a cut record that claims none, refuses a measured census over no anchors, and binds `anchors_sampled` to `contacts_planned` | A sentinel int (`-1`) would be indistinguishable from a real reading at every reader that formats the field, and the record outlives the code that wrote it; a boolean alone cannot say WHICH population was measured, which is why `anchors_sampled` rides with it and is bound to the record's own denominator. The four identities are the fail-closed form of the DRI's "not measured rather than a measured zero": a reader that only saw numbers could not tell the two states apart, and a test asserting either state alone would pass on the other | A sentinel integer (rejected: see above — a magic number in signed evidence is a fact a later reader cannot check); running the census for a deferred tenancy anyway and recording the result (rejected: the tenancy's window never opened, so a census would assert the campaign measured a tenancy it never cut; the data being READABLE is exactly why this must be a policy and not an accident); leaving the distinction to prose in the ticket (rejected: the record is the artefact an operator reads) |
| 2026-10-06 | **(backend-auth, fix round) The census samples the order's WHOLE named scope list — its tenancies plus its machine scopes — not only the tenancy being cut, and the census reader REFUSES a sample whose rows carry a tenant_id other than the scope it was read under.** | A cross-tenant property cannot be observed from inside the tenancy under test: sampling only the cut's own scope is the exact blind spot the DRI measured, and a member who also holds a grant in a tenancy the campaign has not reached yet is precisely the state the census must be able to see. The scopes come from the published order, never from discovery, so this stays on the named side of TKT-218b's "a discovery read IS the correlator". The `tenant_id == scope` assertion is what turns 000011's isolation from an assumption into a check: if the policy on `public.memberships` ever gained a bypass, the census refuses instead of unioning a foreign tenancy into a tenancy's record | Sampling only the record's own scope (rejected: it is the vacuous read this round exists to delete); discovering the tenancy set from `public.memberships` (rejected: forbidden by the same row, and it would make the census the map); trusting isolation without asserting it (rejected: M7 already showed a pin nothing can observe is a comment — the assertion is the observation); refusing the census when a foreign tenant_id appears without saying which anchor (rejected: the anchor id is needed to make the refusal actionable and it stays in the error, never in the record) |
| 2026-10-06 | **(backend-auth, fix round) The three remaining census probes are scoped BY TENANCY in SQL, and this lane's venue-wide assertions are keyed to the fixture's own keys — because 000011's `is_b1_admin` bypass made "scoped" a fiction on `public.opaque_records`.** `shared_subs`, `vault_v1_rows` and `tenant_bound_user_ids` now carry `tenant_id = ?`; the AC-6 test still pastes and reports the verbatim venue-wide probes but asserts the fixture-keyed forms | The record format says "all four census ints run SCOPED to this one tenant", and on this venue the `SET LOCAL` scope had no effect on that table at all: the numbers on a cut tenancy's record were venue-wide totals wearing a scope, which makes a foreign lane's fixture rows part of this campaign's evidence and makes the field mean something other than what the format says. Keying the test's own vault and P5 probes follows the same reasoning and the fixture's existing residue discipline | Relying on `SET LOCAL` alone (rejected: measured — the bypass makes it a no-op for this table); keeping the record's probes venue-wide (rejected: a cut record carrying another tenancy's rows is a tenancy disclosure in a different encoding); dropping the tenant filter because `sub` is the primary key anyway (rejected: two of the three probes are not about `sub` at all, and the third still has to say whose rows it counted) |
| 2026-10-06 | **(backend-auth, fix round) `-p 1` is STILL REQUIRED for the pair, the race is BIDIRECTIONAL as backend-testing measured, and BOTH halves are `s5split`-side venue-wide reads — so the reachable half of the fix is this lane's own assertions, which are now keyed.** Measured on the sanctioned venue: three unarmed runs of `go test ./internal/s5campaign/ ./internal/s5split/ -count=1` produced red 3/3; direction A (`s5split` red on its venue-wide `opaque_records`/`users` snapshot against this lane's fixture rows) 3/3; direction B (`s5campaign` red inside `s5split.Preflight`'s venue-wide P5 erasure-hold assertion, tripped by `s5split`'s OWN pre-erasure probe row inside our machine phase) 1/3, with the exact message `s5split: preflight refused: 1 tenant-bound opaque_records rows still carry user_id (demotion erasure does not hold)` | Both directions are reads that `s5split` performs VENUE-WIDE on purpose — its snapshot exists to prove a refused run touched zero rows, and its P5 assertion exists to prove 000027's erasure holds estate-wide — and both rows and both assertions belong to a CLOSED lane. Per the 2026-10-04 row a procedure defect routes back to TKT-218b and is never patched inline, so full order-independence is unreachable from here and pretending otherwise would be a false claim. What IS reachable was done: this lane's own venue-wide assertions no longer exist, so a foreign lane's vault row or pre-erasure row cannot turn a `s5campaign` assertion red | A PostgreSQL advisory lock in `s5campaign` (rejected: it only serialises if BOTH sides take it, and `s5split` takes none — the same reasoning as the 2026-10-06 row that first measured `-p 1`); narrowing `s5split`'s snapshot (rejected: the closed lane's rehearsal, and the fix belongs in TKT-218b); making `s5campaign` skip its fixtures when it detects a concurrent suite (rejected: a lane that runs nothing to avoid a race asserts nothing); re-timing the seed to miss the snapshot window (rejected: unmeasurable timing as a correctness argument) |


## Acceptance criteria

- [x] Tenant order published with cutover records, one tenant fully cut before the next starts — pass bar: campaign log in `## Verification` shows per-tenant contact count, cutover timestamp, and closing census with no interleaved tenant executions.
- [x] No human-to-tenancies map built by campaign tooling — pass bar: code gate or negative test (`go test` in `apps/core`, `-run S5CampaignNoCrossTenantMap`, `-count=1`) exit 0 proving roster reads stay tenant-local.
- [x] Every campaign notice keeps unlinkability — pass bar: behavioral negatives (`go test` in `apps/core`, `-run S5CampaignUnlinkability`, `-count=1`) exit 0 exercising notice, error, and recovery flows with no tenancy disclosure.
- [x] Re-registered providers land in approval states with zero self-asserted bookable supply — pass bar: TKT-103 state query over re-registered providers shows none bookable without a recorded tenant-admin approval.
- [x] No human from the split set remains denied by the legacy shape — pass bar: each cutover record carries a channel-login servability confirmation for every re-registered tenancy.
- [x] Closing census reads zero shared rows **on a read that is capable of returning non-zero** — per anchor, `DISTINCT tenant_id` sampled under EACH tenancy's own `SET LOCAL` and unioned OUTSIDE SQL (a union computed inside SQL is still one scope), reported per population (`cut anchor: 0`, `deferred anchor: exactly 1`), with a deferred tenancy's result recorded as `not_measured` rather than as a measured zero. **Pass bar:** the AC-6 vacuity row dated 2026-10-06 names the measured basis — the old probe `select user_id, count(distinct tenant_id) from public.memberships group by user_id having count(distinct tenant_id) > 1` returns **0 rows with a known multi-tenant user seeded**, because 000011 isolates `memberships` with `USING (tenant_id = current_setting('app.current_tenant')::uuid)` and no `is_b1_admin` bypass, making its `HAVING` unsatisfiable. The bar therefore requires: (1) the per-anchor union above reads **0** for every `cut` anchor and **exactly the deferred count** for `deferred` anchors, with `not_measured` set on every deferred record; (2) the two remaining probes still hold — `select sub, count(*) from public.opaque_records group by sub having count(*) > 1` returns 0 rows and `select count(*) from public.opaque_records where sub like 'vault:v1:%'` returns 0; (3) **a positive control proving the union read CAN fail** — seed one anchor holding grants in two tenancies, show the union reports 2, remove it, show 0; (4) `campaign_cutover_test.go:519-521`'s assertion that `MultiTenantUserIDs == 0` on every record is REMOVED, because it currently pins the vacuous read as an invariant. All four outputs pasted in `## Verification`.
- [ ] Gates green **on what this slice owns**, coverage recorded — pass bar: `go test -p 1 ./internal/s5campaign/ ./internal/s5split/ -count=1` exits 0 with its matched test count pasted, `go vet ./...` exits 0 with no output, and the `internal/` aggregate reported by `go test ./... -coverprofile=coverage.out -count=1` + `go tool cover -func=coverage.out` is at or above 60%, with `internal/s5campaign` and `internal/s5split` named individually and every package below 60% listed. **Why the bar moved (AC-6 DRI row, 2026-10-06):** the previous bar was a bare `go test ./...` exit 0, which is UNSATISFIABLE in both states — unarmed it fails 4 packages including `internal/s5campaign`; armed it races itself without `-p 1` (`s5split`'s venue-wide snapshot against a seeding suite) and reds both suites, bidirectionally. The module-wide run also reaches the DURABLE 5432 cluster through `internal/journey`'s hardcoded DSN with no skip guard, leaving a `test-integ-%` tenant row per run — a venue side effect no ticket in this lane should be buying. The coverage AGGREGATE is still measured module-wide, because that is what the 60% floor is defined against; only the green/red claim is narrowed to the slice.
- [ ] Doc-integrity gate green as the final gate — pass bar: `node scripts/gate-doc-integrity.mjs` exit 0 with zero REGRESSION findings on this ticket, pasted in `## Audit`.

## Verification

Executed 2026-10-06 by `backend-auth` (implementer). Venue: the sanctioned
chain-managed scratch Postgres `csprngtest` @ **15432** only
(`postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`),
role `csprngtest_app`, database `csprngtest`, Tilt resource `pgtest`, armed with
`CSPRNG_RLS_TEST_DATABASE_URL` + `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1`.
**No database was created or dropped; `csprng_s5scratch` on 5432 was not touched.**
The DSN's port is asserted in the harness, so a 5432 or dev target refuses before
anything runs (`venue_test.go:venueDSN`).

### Venue posture, before and after

```
BEFORE: rolsuper=false rolbypassrls=false   (asserted in every test, before use)
        venue chain verified: 31 migration(s) applied, 000027 ledger row present
AFTER:  posture rolsuper=false rolbypassrls=false
        ledger 000027 rows=1
        total migrations=31
        memberships policy qual=(tenant_id = (current_setting('app.current_tenant'::text))::uuid)
```

`inet_server_port()` reports 5432 on this venue because 15432 is a host-side
port-forward; the port disambiguated is the one in the DSN, never that value.

### Residue left behind — zero fixture rows, chain applied

```
opaque_records total=0        fixture opaque rows=0
users total=0                 fixture anchor rows=0
tenants total=0               fixture tenant schemas=0
```

The chain-built schema REMAINS by design: the venue role has no `CREATEDB`, and
dropping `csprngtest` would harm parallel lanes. Disposability rests on the
pod-scoped `emptyDir`.

### Gates owned by this slice (dev role)

```
$ gofmt -l internal/s5campaign/ internal/s5split/     # (no output)
$ go build ./...                                        # exit 0
$ go vet ./...                                          # exit 0, no output
```

```
$ go test -p 1 ./internal/s5campaign/ ./internal/s5split/ -count=1
ok  	github.com/csprng/core/internal/s5campaign	14.078s
ok  	github.com/csprng/core/internal/s5split	3.340s
31 matched PASS lines (top-level + subtests) across the two packages.
```

`-p 1` is REQUIRED when both suites run in one command. `s5split`'s
`TestS5SplitPreflight` snapshots venue-wide `SELECT count(*) FROM
public.opaque_records` and `public.users` to prove a refused run touched zero
rows, so a concurrently-seeding suite changes those totals mid-test and the
snapshot comparison goes red. The two AC-2/AC-3 bars below are unaffected —
`-run` matches no `s5split` test, so that binary runs nothing.

### AC-1 — tenant order, cutover records, no interleaving

Bar: the campaign log shows per-tenant contact count, cutover timestamp and
closing census, one tenancy fully cut before the next.

```
$ go test ./internal/s5campaign/ -run TestS5CampaignCutover -count=1 -v
=== RUN   TestS5CampaignCutover
    record s5camp-alpha  source=tenant_memberships_scoped  provider=false planned=2 attempted=3 completed=1 suppressed=0 unresponsive=1 retained=0 attempts_max=3 window_days=21 state=complete                 census={MultiTenantUserIDs:0 SharedSubs:0 VaultV1Rows:0 TenantBoundUserIDs:0}
    record s5camp-beta   source=tenant_memberships_scoped  provider=false planned=3 attempted=3 completed=1 suppressed=1 unresponsive=2 retained=0 attempts_max=3 window_days=21 state=complete                 census={MultiTenantUserIDs:0 SharedSubs:0 VaultV1Rows:0 TenantBoundUserIDs:0}
    record s5camp-prov   source=tenant_memberships_scoped  provider=true  planned=0 attempted=0 completed=0 suppressed=0 unresponsive=0 retained=0 attempts_max=3 window_days=21 state=blocked_pending_tkt_103a census={MultiTenantUserIDs:0 SharedSubs:0 VaultV1Rows:0 TenantBoundUserIDs:0}
--- PASS: TestS5CampaignCutover (1.15s)
```

Three records, one per tenancy, each written exactly once at its terminal event,
in the published order (alpha → beta → prov, prov last because it names a
provider). Each `cutover_opened_at` is the pinned window-open instant
`2026-10-06T09:00:00Z` and each `cutover_closed_at` is open + 21 days, asserted
RFC 3339 UTC and asserted to advance. The record carries **sixteen** fields, no
seventeenth, and the two unexported in-memory counters (`membersContacted`,
`membersAlreadyDone`) are untagged and absent from every serialization — asserted
by the AC-2 leg-4 scan below, which serialises each record and looks for a person
key.

### AC-2 — no human-to-tenancies map

Bar, verbatim from the ticket:

```
$ go test ./internal/... -run S5CampaignNoCrossTenantMap -count=1
ok  	github.com/csprng/core/internal/s5campaign	1.041s
ok  	github.com/csprng/core/internal/s5split	0.006s [no tests to run]
(matched top-level PASS count: 1 — the -run pattern is not matching nothing)
```

Four legs, each independently failable:

```
    leg 1 behavioural: alpha read 3 member(s), beta 4, prov 1; the two-tenant anchor a6a6a6a6-…-000000000016 appears in alpha and beta and nowhere carries both tenancies in one read
    leg 2 structural: 8 non-test source file(s) scanned; every SQL literal lives in queries.go and none aggregates across tenancies or reads a plaintext anchor contact
    leg 3 scanner self-test: rejected 6 finding(s) in a synthetic source, including a TAMPERED census probe that differs from the exempt literal by a single character and is therefore caught again — the exemption is exact-match, not a shape
    leg 4 record: 3 record(s) scanned; no anchor id, email, legacy sub or foreign tenancy slug appears in any of them, and every value is unique across rows except the run label
```

Leg 1 is anti-vacuous by construction: the fixture's multi-tenant anchor really
holds grants in two tenancies (asserted), and all three scoped reads are
non-empty (asserted), so "the read never showed both" is a fact about the read
and not about an empty fixture.

### AC-3 — every campaign notice keeps unlinkability

Bar, verbatim from the ticket:

```
$ go test ./internal/... -run S5CampaignUnlinkability -count=1
ok  	github.com/csprng/core/internal/s5campaign	1.036s
(matched top-level PASS count: 1)
```

```
    surface 1 notice content: 6 notice(s) scanned against a 9-term tenancy corpus; none names a tenancy, a link or a differentiated phrase
    surface 2 multiplicity: 6 notice(s) delivered, all at one anchor from a single tenancy's window; the second tenancy recorded contacts_suppressed=1 and emitted nothing
    surface 2b the bit: 5 claims at one anchor left 1 bit (two anchors, 2 bits); each value is a bare deadline = window + 7-day grace; released at the campaign's close, after which a fresh claim is allowed
    surface 3 error flows: the ceremony denial, the cross-tenant identity miss and 3 campaign refusals all disclose no tenancy beyond the one being operated on, no address and no tenancy count
    surface 4 recovery: the window closed with 2 unresponsive members in s5camp-beta, recorded as the enum "complete" with no prose and no message beyond the tenancy's own cadence
```

### AC-4 — re-registered providers land in approval states, zero self-asserted bookable supply

```
$ go test ./internal/s5campaign/ -run 'S5CampaignProviderApproval|S5CampaignProcedureCannotSelfAssert' -count=1 -v
    nil seam (TKT-103a unbuilt)      -> wired=false (a nil StatusHook resolves to ActiveMembershipHook, which writes active — bookable supply with no review)
    the default hook itself          -> wired=false (the default hook's InitialState always answers active)
    a hook that answers active       -> wired=false (a self-asserting hook is exactly the interim bookability the ticket's Risks forbid)
    a hook that answers non-active   -> wired=true  (TKT-103a merged and proven: the tenancy may be cut)
    a hook that errors               -> wired=false (a probe that cannot answer must fail closed — an approval engine that errors must never read as safe to cut)
    deferred under the default hook: provider tenancy closed as "blocked_pending_tkt_103a" with 0 contacts and 0 membership rows written
    deferred under a self-asserting hook: provider tenancy closed as "blocked_pending_tkt_103a" with 0 contacts and 0 membership rows written
    cut with retained provider legacy under a non-active hook: provider tenancy closed as "complete_with_retained_legacy" …
    AC-4 structural: the procedure drives the ceremony with AudienceConsumer, and 8 campaign source file(s) build PersonSplits without a role input — no provider membership is reachable through this lane's release path
--- PASS: TestS5CampaignProviderApproval (2.73s)
--- PASS: TestS5CampaignProcedureCannotSelfAssertProviderSupply (0.00s)
```

The TKT-103 state query reads **zero re-registered providers**, because zero
providers were re-registered — the provider tenancy deferred under the default
hook, and under every arm the tenancy's identity tables hold **0 rows** (asserted
against the live venue, not as a record field). AC-4's bar is
zero-self-asserted-supply and it is met by construction plus by source pin.

### AC-5 — no human from the split set remains denied by the legacy shape

Bar: a channel-login servability confirmation for every re-registered tenancy.

```
$ go test ./internal/s5campaign/ -run TestS5CampaignCutover -count=1 -v
    AC-5: 2 fresh triple(s) serve a channel login with an active consumer grant and their own verifier bytes; each is unknown in the other tenancy
```

Anti-vacuity arm: before each servability assertion the tenancy's identity tables
are counted and must hold exactly `3 × confirmed` rows (one triple is three rows:
`users` + `ident` + `memberships`), so a servability assertion cannot pass on an
empty store. The probe reads the door through the tenant channel — the same door
a human's C-side login starts at (ADR-025 §4) — keyed by the tenant-local user id
the ceremony derived from (anchor, channel), so nothing person-level has to leave
the driver.

The interlock's refusals, all probed BY KEY so a zero-rows-released assertion can
never compare 0 to 0:

```
$ go test ./internal/s5campaign/ -run S5CampaignServabilityInterlock -count=1 -v
    refused as the interlock requires: s5campaign: tenancy "s5camp-alpha": s5campaign: legacy release refused: split procedure refused this tenancy's confirmed members: s5split: simulated ceremony failure
    zero rows released: legacy rows map[bret.s5camp@example.org:1 dana.s5camp@example.org:1] and alpha grants map[…000000000016:1 …000000000012:1] both unchanged
    refused before any release: … names anchor …000000000017, which this tenancy's own roster does not hold — refusing to contact someone this tenancy never had
    refused before any release: … holds anchor …000000000016 in its own roster and the order does not name it — refusing to close a tenancy while a member is uncounted
    refused before any release: … names anchor …000000000012 with role "c.provider"; its own roster says "c.consumer" — the inventory is stale
    campaign gate: machine call carried 1 vault sub(s) and 0 split(s); human call carried 1 split(s) (the confirmed member only) and no machine lists
--- PASS: TestS5CampaignServabilityInterlock (3.61s)  (5 subtests)
```

### AC-6 — closing census reads zero shared rows (all three probes pasted)

```
AC-6 PROBE 1 VERBATIM:
    select user_id, count(distinct tenant_id) from public.memberships group by user_id having count(distinct tenant_id) > 1;
    pre-run  per-scope union = map[000000000016:2 000000000012:1 000000000013:1 000000000014:2 000000000015:1 000000000017:1]
    post-run per-scope union = map[000000000016:0 000000000012:0 000000000013:0 000000000014:0 000000000015:1 000000000017:0]
    post-run per-scope (verbatim probe rows) = [000000000001=0 000000000002=0 000000000003=0 000000000004=0]

AC-6 PROBE 2 VERBATIM:
    select sub, count(*) from public.opaque_records group by sub having count(*) > 1;
    pre-run  rows = 0
    post-run rows = 0
    (structurally zero at every instant: sub is the primary key. Shape proof — the identical GROUP BY/HAVING over the duplicated `record` column returned 1 group(s), so the query CAN return rows.)

AC-6 PROBE 3 VERBATIM:
    select count(*) from public.opaque_records where sub like 'vault:v1:%';
    pre-run  = 1
    post-run = 0
```

**Pre-run non-zero is the anti-vacuity evidence.** Probe 1's union read the
multi-tenant anchor in **2** tenancies and the seed double in **2** before the run
and **0** after; probe 3 read **1** before and **0** after. A zero here is only
meaningful because the non-zero is pasted beside it.

Probe 1 is run VERBATIM inside every tenancy's scope and the cross-tenant
property is read off the per-scope union joined in Go. Under 000011
`public.memberships` carries strict isolation with **no operator bypass**, so the
quoted GLOBAL query is unservable on this venue and would read whatever one scope
sees — the vacuous-census shape TKT-218b recorded as F4. The per-scope union is
strictly stronger than the global probe and is the honest form of the same
question. `000000000015` post-run reads **1** and that is a PASS: pia belongs to
the DEFERRED tenancy, which was never cut, and the probe's content is "more than
one tenancy".

**Stated vacuity, not hidden.** The per-tenancy record field
`closing_census.multi_tenant_user_ids` is **structurally zero on every record**,
because a scoped read of `public.memberships` can only ever observe one tenancy —
the HAVING clause is unsatisfiable under isolation. That is a fact about isolation,
not a sweep, and the cross-tenant evidence is the union above. Separately, the
census reader now **reads its pinned scope back and refuses** if it does not match
the tenancy under test, because otherwise that pin was unobservable and therefore
decorative (see the mutation table, M7).

### TKT-218b QA residuals N1 and N6 (this ticket's first commit, per 218b's own recommendation)

**N1 — the "before ANY write" ordering, now defended on three legs.**
`bindingCasePlan` carries `MachineScopes` and `VaultPurgeSubs`, so the refusal
plan now names machine rows; a new test pins the STRUCTURE (the plan names them),
the ORDER (the `bindAnchors` call site precedes `runMachinePass` in `Run`, read
from source), and the CONSEQUENCE (a refused run leaves the named vault row and the
fixture's grants present, probed by key). Kill verified:

```
# one-edit mutation: bindAnchors moved after runMachinePass in Run
--- FAIL: TestS5SplitRehearsalAnchorBinding
    s5split_binding_test.go:108: refused run touched rows: before=map[memberships:6 opaque:4 users:3] after=map[memberships:6 opaque:3 users:3]
--- FAIL: TestS5SplitBindingRefusalMachinePassOrdering
    N1 regression: bindAnchors (offset 14591) is called AFTER runMachinePass (offset 14514) in Run
    N1 regression: refused run purged vault:v1 dead-tenant row ("vault:v1:c2VzcGxpdGRlYWQ="): 0 rows remain, want 1 — the machine pass ran before the binding gate
# reverted; both green again
```

**N6 — the F2 policy pin, now read from the live chain.** A new
`assertMembershipsPolicyPinsLive` reads `pg_policies` on the venue the suite just
proved isolation on, so it tracks the APPLIED chain: every `public.memberships`
policy is checked for a scope predicate, an empty `USING`, and an `is_b1_admin`
bypass in either `USING` or `WITH CHECK`; the `opaque_records` bypass contrast is
asserted live too so the pin cannot pass vacuously against a chain with no
bypasses at all. The one historical file pin is kept for a committed-but-unapplied
migration. Kill verified:

```
# granting public.memberships an operator bypass on the venue
--- FAIL: TestS5SplitRehearsal
    live policy pin: memberships policy "tenant_isolation_memberships" gained an operator bypass (((current_setting('app.is_b1_admin'…)) OR (tenant_id = …))) — unscoped deletes would become cross-tenant while the suite stayed green
# the 000011 FILE pin stayed green through the same mutation — which is N6's gap, demonstrated
# policy restored; green again
```

**N2 — NOT fixed, reported.** The rehearsal's `authz.User` wrapper populates
`Email`/`EncryptedEmail`/`CreatedAt`/`UpdatedAt` where the production directory
does not; that divergence lives entirely in `internal/s5split`'s rehearsal
harness, is unreachable from this lane, and is left for TKT-218b.

**N3 — half closed, half reported.** The reachable half is closed here: the
campaign wires a REAL `authz.BlindIndexer` (an actual HMAC-SHA256 over the folded
email) against a fixture whose anchor rows store DERIVED tags, so
`resolveAnchorByEmail`'s HMAC branch is taken on every confirmed member, and a
wrong-key derivation refuses without releasing anything:

```
$ go test ./internal/s5campaign/ -run S5CampaignBlindIndexerBranch -count=1 -v
    N3 half 1: the HMAC branch drove anchor resolution for 2 confirmed member(s) against tag-stored anchors; the tag and the retirement agreed
    N3 half 2: wrong derivation refused as the branch requires: s5campaign: legacy release refused: … s5split: anchor binding refused: person 0: no anchor row exists for this email — the split binds existing anchors and never creates one
    N3 half 2: a wrong-key derivation released nothing — legacy row 1 row(s) and 1 grant row(s) unchanged
--- PASS: TestS5CampaignBlindIndexerBranch (1.68s)
```

The **unreachable** half — the delegated `SetEmailLookup` / `SetEncryptedEmail`
FILL seams — is reported, not claimed closed: they are reached only when the
ceremony's own `EnrollmentDeps` carries a `BlindIndexer` or `Encryptor`, and
`s5split.runPersonSplit` deliberately constructs a minimal one
(`EnrollmentDeps{Users, Tenants, TenantIdent}`), so no caller outside
`internal/s5split` can reach them. Recorded as a finding for TKT-218b.

### Vacuity proofs — every negative mutation-checked, counts pasted

Each mutation was applied to the working tree, the named test run, the failure
captured, and the tree reverted. All reverts verified by a green full run.

| # | Mutation | Test | Observed failure |
| - | -------- | ---- | ---------------- |
| M1 | `driveWindow` never consults the per-anchor bit | `S5CampaignUnlinkability`, `S5CampaignCutover` | both FAIL — 9 notices instead of 6; the multi-tenant anchor received 6 instead of 3; `beta contacts_suppressed = 0, want 1` |
| M1b | bit released at each **tenancy's** close (the scope bug) | `S5CampaignUnlinkability` | FAIL — identical signature to M1: 6 notices at one anchor, `contacts_suppressed = 0` |
| M2 | provider deferral disabled | `S5CampaignProviderApproval`, `S5CampaignCutover` | both FAIL — terminal_state `complete_with_retained_legacy` instead of `blocked_pending_tkt_103a` in 2 subtests; a deferred tenancy contacted its member 3 times |
| M3 | interlock removed (`releaseConfirmed` swallows the refusal) | `S5CampaignServabilityInterlock` | FAIL — "the campaign accepted a cut whose procedure refused — the interlock guarding an irreversible delete is open" |
| M3b | campaign's confirmed-only gate removed (unconfirmed members enter the plan) | `S5CampaignServabilityInterlock` | FAIL — `s5split: person 1 names no tenancies` |
| M4 | roster read's `SET LOCAL` removed | `S5CampaignNoCrossTenantMap` | FAIL — anti-vacuity fired first: "a scoped roster read returned nothing (alpha=0 beta=0 prov=0) — tenant-locality cannot be shown by an empty read" |
| M5 | a person key added to the cutover record (17th field) | `S5CampaignNoCrossTenantMap` | FAIL — 3 records named a legacy sub: `bret…`, `dana…`, `pia…` |
| M6 | window-close arm does nothing | `S5CampaignCutover` | FAIL — AC-6 probe 1 union post-run reports `…000000000016` holding grants in **2** tenancies; two cutover records flipped to `complete_with_retained_legacy` |
| M7 | census scope pin removed | `S5CampaignCutover` | **initially did NOT fail** — see below; after the fix, FAIL with "census for tenancy …000000000001 ran under scope 00000000-0000-0000-0000-000000000000 — refusing to report a census taken outside the tenancy it belongs to" |

**M7 is the one that did not kill, and that is the point of running them.** Before
the fix, dropping the census reader's `SET LOCAL` left the whole package green —
the F4/F5 vacuous shape reproduced inside the package written to prevent it. The
cause is measured, not accidental: on the campaign's operator handle the
`opaque_records` probes carry the 000011 operator bypass, so a scope change is
invisible to them, and the one probe a scope can affect is structurally zero under
any scope. The reader now reads its pinned scope back out and refuses; M7 kills.
The added read was initially written inline in `roster.go` and **AC-2's own
structural leg caught it** ("SQL outside queries.go") — which is that gate working,
not failing.

### Matched test counts (a `-run` matching nothing also exits 0)

```
-run S5CampaignNoCrossTenantMap                 -> 1 matched top-level PASS
-run S5CampaignUnlinkability                     -> 1 matched top-level PASS
-run S5CampaignProviderApproval                  -> 1 matched top-level PASS
-run S5CampaignCutover                           -> 1 matched top-level PASS
-run S5CampaignServabilityInterlock              -> 1 matched top-level PASS
-run S5CampaignBlindIndexerBranch                -> 1 matched top-level PASS
-run S5CampaignProcedureCannotSelfAssert…        -> 1 matched top-level PASS
whole package, serialized with s5split (-p 1)   -> 31 matched PASS lines
```

### ACs NOT ticked by this slice, and why

- **AC-7 (QA gate green with coverage recorded)** — the pass bar is
  `go test ./... -coverprofile=coverage.out` with `internal/` coverage ≥ 60% plus
  `go vet ./...`, recorded in `## Audit`. Per the ticket's QA-gate workflow that
  is `backend-testing`'s and `backend-qa`'s step, not the implementer's. Unticked
  deliberately.
- **AC-8 (doc-integrity gate green as the final gate)** — the bar is
  `node scripts/gate-doc-integrity.mjs` exit 0 with zero REGRESSION findings,
  which is `devops-qa`'s and runs LAST, after this section exists. Unticked
  deliberately.

Both `## Audit` rows for those gates are left `pending` and untouched, and
`Status` is not flipped — the closer owns it.

### Findings routed back to TKT-218b (reported, never patched inline)

1. **The procedure has no no-ceremony arm for a HUMAN anchor.** The 2026-10-06
   adjudication requires an unresponsive member's legacy cross-tenant rows to be
   deleted at window close, but `PersonSplit` requires at least one fresh ceremony
   per tenancy, and running one for a human who never consented would mint an
   identity they never made. The P3 seed-double arm deletes those rows
   mechanically but writes `s5.split.seed_double_deleted` into the tenancy's
   SIGNED audit log — a false fact about a person. The campaign therefore owns a
   scoped, plan-named, audit-first arm under its own accurate action name
   (`s5.campaign.unconfirmed_legacy_deleted`), obeying every structural boundary
   `s5split` obeys. Recommendation for 218b: fold an equivalent arm into
   `runMachinePass` under a proper action name, and retire the campaign's.
2. **`s5split` cannot express a provider ceremony at all.** `runPersonSplit`
   hardcodes `Audience: authz.AudienceConsumer`, so no provider membership is
   reachable through the release path (pinned by
   `TestS5CampaignProcedureCannotSelfAssertProviderSupply`). This is stronger than
   the approval ruling assumed: it is not only that a provider's membership would
   land ACTIVE, it is that this lane cannot create one — so the provider
   tenancy's window-close arm is forbidden to delete a provider's legacy grants,
   because there is no replacement identity to justify destroying them. Recorded
   on the cutover record as `legacy_rows_retained` / `complete_with_retained_legacy`.
3. **N3's fill seams are unreachable from outside the package** (above).
4. **N2** (above).
5. **`closing_census.multi_tenant_user_ids` is structurally zero per scope.** Not a
   defect in the implementation — a consequence of product's scoping decision plus
   000011's isolation. Stated so the closer does not read the field as evidence.
   Recommendation for product: either drop the field or re-ratify it as the
   operator-facing "this tenancy's slice shows no multi-tenant user" reading it
   actually has.
6. **`s5split`'s venue-wide row-count snapshot is not concurrency-safe against a
   second suite on the same venue.** `TestS5SplitPreflight` snapshots
   `SELECT count(*) FROM public.opaque_records` and `public.users` venue-wide, so
   any concurrently-seeding suite turns its zero-rows-touched proof red. Requires
   `-p 1`. Recorded rather than fixed, because the fix belongs in the closed lane.

### The lockout-permanence cost, stated plainly

The 2026-10-06 adjudication requires the legacy cross-tenant rows of a member who
never re-registers to be DELETED at window close, and this slice implements and
proves that (AC-6's first probe reads zero because of it). The cost is real and
is product's to own, not a reason to keep the rows: such a member is left denied
by S2's channel-less door **permanently**, because 000027 already erased their
`user_id` values and the campaign has deleted the grant rows that were the
tenancy's record of them. Their only route back is ADR-025 §4's open self-serve
enrollment. What deletion buys the tenancy is nothing operational and what it
buys the platform is the removal of the exact correlator the migration exists to
destroy (ADR-025 §8, and AC-6 measures it).

Two further named residuals of the same kind:

- A **suppressed** member (whose notice was withheld because their anchor already
  carried the campaign bit) ends the window `unresponsive` and has their legacy
  grants deleted by the same arm, without ever having been contacted from the
  second tenancy. The ticket prices this deliberately — the alternative is the
  campaign becoming the multiplicity oracle.
- An **unresponsive** member's legacy SHARED VERIFIER row is RETAINED, because
  that arm's interlock is the confirmation they never gave. The row is inert, not
  a correlator: one row keyed by one sub, no `user_id` (000027 erased them), and
  post-S2 no channeled read consults the shared table. Asserted by key in the test
  so it is evidence rather than an omission.

### Product rulings — citations re-read before the four decisions above (product, 2026-10-06)

Read-only. Nothing in the code was executed, nothing was written outside this
ticket's decision log, and no gate was run — the gate rows belong to
`backend-testing`, `database-qa` and `devops-qa`. Each citation below is the
basis a ruling leans on, re-opened against the live tree at the time of writing.

- **ADR-025 section 2** (observational unlinkability) — `docs/adr/ADR-025-tenant-isolated-identity.md:33-37`. Basis for: notices staying tenancy-silent AND the per-anchor suppression bit (a human is in scope for the property, not just bystanders); the refusal to claim section 2 separates delete-versus-retain for an unresponsive member.
- **ADR-025 section 6** (shared anchor doctrine, `{email_lookup, encrypted_email}` for routing plus SMTP, with the B1/operators-can-map residual named as an operator trust assumption) — `:73-75`. Basis for: contact key, the anchor-row suppression key, and the ruling that a tenant-admin outstanding list carries no anchor id, email or legacy `sub`.
- **ADR-025 section 7** (ephemeral store class is memory/Valkey with TTL, excluded from the anchor schema test) — `:77-81`. Basis for: the suppression bit living in the ephemeral store rather than a durable table.
- **ADR-025 section 8** (normative — no persisted or logged cross-tenant correlator; support operates per tenant, cross-tenant investigation under dual control with self-logged access) — `:83-85`. Basis for: the disqualifying-field test on the cutover record, the three no-join properties, the single-operator-view-during-window rule, the tenant-as-deferral-unit argument in the approval ruling, and the whole premise of the per-anchor bit.
- **ADR-025 section 4** (registration succeeds in every tenant the participant joins; no cross-tenant "already exists" state) and `:47` (C-side login starts at the tenant channel) — `:45-47`. Basis for: why retention costs an unresponsive member nothing, and why the deferred tenant is cheap.
- **ADR-025:67** (verifier rows are never ported, re-wrapped or re-indexed; byte-identical rows across tenants correlate identities at rest) and **:69** (tenant-bound invitations live in the tenant schema) — the birth-inventory table. Basis for: the refusal to duplicate per-person confirmation rows into the central campaign record, and the standing of tenant-local storage as structurally safer.
- **ADR-025:119** (N-credential UX Deferred) — `:119`. Basis for: no new notice or campaign-specific UX, consistent with the 2026-10-04 decided row.
- **TKT-218b decision rows** — `docs/tickets/TKT-218b-split-procedure-build.md:62-63` (218a P1 fresh-sub-per-tenancy with legacy grant rows deleted POST-CONFIRMATION; P2 legacy verifier row deleted POST-CONFIRMATION, never ported), `:67` (campaign order, machine rows then tenant-by-tenant, and the "tenant-local roster plus anchor email contact never builds the map" clause), `:68` (tenant-local per-deletion audit trail), `:74` (the plan names every row; no LIKE sweep; no discovery query — a discovery read IS the correlator), `:76` (dead-tenant rows get no audit entry because writing one into a live tenant's log fabricates the link), `:79` (audit metadata carries run id plus role only — never a tenancy count, never a slug list, never an anchor reference; a count of tenancies is "the correlator in a single integer"), `:81` (per-scope verbatim census execution, because a global membership census is unservable under strict isolation), `:83` (venue), `:88` (F4/F5 — unscoped counts read zero whether or not rows survive, the vacuous-comparison lesson). Basis for: the confirmation-before-delete interlock, the record's forbidden-field list, the closed `roster_source` enum, and the scoped-census shape.
- **`s5split` code** — `apps/core/internal/s5split/split.go:305-330` (`runIDLeak` refuses a run id embedding any sub, anchor id, email, tenancy slug or tenant id, and the id is stamped into every tenant's `audit_log` — hence the constraint carried onto `campaign_run_id`); `:232-234` (a plan naming nothing is refused); `:153-161` (`Result` fields the per-tenant counts derive from, including `Persons[].Tenancies[].Slug`); `:24-25` (`AuditActionHumanConfirmed`, the tenant-local per-deletion evidence the campaign record deliberately does not duplicate).
- **`authz` code** — `apps/core/internal/authz/enrollment.go:149-153` (`ErrEnrollmentPendingApproval`: a non-active initial state writes NOTHING, so no non-active state is representable today); `:304-322` (`MembershipStatusHook`, `MembershipInitialState`, `MembershipStatusActive = "active"`); `:950-953` (`hook()` returns `ActiveMembershipHook{}` when `StatusHook` is nil). Basis for: the approval-sequencing ruling, measured rather than assumed.
- **`booking` code** — `apps/core/internal/booking/workflow.go:652` ("target provider is not bookable", the existing enforcement of the never-self-asserted-supply rule). Basis for: why an active membership written by the default hook IS bookable supply, and for naming the surface on which the violation would be observable.
- **TKT-103a** — `docs/tickets/TKT-103a-policy-core.md:12` (Depends on TKT-102 green; the `MembershipStatusHook` seam exists at `enrollment.go:304`), `:18` (no provider bookable, discoverable or payable without a recorded tenant-admin verification), `:46` (no `Industry`/`Vertical` vocabulary exists anywhere in `internal/`, so the policy engine is unbuilt). Basis for: the measured claim that approval states do not exist yet, and for the close-bar dependency TKT-103a already records against 218c.
- **TKT-103** — `docs/tickets/TKT-103-vertical-policy-approval.md`, Background (bookable derived from approval, never self-asserted; approver is always the tenant's own B2 admin, never B1) and the 2026-10-05 user rows (uniform onboarding; verification required by default for regulated verticals; typed per-vertical evidence). Basis for: who may later approve a re-registered provider.
- **TKT-099** — `docs/tickets/TKT-099-noop-email-sender.md` (the `EmailSender` interface with a console/noop default behind config; real SMTP deferred). Basis for: the cadence row's argument that every extra attempt is another send through a seam that carries section 2 obligations.
- **This ticket's own decided rows** — `:62` (tenant-by-tenant, one tenant fully cut before the next starts, tenant-local roster plus anchor email; the run-variant distinguishability clause), `:63` (no campaign surface names, lists or implies another tenancy; behavioral negatives not pinned strings), `:64` (existing surfaces only, no new UX), `:65` (re-registered providers re-enter TKT-103 approval states, nothing self-asserts bookable), `:66` (procedure defects route back to 218b), `:72` (the five seeded populations and the consumed 218a dispositions). Basis for: every ruling, each of which extends or narrows an existing row rather than replacing one.

**One conflict recorded for the Supervisor, not resolved here.** The
completion ruling retains an unresponsive member's legacy C-side
`public.memberships` rows, and AC-6's first probe asserts that probe returns 0
rows. On any tenant holding a multi-tenant unresponsive member those two cannot
both be true. Product's ruling on the census's MEANING is recorded above (zero
over migrated pairs plus a named, counted, permanently exceptional residue); the
AC-6 box text is not product's to edit and is left untouched. Flagged, not
papered over.

### FIX ROUND 2026-10-06 (backend-auth) — the census made capable of failing

The AC-6 vacuity row (Supervisor DRI, 2026-10-06) required a bar
correction: the census had to read PER ANCHOR, `DISTINCT tenant_id`
sampled under EACH tenancy's own `SET LOCAL`, unioned OUTSIDE SQL,
reported per population, with a deferred tenancy recorded as
`not_measured`, the `MultiTenantUserIDs == 0` pin removed, and a positive
control proving the read can fail. Everything above this subsection is
the PREVIOUS round's evidence and is left standing; where it described
`closing_census.multi_tenant_user_ids` as structurally zero it is
SUPERSEDED — the field is now a measurement that reads non-zero on a
violation (M8 below proves it can).

**What changed.** `CensusReader.Census` takes a
`CensusRequest{TenantID, Slug, Anchors, Scopes}`. The reader samples
`SELECT user_id, tenant_id FROM public.memberships WHERE user_id IN (…)`
once per named scope, each in its own transaction with the pin READ BACK,
asserts every sampled `tenant_id` equals the scope it was read under, and
counts each anchor's spread in Go, saturating at 2. The record's first
census field is now
`MultiTenantCensus{measured, anchors_sampled, anchors_multi_tenancy, max_anchor_tenancies}`;
the other three probes stay scoped and are now scoped BY TENANCY in SQL
(000011's `is_b1_admin` bypass made "scoped" a fiction on
`public.opaque_records`). `finishRecord` cross-checks the measurement
against the record: a deferred record may not claim a measurement, a cut
record may not lack one, a measurement may not claim an empty population,
and `anchors_sampled` must equal `contacts_planned`.

#### AC-6 requirement (1) — the per-anchor union, per population, with `not_measured`

```
$ go test ./internal/s5campaign/ -run TestS5CampaignCutover -count=1 -v
    PRE-RUN census reader (alpha's inventory, sampled under 4 scope(s)): {Measured:true AnchorsSampled:2 AnchorsMultiTenancy:1 MaxAnchorTenancies:2} — dana is at depth 2, so the campaign's own census is observed failing before it is observed passing
    AC-6 PROBE 1 VERBATIM:
        select user_id, count(distinct tenant_id) from public.memberships group by user_id having count(distinct tenant_id) > 1;
        pre-run  per-scope union = map[…016:2 …012:1 …013:1 …014:2 …015:1 …017:1]
        post-run per-scope union = map[…016:0 …012:0 …013:0 …014:0 …015:1 …017:0]
        pre-run  per-scope (verbatim probe rows) = [alpha=0 beta=0 prov=0 dead=0]
        post-run per-scope (verbatim probe rows) = [alpha=0 beta=0 prov=0 dead=0]
        reported, not asserted: inside one scope the HAVING cannot be satisfied (pre-run, measured 0 in every scope with dana holding grants in two of them, while the census reader read depth 2 in the same instant), so the record carries the per-scope union instead
    AC-6 per population: 0 tenancies for cut (alpha, re-registered) (want 0 — the procedure released the legacy grant behind her servability confirmation); 0 tenancies for cut (beta, re-registered) (want 0 — …); 0 tenancies for cut (alpha+beta, unresponsive) (want 0 — the window-close arm released her legacy cross-tenant grants (the 2026-10-06 adjudication)); 0 tenancies for cut (beta, unresponsive) (want 0 — …); 0 tenancies for cut (machine phase, seed double) (want 0 — the procedure's P3 arm deleted his dual-tenant grants with no ceremony); 1 tenancies for deferred (prov, blocked_pending_tkt_103a) (want 1 — prov was never cut, so her single grant must survive — and the prov RECORD says not_measured, not 0)
    prov closing census = {Measured:false AnchorsSampled:0 AnchorsMultiTenancy:0 MaxAnchorTenancies:0} — not_measured (measured=false, anchors sampled 0): the driver defers at the approval gate BEFORE the census runs, so this record asserts no census rather than a census of zero
    deferred tenancy, read anyway as evidence: {Measured:true AnchorsSampled:1 AnchorsMultiTenancy:0 MaxAnchorTenancies:1} — the record says not_measured because the campaign took no census, not because the data is unreadable
    record s5camp-alpha  … state=complete                 census={MultiTenantUserIDs:{Measured:true AnchorsSampled:2 AnchorsMultiTenancy:0 MaxAnchorTenancies:1} SharedSubs:0 VaultV1Rows:0 TenantBoundUserIDs:0}
    record s5camp-beta   … state=complete                 census={MultiTenantUserIDs:{Measured:true AnchorsSampled:3 AnchorsMultiTenancy:0 MaxAnchorTenancies:0} SharedSubs:0 VaultV1Rows:0 TenantBoundUserIDs:0}
    record s5camp-prov   … state=blocked_pending_tkt_103a  census={MultiTenantUserIDs:{Measured:false AnchorsSampled:0 AnchorsMultiTenancy:0 MaxAnchorTenancies:0} SharedSubs:0 VaultV1Rows:0 TenantBoundUserIDs:0}
--- PASS: TestS5CampaignCutover (1.31s)
```

Every `cut` anchor reads **0**, the `deferred` anchor reads **exactly 1**,
and the deferred RECORD reads `not_measured`. The census reader itself
read depth 2 pre-run in the same test, so the post-run zeros are a fact
about the campaign and not about the read. alpha reads `max 1` because
its census runs before beta's cut, while dana still holds her beta grant
at that instant — the honest reading of a tenancy-by-tenancy campaign,
and precisely why the per-anchor union is reported rather than summed.

#### AC-6 requirement (2) — the two remaining probes still hold

```
    AC-6 PROBE 2 VERBATIM:
        select sub, count(*) from public.opaque_records group by sub having count(*) > 1;
        pre-run  rows = 0
        post-run rows = 0
        (structurally zero at every instant: sub is the primary key. Shape proof — the identical GROUP BY/HAVING over the duplicated `record` column returned 1 group(s), so the query CAN return rows.)
    AC-6 PROBE 3 VERBATIM:
        select count(*) from public.opaque_records where sub like 'vault:v1:%';
        pre-run  = 1 (fixture-keyed) / 1 (verbatim, venue-wide)
        post-run = 0 (fixture-keyed) / 0 (verbatim, venue-wide)
```

The vault probe is asserted on its FIXTURE-KEYED form and the verbatim
venue-wide form is reported only: the shared venue can hold another
lane's `vault:v1:` row at any instant (`s5split`'s rehearsal seeds one),
so a venue-wide value is not a fact about this campaign. The fixture's own
vault row is separately asserted gone by key.

#### AC-6 requirement (3) — THE POSITIVE CONTROL (new test)

```
$ go test ./internal/s5campaign/ -run S5CampaignCensusUnionIsCapableOfFailing -count=1 -v
    positive control, seeded: anchor a8a8a8a8-0000-4000-8000-000000000018 holds grants in a1000000-…-0001 and b2000000-…-0002 -> census reads {Measured:true AnchorsSampled:1 AnchorsMultiTenancy:1 MaxAnchorTenancies:2}
    positive control, inside alpha's own inventory: census reads {Measured:true AnchorsSampled:3 AnchorsMultiTenancy:2 MaxAnchorTenancies:2} (dana and the control are both multi-tenant, bret is not)
    positive control, removed: census reads {Measured:true AnchorsSampled:1 AnchorsMultiTenancy:0 MaxAnchorTenancies:0}
    refused as required (no anchor named): s5campaign: census for tenancy a1000000-…-0001 names no anchor — refusing to report a census that measured no population
    refused as required (no scope named): s5campaign: census for tenancy a1000000-…-0001 names no scope — a cross-tenant reading needs at least one scope to sample
    refused as required (a nil tenancy): s5campaign: census for a nil tenancy
    campaign population before the window-close arm: {Measured:true AnchorsSampled:3 AnchorsMultiTenancy:2 MaxAnchorTenancies:2} (dana holds grants in alpha+beta, dax in alpha+beta)
    campaign population after the window-close arm: {Measured:true AnchorsSampled:3 AnchorsMultiTenancy:0 MaxAnchorTenancies:1} — the campaign drove the reading to zero; the deepest spread left is bret's single surviving grant, which is what a clean anchor reads as
    deferred tenancy read anyway: {Measured:true AnchorsSampled:1 AnchorsMultiTenancy:0 MaxAnchorTenancies:1} — the record's not_measured is about the campaign not asking, not about unreadable data
--- PASS: TestS5CampaignCensusUnionIsCapableOfFailing (1.20s)
```

Seed one anchor holding grants in two tenancies -> the union reports
**2**; remove it -> **0**. The violation is also visible from INSIDE the
real order's inventory (not only from a census pointed at the control), and
the campaign's OWN population is read at depth 2 before the window-close
arm and at 0 after it — so the zero is produced by the campaign's own
code path, not by a hand-written delete.

#### AC-6 requirement (4) — the pin is removed

`campaign_cutover_test.go`'s old lines 519-521 asserted
`r.ClosingCensus.MultiTenantUserIDs != 0` on every record. That loop is
GONE, replaced by the measured assertions above (measured flag, sampled
population against `contacts_planned`, `anchors_multi_tenancy`, `max ≤ 1`
on a cut record, `measured=false` on a deferred one) plus this comment
naming what is deliberately no longer asserted.

#### Vacuity mutations — this round (M7', M8, M9, M12, M13)

| # | Mutation | Test | Observed failure |
| - | -------- | ---- | ---------------- |
| M7' | the census SAMPLE's `SET LOCAL` removed | `S5CampaignCensusUnionIsCapableOfFailing`, `S5CampaignCutover` | both FAIL — "census sample ran under scope 00000000-0000-0000-0000-000000000000, want a1000000-…-0001 — refusing to union a sample taken outside the tenancy it was taken in". Re-verified after this round's refactor: the M7 kill survives |
| M8 | the union collapsed to the FIRST scope only (the old single-scope read) | same two tests | both FAIL, 4 findings — "POSITIVE CONTROL FAILED: … max_anchor_tenancies = 1, want 2 — this read cannot observe a cross-tenant grant, so a zero anywhere in this package proves nothing"; "census reports 0 multi-tenant anchor(s), want exactly 1"; "anti-vacuity: the census reader pre-run reads {… MaxAnchorTenancies:1} — dana holds grants in two tenancies" |
| M9 | the deferral path reports a MEASURED census instead of `not_measured` | `S5CampaignCutover`, `S5CampaignProviderApproval` | both FAIL — "record for \"s5camp-prov\" is deferred but reports a measured census — nothing ran, so nothing is measured", plus 2 approval subtests |
| M12 | the reader's refusal of a request naming no anchor removed | `S5CampaignCensusUnionIsCapableOfFailing` | FAIL — "the census reader answered a request with no anchor named — a census with no population or no scope measures nothing and must be refused, not reported as zero" |
| M13 | the vault probe un-keyed back to the venue-wide verbatim form | pair run WITHOUT `-p 1`, 3 attempts | **did NOT kill (0/3)** — `s5campaign` stayed green every time. Recorded as not proven: the keyed form is kept on the structural argument (a venue-wide count on a shared venue is not a fact about this campaign), not on a measured red |

Every revert is byte-identical to the pre-mutation file —
`sha256sum roster.go` `407a5b4e…` before and after M8/M7'/M12,
`b1656d67…` before and after M9, `git diff --stat` for M13 showing only
this round's intended 36 added lines in `fixture_test.go`.

#### AC-7 — `-p 1` re-measured, and the race is bidirectional

```
$ go test ./internal/s5campaign/ ./internal/s5split/ -count=1     # NO -p 1
attempt 1 (pre-change baseline): s5campaign RED — TestS5CampaignProviderApproval/deferred_under_a_self-asserting_hook
                                 "machine phase: s5split: preflight refused: 1 tenant-bound opaque_records rows still carry user_id (demotion erasure does not hold)"
                                 s5split RED 3 tests — "refused run touched rows: before=map[memberships:1 opaque:7 users:7] after=map[memberships:1 opaque:8 users:7]"
attempt 2: s5campaign ok (14.4s) · s5split RED 2 subtests — "before=map[… opaque:4 …] after=map[… opaque:8 …]"
attempt 3: s5campaign ok (14.2s) · s5split RED 1 subtest  — "before=map[… opaque:11 …] after=map[… opaque:10 …]"
$ go test -p 1 ./internal/s5campaign/ ./internal/s5split/ -count=1 -v
ok  	github.com/csprng/core/internal/s5campaign	18.080s
ok  	github.com/csprng/core/internal/s5split	3.138s
15 top-level + 17 subtest = 32 matched PASS, 0 FAIL, 0 SKIP
```

`-p 1` is still REQUIRED: 3 of 3 unarmed attempts red. The race is
BIDIRECTIONAL — backend-testing's 1-in-3 observation of `s5campaign`
going red reproduced on attempt 1, and its cause is measured here: the
red came from INSIDE `s5split.Preflight`, whose venue-wide P5
erasure-hold assertion counts `public.opaque_records` rows still carrying
a `user_id`, tripped by `s5split`'s OWN pre-erasure probe fixture while
`S5Campaign`'s machine phase ran. **Both directions are `s5split`-side
venue-wide reads** (its `opaque_records`/`users` snapshot, and that P5
assertion), both exist on purpose there, and both belong to a closed lane,
so full order-independence is unreachable from this lane and is recorded
rather than claimed. What WAS reachable was done: this lane no longer has
a venue-wide assertion at all, so a foreign lane's rows cannot turn a
`S5Campaign` assertion red — the remaining direction-B trigger is
`S5split` refusing `S5Campaign`'s run, which no change here can prevent.

#### Gates owned by this slice, this round

```
$ gofmt -l internal/s5campaign/ internal/s5split/     # (no output)
$ go build ./...                                        # exit 0
$ go vet ./...                                          # exit 0, no output
$ go test -p 1 ./internal/s5campaign/ ./internal/s5split/ -count=1 -v
ok  github.com/csprng/core/internal/s5campaign  18.080s
ok  github.com/csprng/core/internal/s5split      3.138s
15 top-level + 17 subtests = 32 matched PASS · 0 FAIL · 0 SKIP
```

Matched counts per `-run` (a `-run` matching nothing also exits 0):

```
-run S5CampaignNoCrossTenantMap                 -> 1 top-level, 0 subtests
-run S5CampaignUnlinkability                     -> 1 top-level, 0 subtests
-run S5CampaignProviderApproval                  -> 1 top-level, 8 subtests
-run S5CampaignCutover                           -> 1 top-level, 0 subtests
-run S5CampaignServabilityInterlock              -> 1 top-level, 5 subtests
-run S5CampaignBlindIndexerBranch                -> 1 top-level, 2 subtests
-run S5CampaignProcedureCannotSelfAssertProviderSupply -> 1 top-level, 0 subtests
-run S5CampaignCensusUnionIsCapableOfFailing     -> 1 top-level, 0 subtests
whole pair, serialized (-p 1)                    -> 15 top-level + 17 subtests
```

#### Venue posture and residue, this round

```
BEFORE/AFTER  csprngtest | user=csprngtest_app | rolsuper=false | rolbypassrls=false
              (asserted in every test before use and again in cleanup;
               inet_server_port() reports 5432 because 15432 is a host-side
               port-forward — the DSN's port is what disambiguates)
              total migrations=31 · ledger 000027 rows=1
              memberships policy qual=(tenant_id = (current_setting('app.current_tenant'::text))::uuid)
              opaque_records policy carries the is_b1_admin bypass = true   (the contrast 000011 makes load-bearing)

RESIDUE       opaque fixture rows=0 (7 fixture subs) · any opaque row in the venue=0
              fixture user rows=0 (7 anchors, including the control a8a8a8a8-…-018)
              campaign tenant rows=0 · campaign tenant schemas=0
              memberships summed across all four fixture scopes = 0, 0, 0, 0
              No database was created or dropped. csprng_s5scratch on 5432 untouched.
```

**The `s5split` procedure defect is left unresolved on purpose.**
`runPersonSplit` still hardcodes `Audience: authz.AudienceConsumer`, so a
provider ceremony is inexpressible and a provider's legacy grants are
retained, in tension with the Supervisor's adjudication that unresponsive
members' rows are deleted at window close. That is recorded at the
decision row above and stays routed to TKT-218b; nothing in this round
touched `s5split` or weakened the census to accommodate it.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-06 | backend-auth | Implement (dev role) | Commits `38e86ec` (N1 + N6 residuals), `e6a1e2b`–`6eeac83` range: campaign driver + tenant order + census, the four AC gates + the N3 blind-index branch, the census scope-pin fix. Gates owned and green: `gofmt -l` (no output), `go build ./...` exit 0, `go vet ./...` exit 0, `go test -p 1 ./internal/s5campaign/ ./internal/s5split/ -count=1` exit 0 with 31 matched PASS lines. Matched per-bar counts, the three AC-6 census outputs with their non-zero pre-run readings, the N1/N6 kills and the M1–M7 mutation table are all pasted in `## Verification`. AC-1..AC-6 ticked with dated evidence; **AC-7 and AC-8 deliberately NOT ticked** — they are `backend-testing`/`backend-qa` and `devops-qa`'s rows. `Status` not flipped (closer owns it). Procedure defects found mid-campaign routed back to TKT-218b per the 2026-10-04 row, none patched inline |
| 2026-10-04 | database-lead | Cut (author/cutter) | Ticket cut from TEMPLATE.md consuming the 218a disposition design via TKT-218b; backend-auth plus product implement, testing plus QA gate, backend-lead closes — all pending |
| 2026-10-06 | backend-testing | Test gate (step 2 of the QA workflow): scoped suites + module-wide coverage. `go test -p 1 ./internal/s5campaign/ ./internal/s5split/ -count=1 -v` **exit 0, 31 matched PASS** (14 top-level + 17 subtests, 0 FAIL, 0 SKIP) | **VERDICT: PASS on the suites and coverage; AC-6 IS VACUOUS AS WRITTEN — measured, not inferred.** AC-6's first probe, seeded with a KNOWN multi-tenant `user_id` holding grants in two tenancies (both rows asserted visible per scope), returned **0 rows in every lawful session state**: `current_tenant`=A (0), =B (0), =chain zero-uuid (0), `is_b1_admin=true` + `current_tenant`=A (0); with the GUC unset it does not read 0 but **errors** (`unrecognized configuration parameter "app.current_tenant"`; `RESET` → `invalid input syntax for type uuid: ""`). 000011 gives `public.memberships` `USING (tenant_id = current_setting('app.current_tenant')::uuid)` with `rolforcerowsecurity=t` and **no `is_b1_admin` bypass** (read from `pg_policies`; contrast `opaque_records`, which does carry one), so `HAVING count(distinct tenant_id) > 1` is unsatisfiable and only a `BYPASSRLS`/superuser role could see rows — forbidden by `assertVenuePosture`. **No session state on this venue makes it fail.** The census reader's field form read 0 in both scopes too. Positive control (the ticket runs none): the harness's per-scope union returns **2** for the same seeded user (scope A sees `…0ac601`, scope B sees `…0ac602`), so the union is a real cross-tenant read and it is specifically probe 1 + `multi_tenant_user_ids` that are structurally zero. `…015=1`: **excluded by DESIGN (the provider deferral), not hidden by RLS** — pia reads 1 pre-run and 1 post-run, her tenancy `s5camp-prov` was never cut, and the union's scope list includes `fxProvID` so her row is seen truthfully; **but the deferred path returns before `Census.Census` is ever called, so its four zeros mean *not measured* wearing the same zero as *measured zero*, and `campaign_cutover_test.go:519-521` ASSERTS `MultiTenantUserIDs == 0` on every record** — the vacuity is pinned as an invariant, and running that census would have read 0 anyway. Scoped AC bars, matched counts (a `-run` matching nothing also exits 0): `-run S5CampaignNoCrossTenantMap` → 1 top-level; `-run S5CampaignUnlinkability` → 1; `-run S5CampaignServabilityInterlock` → 1 top-level + 5 subtests. **`-p 1` genuinely required, reproduced 3/3**: without it `s5split` goes red on `refused run touched rows: before=map[… opaque:4 …] after=map[… opaque:5 …]`; **ticket correction — on 1 of 3 attempts `s5campaign` ALSO went red** (`TestS5CampaignProviderApproval/deferred_under_a_self-asserting_hook`), so the race is bidirectional, not solely `s5split`'s. **Five mutations reproduced independently, five killed, every revert byte-identical (sha256 before == after, `git diff` empty):** M3 interlock swallowed → *"the campaign accepted a cut whose procedure refused — the interlock guarding an irreversible delete is open"*; M6 window-close arm off → *"AC-6 probe-1 union post-run reports a6a6a6a6-…-000000000016 holding grants in 2 tenancies"*; M1 suppression never consulted → 9 notices vs 6, 6-at-one-anchor vs 3, `contacts_suppressed = 0, want 1`; M4 roster `SET LOCAL` removed → anti-vacuity fired first (*"a scoped roster read returned nothing"*); **M7 KILLED** → *"census for tenancy a1000000-…-000000000001 ran under scope 00000000-0000-0000-0000-000000000000 — refusing to report a census taken outside the tenancy it belongs to"*. **M7 verdict: killed, but the fix covers the PIN, not the VACUITY** — the read-back makes `SET LOCAL` observable; it does not make the census measure anything, and the refusal detects only "wrong scope", never "zero because isolation". **N1** (`bindAnchors` after `runMachinePass`) → both N1 tests red, *"refused run purged vault:v1 dead-tenant row … the machine pass ran before the binding gate"*; **N6** (`ALTER POLICY` granting `memberships` a bypass on the live venue) → rehearsal red via the live pin *"gained an operator bypass … while the suite stayed green"* **with the 000011 FILE pin green through the same mutation**, N6's gap demonstrated as claimed; policy restored verbatim (`qual` sha256 `8f48590a…` unchanged, `with_check` NULL, count 1, suite green again). **Coverage: `internal/` statement-weighted 66.63% (10813/16229) — the ≥60% bar is MET; `internal/s5campaign` 82.05% (416/507); `internal/s5split` 78.27% (299/382). Below 60%: `internal/audit/relay` 16.19% (34/210), genuinely below and pre-existing, plus six generated `internal/grpc/pb/**` stubs at 0.00%. CORRECTION to a pre-existing attribution: "`internal/s5split` ~15.4%, pre-existing below the floor" is an artifact of the UNARMED env — measured unarmed it is exactly 15.4% (fail-closed *"no rehearsal venue named"*, only the pure-Go `validate_test.go` runs); armed on 15432 it is 78.27%, above the floor. AC-7's bar is nonetheless UNSATISFIABLE as written: unarmed `go test ./...` fails 4 packages on fail-closed venue refusals — `internal/db`, `internal/s5split`, **`internal/s5campaign`** (same harness; omitted from the known-red list) — plus `internal/models`; armed but WITHOUT `-p 1`, `./...` re-runs the documented race and `s5campaign`+`s5split` go red again. Exit 0 needs `-p 1` + the armed pair and the bar text names neither. Pre-existing reds attributed, not re-litigated: `internal/models` `TestBookingSlotExclusionOnTemplateWhenChainApplied` → `read the template exclusion constraint: sql: no rows in result set` (the `tenant_template` drift of TKT-216); `internal/db`/`internal/s5split` unarmed → fail-closed venue refusals. **5432 `test-integ-%` delta 6 → 9 (+3, one per module-wide `go test ./...`; rows `test-integ-7bb559b9`, `test-integ-59857792`, `test-integ-b6833fef`) — NOT deleted, because deleting is a further write to a venue I was told never to touch; `internal/journey`'s `TestBunAdapterIntegration` hardcodes `localhost:5432/csprng` with no skip guard, so the module-wide command writes to the DURABLE cluster by design.** Venue: `csprngtest` @ **15432** only, `rolsuper=false rolbypassrls=false` before and after; no database created or dropped; `csprng_s5scratch` on 5432 untouched; my anti-vacuity rows removed with **zero residue** (`gate218c` tenants 0, fixture tenants 0, `opaque_records` 0, `users` 0, `memberships` 0 across all six scopes); `coverage.out` deleted; tree byte-identical to session start, HEAD `e208ba4d`. **No AC ticked, no `Status` flip, no `*.go`/`*.sql`/`README.md`/ADR touched, `go vet` not run (backend-qa's row). What a non-vacuous census would need (REPORT ONLY — AC wording is the DRI's and closer's call): the per-scope union the harness already computes and the record does not carry — for each tenancy in the order, for each anchor, `DISTINCT tenant_id` under that tenancy's `SET LOCAL`, unioned outside SQL — reported per population (`each cut anchor: 0`, `each deferred anchor: exactly 1`), with the deferred tenancy's record distinguishing *not measured* from *measured zero*; and a positive control proving that read CAN fail, which is the control I ran and the ticket does not |
| 2026-10-06 | backend-auth | Fix round (dev role, in response to the AC-6 DRI row) | Commits `0567a03` (`fix(s5campaign): make the closing census capable of failing` — the census, the record field, the deferral distinction and the positive control) and `6964586` (the session-log section). **AC-6 re-ticked, all four requirements evidenced** in `## Verification` under the "FIX ROUND 2026-10-06" subsection: (1) the per-anchor `DISTINCT tenant_id` union, sampled under EACH tenancy's own `SET LOCAL` and joined in Go, reads 0 for every `cut` anchor and exactly 1 for the `deferred` anchor, with `not_measured` on the deferred record (cross-checked against the terminal state inside `finishRecord`); (2) probes 2 and 3 still hold (0 duplicate `sub` rows, 0 `vault:v1:` rows, each with its pre-run non-zero beside it); (3) the POSITIVE CONTROL — a seeded anchor holding grants in two tenancies makes the union report 2, and removing it reports 0 (new `TestS5CampaignCensusUnionIsCapableOfFailing`, plus the campaign's own population read at depth 2 before the window-close arm and 0 after it); (4) the `MultiTenantUserIDs == 0` pin is REMOVED. Vacuity mutations M8 (union collapsed to one scope), M9 (deferred record claiming a measured census), M12 (empty-request refusal removed) and M7-prime (the sample's `SET LOCAL` removed) all KILLED, every revert byte-identical by `sha256sum`; M13 (un-keying the vault probe) did NOT kill in 3 attempts and is recorded as not proven. AC-7's `-p 1` requirement re-measured (3 of 3 unarmed attempts red) and the race's BIDIRECTIONALITY confirmed with BOTH halves located in `s5split`'s venue-wide reads — recorded precisely, not patched, per the 2026-10-04 row. Gates owned: `gofmt -l` no output, `go build ./...` exit 0, `go vet ./...` exit 0 with no output, `go test -p 1 ./internal/s5campaign/ ./internal/s5split/ -count=1` exit 0 with 32 matched PASS (15 top-level + 17 subtests, 0 FAIL, 0 SKIP). Venue `csprngtest` @ 15432 only, `rolsuper=false rolbypassrls=false` before and after, zero residue. AC-7, AC-8 and `Status` untouched — they belong to backend-qa, devops-qa and the closer |
| 2026-10-06 | backend-qa | **Static QA gate (step 3 of the QA workflow) — read-only.** Commands run, verbatim: `go vet ./...` from `apps/core` → **exit 0, no output**; `gofmt -l apps/core/internal/s5campaign/` → **exit 0, no output**; `git show --stat` on every gated SHA; `git log`/`git diff` for `s5split`; source reading of `roster.go`, `queries.go`, `run.go`, `campaign.go`, `purge.go`, `notice.go`, `approval.go` and the six gate test files. **No `go test` was run** (backend-testing's gate; the module-wide command writes to the durable 5432 cluster through `internal/journey`'s hardcoded DSN). **No database was contacted.** Commits gated: implementation `22e0906b`, `39ea6a37`, `6eeac83f`; fix round `0567a03f`, `6964586`, `9e5d04d`; 218b-residual slice `38e86ec6`; Supervisor `e208ba4d`, `596808e2`; backend-testing `fc9ba69`; evidence row `137cef42`. No AC ticked, `Status` not flipped, `**Responsible agent:**` left on the closer. | **VERDICT: PASS-WITH-FINDINGS.** **Scope discipline CLEAN, and `apps/core/internal/s5split/split.go` is UNTOUCHED by every 218c commit** — its last commit is `f04d2bfd` (2026-10-05, pre-dating this lane), it appears in none of the eleven SHAs' `--name-only` lists, and `git diff HEAD -- apps/core/internal/s5split/` is empty, so the 2026-10-04 "procedure defects route back to TKT-218b, never patched inline" row HOLDS. `38e86ec6` touches only `s5split_binding_test.go` and `s5split_rehearsal_test.go`; every code commit touches only `apps/core/internal/s5campaign/**` plus its own ticket/session files. **Census rewrite, item by item.** (a) `censusMultiTenantSQL` is GONE — absent from HEAD and from the whole package; the only surviving `count(distinct tenant_id)` is the ticket's verbatim probe constant inside the TEST, executed once per scope (`campaign_cutover_test.go:64-79`), so no single-statement cross-tenant read remains in production code. (b) Per-scope sampling with the pin read back and refused on mismatch: `roster.go:185-225` — one transaction per scope, `setScope` (`:191`), `currentScope` read-back (`:201`), refusal naming both scopes (`:205-207`), and refusal on any sampled `tenant_id` that is not the scope (`:219-221`). (c) **The union IS computed in Go**: `roster.go:136-150` accumulates `spread` across scopes; `censusAnchorTenantsSQL` (`queries.go:72`) has no `GROUP BY` and no aggregate. Counting-by-scope equals counting-DISTINCT-tenant_ids ONLY because of the `:219` refusal — that refusal is load-bearing arithmetic, not defensiveness, and M8's collapse-to-first-scope kill is consistent with it. (d) **The three remaining probes gained `tenant_id = ?` and it is genuinely NECESSARY, verified against the migration rather than accepted**: `000011_rls_enforcement.up.sql:64` gives `public.memberships` `USING (tenant_id = current_setting('app.current_tenant')::UUID)` with no bypass, while `:130-135` gives `public.opaque_records` `USING (current_setting('app.is_b1_admin', true) = 'true' OR tenant_id IS NULL OR tenant_id = current_setting('app.current_tenant')::UUID)`; the campaign's handle sets `app.is_b1_admin='true'` (`venue_test.go:65,102-103`), so the first disjunct admits every row and `SET LOCAL app.current_tenant` **cannot** narrow that table. The predicate is load-bearing, not redundant — the same contrast 218b's N6 pin asserts live. (e) `measured` distinction: `MultiTenantCensus` (`campaign.go:156-182`) with `Valid()` (`:186-188`), and `finishRecord` carries all FOUR refusals the decision row claims (`run.go:663-680`): deferred-claiming-measured, cut-claiming-unmeasured, measured-over-empty-population, and `anchors_sampled != contacts_planned`. Both directions are exercised at `campaign_census_test.go:359-370`. (f) **The pinning assertion is GONE and nothing re-pins the vacuous property**: `0567a03f^:519-521` asserted `r.ClosingCensus.MultiTenantUserIDs != 0` on every record; HEAD has no such assertion anywhere in the package — a package-wide grep for `MultiTenantUserIDs` returns only measured assertions, the reader, and doc comments. It is replaced by the measured loop at `campaign_cutover_test.go:594-618` plus a comment naming what is deliberately no longer asserted (`:660-668`). **Unlinkability: CLEAN.** Sixteen tagged fields (`campaign.go:237-319`) plus two unexported/untagged; no foreign slug or id, no tenancy-count field, no roster snapshot, no query text, no provider identity (one bool), no breakdown of `contacts_planned`, no per-member row; the three scoped probes run under `req.TenantID` only (`roster.go:171`) so the record carries no cross-scope totals. Notices are two constants naming no tenancy, no count and no link (`notice.go:50-56`); the suppression bit is campaign-scoped, one entry per anchor valued by a bare deadline (`notice.go:132-192`), released once at the campaign's close (`run.go:85-106`). **Interlock: NOT BYPASSABLE, window-close arm SCOPED.** `releaseConfirmed` refuses with `ErrLegacyReleaseRefused` and the tenancy does not close (`run.go:384-397`); the wrap at `run.go:65` is `%w` so `errors.Is` survives the tenancy wrap, which the test depends on (`campaign_interlock_test.go:115`) — the `%v`→`%w` change is what makes that true. Only confirmed members enter the plan (`run.go:231`). The window-close arm is plan-named anchors under exactly ONE scope (`run.go:416-420`), emits every tenant-local audit entry BEFORE any delete and commits it (`purge.go:128-141` phase 1, `:147-175` phase 2), uses one `SET LOCAL` per swept scope inside one transaction, sweeps no `LIKE`, discovers nothing, and writes under its own accurate action name. The single narrowing — provider members excluded (`run.go:272`, `nonProviderMembers`) — is the recorded TKT-218b tension, not a bypass. **M13 IS A REAL EVIDENCE GAP, AND IT IS BROADER THAN RECORDED — but it does NOT block close.** `ClosingCensus.VaultV1Rows`, `.SharedSubs` and `.TenantBoundUserIDs` are asserted NOWHERE in the package: a grep for the three field names returns only `t.Logf` lines and the scanner's exemption table. That is why un-keying the vault probe could not kill, and it means dropping `tenant_id = ?` from probes 2 or 3 could not kill either. Not close-blocking because (i) AC-6's evidence is the per-anchor union plus the test's OWN verbatim probes, both pinned and both with a non-zero pre-run reading beside the zero, and the record's three fields are not what AC-6 rests on; (ii) the keyed form is the correct form and I verified that against 000011 rather than taking it on report; (iii) the exposure is regression-shaped, not a current defect. Named remedy, at zero cost: the fixture already seeds its own `vault:v1` row pre-run, so a census taken BEFORE the machine phase reads `VaultV1Rows >= 1` under the keyed form — the same positive-control shape M13 needed. **FINDINGS.** **F1 (MEDIUM) — AC-2's "exact-match exemption" is not exact, and the claim built on it is false.** `scopedProbeExemptions` (`campaign_nomap_test.go:90-95`) is a `map[string]string` keyed BY the four census constants themselves, so the exemption key MOVES WITH EVERY EDIT: a probe mutated to a cross-tenant shape (`array_agg(tenant_id)`, a `GROUP BY user_id`) still matches its own exemption and is skipped by the `continue` at `:114`. I proved this in an isolated scratch program (`/tmp/opencode/exempt`, outside the repo): shipped probe → 0 findings; the mutated probe with the map keyed by the mutated constant → **0 findings**; the same mutated probe against the ORIGINAL key → 1 finding. So `:88-89`'s "a MODIFIED census probe stops matching and goes straight back under the scan" is false, and the leg-3 log line at `:274` — repeated as AC-2 leg 3 in this ticket's `## Verification` (`:205`) — claims a "TAMPERED census probe … caught again" that the synthetic offender at `:267-268` does not contain (it holds two fresh offending literals and one plaintext-contact read, nothing resembling an exempt probe). Bounded in practice: each exempted probe is scanned into an `int` or `[]anchorTenantRow`, so an aggregate edit would not compile, and the reader's `tenant_id` refusal would still fire — **no live exploit**, but this is a FALSE CLAIM on a security gate, and this ticket's whole premise is that a pin nothing can observe is a comment. The 2026-10-06 decision row whose reasoning rests on "exact literal match" needs the same correction; I have not edited it (decision logs are append-only and it is not my slice). **F2 (MEDIUM) — M13, restated precisely:** not proven, and the same silence covers all three record-scoped probes (detail above). Route with F1's remedy; does not block close. **F3 (LOW-MEDIUM) — the fix round's claim "this lane no longer has a venue-wide assertion at all" is not true of the package.** One asserted venue-wide probe survives: `campaign_blindindex_test.go:151` counts `vault:v1:` over the whole of `public.opaque_records` and fails on non-zero — the exact M13 shape, live, inside the package that claims to be keyed. Every other `agnostCount` in the package is keyed (`sub = ?`, `id = ?`, `slug = ?`, or `tenant_id IN (fixture scopes)`); the two verbatim venue-wide vault reads at `campaign_cutover_test.go:240` and `:630` are correctly `Logf`-only. Practical effect is the documented `-p 1` requirement plus one more cross-lane flake source. **F4 (LOW-MEDIUM) — no slug-to-TenantID binding is checked anywhere.** `releaseUnconfirmed` builds `Slugs: {"tenant_" + cut.Slug}` (`run.go:419`) and the window-close arm writes its signed tenant-local audit entry into that schema (`purge.go:131-141`); `validateOrder` (`campaign.go:490-533`) checks only that a slug is non-empty and unique, and `tenantStatusSQL` (`queries.go:106`, the one query that could bind them) is never executed. A stale or mistyped slug in the published order would therefore file a tenancy's migration evidence into ANOTHER tenancy's signed audit log — a tenancy disclosure in a different encoding, and a false record of what the migration did. **The irreversible delete itself is unaffected**: it is scope-pinned by `TenantID` at `purge.go:159`, not by the slug. Cheapest remedy is the ticket's own pattern — one scoped read beside `assertInventoryMatchesRoster`. **F5 (LOW) — tautology in the scanner.** `campaign_nomap_test.go:114` reads `exempt && strings.TrimSpace(lit) == strings.TrimSpace(lit)`; the right conjunct is identically true and reads like an edit that was never finished. Harmless (the map lookup is the whole check) but it should not sit in a security gate looking like a guard. **F6 (LOW) — three unreferenced declarations:** `unresponsiveRows` (`run.go:599`, superseded by `expectedLegacyRows`) and `cutScopes` (`run.go:534`) are dead, and `tenantStatusSQL` is never executed (its own comment says it exists only for the static gate's completeness). **F7 (INFORMATIONAL, product/closer) — `MaxAnchorTenancies` is the first record field that can read ABOVE the tenancy's own scope.** On a green campaign it is 0 or 1, so it carries no foreign signal; on a failing campaign it states "a member of this tenancy holds grants in at least two tenancies" in an operator-readable record. The fix-round row decides this deliberately and AC-6 cannot be falsifiable without it, so this is not a defect — recorded so the trade is seen rather than discovered. Related and narrower: the keyed `vault:v1` probe is strictly LESS than AC-6's verbatim probe by exactly the NULL-tenant rows 000011's `tenant_id IS NULL` arm exposes to everyone; `campaign_cutover_test.go:636` pastes both values side by side but never compares them. **F8 (INFORMATIONAL) — commit typing:** `39ea6a37` is `test(s5campaign)` yet carries production changes in `run.go` (the `%v`→`%w` wrap and the provider-retention release split). In-slice, so scope discipline is intact, but the type does not describe the change. **Nothing in F1-F8 blocks close; F1, F2 and F3 should be routed with the remedy above, F4 with a cross-check, and F5-F8 need only a closer's note.** |
| — | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | pending |
| — | backend-lead | Close verdict + commits | pending |

## Risks / open questions

- Slowest-human coupling: per-tenant cutover waits on that tenant's members re-registering — product owns the nudge cadence and the definition of campaign-complete for unresponsive members (no lockout by surprise, no indefinite stall).
- TKT-103 is open — if its approval states are unbuilt when a provider-heavy tenant cuts over, the campaign pauses for that tenant rather than inventing interim bookability.
- Prod census is unknown — the campaign plan must size contact and support load from the target's actual inventory, not the illustrative dev numbers.
- Password reuse across a human's tenancies stays holder behavior (no shared-password oracle per ADR-025) — the campaign may nudge, never enforce, distinct passwords.
