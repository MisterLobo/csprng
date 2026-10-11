# Ticket: TKT-257 — loginUnwrap rejects real export keys (32-vs-64) and fixates provider blobs

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend
- **Status:** draft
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
`assertKey32('exportKey', input.exportKey)` (`ceremony.ts:979`), which throws
`crk: invalid exportKey` for every real key **before the fetch runs**. The
specs never caught it because they feed 32-byte fixtures
(`unwrap.spec.ts:369` `seqBytes(0x0b, 32)`, the `login-unwrap-wiring.spec.ts`
suite likewise) — the tests encode the wrong assumption. Net effect: the
production login unwrap path is dead code for every caller; the `deferred`
state the login page shows is this throw, not the documented 404 miss.

**Defect 2 — provider chain mandatory, consumers structurally excluded.**
`loginUnwrap:1024-1038` unconditionally derives `providerKek` from
`crk + providerKekSalt` and unwraps `wrappedProviderPrivkey`, and the
32-byte `providerKekSalt` gate at `:987-991` throws first for any consumer:
the gateway maps the consumer leg's empty 6-8 to absent (TKT-125o AC6), the
web decodes `''` to zero bytes, and the gate rejects it. The served
contract and the client disagree at the type level too:
`api.ts:134-136` types `wrapped_privkey` / `wrapped_privkey_nonce` /
`kek_salt` as REQUIRED strings while the same interface carries 9-11 as
optional with documented `''`-until-ready semantics — the 6-8 fields never
received the same treatment in the 125o reopen.

## Scope

- In scope:
  - One length authority for the export key in `loginUnwrap`: remove the
    contradictory local 32-byte assert and let the landed R5a 64-byte gate
    (`ceremony.ts:665`) govern, with the input doc corrected; specs updated
    to real 64-byte keys plus a negative pinning the 32-byte rejection.
  - Consumer-leg unwrap: provider blob + salt presence-gated; a caller
    without 6-8 receives rootKEK/KEK_identity/CRK (own-data when wrapped);
    `LoginUnwrapResult` provider fields become optional; `api.ts` 6-8 typed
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
   at `ceremony.ts:979`, keep `deriveRootKekWrapKek`'s 64-byte gate as the
   single check, correct the `LoginUnwrapInput.exportKey` doc comment.
2. **Consumer-leg unwrap:** presence-gate the provider chain
   (`:1024-1038`) and the `providerKekSalt` gate (`:987-991`); optional
   provider fields on `LoginUnwrapResult`; `api.ts` 6-8 optional with
   semantics doc; login-page mapping consumer-clean.
3. **Specs:** update fixtures to the real 64-byte export key; add negatives
   (32-byte rejection; consumer-leg completeness WITHOUT provider
   material). RED/GREEN proven on the ceremony spec.
4. **QA gate (owner: testing + QA agents):** ceremony + unwrap +
   login-unwrap-wiring specs, full web suite vs baseline; record in
   `## Audit`.
5. **Lead close-out (owner: team lead):** verify 100% ACs ticked, all
   commits landed, QA green cited from `## Audit`; record the close verdict
   + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Acceptance criteria

- [ ] **AC1** — `loginUnwrap` accepts a real 64-byte export key and unwraps
  a sealed bundle end-to-end (RED/GREEN: 32-byte fixtures updated, the
  64-byte path passes, a 32-byte key is still rejected). Pass bar: the
  ceremony/unwrap spec suite exits 0 under the repo's pinned web test
  command, with the 64-byte success case and the 32-byte rejection both
  present and green.
- [ ] **AC2** — a consumer-leg unwrap completes without provider material:
  sealed 1-5 + empty 6-8 returns rootKEK/KEK_identity/CRK with no provider
  fields and no throw (RED/GREEN: the consumer case fails pre-fix with
  `crk: invalid provider_kek_salt`). Pass bar: the new consumer-leg test
  green under the same command.
- [ ] **AC3** — no contract regression: provider callers with sealed 6-8
  still recover the full provider chain, and the server-facing
  `api.ts`/`WrappedKeysResponse` typing matches the served contract (6-8
  optional). Pass bar: provider-leg test green + full suite vs baseline
  with only the known foreign failures.
- [ ] **AC4** — gates green: full web suite vs the 273 passed / 10
  pre-existing baseline and `node scripts/gate-doc-integrity.mjs --quiet`
  exit 0.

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
  (`login-unwrap-wiring.spec.ts`, `unwrap.spec.ts`) — updating them is
  required, not optional, or the suite keeps asserting the wrong contract.
- Security review of the consumer-leg shape (a ceremony that legitimately
  returns without provider material): owner security at QA.

## Decision log

| Date | Decision | Reasoning | Rejected alternatives |
| ---- | -------- | --------- | --------------------- |
| 2026-10-11 | Cut TKT-257 as one ticket covering both defects | Both live in `loginUnwrap` and its call sites, same lane (frontend-dev), same close bar; Defect 1 makes the function throw for every caller while Defect 2 excludes consumers structurally — fixing one without the other leaves the function unreachable or consumer-hostile. P1: the committed login unwrap path can never succeed — a live-path correctness defect with no security/data consequence. | Two separate tickets (rejected: one function, one test suite, one close bar — a split adds coordination cost with no independent landability, since AC1 alone is not testable in production without AC2 for consumers). Defer to TKT-125i's AC9 lane (rejected: the placeholder defers cleanly today; these two are hard blockers that must clear for ANY login unwrap, whoever dispositions 125i). Patch `assertKey32` to accept 64 (rejected: two length authorities in one file is the root cause — the R5a gate is the single authority). |
