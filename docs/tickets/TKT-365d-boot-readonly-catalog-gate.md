<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-365d — Boot-time read-only catalogue gate + migration-provisioned manifest carrier (ADR-012d D-4 / D-14)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database, security
- **Status:** open
- **Responsible agent:** backend-dev (implementer; manifest carrier if DB-backed — with database-lead) — dispatch pointer moves at dispatch
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-15); (pending) backend-dev (implementation); (pending) database-lead (manifest carrier migration/schema, if DB-backed); (pending) backend-testing (testing); (pending) security (fail-closed review); (pending) QA (static gate); (pending) backend-lead (code review, A floor); (pending) backend-lead (closer)
- **Created:** 2026-11-15
- **Parent:** [TKT-365 — platform Stripe catalogue family](TKT-365-platform-stripe-catalog-family.md) — family framing, DAG, NOT-cut list live there
- **Linked sessions:** `docs/sessions/2026-11-15.md`
- **Linked ADR:** [ADR-012d — platform Stripe catalogue and its provisioning](../adr/ADR-012d-platform-stripe-catalog-provisioning.md) (**accepted** 2026-11-15, `a609c7a56`) — D4 (boot-time read-only verification, or refusal), D5 (verdict TTL interplay), D-14 (manifest carrier pin), Enforcement surfaces (boot/readiness row), and the database-lead advisory (sentinel/unverified migration-provisioned manifest; `UNIQUE(plan_key)` + TTL index; never `tenant_template`). [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) (accepted) — D7 (resolution boundary). [TKT-365b](TKT-365b-plan-registry-public-plans.md) (registry substrate) · [TKT-365c](TKT-365c-deploy-time-stripe-provisioner.md) (writes the manifest).
- **Depends on:** TKT-365b (registry rows); parallel with TKT-365c (this ticket owns the carrier; 365c builds against the seam). **No dispatch until the user rules it.**

> **Priority justification (P3).** Enabling work on an accepted decision; the gate is the fail-closed floor under the money gate — without it the catalogue would serve on "migration green" alone; nothing is broken at HEAD (the catalogue is honestly unbuilt), hence not P1/P2; the money gate waits on it, hence P3.

## Goal

App boot/readiness performs **read-only verification against a migration-provisioned digest manifest** (or equivalent provisioner-written presence signals) and nothing else: **no Stripe network I/O at all**, no writes, no `price_present` flips, no Price browsing. The `/readyz` probe-set gains a readiness-class checker at the existing `handleReadinessWithCheckers` + `DefaultCheckers` seam (`apps/core/internal/server/handlers.go` · `health.go`) that fails — and readiness refuses, while the confirm seam independently refuses checkout — for every plan whose artefact is absent, mismatched, or undecidable from the manifest: all-or-nothing zero-state refusal (provisioner red ⇒ readiness red ⇒ plans unsellable). Migration-provisioned manifest rows ship **sentinel/unverified** — never a verified digest; only the provisioner (365c) ever persists a verified digest. A boot that cannot read the manifest refuses.

## Background / context

**Why now.** ADR-012d D4 exists because every alternative drifts green: boot-time create/ensure (N-replica race), warn-and-serve, best-effort verify, "the migration was green". D4 is the pin that makes "migration green + provisioner red" a non-event for users: the app simply does not serve. At HEAD `/readyz` gates nothing — `handleReadinessWithCheckers` (`handlers.go:34-70` — wrapper `handleReadiness` at `:34`, the probe function at `:42`) renders the `DefaultCheckers` set (`health.go`) and **no catalogue checker exists** (ADR-012d C17/Enforcement row: "not built"). This ticket builds it.

**The manifest (D-14) is the carrier both halves of D4 read.** It is written **only** by migration (sentinel/unverified) or by the provisioner (verified digest) — **never by the app**. Per the database-lead review advisory: the migration-provisioned shape is sentinel-class (e.g. an unverified marker the gate reads as not-ready), `UNIQUE(plan_key)`, plus a TTL index relationship to the reconciler verdict carrier (365c); never `tenant_template`; never a price cell. The carrier **type** (table vs artifact) is **not-decided** — shared row with TKT-365c's not-decided #3; if this ticket lands the carrier, it lands under the same pins and records them here; if 365c lands it first, this ticket adopts it by reference and never re-migrates.

**`/readyz` never gates checkout by itself.** Confirmation and admission discipline stays at the confirm seam (ADR-012a D5/D6/D7; ADR-012d D7). This gate is **necessary, not sufficient**: it proves the manifest says verified+fresh (or refuses); the confirm seam independently re-checks at attach/swap time. A green `/readyz` grants nothing; a red `/readyz` refuses checkout wholesale.

**Verdict TTL interplay (D5).** The reconciler's verdict carrier carries a TTL; a stale worker is not a green worker. The gate reads the verdict freshness alongside the manifest (or a single joined view, as built); a lapsed TTL is a fail-closed condition for new confirms, not an all-clear.

## Scope

- In scope:
  - **Manifest carrier (D-14; if DB-backed)** — Bun model + hand-reviewed migration pair (Go-first chain; number measured at build HEAD — `000051`-class is next-free at cut HEAD `429964290`, never inherited from any stale record; same commit) in `public.schema_migrations`-class hygiene; the model is registered in `PublicModels()` in the same commit as the model and the pair (migration-policy stage 2; the `000050_plan_registry` precedent); `up.sql` carries a `WHY` header comment (migration-policy §1); the hand-reviewed pair is lawful per the no-`diff` exception (`migrate` has no `diff` subcommand at HEAD — ADR-012d C12); the venue is pgtest **15432** only — a disposable per-package scratch database, dropped after the proof; never 5432, never the shared `csprngtest` db; the down-file is `DROP TABLE IF EXISTS`-class; the sanctioned invocation as measured at build HEAD — subcommands exactly `up`|`down`|`fresh`|`status`|`one`|`up-to` (`apps/core/cmd/migrate/main.go:45-71`, measured pass 1), the closest sanctioned form `go run ./cmd/migrate up-to <NNNNNN_name>` against the scratch database — no `diff` exists; shape: one row per seeded plan key; columns exactly what verification needs (`plan_key` UNIQUE NOT NULL · digest `TEXT` · `verified_at` TIMESTAMPTZ NULL · sentinel/unverified marker (e.g. `status='unverified'` or NULL digest — exact cell shape pinned at build with database-lead) · TTL/expiry class as ruled for the verdict interplay) — **no price, no artefact id required to be human-readable in cleartext beyond what the digest/manifest lawfully needs, no `tenant_template`, no `tenant_id`, no RLS** (platform-global, N/A).
  - **Zero app-side writes** — the app reads the manifest/verdict; it never creates/updates/repairs carrier rows (the provisioner owns writes; migration owns the sentinel shape).
  - **Boot gate checker** — a new `HealthChecker` in the `DefaultCheckers` set (exact name at dispatch, e.g. `planCatalogChecker`) contributing to `/readyz` exactly like the existing class: green only when every seeded, non-retired key's manifest row is verified+fresh; else not-ready with class-only names (`catalog_artifact_absent` / `catalog_artifact_mismatch` / `catalog_undecidable`-class).
  - **Shared read seam** — `ManifestReader` **as landed at HEAD** (`apps/core/internal/catalogprovision/manifest.go` — `ListManifest(ctx) ([]ManifestEntry, error)`; list-all; value-free `ManifestEntry`, never raw ObjectIDs); adopted by reference at dispatch; never re-declared here, **never narrowed to by-key**. If 365c's carrier lands by dispatch, adopt and re-migrate NEVER; if not, this ticket proposes the same shape — pick at build, review-caught drift otherwise. **Shared-carrier interlock (cross-checked at pass-1, HEAD `429964290`):** the concrete DB-backed migration pair exists nowhere at HEAD (365c landed seam-only); whichever lane dispatches the pair first defines it; the pair number is measured at build HEAD — never inherited from 365c's stale "000050" record (which names the class only); `000051`-class is next-free at this HEAD (`000050_plan_registry` landed with TKT-365b); no second schema ever.
  - **TTL lapse handling** — expired verdict/manifest freshness ⇒ unsellable (never grace-period optimism); hermetic clock fixtures prove it.
  - **All-or-nothing** — one red key ⇒ platform readiness red (the deployment is not serving the catalogue; partial service is not offered); per D4.
  - **Zero network / zero Stripe** — the boot path imports nothing that can dial Stripe; suite asserts it (import-graph or construction-guard test).
  - **Zero writes from boot** — suite asserts no carrier INSERT/UPDATE/DELETE from the checker path (fake store records writes; expectation: none).
  - **No price_present flip** — the gate never writes `public.plans`.
  - **Error/refusal output discipline** — class-only tokens; never values, ids, amounts (D10); the HTTP body carries the class token only (as rendered by `makeResult` into `probeResult.Error`, `handlers.go:295-305`); logs carry the class and the plan_key (opaque) only — AC6's red keys appear in logs as class+`plan_key` only, never in the body.
  - **`/readyz` semantics documentation** — the ops/runbook note (docs touched same commit) stating the gate is necessary-not-sufficient; the confirm seam remains the checkout authority.
- Out of scope / non-goals:
  - **Any Stripe I/O** — none; the boot path never dials Stripe.
  - **The provisioner, the reconciler, digest computation** (365c); the confirm seam and its refusal classes (TKT-316h/316g lane, ADR-012a D8); TKT-365b's registry DDL; TKT-365e's change path; TKT-365a.
  - **Per-plan checkout gating from `/readyz` alone** — forbidden by ADR-012d D7.
  - **A "grace period", "warn mode", or rollout flag** — none exists; fail-closed is the whole design (ADR-012d rejected "verify later" and "warn and serve").
  - **Writing carrier rows from the app path** — ever.
  - **Editing `DefaultCheckers` behaviour for pre-existing checkers** — the catalogue checker is additive; existing probes unchanged.
  - **Ops dashboards/alerting** — the alert path is 365c's (named owner there) or the deploy lane's; not this ticket's to mint.
  - **`apps/web`/`apps/admin`/`apps/ops` changes.**

<!-- SCOPE BOUNDARY RULE satisfied: consumed interfaces — 365b's registry (owner 365b; read-only), 365c's manifest writer + verdict carrier (owner 365c; this ticket reads), the readiness seam (owner: `internal/server` house code; additive only). Produced — the readiness checker + the read seam; checkout authority remains with the confirm lane. -->

## Implementation details

- **Checker shape (pinned):** `planCatalogChecker{ store ManifestReader, now func() time.Time }` implementing the house `HealthChecker` port **unchanged** (`apps/core/internal/server/checker.go:26-34` — `Name() string` + `Check(ctx context.Context) error`; nil = healthy). No `HealthResult` type exists and none is minted by this ticket. `now func() time.Time` is injected for hermetic clock fixtures (the envelope stays house). `Check(ctx)` returns `nil` only when, for every `public.plans` key with `status='active'`, a manifest row exists with non-sentinel digest + `verified_at` within TTL (+ verdict fresh if the join is ruled); otherwise it returns a class-only error token from the closed vocabulary (`catalog_artifact_absent` / `catalog_artifact_mismatch` (verdict-carrier-only; never from this checker, which performs no re-verify) / `catalog_undecidable`), carrying NO key names, NO values, NO amounts. **The refusal-class vocabulary is reused verbatim from this ticket's existing pin ("Refusal classes", below) — no new token, struct, or `HealthResult` is minted; AC2's suite scan enforces body hygiene.** `makeResult` (`handlers.go:295-305`) renders the class token into `probeResult.Error` unchanged — the unauthenticated body's services cell names the class only; this ticket does NOT add a new envelope field, does NOT rewrite the generic rendering, does NOT touch pre-existing probes' output.
- **Refusal classes (verbatim vocabulary):** `catalog_artifact_absent` (no row / sentinel) · `catalog_artifact_mismatch` (digest mismatch at a later read — only if the gate re-verifies, which it does NOT — mismatch reaches the gate via the verdict carrier or manifest staleness; the gate stays a manifest read; **unreachable from this gate by construction (the checker never re-verifies) and exists for the verdict join only**) · `catalog_undecidable` (read error, unknown class). **Class-only; never values.**
- **Sentinel semantics.** The migration-provisioned manifest (whether landed here or in 365c) ships rows with NULL/sentinel digest; the checker treats sentinel as absent; **only** 365c writes a real digest; there is no path from this checker to a flip.
- **Read pattern.** Single indexed read (or small join) per `/readyz` evaluation — readiness must stay cheap and must never touch Stripe; if the store is unreachable, **refuse** (never serve on error).
- **Migration pair (if the carrier lands here):** hand-reviewed up/down; Go-first chain; seed = exactly `pro`, `scale`, `enterprise-monthly`, `enterprise-annual` as **sentinel rows** (`status='unverified'`-class — the byte-mirror of the `000050` closed-token posture with DEFAULT `'active'` at-registry; final cell shape co-decided with database-lead at dispatch, per Verify #3); `INSERT … ON CONFLICT (plan_key) DO NOTHING`; any future deferral of the seed requires a dated decision-log row superseding this pin; the advisory (ADR-012d, database-lead ACCEPT, 365c design-pass rows) binds: sentinel/unverified only; never verified; never `tenant_template`; never any price cell. DDL in the same commit as the model; `schema-erd.md` same commit; **never `tenant_template`**; no amount cells.
- **House-test pattern:** `handlers_test.go` exercises readiness with injected fake checkers; this ticket adds its fixtures there (hermetic store fake); `TestDefaultCheckersNames`-class tests updated to include the new checker — additive, existing names preserved.
- **Wire/output:** no proto change; `/readyz` body stays the house envelope; the refusal content stays inside logs/audit as class-only; the HTTP surface carries the existing house envelope unchanged — class-only `services.<name>.error`; no new envelope field; no generic-response rewrite; `handlers.go` behavioural change outside the additive checker is FORBIDDEN (AC10 holds byte-identical for existing probes).
- **Runbook note:** one appended section in the relevant ops doc (named at dispatch; `docs/architecture/` or ops runbook) pinning "readyz green ≠ checkout allowed — the confirm seam decides; readyz red = plans unsellable now".

## Plan

1. Dispatch ruling intake: carrier placement (here vs 365c-first), shape pins with database-lead (if DB-backed), checker naming — dated decision-log rows.
2. If carrier is DB-backed and unlanded: model + hand-reviewed pair + sentinel seed + ERD refresh, same commit; disposable pgtest (15432) up/down/idempotence proof; never 5432.
3. Implement `ManifestReader` + checker; hermetic fixtures: fresh-verified (green), sentinel (refuse), absent (refuse), stale TTL (refuse), store error (refuse), one-red-key (platform red), zero writes asserted.
4. Wire into `DefaultCheckers`; update ordering/names tests; run existing readiness suite (`go test ./internal/server/ -count=1`).
5. Docs: runbook section + any table-schemas/ERD cells the carrier owes (same commit as the carrier).
6. QA gate (owner: testing + QA agents + team lead): scoped suite + coverage (≥60% new logic); `go vet ./...`; staticcheck SA1019; **team lead code review** — seven criteria, `A` floor; **security fail-closed pass** (the gate's whole point) before close.
7. Lead close-out (owner: team lead): ACs ticked with evidence, SHAs in `## Audit`, `Status` flip in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-15 | **Cut as TKT-365d under the TKT-365 family; draft only; no dispatch** | User's 2026-11-15 regroup ruling; ADR-012d acceptance opens no lane; boot gate is D-4's row; the manifest carrier is D-14's row; both land only under dispatch. | Standalone cut (rejected by regroup); folding into 365c (rejected: the carrier needs its own migration-chain review and its own close bar; folding would blur database-lead's half); folding into 365b (rejected: 365b is value-free registry; the manifest is a verification carrier with a TTL relationship — different lifecycle). |
| 2026-11-15 | **All-or-nothing zero-state refusal: any active key red ⇒ platform `/readyz` red** | ADR-012d D4 pins it; partial service of a catalogue whose other keys are unverified sells chargeability the deployment cannot honour; fail-closed is the whole point of the lane. | Per-key green/red mixed readiness (rejected: still serves the red keys' shop window); warn-and-serve (rejected: report-only monitoring is a named rejected alternative). |
| 2026-11-15 | **Sentinel-unverified migration-provisioned manifest; only the provisioner writes verified digests; the app never writes** | database-lead's ACCEPT advisory adopted; a static seed truth would sell chargeability never verified (ADR-012d D2/D3); the app write path would reopen per-replica mutation. | Seed `verified` rows (rejected); app-side "self-heal" writes (rejected); lazy manifest creation at first read (rejected: absence must mean refuse). |
| 2026-11-15 | **`/readyz` is necessary, never sufficient; checkout authority stays at the confirm seam** | ADR-012d D7 + ADR-012a D5/D6: admission reads tenant record → catalog → keyset with zero Stripe joins; the readiness gate is a global pre-filter, never a sale grant; this ticket wires no checkout path. | Gating checkout from readiness (rejected: bypasses the confirm seam's metadata sanity check); leaving readiness informational (rejected: it must refuse deploys). |
| 2026-11-15 | **TTL lapse ⇒ unsellable; no grace period, no warn mode** | ADR-012d D5: "a stale worker is not a green worker"; "unverifiable ⇒ unsellable"; the default state of the world is closed. | Stale-tolerance window (rejected: re-opens the silent-failure class); pager-only alerting without readiness impact (rejected: report-only). |
| 2026-11-15 | **Carrier type (table vs artifact) and version token are shared not-decided rows, co-owned with TKT-365c; whoever lands first defines by reference** | The two tickets interlock on the manifest; two schemas for one carrier is the failure mode; recording the decision in both tickets prevents fork drift. | This ticket unilaterally pinning `table` (rejected: the brief's not-decided list; database-lead co-owns the shape); leaving the interlock implicit (rejected: silent forking). |
| 2026-11-15 | **Class-only refusals; never values/ids/amounts in logs, audit, or responses (D10)** | The gate is on the request path of every readiness evaluation; leaking artefact ids or values there would violate the mask-only discipline corpus-wide. | Verbose debug output behind a flag (rejected: the flag would ship to prod eventually; D10 names no such carve-out). |
| 2026-11-16 | **PROMOTION — both halves ACCEPT at the same HEAD (`0bf5f866677bde0455c00f75234b6efb82b6c0f6`); the standing draft→open auto-flip fires** | `backend-lead` ACCEPT A− (all three pass-1 blockers and four should-fixes cleared; decision log byte-identical; one non-blocking PROPAGATE trio O1–O3 for the dispatch fold); `database-lead` ACCEPT B+ (both blockers cleared; migration cells pinned; pgtest-15432-only; seed pinned; four non-blocking niceties — `schema_migrations` shape, deferral clause in AC11, fresh re-probe wording, interlock citation freshness — recorded for the dispatch fold). README index and the family map flip in the same commit. Dispatch remains the user's explicit ruling; ACs stay unticked; no build is implied by the flip. | Dispatch-without-user-ruling (rejected — user's act alone); promotion without both-halves ACCEPT at one HEAD (rejected — both cited the same HEAD). |

## Acceptance criteria

- [ ] **AC1 — Hermetic green path.** Pass bar: fixture with all active keys verified+fresh ⇒ `/readyz` 200; suite output pasted.
- [ ] **AC2 — Sentinel refuses.** Pass bar: migration-provisioned sentinel fixture ⇒ `/readyz` not-ready; refusal class `catalog_artifact_absent`-class (or the recorded sentinel mapping); response body carries no value/id/amount strings (suite scan).
- [ ] **AC3 — Absent row refuses.** Pass bar: fixture with a deleted/missing manifest row ⇒ not-ready; class-only naming.
- [ ] **AC4 — Stale TTL refuses.** Pass bar: fixture with `verified_at`/verdict older than TTL (clock-injected) ⇒ not-ready; no grace state exists (suite asserts no "warn" class anywhere in the checker).
- [ ] **AC5 — Store error refuses.** Pass bar: fixture with store read failing ⇒ not-ready (never served); class `catalog_undecidable`.
- [ ] **AC6 — One red key ⇒ platform red.** Pass bar: fixture with k-of-n keys unverified ⇒ platform not-ready; the red key set reported as opaque keys only.
- [ ] **AC7 — Zero writes from boot.** Pass bar: fake store records zero INSERT/UPDATE/DELETE during any checker evaluation (including error fixtures); suite assertion pasted.
- [ ] **AC8 — Zero Stripe reachability.** Pass bar: import-graph test (or construction guard) proves no Stripe-importing package reachable from the readiness path; `grep -n 'stripe' apps/core/internal/server/health.go apps/core/internal/server/handlers.go` ⇒ zero hits (or only comments).
- [ ] **AC9 — price_present untouched.** Pass bar: suite asserts zero `public.plans` writes from the checker path; `git diff` shows no `price_present` mutation outside 365c.
- [ ] **AC10 — Additive checker.** Pass bar: existing `TestDefaultCheckersNames`-class tests pass with the new checker appended; no existing probe renamed/reordered (diff review of `health.go`).
- [ ] **AC11 — Carrier migration hygiene (if DB-backed).** Pass bar: hand-reviewed pair; Bun model registered in `PublicModels()` in the same commit as the model and the pair (migration-policy stage 2; the `000050_plan_registry` precedent); `up.sql` carries a `WHY` header comment (migration-policy §1); the hand-reviewed pair is lawful per the no-`diff` exception (`migrate` has no `diff` subcommand at HEAD); seed = exactly `pro`, `scale`, `enterprise-monthly`, `enterprise-annual` as sentinel rows via `INSERT … ON CONFLICT (plan_key) DO NOTHING`; pair number measured at build HEAD (never inherited from a stale record); `UNIQUE(plan_key)`; pgtest **15432** only — disposable per-package scratch database, dropped after the proof; **never 5432, never the shared `csprngtest` db**; up/down/idempotence proof pasted; down-file `DROP TABLE IF EXISTS`; the sanctioned invocation as measured at build HEAD — subcommands exactly `up`|`down`|`fresh`|`status`|`one`|`up-to` (`apps/core/cmd/migrate/main.go:45-71`), the closest sanctioned form `go run ./cmd/migrate up-to <NNNNNN_name>` against the scratch database — no `diff` exists; `schema-erd.md`/`table-schemas.md` same-commit; zero `tenant_template`; zero price cells.
- [ ] **AC12 — Confirm-seam boundary documented.** Pass bar: runbook note appended stating `/readyz` green ≠ checkout allowed; the confirm seam is the authority; red `/readyz` = plans unsellable.
- [ ] **AC13 — Gates exit 0** (doc-integrity; uniqueness; scope-clarity `--staged`; `go vet`; staticcheck SA1019 on touched paths; coverage ≥60% new logic). Pasted.
- [ ] **AC14 — Honesty bars held.** Status stays `draft` until user dispatch + pre-flight; no AC ticked at cut; no checkout/attach code path touched; `apps/web` untouched; no new audit class minted.

## AC waivers

None — draft ticket; no AC is ticked.

## Verify at dispatch (all `verify`-tagged — never asserted)

1. HEAD drift — `health.go`/`handlers.go`/`handlers_test.go`/`health_test.go` anchors re-measured; the `HealthChecker` name and `DefaultCheckers` order at dispatch; readiness anchors as re-measured pass 1 — wrapper `handleReadiness` at `handlers.go:34`, `handleReadinessWithCheckers` at `handlers.go:42-70` (`makeResult` at `:295-305`); the stale cut-time `:31-42` cite is superseded by this row.
2. Carrier placement — did 365c land its carrier first? Adopt by reference (no second schema) or land here per its pins; decision recorded in both tickets' logs at that moment.
3. Sentinel cell shape — `status`-class vs NULL-digest-class; pinned with database-lead at dispatch.
4. TTL join shape — verdict read as part of the same store query vs separate read; pick at build, review-caught drift otherwise.
5. Exact checker name (`planCatalogChecker`-class, named at dispatch) + where the `/readyz`-vs-checkout runbook note lands (`deploy`/ops doc path) — named at dispatch. Mismatch fixture bars for AC6: red keys appear in logs as class+`plan_key` only; the body carries the class token only.
6. Whether the readiness envelope needs a new error class *constant* (it does not mint one silently — if a class constant is needed, it rides this build's review + ruling per D10).
7. pgtest 15432 availability for AC11 (if DB-backed); if down, AC11 records venue-not-run with probe output — never improvised.
8. Whether `apps/core/internal/server` has a lint/CI fence listing allowed imports for the readiness path (if so, extend it with the catalogue checker's allowed set only).
9. Production wiring — how the `ManifestReader` reaches `DefaultCheckers`/`Deps.Checkers` at process start (via a `cfg.DatabaseURL`-built store inside `Run`/`RunWithDeps`, or an explicit `Deps.Checkers` dependency; never from a request path — at HEAD `server.go`, `Deps.Checkers` (`[]HealthChecker`, nil selects `DefaultCheckers(cfg)`) is the seam; the store must bind at process start).

## Verification

Owed at close; nothing has been run yet (draft — no implementation exists). Commands owed, in gate order: `go test ./internal/server/ -count=1` (+ fixtures); coverage ≥60% on new logic; `go vet ./...`; staticcheck SA1019; doc-integrity; uniqueness; scope-clarity (staged). Evidence pastes here and in `## Audit`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | QA gate: `go test ./internal/server/ -count=1` + fixtures | owed at dispatch |
| (pending) | (pending) | Static gate: `go vet ./...` + staticcheck SA1019 | owed at dispatch |
| (pending) | (pending) | **Code review (QA stage) — grade pending** | owed; `A` floor; team lead only |
| (pending) | (pending) | **Security fail-closed pass** | owed; the gate is the control |
| (pending) | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | owed; exit 0 |
| (pending) | (pending) | Close verdict + commits | owed; `Status` flips only in the close commit |

## Files touched (TKT-365d)

| File | Change | Commit |
| ---- | ------ | ------ |
| `apps/core/internal/server/health.go` | `DefaultCheckers` gains the catalogue checker (additive) | pending |
| `apps/core/internal/server/handlers.go` (if needed) | no behavioural change expected; confirm additive-only | pending |
| `apps/core/internal/server/*_test.go` | checker fixtures | pending |
| manifest carrier migration pair + model (if DB-backed and unlanded) | Go-first chain; sentinel seed | pending (conditional) |
| runbook/ops doc note | necessary-not-sufficient pin | pending |
| this file + `docs/tickets/README.md` + session log | lifecycle rows per gate | as landed |

## Risks / open questions

- **R1 — Carrier fork.** 365c proposing a different carrier shape after 365d lands (or vice versa) — interlock pinned in both tickets; first-to-land wins; drift caught at review. Measured at pass-1 (HEAD `429964290`): the concrete pair exists nowhere at HEAD (365c landed seam-only); whichever lane dispatches the pair first defines it; the number is measured at build HEAD (`000051`-class next-free at this HEAD); no second schema ever.
- **R2 — Readiness flapping on deploy.** The gate is red during the pre-serve window by construction (sentinel/absent until provisioner persists) — the deploy pipeline must call provisioner **before** admitting traffic; if it does not, deploys fail closed (correct) and the pipeline is fixed by the deploy lane, never by relaxing the gate.
- **R3 — Checker cost.** If the store read is not indexed/cheap, readiness degrades into a hot query — one indexed read, measured at build; a slow readiness path is a P-loop finding.
- **R4 — Class vocabulary drift vs 365c's alerts.** The `catalog_*` classes must agree across tickets; a rename in one without the other forks the alert taxonomy — caught at joint review if both land together; recorded otherwise.
- **R5 — Someone wires checkout to `/readyz`.** Forbidden (D7); caught by review and by the AC12 runbook pin; if observed, it is a defect to revert, never a convenience.

## Honesty constraints (restated from the cut — binding on this ticket)

- ADR-012d accepted (`a609c7a56`) ≠ build authorised. This ticket stays `draft` until the user dispatches it.
- No AC is ticked at cut; ticks happen only in the dispatched QA/close sequence.
- No dispatch is implied by this ticket's numbering, lettering, or the parent DAG's order.
- The manifest ships sentinel/unverified; only 365c persists verified digests; the app never writes.
- `/readyz` green grants nothing; `/readyz` red refuses checkout; the confirm seam decides sales.
- No Stripe network exists on this path; no price cell exists on this carrier; no `tenant_template` row ever exists.

## Refs

- [ADR-012d](../adr/ADR-012d-platform-stripe-catalog-provisioning.md) · [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) · [TKT-365](TKT-365-platform-stripe-catalog-family.md) · [TKT-365b](TKT-365b-plan-registry-public-plans.md) · [TKT-365c](TKT-365c-deploy-time-stripe-provisioner.md) · [TKT-365e](TKT-365e-human-price-change-path.md) · `docs/sessions/2026-11-15.md` · `docs/tickets/README.md`
