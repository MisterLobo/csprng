<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316u — Save-wire contract addition: carry persona on market-catalog artefacts (child of TKT-316; sibling of TKT-316q)

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, proto, frontend
- **Status:** draft
- **Responsible agent:** backend-dev (proto + core) + frontend-dev (client); architect for the contract ruling
- **Agents (lifecycle):** architect (author/cutter, 2026-11-17; ADR-041f fold decision owner); backend-dev (proto + core pipeline); frontend-dev (client wire); backend-lead (seam review); frontend-lead (frontend QA); security (passenger review — no direct custody path); devops-qa (implicit, final gate); project-manager (index mirror)
- **Created:** 2026-11-17
- **Created at HEAD:** `d970fc234f34cb570de28bb73b6f1f75ba6ad0cf4e`
- **Linked ADRs:** [ADR-041f](../adr/ADR-041f-tenant-authored-market-catalogue.md) — **accepted** (the Save artefact contract this ticket extends by addition; amendment ruled at dispatch) · [ADR-041c](../adr/ADR-041c-tenant-mor-onboarding-artifacts.md) — precedent shape for by-addition contract extension
- **Depends on:** TKT-316n (`done`, HEAD `53a8746ed`… and later flip commits — the contract landed with this lane's C-2a `e4eaca172`+`65a74bfee`) · TKT-316q (`open`, the lane whose finding surfaced the gap; its spec contains the F-4 note at HEAD≥`a143611f`)
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md)

> **Priority justification (P2).** A Free rung that is `consumer`/`universal` and a Free rung that is `guardian`/`org` are byte-identical on the wire today — the server's `free_guardian`/`free_org` refusal classes pinned in TKT-316n cannot be enforced against a payload that omits persona. The Save promises "guardian/org Free will not be saved" client-side; the server cannot keep that promise. Below P1 (no security exposure — server verdicts stay rank-order fail-closed on floor/class); above P3 (this is the exact defect behind F-4 filed at the 316q A-floor re-review).

## Goal

Extend the Save-artefact wire (`catalog_admin.v1`) so a persona cell rides the wire verbatim to core, auditable end-to-end: client encodes persona (Free row only semantically; the cell is carried for paid rungs as well if round-trip is cheaper than conditional code), byte-clean through core into the mint consumer's persona resolution and into the mint dedup path.

## Scope

In scope — exactly these paths at dispatch-time ledger:

1. **The contract bytes (`proto/csprng/catalog_admin/v1/catalog_admin.proto`)** — extend `SaveOverride` OverrideItem (or sibling per 2026-11-17 dispatch ruling) with `persona` and/or `optional` marker per the closed enum pinned at dispatch (`consumer · universal · guardian · org`); regeneration of TS/Go/C# stubs via the house buf chain; nothing else in the proto moves byte-wise; the contract addition rides ADR-041f **by addition**, in the dispatch fold — never an ADR rewrite at this altitude (the file at HEAD stays byte-intact; additions live in a dated fold row).
2. **Core (`apps/core/internal/server/catalog_admin_grpc.go` + `internal/mint/consumer.go` + `internal/catalog/pipeline.go`)** — parse the new field (closed enum, unknown refuses `validation_failed` identical to siblings); the Free rung persona binding routes to the right swimlane (`persona∈{consumer,universal}` ⇒ consumer-family swimlane; `guardian`,`org` ⇒ org-family swimlane); the mint consumer resolves Free-persona swimlane by the incoming cell rather than (or in addition to) the seeded template row's `persona`; dedup digest either includes or excludes persona uniformly — pinned at dispatch, never half-folded.
3. **Ops edge (`apps/ops/TenantJourney/`)** — field admitted through the existing 200/400/404/409/422/503 shape unchanged; validation of persona happens core-side; the edge carries the new field verbatim without parsing beyond finite-set admission at the boundary (else: `validation_failed` 400 per sibling discipline).
4. **Admin client (`apps/admin/src/lib/tenant-journey/api.ts` + spec + `market-catalog-constants.ts`)** — encode persona per included row (or only the Free row at minimum pin posture); extend round-trip specs asserting the wire byte shape with persona; constants unchanged; client edits bounded to the Save helper.
5. **The F-4 closure verdict** — after this lands, re-run the 316q close review confirming the Free persona reaches the server on the wire (curl-side trace or venue-side decode of a fixture at the mint consumer); the F-4 finding can close out per the ADR-041f D4/D8 additions.
6. **Session records + decision-log rows** — per the peer ADR-041f discipline.

Out of scope / non-goals: any second persona cell on paid rungs if pinned out at dispatch (persona for paid rungs is cohort-derived; the dispatch must say explicitly whether the field rides paid rows too); any change to mint refusal-class names; any migration adding columns unless the dispatch pins one (the persona is carried by the wire and consumed ephemerally — nothing at-reset required); any `persona` on tenantopg cells (tenant `price_changes` stays rung/verdict byte-shape as pinned); any ADR edit other than the single fold-addition ruling.

## Acceptance criteria

- [ ] **AC1 — contract lands:** `SaveOverride` OverrideItem carries `persona` (closed enum, lexical pinned at dispatch); proto regenerates; all three stubs build byte-clean; no drift elsewhere in the message.
- [ ] **AC2 — round-trip encode/decode verified:** pin fixture assert `persona` survives client→edge→core byte-identically; malformed persona value refuses `validation_failed` 400 at the boundary and never enters core; wire shape audited by spec.
- [ ] **AC3 — persona-aware mint resolution:** venue-proven end-to-end (`TestVenue…` on 15432): Free rung with `persona=guardian` → swimlane refuses (`free_guardian`/`free_org` class reaches the tenant as or feeds the right refusal); `persona=consumer|universal` → swimlane mints the $0 swimlane artefact; byte-exact AAD still holds; `transport.attempts`/`unwrap` receipts unchanged shape.
- [ ] **AC4 — dedup digest pinned:** the digest either covers persona uniformly for both Free and non-Free rows, or covers neither — dispatch folds one, never both.
- [ ] **AC5 — paid rows persona binding:** if ruled to ride the paid rows too, paid rung persona round-trips identically (byte-equal at mint resolution; the Free fork is identical to paid swimlane folds).
- [ ] **AC6 — pre-existing Free refusal evidence holds:** `TestFreeUniversalIsConsumerFamily` class + `TestFreeGuardianRefusesAllZeroArtefacts` + `TestFreeOrgRefusesAllZeroArtefacts` land byte-green at close; no loosening of existing guards.
- [ ] **AC7 — no drift elsewhere:** the wire change touches exactly the named paths; `git diff --name-only <dispatch-base>..close` shows no unrelated bytes; apps/web diff empty; no .env touched.
- [ ] **AC8 — audit additions:** one decision-log row folding this ticket per ADR-041f addition + one session section at close.

## Risks / open questions

- Whether to extend cf4.proto by addition or to rule persona via a sibling enum on the existing item — the dispatch fold answers; if the ADR-041f D9 element-pins require wider ADR surgery, STOP and surface before cutting bytes.
- Ember crawl-over: the mint consumer resolves `persona` per row today from `public.market_template`; item-level persona overrides that binding ONLY for the Free rung (consumer/universal/guardian/org). If the dispatch pins "persona rides paid rows too," the paid swimlanes semantics (`provider`/`guardian`/`org`) re-bind — the resolver needs re-measuring before any paid-row persona is admitted; default rule at cut: Free only. Behavior fork between seeded persona and item-persona binding resolves at dispatch: two levers, one winner, never both.
- Digest change invalidates all existing snapshot UUIDs' dedup keys — by design a mid-stream invalidation exists; pinned at dispatch explicitly.

## Implementation details

Cut at dispatch; not implemented at cut time.

## Verification

- `go test ./internal/mint ./internal/payments ./internal/openbao -count=1` — green at close
- `npx jest tests for api.spec.ts round-trip` — green at close (apps/admin)
- Venue 15432 pass record at close: `persona_verbatim_round_trip` suite green

## Audit

| Date | Owner | Gate | Result + refs |
| ---- | ----- | ---- | ------------- |
| (pending) | (pending) | Pre-flight loop (two read-only halves) + dispatch ruling (user) | owed at dispatch |

## Decision log

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-17 | **Cut — contract addition authorised by user ruling (in-session, 'F-4: add contract'): the wire grows a persona cell so the client's Free-row selection fork reaches the server** | The F-4 brief is a blocker on the 316q close's honesty: client-side marker says "guardian/org Free will not be saved"; the wire to the server carries no persona; the servant cannot distinguish. User authorised "add contract". This ticket carries only the wire addition + the end-to-end persona resolution; it does NOT re-open the Free swimlane rulings, the mint pipeline, or the price_changes shape. | Keeping the wire bare (rejected — user ruling); widening to a full persona on every rung as default at cut (rejected — cut-time question to the dispatch fold); encoding persona as a custom header (rejected — the wire-field discipline); a second wire message type (rejected — OverrideItem already carries per-row data verbatim); routing through ADR-041f wholesale (rejected — additions ledger shortcut; fold rides by addition). |
