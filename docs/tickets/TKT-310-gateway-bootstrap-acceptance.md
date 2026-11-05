<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Gateway acceptance of bootstrap-minted RS256 JWTs (wizard / tenant-journey routes)

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`

<!-- Draft-ticket pre-flight rule: this ticket is `draft`, not `open`. Before implementation dispatch it must pass the draft-ticket promotion review (TKT-258 loop: exactly two read-only lanes per pass — lifecycle + technical — fix → re-review until ACCEPT, max 10 passes; AC pass bars below are the loop's executable checklist and must be mechanically runnable). No implementation work starts until promotion to `open`. -->

## Goal

The gateway accepts RS256 bootstrap credentials minted by TKT-309 (`kid=bootstrap-phase1-hs256`, `aud=csprng-bootstrap`, `purpose=tenant-bootstrap`) on wizard / tenant-journey routes only, verifying them locally in `AuthMiddleware` against the bootstrap public key cached at Valkey `core:pubkey-bootstrap`, dispatched by `kid` — Core-JWT verification (`core:pubkey`, `kid=phase1-hs256`) is unchanged, every other route and every other credential fails closed with the existing generic 401, and no token value is ever logged.

## Background / context

- User ruling 2026-11-05 (binding): gateway acceptance of bootstrap-minted JWTs is a FOLLOW-UP, not part of TKT-309. TKT-309 stays CLI + asymmetric mint only; this ticket owns the gateway half. Verified at cut time, not adopted on trust.
- [TKT-309](TKT-309-admin-bootstrap-mint-cli.md) (draft) — owns CLI + `MintBootstrapCredential` asymmetric mint (RS256 via `transit/sign/core-jwt-bootstrap`). This ticket consumes its minted token shape; it does not mint, does not change the CLI, and does not block TKT-309.
- [TKT-080](TKT-080-bootstrap-credential.md) (done) — gateway slice was extract-only forward (`TenantJourneyGrpcBackend` in `apps/gateway/src/tenant-journey/backends.ts`, no local verification); Core validates via `ValidateBootstrapCredential` and binds the `jti` at first `POST /v1/tenants`. This ticket adds the local gateway verification TKT-080 left to the TKT-052 hook.
- [TKT-052](TKT-052-rbac-rls-implementation.md) (in-progress) — hook verification territory; this ticket consumes the `AuthMiddleware` seam, it does not implement the RBAC/RLS hook.
- ADR-037 (accepted, 2026-10-22) — each credential type gets its own asymmetric keypair; `kid`+`aud`+`purpose` separate bootstrap from Core; no HS256 residual for any Core-minted token.
- Current gateway state (verified 2026-11-05): `apps/gateway/src/auth/auth.middleware.ts` — `verifyBearerViaValkey` only reads Valkey `core:pubkey` (RS256); HS256 fallback only when `CSPRNG_MINT_TRANSIT` is not armed (line 151-161). `AuthMiddleware` is global (`app.use` in `apps/gateway/src/main.ts:54-55`); `publicPaths` covers only `/api/v1/auth/*`. Bootstrap tokens sign with the `core-jwt-bootstrap` key; their public key is cached at Valkey `core:pubkey-bootstrap` (`provisioner.go` `MintBootstrapPubKeyCacheKey`, line 797; `ReadPubKeyFromValkey`, line 842; written by `bootMintTransitClient`). The gateway never reads `core:pubkey-bootstrap`, so a bootstrap token presented at the gateway fails RS256 verification against `core:pubkey` today (wrong key → 401). TKT-309's minted token is therefore unusable at the gateway until this ticket lands.
- Tenant-journey routes (verified): `TenantJourneyController` `@Controller('v1')` in `apps/gateway/src/tenant-journey/tenant-journey.controller.ts` — `POST v1/tenants` (line 99), `PATCH v1/tenants/:slug` (139), `POST v1/tenants/:slug/complete` (189), `POST v1/tenants/:slug/retry` (210), `POST v1/tenants/:slug/invitations` (233), plus `GET` slug/status/invitations reads (79, 120, 170, 263).

## Scope

- In scope:
  - **Kid-dispatched verification in `AuthMiddleware` / `verifyBearerViaValkey`:** read the unverified `kid` header; `kid=bootstrap-phase1-hs256` → verify RS256 against Valkey `core:pubkey-bootstrap`; `kid=phase1-hs256` (Core) → verify RS256 against Valkey `core:pubkey` (existing path, unchanged); any other/absent `kid` on the armed path → fail closed. `aud`/`purpose` claims are checked on the bootstrap path (`aud=csprng-bootstrap`, `purpose=tenant-bootstrap`) in addition to signature.
  - **Route scoping:** bootstrap credentials are accepted ONLY on the wizard/tenant-journey own-row routes — `POST /v1/tenants`, `PATCH /v1/tenants/:slug`, `POST /v1/tenants/:slug/complete`, `POST /v1/tenants/:slug/retry`, `POST /v1/tenants/:slug/invitations` (the TKT-080 own-row set). A bootstrap token presented on any other route (booking/consumer, provider, discovery, auth non-public, etc.) is denied exactly as an invalid Core token is today.
  - **Fail-closed posture:** no HS256 fallback on the bootstrap path ever (armed or not — a bootstrap `kid` never falls through to the `JWT_SECRET` HS256 branch); missing bootstrap pubkey in Valkey → deny, never accept; `core:pubkey-bootstrap` read via the same Valkey/TLS idiom as `core:pubkey` (no new infra, no new env var).
  - **Token never logged:** verification logs carry cause/presence only (existing `auth denied: <cause> request_id=…` idiom); no token bytes, no `jti`/`sub` echo on the denial path beyond what the existing code already logs.
- Out of scope / non-goals:
  - Minting or the CLI: owned by TKT-309. This ticket consumes TKT-309's token shape; it mints nothing.
  - Core-JWT verification semantics: `core:pubkey` path, `publicPaths` (`/api/v1/auth/*`), and the unarmed HS256 fallback for Core tokens are unchanged.
  - Core-side bootstrap validation (`ValidateBootstrapCredential`, registry bind/revoke): owned by TKT-080/309. The gateway verifies signature + profile; Core remains the authority that binds/revokes the `jti`.
  - Journey backend forwarding (`TenantJourneyGrpcBackend` metadata forward): owned by TKT-080; this ticket only changes whether the request reaches it.
  - TKT-052 RBAC/RLS hook enforcement: not this ticket.
- Migration policy (`docs/architecture/migration-policy.md`): NOT triggered — no schema change, no models, no migrations.

### Scope boundary per consumed interface

| Interface (owner) | This ticket's half | Owner's half |
|---|---|---|
| Minted bootstrap token shape (`MintBootstrapCredential`, TKT-309) | Consumes: RS256 + `kid=bootstrap-phase1-hs256` + `aud=csprng-bootstrap` + `purpose=tenant-bootstrap`; gateway verification only | Minting, CLI, Transit signing — unchanged |
| `ValidateBootstrapCredential` + `BootstrapRegistry` (`authz/bootstrap.go`, TKT-080) | Consumes as downstream authority: a gateway-accepted token still reaches Core, which binds/revokes the `jti` | Purpose/aud/expiry enforcement, `jti` binding, revocation — unchanged |
| `TenantJourneyGrpcBackend.invoke` / metadata forward (`backends.ts`, TKT-080) | Consumes: only gateway-verified requests are forwarded with the bearer as metadata (existing forward, unchanged) | Forward mechanics, cause translation — unchanged |
| Valkey pubkey cache (`provisioner.go` `ReadPubKeyFromValkey` / `MintBootstrapPubKeyCacheKey`) | Reads `core:pubkey-bootstrap` over the same Valkey/TLS connection idiom as `core:pubkey` | Key ensure + cache write (`bootMintTransitClient`) — unchanged |
| `AuthMiddleware` global registration (`main.ts:54-55`) + `publicPaths` | Adds kid dispatch + route scoping inside the middleware | Registration, public auth paths — unchanged |
| HS256 fallback branch (`auth.middleware.ts:151-161`) | Excludes bootstrap `kid` from it categorically | Unarmed Core-token fallback — unchanged |

## Prerequisites

TKT-309 landing (mint side) — landing order: TKT-309 first (or in the same stack), this ticket second. This ticket gates on TKT-309's minted token shape (RS256, `kid`/`aud`/`purpose` as above) and does not block TKT-309. Tests run infra-free with a fake Valkey seam (see Plan); no live infra is required. If infra is reached during manual iteration, use the sanctioned scratch venue and never the durable cluster.

## Implementation details

- **Kid dispatch (committed):** decode the (unverified) JOSE header `kid` before verification. `kid == "bootstrap-phase1-hs256"` → Valkey key `core:pubkey-bootstrap`, `algorithms: ["RS256"]`, plus `aud == "csprng-bootstrap"` and `purpose == "tenant-bootstrap"` claim checks (`jsonwebtoken` `verify` options: `audience` + custom `purpose` check on the decoded payload). `kid == "phase1-hs256"` (or the existing Core path when no bootstrap scoping applies) → Valkey key `core:pubkey`, existing RS256 verify, unchanged. Any other `kid` (including absent) on the armed path → deny with cause `invalid token`; on the unarmed path the existing HS256 fallback applies to non-bootstrap kids only.
- **Pubkey cache keys (committed):** bootstrap = `core:pubkey-bootstrap` (mirrors `provisioner.go` `MintBootstrapPubKeyCacheKey`); Core = `core:pubkey` (unchanged). Both read through the existing `Redis`/`ioredis` client + `VALKEY_TLS_CA` idiom in `verifyBearerViaValkey`; no new env var, no new key name invented.
- **Route scoping (committed):** bootstrap-verified requests are allowed to proceed only when the request path matches the wizard own-row set — `POST /v1/tenants`, `PATCH /v1/tenants/:slug`, `POST /v1/tenants/:slug/complete`, `POST /v1/tenants/:slug/retry`, `POST /v1/tenants/:slug/invitations` (method + path pattern, matched against the already-normalised `req.path` the middleware sees; the controller prefix is `v1`, mounted under `/api` by the app — the middleware matches the same path form `publicPaths` uses, i.e. `/api/v1/…`). A bootstrap token verified on any other path is denied with the same generic 401 envelope (`code: invalid_or_expired`, `message: Authentication failed`) — no distinct status or body that would let a caller enumerate which routes accept bootstrap tokens.
- **Never HS256 for bootstrap (committed):** when `kid` is the bootstrap kid, the HS256 fallback branch (`!mintTransit && jwtSecret`) is skipped categorically, armed or not; a bootstrap token signed HS256 (e.g. a legacy pre-TKT-309 token) is denied at the gateway even in dev. Legacy HS256 bootstrap tokens verify only at Core (`ValidateBootstrapCredential`, TKT-309's verify fallback), never at the gateway.
- **Core path unchanged (committed):** Core tokens keep the exact existing behaviour — `core:pubkey` RS256 when armed, HS256 `JWT_SECRET` fallback when unarmed, `x-consumer-id` stamping on success. The bootstrap branch adds no behaviour to it.
- **Token never logged (committed):** denial/success logs keep the existing shape (`auth denied: <cause> request_id=…`); the new code logs no token, no `jti`, no `sub`, no pubkey material. The bearer is only decoded (header `kid`, payload claims for `aud`/`purpose`) inside the verify call.
- **Consumption of the TKT-289b seam (committed, mirrors TKT-309):** the gateway reads the same Valkey SPKI cache TKT-289b's verifier seam reads (`core:pubkey` / `core:pubkey-bootstrap`); this ticket consumes that cache layout, it does not redefine it. If TKT-289b is not yet landed, this ticket's bootstrap read ships behind the same cache-key contract and lands after 289b or in the same stack.

## Plan

1. **Kid dispatch + bootstrap verify:** extend `verifyBearerViaValkey` (or a sibling helper it calls) to read the unverified `kid`, select the Valkey key (`core:pubkey` vs `core:pubkey-bootstrap`), verify RS256 with `aud`/`purpose` checks on the bootstrap branch, and deny other kids fail-closed on the armed path.
2. **Route scoping:** gate the bootstrap-verified success path on the wizard own-row method+path set; bootstrap tokens elsewhere get the generic 401 envelope. Keep the Core success path (including `x-consumer-id` stamping) byte-for-byte in behaviour.
3. **HS256 exclusion:** skip the HS256 fallback branch for the bootstrap kid in both armed and unarmed modes.
4. **Tests:** `apps/gateway/src/auth/auth.middleware.bootstrap.spec.ts` (new, infra-free via a fake Valkey/Redis seam following the existing gateway spec patterns): bootstrap token accepted on `POST /v1/tenants`; bootstrap token denied on a booking route; Core token still accepted on its routes; wrong-key bootstrap token denied; HS256 bootstrap token denied while unarmed; missing `core:pubkey-bootstrap` denied; token never logged (sentinel assertion on captured logger output, mirroring TKT-080 D5).
5. Run scoped suite + static gates (see ACs), capture evidence for `## Verification`.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage, run static analysis (`npx tsc --noEmit`, `npx eslint` on touched paths), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
|---|---|---|---|
| 2026-11-05 | Priority P2 | Auth-path blocker for CLI-minted tokens: without the gateway half, every credential TKT-309 mints is unusable — the founder-bootstrap path dead-ends at the gateway 401. Below P0/P1 incident fixes, above routine features. | P1 (no live outage — founder bootstrap is blocked, existing users are not), P3 (the whole point of TKT-309 is founder bootstrap; a P3 would deprioritise the second half of the same path) |
| 2026-11-05 | Status `draft` (not `open`) | Draft-ticket pre-flight rule: draft tickets need promotion review (TKT-258, two read-only lanes, ACCEPT) before implementation dispatch. | `open` would skip the pre-flight loop the house rules require. |
| 2026-11-05 | Tags: backend, security (2 of max 3) | Verified against the README taxonomy (`architecture, backend, booking, frontend, database, devops, security, crypto, research, process, docs, dx, vision, workflow, design`): there is no `gateway` tag in the taxonomy, so the brief's suggested third tag is not a valid value. The change is a NestJS API middleware (backend) on an auth credential path (security) — same pair as TKT-309. | Adding `gateway` — not in the README taxonomy; inventing a tag forks the vocabulary the index mirrors. A third valid tag (e.g. `crypto`) — the crypto surface (Transit signing, keypairs) is TKT-289a/309's, not this ticket's. |
| 2026-11-05 | Responsible agent: backend-lead; roster complete with (pending) downstream roles, no Supervisor | The gateway is a backend API service (NestJS), and its auth middleware is backend-owned — same call as TKT-306 (gateway preflight, backend-lead). backend-lead owns close + next-action pointer; Supervisor must not appear in the lifecycle roster per AGENTS.md. | frontend-lead — owns `apps/web` (browser) surfaces; the gateway is the API tier, and no browser code is touched. frontend-dev as responsible — dev is the implementer, not the accountable lead. |
| 2026-11-05 | Kid dispatch inside the existing middleware, not a separate bootstrap middleware | One global `AuthMiddleware` already owns bearer verification for every route; a second middleware would mean two verifiers racing on the same header (the dual-verifier drift TKT-080 D2 already rejected). Kid dispatch keeps one verifier, one denial envelope, one log idiom. | Separate `BootstrapAuthMiddleware` mounted on wizard routes — two verification authorities parsing the same token, divergent denial codes, and the global middleware would still 401 bootstrap tokens before the second one ran. |
| 2026-11-05 | Route scope: wizard own-row writes only (`POST /v1/tenants`, `PATCH`, `complete`, `retry`, `invitations`), not the journey GET reads | TKT-080 scoped the credential to "own-row wizard ops only (`POST /v1/tenants`, own-row PATCH/status/complete/invite per TKT-049 contract)". The slug/status/invitation GETs are reads the journey needs for the wizard UI, but a bootstrap credential is a registration-session token whose blast radius must stay at the writes that bind/complete the tenant; Core remains the authority that decides reads. Minimising the accepted-route set is the fail-closed default. | Including the GET reads — a stolen bootstrap token could then enumerate tenant slug/status state for the TTL window. All `v1/*` routes — admits booking/consumer surface, exactly the blast radius the dedicated `aud` exists to prevent. |
| 2026-11-05 | Bootstrap kid never takes the HS256 fallback, even unarmed | ADR-037: no HS256 residual for any Core-minted token. A gateway HS256 acceptance for the bootstrap kid would keep a mint-capable symmetric path alive at the edge for the one credential handed to founders (the TKT-106z F21 residual class). Legacy HS256 bootstrap tokens still verify at Core (TKT-309 verify fallback, ≤30m window) — the gateway denying them does not strand founders, because the CLI mints RS256 once TKT-309 lands. | HS256 fallback for bootstrap kid when unarmed — dev convenience that re-opens the symmetric residual at the edge for the highest-value credential. |
| 2026-11-05 | Generic 401 for bootstrap-on-wrong-route (no distinct denial) | The existing envelope (`invalid_or_expired` / generic message) is the house no-enumeration posture (cf. TKT-080 `ExchangeAssertion` generic denial). A distinct "bootstrap token not accepted here" response would let any caller probe which routes accept bootstrap credentials. | Distinct 403 for bootstrap-on-non-wizard-route — enumerates the accepted-route set to unauthenticated callers. |
| 2026-11-05 | Consume TKT-289b's Valkey SPKI cache layout (`core:pubkey-bootstrap` via the same read idiom) | One cache contract, written by `bootMintTransitClient` (TKT-289a), read by Core's verifier (TKT-289b) and now the gateway — three readers, one writer, one key name. Redefining the key or the read idiom here would fork the contract across tiers. | A gateway-local key name or a second cache — two sources of truth for one public key, with drift surfacing as intermittent 401s. |
| 2026-11-05 | Gate on TKT-309 landing (mint side); does not block TKT-309 | The gateway half is only meaningful once tokens exist in the TKT-309 shape; TKT-309's CLI is independently useful (Core validates directly, e.g. operator-driven flows). Landing order 309 → 310 (or same stack) keeps each ticket independently landable and gateable. | Blocking TKT-309 on 310 — inverts the dependency (mint exists before acceptance) and holds the CLI hostage to gateway work. |

## Acceptance criteria

- [ ] AC1: bootstrap RS256 token accepted on `POST /v1/tenants`: pass bar `cd apps/gateway && npx jest src/auth/auth.middleware.bootstrap.spec.ts -t "accepts bootstrap token on POST /v1/tenants" --runInBand` → exit 0; the test builds an RS256 token (`kid=bootstrap-phase1-hs256`, `aud=csprng-bootstrap`, `purpose=tenant-bootstrap`) verified against the fake Valkey `core:pubkey-bootstrap` entry, invokes the middleware on `POST /api/v1/tenants`, and asserts `next()` is called.
- [ ] AC2: bootstrap token denied on a non-wizard route: pass bar `cd apps/gateway && npx jest src/auth/auth.middleware.bootstrap.spec.ts -t "denies bootstrap token on non-wizard route" --runInBand` → exit 0; same token on a booking route (`POST /api/v1/bookings`) asserts HTTP 401 with `code == "invalid_or_expired"` and `next()` not called.
- [ ] AC3: Core token path unchanged: pass bar `cd apps/gateway && npx jest src/auth/auth.middleware.bootstrap.spec.ts -t "still accepts Core token" --runInBand` → exit 0; a Core RS256 token (`kid=phase1-hs256`) against the fake `core:pubkey` entry is accepted on a Core route, and the unarmed HS256 fallback still accepts a Core HS256 token.
- [ ] AC4: wrong-key bootstrap token fails closed: pass bar `cd apps/gateway && npx jest src/auth/auth.middleware.bootstrap.spec.ts -t "denies bootstrap token signed by the wrong key" --runInBand` → exit 0; token signed with a different RS256 key asserts 401 + `next()` not called.
- [ ] AC5: HS256 bootstrap token denied even when unarmed: pass bar `cd apps/gateway && npx jest src/auth/auth.middleware.bootstrap.spec.ts -t "denies HS256 bootstrap token when unarmed" --runInBand` → exit 0; with `CSPRNG_MINT_TRANSIT` unset, an HS256 token carrying the bootstrap `kid`/`aud`/`purpose` asserts 401 (proves the fallback branch is skipped for the bootstrap kid — a vacuous pass would accept it).
- [ ] AC6: missing bootstrap pubkey fails closed: pass bar `cd apps/gateway && npx jest src/auth/auth.middleware.bootstrap.spec.ts -t "denies when core:pubkey-bootstrap is missing" --runInBand` → exit 0; fake Valkey returning no `core:pubkey-bootstrap` entry asserts 401 + `next()` not called.
- [ ] AC7: token never logged: pass bar `cd apps/gateway && npx jest src/auth/auth.middleware.bootstrap.spec.ts -t "never logs the token" --runInBand` → exit 0; the test captures logger output (sentinel token string) across accept + deny cases and asserts the token string appears in zero captured lines.
- [ ] AC8: static gate clean: pass bar `cd apps/gateway && npx tsc --noEmit -p tsconfig.app.json && npx tsc --noEmit -p tsconfig.spec.json` → exit 0, no errors; `npx eslint src/auth/` → exit 0, no errors.
- [ ] AC9: no new env var or key name invented: pass bar `grep -rn "process.env" apps/gateway/src/auth/auth.middleware.ts` → every match is one of the pre-existing vars (`CSPRNG_MINT_TRANSIT`, `VALKEY_TLS_CA`, `REDIS_URL`, `VALKEY_URL`, `JWT_SECRET`); `grep -rn "core:pubkey-bootstrap" apps/gateway/src/auth/` → exactly the bootstrap cache key string, matching `MintBootstrapPubKeyCacheKey` in `apps/core/internal/provision/provisioner.go`.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
cd apps/gateway && npx jest src/auth/auth.middleware.bootstrap.spec.ts --runInBand   → exit 0, all named tests pass
cd apps/gateway && npx tsc --noEmit -p tsconfig.app.json && npx tsc --noEmit -p tsconfig.spec.json  → exit 0
cd apps/gateway && npx eslint src/auth/                                            → exit 0, no errors
node scripts/gate-doc-integrity.mjs                                                → exit 0, REGRESSION 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
|---|---|---|---|
| — | — | — | Pending implementation; QA gate, code review, doc-integrity gate, and close verdict to be recorded here in gate order (test → static → code review → doc integrity → close). |

## Risks / open questions

- **Enumeration via distinct denial:** a caller probing routes with a bootstrap token could learn which routes accept it if denials differ. Mitigated by AC2's generic-401 commitment (same status, same envelope as any invalid token). Residual: timing differences between the Core-key and bootstrap-key verify paths — accepted; both are local RS256 verifies against Valkey-cached keys.
- **Bootstrap token used on a non-wizard route:** the route scope is the only barrier between a founder's wizard credential and the booking/consumer surface. Mitigated by AC2 + the committed method+path set; a route added later that the wizard needs must be added explicitly here, never by widening to a prefix.
- **Legacy HS256 bootstrap tokens at the gateway:** pre-TKT-309 HS256 tokens are denied at the gateway by design (AC5), though Core still verifies them for ≤30m. A founder holding a legacy token across the TKT-309 landing gets a 401 at the gateway and must re-mint — bounded, operator-visible, and the reason TKT-309 lands first.
- **TKT-289b dependency:** the Valkey SPKI cache layout is TKT-289b's seam; if 289b lands after this ticket, the bootstrap read ships against the same documented keys and lands after 289b or in the same stack. The kid-dispatch logic itself has no such dependency.
- **`kid` header spoofing:** `kid` is read unverified to select the key — safe only because signature verification follows immediately against the selected key and unknown kids fail closed. A forged `kid` can pick the wrong key and fail verification; it cannot pick a key it controls, because both keys are server-cached SPKI PEMs.

## Files touched (TKT-310)

<!-- Canonical record of scope: every file this ticket modifies or creates, with commit SHAs. Append-only; supersede with a new dated row if scope changes. -->

| File | Change | Commit |
|---|---|---|
| `apps/gateway/src/auth/auth.middleware.ts` | Modify: kid dispatch (`core:pubkey` vs `core:pubkey-bootstrap`), bootstrap RS256 verify with `aud`/`purpose` checks, wizard route scoping, HS256 exclusion for the bootstrap kid (planned) | — (pending) |
| `apps/gateway/src/auth/auth.middleware.bootstrap.spec.ts` | New: infra-free jest specs via fake Valkey seam (planned) | — (pending) |
| `docs/tickets/TKT-310-gateway-bootstrap-acceptance.md` | This ticket (cut 2026-11-05) | — (cut commit) |
