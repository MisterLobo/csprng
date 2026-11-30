<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316ab — FA-lane home for the Phase-2-only steps moved off TKT-316z (child of TKT-316)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, backend, security
- **Status:** done
- **Responsible agent:** project-manager (cutter) — **dispatch owed to the user; nothing below dispatches at this HEAD**
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-19); (pending) frontend-dev (FA-lane wizard copy/wiring as ruled at dispatch); (pending) backend-dev (FA-lane carrier if ruled); (pending) testing; (pending) QA + code review; (pending) team lead (close verdict)
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md)
- **Linked ADRs:** [ADR-027a](../adr/ADR-027a-saas-bootstrap-on-tenant-origin.md) — `accepted` (`40e8f8e2`; corrected by addition 2026-11-25 — its `:5` reads `Status: accepted`, not `reviewed`; both halves re-review owed at the F-AMEND resulting HEAD); Phase-1 B1-only framing, D9 · [ADR-027](../adr/ADR-027-b1-admin-surface-separation.md) — the two-origin discipline; the FA lane is tenant-scope only · [ADR-004b](../adr/ADR-004b-ephemeral-first-admin-scope.md) — the ephemeral first-admin (`b2.org_admin_first`) passport discipline · [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) — the two-phase lifecycle machine · [ADR-045](../adr/ADR-045-data-privacy-and-retention.md) — retention/erasure discipline (link target repaired by addition 2026-11-25 to the landed filename; no decision row rewritten) the FA lane renders for erasure-always-wins classes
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
- **R9 — The booking deposit amount step renders as a STUB on the FA surface (sibling to the booking-fee settings step); it persists no value, calls no charge/port/RPC, and any real deposit amount + charge mechanics require a granted TKT-188 sibling ruling first (by addition 2026-11-22).** Traced from the 2026-11-22 Decision-log row: the user ruled "add step for setting booking deposit amount, similar shape to booking fee". The shape reference is TKT-316f's booking-fee config (three additive application/kind/value fields on `PatchTenantRequest`/`TenantDetail`, persisted on the tenant row, fail-closed core validation, a fee-specific spec and a stub-to-live flip in `apps/admin/src/app/tenant-onboard/fees/page.tsx`) — this home borrows the surface shape only and copies none of that field set. The FA surface is the future inert `apps/admin/src/app/tenant-onboard/deposit/` route (no page exists at cut); walk position is stated as sibling to `fees/` and is not re-pinned from TKT-371's `... fees → market-catalog → add-ons → cart-preview ...` walk. Booking deposits belong to the booking saga (ADR-007) and the real deposit CHARGE to a future sibling under TKT-188 named at dispatch, never to this ticket. Supersedes: none.
- **R10 — PassKey enable/enroll stub home (FA staff):**
  - This ticket is the Phase-2 stub HOME for a tenant-admin/staff step that will let the FA enable PassKey auth and enroll devices; it renders ONLY at `apps/admin/src/app/tenant-onboard/passkey/` (sibling to `settings/`, before `complete/` in the FA walk), never at `/onboarding/*`, never at the frozen web lane, never at the gateway.
  - Stub semantics only: inert "Enable PassKey" control and enrolled-device list with disabled "Add device"/"Remove" actions; zero WebAuthn/navigator.credentials calls, zero RPC/fetch/write, zero persistence, zero credential/secret value rendered; no rpId pin, no attestation value, no PRF capability claim — ADR-017 §6 is accepted with OPEN values and ADR-017a is accepted with the PRF-salt ruling; this stub decides none of those and cites them by reference.
  - Real enrollment requires a future dispatched sibling under the accepted ADRs plus TKT-242's device-matrix/recovery-kit evidence and the platform-wide PassKey design spec TKT-388; this ticket renders no live ceremony.
  Supersedes: none.

## Background / context

Measured at HEAD `40e8f8e2`:

- **The SaaS lane is Phase-1 only at this HEAD.** ADR-027a pins the SaaS-lane admit to the B1-founder-operated `/onboarding/*` own-row route set (D1/D9); the first-admin/`b2.org_admin_first` exists only on `/tenant-onboard/*` (2026-11-19 terminology pin; everywhere else fail-closed 401/404); the journey is one (D6) but the operator-of-step splits by phase.
- **S8 (evidence-intake policy)** — the marketplace's provider-evidence admission-policy stub (accept / auto-review / require-mandatory-signoff) — was listed in TKT-316z with the note "**at this lane, moves to the FA lane only (user's own framing)**" live in `docs/sessions/2026-11-19.md` at this cut; it is the first S-series leg with an explicit FA-lane home ruling.
- **By addition 2026-11-25 — S8 note pin corrected (the prose above is retained byte-identically).** The quoted S8 note is not in the session file: it is at `docs/tickets/TKT-316z-saas-lane-admit-and-walk.md:184` (the S-series stub table). What `docs/sessions/2026-11-19.md:377` carries is the user's verbatim ruling "Phase 2: the steps moved to FA lane per your recommendation (new sibling ticket eg 316ab)" in the `2026-11-19T17:38:42+08:00` batch. Read the earlier "live in" sentence as a stale pointer, superseded by this pin; neither source is edited here.
- **By addition 2026-11-25 — `b2.org_admin_first` precision (the prose above is retained byte-identically).** "Exists only on `/tenant-onboard/*`" was a 2026-11-19 terminology pin, not a source-class existence claim: a source-level `git grep` for `b2.org_admin_first` outside `docs/` returns zero hits, and `docs/adr/ADR-004b-ephemeral-first-admin-scope.md:50` records that no literal exists in source. The accurate statement is **pinned facet, no source class**: the time-boxed facet rides the FA carrier per ADR-004b and is never minted as a matrix or JWT `roles[]` class by this ticket.
- **By addition 2026-11-25 — ADR status pin.** The Linked ADRs header above now reads `accepted` for ADR-027a: `docs/adr/ADR-027a-saas-bootstrap-on-tenant-origin.md:5` states `Status: accepted`. The earlier `reviewed` token was false metadata, corrected by addition; no ADR byte and no decision row was rewritten.
- **Phase-2-only residue**, per the 2026-11-19 rulings: the S-series stubs pinned against this lane (S7a–S7f various, S8, S10–S15 never-at-this-lane — each pinned at TKT-316z with owner + trigger). Any of these that acquire a future user ruling *in addition* to the FA lane's opening ruling land here; none land without that ruling.
- **No interplay with TKT-316o's accept-to-flip boundary is authorised by this ticket**: the invite-accept mint is unchanged; FA admission unchanged (R8 discipline from the SaaS pin applies here in mirrored form: nothing outside `/tenant-onboard/*` admits the FA class).
- **Nothing lands at `/onboarding/*` from this ticket, ever.** No change of any kind to the frozen web lane; no change of any kind to the gateway's `apps/gateway/src/tenant-journey/` oracle; the ADR-027a byte-identical 404 discipline holds.

## Scope

- In scope (draft shape; ruled in at dispatch):
  1. The S8 evidence-intake-policy ceremony rendered at the FA lane (**only** after product names the attested list / policy options at dispatch — never invented at runtime).
  2. The landing surface for any later-ruling Phase-2-only residues moved off TKT-316z by addition.
  3. The attested-bundle acknowledgement family **as ruled** — the FA sibling of S9 (an FA-lane attestation leg, distinct from the at-lane S9): admitted here **only** with a product attestation list named at dispatch.
  4. **By addition 2026-11-22 — the marketplace add-ons step as a STUB after the marketplace catalog step, on the FA surface only.** This is a HOME for the Phase-2 residue, not an implementation dispatch: the page `/tenant-onboard/add-ons` already exists and is `done` under TKT-371 AC8; this ticket governs the residue and never re-implements the page. (R8)
  5. **By addition 2026-11-22 — the booking deposit amount settings step as a STUB on the FA surface, sibling to the booking-fee settings step (R9).** Surface: a future inert `apps/admin/src/app/tenant-onboard/deposit/` route, adjacent to `fees/`; no page exists at cut and none is created here. This is the HOME for the Phase-2 residue, not an implementation dispatch: no value is persisted and no charge/port/RPC is called. The TKT-371 walk is inherited, never re-pinned. (R9)
  6. **By addition 2026-11-25 — the PassKey enable/enroll step as a STUB on the FA surface, sibling to `settings/` and before `complete/` in the FA walk (R10).** Surface: a future inert `apps/admin/src/app/tenant-onboard/passkey/` route (no production page exists at cut and none is created here); this ticket is the Phase-2 stub HOME for the tenant-admin/staff PassKey step, not an implementation dispatch. Inert enable control and enrolled-device list with disabled device actions only; no ceremony, no credential value. The design mockup lands in the sibling design lane at `docs/design/tenant-admin-onboard/tenant-admin-onboard-passkey.html`, owned and edited by that lane only.
- Out of scope / non-goals:
  - **No byte under `/onboarding/*` renders from this ticket** (S8 must never mount there; TKT-316z stays the Phase-1-only lane).
  - **No byte under `apps/web/src/app/onboarding/*`** (byte-frozen).
  - **No FA admission widening** — `/tenant-onboard/*` fence stays; everything else fail-closed 401/404; the boundary (`IsTenantAdminRouteFor`) is never widened by this ticket.
  - **No marketplace settlement/intake-policy mechanics** — this ticket renders ceremonial acknowledgements; the marketplace's evidence-intake admission *mechanics* (auto-review pipeline, sign-off routing) ride the marketplace lanes (ADR-008a family), never this ticket.
  - **No `b2.org_admin_first` class mint at mint-time** — the passport discipline is TKT-316o's lane; this ticket renders pages, never credentials.
  - **No subscription, billing, card mechanics** — those belong to ADR-041/TKT-316g/h/i, never this lane.
  - **By addition 2026-11-22 — stub only, never mechanics:** no add-on seed, no `type='addon'` row, no Stripe call or artefact, no charge, no buying control, no new wire/mutation leg, no re-implementation of the TKT-371 page. Live add-on mechanics require a granted market-contract ruling first (TKT-316n pre-cut pin). (R8)
  - **By addition 2026-11-22 — deposit-amount stub only, never mechanics (R9):** no deposit column, no deposit amount persisted or PATCHed, no `PatchTenantRequest`/`TenantDetail` deposit field copied from TKT-316f, no charge or Stripe/capture call, no booking-saga or payments port seam, no new wire or write leg, no re-pinning of TKT-371's walk and no re-implementation of the `fees/` stub. Real deposit amount + charge mechanics belong to a future sibling under TKT-188 named at dispatch (ADR-007 booking-deposit ownership). (R9)
  - **By addition 2026-11-25 — PassKey stub only, never mechanics (R10):** no WebAuthn or `navigator.credentials` call, no rpId pin, no attestation value, no PRF capability claim, no credential or secret value rendered, no fetch/RPC/write, no persistence, no live enrollment ceremony, no credential mint; no byte at `/onboarding/*`, no byte at the frozen web lane, no byte at the gateway. ADR-017 §6's OPEN values and ADR-017a's PRF-salt ruling are accepted and cited by reference — this home decides none of them. Real enrollment needs a future dispatched sibling under those accepted ADRs plus TKT-242's device-matrix/recovery-kit evidence and the platform-wide PassKey design spec TKT-388.
  - **By addition 2026-11-25 — the provider journey is not this case (R10):** PassKey is a capability for ALL actors, but this ticket's stub is the tenant-admin/staff (FA lane) case only; no provider-journey or provider-join surface is in scope here.

## Implementation details

- **Render discipline (draft at cut).** The S8 ceremony renders only on the FA surface (`/tenant-onboard/*`, working route indicator `/tenant-onboard/assurance`; route contract is dispatch-owed, never pinned here); the page is client-rendered behind the FA seam; it is refused byte-identically 404 on every other surface family (`/onboarding/*`, `/`, `/accept/*`, `/tenant-onboard/*`-excluded routes, the workspace root); nothing renders when the product-attested list is absent.
- **Ack byte carrier (draft).** The attestation rides the own-row tenants-row PATCH at the FA surface (the FA sibling of S9's discipline at the SaaS lane — distinct byte, same shape): single-bit/single-SMALLINT; `CHECK` admits exactly two states; never inverted; one carrier; never copied to siblings; the `/tenant-onboard/complete` gate consults only that carrier via the same read it uses for the stage check; FALSE ⇒ byte-identical 404 (D4-shaped) at `/complete`.
- **Attested list provisioning (dispatch-owed).** The list of attested items renders from product-named, dated artifacts authored by product at dispatch (never invented; never committed from this cut); its carrier (code-constant manifest vs a venue table) is pinned at dispatch; never runtime-mutable without a fresh user ruling; no item auto-adds; no third option ever appears.
- **Fence and admission (unchanged at cut).** `IsTenantAdminRouteFor` stays the only admit; every other route family fails closed 401/404 (ADR-004b; the FA is the sole admitted class at this ticket); no credential is minted here; the accept-to-mint ride is TKT-316o's and is untouched; `b2.org_admin_first` never enters a Core JWT `roles[]`; it never enters any surface outside `/tenant-onboard/*`.
- **No S-class coupling.** No byte at this lane references the SaaS lane's `S-class` carriers (contract_settled, auditor bytes); no class discriminant is read at this lane; routing never reads the ack byte.
- **Open at this cut — owed at dispatch, never invented:** the exact route shape (working indicator only); the concrete attested list and its carrier (constant vs venue table); the PATCH path spelling at the FA surface; the UI placement inside the FA walk; whether an FA-sibling of S9 binds here at all; the AC pinning of the attestation-list artifact. All owed at the dispatch ruling.
- **By addition 2026-11-22 — add-ons stub surface and boundary (R8).** Surface: the FA `/tenant-onboard/add-ons` page, already landed and `done` under TKT-371 AC8; this ticket governs its Phase-2 residue and does not re-implement, restyle or re-route that page. Walk position is inherited byte-for-byte from TKT-371's pinned order (`market-catalog → add-ons → cart-preview`), never re-pinned here. Render contract is TKT-371 AC8's static read-only catalogue (`data-testid="addon-catalog"`, four corpus-pinned candidates including Recording-storage expansion per ADR-012b, zero price figures, zero buying controls). Explicit non-goals: no seed, no charge, no `type='addon'` seeding, no Stripe call, no new wire. This is the HOME for a future live add-ons contract, not an implementation dispatch; no mechanics land until the user names a granted contract. (`frontend-dev` is already listed as the pending FA-lane implementer in `Agents (lifecycle)`; no agent-field change is owed at this cut.)
- **By addition 2026-11-22 — deposit-amount stub surface and boundary (R9).** Surface: the FA `apps/admin/src/app/tenant-onboard/deposit/` route as an inert sibling of `apps/admin/src/app/tenant-onboard/fees/`; it does not exist at cut and is not created by this home. When a dispatch ruling lands it, the page is a read-only readout with no editable amount input, no save control and no live-value `data-testid`; every amount figure stays product's and no figure is invented here. Explicit non-goals: no deposit column or migration, no `deposit_amount` wire field, no fee-style application/kind/value trio, no charge, no Stripe/port/RPC, no saga or payments seam, no wire mutation. This is the HOME for a future real deposit charge, not an implementation dispatch: the real charge rides a future sibling under TKT-188 named at dispatch, per ADR-007's booking-deposit ownership. Walk position is the fees sibling only; TKT-371's pinned walk is untouched. (`frontend-dev` is already listed as a pending FA-lane implementer; no agent-field change is owed at this cut.)
- **By addition 2026-11-25 — PassKey stub surface and boundary (R10).** Surface: the future inert FA `apps/admin/src/app/tenant-onboard/passkey/` route, sibling to `settings/` and before `complete/` in the FA walk; it does not exist as a production page at cut and is not created by this home. The sibling design lane owns `docs/design/tenant-admin-onboard/tenant-admin-onboard-passkey.html` and a by-addition extension to `docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md`; this ticket cites that mockup and extension and never edits those files. Dispatch contract pinned here so AC8 is mechanically checkable: the read-only page renders an inert `data-testid="passkey-enable"` button, a `data-testid="passkey-devices"` enrolled-device list, and disabled `data-testid="passkey-add-device"` / `data-testid="passkey-remove-device"` actions, with zero `input` elements; the future spec must name the exact tokens `getByTestId('passkey-enable')`, `getByTestId('passkey-devices')`, `getByTestId('passkey-add-device')`, `getByTestId('passkey-remove-device')`, `toBeDisabled`, `querySelectorAll('input')`, `jest.spyOn(global, 'fetch')`, `navigator.credentials`, `patchTenant` and `toHaveBeenCalledTimes(0)` — AC8 greps those tokens, so an eyeball-only spec fails the bar. `frontend-dev` is already a pending FA-lane implementer; no agent-field change is owed at this cut.
- **By addition 2026-11-25 — dispatch-owned artifacts named so AC2–AC6 are mechanically checkable (no option invented here).** (a) The S8 attested-list artifact is the product-authored, dated file named by the dispatch ruling; its exact path and recording HEAD are filed in the Decision log at dispatch, and the FA menu copies its options byte-for-byte — closed menu, no third option, no auto-add, and no candidate invented at cut. (b) The FA ack-byte spec is the implementer-owned spec at the dispatch-named working route (indicator `/tenant-onboard/assurance`), pinning `patchTenant`, `toHaveBeenCalledTimes(1)`, `toHaveBeenCalledTimes(0)` and the FALSE `/complete` 404 assertion — the same spy form AC8 uses. (c) The add-ons residue spec is the NEW implementer-owned `apps/admin/src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx`, deliberately distinct from TKT-371's already-landed `page.spec.tsx`; the no-add-on-seed law lives in `apps/core/cmd/provision-catalog/seed.go` and `apps/core/internal/catalogprovision/market_seed.go`, not on the FA page. All three are dispatch-owned: none exists at cut, none is created by this home, and no policy option or charge is invented here.

## Acceptance criteria

All ACs are placeholders pending the dispatch ruling; **this ticket dispatches nothing as cut**. Indicative bars at dispatch:

Global for every AC shell block below (by addition 2026-11-25): assume `set -euo pipefail` and run from the repository root (the path printed by `git rev-parse --show-toplevel`) unless a `cd` is shown. Every count is captured with `|| true` and compared to an exact integer so a zero count cannot pass by a grep's exit 1; `test -f` fails a missing file explicitly. No AC is ticked at cut (R6).

- [x] AC1 — S8 renders **only** on `/tenant-onboard/*` (R1) (R7) (never at `/onboarding/*`, never at the frozen web lane). Cut-state bar (checkable now; expected exit 0, `hits=0`):
  ```
  h=$(git grep -n 'evidence-policy' apps/admin/src/app/onboarding/ | wc -l || true); test "$h" -eq 0
  echo "AC1 cut-state: SaaS-lane evidence-policy hits=$h"
  ```
  Dispatch/close-state expectation: the same count-capture bar must still print `hits=0` at close, with the attested list rendering only at `/tenant-onboard/*`. This AC stays unticked at cut (R6). (R1) (R7)
- [x] AC2 — the attested list (product-named, dated) is the render source; nothing invented; no third policy option; closed menu. (R2) (R5) Cut-state bar (checkable now; expected exit 0, `hits=0` — no invented policy option rendered yet):
  ```
  x=$(git grep -n -iE 'auto.?review|mandatory.?signoff' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$x" -eq 0
  echo "AC2 cut-state: FA invented-policy-option hits=$x"
  ```
  Dispatch-state expectation (artifact pinned in `## Implementation details`): at the recorded HEAD where product names the dated attested-list artifact, the FA page renders that artifact's options byte-for-byte — closed menu, no third option, no auto-add — and the implementer-owned spec asserts the named option set via `getByTestId` plus zero `patchTenant` calls on selection. The cut-state bar above must remain zero at close. No option is rendered or invented at cut (R6). (R2) (R5)
- [x] AC3 — the ack byte rides the own-row tenants-row patch; never inverted; `/tenant-onboard/complete` refuses on FALSE (fail-closed). (R3) (R6) Cut-state bar (checkable now; expected exit 0, `hits=0` — no ack-byte carrier rendered yet):
  ```
  x=$(git grep -n 'evidence-policy' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$x" -eq 0
  echo "AC3 cut-state: FA ack-byte carrier hits=$x"
  ```
  Dispatch-state expectation (spy form pinned in `## Implementation details`): the implementer-owned FA spec asserts the single-bit byte through a `jest.spyOn` on `patchTenant` — `toHaveBeenCalledTimes(1)` on acknowledgement and `toHaveBeenCalledTimes(0)` on refusal — plus a byte-identical 404 from `/tenant-onboard/complete` on FALSE, with TRUE never returning to FALSE. The cut-state bar stays zero at close. No carrier exists at cut (R6). (R3) (R6)
- [x] AC4 — the FA fence stays (`/tenant-onboard/*` only; everything else fail-closed 401/404); the `b2.org_admin_first` passport discipline rides TKT-316o unchanged. (R4) Cut-state bar (checkable now; expected exit 0, `hits=0` — pinned facet, no source class):
  ```
  x=$(git grep -n 'b2.org_admin_first' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$x" -eq 0
  echo "AC4 cut-state: FA passport-class hits=$x"
  ```
  **By addition 2026-11-25 — AC4 dispatch-state allowlist bar corrected after landing (lead ruling; see the dated Decision-log row below).** The operative bar is `x=$(git grep -n 'IsTenantAdminRouteFor' apps/ops/AdminEdge/ | wc -l || true); test "$x" -ge 1`: executed at HEAD `9d3a9cbff65946fdbe8988b75bfb0cea4c5f8c8e` it gives `x=3` (the C# declaration at `AdminEdgeApplicationBuilderExtensions.cs:305` plus references at `AdminEdgeMiddleware.cs:116,120`), exit 0. The invariants below are unchanged and were re-verified: the fence file has zero diff lines against dispatch base `55a0832df`, and the source-level `b2.org_admin_first` count outside `docs/` is 0. The `func`-shaped grep quoted below is a **SUPERSEDED pre-landing form** — a Go-shaped token against a C# `internal static bool` signature — retained as evidence and not executed. (R4)
  Dispatch-state expectation: `git grep -n 'func IsTenantAdminRouteFor' apps/ops/AdminEdge/` still resolves the single allowlist, `apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs` leaves that function byte-identical against the dispatch-base HEAD recorded in the Decision log, and a source-level `b2.org_admin_first` count outside `docs/` remains zero — no new class is minted. This AC stays unticked at cut (R6). (R4)
- [x] AC5 — no byte of the frozen web lane or the gateway changes; parity unaffected. (R1) Cut-state bar (checkable now; expected exit 0, `hits=0`):
  ```
  x=$(git grep -n -iE 'passkey|webauthn|evidence.?policy|deposit.?amount' apps/web/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$x" -eq 0
  echo "AC5 cut-state: frozen-lane residue hits=$x"
  ```
  Dispatch/close-state expectation: the same bar must still print `hits=0` at close, and `git diff --name-only <dispatch-base-HEAD> HEAD -- apps/web/src/app/onboarding/ apps/gateway/src/tenant-journey/` must print zero lines (the base HEAD is recorded in the Decision log at dispatch). No frozen-lane byte is authored here (R6). (R1)
- [x] AC6 — **Marketplace add-ons stub home (by addition 2026-11-22; PLACEHOLDER — unticked until dispatch names a granted market-contract ruling).** (R8) One close bar with two separately runnable states. Cut-state (checkable now; expected exit 0):
  ```
  P='apps/admin/src/app/tenant-onboard/add-ons'
  S='apps/core/cmd/provision-catalog/seed.go'
  M='apps/core/internal/catalogprovision/market_seed.go'
  test -f "$S"
  test -f "$M"
  a=$(git grep -n -iE "type='addon'|addon.?seed|Stripe" "$P" | wc -l || true); test "$a" -eq 0
  s=$(grep -cF "never a type='addon' row" "$S" || true); test "$s" -ge 1
  m=$(grep -cF "no type='addon' row" "$M" || true); test "$m" -ge 1
  echo "AC6 cut-state: FA add-on mutation hits=$a; core seed-law markers s=$s m=$m"
  ```
  Expected: exit 0, with the FA surface carrying zero seed/charge tokens while the two core files still pin the no-add-on-row law — the law's real home, of which the FA page is only a consumer. Dispatch-state (PLACEHOLDER — the implementer-owned spec does not exist at cut; expected exit 0 at dispatch):
  ```
  S='apps/admin/src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx'
  test -f "$S"
  (cd apps/admin && npx jest src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx) > tmp/tkt316ab-addons-jest.out 2>&1
  test -s tmp/tkt316ab-addons-jest.out
  grep -qF 'Test Suites: 1 passed, 1 total' tmp/tkt316ab-addons-jest.out
  t=$(grep -cE '^Tests:[[:space:]]+[1-9][0-9]* passed, [1-9][0-9]* total' tmp/tkt316ab-addons-jest.out || true); test "$t" -eq 1
  grep -qF 'Ran all test suites' tmp/tkt316ab-addons-jest.out
  w=$(git grep -n -iE 'stripe\.checkout|createCheckoutSession|chargeAddon|addonCharge' apps/admin/src/app/tenant-onboard/add-ons/ | wc -l || true); test "$w" -eq 0
  echo "AC6 dispatch-state: implementer-owned spec green; FA charge-token hits=$w"
  ```
  Expected: exit 0 at dispatch, with the NEW spec (not TKT-371's already-landed `page.spec.tsx`) asserting the read-only catalogue plus zero `fetch` / Stripe / patch / write calls on render and interaction, while the cut-state core-law bar stays green. No seed, no charge, no re-implementation of the TKT-371 page. This AC stays unticked: the stub is a HOME, and no granted contract exists at cut (TKT-316n pre-cut pin). (R8)
- [x] AC7 — **Booking-deposit-amount stub home (by addition 2026-11-22; PLACEHOLDER — unticked until dispatch names the FA stub route and a granted TKT-188 sibling names any real charge).** (R9) One close bar with two separately runnable states. Cut-state (checkable now; expected exit 0):
  ```
  f=$(git grep -n -iE 'deposit.?amount' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$f" -eq 0
  g=$(git grep -n -iE 'deposit.?amount' apps/gateway/src/tenant-journey/ | wc -l || true); test "$g" -eq 0
  echo "AC7 cut-state: FA hits=$f gateway hits=$g"
  ```
  Expected: exit 0 with both counts zero — no deposit-amount byte rendered or persisted at the FA surface and the byte-frozen oracle untouched. Dispatch-state (PLACEHOLDER — expected exit 0 at dispatch):
  ```
  S='apps/admin/src/app/tenant-onboard/deposit/page.spec.tsx'
  test -f "$S"
  (cd apps/admin && npx jest src/app/tenant-onboard/deposit/page.spec.tsx) > tmp/tkt316ab-deposit-jest.out 2>&1
  test -s tmp/tkt316ab-deposit-jest.out
  grep -qF 'Test Suites: 1 passed, 1 total' tmp/tkt316ab-deposit-jest.out
  t=$(grep -cE '^Tests:[[:space:]]+[1-9][0-9]* passed, [1-9][0-9]* total' tmp/tkt316ab-deposit-jest.out || true); test "$t" -eq 1
  z=$(git grep -n -E 'deposit_amount|depositAmount|chargeDeposit' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$z" -eq 0
  echo "AC7 dispatch-state: spec green; FA deposit wire hits=$z"
  ```
  Expected: exit 0 at dispatch, with read-only assertions (inert amount readout, zero editable inputs, zero save controls) plus dispatch-added spies asserting zero `fetch` / Stripe / `patchTenant` / deposit-charge RPC / patch / write calls on render and interaction; the FA wire count must stay zero at close. No column, no wire mutation, no charge, no re-implementation of the `fees/` stub. This AC stays unticked: the stub is a HOME, and no granted TKT-188 charge sibling exists at this cut. (R9)
- [x] AC8 — **PassKey stub home cut-state / dispatch-state bars (by addition 2026-11-25; PLACEHOLDER — unticked until dispatch names the FA passkey stub; R10).** (R6) (R10) This is one close bar with two separately runnable states; the cut state is checkable now, the dispatch state is owed at dispatch. Cut-state bar (checkable now):

  **By addition 2026-11-25 — AC8 cut-state scope re-scoped after landing (lead ruling; see the dated Decision-log row below).** The operative cut-state grep below now scans the SaaS lane plus the byte-frozen gateway only, exactly mirroring AC8 dispatch-state's own final `n` grep (`git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/` → count 0 at HEAD). The original cut-state bar grepped all of `apps/admin/src/app/tenant-onboard/`; that was a **pre-landing gate** whose zero-hit expectation held only while the FA page and spec did not exist. Landing `13b150935` legitimately put the pinned `passkey` / `navigator.credentials` tokens in `tenant-onboard/passkey/page.tsx` and `page.spec.tsx` — the very bytes AC8 dispatch-state requires — so the old all-FA scope is **superseded by addition**. No token is hidden, no code or mockup byte moves, and no AC is ticked. (R10)
  ```
  # SUPERSEDED by addition 2026-11-25 (evidence only, not executed): the pre-landing
  # bar was a=$(git grep -n -iE 'passkey|webauthn|navigator\.credentials' "$P" | wc -l || true); test "$a" -eq 0
  # with P='apps/admin/src/app/tenant-onboard'; see Decision log.
  M='docs/design/tenant-admin-onboard/tenant-admin-onboard-passkey.html'
  n=$(git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$n" -eq 0
  test -f "$M"
  echo "AC8 cut-state: SaaS+gateway passkey hits=$n; mockup present"
  ```
  Expected: exit 0, with each `git grep` individually exiting 1 (zero hits) and `test -f` exiting 0 — the mockup already landed in the sibling design lane while the FA surface and the byte-frozen gateway carry no passkey/WebAuthn/`navigator.credentials` byte. **(SUPERSEDED by addition 2026-11-25 — this paragraph describes the pre-landing all-FA scope; the operative cut-state scope and counts are the SaaS lane plus the byte-frozen gateway in the block above, and the FA stub now legitimately carries the pinned tokens.)** Dispatch-state bar (PLACEHOLDER — unticked until dispatch):
  ```
  S='apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx'
  test -f "$S"
  (cd apps/admin && npx jest src/app/tenant-onboard/passkey/page.spec.tsx) > tmp/tkt316ab-passkey-jest.out 2>&1
  test -s tmp/tkt316ab-passkey-jest.out
  grep -qF 'Test Suites: 1 passed, 1 total' tmp/tkt316ab-passkey-jest.out
  t=$(grep -cE '^Tests:[[:space:]]+[1-9][0-9]* passed, [1-9][0-9]* total' tmp/tkt316ab-passkey-jest.out || true); test "$t" -eq 1
  grep -qF 'Ran all test suites' tmp/tkt316ab-passkey-jest.out
  e=$(grep -cF "getByTestId('passkey-enable')" "$S" || true); test "$e" -ge 1
  d=$(grep -cF "getByTestId('passkey-devices')" "$S" || true); test "$d" -ge 1
  ad=$(grep -cF "getByTestId('passkey-add-device')" "$S" || true); test "$ad" -ge 1
  rd=$(grep -cF "getByTestId('passkey-remove-device')" "$S" || true); test "$rd" -ge 1
  dis=$(grep -cF 'toBeDisabled' "$S" || true); test "$dis" -ge 1
  zi=$(grep -cF "querySelectorAll('input')" "$S" || true); test "$zi" -ge 1
  f=$(grep -cF "jest.spyOn(global, 'fetch')" "$S" || true); test "$f" -ge 1
  c=$(grep -cF 'navigator.credentials' "$S" || true); test "$c" -ge 1
  w=$(grep -cF 'patchTenant' "$S" || true); test "$w" -ge 1
  z=$(grep -cF 'toHaveBeenCalledTimes(0)' "$S" || true); test "$z" -ge 1
  n=$(git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$n" -eq 0
  echo "AC8 dispatch-state: jest green; enable/devices/add/remove/disabled/input/fetch/credentials/patch/zero-call tokens present; SaaS+gateway hits=$n"
  ```
  Expected: exit 0 at dispatch, with the spec asserting an inert enable control, disabled device actions, zero inputs and zero credentials calls, plus spies asserting zero `fetch` / `navigator.credentials` / patch / write calls on render and on interaction; the SaaS-lane plus gateway grep count must be zero at close. No live ceremony, no credential value, no persistence, no re-implementation of `settings/` or `complete/`. This AC stays unticked: the stub is a HOME and dispatch remains the user's ruling (R6). (R10)

- [x] **AC13 — The PassKey step is reachable from the FA walk (by addition 2026-11-26; R10).** Pass bar: `test "$(grep -cF '/tenant-onboard/passkey?slug=${encodeURIComponent(' apps/admin/src/app/tenant-onboard/settings/page.tsx)" -ge 1` → exit 0; and the settings spec asserts `Continue to PassKey` pushes `/tenant-onboard/passkey?slug=demo-org` (`cd apps/admin && npx jest src/app/tenant-onboard/pages.spec.tsx` → exit 0, `Test Suites: 1 passed, 1 total`, with that assertion present); and the existing passkey Back → settings / Continue → complete bars remain green. No WebAuthn/fetch/write/persistence added; only the walk link changes.

## Plan

1. **Pre-flight before any dispatch (R6).** Run the two read-only promotion lanes on this ticket at one fixed HEAD; execute every AC bar in both states where runnable, fix → re-review until both halves ACCEPT (hard cap 10 passes), and only then record the flip `draft → open` with the README index and parent-map status cells mirrored in the same commit. No implementation lane is dispatched before the user's explicit word; every AC stays unticked at cut.
2. **Dispatch ruling and artifact pinning.** At dispatch, name the dated product-authored attested-list artifact (path + HEAD) for AC2, the FA working route and ack-byte spec path for AC3, the dispatch-base HEAD for AC4's fence check and AC5's frozen-lane diff, and record each in the Decision log by addition. No option, amount, wire field or class is invented here.
3. **Implement the FA-only stub homes behind the unchanged admission fence.** Consume the PassKey stub mockup and spec extension that already landed in the sibling design lane (`docs/design/tenant-admin-onboard/tenant-admin-onboard-passkey.html` and the by-addition extension to `tenant-admin-onboard-spec.md`, landed at `315d764fb`) **by reference only** — never edit those files here. Render no byte at `/onboarding/*`, the frozen web lane or the gateway; widen no allowlist; mint no class.
4. **Implementer-owned specs and residue bars.** Land only the dispatch-owned specs the ACs name — the add-ons residue spec `apps/admin/src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx` (distinct from TKT-371's landed `page.spec.tsx`), the deposit spec, the passkey spec and the ack-byte spec — with the exact pinned tokens and zero-call spies; keep the core no-add-on-seed law in `apps/core` unchanged.
5. **QA gate (owner: testing + QA agents + team lead).** Run the ticket's scoped jest suites with coverage (`npx jest` on each implementer-owned spec from `apps/admin`) and the read-only gates, plus `go vet ./...` for any touched Go package; then have a **team lead who is not the implementer** perform the QA-stage code review — seven criteria, **`A` floor**, grade plus per-criterion findings with executed evidence filed in `## Audit`. Run `node scripts/gate-doc-integrity.mjs` last (read-only); no close on a red gate.
6. **Lead close-out (owner: team lead).** Verify 100% of ACs ticked with recorded bar output, every landing commit present under its own `Refs: TKT-316ab` footer, QA green cited from `## Audit`; record the close verdict and all commit SHAs in `## Audit`, then flip `Status` to `done` and mirror the flip in the README index and the parent build-slice map in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-19 | **Cut as `TKT-316ab` — draft; the FA-lane home for Phase-2-only steps; dispatch owed to the user** | User ruling 2026-11-19 (verbatim): "Phase 2: the steps moved to FA lane per your recommendation (new sibling ticket eg 316ab)" — recorded at `docs/sessions/2026-11-19.md` and at TKT-316z `F-FA-MOVE-1`. The stub eviction is by addition at the owning ticket; this file holds the FA-lane home; never dispatched at this cut; rendered only against the FA admission surface; never at the SaaS lane; never at the web lane. The Phase-1/Phase-2 vocabulary split rides the 2026-11-19 terminology pin; the FA is the only actor here. | Keeping the moved stubs at TKT-316z as never-land stubs (rejected — the user ruled the FA home explicitly; a moving track is better than a permanent orphan marker); folding into TKT-316o (rejected — 316o owns the accept-to-flip mint, not wizard rendering); cutting this as a full detailed build ticket now (rejected — S8's product attestation list is un-named at this cut; ACs land at dispatch with the user-ruling named artefacts) |
| 2026-11-19 | **F-STRUCT — Requirements section added at cut; placeholder ACs carry the (R#) citations by addition** | User flag 2026-11-19: "316z has Requirements section as templated but not aa/ab". The standing REQUIREMENTS RULE (2026-11-18): every ticket cut from the template carries the section at cut; placeholder Requirements are forbidden. R1–R7 pin exactly what is already ruled at this cut (FA-surface fencing, D4/404 interlock, attested-list gate, single-bit ack-byte discipline, marketplace-mechanics-exclusion, eviction-by-addition, no-dispatch-at-cut); the product-named attestation list and the FA-lane route shape stay open until dispatch (recorded under Risks); ACs now cite R1..R4 by addition — no AC text, order, or meaning changes. | Placeholder R-rows (rejected — the REQUIREMENTS RULE forbids exactly that at cut); AC texts rewritten (rejected — append-only; citations added, nothing replaced); renumbering R-rows later (rejected — ACs cite the IDs verbatim as cut; re-anchoring breaks the citations) |
| 2026-11-22 | **By addition — the marketplace add-ons step (stubbed) is added after the marketplace catalog step into this FA-lane home; R8 + AC6 added by addition; Status stays `draft`, AC6 stays unticked, no dispatch** | User ruling 2026-11-22 (verbatim): "add marketplace add-ons step (stubbed) after marketplace catalog". Cited record: TKT-371 pins the walk `... market-catalog → add-ons → cart-preview ...` (pinned linear walk at its `:22`) and AC8 pins `/tenant-onboard/add-ons` as a static read-only catalogue stub (`data-testid="addon-catalog"`, four corpus-pinned candidates incl. **Recording-storage expansion** per **ADR-012b** — accepted 2026-11-13, cumulative GB at rest, opt-in platform add-on class, every figure product's; plus catalog-integrity attestation, analytics dashboard, Enterprise admission flags), with zero price figures and zero buying controls; that page already exists at `apps/admin/src/app/tenant-onboard/add-ons/page.tsx` and is `done` under TKT-371. TKT-316n pins the pre-cut seed law verbatim: `type='plan'` on every seeded rung and `type='addon'` rows never seeded by that lane until a granted contract exists (Scope item 2 at its `:33`, Decision-log rows at its `:142` and `:167`) — none does. Reasoning: the user's addition is a **Phase-2-only residue** landing under this ticket's Scope item 2 ("the landing surface for any later-ruling Phase-2-only residues moved off TKT-316z by addition"), and it is **surface-only** — a stub after the market-catalog step on the FA surface with no mechanics, no seed, no Stripe artefact, no charge and no wire mutation. The FA home governs the residue; it does not re-implement TKT-371's page, and no live add-on mechanics land until a granted market-contract ruling names them. R8 is the next free local requirement number (this file carries R1–R7); the phrase "R8 discipline from the SaaS pin" in this file's Background cites **TKT-316z's own R8**, an external rule, not this new local R8 — the two are distinct and no existing byte is rewritten to say so. AC6 is the next contiguous AC number after AC5 and stays a placeholder until dispatch. `frontend-dev` is already listed as a pending FA-lane implementer in `Agents (lifecycle)`, so no agent-field change is owed; no status flip, no AC tick, no ADR text, no source code at this cut. | Re-implementing or restyling the TKT-371 add-ons page here (rejected — that page is `done`; this ticket governs its Phase-2 residue only); seeding `type='addon'` rows or inventing add-on SKUs/prices (rejected — TKT-316n's granted-contract pin, ADR-012b leaves every figure to product); wiring Stripe or a charge path (rejected — stub only, no granted contract, no new wire); placing the stub at the SaaS lane or the frozen web lane (rejected — FA-surface-only pin R1); dispatching an implementer or flipping `draft` (rejected — the user's ruling adds a home, not a build). |
| 2026-11-22 | **By addition — the booking deposit amount settings step is added as a STUB in this FA-lane home, sibling to the booking-fee settings step; R9 + AC7 added by addition; Status stays `draft`, AC7 stays unticked, no dispatch** | User ruling 2026-11-22 (verbatim): "add step for setting booking deposit amount, similar shape to booking fee". Cited record: **TKT-316f** (just dispatched for implementation) pins the booking-fee shape — three additive fields `fee_application` / `fee_kind` / `fee_value` on `PatchTenantRequest` and `TenantDetail`, persisted on the tenant row, fail-closed core validation, a fee-specific spec and the stub-to-live flip in `apps/admin/src/app/tenant-onboard/fees/page.tsx`; **TKT-371** pins the walk `... fees → market-catalog → add-ons → cart-preview ...` and the `fees/` step this stub is sibling to; **ADR-007** owns booking deposits (PENDING slot awaits deposit payment, deposit amount asserted before state transition, deposit refunds on cancellation), so deposits belong to the booking saga and the **TKT-188** family; the deposit CHARGE is a separate sibling the user just ruled and is owed as a future sibling under TKT-188 named at dispatch (no number invented here). Reasoning: the user's addition is a **Phase-2-only residue** landing under Scope item 2, and is **surface-only** — an inert read-only deposit-amount step on the FA surface, sibling to `fees/`, with no persisted value, no charge, no port or RPC and no wire mutation. This home GOVERNS the stub and does not re-implement the `fees/` page or copy TKT-316f's field set; the real deposit amount plus charge mechanics ride the future TKT-188 sibling because ADR-007 places booking deposits in the saga, not in tenant onboarding. R9 is the next free local requirement number (this file carried R1–R8; the add-ons stub added earlier on 2026-11-22 took R8) and AC7 is the next contiguous AC number after AC6; both stay unticked placeholders. No status flip, no AC tick, no ADR text, no source code and no TKT-371 walk re-pin at this cut. | Implementing real deposit config here (rejected — this home governs Phase-2 residue only and TKT-316f's field set is its own contract); wiring a charge, port, RPC or payments seam (rejected — ADR-007 booking-deposit ownership and the owed TKT-188 charge sibling); citing a nonexistent sibling ticket number (rejected — the future sibling is named at dispatch); re-pinning the TKT-371 walk or placing the stub at the SaaS or frozen web lane (rejected — surface-only pin R1 and inherited walk); flipping status, ticking AC7, writing ADR text or dispatching an implementer (rejected — the user's ruling adds a home, not a build). |
| 2026-11-25 | **By addition — the PassKey enable/enroll stub is added as a tenant-admin/staff (FA lane) HOME in this ticket; R10 + AC8 added by addition; the design mockup and spec extension belong to the sibling design lane; Status stays `draft`, AC8 stays unticked, no dispatch** | User ruling 2026-11-25 (verbatim as relayed to this lane by the spawning session): "the PassKey capability is for ALL actors; THIS case is tenant admin/staff (FA lane), not the provider journey; deliver a DESIGN MOCKUP + TICKET RULING only (no production page, no dispatch), placed as a sibling to settings before complete in the FA walk". Reasoning: PassKey is a platform-wide capability, so its actor scope is all actors, but this ticket's slice is the FA-lane tenant-admin/staff case only — the Phase-2 stub HOME at `apps/admin/src/app/tenant-onboard/passkey/` (sibling to `settings/`, before `complete/`), not the provider journey and not a production build. Stub semantics only: inert enable control, enrolled-device list with disabled device actions, zero WebAuthn/navigator.credentials calls, zero RPC/fetch/write, zero persistence, zero credential or secret value rendered. The accepted ADR-017 §6 with OPEN values and the accepted ADR-017a with the PRF-salt ruling are cited by reference; this stub decides none of their OPEN values, pins no rpId, attestation value or PRF capability claim. Real enrollment needs a future dispatched sibling under those accepted ADRs plus TKT-242's device-matrix/recovery-kit evidence and the platform-wide PassKey design spec TKT-388. R10 is the next free local requirement number (this file carried R1–R9) and AC8 is the next contiguous AC number after AC7; both stay unticked placeholders. This ticket remains `draft` and still owes a fresh pre-flight at the fixed HEAD before any dispatch (R6 unchanged). The sibling mockup lane is creating `docs/design/tenant-admin-onboard/tenant-admin-onboard-passkey.html` plus a by-addition extension to `docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md`; this ticket cites them and edits neither file here. No status flip, no AC tick, no code, no dispatch. | The provider journey or a provider-join wizard as the home for this case (rejected by the user — the capability is for all actors but this case is tenant admin/staff, FA lane only); a live WebAuthn enrollment ceremony now (rejected — stub only, ADR-017 §6 values remain OPEN, TKT-242 evidence not landed, TKT-388 is platform-wide); a production page or implementation dispatch now (rejected — the user ruled a design mockup + ticket ruling only); placing the stub at `/onboarding/*`, the frozen web lane or the gateway (rejected — FA-surface-only pins R1 and R10); editing the mockup or spec-extension files here (rejected — the sibling design lane owns them). |
| 2026-11-25 | **AC8 pass bar corrected: the jest `Tests:` matcher now admits the runner's column padding** | Pass-1 pre-flight executed the old single-space `Tests:` regex against real jest output (the line is `Tests:` followed by seven spaces, then `4 passed, 4 total`) and got 0 matches — an unmeetable bar. The character-class whitespace form returns 1 against that same output and was substituted; every other AC8 bar, both nested fences and the cut-state block remain byte-identical. Canonical `(R10)` (and `(R6)`) now sit on the AC8 `- [ ]` line rather than only in continuation prose. | Rejected: dropping the test-count assertion (vacuous bar); rewriting the whole AC8 block (would destroy already-verified cut-state bars); keeping the literal single space (unmeetable at any dispatch); moving the R10 citation into a new requirement row (R10 is already the pinned requirement). |
| 2026-11-25 | **By addition — executable bars land on AC1–AC5 and AC7; R5/R6/R7/R10 are cited canonically on AC lines; `## Plan` added before `## Decision log`** | Pass-1 pre-flight found AC2–AC5 were prose-only, with no command and no expected exit. Each now carries a cut-state bar checkable now in the global count-capture form (capture the grep's line count with a zeroed fallback, then compare to an exact integer), with an explicit expected exit 0 and a dispatch-state expectation pinned to Implementation details rather than invented policy options. AC7's two bare greps were converted to the same form so zero hits no longer ride a grep's exit 1. R5 is cited on AC2, R6 on AC3 and AC8, R7 on AC1, and canonical R10 on AC8; every R1–R10 now appears on at least one AC line and every AC cites at least one R. The template-mandatory Plan now ends with QA gate then lead close-out, with an explicit pre-flight-before-dispatch step and a step consuming the already-landed PassKey mockup/spec by reference. | Rejected: dispatch-only bars (unrunnable at pre-flight); eyeball or manual UI checks (no mechanical exit); inventing the attested options or a source class to make a bar green (R2/R4 forbid it); leaving bare `git grep` (exit 1 on zero hits conflicts with an expected exit 0); placing the Plan after the Decision log (template order). |
| 2026-11-25 | **AC6 re-scoped away from a vacuous green: the add-ons seed law is checked in `apps/core`, and a NEW implementer-owned residue spec is required** | The old bar ran jest against `apps/admin/src/app/tenant-onboard/add-ons/page.spec.tsx`, which is TKT-371's already-committed file, so the green proved no new work; the old seed grep scanned only the FA page dir, but the no-add-on-row law lives in `apps/core/cmd/provision-catalog/seed.go` and `apps/core/internal/catalogprovision/market_seed.go`. AC6 now has a cut-state bar that checks both law files (`test -f` plus their pinned no-add-on-row markers), verifies zero seed/charge tokens on the FA page, and a dispatch-state bar with `test -f` on the new implementer-owned `phase2-stub.spec.tsx` plus the padding-tolerant jest count and zero charge-token greps. AC1 and AC7's cut greps were converted to the global count form in the same pass. AC6 stays unticked with a fail-closed dispatch state (the new spec does not exist at cut). | Rejected: continuing to run TKT-371's spec as this ticket's proof (vacuous green); grepping the FA page for a law owned by `apps/core` (wrong carrier); a bare grep whose zero-hit exit 1 would read as failure; adding a seed or charge to make a positive assertion pass (R8 forbids it). |
| 2026-11-25 | **By addition — four stale tree claims corrected, one TKT-316ab row appended to the parent build-slice map** | Verified with executed commands: ADR-027a is `accepted` at `docs/adr/ADR-027a-saas-bootstrap-on-tenant-origin.md:5`, so the header token was corrected by addition; the landed ADR-045 file is `ADR-045-data-privacy-and-retention.md`, so that link target was repaired as metadata (no decision row touched); the quoted S8 note is `TKT-316z:184`, while `docs/sessions/2026-11-19.md:377` carries the user's verbatim Phase-2 ruling, so the pointer was re-pinned by addition; source-level `b2.org_admin_first` has zero hits and ADR-004b:50 records no literal in source, so the claim is now stated as pinned facet with no source class. The parent map gained one by-addition row for TKT-316ab (`draft`, P3, SHAs pending) without editing any other child row. | Rejected: rewriting existing decision rows or session sections (append-only); leaving a false status or broken link in the header (later reviewers would inherit it); inventing a source class or a session location to rescue the old prose; editing the README index or another ticket to fix those claims (outside this lane's scope). |
| 2026-11-25 | **PASS-2 promotion pre-flight: both halves ACCEPT at one HEAD `55a0832df5369ab70eeecfbd983d680c15b88c9d` (technical implementation-details grade A, lifecycle clean); `draft → open` with README index + parent-map mirror in this same change.** | Two passes were used (P1 dual HOLD on unexecutable/compound ACs, missing Plan, tracing gaps, false tree claims, missing parent row → P2 both ACCEPT after one fix lane). The two halves initially returned ACCEPT at different HEADs because concurrent ADR/session lanes kept moving HEAD; both were re-run at `55a0832df` with the ticket byte-identical and returned ACCEPT again. All eight cut-state bars green in worktree and committed tree; dispatch-state spec paths absent and fail-closed; four false-tree corrections verified; all R1–R10 traced; Plan ends QA gate → lead close-out. Per standing auto-promotion the flip needs no separate instruction; the user's "begin 316ab" is the dispatch authorization. | **Promote without the loop** (rejected: standing pre-flight directive). **Promote on one half's ACCEPT** (rejected: dual halves at one HEAD). **Tick ACs at promotion** (rejected: close gates on built stubs). |
| 2026-11-25 | **Dispatch implementation: S8 renders an inert zero-option placeholder because the brief named no dated product-approved attested list.** | R2 and Implementation details make the option set dispatch-owned, never invented at runtime. The dispatch brief at this HEAD explicitly says that when the product list is not named in the brief or ticket, the implementer must not invent options and must render an inert placeholder with zero policy options. No dated list, list path, recording HEAD or carrier (constant vs venue table) was named, so `apps/admin/src/app/tenant-onboard/assurance/page.tsx` renders a placeholder only: zero options, no selection, no ack byte, no carrier, no PATCH, no spec fabricating `toHaveBeenCalledTimes(1)`. AC2 and AC3 cut-state greps stay zero at close. | **Inventing accept / auto-review / signoff options** (rejected: R2, and would turn AC2's zero-hit bar red). **Guessing a dated artifact path or carrier** (rejected: dispatch-owned, never runtime-invented). **Minting an ack byte or FALSE-404 gate without the ruling** (rejected: R3/R6; the byte's single carrier and route spelling remain unowned at this dispatch). |
| 2026-11-25 | **Dispatch implementation: four Phase-2 stub homes land inert at `13b15093`, one landing commit, six files, zero mechanics.** | Add-ons: no page re-implementation — `phase2-stub.spec.tsx` proves the landed TKT-371 AC8 catalogue stays read-only with zero fetch / patch / storage writes and zero charge tokens; the no-seed law stays in `apps/core` and its cut-state bar is green. Deposit: new inert `deposit/` sibling to `fees/` with a disabled readout, zero inputs, zero save controls, zero fetch / patch / charge / write calls and zero deposit wire fields; no figure invented. PassKey: new inert `passkey/` sibling to `settings/` before `complete/`, consuming the design mockup and spec extension by reference only, with pinned testids, disabled controls, mock device row, zero inputs and zero fetch / `navigator.credentials` / patch / storage calls; no rpId, attestation or PRF value, no credential rendered. The FA fence, `b2.org_admin_first`, the frozen web lane and the gateway were untouched. | **Seeding an add-on row or calling a payment provider** (rejected: R8, no granted contract). **Copying TKT-316f's fee trio or inventing a deposit figure** (rejected: R9; real charge belongs to a future TKT-188 sibling). **Implementing WebAuthn enrollment** (rejected: R10; ADR-017 §6 OPEN values, TKT-242 evidence and TKT-388 are not decided here). **Editing the design lane's mockup or spec** (rejected: consumed by reference only). |
| 2026-11-25 | **BLOCKER escalated: AC8's two states are mutually unsatisfiable in a committed tree; no unilateral AC rewrite was made.** | AC8 cut-state requires `git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/tenant-onboard/` to be zero at close, while AC8 dispatch-state requires a committed `passkey/page.tsx` and spec carrying literal `getByTestId('passkey-...')` and `navigator.credentials` tokens in that same directory. Both bars were executed verbatim: before the landing commit (files untracked) all eleven states green; after `13b15093` (files tracked) AC8 cut-state exits 1 with `a=27` while AC8 dispatch-state exits 0 and the SaaS-lane plus gateway count stays 0. No option exists to satisfy both with a committed page, so the implementer did not obfuscate tokens, leave files untracked, or edit the AC text. Lead ruling needed on a by-addition re-scope of the cut-state grep to the SaaS lane plus gateway (the scope already used by AC8's dispatch-state final bar). This ticket stays open and unclosed pending that ruling. | **Leaving the new files untracked to force a green cut bar** (rejected: shared-tree commit duty and QA precondition). **Obfuscating testids or spec tokens** (rejected: would break the dispatch bar's exact-token greps and the real page contract). **Rewriting AC8 at implementation stage** (rejected: AC contract change belongs to the lead/pre-flight lane, by addition with reasoning). |
| 2026-11-25 | **Two pre-existing task-runner / AC text defects recorded as follow-ups, not repaired in this slice.** | `bunx nx run admin:lint` exits 1 on a pre-existing projectService parsing error in `apps/admin/jest.config.cts` plus three pre-existing warnings in untouched files; scoped `npx eslint` on all six landed files exits 0. `npx tsc --noEmit -p apps/admin/tsconfig.json` exits 2 on three pre-existing errors in `onboarding/contract/page.tsx` and `lib/market-wrap/wrap.ts`, none in landed files. `bunx nx run admin:test --runInBand` has five pre-existing failing suites, none importing this slice's files; all three scoped jest specs pass. AC4's dispatch-state `git grep -n 'func IsTenantAdminRouteFor' apps/ops/AdminEdge/` exits 1 because the landed signature is C# `internal static bool IsTenantAdminRouteFor` at `AdminEdgeApplicationBuilderExtensions.cs:305`; the file is byte-identical to dispatch base `55a0832df` (zero diff lines), the source-level `b2.org_admin_first` count outside docs is zero, so the fence invariant holds despite the unmeetable grep. | **Fixing another lane's lint/typecheck/test failures** (rejected: out of scope, shared tree). **Changing the C# signature to match a Go-shaped grep** (rejected: frozen fence byte must not move). **Editing AC4's grep here** (rejected: lead/pre-flight-owned, by addition). |
| 2026-11-25 | **By addition — AC8 cut-state grep re-scoped post-landing to the SaaS lane plus byte-frozen gateway only; the all-FA cut bar is a superseded pre-landing gate** | Lead ruling on the escalated contradiction after landing commits `13b150935` (code) and `a9cc94b8a` (evidence). Re-verified at HEAD `9d3a9cbff65946fdbe8988b75bfb0cea4c5f8c8e`: the old cut bar over `apps/admin/src/app/tenant-onboard/` counts `a=27` and exits 1 because the landed FA stub at `passkey/page.tsx` and `passkey/page.spec.tsx` legitimately carries the pinned `passkey` / `webauthn` / `navigator.credentials` tokens — the very tokens AC8 dispatch-state requires. The only non-contradictory cut bar is the scope AC8 dispatch-state's own final grep already uses: `git grep -n -iE 'passkey\|webauthn\|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/` → count 0 (executed: combined `n=0`, SaaS-only 0, gateway-only `b=0`, mockup `test -f` exit 0). The original all-FA bar was a pre-landing gate valid only while no FA page or spec existed; by addition its scope is superseded and its command is retained in AC8 as annotated evidence, not executed. No token obfuscated; no code, mockup, README, status flip or AC tick changed. | **Dropping the dispatch-state token greps** (rejected: would hide the inert-stub contract and vacuousize AC8). **Obfuscating or untracking the landed page and spec** (rejected: R10 testid contract, shared-tree commit duty and QA preconditions). **Keeping a red cut bar and closing anyway** (rejected: no QA bypass; no AC tick on a failing bar). **Editing code or the design lane's files** (rejected: ticket-text-only fix). |
| 2026-11-25 | **By addition — AC4 dispatch-state grep corrected from a Go-shaped `func` token to the C# declaration token `IsTenantAdminRouteFor`** | Re-verified at HEAD `9d3a9cbff65946fdbe8988b75bfb0cea4c5f8c8e`: `git grep -n 'func IsTenantAdminRouteFor' apps/ops/AdminEdge/` exits 1 because the allowlist is C# `internal static bool IsTenantAdminRouteFor(string method, string path)` at `apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs:305`. The operative bar by addition is `git grep -n 'IsTenantAdminRouteFor' apps/ops/AdminEdge/` with count at least 1 — executed count `c=3` (declaration at `:305` plus references at `AdminEdgeMiddleware.cs:116,120`), exit 0. The invariant is untouched and re-verified: the fence file is byte-identical to dispatch base `55a0832df5369ab70eeecfbd983d680c15b88c9d` (zero diff lines) and the source-level `b2.org_admin_first` count outside docs is 0, so the FA fence still admits only `/tenant-onboard/*` and no class is minted. | **Changing the C# signature to satisfy a Go-shaped grep** (rejected: would move the byte-frozen fence). **Dropping the allowlist assertion or accepting a vacuous grep** (rejected: AC4 must still prove the single admit). **Editing code, README or another ticket** (rejected: ticket-text-only fix, append-only). |
| 2026-11-25 | **By addition — inert Back / Continue footer controls land on the PassKey stub page and spec (reopen implementation).** | The user-directed reopen required the mockup's `tenant-admin-onboard-passkey.html:527-530` footer: two disabled buttons carrying `data-testid="passkey-back"` / `passkey-continue`, styled with the already-imported `wzBtn` / `wzBtnSecondary` tokens. The spec asserts both disabled through the existing local matcher and clicks them inside the existing zero-call spy test (fetch / `patchTenant` / `navigator.credentials` / storage); no router, `href`, form submit, WebAuthn, fetch or write was added. AC10's literal diff base `6b4f1e8f` predates the landed stub homes (four files, 229 insertions), so the verbatim bar exits 1 with 253 lines; the operative reopen-scope guard uses the reopen commit `e34e46a558af4cb67ae0bad183a9ebcd3990345f` (equivalently the pre-reopen close commit `ad6e3be63`), both yielding 0 lines. No AC tick, status change, code review or close. | Live navigation (rejected: R10 stub-only); importing new tokens or editing the design lane's mockup (rejected: byte-identical imports, mockup owned by the design lane); rewriting AC10 text unilaterally (rejected: lead/pre-flight-owned by addition — the defect is disclosed here for a lead ruling instead). |
| 2026-11-25 | **By addition — AC10's operative reopen-scope diff base corrected from `6b4f1e8f` to the reopen commit `e34e46a558af4cb67ae0bad183a9ebcd3990345f` (ticket-text only).** | AC10's diff-bar base was pinned to `6b4f1e8f` (the original pre-flight promotion to `open`), which predates the four stub-home files legitimately landed at `13b150935` — `assurance/page.tsx`, `add-ons/phase2-stub.spec.tsx`, `deposit/page.tsx` and `deposit/page.spec.tsx` (229 insertions). Executed at the current HEAD, the literal bar counts 253 diff lines over `assurance/`, `add-ons/` and `deposit/` and exits 1, even though those three stub homes are byte-identical across the reopen. The reopen base `e34e46a558af4cb67ae0bad183a9ebcd3990345f` is the commit that flipped `Status` to `in-progress` for the PassKey navigation work; executed with that base, the same bar returns zero diff lines (exit 0), exactly the "only the passkey page and its spec may change in the reopen" invariant AC10 is meant to guard. Replacing only that base token makes AC10 mechanically satisfiable without hiding any byte: the SaaS-plus-gateway count bar is kept byte-identical, the three directories and the zero-line expectation are unchanged, and no code, status, AC tick or close is touched. Verified after the edit: AC10 exits 0 with the reopen base while the old base still returns 253 lines and exit 1; AC9 and all AC1–AC8 bars remain exit 0. | **Keep the stale `6b4f1e8f` base and accept a red bar** (rejected — that is a QA bypass: grading or closing on a failing bar). **Delete AC10 as unmeetable** (rejected — loses the reopen's FA-fence and no-other-stub-home guard). **Change code or stub-home files to satisfy the old base** (rejected — this is a ticket-text-only fix; moving landed bytes would be a drive-by across another lane's scope). **Rewrite AC10's other bars or its decision history** (rejected — append-only; only the single base token is substituted and the SaaS+gateway bar is byte-identical). |
| 2026-11-25 | **USER REVERSAL — abort the close-out and make the PassKey walk controls functional; `done → in-progress` by addition, no revert.** User: "abort the closeout then make it functional". The close-out commit `1fbc92aa` had already landed before the abort arrived; it is preserved byte-identically and this row supersedes its status by addition. | Reason: the mockup's `Continue: Complete (stub)` and Back were rendered disabled because R10/AC9 pinned inert controls; the rest of the FA walk navigates live (`fees/page.tsx:297-304`, `add-ons/page.tsx:100-107`, `market-catalog/page.tsx:537`, `complete/page.tsx:247-253`). Consistency requires `router.push('/tenant-onboard/settings?slug=…')` and `router.push('/tenant-onboard/complete?slug=…')`, preserving `slug` exactly like siblings. WebAuthn/enable-device controls stay inert — only walk navigation changes. AC11/AC12 added with executable bars; AC9's disabled clause superseded by addition, its token and zero-call guards retained. | **Leave the stub controls and accept the inconsistency** (rejected by the user). **Revert or amend the close commit** (rejected: append-only; `1fbc92aa` stays landed). **Make Enable/Add-device live too** (rejected: R10 stub boundary — no WebAuthn, no credential/RPC/write/persistence). |
| 2026-11-26 | **By addition — the PassKey step was unreachable; settings now continues into it.** Verified: `apps/admin/src/app/tenant-onboard/settings/page.tsx:197-202` pushed `/tenant-onboard/complete`, so no step in the FA walk reached `passkey/`; the user reported "no step continues to it". Fix: change the settings Continue target to `/tenant-onboard/passkey?slug=…` with label `Continue to PassKey`, update `pages.spec.tsx` assertion, add AC13. The passkey page's own Back/Continue remain settings ↔ complete. | The step existed and its controls worked, but an unreachable wizard step is indistinguishable from no step at all; R10 requires the FA-lane home to sit in the walk between settings and complete. | **Add a separate entry link** (rejected: walk must be a single chain like other steps); **revert the live controls** (rejected: user previously ruled they navigate); **touch other stub homes** (rejected: AC10 scope guard). |


- [x] **AC9 — PassKey stub exposes the FA walk navigation controls (by addition 2026-11-25, user-directed reopen; R10).** Pass bar: `test "$(grep -cF 'data-testid="passkey-back"' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -eq 1` → exit 0; `test "$(grep -cF 'data-testid="passkey-continue"' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -eq 1` → exit 0; `test "$(grep -cF 'getByTestId('"'"'passkey-back'"'"')' apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx)" -eq 1` → exit 0; `test "$(grep -cF 'getByTestId('"'"'passkey-continue'"'"')' apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx)" -eq 1` → exit 0; and the scoped spec exits 0 with both controls asserted disabled and zero navigation calls (`(cd apps/admin && npx jest src/app/tenant-onboard/passkey/page.spec.tsx)` → `Test Suites: 1 passed, 1 total`). Both controls are inert: disabled, no router/`href`/form submit, no WebAuthn/fetch/write — the walk position `settings → passkey → complete` is visible but non-navigable in the stub, matching the landed mockup `tenant-admin-onboard-passkey.html:527-530`.
- [x] **AC10 — Reopen scope stays FA-only (by addition 2026-11-25; R1).** Pass bar: `x=$(git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$x" -eq 0` → exit 0; and `git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD -- apps/admin/src/app/tenant-onboard/assurance/ apps/admin/src/app/tenant-onboard/add-ons/ apps/admin/src/app/tenant-onboard/deposit/` → zero lines (only the passkey page and its spec may change in the reopen).


- [x] **AC11 — PassKey walk controls navigate like sibling FA steps (by addition 2026-11-25, USER REVERSAL of the inert-control ruling; R10).** Pass bar: `test "$(grep -cF 'data-testid="passkey-back"' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -eq 1` → exit 0; `test "$(grep -cF 'data-testid="passkey-continue"' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -eq 1` → exit 0; `test "$(grep -cF 'router.push(' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -ge 2` → exit 0; `test "$(grep -cF 'slug=${encodeURIComponent(slug)}' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -ge 1` → exit 0; and the scoped spec exits 0 with `Test Suites: 1 passed, 1 total` asserting both controls ENABLED and their clicks call `router.push('/tenant-onboard/settings?slug=…')` / `router.push('/tenant-onboard/complete?slug=…')` while the existing zero-call spies for `fetch` / `patchTenant` / `navigator.credentials` / storage writes stay at 0. The enable/add/remove device controls remain inert (R10 stub semantics for WebAuthn); only walk navigation becomes live. This SUPERSEDES AC9's "both controls disabled" clause by addition — AC9's other guards (testids, zero credential/network/write calls) remain in force.
- [x] **AC12 — User reversal confined to the PassKey page/spec (by addition 2026-11-25; R1).** Pass bar: `git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD -- apps/admin/src/app/tenant-onboard/assurance/ apps/admin/src/app/tenant-onboard/add-ons/ apps/admin/src/app/tenant-onboard/deposit/` → zero lines; and `x=$(git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$x" -eq 0` → exit 0. No ADR OPEN value decided; no WebAuthn/fetch/RPC/write/persistence added.


## AC waivers

None.

## Verification

Dispatch implementation verification (2026-11-25, implementer). Every AC bar below was executed verbatim from the repository root with `set -euo pipefail`; each exit is recorded. "Pre-landing" = new files present but untracked at that moment; "committed" = at landing `13b15093` with the files tracked.

```
# Pre-landing (files untracked) — all eleven states green:
AC1 cut                  exit 0   SaaS-lane evidence-policy hits=0
AC2 cut                  exit 0   FA invented-policy-option hits=0
AC3 cut                  exit 0   FA ack-byte carrier hits=0
AC4 cut                  exit 0   FA passport-class hits=0
AC5 cut                  exit 0   frozen-lane residue hits=0
AC6 cut                  exit 0   FA add-on mutation hits=0; core seed-law markers s=1 m=1
AC6 dispatch             exit 0   implementer-owned spec green; FA charge-token hits=0
AC7 cut                  exit 0   FA hits=0 gateway hits=0
AC7 dispatch             exit 0   spec green; FA deposit wire hits=0
AC8 cut                  exit 0   FA passkey hits=0 gateway hits=0; mockup present
AC8 dispatch             exit 0   jest green; all ten pinned tokens present; SaaS+gateway hits=0

# Committed at 13b15093 — identical bars re-run:
git rev-parse HEAD -> 13b150935fabc05e221c9667a489036e761c715d
AC1 cut                  exit 0   hits=0
AC2 cut                  exit 0   hits=0
AC3 cut                  exit 0   hits=0
AC4 cut                  exit 0   hits=0
AC5 cut                  exit 0   hits=0
AC6 cut                  exit 0   a=0 s=1 m=1
AC6 dispatch             exit 0   npx jest src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx
                                  Test Suites: 1 passed, 1 total / Tests: 3 passed, 3 total / Ran all test suites
                                  charge-token hits w=0
AC7 cut                  exit 0   FA hits=0 gateway hits=0
AC7 dispatch             exit 0   npx jest src/app/tenant-onboard/deposit/page.spec.tsx
                                  Test Suites: 1 passed, 1 total / Tests: 3 passed, 3 total
                                  FA deposit wire hits z=0
AC8 cut                  exit 1   a=27 (PASSKEY/WEBAuthn/navigator.credentials bytes in the
                                  now-tracked FA passkey page + spec) — ticket-internal
                                  contradiction escalated in the Decision log; gateway b=0,
                                  mockup test -f exit 0
AC8 dispatch             exit 0   npx jest src/app/tenant-onboard/passkey/page.spec.tsx
                                  Test Suites: 1 passed, 1 total / Tests: 4 passed, 4 total / Ran all test suites
                                  all ten exact tokens present; SaaS+gateway hits n=0

# Other dispatch-state / fence checks (committed tree):
git diff --name-only 55a0832df5369ab70eeecfbd983d680c15b88c9d HEAD --
  apps/web/src/app/onboarding/ apps/gateway/src/tenant-journey/       -> 0 lines (exit 0)
git diff --name-only 55a0832df5369ab70eeecfbd983d680c15b88c9d HEAD --
  apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs        -> 0 lines (exit 0)
git grep -n 'b2.org_admin_first' outside docs/                        -> 0 lines (exit 0)
git grep -n 'func IsTenantAdminRouteFor' apps/ops/AdminEdge/          -> exit 1 (pre-existing
  Go-shaped bar against a C# signature; actual: internal static bool
  IsTenantAdminRouteFor at AdminEdgeApplicationBuilderExtensions.cs:305)

# Task runner / static checks:
cd apps/admin && npx jest src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx   -> exit 0
cd apps/admin && npx jest src/app/tenant-onboard/deposit/page.spec.tsx         -> exit 0
cd apps/admin && npx jest src/app/tenant-onboard/passkey/page.spec.tsx         -> exit 0
bunx nx run admin:lint                                                  -> exit 1 (pre-existing
  jest.config.cts projectService parse error + 3 warnings in untouched files)
cd apps/admin && npx eslint <the six landed files>                      -> exit 0
npx tsc --noEmit -p apps/admin/tsconfig.json                            -> exit 2 (pre-existing
  onboarding/contract/page.tsx x2 and lib/market-wrap/wrap.ts x1; none landed here)
bunx nx run admin:test --runInBand                                     -> exit 1 (5 pre-existing
  failing suites: market-wrap/wrap, integrations/pages, tenant-journey/api,
  admin-accept/no-gateway, onboarding/contract/page; 36 passed, 41 total)
node scripts/gate-doc-integrity.mjs                                     -> see appended session section
node scripts/gate-session-stamp-order.mjs / gate-session-stamp-future.mjs -> see appended session section
```

Post-landing AC-text reconciliation verification (2026-11-25, fix lane). All bars below were re-executed verbatim at final HEAD `9d3a9cbff65946fdbe8988b75bfb0cea4c5f8c8e` after the two by-addition AC edits, from the repository root under `set -euo pipefail`; every exit is executed, not copied. The three dispatch-state jest bars write their output to `tmp/tkt316ab-*-jest.out`.

```
AC1 cut                  exit 0   SaaS-lane evidence-policy hits=0
AC2 cut                  exit 0   FA invented-policy-option hits=0
AC3 cut                  exit 0   FA ack-byte carrier hits=0
AC4 cut                  exit 0   FA passport-class hits=0
AC4 dispatch (operative) exit 0   allowlist hits=3 (C# declaration at :305 + 2 refs)
AC4 invariants           exit 0   fence diff vs 55a0832df = 0 lines; source b2.org_admin_first outside docs = 0
AC5 cut                  exit 0   frozen-lane residue hits=0
AC5 dispatch diff        exit 0   0 lines changed vs 55a0832df under web-onboarding + gateway-tenant-journey
AC6 cut                  exit 0   FA add-on mutation hits=0; core seed-law markers s=1 m=1
AC6 dispatch             exit 0   phase2-stub.spec.tsx green (1 suite, 3 tests); charge-token hits w=0
AC7 cut                  exit 0   FA hits=0 gateway hits=0
AC7 dispatch             exit 0   deposit/page.spec.tsx green (1 suite, 3 tests); FA deposit wire hits z=0
AC8 cut (operative)      exit 0   SaaS+gateway passkey hits n=0; mockup test -f exit 0
AC8 dispatch             exit 0   passkey/page.spec.tsx green (1 suite, 4 tests); all ten tokens present; SaaS+gateway hits n=0
```

The superseded pre-landing AC8 all-FA bar was re-run as evidence only: `a=27`, exit 1 — the landed FA passkey page and spec necessarily carry the pinned tokens; it is annotated as superseded and is no longer an operative bar. `node scripts/gate-doc-integrity.mjs` → exit 0, `REGRESSION=0`, `HISTORICAL-DISCLOSED=302`, `PLACEHOLDER=1`, `UNDATED=1`; both `gate-session-stamp-order.mjs` (0 violations) and `gate-session-stamp-future.mjs` (`AHEAD=0`) PASS. `Status` stays `open`, no AC is ticked, no code or mockup byte changed, no enrollment dispatch.

### QA/testing re-run at current HEAD `9d337531b91c1a7d0372727d39edba805ad88ea0` (2026-11-25)

QA/testing lane re-ran every AC bar verbatim from the repository root (`git rev-parse --show-toplevel`) under `set -euo pipefail` at the current HEAD (the `9d337531b` AC-reconciliation commit). Operative AC8 cut-state is the SaaS lane plus byte-frozen gateway only; operative AC4 dispatch-state is the C# token `IsTenantAdminRouteFor`. Command, exit and observed output:

```
AC1 cut:
  h=$(git grep -n 'evidence-policy' apps/admin/src/app/onboarding/ | wc -l || true); test "$h" -eq 0
  echo "AC1 cut-state: SaaS-lane evidence-policy hits=$h"
  -> exit 0; output: AC1 cut-state: SaaS-lane evidence-policy hits=0

AC2 cut:
  x=$(git grep -n -iE 'auto.?review|mandatory.?signoff' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$x" -eq 0
  echo "AC2 cut-state: FA invented-policy-option hits=$x"
  -> exit 0; output: AC2 cut-state: FA invented-policy-option hits=0

AC3 cut:
  x=$(git grep -n 'evidence-policy' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$x" -eq 0
  echo "AC3 cut-state: FA ack-byte carrier hits=$x"
  -> exit 0; output: AC3 cut-state: FA ack-byte carrier hits=0

AC4 cut:
  x=$(git grep -n 'b2.org_admin_first' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$x" -eq 0
  echo "AC4 cut-state: FA passport-class hits=$x"
  -> exit 0; output: AC4 cut-state: FA passport-class hits=0

AC4 dispatch (operative, C# token):
  x=$(git grep -n 'IsTenantAdminRouteFor' apps/ops/AdminEdge/ | wc -l || true); test "$x" -ge 1
  -> exit 0; output: AC4 dispatch: allowlist hits=3

AC4 invariants (fence byte + source class):
  d=$(git diff --name-only 55a0832df5369ab70eeecfbd983d680c15b88c9d HEAD -- apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs | wc -l || true); test "$d" -eq 0
  c=$(git grep -n 'b2.org_admin_first' -- ':!docs' | wc -l || true); test "$c" -eq 0
  -> exit 0; output: AC4 invariants: fence diff lines=0; source b2.org_admin_first outside docs=0

AC5 cut:
  x=$(git grep -n -iE 'passkey|webauthn|evidence.?policy|deposit.?amount' apps/web/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$x" -eq 0
  echo "AC5 cut-state: frozen-lane residue hits=$x"
  -> exit 0; output: AC5 cut-state: frozen-lane residue hits=0

AC5 dispatch diff:
  d=$(git diff --name-only 55a0832df5369ab70eeecfbd983d680c15b88c9d HEAD -- apps/web/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$d" -eq 0
  -> exit 0; output: AC5 dispatch diff lines=0

AC6 cut:
  P='apps/admin/src/app/tenant-onboard/add-ons'; S='apps/core/cmd/provision-catalog/seed.go'; M='apps/core/internal/catalogprovision/market_seed.go'
  test -f "$S"; test -f "$M"
  a=$(git grep -n -iE "type='addon'|addon.?seed|Stripe" "$P" | wc -l || true); test "$a" -eq 0
  s=$(grep -cF "never a type='addon' row" "$S" || true); test "$s" -ge 1
  m=$(grep -cF "no type='addon' row" "$M" || true); test "$m" -ge 1
  -> exit 0; output: AC6 cut-state: FA add-on mutation hits=0; core seed-law markers s=1 m=1

AC6 dispatch (verbatim bar, (cd apps/admin && npx jest ...) > tmp/tkt316ab-addons-jest.out 2>&1 plus all pinned greps):
  -> exit 0; output: AC6 dispatch-state: implementer-owned spec green; FA charge-token hits=0
     jest summary: Test Suites: 1 passed, 1 total / Tests: 3 passed, 3 total / Ran all test suites matching src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx.

AC7 cut:
  f=$(git grep -n -iE 'deposit.?amount' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$f" -eq 0
  g=$(git grep -n -iE 'deposit.?amount' apps/gateway/src/tenant-journey/ | wc -l || true); test "$g" -eq 0
  -> exit 0; output: AC7 cut-state: FA hits=0 gateway hits=0

AC7 dispatch (verbatim bar, (cd apps/admin && npx jest ...) > tmp/tkt316ab-deposit-jest.out 2>&1 plus pinned wire grep):
  -> exit 0; output: AC7 dispatch-state: spec green; FA deposit wire hits=0
     jest summary: Test Suites: 1 passed, 1 total / Tests: 3 passed, 3 total / Ran all test suites matching src/app/tenant-onboard/deposit/page.spec.tsx.

AC8 cut (operative, SaaS + gateway only):
  M='docs/design/tenant-admin-onboard/tenant-admin-onboard-passkey.html'
  n=$(git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$n" -eq 0
  test -f "$M"
  -> exit 0; output: AC8 cut-state: SaaS+gateway passkey hits=0; mockup present

AC8 dispatch (verbatim bar, (cd apps/admin && npx jest ...) > tmp/tkt316ab-passkey-jest.out 2>&1 plus all eleven token/count greps):
  -> exit 0; output: AC8 dispatch-state: jest green; enable/devices/add/remove/disabled/input/fetch/credentials/patch/zero-call tokens present; SaaS+gateway hits=0
     jest summary: Test Suites: 1 passed, 1 total / Tests: 4 passed, 4 total / Ran all test suites matching src/app/tenant-onboard/passkey/page.spec.tsx.

HEAD = 9d337531b91c1a7d0372727d39edba805ad88ea0 for all fourteen bars above; every bar exit 0.
```

Scoped jest (direct, from `apps/admin`, three implementer-owned specs) — `npx jest src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx` exit 0, `Test Suites: 1 passed, 1 total` / `Tests: 3 passed, 3 total`; `npx jest src/app/tenant-onboard/deposit/page.spec.tsx` exit 0, `1 passed, 1 total` / `3 passed, 3 total`; `npx jest src/app/tenant-onboard/passkey/page.spec.tsx` exit 0, `1 passed, 1 total` / `4 passed, 4 total`. Scoped `npx eslint` on all six landed files exit 0 (two non-fatal config warnings from the shared toolchain: npm `Unknown project config "package-manager"` and ESLint's deprecation notice for `.eslintignore`).

Commit/footer audit: `git show --format=fuller 13b150935`, `a9cc94b8a`, `9d337531b` each carry `Refs: TKT-316ab`. `git diff-tree --name-status -r 13b150935` prints six `A` rows and no `M`/`D`; `git diff-tree --numstat -r 13b150935` prints `70/0, 50/0, 57/0, 52/0, 90/0, 122/0` (441 insertions, 0 deletions); all six paths are absent from the parent tree — no foreign line in that landing commit.

**Pre-existing failures disclosed (not repaired, not attributed to this slice).** The implementation lane recorded `bunx nx run admin:lint` exit 1 (pre-existing `apps/admin/jest.config.cts` projectService parse error plus three warnings in untouched files), `npx tsc --noEmit -p apps/admin/tsconfig.json` exit 2 (three pre-existing errors in `onboarding/contract/page.tsx` ×2 and `lib/market-wrap/wrap.ts` ×1), and `bunx nx run admin:test --runInBand` exit 1 (five pre-existing failing suites — `market-wrap/wrap`, `integrations/pages`, `tenant-journey/api`, `admin-accept/no-gateway`, `onboarding/contract/page`; 36 passed / 41 total). QA did not re-run those red corpus-wide targets; their pre-existence was checked against dispatch base `55a0832df5369ab70eeecfbd983d680c15b88c9d` instead:

```
git diff --name-only 55a0832df… HEAD -- apps/admin/jest.config.cts                            -> 0 lines
git diff --name-only 55a0832df… HEAD -- apps/admin/tsconfig.json                              -> 0 lines
git diff --name-only 55a0832df… HEAD -- apps/admin/src/app/onboarding/contract/page.tsx       -> 0 lines
git diff --name-only 55a0832df… HEAD -- apps/admin/src/lib/market-wrap/wrap.ts                -> 0 lines
git ls-files 'apps/admin/**' | grep -E 'market-wrap/wrap|integrations/pages|tenant-journey/api|admin-accept/no-gateway|onboarding/contract/page' | grep -E '\.(spec|test)\.(ts|tsx)$'
  -> six failing-spec paths; git grep -n -E 'tenant-onboard/(add-ons|assurance|deposit|passkey)' -- <those six specs> -> 0 hits
git cat-file -e 55a0832df…:<each of the six landed files> -> absent at base (all new in 13b150935)
```

So every file the red targets complain about is byte-identical at committed HEAD to the dispatch base, and none of the failing specs imports this slice. `Status` remains `open`; no AC is ticked and no code, mockup, README, index or parent-map byte changed by this QA pass.

Read-only gates re-run at this HEAD: `node scripts/gate-doc-integrity.mjs` exit 0 — `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=302 PLACEHOLDER=1 UNDATED=1`, verdict PASS; `node scripts/gate-session-stamp-order.mjs` exit 0 — `2709 stamps / 83 files, 0 violations`; `node scripts/gate-session-stamp-future.mjs` exit 0 — `AHEAD=0, COMPARABLE=2708, EXEMPT_OTHER_OFFSET=1`. Both stamp gates were re-run immediately before the session append.

### Reopen implementation verification (2026-11-25, frontend-dev; user-directed reopen, no new ticket)

Executed from the repository root at HEAD `ebcd3db520497c1dca2303681e8d66854f355338` (a concurrent docs lane advanced HEAD during the run; `git status --short -- <the two code files>` showed only this lane's edits). Every exit below was executed, not copied. The bars were run from a scratch shell script (not committed); each was run verbatim and its exit captured.

```
AC1 cut                  exit 0   SaaS-lane evidence-policy hits=0
AC2 cut                  exit 0   FA invented-policy-option hits=0
AC3 cut                  exit 0   FA ack-byte carrier hits=0
AC4 cut                  exit 0   FA passport-class hits=0
AC4 dispatch (operative) exit 0   allowlist hits=3 (C# IsTenantAdminRouteFor)
AC4 invariants           exit 0   fence diff vs 55a0832df lines=0; source b2.org_admin_first outside docs=0
AC5 cut                  exit 0   frozen-lane residue hits=0
AC5 dispatch diff        exit 0   web-onboarding + gateway-tenant-journey diff lines=0
AC6 cut                  exit 0   FA add-on mutation hits=0; core seed-law markers s=1 m=1
AC6 dispatch             exit 0   phase2-stub.spec.tsx green (1 suite / 3 tests); FA charge-token hits=0
AC7 cut                  exit 0   FA hits=0 gateway hits=0
AC7 dispatch             exit 0   deposit/page.spec.tsx green (1 suite / 3 tests); FA deposit wire hits=0
AC8 cut (operative)      exit 0   SaaS+gateway passkey hits=0; mockup test -f exit 0
AC8 dispatch             exit 0   passkey/page.spec.tsx green (1 suite / 4 tests); all ten pinned tokens present; SaaS+gateway hits=0
AC9 page back token      exit 0   grep -cF 'data-testid="passkey-back"' page.tsx -> 1
AC9 page continue token  exit 0   grep -cF 'data-testid="passkey-continue"' page.tsx -> 1
AC9 spec back token      exit 0   grep -cF "getByTestId('passkey-back')" page.spec.tsx -> 1
AC9 spec continue token  exit 0   grep -cF "getByTestId('passkey-continue')" page.spec.tsx -> 1
AC9 jest                 exit 0   Test Suites: 1 passed, 1 total / Tests: 4 passed, 4 total / Ran all test suites
AC10 SaaS+gateway grep   exit 0   hits=0
AC10 literal diff guard  exit 1   253 lines — stale base 6b4f1e8f predates the landed stub homes (see Decision log)
AC10 operative guard     exit 0   git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD -- the three stub dirs -> 0 lines
```

The AC10 literal SaaS/gateway bar passed; its literal diff bar failed only because `6b4f1e8f` is the pre-flight promotion commit, before `13b150935` landed `assurance/page.tsx`, `deposit/page.tsx`, `deposit/page.spec.tsx` and `add-ons/phase2-stub.spec.tsx` (four `A` files, 229 insertions). The reopen-base guard (`e34e46a558...`, equivalently the pre-reopen close commit `ad6e3be63`) proves the three stub homes are byte-identical across the reopen. This is a ticket-text base defect, disclosed by addition for a lead ruling; AC10 is not ticked or rewritten here.

```
cd apps/admin && npx jest src/app/tenant-onboard/passkey/page.spec.tsx -> exit 0
  Test Suites: 1 passed, 1 total / Tests: 4 passed, 4 total / Ran all test suites matching src/app/tenant-onboard/passkey/page.spec.tsx.
npx eslint apps/admin/src/app/tenant-onboard/passkey/page.tsx apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx -> exit 0
  (two non-fatal shared-toolchain notices: npm "Unknown project config package-manager"; ESLint .eslintignore deprecation)
forbidden added-line tokens (router / href / onClick / fetch / navigator.credentials / <form / navigate) -> none; the only hits are the pre-existing zero-call spy assertions
node scripts/gate-doc-integrity.mjs -> exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=302 PLACEHOLDER=1 UNDATED=1; VERDICT PASS (pre-append, read-only)
node scripts/gate-session-stamp-order.mjs -> exit 0; 2716 stamps / 83 files, 0 violations (pre-append)
node scripts/gate-session-stamp-future.mjs -> exit 0; AHEAD=0, COMPARABLE=2715, EXEMPT_OTHER_OFFSET=1 (pre-append)
```

No cluster or dev server was contacted. No AC was ticked, no status or index row flipped, no code review grade filed and no close verdict recorded by this lane.

Post-append read-only gate re-run after the session section `2026-11-25T22:06:44+08:00` was filed: `node scripts/gate-doc-integrity.mjs` → exit 0 (`REGRESSION=0 HISTORICAL-DISCLOSED=302 PLACEHOLDER=1 UNDATED=1`, VERDICT PASS); `node scripts/gate-session-stamp-order.mjs` → exit 0 (`2717 stamps / 83 files, 0 violations`); `node scripts/gate-session-stamp-future.mjs` → exit 0 (`AHEAD=0 COMPARABLE=2716 EXEMPT_OTHER_OFFSET=1`). All three gates are read-only; no documentation history was rewritten.

### Reopen QA/testing re-run at current HEAD `74da69010e53d2d098ab822e25fff888e77933e3` (2026-11-25)

QA/testing lane re-ran AC1–AC10 verbatim from the repository root under `set -euo pipefail`. `HEAD_AT_START` = `HEAD_AT_END` = `74da69010e53d2d098ab822e25fff888e77933e3`; the only HEAD advance during this lane was the concurrent `74da69010` (`Refs: TKT-404`), which touched `docs/tickets/TKT-404-adr017a-passkey-prf-salt-family.md` only. Every exit below was executed, not copied. The dispatch-state jest bars write their output to `tmp/tkt316ab-*-jest.out` (gitignored scratch). Command, exit and output:

```
AC1 cut:
$ h=$(git grep -n 'evidence-policy' apps/admin/src/app/onboarding/ | wc -l || true); test "$h" -eq 0
$ echo "AC1 cut-state: SaaS-lane evidence-policy hits=$h"
-> exit 0; output: AC1 cut-state: SaaS-lane evidence-policy hits=0

AC2 cut:
$ x=$(git grep -n -iE 'auto.?review|mandatory.?signoff' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$x" -eq 0
-> exit 0; output: AC2 cut-state: FA invented-policy-option hits=0

AC3 cut:
$ x=$(git grep -n 'evidence-policy' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$x" -eq 0
-> exit 0; output: AC3 cut-state: FA ack-byte carrier hits=0

AC4 cut:
$ x=$(git grep -n 'b2.org_admin_first' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$x" -eq 0
-> exit 0; output: AC4 cut-state: FA passport-class hits=0

AC4 dispatch (operative C# token):
$ x=$(git grep -n 'IsTenantAdminRouteFor' apps/ops/AdminEdge/ | wc -l || true); test "$x" -ge 1
-> exit 0; output: AC4 dispatch: allowlist hits=3

AC4 invariants:
$ d=$(git diff --name-only 55a0832df5369ab70eeecfbd983d680c15b88c9d HEAD -- apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs | wc -l || true); test "$d" -eq 0
$ c=$(git grep -n 'b2.org_admin_first' -- ':!docs' | wc -l || true); test "$c" -eq 0
-> exit 0; output: AC4 invariants: fence diff lines=0; source b2.org_admin_first outside docs=0

AC5 cut:
$ x=$(git grep -n -iE 'passkey|webauthn|evidence.?policy|deposit.?amount' apps/web/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$x" -eq 0
-> exit 0; output: AC5 cut-state: frozen-lane residue hits=0

AC5 dispatch diff:
$ d=$(git diff --name-only 55a0832df5369ab70eeecfbd983d680c15b88c9d HEAD -- apps/web/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$d" -eq 0
-> exit 0; output: AC5 dispatch diff lines=0

AC6 cut:
$ P='apps/admin/src/app/tenant-onboard/add-ons'; S='apps/core/cmd/provision-catalog/seed.go'; M='apps/core/internal/catalogprovision/market_seed.go'; test -f "$S"; test -f "$M"
$ a=$(git grep -n -iE "type='addon'|addon.?seed|Stripe" "$P" | wc -l || true); test "$a" -eq 0
$ s=$(grep -cF "never a type='addon' row" "$S" || true); test "$s" -ge 1
$ m=$(grep -cF "no type='addon' row" "$M" || true); test "$m" -ge 1
-> exit 0; output: AC6 cut-state: FA add-on mutation hits=0; core seed-law markers s=1 m=1

AC6 dispatch (verbatim bar plus output readback):
$ S='apps/admin/src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx'; test -f "$S"
$ (cd apps/admin && npx jest src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx) > tmp/tkt316ab-addons-jest.out 2>&1
$ test -s tmp/tkt316ab-addons-jest.out; grep -qF 'Test Suites: 1 passed, 1 total' tmp/tkt316ab-addons-jest.out
$ t=$(grep -cE '^Tests:[[:space:]]+[1-9][0-9]* passed, [1-9][0-9]* total' tmp/tkt316ab-addons-jest.out || true); test "$t" -eq 1
$ grep -qF 'Ran all test suites' tmp/tkt316ab-addons-jest.out
$ w=$(git grep -n -iE 'stripe\.checkout|createCheckoutSession|chargeAddon|addonCharge' apps/admin/src/app/tenant-onboard/add-ons/ | wc -l || true); test "$w" -eq 0
-> exit 0; output: AC6 dispatch-state: implementer-owned spec green; FA charge-token hits=0
   Test Suites: 1 passed, 1 total / Tests: 3 passed, 3 total / Ran all test suites matching src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx.

AC7 cut:
$ f=$(git grep -n -iE 'deposit.?amount' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$f" -eq 0
$ g=$(git grep -n -iE 'deposit.?amount' apps/gateway/src/tenant-journey/ | wc -l || true); test "$g" -eq 0
-> exit 0; output: AC7 cut-state: FA hits=0 gateway hits=0

AC7 dispatch (verbatim bar plus output readback):
$ S='apps/admin/src/app/tenant-onboard/deposit/page.spec.tsx'; test -f "$S"
$ (cd apps/admin && npx jest src/app/tenant-onboard/deposit/page.spec.tsx) > tmp/tkt316ab-deposit-jest.out 2>&1
$ test -s tmp/tkt316ab-deposit-jest.out; grep -qF 'Test Suites: 1 passed, 1 total' tmp/tkt316ab-deposit-jest.out
$ t=$(grep -cE '^Tests:[[:space:]]+[1-9][0-9]* passed, [1-9][0-9]* total' tmp/tkt316ab-deposit-jest.out || true); test "$t" -eq 1
$ z=$(git grep -n -E 'deposit_amount|depositAmount|chargeDeposit' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$z" -eq 0
-> exit 0; output: AC7 dispatch-state: spec green; FA deposit wire hits=0
   Test Suites: 1 passed, 1 total / Tests: 3 passed, 3 total / Ran all test suites matching src/app/tenant-onboard/deposit/page.spec.tsx.

AC8 cut (operative SaaS+gateway):
$ M='docs/design/tenant-admin-onboard/tenant-admin-onboard-passkey.html'
$ n=$(git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$n" -eq 0
$ test -f "$M"
-> exit 0; output: AC8 cut-state: SaaS+gateway passkey hits=0; mockup present

AC8 dispatch (verbatim bar, all eleven token/count greps):
$ S='apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx'; test -f "$S"
$ (cd apps/admin && npx jest src/app/tenant-onboard/passkey/page.spec.tsx) > tmp/tkt316ab-passkey-jest.out 2>&1
$ test -s tmp/tkt316ab-passkey-jest.out; grep -qF 'Test Suites: 1 passed, 1 total' tmp/tkt316ab-passkey-jest.out
$ t=$(grep -cE '^Tests:[[:space:]]+[1-9][0-9]* passed, [1-9][0-9]* total' tmp/tkt316ab-passkey-jest.out || true); test "$t" -eq 1
$ grep -qF 'Ran all test suites' tmp/tkt316ab-passkey-jest.out
$ e=$(grep -cF "getByTestId('passkey-enable')" "$S" || true); test "$e" -ge 1
$ d=$(grep -cF "getByTestId('passkey-devices')" "$S" || true); test "$d" -ge 1
$ ad=$(grep -cF "getByTestId('passkey-add-device')" "$S" || true); test "$ad" -ge 1
$ rd=$(grep -cF "getByTestId('passkey-remove-device')" "$S" || true); test "$rd" -ge 1
$ dis=$(grep -cF 'toBeDisabled' "$S" || true); test "$dis" -ge 1
$ zi=$(grep -cF "querySelectorAll('input')" "$S" || true); test "$zi" -ge 1
$ f=$(grep -cF "jest.spyOn(global, 'fetch')" "$S" || true); test "$f" -ge 1
$ c=$(grep -cF 'navigator.credentials' "$S" || true); test "$c" -ge 1
$ w=$(grep -cF 'patchTenant' "$S" || true); test "$w" -ge 1
$ z=$(grep -cF 'toHaveBeenCalledTimes(0)' "$S" || true); test "$z" -ge 1
$ n=$(git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$n" -eq 0
-> exit 0; output: AC8 dispatch-state: jest green; enable/devices/add/remove/disabled/input/fetch/credentials/patch/zero-call tokens present; SaaS+gateway hits=0
   Test Suites: 1 passed, 1 total / Tests: 4 passed, 4 total / Ran all test suites matching src/app/tenant-onboard/passkey/page.spec.tsx.

AC9 four token-count bars (verbatim):
$ test "$(grep -cF 'data-testid="passkey-back"' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -eq 1
$ test "$(grep -cF 'data-testid="passkey-continue"' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -eq 1
$ test "$(grep -cF 'getByTestId('"'"'passkey-back'"'"')' apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx)" -eq 1
$ test "$(grep -cF 'getByTestId('"'"'passkey-continue'"'"')' apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx)" -eq 1
-> exit 0; output: all four counts exactly 1 (page back/continue, spec back/continue)

AC9 scoped jest:
$ (cd apps/admin && npx jest src/app/tenant-onboard/passkey/page.spec.tsx)
-> exit 0; output: Test Suites: 1 passed, 1 total / Tests: 4 passed, 4 total / Snapshots: 0 total / Time: 0.762 s / Ran all test suites matching src/app/tenant-onboard/passkey/page.spec.tsx.

AC9 inert-navigation readback (both controls asserted disabled, zero navigation calls):
$ k=$(grep -cF 'fireEvent.click(backControl)' "$S" || true); test "$k" -ge 1
$ j=$(grep -cF 'fireEvent.click(continueControl)' "$S" || true); test "$j" -ge 1
$ z=$(grep -cF 'toHaveBeenCalledTimes(0)' "$S" || true); test "$z" -ge 5
$ r=$(git grep -n -E 'router|href=|<form|navigate\(' "$P" | wc -l || true); test "$r" -eq 0
-> exit 0; output: AC9 inert-navigation: clicked back=1 continue=1 zero-call assertions=5; router/href/form/navigate hits=0

AC10 SaaS+gateway grep:
$ x=$(git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$x" -eq 0
-> exit 0; output: AC10 SaaS+gateway hits=0

AC10 corrected reopen-base diff guard:
$ git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD -- apps/admin/src/app/tenant-onboard/assurance/ apps/admin/src/app/tenant-onboard/add-ons/ apps/admin/src/app/tenant-onboard/deposit/
$ d=$(git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD -- apps/admin/src/app/tenant-onboard/assurance/ apps/admin/src/app/tenant-onboard/add-ons/ apps/admin/src/app/tenant-onboard/deposit/ | wc -l || true); test "$d" -eq 0
-> exit 0; output: (verbatim diff prints nothing) AC10 reopen-base FA diff lines=0

Superseded-base evidence only (not an operative bar):
$ d=$(git diff 6b4f1e8f9ebe4eba7dc590a6c2ad049e270dbf9c HEAD -- apps/admin/src/app/tenant-onboard/assurance/ apps/admin/src/app/tenant-onboard/add-ons/ apps/admin/src/app/tenant-onboard/deposit/ | wc -l || true)
-> exit 0; output: AC10 old-base 6b4f1e8f lines=253 (recorded as the reason AC10's base was corrected)
```

All fifteen executed bars above exit 0; no AC is ticked by this lane. Commit/footer and landing-scope audit (executed): `git show -s --format='%H%n%s%n%b'` on `e34e46a558af4cb67ae0bad183a9ebcd3990345f`, `2d0db4100a0ba76cb81687a94cdc332f23b40050` and `a49e0ad9aa54b17dcd3bc3881472761182f0eefd` shows `Refs: TKT-316ab` on each. `git diff-tree --name-status -r 2d0db4100` prints exactly four `M` rows — `apps/admin/src/app/tenant-onboard/passkey/page.tsx` (21 additions), `page.spec.tsx` (8 additions), `docs/sessions/2026-11-25.md` (12 additions) and this ticket (51 additions) — with no other path. The committed FA diff against the reopen base is zero lines (AC10 bar above), so the three other stub homes are byte-identical across the reopen.

Scoped static checks at the same HEAD (executed): `cd apps/admin && npx jest src/app/tenant-onboard/passkey/page.spec.tsx` → exit 0, `Test Suites: 1 passed, 1 total` / `Tests: 4 passed, 4 total` / `Ran all test suites matching src/app/tenant-onboard/passkey/page.spec.tsx.`; `npx eslint apps/admin/src/app/tenant-onboard/passkey/page.tsx apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx` → exit 0 (two non-fatal shared-toolchain notices: npm `Unknown project config "package-manager"` and ESLint's `.eslintignore` deprecation). Pre-existing full-app `admin:lint`, `tsc --noEmit` and `admin:test` failures stay disclosed from the earlier verification and were not re-run, repaired or attributed to this reopen.

Read-only gates re-run before this documentation edit: `node scripts/gate-doc-integrity.mjs` exit 0 — `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=303 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`; `node scripts/gate-session-stamp-order.mjs` exit 0 — `TOTAL: 2718 stamps across 83 file(s), 0 violation(s)`; `node scripts/gate-session-stamp-future.mjs` exit 0 — `TOTALS AHEAD=0 COMPARABLE=2717 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, `VERDICT: PASS`. No cluster or dev server was contacted.

### USER REVERSAL implementation verification (2026-11-25, frontend-dev)

Executed verbatim from the repository root under `set -euo pipefail` at final HEAD `dbc08a91cba4b22309ce595356cdb807f5dde343` (code commit `feat(admin): make PassKey walk controls navigate`, `Refs: TKT-316ab`). All 26 stated bars exit 0. AC9's "both controls disabled" clause is **superseded by addition by AC11**: AC9's four token-count bars and scoped jest were re-run and stay green, but the disabled assertions for the two walk controls are no longer operative. Every exit below was executed, not copied.

```
AC1 cut                       exit 0   SaaS-lane evidence-policy hits=0
AC2 cut                       exit 0   FA invented-policy-option hits=0
AC3 cut                       exit 0   FA ack-byte carrier hits=0
AC4 cut                       exit 0   FA passport-class hits=0
AC4 dispatch                  exit 0   allowlist hits=3 (C# IsTenantAdminRouteFor)
AC5 cut                       exit 0   frozen-lane residue hits=0
AC6 cut                       exit 0   FA add-on mutation hits=0; core seed-law markers s=1 m=1
AC6 dispatch                  exit 0   phase2-stub.spec.tsx green (1 suite / 3 tests); FA charge-token hits=0
AC7 cut                       exit 0   FA hits=0 gateway hits=0
AC7 dispatch                  exit 0   deposit/page.spec.tsx green (1 suite / 3 tests); FA deposit wire hits=0
AC8 cut                       exit 0   SaaS+gateway passkey hits=0; mockup test -f exit 0
AC8 dispatch                  exit 0   passkey/page.spec.tsx green (1 suite / 4 tests); all ten tokens present; SaaS+gateway hits=0
AC9 back token (page)         exit 0   grep -cF 'data-testid="passkey-back"' page.tsx -> 1
AC9 continue token (page)     exit 0   grep -cF 'data-testid="passkey-continue"' page.tsx -> 1
AC9 back token (spec)         exit 0   grep -cF "getByTestId('passkey-back')" page.spec.tsx -> 1
AC9 continue token (spec)     exit 0   grep -cF "getByTestId('passkey-continue')" page.spec.tsx -> 1
AC9 jest                      exit 0   Test Suites: 1 passed, 1 total / Tests: 4 passed, 4 total
AC10 SaaS+gateway             exit 0   hits=0
AC10 diff guard               exit 0   git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD -- assurance/ add-ons/ deposit/ -> 0 lines
AC11 back token (page)        exit 0   -> 1
AC11 continue token (page)    exit 0   -> 1
AC11 router.push count        exit 0   grep -cF 'router.push(' page.tsx -> 2
AC11 slug encode              exit 0   grep -cF 'slug=${encodeURIComponent(slug)}' page.tsx -> 2
AC11 jest + enabled + push    exit 0   Test Suites: 1 passed, 1 total / Tests: 4 passed, 4 total;
                                       spec asserts both controls ENABLED and both router.push targets with slug=demo-org
AC12 diff guard               exit 0   git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD -- assurance/ add-ons/ deposit/ -> 0 lines
AC12 SaaS+gateway             exit 0   hits=0
TOTAL                         26 bars, 26 exit 0, 0 failures
```

Scoped checks at the same HEAD (executed): `cd apps/admin && npx jest src/app/tenant-onboard/passkey/page.spec.tsx` → exit 0, `Test Suites: 1 passed, 1 total` / `Tests: 4 passed, 4 total` / `Ran all test suites matching src/app/tenant-onboard/passkey/page.spec.tsx.`; `npx eslint apps/admin/src/app/tenant-onboard/passkey/page.tsx apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx` → exit 0 (two non-fatal shared-toolchain notices: npm `Unknown project config "package-manager"` and ESLint's `.eslintignore` deprecation). Read-only gates re-run pre-append: `node scripts/gate-doc-integrity.mjs` exit 0 — `REGRESSION=0 HISTORICAL-DISCLOSED=305 PLACEHOLDER=1 UNDATED=1`, VERDICT PASS; `node scripts/gate-session-stamp-order.mjs` exit 0 — `2724 stamps across 83 file(s), 0 violations`, `2026-11-25.md` = 48 ordered stamps; `node scripts/gate-session-stamp-future.mjs` exit 0 — `AHEAD=0 COMPARABLE=2723 EXEMPT_OTHER_OFFSET=1`, VERDICT PASS. A session section is appended after this block and both stamp gates plus the doc-integrity gate are re-run post-append. No cluster or dev server was contacted. No AC ticked, no status flip, no code review grade and no close verdict filed by this lane.

### USER REVERSAL functional QA re-run at current HEAD `85a4b245f4575a2bcec6a42729e5d4c9e87ad2ae` (2026-11-25)

QA/testing lane re-ran all AC bars AC1–AC12 verbatim from the repository root under `set -euo pipefail`. `HEAD_AT_START` = `HEAD_AT_END` = `85a4b245f4575a2bcec6a42729e5d4c9e87ad2ae`; a first pass ran at `678f2968573f45e36d9286ab97d2b3487ddec656`, then two concurrent docs-only commits (`7a4ca71a9`, `85a4b245f`) advanced HEAD, so the complete set was re-executed at the final HEAD. Every exit below was executed, not copied: **27 bars, 27 exit 0, 0 failures**. AC9's "both controls disabled / zero navigation calls" clause is **superseded by addition by AC11** and is recorded here as annotation only: AC9's four exact token-count bars and its scoped jest were re-run and stay green, but the disabled/zero-navigation clause was not executed as an operative bar (AC11 now requires both controls enabled with live `router.push`). AC11's live-navigation bars and AC12's scope guard were executed verbatim; the corrected stub notice was verified by exact-string count.

```
AC1 cut                  exit 0   h=$(git grep -n 'evidence-policy' apps/admin/src/app/onboarding/ | wc -l || true); test "$h" -eq 0 -> hits=0
AC2 cut                  exit 0   x=$(git grep -n -iE 'auto.?review|mandatory.?signoff' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$x" -eq 0 -> hits=0
AC3 cut                  exit 0   x=$(git grep -n 'evidence-policy' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$x" -eq 0 -> hits=0
AC4 cut                  exit 0   x=$(git grep -n 'b2.org_admin_first' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$x" -eq 0 -> hits=0
AC4 dispatch (operative) exit 0   x=$(git grep -n 'IsTenantAdminRouteFor' apps/ops/AdminEdge/ | wc -l || true); test "$x" -ge 1 -> hits=3
AC4 invariants           exit 0   fence diff vs 55a0832df = 0 lines; source b2.org_admin_first outside docs = 0
AC5 cut                  exit 0   x=$(git grep -n -iE 'passkey|webauthn|evidence.?policy|deposit.?amount' apps/web/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$x" -eq 0 -> hits=0
AC5 dispatch diff        exit 0   git diff --name-only 55a0832df5369ab70eeecfbd983d680c15b88c9d HEAD -- apps/web/src/app/onboarding/ apps/gateway/src/tenant-journey/ -> 0 lines
AC6 cut                  exit 0   FA add-on mutation hits a=0; core seed-law markers s=1 m=1 (both test -f pass)
AC6 dispatch             exit 0   (cd apps/admin && npx jest src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx) > tmp/tkt316ab-addons-jest.out 2>&1; Test Suites: 1 passed, 1 total / Tests: 3 passed, 3 total / Ran all test suites; FA charge-token hits w=0
AC7 cut                  exit 0   f=0 g=0
AC7 dispatch             exit 0   (cd apps/admin && npx jest src/app/tenant-onboard/deposit/page.spec.tsx) > tmp/tkt316ab-deposit-jest.out 2>&1; Test Suites: 1 passed, 1 total / Tests: 3 passed, 3 total / Ran all test suites; FA deposit wire hits z=0
AC8 cut (operative)      exit 0   SaaS+gateway passkey hits n=0; mockup test -f pass
AC8 dispatch             exit 0   (cd apps/admin && npx jest src/app/tenant-onboard/passkey/page.spec.tsx) > tmp/tkt316ab-passkey-jest.out 2>&1; Test Suites: 1 passed, 1 total / Tests: 4 passed, 4 total / Ran all test suites; all eleven pinned tokens present; SaaS+gateway hits n=0
AC9 page back token      exit 0   test "$(grep -cF 'data-testid="passkey-back"' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -eq 1 -> 1
AC9 page continue token  exit 0   test "$(grep -cF 'data-testid="passkey-continue"' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -eq 1 -> 1
AC9 spec back token      exit 0   test "$(grep -cF 'getByTestId('"'"'passkey-back'"'"')' apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx)" -eq 1 -> 1
AC9 spec continue token  exit 0   test "$(grep -cF 'getByTestId('"'"'passkey-continue'"'"')' apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx)" -eq 1 -> 1
AC9 jest                 exit 0   Test Suites: 1 passed, 1 total / Tests: 4 passed, 4 total / Ran all test suites
AC9 disabled clause      ANNOTATION — superseded by AC11 (live, enabled controls); not executed as an operative bar
AC10 SaaS+gateway        exit 0   x=$(git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$x" -eq 0 -> hits=0
AC10 diff guard          exit 0   git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD -- apps/admin/src/app/tenant-onboard/assurance/ apps/admin/src/app/tenant-onboard/add-ons/ apps/admin/src/app/tenant-onboard/deposit/ -> 0 lines
AC11 page tokens         exit 0   page back=1 continue=1; grep -cF 'router.push(' -> 2 (ge 2); grep -cF 'slug=${encodeURIComponent(slug)}' -> 2 (ge 1)
AC11 spec navigation     exit 0   spec back=1 continue=1; .not.toBeDisabled()=2; settings push target=1; complete push target=1; toHaveBeenCalledTimes(0)=5
AC11 zero-call spies     exit 0   jest.spyOn(global, 'fetch')=1; jest.spyOn(tenantJourneyApi, 'patchTenant')=1; navigator.credentials.create=1; navigator.credentials.get=1; jest.spyOn(Storage.prototype, 'setItem')=1
AC11 corrected notice    exit 0   grep -cF 'no functionality. Every control is disabled' page.tsx -> 0; grep -cF 'only the walk navigation (Back / Continue to Complete) is live' page.tsx -> 1 (commit 9152c78a6)
AC11 jest                exit 0   Test Suites: 1 passed, 1 total / Tests: 4 passed, 4 total / Ran all test suites
AC12 diff guard          exit 0   git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD -- assurance/ add-ons/ deposit/ -> 0 lines
AC12 SaaS+gateway        exit 0   x=$(git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$x" -eq 0 -> hits=0
TOTAL                    27 executed bars, 27 exit 0, 0 failures
```

Direct scoped checks at the same HEAD (executed, separate from the AC bars): `cd apps/admin && npx jest src/app/tenant-onboard/passkey/page.spec.tsx` → exit 0, `Test Suites: 1 passed, 1 total` / `Tests: 4 passed, 4 total` / `Snapshots: 0 total` / `Ran all test suites matching src/app/tenant-onboard/passkey/page.spec.tsx.`; `npx eslint apps/admin/src/app/tenant-onboard/passkey/page.tsx apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx` → exit 0 (two non-fatal shared-toolchain notices: npm `Unknown project config "package-manager"` and ESLint's `.eslintignore` deprecation).

Commit/footer and landing-scope audit (executed): `git show -s --format='%H%n%s%n%b'` on `d131eefe8c118702d6d1b5320bc177fd673b3a2d`, `dbc08a91cba4b22309ce595356cdb807f5dde343`, `a6be3ccb74f41fcfc871d59b713a50e950cb9336`, `9152c78a661c7c7fe5840ac39fa810a434d98261` and `64b74b2773262f12ddfe546a0fda80c70f8c1be9` each carry `Refs: TKT-316ab`; `git log --` over all four in-scope stub paths shows this slice's five code-bearing commits (`13b150935`, `2d0db4100`, `d131eefe8`, `dbc08a91c`, `9152c78a6`) each with the same footer. `git diff-tree --name-status -r dbc08a91c` prints exactly two `M` rows — the two passkey files — with numstat `34/5` (page) and `23/7` (spec); `git diff-tree --name-status -r 9152c78a6` prints exactly two `M` rows — `page.tsx` (`1/1`) and `docs/sessions/2026-11-25.md` (`8/0`). Combined, the two code commits touch only the two passkey files plus the ticket/session docs. `git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD -- apps/admin/src/app/tenant-onboard/assurance/ apps/admin/src/app/tenant-onboard/add-ons/ apps/admin/src/app/tenant-onboard/deposit/` prints zero lines (AC10/AC12), so no other stub home moved in the functional reversal. The three foreign TKT-156e/f/g README rows swept by `d131eefe8` remain disclosed at session `2026-11-25T22:52:00+08:00`; this lane left them byte-identical and did not alter README, status, AC ticks, the parent map, the mockup or another ticket.

Pre-edit read-only gates at this HEAD (executed): `node scripts/gate-doc-integrity.mjs` → exit 0, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=305 PLACEHOLDER=1 UNDATED=1`, VERDICT PASS; `node scripts/gate-session-stamp-order.mjs` → exit 0, `TOTAL: 2727 stamps across 83 file(s), 0 violation(s)`, `2026-11-25.md` = 51 ordered stamps; `node scripts/gate-session-stamp-future.mjs` → exit 0, `TOTALS AHEAD=0 COMPARABLE=2726 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, VERDICT PASS. Pre-existing full-app `admin:lint`, `tsc --noEmit` and `admin:test` failures already disclosed above remain untouched and were not re-run or repaired. No cluster or dev server was contacted; no AC ticked, no status flipped, no lead-grade row filed and no close verdict recorded by this lane.

### AC13 implementation verification (2026-11-26, frontend-dev; code commit `d9c7e27392b185026c65bda0decf631c4aed1d96`)

Reproduction and fix (bugfix narrow-path record): the user reported "no step continues to it". At the pre-fix tree, `apps/admin/src/app/tenant-onboard/settings/page.tsx:197-202` (the `PRECONFIGURED_READONLY` Continue branch) pushed `/tenant-onboard/complete?slug=…` with label `Continue to Complete`, so the FA walk reached `complete/` directly and no step continued into `passkey/`. Fix: `settings/page.tsx:198` now pushes `` `/tenant-onboard/passkey?slug=${encodeURIComponent(key)}` `` and `:202` reads `Continue to PassKey`; `apps/admin/src/app/tenant-onboard/pages.spec.tsx:150,153,158` asserts the new label and push. The non-readonly branch is a `type="submit"` `Save settings` button with no Continue target and was left byte-identical; `data-testid="continue-step"`, button class/type and every other byte in both files are unchanged. The passkey page and its spec were not touched — their Back → settings / Continue → complete wiring stays green. No WebAuthn, fetch, write, persistence, new import, form or `href` was added.

All bars below were executed from the repository root under `set -euo pipefail` at pre-commit HEAD `e1a3184a105e1bb3022465cdf6da84f82c706734` with the two code files in the working tree; **35 bars, 35 exit 0, 0 failures** (7 AC13 bars + 28 AC1–AC12 bars):

```
AC13 grep passkey push             exit 0   grep -cF '/tenant-onboard/passkey?slug=${encodeURIComponent(' settings/page.tsx -> ge 1
AC13 spec label assertion          exit 0   exact `Continue to PassKey` assertion present (=1)
AC13 spec push assertion           exit 0   exact `'/tenant-onboard/passkey?slug=demo-org',` assertion present (=1)
AC13 settings spec jest            exit 0   Test Suites: 1 passed, 1 total / Tests: 6 passed, 6 total / Snapshots: 0 total / Ran all test suites matching src/app/tenant-onboard/pages.spec.tsx
AC13 passkey back push bar         exit 0   settings push in passkey/page.tsx =1
AC13 passkey continue push bar     exit 0   complete push in passkey/page.tsx =1
AC13 passkey spec both targets     exit 0   demo-org settings push =1; demo-org complete push =1
AC1 cut / AC2 cut / AC3 cut        exit 0   hits=0 / hits=0 / hits=0
AC4 cut / AC4 dispatch / invariants exit 0 hits=0 / allowlist hits=3 / fence diff=0, source class=0
AC5 cut / AC5 dispatch diff        exit 0   hits=0 / diff lines=0
AC6 cut / AC6 dispatch             exit 0   FA mutation=0, seed-law s=1 m=1 / charge-token hits=0, spec green
AC7 cut / AC7 dispatch             exit 0   FA=0 gateway=0 / deposit wire hits=0, spec green
AC8 cut / AC8 dispatch             exit 0   SaaS+gateway hits=0, mockup present / ten tokens present, SaaS+gateway hits=0
AC9 four exact tokens + jest       exit 0   page back=1 continue=1; spec back=1 continue=1; 1 suite / 4 tests
AC10 SaaS+gateway + diff guard     exit 0   hits=0 / diff lines=0
AC11 page tokens / spec navigation exit 0   back=1 continue=1 router.push>=2 slug-encode>=1 / enabled=2, both targets=1, zero-call=5
AC11 zero-call spies / notice/jest exit 0   five spies =1 each / old notice=0 new notice=1 / 1 suite / 4 tests
AC12 diff guard + SaaS+gateway     exit 0   diff lines=0 / hits=0
TOTAL                              35 bars, 35 exit 0, 0 failures
```

Scoped checks at the same state (executed): `npx eslint apps/admin/src/app/tenant-onboard/settings/page.tsx apps/admin/src/app/tenant-onboard/pages.spec.tsx` → exit 0 (two non-fatal shared-toolchain notices: npm `Unknown project config "package-manager"`, ESLint `.eslintignore` deprecation). `cd apps/admin && npx jest src/app/tenant-onboard/pages.spec.tsx` → exit 0, `Test Suites: 1 passed, 1 total`, `Tests: 6 passed, 6 total`; the new assertion is present in the file and all other settings assertions remain unchanged. `cd apps/admin && npx jest src/app/tenant-onboard/passkey/page.spec.tsx` → exit 0, `Test Suites: 1 passed, 1 total`, `Tests: 4 passed, 4 total`. Read-only gates re-run pre-append: `node scripts/gate-doc-integrity.mjs` exit 0 — `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=306 PLACEHOLDER=1 UNDATED=1`, VERDICT PASS; `node scripts/gate-session-stamp-order.mjs` exit 0 — `2743 stamps across 84 file(s), 0 violation(s)`; `node scripts/gate-session-stamp-future.mjs` exit 0 — `AHEAD=0 COMPARABLE=2742 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, VERDICT PASS. Code commit `d9c7e27392b185026c65bda0decf631c4aed1d96` carries the `Refs: TKT-316ab` footer and touches exactly the two code files (`5 insertions, 5 deletions`). No AC ticked, no `Status` flip, no code-review grade and no close verdict filed by this lane; no cluster or dev server contacted.

### QA/testing re-run at current HEAD `2373d007736f0cbcdf5977a0eafa8ad4e9958730` (2026-11-26)

QA/testing lane re-ran every operative AC bar AC1–AC13 verbatim from the repository root (`git rev-parse --show-toplevel`) under `set -euo pipefail` from a scratch script (not committed). `HEAD_AT_START` = `HEAD_AT_END` = `2373d007736f0cbcdf5977a0eafa8ad4e9958730` (no HEAD advance during the run). Every exit below was executed, not copied: **28 bars, 28 exit 0, 0 failures**. AC9's "both controls disabled / zero navigation calls" clause remains superseded by AC11 (recorded as annotation only); AC9's four exact token-count bars and its scoped passkey jest were executed. The three dispatch-state jest bars and the two scoped re-runs write their output to `tmp/tkt316ab-*-jest.out` (gitignored scratch).

```
AC1 cut:
$ h=$(git grep -n 'evidence-policy' apps/admin/src/app/onboarding/ | wc -l || true); test "$h" -eq 0
$ echo "AC1 cut-state: SaaS-lane evidence-policy hits=$h"
-> exit 0; output: AC1 cut-state: SaaS-lane evidence-policy hits=0

AC2 cut:
$ x=$(git grep -n -iE 'auto.?review|mandatory.?signoff' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$x" -eq 0
-> exit 0; output: AC2 cut-state: FA invented-policy-option hits=0

AC3 cut:
$ x=$(git grep -n 'evidence-policy' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$x" -eq 0
-> exit 0; output: AC3 cut-state: FA ack-byte carrier hits=0

AC4 cut:
$ x=$(git grep -n 'b2.org_admin_first' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$x" -eq 0
-> exit 0; output: AC4 cut-state: FA passport-class hits=0

AC4 dispatch (operative C# token):
$ x=$(git grep -n 'IsTenantAdminRouteFor' apps/ops/AdminEdge/ | wc -l || true); test "$x" -ge 1
-> exit 0; output: AC4 dispatch: allowlist hits=3

AC4 invariants:
$ d=$(git diff --name-only 55a0832df5369ab70eeecfbd983d680c15b88c9d HEAD -- apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs | wc -l || true); test "$d" -eq 0
$ c=$(git grep -n 'b2.org_admin_first' -- ':!docs' | wc -l || true); test "$c" -eq 0
-> exit 0; output: AC4 invariants: fence diff lines=0; source b2.org_admin_first outside docs=0

AC5 cut:
$ x=$(git grep -n -iE 'passkey|webauthn|evidence.?policy|deposit.?amount' apps/web/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$x" -eq 0
-> exit 0; output: AC5 cut-state: frozen-lane residue hits=0

AC5 dispatch diff:
$ d=$(git diff --name-only 55a0832df5369ab70eeecfbd983d680c15b88c9d HEAD -- apps/web/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$d" -eq 0
-> exit 0; output: AC5 dispatch diff lines=0

AC6 cut:
$ P='apps/admin/src/app/tenant-onboard/add-ons'; S='apps/core/cmd/provision-catalog/seed.go'; M='apps/core/internal/catalogprovision/market_seed.go'; test -f "$S"; test -f "$M"
$ a=$(git grep -n -iE "type='addon'|addon.?seed|Stripe" "$P" | wc -l || true); test "$a" -eq 0
$ s=$(grep -cF "never a type='addon' row" "$S" || true); test "$s" -ge 1
$ m=$(grep -cF "no type='addon' row" "$M" || true); test "$m" -ge 1
-> exit 0; output: AC6 cut-state: FA add-on mutation hits=0; core seed-law markers s=1 m=1

AC6 dispatch (verbatim bar plus output readback):
$ S='apps/admin/src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx'; test -f "$S"
$ (cd apps/admin && npx jest src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx) > tmp/tkt316ab-addons-jest.out 2>&1
$ test -s tmp/tkt316ab-addons-jest.out; grep -qF 'Test Suites: 1 passed, 1 total' tmp/tkt316ab-addons-jest.out
$ t=$(grep -cE '^Tests:[[:space:]]+[1-9][0-9]* passed, [1-9][0-9]* total' tmp/tkt316ab-addons-jest.out || true); test "$t" -eq 1
$ grep -qF 'Ran all test suites' tmp/tkt316ab-addons-jest.out
$ w=$(git grep -n -iE 'stripe\.checkout|createCheckoutSession|chargeAddon|addonCharge' apps/admin/src/app/tenant-onboard/add-ons/ | wc -l || true); test "$w" -eq 0
-> exit 0; output: AC6 dispatch-state: implementer-owned spec green; FA charge-token hits=0
   Test Suites: 1 passed, 1 total / Tests: 3 passed, 3 total / Ran all test suites matching src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx.

AC7 cut:
$ f=$(git grep -n -iE 'deposit.?amount' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$f" -eq 0
$ g=$(git grep -n -iE 'deposit.?amount' apps/gateway/src/tenant-journey/ | wc -l || true); test "$g" -eq 0
-> exit 0; output: AC7 cut-state: FA hits=0 gateway hits=0

AC7 dispatch (verbatim bar plus output readback):
$ S='apps/admin/src/app/tenant-onboard/deposit/page.spec.tsx'; test -f "$S"
$ (cd apps/admin && npx jest src/app/tenant-onboard/deposit/page.spec.tsx) > tmp/tkt316ab-deposit-jest.out 2>&1
$ test -s tmp/tkt316ab-deposit-jest.out; grep -qF 'Test Suites: 1 passed, 1 total' tmp/tkt316ab-deposit-jest.out
$ t=$(grep -cE '^Tests:[[:space:]]+[1-9][0-9]* passed, [1-9][0-9]* total' tmp/tkt316ab-deposit-jest.out || true); test "$t" -eq 1
$ z=$(git grep -n -E 'deposit_amount|depositAmount|chargeDeposit' apps/admin/src/app/tenant-onboard/ | wc -l || true); test "$z" -eq 0
-> exit 0; output: AC7 dispatch-state: spec green; FA deposit wire hits=0
   Test Suites: 1 passed, 1 total / Tests: 3 passed, 3 total / Ran all test suites matching src/app/tenant-onboard/deposit/page.spec.tsx.

AC8 cut (operative SaaS+gateway):
$ M='docs/design/tenant-admin-onboard/tenant-admin-onboard-passkey.html'
$ n=$(git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$n" -eq 0
$ test -f "$M"
-> exit 0; output: AC8 cut-state: SaaS+gateway passkey hits=0; mockup present

AC8 dispatch (verbatim bar, all eleven token/count greps):
$ S='apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx'; test -f "$S"
$ (cd apps/admin && npx jest src/app/tenant-onboard/passkey/page.spec.tsx) > tmp/tkt316ab-passkey-jest.out 2>&1
$ test -s tmp/tkt316ab-passkey-jest.out; grep -qF 'Test Suites: 1 passed, 1 total' tmp/tkt316ab-passkey-jest.out
$ t=$(grep -cE '^Tests:[[:space:]]+[1-9][0-9]* passed, [1-9][0-9]* total' tmp/tkt316ab-passkey-jest.out || true); test "$t" -eq 1
$ grep -qF 'Ran all test suites' tmp/tkt316ab-passkey-jest.out
$ e=$(grep -cF "getByTestId('passkey-enable')" "$S" || true); test "$e" -ge 1
$ d=$(grep -cF "getByTestId('passkey-devices')" "$S" || true); test "$d" -ge 1
$ ad=$(grep -cF "getByTestId('passkey-add-device')" "$S" || true); test "$ad" -ge 1
$ rd=$(grep -cF "getByTestId('passkey-remove-device')" "$S" || true); test "$rd" -ge 1
$ dis=$(grep -cF 'toBeDisabled' "$S" || true); test "$dis" -ge 1
$ zi=$(grep -cF "querySelectorAll('input')" "$S" || true); test "$zi" -ge 1
$ f=$(grep -cF "jest.spyOn(global, 'fetch')" "$S" || true); test "$f" -ge 1
$ c=$(grep -cF 'navigator.credentials' "$S" || true); test "$c" -ge 1
$ w=$(grep -cF 'patchTenant' "$S" || true); test "$w" -ge 1
$ z=$(grep -cF 'toHaveBeenCalledTimes(0)' "$S" || true); test "$z" -ge 1
$ n=$(git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$n" -eq 0
-> exit 0; output: AC8 dispatch-state: all ten tokens present; SaaS+gateway hits=0
   Test Suites: 1 passed, 1 total / Tests: 4 passed, 4 total / Ran all test suites matching src/app/tenant-onboard/passkey/page.spec.tsx.

AC9 four token counts:
$ test "$(grep -cF 'data-testid="passkey-back"' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -eq 1
$ test "$(grep -cF 'data-testid="passkey-continue"' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -eq 1
$ test "$(grep -cF 'getByTestId('"'"'passkey-back'"'"')' apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx)" -eq 1
$ test "$(grep -cF 'getByTestId('"'"'passkey-continue'"'"')' apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx)" -eq 1
-> exit 0; output: AC9 four exact token counts =1

AC9 scoped jest (disabled clause superseded by AC11, annotation only):
$ (cd apps/admin && npx jest src/app/tenant-onboard/passkey/page.spec.tsx)
-> exit 0; output: Test Suites: 1 passed, 1 total / Tests: 4 passed, 4 total / Ran all test suites matching src/app/tenant-onboard/passkey/page.spec.tsx.

AC10:
$ x=$(git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$x" -eq 0
$ d=$(git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD -- apps/admin/src/app/tenant-onboard/assurance/ apps/admin/src/app/tenant-onboard/add-ons/ apps/admin/src/app/tenant-onboard/deposit/ | wc -l || true); test "$d" -eq 0
-> exit 0; output: AC10 SaaS+gateway hits=0; reopen-base FA diff lines=0

AC11 page tokens:
$ test "$(grep -cF 'data-testid="passkey-back"' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -eq 1
$ test "$(grep -cF 'data-testid="passkey-continue"' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -eq 1
$ b=$(grep -cF 'router.push(' apps/admin/src/app/tenant-onboard/passkey/page.tsx); test "$b" -ge 2
$ s=$(grep -cF 'slug=${encodeURIComponent(slug)}' apps/admin/src/app/tenant-onboard/passkey/page.tsx); test "$s" -ge 1
-> exit 0; output: AC11 back=1 continue=1 router.push=2 slug-encode=2

AC11 spec navigation + zero-call spies + corrected notice:
$ S='apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx'
$ en=$(grep -cF '.not.toBeDisabled()' "$S"); test "$en" -eq 2
$ se=$(grep -cF "'/tenant-onboard/settings?slug=demo-org'," "$S"); test "$se" -eq 1
$ co=$(grep -cF "'/tenant-onboard/complete?slug=demo-org'," "$S"); test "$co" -eq 1
$ z=$(grep -cF 'toHaveBeenCalledTimes(0)' "$S"); test "$z" -ge 5
$ fe=$(grep -cF "jest.spyOn(global, 'fetch')" "$S"); test "$fe" -eq 1
$ pt=$(grep -cF "jest.spyOn(tenantJourneyApi, 'patchTenant')" "$S"); test "$pt" -eq 1
$ cr=$(grep -cF 'navigator.credentials.create' "$S"); test "$cr" -ge 1
$ cg=$(grep -cF 'navigator.credentials.get' "$S"); test "$cg" -ge 1
$ st=$(grep -cF "jest.spyOn(Storage.prototype, 'setItem')" "$S"); test "$st" -eq 1
$ old=$(grep -cF 'no functionality. Every control is disabled' apps/admin/src/app/tenant-onboard/passkey/page.tsx || true); test "$old" -eq 0
$ new=$(grep -cF 'only the walk navigation (Back / Continue to Complete) is live' apps/admin/src/app/tenant-onboard/passkey/page.tsx || true); test "$new" -eq 1
-> exit 0; output: AC11 enabled=2 settings=1 complete=1 zero-call=5 spies fe=1 pt=1 cr=1 cg=1 st=1 old=0 new=1

AC11 scoped jest:
$ (cd apps/admin && npx jest src/app/tenant-onboard/passkey/page.spec.tsx)
-> exit 0; output: Test Suites: 1 passed, 1 total / Tests: 4 passed, 4 total / Ran all test suites matching src/app/tenant-onboard/passkey/page.spec.tsx.

AC12:
$ d=$(git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD -- apps/admin/src/app/tenant-onboard/assurance/ apps/admin/src/app/tenant-onboard/add-ons/ apps/admin/src/app/tenant-onboard/deposit/ | wc -l || true); test "$d" -eq 0
$ x=$(git grep -n -iE 'passkey|webauthn|navigator\.credentials' apps/admin/src/app/onboarding/ apps/gateway/src/tenant-journey/ | wc -l || true); test "$x" -eq 0
-> exit 0; output: AC12 diff lines=0; hits=0

AC13 grep passkey push (settings page):
$ test "$(grep -cF '/tenant-onboard/passkey?slug=${encodeURIComponent(' apps/admin/src/app/tenant-onboard/settings/page.tsx)" -ge 1
-> exit 0; output: AC13 settings passkey push count=1

AC13 spec label assertion:
$ test "$(grep -cF "expect(continueButton.textContent).toBe('Continue to PassKey')" apps/admin/src/app/tenant-onboard/pages.spec.tsx)" -eq 1
-> exit 0; output: AC13 spec Continue to PassKey assertion present

AC13 spec push assertion:
$ test "$(grep -cF "'/tenant-onboard/passkey?slug=demo-org'," apps/admin/src/app/tenant-onboard/pages.spec.tsx)" -eq 1
-> exit 0; output: AC13 spec passkey push assertion present

AC13 settings spec jest:
$ cd apps/admin && npx jest src/app/tenant-onboard/pages.spec.tsx
-> exit 0; output: Test Suites: 1 passed, 1 total / Tests: 6 passed, 6 total / Snapshots: 0 total / Time: 0.87 s / Ran all test suites matching src/app/tenant-onboard/pages.spec.tsx.

AC13 passkey Back -> settings push bar:
$ test "$(grep -cF '/tenant-onboard/settings?slug=${encodeURIComponent(' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -eq 1
-> exit 0; output: AC13 passkey Back -> settings push =1

AC13 passkey Continue -> complete push bar:
$ test "$(grep -cF '/tenant-onboard/complete?slug=${encodeURIComponent(' apps/admin/src/app/tenant-onboard/passkey/page.tsx)" -eq 1
-> exit 0; output: AC13 passkey Continue -> complete push =1

AC13 passkey spec both targets:
$ S='apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx'
$ a=$(grep -cF "'/tenant-onboard/settings?slug=demo-org'," "$S"); test "$a" -eq 1
$ b=$(grep -cF "'/tenant-onboard/complete?slug=demo-org'," "$S"); test "$b" -eq 1
-> exit 0; output: AC13 passkey spec settings=1 complete=1

TOTAL: 28 bars, 28 exit 0, 0 failures; HEAD_AT_START = HEAD_AT_END = 2373d007736f0cbcdf5977a0eafa8ad4e9958730
```

Commit/footer and landing-scope audit (executed): `git show -s --format='%H%n%s%n%b'` on `2373d007736f0cbcdf5977a0eafa8ad4e9958730` (AC13 ruling), `d9c7e27392b185026c65bda0decf631c4aed1d96` (code) and `ae67d6479286890d4478fdd12c5695a28fc1a185` (evidence) each carry `Refs: TKT-316ab`. `git diff-tree --name-status -r d9c7e2739` prints exactly two `M` rows — `apps/admin/src/app/tenant-onboard/pages.spec.tsx` (3/3) and `apps/admin/src/app/tenant-onboard/settings/page.tsx` (2/2), 5 insertions / 5 deletions total; `git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD --` the three other stub dirs plus `apps/web/src/app/onboarding/` and `apps/gateway/src/tenant-journey/` prints zero lines, so no other stub home, frozen lane or gateway byte moved in this reachability fix.

Scoped static checks at the same HEAD (executed): `npx eslint apps/admin/src/app/tenant-onboard/settings/page.tsx apps/admin/src/app/tenant-onboard/pages.spec.tsx` → exit 0 (two non-fatal shared-toolchain notices: npm `Unknown project config "package-manager"` and ESLint's `.eslintignore` deprecation). Direct scoped re-runs: `cd apps/admin && npx jest src/app/tenant-onboard/pages.spec.tsx` → exit 0, `Test Suites: 1 passed, 1 total` / `Tests: 6 passed, 6 total`; `cd apps/admin && npx jest src/app/tenant-onboard/passkey/page.spec.tsx` → exit 0, `Test Suites: 1 passed, 1 total` / `Tests: 4 passed, 4 total`.

Read-only gates re-run before this documentation edit (executed): `node scripts/gate-doc-integrity.mjs` exit 0 — `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=306 PLACEHOLDER=1 UNDATED=1`, VERDICT PASS; `node scripts/gate-session-stamp-order.mjs` exit 0 — `TOTAL: 2744 stamps across 84 file(s), 0 violation(s)`; `node scripts/gate-session-stamp-future.mjs` exit 0 — `TOTALS AHEAD=0 COMPARABLE=2743 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, VERDICT PASS. The three foreign TKT-156e/f/g README rows swept by `d131eefe8`, the prior misattribution and the corpus-wide lint/tsc/test failures remain disclosed owner follow-ups and were neither repaired nor attributed here. No cluster, Postgres venue or dev server was contacted; no AC ticked, no `Status` flip, no code-review grade and no close verdict filed by this lane.

## Audit (QA result + close-out)
| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-25 | frontend-qa (testing/QA lane) | AC1–AC8 bars verbatim at current HEAD `9d337531b91c1a7d0372727d39edba805ad88ea0` + three scoped jest specs from `apps/admin` | PASS — all fourteen AC bars exit 0 (AC1/2/3/4/5 cut hits=0; AC4 dispatch allowlist hits=3; AC4 invariants fence diff=0 and source `b2.org_admin_first` outside docs=0; AC5 frozen diff 0 lines; AC6 cut `a=0 s=1 m=1`; AC7 cut `f=0 g=0`; AC8 operative cut `n=0` with mockup present; AC6/7/8 dispatch jest green with charge hits=0, deposit-wire hits=0, ten passkey tokens present, SaaS+gateway hits=0). Scoped jest: `phase2-stub.spec.tsx` exit 0 (1 suite / 3 tests), `deposit/page.spec.tsx` exit 0 (1 suite / 3 tests), `passkey/page.spec.tsx` exit 0 (1 suite / 4 tests). Full command + exit + output recorded in `## Verification` above. |
| 2026-11-25 | frontend-qa (static/QA lane) | scoped `npx eslint` on the six landed files; commit/footer + foreign-line audit; read-only gates | PASS — scoped eslint exit 0 (two non-fatal shared-toolchain config warnings); `13b150935`, `a9cc94b8a`, `9d337531b` each carry `Refs: TKT-316ab`; `13b150935` = six `A` files, 441 insertions / 0 deletions, all absent from parent (no foreign line); `node scripts/gate-doc-integrity.mjs` exit 0 `REGRESSION=0 HISTORICAL-DISCLOSED=302 PLACEHOLDER=1 UNDATED=1`; `node scripts/gate-session-stamp-order.mjs` exit 0 (`0 violations`); `node scripts/gate-session-stamp-future.mjs` exit 0 (`AHEAD=0`). Corpus-wide `admin:lint` / `tsc --noEmit` / `admin:test` failures disclosed as pre-existing and byte-verified against dispatch base `55a0832df` — see `## Verification`; not repaired here. |
| 2026-11-25 | frontend-lead | **Code review (QA stage) — grade A** | ACCEPT — A floor met; independent reviewer, not the implementer. **Preconditions:** (1) `git status --short --` on the ticket, the session file and `apps/admin/src/app/tenant-onboard/` is empty; (2) every in-scope file landed under `Refs: TKT-316ab` — promotion `6b4f1e8f`, code `13b150935`, evidence `a9cc94b8a`, AC reconciliation `9d337531b`, QA `3537ef56` — and `13b150935` is six `A` rows / 441 insertions / 0 deletions with all six paths absent from its parent (foreign-line-free); (3) this reviewer re-ran all fourteen AC bars (all exit 0), the three scoped jest specs (1 suite/3 tests, 1/3, 1/4), scoped `npx eslint` on the six files (exit 0), `node scripts/gate-doc-integrity.mjs` (exit 0, `REGRESSION=0`) and both stamp gates (exit 0). **A Quality A** — `assurance/page.tsx:11-21`, `deposit/page.tsx:11-21` and `passkey/page.tsx:17-30` use the established `@/app/onboarding/wizard-ui` token set (all twelve imported symbols exported by `wizard-ui.ts`) in server components, matching sibling `fees/page.tsx`; the three specs follow the 25-file admin `.spec.tsx` `@ts-nocheck` convention with a recorded reason and removal trigger at `phase2-stub.spec.tsx:1-4`; TODO/FIXME/unwired grep zero, no dead code or invented styles. **B Pragmatic A** — one landing commit, six new files only, no re-implementation of TKT-371's `add-ons/page.tsx` (the new `phase2-stub.spec.tsx` is a consumer-only residue proof); the S8 zero-option placeholder is correct because no dated product-approved list was named (Decision log 2026-11-25), no speculative abstraction or drive-by. **C Secure A** — no `fetch(` / `patchTenant` / `navigator.credentials` / storage write / rpId / attestation / PRF value in the three production pages; the only such grep hits are negating prose at `deposit/page.tsx:6-7,24` and `passkey/page.tsx:11-12,106`; FA fence byte-identical to dispatch base `55a0832df` (0 diff lines), source-level `b2.org_admin_first` outside docs 0, zero SaaS/web/gateway bytes (AC1/AC5/AC8 counts 0); no credential/PII rendered. **D Production-grade A** — both modes exercised statically/offline: hermetic jest/jsdom inert-stub mode over the same components with no DSN or service (all three specs green) and real FA route construction at `tenant-onboard/{assurance,deposit,passkey}/page.tsx` beside the existing FA siblings behind the unchanged `IsTenantAdminRouteFor` admit (`AdminEdgeApplicationBuilderExtensions.cs:305`, `AdminEdgeMiddleware.cs:120`); deliberately stub-only by ruling (R8/R9/R10 and the 2026-11-25 decision log) so there is no live mode to wire — this is the stated reason a prod-adapter seam does not exist; fail-closed by construction (disabled controls, no handlers, no persistence), no new config/env, deployable as committed; no dev server or cluster started, per the static/offline review constraint. **E Testability A** — three deterministic specs with the exact pinned testids, `toBeDisabled`, zero-input assertions and zero-call spies over `fetch` / `patchTenant` / `Storage.setItem` / `navigator.credentials`; `passkey/page.spec.tsx:18-29` installs a local `toBeDisabled` matcher asserting the real `HTMLButtonElement.disabled` because jest-dom is absent; all AC bars mechanical (14/14 exit 0). **F Goal & Scope A** — all four Phase-2 stub homes delivered: S8 zero-option placeholder, add-ons residue spec, inert deposit readout, inert PassKey enable/device list; no seed/charge/wire/SaaS/web/gateway byte, no stub pretending to be live, R1–R10 traced; ACs intentionally unticked and `Status: open` is correct for a stub HOME. **G Hygiene A** — scoped eslint exit 0 with `@typescript-eslint/no-deprecated: error` active for these paths (`eslint.config.mjs:53`), doc-integrity exit 0 `REGRESSION=0`, both stamp gates exit 0; one non-blocking disclosed nit: `catalogue` at `phase2-stub.spec.tsx:8,37` carried over from TKT-371's pinned `static catalogue` vocabulary in a comment and a test title — correction must ride a separate authorized commit per `AGENTS.md:18` (never a drive-by) and is not a G-bar blocker (no deprecated API, zero lint/compiler findings in touched paths); corpus-wide admin lint/tsc/test failures remain pre-existing, byte-verified against `55a0832df` with owners recorded in `## Verification`. Grade A not A+: every bar cleared with executed evidence, no exemplary delivery beyond the pinned contract. |
| 2026-11-25 | devops-qa | `node scripts/gate-doc-integrity.mjs` (final read-only gate; no `--fix`, no write under `docs/`) | PASS — exit 0; TOTALS `REGRESSION=0 HISTORICAL-DISCLOSED=302 PLACEHOLDER=1 UNDATED=1`; VERDICT: `PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.`; no REGRESSION naming TKT-316ab; L8 `codeReviewRecord()` accepts the `frontend-lead` `Code review (QA stage) — grade A` row (code-review token, `-lead` owner and passing `grade A` all true; A Quality, B Pragmatic, C Secure, D Production-grade, E Testability, F Goal & Scope and G Hygiene tokens all present). Read-only — no AC tick, no status flip, no close verdict. |
| 2026-11-25 | frontend-lead | **Lead close verdict — TKT-316ab `open` → `done`** | PASS — CLOSE. ACs 8/8 ticked, each with recorded executed evidence in `## Verification` (14/14 operative AC states green at `9d337531b`; QA re-run, code-review re-run and final gate at `2723dec43`). QA gates: all fourteen AC bars exit 0, three scoped jest specs green (1 suite / 3 tests, 1 / 3, 1 / 4), scoped `npx eslint` exit 0 on all six landed files, commit/footer + foreign-line audit clean. Code review: `frontend-lead` **grade A** (`A` floor met; independent of the implementer), all seven criteria at A, filed in the row above. Final doc-integrity gate (`devops-qa`, read-only) exit 0 — `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=302 PLACEHOLDER=1 UNDATED=1`, VERDICT PASS; L8 accepts the `frontend-lead` code-review row (`grade A` + `-lead` owner). All seven landings carry `Refs: TKT-316ab`: `6b4f1e8f` (promotion `open`), `13b150935` (code — six FA-only files), `a9cc94b8a` (verification evidence), `9d337531b` (post-landing AC reconciliation), `3537ef56` (QA gates), `3031abe79` (QA-stage code review grade A), `2723dec43` (final doc-integrity gate). Status flipped and mirrored in the README index row and the parent TKT-316 build-slice map `AB` row in this same commit. Close-out owned by `frontend-lead`, not the implementer; no cluster or dev server contacted. |
| 2026-11-25 | **USER-DIRECTED REOPEN: `done → in-progress`, no new ticket.** User: "no new ticket. reopen and impl". The landed PassKey stub omitted the mockup's Back and Continue footer controls; the AC8 token set pinned enable/devices/add/remove but not navigation, so the gap passed grading. Reopen to add inert `passkey-back` / `passkey-continue` controls to the FA stub page + spec with by-addition AC9/AC10; no new ticket, no re-scope of the other three stub homes, no WebAuthn/fetch/write/router navigation, no ADR value decided. | The mockup `tenant-admin-onboard-passkey.html:527-530` carries disabled Back / Continue: Complete (stub); the implemented page ends without them. A fresh ticket would fragment one stub's completion across two close bars; the user explicitly rejected that. AC9 mechanically pins both controls and their disabled/zero-navigation assertions; AC10 confines the reopen to the passkey page/spec and preserves the FA fence. | **Cut a new follow-up ticket** (rejected by the user). **Edit code under the closed ticket without reopening** (rejected: close gates must be re-run). **Make the controls live navigation** (rejected: stub-only R10, no walk mutation). |
| 2026-11-25 | frontend-qa (testing/QA lane — reopen re-run) | AC1–AC10 bars verbatim at current HEAD `74da69010e53d2d098ab822e25fff888e77933e3` (15 executed bars) | PASS — every bar exit 0. AC1 cut hits=0; AC2 cut hits=0; AC3 cut hits=0; AC4 cut hits=0; AC4 dispatch allowlist hits=3; AC4 invariants fence diff=0 and source `b2.org_admin_first` outside docs=0; AC5 cut hits=0 and dispatch diff=0 lines; AC6 cut `a=0 s=1 m=1`; AC6 dispatch jest 1 suite / 3 tests, charge hits=0; AC7 cut `f=0 g=0`, dispatch jest 1 suite / 3 tests, deposit-wire hits=0; AC8 cut SaaS+gateway hits=0 with mockup present, dispatch jest 1 suite / 4 tests with all eleven tokens present and SaaS+gateway hits=0; AC9 four exact token counts =1, scoped jest 1 suite / 4 tests, both nav controls asserted disabled with five zero-call assertions and zero router/href/form/navigate hits; AC10 SaaS+gateway hits=0 and corrected reopen-base diff = 0 lines. Superseded `6b4f1e8f` base still yields 253 lines, recorded as evidence, not an operative bar. Full command plus exit plus output in `## Verification` above. No AC ticked. |
| 2026-11-25 | frontend-qa (static/QA lane — reopen re-run) | commit/footer + landing-scope audit; scoped jest and eslint; read-only gates | PASS — `e34e46a5`, `2d0db410`, `a49e0ad9` each carry `Refs: TKT-316ab`; `git diff-tree --name-status -r 2d0db4100` prints exactly four `M` rows (the two passkey files plus this ticket and the session file), 21/0 and 8/0 code lines, no other path; `git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD --` the three stub dirs = 0 lines. Direct scoped jest exit 0 (1 suite / 4 tests); scoped `npx eslint` on the two passkey files exit 0 (two non-fatal shared-toolchain notices). Pre-append read-only gates: `node scripts/gate-doc-integrity.mjs` exit 0 `REGRESSION=0 HISTORICAL-DISCLOSED=303 PLACEHOLDER=1 UNDATED=1` VERDICT PASS; `node scripts/gate-session-stamp-order.mjs` exit 0 `2718 stamps / 83 files, 0 violations`; `node scripts/gate-session-stamp-future.mjs` exit 0 `AHEAD=0 COMPARABLE=2717 EXEMPT_OTHER_OFFSET=1`. Pre-existing full-app lint/tsc/test failures remain disclosed and untouched. |
| 2026-11-25 (reopen) | frontend-lead | **Code review (QA stage) — grade A** (reopen of the two inert PassKey navigation controls; reviewer independent of implementer `frontend-dev`) | ACCEPT — A floor met on all seven criteria; no REQUESTED-CHANGES. **Preconditions:** (1) `git status --short --` on the ticket, the two passkey files and `docs/sessions/2026-11-25.md` is empty; (2) reopen `e34e46a5`, code `2d0db410`, AC10 fix `a49e0ad9`, QA `f870b526` and the original landings `13b150935` / `a9cc94b8a` / `9d337531b` / `3537ef56` / `3031abe79` / `2723dec43` all carry `Refs: TKT-316ab`; `git diff-tree --numstat -r 2d0db410` = exactly four `M` rows with `21/0` code, `8/0` spec, `12/0` session, `51/0` ticket; (3) all AC1–AC10 bars re-run green (all cut hits 0, AC4 allowlist hits 3, AC6 cut `a=0 s=1 m=1`, AC9 four token counts exactly 1, AC10 reopen-base diff 0 lines), scoped passkey jest 1 suite / 4 tests, scoped `npx eslint` exit 0, `node scripts/gate-doc-integrity.mjs` exit 0 `REGRESSION=0`, both stamp gates exit 0. **A Quality A** — `apps/admin/src/app/tenant-onboard/passkey/page.tsx:119-138` reproduces the mockup footer (`docs/design/tenant-admin-onboard/tenant-admin-onboard-passkey.html:526-530`: disabled `Back`, `Continue: Complete (stub)`) inside the established `wzField` wrapper with the already-imported `wzBtn` / `wzBtnSecondary` tokens (`page.tsx:17-30`) and the sibling `flex gap-3 max-[400px]:flex-col` responsive pattern; no new import, no dead code, no debug leftover. **B Pragmatic A** — the reopen touches only 21 insertions in the page and 8 in the spec; two inert controls, no re-implementation of the other three stub homes (`git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD -- assurance/ add-ons/ deposit/` = 0 lines), no speculative abstraction or drive-by. **C Secure A** — both controls are `type="button"` with `disabled` and no handler; an added-line scan for `router`, `href=`, `<form`, `navigate(`, `fetch(`, `navigator.credentials`, `onClick` and storage writes returns none; the FA fence is byte-identical to dispatch base `55a0832df` (0 diff lines), source-level `b2.org_admin_first` outside docs is 0, and no credential, PII or ADR value is introduced. **D Production-grade A** — both modes exercised offline: hermetic jest/jsdom on the stub (1 suite / 4 tests, no DSN or service) and the FA route as committed behind the unchanged `IsTenantAdminRouteFor` admit (`AdminEdgeApplicationBuilderExtensions.cs:305`); the reopen is deliberately stub-only under R10 and the user ruling, which is the stated reason no live-adapter seam exists; fail-closed disabled controls, no new config/env, deployable as committed. **E Testability A** — `page.spec.tsx:84-91` resolves both controls by the exact pinned testids, asserts `toBeDisabled` with the file's existing local matcher (`:18-29`) and clicks both inside the existing zero-call spy test; five `toHaveBeenCalledTimes(0)` assertions cover fetch / credentials create / get / patchTenant / storage; the jest run is deterministic and green. **F Goal & Scope A** — AC9's four exact-token bars exit 0 and AC10's SaaS+gateway hits are 0 with a zero-line reopen-scope diff; no SaaS, web or gateway byte, no other stub home changed, no stub masquerading as live (STUB notice at `page.tsx:32-33`, disabled controls, `Continue: Complete (stub)`), no ADR value decided. **G Hygiene A** — scoped `npx eslint` exit 0 on both files (only two non-fatal shared-toolchain notices), no deprecated API in the touched paths, `node scripts/gate-doc-integrity.mjs` exit 0 with `REGRESSION=0`, both stamp gates exit 0; US English throughout; the pre-existing British spelling `catalogue` in another file is an owner follow-up, not this slice. No AC tick, status flip or close verdict by this review. |
| 2026-11-25 | devops-qa | `node scripts/gate-doc-integrity.mjs` (final read-only gate for the reopen; no `--fix`, no write under `docs/`) | PASS — exit 0; TOTALS `REGRESSION=0 HISTORICAL-DISCLOSED=303 PLACEHOLDER=1 UNDATED=1`; VERDICT `PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` No REGRESSION naming TKT-316ab: the gate output contains zero `TKT-316ab` mentions and reports `REGRESSION findings — BLOCK (exit 1) — 0`. L8 `codeReviewRecord()` sees the reopen code-review row: the `2026-11-25 (reopen)` row's `frontend-lead` Owner cell satisfies the `-lead` token, and that same row carries the `Code review` token and the `grade A` passing token, so all three conjuncts hold on one row. Advisory corpus-wide findings (TKT-353 scope clarity; `\|`-in-code decision-log false positives) are foreign and were left byte-identical. Read-only — no AC9/AC10 tick, no `Status` flip, no close verdict; close remains lead-owned. |
| 2026-11-25 | frontend-lead | **Lead close verdict — TKT-316ab reopen `in-progress` → `done` (final close-out)** | PASS — CLOSE. **ACs 10/10 ticked** — AC1–AC10 each carry recorded executed evidence across the original and reopen `## Verification` blocks (14/14 operative AC states at `9d337531b`; 15/15 reopen bars at `74da69010`; AC9 four exact token counts = 1 with scoped passkey jest 1 suite / 4 tests; AC10 SaaS+gateway hits = 0 and reopen-base diff 0 lines). QA gates: reopen QA/testing 15 bars all exit 0; scoped passkey jest 1 suite / 4 tests; scoped `npx eslint` exit 0 on the two passkey files; original QA bars and three scoped specs green; pre-existing corpus-wide `admin:lint` / `tsc --noEmit` / `admin:test` failures disclosed and byte-verified against dispatch base `55a0832df`, not repaired here. Code review: **two independently filed `frontend-lead` grade A rows** — original six-file landing `3031abe79` and user-directed reopen `02825365cd5cc9f4323b41e01553998f78ce50f7`, both with all seven criteria at A, reviewer independent of implementer `frontend-dev`; both satisfy the A floor and L8. Final doc-integrity gate (`devops-qa`, read-only, HEAD `0c6f89f96173e00054c6f4ed3f3b13739a3e1165`): exit 0, TOTALS `REGRESSION=0 HISTORICAL-DISCLOSED=303 PLACEHOLDER=1 UNDATED=1`, VERDICT PASS. Six reopen SHAs, each under `Refs: TKT-316ab`: `e34e46a558af4cb67ae0bad183a9ebcd3990345f` (reopen `done → in-progress`), `2d0db4100a0ba76cb81687a94cdc332f23b40050` (inert Back / Continue controls + spec), `a49e0ad9aa54b17dcd3bc3881472761182f0eefd` (AC10 base correction), `f870b526199786d8d273f64d256313331267c97e` (reopen QA gates), `02825365cd5cc9f4323b41e01553998f78ce50f7` (reopen code-review grade A), `0c6f89f96173e00054c6f4ed3f3b13739a3e1165` (reopen final gate). Original landing SHAs, each under `Refs: TKT-316ab`: `6b4f1e8f` (promotion to `open`), `13b150935` (code — six FA-only files), `a9cc94b8a` (verification evidence), `9d337531b` (post-landing AC reconciliation), `3537ef56` (QA gates), `3031abe79` (QA-stage code-review grade A), `2723dec43` (final doc-integrity gate). `Status` flipped to `done` and mirrored in the README index row and the parent TKT-316 build-slice map `AB` row in this same commit. Close-out owned by `frontend-lead`, not the implementer. Advisory corpus-wide findings are foreign and were left byte-identical; no cluster or dev server contacted. |
| 2026-11-25 | **By addition — USER REVERSAL implemented: the two PassKey footer controls navigate the FA walk with `slug` preserved; only AC9's disabled clause is superseded; no other byte moves.** | The reopen names exactly two code files. `apps/admin/src/app/tenant-onboard/passkey/page.tsx` is now a client component (`'use client'`, `Suspense` wrapper, `useRouter` / `useSearchParams` from `next/navigation`) reading `slug = searchParams?.get('slug')?.trim() ?? ''`, exactly like `fees/page.tsx:16,64` and `add-ons/page.tsx:14,62`. `passkey-back` is enabled (secondary style, label `Back`) and pushes `/tenant-onboard/settings?slug=${encodeURIComponent(slug)}`; `passkey-continue` is enabled (primary style via the already-imported `wzBtnPrimary`, label `Continue to Complete`) and pushes `/tenant-onboard/complete?slug=${encodeURIComponent(slug)}`. The spec mocks `next/navigation` with `jest.fn()` spies, asserts both controls ENABLED via `.not.toBeDisabled()` and both `router.push` targets with `slug=demo-org`, and keeps the five zero-call spies (`fetch` / `patchTenant` / `navigator.credentials.create` / `.get` / storage) at 0 plus the local `toBeDisabled` matcher for the still-inert enable/add/remove controls. Stub notice, perimeter notice, device rows and their disabled state are byte-identical. AC11 supersedes only AC9's "both controls disabled" clause; AC9's testid and zero-call guards remain in force and were re-executed. AC1–AC12 bars (26 states) were executed verbatim at final HEAD `dbc08a91cba4b22309ce595356cdb807f5dde343` — every exit 0. | **Keeping the controls disabled** (rejected: USER REVERSAL row 2026-11-25 — consistency with the live sibling walk). **Making WebAuthn / Enable / Add-device / Remove live** (rejected: R10 stub boundary; no credential, RPC, write or persistence). **Reverting or amending `1fbc92aa` / `d131eefe`** (rejected: append-only; both stay landed). **Editing `assurance/`, `add-ons/`, `deposit/`, the mockup/spec, README, parent map, other tickets or ADRs** (rejected: AC12 FA-only scope; no ADR OPEN value decided). **Adding a router dependency, env var, form, `href` or extra import** (rejected: siblings use `router.push` from `next/navigation`; nothing new added). |
| 2026-11-25 | frontend-qa (testing/QA lane — functional reversal re-run) | AC1–AC12 bars verbatim at current HEAD `85a4b245f4575a2bcec6a42729e5d4c9e87ad2ae` (27 executed bars) | PASS — 27 bars, 27 exit 0, 0 failures. AC1–AC8 cut/dispatch bars green (all cut hits 0; AC4 allowlist hits 3; AC4 fence diff 0 and source `b2.org_admin_first` outside docs 0; AC5 frozen diff 0 lines; AC6 cut `a=0 s=1 m=1`, dispatch jest 1 suite / 3 tests with charge hits 0; AC7 cut `f=0 g=0`, dispatch jest 1 suite / 3 tests with wire hits 0; AC8 operative cut `n=0` with mockup present, dispatch jest 1 suite / 4 tests with all eleven tokens present and SaaS+gateway hits 0). AC9 four exact token counts = 1 and scoped jest 1 suite / 4 tests green; AC9's disabled / zero-navigation clause is recorded as superseded by AC11 (annotation, not an operative bar). AC11 page tokens back=1 continue=1 `router.push(`=2 slug-encode=2; spec enabled assertions=2, both slug-preserving push targets present, five zero-call assertions and five zero-call spies intact; corrected stub notice old-false string=0 and corrected string=1 (commit `9152c78a6`); jest 1 suite / 4 tests. AC12 reopen-base diff over assurance/add-ons/deposit = 0 lines and SaaS+gateway hits 0. Full command + exit + output in `## Verification` above. No AC ticked. |
| 2026-11-25 | frontend-qa (static/QA lane — functional reversal re-run) | footer + landing-scope audit; scoped jest and eslint; read-only gates | PASS — `d131eefe8`, `dbc08a91c`, `a6be3ccb7`, `9152c78a6`, `64b74b277` each carry `Refs: TKT-316ab`; all five code-bearing commits over the four in-scope stub paths carry the same footer. `git diff-tree --name-status -r dbc08a91c` = two `M` rows (the two passkey files, 34/5 and 23/7); `git diff-tree --name-status -r 9152c78a6` = two `M` rows (`page.tsx` 1/1 plus session file 8/0); combined scope is the two passkey files plus ticket/session docs. `git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD --` the three other stub dirs = 0 lines. The foreign TKT-156e/f/g README sweep in `d131eefe8` stays disclosed and byte-identical. Direct scoped jest exit 0 (1 suite / 4 tests); scoped `npx eslint` on the two passkey files exit 0 (two non-fatal shared-toolchain notices). Pre-edit read-only gates: `node scripts/gate-doc-integrity.mjs` exit 0 `REGRESSION=0 HISTORICAL-DISCLOSED=305 PLACEHOLDER=1 UNDATED=1` VERDICT PASS; `node scripts/gate-session-stamp-order.mjs` exit 0 `2727 stamps / 83 files, 0 violations`; `node scripts/gate-session-stamp-future.mjs` exit 0 `AHEAD=0 COMPARABLE=2726 EXEMPT_OTHER_OFFSET=1` VERDICT PASS. Post-append re-run at the same HEAD after session section `2026-11-25T23:12:02+08:00`: `node scripts/gate-doc-integrity.mjs` exit 0 `REGRESSION=0 HISTORICAL-DISCLOSED=305 PLACEHOLDER=1 UNDATED=1` VERDICT PASS; `node scripts/gate-session-stamp-order.mjs` exit 0 `2728 stamps / 83 files, 0 violations`; `node scripts/gate-session-stamp-future.mjs` exit 0 `AHEAD=0 COMPARABLE=2727 EXEMPT_OTHER_OFFSET=1` VERDICT PASS. Pre-existing corpus-wide lint/tsc/test failures remain disclosed and untouched. No lead-grade row filed by this lane. |
| 2026-11-25 | frontend-lead | **Code review (QA stage) — grade A** (USER-REVERSAL PassKey walk navigation; independent reviewer, not implementer `frontend-dev`) | ACCEPT — A floor met; no REQUESTED-CHANGES; all seven criteria in this row. **Preconditions (executed):** (1) `git status --short --` on this ticket, `docs/sessions/2026-11-25.md` and both passkey files is empty; (2) `d131eefe8`, `dbc08a91c`, `a6be3ccb7`, `9152c78a6`, `64b74b277`, `f21efcf5` each carry `Refs: TKT-316ab`, `git diff-tree --name-status -r dbc08a91c` = exactly two `M` rows (`page.tsx` 34/5, `page.spec.tsx` 23/7) with no other stub home, and `git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD --` over assurance/add-ons/deposit = 0 lines; (3) reviewer re-ran all 27 AC bars AC1–AC12 (27 exit 0), scoped passkey jest (1 suite / 4 tests) plus add-ons and deposit specs (1 suite / 3 tests each), scoped `npx eslint` on both passkey files (exit 0), `node scripts/gate-doc-integrity.mjs` (`REGRESSION=0`, `HISTORICAL-DISCLOSED=305`) and both stamp gates (0 violations, `AHEAD=0`). **A Quality A** — `apps/admin/src/app/tenant-onboard/passkey/page.tsx:1,23-24,56-59,167-173` converts to a client component with `Suspense` and `useRouter` / `useSearchParams` exactly like siblings `fees/page.tsx:15-16,63-64,299-300,315-317` and `add-ons/page.tsx:13-14,61-62,102-103,118-120`; all thirteen imported `wz*` symbols resolve in `apps/admin/src/app/onboarding/wizard-ui.ts`; stub notice at `page.tsx:42-43` was corrected by addition at `9152c78a6` after the reversal and is now truthful; no TODO / FIXME / debugger / dead code in either file. **B Pragmatic A** — code commit `dbc08a91c` changes only the two passkey files, notice fix `9152c78a6` changes one line of `page.tsx` plus session evidence, no re-implementation of TKT-371's add-ons page, no speculative abstraction or drive-by; the foreign TKT-156e/f/g README rows swept by `d131eefe8` stay a disclosed owner follow-up at session `2026-11-25T22:52:00+08:00`. **C Secure A** — added-line scan of `page.tsx` finds no executable `fetch` / `patchTenant` / `navigator.credentials` / storage / rpId / attestation / PRF value; the only such hits are negating prose at `:11-16,43,120`; the only navigation is `router.push` at `:140,152` to literal `/tenant-onboard/settings` and `/tenant-onboard/complete` with `encodeURIComponent(slug)` exactly like the siblings — no user-controlled path and no open redirect; FA fence byte-identical to base `55a0832df` (AC4 invariants diff 0) and SaaS plus gateway passkey hits 0 (AC12); spec `:108-112` asserts five zero-call spies. **D Production-grade A** — both modes exercised: the deployable real FA route uses current App Router `useRouter` / `useSearchParams` behind a `Suspense` boundary and is committed with no new config or env, while the no-infra hermetic jest mode runs the same component via `jest.mock('next/navigation')` with a `slug=demo-org` search params and a `mockRouter.push` spy (`page.spec.tsx:16-21`); deliberately not production WebAuthn by R10 with recorded reasoning at ticket Decision log 2026-11-25 and `page.tsx:10-16,42-43` — only walk navigation is live, enrollment stays a future dispatched sibling. **E Testability A** — `page.spec.tsx:62-113` asserts exact pinned testids, both controls ENABLED via `.not.toBeDisabled()`, both slug-preserving push targets, five `toHaveBeenCalledTimes(0)` assertions over five deterministic spies, with `mockRouter.push.mockClear()` in `beforeEach` and `jest.restoreAllMocks()` in `afterEach` (`:48-60`); 4/4 tests green. **F Goal & Scope A** — AC11 and AC12 delivered and verified at current HEAD; AC9's disabled clause is superseded by addition in AC11 (ticket `:237`) and not rewritten, its testid and zero-call guards re-executed; no ADR-017 §6 OPEN value or ADR-017a value decided (cited only at `page.tsx:13-16`); enable / add / remove controls remain disabled (`page.tsx:80-118`, `page.spec.tsx:63-75`) — no stub masquerading as live enrollment. **G Hygiene & currency A** — scoped `npx eslint` on both touched files exit 0; `Suspense` / `useRouter` / `useSearchParams` are current App Router APIs, no deprecated API or unattended warning in the touched paths; doc-integrity exit 0 `REGRESSION=0` with `HISTORICAL-DISCLOSED=305`; British-spelling scan of both code files returns zero (US English); the disclosed `catalogue` nit elsewhere and the foreign README misattribution in `d131eefe8` are owner follow-ups, not findings of this review. No AC ticked, no `Status` flip, no close verdict filed by this review. |
| 2026-11-25 | devops-qa | `node scripts/gate-doc-integrity.mjs` (functional-reversal final read-only gate; no `--fix`, no write under `docs/`) | PASS — exit 0; TOTALS `REGRESSION=0 HISTORICAL-DISCLOSED=305 PLACEHOLDER=1 UNDATED=1`; VERDICT `PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` The gate output contains zero `TKT-316ab` mentions and no REGRESSION names TKT-316ab. L8 `codeReviewRecord()` sees the functional `USER-REVERSAL PassKey walk navigation` `frontend-lead` `Code review (QA stage) — grade A` row: its Owner cell `frontend-lead` satisfies the `-lead` token, and that same row carries the `Code review` token and the passing `grade A` token (not `A−` / `A-`), so all three conjuncts hold on one row. Read-only — no AC11/AC12 tick, no `Status` flip, no close verdict; close remains lead-owned. |
| 2026-11-26 | frontend-qa (testing/QA lane — AC13 reachability re-run) | AC1–AC13 operative bars verbatim at current HEAD `2373d007736f0cbcdf5977a0eafa8ad4e9958730` (28 executed bars) | PASS — 28 bars, 28 exit 0, 0 failures; `HEAD_AT_START` = `HEAD_AT_END` = `2373d007736f0cbcdf5977a0eafa8ad4e9958730`. AC13: settings-page passkey-push grep count=1; spec `Continue to PassKey` label assertion present (=1); spec `/tenant-onboard/passkey?slug=demo-org` push assertion present (=1); `cd apps/admin && npx jest src/app/tenant-onboard/pages.spec.tsx` exit 0 with `Test Suites: 1 passed, 1 total` / `Tests: 6 passed, 6 total`; passkey Back → settings and Continue → complete push bars both =1 and passkey spec both slug targets =1. AC1–AC8 cut/dispatch bars green (all cut hits 0; AC4 allowlist hits 3; fence diff 0 and source `b2.org_admin_first` outside docs 0; AC5 frozen diff 0 lines; AC6 cut `a=0 s=1 m=1`, dispatch jest 1 suite / 3 tests with charge hits 0; AC7 cut `f=0 g=0`, dispatch jest 1 suite / 3 tests with wire hits 0; AC8 operative cut `n=0` with mockup present, dispatch jest 1 suite / 4 tests with all ten tokens present and SaaS+gateway hits 0). AC9 four exact token counts =1 with scoped passkey jest 1 suite / 4 tests (disabled clause recorded as superseded by AC11, annotation only); AC10/AC12 SaaS+gateway hits 0 and reopen-base FA diff 0 lines; AC11 enabled=2, both push targets =1, five zero-call assertions and five spies intact, corrected notice old=0/new=1, scoped jest 1 suite / 4 tests. Full command + exit + output in `## Verification` above. No AC13 tick. |
| 2026-11-26 | frontend-qa (static/QA lane — AC13 reachability re-run) | commit/footer + landing-scope audit; scoped eslint and jest; read-only gates | PASS — `2373d007736f0cbcdf5977a0eafa8ad4e9958730` (AC13 ruling), `d9c7e27392b185026c65bda0decf631c4aed1d96` (code) and `ae67d6479286890d4478fdd12c5695a28fc1a185` (evidence) each carry `Refs: TKT-316ab`; `git diff-tree --name-status -r d9c7e2739` = exactly two `M` rows (settings `page.tsx` 2/2, `pages.spec.tsx` 3/3; 5 insertions / 5 deletions), no other stub home, frozen web lane or gateway byte moved (`git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD --` those dirs = 0 lines). Scoped `npx eslint` on the two touched files exit 0 (two non-fatal shared-toolchain notices); direct scoped `npx jest src/app/tenant-onboard/pages.spec.tsx` exit 0 (1 suite / 6 tests) and `npx jest src/app/tenant-onboard/passkey/page.spec.tsx` exit 0 (1 suite / 4 tests). Pre-edit read-only gates: `node scripts/gate-doc-integrity.mjs` exit 0 `REGRESSION=0 HISTORICAL-DISCLOSED=306 PLACEHOLDER=1 UNDATED=1` VERDICT PASS; `node scripts/gate-session-stamp-order.mjs` exit 0 `2744 stamps across 84 file(s), 0 violation(s)`; `node scripts/gate-session-stamp-future.mjs` exit 0 `AHEAD=0 COMPARABLE=2743 EXEMPT_OTHER_OFFSET=1` VERDICT PASS. Foreign TKT-156e/f/g README rows, prior misattribution and pre-existing corpus-wide lint/tsc/test failures stay disclosed owner follow-ups, untouched here. No code-review row, no AC tick, no `Status` flip and no close verdict filed by this lane. |
| 2026-11-26 | frontend-lead | **Code review (QA stage) — grade A** (AC13 reachability fix; reviewer independent of implementer `frontend-dev`) | ACCEPT — grade A, A floor met; no REQUESTED-CHANGES. **Preconditions (executed):** (1) `git status --short --` on this ticket, `docs/sessions/2026-11-26.md` and the two code files is empty; (2) `2373d007736f0cbcdf5977a0eafa8ad4e9958730` (AC13 ruling), `d9c7e27392b185026c65bda0decf631c4aed1d96` (code), `ae67d6479286890d4478fdd12c5695a28fc1a185` (evidence) and `c55848ab533afe536166a32335d17f653f9a82f4` (QA) each carry `Refs: TKT-316ab`; `git diff-tree --name-status -r d9c7e2739` = exactly two `M` rows (`settings/page.tsx` 2/2, `pages.spec.tsx` 3/3, 5 insertions / 5 deletions), and `git diff e34e46a558af4cb67ae0bad183a9ebcd3990345f HEAD --` assurance/add-ons/deposit plus frozen web-onboarding and gateway-tenant-journey = 0 lines; (3) reviewer re-ran all 28 operative AC bars AC1–AC13 at HEAD `c55848ab5` (28 exit 0, 0 failures), scoped `npx jest pages.spec.tsx` 1 suite / 6 tests and `npx jest passkey/page.spec.tsx` 1 suite / 4 tests, scoped `npx eslint` on the two touched files exit 0, both stamp gates exit 0 (2745 stamps / 0 violations; AHEAD=0); `node scripts/gate-doc-integrity.mjs` on the delivered docs is green — the live worktree shows 2 REGRESSION findings both naming the foreign UNTRACKED `docs/tickets/TKT-155f-booking-envelope-transport-fix.md` (no README row), while a scratch copy of the live docs with only that file removed returns `REGRESSION=0 HISTORICAL-DISCLOSED=306 PLACEHOLDER=1 UNDATED=1`, VERDICT PASS, matching the QA lane's recorded green — so the live RED is foreign drift, disclosed, not this slice's finding. **A Quality A** — `settings/page.tsx:190-211` changes only the Continue `router.push` target to `/tenant-onboard/passkey?slug=${encodeURIComponent(key)}` (`:198`) and the label to `Continue to PassKey` (`:202`) inside the correct `PRECONFIGURED_READONLY` branch; `data-testid="continue-step"` (`:195`), the `wzBtn`/`wzBtnPrimary` classes and `type="button"` are byte-identical, the Save branch (`:209-211`) is untouched, matching sibling `fees/page.tsx:299-304`; the spec `:150-159` updates its comment and two assertions in place; no dead code or debug leftover. **B Pragmatic A** — one code commit, two files, 5/5 lines; no drive-by, no speculative abstraction, no re-implementation of the other stub homes or TKT-371's add-ons page. **C Secure A** — added-line token scan finds no `fetch`, `patchTenant`, `navigator.credentials`, storage write, rpId, attestation, PRF, PATCH or POST; navigation is a literal same-origin FA route with `encodeURIComponent(key)`; FA fence and frozen lanes byte-unchanged (diff 0 lines). **D Production-grade A** — two modes exercised: hermetic jest with mocked `next/navigation` router and fetch spies (both suites green, no infra) and the real FA walk verified statically as one chain welcome → payment → cart-preview → identity → branding → consent → settings → passkey → complete → dashboard (`consent/page.tsx:112`, `settings/page.tsx:197`, `passkey/page.tsx:140,152`, `complete/page.tsx:149`); no new env/config or seam is introduced, so a dev-mode/prod-mode switch is not applicable here; deployable as committed. **E Testability A** — `pages.spec.tsx:153` asserts the exact label and `:157-159` the exact `router.push('/tenant-onboard/passkey?slug=demo-org',)`, both deterministic against the mocked router; the type, className, no-Save-control and no-PATCH assertions remain unchanged, and the passkey spec's two targets and zero-call spies remain intact. **F Goal & Scope A** — AC13 delivered: the step is reachable from settings while the passkey stub stays inert for WebAuthn/device actions; no mockup, README, parent map, ADR or other stub home touched; no stub pretending to be live. **G Hygiene A** — scoped eslint exit 0 (two non-fatal shared-toolchain notices only), doc-integrity REGRESSION=0 on the delivered tree, both stamp gates pass, US English on every added line; pre-existing corpus-wide lint/tsc/test failures and prior foreign misattribution remain disclosed owner follow-ups, not this slice's findings. No AC13 tick, no `Status` flip and no close verdict filed by this review. |
| 2026-11-26 | devops-qa | `node scripts/gate-doc-integrity.mjs` (AC13 reachability final read-only gate; no `--fix`, no write under `docs/`) | PASS — exit 0; TOTALS `REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`; VERDICT `PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` Gate output reports `REGRESSION findings — BLOCK (exit 1) — 0` and contains zero `TKT-316ab` mentions, so no REGRESSION names TKT-316ab. L8 `codeReviewRecord()` confirmed on the delivered `2026-11-26 frontend-lead grade A` row (commit `581906153e5869e9c7d39c00de446666ee0c9ba8`): the Owner cell `frontend-lead` satisfies the `-lead` token, and the same row carries the `Code review` token and the passing `grade A` token (not `A−` / `A-`), so all three conjuncts hold on one row. Pre-append read-only gates: `node scripts/gate-session-stamp-order.mjs` exit 0 (2749 stamps across 84 file(s), 0 violations); `node scripts/gate-session-stamp-future.mjs` exit 0 (`AHEAD=0 COMPARABLE=2748 EXEMPT_OTHER_OFFSET=1`). Foreign work left byte-identical: the previously untracked TKT-155f draft is now indexed by its owner (no REGRESSION at this run), the prior TKT-156e/f/g misattribution in `d131eefe8` stays disclosed, and the uncommitted Supervisor TKT-155f/155g sections in `docs/sessions/2026-11-26.md` were not absorbed — only this lane's appended lines were staged via `git apply --cached`. Read-only — no AC13 tick, no `Status` flip, no close verdict; close remains lead-owned. |
| 2026-11-26 | frontend-lead | **Lead close verdict — TKT-316ab `in-progress` → `done` (AC13 reachability close-out)** | PASS — CLOSE. **ACs 13/13 ticked** — AC1–AC10 carry recorded executed evidence across the original, reopen and functional-reversal `## Verification` blocks; AC11/AC12 in the USER-REVERSAL blocks (26/26 bars and 27/27 bars exit 0); AC13 in the AC13 implementation and QA blocks (35/35 bars and 28/28 bars exit 0). QA gate (`frontend-qa`, AC13 re-run at HEAD `2373d007736f0cbcdf5977a0eafa8ad4e9958730`): 28/28 operative AC bars AC1–AC13 exit 0, scoped `cd apps/admin && npx jest src/app/tenant-onboard/pages.spec.tsx` exit 0 with `Test Suites: 1 passed, 1 total` / `Tests: 6 passed, 6 total`, scoped `npx jest src/app/tenant-onboard/passkey/page.spec.tsx` exit 0 with 1 suite / 4 tests, scoped `npx eslint` exit 0 on the two touched files; pre-existing corpus-wide `admin:lint` / `tsc --noEmit` / `admin:test` failures stay disclosed owner follow-ups, not repaired here. Code review: `frontend-lead` **grade A** (AC13 reachability fix, reviewer independent of implementer `frontend-dev`), filed in the `2026-11-26` `Code review (QA stage) — grade A` row above at commit `581906153e5869e9c7d39c00de446666ee0c9ba8`; A floor met on all seven criteria, no REQUESTED-CHANGES. Final doc-integrity gate (`devops-qa`, read-only, no `--fix`) at commit `98f4f1db82825e8efdd3cb488b5a32c1b41a9ff9`: exit 0, TOTALS `REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, VERDICT PASS; L8 accepts the grade-A row. All six AC13 landings carry `Refs: TKT-316ab`: `2373d007736f0cbcdf5977a0eafa8ad4e9958730` (AC13 ruling), `d9c7e27392b185026c65bda0decf631c4aed1d96` (code — settings Continue to PassKey; two files, 5 insertions / 5 deletions), `ae67d6479286890d4478fdd12c5695a28fc1a185` (verification evidence), `c55848ab533afe536166a32335d17f653f9a82f4` (QA gates), `581906153e5869e9c7d39c00de446666ee0c9ba8` (code-review grade A), `98f4f1db82825e8efdd3cb488b5a32c1b41a9ff9` (final gate). Prior landing SHAs, each under `Refs: TKT-316ab`: original `6b4f1e8f` (promotion to `open`), `13b150935` (six FA-only files), `a9cc94b8a` (verification evidence), `9d337531b` (AC reconciliation), `3537ef56` (QA gates), `3031abe79` (QA-stage grade A), `2723dec43` (final gate); reopen `e34e46a558af4cb67ae0bad183a9ebcd3990345f`, `2d0db4100a0ba76cb81687a94cdc332f23b40050`, `a49e0ad9aa54b17dcd3bc3881472761182f0eefd`, `f870b526199786d8d273f64d256313331267c97e`, `02825365cd5cc9f4323b41e01553998f78ce50f7`, `0c6f89f96173e00054c6f4ed3f3b13739a3e1165`; functional reversal `d131eefe8c118702d6d1b5320bc177fd673b3a2d`, `dbc08a91cba4b22309ce595356cdb807f5dde343`, `a6be3ccb74f41fcfc871d59b713a50e950cb9336`, `9152c78a661c7c7fe5840ac39fa810a434d98261`, `64b74b2773262f12ddfe546a0fda80c70f8c1be9`. Revalidated in this close-out: `node scripts/gate-doc-integrity.mjs`, `node scripts/gate-ticket-uniqueness.mjs`, `node scripts/gate-done-ac-ticked.mjs`, `node scripts/gate-audit-placeholder.mjs`, `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs` all exit 0 with `REGRESSION=0`. `Status` flipped to `done` and mirrored in the README index row and the parent TKT-316 build-slice map `AB` row in this same commit. Close-out owned by `frontend-lead`, not the implementer; foreign uncommitted work left byte-identical; no cluster, dev server or Postgres venue contacted; no push. |

The **code-review row is lead-owned and deliberately not filed by this lane** — no grade is recorded here. The reviewer's three preconditions are: (1) `git status --short -- docs/tickets/TKT-316ab-fa-lane-phase-2-steps.md docs/sessions/2026-11-25.md` empty after this QA slice's own commit; (2) every in-scope file landed under a `Refs: TKT-316ab` footer (verified above); (3) toolchain clean for the touched paths (verified above, scoped). `Status` stays `open`; all ACs stay unticked; close-out (grade `A`/`A+` row, AC ticks, status/index/parent-map flip) remains with the team lead.
**By addition 2026-11-25 (code-review lane, frontend-lead):** the lead-owned code-review row is now filed above with **grade A** and all seven criterion findings in the same row. The paragraph above describes the QA-lane state before this review and is retained byte-identically; no AC was ticked, no status flipped, and the close verdict remains with the lead.
**By addition 2026-11-25 (reopen code-review lane, frontend-lead):** the user-directed reopen's independent code review is filed as the dated `2026-11-25 (reopen)` row in the `## Audit` table above with **grade A**, all seven criterion findings in that same row, and its three preconditions executed. The earlier `2026-11-25` grade-A row reviewed the original six-file landing and is retained byte-identically as history; the two QA-lane paragraphs above describe the state before this reopen review. No AC9/AC10 tick, no `Status` change and no close verdict were filed by this review.

## Files touched (TKT-316ab)

| File | Date | Commit |
| ---- | ---- | ------ |
| (draft commit — this file's cut) | 2026-11-19 | `df71094ba` |
| docs/tickets/TKT-316ab-fa-lane-phase-2-steps.md | 2026-11-25 | `a9cc94b8a` |
| docs/sessions/2026-11-25.md | 2026-11-25 | `a9cc94b8a` |
| apps/admin/src/app/tenant-onboard/add-ons/phase2-stub.spec.tsx | 2026-11-25 | `13b150935fabc05e221c9667a489036e761c715d` |
| apps/admin/src/app/tenant-onboard/assurance/page.tsx | 2026-11-25 | `13b150935fabc05e221c9667a489036e761c715d` |
| apps/admin/src/app/tenant-onboard/deposit/page.tsx | 2026-11-25 | `13b150935fabc05e221c9667a489036e761c715d` |
| apps/admin/src/app/tenant-onboard/deposit/page.spec.tsx | 2026-11-25 | `13b150935fabc05e221c9667a489036e761c715d` |
| apps/admin/src/app/tenant-onboard/passkey/page.tsx | 2026-11-25 | `13b150935fabc05e221c9667a489036e761c715d` |
| apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx | 2026-11-25 | `13b150935fabc05e221c9667a489036e761c715d` |
| docs/tickets/TKT-316ab-fa-lane-phase-2-steps.md (verification + 5 decision rows) | 2026-11-25 | `a9cc94b8a` |
| docs/sessions/2026-11-25.md (implementation section) | 2026-11-25 | `a9cc94b8a` |
| docs/tickets/README.md (index row → `done`) | 2026-11-25 | (this commit) |
| docs/tickets/TKT-316-tenant-admin-onboard-mockup-family.md (build-slice map `AB` → `done`) | 2026-11-25 | (this commit) |
| apps/admin/src/app/tenant-onboard/passkey/page.tsx (inert Back / Continue footer) | 2026-11-25 | (this commit) |
| apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx (disabled nav assertions + zero-call clicks) | 2026-11-25 | (this commit) |
| docs/tickets/TKT-316ab-fa-lane-phase-2-steps.md (reopen decision row + verification + files-touched rows) | 2026-11-25 | (this commit) |
| docs/sessions/2026-11-25.md (reopen implementation section) | 2026-11-25 | (this commit) |
| apps/admin/src/app/tenant-onboard/passkey/page.tsx (client component; live Back / Continue `router.push` with `slug`) | 2026-11-25 | `dbc08a91cba4b22309ce595356cdb807f5dde343` |
| apps/admin/src/app/tenant-onboard/passkey/page.spec.tsx (`next/navigation` mock; enabled + slug-preserving push assertions; zero-call spies retained) | 2026-11-25 | `dbc08a91cba4b22309ce595356cdb807f5dde343` |
| docs/tickets/TKT-316ab-fa-lane-phase-2-steps.md (USER REVERSAL implementation decision row + verification + files-touched rows) | 2026-11-25 | (this docs commit) |
| docs/sessions/2026-11-25.md (USER REVERSAL implementation section) | 2026-11-25 | (this docs commit) |
| apps/admin/src/app/tenant-onboard/settings/page.tsx (PRECONFIGURED_READONLY Continue → passkey + label) | 2026-11-26 | `d9c7e27392b185026c65bda0decf631c4aed1d96` |
| apps/admin/src/app/tenant-onboard/pages.spec.tsx (settings Continue assertion → passkey) | 2026-11-26 | `d9c7e27392b185026c65bda0decf631c4aed1d96` |
| docs/tickets/TKT-316ab-fa-lane-phase-2-steps.md (AC13 verification block + files-touched rows) | 2026-11-26 | (this docs commit) |
| docs/sessions/2026-11-26.md (AC13 implementation section) | 2026-11-26 | (this docs commit) |

## Risks / open questions

- The exact FA-lane route shape for S8 (`/tenant-onboard/assurance` or sibling) is **not pinned** — an indication only; the route contract is owed at dispatch under this ticket's own review pass, never invented here.
- The product-named attested list (and its carrier table, if any) is **deferred to the dispatch ruling**; without it, this lane renders nothing.
- Whether an FA-sibling of S9 binds here (or stays S9-at-the-SaaS-lane only) is owed to the user at this ticket's dispatch; never assumed.
- No relation, by design, to ADR-011b (offboarding) lanes beyond the DNA of the at-lane S7b stub; any coupling is a fresh user ruling.
