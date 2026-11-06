<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Own and land the dirty hunks blocking TKT-317's code review

- **Type:** patch
- **Priority:** P3
- **Tags:** backend, process
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-lead (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-06
- **Linked sessions:** none — no session file covers this ticket's cutting (Supervisor owns session logs)

## Goal

When this ticket is done, every hunk that blocked [TKT-317](TKT-317-orgs-schema-carrier.md)'s QA-stage code review has been dispositioned under its owning ticket's `Refs:` footer (or, for the saga.go relaxation that is TKT-317's own Plan step 3, re-applied and landed under `Refs: TKT-317`), so that `git status --short` over TKT-317's paths is empty and the TKT-317 code review preconditions 1 and 2 clear.

## Background / context

TKT-317's QA stage reached code review and returned REQUESTED-CHANGES with no grade (`backend-lead`, 2026-11-06, recorded in [TKT-317's Audit](TKT-317-orgs-schema-carrier.md)): precondition 1 (nothing uncommitted on the ticket's paths) failed on 4 paths, and precondition 2 (every in-scope file landed under the ticket's own footer) failed on the saga.go line. The reviewer named: `apps/core/internal/booking/saga.go` (the `:1006` `!Active || OrgID==""` → `!Active` relaxation, byte-identical to TKT-317 Plan step 3), `apps/core/internal/models/public.go` (`AdminEmail` + `PlatformAuditLogOutbox` additions), `apps/core/internal/provision/provisioner.go`, and `apps/core/migrations/000014_pii_column_cleanup.up.sql`.

Re-verified by executed commands at cut time (2026-11-06, HEAD `13107bc3`):

- `git status --porcelain -- apps/core/internal/booking/` is **empty**, and `sed -n '1006p' apps/core/internal/booking/saga.go` still reads `if !provider.Active || provider.OrgID == ""`. The saga relaxation hunk that was dirty at review time is **no longer in the working tree** — it was neither landed nor kept. Precondition 2 therefore still fails: TKT-317's sole code commit `8710b352` carries `service.go` only, and `git log --all -S 'provider.OrgID == ""' -- apps/core/internal/booking/saga.go` returns no TKT-317 commit. The work must be re-applied, not merely committed.
- `git status --porcelain -- apps/core/internal/models/public.go apps/core/internal/provision/provisioner.go apps/core/migrations/` still returns exactly those **3 modified paths**; `git diff` shows each is a one-line (public.go: two-line) foreign change, detailed in Implementation details below.

The house concurrency protocol forbids the TKT-317 lane from sweeping another lane's uncommitted work, which is why the review could not proceed and why this ticket exists as the single owner of disposition.

## Scope

- In scope:
  - Re-applying the saga.go `:1006` relaxation (`if !provider.Active || provider.OrgID == ""` → `if !provider.Active`) exactly as TKT-317 Plan step 3 specifies, and landing it under `Refs: TKT-317` (owner: backend-lead, TKT-317's implementer/closer lane).
  - Dispositioning each of the 3 remaining foreign hunks under its owning ticket's footer (or reverting, for the hunk whose owning lane's committed history says it should not exist), per the per-hunk table in Implementation details — one atomic commit per hunk, staged by explicit pathspec.
  - Re-running the TKT-317 code review precondition checks (status clean on TKT-317 paths; every TKT-317 scope file carrying a `Refs: TKT-317` commit) and recording the result in TKT-317's Audit by the TKT-317 lead.
- Out of scope / non-goals:
  - Any change to TKT-317's delivered code beyond the saga.go gate relaxation (already inside TKT-317 Plan step 3).
  - Any other dirty path in the tree (the tree carries ~100 foreign modifications outside the 4 named paths) — untouched, unstaged, uncommitted by this ticket.
  - Fixing pre-existing failures recorded in TKT-317 (providers parity drift, `TestQualifiedTenantTableNames` order drift) — owned elsewhere per TKT-317 R1.
  - Reopening or re-closing any done ticket named below; where an owning ticket is `done`, this ticket's commit carries its footer as a follow-up landing, recorded as such.
- Scope boundary (consumed interfaces):
  - TKT-317's paths (`apps/core/internal/models`, `apps/core/migrations`, `apps/core/internal/provision`, `apps/core/internal/booking`, `docs/architecture/schema-erd.md`) — this ticket owns only the 4 named hunks inside them; the rest of those paths' committed content belongs to TKT-317 and is not modified.
  - The owning tickets named per hunk (TKT-125n, TKT-049b lineage, TKT-212, TKT-128) — this ticket lands their hunks under their footers; their scopes, ACs, and statuses are not reopened or edited here.
  - The `pgtest` venue (this ticket consumes it for the booking test bar; the venue is owned by the Tilt `pgtest` resource and is not provisioned or modified here).

## Prerequisites

- WHAT infra: the sanctioned scratch Postgres venue (`pgtest`, port 15432) for the booking package test bar; DSN `postgres://csprngtest_app:***@localhost:15432/csprngtest?sslmode=disable`, env var `CSPRNG_RLS_TEST_DATABASE_URL`.
- HOW to reach it: export `CSPRNG_RLS_TEST_DATABASE_URL` to the 15432 DSN before running the booking tests (same wiring TKT-317's AC2–AC10 tests use).
- WHO provisions it: the `pgtest` Tilt resource; nothing else may depend on it.
- STOP LINE: if 15432 is closed, probe the venue, record the closed port in `## Verification`, and stop — never improvise a role, database, or port, and never point a test at 5432. The git-status and footer ACs do not need the venue and may be verified first.

## Implementation details

Per-hunk ownership attribution (each verified by executed `git diff` / `git log` at cut time; the implementer re-verifies each before landing, because the tree is shared and hunks move):

| # | Path | Hunk (verified) | Owning ticket + footer | Disposition |
| --- | ---- | --------------- | ---------------------- | ----------- |
| H1 | `apps/core/internal/booking/saga.go` | At review time: one hunk at `:1006`, `if !provider.Active \|\| provider.OrgID == ""` → `if !provider.Active`. At cut time: hunk absent from the tree (booking clean, clause still present at line 1006). | [TKT-317](TKT-317-orgs-schema-carrier.md) Plan step 3 — it is TKT-317's own deliverable, byte-identical to the recorded diff. Footer `Refs: TKT-317`. | **Re-apply** the exact relaxation at `saga.go:1006` and land it under `Refs: TKT-317`. This is the only hunk this ticket authors; it does not sweep anything. |
| H2 | `apps/core/internal/models/public.go` | Adds `AdminEmail string` (`bun:"admin_email,nullzero,type:text"`) to `models.Tenant`. | [TKT-125n](TKT-125n-identity-read-surface.md) (status `done`): migration `000036_tenant_admin_email.up.sql` header is `TKT-125n`, [ADR-038 D6i](../adr/ADR-038-vertical-policy-subject.md) records `models.Tenant` must be brought to parity for `admin_email` added by 000036. Footer `Refs: TKT-125n`. | Land under `Refs: TKT-125n` as a follow-up landing (TKT-125n is `done`; record the follow-up in this ticket's Decision log, do not edit TKT-125n's record). |
| H3 | `apps/core/internal/models/public.go` | Adds `(*PlatformAuditLogOutbox)(nil)` to `PublicModels()`. | Audit lane, TKT-049b lineage ([TKT-049b](TKT-049b-tenant-journey-audit.md), `done`; committed history `30b7090f` / `8e061144`). Footer `Refs: TKT-049b`. Note: `8e061144` deliberately **removed** this registration ("migration creates it"), so re-adding contradicts committed history. | Default disposition: **revert the line** (same commit as H2 is forbidden — one logical change per commit, so H3 is its own commit under `Refs: TKT-049b`). If the audit-lane owner records a reason in this ticket's Decision log to keep the registration, land it under `Refs: TKT-049b` instead; the AC only requires the path to be clean. |
| H4 | `apps/core/internal/provision/provisioner.go` | Tab indent → spaces on `models.EnsureDatabaseExtensions(ctx, db)` — a pure `gofmt` rewrite of one line ("change no code" class). | [TKT-212](TKT-212-gofmt-backlog-apps-core.md) (status `draft`, Priority P5): owns the `apps/core` gofmt backlog, including the 1 `internal/provision` file. Footer `Refs: TKT-212`. | Land under `Refs: TKT-212`. |
| H5 | `apps/core/migrations/000014_pii_column_cleanup.up.sql` | Comment line only: the `snapshot` clause drops a machine-specific `/tmp` path (old: `snapshot (<tmp-path>) taken.`; new: `snapshot taken.`) | [TKT-128](TKT-128-pii-at-rest-impl.md) (status `in-progress`): the `000014` header names TKT-128 (line 1) and the RLS-session posture line repeats it (line 21); the line-6 `TKT-129 RLS green` note is a prerequisite note only. Footer `Refs: TKT-128`. | Land under `Refs: TKT-128`. |

Boundary rules for landing (binding on the implementer):

- One commit per hunk (H1–H5), each staged by explicit pathspec: `git add -- <path>` for single-hunk files (`saga.go`, `provisioner.go`, `000014` SQL); for `apps/core/internal/models/public.go`, which carries H2 and H3 in one file, `git add -p` is explicitly authorised to stage one hunk at a time under its own footer. Each commit carries exactly its owning ticket's `Refs:` footer. One commit per hunk stands. Never `git add -A` / `git add .` / `git commit -a`.
- No commit may touch any path outside the 4 named files. If a hunk has moved or changed since cut time, stop, re-verify with `git diff`, record the new state in the Decision log, and disposition by the same ownership rule.
- The saga.go re-application (H1) must reproduce the recorded hunk exactly: the only change is dropping `|| provider.OrgID == ""` from the `:1006` condition; no other line in the file changes.
- No season-taking: landing a foreign hunk under its owner footer attributes the landing, it does not claim the hunk's authorship. The Decision log records that distinction per hunk.

## Plan

1. Re-verify each hunk with `git status --porcelain -- <4 paths>` and `git diff -- <4 paths>`; record the verified state in `## Verification`. If any hunk no longer matches the table above, stop and re-attribute before landing.
2. Re-apply H1 (saga.go `:1006` relaxation) and land it under `Refs: TKT-317` (owner: backend-lead).
3. Land H2 under `Refs: TKT-125n`, H3 (revert by default) under `Refs: TKT-049b`, H4 under `Refs: TKT-212`, H5 under `Refs: TKT-128` — one commit each, explicit pathspec, no other path staged (owner: backend-lead, with the owning lanes' footers as named).
4. Re-run the TKT-317 review precondition checks and record the outcome in TKT-317's Audit (precondition 1: `git status --short -- <TKT-317 paths>` empty; precondition 2: saga.go carries a `Refs: TKT-317` commit) (owner: backend-lead, TKT-317's closer lane).
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`cd apps/core && go test ./internal/booking/ ./internal/models/ ./internal/provision/ -count=1 -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis on the same touched packages (`cd apps/core && go vet ./internal/booking/ ./internal/models/ ./internal/provision/`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | Cut TKT-319 as the single owner of disposition for the 4 hunks blocking TKT-317's code review; status `draft`. | The review's preconditions 1–2 cannot clear while the hunks sit uncommitted or misattributed, and the concurrency protocol forbids the TKT-317 lane from sweeping foreign work. One ticket owning disposition gives the cleanup one lane, one close bar, and a per-hunk record. | Leaving disposition to the TKT-317 lane — rejected: it would require sweeping foreign hunks, the exact hazard the protocol forbids. One ticket per hunk — rejected: four tickets for four one-line hunks is bureaucracy; the close bar is the same (clean status on TKT-317's paths). |
| 2026-11-06 | H1 (saga.go) attributed to TKT-317 and dispositioned as re-apply, not land. | Evidence: `git status --porcelain -- apps/core/internal/booking/` is empty at cut time and line 1006 still carries the OrgID clause, so there is no hunk left to commit; the recorded review diff is byte-identical to TKT-317 Plan step 3, so re-applying it under `Refs: TKT-317` is completing TKT-317's own scope, not sweeping. | Landing the (absent) hunk — rejected: nothing is there to land. Reverting — rejected: the relaxation is TKT-317's deliverable (AC8/AC9 depend on it). |
| 2026-11-06 | H2 attributed to TKT-125n; H3 to the TKT-049b audit lineage with revert as default; H4 to TKT-212; H5 to TKT-129. | Each attribution rests on executed evidence: migration 000036's `TKT-125n` header plus ADR-038 D6i's parity ruling (H2); `8e061144`'s deliberate removal of the outbox registration (H3); TKT-212's gofmt-backlog scope covering `internal/provision` and the hunk being a pure gofmt rewrite (H4); the 000014 header naming TKT-129 and the hunk editing that comment (H5). | Attributing all foreign hunks to TKT-317 — rejected: misattribution is what precondition 2 exists to catch. Leaving owners unnamed — rejected: an unattributed hunk cannot be landed under a footer. |
| 2026-11-06 | Landing record: this ticket and its index row were staged for a Refs: TKT-319 commit; the pre-commit run failed on the path-leak gate (H5 table quoted a literal machine-specific path), the wording was fixed, and before the retried commit landed the TKT-318 lane committed first as 752e42f4 (Refs: TKT-318), sweeping the staged TKT-319 files into its commit. The swept content is intact and gate-clean at HEAD; this row and its commit (Refs: TKT-319) correct the attribution going forward. No history was rewritten and no other lane's commit was amended. | A swept index is the exact hazard the concurrency protocol names; the honest record is disclosure + a correctly footered follow-up, not amending another lane's HEAD commit. | Amending 752e42f4 to split the files out — rejected: amending another lane's commit is forbidden. Reverting and re-landing — rejected: destroys a landed, gate-clean artifact to fix a footer. |
| 2026-11-06 | Priority P3. | Enabling work on an accepted decision: ADR-038a is `accepted` and TKT-317 (P3) is built on it; this ticket unblocks TKT-317's close, and the README P3 band covers enabling work while other work waits with nothing currently broken. TKT-317's close is the single blocked close bar (blocking breadth 1). | P6 (record correctness) — rejected: H1 re-applies production code (the booking gate), not bookkeeping. P2/P1 — rejected: nothing is live-broken; the blocking state is a review precondition, not a product defect. |
| 2026-11-06 | R1 settled/adopted: H5 re-attributed TKT-129 → TKT-128; the H5 footer, Scope boundary, and Plan step 3 now read `Refs: TKT-128` and the AC5 grep pattern carries 128, superseding the earlier H5→TKT-129 row above. | Executed evidence (`apps/core/migrations/000014_pii_column_cleanup.up.sql` at HEAD): line 1 names TKT-128 as the migration's own step, line 21 repeats TKT-128 in the RLS-session posture note, while line 6 `TKT-129 RLS green` is a prerequisite note only. The owner that the migration header names is TKT-128; the prerequisite mention does not transfer ownership. | Keeping H5 on TKT-129 — rejected: it contradicts the migration's own header citation, and review premise re-verification confirmed the TKT-128 attribution. |
| 2026-11-06 | R2 settled/adopted: AC5 split into AC5a–AC5d, one per-hunk box, each a single `git log` over one path plus one owning footer; the old multi-path `-3` grep is gone and the remaining ACs are lettered unchanged. | The old AC5 passed when any one footer matched anywhere in a 3-commit window across three paths, so a single landing could satisfy all four hunks; four separate boxes make each hunk's footer independently checkable and fail-closed. All four boxes were re-run at HEAD in this lane: each exits 1 because no landing under those footers exists yet (deliverable absent), so none is vacuous-green. | Keeping a single AC5 box with a verifier cross-check — rejected: it bundles four outcomes into one checkbox, which the single-outcome rule bars. |
| 2026-11-06 | R3 settled/adopted: AC8 rewritten fail-closed — the bar captures the `go test` exit status and asserts it is 0 directly, then requires both top-level PASS lines by chained per-name greps; the pipe-borne grep exit is no longer the bar. | The old bar (`go test ... -v \| grep -F '--- PASS'`) exits 0 whenever any PASS line appears, even when the suite fails and even when only one of the two named tests passes. Re-run at HEAD (venue 15432 open, `CSPRNG_RLS_TEST_DATABASE_URL` exported to the 15432 DSN): the rewritten bar exits 1 because `go test` exits 1 (`--- FAIL: TestIndependentBookableAtBothLayers`, `--- PASS: TestInactiveRefusedRegardlessOfOrg`, top-level PASS count 1) — the correct fail-closed red while the H1 saga relaxation is still absent at line 1006. | grep-only PASS check — rejected: it masks a failing suite exit and a missing named test because grep exits 0 on partial output. |
| 2026-11-06 | R4 settled/adopted: Boundary rules now explicitly authorise `git add -p` for staging H2 and H3 out of the shared `public.go`, keeping `git add -- <path>` for the three single-hunk files; one commit per hunk stands. | H2 and H3 are two hunks in one file, so whole-file staging cannot give each its own commit and footer; `git add -p` is the explicit-pathspec mechanism built for exactly that split, and without the authorisation line an implementer must guess whether interactive staging is permitted. | Whole-file staging for H2+H3 — rejected: one commit would carry two footers and break the one-logical-change-per-commit rule. |
| 2026-11-06 | R5 settled/adopted: Plan step 5 QA commands scoped to the touched packages (`cd apps/core && go test ./internal/booking/ ./internal/models/ ./internal/provision/ -count=1 -coverprofile=coverage.out` and the matching `go vet`); no bare `./...` from the repository root. | A corpus-wide `go test ./...` / `go vet ./...` from the root sweeps every package in the tree, so an unrelated pre-existing failure in some other lane's package makes this ticket's bar unmeetable; scoping instruments to the packages this ticket touches is load-bearing per the hygiene rules. | Leaving `go test ./...` / `go vet ./...` in the Plan — rejected: bare `./...` from the root is not scoped to the deliverable and inherits the shared tree's unrelated breakage. |
| 2026-11-06 | R6 settled/adopted: `## Files touched (TKT-319)` completed with the four implementation paths, each with its per-hunk disposition and a landing-SHA placeholder; the two pre-existing rows are byte-identical. | A promotion-ready ticket must name every file implementation will edit so the close bar traces each path to its landing; the cut recorded only the ticket and index files, leaving the four hunk paths untraced. | Leaving Files touched with only the ticket and index rows — rejected: the four hunk paths are the ticket's deliverable and must be traceable. |
| 2026-11-06 | R7 settled/adopted: H4 lands under `Refs: TKT-212` while TKT-212 remains `draft` (Priority P5); this ticket does not promote TKT-212 — that promotion is TKT-212's own lifecycle's work. | The `Refs: TKT-212` footer attributes the provisioner.go hunk to the ticket that owns the `apps/core` gofmt backlog, so ownership is recorded even though the owner is not yet promoted; promoting TKT-212 here would edit another ticket's status, which this ticket's Scope boundary expressly forbids (owning tickets' scopes, ACs, and statuses are not reopened or edited here). | Promoting TKT-212 in the same commit — rejected: it is a second ticket's lifecycle decision and out of this ticket's scope. Leaving H4 unfootred pending TKT-212's promotion — rejected: the hunk must land now for TKT-317's clean-status bar, and the footer is what attributes it. |
| 2026-11-06 | R8 settled/adopted: the pass-2 fix set (R1–R7) and the promotion land together — `Status` flips draft → open with the README index row mirrored, in one `Refs: TKT-319` commit; all rulings above are recorded as settled/adopted rather than left open for relitigation. | Per the promotion-review procedure the fix set is what makes the ticket dispatchable, so promotion rides in the same commit as the fixes, never a separate one; settled rulings must be recorded as adopted so a re-review does not relitigate them. | Promoting in a separate follow-up commit — rejected: the review procedure requires the promotion to ride with the fix set. |

## Acceptance criteria

- [ ] AC1 — TKT-317's review precondition 1 clears on the 4 named paths: `git status --short -- apps/core/internal/booking/saga.go apps/core/internal/models/public.go apps/core/internal/provision/provisioner.go apps/core/migrations/000014_pii_column_cleanup.up.sql` → exit 0, empty output.
- [ ] AC2 — The saga.go relaxation is landed under TKT-317's footer: `git log --all --format='%H%n%b' --grep='Refs: TKT-317' -- apps/core/internal/booking/saga.go` → exit 0, non-empty output naming a commit.
- [ ] AC3 — The OrgID clause is gone from the saga gate: `! grep -n 'provider.OrgID == ""' apps/core/internal/booking/saga.go` → exit 0, no match printed.
- [ ] AC4 — The 3 foreign paths are committed (no uncommitted diff remains): `git diff --quiet HEAD -- apps/core/internal/models/public.go apps/core/internal/provision/provisioner.go apps/core/migrations/000014_pii_column_cleanup.up.sql` → exit 0.
- [ ] AC5a — H2 landed under its owning footer: `git log --all --format='%H %s%n%b' -- apps/core/internal/models/public.go | grep -F 'Refs: TKT-125n'` → exit 0, the landing commit named.
- [ ] AC5b — H3 landed under its owning footer: `git log --all --format='%H %s%n%b' -- apps/core/internal/models/public.go | grep -F 'Refs: TKT-049b'` → exit 0, the landing commit named.
- [ ] AC5c — H4 landed under its owning footer: `git log --all --format='%H %s%n%b' -- apps/core/internal/provision/provisioner.go | grep -F 'Refs: TKT-212'` → exit 0, the landing commit named.
- [ ] AC5d — H5 landed under its owning footer: `git log --all --format='%H %s%n%b' -- apps/core/migrations/000014_pii_column_cleanup.up.sql | grep -F 'Refs: TKT-128'` → exit 0, the landing commit named.
- [ ] AC6 — TKT-317's full path set is clean for the re-review: `git status --short -- apps/core/internal/models apps/core/migrations apps/core/internal/provision apps/core/internal/booking docs/architecture/schema-erd.md` → exit 0, empty output.
- [ ] AC7 — Static gate clean on the touched packages: `cd apps/core && go vet ./internal/booking/ ./internal/models/ ./internal/provision/` → exit 0, no output.
- [ ] AC8 — Booking gate tests pass on the venue (prerequisite `CSPRNG_RLS_TEST_DATABASE_URL` exported to the 15432 DSN): `cd apps/core && out="$(go test ./internal/booking/ -run 'TestIndependentBookableAtBothLayers|TestInactiveRefusedRegardlessOfOrg' -count=1 -v 2>&1)"; st=$?; [ $st -eq 0 ] && echo "$out" | grep -F '--- PASS: TestIndependentBookableAtBothLayers' && echo "$out" | grep -F '--- PASS: TestInactiveRefusedRegardlessOfOrg'` → exit 0, both top-level PASS lines printed. (The suite's exit status is asserted directly, and both named PASS lines are required — a PASS grep alone cannot mask a failing suite or a missing named test.)
- [ ] AC9 — Doc-integrity gate (final, read-only): `node scripts/gate-doc-integrity.mjs` → exit 0, REGRESSION 0.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- The tree is shared and hunks move between verification and landing; a hunk that changes shape mid-flight must be re-attributed, not force-landed — the Plan's step-1 re-verification is the guard.
- H2 lands under a `done` ticket's footer (TKT-125n) and H3 touches a `done` ticket's lineage (TKT-049b): both are follow-up landings recorded here, not edits to those tickets' records. If either owner objects, the fallback is revert-by-author-lane, which still satisfies AC1/AC4/AC6 (clean status) — the objection and fallback must be recorded in the Decision log.
- H3's default (revert) follows `8e061144`'s deliberate removal; if the audit-lane owner instead keeps the registration, the Decision log must carry the reason, because landing it re-introduces a registration the migration already creates.
- Re-applying H1 changes booking-gate behaviour (independents become bookable); TKT-317's AC8/AC9 tests pin the new behaviour, so AC8 failing means the re-application is wrong, not that the tests are stale.

## Files touched (TKT-319)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| `docs/tickets/TKT-319-hunk-owner-tkt317-unblock.md` | This ticket (cut) | (cut commit, recorded at close) |
| `docs/tickets/README.md` | Index row mirroring this ticket | (cut commit, recorded at close) |
| `apps/core/internal/booking/saga.go` | H1: re-apply the `:1006` relaxation under `Refs: TKT-317` | (landing SHA, recorded at close) |
| `apps/core/internal/models/public.go` | H2: land under `Refs: TKT-125n`; H3: revert under `Refs: TKT-049b` (one commit each, `git add -p` split) | (landing SHAs, recorded at close) |
| `apps/core/internal/provision/provisioner.go` | H4: land under `Refs: TKT-212` | (landing SHA, recorded at close) |
| `apps/core/migrations/000014_pii_column_cleanup.up.sql` | H5: land under `Refs: TKT-128` | (landing SHA, recorded at close) |
