# Client contract: idempotency + timezone discipline (TKT-155c)

## Idempotency key

- Shape: 32 CSPRNG bytes, base64url, no padding → `/^[A-Za-z0-9_-]{43}$/` (256-bit entropy).
- Minted client-side via `mintIdempotencyKey()`; no arguments, no input surface.
- Opaque: no user refs, emails, slugs, tenant slugs, or UUIDs. `isValidIdempotencyKey` rejects UUID-shaped values (mirrors `looksLikeUUID` in `apps/core/internal/booking/ids.go`).
- `assertIdempotencyKey(key)` throws `IDEMPOTENCY_KEY_INVALID` when invalid.

### Header/field placement

- Create requests carry the key as the `Idempotency-Key` HTTP header (see `apps/web/src/lib/booking/api.ts`).
- The server namespaces it under `booking:create:{kid}:{token}` using the opaque tenant id (never slug).

### Retry semantics (caller contract)

- One mint per user intent.
- Stable across retries: reuse the minted key for the lifetime of the intent.
- Fresh per new intent: a new form instance / new booking attempt mints a new key.
- The helper is stateless; intent identity is tracked by the caller (component state/ref), not by this module.

## Timezone rules

- Storage: UTC only (`UtcIso`). API returns UTC; clients pass through via `utcPassThrough`.
- Display: provider-local (155a) / consumer-locale (155b); never persisted. `DisplayTime` is not assignable to `UtcIso`.
- DST: handled by the IANA library (`Intl.DateTimeFormat` with `timeZone`). `toUtcIso` parses a wall-clock string in `fromTz` via an Intl offset probe (no hand-rolled calendar math), with gap/overlap handling per the fixtures.

### toUtcIso offset probe (worked example)

For a wall-clock string `W` in zone `Z`:

1. Parse `W` into components; form `wallUtc = Date.UTC(components)` (interpreting `W` as if UTC).
2. Compute `offset = offsetMsAt(Z, new Date(candidate))` by formatting the candidate instant in `Z` and diffing.
3. `utc = wallUtc - offset`. Iterate until stable (handles the offset change across a transition).
4. Return `new Date(utc).toISOString()`.

Spring-forward (America/New_York 2026-03-08): wall times 02:00–02:59 do not exist; the probe maps them to the post-transition (EDT) side. Fall-back (2026-11-01): wall times 01:00–01:59 occur twice; the probe maps to the first (EDT) occurrence.

## Engine ratification request

The engine lane (TKT-142–TKT-154) is asked to ratify: key shape, header placement (`Idempotency-Key`), retry/dedupe semantics, and UTC storage. Server-side enforcement (dedup, constraints, webhook verification) is engine-owned; this note documents expectations only.
EOF
echo done
