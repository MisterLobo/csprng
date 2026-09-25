# Ticket: Recording retention/lifecycle owner (deleter, tombstone, reconciler)

- **Type:** feature
- **Tags:** backend, database
- **Status:** open (owner pro tem backend-lead; interim landed 2026-09-26; first build row confirms or replaces)
- **Responsible agent:** backend-lead (owner pro tem — confirm at first row)
- **Created:** 2026-09-26
- **Linked sessions:** `docs/sessions/2026-09-26.md`
- **Required by:** ADR-001 exception (c) conditions (ADR-001:169-170) and ADR-026 §11 retention item — ADR-026 acceptance is conditional on this ticket existing with its interim recorded
- **Related:** TKT-180 is the ticket TKT-179's §11-retention box points at; TKT-146 (booking retention matrix) for window semantics; ADR-010 (SeaweedFS `recordings/{tid}/{sid}` linkage via envelope deletion)

## Goal

Every recording consent lifecycle has a named owner and a working deleter: lifecycle transitions, tombstone, background reconciler, `consent_status` writer/`CHECK`/transitions, Go-first migration compliance — with a 24h default-deny interim (consent timeout → declined, withdrawn blocks playback) from day one.

## Background / context

ADR-001 accepted exception (c) (per-booking wrapped ephemeral consumer privkey escrow for recovery) strictly conditioned on: retention/deletion owned by a named follow-up ticket with a 24h default-deny interim. That ticket never got cut — this is it. Without it, ADR-026 acceptance would violate ADR-001's own condition, and TKT-125 Phase 5 (lifecycle) has no destruction semantics to build on.

## Scope

- In scope:
  - Lifecycle deleter (envelope + escrow + tombstone write, backup bound stated).
  - Tombstone shape + reconciler (sweeps unfinished deletions; idempotent re-runs).
  - `consent_status` writer + `CHECK` + transitions (timeout → declined per 24h interim; withdrawn → playback blocked).
  - Go-first migration compliance (Bun models → register → `migrate diff` → same commit).
  - Interim enforcement: 24h default-deny from first commit (no lifecycle code runs open-ended).
- Out of scope / non-goals:
  - Playback/read-path gating details (consumer slices reference the `consent_status` contract).
  - Booking-lifecycle destruction (TKT-125 Phase 5 owns its own semantics; this ticket is the recording-side precedent).
  - Transcription artifact lifecycle (separate §11 item, TKT-179 tracks it).

## Plan

1. Name implementation owner at open; cut migration + deleter + reconciler slices.
2. Land interim (24h default-deny) first; full lifecycle after.
3. Gates per repo QA workflow (`go test` + `go vet`, ≥60% touched `internal/`, coverage reviewed).

## Decision log (reasoning required)

| Date       | Decision                                                                     | Reasoning                                                                                                                               | Alternatives rejected (and why)                                                                                               |
| ---------- | ---------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-26 | Cut as the ADR-001(c) condition ticket; interim first, full after            | Acceptance of ADR-026 is gated on existence + interim, not on full build — interim unblocks the ADR while the deleter is built properly | Block ADR-026 on full lifecycle build (rejected: serialises acceptance behind the largest slice; interim bounds the risk now) |
| 2026-09-26 | Open with backend-lead owner pro tem (user); confirm-or-replace at first row | Ticket needs an owner to start but naming one is itself the open-gate decision — pro tem unblocks with an explicit confirmation hook    | Leave draft until a permanent owner volunteers (rejected: ownerlessness is exactly what this ticket was cut to end)           |

## Acceptance criteria

- [x] Interim live: 24h default-deny enforced (timeout → declined, withdrawn → playback blocked) with test proof. Interim landed `ddd498f`; enforcement is at storage + verdict layer — no distribution path exists yet, so no playback can be wrongly allowed _or_ correctly blocked (named condition K2, not a fail-open).
- [ ] Deleter live: envelope + escrow deletion + tombstone, idempotent, reconciler sweeping.
- [x] `consent_status` writer + `CHECK` + transitions live with migration compliance (model ≡ SQL, same commit). Model registered in `TenantModels()` + `tenantExtraChecks/Indexes`; `000022` (+ additive `000023` for `consent_seq`).
- [ ] Backup bound stated (deletion ≠ backup erasure; retention + access control recorded).
- [x] `go test ./...` green, `go vet` clean, internal coverage ≥60% on touched packages. (touched: recordingconsent 87.7%, models 82.7%, provision 82.6%; vet exit 0.)

## Verification

Evidence date: 2026-09-26, commit `ddd498f` (interim slice).

- Default-deny matrix proven: unknown/empty/misquoted/expired/declined/withdrawn/no-row/transport-error/parse-error/corrupt-status all deny; granted+fresh allows; 24h boundary at nanosecond resolution plus an at-the-DB-clock-instant fixture and a 1h-aged case.
- Fail-closed everywhere: nil DB, zero identity, zero prompt time, zero `now`, granted-without-timestamp, CAS-lost update, CHECK violation. Time is DB-clock inside the predicate; a hermetic pin forbids any caller timestamp or `now()` arithmetic.
- **F1 fail-open found by security and fixed:** `created_at` is the transaction timestamp, so same-transaction prompt pairs tied and a `granted` could win by plan luck. Now ordered on a `BIGSERIAL consent_seq` (strictly increasing per insert, `NOT NULL UNIQUE`), with a fail-closed `denied:ambiguous-order` backstop if the two newest rows still tie. Live regression `TestLiveTiedCreatedAtResolvesToDeterministicLatest`; ambiguity backstop proven by dropping UNIQUE on a scratch schema.
- **K6 mutation floor closed:** the old 1s-aged fixture let sub-second guard widenings escape; the hermetic pins now forbid any interval/arithmetic on `now()`, and the dev reproduced the old escape and its new catch via `go test -overlay`.
- Live tests run against real Postgres (fail loudly, no skip). Migration `000023` executed up/down verbatim in a transaction then rolled back; `000022` byte-untouched.
- Named conditions (security): K1 tiebreaker (done), K2 wire `AuthorizePlayback` into the distribution path when one exists — the gate that makes "withdrawn blocks playback" real, K3 prompt producer + scheduled `SweepExpired`, K4 cross-tenant negative test, K5 audit events for grant/decline/withdraw/expire, K6 mutation floor (done), K7 ERD/`table-schemas.md` refresh + `migrate diff` gap recorded in migration-policy. F3: the interim occupies the `recording_artifacts` name with a consent-only shape, so artifact-dimension columns (and per-track consent) need an additive migration later.

## Risks / open questions

- Owner still pro tem — confirm at first build row.
- Playback gating contract must reference `consent_status` semantics exactly once (avoid dual authorities).
- SeaweedFS object deletion vs envelope deletion ordering (ADR-010 linkage) needs a stated rule before build.
- `EnsureTenantSchema` has no additive-column path: a tenant schema created before `000023` fails closed (deny + error) on the gate once wired — currently harmless (no non-test callers, no production rows).
