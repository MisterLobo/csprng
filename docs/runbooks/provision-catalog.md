# Runbook — `provision-catalog` (TKT-365c): deploy-time SaaS catalogue provisioner + read-only reconciler

**Status of this doc:** written against the code at HEAD `83f24f5e5e768053e6ec03850f82279cade95940` (code unchanged since `cb686dd31`, the last code-touching commit; the re-pin at the TKT-365c close and everything after it are docs-only); updated 2026-11-16 for TKT-365f (the deploy wiring row below). It documents what the binary _actually does_, not what any of us remember it should do. When this file and the code disagree, the code is right.

## What this is

`provision-catalog` is **the only process that ever creates or verifies** the platform SaaS catalogue's Stripe artefacts on the platform ordinary account. It is **one-shot, deploy-time, pre-serve** — never per replica, never at boot, never on a request path, never importable by the app server. If it refuses or fails, the catalogue is not served and the deploy stops. Migration-green + provisioner-red ⇒ honestly red, never drifted green.

It mints exactly **four artefacts**, USD-only, interval `month|year` × `interval_count=1`, `metadata.plan_key` byte-equal to the row key:

| Key                  | Product                                 | Price (minor units) | Cadence |
| -------------------- | --------------------------------------- | ------------------- | ------- |
| `pro`                | Pro (ensured)                           | `9900`              | month   |
| `scale`              | Scale (ensured)                         | `39900`             | month   |
| `enterprise-monthly` | Enterprise (ensured once, not sellable) | `150000`            | month   |
| `enterprise-annual`  | Enterprise (ensured once, not sellable) | `1800000`           | year    |

The manifest enumeration is exactly those four keys. `price_present` flips to `true` per key **only after live verify persisted** by this lane — never by migration, boot, reconciler, or human. There is no best-effort path, no warn-and-continue, no partial provision.

## `.env` loads in the **dev venue only** (user ruling 2026-11-15)

`apps/core/.env` is read by the **core server** (via `LoadConfig`). This binary follows a narrower, user-ruled posture: **`main()` may load `./.env` at process start, ONLY when the process is not prod-class** — prod posture is decided by the strictest signal: `--release-mode` anywhere in argv, or `ENV`/`APP_ENV` carrying exactly `prod`/`production`/`staging` (case-insensitive). Anything else permits the dev convenience load; prod never loads `.env`, and prod's custody boundary is Transit, full stop.

If you want the dev venue REPLACED by the inline venue, just unset the tokens/values — everything is `os.Getenv` regardless as before; prod behavior is byte-identical to the reviewed pre-rule build.

Verified at this HEAD: `apps/core/cmd/provision-catalog/main.go` (prodPostureArgs + gated `godotenv.Load()`); gate tables prove prod-class ⇒ no load.

## Invocations

### `provision` — the deploy step

```bash
# dev venue (.env loads here when not prod-class — set what you want in apps/core/.env or inline):
ENV=development APP_ENV=development CSPRNG_STRIPE_DEV_WIRE=1 \
  STRIPE_SECRET_KEY=… STRIPE_WH_SECRET=… \
  go run ./cmd/provision-catalog provision \
  --catalog-source infrastructure/catalog/artefacts.json
```

```bash
# production (release lane wires this pre-serve; the pin is the manifest of trust):
ENV=production APP_ENV=production \
  CSPRNG_CATALOG_RELEASE_SHA256=<64-hex sha256 of artefacts.json at the release tag> \
  go run ./cmd/provision-catalog provision
# --catalog-source defaults to infrastructure/catalog/artefacts.json
```

Flags: `--catalog-source` (path; default `infrastructure/catalog/artefacts.json`), `--release-mode` (prod semantics everywhere, dev flag inert). Everything prod refuses: arbitrary invocation inputs regardless of env vars, flags, or config.

Output on success (in a fully bound world after the user's deploy-rehearsal ruling — not at this HEAD): one line `provision-catalog: 4 artefacts verified; manifest persisted; price_present flipped`. Output on ANY refusal: `provision-catalog: refused (class: <class>)` on stderr, exit 1, plus one mask-only audit row; no Stripe call may have happened. Refusals report a **class only** — never a value, id, amount, or host.

### `reconcile` — the read-only auditor

```bash
ENV=production APP_ENV=production \
  go run ./cmd/provision-catalog reconcile --verdict-ttl-hours 6
```

Read-only: lookup-by-handle → re-read → recompute digest → compare against manifest → **write a verdict row only** (verdict + TTL required > 0). No Stripe write methods are constructible on the reconciler's client interface (compile/reflection-asserted). Any mismatch/absence/indeterminacy/unrecognised artefact ⇒ the plan is not sellable for new confirms; existing subscriptions unaffected; repair only by explicit operator act + `provision` rerun.

At this HEAD, `reconcile` refuses pre-construction with `carrier_unbound` (the verdict carrier is unbuilt — the reconciler's TTL/verdict lane stays unwired until the deploy ruling, not-decided row 5). That refusal is by design, not brokenness.

## Environment contract — mode resolution (strictest-signal-wins, fail-closed)

`DetectMode` resolves before any file read, custody construction, or Stripe contact:

| Signal(s)                                                               | Posture                                     |
| ----------------------------------------------------------------------- | ------------------------------------------- |
| `ENV`/`APP_ENV` either = `prod` \| `production` \| `staging` (any case) | **prod** — dev flag inert, Transit always   |
| `--release-mode`                                                        | **prod** everywhere                         |
| both `ENV`+`APP_ENV` = dev-class (`development`/`dev`/`test`/`local`)   | dev                                         |
| one of `ENV`/`APP_ENV` missing/unset/`unset`/`none`/`null`              | **`mode_unambiguously_missing`** (no guess) |
| dev-lean unruled (`staging-eu`, `qa`, …) or mixed/other                 | **`mode_ambiguous`**                        |

Note the loading discipline the code actually uses, both from `os.Getenv` (never from a `.env`): `ENV` is consumed by the core `internal/config` package for `Config.Env` (its default is `development` — the A-floor advisory A1 flags that manufacturing a dev signal; read the ticket). `APP_ENV` is the literal name `WireStripe`'s prod-refusal consults. Neither is guessed into existence.

## Custody contract

**Prod (always):** OpenBao KV-v2 at `OPENBAO_ADDR` (default `https://localhost:8200`) → Transit KV-v2 read at `secret/data/stripe/platform/api-key` (`KVVolume`); the `webhook-secret` path exists in pins but is never consumed here (no webhook leg, ever). The unwrap happens **once, at process start**; plaintext lives only inside the construction frame; `vault:`-prefixed material refuses as `ciphertext_at_plaintext_seam`; the key must be non-empty (`transit_secret_shape` otherwise). `CSPRNG_STRIPE_DEV_WIRE` is never read in prod.

**Dev (opt-in only):** all-or-nothing — `CSPRNG_STRIPE_DEV_WIRE=1` **and** `STRIPE_SECRET_KEY` **and** `STRIPE_WH_SECRET`, both non-empty, no `vault:` prefix. Missing opt-in ⇒ `dev_optin_missing`; missing names/values ⇒ `dev_venue_missing`. In prod none of the three is consulted, ever.

**`.env` is not an alternative venue** for this binary (see above). If you need the dev venue, export the names in the invoking shell.

## Deploy wiring posture (TKT-365f) — bound composition, rehearsal still unauthorised

Since TKT-365f, `cmd/provision-catalog provision` **binds the durable Postgres binding at process start**, once per run, in the single composition shared by the dev and prod postures: one lazy `PostgresStore` bound to `Plans` (read-only over `public.plans` via the `000050_plan_registry` pair), `Manifest` (the `public.plan_manifest` carrier via `000051_plan_manifest`; `PutManifest` persists verified rows only), and `Presence` (the one-way, true-only flip over `public.plans`). The boot-time read binding and the provisioner adopt the SAME carrier — one carrier, one binding each, never a second schema. An unset `DATABASE_URL` never dials any default cluster: the store fails closed at first access and the run refuses with the engine's mapped class (`plans_undecidable` / `flip_write`).

- **A zero-config deploy refuses exactly as it always has.** Prod with no release pin ⇒ `release_pin_absent`, before any custody construction, zero Stripe calls; prod `--release-mode` with dummies and no pin ⇒ `release_pin_absent` (custody construction precedes the plans read, so the all-retired bar is expressible in prod only as `release_pin_absent`); `reconcile` stays `carrier_unbound`. Nothing about the artefact set, the four keys, the fail-fast ordering, or the double release-pin barrier moved.
- **The rehearsal is the armed state, and this doc does NOT authorise it.** The first `price_present=true` flip happens only when the user rules the deploy rehearsal; until then the honest state is: registry seeded `price_present=false`, manifest sentinel, binding wired but refusing. Testmode artefacts and any chargeability claim are the rehearsal's subject, never this wiring's.
- **`plans_source_unbound` is NOT expected in the bound world.** It is reachable only via the nil-`Plans` seam-integrity construction refusal inside `NewProvisioner` — never through the wired composition. A bound world with an unreadable plans registry refuses with `plans_undecidable`.
- Running this binary against any venue, creating a release tag, and the first rehearsal remain the user's rulings — never an operator convenience.

## The policy artefact (`infrastructure/catalog/artefacts.json`)

Committed, human-reviewable, provisioner+CI+humans only. **The app/boot never loads it.** Its cells are the only source of `unit_amount`, `currency`, `interval`, `interval_count`, `metadata.plan_key`.

Contract (enforced by `ParsePolicyArtefact` fail-closed, exit non-zero before any Stripe call on ANY violation):

- top-level JSON array; **exactly four rows**; duplicates refused;
- exactly five cells per row — `plan_key`, `unit_amount`, `currency`, `interval`, `interval_count`; no sixth cell;
- `plan_key` ∈ `pro` | `scale` | `enterprise-monthly` | `enterprise-annual` (lower-case, hyphenated);
- `unit_amount` integer minor units, strictly positive, no sign/fraction/exponent;
- `currency` exactly `usd`; `interval` ∈ `month` | `year`; `interval_count` exactly `1`.

Byte-equality of the row key with the Prices' `metadata.plan_key` is structural at parse (the key seeds the price's metadata) and is asserted again at verify-after-create. Sample artefact committed at this HEAD (see `git log` for `d34f2d66e`) — committed desired-state cells, **not** a secret, **not** release-pinned; the release lane computes and pins `CSPRNG_CATALOG_RELEASE_SHA256` at the first tag.

To change amounts lawfully: the **amount-class diff gate** (`scripts/gate-amount-class-diff.mjs`) blocks any amount-class-cell change between the last release tag and HEAD until a product+lead ratification pair attaches; out-of-band changes ride the D-6 (365e) sudo/maker-checker lane. Never edit the artefact in the app, never edit it to "fix" a prod pin — the pin is env-supplied, the artefact is content-addressed to whatever you committed.

## Release/tag discipline (owed, never improvised)

Prod runs exactly this comparison: `sha256(artefacts.json)` vs `CSPRNG_CATALOG_RELEASE_SHA256`. **Absent ⇒ `release_pin_absent` (refusal). Mismatch ⇒ `release_pin_mismatch`.** Both are checked twice — fail-fast at the entry and as a second barrier inside the engine. There is **no release tag and no CODEOWNERS at HEAD** — the gate demonstrably blocks (`exit 1`, "never a green pass"), which is the designed posture, not a test of the artefact's validity. The first release tag + pinned digest are the release lane's acts. Do not create the tag to make a run green. Do not edit the artefact to match an existing tag.

## Refusal class glossary — what the operator does next

| Class                                                                                                           | Means                                                                                    | Operator act                                                                                                                            |
| --------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| `mode_unambiguously_missing`                                                                                    | One of `ENV`/`APP_ENV` missing/unset                                                     | Set both in the invoking shell (see env contract)                                                                                       |
| `mode_ambiguous`                                                                                                | One carries unruled dev-lean/staging or unruled token                                    | Fix signals; prod tokens only, or release-mode                                                                                          |
| `dev_optin_missing`                                                                                             | dev posture, `CSPRNG_STRIPE_DEV_WIRE≠1`                                                  | Set it (dev only) if you really want the dev venue                                                                                      |
| `dev_venue_missing`                                                                                             | dev posture; key/wh name empty                                                           | Export real dev names (from your own `.env`, inline)                                                                                    |
| `release_pin_absent`                                                                                            | prod; env pin unset/blank/wrong shape                                                    | Release lane: commit the artefact, compute sha256, set env from the tag                                                                 |
| `release_pin_mismatch`                                                                                          | prod; content≠pin                                                                        | Artefact reverted to the tagged content, or the tag is stale — never edit the artefact to fit the pin                                   |
| `parse_<*>` (utf8/schema/enum/key_unknown/unit_amount/currency/interval/interval_count/row_count/duplicate_key) | artefact violates the closed schema                                                      | Fix the artefact; keys never change; amounts via amount-class gate                                                                      |
| `plans_source_unbound`                                                                                          | nil-`Plans` construction refusal only (never expected in the bound world since TKT-365f) | Seam-integrity refusal — investigate the composition; a bound registry read fails as `plans_undecidable` instead                        |
| `carrier_unbound`                                                                                               | verdict carrier not bound (reconciler lane unwired; not-decided row 5)                   | The reconciler lane owns it; never "wire it up" here                                                                                    |
| `transit_client`/`transit_read`/`transit_secret_shape`/`ciphertext_at_plaintext_seam`                           | prod custody construction failed                                                         | Fix OpenBao address/ Transit mount/policy; the values never print; the names above name the class only                                  |
| `<absence/mismatch/undecidable/duplicate/artifact-*>` classes                                                   | artefact failed lookup-before-create/verify-after-create                                 | Investigate Stripe by handle; the one-shot repairs nothing; rerun requires an operator act; the deploy did NOT flip any `price_present` |
| `reconcile_failed`                                                                                              | verdict loop failed mid-write                                                            | At most partial verdicts written; rerun `reconcile`; ask the verdict carrier's owner (not-decided row 5)                                |
| `enumeration_violation`                                                                                         | Stripe account holds an unrecognised artefact                                            | SRE/triage: identify the foreign object; never adopt it; never archive it here                                                          |

## Troubleshooting from recent sessions (real outputs)

- `provision-catalog: refused (class: mode_unambiguously_missing); exit status 1` — you ran without both `ENV`/`APP_ENV` set. `apps/core/.env` does **not** supply them to this binary. Fix per env contract.
- `dev_venue_missing` — you set the flag and one of the dev names in the shell but not both (or `go run` from a dir without the shell env). Export inline; the binary never reads `.env`.
- `plans_source_unbound` — not expected since TKT-365f bound the composition at process start; it survives only as the nil-`Plans` seam-integrity construction refusal, never through the wired binary (a bound registry read that fails reports `plans_undecidable`).
- 27 minutes hunting `.env` load-ordering is the failure mode this doc exists to prevent.

## What is wired vs. what is not (at this HEAD, honestly)

Wired: the whole engine, the parser, the custody construction in both postures, the release-pin check (double barrier), the digest (`stripe-catalog-digest-v1`, uint32-BE length-prefixed SHA-256 hex), the reconciler, the mask-only audit sink, the durable bindings (read `PlansReader`/`ManifestReader`; write `PutManifest` verified-only upsert; one-way true-only `PresenceWriter`) in the binary's composition (TKT-365f), the fail-closed `gate-amount-class-diff.mjs` (proven blocked).
Not wired: `reconcile`'s verdict carrier (not-decided row 5), the retail wiring into a deploy pipeline (not-decided row 1), the release tag, the amount-class gate's CI anchor (deploy ruling).

Nothing in this runbook authorises running the binary against any venue or creating a release tag. Both are the user's ruling at the release lane.

## `/readyz` and the catalogue gate (TKT-365d) — green is NOT a checkout grant

**`/readyz` green ≠ checkout allowed.** The readiness probe set gained an additive checker `plan_catalog` (ADR-012d D-4/D-14): it reads ONLY the migration-provisioned manifest carrier (`public.plan_manifest`, sentinel rows seeded `status='unverified'`) and the `public.plans` keyset (`status='active'`), with a hermetic, injected clock. Green requires, for **every** `public.plans` row with `status='active'`, a manifest row that is `verified`, non-sentinel (non-empty digest), and unexpired — all-or-nothing; one red key refuses the whole deployment. The migration ships sentinel/unverified rows; only this lane ever persists a verified digest; `/readyz` can therefore be green only after `provision` (this runbook) has verified the catalogue pre-serve.

- **Green grants nothing.** Admission discipline stays at the confirm seam (ADR-012a D5/D6/D7; ADR-012d D7): the confirm seam independently re-checks tenant → catalogue → keyset at attach/swap time. Never wire checkout off `/readyz`.
- **Red means the plans are unsellable now.** The body names the class token only (`catalog_artifact_absent` — absent/sentinel/TTL-lapsed; `catalog_undecidable` — store error/unrecognised cell). `catalog_artifact_mismatch` never comes from this checker (it never re-verifies; mismatch is the verdict carrier's class, TKT-365c). No plan names, digests, or values appear in the body; logs never carry them either (this checker logs nothing).
- **A green deploy before `provision` is a failed-closed deploy**, never a race to tolerate.
- **TTL lapse = unsellable.** The manifest row's `expires_at` (verify time + the provisioner's manifest TTL) lapses ⇒ red again; re-run `provision` to re-verify. There is no grace period, no warn mode, no "mostly fresh" state.
- **Store unreachable = red.** If the manifest or registry read fails, the deployment does not serve the catalogue (`catalog_undecidable`). Investigate the database; never bypass the probe.
- **A green `/readyz` does not prove checkout works end-to-end** — it proves only that the manifest says verified+fresh at probe time. The confirm seam remains the checkout authority, always.

Wiring: the checker is constructed at process start from `cfg.DatabaseURL` (a lazily opened, immediately read-and-closed connection per probe — no pool, no Stripe import reachable from the probes); it is additive in `DefaultCheckers` (the existing six probes are unchanged). The manifest carrier pair (`000051_plan_manifest`) is migration-provisioned with sentinel rows only; it is never written by the app, never by migration beyond the sentinel seed, and never readable as "verified" until this lane's provisioner has run.

## The `seed` backstop (TKT-365g) — explicit operator/deploy step, before `provision`, grants nothing

- **Explicit operator/deploy-invoked act**, run once per deploy (or once per venue) **before** `provision-catalog provision` — never inferred, never auto-chained out of `provision`, never part of `provision`, in **all postures** (dev and prod). Prod carries no pin requirement for it; the pin stays `provision`'s.
- **Additive idempotent backstop.** `provision-catalog seed` inserts exactly the four closed-enum keys (`pro`, `scale`, `enterprise-monthly`, `enterprise-annual`) as `status='active'`, `price_present=false`, `retired_at` NULL — `INSERT … ON CONFLICT (plan_key) DO NOTHING`, **byte-equal to the `000050` migration seed**, which remains authoritative. It exists for empty-substrate venues (DDL arrived by AutoMigrate, house chain never applied); those venues refuse every deploy at `plans_undecidable` until the seed runs — by design fail-closed.
- **Grants nothing, authorises nothing.** No `price_present=true` ever; the true-flip remains `provision`'s post-verify authority alone. No `public.plan_manifest` access, no Stripe/custody/Transit of any class, no policy artefact, no DDL of any class ever (an absent `public.plans` refuses by class `plans_absent` — it is never `CREATE TABLE`d here), no migration files.
- **Idempotent re-run.** A second run is a no-op (`seed_noop`, zero rows written); re-running after rows were deleted re-restores them byte-equal; pre-existing rows (including `retired` rows) are byte-untouched on the default path. The bare key `enterprise` is never admitted.
- **Operator-only destructive path (`--force`).** Revives exactly the retired rows of the four pinned keys to seed-defaults (`status='active'`, `retired_at=NULL`, `price_present=FALSE`). Requires **both** argv `--force` and `CSPRNG_CATALOG_SEED_FORCE_CONFIRM=YES_RESEED`; without the phrase the command refuses by class `seed_force` with zero writes. Never reachable from the deploy chain; never un-sells anything; never a third audit class.
- **Never a rehearsal authorisation.** The seed self-heals an empty registry; it authorises no checkout, no monetization, no deploy rehearsal. The first `price_present=true` remains the user's deploy-rehearsal ruling alone, and `provision`'s post-verify authority.
