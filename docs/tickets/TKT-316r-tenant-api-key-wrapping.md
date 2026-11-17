<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316r — Tenant-restricted Stripe API key wrapping: browser-side envelope (child of TKT-316; sibling of TKT-316q)

- **Type:** feature
- **Priority:** P2
- **Tags:** frontend, security
- **Status:** draft
- **Responsible agent:** frontend-dev + backend-dev (one paste slice); security mandatory
- **Agents (lifecycle):** frontend-dev (admin paste flow + WebCrypto encrypt step); backend-dev (ops edge endpoint + core RPC handler + cipher store migration); security (AC5/AC7 review — plaintext boundary witness); frontend-lead (frontend QA); backend-lead (seam review); devops-qa (final gate); project-manager (index mirror)
- **Created:** 2026-11-17
- **Created at HEAD:** `3226223dd571ad2204fa111665a32a127ec34221`
- **Linked ADRs:** [ADR-041f](../../adr/ADR-041f-tenant-authored-market-catalogue.md) — **accepted** (the authoritative custody/record-flow pins this ticket implements) · [ADR-041c](../../adr/ADR-041c-tenant-mor-onboarding-artifacts.md) — shape precedent for transit-held envelope custody; [TKT-125d/e lines](../../tickets/TKT-125d-root-kek-wrap-at-paste.md) — provider-kek precedent for plaintext→wrapped ceremony (read the pattern, do not re-grammar)
- **Depends on:** TKT-316q (draft) — the sibling ticket whose plaintext paste phase denne placeholder wires this ticket replaces; TKT-316n (`open`) — the consumer lane that will ultimately unwrap at call-site (the carrier seam for the wrap it currently exposes)
- **Parent:** [TKT-316](../tickets/TKT-316-tenant-admin-onboard-mockup-family.md)

> **Priority justification (P2).** Without this ticket the tenant-restricted Stripe API key crosses the wire in plaintext indefinitely, which** is** acceptable ONLY for the manual-browser live-proof phase (per user ruling 2026-11-17). Re-wrapping reintroduces the zero-plaintext-at-rest custody pin that blocks the lane from ever reaching production.

## Goal

Replace the plaintext paste phase (ruled by addition to TKT-316q's scope) with a browser-side envelope wrap: the tenant paste screen encrypts the restricted key against the tenant's OpenBao-Transit-managed per-tenant public half (`kek/market/v{n}`); the ciphertext travels opaque through the wire; the server stores opaque bytes; mint-time unwrap writes one audit per actual call site per artefact.

## Scope

In scope — exactly these paths:

1. **The paste wire — browser-side envelope encryption, ops absorber, opaque storage only (user ruling 2026-11-17: 'wait if 316n already owns it then keep it').** Paste button → browser surface (the `/tenant-onboard/integrations/stripe` page's paste block) → Transit public-key fetch → browser-local encrypt → opaque wire → ops edge absorb → core RPC carrier → tenant-schema opaque cells (`wrap_kid`, `nonce`, `ct`). **The unwrap (call-site Transit decrypt) is NOT in this ticket — it is 316n, which lands `UnwrapMarketKey` for the mint.** Full-kid AAD discipline at every unwrap seam stays with 316n; this ticket's bytes end the moment the opaque cell does.
2. **The public-key emission endpoint** — sibling of the save artefact endpoint, binds `x-tenant-assertion` identical to it, returns Transit's exported public half of `tenant/<tid>/kek/market/v{n}`, byte-shape pinned at dispatch ruling; never accept client-forged keys.
3. **The paste carrier (browser-side key wrap).**
4. **`apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx`** — the ungoverned inert stub from TKT-316b: surface the paste block, render the Transit-opted public key read byte-exact, render the keystore key expair form, encrypt the plaintext AES/OAEP locally via the existing `CryptoBackend` discipline (`apps/web/src/lib/crk/...` sublibrary on the same package the booking lane already rides — if that dependency is unwieldy, a sibling `apps/admin/src/lib/market-wrap/` module; never a new npm package).
5. **Ops edge (`apps/ops/TenantJourney/`)** — TWO new routes in the sibling surface family; do NOT attach or widen the existing `TenantJourneyEndpoints` (different origins, different semantics). Declare these two extension endpoints with precedent-matching DI registration on the same file as siblings:
   - `GET /v1/tenants/{slug}/stripe/market-wrap-pubkey` — returns Transit's exported public half (byte-shape pinned at dispatch); `x-tenant-assertion` binding identical to the existing save route; never an auth special case.
   - `POST /v1/tenants/{slug}/stripe/market-wrap` — body typed `{ct, nonce, wrap_kid}`; validates only; never inspects the ciphertext; forwards to core; never accepts plaintext; returns the same status envelope class as the sibling save endpoint.
6. **`apps/core/internal/server/`** — `catalog_admin_grpc.go` sibling RPC(s) (`catalog_admin.v1.CatalogAdminService` extended by `ExportMarketPubkey` + `UnwrapMarketKey` style entries pinned AT dispatch); inner handlers route to existing `payments.NewMarketCataloguePort`'s `UnwrapMarketKey` wiring gaps as needed. **One STOP**: the actual mint wiring remains 316n's scope; this ticket owns no mint behaviour, only the paste/wrap carrier.
7. **Migration `000054`** (if pinned at dispatch) — new `tenant_<slug>.market_wrapped_api_key` class table or sibling cell on the tenant identity class (dispatch decision); cell dimensions: `wrap_kid (text)`, `nonce (bytea 24B)`, `ct (bytea)`, `created_at`, `scope=tenant_market`. ERD refresh pinned at same commit per migration policy.
8. **End-to-end wire — wrap ⇒ store ⇒ unwrap ⇒ artefact (by addition 2026-11-17, user ruling: 'the wrap ticket must wire the wrap+unwrap e2e - no plaintext in the path after it lands')** — the ONLY acceptable venue for closing this ticket is an end-to-end exercise that proves, bytes-by-bytes: (i) the page fetches the Transit public-key half and renders it (never the private half); (ii) the client wraps plaintext **locally** (WASM/WebCrypto-class `CryptoBackend` see `apps/web/src/lib/crk/provider-kek.ts` precedent) against that public half; (iii) the POST carries only `{ct, nonce, wrap_kid}` to the ops edge, then to core; (iv) core stores opaquely (never decodes on any server seam — not for validation, not for debugging); (v) the mint unwraps per artefact at the call site against the Transit private half, byte-exact `tenant/<tid>/kek/market/v{n}` binding as AAD; (vi) idempotent `Idempotency-Key` on each Stripe create; (vii) after this ticket closes, **no plaintext of any kind ever crosses the wire or the process memory at any point** — zero plaintext in Transit-related get/set surfaces anywhere; every interlock from the paste button through the Stripe wire is cryptographic to the vault, never text. The 316q plaintext phase is hard-sunset by addition the moment this ticket closes — any continued plaintext transport afterwards is a defect of this wiring and of 316q's scope ruling.

Out of scope: any Stripe artefact creation; any audit class-name invention; any SaaS lane; any deletion of plaintext until the paste carrier is tested interactively and reproducible; any prefix/`{n}` value selection for Transit keys — pinned at dispatch.


**Out of scope / non-goals:** and this list is non-exhaustive but load-bearing — nothing may be smuggled in by implication. **The unwrap (Transit decrypt at the mint call site) is strictly TKT-316n** — not this ticket\`\`. Also out: any wiring into `cmd/core` of the consumer gate (316n keeps it); the mint consumer itself, the relay, the outbox write path; any Stripe artefact authoring; ADR edits of any kind; anything in `apps/admin/.../market-catalog/page.tsx` (that file is 316q's). The wizard step destiny-agnostic.

## Acceptance criteria

- [ ] **AC1 — pubkey round-trip.** Wizard page fetches the Transit public-key half over the pinned opted endpoint; renders masked hex/base64; never logs the `kid` or the bytes.
- [ ] **AC2 — client-side encrypt.** The browser encrypts the restricted key plaintext against the fetched public key; plaintext never reaches any POST body; CSP/CSP-meta headers disallow plaintext egress at the component boundary; compile-time guards refuse any code path serialising plaintext.
- [ ] **AC3 — envelope post.** The paste pushes opaque `{ct, nonce, wrap_kid}` to the same ops family; the response classes ride the save-envelope discipline; 201 on success, 422 on malformed, 503 on vault refusal.
- [ ] **AC4 — ciphertext at rest.** Core persists the opaque bytes in a new tenant-schema row (per pinned migration); DB round-trip yields identical `ct`/`nonce`/`wrap_kid` bytes; no plaintext byte is present in any query, log, or audit row.
- [ ] **AC5 — corridor-clean secret-fed audit.** Every unwrap call by the mint receives exactly one `tenant_unwrap_op` audit row with `ids[]=[kid, callsite_tag]`, `verdict ∈ {unwrapped, unwrap-refused}`, scope `tenant_market`; receipts never echo the plaintext.
- [ ] **AC6 — rotation.** Re-paste rotates `v{n}` by user; stale versions refuse fail-closed; migration never rewrites a ciphertext.
- [ ] **AC7 — end-to-end plaintext-free proof.** The manual operator run-book `docs/runbooks/market-catalog-live-proof.md` is exercised with the 316q paste flow wholly replaced by 316r's envelope; every byte-slice between the paste input and the artefact wired to Stripe's `v1/status` bears zero plaintext — verified via targeted grep of process-memory attestations (filtered by in-process fixture proves), and via a wired smoke run captured in-session (no live artefacts ever). Without this proof `Status = done` is not set.
- [ ] **AC8 — ops-edge manifest-clean-transit.** The ops edge route does NOT call `transit/encrypt` or `transit/decrypt` on any code path — no middleware, no endpoint — when executing its duties; any call is a `tenant_unwrap_op` event under the mint rule, which rides the call-site exclusively inside the mint's Stripe port.

## Risks / open questions

- Transit key algorithm reveal; the dispatch must name x25519 vs rsa-2048/3072; both are lawful.
- Kid namespace discipline: `tenant/<tid>/kek/market/v{n}` is pinned by ruling; `{n}` ('{n}' family value) selection is its own ruling if it happens here.
- What sees wrapped blobs at rest and for how long — retention is not pinned here; `completed` deletes on decommission pin is out of scope (it rides another lane's retirement flow once authorised).

## Implementation details

**Transport.** No direct Stripe wire calls inside this lane. Two atoms ride a separate envelope: (i) `GET /api/v1/tenants/{slug}/stripe/market-wrap-pubkey` — thin endpoint that reads the Transit-X25519-or-RSA-public half, binds `x-tenant-assertion`, returns `{ct, nonce, wrap_kid}` byte shapes pinned here (fields at dispatch ruling); (ii) `POST /api/v1/tenants/{slug}/stripe/market-wrap` — accepts opaque `{ct, nonce, wrap_kid}` ciphertext payload; validates shape only; never inspects or logs the bytes; hands to core RPC with TWO atoms of metadata: `wrap_kid` + `scope=tenant_market`.

**Cipher discipline.** Client-side encrypt: browser-side WebCrypto/CryptoBackend module (matches `apps/web/src/lib/crk/provider-kek.ts` precedent); WASM `hkdfSha256`/`aes256GcmSeal` or `riagarza`; the key-material path never reaches `apps/core`. The paste field is a one-shot; strike-through after post; the UROP body never serialized to screen.

**Core RPC.** The existing `catalog_admin.v1.CatalogAdminService` is extended by `ExportMarketPublicKey` and `StoreMarketWrap` entries (dispatch-time pin). The handler `apps/core/internal/server/catalog_admin_grpc.go` routes into OpenBao: one `transit/encrypt/<name>/v{n}` display-side call is never involved — zero plaintext; only `transit/decrypt/<name>/v{n}` appears at mint call sites, bound by AAD=full kid, as pinned since 2026-11-17.

**Data plane at rest.** The blob cells live inside `tenant_template.market_wrapped_api_key` (new table, 000054 dispatch-pinned columns) or inside tenant's `identity`-adjacent table per dispatch decision; never in public, never in the market template, never in any `price_changes`-sibling.

**Testing pattern.** Milemarker EG: (i) `encodeWrapRoundTrip` unit (browser-side): `keypair → pubkey fetch stub → wrap → unwrap same path`; (ii) ciphertext padd byte-shapes match the pinned migration; (iii) audit receipt never emits plaintext; (iv) re-paste rotates `v{n}` cleanly, invalid envelope refused; (v) 316r exit criterion is an AC7 live-proof by the operator on durable 5432.

## Audit

| Date | Owner | Gate | Result + refs |
| ---- | ----- | ---- | ------------- |
| 2026-11-17 | supervisor | Cut — TKT-316r created | PASS — gates at cut HEAD |

## Decision log

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-17 | **Cut per user ruling 2026-11-17: the browser-side client-wrap lane is deferred to its own ticket TKT-316r; the current paste phase carries plaintext and is authorised solely for the manual testmode run-book; 316r is the vehicle for return to the zero-plaintext posture.** | The user ruled: 'wait defer the wrapping to 316r — send plaintext keys for now.' Plaintext is the lowest-work paste-cipher-envelope handshake during the walk; wraps every Stripe call from every atom of this family **lands authority trap: scope creep is forbidden; this ticket strictly excludes mint behaviour.** | Keeping plaintext forever (rejected — custody pin defies); wrapping inside 316q straight away (rejected — explicit deferral); nesting the wrap inside the mint lock call (rejected — methodic ordering pin). |
| 2026-11-17 | **ERRATA — 316r owns the wrap+unwrap e2e wiring; plaintext-free-by-construction contract** | The user ruled 'the wrap ticket must wire the wrap+unwrap e2e - no plaintext in the path after it lands'. Consequently: this ticket's scope now spans the ENTIRE artefact custody envelope — from paste-button-click through the last artefact unwrap and Stripe-refused/allowed verdict — and NO LATER plaintext ever rides any side of the path; from the flywheel moment this ticket closes, any plaintext in-flight is an exfiltration artifact in itself. AC7 rewritten by addition (plaintext-free proof is mandatory for close); AC8 added (ops edge never touches TAF® encrypt/decrypt on the paste path). The 316q plaintext phase MUST be sunset by addition the moment 316r exercises green; until then it is the manual-testmode-only bridge; never survives production. | Splitting the wire out to a fourth ticket (rejected — wrap without unwrap is theatre; the user named them as one ask); leaving plaintext in 316q in parallel (rejected — moment of these arithmetic changes succeed globally). |
| 2026-11-17 | **EXTEND-BY-ADDITION — 316r owns the full wrap+unwrap wire (user ruling in-session: '316r must own the wrap+unwrap not one or the other'); the 2026-11-17 earlier deferral stayed narrow; THIS row is the controlling statement.** | The user ruled verbatim: the wrap+unwrap wire is one ask. This ticket covers: (i) browser-side envelope encrypt against Transit-exported public half; (ii) opaque transport: client → ops edge → core RPC → pg cells; (iii) mint call-site Transit decrypt (inside `apps/core/internal/mint/consumer.go`, via the landed `market_port.go` seam) — the implementation lives here, not in any other ticket; (iv) full-kid AAD binding; (v) Transit key algorithm + mount are pinned at dispatch ruling. 316n still owns the consume-side wiring composition seam (gate `mint_consumer.go`); 316q keeps the wizard page rendering residue (it is the page — not the ceremony). | Splitting the unwrap to a fourth sibling (rejected — user ruling: one ticket owns wrap+unwrap as one wire); leaving the `MarketKeyUnwrapper` implementation un-shipped (rejected — 316r owns it). |
| 2026-11-17 | **ERRATA — control statement: 316r owns ONLY the wrap wire (browser-side envelope) + opaque storage; unwrap (Transit decrypt at mint call site) lives in 316n per user ruling 'wait if 316n already owns it then keep it'** | Sequence: wrap deferral (15:21); '316r must own the wrap+unwrap' (re-home triggered); reverted by this ruling ('wait if 316n already owns it then keep it'). Controlling: 316r = paste wire (page tree, transit pubkey endpoint, opaque cells, opaque store dispatch); 316n = unwrap implementation + mint wiring composition. Full-kid AAD stays pinned at the seam for whichever ticket calls it. The earlier 'both-axis' re-home row is superseded by addition only; no bytes rewritten. | Re-fusing again into one ticket (rejected — user ruling closes); retaining ambiguous owner tag (rejected — ambiguity). |

## Verification

- `cd apps/admin && npx tsc --noEmit` — exit 0
- `cd apps/ops && dotnet test` — exit 0
- `cd apps/core && go test ./internal/server/ -run 'TestCatalogAdmin' -count=1` — PASS
| 2026-11-17 | **User ruling (in-session): the integrations presence read-model is NOT 316r's scope; sibling ticket TKT-316v cut for it (option '(b)' cast verbatim)** | The wrap ceremony is a write-only wire; the wizard can't tell 'previously wired' from 'new' without a presence read; user ruled '(b)' — an integrations sibling, not a fold of this ticket. TKT-316v carries presence-endpoint family + mount hydrate + wizard-level rendering (ui-ux-design dispatch ruling on shape) + at-rest cell grep read, zero byte return, 200/flat-denial discipline otherwise; this ticket's ACs unchanged and untouched — no AC of TKT-316r covers presence; no AC is added here per the ruling's letter. | Folding the read-model into TKT-316r (rejected — user ruling verbatim '(b)'); cutting nothing and leaving the wizard blind (rejected — user pinned the need explicitly); a third integration-lego ticket at cut time (rejected — presence lands reusable-shaped but scope-bounded to Stripe today; sibling integrations inherit later); touching any byte of this ticket's wrap path to squeeze the read in (rejected — out of ruling, in of 316r's pinned out-of-scope block). |
