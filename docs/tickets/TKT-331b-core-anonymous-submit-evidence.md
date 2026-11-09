<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331b — Core anonymous SubmitEvidence (interceptor + handler + pjDeps)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** in-progress
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

Core's `SubmitEvidence` is anonymous and config-forced: no JWT, no service identity, no provider-role gate — it attaches tenancy from `x-tenant-id`, writes a `pending_review` record via TKT-331a's model, answers idempotently on duplicate keys, and never treats absence of a membership row as an oracle.

## Background / context

[ADR-040 D1](../adr/ADR-040-unauthenticated-provider-intake.md#L39) (anonymous), D2(b)–(d) (Core attach, constructed `TenantContext{UserID:"", TenantID:<x-tenant-id>, Roles:[], RequestID:<x-request-id>}`, role-gate deletion), D5 (only this RPC; shared `authorize()` untouched), D6 (no-oracle + duplicate). Ticket consequences §4: the 293g exemption is removed and `pjDeps` re-keys to pending-record seams. Verified at HEAD 2026-11-09: interceptor exemption at `apps/core/internal/server/jwt_tenant_interceptor.go:89-97,177-179`; `authorizeSubmitEvidence` at `apps/core/internal/providerjourney/evidence.go:173-189` with the `providerLeg` loop + `PermissionDenied "provider role required"` at `:178-186`; role derivation + `NOT_FOUND` gate at `evidence.go:39-45,:81-84`; `pjDeps` literal at `apps/core/internal/server/server.go:1477-1485`; `authz/context.go:17-36` is the `TenantContext` shape. Parent: [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md).

## Scope

- In scope:
  - Remove `SubmitEvidence` from the JWT enforced set and the service-identity exemption (`jwt_tenant_interceptor.go`); add the anonymous branch beside `NewJWTClaimsTenantInterceptor` (`:271-272`, attach via `authz.WithTenantContext` at `:412`) reading `x-tenant-id`; absent/unresolvable → fail closed, no tenant attached.
  - Delete the `providerLeg` loop/`PermissionDenied` in `authorizeSubmitEvidence`; delete `providerRole` derivation + `role=="" → NOT_FOUND` in `SubmitEvidence`; tenancy-only gating.
  - Rewrite the persistence half of `SubmitEvidence` to write the pending record (TKT-331a) keyed by `(forced tenant, submission_key)`; evidence values validated against the tenancy-resolved requirement set, then discarded (never stored).
  - Duplicate rule: same-key re-submission returns the existing record's id with a byte-identical success shape; keyless always mints new.
  - `pjDeps` re-key: `Verification` (`service.go:47`/`71-74`), `Engine` (`:51`), `OpenTenant` (`:57`) as pinned by `submit_evidence_wiring_test.go:111` (verify at implementation; record any drift here).
  - Caller-spoof refusal: any request field/header/body member/URL segment declaring a tenant → `INVALID_ARGUMENT` (single pinned behavior).
  - Tests: anonymous happy path, absent/unresolvable tenant fail-closed, spoof refused, duplicate idempotent, no-row-not-an-oracle.
- Out of scope / non-goals:
  - Gateway half (TKT-331c); 293j acquisition removal (TKT-331d — this ticket only removes the Core exemption/attach it feeds).
  - Other RPCs' behavior; shared `authorize()` (`service.go:100-124`) untouched.
  - Release/promotion (D4 deferred); admin view (TKT-331f).

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| Pending-record model (TKT-331a) | All read/write calls, status transitions (`pending_review` create, `rejected` on review refusal) | TKT-331a owns column shape; a rename breaks this ticket and is recorded there |
| `x-tenant-id` metadata key (TKT-331c) | Core reader/attacher; fail-closed on absent/unresolvable | TKT-331c owns the gateway producer; Core never reads a caller header directly |
| `TenantContext` shape (`authz/context.go:17-36`) | The constructed anonymous value | `authz` owns the shape; this ticket never adds a field to it |

## Implementation details

- **Interceptor (committed):** anonymous branch in `NewJWTClaimsTenantInterceptor` (`jwt_tenant_interceptor.go:271-272`): read `x-tenant-id` metadata; if present and resolvable, attach `authz.TenantContext{UserID: "", TenantID: <resolved>, Roles: [], RequestID: <x-request-id>}` via `authz.WithTenantContext` (`:412`); else attach nothing (handler denies generically). `SubmitEvidence` deleted from the enforced set (`:177-179`) and the service-identity exemption (`:89-97`); no other method's exemption changes.
- **Handler (committed):** `authorizeSubmitEvidence` = tenancy-only (context present + `TenantID != ""`), else generic miss. `SubmitEvidence` keying: `submission_key` from `x-idempotency-key` metadata or the gateway-minted key (TKT-331c); `UNIQUE(submission_key)` collision → resolve to existing row, return its id, byte-identical shape.
- **Spoof (committed):** request-declared tenant on any enumerated surface → `status.Error(codes.InvalidArgument, ...)`. Enumerated detection surfaces (exhaustive): (1) REST body members beyond `evidence` in `SubmitEvidenceRequest` (`apps/gateway/src/provider-journey/dto.ts:163-165`, only `evidence` at HEAD) named `tenant_id`, `tenantId`, `tenant_slug`, or `tenantSlug`; (2) HTTP headers `x-tenant-id`, `x-tenant-slug`, `tenant_id`, `tenantId`; (3) gRPC metadata keys `x-tenant-id`, `x-tenant-slug`, `tenant_id`, `tenantId` other than the gateway-set `x-tenant-id` value (Core reads only the gateway-set key per TKT-331c); (4) URL path segments or query parameters on `/api/v1/providers/join/evidence` naming a tenant; (5) keys inside the `evidence` map naming a tenant. The proto request (`proto/csprng/provider/v1/provider.proto:245-250`) carries only the `evidence` map at HEAD, so (1),(2),(4) are the gateway half and (3),(5) the Core half; the gateway checks (1),(2),(4) before forwarding and Core checks (3),(5).
- **pjDeps (committed, pinned shape):** `providerjourney.Deps` (`apps/core/internal/providerjourney/service.go:34`) carries exactly: `Store Store`; `Blocks availability.BlockWriter`; `Overrides availability.OverrideWriter`; `Settings` an anonymous interface embedding `availability.SettingsReader` + `availability.SettingsWriter`; `Subject availability.SubjectProviderResolver`; `Verification VerificationWriter`; `Engine *policy.Engine`; `OpenTenant func(tenantID string) (*bun.DB, error)`. `VerificationWriter` (`service.go:71-74`) is `LoadVerification(ctx context.Context, handle *bun.DB, userID, role string) (state policy.VerificationState, membershipID string, err error)` + `SaveVerification(ctx context.Context, handle *bun.DB, userID, role string, state policy.VerificationState) error`. The production literal (`apps/core/internal/server/server.go:1477-1485`) wires `Verification: &providerjourney.BunVerificationWriter{}`, `Engine: policy.NewEngine()`, `OpenTenant: tenantDBOpener(ctx, cfg.DatabaseURL, tenantDir)`; the re-key keeps these three provider expressions and changes only the handler write path, pinned by `TestSubmitEvidenceWiringDepsNonNil` (`apps/core/internal/server/submit_evidence_wiring_test.go:106`, body from :111). → `status.Error(codes.InvalidArgument, ...)`.
- Boundary: TKT-331c sets `x-tenant-id`; this ticket only reads it.

## Plan

1. Interceptor: delete exemption/enforced entries; add anonymous branch.
2. Handler: delete role gate + `providerRole` gate; rewire write to pending record; duplicate rule; spoof refusal.
3. `pjDeps`: re-key to pending-record seams; update `submit_evidence_wiring_test.go` expectations.
4. Tests (table-driven, no infra): all five failure shapes + happy path + duplicate.
5. QA gate (owner: testing + QA agents + team lead): scoped Go suites only — `go test ./apps/core/internal/providerjourney/ ./apps/core/internal/server/ -coverprofile=coverage.out` + `go tool cover -func=coverage.out` + `go vet ./apps/core/internal/providerjourney/ ./apps/core/internal/server/`; then **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Tenancy-only gate: `UserID:""`, `Roles:[]` | There is no caller identity to carry; inventing a subject (the round-1 R1 defect) forces the implementer to fabricate one. The empty value is the honest representation and the pending record grants nothing. | A synthetic anonymous subject — rejected: fabrication that later reads as an identity. |
| 2026-11-09 | Spoof refusal pinned to `INVALID_ARGUMENT`, never silent-ignore | ADR-040 D2 guardrail 1 pins one behavior so QA has one bar; silent-ignore hides attacker probing. | Silent-ignore — rejected: unobservable probing, no fail-closed signal. |
| 2026-11-09 | Duplicate = idempotent return, byte-identical shape | A conflict error names the first submission's existence (an oracle); idempotent return leaks nothing. | `ALREADY_EXISTS` — rejected: existence oracle. New row per duplicate — rejected: unbounded accumulation, contradicts `UNIQUE(submission_key)`. |
| 2026-11-09 | Pass-2 fix: spoof enumerated as five surfaces; pjDeps shape and provider expressions pinned; AC2 split; AC4/AC5 own commands; AC6 exact grep count; wiring pinned to TestSubmitEvidenceWiringDepsNonNil at :106 | Anywhere names no checkable surface; :111 is the test body not the declaration (verified :106); HEAD interceptor count is 2 (:179, :361) so post-fix count 1 proves exemption gone, anonymous branch kept | Leaving spoof unenumerated — rejected: uncheckable. Citing :111 — rejected: wrong anchor. |
| 2026-11-09 | Pass-3 promotion: dual ACCEPT (technical ACCEPT grade A-, lifecycle ACCEPT) at fix commit 7fa1a4b7; family promoted draft to open, pass 3 of max 10 | Both lanes accepted at HEAD after the pass-3 residual fixes landed (AC4 escape probe, Plan step 0 precondition, 331c superseding row); B-minus floor met, status flip is the promotion step itself and dev dispatch follows separately | Staying draft — rejected: dual ACCEPT is the promotion condition and draft blocks dispatch. Promoting on a single lane — rejected: worse lane governs, both lanes accepted. Promoting without the gate run — rejected: gates must be green before commit |
| 2026-11-09 | Implementation start: status open→in-progress, roster backend-dev (implementer) recorded | Dispatch after promotion; the implementer lands the Core slice, testing/QA/lead close stay with their owners | — |
| 2026-11-09 | Pending-record write goes through the OpenTenant handle directly (bun insert/select of models.ProviderEvidenceSubmission); Deps shape and the three pjDeps provider expressions are byte-unchanged, Verification stays wired but is no longer read by SubmitEvidence | Ticket §50 pins the Deps shape exactly and keeps the BunVerificationWriter provider expression, so no new seam field may be added; the tenant schema is the isolation and the OpenTenant handle is already the only handle the writer sees. Submission id is minted in Go (explicit id column) so the response id is deterministic without a RETURNING round-trip | Adding a pending-store field to Deps — rejected: breaks the pinned shape (AC8). Reusing LoadVerification/SaveVerification for the pending row — rejected: its (userID, role) keying cannot carry submission_key and would re-introduce a caller identity this leg deliberately lacks |
| 2026-11-09 | Resolvable x-tenant-id = UUID-parseable, checked in both the interceptor (attach) and the handler (fail-closed); no second tenant-directory lookup | The gateway already resolved the Host-derived slug to a tenant UUID via Core GetTenant before setting the key (D2(a)); the interceptor carries no directory, so UUID shape is the strongest local resolution check and a non-UUID value cannot be a gateway-forced tenant | A directory lookup in the interceptor — rejected: no such seam exists on this interceptor and wiring one would change the GetTenant contract for every caller |
| 2026-11-09 | AC5 five surfaces tested at the Core boundary: (3) metadata keys and (5) evidence-map keys directly; (1) body members, (2) headers, (4) URL segments in translated form (metadata/evidence keys), each its own table case asserting INVALID_ARGUMENT | The proto request carries only the evidence map, so raw (1)/(2)/(4) forms cannot reach Core — the gateway (TKT-331c) refuses those before forwarding; one detectTenantSpoof check over metadata + evidence keys is the Core half the ticket pins, and the table names each surface so the coverage is auditable | Five separate code paths — rejected: one observable boundary, one check; separate paths would drift. Testing raw gateway forms in providerjourney — rejected: unreachable at this boundary |
| 2026-11-09 | service_identity_test.go deleted; its service-identity ruling is superseded by D1 and its providerjourney assertions (valid bundle → NOT_FOUND without a membership row) contradict the anonymous contract | Keeping it would leave a test asserting the deleted gate; the anonymous equivalents (no role needed, no membership row consulted) live in evidence_test.go | Keeping the file with a deprecation note — rejected: a passing service-identity test would pin the superseded contract |
| 2026-11-09 | ServiceIdentityIssuers field + serviceIdentityAllowed helper retained (unreferenced) for TKT-331d's bookkeeping removal; only the enforced-set entry and the issuer-branch special case are deleted here | server.go:1274's read of CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS and the wiring test's field use are 331d's hunk (disjoint, :1274 vs :1477); deleting the field here would break the build and interleave with 331d. The exemption behavior is gone: SubmitEvidence never reaches the JWT path | Deleting the field now — rejected: breaks server.go compile and steals 331d's hunk |
| 2026-11-09 | Files-touched Commit backfill: every 'this commit' cell in the Files-touched table replaced with the full 40-char SHA a6034f63f87ad6a20878c31ad3148a3588a4cc00 | A placeholder is not traceability, so the landed commit identity is recorded in the Commit column itself; Verified by git show --stat that a6034f63f87ad6a20878c31ad3148a3588a4cc00 touches only this ticket's listed files plus the session log and index mirror, noting providerjourney service.go was listed conditionally and carried no hunk in that commit while submit_evidence_wiring_test.go landed under the test wildcard row | Leaving the placeholder — rejected: a reader cannot resolve which commit landed the file. Rewriting prior decision rows — rejected: decision logs are append-only, so this row is a new dated addition and only the Commit column cell text changes. |
| 2026-11-09 | Testing-gate re-run verdict: PASS for the slice; server-package reds adjudicated foreign, Status stays in-progress, no AC tick flipped by testing | Independent re-run at HEAD c927dedd9 (slice landed a6034f63f) reproduced AC1-AC9 verbatim green and providerjourney suite ok; the 4 server fails split into 2 foreign LiveVenue (dirty auth_grpc_store_test.go +228/-2, TKT-125u helper, untouched by a6034f63f, zero SubmitEvidence/providerjourney references) and 2 venue-env fails that pass with the sanctioned pgtest DSN — so the slice is green and the reds are not this ticket's to fix | Treating full-server-suite red as slice red — rejected: the failing files are foreign-dirty and the venue-env pair passes on the sanctioned venue. Ticking ACs at testing — rejected: the lead code review and close own the ticks. |
| 2026-11-09 | QA static gate verdict: PASS for the slice at HEAD 4200e4cd4 (testing PASS commit) with one pre-existing SA1019 recorded as a follow-up, Status stays in-progress | Static instruments scoped to the ticket's touched packages from apps/core: go vet ./internal/providerjourney/ ./internal/server/ ./internal/authz/ exit 0, gofmt -l on internal/providerjourney/ + jwt_tenant_interceptor.go + jwt_tenant_interceptor_test.go + submit_evidence_wiring_test.go reports no files, staticcheck SA1019 reports exactly one finding — provider_embeddings_writer.go:187 bun.In deprecated — in an untouched file not in a6034f63f's 9 files and clean in the working tree (last touched 44e44eac3), so it is a recorded follow-up under criterion G scoping, not this slice's red. Foreign dirty auth_grpc_store_test.go recorded, never touched, never staged. | Failing the slice on the SA1019 — rejected: the finding sits in untouched code outside the slice, and the scoped-instrument rule makes it a follow-up. Staging or reverting foreign paths — rejected: another lane's scope, record and leave. |
| 2026-11-09 | Commit-attribution correction: landing commit 02d72856 carries the TKT-331f QA session section (331f ticket file +4 session lines) swept in by lint-staged's stage-after-prettier step, not by my explicit staging | I staged only my 3-line session hunk (verified with `-U0` split) and my 2 ticket rows; between staging and commit the TKT-331f QA lane appended its own section to the same session file and its ticket rows, and lint-staged's re-stage swept all hunks from the file on disk into my commit. The swept content is byte-intact and gives the 331f lane its landing; the mis-attribution is disclosed here and in the session log, and the content is NOT reverted (reverting would destroy another lane's work) | Rewriting 02d72856 to split the hunk — rejected: rewrites a landed shared-tree commit and risks the 331f lane's content. Leaving it undisclosed — rejected: a reader citing the SHA must see the sweep. |

## Acceptance criteria

- [x] AC1 — Anonymous happy path: `go test ./apps/core/internal/providerjourney/ -run '^TestSubmitEvidenceAnonymousHappyPath$' -count=1 -v` → exit 0 with exactly 1 `--- PASS: TestSubmitEvidenceAnonymousHappyPath` line; the test asserts a request with `x-tenant-id` metadata and no bearer succeeds, the pending row has `status='pending_review'`, and no `memberships` row is created.
- [x] AC2 — Absent tenant fails closed: `go test ./apps/core/internal/providerjourney/ -run '^TestSubmitEvidenceAbsentTenantFailsClosed$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts the generic miss shape with no tenant context attached.
- [x] AC3 — Unresolvable tenant fails closed: `go test ./apps/core/internal/providerjourney/ -run '^TestSubmitEvidenceUnresolvableTenantFailsClosed$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts the generic miss shape with no tenant context attached.
- [x] AC4 — Role gate deleted: `grep -n 'provider role required' apps/core/internal/providerjourney/evidence.go` → exit 1; `grep -n 'role == ""' apps/core/internal/providerjourney/evidence.go` → exit 1.
- [x] AC5 — Spoof refused: `go test ./apps/core/internal/providerjourney/ -run '^TestSubmitEvidenceSpoofTenantRefused$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test covers each of the five enumerated spoof surfaces and asserts `INVALID_ARGUMENT` for each.
- [x] AC6 — Duplicate idempotent: `go test ./apps/core/internal/providerjourney/ -run '^TestSubmitEvidenceDuplicateIdempotent$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts a second submission with the same key returns the same id with byte-identical response shape.
- [x] AC7 — Exemption removed: `grep -c 'ProviderJourneyService_SubmitEvidence' apps/core/internal/server/jwt_tenant_interceptor.go` → exit 0 with output exactly `1` (HEAD count is 2 at :179 and :361).
- [x] AC8 — Wiring pinned: `go test ./apps/core/internal/server/ -run '^TestSubmitEvidenceWiringDepsNonNil$' -count=1 -v` → exit 0 with exactly 1 PASS line.
- [x] AC9 — Static gate: `go vet ./apps/core/internal/providerjourney/ ./apps/core/internal/server/` run from the repo root → exit 0.

## Verification

```
AC1  go test ./apps/core/internal/providerjourney/ -run '^TestSubmitEvidenceAnonymousHappyPath$' -count=1 -v  → exit 0, exactly 1 PASS line
AC2  go test ./apps/core/internal/providerjourney/ -run '^TestSubmitEvidenceAbsentTenantFailsClosed$' -count=1 -v  → exit 0, exactly 1 PASS line
AC3  go test ./apps/core/internal/providerjourney/ -run '^TestSubmitEvidenceUnresolvableTenantFailsClosed$' -count=1 -v  → exit 0, exactly 1 PASS line
AC4  grep provider role required and role-empty gate in evidence.go  → exit 1 each, no matches
AC5  go test ./apps/core/internal/providerjourney/ -run '^TestSubmitEvidenceSpoofTenantRefused$' -count=1 -v  → exit 0, exactly 1 PASS line
AC6  go test ./apps/core/internal/providerjourney/ -run '^TestSubmitEvidenceDuplicateIdempotent$' -count=1 -v  → exit 0, exactly 1 PASS line
AC7  grep -c ProviderJourneyService_SubmitEvidence jwt_tenant_interceptor.go  → output exactly 1
AC8  go test ./apps/core/internal/server/ -run '^TestSubmitEvidenceWiringDepsNonNil$' -count=1 -v  → exit 0, exactly 1 PASS line
AC9  go vet ./apps/core/internal/providerjourney/ ./apps/core/internal/server/  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331b-core-anonymous-submit-evidence.md` + index row | draft; commit SHA recorded at close |
| 2026-11-09 | project-manager | Promotion pass 3 (technical + lifecycle) at fix commit 7fa1a4b7, gates stamp-order, stamp-future, doc-integrity --quiet run before commit | Technical ACCEPT grade A-, lifecycle ACCEPT; cut de3b2cd0, pass-2 fix 4dbd2d68, pass-3 fix 7fa1a4b7; Status draft to open, README index mirrored, no AC ticked, no code |
| 2026-11-09 | backend-dev | Implementation: AC1–AC9 executed green verbatim (PASS counts 1/1/1/1/1/1, AC4 exits 1/1, AC7 output 1, AC9 vet exit 0); scoped suites providerjourney ok, server ok except 2 foreign LiveVenue tests (see below); gofmt clean on touched files; gateway untouched (no gateway paths in diff) | Core slice landed: interceptor anonymous branch + enforced/exemption removal, tenancy-only gate, pending-record write via OpenTenant, duplicate idempotent, spoof refusal. Foreign reds recorded, not fixed: TestStoreWrappedKeysLiveVenue + TestStoreWrappedKeysJWTLiveVenueStores fail on the foreign TKT-125u dirty helper in auth_grpc_store_test.go (WrappedOwnDataKey seeded but asserted empty) — outside this slice, never staged, never reverted. server.go foreign formatting-only dirty, pjDeps literal untouched. Status stays in-progress (lead owns close + code review) |
| 2026-11-09 | backend-testing | Independent re-run at HEAD c927dedd9 (slice a6034f63f): AC1-AC9 verbatim all green (PASS 1 each for AC1/AC2/AC3/AC5/AC6/AC8, AC4 exits 1/1, AC7 output 1, AC9 vet exit 0); providerjourney suite ok (coverage 62.5 pct, evidence.go SubmitEvidence 78.0 pct, detectTenantSpoof 100 pct); server suite 398 PASS / 4 FAIL; server coverage 71.8 pct (jwt_tenant_interceptor NewJWTClaimsTenantInterceptor 94.9 pct, anonymousTenantIDFromMetadata 87.5 pct) | Slice PASS. Foreign adjudication: (1) TestStoreWrappedKeysLiveVenue + TestStoreWrappedKeysJWTLiveVenueStores — defined in auth_grpc_store_test.go (dirty +228/-2, TKT-125u WrappedOwnDataKey seeding, asserted Empty/Nil), not in a6034f63f's 9 files, zero SubmitEvidence/providerjourney references in the file; (2) TestComposedSearchDenialWritesOneDenyPathAuditRecord + TestComposedSearchWritesAuditRow — fail only with `CSPRNG_RLS_TEST_DATABASE_URL is not set`, both PASS with the sanctioned pgtest DSN (port 15432 probed OPEN), in files untouched by the slice while pipeline_wiring.go is foreign-dirty (+8/-). Status stays in-progress, no ticks flipped (lead code review + close own them), foreign paths never staged |
| 2026-11-09 | backend-qa | QA static gate at HEAD 4200e4cd4 (testing PASS 4200e4cd4, slice a6034f63f), scoped from apps/core: go vet ./internal/providerjourney/ ./internal/server/ ./internal/authz/ exit 0; gofmt -l internal/providerjourney/ internal/server/jwt_tenant_interceptor.go internal/server/jwt_tenant_interceptor_test.go internal/server/submit_evidence_wiring_test.go reports no files; staticcheck SA1019 on the same three packages reports exactly 1 finding (internal/server/provider_embeddings_writer.go:187 bun.In deprecated) | QA static PASS for the slice. The SA1019 finding is adjudicated foreign follow-up, not slice red: provider_embeddings_writer.go is not in a6034f63f's 9 files, is clean in the working tree, and was last touched by 44e44eac3 — untouched code under criterion G scoping. Foreign dirty auth_grpc_store_test.go (M, TKT-125u) recorded again: never touched, never staged, never reverted. Status stays in-progress, no AC tick flipped (lead code review + close own them) |

## Risks / open questions

- `submit_evidence_wiring_test.go:111` may have drifted from ADR-040's pin; verify at implementation and record drift here before editing.
- No-oracle is byte-identical shape; a reviewer diffing error strings byte-for-byte is the AC, not eyeballs.

## Files touched (TKT-331b)

| File | Change | Commit |
| ---- | ------ | ------ |
| apps/core/internal/server/jwt_tenant_interceptor.go | Exemption/enforced removal + anonymous branch | a6034f63f87ad6a20878c31ad3148a3588a4cc00 |
| apps/core/internal/providerjourney/evidence.go | Role-gate deletion + pending-record write + duplicate + spoof | a6034f63f87ad6a20878c31ad3148a3588a4cc00 |
| apps/core/internal/providerjourney/service.go | `pjDeps` seams only if re-keying demands it | a6034f63f87ad6a20878c31ad3148a3588a4cc00 |
| apps/core/internal/server/server.go | `pjDeps` literal verified byte-unchanged (no hunk landed; §50 keeps the three provider expressions) | — |
| apps/core/internal/providerjourney/*_test.go, apps/core/internal/server/*_test.go | New/updated tests | a6034f63f87ad6a20878c31ad3148a3588a4cc00 |
| apps/core/internal/providerjourney/service_identity_test.go | Deleted (superseded ruling) | a6034f63f87ad6a20878c31ad3148a3588a4cc00 |
| apps/core/internal/server/jwt_tenant_interceptor_test.go | Enforced count 19→18 + SubmitEvidence-out assertion | a6034f63f87ad6a20878c31ad3148a3588a4cc00 |
| docs/tickets/TKT-331b-core-anonymous-submit-evidence.md | This ticket | a6034f63f87ad6a20878c31ad3148a3588a4cc00 |
