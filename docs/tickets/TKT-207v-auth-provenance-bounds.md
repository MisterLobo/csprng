<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207v — `G-SIGNAL-AUTH-PROVENANCE` re-derivation for the wave-1 join ticket

- **Type:** docs
- **Priority:** P3
- **Tags:** backend, security, docs
- **Status:** done
- **Responsible agent:** project-manager (next action: dispatch)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-11-04); backend-auth (implementer lane, pending — consulted, NOT a verdict giver); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-11-04
- **Linked sessions:** `docs/sessions/2026-11-04.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) `accepted` 2026-10-22 (Deferred row 5); [TKT-207a](TKT-207a-precode-gates.md) (the recorded bounds being re-scoped, not re-set)

## Goal

Backend-auth records the re-derived `G-SIGNAL-AUTH-PROVENANCE` numeric bounds for the wave-1 join-ticket plane — `jwks-max-age` against the wave-1 kid-cache, the carried-over revocation-propagation (60 s) and unauthenticated-socket deadline (5 s), and the NEW join-ticket TTL and skew inputs — so TKT-207t (mint), TKT-207u (provisioning) and signal `validate_ticket` (TKT-207c lineage, the verification consumer) consume numbers instead of inventing them. TKT-207w is tenant-room-room-map-key, not a verification consumer.

## Background / context

Deferred row 5: "`G-SIGNAL-AUTH-PROVENANCE` re-derivation — `jwks-max-age` against wave 1's kid-cache (not vacuous), the revocation-propagation bound (60 s) and the unauth-socket deadline (5 s) carried over, and the NEW join-ticket TTL and skew inputs"; owner backend-auth, blocks "Production signaling-auth admission (upheld from ADR-022:151)". [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) D3 re-scopes: "`jwks-max-age` is NOT vacuous: there IS a key cache to bound — wave 1's kid-cache (`auth.rs:101`, governed by `jwks_max_age_secs` and the fail-closed unknown-kid rule) and, from wave 2, the public-key cache … The revocation-propagation bound (60 s) and the unauthenticated-socket deadline (5 s) carry over unchanged, consumed here and not re-set by this ADR. The join-ticket TTL and skew are NEW inputs for backend-auth … backend-auth owns that re-derivation; this ADR sets and changes no numeric bound." The three bounds were recorded and security-approved in [TKT-207a](TKT-207a-precode-gates.md). The join-ticket freshness numbers (TTL, clock-skew tolerance) are not part of the paper posture's bound set — the paper posture never named the join ticket's own freshness numbers.

## Scope

- In scope:
  - The re-derivation record: the five numbers — `jwks-max-age` (against wave 1's kid-cache), revocation-propagation 60 s (carried), unauthenticated-socket deadline 5 s (carried), join-ticket TTL (new), clock-skew tolerance (new) — each with its unit, its source measurement, and whether it is carried or new.
  - The `jwks-max-age` derivation against the wave-1 kid-cache semantics (the `jwks_max_age_secs` govern, the fail-closed unknown-kid rule) — the bound is re-derived against that mechanism, not inherited from a vacuous reading.
  - Recording the numbers where the consumers (TKT-207t/207u and signal `validate_ticket`, TKT-207c lineage) can read them: this ticket's record + the `## G-SIGNAL-AUTH-PROVENANCE` bounds table it owns (TKT-207a's table, amended by reference — never rewritten history).
- Out of scope / non-goals:
  - Any code change: no constants landed, no cache wired, no RPC stamped — this ticket produces the record; the three consumers apply the numbers.
  - Re-litigating the carried 60 s/5 s values (consumed, not re-set), wave-2 bounds (the public-key cache's rotation bound rides wave 2), and the prod-profile marker (Deferred row 16).
- Boundary statements:
  - `jwks_max_age_secs` code constant — TKT-207v owns the VALUE recorded; TKT-207u owns applying the value in the seeding composition. A value with no consumer is a paper posture; a consumer with no value invents one — the boundary is the record.
  - Join-ticket TTL/skew — TKT-207v owns the two numbers; TKT-207t owns stamping `exp`/`iat` from them, and signal's `validate_ticket` owns enforcing them.
  - TKT-207a's recorded bounds — consumed as the baseline, never edited here; corrections land as a new dated row in this ticket.
  - Backend-auth's role is consulted, NOT a verdict giver (Deferred row 5): this ticket records backend-auth's derivation; it does not make backend-auth the acceptor of any consumer's close.

## Implementation details

- Record shape (pinned): a bounds table — Bound | Value | Unit | Status (carried / re-derived / new) | Source measurement | Consumer — with exactly the five rows: `jwks-max-age`, revocation-propagation, unauthenticated-socket deadline, join-ticket TTL, clock-skew tolerance.
- The `jwks-max-age` row states its mechanism: wave 1's kid-cache (`auth.rs:101`) governed by `jwks_max_age_secs` (field `auth.rs:95`; config defaults `apps/signal/src/rtc/signaling/mod.rs:132-134`: `jwks_max_age_secs` 3600, `revocation_propagation_secs` 60, `unauth_socket_deadline_secs` 5; `jti_cache_ttl_secs` 660 at `mod.rs:140`), fail-closed unknown-kid (`:391` `unwrap_or(true)`, comment at `auth.rs:177-178`) — the bound is on stale-kid refusal latency, not on a fetch cycle (no production JWKS fetch exists in wave 1; the dev issuer re-stamps the seeded kid every `jwks_max_age_secs/2` at `apps/signal/src/initializers/initialize_socketio.rs:117-122`, dev-gated by `CSPRNG_DEV_ISSUER=1` only, and the re-derivation names that cadence).
- TTL/skew rows name their freshness basis: TTL is the join ticket's `exp − iat` lifetime (the reconnect window ADR-022:145's "fetch a fresh ticket" form bounds); skew is the signer/verifier clock tolerance `validate_ticket` applies AFTER expiry — expiry is checked first (`auth.rs:202-204`, `now > claims.exp`) and skew second (`auth.rs:208-211`, `skew_allowance=60`, `claims.iat > now + skew`).
- No value is set without a one-line derivation (compression budget, staleness window, reconnect cadence) — a bare number is not a bound.

## G-SIGNAL-AUTH-PROVENANCE bounds record

| Bound | Value | Unit | Status | Source measurement | Consumer |
| --- | --- | --- | --- | --- | --- |
| jwks-max-age | 3600 | s | re-derived | `apps/signal/src/rtc/signaling/mod.rs:132` default `jwks_max_age_secs: 3600`; mechanism `auth.rs:95` field + `auth.rs:101` `jwks_cache` governed by it, fail-closed unknown-kid `auth.rs:391` `unwrap_or(true)` (comment `auth.rs:177-178`); no production JWKS fetch in wave 1 — dev issuer re-stamps seeded kid every `jwks_max_age_secs/2` at `initialize_socketio.rs:117-122` (`CSPRNG_DEV_ISSUER=1` only) | signal `validate_ticket` / `is_kid_stale` (TKT-207c lineage); TKT-207u seeds the kid-cache |
| revocation-propagation | 60 | s | carried | `apps/signal/src/rtc/signaling/mod.rs:133` default `revocation_propagation_secs: 60`; enforced in `auth.rs` `is_peer_revoked` against `revocation_propagation_secs`; carried unchanged from TKT-207a AUTH-BOUND row | signal deny-list check in `validate_ticket` (TKT-207c lineage) |
| unauthenticated-socket deadline | 5 | s | carried | `apps/signal/src/rtc/signaling/mod.rs:134` default `unauth_socket_deadline_secs: 5`; carried unchanged from TKT-207a AUTH-BOUND row (5 s fail-fast precedent) | signal unauthenticated-socket close path (TKT-207c lineage) |
| join-ticket TTL | 600 | s | new | `exp − iat` lifetime; 600 s bounds the ADR-022:145 reconnect window — reconnects fetch a fresh ticket via the `auth` callback and rolling re-issue over the live socket happens before expiry, so the TTL covers connect + negotiation, not session length; reconciled: `jti_cache_ttl_secs` 660 at `mod.rs:140` = 600 + 60 skew budget exactly; dev-mint `exp=now+3600` at `auth.rs:535` is a dev test vector, NOT the prod TTL; 600 > 60 skew (TTL>skew usability constraint) | TKT-207t stamps `exp`/`iat`; signal `validate_ticket` enforces expiry (TKT-207c lineage) |
| clock-skew tolerance | 60 | s | new | `auth.rs:208` `skew_allowance=60`, enforced at `auth.rs:208-211` (`claims.iat > now + skew`) AFTER expiry at `auth.rs:202-204` (`now > claims.exp`) — expiry-then-skew ordering; matches the existing 60 in code rather than inventing a fresh number | signal `validate_ticket` (TKT-207c lineage); TKT-207t `iat` stamping |

Notes: expiry is checked first and skew second (`auth.rs:202-204` before `auth.rs:208-211`), so signal does not stack them; a TTL shorter than the skew window would be unusable, and 600 s is 10× the 60 s skew. The `jwks-max-age` bound is on stale-kid refusal latency (`is_kid_stale` treats an unknown kid as stale and refuses until refresh), not on a production fetch cycle — no production JWKS fetch exists in wave 1, and the dev re-stamp named above is dev-gated (`CSPRNG_DEV_ISSUER=1` only).

## Reproduction

**Steps to reproduce**

1. `rg -n '^\| `(jwks-max-age|revocation-propagation|unauthenticated-socket|join-ticket TTL|clock-skew)`' docs/tickets/TKT-207v-auth-provenance-bounds.md` → exit 1 (no bounds-table rows exist yet; the unscoped prose probe `rg -n 'TTL|skew'` instead exits 0 on prose mentions, so it cannot carry the exit-1 premise).
2. The consumers' freshness numbers today: `rg -n 'exp|ttl' apps/signal/src/rtc/signaling/auth.rs` shows evaluator code but no recorded bound it derives from.

**Expected:** after this ticket, the five-number record exists with derivations; the same probe finds the TTL and skew rows.

**Actual:** the production gate `G-SIGNAL-AUTH-PROVENANCE` cannot be evaluated for the wave-1 plane — TTL and skew are unrecorded AS join-ticket bounds (the underlying numbers already exist in code: `skew_allowance=60` at `auth.rs:208`, `jti_cache_ttl_secs` 660 at `apps/signal/src/rtc/signaling/mod.rs:140`, dev-mint `exp=now+3600` at `auth.rs:535`, `jwks_max_age_secs` 3600 at `mod.rs:132`; the derivation must reconcile with these existing numbers rather than invent fresh ones), and `jwks-max-age` still reads as vacuous from the paper posture.

**Reproduces on:** HEAD at cut (2026-11-04).

**The build** — the bounds record described above, with `Refs: TKT-207v` on the landing commit.

## Plan

1. Re-derive `jwks-max-age` against the wave-1 kid-cache mechanism (above); confirm the 60 s and 5 s carried values against the TKT-207a record.
2. Derive the join-ticket TTL and clock-skew tolerance with one-line derivations each, reconciling with the existing numbers (`skew_allowance=60`, `jti_cache_ttl_secs` 660, dev-mint `exp=now+3600`, `jwks_max_age_secs` 3600) rather than inventing fresh ones.
3. Write the five-row bounds table (shape pinned above) into this ticket; cite it from TKT-207t's handoff line (a line, not an AC of this ticket).
4. QA gate (owner: testing + QA agents + team lead): the ticket is doc-only — QA runs the mechanical probes in the ACs; the static gate is the doc-integrity gate (`node scripts/gate-doc-integrity.mjs`), and the team-lead code review applies to any constant or code this ticket touches (none planned — if constants land, the full seven-criteria review with `A` floor applies and the grade is recorded in `## Audit`).
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-04 | **Cut as TKT-207v under TKT-207: ADR-022b Deferred row 5 (`G-SIGNAL-AUTH-PROVENANCE` re-derivation).** | Production signaling-auth admission (ADR-022:151) is gated on these bounds, and two of the five inputs exist nowhere; backend-auth owns the derivation per D3. Lettered child per the family convention. | Fold into TKT-207t (rejected: the RPC's lane cannot set its own freshness bounds — the bounds are the pre-production admission gate's inputs, owned by backend-auth, not by the build they gate) / number it 311 (rejected: the family's children are lettered) |
| 2026-11-04 | **Type `docs` — no code lands here — and Priority P3 at cut.** | The deliverable is the record; consumers apply the numbers (README P3: enabling work on an accepted decision). Folding constant-landing into this ticket would blur the value/application boundary the Scope pins. | Type `research` (rejected: the record is a decision artefact other tickets cite, not an open question) |
| 2026-11-04 | **Pass-1 fix F1: AC1-AC3 rewritten to anchor mechanically to the five-row bounds table.** | Old bars were vacuous (any prose mention passed, AC2's second half was an eyeball check). New bars require the exact header, exactly five data rows under it, and per-row Status and Source-measurement on the row's own line. RED at draft (no table yet), GREEN only with the table; scratch-table check demonstrated both, table not landed. | Keep old rg bars (rejected: vacuous greens cannot fail) |
| 2026-11-04 | **Pass-1 fix F2: Reproduction and Verification probes re-scoped to table rows; baseline corrected.** | `rg -n 'TTL\|skew'` executed exit 0 (prose matches), not the claimed exit 1, so the exit-1 premise was false. The scoped probe anchored to bound-row lines executes exit 1 at draft, which is true. | Keep prose probe (rejected: false baseline) |
| 2026-11-04 | **Pass-1 fix F3: AC4 re-scoped to this ticket's own Refs-footer census, docs-only.** | `git diff --stat HEAD -- apps/ proto/` prints foreign files in the shared dirty tree and goes vacuous after landing. The census over `Refs: TKT-207v` commits against the Files-touched set is owned by this ticket and cannot be polluted by other lanes. | Keep tree diff (rejected: foreign-lane pollution, vacuous after landing) |
| 2026-11-04 | **Pass-1 fix F4: citation `:320` corrected to `:391`; config citations added.** | Verified against HEAD: `unwrap_or(true)` is `auth.rs:391` (`is_kid_stale`, comment at `auth.rs:177-178`); `jwks_max_age_secs` field is `auth.rs:95`; defaults are `mod.rs:132-134` (3600/60/5) and `mod.rs:140` (660). `auth.rs:101` (`jwks_cache`) was already correct and is kept. | Keep `:320` (rejected: false citation) |
| 2026-11-04 | **Pass-1 fix F5: skew/TTL order corrected to expiry-then-skew.** | `validate_ticket` checks expiry FIRST (`auth.rs:202-204`, `now > claims.exp`) and skew SECOND (`auth.rs:208-211`, `skew_allowance=60`, `claims.iat > now + skew`). Impl details and Risks now state that order. | Keep skew-first (rejected: backwards vs the tree) |
| 2026-11-04 | **Pass-1 fix F6: no-fetch claim qualified for the dev re-stamp.** | The dev issuer re-stamps the seeded kid every `jwks_max_age_secs/2` (`initialize_socketio.rs:117-122`, dev-gated). Claim now reads: no production JWKS fetch in wave 1; the dev re-stamp exists on that cadence and the re-derivation names it. | Keep absolute no-fetch (rejected: overstated vs the dev path) |
| 2026-11-04 | **Pass-1 fix F7: TKT-207w dropped as verification consumer.** | TKT-207w is tenant-room-room-map-key, not verification. The real verification consumer is signal `validate_ticket` (TKT-207c lineage), now named in Goal, Scope, and Risks. The TKT-207t handoff line stays in Plan, not an AC. | Keep 207w (rejected: misnamed consumer) |
| 2026-11-04 | **Pass-1 fix F8: exist-nowhere claim corrected; derivation must reconcile with existing numbers.** | `skew_allowance=60` (`auth.rs:208`), `jti_cache_ttl_secs` 660 (`mod.rs:140`), dev-mint `exp=now+3600` (`auth.rs:535`), and `jwks_max_age_secs` 3600 (`mod.rs:132`) already exist. Correct claim: TTL/skew are unrecorded AS join-ticket bounds; the derivation reconciles with these numbers instead of inventing fresh ones. | Keep exist-nowhere (rejected: false vs the tree) |
| 2026-11-04 | **Pass-1 dual-HOLD verdict recorded: technical C+ (impl-details grade below the B- floor) and lifecycle HOLD.** | AC bars were vacuous and several code claims disagreed with the tree (F1-F8); a draft whose bars cannot run mechanically fails pre-flight. Per promotion-review section 7 the verdict, blockers, and grade are recorded here in the repo. Status stays draft; promotion rides the fix commit per section 6 only once re-review accepts. | Promote now (rejected: below B- floor) |
| 2026-11-04 | **Promotion-loop pass count: pass 1 of max 10. Migration policy not engaged.** | This pass is the first fix/re-review pass. The ticket is docs-only and touches no schema, model, or migration path, so `docs/architecture/migration-policy.md` binds nothing here (confirmed). | — |
| 2026-11-04 | **Pass-2 dual-ACCEPT verdict recorded: technical ACCEPT grade A−, lifecycle ACCEPT (pass 2 of max 10).** | Promotion pre-flight re-review accepted the pass-1 fixes F1–F8; Status draft→open rides this implementation landing commit per promotion-review section 6, with README + parent mirror cells in the same commit. | — |
| 2026-11-04 | **`jwks-max-age` re-derived as 3600 s against wave-1 kid-cache.** | `mod.rs:132` defaults `jwks_max_age_secs` to 3600; the cache at `auth.rs:101` is governed by the field at `auth.rs:95`, and `is_kid_stale` is fail-closed on unknown kid (`auth.rs:391` `unwrap_or(true)`, comment `auth.rs:177-178`), so the bound limits stale-kid refusal latency. No production JWKS fetch exists in wave 1; the dev issuer re-stamps the seeded kid every `jwks_max_age_secs/2` (`initialize_socketio.rs:117-122`, `CSPRNG_DEV_ISSUER=1` only) — named, not claimed absent. | Carry the TKT-207a 3600 s as-is without re-derivation (rejected: ADR-022b D3 requires re-derivation against the wave-1 kid-cache, not inheritance from a vacuous reading) / claim no fetch exists at all (rejected: false vs the dev re-stamp) |
| 2026-11-04 | **Revocation-propagation 60 s and unauthenticated-socket deadline 5 s carried unchanged.** | Both match the TKT-207a AUTH-BOUND rows and the live defaults `mod.rs:133` (60) / `mod.rs:134` (5); consumed, not re-set, per ADR-022b D3. | Re-set either value (rejected: D3 pins them as carried) |
| 2026-11-04 | **Join-ticket TTL derived as 600 s (new).** | TTL is `exp − iat`; 600 s bounds the ADR-022:145 reconnect window — reconnects fetch a fresh ticket via the `auth` callback and rolling re-issue over the live socket happens before expiry, so the TTL covers connect + negotiation, not session length. Reconciliation: `jti_cache_ttl_secs` 660 at `mod.rs:140` = 600 + 60 skew budget exactly, and 600 > 60 skew satisfies the TTL>skew usability constraint. Dev-mint `exp=now+3600` at `auth.rs:535` is a dev test vector, NOT the prod TTL (3600 s would leave a leaked ticket valid for an hour and is 6× the derived bound). | 3600 s from the dev mint (rejected: dev test vector, not a prod bound) / a TTL ≤ skew (rejected: unusable — expiry-then-skew ordering at `auth.rs:202-204` before `:208-211` would leave no usable window) |
| 2026-11-04 | **Clock-skew tolerance derived as 60 s (new), reconciled with existing code.** | `auth.rs:208` already sets `skew_allowance=60`, enforced at `auth.rs:208-211` after expiry at `auth.rs:202-204`; the record adopts the existing number rather than inventing a fresh one. | Invent a new skew value (rejected: would contradict the shipped `validate_ticket` behaviour the record must describe) |
| 2026-11-04 | **Implementation slice landed by backend-auth lane (docs-only).** | Five-row pinned bounds table written with per-row Status and Source measurement; AC1–AC4 ticked only on executed evidence (AC probes + doc-integrity and ticket-uniqueness gates, exit codes in `## Verification`); Status draft→open + README/parent mirrors in the same commit(s) with `Refs: TKT-207v`; no code/constants landed (AC4), no session-log edit, no push, not closed (close-out is backend-lead's after QA). Migration policy not engaged (docs-only, AC4 proves it). | — |
| 2026-11-04 | **Close: Status open→done on a real QA-stage code-review grade A of the ticket record as the delivered artifact (TKT-297a precedent).** | Plan step 4 makes the team-lead review conditional on constants/code this ticket touches (none planned); the L8 gate then blocked close for want of a -lead grade row with no docs exemption. Supervisor ruling 2026-11-04 resolves it: for a docs deliverable the artifact under review is the ticket record itself (the pinned five-row bounds table plus this decision log and the rewritten AC bars), so grading that record against the seven criteria IS the step-4 review, not a fabrication of a code review. TKT-297a took grade A+ on a docs/process deliverable on the same basis. All seven criteria met at A or better on executed evidence (Audit row below); all ACs ticked; README + parent mirrors flip in the same commit. | Withhold close for a code review of code that does not exist (rejected: no code, constants, or cache was ever in scope, so such a review could never be performed) / grade the record below A (rejected: every criterion verified at A or better, see Audit) |
| 2026-11-05 | **SHA backfill (PM sweep): `## Files touched` `this commit` rows superseded by dated rows above with real SHA(s).** | Docs-only ticket: cut `84e6a23f32bb17b9b15d502b2ed95f3d6cd47587`; implementation `7383fdc41858eac66016b2b51c336b2d778a9359` (already named on the impl row); landing-note `07cbb0877843ad790ed4718abb8448554dbcdb38`; close `a125b9b04536f9698fd388068212a53b5e9ef2a5` (verified `git log --follow` + `git show --stat`). Existing rows left standing per append-only. | Rewrite in place (rejected: append-only) |
| 2026-11-05 | **Consolidate Files touched SHA cells: appended duplicate rows folded into the cut-time rows inline.** | The SHA backfill appended three duplicate rows re-listing the ticket, README, and parent files instead of editing the SHA column inline, leaving the cut-time `this commit` placeholders in place; consolidating preserves every SHA (ticket row carries `84e6a23f, 7383fdc4, 07cbb087, a125b9b0`; README and parent rows carry `84e6a23f, 7383fdc4, a125b9b0`; the implementation-slice row carries `7383fdc4`, each verified by `git log --follow` + `git show --stat`) while restoring one row per originally listed entry, and the cut/append-only rule does not bind the Files-touched ledger — TKT-207y precedent `4c7ef3c0`. | Keep the appended duplicates and placeholders (rejected: duplicate rows plus unnamed placeholders are unauditable and the ledger should carry one row per file) / delete SHA values in consolidation (rejected: no SHA is lost — every value from the appended rows is preserved inline) |

## Acceptance criteria

- [x] **AC1** — The bounds table exists with exactly all five bound rows. Pass bar: `python3 -c "from itertools import takewhile; ls=open('docs/tickets/TKT-207v-auth-provenance-bounds.md').read().splitlines(); h=[i for i,l in enumerate(ls) if l=='| Bound | Value | Unit | Status | Source measurement | Consumer |']; assert len(h)==1, h; rows=list(takewhile(lambda l: l.startswith('|'), ls[h[0]+2:])); assert len(rows)==5, rows; print('5 bound rows')"` → exit 0 printing `5 bound rows`.
- [x] **AC2** — Each bound row carries its Status on that row's line (jwks-max-age re-derived; revocation-propagation carried; unauthenticated-socket carried; join-ticket TTL new; clock-skew new). Pass bar: `python3 -c "from itertools import takewhile; ls=open('docs/tickets/TKT-207v-auth-provenance-bounds.md').read().splitlines(); h=[i for i,l in enumerate(ls) if l=='| Bound | Value | Unit | Status | Source measurement | Consumer |']; assert len(h)==1, h; rows=list(takewhile(lambda l: l.startswith('|'), ls[h[0]+2:])); exp={'jwks-max-age':'re-derived','revocation-propagation':'carried','unauthenticated-socket':'carried','join-ticket TTL':'new','clock-skew':'new'}; assert all(any(n in r and s in r for r in rows) for n,s in exp.items()), 'status mismatch'; print('statuses ok')"` → exit 0 printing `statuses ok`.
- [x] **AC3** — Each bound row carries a non-empty Source measurement on that row's line (cell 5 of the six-column row). Pass bar: `python3 -c "from itertools import takewhile; ls=open('docs/tickets/TKT-207v-auth-provenance-bounds.md').read().splitlines(); h=[i for i,l in enumerate(ls) if l=='| Bound | Value | Unit | Status | Source measurement | Consumer |']; assert len(h)==1, h; rows=list(takewhile(lambda l: l.startswith('|'), ls[h[0]+2:])); assert len(rows)==5 and all(len(r.split('|'))>=7 and r.split('|')[5].strip() for r in rows), rows; print('source measurements ok')"` → exit 0 printing `source measurements ok`.
- [x] **AC4** — Docs-only landing for this ticket: every commit carrying `Refs: TKT-207v` touches only the Files-touched set (ticket, README index, parent subticket-map). Pass bar: `test "$(git log --name-only --format='' --grep='Refs: TKT-207v' | grep -v '^$' | sort -u | tr '\n' ' ')" = "docs/tickets/README.md docs/tickets/TKT-207-live-session-connect.md docs/tickets/TKT-207v-auth-provenance-bounds.md "` → exit 0.

## AC waivers

## Verification

Cut-time baseline (2026-11-04), run by the cutter:

```
rg -n 'TTL|skew' docs/tickets/TKT-207v-auth-provenance-bounds.md → exit 0 (prose mentions present; the cut-time claim of exit 1 was false — see pass-1 row F2 below)
rg -n '^\| `(jwks-max-age|revocation-propagation|unauthenticated-socket|join-ticket TTL|clock-skew)`' docs/tickets/TKT-207v-auth-provenance-bounds.md → exit 1 (no bounds-table rows yet, as expected at draft)
```

Pass-1 fix run (2026-11-04), rewritten AC bars as written at draft:

```
AC1 → exit 1 (no header/table yet — RED, sound at draft)
AC2 → exit 1 (no table rows — RED, sound at draft)
AC3 → exit 1 (no table rows — RED, sound at draft)
AC4 → exit 0 (Refs: TKT-207v census = README.md + parent + this ticket only)
Scratch-table check (table inserted in a scratch copy, not landed): AC1 exit 0, AC2 exit 0, AC3 exit 0 — GREEN only with the table
```

Implementation slice (2026-11-04), run by backend-auth (implementer lane):

```
AC1 -> exit 0 printing '5 bound rows'
AC2 -> exit 0 printing 'statuses ok'
AC3 -> exit 0 printing 'source measurements ok'
AC4 -> exit 0 (post-commit census = README + parent + this ticket only; landing commit 7383fdc41858eac66016b2b51c336b2d778a9359)
node scripts/gate-doc-integrity.mjs -> exit 0 (REGRESSION=0; the single transient L2 finding during the slice — README status still draft vs ticket open — cleared once the README/parent mirrors landed in the same change)
node scripts/gate-ticket-uniqueness.mjs -> exit 0 (466 ticket files, 300 unique numeric IDs, 0 duplicates)
```


## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | supervisor (author/cutter) | Cut: ticket filed, no code landed | Status `draft`; QA gates pending (`pending` roster) |
| 2026-11-04 | backend-auth (implementer lane) | AC1–AC3 probes + doc-integrity gate + ticket-uniqueness gate, run by the implementer lane (this slice) | AC1 exit 0 (`5 bound rows`), AC2 exit 0 (`statuses ok`), AC3 exit 0 (`source measurements ok`); `gate-doc-integrity.mjs` exit 0 (REGRESSION=0), `gate-ticket-uniqueness.mjs` exit 0. For a docs ticket the testing/QA gates are these AC probes + the doc-integrity gate (backend-qa + devops-qa roles); this row records the implementer lane's own run only — no QA-agent run is fabricated; backend-qa/devops-qa verification and backend-lead close-out remain pending. AC4 census verified post-commit (see Verification) |
| 2026-11-04 | backend-lead | Code review (QA stage) — grade A | Preconditions held: nothing uncommitted on the three ticket paths (`git status --short` on ticket/README/parent empty; the held supervisor session section is not staged), landing commits carry `Refs: TKT-207v` (AC4 census = exactly README + parent + ticket), toolchain for a docs slice (AC probes + doc-integrity gate) run clean. Per-criterion findings, artifact = the ticket record itself: A Quality — pinned shape held (exact header, exactly five rows, AC1 exit 0 `5 bound rows`), every citation re-verified true against the tree this run (`auth.rs:95` field, `:101` `jwks_cache`, `:391` `unwrap_or(true)`, `:202-204` expiry then `:208-211` skew, `:535` dev `exp=now+3600`; `mod.rs:132-134` 3600/60/5 and `:140` 660; dev re-stamp `initialize_socketio.rs:117-122` dev-gated `CSPRNG_DEV_ISSUER=1`); B Pragmatic — docs-only, smallest change meeting the Goal, no code/constants/cache landed (AC4), no drive-by edits; C Secure — record states the fail-closed unknown-kid rule and expiry-then-skew ordering and correctly demotes the 3600 s dev mint to a test vector, no secrets or credentials anywhere; D Production-grade — for a docs record this is deployability as committed: the record is readable by its consumers (TKT-207t/207u and signal `validate_ticket`) with no code to run, no modes to exercise, and no infra to deploy, which is the explicit reasoning this criterion requires for a deliberately non-code deliverable; E Testability — AC1–AC4 are mechanical with RED demonstrated at draft (exit 1 pre-table, exit 0 post-table, re-run this close independently below); F Goal & Scope — all five bounds delivered with Value/Unit/Status/Source/Consumer on-row (AC2 `statuses ok`, AC3 `source measurements ok`), carried 60 s/5 s consumed not re-set, boundaries honoured, no stub; G Hygiene — doc-integrity gate exit 0 REGRESSION=0 (devops-qa row below), no deprecated API or compiler/lint surface because no code was touched. Overall grade A (the A+ bar needs exceptional polish beyond a correct, verified record; no criterion fell below A). |
| 2026-11-04 | backend-testing | Independent AC probe re-run (close lane) | AC1 exit 0 printing `5 bound rows`; AC2 exit 0 printing `statuses ok`; AC3 exit 0 printing `source measurements ok`; AC4 exit 0 (Refs: TKT-207v census = README + parent + ticket only, re-run verbatim from the AC bars) |
| 2026-11-04 | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | exit 0; REGRESSION=0 (HISTORICAL-DISCLOSED reported, never rewritten); L8 satisfied by the backend-lead grade row above |

## Files touched (TKT-207v)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207v-auth-provenance-bounds.md | cut (this file) | 84e6a23f32bb17b9b15d502b2ed95f3d6cd47587, 7383fdc41858eac66016b2b51c336b2d778a9359, 07cbb0877843ad790ed4718abb8448554dbcdb38, a125b9b04536f9698fd388068212a53b5e9ef2a5 |
| docs/tickets/README.md | index rows (PM-owned; mirrored in the same pass) | 84e6a23f32bb17b9b15d502b2ed95f3d6cd47587, 7383fdc41858eac66016b2b51c336b2d778a9359, a125b9b04536f9698fd388068212a53b5e9ef2a5 |
| docs/tickets/TKT-207-live-session-connect.md | parent subticket-map rows | 84e6a23f32bb17b9b15d502b2ed95f3d6cd47587, 7383fdc41858eac66016b2b51c336b2d778a9359, a125b9b04536f9698fd388068212a53b5e9ef2a5 |
| docs/tickets/TKT-207v-auth-provenance-bounds.md + docs/tickets/README.md + docs/tickets/TKT-207-live-session-connect.md | implementation slice: five-row bounds table, decision-log rows, AC1–AC4 ticks on executed evidence, Verification + Audit rows, Status draft→open + index mirrors | 7383fdc41858eac66016b2b51c336b2d778a9359 |

## Risks / open questions

- **A paper posture until consumers apply it.** The gate that matters is consumers reading the record — TKT-207t's handoff line is where this becomes load-bearing, never an AC here (AC STANDARD rule 3).
- **Skew interacts with TTL enforcement at signal.** A TTL shorter than the skew window is unusable; the record should note the ordering (expiry first, then skew — `auth.rs:202-204` before `auth.rs:208-211`) so signal `validate_ticket` (TKT-207c lineage) does not stack them.
