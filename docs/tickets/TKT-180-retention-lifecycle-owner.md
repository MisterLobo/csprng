# Ticket: Recording retention/lifecycle owner (deleter, tombstone, reconciler)

- **Type:** feature
- **Tags:** backend, database
- **Status:** open (owner pro tem backend-lead; first decision row confirms or replaces)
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

- [ ] Interim live: 24h default-deny enforced (timeout → declined, withdrawn → playback blocked) with test proof.
- [ ] Deleter live: envelope + escrow deletion + tombstone, idempotent, reconciler sweeping.
- [ ] `consent_status` writer + `CHECK` + transitions live with migration compliance (model ≡ SQL, same commit).
- [ ] Backup bound stated (deletion ≠ backup erasure; retention + access control recorded).
- [ ] `go test ./...` green, `go vet` clean, internal coverage ≥60% on touched packages.

## Verification

Not yet run (draft; no code).

## Risks / open questions

- Owner TBD — backend-lead suggested; confirm at open.
- Playback gating contract must reference `consent_status` semantics exactly once (avoid dual authorities).
- SeaweedFS object deletion vs envelope deletion ordering (ADR-010 linkage) needs a stated rule before build.
