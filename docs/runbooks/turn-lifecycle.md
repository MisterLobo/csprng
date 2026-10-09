# TURN Lifecycle Runbook

**Audience:** devops-deploy, backend-lead, on-call
**Scope:** coturn TURN/STUN relay credential lifecycle in the dev/test venue (single-replica k3d cluster, 1-1 sessions)
**Source of truth:** [ADR-022 D5](../adr/ADR-022-webrtc-sfu-signaling.md#d5--turn-coturn-with-per-session-hmac-credentials), [TKT-207a](../tickets/TKT-207a-precode-gates.md) decision log

## Configuration values

| Parameter                            | Value                                                          | Source                               |
| ------------------------------------ | -------------------------------------------------------------- | ------------------------------------ |
| Credential TTL                       | 600 seconds (10 minutes)                                       | TKT-207a decision log 2026-10-07     |
| Clock-skew allowance                 | 60 seconds                                                     | TKT-207a decision log 2026-10-07     |
| Revocation completion bound          | 660 seconds (= TTL + clock-skew allowance)                     | TKT-207a decision log 2026-10-09     |
| Rotation overlap                     | 660 seconds (= TTL + clock-skew allowance)                     | TKT-207a decision log 2026-10-09     |
| max-bps (per allocation)             | 1,000,000 bps (1 Mbps)                                         | TKT-207a decision log 2026-10-07     |
| total-quota (concurrent allocations) | 10                                                             | TKT-207a decision log 2026-10-07     |
| HMAC algorithm                       | HMAC-SHA1                                                      | coturn TURN REST API (RFC 5389/6062) |
| Username grammar                     | `<expiry-unix>:<tenant-id>:<room-id>:<peer-id>:<room-jwt-jti>` | TKT-207a decision log 2026-10-07     |

## Normal operations

### Credential minting

The signal runtime mints TURN credentials per session using the TURN REST API:

1. Compute `expiry = now + 600` (TTL in unix seconds).
2. Build username: `<expiry>:<tenant>:<room>:<peer>:<room-jwt-jti>`.
3. Compute password: `base64(HMAC-SHA1(static-auth-secret, username))`.
4. Return the credential to the client via the signaling plane.

### Credential expiration

Credentials expire automatically when the unix timestamp in the username is reached. No server-side cleanup is required — coturn validates the timestamp on each allocation request.

### Secret rotation

1. Generate a new `static-auth-secret`.
2. Configure coturn with **both** old and new secrets (dual-active window = 660 seconds = TTL + clock-skew allowance).
3. Signal runtime mints new credentials under the new secret only.
4. After the overlap window (660 seconds), remove the old secret from coturn config.
5. Credentials minted under the old secret expire naturally at their TTL.

## Rollback / Revocation

### Revoking a room's TURN access

coturn TURN REST credentials are **stateless** — validated from `static-auth-secret`, not stored per credential. There is no per-credential revocation mechanism.

**To revoke all TURN access for a room:**

1. Call `Rtc.DestroyRoom` gRPC (D6) — this is the authoritative revocation trigger.
2. The signal runtime stops minting credentials for the room.
3. Outstanding credentials remain valid only until their TTL expires (maximum 600 seconds, plus the clock-skew allowance at the enforcement boundary — see the note below).
4. The completion bound is **660 seconds** (= TTL + clock-skew allowance) — after this window, no credential for the room can validate.

**Why the completion bound is TTL + skew, not TTL:** coturn enforces the credential window from **its own clock**, not from the timestamp embedded in the username — verified first-hand on the proof venue (2026-10-09): a username timestamp 660 s in the future was accepted, a timestamp 300 s in the past was still accepted, and coturn's log rewrote every session's expiry to its own clock + 600 regardless of the embedded value. The signal runtime's revocation bookkeeping is anchored at its own mint-time clock, so a runtime whose clock trails coturn's by up to the skew allowance retires the old secret (and declares credentials dead) up to 60 s before coturn's sessions actually end. Anchoring the bounds at TTL + skew (660 s) covers coturn's enforcement under any skew within the allowance; anchoring them at TTL (600 s) leaves the exact authentication gap D5 item 4 forbids.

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
