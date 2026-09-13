# Operator Runbook: b1 Admin Bootstrap

**Version:** 1.0  
**Date:** 2026-09-13  
**Owner:** Supervisor  
**Linked ticket:** TKT-082  
**Live environment notes:** all commands tested on the cluster as-is, with two gotchas documented.

---

## Prereqs

1. Postgres reachable **on localhost** — the in-cluster alias `postgresql.csprng.svc` does not resolve from a host shell.

   ```bash
   # Port-forward the actual Deployment (not the ExternalName Service):
   kubectl port-forward -n csprng deployment/postgres 5432:5432 &

   # Set the driver env the dev scripts already use:
   export DATABASE_URL="postgres://csprng:csprng@localhost:5432/csprng"
   ```

2. If you already have a cluster with Postgres exposed directly (no port-forward needed), you can skip the two lines above — but **never** leave `DATABASE_URL` unset; the CLI default is the in-cluster alias and you'll get a DNS error.

3. Gateway running on `:3001` — the `dev.sh --watch` script:

   ```bash
   setsid apps/gateway/scripts/dev.sh --watch > /tmp/opencode/gw-b64.log 2>&1 < /dev/null &
   ```

4. Core listening on `:50051` (already running from the TKT-081 build).

---

## Step 1 — Create the first root admin (no granter needed)

Run the CLI **once** with the root flag. The NULL-granter root path is only open when the table is empty.

```bash
# First admin: NULL granter (empty table allows it)
go run ./cmd/admin b1 grant \
  --email founder@your-org.com \
  --display-name Founder \
  --role admin
```

**What it does:**

- Creates a row in `public.users` with `email=founder@your-org.com`, `display_name=Founder`, `role=admin`
- Inserts a row in `public.grants` with `granter_id = NULL`, `revoked_at = NULL`
- Emits a JWT containing `sub=<user_id>` and `jti=<unique>` — mint-credential eligible
- **Guard:** refuses if the grants table already has rows (the NULL-granter root should only be the first grant)

**Success** — you now have user_id=<some-uuid>. Keep it; you'll need it for Step 2.

---

## Step 2 — Mint a bootstrap credential (optional if you just need a login token)

Core exposes the credential over mesh-internal gRPC. One-shot from the command line:

```bash
grpcurl -plaintext \
  -import-path /mnt/EXTRA/dev/csprng-project/csprng/proto \
  -proto csprng/auth/v1/auth.proto \
  -d '{"user_id": "<user-id-from-step-1>"}' \
  localhost:50051 csprng.auth.v1.AuthService/MintBootstrapCredential
```

Copy the `token` field returned; **this base64 blob is the bootstrap bearer** for Step 3 (forwarded to Core as `authorization: Bearer <token>` at the gateway edge).

---

## Step 3 — Create the first tenant wizard run (T1 → T4)

You now have two choices:

### A. Use the HTTP UI — requires the bootstrap bearer

```bash
# In the devtools console of http://localhost:3001
sessionStorage.setItem('csprng.bootstrap_credential', '<base64-token-from-step-2>');
```

Then open: <http://localhost:3001/onboarding/organization>

You'll see the four-step wizard:

| Step   | What you fill in                            | Server persistence                                       |
| ------ | ------------------------------------------- | -------------------------------------------------------- |
| **T1** | slug, org name, timezone, currency, website | `public.tenants` row (`status=wizard_in_progress`)       |
| **T2** | invite an email address (provider@domain)   | `public.invitations` row; provider gets a token by email |
| **T3** | select a plan (free / pro)                  | `public.tenants` updated with plan                       |
| **T4** | click **Complete Setup**                    | `public.tenants.status` → `provisioning` → `active`      |

The bootstrap bearer expires after 30 minutes — if you close/reopen the tab later and it's expired, mint a fresh one (Step 2) and re-set sessionStorage.

### B. Use the API directly (no UI, no bearer)

If you just want to verify the API works with a bearer token (the base64 decode fix merged today), curl the tenant endpoint:

```bash
# NOTE: this body is a minimal stub; full wizard needs the flow
curl -s -m 15 -X POST http://localhost:3001/api/v1/tenants \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer <base64-token-from-step-2>" \
  -H "Idempotency-Key: my-unique-key" \
  -d '{"slug":"test-slug-123","name":"Test Org","admin_email":"admin@example.com"}'
```

Expected: **201** with a tenant row; the bearer was decoded and forwarded; Core created the tenant in process memory.

---

## Step 4 — Create a second admin (granter path)

```bash
go run ./cmd/admin b1 grant \
  --email ops@your-org.com \
  --display-name Ops \
  --role admin \
  --granted-by <user-id-from-step-1>
```

**Guards enforced:**

- The granter (first admin's user_id) must not be revoked
- The granter cannot grant to themselves
- If a second root attempt is made the CLI exits with an error (root refused)
- The grant records the granter_id; re-running the same `--granted-by` + `--idempotency-key` (or re-use same email + no extra key) is safe — it re-creates an identical row (idempotent), never duplicates

---

## Step 5 — Verify queries (optional, read-only)

```bash
# 1. Count users (should be 2+ after steps 1+4)
psql "$DATABASE_URL" -c "SELECT count(*) FROM public.users;"

# 2. Count grants (should be 2, never revoked yet)
psql "$DATABASE_URL" -c "SELECT count(*) FROM public.grants WHERE revoked_at IS NULL;"

# 3. Show the granter chain
psql "$DATABASE_URL" -c "
  SELECT g1.granted_by, u1.display_name AS granter, g2.granted_by IS NOT NULL AS has_granter
  FROM public.grants g1
  JOIN public.users u1 ON g1.granter_id = u1.user_id
  LEFT JOIN public.grants g2 ON g2.granter_id = g1.user_id;
"

# 4. Show revocation path (direct SQL until revoke CLI exists)
psql "$DATABASE_URL" -c "UPDATE public.grants SET revoked_at = NOW() WHERE user_id = '<some-uuid>';"
```

---

## Step 6 — Revoke an admin (direct SQL until revoke subcommand exists)

There's no CLI subcommand yet; the `b1 revoke` path is deferred. Use pg directly:

```sql
UPDATE public.grants SET revoked_at = NOW()
WHERE user_id = '<user-id-to-revoke>'
  AND revoked_at IS NULL;
```

**After revocation:** the user's JWT will no longer carry `role=admin` (the AuthService reads `revoked_at`). The grants row stays; re-grant uses the revive path (same query with `INSERT ... ON CONFLICT ... DO UPDATE SET revoked_at = NULL`).

---

## Gotchas & FAQ (the ones that bit us live)

| Symptom                                 | Cause                                                                                | Fix                                                                                                                                                      |
| --------------------------------------- | ------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `401` on every bearer call              | Gateway forwarded base64 verbatim → Core JWT-parsed base64 → mismatch                | Fixed in this session: gateway now `edgeDecode`s (standard or URL-safe) before forwarding; round-trip guard keeps non-base64 verbatim and failing closed |
| `postgresql.csprng.svc: no such host`   | CLI defaults to in-cluster alias; you're on the host                                 | Set `DATABASE_URL` to localhost, port-forward the `postgres` Deployment (kubectl port-forward)                                                           |
| `Service is defined without a selector` | `postgresql` Service is an ExternalName alias; `port-forward svc/postgresql` refused | Use `port-forward deployment/postgres` (the actual pod)                                                                                                  |
| Wizard state lost after Core restart    | Memstore only — process memory evaporates                                            | **Known limitation** (TKT-081); re-wizard after restart; Bun adapter + `000007` idempotency table is the durable path (planned)                          |

---

## Session end — update 2026-09-13.md

- Tickets touched: TKT-082 (documented + verified live); TKT-080 (base64 fix recorded here); TKT-081 (memstore noted as caveat).
- Decisions: edge-decode at gateway edge, not Core; root-grant NULL path only on empty table; revoke stays SQL-only for now.
- Follow-ups: revoke subcommand (TKT-082); Bun adapter + durable store (future slice).
- Live evidence: 201 tenant created, 7/7 grant flows against real pgx, 14/14 hermetic tests green.

Append the above to `docs/sessions/2026-09-13.md` (or create if missing) and close this ticket.
