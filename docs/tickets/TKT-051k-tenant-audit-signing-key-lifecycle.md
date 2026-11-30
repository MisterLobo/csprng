<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051k — Tenant audit-signing key lifecycle (rotate + offboard destroy)

- **Type:** feature
- **Priority:** P4
- **Tags:** crypto, backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); (implementer, pending); (testing, pending); (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-27.md`
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [TKT-126](TKT-126-audit-trail.md) (Ed25519 audit-signing key creation + signing), [TKT-183](TKT-183-crk-rotation-ceremony.md) (rotation discipline — bounded overlap + revoke), [TKT-124](TKT-124-l2-tenant-root-key.md) (TRK lifecycle + dual-control offboard trigger)
- **References:** `apps/core/internal/openbao/audit_signing.go` (`EnsureAuditSigningKey`/`SignAuditRecord`/`VerifyAuditSignature`/`auditSigningKid`), `apps/core/internal/provision/openbao_trk.go:57-61` (Step 3 creation in `provisionOpenBaoTransitWithClient`), `docs/tickets/TKT-126-audit-trail.md:261` (follow-up: "Key lifecycle audit (TRK rotate/destroy — required by TKT-124)"), `docs/adr/ADR-039-client-journey-booking-slots-transport.md` D21b (rotation-overlap discipline, referenced as the sibling rule)

## Goal

Implement the rotate and destroy lifecycle for the tenant-scoped Ed25519 audit-signing key. After this ticket: a `RotateAuditSigningKey` bumps the Transit key version so the signer kid `<slug>/audit-signing/v<N>` advances (verified by a live OpenBao round-trip), and a `DestroyAuditSigningKey` irrevocably removes a key version on tenant offboard so a compromised or stale audit-signing key can be retired. Until this lands, an audit-signing key cannot be rotated away from a suspected compromise, and tenant offboard cannot irrevocably destroy the audit-signing key material. This ticket owns the key-version seam only; the offboard ceremony trigger is TKT-124's.

## Background / context

- The tenant audit-signing key is created at provisioning: `provisionOpenBaoTransitWithClient` calls `EnsureAuditSigningKey(slug)` as Step 3 (`apps/core/internal/provision/openbao_trk.go:57-61`; TKT-126). The key is Ed25519, tenant-scoped, at `<slug>/keys/audit-signing` on the tenant Transit mount (`apps/core/internal/openbao/audit_signing.go:119-138`).
- The signer kid is `<slug>/audit-signing/v<N>` where `N` is the Transit `key_version` returned in the sign response (`auditSigningKid`, `apps/core/internal/openbao/audit_signing.go:194-216`). Rotation therefore advances the kid version.
- TKT-126's own follow-ups list this lifecycle ("Key lifecycle audit (TRK rotate/destroy — required by TKT-124`", `docs/tickets/TKT-126-audit-trail.md:261`).
- TKT-183 (CRK rotation) established the repo's rotation discipline — bounded overlap covering in-flight work, then explicit revocation at window end, no unbounded acceptance (`docs/tickets/TKT-125... ` — see TKT-183 decision log). This ticket mirrors that discipline for the audit-signing key. **REWRAP-not-REMINT does NOT apply here**: that rule is KEK-specific to TKT-183 (it re-wraps DEKs under the new KEK); the audit-signing key is an Ed25519 *signing* key, not a KEK, so its rotation is rotate→overlap→destroy, never a rewrap. This distinction is recorded below.
- TKT-124's offboard ceremony is dual-control (`docs/tickets/TKT-124-l2-tenant-root-key.md`); it owns the ceremony trigger and calls this ticket's destroy seam.
- OpenBao Transit semantics: `rotate` creates a new key version and leaves prior versions verifiable until a `destroy` of a specific version irrevocably removes its key material (signatures made under a destroyed version thereafter fail verification).

## Scope

- In scope:
  - `func (c *TransitClient) RotateAuditSigningKey(slug string) (newKid string, err error)` — tenant-mount rotate; returns the post-rotation kid; idempotent in the sense that calling it again produces the next version (rotation is a deliberate act, not auto-run on every sign).
  - `func (c *TransitClient) DestroyAuditSigningKey(slug string, version int) error` — tenant-mount per-version destroy (revocation).
  - Rotation overlap policy: new version signs; prior version still verifies during a bounded overlap; the destroy call is what revokes a prior version — there is no unbounded acceptance of an old version.
  - Live OpenBao round-trip test: rotate bumps kid `v1`→`v2`; a signature made under `v1` still verifies after rotate; a `destroy(v1)` makes that signature fail verification.
  - Audit event: rotation and destroy emit through the audit sink carrying `slug`, target kid, and version — never key bytes (`ADR-039 D21b` pins the no-key-bytes audit rule on the payment seam's alert channel; the same rule applies here).
- Out of scope:
  - Key creation (TKT-126 Step 3, done at `openbao_trk.go:57-61`).
  - CRK / wrapped-DEK / own-data-key rotation (TKT-183).
  - L1 client keys (TKT-125 family).
  - The offboard ceremony trigger and dual-control (TKT-124 owns the ceremony; this ticket owns only the destroy seam it calls).

## Implementation details

- `apps/core/internal/openbao/audit_signing.go`: add `RotateAuditSigningKey` and `DestroyAuditSigningKey`, mirroring the existing `EnsureAuditSigningKey`/`SignAuditRecord`/`VerifyAuditSignature` shape (tenant-scoped `<slug>/keys/audit-signing`). **Exact Transit path forms are a design decision pinned at implement time** against the live OpenBao version — `apps/core` already uses `<slug>/keys/audit-signing` (create), `<slug>/sign/audit-signing` (sign), `<slug>/verify/audit-signing` (verify) via `Logical.Write`; the rotate/destroy paths follow the same v1-mount convention and are verified by the live test rather than asserted from memory. The kid format `auditSigningKid` is already in the tree and reused unchanged.
- Rotation is rotate→overlap→destroy, matching TKT-183's bounded-overlap-then-revoke principle and D21b's sibling rule. No `REWRAP` step exists for a signing key.
- The audit event reuses the existing booking/audit emitter seam (`internal/audit`) with the same triple (matrix action, server-resolved kid, slug) — no key bytes.

## Plan

1. Add `RotateAuditSigningKey(slug) (newKid, err)` and `DestroyAuditSigningKey(slug, version) error` to `TransitClient`, tenant-mount, mirroring the existing audit-signing methods.
2. Live OpenBao round-trip: rotate → kid `v1`→`v2`; sign with `v1`; verify the `v1` signature post-rotate; `destroy(v1)`; verify the `v1` signature now fails.
3. Audit event wiring for rotate + destroy (no key bytes; sentinel test).
4. QA gate (owner: backend-testing + backend-qa + backend-lead): `go test ./internal/openbao/... -count=1` (live OpenBao path) + `go vet ./...` + coverage ≥60% on the new methods; backend-lead QA-stage code review recorded in `## Audit`.
5. Lead close-out (owner: backend-lead): verify ACs, cite gates from `## Audit`, flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-27 | Approve and cut TKT-051k as `open` | User explicitly approved the previously-retired proposal recorded at `docs/sessions/2026-10-27.md:98` ("051k ... tenant audit-signing key lifecycle ... never approved"). Scope re-established against cited sources: `openbao_trk.go:57-61` (creation), `audit_signing.go:119-138,194-216` (key + kid), `TKT-126:261` (follow-up), `TKT-124` (offboard ceremony). | Remain retired (rejected: user overrode); fold into TKT-126 (rejected: TKT-126 is closed `done`; rotation is a distinct lifecycle lane). |
| 2026-10-27 | Rotation is rotate→overlap→destroy, NOT REWRAP-not-REMINT | The audit-signing key is an Ed25519 *signing* key, not a KEK. REWRAP-not-REMINT is TKT-183's KEK rule (re-wrap DEKs under the new KEK) and has no signing-key analogue. Bounded overlap + revoke mirrors TKT-183's spirit and D21b's sibling rule. | Apply REWRAP-not-REMINT (rejected: meaningless for a signing key); accept old version forever (rejected: D21b forbids unbounded acceptance). |
| 2026-10-27 | Exact Transit rotate/destroy path forms deferred to implementer | The repo's `Logical.Write` path conventions (`<slug>/keys/audit-signing`, `<slug>/sign/...`) are verified by the live test, not asserted from memory; hard-coding an unverified path risks a wrong endpoint. | Hard-code `<slug>/keys/audit-signing/rotate` now (rejected: not verified against the live OpenBao mount form). |
| 2026-10-27 | Retract `open`, set `draft` - pre-flight review not yet run | Status was advanced to `open` (the preceding row claims approval) before the TKT-258 draft-ticket pre-flight review loop ran; the user corrected that unreviewed tickets must be `draft`. 051k is crypto/backend/security (P4) and touches live OpenBao rotate/destroy, so it is not dispatchable on the cutter's assertion alone. Pre-flight (technical + lifecycle lanes) promotes `draft`->`open` only when an implementer lane is dispatched. | Keep `open` (rejected: overclaims a review that never happened). |
| 2026-11-22 | Repair AC3 test-existence guard (BY ADDITION) | Full-corpus `node scripts/gate-adr-review-integrity.mjs` reports F3 on `TKT-051k:AC3` because its live-test `-run` bar selects `TestLiveAuditSigningKeyRotateDestroy` with no assertion requiring that test to exist. TKT-051k is bound to the in-loop ADRs ADR-011b (tenant offboarding) + ADR-012f (booking-fee representation), both of which cite it, so the gate mechanically checks its AC bars. Added a `-list 'TestLiveAuditSigningKeyRotateDestroy' | grep -c 'TestLiveAuditSigningKeyRotateDestroy'` → exit 0, count 1 existence guard BEFORE the existing bar, in the same `./internal/openbao/` package (keeps F4 clean). `git grep -n 'TestLiveAuditSigningKeyRotateDestroy' -- apps/core/` → zero hits at this HEAD, so the guard is a FORWARD BAR: the test is an implementation deliverable (home `apps/core/internal/openbao/audit_signing_test.go`, package `openbao`, already holds the sibling audit-signing tests); no test invented here. Pre-existing rows, AC text, status and priority bytes left intact. | Omit the guard (rejected: F3 REGRESSION blocks the ADR-012f promotion gate); invent a stub test (rejected: the implementing lane owns it and stubs are forbidden); edit ADR-011b/ADR-012f or flip status / tick ACs (rejected: outside this lane's scope). |

## Acceptance criteria

- [ ] **AC1 — `RotateAuditSigningKey` exists and returns the new kid.** `grep -q 'func (c \*TransitClient) RotateAuditSigningKey' apps/core/internal/openbao/audit_signing.go` exits 0; the signature returns `(string, error)` (newKid, err). Evidence: grep output.
- [ ] **AC2 — `DestroyAuditSigningKey` exists and takes a version.** `grep -q 'func (c \*TransitClient) DestroyAuditSigningKey' apps/core/internal/openbao/audit_signing.go` exits 0; signature `(slug string, version int) error`. Evidence: grep output.
- [ ] **AC3 — Live round-trip against OpenBao: rotate, verify-overlap, destroy-revokes.** EXISTENCE GUARD (added 2026-11-22; BY ADDITION — precedes and gates the live-test bar below): `cd apps/core && go test ./internal/openbao/ -list 'TestLiveAuditSigningKeyRotateDestroy' | grep -c 'TestLiveAuditSigningKeyRotateDestroy'` → exit 0, count 1 (**FORWARD BAR — owed at implementation**: `TestLiveAuditSigningKeyRotateDestroy` does NOT exist at this HEAD; `git grep -n 'TestLiveAuditSigningKeyRotateDestroy' -- apps/core/` → zero hits. The implementing lane must create it in `apps/core/internal/openbao/audit_signing_test.go`, package `openbao`, per this AC's live round-trip; the guard stays RED until it lands — no test invented here. Gate F3 requires this existence assertion to be present). Then the original bar, byte-unchanged: `cd apps/core && go test ./internal/openbao/ -run 'TestLiveAuditSigningKeyRotateDestroy' -count=1 -v 2>&1 | grep -q '^--- PASS: TestLiveAuditSigningKeyRotateDestroy'`; the test asserts: kid version `v1`→`v2` after rotate; a `v1` signature still verifies right after rotate (overlap); after `DestroyAuditSigningKey(slug, 1)` the same `v1` signature fails `VerifyAuditSignature`. Evidence: test output.
- [ ] **AC4 — Rotate/destroy emit an audit event with no key bytes.** A sentinel string is written into the rotation/destroy context and `rg '<sentinel>' <captured-audit-dir>` exits 1 (audit record carries kid + version only, never the secret). Evidence: command output.
- [ ] **AC5 — Static + scoped gate.** `cd apps/core && go vet ./internal/openbao/...` exits 0; the AC3 suite passes; coverage on the two new methods ≥60% (AC3 exercises both). Evidence: command output.

## AC waivers

None.

## Verification

Not yet run (draft; no edits landed). AC3 is the live-OpenBao gate; it requires the `pgtest`/`pgtest` venue + OpenBao. Until the live run, the new methods are `verify`.

## Audit

| Date | Owner | Gate / commit | Result + refs |

## Files touched

- `docs/tickets/TKT-051k-tenant-audit-signing-key-lifecycle.md` (this ticket; cut + approval).
- `docs/tickets/README.md` (index row).
- `docs/tickets/TKT-051-client-journey-impl.md` (parent subticket-table row).
- Expected implementation: `apps/core/internal/openbao/audit_signing.go` (Rotate/Destroy methods), `apps/core/internal/openbao/audit_signing_test.go` (live round-trip), and an audit-emission addition — all pending dispatch; no implementation file changed by the cut.

## Risks / open questions

- The exact OpenBao Transit `rotate`/`destroy` path forms are pinned at implement time (decision-log row, above) and verified by the live test — not asserted from the ADR prose.
- Rotation overlap duration: TKT-183's window is keyed to in-flight workflows; the audit-signing key has no workflow, so the overlap is bounded by the rotation-audit round-trip rather than a workflow retry window. The implementer should state the bound in the decision log when dispatched.
- This ticket does NOT grant destroy on the whole tenant mount (offboard); dual-control ceremony lives in TKT-124. A `DestroyAuditSigningKey(version)` call on a still-rotated key must be gated by the offboard ceremony, noted as a caller-side precondition.
