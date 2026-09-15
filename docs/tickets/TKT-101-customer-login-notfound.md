# Ticket: Regular user login fails — GetRecord not-found (no record under login sub)

- **Type:** bugfix
- **Tags:** backend, security
- **Status:** in-progress
- **Responsible agent:** backend-auth
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Related tickets:** TKT-070 (OPAQUE layer), TKT-080 (bootstrap credential), TKT-100 (email→UUID at exchange; enrollment-edge normalization residual), TKT-051 (client journey)

## Goal

A registered regular user/customer can log in: the login sub resolves to the enrolled OPAQUE record. No silent failures; no-enumeration preserved.

## Background / context

User-reported 2026-09-15 (corrected: NOT a B1 admin — a regular user/customer account), live log:

```
INFO server/handlers.go:229 record grpc getrecord {"sub_fingerprint": "30b2…c344", "tenant": "unknown", "outcome": "not-found", "latency_ms": 8}
```

`not-found` at `GetRecord` means the OPAQUE record lookup misses before any password check. Prime suspects (unproven — agent to confirm with evidence): (a) enrollment never wrote a record for this user (signup completed client-side but `PutRecord` failed/dropped — check the C1 register path and server logs around enrollment); (b) key mismatch between enrollment and login — TKT-100's recorded residual: enrollment submits the raw form while exchange accepts any case, so `User@X.com` at signup vs `user@x.com` at login are different record keys (case/whitespace normalization edge); (c) record landed under a different sub form (UUID vs email) than the login presents. B1-grant theory withdrawn (wrong account class — grant CLI untouched by this flow).

## Scope

- In scope:
  - Trace the customer signup→login path with evidence (register request sub → `PutRecord` key written → stored `opaque_records` rows for this user → login-presented sub → `GetRecord` key): identify the exact miss (no record vs key mismatch) with queries/logs, not assumptions. Read-only on live state (SELECTs only).
  - If the fix is small and owned (e.g. enrollment-side normalization to match TKT-100's exchange rule, lookup-key parity, surfacing a swallowed `PutRecord` failure): implement + hermetic tests + gates.
  - Preserve no-enumeration and the token/frozen-vocabulary contracts throughout.
- Out of scope / non-goals:
  - B1 grant/enrollment ceremony (withdrawn theory — different account class, untouched by this flow).
  - Real SMTP/vendor email; changing OPAQUE record key scheme without proof.
  - Workspace-switcher work (separate thread).

## Plan

1. backend-auth: diagnose with evidence; implement only if small/owned, else return diagnosis + options (work under this ticket, append decisions with reasoning to Decision log).
2. backend-testing/backend-qa: gates on touched packages if code changed.
3. Supervisor: verify, owner commit, index, session.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                                       | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             | Alternatives rejected (and why)                                                                                                                                                                                                                                                                                                            |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 2026-09-15 | (Supervisor) New TKT-101 separate from TKT-070/082/100                                                                         | Distinct symptom (record-layer miss, pre-password) at a distinct boundary (GetRecord, not exchange/mint); TKT-082 is done, TKT-100 is done. One defect per ticket.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | Folding into TKT-070 (rejected: broad in-progress layer ticket; this needs its own gate) / TKT-082 (rejected: done; grant CLI may be only adjacent)                                                                                                                                                                                        |
| 2026-09-15 | (backend-auth) VERDICT: record EXISTS but unservable — missing identity/membership binding, not no-record and not key-mismatch | Live read-only SELECTs prove it: `public.opaque_records` holds the user's row (`admin@test.com`, reclen 192, `tenant_id=NULL` — the write succeeded, key is the raw lowercase form); `public.users` holds exactly one row (`founder@your-org.com`) so NO users row exists for the login email; `public.memberships` holds ZERO rows so `DeriveTenancy` denies with `ErrNoTenancy` for this sub. Login `ResolveRecord` requires record-hit AND tenancy (`recHit && tenOK`, `records.go:272`) — tenancy denies → `found=false`, `outcome=not-found`, `tenant=unknown`, exactly the reported log line. Hypothesis (a) no-record is refuted (row present); hypothesis (b) case-mismatch is unnecessary to explain this incident (stored key and presumed login form agree byte-exact; and with no users row EVERY case variant denies identically, so the tenant-gate denial dominates regardless). The nil tenant is the `PutRecord` `ErrNoTenancy→nil` branch (`record_grpc.go:292-294`): correct per the TKT-100 discipline, but fatal here because nothing ever creates the identity. | Treating as key-mismatch (rejected: no byte divergence observed; normalizing keys would fork legacy rows without fixing this login) / treating as swallowed PutRecord failure (rejected: row exists with full 192-byte record; Core write path returns `UNAVAILABLE` on failure, Signal propagates with `?` — no silent drop on this path) |
| 2026-09-15 | (backend-auth) Root cause placed at the C1 self-signup path: OPAQUE enroll is the ONLY write, no users/membership write exists | Code-path trace: web `register/page.tsx:54-68` calls only `registerStart`/`registerFinish` (no journey/invite/user-create call); gateway `parseEnrollBody` forwards `sub` verbatim (no trim/lower, `dto.ts:328`); Signal `finish_registration` forwards `req.sub` verbatim to Core `put_record` (`service.rs:149`); Core `PutRecord` binds tenancy via `DeriveTenancy` which denies for unknown emails → stores `tenant_id=NULL`. So a self-enrolled customer permanently carries a nil-tenant record + no identity, and every login denies at the tenant gate before any password check. Membership-first flows (invite/B1) are unaffected: users row exists at enroll time so `PutRecord` binds the real tenant and login serves.                                                                                                                                                                                                                                                                                                                                                   | Fixing inside `ResolveRecord`/gate (rejected: the gate is the TKT-100 stale-record invariant — a nil-tenant carve-out would authorize any orphan row against any derived tenancy)                                                                                                                                                          |
| 2026-09-15 | (backend-auth) NO code change in this slice — fix needs a product decision, returned as options                                | All candidate small fixes are either foreign-owned, contradicted by evidence, or security-regressing: (1) enrollment-side normalization lives in gateway `dto.ts` / web pages (gateway+frontend owned, outside backend-auth scope) AND would not fix this incident (keys already match); (2) `record_grpc.go` is dirty with other slices' work — touching it violates the dirty-workspace rule; (3) relaxing the nil-tenant gate was explicitly rejected in TKT-100 with reasoning (guts stale-record protection). The real fix — who creates the users row + membership/tenant for a self-signup (auto-provision on enroll? journey C1 completion? invite-required?) — is a product/ARC decision, so per ticket §3 no bulk mutation and no speculative schema/data change. Options recorded in Risks. Residual case-edge (TKT-100 enrollment normalization) stays a follow-up, still unproven as an incident cause.                                                                                                                                                                  | Speculative normalization-in-Core fix (rejected: record keys must stay byte-exact per TKT-100 or PAKE identifiers fork; evidence shows no mismatch here) / backfill users+membership rows now (rejected: inventing tenants/roles for live users without product authority; no-enumeration + RBAC implications)                             |

## Acceptance criteria

- [x] Root cause proven with evidence (missing record vs key mismatch — queries/logs, not assumptions). (Record EXISTS, nil-tenant, zero memberships/users rows — identity/membership binding missing, not a key mismatch. Diagnosis by backend-auth with read-only DB evidence.)
- [ ] Fix vehicle WIRED: TKT-102 unit (`803b24b`) + TKT-104 live path (`bd9d12b`). Remaining: operator DELETE + re-register per orphan (exact 5-step procedure in TKT-104; DELETE only at your explicit request) + live login proof. Say the word and I'll walk you through the two accounts.
- [ ] Regular user login succeeds end-to-end (test-pinned; live confirmation where possible).
- [ ] No-enumeration + token/frozen-vocabulary contracts hold.
- [ ] `go test` green + `go vet` clean on touched packages (if code changed).
- [ ] No new dependencies.

## Verification

backend-auth diagnosis evidence (2026-09-15, read-only — zero INSERT/UPDATE/DELETE, no restarts, no mail):

- Dev DB (`postgres://csprng@localhost:5432/csprng`, SELECTs only):
  - `SELECT sub, tenant_id, length(record), created_at, updated_at FROM public.opaque_records` → 2 rows: `admin@localhost.dev` (192B, NULL tenant) and `admin@test.com` (192B, NULL tenant, single write — `created_at == updated_at`). Record EXISTS under the login key form.
  - `SELECT id, email FROM public.users` → 1 row (`founder@your-org.com`). No users row for either enrolled email.
  - `SELECT * FROM public.memberships` → 0 rows. No membership exists for anyone, so `DeriveTenancy` denies (`ErrNoTenancy`) for every non-B1 sub.
  - `SELECT lower(sub), count(*) … GROUP BY 1 HAVING count(*)>1` → 0 rows (no folded-key collisions; no mixed-format evidence).
- Code paths (static reads): web register sends raw `email` (`register/page.tsx:54-68`); gateway forwards verbatim (`dto.ts:328`, `validateSub` length-only); Signal forwards verbatim (`service.rs:142-149`, `records.rs:88-109`); Core `PutRecord` stores nil tenant on `ErrNoTenancy` (`record_grpc.go:292-294`); login `ResolveRecord` requires `recHit && tenOK` (`records.go:272`) → `found=false` / `not-found` / `tenant=unknown`, matching the reported log byte-for-byte in shape.
- No-failure-swallow check: Core write errors return `recordUnavailable`; Signal uses `?` propagation on `put_record` (`service.rs:149`) — the write visibly succeeded here anyway (row present).
- Adjacent defect NOTED, not touched (Signal-owned): `records.rs:97,106` uses `.expect("failed to contact server")` / `.expect("put_record failed")` — a Core outage during enrollment panics the Signal worker instead of failing closed `UNAVAILABLE` (also the commented-out sub validation, `records.rs:62-64,89-91`, dead code). Referred to the Signal owner; backend-auth touches no `apps/signal` files.
- Gates: no code changed → no `go test`/`go vet` run owed by this slice (nothing to gate); ticket AC `go test`/`go vet` applies only if a fix slice lands.

## Risks / open questions

- If B1 admins genuinely have no enrollment path, the fix is a ceremony design decision (who sets the first credential, how the grant links to it) — needs user/product input, not just code.
- Normalization edge from TKT-100 (enrollment submits raw form; exchange accepts any case) remains a LATENT residual, not this incident's cause: keys agree here. Still worth the planned enrollment-edge normalization follow-up (gateway/web owned) before a mixed-case signup reproduces this shape via a different mechanism.
- Workspace is dirty with other slices' work; stage only owned files.
- FIX OPTIONS (product decision required — no bulk mutation per ticket §3):
  - A. Self-signup provisions identity: C1 register completion creates `users` row + tenant + membership (new tenant per customer? join which tenant?), THEN enroll binds it. Heals new signups; affected rows need re-enrollment (record re-Put under bound tenant) — re-enrollment is per-user action, not a migration.
  - B. Invite-gated signup only: disable open self-enroll; every customer enters via invite (membership-first, like B1) so `PutRecord` always binds. Simplest invariant, but kills self-serve.
  - C. Orphan-record adoption ceremony: explicit operator/user-confirmed flow binding existing nil-tenant rows to a chosen tenant (NOT an automatic backfill — auto-binding invents authorization).
- Signal `.expect()` panics on the enroll write path (`records.rs:97,106`) need a Signal-owner fix ticket (fail-closed `UNAVAILABLE`, restore sub validation); today's incident did not go through that path (write succeeded).
