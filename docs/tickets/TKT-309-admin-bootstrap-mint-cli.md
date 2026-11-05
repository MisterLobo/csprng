<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Admin CLI `mint-bootstrap` — operator subcommand to mint bootstrap credentials for b1 admins / founders, with the bootstrap mint moved to asymmetric Transit signing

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

`admin b1 mint-bootstrap` mints a single-use, short-lived bootstrap credential (`purpose=tenant-bootstrap`, `aud=csprng-bootstrap`, `kid=bootstrap-phase1-hs256`, TTL default 30m) for a b1 admin/founder by `--email` or `--user-id`, printed exactly once to stdout and never logged, written to a file, or persisted — and the mint itself is asymmetric: `MintBootstrapCredential` signs via OpenBao Transit (`transit/sign/core-jwt-bootstrap`, RS256) with local public-key verification, so no symmetric secret capable of minting exists in the binary, config, or env. HS256 is retained only as a legacy *verify* fallback for in-flight tokens minted before this ticket, never as a mint path.

## Background / context

- [TKT-080](TKT-080-bootstrap-credential.md) (done) — the mint primitive: `authz.MintBootstrapCredential(sub, cfg)` in `apps/core/internal/authz/bootstrap.go` (line 257). Shape-only by design: consults NO repository; confinement comes from purpose + dedicated aud + short TTL + `jti`; `BootstrapRegistry` binds the `jti` to one tenant at first create and revokes at `SeedOrgAdmin` seed. Validation is `ValidateBootstrapCredential`; the CLI does not validate.
- [TKT-082](TKT-082-b1-grant-cli.md) (done) — `admin b1 grant` in `apps/core/cmd/admin/b1.go`: DB-direct operator tool, never HTTP/gRPC, single-root policy, blind index + L3 ciphertext email sealing (TKT-127/128/141). This ticket reuses only the email→user resolution idiom (blind-index lookup `b1QUserByLookup`, `SELECT id::text FROM public.users WHERE email_lookup = $1`); it does not duplicate sealing or the grant logic.
- [TKT-083](TKT-083-b1-admin-runbook.md) (done) — b1 admin runbook; the operator procedure this CLI complements (grant first, then mint for founders).
- ADR-017 — auth values; TTL is spike-interim (`authz.BootstrapSessionTTL = 30m`), OPEN.
- ADR-037 (accepted, 2026-10-22) — asymmetric L3 JWT signing in OpenBao Transit: Core mints via `transit/sign/<name>`, verifiers verify locally with the public key; "This applies to every JWT Core mints, including any future credential types — there is no HS256 residual for any Core-minted token" (line 40); each credential type gets its own asymmetric keypair, `kid`+`aud`+`purpose` separate bootstrap from Core (lines 33–40).
- [TKT-289](TKT-289-asymmetric-jwt-signing-transit.md) (done) + [TKT-289a](TKT-289a-openbao-transit-asymmetric-jwt-signing-build.md) (done, 2026-10-23) — landed the asymmetric mint path for the **Core credential**: `MintConfig.Transit *openbao.TransitClient` in `apps/core/internal/authz/mint.go` (line 95); `MintClaims` signs RS256 via `transit/sign/<key-name>` when armed (`mintClaimsTransit`, line 296), fail-closed with no HS256 fallback (line 294); `mintTransitKeyForKid` maps kids to declared Transit keys (`mint.go:265`), and already maps `DefaultBootstrapKid` (`bootstrap-phase1-hs256`) → `openbao.MintBootstrapSigningKeyName` (`core-jwt-bootstrap`, `apps/core/internal/openbao/mint_signing.go:57`); boot wiring `bootMintTransitClient` (`server.go:488`) ensures both keys, caches public keys in Valkey (`core:pubkey`, `core:pubkey-bootstrap`, `provisioner.go:790/792`), and production refuses to boot without `CSPRNG_MINT_TRANSIT=1`. **Current state gap:** `MintBootstrapCredential` (`bootstrap.go:257`) still signs HS256 (`jwt.SigningMethodHS256`), `BootstrapConfig` has no `Transit` field, and `server.go:672-677` says so verbatim ("the (still-HS256) bootstrap mint path, both outside this ticket's mint-side migration"). TKT-289a's Audit retains "bootstrap mint HS256" as an open gap for follow-up; [TKT-289b](TKT-289b-core-verify-keys.md) (in-progress) names "Migrating `MintBootstrapCredential` to Transit" as out of scope for the verifier slice. **This ticket is that follow-up.**
- [TKT-289b](TKT-289b-core-verify-keys.md) (in-progress) — verifier-side RS256/SPKI KeyFunc (Valkey `core:pubkey` / `core:pubkey-bootstrap` read via `ReadPubKeyFromValkey`, `provisioner.go:842`) for kids `phase1-hs256` / `bootstrap-phase1-hs256`. It owns verifier reading; this ticket owns the bootstrap mint.
- User request (verbatim): "add cli subcmd in admin that mints bootstrap creds for b1 admin/founders." Steering amendment 2026-11-05 (binding): the CLI must use asymmetric keys for minting, not HS256 — TKT-309 must not leave the CLI minting HS256. No existing ticket covers the CLI mint subcommand (searched: none found).
- Cobra tree today: `apps/core/cmd/admin/admin.go` `newRootCmd()` → `admin b1` group (`newB1Cmd()` in `b1.go`) with `grant` child; sibling groups `key`, `tenant`, `db`.

## Scope

- In scope:
  - **Asymmetric bootstrap mint (authz layer):** add a `Transit *openbao.TransitClient` field to `BootstrapConfig` (`bootstrap.go`), mirroring `MintConfig.Transit` (`mint.go:95`); when armed, `MintBootstrapCredential` signs RS256 via `transit/sign/core-jwt-bootstrap` (`openbao.MintBootstrapSigningKeyName`) through the landed `mintTransitKeyForKid` / `mintTransitSignPath` mapping (no new path derivation — the mapping is explicit and fail-closed, `mint.go:265`), with `kid` = `DefaultBootstrapKid`, `aud` = `csprng-bootstrap`, `purpose` = `tenant-bootstrap` retained. Fail-closed when Transit is unavailable (return `ErrBootstrapUnavailable`, never fall back to HS256).
  - **Local public-key verification on the mint path:** `ValidateBootstrapCredential` verifies RS256 locally with the bootstrap public key (SPKI PEM, read from `core:pubkey-bootstrap` Valkey cache / `VerificationKeyFunc` per the TKT-289b seam — consume, do not rebuild); HS256 accepted by the parser (`WithValidMethods`, `bootstrap.go:320`) only as legacy verify fallback for tokens minted before this ticket (see Risks).
  - **Server wiring:** thread the armed Transit client into the bootstrap config (`server.go` AuthService construction), same client as `bootMintTransitClient` returns; when `CSPRNG_MINT_TRANSIT` is off (dev), bootstrap mint keeps the HS256 secret path (dev default), matching Core's gate.
  - New cobra subcommand `admin b1 mint-bootstrap` in `apps/core/cmd/admin/` (new file `mint_bootstrap.go`, wired into `newB1Cmd()`), calling `MintBootstrapCredential` with the Transit-armed `BootstrapConfig`.
  - `--email` / `--user-id` subject resolution: `--email` resolves via the existing blind-index lookup (`b1QUserByLookup`); `--user-id` accepts a UUID directly. Exactly one required; both given or neither = fail-closed error, exit non-zero, nothing printed to stdout.
  - `--ttl` flag (Go duration, default = `authz.BootstrapSessionTTL` 30m), bounded: `>0` and `<= 24h`; out of bounds = fail-closed error.
  - Optional user-existence check for `--user-id`: a `SELECT id FROM public.users WHERE id = $1` existence probe (explicit column list, never `SELECT *`); unknown id = fail-closed error. No DB write of any kind.
  - Output: token printed exactly once to stdout (`token=... jti=... sub=... exp=...` one line, see Implementation details). Never logged (no `log.*` of the token), never written to a file, never passed through stderr.
- Out of scope / non-goals:
  - Any change to mint shape or claim profile: `bootstrapJWTClaims` (sub + purpose + aud + iss + exp + iat + jti; NO roles, NO tenant_id) is TKT-080-owned and unchanged; this ticket changes only the signing method and key source.
  - Any change to b1 grant / user sealing: `b1.go` grant + users-seal owned by TKT-082/127/128 — this ticket may reuse the blind-index lookup helper but does not duplicate sealing, does not insert users, does not touch `b1_admins`.
  - Any HTTP/gRPC surface: no route, no RPC, no gateway forwarding (gateway slice owned by TKT-080). CLI only, matching TKT-082's "DB-direct operator tool" trust posture.
  - Verifier-side KeyFunc dispatch for Core JWTs: owned by TKT-289b (in-progress) — this ticket consumes its seam (Valkey SPKI read), it does not rebuild it; if TKT-289b is not yet landed, this ticket's verifier half ships behind the same seam it defines and lands after 289b or in the same stack.
  - Registry persistence: CLI-minted tokens are not pre-registered; binding happens at first `POST /v1/tenants` via `BootstrapRegistry` (TKT-080).
- Migration policy (`docs/architecture/migration-policy.md`): NOT triggered — no schema change, no models, no migrations.

### Scope boundary per consumed interface

| Interface (owner) | This ticket's half | Owner's half |
|---|---|---|
| `MintBootstrapCredential` / `BootstrapConfig` (`authz/bootstrap.go`, TKT-080) | Adds `Transit` field + RS256/Transit signing branch; CLI caller | Claim profile, `jti`, DefaultBootstrap* constants — unchanged |
| `MintClaims` / `MintConfig.Transit` (`authz/mint.go`, TKT-289a) | Reuses `mintClaimsTransit` shape + `mintTransitKeyForKid` mapping for the bootstrap kid | Core-credential mint path — unchanged |
| `ValidateBootstrapCredential` (`authz/bootstrap.go`, TKT-080) | RS256 local public-key verification when Transit-armed (consume TKT-289b seam) | Purpose/aud/issuer/`jti`/expiry enforcement, registry consult — unchanged |
| `openbao.MintBootstrapSigningKeyName` / `mint_signing.go` (TKT-289a) | Signs through the declared `core-jwt-bootstrap` key | Key declaration/ensure/boot cache write — unchanged |
| Blind-index email lookup `b1QUserByLookup` (`b1.go`, TKT-082/127/128) | Reuses the lookup query/helper to resolve `--email` → user id | Sealing, grant, `b1_admins` policy — unchanged |
| `config.LoadConfig` env idiom (`CSPRNG_MINT_TRANSIT`, `OPENBAO_ADDR/TOKEN/CACERT`) | Arms the Transit client in the CLI via the same env contract as `bootMintTransitClient` | Config struct + LoadConfig — unchanged |
| Cobra tree `newB1Cmd()` (`admin.go`, `b1.go`) | Adds one child command | Existing groups/commands — unchanged |

## Implementation details

- **Command shape:** `admin b1 mint-bootstrap` — child of the existing `b1` group (`newB1Cmd()`), file `apps/core/cmd/admin/mint_bootstrap.go`.
- **Flags:**
  - `--email string` — founder/b1-admin email, resolved through the blind index.
  - `--user-id string` — user UUID, used directly; exactly one of `--email`/`--user-id` required (both or neither → error).
  - `--ttl duration` — default `30m` (`authz.BootstrapSessionTTL`); bounds `> 0`, `<= 24h`.
- **Asymmetric mint (committed, supersedes the HS256 cut-time decision):** `BootstrapConfig` gains `Transit *openbao.TransitClient`, mirroring `MintConfig.Transit`. When non-nil, `MintBootstrapCredential` builds the same `bootstrapJWTClaims`, forms the JWS signing input (base64url header + payload), and signs via `transit/sign/core-jwt-bootstrap` — reusing the `mintTransitKeyForKid` → `openbao.MintBootstrapSigningKeyName` mapping and the `mintClaimsTransit` wire contract (path `transit/sign/<key-name>`, `input` base64-std, `hash_algorithm=sha2-256`, `signature_algorithm=pkcs1v15`, `vault:v<N>:` unwrap to base64url). JOSE `alg` = `RS256`; header `kid` stays `DefaultBootstrapKid` (`bootstrap-phase1-hs256`), `aud` stays `csprng-bootstrap`, `purpose` stays `tenant-bootstrap`. An armed config needs NO `Secret`/`Keys` (mirror the `MintConfig` contract, `mint.go:79-87`).
- **Fail-closed (committed):** Transit armed but unreachable / key unmapped / empty signature → `ErrBootstrapUnavailable`, non-zero CLI exit, no token. There is NO fallback to HS256 on the armed path (mirror `mintClaimsTransit`, `mint.go:288-294`). The CLI refuses to run in a mode where it would silently mint HS256 in production: if `CSPRNG_MINT_TRANSIT` is unset/`0` and `ENV=production` (via `config.LoadConfig`), the CLI errors "bootstrap mint requires CSPRNG_MINT_TRANSIT=1 (ADR-037)"; dev keeps the HS256 secret path only outside production, matching `bootMintTransitClient`'s gate.
- **Verification (committed):** `ValidateBootstrapCredential` accepts `RS256` (already in `WithValidMethods`, `bootstrap.go:320`); when the config carries the bootstrap public key (SPKI PEM from the `core:pubkey-bootstrap` Valkey cache, via the TKT-289b seam / `VerificationKeyFunc`), RS256 tokens verify locally against it — no Transit call on the verify path. HS256 remains accepted by the parser ONLY as legacy verify fallback for tokens minted before this ticket (bounded by the 30m TTL, so the window closes on its own); the mint path never produces HS256 once armed. `kid`+`aud`+`purpose` separation is retained exactly: a Core credential still fails bootstrap validation on purpose/aud, and vice versa.
- **CLI wiring (committed):** the CLI builds the Transit client with `provision.NewOpenBaoTransitClient` (same constructor `bootMintTransitClient` uses, `server.go:496`), reads `OPENBAO_ADDR` (default `https://localhost:8200`), `OPENBAO_TOKEN`, `OPENBAO_CACERT` through the existing config idiom — no new env vars. It ensures the `core-jwt-bootstrap` key exists (idempotent ensure, `EnsureAndReadMintPublicKey`) before minting so first-run works. `CSPRNG_BOOTSTRAP_SECRET`/`CSPRNG_JWT_SECRET` are NOT read by the CLI on the armed path (the armed path must not hold HS256 material at all, per `server.go:660-677`).
- **Output shape (committed):** exactly one line to stdout: `token=<jwt> jti=<jti> sub=<uuid> exp=<rfc3339>`. Nothing else on stdout. Errors go to stderr, exit non-zero, and MUST NOT echo the token or any secret.
- **Authz gating (committed):** none beyond operator DB/CLI access — same trust as the migrate CLI and `admin b1 grant` (TKT-082 posture): if you can run `admin` against the DB and reach Transit you are already trusted. No active-`b1_admin` check, no `--granted-by`. Rationale: the CLI is an operator tool, not a product surface; adding a b1_admin check would make first-founder bootstrap impossible on an empty `b1_admins` table (the exact chicken-and-egg TKT-082's single-root policy already solves for grants).
- **DB access (committed):** read-only. `--email` → blind-index lookup (reuse `b1QUserByLookup`); `--user-id` → existence probe `SELECT id::text FROM public.users WHERE id = $1`. No writes, no migration.
- **Single-use warning (committed):** the command's `Long` help and the line printed to stderr before the token state: "Bootstrap credentials are single-use: one tenant binding, revoked at SeedOrgAdmin seed. Mint only for the named founder; treat stdout as a secret."

## Prerequisites

No live infra beyond the operator's existing DB DSN + OpenBao Transit (same as `admin b1 grant` + `bootMintTransitClient`). Tests run infra-free with a fake Transit signer seam (see Plan). If infra is unreachable during manual iteration, use the sanctioned scratch venue (`pgtest`, port 15432) and never the durable cluster (5432); Transit iterations point at the dev OpenBao, never production.

## Plan

1. **authz layer:** add `Transit` to `BootstrapConfig`; implement the RS256/Transit signing branch in `MintBootstrapCredential` reusing `mintTransitKeyForKid`/`mintTransitSignPath` and the `mintClaimsTransit` wire contract; HS256 only when `Transit == nil` (dev). Add the local public-key verification path in `ValidateBootstrapCredential` via the TKT-289b seam (SPKI PEM from `core:pubkey-bootstrap` / `VerificationKeyFunc`).
2. **Server wiring:** thread the `bootMintTransitClient` client into the bootstrap config in `server.go`; when armed, the bootstrap config carries NO symmetric secret (mirror `mintSecret = nil`, `server.go:665-677`).
3. **CLI:** implement `mint_bootstrap.go` — cobra command, flag validation, Transit client build + key ensure, single `MintBootstrapCredential` call, one-line stdout output, production fail-closed gate.
4. **Tests:** `bootstrap_transit_test.go` (authz, fake Transit signer seam — no live OpenBao) + `mint_bootstrap_test.go` (cmd/admin, fake DB seam): happy path both flag forms, asymmetric proof (AC10), both/neither flag, TTL bounds, Transit-unavailable fail-closed, production HS256 refusal, token-never-logged, root help lists the subcommand. All infra-free, following `b1_test.go` and TKT-289a's fake-signer patterns.
5. Run scoped suite + static gates (see ACs), capture evidence for `## Verification`.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
|---|---|---|---|
| 2026-11-05 | Priority P2 | Operator bootstrap blocker for b1 admins/founders and auth-adjacent (mints a credential); below P0/P1 incident fixes, above routine features. | P1 (no outage/incident blocked), P3 (founder bootstrap is on the critical path to first tenant seed) |
| 2026-11-05 | Status `draft` (not `open`) | Draft-ticket pre-flight rule: draft tickets need promotion review (TKT-258, two read-only lanes, ACCEPT) before implementation dispatch. | `open` would skip the pre-flight loop the house rules require. |
| 2026-11-05 | Tags: backend, security (2 of max 3) | Go CLI caller in `cmd/admin` (backend) minting an auth credential (security). | Adding a third tag (e.g. `authz`) — taxonomy prefers the two canonical area tags; max 3 not exhausted. |
| 2026-11-05 | Responsible agent: backend-lead; roster complete with (pending) downstream roles, no Supervisor | backend-lead owns close + next-action pointer; Supervisor must not appear in the lifecycle roster per AGENTS.md. | Naming backend-dev as responsible — dev is the implementer, not the accountable lead. |
| 2026-11-05 | Command placement: `admin b1 mint-bootstrap` under the existing `b1` group | The user asked for "cli subcmd in admin that mints bootstrap creds for b1 admin/founders"; the `b1` group is the operator B1 surface (TKT-082). Keeps one operator trust surface. | New top-level `bootstrap` group — splits the B1 operator surface and hides the command from `admin b1 --help` where operators look. |
| 2026-11-05 | Flags: exactly one of `--email`/`--user-id`, plus bounded `--ttl` (0 < ttl ≤ 24h, default 30m) | Mirrors `b1 grant`'s `--email`/`--user-id` idiom; the upper bound stops an operator minting a day-long session by typo. 30m default matches `BootstrapSessionTTL`/ADR-017 spike-interim. | `--ttl` unbounded — a typo'd `8760h` dev value would silently produce a year-long credential. `--sub` only — forces the operator to look up the UUID by hand, defeating the email idiom. |
| 2026-11-05 | No DB write; one optional read-only existence check | Mint is shape-only (TKT-080); a write would fork semantics. The existence check prevents minting for a typo'd id while keeping the mint primitive untouched. | No check at all — minting for a non-existent uuid wastes a `jti` and confuses the founder. Full user upsert like `b1 grant` — duplicates TKT-082 sealing and creates users this ticket does not own. |
| 2026-11-05 | Output: one stdout line `token=… jti=… sub=… exp=…`, never logged/file-written | The token is a bearer secret; stdout-once is the only channel the operator controls. Structured line keeps `jti`/`exp` visible for the operator without a second command. | File output (`--out`) — a file on disk is a persisted secret and violates "never commit/store secrets". JSON — parseable but encourages scripting that captures/logs it; one line is enough. |
| 2026-11-05 | Authz gating: operator DB access implies trust; no active-b1_admin check | Same posture as migrate CLI and `admin b1 grant` (TKT-082): possession of `admin` + DB access is the authorization. An active-admin check would block first-founder bootstrap on an empty table. | Requiring `--granted-by`-style active admin — chicken-and-egg on an empty `b1_admins`; the grant tool already gates who becomes b1. |
| 2026-11-05 | ~~Secret: `CSPRNG_BOOTSTRAP_SECRET` → `CSPRNG_JWT_SECRET` fallback, empty = fail-closed, no dev default~~ — SUPERSEDED same day by the asymmetric-mint row below | Cut-time HS256 secret decision; mooted by the 2026-11-05 steering amendment (ADR-037: no HS256 residual for any Core-minted token). Kept here append-only so the supersession is auditable, not rewritten. | Copying the server.go dev default — fail-open with a known secret (rejected at cut time, remains rejected). |
| 2026-11-05 | **Asymmetric mint (steering amendment):** `MintBootstrapCredential` signs RS256 via `transit/sign/core-jwt-bootstrap` when `BootstrapConfig.Transit` is armed; no symmetric secret on the armed path; fail-closed when Transit is unavailable | Binding user steering 2026-11-05 + ADR-037 line 40 ("no HS256 residual for any Core-minted token") + TKT-289a Audit naming "bootstrap mint HS256" as the retained open gap. The bootstrap kid already maps to a declared Transit key (`mintTransitKeyForKid` → `openbao.MintBootstrapSigningKeyName`, distinct keypair per ADR-037 blast-radius isolation), and `bootMintTransitClient` already ensures + caches its public key (`core:pubkey-bootstrap`) — the mint half is the only missing piece. A CLI minting HS256 would violate the steering and re-open the TKT-106z F21 residual for the one credential an operator hands to founders. | HS256 via `CSPRNG_BOOTSTRAP_SECRET` (cut-time decision, superseded above) — leaves a mint-capable symmetric secret in env/config, exactly the residual ADR-037 closes. New keypair/mount — duplicates the already-declared `core-jwt-bootstrap`; ADR-037's "each credential type gets its own asymmetric keypair" is already satisfied. HS256 fallback when Transit is down — a silent downgrade is forbidden by `mintClaimsTransit`'s contract (TKT-289a). |
| 2026-11-05 | HS256 retained ONLY as legacy verify fallback (30m window), never as a mint path; `kid`+`aud`+`purpose` separation retained | In-flight HS256 tokens minted before this ticket must keep verifying until they expire (30m TTL bounds the window to zero operator action); ADR-037 forbids HS256 minting for any Core-minted token, so the fallback is verify-only and self-closing. `ValidateBootstrapCredential` already accepts `RS256` in `WithValidMethods` (`bootstrap.go:320`), so RS256 verification lands on the existing seam; `kid`/`aud`/`purpose` stay dedicated (`bootstrap-phase1-hs256` / `csprng-bootstrap` / `tenant-bootstrap`) so the credentials remain unconfusable per ADR-037 lines 33–38. | Dropping HS256 verify immediately — breaks founders mid-bootstrap with no benefit (the window is ≤30m). Keeping HS256 mint in dev only — already the gate (`CSPRNG_MINT_TRANSIT` off = dev HS256, on = no secret held); production refuses the fallback at boot and now at the CLI too. |
| 2026-11-05 | CLI production gate: refuses to mint when `CSPRNG_MINT_TRANSIT` is not `1` in production | Mirrors `bootMintTransitClient` (production refuses to boot on the HS256 fallback, `server.go:488-510`). Without it the operator could bypass the server gate by running the CLI with the env secret — the one path that still holds HS256 material. | CLI HS256 in production with a warning — a warning is not a gate; the server already treats this as boot-refusing. |

## Acceptance criteria

- [ ] AC1: `admin b1 mint-bootstrap --user-id <uuid>` mints an RS256 token that validates: pass bar `go test ./apps/core/cmd/admin -run TestMintBootstrapUserID -count=1` → exit 0; test asserts non-empty token + `jti`, header `alg == "RS256"`, and that the token passes `authz.ValidateBootstrapCredential` with the public-key verifier.
- [ ] AC2: `--email` resolves via the blind index: pass bar `go test ./apps/core/cmd/admin -run TestMintBootstrapEmail -count=1` → exit 0 against the fake DB seam (infra-free).
- [ ] AC3: both/neither of `--email`/`--user-id` fails closed: pass bar `go test ./apps/core/cmd/admin -run TestMintBootstrapFlagValidation -count=1` → exit 0; each case asserts non-nil error and empty stdout.
- [ ] AC4: `--ttl` bounds enforced: pass bar `go test ./apps/core/cmd/admin -run TestMintBootstrapTTLBounds -count=1` → exit 0; `0`, negative, and `>24h` all error; `30m` default minted `exp-iat == 1800` seconds.
- [ ] AC5: Transit unavailable fails closed: pass bar `go test ./apps/core/cmd/admin -run TestMintBootstrapTransitUnavailable -count=1` → exit 0; fake Transit signer returning an error → non-nil error wrapping `ErrBootstrapUnavailable`, no token printed, no HS256 fallback attempted (assert no HS256-signed token in output).
- [ ] AC6: token never logged or file-written: pass bar `grep -rn "log\.\|os.WriteFile\|os.Create" apps/core/cmd/admin/mint_bootstrap.go` → no matches for token-carrying calls (empty result, exit 1 from grep), plus `go test ./apps/core/cmd/admin -run TestMintBootstrapNeverLogged -count=1` → exit 0 asserting stderr contains no token.
- [ ] AC7: static gate clean: pass bar `go vet ./apps/core/cmd/admin/... ./apps/core/internal/authz/...` → exit 0, no findings; `gofmt -l apps/core/cmd/admin/ apps/core/internal/authz/` → empty output.
- [ ] AC8: root help lists the subcommand: pass bar `go run ./apps/core/cmd/admin b1 --help` (or the built binary) → exit 0 and output contains `mint-bootstrap`.
- [ ] AC9: no DB writes and no migration: pass bar `grep -rn "INSERT\|UPDATE\|DELETE" apps/core/cmd/admin/mint_bootstrap.go` → empty (exit 1); `git diff --stat` shows no `apps/core/migrations/` or `apps/core/internal/models/` paths.
- [ ] AC10 (asymmetric proof): the minted token verifies with the public key and is NOT HS256-verifiable with any symmetric secret extractable from the binary/config: pass bar `go test ./apps/core/internal/authz -run TestMintBootstrapAsymmetric -count=1` → exit 0; the test (fake Transit signer seam, infra-free) asserts (a) header `alg == "RS256"` and `kid == "bootstrap-phase1-hs256"`, (b) `ValidateBootstrapCredential` with the RS256 public key accepts it (exit 0, `Subject`/`JTI` match), and (c) `jwt.ParseWithClaims` with HMAC key funcs built from every secret the test can extract — the `CSPRNG_BOOTSTRAP_SECRET` / `CSPRNG_JWT_SECRET` values from the test env (including the server.go dev-default literal `csprng-dev-secret-do-not-use-in-prod`) — REJECTS it (non-nil error each), proving no symmetric secret in config can forge or verify-mint it.
- [ ] AC11 (production HS256 refusal): pass bar `go test ./apps/core/cmd/admin -run TestMintBootstrapProductionRefusal -count=1` → exit 0; with `ENV=production` and `CSPRNG_MINT_TRANSIT` unset, the command errors naming `CSPRNG_MINT_TRANSIT` and prints no token.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
go test ./apps/core/cmd/admin -run TestMintBootstrap -count=1        → exit 0 + named tests pass
go test ./apps/core/internal/authz -run TestMintBootstrapAsymmetric -count=1  → exit 0
go vet ./apps/core/cmd/admin/... ./apps/core/internal/authz/...      → exit 0, no findings
gofmt -l apps/core/cmd/admin/ apps/core/internal/authz/              → empty
node scripts/gate-doc-integrity.mjs                                   → exit 0, REGRESSION 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
|---|---|---|---|
| — | — | — | Pending implementation; QA gate, code review, doc-integrity gate, and close verdict to be recorded here in gate order (test → static → code review → doc integrity → close). |

## Risks / open questions

- **Token exfiltration via stdout/log:** the token is a bearer credential; stdout capture, shell history, and CI logs can all leak it. Mitigations committed: one stdout line only, no log/file path, errors never echo token/secret (AC6). Residual: operator terminal scrollback — noted in the command's `Long` help.
- **Founder vs b1-admin audience distinction:** the credential's `aud` is `csprng-bootstrap` (tenant-bootstrap purpose), not a b1-admin grant — minting does NOT make the subject a b1 admin. Runbook must state: grant (`admin b1 grant`) and mint (`admin b1 mint-bootstrap`) are separate steps, in that order, for founders who need both.
- **jti registry not persisted:** CLI-minted tokens validate by signature + profile alone until first bind (`BootstrapRegistry` binds at `POST /v1/tenants`, TKT-080). A CLI-minted token replayed within its TTL before bind is accepted by the registry's nil-binding path — the 30m default TTL and single-use warning bound this; noted here so a reviewer does not mistake it for a CLI bug.
- **Legacy HS256 verify window:** tokens minted HS256 before this ticket verify until they expire (≤30m). After that window no HS256 bootstrap token can exist (mint is asymmetric-only when armed). If a deployment never sets `CSPRNG_MINT_TRANSIT=1`, dev HS256 minting continues — by design, and production refuses at boot and at the CLI (AC11).
- **TKT-289b dependency:** the RS256 verifier seam (SPKI read from `core:pubkey-bootstrap`) is TKT-289b's; if 289b lands after this ticket, verify-side AC10's public-key half runs against the seam 289b defines — order the landing 289b-first or stack them. The mint half (Transit sign) has no such dependency: `core-jwt-bootstrap` is already declared, ensured, and cached by TKT-289a.
- **Secret drift:** if server and CLI are pointed at different Transit mounts/tokens, CLI-minted tokens fail `ValidateBootstrapCredential` signature check. Same-env requirement is documented in the command help.

## Files touched (TKT-309)

<!-- Canonical record of scope: every file this ticket modifies or creates, with commit SHAs. Append-only; supersede with a new dated row if scope changes. -->

| File | Change | Commit |
|---|---|---|
| `apps/core/cmd/admin/mint_bootstrap.go` | New: `admin b1 mint-bootstrap` cobra subcommand (planned) | — (pending) |
| `apps/core/cmd/admin/mint_bootstrap_test.go` | New: infra-free tests via fake DB + fake Transit signer seams (planned) | — (pending) |
| `apps/core/cmd/admin/b1.go` | Wiring only: register `mint-bootstrap` under `newB1Cmd()` (planned) | — (pending) |
| `apps/core/internal/authz/bootstrap.go` | Modify: `BootstrapConfig.Transit` field + RS256/Transit signing branch + local public-key verification (planned) | — (pending) |
| `apps/core/internal/authz/bootstrap_transit_test.go` | New: AC10 asymmetric proof, Transit-unavailable fail-closed (planned) | — (pending) |
| `apps/core/internal/server/server.go` | Modify: thread armed Transit client into the bootstrap config; nil the symmetric secret when armed (planned) | — (pending) |
| `docs/tickets/TKT-309-admin-bootstrap-mint-cli.md` | This ticket (cut 2026-11-05) | — (cut commit) |
