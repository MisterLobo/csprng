# Ticket: TKT-125r — KEK_identity leg: storage, transport, and unwrap wiring

- **Type:** feature
- **Priority:** P1
- **Tags:** crypto, backend, frontend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-10-12
- **Linked sessions:** `docs/sessions/2026-10-12.md`

## Goal

The login ceremony completes the identity leg end-to-end: `KEK_identity` is stored on the birth path, fetched on the login path, mapped by the web client, and unwrapped by `unwrapKekIdentity` — with no placeholder blob and no fabricated `wrapKid`. After this ticket, `loginUnwrap` advances past `unwrapKekIdentity` to the CRK leg on the live path.

## Background / context

The live smoke test for TKT-257 walked the login ceremony leg by leg and fixed/exposed two things:

1. **Fixed (rootKEK leg):** the birth path sealed with the register-time `sub` (the email, per `auth.service.ts:417` `sub: input.sub` echo) while the unwrap used the login-time subject (the tenant users-row id). Both the HKDF info and the AAD contain `sub`, so the derived wrapping key and the AAD diverged — every login failed `crypto: aead open failed`. Fixed in the working tree by re-staging the export key with the login subject (`login/page.tsx:138`).
2. **Exposed (this ticket):** the ceremony now dies at `unwrapKekIdentity` (`ceremony.ts:892` → `loginUnwrap` at `:1176`) because the KEK_identity blob **does not exist anywhere below the browser**:
   - `apps/core/migrations/000033_l1_key_fetch_columns.up.sql` (TKT-125f) added three columns to `tenant_template.users` — `wrapped_rootKEK`, `rootKEK_wrap_salt`, `wrapped_rootKEK_nonce` — plus `wrapped_crk`/`wrapped_crk_nonce` from `000031` (TKT-125 Phase-1). Its header names exactly which pins it implements: TKT-125c (R5a rootKEK wrap) and TKT-125d (registry row 7 provider-KEK wrap). **No identity-row-5 wrap.**
   - The Go model (`apps/core/internal/models/tenant_identity.go:118-200`) mirrors exactly those five fields — no `WrappedKekIdentity`.
   - The wrapped-keys DTO carries those five positions on store and fetch; no kekIdentity field exists on either leg.
   - The web client therefore maps `wrappedKekIdentity: makeBlob('', '')` (`login/page.tsx:168`) — an honest reflection of the gap, not a one-layer bug.

The schema is **pin-driven** (pin ticket → model field → `migrate diff` SQL → gateway positions → client producer). The registry row 5 wrap (KEK_identity under rootKEK) never landed its pin slice — its unwrap wiring was TKT-125e/125i, still open — so every layer is consistently missing it. The client ceremony already *produces* the blob (`wrapKekIdentity` + `buildIdentityWrapAad` exist; the birth handoff carries `wrappedKekIdentity`); the post-join store drops it because the store contract has no field for it.

Also folded in: the page's `makeBlob` fabricates `wrapKid: 'placeholder'` for all blobs, and `fromBlob` validates the kid presence-only (`handoff.ts:233`). The unwrap rebuilds the AAD from ctx and ignores the blob's kid, so the fabrication is inert today — but it is the same anti-pattern shape as the TKT-257 F2 finding (a boundary value that looks checked but isn't).

## Scope

- In scope:
  - Go model: `WrappedKekIdentity` + `WrappedKekIdentityNonce` on `TenantUser` (nullable, `nullzero`, no default — the 000033 nullability ruling)
  - `migrate diff`-generated migration for the two columns (never hand-written; migration-policy Go-first)
  - Gateway DTO: two positions on the store request AND the fetch response; service forwarding
  - `post-join-ceremony.ts`: send the handoff's `wrappedKekIdentity` (+ nonce) in the store body
  - `login/page.tsx`: map the real fields instead of `makeBlob('', '')`; build the kid from ctx via a shared helper; `fromBlob` validates kid equality (fail loud) instead of presence-only
  - Absent-leg semantics: a row sealed before this ticket has NULL kekIdentity → reads as absent → deferred, never a fabricated blob (the TKT-125o 6-8/9-11 ruling)
- Out of scope / non-goals:
  - The real rootKEK derivation (`deriveRootKekFromOpaqueExport`, TKT-070 / ADR-017 pin) — this ticket plumbs the identity leg for whatever rootKEK the ceremony runs with (zeros today)
  - The provider leg (landed: TKT-125d/125o)
  - The CRK leg (already stored as `wrapped_crk`; its unwrap is 125i's remaining wiring once the identity leg lands)

## Plan

1. **Model first** (`backend-lead` + `database-modeling`): add the two fields to `TenantUser` in `apps/core/internal/models/tenant_identity.go`.
2. **Generate the migration** (`database-modeling`): `migrate diff` on the pgtest venue (`postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest`) produces the ALTER file; never hand-write. Assert the venue before use; a missing venue is a stop-line, never an improvised fallback.
3. **Gateway contract** (`backend-dev`): store + fetch positions in `dto.ts`, forwarding in `auth.service.ts`, empty-position denial preserved (TKT-125k ruling: an empty position must not clobber).
4. **Birth write** (`frontend-dev`): `post-join-ceremony.ts` sends the handoff's `wrappedKekIdentity`; read-before-write semantics unchanged.
5. **Login read + kid discipline** (`frontend-dev`): the page maps the real fields; the kid is built from ctx through a shared helper (one source of truth, the `classifyServedProviderHalves` pattern); `fromBlob` validates equality and fails loud on mismatch.
6. **Absent-leg fixtures**: rows sealed pre-this-ticket (NULL kekIdentity) read as absent → deferred; pinned in specs.
7. **Specs**: model parity (`TestTenantModelsParityWithTenantTemplate`), gateway DTO round-trip, post-join store body, page mapping + kid validation, and a jest-level end-to-end through a fixture response completing `loginUnwrap` past the identity leg.
8. **QA gate** (owner: testing + QA agents): run `go test ./...` (core, with coverage) and the gateway + web scoped suites; record in `## Audit`.
9. **Lead close-out** (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-12 | Cut as TKT-125r under the 125 family | The gap is the next slice of the login-ceremony saga (125e/125i's unlanded identity leg) and inherits its decomposition conventions; a standalone number would hide that lineage. | New top-level number (rejected: the child map under 125 is where this belongs; a new parent would orphan the lineage and the 125i cross-references). Fold into TKT-125i (rejected: 125i is the web-only unwrap wiring; this slice's centre of gravity is the Go model + migration + gateway contract — different lanes, different close bars). |
| 2026-10-12 | Kid is built from ctx and VALIDATED by `fromBlob`, not carried from the wire | The wire response has no kid field and adding one is more surface for no gain — the kid is fully derivable from ctx (`buildWrapKid(tenantId, 'identity')`), so the page builds it through a shared helper and `fromBlob` compares equality and fails loud. A fabricated `'placeholder'` passing a presence-only check is the same "looks checked, isn't" shape the TKT-257 F2 amendment removed from the provider leg. | Carry the kid as a sixth response position (rejected: derivable from ctx — the extra field is transport surface that can itself drift). Keep presence-only validation (rejected: the current placeholder proves it never fires; equality is two lines and turns a wrong-tenant blob into a loud `crk: invalid blob`). |
| 2026-10-12 | Nullable columns, no default, absent-leg reads as deferred | Follows the 000033 nullability ruling verbatim (NOT NULL would force a dummy wrap or couple the auth ceremony to the key ceremony) and the 125o absent-position ruling (empty is a legitimate pre-wrap state, never a fabricated blob). Rows sealed before this migration are NULL by construction, so absent handling is not an edge case — it is the initial state of every existing user. | NOT NULL with a backfill (rejected: fabricates wrap values for rows that were never sealed). Required-on-fetch (rejected: collapses every pre-ticket user onto the generic miss and re-breaks their login). |

## Acceptance criteria

- [ ] **AC1** — model parity: `go test ./apps/core/... -run TestTenantModelsParityWithTenantTemplate` exits 0 with the two new nullable bytea columns present in both the model and `tenant_template`.
- [ ] **AC2** — the migration is engine-generated: the new `apps/core/migrations/*` file's ALTER statements match the model fields byte-shape (nullable bytea, no default), and the chain applies clean on the pgtest venue; no hand-written SQL in the diff.
- [ ] **AC3** — gateway round-trip: the gateway scoped suite (`npx nx run gateway:test`) exits 0 with a store→fetch cycle carrying `wrapped_kek_identity` + nonce through both legs, and an empty position still denies rather than clobbers.
- [ ] **AC4** — birth write: `npx nx run @csprng/web:test --testPathPatterns='src/lib/auth/post-join-ceremony'` exits 0 with the store body asserting the handoff's `wrappedKekIdentity` ct + nonce are sent verbatim.
- [ ] **AC5** — login read + kid: the web scoped suite exits 0 with (a) the page mapping the real fields — a fixture response with a real kekIdentity blob produces a blob whose ct/nonce equal the wire values and whose kid equals `buildWrapKid(tenantId, 'identity')`; (b) `fromBlob` throwing `crk: invalid blob` on a kid mismatch; (c) an absent (empty) kekIdentity reading as deferred, never fabricated.
- [ ] **AC6** — ceremony advances: a jest-level end-to-end through the mapped fixture response completes `loginUnwrap` past `unwrapKekIdentity` to the CRK leg (the next failure, if any, is at `unwrapCrkUnderKekIdentity`, not the identity leg).

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

<Commands run and their evidence.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `<command>` | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only)** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- **The placeholder rootKEK is still zeros.** This ticket lands the plumbing, not the key: after it, the ceremony unwraps a zeros rootKEK and a zeros-derived KEK_identity until TKT-070's `deriveRootKekFromOpaqueExport` pin lands. Do not read a green AC6 as a working key flow.
- **Existing sealed rows are NULL on both new columns** — every pre-ticket user. The absent-leg path (deferred) is the steady state until each user re-births; the re-birth trigger is 125i's read-before-write logic and must NOT fire for a row that is sealed-but-legless (same trap the two-position `hasStoredBlobs` gate already avoids for the consumer leg).
- **Store is UPDATE-only with empty-position denial** (TKT-125k): a client that has not been rebuilt sends no kekIdentity — the denial semantics must distinguish "old client" from "clobber attempt" without oracling.
- The gateway fetch's per-leg mapping (required 1-5, optional 6-11 in TKT-125o) gains two more positions — the required/optional split must be re-ruled so an absent kekIdentity is not a seam violation.
