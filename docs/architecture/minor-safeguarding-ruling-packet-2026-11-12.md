# Bucket-B Safeguarding / Underage-Learner — Product Ruling-Recommendation Packet (2026-11-12)

To: the user (product owner). Every row below is a recommendation; nothing here self-records.
From: product lane. Base: HEAD (2026-11-12); no files created or edited (read-only).

Binding framing (restated, not re-derived): bucket B = tenant-opt-in, entitlement-shaped, per-marketplace, off by default; B2 admin enables; refuse-then-notice; never B1; appeal never gated by entitlement; the platform never mandates. Pass rides the learner's consumer id — never the guardian's (Q3 confirmed). Subject wins at every checkpoint (Q5 confirmed). Minor mode fails closed at the seam; "minors admitted without guardian consent" is not a valid reading.

State of the tree (measured, not asserted): no age handling, no guardian handling, no B-band path exists anywhere at HEAD (`rg -i guardian apps/` → zero; `docs/architecture/signup-fields.md:151,158,165` records the same absence). The only consent machinery that exists is the recording-consent four-state default-deny (`apps/core/migrations/000022_recording_consent.up.sql:42-46`; `apps/core/internal/recordingconsent/consent.go:13-21`) and the TKT-103 `MembershipStatusHook` fail-closed seam (`apps/core/internal/authz/enrollment.go:159-164,335-375,1120-1130`). TKT-131 (`docs/tickets/TKT-131-signup-pii-age-brackets.md:5`) was docs-only and is done — no link table shipped.

---

## Q1 — Guardian-link consent record: carrier

**Recommendation (new build, TKT-131 grain):** one new tenant-schema table — `guardian_ward_links` — guardian = an existing, already-verified adult account (never a second credential), linked by `users.id` UUID to the learner's pending membership; enumerated separately-revocable grants; `consented_at` + `policy_version` + expiry/re-consent cadence; revocation flips the membership non-active; audit = IDs/versions/hashes only. Everything matches the shape `docs/architecture/signup-fields.md:165` proposes.

**The one seam it must be atomic against: `membership activation` — the `pending_approval → active` flip on the enrollment path.** The consent row and the membership activation commit in one transaction or neither happens: the TKT-103 idiom already fails closed here (`apps/core/internal/authz/enrollment.go:159-164,1289,1332,1432,1450,1477-1482`). A consent row that exists but doesn't flip the membership strands a consented-but-unactivatable learner; an activated membership without a consent row is the bypass bucket B exists to prevent. Backstop: the recording-consent default-deny (`consent.go:13-21`) independently refuses B-class recording without a live guardian grant.

**Reason:** the consent record's only job is to gate one irreversible transition (activation), so it must share that transition's transaction boundary.

**Alternatives considered and rejected:** a status column on the membership (cannot express separate revocable grants; decays on first expiry/revocation); reopening TKT-131 as a build ticket (`TKT-131:28` is `done`; its scope excluded building).

---

## Q4 — Per-session step-up proof

**Recommendation: consent recorded once at enrollment (plus the existing per-artifact recording consent) is sufficient; do not require a guardian re-auth at recording start.** Step-up stays where it is already ratified — at the appeal re-wrap (TKT-247 §security requirement 5) and at withdrawal/L1-artifact actions. For B-class recordings, the grant is the guardian's live grant; a post-consent guardian notification ("your learner's account is active / booked for X") is welcome but never a precondition.

**Security cost, stated:** between re-consent checkpoints, a stolen learner session in principle books/records within the enrolled window with no guardian in the path — bounded by (i) non-active-on-revocation, (ii) per-artifact recording consent with 24h default-deny (`000022_recording_consent.up.sql:42-46`), (iii) the appeal path remaining open as recourse.

**Refusal shape:** fail-closed, generic, no underage oracle — recording never arms; booking/activation refuses with the uniform generic denial. A learner-only consent presented for a B-class recording does not arm and audits a refuse (D6).

**Reason:** standing per-session guardian re-auth is a second ceremony on an unbuilt factor with no recoverable failure mode.

**Alternative considered and rejected:** TOTP-style second factor / session-pin at each session start — rejected on platform grounds before product grounds: the only admitted second factor is WebAuthn; TOTP is explicitly excluded (`docs/architecture/mfa.md:50-51`).

---

## Q6 — Guardian counter-sign on appeal

**Recommendation: no guardian counter-sign. The subject (the learner) files; the guardian is notified and may attach a supporting statement; the appeal is never preconditioned, vetoed, or delayed by guardian action or inaction.** Where the learner is below the age at which they can act (`verify`, owner product/legal), the guardian files in the learner's name and in the learner's benefit; the subject of the appeal is always the learner's session.

**Reasons:** (a) appeal is reachable by any participant, premium or not (`TKT-247:23`); (b) B2-only, never B1 (ADR-025 §1 tenant trust boundary; `account-device-continuity.md` §2.6); (c) the re-wrap requires the subject's active participation as key-holder (`TKT-247:119-141`) — gating on a co-sign gates on ceremony, never on capability. The learner-preferring alternative is only healthy if the learner is old enough to understand and issue — when they're not, the guardian acts to protect the learner's interest, never for theirs.

**Alternatives considered and rejected:** learner-only appeal with no guardian visibility (denies the adult with the child's best interest the notice they need); guardian files instead of the learner wherever the learner could file (kept below the age threshold as transition experience for the learner).

---

## Q7 — Guardian withdraws anytime

**Recommendation: confirm the semantics, with one tightening — withdrawal flips the learner non-active immediately at the membership row; every new consent-gated act refuses from that instant (booking, messaging, recording grant, L1); live bookings complete (cancellation then follows the marketplace's normal tenant cancellation policy). No retroactive un-booking. No retroactive erasure of evidence gathered under a then-valid grant.**

Erasure of learner PII on revocation is a separate `verify` (window + what survives, owner product/legal — `signup-fields.md:158,165`).

**Reasoning:** a guardian who could retroactively un-book and wipe mid-dispute could destroy the recording of an incident in their own favour.

**Alternatives considered and rejected:** withdrawal ⇒ all sessions terminated immediately (strands both parties, destroys evidence); effective next cycle (safety exits are not billing).

---

## Q8 — Household / multi-learner packs — v2

**Recommendation: confirm — defer to v2. Blast radius must not leak into v1.** v1 schema and copy per-learner: one grant graph per learner, never "guardian's household" principial, never one grant covering N children. v2 may bundle pricing for N independent graphs, never a consent-override shape.

---

## Q9 — Pass pricing

**Recommendation: confirm — passes ride the premium-consumer rebilling ruling: tenant-catalog re-expression, tenant-owned pricing, tenant MoR on B2C.** `membership_pass` / `consumer_pass` are tenant-layer D7.2 rows (`ADR-012:122-123`); the platform cannot grant them and cannot collect for them (`ADR-012:66-67`; ADR-029 D1). No pass bundles verified status as a purchasable attribute — verification is never purchasable (`TKT-316h:93`; TKT-103a). A pass never widens a B-band learner's supply past policy-allowed supply — pass = commerce, envelope = policy; envelope wins (Q13 precedence lock).

---

## Q10 — `marketplace_consumers` unit

**Recommendation: occupancy at admission** — instantaneous concurrently-cap, refused at the next-consumer-admission seam; never distinct-accounts-in-period. This is the ruling already locked (`TKT-316h:94`; session `2026-11-12.md:946`). The ADR-012 row and D-8 need restating at the next amendment (`marketplace_consumers_per_month` → occupancy at admission); until then, admission carries no standing fact.

---

## Q12 — Classrooms / Option B — v2

**Recommendation: confirm — defer to v2, both "Classrooms" and recording "Option B".** Nothing group-shaped exists at HEAD; the group key construction is explicitly open (`tenancy-data.md:74`, `session-recording.md:281`); v1 ships Option A only (`ADR-026-recording-key-hierarchy.md:146`); Option B's ship gate is TKT-182.

---

## Q13 — Minor exclusion rules non-loosenable (TKT-103a)

**Recommendation: keep — verified-state policy stays binding, minor exclusions enter the precedence engine as a compliance-locked class with NO actor able to relax them (not "with extra steps" — a floor).** The precedence engine's permission classes already carry the split (`TKT-103a:64-68,137,140-142`). What must change is one thing: minor exclusions are declared a class no permission class unlocks; any relaxation is reject-at-the-edge input, not a precedence-engine output. Providers in a B-band marketplace remain verification-bound for regulated verticals — bucket B does not soften provider evidence. Self-attestation never reads as verification.

---

## Q14 — Binding negative CI bar (recorder must not arm without guardian grant)

**Recommendation: two bars, named packages, named owners.**

1. **Arm-gate negative bar.** Owner backend-dev (build) + backend-qa (suite) with security as sign-off reviewer. Lives in `apps/core/internal/recordingconsent` (the consent authority): `TestRecorderNeverArmsWithoutLiveGuardianGrant` + siblings. Wired into the default suite + D-22 refuse-path composite.
2. **Activation negative bar.** `TestActivationRequiresConsentRowInSameTransaction` in the new guardian-link package — consent row + membership flip commit together; rolled-back flip leaves no consent row.

Refusal is generic (no underage oracle); a missing grant is indistinguishable in the response from a denied artifact.

---

## Q15 — Copy pack: author and content

**Recommendation: product owns the claims list; ui-ux-design drafts the ceremony and surface copy; frontend-dev implements; product reviews the landed strings; security signs off the refusal copy shapes; legal is not the author** (only truth-claims-verification). Claims to be drafted:

1. "This marketplace is for learners under 18. A parent or guardian must set up and consent to the account."
2. "Nothing is bookable until a guardian consents."
3. "Your guardian can withdraw consent at any time. New bookings stop. Sessions already booked go ahead or follow the marketplace's normal cancellation rules."
4. "Recording never starts without consent — and for under-18 learners that means a guardian's consent, for each recording."
5. "We never sell a learner's information. We never share it outside the session except with the guardian's consent or as the law requires."
6. "If you disagree with a decision about you, you can appeal. Appeals are free — nobody can be charged for one, and nobody loses their appeal because of a subscription."
7. Refusal copy (mandatory set): no string may distinguish "underage" from "incomplete" or "denied by policy" from "identity not established" — one generic shape only.
8. Counselling-vertical disclosure variant (mandatory where the vertical is counselling): "A host's refusal to share is not a security guarantee; the marketplace's admins can override distribution decisions."
9. "We don't store your date of birth." (true only if the band self-declaration default stands; drop the claim if DOB is ever ruled in)
10. Erasure-on-revocation copy: "When a guardian withdraws consent, the account is closed. Some records (bookings, disputes) are kept as long as the law requires — [window verify, product/legal]."
11. Forbidden claims (security + product co-sign): never "verified minor", "age-verified", "screened/background-checked", "guaranteed safe", "COPPA-compliant", "tutors approved for children" — must not dress unbuilt mechanism in confident copy; no claim that any protection is platform-mandated (bucket B is tenant opt-in).

---

## Q16 — Enablement toggle semantics

**Recommendation: effective immediately; no next-cycle carve-out — safety gates are not billing.** The only legitimate next-cycle semantics in the system are billing semantics (plan change) and they stay quarantined. The toggle is binary in v1 — no browse-only half-state; mask-only in UI; audit row on enable.

---

## Q17 — Disable mid-flight semantics

**Recommendation: confirm — refuse NEW B-class admissions only; live sessions complete; booked bookings complete (or cancel per tenant policy); no retroactive un-booking; no retroactive un-accreditation of sessions that already happened.** Pending B-class memberships enrolled before the disable lose the ability to activate; new applications refuse at admission; already-granted consent artifacts persist under their own expiry/revocation rules.

---

## Q18 — Sold / bundle / free

**Recommendation: free baseline; opt-in; bundled with tenant-plan-entitled verifications; never sold, never metered.** The B-band capability may bundle with the verifications an Enterprise/tenant plan already entitles (e.g. platform `verification_as_service`) — adding convenience and legibility, never new price; never a standalone sold SKU; never metered per minor per anything; never unlocks verification. Any tenant-side sale is lawful tenant commerce so long as guardrails bind — and the tenant's own marketing may not claim the protection is platform-verified.

---

## Q19 — Mask-only read surfaces + audit carrier on enable/disable

**Recommendation: yes, both — named carriers.**

Mask-only (D4 discipline applied to every B-band read): every B-band state renders only the masked class (`connected|not_connected|misconfigured|error`-shaped). Logs carry only `(tenant_id, feature, verdict)`.

Audit on enable/disable (D6 both legs):
- tenant-domain leg — tenant-scoped AuditLogger (`apps/core/internal/audit/logger.go`)
- platform leg — `PlatformAuditLogger.Log` (`apps/core/internal/audit/platform_logger.go`) whenever the toggle interacts with plan/entitlement state
- never PII; never a grant listing;

---

## R6 — Allocation invariants that must exist under bucket B

- **R6-a — Age floor, absolute and closed-world (admit-at-floor, refuse-everything-else).** Bucket B admits only into the B band; both values `verify`, owner product/legal; no consent, toggle, entitlement or B2 act admits sub-floor; refusal generic.
- **R6-b — Custodial chain of consent: nested, never widened.** Consent nests link-by-link — activation → booking → recording → L1 → appeal — each separately granted, revocable, scope-bound, expiry'd, audited IDs-only. One guardian per learner in v1; split custody undefined (`verify`).
- **R6-c — Bucket B allocates WHO, never HOW MANY** — B counts against the same `marketplace_consumers` occupancy cap; no side door, no free seats; a marketplace at its cap refuses the next B-class admission like any other.

---

## Cross-cutting honesty notes / flags for the user and the architect

1. The ADR-012 text lags the P2 lock: `marketplace_consumers_per_month` needs restatement at the next amendment (owner architect).
2. No value in this packet is a compliance assertion — every threshold, window, cadence, retention period and jurisdiction claim is `verify` with owner product/legal.
3. None of the named artefacts (`guardian_ward_links`, `guardian_contact_channels`) exists at HEAD.
4. Two-MoR held throughout.
5. Every row here is a recommendation; rulings belong to the user (and ADR-012/-029 acceptance is theirs).
6. Suggested recording order once the user rules: rulings → ADR Decision log with per-row reasoning → this packet attaches as cited input; then the build ticket; then the refuse-path suite lands the D-22 composite discharge.
