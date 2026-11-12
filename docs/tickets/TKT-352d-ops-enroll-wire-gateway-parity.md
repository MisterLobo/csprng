<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-352d — Ops enroll relay wire conformance: gateway-parity JSON envelope, base64url decode, base64url JSON response

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, security
- **Status:** open
- **Responsible agent:** general
- **Agents (lifecycle):** architect (author/cutter, 2026-11-12); (pending) implementer; (pending) testing; (pending) security (QA static); (pending) backend-lead (QA code review, full-review floor — wire format); (pending) backend-lead (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Parent:** [TKT-352](TKT-352-tenant-admin-enforcement-carrier-build.md) — parent tracks the close bar; this child owns the wire reconciliation between 352a (ops) and 352c (admin).
- **Linked ADR:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) (`accepted` 2026-11-12; D13). D13.1's "bytes verbatim and never parses" is carried here as: **never parses the OPAQUE frame bytes; the edge JSON envelope decode is the gateway's own edge-decode class, mirrored verbatim (see Decision log).**
- **Linked siblings:** TKT-352a (ops seam — implementation defect lives here), TKT-352c (admin contract — stands ratified, not re-opened).

## Goal

`POST /v1/invitations/{token}/enroll/start` behaves **exactly the way the gateway's `/api/v1/auth/enroll` (start leg) behaves**, per the user's 2026-11-12 ruling ("must be same way how gateway does it"): JSON in `{sub, registration_request}` with a base64url-tolerant decode; the raw decoded bytes are what Signal's `OpaqueAuthService.StartRegistration` receives; the HTTP response is 200 with a JSON body `{registration_response: <base64url-no-pad>}`. The admin client contract lands unchanged (TKT-352c, grade A); the ops relay is the outlier and is brought to gateway parity. The venue round-trip (accept ceremony → live `/settings/tenant`) becomes possible without touching admin, gateway, or Signal.

## Background / context

The three grandchildren landed with mutually inconsistent wire contracts and both grade-A reviews verified each lane in isolation — the seam between them was never checked. First surfaced on the dev venue:

- Browser (Playwright, invite token `2OEAHxnNOke5jmRxZ2U-zFoyw6ofOe7QHDdy6kD1Eag`, 2026-11-12): POST body `{"sub":"fresh-vrfy@example.com","registration_request":"PsExoxhz3uN3wJc5a69ba2oEwE85eWOhx_H6cHA_ClI"}` → HTTP 503 (uniform envelope) and ops terminal log: `AdminJourney.EnrollRelay[0] Enroll failed: Grpc.Core.RpcException: Status(StatusCode="Unauthenticated", Detail="Authentication failed")` at `OpaqueRegistrationRelay.cs:85` (relay→Signal call).
- `EnrollStart` (shipped, 352a) forwards the **raw HTTP body bytes** to Signal (`TenantJourneyEndpoints.cs:762-783`): Signal's `RegistrationRequest<SignalSuite>::deserialize` rejects the JSON text → `AuthError::Failed` → `map_auth` → `Unauthenticated` → the uniform 503. This reproduces for a syntactically perfect WASM-produced frame — the bytes Signal receives are the envelope, not the RegistrationRequest.
- The gateway has carried this exact envelope in production since TKT-125e: `decodeBase64Field` (`apps/gateway/src/auth/dto.ts:37-77` — base64url→base64 normalize, strict alphabet, ≤16 KiB decoded, 1–256-byte sub, `role` rejected) ; `startRegistration` forwards raw decoded `Buffer` bytes to Signal (`apps/gateway/src/auth/backends.ts:464-490`); the HTTP response is `{registration_response: out.registrationResponse.toString('base64url')}` (`apps/gateway/src/auth/auth.controller.ts:152-163`). The browser WASM (`@serenity-kit/opaque` v1.1.0, MIT) is that same `opaque-ke` crate compiled to wasm and emits base64url-unpadded strings — the cross-side suite is compatible by construction; only the transport framing is broken in ops.

## Scope

- In scope:
  - `apps/ops/TenantJourney/TenantJourneyEndpoints.cs` — `EnrollStart`: parse the JSON envelope; strict base64url-tolerant decode of `registration_request`; **invite-bound `sub`** (unchanged 352a pin: server-side bind to `record.Email`; client `sub` validated for shape only, never forwarded — see Decision log); call the relay with the **decoded frame bytes**; answer `200 application/json` with `{registration_response: <base64url-no-pad>}`; keep the 64 KiB envelope body cap, CSRF double-submit, origin classification, shared accept limiter partitions, denial-audit row, `x-request-id`, 400 `invalid_request` shape class (generic, no oracle — do NOT mirror the gateway's descriptive validation strings), and the 503 `upstream_unavailable` envelope.
  - `apps/ops/Tests/OpaqueRelayTests.cs` — rewrite the raw-frame cases to the JSON envelope contract; add the parity cases listed in ACs.
- Out of scope / non-goals:
  - `apps/admin/**` — the 352c contract (JSON, deep-equality) stands ratified per the user's 2026-11-12 ruling; no admin change, no spec churn.
  - `apps/gateway/**`, `apps/signal/**`, `apps/core/**`.
  - Prod wiring of the assertion path, durable persistence, assertion env defaults — all unchanged.
  - The `sub` **binding source** (invite email) — pinned, not in scope to relitigate (see Decision log).

## Reproduction

Expected (gateway behaviour): browser POST `{sub, registration_request: <base64url(32 bytes)>}` → 200 `{registration_response: <base64url>}`, where `registration_response` decodes and drives `client.finishRegistration`.

Actual: browser POST the identical envelope → HTTP 503 `{"error":"upstream_unavailable","request_id":"1794456104318-625145198"}`-class uniform envelope; ops log: `Grpc.Core.RpcException: Status(StatusCode="Unauthenticated", Detail="Authentication failed")` at `OpaqueRegistrationRelay.cs:85` (`AdminJourney.EnrollRelay[0]`).

Reproduces at: dev venue `http://ggwp.csprng.io:3002` — invite token `2OEAHxnNOke5jmRxZ2U-zFoyw6ofOe7QHDdy6kD1Eag` (`fresh-vrfy@example.com`), at the committed binary at cut (`bc0fac28` is the ops tip at cut; `git log -1 -- apps/ops` and the venue replayed the committed binary — the working tree carries **foreign uncommitted changes** under `apps/ops/**`, incl. two inside `TenantJourneyEndpoints.cs` — see `## Files touched` and the Decision log rows 2026-11-12; never ours to touch, never to absorb). Also reproducible synthetically: the raw envelope bytes fail `RegistrationRequest::deserialize` deterministically, independent of invite state.

## Implementation details

Concrete steps for the implementer (sufficient to implement without inventing contract decisions):

1. In `EnrollStart` (`TenantJourneyEndpoints.cs`), keep the body read exactly as-is (`ReadCappedAsync(context, OpaqueRelayContract.MaxOpaqueFrameBytes + 1)`; `MaxOpaqueFrameBytes` = 65536). Empty body → existing 400 `invalid_request`; oversize → same; both unchanged. The JSON parse runs **before** `accept.TryView(token)` — same invariant as today's shape-check-then-capability order at `:762-772` (no token-capability leak for malformed bodies). JSON semantics pinned: `duplicate keys = last-wins` (parity with `JSON.parse`), `System.Text.Json` default depth (≤64 nesting at a 64 KiB cap) is acceptable and stays; `role` present **regardless of value** (`TryGetProperty("role", …)`, including `role: null`) → generic 400; `sub`/`registration_request` non-string → generic 400 via step 2.
2. Parse the body as UTF-8 JSON with `System.Text.Json` (no new dependency). Failure of any kind (not-an-object — including JSON arrays and JSON primitives; missing `registration_request`; `registration_request` present but non-string; missing/oversize `sub` — client `sub` is required for shape parity but never forwarded) → same generic 400 `invalid_request` + the same one `anonymous_invitee` denial-audit row (`ReasonClassInvalidRequest`, exactly as today via `DenyInvalidRequestAsync` — no new reason classes, no descriptive strings; do not mirror the gateway's descriptive validation messages).
3. `role` key present → generic 400 (as step 1 pins via `TryGetProperty`; Registration-model parity with the gateway's `rejectRoleField` semantics, not its strings).
4. Decode `registration_request` **gateway-identically**: `value.replace('-','+'), value.replace('_','/')`; pad to a multiple of 4 with `=`; strict alphabet+padding regex (this exact text, case-sensitive: `^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$`); decoded length in `1..16384` bytes (16 KiB, `MAX_FIELD_BYTES` parity); anything else → 400 `invalid_request` (audit row as in step 2). **The decode MUST be gated by this regex; a bare `Convert.FromBase64String` without the alphabet gate is non-conformant.** Client `sub` shape check MUST measure UTF-8 `byteLength`, not `.Length` (1..256 UTF-8 bytes).
5. Call `relay.StartRegistrationAsync(record.Email, decoded, context.RequestAborted)` — the argument order/signature is unchanged; only the byte content changes (decoded frame, never the envelope).
6. On success, respond `200` `Content-Type: application/json` with body `{"registration_response":"…"}` where the payload is **base64url without padding** of `responseBytes` (gateway parity: Node `.toString('base64url')`). Encode inline as a small static helper in the endpoint file (no new package): `Convert.ToBase64String(b)` → `+`→`-`, `/`→`_` (then `value.TrimEnd('=')`); member name byte-exactly `registration_response`; anonymity/charset/`Content-Length` are not pinned and stay framework-default.
7. On any exception from the relay (returns to the client): unchanged — **against HEAD** — 503 `upstream_unavailable`, warn-log with `request_id` and exception type only, one audit row, no consume. **Against the working tree at implementation time, the `catch` block additionally carries a foreign uncommitted `logger.LogError("Enroll failed: {ExceptionType}", err);` at `TenantJourneyEndpoints.cs:787` (6-space indent; full exception object under `{ExceptionType}`; sibling lane's, also the origin of the L25 venue log line) plus a comment hunk at `:61`** — see the Decision log row (2026-11-12) recording both; neither is this ticket's scope, neither is to be edited, absorbed, or committed under `Refs: TKT-352d`, and the stage MUST select this ticket's hunks only (`git add -p`), never `git add <file>`. If the sibling hunks must move first, escalate to the Supervisor rather than resolving by reverting. Success path logs `Enroll relay completed` with `bytes_out = responseBytes.Length` as today.
8. `apps/ops/Tests/OpaqueRelayTests.cs` — **every existing case that posts a raw `ByteArrayContent(frame)` body MUST be converted to the JSON envelope (UTF-8 of `{"sub":"…","registration_request":"…"}`, `Content-Type: application/json`) built around a known decoded frame's base64url**; the blanket conversion is the rule, with the survivors/changes below named explicitly:
   - Untouched (pre-body gates): `EnrollRelay_Origin_Absent_401`, `EnrollRelay_OperatorOrigin_Routing404`, `EnrollRelay_EmptyBody_400_InvalidRequest`, `EnrollRelay_OversizeBody_400_InvalidRequest`, `DenialAudit_OpaqueRelay_RateLimited_429` (429 at the accept gate, pre-handler).
   - Bodies converted, assertion logic unchanged: `EnrollRelay_RelayDoesNotConsumeToken`, `DenialAudit_OpaqueRelay_UnknownToken` (`InvalidInvite…404` class at `:260`), `DenialAudit_OpaqueRelay_ConsumedToken` (`:284`), `DenialAudit_OpaqueRelay_BackendFailure_503` (`:308`) — all four fail closed to a 400 before reaching `TryView`/relay otherwise; their `ReasonClassInviteNotFound`/`upstream_unavailable` assertions stand.
   - `EnrollRelay_HappyPath_BytesInOut` (`:147`): rename/reshape to the success-shape assertion (200 + `application/json` + `registration_response` round-trip; see AC1) — do not leave octet-stream assertions in place.
   - New facts (each asserts HTTP 400 + exactly one `anonymous_invitee` denial-audit row of `ReasonClassInvalidRequest` + zero relay calls): `EnrollRelay_NotJson_400` (any non-JSON body incl. JSON array/primitive/not-an-object), `EnrollRelay_InvalidAlphabet_400` (base64url payload with non-alphabet bytes), `EnrollRelay_DecodedEmpty_400` (`registration_request` decodes to zero bytes), `EnrollRelay_DecodedOversize_400` (decoded length > 16384), `EnrollRelay_MissingSub_400`, `EnrollRelay_SubOversize_400` (> 256 UTF-8 bytes), `EnrollRelay_MissingRegistrationRequest_400`, `EnrollRelay_NotAnObjectBody_400`, `EnrollRelay_RolePresent_400`.
   - AC3's seven+two named classes are each one fact; keep total fact count lean (no dup of existing shape-check cases).
9. Also pinned by this edit-pass: denial rows in the new negative cases reuse `DenyInvalidRequestAsync` exactly as the shipped 400 paths do; `MaxOpaqueFrameBytes` stays 65536; CSRF fail-closed stays pre-handler; limiter partitions stay shared with accept by construction (no route-level changes).
10. No admin, gateway, Signal, or core file is touched. No new dependency.

## Acceptance criteria

- [ ] AC1 — Success path: browser-shape request (JSON envelope, base64url `registration_request`) → HTTP 200 `application/json` whose `registration_response` round-trips (base64url-no-pad decode) to exactly the bytes the relay received from Signal. Pass bar: xunit case `EnrollRelay_GatewayParity_RoundTrip` green + venue replay (see AC4).
- [ ] AC2 — Relay boundary gets decoded frame bytes + invite-bound sub: envelope `{sub: "attacker-chosen@example.com", registration_request: base64url(frame)}` recorded as invite-bound email with `frame` as `registrationRequest`. Pass bar: xunit case `EnrollRelay_BindsInviteEmail_NotClientSub` green.
- [ ] AC3 — Shape denials: each of {`EnrollRelay_NotJson_400`, `EnrollRelay_InvalidAlphabet_400`, `EnrollRelay_DecodedEmpty_400`, `EnrollRelay_DecodedOversize_400`, `EnrollRelay_MissingSub_400`, `EnrollRelay_SubOversize_400`, `EnrollRelay_MissingRegistrationRequest_400`, `EnrollRelay_NotAnObjectBody_400`, `EnrollRelay_RolePresent_400`} → HTTP 400 `invalid_request` + exactly one denial-audit row of the existing anonymous_invitee class. Pass bar: one named xunit fact per class, all green; no new denial reason classes.
- [ ] AC4 — Venue replay at the dev venue: with a fresh invite, Playwright clicks accept through to **200 on `enroll/start` with a base64url `registration_response`** (the only (a)-shaped pass), or the ticket documents the exact venue state (ops terminal: `Enroll relay completed` absent + Signal-side rejection record distinct from the parse class) and is escalated to the user with that evidence — a bare rendering of the generic denial is **not** a pass (indistinguishable from pre-fix HEAD) and is recorded as a failure of AC4, not a pass. Pass bar: network log + ops terminal line filed on TKT-352 `## Verification`. **(Venue bounce required — the ops process must reload the new binary; the user owns the bounce.)**
- [ ] AC5 — Full suite green: `dotnet test apps/ops` — all existing cases stay green (rewritten frame cases + untouched ones), including `RelayDoesNotConsumeToken`, `Origin_Absent_401`, and the limiter/partition identity case. Pass bar: exit 0.
- [ ] AC6 — Regression sweep: run the admin suite with its own working directory and toolchain: `cd apps/admin && npx jest` (or `npx nx run admin:test`) exits 0, and `cd apps/admin && npx tsc --noEmit` (or `npx tsc -p apps/admin/tsconfig.json --noEmit`) exits 0 — the root `npx jest`/`npx tsc --noEmit` are no-ops here and are not pass bars; and `git diff --name-only` over this ticket's commits is empty for `apps/admin/**` (the load-bearing conjunct). No admin diff is expected; if one lands, the ticket fails scope.

## Plan

1. Cut `draft`; promotion pre-flight (two read-only lanes: security + backend-lead) over this file; fix→ACCEPT per the standing rule (cap 10).
2. Promote to `open` on ACCEPT from both lanes; dispatch an implementation lane (owning-lane lead reviews; never the implementer reviews).
3. Testing lane runs `dotnet test apps/ops` (ACs), then the QA-stage code review by `backend-lead` (wire-format-change floor — full review regardless of size), then `gate-doc-integrity.mjs`; `## Audit` carries the verdict.
4. Commit lands atomic under `Refs: TKT-352d`; parent `## Verification` updated with AC4 evidence; ticket → `qa` → `done`; parent map gains the landing SHA (same pass).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Ops conforms to the gateway's edge contract; admin client unchanged | User ruling 2026-11-12, verbatim "must be same way how gateway does it" (this session). The gateway carries the browser's `@serenity-kit/opaque` WASM in production: `parseEnrollBody`/`decodeBase64Field` (JSON, base64url-tolerant decode, strict alphabet, ≤16 KiB) — `apps/gateway/src/auth/dto.ts:28-52, 64-91`; raw decoded bytes to Signal — `backends.ts:464-490`; JSON `{registration_response: toString('base64url')}` out — `auth.controller.ts:152-163`. Gateway parity means the apps/admin client (352c, grade A, deep-equality JSON assert) requires **zero** change, and Signal receives exactly the OPAQUE frame bytes. ADR-041 D13.1 pins "bytes verbatim and never parses" for the frame leg to Signal — preserved: the decode is the edge envelope decode (the gateway's own class), the decoded bytes go verbatim to `StartRegistration`, and Signal remains the only verifier store. | (a) Admin re-expressed as octet-stream frame per the literal "bytes verbatim" reading of D13.1 — rejected by the user's ruling; would rewrite a landing that was itself graded A. (b) Admin untouched and ops untouched — not possible; the venue proved the pair incompatible. (c) A third wire shape (multipart/protobuf at the edge) — rejected: diverges from the sole in-tree reference and from the ruling. |
| 2026-11-12 | Invite-bound `sub` to Signal retained; client `sub` validated for shape only | The invite is the pre-auth capability; it was delivered to the invitee's email and is the only party-priced identity on the accept path. The gateway forwards client `sub` because it holds no binding (no invite context) — same envelope shape, different trust context; parity to the *shape*, not to an absent binding. | Forward client `sub` (rejected: lets an anonymous caller choose the identity Signal binds the record to — the exact oracle the invite-bound pin closes). Reject mismatched client `sub` outright (rejected: needless new denial class; the invite-bound value is authoritative and the client value is not consulted). |
| 2026-11-12 | `role` in the envelope → generic 400 `invalid_request` | Registration-model rule mirroring `rejectRoleField` on the gateway edge; the accept-only posture for this route class. | Ignore unknown keys entirely (rejected: strips-and-honors is forbidden by the model). Distinct error message (rejected: opens an oracle class the gate collapses elsewhere). |
| 2026-11-12 | `registration_response` re-encoded base64url without padding | Byte-parity with gateway `toString('base64url')`; the WASM `finishRegistration` consumes base64url; server changes no alphabet across hops. | Standard base64 with padding (rejected: diverges from the gateway the ruling pinned and from the WASM's native alphabet). |
| 2026-11-12 | Implementer bound by the narrow fix path; full QA code review regardless of size | Wire-format-class change per the bugfix rule; production-diff expected ≈60–90 lines (>5) even before counting tests. | Narrow-path closure (rejected by rule). |
| 2026-11-12 | Foreign, sibling-lane uncommitted hunks in `TenantJourneyEndpoints.cs` are NOT this ticket’s scope and are never absorbed | Present at cut and pre-flight-verified by both lanes (security + backend-lead, 2026-11-12): `:61` comment `5 minutes`→`30 seconds`, and `:787` `logger.LogError("Enroll failed: {ExceptionType}", err);` — 6-space indent, full exception object under a misnamed parameter; the venue log line quoted in `## Reproduction` originated from `:787`. The implementer stages with `git add -p` (this ticket’s hunks only), never `git add <file>`; neither hunk is edited, reformatted, or committed under `Refs: TKT-352d`; if a sibling hunk must move first, escalate to the Supervisor rather than resolving by reverting | `git add <file>`-style staging of the whole file (rejected: absorbs sibling work under this ticket’s footer — the exact failure class the shared-tree protocol exists to prevent); fix-or-delete the stray LogError (rejected: destroys another lane’s uncommitted work); silent ordering assumption (rejected: recorded here) |

## Files touched

`apps/ops/TenantJourney/TenantJourneyEndpoints.cs`, `apps/ops/Tests/OpaqueRelayTests.cs`, `docs/tickets/TKT-352d-*.md`, `docs/tickets/README.md` (index row), `docs/tickets/TKT-352*.md` (decision-log rows + parent child map), `docs/sessions/2026-11-12.md`.

## Verification

To be filled per AC4/AC5.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a (draft) | — | Fix child cut off the 503 venue evidence; pre-flight owed before promotion. |
| 2026-11-12 | Promotion pre-flight — security (lane) | pass 1 REQUEST-CHANGES (B+; six bounded findings) → pass 2 ACCEPT (scoped re-review of the single line at `a0d4bc18`; lineage: `192a0523` fix pass + `a0d4bc18` nit) | — | Findings recorded; both lanes RETURN ACCEPT on the fix set + verify-lines only |
| 2026-11-12 | Promotion pre-flight — backend-lead (lane) | pass 1 REQUEST-CHANGES (B+; nine bounded findings) → pass 2 ACCEPT (fix-set verification; residual: append-only-letter deviation sanctioned by fix directive, disclosed and recorded in verdict text) | — | Fix set verified at `192a0523` + `a0d4bc18` |
| 2026-11-12 | Promote draft → open | architect | — | — | Dual ACCEPT; dispatch queued; implementation lane must honor the foreign-hunk pin (decision log 2026-11-12): `git add -p` hunk selection only |
