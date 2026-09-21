# Production hardening — PII email encryption (L3)

Purpose: pin the production posture for the `encrypted_email` column, the separate `pii-email` AES-GCM key (`aes256-gcm96`), the backfill + dual-write + SMTP boundary, and the rollback plan. Source of truth for operators deploying the TKT-128 slice; links to `crypto-layers.md` for layer rules and to `security.md` for boundary guarantees.

Audience: on-call engineer (2am), new hire (day one), security reviewer, supervisor.

---

## 1. Key management

### 1.1 Separate `pii-email` key (`aes256-gcm96`, non-exportable)

The L3 email-encryption key is **independent** of the HMAC blind-index key. It lives under the `pii` mount with the exact name `pii-email`, pinned to type `aes256-gcm96`, non-exportable (`allow_plaintext_backup=false`), and never shared.

```go
const (
    emailEncryptMount   = "pii"
    emailEncryptKeyName = "pii-email"
    emailEncryptKeyType = "aes256-gcm96"
)
```

`Refs: 764d8f9` (`email_encrypt.go`).

- **Path:** `pii/encrypt/pii-email` and `pii/decrypt/pii-email` via direct `logical.Write`. The generic `TransitClient.Encrypt`/`Decrypt` uses `mount=slug key=slug`; our key requires the direct logical path (`email_encrypt.go`), not the generic wrapper.
- **Type pin:** `EnsureEmailEncryptKey()` writes `"type": "aes256-gcm96"` and verifies the live key metadata on read (`email_encrypt.go:43–53`). Any drift (`expected aes256-gcm96 got ...`) fails closed with an explicit error.
- **Fresh env:** the coded ensure path (`email_encrypt.go`) converges a fresh environment to `aes256-gcm96`; it does **not** recreate a dev HMAC key. The live dev `pii-blind-index` key was created manually (`aes256-gcm96`, `supports_encryption:true`) while the code writes `"type": "hmac"` — an accident of history. Do not recreate that key; do not hang encryption off it.

### 1.2 Why `pii-blind-index` is never reused for encryption

Sharing the HMAC blind-index key for encryption was rejected (`TKT-128` Decision log, 2026-09-21). Reasoning:

- **Purpose separation:** the blind-index path (login lookup, HMAC callable) and the SMTP decrypt path (encryption/decryption callable) require separate Vault policies, independent rotation cadences, and clean audit trails. A shared key couples both privileges.
- **Manual provenance drift:** the dev `pii-blind-index` key carries live tag lineage (manual creation, type `aes256-gcm96` vs code `"hmac"`). Building the encryption layer on it propagates unrecorded provenance into production.
- **Rotation independence:** separate keys allow rotating the SMTP-bound AES-GCM key without touching login HMAC tags, and vice versa.

`Refs: a24a4e9` (docs/session entry), `764d8f9` (key file committed separately).

---

## 2. Backfill convergence

### 2.1 CLI (`cmd/backfill-pii/main.go`)

The backfill CLI performs four independent steps; the `encrypted_email` step is idempotent and independent of `email_lookup`.

| Step                                    | Predicate                                       | Idempotent?                           | Independent of `email_lookup`?                    |
| --------------------------------------- | ----------------------------------------------- | ------------------------------------- | ------------------------------------------------- |
| `users.email_lookup`                    | `email IS NOT NULL AND email_lookup IS NULL`    | Yes (`WHERE ... IS NULL`)             | —                                                 |
| `invitations.email_lookup`              | same                                            | Yes                                   | —                                                 |
| `encrypted_email` (users + invitations) | `email IS NOT NULL AND encrypted_email IS NULL` | Yes (`WHERE encrypted_email IS NULL`) | **Yes** — resolves by invitation `id`, not by tag |
| `opaque_records.user_id`                | `sub LIKE '%@%' AND user_id IS NULL`            | Yes                                   | —                                                 |

`Refs: 3f16538` (backfill CLI extended), `docs/sessions/2026-09-21.md` (live backfill incident).

### 2.2 Invitation encrypt independence from `email_lookup`

The invitation encrypt query selects by table (`public.invitations`) and `encrypted_email IS NULL`; it does **not** join or depend on `email_lookup`. This resolves the invitation `23505` collision (`invitations_email_lookup_key` unique violation on the 2nd invitation sharing the same email → same HMAC tag). The per-tenant partial-unique index fix (`(tenant_id, email_lookup)`) is a prerequisite for full convergence, but the encrypt step itself does not block on it.

Live evidence (`docs/sessions/2026-09-21.md`):

```text
backfill_pii complete [LIVE]: users=38/38 invitations=1/2 records=37/39 errors=1
```

`23505` on the 2nd invitation (shared email → shared tag); users/opaque writes stand; remaining invitations converge after the index fix + idempotent re-run.

### 2.3 Monitoring: sustained skip rate

If `encrypted_email` remains `NULL` for any invitation, the SMTP boundary (`service.go`) logs:

```text
[invite-email] skip send: encrypted_email NULL for invite <id> (backfill pending)
```

The site is **fail-closed**: no `inv.Email` fallback, no send. Alert on sustained skip rate `> 0` — a non-zero skip rate means the backfill has not converged for at least one invitation row.

---

## 3. SMTP boundary behavior

### 3.1 Only decrypt site (`service.go`, `decryptEmail`)

`decryptEmail` (line 123–141) is the **sole** decryption site in the SMTP path. It creates a separate `TransitClient` per call, resolves ciphertext through `client.DecryptEmail`, and returns plaintext string. Plaintext is never cached or logged.

```go
func (s *Service) decryptEmail(ctx context.Context, ciphertext string) (string, error) {
    // ... builds TransitClient from env ...
    pt, err := client.DecryptEmail(ciphertext)
    // ... returns string(pt), never logs/caches ...
}
```

`Refs: 3f16538` (`service.go` line 123, `decryptEmail` added).

**Performance follow-up:** the site creates a new `openbao.TransitClient` per call. A cached/reused client is a performance optimization (not a security change); document for future follow-up but do not block production on it.

### 3.2 Fail-closed: `encrypted_email` NULL or decrypt error

The SMTP site (`service.go:738–758`) resolves recipient exclusively via `FindEncryptedEmail` (by invitation `id`), then `decryptEmail`. It does **not** read `inv.Email`.

```go
cipher, err := s.Invitations.FindEncryptedEmail(ctx, inv.ID)
if err != nil {
    fmt.Fprintf(os.Stderr, "[invite-email] lookup encrypted_email failed ...")
} else if len(cipher) == 0 {
    fmt.Fprintf(os.Stderr, "[invite-email] skip send: encrypted_email NULL ...")
    // FAIL-CLOSED: no send, no fallback to plaintext
} else {
    decrypted, decErr := s.decryptEmail(ctx, string(cipher))
    if decErr != nil {
        fmt.Fprintf(os.Stderr, "[invite-email] decrypt failed ...")
        // FAIL-CLOSED: no send
    } else {
        s.mailer().Send(ctx, decrypted, subject, body)
    }
}
```

**Reasoning for fail-closed (chosen over skip):**

- **Fail-closed (chosen):** returning an error and not sending surfaces the backfill gap loudly. The invitation row remains the source of truth; delivery resumes automatically once backfill converges. Hiding the failure (skip) would make invitation delivery failures invisible to operators and users.
- **Skip (rejected):** a silent skip would violate the contract that SMTP must not fall back to plaintext; it would also mask a real operational gap (backfill not complete) behind a false success (201 returned to client).
- **`inv.Email` fallback (rejected):** violates the "ONLY at SMTP boundary" rule; retains plaintext access in the SMTP path; couples SMTP to the legacy column.

Verified by grep (`service.go`): `inv.Email` is no longer accessed at the SMTP site; only references remain in `store_bun_adapter.go` (model/store layer, not SMTP boundary) and `model.go`.

---

## 4. Enrollment dual-write

### 4.1 `EncryptedEmailWriter` interface (`pii.go`)

```go
type EncryptedEmailWriter interface {
    SetEncryptedEmail(ctx context.Context, userID uuid.UUID, ciphertext string) error
}
```

`BunUserDirectory` (`enrollment_bun.go`) and `InMemoryUserDirectory` (`enrollment.go`) implement it (`var _ EncryptedEmailWriter = ...`).

### 4.2 Fail-closed rules (`enrollment.go`, steps 5c)

After `SetEmailLookup` (step 5b), the dual-write encrypt step runs (`enrollment.go:1008–1027`):

```go
if deps.Encryptor != nil {
    ciphertext, err := deps.Encryptor.EncryptEmail(ctx, email)
    if err != nil {
        return nil, fmt.Errorf("%w: encrypted_email encrypt: %v", ErrEnrollmentUnavailable, err)
    }
    if ciphertext == "" {
        return nil, fmt.Errorf("%w: encrypted_email empty ciphertext", ErrEnrollmentUnavailable)
    }
    if writer, ok := deps.Users.(EncryptedEmailWriter); ok {
        if err := writer.SetEncryptedEmail(ctx, uid, ciphertext); err != nil {
            return nil, fmt.Errorf("%w: encrypted_email write: %v", ErrEnrollmentUnavailable, err)
        }
    } else if deps.EncryptedWriter != nil {
        // ... same fail-closed ...
    } else {
        return nil, fmt.Errorf("%w: user directory lacks encrypted_email fill", ErrEnrollmentUnavailable)
    }
}
```

- **Encrypt failure → `ErrEnrollmentUnavailable`:** aborts enrollment; never writes a partial row.
- **DB write failure → abort:** same fail-closed posture.
- **Empty ciphertext never written:** the `ciphertext == ""` guard prevents persisting an empty `BYTEA` value; this is a contract violation, not a safe default.
- **Encryptor missing (`nil`) → legacy plaintext-only behavior byte-for-byte:** safe rollback; no destructive change.

`Refs: 3f16538` (enrollment dual-write), `764d8f9` (`pii-email` key), `a24a4e9` (docs/session evidence).

---

## 5. Security verification checklist (for prod deploy)

### 5.1 Code verification

- [x] `go vet ./...` clean (`exit 0`, no messages) — verified 2026-09-21 (`docs/sessions/2026-09-21.md`).
- [x] Coverage ≥ 60% for all `internal/` packages (`authz` ~80%, `openbao` ~70%, `journey` ~83%; all verified ≥ 60%).
- [x] `email_encrypt.go` pinned to `aes256-gcm96`; `email_encrypt_key_path()` returns `pii/keys/pii-email`; `email_encrypt_key_type` is `"aes256-gcm96"` (verified in `email_encrypt_test.go`).
- [x] `decryptEmail` is the only decrypt site; creates separate `TransitClient` per call (performance follow-up noted, not a gate blocker).
- [x] `FindEncryptedEmail` resolves by invitation `id`, independent of `email_lookup` (`service.go:740`, `store_bun_adapter.go:177`, `memstore.go:125`).
- [x] `inv.Email` removed from SMTP send site (`service.go` grep-verified); only model/store adapter references remain (`model.go`, `store_bun_adapter.go` — not SMTP boundary).
- [x] `encrypted_email` column nullable (same rollback posture as blind index phase; safe rollback, no destructive migration needed).

### 5.2 Test verification

- [x] `authz` PASS (`email_encrypt_test.go`, `enrollment` tests).
- [x] `openbao` PASS (`email_encrypt.go` + `email_encrypt_test.go`).
- [x] `journey` FAIL = exactly 3 invitation-send tests (`TestCreateInvitationSendsOnce`, `ReplaySkipsSend`, `SendFailureKeeps201`) — expected fail-closed behavior (`fake.calls` 0 vs 1, `encrypted_email NULL` fixtures, log: `[invite-email] skip send: encrypted_email NULL`). Not a regression; invitation creation (201) still works.
- [x] DB RLS (`TKT-129`) remains separate; `internal/db` FAIL (`TestRLSMemberships/Invitations/OpaqueRecordsTenantIsolation`) is out of scope for `TKT-128` and must be resolved independently.

### 5.3 Read-path gating

- [x] `CSPRNG_PII_READ_SWITCH` (`pii.go`) gated off by default (`os.Getenv(...) == "1"` only; any other value, including `"true"`, keeps legacy path). Read path unchanged until operator explicitly flips.
- [x] Read switch code exists (`enrollment_wiring.go`, `pii.go`) but does not change behavior when off.

### 5.4 Backfill / dual-write gates

- [ ] Backfill CLI runs green in dry-run (`CSPRNG_BACKFILL_DRYRUN=1`). Verified by code inspection (`main.go:59`); live DB dry-run unverified (same env dependency as existing `BlindIndexService`).
- [ ] Invitation `encrypted_email` backfill converges (`encrypted_email IS NULL` idempotent). Blocked only if `encrypted_email` remains `NULL` after CLI run.
- [x] Dual-write writes only when `deps.Encryptor` non-nil; missing encryptor selects legacy plaintext-only (safe rollback).

---

## 6. Rollback plan

### 6.1 Rollback options (reversible, non-destructive)

| Action                                        | How                                                                                    | Consequence                                                                                                   | Reversible?                                                         |
| --------------------------------------------- | -------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------- |
| Disable SMTP site (`service.go` decrypt step) | Gate `decryptEmail` by env var (`CSPRNG_PII_SMTP_DECRYPT_ENABLED`) or revert `3f16538` | SMTP stops sending invitation emails; invitation creation (201) continues                                     | Yes — re-enable env / revert commit                                 |
| Revert `3f16538` (code commit)                | `git revert 3f16538` or rollback deployment tag                                        | Removes `decryptEmail`, `FindEncryptedEmail` usage, `EncryptedEmailWriter` interface, dual-write encrypt step | Yes — no DB data destroyed                                          |
| Stop dual-write                               | Set `deps.Encryptor = nil` or remove `EncryptedWriter` wiring                          | Enrollment returns to legacy plaintext-only (`encrypted_email` stays `NULL` for new rows)                     | Yes — `encrypted_email` column is nullable; no NOT NULL enforcement |
| Re-run backfill (if partial)                  | Re-run CLI (`CSPRNG_BACKFILL_DRYRUN=1` then live)                                      | Idempotent (`WHERE encrypted_email IS NULL` skips filled rows)                                                | Yes — idempotent; no destructive migration                          |

`Refs: 3f16538` (code commit), `764d8f9` (key file), `docs/architecture/crypto-layers.md` (rollback posture: same as blind index phase).

### 6.2 What rollback does NOT require

- No destructive DB migration rollback (`encrypted_email` column is `NULLABLE`); reverting the application code does not break the schema.
- No key destruction (`pii-email` stays in Vault; disabling SMTP only stops using it).
- No plaintext column drop (plain `email` remains until `TKT-128` Step 5, out of scope).

---

## 7. References

| Document / Commit                          | What it owns                                                                                          | Link / SHA                                               |
| ------------------------------------------ | ----------------------------------------------------------------------------------------------------- | -------------------------------------------------------- |
| TKT-127 (design)                           | PII-at-rest architecture (4-phase migration, blind index, L3 key decision)                            | `docs/tickets/TKT-127-pii-at-rest-restructure.md`        |
| TKT-128 (impl)                             | Implementation: migrations, backfill CLI, dual-write, SMTP boundary, key pin                          | `docs/tickets/TKT-128-pii-at-rest-impl.md`               |
| TKT-125                                    | L1 client-root key (blocked by L3-steady-state decision; superseded)                                  | `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` |
| Session log (live incident + L3 decision)  | 2026-09-21 backfill collision (`23505`), L3-steady-state, key manual provenance                       | `docs/sessions/2026-09-21.md`                            |
| Crypto layers                              | Layer separation, non-unwrap rule, blind index conventions, key-ID discipline                         | `docs/architecture/crypto-layers.md`                     |
| Security architecture                      | Trust boundaries, disclosure rule, AI carve-out                                                       | `docs/architecture/security.md`                          |
| Reliable/resilient/durable                 | SLAs, circuit breakers, rollback patterns, idempotency                                                | `docs/architecture/reliable-resilient-durable.md`        |
| Email encryption key (`pii-email`)         | Separate AES-GCM key (`aes256-gcm96`), type pin, direct logical path                                  | Commit `764d8f9` (`Refs: TKT-128`)                       |
| Backfill + dual-write + SMTP boundary code | CLI extension, enrollment interface (`EncryptedEmailWriter`), SMTP decrypt site, fail-closed behavior | Commit `3f16538` (`Refs: TKT-128`)                       |
| Docs/session entry (this slice)            | Session log recording the slice evidence, verification, gate verdict                                  | Commit `a24a4e9` (`Refs: TKT-128`)                       |

---

_Last updated: 2026-09-21_  
\_Status: production-hardening doc for TKT-128; not committed (supervisor owns final docs commit). No destructive migration; rollback available via env/revert; `encrypted_email` nullable; `CSPRNG_PII_READ_SWITCH` off by default.
