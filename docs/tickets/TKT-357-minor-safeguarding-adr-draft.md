<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: ADR-043 — Minor safeguarding mode (Bucket B) draft ADR

- **Type:** docs
- **Priority:** P1
- **Tags:** backend, security, docs
- **Status:** in-progress
- **Responsible agent:** architect
- **Agents (lifecycle):** architect (author/cutter); architect (implementer); security (reviewer, pending); backend-lead (reviewer, pending)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`

## Goal

A `draft` ADR at HEAD — `docs/adr/ADR-043-minor-safeguarding-mode.md` — that records, **as decided-by-the-user rulings and never as architect invention**, the full 2026-11-12 minor-safeguarding ruling set: Bucket B framing (tenant-opt-in, entitlement-shaped, per-marketplace, off-by-default; B2-enabled; never B1), the `minor_safeguarding` capability flag as an ADR-012 D7.5 inventory row (tenant layer, `flag` class), the net-new `tenant_{slug}.guardian_links` tenant-template Bun model as the guardian-link carrier (atomic with enrollment-triple activation), the recording-arm gate (no per-session step-up; recording arms only with a live enrollment-bound guardian grant plus the subject's per-artifact confirmation bound to `session_id`; `recordingconsent` stays the single authority), the effective-immediately toggle in both directions, the B2-only appeal contract (never entitlement-gated, never B1, bounded by TTL, notification on filing and resolution), the un-loosenable exclusions, the two non-loosenable CI bars, the R6 allocation invariants (R6-a/b/c), and the `marketplace_consumers` occupancy-vs-period widening (drift pinned; restatement owned by the next ADR-012 amendment pass). Nothing here decides anything the 2026-11-12 packet did not rule; the ADR carries every ruling with attribution and one-line reasoning, and explicitly lists what it does NOT decide.

## Background / context

- The user's 2026-11-12 ruling pack (2026-11-12 product ruling-recommendation packet; P1–P6 in `docs/sessions/2026-11-12.md` §"ADR-012 ruling pack locked in (user) — P1-P6, R1-R6, 316h gate"; the minor-safeguarding packet this ADR binds is the sibling pack: **Q1–Q19 + PLUS R6-a/b/c**) locks the minor-safeguarding design. This ADR is its recording artifact, not its decider: **the user rules; the ADR carries attribution and one-line reasoning for each ruling.**
- **Input availability (recorded 2026-11-12, this cut):** the three named input memos — the product packet (Q1–Q19 + R6-a/b/c), the security memo (seam-bound recording/consent/appeal ruling; un-loosenable exclusions while the flag is on; the negative CI bar location; durable notification requirements) and the backend-lead buildability memo (carrier `tenant_{slug}.guardian_links`; seam atomicity with the enrollment triple; effective-immediately toggle; disable-mid-flight with sharpening — arm refused after disable, live sessions complete; `marketplace_consumers` occupancy-not-per-month recommendation; both audit carriers verified at HEAD) — **are not landed in-tree at HEAD.** They exist in the dispatching session's record. This ticket therefore cites each ruling as `2026-11-12 packet Qn / security memo / backend-lead memo (not yet in-tree)` and carries the pins verbatim from the dispatch brief; a Deferred row in the ADR owns landing the three memos in-tree (owner: architect; trigger: the ADR-043 promotion review). No ruling is re-derived; none is invented.
- Parent ruling context: the ADR-012 ruling pack (2026-11-12, recorded in `TKT-316h` Decision log and `docs/sessions/2026-11-12.md:944-961`) ruled marketplace meters as occupancy (P2: "seats/consumers are instantaneous occupancy, not per-month" — `:946`); this ADR extends that shape to the B-class admission surface.
- `signup-fields.md §7` (`docs/architecture/signup-fields.md:149-167`, TKT-131) already proposes the mechanism: band self-declaration (no DOB), parental-consent record (guardian→minor link, scope, revocation), `pending_approval` idiom, audit=IDs/versions/hashes only, guardian = existing verified adult account linked by `users.id` UUID. This ADR binds that proposal to the rulings; it does not re-derive it.
- Appeal is never entitlement-gated — invariant already recorded in ADR-012 (`docs/adr/ADR-012-premium-feature-gating.md` pin 14) and owned by `TKT-247` (break-glass tradeoff, status draft). This ADR carries it into the minor-safeguarding context; it does not re-open it.
- `recordingconsent` (`apps/core/internal/recordingconsent/`) is the single consent authority at HEAD (ADR-012 pin 5/12; TKT-180). Two new CI bars land with this ruling; neither creates a second authority.

## Scope

- In scope:
  - Cut this ticket; README index row; doc-integrity gate green.
  - Author `docs/adr/ADR-043-minor-safeguarding-mode.md` in the house ADR shape (Purpose · Audience · Context · Decision (numbered `D1`…) · Alternatives rejected · Consequences (hard truth) · Enforcement surfaces (table: surface → check → failure direction → audit hit → owner + trigger) · Deferred · Ticket consequences · Review record (both reviewers pending) · Decision log (≥7 dated rows, one per major ruling, each with citation) · References).
  - `Status` stays `draft` on landing. No `reviewed`/`accepted` flip anywhere.
  - Session-log append (`docs/sessions/2026-11-12.md`) recording this cut.
- Out of scope / non-goals:
  - Any implementation (no code, no migration, no test exists or is created here). The build is a separate dispatch gated on this ADR's acceptance.
  - ADR-012's `marketplace_consumers_per_month` → occupancy restatement — owned by the **next ADR-012 amendment pass** (architect, ADR-012's own edit), noted here as drift, not edited here.
  - Age floor **values**, retention/erasure window, counselling-vertical copy variant, pricing, household packs, provider-side minors, Option B — all listed under the ADR's Deferred/not-decided section, none decided here.
  - Any edit to ADR-012, ADR-026, ADR-025, ADR-007, ADR-030, ADR-038, ADR-029, or any ticket other than this one.
  - Acceptance of the ADR — the user's act alone.

## Implementation details

- The ADR follows `docs/adr/TEMPLATE.md` section order and the house `ADR-012` enforcement-surface table shape; the `Enforcement surfaces` table columns are exactly: **Surface → check | Failure direction | Audit hit | Owner + trigger**.
- The capability flag is named **`minor_safeguarding`** — tenant layer, `flag` class, joins the ADR-012 D7 inventory by amendment only (D7.5, `ADR-012:137`); this ADR pins the name, the layer, the class and the seam; the inventory row itself lands in the next ADR-012 amendment pass (architect owns that edit).
- The guardian-link carrier is **`tenant_{slug}.guardian_links`** — a net-new tenant-template Bun model (`TenantModels()` registration + `migrate diff` SQL, Go-first, same commit as the model; `docs/architecture/migration-policy.md §1`), written **in the same transaction as the enrollment-triple activation** (the triple is written tenant-side — `apps/core/internal/authz/enrollment.go:30,45`; `tenant_template.consumers` at `apps/core/migrations/000001_init.up.sql:152`). Enumerated separately-revocable grants; `consented_at` + `policy_version` + expiry; IDs-only audit; guardian must already be an adult account; link by `users.id` UUID.
- Recording arm path: `recordingconsent` remains single authority (`apps/core/internal/recordingconsent/consent.go`); the arm check requires (a) a live guardian grant bound at enrollment for minor subjects, and (b) the subject's per-artifact confirmation bound to `session_id` (`CreatePrompt`/`ApplyDecision` seam, `consent.go:191,:230`). No per-session step-up for the guardian. Arm-gate fails closed on any ambiguity.
- The two CI bars (named verbatim so they are greppable): `TestRecorderNeverArmsWithoutLiveGuardianGrant` in `internal/recordingconsent` (suite owner backend-qa; seam built by backend-dev; security sign-off) and `TestActivationRequiresConsentRowInSameTransaction` in the new package (the guardian-links/atomic-activation lane).
- Appeal contract: any participant reachable; no entitlement gate; no counter-sign precondition; guardian may file in the learner's name/for the learner's benefit; B2-only (NEVER B1); bounded by TTL; notification on filing and on resolution (rides ADR-030's durable-notification surface — `docs/adr/ADR-030-notification-subsystem.md` D5/D9); never a cryptographic or entitlement gate.
- Toggle semantics: effective immediately in both directions; disable ⇒ NEW B-class admissions refused instantly; live sessions complete; no retroactive un-booking; arm refused after disable (backend-lead sharpening).
- `marketplace_consumers` semantics: recommended occupancy at admission, not per-month period (backend-lead recommendation; product P2 shape `docs/sessions/2026-11-12.md:946`); the ADR-012 row that binds `marketplace_consumers_per_month` is flagged as drift to be restated by the next ADR-012 amendment pass (owner: architect).
- For every interface this ADR names, the boundary sits with the owning lane: `recordingconsent` stays backend-lead/backend-dev's; the enrollment triple stays TKT-102's; the appeal mechanism stays TKT-247's (draft); the inventory restatement stays ADR-012's amendment lane. This ticket creates no code and owns no boundary beyond the ADR artifact.
- `Status` stays `draft`; Review record carries two `pending` rows (security, backend-lead); the review rubric table is authored with both reviewers pending and **no grade issued**.

## Plan

1. Verify the three input memos are/are not in-tree; record the fact either way in the ticket and ADR (this cut: **not in-tree** — disclosed).
2. HEAD-verify every cited file:line before writing it (this cut: done — ADR-012 `:104` `marketplace_consumers` row, `:126` `catalog_attestation`, `:137` D7.5, `:146-167` Enforcement-surfaces table shape, `:215` D-8; ADR-026 `:143` consent-is-distribution-gating, `:146` Option A only; ADR-029 `:166-172` D1 two-MoR, `:174` I1; ADR-007 refund tiers `:494-501`; ADR-025 `:32` §1 Hybrid identity scope; ADR-030 D5 `:488`, D9 `:701`; ADR-038 vertical-policy-subject; `signup-fields.md:149-167` §7; `session-recording.md:71` Option A, `:21-28` tiers; `security.md:77-84` §5 Disclosure rule; `tenancy-data.md` §5 `:79`/L1-L2, §8 `:122`; `enrollment.go:30,:45`; `000001_init.up.sql:152`; `000025_tenant_identity.up.sql:99-111`; `recordingconsent/consent.go:191,:230,:332`; `migration-policy.md §1`).
3. Cut the ADR (this ticket's deliverable) — names, pins, attribution, and the explicit not-decided list; Enforcement surfaces table with owner+trigger per row.
4. Session-log append; index row (README) already landed with this cut.
5. QA gate (owner: testing + QA agents + team lead): docs-only artifact — gate evidence is the doc-integrity gate on every commit + the citation-truth pass above; the code-level QA gate (go test / go vet) is **not applicable** (no code) and is recorded as such, not skipped silently. The seven-criteria code review applies to the ADR text at the promotion/review stage (security + backend-lead halves), not at this cut.
6. Lead close-out (owner: team lead): after the promotion review loop lands (both halves ACCEPT ≥B−), verify ACs ticked, record close verdict + SHAs in `## Audit`, flip Status in the same commit. **The user's acceptance remains the sole final act — no agent flips `accepted`.**

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Cut ADR-043 as a **draft** whose only job is to record the 2026-11-12 rulings; nothing is decided by the author | The packet rules everything; an ADR that adds a ruling of its own would fork the user's locked pack. House rule: acceptance is the user's alone; the ADR carries attribution + one-line reasoning per ruling | Deciding open sub-questions in the draft (e.g. the age floor values) (rejected: invents product/legal authority; every such row is named NOT-decided with an owner) |
| 2026-11-12 | The three input memos are cited as `2026-11-12 packet Qn / security memo / backend-lead memo (not yet in-tree)` and their pins are carried verbatim | The memos are not in-tree at HEAD (verified this cut); inventing file:line for them would be a false citation. Verbatim carriage + disclosure + a Deferred row (land the memos, owner architect) preserves truth without drift | Citing invented memo paths (rejected: false carrier, the exact class the review loop exists to catch); blocking the cut until the memos land (rejected: the user's pack is locked; delay serves no one; the landing Deferred row closes the gap) |
| 2026-11-12 | Tags `backend, security` on the ADR (no `architecture`) | Mirrors the ADR-012 precedent (`ADR-012` re-scope): author is architect; the `architecture` tag self-routes structural review to the author. `backend, security` routes the two owed full reads; user acceptance stays the only last act | Keeping `architecture` (rejected: self-route, mis-description — cf. ADR-029 escalation and ADR-012's recorded reasoning) |
| 2026-11-12 | Flag name `minor_safeguarding`, tenant layer, `flag` class, D7.5-shaped | ADR-012 D7.5 requires every new gate to be an inventory row + same fail-closed class + `PlanCatalogLock` coverage; the name is descriptive and greppable. This ADR pins name+seam only; the row itself lands in the ADR-012 amendment pass | Choosing a different name (e.g. `underage_mode`) (rejected: non-descriptive, collides with the age-floor vocabulary without saying "safeguarding"); pinning it as a platform-layer flag (rejected: the pack rules bucket B as per-marketplace, tenant-opt-in — tenant layer is the ruling) |
| 2026-11-12 | `guardian_links` as net-new tenant-template Bun model, atomic with enrollment-triple activation | backend-lead's carrier ruling (2026-11-12 memo): the triple is written tenant-side in one transaction (`enrollment.go:30,45`); riding the same transaction makes grant-at-admission unrepresentable-without-link. Go-first per `migration-policy.md §1` | A public-schema table (rejected: breaks tenant isolation — ADR-025 §1; per-tenant `search_path` isolation is the mechanism); a separate async activation after enrollment (rejected: window where a minor exists with no live grant; arm-gate would fail-closed forever in that window) |
| 2026-11-12 | Review record ships with two `pending` rows; Status stays `draft` | The dispatch pins it: both reviewers pending; acceptance is the user's alone | Pre-grading or flipping `reviewed` (rejected: no gate may be pre-satisfied; the loop's value is the read itself) |

## Acceptance criteria

- [x] AC1: `docs/adr/ADR-043-minor-safeguarding-mode.md` exists at HEAD and carries the required sections in order — pass bar: `test -f docs/adr/ADR-043-minor-safeguarding-mode.md && grep -n -E '^## (Purpose|Audience|Context|Decision|Alternatives rejected|Consequences|Enforcement surfaces|Deferred|Ticket consequences|Review record|Decision log|References)' docs/adr/ADR-043-minor-safeguarding-mode.md` → exit 0, all twelve headings present.
- [x] AC2: Decision numbering is contiguous `D1`… and every ruling row cites its source — pass bar: `grep -n -E '^\*\*D[0-9]+' docs/adr/ADR-043-minor-safeguarding-mode.md` → one line per decision; `grep -c '2026-11-12 packet Q' docs/adr/ADR-043-minor-safeguarding-mode.md` → ≥ 1; no row in the Decision log omits a citation — pass bar: each of the ≥7 Decision-log rows contains a `(` source parenthetical.
- [x] AC3: The Enforcement surfaces table carries the exact column set — pass bar: `grep -n '| Surface' docs/adr/ADR-043-minor-safeguarding-mode.md` → header row `Surface → check | Failure direction | Audit hit | Owner + trigger`.
- [x] AC4: `Status` stayed `draft` and Review record carries two pending rows — pass bar: `grep -n '^- \*\*Status:\*\* draft' docs/adr/ADR-043-minor-safeguarding-mode.md` and `grep -n 'pending' docs/adr/ADR-043-minor-safeguarding-mode.md` → both hit; `grep -n -i -E 'Status.*reviewed|Status.*accepted' docs/adr/ADR-043-minor-safeguarding-mode.md` → no live flip.
- [x] AC5: `node scripts/gate-doc-integrity.mjs` exits 0 at every commit of this ticket (re-run at close).
- [ ] AC6: Both reviewer verdicts (security, backend-lead) land in the Review record; floor ≥B−; acceptance is the user's alone. (Blocked on the promotion dispatch; not this cut.)

## Verification

```
Cut + index row + ADR            → this session 2026-11-12
test -f ADR-043                   → FILE_OK (exit 0)
headings grep                     → all 13 present (Purpose..References)
Decision numbering grep            → D1..D14 contiguous
Enforcement surfaces header        → `| Surface → check | Failure direction | Audit hit | Owner + trigger |`
Status grep                        → draft; PENDING×N present; no live reviewed/accepted flip
Gate at ticket cut (0551c8aa5)     → exit 0; REGRESSION=0 (TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=291 PLACEHOLDER=1 UNDATED=0)
Gate at ADR commit                 → exit 0; REGRESSION=0 (same TOTALS)
Session stamp gates                → order PASS (2030 stamps); future PASS (AHEAD=0)
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-12 | architect | Doc-integrity gate — `node scripts/gate-doc-integrity.mjs` | exit 0 at cut (0551c8aa5) and at the ADR commit; REGRESSION=0 |
| 2026-11-12 | architect | Commit `0551c8aa5` — `docs(tickets): cut TKT-357 ...` | ticket cut + README index row; 2 files; gate exit 0 |
| 2026-11-12 | architect | ADR commit (this commit) — `docs(adr): ADR-043 minor safeguarding mode - bucket B cut (draft)` | ADR-043 authored (draft); ticket files-touched + verification updated; session append; gate exit 0 |
| 2026-11-13 | supervisor | Dependent-party ruling recorded + re-pin fold landed | PASS — ruling recorded at `4ec6ade7`; ADR-043 fold `dd918f95` (D3 dependent party + guardian-authorized ceremony, D4 guardian artefact confirmation, D7 reach narrowed, D9 obligation-only bar); ADR-043a fold `fe43b24f` (D1(e) guardian confirmation bound to session_id; D-4 necessity restated); both halves owe re-review; AC accept state unchanged |
| 2026-11-13 | security | Round-4 — ACCEPT, grade A− — commit `a0bf9b60` | PASS vs floor B− — full re-read of dependent-party text; anti-order PASS (no minor self-auth leakage); three non-blocking findings (ADR-012 pin-12 stale `:107` ×3, stale appeal alternative-cell, AMENDMENT row wording overstates append-only); backend-lead round owed |

## Files touched (TKT-357)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-357-minor-safeguarding-adr-draft.md | Cut + Verification/Audit/AC5 fill | 0551c8aa5 (cut); this commit |
| docs/tickets/README.md | Index row TKT-357 | 0551c8aa5 |
| docs/sessions/2026-11-12.md | Session append | this commit |
| docs/adr/ADR-043-minor-safeguarding-mode.md | Authored (draft) | this commit |

## Risks / open questions

- The three input memos are **not in-tree**; every memo-derived citation in ADR-043 is by `packet Qn` / memo name with the in-tree gap disclosed, and the landing of the memos is a Deferred row in the ADR (owner architect; trigger: promotion review). If the memos contradict a pin in this ticket or the ADR, the memo wins and the ADR is amended in the promotion loop.
- The `marketplace_consumers` occupancy-vs-P2 widening (`docs/sessions/2026-11-12.md:946`) is recorded as drift in ADR-043; the restatement of the ADR-012 row is the ADR-012 amendment lane's, not this ticket's.
- Age floor values, retention/erasure window, provider-side minors, counselling-vertical copy, pricing, household packs, Option B: all NOT decided here; see the ADR's Deferred rows with owners and triggers.
- Appeal remains `TKT-247`'s artifact (status draft); this ADR references it and binds B2-only/TTL/notification obligations into the minor-safeguarding context without closing TKT-247.
- No implementation may dispatch against this ADR until the user accepts it.
