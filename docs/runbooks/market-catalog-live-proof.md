# Market-catalogue mint — manual live proof (agent hands off, operator hands on the keys)

**Authority:** user ruling 2026-11-17 in-session: _"i will run the live proof manually not automated"_. Nothing here gets run by an agent. The mint path under test:

`admin ⇒ Save ⇒ pg commit ⇒ outbox row ⇒ NATS JetStream marketplace.<slug>.mint ⇒ consumer (cmd/core) ⇒ Stripe artefacts (Product + Price per saved rung; WebhookEndpoint if AC15 re-ruled; $0 for consumer-`free`)`

The objective: see the artefacts exist in your Stripe **testmode** dashboard with `Stripe-Account:` hints matching the tenant's ordinary account, and verify the receipting discipline (`tenant_unwrap_op` audit rows) via venue psql.

---

## Phase 0 — Venue requirements (these are conditions, not acts; any unmet ⇒ do not proceed)

0. **`:5432` venues only — the SQL_ASCII wall.** The durable cluster reports every database as `SQL_ASCII`; `cmd/migrate` refuses to apply the chain there. The sanctioned path is the phase-1 scratch venue (`provision-rls-venue.sh`) whose venue lane applies 000052+000053 — never hand-push migrations to a SQL*ASCII durable/dev venue without the venue lane's encoding-safe wiring. A Save without the chain fails exactly as "override_insert_failed" at the first rung — observed in-session 2026-11-17.
   0½. **Transit market KEK presence — NOT AVAILABLE AT HEAD: the mint is structurally impossible at HEAD.** The mint kernel unwraps `tenant/<slug>/kek/market/v{n}` per artefact; that key is not created by the market_template seed, by the chain, or by anything else in the normal dev/venue lifecycle — **AND the administrative verb that would provision it does not exist in this tree at HEAD** (`apps/core/cmd/admin` contains no `tenant ensure-transit-keys` or equivalent; TKT-316s is `Status: draft`). Also: even if a KEK existed, the custody seam is fail-closed at HEAD (the nil `wrappedKeyLookup` posture names TKT-316r as the awaited carrier — see `apps/core/cmd/core/mint_consumer.go` and the TRUTH rows appended 2026-11-17T20:xx). Two walls block the full live proof at HEAD, both instructed here, neither is inventable. The Save WILL fire end-to-end (plain pg — the walk DOES pass du moment the venue has the chain); everything past the Save is structurally blocked until TKT-316s lands AND TKT-316r lands AND the custody seam in `cmd/core` is pointed at both. The run-book honest end-to-end at HEAD is: ladder author → Save click → receipt 'Overrides are pending mint; nothing is sellable yet.' — nothing else happens. Do not try and force any of the mint rows below; they are gated by gate-unknown verbs deployed by other lanes on their own dispatch words.
   0¾. **The restricted-key paste step is TKT-316r's scope — it is NOT live in TKT-316q at this HEAD.** The wizard prompts no key today. Do not improvise a paste during the walk; the paste ceremony is a separate lane, and the live proof gate for the mint is your hands on it \_after* 316r closes. Until then, a walk that stops at the receipt is the honest expected end, and the residual is recorded as such.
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

## Phase 2 — The live walk (in-action on the browser — never a script)

The proof is you in the browser driving the admin wizard end-to-end against your own Stripe testmode account; **no agent, curl, click-bot, fixture, or harness fires this path**.

1. `tilt up` (or the dev cluster of choice — `docs/how-to-run-tests.md` or repo-root `make dev` analog) — wait until `/ready` answers; confirm the admin HTTP port answers from a browser.
2. **Open the admin shell in a real browser tab** — `http://localhost:<admin-port>/tenant-onboard/market-catalog` with the catalogue rendered for your tenant.
3. **Restricted key paste step** — the wizard demands a testmode restricted key: scope pinned by the lane pins (`product_create:write`, `price_create:write`, `webhook_endpoint.create` if AC15 re-ruled in, plus `retrieve`-class for verify) unless the Stripe dashboard shows your account's operation vector differs — the passport is visible in the page as the Paste ceremony.
4. **Author overrides** — type rung amounts directly. Preset floors render as visible markers; a below-floor amount surfaces immediately; the server refuses at commit regardless of the client.
5. **Save (submit)** — one click. The page renders a receipt row with the accepted-by token (or the refusal-class token) + snapshot id; the Stripe testmode dashboard tab you had open shows Products/Prices with the market lookup*key discipline (e.g. `market*<slug>\_<rung>`).
6. **Artefact observation** — confirm the artefacts are on the **tenant-ordinary Stripe account** (not the platform, not platform-saas); the webhook row (if any) shows the `whp_<uuid>` segment of the URL.
7. **Audit rows (sanctioned non-browser step)** — `psql -d <venue-dsn> -c "SELECT kid, verdict, ids, scope FROM tenant_audit_log ORDER BY created_at DESC LIMIT 20;"` — expect `tenant_unwrap_op` rows with `scope=tenant_market` for every artefact operation you just authorized; refusal-class outcomes produce distinct markers here.
8. **Everything is testmode** — under no circumstances does the walk transition to production keys from the same place; a belt: your Stripe keys in the dev shell are under env-source `STRIPE_SECRET_KEY:sk_test_…` (dev-only), never committed, never logged.

Any red here — browser hangs, artefacts missing, wrong account, audit shows an unexpected unwrap, refusal classes render badly — **stop**. The walk ends with the failure pin; nothing is "patched inline".

## Phase 3 — Cleanup / record

```sql
DROP DATABASE IF EXISTS csprngtest_market_runbook;
DROP ROLE IF EXISTS csprngtest_market_runbook;
```

Evidence to record (by addition in `docs/sessions/YYYY-MM-DD.md`): the tenant slug; the artefacts' `pi_…`/`prod_…` /`price_…` ids (these are testmode ids, safe to record); the count of `tenant_unwrap_op` rows; the outbox row state (`pub_at` set); confirmation that your Stripe testmode dashboard lists the artefacts under the tenant's account (not the platform's); anything that surprised you.

If a gate regressed downstream of the mint (e.g. a `gate-*.mjs` fires) — record the verdict and **stop**. Do not bend a gate to get past it on the live proof.
