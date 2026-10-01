# Ticket: Audit emitter wiring

- **Type:** feature
- **Tags:** backend, security
- **Status:** open (handoff on TKT-143 done 2026-10-01 per README:3; HOLD lifted — build authorized)
- **Responsible agent:** backend-lead
- **Created:** 2026-09-22
- **Depends on:** TKT-143 (design: emitter matrix + allowlist), TKT-126 Phase 2 (signing interface)
- **Linked sessions:** `docs/sessions/2026-09-22.md`

## Goal

Every ADR-007 §2.3 transition plus every denied attempt emits a signed audit event through the TKT-126 sink with tenant-local actor mapping, proven by contract and emitter tests.

## Background / context

TKT-143 (design-only) specifies the per-transition matrix, actor mapping, metadata allowlist, and denial-emit contract. This ticket wires the emitters behind the TKT-126 signing interface. Related: TKT-126, ADR-007 A3.

## Scope

- In scope:
  - Emitter wiring behind the TKT-126 signing interface (stub until TKT-126 lands, with contract test).
  - Denial-emit path on every A3 authZ rejection.
  - Emitter + contract tests (no-PII fixtures, opaque `tid`).
- Out of scope / non-goals:
  - TKT-126 signing infrastructure itself.
  - Notification side-effects (TKT-144/151).

## Plan

1. Wire emitters per the TKT-143 matrix against the TKT-126 interface.
2. Add the denial-emit path on authZ rejections.
3. Cover with contract + emitter tests.
4. Dispatch preconditions: re-verify `AuditLogger` Log/Verify signatures vs pin (`logger.go:239-248`); H-bar written down (this commit).
5. Wire emitters + denial-emit path per TKT-143 matrix (:81-102) + allowlist (:104/:108-109); fixtures + 4-asserts (:110); sampling/backpressure pins (:111).
6. Gates: `go test` ≥60% touched `internal/` + `go vet` clean (:45-46).

## Decision log (reasoning required)

| Date       | Decision                               | Reasoning                                                          | Alternatives rejected (and why)                                       |
| ---------- | -------------------------------------- | ------------------------------------------------------------------ | --------------------------------------------------------------------- |
| 2026-09-22 | Cut as build split from TKT-143 design | Wiring is gated on the TKT-126 Ph2 contract; design must pin first | Wiring inside design ticket (rejected: interface churn forces rework) |
| 2026-10-01 | (User) Inversion fix lands from TKT-143 (closed 2026-10-01): fixture proof lives here now — TKT-143 AC3 re-scoped to design-only, H1-H8 bar carried into acceptance below | TKT-143 closes on accepted design (matrix :81-102, allowlist :104/:108-109, fixtures spec :110); build-resident proof (fixtures, negatives, pins) is built here per README:3 handoff (design done opens Build) | Leaving the proof split ambiguous (rejected: conjunctive AC3 deadlocked design close on build output) |
| 2026-10-01 | (Security) BUILD-GO-WITH-CONSTRAINTS (recorded at TKT-143 close): Ph2 stable, deferral lifted, all H acceptance-time; REAL-first against logger.go:239-248, fake-transitSigner hermetic, dev-slug live proof never prod keys, interface re-verified at dispatch | H1-H8 bar (actor negatives, closed-key + unknown-key-reject, fixture 4-asserts, tid negative rule, denial codes + cardinality, sampling/backpressure pins, amount/authority exclusion; B1 mirror stays TKT-126 Ph4) enforced at acceptance; ADR-024:71 canonical over TKT-126:94 shorthand; gates go test ≥60% touched internal/ + go vet clean (:45-46) | Unconstrained build (rejected: hermetic/dev-slug/interface guardrails are the acceptance bar) |
| 2026-10-01 | Status draft→open: handoff fires on TKT-143 done 2026-10-01 per README:3; entry conditions met (matrix + allowlist + security review via 143 done; Ph2 pin TKT-126:222/:249/:230-232; deferral lifted) | Design done opens Build; TKT-143 close carries the accepted design + H-bar | Staying draft after handoff (rejected: README:3 fires open on design done) |
| 2026-10-01 | HOLD lifted: all HOLD legs met — Ph2 TKT-126:222/:249/:230-232 + matrix + allowlist + review via TKT-143 done + deferral lifted (TKT-143 lift row) + architect TKT-143:51/:55 + security GO (TKT-143:62); build authorized | Conjuncts were matrix + allowlist with security review AND Ph2 acceptance; each leg now dated and checked | Keeping HOLD after legs met (rejected: HOLD gates build start, legs are satisfied) |

## Acceptance criteria

- [ ] Emitters wired for all §2.3 rows + denial case; terminal no-emit rows hold.
- [ ] Contract test against TKT-126 signing interface passes (stub or real).
- [ ] `go test ./...` passes with ≥60% coverage on touched `internal/` packages.
- [ ] `go vet ./...` reports no issues; code merged.
- [ ] Actor negatives (H1): distinct `sub` per tenancy for same email; global-`sub` input rejected; cross-`kid` → 403 + one denial. (TKT-143:106)
- [ ] Closed metadata keys (H2): `tid` opaque-only; `from/to_state` §2.3 enums; `trigger` closed-12 never `charge.succeeded`/`timer:*`/denial-rows; `idempotency_key_ref` sha256:hex-only; `*-at`/`*-count` explicit enumeration, no open categories; unknown-key-reject, no partial write. (TKT-143:108/:110)
- [ ] Fixtures with 4-asserts each (H3): `booking_transition.json` + `booking_denied.json` — opaque-`tid` presence, zero-PII scan, key-absence-not-null incl. `reason`/`signer_kid`/slug/PII/amount-cents/authority-fields, unknown-key-reject. (TKT-143:110)
- [ ] `tid` negative rule (H4): slug regex NOT the shape; positive shape-match later owner ADR-025/TKT-141; `signer_kid` never in metadata. (TKT-143:107)
- [ ] Denial codes + cardinality (H5): core-4 enforced, extended stay verify; 401 zero-calls; every 403/422 exactly one denial; terminal rows zero-calls. (TKT-143:50/:102)
- [ ] Sampling/backpressure pins + metric (H6): async outbox, bounded queue + cap, shed-with-counter; 403/422 unsampled reserved; 429 sampled/aggregated; limiter/audit error → 429 never fail-open; N/window/metric + queue bound + shed metric pinned at acceptance as hermetic budget. (TKT-143:111)
- [ ] Amount + authority exclusion (H7): amount-cents absent; `cancelledBy`/`provider_id`/`org_id`/`kid` absent server-derived-only; `actor_ip`/raw-`sub`/`session_id` absent from metadata. (TKT-143:109)

## Verification

Not yet run.

## Risks / open questions

- TKT-126 interface churn could force emitter rework; pin the contract early.
- Denial-emit volume under scraping attacks (rate-limit interplay with TKT-153).
