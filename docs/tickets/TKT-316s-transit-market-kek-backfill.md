<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316s — Existing-tenant Transit backfill for `<slug>-market` (child of TKT-316)

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, database, security
- **Status:** open
- **Responsible agent:** backend-dev (dispatch pointer)
- **Agents (lifecycle):** supervisor (cutter); backend-dev (implementation); backend-lead (seam/routes review); devops-qa (final gate); project-manager (index mirror)
- **Created:** 2026-11-17
- **Created at HEAD:** `90fde5684813da111663aff37f2d2cc5c31b5a32` (originally cut at `90fde5684` 2026-11-17; re-read at folder-level `7df1c6547` 2026-11-18; material fold re-trued 2026-11-18 pass 2)
- **Linked ADRs:** [ADR-026](../adr/ADR-026-recording-key-hierarchy.md) — accepted; pins the L2 per-purpose KEK hierarchy under the TRK at mount `<slug>` (one TRK per tenant, `<slug>-<purpose>` keys inside), implemented by `EnsurePerPurposeKeys` — the exact shape this ticket lands for the `market` purpose · [ADR-041f](../adr/ADR-041f-tenant-authored-market-catalogue.md) — accepted; custody pair for the mint lane (D8 owes `tenant_unwrap_op`; this ticket mints no audit class) · [ADR-041c](../adr/ADR-041c-tenant-mor-onboarding-artifacts.md) — accepted; custody AAD + restriction-class discipline for the market restricted key
- **Depends on:** TKT-316n (`done` 2026-11-17) — the mint lane is the consumer of this capability · TKT-316q (`done` 2026-11-17) — sibling wiring lane landed (no dependency in either direction) · TKT-316r (`open` since 2026-11-17) — sibling lane; scheduling pin only; does not weaken r's closure ruling (2026-11-18 CORRECTION)
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md)

> **Priority justification (P2).** Without this ticket, existing active tenants at cut time never get the `market`-purpose TRK key; the mint lane cannot execute its unwrap call-site at call site for those tenants, irreversibly, for whatever minutes elapse between a mint-enablement decision and this verb's first run. Not P1 because no user-visible harm is possible while the mint is fail-closed (`CSPRNG_MARKET_MINT_CONSUMER` never truthy at HEAD); not P3 because the backfill is the long-pole predecessor of any mint execution at existing tenants.

<!-- Structure anchored here -->

## Goal

Retroactively install the `market`-purpose per-purpose key (`<slug>-market`) into every existing active tenant's Transit mount; the full-kid AAD is the byte-exact literal `tenant/<tid>/kek/market/v{n}` (a free-form label; never a Transit locator, never a derivation); the unwrap remains strictly TKT-316n's carrier — this ticket installs only the presence of the purpose key. The backfill creates the key through the existing `EnsurePerPurposeKeys` ergonomic, extended with one new purpose entry (`PurposeMarket`) — never through a new bespoke pathway, never a second ensure-loop. The backfill writes one verdict row per tenant into `public.market_transit_verdicts`. The verb is a one-shot admin primitive, never a migration side effect, never a sweep-on-every-start.

## Scope

In scope — exactly these paths:

1. **`apps/core/internal/openbao/kid.go`** — add `PurposeMarket` to the `Purpose` closed enum and to `AllPurposes`, appended at position 5 (after `PurposeBooking`, in declaration order). No other file rides this change except the re-pin below.
2. **Re-pin the exact-count assertions.** `apps/core/internal/provision/provisioner_test.go` carries literal pins of per-purpose key count at every read path: `:322` `want 4 purposes` comment pin, `:323` `keyPosts != 5`, `:382-386` `want` slice (`POST /v1/sys/mounts/acme` … `acme-booking`) + `:387` `len(calls) != len(want)` + `:390-394` per-index loop, `:416-418` companion `want` slice (key-present branch; without TRK create) + `:419` `len(calls)` + `:422-426` per-index loop, `:470-471` `keyGets != 5` (idempotent mount-skip GETs), `:624` `for _, purpose := range []string{"identity", "storage", "audit", "booking"}`, `:667-668` `purposePosts != 4` (`want 4 (no keyless tenant)`), `:919-923` HTTPSPreservedEndToEnd companion `want` slice + `:924` `len(calls)` + `:927-931` per-index loop — all trued to `5`/six elements at the landed surgery window. `kek_test.go:79-88` and sibling purpose-loop assertions use `len(AllPurposes)`, true by construction. `apps/core/internal/models/membership_verification_test.go` is the sole PublicModels() registry pin (`want 16` → `want 17`; `internal/audit/logger_contract_test.go:274` is the 16-arg INSERT contract pin — never re-pinned). `internal/models/models_test.go:166` (`TestPublicModelsRegisterWithBun`) asserts `len(table.PKs) == 0` is NOT — every registered public model carries at least one `pk` tag; this ticket's Bun model declares `tenant_id`'s sole `pk` tag, satisfying the assertion without a substitute pin.
3. **Migration pair `000056_public_market_transit_verdicts.up.sql` + `.down.sql`** — next-free at HEAD (000055 occupied by 316r's `000055_market_wrapped_api_key_drop_nonce`; the renumber is the only lawful supersession since 000055 is landed evidence). The pair rides the 000011/000012 idempotence precedent exactly: one `DO $$ … IF NOT EXISTS / DROP POLICY IF EXISTS` block in the up migration, no `CREATE POLICY` without the preceding `DROP POLICY IF EXISTS` guard; down migration drops just the pair artifacts. The Bun model is auto-registered to satisfy the `TestPublicModelsRegisterWithBun`-class gate (`tenant_id` declares the sole `pk` tag; the SQL slot is `UNIQUE` only) — drift named at dispatch, never decided at review.
   - `public.market_transit_verdicts` columns:
     - `tenant_id UUID NOT NULL` — at most one row per tenant (enforced by a UNIQUE index; this table never uses a PRIMARY KEY);
     - `status TEXT NOT NULL CHECK (status IN ('provisioned','backfilled','refused'))` — closed class; no fourth token;
     - `mount_slug TEXT NOT NULL` — denormalized; never updated independently;
     - `migration_time_act INTEGER NOT NULL DEFAULT 1` — fixed at 1 for this invocation's version; never bumped at runtime;
     - `checked_at TIMESTAMPTZ NOT NULL DEFAULT now()` — refreshed on overwrite;
     - `scope TEXT NOT NULL DEFAULT 'tenant_market' CHECK (scope = 'tenant_market')` — pinned only intent;
     - `detail_jsonb JSONB NULL` — operator-facing diagnostic class-only tokens; never raw SDK/network error text; never logged; never audited into any other class.
   - `ENABLE ROW LEVEL SECURITY` and `FORCE ROW LEVEL SECURITY` on the table; `tenant_isolation_market_transit_verdicts` policy strictly following the opaque_records precedent (`app.current_tenant` match with `app.is_b1_admin = 'true'` exemption); no other policy on this table.
   - down migration drops the table wholesale. No backfill happens by migration; inserts happen only from the verb.
4. **Bun model + `PublicModels()` registration.** `apps/core/internal/models/market_transit_verdicts_bun.go` — one model `MarketTransitVerdict`; registered in `PublicModels()`; `TenantModels()` unchanged; `EnsureTenantSchema` untouched. The model declares a `pk` tag on `tenant_id` (satisfying the Bun `Register`-time primary-key check at `internal/models/models_test.go:166 (`TestPublicModelsRegisterWithBun`)` and siblings); the SQL slot remains `UNIQUE (tenant_id)` — no PK by contract, by precedent; the drift is named and reasoned at build dispatch, never decided at review.
5. **ERD refresh** — one additive stanza in `docs/architecture/schema-erd.md`; nothing rewritten.
6. **Admin verb `cmd/admin transit-backfill`.** New file `apps/core/cmd/admin/transit_backfill.go` (sibling of `backfill.go`, rides `newBackfillCmd()` shape; never edits `internal/backfill/*.go` shared files).
   - Invocation: `go run ./cmd/admin transit-backfill [--dry-run] [--slug=<slug>]`.
   - `--dry-run` — enumerates every active tenant slug; for each emits one line `tenant=<slug> expected=provisioned|backfilled|refused`; makes **zero Transit writes, zero pg writes**; a slug whose Transit read fails renders `refused` and propagates a nonzero exit.
   - live mode — calls the sweep primitive once per active tenant; exit code `0` if `refused == 0`, else `1`; emits one terminal line per tenant and one summary line `tenants_checked=N provisioned=N backfilled=N refused=N`; the output is mask-safe and carries no Transit error text beyond the `refused` class token.
   - `--slug=<slug>` — targets exactly one tenant; respects `--dry-run`.
7. **The sweep primitive** `internal/backfill/market_transit.go` — `EnsureMarketKEK(ctx, slug, client, caller) (Provisioned bool, err error)`. Delegates to the existing `EnsurePerPurposeKeys(slug)` ergonomic; on the target purpose's presence (byte-checked name `<slug>-market`) returns `provisioned=true, err=nil` without any write; on absence, the ergonomic creates the key and the sweep returns `backfilled`. Custody AAD stays byte-exact to the full kid `tenant/<tid>/kek/market/v{n}` — never a Transit locator, never a derivation (ADR-041c discipline; the unwrap is TKT-316n's carrier, this verb moves no AAD bytes). No retry loops; no exponential backoff; one call per slug per invocation.
8. **Venue-tested.** `apps/core/internal/openbao/market_transit_backfill_test.go` — the Transit half of the sweep (key presence/absence) is driven through the house in-process fake idiom (`fakeLogical`-class, as `kek_test.go`/`market_unwrap_test.go`) at a scratch slug; the ledger half rehearses the migration pair on the pgtest `:15432` Postgres venue (create the scratch `market_transit_verdicts` from the `up.sql` file, exercise fresh insert / upsert / drop, then leave the venue clean). No Transit venue exists at HEAD and none is pinned; `:15432` speaks the Postgres wire protocol only. Asserts the three verdict classes at their byte-exact values.
9. **Ledger-verdict reversibility.** `market_transit_verdicts` rows are overwritten by successive sweeps that write (upsert by `tenant_id` UNIQUE index; a second identical sweep writes nothing; a `provisioned` verdict over a stored `backfilled` row is a state transition and writes — status flip and `checked_at`); no append mode exists; historical sweeps are not preserved by this table (not a goal; the table marks last-known-state only). `migrations` never touches tenant data.
10. **The sweep is never run automatically.** It is the operator's one-shot act; it is never wired into any boot path, any health-check, any readiness gate.

Out of scope — and non-exhaustive but load-bearing: the unwrap call site (**strictly TKT-316n**); the purpose-key creation ergonomic signature (`EnsurePerPurposeKeys`, untouched — only the enum grows); any migration consumer enrollment; the `./db` path (never); anything in `apps/admin` (never); anything in `apps/ops`; any RLS behavior beyond item 3; any audit row of any class (deliberately absent — the verdict ledger is private operational state, and ADR-041f D8 forbids minting classes by implication; no audit row is emitted by this ticket).

## Acceptance criteria

- [ ] **AC1 — enum clause pinned.** `PurposeMarket` added to the `Purpose` closed enum in `kid.go` at position 5 (after `PurposeBooking`); `AllPurposes` trued to exactly 5 purposes; every compiled assertion in `provisioner_test.go` re-pinned at the exact count pins enumerated in Scope item 2 (`:322-324`, `:382-386/:387/:390-394`, `:416-418/:419/:422-426`, `:470-471`, `:624`, `:667-668`, `:919-923/:924/:927-931`); `membership_verification_test.go` trued to `want 17`; `logger_contract_test.go:274` deliberately NOT touched (16-arg audit-insert contract, not a registry pin); after landing, all assertions green with exact-integer equality.
- [ ] **AC2 — table landed.** Migration pair `000056_public_market_transit_verdicts.{up,down}.sql` creates `public.market_transit_verdicts` with the column pins above (UUID UNIQUE slot; no PRIMARY KEY; closed status CHECK; scope CHECK; `migration_time_act` default 1); the migration applies and reverts cleanly on the pgtest `:15432` venue; `FORCE ROW LEVEL SECURITY` + the `tenant_isolation_market_transit_verdicts` policy landed by this pair under the 000011/000012 guarded-`DO $$` idempotence precedent — `USING`-only predicate; `tenant_id IS NULL` arm deliberately absent (this table's `tenant_id UUID NOT NULL`); `app.current_tenant`-first arm order; not byte-identical to 000011's `opaque_records` block.
- [ ] **AC3 — Bun model registered.** `MarketTransitVerdict` registered in `PublicModels()`; `TenantModels()` untouched at 29; the gate-count pin re-trued to 17 in the same change; Bun scratch test `market_transit_verdicts_integration_test.go` round-trips on `:15432` (insert, select, upsert same `tenant_id`, drop).
- [ ] **AC4 — ERD refreshed** with one additive stanza in the same change; nothing rewritten.
- [ ] **AC5 — verb true.** `go run ./cmd/admin transit-backfill` dispatches to the new file; `--help` enumerates exactly the three forms `{none, --dry-run, --slug=<slug>}` and nothing else; `--dry-run` emits one verdict-name line per tenant and no writes; live mode refuses transit unavailability `exit 1` with the `refused` class token (no hostnames, no error strings).
- [ ] **AC6 — venue ledger true at every branch.** On venue `:15432`, the test proves: fresh insert on `backfilled`; `provisioned` rows persist byte-identically (no writes; absence of mutation is the pin — `checked_at` frozen until a state transition occurs); `refused` persisted only on Transit error; a second unchanged sweep returns zero writes and `checked_at` unchanged.
- [ ] **AC7 — no append under 1:1.** The ledger is one row per tenant forever; `UNIQUE (tenant_id)` enforces it; the upsert is `INSERT … ON CONFLICT (tenant_id) DO UPDATE SET status, checked_at, detail_jsonb`; a schema cannot be persuaded to accept a second row per tenant; venue-asserted by duplicate-insert rejection.
- [ ] **AC8 — Finals at close.** `go build ./...` exit 0 · `go vet ./...` exit 0 · `go test ./internal/openbao/ ./internal/models/ ./cmd/admin/ -run 'Market|transit_backfill' -count=1` exit 0 on the venue · `node scripts/gate-doc-integrity.mjs` exit 0 with REGRESSION=0 · `node scripts/gate-session-stamp-order.mjs` PASS · commit footers `Refs: TKT-316s`.

## Implementation details

**The ledger table (schema pins carried in `000056_public_market_transit_verdicts.up.sql`; every `ENABLE` / `FORCE` / `CREATE POLICY` in the landed migration rides the `DO $$` guards per Scope item 3 / AC2 — the sketch below fixes column, constraint and policy shape only, never the guard structure):**
```sql
CREATE TABLE public.market_transit_verdicts (
  tenant_id          UUID        NOT NULL,
  status             TEXT        NOT NULL CHECK (status IN ('provisioned','backfilled','refused')),
  mount_slug         TEXT        NOT NULL,
  migration_time_act INTEGER    NOT NULL DEFAULT 1,
  checked_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  scope              TEXT        NOT NULL DEFAULT 'tenant_market'
                                        CHECK (scope = 'tenant_market'),
  detail_jsonb       JSONB       NULL,
  UNIQUE (tenant_id)
);
ALTER TABLE public.market_transit_verdicts ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.market_transit_verdicts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_market_transit_verdicts
  ON public.market_transit_verdicts
  USING (tenant_id = current_setting('app.current_tenant')::UUID
         OR current_setting('app.is_b1_admin', true) = 'true');
```
The predicate's SHAPE follows the 000011/000012 precedent (USING only, no `WITH CHECK`; `app.is_b1_admin` with `true` missing-ok; `app.current_tenant` read without missing-ok — unset errors SQLSTATE 42704 and aborts the statement, fail-closed; `app.is_b1_admin='true'` arm) — it is NOT byte-identical: 000011's `opaque_records` block reads `app.is_b1_admin`-first, carries the `tenant_id IS NULL` arm, and is NOT NULL-fail-closed for this table; this table has `tenant_id UUID NOT NULL`, so that arm is deliberately absent and the order is `app.current_tenant`-first. Sweeps run as B1/admin with `app.is_b1_admin='true'`; nothing else writes this table. INSERT/UPDATE and SELECT ride the same predicate — no row body is ever inspected on the write path.

**Sweep writes:** one row per tenant via `INSERT … ON CONFLICT (tenant_id) DO UPDATE SET status, checked_at, detail_jsonb`, gated by a compare-and-skip: if the row already carries the same `(status, detail_jsonb-class)` with no state transition — a repeat identical sweep, or a `provisioned` verdict over a stored `provisioned` row — nothing is written; a stored `backfilled` row observing `provisioned` is a transition and writes (status flip + `checked_at`); `checked_at` freezes until a transition occurs (`mount_slug` never in the SET clause — the mount is decided by the tenant's TRK row at provision time, not by this verb; a change in mount pin is its own ruling). The `refused` path persists only the closed token `transit_unreachable` in `detail_jsonb` — never the raw SDK/network error.

**Key shape at creation:** `<slug>-market`, `type aes256-gcm96` as created by `EnsurePerPurposeKeys` (this ticket does NOT change the key type or creation ergonomic — only enumerates the purpose). If the market purpose requires an asymmetric type in the future, that is its own dispatch ruling with its own ADR.

**Determinism:** every arm lands only after `PurposeMarket` is admitted into `AllPurposes` at position 5; the integration test serves a scratch slug through the in-process Transit fake with a pre-created `<slug>-market` key and asserts `provisioned` for it, then serves its absence and asserts `backfilled` for the same call; the ledger rehearsal (insert / upsert / drop) runs against the scratch table on the pgtest `:15432` venue; the venue is left clean.

**Nothing here is user-visible this release window beyond the backfill verb itself; the mint stays fail-closed; no audit row; no telemetry; no CLI flags beyond the three enumerated.**

## Risks / open questions

- **Transit lease scope.** Whether the sweep should mint a short-lived bound-scoped token per slug vs reuse one process-wide token is settled at build dispatch with the reason recorded — never decided at review.
- **Throughput.** ~N tenants per sweep is sequential by design; burst auth limits are irrelevant at N in the known low upper bound; no throttle is pre-manufactured (premature optimization at dispatch is reviewed as such).
- **Audit classes.** Deliberately none; rows are operational state; `tenant_unwrap_op` stays strictly the 316n mint's emission; if a future ruling wants history of sweep runs, its own ticket rides its own dispatch pair; never minted implicitly by this ticket.
- **Rotation.** Rotation schedule is not in this ticket; `<slug>-market` exists; no rotation cadence is pinned here.

## Audit

| Date | Owner | Gate/Cadence | Result + refs |
| ---- | ----- | ------------ | ------------- |
| 2026-11-17 | supervisor | Cut — TKT-316s created | PASS — gates at cut HEAD |
| 2026-11-18 | supervisor | Pre-flight pass 1 (two read-only lanes at HEAD `7df1c6547`) — both HOLD | HOLD recorded; fix list absorbed into this rewrite by addition; see session `2026-11-18.md` |
| 2026-11-18 | supervisor | Pre-flight pass 2 — this rewrite by addition | Pending both halves' re-read at this HEAD |

## Decision log

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-17 | Cut syncs TKTs: 316s sibling of 316n; verdict ledger is pg-native; verb is admin primitive, not mint lane | User ruling in-session; 2026-11-17 `backfill-columns` pattern reused rather than extended; mint lane refused any leak; gate order governed by TKT-316s pre-flight discipline | Sweep inside 316n (rejected — topology); registry-outbox pattern (rejected — breaks backfill-columns discipline); sweep as one-time migration side effect (rejected — migration policy requires explicit verbs) |
| 2026-11-18 | **Migration renumbered 000055 → 000056 — 000055 occupied at HEAD by 316r's landed pair** | `000055_market_wrapped_api_key_drop_nonce.{up,down}.sql` exists at HEAD from 2026-11-17 (`c243e7efa`, `0a2a8a377`); landed evidence never unwinds; the renumber is the only lawful path forward | Proceeding with an occupied pin (rejected — migrate would refuse); rewriting mandatory history (rejected — landed evidence); picking 000057 and ignoring 000056 (rejected — 000056 is next-free and unambiguous) |
| 2026-11-18 | **Ledger resolved on the 1:1 pin: single-slot upsert; append semantics deleted; row count preserved at one per tenant** | AC7's "APPEND new rows" directly violated the 1:1 unique-slot contract, the `migration_time_act` multiplicity expectation, and the "fresh `checked_at` per sweep" expectation; upsert `ON CONFLICT (tenant_id) DO UPDATE` overwrites the slot atomically; sweep history is deliberately not a goal of this table | Append-with-new-PK (rejected — unique slot is the actual pin; would need wider redesign of the read side to be coherent); two-table split (rejected — scope creep, overkill for a presence flag) |
| 2026-11-18 | **Market KEK is `<slug>-market` inside `tenant/<slug>` under `PurposeMarket` — S2 ruling by the user 2026-11-18** | TRK-1 per-tenant mount discipline; all other purpose keys (`<slug>-storage`, `<slug>-audit`, `<slug>-booking`) already enroll in that pattern via `EnsurePerPurposeKeys`; the backfill's only novelty is the new purpose enum arm; custody boundary is the tenant mount | Platform `transit` mount with nested key (rejected — that was S1-as-landed; split-brain undetected by the 2026-11-17 dispatch; user ruled S2) |
| 2026-11-18 | **True-up by addition to the S2 row: the mount is `<slug>` (the provisioner's mount), not `tenant/<slug>`; the key is `<slug>-market`.** | The 2026-11-17 articulation pinned a mount `tenant/<slug>` that never existed at HEAD; the user re-ruled the topology at the same sitting as the custody re-pin (`e9ca5b44`, `88b9366a`): per-tenant TRK mount `<slug>`, purpose key `<slug>-market`, AAD the full `tenant/<tid>/kek/market/v{n}` kid. The wire at HEAD now reads `<slug>/keys/<slug>-market`; the backfill here rides that pin — `EnsurePerPurposeKeys` enrolls `<slug>-market` automatically once `PurposeMarket` lands at position 5 of `AllPurposes`. | Keeping the 2026-11-17 articulation of S2 as written (rejected — the mount it named does not exist at HEAD; the wire would never read a key for it); pre-emptively renaming the truthful pin with a rewrite of the S2 row (rejected — append-only; the S2 row stands as ruling evidence with this row appended after it). |
| 2026-11-18 | **Compare-and-skip pin for ledger writes (supersedes the `fresh checked_at per sweep` cadence implied by the 2026-11-18 ledger-1:1 upsert row above; that row stands as ruling evidence and is not rewritten)** | Writes only on an actual state transition; a repeat identical sweep writes nothing; a stored `backfilled` observing `provisioned` is a transition and writes (status flip + `checked_at`); every `provisioned` verdict persists byte-identically over a stored `provisioned` row; `mount_slug` never in SET; the table marks last-known-state only — sweep history was explicitly not a goal of the 1:1 ruling. AC6 venue assertions (byte-identical persist; frozen `checked_at`; zero writes on unchanged sweep) are implementable only under this pin. | Unconditional overwrite per sweep (rejected — violates AC6's byte-identical/zero-write assertions and churns identical rows on every poll); `checked_at` bump on reads (rejected — reads are not writes; would flap the ledger) |
| 2026-11-18 | **Draft → open auto-promotion at HEAD `be5eda9d0` — both pre-flight halves ACCEPT at this HEAD (lifecycle ACCEPT; technical ACCEPT; every gate REGRESSION=0 at HEAD). The flip rides the standing 2026-11-14 directive; the user's word 'begin 316s' (2026-11-18 in-session) stands recorded** | Both halves ACCEPT at one HEAD ⇒ flip in the same commit as the flip record; README row 669 trued with it (stale `admin tenant ensure-transit-keys` verb trued to `transit-backfill`, PM-trueing owed at flip per passes 2-6; verdict 'written/overwritten per sweep' trued to compare-and-skip). The flip carries NO build authorisation and NO dispatch: dispatch is the user's explicit ruling at this HEAD; ACs stay unticked; ADR acceptance untouched (ADR-026/041f/041c all accepted, user-only); venue pgtest `:15432` for the ledger rehearsal only, Transit half rides the in-process fake; the 000056 pair, the `want 16→17` re-pin, `PurposeMarket` at `AllPurposes` position 5 and the `go run ./cmd/admin transit-backfill` verb are owed at build fold, not before. | Dispatching the build on this flip alone (rejected — flip never authorises build); truing anything en passant (rejected — only Status, README row and this row ride promotion); waiting for a separate flip word (rejected — standing directive carries promotion at an ACCEPT HEAD); re-fold en passant (rejected — no content change rides promotion). |
| 2026-11-18 | **No audit class minted; verdicts table strictly operational state** | ADR-041f D8 forbids audit class by implication; no audit class was ever named; introducing one silently through row writes would be a custody/policy entanglement with no ruling | Emitting a `metadata_only` row per verdict (rejected — class never ruled; same class-by-silence duty as elsewhere in this session) |

## Verification

- `cd apps/core && go build ./...` — exit 0 expected at close
- `cd apps/core && go vet ./...` — exit 0 expected at close
- `cd apps/core && go test ./internal/openbao/ ./internal/models/ ./cmd/admin/ -run 'Market|transit_backfill' -count=1` — PASS at venue `:15432` expected at close
- `node scripts/gate-doc-integrity.mjs` — exit 0 with REGRESSION=0
- `node scripts/gate-session-stamp-order.mjs` — PASS
- `node scripts/gate-ticket-required-sections.mjs` — PASS for this file
- `node scripts/gate-atomic-commit.mjs` — PASS on this lane's commit
- commit footers carry `Refs: TKT-316s`
