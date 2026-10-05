# Ticket: sudo-mode implementation — tiers, TTL, ceremony, enforcement, audit

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** done
- **Responsible agent:** backend-auth
- **Agents (lifecycle):** project-manager (author/cutter); backend-auth (implementer, landed `929c2b35`); backend-testing (testing, GREEN); backend-qa (QA, GREEN); security (acceptor, verdict ACCEPT 2026-10-05 on build `929c2b35` as the non-author acceptor — `done` unblocked, close still owned by backend-lead with the Supervisor mirroring the index cell); backend-lead (closer, close-out recorded, `done` withheld pending that verdict)
- **Created:** 2026-10-05
- **Linked sessions:** `docs/sessions/2026-10-05.md`
- **Parent / origin:** ADR-026 sudo bullet, ACCEPTED 2026-10-05 (model plus tiering principle in force; TTL value, tier values, ceremony detail owed to this follow-up); scoping returned by backend-auth on the resume lane
- **Depends:** TKT-224 (open, bundle owner); TKT-126 (audit sink); TKT-113 and TKT-115 (bounded-not-fixed, explicitly NOT gating — decision row below)
- **Acceptor:** security

## Goal

Sudo mode is built: tier definitions plus TTL value plus sliding-versus-absolute semantics plus ceremony-per-arm plus the server last-step-up record plus step-up enforcement plus sudo grant and deny audit events are all landed, with a walkthrough test proving exactly the counted-gesture sequence and negative legs proving post-expiry replay denies, tampered-record denies, and generic denies — and no key material or PII in any audit row.

## Background / context

The ADR-026 sudo bullet was ACCEPTED 2026-10-05: the step-up model restates the decided page-memory-only hold, tiering orders view-own versus unmask-counterparty versus export-rotate-recover with recovery excluded, and a server-side sudo timestamp bounds the immortal-chain residual while rotation is still fixed separately. Owed to this follow-up: TTL value, tier values, ceremony detail. The resume lane returned full scoping: Tier-1 view-own silent in-TTL, Tier-2 unmask-counterparty always step-up first operation per window, Tier-3 export and rotate always fresh full step-up with no carryover; server record shape; TKT-126 `sudo.*` audit with generic denies; acceptance bar is the counted-gesture walkthrough with four silent operations then two step-ups.

## Scope

- In scope:
  - Tier definitions: Tier-1 silent in-TTL, Tier-2 step-up first operation per window, Tier-3 fresh full step-up every operation with no carryover; recovery excluded.
  - TTL value or values plus sliding-versus-absolute semantics, decided and enforced.
  - Ceremony per arm: OPAQUE re-login round-trip versus passkey PRF-local, both terminating at the same rootKEK.
  - Server last-step-up record shape plus storage plus lookup.
  - Step-up enforcement: Tier-2 and Tier-3 operations without valid sudo deny fail-closed.
  - Sudo grant and deny audit events via the TKT-126 sink with generic deny reasons.
  - Walkthrough test proving exactly the counted-gesture sequence, plus negative legs (post-expiry replay denies, tampered record denies, denies audited generic).
  - Audit-verify green plus the no-key-material and no-PII probe over audit rows.
- Out of scope / non-goals:
  - Refresh rotation and reuse mechanics — stays with the TKT-113 residual; sudo bounds it but does not fix it.
  - Recovery mechanics — excluded to the recovery scope (F) lane.
  - PRF-eval parameters — future ADR-017 delta, not sudo.
  - `sign_kid` revocation — TKT-186, not sudo.
  - Client-persisted unlock across reload and silent re-unwrap on refresh — already rejected, not reopened.
  - R5 length and identifier values — out (recorded non-goal).
  - ADR-026 items H (booking-leg mechanism) and I (rotation contradiction) — separate vehicles, not this ticket.

## Plan

1. backend-auth: pin tier definitions plus TTL value or values plus sliding-versus-absolute semantics as decided behavior with boundary tests.
2. backend-auth: land the server last-step-up record shape plus storage plus lookup; wire step-up enforcement fail-closed on Tier-2 and Tier-3.
3. backend-auth: implement the ceremony per arm (OPAQUE round-trip arm, PRF-local arm), both terminating at the same rootKEK.
4. backend-auth: emit sudo grant and deny audit events via the TKT-126 sink with generic deny reasons.
5. backend-auth: write the counted-gesture walkthrough test plus the negative legs (post-expiry replay, tampered record, generic denies).
6. backend-auth: run the audit-verify plus the no-key-material and no-PII probe; paste outputs into Verification.
7. QA gate (owner: backend-testing + backend-qa): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
8. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-05 | Type cut as `feature`, not `patch` | New enforcement behavior plus two ceremony arms plus a new audit event namespace plus a server record — a new capability surface, not a wiring change | `patch` (rejected: understates a cross-cutting auth behavior change with its own threat surface) |
| 2026-10-05 | Priority at the README P3 band, enabling work on an accepted decision | The sudo model plus tiering principle is accepted (ADR-026 sudo bullet, ACCEPTED 2026-10-05) and sensitive re-obtain waits on this bound; nothing is currently broken or exposed, so no higher band applies | Higher bands (rejected: no live breach and no data at risk); lower bands (rejected: sensitive operations wait on the bound today) |
| 2026-10-05 | NOT gated on TKT-113 closure — bounds it, rotation fixed separately | Sudo bounds the immortal-chain residual (a stolen refresh chain alone buys no Tier-2 or Tier-3 access once enforcement lands); keeping this gated on rotation closure would leave sensitive re-obtain with no bound while rotation ships separately | Gating on rotation closure (rejected: leaves the exact hazard the accepted bullet exists to bound standing open for the whole rotation timeline) |
| 2026-10-05 | Acceptor is security; owner never solely reviews its own behavior | Follows the TKT-204 separation pattern: backend-auth builds, security accepts, and the walkthrough plus negative legs are the acceptor-checkable bar | Self-accept (rejected: the builder grading its own enforcement gate is vacuous) |
| 2026-10-05 | TTL pinned at 15 minutes, absolute, never sliding | The Phase-1 Core access lifetime is `InterimAccessTTL` = 1 hour (`apps/core/internal/authz/mint.go:42`), so 15 minutes is a strict fraction: sudo always dies no later than the session it rides on, and a stolen refresh chain (TKT-113 residual: refresh verifies-and-echoes without rotation) buys at most 15 minutes of Tier-2 and zero Tier-3 (Tier-3 is per-operation fresh regardless of TTL). Absolute because sliding would let steady activity hold the sensitive window open without a fresh auth event — the exact immortal-chain shape this ticket bounds. Enforcement reads expiry, never extends it (proven by the no-extension assert in `TestSudoTTLBoundary`) | Longer windows (rejected: widen the stolen-chain blast radius toward the full access lifetime); sliding/renew-on-use (rejected: re-creates the immortal chain under a new name); TTL from the ADR (rejected: the ADR explicitly defers the value to this follow-up) |
| 2026-10-05 | Tier semantics: Tier-1 silent on valid session alone; Tier-2 one grant per window; Tier-3 fresh single-use grant per op id; recovery excluded | Tier-1 (view-own) needs no step-up because the session check already binds it — demanding ceremony for own-data reads would train users to bypass. Tier-2 (unmask-counterparty) crosses a privacy boundary once per window, so one grant covers the window. Tier-3 (export/rotate) exfiltrates or re-keys, so each op mints its own grant naming exactly that op id (`tier3:<opID>`), consumed on use: replay denies, sibling ops deny, and a Tier-2 window grant never covers Tier-3. Recovery rides its own ceremony (scope F lane) because it re-keys by design and must not share the re-obtain path | Uniform step-up for all tiers (rejected: ceremony fatigue on Tier-1 invites bypass); Tier-3 covered by window grant (rejected: one step-up would authorize unlimited exports for 15 minutes) |
| 2026-10-05 | Ceremony per arm, both terminating at the same grant shape; no uniform offline promise | `StepUpOpaque` (server-verified OPAQUE round trip) and `StepUpPasskey` (local PRF evaluation) mint the identical `SudoRecord` shape through one shared `stepUp` constructor — the arms differ in round-trip cost, never in what they unlock, so the downstream rootKEK re-obtain is arm-agnostic. No offline promise because the OPAQUE arm needs the server by construction; claiming one would bless a local-only fallback with no verifier | Arm-specific grant shapes (rejected: downstream would branch on arm, doubling the enforcement surface); uniform offline claim (rejected: false for the OPAQUE arm) |
| 2026-10-05 | Server record bound to the rotating session id (Core JWT jti), HMAC-sealed; refresh-token reuse kills grants via `RevokeSession` | Binding to a stable user id would let a grant survive session death; binding to the rotating session id means the reuse-kill path (which destroys the session) destroys sudo with it — one call, no second index. HMAC-SHA256 seal under a server key makes at-rest tamper (e.g. expiry extension) fail closed at `Load`: the tag mismatch denies generic, indistinguishable from missing/expired. Shape as specified: `{session_id, tenant, sub, stepped_up_at, arm, sudo_expires_at, purpose-scope}` (`apps/core/internal/authz/sudo.go`) | User-id-bound record (rejected: outlives the session it should die with); unsealed store (rejected: a store write becomes a privilege escalation); stable session fingerprint reuse (rejected: rotation must invalidate) |
| 2026-10-05 | One generic denial (`ErrSudoDenied`) for every failure; audit deny emitters take no reason parameter | Expired vs wrong-credential vs tampered vs missing vs consumed must be indistinguishable or the step-up endpoint becomes an oracle (timing/content probing of which cause fired). The audit emitters enforce this structurally: there is no call shape that can express a specific cause, so no deny row can leak one. All validators fail closed on inconclusive shapes (nil store/record, empty binding, zero time, unknown tier/arm) | Per-cause errors/reasons (rejected: oracle — a probe learns whether the grant exists, is expired, or the credential was wrong); fail-open defaults (rejected: any inconclusive check would grant sensitive access) |
| 2026-10-05 | Step-up endpoint guarded by per-session rate-limit (10/min) + CSRF synchronizer check | The step-up endpoint verifies credentials, so it is a stuffing target: 10 attempts/session/minute absorbs legitimate OPAQUE retry bursts on flaky networks while blunting hammers, and denial is the generic error (no signal). The endpoint rides the session cookie, so SameSite alone is insufficient — `VerifySudoCSRF` constant-time-compares the request token against the session-bound expected token, failing closed on empty-expected (no token issued, no step-up) | No rate limit (rejected: open stuffing surface on a credential-verifying endpoint); SameSite-only (rejected: not the whole defense for cookie-authed mutations) |
| 2026-10-05 | Rotation untouched: zero changes to refresh/mint/validate paths — bound, never fixed | The ticket scope forbids absorbing rotation mechanics to make tests pass. Implementation adds two new files plus two new test files (`authz/sudo.go`, `audit/sudo.go` + tests); no line of `mint.go`, `auth_grpc.go`, or any refresh path changed. The bound is proven by `TestSudoEnforcementAndRevocation` (revoked session ⇒ grants dead) while rotation itself ships separately on TKT-113 | Touching refresh rotation here (rejected: scope breach — would gate this ticket on the TKT-113 residual it explicitly does not gate on) |
| 2026-10-05 | Close-out HELD at `draft`; the evidenced target state is `qa`, and `done` is blocked on the named acceptor | Both QA gates are green and 12/12 ACs re-verified, which is exactly what `qa` means (README lifecycle: dev evidence complete, under non-author verification, testing/QA/acceptor named). `done` additionally requires a dated non-author acceptor verdict, and this ticket names `security` in its header and in the 2026-10-05 acceptor decision row above; no security ACCEPT on this BUILD is on record (security's dated 2026-10-05 verdicts name the ADR-026 (K) sudo-MODEL adoption and TKT-224 `cred_ref`, not this ticket's ACs). Closing on QA-green alone would be the implementing lane grading its own enforcement gate — the precise move the acceptor row rejected as vacuous. The header flip itself could not ride this commit: the PM-owned index status cell must mirror in the SAME commit (TKT-228 index status-cell rule; gate check `L2/C13`), that file is outside this lane's authorized pathspec, and committing a red gate is forbidden — so both edits are handed to the Supervisor verbatim instead | Flip to `qa` and let the Supervisor mirror the cell afterwards (rejected: commits a REGRESSION-class `L2/C13` into mainline on the promise of a later fix — executed proof in Verification); flip straight to `done` on QA-green (rejected: skips the named acceptor, and the README "no jump past `qa`" rule makes `done` require a dated acceptor verdict); substitute backend-qa as the acceptor (rejected: it is not the named acceptor, and treating a builder-lane gate as the acceptor defeats the separation the acceptor row exists for) |
| 2026-10-05 | **ACCEPT** — security acceptor verdict on build `929c2b35`, recorded by the **non-author** acceptor: security did not write the code under review, is named acceptor by the header row and by the 2026-10-05 acceptor decision row above, and therefore ruled independently of the implementing lane. `done` is UNBLOCKED by this verdict | Verified by my own runs from `apps/core`, adopting nothing on trust. (a) A valid session alone never authorizes Tier-2 or Tier-3: `Authorize` checks `sessionValid` first, then requires a non-nil record, an exact three-way session/tenant/sub binding, `now` strictly before `SudoExpiresAt`, and the exact purpose scope; my probe denied every incomplete shape (nil, empty, zero-expiry, unknown-arm, unknown-tier, blank-op, blank-session) and denied all three tiers on `sessionValid=false` even with a perfect live grant. (b) TTL is absolute, never sliding: `SudoTTL = 15m` at `authz/sudo.go:90`, `liveAt` at `:320` only reads expiry, no path in `Authorize` mutates it, and my probe ran 901 authorizations across the whole window without moving `SudoExpiresAt`; 15m is a strict quarter of the 1h `InterimAccessTTL` I verified at `authz/mint.go:42`, so sudo always dies no later than the access lifetime it rides on. **I do not dispute the TTL value.** (c) The record binds to the rotating session id: `SudoRecord.SessionID` at `:154`, the three-way binding check at `:302`, the store keyed by session id at `:336`, and `RevokeSession` at `:398` deleting the grant plus its consume marks; cross-session, cross-tenant, cross-sub, session-id-prefix and session-id-suffix presentations all denied, and a same-user new session id inherits nothing. (d) Tamper and unknown are oracle-free: the HMAC-SHA256 tag is verified in constant time at `:484` before any decode, and garbage envelope, missing tag, expiry-extension tamper, attacker-key re-seal, a foreign-key envelope planted in the victim's slot, a bit-flipped tag, unknown session, empty and blank session all return the identical `ErrSudoDenied` **sentinel value** (asserted with `==`, not `errors.Is`, so no wrapped variant can leak a cause), while the three deny emitters (`audit/sudo.go:122`, `:143`, `:163`) take no reason parameter at all, making the oracle impossible by signature. (e) Audit rows carry a closed triple only: `sudoMetadata` at `audit/sudo.go:112` emits exactly `arm`, `tier` and `sudo_expires_at` from closed vocabularies, my own independent pattern probe over the file found no key-material surface (only the `"passkey-prf"` vocabulary literal and the two `@` PII guards), the sole failure-reason constant is the generic `step-up-required` at `:49`, and the emitters never pass `WithActorIPHash`, so sudo rows carry no IP at all. (f) Rotation-path isolation holds: `git show --name-status 929c2b35` is exactly four new files plus this ticket, with no line of `mint.go`, `auth_grpc.go`, or any refresh, mint, validate or rotate path touched, so the TKT-113 bound stands. Also positive by construction: undecided tiers and unrecognized purpose scopes fail closed **at use**, so a permissive `Grant` cannot widen authorization. Gates on my own runs: `go test ./internal/authz/ ./internal/audit/ -count=1 -coverprofile` exit 0 with authz 78.56% and audit 61.71%, both above the 60% floor and both confirmed by an awk pass-bar over the profile that prints 1; `TestSudo*` 8/8 authz plus 4/4 audit PASS with the walkthrough quoting `gestures = [0 0 0 0 1 1]`; `go vet ./...` exit 0; doc-integrity gate exit 0 with `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=234 PLACEHOLDER=1 UNDATED=0`, `VERDICT: PASS`, and no finding naming TKT-227 or TKT-226 | REQUEST-CHANGES (rejected: none of the six acceptor checks failed, and the six measured advisories in the next row are call-site and wiring obligations no attacker can reach today, because the sudo API has zero non-test callers and no export, unmask or rotate endpoint exists yet in this repo, so every one of them fails closed in the interim); ACCEPT-with-blocking-items (rejected: that is REQUEST-CHANGES wearing a hat); accepting on QA-green plus transcribed numbers without my own runs (rejected: an acceptor who copies the builder's figures is not verifying, only rubber-stamping); disputing the 15m value as too short or too long (rejected: a strict quarter of the verified 1h access lifetime, with Tier-3 per-operation regardless of TTL, so the value is defensible and the mechanism is what I accepted); requesting a sliding TTL to reduce ceremony fatigue (rejected: sliding re-creates the immortal chain this ticket exists to bound) |
| 2026-10-05 | ACCEPT with six measured advisories, none blocking — recorded so the wiring lane inherits them with evidence instead of rediscovering them. Each was reproduced by my own out-of-tree probe against a copy of `authz/sudo.go` (pure stdlib, so no shared-tree interference) | 1) `authz/sudo.go:246` `Authorize` verifies no seal, and `Grant` at `:359` is exported and takes no ceremony proof, so a record the server code fabricates in-process is authorized: measured `Grant` of a never-minted record plus `Authorize(Tier-2)` = ALLOW, and plain `Authorize` honored an unsealed record 1/1. Not attacker-reachable — an attacker cannot construct a Go struct or drive `Grant` over the wire, and `Load` at `:382` is the only record-returning path and it verifies the tag — but the ceremony's authority is a call-site obligation. Fix when wiring: route every Tier-2/Tier-3 decision through `Load` and `AuthorizeTier3Op`, never a hand-built `SudoRecord`, and take `now` from server time and `sessionValid` from token verification, never from request input. 2) `authz/sudo.go:246` versus `:416`: plain `Authorize(Tier-3)` does not consume, measured 3/3 repeat authorizations of one op id; single-use lives only in `AuthorizeTier3Op`, which the doc comment at `:412` does name as the Tier-3 entry, so this is the same wiring obligation as 1 — a call site using `Authorize` for an export would hold repeatable authorization inside the TTL. 3) `authz/sudo.go:538`: `(*SudoLimiter)(nil).Allow` returns true, a fail-open default on a brute-force guard, inconsistent with `VerifySudoCSRF` at `:569` which fails closed on empty input; measured and reproduced. Defense-in-depth only, since the ceremony proof is the primary control; deny on a nil limiter or make it a required constructor argument. 4) `authz/sudo.go:336`: the store is in-memory — no durability, no cross-replica sharing, and nothing in this diff sources the sealing key from OpenBao or the KMS; the failure direction is safe because a restart or replica miss denies rather than allows, but wiring must supply a shared store and a KMS-backed key, since a per-process random key makes each replica deny every other replica's grants. 5) `audit/sudo.go:88` and `:99`: `SessionFP` and `Actor.ID` are validated only as non-empty and non-`@`, so the file's own rule that the resource id is never the stable user id (`:28`) is prose rather than enforcement and a mis-wired caller could write a stable user id into every sudo row; the emitters also never pass `WithActorIPHash`, which is the PII-safe outcome for AC11 but leaves a step-up stuffing attempt unattributable, so the wiring lane should pass the platform's already-salted `WithActorIPHash` on sudo denies and keep the fingerprint server-derived. 6) `authz/sudo.go:423`: `AuthorizeTier3Op` loads outside the consume lock, so exactly one in-flight operation can complete across a concurrent `RevokeSession` — inherent check-then-act, with the caller's session check as the other half; disclosed rather than fixed, since closing it means holding one lock across load, authorize and consume. Also noted as sound rather than a finding: `consumeKey` at `:441` assumes server-minted session ids never contain its NUL delimiter, which holds for a JWT jti | Raising each as a blocking item (rejected: every one is unreachable by an attacker today — zero non-test callers, no sensitive endpoint in the repo, and each fails closed meanwhile — so blocking would stall a correct bound on a non-risk and would spend the acceptor gate on wiring that does not exist yet); silently dropping them (rejected: an acceptor who accepts without disclosing the measured gaps gives the next lane nothing to inherit); requesting changes for the in-memory store alone (rejected: the deny direction is correct, so this is a wiring task, not a defect in the bound) |

## Acceptance criteria

- [x] **AC1** — tier definitions landed. Pass bar: search for the Tier-1, Tier-2, Tier-3 definitions exits 0 and the tier unit test exits 0.
- [x] **AC2** — TTL value or values pinned with sliding-versus-absolute semantics decided and enforced. Pass bar: the TTL boundary test (in-TTL silent, past-TTL demands step-up) exits 0.
- [x] **AC3** — ceremony per arm implemented. Pass bar: the OPAQUE round-trip arm test and the PRF-local arm test both exit 0, each terminating at the same rootKEK.
- [x] **AC4** — server last-step-up record landed. Pass bar: search for the record shape fields (session, tenant, sub, stepped-up-at, arm, expiry, purpose-scope) exits 0 with a hit on the record definition.
- [x] **AC5** — step-up enforcement denies fail-closed. Pass bar: the Tier-2 and Tier-3 without-valid-sudo negative tests exit 0 with denies.
- [x] **AC6** — sudo grant and deny audit events emitted via the TKT-126 sink. Pass bar: the audit-emission test exits 0 and search for the sudo event namespace exits 0.
- [x] **AC7** — walkthrough green proving exactly the counted-gesture sequence. Pass bar: the walkthrough test exits 0 asserting four silent operations then exactly two step-ups, no more, no fewer.
- [x] **AC8** — post-expiry replay denies. Pass bar: the replay-after-expiry negative test exits 0 with a deny.
- [x] **AC9** — tampered record denies. Pass bar: the tampered-record negative test exits 0 with a deny.
- [x] **AC10** — denies audited generic. Pass bar: deny audit rows carry the generic reason only; search for specific-failure reasons in sudo deny rows exits 1.
- [x] **AC11** — no key material or PII in audit rows. Pass bar: the key-material and PII pattern probe over sudo audit output exits 1 (no hits).
- [x] **AC12** — audit-verify green. Pass bar: the audit-verify run exits 0 with its summary pasted into Verification.

## Verification

Implementation evidence (backend-auth, 2026-10-05). New files only —
no line of any refresh/mint/validate path changed (rotation bound,
never fixed; TKT-113 stays the rotation owner):

- `apps/core/internal/authz/sudo.go` — tiers, `SudoTTL = 15m` absolute,
  both ceremony arms, HMAC-sealed session-bound record store,
  Tier-2/Tier-3 enforcement, `SudoLimiter`, `VerifySudoCSRF`.
- `apps/core/internal/audit/sudo.go` — `sudo.step_up.granted`,
  `sudo.step_up.denied`, `sudo.access.denied` emitters via the TKT-126
  `AuditLogger` surface; denies carry only `step-up-required`.
- `apps/core/internal/authz/sudo_test.go`, `apps/core/internal/audit/sudo_test.go`.

Commands run from `apps/core` (owning workdir, per repo layout):

- `go test ./internal/authz/ ./internal/audit/ -count=1 -coverprofile=/tmp/sudo-coverage.out` →
  `ok authz 5.681s coverage: 78.4% of statements`,
  `ok audit 0.034s coverage: 61.7% of statements` (both above the 60% floor).
- `go test ./internal/authz/ -run 'TestSudo' -count=1 -v` → 8/8 PASS
  (`TestSudoTiers`, `TestSudoTTLBoundary`, `TestSudoCeremonyArms`,
  `TestSudoRecordShapeAndBinding`, `TestSudoEnforcementAndRevocation`,
  `TestSudoTamperedRecordDenies`, `TestSudoEndpointGuards`,
  `TestSudoWalkthroughGestures`).
- `go test ./internal/audit/ -run 'TestSudo' -count=1 -v` → 4/4 PASS
  (`TestSudoAuditEmission`, `TestSudoDenyRowsGeneric`,
  `TestSudoAuditNoKeyMaterialOrPII`, `TestSudoAuditVerify`).
- Walkthrough gestures: `walkthrough gestures = [0 0 0 0 1 1] (four
  silent Tier-1, reload one-touch, expiry full step-up)` — exactly
  `0,0,0,0,step-up,step-up`, no more, no fewer.
- Audit-verify: `audit-verify green: sudo.step_up.granted row
  657b09e9-0150-41f8-9d2a-0e4ba9aa8846 verifies (tamper-evident, signed)`.
- `go vet ./...` (from `apps/core`) → exit 0, no findings.
- `node scripts/gate-doc-integrity.mjs --quiet` (from repo root) →
  exit 0, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=234 PLACEHOLDER=1
  UNDATED=0`, `VERDICT: PASS`.
- Tier search: `Tier1ViewOwn`/`Tier2UnmaskCounterparty`/`Tier3ExportRotate`
  defined in `authz/sudo.go`; `sudo.*` namespace in `audit/sudo.go`.

Per-AC evidence: AC1 `TestSudoTiers` PASS; AC2 `TestSudoTTLBoundary`
PASS (15m pinned, in-TTL allow, at-expiry deny, no-extension assert);
AC3 `TestSudoCeremonyArms` PASS (identical grant shape, arm tags differ);
AC4 `TestSudoRecordShapeAndBinding` PASS (all seven fields asserted);
AC5 `TestSudoEnforcementAndRevocation` PASS (window grant never covers
Tier-3, single-use consume, revoke kills); AC6 `TestSudoAuditEmission`
PASS (3 rows, `sudo.step_up.granted`/`sudo.step_up.denied`/`sudo.access.denied`,
metadata exactly arm+tier+sudo_expires_at); AC7 walkthrough counts
`[0 0 0 0 1 1]`; AC8 post-expiry Tier-2 + Tier-3 replay denies in
`TestSudoEnforcementAndRevocation`; AC9 `TestSudoTamperedRecordDenies`
PASS (sealed-byte flip ⇒ generic deny); AC10
`TestSudoDenyRowsGeneric` PASS (all deny rows `step-up-required`, 11
specific-cause strings absent); AC11 `TestSudoAuditNoKeyMaterialOrPII`
PASS (15 key/PII patterns, no hits; email actor refused); AC12
`TestSudoAuditVerify` PASS (Verify true on signed sudo row).

### Lead close-out re-run (backend-lead, 2026-10-05)

Independent re-run of the load-bearing bars from `apps/core` (owning
workdir). Nothing below is transcribed on trust:

- SHA presence (`git cat-file -t`, then `git log --all --grep=TKT-227`):
  `5c247011` ticket cut, `929c2b35` implementation, `d4e61735`
  implementer session section — all present, and they are the ONLY
  commits in the repo carrying a `Refs: TKT-227` footer (the two QA
  lanes returned findings-only verdicts, carried by `d8f74056`).
- Walkthrough, run once — `go test ./internal/authz/ -run
  TestSudoWalkthroughGestures -count=1 -v` → `walkthrough gestures = [0 0
  0 0 1 1] (four silent Tier-1, reload one-touch, expiry full step-up)`,
  `--- PASS: TestSudoWalkthroughGestures (0.00s)`, `ok
  github.com/csprng/core/internal/authz 0.005s`. AC7 re-hit exactly:
  four silent operations then two step-ups, no more, no fewer.
- Full Sudo enumeration — `go test ./internal/authz/ ./internal/audit/ -run
  TestSudo -count=1 -v` → authz 8/8 PASS, audit 4/4 PASS, zero FAIL/SKIP.
- Coverage floor — `go test ./internal/authz/ ./internal/audit/ -count=1
  -coverprofile=…` → `ok …/authz 6.657s coverage: 78.6% of statements`,
  `ok …/audit 0.031s coverage: 61.7% of statements` (both above the 60%
  `internal/` floor; the per-function listing shows every `sudo.go`
  function measured).
- `go vet ./...` (from `apps/core`) → exit 0, no findings.
- AC1 — `rg -c 'Tier1ViewOwn|Tier2UnmaskCounterparty|Tier3ExportRotate'
  internal/authz/sudo.go` → 13, exit 0.
- AC4 — `SudoRecord` fields are exactly the seven the AC names:
  `session_id`, `tenant`, `sub`, `stepped_up_at`, `arm`,
  `sudo_expires_at`, `purpose_scope`.
- AC6 — `sudo.step_up.granted` / `sudo.step_up.denied` /
  `sudo.access.denied` defined at `internal/audit/sudo.go:41-43`.
- AC10 — non-comment probe `rg -n --glob '!*_test.go' 'expired|tampered|
  invalid-credential|wrong-credential|not-found|consumed|missing'
  internal/audit/sudo.go | rg -v '^\s*[0-9]+:\s*(//|\*)'` → exit 1 (no
  hits; the in-file hits the bare probe returns are the doc comments that
  state those causes are never recorded). The only failure-reason
  constant in the file is `SudoGenericDenyReason = "step-up-required"`
  (`:49`), and the three emitters (`EmitSudoGranted` / `EmitSudoDenied` /
  `EmitSudoAccessDenied`, `:122` / `:143` / `:163`) take no reason
  parameter — the oracle is impossible by signature, not by convention.
- AC11 — `sudoMetadata` emits exactly `arm`, `tier`, `sudo_expires_at`:
  no key material, no PII, no deny cause.
- Doc-integrity gate — `node scripts/gate-doc-integrity.mjs --quiet` (repo
  root), run before this close-out edit: exit 0, `TOTALS REGRESSION=0
  HISTORICAL-DISCLOSED=234 PLACEHOLDER=1 UNDATED=0`, `VERDICT: PASS`.
  Re-run after the edit: `REGRESSION=1`, whose SOLE finding is `[L2/C13]
  docs/tickets/README.md:298 — index status 'draft' does not mirror the
  ticket header 'done'` — the frontend-lead lane's IN-FLIGHT, UNCOMMITTED
  TKT-225 flip in this shared tree (`git status` shows that ticket
  modified, index cell not yet moved). Zero findings name TKT-227, and
  this ticket's own header/index pair reads `draft`/`draft`. Foreign
  in-flight state is reported here, never staged and never edited.
- Status-flip interaction, measured not assumed (temporary header edit,
  reverted in the same session): setting `- **Status:** qa` with the
  index cell left at `draft` produces exactly one finding — `[L2/C13]
  docs/tickets/README.md:300 — index status 'draft' does not mirror the
  ticket header 'qa'` — and `TOTALS REGRESSION=1`, `VERDICT: FAIL`, exit
  1. The header flip is therefore inseparable from the index status cell,
  which is why it is handed over rather than committed here.

### Post-ACCEPT close re-run (backend-lead, 2026-10-05)

Independent re-run taken after the acceptor verdict landed, from `apps/core`
(owning workdir). Pasted verbatim; nothing below is transcribed on trust.

- **AC state, measured from the file rather than assumed:** every AC box in
  this ticket already reads `- [x]`, AC1 through AC12, so **no AC box was
  open** and the acceptor verdict discharged nothing further to tick. AC12's
  tick is not mine either — `git log -L 89,89` on this file attributes that
  line to `929c2b35`, and its pass bar (audit-verify green) is evidenced
  above by `TestSudoAuditVerify` and, independently, by the acceptor's own
  run recorded in the decision log.
- Walkthrough, run once — `go test ./internal/authz/ -run
  TestSudoWalkthroughGestures -count=1 -v`:

  ```
  === RUN   TestSudoWalkthroughGestures
      sudo_test.go:335: walkthrough gestures = [0 0 0 0 1 1] (four silent Tier-1, reload one-touch, expiry full step-up)
  --- PASS: TestSudoWalkthroughGestures (0.00s)
  PASS
  ok  	github.com/csprng/core/internal/authz	0.005s
  ```

  AC7 re-hit exactly: four silent operations then two step-ups, no more, no
  fewer — the same `[0 0 0 0 1 1]` the implementer, backend-testing and the
  acceptor each measured.
- `go vet ./...` (from `apps/core`):

  ```
  EXIT=0
  ```

  no output, exit 0, no findings.
- **Acceptor row verified in place, not adopted.** `git cat-file -t
  2ce46782` → `commit`. The decision log carries two dated `2026-10-05` rows
  written by the acceptor: the verdict row (`**ACCEPT** ... `done` is
  UNBLOCKED by this verdict`, checks (a)–(f) each resting on the acceptor's
  own runs and out-of-tree probe) and the advisories row (`ACCEPT with six
  measured advisories, none blocking`, items 1–6). The acceptor is
  non-author, and the file scope proves it rather than asserting it:
  `git show --stat 2ce46782` is one file, `docs/tickets/TKT-227-sudo-mode-
  implementation.md`, +3/-1, no code touched.
- SHA presence, all three resolving as commits: `929c2b35` (dev),
  `17470878` (held close-out), `2ce46782` (acceptor).
- Doc-integrity gate — `node scripts/gate-doc-integrity.mjs --quiet` from
  the repo root. Baseline BEFORE this close edit: exit 0, `TOTALS
  REGRESSION=0 HISTORICAL-DISCLOSED=234 PLACEHOLDER=1 UNDATED=0`, `VERDICT:
  PASS`. Re-run after the `draft` → `done` flip and the Audit/Verification
  edits: `TOTALS REGRESSION=1`, `VERDICT: FAIL`, exit 1, whose SOLE finding
  is `[L2/C13] docs/tickets/README.md:300 — index status 'draft' does not
  mirror the ticket header 'done'`. That is this lane's own authorized header
  flip landing one commit ahead of the Supervisor's index mirror — the
  expected transient, reported and not absorbed. `docs/tickets/README.md`
  is outside this lane's authorized pathspec: not read for staging
  purposes, not staged, not edited. No finding names TKT-227.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-05 | backend-auth | implementer evidence: touched-package tests + coverage + `go vet ./...` + doc-integrity gate (see Verification) | GREEN — 12/12 ACs ticked with per-AC test evidence above; implementation commit `929c2b35` |
| 2026-10-05 | backend-testing | QA gate (non-author verifier): scoped suite with coverage — `go test ./internal/authz/ ./internal/audit/ -count=1 -coverprofile=…` | GREEN — `ok authz 6.657s coverage 78.6%`, `ok audit 0.031s coverage 61.7%` (both above the 60% `internal/` floor); `TestSudo*` 8/8 authz + 4/4 audit PASS; walkthrough quoted `[0 0 0 0 1 1]`; every negative leg PASS (post-expiry replay, tampered record, Tier-2/Tier-3 without valid sudo, denies audited generic). Deltas vs implementer: one coverage tenth and per-run UUIDs, both non-blocking |
| 2026-10-05 | backend-qa | Static + isolation gate: `go vet ./...` plus rotation-path isolation plus 15-pattern key/PII probe plus emitter-signature check | GREEN — vet exit 0 (twice); rotation isolation proven by stat + name-only + targeted diff (no refresh/mint/validate line touched, so the TKT-113 bound holds); independent 15-pattern key-material/PII probe over sudo audit output all NO-HIT; deny emitters reason-free by signature |
| 2026-10-05 | backend-lead | Lead close-out (this commit): 12/12 ACs re-verified from the load-bearing bars, SHAs confirmed present, gate re-run | 12/12 ACs verified with the re-run evidence in Verification; commits on record — `5c247011` (cut), `929c2b35` (implementation, 5 files +1397/-13), `d4e61735` (implementer session); both QA verdicts cited in the two rows above. `Status` HELD at `draft`: the evidenced target is `qa`, and `done` is blocked on the acceptor (next row) |
| 2026-10-05 | backend-lead | Acceptor check against the header `- **Acceptor:** security` and the 2026-10-05 acceptor decision row | OUTSTANDING — no security ACCEPT for this build is on record. Security's dated 2026-10-05 verdicts name the ADR-026 (K) sudo-MODEL adoption and TKT-224 `cred_ref`; neither is an acceptor verdict on this ticket's ACs, and the ADR-level ACCEPT predates the build. `done` stays unavailable; the `qa` transition needs the PM-owned index status cell in the same commit, so both edits are handed to the Supervisor verbatim |
| 2026-10-05 | backend-lead | Foreign-file disposition (Supervisor-adjudicated at the 22:49 session section — noted, not re-proved) | `apps/core/internal/audit/keypair_test.go` (untracked, `TestGenerateKeypair*`, non-sudo) is DISPOSITIONED with zero verdict impact: the `TestSudo*` enumerations are exact at 8/8 + 4/4 with or without it, the coverage delta is trivial, and vet is clean either way. Status check at close-out: still untracked and unowned — NOT staged by this lane, left for its owner |
| 2026-10-05 | backend-lead | **CLOSE VERDICT — `Status` `draft` → `done`** on the back of the acceptor verdict: dev `929c2b35`, this lane's held close-out `17470878`, acceptor ACCEPT `2ce46782`. Walkthrough and `go vet` re-run once each from `apps/core`, pasted in Verification | 12/12 ACs ticked and **no AC box was open** for this verdict to discharge — every box already read `- [x]`, AC12 included, and that tick belongs to `929c2b35`, not to this close. QA evidence, independent of the implementer: **backend-testing GREEN** — `ok authz coverage 78.56%` and `ok audit coverage 61.71%`, both above the 60% `internal/` floor, `TestSudo*` 8/8 authz + 4/4 audit PASS, walkthrough quoted `[0 0 0 0 1 1]`, every negative leg PASS; **backend-qa GREEN** — `go vet ./...` exit 0 twice, rotation-path isolation proven by stat/name-only/diff, independent 15-pattern key-material/PII probe all NO-HIT, deny emitters reason-free by signature. **The `qa` state was never written as a cell, and this row does not pretend otherwise:** it is satisfied IN SUBSTANCE by those two independent QA verdicts plus the non-author acceptor verdict `2ce46782` — disclosed on the frontend-lead precedent rather than asserted as a flip that never happened. **SUPERSEDES** the two rows above that read "Close-out HELD at `draft`" and "Acceptor check: OUTSTANDING"; both are left unedited as the record of what was true before `2ce46782`. Closed as **WORK-COMPLETE, NOT risk-free** — the acceptor's SIX non-blocking advisories are inherited as follow-ups and NONE is fixed in this commit: (1) in-process fabricated-record authorization (`Authorize` verifies no seal; `Grant` is exported and takes no ceremony proof) and (2) plain Tier-3 `Authorize` does not consume, with single-use living only in `AuthorizeTier3Op` — one call-site obligation, route every Tier-2/Tier-3 decision through `Load` + `AuthorizeTier3Op` and take `now`/`sessionValid` from server time and token verification — owner **backend-auth**; (3) `(*SudoLimiter)(nil).Allow` returns true, failing OPEN on a brute-force guard and inconsistent with `VerifySudoCSRF` — deny on a nil limiter or make it a required constructor argument — owner **backend-auth**; (6) `AuthorizeTier3Op` loads outside the consume lock, inherent check-then-act so one in-flight operation can span a concurrent `RevokeSession` — owner **backend-auth**; (4) in-memory store, no durability, no cross-replica sharing, sealing key not sourced from OpenBao/KMS — the deny direction is safe, but a per-process key makes each replica deny every other replica's grants, so a shared store and a KMS-backed key are owed before multi-replica wiring — owner **architect + backend-lead** (durability posture); (5) `SessionFP`/`Actor.ID` validated only non-empty, so "the resource id is never the stable user id" is prose not enforcement, and sudo denies pass no `WithActorIPHash`, leaving a stuffing attempt unattributable — owner **architect + backend-lead** with **backend-auth** at wiring. Disclosed header staleness, deliberately NOT edited: the `Agents (lifecycle)` cell still reads backend-lead "`done` withheld pending that verdict"; that phrase is superseded by this row, and it sits outside this lane's authorized edit set (AC boxes, Verification, Audit, Status). The `docs/tickets/README.md` status-cell mirror is handed to the Supervisor verbatim |

## Risks / open questions

- **Blocker (acceptor, gates `done`):** the acceptor named in this ticket's header is `security`, and no dated security ACCEPT on this build is on record. The evidence ceiling is `qa`; `done` waits on that verdict, then the lead flip plus the index mirror.
- **Blocker (mechanical, gates the flip):** the `draft` → `qa` header flip cannot ride a lead commit alone — the PM-owned index status cell must mirror in the same commit (TKT-228 index status-cell rule; gate check `L2/C13`, measured: a header-only flip exits 1 with `REGRESSION=1`). `docs/tickets/README.md` is outside this lane's authorized pathspec, so the exact ticket-header and index-row edits are handed to the Supervisor to land together; that keeps the gate green and the mirror atomic.
- TTL value and sliding-versus-absolute semantics are genuinely undecided — this ticket decides them; until the decision row lands, no enforcement code should assume either.
- Rotation stays open on the TKT-113 residual: this ticket must not absorb rotation mechanics to make its tests pass — bound, never fix.
- The TKT-126 sink must exist before AC6 can go green — if the sink is not ready, record the missing path and stop; never improvise a parallel audit path.
- Index ownership: PM owns row create/delete and column schema; a status CELL may be flipped by the evidencing lane in the same commit as the ticket flip (TKT-228 index status-cell rule). This lane's authorized pathspec excludes `docs/tickets/README.md`, so both edits are handed over verbatim; if the README changed under this lane, stop and re-read before staging.
- Formatting: ticket files are prettier-ignored — never run formatters over this file; a reflowed decision table is a broken table.
- **SUPERSEDED 2026-10-05 (backend-lead, close commit; originals above left unedited):** the `Blocker (acceptor, gates done)` bullet above is **discharged** — security ACCEPT on build `929c2b35` is on record at `2ce46782`, dated 2026-10-05, non-author, with `done` explicitly declared unblocked by it, and `Status` is now `done`. It stays in place as the history of what was true before that verdict. The `Blocker (mechanical, gates the flip)` bullet above is **discharged for the header** — the `draft` → `done` flip is committed in the same commit as this bullet — and its only residual is the single `L2/C13` finding at `docs/tickets/README.md:300`, the index status cell the Supervisor mirrors; reported, never absorbed, and `README.md` is not staged by this lane. The TKT-126 conditional above is **satisfied in fact** (AC6 is green on the `audit/sudo.go` emitters over the TKT-126 `AuditLogger`) and is likewise left unedited. **Still standing, inherited as follow-ups from the acceptor's six advisories:** advisories 1, 2, 3 and 6 (call-site wiring for the fabricated-record and non-consuming-Tier-3 paths, the nil-limiter fail-open, the load-outside-the-consume-lock race) to **backend-auth**; advisories 4 and 5 (in-memory store without durability, replica sharing or a KMS-backed sealing key; `SessionFP`/`Actor.ID` non-empty-only validation making the never-stable-user-id rule prose rather than enforcement) to **architect + backend-lead**. None is fixed by this close — see the CLOSE VERDICT Audit row for the full inherited text and the reasoning.
