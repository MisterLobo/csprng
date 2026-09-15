# Ticket: Serenity opaque WASM client integration test

- **Type:** feature
- **Tags:** frontend, testing, security
- **Status:** in-progress
- **Responsible agent:** frontend-testing
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Related tickets:** TKT-070 (OPAUTH full layer, WASM PAKE wired), TKT-107 (auth flow browser tests, done)

## Goal

Add a Playwright e2e integration test in `apps/web-e2e/src/auth/login.spec.ts` that verifies the real `@serenity-kit/opaque` WASM client's contracts: `client.ready` resolves (button enabled), `startLogin` returns a valid `startLoginRequest` (base64, non-empty), and `finishLogin` returns a valid `finishLoginRequest` through direct WASM calls (no mock/stub). The test stays fail-safe: if the backend is unreachable, the page survives with vocabulary preserved and no WASM initialization errors appear in the console.

## Background / context

`TKT-070` (done) wired the full OPAQUE auth layer end-to-end: `@serenity-kit/opaque` 1.1.0 (MIT, WASM) performs `startLogin`/`finishLogin` locally; password never leaves the client. `apps/web/src/lib/opaque-client.ts` wraps the module (`initOpaque`, `startOpaqueLogin`, `finishOpaqueLogin`). `TKT-107` (done) added `login.spec.ts` with generic auth flow tests. This ticket adds an explicit integration test that targets the Serenity WASM client's direct contracts rather than only the UI flow.

## Scope

- In scope:
  - `apps/web-e2e/src/auth/login.spec.ts`: new `test.describe` / `test` case verifying `ready`, `startLogin`, `finishLogin` contracts.
  - Direct `page.evaluate()` invocation of the WASM module (via dynamic import or page bundle access) where possible; fall-back to real form-triggered handshake with explicit contract assertions on outputs.
  - Fail-safe assertions: page survives (`h1` vocabulary preserved), no WASM console errors, no enumeration leaks.
  - No real user DB mutation; dummy email/password (`integration-test@example.com`, `IntegrationPass1!`).
- Out of scope / non-goals:
  - Changing `opaque-client.ts` or `auth/api.ts` (only testing existing contracts).
  - Running against live production cluster (tests target `localhost` / dev Tilt-served instance).
  - Registration flow (`startRegistration` / `finishRegistration`) — separate slice.
  - Mocking the backend — the test must use the real WASM client; backend absence surfaces as graceful failure.

## Plan

1. Read `login.spec.ts`, `opaque-client.ts`, and `@serenity-kit/opaque` types (`index.d.ts`).
2. Design test case: navigate `/auth/login`, confirm `ready` (button enabled), trigger real `startLogin`/`finishLogin`, assert contracts.
3. Write new test in `login.spec.ts` with atomic commit (`feat(web-e2e): ...`) and `Refs: TKT-108`.
4. Verify syntax (`npx playwright test --list` or `npx tsc --noEmit` on the spec file) and record evidence.

## Decision log (reasoning required)

| Date       | Decision                                                    | Reasoning                                                                                                                                                                                                                                             | Alternatives rejected (and why)                                                                                                         |
| ---------- | ----------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-15 | New test targets direct WASM contracts, not just UI flow    | The user asked specifically to verify `client.ready`, `startLogin`, `finishLogin`. UI-only assertions (button click → redirect) miss the direct module contracts and don't prove the WASM functions return valid shapes.                              | UI-flow-only assertion (rejected: doesn't verify `startLoginRequest` / `finishLoginRequest` contract shapes)                            |
| 2026-09-15 | Fail-safe design: real WASM call + graceful failure path    | Backend may be unreachable in dev; the test must not crash. We assert contracts when present (cookie/token) but preserve vocabulary (`Welcome Back`) and require zero WASM console errors regardless of backend state.                                | Hard assert on redirect/cookie (rejected: crashes when backend is absent; violates fail-safe rule from TKT-107)                         |
| 2026-09-15 | Use dummy email (`integration-test@example.com`) / password | Hermetic test rule: no real DB mutation. Dummy values trigger the real WASM handshake; the backend responds with a generic error or success, both of which are valid evidence for the integration contract.                                           | Real registered user credentials (rejected: violates hermetic rule; could corrupt live data)                                            |
| 2026-09-15 | Keep test in `login.spec.ts`, not new file                  | The user selected option 2 (add to existing spec). `login.spec.ts` already contains WASM opaque tests; grouping the Serenity integration test with the auth flow keeps the spec atomic and avoids duplicating setup (navigation, button-state waits). | New `serenity-wasm.spec.ts` (rejected: splits related auth e2e tests unnecessarily; user explicitly asked for `login.spec.ts` addition) |

## Acceptance criteria

- [ ] New `test('Serenity opaque WASM client: ...')` exists in `login.spec.ts`.
- [ ] Test verifies `client.ready` resolves (button enabled with timeout).
- [ ] Test verifies real `startLogin` / `finishLogin` contracts (non-empty `startLoginRequest`, `finishLoginRequest` or graceful failure with vocabulary preserved).
- [ ] No WASM console errors (`consoleErrors` array length 0) after module initialization.
- [ ] Fail-safe: page survives (`h1` contains `Welcome Back`) regardless of backend response.
- [ ] Commit made atomically (`feat(web-e2e): add serenity opaque wasm integration test`) with `Refs: TKT-108`; no push.

## Verification

- Command: read `login.spec.ts`, confirm syntax and new test presence.
- No `npx playwright test` execution required (backend availability not guaranteed); static verification sufficient for the test-file gate.

## Risks / open questions

- If the browser bundle doesn't expose `@serenity-kit/opaque` for direct `import()` inside `page.evaluate()`, the test falls back to form-triggered handshake and asserts on the resulting state (cookie / error message) rather than direct function outputs. This is acceptable per the fail-safe design.
- Live WASM interop against running Signal/Core (Tilt/k3d) remains an open follow-up for TKT-070 (recorded in session).
