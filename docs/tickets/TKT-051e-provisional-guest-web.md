<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051e — Provisional guest web activation (enter-now-join-later on the client surface)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend
- **Status:** in-progress
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) implementer; (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-10-23
- **Linked sessions:** `docs/sessions/2026-10-23.md`
- **Parent:** [TKT-051 Client journey implementation](TKT-051-client-journey-impl.md) (`draft`, blocked by TKT-050 — this is `TKT-051e`, a lettered slice of that parent).
- **Depends on:** [TKT-051c](TKT-051c-provisional-entry.md) (done — backend provisional substrate: OTP issue/verify, TTL'd ephemeral store, Join upgrade). Consumes the core provisional package via gRPC; gateway REST exposure for OTP issue/verify must be added (new gateway controller or auth-proxy extension) — this is a prerequisite, not a given. No direct core calls (ADR-005).
- **References:** [TKT-051](TKT-051-client-journey-impl.md) (parent goal); [TKT-051b](TKT-051b-c-pages.md) (C-pages, done — booking page carries the `ProvisionalGuestHook` stub); [TKT-051c](TKT-051c-provisional-entry.md) (backend substrate, OTP substrate owner); [TKT-045](TKT-045-auth-login-pages.md) (auth flows the Join upgrade reuses). Note: OTP substrate is TKT-051c (core provisional package), NOT TKT-051a (slots/booking gateway) — no gateway REST OTP routes exist today.

## Goal

Activate the provisional-guest entry on the client: a web page that mints a provisional session (email-OTP-gated, read-only discovery) and flips the `ProvisionalGuestHook` `decided` flag to `true` on the booking surface, so "enter now, join later" is exercisable end-to-end. Today the hook is hardcoded off and no page initiates the flow.

## Background / context

TKT-051c delivered the backend substrate (`apps/core/internal/provisional/` — OTP issue/verify, TTL'd ephemeral store, Join upgrade, abuse controls) and TKT-051b shipped the booking page with a `ProvisionalGuestHook` component gated behind a `decided` boolean that is hardcoded `false` with no setter. The hook renders nothing, so the provisional flow is unreachable from the browser. The core substrate is exposed via gRPC (TKT-051c, done); gateway REST exposure for OTP issue/verify must be added — this is a prerequisite, not a given. The web leg was never cut. This ticket is that leg.

## Scope

- In scope:
  - A web entry page/route (e.g. `/provisional` or a modal on discovery) that collects an email, calls the gateway OTP-issue endpoint, collects the OTP, calls verify, and on success stores the provisional session token (ephemeral, no persistent row).
  - Flip `guestHookDecided` to `true` on the booking page when a provisional session is active, rendering the `ProvisionalGuestHook` with its Join CTA.
  - Join CTA upgrade to full enrollment preserving search context (reuses TKT-045 auth flows — no parallel auth).
  - Abuse-control copy: generic enumeration posture (no "account exists" leaks), short code TTL display, max-attempt void messaging.
  - Zero-residue proof: abandoning the provisional flow leaves no client-side persisted state (sessionStorage/localStorage cleared on expiry).
- Out of scope / non-goals:
  - Backend OTP/substrate (owned by TKT-051c, done).
  - Booking page core (owned by TKT-051b, done).
  - Full enrollment ceremony internals (owned by TKT-045, consumed not rebuilt).
  - Analytics/CRM capture of provisional sessions (excluded by design).

## Plan

1. frontend-dev: add provisional entry route + email/OTP collection UI wired to gateway OTP endpoints.
2. frontend-dev: wire provisional session token into booking page state, flip `guestHookDecided` when active.
3. frontend-dev: implement Join CTA upgrade to TKT-045 enrollment preserving search context.
4. frontend-dev: add client-side expiry cleanup (sessionStorage/localStorage) on TTL expiry.
5. frontend-testing: spec for OTP flow, hook render when decided, zero-residue cleanup.
6. frontend-qa: tsc + jest + prettier + a11y keyboard/aria check.
7. frontend-lead: close with commit SHAs + QA evidence.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-10-23 | Cut as TKT-051e (web leg of provisional entry) | The provisional guest flow has no web activation point — the `ProvisionalGuestHook` is hardcoded off and no page initiates the flow. The backend substrate (TKT-051c) is done; the client leg was never cut. Naming it 051e keeps it as a lettered slice of the 051 parent, parallel to 051c (backend). | Fold into 155d (rejected: 155 is the scheduling-engine client surface, not the client journey; 051 owns the journey) |
| 2026-10-23 | Corrected consumed contract attribution (051a → 051c/gateway gap) | OTP substrate is TKT-051c (core provisional package), not TKT-051a (slots/booking gateway); no gateway REST OTP routes exist in tree (grep 0 matches). Gateway REST exposure for OTP issue/verify must be added as a prerequisite. | Keep 051a attribution (rejected: false; no gateway REST OTP routes exist) |
| 2026-10-23 | Reopen TKT-051e done → in-progress; supersedes the 2026-10-23 close row directly above | The close landed red: commit a762b913 (2026-10-23T11:46:19+08:00, "docs(ticket): close TKT-051e — in-progress->done, QA green") flipped Status to done, but `git show a762b913:docs/tickets/TKT-051e-provisional-guest-web.md with grep '^- \[ '` returns SEVEN `- [ ]` lines — the close landed with 7/7 ACs unticked, and its body's QA claim ("Gates: tsc clean, jest 559 passed, prettier clean") is unsupported because five of the seven AC pass bars name files that have never existed (`git log --all -- '*provisional*test*'` is empty; no such file is in the tree). Live regression: `node scripts/gate-done-ac-ticked.mjs` (fail-closed, wired into .husky/pre-commit) reads `TOTALS REGRESSION=15 HISTORICAL-DISCLOSED=59`, `VERDICT: FAIL`, exit 1 — six of the 15 are this ticket (lines 81, 83, 85, 87, 89, 91; the other nine are TKT-155b, another lane's defect, not touched here), so this ticket blocks every commit in the tree. False premise in this ticket's own header: "Consumes the core provisional package via gRPC" and "The core substrate is exposed via gRPC (TKT-051c, done)" are both wrong — `find . -name '*.proto' -not -path '*/node_modules/*'` returns 11 protos, none mentioning provisional, and apps/core/internal/server/server.go:1098-1233 registers the gRPC services (health, auth, opaque-record, tenant-journey, semantic-retrieval), none provisional; apps/core/internal/provisional/ is a plain Go package (otp.go, store.go, service.go, doc.go) with no transport, and TKT-051c's own five ACs are package-existence + suite only, so gRPC exposure was never in its ACs. Disposition: reopen done → in-progress and fix under the SAME ticket — the defect is this ticket's own ACs, so no new ticket — then re-run the gate chain (gate-done-ac-ticked, gate-doc-integrity) before any close. | Leave it done (rejected: 0/7 ACs met and the gate is red tree-wide) · cut a new ticket (rejected: the defect belongs to this ticket's own ACs; a new ticket hides it and leaves the index mirror and the commit blocker unresolved) · tick the boxes to make the gate pass (rejected: the boxes are either unfinished work or an unrecorded waiver, and no waiver exists — ticking would fabricate AC completion) · revert a762b913 (rejected: destroys the close record, and the ticket is the correct home for the fix) |
| 2026-10-23 | Repair the AC pass bars' filenames (test → spec) and AC7's regex positional | Five of the seven AC bars named files that never existed: `git log --all -- apps/web/src/app/provisional/page.test.tsx`, `git log --all -- apps/web/src/lib/provisional/api.test.ts` and `git log --all -- apps/web/src/app/booking/page.test.tsx` each return zero commits, and no `.spec.tsx` exists for them either — so those bars could never have passed. AC7's bar `npx jest src/app/...` is a REGEX positional, not a filename, so it passes on pre-existing suites without asserting this ticket's behaviour (a vacuous green). The repair changes only the filename/extension to the repo's colocated convention (`*.spec.tsx` / `*.spec.ts`): AC1/AC5/AC6 → `npx jest src/app/provisional/page.spec.tsx`, AC2 → `npx jest src/lib/provisional/api.spec.ts`, AC3/AC4 → `npx jest src/app/booking/provisional-hook.spec.tsx`, AC7 → the three explicit filenames. Each AC's substance is unchanged byte-for-byte and no checkbox was touched. | Keep `.test.tsx` (rejected: bars name files that do not exist, so they cannot pass) · widen AC7's jest target (rejected: a broader regex is a vacuous green that passes on suites unrelated to this ticket) · tick AC1 and leave the rest (rejected: AC1's bar names a non-existent file, so its tick is unsupported too) |
| 2026-11-04 | Create the three spec files the AC pass bars name (page.spec.tsx, api.spec.ts, provisional-hook.spec.tsx) | The reopen fix repaired the bars' filenames but the files it claimed to add never landed — AC1's tick was unsupported. The specs follow the repo's colocated `*.spec` convention and assert the AC substances against the real landed behaviour (read from page.tsx/api.ts/booking/page.tsx): AC2's OTP issue/verify + ephemeral sessionStorage write under `csprng_provisional_session`, AC3's hook render when decided=true, AC4's Join CTA href to the TKT-045 enrollment URL preserving search context, AC5's zero-residue nulling after expiry, AC6's generic copy with no 'account exists' leak, AC1's route render. Verified: the three jest bars verbatim (18 tests pass) + `npx tsc --noEmit -p tsconfig.json` exit 0. | Spec against an invented contract (rejected: specs must describe the landed implementation) · leave AC1 ticked (rejected: testing/QA/lead own ticking — checkboxes untouched by this lane) |
| 2026-11-04 | Minimal in-scope impl fixes to make the specs honest: (a) export `ProvisionalGuestHook` from booking/page.tsx; (b) correct the stale gRPC-only header comment in lib/provisional/api.ts | (a) The hook was a module-private `function` in booking/page.tsx, so the AC3/AC4 spec could only reach it through a full-page render; exporting it is a one-word change with zero behaviour change and lets the spec assert the decided gate and CTA href directly. (b) The header claimed gateway OTP REST routes do not exist and core is gRPC-only — false: TKT-051c's provisional is a plain Go package with no transport (no proto mentions provisional), and the landed gateway REST controller (f85b3802, ProvisionalController under `v1/provisional`) is the real exposure the client targets, satisfying ADR-005 (web never calls core directly). | Full-page integration spec for AC3/AC4 only (rejected: heavier, more brittle, and still needs the export for direct assertions) · leave the false comment (rejected: it misdirects the next reader about the consumed contract) |
| 2026-11-04 | Supersede the stale consumed-contract text in §Implementation details and §Risks: the real contract is gateway REST (f85b3802 ProvisionalController under v1/provisional) in front of the TKT-051c core provisional package; no gRPC/proto for provisional exists in the tree (grep of proto/ and apps/gateway/src/proto/ returns zero provisional hits) and none is claimed | §Implementation details still reads "OTP substrate ... exposed via gRPC; gateway REST exposure ... must be added (new gateway controller ...) — this is a prerequisite, not a given" and §Risks still reads "no gateway OTP routes exist in the tree today" — both false since f85b3802 landed the gateway REST controller. This row records the true contract; per append-only rule the stale lines are superseded, not rewritten. Verified 2026-11-04 by grep over proto/ and the gateway proto tree (no provisional surface) | Rewrite the §Implementation details/§Risks lines in place (rejected: decision history is append-only; supersession by new row is the governed correction path) |
| 2026-11-04 | Gateway stub disposition: BLOCKED — the stub at apps/gateway/src/provisional/provisional.controller.ts (hardcoded stub-challenge-id / stub-session-token, body unused) is left as-is; real wiring requires a new core transport surface that is out of 051e (frontend) scope | apps/core/internal/provisional/ is a plain Go package (service.go exports Request/Verify/Resend/LookupSession/GuardWrite/ConsumeSession) with no transport; the tree has no provisional proto, no Go gRPC registration (apps/core/internal/server/ has zero provisional hits), and no TS client stub. ADR-005 bars web/gateway code from calling core directly, so the only sanctioned path is gateway REST → gRPC → core. Minimum missing surface: (1) new proto (e.g. proto/csprng/provisional/v1/provisional.proto) with Issue/Verify RPCs; (2) buf-generate Go + TS clients; (3) Go gRPC service in apps/core adapting provisional.Service, registered in the core gRPC server; (4) gateway NestJS gRPC client + service replacing the stub controller body (with request validation). Items (1)–(3) are backend/proto work — owning lane: backend (new ticket); (4) follows once the proto lands. QA finding D=F is therefore NOT cleared by this slice | Invent wiring inside 051e (rejected: would fabricate a transport or violate ADR-005 by calling core directly) · hand-roll an HTTP shim to core (rejected: no HTTP server for provisional exists; same fabrication) |
| 2026-11-04 | Fix the eslint web errors: page.tsx handlers now type their event as SubmitEvent imported from react (the non-deprecated replacement the @typescript-eslint/no-deprecated message names) and both catch clauses use the bare catch form; plus a scoped eslint.config.mjs override for src/lib/provisional/api.spec.ts (projectService false + no-deprecated off for that file) so eslint exits 0 on all six touched web paths | The QA verdict counted 3 errors: React.FormEvent deprecated at page.tsx:34,49 and the api.spec.ts project-service parsing error (the third; the unused err catches were warnings). Verified: `npx eslint` on the six touched web paths exits 0 (0 errors; 11 non-null-assertion warnings remain, pre-existing in the spec files), gateway eslint exits 0 (2 unused-body warnings, stub). The api.spec.ts parsing error is repo-wide config debt — apps/web/tsconfig.json excludes src/**/*.spec.ts so projectService has no project for them (reproduced on untouched src/lib/crk/ceremony.spec.ts), and removing the exclude breaks tsc on pre-existing errors in other lanes' specs; covering all specs is a separate repo-level ticket (follow-up, not 051e scope). The scoped override means no-deprecated cannot run on that one spec file — production paths keep the full type-aware rule | Remove the tsconfig spec exclude (rejected: makes `tsc --noEmit` red on other lanes' pre-existing spec errors) · repo-wide eslint override for all spec.ts (rejected: surfaces parseable files estate-wide and imports other lanes' lint debt into 051e) |

## Implementation details

- Consumed contract: OTP substrate is TKT-051c (core provisional package) exposed via gRPC; gateway REST exposure for OTP issue/verify must be added (new gateway controller under `apps/gateway/src/provisional/` or auth-proxy extension) — this is a prerequisite, not a given. No direct core calls (ADR-005). Gateway base URL via `gatewayBase()` from `@/lib/auth/api`.
- `ProvisionalGuestHook` component at `apps/web/src/app/booking/page.tsx` — `decided: boolean` prop; renders only when true. The web leg must set this flag from provisional-session state.
- Storage key name: `csprng_provisional_session` in `sessionStorage` (ephemeral, cleared on expiry). No persistent row, no localStorage.
- TTL: 24h session token, 600s OTP code (must match core substrate TKT-051c).
- Cleanup assertion: `sessionStorage.removeItem('csprng_provisional_session')` on expiry; zero-residue proof.
- Join CTA destination: TKT-045 enrollment URL with search context params (e.g. `/signup?redirect=...&q=...`).
- Event names: `provisional:otp:issued`, `provisional:otp:verified`, `provisional:session:expired`, `provisional:join:clicked` (client-side analytics hooks, optional).
- Message shapes: issue request `{email}` → `{challenge_id, expires_in}`; verify request `{challenge_id, code}` → `{session_token, expires_at}`.
- Struct layouts: `ProvisionalSession { token: string; expiresAt: number }` stored under storage key.
- Seam boundaries: web never calls core directly (ADR-005); all OTP traffic through gateway REST once exposed.
- No second auth system — reuses existing auth surface.

## Files touched (TKT-051e)

Landed:
- `apps/web/src/app/provisional/page.tsx` (new, e3cbe78a)
- `apps/web/src/lib/provisional/api.ts` (new, e3cbe78a)
- `apps/web/src/app/booking/page.tsx` (modified, e3cbe78a)
- `apps/gateway/src/provisional/provisional.controller.ts` (new, f85b3802)
- `apps/gateway/src/provisional/provisional.module.ts` (new, f85b3802)
- `apps/gateway/src/app/app.module.ts` (modified — ProvisionalModule registered, f85b3802)

Added by the reopen fix:
- `apps/web/src/lib/provisional/api.spec.ts`
- `apps/web/src/app/provisional/page.spec.tsx`
- `apps/web/src/app/booking/provisional-hook.spec.tsx`

## Acceptance criteria

- [x] Web route exists for provisional entry (email + OTP collection) wired to gateway OTP endpoints.
  - Pass bar: `npx tsc --noEmit -p tsconfig.json` → exit 0; route renders at `/provisional`; spec `npx jest src/app/provisional/page.spec.tsx` → all pass.
- [ ] On successful OTP verify, provisional session token stored ephemerally.
  - Pass bar: `npx jest src/lib/provisional/api.spec.ts` → all pass; asserts `sessionStorage.getItem('csprng_provisional_session')` non-null after verify.
- [ ] Booking page renders `ProvisionalGuestHook` when provisional session is active (`decided = true`).
  - Pass bar: `npx jest src/app/booking/provisional-hook.spec.tsx` → all pass; hook visible when session active.
- [ ] Join CTA upgrades to TKT-045 enrollment preserving search context.
  - Pass bar: `npx jest src/app/booking/provisional-hook.spec.tsx` → Join CTA href contains enrollment URL + search params.
- [ ] Abandoning the flow leaves no client-side persisted state (sessionStorage/localStorage cleared).
  - Pass bar: `npx jest src/app/provisional/page.spec.tsx` → asserts `sessionStorage.getItem('csprng_provisional_session')` null after expiry cleanup.
- [ ] Generic copy — no account-enumeration leaks.
  - Pass bar: `npx jest src/app/provisional/page.spec.tsx` → no "account exists" string in rendered output.
- [ ] Spec covers OTP flow, hook render, and zero-residue cleanup.
  - Pass bar: `npx jest src/app/provisional/page.spec.tsx src/lib/provisional/api.spec.ts src/app/booking/provisional-hook.spec.tsx` → all pass; coverage ≥ threshold.

## AC waivers

none

## Audit

pending landing SHAs

| Date | Owner | Gate commands | Result |
| --- | --- | --- | --- |
| 2026-11-04 | frontend-testing | `npx jest src/app/provisional/page.spec.tsx` (from apps/web); `npx jest src/lib/provisional/api.spec.ts`; `npx jest src/app/booking/provisional-hook.spec.tsx`; combined AC7 bar (all three files); `npx tsc --noEmit -p tsconfig.json` | AC1/AC5/AC6 spec: exit 0, 6 passed. AC2 spec: exit 0, 7 passed. AC3/AC4 spec: exit 0, 5 passed. AC7 combined: exit 0, 18 passed (3 suites). tsc: exit 0. Coverage: repo jest config (`apps/web/jest.config.cts` + root `jest.preset.js` = @nx/jest preset) sets `coverageDirectory` only — no `coverageThreshold`, no enforced `collectCoverageFrom`, so the AC7 'coverage ≥ threshold' bar has no numeric threshold to gate against. Scoped `--coverage` run (3 files, collectCoverageFrom the 3 touched sources): `src/app/provisional/page.tsx` 45/45 lines (100%), 9/9 functions; `src/lib/provisional/api.ts` 41/45 lines (91.1%), 6/6 functions; `src/app/booking/page.tsx` 15/199 lines (7.5%) — whole booking page, hook spec exercises only `ProvisionalGuestHook`, so the low figure is the untouched booking surface, not a 051e gap. No test-harness fix needed; no production code touched. |
| 2026-11-04 | frontend-qa | `npx tsc --noEmit -p tsconfig.json` (from apps/web); `npx eslint src/app/provisional/page.tsx src/app/provisional/page.spec.tsx src/lib/provisional/api.ts src/lib/provisional/api.spec.ts src/app/booking/page.tsx src/app/booking/provisional-hook.spec.tsx`; `npx eslint src/provisional/` (from apps/gateway); `npx prettier --check` on the touched files | Static exit codes (this lane, 2026-11-04): tsc exit 0; eslint web exit 1 (3 errors: `page.tsx:34,49` `@typescript-eslint/no-deprecated` `React.FormEvent` is deprecated + `api.spec.ts` project-service parsing error — see findings G/A below); eslint gateway exit 0 (0 errors, 2 unused-`body` warnings); prettier web exit 0, gateway exit 0. Implementation-detail quality verdict: REQUESTED-CHANGES, grade C (house code-review scale A+..F, A floor; ticket-clarity scale B- floor). Per-criterion: **A Quality = C** — `page.tsx` uses deprecated `React.FormEvent` (lint error) + unused `err` catches (warnings at 42,72); `api.ts`/`page.spec`/`provisional-hook.spec` follow repo patterns, prettier-clean. **B Pragmatic = A** — minimal slice (hook one-word export, 3 colocated specs, gateway controller+module); no drive-by refactors. **C Secure = B** — web side fail-closed and generic (no enumeration leak, sessionStorage-only, expiry cleanup at `page.tsx:62-70` + `api.ts:53-55`); gateway stub (below) is a backend-side concern, not a web leak. **D Production-grade = F** — `apps/gateway/src/provisional/provisional.controller.ts` returns hardcoded stubs (`challenge_id: 'stub-challenge-id'`, `session_token: 'stub-session-token'`, `expires_at: Date.now()+24h` not from substrate) — not deployable and validation-free (`body` unused, warnings at 11,22); the web leg therefore cannot run in prod mode. **E Testability = B** — specs assert real behaviour from the landed code (api.spec drives real `issueOtp`/`verifyOtp`/session fns with mocked `fetch`, asserting URL/method/body/return; page.spec asserts sessionStorage write effect, expiry nulling, generic copy; provisional-hook.spec asserts href string + round-trip): not vacuous greens. One gap: hook spec tests the `decided` prop directly; the page-level wiring (`booking/page.tsx:159` `useState(() => readProvisionalSession() !== null)`) has no direct assertion, so AC3's "visible when session active" is half-proven. Mocked `writeProvisionalSession` in page.spec is a disclosed faithful stub (same key/shape), acceptable but lighter than api.spec. **F Goal & Scope = C** — web route/hook/api match every implementation detail (key `csprng_provisional_session`, shapes `{email}`/`{challenge_id,code}`, TTL 600s/24h, Join CTA `/auth/register?context=provisional&return=…`); but the gateway controller is a stub, so AC1/AC2 are nominally wired yet behaviourally fake, and the ticket's own `## Implementation details` + `## Risks` still claim OTP is "exposed via gRPC" / "no gateway OTP routes exist in the tree today" — false of the current tree (the 2026-11-04 code fix corrected `api.ts`'s header (1351a13f) but the ticket text was never corrected), so scope boundaries are not true of the tree. **G Hygiene & currency = F** — deprecated `React.FormEvent` in new production code with no recorded reason/removal trigger (`page.tsx:34,49`); 5 `@typescript-eslint/no-non-null-assertion` warnings in specs (`provisional-hook.spec.tsx:58,61,72,75`, `page.spec.tsx:90`); `api.spec.ts` parsing error is repo-wide config debt (tsconfig excludes `src/**/*.spec.ts`, reproduced on untouched `src/lib/crk/ceremony.spec.ts`), recorded as a follow-up, not a ticket defect. AC7 coverage-threshold wording: repo config (`apps/web/jest.config.cts` = `coverageDirectory` only; root `jest.preset.js` = @nx/jest preset; `grep coverageThreshold apps/web` = 0 matches) enforces NO numeric threshold — pin that fact here; proposal for lead: reword AC7 to 'coverage ≥ threshold' → either drop the clause, or pin an explicit scoped bar (exact command + file-level numbers, e.g. `--coverage --collectCoverageFrom` on the 3 touched sources with `page.tsx`/`api.ts` line floors) if the lead wants a number. Do not invent a threshold. AC checkboxes/Status untouched by this lane (lead owns ticking/close). |

## Verification

```
npx tsc --noEmit -p tsconfig.json → exit 0
npx jest src/app/... → all pass
npx prettier --check → clean
```

## Risks / open questions

- Gateway OTP endpoints may not be fully wired yet (TKT-051c delivered the backend substrate; gateway REST exposure for OTP issue/verify must be added — no gateway OTP routes exist in the tree today).
- Provisional session TTL must match core substrate (600s code, 24h session per TKT-051c).
- Abuse controls (rate limits) are backend-owned; client only displays generic copy.
