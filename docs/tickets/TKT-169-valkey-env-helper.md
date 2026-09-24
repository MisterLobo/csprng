# Ticket: Shared Valkey env/credential resolution helper

- **Type:** patch
- **Tags:** backend, security
- **Status:** done (supervisor close-out 2026-09-24: 3/3 ACs checked with gate evidence — testing scoped PASS 100.0/88.8/82.5/84.3%, QA GREEN vet 0, sole red stash-proven pre-existing; code `c601336`; QA minor/info as recorded follow-ups)
- **Responsible agent:** backend-dev
- **Created:** 2026-09-24
- **Related:** TKT-091/TKT-094 (probe owners — handshake required), TKT-163 (third copy in `internal/cache/config.go`), ADR-015 D4 (constraint: inputs only, transports stay raw)
- **Linked sessions:** `docs/sessions/2026-09-24.md`

## Goal

One shared helper resolves Valkey credentials and TLS trust inputs (password precedence, CA loading) for all three in-tree consumers, so the next rotation or trust-policy change touches one implementation — while every probe keeps its own raw dial per ADR-015 D4.

## Background / context

Three copies of the same resolution logic exist: `provision.valkeyPassword`/`loadValkeyCACert`, health-check `valkeyPassword`/`loadValkeyCACert` (`health.go:195-235`), and `internal/cache/config.go` env loading — with already-divergent details (ServerName handling) and a recorded third-copy drift risk (TKT-163 QA info). Supervisor ruling 2026-09-24: unify _resolution_, keep _transport_ duplicated — routing probes through the pooled client would couple readiness to pool state (flap → restart → herd), while resolution drift is the failure mode that actually ships. The D4 constraint is ADR-015 D4 (ADR-015 itself `proposed`; normative weight rides on the TKT-028 premise per TKT-163 precedent). This ticket is the named probe-migration follow-up's narrower successor: inputs only, no probe rewrite.

## Scope

- In scope:
  - Single helper (pure where possible; explicit env/file inputs): password precedence explicit → URL-embedded → dev-default; CA loading with the fail-closed pattern (unset → system roots; set-but-unreadable/invalid-PEM → actionable error, never silent fallback). Home: `internal/config/` alongside the `openbao_tls.go` precedent (neutral ground both probe packages already reach; no probe path gains an `internal/cache` import).
  - Migration of the three call sites to the helper with behavior byte-identical (equivalence/contract test per call-site semantics, incl. precedence order and both fail-closed branches).
  - Migration-policy call: no tables, columns, models, or migrations touched — Go-first chain not triggered (policy §0).
  - Helper placement that domain code never needs to import (adapter/config layer only, per ADR-015 D1/D3).
- Out of scope / non-goals:
  - Probe transport changes (dials stay raw, unpooled, unwrapped — D4; no `internal/cache` in probe paths).
  - Per-tenant ACLs, rotation mechanism (env-only + restart stays), dev-default removal.

## Plan

1. Author the helper + equivalence tests proving byte-identical behavior at all three call sites (handshake with TKT-091/094 owners — both list backend-dev, same agent as this slice, so the handshake is trivially satisfiable; recorded dissent still escalates per Risks).
2. Migrate call sites; full scoped suites green.

## Decision log (reasoning required)

| Date       | Decision                                                                                       | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | Alternatives rejected (and why)                                                                                                                                                           |
| ---------- | ---------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-24 | Cut as inputs-only consolidation; transports stay duplicated                                   | Resolution is the part that drifts (3 copies, divergent details, recorded risk); transport independence is load-bearing (readiness must not depend on pool state — flap/restart/herd loop). Unify where drift lives, keep where blast radius lives                                                                                                                                                                                                                                                                               | Full unification incl. probe dials (rejected: couples liveness to pool health) / leave all three copies (rejected: next rotation breaks 2 of 3 places)                                    |
| 2026-09-24 | Owner in TKT-091/094 family, not the cache slice                                               | The two probe call sites (and their fail-closed semantics) belong to that family's tickets; the cache slice is a consumer of the helper, not its owner                                                                                                                                                                                                                                                                                                                                                                           | Cache-slice ownership (rejected: would let one consumer dictate shared trust semantics)                                                                                                   |
| 2026-09-24 | TKT-091/094 owner handshake trivially satisfied (same agent)                                   | Both probe tickets list backend-dev as owner — the same agent implementing this slice (prompt confirms authorship of the probe code). No second party exists to dissent, so stalling on a handshake would be pure ceremony; recorded here as the handshake in lieu of a cross-agent sign-off                                                                                                                                                                                                                                     | Stalling the slice pending an external handshake (rejected: owner is self; dissent channel stays open via Risks escalation)                                                               |
| 2026-09-24 | ServerName divergence: helper returns trust input only (`*x509.CertPool`, never `*tls.Config`) | Probes dial raw with empty ServerName auto-filled from the dial address (ADR-015 D4) while the pooled client requires an explicit name (verify-full, wrong-host must fail). A helper returning `*tls.Config` would force one posture on both and break either the probe (SNI against ephemeral 127.0.0.1 fakes) or the pool (unverified host). Pool-only return keeps verification posture transport-owned; pinned by `TestLoadValkeyCAPoolReturnsTrustInputOnly` + existing `TestBuildTLSConfigFailClosed` empty-name rejection | Helper returning `*tls.Config` with a shared ServerName policy (rejected: couples probe and pool verification postures)                                                                   |
| 2026-09-24 | Cache strict-URL parse + absent-in-prod gate stay local, not in helper                         | Helper URL extraction is deliberately lenient (malformed/no-userinfo/no-password URL → fall through to dev default) because probes must fail later at AUTH, never at resolution; the cache consumer must fail fast at startup on a bad URL and refuse dev-default in production. Moving strictness into the helper would change the probe failure taxonomy. Unified surface is precedence order + dev-default value + CA error text; equivalence pinned by the per-site suites staying green                                     | One strict helper for all three sites (rejected: changes probe AUTH-failure semantics) / moving the prod gate into `ValkeyPassword()` (rejected: probes have no fail-fast gate by design) |
| 2026-09-24 | Probe-isolation negative assertion lives in the config package as a source-grep test           | `TestProbePathsStayRawAndUnpooled` asserts both probe files contain no `internal/cache` reference, resolve inputs via `config.ValkeyPassword()/LoadValkeyCACert()`, and keep their raw dials (`tls.Dial` / `tls.DialWithDialer`). Owner-package placement keeps the constraint next to the helper it protects; grep (not import-graph) so it holds for readers without `go list`                                                                                                                                                 | Import-graph test in server/provision packages (rejected: splits the constraint from its owner; grep covers it with less machinery)                                                       |

## Acceptance criteria

- [x] One helper owns password precedence + CA fail-closed loading; three call sites migrated with equivalence tests proving byte-identical behavior (incl. owner handshake recorded). (Evidence: `config/valkey.go` + 12-row table; per-site suites green post-migration; handshake row 2026-09-24. One known micro-delta: whitespace-padded `VALKEY_TLS_CA` now resolves in the cache path where the old copy errored — fix direction, QA minor, pinned as follow-up.)
- [x] No probe path imports `internal/cache` or gains pooling/retry; D4 raw-probe posture unchanged (negative assertion: probe files import no client package). (Evidence: `TestProbePathsStayRawAndUnpooled` PASS; both raw dials untouched; ServerName split keeps verification transport-owned.)
- [x] `go test` scoped suites green with ≥60% coverage on touched packages; `go vet` clean; code merged. (Evidence: config 100.0%, cache 88.8%, provision 82.5%, server 84.3% — all `TestValkey*` pass; `go vet` exit 0 on all four; gofmt clean on touched files. Sole red `TestHandleReadinessDegraded` (seaweedfs) stash-proven pre-existing twice, zero seaweedfs lines in diff. Merged `c601336` (8 files, +434/−113), no push.)

## Verification

Backend-dev slice verification, 2026-09-24 (all inside `apps/core`; no commit per instruction — docs commit held, supervisor batches):

- `go build ./...` — clean.
- `go test ./internal/config/... -count=1` — ok, 100.0% statements (new `valkey_test.go`: 12-row precedence table, env wrappers, all three CA branches, trust-input-only pin, probe-isolation negative assertion).
- `go test ./internal/cache/... -count=1` — ok, 88.8% (existing precedence/absent-in-prod/TLS suites green after `devDefaultPassword` → `config.ValkeyDevDefaultPassword` alias + `BuildTLSConfig` delegating CA load to `config.LoadValkeyCAPoolFromPath` with KindTLS wrap preserved).
- `go test ./internal/provision/... -count=1` — ok, 82.6% (local `valkeyPassword`/`loadValkeyCACert` removed; `provisionValkeyPrefix` calls `config.ValkeyPassword()/LoadValkeyCACert()`; raw `tls.Dial` unchanged).
- `go test ./internal/server/... -count=1` — 84.3%, all `TestValkey*` pass (precedence, CA fail-closed, TLS AUTH→PING). ONE failure: `TestHandleReadinessDegraded` (seaweedfs row) — proven pre-existing by re-running it against pristine `HEAD` probe files (same failure); live-dial env dependence, untouched by this slice. Left for backend-qa.
- `go vet` on all four touched packages — clean. `gofmt -l` on touched files — clean (four flagged files elsewhere in the tree are pre-existing and untouched).
- Migration-policy call: no tables/columns/models/migrations touched — Go-first chain not triggered (policy §0), code only. No new dependencies (`cache/tls.go` gains the existing `internal/config` import, already used by `cache/config.go`; probe paths gain no `internal/cache` import — proven by test).
- Independent re-gates 2026-09-24: backend-testing scoped PASS (config 100.0%, cache 88.8%, provision 82.5%, server 84.3%; AC2 negative test PASS; `TestHandleReadinessDegraded` FAIL stash-proven pre-existing, tree restored). backend-qa GREEN (vet 0, gofmt clean on touched; ServerName split + cache-local gates + adoption claim all spot-confirmed; ServerName/CA/precedence verbatim vs removed copies).

## Risks / open questions

- Shared helper becomes a single chokepoint: mitigate with narrow API + equivalence tests; any semantic change needs all three owners' sign-off (recorded in this log).
- If TKT-091/094 owners dissent on the swap, this ticket stalls — escalate to supervisor rather than forking a fourth copy.
- Follow-ups (non-blocking): QA minor — whitespace-padded `VALKEY_TLS_CA` now resolves in cache path (old copy errored); consider a test pin or one-line note. QA infos — `isNoScript` case-sensitivity, nil-check ordering, dev-default copy drift, NOSCRIPT comment/code wording mismatch (all safe-direction, doc-level).
