# Ticket: TKT-257 — loginUnwrap rejects real export keys (32-vs-64) and fixates provider blobs

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend
- **Status:** open
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-10-11
- **Linked sessions:** `docs/sessions/2026-10-11.md`
- **Parent:** [TKT-125](TKT-125-l1-client-root-key-booking-pii.md)
- **Refs:** [TKT-125c](TKT-125c-l1-rootkek-wrap-derivation.md) (R5a pin pins the 64-byte export-key length), [TKT-125e](TKT-125e-login-unwrap-recovery-multi-device.md) (loginUnwrap owner), [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md) (consumer never receives positions 6-8), [TKT-125i](TKT-125i-login-unwrap-wiring.md) (login call site)

## Goal

`loginUnwrap` unwraps a real, sealed bundle for a real caller: it accepts the
64-byte OPAQUE export key the protocol actually produces, and a consumer-led
login completes without provider-leg material the server never sends.

## Background / context

**Report (2026-10-11):** (1) `assert32` against exportKey with 64 bytes;
(2) `loginUnwrap` still fixated to provider blobs. Both verified in tree.

**Defect 1 — contradictory length gates inside one file.** The OPAQUE export
key is 64 bytes (RFC 9807 Nn over SHA-512; this repo already pins it: R5a's
landed `deriveRootKekWrapKek` requires exactly 64 —
`ceremony.ts:665`). But `loginUnwrap` opens with
`assertKey32('exportKey', input.exportKey)` (`ceremony.ts:978`), which throws
`crk: invalid exportKey` for every real key **before the fetch runs**. The
defect is live-red in the suite at HEAD — measured
`NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache
--testPathPatterns='src/lib/crk'` → 8 failed / 133 passed. Seven of the
eight are this ticket's: the 32-byte fixtures (`unwrap.spec.ts:369`
`seqBytes(0x0b, 32)`, the `login-unwrap-wiring.spec.ts` suite likewise at
`:236`) pass the WRONG gate at `ceremony.ts:978` unchallenged — a 32-byte
key is exactly what `assertKey32` accepts — and only then hit the RIGHT
gate, `deriveRootKekWrapKek`'s 64-byte check at `ceremony.ts:665`,
throwing `crk: invalid exportKey` from the call sites `ceremony.ts:993`
(`loginUnwrap`) and `ceremony.ts:822` (`runPostEnrollmentCeremony`):
`ceremony.spec.ts:303-313` (via `:822`), `ceremony.spec.ts:492` and
`ceremony.spec.ts:518` (direct gate calls), plus
`unwrap.spec.ts:368/429/496/658` (via `:993`). The eighth failure is
foreign: `login-unwrap-wiring.spec.ts:421` (`{kind:'fetch'}` request body,
TKT-255's testing lane). The fixtures' 32-byte shape is why the wrong gate
exists in the API path at all: at 32 bytes the wrong gate never fires, so
the contradiction stays invisible until the right gate downstream rejects
the key. Net effect: the production login unwrap path is dead code for
every caller; the `deferred` state the login page shows is this throw, not
the documented 404 miss.

**Defect 2 — provider chain mandatory, consumers structurally excluded.**
`loginUnwrap:1023-1037` unconditionally derives `providerKek` from
`crk + providerKekSalt` and unwraps `wrappedProviderPrivkey`, and the
32-byte `providerKekSalt` gate at `:985-990` throws first for any consumer:
the gateway maps the consumer leg's empty 6-8 to absent (TKT-125o AC6), the
web decodes `''` to zero bytes, and the gate rejects it. The served
contract and the client disagree at the type level too:
`apps/web/src/lib/auth/api.ts:134-136` (the `auth` api, not
`lib/tenant-journey/api.ts`) types `wrapped_privkey` /
`wrapped_privkey_nonce` / `kek_salt` as REQUIRED strings while the same
interface carries 9-11 as optional with documented `''`-until-ready
semantics — the 6-8 fields never received the same treatment in the 125o
reopen.

## Scope

- In scope:
  - One length authority for the export key in `loginUnwrap`: remove the
    contradictory local 32-byte assert (`ceremony.ts:978`) and let the
    landed R5a 64-byte gate (`ceremony.ts:665`) govern, with the input doc
    corrected; specs updated to real 64-byte keys plus a negative pinning
    the 32-byte rejection. The owned red call sites, with disposition:
    - `ceremony.spec.ts:303-313/492/518` — red through the
      `runPostEnrollmentCeremony` call site (`ceremony.ts:822`), NOT
      `loginUnwrap`: deleting the wrong gate at `ceremony.ts:978` alone
      does NOT fix them, so the 64-byte fixture update is required
      (disposition: 64-byte fixtures at `ceremony.spec.ts:304`, `:492`,
      `:518`).
    - `unwrap.spec.ts:657-658` — `multiDeviceSync` parity red through
      `loginUnwrap` (`ceremony.ts:993`): same wrong gate, same fixture
      update (disposition: 64-byte fixture at `:658`).
    - `unwrap.spec.ts:736-745` — a gate-free local DUPLICATE of
      `deriveRootKekWrapKek` that the positive fixtures use to build
      wrapping keys: updating fixtures without addressing it leaves the
      suite proving the contract through an unauthenticated copy
      (disposition: delete the duplicate, call the real
      `deriveRootKekWrapKek` — exactly what the spec's own
      "uses the EXISTING unwrap functions (no duplicate logic)" test at
      `unwrap.spec.ts:496` demands).
  - Consumer-leg unwrap: provider blob + salt presence-gated; a caller
    without 6-8 receives rootKEK/KEK_identity/CRK (own-data when wrapped);
    `LoginUnwrapResult` provider fields become optional;
    `apps/web/src/lib/auth/api.ts` 6-8 typed
    optional with `''`-until-sealed semantics doc; the login-page blob
    mapping stops fabricating provider blobs from empty strings.
- Out of scope / non-goals:
  - The `wrappedKekIdentity: makeBlob('', '')` placeholder on the login
    page (`login/page.tsx:165`, documented 125i incomplete state) — it
    still defers after this fix; its disposition is 125i's AC9 lane.
  - Own-data unwrap (positions 9-11) — no writer exists yet; not touched.
  - Recovery / multi-device wrappers around `loginUnwrap` — review whether
    they inherit the same gates and record; fix only what the ACs name.

## Plan

1. **Single length authority:** delete the `assertKey32('exportKey', ...)`
   at `ceremony.ts:978`, keep `deriveRootKekWrapKek`'s 64-byte gate as the
   single check, correct the `LoginUnwrapInput.exportKey` doc comment.
2. **Consumer-leg unwrap:** presence-gate the provider chain
   (`:1023-1037`) and the `providerKekSalt` gate (`:985-990`); optional
   provider fields on `LoginUnwrapResult`;
   `apps/web/src/lib/auth/api.ts` 6-8 optional with
   semantics doc; login-page mapping consumer-clean.
3. **Specs:** update fixtures to the real 64-byte export key at the seven
   owned red call sites — `ceremony.spec.ts:303-313/492/518` (via
   `ceremony.ts:822`) and `unwrap.spec.ts:368/429/496/658` (via
   `ceremony.ts:993`, incl. the `multiDeviceSync` parity at `:657-658`) —
   AND delete the gate-free duplicate `deriveRootKekWrapKek` at
   `unwrap.spec.ts:736-745` so the positive fixtures build wrapping keys
   through the landed gate; add negatives (32-byte rejection;
   consumer-leg completeness WITHOUT provider material). RED/GREEN proven
   on the ceremony + unwrap specs.
4. **QA gate (owner: testing + QA agents):** ceremony + unwrap +
   login-unwrap-wiring specs, full web suite vs baseline; record in
   `## Audit`.
5. **Lead close-out (owner: team lead):** verify 100% ACs ticked, all
   commits landed, QA green cited from `## Audit`; record the close verdict
   + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Acceptance criteria

- [x] **AC1** — `loginUnwrap` accepts a real 64-byte export key and unwraps
  a sealed bundle end-to-end. Pass bar: `NX_CLOUD=false npx nx run
  @csprng/web:test --skip-nx-cache
  --testPathPatterns='src/lib/crk/(ceremony|unwrap)'` exits 0 with the
  64-byte success case green — RED first: that exact command fails 7 / 45
  at HEAD with `crk: invalid exportKey` (measured). Named foreign
  exclusion from this bar: `login-unwrap-wiring.spec.ts:421`
  (`{kind:'fetch'}` body, foreign per TKT-255's testing lane).
  **Evidence (2026-10-11, frontend-dev):** RED 7 failed / 38 passed / 45
  total measured at HEAD before the edit; GREEN after the fix
  `Test Suites: 2 passed, 2 total · Tests: 48 passed, 48 total`, exit 0 —
  the 45 pre-existing (38 + the 7 owned) plus this ticket's 3 new tests.
  Exact transcript in `## Verification`.
- [x] **AC2** — a 32-byte export key is still rejected: deleting the wrong
  gate (`ceremony.ts:978`) does not weaken length enforcement — the R5a
  64-byte gate (`ceremony.ts:665`) stays the single authority and a
  32-byte key throws `crk: invalid exportKey`. Pass bar: the negative pin
  green under the AC1 command.
  **Evidence (2026-10-11, frontend-dev):** `assertKey32('exportKey', …)` is
  gone from `loginUnwrap` (the only deletion; `deriveRootKekWrapKek`'s
  64-byte check is untouched). Two negative pins are green under the AC1
  command: `unwrap.spec.ts` "rejects a 32-byte export key before any fetch
  (R5a gate is the only length authority)" — which also proves the gate
  fires BEFORE `fetchWrappedBlobs` runs — and `ceremony.spec.ts` "rejects a
  32-byte export key (64 B is the only accepted length)". The
  `LoginUnwrapInput.exportKey` doc comment now states the 64 B length per
  R5a.
- [x] **AC3** — a consumer-leg unwrap completes without provider material:
  sealed 1-5 + empty 6-8 returns rootKEK/KEK_identity/CRK with no provider
  fields and no throw (RED/GREEN: the consumer case fails pre-fix with
  `crk: invalid provider_kek_salt`). Pass bar: the new consumer-leg test
  green under the AC1 command.
  **Evidence (2026-10-11, frontend-dev):** both RED and GREEN measured —
  the transcript is in `## Verification`. The provider chain
  (`deriveProviderKek` + `unwrapProviderPrivkey`) AND the `providerKekSalt`
  gate now run only inside the `isProviderLegServed(blobs.wrappedProviderPrivkey)`
  branch; `LoginUnwrapResult.providerKek`/`.providerPrivkey` are optional and
  a consumer-leg call returns `{ rootKEK, kekIdentity, crk }`. The new
  `unwrap.spec.ts` consumer-leg test covers BOTH shapes (a served `''` blob
  and an omitted field) with no `providerKekSalt` passed at all, and asserts
  the two provider fields are `undefined`.
- [x] **AC4** — no contract regression: provider callers with sealed 6-8
  still recover the full provider chain, and the server-facing
  `apps/web/src/lib/auth/api.ts`/`WrappedKeysResponse` typing matches the
  served contract (6-8 optional). Pass bar: provider-leg test green under
  the AC1 command.
  **Evidence (2026-10-11, frontend-dev):** the three provider-leg
  `loginUnwrap` tests and the `multiDeviceSync` parity test are green under
  the AC1 command, each asserting `providerPrivkey` byte-equality — the full
  chain is unchanged for a provider caller. `apps/web/src/lib/auth/api.ts`
  now types `wrapped_privkey` / `wrapped_privkey_nonce` / `kek_salt` optional
  with the same `''`-until-sealed doc semantics as positions 9-11, and the
  login page's `fetchWrappedBlobs` mapping omits provider material the
  server did not send instead of fabricating blobs from empty strings
  (the 125i `wrappedKekIdentity` placeholder is untouched, per Scope).
- [x] **AC5** — gates green: full web suite `NX_CLOUD=false npx nx run
  @csprng/web:test --skip-nx-cache` vs the measured 273 passed / 10
  failed baseline (the TKT-255 close measurement: "273 passed / 10
  failed = baseline + exactly the 4 new tests, zero new"). Of those 10,
  **7 are OWNED by this ticket** and go green with the fix → ~280 passed
  / 3 failed (plus any tests this ticket adds); the 3 foreign are
  `login-unwrap-wiring.spec.ts:421` and the 2
  `auth/search-pipeline/hf-intent-parser.spec.ts` failures. Zero new
  failures. And `node scripts/gate-doc-integrity.mjs --quiet` exit 0.
  **Evidence (2026-10-11, frontend-testing): SUITE HALF GREEN ONLY — the
  doc-integrity half is NOT asserted by this lane.** Independently re-run,
  cache-bypassed: `Test Suites: 2 failed, 22 passed, 24 total · Tests: 3 failed,
  283 passed, 286 total` (exit 1 solely on the 3 named foreign) — identical to
  the implementer's numbers and exactly the baseline arithmetic (273 + 7 owned
  green + 3 new = 283; 10 − 7 = 3 foreign), zero new failures; the foreign
  `login-unwrap-wiring.spec.ts:421` and the 2 `hf-intent-parser.spec.ts` failures
  were reported, not fixed (TKT-255/search-pipeline lanes). The box's second
  half — `node scripts/gate-doc-integrity.mjs --quiet` exit 0 — belongs to
  devops-qa as the pipeline's final gate and remains UNTICKED-OWNED by that lane;
  the team lead must not read this tick as covering it.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

**RED — measured before any code edit (HEAD `39867c81`, dirty tree):**

```
$ NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk/(ceremony|unwrap)'
  ● blocked export→rootKEK gate › post-enrollment hook succeeds with valid inputs (R5a pin consumed)
  ● deriveRootKekWrapKek (R5a mechanism) › derives via HKDF-SHA256 with pinned info
  ● deriveRootKekWrapKek (R5a mechanism) › rejects bad export key or salt
  ● loginUnwrap orchestration › produces the full key hierarchy from wrapped blobs
  ● loginUnwrap orchestration › fails closed if any step throws (no partial key hierarchy)
  ● loginUnwrap orchestration › uses the EXISTING unwrap functions (no duplicate logic)
  ● multiDeviceSync › produces the same key hierarchy as loginUnwrap
Test Suites: 2 failed, 2 total
Tests:       7 failed, 38 passed, 45 total
```

Every owned failure is `crk: invalid exportKey` thrown from the R5a 64-byte gate
at `ceremony.ts:665` — `ceremony.spec.ts:307` via the `runPostEnrollmentCeremony`
site (`ceremony.ts:822`), `ceremony.spec.ts:494`/`:516` as direct gate calls, and
the four `unwrap.spec.ts` cases via `loginUnwrap` (`ceremony.ts:993`). The 32-byte
fixtures passed the wrong gate at `ceremony.ts:978` unchallenged, which is why the
contradiction was invisible until the right gate downstream.

**GREEN — scoped suite, the AC1-AC4 pass bar (after the fix):**

```
$ NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk/(ceremony|unwrap)'
Test Suites: 2 passed, 2 total
Tests:       48 passed, 48 total
```

Exit 0. 48 = the 45 pre-existing tests (38 passing + the 7 owned, now green) + the
3 this ticket adds: the AC2 negative pin and the AC3 consumer-leg test in
`unwrap.spec.ts`, and the 32-byte rejection pin in `ceremony.spec.ts`. AC1 (64-byte
success), AC2 (32-byte still rejected, before any fetch), AC3 (consumer leg
completes) and AC4 (provider leg recovers the full chain) are all green under this
one command.

**AC3 RED proof — measured, not asserted:** with the provider presence gate
temporarily forced open (a local probe, reverted immediately after), the same
consumer-leg test fails with exactly the ticket's predicted message:

```
$ NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk/unwrap' -t 'consumer-leg unwrap'
  ● loginUnwrap orchestration › completes a consumer-leg unwrap with no provider material (TKT-257 AC3)
    crk: invalid provider_kek_salt
Tests:       1 failed, 17 passed, 18 total
```

**Full web suite — recorded for the testing/QA lane (AC5 arithmetic):**

```
$ NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache
 FAIL  src/lib/crk/login-unwrap-wiring.spec.ts
 FAIL  src/lib/auth/search-pipeline/hf-intent-parser.spec.ts
Test Suites: 2 failed, 22 passed, 24 total
Tests:       3 failed, 283 passed, 286 total
```

283 passed / 3 failed = the TKT-255 close baseline 273 passed / 10 failed, plus the
7 owned call sites taken green, plus the 3 tests this ticket adds. The 3 remaining
failures are exactly the three named foreign ones — `login-unwrap-wiring.spec.ts`
(`fetchWrappedKeys does not include key material in request body`, the
`{kind:'fetch'}` body, TKT-255's testing lane) and the two
`auth/search-pipeline/hf-intent-parser.spec.ts` failures. Zero new failures.
`node scripts/gate-doc-integrity.mjs --quiet` was run by the implementing lane at
each edit point (last run before the code commit: exit 0, `REGRESSION=0`); the
final full-suite + gate re-run is devops-qa/testing's to record in `## Audit`.

**Static gates (this slice):** `npx tsc -p apps/web/tsconfig.json --noEmit` → clean
(no output). `npx eslint` over the five changed files → 0 errors, 0 findings from
this slice (`ceremony.ts:570`'s `_exportKey` warning is pre-existing and untouched
by this change). Project-wide `nx run @csprng/web:lint` is red for reasons that
predate and sit outside this slice: `.next/**` build artifacts and the untracked
foreign `src/lib/auth/search-pipeline/wasm-parser.integration.spec.ts:54`
module-boundary error.

**Fixture-duplicate deletion confirmed:** the gate-free local `deriveRootKekWrapKek`
(was `unwrap.spec.ts:736-745`) is deleted — `rg -n "function deriveRootKekWrapKek" apps/web/src/lib/crk/unwrap.spec.ts` returns nothing, and the spec now imports
the landed `deriveRootKekWrapKek` from `./ceremony`. Every wrapping key the positive
fixtures build therefore passes the 64-byte R5a gate at `ceremony.ts:665`; the
GREEN run above is only reachable because of it.

**Known residual, out of scope:** `login-unwrap-wiring.spec.ts` still builds
32-byte export-key fixtures at `:236`/`:309`/`:385`. Its three tests still pass
(each expects a throw, and a 32-byte key throws at the R5a gate just as their
tampered/placeholder blobs do), so nothing is red — but the file belongs to the
TKT-255/125i lanes and is named in Risks for that owner to re-shape to 64 B.

**Testing lane re-run (2026-10-11, frontend-testing — independent, cache-bypassed):**

```
$ NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk/(ceremony|unwrap)'
Test Suites: 2 passed, 2 total
Tests:       48 passed, 48 total
```

Exit 0 — identical to the implementer's recorded GREEN (48/48, 2 suites), zero
deviation.

Non-vacuity (same command, plus `--testNamePattern='32-byte export key|consumer-leg unwrap'`):

```
$ NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk/(ceremony|unwrap)' --testNamePattern='32-byte export key|consumer-leg unwrap'
Test Suites: 2 passed, 2 total
Tests:       45 skipped, 3 passed, 48 total
```

Exit 0 — exactly 3 of the 48 match and pass: the AC2 32-byte negative pins
(`unwrap.spec.ts:561` "rejects a 32-byte export key before any fetch (R5a gate is
the only length authority)" — which also proves the gate fires BEFORE the blob
fetch — and `ceremony.spec.ts:531` "rejects a 32-byte export key (64 B is the
only accepted length)") and the AC3 consumer-leg test (`unwrap.spec.ts:579`
"completes a consumer-leg unwrap with no provider material (TKT-257 AC3)"). Both
ACs' discriminating tests RUN and pass — the bar is non-vacuous.

Full web suite (AC5's suite half):

```
$ NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache
Test Suites: 2 failed, 22 passed, 24 total
Tests:       3 failed, 283 passed, 286 total
```

Exit 1 — solely on the 3 named foreign failures. **Diff vs the implementer's
numbers (3 failed / 283 passed / 286 total, 2 failed suites): IDENTICAL, zero
deviation.** Arithmetic vs the 273 passed / 10 failed baseline: 273 + the 7 owned
taken green + the 3 this ticket adds = 283 passed; 10 − 7 = 3 failed. The 3
failures are exactly the three named foreign ones: `login-unwrap-wiring.spec.ts`
"fetchWrappedKeys does not include key material in request body" (`{kind:'fetch'}`
body at `:421` — TKT-255's testing lane) and the 2
`auth/search-pipeline/hf-intent-parser.spec.ts` failures (`:578` timezone-CET,
`:637` price-tier). **Zero new failures. Reported, not fixed — foreign to this
ticket.**

**AC5 verdict (testing lane):** the suite half HOLDS — 283 passed / 3 failed with
exactly the named foreign arithmetic, matching both the implementer's numbers and
the baseline-derived expectation. The box's OTHER half
(`node scripts/gate-doc-integrity.mjs --quiet` exit 0) belongs to devops-qa and is
NOT asserted by this run; the doc-integrity gate stays with that lane as the
pipeline's final gate.

**F1 fix — a half-served provider blob fails closed (2026-10-11, frontend-dev).**
Scoped bar (the AC1-AC4 pass bar, cache-bypassed, after the fix):

```
$ NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk/(ceremony|unwrap)'
Test Suites: 2 passed, 2 total
Tests:       51 passed, 51 total
```

Exit 0 — 51 = the 48 recorded above + the 3 new F1 pins (`unwrap.spec.ts`:
ct-only, nonce-only, and the ordering pin). Non-vacuity (same command, plus
`--testNamePattern='half-served'`): `3 passed, 48 skipped, 51 total` — the three
discriminating tests RUN and pass. RED proof — with the old two-state predicate
semantics temporarily restored as a local probe (restored byte-exact immediately
after, sha256 `c046bf46…`), the same three pins fail:

```
$ NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk/unwrap' -t 'half-served'
  ● loginUnwrap orchestration › fails closed on a half-served provider blob — ciphertext only (nonce empty) (TKT-257 F1)
  ● loginUnwrap orchestration › fails closed on a half-served provider blob — nonce only (ciphertext empty) (TKT-257 F1)
  ● loginUnwrap orchestration › the half-served gate fires before any key material is used (TKT-257 F1 ordering)
Tests:       3 failed, 18 passed, 21 total
```

Full suite (AC5 arithmetic, cache-bypassed):

```
$ NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache
Test Suites: 2 failed, 22 passed, 24 total
Tests:       3 failed, 286 passed, 289 total
```

286 = the 283 recorded above + the 3 new pins; the 3 failures are exactly the
named foreign ones (`login-unwrap-wiring.spec.ts:421` plus the 2
`auth/search-pipeline/hf-intent-parser.spec.ts`). Zero new failures. Static gates:
`npx tsc -p apps/web/tsconfig.json --noEmit` → exit 0, no output; `npx eslint`
over the three touched files → 0 errors, 1 pre-existing warning
(`ceremony.ts:570 '_exportKey' is defined but never used`, outside every hunk of
this change). Concurrency: the staged index for `login/page.tsx` carries ONLY
this slice's hunk (`git apply --cached` of a hand-split patch) — the four foreign
hunks (`stageEnrollmentExportKey` import + call, `console.log('unwrapped:', …)`)
remain unstaged and unabsorbed.

**F1 amendment — presence-on-decoded-shape (2026-10-11, frontend-dev, user-found
finding confirmed by the Supervisor read of `login/page.tsx` and `ceremony.ts`).**
The F1 predicate's `…Served` booleans compared PRESENCE while promising a validity
semantic, and counted RAW base64 chars — a malformed-but-nonempty half (1-char,
whitespace) read "served" and only failed late inside `fromBlob`/AEAD. Amendment:
(1) renamed to presence semantics — `providerCtServed`/`providerNonceServed` →
`providerCtPresent`/`providerNoncePresent` is superseded by the shared
`classifyServedProviderHalves(ctB64, nonceB64)` the login page now CALLS instead
of re-deriving presence, so the two sites cannot drift; `ctServed`/`nonceServed`
inside `ceremony.ts` became the `readServedHalf` tri-state
(`absent | present | malformed`). (2) Tightened presence to the DECODED shape,
identically at both sites through that one predicate: nonce must decode to
exactly 12 B (96-bit GCM nonce), ct to at least 16 B (the GCM tag) — a non-empty
half that fails to decode or decodes to the wrong shape is `malformed` →
`half-served` → the same generic `crk: invalid blob` throw before any key use.
The decode is side-effect-free (`base64ToBytes`, whose throw is caught) and full
byte-level validation (alg, version, wrapKid, AAD, tag) stays downstream in
`fromBlob`/AEAD — noted in the comments. I judged the tightening appropriate for
the mirror because the mirror now delegates to the SAME exported predicate
rather than duplicating the rule, so there is no second implementation to keep
in sync.

Two new pins (`unwrap.spec.ts`, 3 existing F1 pins kept): "fails closed on a
malformed provider half — non-empty but the wrong decoded shape" (4 cases: ct
8 B < the 16 B tag, nonce 8 B, nonce 16 B, undecodable ct — each asserts the
generic throw) and "classifyServedProviderHalves — the predicate the login page
mirrors" (the page's contract, unit-pinned: consumer/provider/half-served/
malformed readings). RED-proven by temporarily relaxing `readServedHalf` to
presence-by-string-length (both pins failed — the malformed one with the late
`provider-kek: unwrap failed`, exactly the failure the tightening removes),
restored byte-exact after (sha256 `c898ed69…`).

```
$ NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk/(ceremony|unwrap)'
Test Suites: 2 passed, 2 total
Tests:       53 passed, 53 total
```

Exit 0 — 53 = the 51 recorded above + the 2 new pins. Non-vacuity
(`--testNamePattern='malformed provider half|predicate the login page'`): `2
passed, 51 skipped, 53 total`. Full suite → `3 failed, 288 passed, 291 total` —
288 = the 286 recorded above + 2 new; the 3 failures are exactly the named
foreign ones, zero new. tsc exit 0; eslint 0 errors (1 pre-existing
`ceremony.ts:570` warning).

**Landing incident (recorded, not rewritten).** While the slice was held, the
Supervisor's TKT-259 renumber commit `cbe78e06` ("docs(tickets): cut TKT-259 ADR-026
KEK_identity reconciliation (renumbered from 258 collision)", `Refs: TKT-259`)
swept this slice's then-staged set (the 5 files) into their commit — the code
landed clean (the four foreign `login/page.tsx` hunks were NOT absorbed: `git show
cbe78e06:…page.tsx | rg stageEnrollmentExportKey|console.log` → no match), but
under TKT-259's subject and footer. History is not rewritten (never amend a
commit that is not HEAD-and-yours); the amendment below lands under
`Refs: TKT-257`, and this row records the misattribution for traceability.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-11 | frontend-testing | Full suite: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache` (+ scoped AC1-AC4 bar, cache-bypassed) | Scoped `--testPathPatterns='src/lib/crk/(ceremony|unwrap)'` → exit 0, `2 passed / 2 total` suites, `48 passed, 48 total` tests; non-vacuity via `--testNamePattern='32-byte export key|consumer-leg unwrap'` → `3 passed, 45 skipped, 48 total` (AC2 negatives + AC3 consumer-leg run). Full suite → exit 1 solely on the 3 named foreign failures: `3 failed, 283 passed, 286 total`, `2 failed, 22 passed, 24 total` suites — identical to the implementer's numbers, 273/10 baseline + 7 owned green + 3 new, zero new. Suite half of AC5 only; doc-integrity (devops-qa) untouched. |
| 2026-10-11 | frontend-qa | Static gate: `npx tsc -p apps/web/tsconfig.json --noEmit` + eslint on the five touched files + project-wide lint review | tsc exit 0, no output. eslint on `ceremony.ts`, `api.ts`, `login/page.tsx`, `unwrap.spec.ts`, `ceremony.spec.ts` → 0 errors, 0 findings from this slice; the single `ceremony.ts:570` `_exportKey` warning is pre-existing (blame `fa7c85a9`, 2026-09-26, outside every diff hunk) and absent under the web config. Project-wide `nx run @csprng/web:lint` is red with 42 problems (25 errors, 17 warnings) exclusively in FOREIGN files — untracked `apps/web/pkg/**` + `apps/web/public/pkg/**` wasm build output, untracked `search-pipeline/wasm-parser.integration.spec.ts:54` module-boundary error, and warnings-only `login-unwrap-wiring.spec.ts` / `wasm-crypto.vectors.spec.ts`; none of this ticket's files appear in that report. Verified, not fixed. Beyond the assigned bar: spec typecheck (specs are excluded from `tsconfig.json` and next/jest SWC typechecks nothing) is clean for `unwrap.spec.ts` and the new `ceremony.spec.ts` tests — all 17 reported errors are foreign or pre-existing; `login/page.tsx` prettier drift is 100% the foreign lane's uncommitted hunks. Diff review: Defect 1 confirmed (deleted assert is the only export-key 32-byte gate in the tree; R5a 64-byte at `ceremony.ts:667` is the sole length authority; `runPostEnrollmentCeremony`'s `length === 0` guard is presence-only and untouched; doc comment corrected). Defect 2 confirmed against the Gateway encoding (`dto.ts:598` `b64` = `''` for absent — no fabrication; salt gate + chain inside the branch; consumer result omits provider fields; provider callers keep the full chain; no production consumer of the now-optional fields). Specs confirmed (gate-free duplicate deleted, fixtures import the landed gate, 32-byte negatives in both specs, gate fires before fetch). Concurrency confirmed (commit `4dbfc8ce` staged 7 slice files only; committed `login/page.tsx` carries zero foreign lines; foreign hunks still uncommitted in the working tree; index clean). **Finding F1 — hold for frontend-dev:** `isProviderLegServed` treats a PARTIALLY-filled provider blob (real ct with empty nonce, or vice versa) as absent, so `loginUnwrap` returns identity-only silently; this contradicts its own doc comment (`ceremony.ts:992-993`), the Decision log row above, and the session record, which all state a half-served blob must reach `fromBlob` and fail closed. No fabricated key material results (not a fail-open), but a truncated payload now skips the chain with no error. Minimal fix area: treat only `undefined` and both-empty as absent so any real byte makes the leg served, mirror the condition in `login/page.tsx`, and add a half-served negative pin. Latent today (the 125i placeholder keeps `deferred`). Full detail in session `## 2026-10-11T12:48:03+08:00 — TKT-257 QA (static)`. |
| 2026-10-11 | Supervisor | F2 amendment gates + landing commit `54aeff2` | Scoped `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk/(ceremony\|unwrap)'` → exit 0, `53 passed, 53 total` (51 recorded + 2 new amendment pins). Full suite → `3 failed, 288 passed, 291 total` — the 3 failures are exactly the named foreign ones (2 × `hf-intent-parser.spec.ts`, 1 × `login-unwrap-wiring.spec.ts:421`), zero new. `npx tsc -p apps/web/tsconfig.json --noEmit` → exit 0. `npx eslint` over `ceremony.ts`, `unwrap.spec.ts`, `login/page.tsx` → 0 errors, 1 pre-existing warning (`ceremony.ts:570` `_exportKey`). Landing commit `54aeff2` (`fix(web): read provider-leg presence from decoded shape via one shared predicate`, `Refs: TKT-257`) staged 4 files: `ceremony.ts`, `unwrap.spec.ts`, ticket, session file — no foreign content (`login/page.tsx` and `wasm-crypto.ts` NOT staged). Doc-integrity gate: FAIL — 2 REGRESSIONs, both foreign (TKT-259 unindexed/orphaned). |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only)** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- The placeholder at `login/page.tsx:165` means login-page `ready` stays
  unreachable after this fix — the deferred banner remains, now for the
  documented 125i reason instead of these two defects. Do not read AC green
  as end-user-ready; the 125i disposition is named in Scope.
- Spec fixtures elsewhere may feed 32-byte export keys
  (`login-unwrap-wiring.spec.ts:236`, `unwrap.spec.ts`) — updating them is
  required, not optional, or the suite keeps asserting the wrong contract.
  Three owned red shapes must be dispositioned together, and each for its
  own reason: `ceremony.spec.ts:303-313/492/518` (via the
  `ceremony.ts:822` `runPostEnrollmentCeremony` site — a
  `ceremony.ts:978` deletion alone leaves them red), `unwrap.spec.ts:657-658`
  (`multiDeviceSync` parity), and the gate-free local duplicate at
  `unwrap.spec.ts:736-745` (fixtures updated without deleting it still
  prove the contract through an unauthenticated copy). The wiring spec's
  own `:421` failure is NOT in this ticket's scope — foreign
  `{kind:'fetch'}` body per TKT-255's testing lane.
- Security review of the consumer-leg shape (a ceremony that legitimately
  returns without provider material): owner security at QA.
- **QA finding F1 (2026-10-11, frontend-qa, verdict CONDITIONAL):** a
  PARTIALLY-filled provider blob (real ct with empty nonce, or the reverse)
  is treated as absent by `isProviderLegServed`, so `loginUnwrap` returns
  `{ rootKEK, kekIdentity, crk }` silently instead of reaching `fromBlob` and
  failing closed — contradicting this function's doc comment
  (`ceremony.ts:992-993`), the implementation Decision-log row above, and the
  implementing session's own rationale ("treating a partial blob … as absent
  would let a truncated payload skip the chain"). No fabricated key material
  results (not a fail-open), and it is latent today because the 125i
  placeholder keeps the login page in `deferred`. Disposition owner:
  frontend-dev, before team-lead close. Minimal fix area: classify only
  `undefined` and both-empty as absent (any real byte ⇒ the leg is served, so
  a partial blob reaches the salt gate → `fromBlob` →
  `provider-kek: unwrap failed`), mirror the condition in `login/page.tsx`'s
  `fetchWrappedBlobs` mapping, and add a half-served negative pin to
  `unwrap.spec.ts`.
- **QA finding F2 / F3 (informational, out of scope):** F2 — `unwrap.spec.ts`
  still carries a second gate-free local duplicate, `deriveProviderKek` at
  `:845-854` (was `:778`), bypassing `provider-kek.ts`'s `assertKey32`
  `crk`/`kekSalt` gates for the provider-leg fixtures; pre-existing and not
  named by this ticket's disposition, so not a TKT-257 regression — import the
  landed function on the file's next touch. F3 — spec files sit in no static
  typecheck (`apps/web/tsconfig.json` excludes `src/**/*.spec.ts`; next/jest
  SWC typechecks nothing); a repo-level `typecheck:spec` target would close it.

## Decision log

| Date | Decision | Reasoning | Rejected alternatives |
| ---- | -------- | --------- | --------------------- |
| 2026-10-11 | Cut TKT-257 as one ticket covering both defects | Both live in `loginUnwrap` and its call sites, same lane (frontend-dev), same close bar; Defect 1 makes the function throw for every caller while Defect 2 excludes consumers structurally — fixing one without the other leaves the function unreachable or consumer-hostile. P1: the committed login unwrap path can never succeed — a live-path correctness defect with no security/data consequence. | Two separate tickets (rejected: one function, one test suite, one close bar — a split adds coordination cost with no independent landability, since AC1 alone is not testable in production without AC2 for consumers). Defer to TKT-125i's AC9 lane (rejected: the placeholder defers cleanly today; these two are hard blockers that must clear for ANY login unwrap, whoever dispositions 125i). Patch `assertKey32` to accept 64 (rejected: two length authorities in one file is the root cause — the R5a gate is the single authority). |
| 2026-10-11 | Apply the 6 PM HOLD fixes and keep `draft`: correct the Background premise, scope the red call sites, split the ACs | Measured at HEAD before editing: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk'` → 8 failed / 133 passed, so the "specs never caught it" premise was FALSE — the suite is live-red. Seven of the eight are owned by this ticket: `ceremony.spec.ts:303-313/492/518` (red via the `runPostEnrollmentCeremony` site at `ceremony.ts:822`, NOT `loginUnwrap`) and `unwrap.spec.ts:368/429/496/658` (via `ceremony.ts:993`), all throwing `crk: invalid exportKey` from the 64-byte gate at `ceremony.ts:665` — the 32-byte fixtures pass the WRONG gate at `ceremony.ts:978` (a 32-byte key is exactly what `assertKey32` accepts) and only fail at the RIGHT gate later, which is why the wrong gate could sit in the API path. The 8th is foreign (`login-unwrap-wiring.spec.ts:421`, `{kind:'fetch'}` body, TKT-255's testing lane). Full suite measured 273 passed / 10 failed = the 7 owned + 3 foreign (`login-unwrap-wiring.spec.ts:421` + 2 `auth/search-pipeline/hf-intent-parser.spec.ts`); the fix takes the owned 7 green (→ ~280 passed / 3 failed), zero new. Scope/Plan/Risks now name all three owned shapes with dispositions: the `:822`-site ceremony fixtures (a `:978` deletion alone leaves them red), the `multiDeviceSync` parity at `unwrap.spec.ts:657-658`, and the gate-free duplicate at `unwrap.spec.ts:736-745`. ACs split into single-outcome boxes AC1–AC5: AC1 pins the exact invocation `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk/(ceremony\|unwrap)'` (RED 7/45 measured) and names the foreign exclusion; AC2 carries the 32-byte rejection; AC3 the consumer leg; AC4 the provider leg + api.ts typing; AC5 the gates-green catch-all with the 7-owned/3-foreign arithmetic. `api.ts` qualified to `apps/web/src/lib/auth/api.ts` (two api.ts files exist). In-file line citations corrected to measured values (`ceremony.ts:979` → `:978`; the providerKekSalt gate `:987-991` → `:985-990`; the provider chain `:1024-1038` → `:1023-1037`). | Keep the "specs never caught it" premise (rejected: measured 8 failed / 133 passed contradicts it); delete the `ceremony.ts:978` gate without updating fixtures (rejected: `ceremony.spec.ts:303-313/492/518` stay red via the `:822` site — the 64-byte fixture update is required); update fixtures but keep the `unwrap.spec.ts:736-745` duplicate (rejected: the suite would prove the contract through an unauthenticated copy); one compound AC1 (rejected: the bar was unnamed and unachievable); touch the README index row (rejected: PM-owned mirror; row 387 already reads draft + P1, consistent with the kept draft). |
| 2026-10-11 | PROMOTED draft→open: HOLD fixed with measured baselines, PM re-review PROMOTE | The PM's six HOLD fixes landed in `39867c81` (measured HEAD baselines recorded in the Background and the AC pass bars, all three owned red shapes scoped with dispositions, ACs split to single outcomes AC1-AC5, `api.ts` qualified to `apps/web/src/lib/auth/api.ts`), leaving zero residuals; the PM re-review returned PROMOTE. The scoped RED baseline was re-measured at HEAD before promotion — `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk/(ceremony\|unwrap)'` → 7 failed / 38 passed / 45 total, exactly the seven owned call sites, with the eighth failure (`login-unwrap-wiring.spec.ts:421`) correctly excluded by that pattern as foreign per TKT-255 — so AC1's RED bar is reproducible on demand. The scoped command is the promotion gate here because it is the AC1 pass bar and it fails only on owned shapes. | Keep `draft` pending implementation (rejected: no residual remains and a measured, reproducible RED bar is the whole point of the HOLD). Open one ticket per defect (rejected: already settled in the cut decision; the re-review did not reopen it). |
| 2026-10-11 | Implement both defects: one length authority + a presence-gated provider leg | Defect 1: `assertKey32('exportKey', \u2026)` deleted from `loginUnwrap` and nothing else — `deriveRootKekWrapKek`'s 64-byte R5a gate (`ceremony.ts:665`) is now the only length check on the API path, proven by two negative pins (a 32-byte key still throws, and it throws before `fetchWrappedBlobs` runs). `runPostEnrollmentCeremony`'s non-empty guard was left in place: it asserts presence, not length, and its zero-seal negative test owns it. Defect 2: presence is decided by the SERVED SHAPE — `isProviderLegServed(blob.wrappedProviderPrivkey)` is true only when the blob carries real ciphertext AND nonce bytes, matching the Gateway's `''`-for-absent encoding (TKT-125o) — and the `providerKekSalt` gate plus the whole provider chain live inside that branch, so a consumer caller needs no salt at all and `LoginUnwrapResult.providerKek`/`.providerPrivkey` became optional (`rtc/establish.ts` consumes only `['crk']`, so nothing downstream broke). A half-served blob (ct without nonce, or vice versa) is NOT treated as absent: it still reaches `fromBlob` and fails closed, so the gate cannot be tricked by a partial payload. Both the served `''` shape and the omitted-field shape are covered by the consumer-leg test. | Make `providerKekSalt` carry the presence decision (rejected: the salt is provider-leg material the consumer never receives, so it cannot be the signal that the leg exists — the served blob is); keep the 32-byte `providerKekSalt` assert and simply skip it when the salt is absent (rejected: that would still throw for a consumer caller that passes a zero-length salt — the decoded `''` — which is exactly the reported bug); keep `providerKek`/`providerPrivkey` required and return empty zero-byte arrays (rejected: a fabricated all-zero key in memory is the same anti-pattern as the fabricated blob this ticket removes). |
| 2026-10-11 | Fix QA finding F1: three-state provider-leg classification; a half-served blob fails closed before any key use | QA (`3cda211`, verdict CONDITIONAL) and security both flagged that `isProviderLegServed` required real ct AND nonce, so a provider blob with exactly ONE half present (real ct + empty nonce, or the reverse) returned false → `loginUnwrap` silently returned the consumer shape `{ rootKEK, kekIdentity, crk }` (no throw) — contradicting the row above ("it still reaches `fromBlob` and fails closed") and the doc comment, and hiding a server anomaly from a provider-leg caller. Not a fail-open into fabrication (it yields LESS material), but a silent drop. Fix: `isProviderLegServed` is REPLACED by `classifyProviderLeg`, a three-state classifier — absent (`undefined`) or both-empty (`''`,`''`) → `consumer` (the leg is skipped, as before); both halves real → `provider`; exactly one half real, or a malformed non-string half → `half-served`, which throws the generic `crk: invalid blob` (house style) in `loginUnwrap` BEFORE any key material is derived or used — the classification runs immediately after `fetchWrappedBlobs`, ahead of the identity chain. `login/page.tsx`'s `fetchWrappedBlobs` mapping mirrors the same condition so a half-served served blob surfaces as the same `deferred` (the page's existing catch) instead of being dropped into the consumer shape. The `ceremony.ts` doc comment above `classifyProviderLeg` was rewritten to the three-state truth. Three new `unwrap.spec.ts` pins cover it (ct-only, nonce-only, plus an ordering pin proving the gate fires before any unwrap — the fetch runs exactly once, then the ceremony fails closed), and all three were RED-proven by temporarily restoring the old predicate semantics (3 failed under the probe, 3 green after byte-exact restore). | Route the partial blob into the salt gate and `fromBlob` as QA's minimal fix area suggested, surfacing `crk: invalid provider_kek_salt` or `provider-kek: unwrap failed` (rejected: the message then depends on the caller ALSO passing a salt — a provider caller with a valid salt hits the salt gate's message and a saltless one the same gate's, so one anomaly yields two shapes and the weaker one is a salt complaint, not a blob anomaly; one deterministic pre-key-use throw cannot be bypassed by a later gate's configuration). Keep the two-state predicate widened to "any real byte ⇒ served" (rejected: that routes a truncated blob into AEAD unwrap of a half-formed input — fail-closed only by accident of the crypto, and a non-string half still slips through as absent). Throw only after the identity chain (rejected: "before any key use" is the point — the half-served blob is rejected before `deriveRootKekWrapKek`'s output is spent on any unwrap). |
| 2026-10-11 | HOLD the F1 commit: two foreign blockers, neither reachable from this lane; `login/page.tsx` hunk staged alone, never absorbing the concurrent lane's uncommitted hunks | The F1 slice is complete and green (scoped 51/51, full 286/3-foreign, tsc 0) but two blockers outside this lane's scope hold the commit. (1) `gate-ticket-uniqueness.mjs` (pre-commit, shared) exits 1 on a FOREIGN duplicate: `TKT-258` is carried by two files (`TKT-258-draft-ticket-preflight-agent-clause.md`, committed, plus the concurrent lane's untracked `TKT-258-adr026-kekidentity-reconciliation.md`) — no ticket file of this slice is involved. (2) `login/page.tsx` carries four foreign uncommitted hunks (`stageEnrollmentExportKey` import + call, `const unwrapped = await loginUnwrap(`, `console.log('unwrapped:', …)`), and lint-staged 17.4.1's `updateIndex` runs `git add` on every matched stage file from the WORKING TREE — so committing this partially-staged file through the shared pre-commit hook absorbs those foreign hunks into the commit (MEASURED: a first commit attempt did exactly that; the index was restored with `git restore --staged`, the foreign bytes were restored in the worktree byte-for-byte — `diff` of the two 5-hunk diffs is identical — and the hunk was re-staged alone via a hand-split `git apply --cached` patch). Per the concurrency protocol the foreign hunks are never reverted, staged, or absorbed, so the file's hunk commits only once its foreign owner lands theirs. First attempt's commit subject: `fix(web): half-served provider blob fails closed before any key use`, `Refs: TKT-257`. | `--no-verify` past the hook (rejected: skips commitlint and every gate, leaves no machine record — exactly the escape the TKT-219b protocol names as unacceptable). Stage `login/page.tsx` whole and let lint-staged absorb the foreign hunks (rejected: committing another lane's uncommitted scope is a hard rule; the hunks are untracked-by-their-owner work-in-flight). `git checkout --`/`git restore` the foreign hunks out of the worktree to make the commit clean (rejected: forbidden destructive reach into another lane's work; also racy — the owner may write between my restore and their next edit). Delete or rename the foreign TKT-258 file to clear the gate (rejected: another lane's ticket, not mine to dispose of). |
| 2026-10-11 | Hold RESOLVED by the Supervisor's TKT-259 renumber; the held slice landed inside their commit `cbe78e06` — misattribution recorded, history untouched | The Supervisor resolved the TKT-258 collision by renumbering their ticket to TKT-259 (`cbe78e06`, gate PASS after). That commit swept this slice's staged set (the 5 files) into their `docs(tickets)` commit — the code landed CLEAN (verified: `git show cbe78e06:apps/web/src/app/auth/login/page.tsx` carries this slice's hunk and NONE of the four foreign hunks; lint-staged's hide/restore behaved correctly on that run, unlike the earlier failed attempt), so no foreign scope was committed and no revert was needed. The cost is attribution: the F1 fix is recorded under TKT-259's subject and `Refs: TKT-259`. Per the protocol history is not rewritten — a commit that is not HEAD-and-yours is never amended — so the misattribution is disclosed here and the amendment below lands under `Refs: TKT-257`. The lint-staged absorption hazard observed during the failed attempt remains a live lesson: a partially-staged `.ts` file can have its unstaged content pulled into a commit, so every landing below re-verifies `git diff --cached` line-by-line immediately before committing. | Amend/rebase `cbe78e06` to re-attribute the swept files (rejected: history rewrite of another lane's HEAD commit is forbidden even though it is HEAD; the misattribution is a traceability cost, not a correctness one, and disclosure is the sanctioned remedy). Hold the amendment work too, waiting to batch it with a corrected commit (rejected: the hold was already over — the gate passes and the slice must land on its own initiative, not wait for a hypothetical re-attribution). |
| 2026-10-11 | AMENDMENT (user-found, Supervisor-verified): presence read from the DECODED shape through one shared predicate the login page calls | The user found that `providerCtServed`/`providerNonceServed` were booleans whose `!==` compared PRESENCE while the names promised a validity semantic — and that the presence test counted RAW base64 string chars, so a malformed-but-nonempty half (1-char, whitespace) read "served" and only failed later inside `fromBlob`/AEAD (fail-closed but late). QA noted the same (F2), security's F1 condition named it. A length-vs-length comparison would be nonsense (a sealed ct is 48 B → 64 b64 chars, a 12 B nonce → 16 b64 chars, never equal), so the fix is not a comparison change but a semantic one: (1) presence is now read from the DECODED bytes — nonce exactly 12 B, ct at least the 16 B GCM tag — with the `…Served` booleans gone; (2) `ceremony.ts` and `login/page.tsx` now share ONE predicate, the exported `classifyServedProviderHalves(ctB64, nonceB64)`, which the page's mapping calls instead of re-deriving presence, so the mirror cannot drift again — the rename-only mirror the amendment allowed as a fallback was rejected in favour of delegation because two implementations of the same presence rule is exactly the shape that produced the misreading; (3) a non-empty half that fails to decode or decodes to the wrong shape is `malformed` → the same `half-served` throw, before any key use. The decode is side-effect-free (`base64ToBytes`, throw caught); full validation (alg, version, wrapKid, AAD, tag) stays in `fromBlob`/AEAD, as the comments now state. | Keep the raw-char presence test and only rename the booleans (rejected: renames the misreading away but leaves the late-failure shape the user finding named; the decode check is two lines and side-effect-free). Duplicate the tightened rule inline in `login/page.tsx` instead of exporting a predicate (rejected: two copies of the presence rule is the defect pattern this amendment exists to close — delegation makes the page's contract the ceremony's, unit-pinned in `unwrap.spec.ts`). Decode and fully validate the ct/nonce (AAD, tag) in the classifier (rejected: not cheap or side-effect-free, and duplicates `fromBlob`/AEAD's job — the classifier decides PRESENCE only). |
