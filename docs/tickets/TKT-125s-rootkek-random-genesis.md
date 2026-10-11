# Ticket: TKT-125s — rootKEK random genesis (replace the placeholder zeros at birth)

- **Type:** feature
- **Priority:** P1
- **Tags:** crypto, frontend
- **Status:** draft
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** project-manager (author/cutter)
- **Created:** 2026-10-12
- **Linked sessions:** `docs/sessions/2026-10-12.md`
- **Parent:** `TKT-125-l1-client-root-key-booking-pii.md`
- **Refs:** TKT-125l (client ceremony write wiring — landed the call site this ticket changes), TKT-125i (login unwrap wiring — the other side of the round trip), TKT-125r (KEK_identity leg storage/transport — the ceremony consumer this rides behind), TKT-261 (ceremony wrap sub-mismatch fix — the ctx binding the round-trip must respect), TKT-226 (S5.1/S5.2 own-data pins — the purpose tokens the wrap consumes), ADR-026 (R2 wrap-not-derive ruling `:233`, R5a construction shape `:240`), ADR-017 (auth constructions — the still-open KSF/export-key params)

## Goal

The birth ceremony generates a **fresh random 32-byte `rootKEK`** from the crypto backend and wraps THAT, instead of passing an all-zeros placeholder. After this ticket, `wrapped_rootkek` stored at birth is the wrap of a real per-birth secret: `rootKek = backend.random32()` is generated once at onboarding, never persisted in plaintext (only its wrap travels, per ADR-026 R2), and the zeros placeholder is deleted outright rather than commented around.

## Background / context

The wrap machinery is already landed; only the genesis value is fake.

- `apps/web/src/lib/auth/post-join-ceremony.ts:47` declares `const PLACEHOLDER_ROOT_KEK = new Uint8Array(32)` — thirty-two zero bytes — and passes it as the third argument to `runPostEnrollmentCeremony` at `:167` (call site spans `:164-170`). The doc comment above it (`:36-46`) explains the substitution: the OPAQUE-export → `rootKEK` construction is unpinned, so the caller passes a placeholder and the server stores the resulting wrap opaquely.
- The unwrap side derives the SAME wrapping key and unwraps `wrapped_rootkek` under it — `loginUnwrap` at `apps/web/src/lib/crk/ceremony.ts:1179-1188` → `unwrapRootKek` at `:872`. So the zeros round-trip today **only because zeros are reproducible on both sides**, which is precisely the property a real genesis loses. That asymmetry is the risk this ticket is buying down, not introducing.
- ADR-026 (accepted) R2 ruling (`docs/adr/ADR-026-recording-key-hierarchy.md:233`): "**rootKEK is WRAPPED, never derived. There is no KDF over the hierarchy root.**" `docs/architecture/key-hierarchy-auth.md:22` states the genesis property this ticket implements: "Secure random bytes, created once at onboarding", account-scoped, account-lifetime. `ADR-026:420` (accepted delta (B) B1) further pins the length requirement: `rootKEK` is 256-bit — `random32()` is exactly that.
- `deriveRootKekFromOpaqueExport` (`ceremony.ts:591`) stays as the uncalled fail-closed stub throwing `CRK_ROOTKEK_UNPINNED`. Its name encodes the superseded "derive rootKEK" wording (TKT-125:215 already superseded it; R2 says WRAP), but the stub is still the correct guard for the R5b (PRF arm) and R5c (recovery arm) unlock paths, which this ticket does not touch.

**Why this is decidable without an ADR.** R2 already rules the construction: random bytes at onboarding, wrapped not derived. The only thing the placeholder ever stood in for was the value itself — a CSPRNG draw, which is the one input the R5a shape (`ADR-026:240`) leaves free. No pinned value changes, so no ADR delta is owed.

## Scope

- In scope:
  - `apps/web/src/lib/auth/post-join-ceremony.ts`: generate `const rootKek = backend.random32()` on the birth path (alongside the existing salt draw at `:162`, from the same already-loaded backend at `:157`) and pass it to `runPostEnrollmentCeremony` in place of `PLACEHOLDER_ROOT_KEK`
  - Delete the `PLACEHOLDER_ROOT_KEK` constant (`:47`) and its doc comment (`:36-46`)
  - Correct the two "best-effort until the rootKEK pin lands" comments — the module header at `:13-18` ("`PLACEHOLDER_ROOT_KEK` below is why") and the catch block at `:211-213` — since the write is now meaningful and the deferral is about the *store write*, not about the key being fake
  - Specs: a birth-path spec pinning `backend.random32` is consumed for the rootKEK, and a round-trip spec through the real WASM backend
- Out of scope / non-goals:
  - The R5b (PRF arm) and R5c (recovery arm) unlock constructions — `deriveRootKekFromOpaqueExport` stays an uncalled fail-closed stub for them
  - The R4 scope-binding question (`ADR-026:237`, owner TKT-189 / ADR-017, review expiry 2026-10-12) — this ticket changes the genesis VALUE, not the AAD scope binding
  - KSF-param coupling and the OPAQUE export-key derivation (the R5a bytes, owner ADR-017 §2) — untouched
  - Anything below `rootKEK` in the hierarchy (KEK_identity, CRK) — unchanged, already random at birth

## Plan

1. **Genesis draw** (`frontend-dev`): in `runPostJoinCeremonyAndStore`, after the backend load at `:157`, draw `const rootKek = backend.random32()` and pass it as the third argument to `runPostEnrollmentCeremony` (`:164-170`). Keep the existing salt draw at `:162` and its ordering discipline — one `random32` call per value, never a reused draw.
2. **Delete the placeholder** (`frontend-dev`): remove the constant at `:47` and its comment block at `:36-46`. No `@deprecated` marker, no aliasing — the constant has exactly one consumer.
3. **Comment corrections** (`frontend-dev`): rewrite the module header clause `:13-18` and the catch-block clause `:211-213` so they describe the real deferral (the store write is best-effort because the ceremony runs on a live surface), not a fake-key caveat.
4. **Specs** (`frontend-dev`): (a) a birth-path spec asserting the ceremony receives a backend-drawn rootKEK, never zeros; (b) a round-trip spec through the REAL WASM backend with a FIXED export key on both sides — birth wrap of the random rootKEK under the export-derived KEK, then `loginUnwrap`'s derivation of the same KEK from the login export key + salt, unwrapping to the byte-equal random rootKEK. The fixed export key must be 64 bytes (the R5a length gate at `deriveRootKekWrapKek`, `ceremony.ts:689`) and distinct from any zeros assumption.
5. **Session log** (`frontend-dev`): append a section to `docs/sessions/2026-10-12.md` naming TKT-125s, the change, and the verification evidence (per TKT-222 the Supervisor's dispatch brief names the slice's session section; this lane writes its own).
6. **QA gate** (owner: testing + QA agents): run the post-join-ceremony suite and the login/crk suites with the scoped nx jest targets, plus `npx tsc --noEmit -p apps/web/tsconfig.json` and eslint on the touched files; record results in `## Audit`. The known-foreign failure set is named in AC3 and is not a regression bar.
7. **Lead close-out** (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-12 | Cut this as TKT-125s and implement random genesis at birth, deleting the placeholder outright | User directive 2026-10-12 ("the placeholder-zeros need to be replaced"). ADR-026 R2 (`:233`) already rules the construction — `rootKEK` is WRAPPED, never derived, and `key-hierarchy-auth.md:22` states "Secure random bytes, created once at onboarding" — so genesis is DECIDABLE from accepted files and needs no new ADR. The wrap machinery is already landed on both sides (`deriveRootKekWrapKek` `ceremony.ts:672`, `wrapRootKek` `:700`, `loginUnwrap` `:1179` → `unwrapRootKek` `:872`), so the zeros only ever stood in for the genesis value; nothing else is missing. `ADR-026:420` (B1) pins the length at 256-bit, which `random32()` delivers exactly. | Derive rootKEK from the OPAQUE export key (rejected: R2 forbids a KDF over the hierarchy root, and `deriveRootKekFromOpaqueExport` stays fail-closed for the unpinned R5b/R5c arms). Keep the placeholder and gate on the R5a ratification (rejected: the R5a shape is already implemented and landed; gating genesis on an ADR-017 §2 review of export-key params would strand a decidable value change indefinitely, the same trap the placeholder comment at `post-join-ceremony.ts:44-45` describes). Open a new ADR for the genesis (rejected: no pinned value changes — R2 + B1 already cover both the construction and the length, so an ADR delta would be a no-op edit to an accepted ADR). Fold into TKT-125r (rejected: 125r owns the KEK_identity storage/transport leg and its AC4/AC5 set is already ticked and QA'd; this is a one-value change on the birth path with its own round-trip proof). |

## Acceptance criteria

- [ ] **AC1** — the birth ceremony generates a fresh random rootKEK: `grep -rn 'PLACEHOLDER_ROOT_KEK' apps/web/src` returns NO matches (exit 1 from grep — the constant and its comment are gone, not renamed), AND the birth-path spec `apps/web/src/lib/auth/post-join-ceremony.spec.ts` pins that `backend.random32` is consumed for the rootKEK: the ceremony mock's captured third argument is byte-equal to the value the fake backend's `random32` returns on the rootKEK draw, and the assertion distinguishes the rootKEK draw from the salt draw (both go through `random32` today). Pass bar: `npx nx run @csprng/web:test --testPathPatterns='src/lib/auth/post-join-ceremony'` (repo root) exits 0 with the new rootKEK-consumption case running and passing, AND the same command is RED when the module is reverted to passing a zeros constant.
- [ ] **AC2** — round-trip of a REAL random rootKEK: a spec through the REAL WASM backend (the `parser/pkg-crypto-node` module loaded via `__setCryptoWasmImporterForTests`, the `unwrap.spec.ts:76-83` / `login-unwrap-wiring.spec.ts:73-80` pattern) with a FIXED 64-byte export key on BOTH sides and a fixed 32-byte salt, asserts: (a) birth — `runPostEnrollmentCeremony(backend, fixedExportKey, <backend-drawn random rootKEK>, ctx, fixedSalt)` produces a `wrappedRootKek` blob in the staged handoff; (b) login — `loginUnwrap` (`ceremony.ts:1167`) derives the same wrapping key from the login export key + the same salt and unwraps that blob; (c) the unwrapped rootKEK is byte-equal to the random rootKEK drawn at birth (`expect(result.rootKEK).toEqual(drawnRootKek)`), and (d) that drawn rootKEK is NOT all-zeros (`expect(drawnRootKek.some(b => b !== 0)).toBe(true)`) — so the proof cannot pass on a reproducible-zeros accident. Pass bar: `npx nx run @csprng/web:test --testPathPatterns='src/lib/crk/unwrap'` (or the spec file hosting the case) exits 0.
- [ ] **AC3** — no regression: `npx nx run @csprng/web:test --skip-nx-cache` (repo root) stays at or above its current green count with the failure set EXACTLY the known-foreign one — `apps/web/src/lib/crk/login-unwrap-wiring.spec.ts:503` (TKT-257 lane fetch-body dirt: `expect(body).toBeUndefined()` receives `{"kind":"fetch"}`) and the 2 `apps/web/src/lib/auth/search-pipeline/hf-intent-parser.spec.ts` failures (CET timezone `:578`, price tier `:637`) — i.e. 307 passed / 3 failed per the TKT-125r full-suite baseline, with zero NEW failures and no new failing file. Both foreign files are untouched by this ticket (`git diff HEAD --stat` on both paths is empty).
- [ ] **AC4** — static gates: `npx tsc --noEmit -p apps/web/tsconfig.json` exits 0 with zero errors, AND `npx eslint apps/web/src/lib/auth/post-join-ceremony.ts apps/web/src/lib/auth/post-join-ceremony.spec.ts <any new spec file>` exits 0 (project-wide `npx nx run @csprng/web:lint` still fails on pre-existing foreign wasm-bindgen `apps/web/pkg/*` findings — not this ticket's bar).
- [ ] **AC5** — no zeros-assertion survives in the birth specs: `grep -rn 'new Uint8Array(32)' apps/web/src/lib/auth/ apps/web/src/lib/crk/` returns no line asserting an all-zeros rootKEK expectation (the only surviving `new Uint8Array(32)` uses are unrelated seed/fixture values, and the birth spec asserts the consumed rootKEK is the backend draw), AND `grep -rn 'PLACEHOLDER_ROOT_KEK' apps/web/src docs/tickets/TKT-125s-rootkek-random-genesis.md` returns matches ONLY in this ticket's Background/Goal prose (the historical record), never in code.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

<Commands run and their evidence.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: `<command>` | <exit 0 + summary> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `<command>` | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- **R5a export-key-determinism hazard (`ADR-026:240`) — recorded as a risk, NOT a blocker.** "Changing either [the KSF params or the client library's export-key derivation] makes every stored blob undecryptable account-wide." This hazard applies EQUALLY to the zeros path: the wrapping key is export-derived either way, so a zeros rootKEK was never a shield against it. What changes is the consequence surface — with a real genesis, a KSF/export-key change strands real per-birth secrets instead of reproducible zeros, so the migration path for that scenario becomes a real recovery operation. No action is owed here; the hazard predates this ticket and is owned by ADR-017 §2 (review 2026-10-12).
- **The zeros→random transition strands every already-sealed row.** A row sealed with a zeros rootKEK can never unwrap to the new random genesis, and vice versa — the login unwrap will fail `crk: unwrap failed` on any pre-ticket bundle. This is the same class as the TKT-125r absent-leg ruling (pre-ticket rows read as absent → deferred, never fabricated): the correct disposition is to let the read-before-write gate re-birth or the user re-enroll, never to "repair" the old blob. The gate `hasStoredBlobs` (`post-join-ceremony.ts:79-88` region) already prevents a sealed row from re-birthing, so the affected users are those whose login currently succeeds on the zeros round-trip — their failure mode after this change is a clean unwrap failure and a re-birth path, not data corruption. Flagged for the implementing lane to confirm the deferral UX, not resolved here.
- **`deriveRootKekFromOpaqueExport` keeps a misleading name.** R2 supersedes the "derive rootKEK" wording, but the stub is still the correct fail-closed guard for the R5b (PRF) and R5c (recovery) arms, which are genuinely still unpinned. Renaming it is a separate change with three spec call sites (`login-unwrap-wiring.spec.ts:22`, `:452`, `:468`) — recorded, not done here.
