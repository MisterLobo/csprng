# Bucket-B Minor Safeguarding — Security memo (2026-11-12)

Frame: nothing here is implementable at HEAD; the ADR-012 frame (`reviewed`) and ADR-026 exist; the recording-consent default-deny (`recordingconsent/consent.go`) exists; this memo threads those, never re-decides them.

Binding pins (restated, not re-derived): tenant-opt-in, entitlement-shaped, per-marketplace, off-by-default; B2 admin enables; fail-closed refuse-then-notice; appeal never gated by entitlement; no standing platform read path; tenant sole authority per tenancy.

## 1. Consent flow + guardian authority — what recording-start requires

Required conjunction at the arm seam (fail-closed on any missing leg):
- (a) standing guardian grant — the parental-consent record of signup-fields.md:165 — guardian = verified adult account linked by users.id UUID, separately-revocable per-scope grants, `consented_at` + `policy_version` + expiry/re-consent cadence, IDs/hashes only;
- (b) per-session subject confirmation bound to `session_id` (not a standing flag);
- (c) host consent for Option A (v1 scope).

**Recommendation:** (a)+(b) hybrid — guardian standing grant at enrollment (expiry + re-consent cadence `verify`, owner product/legal) **plus** per-session in-band subject confirmation at recording-arm; revocation honoured at the next arm attempt and at playback immediately.

**Alternative rejected — per-session guardian step-up as the gate:** guardian is usually not present; arm fails the normal case; creates availability pressure to route around the gate; does not buy the subject's own consent (TKT-247 min-req 8).

## 2. Appeal authority — counter-sign, not mediate

Correct class: **guardian counter-sign as a policy precondition of the consent-gated re-wrap — never a crypto gate, never a substitute for the subject's own act.** The guardian holds no keys in the minor's key hierarchy (ADR-026); nothing may wrap learner key material under a guardian key. Guardian-mediate would defeat TKT-247's core ("The appeal process is NOT break-glass because: the admin has no standing decryption capability; the consumer must actively participate in the re-wrap"). TKT-247 verbatim: "Ruling: NOT break-glass. Consent-gated re-wrap. ACCEPT with conditions." Min-reqs 5 (step-up auth) and 8 (consumer explicit consent) stay non-waivable for bucket B; guardian counter-sign is added, never replacing. B1 holds nothing.

## 3. Exclusion rules — non-loosenable while the capability flag is on

May not be loosened by the flag, the tenant catalog, a permission-class grant, or any override:
- consent is distribution gating, never a crypto bypass (ADR-026 §8);
- no standing decryption right; B1 gets nothing;
- guardian revocation → membership non-active, L1 stops, erasure-vs-retention per ruling;
- tenant-scope verification stands; a verified provider verifies nothing in *any other tenancy*;
- Option A only in v1; per-client POV (Option B) and group recording for minors are off;
- refund tiers and single-winner slots ungated;
- appeal is never an entitlement and never an admission.

## 4. "Stuck-open" — required semantics (position)

Misconfiguration must behave **identically to flag-off, plus alert** — never allow-with-warning, never degrade. For recording: arm refused, notice, audit, default-deny interim applies. For distribution: fail-closed deny-by-default — stuck-open is the worse failure because distribution is irreversible.

## 5. The negative CI bar

Test: `TestRecorderNeverArmsWithoutLiveGuardianGrant` (and siblings) in `apps/core/internal/recordingconsent` — the TKT-180 single-authority package. Asserts: no guardian-grant row → `ApplyDecision(granted)` errors; no subject confirmation → same; revoked/expired → same; composite arm = guardian_grant ∧ subject_confirm ∧ host_consent; pending_approval membership → arm refused.

## 6. Notification — durable copy required (position)

Durable, more than in-band. Minimum: (a) every recording grant, (b) every withdrawal, (c) every arm and arm-refusal on a session involving the subject, (d) every appeal filed/resolved/decrypt, (e) every playback/distribution issuance. Carrier = notification subsystem (ADR-030) + audit row via the ADR-012 D6 carrier. Channel choice is product's; the durability is not negotiable.

## 7. PII / e2ee shape of the consent flow

IDs/versions/hashes only; tenant-scoped placement; `users.id` link, no DOB, no email-as-identity; mask-only tuple in logs. The tenant is sole authority per tenancy but cannot loosen §3. The platform has zero basis — no standing decryption right, no content read, no consent-artifact read for anything but the masked verdict. Cross-tenant leak is the failure class to test.

## 8. Unowned / parked (security will not rule)

Age thresholds/bands/jurisdiction; verification strength ladder; consent validity cadence; guardian relationship proof; retention/erasure windows; deposit instrument; provider-side minors (default no); counselling-vertical disclosure copy (product/UX); appeal tiered adjudication (architect+product); notification channel (product); refund-tier interaction with appeal outcomes; Option B/group for minors; whether bucket B is sellable as tenant commerce (product — opposed if purchasable).
