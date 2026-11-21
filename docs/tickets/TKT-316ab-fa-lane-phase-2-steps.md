<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316ab — FA-lane home for the Phase-2-only steps moved off TKT-316z (child of TKT-316)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, backend, security
- **Status:** draft
- **Responsible agent:** project-manager (cutter) — **dispatch owed to the user; nothing below dispatches at this HEAD**
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-19); (pending) frontend-dev (FA-lane wizard copy/wiring as ruled at dispatch); (pending) backend-dev (FA-lane carrier if ruled); (pending) testing; (pending) QA + code review; (pending) team lead (close verdict)
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md)
- **Linked ADRs:** [ADR-027a](../adr/ADR-027a-saas-bootstrap-on-tenant-origin.md) — `reviewed` (`40e8f8e2`; both halves re-review owed at the F-AMEND resulting HEAD); Phase-1 B1-only framing, D9 · [ADR-027](../adr/ADR-027-b1-admin-surface-separation.md) — the two-origin discipline; the FA lane is tenant-scope only · [ADR-004b](../adr/ADR-004b-ephemeral-first-admin-scope.md) — the ephemeral first-admin (`b2.org_admin_first`) passport discipline · [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) — the two-phase lifecycle machine · [ADR-045](../adr/ADR-045-data-privacy-retention-policy.md) — retention/erasure discipline the FA lane renders for erasure-always-wins classes
- **Linked tickets:** [TKT-316z](TKT-316z-saas-lane-admit-and-walk.md) — the Phase-1 consuming lane; the Phase-2-only stubs this ticket receives are evicted from its `## S7 stub suggestions` / S-series ledger by addition at `F-FA-MOVE-1` · [TKT-316o](TKT-316o-ephemeral-passport-session.md) — the invite-accept → passport ride that mints FA scope · [TKT-316aa](TKT-316aa-sentinel-row-backfill.md) — the sentinel-row verification lane (owner of the backfill; verification-only) · [TKT-316p](TKT-316p-live-e2e-harness.md) — the e2e harness (not dispatched at this cut)
- **Created:** 2026-11-19
- **Linked sessions:** `docs/sessions/2026-11-19.md`

## Goal

When a future dispatch runs this ticket, the FA lane (`apps/admin/src/app/tenant-onboard/*`) carries the Phase-2-only discipline pins for which TKT-316z is silent-by-ruling — starting with S8, the evidence-intake-policy stub — inside the tenant lane's own walk, behind the FA admission surface, with no byte rendered at the SaaS lane (`/onboarding/*`) and no byte at the frozen web lane.

## Requirements (binding implementation rules)

- **R1 — FA-surface-only rendering; zero other surface admits.** S8 and every later residue render **only** on `/tenant-onboard/*`; at close, `git grep -n -E 'evidence.?intake|intake_policy|evidence_policy' apps/admin/src/app/onboarding/` returns zero hits at every commit of this lane; nothing renders at the frozen web lane; nothing renders in `apps/gateway/src/tenant-journey/` (byte-frozen). Supersedes: none.
- **R2 — A rendered ceremony requires a product-named attested list; never invented.** S8 renders nothing until dispatch names the dated, product-approved attested list / policy options (accept / auto-review / require-mandatory-signoff or their successors); closed menu; a third option never appears; nothing auto-adds. Supersedes: none.
- **R3 — The acknowledgement byte rides the own-row tenants-row PATCH; never inverted; re-entrance refused.** FALSE refuses `/tenant-onboard/complete` byte-identically 404 (the D11-discipline sibling at the FA lane — pinned at the consuming build's ADR fold, never here); the byte is single-bit; once TRUE it never returns to FALSE; one carrier, never copied to siblings; the `/complete` gate consults only that carrier. Supersedes: none.
- **R4 — The FA fence is never widened by this ticket.** `IsTenantAdminRouteFor` (the FA allowlist) stays the only admit; everywhere past `/tenant-onboard/*` fails closed 401/404; no B1-class admission at the FA surface of this ticket; no shared state with the SaaS-lane admit classes; `b2.org_admin_first` rides only the FA carrier per ADR-004b (a time-boxed facet, never a matrix resident, never a mint at cut). Supersedes: none.
- **R5 — Marketplace evidence-intake mechanics are never built here.** The admission mechanics (auto-review pipeline, sign-off routing) ride the marketplace lanes (ADR-008a family); this ticket renders acknowledgement ceremony only — never an admission decision, never a pipeline. Supersedes: none.
- **R6 — No dispatch before the user's word; no AC ticks at cut.** Draft at cut; every AC below is a placeholder until the dispatch ruling lands the product-named attested list; nothing in this ticket renders without that ruling at a recorded HEAD. Supersedes: none.
- **R7 — Every stub moved off TKT-316z lands here by addition only, never silently.** The eviction is recorded at the owning ticket (`TKT-316z` `F-FA-MOVE-1`); this file carries the home and the FA-lane rules; evicted bytes are never re-cut in place anywhere; the corpus's append-only discipline governs every transfer. Supersedes: none.
- **R8 — The marketplace add-ons step renders as a STUB on the FA surface after the market-catalog step; no seed, no Stripe artefact, no charge, no wire mutation; any live add-on mechanics require a granted market-contract ruling first (by addition 2026-11-22).** The stub is the surface-only Phase-2 home ruled into this ticket by the 2026-11-22 Decision-log row: the FA page already exists and is `done` under TKT-371 AC8 (static read-only catalogue, `data-testid="addon-catalog"`, four corpus-pinned candidates including Recording-storage expansion per ADR-012b), so this ticket GOVERNS its Phase-2 residue and does not re-implement it. TKT-316n's pre-cut pin stands byte-intact: `type='addon'` rows are never seeded until a granted contract exists (none does), so no seed, no `type='addon'` write, no Stripe call, no charge and no new wire leg may ride this home. Traced from the 2026-11-22 Decision-log row. Supersedes: none.

## Background / context

Measured at HEAD `40e8f8e2`:

- **The SaaS lane is Phase-1 only at this HEAD.** ADR-027a pins the SaaS-lane admit to the B1-founder-operated `/onboarding/*` own-row route set (D1/D9); the first-admin/`b2.org_admin_first` exists only on `/tenant-onboard/*` (2026-11-19 terminology pin; everywhere else fail-closed 401/404); the journey is one (D6) but the operator-of-step splits by phase.
- **S8 (evidence-intake policy)** — the marketplace's provider-evidence admission-policy stub (accept / auto-review / require-mandatory-signoff) — was listed in TKT-316z with the note "**at this lane, moves to the FA lane only (user's own framing)**" live in `docs/sessions/2026-11-19.md` at this cut; it is the first S-series leg with an explicit FA-lane home ruling.
- **Phase-2-only residue**, per the 2026-11-19 rulings: the S-series stubs pinned against this lane (S7a–S7f various, S8, S10–S15 never-at-this-lane — each pinned at TKT-316z with owner + trigger). Any of these that acquire a future user ruling *in addition* to the FA lane's opening ruling land here; none land without that ruling.
- **No interplay with TKT-316o's accept-to-flip boundary is authorised by this ticket**: the invite-accept mint is unchanged; FA admission unchanged (R8 discipline from the SaaS pin applies here in mirrored form: nothing outside `/tenant-onboard/*` admits the FA class).
- **Nothing lands at `/onboarding/*` from this ticket, ever.** No change of any kind to the frozen web lane; no change of any kind to the gateway's `apps/gateway/src/tenant-journey/` oracle; the ADR-027a byte-identical 404 discipline holds.

## Scope

- In scope (draft shape; ruled in at dispatch):
  1. The S8 evidence-intake-policy ceremony rendered at the FA lane (**only** after product names the attested list / policy options at dispatch — never invented at runtime).
  2. The landing surface for any later-ruling Phase-2-only residues moved off TKT-316z by addition.
  3. The attested-bundle acknowledgement family **as ruled** — the FA sibling of S9 (an FA-lane attestation leg, distinct from the at-lane S9): admitted here **only** with a product attestation list named at dispatch.
  4. **By addition 2026-11-22 — the marketplace add-ons step as a STUB after the marketplace catalog step, on the FA surface only.** This is a HOME for the Phase-2 residue, not an implementation dispatch: the page `/tenant-onboard/add-ons` already exists and is `done` under TKT-371 AC8; this ticket governs the residue and never re-implements the page. (R8)
- Out of scope / non-goals:
  - **No byte under `/onboarding/*` renders from this ticket** (S8 must never mount there; TKT-316z stays the Phase-1-only lane).
  - **No byte under `apps/web/src/app/onboarding/*`** (byte-frozen).
  - **No FA admission widening** — `/tenant-onboard/*` fence stays; everything else fail-closed 401/404; the boundary (`IsTenantAdminRouteFor`) is never widened by this ticket.
  - **No marketplace settlement/intake-policy mechanics** — this ticket renders ceremonial acknowledgements; the marketplace's evidence-intake admission *mechanics* (auto-review pipeline, sign-off routing) ride the marketplace lanes (ADR-008a family), never this ticket.
  - **No `b2.org_admin_first` class mint at mint-time** — the passport discipline is TKT-316o's lane; this ticket renders pages, never credentials.
  - **No subscription, billing, card mechanics** — those belong to ADR-041/TKT-316g/h/i, never this lane.
  - **By addition 2026-11-22 — stub only, never mechanics:** no add-on seed, no `type='addon'` row, no Stripe call or artefact, no charge, no buying control, no new wire/mutation leg, no re-implementation of the TKT-371 page. Live add-on mechanics require a granted market-contract ruling first (TKT-316n pre-cut pin). (R8)

## Implementation details

- **Render discipline (draft at cut).** The S8 ceremony renders only on the FA surface (`/tenant-onboard/*`, working route indicator `/tenant-onboard/assurance`; route contract is dispatch-owed, never pinned here); the page is client-rendered behind the FA seam; it is refused byte-identically 404 on every other surface family (`/onboarding/*`, `/`, `/accept/*`, `/tenant-onboard/*`-excluded routes, the workspace root); nothing renders when the product-attested list is absent.
- **Ack byte carrier (draft).** The attestation rides the own-row tenants-row PATCH at the FA surface (the FA sibling of S9's discipline at the SaaS lane — distinct byte, same shape): single-bit/single-SMALLINT; `CHECK` admits exactly two states; never inverted; one carrier; never copied to siblings; the `/tenant-onboard/complete` gate consults only that carrier via the same read it uses for the stage check; FALSE ⇒ byte-identical 404 (D4-shaped) at `/complete`.
- **Attested list provisioning (dispatch-owed).** The list of attested items renders from product-named, dated artifacts authored by product at dispatch (never invented; never committed from this cut); its carrier (code-constant manifest vs a venue table) is pinned at dispatch; never runtime-mutable without a fresh user ruling; no item auto-adds; no third option ever appears.
- **Fence and admission (unchanged at cut).** `IsTenantAdminRouteFor` stays the only admit; every other route family fails closed 401/404 (ADR-004b; the FA is the sole admitted class at this ticket); no credential is minted here; the accept-to-mint ride is TKT-316o's and is untouched; `b2.org_admin_first` never enters a Core JWT `roles[]`; it never enters any surface outside `/tenant-onboard/*`.
- **No S-class coupling.** No byte at this lane references the SaaS lane's `S-class` carriers (contract_settled, auditor bytes); no class discriminant is read at this lane; routing never reads the ack byte.
- **Open at this cut — owed at dispatch, never invented:** the exact route shape (working indicator only); the concrete attested list and its carrier (constant vs venue table); the PATCH path spelling at the FA surface; the UI placement inside the FA walk; whether an FA-sibling of S9 binds here at all; the AC pinning of the attestation-list artifact. All owed at the dispatch ruling.
- **By addition 2026-11-22 — add-ons stub surface and boundary (R8).** Surface: the FA `/tenant-onboard/add-ons` page, already landed and `done` under TKT-371 AC8; this ticket governs its Phase-2 residue and does not re-implement, restyle or re-route that page. Walk position is inherited byte-for-byte from TKT-371's pinned order (`market-catalog → add-ons → cart-preview`), never re-pinned here. Render contract is TKT-371 AC8's static read-only catalogue (`data-testid="addon-catalog"`, four corpus-pinned candidates including Recording-storage expansion per ADR-012b, zero price figures, zero buying controls). Explicit non-goals: no seed, no charge, no `type='addon'` seeding, no Stripe call, no new wire. This is the HOME for a future live add-ons contract, not an implementation dispatch; no mechanics land until the user names a granted contract. (`frontend-dev` is already listed as the pending FA-lane implementer in `Agents (lifecycle)`; no agent-field change is owed at this cut.)

## Acceptance criteria

All ACs are placeholders pending the dispatch ruling; **this ticket dispatches nothing as cut**. Indicative bars at dispatch:

- [ ] AC1 — S8 renders **only** on `/tenant-onboard/*` (R1) (never at `/onboarding/*`, never at the frozen web lane); `git grep -n 'evidence-policy' apps/admin/src/app/onboarding/` returns zero hits at close. (R1)
- [ ] AC2 — the attested list (product-named, dated) is the render source; nothing invented; no third policy option; closed menu. (R2)
- [ ] AC3 — the ack byte rides the own-row tenants-row patch; never inverted; `/tenant-onboard/complete` refuses on FALSE (fail-closed). (R3)
- [ ] AC4 — the FA fence stays (`/tenant-onboard/*` only; everything else fail-closed 401/404); the `b2.org_admin_first` passport discipline rides TKT-316o unchanged. (R4)
- [ ] AC5 — no byte of the frozen web lane or the gateway changes; parity unaffected. (R1)
- [ ] AC6 — **Marketplace add-ons stub home (by addition 2026-11-22; PLACEHOLDER — unticked until dispatch names a granted market-contract ruling).** At dispatch, from `apps/admin`: `npx jest src/app/tenant-onboard/add-ons/page.spec.tsx` → exit 0 with TKT-371 AC8's read-only catalogue assertions (the `data-testid="addon-catalog"` stub renders four corpus-pinned candidates including Recording-storage expansion per ADR-012b; zero amount literals; zero buying controls), **plus** dispatch-added spies asserting zero `fetch` / Stripe / patch / write calls on render and on any stub interaction; and `git grep -n "type='addon'" apps/admin/src/app/tenant-onboard/add-ons/` → zero hits at close (the FA surface never seeds an add-on row). No new wire, no charge, no re-implementation of the TKT-371 page. This AC stays unticked: the stub is a HOME, not a dispatch, and no granted contract exists at this cut (TKT-316n pre-cut pin). (R8)

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-19 | **Cut as `TKT-316ab` — draft; the FA-lane home for Phase-2-only steps; dispatch owed to the user** | User ruling 2026-11-19 (verbatim): "Phase 2: the steps moved to FA lane per your recommendation (new sibling ticket eg 316ab)" — recorded at `docs/sessions/2026-11-19.md` and at TKT-316z `F-FA-MOVE-1`. The stub eviction is by addition at the owning ticket; this file holds the FA-lane home; never dispatched at this cut; rendered only against the FA admission surface; never at the SaaS lane; never at the web lane. The Phase-1/Phase-2 vocabulary split rides the 2026-11-19 terminology pin; the FA is the only actor here. | Keeping the moved stubs at TKT-316z as never-land stubs (rejected — the user ruled the FA home explicitly; a moving track is better than a permanent orphan marker); folding into TKT-316o (rejected — 316o owns the accept-to-flip mint, not wizard rendering); cutting this as a full detailed build ticket now (rejected — S8's product attestation list is un-named at this cut; ACs land at dispatch with the user-ruling named artefacts) |
| 2026-11-19 | **F-STRUCT — Requirements section added at cut; placeholder ACs carry the (R#) citations by addition** | User flag 2026-11-19: "316z has Requirements section as templated but not aa/ab". The standing REQUIREMENTS RULE (2026-11-18): every ticket cut from the template carries the section at cut; placeholder Requirements are forbidden. R1–R7 pin exactly what is already ruled at this cut (FA-surface fencing, D4/404 interlock, attested-list gate, single-bit ack-byte discipline, marketplace-mechanics-exclusion, eviction-by-addition, no-dispatch-at-cut); the product-named attestation list and the FA-lane route shape stay open until dispatch (recorded under Risks); ACs now cite R1..R4 by addition — no AC text, order, or meaning changes. | Placeholder R-rows (rejected — the REQUIREMENTS RULE forbids exactly that at cut); AC texts rewritten (rejected — append-only; citations added, nothing replaced); renumbering R-rows later (rejected — ACs cite the IDs verbatim as cut; re-anchoring breaks the citations) |
| 2026-11-22 | **By addition — the marketplace add-ons step (stubbed) is added after the marketplace catalog step into this FA-lane home; R8 + AC6 added by addition; Status stays `draft`, AC6 stays unticked, no dispatch** | User ruling 2026-11-22 (verbatim): "add marketplace add-ons step (stubbed) after marketplace catalog". Cited record: TKT-371 pins the walk `... market-catalog → add-ons → cart-preview ...` (pinned linear walk at its `:22`) and AC8 pins `/tenant-onboard/add-ons` as a static read-only catalogue stub (`data-testid="addon-catalog"`, four corpus-pinned candidates incl. **Recording-storage expansion** per **ADR-012b** — accepted 2026-11-13, cumulative GB at rest, opt-in platform add-on class, every figure product's; plus catalog-integrity attestation, analytics dashboard, Enterprise admission flags), with zero price figures and zero buying controls; that page already exists at `apps/admin/src/app/tenant-onboard/add-ons/page.tsx` and is `done` under TKT-371. TKT-316n pins the pre-cut seed law verbatim: `type='plan'` on every seeded rung and `type='addon'` rows never seeded by that lane until a granted contract exists (Scope item 2 at its `:33`, Decision-log rows at its `:142` and `:167`) — none does. Reasoning: the user's addition is a **Phase-2-only residue** landing under this ticket's Scope item 2 ("the landing surface for any later-ruling Phase-2-only residues moved off TKT-316z by addition"), and it is **surface-only** — a stub after the market-catalog step on the FA surface with no mechanics, no seed, no Stripe artefact, no charge and no wire mutation. The FA home governs the residue; it does not re-implement TKT-371's page, and no live add-on mechanics land until a granted market-contract ruling names them. R8 is the next free local requirement number (this file carries R1–R7); the phrase "R8 discipline from the SaaS pin" in this file's Background cites **TKT-316z's own R8**, an external rule, not this new local R8 — the two are distinct and no existing byte is rewritten to say so. AC6 is the next contiguous AC number after AC5 and stays a placeholder until dispatch. `frontend-dev` is already listed as a pending FA-lane implementer in `Agents (lifecycle)`, so no agent-field change is owed; no status flip, no AC tick, no ADR text, no source code at this cut. | Re-implementing or restyling the TKT-371 add-ons page here (rejected — that page is `done`; this ticket governs its Phase-2 residue only); seeding `type='addon'` rows or inventing add-on SKUs/prices (rejected — TKT-316n's granted-contract pin, ADR-012b leaves every figure to product); wiring Stripe or a charge path (rejected — stub only, no granted contract, no new wire); placing the stub at the SaaS lane or the frozen web lane (rejected — FA-surface-only pin R1); dispatching an implementer or flipping `draft` (rejected — the user's ruling adds a home, not a build). |

## AC waivers

None.

## Verification

```
<nothing verified at this cut — draft only; dispatch owed>
```

## Audit (QA result + close-out)

To be written at dispatch.

## Files touched (TKT-316ab)

| File | Date | Commit |
| ---- | ---- | ------ |
| (draft commit — this file's cut) | 2026-11-19 | (this commit) |

## Risks / open questions

- The exact FA-lane route shape for S8 (`/tenant-onboard/assurance` or sibling) is **not pinned** — an indication only; the route contract is owed at dispatch under this ticket's own review pass, never invented here.
- The product-named attested list (and its carrier table, if any) is **deferred to the dispatch ruling**; without it, this lane renders nothing.
- Whether an FA-sibling of S9 binds here (or stays S9-at-the-SaaS-lane only) is owed to the user at this ticket's dispatch; never assumed.
- No relation, by design, to ADR-011b (offboarding) lanes beyond the DNA of the at-lane S7b stub; any coupling is a fresh user ruling.
