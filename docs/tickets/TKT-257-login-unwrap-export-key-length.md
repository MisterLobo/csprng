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

- [ ] **AC1** — `loginUnwrap` accepts a real 64-byte export key and unwraps
  a sealed bundle end-to-end. Pass bar: `NX_CLOUD=false npx nx run
  @csprng/web:test --skip-nx-cache
  --testPathPatterns='src/lib/crk/(ceremony|unwrap)'` exits 0 with the
  64-byte success case green — RED first: that exact command fails 7 / 45
  at HEAD with `crk: invalid exportKey` (measured). Named foreign
  exclusion from this bar: `login-unwrap-wiring.spec.ts:421`
  (`{kind:'fetch'}` body, foreign per TKT-255's testing lane).
- [ ] **AC2** — a 32-byte export key is still rejected: deleting the wrong
  gate (`ceremony.ts:978`) does not weaken length enforcement — the R5a
  64-byte gate (`ceremony.ts:665`) stays the single authority and a
  32-byte key throws `crk: invalid exportKey`. Pass bar: the negative pin
  green under the AC1 command.
- [ ] **AC3** — a consumer-leg unwrap completes without provider material:
  sealed 1-5 + empty 6-8 returns rootKEK/KEK_identity/CRK with no provider
  fields and no throw (RED/GREEN: the consumer case fails pre-fix with
  `crk: invalid provider_kek_salt`). Pass bar: the new consumer-leg test
  green under the AC1 command.
- [ ] **AC4** — no contract regression: provider callers with sealed 6-8
  still recover the full provider chain, and the server-facing
  `apps/web/src/lib/auth/api.ts`/`WrappedKeysResponse` typing matches the
  served contract (6-8 optional). Pass bar: provider-leg test green under
  the AC1 command.
- [ ] **AC5** — gates green: full web suite `NX_CLOUD=false npx nx run
  @csprng/web:test --skip-nx-cache` vs the measured 273 passed / 10
  failed baseline (the TKT-255 close measurement: "273 passed / 10
  failed = baseline + exactly the 4 new tests, zero new"). Of those 10,
  **7 are OWNED by this ticket** and go green with the fix → ~280 passed
  / 3 failed (plus any tests this ticket adds); the 3 foreign are
  `login-unwrap-wiring.spec.ts:421` and the 2
  `auth/search-pipeline/hf-intent-parser.spec.ts` failures. Zero new
  failures. And `node scripts/gate-doc-integrity.mjs --quiet` exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

<Commands run and their outcomes — filled by the implementing lanes.>

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary> |
| <YYYY-MM-DD> | <qa agent> | Static gate: lint + typecheck | <exit 0, no findings> |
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

## Decision log

| Date | Decision | Reasoning | Rejected alternatives |
| ---- | -------- | --------- | --------------------- |
| 2026-10-11 | Cut TKT-257 as one ticket covering both defects | Both live in `loginUnwrap` and its call sites, same lane (frontend-dev), same close bar; Defect 1 makes the function throw for every caller while Defect 2 excludes consumers structurally — fixing one without the other leaves the function unreachable or consumer-hostile. P1: the committed login unwrap path can never succeed — a live-path correctness defect with no security/data consequence. | Two separate tickets (rejected: one function, one test suite, one close bar — a split adds coordination cost with no independent landability, since AC1 alone is not testable in production without AC2 for consumers). Defer to TKT-125i's AC9 lane (rejected: the placeholder defers cleanly today; these two are hard blockers that must clear for ANY login unwrap, whoever dispositions 125i). Patch `assertKey32` to accept 64 (rejected: two length authorities in one file is the root cause — the R5a gate is the single authority). |
| 2026-10-11 | Apply the 6 PM HOLD fixes and keep `draft`: correct the Background premise, scope the red call sites, split the ACs | Measured at HEAD before editing: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk'` → 8 failed / 133 passed, so the "specs never caught it" premise was FALSE — the suite is live-red. Seven of the eight are owned by this ticket: `ceremony.spec.ts:303-313/492/518` (red via the `runPostEnrollmentCeremony` site at `ceremony.ts:822`, NOT `loginUnwrap`) and `unwrap.spec.ts:368/429/496/658` (via `ceremony.ts:993`), all throwing `crk: invalid exportKey` from the 64-byte gate at `ceremony.ts:665` — the 32-byte fixtures pass the WRONG gate at `ceremony.ts:978` (a 32-byte key is exactly what `assertKey32` accepts) and only fail at the RIGHT gate later, which is why the wrong gate could sit in the API path. The 8th is foreign (`login-unwrap-wiring.spec.ts:421`, `{kind:'fetch'}` body, TKT-255's testing lane). Full suite measured 273 passed / 10 failed = the 7 owned + 3 foreign (`login-unwrap-wiring.spec.ts:421` + 2 `auth/search-pipeline/hf-intent-parser.spec.ts`); the fix takes the owned 7 green (→ ~280 passed / 3 failed), zero new. Scope/Plan/Risks now name all three owned shapes with dispositions: the `:822`-site ceremony fixtures (a `:978` deletion alone leaves them red), the `multiDeviceSync` parity at `unwrap.spec.ts:657-658`, and the gate-free duplicate at `unwrap.spec.ts:736-745`. ACs split into single-outcome boxes AC1–AC5: AC1 pins the exact invocation `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk/(ceremony\|unwrap)'` (RED 7/45 measured) and names the foreign exclusion; AC2 carries the 32-byte rejection; AC3 the consumer leg; AC4 the provider leg + api.ts typing; AC5 the gates-green catch-all with the 7-owned/3-foreign arithmetic. `api.ts` qualified to `apps/web/src/lib/auth/api.ts` (two api.ts files exist). In-file line citations corrected to measured values (`ceremony.ts:979` → `:978`; the providerKekSalt gate `:987-991` → `:985-990`; the provider chain `:1024-1038` → `:1023-1037`). | Keep the "specs never caught it" premise (rejected: measured 8 failed / 133 passed contradicts it); delete the `ceremony.ts:978` gate without updating fixtures (rejected: `ceremony.spec.ts:303-313/492/518` stay red via the `:822` site — the 64-byte fixture update is required); update fixtures but keep the `unwrap.spec.ts:736-745` duplicate (rejected: the suite would prove the contract through an unauthenticated copy); one compound AC1 (rejected: the bar was unnamed and unachievable); touch the README index row (rejected: PM-owned mirror; row 387 already reads draft + P1, consistent with the kept draft). |
| 2026-10-11 | PROMOTED draft→open: HOLD fixed with measured baselines, PM re-review PROMOTE | The PM's six HOLD fixes landed in `39867c81` (measured HEAD baselines recorded in the Background and the AC pass bars, all three owned red shapes scoped with dispositions, ACs split to single outcomes AC1-AC5, `api.ts` qualified to `apps/web/src/lib/auth/api.ts`), leaving zero residuals; the PM re-review returned PROMOTE. The scoped RED baseline was re-measured at HEAD before promotion — `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/crk/(ceremony\|unwrap)'` → 7 failed / 38 passed / 45 total, exactly the seven owned call sites, with the eighth failure (`login-unwrap-wiring.spec.ts:421`) correctly excluded by that pattern as foreign per TKT-255 — so AC1's RED bar is reproducible on demand. The scoped command is the promotion gate here because it is the AC1 pass bar and it fails only on owned shapes. | Keep `draft` pending implementation (rejected: no residual remains and a measured, reproducible RED bar is the whole point of the HOLD). Open one ticket per defect (rejected: already settled in the cut decision; the re-review did not reopen it). |
