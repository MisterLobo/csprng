<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-290b — The ranked row carries the provider name and its bookable slots

- **Type:** feature
- **Priority:** P1
- **Tags:** backend
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** author/cutter supervisor; implementer(s) (pending); testing (pending); QA (pending); closer (pending)
- **Created:** 2026-10-21
- **Linked sessions:** `docs/sessions/2026-10-21.md`
- **Parent:** [TKT-290](TKT-290-discovery-refresh-safe-search-availability.md)

## Goal

When this ticket is done, a ranked search result carries the provider's **display name** and its **bookable availability slots** for the search window, and the gateway's provider card carries both — so the card can say "this provider has three bookable slots, the first at 2026-10-21T09:00:00Z" instead of a name and nothing else.

## Background / context

Child of [TKT-290](TKT-290-discovery-refresh-safe-search-availability.md). This slice owns the parent's **backend contract** lane (Plan step 2): the proto, the core Go, the gateway DTO. The parent's `## Implementation details` section holds the **full contract** — the proto message and enum, the Go shapes, the state table, the gateway DTO, and the JSON the browser receives. This ticket does not restate it; the implementer reads the parent's contract, not this ticket's summary of it.

Two facts it closes, both verified in the tree:

- **The slots are computed and thrown away.** Stage 5 calls `availability.GenerateSlots(...)` per candidate and keeps only the surviving candidate list ([`apps/core/internal/schedule/engine.go:106-114`](../../apps/core/internal/schedule/engine.go#L106)); `schedule.FilterResult` carries `{Candidates, Degraded, Notice}` and no slots ([`engine.go:35-46`](../../apps/core/internal/schedule/engine.go#L35)).
- **The display name is computed and thrown away.** Stage 4 selects `p.display_name` with a `LEFT JOIN providers p` and puts it on the proto candidate ([`apps/core/internal/server/semantic_retrieval_grpc.go:256-259`](../../apps/core/internal/server/semantic_retrieval_grpc.go#L256)), but `buildSearchResponse` never copies it onto the ranked row ([`apps/core/internal/server/pipeline_wiring.go:482-489`](../../apps/core/internal/server/pipeline_wiring.go#L482) sets only `ProviderId`, `FinalScore`, `SemanticScore`, `Rank`). The gateway maps `name: candidate.displayName` ([`apps/gateway/src/discovery/dto.ts:279`](../../apps/gateway/src/discovery/dto.ts#L279)), so `name` is empty and the web drops the card ([`apps/web/src/app/page-pipeline-demo.tsx:108-109`](../../apps/web/src/app/page-pipeline-demo.tsx#L108)).

Both die at the **same seam** — `buildSearchResponse`, the one function that composes two stages' outputs into the gRPC response ([`pipeline_wiring.go:466-508`](../../apps/core/internal/server/pipeline_wiring.go#L466)). That is where this ticket's work goes.

### Why the slots ride the row rather than a second lookup

The gateway reaches core over **gRPC only** — its only outbound `fetch` calls are to the OpenBao vault agent ([`apps/gateway/src/openbao/openbao-vault-agent.service.ts:53`](../../apps/gateway/src/openbao/openbao-vault-agent.service.ts#L53)); there is no gateway-to-core HTTP client and no core HTTP base-URL env var. Core's HTTP availability surface exists ([`apps/core/internal/server/availability_handler.go:14-35`](../../apps/core/internal/server/availability_handler.go#L14)) but the gateway has no route to it, and that surface takes **calendar dates** rather than the composed UTC instant window — a lookup would re-derive the window in a different unit and could show slots that are not the slots that admitted the provider. The parent's Decision log holds the full ruling and the rejected alternatives.

### The provider-id join, verified

The join is sound: `availability_blocks.provider_id` and `availability_overrides.provider_id` were altered to `UUID` by [`apps/core/migrations/000021_entity_id_uuid_convergence.up.sql`](../../apps/core/migrations/000021_entity_id_uuid_convergence.up.sql), and `provider_embeddings.provider_id` was born `uuid` ([`000032_provider_embeddings.up.sql`](../../apps/core/migrations/000032_provider_embeddings.up.sql)). Stage 4 returns `row.ProviderID.String()`; the availability store parses it back into a `uuid.UUID` ([`apps/core/internal/availability/bun_store.go:216`](../../apps/core/internal/availability/bun_store.go#L216)). **No type mismatch.** The `TEXT` columns in migration `000020` are the pre-convergence state; `000021` supersedes them.

## Scope

### In scope

- **The proto** — the new `TimeSlot` message, the new `AvailabilityState` enum, and the three new `RankedCandidate` fields, exactly as the parent's contract specifies. `display_name` is **not** added: it already exists on the message and is simply never populated.
- **The core Go** — `BookableSlot` + `ShapeBookableSlots` in the `availability` package; `FilterResult.Slots`; the `buildSearchResponse` join with the parent's state table and the `MaxSlotsPerCard` cap; the display-name join.
- **The regenerated artifacts** — `apps/core/internal/grpc/pb/csprng/search/v1/search.pb.go` and `apps/gateway/src/proto/csprng/search/v1/search.ts`. **This slice owns both regenerations**; no other lane regenerates them.
- **The gateway DTO** — `ProviderCard.availability` plus the supporting types, and the `toProviderCard` mapping.
- **The tests** for all of the above.

### Out of scope / non-goals

- **The card's rendering** — [TKT-290c](TKT-290c-web-provider-card-availability-render.md)'s slice.
- **The Stage-5 survival predicate.** It stays `len(slots) > 0` over **all** slots, including booked ones ([`engine.go:112`](../../apps/core/internal/schedule/engine.go#L112)). This slice **reports** a provider with zero bookable slots as `unavailable`; it does not change which providers appear. Named follow-up in the parent's Risks.
- **`ranking.RankedCandidate`** — unchanged. `ranking` stays free of any dependency on the `availability` domain (verified: no `internal/availability` import anywhere in the package). The package does **not** have a standard-library-only import set — `ranking/search_gate.go` already imports `internal/authz` and the generated `searchv1` proto package, and `ranking/weights.go` imports `internal/authz` — so the boundary here is specifically *no availability dependency*, not *no internal dependency*. Making `ranking` carry slot structs would cross that boundary.
- **The `availability` package's HTTP consumer path.** `ShapeBookableSlots` owns the consumer key allowlist for the pipeline; the HTTP path's own shaping ([`query.go:1091-1098`](../../apps/core/internal/availability/query.go#L1091)) already enforces the same allowlist and is **not** rewired to call it here.
- **The AI service.** The proto change is additive and the AI uses only `EmbeddingService/EmbedQuery`; `apps/ai/src/gen` is gitignored. No file under `apps/ai/` changes.
- **The `providers` table, any migration, and any new dependency.** No schema change, no new transport, no new endpoint.

## Implementation details

The **contract** — the proto message and enum, the Go shapes, the state table, the gateway DTO types, the JSON the browser receives, and the pinned copy — is specified in the parent ticket's `## Implementation details` section, and this ticket **inherits it verbatim**. The implementer reads it there. What follows is what belongs to this slice alone.

### The boundary, slice by slice

| Consumes | Boundary |
| --- | --- |
| The proto `Candidate` / `RankedCandidate` messages | **This slice owns** the proto file and both regenerated artifacts. The parent ticket owns the *contract*; this slice owns its implementation. |
| `schedule.Engine.Filter` (Stage 5) | **This slice owns** `FilterResult.Slots` and the projection inside `Filter`. `availability.GenerateSlots` is **not** changed — this slice consumes it. |
| `ranking.Rank` | **Not consumed for slots.** `ranking` is upstream of the join and unchanged; the join happens at the transport-mapping boundary. |
| `buildSearchResponse` | **This slice owns** the join, the state table, and the `MaxSlotsPerCard` cap. Its **signature does not change**. |
| The gateway's `ProviderCard` / `toProviderCard` | **This slice owns** the card type and the mapper. `discovery.controller.ts` is **not** changed — `out.ranked.map(toProviderCard)` still compiles unchanged. |
| The web's card parser and renderer | **Not this slice.** [TKT-290c](TKT-290c-web-provider-card-availability-render.md) owns both. |

### The codegen hazard, pinned

The gateway's generated TS files all carry the header `protoc-gen-ts_proto  v2.12.4`, but the **installed** plugin in this tree is `ts-proto@2.12.3` (`package-lock.json` pins 2.12.3; `bun.lock` pins 2.12.4 — a pre-existing divergence between the two lockfiles, not something this ticket introduces). Regenerating in place would rewrite the version header in **all ten** generated files.

So: regenerate into a scratch output directory and copy **only** `csprng/search/v1/search.ts` into `apps/gateway/src/proto/`. The other nine generated files stay byte-identical. The copied file's header will read `v2.12.3` — that is the tool that actually produced it, and it is more honest than hand-editing the header to match its siblings. The lockfile divergence is a named follow-up.

For the Go side, `make proto` in `apps/core` regenerates every proto's Go stubs, and the tree is currently **in sync** — running it on the unmodified proto produces no diff at all (verified 2026-10-21). After this ticket's proto edit, only `apps/core/internal/grpc/pb/csprng/search/v1/search.pb.go` changes.

The tools are present and were exercised at cut time: `buf` 1.68.1, `protoc-gen-go` and `protoc-gen-go-grpc` on `PATH`, and `node_modules/ts-proto/protoc-gen-ts_proto`.

### The two pins the parent fixes that this slice must honour verbatim

The parent ticket's contract fixes these; they are repeated here because they are the two places an implementer would otherwise have to invent a decision, and because a wrong choice in either is **silent** rather than loud:

1. **The proto-boundary instant format is `time.RFC3339Nano` over the UTC instant.** A slot whose instants carry no sub-second part renders exactly as `"2026-10-21T09:00:00Z"`; one that does is never truncated. It is the same format core's HTTP consumer availability path already emits ([`query.go:1068-1069`](../../apps/core/internal/availability/query.go#L1068)), so the pipeline surface and the HTTP surface cannot drift.
2. **`FilterResult.Slots` is keyed by the SAME provider-id string domain as `ranking.RankedCandidate.ProviderID`** — the candidate's `ProviderId` verbatim, the canonical lowercase UUID string Stage 4 emits (`row.ProviderID.String()`, [`semantic_retrieval_grpc.go:258`](../../apps/core/internal/server/semantic_retrieval_grpc.go#L256)). Both come from that one Stage-4 value, so the join at the seam is a plain string lookup. The implementer must not re-format, re-case, or re-parse the key on either side: a mismatch here yields a **silent empty-slot list**, not an error.

## Prerequisites

**The scratch Postgres venue at port 15432 — and nothing else.** The core `internal/server` package's suite contains two tests that **fail, never skip**, when `CSPRNG_RLS_TEST_DATABASE_URL` is unset (`deny_path_telemetry_test.go:67`, `pipeline_wiring_observability_test.go:124`), so AC5 and AC9 need the sanctioned venue:

- **What** — the dedicated scratch venue at `localhost:15432`, role `csprngtest_app`, database `csprngtest` (`NOSUPERUSER` + `NOBYPASSRLS`).
- **How to reach it** — `CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable'`, exactly as `docs/house-rules.md` → "Test database venues" records. The venue is disposable by design; recreating the pod is the reset button.
- **Who provisions it** — the infrastructure lane owns the venue; **this slice does not provision it and does not create a role, a database, or a port of its own.**
- **Stop line** — if `pg_isready -h localhost -p 15432` does not answer, the lane **records the missing path and stops**; it never improvises access, never points the suite at the durable cluster on 5432, and never invents a private venue.

The `internal/schedule` and `internal/availability` packages are hermetic and need no venue. The codegen tools (`buf`, `protoc-gen-go`, `protoc-gen-go-grpc`) are present on `PATH` and `node_modules/ts-proto/protoc-gen-ts_proto` is installed — all three were exercised at cut time.

## Plan

1. Edit `proto/csprng/search/v1/search.proto`: add `TimeSlot`, `AvailabilityState`, and the three `RankedCandidate` fields, per the parent's contract.
2. Regenerate the Go stubs (`make proto` in `apps/core`) and the gateway TS stub (scratch-dir `buf generate`, copy only the search file).
3. Core Go: `BookableSlot` + `ShapeBookableSlots`; `FilterResult.Slots`; the `buildSearchResponse` join with the state table, the `MaxSlotsPerCard` cap, and the display-name join.
4. Gateway: `ProviderCard.availability` and the supporting types, and the `toProviderCard` mapping.
5. Tests: the core slot-projection and state-table tests; the gateway card-mapping test and the stub-fixture updates.
6. Gates: `go test` with coverage, `go vet`, the gateway suite, `tsc`.
7. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and the static analysis; grade the ticket's implementation-detail quality on the A+ to F scale (B- floor); record results in `## Audit`.
8. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-21 | **The slots ride the gRPC ranked row, and the join happens in `buildSearchResponse` — not in the `ranking` module.** | The slots are already computed at Stage 5 and discarded; the only question is where they are stored. Carrying them on the row adds no transport, no extra I/O, and no second source of truth. The display name is already produced by Stage 4 and dies at the same seam. `buildSearchResponse` is the one function that already composes two stages' outputs (it reads `result.Availability.Degraded` and `result.Ranking.Ranked`), so it is the natural home for both joins. | **A gateway-side lookup of core's availability HTTP surface** (rejected: the gateway has no HTTP client to core, so it would first need a new transport, a base-URL env var, and a bearer story; and it is an N+1 of up to ten extra calls inside a five-second deadline, re-deriving the window in calendar-date units, so the card could show slots that are not the slots that admitted the provider); **a new core batch endpoint** (rejected: every objection above, plus a new public contract to design and authorize); **threading the name and the slots through `ranking.Candidate` into `ranking.RankedCandidate`** (rejected: it adds presentation and availability concerns to a scoring module and widens `ranking`'s surface for facts other stages already produced). |
| 2026-10-21 | **`AvailabilityState` distinguishes UNAVAILABLE from UNKNOWN rather than reporting an empty slot list for both.** | Stage 5's degraded path returns **before** any `GenerateSlots` call ([`engine.go:89-99`](../../apps/core/internal/schedule/engine.go#L89)), so in that case **no slot was verified for anyone** — that is an absence of evidence, not a verified negative. A provider whose every in-window slot is already booked **does** survive the filter (the predicate counts all slots), so "read and none free" is a real, reachable state. Two distinct facts need two distinct values, and the gateway maps `UNSPECIFIED` to `'unknown'` so a core that omits the field can never produce a false `'available'`. | **One `NONE` state for both** (rejected: it would let a degraded search read as "this provider has no availability", which is a false negative presented as a fact — the exact conflation the card copy would then bake in); **omitting the state and letting the slot list speak** (rejected: an empty list cannot distinguish "none free" from "could not read", and the gateway would have to re-derive the distinction from a field it does not have). |
| 2026-10-21 | **The gateway TS stub is regenerated into a scratch directory and only the search file is copied in.** | The committed generated files carry the header `v2.12.4` while the installed plugin is `2.12.3` (the two lockfiles disagree — `package-lock.json` pins 2.12.3, `bun.lock` pins 2.12.4). Regenerating in place rewrites the version header in all ten generated files, which is churn outside this slice's logical change. Copying only the search file keeps the commit to one file; the copied file's header reads `v2.12.3`, which is the tool that actually produced it. | **Regenerating all ten files in place** (rejected: nine files of pure version-header churn in a commit whose subject is the slot contract); **hand-editing the copied file's header back to `v2.12.4`** (rejected: it would make the file claim a tool version that did not produce it); **installing `ts-proto@2.12.4` to match** (rejected: it changes `package.json` and both lockfiles in a shared tree for a comment — a dependency change outside this slice's scope; named as a follow-up). |
| 2026-10-21 | **`ShapeBookableSlots` drops a non-bookable slot rather than marking it.** | A booked or held slot carries instants that would expose another consumer's booking. Core's own HTTP consumer path already enforces exactly this rule ([`query.go:1054-1062`](../../apps/core/internal/availability/query.go#L1054) keeps only bookable slots, and the key allowlist at [`query.go:1091-1098`](../../apps/core/internal/availability/query.go#L1091) emits only `provider_id`, `start_utc`, `end_utc`). Putting the projector in the `availability` package gives the pipeline and the HTTP path one owner for the rule. | **Emitting the booked slots with a `bookable: false` flag** (rejected: the flag does not un-leak the instants — the leak is the slot's existence and time); **keeping the internal `Slot` struct on the wire** (rejected: it carries `HoldID`, `Name`, `Reason`, `Status` and `IsBlocking` — a provider's private console label and another consumer's booking identifier). |
| 2026-10-21 | **AC7 is re-anchored: the AI's HAND-WRITTEN source only, and COMMITTED history rather than the working tree.** | The promotion review's technical lane measured the old bar as **false of the tree in both directions**: `grep -rc "RankedCandidate" apps/ai/src` is **not** zero (the gitignored generated stub `apps/ai/src/gen/csprng/search/v1/search_pb2.py` embeds the whole proto descriptor by construction, so the message name appears there), and the old second clause `git diff --name-only HEAD -- apps/ai/` inspects the **working tree**, where a foreign lane's uncommitted `apps/ai/scripts/dev.sh` makes it red for a reason outside this slice — while a **committed** change under `apps/ai/` would have passed it. The new bar excludes the generated tree, greps only hand-written Python, and reads **committed history** since the cut commit. | **Keeping the old bar** (rejected: its stated expectation is false of the tree and its exit code is 0 today, so it is a vacuous green); **deleting `apps/ai/src/gen` to make the old bar true** (rejected: the directory is a gitignored build output the AI runtime needs, and deleting it would be a foreign change outside this slice). |
| 2026-10-21 | **The `internal/server` suite requires the sanctioned scratch venue, and this slice's Prerequisites now say so.** | The promotion review's technical lane measured `go test ./apps/core/internal/server/... -count=1` **failing** in a default shell — two tests that **fail, never skip** when `CSPRNG_RLS_TEST_DATABASE_URL` is unset (`deny_path_telemetry_test.go:67`, `pipeline_wiring_observability_test.go:124`) — and the same command **passing** (`ok … 14.809s`) with the sanctioned DSN from `docs/house-rules.md`. The previous Prerequisites text claimed "the core tests in scope are hermetic unit tests", which is false for this package. The Prerequisites now name the venue, how to reach it, who owns it, and the stop line. | **Leaving the bars unprefixed** (rejected: the close bar would be red for a reason that has nothing to do with the work, and a red bar a slice cannot meet is not a close bar); **pointing the suite at the durable cluster on 5432** (rejected: that cluster grants superuser, so an RLS assertion there is vacuous — the port split exists precisely to prevent it); **provisioning a private venue** (rejected: it collides across lanes and orphans state nobody cleans up). |
| 2026-10-21 | **The proto-boundary instant format and the slot-map join key are pinned in this ticket's Implementation details.** | The promotion review's technical lane graded the impl details B+ and named two gaps where an implementer would have had to invent a decision, both of which fail **silently** rather than loudly: the instant format crossing the proto boundary, and the string domain the slot map is keyed by. The parent fixes them and this ticket repeats them where the implementer works, so neither is left to discretion. | **Leaving the format to the implementer** (rejected: `RFC3339` truncates a sub-second instant and `RFC3339Nano` does not, and the parent's example already renders identically under the latter); **re-parsing the key with `uuid.Parse` at the seam** (rejected: both sides already carry the same canonical string from Stage 4, and a re-parse is a second place for a mismatch to hide). |
| 2026-10-21 | **AC9's go clause is SCOPED to this slice's three packages, and the corpus-wide run is a recorded baseline rather than a close bar — and the `ranking` boundary premise is restated accurately.** | The promotion review's pass-3 technical lane measured the corpus-wide `go test ./apps/core/...` as **red in every form**: with the venue DSN, `internal/db`, `internal/s5campaign` and `internal/s5split` refuse to run unless the destructive-chain consent arm `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1` is set — and arming it would apply the committed chain to the shared scratch venue — while `internal/journey`'s `TestBunAdapterIntegration` fails for want of a migrated database regardless of the env; without the DSN, four packages refuse for want of a venue. So AC9's bar could not exit 0 in any form, which is the promotion procedure's own "a bar that demands an outcome no artifact produces is unmeetable, not the work incomplete". The scoped packages measure `schedule 100.0%`, `availability 68.4%`, `server 78.4%` — all above the 60% `internal/` floor — and the parent's AC4 already used this form. The lane also found that the earlier Risks sentence claiming the foreign `mint_test.go` was "the ONLY reason" the corpus run is red was **false**: six packages fail, and three of them fail precisely because the DSN prefix the old bar added trips the armed-pair guard. The `ranking` boundary premise is restated to the parent's accurate wording — the package is free of any `internal/availability` dependency (verified), but it is **not** standard-library-only: `ranking/search_gate.go` already imports `internal/authz` and the generated `searchv1`, and `ranking/weights.go` imports `internal/authz`. | **Arming `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1` to make the corpus run green** (rejected: it authorises `internal/db` to apply the destructive committed chain to the SHARED scratch venue — a shared-infra mutation outside a read-only lane's remit, and the house rules forbid improvising venue access); **keeping the corpus-wide run as a close bar** (rejected: it cannot exit 0 in any form, so it is not a bar); **claiming the foreign `mint_test.go` is the only cause** (rejected: measured false — six packages fail, and three of them fail because of the DSN the old bar itself added). |

## Acceptance criteria

- [ ] **AC1** — The proto carries the new message, the new enum, and the three new `RankedCandidate` fields.
  - Bar: `grep -c "message TimeSlot" proto/csprng/search/v1/search.proto` = 1 AND `grep -c "enum AvailabilityState" proto/csprng/search/v1/search.proto` = 1 AND `grep -c "repeated TimeSlot slots = 6;" proto/csprng/search/v1/search.proto` = 1 AND `grep -c "AvailabilityState availability_state = 7;" proto/csprng/search/v1/search.proto` = 1 AND `grep -c "int32 slot_count = 8;" proto/csprng/search/v1/search.proto` = 1.
- [ ] **AC2** — The regenerated Go stub carries the new types.
  - Bar: `grep -c "func (x \*RankedCandidate) GetSlots()" apps/core/internal/grpc/pb/csprng/search/v1/search.pb.go` = 1 AND `grep -c "func (x \*RankedCandidate) GetAvailabilityState()" apps/core/internal/grpc/pb/csprng/search/v1/search.pb.go` = 1 AND `grep -c "func (x \*RankedCandidate) GetSlotCount()" apps/core/internal/grpc/pb/csprng/search/v1/search.pb.go` = 1 AND `grep -c "AvailabilityState_AVAILABILITY_STATE_AVAILABLE" apps/core/internal/grpc/pb/csprng/search/v1/search.pb.go` ≥ 1.
- [ ] **AC3** — The regenerated gateway TS stub carries the new types, and the other nine generated files are untouched.
  - Bar: `grep -c "export interface TimeSlot" apps/gateway/src/proto/csprng/search/v1/search.ts` = 1 AND `grep -c "export enum AvailabilityState" apps/gateway/src/proto/csprng/search/v1/search.ts` = 1 AND `for f in $(find apps/gateway/src/proto -name '*.ts' ! -path '*search/v1/search.ts'); do grep -q 'protoc-gen-ts_proto  v2.12.4' "$f" || exit 1; done` → exit 0.
- [ ] **AC4** — The core projects the bookable slots, and `FilterResult` carries them.
  - Bar: `grep -c "type BookableSlot struct" apps/core/internal/availability/ports.go` = 1 AND `grep -c "func ShapeBookableSlots" apps/core/internal/availability/ports.go` = 1 AND `grep -c "Slots map\[string\]\[\]availability.BookableSlot" apps/core/internal/schedule/engine.go` = 1 AND `go test ./apps/core/internal/schedule/... ./apps/core/internal/availability/... -count=1` → exit 0.
- [ ] **AC5** — The ranked row carries the display name and the availability state, per the parent's state table.
  - Bar: `grep -c "MaxSlotsPerCard" apps/core/internal/server/pipeline_wiring.go` ≥ 1 AND `grep -c "DisplayName" apps/core/internal/server/pipeline_wiring.go` ≥ 1 AND `CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable' go test ./apps/core/internal/server/... -count=1` → exit 0, and the `internal/server` suite asserts the four-row state table (available / unavailable / unknown-degraded / unknown-nil-availability) and a non-empty display name.
- [ ] **AC6** — The gateway's card carries the availability object, and the mapper is fail-safe on an unset state.
  - Bar: `grep -c "availability: ProviderAvailability" apps/gateway/src/discovery/dto.ts` = 1 AND `grep -c "ProviderAvailabilityState" apps/gateway/src/discovery/dto.ts` ≥ 1 AND `npx nx run gateway:test -- --testPathPatterns=discovery --silent` → exit 0, and the `discovery` suite asserts that an `UNSPECIFIED` state maps to `'unknown'`.
- [ ] **AC7** — The AI service is untouched by the additive proto change.
  - Bar: `! grep -rq "RankedCandidate" apps/ai/src --include='*.py' --exclude-dir=gen` → exit 0 (no hand-written AI source names the message; the gitignored generated stub `apps/ai/src/gen/**` is excluded because it embeds the whole proto descriptor by construction) AND `git log --oneline 199ef5970ab65391319d78263dd82667092d82f5..HEAD -- apps/ai/` → empty (no committed change under `apps/ai/` since the cut; committed history, not the working tree, because a foreign lane has an uncommitted `apps/ai/scripts/dev.sh` that a working-tree diff would report).
- [ ] **AC8** — The static gates are clean.
  - Bar: `go vet ./apps/core/...` → exit 0 with no output AND `npx tsc --noEmit -p apps/gateway/tsconfig.json` → exit 0.
- [ ] **AC9** — The scoped suites are green with coverage on the committed tree.
  - Bar: `CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable' go test ./apps/core/internal/server/... ./apps/core/internal/schedule/... ./apps/core/internal/availability/... -count=1 -coverprofile=coverage.out` → exit 0 AND `npx nx run gateway:test -- --testPathPatterns=discovery --silent` → exit 0. The go clause is **scoped to this slice's packages** on purpose, matching the parent's AC4: the corpus-wide `go test ./apps/core/...` is **red by construction** — `internal/db`, `internal/s5campaign` and `internal/s5split` refuse to run unless the destructive-chain consent arm `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1` is set (and arming it would apply the committed chain to the shared scratch venue), and `internal/journey`'s `TestBunAdapterIntegration` fails for want of a migrated database regardless of the env. The scoped packages' measured coverage is `schedule 100.0%`, `availability 68.4%`, `server 78.4%` — all above the 60% `internal/` floor. **The unscoped run is a recorded baseline, not a close bar** (the `TKT-106t` / `TKT-106y` precedent: a scoped green, not a corpus-wide green). **Known baseline:** the gateway project has one committed-tree suite red at HEAD that this slice cannot produce — `apps/gateway/src/auth/auth.controller.spec.ts` (3 failures in "proxy transparency", traced to commit `188aeb7d`). The bar is scoped to this slice's own suite, and the baseline is recorded so a reader can tell it apart from a regression.
- [ ] **AC10** — This ticket's `Status` is `done`, with the commit SHA and the QA rows cited in `## Audit`.
  - Bar: `grep -c 'Status:\*\* done' docs/tickets/TKT-290b-ranked-row-name-and-bookable-slots.md` = 1.

## Verification

- **The slot discard, proved at the source.** `Engine.Filter` calls `availability.GenerateSlots` and appends only the candidate ([`engine.go:106-114`](../../apps/core/internal/schedule/engine.go#L106)); `FilterResult` has no slots field ([`engine.go:35-46`](../../apps/core/internal/schedule/engine.go#L35)). AC4's bar proves both facts are gone.
- **The display-name loss, proved at the source.** `buildSearchResponse` sets only four fields on the row ([`pipeline_wiring.go:482-489`](../../apps/core/internal/server/pipeline_wiring.go#L482)); the gateway maps `name: candidate.displayName` ([`dto.ts:279`](../../apps/gateway/src/discovery/dto.ts#L279)); the web drops an empty name ([`page-pipeline-demo.tsx:108-109`](../../apps/web/src/app/page-pipeline-demo.tsx#L108)). AC5's bar requires a non-empty display name on the ranked row, and AC6 requires the gateway's mapper to carry it through.
- **The state table, proved.** AC5's bar requires the core suite to assert all four rows of the parent's state table — including the degraded row, where `Engine.Filter` returns before generating any slot.
- **The codegen, proved in both directions.** AC2's bar reads the regenerated Go stub's own getters; AC3's bar reads the regenerated TS stub's own interface **and** proves the other nine generated files were not rewritten.
- **The AI, proved inert.** AC7's bar greps the AI's own source for `RankedCandidate` and requires no file under `apps/ai/` to have changed.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-21 | supervisor (cutter) | Cut commit: `199ef5970ab65391319d78263dd82667092d82f5` | TKT-290b cut; its index row landed in the same commit; five corpus gates green for this slice |
| (pending) | testing | QA gate: `CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable' go test ./apps/core/internal/server/... ./apps/core/internal/schedule/... ./apps/core/internal/availability/... -count=1 -coverprofile=coverage.out` + `npx nx run gateway:test -- --testPathPatterns=discovery --silent` | (pending) |
| (pending) | QA | Static gate: `go vet ./apps/core/...` + `npx tsc --noEmit -p apps/gateway/tsconfig.json` + impl-detail grade (A+ to F, B- floor) | (pending) |
| (pending) | devops-qa | **Doc-integrity gate (FINAL gate, read-only):** `node scripts/gate-doc-integrity.mjs` | (pending) |
| (pending) | team lead | Close verdict + commits | (pending — ACs x/y ticked, Status → done) |

## Risks / open questions

- **The Stage-5 predicate admits providers with no bookable availability.** The survival test counts **all** slots, including booked ones ([`engine.go:112`](../../apps/core/internal/schedule/engine.go#L112)), so a provider whose every in-window slot is taken still appears, now with `state: "unavailable"`. This slice reports the fact and does not change the predicate. Follow-up (owner: product + backend-lead; needs a product ruling): should Stage 5 require at least one **bookable** slot?
- **The generated TS header will diverge from its nine siblings.** The copied `search.ts` records `v2.12.3`; the others record `v2.12.4`. That is the tool that produced it. Follow-up (owner: devops-ci): reconcile `package-lock.json` (2.12.3) and `bun.lock` (2.12.4) on `ts-proto` and regenerate the whole set in one commit.
- **The display-name join is a behaviour change.** Cards that have never rendered before will start rendering. It is the intent of this ticket, and the parent's ACs are what prove it.
- **A shared tree is in use, and THREE of the foreign edits sit exactly where this slice works.** At the promotion review the working tree carried, uncommitted and belonging to other lanes: a `fmt.Println("resp:", resp)` at `apps/core/internal/server/pipeline_wiring.go:506` — **inside `buildSearchResponse`, the function this slice edits** — a `console.log(out)` at `apps/gateway/src/discovery/discovery.controller.ts:107` — inside the ranked handler — and a foreign `TestMintDemoAC10` in `apps/core/internal/authz/mint_test.go` (+53 lines, absent from HEAD) whose token carries `exp == iat` and therefore fails with `authz: invalid claims: token expired`. That third one is **one of six** reasons the corpus-wide `go test ./apps/core/...` is red today: the measured failing set is `internal/authz` (the foreign `TestMintDemoAC10`), `internal/models` (another lane's uncommitted `apps/core/internal/models/tenant.go`), `internal/db` (4 RLS tests that refuse to run without the destructive-chain consent arm `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1`), `internal/s5campaign` (7) and `internal/s5split` (4) (the same armed-pair guard), and `internal/journey` (1, `TestBunAdapterIntegration` — env-independent, it needs a migrated database). **This slice's close bar is therefore scoped to its own packages** (AC9), and the corpus-wide run is a recorded baseline rather than a gate. **Escalate an interleave; never sweep.** The slice stages by explicit pathspec and never stages another lane's hunk.
- **No live-venue proof.** Hard rule 5 forbids an agent from starting services without an explicit instruction, so this slice's evidence is unit-level plus the composed parent proof, not a browser walk.

## Files touched (TKT-290b)

- `proto/csprng/search/v1/search.proto` — the `TimeSlot` message, the `AvailabilityState` enum, the three `RankedCandidate` fields (pending)
- `apps/core/internal/grpc/pb/csprng/search/v1/search.pb.go` — regenerated Go stub (pending)
- `apps/gateway/src/proto/csprng/search/v1/search.ts` — regenerated TS stub (pending)
- `apps/core/internal/availability/ports.go` — `BookableSlot`, `ShapeBookableSlots` (pending)
- `apps/core/internal/schedule/engine.go` — `FilterResult.Slots` and the projection in `Filter` (pending)
- `apps/core/internal/server/pipeline_wiring.go` — `MaxSlotsPerCard`, the join, the state table (pending)
- `apps/core/internal/schedule/engine_test.go` — the slot-projection and degraded-path tests (pending)
- `apps/core/internal/server/pipeline_wiring_test.go` — the state-table and display-name tests (pending)
- `apps/gateway/src/discovery/dto.ts` — `ProviderCard.availability` and the mapper (pending)
- `apps/gateway/src/discovery/discovery.controller.spec.ts` — the card-mapping test and the stub fixtures (pending)
- `docs/tickets/TKT-290b-ranked-row-name-and-bookable-slots.md` — this ticket (`199ef597`; this edit)
- `docs/tickets/README.md` — index row (`199ef597`)
- `docs/sessions/2026-10-21.md` — the cut session section (`199ef597`)
