# Ticket: Full OPAQUE Auth Layer End-to-End

- **Type:** feature
- **Tags:** auth, security, backend, frontend
- **Status:** in-progress
- **Phases:** 4 (Core → Signal → Gateway → Web)
- **Started:** 2026-09-11
- **Related tickets:** TKT-009 (auth design), TKT-052 (RBAC+RLS), TKT-057 (signal health), TKT-059/060/061 (http+grpc pipeline)
- **Linked ADR:** ADR-017 (auth constructions, accepted 2026-09-12) — owns all wire formats/params/thresholds; ADR-003 is data-layer — Status: accepted (security review 2026-09-12); acceptance-gate cleared: Phase 2 unblocked; Phases 1/3/4-behind-mock proceed, interim-build rule still bounds production wiring
- **Repair:** 2026-09-10 full-review repair applied (Repair §R1–R5 authoritative); status stays `in-progress`

## Goal

Implement the full OPAQUE auth layer end-to-end, from core token minting through to the web client UI. This ticket is split into 4 phases (ownership unchanged: Signal = OPAQUE server; Core = JWT authority; Gateway = proxy-only; Web = client):

1. **Phase 1 (Core):** Core JWT minting/validation, middleware, API endpoints
2. **Phase 2 (Signal):** Signal OPAQUE protocol server contracts — PAKE enrollment/login, short-lived token issuance
3. **Phase 3 (Gateway):** Gateway thin auth layer — proxy-only contracts (no minting); routes WASM → Signal and Signal token → Core
4. **Phase 4 (Web):** Web client login/logout, protected routes, UI (uses Gateway only)

Ticket remains `in-progress` until all 4 phases are complete and verified.

## Background / Context

- User directive: implement OPAQUE auth layer end-to-end from web to core, split into phases in one ticket
- OPAQUE-first design already exists in TKT-009 and auth.md
- Core already has OPAQUE-first JWT claims struct (Claims in authz/claims.go) and middleware (JWTConfig in server/middleware.go)
- **Gateway (NestJS) is the only public-facing runtime/service** — all external web/auth requests route through it; it proxies to Signal (OPAQUE) and Core (JWT) internally
- **Signal (Rust)** is an internal backend runtime (not public-facing) — runs the OPAQUE PAKE key exchange with WASM web clients (via Gateway proxy); issues short-lived assertion/token after successful auth
- **Core (Go)** is an internal backend runtime (not public-facing) — receives Signal's token from Gateway; validates issuer/signature; mints its own JWT with full claims (sub, tenant_id, roles, aud, iss, exp, iat, kid)
- **AI (Python) and Ops (C#)** are internal backend runtimes (not public-facing) — trust Core's JWT authority; validate Core JWTs for authorization
- **Web (Next.js / WASM client)** runs client-side OPAQUE protocol; never sends password in plaintext; communicates through Gateway
- AI and Ops trust core's JWT authority (no independent auth needed)
- Goal: full web-to-core flow with OPAQUE protocol (password-blind auth, no passwords stored server-side)

## Scope

### In scope:

**Phase 1 (Core):**

- Core JWT Claims struct validation and verification (frozen against auth.md OPAQUE-first profile)
- Core JWT token minting endpoint (`POST /api/v1/auth/validate`): accepts Signal's short-lived OPAQUE token (output of PAKE protocol), validates signature/issuer, mints Core JWT with full claims (sub, tenant_id, roles, aud, iss, exp, iat, kid)
- Core JWT validation middleware (Fiber integration): two-source B1 admin rule (JWT claims OR MembershipRepository), per-tenant role enrichment
- Core token revocation endpoint (`POST /api/v1/auth/revoke`): TTL-bound denylist + exchange-time check
- Core OPAQUE enrollment/login: SUPERSEDED by Repair R1 — Signal performs PAKE; Core never tunes Argon2id nor stores verifiers unless ADR-017 ratifies Option A
- Core unit tests for mint/validate/revoke
- Core short-lived access lifetime with aud scoping (Phase 1: 1-hour TTL)

**Phase 2 (Signal):**

- Signal (Rust, internal backend — accessed only via Gateway): OPAQUE protocol server. Per `design/privacy-ux.md` §3: server provides public salt; client computes OPAQUE credential/envelope locally using password; client sends proof/auth message; server verifies against stored record (Argon2id verifier, scoped to stable opaque `sub`); never stores plaintext password (`auth.md` §2, `line 78`). Short-lived assertion issued on verification (NOT JWT claim envelope — `sub` mapped at Core mint time per `auth.md` §2`, `line 112`). Exact message/envelope formats deferred to ADR-017 (`auth.md` §6`). No `/api/v1/auth/*` endpoints on Signal (`line 25-27`).

**Phase 3 (Gateway — thin auth layer, proxy only):**

- Gateway (NestJS, only public-facing runtime): proxy-only contracts — no JWT minting, no OPAQUE protocol logic
- `POST /api/v1/auth/login` (Gateway): receives WASM proof/auth from Web (`privacy-ux.md` §3`); proxies through Signal OPAQUE verification (`auth.md` §2`); forwards Signal assertion to Core `/api/v1/auth/validate`; returns Core JWT profile v1 to Web (`auth.md` §2`). Gateway holds no state; never mints.
- `POST /api/v1/auth/validate` (proxy) — forwards Signal token to Core; returns Core JWT unchanged
- `POST /api/v1/auth/logout` — clears Core JWT from client storage (Gateway does not hold JWT state)
- `POST /api/v1/auth/refresh` — forwards client JWT to Core; returns new Core JWT unchanged
- Gateway validates nothing independently; relies entirely on Signal (OPAQUE) and Core (JWT) contracts

**Phase 4 (Web):**

- Web (Next.js / WASM client): uses Gateway only (never calls Signal/Core directly)
- WASM client performs pure OPAQUE protocol locally; sends proof to Gateway `POST /api/v1/auth/login`
- Gateway proxies to Signal; receives short-lived token; proxies token to Core `/api/v1/auth/validate`; returns Core JWT to client
- Client stores Core JWT securely; protected routes check valid Core JWT
- Logout (`POST /api/v1/auth/logout` via Gateway) clears JWT; refresh via Gateway only
- Auth status UI shows username from JWT `sub` claim; role-based navigation

### Out of scope / non-goals:

- Full FIDO2/passkeys (phase 2+ — layered after P0 OPAQUE-first)
- Email verification / password reset
- Multi-factor authentication
- Signal implementing full JWT minting (duplicate authority; Core owns JWT profile v1)
- Server-side password storage or verification beyond OPAQUE PAKE (password never stored; only Argon2id-derived verifier)
- Database-backed OPAQUE verifier store in Phase 1 (in-memory map only; Phase 2+ will use persistent store)
- Web Crypto API details — OPAQUE protocol implementation specifics are client-library concern

### Acceptance criteria (per phase):

**Phase 1 (Core):**

- [ ] `POST /api/v1/auth/validate` accepts Signal's short-lived OPAQUE token (valid signature, correct issuer)
- [ ] `POST /api/v1/auth/validate` mints and returns Core JWT with sub, tenant_id, roles, aud, iss, exp, iat, kid
- [ ] `POST /api/v1/auth/revoke` invalidates Core JWT (exchange-time check + TTL-bound denylist)
- [ ] Middleware attaches `authz.Claims` to fiber context (from validated Core JWT)
- [ ] Unit tests: validate+JWT-mint, revoke all pass
- [ ] Core builds clean (`go build ./...`)
- [ ] Phase 1 ticket status updated to `complete`
- [ ] Phase 2 ticket status updated to `in-progress`

**Phase 2 (Signal):**

- [ ] Signal: OPAQUE server verifies PAKE proof (`auth.md §2`, `privacy-ux.md §3`); issues short-lived assertion (not JWT claim envelope); stores only OPAQUE record (`auth.md §2`, `line 78`); no plaintext storage
- [ ] Signal does NOT mint JWTs (no claim envelope); trust of Core authority documented
- [ ] Phase 2 status updated to `in-progress`

**Phase 3 (Gateway — proxy only):**

- [ ] Gateway contracts (`/api/v1/auth/login`, `/validate`, `/logout`, `/refresh`) proxy correctly
- [ ] Gateway holds no JWT state; no independent minting
- [ ] Gateway is sole public-facing entry; Signal/Core accessed only via Gateway

**Phase 4 (Web):**

- [ ] Web uses Gateway only; WASM → Gateway → Signal → Gateway → Core → Gateway → Client flow verified
- [ ] Protected routes require valid Core JWT (received through Gateway)
- [ ] Auth status displays username from JWT `sub` claim

## Decision log (reasoning required)

| Date       | Decision                                                                                                                                                                                                                                                     | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | Alternatives rejected                                                                                                                                                                                              |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 2026-09-11 | Phase 1 first: core foundational auth                                                                                                                                                                                                                        | Core is the authority; other runtimes trust it; foundational work must come first                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | Start with web (would need core API first anyway)                                                                                                                                                                  |
| 2026-09-11 | OPAQUE protocol over JWT                                                                                                                                                                                                                                     | OPAQUE provides password-blind auth; JWT provides structured claims and day-one invariants per auth.md §1                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | Pure JWT-only (loses password-blind property)                                                                                                                                                                      |
| 2026-09-11 | Core before web                                                                                                                                                                                                                                              | Core API must exist before web can consume it                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | Simultaneous (would block on core implementation)                                                                                                                                                                  |
| 2026-09-10 | Signal is OPAQUE server, Core mints JWTs                                                                                                                                                                                                                     | Signal runs PAKE key exchange with WASM client; after successful auth, Signal issues short-lived token that Core validates and uses to mint its own JWT with full claims (sub, tenant_id, roles, aud, iss, exp, iat, kid). This cleanly separates OPAQUE auth (Signal) from JWT authorization (Core).                                                                                                                                                                                                                                                                                                                                                              | Signal minting JWTs directly (duplicate authority; violates ownership rule; Core is the JWT authority per auth.md)                                                                                                 |
| 2026-09-10 | Short-lived token from Signal to Core                                                                                                                                                                                                                        | Signal issues token with enough info for Core to identify user (e.g., username/sub), but not full JWT claims. Core adds its own claim layer.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | Signal issuing full JWTs (unnecessary duplication; Core owns claim structure per auth.md §1)                                                                                                                       |
| 2026-09-10 | Core validates Signal token before minting                                                                                                                                                                                                                   | Core checks Signal token signature/issuer against allowlist, then mint's its own JWT. Prevents token tampering and ensures claim consistency.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | Core trusting Signal token blindly (no validation; security risk if Signal compromised)                                                                                                                            |
| 2026-09-10 | Core-minted HS256 JWTs in Phase 1, RS256 + kid rotation for Phase 2                                                                                                                                                                                          | Phase 1 uses single server HMAC secret; Phase 2 structured for Keycloak migration via kid-KeyFunc dispatch without struct changes. Caveat (2026-09-10 repair): single-secret HS256 alone does NOT satisfy the auth.md §1 MUST — issuer allowlist + multi-kid dispatch required from day one (see Repair + ADR-017 §3).                                                                                                                                                                                                                                                                                                                                             | RS256 from day one (adds unnecessary crypto complexity before Keycloak migration need)                                                                                                                             |
| 2026-09-10 | In-memory verifier store for Phase 1, persistent store for Phase 2                                                                                                                                                                                           | Phase 1 uses simple map for proof-of-concept; Phase 2 will use database-backed store with per-tenant scoping                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | Persistent store from day one (premature optimization before Phase 1 validation)                                                                                                                                   |
| 2026-09-10 | No password string in server code (replaces transient-password row)                                                                                                                                                                                          | No `password` field in any server request struct, log, span, or error; only OPAQUE proof/record bytes cross the wire per auth.md §2 + privacy-ux.md §3                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             | Transient password field (deleted; violated "passwords never reach the server")                                                                                                                                    |
| 2026-09-10 | OPAQUE protocol design with Argon2id verifier                                                                                                                                                                                                                | Server stores only Argon2id-derived verifier and never receives a plaintext password (auth.md §2 P0; proof/record bytes only). Verifier-store ownership OPEN per ADR-017 §1/Decision; KDF params OPEN per ADR-017 §2.                                                                                                                                                                                                                                                                                                                                                                                                                                              | Server-side password hashing (violates zero-knowledge posture)                                                                                                                                                     |
| 2026-09-12 | Interim 1-hour Core JWT TTL pending ADR-017 measurement rule                                                                                                                                                                                                 | Ticket mandates short access lifetime now while ADR-017 owns final lifetimes/audience/rotation values (auth.md §6). One named constant (`authz.InterimAccessTTL`) + per-call `MintConfig.TTL` override, so the measurement rule replaces a single value with no call-site or struct changes.                                                                                                                                                                                                                                                                                                                                                                       | Blocking Phase 1 on ADR-017 numbers (stalls the authority other phases trust); inline 3600 literals (not greppable/replaceable)                                                                                    |
| 2026-09-12 | Issuer allowlist + multi-kid dispatch enforced day one (R5)                                                                                                                                                                                                  | auth.md §1 MUST: validators accept a configured issuer allowlist and select material by `kid`. `IssuerAllowed` (empty list denies all) + `KeyFuncForSecrets` (unknown/empty kid errors, no fallback key); Core allowlist single-enforced in middleware + revoke via `CSPRNG_JWT_ISSUERS`, Signal allowlist via `CSPRNG_SIGNAL_ISSUERS` — rotation is config-only, no rebuild.                                                                                                                                                                                                                                                                                      | Single-secret HS256 as sufficient (kept as the Phase 1 mechanism via single-entry kid maps, not as compliance); dual enforcement points (allowlist AND ExpectedIssuer — rejected as a disagreeing-sources footgun) |
| 2026-09-12 | R3 tenancy derived server-side, never from the assertion                                                                                                                                                                                                     | rbac-rls.md §3 (schema is the boundary) + derive-it-yourself tenancy: `Assertion` carries NO tenant/roles fields so copying is structurally impossible; `DeriveTenancy(sub, repo)` resolves B1 (no tenant) or deterministic smallest-tenant + sorted roles; nil repo / lookup error / no membership denies (never defaulted). Exchange-time membership check doubles as the auth.md §1 revocation half.                                                                                                                                                                                                                                                            | Copying tenant/roles from assertion claims (trust-boundary violation); default role or tenant on lookup failure (masks misconfig, grants on error)                                                                 |
| 2026-09-12 | TTL-bound in-memory denylist + `jti` single-use tracker (Phase 1)                                                                                                                                                                                            | auth.md §1 revocation MUST: denylist keys on token fingerprints (raw tokens never stored/logged), values are the token's own expiry so entries die with the lifetime they cancel (bound is structural); `SeenJTIs` rejects assertion replay within its window. Shared instance across mint/revoke/middleware makes exchange-time denial real. Persistent store deferred to Phase 2+.                                                                                                                                                                                                                                                                               | DB-backed denylist now (premature before Phase 1 validation); stateless revocation (violates the MUST); storing raw tokens (recoverable token material at rest)                                                    |
| 2026-09-12 | Interim assertion envelope = HS256 JWT pending ADR-017 §3                                                                                                                                                                                                    | Ticket defers wire envelopes to ADR-017; Phase 1 needs a signature-checked exchange input today. HS256 JWT with `kid` header exercises the exact dispatch/allowlist path RS256 will use, keeping Phase 1 hermetic (no new deps, no Keycloak complexity). `MintAssertion` is test/interop-only; Core never mints assertions.                                                                                                                                                                                                                                                                                                                                        | RS256 from day one (crypto/ceremony complexity before the Keycloak trigger); opaque assertion bytes (no signature path to validate against)                                                                        |
| 2026-09-12 | Generic 401/400 bodies everywhere, no-enumeration pin by test                                                                                                                                                                                                | Unknown-issuer, unknown-kid, expired, tampered, no-membership, and `jti`-reuse denials all return byte-identical 401 shapes; a dedicated test asserts unknown-issuer == no-membership bodies so future edits cannot silently introduce an oracle. Logs carry fingerprints/subjects only, never raw tokens.                                                                                                                                                                                                                                                                                                                                                         | Distinct error codes per cause (creates user/membership oracle); echoing validator errors to clients (leaks envelope internals)                                                                                    |
| 2026-09-12 | No-credential-string rule enforced by unit test, needle assembled                                                                                                                                                                                            | P0 invariant (auth.md §2): tests scan owned sources for the forbidden string, but assemble the needle at runtime (`"pass"+"word"`) so the enforcing tests themselves read zero under the repo-wide `rg -i` gate. Pre-existing `health.go` Valkey-AUTH matches are out of this slice's scope (untracked follow-up).                                                                                                                                                                                                                                                                                                                                                 | Literal needle in test sources (trips the very gate it enforces); transient credential fields (rejected: plaintext path in logs/heap/coredump)                                                                     |
| 2026-09-12 | HTTP validate/revoke marked INTERIM-DEPRECATED pending gRPC landing                                                                                                                                                                                          | ADR-005 trust boundary: HTTP `:8080` is the external probe/metrics surface (ingress/kubelet-reached); domain auth RPC belongs mesh-internal on `:50051`, so Gateway-reached Fiber auth routes on the probe port contradict the boundary. ADR-017 owns the wire: the JSON `{"assertion"}`/`{"token"}` framing is interim and OPAQUE proof/record material must cross as bytes, which JSON strings cannot carry without re-framing. Marks retire on gRPC landing; no new consumers.                                                                                                                                                                                  | Keep-HTTP-permanently (bakes domain auth into the external probe port, freezes JSON framing against the ADR-017 bytes envelope, splits Core auth across two surfaces)                                              |
| 2026-09-12 | Retire Fiber validate/revoke; one internal surface, gRPC only                                                                                                                                                                                                | `proto/csprng/auth/v1/auth.proto` (`AuthService`: `ExchangeAssertion` assertion-bytes → Core JWT + claims, `RevokeToken`; bytes-native `pake_*` reserves for future PAKE material) lands the gRPC surface the interim marks pointed at, so the Fiber routes + handlers are deleted: one internal surface (`csprng.auth.v1.AuthService` on core `:50051`, mesh-internal, registered beside `grpc.health.v1`) removes the ADR-005 contradiction. Handlers delegate to transport-agnostic `authz.ExchangeAssertion` + `Denylist` (no logic fork; `mint.go` + unit tests kept, handler tests ported to gRPC). Gateway dial is Phase 3's slice — endpoint noted for it. | Dual-surface HTTP+gRPC (two auth surfaces to harden, enumeration-drift risk, boundary contradiction persists)                                                                                                      |
| 2026-09-12 | Phase 2 spike licenses GREEN: `opaque-ke` 4.0.0 (Apache-2.0 OR MIT, crates.io + `cargo info`, repo `facebook/opaque-ke`), `argon2` 0.5.3 (MIT OR Apache-2.0, `RustCrypto/password-hashes`), `@serenity-kit/opaque` 1.1.0 (MIT, npm registry `license` field) | All GREEN tier per `license-policy.md` (MIT / Apache-2.0 duals): use freely, keep attributions. Support crates `rand` 0.8 / `sha2` 0.10 / `hmac` 0.12 / `zeroize` 1 carry the same dual licenses (verified via `cargo info` 2026-09-12). OSS-friendly, so the spike proceeds.                                                                                                                                                                                                                                                                                                                                                                                      | Any copyleft / network-clause alternative (would force the waiver flow; none needed)                                                                                                                               |
| 2026-09-12 | Phase 2 dep pins: `opaque-ke = "4.0.0"` (feature `argon2`), `argon2 = "0.5"`, `rand = "0.8"`, `sha2 = "0.10"` in `apps/signal/Cargo.toml`                                                                                                                    | Minimal versions interoperating with the Serenity client's bundled core: `serenity-kit/opaque` `Cargo.toml` (main) pins `opaque-ke` 4.0.0 + `argon2` 0.5 (+ `rand` 0.8.5, `sha2` 0.10.9), so exact-match versions share OPRF/KE/envelope byte layouts. `hmac` 0.12 pairs with the `sha2` 0.10 line (assertion MAC); `zeroize` 1 for per-boot secret hygiene.                                                                                                                                                                                                                                                                                                       | `opaque-ke` 4.1.0-pre.2 (pre-release; zero interop evidence against the pinned WASM bundle)                                                                                                                        |
| 2026-09-12 | Phase 2 suite: Ristretto255 OPRF + TripleDh/SHA-512 default; p256 rejected                                                                                                                                                                                   | Default matches RFC 9807 and the Serenity default bundle (`@serenity-kit/opaque`, not `-p256`): taking p256 would force the `@serenity-kit/opaque-p256` package switch plus re-vectoring every interop transcript for zero security gain.                                                                                                                                                                                                                                                                                                                                                                                                                          | p256 suite (package switch + re-vectoring cost, no gain)                                                                                                                                                           |
| 2026-09-12 | Phase 2 KSF: Argon2id mirrored from client config (`memory-constrained` default m = 2^16 KiB, t = 3, p = 4, v0x13); server names the type, never evaluates it                                                                                                | Serenity core evaluates the KSF client-side only (`CustomKsf` passed to client `finish` params; server `start`/`finish` take no KSF): the server names `argon2::Argon2` so the suite type matches, and evaluating server-side would put 64 MiB × 3-pass hashing on the PAKE hot path against the crate's split. ADR-017 §1/§2 evidence: round-trip tests drive `opaque-ke` 4.0.0 client flows with these exact params (Serenity message shapes), and the timing test shows server ops stay ms-scale (no KSF evaluated).                                                                                                                                            | Server-side KSF evaluation (hot-path cost, contradicts client-only split); invented params (repeats the TKT-009 invented-values risk)                                                                              |
| 2026-09-12 | Phase 2 store: ephemeral in-memory only (spike bound); `apps/signal/src/auth/opaque.rs` + `src/token.rs` internal modules, no public endpoints                                                                                                               | Verifier-store ownership is OPEN per ADR-017 §0 and the interop/tenancy evidence checklist does not exist yet — persisting verifiers now risks a credential-store rewrite (Repair R5). Pending logins are one-shot (consumed on finish), assertion `jti` single-use TTL-pruned (300 s spike TTL), per-boot HMAC secret zeroized on drop.                                                                                                                                                                                                                                                                                                                           | Persistent store now (prejudges OPEN ownership; rewrite risk)                                                                                                                                                      |
| 2026-09-12 | Phase 2 fail-closed: one generic denial everywhere + crate dummy-record path for unknown `sub`                                                                                                                                                               | `ServerLogin::start` with `None` substitutes a constant-time dummy record, so unknown/known-`sub` timing matches by construction; a single `"Authentication failed"` covers unknown `sub`, malformed messages, failed proofs, replayed logins, and duplicate enrollments (no oracles, per `privacy-ux.md` §9). `rg -i password apps/signal/src/auth` is empty, pinned by `no_credential_string_in_server_sources`. `cargo check` + `cargo test --bin csprng-signal` green (16/16).                                                                                                                                                                                 | Distinct errors per cause (enumeration oracle); hand-rolled dummy hashing (reinvents the crate mechanism)                                                                                                          |

## Repair (2026-09-10, authoritative — full review findings applied)

Scope: unblocks all 4 phases. Status stays `in-progress`; no phase AC is marked complete by this repair. Where this section conflicts with older ticket text, this section wins; struck scope lines are marked SUPERSEDED at source (scope L43–46 block, L194).

### R1. Ownership (authoritative)

Signal performs OPAQUE PAKE enroll/login verification + short-lived assertion issuance; Core validates the Signal assertion and owns JWT mint/validate/revoke + tenancy/role derivation from its own validation via membership lookup, never from a presented token; Gateway is proxy-only (no minting, no PAKE, no JWT state); Web talks to Gateway only. Verifier-store ownership stays OPEN per ADR-017 Decision (Option A Core-owned vs Option B Signal-owned tenant-scoped store) — no pick without interop + tenancy evidence. KDF params OPEN per ADR-017 §2. Rationale: `auth.md` §2 names only "Go authority" + generic "server" for PAKE-side work, so the ticket's dual assignment (Core enrollment L43–46 vs Signal PAKE Phase 2) was unresolvable at implementation level; the ADR owns constructions, hence OPEN rather than asserted.

### R2. Transport (authoritative per-route)

| Hop                   | Transport                                                                                             | Notes                                                                                                    |
| --------------------- | ----------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------- |
| Web → Gateway         | Public HTTPS `POST /api/v1/auth/*` (`/login`, `/validate`, `/logout`, `/refresh`)                     | Sole public surface                                                                                      |
| Gateway → Signal      | Internal gRPC only (OpaqueService/VerifyProof shape per ADR-017; TKT-059/ADR-005 pattern)             | Carries WASM PAKE proof; never browser-direct                                                            |
| Gateway → Core        | Internal RPC only (AuthService.ExchangeAssertion: Signal assertion → Core JWT)                        | Never browser-direct; distinct from Core HTTP below                                                      |
| Core handlers         | Internal HTTP `POST /api/v1/auth/validate` + `POST /api/v1/auth/revoke` (Fiber, Gateway-reached only) | Mint/revoke per auth.md §§1–2                                                                            |
| Signal public surface | NONE — no `/api/v1/auth/*` on Signal                                                                  | `opaque.rs` + `token.rs` are internal modules only; the `routes/auth.rs` endpoint implication is deleted |

### R3. Claim derivation (replaces L222 `tenant_id → from Signal token or default`)

`tenant_id`/`roles` are derived server-side at Core mint time from the validated assertion `sub` + membership lookup, NEVER copied from the Signal assertion value and NEVER defaulted. `sub` is mapped at Core mint time to the stable opaque `sub` (auth.md §1, never reassigned/recycled). Claim _names_ frozen per auth.md §2; wire _envelope serialization_ owned by ADR-017 §3. Rationale: rbac-rls.md §3 (schema IS the boundary, no `tenant_id` column) + §4.1 (claims extracted server-side) + derive-it-yourself tenancy.

### R4. Citation + path repairs (mechanical, applied)

- Every `ADR-003` in this ticket now reads `ADR-017` (auth constructions). ADR-003 is the Percona data layer and cannot ratify auth wire formats; TKT-009:9 said only "suggested ADR-003" before the slot was consumed.
- `auth.md line 25-27` → §0 (actors/runtimes); `line 44` → §2 P0 (passwords never reach server); `line 66` → §1 (exchange-time revocation + TTL denylist); `line 78` → §2 P0 (server stores OPAQUE record without seeing password); `line 112` → §4 (assertion-exchange/dual-issuance + sub continuity); `rbac-rls.md line 91` → §3 (schema boundary).
- Stale file plan corrected: no `apps/core/routes/`, no `apps/core/internal/jwt/` (both never existed) → `apps/core/internal/server/{server,middleware,handlers}.go` + `apps/core/internal/authz/{claims,membership}.go`; test path `go test ./internal/authz/... ./internal/server/...`.
- Duplicated decision rows removed (HS256 dup, verifier-store dup); transient-password row replaced by no-password-string rule (R5).
- Phase-status checkbox rows (`* status updated to *`) are informational tracking only, NOT acceptance gates; a phase completes only on its technical ACs.

### R5. Repair decisions (reasoning required)

| Date       | Decision                                                                   | Reasoning                                                                                                                                     | Alternatives rejected                                                           |
| ---------- | -------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------- |
| 2026-09-10 | New auth ADR is ADR-017, not ADR-003                                       | ADR-003 slot consumed by data layer (title-verified); reuse would collide titles and break the ADR index                                      | Reusing ADR-003 (collides; index break)                                         |
| 2026-09-10 | Verifier-store ownership left OPEN (ADR-017) instead of asserted to Signal | Architect evidence: auth.md never assigns PAKE-side storage to a runtime; asserting without interop evidence risks a credential-store rewrite | backend-lead draft asserting Signal-owned (adopted as preference, not ratified) |
| 2026-09-10 | No `password` string anywhere server-side                                  | P0 invariant (auth.md §2, privacy-ux §3); transient-marked fields still create the forbidden plaintext path (logs/heap/coredump)              | Transient-password field (deleted)                                              |
| 2026-09-10 | Issuer allowlist + multi-kid dispatch required day one                     | auth.md §1 MUST needs config-only rotation; single-secret HS256 + static kid satisfies neither half                                           | Single-secret HS256 as sufficient (kept as mechanism, not as compliance)        |
| 2026-09-10 | Status edits are not ACs                                                   | Status self-satisfies without negative tests; gates must be technical (binding, reuse, exchange-time, enumeration)                            | Keeping status rows as gates (rejected: masks Findings 8–10/12)                 |
| 2026-09-10 | TKT-009 A1–A7 carried forward (Day-one ACs §5)                             | Secreview advisories were routed to the auth ADR and never referenced in TKT-070; dropping them repeats the hardening gap                     | Dropping A-series (rejected: silent loss of reviewed hardening)                 |

## Phase 1: Core OPAUTH Implementation (TKT-070-1)

### Files to create/modify:

**New files:**

- `apps/core/internal/authz/mint.go` — mint/validate/revoke helpers co-located with `claims.go` (frozen profile v1 per auth.md §2)

**Modified files:**

- `apps/core/internal/authz/claims.go` — helpers only; no new claim fields (profile frozen, envelope per ADR-017 §3)
- `apps/core/internal/server/middleware.go` — JWT validation middleware (no OPAQUE logic in Core; was mislabeled `apps/core/server/middleware.go`)
- `apps/core/internal/server/server.go` — register validate/revoke routes (was mislabeled `apps/core/routes/routes.go`)
- `apps/core/internal/server/handlers.go` — validate/revoke handlers (was mislabeled `apps/core/routes/auth_routes.go`)

### API endpoints (Phase 1 Core):

| Endpoint                | Method | Description                                                                                                   |
| ----------------------- | ------ | ------------------------------------------------------------------------------------------------------------- |
| `/api/v1/auth/validate` | `POST` | Validate Signal's short-lived OPAQUE token and mint Core JWT (sub, tenant_id, roles, aud, iss, exp, iat, kid) |
| `/api/v1/auth/revoke`   | `POST` | Revoke/invalidate Core JWT (TTL-bound denylist + exchange-time check)                                         |

### API contracts (Phase 1 Core) — protocol-aligned, wire format deferred ADR-017

Per `auth.md §2` (P0): Core validates Signal's short-lived OPAQUE assertion and mints JWT profile v1 (`sub`, `tenant_id`, `roles`, `aud`, `iss`, `exp`, `iat`, `kid`). Per `auth.md §6`: exact request/response envelope shapes deferred to ADR-017 (JWT profile ratification). Per `auth.md §1`: revocation is exchange-time check + TTL-bound denylist (`line 66`).

- `POST /api/v1/auth/validate` — validates Signal assertion, returns Core-minted JWT profile v1.
- `POST /api/v1/auth/revoke` — invalidates Core JWT via denylist; TTL bounded by access lifetime (`auth.md §1`).

No definitive JSON wire schema pinned here; ADR-017 owns final envelope shape.

### Verification (Phase 1):

- [ ] `go test ./internal/authz/... ./internal/server/...` — all new tests pass
- [ ] `go build ./...` — core compiles clean
- [ ] Middleware attaches `authz.Claims` to fiber context
- [ ] Manual test: mint → validate → revoke cycle works

### Notes & Rationale

- OPAQUE protocol: password-blind auth — passwords never stored server-side
- Core-minted JWTs: other runtimes trust core's authority
- HS256 in Phase 1, RS256 + kid rotation in Phase 2 (Keycloak migration)
- Validation enforces: expiry, audience, issuer, subject stability
- Fallback: B1 platform admin two-source rule (JWT claims + MembershipRepository)

### Risks / open questions

- OPAQUE protocol edge cases (malformed requests, replay attacks)
- Token rotation / refresh key management
- Phase 2 Keycloak migration path (kid rotation, RS256)
- Cross-runtime trust verification (how runtimes validate core's tokens)

## Phase 2: Signal OPAQUE Protocol Server (TKT-070-2)

**Files to create/modify:**

- `apps/signal/src/auth/opaque.rs` + `apps/signal/src/lib/token.rs` — internal modules only (no public endpoints;PAKE verification + assertion issuance per Repair R1–R2; wire shapes per ADR-017)
- `apps/signal/src/routes/auth.rs` — DELETED per Repair R2 (implied public Signal endpoints; Signal exposes none)
- `apps/signal/src/lib/token.rs` — Short-lived token issuer (NOT JWT)
- `apps/signal/Cargo.toml` — Verify auth dependencies

**Signal contracts per auth.md §2 (P0):**

- Enrollment (`auth.md §2`): server stores OPAQUE record without ever seeing password, scoped to stable `sub`. Envelope format deferred to ADR-017.
- Login (`auth.md §2`): PAKE verifies to session success; server issues short-lived assertion (not a JWT; no claim envelope — `sub` mapped at Core mint time). Token shape deferred to ADR-017.
- No JWT minting by Signal (`auth.md §2` + decision log `line 112`): Core is JWT authority; Signal only issues short-lived assertion.
- Signal does NOT implement `/api/v1/auth/*` (Gateway/only-public-entry `line 25-27`).

**Contracts shown (per protocol spec — `design/privacy-ux.md` §3 OPAQUE flow, `auth.md` §2 P0):**

- Client-side (WASM): user enters passphrase; client fetches server salt/public info (`privacy-ux.md` §3); computes OPAQUE credential/envelope locally (`privacy-ux.md`); server never sees plaintext (`auth.md` §2, `line 44`).
- Client sends proof/auth message to Signal (`auth.md` §2: PAKE verifies to session success); Signal verifies proof against stored OPAQUE record (`auth.md` §2: server verifies without knowing password). Internal Signal↔Core: **via RPC (gRPC)** — not HTTP. Signal performs PAKE; Core owns access to envelope data. Exact message names/envelopes deferred to ADR-017 (`auth.md` §6`).
- On verification success: Signal issues short-lived assertion token (`auth.md` §2`; NOT a JWT claim envelope — `sub`mapped at Core mint time per decision log`line 112`).
- Envelope data: SUPERSEDED by Repair R1 — verifier-store ownership OPEN per ADR-017 Decision; tenant-scoped per rbac-rls.md §3 either way.

**Verification (Phase 2):**

- Signal protocol follows OPAQUE key exchange (`design/privacy-ux.md` §3): server salt fetched; client computes locally; proof sent; server verifies; session assertion returned. No plaintext ever transmitted (`auth.md` §2`).
- Signal issues only short-lived assertion (not JWT claim envelope); trust of Core JWT authority documented (`auth.md` §2`, `line 112`).
- Exact envelope/record formats deferred to ADR-017 (`auth.md` §6`); contracts here reference protocol flow only.

---

### Implementation Plan

This section outlines the concrete tasks for each phase, reflecting the accepted design where **Signal is the OPAQUE protocol server** (runs PAKE key exchange with WASM web client) and **Core is the JWT minting authority** (validates Signal's short-lived token and mints its own JWT with full claims).

---

### Phase 1 (Core): OPAQUE→Core Token Validation + JWT Minting

**Goal:** Implement Core's side of the OPAQUE auth flow — validate Signal's short-lived token and mint Core JWTs.

**Tasks:**

1. **Add `POST /api/v1/auth/validate` endpoint** (`apps/core/internal/server/handlers.go` + `server.go`)
   - Accept Signal's short-lived OPAQUE token (output from PAKE protocol) in request body
   - Validate token signature against Core's HS256 secret / KeyFunc kid dispatch
   - Check issuer against allowlist (Core is the trusted issuer)
   - Parse minimal claims (sub/username) from Signal token to identify user
   - Mint new Core JWT using `authz.MintClaims()` with full claim set:
     - `sub` → Signal's username (stable opaque identifier)
     - `tenant_id`/`roles` → SUPERSEDED by Repair R3 (derived server-side from validated `sub` + membership lookup; never copied, never defaulted)
     - `roles` → default `[RoleProvider]` for fresh session
     - `aud` → `"csprng-core"` (configured expected audience)
     - `iss` → `"csprng-core"` (configured expected issuer)
     - `exp` → 1 hour from now (Phase 1 short access lifetime)
     - `iat` → now
     - `kid` → `"phase1-hs256"`
   - Return minted Core JWT (claims envelope: sub, tenant_id, roles, aud, iss, exp, iat, kid)

2. **Enhance `POST /api/v1/auth/revoke` endpoint** (`apps/core/internal/server/handlers.go` + `server.go`)
   - Accept JWT token in request body
   - Add token to TTL-bound denylist (in-memory map with TTL = access lifetime)
   - Exchange-time check: reject revocation if token was already used for refresh
   - Persistent denylist option for Phase 2+ (database-backed)

3. **Update JWT middleware** (`apps/core/server/middleware.go`)
   - Ensure middleware attaches `authz.Claims` to fiber context from validated Core JWT
   - Two-source B1 admin rule remains: JWT claims OR `MembershipRepository.IsB1Admin()`
   - Per-tenant role enrichment via `MembershipRepository.GetMemberships` for non-B1 roles

4. **Write unit tests** (`apps/core/internal/authz/*_test.go` + `apps/core/internal/server/*_test.go`, co-located — no `internal/jwt/` package)
   - `TestValidateSignalToken` — validates Signal token, mints Core JWT
   - `TestRevokeCoreJWT` — invalidates Core JWT (denylist check)
   - `TestMintClaimsRoundTrip` — MintClaims → ValidateClaims round-trip
   - `TestB1AdminTwoSource` — B1 admin fast path + repo fallback

5. **Update `go build ./...`** — Core compiles clean with new auth routes

6. **Verification:**
   - `go test ./internal/authz/... ./internal/server/...` → all tests pass
   - `go build ./...` — core compiles clean
   - Manual test: Signal → Core token → JWT mint → validate → revoke cycle works

**Deliverables:**

- `POST /api/v1/auth/validate` accepts Signal token, returns Core JWT
- `POST /api/v1/auth/revoke` invalidates Core JWT
- Middleware attaches `authz.Claims` to fiber context
- All unit tests pass

---

### Phase 2 (Signal): OPAQUE Protocol Implementation (TKT-070-2)

**Goal:** Implement Signal's OPAQUE protocol server — PAKE verification, assertion issuance, no JWT minting, no plaintext storage.

**Tasks:**

1. Implement PAKE verification (`apps/signal/src/auth/opaque.rs`) per `auth.md §2` / `privacy-ux.md §3`: server provides public salt; client computes locally; server verifies proof against stored OPAQUE record (Argon2id-derived verifier, scoped to stable opaque `sub`).
2. Issue short-lived assertion token on verification success (`auth.md §2`); NOT a JWT claim envelope (`sub` mapped at Core mint time per decision log `line 112`). Token shape deferred ADR-017.
3. Ensure no plaintext password reaches server (`auth.md §2`, `line 44`, `line 78`).
4. Verify Signal compiles clean (`cargo check` / `cargo test`); document trust of Core JWT authority (`line 112`).
5. Confirm no `/api/v1/auth/*` endpoints exposed by Signal (`line 25-27`); Gateway is sole public entry.

**Deliverables:**

- Signal OPAQUE server verifies PAKE proof per protocol spec (`privacy-ux.md` §3, `auth.md` §2).
- Short-lived assertion issued (not JWT); no claim minting.
- No plaintext storage; only Argon2id verifier stored (`auth.md` §2`, `line 78`).
- Trust of Core JWT authority documented.

---

## Phase 3: Gateway Thin Auth Layer

**Goal:** Gateway acts as thin proxy — no minting, no OPAQUE logic, no JWT state.

**Gateway contracts (proxy-only):**

| Endpoint                        | Method | Proxies to                                                             | Returns to client                 |
| ------------------------------- | ------ | ---------------------------------------------------------------------- | --------------------------------- |
| `/api/v1/auth/login`            | `POST` | Signal (OPAQUE PAKE) → Core (`/api/v1/auth/validate`)                  | Core JWT profile v1               |
| `/api/v1/auth/validate` (proxy) | `POST` | Core (`/api/v1/auth/validate`)                                         | Core JWT unchanged                |
| `/api/v1/auth/logout`           | `POST` | Client-side clear (Gateway stateless; revocation handled by Core `§1`) | `{cleared:true}` (shape deferred) |
| `/api/v1/auth/refresh`          | `POST` | Core (`/api/v1/auth/validate` with refresh rotation `§1`)              | New Core JWT                      |

**Gateway tasks:**

1. Implement `/api/v1/auth/login` (Gateway HTTP proxy) — receive WASM auth request from Web (`privacy-ux.md` §3`); proxy through Signal OPAQUE verification (`auth.md` §2`) via internal gRPC (`TKT-059`); receive Signal assertion; proxy assertion to Core via internal RPC; return Core JWT profile v1 (`auth.md` §2`) to Web over HTTP. Gateway never modifies responses; never holds JWT state.
2. Ensure Gateway holds no JWT state (proxy-only); all auth decisions delegated to Signal (PAKE) and Core (JWT minting/validation). Internal Signal↔Core: via RPC (`user clarification`: Signal performs PAKE; Core owns envelope data access).
3. Gateway serves both HTTP (public) and gRPC (internal) per `TKT-059`; compiles clean; contracts verified (proxy forwards unchanged over both transports).
4. Document: Gateway is the sole public-facing entry (`auth.md §0`, `line 25-27`); internal runtimes (Signal, Core) accessed only through Gateway; Signal is OPAQUE server (`line 51`); Core is JWT authority (`line 28`).

**Gateway contracts per auth.md §2 / §0 (proxy-only, spec-aligned):**

- Gateway is dual-mode (`TKT-059`): **HTTP for public** (client-facing auth endpoints `/api/v1/auth/*`); **gRPC for internal** (Signal proxy via grpc-js clients; Core internal calls via gRPC). Signal/Core are internal-only (`auth.md §0`, `line 25-27`).
- `POST /api/v1/auth/login` (Gateway HTTP): receives WASM client request; proxies to Signal (`auth.md §2`: PAKE verification) — internal via gRPC (`TKT-059`); receives Signal short-lived assertion; proxies assertion to Core (`auth.md §2`: Core validates + mints JWT profile v1) — internal via RPC; returns minted Core JWT to Web (HTTP). Gateway modifies nothing; holds no JWT state.
- `POST /api/v1/auth/validate` (proxy): forwards Signal short-lived token to Core; returns Core's minted JWT unchanged.
- `POST /api/v1/auth/logout`: client-side JWT clearance; Gateway stateless (`auth.md §1`: revocation is exchange-time + TTL-bound denylist at Core, not Gateway).
- `POST /api/v1/auth/refresh`: forwards to Core (`auth.md §1`: refresh rotation with reuse detection); returns new Core JWT.
- Exact request/response envelope shapes deferred to ADR-017 (`auth.md §6`: JWT profile ratification); Core JWT profile v1 claims per `auth.md §2` (`sub`, `tenant_id`, `roles`, `aud`, `iss`, `exp`, `iat`, `kid`).

---

## Phase 4: Web Client (TKT-070-4)

**Web uses Gateway only (never Signal/Core directly).**

**Files to create/modify (Next.js `app` router):**

- `apps/web/src/app/auth/login/page.tsx` — OPAQUE login page (App Router)
- `apps/web/src/app/auth/logout/page.tsx` — Logout page
- `apps/web/src/app/auth/status/page.tsx` — Auth status display
- `apps/web/src/lib/auth.ts` — Auth client utilities (WASM OPAQUE)
- `apps/web/src/app/routes.ts` — Route configuration
- `apps/web/src/lib/api.ts` — API endpoint mapping (calls Gateway, not Signal/Core)

**Web contracts per auth.md §2 / §0 (spec-aligned):**

- Web communicates through Gateway only (`line 25-27`, `line 29`); never calls Signal/Core directly.
- WASM client performs pure OPAQUE protocol locally (`auth.md §2`, `design/privacy-ux.md`); sends request to Gateway (`POST /api/v1/auth/login`).
- Gateway proxies through Signal PAKE (`auth.md §2`) then Core JWT mint (`auth.md §2`); returns Core JWT profile v1 (`sub`, `tenant_id`, `roles`, `aud`, `iss`, `exp`, `iat`, `kid` per `auth.md §2`).
- Client stores JWT securely; protected routes check valid JWT (`auth.md §2`: sender-bound with DPoP/mTLS binding, audience scoping).
- Logout clears JWT (`auth.md §1`: revocation at exchange time + TTL denylist at Core, not Gateway state).
- Refresh uses Gateway proxy (`auth.md §1`: rotation with reuse detection; already-used refresh revokes chain).
- Auth status shows username from JWT `sub` claim (`auth.md §1`: stable opaque `sub` never reassigned/recycled).

**Web flow:**

1. WASM performs pure OPAQUE locally; sends proof to Gateway `/api/v1/auth/login`
2. Gateway proxies to Signal; receives short-lived token; proxies to Core; returns Core JWT
3. Client stores JWT securely; protected routes check valid JWT
4. Logout clears JWT; refresh uses Gateway proxy only

**Verification (Phase 4):**

- Web tests pass; UI flow verified manually (`WASM → Gateway → Signal → Gateway → Core JWT → Gateway → Client`)
- Protected routes require valid Core JWT (received via Gateway)
- Auth status displays username from JWT `sub` claim

---

### Day-one invariant ACs (added 2026-09-10 repair; NEEDS-ADR items pin behavior now, numbers/shapes after ADR-017)

**Phase 1 (Core):** unknown-issuer reject (`TestValidateUnknownIssuerRejected`); unknown-`kid` fail-closed (`TestValidateUnknownKidRejected`); config-only rotation, no rebuild (`TestRotationConfigOnlyNoCodeChange`); `sub` never reassigned/recycled (`TestSubNeverReassignedOrRecycled`); `rpId` persisted at enrollment, immutable (`TestRpIdImmutableAfterEnrollment`, NEEDS-ADR: apex value); short TTL + `aud` enforced every call (`TestValidateExpiredRejected`/`TestValidateWrongAudRejected`, NEEDS-ADR: values); refresh single-use + chain revocation on reuse (`TestRefreshReuseRevokesChain`); exchange-time enabled/membership + TTL-bounded denylist (`TestRevokedDeniedAtExchangeTime`/`TestDenylistEntryBoundedByAccessTTL`, NEEDS-ADR: sizing); sender-binding (DPoP-or-mTLS) fail-closed + step-up for consent/payment (`TestSenderBindingFailClosed`/`TestStepUpRequiredForConsentPayment`, NEEDS-ADR: shapes); generic-error/no-enumeration negatives incl. timing discipline, rate-limit genericity, forgot silence (`TestLoginUnknownUserGenericError`/`TestWrongPassphraseGenericError`/`TestErrorTimingDiscipline`/`TestRateLimitReturnsGeneric`/`TestForgotReturnsSilentAlwaysOk`); assertion `jti` single-use replay reject (`TestAssertionJtiSingleUseReplayRejected`, NEEDS-ADR: claims/windows); no break-glass/impersonation path (`TestNoBreakGlassPathExists`/`TestNoImpersonationClaimAccepted`); negative: zero server-side `password` strings (`rg -i password apps/core apps/signal apps/gateway`).

**Phase 2 (Signal):** salt-serve → proof-verify → assertion-issue (`TestOpaqueProofVerifyIssuesAssertion`); no-plaintext on wire/logs/store (`TestNoPlaintextPasswordOnWireOrStore`, NEEDS-ADR: envelope+KDF); tenant-scoped verifier, cross-tenant proof rejected (`TestVerifierTenantScopedIsolation`); rate-limited PAKE verify, generic lockout (`TestPakeVerifyRateLimitedGeneric`, NEEDS-ADR: thresholds).

**Phase 3 (Gateway):** no-retry-on-login (`TestGatewayLoginNoRetryOnFail`); reuse vs revoked propagate distinctly downstream, generic upstream (`TestGatewayPropagatesReuseVsRevokedDistinctly`); never log/cache proofs/assertions/JWTs (`TestGatewayNeverLogsOrCachesProofsOrJwts`).

**Phase 4 (Web):** Gateway-only choke point (`TestWebCallsGatewayOnly`); JWT in `httpOnly` cookie or memory only, never readable `localStorage`/URL (`TestWebJwtStorageHttpOnlyOrMemoryOnly`); `sub`-only display (`TestWebDisplaysSubOnly`); verbatim privacy-ux §9 failure/lockout copy (`TestWebLoginFailureGenericCopy`).

TKT-009 A1–A7 carry-forward: A2/A3/A7 covered by ACs above (windows/sizes OPEN→ADR-017); A1 (fallback-linking), A4 (allowlist ceremony), A5 (rpId/domain rule), A6 (verifier disposition) OPEN→ADR-017.

### Phase Tracking

| Phase             | Status                                 | Completed | Notes                                                                                                               |
| ----------------- | -------------------------------------- | --------- | ------------------------------------------------------------------------------------------------------------------- |
| Phase 1 (Core)    | `pending` → `in-progress` → `complete` | —         | JWT mint/validate/revoke; middleware; contracts `/api/v1/auth/validate`, `/revoke`                                  |
| Phase 2 (Signal)  | `pending` → `in-progress` → `complete` | —         | OPAQUE server per protocol spec (`auth.md §2`, `privacy-ux.md §3`); verifies PAKE; issues assertion; no JWT minting |
| Phase 3 (Gateway) | `pending` → `in-progress` → `complete` | —         | Thin proxy only; no minting/state; contracts `/api/v1/auth/login`, `/validate`, `/logout`, `/refresh`               |
| Phase 4 (Web)     | `pending` → `in-progress` → `complete` | —         | Client uses Gateway only (never direct Signal/Core); WASM → Gateway → Signal/Core → Gateway → Client                |

---

### Phase 1 Complete Checklist

- [ ] `POST /api/v1/auth/validate` accepts Signal's short-lived OPAQUE token (valid signature, correct issuer)
- [ ] `POST /api/v1/auth/validate` mints and returns Core JWT with sub, tenant_id, roles, aud, iss, exp, iat, kid
- [ ] `POST /api/v1/auth/revoke` invalidates Core JWT (exchange-time check + TTL-bound denylist)
- [ ] Middleware attaches `authz.Claims` to fiber context (from validated Core JWT)
- [ ] Unit tests: validate+JWT-mint, revoke all pass
- [ ] Core builds clean (`go build ./...`)
- [ ] Phase 1 ticket status updated to `complete`
- [ ] Phase 2 ticket status updated to `in-progress`

### Phase 2 Complete Checklist (Signal)

- [ ] Signal: OPAQUE protocol follows key exchange (`privacy-ux.md §3`, `auth.md §2`): server provides salt; client computes envelope/proof locally; server verifies; short-lived assertion returned (not JWT); no plaintext stored (`auth.md §2`, `line 78`).
- [ ] Signal: no independent JWT minting; claim structure delegated to Core (`auth.md §2`, decision log `line 112`).
- [ ] Signal contracts verified (manual + contract test); token is opaque assertion (not JWT claim envelope)
- [ ] Signal compiles clean; trust of Core JWT authority documented
- [ ] Phase 2 status updated to `complete`
- [ ] Phase 3 status updated to `in-progress`

### Phase 3 Complete Checklist (Gateway — proxy only)

- [ ] Gateway contracts: `/api/v1/auth/login`, `/validate`, `/logout`, `/refresh` all proxy correctly
- [ ] Gateway holds no JWT state; no independent minting; forwards unchanged
- [ ] Gateway is sole public-facing entry; internal runtimes (Signal, Core) accessed only through it
- [ ] Proxy contracts verified (WASM → Gateway → Signal → Gateway → Core → Gateway → Client)
- [ ] Phase 3 status updated to `complete`
- [ ] Phase 4 status updated to `in-progress`

### Phase 4 Complete Checklist (Web)

- [ ] Web login/logout/refresh uses Gateway only (never direct Signal/Core)
- [ ] WASM pure OPAQUE protocol; proof sent to Gateway; Core JWT received back via Gateway
- [ ] Protected routes require valid Core JWT (received through Gateway)
- [ ] Logout clears JWT; auth status shows `sub` from JWT claims
- [ ] Phase 4 status updated to `complete`

### Verification Evidence (per phase)

**Phase 1:** `go test ./internal/authz/... ./internal/server/...` → all pass; `go build` clean; middleware verified; contracts `/api/v1/auth/validate`, `/revoke` verified
**Phase 2:** Signal protocol verified against OPAQUE key exchange (`privacy-ux.md §3`); server salt fetched; client computes locally; proof verified; assertion returned; no plaintext path (`auth.md §2`); exact envelopes deferred ADR-017 (`auth.md §6`).
**Phase 3:** Gateway proxy contracts verified; no state/minting; forwards unchanged; sole public entry point
**Phase 4:** Web flow verified (WASM → Gateway → Signal → Gateway → Core JWT → Gateway → Client); protected routes work via Gateway

### Risks / Open Questions

- OPAQUE protocol edge cases (malformed requests, replay attacks) — Phase 1 concern
- Token rotation / refresh key management across phases — Phase 1→2 concern
- Cross-runtime trust verification mechanism — Phase 3 concern
- Phase 2+ Keycloak migration (RS256 + kid rotation) — deferred to ADR-017
