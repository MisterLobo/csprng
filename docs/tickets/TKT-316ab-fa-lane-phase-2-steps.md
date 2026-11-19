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
- Out of scope / non-goals:
  - **No byte under `/onboarding/*` renders from this ticket** (S8 must never mount there; TKT-316z stays the Phase-1-only lane).
  - **No byte under `apps/web/src/app/onboarding/*`** (byte-frozen).
  - **No FA admission widening** — `/tenant-onboard/*` fence stays; everything else fail-closed 401/404; the boundary (`IsTenantAdminRouteFor`) is never widened by this ticket.
  - **No marketplace settlement/intake-policy mechanics** — this ticket renders ceremonial acknowledgements; the marketplace's evidence-intake admission *mechanics* (auto-review pipeline, sign-off routing) ride the marketplace lanes (ADR-008a family), never this ticket.
  - **No `b2.org_admin_first` class mint at mint-time** — the passport discipline is TKT-316o's lane; this ticket renders pages, never credentials.
  - **No subscription, billing, card mechanics** — those belong to ADR-041/TKT-316g/h/i, never this lane.

## Implementation details

- **Render discipline (draft at cut).** The S8 ceremony renders only on the FA surface (`/tenant-onboard/*`, working route indicator `/tenant-onboard/assurance`; route contract is dispatch-owed, never pinned here); the page is client-rendered behind the FA seam; it is refused byte-identically 404 on every other surface family (`/onboarding/*`, `/`, `/accept/*`, `/tenant-onboard/*`-excluded routes, the workspace root); nothing renders when the product-attested list is absent.
- **Ack byte carrier (draft).** The attestation rides the own-row tenants-row PATCH at the FA surface (the FA sibling of S9's discipline at the SaaS lane — distinct byte, same shape): single-bit/single-SMALLINT; `CHECK` admits exactly two states; never inverted; one carrier; never copied to siblings; the `/tenant-onboard/complete` gate consults only that carrier via the same read it uses for the stage check; FALSE ⇒ byte-identical 404 (D4-shaped) at `/complete`.
- **Attested list provisioning (dispatch-owed).** The list of attested items renders from product-named, dated artifacts authored by product at dispatch (never invented; never committed from this cut); its carrier (code-constant manifest vs a venue table) is pinned at dispatch; never runtime-mutable without a fresh user ruling; no item auto-adds; no third option ever appears.
- **Fence and admission (unchanged at cut).** `IsTenantAdminRouteFor` stays the only admit; every other route family fails closed 401/404 (ADR-004b; the FA is the sole admitted class at this ticket); no credential is minted here; the accept-to-mint ride is TKT-316o's and is untouched; `b2.org_admin_first` never enters a Core JWT `roles[]`; it never enters any surface outside `/tenant-onboard/*`.
- **No S-class coupling.** No byte at this lane references the SaaS lane's `S-class` carriers (contract_settled, auditor bytes); no class discriminant is read at this lane; routing never reads the ack byte.
- **Open at this cut — owed at dispatch, never invented:** the exact route shape (working indicator only); the concrete attested list and its carrier (constant vs venue table); the PATCH path spelling at the FA surface; the UI placement inside the FA walk; whether an FA-sibling of S9 binds here at all; the AC pinning of the attestation-list artifact. All owed at the dispatch ruling.

## Acceptance criteria

All ACs are placeholders pending the dispatch ruling; **this ticket dispatches nothing as cut**. Indicative bars at dispatch:

- [ ] AC1 — S8 renders **only** on `/tenant-onboard/*` (R1) (never at `/onboarding/*`, never at the frozen web lane); `git grep -n 'evidence-policy' apps/admin/src/app/onboarding/` returns zero hits at close. (R1)
- [ ] AC2 — the attested list (product-named, dated) is the render source; nothing invented; no third policy option; closed menu. (R2)
- [ ] AC3 — the ack byte rides the own-row tenants-row patch; never inverted; `/tenant-onboard/complete` refuses on FALSE (fail-closed). (R3)
- [ ] AC4 — the FA fence stays (`/tenant-onboard/*` only; everything else fail-closed 401/404); the `b2.org_admin_first` passport discipline rides TKT-316o unchanged. (R4)
- [ ] AC5 — no byte of the frozen web lane or the gateway changes; parity unaffected. (R1)

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-19 | **Cut as `TKT-316ab` — draft; the FA-lane home for Phase-2-only steps; dispatch owed to the user** | User ruling 2026-11-19 (verbatim): "Phase 2: the steps moved to FA lane per your recommendation (new sibling ticket eg 316ab)" — recorded at `docs/sessions/2026-11-19.md` and at TKT-316z `F-FA-MOVE-1`. The stub eviction is by addition at the owning ticket; this file holds the FA-lane home; never dispatched at this cut; rendered only against the FA admission surface; never at the SaaS lane; never at the web lane. The Phase-1/Phase-2 vocabulary split rides the 2026-11-19 terminology pin; the FA is the only actor here. | Keeping the moved stubs at TKT-316z as never-land stubs (rejected — the user ruled the FA home explicitly; a moving track is better than a permanent orphan marker); folding into TKT-316o (rejected — 316o owns the accept-to-flip mint, not wizard rendering); cutting this as a full detailed build ticket now (rejected — S8's product attestation list is un-named at this cut; ACs land at dispatch with the user-ruling named artefacts) |
| 2026-11-19 | **F-STRUCT — Requirements section added at cut; placeholder ACs carry the (R#) citations by addition** | User flag 2026-11-19: "316z has Requirements section as templated but not aa/ab". The standing REQUIREMENTS RULE (2026-11-18): every ticket cut from the template carries the section at cut; placeholder Requirements are forbidden. R1–R7 pin exactly what is already ruled at this cut (FA-surface fencing, D4/404 interlock, attested-list gate, single-bit ack-byte discipline, marketplace-mechanics-exclusion, eviction-by-addition, no-dispatch-at-cut); the product-named attestation list and the FA-lane route shape stay open until dispatch (recorded under Risks); ACs now cite R1..R4 by addition — no AC text, order, or meaning changes. | Placeholder R-rows (rejected — the REQUIREMENTS RULE forbids exactly that at cut); AC texts rewritten (rejected — append-only; citations added, nothing replaced); renumbering R-rows later (rejected — ACs cite the IDs verbatim as cut; re-anchoring breaks the citations) |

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
