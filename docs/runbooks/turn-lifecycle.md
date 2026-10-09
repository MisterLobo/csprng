# TURN Lifecycle Runbook

**Audience:** devops-deploy, backend-lead, on-call
**Scope:** coturn TURN/STUN relay credential lifecycle in the dev/test venue (single-replica k3d cluster, 1-1 sessions)
**Source of truth:** [ADR-022 D5](../adr/ADR-022-webrtc-sfu-signaling.md#d5--turn-coturn-with-per-session-hmac-credentials), [TKT-207a](../tickets/TKT-207a-precode-gates.md) decision log

## Configuration values

| Parameter                            | Value                                                                       | Source                               |
| ------------------------------------ | --------------------------------------------------------------------------- | ------------------------------------ |
| Credential TTL                       | 600 seconds (10 minutes)                                                    | TKT-207a decision log 2026-10-07     |
| Clock-skew allowance                 | 60 seconds                                                                  | TKT-207a decision log 2026-10-07     |
| Revocation completion bound          | 600 seconds (= TTL; the minted expiry already subtracts the skew allowance) | TKT-207a decision log 2026-10-09     |
| Rotation overlap                     | 600 seconds (= TTL; the minted expiry already subtracts the skew allowance) | TKT-207a decision log 2026-10-09     |
| max-bps (per allocation)             | 1,000,000 bps (1 Mbps)                                                      | TKT-207a decision log 2026-10-07     |
| total-quota (concurrent allocations) | 10                                                                          | TKT-207a decision log 2026-10-07     |
| HMAC algorithm                       | HMAC-SHA1                                                                   | coturn TURN REST API (RFC 5389/6062) |
| Username grammar                     | `<expiry-unix>:<tenant-id>:<room-id>:<peer-id>:<room-jwt-jti>`              | TKT-207a decision log 2026-10-07     |

## Normal operations

### Credential minting

The signal runtime mints TURN credentials per session using the TURN REST API:

1. Compute `expiry = now + TTL - skew` (unix seconds; 540 for TTL 600 / skew 60 — see the revocation note below for why the skew is subtracted).
2. Build username: `<expiry>:<tenant>:<room>:<peer>:<room-jwt-jti>`.
3. Compute password: `base64(HMAC-SHA1(static-auth-secret, username))`.
4. Return the credential to the client via the signaling plane.

### Credential expiration

Credentials expire automatically when the unix timestamp in the username is reached. No server-side cleanup is required — coturn validates the timestamp on each allocation request.

### Secret rotation

1. Generate a new `static-auth-secret`.
2. Configure coturn with **both** old and new secrets (dual-active window = 600 seconds).
3. Signal runtime mints new credentials under the new secret only.
4. After the overlap window (600 seconds), remove the old secret from coturn config.
5. Credentials minted under the old secret expire naturally at their TTL.

## Rollback / Revocation

### Revoking a room's TURN access

coturn TURN REST credentials are **stateless** — validated from `static-auth-secret`, not stored per credential. There is no per-credential revocation mechanism.

**To revoke all TURN access for a room:**

1. Call `Rtc.DestroyRoom` gRPC (D6) — this is the authoritative revocation trigger.
2. The signal runtime stops minting credentials for the room.
3. Outstanding credentials remain valid only until their embedded expiry passes (maximum 600 seconds of real time — see the note below).
4. The completion bound is **600 seconds** (= TTL) — after this window, no credential for the room can validate.

**Why the bound stays TTL even with a skew allowance:** coturn enforces the embedded username timestamp against **its own clock** — `use-auth-secret` sets `use_auth_secret_with_timestamp` and coturn's `get_user_key` rejects a username whose first colon field is in the past (`turn_time_before(ts, ctime)`) as `TURN_KEY_LOOKUP_EXPIRED` before any HMAC work. So the fix is at mint time, not at the bound: the signal runtime mints the credential with `expiry = now + TTL - skew` (540 seconds for TTL 600 / skew 60). A minting clock running up to the skew allowance ahead of coturn's then yields at most TTL of real-time validity, exactly — which is what makes the TTL-length completion bound and rotation overlap true. Verified first-hand on the proof venue (2026-10-09, backend-lead re-review): a username timestamped one hour in the past, sent verbatim, was refused 30 × error 401 / 0 allocations; a timestamp 600 s in the future was accepted. (An earlier reading of this note claimed the timestamp is not enforced — that reading was confounded by `turnutils_uclient -W`, which generates its own credential and ignores the supplied username; it is wrong and is corrected here.)

**Important:** Deleting the room-to-Router map alone is **not** revocation (D5 item 2). The `DestroyRoom` gRPC call is required.

### Rolling back a secret rotation

If a rotation causes authentication failures:

1. **Restore the old secret** in the coturn configuration (re-add it alongside the new secret).
2. Verify that credentials minted under the old secret validate again.
3. Signal runtime can resume minting under the old secret if needed.
4. Once the issue is resolved, re-attempt the rotation with a fresh overlap window.

### Rolling back quota changes

If `max-bps` or `total-quota` changes cause issues:

1. Revert to the values in the table above.
2. Reload coturn configuration (SIGHUP or pod restart).
3. Verify that new allocations succeed at the expected rate.

## Emergency procedures

### Clearing all TURN allocations

To immediately invalidate all TURN credentials:

1. Rotate the `static-auth-secret` to a new value (invalidates all existing credentials instantly).
2. All existing allocations fail on the next request.
3. New credentials mint under the new secret only.

**Note:** This is a blunt instrument — it affects all sessions, not just one room. Use only for security incidents.

### Disabling TURN relay entirely

1. Set `total-quota=0` in coturn configuration.
2. No new allocations are created.
3. Existing allocations continue until their TTL expires.

## Verification

After any lifecycle operation, verify:

- [ ] New credentials validate: `turnutils_uclient -u <username> -w <password> <coturn-host>`
- [ ] Expired credentials are rejected
- [ ] Quota enforcement works: allocations beyond `total-quota` receive STUN error 486
- [ ] Rate limiting works: relayed throughput stays at or below `max-bps`
