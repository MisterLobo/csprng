<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316w — Market-pub RSA sibling for the OAEP wire (child of TKT-316)

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, security, database
- **Status:** in-progress
- **Responsible agent:** backend-dev (dispatch pointer; dispatch is the user's explicit word)
- **Agents (lifecycle):** supervisor (cutter, 2026-11-18); backend-dev (implementer, pending dispatch); backend-lead (QA code review, pending); devops-qa (final gate, pending); project-manager (README row + parent map row, owed at dispatch)
- **Created:** 2026-11-18
- **Linked sessions:** `docs/sessions/2026-11-18.md`
- **Linked ADRs:** [ADR-026](../adr/ADR-026-recording-key-hierarchy.md) — accepted; pins the per-purpose KEK hierarchy under the TRK at mount `<slug>` (per-purpose keys as `<slug>-<purpose>`) — consumed here by appending one purpose arm; untouched in structure · [ADR-041c](../adr/ADR-041c-tenant-mor-onboarding-artifacts.md) — accepted; custody discipline for Transit surfaces; its D5.3 posture (unwrap at the call site, never cached) is preserved — the new arm is wrap-only and never unwraps · [ADR-041f](../adr/ADR-041f-tenant-authored-market-catalogue.md) — accepted; custody precedent for the tenant-scoped L2 wrapping posture this sibling rides
- **Depends on:** TKT-316s (done; landed `7d597a6a1` and closed `36db6fa82`; its `<slug>-market` AEAD KEK and the backfill verb stand — this ticket ADDS a sibling, never rewrites 316s's arms) · TKT-316r (open; its D-gate is unaffected by this ticket; `ExportMarketPubkey` retargets under this ticket, not 316r's)
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md)

## Goal

Make the wrap flow of TKT-316r executable at the venue, without surrendering the tenant-custody shape: the OAEP wrap path needs an **asymmetric, public-exportable Transit key** in the tenant's own mount — `<slug>-market-pub` (RSA-2048, non-derived, never used for unwrap) — created by the existing `EnsurePerPurposeKeys` ergonomic and ensured by the existing `transit-backfill` verb. The mint-unwrap path stays on the derived-AEAD `<slug>-market` (full-kid `context` AAD binding, ADR-041c D5.3 unchanged, byte-frozen). `ExportMarketPubkey` reads `<slug>-market-pub` (or its natural derived path) instead of `<slug>-market`; the `StoreMarketWrap` wire and its `{ct, wrap_kid}` body are untouched.

## Requirements

<!-- REQUIREMENTS RULE (user directive 2026-11-18, binding on new tickets): rules of craft for this ticket; every AC cites the Requirements it verifies; every Requirement is verified by at least one AC; a requirement with no judgement means the ticket is not dispatched. -->

- **R1 — One creation shape, two call sites.** Purpose-key creation rides ONE named Purpose→spec map (or one shared helper called by `kek.go` and the legacy `provisioner.go:622-629` loop); never a second bespoke spec authorization body. `market-pub` ⇒ `{"type":"rsa-2048","derived":false}`; the five siblings keep `{"type":"aes256-gcm96","derived":true}` byte-identically. Supersedes: none.
- **R2 — Tenant-scoped mount only.** `<slug>-market-pub` is created by the tenant's own mount under `<slug>/keys/<slug>-market-pub` — the S2 topology never reaches the platform `transit` mount and never reaches another tenant's mount. Supersedes: none.
- **R3 — The AEAD arm is never modified.** `<slug>-market` stays at its HEAD bytes everywhere (spec, ciphertext-AAD label `tenant/<tid>/kek/market/v{n}`, mint invariant, Audit trace) — the RSA arm is strictly additive. Supersedes: none.
- **R4 — Ledger invariants untouched.** One row per `(tenant_id, scope)` with `scope='tenant_market'` forever; closed `status` set `{provisioned,backfilled,refused}`; `INSERT … ON CONFLICT (tenant_id) DO UPDATE SET status, checked_at, detail_jsonb` with compare-and-skip WHERE; `mount_slug` never in SET; no second scope and no new CHECK arm. Supersedes: none.
- **R5 — Fail-closed outside healthy Transit.** No key is created when the creation call errors; no key is created when the pub endpoint cannot build its client; every error path answers the closed `refused` class token and never leaks raw Transit/SDK/DB text to the wire. Supersedes: none.
- **R6 — AAD and wire contracts hold.** `StoreMarketWrap` posts byte-identically `{ct, wrap_kid}` at HEAD; the AAD label `tenant/<tid>/kek/market/v{n}` remains bound to unwrap calls; the `marketWrapPubkey` target is only path-extended, never re-shaped in contract. Supersedes: none.
- **R7 — Zero migration in this fold.** `000056` stays byte-identical; no new tables; no column changes anywhere; no public/tenant models count change at HEAD (`PublicModels()` 17, `TenantModels()` 29). Supersedes: none.

## Background / context

The 2026-11-18 walk of the paste step at the venue returns 503: `catalog_admin_grpc.go`'s `ExportMarketPubkey` reads `<slug>/keys/<slug>-market` and expects per-version entries carrying `{"public_key": "..."}` (the asymmetric metadata shape). At HEAD the `transit-backfill` sweep mints `<slug>-market` via the standard `EnsurePerPurposeKeys` creation spec, which at `kek.go` creates every purpose key as `type=aes256-gcm96, derived=true` — correct for the at-rest purposes, structurally incapable of producing `public_key` values. Probe evidence (2026-11-18, HEAD `7d597a6a1` → later `f9f0e08e`): `GET /v1/ggwp/keys/ggwp-market` → `"type":"aes256-gcm96","derived":true`, `"keys":{"1":"1794968926"}`; `GET /v1/transit/keys/core-jwt` → `type: rsa-2048`, `derived: false`, `keys: {"1": {"public_key": "-----BEGIN PUBLIC KEY-----\n..."}}`. The handler (`marketWrapKeysReadFromEnv`) parses only `entry["public_key"]`, therefore discards every AEAD entry, returns `errMarketKekAbsent`, and the wire collapses to `codes.NotFound` → Ops maps to generic `503 upstream_unavailable`. Hermetic tests at HEAD wired the in-memory injected Transit fake with a synthetic `public_key` map (never an AEAD-shaped Transit response); nothing in the suite could produce `errMarketKekAbsent` honestly.

User ruling 2026-11-18 (this session): **option (a) — a tenant-scoped asymmetric sibling inside the tenant mount, riding the existing S2 per-purpose idiom (mount `<slug>`, key `<slug>-market-pub`).** Rejected by that ruling: (b) RSA-sole (`<slug>-market` re-typed RSA — invalidates every ciphertext wrapped under it, breaks ADR-041c D5.3 context binding, and crossed the "no custody rewrites" boundary); (c) server-side wrap (contradicts the 2026-11-16 OAEP-SHA256 re-ruling); platform-mount RSA reuse (contradicts the tenant-scoped L2 custody pin).

## Reproduction

**Steps to reproduce**

1. At HEAD `f9f0e08e` (etc.), at the venue `:15432` never exercised end-to-end RSA-OAEP against real Transit; the browser walk at `/tenant-onboard/integrations/stripe` with a paste attempts `GET /v1/tenants/ggwp/stripe/market-wrap-pubkey`.
2. Ops collapses the upstream `NotFound (market_kek_absent)` to `503` (`upstream_unavailable`); Network shows `GET market-wrap-pubkey → 503`.
3. The `<slug>-market` Transit key at the venue is AES256-GCM96 derived.

**Expected:** `200 {"public_key_der": "…"|"kid": "…"}` — the browser derives RSA-OAEP-SHA256 public key material and the paste → auto-wrap → Save flow proceeds with `{ct, wrap_kid}` on the `/v1/tenants/{slug}/stripe/market-wrap` POST.

**Actual:** `503 Service Unavailable` — the pubkey call never yields parseable RSA material; the walk is dead before the first paste.

**Reproduces on:** HEAD `f9f0e08e` (any HEAD with `kek.go` uniformly creating `aes256-gcm96`), tenant `ggwp` at the dev venue `:15432`/local dev OpenBao `:8200`, `https://localhost:8200/v1/ggwp/keys/ggwp-market` returns the AES metadata shape.

**The fix** — this ticket implements it; citations at close.

## Scope

- In scope:
  - `kid.go` — add `PurposeMarketPub Purpose = "market-pub"` at position 6 in the `Purpose` closed enum (after `PurposeMarket`), extend `AllPurposes` to exactly 6, extend `PerPurposeKeyName` compatibly (it is generic for `<purpose>` and produces `<slug>-market-pub` unchanged); `ValidatePurpose` accepts `market-pub` as before (via enum match).
  - `kek.go` — extend the per-purpose creation spec: `market-pub` keys are created with `type=rsa-2048`, `derived=false` (Transit refuses a context parameter on non-derived keys; AEAD derivation is not applicable to RSA). The other five purposes keep `aes256-gcm96, derived=true` byte-identically. Spec pinned by explicit named `Purpose → spec` map (never by fall-through shape) so review cannot drift which purpose gets which `type`.
  - `marketWrapMarketKEKPath(slug string) string` in `catalog_admin_grpc.go` — retarget to `<slug>/keys/<slug>-market-pub`; the 316r wrap kid format (`tenant/<tid>/kek/market/v{n}` AAD label) is unchanged (AAD is NOT keyed by Transit path).
  - `EnsureMarketKEK` / `market_transit_backfill_test.go` — extend the sweep to ensure both arms in one pass: `<slug>-market` (AEAD) AND `<slug>-market-pub` (RSA). Verdict semantics per arm pair: both present ⇒ `provisioned`, either absent ⇒ `backfilled` (a single sweep pass creates the missing arms; no split verdict rows), Transit error ⇒ `refused`. `KeyPresent` reuse only; no new probe plumbing.
  - `cmd/admin transit-backfill` — no new flags, no new sub-commands. `--slug`, `--dry-run`, bare sweep unchanged.
  - `internal/provision/provisioner.go` (legacy path, `openBaoClient == nil`): the `:622-629` per-purpose loop hardcodes `{"type":"aes256-gcm96","derived":true}` for every arm — it must branch by purpose family exactly as `kek.go` does (RSA arm: `type=rsa-2048`, no derived), i.e. the same named Purpose→spec map (or a shared helper) rides both creation paths, so the two lanes never drift; `provisioner_test.go:626-631` bodies enumeration trued per family (not a blanket `aes256-gcm96`).
  - Tests: `kek_test.go`, `provisioner_test.go` count pins trued from 5 to 6 purposes (all enumerated literals — `:322` `:323-324` comment + guards, `:382-389` want slices, `:416-418`, `:419`, `:422-426`, `:470-471`, `:624` bodies-loop trued to 6 with per-family key bodies, `:667-668`, `:919-923`, `:924`, `:927-931`) — these pins live in `provisioner_test.go` (1111 lines), not `kek_test.go` (451 lines) — and any Go test asserting exactly-five purposes (e.g. in `internal/provision/`, `internal/openbao/`, `internal/models/`); venue rehearsal covers dual-arm creation (fresh-create RSA present after sweep; second identical sweep is a no-op for both arms); the Transit side is exercised either at `:8200` (the dev OpenBao the venue stand is pinned to) or through the house fake idiom; `:15432` is Postgres-only and is NOT a Transit venue — it rehearses the ledger migration and the dual-arm ledger transition, never the pubkey read.
  - Decision log rows at dispatch: RSA-2048 (idiom pinned against `transit/keys/core-jwt` `type=rsa-2048`; rsa-4096 rejected as unnecessary custody elevation for an OAEP wrapping pubkey at this blast radius), `market-pub` token snake-case idiom consistent with sibling purpose tokens, no `derived` on the RSA arm (Transit semantics), AAD unaffected, ledger rows remain `tenant_market` scope with same closed status CHECK — no CHECK change.
  - ERD: one additive comment or no change (no new table — the ledger already exists from 316s; no column changes; no new public/Tenant tables).
  - Any nil-return path reshaped in this ticket is accompanied by a test.
- Out of scope / non-goals:
  - No change to `StoreMarketWrap`'s wire shape, error envelope, or `Idempotency-Key` posture.
  - No change to AAD binding, kid grammar, tenant schema, `public.market_transit_verdicts` columns, CHECK constraints, or RLS precedent.
  - No mint-lane work (TKT-316n); no unwrap call-site changes; no `UnwrapMarketKey` path.
  - No platform-mount keys (per the (a) ruling); no re-use of any platform asymmetric key (`core-jwt` et al.).
  - No ADR amendment; no rewrite of ADR-041f or 041c; no minting of `tenant_unwrap_op` class.
  - No change to `go run ./cmd/admin transit-backfill` flags; no second verb.
  - No changes to `apps/admin` — its RSA-OAEP subtle path remains as-landed at `a80446a6`; if a subtle-side change ever becomes necessary at close, that's a follow-up, never this ticket.
  - Nothing about the existing AEAD `<slug>-market`: no deletion, no re-typing, no tombstoning; no purge of the venue rows produced by the first backfill pass.
  - No fix to any pre-existing red at HEAD (`TestSendInviteCmdWiring` et al.) — foreign lanes' burden.

## Implementation details

- **Enum arm:** `PurposeMarketPub Purpose = "market-pub"`; appended at position 6 (after `PurposeMarket`); `AllPurposes` becomes `[identity, storage, audit, booking, market, market-pub]`; `PerPurposeKeyName(slug, PurposeMarketPub)` yields `<slug>-market-pub`; `ValidatePurpose` accepts via the enum match.
- **Creation spec:** `kek.go`'s per-purpose creation body branches on purpose family: `market-pub` ⇒ `{"type": "rsa-2048", "derived": false}`; siblings keep `{"type": "aes256-gcm96", "derived": true}`. The branch is a named map from `Purpose` → spec; no `if`-daisy-chain, no inferred type from naming.
- **Sweep ordering:** the sweep ensures arms in `AllPurposes` declaration order; `market` then `market-pub`; one `EnsurePerPurposeKeys(slug)` call covers both; the `KeyPresent` probes happen only against the two market arms for the verdict: market-present AND pub-present ⇒ `provisioned`; either missing at call entry ⇒ `backfilled` (and after the ensure returns, both hold); any Transit error ⇒ `refused`.
- **Verdict rows:** unchanged schema — `status ∈ {provisioned, backfilled, refused}` one row per `(tenant_id, scope)`; the 1:1 ledger never gains a `slot` dimension; the transition `backfilled → provisioned` on re-sweep flips the slot atomically.
- **Wire retarget:** `ExportMarketPubkey` reads `<slug>/keys/<slug>-market-pub`; the `tenant_<tid>`-bound AAD on the mint remains.
- **Idempotence:** a tenant already having both arms is a pure read (zero Transit writes); a tenant having only AEAD (the ggwp case, at ruling) creates exactly the pub arm on the next sweep and zero rewrites on the AEAD arm (create-on-existing is a no-op because `EnsurePerPurposeKeys` (`kek.go:37`) blind-writes each arm and tolerates Transit's `keyExistsError` on the already-exists response (`kek.go:240`); `KeyPresent` (`key_present.go:41`) is the backfill verb's verdict probe, reused for the two market arms. Actual idempotence rides the Transit key-exists path, not a `KeyPresent` pre-check — confirm at build and note it in the close Audit.

## Plan

1. Enum + creation spec + sweep growth (with Go tests and count re-pins at the same step).
2. `ExportMarketPubkey` retarget + the test fixture commit (`market_wrap_test.go` synthetic pub key moves to a re-put against the new path).
3. Venue rehearsal: PG ledger rehearsal on `:15432` (scratch table created/upserted/dropped exactly as 316s landed it) PLUS `Transit`-armed run of `transit-backfill --slug=<scratch>` — assert `backfilled` first, then `provisioned` on re-run, at either `:8200` (the dev OpenBao) or the house fake idiom (as the pre-flight named); drop the scratch everywhere; venue left empty.
4. QA gate (owner: testing + QA agents + team lead): scoped suite with coverage; `go vet ./...`; SA1019 on touched packages; **team lead performs the code review** — seven criteria, `A` floor; `## Audit` record.
5. Lead close-out (owner: team lead): 100% ACs ticked, SHAs in `## Audit`, Status flips in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-18 | **Sibling RSA arm family: `PurposeMarketPub` = `market-pub` under the tenant mount (S2 idiom)** | The browser OAEP path needs an asymmetric Transit key exported to the caller. Re-using any platform-mount key breaks the tenant-custody premise (per ruling). Creating the RSA sibling in the same mount keeps one custody boundary; wrapper/unwrapper split only by arm, not by mount. | (b) re-type the AES `ggwp-market` to RSA (rejected — invalidates any persisted wrapped cells, deletes the AEAD context-AAD mint path's basis; ADR-041f D8 posture stays intact only on the AEAD sibling); (c) server-side wrap, no OAEP (rejected by the user's 2026-11-16 re-ruling, and by custody-in-browser premise); platform-mount key reuse (rejected — corporate-common key flawing per-tenant blast radius). |
| 2026-11-18 | **`rsa-2048`, non-derived** | Matches the platform RSA idiom (`transit/keys/core-jwt`, type rsa-2048, derived false). Non-derived removes the impossible Transit context parameter on RSA keys and keeps OAEP + SHA-256 as the binding; the AAD space remains `tenant/<tid>/kek/market/v{n}` untouched on the AEAD arm. | rsa-2048+derived (rejected — Transit refuses context on derived alignment for RSA; mismatch between AEAD derived `context` handling and RSA path would split AAD lanes for no security gain); rsa-4096 (rejected — unnecessary custody elevation for a wrap-only OAEP AE at this blast radius). |
| 2026-11-18 | **Single ledger unchanged; one verdict row covers the pub sibling arm** | The `tenant_market` scope IS the market-pub pair — narrowing/adding scopes splits the sweep semantics and breaks TKT-316s's AC7 duplicate-insert venue assertion (row count stays one per tenant at every state transition). | Second scope `tenant_market_pub` (rejected — premature normalization for a key that ships in the same sweep; review-time ADR review for a future scope split remains possible via addition) |
| 2026-11-18 | **316r carries no new work; the `ExportMarketPubkey` retarget rides here** | The wire's contract (`{public_key_der}`, subtle OAEP import) is unchanged — the path target merely supplies a compatible key. Touching 316r's file budget crosses a QA-stage boundary; 316r's D-gate stands as ruled. | Retake into 316r (rejected — widens the open D-gate ticket, forces its re-review at the retarget HEAD; this ticket is already the surgical fold) |
| 2026-11-18 | **Legacy provisioner loop rides the same Purpose→spec map (not a second bespoke signature)** | `internal/provision/provisioner.go:622-629` creates every purpose key with the same `{"type":"aes256-gcm96","derived":true}` body and would mint `<slug>-market-pub` as AEAD — byte-invalidating the wrap path exactly as the original defect did (scenario-symmetric, reviewer-measured). Holding both creation paths on ONE named Purpose→spec map (or one shared helper called by `kek.go` and the legacy loop) is the only way the two lanes cannot drift apart silently. The named-map rule was already the pinned idiom for the RSA arm; this fold extends it to the legacy path. | Legacy path explicitly excluded with a tasking note for a future sweep (rejected — the two lanes ship in one binary and drift is exactly the defect class this ticket exists to cure; review would flag an unnamed production callsite); hand- maintaining a second bespoke body (rejected — duplication is the defect) |
| 2026-11-18 | **Foreign bytes at `apps/core/internal/server/catalog_admin_grpc.go` at HEAD stay unabsorbed** | HEAD carries the cutter-class uncommitted foreign-lane bytes visible in `git status` (`catalog_admin_grpc.go`: the `fmt.Println` debug lines landed at this file before this ticket was cut — they are not this ticket's bytes, and are never staged by it; the retarget commit re-reads them per the wire contract and names them in its own body) | Folding the debug prints into the retarget commit (rejected — never another lane's scope; absorbed prints would masquerade as this lane's masking discipline); reverting them (rejected — foreign bytes are never reverted) |
| 2026-11-18 | **ggwp-`market` stays; no migration of the AES key** | The fixture is green at the ruling instant: rows `backfilled`; no ciphertext ever persisted; deleting the AES arm refutes 316s's recorded evidence and loses the mint unwrap path. | Delete-and-replace (rejected — loses the recorded ledger truth, breaks 316s audit evidence, strands mint). |
| 2026-11-18 | **Draft → open auto-promotion at HEAD `0765b87ef` — both pre-flight halves ACCEPT at this HEAD (lifecycle PASS, technical PASS; all four gates REGRESSION=0). The flip rides the standing 2026-11-14 directive; the user's RSA-sibling ruling (2026-11-18, (a)) stands recorded** | Both halves ACCEPT at one HEAD ⇒ flip in the same commit as the flip record; README index row trued with it (`draft` → `open`) and the parent family map row Q status cell trued in the same commit. The flip carries NO build authorisation and NO dispatch: dispatch is the user's explicit word at the flip HEAD; ACs stay unticked (all eight); ADR acceptance untouched (ADR-041f, ADR-041c, ADR-026 all accepted — the user's acts, not this fold); the RSA sibling at `<slug>-market-pub` at the tenant mount re-pins TKT-316r's `ExportMarketPubkey` read target here, never in 316r; 316s `done` untouched (its AEAD `<slug>-market` KEK stays in place; its close evidence unchanged). | Dispatching the build on this flip alone (rejected — flip never authorises build; implementation remains the user's explicit ruling); truing anything en passant (rejected — only Status and the README/parent rows ride promotion); re-folding anything en passant (rejected — the pre-flight reservation); authorising the implementation lane by implication (rejected — the flip is bookkeeping, not dispatch). |
| 2026-11-18 | **Flip correction: the flip commit `97bd45159` trued the first cell-matched `open | (child-owned; see child Audit) |` — row F (TKT-316f) — not row Q (TKT-316w); row F reverted to `draft` at `1916a26d3` and row Q was trued correctly there; parent map row Q trued `open`→`in-progress` with the dispatch ruling this same sitting** | The flip commit's `replace(old,new,1)` was scoped loosely; family-map inherent coexistence of identical tails made the wrong cell a silent co-match. Row F had no ruling bound to it — undemanding truing of one lane into another lane's lifecycle is exactly what the flip conditions forbid. The correction is by addition (the flip commit stands in tree, re-corrected in scope at `1916a26d3`). | Re-cutting the flip commit (rejected — rewriting the record by revert is forbidden; the correction sits in its own commit instead with same `Refs`); truing nothing (rejected — the wrong state left TKT-316f falsely `open` in the family index); re-reading the flip re-read at fold (rejected — already landed at `1916a26d3`; the landed bytes are now true) |
| 2026-11-18 | **The dry-run probe (`ProbeMarketKEK`) stays on the AEAD arm only; the RSA arm is ensured and verdict-judged by the live sweep only** | The dispatch pinned `TestProbeMarketKEKFakeClient` to the AEAD-arm semantics (byte-exact `<slug>-market`, exactly one probe question, zero writes); widening the dry-run probe would have forced re-trueing that pin beyond the dispatch's item 7. A dry-run on an AEAD-only tenant reports `expected=provisioned` while the live pass backfills RSA — recorded as a known dry-run caveat in `internal/backfill/market_transit.go` and flagged for a follow-up that widens the dry-run probe and trues the two pins in the same change. | Widening `ProbeMarketKEK` to both arms and re-pinning the verb's tests (rejected — exceeds the dispatch's instruction; the pinned dry-run contract stays AEAD-arm until the follow-up rules on it); printing a two-arm dry-run verdict from the live path only (rejected — would strand `--dry-run` semantics undefined for the transition state) |
| 2026-11-18 | **`WrapDEKForPurpose` and `UnwrapDEKForPurpose` refuse `PurposeMarketPub` before any Transit write** | The RSA arm never sees a `context` parameter — Transit refuses `context` on non-derived keys, and the arm is wrap-only public material. A client-side fail-closed refusal guarantees the "no AAD at any call site" rule structurally instead of by server-side error luck; each nil-return path gains a test (`TestWrapAndUnwrapRefuseTheMarketPubArm`). | Leaving the call sites generic and relying on Transit's server-side refusal (rejected — fails open at the wire contract; the refusal would be an opaque server error, not a pinned client contract); a brand-new typed seam for the RSA arm (rejected — premature; the OAEP path never calls these helpers) |
| 2026-11-18 | **`DestroyPerPurposeKeys` and `RotatePerPurposeKeys` remain `AllPurposes`-driven (the RSA arm rides rotate/destroy with its siblings)** | Offboard must destroy the tenant's custody together — no sibling is spared from the destruction ceremony; rotation of the RSA arm mints a new Transit version without touching wrapped ciphertexts (OAEP wraps against the public half re-read per call). No per-family branch is added there; the fold stays minimal (R1, B Pragmatic). | Excluding `market-pub` from rotate/destroy (rejected — strands an RSA key the offboard ceremony is chartered to destroy); a bespoke RSA lifecycle lane (rejected — duplication is the defect class this ticket exists to cure) |
| 2026-11-18 | **`cmd/admin/transit_backfill_test.go` is untouched; the verb's help prose is trued to both arms with the pinned help-surface strings byte-identical** | The help-surface pin (`Three forms, nothing else:`, the `--dry-run` / `--slug=acme` lines, the bare-form suffix, `{dry-run, slug}` flag set) stays exactly as pinned, and the shared fake serves both arms from one presence bit, so every existing assertion — dry-run `calls == 1` / byte-exact `<slug>-market` probe, live `provisioned=1` summary, venue legs, abort leg — remains true without a single test byte changing. The Short/Long paragraphs are trued to name both arms so the shipped help is not stale. | Reshaping the file's fake/pins for the two arms (rejected — the dispatch's item 7 pins exactly what stays; no assertion broke); leaving the help prose claiming a single AEAD key (rejected — ships stale operator-facing text) |
## Acceptance criteria

- [ ] **AC1 — RSA arm lands.** `PurposeMarketPub` is present at `kid.go:6`-position arm 6; `AllPurposes` is exactly `[identity, storage, audit, booking, market, market-pub]`; every count assertion trued to 6. (R1, R2)
- [ ] **AC2 — RSA key creation spec.** Transit creates `<slug>-market-pub` with `type=rsa-2048, derived=false`; the five sibling purposes remain `aes256-gcm96, derived=true`. (R1)
- [ ] **AC3 — backfill ensures both arms.** `transit-backfill --slug=<scratch>` against a scratch slug: first run ⇒ `backfilled` with the RSA arm created (Transit exercised at `:8200` or through the house fake; `:15432` is Postgres-only and rehearses the ledger only); second ⇒ `provisioned` with zero Transit writes; a Transit error during either arm ⇒ `refused`. (R2, R4, R5)
- [ ] **AC4 — `ExportMarketPubkey` serves the RSA arm.** Wire returns 200 with the current RSA version's public DER at the scratch venue (exercised live or via hermetic fake bound into `marketWrapPubkey` path). (R6)
- [ ] **AC5 — existing wire and mint side untouched.** `StoreMarketWrap` body `{ct, wrap_kid}` unchanged; `tenant_<tid>/kek/market/v{n}` AAD label unchanged; unwrap seam in `market_unwrap.go` untouched. (R3, R6)
- [ ] **AC6 — venue residue clean.** Transit-fake rehearsal leaves nothing behind (keys exist only inside the fake's in-memory map); PG scratch tables on `:15432` created, exercised, dropped; the venue is left empty (`\dt public.market_transit_verdicts` → absent/empty). (R4, R5)
- [ ] **AC7 — counts stay zero elsewhere.** `PublicModels()` stays 17; `TenantModels()` stays 29; `logger_contract_test.go` untouched. (R3, R7)
- [ ] **AC8 — Finals at close.** `go build ./...` exit 0 · `go vet ./...` exit 0 · venue test command exit 0 · `node scripts/gate-doc-integrity.mjs` exit 0 REGRESSION=0 · `Refs: TKT-316w` footers on every commit. (R1–R7)

## AC waivers

| AC | Reason | Approver | Date |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
cd apps/core && go build ./...                                                          → exit 0, no output
go vet ./...                                                                 → exit 0
CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable go test ./internal/openbao/ ./internal/models/ ./internal/backfill/ ./cmd/admin/ -run 'Market|market-pub|transit_backfill' -count=1 → exit 0; RSA arm + ledger arms exercised; venue left clean
node scripts/gate-doc-integrity.mjs                                          → exit 0; REGRESSION=0
node scripts/gate-session-stamp-order.mjs                                    → PASS
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Files touched (TKT-316w)

<filled at close>

## Risks / open questions

- RSA-2048 versus 4096 — a security-upgrade lane is legitimately available later; the `wrap_kid` grammar is version-addressed, so an upgrade is a re-sweep, never a re-wire.
- If the walk still fails after this fold, the remaining surface is frontend (the subtle RSA import) and the Ops collapse mapping — neither is in scope here; raise via follow-up.
