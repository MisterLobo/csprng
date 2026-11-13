<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->
# ADR-043a — Minor/guardian PII inventory (lettered sibling of ADR-043): the closed v1 inventory of personal information the minor/guardian path may collect

- **Status:** proposed
- **Tags:** backend, security — max 3; no `architecture` tag. The author is the architect; the `architecture` tag would self-route structural review to the author (ADR-012's recorded reasoning, `docs/tickets/TKT-355-entitlement-matrix-adr-rescope.md`; ADR-012a carries the same recorded reason — this ADR carries no structural ruling, and a structural tag would self-route). `backend` routes `backend-lead`; `security` routes `security`. Both review the whole text; the user accepts.
- **Date:** 2026-11-13
- **Linked ticket:** `docs/tickets/TKT-359-minor-guardian-pii-inventory-adr.md`
- **Author:** architect · **Reviewers:** `security` + `backend-lead` — **both full re-reads owed; neither has read this text.** This ADR is a draft; acceptance is the user's alone; no agent flips `reviewed` or `accepted`.
- **Parent ADR:** `docs/adr/ADR-043-minor-safeguarding-mode.md` — this ADR **amends, never supersedes** it; every binding constraint above it (D3 guardian_links carrier, D12 PII posture, D13 copy spine, D14 not-decided list) is carried by citation, never rewritten. ADR-043's acceptance is not jiggled by anything here and remains the user's alone.

> **Input-availability note (2026-11-13, recorded at authoring; DOB correction folded same day):** the rulings this ADR carries are in-session user rulings of 2026-11-13 (recorded in `docs/tickets/TKT-359-minor-guardian-pii-inventory-adr.md` Background and Decision log, and at the user's direction). The 2026-11-12 packet is in-tree (`docs/architecture/minor-safeguarding-ruling-packet-2026-11-12.md`) and was read for this cut; `docs/architecture/signup-fields.md` is **NON-BINDING INPUT ONLY** (user ruling 2026-11-13 — it is a research doc; never an authority; cited as input, never as binding); `TKT-131` is done-work mechanism grain, not a ruling; ADR-043 is carried as the parent and is cited, never re-derived. **2026-11-13 correction (user, this session):** the no-DOB ruling is **not settled law** — on 2026-11-13 the user asked *"why forbid DOB is there ADR that rules this"*; the only binding source for no-DOB at HEAD is ADR-043 D12 (and its D3 grant text), and ADR-043 D12 is **under explicit user review as of 2026-11-13**. This ADR therefore pins no-DOB as a **present constraint of a reviewed-but-not-accepted parent, under review** — explicitly not as a closed question — and carries an OPEN Deferred row (D-5, owner **user**) for it. See D2 and the Decision log.

## Purpose

This ADR pins — as reviewed text, never as architect invention — the **closed inventory of personal information the minor/guardian path may collect at v1**, the binding negative list, the fail-closed entry rule for any new class, and the minimization/necessity reasoning per row. It exists now because the minor-safeguarding design (ADR-043) authorises a data path that does not exist at HEAD and that no surface should be free to invent fields for at build time; the inventory must fail closed at the seam, not fail open in a build checklist. It amends, never supersedes, ADR-043, and it authorises **nothing** until the user accepts it — the enforcement rows are marked not-built-at-HEAD by construction.

## Audience

- **architect:** owns this ADR; owns the per-row attribution, the not-decided list, and the entry-rule discipline (D3).
- **security:** reviews the `security` half — the fail-closed entry rule, the negative list posture, the mask-only render discipline, the notification content minimization (D6), the audit payload class.
- **backend-lead:** reviews the `backend` half — buildability of every inventory row at D-12, the guardian_links carrier's shape at HEAD (net-new), the consent-receipt seam's HEAD state, the enforcement-surfaces table's honesty.
- **backend-dev:** implementer of the D-12 build — every row here is a contract it consumes; reject-at-the-edge is its default posture.
- **database-lead:** the `tenant_{slug}.guardian_links` model and migration (Go-first, same commit as model registration) — ADR-043 D3.
- **frontend-lead:** mask-only reads; no D1 class renders raw anywhere.
- **product:** owns every Deferred row (D-1…D-5) — values, the D-11 ladder artifacts, the D-2 retention lane, the DOB re-ruling. **Not dispatched by this ADR.**
- **project-manager:** owns the ticket index row; the ADR index row lands on promotion.
- **ui-ux-design:** drafts the ceremony surfaces; every render of a D1 class is mask-only (D5).

## Context

Facts only. Measured at HEAD 2026-11-13 or cited to a record that was.

### C1 — Nothing minor-related exists at HEAD (re-measured 2026-11-13)

`rg -i guardian apps/` → **zero hits** (re-measured for this cut; ADR-043 C2 recorded the same at 2026-11-12). No `guardian_links` table, no `minor_safeguarding` flag, no band attestation, no B-class admission path exists anywhere in `apps/core`. `signup-fields.md §7` (`docs/architecture/signup-fields.md:149-167`) is the only artifact that shapes minor handling at all — a proposal with `verify` markers (TKT-131, done), non-binding input only per the 2026-11-13 user ruling. **This ADR binds an inventory on top of ADR-043; it does not re-derive or re-rule ADR-043.**

### C2 — The ordinary consumer-account shape at HEAD (measured)

- `tenant.consumers` (`apps/core/internal/models/tenant.go:309-327`): `id` (uuid), `user_id` (uuid, unique, logical-only), `display_name` (text, notnull), `status` (text), `created_at`, `updated_at` — **no email, no gender, no preference columns**. Migration `000001_init.up.sql:152-157` carries the same four business columns.
- `public.users` (`apps/core/internal/models/membership.go:93-101`): `id`, `email_lookup`, `encrypted_email`, `created_at`, `updated_at` — the plaintext `email` column was dropped by `000014` and the frozen five-column allowlist is enforced by `anchor_test.go:37-43`. Plaintext email exists only at the SMTP socket (ADR-030 D3, `docs/adr/ADR-030-notification-subsystem.md:190-193`, `:186`).
- `tenant.users` (`apps/core/internal/models/tenant_identity.go:119-165`): `id`, `wrapped_crk`, `created_at`, `updated_at`, plus the L1 identity-row crypto bytea columns — **no address column, no `display_name` at HEAD** (ADR-030's 2026-10-06 pin recorded `id, display_name, wrapped_crk, two timestamps` at `:113-121` of that file; the HEAD shape as measured 2026-11-13 carries no `display_name`; the discrepancy is recorded here honestly rather than silently inherited).
- **`gender` does not exist anywhere at HEAD.** Greps across `apps/` find `gender` only as a search-token literal in `apps/core/internal/booking/saga_test.go:216` (a PII-scrubbing allowlist test fixture, not a profile field) and in unrelated files. There is no gender column, no gender field, no gender enum in any model, migration or web surface.
- **No consumer-preference column exists anywhere at HEAD.** No Bun-model column, migration, or web/gateway source carries any consumer-preference class; the enrich-graph `Preference` vertex exists schema-side (`apps/core/internal/graph/schema.go:44-54`) with demo/probe-only writers (`cmd/graphlive/main.go:125-127`). `docs/adr/ADR-034-client-state-architecture.md` is the client-state ADR (TanStack Query / bounded Zustand); it carries **no consumer-preference seam** (grep `preference|timezone|notification` in `ADR-034` → one incidental D10 reference, no seam). The "standard preference classes" the 2026-11-13 ruling names (timezone / notification preferences / discourse-type preferences) are therefore **not present at HEAD** and land only at the D-12 build with this ADR's D1 row (c) as their contract — never added at schema-build time by this ADR.

### C3 — The consent-receipt shape at HEAD (measured)

`apps/core/internal/models/recording_consent.go` — `RecordingArtifact` (`:60`): `id`, `session_id` (uuid, logical reference), `participant_sub` (tenant-local `sub`, never a global id), `consent_status` (closed vocabulary `pending|granted|declined|withdrawn`), `consented_at`, `consent_expires_at`, `consent_seq` (BIGSERIAL insert-order key, `:88-90`). It carries **no `policy_version`** and **no hash column** at HEAD — those are owed by the D-12 build's receipt shape per D1 row (e) of this ADR. The 24h default-deny interim is in force (`000022_recording_consent.up.sql`; TKT-180).

### C4 — The audit carriers at HEAD (measured)

- Tenant leg: `apps/core/internal/audit/logger.go` — `AuditRecord` (`:70-88`): `version`, `action`, `actor_type`, `actor_id`, `actor_ip_hash` (SHA-256 + salt, **never raw IP**, `:44`), `session_id`, `resource_type`, `resource_id`, `outcome`, `failure_reason`, `envelope_hash`, `rubric_version`, `stage`, `metadata` (jsonb). IDs/versions/hashes only by construction; a raw value in `metadata` is a defect this ADR forbids for this path (D5).
- Platform leg: `apps/core/internal/audit/platform_logger.go` — `PlatformAuditLogger.Log(ctx, action, actor, resource, opts ...Option)` (`:64`), single-transaction insert into `public.platform_audit_log` / `public.platform_audit_log_outbox` (migration `000019_platform_audit_log.up.sql` present at HEAD; `000015_audit_log.up.sql`). Carrier verification: ADR-043 C10 (`docs/adr/ADR-043-minor-safeguarding-mode.md:72-74`).
- No audit row exists at HEAD for any minor-path class (C1) — the inventory's audit obligations are build obligations.

### C5 — Notification carriers at HEAD (measured)

- The email channel is the only channel with landed code and a specified sender contract (`Journey EmailSender`, `apps/core/internal/journey/email.go:53-54`; ADR-030 D2, `:145-184`; plaintext email exists only at the SMTP socket — ADR-030 D3 `:186-192`).
- **No MVP notification has a resolvable recipient at HEAD** — `tenant_{tid}.users` carries no sealed address, and `public.users` is reachable only by a blind index that cannot be computed from a `sub` (ADR-030 D3 ruling, `:190-193`).
- **No `notices` table, no contact-channel table, no in-app notice store exists at HEAD** (grep `notices|contact_channel|guardian_contact` across `apps/` and `apps/core/migrations/` → no hits; ADR-030 D2: in-app notice store "deferred — no table, no route, no UI", `:150-152`). `guardian_contact_channels` is named as a non-existent artifact in the 2026-11-12 packet's honesty notes (`minor-safeguarding-ruling-packet-2026-11-12.md:162`).
- ADR-030 D5 (fail-closed at the notice, `:488`), D9 (no-silent-loss observability, `:701`), D10 (consent gates the promotional class only, `:783`) — the carrier constraints the ward-notice payload class binds to (D6).

## Decision

Numbering note: D1–D7 are **fresh numbers**; nothing is renumbered, nothing is reused, and no ADR-043 number is touched. Each decision carries its attribution; none is an architect original. Entry semantics everywhere below: **reject-at-the-edge** — an input outside this inventory is refused, never silently admitted, and never derived from guardian inference.

**D1 — The closed v1 inventory. These are the ONLY personal-information classes the minor/guardian path may collect at v1, enumerated field-by-field. (User ruling 2026-11-13.)**

| # | Field / class | Layer · surface | Owner (v1 build) | Shape / kls-shape |
|---|---|---|---|---|
| (a) | **Band attestation enum** — closed vocabulary `A` \| `B` \| `C` (per ADR-043 D10/R6-a, `docs/adr/ADR-043-minor-safeguarding-mode.md:169-177`; R6-a packet ruling `minor-safeguarding-ruling-packet-2026-11-12.md:152`); **plus** `attested_at` timestamp and `policy_version`. No unlisted bracket exists; closed world. | tenant · enrolment attestation write (enrollment-triple transaction, ADR-043 D3 `:97-106`) | backend-dev (build); database-lead (carrier) | closed enum — kls = `{A, B, C}`; timestamp; policy_version string |
| (b) | **Ordinary consumer-account fields** the standard consumer signup already persists — `email` (sealed: `public.users.encrypted_email` + `email_lookup`, `membership.go:96-97`; never plaintext at rest) and `display_name` (`tenant.consumers.display_name`, `tenant.go:323`; also `providers.display_name`). Honest HEAD note: `gender` and every preference class are absent at HEAD (C2) — nothing is claimed present that is not. | platform anchor (email, sealed) · tenant party row (display_name) | existing owner: auth/journey lanes (unchanged); the minor path rides them unchanged — it adds nothing | sealed bytea + blind-index tag · notnull text |
| (c) | **Optional class only — cosmetic ordinary-consumer-profile fields**: `gender` (**optional; any gender value; never required; never gates** — a required gender is rejected, user ruling 2026-11-13) and the existing-consumer-profile preference classes (timezone; notification preferences; discourse-type preferences). **Nothing is added at schema-build time by this ADR** — the preference classes are **not present at HEAD** (C2 measured) and land only at the D-12 build with this row as their contract, riding the standard consumer-profile preference classes when those exist; ADR-034 carries no consumer-preference seam (C2). | tenant · consumer-profile surface (D-12 build obligation) | backend-dev (D-12 build); product (values, if any — none here) | free-text gender (optional, never constrained by this ADR) · preference values ride the standard preference classes when built |
| (d) | **`tenant_{slug}.guardian_links` record** (ADR-043 D3 `:97-106`): `guardian_user_id`, `ward_user_id` — UUIDs, never email-as-identity — **each enumerated separately-revocable grant scope**: (i) account existence; (ii) booking into allowed supply; (iii) in-session messaging; (iv) L1-artifact creation co-consent **default OFF**; plus `consented_at`, `policy_version`, **expiry**. Net-new tenant-template table at the D-12 build; **not present at HEAD** (C1). | tenant · enrollment-triple transaction (ADR-043 D3 atomicity) | database-lead (model + migration) · backend-dev (seam) | fixed column set; enumerated grant scope = closed set {i, ii, iii, iv}; `consented_at timestamptz`; `policy_version text`; `expiry timestamptz` |
| (e) | **Consent receipts and per-artefact confirmations** (guardian-link consent; recording per-artefact confirmation bound to `session_id`): record IDs, `session_id` binding, `consented_at`, `policy_version`, expiry, hashes. HEAD anchor: `recording_artifacts` (C3 — exists; `consent_status` closed vocabulary; **no `policy_version`, no hash column at HEAD** — both are D-12 build obligations of this row, not HEAD facts). | tenant · recordingconsent single authority (ADR-043 D4; ADR-026 §8 `:143`) | backend-dev (seam) + backend-qa (suite) | `uuid` IDs; `uuid session_id`; `timestamptz consented_at`; `text policy_version`; expiry; hash (sha-256 class) — never a value |
| (f) | **Guardian-notification delivery channels for notices** (ADR-030 carrier constraints; **mask-only**): the guardian's delivery address is used by the notification carrier at send time and is never copied into any ward record; at HEAD no resolvable recipient exists (C5) and the email channel is the only landed one (ADR-030 D2/D3). Plaintext exists only at the SMTP socket; logs/counters carry `kid` + scope labels only (ADR-030 D9 `:701`). | platform anchor (sealed) → SMTP socket · notification carrier | existing notification lane (ADR-030); the minor path adds no channel and no column | sealed bytea; mask-only in every render/log |
| (g) | **Audit payloads** (IDs/versions/hashes only — ADR-043 D12; ADR-026 §8 distribution-gating): every audit row on this path carries IDs, `policy_version`, hashes — never names, emails, tokens, transcript content, or a birth-adjacent field (C4). | tenant `audit_log` · platform `platform_audit_log` | backend-dev (writes); both carriers exist at HEAD (C4) | canonical-JSON `AuditRecord` class (`logger.go:70-88`): `version`, `action`, `actor_type`, `actor_id?`, `actor_ip_hash?` (SHA-256+salt, never raw IP), `session_id?`, `resource_type`, `resource_id`, `outcome`, `failure_reason?`, `envelope_hash?`, `metadata` (jsonb — this path adds IDs/versions/hashes only) |

**D2 — The negative list (binding). (User ruling 2026-11-13; DOB posture corrected in-session 2026-11-13.)**

None of the following may be collected, stored, indexed, rendered or audited on the minor/guardian path at v1, under any surface, any tenant configuration, or any amendment that does not re-rule this section by name:

1. **No DOB — as ADR-043 D12 stands today, under review (2026-11-13).** ADR-043 D12's pin (`docs/adr/ADR-043-minor-safeguarding-mode.md:188` — "**No DOB** is collected, stored, indexed or audited anywhere in this flow — bracket self-declaration only"; and `:104` D3 guardian precondition) is **in force at HEAD today** — it is the only binding source for no-DOB at HEAD; `signup-fields.md` is non-binding input; the 2026-11-12 packet carries no DOB sub-rule. **It is under explicit user review as of 2026-11-13** (user, this session: *"why forbid DOB is there ADR that rules this"*) — no-DOB is **not settled law** beyond ADR-043 D12-as-reviewed and this section. The entry path for a DOB field is: **amendment to this ADR + ADR-043's D12 amendment pass + explicit user re-ruling + product/legal legal-basis ruling** (the D-11 verification-ladder lane, or a bespoke amendment — D3). A DOB field added without that amendment is reject-at-the-edge like any other unlisted field. See Deferred **D-5 (OPEN, owner user)**.
2. **No exact age** — bracket only, same posture as row 1: the bracket enum (D1(a)) is the only age-adjacent datum; exact age, birth-date-derived values, and "age in years" fields are reject-at-the-edge. If row 1's review re-rules DOB in, exact age remains out unless the same amendment says so explicitly.
3. **No relationship free-text** — the guardian→ward relationship is carried by the link's enumerated grant scope (D1(d)) and the enrolment ceremony; no "mother/father/guardian" free-text field exists anywhere on this path.
4. **No geolocation** — no IP-derived precise location, no GPS, no address field of any kind enters a minor-path record (coarse IP-hash handling rides the standard audit actor-IP discipline, C4 — never a location).
5. **No camera/document artifacts at v1** — no ID capture, no document upload, no liveness artifacts. The verification ladder's artifact classes are D-11's lane and enter only by that lane's amendment (D3; Deferred D-1).
6. **No guardian PII copied into any ward record — notices-only.** The ward's own record never carries `guardian_user_id`-derived display names, emails, phone numbers or delivery addresses; guardian contact channels are the delivery path for ward notices via the ADR-030 carrier and render mask-only (D1(f), D6). The guardian link stays UUID-bound (`users.id`), never email-as-identity (ADR-043 D12).
7. **No field outside D1** — anything not enumerated in D1 is reject-at-the-edge, never silently admitted; reject-at-the-edge input is never derived from guardian inference.

**D3 — The entry rule (fail-closed). (User ruling 2026-11-13.)**

A new PII class enters this inventory **only** by amendment to this ADR that names (i) its reviewers for the amendment's own loop and (ii) its trigger row:

- **D-11 lane** (verification-ladder artifacts — document/ID class bits): amendment naming **product/legal + security**, triggered by the product/legal verification-ladder ruling (ADR-043 D-11).
- **D-2 lane** (retention-adjacent classes): amendment naming **product/legal + the TKT-180 lane**, triggered by the retention/erasure ruling.
- **Anything else**: a bespoke amendment naming its own reviewers (at minimum `security` + `backend-lead`) and its trigger — owner-named, trigger-named, never silent.

Admission without that amendment = a missing row = **refuse-at-edge**. The reject-at-the-edge path never admits a field "because the guardian's account has it", "because the tenant wants it", or "because the parent ceremony collected it for another purpose" — reject-at-the-edge input is never derived from guardian inference.

**D4 — Minimization & necessity, one line per D1 class. (User ruling 2026-11-13.)**

- (a) Band attestation — **necessary** to enforce the closed-world admit-at-floor rule (ADR-043 R6-a) and nothing else; the bracket + timestamp + policy_version is the entire gating signal; collecting DOB/exact age would exceed it.
- (b) Email + display_name — **necessary** because the standard consumer account cannot function or receive notices without them; the minor path rides the ordinary account and needs no wider ordinary-profile copy.
- (c) Gender + preferences (optional) — **necessary for nothing the safeguarding purpose requires**; admitted solely as the ordinary consumer-profile cosmetic class so the minor path is not *less* functional than the ordinary account it rides; never required, never gates, never a safeguarding signal.
- (d) guardian_links — **necessary** because the entire minor/guardian mechanism is the enrollment-bound grant; without the link no guardian authority exists and nothing B-class may proceed (ADR-043 D3/D4).
- (e) Consent receipts — **necessary** because recording may never arm without a per-artefact confirmation bound to `session_id` (ADR-043 D4); the receipt is the only honest per-session signal and its IDs/hashes are the minimum record that proves it.
- (f) Delivery channels — **necessary** because durable notices to the guardian are load-bearing (ADR-043 D4/D7 — every grant/revoke notifies all linked guardians; appeal filed/resolved notifies); the address is used at the SMTP socket and never persists on this path's records.
- (g) Audit payloads — **necessary** because every refuse/allow on this path must be attributable without carrying content (ADR-043 D12; ADR-026 §8); IDs/versions/hashes are the minimum that makes the audit trail real.

**Verification-class proof (D8 family stays).** ADR-043 D8's un-loosenable exclusions (`docs/adr/ADR-043-minor-safeguarding-mode.md:148-159`) and D14's not-decided list are carried unchanged by this ADR and are **not re-ruled**: consent is distribution gating, never math; no standing decryption right; B1 holds nothing; tenant-scope verification stays tenant-scoped; single-winner slots; refund tiers ungated; Option A only; provider verification never purchasable. No D1 row widens any D8 row; any amendment that would is rejected at the D3 entry rule before it reaches review.

**D5 — Attribution, audit, and mask (reaffirmed and carried in one place). (User ruling 2026-11-13; reaffirms ADR-043 D12.)**

Every audit row on this path carries **`(tenant_id, ids, policy_version, verdict)`** with the reason class versioned (`policy_version` / `envelope_hash`-class version fields per the HEAD carriers, C4). **Hashes never values.** Every render of any D1 class at any surface is **mask-only** per the ADR-043 D12 discipline (`:186-194`; ADR-012 D4 `docs/adr/ADR-012-premium-feature-gating.md:81-83` — the `(tenant_id, feature, verdict)` tuple is the most an audit or log may say): no raw grant listing, no raw guardian link, no raw attestation, no email, no display_name, no gender value ever renders outside the enrolment ceremony surfaces themselves. **No raw D1 field value is ever logged or rendered outside the enrolment ceremony surfaces** — the ceremony is the only place the value exists in the clear, and even there it is masked on read-back.

**D6 — Notification content minimization. (User ruling 2026-11-13; carrier constraints ADR-030 D5/D9.)**

Ward notices and guardian notices carry the minimal content required to act (ADR-030 D5 `:488` fail-closed at the notice; D9 `:701` no-silent-loss):

- **No ward PII in notification payloads beyond an opaque id/mask** — no name, no email, no bracket, no booking detail beyond what the notice's purpose requires and the carrier contract allows.
- **The guardian notice payload names no bracket raw bits beyond `band attested: true`** — the guardian notice may state that a band attestation exists and is in force; it never carries `A`/`B`/`C`, never a birth-adjacent field, never an exact age. **Bracket values stay inside the enrolment record** (D1(a)); they are a render-gate class and never appear in any payload, log, or audit row.
- No template may embed a D1(b)/(c) value (email, display_name, gender, any preference) into a ward notice; the opaque-id/mask rule is absolute for the minor path. Templates ride the server-owned closed vocabulary (ADR-030 D6) and are product/security-signed at the copy dispatch (ADR-043 D13).

**D7 — Enforcement-surfaces table. Every surface → check → failure direction → audit hit → owner + build trigger. (User ruling 2026-11-13.)**

Every row is **not built at HEAD** and is named honestly as such; owner + trigger are binding on the D-12 dispatch. Audit hit names the HEAD carrier (C4) where one exists.

| Surface → check | Failure direction | Audit hit | Owner + build trigger |
| --- | --- | --- | --- |
| **Enrolment attestation write** (D1(a)): enum ∈ `{A,B,C}` closed-world; `attested_at` + `policy_version` present; written in the enrollment-triple transaction (ADR-043 D3) | refuse enrolment (fail-closed); no half-state — rollback leaves neither attestation nor triple | attestation allow/refuse rows, IDs only (tenant `audit_log`; platform leg if pre-schema) | backend-dev; trigger: D-12 build dispatch + ADR-043 acceptance |
| **`guardian_links` activation** (D1(d)): link/consent row must exist or the enrollment-triple activation rolls back (ADR-043 D3/D4 atomicity) | refuse activation; no half-state | activation + refusal rows, IDs only (both legs, C4) | database-lead + backend-dev; trigger: D-12 build |
| **Consent-receipt write** (D1(e)): `session_id`-bound; `consent_status` closed vocabulary; `policy_version` + expiry recorded; hash-of-artefact, never the artefact | refuse arm / refuse receipt; expired or unbound receipt never allows | receipt + refusal rows (TKT-180 lifecycle rows) | backend-dev + backend-qa; trigger: D-12 build |
| **Notification render for a ward notice** (D1(f), D6): template in closed vocabulary; payload carries opaque-id/mask only; no D1(b)/(c) value embedded; guardian notice names no bracket raw bit | refuse send (fail-closed at the notice — ADR-030 D5 `:488`); `FAILED_TERMINAL` + alert, never silent | dispatch row + refusal row; counters only (`kid` + scope labels, ADR-030 D9 `:701`) | backend-dev; trigger: D-12 build + notification lane wiring |
| **Audit write** (D1(g), D5): IDs/versions/hashes only; reason class versioned; raw value in `metadata` = defect | refuse audit row (a refusal with no row = indistinguishable from a bug); reject the write | the row itself (C4 carriers) | backend-dev; trigger: D-12 build |
| **Badge/masked render** (D5): every client render of a D1 class is mask-only; no raw grant listing, no raw attestation, no email/display_name/gender value | raw state never renders; mask class renders (`(tenant_id, feature, verdict)`) | none on reads (ADR-043 D12/ADR-012 D4 logs-only) | frontend-lead; trigger: D-12 build |
| **Non-D1 field in an ADR-043 D12/D13 record** (audit payload / copy spine): any attempt to include a class outside D1 — e.g. a DOB under a re-ruled-but-unamended ADR-043, a relationship free-text, a geolocation, a document artifact | reject-at-the-edge; refuse the write/render; audit the refusal | refusal row, IDs only | backend-dev + security (sign-off); trigger: every PR touching this path |

## Alternatives rejected

| Rejected option | Why rejected |
| --- | --- |
| Collecting DOB "for verification convenience" at signup | Rejected: no-DOB is ADR-043 D12's pin at HEAD (under review 2026-11-13); "convenience" is not a legal basis, not a ruling, and not an amendment — it is reject-at-the-edge under D2(1)/D3; DOB enters only by amendment + user re-ruling + product/legal legal-basis ruling (D-11 lane or bespoke) |
| Sharing/collecting household address fields (one address per household/learner) | Rejected: geolocation and address classes are outside D1 (D2(4)); the guardian link is UUID-bound users.id-to-users.id; a household address re-identifies the minor per tenant and voids the two-MoR split for the most sensitive data in the system (ADR-043 D12 reason) |
| Required gender on the minor/guardian path | Rejected: user ruling 2026-11-13 — gender is optional, any value, never required, never gates; a required gender is a safeguarding-irrelevant exaction and the mandatory shape was explicitly rejected |
| Family-plan / household-pack grafting of PII onto the ward record (guardian details denormalized into the learner's profile) | Rejected: D2(6) notices-only — guardian PII never copies into a ward record; household packs are not v1 (ADR-043 Deferred D-5, narrowed 2026-11-13 for the SKU only); a plan is eligibility, never guardianhood, never a PII carrier |
| A "ledger of notifications" table holding raw values (rendered bodies, addresses, names) for audit/replay | Rejected: D1(g) IDs/versions/hashes only; ADR-030 D9 metrics carry `kid` + scope labels only — a raw-value notification ledger is a PII warehouse wearing an audit costume; dispatch rows hold opaque references, never payloads |
| Riding the enrolment build ticket's checklist instead of this ADR (inventory as a build-time list) | Rejected: the pin must fail closed at the seam, not fail open in a checklist — a checklist is advisory at build time; this ADR is binding text the D-12 build consumes, with reject-at-the-edge for anything unlisted (D3); user ruling 2026-11-13 cut a separate ADR for exactly this reason |
| Folding the inventory into ADR-043's text instead of a lettered sibling | Rejected: ADR-043 is `reviewed` and user-acceptance-only; a silent in-text edit forks a reviewed artifact and re-opens its loop for an orthogonal concern (TKT-359 Decision log, 2026-11-13); lettered-sibling pattern per ADR-012a/ADR-024a |
| Leaving no-DOB stated as settled/closed law | Rejected (2026-11-13 correction): the user asked "why forbid DOB is there ADR that rules this" — presenting it as closed would fabricate user/product-legal authority; it is pinned as ADR-043 D12 in force today, under review, with an OPEN Deferred row (D-5, owner user) |

## Consequences

### What becomes true

- The D-12 build has a named, enumerated, field-by-field inventory it must consume — anything else is reject-at-the-edge, by construction (D1/D2/D3).
- Guardian contact channels remain the ward-notice delivery path and nothing else; the ward record carries no guardian PII (D2(6), D6).
- The audit trail on this path carries IDs/versions/hashes only, verifiable against the HEAD carriers (C4).
- No gender/preference/DOB surface is silently born at schema-build time — absent-at-HEAD classes land only with this row as contract (C2, D1(c)).

### What becomes harder — stated, not hedged

1. **The D-12 build inherits a contract, not a freedom.** Every schema column, receipt field and render on this path must map to a D1 row; an implementer who needs a new field must first amend this ADR (D3) — the fail-closed entry rule makes "just add the column" a review-grade defect.
2. **`policy_version` and hashes are owed by the build, not present at HEAD.** `recording_artifacts` carries neither today (C3); the build must add them for the minor-path receipts or record an explicit amendment — silent reuse of the 24h interim shape as-is under-delivers D1(e).
3. **No notification can be rendered for a ward notice until the recipient-resolution gap closes.** ADR-030 D3's Phase B (sealed tenant-scoped address) is a prerequisite the minor path inherits; at HEAD the notice lane ships dark for enrolled identities (C5).
4. **The mask-only discipline doubles the render surface that must be audited.** Every client, copy string, counter and log is a candidate leak of a D1(a)-(c) value; D5/D6 make "the value was needed for the UI" never an argument.

### What breaks today

- **Nothing, because nothing at HEAD enforces any of this (C1). This ADR breaks no running path.** What it forbids is the *next* sloppiness: any build that adds a field outside D1, any ceremony that renders a raw grant, any audit row with a value, any notice naming `B`/`C`, any DOB admitted by a direct-to-build "field while we're here". Each is a review-grade defect, not a style note.
- ADR-043's acceptance gates any minor-path build; **this ADR does not unblock ADR-043's acceptance** and does not jiggle it. The two ADRs' fates are separate and both remain the user's alone.

### Trust assumptions

- The guardian's adult-account precondition and the verification ladder remain product/legal's (ADR-043 D-11); this ADR carries their absence honestly and fails closed until they land.
- The 2026-11-13 user rulings are carried verbatim from the ticket record, never paraphrased into authority; where a ruling is OPEN (DOB), it stays OPEN (D-5).
- `recordingconsent` remains the single consent authority (ADR-043 D4); a second authority anywhere voids D1(e)'s claim by construction.

## Deferred

| # | Item | Owner | What it blocks | Trigger to revisit |
| --- | --- | --- | --- | --- |
| D-1 | **D-11 verification-ladder artifact set** (document/ID class bits) — enters only at ADR-043 D-11 amendment | product/legal + security | any document/ID class PII on this path | product/legal verification-ladder ruling + amendment naming security |
| D-2 | **Retention/erasure window** for minor data + erasure-on-revocation vs statutory retention | product/legal + TKT-180 lane | deletion semantics; guardian revocation completeness | ruling; TKT-180's retention dispatch |
| D-3 | **Gender/preferences build lane** — the optional class (D1(c)) lands only at the D-12 build (or the TKT-131-class enrolment build) with this row as contract; nothing at HEAD | backend-dev (build); product (if any values are ever ruled — none here) | any gender/preference column on the minor path | D-12 build dispatch + user acceptance |
| D-4 | **Any future "household record"** — never in this ADR; v2 at earliest | product | multi-guardian/multi-learner bundles | v2 product ruling (ADR-043 Deferred D-5) |
| D-5 | **OPEN — DOB collection for the minor/guardian path.** Under review 2026-11-13 (user, this session: *"why forbid DOB is there ADR that rules this"*). ADR-043 D12's no-DOB pin is in force at HEAD today and is under explicit user review; this ADR does not and cannot close it | **user** | D1(a)/D2(1) stability; any DOB field anywhere on this path | **the user's explicit re-ruling at or before the D-12 build dispatch** — at the D-11 lane, or by amendment to this ADR + ADR-043's D12 amendment pass, with product/legal legal-basis ruling; absent that, no DOB enters, ever |
| D-6 | **`policy_version` + hash columns on the receipt shape** (D1(e) obligations not present at HEAD, C3) | backend-dev (build) | consent-receipt contract completeness | D-12 build dispatch |

Nothing above decides age-floor values, pricing, verification strength, or any retention number — those remain product/legal's lanes (ADR-043 D14; TKT-359 not-goals).

## Explicit not-decided list

Age-floor **values** · the retention/erasure window (D-2) · verification-ladder PII and its artifacts (D-1; ADR-043 D-11) · **DOB (OPEN, D-5 — user's alone)** · counselling-vertical copy variant (contingent on ADR-038) · pricing (ADR-043 D-4 lane) · household packs (D-4; v2 at earliest) · provider-side minors · **any schema-build-time addition of the optional class before D-12 (D-3)**.

## Review rubric

Six criteria (`docs/adr/README.md` → *The review rubric and the round cap*), house scale, floor **`B−`**. **No grade is issued by the author.** Both reviewers owe full re-reads; overall = lowest half grade; acceptance is the user's alone.

| Criterion | Grade | Basis |
| --- | --- | --- |
| A — Context | not yet graded | awaits security full read |
| B — Goal | not yet graded | awaits review |
| C — Substance | not yet graded | awaits review |
| D — Alternatives | not yet graded | awaits review |
| E — Deferred | not yet graded | awaits review |
| F — Exposure | not yet graded | awaits review |

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| --- | --- | --- | --- |
| 2026-11-13 | architect (author, no grade) | **NOT YET REVIEWED — both halves owed** | Authored 2026-11-13 at cut. Owed reviews (full text, not delta): `security` (security half) and `backend-lead` (backend half); floor ≥ B−; acceptance is the user's alone; `Status` stays `proposed` through any number of rounds until the user accepts. |

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-11-13 | **Minor path collects given_name/family_name/display_name (nickname); no DOB; no other classes — user ruling** | User, 2026-11-13 (conversation): "no-DOB but firstname/lastname/display_name = nickname are collected". Recorded verbatim: D1(b) carries display_name; D1 gains the `given_name`/`family_name` class — **not present at HEAD** (consumers/users carry no such columns; field-by-field anchor: `internal/models/tenant.go:309-327` and `internal/models/membership.go:93-101`, re-measured by the fold); landing only at the D-12 build with D1 as contract; sealed at rest like the ordinary account class (encrypted_email/sealed-email discipline where storage posture applies); mask-only render at every discovery/notice surface; audit IDs/versions/hashes only; requiredness is enforced at the enrolment ceremony (product latitude; values not decided). **No DOB, no exact age stands** (D2 row 1 unchanged). Gender/sex, country, language, contact info **NOT ruled into the minor path** — the 2026-11-13 ADR-044 re-ruling stays consumer/guardian-scoped; anything beyond the named four classes (display_name, given_name, family_name + the standing bracket/attestation/grant classes) requires the fail-closed entry rule. | Reading display_name collection as loosening the negative list (rejected: nickname is a named-class addition under the user's 2026-11-13 ruling, not an analog extension). Inventing first/last as required fields without product ruling (rejected: requiredness is a product decision; this row pins the classes exist and are closed). |
| 2026-11-13 | **No DOB for minors; age bracket only; DOB is deferred, never forbidden — user ruling (re-affirming the parent and D2(1)/D-5)** | User, 2026-11-13 (conversation): "no-DOB for minors but an age bracket but this does mean it is forbidden just deferred". Recorded verbatim: D2 row 1 and D-5 stand as written — no DOB and no exact age at v1 for the minor path (bracket only); **DOB is not forbidden; it is deferred.** Entry of a DOB class remains gated by the fail-closed entry rule (D3): an amendment naming its reviewers + trigger row (D-11 lane for verification-ladder artifacts; bespoke amendment otherwise), plus this ADR's and ADR-043's / D12's amendment passes, plus the explicit user re-ruling and product/legal's legal basis. The 2026-11-13 ordinary-classes re-ruling (consumer/guardian classes DO collect DOB) does **not** reach the minor/ward class. | Reading the ordinary-classes re-ruling as loosening the minor path (rejected: the ward class is explicitly out — user kept the OPEN row; nothing here merges the two). Reading "deferred" as "optionally collectable today" (rejected: the entry rule is the gate; deferred ≠ granted). Editing D1/D2 in place (rejected: append-only; D2 stands verbatim). |
| 2026-11-13 | **Cut the minor-path PII inventory as a new lettered sibling ADR-043a; it amends, never supersedes, ADR-043** | User ruling 2026-11-13 (TKT-359 Decision log): "we could defer the collected PIIs to a new ADR"; ADR-043 is `reviewed` and user-acceptance-only — a silent in-text edit forks a reviewed artifact; a build-time checklist fails open at the seam, not at the gate | In-place amendment of ADR-043 now (rejected: re-opens a reviewed artifact for an orthogonal concern); pin at D-12 dispatch brief only (rejected: pin must fail closed at the seam); a full platform privacy & retention ADR now (rejected: D-2's lane is unruled; one lettered scope at a time) |
| 2026-11-13 | **Fresh decision numbers D1…D7; no ADR-043 renumberings anywhere** | House lettered-sibling discipline (ADR-012a precedent): the parent's text is cited verbatim, never rewritten; fresh numbers keep the two ADRs' references stable through review | Continuing ADR-043's D15… sequence (rejected: couples this ADR's identity to the parent's numbering; a renumber anywhere forks citation integrity) |
| 2026-11-13 | **Notices only — no guardian PII is copied into any ward record; guardian contact channels ride ADR-030 as the delivery path for ward notices; the link stays UUID-bound (`users.id`)** | User ruling 2026-11-13 (verbatim substance, TKT-359 Background (1)): the ward never carries `guardian_user_id`-derived display names/emails/phones; delivery channels are mask-only; ADR-030 carrier constraints bind (D1(f), D6) | Household/shared PII grafting (rejected: D2(4)/(6); voids two-MoR; re-identification liability) |
| 2026-11-13 | **Gender + preferences are an OPTIONAL ordinary-consumer-profile class — never required, never gates; required gender rejected** | User ruling 2026-11-13 (verbatim substance, TKT-359 Background (2)): same class as the standard consumer account; gender mandatory is rejected; the class is admitted only so the minor path is not less functional than the ordinary account it rides (D1(c)) | Required gender (rejected: never required, never a safeguarding signal); inventing the preference classes at schema-build time (rejected: not present at HEAD — C2 measured; they land only at D-12 with this row as contract) |
| 2026-11-13 | **The closed v1 inventory is D1 — exactly these classes, field-by-field; nothing outside D1 exists** | User ruling 2026-11-13 (verbatim substance, TKT-359 Background (3)-(4) + Scope): bracket attestation enum; ordinary consumer-account fields; optional class; guardian_links record; consent receipts; notification delivery channels; audit payloads; anything not on D1's list is reject-at-the-edge | "Reasonable defaults" at build time (rejected: invented fields fail open; the D3 entry rule is the only door) |
| 2026-11-13 | **No DOB at v1 is pinned as ADR-043 D12's pin in force today — under explicit user review as of 2026-11-13 — NOT as settled law; an OPEN Deferred row (D-5, owner user) carries the question; DOB enters only by amendment + user re-ruling + product/legal legal-basis ruling** | 2026-11-13 correction (user, this session, verbatim): *"why forbid DOB is there ADR that rules this"* — the only binding source for no-DOB at HEAD is ADR-043 D12 (`:188`, and `:104`); `signup-fields.md` is non-binding input per the user's 2026-11-13 ruling; the 2026-11-12 packet carries no DOB sub-rule. Presenting no-DOB as closed would fabricate user and product/legal authority | Pinning no-DOB as final/settled (rejected: the user re-opened it; honesty bar — cited as D12-in-force-under-review, never as closed); silently omitting DOB from the ADR (rejected: the negative list must carry the present constraint or the D-12 build has no edge to reject at) |
| 2026-11-13 | **The entry rule is fail-closed: new PII classes enter only by amendment naming reviewers + D-11/D-2 trigger (or bespoke); admission without amendment = missing row = refuse-at-edge; reject-at-edge input is never derived from guardian inference** | User ruling 2026-11-13 (TKT-359 Scope — "Entry rule: new PII enters ONLY by amendment naming its reviewers plus its D-11/D-2 trigger; admit-at-amendment, refuse-at-edge otherwise") | Per-field review at build time (rejected: fails open; the amendment names the trigger and the reviewers before any code exists) |
| 2026-11-13 | **Not-decided list is part of the ruling: retention/erasure (D-2), verification-ladder artifacts (D-1/D-11), pricing, household packs, age-floor values, DOB (D-5 OPEN) — none decided here** | User ruling 2026-11-13 (TKT-359 Scope — "do not decide: retention/erasure window (ADR-043 D-2); verification-ladder PII (ADR-043 D-11 — artifacts enter only under that lane's amendment); values; D-12/build dispatch") + the not-decided discipline of ADR-043 D14 | Deciding any of these here (rejected: fabricates product/legal authority; ungradeable at review) |
| 2026-11-13 | **`signup-fields.md` is non-binding input only; TKT-131 is done-work mechanism grain, not a ruling; the packet is cited, not re-derived** | User ruling 2026-11-13 (TKT-359 Background — "Input availability"): signup-fields is a research doc, never an authority | Citing signup-fields as binding (rejected: research doc; binding claims come from the user + ADR-043 + this ADR) |
| 2026-11-13 | **No `architecture` tag; Status stays `proposed`; both reviews owed; acceptance is the user's alone; ADR-043's acceptance is not jiggled** | Same recorded reason as ADR-012a/ADR-043: this ADR carries no structural ruling; a structural tag self-routes the author; the user alone flips acceptance for both ADRs | Carrying `architecture` (rejected: self-routing); flipping Status on land (rejected: no agent sets reviewed/accepted) |

## References

- `docs/adr/ADR-043-minor-safeguarding-mode.md` — the parent. **Carried, cited never rewritten:** D3 guardian_links carrier `:97-106`; D12 PII posture `:186-194` (the no-DOB pin `:188`, under review 2026-11-13); D13 copy spine `:196-203`; D14 not-decided `:205-209`; D5/D6 toggle/disable `:120-136`; D10 R6 invariants `:169-177`; D8 un-loosenable exclusions `:148-159`; D2 flag framing `:88-95`; D-11 Deferred `:298`; D-2 Deferred `:289`.
- `docs/architecture/minor-safeguarding-ruling-packet-2026-11-12.md` — the 2026-11-12 product ruling packet (cited, not re-derived): Q1 guardian-link carrier `:12-20`; Q13 minor exclusion rules non-loosenable `:84-86`; Q15 claims 1–11 `:101-115`; R6-a/b/c `:150-154`; honesty note 3 (no named artefact exists at HEAD) `:162`.
- `docs/adr/ADR-030-notification-subsystem.md` — D2 channel set `:145-184` (email the only landed channel); D3 recipient resolution `:186-192` (no resolvable recipient at HEAD; plaintext only at the SMTP socket); D5 fail-closed at the notice `:488`; D9 no-silent-loss `:701`; D10 consent gates the promotional class only `:783`; D6 server-owned closed template vocabulary `:557`.
- `docs/adr/ADR-025-tenant-isolated-identity.md` — §1 Hybrid identity scope `:25` (tenant sole authority; no platform read path); §2 observational unlinkability.
- `docs/adr/ADR-026-recording-key-hierarchy.md` — §8 consent is distribution gating, not crypto `:143`; v1 = Option A only `:146`; ADR-026 `:310` (sub as party-row linkage).
- `docs/adr/ADR-012-premium-feature-gating.md` — D4 mask-only surfaces `:81-83`; D6 audit obligations `:87`; D7.5 extensibility `:137`; D7.1/D7.2 (inventory row routing) — this ADR adds no row and no keyset.
- `docs/adr/ADR-034-client-state-architecture.md` — measured: carries **no consumer-preference seam** (grep `preference|timezone|notification` → no consumer-preference content); the preference classes therefore land only at D-12 with D1(c) as contract. Cited as measured, not as a seam.
- `docs/architecture/signup-fields.md` — **NON-BINDING INPUT ONLY** (user ruling 2026-11-13): §7 age-bracket collection approach `:149-167`; the `verify` markers stand; no claim here is sourced from it as authority.
- `docs/tickets/TKT-131-signup-pii-age-brackets.md` (done) — the mechanism grain (band self-declaration, parental-consent record, IDs-only audit); mechanism-of-record context, not a ruling.
- `docs/tickets/TKT-359-minor-guardian-pii-inventory-adr.md` — this ADR's ticket; carries the 2026-11-13 user rulings verbatim and the 2026-11-13 DOB correction.
- `docs/tickets/TKT-180-retention-lifecycle-owner.md` (open) — D-2's lane; 24h default-deny interim; this ADR's D1(e) rides its receipt class.
- `docs/tickets/TKT-247-recording-appeal-break-glass.md` (draft) — appeal artifact owner; not amended here.
- `docs/tickets/TKT-103a-policy-core.md` (done) — verification never purchasable; carried unchanged (D4 verification-class proof).
- `apps/core/internal/models/tenant.go` — `Consumer` `:309-327` (id/user_id/display_name/status; no email/gender/preference); consumers table `000001_init.up.sql:152-157`.
- `apps/core/internal/models/membership.go` — `public.users` `:93-101` (id/email_lookup/encrypted_email; 5-column frozen anchor); `anchor_test.go:37-43`.
- `apps/core/internal/models/tenant_identity.go` — `TenantUser` `:119-165` (no address, no display_name at HEAD); `TenantIdent` `:346-352`; `TenantMembership` `:362-397`.
- `apps/core/internal/models/recording_consent.go` — `RecordingArtifact` `:60-…`; `RecordingConsentStatuses` closed vocabulary; no `policy_version`/hash at HEAD (C3).
- `apps/core/internal/audit/logger.go` — `Actor` `:37-46` (actor_ip_hash, never raw IP); `AuditRecord` `:70-88`; `apps/core/internal/audit/platform_logger.go:64` (`PlatformAuditLogger.Log`); `apps/core/migrations/000015_audit_log.up.sql:26`; `000019_platform_audit_log.up.sql:22,48`; `000022_recording_consent.up.sql`; `000023_recording_consent_insert_seq.up.sql`.
- `docs/adr/ADR-012a-plan-registry-and-subscription-mechanics.md` — the lettered-sibling precedent (shape, tag routing, review discipline).
- `docs/adr/README.md` — the review rubric and round cap.
