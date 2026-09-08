# ADR-015: Hexagonal dependency rule for Go core (membership context)

- **Status:** proposed
- **Tags:** backend, docs
- **Date:** 2026-09-08
- **Author:** architect (TKT-053 ADR slice)
- **Related Tickets:** TKT-053 (this ADR), TKT-028 (scoped-YES premise), TKT-052 (RBAC/RLS, membership contract source), TKT-049 (first port consumer), TKT-048 (provision-slug, Seam 3 reuse)

## Context

TKT-028 (done, 2026-09-06) decided scoped-YES: hexagonal for Go `apps/core`
only, rule-now/shape-lazily — but its premise (14 files, zero domain) has
expired. Re-ask 2026-09-08 counts ~49 files with the first aggregates landed:

- `MembershipRepository` (7 methods) at
  `apps/core/internal/authz/membership.go:204`;
- `SearchPathSetter` at `apps/core/internal/db/setter.go:42`;
- `BunMembershipRepository` (`authz/bun_repo.go`), `TenantContext`
  (`authz/context.go`), the role/permission matrix (`authz/matrix.go`),
  the JWT claims layer (`authz/claims.go`), and the resilience package
  (`internal/resilience/`).

Two erosion signals force pinning the rule now rather than later:

1. `authz/doc.go:36-38` claims the package "does NOT depend on database/sql,
   Bun, pgx, or any transport-layer code" — stale, because `bun_repo.go`
   (same package) imports `github.com/uptrace/bun`. A checklist-only boundary
   already rotted once.
2. `server.Run` is a ~180-line god-function with probes and wiring inline;
   Seam 1 extracts a `HealthChecker` port + `Run(ctx,cfg,deps)` injection.

This ADR is Go-core-only and narrow: it pins the dependency rule for the
membership/RBAC context, names the four ports, places adapters, cites ADR-014
normatively for resilience/probes (no relitigation), and records the
`google/uuid` and `claims.go` placements plus the fitness-check mechanism.
No big-bang `internal/domain|ports|adapters` tree; no behavior change beyond
the TKT-053 seams.

## Decision

### D1 — What counts as domain (membership context)

The domain is the pure membership/RBAC contract, files as they stand today:

- `authz/matrix.go` — `Role`/`Action`/`Permission` (the §2.1+§2.2 allow-list;
  deny-by-default);
- `authz/context.go` — `TenantContext`, `WithTenantContext`,
  `TenantContextFrom`, `RequireRole` (role precondition, not the matrix);
- `authz/membership.go` contract surface — `User`, `TenantMembership`,
  `RoleAssignment`, `B1Admin`, `Invitation`, typed errors
  (`ErrMembershipNotFound`, …), `EffectiveRolesForTenant`, and the
  `MembershipRepository` interface declaration (the port itself, see D2).
  Test fakes living in the same file (`InMemoryMembershipRepository`,
  `RecordingMembershipRepository`) are domain-side fixtures, not adapters.

**Import allowlist for domain files: Go stdlib + `github.com/google/uuid`
only.**

Why `uuid` is admitted (the TKT-053 `verify` item, resolved YES with a
license gate): IDs are UUIDs at every layer — Postgres `type:uuid` columns
and `gen_random_uuid()` defaults (migration `000003_rbac_membership.up.sql`),
`uuid.UUID` struct fields on both domain types and Bun DTOs, and the JWT
`sub` that maps to a user id. Stringly-typed IDs would push parse/validate
into every adapter, lose compile-time FK-shape alignment between domain
types and the migration, and duplicate the `uuid.Nil` sentinel logic.
`google/uuid` is a pure value type (no I/O, no network, no global state),
already imported by the domain files, and already in `go.mod` (v1.6.0,
currently indirect — run `go mod tidy` to promote to direct, per the
backoff/v5 precedent in ADR-014). `verify`: record the license row in
`docs/architecture/license-policy.md` before acceptance (license-first rule;
no new SDK enters the domain without a row).

Domain files MUST NOT import: `fiber`, `grpc`, `pgx`/`pgdriver`, `bun`,
`nats`, Temporal SDK, OpenBao/Valkey clients, `golang-jwt/jwt`, `resilience`
(see D4/D5 for why the last two are excluded — resilience is a driven-side
wrapper, JWT mechanics are a driving-adapter concern).

### D2 — Ports are domain-owned interfaces

A port is a Go interface declared where the domain/consumer owns it and
implemented outside it. Four ports, no more in this ADR's scope:

| Port                   | Declaration site                                           | Methods / shape                                                                                                               | Consumers                                                          |
| ---------------------- | ---------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------ |
| `MembershipRepository` | `authz/membership.go:204` (domain-owned)                   | 7 methods: `GetMemberships`, `GetMembership`, `AssignRole`, `RevokeRole`, `IsB1Admin`, `CreateInvitation`, `AcceptInvitation` | server handlers/middleware, TKT-049 invite flow                    |
| `SearchPathSetter`     | `db/setter.go:42` (contract owned by tenant-scoping logic) | `WithSearchPath(ctx, schema, fn)` — tx-scoped `SET LOCAL search_path`, first-statement rule (§3.6 PgBouncer-safe)             | every tenant-scoped handler                                        |
| `HealthChecker`        | Seam 1 slice (server package)                              | one probe per dependency; returns typed result, no breaker inside (D4)                                                        | `Run(ctx,cfg,deps)` injection; healthy-path test without network   |
| `Provisioner`          | Seam 3 slice (provision service)                           | idempotent per-slug provision (Temporal namespace, Postgres schema, OpenBao path, Valkey prefix, tenants-table update)        | TKT-049 calls the service, not the CLI binary; CLI delegates to it |

Ownership semantics: the interface lives with the contract, never with the
implementation. `BunMembershipRepository` conforms via `var _
MembershipRepository = (*BunMembershipRepository)(nil)` — signature drift
fails the build at the adapter, not at runtime in the first handler. Port
surface is frozen at 7 methods for `MembershipRepository` through Seam 2;
any addition needs a ticket + ADR amendment (expand/contract, not silent
widening).

### D3 — Adapters live outside the domain and import SDKs freely

Everything that touches I/O, wire formats, or vendor SDKs is an adapter and
MUST NOT live in a domain file:

- **Driven adapters:** `BunMembershipRepository` (`uptrace/bun` + raw SQL
  fragments diffed against the migration), `models/` Bun DTOs (`User`,
  `Membership`, … with `bun:` tags) plus the domain↔DTO mapping at the
  boundary (Seam 2), `TxScopedSearchPathSetter` (`database/sql`),
  NATS/Valkey/OpenBao clients, provision-slug infra steps (pgx, fasthttp,
  cobra).
- **Driving adapters:** HTTP/gRPC handlers + middleware (Fiber, gRPC),
  Temporal workflows/activities (per TKT-028: domain never imports the
  Temporal SDK; saga envelopes stay opaque at the adapter boundary),
  the JWT parse/mint mechanics (see D5), CLI entrypoints
  (`cmd/core`, `cmd/admin`, `cmd/migrate`, `cmd/provision-slug`).

Adapters are thin translators: validate-at-entry, map DTO↔domain, delegate.
No business rule (role semantics, B1 escape hatch, re-grant-clears-revocation,
invitation lifecycle) may live in an adapter — those belong to D1 files and
are covered by domain unit tests that run without live infra.

Out of scope for this ADR (hexagon-lite elsewhere, per TKT-028): gateway,
signal, ai, ops restructuring.

### D4 — Resilience stays dep-free; probes stay unwrapped (normative cite)

Normatively citing ADR-014 (accepted premise, NOT relitigated here):

- `internal/resilience/` imports stdlib + `sony/gobreaker/v2` +
  `cenkalti/backoff/v5` only (both MIT, cleared license-policy rows 99/100).
  It MUST NOT import `bun`/`pgx` (already true per its `doc.go`) and MUST NOT
  grow domain imports — it is a driven-side wrapper consumed by adapters
  (`BunMembershipRepository` data-path wraps) and provision-slug clients,
  not a domain dependency.
- Readiness/liveness probes (`checkPostgres`/`checkNATS`/`checkOpenBao`/
  `checkValkey` in `server/handlers.go`, and their `HealthChecker` successors
  in Seam 1) remain raw "is it up right now" checks. Breakers belong on the
  data path ("over time"), never in probes — wrapping probes would couple the
  health contract to breaker state and confuse load-balancer rotation.
- Fix-then-spread gate (from TKT-053 scope): Seam 2d/3 spread of
  `resilience.Do` (real breakers, `Permanent` for not-found) rides AFTER the
  resilience-hardening follow-up fixes the open criticals (busy-loop backoff,
  inverted composition). This ADR pins the placement rule; the bug fixes are
  owned elsewhere and are explicitly out of scope.

### D5 — `claims.go` JWT placement: split shape-from-mechanics

`authz/claims.go` currently imports `github.com/golang-jwt/jwt/v5`
(`jwtClaims` mirror, `ParseWithClaims`, `classifyJWTError`, `MintClaims`).
That import violates the D1 allowlist, but the file also owns domain-grade
contract: the `Claims` wire shape (`sub`, `tenant_id`, `roles`, `aud`, `iss`,
`exp`/`iat`, `kid`), the Phase 1 invariants (stable opaque `sub`, B1-only
empty-`tenant_id` rule per rbac-rls.md §2.3), and the matrix coupling
(`ParseRole` on `roles[]`, deny-by-default typed errors).

Decision — **split, grandfathered**:

- Domain keeps: `Claims` struct (plain fields, no jwt import),
  `ValidateConfig` semantics, typed errors (`ErrInvalidClaims` + sub-errors),
  and the semantic checks (shape, iss/aud/exp, roles∈matrix, tenant_id rule).
- Driving adapter owns (Seam 2 follow-up, not this slice): the `jwtClaims`
  mirror, `ParseWithClaims` wiring, `classifyJWTError`, and `MintClaims`
  — i.e. everything that names `jwt.*`. Natural home is the server auth
  middleware layer that already consumes `ValidateClaims`.
- Interim: the existing import is grandfathered in place with a removal date
  of the Seam 2 landing (TKT-053 tracks it). No behavior change, no move in
  this slice — hexagon-lite discipline (rule now, shape lazily, per TKT-028).
  The fitness check (D6) exempts `claims.go` until the split lands, and the
  exemption is recorded here so it reads as a dated waiver, not drift.

Rejected: keeping JWT mechanics in the domain permanently (locks the domain
to `jwt/v5` evolution, weights every domain unit test with a crypto/parser
dependency, contradicts the TKT-028 Temporal-SDK analogy that vendor SDKs
stay in adapters).

### D6 — Fitness check: mechanical import-graph test first, checklist second

Checklist-only boundaries already failed once (`doc.go:36-38` went stale in
the same package that added `bun_repo.go`). Therefore:

- **Primary: a small Go test** asserting the D1 file set imports only stdlib
  - `github.com/google/uuid` (Seam 2 slice owns it; suggested shape: parse
    the domain files' imports via `go list -f '{{.Imports}}'` or `go/parser`
    and fail on any non-allowlisted path; `claims.go` waived until the D5
    split lands). Runs inside `go test ./...`, zero new tooling, no new license
    surface.
- **Secondary: review checklist** on every TKT-053 slice (port surface
  unchanged? mapping at boundary? no business rule in adapter? probes raw?).
  The checklist catches what the graph cannot (semantic placement); the test
  catches what reviewers miss (import drift).

Rejected: heavyweight enforcement (custom analyzer, arch-lint, dependency-cruiser
equivalents) — overkill at ~49 files; re-evaluate when the second aggregate
(booking/saga/outbox) lands. Rejected equally: test-only with no checklist —
the graph cannot judge whether `EffectiveRolesForTenant`-grade logic leaked
into an adapter.

## Consequences

Positive:

- Domain unit tests (`authz`, matrix, context, membership contract) run with
  no live infra and no vendor SDKs — only stdlib + uuid.
- Adapter swaps (pgx-native setter, vector-DB, CDC choice) touch one package,
  not call sites — ports are the seam.
- Probes keep load-balancer-safe semantics; resilience composes on the data
  path only (ADR-014 preserved).
- TKT-049 can consume `MembershipRepository` + `Provisioner` without
  importing Bun, JWT mechanics, or the CLI binary.

Negative / costs:

- Mapping tax at the Bun↔domain boundary (Seam 2) — accepted; the migration
  diff keeps it auditable.
- `claims.go` split is deferred complexity with a dated waiver — accepted;
  the waiver expires at Seam 2, not open-ended.
- `uuid` needs a license-policy row before ADR acceptance — accepted;
  license-first is house rules.

## Alternatives rejected (and why)

| Alternative                                      | Why rejected                                                                                                                                                        |
| ------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Full `internal/domain\|ports\|adapters` tree now | Over-engineering at one-aggregate stage; TKT-028 rule-now/shape-lazily already decided this, and the premise (zero→one aggregate) does not yet justify the move tax |
| Pure-stdlib domain (string IDs, no uuid)         | Loses FK-shape alignment with `type:uuid` migrations, pushes parsing into every adapter, duplicates sentinel logic; uuid is a dependency-free value type            |
| JWT mechanics stay in domain permanently         | Vendor-SDK lock-in in the unit-test core; contradicts TKT-028 adapter placement for Temporal; weights domain tests                                                  |
| Resilience imported by domain / wrapped probes   | Relitigates ADR-014; couples health contract to breaker state; rejected normatively (see D4)                                                                        |
| Checklist-only fitness check                     | Proven failure mode: `doc.go:36-38` rotted in the same package; mechanical test is cheap and runs in CI                                                             |
| Heavyweight architecture linters now             | Ceremony without a second aggregate to protect; revisit at booking/saga/outbox extraction                                                                           |

## Migration (no big-bang)

1. Seam 1 (S): `HealthChecker` port + `Run(ctx,cfg,deps)`; probe-shape fixes
   at the move site; probes stay raw per D4.
2. Seam 2 (M): domain/DTO split + boundary mapping; 7-method port frozen;
   `claims.go` split (D5 waiver expires); import-graph test lands (D6);
   `resilience.Do` spread only after hardening fixes (D4 gate).
3. Seam 3 (M): `Provisioner` interface; CLI delegates; TKT-049 consumes the
   service.
4. Fix `authz/doc.go:36-38` boundary claim as part of Seam 2 (it becomes true
   again once `bun_repo.go` moves out of the domain file set — or reword to
   name the D1 file set explicitly).

## Related

- ADR-014 (normative: data-path-only resilience, unwrapped probes) —
  cited, not relitigated.
- TKT-028 (scoped-YES, rule-now/shape-lazily; Temporal-as-driving-adapter;
  outbox + `search_path` in driven adapters) — premise, refined by D1–D3.
- TKT-053 (this ADR's ticket; S+M+M+ADR slices; fix-then-spread gate).
- TKT-052 (membership contract source; two-source B1 rule; global-vs-
  tenant-scoped table distinction), TKT-049 (first consumer), TKT-048
  (provision-slug reuse).
