<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316z — Market mint consumer wiring: production wrapped-key lookup + RSA-arm unwrap (child of TKT-316)

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security, payments
- **Status:** draft
- **Responsible agent:** backend-dev (dispatch pointer; dispatch is the user's explicit word, given 2026-11-18 in-session: "cut the mint consumer then begin")
- **Agents (lifecycle):** supervisor (cutter, 2026-11-18); backend-dev (implementer, pending dispatch — the `begin` word stands); backend-lead (QA code review, pending); devops-qa (final gate, pending); project-manager (README row + parent map row, landed at cut)
- **Created:** 2026-11-18
- **Created at HEAD:** `969a1364e` (2026-11-18, measuring at cut)
- **Linked sessions:** `docs/sessions/2026-11-18.md`
- **Linked ADRs:** [ADR-041f](../adr/ADR-041f-tenant-authored-market-catalogue.md) — accepted; custody ruling and the OAEP wire (2026-11-18) are byte-authoritative for the unwrap construction; this ticket cites, never re-decides · [ADR-042](../adr/ADR-042-market-catalogue-artifact-carrier.md) — accepted; carrier (Stripe-backed artefacts, policy shape, audit-per-unwrap) · [ADR-026](../adr/ADR-026-recording-key-hierarchy.md) — accepted; the per-purpose KEK hierarchy and the TRK mount family · [ADR-004](../adr/ADR-004-tenant-isolation.md) — accepted; schema-per-tenant isolation (the lookup reads exactly one tenant schema)
- **Depends on:** TKT-316r (the OAEP wire + store; a real restricted-key cell exists at `tenant_ggwp.market_wrapped_api_key` as of 2026-11-18 05:19 UTC — the carrier this lookup reads) · TKT-316w (the `<slug>-market-pub` RSA arm) · TKT-316n (the landed unwrap seam and artefact policy — amended by the fold, not rewritten) · TKT-316p (sole owner of any walkthrough/e2e proof; this ticket carries none)
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md)

## Goal

Bring the market-mint consumer online for real. Today `startMarketMint` boots the relay but passes **no** `wrappedKeyLookup` at the composition site (`cmd/core/mint_consumer.go`, `marketMintWiring{sqldb: sqldb}`), so `startDecision()` fails closed at every boot and no `market.mint:` message is ever processed — the MARKETPLACE stream published three artifacts on 2026-11-17 12:48 and they have never been consumed. After this fold, a Save-produced message unwraps the opaque cell from `tenant_<slug>.market_wrapped_api_key` with the RSA-OAEP construction ruled 2026-11-18 and materialises the authored artefacts through the existing Stripe-backed port — or refuses loudly, never silently. Fail-closed is preserved end to end: no AAD on the RSA arm, no partial seams, no half-wired consumer, no mint without a full custody path.

## Requirements

<!-- REQUIREMENTS RULE (user directive 2026-11-18, binding on new tickets): requirements are first-class binding implementation rules, cited by ACs. -->

- **R1 — The unwrap arm is `<slug>` mount, key `<slug>-market-pub`, Transit `transit/decrypt/<slug>-market-pub`, with NO context/AAD ever.** RSA-OAEP-SHA256 carries no AAD; the 2026-11-18 user ruling pins direct OAEP of the restricted key against the at-rest carrier; the AAD kid `tenant/<tid>/kek/market/v{n}` binds ONLY the AEAD arm (`<slug>-market`) and never this call. Any non-empty context on the RSA arm refuses before dial. Supersedes: none (the OAEP ruling is restated, never re-decided).
- **R2 — Composition happens once, at build.** Mount `tenant/<slug>` and key `<slug>-market-pub` are derived exactly once at the composition site from the bound tenant binding; the hot path contains no string derivation from caller input. Supersedes: none.
- **R3 — `wrappedKeyLookup` returns the latest cell or refuses, fail-closed.** `SELECT ct, wrap_kid FROM tenant_<slug>.market_wrapped_api_key WHERE tid = ?` — the tenant schema is bound at handle construction (`NewSchemaScopedDB`), never by string-building per row; all rows are read, `v{n}` is parsed from the `wrap_kid` grammar `^tenant/<tid>/kek/market/v[1-9][0-9]{0,6}$` and the max version wins; zero rows ⇒ refusal; any row whose `wrap_kid` mismatches the grammar or whose tid segment mismatches the binding's tid ⇒ refusal; `ct` empty ⇒ refusal. No row content beyond `ct` and `wrap_kid` is read; the authority is the row, never a caller string. Supersedes: none.
- **R4 — One audit receipt per unwrap, unchanged shape.** `internal/audit` `tenant_unwrap_op` row per unwrap attempt; mask-only (class, verdict, tid, kid, policy version, scope `tenant_market`); failure of the receipt ⇒ NO Stripe call (verdict `NO-VERDICT`, never mint). Role owns the receipt; nothing else logs kid/ct/plaintext. Supersedes: none.
- **R5 — The artefact port is unchanged in behaviour; only its unwrap source changes.** `CreateProduct`/`CreatePrice` semantics, currency pin (`USD` byte-exact), the rung-key names, `$0` Free artefact, per-call breaker/retry policy, `maxAttempts`, and idempotency discipline all stay byte-frozen; `TenantModels()` stays 29; `PublicModels()` stays 17; no migration; no new models; no new flags; no new endpoints; `CSPRNG_MARKET_MINT_CONSUMER` gate semantics byte-unchanged (only truthy enables; everything else stays fail-closed). Supersedes: none.
- **R6 — The stale HEAD-state comments and atom texts die in this fold.** `mint_consumer.go`'s "Not landed at this HEAD"/"NIL AT THIS HEAD" texts and the matching test doc comments are trued to the landed fact; a grep at close returns zero hits for both strings anywhere in the tree. Supersedes: none.
- **R7 — This ticket promises no walkthrough/e2e proof.** Per the 2026-11-18 user ruling (walkthrough bar is TKT-316p's alone), no AC here demands an operator walk or live-Stripe verification; closure rides hermetic + venue legs and the code review. This ticket cites TKT-316p by filename only. Supersedes: none.
- **R8 — The MARKETPLACE backlog is an operator decision owed BEFORE bring-up, never a hidden default.** Three `market.mint:<snapshot_uuid>` messages published 2026-11-17 12:48 remain unconsumed. The bring-up (process restart / drain / stream reset) is an operator act requiring an explicit user ruling at dispatch (drain-and-consume vs reset-and-fresh). This ticket implements the wiring; it does NOT restart core, does NOT reset or purge the stream, and does not declare bring-up evidence. The ruling is recorded in this ticket's decision log BEFORE the bring-up is dispatched. Supersedes: none.
- **R9 — The RSA unwrap sibling refuses ambiguity structurally.** Construction fails unless the key is exactly `<mount>-market-pub` (the AEAD `<slug>-market` arm is NOT admissible to this sibling) and no context/AAD is accepted at any call site; `UnwrapMarketKey(ctx, kid, wrapped)` semantics preserved for the port (kid still validated as the full `tenant/<tid>/kek/market/v{n}` grammar, bound nowhere on the RSA arm). Supersedes: none.
- **R10 — Venue discipline.** Hermetic fake legs (fake Transit transport, fake tenant-DB seam) run in the suite with no network and no venue; any `:15432` leg rides the scratch-schema drop-at-start discipline and leaves the venue empty; no `:5432` write, no durable mutation, no Stripe call from this ticket's tests (the artefact port is tested against the stub transport only). Supersedes: none.

## Background / context

The 2026-11-16 tenant-admin objective spans: SaaS provisioning → first-admin invite → payment → market catalogue save → **mint**. TKT-316n landed the Stripe-backed artefact port, the outbox relay, and the consumer's settlement logic — with the production `wrappedKeyLookup` deliberately nil and the unwrap seam bound to the AEAD arm, because at 316n's cut the wrap ceremony carrier did not exist. Today all of that has changed: the 2026-11-18 OAEP ruling made the browser the envelope producer (direct RSA-OAEP against `<slug>-market-pub`), 316r landed the store wire, the paste ran successfully on 2026-11-18 05:19 UTC (one row in `tenant_ggwp.market_wrapped_api_key`, `tid` bound, `wrap_kid=tenant/<tid>/kek/market/v1`), 316w minted the RSA sibling arm on `:8200`, and `tenant automigrate` reported the tenant schema already-converged with the table present. What remains for the whole family to light up is exactly two pieces of code, both small: (1) the production lookup, (2) the RSA-arm unwrap sibling, plus (3) the composition-site one-liner. Nothing else stands between the Save and the Stripe tenant account — which is precisely why the mint never fired, and why "no minted artifacts" was reported with rows present.

## Scope

- In scope:
  - `internal/openbao/` — new sibling unwrapper carrying R1/R9 (see Implementation details); `market_unwrap.go` (AEAD seam) byte-frozen.
  - `cmd/core/mint_consumer.go` — composition-site wiring: `wrappedKeyLookup: …` (one call, R2); stale texts trued (R6). `startDecision`/`missingUnwrapAtoms` semantics unchanged (loud fail-closed).
  - The production `wrappedKeyLookup` implementation (R3) using `models.NewSchemaScopedDB` + `tenant_<slug>` bound at construction; never a per-row string-built schema; placed in `cmd/core` (wiring-local) or `internal/mint` — implementer's binding, recorded.
  - Tests: unit legs (RSA-arm sibling: construction refusals, empty-AAD pin, transport payload carries no `context`); lookup legs (max-version selection, zero rows, grammar mismatch, tid mismatch, empty ct); the existing consumer-wiring integration pin trued to the RSA path; the `payments` suite stays green byte-for-byte (no port change).
- Out of scope / non-goals:
  - No changes to the OAEP construction, the browser lane, the store wire, ops, the gateway, `apps/admin`, `apps/web` (frozen).
  - No `transit decrypt` on the ops edge (AC8 of 316r still binds; the ops edge never unwraps).
  - No AAD/context on the RSA arm at any path (R1/R9) — including "future-proofing" no-ops.
  - No drain/reset of the MARKETPLACE stream, no restart of core, no CSPRNG env edits, no bring-up evidence — R8 owns the pre-bring-up ruling (operator acts).
  - No migration; no models; no ERD; no `000057`.
  - No Stripe calls outside the stub transport in this ticket's tests.
  - The AEAD `<slug>-market` arm and its unwrap seam — byte-frozen.
  - Any walkthrough or e2e promise (that is TKT-316p's, by user ruling 2026-11-18).

## Implementation details

- **Seam choice — new sibling, not amendment.** A new constructor `NewMarketTransitRSAUnwrapper(transit *TransitClient, mountSlug, keySlug string) (*MarketTransitRSAUnwrapper, error)` implementing the same interface the port already accepts as `MarketKeyUnwrapper` (`internal/payments/market_port.go` line ~108: `UnwrapMarketKey(ctx, kid, wrapped) ([]byte, error)`). The AEAD sibling `MarketTransitUnwrapper` stays byte-frozen. The RSA sibling refuses at construction unless `keySlug == mountSlug+"-market-pub"` (R9) and refuses any call carrying a non-empty context argument; internally it calls the existing `DecryptWithKey` with an empty context — the transport already omits `context` when empty. The `kid` argument is validated against the shared `marketUnwrapKidPattern` (never trimmed/re-encoded/rerouted) but is NEVER forwarded to Transit on this arm (R1): it exists for the audit receipt only, bound by the port.
- **Lookup placement.** The wiring builds the lookup once per tenant at first message (the port materialises at message receipt, per the landed design): the lookup takes the bound `mint.TenantBinding` (slug + tid — existing shape; do not widen), opens one short-lived handle via `models.NewSchemaScopedDB(dsn, "tenant_<slug>")` sound for the read, executes the single statement, closes the handle, returns `(ct []byte, version uint32, err error)`. `version` is parsed by matching `wrap_kid` against `^tenant/<tid>/kek/market/v([1-9][0-9]{0,6})$` with tid byte-equal to the binding's; max version wins; zero rows ⇒ `ErrMarketUnwrapRefused`-class refusal (never a no-op); `ct` bytes flow to the port in memory only (never logged, never traced, never returned to a caller). The DSN is read from the same process environment the store wire already uses; no second secret, no new env var.
- **Composition-site truth.** One line: `wrappedKeyLookup: <constructor>(dsn)` — the wiring struct takes it as a parameter/field; tests inject the scripted lookup exactly as the existing `marketMintWiring` test seam does. Production default remains fail-closed when the DSN is empty/refused (loud ERROR, no consumer; relay only).
- **Failure classes end to end:** lookup failure ⇒ NO-VERDICT (bounded redelivery) or verdict-refused (grammar/tid mismatch ⇒ deterministic ack) — never an artefact. Unwrap-refused (Transit 400/401/403/404) ⇒ verdict-refused, `tenant_unwrap_op` receipt `unwrap-refused`, zero Stripe calls. Receipt failure ⇒ NO-VERDICT. Transient ⇒ budget-bounded redelivery.
- **Zeroization.** The port already wipes `plaintext` per call (`wipePlaintext`); this fold changes no byte there.
- **No new logging class.** All lifecycle lines stay slog-class with closed vocabularies.

## Plan

1. Cut and land this ticket; pre-flight both halves; flip `draft → open` at the accepting HEAD (flip rides the standing 2026-11-14 directive; the `begin` word is the user's, given 2026-11-18 in-session).
2. Implement R1–R3 + R9 (sibling + lookup + composition one-liner + stale-text true-up) behind the existing seams.
3. Tests: sibling construction matrix; context-absence pin on the transport payload; lookup selection/refusals; the consumer wiring pin trued; venue rehearsal only if a `:15432` leg is used; `go test -count=1` for touched packages with classification.
4. QA gate: static analysis + tests + doc-integrity; team-lead code review at the `A` floor; close with AC ticks.
5. Bring-up is an operator act and owed the R8 ruling: drain-vs-reset is the user's word, recorded here BEFORE any restart; the run-book / TKT-316p phases proceed separately — never this ticket's closure evidence.

## Verification

```
cd apps/core && go build ./...                                                  -> exit 0
go vet ./cmd/core/ ./internal/openbao/ ./internal/mint/ ./internal/payments/    -> exit 0
go test ./cmd/core/ ./internal/openbao/ ./internal/mint/ ./internal/payments/ -count=1   -> exit 0
go test ./cmd/core/ -run 'MarketMint|MintConsumer' -count=1 -v                  -> wiring pins PASS
node scripts/gate-doc-integrity.mjs                                             -> REGRESSION=0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Acceptance criteria

- [ ] **AC1 — No AAD on the unwrap wire (R1, R9).** Transport-captured payload assertions pin the RSA-arm decrypt request carrying NO `context` member at all: `go test ./internal/openbao/ -run 'RSAUnwrapper' -count=1` green; the fake Transport records `context == ""` (absent) on every RSA-arm call; wrong mount or wrong key refuses at construction with the pinned error; a call with a non-empty context refuses before any dial.
- [ ] **AC2 — Lookup returns the latest honest cell or refuses (R3).** Named legs: `TestLookupSelectsMaxVersionAcrossRePastes` (v1 + v2 cells, v2 wins), `TestLookupRefusesZeroRows`, `TestLookupRefusesGrammarMismatch`, `TestLookupRefusesCrossTenantTID`, `TestLookupRefusesEmptyCT` — all green; verdict vocabulary unchanged; zero plaintext/kid/ct bytes appear in any captured log.
- [ ] **AC3 — The stale HEAD pins are gone (R6).** `grep -rn 'Not landed at this HEAD\|NIL AT THIS HEAD' apps/core` exits 1 (zero hits) at close; the `mint_consumer.go` doc comment and the wiring-test doc comment carry the landed fact truthfully.
- [ ] **AC4 — Composition is one seam, once (R2, R5).** In `cmd/core/mint_consumer.go` the production wiring builds the lookup against the process DSN at construction; `missingUnwrapAtoms()` returns empty when `OPENBAO_ADDR`/`OPENBAO_TOKEN` and the DSN are set and construction succeeds — and names every missing atom otherwise; the existing nil-lookup refusal pin must stay green under monkey-patching.
- [ ] **AC5 — Audit receipt contract unchanged (R4).** The port's existing receipt tests stay green byte-for-byte; receipt failure ⇒ zero Stripe calls (re-verified at HEAD); `tenant_unwrap_op` vocabulary untouched.
- [ ] **AC6 — No e2e proof is consumed by this ticket (R7).** Closure evidence is hermetic + venue only; nothing here waits on any operator walk; this ticket cites TKT-316p; `gate-doc-integrity` REGRESSION=0.
- [ ] **AC7 — Backlog ruling recorded before any bring-up (R8).** This ticket's decision log carries the user's explicit drain-vs-reset ruling (or its explicit "not yet ruled; bring-up deferred") BEFORE the bring-up is dispatched; the bring-up itself is never closure evidence here; no restart claim appears in the close without the operator's word in this log.
- [ ] **AC8 — Finals (R5, R3, R10).** `go build ./...` exit 0 · `go vet` exit 0 · touched packages' suites exit 0 · `PublicModels()` 17 · `TenantModels()` 29 · migration count unchanged vs base · `gate-doc-integrity` exit 0 · `Refs: TKT-316z` footer on every commit · US-English on every added byte.

## Risks / open questions

- The three unconsumed 2026-11-17 snapshots remain pub_at-marked but undrained: at first compliant boot with the gate truthy, the consumer will process them (unknown-slug subjects ack-skip; any binding that resolves will mint). The drain-vs-reset ruling (R8) is the user's; this ticket must not improvise it.
- The lookup read is PK-prefix bounded (`(tid, wrap_kid)`; one row per tenant at first paste) — a full scan of next-to-nothing; acceptable at this cardinality; any prod-size venue concern is a non-goal here, flagged.
- A re-paste between Save and mint means the port unwraps the newest cell, not necessarily the cell the snapshot author saw — that IS the designed overwrite semantics (re-paste wins by PK); recorded, never "fixed" by caching.
- If the OAEP construction is itself revisited by the user, this ticket's R1/R9 are the re-opened surface; nothing else propagates from them.
- Consuming the backlog drains stale snapshots into real artefacts on the connected org's Stripe TEST account — harmless at this venue, owed the R8 ruling, never a side effect.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-18 | **Cut as child of TKT-316 as `TKT-316z`; letter `y` skipped** | The 2026-11-18 walk proved the store path end-to-end and found the mint fail-closed by construction; the user ruled in-session "cut the mint consumer then begin". `y` is permanently entangled in history (`ad9716a5b` cut `TKT-316y`, renamed to `TKT-316x` at `cde65da81`, commits carry both footers) — reusing it would make `git log --grep=TKT-316y` match the mint lane forever. `z` is the next unambiguous letter (w, x consumed; y retired by ambiguity). | `TKT-316y` reuse (rejected — history collisions; grep ambiguity forever); `TKT-317` (rejected — the tenant-admin family owns `316*`; a new numeric ID orphans the child from its parent and feigns symmetry with unrelated 317); cutting nothing / folding into 316r (rejected by the user's own word this session) |
| 2026-11-18 | **New sibling `NewMarketTransitRSAUnwrapper`; the AEAD seam is byte-frozen** | The OAEP ruling (2026-11-18) pins RSA-OAEP direct ciphertext; the 316n unwrap seam is bound to `<slug>-market` with mandatory AAD and `key == mount+"-market"` — structurally incapable of opening an OAEP cell. A sibling changes nothing landed and adds the one construction the corpus now needs; rewriting `MarketTransitUnwrapper` would touch 316n's accepted carrier posture. | Amending `MarketTransitUnwrapper` (rejected — accepted bytes; the AEAD construction keeps a lawful future); an `{rsa: bool}` parameter (rejected — one constructor, one behavior, refusals stay total); AAD-carrying call to `DecryptWithKey(mount, "<slug>-market-pub", ct, kid)` (rejected — OAEP carries no AAD; Transit refuses or silently ignores context on non-derived RSA keys, and the byte-exact pin would be fiction) |
| 2026-11-18 | **Lookup reads the newest `(tid, wrap_kid)` cell; no caching, no snapshot pinning** | The store's re-paste semantics are byte-overwrite under `(tid, wrap_kid)`; a cached ct would let the consumer mint against a superseded cell — the exact opposite of the wire's guarantee. One PK-prefix scan at first paste; caching forfeits honesty for nothing. | Snapshot-pinned cell read (rejected — minting against a stale cell contradicts re-paste-wins); any in-memory cache (rejected — staleness window, zero payoff at this cardinality) |
| 2026-11-18 | **Backlog (`market.mint:*` × 3, 2026-11-17 12:48Z) is the operator's drain-vs-reset ruling, never this ticket's default** | Drain-and-consume mints artefacts from stale 2026-11-17 snapshots at first boot; reset-and-fresh guarantees only post-ruling saves mint. Both are live operator acts on the ops-owned MARKETPLACE stream; silently picking either rewrites venue state the user did not authorize. The ticket lands the wiring; the bring-up word is the user's, recorded here before dispatch. | Drain silently as part of bring-up (rejected — unruled venue mutation); reset silently (rejected — destroys the 2026-11-17 evidence the venue owes its own record) |
| 2026-11-18 | **Closure carries hermetic + venue evidence only; the walkthrough bar belongs to TKT-316p** | User ruling 2026-11-18: child tickets carry no walkthrough-proof ACs; the e2e proof is one lane's deliverable. ACs demand unit/integration/venue legs and the code review; nothing here wants a live Stripe walk and nothing here waits for one. | Pinning a live-mint evidence AC (rejected — the double-booking the user struck this session); folding into 316p's scope (rejected — 316p dispatch is unauthorized and the mint seam cannot wait for the harness) |
