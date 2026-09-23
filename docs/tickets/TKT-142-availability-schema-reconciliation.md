# Ticket: Availability schema reconciliation

- **Type:** feature
- **Tags:** database, backend, design
- **Status:** done (supervisor close-out 2026-09-23: 4/4 ACs checked with evidence, commit `324bf65`; timeout-default ruling explicitly carved out as pending business for TKT-149)
- **Responsible agent:** database-lead
- **Created:** 2026-09-22
- **Linked sessions:** `docs/sessions/2026-09-22.md`
- **Build:** TKT-149-availability-ddl-build (migration SQL, model sync, template entries)

## Goal

One normative availability/settings/policy schema exists for Phase 0, reconciling ADR-007 blocks +
overrides vs TKT-106h instants vs `provider_schedules` JSONB, with a migration path from each
shape and `org_id` resolved per ADR-007 appendix A5 (§7 DDL normative).

## Background / context

The ADR-007 audit (2026-09-22 session) data headline blocks Phase-0 as-built: availability,
settings, and policy DDL is absent from tenant schemas, and three shapes diverge — ADR-007 §1/§7
blocks + overrides, TKT-106h instant rows, `provider_schedules` JSONB. Precise F1–F5 fixes were
proposed with SQL in the audit slices. Co-owner: backend-lead (query/Temporal read paths).
Related: ADR-007 A5, TKT-103 (policy values engine), TKT-106h (factory refresh note in TKT-148).

## Scope

- In scope:
  - Three-way conformance matrix (ADR-007 §1 sketches vs §7 DDL vs 106h vs `provider_schedules`) with file:line evidence.
  - Chosen shape(s) + coexistence rule (what lives where, what is derived, what is forbidden to duplicate).
  - Migration requirements (tables/columns incl. `org_id` resolution) specified; SQL execution lives in TKT-149.
  - `model≡SQL` gate note (hand to TKT-148 for the sweep).
- Out of scope / non-goals:
  - Engine behavior changes (conflict detection, timers — untouched).
  - Policy _values_ (industry defaults live under TKT-103).

## Plan

1. Inventory the three shapes with file:line citations (ADR-007, 106h schema, `provider_schedules`).
2. Decide: single shape vs blocks+overrides canonical with the others derived/forbidden; record why.
3. Specify migration requirements (tables/columns incl. `org_id` resolution) per tenant-schema pattern (ADR-003) — SQL execution in TKT-149.
4. Record `model≡SQL` gate input for TKT-148; hand policy values to TKT-103.

## Conformance matrix (three shapes + repo reality, with file:line evidence)

Columns: **S1** = ADR-007 §1 sketches (illustrative); **S2** = ADR-007 §7 DDL (**normative** per appendix A5,
`docs/adr/ADR-007-booking-scheduling-engine.md:801-804`); **S3** = TKT-106h draft schema (reshaped 2026-09-22);
**R** = repo reality (`apps/core/internal/models/tenant.go`, `apps/core/migrations/000001_init.up.sql`).

| #   | Element                                  | S1 (§1 sketch)                                                                                                                      | S2 (§7 DDL, normative)                                                                                                                                                                                 | S3 (TKT-106h draft)                                                                                                                                | R (repo reality)                                                                                                                                                                                                                                                                                                   |
| --- | ---------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| M1  | `availability_blocks` table              | ADR-007:30-43, **with** `org_id TEXT NOT NULL` (:34)                                                                                | ADR-007:593-604, **no** `org_id`; `provider_id TEXT` (:595); `day_of_week` CHECK (:596)                                                                                                                | TKT-106h:56-69, **with** `org_id TEXT NOT NULL` (:59) — conflicts with S2; adds `CHECK (end_local > start_local)` (:63), `buffer CHECK >= 0` (:65) | ABSENT from `TenantModels()` (tenant.go:176-187) and from 000001 template (ends at org_settings, 000001:161-170)                                                                                                                                                                                                   |
| M2  | blocks index                             | — (no index in sketch)                                                                                                              | ADR-007:606 `(provider_id, is_active)`                                                                                                                                                                 | TKT-106h:70 same key                                                                                                                               | Absent (no table)                                                                                                                                                                                                                                                                                                  |
| M3  | `availability_overrides` table           | ADR-007:80-93, **with** `org_id` (:84); `start/end_local NOT NULL` yet commented "NULL means full-day" (:87-88, self-contradictory) | ADR-007:609-620, **no** `org_id`; `start/end_local` nullable (:614-615, NULL = full day)                                                                                                               | TKT-106h:72-83, no `org_id`; NULL times (:77-78)                                                                                                   | ABSENT from models + template (same evidence as M1)                                                                                                                                                                                                                                                                |
| M4  | overrides index                          | —                                                                                                                                   | ADR-007:622 `(provider_id, start_date, end_date)`                                                                                                                                                      | TKT-106h:84 same key                                                                                                                               | Absent (no table)                                                                                                                                                                                                                                                                                                  |
| M5  | `provider_settings` table                | Referenced ADR-007:67 (`slot_duration_minutes`, default 60)                                                                         | ADR-007:625-633: `provider_id TEXT PRIMARY KEY`; `slot_duration_minutes DEFAULT 60`; `booking_pending_timeout_minutes DEFAULT 15` (:628); `confirmation_timeout_hours DEFAULT 48`; `timezone NOT NULL` | Referenced TKT-106h:87 as "typed table, separate slice" (not defined there)                                                                        | ABSENT from models + template                                                                                                                                                                                                                                                                                      |
| M6  | `org_booking_policies` table             | Sketched as `org_settings` keys ADR-007:531-536                                                                                     | ADR-007:636-644: `org_id TEXT PRIMARY KEY`; refund-tier booleans; `no_show_grace_minutes DEFAULT 15`                                                                                                   | Out of scope in TKT-106h                                                                                                                           | ABSENT (only KV `org_settings` exists — see M8)                                                                                                                                                                                                                                                                    |
| M7  | `provider_schedules` JSONB (third shape) | Not in ADR-007 (never the write model)                                                                                              | Not in §7                                                                                                                                                                                              | Not in TKT-106h                                                                                                                                    | EXISTS in Bun only: tenant.go:141-156 (`weekly_schedule JSONB` :151, `provider_id UUID` :145, `valid_from/until` :152-153); referenced by `Provider.default_schedule_id` (tenant.go:106,120); registered in `TenantModels()` (tenant.go:183); **missing from 000001 template** — pre-existing drift per ADR-025:63 |
| M8  | `org_settings` KV                        | Sketched ADR-007:531-536 (policy keys)                                                                                              | Superseded by typed M6 (no KV in §7)                                                                                                                                                                   | —                                                                                                                                                  | EXISTS both sides: tenant.go:164-172 (`(org_id, key)` + `value JSONB`); template 000001:161-170 with `org_settings_org_idx` (:169-170)                                                                                                                                                                             |
| M9  | Timeout vocabulary                       | §2.4 ADR-007:184-191 (`org.booking_pending_timeout_minutes`, `platform.no_show_grace_minutes`)                                      | Columns M5/M6 (defaults 15 / 48 / 15)                                                                                                                                                                  | —                                                                                                                                                  | Absent (no tables)                                                                                                                                                                                                                                                                                                 |
| M10 | §8 industry profiles/defaults            | ADR-007:685-752                                                                                                                     | — (non-normative per A5, ADR-007:805; owned by TKT-103 engine)                                                                                                                                         | —                                                                                                                                                  | TKT-103 owns values (TKT-103:26-36); key vocabulary referenceable, values out of scope here                                                                                                                                                                                                                        |

Reading rules applied: S2 wins over S1 wherever they conflict (A5, ADR-007:803-804); S3's `:59 org_id`
loses to S2's no-`org_id` (this ticket rules it — decision row (b)); S3's NULL-override-times agrees with S2
against S1's self-contradictory NOT NULL/NULL comment; S3's extra CHECKs (:63, :65) are adoptable hardening,
recorded as requirements R1 (not new normative claims).

## Decision log (reasoning required)

| Date       | Decision                                                                                                                                                                                                                                                                                                                                                                 | Reasoning                                                                                                                                                                                                                                                                                                                                                                              | Alternatives rejected (and why)                                                                                                                                                                           |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as draft follow-up of ADR-007 audit; §7 DDL normative per appendix A5                                                                                                                                                                                                                                                                                                | Audit found DDL absent and shapes diverged; normativity ruling unblocks the choice without reopening the accepted decision                                                                                                                                                                                                                                                             | Reopening ADR-007 (rejected: verdict stands, deltas only)                                                                                                                                                 |
| 2026-09-23 | (a) Normative shape = §7 blocks+overrides; slots derived at query time, never stored; `provider_schedules` RETIRED via backfill-then-drop (incl `providers.default_schedule_id`); duplicate write models forbidden                                                                                                                                                       | §7 normative per A5 (ADR-007:801-804); blocks match provider mental model (ADR-007:45-50) and the 106h reshape rationale (TKT-106h:188); two write models for one fact guarantee divergence; JSONB weekly ranges cannot carry the per-day timezone/buffer/CHECK contracts the query path needs                                                                                         | Keep `provider_schedules` as legacy write path (rejected: dual-write divergence defeats the single-source rule); store generated slots (rejected: O(slots×weeks) storage + edit anomalies, ADR-007:45-50) |
| 2026-09-23 | (b) `org_id` DROPPED from `availability_blocks`/`availability_overrides` (no column); org scope resolves by joining `providers.org_id`                                                                                                                                                                                                                                   | A5 rules §7-no-`org_id` normative over §1 sketches (ADR-007:801-804) and over TKT-106h:59; the schema is already the tenant boundary (ADR-003) so per-row `org_id` would be a third scoping axis; `providers.org_id` NULL marks independents (tenant.go:113, 000001:139), giving the join a clean NULL semantic; per-row duplication risks block↔provider divergence with no FK story | Keep `org_id` with composite FK (rejected: extra column + index write cost and divergence surface for zero read gain — the `(provider_id, is_active)` index already scopes the hot path)                  |
| 2026-09-23 | (c) Booking/availability knobs live in typed tables (`provider_settings`, `org_booking_policies` per §7); `org_settings` KV kept for untyped overflow only, with a forbidden-duplicate rule (no key may shadow a typed column)                                                                                                                                           | Typed columns carry CHECK/DEFAULT/NOT NULL contracts (ADR-007:625-644) KV cannot express; KV stays because template+model already carry it (000001:161-170, tenant.go:164-172) and unknown future keys need a home; shadow keys would recreate the dual-write problem retired in (a)                                                                                                   | All-settings-in-KV (rejected: no constraint contracts, stringly-typed timeouts); delete `org_settings` outright (rejected: destroys existing rows' home, larger blast radius)                             |
| 2026-09-23 | (d) Timeout default left explicitly OPEN — Option A 15min (diagram §2.2, ADR-007:141; DDL DEFAULT 15, ADR-007:628) vs Option B 2h (transition table, ADR-007:169; workflow code, ADR-007:242,261). NOT decided here                                                                                                                                                      | The value seeds expiry-timer behavior; it needs backend-lead (Temporal read-path co-owner) + architect ruling with product input; deciding it here would repeat the self-contradiction this ticket reconciles                                                                                                                                                                          | Pick either value now (rejected: premature — TKT-149 carries the §7 literal until ruled)                                                                                                                  |
| 2026-09-23 | (e) `model≡SQL` gate input handed to TKT-148: type-inventory deltas (`provider_id` TEXT in §7 vs UUID in `ProviderSchedule`, tenant.go:145; `providers.id` UUID in model, tenant.go:111 vs TEXT PK in template, 000001:138; `day_of_week` SMALLINT; nullable override TIME; `org_booking_policies.org_id` TEXT PK; retirement removes the `provider_schedules` UUID ref) | TKT-148 owns the convergence rule and must apply it AFTER this shape lands (TKT-148:47); an explicit delta list stops the sweep re-litigating shape                                                                                                                                                                                                                                    | Converge types here (rejected: scope breach — TKT-148 owns the rule plus the 106h factory refresh note)                                                                                                   |
| 2026-09-23 | (f) Policy VALUES handed to TKT-103; §8 industry profiles non-normative; key vocabulary may be referenced, values are engine-owned                                                                                                                                                                                                                                       | A5 subordinates §8 to the TKT-103 vertical-policy engine (ADR-007:805); values are out of scope here (TKT-142 scope); `org_booking_policies` columns are the storage home TKT-103 writes through                                                                                                                                                                                       | Bake §8 defaults as seeds here (rejected: values churn belongs to the vertical-policy engine, not the schema ticket)                                                                                      |

## Migration requirements (specified here; SQL execution lives in TKT-149)

Go-first ordering per `docs/architecture/migration-policy.md` §1: Bun structs → register in
`TenantModels()` → template entries → `migrate diff` SQL → model + SQL in the same commit. No hand-written
SQL for dev; every migration carries WHY + `.down.sql` rollback. Per-tenant rollout via `EnsureTenantSchema`
(idempotent `IF NOT EXISTS`); expand → migrate → contract for the retirement.

- R1 `availability_blocks`: §7 DDL (ADR-007:593-606) **without** `org_id` (decision b); adopt TKT-106h
  hardening `CHECK (end_local > start_local)` (:63) and `CHECK (buffer_minutes >= 0)` (:65); index
  `(provider_id, is_active)` (:606).
- R2 `availability_overrides`: §7 DDL (ADR-007:609-622) **without** `org_id`; `start/end_local` nullable
  (NULL = full-day, S2+S3 agree); add `CHECK (end_date >= start_date)`; index
  `(provider_id, start_date, end_date)` (:622); `reason TEXT`, never exposed to consumers (TKT-106h:87).
- R3 `provider_settings`: §7 DDL (ADR-007:625-633) verbatim (`provider_id TEXT PRIMARY KEY`,
  `slot_duration_minutes DEFAULT 60`, `booking_pending_timeout_minutes DEFAULT 15` as the §7 literal pending
  decision (d), `confirmation_timeout_hours DEFAULT 48`, `timezone NOT NULL`).
- R4 `org_booking_policies`: §7 DDL (ADR-007:636-644) verbatim (`org_id TEXT PRIMARY KEY`, refund-tier
  booleans, `no_show_grace_minutes DEFAULT 15`). Value seeding stays in TKT-103 (decision f).
- R5 `provider_schedules` retirement (decision a): expand (R1–R4 land) → backfill one block per
  `weekly_schedule` JSONB entry preserving `valid_from/until` as override/date bounds → contract (drop table +
  `providers.default_schedule_id` + Bun model + `TenantModels()` deregistration, model + SQL same commit).
  Existing rows are preserved via backfill, never silently dropped.
- R6 `org_settings` KV (decision c): table kept as-is (000001:161-170); TKT-149 migrates any keys colliding
  with R3/R4 columns into typed rows, then enforces the forbidden-duplicate rule at the access layer.
- R7 Type convergence is TKT-148's gate (decision e); TKT-149 must not invent a competing type rule —
  `provider_id TEXT` per S2 until TKT-148 rules.
- R8 No engine behavior change: conflict detection, timers, workflow code untouched; no policy-values seeding.

## Acceptance criteria

- [x] Conformance matrix covers all three shapes with file:line refs. (Matrix M1–M10 + reading rules, lines 49–65.)
- [x] One normative shape + coexistence rule recorded; `org_id` resolved consistent with A5. (Decision rows (a)–(b), lines 72–73.)
- [x] Migration requirements specified; SQL execution tracked in TKT-149. (Requirements R1–R8, lines 86–105; build link, line 9.)
- [x] No engine behavior change (design doc only; no schema/migration diff here). (R8, line 105; V8 git-status evidence, lines 136–137.)

## Verification

- V1 §7 DDL re-read: `docs/adr/ADR-007-booking-scheduling-engine.md:587-645` (four tables + two indexes).
- V2 A5 normativity re-read: ADR-007:801-820 (S2-wins rule :803-804; ruled-outstanding list :815-820
  routes timeout + timer-home + shape→this-ticket).
- V3 TKT-106h schema re-read: `docs/tickets/TKT-106h-search-db-schema.md:53-87` + reshape decision `:188`
  (`org_id TEXT` present at :59 — confirmed conflicting with S2, ruled in decision b).
- V4 Repo reality re-read: `apps/core/internal/models/tenant.go:108-187` (no availability models in
  `TenantModels()` :176-187; `Provider.org_id` nullzero :113; `ProviderSchedule` :141-156;
  `OrgSetting` KV :164-172) and `apps/core/migrations/000001_init.up.sql:87-170` (template ends at
  `org_settings`; no availability tables; no `provider_schedules`; `providers.id TEXT PK` :138 vs model
  UUID :111 drift noted for TKT-148).
- V5 Birth inventory re-read: `docs/adr/ADR-025-tenant-isolated-identity.md:53-71`
  (`provider_schedules` Bun-only drift :63; availability attaches later via own tickets :71).
- V6 TKT-103 scope re-read: `docs/tickets/TKT-103-vertical-policy-approval.md:26-36` (values engine in
  scope there, out here).
- V7 F1–F5: the audit slice SQL text is not preserved in the tree — the session record
  (`docs/sessions/2026-09-22.md:264-272`) carries only the data headline + the F1–F5 reference. Re-verified
  each headline claim against the current tree instead: availability/settings/policy DDL absent (V4);
  `provider_schedules`/template drift (V4/V5); no double-booking constraint (no `slots` table anywhere;
  `bookings` provider index non-unique, 000001:107-112); `org_id` normativity (V2); status-enum divergence
  noted as out of this ticket's scope (owned by the booking-lifecycle slices).
- V8 No schema/migration diff here: only this ticket file touched (design-only); `git status` shows no
  model, migration, template, ADR, or other-ticket changes.

## Risks / open questions

- Tenant-schema migration blast radius (per-tenant DDL rollout needs a runbook).
- TKT-106h is still draft — its shape may churn under this ticket; sequence the handshake.
- F1–F5 audit SQL needs re-verification against current tree before merge.
- Timeout-default ruling (decision d) must land before TKT-149 seeds anything beyond the §7 literal —
  owner: architect + backend-lead.
- TKT-106h is still draft — its `:59 org_id` line must be reconciled to the decision-(b) drop on handshake;
  sequence via TKT-148's factory refresh note, not by editing TKT-106h here.

## Feature group / related tickets (addendum 2026-09-23, supervisor, user-directed — link map only, no content changes)

Statuses live in `docs/tickets/README.md`; roles below are why each ticket relates to TKT-142.

- **Design siblings (142 family — each specifies, its Build executes):**
  - `TKT-143-booking-audit-emitters.md` — booking-lifecycle audit emitters → Build `TKT-150`.
  - `TKT-144-booking-notification-channel.md` — notification channel → Build `TKT-151`.
  - `TKT-145-booking-config-authz.md` — config authZ → Build `TKT-152`.
  - `TKT-146-booking-retention-matrix.md` — retention matrix, design-only, no build (Phase-0).
  - `TKT-147-availability-query-hardening.md` — query hardening → Build `TKT-153`.
  - `TKT-148-pk-type-template-sweep.md` — PK-type + template sync (carries the 106h factory refresh note + this ticket's decision-(e) type deltas) → Build `TKT-154`.
- **Build tickets:**
  - `TKT-149-availability-ddl-build.md` — THIS ticket's build (R1–R8 SQL + model sync; gated on the timeout-default ruling for seeds beyond the §7 literal).
  - `TKT-150-audit-emitter-wiring.md`, `TKT-151-notification-transport-build.md`, `TKT-152-config-authz-enforcement.md`, `TKT-153-query-hardening-build.md`, `TKT-154-pk-sweep-execution.md` — sibling builds (143/144/145/147/148).
- **Upstream / inputs:**
  - `ADR-007-booking-scheduling-engine.md` — parent architecture (§7 DDL normative per A5; this ticket reconciles its shapes).
  - `TKT-106h-search-db-schema.md` — draft schema reshaped here (S3); handshake on `org_id` drop via TKT-148.
  - `TKT-106c-availability-search-engine.md` — slot matching consumes these tables (slots derived at query time per decision (a)).
  - `TKT-103-vertical-policy-approval.md` — values engine; writes through `org_booking_policies` (decision (f)).
  - `TKT-125-l1-client-root-key-booking-pii.md` Phase 0 — scheduling-engine foundation is the prerequisite booking flow.
- **Downstream / consumers:**
  - `TKT-155-client-surface.md` (+ `155a–d`) — provider console / consumer UX consume engine + availability contracts.
  - `TKT-157-multiparty-ready-schema-seams.md` — schema seams sequenced with TKT-149.
  - `TKT-158-booking-reschedule.md` — reschedule, last engine phase (moves rows in these tables).
