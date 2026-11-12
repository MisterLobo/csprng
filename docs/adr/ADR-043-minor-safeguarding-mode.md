<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# ADR-043: Minor safeguarding mode — Bucket B (tenant-opt-in, entitlement-shaped)

- **Status:** draft
- **Tags:** backend, security — max 3; no `architecture` tag. The author is the architect; the `architecture` tag would self-route structural review to the author (ADR-012's recorded reasoning, `docs/tickets/TKT-355-entitlement-matrix-adr-rescope.md`; ADR-012 re-scope kept `backend, security, access-control`). `backend` routes `backend-lead`; `security` routes `security`. Both review the whole text; the user accepts.
- **Date:** 2026-11-12
- **Linked ticket:** `docs/tickets/TKT-357-minor-safeguarding-adr-draft.md` (acceptance of this ADR unlocks the build; the user's acceptance is the sole act that does it)
- **Author:** architect · **Reviewers:** `security` + `backend-lead` — **both PENDING** (neither has read this text). This ADR is a draft; acceptance is the user's alone; no agent flips `reviewed` or `accepted`.

> **Input-availability note (2026-11-12, recorded at authoring):** the three input artifacts this ADR carries — the **2026-11-12 product ruling-recommendation packet** (Q1–Q19 + PLUS R6-a/b/c; the user rules these), the **2026-11-12 security memo** (seam-bound recording/consent/appeal ruling; un-loosenable exclusions while the flag is on; the negative CI bar location; durable notification requirements) and the **2026-11-12 backend-lead buildability memo** (carrier choice `tenant_{slug}.guardian_links`; seam atomicity with the enrollment triple; effective-immediately toggle; disable-mid-flight ruling with sharpening; `marketplace_consumers` occupancy-vs-period recommendation; both audit carriers verified at HEAD) — are **not in-tree at HEAD**. They exist in the dispatching session's record. Every citation below is therefore either (a) a HEAD-verified `file:line`, or (b) `2026-11-12 packet Qn / security memo / backend-lead memo (not yet in-tree)` with the pin carried verbatim from the dispatch. **Nothing is re-derived; nothing is invented; the memo-landing is Deferred D-8 with owner architect.** If a memo contradicts a pin here, the memo wins and this ADR is amended in the promotion loop.

## Purpose

This ADR records — as decided-by-the-user rulings, never as architect invention — the 2026-11-12 minor-safeguarding ruling set: what Bucket B **is** (tenant-opt-in, entitlement-shaped, per-marketplace, off-by-default), what it must **never** do (B1 adjudicate, entitlement-gate appeal, hold a standing decryption right, mint free seats for minors, loosen the exclusions), and the **exact seams** that carry each ruling (the `minor_safeguarding` flag, the `guardian_links` carrier, the recordingconsent arm gate, the atomic enrollment-triple activation, the B2-only appeal contract).

It exists now because every binding constraint on the minor path was ruled on 2026-11-12 in one pack, and a build dispatched against recollection-of-voice would fork it. Two hard boundaries: (1) this ADR decides nothing the pack did not rule — age-floor **values**, retention/erasure, pricing, counselling-vertical copy and the ADR-012 restatement are explicitly **not decided here** and are listed with owners; (2) this ADR **authorizes nothing until the user accepts it** — the enforcement rows are marked not-built-at-HEAD by construction.

## Audience

- **architect:** owns this ADR; owns the per-ruling attribution, the not-decided list, the drift note (D11) and ADR-012's own amendment pass (D-9/D-10).
- **security:** reviews the `security` half — the fail-closed arms, the seam-bound recording/consent/appeal ruling, the un-loosenable exclusions while the flag is on, the negative CI bar in `internal/recordingconsent`, the refusal-copy constraint.
- **backend-lead:** reviews the `backend` half — buildability of the `guardian_links` carrier, the enrollment-triple-atomic activation, the toggle semantics, the disable-mid-flight sharpening, the `marketplace_consumers` occupancy recommendation, both audit carriers at HEAD.
- **backend-dev:** implementer of the seams — the flag check, the arm-gate wiring, the atomic activation, the disable path.
- **backend-qa:** owns the refuse-path suite, including `TestRecorderNeverArmsWithoutLiveGuardianGrant`.
- **database-lead:** the `tenant_{slug}.guardian_links` model and migration (Go-first, same commit as model registration).
- **frontend-lead:** mask-only reads; the guardian ceremony surface renders no raw grant state.
- **ui-ux-design:** drafts the copy spine (Q15 claims 1–11) — with product as owner and security sign-off on refusal shapes.
- **product:** owns Q1–Q19 + R6-a/b/c values (age floor, retention verbage, pricing) — this ADR carries its rulings; it never substitutes its own.
- **project-manager:** owns the TKT-357 index row (landed at cut) and the ADR index row on promotion.
- **product / ui-ux-design / security:** the copy-spine triangle (D13). No other lane ships refusal copy.

## Context

Facts only. Measured at HEAD 2026-11-12 or cited to a record that was.

### C1 — The 2026-11-12 ruling pack exists and is locked

The user's 2026-11-12 ruling pack locks the minor-safeguarding design. The ADR-012 sibling pack (P1–P6, R1–R6) is recorded in-tree at `docs/sessions/2026-11-12.md:944-961` and in `docs/tickets/TKT-316h-saas-connect-subscriptions.md:91-98` (decision-log rows; note `docs/sessions/2026-11-12.md:946` — "seats/consumers are instantaneous occupancy, not per-month"). **The minor-safeguarding pack itself (Q1–Q19 + PLUS R6-a/b/c) is not recorded in-tree** — see the input-availability note above; the pins are carried here verbatim from the dispatch brief and disclosed as such.

### C2 — Nothing minor-related exists at HEAD

`grep -rn "guardian" apps/core --include="*.go"` → no hits. No `minor_safeguarding` flag, no `guardian_links` table, no B-class admission path, no arm-gate check for minors exists anywhere in `apps/core`. `signup-fields.md §7` (`docs/architecture/signup-fields.md:149-167`) is the only artifact that shapes minor handling at all — a proposal with `verify` markers (TKT-131, `docs/tickets/TKT-131-signup-pii-age-brackets.md`, done). This ADR binds rulings on top of that proposal; it does not re-derive it.

### C3 — The enrollment triple is written tenant-side, in one transaction

`apps/core/internal/authz/enrollment.go` — the cross-attach denial is gone (TKT-102 re-open); the triple is written tenant-side ("tenant.users / tenant.ident / tenant.memberships, the Slice 1 tables", `enrollment.go:30,:45`), resolution precedes credential, idempotent steps. The triple is the one transaction this ADR's carrier must ride. `tenant_template.consumers` exists at `apps/core/migrations/000001_init.up.sql:152`; the tenant-schema tables it will sit beside are created the same way (e.g. `tenant_template.memberships` at `apps/core/migrations/000025_tenant_identity.up.sql:99-111`). Migration discipline is Go-first: Bun model → `TenantModels()` registration → `migrate diff` SQL → model + SQL in the same commit (`docs/architecture/migration-policy.md` §1).

### C4 — `recordingconsent` is the single consent authority at HEAD

`apps/core/internal/recordingconsent/consent.go` — `CreatePrompt` (`:191`), `ApplyDecision` (`:230`), `DecidePlayback` (`:141`), `AuthorizePlayback` (`:332`). `TKT-180` (`docs/tickets/TKT-180-retention-lifecycle-owner.md`, open) owns the lifecycle deleter/reconciler; interim 24h default-deny landed 2026-09-26. ADR-012 pins the single-authority rule (`docs/adr/ADR-012-premium-feature-gating.md` pin 5, :49; pin 12, :107; the appeal path un-gated, pin 14, :58). **A second consent authority anywhere forks the verdict and fails this ADR's arm-gate by construction** — see D4.

### C5 — Consent is distribution gating, never math

ADR-026 §8 (`docs/adr/ADR-026-recording-key-hierarchy.md:143`): consent gates **distribution** (pre-signed URLs, share approval, playback authorization, `consent_status` transitions) — not decryption mathematically. `security.md §5` (`docs/architecture/security.md:77-84`): no platform, provider or operations party holds a standing decryption right; no break-glass. ADR-026 `:146`: v1 = **Option A (host-only) only**; Option B deferred to TKT-182. This ADR carries both rules verbatim into the minor context (D8) and decides nothing about keys.

### C6 — Appeal is never entitlement-gated; TKT-247 owns the artifact

ADR-012 pin 14 (`docs/adr/ADR-012-premium-feature-gating.md:58`): "Appeal access is never gated by entitlement." `TKT-247` (`docs/tickets/TKT-247-recording-appeal-break-glass.md`, status `draft`, owner `security`) owns the appeal artifact; it designs the break-glass tradeoff (§"Scope": appeal reachable by any participant; queued until a B2 admin accepts; TTL expiry; audit). This ADR binds the minor-context obligations (B2-only, TTL-bounded, notification on filing and resolution, guardian may file in the learner's name) without closing or amending TKT-247.

### C7 — Tenant is sole authority per tenancy

ADR-025 §1 (`docs/adr/ADR-025-tenant-isolated-identity.md:25` — "Hybrid identity scope"; the section carries the rule this ADR needs at its first principle): each tenancy is a separate enrollment with its own identity row, its own credential, its own `sub`; no sharing across tenants. ADR-025 §2 (§"Observational unlinkability", same file) forbids any cross-tenant reveal. The minor path inherits all of this and adds one rule: **the platform holds no read path** (D12).

### C8 — Refund tiers and single-winner slots are ungated

ADR-007 (`docs/adr/ADR-007-booking-scheduling-engine.md`): §5.1 refund tiers (`:494-501`) and the single-winner slot election (`:831-834` — "single-winner slot booking as a TABLE invariant (partial `EXCLUDE USING gist`)"; store guarantee at `apps/core/internal/booking/bun_store.go:861-876`). Safeguarding state changes neither; a minor-booked session refunds by the same tiers; a slot still elects at most one winner.

### C9 — The occupancy semantics are ruled but not yet restated at ADR-012

`ADR-012:104` (D7.1 `marketplace_consumers` platform row) binds `marketplace_consumers_per_month`; `ADR-012:157` (Enforcement-surfaces consumer-count row) repeats it; `ADR-012:215` (D-8) lists it as a meter not built at HEAD. Product P2 (2026-11-12, `docs/sessions/2026-11-12.md:946`) ruled the underlying semantics as **instantaneous occupancy, not per-month**; the backend-lead memo recommends occupancy at admission over per-month. **The restatement of the ADR-012 row is architect's to land at the next ADR-012 amendment pass (this ADR's D11); this ADR does not edit ADR-012.**

### C10 — Both audit carriers exist at HEAD (backend-lead-verified)

Platform leg: `apps/core/internal/audit/platform_logger.go` — `PlatformAuditLogger.Log` (platform Transit signing, `transit/keys/platform-audit-signing`), single-transaction insert into `public.platform_audit_log` / `public.platform_audit_log_outbox`, migration `000019_platform_audit_log.up.sql` (present at HEAD); wired via `deps.PlatformAudit` (TKT-049b; `apps/core/internal/server/server.go`). Tenant leg: the tenant-scoped `AuditLogger` (`apps/core/internal/audit/logger.go`) writes tenant-domain rows into `tenant.audit_log` once the tenant schema exists. No new emitter API is owed by this ADR; every audit obligation below rides one of these two carriers.

## Decision

Numbering note: D1–D14 are **fresh numbers**; nothing is renumbered, nothing is reused. Each decision is a ruling carried — with attribution and one-line reasoning — from the 2026-11-12 pack; none is an architect original.

**D1 — Bucket B is the only shape: tenant-opt-in, entitlement-shaped, per-marketplace, off-by-default; the platform never mandates.**

- Bucket B is opt-in **per marketplace** (per tenant), carried as an entitlement-shaped capability (D2), **off by default** everywhere. A **B2 tenant admin** enables it by affirmative act for their marketplace; it is **never B1** (the platform vendor flips nothing, mandates nothing, adjudicates nothing); the **platform never mandates** safeguarding on any tenant.
- **Appeal is never gated by the entitlement** (C6) — an off flag never blocks an appeal; an on flag never buys one.
- Failure mode is **refuse-then-notice**: on any unreadable/absent/ambiguous B-class state, the gate refuses and the refusal carries a notice — never allow, never silent, never "soft".
- *Reason (user ruling, 2026-11-12):* tenant sovereignty over its own marketplace (ADR-029 two-MoR; ADR-025 §1) — the platform sells capabilities, it does not impose them; a mandated safeguarding surface is unsellable white-label and unenforceable in fact.
- *Citation:* `2026-11-12 packet (Bucket B framing; user-ruled 2026-11-12) — not in-tree at HEAD; see the input-availability note; carried per TKT-357`; `docs/adr/ADR-029-settlement-merchant-of-record.md:166-172` (D1), `:174` (I1); `docs/adr/ADR-025-tenant-isolated-identity.md:25`; ADR-012 pin 14 `:58`.

**D2 — The capability flag: `minor_safeguarding` — tenant layer, `flag` class, joined to the ADR-012 D7 inventory by amendment only.**

- The flag is named **`minor_safeguarding`**; layer **tenant**; class **`flag`** (presence/absence of the grant is the check); seam = **the tenant API seam's B-class admission surface** (D6/D7 enforcement rows).
- **This ADR pins the name, the layer, the class and the seam only.** It restates, never re-proves, the ADR-012 D7.5 grammar (`docs/adr/ADR-012-premium-feature-gating.md:137`): a new gate **is** a new inventory row **plus** the same fail-closed class **plus** `PlanCatalogLock` coverage; adding a row is an **ADR amendment, never a code change alone**. The D7.5 grammar is incorporated by reference ("D7.2/D7.5") and is **not re-derived here**.
- The inventory row itself lands at the **next ADR-012 amendment pass** (architect owns ADR-012's own edit) — see Deferred D-9/D-10. No catalog row is claimed present at HEAD; **none exists** (measured, C2).
- *Reason (user ruling, 2026-11-12):* one inventory, one lock, one keyset — duplicating the inventory across ADRs forks the `PlanCatalogLock` keyset and manufactures drift between the two texts; the flag must be a row, not a footnote.
- *Citation:* `docs/adr/ADR-012-premium-feature-gating.md:137` (D7.5 extensibility), `:118` (D7.2 tenant layer), `:126` (the D7.2 tenant-layer `flag` shape); `2026-11-12 packet (flag/entitlement ruling) — not in-tree at HEAD`.

**D3 — The guardian-link record: net-new tenant-template table `tenant_{slug}.guardian_links`, written in the enrollment-triple transaction.**

- **Carrier (backend-lead buildability ruling, 2026-11-12):** `tenant_{slug}.guardian_links` — a **net-new tenant-template Bun model**, registered in `TenantModels()`, shipped with its `migrate diff` SQL in the **same commit** as the model (Go-first, `docs/architecture/migration-policy.md` §1); never a public-schema table (C7), never a second identity credential.
- **Atomicity (seam ruling):** the link/consent row is written **in the same transaction as the enrollment-triple activation** (the tenant-side write, C3 — `enrollment.go:30,:45`). No state is representable in which a minor is admitted with no live guardian grant, or a grant exists with no minor.
- **Grant shape (product Q1):** enumerated **separately-revocable** grants (account existence; booking into allowed supply; in-session messaging; L1-artifact creation **default OFF** with per-artifact guardian co-consent); `consented_at` + `policy_version` + **expiry**; audit is **IDs/versions/hashes only**, never PII.
- **Guardian precondition:** the guardian must **already be an adult account** (no second identity credential is minted for the link); the link binds **`users.id` UUIDs**, never email-as-identity; no DOB is stored anywhere in this flow (band self-declaration only — `signup-fields.md:149-167`, TKT-131).
- *Reason (user ruling, 2026-11-12 — product Q1; backend-lead carrier):* anything less is a second identity system wearing one costume; the triple transaction is the only place the minor's admission and their guardian's authority come into being together, so the link rides it or the invariant is aspirational.
- *Citation:* `2026-11-12 packet Q1 — not in-tree at HEAD`; `2026-11-12 backend-lead buildability memo (carrier; atomicity) — not in-tree at HEAD`; `docs/architecture/signup-fields.md:149-167` (§7 parental-consent shape); `apps/core/internal/authz/enrollment.go:30,:45`; `apps/core/migrations/000001_init.up.sql:152`; `docs/architecture/migration-policy.md §1`.

**D4 — Recording: NO per-session step-up. Arms only with a live enrollment-bound guardian grant + the subject's per-artifact confirmation bound to `session_id`.**

- The guardian authorizes **once, at enrollment** (the live `guardian_links` grant, D3). There is **no per-session guardian step-up** — no challenge, no prompt, no fresh credential per session.
- The minor subject retains their own authority: recording arms **only** with (a) a live guardian grant bound at enrollment **and** (b) the **subject's per-artifact confirmation bound to `session_id`** (the existing consent-receipt flow — `recordingconsent/consent.go:191` `CreatePrompt`, `:230` `ApplyDecision`).
- **`recordingconsent` remains the single authority** (TKT-180; ADR-012 pins). **No dual authority.** No second consent surface, no "minor mode consent" side-channel, no B2-approval-as-consent.
- **Arm-gate fails closed on any ambiguity**: unreadable grant state, absent confirmation, expired `policy_version`, flag off, double-confirm — every ambiguity refuses the arm; never a default-allow path exists.
- *Reason (user ruling, 2026-11-12 — security memo, seam-bound recording/consent ruling):* the enrollment-bound grant is the maximum authority a guardian can hold once; re-asking per session trains approve-by-reflex, which is worse than no gate; the subject's per-artifact confirmation is the only honest per-session signal and binds to `session_id` so it cannot be replayed onto another session.
- *Citation:* `2026-11-12 security memo (seam-bound recording/consent ruling) — not in-tree at HEAD`; `docs/tickets/TKT-180-retention-lifecycle-owner.md`; `apps/core/internal/recordingconsent/consent.go:191,:230,:332`; `docs/adr/ADR-026-recording-key-hierarchy.md:143`; ADR-012 pin 12 `:107`, pin 5 `:49`.

**D5 — The enable/disable toggle is effective immediately, in both directions. No next-cycle window.**

- Enabling takes effect **immediately** — admissions opened at the enable instant, not at the next billing cycle, not after a propagation delay the tenant cannot see.
- Disabling takes effect **immediately**: **NEW B-class admissions are refused instantly** at the gate; **live sessions complete**; there is **no retroactive un-booking** (already-booked sessions run; already-armed recordings complete under their consent receipts).
- *Reason (user ruling, 2026-11-12 — toggle semantics; backend-lead memo):* a toggle with a next-cycle window is a lie told to the tenant in both directions — the buyer believes safeguarding is on when it isn't, and the disable believes it is off when it still admits minors into new bookings.
- *Citation:* `2026-11-12 backend-lead buildability memo (toggle semantics) — not in-tree at HEAD`; `2026-11-12 packet (toggle ruling) — not in-tree at HEAD`.

**D6 — Disable-mid-flight (backend-lead sharpening, adopted verbatim): arm refused after disable; live sessions complete.**

- After the disable instant, **no recording arm is granted** to any session that has not already armed — the arm check reads the flag fail-closed (off ⇒ refuse; ambiguity ⇒ refuse).
- **Live sessions complete**: already-in-flight sessions are not terminated by the disable. Already-booked minor sessions are **not** retroactively un-booked. Already-armed recordings remain governed by their consent receipts (TKT-180 lifecycle).
- **Toggle semantics binding everywhere**: the flag read for admission and the flag read for arming are the **same fail-closed read** — an off flag refuses both; there is no "admission off" / "recording on" split state.
- *Reason (user ruling, 2026-11-12 — backend-lead memo, sharpened):* a disable that strands a live minor mid-session is itself a safeguarding failure; a disable that leaves the arm path open is a lie. Both halves fail closed.
- *Citation:* `2026-11-12 backend-lead buildability memo (disable-mid-flight, with sharpening) — not in-tree at HEAD`; `docs/tickets/TKT-180-retention-lifecycle-owner.md`.

**D7 — Appeal: reachable by ANY participant. No entitlement gate. No counter-sign precondition. B2-only. TTL-bounded. Notified on filing and on resolution.**

- **Any participant** — the minor subject, the guardian (filing in the learner's name / for the learner's benefit), the provider, the tenant — may file the appeal. **No entitlement gates it**; **no counter-sign precondition** (a guardian co-signature is never required to file; a counter-sign hands the gated party a veto over the appeal).
- **B2-only adjudication** — a B2 tenant admin takes the appeal. **NEVER B1**: the platform vendor holds no adjudication, no appeal queue, no standing decryption right (C5/C6; `security.md:77-84`). If no B2 admin accepts within the bound, the appeal **expires** (TKT-247's queued-then-expiry shape) — B1 escalation is rejected at this seam as at every other.
- **Bounded by TTL** — a filed appeal expires if unactioned within the TTL bound (bound value = product/security's to set; this ADR does not fix a number); the expiry is an audit event, never a silent drop.
- **Durable notification on filing and on resolution** — both events notify (ADR-030: D5 `:488` fail-closed at the notice; D9 `:701` no-silent-loss; a notification that silently fails is a defect, not a best-effort).
- **Never a cryptographic gate, never an entitlement gate** — appeal is an adjudication path; it never wraps keys, never checks quotas, never reads the flag for anything but audit context.
- *Reason (user ruling, 2026-11-12 — appeal contract):* an appeal that requires the consent of the very party being appealed against is not an appeal; appeal is the one surface where safeguarding is structurally incapable of discriminating against the party it exists to protect.
- *Citation:* `2026-11-12 packet (appeal contract) — not in-tree at HEAD`; `2026-11-12 security memo (seam-bound appeal ruling) — not in-tree at HEAD`; `docs/tickets/TKT-247-recording-appeal-break-glass.md`; ADR-012 pin 14 `:58`; `docs/adr/ADR-030-notification-subsystem.md:488,:701`.

**D8 — Un-loosenable exclusions while the capability flag is on. None of these may be relaxed by any tenant, any reviewer, any amendment that does not amend this section by name.**

1. **Consent is distribution gating, not crypto bypass** — the guardian grant and the subject confirmation gate **who receives pre-signed URLs / whose wrapped rows are served**, never math (ADR-026 §8 `:143`).
2. **No standing decryption right — for anyone** — not the B2 admin, not the B1 vendor, not the tenant's auditor, not this system (`security.md:77-84`). No key is wrapped "for safeguarding".
3. **B1 holds nothing** — no B1 admin surface touches minor-session artifacts, grants, keys, appeals or audit rows beyond the platform's own audit trail; the B1 role carries zero minor-path privilege by construction.
4. **Tenant-scope verification stays tenant-scoped** — verification state is tenant-local (ADR-025 §1/§2 `:25`); no cross-tenant read of a minor's verification or grant; the platform holds no read path (D12).
5. **Single-winner slots** — a booking slot resolves to at most one winner, minors included (ADR-007 `:831-834`; `apps/core/internal/booking/bun_store.go:861-876`). Safeguarding never re-enacts the slot election.
6. **Refund tiers ungated** — ADR-007 §5.1 (`:494-501`) applies verbatim to minor-booked sessions; safeguarding state is never a refund condition, a refund shield or a refund lever.
7. **Option A only** — no Option B (per-client POV) and **no group construction** for minors, at all, until TKT-182 closes (ADR-026 `:146`; pairwise-or-MLS unresolved; minors inherit no experimental crypto surface).
- *Reason (user ruling, 2026-11-12 — security memo; the exclusions are the point):* every one of these is a door that, opened even slightly, converts "safeguarding" into the surveillance it exists to prevent; they fail closed because they cannot express "mostly safe".
- *Citation:* `docs/adr/ADR-026-recording-key-hierarchy.md:143,:146`; `docs/architecture/security.md:77-84`; `docs/adr/ADR-025-tenant-isolated-identity.md:25`; `docs/adr/ADR-007-booking-scheduling-engine.md:831-834,:494-501`; `docs/adr/ADR-026-recording-key-hierarchy.md` Option B → `docs/tickets/TKT-182-*.md` (deferred, `:146`); `2026-11-12 security memo (un-loosenable exclusions) — not in-tree at HEAD`.

**D9 — CI bars (non-loosenable): the two named tests exist or the flag cannot ship; they may never be skipped, quarantined or deleted without amending this section by name.**

- `TestRecorderNeverArmsWithoutLiveGuardianGrant` — lives in **`internal/recordingconsent`**; **suite owner backend-qa**; seam built by **backend-dev**; **security sign-off** required for the test's verdict. It asserts the admit/arm path in D4 (no live grant + no bound confirmation ⇒ no arm, ever).
- `TestActivationRequiresConsentRowInSameTransaction` — lives in **the new package** (the guardian-links / atomic-activation seam); asserts D3's atomicity (no activation without its consent row; rollback leaves neither).
- Both are **fail-closed in CI**; a red bar blocks the build PR; neither may be marked `t.Skip`, neither may be quarantined, neither may be deleted without an amendment to D9 of this ADR carrying the same named reviewers.
- *Reason (user ruling, 2026-11-12 — security memo):* these two bars are the mechanism that makes "fail-closed" a fact of the build rather than a posture of the prose.
- *Citation:* `2026-11-12 security memo (negative CI bar location) — not in-tree at HEAD`; `apps/core/internal/recordingconsent/` (home of bar 1); `docs/architecture/migration-policy.md §1` (bar 2's seam).

**D10 — R6 allocation invariants (R6-a / R6-b / R6-c).**

- **R6-a — the age floor is closed-world and absolute: admit-at-floor.** The enumerated bracket set is total (a minor is in exactly one bracket; no unlisted bracket exists); admission **at** the floor is permitted; **below** the floor is never permitted; there is no partial admission, no "trial session", no observer seat below the floor. **The floor's values are product/legal's and are NOT decided here** (see D14 / Deferred D-1).
- **R6-b — custodial chains nest per learner, never coalesce.** One grant **graph per learner**, standalone; siblings' graphs never merge; a withdrawal kills **that learner's grant only** — never a sibling's, never the household's, never the guardian's own account. Nesting is per-learner by construction, not by discipline.
- **R6-c — Bucket B allocates WHO, never HOW MANY.** B-class admissions **count against the same occupancy cap** as every other admission (`marketplace_consumers`, occupancy at admission — D11); there are **no free seats** for minors, no over-cap grant, no "safeguarding exemption". B decides *who may be admitted*; it never decides *how many may be admitted*.
- *Reason (user ruling, 2026-11-12 — packet R6-a/b/c):* capacity is a scarcity the platform prices and tenants buy; letting the safeguarding class skip the cap makes minors the arbitrage and turns "protection" into a seat subsidy; nesting per learner is what makes withdrawal surgical.
- *Citation:* `2026-11-12 packet R6-a / R6-b / R6-c — not in-tree at HEAD`; `docs/sessions/2026-11-12.md:946` (occupancy shape); `docs/architecture/tenancy-data.md` §5 `:79` (data classification) — note: **no R6 text exists in tenancy-data.md at HEAD; the R6 rulings are packet-carried** (re-anchored note: "packet-carried, 2026-11-12; no file:line in tenancy-data.md resolves them").

**D11 — `marketplace_consumers` is widened to occupancy at admission, not per-month period. The drift is explicit; the restatement is ADR-012's, owner architect.**

- The ruled semantics (product P2 `docs/sessions/2026-11-12.md:946`; backend-lead recommendation): **instantaneous occupancy at admission**, not a per-month period meter. B-class admissions count the same way (D10/R6-c).
- **The drift is pinned here, not fixed here:** `ADR-012:104` (D7.1 row), `ADR-012:157` (Enforcement-surfaces row) and `ADR-012:215` (D-8) all still bind `marketplace_consumers_per_month` at HEAD and mis-state the ruling. This ADR does **not** edit ADR-012. The restatement lands at the **next ADR-012 amendment pass**, owned by **architect (ADR-012's own edit)** — Deferred D-9/D-10.
- *Reason (user ruling, 2026-11-12 — backend-lead recommendation, adopted by product P2):* per-month admits a leaky over-count (admissions counted once a month hide in-month churn) and a frozen under-count (mid-month refunds never free the seat); occupancy at admission is the only reading that matches the P2 ruling and R6-c.
- *Citation:* `docs/sessions/2026-11-12.md:946`; `2026-11-12 backend-lead buildability memo (occupancy-vs-period recommendation) — not in-tree at HEAD`; `docs/adr/ADR-012-premium-feature-gating.md:104,:157,:215`; `docs/tickets/TKT-316h-saas-connect-subscriptions.md:92-98`.

**D12 — PII posture: guardian link by `users.id`; no DOB; IDs/versions/hashes only in audits; mask-only reads; tenant sole authority; the platform holds NO read path.**

- The guardian link binds **`users.id` UUIDs** (C3/C7). **No DOB** is collected, stored, indexed or audited anywhere in this flow — bracket self-declaration only (`signup-fields.md:149-167`; TKT-131).
- **No raw PII in audits**: every audit row for this surface carries **IDs, `policy_version`, hashes** — never names, emails, tokens, transcript content or dates of birth.
- **Mask-only reads** at every client surface: guardian/link/grant state renders as masks (ADR-012 D4 discipline `:81-83` — the `(tenant_id, feature, verdict)` tuple is the most an audit or log may say); no raw grant listing ever renders.
- **Verified / trust-scale binding:** the guardian must already be an adult account and is bound on the verified/trust posture — never on unverifiable self-assertion alone (the exact ladder is product/legal's; D-11).
- **Tenant is sole authority per tenancy** (ADR-025 §1/§2 `:25`): the B2 tenant administers its marketplace's safeguarding; **the platform holds NO read path** into grants, links, minor artifacts or minor audit content — beyond writing its own rows to `platform_audit_log` (C10), which carry no minor PII.
- *Reason (user ruling, 2026-11-12 — persona coverage; security memo):* the guardian link is the one record whose compromise re-identifies a minor per tenant; every field that is not an ID is a liability with no enforcement value; the platform's read path, had it one, would void the two-MoR split for the most sensitive tenancy data in the system.
- *Citation:* `2026-11-12 packet (persona/PII ruling) — not in-tree at HEAD`; `2026-11-12 security memo — not in-tree at HEAD`; `docs/architecture/signup-fields.md:149-167`; `docs/adr/ADR-025-tenant-isolated-identity.md:25`; ADR-012 D4 `:81-83`; `docs/architecture/tenancy-data.md` §5 `:79`, §8 `:122`.

**D13 — Copy spine: product's Q15 claims 1–11 are the binding copy contract; ui-ux-design drafts; product owns; security signs off refusal shapes.**

- **Product's Q15 claims 1–11 (2026-11-12 packet) constitute the binding copy contract** for every minor-safeguarding surface: signup halt (the ineligible-bracket message), B-class admission refusal, arm-gate refusal, guardian-ceremony, consent receipts, appeal notices, disable-mid-flight notice.
- **ui-ux-design is the drafter; product is the owner; security signs off refusal-copy shapes** — refusals never disclose which rule fired (no oracles: the ineligible-bracket halt and the arm-gate refusal are indistinguishable from any other refusal).
- **This ADR binds the contract's existence, ownership and amendment path; it does not paraphrase the 11 claims** — the packet is not in-tree (see the note above); the claims' verbatim text lands with Deferred D-8 and is incorporated by reference at the promotion loop. Any copy contradicting Q15 claims 1–11 is a defect, whatever its polish.
- The **counselling-vertical copy variant is contingent on that vertical's disclosure ruling** (ADR-038) and is **not decided here**.
- *Reason (user ruling, 2026-11-12 — packet Q15):* refusal copy is the only place a hostile marketplace user can probe the rules; every extra word is an oracle; the claims were written once, by the owner of the product's claims, and nobody else may improve them.
- *Citation:* `2026-11-12 packet Q15 (claims 1–11) — not in-tree at HEAD`; `docs/adr/ADR-038-vertical-policy-subject.md`; `docs/architecture/signup-fields.md:149-167` (§7 halt copy discipline).

**D14 — What this ADR does NOT decide (pointer list; every row is a Deferred row with owner + trigger).**

Age-floor **values** · the retention/erasure window for minor data · **provider-side minors at all** (out of v1 by construction; any path needs product/legal approval via the regulated-Independent + B2-admin-approval route, TKT-103 class) · the counselling-vertical copy variant (contingent on the vertical disclosure ruling, ADR-038) · **pricing** (R6/Q9 — rides the **tenant leg tenant catalog**; pricing is product's R-number lane; this ADR encodes no price, no cadence, no SKU) · **household packs** (v2) · **Option B** (TKT-182) · the **`marketplace_consumers` unit of measure** (R6-c is pinned at D10/D11; the ADR-012 row restatement is the ADR-012 amendment pass's — D-9/D-10) · the **`marketplace_consumers_per_month` restatement** itself (ADR-012 amendment owns; not this ADR).
- *Reason (user directive, 2026-11-12 — the not-decided list is part of the ruling):* an ADR that "decides" open product questions has fabricated product authority; naming what is NOT decided is what keeps this draft honest.
- *Citation:* `2026-11-12 packet (not-decided rulings) — not in-tree at HEAD`; TKT-357 (the not-decided list is an AC-gradeable fact of the ticket, not a flourish).

## Alternatives rejected

| Rejected option | Why rejected |
| --- | --- |
| Platform-mandated minor-safeguarding default (B1 flips it on for every tenant) | Rejected 2026-11-12: inverts tenant sovereignty (ADR-025 §1) and the platform-never-mandates pin (D1); unsellable white-label; unenforceable in fact — a mandated surface is a surface evaded |
| A shared/household credential (one login per family covering all learners) | Rejected 2026-11-12: destroys per-learner identity, audit attribution and the R6-b nesting invariant (D10); violates ADR-025's tenant-isolated identity; makes withdrawal unservable |
| Per-session guardian step-up for recording | Rejected 2026-11-12: trains approve-by-reflex (rubber-stamping), adds friction with zero authority gain; the enrollment-bound grant is the guardian-side maximum (D4); security memo rules it out |
| Counter-sign precondition on appeal (guardian must co-sign the learner's appeal) | Rejected 2026-11-12: hands the gate-side party a veto over the appeal; appeal is reachable by any participant, without precondition (D7) |
| A standing decryption right for the B2 admin "for safeguarding" | Rejected 2026-11-12: converts safeguarding into the surveillance it exists to prevent; consent is distribution gating, never math (ADR-026 §8, D8.1); no standing right for anyone |
| B-class admissions minting free seats (occupancy-cap bypass for minors) | Rejected 2026-11-12: R6-c — B allocates WHO, never HOW MANY; minors are not a quota loophole; the same cap applies (D10/D11) |
| Per-month `marketplace_consumers` meter as the permanent semantic | Rejected 2026-11-12 (backend-lead recommendation, adopted by product P2): mis-states instantaneous occupancy; admits in-month churn leak and frozen undercount; drift is pinned in D11; restatement owned by ADR-012 amendment |
| Option B (per-client POV) recording for minors | Rejected 2026-11-12 (v1): ADR-026 `:146` Option A only; pairwise-or-MLS unresolved (TKT-182); minors inherit no experimental crypto surface (D8.7) |
| Copying the `minor_safeguarding` inventory row into this ADR | Rejected 2026-11-12: forks the `PlanCatalogLock` keyset (ADR-012 D8) — two inventories that can disagree; this ADR pins name+seam; the row lands by amendment (D2) |
| Deciding age-floor values / retention window inside this ADR | Rejected 2026-11-12: product/legal own the values; an ADR that invents them fabricates authority and is ungradeable at review (D14) |
| Letting the toggle carry a next-cycle window | Rejected 2026-11-12: both directions lie to the tenant (D5); immediate-effect is the only honest reading of a safeguarding switch |
| Billing appeals to the flag/consent flow ("no flag ⇒ no appeal") | Rejected 2026-11-12: appeal is never entitlement-gated (D7; ADR-012 pin 14 `:58`); the flag is context for audit, never a gate |
| A second consent authority for minors (separate minor-consent receipts) | Rejected 2026-11-12: forks the verdict (C4); `recordingconsent` stays single (D4); two authorities fail-closed against each other and refuse everything |

## Consequences

### What becomes true

- A tenant may opt its marketplace into safeguarding; a minor may be enrolled under a live guardian grant written atomically with the enrollment triple; recording is impossible without **both** the live grant and the subject's per-artifact confirmation bound to `session_id`.
- Appeal remains reachable by anyone, always, B2-adjudicated, TTL-bounded, notified on both ends — the one surface safeguarding cannot make worse.
- B1 holds nothing about minors; the platform has no read path; occupancy stays honest; refund tiers and single-winner slots are untouched.
- The build, when dispatched, has named seams, named owners, named CI bars and a named red gate — no phase-2 ambiguity.

### What becomes harder — stated, not hedged

1. **The enrollment transaction now carries a second table.** `guardian_links` commits or rolls back with the triple; a botched migration wedges admission for the tenant until the parity gate (`TenantModels()` ↔ tenant schema) passes. This is the price of D3's atomicity and it is real; `migration-policy.md §1` is the mitigation, not an option.
2. **The audit surface grows** — grants, revokes, arms, appeals, toggles, refusals each write a row (C10 carriers). Sizing is owed at the build dispatch; the refuse paths are the rare class, the allow paths are not.
3. **Disable-mid-flight makes the arm path a hot fail-closed read** — every arm checks the flag; a stale flag cache is a safeguarding defect, not a performance footgun; the read is per-check, never per-session-cached.
4. **The occupancy cap now carries a WHO ruling including minors** — over-admission is a correctness bug with money consequences (refunds ungated, D8.6) and with tenancy-integrity consequences (ADR-025).
5. **Guardians become a new principal class** in every tenant's identity story — the B-class admission UX (ui-ux-design) is a new surface with new refusal copy (D13); the tenant admin's job changes when the flag is on.
6. **Reading the flag at two seams (admission + arming) doubles the ambiguity surface** — there is deliberately one fail-closed read shared by both (D6); implementing two reads is a defect by definition.

### What breaks today

- Nothing at HEAD, because nothing at HEAD enforces any of this (C2). **This ADR breaks no running path.** What it forbids is the *next* sloppiness: any build that ships the flag without the two CI bars, any admission path that treats a missing grant as consent, any surface that renders a grant raw, any amendment that loosens D8. Each is a review-grade defect, not a style note.
- `TKT-316h`'s dependency shape is unchanged; this ADR adds no new gate on 316h (the minor path is a separate tenant act from SaaS subscription mechanics).
- ADR-012 stays `reviewed` (this ADR does not accept it; acceptance remains the user's). The D11 drift is recorded, not repaired (D-9/D-10).

### Trust assumptions

- The tenant admin enabling the flag acts for their marketplace — sovereignty cuts both ways; a tenant may enable and never use it, and that is its right.
- The guardian's adult-account precondition holds at binding (the verification ladder is product/legal's — D-11).
- `recordingconsent` remains the only consent authority (D4); a second authority anywhere voids this ADR's fail-closed claim by construction, not just by review.
- The two memos (if read) agree with the pins carried here; if not, the memos win and D8's exclusions still bind until amended by name.

## Enforcement surfaces

Every row is **not built at HEAD** and is named honestly as such; owner + trigger are binding on dispatch. Audit hit names the carrier at HEAD (C10) where one exists.

| Surface → check | Failure direction | Audit hit | Owner + trigger |
| --- | --- | --- | --- |
| `guardian_links` activation (same tx as enrollment triple — `enrollment.go:30,:45`); link/consent row must exist or rollback leaves neither | refuse activation; no half-state | activation + refusal rows, IDs only (`platform_audit_log` / tenant `audit_log`) | database-lead + backend-dev; trigger: minor-safeguarding build dispatch |
| `minor_safeguarding` flag read at every B-class admission (D7.5-shaped; tenant API seam) | refuse admission + notice (refuse-then-notice, D1) | allow + refusal rows (D6-class; ADR-012 `:87-91` shape) | backend-dev; trigger: ADR-012 amendment lands inventory row (D-9), then build |
| Recording arm-gate in `internal/recordingconsent` (D4): live enrollment-bound grant + subject per-artifact confirmation bound to `session_id` | refuse arm (fail-closed on any ambiguity) | consent receipt + arm row (TKT-180 lifecycle rows) | backend-dev (seam) + backend-qa (suite) + security (sign-off); trigger: build |
| CI bar `TestRecorderNeverArmsWithoutLiveGuardianGrant` (`internal/recordingconsent`) | CI red — build PR refused | n/a (CI is the audit) | backend-qa; dispatch with the build PR; security sign-off |
| CI bar `TestActivationRequiresConsentRowInSameTransaction` (new package) | CI red — build PR refused | n/a (CI is the audit) | backend-dev + backend-qa; dispatch with the build PR |
| Disable path (D5/D6): flag read → NEW B-class admissions refused instantly; arm refused; live sessions complete | immediate refusal; no notice window | refusal rows on disable + first-refused-after | backend-dev; trigger: build |
| `marketplace_consumers` occupancy check at consumer admission, minors counted like any admission (D10/R6-c/D11) | refuse next admission (any class) | refusal row on cap | backend-dev; trigger: ADR-012 amendment (occupancy restatement, owner architect) + metering-seam build |
| Appeal path (D7; TKT-247): never gated; B2-only; TTL; notify on filing + resolution | TTL expiry (an audit event, never a silent drop); never an entitlement refusal | appeal filed / resolved / expired rows + ADR-030 D5/D9 durable notifications | security (TKT-247 owns artifact) + backend-dev (seam wiring); trigger: appeal build / TKT-247 close |
| Mask-only reads (D12): guardian/link/grant/minor-artefact state renders mask-only at every surface | raw state never renders; mask class renders (`(tenant_id, feature, verdict)`) | none on reads (ADR-012 D4 names logs-only) | frontend-lead; trigger: build |
| Audit rows everywhere (D3/D4/D5/D6/D7): grants, revokes, arms, toggles, appeals, refusals | no audit row on a refusal = defect (ADR-012 D6 `:87`) | C10 carriers (`platform_audit_log`; tenant `audit_log`) | backend-dev; trigger: build |
| `PlanCatalogLock` coverage for the `minor_safeguarding` inventory row (ADR-012 D8) | REJECT on keyset mismatch | lock test in CI + suite | backend-dev + backend-qa; trigger: ADR-012 amendment (D-9) + enforcement dispatch |
| Refusal copy shapes (D13; Q15 claims 1–11): refusals never name the rule fired; signup halt indistinguishable from any halt | un-sign-offfable copy blocks the surface | n/a | ui-ux-design (drafter) + product (owner); security sign-off; trigger: copy dispatch |
| D8 exclusions while flag is on (Option A only; no standing right; B1 holds nothing; tenant-scope; single-winner; refunds ungated) | each exclusion is independently failing-closed; a violation is a review-grade defect | per-row rows above | security (gatekeeper) + backend-lead (build); trigger: every PR touching the flag |

## Deferred

| # | Item | Owner | What it blocks | Trigger to revisit |
| --- | --- | --- | --- | --- |
| D-1 | **Age-floor VALUES** (band bounds; single-global vs per-jurisdiction) — closed-world absolute admit-at-floor is pinned (D10/R6-a); the numbers are not | product/legal | enrolment gate completeness; signup halt copy | product/legal ruling (signup-fields §7 `verify` items) |
| D-2 | **Retention/erasure window for minor data** + erasure-on-revocation vs statutory retention + what survives deletion | product/legal + TKT-180 lane | deletion semantics; guardian revocation completeness | ruling; TKT-180's retention dispatch |
| D-3 | **Counselling-vertical copy variant** — contingent on the vertical's disclosure ruling | product + ui-ux-design | copy spine completeness for the vertical | ADR-038 disclosure ruling recorded |
| D-4 | **Pricing** (R6/Q9) — rides the **tenant leg tenant catalog**; this ADR encodes no price/cadence/SKU | product (R-number lane) | any priced minor-safeguarding offering | product ruling |
| D-5 | **Household packs** (multi-guardian / multi-learner bundles) | product | v2 packaging | v2 product ruling |
| D-6 | **Provider-side minors at all** — out of v1 by construction (providers are full-capacity attested); any path needs explicit product/legal approval via the regulated-Independent + B2-admin route (TKT-103 class) | product/legal | provider-side participation | explicit product/legal approval |
| D-7 | **Option B / group construction for minors** — forbidden until TKT-182 closes (ADR-026 `:146`) | TKT-182 + ADR-026 lane | per-client POV for minors, any form | TKT-182 (pairwise-or-MLS) closes + ADR-026 follow-on decision recorded |
| D-8 | **Land the three 2026-11-12 memos in-tree** (packet Q1–Q19+R6; security memo; backend-lead memo) | architect (+ security, product) | citation integrity of this ADR; review-evidence reuse | promotion review loop (ahead of or during reviewer dispatch) |
| D-9 | **ADR-012 amendment pass**: `marketplace_consumers` → occupancy restatement **and** `minor_safeguarding` inventory row (tenant layer, `flag`) + matching Enforcement-surfaces rows | **architect** (ADR-012's own edit) | D2/D11 enforceability; `PlanCatalogLock` coverage | next ADR-012 amendment dispatch |
| D-10 | **`marketplace_consumers_per_month` retirement mechanics** — row restated to occupancy; the per-month meter row retired or re-scoped; D-8 of ADR-012 updated accordingly | architect + product | consistent envelope story (ADR-012 D-8) | ADR-012 amendment dispatch |
| D-11 | **Age-verification ladder** (self-declaration → guardian attestation → document check), incl. verified/trust-scale binding for the guardian (D12) | product/legal + security | D12 precision; document-check vendors (none selected) | product/legal ruling |
| D-12 | **The build** — `guardian_links` model+migration, flag read (admission + arming), arm-gate wiring, disable path, appeal binding, the two CI bars | backend-dev (+ backend-qa) | every ruling here live | user acceptance of this ADR + user dispatch ruling |
| D-13 | **ui-ux-design copy pass** on the minor-safeguarding surfaces (Q15 claims 1–11; ui-ux-design drafts, product owns, security signs off refusal shapes) | ui-ux-design | surfaces ship | dispatch after user acceptance |
| D-14 | **`marketplace_consumers` unit-of-measure (R6-c — WHO never HOW MANY)** — pinned as ruling here; the per-admission check mechanics land with D-9/D-12 | architect (with backend-dev) | consistent enforcement across admission surfaces | ADR-012 amendment + build dispatch |

## Ticket consequences

These are the edits/facts this ADR binds on named tickets. **The Supervisor propagates them; this ADR edits no ticket here.**

- **TKT-357** (this ADR's ticket, in-progress): carries the cut, the index row, and will carry the review rows; its ACs gate this ADR's lifecycle. No other lane edits it.
- **TKT-131** (done): its §7 proposal (`signup-fields.md:149-167`) becomes mechanism-of-record — no DOB; band attestation; parental-consent record; guardian = existing adult `users.id`; audit IDs-only — now **bound** by D3/D12 (was proposed). No edit owed to TKT-131; it stays `done`.
- **TKT-247** (appeal break-glass, draft): appeal obligations now B2-only, TTL-bounded, notify-on-filing-and-resolution (D7). TKT-247 remains the appeal artifact's owner; this ADR does not re-open its tradeoff; its acceptance scope is unchanged.
- **TKT-180** (retention lifecycle, open): the minor retention/erasure window consults TKT-180's lifecycle lane (D-2); no change to TKT-180's scope or interim (24h default-deny stands).
- **TKT-103a** (policy core, done): "verification never purchasable" carries into the minor path unchanged — no verification SKU exists anywhere in this flow (D8 exclusions; the guardian is verified, never verified-for-pay).
- **TKT-182** (pairwise-or-MLS, implied by ADR-026 `:146`): sole gate for any Option B/group future for minors (D8.7; D-7).
- **ADR-012** (reviewed): two amendments owed at the next pass — the inventory row (D-9) and the occupancy restatement (D-9/D-10/D-14); owner architect. This ADR does not edit ADR-012.
- **ADR-026** (accepted): no edit; Option A only reaffirmed (D8.7); consent-as-distribution-gating carried verbatim (D8.1).
- **signup-fields.md §7** (TKT-131, done): no edit by this ADR; §7's `verify` markers stand — values are product/legal's (D-1/D-11).

## Review rubric

Six criteria (`docs/adr/README.md` → *The review rubric and the round cap*), house scale `A+ · A · A− · B+ · B · B− · … · F`, floor **`B−`**. Each reviewer grades its own half; overall = lowest half grade. **Both reviewers PENDING — no grade is issued by this author.**

| Criterion | What must be true of this ADR |
| --- | --- |
| A — Context | every HEAD claim cited (C2–C10 re-measured 2026-11-12); the packet's absence is disclosed, not papered over; no ruling is re-derived |
| B — Goal | one goal, precisely: the 2026-11-12 minor-safeguarding ruling set, recorded as ruled, decided by nobody else |
| C — Substance | each rule reachable (seams named; not-built rows all carry owner+trigger) and expressible (every failure direction is a concrete refusal class) |
| D — Alternatives | every rejection carries date + reason; no reason-free row |
| E — Deferred | D-1…D-14 all carry owner, blocks and trigger; nothing implicit; the not-decided list (D14) is complete against pin 13 |
| F — Exposure | fail-closed throughout; the exposure windows that exist (no build at HEAD; verification ladder unspecified; flag hot-read) are stated, owned and triggered |

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| --- | --- | --- | --- |
| 2026-11-12 | architect (author, no grade) | **NOT YET REVIEWED — both halves owed** | Authored 2026-11-12 at draft. Owed reviews (full text, not delta): `security` (security half) and `backend-lead` (backend half); floor ≥B− per the house rubric; acceptance is the user's alone; `Status` stays `draft` through any number of rounds until the user accepts. The three input memos are not in-tree (see note); the reviewers re-derive from the packet or D-8 lands first — the Supervisor adjudicates. |
| 2026-11-12 | security | **REQUEST-CHANGES — security half, grade B− (house floor B−)** | EXPRESS ×2, MECHANIC ×1 — per-criterion (security half): A Context A− (HEAD anchors resolve 2026-11-12: consent.go :141/:191/:230/:332; ADR-012 pin 14 :58, pin 12 :107, D4 :81-83, D7.5 :137; ADR-026 :143/:146; security.md :77-84; ADR-025 :25; ADR-007 :494-501/:831-834; ADR-030 :488/:701; memo absence disclosed, D-8 owns landing — one citation defect: the Ticket-consequences row carries TKT-103a under "D8 exclusions" but D8's seven rows do not carry verification-never-purchasable); B Goal A (one goal, precisely carried — the 2026-11-12 ruling set as ruled); C Substance B (EXPRESS: stuck-open — flag enabled with the verification step unruled/unbuilt/unprobed — has no rule and no seam; EXPRESS: the multi-guardian arity of "a live guardian grant" (D4/D3/R6-b) is unspecified — AND vs OR unstated); D Alternatives A (14 dated, reasoned rows incl. counter-sign veto, per-session step-up, dual authority, billing-appeals-to-flag); E Deferred B (D-1…D-14 all carry owner/blocks/trigger; no row owns the enabled-but-unprobed window; the packet-carried stuck-open ruling is uncited); F Exposure B (fail-closed stated everywhere except that one window — it is unstated, not opened); half grade B−. Security questions: Q1 D4 arm-gate is refuse-then-notice, fail-closed on the enumerated ambiguity classes (unreadable grant, absent/expired confirmation, flag off, double-confirm), copy-bar oracle resistance per D13 sign-off — sound; Q2 D8 mostly complete — missing the TKT-103a money-path exclusion (fix-set item 2); Q3/Q8 D5/D6 effective-immediately and disable-mid-flight fail-closed and consistent — but the stuck-open window (flag on + verification step unprobed) is NOT addressed anywhere in the ADR; Q4 appeal no-precondition stance sound (counter-sign would hand the gated party a veto; ADR-012 pin 14) — no oracle leaks (filing uniform for every participant; flag never read for admission); B2-absent ⇒ TTL expiry is disclosed, never B1, not a gate; Q5 D12 internally consistent (users.id link, no DOB, IDs/versions/hashes only, mask-only reads, tenant sole authority, platform no read path beyond its own PII-free platform_audit_log rows); Q6 copy-spine binding-but-deferred is the right posture — claims land with D-8, surfaces gated on security sign-off at copy dispatch (a human gate, not CI — acceptable for copy; "cannot-claim" enforceable only there); Q7 per-learner nesting sound, sibling withdrawal surgical — misses multi-guardian-per-learner arity and guardian-account-termination cascade (implied by fail-closed read, not stated). Bounded fix set: (1) add the stuck-open rule — while the verification step is unruled (D-11) or unbuilt/unprobed, B-class admission and the arm path refuse; amend D5/D12/D6 and add one Enforcement-surfaces row; (2) carry TKT-103a verification-never-purchasable into D8 as row 8, or fix the Ticket-consequences cite to not claim D8; (3) pin the multi-guardian arity in D4/R6-b to the packet's ruling, or record it as a routed-to-user ruling with a Deferred row. Rulings routed to the user are verbatim in the 2026-11-12 session section. Memos land via D-8 — no memo may contradict these pins without an amendment in the promotion loop. |
| 2026-11-12 | backend-lead | **PENDING** | — |

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-11-12 | **Bucket B is tenant-opt-in, entitlement-shaped, per-marketplace, off-by-default; B2 enables; never B1; the platform never mandates; appeal never entitlement-gated; fail-closed refuse-then-notice** | The user's 2026-11-12 ruling (packet Bucket B framing): the marketplace's minors are the tenant's responsibility and the tenant's sovereign act to assume; the platform sells the capability, it does not impose it. B1 adjudication would void the two-MoR split and the tenant-isolated-identity record (`ADR-029:166-172`; `ADR-025:25`) | Platform-mandated default (rejected: inverts sovereignty; unsellable white-label; D1 Alternatives). B1-adjudicated appeals (rejected: standing decryption right by another name; `security.md:77-84`) |
| 2026-11-12 | **The flag is `minor_safeguarding` — tenant layer, `flag` class, D7.5-shaped; this ADR pins name+seam only** | The user's ruling (packet; ADR-012 D7.5 `ADR-012:137`): one inventory, one lock, one keyset. The row lands by amendment (D-9); copying the row here forks `PlanCatalogLock` | Platform-layer flag (rejected: per-marketplace opt-in is the ruling, not a platform capability). A second inventory here (rejected: two keysets drift; ADR-012 D8) |
| 2026-11-12 | **The guardian-link carrier is net-new tenant-template `tenant_{slug}.guardian_links`, written in the enrollment-triple transaction; Go-first with TenantModels() + migrate diff, same commit** | User ruling (product Q1) + backend-lead buildability ruling (2026-11-12 memo): the triple's tenant-side write (`enrollment.go:30,:45`) is the only place the two facts come into being together; riding it makes half-state unrepresentable. Go-first is the standing migration rule (`migration-policy.md §1`) | Public-schema carrier (rejected: breaks ADR-025 §1 isolation). Async/post-activation grant write (rejected: window of admitted-minor-without-guardian = permanent fail-closed at the arm gate; the D4 bar would red forever) |
| 2026-11-12 | **No per-session guardian step-up; recording arms only with a live enrollment-bound grant + subject's per-artifact confirmation bound to `session_id`; `recordingconsent` stays the single authority** | User ruling (security memo, seam-bound): the enrollment-bound grant is the guardian's maximum authority; the subject's per-artifact confirmation is bound to `session_id` so it cannot be replayed across sessions. Two authorities fork the verdict (`ADR-026:143`; ADR-012 pin 12 `:107`; TKT-180) | Per-session prompts (rejected: approve-by-reflex; D4 Alternatives). A minor-mode consent receipt store (rejected: dual authority; C4) |
| 2026-11-12 | **The enable/disable toggle is effective immediately in both directions; no next-cycle window; disable ⇒ NEW B-class admissions refused instantly; live sessions complete; no retroactive un-booking** | User ruling (toggle semantics; backend-lead memo): an entitlement switch that takes a cycle to flip is a lie in both directions; live sessions completing is the only non-unsafe disable mid-flight | Next-cycle window (rejected: D5 Alternatives — both directions lie). Terminate-live-on-disable (rejected: stranding a minor is a safeguarding failure itself; D6) |
| 2026-11-12 | **Disable-mid-flight sharpening: arm refused after disable; live sessions complete; one shared fail-closed flag read for admission + arming** | Backend-lead sharpening (2026-11-12 memo), adopted verbatim: a disable that leaves the arm path open is a lie; a disable that kills live minors is a harm; the single shared read makes "admission off / arming on" unrepresentable | Two independent flag reads (rejected: split-brain admission/arm; D6). Disable = kill live sessions (rejected: safeguarding harm) |
| 2026-11-12 | **Appeal: any participant; no entitlement gate; no counter-sign precondition; guardian may file in the learner's name/for learner's benefit; B2-only; TTL-bounded; notified on filing and resolution** | User ruling (appeal contract; security memo): appeal is the surface where safeguarding is structurally incapable of discriminating against the party it protects. Never B1 (`TKT-247`; ADR-012 pin 14 `:58`); durable notifications per ADR-030 D5/D9 (`ADR-030:488,:701`) | Counter-sign precondition (rejected: gate-side veto). B1 adjudication (rejected: standing right by another name). Appeal gated by live grant (rejected: the appealed-against party could withdraw consent and silence the appeal) |
| 2026-11-12 | **Un-loosenable exclusions while the flag is on: distribution-gating-not-crypto; no standing decryption right; B1 holds nothing; tenant-scope verification stays tenant-scoped; single-winner slots; refund tiers ungated; Option A only (no Option B/group for minors until TKT-182)** | User ruling (security memo): every exclusion is a door that converts safeguarding into surveillance if cracked. Option A only until pairwise/MLS resolves (`ADR-026:146`; `ADR-007:831-834,:494-501`; `security.md:77-84`) | Loosening any D8 row "for the minor case" (rejected: the exclusions exist precisely because minors tempt carve-outs) |
| 2026-11-12 | **Two non-loosenable CI bars: `TestRecorderNeverArmsWithoutLiveGuardianGrant` (`internal/recordingconsent`; backend-qa suite; backend-dev seam; security sign-off) and `TestActivationRequiresConsentRowInSameTransaction` (new package)** | User ruling (security memo, negative-bar location): fail-closed must be a fact of the build, not a posture of the prose; these are the two bars that make the D3/D4 invariants test-visible and red-gating | Review-time checklists (rejected: checklists drift); a single combined bar (rejected: two invariants, two homes, two owners) |
| 2026-11-12 | **R6 allocation invariants: R6-a closed-world absolute admit-at-floor; R6-b custodial chains nest per learner, never coalesce, withdrawal kills that learner's grant only; R6-c Bucket B allocates WHO never HOW MANY — same occupancy cap, no free seats** | User ruling (packet R6-a/b/c): capacity is a scarcity the platform prices; B grants admission class, never admission count; per-learner nesting is what makes withdrawal surgical (sibling grants untouched) | Household-shared grant graph (rejected: withdrawal would kill the household; zero-knowledge of sibling isolation broken). B-exempt seats (rejected: minors as quota arbitrage) |
| 2026-11-12 | **`marketplace_consumers` semantics widened to occupancy at admission; ADR-012's per-month row is drift; restatement owned by architect at the next ADR-012 amendment pass (not this ADR)** | User ruling (backend-lead recommendation, adopted by product P2 — `docs/sessions/2026-11-12.md:946`); ADR-012 `:104,:157,:215` bind `marketplace_consumers_per_month` at HEAD and mis-state the ruling. This ADR pins the drift, not the fix — `ADR-012` is not this ADR's to edit | Restating the row here (rejected: ADR-012's own edit, architect-owned; scope discipline). Keeping per-month (rejected: leaks and frozen undercounts; D11 Alternatives) |
| 2026-11-12 | **PII posture: guardian link by `users.id`; no DOB anywhere; audits carry IDs/versions/hashes only; mask-only reads; tenant sole authority (ADR-025 §1); the platform holds NO read path** | User ruling (persona coverage; security memo): the link is the re-identification record per tenant; every field that is not an ID is liability with no enforcement value; the two-MoR split forbids a platform read path even in principle | Email-as-identity linkage (rejected: high-sensitivity plaintext index; ADR-025 §2 unlinkability breach). DOB at signup (rejected: new PII surface the doc exists to avoid — TKT-131/signup-fields §7) |
| 2026-11-12 | **The copy contract is product's Q15 claims 1–11, binding; ui-ux-design drafts, product owns, security signs off refusal shapes** | User ruling (packet Q15): refusal copy is the oracle surface; every word the rule doesn't require is a probe; the owner of the product's claims is the owner of the copy. This ADR does not paraphrase the claims — they land in-tree with D-8 and are incorporated by reference | ui-ux-design drafting free-hand copy (rejected: freelance oracles). Security-only copy ownership (rejected: security owns sign-off, not wording) |
| 2026-11-12 | **Not decided here: age-floor values; retention/erasure window; provider-side minors; counselling-vertical copy variant (contingent); pricing (R6/Q9, tenant-leg catalog); household packs (v2); Option B (TKT-182); `marketplace_consumers` unit (R6-c restated by D-14); the `marketplace_consumers_per_month` restatement (ADR-012 amendment owns)** | User directive (2026-11-12): the not-determined list is part of the ruling; deciding any of these here fabricates product/legal authority and fails review criterion C/E | Deciding the floor "as a reasonable default" (rejected: invented compliance posture; TKT-131 ships `verify`, never asserted) |
| 2026-11-12 | **Status stays `draft`; Review record carries two PENDING rows; no grade issued; acceptance is the user's alone** | User directive (dispatch pin): both reviewers pending; the loop's value is the read, and pre-grading pre-satisfies a gate that does not exist yet for this ADR | Marking `reviewed` on landing (rejected: no agent sets `reviewed`/`accepted`; house rule) |
| 2026-11-12 | **The three input memos are cited as `(not yet in-tree)` with pins carried verbatim; memo-landing is Deferred D-8, owner architect** | Honest citation over complete-looking citation (this session measured their absence in the tree); invented file:line is the exact false-carrier class the review loop exists to catch | Blocking the cut until memos land (rejected: the pack is locked; delay serves nobody). Paraphrase presented as quote (rejected: drift) |

## References

- `docs/adr/ADR-012-premium-feature-gating.md` — D7.2 tenant layer `:118`; D7.5 extensibility `:137`; D7.1 `marketplace_consumers` row `:104`; Enforcement-surfaces consumer-count row `:157`; D-8 `:215`; D7.2 `catalog_attestation` flag shape `:126`; appeal never gated pin 14 `:58`; D4 mask-only `:81-83`; D6 audit `:87`; pin 5/pin 12 recording consent `:49,:107`; D8 `PlanCatalogLock` `:139-141`. Read for the D7.5 grammar this ADR incorporates by reference; **this ADR does not edit ADR-012** (D-9/D-10).
- `docs/adr/ADR-029-settlement-merchant-of-record.md` — D1 two-MoR `:166-172`; I1 `:174`; two-MoR is why B1 holds nothing and the tenant is sole authority for its marketplace.
- `docs/adr/ADR-026-recording-key-hierarchy.md` — §8 consent is distribution gating `:143`; tier scope v1 = Option A only `:146`; the arm gate rides this distribution-gating rule, never a crypto one.
- `docs/adr/ADR-007-booking-scheduling-engine.md` — §5.1 refund tiers `:494-501` (ungated for minors, D8.6); Amendment 2026-10-04 single-winner slot invariant `:831-834` (D8.5); single-winner store guarantee `apps/core/internal/booking/bun_store.go:861-876`.
- `docs/adr/ADR-025-tenant-isolated-identity.md` — §1 Hybrid identity scope `:25` (tenant sole authority; the platform holds no read path, D12); §2 observational unlinkability (same file).
- `docs/adr/ADR-030-notification-subsystem.md` — D5 failure semantics (fail-closed at the notice) `:488`; D9 no-silent-loss `:701`; D10 consent `:783`. The appeal's durable notifications on filing and resolution ride this surface (D7).
- `docs/adr/ADR-038-vertical-policy-subject.md` — vertical-policy subject; the counselling-vertical copy variant is contingent on this ADR's vertical disclosure ruling (D13/D-3); nothing here is re-ruled against it.
- `docs/tickets/TKT-180-retention-lifecycle-owner.md` — `recordingconsent` 24h default-deny interim; the lifecycle deleter/reconciler; authorize-playback single gate; this ADR's arm gate composes with it, never replaces it.
- `docs/tickets/TKT-247-recording-appeal-break-glass.md` (draft) — the appeal artifact's owner; any-participant reachability; B2-queued adjudication with TTL expiry; this ADR binds the B-context obligations (B2-only, TTL, notify on filing+resolution, guardian may file in the learner's name) without closing or amending it.
- `docs/tickets/TKT-131-signup-pii-age-brackets.md` (done) — §7 mechanism: band self-declaration, no DOB, parental-consent record, IDs-only audit, `pending_approval` idiom; `signup-fields.md §7` `:149-167` is that mechanism; this ADR binds rulings on top of it.
- `docs/tickets/TKT-103a-policy-core.md` (done) — verification required by default for regulated verticals; verification never purchasable; carried into this ADR's exclusions unchanged (D8).
- `docs/architecture/signup-fields.md` — §7 age-bracket collection approach `:149-167` (TKT-131; TKT-131's own decision log supersedes any loose reading here).
- `docs/architecture/session-recording.md` — Option A host-mediated `:71`; two-tier table `:21-28`; consent manager §5.5 `:375`.
- `docs/architecture/security.md` — §5 disclosure rule `:77-84` (no standing decryption right; no break-glass); §2 trust boundaries; §4 threat-model risks `:57-75`.
- `docs/architecture/tenancy-data.md` — §5 data classification `:79`; §8 disclosure across lifecycle `:122`; **note: no `R6-a/b/c` text exists in this file at HEAD — the R6 rulings are packet-carried (re-anchored here, 2026-11-12: "packet-carried; no file:line exists").**
- `docs/architecture/migration-policy.md` — §1 Go-first: Bun model → `TenantModels()` → `migrate diff` SQL → same commit; binds D3's carrier.
- `docs/tickets/TKT-357-minor-safeguarding-adr-draft.md` — this ADR's ticket; the not-decided list and ACs live there too.
- `docs/sessions/2026-11-12.md` — `:944-961` (the ADR-012 ruling pack, P1–P6/R1–R6, sibling context; `:946` occupancy ruling).
- `docs/adr/README.md` — the review rubric and the `architecture`-tag routing; reason this ADR carries no `architecture` tag.
- `apps/core/internal/recordingconsent/consent.go` — `CreatePrompt :191`, `ApplyDecision :230`, `DecidePlayback :141`, `AuthorizePlayback :332` — the single authority this ADR arms through (D4).
- `apps/core/internal/authz/enrollment.go` — triple tenant-side write `:30,:45` — D3's transaction.
- `apps/core/migrations/000001_init.up.sql:152` — `tenant_template.consumers` (sibling shape for D3's carrier). `000025_tenant_identity.up.sql:99-111` — `tenant_template.memberships` (the template for the new model). `000019_platform_audit_log.up.sql` — platform audit carrier (C10).
- `docs/adr/ADR-012-premium-feature-gating.md` D-8 and `marketplace_consumers_per_month` — the drift pinned by D11; re-anchored here 2026-11-12 (no line moved; the row still binds the per-month meter — the defect is semantic, not positional).
