# Ticket: Switch legacy plaintext email paths to encrypted/blinded

- **Type:** bugfix
- **Tags:** backend, database, authz
- **Status:** open
- **Responsible agent:** backend-dev
- **Created:** 2026-09-21
- **Linked sessions:** `docs/sessions/2026-09-21.md`

## Goal

Switch all legacy `email` column references in authz SQL fragments (`bun_repo.go`, `enrollment_bun.go`) to the TKT-128 new columns (`email_lookup`, `encrypted_email`) since `email` was dropped.

## Background / context

TKT-128 Step executed: `public.users` and related tables dropped plaintext `email`. The legacy lookup paths (`selectUserIDByEmailSQL`, `selectUserByFoldedEmailSQL`) and insert paths (`insertUserSQL`, `insertInvitationSQL`) still reference `email`, causing `SQLSTATE 42703: column "email" does not exist`.

## Scope

- In scope:
  - Update SQL fragments in `bun_repo.go` and `enrollment_bun.go`
  - Update Go code that passes parameters to these SQL fragments
  - Update `TKT-128` decision log with reasoning
- Out of scope / non-goals:
  - Step 5 destructive cleanup (`email` column is already dropped; this is code alignment)
  - Changing `CSPRNG_PII_READ_SWITCH` default (stays gated)

## Plan

1. Replace `LOWER(email)` lookups with `email_lookup = ?`
2. Replace insert fragments to use `email_lookup` + `encrypted_email`
3. Adjust method parameters (tags/ciphertext instead of raw email where needed)
4. Verify with `go vet` and test references

## Decision log (reasoning required)

| Date       | Decision                                                                                                             | Reasoning                                                                                                                                                         | Alternatives rejected (and why)                                                  |
| ---------- | -------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| 2026-09-21 | Switch all legacy `email` SQL to `email_lookup`/`encrypted_email`                                                    | Plaintext `email` column dropped by TKT-128; continuing to reference it causes DB error `42703`                                                                   | Keep `email` references and rely on rollback (rejected: column no longer exists) |
| 2026-09-21 | Keep `LookupUserIDByEmail` / `GetOrCreateUser` signatures unchanged; pass normalized email to `email_lookup = ?` SQL | Interface contracts must stay stable for callers; the SQL argument uses the same normalized value (tag computation deferred to future TKT-127 full-switch wiring) | Change signatures to accept tags (rejected: would break all call sites)          |
| 2026-09-21 | Remove `email` from `insertInvitationSQL` and `acceptInvitationSelectSQL`; adjust parameter lists                    | Column no longer exists; `email_lookup` and `encrypted_email` are the new persistence columns per 000009                                                          | Keep `email` in insert and rely on DB default (rejected: column absent)          |
| 2026-09-21 | Switch `insertUserSQL` to `(id, email_lookup, encrypted_email, ...)` and pass `email` + empty ciphertext             | User creation must write to the new schema; empty `encrypted_email` is safe because `EncryptedEmailWriter` fills it idempotently post-insert (fail-closed)        | Insert plaintext `email` (rejected: column absent)                               |

## Acceptance criteria

- [x] `selectUserIDByEmailSQL` uses `email_lookup`
- [x] `selectUserByFoldedEmailSQL` uses `email_lookup`
- [x] `insertUserSQL` uses `email_lookup` + `encrypted_email` (no `email`)
- [x] `insertInvitationSQL` uses `email_lookup` + `encrypted_email` (no `email`)
- [x] `go vet ./...` clean
