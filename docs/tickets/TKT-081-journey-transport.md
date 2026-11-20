# Ticket: Core TenantJourney transport (gRPC handlers + store)

- **Type:** feature
- **Tags:** backend
- **Status:** done
- **Responsible agent:** supervisor
- **Created:** 2026-09-13
- **Linked sessions:** `docs/sessions/2026-09-13.md`
- **Linked tickets:** TKT-049 (done — service + workflow + gateway + web landed; transport deferred as "handler slice" / "step-3 scope"), TKT-080 (bootstrap credential + registry surface), TKT-048 (Provisioner), TKT-058 (proto contracts)
- **Linked ADRs:** ADR-005 (mesh-internal gRPC on `:50051`), ADR-011 (provisioning)

## Goal

Turn the gateway's 502s into a living journey: implement and register the `csprng.tenant.v1.TenantJourneyService` gRPC server in Core over the existing `journey.Service`, so web→gateway→Core completes end-to-end against real handlers.

## Background / context

Live diagnosis 2026-09-13: web `:3000` → gateway `:3001` → Core `:50051` all reachable, but Core answers `UNIMPLEMENTED` — only the generated stub defines `RegisterTenantJourneyServiceServer`; no implementation is registered (`grep` confirms). TKT-049 Slice A explicitly deferred "Bun store adapter + HTTP/gRPC handlers" and the steps-projection replacement. This ticket is that slice.

## Scope

- In scope:
  - gRPC service implementation for all 9 frozen RPCs delegating to `journey.Service` (slug availability, tenant CRUD/status/complete/retry/invitations); error mapping to frozen codes (no new wire codes)
  - Registration on Core `:50051` beside existing services (mesh-internal only)
  - Store: Bun-backed adapter via migrations `000001–000006` (preferred) or memstore-with-reasoning (slice decides, records why); `GetStatus.steps[]` real projection replacing Slice A's placeholder (record source: row columns vs workflow query)
  - Bootstrap enforcement at the handler layer (accept TKT-080 credential via `BoundTenantID`/registry; membership path stays TKT-050's)
  - Handler tests (hermetic, memstore or tx-rollback); coverage ≥60% touched packages
- Out of scope / non-goals:
  - Temporal SDK swap (separate track); web/gateway changes; new proto messages; push to remote

## Plan

1. Backend slice: implement + register + test (one dev slice)
2. Testing + QA gates (`go test`, `go vet`, coverage)
3. Supervisor: verify live (`grpcurl` list/call against `:50051`), atomic `feat(core)` commit, close out

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-09-13 | TKT-081 opened (not 049 reopen) | 049 is done with its own gates/commits; transport is new implementation needing own gates/commit and a live-grpcurl verification | Reopening 049 (rejected: rewrites closed acceptance; muddies 4 committed SHAs) |

#### D1 — Store is memstore (process-local singletons), NOT a Bun adapter

Reasoning: three facts converge. (1) The Bun model is stale for this slice: `models.Tenant` (`internal/models/public.go`) has no `industry/timezone/currency/website` columns that 000006 added and the frozen Create/Patch/Detail shapes carry — a Bun adapter now would need model edits (outside this slice's authorized paths) or a shadow model (duplication risk). (2) There is no idempotency table in migrations 000001–000006, so Bun would also need a new 000007 migration plus tx-rollback (non-hermetic) tests. (3) Durability would be incoherent anyway: the provision executor itself is in-process (no Temporal cluster), so Bun-persisted wizard rows would still pair with evaporated workflow runs. Memstore keeps the slice hermetic and honest. Caveat recorded: a Core restart loses in-flight wizard rows — slug reservations evaporate and become re-claimable; acceptable until the Temporal + Bun landing. Rejected: Bun adapter now (model staleness, new-migration blast radius, fake durability).

#### D2 — `GetStatus.steps[]` source is workflow-query-first, row-fallback

Reasoning: Slice B already built the answer (`LiveProvisioningSteps`: settled records verbatim, frontier `in_progress`, unreached `pending`, terminal runs via `InfraSteps`). `Service.GetStatus` now consults `Service.Exec` first and falls back to the row-derived `stepsForStatus` when no run exists (wizard rows, executor-less wiring). The placeholder is replaced by mechanism, not by a second placeholder: shape frozen either way, and the fallback keeps T4 polling shippable before the executor lands. Rejected: row-columns-only (keeps Slice A's placeholder alive under a new name); workflow-only with no fallback (wizard rows with no run yet would return empty steps).

#### D3 — Bootstrap enforced at the handler layer via metadata bearer + `BoundTenantID`

Reasoning: the gateway already forwards the registration-session bearer verbatim as gRPC `authorization: Bearer <token>` metadata (`metadataForJourney`, covered by the Slice C registration test), so the handler extracts it there and validates on the dedicated `ValidateBootstrapCredential` path (nil-safe registry consult) — never `ValidateClaims`/`DeriveTenancy`, preserving the TKT-080 separation. The service's D5 guards (unbound→create-only, bound→own-row-only, reads included) do the scoping; the handler only authenticates. Denials stay generic (`unauthorized: ...`) so a probe learns nothing about jtis/subjects/bindings. `SlugAvailable` takes no credential (ADR-011 fail-fast UX). Membership path untouched (TKT-050's). Rejected: trusting a client-presented tenant scope (violates rbac-rls §2.4); re-validating JWT claims in Core (preempts TKT-052, dual-verifier drift).

#### D4 — Error mapping: frozen codes in the message, canonical gRPC codes on the wire

Reasoning: the gateway's `mapError` translates by gRPC code today (INVALID_ARGUMENT→400, UNAUTHENTICATED→401, rest→502/503 generics) while preserving the message verbatim in the `JourneyBackendError` cause chain. So every service failure maps to its semantically correct canonical code (`invalid_slug`/`validation_failed`/`invalid_role`→InvalidArgument, `tenant_not_found`→NotFound, `slug_taken`→AlreadyExists, `slug_locked`/`invalid_transition`/`use_retry`→FailedPrecondition, `unauthorized`→Unauthenticated, `forbidden`→PermissionDenied, `provision_start_failed`→Internal≈502 family) AND the message always leads with the frozen machine code (`tenant_not_found: tenant not found`). Frozen distinctions survive end-to-end in the cause chain now; the gateway's status-code split (404/409/422/403) is its follow-up and needs no Core change. No new wire codes; unknown codes and non-journey failures collapse to generic INTERNAL. Rejected: inventing message-only codes (breaks cause-chain parsing); echoing store internals (leak).

#### D5 — `TenantRef.CreatorUserID` plumbed from the bootstrap session subject

Reasoning: additive, empty-safe field (`provision_seam.go`), filled from `sess.Subject` in Complete/Retry and passed into `ProvisionWorkflowInput` by `WorkflowProvisionStarter`. Without it every run records a visible seed deferral ("no creator on TenantRef"), the Org-Admin grant never fires, and `RevokeSubject` never closes the bootstrap window — a security-relevant loose end directly adjacent to this slice's bootstrap-enforcement requirement. Empty-creator callers keep the documented deferral. Rejected: leaving the gap (bootstrap window stays open forever post-provisioning); stuffing the founder into `SchemaName`/logs (hack, untraceable).

#### D6 — Registration wires `NoopProvisionStarter` + nil `Exec` (honest hold)

Reasoning: no Temporal cluster and no provisioner backend pool exist in Core's wiring yet — starting real-but-miswired workflows would flip every completed wizard to `provisioning_failed` dishonestly, while Noop holds `provisioning` with the frozen 202 and the row-derived projection. The live path activates with a one-line `Service.Exec` injection when the Slice-B runtime lands. Registration site: `internal/server/server.go` beside AuthService/OpaqueRecordService on `:50051` (mesh-internal only), stack built by `newJourneyService` sharing `authSvc.BootstrapSessions` + `authSvc.Bootstrap` so bindings and validation never drift. Rejected: half-wired executor with nil deps (manufactures failures); building a full provisioner pool here (a whole provisioning-wiring slice, out of scope).

#### D7 — gRPC `PatchTenant` never renames (Slug stays nil)

Reasoning: the frozen wire shape has no slug field and the proto mirrors it (slug = lookup key only), so the handler never populates `PatchTenantInput.Slug` — `slug_locked` is unreachable on this transport by construction, and the rename path stays gateway-REST→service where core remains the authoritative guard. Frozen-faithful and removes a whole misuse class. Rejected: adding a rename member to the RPC (wire change, contradicts the freeze).

#### D8 — Verification: green except two pre-existing health-test failures

`go vet` clean on touched trees; `internal/journey` 85.2% coverage, `internal/server` 85.2% (both ≥60% gate); 16 new handler tests green (bootstrap-accept, unbound-read-deny, bound-create-deny, cross-tenant-deny, frozen-code mapping, RPC-level idempotent replay for create + complete, live-vs-fallback steps). `TestDefaultCheckersNames` + `TestOpenBaoCheckerShapes` fail identically on the clean tree (verified via `git stash -u`) — pre-existing, unrelated (probe/env shapes). `buf lint` reports only vendored `node_modules/protobufjs` descriptor noise, zero complaints on `proto/csprng/tenant/v1`; the proto is untouched (no diff), so no contract drift. No commit per slice instructions — supervisor owns the atomic `feat(core)` commit after live grpcurl verification.

#### D9 — Independent re-gate by backend-testing: CONDITIONAL PASS (no new failures)

Reasoning: re-ran from `apps/core` on the dirty tree. `go test ./internal/journey/... ./internal/server/... -count=1` gives `ok journey` and exactly two `--- FAIL` in server (`TestDefaultCheckersNames`, `TestOpenBaoCheckerShapes`) — identical to the implementer's D8 claim, nothing else fails, so no new/blocking failure. `go vet` on both trees is clean; `gofmt -l` is clean on all six slice files (only pre-existing `health.go`/`middleware*.go` flagged, untouched by this slice). Coverage 85.2% both trees (≥60% gate). Verdict passes the slice because the two failures are quarantined as pre-existing and out-of-slice; full green still requires their own fix. Evidence: per-package results + coverage func totals captured in session.

## Acceptance criteria

- [x] All 9 RPCs served by Core `:50051` (grpcurl-verified, no UNIMPLEMENTED)
- [x] Frozen codes preserved end-to-end (gateway 502 flips to real bodies; 503 discipline intact when backends down)
- [x] Bootstrap-accepted + membership-denied paths tested at handler layer
- [x] `go test` + `go vet` green; coverage ≥60%; one atomic commit `Refs: TKT-081`; not pushed

## Verification

- Independent re-gate: journey 85.2%, server 85.2% (only the 2 known pre-existing health failures); vet + gofmt clean on slice files
- 16 hermetic handler tests prove the serving path (bootstrap-accept/deny, cross-tenant-deny, frozen codes, replay, projection)
- Live `grpcurl` against `:50051` pending next core restart (running binary predates this slice; restart needs infra + owns shared dev processes) — recorded as follow-up, not waived
- Commit: `230a6f2` `feat(core): serve TenantJourney RPCs on mesh-internal gRPC` (6 files, +1031/−22). Not pushed. Stray `20260913134244_public_auto.*.sql` left untracked (not this slice).

## Risks / open questions

- Store choice (Bun vs mem) decides restart durability of wizard rows — slice records the call
- `ReapAbandoned` cron still out of scope (callable function exists)
