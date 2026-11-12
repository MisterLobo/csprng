<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-352d — Ops enroll relay wire conformance: gateway-parity JSON envelope, base64url decode, base64url JSON response

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** architect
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
- `EnqueueStart` (shipped, 352a) forwards the **raw HTTP body bytes** to Signal (`TenantJourneyEndpoints.cs:762-783`): Signal's `RegistrationRequest<SignalSuite>::deserialize` rejects the JSON text → `AuthError::Failed` → `map_auth` → `Unauthenticated` → the uniform 503. This reproduces for a syntactically perfect WASM-produced frame — the bytes Signal receives are the envelope, not the RegistrationRequest.
- The gateway has carried this exact envelope in production since TKT-125e: `decodeBase64Field` (`apps/gateway/src/auth/dto.ts:37-77` — base64url→base64 normalize, strict alphabet, ≤16 KiB decoded, 1–256-byte sub, `role` rejected) ; `startRegistration` forwards raw decoded `Buffer` bytes to Signal (`apps/gateway/src/auth/backends.ts:468-490`); the HTTP response is `{registration_response: out.registrationResponse.toString('base64url')}` (`apps/gateway/src/auth/auth.controller.ts:153-161`). The browser WASM (`@serenity-kit/opaque` v1.1.0, MIT) is that same `opaque-ke` crate compiled to wasm and emits base64url-unpadded strings — the cross-side suite is compatible by construction; only the transport framing is broken in ops.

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

Reproduces at: dev venue `http://ggwp.csprng.io:3002` — invite token `2OEAHxnNOke5jmRxZ2U-zFoyw6ofOe7QHDdy6kD1Eag` (`fresh-vrfy@example.com`), at HEAD on `apps/ops` (uncommitted instance excluded — HEAD is clean for `apps/ops` paths at cut). Also reproducible synthetically: the raw envelope bytes fail `RegistrationRequest::deserialize` deterministically, independent of invite state.

## Implementation details

Concrete steps for the implementer (sufficient to implement without inventing contract decisions):

1. In `EnrollStart` (`TenantJourneyEndpoints.cs`), keep the body read exactly as-is (`ReadCappedAsync(context, OpaqueRelayContract.MaxOpaqueFrameBytes + 1)`; `MaxOpaqueFrameBytes` = 65536). Empty body → existing 400 `invalid_request`; oversize → same; both unchanged.
2. Parse the body as UTF-8 JSON with `System.Text.Json` (no new dependency). Failure of any kind (not-an-object, missing `registration_request`, missing/oversize `sub` — client `sub` is required for shape parity but never forwarded) → same generic 400 `invalid_request` + the same one `anonymous_invitee` denial-audit row (`ReasonClassInvalidRequest` class as today; do not introduce new reason classes).
3. `role` key present in the envelope → generic 400 `invalid_request` (Registration-model parity with the gateway's `rejectRoleField`; never strip-and-honor).
4. Decode `registration_request` **gateway-identically**: `replace('-','+'), replace('_','/')`; pad to a multiple of 4 with `=`; strict alphabet+padding regex (mirror `BASE64_RE` in `apps/gateway/src/auth/dto.ts`); decoded length in `1..16384` bytes (16 KiB, mirror `MAX_FIELD_BYTES`); anything else → 400 `invalid_request` (audit row as in step 2).
   - `sub` shape check (client value): `utf8 bytes 1..256`. Not forwarded to Signal.
5. Call `relay.StartRegistrationAsync(record.Email, decoded, context.RequestAborted)` — the argument order/signature is unchanged; only the byte content changes (decoded frame, never the envelope).
6. On success, respond `200` `Content-Type: application/json` with body `{"registration_response":"…"}` where the payload is **base64url without padding** of `responseBytes` (gateway parity: Node `.toString('base64url')`). Implement the encoder inline as a small static helper in the endpoint file (no new package): `Convert.ToBase64String(b)` → `+`→`-`, `/`→`_`, trim trailing `=`.
7. On any exception from the relay (returns to the client): unchanged — 503 `upstream_unavailable`, warn-log with `request_id` and exception type only, one audit row, no consume. Success path logs `Enroll relay completed` with `bytes_out = responseBytes.Length` as today.
8. `apps/ops/Tests/OpaqueRelayTests.cs` — convert every `ByteArrayContent(frame)` case to post the JSON envelope (`StringContent` / `ByteArrayContent` with the UTF-8 JSON, `Content-Type: application/json`) built around a known decoded frame and its base64url; assertions at the fake relay boundary: `Calls` carry `InviteEmail` (the invite-bound sub, NOT the client `sub` — include a case where the envelope `sub` differs from the invite email and assert Signal received the invite email) and the **decoded** bytes. Keep: `RelayDoesNotConsumeToken`, `Origin_Absent_401`, limiter/partition identity with accept, CSRF fail-closed, oversize/empty-body shape cases. Assertions on the new success shape: HTTP 200 + `application/json` + `registration_response` decodes (url-safe, unpadded) back to the fake relay's canned response bytes.
   - New negative cases (each one xunit fact): body not JSON → 400; `registration_request` invalid base64url alphabet → 400; decoded length 0 → 400; decoded length > 16384 → 400; `sub` missing → 400; `sub` over 256 bytes → 400; `role` present → 400. Each asserts exactly one denial-audit row.
9. No admin, gateway, Signal, or core file is touched. No new dependency.

## Acceptance criteria

- [ ] AC1 — Success path: browser-shape request (JSON envelope, base64url `registration_request`) → HTTP 200 `application/json` whose `registration_response` round-trips (base64url-no-pad decode) to exactly the bytes the relay received from Signal. Pass bar: xunit case `EnrollRelay_GatewayParity_RoundTrip` green + venue replay (see AC4).
- [ ] AC2 — Relay boundary gets decoded frame bytes + invite-bound sub: envelope `{sub: "attacker-chosen@example.com", registration_request: base64url(frame)}` recorded as invite-bound email with `frame` as `registrationRequest`. Pass bar: xunit case `EnrollRelay_BindsInviteEmail_NotClientSub` green.
- [ ] AC3 — Shape denials: each of {not-JSON, invalid base64url alphabet, decoded 0 bytes, decoded > 16384 bytes, missing sub, sub > 256 bytes, `role` present} → HTTP 400 `invalid_request` + exactly one denial-audit row of the existing anonymous_invitee class. Pass bar: one named xunit fact per class, all green; no new denial reason classes.
- [ ] AC4 — Venue replay at the dev venue: with a fresh invite, Playwright clicks accept through to either (a) 200 on `enroll/start` with a base64url `registration_response` (round-trip continues the ceremony) or (b) the same generic denial the admin surface renders for a rejected credential — recorded verbatim in the parent's `## Verification`. Pass bar: network log + ops terminal line `Enroll relay completed` filed on TKT-352 `## Verification`. **(Venue bounce required — the ops process must reload the new binary; the user owns the bounce.)**
- [ ] AC5 — Full suite green: `dotnet test apps/ops` — all existing cases stay green (rewritten frame cases + untouched ones), including `RelayDoesNotConsumeToken`, `Origin_Absent_401`, and the limiter/partition identity case. Pass bar: exit 0.
- [ ] AC6 — Regression sweep: `npx jest`/`npx tsc --noEmit` remain green (admin untouched by construction — asserts zero diff in `apps/admin/**`: `git diff --name-only` empty for that path in this ticket's commits).

## Plan

1. Cut `draft`; promotion pre-flight (two read-only lanes: security + backend-lead) over this file; fix→ACCEPT per the standing rule (cap 10).
2. Promote to `open` on ACCEPT from both lanes; dispatch an implementation lane (owning-lane lead reviews; never the implementer reviews).
3. Testing lane runs `dotnet test apps/ops` (ACs), then the QA-stage code review by `backend-lead` (wire-format-change floor — full review regardless of size), then `gate-doc-integrity.mjs`; `## Audit` carries the verdict.
4. Commit lands atomic under `Refs: TKT-352d`; parent `## Verification` updated with AC4 evidence; ticket → `qa` → `done`; parent map gains the landing SHA (same pass).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Ops conforms to the gateway's edge contract; admin client unchanged | User ruling 2026-11-12, verbatim "must be same way how gateway does it" (this session). The gateway carries the browser's `@serenity-kit/opaque` WASM in production: `parseEnrollBody`/`decodeBase64Field` (JSON, base64url-tolerant decode, strict alphabet, ≤16 KiB) — `apps/gateway/src/auth/dto.ts:28-52, 64-91`; raw decoded bytes to Signal — `backends.ts:468-490`; JSON `{registration_response: toString('base64url')}` out — `auth.controller.ts:153-161`. Gateway parity means the apps/admin client (352c, grade A, deep-equality JSON assert) requires **zero** change, and Signal receives exactly the OPAQUE frame bytes. ADR-041 D13.1 pins "bytes verbatim and never parses" for the frame leg to Signal — preserved: the decode is the edge envelope decode (the gateway's own class), the decoded bytes go verbatim to `StartRegistration`, and Signal remains the only verifier store. | (a) Admin re-expressed as octet-stream frame per the literal "bytes verbatim" reading of D13.1 — rejected by the user's ruling; would rewrite a landing that was itself graded A. (b) Admin untouched and ops untouched — not possible; the venue proved the pair incompatible. (c) A third wire shape (multipart/protobuf at the edge) — rejected: diverges from the sole in-tree reference and from the ruling. |
| 2026-11-12 | Invite-bound `sub` to Signal retained; client `sub` validated for shape only | The invite is the pre-auth capability; it was delivered to the invitee's email and is the only party-priced identity on the accept path. The gateway forwards client `sub` because it holds no binding (no invite context) — same envelope shape, different trust context; parity to the *shape*, not to an absent binding. | Forward client `sub` (rejected: lets an anonymous caller choose the identity Signal binds the record to — the exact oracle the invite-bound pin closes). Reject mismatched client `sub` outright (rejected: needless new denial class; the invite-bound value is authoritative and the client value is not consulted). |
| 2026-11-12 | `role` in the envelope → generic 400 `invalid_request` | Registration-model rule mirroring `rejectRoleField` on the gateway edge; the accept-only posture for this route class. | Ignore unknown keys entirely (rejected: strips-and-honors is forbidden by the model). Distinct error message (rejected: opens an oracle class the gate collapses elsewhere). |
| 2026-11-12 | `registration_response` re-encoded base64url without padding | Byte-parity with gateway `toString('base64url')`; the WASM `finishRegistration` consumes base64url; server changes no alphabet across hops. | Standard base64 with padding (rejected: diverges from the gateway the ruling pinned and from the WASM's native alphabet). |
| 2026-11-12 | Implementer bound by the narrow fix path; full QA code review regardless of size | Wire-format-class change per the bugfix rule; production-diff expected ≈60–90 lines (>5) even before counting tests. | Narrow-path closure (rejected by rule). |

## Files touched

`apps/ops/TenantJourney/TenantJourneyEndpoints.cs`, `apps/ops/Tests/OpaqueRelayTests.cs`, `docs/tickets/TKT-352d-*.md`, `docs/tickets/README.md` (index row), `docs/tickets/TKT-352*.md` (decision-log rows + parent child map), `docs/sessions/2026-11-12.md`.

## Verification

To be filled per AC4/AC5.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a (draft) | — | Fix child cut off the 503 venue evidence; pre-flight owed before promotion. |
