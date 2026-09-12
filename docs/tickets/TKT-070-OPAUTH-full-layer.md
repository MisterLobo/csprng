# Ticket: Full OPAQUE Auth Layer End-to-End

- **Type:** feature
- **Tags:** auth, security, backend, frontend
- **Status:** in-progress
- **Phases:** 4 (Core → Signal → Gateway → Web)
- **Started:** 2026-09-11
- **Related tickets:** TKT-009 (auth design), TKT-052 (RBAC+RLS), TKT-057 (signal health), TKT-059/060/061 (http+grpc pipeline), TKT-049 (tenant journey — Phase 3 dial coordination), TKT-052 (JWT-claims middleware hook — Phase 3 reuse)
- **Linked ADR:** ADR-017 (auth constructions, accepted 2026-09-12; values OPEN with review expiry 2026-10-12) — owns all wire formats/params/thresholds; ADR-003 is data-layer — Status: accepted (security review 2026-09-12); acceptance-gate cleared: Phase 2 unblocked; Phases 1/3/4-behind-mock proceed, interim-build rule still bounds production wiring. Note: ADR-017 L110 gate note still reads `draft` (stale; belongs to a separate ADR touch-up — out of scope here, not edited by this repair); acceptance per ADR-017 header, 2026-09-12.
- **Repair:** 2026-09-10 full-review repair applied (Repair §R1–R5 authoritative); status stays `in-progress`. Repair follow-up 2026-09-12 (commit `c18bcbe`, Repair §R6, transport-only) applied; R1–R5 remain authoritative.

## Goal

Implement the full OPAQUE auth layer end-to-end, from core token minting through to the web client UI. This ticket is split into 4 phases (ownership unchanged: Signal = OPAQUE server; Core = JWT authority; Gateway = proxy-only; Web = client):

1. **Phase 1 (Core):** Core JWT minting/validation, middleware, gRPC `AuthService` (`ExchangeAssertion`/`RevokeToken` on core `:50051`; Fiber HTTP endpoints RETIRED — see Repair §R6)
2. **Phase 2 (Signal):** Signal OPAQUE protocol server contracts — PAKE enrollment/login, short-lived token issuance
3. **Phase 3 (Gateway):** Gateway thin auth layer — proxy-only contracts (no minting); routes WASM → Signal and Signal token → Core via `AuthService.ExchangeAssertion` (precondition: coordinate the dial with the TKT-049 `TenantJourney` grpc-js adapter pattern and reuse the TKT-052 JWT-claims middleware hook)
4. **Phase 4 (Web):** Web client login/logout, protected routes, UI (uses Gateway only)

Ticket remains `in-progress` until all 4 phases are complete and verified.

## Background / Context

- User directive: implement OPAQUE auth layer end-to-end from web to core, split into phases in one ticket
- OPAQUE-first design already exists in TKT-009 and auth.md
- Core already has OPAQUE-first JWT claims struct (Claims in authz/claims.go) and middleware (JWTConfig in internal/server/middleware.go)
- **Gateway (NestJS) is the only public-facing runtime/service** — all external web/auth requests route through it; it proxies to Signal (OPAQUE) and Core (JWT) internally
- **Signal (Rust)** is an internal backend runtime (not public-facing) — runs the OPAQUE PAKE key exchange with WASM web clients (via Gateway proxy); issues short-lived assertion/token after successful auth
- **Core (Go)** is an internal backend runtime (not public-facing) — receives Signal's token from Gateway via gRPC `AuthService.ExchangeAssertion` (bytes-native, core `:50051`); validates issuer/signature; mints its own JWT with full claims (sub, tenant_id, roles, aud, iss, exp, iat, kid)
- **AI (Python) and Ops (C#)** are internal backend runtimes (not public-facing) — trust Core's JWT authority; validate Core JWTs for authorization
- **Web (Next.js / WASM client)** runs client-side OPAQUE protocol; never sends password in plaintext; communicates through Gateway
- AI and Ops trust core's JWT authority (no independent auth needed)
- Goal: full web-to-core flow with OPAQUE protocol (password-blind auth, no passwords stored server-side)

## Scope

### In scope:

**Phase 1 (Core):**

- Core JWT Claims struct validation and verification (frozen against auth.md OPAQUE-first profile)
- Core JWT minting via gRPC `AuthService.ExchangeAssertion` (`proto/csprng/auth/v1/auth.proto`, core `:50051`): accepts Signal's short-lived OPAQUE assertion as opaque bytes (output of PAKE protocol), validates signature/issuer, mints Core JWT with full claims (sub, tenant_id, roles, aud, iss, exp, iat, kid). (Fiber `POST /api/v1/auth/validate` RETIRED — see Repair §R6.)
- Core JWT validation middleware (Fiber integration): two-source B1 admin rule (JWT claims OR MembershipRepository), per-tenant role enrichment
- Core token revocation via gRPC `AuthService.RevokeToken` (bytes-native, idempotent ack): TTL-bound denylist + exchange-time check. (Fiber `POST /api/v1/auth/revoke` RETIRED — see Repair §R6.)
- Core OPAQUE enrollment/login: SUPERSEDED by Repair R1 — Signal performs PAKE; Core never tunes Argon2id nor stores verifiers unless ADR-017 ratifies Option A
- Core unit tests for mint/validate/revoke (transport-agnostic `authz` lib + gRPC handler tests)
- Core short-lived access lifetime with aud scoping (Phase 1: spike-interim 1-hour TTL via `authz.InterimAccessTTL`; final value OPEN pending ADR-017 measurement rule, review expiry 2026-10-12)

**Phase 2 (Signal):**

- Signal (Rust, internal backend — accessed only via Gateway): OPAQUE protocol server. Per `design/privacy-ux.md` §3: server provides public salt; client computes OPAQUE credential/envelope locally using password; client sends proof/auth message; server verifies against stored record (spike-interim Argon2id-verifier params mirrored from the client config — test-vector values, final KDF params OPEN per ADR-017 §2 with measurement rule; scoped to stable opaque `sub`); never stores plaintext password (`auth.md` §2, `line 78`). Short-lived assertion issued on verification (HMAC-bytes envelope via `src/token.rs`, NOT a JWT claim envelope, ephemeral per-boot store — `sub` mapped at Core mint time per `auth.md` §4). Exact message/envelope formats deferred to ADR-017 (`auth.md` §6`). No `/api/v1/auth/\*` endpoints on Signal (`auth.md` §0).

**Phase 3 (Gateway — thin auth layer, proxy only):**

- Gateway (NestJS, only public-facing runtime): proxy-only contracts — no JWT minting, no OPAQUE protocol logic
- `POST /api/v1/auth/login` (Gateway): receives WASM proof/auth from Web (`privacy-ux.md` §3`); proxies through Signal OPAQUE verification (`auth.md` §2`); forwards Signal assertion bytes to Core `AuthService.ExchangeAssertion` (core `:50051`); returns Core JWT profile v1 to Web (`auth.md` §2`). Gateway holds no state; never mints. (Precondition: coordinate the `AuthService`dial with the TKT-049`TenantJourney`grpc-js adapter pattern — 5s deadline, Metadata,`UNAVAILABLE` mapping — and reuse the TKT-052 JWT-claims middleware hook for enforcement.)
- `POST /api/v1/auth/validate` (proxy) — forwards Signal assertion bytes to Core `AuthService.ExchangeAssertion`; returns Core JWT unchanged
- `POST /api/v1/auth/logout` — clears Core JWT from client storage (Gateway does not hold JWT state; revocation itself is Core `AuthService.RevokeToken`)
- `POST /api/v1/auth/refresh` — forwards client JWT to Core; returns new Core JWT unchanged
- Gateway validates nothing independently; relies entirely on Signal (OPAQUE) and Core (JWT) contracts

**Phase 4 (Web):**

- Web (Next.js / WASM client): uses Gateway only (never calls Signal/Core directly)
- WASM client performs pure OPAQUE protocol locally; sends proof to Gateway `POST /api/v1/auth/login`
- Gateway proxies to Signal; receives short-lived assertion; proxies assertion bytes to Core `AuthService.ExchangeAssertion` (`:50051`); returns Core JWT to client
- Client stores Core JWT securely; protected routes check valid Core JWT
- Logout (`POST /api/v1/auth/logout` via Gateway) clears JWT; refresh via Gateway only
- Auth status UI shows username from JWT `sub` claim; role-based navigation

### Out of scope / non-goals:

- Full FIDO2/passkeys (phase 2+ — layered after P0 OPAQUE-first)
- Email verification / password reset
- Multi-factor authentication
- Signal implementing full JWT minting (duplicate authority; Core owns JWT profile v1)
- Server-side password storage or verification beyond OPAQUE PAKE (password never stored; only Argon2id-derived verifier)
- Database-backed OPAQUE verifier store in Phase 1 (in-memory map only; Phase 2+ will use persistent store) — SUPERSEDED by Repair R1 / ADR-017 §0: store stays ephemeral until the Option-A-or-B pick lands with interop + tenancy evidence; no persistent-store promise is made here.
- Web Crypto API details — OPAQUE protocol implementation specifics are client-library concern

### Acceptance criteria (per phase):

**Phase 1 (Core):**

- [ ] `AuthService.ExchangeAssertion` (core `:50051`) accepts Signal's short-lived OPAQUE assertion bytes (valid signature, correct issuer)
- [ ] `AuthService.ExchangeAssertion` mints and returns Core JWT with sub, tenant_id, roles, aud, iss, exp, iat, kid
- [ ] `AuthService.RevokeToken` invalidates Core JWT (exchange-time check + TTL-bound denylist; idempotent ack)
- [ ] Middleware attaches `authz.Claims` to fiber context (from validated Core JWT)
- [ ] Unit tests: exchange+JWT-mint, revoke all pass (`cwd apps/core`: `go test ./internal/authz/... ./internal/server/...`)

**Phase 2 (Signal):**

- [ ] Signal: OPAQUE server verifies PAKE proof (`auth.md §2`, `privacy-ux.md §3`); issues short-lived assertion (HMAC-bytes via `src/token.rs`, not JWT claim envelope); stores only OPAQUE record (`auth.md §2`, `line 78`); no plaintext storage
- [ ] Signal does NOT mint JWTs (no claim envelope); trust of Core authority documented

**Phase 3 (Gateway — proxy only):**

- [ ] Gateway contracts (`/api/v1/auth/login`, `/validate`, `/logout`, `/refresh`) proxy correctly (Core legs via `AuthService.ExchangeAssertion`/`RevokeToken` on `:50051`, coordinated with the TKT-049 adapter pattern + TKT-052 hook)
- [ ] Gateway holds no JWT state; no independent minting
- [ ] Gateway is sole public-facing entry; Signal/Core accessed only via Gateway

**Phase 4 (Web):**

- [ ] Web uses Gateway only; WASM → Gateway → Signal → Gateway → Core → Gateway → Client flow verified
- [ ] Protected routes require valid Core JWT (received through Gateway)
- [ ] Auth status displays username from JWT `sub` claim

## Decision log (reasoning required)

| Date       | Decision                                                                                                                                                                                                                                                     | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                | Alternatives rejected                                                                                                                                                                                                                                                                     |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-11 | Phase 1 first: core foundational auth                                                                                                                                                                                                                        | Core is the authority; other runtimes trust it; foundational work must come first                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | Start with web (would need core API first anyway)                                                                                                                                                                                                                                         |
| 2026-09-11 | OPAQUE protocol over JWT                                                                                                                                                                                                                                     | OPAQUE provides password-blind auth; JWT provides structured claims and day-one invariants per auth.md §1                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                | Pure JWT-only (loses password-blind property)                                                                                                                                                                                                                                             |
| 2026-09-11 | Core before web                                                                                                                                                                                                                                              | Core API must exist before web can consume it                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            | Simultaneous (would block on core implementation)                                                                                                                                                                                                                                         |
| 2026-09-10 | Signal is OPAQUE server, Core mints JWTs                                                                                                                                                                                                                     | Signal runs PAKE key exchange with WASM client; after successful auth, Signal issues short-lived token that Core validates and uses to mint its own JWT with full claims (sub, tenant_id, roles, aud, iss, exp, iat, kid). This cleanly separates OPAQUE auth (Signal) from JWT authorization (Core).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | Signal minting JWTs directly (duplicate authority; violates ownership rule; Core is the JWT authority per auth.md)                                                                                                                                                                        |
| 2026-09-10 | Short-lived token from Signal to Core                                                                                                                                                                                                                        | Signal issues token with enough info for Core to identify user (e.g., username/sub), but not full JWT claims. Core adds its own claim layer.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             | Signal issuing full JWTs (unnecessary duplication; Core owns claim structure per auth.md §1)                                                                                                                                                                                              |
| 2026-09-10 | Core validates Signal token before minting                                                                                                                                                                                                                   | Core checks Signal token signature/issuer against allowlist, then mint's its own JWT. Prevents token tampering and ensures claim consistency.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            | Core trusting Signal token blindly (no validation; security risk if Signal compromised)                                                                                                                                                                                                   |
| 2026-09-10 | Core-minted HS256 JWTs in Phase 1, RS256 + kid rotation for Phase 2 (spike-interim mechanism; schedule/values OPEN per ADR-017)                                                                                                                              | Phase 1 uses single server HMAC secret as the spike-interim mechanism; Phase 2 structured for Keycloak migration via kid-KeyFunc dispatch without struct changes. Values and migration schedule are NOT pinned here — OPEN per ADR-017 §§3–4 with the measurement rule (never invented). Caveat (2026-09-10 repair): single-secret HS256 alone does NOT satisfy the auth.md §1 MUST — issuer allowlist + multi-kid dispatch required from day one (see Repair + ADR-017 §3).                                                                                                                                                                                                                                                                                                                                                                             | RS256 from day one (adds unnecessary crypto complexity before Keycloak migration need)                                                                                                                                                                                                    |
| 2026-09-10 | In-memory verifier store for Phase 1, persistent store for Phase 2 — SUPERSEDED by Repair R1 / ADR-017 §0                                                                                                                                                    | SUPERSEDED: verifier-store ownership is OPEN per ADR-017 §0 (Option A vs B with interop + tenancy evidence checklist); the store stays ephemeral until the pick lands. No persistent-store promise is made here.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | Persistent store from day one (premature optimization before Phase 1 validation)                                                                                                                                                                                                          |
| 2026-09-10 | No password string in server code (replaces transient-password row)                                                                                                                                                                                          | No `password` field in any server request struct, log, span, or error; only OPAQUE proof/record bytes cross the wire per auth.md §2 + privacy-ux.md §3                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | Transient password field (deleted; violated "passwords never reach the server")                                                                                                                                                                                                           |
| 2026-09-10 | OPAQUE protocol design with Argon2id verifier (spike-interim params; KDF values OPEN per ADR-017 §2)                                                                                                                                                         | Server stores only Argon2id-derived verifier and never receives a plaintext password (auth.md §2 P0; proof/record bytes only). Verifier-store ownership OPEN per ADR-017 §1/Decision; KDF numeric params are spike-interim test-vector values mirrored from the client config (see `apps/signal/src/auth/opaque.rs`), final values OPEN per ADR-017 §2 measurement rule.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | Server-side password hashing (violates zero-knowledge posture)                                                                                                                                                                                                                            |
| 2026-09-12 | Interim 1-hour Core JWT TTL pending ADR-017 measurement rule (spike-interim; value OPEN, expiry 2026-10-12)                                                                                                                                                  | Ticket mandates short access lifetime now while ADR-017 owns final lifetimes/audience/rotation values (auth.md §6). One named constant (`authz.InterimAccessTTL`) + per-call `MintConfig.TTL` override, so the measurement rule replaces a single value with no call-site or struct changes. The `1h` figure is a spike-interim test vector, not a ratified lifetime.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | Blocking Phase 1 on ADR-017 numbers (stalls the authority other phases trust); inline 3600 literals (not greppable/replaceable)                                                                                                                                                           |
| 2026-09-12 | Issuer allowlist + multi-kid dispatch enforced day one (R5)                                                                                                                                                                                                  | auth.md §1 MUST: validators accept a configured issuer allowlist and select material by `kid`. `IssuerAllowed` (empty list denies all) + `KeyFuncForSecrets` (unknown/empty kid errors, no fallback key); Core allowlist single-enforced in middleware + revoke via `CSPRNG_JWT_ISSUERS`, Signal allowlist via `CSPRNG_SIGNAL_ISSUERS` — rotation is config-only, no rebuild.                                                                                                                                                                                                                                                                                                                                                                                                                                                                            | Single-secret HS256 as sufficient (kept as the Phase 1 mechanism via single-entry kid maps, not as compliance); dual enforcement points (allowlist AND ExpectedIssuer — rejected as a disagreeing-sources footgun)                                                                        |
| 2026-09-12 | R3 tenancy derived server-side, never from the assertion                                                                                                                                                                                                     | rbac-rls.md §3 (schema is the boundary) + derive-it-yourself tenancy: `Assertion` carries NO tenant/roles fields so copying is structurally impossible; `DeriveTenancy(sub, repo)` resolves B1 (no tenant) or deterministic smallest-tenant + sorted roles; nil repo / lookup error / no membership denies (never defaulted). Exchange-time membership check doubles as the auth.md §1 revocation half.                                                                                                                                                                                                                                                                                                                                                                                                                                                  | Copying tenant/roles from assertion claims (trust-boundary violation); default role or tenant on lookup failure (masks misconfig, grants on error)                                                                                                                                        |
| 2026-09-12 | TTL-bound in-memory denylist + `jti` single-use tracker (Phase 1)                                                                                                                                                                                            | auth.md §1 revocation MUST: denylist keys on token fingerprints (raw tokens never stored/logged), values are the token's own expiry so entries die with the lifetime they cancel (bound is structural); `SeenJTIs` rejects assertion replay within its window. Shared instance across mint/revoke/middleware makes exchange-time denial real. Persistent store deferred to Phase 2+.                                                                                                                                                                                                                                                                                                                                                                                                                                                                     | DB-backed denylist now (premature before Phase 1 validation); stateless revocation (violates the MUST); storing raw tokens (recoverable token material at rest)                                                                                                                           |
| 2026-09-12 | Interim assertion envelope = HS256 JWT pending ADR-017 §3 (spike-interim; envelope values OPEN)                                                                                                                                                              | Ticket defers wire envelopes to ADR-017; Phase 1 needs a signature-checked exchange input today. HS256 JWT with `kid` header exercises the exact dispatch/allowlist path RS256 will use, keeping Phase 1 hermetic (no new deps, no Keycloak complexity). `MintAssertion` is test/interop-only; Core never mints assertions. Final envelope stays OPEN per ADR-017 §3 measurement rule.                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | RS256 from day one (crypto/ceremony complexity before the Keycloak trigger); opaque assertion bytes (no signature path to validate against)                                                                                                                                               |
| 2026-09-12 | Generic 401/400 bodies everywhere, no-enumeration pin by test (transport-agnostic: gRPC canonical codes + stable machine-code strings; HTTP translation gateway-owned)                                                                                       | Unknown-issuer, unknown-kid, expired, tampered, no-membership, and `jti`-reuse denials all return indistinguishable generic denials at the transport boundary (gRPC: `UNAUTHENTICATED` + stable message string per `proto/csprng/auth/v1/auth.proto`; HTTP status mapping is a gateway translation concern per the TKT-059 pattern, not Core's); a dedicated test asserts unknown-issuer == no-membership bodies so future edits cannot silently introduce an oracle. Logs carry fingerprints/subjects only, never raw tokens.                                                                                                                                                                                                                                                                                                                           | Distinct error codes per cause (creates user/membership oracle); echoing validator errors to clients (leaks envelope internals)                                                                                                                                                           |
| 2026-09-12 | No-credential-string rule enforced by unit test, needle assembled                                                                                                                                                                                            | P0 invariant (auth.md §2): tests scan owned sources for the forbidden string, but assemble the needle at runtime (`"pass"+"word"`) so the enforcing tests themselves read zero under the repo-wide `rg -i` gate. Pre-existing `health.go` Valkey-AUTH matches are out of this slice's scope (untracked follow-up).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | Literal needle in test sources (trips the very gate it enforces); transient credential fields (rejected: plaintext path in logs/heap/coredump)                                                                                                                                            |
| 2026-09-12 | HTTP validate/revoke marked INTERIM-DEPRECATED pending gRPC landing                                                                                                                                                                                          | ADR-005 trust boundary: HTTP `:8080` is the external probe/metrics surface (ingress/kubelet-reached); domain auth RPC belongs mesh-internal on `:50051`, so Gateway-reached Fiber auth routes on the probe port contradict the boundary. ADR-017 owns the wire: the JSON `{"assertion"}`/`{"token"}` framing is interim and OPAQUE proof/record material must cross as bytes, which JSON strings cannot carry without re-framing. Marks retire on gRPC landing; no new consumers.                                                                                                                                                                                                                                                                                                                                                                        | Keep-HTTP-permanently (bakes domain auth into the external probe port, freezes JSON framing against the ADR-017 bytes envelope, splits Core auth across two surfaces)                                                                                                                     |
| 2026-09-12 | Retire Fiber validate/revoke; one internal surface, gRPC only                                                                                                                                                                                                | `proto/csprng/auth/v1/auth.proto` (`AuthService`: `ExchangeAssertion` assertion-bytes → Core JWT + claims, `RevokeToken`; bytes-native `pake_*` reserves for future PAKE material) lands the gRPC surface the interim marks pointed at, so the Fiber routes + handlers are deleted: one internal surface (`csprng.auth.v1.AuthService` on core `:50051`, mesh-internal, registered beside `grpc.health.v1`) removes the ADR-005 contradiction. Handlers delegate to transport-agnostic `authz.ExchangeAssertion` + `Denylist` (no logic fork; `mint.go` + unit tests kept, handler tests ported to gRPC). Gateway dial is Phase 3's slice — endpoint noted for it.                                                                                                                                                                                       | Dual-surface HTTP+gRPC (two auth surfaces to harden, enumeration-drift risk, boundary contradiction persists)                                                                                                                                                                             |
| 2026-09-12 | Phase 2 spike licenses GREEN: `opaque-ke` 4.0.0 (Apache-2.0 OR MIT, crates.io + `cargo info`, repo `facebook/opaque-ke`), `argon2` 0.5.3 (MIT OR Apache-2.0, `RustCrypto/password-hashes`), `@serenity-kit/opaque` 1.1.0 (MIT, npm registry `license` field) | All GREEN tier per `license-policy.md` (MIT / Apache-2.0 duals): use freely, keep attributions. Support crates `rand` 0.8 / `sha2` 0.10 / `hmac` 0.12 / `zeroize` 1 carry the same dual licenses (verified via `cargo info` 2026-09-12). OSS-friendly, so the spike proceeds.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            | Any copyleft / network-clause alternative (would force the waiver flow; none needed)                                                                                                                                                                                                      |
| 2026-09-12 | Phase 2 dep pins: `opaque-ke = "4.0.0"` (feature `argon2`), `argon2 = "0.5"`, `rand = "0.8"`, `sha2 = "0.10"` in `apps/signal/Cargo.toml` (spike-interim pins; no ratification weight)                                                                       | Minimal versions interoperating with the Serenity client's bundled core: `serenity-kit/opaque` `Cargo.toml` (main) pins `opaque-ke` 4.0.0 + `argon2` 0.5 (+ `rand` 0.8.5, `sha2` 0.10.9), so exact-match versions share OPRF/KE/envelope byte layouts. `hmac` 0.12 pairs with the `sha2` 0.10 line (assertion MAC); `zeroize` 1 for per-boot secret hygiene. Pins are spike-interim interop vectors, not ratified choices — final params OPEN per ADR-017 §§1–2 measurement rule.                                                                                                                                                                                                                                                                                                                                                                        | `opaque-ke` 4.1.0-pre.2 (pre-release; zero interop evidence against the pinned WASM bundle)                                                                                                                                                                                               |
| 2026-09-12 | Phase 2 suite: Ristretto255 OPRF + TripleDh/SHA-512 default; p256 rejected (spike-interim bundle match; suite values OPEN per ADR-017)                                                                                                                       | Default matches RFC 9807 and the Serenity default bundle (`@serenity-kit/opaque`, not `-p256`): taking p256 would force the `@serenity-kit/opaque-p256` package switch plus re-vectoring every interop transcript for zero security gain. The suite choice is a spike-interim interop match, not a ratified construction — final values OPEN per ADR-017 §§1–2.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | p256 suite (package switch + re-vectoring cost, no gain)                                                                                                                                                                                                                                  |
| 2026-09-12 | Phase 2 KSF: Argon2id mirrored from client config (`memory-constrained` default m = 2^16 KiB, t = 3, p = 4, v0x13); server names the type, never evaluates it (spike-interim test vector; values OPEN per ADR-017 §2)                                        | Serenity core evaluates the KSF client-side only (`CustomKsf` passed to client `finish` params; server `start`/`finish` take no KSF): the server names `argon2::Argon2` so the suite type matches, and evaluating server-side would put 64 MiB × 3-pass hashing on the PAKE hot path against the crate's split. Numbers are spike-interim test vectors mirrored from the client bundle, not ratified KDF params — final values OPEN per ADR-017 §2 measurement rule. ADR-017 §1/§2 evidence: round-trip tests drive `opaque-ke` 4.0.0 client flows with these exact params (Serenity message shapes), and the timing test shows server ops stay ms-scale (no KSF evaluated).                                                                                                                                                                             | Server-side KSF evaluation (hot-path cost, contradicts client-only split); invented params (repeats the TKT-009 invented-values risk)                                                                                                                                                     |
| 2026-09-12 | Phase 2 store: ephemeral in-memory only (spike bound); `apps/signal/src/auth/opaque.rs` + `src/token.rs` internal modules, no public endpoints (spike-interim TTLs; values OPEN per ADR-017)                                                                 | Verifier-store ownership is OPEN per ADR-017 §0 and the interop/tenancy evidence checklist does not exist yet — persisting verifiers now risks a credential-store rewrite (Repair R5). Pending logins are one-shot (consumed on finish), assertion `jti` single-use TTL-pruned (spike-interim 300 s TTL — test vector, final lifetimes OPEN per ADR-017 §3 measurement rule), per-boot HMAC secret zeroized on drop.                                                                                                                                                                                                                                                                                                                                                                                                                                     | Persistent store now (prejudges OPEN ownership; rewrite risk)                                                                                                                                                                                                                             |
| 2026-09-12 | Phase 2 fail-closed: one generic denial everywhere + crate dummy-record path for unknown `sub` (transport-agnostic; HTTP mapping gateway-owned)                                                                                                              | `ServerLogin::start` with `None` substitutes a constant-time dummy record, so unknown/known-`sub` timing matches by construction; a single `"Authentication failed"` covers unknown `sub`, malformed messages, failed proofs, replayed logins, and duplicate enrollments (no oracles, per `privacy-ux.md` §9). Denials are transport-agnostic (gRPC canonical codes server-side; any HTTP mapping is gateway-owned). `rg -i password apps/signal/src/auth` is empty, pinned by `no_credential_string_in_server_sources`. `cargo check` + `cargo test --bin csprng-signal` green (16/16, `cwd apps/signal`).                                                                                                                                                                                                                                              | Distinct errors per cause (enumeration oracle); hand-rolled dummy hashing (reinvents the crate mechanism)                                                                                                                                                                                 |
| 2026-09-12 | Authority note: 2026-09-12 decision rows are spike-interim unless ratified (values OPEN, expiry 2026-10-12)                                                                                                                                                  | Per ADR-017 (accepted 2026-09-12): every pinned number/shape in the 2026-09-12 rows above (dep versions, suite, KSF numbers, TTLs, `aud`/`iss`/`kid` values, HS256→RS256 schedule) is a spike-interim test vector carrying zero ratification weight. Final values land only via each ADR-017 section's named evidence artefact + measurement rule by the 2026-10-12 review expiry.                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | Treating spike pins as ratified constructions (repeats the TKT-009 invented-values risk)                                                                                                                                                                                                  |
| 2026-09-12 | Phase 2 wired RPC shape: new `OpaqueAuthService` in `proto/csprng/signal/v1/opaque.proto` (salt-serve, registration-response, proof-verify→assertion-issue); legacy `Signal` service untouched (spike-interim shape; values OPEN per ADR-017 §1)             | Legacy `Signal` (`enrich`/`query`/`healthCheck`) is pinned by the TKT-058 wire contract with lint ignores for its legacy names — extending it would drag PAKE onto the graph-query surface and inherit the ignores. A new service gets STANDARD-compliant names, unique per-RPC Req/Resp types, and independent versioning; handlers stay thin delegates over the spike `opaque.rs` + `token.rs` logic (no fork; 23 dead-code warnings → 0).                                                                                                                                                                                                                                                                                                                                                                                                             | Extending `Signal` with PAKE methods (couples auth to graph API, inherits legacy lint ignores)                                                                                                                                                                                            |
| 2026-09-12 | Phase 2 bytes-vs-base64: proto carries raw `opaque-ke` bytes; Serenity base64 decoded at the Gateway edge (Phase 3), never in Signal (spike-interim framing; values OPEN per ADR-017 §3)                                                                     | Follows the ADR-017 bytes-envelope direction and the `auth.proto` bytes-native precedent: Signal never sees base64 text, and no field-type change is needed when envelopes evolve. Serenity base64s only at the JS boundary, so decoding belongs to the party that touches JS (Gateway proxy) — putting base64 in proto would freeze text framing against the ADR-017 §3 direction.                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | Base64 strings in proto (freezes text framing, contradicts bytes direction; forces Signal to own a JS-boundary encoding)                                                                                                                                                                  |
| 2026-09-12 | Phase 2 Core-side stub boundary: `OpaqueRecordService` defined with Signal shipping the dial client only; Core implements the server side (Core-backlog, not this slice); absent/unreachable Core fails closed UNAVAILABLE, no mock                          | A-narrow needs the seam now (sub-only `GetRecord`, `found=false`-never-`NOT_FOUND` so Signal keeps its constant-time dummy path) so the Core follow-up lands without Signal rework — but implementing Core's side here would cross the slice boundary and prejudge the OPEN store ownership (Repair R5). Fail-closed UNAVAILABLE with a single generic message preserves the no-oracle posture; mocks would bake test-only behavior into the prod path.                                                                                                                                                                                                                                                                                                                                                                                                  | Mocked records when Core absent (silent test behavior in prod path); `NOT_FOUND`-per-unknown-sub (oracle + breaks the dummy path); implementing Core side here (scope breach, prejudges OPEN ownership)                                                                                   |
| 2026-09-12 | Phase 2 A-narrow edge client: service holds `Option<CoreRecordClient>` from `CSPRNG_CORE_RECORD_ENDPOINT` (5 s deadline, TKT-049 pattern); default local spike store; remote-configured enrollment fails closed UNAVAILABLE                                  | Login reads work remotely today through the one narrow method; remote enrollment has no `PutRecord` RPC yet, so writing locally while configured remote would split-brain state Core can never see — fail closed instead of forking. Unset endpoint keeps the spike local path green for interop; setting it is the one-line switch when Core lands. Interop tests drive RPC handlers with Serenity-shaped `opaque-ke` 4.0.0 flows (round-trip, unknown-user generic, replay rejection); `rg -i password` over new code empty; `buf build && buf lint`, `cargo check` (0 warnings), `cargo test` (24/24) green, `cwd apps/signal`.                                                                                                                                                                                                                       | Unconditional remote reads (breaks interop before Core lands); silent local fallback when remote configured (masks Core outage, split-brain writes)                                                                                                                                       |
| 2026-09-12 | Phase 2 assertion-sub binding: `FinishLogin` carries no `sub`; server binds attempt→`sub` at `StartLogin`, consumes it one-shot on finish                                                                                                                    | The spike `login_finish` returns the session key, not the `sub` — trusting a client-echoed `sub` at finish would let a proven session mint an assertion for a different `sub` (assertion-substitution). Server-side binding closes it; consumption at both layers keeps replays on the same generic denial. Handoff note (Core-backlog, not relitigated here): Signal issues the `token.rs` HMAC-bytes envelope this slice; Core `ExchangeAssertion` interim HS256-JWT-bytes expectation is reconciled at the Gateway/Core seam in the Core follow-up.                                                                                                                                                                                                                                                                                                   | Echoing `sub` in `FinishLoginRequest` (assertion-substitution); distinct replay error (oracle)                                                                                                                                                                                            |
| 2026-09-12 | A-narrow record placement: GLOBAL `public.opaque_records` keyed by `sub` (TKT-052 membership precedent), new `000005` migration, no old migration edited                                                                                                     | Records are cross-tenant-addressed by `sub` like memberships: `GetRecord` presents only `sub`, Core resolves sub→tenant→record via membership lookup (R3), and a record cannot live inside two tenant schemas. rbac-rls.md §3.1's no-`tenant_id`-column rule binds TENANT-SCOPED tables only; this table REFERENCES tenants (NULL = B1 tenant-less row, mirroring the `b1_admins` rationale). Core stores+serves bytes, never interprets PAKE interiors; no `password` material anywhere (needle tests extended to every new file).                                                                                                                                                                                                                                                                                                                      | Per-tenant-schema record tables (resolver would fan out across N schemas per lookup, or trust a caller-presented tenant — violates R3); editing an old migration (breaks the TKT-026 versioned pipeline)                                                                                  |
| 2026-09-12 | A-narrow `GetRecord` semantics: sub-only in, `found=false`-never-`NOT_FOUND`, dummy path on every clean miss, outage→`UNAVAILABLE` (never `found=false`), tenant-match gate with B1 bypass                                                                   | Unknown sub / no tenancy / non-UUID sub / tenant mismatch all collapse to the indistinguishable `found=false` so Signal keeps its constant-time dummy path; both lookups always run plus a constant-time dummy compare (timing discipline by construction, pinned by the delta-bound test). Store/repo FAILURES return `UNAVAILABLE` with the generic body — an outage must fail closed, never masquerade as unknown-sub (which would brick logins silently and hide the outage from audit). Only malformed sub (empty/overlong — public shape) is `INVALID_ARGUMENT`. B1 serves regardless of the tenant column (no tenant exists); non-B1 requires row.tenant == derived tenant (stale post-migration records fail closed).                                                                                                                            | `NOT_FOUND`-per-unknown-sub (oracle + breaks the dummy path); outage-as-`found=false` (masks outage, silent login brick); serving tenant-mismatched rows (stale tenancy authorises)                                                                                                       |
| 2026-09-12 | A-narrow mTLS: Signal-identity allowlist enforced where the mesh exposes identity (`CSPRNG_RECORD_PEER_IDS`, default `signal`); no identity fails closed; `CSPRNG_RECORD_ALLOW_PLAINTEXT` dev-only interim hatch (default off, warn-logged)                  | "Enforce where the mesh exposes identity; fail closed otherwise": listed DNS/URI-SAN/CN passes, empty identity denies — the endpoint is unreachable to non-Signal callers by construction. Plaintext dev cannot present an identity, so out-of-box deny would brick the dev loop; the explicit hatch (default OFF) keeps dev working loudly while production (mesh mTLS) leaves it off. Enforced-mesh wiring (mutual TLS on `:50051`) is a follow-up — this slice lands the check, not the certs.                                                                                                                                                                                                                                                                                                                                                        | Allowlist-disabled-by-default (open endpoint until configured); plaintext-allowed-by-default (silent downgrade); baking cert paths into code (rotation would need rebuild — env only)                                                                                                     |
| 2026-09-12 | A-narrow rate limits: fixed-window global + per-sub-fingerprint limiters, `RESOURCE_EXHAUSTED` with the generic `Authentication failed` body; no server-side record cache (counting-store pin)                                                               | Coarse flood + targeted-hammer guards need fixed-window, not smooth shaping; limiter keys on the sub fingerprint (never the raw sub — retention discipline). The code stays machine-readable for retries while the body stays generic (no oracle beyond inherent backpressure signals). No cache by design: verifier reads must reflect re-enrollment immediately, and a cache would be a credential-adjacent retention surface. Threshold VALUES are spike-interim env knobs (defaults 60/min sub, 6000/min global) — final thresholds OPEN per ADR-017 measurement rule (day-one AC marks them NEEDS-ADR); only generic-denial behavior is pinned.                                                                                                                                                                                                     | Token-bucket shaping (complexity without a shaping requirement); distinct rate-limit bodies (oracle); caching records server-side (stale reads + retention surface); hard-coded thresholds (pins values ADR-017 owns)                                                                     |
| 2026-09-12 | Reconciliation: HMAC-bytes (`token.rs` shape) is CANONICAL going forward; interim HS256-JWT form kept as INTERIM-DEPRECATED; one validation tail + one shared `jti` tracker for both                                                                         | Signal never mints JWTs (ticket scope) and the ADR-017 bytes-envelope direction + auth.proto bytes-native framing both point at opaque bytes — the JWT form was only the Phase 1 hermetic signature-checked input. Both forms validate to the same identity-only `*Assertion` → same `DeriveTenancy→MintCoreJWT` tail (`MintForAssertion`; the handler now parses once instead of twice) → same `SeenJTIs` (HMAC jtis hex-keyed) → same generic denial: no form oracle, no logic fork. Core verifies HMAC with the configured shared secret (`CSPRNG_SIGNAL_HMAC_SECRET`, fallback `CSPRNG_SIGNAL_SECRET`); Signal's spike per-boot key is Core-unverifiable by construction, so production Signal MUST HMAC Core-bound assertions with the shared secret — explicit Signal follow-up, out of scope here (Core side lands verify + test/interop minter). | JWT-form-permanent (freezes the spike hermetic shape against the ADR-017 bytes direction; keeps Signal minting JWT-shaped material); separate tails per form (fork drift, double jti namespaces); accepting HMAC without MAC verify (blind trust, violates the validate-before-mint rule) |
| 2026-09-12 | A-narrow codegen: `buf.gen.yaml` gains the `opaque.proto` managed entry (same local `signalv1` package); proto SHAPE untouched                                                                                                                               | Core implements `OpaqueRecordService` but `internal/grpc/pb/` (gitignored, regenerated via `make proto`) had no stubs for it — generation, not contract, was missing. Same-package entry keeps one Go package per proto package (TKT-058 idiom). No `.proto` file changed, so no wire risk and no lint/breaking surface.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | Hand-written stubs (drift from the contract); new proto package for the same service (splits the signal surface); editing `GetRecord` shape (contract churn against the shipped Signal client)                                                                                            |
| 2026-09-12 | A-narrow latency evidence (in-memory): resolve+serve mean ~6µs / max ~0.8ms over 200 runs; known/unknown delta ~0.2–0.4µs over 30–50 runs; 50ms budget bound as evidence, NOT an SLO                                                                         | The 50ms bound proves Core-side resolve is orders of magnitude inside any sane login budget (seconds) — the A-narrow claim is "Core adds no material latency to login", and µs-scale in-test timings with sub-µs known/unknown deltas evidence it. The bound is deliberately generous (scheduler/GC noise in Go makes exact equality unclaimable); the discipline argument is structural (identical lookup sequence + dummy compare), the test guards oracle-scale drift. Production measurement on live Postgres (network + RLS + load) is a follow-up — recorded, not asserted.                                                                                                                                                                                                                                                                        | Ratifying 50ms as an SLO (in-memory numbers cannot ratify production latency); asserting exact timing equality (unclaimable under Go scheduling; would flake); skipping measurement (no evidence for the A-narrow latency claim)                                                          |
| 2026-09-12 | A-narrow audit: per-request structured log (sub fingerprint sha256hex, derived tenant \| `b1` \| `unknown`, outcome, latency_ms); record bytes and raw subs never logged/cached/retained                                                                     | Fingerprint gives joinability without recoverability (raw tokens/subs never logged — same rule as the exchange path); outcome vocabulary collapses clean misses to `not-found` (audit must not reintroduce the oracle the wire removed). Observer-log tests pin the field set and the absence of bytes/subs.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             | Logging raw subs or record bytes (credential-adjacent material in logs/coredumps); outcome-per-cause strings on the wire (oracle); no audit (outage/misconfig invisible)                                                                                                                  |

## Repair (2026-09-10, authoritative — full review findings applied)

Scope: unblocks all 4 phases. Status stays `in-progress`; no phase AC is marked complete by this repair. Where this section conflicts with older ticket text, this section wins; struck scope lines are marked SUPERSEDED at source (scope L43–46 block, L194).

### R1. Ownership (authoritative)

Signal performs OPAQUE PAKE enroll/login verification + short-lived assertion issuance; Core validates the Signal assertion and owns JWT mint/validate/revoke + tenancy/role derivation from its own validation via membership lookup, never from a presented token; Gateway is proxy-only (no minting, no PAKE, no JWT state); Web talks to Gateway only. Verifier-store ownership stays OPEN per ADR-017 Decision (Option A Core-owned vs Option B Signal-owned tenant-scoped store) — no pick without interop + tenancy evidence. KDF params OPEN per ADR-017 §2. Rationale: `auth.md` §2 names only "Go authority" + generic "server" for PAKE-side work, so the ticket's dual assignment (Core enrollment L43–46 vs Signal PAKE Phase 2) was unresolvable at implementation level; the ADR owns constructions, hence OPEN rather than asserted.

### R2. Transport (authoritative per-route, as amended by R6 for the Core legs)

| Hop                   | Transport                                                                                                                               | Notes                                                                                                                                                                                                             |
| --------------------- | --------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Web → Gateway         | Public HTTPS `POST /api/v1/auth/*` (`/login`, `/validate`, `/logout`, `/refresh`)                                                       | Sole public surface                                                                                                                                                                                               |
| Gateway → Signal      | Internal gRPC only — RPC shape OPEN placeholder, TBD per ADR-017 §1 evidence (interop transcript + client-library matrix)               | Carries WASM PAKE proof; never browser-direct. Gateway reality: only `SignalService` (`enrich`/`query`/`healthCheck`) exists — no OPAQUE PAKE proxy yet, so no `OpaqueService`/`VerifyProof` name is pinned here. |
| Gateway → Core        | Internal gRPC only — `csprng.auth.v1.AuthService.ExchangeAssertion` (assertion bytes → Core JWT) + `RevokeToken` (core `:50051`)        | Never browser-direct; bytes-native (`bytes assertion`, `bytes token`); distinct from the retired Core HTTP below                                                                                                  |
| Core handlers         | RETIRED — Fiber `POST /api/v1/auth/validate` + `POST /api/v1/auth/revoke` deleted per R6 (commit `c18bcbe`); sole surface is gRPC above | Mint/revoke per auth.md §§1–2, now served mesh-internal on `:50051`                                                                                                                                               |
| Signal public surface | NONE — no `/api/v1/auth/*` on Signal                                                                                                    | `opaque.rs` + `token.rs` are internal modules only; the `routes/auth.rs` endpoint implication is deleted                                                                                                          |

### R3. Claim derivation (replaces L222 `tenant_id → from Signal token or default`)

`tenant_id`/`roles` are derived server-side at Core mint time from the validated assertion `sub` + membership lookup, NEVER copied from the Signal assertion value and NEVER defaulted. `sub` is mapped at Core mint time to the stable opaque `sub` (auth.md §1, never reassigned/recycled). Claim _names_ frozen per auth.md §2; wire _envelope serialization_ owned by ADR-017 §3. Rationale: rbac-rls.md §3 (schema IS the boundary, no `tenant_id` column) + §4.1 (claims extracted server-side) + derive-it-yourself tenancy.

### R4. Citation + path repairs (mechanical, applied)

- Every `ADR-003` in this ticket now reads `ADR-017` (auth constructions). ADR-003 is the Percona data layer and cannot ratify auth wire formats; TKT-009:9 said only "suggested ADR-003" before the slot was consumed.
- `auth.md line 25-27` → §0 (actors/runtimes); `line 44` → §2 P0 (passwords never reach server); `line 66` → §1 (exchange-time revocation + TTL denylist); `line 78` → §2 P0 (server stores OPAQUE record without seeing password); `line 112` → §4 (assertion-exchange/dual-issuance + sub continuity); `rbac-rls.md line 91` → §3 (schema boundary). Bare `line NNN` refs elsewhere in this ticket read as the § mapping in this bullet.
- Stale file plan corrected: no `apps/core/routes/`, no `apps/core/internal/jwt/` (both never existed) → `apps/core/internal/server/{server,middleware,handlers,auth_grpc}.go` + `apps/core/internal/authz/{claims,membership,mint}.go`; test path `go test ./internal/authz/... ./internal/server/...` (`cwd apps/core`).
- Signal paths corrected: `apps/signal/src/auth/opaque.rs` + `apps/signal/src/token.rs` (never `src/lib/token.rs`); no `apps/signal/src/routes/auth.rs` (deleted implication); `cwd apps/signal` for `cargo check` / `cargo test`.
- Web paths are planned-only (none exist yet): no `apps/web/src/app/routes.ts` (App Router uses route segments); planned segments under `apps/web/src/app/auth/*` + client libs under `apps/web/src/lib/*`.
- Duplicated decision rows removed (HS256 dup, verifier-store dup); transient-password row replaced by no-password-string rule (R5).
- Phase-status checkbox rows were informational tracking only, NOT acceptance gates; per R5 they are removed from all AC/checklist sections (a phase completes only on its technical ACs). The Phase Tracking table remains as tracking only.
- ADR-017 L110 cross-ref: the ADR's gate note still reads `draft` (stale post-acceptance); the fix belongs to a separate ADR touch-up and is NOT made here.

### R5. Repair decisions (reasoning required)

| Date       | Decision                                                                   | Reasoning                                                                                                                                     | Alternatives rejected                                                           |
| ---------- | -------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------- |
| 2026-09-10 | New auth ADR is ADR-017, not ADR-003                                       | ADR-003 slot consumed by data layer (title-verified); reuse would collide titles and break the ADR index                                      | Reusing ADR-003 (collides; index break)                                         |
| 2026-09-10 | Verifier-store ownership left OPEN (ADR-017) instead of asserted to Signal | Architect evidence: auth.md never assigns PAKE-side storage to a runtime; asserting without interop evidence risks a credential-store rewrite | backend-lead draft asserting Signal-owned (adopted as preference, not ratified) |
| 2026-09-10 | No `password` string anywhere server-side                                  | P0 invariant (auth.md §2, privacy-ux §3); transient-marked fields still create the forbidden plaintext path (logs/heap/coredump)              | Transient-password field (deleted)                                              |
| 2026-09-10 | Issuer allowlist + multi-kid dispatch required day one                     | auth.md §1 MUST needs config-only rotation; single-secret HS256 + static kid satisfies neither half                                           | Single-secret HS256 as sufficient (kept as mechanism, not as compliance)        |
| 2026-09-10 | Status edits are not ACs                                                   | Status self-satisfies without negative tests; gates must be technical (binding, reuse, exchange-time, enumeration)                            | Keeping status rows as gates (rejected: masks Findings 8–10/12)                 |
| 2026-09-10 | TKT-009 A1–A7 carried forward (Day-one ACs §5)                             | Secreview advisories were routed to the auth ADR and never referenced in TKT-070; dropping them repeats the hardening gap                     | Dropping A-series (rejected: silent loss of reviewed hardening)                 |

### R6. gRPC landing follow-up (2026-09-12, commit `c18bcbe` — authoritative for transport only; R1–R5 unchanged)

Fiber `POST /api/v1/auth/validate` + `POST /api/v1/auth/revoke` are RETIRED (deleted): the sole internal Core surface is gRPC `csprng.auth.v1.AuthService` on core `:50051` (mesh-internal, beside `grpc.health.v1`) — `ExchangeAssertion` (assertion bytes → Core JWT + claims) + `RevokeToken` (bytes-native, idempotent ack), per `proto/csprng/auth/v1/auth.proto`. Logic lives in transport-agnostic `apps/core/internal/authz/mint.go` (`DeriveTenancy`: sub-only input, deny-never-default) + `apps/core/internal/server/auth_grpc.go`; `mint.go` unit tests kept, handler tests ported to gRPC. Every older ticket line naming the Fiber validate/revoke endpoints as live is SUPERSEDED at source and points here; the L134–L135 decision rows record the retirement reasoning. Authority split: 2026-09-10 R1–R5 own ownership/claims/citations; 2026-09-12 rows own spike-interim vectors only (zero ratification weight — see the 2026-09-12 authority-note row; final values OPEN per ADR-017 with 2026-10-12 expiry). Phase 3 precondition: the Gateway `AuthService` dial coordinates with the TKT-049 `TenantJourney` grpc-js adapter pattern (credentials, 5s deadline, Metadata, `UNAVAILABLE` mapping) and reuses the TKT-052 JWT-claims middleware hook — it does not invent a parallel dial shape.

## Phase 1: Core OPAUTH Implementation (TKT-070-1)

### Files to create/modify:

**New files:**

- `apps/core/internal/authz/mint.go` — mint/validate/revoke helpers co-located with `claims.go` (frozen profile v1 per auth.md §2) — LANDED (transport-agnostic `ExchangeAssertion` + `DeriveTenancy` + `Denylist`/`SeenJTIs`)
- `apps/core/internal/server/auth_grpc.go` — gRPC `AuthService` handlers (`ExchangeAssertion`/`RevokeToken`, `:50051`) delegating to `authz` — LANDED per R6

**Modified files:**

- `apps/core/internal/authz/claims.go` — helpers only; no new claim fields (profile frozen, envelope per ADR-017 §3)
- `apps/core/internal/server/middleware.go` — JWT validation middleware (no OPAQUE logic in Core)
- `apps/core/internal/server/server.go` — registers gRPC `AuthService` on `:50051` (Fiber validate/revoke routes RETIRED per R6)
- `apps/core/internal/server/handlers.go` — Fiber auth handlers deleted per R6 (logic lives in `auth_grpc.go` + `authz`)

### API endpoints (Phase 1 Core):

| RPC (gRPC, core `:50051`)                      | Shape                                     | Description                                                                                                             |
| ---------------------------------------------- | ----------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| `csprng.auth.v1.AuthService/ExchangeAssertion` | `bytes assertion` → Core JWT + claims     | Validate Signal's short-lived OPAQUE assertion bytes and mint Core JWT (sub, tenant_id, roles, aud, iss, exp, iat, kid) |
| `csprng.auth.v1.AuthService/RevokeToken`       | `bytes token` → idempotent `revoked:true` | Revoke/invalidate Core JWT (TTL-bound denylist + exchange-time check)                                                   |

Retired: Fiber `POST /api/v1/auth/validate` + `POST /api/v1/auth/revoke` — RETIRED per R6 (commit `c18bcbe`); rows kept as pointers only.

### API contracts (Phase 1 Core) — protocol-aligned, wire format deferred ADR-017

Per `auth.md §2` (P0): Core validates Signal's short-lived OPAQUE assertion and mints JWT profile v1 (`sub`, `tenant_id`, `roles`, `aud`, `iss`, `exp`, `iat`, `kid`). Per `auth.md §6`: exact request/response envelope shapes deferred to ADR-017 (JWT profile ratification). Per `auth.md §1`: revocation is exchange-time check + TTL-bound denylist.

- `ExchangeAssertion` (gRPC, bytes-native) — validates Signal assertion bytes, returns Core-minted JWT profile v1 (+ `token_type`/`expires_in`/`subject`/`tenant_id`/`roles` per `proto/csprng/auth/v1/auth.proto`).
- `RevokeToken` (gRPC, bytes-native, idempotent) — invalidates Core JWT via denylist; TTL bounded by access lifetime (`auth.md §1`); re-presenting a revoked token still acks `revoked:true`.

No definitive JSON wire schema pinned here; ADR-017 owns final envelope shape. Suggested per-call deadline 5s (mirrors the TKT-049 Signal-proxy pattern).

### Verification (Phase 1):

- [ ] `go test ./internal/authz/... ./internal/server/...` (`cwd apps/core`) — all new tests pass
- [ ] `go build ./...` (`cwd apps/core`) — core compiles clean
- [ ] Middleware attaches `authz.Claims` to fiber context
- [ ] Manual test: mint → validate → revoke cycle works over gRPC (`ExchangeAssertion` → `RevokeToken`)

### Notes & Rationale

- OPAQUE protocol: password-blind auth — passwords never stored server-side
- Core-minted JWTs: other runtimes trust core's authority
- HS256 in Phase 1 as the spike-interim mechanism, RS256 + kid rotation on the Keycloak trigger (schedule/values OPEN per ADR-017 §§3–4 measurement rule, expiry 2026-10-12)
- Validation enforces: expiry, audience, issuer, subject stability
- Fallback: B1 platform admin two-source rule (JWT claims + MembershipRepository)

### Risks / open questions

- OPAQUE protocol edge cases (malformed requests, replay attacks)
- Token rotation / refresh key management
- Phase 2 Keycloak migration path (kid rotation, RS256)
- Cross-runtime trust verification (how runtimes validate core's tokens)

## Phase 2: Signal OPAQUE Protocol Server (TKT-070-2)

**Files to create/modify:**

- `apps/signal/src/auth/opaque.rs` + `apps/signal/src/token.rs` — internal modules only (no public endpoints; PAKE verification + HMAC-bytes assertion issuance per Repair R1–R2; wire shapes per ADR-017)
- `apps/signal/src/routes/auth.rs` — DELETED per Repair R2 (implied public Signal endpoints; Signal exposes none)
- `apps/signal/src/token.rs` — short-lived assertion issuer: HMAC-bytes envelope (`u32 BE len || JSON payload || 32-byte HMAC-SHA256 tag`), per-boot ephemeral secret zeroized on drop, `jti` single-use TTL-pruned (NOT a JWT, NOT a claim envelope)
- `apps/signal/Cargo.toml` — Verify auth dependencies

**Signal contracts per auth.md §2 (P0):**

- Enrollment (`auth.md §2`): server stores OPAQUE record without ever seeing password, scoped to stable `sub`. Envelope format deferred to ADR-017.
- Login (`auth.md §2`): PAKE verifies to session success; server issues short-lived assertion (HMAC-bytes via `src/token.rs`, not a JWT, no claim envelope — `sub` mapped at Core mint time). Token shape deferred to ADR-017.
- No JWT minting by Signal (`auth.md §2` + `auth.md §4`): Core is JWT authority; Signal only issues short-lived assertion.
- Signal does NOT implement `/api/v1/auth/*` (Gateway-only public entry, `auth.md §0`).

**Contracts shown (per protocol spec — `design/privacy-ux.md` §3 OPAQUE flow, `auth.md` §2 P0):**

- Client-side (WASM): user enters passphrase; client fetches server salt/public info (`privacy-ux.md` §3); computes OPAQUE credential/envelope locally (`privacy-ux.md`); server never sees plaintext (`auth.md` §2 P0).
- Client sends proof/auth message to Signal (`auth.md §2`: PAKE verifies to session success); Signal verifies proof against stored OPAQUE record (`auth.md §2`: server verifies without knowing password). Internal Signal↔Core: **via RPC (gRPC)** — not HTTP. Signal performs PAKE; Core owns access to envelope data. Exact message names/envelopes deferred to ADR-017 (`auth.md` §6`).
- On verification success: Signal issues short-lived assertion token (`auth.md` §2`; HMAC-bytes, NOT a JWT claim envelope — `sub`mapped at Core mint time per`auth.md` §4`).
- Envelope data: SUPERSEDED by Repair R1 — verifier-store ownership OPEN per ADR-017 Decision; tenant-scoped per rbac-rls.md §3 either way.

**Verification (Phase 2):**

- Signal protocol follows OPAQUE key exchange (`design/privacy-ux.md` §3): server salt fetched; client computes locally; proof sent; server verifies; session assertion returned. No plaintext ever transmitted (`auth.md` §2`).
- Signal issues only short-lived HMAC-bytes assertion (not JWT claim envelope); trust of Core JWT authority documented (`auth.md` §2`, `auth.md` §4`).
- Exact envelope/record formats deferred to ADR-017 (`auth.md` §6`); contracts here reference protocol flow only.

---

### Implementation Plan

This section outlines the concrete tasks for each phase, reflecting the accepted design where **Signal is the OPAQUE protocol server** (runs PAKE key exchange with WASM web client) and **Core is the JWT minting authority** (validates Signal's short-lived assertion bytes via `AuthService.ExchangeAssertion` and mints its own JWT with full claims).

---

### Phase 1 (Core): OPAQUE→Core Token Validation + JWT Minting

**Goal:** Implement Core's side of the OPAQUE auth flow — validate Signal's short-lived assertion bytes via gRPC and mint Core JWTs.

**Tasks:**

1. **Serve `AuthService.ExchangeAssertion`** (`apps/core/internal/server/auth_grpc.go`, logic in `apps/core/internal/authz/mint.go`)
   - Accept Signal's short-lived OPAQUE assertion as opaque bytes (output from PAKE protocol; `bytes assertion` + `pake_*` reserves per `proto/csprng/auth/v1/auth.proto`)
   - Validate assertion signature against Core's HS256 secret / KeyFunc kid dispatch (spike-interim HS256 mechanism; final envelope OPEN per ADR-017 §3)
   - Check issuer against allowlist (Signal is the trusted issuer)
   - Parse identity only (`sub`) from the validated assertion to identify user — tenancy is NEVER parsed from the assertion
   - Mint new Core JWT using `authz.MintClaims()` with full claim set:
     - `sub` → Signal's username (stable opaque identifier)
     - `tenant_id`/`roles` → SUPERSEDED by Repair R3 (derived server-side from validated `sub` + membership lookup; never copied, never defaulted)
     - `roles` → SUPERSEDED by Repair R3 (no default role; `DeriveTenancy` resolves B1 single-role or deterministic smallest-tenant + sorted roles, denies on failure)
     - `aud` → spike-interim `"csprng-core"` (configured expected audience; final values OPEN per ADR-017 §3)
     - `iss` → spike-interim `"csprng-core"` (configured expected issuer; final values OPEN per ADR-017 §3)
     - `exp` → spike-interim 1 hour from now (`authz.InterimAccessTTL`; final lifetimes OPEN per ADR-017 measurement rule)
     - `iat` → now
     - `kid` → spike-interim `"phase1-hs256"` (final rotation values OPEN per ADR-017 §3)
   - Return minted Core JWT (claims envelope: sub, tenant_id, roles, aud, iss, exp, iat, kid)

2. **Serve `AuthService.RevokeToken`** (`apps/core/internal/server/auth_grpc.go`, TTL-bound `authz.Denylist`)
   - Accept Core JWT as opaque bytes
   - Add token fingerprint to TTL-bound denylist (in-memory map with TTL = access lifetime)
   - Exchange-time check: reject revoked tokens at exchange time
   - Persistent denylist option for Phase 2+ (database-backed)

3. **Update JWT middleware** (`apps/core/internal/server/middleware.go`)
   - Ensure middleware attaches `authz.Claims` to fiber context from validated Core JWT
   - Two-source B1 admin rule remains: JWT claims OR `MembershipRepository.IsB1Admin()`
   - Per-tenant role enrichment via `MembershipRepository.GetMemberships` for non-B1 roles

4. **Write unit tests** (`apps/core/internal/authz/*_test.go` + `apps/core/internal/server/*_test.go`, co-located — no `internal/jwt/` package; `cwd apps/core`)
   - `TestValidateSignalToken` — validates Signal assertion bytes, mints Core JWT
   - `TestRevokeCoreJWT` — invalidates Core JWT (denylist check, idempotent re-ack)
   - `TestMintClaimsRoundTrip` — MintClaims → ValidateClaims round-trip
   - `TestB1AdminTwoSource` — B1 admin fast path + repo fallback

5. **Update `go build ./...`** (`cwd apps/core`) — Core compiles clean with the gRPC auth surface

6. **Verification:**
   - `go test ./internal/authz/... ./internal/server/...` (`cwd apps/core`) → all tests pass
   - `go build ./...` (`cwd apps/core`) — core compiles clean
   - Manual test: Signal → Core assertion bytes → JWT mint → validate → revoke cycle works over gRPC

**Deliverables:**

- `AuthService.ExchangeAssertion` (`:50051`) accepts Signal assertion bytes, returns Core JWT
- `AuthService.RevokeToken` (`:50051`) invalidates Core JWT (idempotent ack)
- Middleware attaches `authz.Claims` to fiber context
- All unit tests pass

---

### Phase 2 (Signal): OPAQUE Protocol Implementation (TKT-070-2)

**Goal:** Implement Signal's OPAQUE protocol server — PAKE verification, HMAC-bytes assertion issuance, no JWT minting, no plaintext storage.

**Tasks:**

1. Implement PAKE verification (`apps/signal/src/auth/opaque.rs`) per `auth.md §2` / `privacy-ux.md §3`: server provides public salt; client computes locally; server verifies proof against stored OPAQUE record (spike-interim Argon2id params mirrored from client config — test vector, final KDF values OPEN per ADR-017 §2; scoped to stable opaque `sub`).
2. Issue short-lived HMAC-bytes assertion on verification success (`apps/signal/src/token.rs`; `auth.md §2`); NOT a JWT claim envelope (`sub` mapped at Core mint time per `auth.md` §4`). Token shape deferred ADR-017.
3. Ensure no plaintext password reaches server (`auth.md` §2 P0).
4. Verify Signal compiles clean (`cargo check` / `cargo test`; `cwd apps/signal`); document trust of Core JWT authority (`auth.md` §4).
5. Confirm no `/api/v1/auth/*` endpoints exposed by Signal (`auth.md` §0); Gateway is sole public entry.

**Deliverables:**

- Signal OPAQUE server verifies PAKE proof per protocol spec (`privacy-ux.md` §3, `auth.md` §2).
- Short-lived HMAC-bytes assertion issued (not JWT); ephemeral store; no claim minting.
- No plaintext storage; only OPAQUE record stored (`auth.md` §2 P0).
- Trust of Core JWT authority documented.

---

## Phase 3: Gateway Thin Auth Layer

**Goal:** Gateway acts as thin proxy — no minting, no OPAQUE logic, no JWT state.

**Gateway contracts (proxy-only):**

| Endpoint                        | Method | Proxies to                                                                                     | Returns to client                 |
| ------------------------------- | ------ | ---------------------------------------------------------------------------------------------- | --------------------------------- |
| `/api/v1/auth/login`            | `POST` | Signal (OPAQUE PAKE, gRPC) → Core `AuthService.ExchangeAssertion` (`:50051`)                   | Core JWT profile v1               |
| `/api/v1/auth/validate` (proxy) | `POST` | Core `AuthService.ExchangeAssertion` (`:50051`)                                                | Core JWT unchanged                |
| `/api/v1/auth/logout`           | `POST` | Client-side clear (Gateway stateless; revocation handled by Core `AuthService.RevokeToken` §1) | `{cleared:true}` (shape deferred) |
| `/api/v1/auth/refresh`          | `POST` | Core (exchange with refresh rotation `§1`)                                                     | New Core JWT                      |

Precondition: the Gateway `AuthService` dial coordinates with the TKT-049 `TenantJourney` grpc-js adapter pattern (credentials, 5s deadline, Metadata, `UNAVAILABLE` mapping) and reuses the TKT-052 JWT-claims middleware hook — no parallel dial shape is invented here.

**Gateway tasks:**

1. Implement `/api/v1/auth/login` (Gateway HTTP proxy) — receive WASM auth request from Web (`privacy-ux.md` §3`); proxy through Signal OPAQUE verification (`auth.md` §2`) via internal gRPC (Signal RPC shape OPEN placeholder per R2 — TBD per ADR-017 §1 evidence); receive Signal assertion bytes; proxy assertion bytes to Core `AuthService.ExchangeAssertion` (`:50051`, bytes-native) via internal gRPC; return Core JWT profile v1 (`auth.md` §2`) to Web over HTTP. Gateway never modifies responses; never holds JWT state.
2. Ensure Gateway holds no JWT state (proxy-only); all auth decisions delegated to Signal (PAKE) and Core (JWT minting/validation). Internal Signal↔Core: via RPC (Signal performs PAKE; Core owns envelope data access).
3. Gateway serves both HTTP (public) and gRPC (internal) per `TKT-059`; compiles clean; contracts verified (proxy forwards unchanged over both transports).
4. Document: Gateway is the sole public-facing entry (`auth.md §0`); internal runtimes (Signal, Core) accessed only through Gateway; Signal is OPAQUE server; Core is JWT authority.

**Gateway contracts per auth.md §2 / §0 (proxy-only, spec-aligned):**

- Gateway is dual-mode (`TKT-059`): **HTTP for public** (client-facing auth endpoints `/api/v1/auth/*`); **gRPC for internal** (Signal proxy via grpc-js clients — RPC shape OPEN per R2; Core `AuthService.ExchangeAssertion`/`RevokeToken` on `:50051`). Signal/Core are internal-only (`auth.md §0`).
- `POST /api/v1/auth/login` (Gateway HTTP): receives WASM client request; proxies to Signal (`auth.md §2`: PAKE verification) — internal via gRPC; receives Signal short-lived assertion bytes; proxies assertion bytes to Core `AuthService.ExchangeAssertion` (`auth.md §2`: Core validates + mints JWT profile v1) — internal via gRPC on `:50051`; returns minted Core JWT to Web (HTTP). Gateway modifies nothing; holds no JWT state.
- `POST /api/v1/auth/validate` (proxy): forwards Signal short-lived assertion bytes to Core `ExchangeAssertion`; returns Core's minted JWT unchanged.
- `POST /api/v1/auth/logout`: client-side JWT clearance; Gateway stateless (`auth.md §1`: revocation is exchange-time + TTL-bound denylist at Core via `RevokeToken`, not Gateway).
- `POST /api/v1/auth/refresh`: forwards to Core (`auth.md §1`: refresh rotation with reuse detection); returns new Core JWT.
- Exact request/response envelope shapes deferred to ADR-017 (`auth.md §6`: JWT profile ratification); Core JWT profile v1 claim names per `auth.md §2` (`sub`, `tenant_id`, `roles`, `aud`, `iss`, `exp`, `iat`, `kid`) — values spike-interim, OPEN per ADR-017.

---

## Phase 4: Web Client (TKT-070-4)

**Web uses Gateway only (never Signal/Core directly).**

**Files to create (planned-only — none exist yet; Next.js `app` router):**

- `apps/web/src/app/auth/login/page.tsx` — OPAQUE login page (App Router, planned)
- `apps/web/src/app/auth/logout/page.tsx` — Logout page (planned)
- `apps/web/src/app/auth/status/page.tsx` — Auth status display (planned)
- `apps/web/src/lib/auth.ts` — Auth client utilities (WASM OPAQUE, planned)
- `apps/web/src/app/auth/*` route segments — Route configuration via App Router segments (no `routes.ts`; planned)
- `apps/web/src/lib/api.ts` — API endpoint mapping (calls Gateway, not Signal/Core; planned)

**Web contracts per auth.md §2 / §0 (spec-aligned):**

- Web communicates through Gateway only (`auth.md §0`); never calls Signal/Core directly.
- WASM client performs pure OPAQUE protocol locally (`auth.md §2`, `design/privacy-ux.md`); sends request to Gateway (`POST /api/v1/auth/login`).
- Gateway proxies through Signal PAKE (`auth.md §2`) then Core `AuthService.ExchangeAssertion` (`auth.md §2`); returns Core JWT profile v1 (claim names `sub`, `tenant_id`, `roles`, `aud`, `iss`, `exp`, `iat`, `kid` per `auth.md §2`; values spike-interim, OPEN per ADR-017).
- Client stores JWT securely; protected routes check valid JWT (`auth.md §2`: sender-bound with DPoP/mTLS binding — shapes/values spike-interim, OPEN per ADR-017 §3; audience scoping).
- Logout clears JWT (`auth.md §1`: revocation at exchange time + TTL denylist at Core via `RevokeToken`, not Gateway state).
- Refresh uses Gateway proxy (`auth.md §1`: rotation with reuse detection; already-used refresh revokes chain).
- Auth status shows username from JWT `sub` claim (`auth.md §1`: stable opaque `sub` never reassigned/recycled).

**Web flow:**

1. WASM performs pure OPAQUE locally; sends proof to Gateway `/api/v1/auth/login`
2. Gateway proxies to Signal; receives short-lived assertion bytes; proxies to Core `ExchangeAssertion`; returns Core JWT
3. Client stores JWT securely; protected routes check valid JWT
4. Logout clears JWT; refresh uses Gateway proxy only

**Verification (Phase 4):**

- Web tests pass; UI flow verified manually (`WASM → Gateway → Signal → Gateway → Core JWT → Gateway → Client`)
- Protected routes require valid Core JWT (received via Gateway)
- Auth status displays username from JWT `sub` claim

---

### Day-one invariant ACs (added 2026-09-10 repair; NEEDS-ADR items pin behavior now, numbers/shapes after ADR-017)

Authority note (M10): every pinned value below is spike-interim unless ratified — final lifetimes/values/shapes stay OPEN per ADR-017 with the measurement rule and the 2026-10-12 review expiry. Windows/sizes marked OPEN→ADR-017 carry zero ratification weight.

**Phase 1 (Core):** unknown-issuer reject (`TestValidateUnknownIssuerRejected`); unknown-`kid` fail-closed (`TestValidateUnknownKidRejected`); config-only rotation, no rebuild (`TestRotationConfigOnlyNoCodeChange`); `sub` never reassigned/recycled (`TestSubNeverReassignedOrRecycled`); `rpId` persisted at enrollment, immutable (`TestRpIdImmutableAfterEnrollment`, NEEDS-ADR: apex value); short TTL + `aud` enforced every call (`TestValidateExpiredRejected`/`TestValidateWrongAudRejected`, NEEDS-ADR: values); refresh single-use + chain revocation on reuse (`TestRefreshReuseRevokesChain`); exchange-time enabled/membership + TTL-bounded denylist (`TestRevokedDeniedAtExchangeTime`/`TestDenylistEntryBoundedByAccessTTL`, NEEDS-ADR: sizing); sender-binding (DPoP-or-mTLS) fail-closed + step-up for consent/payment (`TestSenderBindingFailClosed`/`TestStepUpRequiredForConsentPayment`, NEEDS-ADR: shapes); generic-error/no-enumeration negatives incl. timing discipline, rate-limit genericity, forgot silence (`TestLoginUnknownUserGenericError`/`TestWrongPassphraseGenericError`/`TestErrorTimingDiscipline`/`TestRateLimitReturnsGeneric`/`TestForgotReturnsSilentAlwaysOk` — transport-agnostic: gRPC canonical codes + stable strings server-side, HTTP mapping gateway-owned); assertion `jti` single-use replay reject (`TestAssertionJtiSingleUseReplayRejected`, NEEDS-ADR: claims/windows); no break-glass/impersonation path (`TestNoBreakGlassPathExists`/`TestNoImpersonationClaimAccepted`); negative: zero server-side `password` strings (`rg -i password apps/core apps/signal apps/gateway`).

**Phase 2 (Signal):** salt-serve → proof-verify → assertion-issue (`TestOpaqueProofVerifyIssuesAssertion`); no-plaintext on wire/logs/store (`TestNoPlaintextPasswordOnWireOrStore`, NEEDS-ADR: envelope+KDF); tenant-scoped verifier, cross-tenant proof rejected (`TestVerifierTenantScopedIsolation`); rate-limited PAKE verify, generic lockout (`TestPakeVerifyRateLimitedGeneric`, NEEDS-ADR: thresholds).

**Phase 3 (Gateway):** no-retry-on-login (`TestGatewayLoginNoRetryOnFail`); reuse vs revoked propagate distinctly downstream, generic upstream (`TestGatewayPropagatesReuseVsRevokedDistinctly`); never log/cache proofs/assertions/JWTs (`TestGatewayNeverLogsOrCachesProofsOrJwts`); `AuthService` dial follows the TKT-049 `TenantJourney` adapter pattern and reuses the TKT-052 hook (precondition — no parallel dial shape).

**Phase 4 (Web):** Gateway-only choke point (`TestWebCallsGatewayOnly`); JWT in `httpOnly` cookie or memory only, never readable `localStorage`/URL (`TestWebJwtStorageHttpOnlyOrMemoryOnly`); `sub`-only display (`TestWebDisplaysSubOnly`); verbatim privacy-ux §9 failure/lockout copy (`TestWebLoginFailureGenericCopy`).

TKT-009 A1–A7 carry-forward: A2/A3/A7 covered by ACs above (windows/sizes OPEN→ADR-017); A1 (fallback-linking), A4 (allowlist ceremony), A5 (rpId/domain rule), A6 (verifier disposition) OPEN→ADR-017.

### Phase Tracking (tracking only — NOT acceptance gates per R5)

| Phase             | Status                                 | Completed | Notes                                                                                                                               |
| ----------------- | -------------------------------------- | --------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| Phase 1 (Core)    | `pending` → `in-progress` → `complete` | —         | JWT mint/validate/revoke; middleware; gRPC `AuthService.ExchangeAssertion`/`RevokeToken` (`:50051`; Fiber HTTP RETIRED per R6)      |
| Phase 2 (Signal)  | `pending` → `in-progress` → `complete` | —         | OPAQUE server per protocol spec (`auth.md §2`, `privacy-ux.md §3`); verifies PAKE; issues HMAC-bytes assertion; no JWT minting      |
| Phase 3 (Gateway) | `pending` → `in-progress` → `complete` | —         | Thin proxy only; no minting/state; contracts `/api/v1/auth/login`, `/validate`, `/logout`, `/refresh` (Core legs via `AuthService`) |
| Phase 4 (Web)     | `pending` → `in-progress` → `complete` | —         | Client uses Gateway only (never direct Signal/Core); WASM → Gateway → Signal/Core → Gateway → Client                                |

---

### Phase 1 Complete Checklist

- [ ] `AuthService.ExchangeAssertion` (`:50051`) accepts Signal's short-lived OPAQUE assertion bytes (valid signature, correct issuer)
- [ ] `AuthService.ExchangeAssertion` mints and returns Core JWT with sub, tenant_id, roles, aud, iss, exp, iat, kid
- [ ] `AuthService.RevokeToken` invalidates Core JWT (exchange-time check + TTL-bound denylist; idempotent ack)
- [ ] Middleware attaches `authz.Claims` to fiber context (from validated Core JWT)
- [ ] Unit tests: exchange+JWT-mint, revoke all pass (`cwd apps/core`)
- [ ] Core builds clean (`go build ./...`; `cwd apps/core`)

### Phase 2 Complete Checklist (Signal)

- [ ] Signal: OPAQUE protocol follows key exchange (`privacy-ux.md §3`, `auth.md §2`): server provides salt; client computes envelope/proof locally; server verifies; short-lived HMAC-bytes assertion returned (not JWT); no plaintext stored (`auth.md §2` P0).
- [ ] Signal: no independent JWT minting; claim structure delegated to Core (`auth.md §2`, `auth.md` §4).
- [ ] Signal contracts verified (manual + contract test); token is HMAC-bytes assertion (not JWT claim envelope)
- [ ] Signal compiles clean (`cwd apps/signal`); trust of Core JWT authority documented

### Phase 3 Complete Checklist (Gateway — proxy only)

- [ ] Gateway contracts: `/api/v1/auth/login`, `/validate`, `/logout`, `/refresh` all proxy correctly (Core legs via `AuthService.ExchangeAssertion`/`RevokeToken` on `:50051`)
- [ ] Gateway holds no JWT state; no independent minting; forwards unchanged
- [ ] Gateway is sole public-facing entry; internal runtimes (Signal, Core) accessed only through it
- [ ] Proxy contracts verified (WASM → Gateway → Signal → Gateway → Core → Gateway → Client)
- [ ] `AuthService` dial coordinated with TKT-049 `TenantJourney` adapter pattern; TKT-052 hook reused (precondition)

### Phase 4 Complete Checklist (Web)

- [ ] Web login/logout/refresh uses Gateway only (never direct Signal/Core)
- [ ] WASM pure OPAQUE protocol; proof sent to Gateway; Core JWT received back via Gateway
- [ ] Protected routes require valid Core JWT (received through Gateway)
- [ ] Logout clears JWT; auth status shows `sub` from JWT claims

### Verification Evidence (per phase)

**Phase 1:** `go test ./internal/authz/... ./internal/server/...` (`cwd apps/core`) → all pass; `go build` clean; middleware verified; gRPC `AuthService.ExchangeAssertion`/`RevokeToken` (`:50051`) verified; Fiber HTTP rows RETIRED per R6
**Phase 2:** Signal protocol verified against OPAQUE key exchange (`privacy-ux.md` §3); server salt fetched; client computes locally; proof verified; HMAC-bytes assertion returned; no plaintext path (`auth.md` §2`); exact envelopes deferred ADR-017 (`auth.md` §6`).
**Phase 3:** Gateway proxy contracts verified; no state/minting; forwards unchanged; sole public entry point; `AuthService` dial follows TKT-049 adapter pattern + TKT-052 hook
**Phase 4:** Web flow verified (WASM → Gateway → Signal → Gateway → Core JWT → Gateway → Client); protected routes work via Gateway

**A-narrow Core slice (2026-09-12, this slice — record store + `GetRecord` + reconciliation):**
Files: `apps/core/internal/models/opaque_record.go` (+`public.go` registration), `apps/core/migrations/000005_opaque_records.{up,down}.sql`, `apps/core/internal/authz/{records,bun_records,signal_envelope}.go` (+`mint.go` tail refactor to `MintForAssertion`, `ExchangeConfig.SignalHMACKey`, `mapping.go` record mapping), `apps/core/internal/server/record_grpc.go` (service + limiter + peer check + handler), `auth_grpc.go` (single-parse bytes path), `server.go` (HMAC key env, record wiring, `OpaqueRecordService` registration), `apps/core/buf.gen.yaml` (opaque codegen entry; no `.proto` changed). Untouched per scope: Signal, gateway, web, ADRs.
Verification (`cwd apps/core`): `go build ./...` clean; `go vet ./...` clean; `go test -count=1 ./internal/...` — authz/models green, server green except 2 PRE-EXISTING env failures (`TestDefaultCheckersNames` expects 4 checkers / env yields 6; `TestOpenBaoCheckerShapes` HTTPS-vs-HTTP — both in untouched `health.go`, zero diff on those files); coverage authz 82.4% / models 75.0% / server ~90% (all ≥60% gate). `rg -i password apps/core apps/signal apps/gateway` → only pre-existing matches (gateway `env.example`, core `env.example`, `health.go` Valkey-AUTH — the tracked follow-up, out of slice scope). No live Postgres in this env — `000005` apply/rollback is a deploy-step follow-up (`core migrate up`), SQL reviewed against the 000003 pattern (IF NOT EXISTS + pg_constraint DO-blocks, inverse-order down).
Latency (in-test, logged): resolve+serve mean ~6µs / max ~0.8ms (200 runs, in-memory); known/unknown transport delta ~0.2–0.4µs (30–50 runs) — A-narrow evidence; production Postgres measurement is a follow-up (Decision log).
Open follow-ups (not this slice): production Signal issuance with the shared HMAC secret (spike per-boot key is Core-unverifiable); enforced mesh mTLS on `:50051`; interim-JWT-form removal post ADR-017 §3; live-DB migration apply + `PutRecord` success-path integration test; final rate-limit thresholds per ADR-017.

### Phase gates (enforceable — authoritative)

This section makes every phase AC enforceable. No phase is complete until its
gate below is fully green. Per Repair R5, the Phase Tracking table and any
status edit are tracking only — never gates. Per house rules, the repo QA-gate
workflow applies to every phase: tests green + static analysis clean
(`go vet` / `cargo check` / `nx lint`) + ≥60% coverage on touched `internal/`
packages (Core) + no mock-data where forbidden. Testing/QA agents verify;
the owning lead closes.

#### Gate 1 — Phase 1 (Core)

- (a) Verification commands (`cwd apps/core` unless noted):
  - `go test -count=1 ./internal/authz/... ./internal/server/...` — all pass.
  - `go vet ./...` — clean.
  - `go test ./... -coverprofile=coverage.out && go tool cover -func=coverage.out` — ≥60% on each touched `internal/` package.
  - `go build ./...` — compiles clean.
  - Zero-password-strings gate: repo-wide `rg -i` scan over `apps/core apps/signal apps/gateway` shows zero server-side `password` strings (needle assembled at runtime in the enforcing test so the test source itself stays clean; pre-existing `health.go` Valkey-AUTH matches are out of slice scope as a tracked follow-up, not a pass).
  - No mock-data where forbidden: exchange/mint/revoke exercise the real `authz` dispatch/allowlist/denylist paths — no stubbed success behind the gate.
- (b) Day-one test IDs that must pass: `TestValidateUnknownIssuerRejected` (unknown-issuer), `TestValidateUnknownKidRejected` (unknown-kid), `TestValidateExpiredRejected` / `TestValidateWrongAudRejected` (expiry/aud), `TestRefreshReuseRevokesChain` (refresh-reuse), `TestRevokedDeniedAtExchangeTime` / `TestDenylistEntryBoundedByAccessTTL` (denylist), `TestLoginUnknownUserGenericError` / `TestWrongPassphraseGenericError` / `TestErrorTimingDiscipline` / `TestRateLimitReturnsGeneric` / `TestForgotReturnsSilentAlwaysOk` (no-enumeration), `TestAssertionJtiSingleUseReplayRejected` (jti-replay), `TestNoBreakGlassPathExists` / `TestNoImpersonationClaimAccepted` (no-break-glass), zero-password-strings test, plus `TestRotationConfigOnlyNoCodeChange`, `TestSubNeverReassignedOrRecycled`, `TestRpIdImmutableAfterEnrollment`, `TestSenderBindingFailClosed` / `TestStepUpRequiredForConsentPayment`, and the functional `TestValidateSignalToken` / `TestRevokeCoreJWT` / `TestMintClaimsRoundTrip` / `TestB1AdminTwoSource`.
- (c) Evidence required: full command output for each command in (a) (paste or CI link + excerpt) recorded under Verification Evidence, plus the resolving commit SHAs recorded in the Decision log. No output + SHAs = no close.
- (d) Closer rule: Phase 1 completes ONLY on all technical ACs green (scope ACs + every test ID in (b)) verified by the testing agent (suite + coverage) and the QA agent (vet + negatives). The owning lead flips the Phase Tracking status. Restates R5 (status edits are tracking, never gates) and the house team-lead-close rule (lead verifies all ACs met, all commits made, SHAs cited).

#### Gate 2 — Phase 2 (Signal)

- (a) Verification commands (`cwd apps/signal` unless noted):
  - `cargo test --bin csprng-signal` — all pass (16/16 baseline; grows with new Day-one tests, all green).
  - `cargo check` — clean.
  - `rg -i password apps/signal/src/auth` — empty, pinned by `no_credential_string_in_server_sources` (repo root `cwd` for the `rg` leg).
  - No mock-data where forbidden: PAKE verify + HMAC-bytes assertion issuance run against the real `opaque-ke` 4.0.0 / `argon2` 0.5 paths — no fabricated proofs or assertions behind the gate.
- (b) Day-one test IDs that must pass: `TestOpaqueProofVerifyIssuesAssertion` (PAKE verify), `TestNoPlaintextPasswordOnWireOrStore` (zero-plaintext), `TestVerifierTenantScopedIsolation` (tenant isolation), `TestPakeVerifyRateLimitedGeneric` (rate-limited PAKE verify).
- (c) Evidence required: full command output for each command in (a) recorded under Verification Evidence, plus the resolving commit SHAs recorded in the Decision log. No output + SHAs = no close.
- (d) Closer rule: Phase 2 completes ONLY on all technical ACs green (scope ACs + every test ID in (b)) verified by the testing agent (suite) and the QA agent (check + negatives). The owning lead flips the Phase Tracking status. Restates R5 (status edits are tracking, never gates) and the house team-lead-close rule (lead verifies all ACs met, all commits made, SHAs cited).

#### Gate 3 — Phase 3 (Gateway)

- (a) Verification commands (`cwd` repo root):
  - `npx nx run gateway:test` — all pass.
  - `npx nx run gateway:lint` — clean.
  - Precondition check: `AuthService` dial follows the TKT-049 `TenantJourney` grpc-js adapter pattern (credentials, 5s deadline, Metadata, `UNAVAILABLE` mapping) and reuses the TKT-052 JWT-claims middleware hook — no parallel dial shape (reviewed, not invented).
  - No mock-data where forbidden: proxy legs forward to the real Signal/Core contracts; any downstream leg not yet live returns `UNAVAILABLE` (503-equivalent generic body), never fabricated success — see cross-phase no-stub rule.
- (b) Day-one test IDs that must pass: `TestGatewayLoginNoRetryOnFail` (no-retry), `TestGatewayPropagatesReuseVsRevokedDistinctly` (propagation: reuse vs revoked distinct downstream, generic upstream), `TestGatewayNeverLogsOrCachesProofsOrJwts` (no-log).
- (c) Evidence required: full command output for each command in (a) recorded under Verification Evidence, plus the resolving commit SHAs recorded in the Decision log. No output + SHAs = no close.
- (d) Closer rule: Phase 3 completes ONLY on all technical ACs green (scope ACs + every test ID in (b) + precondition) verified by the testing agent (suite) and the QA agent (lint + negatives). The owning lead flips the Phase Tracking status. Restates R5 (status edits are tracking, never gates) and the house team-lead-close rule (lead verifies all ACs met, all commits made, SHAs cited).

#### Gate 4 — Phase 4 (Web)

- (a) Verification commands (`cwd` repo root):
  - `npx nx run @csprng/web:test` — all pass.
  - `npx nx run @csprng/web:lint` — clean.
  - No mock-data where forbidden: login/logout/refresh exercise the real Gateway endpoints; no fake JWT or stubbed auth success behind the gate.
- (b) Day-one test IDs that must pass: `TestWebCallsGatewayOnly` (gateway-only), `TestWebJwtStorageHttpOnlyOrMemoryOnly` (storage), `TestWebDisplaysSubOnly` (sub-display), `TestWebLoginFailureGenericCopy` (verbatim privacy-ux §9 copy).
- (c) Evidence required: full command output for each command in (a) recorded under Verification Evidence, plus the resolving commit SHAs recorded in the Decision log. No output + SHAs = no close.
- (d) Closer rule: Phase 4 completes ONLY on all technical ACs green (scope ACs + every test ID in (b)) verified by the testing agent (suite) and the QA agent (lint + negatives). The owning lead flips the Phase Tracking status. Restates R5 (status edits are tracking, never gates) and the house team-lead-close rule (lead verifies all ACs met, all commits made, SHAs cited).

#### Cross-phase gates (apply to all phases)

- No-stub rule: no phase starts on a predecessor's stub. A downstream leg that is not yet live fails closed with 503 / `UNAVAILABLE` discipline (generic denial body, no oracle) — never a mocked success behind the gate. Concretely: Gateway without live Signal/Core returns `UNAVAILABLE`-mapped generic denial; Web without live Gateway shows the generic failure/lockout copy, never a fabricated JWT or session.
- Interim-values rule: all spike-interim pins (TTLs including `authz.InterimAccessTTL` 1h, `aud`/`iss`/`kid`, KDF numbers, suite choice, envelope shapes, HS256→RS256 schedule) carry zero ratification weight and stay interim until each ADR-017 section's named measurement artefact lands per its measurement rule. Review expiry 2026-10-12. No phase gate ratifies a value; gates only verify behavior against the interim vectors.

### Risks / Open Questions

- OPAQUE protocol edge cases (malformed requests, replay attacks) — Phase 1 concern
- Token rotation / refresh key management across phases — Phase 1→2 concern
- Cross-runtime trust verification mechanism — Phase 3 concern
- Phase 2+ Keycloak migration (RS256 + kid rotation) — deferred to ADR-017
