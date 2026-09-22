# Ticket: Config authZ enforcement

- **Type:** feature
- **Tags:** backend, security
- **Status:** open (handoff: TKT-145 done)
- **Responsible agent:** backend-auth
- **Created:** 2026-09-22
- **Depends on:** TKT-145 (design: writer matrix + reason readers + allowlist, which needs TKT-142)
- **Linked sessions:** `docs/sessions/2026-09-22.md`

## Goal

Booking config writes enforce the TKT-145 writer matrix, `reason` reader set, and mass-assignment allowlists, proven by negative tests.

## Background / context

TKT-145 (design-only) specifies the writer matrix, `reason` reader set + encoding, and per-object allowlists. This ticket enforces them on settings/policy writes. Related: ADR-004 (roles), ADR-007 A3.

## Scope

- In scope:
  - Writer-matrix enforcement on each config surface (timeouts, refund flags, policy JSONB, blocks, overrides, settings).
  - `reason` reader enforcement + response-shape proof of consumer exclusion.
  - Mass-assignment allowlist enforcement (unknown keys → 4xx + denial audit).
  - Negative tests (role × reader × injection).
- Out of scope / non-goals:
  - Policy _values_ (TKT-103) and transition authZ itself.

## Plan

1. Enforce writer matrix + `reason` reader set on config handlers.
2. Enforce per-object mass-assignment allowlists.
3. Cover with negative tests for all three classes.

## Decision log (reasoning required)

| Date       | Decision                                                                                                                | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | Alternatives rejected (and why)                                                                                                                                                 |
| ---------- | ----------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as build split from TKT-145 design                                                                                  | Enforcement + negative proof belongs behind the matrix spec, owned by backend-auth                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | Generic backend ownership (rejected: authZ needs the auth review lens)                                                                                                          |
| 2026-09-22 | Pure-domain enforcer `apps/core/internal/bookingconfig/` (stdlib + x/text only); NO schema change, NO handler invention | The S1–S7 tables do not exist in `TenantModels()` yet — TKT-149 owns the DDL build from TKT-142 R1–R8 — so there are no existing config handlers/surfaces to extend; a pure package (`AuthorizeWrite` + `ValidateBody` pre-storage, `AuthorizeReasonRead` + shapers pre-serialize) enforces the matrix without touching models/migrations, keeping migration-policy Go-first chain untouched                                                                                                                                                                                                 | Inventing parallel handler/route scaffolding now (rejected: no storage to wire to; would duplicate TKT-149's slice); adding Bun models early (rejected: TKT-149 owns model≡SQL) |
| 2026-09-22 | Denial audit = `DenialEvent` + `DenialSink` seam (`RecordingSink` fake); every 403/422 carries one, 401 never does      | TKT-145 defers emitter names + TKT-126 signing to TKT-143/TKT-150, so this slice records WHAT must be emitted (action/actor/role/resource/reason/status/kid) and proves emission via the fake; 401 carves out per TKT-145 (rate-limit log only); distinct reason codes (`cross-tenant`, `org-mismatch`, `not-owning-party`, `role-denied`, `platform-read-only`, `unknown-key`, `privileged-key`, `kv-shadow`, `reason-too-long`, `reason-invalid`, `durations-shape`, `kv-value`, `unknown-object`, `unknown-surface`) let TKT-150 emitters distinguish read vs write vs validation denials | Hard-wiring audit_log inserts here (rejected: duplicates TKT-150's slice, bypasses TKT-126 signing)                                                                             |
| 2026-09-22 | S3 provider split via `Target.S3Key`; platform same-`kid` reason read allowed with `AuditRead` flag                     | Matrix S3 grants providers ONLY own `service_slot_durations` while denying all org-level keys — the key under write must enter the decision, so the target carries it; NT-D5 requires same-`kid` platform reads to be audit-logged, hence the flag the caller must honor                                                                                                                                                                                                                                                                                                                     | Splitting S3 into two surfaces (rejected: TKT-145 numbers rows S1–S7, no redesign); silent platform reads (rejected: NT-D5 mandates audit-logged reads)                         |
| 2026-09-22 | `golang.org/x/text` indirect→direct (same v0.42.0) for NFC normalization                                                | NFC is a TKT-145 §2 stored-encoding MUST; x/text was already an indirect dep of `apps/core` (BSD-3-Clause, same license family as cleared rows) so this is a promotion, not a new adoption — license-first satisfied with no new component; `go mod tidy` offline change is a one-line comment strip                                                                                                                                                                                                                                                                                         | Hand-rolled NFC tables (rejected: normalization correctness is not hand-rollable); skipping NFC (rejected: violates the §2 stored-encoding rule)                                |
| 2026-09-22 | Commit gate-verified tree as-is; QA Low+Info findings deferred to follow-ups                                            | backend-testing 34/34 @88.8% + backend-qa vet 0/gofmt clean passed on this exact tree; fixing C1-strip predicate, ReasonPtr comment, dead runeCount, StripReasonDeep narrowness, EmitDenial caller discipline, trivia now would mutate the gated tree — ticket-only row keeps code byte-identical to gate evidence                                                                                                                                                                                                                                                                           | Fix-in-this-commit (rejected: invalidates gate proof; follow-ups stay out of scope)                                                                                             |

## Acceptance criteria

- [x] Mass-assignment allowlist enforced; unknown-key write → 4xx + denial audit. (Evidence: `ValidateBody` in `apps/core/internal/bookingconfig/allowlist.go` — per-object writable sets verbatim from TKT-145 §3, readonly/phantom/never-writable keys → 422 `privileged-key`, unknown → 422 `unknown-key`, KV shadow → 422 `kv-shadow`, atomic by construction (pure function, no storage I/O); `TestNeverWritableSweep` covers all 23 injection families × 4 objects, `TestKVShadowSweep` covers every typed-vocabulary key, `go test ./internal/bookingconfig/` green.)
- [x] Negative tests (role × reader × injection) pass. (Evidence: NT-R1–R8 in `config_test.go`, NT-D1–D5 in `reason_test.go` incl. fixture pair `testdata/consumer_availability_feed.json` (zero `"reason"` hits) vs `testdata/privileged_override_read.json` (key present, same override id `ovr_001`), NT-M1–M7 in `allowlist_test.go` incl. NT-M1 atomicity re-read proof — 29 tests, all PASS, `go test ./internal/bookingconfig/ -count=1`.)
- [ ] `go test ./...` passes with ≥60% coverage on touched `internal/` packages. (Evidence FOR the touched package: 88.8% statements on `internal/bookingconfig`, `go test ./internal/bookingconfig/ -coverprofile` green; BLOCKED repo-wide: `go test ./...` fails in `internal/authz`, `internal/models`, `internal/journey`, `internal/provision` — proven pre-existing by re-running those packages with this slice stashed+moved away (`/tmp/opencode/pristine.log`, identical failures). Those failures belong to other slices' in-flight work, untouched here. Handing to backend-testing for the suite gate.)
- [ ] `go vet ./...` reports no issues; code merged. (Evidence FOR vet: `go vet ./...` in `apps/core` exits 0; `gofmt -l` clean; NOT merged: uncommitted per ticket instruction — atomic commit owned by backend-auth only after backend-testing + backend-qa report green.)

## Verification

- V1 `go build ./...` (`apps/core`): clean.
- V2 `go test ./internal/bookingconfig/ -count=1`: ok — 29/29 PASS (NT-R1–R8, NT-D1–D5, NT-M1–M7 + matrix allow/deny sweeps + encoding unit tests + fixture pair tests).
- V3 `go test ./internal/bookingconfig/ -coverprofile`: 88.8% statements (≥60% gate met on the touched package).
- V4 `go vet ./...` (`apps/core`): exit 0, no issues.
- V5 `gofmt -l internal/bookingconfig/`: clean.
- V6 `go test ./...` (`apps/core`): FAILS in `internal/authz`, `internal/models`, `internal/journey`, `internal/provision` — re-ran those four packages with this slice fully removed (go.mod change stashed, `bookingconfig/` moved away): identical failures → pre-existing, out of scope, left untouched. (`internal/audit` `TestTamperDetection_ModifiedSignature` failed in one run, passed the next — flaky/order-dependent, also untouched.)
- V7 No schema change: diff touches code + tests + ticket + one-line `apps/core/go.mod` indirect→direct promotion only; no `internal/models/`, no `migrations/`, no ADR/index/session edits (migration-policy Go-first chain not triggered).
- V8 Uncommitted as instructed: `git status` shows the slice as unstaged/untracked only; atomic commit pending backend-testing + backend-qa green.

## Risks / open questions

- ADR-004 role granularity may force a role refinement back to ADR-004.
- Policy JSONB allowlist must stay in sync with TKT-103 value work.
