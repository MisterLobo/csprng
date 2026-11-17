# Market-catalogue mint — manual live proof (agent hands off, operator hands on the keys)

**Authority:** user ruling 2026-11-17 in-session: _"i will run the live proof manually not automated"_. Nothing here gets run by an agent. The mint path under test:

`admin ⇒ Save ⇒ pg commit ⇒ outbox row ⇒ NATS JetStream marketplace.<slug>.mint ⇒ consumer (cmd/core) ⇒ Stripe artefacts (Product + Price per saved rung; WebhookEndpoint if AC15 re-ruled; $0 for consumer-`free`)`

The objective: see the artefacts exist in your Stripe **testmode** dashboard with `Stripe-Account:` hints matching the tenant's ordinary account, and verify the receipting discipline (`tenant_unwrap_op` audit rows) via venue psql.

---

## Phase 0 — Venue requirements (these are conditions, not acts; any unmet ⇒ do not proceed)

1. The market-catalogue migration pair 000052 + 000053 has been applied to the durable venue (see the dedicated-venue **`provision-rls-venue.sh`** script — unique `CSPRNG_RLS_TEST_ROLE=csprngtest_market_runbook` / `CSPRNG_RLS_TEST_DATABASE=csprngtest_market_runbook` wrapper to avoid clobbering anything real).
2. `public.market_template` carries the 12 seeded rows (`free` + 11 paid: consumer/provider × Basic/Pro/Premium, guardian-solo/family, org-starter/team/scale).
3. Stage B lanes landed on `develop` at this commit. Verify:
   - `ls apps/core/internal/catalog/pipeline.go`
   - `ls apps/core/internal/mint/consumer.go`
   - `ls apps/core/internal/mint/relay.go 2>/dev/null || echo "RELAY ABSENT — mint consumer not yet wired; do not proceed"`
   - `ls apps/core/cmd/core/main.go` (check for the `CSPRNG_MARKET_MINT_CONSUMER` env flag or equivalent gating the goroutine start)
4. `apps/admin` work in TKT-316q is merged on your `develop` (you should see `/tenant-onboard/market-catalog/page.tsx` rendered as a real wizard, not inert stubs)
5. **A Stripe testmode account you own** — its secret key (`sk_test_…`) and publishable key are set under the dev env exactly as names:
   ```
   STRIPE_PUBLISHABLE_KEY=pk_test_…
   STRIPE_SECRET_KEY=sk_test_…   (or however apps/ops reads them — the SaaS lanes already load `.env.local`)
   ```
   These never hit the corpus. Nothing in this repo ever logs or commits them. The platform custody pinned 2026-11-15 is `workforce-only at dev opt-in; prod = OpenBao Transit`.
6. A test tenant that has completed its Wizard (allowing at least one `b2.org_admin`-class admin session to `/tenant-onboard/market-catalog/`).

## Phase 1 — The venue

```bash
# (a) exclusive scratch venue on durable 5432; name yours, never the reserved one
cd apps/core
CSPRNG_RLS_TEST_ROLE=csprngtest_market_runbook CSPRNG_RLS_TEST_DATABASE=csprngtest_market_runbook \
  bash scripts/provision-rls-venue.sh
# Role + DB provisioned + baseline extensions installed. The output tells you the DSN.
```

```bash
# (b) apply committed 0000000-chain — write the ledger by bun/migrate (as the RLS lane does):
export CSPRNG_RLS_TEST_DATABASE_URL=<the-DSN-the-script-printed>
export CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1
# For this proof the goods you need are: 000052 (market_template / mint_outbox / price_changes / dedup_ledger) and 000053 (price_changes extend).
# The minimal intended proof is 000052+000053; full-chain application is also OK.
```

Seed the market template (only that — never SaaS):

```bash
DATABASE_URL=<same-DSN> ./cmd/provision-catalog/provision-catalog seed --topology=market
```

Expected tail: `seeded market_template: 12 rows` (or equivalent class name).

## Phase 2 — The live walk

1. `tilt up` (or the dev cluster of choice); wait for all healthy pods; hit the admin HTTP port (typically localhost:3000-something per `apps/admin` — check `.env`).
2. Fetch the wizard: `/tenant-onboard/market-catalog?slug=<your-runbook-tenant-slug>` via the browser.
3. Author overrides: any rungs you want, amounts above floors (`FLOOR = amount floor for preset rows`: $5/$15/$30 consumer-side; $8/$15 guardian; $49/$99/$199 org; `free` is $0 always).
4. Submit the form once. The page shows a receipt row. Your Stripe testmode dashboard shows new Product(s) + Price(s) created under the tenant-ordinary account (matching `metadata`-`lookup_key` discipline from the SaaS lane — for the catalogue artefacts, `lookup_key = market_<slug>_<rung>` or whatever the mint pins — check via Stripe dashboard).
5. **Do not touch `Confirm/post` with the live production keys.** Everything is testmode.
6. Record audit rows (venue psql):
   ```sql
   SELECT kid, verdict, ids, scope FROM tenant_audit_log ORDER BY created_at DESC LIMIT 20;
   -- expect `tenant_unwrap_op` rows with `scope=tenant_market` plus integrity `pass`-verdicts
   ```

## Phase 3 — Cleanup / record

```sql
DROP DATABASE IF EXISTS csprngtest_market_runbook;
DROP ROLE IF EXISTS csprngtest_market_runbook;
```

Evidence to record (by addition in `docs/sessions/YYYY-MM-DD.md`): the tenant slug; the artefacts' `pi_…`/`prod_…` /`price_…` ids (these are testmode ids, safe to record); the count of `tenant_unwrap_op` rows; the outbox row state (`pub_at` set); confirmation that your Stripe testmode dashboard lists the artefacts under the tenant's account (not the platform's); anything that surprised you.

If a gate regressed downstream of the mint (e.g. a `gate-*.mjs` fires) — record the verdict and **stop**. Do not bend a gate to get past it on the live proof.
