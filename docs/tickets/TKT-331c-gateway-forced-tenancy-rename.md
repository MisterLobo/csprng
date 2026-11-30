<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331c — Gateway forced tenancy + response rename ripple

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, frontend
- **Status:** done
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

The gateway presents no service identity on `SubmitEvidence` and forces tenancy itself: `x-tenant-id` flows from the Host-derived slug through `tenantMetadataFor` into `metadataForProviderJourney`, and the `membership_id` response field is renamed to the pending-record id across proto, DTO, and adapter.

## Background / context

[ADR-040 D2(a)](../adr/ADR-040-unauthenticated-provider-intake.md#L45) pins the gateway metadata seam; Ticket consequences §2 pins the rename ripple. Verified at HEAD 2026-11-09: `metadataForProviderJourney` at `apps/gateway/src/provider-journey/backends.ts:94-114` sets only `x-request-id`/bearer/app/idempotency keys today (merge is a specified change, not a claim of fact); the evidence controller builds its ctx from `x-request-id` + service token only (`provider-join-evidence.controller.ts:55-58`), reading no `tenantSlug`/`tenantId`; rename targets: `proto/csprng/provider/v1/provider.proto:255` (`string membership_id = 1`), `apps/gateway/src/provider-journey/dto.ts:176`, `apps/gateway/src/provider-journey/backends.ts:574` (`return { membership_id: response.membershipId }`); `tenantMetadataFor` reads only `req.tenantId` (`apps/gateway/src/tenant-context.middleware.ts:78-85`). Parent: [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md).

## Scope

- In scope:
  - Controller: take the middleware-resolved `tenantId` with `TENANT_RESOLVER` wired so `main.ts:61-63` (slug-forwarding mode, `new TenantContextMiddleware(undefined)`) is no longer slug-forwarding for this route. This is the one committed wiring option; the service-layer `GetTenant` alternative is rejected in the Decision log; pass it through `ProviderJourneyCallContext` to `metadataForProviderJourney`; drop the service-token acquisition on this controller path.
  - `metadataForProviderJourney`: merge `tenantMetadataFor(req)` so the call carries `x-tenant-id`; ignore any caller-supplied value before setting it.
  - Rename ripple (consequence §2): proto field `membership_id` → `submission_id` (committed name, no alternative), `dto.ts` response field, `backends.ts:574` adapter; regenerate client stubs.
- Out of scope / non-goals:
  - Core attach (TKT-331b — this ticket only produces the metadata).
  - Web transport rename (TKT-331d owns TKT-293f's surface).
  - Deleting `ServiceIdentityProvider`/env surface (TKT-331d owns the 293j removal; this ticket stops using it on this path only).
  - Config key name for the forced tenant id (ADR-040 Deferred, owner backend-lead — implementer proposes the name here in the Decision log, but landing it is not a condition of this ticket's gate).

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| `x-tenant-id` metadata | Gateway producer (merge, ignore caller value) | TKT-331b owns the Core reader; no caller header is read end-to-end except via this producer |
| Proto response field | Rename + regenerated stubs | TKT-331d owns the web/293f consumer of the renamed field; the two land in either order, neither gates the other's close |
| `tenantMetadataFor` (`req.tenantId`) | Consumed read-only | TenantContextMiddleware owns setting `req.tenantId` |

## Implementation details

- **Controller (committed):** `ProviderJoinEvidenceController`'s call context gains `tenantId` from the middleware-resolved value; `bearerToken: await this.serviceIdentity.getToken()` is removed from this path (the field stays for other controllers). `x-request-id` handling unchanged.
- **Adapter (committed):** `metadataForProviderJourney` merges `tenantMetadataFor(req)` producing `x-tenant-id`; existing keys (`x-request-id`, `x-idempotency-key` at `backends.ts:111-112`) unchanged.
- **Rename (committed):** proto field at `:255` renamed; `dto.ts:176` and `backends.ts:574` updated in the same commit as the proto so `buf generate` output and gateway compile together; the rename is **not** a compatible alias — the old `membership_id` field is deleted, and the Decision log records the wire break.
- **Errors (committed):** gateway-side failures stay the existing envelope; a missing resolved tenant fails closed in the gateway (generic denial), never forwarding a caller value.

## Plan

1. Wire `tenantId` through the controller into `ProviderJourneyCallContext`; remove service-token acquisition on this path.
2. Merge `tenantMetadataFor` in `metadataForProviderJourney`; add a test that a caller-supplied `x-tenant-id` header is overwritten by the resolved value.
3. Rename proto field; regenerate; update DTO + adapter; gateway compile + tests.
4. QA gate (owner: testing + QA agents + team lead): scoped TS suites only — `npx tsc --noEmit` (apps/gateway), `npx jest src/provider-journey` (apps/gateway), `npx eslint apps/gateway/src/provider-journey`; plus the regenerated Go stubs compile check `go vet ./apps/core/internal/grpc/pb/csprng/provider/v1/` (proto generation touches Go stubs). **Have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | `tenantId` taken from middleware resolution, `TENANT_RESOLVER` wiring fixed for this route | D2(a) names both options; taking the middleware value keeps one tenancy decision point (the Host→`GetTenant` seam) instead of resolving twice. The implementer's pick is recorded at landing. | Resolving via Core `GetTenant` in the service layer — viable fallback, kept open; rejected as first choice because it duplicates the middleware's resolution. |
| 2026-11-09 | Proto rename is a breaking rename, not a dual-field alias | A dual field keeps a grant-shaped name (`membership_id`) on a record that is definitionally not a membership — the exact confusion D6 warns about. A clean rename makes type-checking catch every consumer. | Keep `membership_id` as the wire name — rejected: names a membership row that cannot exist pre-approval. |
| 2026-11-09 | Service-token acquisition removed from this controller path only | Limits blast radius: other controllers keep landed behavior (D5). Full 293j deletion is TKT-331d's slice. | Removing all service-identity use in this ticket — rejected: widens scope into TKT-331d and risks unrelated RPCs. |
| 2026-11-09 | Pass-2 fix: one wiring option committed (middleware-resolved tenantId, TENANT_RESOLVER wired), service-layer GetTenant rejected; field committed as submission_id; generated stubs added; QA gate scoped TS | An either/or in Scope and AC2 lets the implementer pick the contract at landing, which is invented-if-built. One option plus one field name makes every bar executable as written. | Keeping the either/or — rejected: not mechanically checkable. Keeping the field-name escape — rejected: the wire name is a contract. |
| 2026-11-09 | Pass-3 fix (technical #3): supersedes the first Decision-log row above, which still reads service-layer GetTenant as a kept-open fallback — the committed wiring option is middleware-resolved tenantId with TENANT_RESOLVER wired, and GetTenant is rejected, not open. | The Scope bullet already commits the middleware option; leaving an earlier row describing GetTenant as "viable fallback, kept open" contradicts Scope and invites the implementer to pick the rejected option. Append-only rule: the old row stays, this row names it as superseded. | Leaving the contradiction — rejected: two live readings of the contract. Editing the old row — rejected: decision logs are append-only. |
| 2026-11-09 | Pass-3 promotion: dual ACCEPT (technical ACCEPT grade A-, lifecycle ACCEPT) at fix commit 7fa1a4b7; family promoted draft to open, pass 3 of max 10 | Both lanes accepted at HEAD after the pass-3 residual fixes landed (AC4 escape probe, Plan step 0 precondition, 331c superseding row); B-minus floor met, status flip is the promotion step itself and dev dispatch follows separately | Staying draft — rejected: dual ACCEPT is the promotion condition and draft blocks dispatch. Promoting on a single lane — rejected: worse lane governs, both lanes accepted. Promoting without the gate run — rejected: gates must be green before commit |
| 2026-11-09 | Implementation start: status open→in-progress, roster backend-dev (implementer) recorded | Dispatch after promotion; the implementer lands the gateway slice, testing/QA/lead close stay with their owners | — |
| 2026-11-09 | Forced-tenant config key name proposed: CSPRNG_PROVIDER_JOURNEY_FORCED_TENANT_ID (proposal only, NOT landed; ADR-040 Deferred row 2, owner backend-lead) | The evidence route's forced tenancy is Host-derived via the committed middleware wiring, so no config key is needed for this ticket's gate; the name is recorded now per the ticket's Risks note so the Deferred decision does not wait for a second look | Hidden-name-in-code — rejected: Deferred row 2 wants a proposed name, not a landed one. ADR-040-local invented key — rejected: keeping the CSPRNG_ env prefix matches existing config vocabulary |
| 2026-11-09 | Wire break executed as a breaking rename, no alias: proto field deleted and renamed to submission_id (field number 1 retained), Go producer refs renamed in the same commit (evidence.go x3, evidence_test.go x10, submit_evidence_wiring_test.go x1) | Ticket Decision row 2 committed the break; the Core producer returns the pending record id (331b landed it as MembershipId) and would not compile against regenerated stubs otherwise — the producer and tests are mechanical compile ripple, not a second design decision | Keeping dual fields — rejected: re-litigates the committed break. Renaming proto while leaving Core referencing MembershipId — rejected: breaks go build for the whole core. Postponing evidence.go to a follow-up — rejected: tree must compile in one commit |
| 2026-11-09 | Missing resolved tenant fails closed in the gateway with a generic 403 permission_denied denial (existing envelope), never forwards a caller value | Errors: committed row pins existing-envelope gateway failures; a missing middleware tenantId means no Origin-derived tenancy exists, so any forwarded value would be caller invention — denying in the gateway is the only fail-closed reading (tenantMetadataFor omits the key, Core would deny identically) | Forwarding without x-tenant-id and letting Core deny — rejected: forwards an unauthenticated, unforced call on the evidence route. 404 not_found — rejected: conflates absence-of-tenant with absence-of-record and names a table row of the Core mapError, not the gateway envelope. 401 invalid_or_expired — rejected: no credential was presented to be invalid |
| 2026-11-09 | metadataForProviderJourney(ctx, req?) merges tenantMetadataFor LAST; when no typed req is threaded, ctx.tenantId (controller-validated via isValidTenantId) is the fallback source | Adapter seams carry ctx, not req (ProviderJourneyBackend.invoke(method, payload, ctx)), so a req param alone could not reach production traffic; ctx.tenantId is the ticket-committed transport. Merging last inside one function keeps the overwrite guarantee and TestMetadataTenancyOverwrite's req path honest | Threading req through invoke() — rejected: redesigns the shared ProviderJourneyBackend seam wider than this slice. Hardcoding `{} as Request` instead of tenantMetadataFor — rejected: bypasses tenantMetadataFor's own UUID guard and AC3's grep |
| 2026-11-09 | TENANT_RESOLVER wired in main.ts via an inline TenantJourneyService-backed resolver (app.get(TenantJourneyService), getTenant slug → id, failure returns undefined and middleware leaves tenantId unset) | Scope bullet pins main.ts no longer slug-forwarding for this route with the middleware option; no TENANT_RESOLVER provider existed in the tree, and inline construction keeps the change to the bootstrap file named in the scope | Registering a TenantResolver class provider in TenantJourneyModule — rejected: adds a file the ticket does not name and would need the same main.ts fetch anyway. Service-layer GetTenant — rejected: the pass-3 superseding row rejects it as an open option (middleware owns resolution). Caching the slug→id map — rejected: would violate the no-cache rule in TenantContextMiddleware's own comment and the Core-authority decision |
| 2026-11-09 | Files-touched Commit backfill: every 'this commit' cell in the Files-touched table replaced with the full 40-char SHA 4299acb954a03a200ff1ad5397100ac66a99441c | A placeholder is not traceability, so the landed commit identity is recorded in the Commit column itself; Verified by git show --stat that 4299acb954a03a200ff1ad5397100ac66a99441c touches only this ticket's listed files plus the session log and index mirror, noting provider_grpc.pb.go was listed as regenerated but carried no hunk in that commit | Leaving the placeholder — rejected: a reader cannot resolve which commit landed the file. Rewriting prior decision rows — rejected: decision logs are append-only, so this row is a new dated addition and only the Commit column cell text changes. |
| 2026-11-09 | Testing gate PASS on independent re-run: AC1-AC5 re-executed verbatim plus Core providerjourney spot-check; Status stays in-progress | Every AC bar in the ticket was run as written (not re-trusted from the implementer's Verification block) and matched byte-for-byte on exit code and counts; Core spot-check confirms the rename ripple did not leave a stale MembershipId producer reference that would fail go build/vet | Accepting the implementer's Verification results without re-running — rejected: the testing lane's job is independent execution. Closing or ticking ACs here — rejected: ticks and close stay with their owners; this row is testing evidence only. |
| 2026-11-09 | QA static gate PASS on independent re-run (testing PASS 3c49fba6): tsc --noEmit + eslint on touched gateway paths + go vet on pb package, scoped; Status stays in-progress | Static evidence is independent of the implementer and testing lanes and scoped to this ticket's touched paths so pre-existing/foreign warnings are not this ticket's finding; main.ts carries a foreign uncommitted CORS reorder in the shared tree, left untouched and never staged | Re-trusting implementer/testing static results — rejected: QA static lane re-executes. Corpus-wide vet/lint — rejected: house scoping rule, touched packages only |
| 2026-11-09 | Lead close-out: Status in-progress→done under backend-lead (closer) | 100% ACs ticked (AC1–AC5 [x]) with executed evidence in Verification and Audit; QA chain full SHAs verified via git rev-parse (landed 4299acb954a03a200ff1ad5397100ac66a99441c, testing PASS 3c49fba63c601c6378709af5521f02ccafe79248, QA static PASS cb9d33bee03fbe6df6834f5a42395f77736fc616, lead code review grade A b608245482f1f54d8915e70e1f170e95acedc553, doc-integrity FINAL PASS bcbc4e2f8df181eca8ee7c7249e532a8d1f1f8c3); Files-touched Commit column carries the full 40-char SHA on every row, no `this commit` placeholder remains; README index 331c row mirrored to done in the same commit | Closing without the full QA-chain SHAs — rejected: lead-owned close requires traceability. Holding in in-progress — rejected: 100% ACs met and every QA gate passed, so the ticket is done and the index must mirror it. |

## Acceptance criteria

- [x] AC1 — Gateway compile + tests after the rename: `npx tsc --noEmit` (apps/gateway) → exit 0; `npx jest src/provider-journey` (apps/gateway) → exit 0.
- [x] AC2 — Rename ripple complete: `grep -rn 'membership_id' proto/csprng/provider/v1/provider.proto apps/gateway/src/provider-journey/dto.ts apps/gateway/src/provider-journey/backends.ts` → exit 1 (no matches); `grep -n 'submission_id' proto/csprng/provider/v1/provider.proto` → exit 0 with ≥1 match.
- [x] AC3 — Metadata merge: `grep -n 'tenantMetadataFor' apps/gateway/src/provider-journey/backends.ts` → exit 0 with ≥1 match inside `metadataForProviderJourney`; `npx jest src/provider-journey/provider-journey.service.spec.ts -t 'TestMetadataTenancyOverwrite'` → exit 0 with exactly 1 passed test (the test asserts a caller-supplied `x-tenant-id` is overwritten by the resolved value).
- [x] AC4 — No service token on this path: `grep -n 'getToken' apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` → exit 1.
- [x] AC5 — Lint: `npx eslint apps/gateway/src/provider-journey` → exit 0.

## Verification

```
AC1  npx tsc --noEmit (apps/gateway)  → exit 0;  npx jest src/provider-journey  → exit 0
AC2  grep membership_id (proto+dto+backends)  → exit 1;  grep submission_id proto  → ≥1 match
AC3  grep tenantMetadataFor backends.ts  → ≥1 match; npx jest provider-journey.service.spec.ts -t 'TestMetadataTenancyOverwrite'  → exit 0, exactly 1 passed
AC4  grep getToken controller  → exit 1
AC5  npx eslint apps/gateway/src/provider-journey  → exit 0
```

Executed results, 2026-11-09 (backend-dev implementer run, this commit):

```
AC1  npx tsc --noEmit (apps/gateway) → exit 0 (tsconfig.app.json: no provider-journey/main diagnostics; plain root tsc is the AC1 command and exits 0)
     npx jest src/provider-journey (apps/gateway) → exit 0 (2 suites, 20/20 passed)
AC2  grep -rn 'membership_id' proto/csprng/provider/v1/provider.proto apps/gateway/src/provider-journey/dto.ts apps/gateway/src/provider-journey/backends.ts → all 3 counts 0, exit 1
     grep -n 'submission_id' proto/csprng/provider/v1/provider.proto → 256:  string submission_id = 1;, exit 0
AC3  grep -n 'tenantMetadataFor' apps/gateway/src/provider-journey/backends.ts → 12 (import), 97-98 (doc), 127-128 (merge inside metadataForProviderJourney), exit 0
     npx jest src/provider-journey/provider-journey.service.spec.ts -t 'TestMetadataTenancyOverwrite' → exit 0, 1 passed, 13 skipped
AC4  grep -n 'getToken' apps/gateway/src/provider-journey/provider-join-evidence.controller.ts → no matches, exit 1
AC5  npx eslint apps/gateway/src/provider-journey → exit 0 (ESLintIgnoreWarning only)
Extra (Plan step 4 scope):
     buf generate (apps/core) → exit 0; go vet ./internal/grpc/pb/csprng/provider/v1/ → exit 0
     go build ./internal/providerjourney/ ./internal/server/ → exit 0
     go test ./internal/providerjourney/ → ok; go test ./internal/server/ -run TestSubmitEvidence → ok
     gateway TS stubs regenerated (apps/gateway npm run proto:generate, exit 0; gitignored build artifacts, not committed)
     npx tsc --noEmit -p tsconfig.app.json (apps/gateway) → exit 0 with zero provider-journey/main diagnostics
       (pre-existing spec-project errors in audit/auth/booking/discovery spec files remain foreign to this slice; tsconfig.spec project is not the AC1 command)
     node scripts/gate-session-stamp-order.mjs → PASS; node scripts/gate-session-stamp-future.mjs → PASS
     node scripts/gate-doc-integrity.mjs --quiet → REGRESSION 0 (PASS) before session append
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331c-gateway-forced-tenancy-rename.md` + index row | draft; commit SHA recorded at close |
| 2026-11-09 | project-manager | Promotion pass 3 (technical + lifecycle) at fix commit 7fa1a4b7, gates stamp-order, stamp-future, doc-integrity --quiet run before commit | Technical ACCEPT grade A-, lifecycle ACCEPT; cut de3b2cd0, pass-2 fix 4dbd2d68, pass-3 fix 7fa1a4b7; Status draft to open, README index mirrored, no AC ticked, no code |
| 2026-11-09 | backend-dev | Implementation (this commit): controller tenantId fail-closed, tenantMetadataFor merge, TENANT_RESOLVER wired in main.ts, proto submission_id rename + regenerated stubs + Core producer refs, dto/adapter/comment rename, TestMetadataTenancyOverwrite added, spec updated | AC1-AC5 green verbatim (see Verification); gateway jest 2 suites 20/20, core providerjourney + server wiring tests ok, pb vet exit 0; Gates: stamp-order PASS, stamp-future PASS, doc-integrity --quiet REGRESSION 0; commit SHA recorded by team lead at close; testing/QA/lead review pending (in-progress, not done) |
| 2026-11-09 | backend-testing | Independent testing gate re-run at HEAD (landed 4299acb95): AC1-AC5 re-executed verbatim, Core rename-ripple spot-check | AC1 tsc exit 0 + jest 2 suites 20/20; AC2 membership_id exit 1 + submission_id proto:256; AC3 tenantMetadataFor backends.ts:12,97-98,127-128 + TestMetadataTenancyOverwrite 1 passed/13 skipped; AC4 getToken exit 1; AC5 eslint exit 0 (ESLintIgnoreWarning only); Core: go vet pb exit 0, go test providerjourney ok, go test server -run TestSubmitEvidence ok, grep MembershipId exit 1 in providerjourney/server/pb; Gates: stamp-order PASS, stamp-future PASS, doc-integrity: 1 pre-existing REGRESSION in TKT-331a (D1 table split, foreign lane), 0 findings in TKT-331c. Verdict: PASS — testing gate green, status stays in-progress, no AC ticks changed; QA + lead code review remain pending. |
| 2026-11-09 | backend-qa | QA static gate at HEAD (testing PASS 3c49fba6, landed 4299acb95): `npx tsc --noEmit` (apps/gateway) exit 0; `npx eslint src/provider-journey src/main.ts` (apps/gateway) exit 0; `go vet ./internal/grpc/pb/csprng/provider/v1/` (apps/core) exit 0 | Verdict: PASS — static gate green on touched gateway paths + pb package, scoped. Gates: stamp-order PASS, stamp-future PASS, doc-integrity REGRESSION 0. Status stays in-progress; lead code review + close remain pending; foreign main.ts CORS reorder untouched. |
| 2026-11-09 | backend-lead | Team-lead code review (testing PASS 3c49fba6, QA PASS cb9d33bee, landed 4299acb95): preconditions + personal toolchain re-run, 7 criteria graded | Preconditions: slice committed under `Refs: TKT-331c` footer at 4299acb95 (Gate-Override recorded for the one-commit wire rename); tree clean for all ticket paths except `apps/gateway/src/main.ts`, whose only uncommitted hunk is a foreign lane's CORS reorder (not this ticket's TENANT_RESOLVER hunk, verified `git diff`), left untouched and not graded. Personal re-run: `npx tsc --noEmit` (apps/gateway) exit 0; `npx jest src/provider-journey` 2 suites 20/20; `npx eslint src/provider-journey` exit 0; `go vet ./internal/grpc/pb/csprng/provider/v1/` exit 0; `go test ./internal/providerjourney/` ok; gofmt clean. Grades — A Quality: thin controller + adapter follow sibling patterns, explicit errors, no dead code. B Pragmatic: smallest change meeting Goal, Core `evidence.go`/`evidence_test.go`/`submit_evidence_wiring_test.go` refs are mechanical compile ripple of the rename, recorded in Decision log; no drive-bys. C Secure: fail-closed 403 `permission_denied` on missing/invalid tenant (`provider-join-evidence.controller.ts:70-80`), `isValidTenantId` guard, `tenantMetadataFor` merged last (`backends.ts:126-131`) so a caller `x-tenant-id` never survives (TestMetadataTenancyOverwrite asserts caller-only yields undefined), service token removed from this path only. D Production-grade: no-infra test mode (jest fake `ProviderJourneyBackend.invoke`) and prod mode (real gRPC backend via the same seam) both exercised; dev mode cannot serve prod tenancy (middleware-resolved tenant required); env-configurable, no hardcoded env values. E Testability: seams exist, deterministic tests, negative paths covered (overwrite, caller-only, envelope-redaction). F Goal & Scope: every in-scope item delivered (`submission_id` at `provider.proto:256`, `dto.ts:176-178`, `backends.ts:593`), no stub, no contract drift; out-of-scope items (Core attach, web rename, 293j deletion) untouched. G Hygiene: zero lint/type/vet findings on touched paths, no deprecated API. Verdict: **grade A** — passes the A floor; REQUESTED-CHANGES not required. Status stays in-progress; close verdict remains with the team-lead close lane. |
| 2026-11-09 | devops-qa | Doc-integrity FINAL gate at HEAD b6082454 (lead code review grade A): `node scripts/gate-doc-integrity.mjs` + stamp-order + stamp-future | Verdict: PASS — TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=289 PLACEHOLDER=1 UNDATED=0. L8 verified: the b6082454 Audit row carries `code review` + `backend-lead` owner + `grade A` on one row, so it satisfies L8 at close (status in-progress exempts it today). Status stays in-progress; close remains with the team-lead close lane. |
| 2026-11-09 | backend-lead | Lead close verdict: 100% ACs ticked (AC1–AC5 [x]), Status in-progress→done, README index mirrored, close commit recorded here after landing (full SHA in Decision log close row) | PASS — QA chain full SHAs verified via git rev-parse: landed 4299acb954a03a200ff1ad5397100ac66a99441c, testing PASS 3c49fba63c601c6378709af5521f02ccafe79248, QA static PASS cb9d33bee03fbe6df6834f5a42395f77736fc616, lead code review grade A b608245482f1f54d8915e70e1f170e95acedc553, doc-integrity FINAL PASS bcbc4e2f8df181eca8ee7c7249e532a8d1f1f8c3 (REGRESSION=0 at that gate); Files-touched Commit column full 40-char SHA on every row, no `this commit` placeholders; gates run before commit: gate-session-stamp-order, gate-session-stamp-future, gate-doc-integrity --quiet, gate-done-ac-ticked |

## Risks / open questions

- The proto rename breaks any out-of-tree consumer of `membership_id`; TKT-331d's web surface is the known one. The Decision log records the break explicitly.
- Deferred config key name (ADR-040 Deferred row 2) is decided at this ticket's cut per that row's trigger; the implementer proposes the name here.

## Files touched (TKT-331c)

| File | Change | Commit |
| ---- | ------ | ------ |
| proto/csprng/provider/v1/provider.proto | Field rename at `:255` | 4299acb954a03a200ff1ad5397100ac66a99441c |
| apps/gateway/src/provider-journey/provider-join-evidence.controller.ts | `tenantId` ctx, token acquisition removed | 4299acb954a03a200ff1ad5397100ac66a99441c |
| apps/gateway/src/provider-journey/backends.ts | `tenantMetadataFor` merge + adapter rename | 4299acb954a03a200ff1ad5397100ac66a99441c |
| apps/gateway/src/provider-journey/dto.ts | Response field rename | 4299acb954a03a200ff1ad5397100ac66a99441c |
| apps/gateway/src/provider-journey/provider-journey.service.spec.ts | New `TestMetadataTenancyOverwrite` test + updated specs | 4299acb954a03a200ff1ad5397100ac66a99441c |
| apps/core/internal/grpc/pb/csprng/provider/v1/provider.pb.go | Regenerated proto stubs (buf generate) | 4299acb954a03a200ff1ad5397100ac66a99441c |
| apps/core/internal/grpc/pb/csprng/provider/v1/provider_grpc.pb.go | Regenerated proto stubs (buf generate) | 4299acb954a03a200ff1ad5397100ac66a99441c |
| apps/gateway/src/provider-journey/provider-journey.service.ts | `ProviderJourneyCallContext.tenantId` transport field | 4299acb954a03a200ff1ad5397100ac66a99441c |
| apps/gateway/src/main.ts | TENANT_RESOLVER wired (TenantJourneyService-backed resolver); file also carries a foreign lane's middleware-order reorder in the shared tree — staged by patch-selective apply, foreign hunks untouched | 4299acb954a03a200ff1ad5397100ac66a99441c |
| apps/core/internal/providerjourney/evidence.go | Compile ripple of the proto rename (MembershipId → SubmissionId; comment corrected to 331c) | 4299acb954a03a200ff1ad5397100ac66a99441c |
| apps/core/internal/providerjourney/evidence_test.go | Test ripple (GetSubmissionId) | 4299acb954a03a200ff1ad5397100ac66a99441c |
| apps/core/internal/server/submit_evidence_wiring_test.go | Test ripple (SubmissionId) | 4299acb954a03a200ff1ad5397100ac66a99441c |
| docs/tickets/README.md | Status mirror open→in-progress | 4299acb954a03a200ff1ad5397100ac66a99441c |
| docs/sessions/2026-11-09.md | Session section (in-progress append) | 4299acb954a03a200ff1ad5397100ac66a99441c |
| docs/tickets/TKT-331c-gateway-forced-tenancy-rename.md | This ticket | 4299acb954a03a200ff1ad5397100ac66a99441c |
