# Ticket: PII-at-rest data model restructuring

- **Type:** feature
- **Tags:** backend, security, database
- **Status:** in-progress
- **Progress:** DESIGN-ONLY (6 design ACs, 4/6 checked 2026-09-21; 7 deferred trackers moved out of ACs). Checked: construction, users model, opaque model, login flow — design text complete in-ticket (Data model changes + Login flow + decisions) with impl gaps owned by TKT-128. Open: invitations scope (per-tenant unique vs implemented global — needs a real design section, AC line alone is thin), SMTP decrypt site + L3 ceremony (principle documented, site undesigned). Boxes reflect design-met only; stays `in-progress`.
- **Responsible agent:** backend-dev, database-modeling
- **Created:** 2026-09-19
- **Linked sessions:** `docs/sessions/2026-09-19.md`
- **References:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md`, `apps/core/migrations/000003_rbac_membership.up.sql`, `apps/core/migrations/000005_opaque_records.up.sql`

## Goal

Restructure the data model so **no plaintext PII (especially email) is stored in the database**. All PII columns replaced with blind indexes (for lookup) + encrypted ciphertext (for recovery). Server can match but not read PII.

**This is a prerequisite for TKT-125** — L1 key infrastructure cannot protect data that is structurally stored as plaintext.

## Background / context

Current state — tables storing plaintext email/PII:

| Table                       | Column     | Migration  | Issue                        |
| --------------------------- | ---------- | ---------- | ---------------------------- |
| `opaque_records`            | `sub` (PK) | 000005:57  | Email as PRIMARY KEY         |
| `public.users`              | `email`    | 000003:89  | Platform user email (UNIQUE) |
| `public.invitations`        | `email`    | 000003:278 | Invitation recipient email   |
| `public.bootstrap_sessions` | `sub`      | 000008:3   | Bootstrap session sub        |

**Note:** `tenant.consumers` currently has NO email column — only `display_name` and status. Consumer PII (name, address, DOB, etc.) is designed in this architecture ticket but schema migration implementation is deferred to TKT-128.

Additionally:

- JWT tokens carry `sub` (currently email in some flows)
- Audit logs reference `actor_id` (may be email)
- Sessions may key off email

## Scope

### In scope

- Replace all plaintext email columns with blind index + encrypted ciphertext
- Adopt existing `users.id` (random UUID, already in use) as canonical user identity; add `opaque_records.user_id` FK for login-time resolution (no new identity column, no UUID migration)
- Migrate JWT tokens to use UUID sub (not email)
- Blind index for login lookup (HMAC-SHA256 with platform pepper)
- Migration scripts for existing data
- Rollback plan for each step

### Out of scope

- Implementation (code, migrations, backfill, dual-write, read switch, cleanup) — owned by TKT-128 (Phase 2); this ticket is architecture/design only
- L1 key encryption implementation (TKT-125)
- L2/TRK infrastructure (TKT-124)
- Booking PII blinding (TKT-125)
- Frontend changes — none required: login HMAC is server-side via Transit, so no client change ships in this ticket (separate tickets own any future client crypto)

### Rollback plan (per phase)

| Phase                                       | Change                                                                    | Abort / rollback                                                                                                                  | Point of no return                                                                              |
| ------------------------------------------- | ------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------- |
| 1. Add columns                              | Nullable `email_lookup`, `encrypted_email`, `user_id` alongside plaintext | Drop added columns (`down` migration); readers still on plaintext                                                                 | None — additive only                                                                            |
| 2. Backfill                                 | Populate blind indexes + ciphertext via CLI (dry-run first)               | Re-run (idempotent by email); fix source rows, never hand-edit tags                                                               | Ciphertext generation needs its key ceremony first (F6) — do not backfill ciphertext without it |
| 3. Dual-write                               | Enrollment writes both plaintext + blind index                            | Disable dual-write flag; plaintext remains source of truth                                                                        | None while reads stay on plaintext                                                              |
| 4. Read switch (`CSPRNG_PII_READ_SWITCH=1`) | Reads move to blind index                                                 | Unset the flag — no redeploy needed; monitor miss-rate spike as abort signal                                                      | Plaintext cleanup (phase 5)                                                                     |
| 5. Plaintext cleanup                        | Drop plaintext email columns                                              | **DESTRUCTIVE — no rollback** (`down` migration warns: data destroyed). Requires dual-read parity proof + backup before executing | This step itself                                                                                |

## Data model changes

### opaque_records (tenant-scoped auth)

```sql
-- BEFORE
CREATE TABLE opaque_records (
    sub         TEXT PRIMARY KEY,        -- "alice@example.com" ← plaintext PII
    record      BYTEA NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- AFTER (both columns coexist with distinct roles; see login flow above)
CREATE TABLE opaque_records (
    sub             TEXT PRIMARY KEY,    -- HMAC blind index: HMAC(email) on the platform
                                         -- mount for login-resolvable rows; HMAC(email:tenant_id)
                                         -- for enrollment-time rows where the slug is known
    tenant_id       UUID REFERENCES public.tenants(id),  -- PRE-EXISTING (000005): enrollment-tenant
                                                         -- audit gate; NULL for B1 admins. NOT new in this ticket.
    user_id         UUID REFERENCES public.users(id) ON DELETE SET NULL,  -- NEW (000010): login-time
                                                         -- resolution FK (HMAC(email) → user_id → memberships → tenant),
                                                         -- required because tenant is unknowable at GetRecord time (R3)
    record          BYTEA NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX opaque_records_tenant_idx ON opaque_records (tenant_id);
CREATE INDEX opaque_records_user_idx ON opaque_records (user_id);
```

**Login flow (server-side HMAC — pepper never leaves OpenBao Transit):**

The client presents the raw email (plus a tenant hint only where the UI already knows it, e.g. tenant login page URL — never trusted for authorization). The server calls Transit HMAC and queries by tag. Clients MUST NOT compute blind indexes: the pepper is not distributed to clients.

| Context                                                      | Server does                                                            | Server checks                                                             |
| ------------------------------------------------------------ | ---------------------------------------------------------------------- | ------------------------------------------------------------------------- |
| Enrollment / backfill (tenant slug known)                    | `HMAC(email:tenant_id)` via Transit                                    | `WHERE sub = HMAC(email:tenant_id)`                                       |
| Login via `GetRecord` (sub-only, no tenant hint — Repair R3) | `HMAC(email)` via Transit → resolve `user_id` → `memberships` → tenant | `WHERE sub = HMAC(email)` on the platform mount, then scope by membership |

Per-path tenant availability: enrollment (`PutRecord`) may carry slug metadata; login `GetRecord` presents only `sub` and tenancy never comes from the caller. The `HMAC(email) → user_id → memberships` resolution path (via the new `opaque_records.user_id` FK) is the login-time escape hatch for R3 — see `opaque_records` design above.

### public.users (global — platform identity)

```sql
-- BEFORE
CREATE TABLE public.users (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email       TEXT,           -- plaintext PII
    display_name TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- AFTER
CREATE TABLE public.users (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email_lookup    TEXT,           -- HMAC-SHA256(email, pepper) for login lookup
    encrypted_email BYTEA NOT NULL, -- AES-GCM(email, L3 platform key), STEADY STATE.
                                     -- L3-owned (2026-09-21 decision): server-mediated identity
                                     -- (login, invites) cannot live under L1 client keys without
                                     -- breaking server-sent mail. SMTP boundary is the sole decrypt site.
    display_name    TEXT,           -- display name (may also be blinded separately)
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX users_email_lookup_uidx ON public.users (email_lookup) WHERE email_lookup IS NOT NULL;
```

**Note:** There is no `tenant_{tid}.users` table. All user identity lives in `public.users`.

### JWT tokens

```json
// Production format (verified): sub is already a UUID string. No token migration needed.
{
  "sub": "3fa85f64-5717-4562-b3fc-2c963f66afa6",
  "tenant_id": "t_9f3k",
  ...
}
```

No BEFORE/AFTER applies: no evidenced production flow mints email-subs. If a legacy email-sub is ever found in the wild, design a bounded dual-accept transition (validators + expiry) then — until then the "token refresh" risk bullet stays parked, not designed.

## Decision log (reasoning required)

| Date       | Decision                                                                                        | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | Alternatives rejected                                                                                                                                                                                      |
| ---------- | ----------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-19 | Blind index = HMAC-SHA256(email, pepper) via OpenBao Transit                                    | Server sends email to Transit, receives HMAC output. Pepper material never leaves Transit.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | KVv2 pepper storage (rejected: server sees pepper), Application-side HMAC (rejected: pepper in app memory)                                                                                                 |
| 2026-09-19 | `public.users.email` encrypted with L3 platform key                                             | Server decrypts for SMTP only. Protects against DB breach.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | Client-side only encryption (rejected: server can't send invitations)                                                                                                                                      |
| 2026-09-19 | `tenant.consumers` PII encrypted with L1 client key                                             | True client-side encryption. Server never has plaintext.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | L3 platform key (rejected: defeats privacy model)                                                                                                                                                          |
| 2026-09-19 | No UUID migration for `users.id`                                                                | UUID already in use. Only email column restructured. Minimal blast radius.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | UUID-as-sub (rejected: unnecessary, tokens already use UUID)                                                                                                                                               |
| 2026-09-19 | `opaque_records.sub` = HMAC blind index, computed per path                                      | Enrollment/backfill rows key `HMAC(email:tenant_id)` where the slug is known; login resolves via `HMAC(email)` on the platform mount → `user_id` → memberships (tenant unknowable at GetRecord time, R3). One PK column, two write-time computations — resolution path, not the column, carries the tenant logic.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                | Separate sub_opaque column (rejected: unnecessary, HMAC already unique per computation context)                                                                                                            |
| 2026-09-19 | Generic email greetings                                                                         | Server decrypts email only for SMTP, not display. No PII in application logic.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | Personalized greetings (rejected: requires server to decrypt for display)                                                                                                                                  |
| 2026-09-19 | `opaque_records` gains `user_id UUID` FK alongside pre-existing `tenant_id`                     | `tenant_id` pre-existed since 000005 (enrollment-tenant audit gate) — it was never this ticket's to reject. `user_id` is additive: login-time tenant unknowability (R3) forces resolution via `HMAC(email) → user_id → memberships → tenant`, which needs the FK. The denormalization (tenant stored twice: directly + via memberships) is justified by the read path, not by redundancy.                                                                                                                                                                                                                                                                                                                                                                                                                        | Single-column designs (rejected: tenant_id alone can't resolve login without a tenant hint; user_id alone loses the enrollment-tenant audit trail)                                                         |
| 2026-09-19 | HMAC blind index mount at `/pii/hmac/pii-blind-index`                                           | Platform-level mount for cross-tenant blind index computation. Not tenant-scoped because login lookup happens before tenant context is known (email → user_id → tenant resolution happens after OPAQUE).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | Per-tenant HMAC mounts (rejected: login needs HMAC before tenant is known, would require client to know tenant first)                                                                                      |
| 2026-09-19 | Read switch via `CSPRNG_PII_READ_SWITCH=1` env var                                              | Allows gradual migration — dual-write in phase 3, switch reads in phase 4 by toggling env var. No code deployment needed for cutover.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            | Hard cutover (rejected: risky, no rollback without redeploy), Dual-read with comparison (rejected: adds latency, complexity)                                                                               |
| 2026-09-19 | Backfill script at `cmd/backfill-pii/main.go` with dry-run                                      | Standalone CLI command for backfilling email_lookup and user_id columns. Supports `CSPRNG_BACKFILL_DRYRUN=1` for safe preview. Runs outside normal request path to avoid impacting production traffic.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | Backfill via migration SQL (rejected: HMAC computation requires OpenBao Transit, cannot be done in pure SQL), Backfill in application startup (rejected: slows startup, couples backfill to app lifecycle) |
| 2026-09-19 | Architect-review corrections incorporated (review: 2026-09-19 session, verdict REQUEST-CHANGES) | The review proved the client-computes-HMAC table, the tenant_id/user_id history, and the L1-key DDL comment contradicted the built migrations and the real GetRecord path; leaving them would send TKT-128 implementers against a forked design. Corrections applied: server-side HMAC login flow, dual-column opaque_records truth, L3-Phase-1-with-expiry key statement, real UUID token format, truthful Progress, per-phase rollback, ACs rewritten with named owners, duplicate decision table removed. Open design debt converted to owned ACs/risks instead of silent gaps.                                                                                                                                                                                                                               | Leave ticket as-was and brief TKT-128 owners verbally (rejected: tribal knowledge rots; the ticket is the context other agents read)                                                                       |
| 2026-09-19 | Slice A (Core dual-write + read-switch) gated and committed as `06981b1`                        | backend-testing PASS (218 authz + 26 models green, 24 new tests green; 7 server failures proven pre-existing via scoped stash) + backend-qa PASS with notes (dual-write non-atomicity documented, rows-affected comment, gate-mirror drift surface — all follow-ups, none blocking). Narrow optional seams kept test doubles compiling.                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | Hold commit for full-suite green (rejected: red is 7/7 foreign-owned; holding blesses nothing and strands the slice)                                                                                       |
| 2026-09-19 | Slice B (gateway) resolved as spec-only `555a701`; QA BLOCK adjudicated as misattributed        | QA flagged enroll-route + base64url hunks, but those are pre-existing TKT-135 worktree state the slice never touched (verified byte-identical); Slice B's own changes (dead-file assessment + 4 contract tests, 4/4 pass) are benign and orthogonal. Gateway inventory proved pure proxy — no HMAC wiring exists or is needed. Commitlint forced ticket ref to body-only (`test(gateway): pii-at-rest proxy contract pins` + `Refs: TKT-127`); subject-case rule trips on uppercase tokens.                                                                                                                                                                                                                                                                                                                      | Commit TKT-135 hunks under TKT-127 (rejected: another ticket's scope) / "fix" the pre-existing base64url expectation (rejected: would ratify foreign contract)                                             |
| 2026-09-21 | QA FAIL → return to `in-progress` (scoped green, repo red, 0/13 ACs)                            | Formal 3-slice gate: backend-testing (authz 218 + models 26 green; server/journey flakes only — TestWireProvisioningSettleErrorHook combined-only, transient server FAIL; full-repo FAIL solely via 3 TKT-129 untracked db/RLS tests requiring live Postgres, foreign to 06981b1/555a701) + backend-qa (vet EXIT 0 dirty tree; 06981b1/555a701 exist; backfill CLI + 000008–000012 DDL all untracked; 0 writers of encrypted_email; 2 MET design-only AC1/AC10, 7 PARTIAL, 4 NOT MET) + database-qa (ordering 000009<000010<000011<000012 correct; users/opaque additive ok; invitations global-unique P1 vs per-tenant AC; no Phase-5 cleanup; audit DDL missing; encrypted_email nullable; rename done-in-tree uncommitted + schema_migrations cleanup absent). Boxes cannot be checked on scoped-green alone. | Mark qa-pass on Slice A/B green (rejected: ACs unmet; No QA = not done; full-repo red + uncommitted DDL blocks close)                                                                                      |
| 2026-09-21 | Re-scope: code lives in TKT-128, this ticket design-only                                        | User direction: implementation (06981b1, 555a701, f72702d, backfill CLI, 000008–000012) attributed to TKT-128 Phase 2; Slice A/B decision rows above kept as history but read as TKT-128 evidence. TKT-127 ACs stay design-level; code/test/schema gate detail lives in TKT-128.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | Keep code slices in TKT-127 (rejected: splits ownership; 128 already tracks the same commits/steps)                                                                                                        |
| 2026-09-21 | Retain design-only ACs (6); deferred trackers moved out of ACs                                  | User direction: ACs keep architecture content (construction, 3 data models, 2 flows). The 7 deferred items (bootstrap, audit, token dual-accept, pepper rotation, HMAC-oracle, consumer-PII ownership, recovery note) moved to Deferred design debt with owners kept — visible without blocking design close. Prior QA counts (0/13: 2 MET, 7 PARTIAL, 4 NOT MET) rebase to 0/6 on the retained set (AC1 + login flow MET design-only; users/opaque/invitations/SMTP PARTIAL).                                                                                                                                                                                                                                                                                                                                   | Keep 13 mixed ACs (rejected: tracker items hold a design ticket open on implementation timelines)                                                                                                          |
| 2026-09-21 | Check 4/6 design ACs already met; status stays `in-progress` (correct)                          | User direction: construction + login flow were QA-verified MET (design text complete: Login flow table + decisions); users + opaque models checked as design-met — AFTER DDLs, L3-expiry note, RLS reference, and decisions all present in-ticket, with prior PARTIAL reasons (nullable impl, no writers, sub rewrite pending, RLS unverified) re-attributed to TKT-128 implementation. Left unchecked: invitations (per-tenant scope exists only as an AC line — no design section, and impl went global-unique, so checking would ratify a contradiction) and SMTP (principle documented but decrypt site + L3 ceremony undesigned). 4/6 < 6/6, so `in-progress` is the correct status; index already `in-progress`.                                                                                           | Check all 6 now (rejected: invitations/SMTP designs incomplete — boxes must reflect met-only) / move back to `qa` (rejected: open ACs remain; No QA = not done)                                            |
| 2026-09-21 | `encrypted_email` L3-owned steady state; L3→L1 re-wrap deleted (not deferred)                   | User challenge sustained: server-sent mail (invites/notifications/reminders) renders server-side, so L1 client keys cannot own this column without breaking SMTP or surrendering L1 plaintext to the server (contradicts TKT-125's own guarantee); per-envelope L1 keys violate the capped matrix (TKT-004); L3 already kills the DB-breach threat and the SMTP-render window exists under either layer. L1 stays scoped to consumers/booking PII. Dissolves the 128↔125 circular block (125 waited on re-wrap design, 128 waited on 125). Remaining: L3 encrypt key + backfill/dual-write encrypt steps + SMTP decrypt site (smaller than any ceremony).                                                                                                                                                       | Keep re-wrap-to-L1 with expiry (rejected: cost with negative value — ceremony + rotation + partial-failure handling to reach a state that breaks mail)                                                     |

## Acceptance criteria (design-level — architecture content only; deferred trackers live below, not as ACs)

- [x] Architecture defines blind index construction: server-side HMAC via Transit (pepper never leaves Transit); `HMAC(email:tenant_id)` where the slug is known (enrollment/backfill), `HMAC(email)` on the platform mount at login with `user_id → memberships` resolution — no client computation
- [x] Data model for `public.users`: `email_lookup` (HMAC) + `encrypted_email` (L3 platform key, steady state) — no plaintext email
- [x] Data model for `opaque_records`: `sub` = HMAC blind index, `tenant_id` (pre-existing enrollment-tenant audit gate) + `user_id` FK (login-time resolution); RLS per the TKT-129 contract (referenced, not re-specified here)
- [ ] Data model for `public.invitations`: `email_lookup` + `encrypted_email` designed (unique-index scope per tenant, NULL semantics for non-email invites) — owner: database-modeling
- [x] Login flow documented per path: enrollment knows slug, `GetRecord` is sub-only (R3)
- [ ] SMTP resolution flow documented: all email sending resolves to `public.users.encrypted_email`, decrypted only at the SMTP boundary

## Deferred design debt (tracked here, owned elsewhere — not ACs, do not block design close)

- [ ] `bootstrap_sessions.sub` migration designed (cutover + backfill inclusion) — owner: database-modeling, landing: TKT-128
- [ ] `audit actor_id` email→UUID migration designed — owner: backend-dev, landing: TKT-128
- [ ] Token dual-accept transition designed (validators + expiry bound) — or the risk bullet deleted if no email-subs exist in production — owner: backend-auth
- [ ] Pepper rotation ceremony designed (owner + re-computation plan across all four tables) — owner: backend-dev with security
- [ ] HMAC-oracle enumeration discipline extended to the new lookup path (generic-denial parity with TKT-102) — owner: backend-auth
- [ ] Consumer PII columns: owner + landing ticket named (resolves the 127→128→125 chain — currently ownerless; proposed: TKT-128, owner database-modeling, date TBD by owner)
- [ ] Recovery model noted: separate ticket, out of scope for this architecture

## Verification

<Schema audit: opaque_records.sub is blind index (no plaintext email), public.users has email_lookup + encrypted_email, invitations has email_lookup + encrypted_email. Login flow documented per path (server-side HMAC). SMTP resolution flow covers all email sending paths.>

## Risks / open questions

- **Migration duration**: Millions of rows may take hours (run during maintenance window?)
- **Encrypted email without L1 key (resolved 2026-09-21 — L3 owns it, no TKT-125 wait):** `encrypted_email` on platform identity (users, invitations, bootstrap) is AES-GCM under the L3 platform key as steady state. L1 client keys cannot serve server-sent mail (invites, notifications, reminders render server-side) — re-wrapping to L1 would either break SMTP or hand the server L1 plaintext, defeating L1's own guarantee; per-envelope L1 keys would also violate the capped key matrix (TKT-004). L1 scope stays where server-never-sees is achievable: tenant consumers + booking PII (TKT-125). The L3→L1 re-wrap ceremony is deleted scope, not deferred debt.
- **Platform pepper rotation**: If pepper changes, all email_lookup values must be recomputed (scheduled ceremony)
- **Cross-service correlation**: External services that key off email need UUID mapping endpoint
- **Token refresh**: Active tokens during migration — dual-accept both email and UUID subs during transition
- **Admin enumeration (accepted)**: `b1_admins` exposes admin UUIDs via DB access. This is information disclosure, not PII exposure. Out of scope for PII-at-rest but tracked for future hardening.
- **Duplicate migration version (RENAMED in tree 2026-09-19 under TKT-129, uncommitted)**: `000009_rls_enforcement.*` → `000011_rls_enforcement.*` and `000010_rls_force_rls.*` → `000012_rls_force_rls.*` (ordering: blind-indexes < user_id < rls < force). Applied-state note: bun keys on full basename, so renamed files re-apply as pending on DBs that recorded the old names — all statements are DO-block-guarded and converge; then `DELETE FROM public.schema_migrations WHERE name IN ('000009_rls_enforcement','000010_rls_force_rls')`. Never apply-then-rename without that cleanup.
- **L3→L1 re-encryption ceremony undesigned (blocks TKT-125 premise)**: decrypt-with-L3, re-encrypt-with-L1, destroy L3 ciphertext — plus bounding the SMTP server-plaintext window against TKT-125's "server never sees plaintext" guarantee. Owner: backend-dev with security.
- **HMAC-oracle enumeration**: deterministic blind indexes create a lookup oracle; the new lookup path must inherit TKT-102's generic-denial discipline. Tracked in ACs (owner: backend-auth).

## SMTP email resolution

The server never stores or reads plaintext email. All email sending resolves to an encrypted column and decrypts with L3 platform key:

```
Email sending flow:
1. Identify target entity (user, provider, consumer, invitee)
2. Resolve to `public.users.id` (UUID FK from booking/invitation/membership)
3. Fetch `public.users.encrypted_email`
4. Decrypt with L3 platform key (from OpenBao Transit)
5. Send via SMTP (generic greeting, no PII in body)
6. Discard plaintext from memory
```

**Resolution paths:**

| Trigger               | Source table                         | FK to users                              | Encrypted column  |
| --------------------- | ------------------------------------ | ---------------------------------------- | ----------------- |
| Invitation            | `public.invitations.encrypted_email` | → `public.users.id`                      | `encrypted_email` |
| User notification     | `public.users`                       | direct                                   | `encrypted_email` |
| Booking reminder      | `tenant.bookings`                    | → `tenant.consumers` → `public.users.id` | `encrypted_email` |
| Provider notification | `tenant.bookings`                    | → `tenant.providers` → `public.users.id` | `encrypted_email` |
| Admin action          | `audit_log.actor_id`                 | UUID → `public.users.id`                 | `encrypted_email` |

**Principle:** The server decrypts email **only at the SMTP boundary** for the specific recipient. It never batches, caches, or logs plaintext emails. The L3 key never leaves Transit — the server sends ciphertext to Transit and receives plaintext only for the SMTP socket.
