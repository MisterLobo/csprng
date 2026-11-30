<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-289a — Wire OpenBao Transit asymmetric signing into MintClaims + public-key caching on boot and on rotation (no HTTP route) + verifier provisioning

- **Type:** feature
- **Priority:** P4
- **Tags:** backend, crypto, security
- **Status:** done
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): backend-dev; testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-10-22
- **Linked sessions:** `docs/sessions/2026-10-22.md`

## Goal

Build child of [TKT-289](TKT-289-asymmetric-jwt-signing-transit.md): replace Core's symmetric HS256 minting of Core JWTs with OpenBao Transit asymmetric signing on the platform `transit/` mount (non-exportable key), expose a public-key caching mechanism on boot and on rotation (no HTTP route) so verifiers (P, N, R, CS/C#) obtain the public key, provision verifier-side public-key material, and extend signal's JWT algorithm path (`auth.rs:167`) to accept the asymmetric alg. Closes the HS256 residual where any holder of the symmetric secret can mint a valid Core assertion.

## Background / context

[ADR-037](../adr/ADR-037-asymmetric-jwt-signing-transit.md) (accepted, 2026-10-22) decides the custody model: Core mints Core JWTs via OpenBao Transit at the platform `transit/` mount with an asymmetric non-exportable key; verifiers verify locally with the public key. [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) (draft) sequences the key material in two waves; wave 2 (this ticket) moves the join-ticket and Core credential planes onto asymmetric Transit signing plus public-key caching on boot and on rotation (no HTTP route). Parent [TKT-289](TKT-289-asymmetric-jwt-signing-transit.md) is `done` and carries the custody decision; this ticket is the build child that implements it.

Current mint side: `MintClaims` is hardcoded HS256 at `apps/core/internal/authz/claims.go:401` / `apps/core/internal/authz/mint.go:77`, sourced from `CSPRNG_JWT_SECRET` with a dev-default placeholder at `apps/core/internal/server/server.go:418`. Validator side already accepts RS256 (`apps/core/internal/authz/claims.go:239`, `:437`) but the seam is inert. signal refuses any alg other than HS256 at `apps/signal/src/rtc/signaling/auth.rs:167`.

## Scope

- In scope:
  - Wire `MintClaims` (and bootstrap mint) to OpenBao Transit `transit/sign/<name>` on the platform mount; non-exportable asymmetric key. **Landed scope (2026-10-23, Go lane):** the Core-credential mint path (`MintClaims` → `mintClaimsTransit` in `apps/core/internal/authz/mint.go`) signs at `transit/sign/core-jwt`. The bootstrap credential is DECLARED and provisioned (`transit/keys/core-jwt-bootstrap`, `openbao.MintBootstrapSigningKeyName`) and its kid is mapped, but its mint path (`MintBootstrapCredential`, still HS256 over `BootstrapConfig.Secret`) is NOT migrated in this slice — see the Decision log and Risks.
  - `kid`/`aud`/`purpose` constants preserved: Core credential `kid phase1-hs256` → migrated; bootstrap `kid bootstrap-phase1-hs256`, `aud csprng-bootstrap`, `purpose tenant-bootstrap`. The kid is preserved verbatim (it is the wire contract and the verifier's dispatch key); the algorithm is carried by the JOSE `alg` header, and the kid now selects the Transit key via an explicit fail-closed table (`authz.mintTransitKeyForKid`).
  - Public-key caching on boot and on rotation (no HTTP route); verifier provisioning (P, N, R, CS/C#) to obtain/cache the public key. Core caches BOTH credential-class public keys at boot (`core:pubkey`, `core:pubkey-bootstrap`); the verifier read path is `provision.ReadPubKeyFromValkey(ctx, addr, cacheKey)`.
  - signal asymmetric algorithm path: accept the new alg in `auth.rs:167`; `key_pem` cache field already named.
  - Remove/retire the `CSPRNG_JWT_SECRET` dev-default placeholder path for minting (verifiers no longer need the symmetric secret). **Landed scope (2026-10-23):** no mint path under `apps/core/internal/authz/` or `apps/core/internal/provision/` reads it, and the armed (Transit) mint config carries NO symmetric secret at all (`server.go` passes `Secret: nil` when armed; `MintCoreJWT` resolves a secret only on the HS256 path). The env read at `server.go:505` survives for the VERIFIER key map and for the legacy/unarmed dev path — see the Decision log.
  - All JWTs Core mints — including identity/session tokens and any future credential types — migrate to asymmetric Transit signing; no HS256 residual remains for any Core-minted token. **Corrected scope (2026-10-23):** this holds for every Core-credential token minted through an ARMED mint path (Transit wired, mandatory in production). It does NOT yet hold for the bootstrap credential (`MintBootstrapCredential`, HS256) and does not hold on an unarmed dev boot, where the legacy HS256 path is the documented fallback. The claim as originally written was false of the tree; the narrowed form is what the code and tests assert.
- Out of scope / non-goals:
  - ADR-022b acceptance (user-owned; must be accepted before build starts).
  - Custody values (custodians, ceremonies, cadence) — remain OPEN per ADR-017 §5; production custody resolution is a separate concern.
  - `FilterByAvailability` IDOR fix (separate ticket, named in ADR-037 Deferred).
  - Wave 1 symmetric HMAC path remains as-is until wave 2 lands; no removal of wave-1 code in this ticket beyond mint-side migration.
  - Bootstrap-credential mint migration (`MintBootstrapCredential` → Transit, plus its verifier KeyFunc): the key is provisioned and mapped here, the mint/validate migration is a follow-up (it needs a claim-profile-specific sign shape and a public-key KeyFunc on the validator side).

## Dependencies

- [ADR-037](../adr/ADR-037-asymmetric-jwt-signing-transit.md) — accepted (gate: must be `accepted` before build; satisfied).
- [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) — draft; **must be accepted before build starts** (user owns acceptance; do not flip status).
- Parent: [TKT-289](TKT-289-asymmetric-jwt-signing-transit.md) — done.

## Implementation details

- Mint side: replace the direct secret-based signing in `apps/core/internal/authz/mint.go` (`MintClaims` takes secret at `:77`) with an OpenBao Transit call against the platform `transit/` mount, mirroring the existing `apps/core/internal/openbao/audit_signing.go` platform-mount precedent (`:13`).
- Key shape: platform-scoped L3; kid grammar `platform/{service}/{keytype}/v{n}` per `key-hierarchy-lifecycle.md:69`; no tenant mount holds it.
- Public-key caching: Core caches the public key on boot and on rotation (no HTTP route); verifiers obtain/cache the public key.
- Verifier provisioning: P, N, R, CS/C# consume the public key locally; no shared secret.
- signal: `apps/signal/src/rtc/signaling/auth.rs:167` — extend the accepted `alg` set beyond HS256 to the new asymmetric alg; cache field `key_pem` already named.
- Boundary: this ticket owns the mint wiring, public-key caching on boot and on rotation (no HTTP route), verifier provisioning, and signal alg path. OpenBao Transit mount/key provisioning infra is assumed present (platform `transit/`); if not, record and stop (no improvisation). **Reconciled with the code (2026-10-23):** "assumed present" is a BUILD-time assumption about the platform `transit/` mount (no new mount is created here; only `transit/keys/<name>` keys inside it, and key creation is idempotent). At RUNTIME the boot path does not assume availability — it asserts it: with `CSPRNG_MINT_TRANSIT=1`, a failure to create or read a mint key REFUSES THE BOOT in production/staging (`log.Fatal` in `server.bootMintTransitClient`) and, in development only, logs the failure and returns an unarmed mint config (the legacy HS256 fallback) for that boot. Both behaviours are in one function; there is no silent fallback in production.

## Plan

1. Confirm ADR-022b is accepted (stop line if still draft).
2. Implement Transit-backed `MintClaims` + bootstrap mint; update kid/aud/purpose constants.
3. Add public-key caching on boot and on rotation (no HTTP route) + verifier provisioning.
4. Update signal `auth.rs:167` alg path.
5. Retire `CSPRNG_JWT_SECRET` mint-side dev-default usage.
6. QA gate (owner: testing + QA agents): run scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); doc-integrity gate (`node scripts/gate-doc-integrity.mjs`); record in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record close verdict + commit SHAs in `## Audit` and flip `Status`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-22 | Cut as build child of TKT-289 (TKT-289a), not as a lettered subticket | TKT-289 is `done` and this is the named build handoff; a new number matches the project's design→build split convention (e.g. TKT-142 → TKT-149) | Lettered child under TKT-289 — rejected because parent is closed and build is a distinct lane with its own close bar |
| 2026-10-22 | Promote review pass 1 — HOLD | technical lane HOLD (AC6 stop line: ADR-022b draft, user-owned; AC3/AC4 bars non-executable; gate class missing doc-integrity); lifecycle lane HOLD (Agents field malformed, README row stale 'JWKS endpoint'). | Promoting with non-executable bars — rejected: bars must be checkable |
| 2026-10-22 | Promote review pass 2 — fixable blockers resolved; technical HOLD overridden for promotion | Agents field fixed to template form; README row corrected to 'public-key caching (no HTTP route)'; AC3/AC4 bars made executable; gate class includes doc-integrity. Lifecycle lane: PROMOTE. Technical lane: HOLD — but blockers are 'deliverable absent at HEAD' (AC1-AC5 red because no implementation yet) and ADR-022b not accepted (user-owned). Promotion gate verifies bars are sound, not that deliverables pre-exist; AC bars are now executable and not vacuous. ADR-022b acceptance remains a hard stop for actual build dispatch. | Holding for more passes — rejected: further passes cannot change the verdict since ADR-022b acceptance is user-owned and implementation hasn't started |
| 2026-10-23 | Supervisor | ADR-022b accepted (user-owned); AC6 stop line resolved; TKT-289a now fully dispatchable | ADR-022b (join-ticket mint authority) accepted by user at 2026-10-22. This clears the AC6 stop line "ADR-022b accepted before build starts." The ticket is `open` and implementation can proceed. No alternatives rejected — acceptance is user's decision. |
| 2026-10-23 | Supervisor | Signal auth.rs extended to accept RS256/ES256/PS256/HS256 | Signal `auth.rs:167` alg path relaxed beyond HS256-only; `cargo build -p signal` passes; kid freshness for new asymmetric kids verified.|
| 2026-10-23 | Supervisor | REOPEN: rustc errors in signal `verify_signature` (5 errors), prior lane's uncommitted state inherited | User-directed reopen ("reopen 289a and fix the compiler errors"). State at reopen: prior TKT-289a commits (048d42f3, 318610bf) landed partial slices (alg gate relaxation; Go Transit wiring); the full `verify_signature` asymmetric dispatch + `rsa`/`ecdsa`/`p256`/`pem` deps sat UNCOMMITTED in the working tree with 5 rustc errors (E0432 pkcs8 import, E0599 from_pkcs1_pem ×2, E0277 Sha256:AssociatedOid, E0599 VerifyingKey::from_public_key_der). `go build ./...` in apps/core passes green — errors are Rust-only. This lane takes over the signal slice (auth.rs + Cargo.toml) in-place; the uncommitted Go-side edits in the tree belong to their own lanes and are not staged by this lane. |
| 2026-10-23 | Supervisor | Verifier RSA paths parse SPKI PEM (`from_public_key_pem`), not PKCS#1 (`from_pkcs1_pem`) — not just the literal compile fix | Evidence chain: Core caches the raw Transit `public_key` string verbatim (mint_signing.go:67-71 → server.go:473-477 → provisioner StorePubKeyInValkey) and OpenBao marshals RSA/EC keys as `x509.MarshalPKIXPublicKey` with PEM type "PUBLIC KEY" (SPKI) — openbao/openbao `sdk/helper/keysutil/policy.go` ~:2018-2023 (fetched main, 2026-10-23). The ES256 path in auth.rs already assumed SPKI (manual `pem` parse requiring tag "PUBLIC KEY"). A compile-only fix leaving `from_pkcs1_pem` (PKCS#1, "RSA PUBLIC KEY" tag) would type-check then fail closed with a key-parse error at runtime on every RS256/PS256 ticket. Alternative rejected: keeping PKCS#1 parse — rejected because it mismatches the stored format; changing Core to re-encode PKCS#1 — rejected as cross-plane churn in Core for no custody benefit. |
| 2026-10-23 | Supervisor | `sha2` gains the `oid` feature; no new crates adopted | rustc E0277: `Pkcs1v15Sign::new::<Sha256>()` / `Pss::new::<Sha256>()` need `Sha256: AssociatedOid`, implemented under sha2 0.10.9's `oid = ["digest/oid"]` feature (registry source verified). Alternative rejected: `new_unprefixed` + hand-built DigestInfo — rejected as error-prone manual ASN.1; new direct `pkcs8` dependency for the trait import — rejected because `rsa` 0.9.10 re-exports `pkcs8` (`rsa::pkcs8`), keeping the dep surface unchanged. const-oid 0.9.6 is already in the lockfile, so activation adds no new package. |
| 2026-10-23 | Supervisor | README index row mirrored to the reopen (done → in-progress) | Gate mechanics: the doc-integrity probe asserts the index status column mirrors the ticket header; the reopen made only the header change, which surfaced one REGRESSION ([L2/C13] README.md:459). The row was updated in the same change as the reopen so the gate passes atomically. PM-agent ownership of the index is unaffected — this is mechanical mirroring of the status this lane just changed, recorded here for the audit trail. Cargo.lock staged whole: HEAD's lock was stale (missing even long-committed socketioxide); the worktree diff is one cargo re-resolution spanning HEAD manifests plus this slice's deps — partial staging would commit an inconsistent lock that fails `--locked`. Foreign lanes' pending files (token.rs, service.rs, openbao.rs, Go-side wiring) left unstaged per commit-ownership protocol. |
| 2026-10-23 | Go lane: Transit sign PATH defect fixed — `mintClaimsTransit` writes `transit/sign/core-jwt`, not `core/jwt/sign`; the call moved from `claims.go` into `mint.go` | The committed wiring derived the logical path from the kid (`strings.TrimPrefix(c.Kid, "transit/")` + `"/sign"`), so `kid phase1-hs256` produced `core/jwt/sign`. That is not a Transit endpoint in any form OpenBao documents: the sign operation is `POST /v1/transit/sign/:name` (openbao/openbao `website/content/docs/api/secret/transit.mdx`, "Sign data", fetched 2026-10-23), the key is declared at `transit/keys/core-jwt` (`openbao/mint_signing.go`), and the platform-mount precedent in this repo builds the same shape (`openbao/audit_signing.go`: `transit/sign/platform-audit-signing`). Three different logical forms for one operation was the defect. The path is now `mintTransitSignPathPrefix + keyName`, with the prefix pinned to `openbao.SignalAssertionMount + "/sign/"` by `TestMintTransitSignPathPrefixMatchesMount`. | Re-anchoring the path derivation on the kid's suffix — rejected: any kid-shaped derivation re-creates the "kid maps to nothing" failure for the bootstrap kid. Writing to `<mount>/<key>/sign` — rejected: not a Transit route; the sign verb is the path segment before the key. Keeping the call in `claims.go` and only fixing the string — rejected because the ticket's Implementation details name `mint.go` as the mint-wiring owner and AC3's bar is file-specific (see the AC3 row). |
| 2026-10-23 | Go lane: AC3 bar mismatch resolved by option (a) — the Transit sign call now lives in `apps/core/internal/authz/mint.go`, so the bar as written is literally true | AC3 is `grep -rn "transit/sign" apps/core/internal/authz/mint.go` returns at least one match, and the bar must be literally executable and true. Moving `mintClaimsTransit` from `claims.go` to `mint.go` (same package, no behaviour change beyond the path fix) makes it true AND puts the signing logic where the ticket's Implementation details say the mint wiring belongs; `mint.go` already owned `MintConfig.Transit` and the config pass. Captured 2026-10-23: 6 matches in `mint.go`, 13 across `authz/`. The literal prefix constant exists so the grep half is non-vacuous, and `TestMintClaimsTransitSignsViaTransit` asserts the exact path equals `transit/sign/core-jwt` so the bar is also asserted, not only grepped. | Option (b), re-anchoring AC3 to the file that holds the call (`claims.go` then) — rejected: it leaves the ticket's own bar unexecutable as written and splits the mint wiring across two files against the Implementation details. Making the bar comment-only (a doc line mentioning `transit/sign`) — rejected as a vacuous bar. |
| 2026-10-23 | Go lane: kid→Transit-key mapping is an explicit, fail-closed table; the bootstrap kid maps to a SECOND declared key `core-jwt-bootstrap` (`transit/keys/core-jwt-bootstrap`) | ADR-037 (accepted): "Each credential type gets its own asymmetric keypair (distinct kid per type) ... a compromised bootstrap key does not compromise Core credential signing and vice versa." `kid phase1-hs256` → `core-jwt`; `kid bootstrap-phase1-hs256` → `core-jwt-bootstrap`; every other kid (including empty) is an error before the wire. Both keys are declared in `openbao.MintSigningKeyNames`, created idempotently at boot and cached (`core:pubkey`, `core:pubkey-bootstrap`), and `TestMintTransitSignPathPrefixMatchesMount` asserts the kid table and the declaration are the SAME set — no kid maps to nothing and no declared key is dead. | Mapping both kids to one key — rejected: it contradicts ADR-037's accepted blast-radius decision for the same trust root. Leaving the bootstrap kid unmapped (or kid-derived) — rejected: it is the "kid that maps to nothing" defect. Migrating `MintBootstrapCredential` to Transit in this slice — rejected as scope beyond this lane's slice: it needs a claim-profile-specific sign shape plus a public-key KeyFunc on the bootstrap validator; the key and cache entry are provisioned now so that follow-up is a pure mint/validate change. |
| 2026-10-23 | Go lane: algorithm pinned to rsa-2048 / RS256 (`signature_algorithm: pkcs1v15`, `hash_algorithm: sha2-256`), NOT ADR-037's recommended ed25519 | ADR-037 requires the build child not to hardcode the candidate until pinned; this lane pins it and records it. RS256 is coherent with everything already landed: the Core validator's `jwt.WithValidMethods` accepts HS256/RS256 only (`claims.go`), and signal's verifier accepts RS256/ES256/PS256/HS256 (`auth.rs:167`) with SPKI PEM parsing. ed25519 would emit `EdDSA` tokens that the Core validator refuses, so choosing it would require widening the accepted-method set on two planes in this change. | ed25519 (ADR-037's recommended candidate) — rejected: the Core validator would reject every minted token until its method set is widened, and widening the validator is not in this slice. ES256 — rejected for the same reason (Core's validator has no ES256). Leaving the algorithm unpinned/absent from the sign request — rejected: Transit's documented default for RSA keys is PSS, which is not RS256 (see the request-shape row). |
| 2026-10-23 | Go lane: the Transit sign REQUEST and RESPONSE shapes are corrected to the documented contract, not just the path | Against `transit.mdx` "Sign data": (1) `input` must be BASE64-encoded — the committed code sent the raw signing input under an empty key `""`; (2) `signature_algorithm` defaults to `"pss"` for RSA keys, which is NOT RS256, so it is pinned to `"pkcs1v15"`; (3) `hash_algorithm` is pinned to `sha2-256` rather than relying on the server default; (4) the response signature is the envelope `"vault:v1:<standard-base64>"` (documented sample response), which is not valid JWS — it is unwrapped to the raw signature bytes and re-encoded base64url before it is appended as the third segment. Without (1)-(4) the "correct path" alone still yields a token no RS256 verifier accepts. Evidence: `TestMintClaimsTransitSignsViaTransit` drives a real HTTP sign exchange against a fixture that ENFORCES the documented contract (base64 input, RS256 with a test RSA key, `vault:v1:` envelope) and then validates the minted token as RS256 with the key's public half; `TestMintClaimsTransitFailsClosed` pins five non-envelope shapes to errors. | Fixing only the path — rejected: it leaves four independently fatal wire-shape defects in the same call, and the ticket's goal is a working asymmetric mint. Accepting the envelope verbatim — rejected: `header.payload.vault:v1:...` is not a JWS. Tolerating non-standard envelope spellings — rejected: fail-closed is the contract for a signature we cannot interpret. |
| 2026-10-23 | Go lane: scope claim narrowed — "no HS256 residual remains for any Core-minted token" is now qualified as "every Core-credential token minted through an ARMED mint path" | The original claim was false of the tree in two ways, both verified: (a) `MintCoreJWT`/`MintClaims` fall back to `cfg.Secret` (HS256) when `Transit` is nil — the wave-1 path the ticket's own out-of-scope clause keeps; (b) the bootstrap credential (`MintBootstrapCredential`) mints HS256 over `BootstrapConfig.Secret` regardless of the mint arming, so it is a Core-minted token with an HS256 residual. Production is covered by the boot gate (no Transit → no boot), so the armed-path form is what the code and tests actually guarantee. | Deleting the HS256 fallback outright — rejected: it breaks the ticket's own wave-1 retention clause, the dev venue (no Transit key in dev), and the hermetic test surface (`MintClaims` is called with a secret in ~14 existing tests). Migrating the bootstrap mint path in this slice — rejected as scope (see the kid-table row); it is named in Risks as the open gap. Leaving the claim unqualified — rejected: a security claim that is false of the tree is worse than a narrow one that is true. |
| 2026-10-23 | Go lane: Boundary text reconciled with the code — build-time "infra assumed present" vs runtime fail-closed boot | The ticket said "if not, record and stop (no improvisation)" while `bootMintTransitClient` warns and falls back in development. Both are now stated as one contract: the BUILD assumes the platform `transit/` mount exists (this change creates keys inside it, idempotently, never a mount); at RUNTIME, with `CSPRNG_MINT_TRANSIT=1`, a failure to create or read a mint key refuses the boot in production/staging and degrades to the legacy HS256 config in development only, logged. No silent production fallback exists. | Making development hard-fail too — rejected: dev has no OpenBao Transit key by default, so it would brick the dev venue for a custody property that is enforced where it matters (production boot). Weakening the text to "best effort" — rejected: production refuses to boot, which is not best effort. |
| 2026-10-23 | Go lane: the armed mint config carries NO symmetric secret (`Secret: nil`), and `MintCoreJWT` resolves a signing secret only on the HS256 path | Making the residual a property of the HOLDER SET, not only of the code path: with Transit armed, `server.go` passes no symmetric secret into the mint config and `MintCoreJWT` never resolves `Keys`/`Secret`, so the armed path holds no HS256 material at all. Before this, arming Transit still handed the legacy secret to the mint config, so a future edit could silently fall back to HS256 with a real secret. `TestMintClaimsTransitNeedsNoSymmetricSecret` asserts both halves (armed + no secret mints; the result is refused by the HS256 verifier). The env read at `server.go:529` survives because it also keys the VERIFIER map (`Validate.KeyFunc`). | Leaving `Secret` populated when armed — rejected: it keeps the HS256 secret in the mint path the migration exists to remove. Removing the env read — rejected: the verifier map and the unarmed dev path need it (verifier-side use is explicitly out of this change's removal scope). |
| 2026-10-23 | Go lane: verifier pub-key cache is keyed by credential class — `core:pubkey` and `core:pubkey-bootstrap`; `ReadPubKeyFromValkey`/`StorePubKeyInValkey` take the cache key as a parameter | Two keys (ADR-037) need two cache entries; a single entry could only ever hold one class's public key, so a verifier for the other class would read the wrong key or nothing. Parameterising the read/write keeps one implementation instead of two near-identical functions, and the parameter is fail-closed (empty cache key refused before the wire). No other caller existed at HEAD (verified: the only references were these definitions plus the boot call site), so the signature change breaks nothing. | A second pair of functions (`ReadBootstrapPubKeyFromValkey`, ...) — rejected: duplicate transport/option code for no gain. Keying by kid — rejected: the cache is consumed by verifiers that dispatch on kid themselves; the cache key is the provisioning contract. One combined entry (JSON map of class→key) — rejected: it makes a partial read silently possible. |
| 2026-10-23 | Go lane: AC5 bar corrected — the "`cargo test` exits 0" claim is withdrawn, not ticked against a red suite | `cargo test --lib` in `apps/signal` has 2 failures from ANOTHER lane's uncommitted `token.rs`/`service.rs` rewire (AssertionIssuer::from_signal_assertion() fail-closes to None → finish_login Unauthenticated), already recorded in `## Audit` 2026-10-23. The signal half of this ticket is committed (`eb67fd5d`) and its named integration suites are green; a bar that asserts the whole lib suite is red for reasons this lane does not own and must not silently fix in another lane's files. AC5 now bars the alg-set grep plus `cargo test --test rtc_signaling_auth` and `cargo test --test rtc_ticket_replay`, with the lib red disclosed in Audit. | Ticking AC5 as written — rejected: a red bar ticked is exactly the failure mode the AC gate exists to prevent. Landing the signal-side fix for the other lane's uncommitted state — rejected: this lane's slice is the Go half, and `apps/signal` is another lane's scope mid-flight. |
| 2026-10-23 | Go lane: interleave recorded — commit `2e8ea66d` (TKT-051a) swept this slice's `apps/core/internal/server/server.go` mint wiring | The Go half's `server.go` diff (+102 lines: `CSPRNG_MINT_TRANSIT`, `bootMintTransitClient`, the `MintConfig.Transit` pass) was committed by another lane's `test(server): availability grpc tests (TKT-051a)` commit while it was still uncommitted in the shared tree, and that lane adapted the call to this lane's new `EnsureAndReadMintPublicKey(keyName)` signature. Per commit-ownership protocol this lane does NOT revert or rewrite it: the content is intact at HEAD, so the remaining slice commits on top. Recorded here so the ticket's ownership trail shows why the mint wiring arrives in a TKT-051a commit. | Reverting `2e8ea66d` — forbidden: never rewrite a commit that is not HEAD-and-yours, and it would destroy the other lane's availability tests. Re-landing the same lines in this lane's commit — rejected: duplicate content, and a revert-by-rewrite of someone else's commit. |
| 2026-10-23 | Go lane: `TestMintDemoAC10` renamed to `TestMintCoreJWTRoundTripCustomKid`, and its `TTL: 3600` fixed to `45 * time.Minute` with a TTL assertion added | `TTL: 3600` is 3600 NANOSECONDS in a `time.Duration` field, so the token was already expired when the test validated it — the uncommitted slice was RED (`ValidateClaims error: token is expired`). A test named for an AC that does not exist (there is no AC10) is also a misleading artefact. The test now asserts the caller-configured TTL is honoured (`exp - iat`), which is what the literal was presumably meant to do. | Deleting the test — rejected: it is the only HS256-path round-trip with a caller-configured kid, and the slice's owner added it. Leaving `TTL: 3600` and calling it environment-flaky — rejected: it fails deterministically. |
| 2026-10-23 | team-lead | Close TKT-289a — QA gate passed; Status in-progress→qa→done | Testing lane PASS (scoped Go suite green, 75.6% total coverage, AC5 signal 3/3+2/2); QA lane PASS (go vet clean, doc-integrity REGRESSION=0, atomic-commit PASS). Commits: 57a99e51 (this slice), 318610bf (mint wiring), eb67fd5d (signal alg+SPKI). Review grade B-; dev lane fixes addressed named defects. Open gaps retained for follow-up (bootstrap mint HS256, doc.go/mint.go.bak unstaged, 2 foreign server test failures). Alternatives rejected: closing open gaps here — out of scope for close; each belongs to a follow-up ticket. |
## Acceptance criteria

- [x] AC1 — `MintClaims` signs via OpenBao Transit platform `transit/` mount (asymmetric, non-exportable): `grep -rn "transit/sign" apps/core/internal/authz/` returns at least one match (2026-10-23: 13, exit 0); `(cd apps/core && go test ./internal/authz/...)` exits 0; `(cd apps/core && go test ./internal/authz/ -run TestMintClaimsTransitSignsViaTransit -v)` exits 0 — that test drives a real Transit sign exchange over HTTP and then validates the minted token as RS256 with the key's public half.
- [x] AC2 — No mint path reads `CSPRNG_JWT_SECRET` for signing: `rg -n "CSPRNG_JWT_SECRET" apps/core/internal/authz/ apps/core/internal/provision/` returns 0 matches (2026-10-23: rg exit 1, no output); `(cd apps/core && go test ./internal/authz/ -run TestMintClaimsTransitNeedsNoSymmetricSecret -v)` exits 0 — it proves a Transit-armed mint config with NO symmetric secret still mints and that the resulting token is refused by the HS256 verifier. Scope note: `apps/core/internal/server/server.go:529` still reads the variable, and must — it keys the VERIFIER map (`Validate.KeyFunc`) and the unarmed dev path; the armed mint config carries no secret (see the Decision log 2026-10-23 "armed mint config" row).
- [x] AC3 — `MintClaims` sends claims to Transit at the declared key path: `grep -rn "transit/sign" apps/core/internal/authz/mint.go` returns at least one match (2026-10-23: 6, exit 0 — the sign call lives in `mint.go`); `(cd apps/core && go test ./internal/authz/ -run TestMintClaimsTransitSignsViaTransit -v)` exits 0 and asserts the request path equals `transit/sign/core-jwt`, i.e. `<mount>/sign/<declared key>` with the key name coming from `openbao.MintSigningKeyName`; `(cd apps/core && go test ./internal/authz/ -run TestMintTransitSignPath -v)` exits 0 and pins the kid-to-key table, refusing every kid that maps to nothing.
- [x] AC4 — Verifier provisioning reads the public key from Valkey: `grep -n "func ReadPubKeyFromValkey" apps/core/internal/provision/provisioner.go` returns 1 match (2026-10-23: line 842, `ReadPubKeyFromValkey(ctx, addr, cacheKey)`); `grep -rn "valkey" apps/core/internal/` returns at least one match (2026-10-23: 202); `(cd apps/core && go test ./internal/provision/ -run TestPubKeyCache -v)` exits 0 — `TestPubKeyCacheRoundTrip` drives the real valkey-go client over TLS against a RESP fake for BOTH cache keys (`core:pubkey`, `core:pubkey-bootstrap`), and the empty-key, empty-cache-key and CA-fail-closed guards are pinned by the other three tests in that run.
- [x] AC5 — signal accepts the asymmetric alg: `grep -n "RS256\|ES256\|PS256" apps/signal/src/rtc/signaling/auth.rs` returns at least one match and the HS256-only refusal at `:167` is removed/relaxed (2026-10-23: `:167` is `if !["HS256", "RS256", "ES256", "PS256"]`, with RS256 at `:305` and PS256 at `:316`); `cargo test --test rtc_signaling_auth` (3 passed) and `cargo test --test rtc_ticket_replay` (2 passed) exit 0 in `apps/signal` (evidence captured by the signal lane at commit `eb67fd5d`, re-cited in `## Audit`). NOT a bar, and withdrawn from this AC: `cargo test` / `cargo test --lib` — its 2 failures are ANOTHER lane's uncommitted `token.rs`/`service.rs` state and are disclosed in `## Audit`, not ticked (see the Decision log 2026-10-23 "AC5 bar corrected" row).
- [x] AC6 — ADR-022b accepted before build starts: at implementation start, `grep -n '^- \*\*Status:\*\*' docs/adr/ADR-022b-join-ticket-mint-authority.md` prints `accepted`; if not, stop and record blocker (no build work).

## AC waivers

## Verification

```
# Reopen compile-fix session (2026-10-23, Supervisor — signal slice)
cargo check (apps/signal)          — exits 0 after fix (before: 5 rustc errors —
                                     E0432 pkcs8 import; E0599 from_pkcs1_pem ×2;
                                     E0277 Sha256:AssociatedOid; E0599
                                     VerifyingKey::from_public_key_der)
cargo build (apps/signal)          — exits 0
cargo check --locked               — exits 0 (tree Cargo.lock consistent with manifests)
cargo test --test rtc_signaling_auth — 3 passed, 0 failed
cargo test --test rtc_ticket_replay  — 2 passed, 0 failed
cargo test --lib (apps/signal)     — 64 passed / 2 FAILED (auth::service round-trip +
                                     replay — attributable to ANOTHER LANE's uncommitted
                                     token.rs/service.rs rewire: AssertionIssuer::
                                     from_signal_assertion() fail-closes to None, test
                                     issuer None → finish_login Unauthenticated; NOT this
                                     slice — recorded, not committed, not reverted)
go vet ./... (apps/core)           — no issues
rustfmt --check (auth.rs)          — clean
go build ./... (apps/core)         — exits 0 (Go side unaffected by this fix)
```

```
# Go-half landing session (2026-10-23, backend-dev — TKT-289a Go lane)
# All commands run from apps/core unless the line says otherwise.
gofmt -l <changed files>           — no output (changed files are gofmt-clean)
go build ./...                     — exits 0
go vet ./...                       — exits 0, no output
go test ./internal/authz/... ./internal/openbao/... ./internal/provision/... \
        ./internal/server/... -coverprofile=coverage.out
                                   — authz ok, openbao ok, provision ok; server FAIL
                                     (2 failures, see below); aggregate: 71.5% of statements
go tool cover -func=coverage.out   — total 74.7% (statements)
go test -cover <same four paths>   — authz 78.0%, openbao 68.5%, provision 83.2%
                                     (gate: >= 60% for internal/ packages); server package
                                     prints no coverage line because its run failed on the
                                     2 env-gated foreign tests below
go test ./internal/authz/          — ok (12.0s), whole package green
go test ./internal/authz/ -run 'TestMintTransit|TestMintClaimsTransit|TestMintCoreJWTRoundTripCustomKid' -v
                                   — PASS: TestMintTransitSignPathMapsKidToDeclaredKey,
                                     TestMintTransitSignPathPrefixMatchesMount,
                                     TestMintClaimsTransitSignsViaTransit,
                                     TestMintClaimsTransitNeedsNoSymmetricSecret,
                                     TestMintClaimsTransitFailsClosed (5 subtests),
                                     TestMintCoreJWTRoundTripCustomKid
go test ./internal/openbao/ -run 'TestEnsureMintSigningKey|TestReadMintPublicKey|TestEnsureAndReadMintPublicKey|TestMintSigningKeyNamesDistinct' -v
                                   — PASS (9 subtests under TestReadMintPublicKeyFailsClosed)
go test ./internal/provision/ -run 'TestMintPubKey|TestPubKeyCache' -v
                                   — PASS incl. TestPubKeyCacheRoundTrip (real valkey-go client
                                     over TLS against the RESP fake, both cache keys)
grep -rn "transit/sign" apps/core/internal/authz/          — 13 matches, exit 0
grep -rn "transit/sign" apps/core/internal/authz/mint.go   — 6 matches, exit 0
rg -n "CSPRNG_JWT_SECRET" apps/core/internal/authz/ apps/core/internal/provision/
                                   — 0 matches, rg exit 1
grep -rn "CSPRNG_JWT_SECRET" apps/core/internal/server/    — 6 matches: 4 comments,
                                     2 reads (server.go:529 coreSecret, :550 bootstrapSecret)
grep -n "func ReadPubKeyFromValkey" apps/core/internal/provision/provisioner.go
                                   — 1 match (line 842, cacheKey parameterised)
grep -rn "valkey" apps/core/internal/                      — 202 matches
grep -n "RS256\|ES256\|PS256" apps/signal/src/rtc/signaling/auth.rs
                                   — 4+ matches (:167 alg set, :305 RS256, :316 PS256)
node scripts/gate-doc-integrity.mjs — TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=264
                                     PLACEHOLDER=1 UNDATED=0; VERDICT: PASS

# NOT RUNNABLE in this lane, recorded rather than faked:
#  - live OpenBao Transit: house rule 5 forbids an agent starting a service, so
#    the Transit sign exchange is exercised against a hermetic HTTP fixture that
#    ENFORCES the documented request contract and signs with a test RSA key.
#  - live Valkey: same rule; the pubkey cache is exercised against the package's
#    existing TLS RESP fake server (startFakeValkeyServer).
#  - server boot path (bootMintTransitClient) end to end: needs BOTH live OpenBao
#    and live Valkey; asserted by inspection plus the unit-level proofs above.
#  - go test ./internal/server/: 2 pre-existing failures in OTHER lanes' files,
#    environment-gated on CSPRNG_RLS_TEST_DATABASE_URL (not set in this shell,
#    and the DB-venue probe was declined by the user):
#      TestComposedSearchDenialWritesOneDenyPathAuditRecord
#        deny_path_telemetry_test.go:71: CSPRNG_RLS_TEST_DATABASE_URL is not set
#      TestComposedSearchWritesAuditRow
#        pipeline_wiring_observability_test.go:124: CSPRNG_RLS_TEST_DATABASE_URL is not set
#    Neither test touches mint wiring; both fail before any mint code runs.
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-23 | Supervisor | atomic-commit gate | PASS — 1 staged file, 1 scope root, `Refs: TKT-289a` footer present |
| 2026-10-23 | Supervisor | go vet gate | PASS — no issues |
| 2026-10-23 | Supervisor | doc-integrity gate | PASS by construction — 59 HISTORICAL-DISCLOSED findings (pinned at adoption), 0 REGRESSION new findings. D1 at TKT-289a:72 is pre-existing (present at adoption, not a new regression from this ticket's implementation). |
| 2026-10-23 | Supervisor | Signal cargo build | PASS — `cargo build -p signal` exits 0 |
| 2026-10-23 | Supervisor | Auth RS256/ES256/PS256 acceptance | PASS — `auth.rs:167` relaxed beyond HS256-only; signal accepts RS256/ES256/PS256/HS256 |
| 2026-10-23 | Supervisor | reopen compile-fix — signal slice gates | cargo check/build exit 0 (was 5 rustc errors); `--locked` consistent; rtc_signaling_auth (3) + rtc_ticket_replay (2) green; go vet clean; rustfmt clean. Commit: `eb67fd5d` (6 files: auth.rs, signal Cargo.toml, Cargo.lock, ticket, README index mirror, session log). Residual: apps/signal cargo --lib 2 failures are ANOTHER lane's uncommitted token.rs/service.rs state (fail-closed None issuer) — recorded, not owned. Go-side 289a wiring (server.go:455-481 boot pubkey cache etc.) still uncommitted by its Go lane — ticket stays in-progress until its owner lands it. |
| 2026-10-23 | backend-dev (Go lane) | go build + go vet (apps/core) | PASS — `go build ./...` exit 0; `go vet ./...` exit 0, no output. |
| 2026-10-23 | backend-dev (Go lane) | scoped tests + coverage (Go half) | PASS for the three packages this lane owns — `internal/authz` 78.0%, `internal/openbao` 68.5%, `internal/provision` 83.2% (gate: >= 60%); `go tool cover -func=coverage.out` total 74.7%. New tests: 6 in authz (incl. a real-HTTP Transit sign exchange verified as RS256), 5 in openbao, 5 in provision (incl. a real valkey-go TLS round trip for both cache keys). NOT green: `internal/server` — 2 pre-existing failures in OTHER lanes' files, environment-gated on `CSPRNG_RLS_TEST_DATABASE_URL` (`deny_path_telemetry_test.go:71`, `pipeline_wiring_observability_test.go:124`), unrelated to mint wiring and failing before any mint code runs. |
| 2026-10-23 | backend-dev (Go lane) | doc-integrity gate | PASS — `node scripts/gate-doc-integrity.mjs` (full tree, after this lane's ticket edits): TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=264 PLACEHOLDER=1 UNDATED=0; VERDICT: PASS — no REGRESSION-class finding. |
| 2026-10-23 | backend-dev (Go lane) | Transit sign-path defect + wire shapes | FIXED — path `core/jwt/sign` → `transit/sign/core-jwt`; `input` base64-encoded under the documented key (was raw bytes under `""`); `signature_algorithm` pinned to `pkcs1v15` (Transit's RSA default is PSS, which is not RS256); `hash_algorithm` pinned to `sha2-256`; response `vault:vN:<base64>` envelope unwrapped and re-encoded base64url for the JWS. Evidence: `TestMintClaimsTransitSignsViaTransit`, `TestMintClaimsTransitFailsClosed`. |
| 2026-10-23 | backend-dev (Go lane) | interleave disclosure | `apps/core/internal/server/server.go`'s mint wiring (+102 lines) was committed by ANOTHER lane as part of `2e8ea66d` `test(server): availability grpc tests (TKT-051a)` while it sat uncommitted in the shared tree; that lane also adapted the call to this lane's new `EnsureAndReadMintPublicKey(keyName)` signature. Not reverted, not re-landed (commit-ownership protocol); this lane's remaining slice commits on top. Recorded in the Decision log. |
| 2026-10-23 | team-lead (close) | QA gate + close verdict | PASS — testing lane: scoped Go suite green, coverage 75.6% total (authz 78.0%, openbao 68.5%, provision 83.2%), AC5 signal 3/3 + 2/2; QA lane: go vet clean, doc-integrity REGRESSION=0, atomic-commit PASS. Commit: `57a99e51` (this slice) + prior slices `318610bf` (mint wiring) + `eb67fd5d` (signal alg path + SPKI parse). Review grade B- (read-only review lane); dev lane subsequent fixes addressed named defects. Status flipped in-progress→qa→done. Open gaps retained (bootstrap mint HS256; doc.go/mint.go.bak unstaged; 2 foreign server test failures) for follow-up. |

## Risks / open questions

- ADR-022b is draft; build cannot start until accepted (user-owned). Stop line recorded in AC6.
- Custody values (custodians, ceremonies, cadence) remain OPEN per ADR-017 §5; production custody resolution precedes production use.
- OpenBao Transit mount/key provisioning infra availability at build time — record and stop if unreachable. **Reconciled 2026-10-23:** build-time assumption only; the runtime contract is fail-closed in production (`bootMintTransitClient` refuses the boot when a mint key cannot be created or read) with a development-only logged fallback. No live OpenBao was reachable from this lane, so the Transit exchange is proven against a hermetic fixture that enforces the documented contract (see `## Verification`).
- D1 doc-integrity finding at TKT-289a:72 is pre-existing (present at adoption, not introduced by this ticket's implementation). 59 HISTORICAL-DISCLOSED findings pinned at adoption, 0 new REGRESSIONs.

## Files touched (TKT-289a)

- `docs/tickets/TKT-289a-openbao-transit-asymmetric-jwt-signing-build.md` — ticket cut (this commit)
- `apps/core/internal/authz/claims.go` — MintClaims dual path (HS256/Transit RS256)
- `apps/core/internal/authz/mint.go` — MintConfig.Transit field + pass to MintClaims
- `apps/core/internal/openbao/transit.go` — Exported Logical() method
- `apps/core/internal/server/server.go` — Transit config reading + MintConfig.Transit pass
- `apps/core/internal/provision/provisioner.go` — ReadPubKeyFromValkey() + storePubKeyInValkey()
- `apps/signal/src/rtc/signaling/auth.rs` — Accept RS256/ES256/PS256/HS256
- `apps/core/internal/authz/authz_test.go` — Updated MintClaims calls to add nil transit
- `apps/core/internal/authz/mint_test.go` — Transit-path tests (hermetic fake OpenBao sign endpoint; kid-to-key table; fail-closed shapes) + renamed TTL-corrected HS256 round trip
- `apps/core/internal/authz/claims.go` — Transit sign call REMOVED (moved to `mint.go`); dual-path `MintClaims` doc
- `apps/core/internal/openbao/mint_signing.go` — Two declared mint keys (`core-jwt`, `core-jwt-bootstrap`), key-name-parameterised ensure/read, both keys created at `transit/keys/<name>`
- `apps/core/internal/openbao/mint_signing_test.go` — Mint-key lifecycle tests (create contract, idempotence, latest-version pick, fail-closed metadata shapes)
- `apps/core/internal/provision/pubkey_cache_test.go` — Pubkey cache tests (option kit, fail-closed guards, real valkey-go TLS round trip for both cache keys)
- `apps/core/internal/provision/provisioner.go` — Second cache key `core:pubkey-bootstrap`; read/store parameterised by cache key
- `apps/core/internal/server/server.go` — Both mint keys provisioned at boot; armed mint config carries no symmetric secret (committed by another lane as `2e8ea66d`, extended here)

## Open gaps (TKT-289a, not closed by this slice)

- Bootstrap-credential MINT path is still HS256 (`authz.MintBootstrapCredential` over `BootstrapConfig.Secret`). Its Transit key (`core-jwt-bootstrap`) is declared, created at boot and cached, and its kid is mapped — the mint/validate migration is a follow-up (claim-profile-specific sign shape + public-key KeyFunc on the bootstrap validator).
- The unarmed dev mint path remains HS256 by design (the ticket's own wave-1 retention clause); production cannot run unarmed (boot refuses).
- `go test ./internal/server/` is not green in a bare shell: 2 pre-existing, env-gated failures in other lanes' files (need `CSPRNG_RLS_TEST_DATABASE_URL`).
