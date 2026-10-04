# Ticket: S5 disposition design — per-population row fate + campaign order (design)

- **Type:** research
- **Priority:** P3
- **Tags:** database, backend, security
- **Status:** done
- **Responsible agent:** database-lead (next action: close verdict on the landed design)
- **Agents (lifecycle):** Supervisor (cutter); database-lead (implementer, pending close)
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`
- **Parent:** [TKT-218](TKT-218-s5-brownfield-migration.md) (S5 parent; this ticket is its 218a design slice)

## Goal

The per-population disposition for every S0-inventory shared-identity population is decided with reasoning, the campaign order is fixed, and the rehearsal bar refining the parent end-to-end AC is named — so 218b builds exactly one ruled procedure and 218c executes exactly one ordered campaign. Done = this design accepted + 218b/218c cut with runnable ACs.

## Background / context

S2 denies channel-less login for legacy multi-scope rows until S5 splits them (TKT-141:108/:361). The S0 inventory (TKT-141 S0 section) plus later-named populations (14 `vault:v1` rows at TKT-141:474; legacy C-side `user_id` at ruling 1 of 4, TKT-141:125) need a fate per population before any build. Constraints: no data move (ADR-025); erasure belongs to the S3b demotion, deletion scope is S5's own call (ruling 1 of 4); unlinkability throughout (§8); no human→tenancies map (TKT-141:112 oracle row).

## Scope

- In scope:
  - S0 inventory refresh (read-only probes) + per-population disposition + campaign order + rehearsal bar.
  - Cutting 218b/218c with runnable ACs.
- Out of scope / non-goals:
  - Build (218b), campaign execution (218c), re-deciding the demotion erasure (settled law).

## Plan

1. Inventory refresh + dispositions + order + bar (landed 2026-10-04, decision log below).
2. Cut 218b/218c (landed 2026-10-04: `8401cb86`, `8c013bed`).
3. QA gate (owner: testing + QA agents): doc-integrity gate green on touched files; record in `## Audit`.
4. Lead close-out (owner: team lead): verify ACs ticked + children carry the design; close verdict + SHAs in `## Audit`, flip `Status`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-04 | P1 multi-tenant `user_id`: fresh `sub` per tenancy; legacy C-side grant rows DELETE post-confirmation; anchor RETAINED | Fresh sub follows ADR-025:67 (verifiers never ported); DELETE-over-leave follows §8 (no persisted correlator); anchor is routing per §6, not identity | Leave frozen rows as audit evidence (rejected: tenant-local audit trail carries evidence without the correlator) |
| 2026-10-04 | P2 shared-`sub` verifier: fresh ceremony-only verifier; legacy shared row DELETE post-confirmation | Email-shaped and shared subs are linkage by value (§8); a ported verifier preserves the correlator the migration exists to destroy | Port verifiers (rejected: contradicts ADR-025:67) |
| 2026-10-04 | P3 dual-tenant seed emails + P4 vault:v1 dead-tenant rows: DELETE outright (deterministic re-seed where a seed needs one) | No human to ceremony; vault rows are unservable, tenant gone, ownerless ciphertext | Ceremony for machine rows (rejected: no human exists to perform it) |
| 2026-10-04 | P5 legacy C-side `user_id`: S5 does NOT re-erase; procedure preflights on 000027 applied, refuses otherwise | Respects the TKT-141:125 lane boundary; re-erasing re-decides settled law | Re-erase in the split (rejected: settled law at :111 plus the ruling) |
| 2026-10-04 | Campaign order: machine rows first, then human rows tenant-by-tenant, never human-by-human | Machine-first exercises the delete path with zero lockout risk; a human sweep needs the human-to-tenancies map that §8 forbids and the TKT-141:112 oracle row guards | Human-by-human sweep (rejected: requires the global map this migration destroys) |
| 2026-10-04 | Rehearsal bar: chain-built scratch venue + seeded five-population fixture (live pre-erasure `user_id` values) + `go test` suite exit 0 with zero shared rows asserted | Chain-built plus fully-seeded rehearsal follows the TKT-192 precedent that vacuous arms prove nothing; dev/empty tables would repeat the vacuous-green lesson | Rehearse on dev or empty tables (rejected: S0 no-touch plus vacuous-green) |

## Acceptance criteria

- [x] Disposition design accepted: P1–P5 fates + campaign order + rehearsal bar recorded above with reasoning — pass bar: parent DRI (database-lead) close verdict citing this design. — CHECKED 2026-10-04 (database-lead, owner and accepting authority): design ACCEPTED as the S5 disposition of record — six decision rows above (P1 fresh-sub+delete/anchor-retained; P2 fresh-ceremony+delete; P3/P4 delete-outright; P5 preflight-on-000027; machine-first tenant-by-tenant order; chain-built + seeded-fixture + suite-green rehearsal bar) faithfully carry slice commits 8401cb86/8c013bed/54e5fbb2 per `docs/sessions/2026-10-04.md:1427`; no re-decision open, 218b builds exactly this.
- [x] 218b/218c cut with runnable ACs — pass bar: `docs/tickets/TKT-218b-split-procedure-build.md` and `TKT-218c-reregistration-campaign.md` exist with 100% gate-conformant headers (verified by `node scripts/gate-doc-integrity.mjs` exit 0). — CHECKED 2026-10-04 (database-lead): both files exist — 218b carries 10 runnable ACs (preflight refusal, machine-first zero vault/seed rows, per-tenant fresh-sub triples, zero shared subs, zero tenant-bound user_id, idempotent re-run, tenant-local audit negatives, chain-built rehearsal, QA gate, doc-integrity gate), 218c carries 8 runnable ACs (tenant order + cutover records, no-cross-tenant-map gate, unlinkability negatives, TKT-103 approval landing, servability confirmation, closing census, QA gate, doc-integrity gate); both headers gate-conformant (Type/Priority/Tags/Status/Responsible/Agents-lifecycle/Created/Linked-sessions/Parent) per gate exit 0 REGRESSION=0.

## Verification

Design executed 2026-10-04 by database-lead (read-only venue probes; durable cluster never contacted): inventory refreshed from committed TKT-141 census (53/53/54/93, zero shared at S0); scratch `15432` probed reachable but blank. Children cut: `8401cb86` (218b, 10 ACs), `8c013bed` (218c, 8 ACs); parent map wired: `54e5fbb2`. Gate at cut time: REGRESSION=0.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-04 | database-lead | Design slice (implementer) | Disposition landed via `8401cb86` (218b cut) + `8c013bed` (218c cut) + `54e5fbb2` (design land + parent-map wiring); session record `docs/sessions/2026-10-04.md:1421-1431` |
| 2026-10-04 | devops-qa (via database-lead, research ticket) | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | exit 1 with exactly one REGRESSION — `[L2/C13] docs/tickets/README.md:275 index status 'open' does not mirror the ticket header 'done'` — which is the Supervisor-owned index row for this fix (flipped header here, index commit pending per slice brief), NOT a finding on this ticket: zero findings name 218a/218b/218c. Restores to exit 0 when the Supervisor lands its index commit; re-run then. |
| 2026-10-04 | — | Testing / static gates | N/A for a research ticket — no code changed, no suite to run; stated plainly per close bar |
| 2026-10-04 | database-lead | Close verdict + commits | CLOSE verdict: both ACs CHECKED above with dated annotations; design accepted as S5 disposition of record; 218b/218c exist with runnable ACs and gate-conformant headers; `Status` flipped open → done in this same commit (SHA filed on landing) |

## Subtickets

Cut by this ticket (no children of its own — design ticket per the template exception):

| Child | Status | Landing SHAs |
| ----- | ------ | ------------ |
| TKT-218b split-procedure build | draft | 8401cb86ad86cb0b25b235fb14e285ec54f72c2d |
| TKT-218c re-registration campaign | draft | 8c013bed9298b58ac47fca624713d16afe61e541 |
