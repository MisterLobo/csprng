<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316s — Existing-tenant Transit backfill for `kek/market/v{n}` (the retro-Kerby key) (child of TKT-316)

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, database, security
- **Status:** draft
- **Responsible agent:** backend-dev (verb + venue tests); project-manager (index mirror); dispatch per the user's word
- **Agents (lifecycle):** backend-dev (impl + tests); backend-lead (seam/routes review); database-lead (migration pair review); security (audit review for the sweep machinery); devops-qa (final gate); project-manager (index mirror)
- **Created:** 2026-11-17
- **Created at HEAD:** `90fde5684d` (re-measured before commit-time of this cut at HEAD `0f4607b`+)  
- **Linked ADRs:** [ADR-041f](../adr/ADR-041f-tenant-authored-market-catalogue.md) — **accepted** (the mint lane's contract; this ticket exists so that contract runs against existing tenants at HEAD) · [ADR-026](../adr/ADR-026-recording-key-hierarchy.md) — TRK + per-purpose hierarchy for the market purpose; [ADR-041c](../adr/ADR-041c-tenant-mor-onboarding-artifacts.md) — custody discipline for the market lane's Transit operations.
- **Depends on:** TKT-316n (`open`) — the mint lane is that consumer; TKT-316r (`draft`) — once landed, 316r owns full wire-to-callsite custody surgery (does not weaken) · TKT-316q (`draft`) — the sibling wiring lane; both remain their own drafts.
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md)

> **Priority justification (P2).** Without this ticket, existing tenants already in production never get the `kek/market/v{n}` key (or its sibling per-purpose keys per `EnsurePerPurposeKeys`); the mint refuses at the unwrap seam for those slugs, irrecoverably for the minutes between mint-enablement and sweep-execution. Not P1 (no user-visible harm until mint runs); not P3 (blocks the 2026-11-17 family live proof).

## Goal

Retroactively write `<slug>-market` (and the equivalent of `-market` for any legacy predisposition merger spots if product calls for it) into every existing active tenant's Transit mount. Makes the market lane work at existing tenants' sites from the moment it flips on, not lazily at first mint.

## Scope

In scope — exactly these paths:

1. **`apps/core/internal/openbao/kid.go`** — add `PurposeMarket` to the `Purpose` closed enum and to `AllPurposes` (position after `PurposeBooking` per safer-append discipline). **No other files ride the kid.go change.** Integration compile-time assertion tests update for +1 purpose (only TKT-148z-sibling-count firing tests; assert exact integer, not less-than-all).
2. **Migration pair `000055_public_market_transit_verdicts.up.sql` + `.down.sql`** — one table: `public.market_transit_verdicts`:
   - `tenant_id UUID NOT NULL PRIMARY KEY` — at most one row per tenant (itest by constraint);
   - `status TEXT NOT NULL` — one of `provisioned` (existed at first probe), `backfilled` (verb created for it), `refused` (transient refusal or unreachable mount); closed check constraint `CHECK (status IN ('provisioned','backfilled','refused','leader-needed'))`;
   - `mount_slug TEXT NOT NULL` (denormalised; cheap to re-derive but saves a join under load);
   - `migration_time_act INTEGER NOT NULL` — the sub-command/plan version from this ticket that produced the verdict (i.e. `1` for this verb);
   - `checked_at TIMESTAMPTZ NOT NULL DEFAULT now()`;
   - `scope TEXT NOT NULL` constrained `CHECK (scope IN ('tenant_market'))`;
   - `Verdict_reason TEXT` — nullable text verbatim of any error class the verb refuser notes.
   - No status cell — status is verdict-perishable; no UPDATE, no DELETE (append + overwrite-by-down-migration means rewrite-into-shadow-row is the only flight; the down migration drops the table whole).
3. **`apps/core/internal/models/market_transit_verdicts_bun.go`** — Bun model of the same shape; one Upload+ register in `PublicModels()`. Migration pinned by `migrations/000055_*`.
4. **ERD refresh** — one entry at `docs/architecture/schema-erd.md` (additions only, no amendments of existing rows).
5. **`apps/core/cmd/admin/sweep_market_kek.go`** — new verb `market backfill transit-keys [--dry-run] [--slug=<slug>]` follow `backfill.go` sibling shape: verb delegates the sweep loop into `internal/backfill` (extend or sibling file `internal/backfill/market_transit.go`); never edits `internal/backfill/*.go` shared files; dry-run consultancy output reports counts without invoking OpenBao calls.
6. **The sweep primitive:** `EnsureMarketKEK(ctx, slug, client) (Provisioned bool, err error)` — twice-wrapped Transit call bound to slug namespace; total noop on already-present; on missing: `EnsurePerPurposeKeys(slug)` — leveraging the existing ergonomic without a second ensure-loop. Reports per tenant.
7. **`--slug=<slug>`** form allows targeting one tenant for verify/repair.
8. **`--dry-run`** means: walks every tenant; reports desired state (expected:`'provisioned' or'backfilled'` per slug), makes zero OpenBao writes; emits nonzero exit if any slug reports `'refused'` or unknown.
9. **Report shape:** one terminal line per tenant, mask-safe: `tenant=<slug> provision_status=<status>`. Summary line: `tenants_checked=N provisioned=N backfilled=N refused=N dry_run=<bool>`. Exit code `0` only when `refused == 0` (on live mode, non-dry-run); otherwise `1`.
10. **Venue test ** `apps/core/internal/openbao/market_transit_backfill_test.go`:** `cmd-admin` verb round-trips venue; drops schema `market_transit_verdicts` on fixture teardown; re-installs from migration; three branches (provisioned/cache-miss/skip/dry-run).
11. **`apps/core/internal/models/market_transit_verdicts_integration_test.go`** — venue round-trip on pgtest 15432: table created via migration; insert + select one row; UPDATE refused; confirm the migration down-name deploys in the same commit.

Out of scope — non-goals, and this list is non-exhaustive but load-bearing:
- **Unwrap plumpness for mints on those tenants** — that's TKT-316n's consume-time unwrap lane (already deployed; the backfill is whole; will just succeed for `market`).
- **Anything else in OpenBao** — rotation, offboarding semantics, scheduled maintenance sweeps: other lanes.
- **Repair contractionscript** — `ensure` is the operation; no `reconcile` verb here (separate lane).
- **The transit mount** — transit mounts are created at tenant-provision; this ticket writes only the purpose keys inside the existing mount.
- **`./db` migrations 000052/000053** — untouched.
- **JS or any non-Go anything**, any web, any TypeScript.

## Acceptance criteria

- [ ] **AC1 — purpose seam pinned in enumeration.** `internal/openbao/kid.go` adds `PurposeMarket` to `AllPurposes` in position 5 (after `PurposeBooking`); every compiled assert remains green; `openbao_test.go`-style count assertions re-pinned to include +1 purpose.
- [ ] **AC2 — table landed.** Migration pair `000055_*` creates `public.market_transit_verdicts`; the table has no PRIMARY KEY (this acts against this ticket's `UPDATE`-difficulty goal; `tenant_id` UNIQUE INDEX enforces 1:1.) ENUMs: `provisioned|backfilled|refused` + `scope='tenant_market'`; `tenant_id` unique + index on `checked_at`.
- [ ] **AC3 — Bun model registered.** `PublicModels()` exposes `MarketTransitVerdict`; `TenantModels()` does NOT; `EnsureTenantSchema` untouched.
- [ ] **AC4 — ERD refreshed** at the same commit.
- [ ] **AC5 — verb landed.** `admin tenant ensure-transit-keys` exists and dispatches by eleven argument paths documented in `--help`; `--dry-run` consults without writing; `--slug=` targets one tenant; missing Transit server ⇒ loud class `transit_unreachable`, exit 1.
- [ ] **AC6 — ledger rows true at every branch.** Venue integration test on 15432 verifies: fresh insert on `backfilled`; no mutation on `provisioned`; `refused` is the only path persisted on `OpenBao` errors; verdict rows never delete (no UPDATE/DELETE method reachable through Bun model).
- [ ] **AC7 — resolution integrity.** `forge-verdict-not-false-state` — no successive sweep ever rewrites an older row; the upsert never exists inside; the verdict marks the latest known state-at-moment; one ledger entry per slug after first sweep; subsequent sweeps APPEND new rows with fresh `checked_at`/`migration_time_act`.
- [ ] **AC8 — Finals on green:** `go build ./...` exit 0 · `go vet ./...` exit 0 · `go test ./internal/openbao/ -run 'MarketPurpose' -count=1` exit 0 · `go test ./internal/models/ -run 'TestMarketTransitVerdicts' -count=1` exit 0 on 15432 venue · `node scripts/gate-doc-integrity.mjs`/`adr-review-integrity`/`stamp-order`/`required-sections` exit 0 · commit footers say `Refs: TKT-316s`.

## Implementation details

**Public table DDL.** `000055_public_market_transit_verdicts.up.sql` creates a `tenant_verdicts` class — but the ticket binds it to `public.market_transit_verdicts` only. Column pins:
- `tenant_id UUID NOT NULL UNIQUE` — single-slot constraint; enforced via unique index (NOT a PK; atomic merge incompatible across parallel sweeps);
- `status TEXT NOT NULL CHECK (status IN ('provisioned','backfilled','refused'))` — closed enum-ish via the CHECK; rule lives in the SQL and in the consumer gate is NOT legal;
- `mount_slug TEXT NOT NULL` — denormalized; never updated independently; denormalization here is deliberate;
- `migration_time_act INTEGER NOT NULL` — `1` for the presence of the first installment; if later kept additive;
- `checked_at TIMESTAMPTZ NOT NULL DEFAULT now()`;
- `scope TEXT NOT NULL DEFAULT 'tenant_market'` — pins the only intent;
- `detail_jsonb JSONB NULL` — optional caller-facing diagnostic for transit-unreachable reinterpretation; never logged, never audited into metadata of any other class.

**Insert/seed order.** Migration batch split is enforced (not merely "ensure best-effort"): the migration file's `down` drops the table without touching any data; no backfill is done by migration; the backfill sweep is an explicit operator verb, never a migration side effect.

**Verb shape.** New binary command follows `backfill-columns` pattern at `apps/core/cmd/admin/backfill.go` (opens with `newBackfillCmd()`, binds to same simple-signature build). New verb's handler: `apps/core/cmd/admin/sweep_market_kek.go`. Its cadr pin:
- `--dry-run` ⇒ parses argv and discovers every active-and-orphaned tenant slug; for each slug runs ONE read-only `EXISTS` Transit call — `read transit key/<slug>-market`; everything that errors refuses-out-loud; no writes to pg;
- live mode (default no flags) ⇒ `EnsurePerPurposeKeys(slug)` — which includes our new `market` purpose transit key write (file-extension `kid.go`); produce one verdict-row per slug touching `public.market_transit_verdicts`; verdict filesystem output: `tenant=<slug> status=provisioned|backfilled|refused`; ZERO silent "I would have existed anyway" clauses.
- `--slug=<slug>` audits just one tenant; respects `--dry-run`.

**Idempotency discipline.** Sweep logic runs inside READ-committed isolation; one slug failure never contaminates others; the absence of a slug doesn't stop the chain; the rescue-class terminate path is `exit(1)` only on `refused==0` false contradiction; Phase retries are not implied; cardinality: one-write-per-slug-per-invocation; repeat invocations: only writes are when state changes (any provided `'provisioned'` rows remain `'provisioned'` until purpose-rotation happens at which time re-writes are permitted at phase 2).

**Security artefact.** Verb never logs purpose-name transient state; never takes the KEK wrap/unwrap transit endpoints; opens only the create path. The `'refused'` class never leaks transit topology (mount name printed verbatim, never the underlying SDK error class).

**Token/audit.** `public.market_transit_verdicts` rows rendered through `metadata_only` mask-only audit row per verdict; never any key-material leaks into audit rows.

**Migrations discipline.** Models order: (1) `market_transit_verdicts_bun.go` (file) → PublicModels() registration → 000055 SQL diff via `migrate diff` path ≡ `bun Model DB` render → one commit. No hand-written SQL; `TestMigrationChainIsFullyGoFirst`-style fixture (parallel to `TestEnsureTenantSchemaCreatesTablesInTenantSchemaOnly` precedent is not triggered here since this is public-schema not tenant).

## Risks / open questions

- Multi-slug OpenBao contention: concurrent sweep hits ~N tenants; auth-token burst limits; venue1k throttle permitted. Implementation is currently serialised per slug costing `O(N)` with 250ms sleeps.
- Down-migration deletes the table wholesale; the verdict ledger is not recoverable — CDF-effective choice; treat as test-only artifacts and offline backups.
- What does the mint wiring actually use the transit token for? G402-refused is one class; the unwind of this is a wiring call-site question; the answer here only covers `-market` presence.

## Audit

| Date | Owner | Gate/Cadence | Result + refs |
| ---- | ----- | ------------ | ------------- |
| 2026-11-17 | supervisor | Cut — TKT-316s created | PASS — gates at cut HEAD |

## Decision log

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-17 | **Cut syncs TKTs: 316s a sibling of 316n; user ruled transit-backfill is the ask tonight** · scope only covers `-market`, not all purposes · verdict ledger is pg-native, not registry-outbox · verb is admin-primitive, not mint lane** | User ruling in-session; 2026-11-15 `backfill-columns` pattern reused rather than extended. Mint lane refused any leak: minting edge-wiring stays with 316n; this lane ensures capabilities, not wiring. Gate order governed by TKT-316 pre-flight discipline. | Sweep inside 316n (rejected — forbidden topology); registry-outbox `000A` pattern (rejected — breaks backfill-columns discipline); implementing the sweep as a CON or CD script outside ops cli (rejected — migration policy says in-kind verbs live at `cmd/admin`). |

## Verification

- `cd apps/core && go build ./cmd/admin`  — exit 0 expected (at close time)
- `cd apps/core && go vet ./...`          — exit 0 expected (at close time)
- `cd apps/core && go test ./internal/openbao/ ./internal/models/ ./cmd/provision-catalog/ -count=1`  — PASS expected
- `node scripts/gate-doc-integrity.mjs`   — exit 0 with REGRESSION=0
- `node scripts/gate-adr-review-integrity.mjs`  — exit 0
