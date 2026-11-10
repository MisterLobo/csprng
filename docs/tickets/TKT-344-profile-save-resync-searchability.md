<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: TKT-344 — Active provider with availability blocks is not searchable (embedding synced once, from the pre-profile display name)

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, bugfix, search
- **Status:** done
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`

## Goal

A provider who saves their profile becomes searchable under their real profile: `SaveProviderProfile` re-arms the provider-activation sync so the embedding (and graph vertex) are regenerated from the saved `providers.display_name`, instead of leaving the activation-time embedding of the placeholder `"pending"` display name as the only searchable text.

## Background / context

- **Search prerequisites, traced end-to-end at cut:**
  1. **Semantic retrieval (Stage 4)** — `SemanticRetrievalGRPCServer.Retrieve` (`apps/core/internal/server/semantic_retrieval_grpc.go:218-227`) scans `provider_embeddings` in the tenant schema and returns candidates from that table alone. No `provider_embeddings` row → the provider cannot be returned, regardless of status, profile, or availability. (Note: `Retrieve` has no status filter; the embedding row IS the discoverability gate.)
  2. **Availability filter (Stage 5)** — `FilterByAvailability` (same file, `:286-387`) keeps candidates with an active `availability_blocks` row overlapping the window. The reported provider HAS blocks, so this leg passes.
  3. **Embedding row** — produced by `providersync.SyncEmbedding` (`apps/core/internal/providersync/syncer.go:165-194`), which embeds `p.DisplayName` (`:170`) and persists through `PersistEmbeddings`. Its only production trigger is the `provider.activated` consumer (`nats.go:397` → `SyncProvider`), fed by the relay over `provider_activation_outbox` rows, written once — in the auto-release transaction (`auto_release.go:115-119,252-254`) with `ON CONFLICT (provider_id) DO NOTHING` and `UNIQUE(provider_id)`.
  4. **Graph vertex** — `SyncGraph` (`syncer.go:199-215`), same once-only trigger; upserted idempotently.
- **The timing defect:** auto-release inserts the provider with `display_name = 'pending'` (`auto_release.go:222`) and writes `status = 'active'` in the same transaction. The activation sync therefore embeds the literal text `"pending"` (or, when the embedding leg skips, nothing). The wizard's profile stage runs AFTER activation; `SaveProviderProfile` (`apps/core/internal/providerjourney/profile_carrier.go:69-93`) upserts the profile onto the `providers` row (including the real `display_name`, via `authz.BunProfileStore.Upsert`, `profile_bun.go:87-121`) — but it writes no outbox row, resets none, and calls no sync. The `UNIQUE(provider_id)` outbox constraint also means the activation event can never fire a second time. Net state: active provider, real profile on the row, availability blocks present — and a `provider_embeddings` row that is either absent or the embedding of `"pending"`. Not searchable under any real term.
- **Batch CLI is not the fix:** `cmd/sync` (`sync embeddings`) re-embeds from `providers.display_name`, but it is a manual batch command, not a path a wizard provider triggers; depending on an operator running it is the current (broken) posture, not a contract.

## Scope

- In scope:
  - `SaveProviderProfile` (`profile_carrier.go:69-93`): after a successful profile upsert, re-arm the activation sync for the caller's provider — `INSERT INTO provider_activation_outbox (provider_id, tenant_id, payload) VALUES (?, ?, ?::jsonb) ON CONFLICT (provider_id) DO UPDATE SET processed = false, attempts = 0, dead_letter = false, processed_at = NULL, last_error = NULL` — executed on a tenant handle from the existing `Deps.OpenTenant` seam (already wired in production `pjDeps`, `server.go:1553`), with the payload built by the existing `activationOutboxPayload(providerID, tenantID)` (`auto_release.go:128-137`). The re-arm is best-effort: an `OpenTenant` failure or SQL failure is logged to stderr and never fails the profile save (the profile is the primary write; the sync is derivative and idempotent — `SyncProvider` re-reads the row, upserts the embedding and vertex in place).
  - `rearmActivationOutbox(ctx, handle, tenantID, providerID)` as a package-level helper in `profile_carrier.go` so the SQL is unit-testable against the scratch venue without going through the RPC.
  - Tests: (a) venue-backed test that `rearmActivationOutbox` inserts a pending row for a provider with none and resets a processed/dead-lettered row for one with one (scratch venue `pgtest`, port 15432, `CSPRNG_RLS_TEST_DATABASE_URL`; skip when the venue is absent, per the venue stop-line); (b) carrier test that `SaveProviderProfile` succeeds even when `OpenTenant` is nil or errors (deferral), and that the re-arm runs when the seam is wired (fake `OpenTenant` returning a stub handle is NOT possible for `*bun.DB` — the seam-level assertion is the venue test plus the nil/error deferral tests).
- Out of scope / non-goals:
  - Embedding text composition (bio / service_types): `SyncEmbedding` embeds `display_name` only today. Widening the embedded text is a recall enhancement, not this defect — the re-sync alone makes the provider searchable under its real name. Recorded in Risks.
  - The `Retrieve` query (no status filter), the availability engine, the NATS relay/consumer, and the outbox schema — consumed unchanged. No migration: the re-arm reuses `provider_activation_outbox` as-is.
  - Onboarding — untouched, per the commissioning brief.

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| `SaveProviderProfile` (`profile_carrier.go:69-93`) | The post-upsert re-arm call + deferral | TKT-331j owns the carrier contract (subject-bound provider, wire mapping) |
| `Deps.OpenTenant` (`service.go:60-65`) | Consumed for the re-arm handle (already wired, `server.go:1553`) | SubmitEvidence owns its documented use; this ticket adds a second caller, same seam |
| `activationOutboxPayload` (`auto_release.go:128-137`) | Consumed unchanged (payload shape) | TKT-331q owns the outbox wire contract |
| `providersync.SyncProvider` / relay / consumer | Consumed unchanged (idempotent re-run) | TKT-331g / TKT-331q own them |
| `provider_activation_outbox` table + model | Reused as-is; no schema change | Migration policy owner; no model/SQL in this ticket |

## Reproduction

**Steps to reproduce**

1. Auto-release a provider (empty requirement set): the `providers` row is created with `display_name = 'pending'`, `status = 'active'`, and one `provider_activation_outbox` row in the same transaction.
2. Let the relay/consumer run: `SyncProvider` embeds the text `"pending"` into `provider_embeddings` and upserts the graph vertex.
3. Save the wizard profile (`SaveProviderProfile` with the provider's real display name / bio): `providers.display_name` is now real.
4. Search for the provider's real name through the composed discovery pipeline (Retrieve → FilterByAvailability).

**Expected:** the provider is returned as a candidate (the post-profile re-sync re-embeds the real `display_name`).

**Actual:** no candidate — the only embedding row ever written is the embedding of `"pending"`; nothing re-fires the sync after the profile save, and the outbox's `UNIQUE(provider_id)` prevents the activation event from firing again.

**Reproduces on:** HEAD at cut (2026-11-10); verified by source trace (file:line above) plus the `cmd/sync` batch path as the only existing re-embed route. No live venue was available to this lane to run the composed pipeline end-to-end.

**The fix** — re-arm the existing sync at the existing seam:

- `apps/core/internal/providerjourney/profile_carrier.go`, in `SaveProviderProfile` after the successful `Upsert`: call `rearmActivationOutbox(ctx, handle, p.tc.TenantID, providerID)` on a handle from `s.deps.OpenTenant(p.tc.TenantID)`; close the handle; any error (nil seam, open failure, SQL failure) is logged to stderr and swallowed — the profile save has already succeeded and the sync is idempotent, so a failed re-arm degrades to today's posture, never to a failed save.
- `rearmActivationOutbox` executes the `INSERT … ON CONFLICT (provider_id) DO UPDATE SET processed = false, attempts = 0, dead_letter = false, processed_at = NULL, last_error = NULL` with the payload from `activationOutboxPayload`. The relay (`ListPending` selects `processed = false AND dead_letter = false`, `nats.go:178-179`) picks the row up on its next pass; the consumer's `SyncProvider` re-reads the now-real `display_name`, upserts the embedding in place, and re-upserts the vertex. No new event type, no new table, no migration.

## Implementation details

- The re-arm SQL is a single statement, explicit column list, tenant-scoped handle (unqualified table name, same convention as `auto_release.go`'s raw SQL on the tenant handle). Payload `tenant_id` is `p.tc.TenantID` (the slug-shaped tenant id; schema = `tenant_<id>` per `models.SchemaName`), matching the outbox rows auto-release writes.
- Deferral shape: `if s.deps.OpenTenant == nil { return resp }` (hermetic/test posture — profile save unchanged); open/SQL errors → `fmt.Fprintf(os.Stderr, ...)` + return the already-built response. The RPC never returns an error because of the re-arm.
- `SaveProviderProfile`'s response, status codes, and wire mapping are unchanged.

## Plan

1. Add `rearmActivationOutbox` + the post-upsert re-arm call in `profile_carrier.go` (best-effort, stderr-logged).
2. Tests in `profile_carrier_test.go` (or a new `profile_resync_test.go` in the same package): venue-backed re-arm insert/reset test (skip when `CSPRNG_RLS_TEST_DATABASE_URL` is unset or the venue is unreachable — never fall back to 5432); nil-`OpenTenant` deferral test; erroring-`OpenTenant` deferral test (profile save still succeeds).
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./internal/providerjourney/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out` from `apps/core`), run static analysis (`go vet ./internal/providerjourney/`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-10 | Missing prerequisite is the FRESH embedding row, not status, profile, blocks, or graph | `Retrieve` returns candidates from `provider_embeddings` alone (`semantic_retrieval_grpc.go:218-227`); the provider is active, its profile is on the row (BunProfileStore writes the same `providers` table), blocks pass Stage 5, and the vertex exists from the activation sync. The only prerequisite the profile stage invalidates is the embedding TEXT: it was generated from `display_name = 'pending'` at activation and never regenerated | Availability blocks missing — rejected: the report states blocks exist, and Stage 5 is downstream of Retrieve. Graph vertex missing — rejected: `SyncGraph` runs in the same activation sync as the embedding; a missing vertex would come with a missing embedding, same trigger. Profile not saved — rejected: `BunProfileStore.Upsert` writes `providers.display_name` on the same row the sync reads |
| 2026-11-10 | Re-arm via the existing outbox (INSERT … ON CONFLICT reset) rather than a direct `SyncProvider` call or a new event | The relay/consumer already drains `processed = false` rows and `SyncProvider` is idempotent (embedding UPDATE-then-INSERT, vertex upsert) — re-arming needs no new transport, no new Deps wiring (`OpenTenant` is already wired), and no migration. A direct sync call from the carrier would need the embedding generator + persist seams, which the service does not hold | Direct `SyncProvider` from the carrier — rejected: needs Generator/Persist/Graph deps the service has no handle on; widens the slice. New `provider.profile_saved` event — rejected: new NATS subject/consumer/schema surface for a re-run of an existing idempotent job. Rely on `cmd/sync` — rejected: manual batch, not a provider-triggered path (current broken posture) |
| 2026-11-10 | Best-effort re-arm (stderr log, never fails the save) | The profile write is the primary contract; the re-arm is derivative and self-healing on the next save. Failing a profile save because the sync queue hiccupped would trade a working wizard stage for a derivative concern | Fail-closed re-arm (save fails if re-arm fails) — rejected: couples wizard latency/availability to the outbox; the failure mode (stale embedding) is exactly what a retry on next save repairs |
| 2026-11-10 | Supersedes the Implementation-details claim that `p.tc.TenantID` is slug-shaped — it is the tenant UUID; the re-arm resolves the slug from the handle's own schema | The lead review (grade F) proved `tc.TenantID` is the UUID: `DeriveTenancy` returns `ident.TenantID.String()` (`mint.go:763`), the interceptor validates it as a UUID (`jwt_tenant_interceptor.go:504`), and `provision_workflow.go:94` pins "never the slug". The outbox/consumer contract requires the slug: auto-release writes `slugFromTenantSchema(current_schema())` (`auto_release.go:240,248,252`), and the consumer opens `models.NewTenantDB(dsn, tenantID)` which maps to `tenant_<slug>` (`provider_activated.go:119-121,157-165`, comment at `:71-73`). The fix resolves the slug at the re-arm call site via `tenantSlugFromHandle` (`SELECT current_schema()` + `slugFromTenantSchema`), the auto_release idiom, and writes it into `provider_activation_outbox.tenant_id` + payload | Writing the UUID through (the `5cd3a1456` behavior) — rejected: the consumer resolves `tenant_<uuid>`, a schema that does not exist, so the re-sync silently never runs (proven on pgtest 15432: row `tenant_id = 8146081a-…` vs actual schema `tenant_review-d824f880`). Resolving the slug from `public.tenants` by UUID lookup — rejected: an extra public-handle query and a second source of truth; the opened handle's schema is already the resolved tenancy, so `current_schema()` is the authoritative, cheapest source |

## Acceptance criteria

- [x] AC1 — Re-arm inserts and resets: venue-backed test `TestRearmActivationOutbox` in the `providerjourney` package → with `CSPRNG_RLS_TEST_DATABASE_URL` set to the 15432 venue, `go test ./internal/providerjourney/ -run 'TestRearmActivationOutbox' -count=1 -v` (from `apps/core`) → exit 0 with `--- PASS: TestRearmActivationOutbox`; the test asserts (a) a provider with no outbox row gains one with `processed = false` and the `{provider_id, tenant_id}` payload, and (b) a provider with a processed + dead-lettered row is reset to `processed = false, attempts = 0, dead_letter = false`.
- [x] AC2 — Profile save defers when the seam is unavailable: `go test ./internal/providerjourney/ -run 'TestSaveProviderProfileDefersWhenResyncUnavailable' -count=1 -v` → exit 0 with `--- PASS: TestSaveProviderProfileDefersWhenResyncUnavailable`; the test covers both a nil `OpenTenant` and an erroring `OpenTenant`, asserting `SaveProviderProfile` returns `nil` error and the upserted profile in both cases.
- [x] AC3 — Source bar (re-arm is wired, best-effort): `rg -n 'rearmActivationOutbox' apps/core/internal/providerjourney/profile_carrier.go` → exit 0 with ≥ 2 matches (definition + call site); `rg -n 'ON CONFLICT \(provider_id\) DO UPDATE' apps/core/internal/providerjourney/profile_carrier.go` → exit 0, ≥ 1 match.
- [x] AC4 — Static gates: `go vet ./internal/providerjourney/` (from `apps/core`) → exit 0, no findings; `gofmt -l internal/providerjourney/profile_carrier.go` → empty output, exit 0.
- [x] AC5 — Scoped package suite: `go test ./internal/providerjourney/ -count=1` (from `apps/core`) → exit 0 (`ok`).

## Verification

Implementer evidence (backend-dev lane, 2026-11-10; QA/review + close pending — AC boxes left unticked for the lead):

```
$ CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprngtest_app:***@localhost:15432/csprngtest?sslmode=disable' go test ./internal/providerjourney/ -run 'TestRearmActivationOutbox' -count=1 -v  (apps/core)
--- PASS: TestRearmActivationOutbox (0.26s)   (exit 0 — AC1; venue 15432 probed OPEN before use, pgtest pod scheduled)
(SELECT count(*) assert inside the test: exactly 1 outbox row after both arms)

$ go test ./internal/providerjourney/ -run 'TestSaveProviderProfileDefersWhenResyncUnavailable' -count=1 -v
--- PASS: TestSaveProviderProfileDefersWhenResyncUnavailable (0.00s)   (exit 0 — AC2; stderr shows the deferred log line for the erroring seam)

$ rg -n 'rearmActivationOutbox' internal/providerjourney/profile_carrier.go  → 3 matches (call site :108, doc :120, def :131) (AC3)
$ rg -n 'ON CONFLICT \(provider_id\) DO UPDATE' internal/providerjourney/profile_carrier.go  → :141 (AC3)

$ go vet ./internal/providerjourney/  → exit 0, no findings (AC4)
$ gofmt -l internal/providerjourney/profile_carrier.go internal/providerjourney/profile_resync_test.go  → empty (AC4)

$ go test ./internal/providerjourney/ -count=1  → ok (exit 0 — AC5; hermetic run, venue test skips loudly without the DSN)
Hermetic coverage 63.8% total; rearmActivationOutbox 0% in the hermetic
run BY DESIGN (venue test is its only caller — it PASSed with the DSN above).
```

Fix-round evidence (backend-dev lane, 2026-11-10; team-lead re-review pending — Status stays in-progress):

```
$ gofmt -l internal/providerjourney/profile_carrier.go internal/providerjourney/profile_resync_test.go
(empty — exit 0)
$ go vet ./internal/providerjourney/
(exit 0, no findings)
$ go tool staticcheck -checks SA1019 ./internal/providerjourney/
(exit 0, no findings)
$ go test ./internal/providerjourney/ -count=1
ok  github.com/csprng/core/internal/providerjourney  0.920s   (exit 0 — hermetic; venue tests skip loudly)
$ CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprngtest_app:***@localhost:15432/csprngtest?sslmode=disable' go test ./internal/providerjourney/ -run 'TestRearmActivationOutbox|TestSaveProviderProfileRearmStoresTenantSlug' -count=1 -v
--- PASS: TestRearmActivationOutbox (0.28s)
--- PASS: TestSaveProviderProfileRearmStoresTenantSlug (0.28s)
(exit 0 — venue 15432 probed OPEN; the UUID-shape test drives SaveProviderProfile with a UUID TenantContext and asserts the stored tenant_id + payload tenant_id are the slug, not the UUID)
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-10 | project-manager | Ticket cut: `docs/tickets/TKT-344-profile-save-resync-searchability.md` + index row | draft; cut from the new-provider debug brief (active-but-unsearchable provider) |
| 2026-11-10 | backend-dev (implementer) | Implementation: outbox re-arm on profile save + venue/hermetic tests | `5cd3a145641d46a43173e103753125f806257b1e fix(core): re-arm activation sync on profile save (TKT-344)` — Verification evidence above; team-lead code review + doc-integrity gate + close remain pending |
| 2026-11-10 | backend-lead (reviewer) | QA-stage code review of `5cd3a1456` + evidence `c797d1361` | **Grade F — REQUESTED-CHANGES** (A floor not met). Preconditions verified: ticket paths clean at HEAD `f4ad652cd`; both commits carry `Refs: TKT-344`; toolchain re-run clean on the touched paths. Per-criterion: **A−** Quality (follows the sibling raw-SQL/best-effort idiom; vet/gofmt/staticcheck clean) · **A** Pragmatic (one call site, one helper, no scope creep) · **A** Secure (tenant-scoped handle, no secrets, no PII in the log line) · **A** Production-grade (hermetic nil-seam mode + prod `OpenTenant` wiring, stderr-observable, fail-open-by-design on the derivative leg) · **B** Testability · **F** Goal & Scope · **A** Hygiene. **F — the Goal is not met:** `rearmActivationOutbox` writes `p.tc.TenantID` into `provider_activation_outbox.tenant_id` and the payload (`profile_carrier.go:108,135,142`), but `tc.TenantID` is the tenant **UUID** — `DeriveTenancy` returns `ident.TenantID.String()` (`mint.go:763`), the interceptor validates it as a UUID (`jwt_tenant_interceptor.go:504`), and `provision_workflow.go:94` pins "TenantID is the canonical public.tenants.id UUID (never the slug)". The outbox/consumer contract requires the **slug**: auto-release writes `slugFromTenantSchema(current_schema())` (`auto_release.go:240,248,252`), and the consumer opens `models.NewTenantDB(dsn, tenantID)` → `SchemaName(tenantID)` = `tenant_<slug>` (`provider_activated.go:119-121,157-165`; its own comment at `:71-73` says "the outbox tenant is a slug"). The relay publishes the row verbatim (`nats.go:276-294`), so the consumer resolves `tenant_<uuid>` — a schema that does not exist — and the re-sync never runs. **Proven empirically** on pgtest 15432 with a throwaway probe (created, run, deleted): row `tenant_id = 8146081a-38e6-4ec1-9e8b-cbabc71dc576` → consumer schema `tenant_8146081a-…` vs the actual `tenant_review-d824f880`; auto-release's slug for that schema resolves back to `tenant_review-d824f880`. The ticket's Implementation-details claim that `p.tc.TenantID` is "slug-shaped" is false. **B — Testability:** the venue test passes a slug (`profile_resync_test.go`), so the production UUID shape is never exercised and the test pins the wrong contract. **Fix direction:** resolve the slug at the call site (`slugFromTenantSchema` over the handle's own `current_schema()`, or `ResolveTenantByID` → `TenantResolution.Slug`) and add a test that exercises the production `tc.TenantID` shape. Not closed — Status stays in-progress. |
| 2026-11-10 | backend-dev (implementer) | Slug fix: `tenantSlugFromHandle` at the re-arm call site + UUID-shape venue test | `8891ace7d61dbb2d1b1ce80625f0d9d39022cdc0 fix(core): resolve tenant slug in profile-save re-arm (TKT-344)` — Verification fix-round evidence above; team-lead re-review pending |
| 2026-11-10 | backend-lead (reviewer/closer) | Code review (QA stage) — re-review of `8891ace7d` + `38f4c026e` | **Grade A — CLOSED** (A floor met). Preconditions: the ticket's four paths clean at HEAD `f58bcb2c3`; both commits carry `Refs: TKT-344` and touch only ticket paths (`8891ace7d` → `profile_carrier.go` + `profile_resync_test.go`; `38f4c026e` → ticket + `docs/sessions/2026-11-10.md`). Per-criterion: **A** Quality — `tenantSlugFromHandle` = `SELECT current_schema()` + `slugFromTenantSchema`, the `auto_release.go` idiom verbatim; `rearmActivationOutbox` signature/SQL unchanged, its doc now pins "slug, never the UUID"; gofmt/vet/staticcheck SA1019 clean · **A** Pragmatic — one call site + one 7-line helper; the prior review's fix direction implemented exactly, no scope creep · **A** Secure — tenant-scoped handle; `slugFromTenantSchema` fail-closed on a non-tenant schema; no secrets/PII in the log line · **A** Production-grade — nil seam / open failure / slug-resolution failure / SQL failure all stderr-logged and swallowed; `handle.Close()` now runs on every branch; prod `tenantDBOpener` resolves UUID → `scope.SchemaName`, so `current_schema()` is the real tenant schema · **A** Testability — `TestSaveProviderProfileRearmStoresTenantSlug` drives `SaveProviderProfile` with a UUID TenantContext + a real 15432 handle as `OpenTenant`, asserting stored `tenant_id` + payload `tenant_id` are the slug (the production shape the old venue test never exercised); it fails on the `5cd3a1456` behavior by construction, since the old code stored the UUID · **A** Goal & Scope — the re-arm now writes the slug the consumer resolves to the real tenant schema, so the re-sync actually runs; no foreign paths · **A** Hygiene — false "slug-shaped" claim superseded by an append-only Decision row (original text intact); fix-round evidence + implementer Audit row + session section recorded; README index mirrored. Reviewer-executed gates: `gofmt -l` empty · `go vet ./internal/providerjourney/` exit 0 · `staticcheck -checks SA1019` exit 0 · `go test ./internal/providerjourney/ -count=1` ok · venue 15432 probed OPEN, `TestRearmActivationOutbox` PASS + `TestSaveProviderProfileRearmStoresTenantSlug` PASS · doc-integrity `REGRESSION=0` PASS. AC1–AC5 re-run and green. Status in-progress → done. |

## Risks / open questions

- **Embedding text is still `display_name` only.** After this fix the provider is searchable under its real name; bio/service-types recall is a separate enhancement (widening `SyncEmbedding`'s input + `cmd/sync`'s fetch), deliberately not bundled here.
- **Relay latency.** The re-armed row is picked up on the relay's next pass (default 30 s interval). Searchability is eventually-consistent after a profile save, not synchronous — same posture as activation itself.
- **Pre-outbox providers.** Providers activated before `provider_activation_outbox` existed (or via paths that never wrote a row) gain a row on their next profile save via the `INSERT` arm — the consumer's active-gate (`SyncProvider` returns `ErrProviderNotActive` for non-active rows) keeps that safe.

## Files touched (TKT-344)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-344-profile-save-resync-searchability.md` | This ticket (cut, evidence, lead review) | `dcb23e752aa39db0d1cb75f01256534a3f3a3312` (cut); `c797d1361927d63fbfbde9b22b3585d4dff5d694` (evidence); `84bbcab5efe6aa112ba3b7571a4fa68035fb7b12` (lead review) |
| `docs/tickets/README.md` | Index row mirrored (draft → in-progress) | `dcb23e752aa39db0d1cb75f01256534a3f3a3312`; docs commit in this pass |
| `apps/core/internal/providerjourney/profile_carrier.go` | Post-upsert re-arm + `rearmActivationOutbox` helper; slug resolution at the call site | `5cd3a145641d46a43173e103753125f806257b1e`; `8891ace7d61dbb2d1b1ce80625f0d9d39022cdc0` (slug fix) |
| `apps/core/internal/providerjourney/profile_resync_test.go` | Venue + deferral tests; UUID-shape slug test | `5cd3a145641d46a43173e103753125f806257b1e`; `8891ace7d61dbb2d1b1ce80625f0d9d39022cdc0` (slug fix) |
