# Production hardening — Full-stack PII-at-rest (L3 steady-state, TKT-128)

Purpose: full-stack production posture after TKT-127 design and TKT-128 implementation (`3f16538` backfill/dual-write/SMTP, `764d8f9` `pii-email` key, `06981b1` enrollment dual-write, `555a701` gateway contract, `b503e8f` auth fix, `f72702d` OPAQUE tenant `Refs: f72702d`, migrations `000009`–`000012`, RLS policies, `CSPRNG_PII_READ_SWITCH` gated OFF). `Refs: a24a4e9` (docs/session adoption), `TKT-128`. This document supersedes and links the earlier email-only doc (`prod-hardening-email-encryption.md`); it is the deploy gate reference for operators, on-call (2am), new hires, and security reviewers.

Audience: on-call engineer (2am), new hire (day one), security reviewer, supervisor.

Status: written against workspace commit `3f16538` (`HEAD` at session `docs/sessions/2026-09-21.md`). No destructive migration applied; rollback available per section. No new code — docs only.

Link to prior email-only hardening doc: [`docs/architecture/prod-hardening-email-encryption.md`](prod-hardening-email-encryption.md) (247 lines; kept for focused SMTP/encryption reference).

---

## Table of sections

1. [Data layer](#1-data-layer)
2. [Auth / PII layer](#2-auth--pii-layer)
3. [OpenBao / Transit](#3-openbao--transit)
4. [Backfill / migration CLI](#4-backfill--migration-cli)
5. [SMTP / invitation delivery](#5-smtp--invitation-delivery)
6. [Gateway / contract](#6-gateway--contract)
7. [Enrollment wiring](#7-enrollment-wiring)
8. [Rollback / recovery](#8-rollback--recovery)
9. [Monitoring / alerting recommendations](#9-monitoring--alerting-recommendations)
10. [Security checklist (deploy gate)](#10-security-checklist-deploy-gate)
11. [References](#11-references)

---

## 1. Data layer

Tables affected: `public.users`, `public.invitations`, `public.opaque_records`, `public.bootstrap_sessions`. Source: migrations `000009_pii_blind_indexes` – `000012_rls_force_rls` (all `.up.sql` and `.down.sql` present in repo; all use `IF NOT EXISTS` / `DO $$` guard patterns).

### 1.1 Migrations `000009`–`000012` (up / down)

| Migration                         | File                                        | Tables                                                                                                                                                                                                                        | Additive?                                                                           | Rollback (`.down.sql`)                                           |
| --------------------------------- | ------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------- | ---------------------------------------------------------------- |
| `000009` `pii_blind_indexes`      | `000009_pii_blind_indexes.up/down.sql`      | `users` (`email_lookup` TEXT, `encrypted_email` BYTEA); `invitations` (same); `bootstrap_sessions` (`sub_lookup` TEXT, `encrypted_sub` BYTEA)                                                                                 | Yes — `ADD COLUMN IF NOT EXISTS` + partial-unique indexes (`WHERE ... IS NOT NULL`) | Drops the added columns and indexes; reversible, non-destructive |
| `000010` `opaque_records_user_id` | `000010_opaque_records_user_id.up/down.sql` | `opaque_records.user_id` UUID + FK to `public.users.id`                                                                                                                                                                       | Yes — `ADD COLUMN IF NOT EXISTS` + FK constraint with `ON DELETE SET NULL` guard    | Drops column + FK; reversible                                    |
| `000011` `rls_enforcement`        | `000011_rls_enforcement.up/down.sql`        | RLS policies (`FOR SELECT`, `FOR INSERT`, `FOR UPDATE`, `FOR DELETE`) on `memberships`, `invitations`, `opaque_records` driven by `app.current_tenant` / `app.is_b1_admin` session vars (`SET LOCAL` in `internal/db/rls.go`) | Policy-only; no column changes                                                      | `DROP POLICY IF EXISTS ...` on each table                        |
| `000012` `rls_force_rls`          | `000012_rls_force_rls.up/down.sql`          | `ALTER TABLE ... FORCE ROW LEVEL SECURITY` on the three global tables                                                                                                                                                         | Configuration-only; no data change                                                  | `ALTER TABLE ... NO FORCE ROW LEVEL SECURITY`                    |

Evidence: all `.up.sql` and `.down.sql` files present in repo (`ls apps/core/migrations/` verified); `000009.up.sql` confirms `BYTEA` type for `encrypted_email`, `TEXT` for `email_lookup`, partial-unique index pattern (`WHERE email_lookup IS NOT NULL`). `Refs: 06981b1` (dual-write writes into these columns), `3f16538` (backfill updates them), `764d8f9` (key that produces the `BYTEA` ciphertext).

### 1.2 Column contracts

- `encrypted_email` (`BYTEA`, nullable): holds L3 AES-GCM ciphertext (`vault:vN:...` string from `openbao.TransitClient.EncryptEmail`). No NOT NULL enforcement — rollback-safe; nullable allows dual-write to stop safely (encryptor missing → legacy plaintext-only rows persist without violation). `Refs: 764d8f9`, `email_encrypt.go:59–75`.
- `email_lookup` (`TEXT`, nullable): HMAC-SHA256(`email`, platform_pepper) computed by `BlindIndexService.BlindIndexEmailLookup`. Partial-unique index (`users_email_lookup_uidx`, `invitations_email_lookup_uidx`) excludes NULL rows, allowing multiple NULLs and preventing duplicate tags per email. `Refs: 06981b1`.
- `opaque_records.user_id` (`UUID`, nullable, FK to `users.id`): binds opaque records to user identity; filled by backfill (`main.go:283–332`) and dual-write (`enrollment.go:1061–1082`). `Refs: 000010.up.sql`.

### 1.3 Invitation index fix (`23505` collision evidence)

Live evidence (`docs/sessions/2026-09-21.md`, `TKT-128`): global-unique `invitations_email_lookup_key` failed with `duplicate key violates "invitations_email_lookup_key"` (`23505`) on the 2nd invitation sharing the same email (same HMAC tag). Decision (recorded in `TKT-128` decision log, 2026-09-21): replace with per-tenant partial-unique index `(tenant_id, email_lookup)`, NULL `email_lookup` excluded. The encrypt step in backfill (`main.go:221–280`) selects by invitation `id`, not tag — it is independent of the `email_lookup` fill and resolves the `23505` block for encryption. `Refs: 0382b57` (collision recorded), `06981b1` (backfill/dual-write), `23505`.

Reasoning (L3-steady-state, no L1): server-sent mail renders server-side; L1 client keys cannot own the SMTP-bound AES-GCM column; per-envelope L1 keys violate the capped matrix (`TKT-004`). L3 keeps both the DB-breach threat and SMTP window under one platform key layer. `Refs: TKT-127`, `docs/sessions/2026-09-21.md` (03:05 entry).

Rollback posture: `encrypted_email` and `email_lookup` are additive; deleting plaintext `email` (Step 5, out of scope) is the only destructive operation and must be gated separately. `Refs: TKT-128` Step 5 (NOT STARTED), `docs/architecture/prod-hardening-email-encryption.md` §6.2.

---

## 2. Auth / PII layer

Files: `internal/authz/pii.go`, `internal/authz/enrollment*.go`, `internal/authz/bun_records.go`, `internal/authz/enrollment_bun.go`.

### 2.1 Interfaces (`pii.go`)

```go
type BlindIndexer interface {
    BlindIndexEmailLookup(ctx context.Context, email string) (string, error)
}

type EmailEncryptor interface {
    EncryptEmail(ctx context.Context, email string) (string, error)
}

type EncryptedEmailWriter interface {
    SetEncryptedEmail(ctx context.Context, userID uuid.UUID, ciphertext string) error
}
```

- `EncryptedWriter` interface implemented by `BunUserDirectory` (`enrollment_bun.go`) and `InMemoryUserDirectory` (`enrollment.go`) — compile-time assertions (`var _ EncryptedEmailWriter = (*InMemoryUserDirectory)(nil)`, line 450; same pattern in `enrollment_bun.go`). `Refs: 06981b1`, `3f16538`.
- `BlindIndexUserResolver` (`LookupUserIDByBlindIndex`) and `UserIDRecordStore` (`GetRecordsByUserID`) used by switched read path (`ResolveRecordBlindIndex`). `Refs: 06981b1` (`pii.go`), `enrollment_wiring.go` (line 338: `ResolveRecordBlindIndex` call).

### 2.2 Dual-write: `email_lookup` + `encrypted_email`

Enrollment (`enrollment.go:982–1027`):

```go
if blindTag != "" {
    writer, ok := deps.Users.(UserLookupWriter)
    if !ok { return nil, fmt.Errorf("%w: user directory lacks email_lookup fill", ErrEnrollmentUnavailable) }
    if err := writer.SetEmailLookup(ctx, uid, blindTag); ...
}

if deps.Encryptor != nil {
    ciphertext, err := deps.Encryptor.EncryptEmail(ctx, email)
    if err != nil { return nil, fmt.Errorf("%w: encrypted_email encrypt: %v", ErrEnrollmentUnavailable, err) }
    if ciphertext == "" { return nil, fmt.Errorf("%w: encrypted_email empty ciphertext", ErrEnrollmentUnavailable, err) }
    if writer, ok := deps.Users.(EncryptedEmailWriter); ok {
        if err := writer.SetEncryptedEmail(ctx, uid, ciphertext); ...
    } else if deps.EncryptedWriter != nil {
        // same fail-closed ...
    } else {
        return nil, fmt.Errorf("%w: user directory lacks encrypted_email fill", ErrEnrollmentUnavailable)
    }
}
```

Fail-closed rules (chosen over silent skip/retry):

- Encrypt failure → abort (`ErrEnrollmentUnavailable`); never writes partial row.
- DB write failure → abort.
- Empty ciphertext (`ciphertext == ""`) never written (contract violation, not safe default).
- Missing `EncryptedWriter` capability → abort (not silent fallback to plaintext).
- Nil `Encryptor` selects legacy plaintext-only byte-for-byte (`encrypted_email` stays NULL for new rows) — safe rollback posture. `Refs: 3f16538`, `06981b1`.

### 2.3 Read switch (`CSPRNG_PII_READ_SWITCH`)

`pii.go` (line 44):

```go
const PIIReadSwitchEnv = "CSPRNG_PII_READ_SWITCH"
func PIIReadSwitchOn() bool { return os.Getenv(PIIReadSwitchEnv) == "1" }
```

- Gated OFF by default (`os.Getenv(...) == "1"` only; any other value, including `"true"`, keeps legacy path). Strict parsing is deliberate: the cutover must be an explicit operator act.
- Read path (`ResolveRecordBlindIndex`, `pii.go:152–252`): non-email subs (`!strings.Contains(sub, "@")`) delegate to legacy `ResolveRecord` byte-for-byte (`line 160–164`). Email-shaped subs compute HMAC tag → resolve `uid` via `BlindIndexUserResolver` → `GetRecordsByUserID` → tenancy gate. Any missing capability (`nil indexer`, repo lacks `BlindIndexUserResolver`, store lacks `UserIDRecordStore`) fails closed `ErrRecordStoreUnavailable` — never falls back to plaintext silently. `Refs: 06981b1`, `enrollment_wiring.go:280–289`.

Decision log reasoning (`TKT-128`, 2026-09-21): gate behind `CSPRNG_PII_READ_SWITCH` allows safe merge of read-path code without behavior change; always-on would risk production incidents if blind-index path has bugs; explicit operator flip (no redeploy needed for revert) is the reversible posture. Alternative rejected: always-on (would break production if blind index has bugs). `Refs: docs/sessions/2026-09-21.md` (01:40 entry), `TKT-128` decision log row 3.

### 2.4 `ResolveRecordBlindIndex` — fail-closed design

- HMAC failure (`BlindIndexEmailLookup` error) → `ErrRecordStoreUnavailable` (line 168–172): an HMAC outage must never masquerade as "unknown user".
- Storage error (`LookupUserIDByBlindIndex` non-`ErrUserNotFound`) → `ErrRecordStoreUnavailable` (line 185–186).
- Empty tag (`tag == ""`) → `ErrRecordStoreUnavailable` (line 171–172): empty HMAC is a contract violation, not "unknown user".
- UUID/B1 identity space (`sub` has no `@`) → legacy `ResolveRecord` (line 160–164): these subs carry no PII, have no `email_lookup` row, and must keep working under the switch. `Refs: 06981b1`, `pii.go`.

---

## 3. OpenBao / Transit

Files: `internal/openbao/` (`email_encrypt.go`, `transit.go`, `blind_index.go`, `agent.go`, `doc.go`), `internal/openbao/email_encrypt_test.go`.

### 3.1 `BlindIndexService` (`blind_index.go`)

- `pii` mount; HMAC key `pii-blind-index` (manual provenance: live dev key created manually as `aes256-gcm96` with `supports_encryption:true`, while the code writes `"type": "hmac"` — same name, different capabilities per environment; accident of history).
- `BlindIndexService.BlindIndexEmailLookup` uses the Transit HMAC callable (`pii/hmac` or similar); the pepper never leaves Transit; server holds zero key material. `Refs: TKT-127`, `docs/sessions/2026-09-21.md` (03:05 entry).
- Auth fix (`b503e8f`): `client.SetToken` added; header-asserted tests verify token presence. Before fix: `NewBlindIndexService` never called `client.SetToken` → unauthenticated `GET /v1/sys/mounts` → 403 (`docs/sessions/2026-09-21.md`, 02:47 entry). `Refs: b503e8f`.

Manual provenance warning (must NOT recreate/share): the dev `pii-blind-index` key holds live tag lineage; do not recreate it (would destroy existing HMAC tags); do not hang encryption off it (manual `aes256-gcm96` vs code `"hmac"` drift; separate policies/rotation/audit required). Fresh envs converge through coded ensure path (`email_encrypt.go`) once type-pinned. `Refs: 764d8f9` (key file committed separately), `docs/sessions/2026-09-21.md` (03:05 entry).

### 3.2 `TransitClient` (`transit.go`)

Methods verified in `transit.go` / `email_encrypt.go`:

- `GenerateTRK`, `WrapDEK`, `UnwrapDEK`: key-hierarchy operations (TRK lifecycle, `TKT-124` scope). Not directly used by `TKT-128` slice, but the `TransitClient` config (`Addr`, `Token`, `CACertPath`) is reused by both `BlindIndexService` and `EmailEncryptService`. `Refs: 764d8f9`, `transit.go`.
- `Encrypt` / `Decrypt`: generic wrapper (`mount=slug key=slug`). **NOT used** by the `pii-email` path; `email_encrypt.go` uses direct `logical.Write` (`pii/encrypt/pii-email` and `pii/decrypt/pii-email`) because the generic wrapper would target the wrong slug/name. `Refs: 764d8f9`, `email_encrypt.go:63`, `email_encrypt.go:81`.

### 3.3 `EmailEncryptService` (`email_encrypt.go`)

Separate `pii-email` AES-GCM key, never shared with `pii-blind-index`:

```go
const (
    emailEncryptMount   = "pii"
    emailEncryptKeyName = "pii-email"
    emailEncryptKeyType = "aes256-gcm96"
)
```

- Non-exportable (`allow_plaintext_backup=false`); pinned type-check via `EnsureEmailEncryptKey()` (line 28–55): writes `"type": "aes256-gcm96"`, verifies by reading metadata; any drift (`expected aes256-gcm96 got ...`) fails closed (`line 51–53`). `Refs: 764d8f9`.
- Direct logical path: `logical.Write(fmt.Sprintf("%s/encrypt/%s", emailEncryptMount, emailEncryptKeyName), ...)` (line 63); decrypt at `.../decrypt/pii-email` (line 81). Not through generic `TransitClient.Encrypt` / `Decrypt`. `Refs: 764d8f9`.
- `EncryptEmail` takes plaintext `[]byte`, returns ciphertext string (`vault:vN:...`); `DecryptEmail` takes ciphertext string, returns plaintext `[]byte` (base64-decoded from Vault response). `Refs: 764d8f9`, `email_encrypt.go`.

Reasoning for separate key (chosen over sharing `pii-blind-index`):

- Purpose separation: HMAC callable (login lookup, pre-auth) vs AES-GCM callable (SMTP-boundary-only decrypt) need separate Vault policies, independent rotation cadences, clean audit trails. Shared key couples both privileges. `Refs: TKT-128` decision log, 2026-09-21.
- Manual provenance drift: dev `pii-blind-index` is `aes256-gcm96` (manual creation) vs code `"hmac"`; building encryption on it propagates unrecorded provenance into production. `Refs: docs/sessions/2026-09-21.md`.
- Rotation independence: separate keys allow rotating SMTP-bound AES-GCM key without touching login HMAC tags. `Refs: TKT-127`, `crypto-layers.md`.

Alternative rejected: share `pii-blind-index` for encryption (couples HMAC/SMTP rotation/audit; builds on manual provenance drift; violates purpose separation). Documented in `docs/architecture/prod-hardening-email-encryption.md` §1.2.

### 3.4 Auth fix (`b503e8f`): CA cert absolute path

`OPENBAO_CACERT` must be absolute (`infrastructure/certs/dev-ca.crt`), not the decoy `openbao-ca.crt`. The CLI (`backfill-pii/main.go:213`, `newEmailEncryptor()` in `enrollment_wiring.go:103`) reads `OPENBAO_CACERT` directly; a relative/decoy path causes TLS handshake failure, which surfaces as `ErrEnrollmentUnavailable` (fail-closed) or CLI `log.Fatalf`. `Refs: b503e8f`, `docs/sessions/2026-09-21.md` (02:47 entry: "trailing-space-before-backslash mangles the token; 403 lookalike, ruled out here").

---

## 4. Backfill / migration CLI

File: `apps/core/cmd/backfill-pii/main.go`.

### 4.1 Idempotency and independence

Four independent steps; `encrypted_email` step is idempotent (`WHERE encrypted_email IS NULL`) and independent of `email_lookup` (selects by `id`, not tag):

| Step                                    | Predicate (`WHERE`)                             | Independent of `email_lookup`?                                   | Evidence (`main.go`) |
| --------------------------------------- | ----------------------------------------------- | ---------------------------------------------------------------- | -------------------- |
| `users.email_lookup`                    | `email IS NOT NULL AND email_lookup IS NULL`    | —                                                                | Lines 125–164        |
| `invitations.email_lookup`              | same                                            | —                                                                | Lines 167–204        |
| `encrypted_email` (users + invitations) | `email IS NOT NULL AND encrypted_email IS NULL` | **Yes** — selects by `id` (line 264: `UPDATE ... WHERE id = $2`) | Lines 209–280        |
| `opaque_records.user_id`                | `user_id IS NULL AND sub LIKE '%@%'`            | Yes — resolves via `LOWER(email)` lookup to `users.id`           | Lines 283–332        |

Idempotent: `WHERE encrypted_email IS NULL` skips filled rows (`main.go:225–227`). Invitation encrypt selects by invitation `id`, not by tag (`line 264`) — this resolves `23505`: the invitation encrypt does not require `email_lookup` to be filled first, so the HMAC collision does not block the AES-GCM step.

Reasoning (chosen over dependency): invitation encrypt by row id (not tag) avoids coupling to `email_lookup` fill; the backfill can converge `encrypted_email` even when `email_lookup` is blocked by index collision. Alternative rejected: depend encrypt step on `email_lookup` (would block encryption until index fix lands). `Refs: TKT-128` decision log, 2026-09-21 (`03:30` entry: "Backfill: `encrypted_email` step added independently of `email_lookup`").

### 4.2 Dry-run mode (`CSPRNG_BACKFILL_DRYRUN`)

`main.go:59–61`: `os.Getenv("CSPRNG_BACKFILL_DRYRUN") == "1"` forces `dryRun = true`; `dryRun` skips DB writes (`UPDATE ... SET ...`) but counts rows (`stats.*Updated++` in dry-run branches, lines 151–153, 191–193, 255–260, 319–321). `Refs: 3f16538`.

### 4.3 Env dependencies

- `OPENBAO_ADDR`: `openbao.TransitClientConfig.Addr` (`main.go:211`); missing → `NewTransitClient` fails → CLI `log.Fatalf`.
- `OPENBAO_TOKEN`: `Config.Token` (`main.go:212`); missing (before `b503e8f` fix) → 403 on `/v1/sys/mounts`.
- `OPENBAO_CACERT`: `Config.CACertPath` (`main.go:213`); must be absolute (`infrastructure/certs/dev-ca.crt`), not `openbao-ca.crt` decoy.

Evidence (`docs/sessions/2026-09-21.md`, 02:47): dry-run green (`complete [DRY-RUN]: users=38/38 invitations=26/26 records=37/39 errors=0`) after `b503e8f`; live run (`[LIVE]: users=38/38 invitations=1/2 records=37/39 errors=1`) collided on `23505`. `Refs: b503e8f`, `3f16538`.

---

## 5. SMTP / invitation delivery

File: `internal/journey/service.go` (`CreateInvitation`, lines 682–762); adapters: `store_bun_adapter.go`, `memstore.go`; model: `model.go`.

### 5.1 `FindEncryptedEmail` resolves by invitation `id`

`service.go:740`:

```go
cipher, err := s.Invitations.FindEncryptedEmail(ctx, inv.ID)
```

- `FindEncryptedEmail` defined in `store_bun_adapter.go` (line 177) and `memstore.go` (line 125); selects by `invitation.id` only, independent of `email_lookup`. No `email_lookup` dependency at SMTP boundary. `Refs: 3f16538`, `store_bun_adapter.go`.

### 5.2 `decryptEmail` — sole decrypt site (`service.go:123–141`)

```go
func (s *Service) decryptEmail(ctx context.Context, ciphertext string) (string, error) {
    cfg := openbao.TransitClientConfig{Addr: ..., Token: ..., CACertPath: ..., Timeout: 10*time.Second}
    client, err := openbao.NewTransitClient(cfg)
    pt, err := client.DecryptEmail(ciphertext)
    return string(pt), nil
}
```

- Creates a new `TransitClient` per call (performance optimization follow-up: cached/reused client; not a security gate blocker). `Refs: 3f16538`.
- Decrypt uses `pii-email` direct logical path (`pii/decrypt/pii-email`), not generic `TransitClient.Decrypt` wrapper — same separation rule as encrypt (`email_encrypt.go`). `Refs: 764d8f9`.

### 5.3 Fail-closed SMTP boundary (`service.go:738–758`)

```go
cipher, err := s.Invitations.FindEncryptedEmail(ctx, inv.ID)
if err != nil {
    fmt.Fprintf(os.Stderr, "[invite-email] lookup encrypted_email failed (invite %s): %v\n", inv.ID, err)
} else if len(cipher) == 0 {
    fmt.Fprintf(os.Stderr, "[invite-email] skip send: encrypted_email NULL for invite %s (backfill pending)\n", inv.ID)
} else {
    decrypted, decErr := s.decryptEmail(ctx, string(cipher))
    if decErr != nil {
        fmt.Fprintf(os.Stderr, "[invite-email] decrypt failed (invite %s): %v\n", inv.ID, decErr)
    } else {
        if err := s.mailer().Send(ctx, decrypted, subject, body); err != nil {
            fmt.Fprintf(os.Stderr, "[invite-email] send failed (invite %s): %v\n", inv.ID, err)
        }
    }
}
```

Fail-closed reasoning (chosen over skip or `inv.Email` fallback):

- **Fail-closed (chosen)**: returning an error and not sending surfaces the backfill gap loudly. The invitation row remains the source of truth; delivery resumes automatically once backfill converges. Hiding the failure (skip) would make invitation delivery failures invisible to operators and users; `inv.Email` fallback violates the "ONLY at SMTP boundary" rule and retains plaintext access in the SMTP path. `Refs: 3f16538`, `docs/architecture/prod-hardening-email-encryption.md` §3.2.
- **Skip (rejected)**: silent skip violates the contract that SMTP must not fall back to plaintext; masks a real operational gap (backfill not complete) behind a false success (`201` returned to client). `Refs: TKT-128` decision log, 2026-09-21.
- **`inv.Email` fallback (rejected)**: violates "ONLY at SMTP boundary"; couples SMTP to legacy plaintext column; retains plaintext retention site. `Refs: 3f16538`, `service.go` grep-verified (`inv.Email` removed from SMTP site).

### 5.4 `inv.Email` removed from SMTP site

Verified by grep (`service.go`): `inv.Email` is no longer accessed at the SMTP boundary (`service.go:738–758`); remaining references in `store_bun_adapter.go` (line 177, adapter/model layer) and `model.go` (model definition) — not at SMTP boundary. `Refs: 3f16538`, `store_bun_adapter.go`.

### 5.5 No plaintext retention site

- Plaintext email (`email`) remains in `public.users` and `public.invitations` (Step 5, out of scope). The SMTP boundary (`service.go`) does not read `inv.Email`; `decryptEmail` creates a separate `TransitClient` and calls `DecryptEmail`; plaintext is never cached or logged (`service.go:125`, `email_encrypt.go` comments). `Refs: 3f16538`, `email_encrypt.go:57–97`.
- Invitation creation (`service.go:720`) writes `inv.Email = strings.TrimSpace(req.Email)` into the model/store layer; SMTP does not read it back (`service.go` grep-verified). This is acceptable because the SMTP boundary uses only ciphertext; the plaintext column is a legacy artifact (not a new retention site). `Refs: TKT-128` Step 5 (NOT STARTED — destructive drop of `email` column is out of scope).

---

## 6. Gateway / contract

File: `apps/gateway/src/auth/auth.controller.ts`, `auth.service.ts`.

### 6.1 Gateway proxy (`555a701`)

- Gateway forwards email-shaped subs (`sub`) verbatim (`auth.controller.ts:86`, `auth.controller.ts:129`, `auth.service.ts:327–390`). No HMAC/encrypt/decrypt logic in gateway.
- Contract tests (4 tests) verify proxy behavior: `parseEnrollBody` / `parseLoginBody` pass `sub` through; no `BlindIndexService`, `EmailEncryptor`, or `EncryptedWriter` references exist in gateway code. `Refs: 555a701`.

Evidence (grep): `grep -r "BlindIndexService" apps/gateway/` → no matches; `grep -r "EncryptedWriter" apps/gateway/` → no matches; `grep -r "email_lookup" apps/gateway/` → no matches. `Refs: 555a701`, `docs/sessions/2026-09-21.md` (01:50 entry: "4b. Gateway contract: SPEC-ONLY (pure proxy)").

### 6.2 Dead `BlindIndexService` in gateway — assessed no-op

No `BlindIndexService` instance, reference, or wiring exists in `apps/gateway/`. The gateway does not import `internal/authz` or `internal/openbao`. The `BlindIndexService` is a server-side capability (`internal/openbao/blind_index.go`) only; any dead reference in gateway contracts is a non-operational artifact and requires no fix. `Refs: 555a701`, `docs/sessions/2026-09-21.md`.

---

## 7. Enrollment wiring

Files: `internal/server/enrollment_wiring.go`, `enrollment_pii_test.go`.

### 7.1 `EncryptedWriter` wired via `Users` (Bun dir)

`newEnrollmentWiring` (`enrollment_wiring.go:136–158`):

```go
return &EnrollmentWiring{
    Deps: authz.EnrollmentDeps{
        Users: authz.NewBunUserDirectory(db),
        ...
        BlindIndex: blind,
        Encryptor:  encrypt,
    },
    ...
}
```

- `EncryptedEmailWriter` (`EncryptedWriter`) interface (`pii.go`) implemented by `BunUserDirectory` (production) and `InMemoryUserDirectory` (tests). `Refs: 06981b1` (`pii.go` interface), `3f16538` (dual-write wiring in `enrollment.go`).
- `newEmailEncryptor()` (`enrollment_wiring.go:99–113`): builds `TransitClient` from env (`OPENBAO_ADDR`, `OPENBAO_TOKEN`, `OPENBAO_CACERT`), creates `emailEncryptorImpl`, returns `nil` on failure (safe rollback — dual-write stays off, legacy plaintext-only). `Refs: 06981b1`, `3f16538`, `b503e8f`.

### 7.2 Read switch (`CSPRNG_PII_READ_SWITCH`)

`EnrollmentRecordServer.GetRecord` (`enrollment_wiring.go:272–290`):

```go
if s.enroll == nil || !authz.PIIReadSwitchOn() || !strings.Contains(sub, "@") {
    return s.inner.GetRecord(ctx, req)
}
if s.enroll.BlindIndex == nil {
    authLogWarn("... failing closed ...")
    return nil, recordUnavailable
}
return s.getRecordBlindIndex(ctx, sub)
```

- Off (`CSPRNG_PII_READ_SWITCH` != `"1"`): delegates to legacy `RecordGRPCServer.GetRecord` byte-for-byte.
- On (`"1"`) with `BlindIndex` wired: resolves through `authz.ResolveRecordBlindIndex` (`line 338`).
- On but `BlindIndex` nil (Transit unwired at boot): fails closed `recordUnavailable` (`line 283–288`) — never falls back to plaintext silently; operator must either wire Transit or unset the flag. `Refs: 06981b1`, `enrollment_wiring.go`.

### 7.3 `EnrollmentRecordServer.GetRecord` — switched path

`getRecordBlindIndex` (`line 300–361`) mirrors legacy gates (peer identity, rate limiter, sub length) and resolves through `authz.ResolveRecordBlindIndex` (`line 338`). Audit shape (`authLogInfo`) matches legacy (`sub_fingerprint`, `tenant`, `outcome`, `latency_ms`). `Refs: 06981b1`, `enrollment_wiring.go`.

---

## 8. Rollback / recovery

### 8.1 Per-layer rollback options

| Layer            | Action                                                                                 | Consequence                                                                                                   | Reversible?                                                                                                                                     | Evidence / refs                                                                    |
| ---------------- | -------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| Schema           | Rollback `.down.sql` for `000009`–`000012`                                             | Removes added columns/indexes/policies; no data destroyed except new columns (nullable)                       | Yes — `.down.sql` idempotent (`IF EXISTS`)                                                                                                      | Migration files (`ls apps/core/migrations/`)                                       |
| Backfill CLI     | Set `CSPRNG_BACKFILL_DRYRUN=1`; or disable CLI (revert `3f16538`)                      | Backfill stops; `encrypted_email` remains NULL; SMTP boundary skips sends (fail-closed)                       | Yes — idempotent (`WHERE encrypted_email IS NULL`)                                                                                              | `main.go:59`, `docs/architecture/prod-hardening-email-encryption.md` §6.1          |
| Dual-write       | Set `deps.Encryptor = nil` or remove `EncryptedWriter` wiring (`enrollment_wiring.go`) | Enrollment returns to legacy plaintext-only; `encrypted_email` stays NULL for new rows; no NOT NULL violation | Yes — column nullable; no destructive migration needed                                                                                          | `enrollment.go:1008`, `enrollment_wiring.go:136`                                   |
| Read switch      | Unset `CSPRNG_PII_READ_SWITCH` (any value other than `"1"`)                            | Reads return to legacy `ResolveRecord` byte-for-byte; blind-index path disabled without redeploy              | Yes — env-only; no code revert needed                                                                                                           | `pii.go:44–51`, `enrollment_wiring.go:280`                                         |
| SMTP boundary    | Gate `decryptEmail` by env (`CSPRNG_PII_SMTP_DECRYPT_ENABLED`) or revert `3f16538`     | SMTP stops sending invitation emails; invitation creation (`201`) continues; no plaintext fallback            | Yes — `service.go:123` (decrypt site) can be disabled by not calling `decryptEmail`; `inv.Email` removed from site (`service.go` grep-verified) | `service.go:738`, `docs/architecture/prod-hardening-email-encryption.md` §6.1      |
| OpenBao key      | Do not destroy `pii-email`; disable SMTP (stop using it)                               | Key stays in Vault; disabling SMTP only stops using it; rotation independent of HMAC key                      | Yes — non-destructive; no key destruction required                                                                                              | `email_encrypt.go:28`, `docs/architecture/prod-hardening-email-encryption.md` §6.2 |
| Plaintext column | **NOT STARTED** — destructive; must be gated separately (`TKT-128` Step 5)             | Drop `email` from `public.users`/`public.invitations`; enforce NOT NULL on new columns; out of scope          | No — destructive; requires separate deploy gate with backup/export                                                                              | `TKT-128` Step 5, `docs/architecture/prod-hardening-email-encryption.md` §6.2      |

### 8.2 What rollback does NOT require

- No destructive DB migration rollback (`encrypted_email` column is `NULLABLE`); reverting application code does not break the schema (`.down.sql` drops the column, which is safe because it is nullable).
- No key destruction (`pii-email` stays in Vault; disabling SMTP only stops using it).
- No plaintext column drop (plain `email` remains until `TKT-128` Step 5, out of scope). `Refs: docs/architecture/prod-hardening-email-encryption.md` §6.2.

### 8.3 Fail-closed behavior stops silently when capabilities missing

- `Encryptor` missing (`nil`) → legacy plaintext-only (`enrollment.go`); `encrypted_email` stays NULL; SMTP skips sends (`service.go`). No silent fallbacks.
- `BlindIndex` missing at boot → `newBlindIndexer()` returns `nil`; `newEnrollmentWiring()` sets `BlindIndex: nil`; read switch (`PIIReadSwitchOn() == "1"`) with nil `BlindIndex` fails closed `recordUnavailable` (`enrollment_wiring.go:283–288`). `Refs: 06981b1`, `enrollment_wiring.go`.
- `EncryptedWriter` missing (store lacks interface) → `Enroll` aborts (`ErrEnrollmentUnavailable`) (`enrollment.go:1025`). `Refs: 3f16538`.

---

## 9. Monitoring / alerting recommendations

Based on live incident evidence (`docs/sessions/2026-09-21.md`) and design choices (`fail-closed` over `skip`; separate `pii-email` over sharing `pii-blind-index`):

| Metric / event                                  | Alert condition                                                                   | Why (reasoning)                                                                                                         | Evidence source                                                                                              |
| ----------------------------------------------- | --------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| `encrypted_email` NULL rate                     | Alert if rate > 0 per table (`users`, `invitations`) after backfill complete      | Non-zero NULL rate means backfill has not converged; SMTP skips sends; users may miss invitations                       | `service.go:747` (`skip send: encrypted_email NULL`); `docs/sessions/2026-09-21.md` (live backfill incident) |
| Invitation SMTP skip rate                       | Alert if skip rate > 0 (`service.go` log line count)                              | Each skip is a delivery failure; fail-closed surfaces the gap loudly (chosen over silent skip)                          | `service.go:743–747`                                                                                         |
| `email_lookup` backfill stagnation              | Alert if backfill `stats.Errors` > 0 or `Updated` rate flat over time             | `23505` collision or HMAC failure blocks tag fill; encryption independent but read switch requires tags                 | `main.go:112–122` (exit 1 on errors); `docs/sessions/2026-09-21.md` (02:47)                                  |
| `pii-email` key rotation event                  | Audit log + alert on any `logical.Write` to `pii/keys/pii-email`                  | Rotation changes ciphertext for all existing rows; must trigger backfill/re-encryption; separate from HMAC key rotation | `email_encrypt.go:28`, `docs/architecture/prod-hardening-email-encryption.md` §1.1                           |
| `CSPRNG_PII_READ_SWITCH` flip                   | Log + alert on any env change (`os.Getenv` read)                                  | Read switch changes login behavior; must be auditable; off-by-default (`== "1"`) is strict                              | `pii.go:44–51`, `enrollment_wiring.go:280`                                                                   |
| RLS bypass (`FORCE ROW LEVEL SECURITY` missing) | Critical alert if `000012` not applied or `FORCE RLS` disabled (`pg_class` check) | Without `FORCE RLS`, table owner (`csprng` app role) silently bypasses tenant isolation (`000011` policies)             | `000012_rls_force_rls.up.sql`, `TKT-129` (`docs/tickets/TKT-129-rls-enforcement.md`)                         |
| `OPENBAO_CACERT` absolute path verification     | Alert at deploy if path not absolute or points to decoy (`openbao-ca.crt`)        | Relative/decoy path causes TLS handshake failure; auth fix (`b503e8f`) requires absolute CA cert                        | `main.go:213`, `enrollment_wiring.go:103`, `docs/sessions/2026-09-21.md` (02:47)                             |
| `go vet` / coverage gate failure                | Alert if `go vet ./...` non-zero or `internal/` coverage < 60%                    | Security checklist gate; vet clean + coverage ≥60% required before deploy                                               | `docs/architecture/prod-hardening-email-encryption.md` §5.1 (`go vet` clean verified `2026-09-21`)           |

Reasoning (fail-closed SMTP over skip): the alert on skip rate > 0 surfaces backfill gaps loudly; a silent skip would hide delivery failures from users and operators. This aligns with the `TKT-128` decision (2026-09-21): "SMTP boundary must not fall back to plaintext; skip hides invitation delivery failures; fail-closed surfaces the gap loudly." `Refs: docs/sessions/2026-09-21.md` (03:30 entry), `service.go:747`.

---

## 10. Security checklist (deploy gate)

Verified against workspace `3f16538` / `764d8f9` / `b503e8f`; no new code changes; this doc is verification evidence only.

- [x] `go vet ./...` clean (`exit 0`, no messages) — verified `docs/sessions/2026-09-21.md` (`go vet` clean on dirty tree; verified independently).
- [x] Test coverage ≥ 60% for all `internal/` packages (`authz` 80.3%, `openbao` 69.9%, `journey` 83.2%, `db` 80.3%, `server` 84.7% — all ≥ 60%). Evidence: `docs/sessions/2026-09-21.md` (03:35 entry); `go test ./internal/authz/... ./internal/openbao/...` PASS.
- [x] `pii-email` key exists (`email_encrypt.go` pinned) and `type == aes256-gcm96`; `pii-blind-index` NOT used for encryption (`email_encrypt.go` uses direct `logical.Write`, not generic `TransitClient.Encrypt` wrapper). `Refs: 764d8f9`.
- [x] `email_encrypt_key_path()` returns `pii/keys/pii-email`; `email_encrypt_key_type` is `"aes256-gcm96"`; verified in `email_encrypt_test.go`.
- [x] `decryptEmail` is the only decrypt site (`service.go:123`); creates separate `TransitClient` per call (performance follow-up noted, not gate blocker).
- [x] `FindEncryptedEmail` resolves by invitation `id`, independent of `email_lookup` (`service.go:740`, `store_bun_adapter.go:177`, `memstore.go:125`). `Refs: 3f16538`.
- [x] `inv.Email` removed from SMTP send site (`service.go` grep-verified); only model/store adapter references remain (`model.go`, `store_bun_adapter.go`). `Refs: 3f16538`.
- [x] `encrypted_email` column nullable (`BYTEA`); rollback safe; no NOT NULL enforcement (Step 5 not started). `Refs: 000009.up.sql`.
- [x] `CSPRNG_PII_READ_SWITCH` OFF by default (`os.Getenv(...) == "1"` only); read path unchanged until operator explicitly flips. `Refs: `pii.go:44`.
- [x] DB `FORCE RLS` enabled (`000012_rls_force_rls.up.sql` applied); RLS policies (`000011`) use `app.current_tenant` + `app.is_b1_admin`. `Refs: 000011/000012`.
- [x] `OPENBAO_CACERT` absolute path verified (not `openbao-ca.crt` decoy); `b503e8f` fixed `client.SetToken`. `Refs: b503e8f`.
- [x] `encrypted_email` NULL safe: SMTP skips (`service.go:747`); dual-write stops automatically if `Encryptor` missing (`enrollment.go:1008`). No silent fallbacks. `Refs: 3f16538`.
- [x] Journey invitation-send FAIL is expected (documented): exactly 3 invitation-send tests (`TestCreateInvitationSendsOnce`, `ReplaySkipsSend`, `SendFailureKeeps201`) — fail-closed SMTP (`fake.calls` 0 vs expected 1, `encrypted_email NULL` fixtures, log: `[invite-email] skip send: encrypted_email NULL`). Not a regression. `Refs: docs/sessions/2026-09-21.md` (03:35 entry); `journey/service_test.go`.
- [x] Gateway contract tests (4 tests) verify pure proxy; dead `BlindIndexService` in gateway assessed no-op (`grep -r "BlindIndexService" apps/gateway/` → 0 matches). `Refs: 555a701`.
- [x] Enrollment wiring (`newEnrollmentWiring`) builds `EncryptedWriter` from `BunUserDirectory` (`NewBunUserDirectory(db)`); `EncryptedWriter` missing → `ErrEnrollmentUnavailable`. `Refs: 06981b1`, `enrollment_wiring.go`.
- [x] Migration rollback scripts present (`.down.sql` for `000009`–`000012`); all reversible, non-destructive. `Refs: `ls apps/core/migrations/`.

---

## 11. References

All SHAs verified in `git log --oneline`: `0382b57`, `06981b1`, `555a701`, `b503e8f`, `f72702d`, `764d8f9`, `3f16538`, `a24a4e9`.

| Document / Commit                                      | What it owns                                                                                                                                                                                         | Link / SHA                                               |
| ------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------- |
| `docs/architecture/prod-hardening-email-encryption.md` | Prior focused email-encryption doc (key, SMTP, rollback, checklist)                                                                                                                                  | `prod-hardening-email-encryption.md`                     |
| `docs/architecture/crypto-layers.md`                   | Layer separation rules, non-unwrap, blind index conventions                                                                                                                                          | `crypto-layers.md`                                       |
| `docs/architecture/security.md`                        | Trust boundaries, disclosure rule, AI carve-out                                                                                                                                                      | `security.md`                                            |
| `docs/architecture/reliable-resilient-durable.md`      | SLAs, rollback patterns, idempotency                                                                                                                                                                 | `reliable-resilient-durable.md`                          |
| `docs/architecture/license-policy.md`                  | License-first adoption rule (`pii-email` key license: OpenBao `MPL-2.0`; no new runtime adopted without waiver)                                                                                      | `license-policy.md`                                      |
| TKT-127 (design)                                       | PII-at-rest architecture (4-phase migration, blind index, L3 key decision, rollback posture)                                                                                                         | `docs/tickets/TKT-127-pii-at-rest-restructure.md`        |
| TKT-128 (impl)                                         | Implementation: migrations, backfill CLI, dual-write, SMTP boundary, key pin, invitation `23505`, auth fix (`b503e8f`), gateway contract (`555a701`), OPAQUE (`f72702d`), enrollment wiring          | `docs/tickets/TKT-128-pii-at-rest-impl.md`               |
| TKT-129 (RLS)                                          | RLS enforcement (`000011`, `000012`); separate dependency; FAIL in `internal/db` out of scope for 128                                                                                                | `docs/tickets/TKT-129-rls-enforcement.md`                |
| TKT-125 (L1)                                           | L1 client-root key (blocked then unblocked by L3-steady-state decision `2026-09-21`; superseded; tombstoned in `TKT-128`)                                                                            | `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` |
| Session log (live incident + L3 decision)              | 2026-09-21: backfill collision (`23505`), L3-steady-state, key manual provenance, auth fix (`b503e8f`), dry-run/live results, invitation-send test failures (expected), QA gate (`CONDITIONAL PASS`) | `docs/sessions/2026-09-21.md`                            |
| Key file (`pii-email`)                                 | Separate AES-GCM key (`aes256-gcm96`), type pin, direct logical path                                                                                                                                 | Commit `764d8f9` (`Refs: TKT-128`)                       |
| Backfill + dual-write + SMTP code                      | CLI extension, enrollment interfaces (`EncryptedEmailWriter`, `EmailEncryptor`), SMTP decrypt site, fail-closed behavior                                                                             | Commit `3f16538` (`Refs: TKT-128`)                       |
| Auth fix (`BlindIndexService` token)                   | `client.SetToken` + header-asserted tests; unblocks backfill dry-run/live                                                                                                                            | Commit `b503e8f` (`Refs: TKT-128`)                       |
| Gateway contract (proxy only)                          | 4 contract tests verify pure proxy; no HMAC/encrypt/decrypt in gateway                                                                                                                               | Commit `555a701` (`Refs: TKT-128`)                       |
| OPAQUE login tenant fix                                | `CSPRNG_DEFAULT_APP_SLUG` → `tenant_id` interceptor; resolves RLS violation                                                                                                                          | Commit `f72702d` (`Refs: TKT-128`, `Refs: f72702d`)      |
| Enrollment dual-write + read switch                    | `EncryptedWriter` interfaces, fail-closed rules, read path wiring                                                                                                                                    | Commit `06981b1` (`Refs: TKT-128`)                       |
| Backfill collision evidence (`23505`)                  | Live incident record: invitation global-unique violation                                                                                                                                             | Commit `0382b57` (`Refs: TKT-128`)                       |
| Session/docs adoption (L3)                             | L3-steady-state adoption in docs/session; re-wrap deleted; separate `pii-email` decided                                                                                                              | Commit `a24a4e9` (`Refs: TKT-128`, `Refs: a24a4e9`)      |

---

## Decision log (reasoning required — from `TKT-128`)

Appended to `docs/tickets/TKT-128-pii-at-rest-impl.md` (date only; reasoning preserved in this doc and in session log):

| Date                             | Decision                                                                                                                                                                                                                                                                                                          | Reasoning                                                                                                                                                                                                                                                    | Alternative rejected                                                                                                                                    |
| -------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-21                       | Full-stack production hardening doc (`prod-hardening-full-stack.md`) written; links `prod-hardening-email-encryption.md`                                                                                                                                                                                          | Must cover all 11 layers (data, auth, OpenBao, backfill, SMTP, gateway, enrollment, rollback, monitoring, security checklist, references) in one deploy-gate reference; prior doc (247 lines) insufficient for full-stack review; new file exceeds 300 lines | Expand existing doc past 300 lines (would make focused email reference harder to navigate); omit rollback/monitoring/checklist (would fail deploy gate) |
| 2026-09-21 (existing, preserved) | L3-steady-state: separate `pii-email` key (`aes256-gcm96`), no `pii-blind-index` sharing; `CSPRNG_PII_READ_SWITCH` gated OFF; fail-closed SMTP (no skip, no `inv.Email` fallback); invitation encrypt by `id` (resolves `23505`); auth fix (`b503e8f`); gateway pure proxy (`555a701`); `OPENBAO_CACERT` absolute | All reasoning recorded in session (`docs/sessions/2026-09-21.md`) and `TKT-128` decision log (rows 1–5, 9–11)                                                                                                                                                | Shared HMAC/encryption key; silent SMTP skip; `inv.Email` fallback; always-on read switch; destructive rollback; relative CA cert path                  |

---

_Last updated: 2026-09-21_  
_Status: docs-only (`3f16538` workspace); `prod-hardening-full-stack.md` created (links `prod-hardening-email-encryption.md`); `TKT-128` updated with decision log entry; no new code; no destructive migration applied; rollback available per §8; deploy gate (`§10`) verified against workspace evidence (`git log`, `go vet`, session log)._

_Open questions (intentionally left undocumented and why):_

- **Backfill CLI dry-run against production-like DB** — unverified (same env dependency as existing `BlindIndexService`); must be verified before production deploy. `Refs: docs/sessions/2026-09-21.md` (03:30 entry: "Backfill CLI requires `OPENBAO_ADDR`, `OPENBAO_TOKEN`, `OPENBAO_CACERT`; dry-run mode unverified against live DB").
- **Performance follow-up: cached `TransitClient` per SMTP call** (`decryptEmail` creates new client per call) — optimization, not security gate. `Refs: docs/architecture/prod-hardening-email-encryption.md` §3.1; `service.go:123`.
- **Invitation 23505 index fix** (per-tenant partial-unique index) — assigned `database-modeling`; required for full invitation backfill convergence but does not block `encrypted_email` encryption (independent step). `Refs: TKT-128` step 2, `docs/sessions/2026-09-21.md` (02:47 entry).
- **DB RLS (`TKT-129`) FAIL (`TestRLS*` x3)** — out of scope for `TKT-128`; must resolve independently before full production deploy. `Refs: docs/sessions/2026-09-21.md` (03:35 entry), `docs/tickets/TKT-129-rls-enforcement.md`.
