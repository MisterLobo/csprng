<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316x — Verdict ledger carries the executed arm(s): widen `detail_jsonb` on success rows (child of TKT-316)

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, database, security
- **Status:** draft
- **Responsible agent:** backend-dev (dispatch pointer; dispatch is the user's explicit word)
- **Agents (lifecycle):** supervisor (cutter, 2026-11-18); backend-dev (implementer, pending dispatch); backend-lead (QA code review, pending); devops-qa (final gate, pending); project-manager (README row + parent map row, owed at dispatch)
- **Created:** 2026-11-18
- **Linked sessions:** `docs/sessions/2026-11-18.md`
- **Linked ADRs:** [ADR-026](../adr/ADR-026-recording-key-hierarchy.md) — accepted; pins the per-purpose KEK hierarchy; cited, never re-decided · [ADR-041f](../adr/ADR-041f-tenant-authored-market-catalogue.md) — accepted; custody precedent for the operator-visible verdict ledger added by 316s; this ticket cites, never widens
- **Depends on:** TKT-316s (done; `market_transit_verdicts` and the sweep primitive land here; nothing this ticket touches contradicts 316s's landed contract — the ledger slot, the closed status/class set, the 1:1 `UNIQUE (tenant_id)`, and the `compare-and-skip` class-compare remain byte-true except as trued by this ticket's scope)
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md)

## Goal

Make the body of a success-class verdict row self-describing about the market purpose arm(s) the sweep acted on. Today a provisioned/backfilled row reads identically to a refused row from `detail_jsonb` alone (`NULL` for both); the operator cannot distinguish "sweep found AEAD + RSA present" from "sweep created RSA + AEAD" without Transit. After this fold, a success row carries `{"arms": ["market", "market-pub"], "created": [..]}`; the `arms` array is in `AllPurposes` declaration order; `created` lists only the arm(s) this sweep minted; the refused row keeps `{"class":"transit_unreachable"}` unchanged (byte-identical to 316s's landed precedent). No schema change; no migration; no re-pin of public/tenant models; no ERD change.

## Requirements

<!-- REQUIREMENTS RULE (user directive 2026-11-18, binding on new tickets): requirements are first-class binding implementation rules, cited by ACs. -->

- **R1 — Success rows carry a non-null `detail_jsonb` of shape `{"arms": [<arm>...], "created": [<arm>...]}`; refused rows carry exactly `{"class":"transit_unreachable"}` (or pre-existing `NULL` for the never-attempted class).** `arms` is a subset, in declaration order, of `AllPurposes` (`["identity","storage","audit","booking","market","market-pub"]`). `created` is a subset of `arms` — exactly the arms this sweep caused Transit to mint. An unchanged identical sweep records `created: []` with identical `arms`. Supersedes: none.
- **R2 — The compare-and-skip semantics are preserved, byte-narrowed: identical sweeps produce zero writes.** The `INSERT … ON CONFLICT (tenant_id) DO UPDATE … WHERE` clause compares `detail_jsonb` whole (`detail_jsonb IS DISTINCT FROM EXCLUDED.detail_jsonb`) subsuming the previous `->>'class'` disjunction; `mount_slug` stays out of the SET list; `checked_at` only refreshes on a real change (any state flip, any `created`.list change, any `arms`.list change); an identical sweep never changes a row. Supersedes: none.
- **R3 — `detail_jsonb` write grammar is closed and machine-checkable.** Success rows: required keys `arms` (string array, AllPurposes subset, ordered, non-duplicated) + `created` (string array, subset of `arms`). Refused rows: required single key `class` with the closed token vocabulary `{"transit_unreachable"}`. Anything else is a write-time defect of the sweep, never a schema reality.
- **R4 — No migration; no model change; no ERD change.** PublicModels() stays 17; TenantModels() stays 29; `internal/models/models_test.go` untouched; `package models` never gains a binary field for this record; the `scope` stays `tenant_market`, never gains `tenant_market_pub`; `status` class set closed; `mount_slug` never in SET. Supersedes: none.
- **R5 — Fail-closed, identical to pre-fold terms.** Any Transit read/write error in the sweep → no row written OR a refused row written exactly as today (`{"class":"transit_unreachable"}`); no class, capacity, or evidence token outside the two vocabularies above; the refusal path never touches `arms`. Supersedes: none.
- **R6 — Venue assertions carry over to every branch.** On venue `:15432`: (i) fresh provision of scratch slug → row reads `arms=["market","market-pub"], created=["market","market-pub"] | provisioning in declaration order`; (ii) second unchanged sweep → zero writes, `checked_at` frozen; (iii) removal of the RSA arm between sweeps → `created` includes `market-pub` ONLY; (iv) removal of both → `created=["market","market-pub"]`; (v) refused branch byte-identical to 316s's pin. Supersedes: none.
- **R7 — Byte-frozen surfaces never move.** The AAD label (`tenant/<tid>/kek/market/v{n}`), the wire's `wrap_kid` discipline, `StoreMarketWrap`, the unwrap seam at `market_unwrap.go`, the AEAD `<slug>-market` arm's derived=true/AES spec all stay byte-identical. Sweep refuses the pub arm anywhere it would wrap/decrypt (purpose guard preserved from 316w). Supersedes: none.

## Background / context

The 2026-11-18 walk found the dev venue at `:8200` held a `ggwp-market` atomically sized `aes256-gcm96` with no `public_key` — a structural impossibility for the OAEP pubkey wire; the `/v1/.../market-wrap-pubkey` endpoint kept answering 503. 316s minted the AEAD arm; 316w landed the RSA sibling; the operator still needed the ledger to communicate *which class and which arms* an outcome describes. Today the ledger rides `{"class":"transit_unreachable"}` on refusal and NULL on success — a binary verdict only. The operator's re-run of the backfill after this fold will now produce a success row whose `detail_jsonb` lists `["market","market-pub"]` (or, in a fresh provision, `["market"]` followed by `["market","market-pub"]` — the second sweep adds the RSA arm and records `created=["market-pub"]`). No schema surgery; the ledger's slot contract stands untouched.

## Scope

- In scope:
  - `UpsertTransitVerdict` in `apps/core/internal/backfill/market_transit.go` — extend the INSERT/UPSERT to write `{"arms":["market","market-pub"],"created":[...]}` on the success path; refused path unchanged; `compare-and-skip` clause trued to compare `detail_jsonb` whole (subsumes the previous `->>'class'` disjunction); the "created set" derives from the arms newly minted this sweep, which the sweep primitive knows; mount_slug excluded from SET; `migration_time_act` INTEGER DEFAULT 1 never bumped.
  - `EnsureMarketKEK` (sibling arm at 316w) — extend the verdict return path so the arms-created list can be surfaced to `VerdictStatusForSweep`/`UpsertTransitVerdict` when the ergonomic created something new; both probes pass through to the verdict builder (no new types; no new interfaces).
  - `market_transit_backfill_test.go` and `transit_backfill_test.go` — venue rehearsal assertions for all six branches of arms/created; refusal class byte-identical; identical-second-sweep zero-write pin again at the new contract; `detail_jsonb->>'arms'` and `'created'` substring comparisons one byte-string at a time; `created` length is exactly the number of arms minted in the sweep.
  - Unit leg: `TestUpsertTransitVerdictArmsRecordPerArm` (table-driven, in-memory fake) pinning the six inputs; `TestCompareSkipFreezeWhenArmsUnchangedThreeSweeps` pinning compare-skip with frozen tickerless `checked_at`.
- Out of scope / non-goals:
  - No migration files; no `000057*.sql`; no edits to `000056_*` pair.
  - No changes to `PublicModels()` / `TenantModels()`; no changes to `package models`; no ERD.
  - No change to `cmd/admin/transit_backfill.go` flags, dispatch, help text, or output line format — output shape is a separate fold if the operator wants one.
  - No change to `marketWrapMarketKEKPath` / `catalog_admin_grpc.go`; wire contract untouched (see 316r); no re-target of `ExportMarketPubkey`.
  - No change to ADR-041c/041f acceptance state (user's alone); this ticket cites, never amends.
  - No AAD bytes anywhere on the RSA arm at any path (per 316w AC5; unchanged again here).
  - No pre-existing-reds fix; nothing in `vendor`/`node_modules`/`fmt` change here; the shared-tree fold remains foreign-lane.
  - No change to `sideEffects` of backfill … the verbs' `--dry-run` behaviour is byte-identical.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-18 | **Child ticket TKT-316x is this fold's home; 316w stays open-scope** | The user ruled (A): widen the ledger's success-path `detail_jsonb` to record the executed arm(s) and the ones created this sweep. Folding this into 316w would widen that ticket's pinned scope beyond its pre-flight, producing an arbitrary re-read pass; a clean child keeps 316w's A-floor intact and gives this fold its own pre-flight. | Fold into 316w as an AC extension (rejected by the user's explicit (A) ruling); new migration `000057` (rejected — no schema asked, no column added; the record lives in the JSONB we already have); distinct verdict class for pub arm (rejected — status must stay open to one closed set; the JSONB discriminates, the slot does not split) |
| 2026-11-18 | **Compare-skip clause trued from `detail_jsonb->>'class'` disjunction to whole-jsonb compare** | The previous clause (`... OR coalesce(detail_jsonb->>'class','') IS DISTINCT FROM coalesce(EXCLUDED.detail_jsonb->>'class','')`) admits no visibility into arm-set bytes; a pub arm created today, recorded in `arms`, would have been invisible to the compare — a second identical sweep would falsely return "zero writes" and a delayed `created` record would never land. Whole-jsonb `IS DISTINCT FROM` keeps the single, closed semantics in one clause with simpler truth table. | Two-disjunction compare (rejected — same outcome, wider code, two synthetic compares to maintain through review turns); arm-set comparison on substring basis (rejected — brittle against JSON key order; jsonb stores canonically so byte-ish compare is faithful) |
| 2026-11-18 | **`arms` not split from `class`; `created` is delta this sweep** | Splitting the class into two rows violates the 1:1 `UNIQUE (tenant_id)` slot and the `tenant_market` scope pin — the two ADR-041f/316s contracts this fold must not narrow. The right shape is two keys inside ONE jsonb cell: `arms` = what is now present; `created` = what THIS sweep minted (empty on no-op sweeps). The `class` key is preserved on refused rows only — success rows carry no class token. | Second row per arm (rejected — breaks 316s's 1:1 slot; creates append-style verdict rows); separate ledger table (rejected — scope explosion; never asked at 316s or 316x); full free-form detail JSONB (rejected — un-closed vocabulary breaks the closed checkable class discipline) |
| 2026-11-18 | **Zero migration; no models touch; no ERD** | User ruling already names "one contract additive only" and "no schema change." A column would force PublicModels() re-pin (17→18) and TenantModels() maybe — hostages to cross-lane scope. JSONB content additions obey the 000056 byte pinning under any re-audit. | `000057` column migration (rejected by user ruling); new model registration (rejected — same pinning hostage); keep NULL forever (rejected — that is the bug being fixed: the ledger carried no signal about arm class) |
| 2026-11-18 | **Verification at venue `:15432` carries over from 316s's proven test scaffolding** | The rehearsal at 314 (engine-arm, one-shot task) and 316s's `internal/backfill/market_transit_backfill_test.go` already prove the scratch-slug seeding, migration rehearsal, and 1:1 upsert pass there; extending the same fixtures (not a new test file) keeps the coverage story honest. | New test file per requirement (rejected — pre-existing scaffolding is sufficient and proven); live rehearsal via `:8200` (rejected — no dev Transit venue exists; fakes plus PG venue stand) |

## Implementation details

- **Upsert body vocabulary:** arms integer-safe as JSON string arrays; `created` derives from `marketTransit.EnsureMarketKEK`'s per-arm outcome only (present-now-vs-present-then). The sweep hands the per-arm status upward to the caller; the caller passes it to `UpsertTransitVerdict` as a typed param — never as an `interface{}` bag.
- **Compare-skip clause shape:** `WHERE public.market_transit_verdicts.status IS DISTINCT FROM EXCLUDED.status OR public.market_transit_verdicts.detail_jsonb IS DISTINCT FROM EXCLUDED.detail_jsonb` — that subsumes the previous `->>'class'` disjunction and admits zero second-sweep writes on identical slots. The previous `BETWEEN`-style check on `detail_jsonb->>'class'` is removed wholesale (one shape, never two).
- **`created` derivation:** when both arms are already present (verdict `provisioned`), `created=[]`. When AEAD is present but RSA is missing, the sweep rides EnsurePerPurposeKeys to create only the RSA arm; `created=["market-pub"]` — the backfill is arm-complete afterward; on a scratch fresh provision, `created=["market","market-pub"]` in AllPurposes order.
- **Sweep call-site:** ONE Transit write loop instead of two; the ergonomic ordering stays `market` then `market-pub`; the sweep does not interleave (deterministic output; easier assertions).
- **`NULL` scope:** refused arms never produce `arms`/`created` keys, only `class`. Any mixed write (refused on one arm, success on another) is a pre-existing failure — the whole sweep is a single transaction (`App.Transit` semantics from the 316s fold), never a partial; either an error class yields one refused row, or success yields one success row.

## Plan

1. Update `EnsureMarketKEK` to record per-arm presence before/after at the return surface.
2. Extend `UpsertTransitVerdict` and its SQL string (scope/`checked_at` untouched).
3. Update the venue rehearsal tests to pin the new arms/created vocabulary with byte-explicit expectations.
4. Run the focused venue-backlog sweep on `:15432` on scratch slugs.
5. QA gate (owner: testing + QA agents + team lead): coverage + static gate + team-lead code review, `A` floor.
6. Lead close-out (owner: team lead): handle AC ticks, Audit row, README/parent-map trues at the closure commit.

## Verification

```
cd apps/core && go build ./...                                                   -> exit 0
go vet ./...                                                                      -> exit 0
CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable go test ./internal/backfill/ ./internal/openbao/ -count=1 -> exit 0
go tool cover -func=coverage.out                                                  -> reviewer bounds the new arms comparator branch
node scripts/gate-doc-integrity.mjs                                               -> REGRESSION=0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Acceptance criteria

- [ ] **AC1 — Success row shape.** After the sweep on a scratch slug with both arms absent, `SELECT detail_jsonb FROM public.market_transit_verdicts WHERE tenant_id = ?;` returns `{"arms":["market","market-pub"],"created":["market","market-pub"]}` byte-identically (order preserved, no whitespace).
- [ ] **AC2 — Byte-frozen write grammar.** No other success-class row shape is emitted anywhere in this fold; a grep of the verb's writes at HEAD returns only the two vocabularies above; a venue-asserted write outside them refuses at pre-flight.
- [ ] **AC3 — Zero-write identical second sweep.** Immediate re-run of `transit-backfill --slug=<scratch>` emits ZERO writes (Assert via a per-table `SELECT count(*)` before/after; identical rows, identical `checked_at`).
- [ ] **AC4 — Arms created list is honest.** After step with RSA absent and AEAD present, `created` equals `["market-pub"]`; the `arms` list is exactly `["market","market-pub"]`.
- [ ] **AC5 — Unchanged when arms are unmoved.** With both arms present (repeat sweep), no write occurs and the existing row is byte-unchanged (`checked_at` untouched, `created=[]` once the arms have been recorded once).
- [ ] **AC6 — Compare-skip byte-unchanged for refused.** Refusal branch returns the exactly-recorded `{"class":"transit_unreachable"}`; nothing else from the arm line enters the row.
- [ ] **AC7 — No second arm of drift.** The sweep refused/failed arm is never silently recorded across writes; the row ends in one closed class only.
- [ ] **AC8 — Finals at close.** `go build` exit 0 · `go vet` exit 0 · venue `:15432` suite exit 0 (`go test ./internal/backfill/ ./internal/openbao/ -count=1`) · `gate-doc-integrity` exit 0 REGRESSION=0 · `Refs: TKT-316x` footer on every commit.

## Risks / open questions

- A success-row write where `arms` records the NEW arms (e.g., after a future `market-things` arm lands) — compares portably under the whole-jsonb clause; no brittle `->>'class'` outage.
- The `created` vocabulary honest-verdict depends on `EnsurePerPurposeKeys` making the right call for each arm exactly once; the venue legs drive exactly this behavior of the ergonomic and guard against double-calling it from the sweep.
- A future sweep that targets ONLY the AEAD arm (or ONLY the RSA arm) — no use case today; would require re-cutting this fold's `args.; the sweep is dual-arm by requirement, never single-arm. If that need appears, it rides its own dispatch ruling.
