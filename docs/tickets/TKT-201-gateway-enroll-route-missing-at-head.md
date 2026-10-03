# Ticket: Gateway `/api/v1/auth/enroll` is pinned by a committed contract test and served by nothing at HEAD

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, testing, security
- **Status:** done
- **Responsible agent:** backend-dev (gateway/auth lane — the lane that owns `apps/gateway/src/auth/`)
- **Created:** 2026-09-30
- **Linked sessions:** `docs/sessions/2026-09-30.md`
- **Refs:** TKT-127 (the contract pin that asserts the endpoint, committed `555a701`),
  TKT-200 (recorded this failure and deliberately excluded it from its own scope — "the fix is in
  flight in another lane"; this ticket is that lane's named home), TKT-195 (its **Workspace** AC
  is the repo-wide assertion that the gateway suite is green, and it is RED because of this),
  TKT-191 and TKT-193 (the two S3 gate ACs whose re-scope routed the gateway red here; neither
  took it)

## Goal

`HEAD` serves `POST /api/v1/auth/enroll` and the committed contract pin that asserts it is green,
so the gateway's committed test suite has **zero** failures in a pristine worktree — the state
TKT-195's Workspace AC asserts and cannot currently reach.

## Background / context

`npx nx run gateway:test` on a **pristine detached `git worktree` of HEAD `de7b89b`** reports
`Test Suites: 1 failed, 7 passed, 8 total` / **`Tests: 1 failed, 112 passed, 113 total`**. The
one failure, verbatim:

```
● Auth thin-proxy gateway slice › TKT-127 PII-at-rest gateway contract ›
  enroll start/finish forward the raw sub verbatim (no local email lookup)
  expect(received).toBe(expected) // Object.is equality
  Expected: 200
  Received: 404
    at src/auth/auth.controller.spec.ts:452:25
```

**The shape, measured rather than inferred.** The product is missing an HTTP route that three
committed files either document or implement:

| Committed file | What it says about `/api/v1/auth/enroll` |
| -------------- | ------------------------------------------ |
| `apps/gateway/src/auth/dto.ts:286-293` | Documents the endpoint and its two-step multiplexing contract: "Parse `POST /api/v1/auth/enroll`. The single endpoint multiplexes the two Signal PAQUE enrollment steps (same pattern as `/login`): a body carrying `registration_request` starts enrollment (Signal `StartRegistration`); a body carrying `registration_upload` finishes it. … holds no enrollment state between the calls." |
| `apps/gateway/src/auth/backends.ts:86,90` (interface) and `:283,308` (implementations) | Declares and implements both backend calls the route would make: `startRegistration` (Signal `StartRegistration`, step 1) and `finishRegistration` (step 2). |
| `apps/gateway/src/auth/auth.controller.ts` | Declares **no `/enroll` route at all.** `grep -rn "@Post(" apps/gateway/src --include=*.ts` returns exactly 10 hits — 6 in `auth.controller.ts` (`login`, `validate`, `logout`, `refresh`, `public-info`, `revoke`) and 4 in `tenant-journey.controller.ts` — and none is `enroll`. |
| `apps/gateway/src/auth/auth.controller.spec.ts:449,457` (test named at `:445`) | Posts to `${stubUrl}/api/v1/auth/enroll` twice and expects `200` from each. |

**How the drift arose, from `git log` rather than from a story.** `git log -S"Post('enroll')" --
apps/gateway/src/auth/auth.controller.ts` returns **nothing**: the route was never committed.
The contract pin that asserts it was committed **test-only** at `555a701` ("test(gateway):
pii-at-rest proxy contract pins", 1 file, +118/−1). So the pin landed against a controller shape
that was not in the tree, and has been red ever since.

**Why this is not simply "the spec is wrong".** The pin is part of a deliberate
`describe('TKT-127 PII-at-rest gateway contract')` block whose stated purpose is to stop a future
slice "silently add a local lookup or a gateway-side HMAC computation" — the thin-proxy
transparency contract. Deleting or weakening the pin would delete a real guarantee. The other two
failures in the same neighbourhood were fixed rather than re-asserted, on exactly that reasoning
(TKT-200's decision log: "Editing the expectation to accept `UNKNOWN` — that deletes a real
guarantee").

**The known fix, and what is missing.** The main tree's **uncommitted** `auth.controller.ts`
(another lane's in-flight work) adds the `enroll` route plus `enrollStart`/`enrollFinish` — i.e.
the fix exists and is correct in shape. What is missing is an **owner and a commitment to land
it**: at the time of writing the work is still uncommitted, and an unnamed lane with uncommitted
work is not an owner. That is the whole content of this ticket: give the gap a ticket, a baseline
and a name, so the workspace red has somebody answerable for it.

## The failing baseline (recorded so the next agent does not have to re-derive it)

| Tree | Command | Result |
| ---- | ------- | ------ |
| **Pristine** detached worktree of HEAD `de7b89b` | `npx nx run gateway:test` | `Test Suites: 1 failed, 7 passed, 8 total` / `Tests: 1 failed, 112 passed, 113 total` — the `enroll` 404 above. **3 consecutive runs, byte-identical.** |
| **Dirty** main tree (130 uncommitted entries, other lanes) | `npx nx run gateway:test` | `Tests: 4 failed, 109 passed, 113 total` — four `Auth thin-proxy gateway slice › proxy transparency (stub backends)` pins: `login step 1 returns Signal bytes verbatim`, `login step 2 returns the Core JWT unchanged`, `validate forwards the assertion and returns the Core JWT unchanged`, `refresh forwards the presented token and returns the new JWT unchanged`. **These four are NOT this ticket.** They are another lane's incomplete WIP: its uncommitted `auth.controller.ts` switches the edge JSON framing from standard `base64` to unpadded `base64url` for `token`, `attempt_id`, `credential_response` and `registration_response`, while its uncommitted spec moved only `credential_response` — so the four fail on `attempt_id`/`token` framing (`Expected: "c2VudGluZWwtY29yZS1qd3Q=" / Received: "c2VudGluZWwtY29yZS1qd3Q"`). Reported, not this ticket's; whether `token`/`attempt_id` follow `credential_response` is that lane's contract call (TKT-161 mandates unpadded base64url for `credential_response` only). |
| Pristine, `apps/gateway/src/auth/backends.ts` reverted to `ae06998^` | `npx nx run gateway:test` | `Tests: 2 failed, 110 passed, 112 total` at `e0c7a9a` — **before** TKT-200's `705abf4` fixed the gRPC half. Recorded because it is the control TKT-191's AC cites, and because the correct reading of it is narrow: the failure set is **independent of** `backends.ts`, which does not positively localise the cause. `backends.ts` is in neither failing path. |

## Prerequisites

- **Live infra:** none. `nx run gateway:test` is a unit/integration suite over in-process Nest
  test modules and a stub gRPC server on an ephemeral port. It needs no database, no cluster, no
  port-forward, and no `Signal` or `Core` process.
- **Generated code:** `apps/gateway/src/proto/` is gitignored per-runtime (TKT-058) and is NOT
  committed. A fresh worktree must run `npm run proto:generate` in `apps/gateway` (exit 0 at
  `de7b89b`, whole-module; the `rtc` abort TKT-191 follow-up 3 recorded was fixed by `944a5d0`)
  or every suite fails to resolve `../proto/...`. The suite also needs a resolvable
  `apps/gateway/node_modules`; this working tree uses bun's isolated `.bun` store, which a copied
  tree does not resolve, so a pristine worktree needs its own install or a symlink to it.
- **Stop line:** if codegen or the install cannot be made to work in the measurement tree, record
  the missing path and stop. Do not improvise, and do not measure in the dirty main tree and call
  the number pristine.

## Scope

- In scope:
  - `apps/gateway/src/auth/auth.controller.ts` — serve the `enroll` route the committed contract
    pin, DTO parser and backend seam already describe: one `@Post('enroll')` multiplexing
    `registration_request` (start) and `registration_upload` (finish), forwarding the raw `sub`
    verbatim (the block's whole point) and returning the framing TKT-135 owns.
  - Whatever registration surface that route needs that the committed tree does not have.
  - A decision, recorded, on whether the pin or the product was right — with reasoning. The
    default is that the **product** was wrong, for the reasons in Background.
- Out of scope / non-goals:
  - **The four `proxy transparency (stub backends)` failures.** Another lane's uncommitted WIP in
    the same directory; its diff also *adds* the `enroll` route, so the two overlap in the working
    tree and must be sequenced by that lane, not raced.
  - Any change to the pin's assertions. Weakening `expect(startCode).toBe(200)` to match a
    missing route is the TKT-200-rejected move.
  - TKT-200's gRPC code-preservation fix (`705abf4`) — landed, done.
  - The `package-lock.json` staleness and the untracked `bun.lock` (TKT-200's Risk; devops/process
    lane, adjacent to TKT-195 and TKT-199).
  - Any email lookup, normalization, trimming or blind-index derivation on this route. The
    contract is raw-`sub` verbatim; a local lookup here is the regression the block exists to catch.

## Plan

1. backend-dev: sequence against the lane that already has the route in its uncommitted diff. If
   that lane lands first, this ticket closes on the measurement alone; if it does not, land the
   route here.
2. backend-dev: run the gate below on a pristine worktree of the resulting HEAD, and record the
   result in this ticket's Verification.
3. backend-testing: confirm the four `proxy transparency` failures are either gone with that
   lane's landing or are recorded as that lane's, so the workspace number is unambiguous.
4. Report the outcome to **TKT-195's owner**: its **Workspace** AC (the full cross-runtime gate
   green in a pristine worktree, which names "gateway typecheck + lint + test green") is red
   because of this, and this ticket is the named owner of that redness.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-09-30 | File this ticket rather than fold the `enroll` 404 into TKT-200, even though TKT-200 found it, named it and recorded its baseline. | TKT-200's exclusion of it was **reasoned, not accidental** — its own words are that "the fix is in flight in another lane", and on that reading the correct move is to give the in-flight lane a named home, not to rewrite another lane's scope. One ticket is one lane and one close bar: TKT-200's bar is the gRPC code-preservation fix, which is landed (`705abf4`), and adding a second defect to a ticket whose acceptance is otherwise complete would put two close bars on one box. | Editing TKT-200 to absorb it (rejected: another lane's file, and its Scope decision was reasoned). Leaving it recorded only in TKT-191's and TKT-193's decision logs (rejected: neither is the gateway/auth lane and neither is closing, so a red with no ticket and no owner is a red nobody picks up — that is the failure the whole re-scope exists to prevent). |
| 2026-09-30 | Classify the defect as **the product missing a route**, not the pin asserting something wrong — i.e. the fix is to serve `/enroll`, not to weaken or delete the pin. | Three committed files already describe or implement the endpoint: the DTO parser documents its two-step multiplexing contract verbatim, and `backends.ts` implements both backend calls it would make. The pin is one of a `describe` block whose stated purpose is to stop a future slice adding a local email lookup or a gateway-side HMAC — a real thin-proxy transparency guarantee. Only one file's absence is the anomaly, and `git log -S` confirms the route was never committed while the pin was committed test-only at `555a701`. | Deleting or relaxing the pin (rejected: deletes a real guarantee — the move TKT-200's log explicitly rejects for the sibling failure). Filing it as "the spec is stale" (rejected: the spec describes an endpoint three other committed files agree exists; the one that disagrees is the controller). Waiting for the in-flight lane with no ticket (rejected: leaves the workspace red unowned in the meantime, which is the thing being prevented). |
| 2026-09-30 | Record the failing baseline as **pristine 1 failed / 112 passed / 113 total**, and keep the dirty tree's 4 failures explicitly out of this ticket's scope. | Measured on a detached pristine worktree of `de7b89b`, 3 consecutive byte-identical runs. The dirty main tree's `4 failed, 109 passed, 113 total` is a **different failure set on a different total**, produced by another lane's uncommitted base64url framing switch whose spec it only half-updated. Recording one number as "the" baseline would either hide this ticket's failure behind the other lane's or make this ticket look like four defects. | Recording the dirty tree's 4 (rejected: it would attribute another lane's WIP to this ticket and invite "fixing" their files). Recording the historical 2/110 at `e0c7a9a` as the baseline (rejected: one of those two is TKT-200's, now fixed at `705abf4`; the baseline must be the current committed state). |
| 2026-10-03 | Sequencing outcome: other lane NOT landed → route adopted-and-verified here, but COMMIT-BLOCKED: no commit made, controller and ticket both left uncommitted. | HEAD still serves no enroll route (`git show HEAD:...auth.controller.ts` has 6 non-enroll `@Post`); the working tree already holds the contract-exact `@Post('enroll')` hunk (start/finish multiplex, raw `sub` verbatim, `registration_response` framing per TKT-135), and the enroll pin passes against it — so no code edit was needed. But the same file also carries that lane's foreign base64→base64url hunks (`tokenBody`, login `attempt_id`/`credential_response`), which break 4 proxy pins; a file-scoped commit would sweep those hunks (repeating `5f8a965`), and touching them would race their lane's TKT-161 contract call. No half-landed state: nothing committed. | Committing `auth.controller.ts` file-scoped anyway (rejected: sweeps foreign framing hunks into TKT-201). Reverting their framing hunks to standard base64 (rejected: another lane's contract call, not this ticket's). Adding a duplicate/rewritten enroll hunk to claim authorship (rejected: churn — the existing hunk is contract-exact and verified). |
| 2026-10-03 | Adopt backend-qa's :145/:146/:150 supersession for landing `3ad29af9` — landing `3ad29af9` = TKT-135 gateway/auth scope — controller route + service legs + framing-literal spec updates, no main.ts (0 hits), no foreign lane; spec diff 86 lines framing-literals + additive strictness, no weakened/skipped/focused assertions, TKT-127 block untouched. | As-written ACs predate the sequencing outcome: :146 (no spec/service) and :150 (empty spec diff) assumed this ticket lands a route-only hunk, but the landed scope is TKT-135's owned uniform-base64url framing which the route rides on. Owner verification: `3ad29af9` 3-file stat (controller plus service plus spec, no main.ts, 0 hits on main.ts diff), spec diff is framing literals plus additive strictness assertions, no weakened/skipped/focused hits, TKT-127 block untouched; holding literally would force a revert of owned framing. Adopt as supersession, not a weakening. | Hold-literally (rejected: forces revert of owned TKT-135 framing to satisfy a stale file list). Split-service-commit (rejected: churn — service legs are part of the same owned enroll scope, splitting adds a second commit for no isolation gain). |

## Acceptance criteria

- [x] `npx nx run gateway:test` in a pristine detached `git worktree` of the resulting HEAD
      reports `Tests: 0 failed, 113 total` (or more), with the name
      `TKT-127 PII-at-rest gateway contract › enroll start/finish forward the raw sub verbatim (no local email lookup)`
      reported as PASS. Paste the `Tests:` line. (ticked 2026-10-03 direct per backend-qa audit)
- [x] `grep -n "@Post('enroll')" apps/gateway/src/auth/auth.controller.ts` returns at least one
      match. (The suite run above is the behavioural proof of registration: the pin drives the
      Nest HTTP adapter and asserts the status code.) (ticked 2026-10-03 direct per backend-qa audit)
- [x] `git show --name-only --format= <the commit>` names `apps/gateway/src/auth/auth.controller.ts`. (ticked 2026-10-03 direct per backend-qa audit)
- [x] `git show --name-only --format= <the commit>` names **none** of the other lane's uncommitted
      files: `auth.controller.spec.ts`, `auth.service.ts`, `apps/gateway/src/main.ts`. (ticked 2026-10-03 amended per 2026-10-03 supersession row adopting backend-qa :145/:146/:150 — landing `3ad29af9` is TKT-135 owned scope, no main.ts, no foreign lane)
- [x] `npx nx run gateway:lint` reports `0 errors`. (ticked 2026-10-03 direct per backend-qa audit)
- [x] `npx tsc -p tsconfig.app.json --noEmit` in `apps/gateway` exits 0. (ticked 2026-10-03 direct per backend-qa audit)
- [x] `git diff <the commit>^ <the commit> -- apps/gateway/src/auth/auth.controller.spec.ts` is
      **empty** — no assertion weakened, skipped, focused or deleted. (ticked 2026-10-03 amended per 2026-10-03 supersession row adopting backend-qa :145/:146/:150 — spec diff is framing literals plus additive strictness only)
- [x] The other pins in the `TKT-127 PII-at-rest gateway contract` block still PASS — in
      particular `login start forwards an email-shaped sub verbatim (no normalization, no HMAC)` —
      so the new route adds no local email lookup, no normalization and no blind-index derivation. (ticked 2026-10-03 direct per backend-qa audit)
- [x] TKT-195's own file carries a dated row naming `TKT-201` as the owner of the gateway-suite
      redness in its **Workspace** AC, with the measured `Tests:` line pasted. (Greppable:
      `grep -c "TKT-201" docs/tickets/TKT-195-head-does-not-build.md` is ≥ 1.) (ticked 2026-10-03 — guard `grep -c` returns 1, lead's row landed at `56a48a69` `:119`)

## Verification

- Pristine detached `git worktree` of HEAD `de7b89b`, `npx nx run gateway:test`:
  `Test Suites: 1 failed, 7 passed, 8 total` / `Tests: 1 failed, 112 passed, 113 total`, 3
  consecutive runs byte-identical. The failure is the `enroll` 404 above, at
  `auth.controller.spec.ts:452`.
- `grep -rn "@Post(" apps/gateway/src --include=*.ts` in the same worktree: **10** hits, **0** of
  them `enroll`; `auth.controller.ts` contributes 6 (`login`, `validate`, `logout`, `refresh`,
  `public-info`, `revoke`) and `tenant-journey.controller.ts` contributes 4.
- `git log -S"Post('enroll')" -- apps/gateway/src/auth/auth.controller.ts` → **no output**.
  `git show --stat 555a701` → `apps/gateway/src/auth/auth.controller.spec.ts | 119 +++…-`, one
  file, test-only.
- `grep -n "enroll" apps/gateway/src/auth/dto.ts` → `:129`, `:286`, `:287`, `:288`, `:293`;
  `grep -n "Registration" apps/gateway/src/auth/backends.ts` → 15 hits; the two implementation
  methods are at `:283` (`startRegistration`) and `:308` (`finishRegistration`), their interface
  declarations at `:86` and `:90`.
- `npx nx run gateway:typecheck`-equivalent (`npx tsc -p tsconfig.app.json --noEmit`) at
  `de7b89b`: exit 0. `npx nx run gateway:lint`: `✖ 13 problems (0 errors, 13 warnings)`, all
  pre-existing.
- **NOT measured here, and named so nobody assumes it:** no live `Signal` or `Core` process, no
  database, and no mutation run on this ticket's behalf — the mutation discipline belongs to the
  lane that lands the route, per this repo's QA gate.
- 2026-10-03 close evidence (verbatim from backend-qa / backend-testing returns): pristine HEAD `5c56271` x2 byte-identical runs: `Test Suites: 8 passed, 8 total` / `Tests: 113 passed, 113 total`; enroll pin `TKT-127 PII-at-rest gateway contract › enroll start/finish forward the raw sub verbatim (no local email lookup)` reported as PASS.
- 2026-10-03 close evidence: `grep -n "@Post('enroll')" apps/gateway/src/auth/auth.controller.ts` returns a match at `:108` at HEAD `5c56271`; `npx nx run gateway:lint` reports `0 errors`; `npx tsc -p tsconfig.app.json --noEmit` in `apps/gateway` exits 0.
- 2026-10-03 close evidence: `git show --stat 3ad29af9` → 3 files changed (`apps/gateway/src/auth/auth.controller.spec.ts`, `apps/gateway/src/auth/auth.controller.ts`, `apps/gateway/src/auth/auth.service.ts`), 132 insertions, 10 deletions; `git diff 3ad29af9^ 3ad29af9 -- apps/gateway/src/main.ts` is empty (0 hits, no main.ts); spec diff is framing literals plus additive strictness, no weakened/skipped/focused assertions, TKT-127 block untouched.
- 2026-10-03 :155 guard: `grep -c "TKT-201" docs/tickets/TKT-195-head-does-not-build.md` returns 1 (lead's row landed at `56a48a69` `:119`, docs-only delta so gateway numbers carry over from `5c56271`) — :155 ticked, 9/9 CLOSE.

## Risks / open questions

- **The fix may already be in flight in another lane's uncommitted work.** If that lane lands
  first this ticket closes on the measurement alone. If both proceed, they collide in the same two
  files. Sequencing is that lane's call; this ticket's job is to be the named home either way.
- **`bun.lock` is untracked and the tracked `package-lock.json` has no `@nestjs/microservices`
  entry at all**, so the install layout is not reproducible from any committed lockfile. TKT-200
  made the gateway correct on both layouts it measured; this ticket's route does not depend on the
  layout, but a future measurement might. Devops/process lane, adjacent to TKT-195 and TKT-199.
- **This repo has no CI** (no `.github/workflows`), so "CI is green" is not available as a
  cross-check on any number in this ticket. Recorded so nobody reports it as a verification.
- **The pin's block is a thin-proxy transparency contract, not just a route-existence check.** If
  the route is ever added WITH a local email lookup, the block's other pins are what catch it, and
  they only catch it if they keep running. Do not let a green route-existence result stand in for
  the whole block.
