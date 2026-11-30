<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Fix stale registry emptyDir claim in live headers

- **Type:** docs
- **Priority:** P5
- **Tags:** devops, dx
- **Status:** done
- **Responsible agent:** devops (subagent)
- **Agents (lifecycle):** subagent (author/cutter); subagent (implementer); testing; QA; devops-lead (closer)
- **Created:** 2026-11-07
- **Linked sessions:** `docs/sessions/2026-11-07.md`

## Goal

No live script/manifest header states that the in-cluster registry is `emptyDir`-backed or that a registry pod recreate wipes `csprng/pgtest:latest`; every live header states the PVC truth — `registry-data` (10Gi RWO) is durable across registry pod recreates, Tilt cycles, and node/cluster restarts, and is NOT durable only across `k3d delete` / cluster delete (local-path, node-local) — while all `pgtest`-venue `emptyDir` claims (disposable by design) remain untouched.

## Background / context

- Supervisor finding: the registry is durable — `infrastructure/kustomize/infra/registry/registry.yaml:17-28` (PVC `registry-data`, 10Gi RWO, NOT emptyDir; survives pod recreates/Tilt cycles/node restarts; does NOT survive cluster delete) and `infrastructure/kustomize/data/registry-pvc.yaml:1-10` (same boundary) — but two live headers still carry the pre-TKT-322 claim.
- Stale live claims found by grep (`emptyDir` over the repo, then manual review of the live candidates):
  - `infrastructure/scripts/ensure-pgtest-image.sh:4-6` — "The in-cluster registry (infra/registry/registry.yaml) is emptyDir-backed, so a registry pod recreate wipes csprng/pgtest:latest and the durable postgres Deployment (imagePullPolicy Always) goes ImagePullBackOff."
  - `Tiltfile:44-45` — "AUTO-REPOPULATION (registry is emptyDir-backed, so a registry pod recreate wipes the image and postgres goes ImagePullBackOff)"
- Distinguished and NOT touched: the `pgtest` scratch venue IS `emptyDir` by design (recreate is the reset) — `infrastructure/kustomize/infra/pgtest/pgtest.yaml:12,120-124`, `Tiltfile:136`, `docs/house-rules.md:137`, `AGENTS.md:44`, `infrastructure/kustomize/infra/kustomization.yaml:18` — these are correct and out of scope.
- Historical mentions in closed tickets/sessions (e.g. `docs/tickets/TKT-322-registry-durability.md:110,117,160,203`, `docs/sessions/2026-09-10.md:193-194`, `docs/tickets/TKT-055/TKT-056/TKT-071`) describe the pre-TKT-322 state at the time and are immutable history — explicitly out of scope.
- `infrastructure/kustomize/infra/registry/pgtest-kaniko-job.yaml`, `infrastructure/scripts/setup-local.sh`, and `infrastructure/kustomize/infra/registry/registry.yaml` itself carry no stale registry-emptyDir claim (verified by grep) — no edit needed there.

## Scope

- In scope:
  - Live code/manifest headers ONLY: `infrastructure/scripts/ensure-pgtest-image.sh` header (lines 4-6) and `Tiltfile` header (lines 44-45). Each corrected to 1-3 lines stating the PVC truth and the correct durable boundary (durable across pod/Tilt/node restarts; NOT durable across `k3d delete`/cluster delete, after which the Tilt `pgtest-image` hook repopulates `csprng/pgtest:latest`).
  - This ticket, its `docs/tickets/README.md` index row, and the session-log section.
- Out of scope / non-goals:
  - Historical tickets and session logs — immutable history; never rewritten.
  - The `pgtest` venue's `emptyDir` claims everywhere (manifests, Tiltfile:136, AGENTS.md, house-rules, kustomization) — correct by design.
  - Any behaviour change: script logic, Kaniko Job, Tilt wiring, manifests, and PVCs are byte-identical except the header comments.
  - Any cluster/kubectl/tilt process (house-rules Hard Rule 5): verification is grep/file reads plus `bash -n` only.

## Reproduction

**Steps to reproduce**

1. Read `infrastructure/scripts/ensure-pgtest-image.sh:4-6` — it claims the registry is `emptyDir`-backed and a pod recreate wipes the image.
2. Read `Tiltfile:44-45` — same claim in the AUTO-REPOPULATION comment.
3. Read `infrastructure/kustomize/infra/registry/registry.yaml:17-28` and `infrastructure/kustomize/data/registry-pvc.yaml:1-10` — the registry is PVC-backed (`registry-data`, 10Gi RWO), durable across pod/Tilt/node restarts, not durable across cluster delete.

**Expected:** live headers agree with the manifests: PVC-backed, durable across pod recreates, repopulation hook needed only after a cluster delete (404).

**Actual:** two live headers still describe the pre-TKT-322 `emptyDir` topology, contradicting the manifests a reader finds one hop away.

**Reproduces on:** current tree at ticket cut (2026-11-07), by file read alone — no cluster needed.

**The fix** — `infrastructure/scripts/ensure-pgtest-image.sh:4-6` and `Tiltfile:44-45`: replace the `emptyDir`-backed / pod-recreate-wipes wording with the PVC truth (durable across pod/Tilt/node restarts; NOT durable across `k3d delete`/cluster delete; hook repopulates on 404). Comment-only; no code lines change.

## Implementation details

- Files touched (exhaustive): `infrastructure/scripts/ensure-pgtest-image.sh` (header comment only), `Tiltfile` (comment block only), this ticket, `docs/tickets/README.md` (one index row), `docs/sessions/2026-11-07.md` (one appended section). No other path is edited.
- Replacement wording (committed, 3 lines each, minimal diff):
  - `ensure-pgtest-image.sh:4-6`: `# The in-cluster registry (infra/registry/registry.yaml) is backed by PVC registry-data (10Gi, RWO) — durable across registry pod recreates, Tilt cycles, and node restarts; NOT durable across k3d/cluster delete (local-path, node-local).` / `# After a cluster delete the PVC binds empty, so this hook repopulates csprng/pgtest:latest on 404; on a warm PVC it is a no-op.` (plus the existing postgres/ImagePullBackOff consequence kept where it still applies).
  - `Tiltfile:44-45`: `# AUTO-REPOPULATION (registry is PVC-backed registry-data, durable across pod/Tilt/node restarts but NOT k3d/cluster delete, so a fresh cluster binds empty, the image is absent, and postgres goes ImagePullBackOff): the`
- Consumed interface boundary: the registry manifest + PVC (`registry.yaml`, `registry-pvc.yaml`) are read-only sources of truth for this ticket; this ticket owns only the two downstream header comments that describe them. The manifests themselves, the Kaniko Job, and `setup-local.sh` belong to TKT-322 and are not modified here.
- Bugfix line count: comment-only change, no production code lines; the 5-line production-code threshold is not crossed. No escalation-list surface (auth/crypto/RLS/schema/PII/concurrency/resource-limits/serialization/cache) is touched.

## Plan

1. Grep the repo for `emptyDir` and manually review the live candidates (`registry.yaml`, `registry-pvc.yaml`, `ensure-pgtest-image.sh`, `pgtest-kaniko-job.yaml`, `Tiltfile`, `setup-local.sh`); classify each hit as stale-registry-claim, correct-pgtest-claim, or immutable history (done at cut; results in Background).
2. Create this ticket (TKT-325, next free number after TKT-324) and add its `docs/tickets/README.md` index row in the same commit.
3. Edit ONLY the two stale live headers (`ensure-pgtest-image.sh:4-6`, `Tiltfile:44-45`) to the PVC truth in 1-3 lines each; no other lines in either file.
4. Verify mechanically: `bash -n infrastructure/scripts/ensure-pgtest-image.sh` exits 0; grep shows the stale claim gone from live paths (`grep -rn "registry is emptyDir\|registry.*emptyDir-backed\|pod recreate wipes" infrastructure/ Tiltfile` exits 1) while pgtest `emptyDir` claims remain (`grep -n "emptyDir" infrastructure/kustomize/infra/pgtest/pgtest.yaml` exits 0); `node scripts/gate-doc-integrity.mjs --quiet` exits 0 (run `gate-session-stamp-order.mjs` and `gate-session-stamp-future.mjs` before appending the session log). Paste evidence in `## Verification`.
5. Commit atomically by explicit pathspec (`git add -- <paths>`), conventional message `docs(devops): fix stale registry emptyDir claim in live headers` with body `Refs: TKT-325`; never push. Append the session-log section to `docs/sessions/2026-11-07.md` with the exact `date -Iseconds` stamp (after stamp gates), including ticket, decisions, verification evidence, commit SHA, and open follow-ups.
6. QA gate (owner: testing + QA agents + team lead): re-run step 4's mechanical bars read-only (`bash -n`, the two greps, `node scripts/gate-doc-integrity.mjs --quiet` as the final read-only gate), verify 100% ACs against the committed state, and record the QA result in `## Audit`. This ticket is comment-only (no production code lines), so the narrow path applies; if QA counts the change as above the narrow threshold, the full QA-stage code review (A floor) runs instead.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` to `done` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-07 | New ticket TKT-325 (next free number after TKT-324, verified by `ls docs/tickets/`) | Ticket-first rule: a documentation correction with its own scope and mechanical ACs needs a tracked owner; number uniqueness is gate-enforced. | Reopening TKT-322 (rejected: TKT-322 owns the durability mechanism, closed-scope; this is a distinct stale-comment sweep). |
| 2026-11-07 | Scope = live headers only (`ensure-pgtest-image.sh`, `Tiltfile`); historical tickets/sessions untouched | Session logs and closed tickets are immutable history; rewriting them would falsify the record and break the doc-integrity gate's append-only checks. | Sweeping historical mentions (rejected: destroys history, violates immutability). |
| 2026-11-07 | `pgtest` `emptyDir` claims explicitly out of scope | The pgtest venue is `emptyDir` by design (recreate is the reset); those claims are true and load-bearing for operators. | Blanket "remove every emptyDir mention" (rejected: would delete true documentation and confuse the disposable venue with the durable registry). |
| 2026-11-07 | Replacement wording names both halves of the durable boundary (durable across pod/Tilt/node restarts; NOT across k3d/cluster delete) | Half a truth ("PVC-backed, durable") would mislead the next reader into thinking a cluster delete is safe; the hook's real trigger is the 404 after cluster delete. | One-word swap emptyDir→PVC (rejected: loses the cluster-delete boundary and the hook's reason to exist). |
| 2026-11-07 | Priority P5, status draft, left for QA/lead close | Same band as the sibling TKT-322/TKT-324 devops-doc fixes (P5); the implementer never marks its own ticket done. | Higher priority (rejected: comment-only, no behaviour or data risk). |

## Acceptance criteria

- [x] AC1 — Stale claim gone from `ensure-pgtest-image.sh`: `grep -n "emptyDir" infrastructure/scripts/ensure-pgtest-image.sh` exits 1 (no match) AND `grep -n "registry-data" infrastructure/scripts/ensure-pgtest-image.sh` exits 0.
- [x] AC2 — Stale claim gone from `Tiltfile`: `grep -n "registry is emptyDir" Tiltfile` exits 1 AND `grep -n "PVC-backed registry-data" Tiltfile` exits 0.
- [x] AC3 — pgtest `emptyDir` claims untouched: `grep -n "emptyDir" infrastructure/kustomize/infra/pgtest/pgtest.yaml` exits 0 AND `grep -n "emptyDir" Tiltfile` exits 0 (the pgtest-venue comment at Tiltfile:136 remains).
- [x] AC4 — Script still parses: `bash -n infrastructure/scripts/ensure-pgtest-image.sh` exits 0.
- [x] AC5 — Doc-integrity gate green: `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION=0.
- [x] AC6 — Index mirrored: `grep -c "TKT-325" docs/tickets/README.md` returns 1 and the row's Status column matches this ticket's Status.
- [x] AC7 — Session log appended: `grep -c "TKT-325" docs/sessions/2026-11-07.md` returns >= 1, in a section stamped with the exact `date -Iseconds` value at append time, and `node scripts/gate-session-stamp-order.mjs` + `node scripts/gate-session-stamp-future.mjs` both exit 0.

## Verification

```
<implementer pastes command outputs at QA gate>
```

### Testing lane re-run (2026-11-07, owner: testing)

- `grep -n "emptyDir" infrastructure/scripts/ensure-pgtest-image.sh` -> exit 1 AND `grep -n "registry-data" infrastructure/scripts/ensure-pgtest-image.sh` -> exit 0 (line 5) [AC1 PASS]
- `grep -n "registry is emptyDir" Tiltfile` -> exit 1 AND `grep -n "PVC-backed registry-data" Tiltfile` -> exit 0 (line 44) [AC2 PASS]
- `grep -n "emptyDir" infrastructure/kustomize/infra/pgtest/pgtest.yaml` -> exit 0 (lines 12,38,93,120,124) AND `grep -n "emptyDir" Tiltfile` -> exit 0 (line 126 pgtest-venue comment) [AC3 PASS]
- `bash -n infrastructure/scripts/ensure-pgtest-image.sh` -> exit 0 [AC4 PASS]
- `node scripts/gate-doc-integrity.mjs --quiet` -> exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=289 PLACEHOLDER=1; VERDICT: PASS [AC5 PASS]
- `grep -c "TKT-325" docs/tickets/README.md` -> 1; row Status 'draft' matches ticket Status draft [AC6 PASS]
- `grep -c "TKT-325" docs/sessions/2026-11-07.md` -> 6 (>=1) [AC7 PASS]
- `node scripts/gate-session-stamp-order.mjs` -> PASS exit 0 AND `node scripts/gate-session-stamp-future.mjs` -> PASS AHEAD=0 exit 0 [AC7 PASS]

Note: Plan step-4 sweep grep over infrastructure/ returned exit 2 due to unreadable cert files under infrastructure/certs/ (Permission denied, 6 files) with no matches in stdout - environment/permissions artefact, not a stale-claim hit; AC1-AC3 greps on exact live paths are binding and passed. No real kubectl/tilt/cluster (Hard Rule 5).

All AC1-AC7 executed and passed by testing. No static-analysis grading, code review, or close performed (later lanes).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-07 | devops-lead (closer) | Template skeleton Audit rows superseded at close — realized by the implementer/testing/QA/review/doc-integrity rows below (landing `9668f034d63143d99abeebfa6bf5580075e6117a`) | Skeleton placeholder cells removed by the closer so the `done` ticket carries no template placeholder; no evidence altered, realized rows below are the record. |
| 2026-11-07 | QA | QA static (step 2): `bash -n infrastructure/scripts/ensure-pgtest-image.sh` exit 0; `bash -n infrastructure/scripts/watch-pgtest-kaniko-logs.sh` exit 0; shellcheck UNAVAILABLE (`command -v shellcheck` exit 1, recorded not waived); `go vet`/`gofmt` N/A no Go touched; Tiltfile eval skipped (no safe read-only tilt eval, Hard Rule 5); `node scripts/gate-doc-integrity.mjs --quiet` exit 0 REGRESSION=0 | PASS static. No code-review grade, no AC tick, no close. Comment-only docs ticket; sequence to devops-lead review per QA gate (record-grade for L8 as applicable). |

| 2026-11-07 | testing | Testing lane: re-ran AC1-AC7 (greps, bash -n, doc-integrity, index, session grep, stamp gates) | All PASS - see Testing lane re-run in Verification. No close; Status unchanged. |
| 2026-11-07 | devops-lead | QA-stage CODE REVIEW step 3 (comment-only ticket; L8 has no docs exemption so the ticket record is graded as the artifact) — **grade A** — Preconditions: `git status --short -- ensure-pgtest-image.sh Tiltfile TKT-325` empty; landing `9668f034` + testing `d9d9461b` + static `8fec6936` all carry `Refs: TKT-325`; `bash -n` re-run exit 0. A Quality A: citations audited against manifests — `registry.yaml` STORAGE PVC registry-data 10Gi RWO durable across pod/Tilt/node, NOT cluster delete, and `registry-pvc.yaml:1-10` boundary both verified by reviewer read; replacement headers (ensure:4-10, Tiltfile:44-46) state both halves of the boundary. B Pragmatic A: comment-only diff (Tiltfile 3+/2-, ensure 7+/3-), no logic/manifest change, historical + pgtest emptyDir claims deliberately untouched with reasons. C Secure A: no secrets/code, no behaviour change, comments only. D Production-grade A (docs scope): no deployable code; manifests byte-identical except headers, deployability unchanged — reasoning stated here. E Testability A: mechanical grep bars AC1-AC3 + `bash -n` AC4, reviewer re-ran: `grep emptyDir ensure` exit 1, `grep "registry is emptyDir" Tiltfile` exit 1, pgtest `grep emptyDir pgtest.yaml` exit 0. F Goal & Scope A: stale claims gone from live headers, pgtest claims intact, Reproduction + fix recorded, no stub. G Hygiene A: `bash -n` exit 0, no deprecated APIs; template placeholder rows at Verification/Audit skeleton superseded by testing/QA rows below them — recorded as cosmetic follow-up, not blocking. Verdict: PASS A floor met; ready for doc-integrity FINAL gate; no close, Status unchanged. |

| 2026-11-07 | devops-qa | Doc-integrity FINAL gate step 4 read-only: `node scripts/gate-doc-integrity.mjs` exit 0; `node scripts/gate-doc-integrity.mjs --quiet` exit 0 | PASS — `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=289 PLACEHOLDER=1 UNDATED=0`; `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` L8 code-review record verified present: `devops-lead` Audit row with `Code review` token and `grade A` (review commit `132bc10a`). No gate fix, no close, Status unchanged. Ready for lead close. |
| 2026-11-07 | devops-lead | Close verdict (QA gate step 5): Status draft -> open -> in-progress -> qa -> done; ACs 7/7 ticked with evidence (AC1-AC7 testing re-run PASS, grep + bash -n, no cluster); gates cited: landing `9668f034d63143d99abeebfa6bf5580075e6117a`, testing `d9d9461bc6b6f0d167f089cea20b1dc4ee423024` PASS, QA static `8fec6936f185f81de6bf98e75c5a2fd9f9b219f6` PASS, devops-lead CODE REVIEW grade A `132bc10a33a6cbe80fe93368a580bbea70cd0419`, devops-qa doc-integrity FINAL `f02d144bc5e3f1ec4ba97375e8c3d229b7889c8c` exit 0 REGRESSION=0. README row mirrored to done in this commit (PM to verify). Verdict: DONE. |

## Files touched (TKT-325)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-325-fix-stale-registry-emptydir-claim.md` | Created (this ticket) | 9668f034d63143d99abeebfa6bf5580075e6117a |
| `infrastructure/scripts/ensure-pgtest-image.sh` | Header comment (lines 4-6) corrected to PVC truth | 9668f034d63143d99abeebfa6bf5580075e6117a |
| `Tiltfile` | Comment block (lines 44-45) corrected to PVC truth | 9668f034d63143d99abeebfa6bf5580075e6117a |
| `docs/tickets/README.md` | One index row for TKT-325 | 9668f034d63143d99abeebfa6bf5580075e6117a |
| `docs/sessions/2026-11-07.md` | One appended session section | 9668f034d63143d99abeebfa6bf5580075e6117a |

## Risks / open questions

- Another lane could edit the same two headers concurrently; if a hunk interleaves irreconcilably, escalate per the concurrency protocol rather than reverting.
- A future storage change will rot these comments again — the manifests (`registry.yaml:17-28`, `registry-pvc.yaml:1-10`) remain the source of truth and the headers point at them.
