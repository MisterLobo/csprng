<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316n — Market-catalogue Stripe mint lane — booking journey's money path for real (child of TKT-316; consuming build of ADR-041f)

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, security, database
- **Status:** draft
- **Responsible agent:** backend-dev (build lane) — cut agent has not dispatched; dispatch is the user's explicit ruling after the pre-flight loop
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); backend-dev (implementation when dispatched); backend-lead (buildable half — mint consumer, D4/D5, mandatory); database-lead (registry/seed/migration half — mandatory); security (custody/fail-closed half — D6 envelope, D5 mint refusal classes, D8 receipt, D7 identity precondition — mandatory); frontend-dev (the wizard seam if dispatched alongside; separate ticket unless the user rules the wizard in); frontend-lead (the authoring UI fold); devops-qa + doc-integrity FINAL at close
- **Created:** 2026-11-16
- **Created at HEAD:** `e525db2d02eb805caa86fbbbeedab59e4d941f44` (2026-11-16, measuring at cut)
- **Linked ADR:** [ADR-041f](../adr/ADR-041f-tenant-authored-market-catalogue.md) — **accepted 2026-11-16** (reviewed at `1c2c420c1`, user-accepted at `56e7eb1`). D1 topology · D2 template (key-only, value-free — persona-grouped token set, **ADR-041f amendment 2026-11-16**) · D3 floor artefact (posture pinned; values product's) · D4 Save (one all-at-once step; append-only `price_changes`; pg-first; outbox-after-commit; never Stripe before commit) · D5 mint (NATS tenant-scoped JetStream consumer; all-or-nothing; dedup by snapshot; never boot-time, never in-request) · D6 money-scope envelope (closed operation-kind allowlist: Invoice/Transfer/Subscription/Product/Price/WebhookEndpoint/Customer; excluded absolutely: payouts, disputes, balance writes, refunds, account management, Identity) · D7 identity pin (Enterprise precondition; Pro/Scale caps fold owed your ruling) · D8 receipt (one audit row per unwrap; `tenant_unwrap_op` owed class; AAD; never at rest) · D9 nothing superseded · D10 enforcement surfaces (Save refusal + mint admission refusal + mask-only) · D13 retirement/freeze pins + the CAS/orderings rider owed at dispatch pre-flight · Bucket B unchanged
- **Depends on:** nothing cut yet; **all dispatch rulings that gate the build live in this ticket as named not-decided rows; no agent binds or re-rules them.**

> **Priority justification (P2).** The market catalogue does not route a single purchase at HEAD: consumer payments on a tenant marketplace currently cannot happen for real, anywhere in the system. Not P1 (no Exploit/PII/crash; every refusal path fails closed; the failure is loud absence); not P3+ (the booking journey's money leg is the core monetiz*ation lane of the marketplace product).

## Goal

Build the consuming lane of the market catalogue: **the corpus's only path to a tenant-bound Stripe artefact set that booking payments ride.** The lane makes a market purchase charge for real against the tenant's own Stripe account, peer of the tenant's Connect platform, with the tenant's own wrapped restricted key — never CSPRNG's, never the platform's, never a full-access key anywhere. Deliverable shape per the ADR contract: **pg-first all-or-nothing — the committed pg state is the record of intent; Stripe is downstream.** The wizard's inert restricted-key block (`integrations/stripe`, TKT-371 landed inert) and the market catalogue's `Enterprise` readout stub become **live** under this ticket. Nothing in this ticket touches apps/web, 5432, migration files unless the implementing fold says so, `.env`, or mint any artefact at build time without the mint exercised on a venue.

## Reproduction / live evidence (user, 2026-11-16)

"backend for market Stripe integration must be cut/built for the booking journey payments to work for real."

No tenant-marketplace payment flow exists at HEAD: no consumer charge runs against a tenant's own Stripe account; no artefact set the booking saga could consume exists; the market-catalogue stub is inert (AC7 of TKT-371); the AC14 restricted-key block is inert (user ruling). The platform SaaS lane is unaffected by this ticket.

## Scope

In scope — exactly these lanes, cut into sequence at dispatch (name order at dispatch, per the carrier rulings):

1. **Template carrier ruling** (`M-Carrier`, owner database-lead + backend-lead, trigger: build dispatch ruling) — `public.market_template` (new platform table, the pinned default per D2's "((ii)) a new table keeps the byte-frozen SaaS closed-enum intact)") **or** closed-addition to `public.plans` with amendment folds of ADR-012a/012d/012e (three accepted artifacts amended by user ruling only). **Owed by the user at dispatch; never carpinned at cut.**
2. **Template seed** — `public.market_template` (or the satisfied carrier): one row per paid token, value-free; lifecycle cell (status/retired_at-class) and presence boolean only; seeded in `PublicModels()` the same commit as any model + ERD refresh. **Free row exists; chargeability-only; mints no artefact.**
3. **Token grouping (ADR-041f Amendment 2026-11-16, user ruling):** `free | consumer-basic | consumer-premium | consumer-premium | …` — the grouped taxonomy is pinned verbatim: Adult/Consumer/Provider → Basic + Pro + Premium; Parent/Guardian → Solo/Guardian + Family; Org → Starter + Team + Scale. **Literal key spellings are product's at the M-ProductRows packet; the amendment pins the grouping only.**
4. **`tenants_schema.price_changes`** — Bun model, tenant schema, append-only audit-like (never updated, never deleted), tuple shape hash-only/mask-only per ADR-043a discipline; REVOKE UPDATE/DELETE + append-only bar (per ADR-041f D10 row 1 as re-grounded 2026-11-16 by addition), or FORCE RLS named-policy **only if the owners rule it there** (the re-grounded bar is the pinned default).
5. **Pointer carrier for the tenant's catalogue choice** (expressibility question per ADR-041f D2: additive `tenants.market_catalogue`-class cell vs tenant-schema `price_overrides` row — **owner: build lane at dispatch; the ticket names no carrier and binds nothing to it**).
6. **Authoring Save path (D4)** — the all-at-once atomic Save under `apps/admin`:
   - all-or-nothing server pipeline: (a) preset floor check (D3; values owed by product packet — **blocked** until the floor artefact lands; the Save must refuse rather than floor-pass on absent floors); (b) persist override rows + append-only `price_changes` rows in one transaction; (c) publish-after-commit snapshot identity (never amounts/ids/key material) on the **tenant-scoped NATS lane** (subject per ADR-042 D5); (d) no Stripe call in-request, ever; refusal classes only; UI renders refusal honestly.
7. **Mint consumer (D5)** — NATS JetStream consumer, `MaxDeliver: 3`, `Nats-Msg-Id` dedup, ack-after-success; mint executes **all-or-nothing across the frozen set**; any single artefact failure ⇒ zero artefacts persist (dispose per the recovery procedure pinned at pre-flight — see Blocker `M-MintRecovery`); Free ⇒ no artefacts, ever; at-least-once + idempotent ⇒ at-most-once effect.
8. **D6 envelope enforcement** — the platform calls only the named operation kinds on the tenant's ordinary account under the delegated restricted key; anything outside the table **refuses by construction**; D7 (Identity never called on this lane; Enterprise precondition at onboarding verdict-sourced) unchecked; no Refund/Account/Payout/Dispute/balance/anti-fraud/Radar.
9. **Restricted-key custody (D8)** — the mint reads the tenant's wrapped restricted key via the existing L2-Transit seam; **per-call unwrap; AAD binding (§ADR-041c D5.3/D5.4 method); one audit row per unwrap via the `tenant_unwrap_op` class** (the class is **not minted yet** — see Blocker `M-UnwrapClass`); never logs the key; never at rest; never returns the key.
10. **Mint-time verification (D10)** — refusal classes at authoring Save and at mint admission; mask-only render; no verdict-tag render unless D7's source exists (it does not — mint-time verdict fence: consumer tag assertions pin the shape identically to verify the tag exists; absent source ⇒ mint admission refuses and records class).
11. **Spine audits** — `git diff` bar pinned: no artifact writes, no secrets, no `price_present` flips without the Free path being empty; venue = 15432 pgtest only; `git log --oneline -- '*.sql'` empty at close (SQL via `PublicModels()`/`migrations` Go-first).

Out of scope (never this ticket):
- **Frontend wizard page** — the authoring UI route under `apps/admin` is a **separate lane, cut on the user's word** (it is the AC14 block plus a real Save handler; the current TKT-371 stubs stay inert until it lands).
- **Frontend `/tenant-onboard/payment` or the confirm/attach seam** — byte-fenced; never this ticket's lane.
- **Selling tiers to sub-merchants (Express destination KYC/onboarding)** — the pragma that delivers provider dashboards and consumer payments through the tenant Connect platform is **ADR-008a** land; this ticket mints artefacts and wires them under D1/D6; it does not onboard providers (Connect Account APIs are **excluded absolutely** by D6, and the Express/Standard fork is an open STOP-and-surface row, not this lane's to close).
- **Refunds / payouts / disputes / balance reads** — all excluded absolutely (D6); any change to that envelope is a named user ruling + amendment fold; never by an implementer.
- **Minor safeguarding (Bucket B)** — ADR-043/043a/b — out of this lane entirely (per ADR-041f D12; the guardian entitlement-adjacency question is owed at product ruling; mint never arms minor mode).
- **Platform SaaS lane** — `apps/web` frozen; this ticket touches `apps/core`, `apps/admin`, migrations and the NATS infra on the tenant lane; **never** the founder browser lane (`/onboarding/*`).

## Explicit blockers (unruled — placeholder ACs are not owed to close)

- **`M-Carrier`** — `public.market_template` vs closed-addition to `public.plans`. **Owner:** user + database-lead/backend-lead. **Blocks:** items 1–3, and no implementation can boot honestly before it lands.
- **`M-MintRecovery`** — compensate vs retry-with-rollback vs refuse-and-remain-unminted; full artefact disposal rule. **Owner:** backend-lead. **Trigger:** dispatch pre-flight.
- **`M-ProductRows`** — exact amounts (floor values), currencies, cadences, guardian-tier SKU shape; literal spellings of the six new grouping rungs (the grouping is pinned by ADR-041f amendment; the literal spelings are not); `*_none` confirmation. **Owner:** product packet owed. **Blocks:** the floor artefact (D3) and every floor-check at Save.
- **`M-UnwrapClass`** — the `tenant_unwrap_op` audit class (name, AAD shape, purpose tag). **Owner:** security. **Blocks:** item 9 (the mint's first call site).
- **`M-ProviderAccountType`** — ADR-008a D1 `Standard-only literal` vs the 2026-11-15 `19:40:08+08:00` Express-on-tenant-platform sibling ruling. **STOP-and-surface; owed by the user.** Not load-bearing for this ticket's mint machinery (no ConnectAccount API is called on this lane at any point), but it is the binding fork for whether the marketplace booking flow routes provider Express accounts under the tenant-platform Connect platform; **this ticket does not close it.**
- **`M-ModelBAttestation`** — platform-side model-B attestation ordering; not adopted at any acceptance pass; owed by the user. **Does not block this ticket's build**; recorded here to name the exposure.
- **`M-TagCeiling`** — mint callsite tag-set ceiling. **Owner:** security. **Blocks:** item 9's D8 receipt shape.
- **`M-PresenceSemantics`** — `price_present` read-at-dispatch semantics; owed at dispatch. **Blocks:** nothing here; the Free row's mint carve-out is expressible without it.
- **All other in-corpus artifacts ride this ticket only at the user's dispatch ruling (nothing leaks in by silence)** — in particular ADR-042's subject governance is cited by the ticket (its lane pins the NATS subject registry); ADR-043 remains the minor-safeguarding vehicle and is not touched.

## Acceptance criteria

- [ ] **AC1 — carrier ruled at dispatch pre-flight.** The dispatching brief names which carrier landed (`public.market_template` vs closed-addition) and the amendment folds (if any) reference their user ruling. Evidence-gated; no set of bytes is opened until the ruling lands.
- [ ] **AC2 — seed landed.** `PublicModels()` exposes the template's Go model(s); seed rows: `free` + six paid rungs in the grouped taxonomy; value-free grep (no `unit_amount`, `price`, `floor`, `interval` cells anywhere in the carrier); migration in the Go-first chain (Bun → diff SQL → same commit).
- [ ] **AC3 — `price_changes` landed.** Tenant-schema, append-only, RE-Leaks: `REVOKE INSERT ON price_changes FROM PUBLIC`; `REVOKE UPDATE/DELETE` from the tenant role; append-only bar pinned; `PublicModels()` registers it tenant-scoped; ERD refreshed in the same commit.
- [ ] **AC4 — Save never admits Stripe pre-commit.** Spec: every refusal class exits before any outbound Stripe call; order: floor check → persist snapshot+history (single tx) → publish-after-commit → **Stripe only from the consumer**.
- [ ] **AC5 — outbox event shape pinned.** Snapshot identity only; no amounts, no ids, no key material, no person identifiers; namespace `marketplace.<slug>.<event_type>` per ADR-042 D5.
- [ ] **AC6 — mint executes all-or-nothing.** Any artifact failure ⇒ **zero artefacts persist on the tenant's Stripe account**; the residue is disposed per the pre-flight recovery ruling with recorded audit class; dedup by snapshot id; re-save is a no-op acknowledged as such.
- [ ] **AC7 — `free` mints nothing.** Zero Product/Price artefacts for the `free` item; chargeability-only end-to-end; pinned at the consumer, not only at Save.
- [ ] **AC8 — D6 envelope enforced by construction.** No callsite under the lane admits an operation outside the D6 table; CI/smoke grep exercises that the wire admits only the named kinds; any addition is a named user ruling + amendment fold.
- [ ] **AC9 — receipt pinned.** One audit row per unwrap via `tenant_unwrap_op` (class minted for this lane or folded by addition; never re-purposed from the onboarding lane — re-using `tenant_stripe_key_unwrap` is wrong-attribution); AAD binds the full `kid`; `tenant_unwrap_op` never logs material.
- [ ] **AC10 — render honest refusal.** Any refusal is displayed as refusal with honest class; never fabricated success; never silent retry-without-user-action.
- [ ] **AC11 — equality audit.** `git diff` bar: no `apps/web` hunks; **no** ticket-only files outside this ticket's slice; `git log --oneline -- '*.sql'` ⇒ empty; **no** `.env` byte changed; venue = **15432 pgtest only**; all integration proofs greens before commit (Bun ↔ SQL ↔ pgtest mirror).
- [ ] **AC12 — gate.** `npx tsc --noEmit` exit 0 for TS paths · `go vet ./...` exit 0 · `node scripts/gate-doc-integrity.mjs` final exit 0 with `REGRESSION=0` · `gate-adr-review-integrity` exit 0 · commit messages carry `Refs: TKT-316n`; nothing is pushed; no artefact is minted by the build itself; venue = 15432 only.

## Implementation details

Not implemented at cut. The dispatching brief — after the pre-flight loop — names which carrier landed; this ticket's file is the contract. Every decision is pinned either in the ADR or as a named owed ruling (see Blockers). No implementer invents a contract decision.

## Verification

Commands owed at close (run by the implementer and re-run by the closer):

```
bun test / go test (scoped to the lane)     # venue 15432 only — never 5432
git log --oneline -- '*.sql'                # ⇒ empty
node scripts/gate-doc-integrity.mjs         # ⇒ exit 0
node scripts/gate-adr-review-integrity.mjs  # ⇒ exit 0
```

(Plus the integration proofs for items 6–9 exercised on 15432; the venue is the rehearsal stance; `15432` is disposable; never `5432`; DSN `CSPRNG_RLS_TEST_DATABASE_URL` for the RLS bar.)

## Risks / open questions

Owed explicitly at dispatch (the Not-decided and carrier rows above); no risk is hidden at cut. Nothing about the `nats` subject registry is seeded here — ADR-042 governs it.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | Pre-flight loop (two read-only halves) + dispatch ruling (user) | owed at dispatch |
| (pending) | (pending) | Build lane (backend-dev) — venue 15432 proofs | owed at close |
| (pending) | (pending) | QA ladder: backend-lead (row-blocker rehearsal) + database-lead (schema/RLS) + security (custody half) — **all three, in parallel, A-floor** | owed at close — never the implementer |
| (pending) | (pending) | doc-integrity FINAL exit 0 | owed at close |

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-16 | **Cut as TKT-372 on 2026-11-16 and re-cast as TKT-316n on 2026-11-16** (by addition — family placement ruling): the ADR-041f consuming lane joins TKT-316 as a lettered sibling; file renamed by `git mv` keeping git history; every `TKT-372` token inside this file's decision log is retained byte-intact as cut-time record. As TKT-316n, seen as a backend lane of the tenant-admin onboarding family. — the marketplace booking payment leg does not exist at HEAD; this ticket is the first consuming ticket, cut at the user's word ('backend for market Stripe integration must be cut/built for the booking journey payments to work for real')** | The user ruled in-session that the lane must be cut and built; the ADR is accepted at `56e7eb1` and authorises this lane; every ruling that binds the build is either pinned in the ADR or named above as owed by the user; nothing is assumed, nothing is carved out of the ADR by silence. | Cutting as a feature park (rejected — the user asked for a ticket, not a design goal); folding this into TKT-371 (rejected — different lane class, different gates); building without this ticket (rejected — money-adjacent; nothing is dispatched without the ticket); letting the implementer rule the carrier (rejected — M-Carrier is the dispatching brief's user ruling). |
| 2026-11-16 | **Dispatch remains user-ruled; cut is dispatch-neutral; the pre-flight loop runs BEFORE any build starts; ACs are draft-grade only until the carrier ruling lands; the ticket names every owed ruling by owner** | The corpus rule: a draft ticket is never picked up before the pre-flight runs; neither ruling is manufactured by this cut; the premise is the ADR is accepted and APIs owed by it are real, but the carrier and the recovery mechanics were both left to the build dispatch explicitly at ADR-041f's acceptance. | Dispatching at cut (rejected — user-ruled only); folding the dispatch ruling into this ticket's own authority (rejected — the ticket decides nothing by itself); promoting M-Carrier into the ticket (rejected — the ADR pins the idiom, never the carrier). |
| 2026-11-16 | **The market-catalogue persona-grouped token set (the 2026-11-16 D2 amendment) is pinned as the `market_template`/`family` seed contract; literal spellings are product's; the amendment's grouping is referenced verbatim by this ticket** | The user ruled the grouping today (D2 amended by addition at this HEAD's parent `e525db2d`); the seed carries exactly those rungs plus `free`; nothing invents a ladder to fill space. | Including the platform's own SaaS `pro|scale|enterprise-monthly|enterprise-annual` as template rows (rejected — separate catalogue; closed-enum SaaS stays untouched); re-deriving the persona grouping (rejected — ruled today); admitting bare `enterprise` (rejected — ADR-012e bare-`enterprise` failure class). |
| 2026-11-16 | **The D3 floor artefact blocker stays explicit: the Save must REFUSE absent floors rather than floor-pass on non-substantiated rules — fail-closed direction, never permit-by-default** | D3's posture is binding at this cut; values are the product packet's; the ticket never ships an artefact set an implementer invented floor values for. | Building Save with fake floor values (rejected — money path forbidden to invent); building Save without floors (rejected — unpriced catalogue live = unreviewable artefact sale); waiting for floor ruling before cutting (rejected — the user asked for the cut today). |
| 2026-11-16 | **Frontend is split OUT — the authoring wizard is a separate lane cut on the user's word; this ticket ships the backend only** | The user's directive is backend-scoped ('backend for market Stripe integration'); mixing UI into the mint lane forks gate classes and breaks the backend/frontend lanes' independent closure discipline. | Folding the wizard into this ticket (rejected — user's scope word); cutting no ticket at all (rejected — cut had to happen). |
| 2026-11-16 | **M-Carrier RESOLVED by user ruling (2026-11-16, in-session, verbatim: '1. --topology=market write the new table' + '5. public.market_template. 316n'): the carrier is `public.market_template`; the consuming lane is TKT-316n; the seed path accepts `--topology=saas|market` exactly (adopted); SaaS closed enum never widened** | The user measured the options and ruled in four words; the new table route preserves accepted 012a/012d/012e byte-frozen; the D2 amendment's persona-grouped set seeds verbatim; value-free law identical to the SaaS lane (`status='active'`, `price_present=false`, empty retired_at, never amount-class). AC1 (carrier ruled at dispatch pre-flight) is now satisfied by this ruling — the `public.market_template` path is the binding pin. Remaining blockers at dispatch: M-ProductRows (amounts/floors/names-of-literal-spelling), M-MintRecovery, M-UnwrapClass, M-TagCeiling; M-ProviderAccountType STOP-and-surface stands. | Closed-addition to `public.plans` (rejected — user ruled new table); a separate ticket for the seed command (rejected — seed is part of this lane); a fresh amendment-folded re-cut (rejected — by addition only, no recut). |
