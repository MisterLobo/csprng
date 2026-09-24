// Package cache provides the single reviewed Valkey connection path
// for service slices (TKT-163; first consumer: TKT-153 rate-limit
// counters via the availability.Counter port).
//
// Contract (normative, from TKT-163 Scope; ADR-023 is the design
// authority):
//
//   - Closed op-set: GET, SET with positive TTL, DEL exact-key only,
//     atomic INCR + first-create TTL in one round trip (Lua — no
//     read-then-write race), AUTH (dial-time HELLO), PING. No
//     scan/keys-class operations; anything outside this set is a
//     scope addition, not an interpretation. Client-side caching is
//     DISABLED (DisableCache: true, and DoCache/DoMultiCache are
//     never called — enforced by TestNoClientSideCaching).
//   - Keys: slug bound at construction; every key emitted carries
//     the {slug}: prefix (unprefixed keys rejected, never
//     formatted); identity material hashed (availability.
//     IdentityHash) — no PII in key names AND no PII in values.
//   - Errors: typed taxonomy (see errors.go); everything propagates
//     to the caller. The client never degrades-open; consumers map
//     any error to deny (rate limits) or degrade-with-log (slots).
//   - TLS: 6380 only, verify-full, no plaintext-6379 fallback.
//   - Credentials: VALKEY_PASSWORD precedence; absent-in-prod is a
//     fail-closed startup error; secrets never appear in errors,
//     logs, or metrics. This package takes no logger: log-free by
//     construction, so secret-in-logs holds structurally —
//     deny/degrade logging is the consumer's duty at its boundary.
//   - Pool/lifecycle: pool concretized from ADR-023:32 targets;
//     reconnect/backoff composed from internal/resilience (never
//     hand-rolled); Close lifecycle.
//
// Import direction (ADR-015 D1/D3): handlers and adapters may import
// internal/cache; domain files never do. The adapter imports the
// consumer port (internal/availability); never the reverse.
//
// Pointer (out of scope, do not migrate): the ad-hoc stdlib TLS
// probes at internal/provision/provisioner.go (provisionValkeyPrefix)
// and internal/server/health.go (valkeyChecker) stay raw/unwrapped
// per ADR-015 D4; probe migration belongs to TKT-091/094. Credential
// and trust *inputs* for all three consumers are unified in
// internal/config (TKT-169: password precedence + CA fail-closed
// loading); only the dials stay duplicated.
package cache
