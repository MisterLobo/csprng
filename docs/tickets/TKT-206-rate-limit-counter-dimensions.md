# Ticket: Rate-limit counter dimensions (TKT-147 §2 ↔ `Counter` port conflict)

- **Type:** feature
- **Priority:** P5
- **Tags:** backend, security, architecture
- **Status:** open (architect ruling issued 2026-10-02; **`ADR-028` is now `accepted`** — user-accepted 2026-10-02T04:55:09+08:00 after `security: ACCEPT` 04:19:10 and `backend-lead: ACCEPT` 04:34:08. The ADR gate is discharged, but this parent's start gate is now `TKT-206b`'s seven reviewer conditions (B2, B4, B5(ii), B6, B7, B8, B3-a) plus `TKT-205`'s threshold ratification) — see the decision-log row below)
- **Responsible agent:** backend-lead (build lane `TKT-206b`), architect (docs lane `TKT-206a`)
- **Created:** 2026-10-02
- **Depends on:** TKT-163 (pooled Valkey client — the `Counter` port + adapter, `done`), TKT-153 (the build that surfaced the conflict; owned by another lane), ADR-015 D2 (frozen port surface), ADR-023 (accepted 2026-09-24 — Valkey key family + fail-closed)
- **Related:** TKT-147 (sealed design record, `done` — normative rate-limit spec), TKT-165 (fraud-layer IP velocity, `draft` — does **not** cover the anonymous L5 case), TKT-166 (valkey-go license clearance, `done` — no new dependency in this ticket)
- **ADR:** `docs/adr/ADR-028-rate-limit-counter-dimensions.md` (ruling; acceptance is a gate for `TKT-206b`) + the appended amendment section at the end of `docs/adr/ADR-023-valkey-service-cache.md`
- **Linked sessions:** `docs/sessions/2026-10-02.md`

## Goal

The availability query limiter can charge every rate-limit dimension the accepted design specifies — per caller **and** per (caller, provider target), with sustained **and** burst windows — and TKT-153 AC 1 ("Rate limit enforced (caller + target)") becomes truthfully checkable, without weakening the sealed `TKT-147 §2` spec to fit an under-parameterized port.

## Background / context

`TKT-147 §2` (`docs/tickets/TKT-147-availability-query-hardening.md:76-118`) specifies L1–L5 with "a request must pass BOTH" (`:78`), two-tier fixed windows (`:105`), and a hashed caller identity with literal `provider_id` (`:99-104`). The landed port is frozen at three inputs:

```go
// apps/core/internal/availability/counter.go:50
Incr(ctx context.Context, kid, sub string, ttl time.Duration) (int64, error)
```

so L2 (provider target) and the 10s burst window have no carrier, and L5 (anonymous source IP) has none plus no IP identity anywhere in the request path. TKT-153 recorded the deferral (`TKT-153:100`, `:154`, `:179`) and AC 1 stays unchecked as a result. Architect ruling: `ADR-028` D1–D10 (amend the port; narrow only L5/key-vocabulary in the sealed spec; keep the L1 key byte-identical so the rollout is amplification-free).

## Scope

- In scope:
  - The ADR-028 contract: port signature, key grammar, window identity, `Retry-After` derivation, enforcement order, rollout/eviction rules, L5 withdrawal.
  - The two child lanes below (docs record; port/adapter build).
- Out of scope / non-goals:
  - Threshold retuning — every value stays PROPOSED-pending-product (`TKT-147:94-96`).
  - TKT-147 file edits (sealed `done` record; the narrowing lives in ADR-028 + `TKT-206a`).
  - TKT-153 file edits (another lane owns it; reconciliation pointers are named as handoffs below, never applied here).
  - Any new dependency/tool/runtime — none is needed (`PTTL` is a Valkey built-in; valkey-go already cleared at `docs/architecture/license-policy.md:68`).

## Phase / scope map

| Child | Lane | Status | Close bar | Landing commit SHA |
| ----- | ---- | ------ | --------- | ------------------ |
| `TKT-206a-rate-limit-narrowing-record.md` | docs — the TKT-147 §2 narrowing record + index/trace | draft | The five narrowings are enumerated with ADR-028 anchors and the index rows exist; the sealed file is provably unmodified | 75052be8 |
| `TKT-206b-counter-dimension-port-build.md` | build — amended port, L2, burst window, `Retry-After` | draft | `ADR-028` accepted, code lands, tests + coverage + vet green, NT-Q16 re-measured | — |

Neither child may close on the other's work (`docs/tickets/TEMPLATE.md` subticket-execution rule 3).

## Plan

1. `ADR-028` review and acceptance by `security` (fail-closed, key hygiene, PII) and `backend-lead` (port/adapter conformance) — the gate for the build lane.
2. `TKT-206a` in parallel with (1) — it records narrowings, not code.
3. `TKT-206b` after (1) — expand-only landing (additive keys, unchanged L1 key), then the soak/eviction measurement.

## Handoffs (named, not ACs)

- **`docs/tickets/README.md` index rows** for TKT-206 / TKT-206a / TKT-206b — owner PM (per `AGENTS.md` ticket-index ownership).
- **`docs/adr/README.md` index row** for `ADR-028` — owner architect (carried in `TKT-206a`).
- **Stale citation `TKT-153:59`** ("while ADR-023 is draft" — ADR-023 has been `accepted` since 2026-09-24, `ADR-023:3`) and the `TKT-153:105` NT-Q5 reasoning that ADR-028 D9 supersedes — owner: the TKT-153 lane (file is modified in this working tree; not touched here).
- **L5 edge probe-blunting** (gateway edge / TKT-106c) — owner: edge/discovery lanes; `TKT-165` is adjacent but explicitly non-denying and authenticated-only.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-02 | Split into two phase children (`a` docs record, `b` build) under this parent | The two lanes have different close bars and different reviewers: the narrowing record needs no code and no ADR acceptance, while the port build is gated on ADR-028 acceptance (`AGENTS.md`). One ticket with both would either stall the docs record behind an acceptance gate or let code land under an unaccepted contract | One flat ticket (rejected: its ACs would mix "no bytes changed" and "code merged" — a docs proof and a build proof in one close bar); three tickets with no parent (rejected: `docs/tickets/TEMPLATE.md` requires the parent to keep the phase/scope map and the SHA trail) |
| 2026-10-02 | Numbered TKT-206, not TKT-205 | TKT-205 was taken while this ticket was being cut: `docs/tickets/TKT-205-rate-limit-threshold-decision.md` (PM bookkeeping, product sign-off on the L1–L5 values) appeared untracked in this working tree. Two tickets cannot share a number, and that file is another lane's | Filing over/next to TKT-205 (rejected: would clobber or alias another lane's file); renumbering the PM ticket (rejected: not this lane's file) |
| 2026-10-02 | The docs lane also owns the `ADR-028` index row, but not the ticket-index rows | `docs/adr/README.md` states its table mirrors every ADR and has no separate owner in `AGENTS.md`, while the ticket index is explicitly PM-owned; splitting them keeps each table single-writer | Adding the ticket-index rows here (rejected: explicit PM ownership — recorded as a named handoff instead) |
| 2026-10-02 | Filed the port build even though TKT-153 already owns "rate limiting" | TKT-153's AC 1 is a *behavioral* AC; this lane is a *cross-cutting contract change* touching `internal/availability` + `internal/cache` + `server.go` wiring, which the ticket-first workflow requires to be its own gated unit with its own close bar. TKT-153 remains the AC-1 owner and is not edited here | Folding the port change into TKT-153 (rejected: it would put a port-contract amendment inside a slice that another lane is actively editing, and ADR-015 D2 requires the amendment to carry its own ticket); leaving the amendment with no ticket (rejected: an ADR mandating code with no owner is the orphaned-obligation failure mode) |
| 2026-10-02 | **`ADR-028` `accepted` (user-only authority) — recorded here because `AGENTS.md` requires the linking ticket to record its ADR's acceptance** | The ADR went `draft` -> `reviewed` at `c5d7d63` after `security: ACCEPT` (2026-10-02T04:19:10+08:00, C1-C8 discharged on re-review) and `backend-lead: ACCEPT` (2026-10-02T04:34:08+08:00, B1/B3 discharged in text, "Residual blockers to `reviewed`: none"), then the **user** accepted it at 2026-10-02T04:55:09+08:00. No agent set `accepted`; the Supervisor recorded the user's decision on explicit instruction. Acceptance makes ADR-028 the governing decision for the counter dimensions and discharges `AGENTS.md`'s ADR gate | Treating the reviewers' ACCEPTs as sufficient (rejected: `accepted` is user-only, so the gate is a second, human act — the two reviewer verdicts and the user acceptance are three distinct steps, not two); recording acceptance on TKT-206b alone (rejected: this parent is the lane that owns the decision and the linkage, and `TKT-206b` is a build ticket whose own start gate is still open) |
| 2026-10-02 | Supersede the `:85` risk sentence ("ADR-028 is draft; if security rejects...") — retire the reject-branch as history | ADR-028 is `accepted` by the user at 2026-10-02T04:55:09+08:00 after `security: ACCEPT` 04:19:10 and `backend-lead: ACCEPT` 04:34:08 (both recorded in the row above, :69); the draft-plus-reject premise is therefore false and the acceptance gate it guarded is discharged; the live residual is the L5 edge quota remaining unowned per TKT-206a:86 | Keep the :85 sentence as written (rejected: it asserts a draft state that is no longer true and a reject-branch the reviewers have closed — retained only as history); pre-decide the edge-quota fallback here (rejected: unowned gateway work, flagged to the supervisor per TKT-206a:86, not this lane's to invent) |
| 2026-10-02 | Resolve the `:5` start-gate TKT-205 limb as DISCHARGED; the seven B-conditions plus threshold half stay open, so TKT-206b stays draft/HOLD | TKT-205 reads `done` (:5) with 7/7 bars green, human-ratified 2026-10-02 as drafted (`457a5b0`) and closed (`5387a21`), index `done` (README :222); that limb of the :5 gate is therefore discharged; the other limb is NOT — TKT-206b :5 still lists B2, B4, B5(ii), B6, B7, B8, B3-a plus the threshold-ratification sentence as open, so 206b stays draft/HOLD | Treat TKT-205 as still gating (rejected: its close row and index-done discharge it); treat the B-conditions as discharged with it (rejected: they live in TKT-206b text, untouched by the 205 close — this parent does not edit that file) |
| 2026-10-02 | Designate backend-lead as single parent DRI, architect concurring per the :6 lane-split (leave :6 text intact) | One writer per wave is required for append-only safety; :6 already splits the build lane to backend-lead and the docs lane to architect with the architect concurring, so the parent DRI is recorded here as backend-lead without altering :6 | Dual-DRI parent (rejected: two writers on one file breaks the single-writer wave); rewrite :6 to name one owner (rejected: the :6 lane-split stands — this row records the parent DRI, not a re-split) |

## Acceptance criteria

- [x] **AC1** — `ADR-028` status reads `accepted` with both acceptors recorded. Pass bar: `rg -n 'Status:' docs/adr/ADR-028-rate-limit-counter-dimensions.md` shows `accepted`.
- [ ] **AC2** — `TKT-206b` closed with its own ACs checked (per-target charge proven, burst window proven, `Retry-After` derived). Pass bar: all boxes in `docs/tickets/TKT-206b-counter-dimension-port-build.md` are checked and its SHA is in the map above.
- [ ] **AC3** — `TKT-206a` closed with its own ACs checked. Pass bar: all boxes in `docs/tickets/TKT-206a-rate-limit-narrowing-record.md` are checked and its SHA is in the map above.
- [ ] **AC4** — TKT-153 AC 1 checkable: with `TKT-206b` landed, a per-target sweep test exists that fails at the target ceiling while the caller bucket still has headroom. Pass bar: `go test ./internal/availability -run TestNTQ3 -count=1` in `apps/core` exits 0 and the test asserts per-target isolation.

## Verification

- Sources read before cutting: TKT-147 §1–§6; TKT-153 decision log; `ADR-023` (`:3,29,30,41,44,89-96,106,108,135`); `apps/core/internal/availability/counter.go` + `counter_test.go`; `apps/core/internal/cache/{counter,keys,client}.go` + `counter_test.go` + `contract_test.go`; `apps/core/internal/availability/query.go` + `ports.go`; `apps/core/internal/server/availability_wiring.go`, `server.go:253-263`, `availability_handler.go:20-56`; `docs/architecture/license-policy.md:67-68`.
- No code changed by this ticket (docs lane only so far) — `git diff --name-only -- '*.go'` shows no availability/cache change from this ticket's commits.
- AC1 probe 2026-10-02 (`rg -n 'Status:' docs/adr/ADR-028-rate-limit-counter-dimensions.md`, exit 0): `3:- **Status:** `accepted` (2026-10-02T04:55:09+08:00) — **accepted by the user**, the only authority permitted to set this state per `AGENTS.md` ("`accepted` (user-only) … No agent may set `accepted`"). No agent authored this transition; the Supervisor recorded the user's acceptance on the user's instruction. Preceded by `reviewed` (2026-10-02), promoted from `draft` after **`security: ACCEPT`** (2026-10-02T04:19:10+08:00, C1–C8 discharged on re-review) and **`backend-lead: ACCEPT`** (2026-10-02T04:34:08+08:00, B1/B3 discharged in text; "Residual blockers to `reviewed`: none"). Structural review performed by the author per explicit user ruling, with those two as the other required reviewers — the author is therefore not the sole reviewer of this ADR. **Acceptance of the ADR does not start the build:** `TKT-206b`'s start gate is now the reviewer conditions recorded in the `backend-lead` re-review below (B2, B4, B5(ii), B6, B7, B8, B3-a) plus `TKT-205`'s threshold ratification; all remain open.` — bar passes verbatim, AC1 ticked.

## Risks / open questions

- **Acceptance gate:** `ADR-028` is `draft`. If `security` rejects the L5 withdrawal, the fallback is the edge-quota route (a gateway-side anonymous quota, not a Core counter) — recorded as a decision to be taken at review, not pre-decided here.
- **Key cardinality:** L2 multiplies counter keys against a 256mb `allkeys-lru` budget (`infrastructure/helm/valkey-values.yaml:35-36`); eviction pressure becomes under-enforcement on the per-target ceiling. Per-key byte cost is `verify` (unmeasured) — `TKT-206b` owns the soak.
- **NT-Q16 evidence:** TKT-153's p95 680ns figure (`TKT-153:149`) is hermetic over one fake counter; production charges up to three keys in one round trip, so the budget must be re-measured before close.
- **Thresholds stay PROPOSED:** nothing in this ticket may retune 60/min, 30/min, 15/10s, 8/10s, 120/min, or 10/min.
