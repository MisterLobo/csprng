<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Retire `/api/v1/webhooks/payment` — booking Stripe events fold into the tenant `/api/v1/webhooks/stripe/<whp_uuid>` lane

- **Type:** patch
- **Priority:** P2
- **Tags:** gateway, adr, payment
- **Status:** done
- **Responsible agent:** supervisor
- **Agents (lifecycle):** supervisor (author/cutter); architect (ADR-039 decision text); backend-dev (gateway stub removal); backend-lead (QA-stage code review); security (ADR round-5 review half); backend-lead (ADR round-5 review half); devops-qa (doc-integrity gate); supervisor (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`

## Goal

The dead `/api/v1/webhooks/payment` ingress (tenant-agnostic placeholder from ADR-039 D16, superseded by the ADR-041 D11/D12 ruling pinned 2026-11-11/2026-11-12) is retired: the gateway stub module, its spec and the exclusive rate limiter are deleted, and ADR-039's D16 decision family is revised in place to pin `POST /api/v1/webhooks/stripe/<whp_uuid>` as the only Stripe webhook ingress, with booking deposit events riding that tenant lane once it is built (TKT-316i). No Stripe events can be received by the gateway before that lane exists, and `ApplyPaymentSignal` stays refuse-only until the payment-port lane supplies per-tenant secrets.

## Background / context

- User ruling (a), 2026-11-12, recorded from conversation: **"Stripe webhooks are tenant-scoped; `/api/v1/webhooks/payment` is retired; `/api/v1/webhooks/stripe/<whp_uuid>` is the only Stripe ingress surface; amend ADR-039 D16 + delete the stub module + its specs + its ratelimiter."**
- Why the ruling holds, evidence from this turn:
  - ADR-041 (**accepted 2026-11-12**) D11 pins one public route family per lane on the **gateway**: tenant lane carries the opaque `whp_<uuid>` as **path segment for Stripe-originated events** (internal callers use a header hint); platform lane `/api/v1/webhooks/platform`. D12 row 1a pins "Stripe Webhooks" as an initial integration under D11's shared ingress (`/api/v1/webhooks/stripe/<whp_uuid>`).
  - Stripe has no mechanism to attach an arbitrary request header to outbound webhook deliveries — `x-payment-tenant` had **no producer**. The only tenant source Stripe's own deliveries can carry is the URL token.
  - The stub is dead scaffolding: `apps/core/internal/server/booking_grpc.go:548-576` fails closed with `codes.Unavailable, "payment signal not available: per-tenant secret not configured"`; a non-UUID hint was refused before any lookup (controller, `booking.registration.spec.ts`). It served no purpose except to look like surface.
  - ADR-029 (draft) pins the booking fee leg MoR on the **tenant** (monetization.md:63, unmodified by ADR-029's own reconciliation at `349f09d6`), so booking Stripe events are tenant-account events — `whp_<uuid>` routing is the correct binding, not the platform lane.
  - ADR-041 (accepted) cannot be amended by this ticket; ADR-039 is **accepted** (user-accepted 2026-10-22 — `docs/adr/ADR-039-client-journey-booking-slots-transport.md:5` plus its Decision-log "ACCEPTED by the USER" row of 2026-10-22), so an in-place revision of the decision text is legitimate only under the explicit user ruling of 2026-11-12, lands as an in-place revision (round 5), and RE-ENTERS the review loop — security and backend-lead must re-ACCEPT at ≥B−; re-ratification of the amended decision is the user's alone.
- The `x-payment-tenant` metadata key survives as the **core-hop** carrier for the tid (Stripe-lane: whp→tid resolved at the ingress; internal callers: header hint). It stops being a Stripe-originated tenant source.
- Precedent note: ADR-041 (accepted, byte-pinned) cites the payment-webhook controller at "payment-webhook.controller.ts:21-27" in its Alternatives row for the tid-off-path ruling — that citation becomes historical (file retired here); ADR-041's decision pins are unaffected and are NOT edited.

## Scope

- In scope:
  - **ADR-039** `docs/adr/ADR-039-client-journey-booking-slots-transport.md`: revise the D16 family in place (round 5) — D16 (the webhook is `/api/v1/webhooks/stripe/<whp_uuid>`, tenant-scoped route token, ADR-041 D11/D12 pin), D16a (route inventory: the webhook-route entry moves out of the gateway module, replaced by a pointer to the paired integrations lane TKT-316i), D16b/D16c (raw-body bound and fail-closed source-address rate limit carry unchanged, owned by TKT-316i), D16d (the core hop forwards the whp-derived tid only; never a client `authorization`, never host-derived `x-tenant-id`, never a client-cast `x-payment-tenant`); `x-payment-tenant` remains the core-hop metadata key (D10b) for the tid, with source = whp registry row, not client header. One row appended to `## Alternatives rejected`; the `## Decision-number map` gains an appended dated subsection (Revision 5 delta); one appended `## Decision log` row (REVISION 5) with reasoning. **The file is `accepted` (user-accepted 2026-10-22, decision-log row of that date), not `draft`** — the round-5 revision is landed under the 2026-11-12 user ruling (a) authority and RE-ENTERS the review loop (security + backend-lead re-ACCEPT, ≥B−); re-ratification of the amended decision is the user's alone.
  - **Gateway stub removal**: delete `apps/gateway/src/booking/payment-webhook.controller.ts`, `apps/gateway/src/booking/payment-webhook.spec.ts`, `apps/gateway/src/booking/webhook-rate-limiter.ts`; remove the `PaymentWebhookController` + `WebhookRateLimiter` registration from `apps/gateway/src/booking/booking.module.ts`; update `apps/gateway/src/booking/booking.registration.spec.ts` to assert the retired route is **absent** (not present) rather than registered, keeping the six booking/slots path assertions unchanged.
  - `apps/gateway/dist/**` holds stale untracked build output (ignored); no action.
  - Ticket index row (`docs/tickets/README.md`) for this ticket.
- Out of scope / non-goals:
  - **TKT-316i** (Stripe Webhooks initial integration — the actual build of `/api/v1/webhooks/stripe/<whp_uuid>`, whsec custody, dedup, `we_/whp_` table) is NOT built here. This ticket retires the wrong seam; it does not land the right one.
  - **TKT-156b** (the Stripe adapter for `PaymentPort`) is untouched; its 2026-11-12 pre-flight rejection stands until re-cut.
  - **ADR-041** is accepted — no edits. Its stale alternative-row citation is historical record.
  - **TKT-051a** (done) and **TKT-051i** (done) carry the retired route in scope text/AC bars — done tickets are immutable records; the ADR revision records the supersession.
  - **TKT-051l** (draft, payment-port verifier resolver) keeps using the `x-payment-tenant`-named metadata key as the core-hop kid carrier; only the tid's source moves (whp registry), which lands at TKT-316i when the whp route exists.
  - **TKT-293** `open` cites `apps/gateway/src/booking/payment-webhook.controller.ts` at line 42 — stale after this ticket; re-pin is TKT-293's owner's (supervisor lane), recorded here as a handoff, not edited in this ticket.
  - No venue changes; no `git push`; no changes to `apps/core` (`ApplyPaymentSignal` stays refuse-only).

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. Read `apps/gateway/src/booking/payment-webhook.controller.ts` — `POST /api/v1/webhooks/payment` refuses every input; there is no supported header Stripe could send `x-payment-tenant` on (Stripe sends only `Stripe-Signature` + raw JSON to a registered endpoint URL).
2. Read `apps/core/internal/server/booking_grpc.go:548-576` — the only downstream is an unconditional `codes.Unavailable` fail-closed return.
3. Observe the route exists in the served gateway and in `booking.registration.spec.ts` as if it were a live ingress.

**Expected:** No dead Stripe-accepting surface exists that cannot receive a Stripe event; the ADR pins the one real route.
**Actual:** A tenant-agnostic refusal-only stub is registered and documented as the webhook ingress, contradicting the accepted ADR-041 D11/D12 pin.
**Reproduces on:** HEAD `877f14d02`, `develop`.

**The fix** — delete the three files; revise `booking.module.ts` and `booking.registration.spec.ts`; amend ADR-039 D16 family in place (round 5) with the ruling citation.

## Implementation details

- ADR-039 D16 text commits to (after revision): the webhook is `POST /api/v1/webhooks/stripe/<whp_uuid>`; the path token is the opaque `whp_<uuid>` routing token bound (Transit-wrapped) to the tenant's endpoint secret per ADR-041 D10/D11 — **never a tenant id**; Stripe-originated deliveries carry no header, the URL token is the routing credential; internal callers use an `x-integration-tenant`-class hint (ADR-041 D11.7); `x-payment-tenant` remains the core-hop metadata key.
- D16b/D16c carry over verbatim to this route family (raw-body byte capture with pre-parse bound; fail-closed source-address fixed-window limiter; every failure collapses to the D10b uniform refusal).
- The stub retired here is **replaced by no route** until TKT-316i lands; until then there is no Stripe ingress in the gateway, which is the honest state of the tree and matches `ApplyPaymentSignal`'s refuse-only posture (`booking_grpc.go:548-576`).
- Gateway spec changes are mechanical: the two webhook tests in `booking.registration.spec.ts` become one assertion of absence on the module's composed route set.

## Plan

1. Cut this ticket + index row (supervisor).
2. ADR-039 D16-family revision (architect) — docs/adr only; re-enters the review loop: security + backend-lead verdicts recorded on the ADR's decision log; the file is `accepted` (2026-10-22) and no agent flips `Status`; re-ratification of the amended decision is the user's alone.
3. Gateway stub removal (backend-dev) — three file deletions + two files updated; `npx jest src/booking --ci` green with no `failed`.
4. QA gate (owner: backend-lead): code review of the delivered diff (full review — auth/webhook surface), seven criteria, `A` floor, recorded in `## Audit`.
5. Lead close-out (owner: supervisor): verify ACs ticked, commits landed, review + doc-integrity gate cited; flip `Status` to done in the same commit; append `docs/sessions/2026-11-12.md` section; mirror the index row.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Retire `/api/v1/webhooks/payment` rather than repurpose it for internal callers | User ruling (a), 2026-11-12. The route had no Stripe-reachable path (Stripe cannot set `x-payment-tenant`), the core downstream is an unconditional fail-closed refusal, and ADR-041 (accepted) already pins the single Stripe ingress per tenant (`whp_<uuid>` path segment). A dead scaffold that looks like surface is worse than no surface — it misleads every reader into thinking a webhook path exists. | (b) Keep the stub inert and wire it later (rejected: it misdescribes the ingress forever; the `__forInternal` case never materialised; ADR-041 pins the shape already). (c) Keep both routes permanently (rejected: two uniform-refusal pipelines, two Transit namespaces, two dedup tables — the exact drift class ADRs exist to prevent). |
| 2026-11-12 | ADR-039 amended in place (round 5), not a new ADR / no ADR-041 edit | ADR-039 is `accepted` (2026-10-22), not `draft` — corrected at dispatch time after the architect flagged the mis-premise; the mandate remains the 2026-11-12 user ruling (a), which asks for exactly this amendment. ADR-041 is `accepted` — bytes are pinned; nothing in it requires change (it never named this route). The ruling resolves the ADR-039 vs ADR-041 contradiction in ADR-041's favor. For an accepted ADR, an in-place revision under explicit user ruling is the house mechanism used for the ADR-041 amendments; the amended text re-enters the review loop and re-ratification returns to the user. | Superseding ADR-041 (rejected: user ruled the opposite — its pin wins). New ADR for "retire a stub" (rejected: ADR-039 D16 is where the wrong pin lives; a new ADR would strand the correction away from its subject). |
| 2026-11-12 | `x-payment-tenant` survives as the core-hop metadata key only | ADR-041's hint-carrier binding splits Stripe-originated (path segment, `whp_<uuid>`) from internal callers (header hint). The tid must still reach core as a hint for `D10b` routing; the key name is referenced across TKT-051l/ADR-039 decision text, so renaming is gratuitous churn. Only the *source* of the tid changes. | Rename the key now (rejected: gratuitous churn across standing draft tickets citing it). |
| 2026-11-12 | TKT-051a (done) and TKT-051i (done) not edited; TKT-293 re-pin handed off to its owner | Done tickets are immutable records; the ADR revision is the supersession record. TKT-293's one-line citation of the retired file is its owner's to re-pin; editing another lane's open ticket from here crosses the commit-ownership line for no gain the ADR row cannot make. | Editing done tickets to "fix" history (rejected: violates append-only). Editing TKT-293 here (rejected: not this ticket's slice; recorded as handoff). |
| 2026-11-12 | Accepted-ADR correction, applied at dispatch | The ticket's Goal/Scope/Plan/AC7 were authored on the false premise that ADR-039 was `draft`; the tree (and the ticket's own linked context) show `accepted` (2026-10-22). Premise corrected in place; the round-5 delivery under user ruling (a) stands; the review loop re-entry and the user's re-ratification are now the explicit gates. No historical row above this one is rewritten. | Leaving the false premise (rejected: would mis-instruct the reviewers and the user; the gate must name the actual lifecycle). |

## Acceptance criteria

- [x] AC1: The three stub files are deleted — pass bar: `test ! -f apps/gateway/src/booking/payment-webhook.controller.ts && test ! -f apps/gateway/src/booking/payment-webhook.spec.ts && test ! -f apps/gateway/src/booking/webhook-rate-limiter.ts` → exit 0.
- [x] AC2: The gateway module no longer registers the stub — pass bar: `! grep -n -E "PaymentWebhookController|WebhookRateLimiter" apps/gateway/src/booking/booking.module.ts` → exit 1 (no matches).
- [x] AC3: The registration spec asserts absence — pass bar: `grep -q "absent\|retired" apps/gateway/src/booking/booking.registration.spec.ts` → exit 0; and `! grep -n "PaymentWebhookController" apps/gateway/src/booking/booking.registration.spec.ts` → exit 1.
- [x] AC4: The gateway booking slice builds and tests green — pass bar: `cd apps/gateway && out=$(npx jest src/booking --ci 2>&1) && echo "$out" | grep -q 'Tests:' && ! echo "$out" | grep -qE 'Tests:.*failed'` → exit 0.
- [x] AC5: ADR-039 D16 family pins `/api/v1/webhooks/stripe/<whp_uuid>` as the only Stripe webhook ingress — pass bar: `grep -q "whp_" docs/adr/ADR-039-client-journey-booking-slots-transport.md && grep -q "RETIRED" docs/adr/ADR-039-client-journey-booking-slots-transport.md` → exit 0; and `grep -n "POST /api/v1/webhooks/payment —" docs/adr/ADR-039-client-journey-booking-slots-transport.md` shows only the retirement note (no live pin).
- [x] AC6: ADR-039 carries a REVISION 5 decision-log row citing the 2026-11-12 user ruling — pass bar: `grep -q "REVISION 5" docs/adr/ADR-039-client-journey-booking-slots-transport.md` → exit 0.
- [x] AC7: ADR-039 review loop re-run on the round-5 text — security and backend-lead re-ACCEPT at or above B− (append-only rows on the ADR); the file's `Status` stays `accepted` (only the user may re-ratify the amended decision; no agent flips or edits it); the user is presented with the amendment for re-ratification.
- [x] AC8: The doc-integrity gate exits 0 — pass bar: `node scripts/gate-doc-integrity.mjs` → exit 0.
- [x] AC9: No Stripe ingress exists in the gateway after this ticket — pass bar: `cd apps/gateway && out=$(npx jest src/booking --ci 2>&1) && ! echo "$out" | grep -E 'webhooks/payment'` → exit 0; and `grep -rn "webhooks/payment" apps/gateway/src` → no matches (exit 1).
- [x] AC10: `apps/core` is untouched — pass bar: `git diff --name-only HEAD...HEAD -- apps/core` is empty for this ticket's commits.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
test ! -f apps/gateway/src/booking/payment-webhook.controller.ts && test ! -f apps/gateway/src/booking/payment-webhook.spec.ts && test ! -f apps/gateway/src/booking/webhook-rate-limiter.ts  → exit 0
cd apps/gateway && npx jest src/booking --ci  → Tests: summary, no failed
node scripts/gate-doc-integrity.mjs  → exit 0, REGRESSION 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-12 | architect | ADR-039 round-5 revision — commit `ad4b17a22defb3d0d483c270d2e342bad9611230` | PASS — gate-doc-integrity exit 0 (REGRESSION=0); gate-session-stamp-order exit 0; gate-session-stamp-future exit 0; propagation PASS; landed under user ruling (a) 2026-11-12 authority; mis-premise (file is `accepted`, not `draft`) corrected in this ticket's decision log same day |
| 2026-11-12 | security | ADR-039 round-5 verdict — commit `432bbbec4368dd2cf8fe7fe72e0379974c3dbd7d` | ACCEPT — grade B (≥B−); per-criterion re-measured; two non-blocking corrections filed (both applied by 53696452) |
| 2026-11-12 | backend-lead | ADR-039 round-5 verdict — commit `0b4c99d18951ea6a5e8dd3e237b0d0572f8cf8de` | ACCEPT — grade B (≥B−); buildability half; hand-off recorded: TKT-316i as cut lacks the 64 KiB pre-parse raw-body bound and fail-closed source-address limiter bars (they bind the lane via ADR-041 D11.2 and D16b/D16c; fix lands at TKT-316i's pre-flight) |
| 2026-11-12 | backend-dev | Gateway stub removal + jest — commit `52a9989987d91cad72ac1084c7949e8a63f7ac77` | PASS — jest src/booking 33/33 (8 suites); `tsc --noEmit` exit 0; `eslint src/booking` exit 0 (0 errors; 53 pre-existing warnings, not widened); zero references to the retired route/module in apps/gateway/src |
| 2026-11-12 | backend-lead | **Code review (QA stage) — grade A** | PASS — seven criteria on the delivered diff (`52a9989987d91cad72ac1084c7949e8a63f7ac77`, grade **A**, floor A met). A Quality: clean final shape — `booking.module.ts:48` registers `BookingController` only; `booking.registration.spec.ts` asserts six paths + absence; no dead imports; the commit's comments are truthful (module comment pins TKT-316i as owner of the `/api/v1/webhooks/stripe/<whp_uuid>` ingress, no existing-route claim). B Pragmatic: exactly 3 deletions + 2 edited files + this ticket's own docs — zero drive-by. Notes, NOT fixed here (review-only mandate): stale rawBody comment `apps/gateway/src/main.ts:26-29` still says "the payment webhook … the route forwards `req.rawBody` unparsed" — no such route exists; `rawBody: true` itself stays (ADR-039 round 5 pins it for TKT-316i's whp_ route) — comment re-pin handed to the next authorized edit. `apps/gateway/src/booking/booking-error-allowlist.ts:240` comment ("Collapse a thrown webhook failure") + the payment-refusal helpers (`mapPaymentRefusal`/`collapsePaymentFailure`/`PAYMENT_*`, `:186-245`) are now unreferenced by production code (spec-alive only); kept deliberately — ADR-039 D10b(d) binds them to TKT-316i; same comment re-pin handed off. C Secure: no webhook ingress remains; `apps/core` untouched (`ApplyPaymentSignal` stays refuse-only, AC10); no authz change; no install surface; spec leaks nothing. D Production-grade: removing an unusable refusal-only route changes prod behavior only by deleting dead surface; dev/test mode (jest DI graph, no network) green 33/33 (8 suites). E Testability: absence assertion verified empirically discriminating — a planted `/api/v1/webhooks/*` route on a composed controller flips the exact predicate at `booking.registration.spec.ts:113`; routes array non-empty (six entries). Limitation recorded (not a regression — the pre-change presence assertion had the same shape): the absence test covers the composed set (Booking + Availability controllers); a future webhook controller re-registered in `BookingModule` without extending the spec's `routes` composition would not trip it — the hard bars are the AC9 greps (pass) and module-level review. F Goal & Scope: Goal met in full on the gateway lane (stub retired; six-path served set; ADR pointer honest; TKT-316i not built, ADR-041 untouched); AC1/AC2/AC3/AC4/AC9/AC10 pass at HEAD; AC5–AC8 belong to the ADR/doc lanes (security round-5 ACCEPT grade B, backend-lead round-5 ACCEPT grade B, architect's two corrections landed, doc-integrity gate exit 0). G Hygiene: `tsc --noEmit` exit 0; `eslint src/booking` exit 0 (0 errors; 53 pre-existing `no-explicit-any`/unused-vars warnings, not widened); `jest src/booking --ci` 33/33; no deprecated API introduced (deletions + spec rewrite within existing patterns). Grade A (not A+): two comment-truth defects in the retired seam's immediate neighbourhood (main.ts rawBody comment; booking-error-allowlist.ts:240) and the composed-set limitation of the absence assertion — none IN the delivered diff, none blocking; recorded as follow-ups, not fix obligations of this ticket. No REQUESTED-CHANGES items. |
| 2026-11-12 | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | PASS — exit 0; REGRESSION=0; HISTORICAL-DISCLOSED=291 (PLACEHOLDER=1, UNDATED=0); date 2026-11-12; `VERDICT: PASS — no REGRESSION-class finding` |
| 2026-11-12 | supervisor | Close verdict + commits: `eb595dc8` (cut) · `52a9989` (gateway stub removal) · `ad4b17a` (ADR round 5) · `f74e33f` (premise fix) · `5369645` (corrections) · `432bbbe` (security verdict) · `0b4c99d` (backend-lead verdict) · `16ace7b` (code review grade A) · `4e70d9b` (doc-integrity PASS) | All 10 ACs re-run verbatim this session (AC1/AC2/AC3/AC4/AC9 greps exit as specified; jest src/booking 33/33; AC5/AC6 PASS; AC10 zero apps/core commits; AC7 both re-ACCEPTs filed, Status stays `accepted`). Code review grade A (floor met). QA-gate pipeline complete: test → static → code review (A) → doc-integrity (REGRESSION 0, HISTORICAL-DISCLOSED 291 reported-never-rewritten) → close. Status → done. ADR-039 round-5 amendment still awaits the user's re-ratification — presented explicitly to the user; no agent may set it. |

## Files touched (TKT-354)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-354-retire-payment-webhook-stub.md | Cut (this file) | eb595dc8 |
| docs/tickets/README.md | Index row | eb595dc8 |
| docs/adr/ADR-039-client-journey-booking-slots-transport.md | D16 family revision (round 5) | ad4b17a22defb3d0d483c270d2e342bad9611230 |
| apps/gateway/src/booking/payment-webhook.controller.ts | Deleted | 52a9989987d91cad72ac1084c7949e8a63f7ac77 |
| apps/gateway/src/booking/payment-webhook.spec.ts | Deleted | 52a9989987d91cad72ac1084c7949e8a63f7ac77 |
| apps/gateway/src/booking/webhook-rate-limiter.ts | Deleted | 52a9989987d91cad72ac1084c7949e8a63f7ac77 |
| apps/gateway/src/booking/booking.module.ts | Remove stub registration | 52a9989987d91cad72ac1084c7949e8a63f7ac77 |
| apps/gateway/src/booking/booking.registration.spec.ts | Assert absence | 52a9989987d91cad72ac1084c7949e8a63f7ac77 |
| docs/tickets/TKT-354-retire-payment-webhook-stub.md | Mis-premise correction (ADR-039 is `accepted`, not `draft`); audit rows + landed evidence | f74e33f3 |
| docs/sessions/2026-11-12.md | backend-dev session hunk | 52a9989987d91cad72ac1084c7949e8a63f7ac77 |
| docs/adr/ADR-039-client-journey-booking-slots-transport.md | Architect round-5 revision session + two round-5 reviewer corrections (rawBody claim; row-504 citation) | ad4b17a22defb3d0d483c270d2e342bad9611230; 536964529deee7cc95a3747c3f9f6405d843da54 |
| docs/adr/ADR-039-client-journey-booking-slots-transport.md | security round-5 ACCEPT (row) + session | 432bbbec4368dd2cf8fe7fe72e0379974c3dbd7d |
| docs/adr/ADR-039-client-journey-booking-slots-transport.md | backend-lead round-5 ACCEPT (row) + session | 0b4c99d18951ea6a5e8dd3e237b0d0572f8cf8de |
| docs/tickets/TKT-354-retire-payment-webhook-stub.md | QA-stage code review verdict filed (grade A) | 16ace7bdb |
| docs/tickets/TKT-354-retire-payment-webhook-stub.md | devops-qa doc-integrity verdict filed | 4e70d9b34acb377a974fbe140a5ef87d08278736 |
| docs/sessions/2026-11-12.md | architect/security/backend-lead/devops-qa session hunks | ad4b17a2; 53696452; 432bbbec; 0b4c99d1; 16ace7bdb; 4e70d9b3 |

## Risks / open questions

- ADR-039 re-enters review: if security or backend-lead return REQUEST-CHANGES on the revised D16 text, the revision is fixed and re-submitted (max 10 rounds per the ADR rubric); the gateway stub removal is independent of the ADR text and does not wait on the loop.
- TKT-293 line 42 cites the deleted controller — re-pin is TKT-293's owner's act; recorded as a handoff, not edited here.
- TKT-051a's done-AC13/AC20 text references the retired route — immutable; the ADR revision is the supersession record.
- ADR-041's Alternatives row cites `payment-webhook.controller.ts:21-27` — historical citation in an accepted ADR; ADR-041 is not edited.
- The whp-ingress build itself (TKT-316i) remains unbuilt; until it lands there is no Stripe ingress anywhere — deliberate, and consistent with `ApplyPaymentSignal`'s refuse-only posture.
- Stale neighbourhood comments (non-blocking, code-review A): `apps/gateway/src/main.ts:26-29` still describes the retired raw-body webhook comment (`rawBody: true` itself stays — the whp_ route will read `req.rawBody`), and `apps/gateway/src/booking/booking-error-allowlist.ts:240` + the `mapPaymentRefusal`/`collapsePaymentFailure`/`PAYMENT_*` helpers (`:186-245`) are spec-alive but production-unreferenced — kept deliberately (ADR-039 D10b(d) binds them to TKT-316i). Re-pin both comments at the next user-authorized edit.
- TKT-316i as cut has NO bars for the pre-parse raw-body 64 KiB bound and the fail-closed source-address fixed-window limiter (verified at review: grep for `limiter`/`64` over its cut returns nothing). They bind the lane via ADR-041 D11.2 and ADR-039 D16b/D16c — they must enter the ACs at TKT-316i's promotion pre-flight (cap-10 loop), else the lane ships without the two controls the retired stub carried.
