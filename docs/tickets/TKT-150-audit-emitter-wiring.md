# Ticket: Audit emitter wiring

- **Type:** feature
- **Tags:** backend, security
- **Status:** in-progress (dispatch 2026-10-01 backend-dev; handoff on TKT-143 done 2026-10-01 per README:3; HOLD lifted — build authorized)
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
| 2026-10-01 | (backend-dev) DISPATCH open→in-progress: interface re-verified live 2026-10-01 (AuditLogger `logger.go:239`, transitSigner `:250-258`, `Log :291`, `Verify :432`, `WithOutcome :208`/`WithFailureReason :180`/`WithMetadata :215`, `PlatformAuditLogger Log :64`/`Verify :216`, ADR-024:71 canonical; signatures unchanged, line drift only) + un-HOLD row stands; TKT-188 RULED constraint (Status draft, CRUD/saga flows unwritten) so transition CALL SITES inside booking mutations may not exist — build emitter package + denial path + fixtures + tests, wire what exists, defer transition-hook follow-ups to TKT-188 BY NAME, never invent flows | Guardrails binding: REAL-first, fake-transitSigner hermetic, no prod keys/slugs, amount-cents/authority/PII exclusion; TKT-143 live line drift noted (matrix table now ~:88-105, actor/allowlist ~:107-114 vs cited :81-102/:104-111 — content unchanged) | Improvising around missing call sites (rejected: stealth flow invention; constraint ruled, not routed around) |
| 2026-10-01 | (backend-dev) BUILD progress: emitter package wired (`audit/emitter.go`: 10 emitting actions + F outcome=failed + D outcome=denied/core-4, 4 terminal no-emit refuse, closed-12 triggers, closed metadata keys, tid presence+slug-absence, sha256:hex idem-ref, actor resolve user-hash/system-NULL/service-vocab with email+UUID global-sub reject, unknown-key-reject no-partial-write) + `audit/denial_sink.go` (SignedDenialSink: bookingconfig seam → exactly-one signed Log 403/422, 401/non-denial/unattributable shed-with-counter, single-attempt no-retry, metadata `{}` with raw kid/role excluded) + `audit/backpressure.go` (required-unsampled vs 429-sampled-upstream classification, AsyncBudget mechanism with NO defaults) + fixtures (`testdata/booking_transition.json` + `booking_denied.json`, 4 asserts each incl. stored-artifact scans) + tests (`emitter_test/denial_sink_test/fixture_test`, hermetic fake-Transit). Scoped green: `go test ./internal/audit/... ./internal/bookingconfig/...` ok (audit pkg 61.1%, new files 66–100%, bookingconfig 88.8%), `go vet` clean on both, gofmt clean. bookingconfig UNTOUCHED (DenialEvent/DenialSink/EmitDenial seam + NT-R5/NT-R7 cardinality already complete; end-to-end AuthorizeWrite→signed-record proven from audit side). HOOKED: denial-emit path (AuthorizeWrite 403/422 → SignedDenialSink → signed Log). DEFERRED TO TKT-188 BY NAME (no call sites invented): PENDING→HELD payment-signal seam, provider confirm/reject (HELD→CONFIRMED/RELEASED), expiry timers (→EXPIRED), consumer/provider cancel (→CANCELLED), row-8 quorum-completer + corroborator metadata, row-13 human-approver branch, row-F trigger source, cancelledby-forged server derivation. Verify-tagged follow-ups (no values invented): V1 tid positive shape-match (owner ADR-025/TKT-141); V2 extended denial codes (org-mismatch, idempotency-conflict, config-surface codes on booking denials; product/security); V3 *-at/*-count enumeration (TKT-188 names keys); V4 sampling N/window/metric + queue-bound production pins (product/security; observed availability query-hit 256/100 cited, NOT adopted); V5 TKT-188 hook wiring above; V6 converge audit.bookingActorID with availability.IdentityHash on a shared helper at hook time; V7 signed-denial metadata `{}` (role/kid exclusion) to security at review; V8 live-Transit proof on dev/ephemeral slug only (never prod keys/slugs, never print tokens). NO commit (wave-2 gates own it); tree holds only this lane's files (+ pre-existing other-lane dirt untouched, incl. untracked `audit/keypair_test.go` which is NOT this lane) | Wave-2 owns: full-suite + coverage ≥60% + `go vet ./...` (testing/QA agents); this slice reports scoped evidence honestly, claims no full-suite green | Committing now (rejected: gates own the commit; wave-2 instructs after green) |

| 2026-10-01 | (backend-lead) ADJUDICATION vs `0c22f50` (8 files, +1798, live-cites re-verified 2026-10-01): 7 CHECK / 4 OPEN — AC1 OPEN (emitter fns cover all rows + denial hooked AuthorizeWrite→sink + terminals zero-call proven, but transition-hook call sites deferred to TKT-188 BY NAME so all-rows-wired conjunct unbuilt; no green-on-unbuilt); AC2 CHECK (contract tests pass hermetic fake-Transit incl LogSignsAndStoresDualInsert + Verify roundtrip/tamper/wrong-key, plus live AuthorizeWrite cross-tenant → one signed record; slice `go test` ok); AC3 OPEN (coverage met — audit 61.1%, bookingconfig 89.0%, total 63.3% ≥60 — and slice green, but module-wide exit 1; RED-but-not-slice-caused: 4 pre-existing internal/db RLS-venue refusals, identical pristine-HEAD proof; pass-conjunct fails so never asserted green); AC4 CHECK (`go vet` exit 0 re-verified, gofmt clean, code committed `0c22f50`); H1 CHECK (kid-scoped actor hash → distinct sub per tenancy; email+UUID global-sub rejected; cross-kid →403 + exactly one denial); H2 OPEN (closed-12 triggers, enums, sha256:hex ref, unknown-key-reject no-partial-write proven, but `*-at`/`*-count` enumeration conjunct verify-tagged V3); H3 CHECK (both fixtures landed, 4 asserts each incl stored-artifact scans; live content verified); H4 CHECK (slug-regex negative rule enforced + slug-absent fixtures; signer_kid never in metadata; positive shape V1 deferred by AC text itself to ADR-025/TKT-141, non-blocking); H5 CHECK (core-4 enforced; extended stays verify per AC text V2 non-blocking; 401 zero-calls; every 403/422 exactly one; terminals zero-calls); H6 OPEN (classification fail-closed + AsyncBudget validation + ShedCounter/Prometheus built, but N/window/metric + queue-bound pins verify-tagged V4 with NO defaults per backpressure.go:19-23/:53-57; 256/1:100 cited as precedent NOT adopted); H7 CHECK (amount/PII/slug/authority families rejected by forbidden+substring sets; raw sub/session/actor_ip absent; fixtures clean; unknown-key-reject closes allowlist). Status HELD in-progress (4 open; lifecycle respected — no qa skip, no close). Non-blocking Vs recorded: V1→ADR-025/TKT-141, V2→product/security, V6→hook time, V7→security review, V8→dev-slug live-Transit proof. Handoff note: 150's proofs feed TKT-141 S4 per ADR-025:89 — recorded, S4 NOT started. | Conjunctive boxes held open even where slices are green (rejected: checking on partial conjuncts or verify-tagged value-pins) |
| 2026-10-01 | (backend-lead) FOLLOW-UPS for the 4 open boxes (owner + trigger each): AC1+V5 → TKT-188 owner, trigger booking mutation/saga flows land then hook each deferred seam by name (payment-signal, confirm/reject, timers, cancel paths, row-8, row-13, row-F source, cancelledby-forged); AC3 → internal/db RLS-venue (test-env) owner, trigger 4 venue refusals resolved then re-run module-wide green (or re-scope AC3 to slice); H2/V3 → TKT-188, trigger `*-at`/`*-count` keys named then extend allowlist + tests; H6/V4 → product + security, trigger sign-off on N/window/metric + queue bounds + shed metric then pin AsyncBudget call sites | Leaving opens ownerless (rejected: every open box needs a named owner and a re-check trigger) |

## Acceptance criteria

- [ ] Emitters wired for all §2.3 rows + denial case; terminal no-emit rows hold.
- [x] Contract test against TKT-126 signing interface passes (stub or real).
- [ ] `go test ./...` passes with ≥60% coverage on touched `internal/` packages.
- [x] `go vet ./...` reports no issues; code merged.
- [x] Actor negatives (H1): distinct `sub` per tenancy for same email; global-`sub` input rejected; cross-`kid` → 403 + one denial. (TKT-143:106)
- [ ] Closed metadata keys (H2): `tid` opaque-only; `from/to_state` §2.3 enums; `trigger` closed-12 never `charge.succeeded`/`timer:*`/denial-rows; `idempotency_key_ref` sha256:hex-only; `*-at`/`*-count` explicit enumeration, no open categories; unknown-key-reject, no partial write. (TKT-143:108/:110)
- [x] Fixtures with 4-asserts each (H3): `booking_transition.json` + `booking_denied.json` — opaque-`tid` presence, zero-PII scan, key-absence-not-null incl. `reason`/`signer_kid`/slug/PII/amount-cents/authority-fields, unknown-key-reject. (TKT-143:110)
- [x] `tid` negative rule (H4): slug regex NOT the shape; positive shape-match later owner ADR-025/TKT-141; `signer_kid` never in metadata. (TKT-143:107)
- [x] Denial codes + cardinality (H5): core-4 enforced, extended stay verify; 401 zero-calls; every 403/422 exactly one denial; terminal rows zero-calls. (TKT-143:50/:102)
- [ ] Sampling/backpressure pins + metric (H6): async outbox, bounded queue + cap, shed-with-counter; 403/422 unsampled reserved; 429 sampled/aggregated; limiter/audit error → 429 never fail-open; N/window/metric + queue bound + shed metric pinned at acceptance as hermetic budget. (TKT-143:111)
- [x] Amount + authority exclusion (H7): amount-cents absent; `cancelledBy`/`provider_id`/`org_id`/`kid` absent server-derived-only; `actor_ip`/raw-`sub`/`session_id` absent from metadata. (TKT-143:109)

## Verification

- Adjudication verification 2026-10-01 (backend-lead, live): `git log` HEAD `0c22f50` + `git show --stat` = 8 files / 1798 insertions (matches citation); `go test -cover ./internal/audit/... ./internal/bookingconfig/...` ok — audit 61.1%, bookingconfig 89.0% (≥60% met); `go vet` on both packages exit 0; emitter/denial/backpressure live cites re-grepped (TerminalStates, slug-negative, sha256 ref, email+UUID reject, 401-drop, ShedCounter, AsyncBudget no-defaults); both fixtures read live; test inventory confirms matrix/terminal/negatives/core-4/trigger-vocab/unknown-key/tid-negative/exclusions/idempotency/open-categories + 403/422-forward/401-drop/AuthorizeWrite-wiring + both fixture tests + contract tests. Module-wide `go test ./...` RED-but-not-slice-caused carried from evidence (4 pre-existing internal/db RLS-venue refusals, pristine-HEAD proof) — never asserted green. Only this ticket file staged/committed; code tree untouched (untracked `audit/keypair_test.go` is NOT this lane, left alone).

## Risks / open questions

- TKT-126 interface churn could force emitter rework; pin the contract early.
- Denial-emit volume under scraping attacks (rate-limit interplay with TKT-153).
