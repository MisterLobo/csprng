<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-293f — Web transport for the deferred provider self-join evidence contract (child of TKT-293)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend
- **Status:** draft
- **Parent:** [TKT-293](TKT-293-provider-journey-transport.md) (provider-journey transport)
- **Depends on:** [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) (the gateway route this transport proxies); [TKT-293c](TKT-293c-web-provider-journey-transport.md) (the same-origin bearer proxy, the client rewrite, and the `NOT_YET_SERVED` markers this ticket extends)
- **Blocked on:** the storage/policy prerequisites of [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) / [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) — [TKT-103e](TKT-103e-verification-columns.md), [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [TKT-103f](TKT-103f-requirement-driven-intake-form.md), [ADR-038](../adr/ADR-038-vertical-policy-subject.md) status as recorded in those tickets (`reviewed` (round 14, grade B) — NOT `accepted` since 2026-11-01; implementation remains gated on the user's acceptance + TKT-103d/103e/103f) — and the **promotion review-loop** ([TKT-258](TKT-258-draft-ticket-preflight-agent-clause.md)). The `NOT_YET_SERVED` marker for evidence is removed only when the route behind it serves.
- **Blocks:** [TKT-293](TKT-293-provider-journey-transport.md) contract 16 close; the `apps/web/src/app/provider/join/page.tsx` self-join page's live submit path
- **Refs:** [TKT-290a](TKT-290a-web-discovery-refresh-safe-transport.md) (the same-origin bearer-proxy pattern), [TKT-115](TKT-115-dashboard-refresh-session.md) (the HttpOnly-cookie ruling), [TKT-050a](TKT-050a-solo-provider-self-join-intake.md) (the no-token intake the page serves)
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer); frontend-lead (review); frontend-testing (testing); frontend-qa (QA); devops-qa (doc-integrity); frontend-lead (closer)
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`

## Goal

Make the provider self-join page's evidence submission live end-to-end (browser → web → gateway → Core) by extending the provider-journey transport [TKT-293c](TKT-293c-web-provider-journey-transport.md) builds: route the `submitEvidence` call through the same-origin server-side proxy to [TKT-293e](TKT-293e-gateway-submit-evidence-route.md)'s `POST /api/v1/providers/join/evidence`, rewrite the client call to the [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [TKT-103f](TKT-103f-requirement-driven-intake-form.md) `{evidence: Record<string,string>}` shape, and **remove the `NOT_YET_SERVED` marker for evidence only** — the other five deferred markers stay, so the client still names what it cannot serve. The proxy must carry this one unauthenticated contract without a bearer and without 401-ing a cookieless caller.

## Background / context

- **The client call exists and is the wrong shape.** `submitEvidence({licenseNumber, certificationBody, expiryDate})` → `POST /providers/join/evidence` (`apps/web/src/lib/provider-journey/api.ts:398-406`), consumed by `apps/web/src/app/provider/join/page.tsx`. [TKT-103f](TKT-103f-requirement-driven-intake-form.md) records this as the hardcoded regulated form and fixes the submit body as `{evidence: Record<string,string>}` keyed by requirement key — no vertical or industry key ever sent. This ticket rewrites the call to that shape; it does not keep the triple.
- **The `NOT_YET_SERVED` marker for evidence is 293c's to remove.** [TKT-293c](TKT-293c-web-provider-journey-transport.md) marks six contracts (invitations ×3, profile ×2, evidence ×1). This ticket removes exactly one marker — evidence — and leaves the other five byte-identical. The marker count going from ≥6 to ≥5 is the proof.
- **The proxy pattern exists and assumes a cookie.** [TKT-293c](TKT-293c-web-provider-journey-transport.md) §1: the same-origin route reads the `HttpOnly` `csprng_auth_token` cookie server-side, attaches the bearer, and returns 401 `invalid_or_expired` when the cookie is missing. That is right for the ten authed wave-1 calls and **wrong for this contract**, whose auth is `none`: a self-join applicant typically has no session cookie at all. The proxy therefore needs a per-contract exception, stated below, not a general loosening.
- **The cookie's attributes are not this ticket's.** [TKT-115](TKT-115-dashboard-refresh-session.md) / [TKT-112](TKT-112-login-redirect-dashboard.md) own them. The proxy reads the cookie where one exists and never returns the token to JS.
- **The envelope is single-parser.** The client parses `{code, message, request_id?}` (`api.ts:8-12`); the gateway already emits it. The proxy returns the gateway's status and body **unchanged**.

## Scope

### In scope

- The same-origin proxy at `apps/web/src/app/api/provider-journey/[...path]/route.ts` (293c's file): allow `POST …/providers/join/evidence` to reach the gateway **with no cookie and no bearer** (no 401), while every other path keeps the existing cookie-attach-or-401 behaviour. The proxy forwards the method, path, body, and `x-request-id` (generated if absent) to the gateway for this path exactly as for the authed paths.
- The client rewrite in `apps/web/src/lib/provider-journey/api.ts`: `submitEvidence(evidence: Record<string, string>)` posting `{ evidence }` to the same-origin proxy; the response `{ membershipId }` parsed through the existing single envelope parser.
- **Removing the `NOT_YET_SERVED` marker for `submitEvidence` only**, with a comment naming [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) / [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) as landed. The other five markers stay, byte-identical.
- Tests: `npx nx run @csprng/web:test -- --testPathPatterns='lib/provider-journey|api/provider-journey'` (the suite 293c owns, extended by this ticket's cases).

### Out of scope / non-goals

- **The gateway route and the Core RPC** — [TKT-293e](TKT-293e-gateway-submit-evidence-route.md), [TKT-293d](TKT-293d-core-submit-evidence-rpc.md).
- **The intake form's requirement-driven rendering** — [TKT-103f](TKT-103f-requirement-driven-intake-form.md) owns rendering the typed fields from the server's requirement list; **the intake contract** — [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) owns the `{evidence}` shape this ticket consumes. This ticket rewrites the transport call to the fixed shape; it does not re-derive the shape or render the fields.
- **The other five deferred contracts** — their markers stay; their server sides land with their blockers.
- **Changing the cookie's attributes** — [TKT-115](TKT-115-dashboard-refresh-session.md) / [TKT-112](TKT-112-login-redirect-dashboard.md).
- **The in-memory `token-store` on other surfaces** — off the provider journey's path only, per 293c.
- **Any policy decision** — which keys, whether the bundle satisfies them, whether the provider is released. The client sends the map the form collected; it never narrows the requirement set.

### Boundary rule for every interface this ticket consumes

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| The same-origin proxy + `NOT_YET_SERVED` markers ([TKT-293c](TKT-293c-web-provider-journey-transport.md)) | drives **only** the evidence path (the no-cookie exception) and the evidence marker's removal; the ten wave-1 calls and the other five markers stay 293c's | 293c owns the proxy, the client rewrite, and the marker set |
| The gateway route ([TKT-293e](TKT-293e-gateway-submit-evidence-route.md)) | **calls** it through the proxy; the `{evidence}` → `{membershipId}` contract is consumed as fixed | 293e owns the route, the DTO, and the status mapping |
| The intake contract + typed keys (103d / 103f) | **consumes** `{evidence: Record<string,string>}` as the fixed submit shape | 103d owns the contract; 103f owns the requirement-list-driven field rendering |
| The `provider/join` page ([TKT-050a](TKT-050a-solo-provider-self-join-intake.md)) | rewires its submit call to the rewritten client function; the page's intake UX and routing stay 050a's | 050a owns the intake surface; 103f owns its requirement-driven form |
| The envelope `{code, message, request_id?}` | parses it with the existing single parser; the proxy relays it unchanged | the gateway owns the envelope; a second parser is nobody's |

## Implementation details

### 1. The proxy exception (the only proxy change)

`apps/web/src/app/api/provider-journey/[...path]/route.ts`, in the route handler:

1. Compute the upstream path as today.
2. **If the path is exactly `providers/join/evidence` and the method is `POST`:** skip the cookie read entirely for auth purposes — do **not** return 401 when `csprng_auth_token` is absent — and forward with **no `Authorization` header** (even if a cookie happens to exist, this contract's auth is `none`; attaching a bearer would assert an authority the contract does not carry). Forward the body and `x-request-id` (generated if absent) as today; return the gateway's status and body unchanged.
3. **Every other path:** byte-identical to 293c's behaviour (cookie read server-side, bearer attached, missing cookie → 401 `invalid_or_expired`).

The exception is keyed on the exact path + method, not on a header the client sets — a client-asserted "this one is anonymous" flag would let any caller opt out of auth on authed paths.

### 2. The client

```ts
export async function submitEvidence(evidence: Record<string, string>): Promise<{ membershipId: string }> {
  return await request<{ membershipId: string }>('/providers/join/evidence', { method: 'POST', body: { evidence } });
}
```

- The call goes to the **same-origin proxy** (293c's base-URL rewrite), not to `/api/v1` directly and not to `NEXT_PUBLIC_GATEWAY_URL` — the proxy is what makes the call reachable after a hard refresh.
- The body is `{ evidence }` — the map the form collected, keys untouched, no key added, renamed, or dropped client-side, and **no vertical/industry key ever sent**.
- The response `{ membershipId }` is parsed by the existing single envelope parser; no second parser is added.
- The `NOT_YET_SERVED` marker on this function is **removed**, replaced by a comment naming [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) / [TKT-293d](TKT-293d-core-submit-evidence-rpc.md). The other five markers are untouched.

### 3. The page call site

`apps/web/src/app/provider/join/page.tsx` calls the rewritten `submitEvidence(evidenceMap)` with the map the form (103f's rendering, when it lands) collected. Until 103f lands, the page passes the map it has; this ticket does not build 103f's requirement-driven rendering and does not hardcode field names in the page.

### 4. Tests

- `TestProxyEvidencePostNeedsNoCookie` — `POST …/providers/join/evidence` with no cookie reaches the upstream (no 401), with no `Authorization` header.
- `TestProxyEvidencePostForwardsBodyAndRequestId` — the `{evidence}` body and `x-request-id` reach the upstream unchanged; the gateway body returns unchanged.
- `TestProxyAuthedPathsStill401WithoutCookie` — a wave-1 path with no cookie still returns 401 `invalid_or_expired` (the exception did not leak).
- `TestClientSubmitEvidenceSendsEvidenceMapOnly` — the captured request body is `{ evidence: { "<requirement key>": "<value>" } }`; the client sends no triple field and no vertical/industry key.
- `TestEvidenceMarkerRemovedOthersKept` — `NOT_YET_SERVED` count is exactly 5 after this ticket, and no marker remains on `submitEvidence`.
- `TestClientStillHasSixteenContracts` — the parent's call-site extraction over `api.ts` is still 16 (no contract added or dropped).

## Prerequisites

- **No live infrastructure.** The proxy tests stub the upstream fetch; the client tests stub the proxy (293c's posture, unchanged).
- **The web app's jest setup** (`@csprng/web:test`) and `tsc --noEmit`.
- **The STOP LINE** — if the jest setup is unavailable, record it and stop; never prove this ticket with a manual click-through.

## Plan

1. Add the `providers/join/evidence` no-cookie exception to the proxy route and its tests.
2. Rewrite `submitEvidence` in the client to the `{evidence}` shape through the same-origin proxy; remove the evidence `NOT_YET_SERVED` marker only.
3. Rewire the `provider/join` page's submit call to the rewritten function (no rendering change).
4. Run the scoped jest suite, `tsc --noEmit`, and the doc-integrity gate.
5. QA gate (owner: frontend-testing + frontend-qa + frontend-lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-05 | Cut as `TKT-319`, a draft child of `TKT-293`, at **P3**, mirroring 293c's web-layer slice for the single deferred evidence contract. Ticket number 319 verified as the next free sequential number (`node scripts/gate-ticket-uniqueness.mjs` → PASS before creating; max existing numeric ID 316 in the tree). | The parent names contract 16 and defers it; 293c marks it `NOT_YET_SERVED` and expressly does not serve it, so the deferred contract needs its own web slice exactly as the wave-1 contracts have. P3 matches [TKT-317](TKT-317-core-submit-evidence-rpc.md) / [TKT-318](TKT-318-gateway-submit-evidence-route.md): enabling work on a decided-but-blocked contract. | **293f lettered child** (rejected: the cut instruction requires the next free sequential numbers, verified against the uniqueness gate); **P8** (rejected: 103f's P8 is the *form's* rendering priority; this is the transport that makes the contract live, and it blocks the page's submit path); **folding into 293c** (rejected: 293c's scope is the wave-1 transport + the six markers, and one ticket = one lane, one close bar). |
| 2026-11-05 | The proxy exception is **keyed on the exact path + method** (`POST providers/join/evidence`), skips the cookie for auth, and forwards **no bearer**; every other path is byte-identical to 293c. | The contract's auth is `none`, so a cookieless caller is the normal case, not an error — 401-ing it would make the contract unreachable for the exact applicant it serves. Keying on path+method (not a client-set header) means no caller can opt an authed path out of auth. Not attaching a bearer even when a cookie exists keeps the contract's authority honest: an applicant who happens to hold a session is still submitting as a no-token applicant. | **A client-set "anonymous" header/flag** (rejected: any caller could set it on any path and bypass auth — the exception must be server-keyed); **attaching the bearer when a cookie exists** (rejected: it asserts an authority the `none`-auth contract does not carry, and couples the no-token intake to session state); **a separate proxy route for evidence** (rejected: two proxy files for one transport — the client would carry two base URLs for one journey, and 293c's single-proxy shape is the pattern). |
| 2026-11-05 | The client call is rewritten to `{evidence}` and **only the evidence marker is removed** (count ≥6 → exactly 5); the response parsed is `{membershipId}` via the existing single parser. | `{evidence}` is the 103d/103f shape and the shipped triple is recorded as wrong by 103f. Removing only the evidence marker is what makes the deferral set auditable: the other five contracts are still not served, and their markers must keep saying so — a ticket that removed all six would claim five contracts it does not serve. | **Removing all six markers** (rejected: five contracts would then fail silently again — the exact silence the markers exist to prevent); **keeping the triple** (rejected: 103f records it as the wrong shape); **a second envelope parser for the new response** (rejected: the gateway already emits the one shape the client parses). |
| 2026-11-05 | Renumbered TKT-319 to TKT-293f, a lettered child of TKT-293 (supersedes the numbering rationale in the cut row above, left intact as append-only history) | Lettered children share the parent numeric ID per AGENTS.md, following the TKT-293a / 293b / 293c pattern; a sequential top-level number would orphan this web slice from its parent | Keeping TKT-319 (rejected: a top-level number misstates the family and orphans the slice from TKT-293) |
| 2026-11-05 | **Superseding row (P18/B4): ADR-038 has been accepted since 2026-11-01 (Status accepted at docs/adr/ADR-038-vertical-policy-subject.md line 5); implementation remains gated on TKT-103d, TKT-103e and TKT-103f on their own terms. This row corrects the Blocked on line above, which itself stays byte-identical as history and is not edited.** | ADR-038 acceptance clears the ADR gate but does not land the six verification columns (103e) or the intake policy (103d/103f), so the evidence marker remains in place until the route behind it serves on those terms; the cut-time Blocked on line citing ADR-038 as draft is superseded by this dated row rather than edited, per the append-only decision-log rule. | Editing the Blocked on line in place (rejected: append-only history — a superseding row names what it replaces); treating ADR-038 acceptance as unblocking implementation outright (rejected: 103d/103e/103f gate implementation on their own terms). |
| 2026-11-06 | **Settled P30 (header-field correction, not a decision-log rewrite): the `Blocked on` line (line 11) now records ADR-038 as `accepted` (2026-11-01), superseding the cut-time `draft` parenthetical. The P18 superseding decision row above stays byte-identical as history. Verified by execution 2026-11-06: `grep -n 'accepted.*2026-11-01' docs/tickets/TKT-293f-web-submit-evidence-transport.md` (post-edit); the ADR-038 acceptance date is the pre-settled P30 ruling, not re-litigated here.** | The P18 row corrected the decision log but left the header at the cut-time `draft` state, so a reader of the ticket's first screen still saw a stale gate; the header-field correction aligns the live text with the settled ruling without rewriting history. Implementation remains gated on TKT-103d, TKT-103e and TKT-103f on their own terms. | Editing the P18 row in place (rejected: decision logs are append-only — the row stands as the repair record); leaving the header at `draft` (rejected: false of the settled acceptance and a lifecycle blocker); treating ADR-038 acceptance as unblocking implementation outright (rejected: 103d/103e/103f gate implementation on their own terms). |
| 2026-11-06 | **Settled P31 (header-field correction, not a decision-log rewrite): the `Blocked on` line (line 11) and the Risks BLOCKED line now record ADR-038 as `reviewed` (round 14, grade B) — NOT `accepted` — superseding the P18/P30 `accepted`-since-2026-11-01 claims. The P18 and P30 rows above stay byte-identical as history. Verified by execution 2026-11-06: `git show HEAD:docs/adr/ADR-038-vertical-policy-subject.md | sed -n '5p'` → `reviewed` (round 14, B); the accepted claim came from an uncommitted worktree diff that also returns the ADR to draft, and no agent may set `accepted` (user-owned). Implementation remains gated on the user's acceptance + TKT-103d/103e/103f on their own terms.** | The P30 row corrected the header to a false `accepted` state; the HEAD truth is `reviewed`, and a dependency on an unaccepted, user-owned ADR is a §2a hard stop — the header must not commission the next lane on a cleared gate. | Editing the P18/P30 rows in place (rejected: decision logs are append-only — the P31 row is the repair record); treating ADR-038 as `accepted` (rejected: false of HEAD at line 5); treating the worktree round-15 diff as acceptance (rejected: it returns the ADR to `draft`); weakening any AC bar (rejected: the close bar is satisfiable after the user's acceptance). |
| 2026-11-07 | **Promotion pre-flight pass 1: HOLD (technical + lifecycle, grade C — below the B- floor).** Evidence verified by execution: grep -c NOT_YET_SERVED api.ts = 7 (ticket assumed >=6, AC5 demands 5); grep -c submitEvidence api.ts = 0 (TKT-103f landed submitIntakeEvidence/fetchIntakeRequirements at api.ts:428/435 and rewired provider/join/page.tsx, so Background:398-406 pins a deleted symbol); contract extraction = 17 (AC6 demands 16); git show HEAD:docs/adr/ADR-038-vertical-policy-subject.md sed -n 5p = accepted revision round 15 2026-11-01 (P31 reviewed/NOT-accepted header and Risks line are stale); response shape {membershipId} Impl vs landed IntakeResponse{vertical,requirements,missing,attached} client and membership_id gateway; AC7 compound. The section-2a ADR hard stop is NOT in force at HEAD, and the deliverable-absent RED (proxy exception + six named tests absent) is overridable. Numbered fix set handed to the fix lane on user go-ahead; no status flip. | Two-lane HOLD with executed per-bar evidence is the promotion-loop outcome; every blocker is a bar that cannot go green as written, not work that is simply missing. | Promoting as-is (rejected: AC5/AC6 are unsound by construction, and dispatching would run the lane against a client symbol the tree no longer has). |

## Acceptance criteria

- [ ] **AC1 — the proxy serves the evidence POST with no cookie and no bearer.** Bar: `npx nx run @csprng/web:test -- --testPathPatterns='api/provider-journey' --silent` → exit 0 **with `TestProxyEvidencePostNeedsNoCookie` present and green** (jest output names it).
- [ ] **AC2 — the proxy forwards the evidence body and request-id and returns the envelope unchanged.** Bar: the AC1 run includes `TestProxyEvidencePostForwardsBodyAndRequestId` green; `grep -c 'providers/join/evidence' 'apps/web/src/app/api/provider-journey/[...path]/route.ts'` → exit 0, output ≥ 1.
- [ ] **AC3 — the authed paths are unchanged.** Bar: the AC1 run includes `TestProxyAuthedPathsStill401WithoutCookie` green; `grep -c 'invalid_or_expired' 'apps/web/src/app/api/provider-journey/[...path]/route.ts'` → exit 0, output ≥ 1 (the 401 path still exists).
- [ ] **AC4 — the client sends the evidence map only.** Bar: `npx nx run @csprng/web:test -- --testPathPatterns='lib/provider-journey' --silent` → exit 0 **with `TestClientSubmitEvidenceSendsEvidenceMapOnly` present and green**; `grep -cE 'licenseNumber|certificationBody|expiryDate' apps/web/src/lib/provider-journey/api.ts` → exit 1, output 0.
- [ ] **AC5 — exactly five markers remain, none on `submitEvidence`.** Bar: `grep -c 'NOT_YET_SERVED' apps/web/src/lib/provider-journey/api.ts` → exit 0, output = 5; the AC4 run includes `TestEvidenceMarkerRemovedOthersKept` green.
- [ ] **AC6 — the client still carries exactly 16 contracts.** Bar: the parent's call-site extraction over `api.ts` prints `16`; the AC4 run includes `TestClientStillHasSixteenContracts` green.
- [ ] **AC7 — static analysis and the doc-integrity gate are green.** Bar: `npx nx run @csprng/web:typecheck` (or the project's `tsc --noEmit` target) → exit 0; `node scripts/gate-doc-integrity.mjs` → exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

_(implementer pastes command outputs at close; the cut-time RED state — `submitEvidence` still sending the license/certification/expiry triple, the evidence `NOT_YET_SERVED` marker present (count ≥6), and the proxy 401-ing cookieless callers on every path — is recorded in the parent's measured evidence and re-verified at dispatch)_

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

_(QA + doc-integrity verdicts and the close evidence are recorded here at close)_

## Files touched (TKT-293f)

| File | Change the implementation will make |
| ---- | ----------------------------------- |
| `apps/web/src/app/api/provider-journey/[...path]/route.ts` | Add the `POST providers/join/evidence` no-cookie/no-bearer exception; all other paths byte-identical to 293c |
| `apps/web/src/lib/provider-journey/api.ts` | Rewrite `submitEvidence(evidence: Record<string,string>)` to `{evidence}` via the same-origin proxy; remove the evidence `NOT_YET_SERVED` marker only |
| `apps/web/src/app/provider/join/page.tsx` | Rewire the submit call to the rewritten `submitEvidence(evidenceMap)` (no rendering change) |
| `apps/web/src/app/api/provider-journey/*.spec.ts` / `apps/web/src/lib/provider-journey/*.spec.ts` | Add the six §4 tests: `TestProxyEvidencePostNeedsNoCookie`, `TestProxyEvidencePostForwardsBodyAndRequestId`, `TestProxyAuthedPathsStill401WithoutCookie`, `TestClientSubmitEvidenceSendsEvidenceMapOnly`, `TestEvidenceMarkerRemovedOthersKept`, `TestClientStillHasSixteenContracts` |

## Risks / open questions

- **BLOCKED on [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) landing** (the route must serve before the marker comes off), and transitively on [TKT-293d](TKT-293d-core-submit-evidence-rpc.md), [TKT-103e](TKT-103e-verification-columns.md), [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [TKT-103f](TKT-103f-requirement-driven-intake-form.md), and [ADR-038](../adr/ADR-038-vertical-policy-subject.md) `reviewed` (round 14, grade B) — NOT `accepted` (gated on the user's acceptance; P31). Removing the marker early would re-create the silent failure the markers exist to prevent.
- **The form's requirement-driven rendering is 103f's, not this ticket's.** Until 103f lands, the page collects whatever map it has; this ticket does not hardcode field names to fill the gap.
- **The response-shape discrepancy is the 103d owner's to reconcile** ([TKT-293d](TKT-293d-core-submit-evidence-rpc.md) §Risks): `{membershipId}` (parent) vs `{vertical, requirements, missing, attached}` (103f's quote of 103d §2). This ticket parses `{membershipId}` per the parent contract table.
- **The proxy must not become a token endpoint** — it forwards the cookie-derived bearer on authed paths and never returns the token to JS; on the evidence path it forwards no bearer at all.
