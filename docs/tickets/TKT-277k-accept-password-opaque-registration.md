<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-277k — accept page password setup and OPAQUE registration step

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, backend, security
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); frontend-lead (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); devops-qa (doc-integrity, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`
- **Parent:** [TKT-277 ADR-027 admin-surface separation](TKT-277-adr027-admin-surface-replacement.md)

## Goal

The admin accept page (`apps/admin/src/app/accept/invite/page.tsx`) collects a password after the invitee's email verification passes, produces the tenant-local OPAQUE envelope (`Record`) client-side from email + password via the Signal OPAQUE client, and submits email + `Record` on the accept POST — so the real accept path satisfies Core `AcceptInvite`'s non-empty `Record` requirement and materializes the invitee's tenant-scoped identity.

## Background / context

- Lettered child under [TKT-277](TKT-277-adr027-admin-surface-replacement.md) ([ADR-027 admin-surface separation](../adr/ADR-027-b1-admin-surface-separation.md), accepted 2026-10-19; amendment D1–D8 is the authority). The letter `k` is user-confirmed; the next letter `j` is already taken by [TKT-277j](TKT-277j-ops-token-store-production-adapter.md) (done), so this child takes `k`.
- Problem verified end-to-end 2026-11-05: the admin accept page (`apps/admin/src/app/accept/invite/page.tsx`) does token context load (page.tsx:75 — `getAdminInviteContext(token)`) + email field (page.tsx:61–62 — email state + `emailValid` regex; page.tsx:143–161 — email-only form + accept button) + accept POST (page.tsx:92–96 — `onAccept` calls `acceptAdminInvite(token, email)`), but has NO password setup and NO OPAQUE registration step.
- The client sends email only: `acceptAdminInvite(token, email)` builds `body: JSON.stringify({ email: email.trim().toLowerCase() })` ([api.ts](../../apps/admin/src/lib/admin-accept/api.ts#L89)), with no `Record` field. The email field itself was added by the [TKT-315](TKT-315-admin-b1-resend-invite-cli.md) chain (`4981efbe fix(admin): send email on invite accept post`).
- Core `AcceptInvite` requires a non-empty `Record` (OPAQUE envelope): `Record []byte` is the ceremony's tenant-local OPAQUE envelope ([tenant_invite.go](../../apps/core/internal/authz/tenant_invite.go#L75)); `AcceptInvite` fails closed when it is empty — `if len(req.Record) == 0 || len(req.Record) > MaxOpaqueRecordBytes { return nil, ErrEnrollmentInvalid }` ([tenant_invite.go](../../apps/core/internal/authz/tenant_invite.go#L144)). The real accept path therefore fails closed even after the email field landed: no password, no envelope, no identity materialization.
- Email verification today is client input + Ops compare. The user's design: email verification precedes registration — the blinded `email_lookup` index is computed server-side, never client-side, with the key held in OpenBao Transit.
- Server-side normalization already exists and is consumed unchanged: `NormalizeEmail` folds `TrimSpace` + `ToLower` ([subject.go](../../apps/core/internal/authz/subject.go#L74)), and the blind index is computed server-side via `BlindIndexEmailLookup` ([enrollment_bun.go](../../apps/core/internal/authz/enrollment_bun.go#L184)). The Signal OPAQUE PAKE service exists mesh-internally (`build_opaque_service`, [grpc.rs](../../apps/signal/src/grpc.rs#L121)) over `auth::opaque` + `token` logic.

## Scope

- In scope:
  - Password setup on the accept page: a password field (and confirm) rendered only after email verification passes, with local validation that never transmits the plaintext password.
  - OPAQUE client registration wiring on the page: producing the tenant-local `Record` envelope from email + password via the Signal OPAQUE client (`start_registration` / `finish_registration`), so the accept submission carries email + `Record`.
  - `acceptAdminInvite` contract change: the accept POST body carries `{ email, Record }` (both fields; `Record` is the OPAQUE envelope bytes, base64/hex per the Ops contract) instead of `{ email }` alone.
  - Tests for the registration flow (envelope produced from email + password) and for the POST body containing `Record` + email.
- Out of scope / non-goals:
  - Core `AcceptInvite` / envelope verification / identity materialization (`tenant_invite.go`) — consumed unchanged; this ticket produces a valid `Record`, it does not change what Core accepts.
  - Signal OPAQUE service implementation (Rust PAKE handlers, `auth::opaque`, token issuance) — consumed unchanged; this ticket calls the client surface, it does not build or change the service.
  - Ops accept handoff (`POST /v1/invitations/{token}/accept` edge, token store, session creation) — consumed unchanged; this ticket changes only what the page submits.
  - Email blind-index computation (`email_lookup` HMAC, OpenBao Transit key) — server-side only; this ticket never computes, stores, or transmits the index or the key.
  - Same-origin proxy + `X-CSRF-Token` CSRF work — landed separately on 2026-11-05; consumed as-is, not rebuilt here.
  - CLI issuance (`apps/core/cmd/admin/send_invite.go`, [TKT-315](TKT-315-admin-b1-resend-invite-cli.md)) and the token-store adapter ([TKT-277j](TKT-277j-ops-token-store-production-adapter.md)) — untouched.

### Consumed interfaces — where each boundary sits

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| Accept page (`apps/admin/src/app/accept/invite/page.tsx`) | owns the email + password forms and the OPAQUE client registration wiring that produces `Record` from email + password after email verification passes | [TKT-277e](TKT-277e-admin-nextjs-ui.md) owns the page scaffold; this ticket adds the password step inside it |
| Accept client (`acceptAdminInvite`, [api.ts](../../apps/admin/src/lib/admin-accept/api.ts#L89)) | changes the POST body to carry email + `Record` (both fields) | [TKT-277e](TKT-277e-admin-nextjs-ui.md) owns the client shape; the generic-denial discipline (`GENERIC_ACCEPT_DENIAL`, [api.ts](../../apps/admin/src/lib/admin-accept/api.ts#L45)) is kept unchanged |
| Core `AcceptInvite` (`Record` requirement, [tenant_invite.go](../../apps/core/internal/authz/tenant_invite.go#L144)) | produces a non-empty `Record` that satisfies the requirement | Core/Signal own envelope verification + identity materialization; `tenant_invite.go` and the Signal OPAQUE service ([grpc.rs](../../apps/signal/src/grpc.rs#L121)) are consumed unchanged |
| Ops accept handoff (`POST /v1/invitations/{token}/accept`) | submits the handoff (email + `Record`) the edge accepts | Ops owns the accept handoff — token resolution, consume, session creation; no endpoint edits in this ticket |
| Email blind index (`email_lookup`, `NormalizeEmail` + `BlindIndexEmailLookup`) | triggers verification before registration; never computes the index client-side | Core/Ops own the server-side compare (`NormalizeEmail`, [subject.go](../../apps/core/internal/authz/subject.go#L74); `BlindIndexEmailLookup`, [enrollment_bun.go](../../apps/core/internal/authz/enrollment_bun.go#L184)) with the key in OpenBao Transit |

## Implementation details

- **Submission shape (this ticket commits to email + `Record`).** The accept POST body carries `{ email, Record }` — both fields. `email` is the normalized entered address (trim + lowercase, as today, [api.ts](../../apps/admin/src/lib/admin-accept/api.ts#L104)); `Record` is the tenant-local OPAQUE envelope bytes produced client-side, encoded per the Ops accept contract (base64). A submission missing either field is never sent.
- **`Record` provenance (this ticket commits to client-side OPAQUE production).** The `Record` is produced by the Signal OPAQUE client (`start_registration` / `finish_registration` over email + password, Signal suite, 4.0.0 `opaque-ke` core as served by [grpc.rs](../../apps/signal/src/grpc.rs#L121)) — the plaintext password never leaves the client and is never sent to the server. The server receives only the envelope; there is no plaintext-password field on the wire.
- **Page sequence (this ticket commits to verify-before-register).** The page adds the password field only after email verification passes (token context load + email match green). Registration (`Record` production) runs after that gate; a failed email verification never renders the password step and never produces a `Record`.
- **Email verification design (user-confirmed; this ticket commits to server-side blind compare).** Email verification precedes registration: the blinded `email_lookup` index is computed server-side, never client-side, with the HMAC key held in OpenBao Transit (non-exportable). Client-side `TrimEmail` + server-side `BlindIndex` compare: the client sends only the normalized email; the server folds with `NormalizeEmail` ([subject.go](../../apps/core/internal/authz/subject.go#L74)) and compares the `BlindIndexEmailLookup` tag ([enrollment_bun.go](../../apps/core/internal/authz/enrollment_bun.go#L184)). No email index material is computed, stored, or transmitted by the client.
- **Generic denial discipline (kept).** All accept failures — including envelope rejection — collapse onto the one generic denial (`GENERIC_ACCEPT_DENIAL`, [api.ts](../../apps/admin/src/lib/admin-accept/api.ts#L45)); the page renders no field-specific or oracle-revealing error. The token remains the capability (D6(e)); no session is required or accepted pre-accept.
- **Boundary summary.** Page owns email + password forms + OPAQUE client registration wiring into `Record`; Core/Signal own envelope verification; Ops owns the accept handoff. This ticket is the page + client-submit half of the seam only.

## Plan

1. Add the password step to the accept page: password (+ confirm) field gated on email verification passing, local strength/confirm validation, plaintext never transmitted.
2. Wire OPAQUE client registration: produce `Record` from email + password via the Signal OPAQUE client after verification passes; extend `acceptAdminInvite` so the POST body carries email + `Record`.
3. Add tests: OPAQUE registration produces a non-empty envelope from email + password; accept POST body contains `Record` + email; verification-failure path renders no password step and sends no `Record`.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-11-05 | Letter `k` under TKT-277; slug `accept-password-opaque-registration` | User confirmed the letter; next letter `j` is already taken by TKT-277j, so `k` is the next free letter for a new child under 277 | Any other letter — collides with an existing 277 child or breaks the lettered-child ordering |
| 2026-11-05 | Page + client-submit half only; Core/Signal/Ops halves named out of scope | The gap is precisely the missing client-produced `Record` — Core already requires it and fails closed without it; widening into the envelope verifier or the edge handoff would duplicate owned seams | Rebuilding Core verification or the Ops handoff — duplicates [TKT-277d](TKT-277d-journey-rest-reimplementation.md)/Core ownership and hides the actual gap |
| 2026-11-05 | Email verification precedes registration; blind index server-side only, key in OpenBao Transit | User-confirmed design; computing `email_lookup` client-side would expose the HMAC key in the browser and let any forged client mint valid tags | Client-side index computation — leaks the key and breaks the blind-index trust model |

## Acceptance criteria

<!-- AC STANDARD: each AC names ONE checkable outcome with its own pass bar (exact command + expected output/exit). No manual/eyeball checks. -->

- [ ] AC1 — OPAQUE registration test green with envelope produced: `cd apps/admin && npx jest src/lib/admin-accept --watchAll=false -t "produces a non-empty Record from email and password"` exits 0 and the named test passes (envelope non-empty).
- [ ] AC2 — Accept POST body contains `Record` + email: `cd apps/admin && npx jest src/lib/admin-accept --watchAll=false -t "sends Record and email in the accept POST body"` exits 0 and the named test passes (parsed fetch body carries both `email` and `Record` keys).
- [ ] AC3 — Full admin app suite green: `npx nx run admin:test -- --watchAll=false` exits 0 with 0 failing suites.
- [ ] AC4 — No plaintext password on the wire: `cd apps/admin && npx jest src/lib/admin-accept --watchAll=false -t "never sends the plaintext password"` exits 0 and the named test passes (request body contains no password field).

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| --- | --- | --- | --- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-277k)

| File | Change | Commit SHA |
| --- | --- | --- |
| `docs/tickets/TKT-277k-accept-password-opaque-registration.md` | New ticket (cut) | <SHA at commit> |
| `docs/tickets/README.md` | Mirror index row for TKT-277k in the 277 family | <SHA at commit> |

## Risks / open questions

- No existing password field on the page — this is the first credential input on the accept surface; wrong handling leaks the one secret the OPAQUE design exists to protect. Mitigation: password lives only in client memory, is handed only to the OPAQUE client, and AC4 asserts no plaintext on the wire.
- Double-submit / CSRF: the same-origin proxy + `X-CSRF-Token` work landed separately on 2026-11-05 — this ticket consumes it as-is and does not rebuild it; if that surface changes, the POST shape here must be re-verified against it.
- OPAQUE client availability from `apps/admin`: the Signal OPAQUE client surface must be reachable from the admin origin at registration time — if no browser-callable client exists yet, step 2 of the Plan becomes a client-library build, not just wiring, and the ticket must be re-cut with that scope.
- Open question: tenant-local `Record` for the B1 first-admin branch (no tenant exists pre-accept) — the envelope's tenant binding for first-admin accept is named in [tenant_invite.go](../../apps/core/internal/authz/tenant_invite.go#L75) as tenant-local; the implementer must confirm which tenant id the first-admin `Record` binds to before step 2 lands.
