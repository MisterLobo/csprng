<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-289a — Wire OpenBao Transit asymmetric signing into MintClaims + public-key caching on boot and on rotation (no HTTP route) + verifier provisioning

- **Type:** feature
- **Priority:** P4
- **Tags:** backend, crypto, security
- **Status:** open
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-10-22
- **Linked sessions:** `docs/sessions/2026-10-22.md`

## Goal

Build child of [TKT-289](TKT-289-asymmetric-jwt-signing-transit.md): replace Core's symmetric HS256 minting of Core JWTs with OpenBao Transit asymmetric signing on the platform `transit/` mount (non-exportable key), expose a public-key caching mechanism on boot and on rotation (no HTTP route) so verifiers (P, N, R, CS/C#) obtain the public key, provision verifier-side public-key material, and extend signal's JWT algorithm path (`auth.rs:167`) to accept the asymmetric alg. Closes the HS256 residual where any holder of the symmetric secret can mint a valid Core assertion.

## Background / context

[ADR-037](../adr/ADR-037-asymmetric-jwt-signing-transit.md) (accepted, 2026-10-22) decides the custody model: Core mints Core JWTs via OpenBao Transit at the platform `transit/` mount with an asymmetric non-exportable key; verifiers verify locally with the public key. [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) (draft) sequences the key material in two waves; wave 2 (this ticket) moves the join-ticket and Core credential planes onto asymmetric Transit signing plus public-key caching on boot and on rotation (no HTTP route). Parent [TKT-289](TKT-289-asymmetric-jwt-signing-transit.md) is `done` and carries the custody decision; this ticket is the build child that implements it.

Current mint side: `MintClaims` is hardcoded HS256 at `apps/core/internal/authz/claims.go:401` / `apps/core/internal/authz/mint.go:77`, sourced from `CSPRNG_JWT_SECRET` with a dev-default placeholder at `apps/core/internal/server/server.go:418`. Validator side already accepts RS256 (`apps/core/internal/authz/claims.go:239`, `:437`) but the seam is inert. signal refuses any alg other than HS256 at `apps/signal/src/rtc/signaling/auth.rs:167`.

## Scope

- In scope:
  - Wire `MintClaims` (and bootstrap mint) to OpenBao Transit `transit/sign/<name>` on the platform mount; non-exportable asymmetric key.
  - `kid`/`aud`/`purpose` constants preserved: Core credential `kid phase1-hs256` → migrated; bootstrap `kid bootstrap-phase1-hs256`, `aud csprng-bootstrap`, `purpose tenant-bootstrap`.
  - Public-key caching on boot and on rotation (no HTTP route); verifier provisioning (P, N, R, CS/C#) to obtain/cache the public key.
  - signal asymmetric algorithm path: accept the new alg in `auth.rs:167`; `key_pem` cache field already named.
  - Remove/retire the `CSPRNG_JWT_SECRET` dev-default placeholder path for minting (verifiers no longer need the symmetric secret).
  - All JWTs Core mints — including identity/session tokens and any future credential types — migrate to asymmetric Transit signing; no HS256 residual remains for any Core-minted token.
- Out of scope / non-goals:
  - ADR-022b acceptance (user-owned; must be accepted before build starts).
  - Custody values (custodians, ceremonies, cadence) — remain OPEN per ADR-017 §5; production custody resolution is a separate concern.
  - `FilterByAvailability` IDOR fix (separate ticket, named in ADR-037 Deferred).
  - Wave 1 symmetric HMAC path remains as-is until wave 2 lands; no removal of wave-1 code in this ticket beyond mint-side migration.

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
- Boundary: this ticket owns the mint wiring, public-key caching on boot and on rotation (no HTTP route), verifier provisioning, and signal alg path. OpenBao Transit mount/key provisioning infra is assumed present (platform `transit/`); if not, record and stop (no improvisation).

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

## Acceptance criteria

- [ ] AC1 — `MintClaims` signs via OpenBao Transit platform `transit/` mount (asymmetric, non-exportable): `grep -rn "transit/sign" apps/core/internal/authz/` returns at least one match; `go test ./apps/core/internal/authz/...` exits 0.
- [ ] AC2 — No mint path reads `CSPRNG_JWT_SECRET` for signing: `rg -n "CSPRNG_JWT_SECRET" apps/core/internal/authz/` returns 0 matches; exit 0.
- [ ] AC3 — MintClaims sends claims to Transit: `grep -rn "transit/sign" apps/core/internal/authz/mint.go` returns at least one match; `go test ./apps/core/internal/authz/...` exits 0.
- [ ] AC4 — Verifier provisioning reads public key from Valkey: `grep -rn "valkey\|redis" apps/core/internal/` returns at least one match for the pubkey read in verifier code; `go test ./...` for verifier packages exits 0.
- [ ] AC5 — signal accepts the asymmetric alg: `grep -n "RS256\|ES256\|PS256" apps/signal/src/rtc/signaling/auth.rs` returns at least one match and the HS256-only refusal at `:167` is removed/relaxed; `cargo test` in `apps/signal` exits 0.
- [ ] AC6 — ADR-022b accepted before build starts: at implementation start, `grep -n '^- \*\*Status:\*\*' docs/adr/ADR-022b-join-ticket-mint-authority.md` prints `accepted`; if not, stop and record blocker (no build work).

## AC waivers

## Verification

```
<commands run and their evidence>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- ADR-022b is draft; build cannot start until accepted (user-owned). Stop line recorded in AC6.
- Custody values (custodians, ceremonies, cadence) remain OPEN per ADR-017 §5; production custody resolution precedes production use.
- OpenBao Transit mount/key provisioning infra availability at build time — record and stop if unreachable.

## Files touched (TKT-289a)

- `docs/tickets/TKT-289a-openbao-transit-asymmetric-jwt-signing-build.md` — ticket cut (this commit)
