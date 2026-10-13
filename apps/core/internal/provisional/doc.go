// Package provisional is TKT-051c's provisional-entry substrate:
// the email-OTP-gated, read-only discovery session behind "enter
// now, join later".
//
// What this package is
// --------------------
// A visitor supplies an email, receives a 6-digit code, verifies it,
// and holds a provisional session that may READ the discovery
// surface and nothing else. There is no account, no credential, and
// no persistent row before enrollment. Abandonment evaporates.
//
// Normative grounding
// -------------------
//   - ADR-025 §7 (`docs/adr/ADR-025-tenant-isolated-identity.md:77-81`,
//     the provisional-entry decision): pre-enrollment browsing runs on
//     TTL'd ephemeral sessions with a constructive read-only ceiling —
//     no code path from a provisional session reaches booking, PII
//     writes, or payment; the ephemeral store class is memory/Valkey
//     with TTL, excluded from the anchor schema test; no persistent
//     row (`users`/anchor/membership, and no OTP store beyond its
//     TTL) is written before enrollment; abandonment evaporates.
//   - ADR-025 §6 (`:75`, shared-anchor doctrine): the anchor has no
//     enumeration surface. The email-existence check therefore lives
//     ONLY inside the send path and is never surfaced — every
//     request/verify/resend returns one uniform status + body for an
//     address that exists and one that does not. This is the
//     `authz/pii.go:100-102` dummy-path posture applied to entry.
//   - ADR-028 D3 key grammar (`docs/adr/ADR-028-rate-limit-counter-dimensions.md:111`):
//     every key this package emits is `{slug}:otp:…`. No tenant exists
//     pre-enrollment, so the family lives under the platform slug
//     `provisional` — the one key family in the system with no tenant
//     scoping, for exactly that reason.
//   - mfa.md §1 (`docs/architecture/mfa.md:48-51`) rules "no email
//     OTP" as a SECOND factor on authenticated login: an emailed code
//     factors the same possession the first factor already requires
//     (ADR-017's account-takeover-by-email reasoning). That ruling
//     governs the authenticated-login factor class and does not reach
//     this OTP, which is the pre-enrollment ENTRY factor ADR-025 §7
//     explicitly blesses ("OTP-gated where it requires"). The two are
//     different factors at different points in the lifecycle, and
//     neither is the other's precedent.
//
// Deferral boundary (recorded here and in the commit body)
// -------------------------------------------------------
// The email service is a NOOP sender (journey/email.go:8-17): dev
// prints to the console, prod is a silent drop-and-nil unless forced.
// No real inbox exists, so the EMAIL-CLASS controls are deferred to
// the SMTP integration ticket and are NOT implemented here:
//
//   - per-email issuance rate limit,
//   - resend floor,
//   - per-IP issuance limit,
//   - verify-rate per IP.
//
// Consequence, stated rather than hidden: because issuance is
// unmetered here, a caller may resend after a void and buy a fresh
// 5-attempt budget — the bound that makes the attempt cap an actual
// bound lands with the deferred per-email issuance limit. What THIS
// slice carries is the verify-path model that stays live regardless
// of the email channel: unbiased 6-digit code, hash-at-rest record,
// 5-attempt cap with an indistinguishable post-void response, 24h
// crypto-random session, the enumeration posture, the read-only
// ceiling, and zero residue.
//
// The entry flow is dev-only in prod until the SMTP integration
// ticket lands: with no real sender and no ExistenceChecker wired,
// the send path takes the dummy path (no send) and every response
// stays uniform, so nothing about an address is observable either
// way.
//
// Zero residue, mechanically
// --------------------------
// The store is Valkey-only (the memory implementation in store.go is
// test-only, mirroring availability/memory_store.go). This package
// registers NO Bun model: it imports neither `bun` nor
// `internal/models`, so no table exists for AutoMigrate to create,
// nothing appears in PublicModels()/TenantModels(), and the anchor
// schema test has nothing to reflect on. The store is therefore
// structurally outside the anchor schema test per ADR-025 §7 — that
// exclusion is proven, not asserted, by
// TestEphemeralStoreOutsideAnchorSchema. Search-context preservation
// is CLIENT-SIDE (sessionStorage, the register-page pattern,
// apps/web/src/app/auth/register/page.tsx) and never a server-side
// provisional row: SessionRecord carries exactly {tag, issued_at,
// expires_at} and TestSessionRecordCarriesNoContext pins that.
package provisional
