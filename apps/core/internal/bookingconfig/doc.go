// Package bookingconfig enforces the TKT-145 booking-config authZ design
// on booking configuration writes (TKT-152).
//
// # Normative sources (implement EXACTLY, no redesign)
//
//   - TKT-145 §1 writer matrix rows S1–S7 (org:admin vs provider-own vs
//     provider-other vs consumer vs platform:admin, every cell citing the
//     ADR-004 role + the token-kid tenant-match / providers.org_id join
//     rule; break-glass NONE).
//   - TKT-145 §2 reason reader set + stored/returned encoding rule
//     (privileged shapes carry "reason": string|null, consumer shapes OMIT
//     the key; 500-Unicode-scalar max; NFC + control-strip at write).
//   - TKT-145 §3 per-object mass-assignment allowlists (unknown /
//     readonly / phantom keys → 422 + denial audit, atomic reject, never
//     silent-drop; org_settings KV forbidden-duplicate rule).
//   - TKT-145 §4 negative-test requirements NT-R1–R8 × NT-D1–D5 × NT-M1–M7.
//
// # Why a pure-domain package (no schema change)
//
// The availability/policy tables (availability_blocks,
// availability_overrides, provider_settings, org_booking_policies) do not
// exist in TenantModels() yet — TKT-149 owns the DDL build from the TKT-142
// R1–R8 requirements. This package therefore enforces authZ as pure
// functions over caller/target/body values with NO database dependency:
// handlers (or the TKT-149 slice) call AuthorizeWrite + ValidateBody BEFORE
// touching storage, and call AuthorizeReasonRead / ShapeOverride BEFORE
// serializing. Validation is atomic by construction — ValidateBody returns
// a Decision and never mutates anything, so a 422 leaves the stored row
// untouched (NT-M1 proves this by re-read).
//
// # Denial audits
//
// Every 403 and 422 Decision carries a *DenialEvent. The caller hands it to
// a DenialSink. The real emitter wiring (event names, TKT-126 signing) is
// owned by TKT-143/TKT-150 — this package only records WHAT must be
// emitted, with a RecordingSink test fake. Unauthenticated (401) carries no
// DenialEvent per TKT-145 (rate-limit log only, no denial audit).
//
// # Role vocabulary
//
// Roles use the ADR-004 names (platform:admin, org:admin, provider,
// consumer). RoleFromAuthz maps the typed authz.Role values onto them;
// b2.org_member / b2.org_viewer / unknown roles map to "no config rights"
// (deny-by-default) because TKT-145 grants config writes to no such role.
package bookingconfig
