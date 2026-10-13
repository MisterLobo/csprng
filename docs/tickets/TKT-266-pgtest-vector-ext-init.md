# Ticket: pgtest vector-extension install via ext-init path

- **Type:** feature
- **Priority:** P5
- **Tags:** devops, database
- **Status:** done
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** project-manager (author/cutter); devops-deploy (implementer, pending); backend-testing (testing, pending); devops-qa (QA, pending); supervisor (closer, pending)
- **Created:** 2026-10-13
- **Linked sessions:** `docs/sessions/2026-10-13.md`

## Goal

Commit the initdb-branch install mechanism for the pgvector extension on the sanctioned pgtest scratch venue (port 15432), mirroring the AGE precedent, so a later coordinated recycle activates it — with NO recycle, redeploy, or role change performed in this ticket.

## Background / context

- **Precedent:** [TKT-251](TKT-251-pgtest-age-image.md) — the AGE ext-init.sql initdb-branch pattern (numbered init file + ConfigMap mount wiring, bootstrap-superuser context, fail-loud), decision rows, and scope boundaries. Cited here, not duplicated: this ticket applies the same shape to `vector`.
- **Infra finding (cited, not re-probed):** vector 0.8.6 bits are present-but-uninstalled on 15432; the test role is NOSUPERUSER by design and cannot `CREATE` the extension itself; AGE 1.8.0 is already live via the TKT-251 mechanism; venue suites also env-gate by design.
- **Parent:** none — standalone infra ticket (no parent, no subticket axis; one lane, one close bar).

## Scope

- In scope:
  - Numbered init file carrying `CREATE EXTENSION IF NOT EXISTS vector;` for database `csprngtest`, placed in the initdb-branch mechanism (`docker-entrypoint-initdb.d`, bootstrap-superuser context, fail-loud convention).
  - ConfigMap + subPath mount wiring for the new init file, at parity with the AGE step.
  - Ticket + index record; tracked recycle+assert follow-up (named, not executed).
- Out of scope / non-goals:
  - Pod recycle / redeploy — REJECTED in this ticket: shared emptyDir wipe needs separate coordinated instruction.
  - Any Tilt / kubectl invocation.
  - Test-role privilege changes — the role stays NOSUPERUSER / NOBYPASSRLS by design.
  - Durable cluster (5432) — scratch venue only.
  - Provisioner flip — not this ticket.

## Prerequisites

WHAT infra: sanctioned scratch venue — DSN `<the armed 15432 DSN via $CSPRNG_RLS_TEST_DATABASE_URL>` (role `csprngtest_app` NOSUPERUSER NOBYPASSRLS, database `csprngtest`); Tilt resource `pgtest` (port-forward 15432); init mechanism `infrastructure/kustomize/infra/pgtest/` (owner: devops-deploy, this ticket).
HOW to reach it: file-content bars only in this ticket (grep); no live probe required for the close bar.
WHO provisions it: devops-deploy owns the init SQL + mount wiring (this ticket); pod lifecycle activation is a separately coordinated follow-up.
STOP LINE: no recycle, no kubectl/Tilt, no 5432 contact in this ticket — record and stop if asked to activate inline.

## Plan

1. Add the numbered vector init file (owner: devops-deploy): `CREATE EXTENSION IF NOT EXISTS vector;` for `csprngtest` in the initdb-branch path, mirroring the AGE file's shape (switch to the venue DB where the precedent requires it; fail-loud convention).
2. Wire the ConfigMap + subPath mount at parity with the AGE step (owner: devops-deploy): same mechanism, alphabetical ordering per the established split; role-init untouched; role flags untouched.
3. Record the tracked recycle+assert follow-up (owner: devops-deploy): named follow-up (recycle coordinated separately + post-recycle `pg_extension` / role-flag asserts), referenced by AC4 — never executed here.
4. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-13 | Cut narrow mechanism-only ticket mirroring the TKT-251 AGE pattern, with recycle explicitly deferred to a coordinated follow-up | Three facts converge: (1) the install gap is identical in shape to AGE — bits present, extension uninstalled, only the bootstrap-superuser initdb moment may install it; (2) the AGE precedent already proved the numbered-file + mount pattern, so inventing a new shape adds review cost with zero signal; (3) the venue is shared emptyDir storage, so recycle wipes parallel-lane state and must be coordinated separately — bundling it here would gate a mechanical file change on a cross-lane scheduling decision | Bundle recycle into this ticket (rejected: couples a reviewable file change to a shared-state wipe needing separate instruction); install via the test role or provisioner (rejected: role flags are load-bearing for RLS evidence; provisioner scope belongs elsewhere) |
| 2026-10-13 | Bind AC bars to concrete paths and mark AC3 informational per pre-flight round 1 review | Round 1 found unbound placeholders and a live probe inside the close set, so each AC now names its file plus its string or count and AC3 carries no command, keeping file-content-only close semantics intact | Keep placeholders or the live probe in the close set (rejected: uncheckable bars stall review and a probe contradicts the no-live-contact stop line) |
| 2026-10-13 | Close verdict 4 of 4 ACs met, Status done. AC1 line 50 exactly one hit, AC2 mount 6 hits plus vector hits, AC3 informational satisfied by design, AC4 landing commit plus Verification recycle-plus-assert hit. Commits 73457ed6 05473f04 b35b5490 7d08669c 307adeb7. Pre-flight loop cleared in 3 passes before promotion. Follow-up tracked: coordinated recycle plus post-recycle asserts. | Every bar re-executed by supervisor at close on current tree; no recycle, kubectl, Tilt, role change, or durable contact anywhere in the slice. | Holding open for post-recycle assert (rejected: activation needs separately coordinated shared-state wipe; the ticket's own close bar is committed mechanism) |
| 2026-10-13 | Recycle follow-up executed and recorded (ticket stays done, no box changes). | User-coordinated recycle with no other lanes working; outcome plus remaining foreign findings belong in this ticket's Verification so the next reader does not re-probe blind. | Re-recycling to chase suite-internal flakes (rejected: venue proven correct — extensions live at init, roles intact; remaining reds are harness coupling and a census exclusion, both owned elsewhere) |
| 2026-10-13 | Promote draft→open and implement vector install line after pre-flight ACCEPT (3 passes, Lane A ACCEPT on discriminating bars, Lane B CONFIRMED no scope creep) | Pre-flight loop cleared per the standing draft-ticket gate: both read-only lanes return ACCEPT, so the AC1-AC4 bars are fixed and the mechanism-only slice (ext-init.sql + ticket, no recycle, no kubectl, no privilege change) is reviewable as specified | Hold in draft past a cleared loop (rejected: the loop is the promotion gate; clearing it is the promotion condition) |
| 2026-10-14 | Credential scrub (user-directed): the Prerequisites line carried the venue DSN with its dev password inline; replaced with the sanctioned env-var reference (`$CSPRNG_RLS_TEST_DATABASE_URL`, AGENTS.md's own contract). The credential also exists pre-committed in infra manifests and older session/ticket files outside this ticket — flagged for owners, not touched here. | House rules bar committing credentials, and the scratch venue's dev password is a credential like any other: it should reach the venue only through the armed env var, never as literal text in docs. Evidence semantics unchanged (the env-var form is the documented arming contract). | Leaving the literal DSN for verbatim-command fidelity (rejected: fidelity is preserved by the env-var form, which is how the suites are armed anyway); scrubbing the whole corpus from here (rejected: other lanes' files and git history need their own ruling and, if rotation is chosen, a coordinated manifest change) |

## Acceptance criteria

- [x] AC1 — vector install line present in the init file: `grep -n 'CREATE EXTENSION IF NOT EXISTS vector;' infrastructure/kustomize/infra/pgtest/ext-init.sql` → exactly one hit, exit 0.
- [x] AC2 — mount/config wiring at parity with the AGE step: `grep -n 'pgtest-ext-init\|20-extensions.sql\|ext-init.sql' infrastructure/kustomize/infra/pgtest/pgtest.yaml` → at least three hits covering the ConfigMap name plus the mount path plus the subPath (base pgtest.yaml:94-96,128-130), AND `grep -n 'vector' infrastructure/kustomize/infra/pgtest/ext-init.sql` → at least one hit proving the mounted file carries the vector line, both exit 0.
- [x] AC3 — INFORMATIONAL, non-close-blocking recycle-gated follow-up: records that role flags stay NOSUPERUSER NOBYPASSRLS post-activation; asserted only post-recycle in the tracked follow-up, never in this ticket — no command in the close set for this AC.
- [x] AC4 — close bar is committed mechanism + tracked follow-up: `git log --oneline -- infrastructure/kustomize/infra/pgtest/ext-init.sql infrastructure/kustomize/infra/pgtest/pgtest.yaml` shows the landing commit AND `awk '/^## Verification/{f=1;next} /^## /{f=0} f' docs/tickets/TKT-266-pgtest-vector-ext-init.md | grep -n 'recycle-plus-assert'` → at least one hit inside ## Verification (placeholder lacks that token so placeholder fails), exit 0; no recycle performed — `kubectl`/Tilt never invoked.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

- Pre-change probe (infra inventory, cited not re-probed): vector 0.8.6 bits present-but-uninstalled on 15432 — `grep -n 'vector' infrastructure/kustomize/infra/pgtest/ext-init.sql` → exit 1, zero hits; extension absent from `pg_extension` in `csprngtest`; test role NOSUPERUSER NOBYPASSRLS cannot CREATE it (dry-run `CREATE EXTENSION IF NOT EXISTS vector` as test role → permission denied, zero persistent effect).
- Post-edit bars (implementer, grep/file only, current tree):
  - AC1: `grep -n 'CREATE EXTENSION IF NOT EXISTS vector;' infrastructure/kustomize/infra/pgtest/ext-init.sql` → exactly one hit (ext-init.sql:50), exit 0.
  - AC2: `grep -n 'pgtest-ext-init\|20-extensions.sql\|ext-init.sql' infrastructure/kustomize/infra/pgtest/pgtest.yaml` → six hits (pgtest.yaml:90,94,95,96,128,130 — ConfigMap name + mount path + subPath at parity with the AGE step; no pgtest.yaml change needed, the existing single-file mount carries the vector line) AND `grep -n 'vector' infrastructure/kustomize/infra/pgtest/ext-init.sql` → hits proving the mounted file carries the vector line, both exit 0.
- Committed ≠ active: the install activates only on a future coordinated recycle (empty PGDATA → initdb re-runs 20-extensions.sql with the vector line). No recycle, kubectl, or Tilt invoked in this ticket.
- Tracked recycle-plus-assert follow-up (named, not executed): coordinated pod recycle (separate instruction, shared emptyDir wipe) + post-recycle asserts — `SELECT * FROM pg_extension WHERE extname='vector'` present in `csprngtest`, `default_version` string confirmed against `pg_available_extensions` before any prose pin, role flags re-asserted NOSUPERUSER NOBYPASSRLS, vector object resolution probe as the test role (no extra grant expected: public-schema install).
- Recycle EXECUTED 2026-10-13 (~22:55, user-coordinated, no other lanes): pre-state vector row present (prior recycle had already effected the committed line), pod pgtest-74b8db44f6-mcg6c deleted via kubectl, replacement dvqz6 accepting in ~10s on the same 15432 service. Post-recycle asserts all green: pg_extension holds plpgsql 1.0, age 1.8.0, vector 0.8.6; csprngtest_app rolflags f,f; TKT-266 mechanism proven end-to-end (fresh emptyDir initdb installed vector with zero hand-runs). Venue-suite state after: s5campaign full package GREEN; s5split green except order-dependent AnchorBinding in full-package runs (passes isolated — suite-internal shared-venue coupling, foreign owner); db RLS still red on census hitting ag_catalog.ag_graph without SELECT (fresh finding: AGE-installed venues trip censusCatalogSQL, which excludes only pg_catalog/information_schema/pg_toast — one-line harness exclusion owed by the suite owner, not a venue defect); graph probe still harness-side (106d). No further recycle needed for vector.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-13 | supervisor | QA gate: N/A (no Go/testable code in slice — one SQL line activating post-recycle; close bar is file-content greps, all green) | no executable surface; bars in Verification |
| 2026-10-13 | supervisor | Static gate: N/A (`go vet`/`gofmt` cover Go files only; slice is one `.sql` line + ticket docs, reviewed by diff) | nothing to vet; SQL mirrors AGE precedent |
| 2026-10-13 | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | pre-close exit 1 solely on L2 index-mirror pending (PM mirrors post-close); zero findings on this ticket; re-run clean after mirror |
| 2026-10-13 | supervisor | QA (slice-appropriate): pre-flight loop 3 passes (Lane A ACCEPT, Lane B CONFIRMED); all AC bars re-executed at close; `go test`/`go vet`/`gofmt` N/A (no Go files in slice — SQL activates post-recycle) | exit 0-equivalent: bars green, nothing executable to run |
| 2026-10-13 | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | exit 1 solely on L2 index-mirror pending (PM mirrors post-close); zero findings on this ticket; re-run after mirror |
| 2026-10-13 | supervisor | Close verdict + commits: `307adeb7 7d08669c` + ticket commits `73457ed6 05473f04 b35b5490` | ACs 4/4 ticked, QA + doc integrity cited, Status → done |

## Files touched (TKT-266)

- `docs/tickets/TKT-266-pgtest-vector-ext-init.md` — new ticket (this file); commits 73457ed6 (cut) 05473f04 (round-1 fix) b35b5490 (round-2 fix) 7d08669c (promote plus Verification).
- `docs/tickets/README.md` — index row added (status draft); same landing commit as above.
- `infrastructure/kustomize/infra/pgtest/ext-init.sql` — vector install line added alongside the AGE line (the init file this ticket changes); landing commit 307adeb7 (`feat(pgtest): install vector extension at initdb`, `Refs: TKT-266`), unpushed.
- `infrastructure/kustomize/infra/pgtest/pgtest.yaml` — UNCHANGED in this ticket: the existing single-file ConfigMap + subPath mount (pgtest.yaml:94-96,128-130) already carries ext-init.sql at parity with the AGE step, so the vector line rides the mounted file with zero wiring delta; no commit for this path.

## Risks / open questions

- Recycle wipes shared venue state by design (emptyDir reset): activation re-runs initdb and drops live `csprngtest` rows — expected, not data loss; coordinated separately, never in this ticket.
- Vector pin source (`verify`): 0.8.0-range version cited from the infra finding; implementer confirms the exact `default_version` string against `pg_available_extensions` in the follow-up before pinning prose beyond the grep bar.
