# Ticket: gofmt backlog (apps/core) — 30 unformatted files blocking gate stage 1/5

- **Type:** patch
- **Priority:** P5
- **Tags:** backend, devops
- **Status:** draft
- **Responsible agent:** backend-dev
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`

## Goal

Every committed Go file under `apps/core` is `gofmt`-clean, with the sweep proven to change **no code** — every non-whitespace edit is a gofmt-canonical rewrite (in-block import order, comment-text reformatting) that is individually disclosed — so `scripts/gate-pristine.sh` no longer exits 1 at stage 1/5 and the cross-runtime gate can reach stage 2.

## Background / context

This is the follow-up that [TKT-195](TKT-195-head-does-not-build.md)'s close row (decision log `:122`, 2026-10-04) routed and explicitly **did not waive**: the 30-file `gofmt` backlog goes to the `apps/core` Go lane (owner `backend-dev`, with `database-lead` for the `internal/db` subset), and "which must cut its own ticket to land them". No ticket claimed it before this one: TKT-192:215, TKT-196:987 and TKT-190:223 each recorded the files as pre-existing and explicitly deferred them ("Not this slice's, not fixed here").

**The gate stays red until this lands.** `scripts/gate-pristine.sh` (TKT-211, `done` at `6dbe0143`) runs `gofmt -l` as **stage 1/5** and returns 1 on any non-empty listing, so every later stage is currently unreachable. That is the gate working, not a defect — but it means no full green gate run exists until this ticket lands.

**No closed box is falsified by leaving them.** TKT-195's Workspace AC scopes its formatting bar to _touched_ files (`gofmt -l` clean on touched files), so the 30 pre-existing files were always outside it; TKT-195's Gate-mechanism AC's bar is mechanism-existence, not a green gate. This ticket is therefore additive to the record, not a correction to it.

**Baseline, re-measured independently while cutting this ticket** at `HEAD f3eff015` (verified `apps/core` is byte-identical between `6dbe0143` and `f3eff015`, so the brief's numbers carry): `gofmt -l` lists exactly **30** files across 8 packages — `cmd/admin` (1), `cmd/core` (1), `internal/authz` (7), `internal/config` (1), `internal/db` (1), `internal/models` (5), `internal/openbao` (2), `internal/provision` (1), `internal/resilience` (6), `internal/server` (5). A full `gofmt -w` sweep over a pristine copy reduced the listing to 0 and was byte-identical on re-run (gofmt is deterministic and idempotent here).

**A warning this ticket exists to encode: the obvious whitespace-only bar does not work.** `git diff -w --stat` after the sweep is **not** empty — it reports 9 changed files — because gofmt is not a whitespace-only transform:

- **2 files** get their imports reordered inside the block (`internal/models/bootstrap_registry_bun.go`, `internal/models/tenants_bun.go` — `"time"` sorted after the third-party imports), plus struct-tag realignment in the former.
- **7 files** get comment **text** rewritten by the Go doc-comment printer: `internal/authz/doc.go` (list indent `//   1.` → `//  1.`), `internal/server/middleware.go` (list indent → tab), `internal/server/tenant_channel_wire.go` (stray `//` line dropped), and — the sharp edge — `internal/server/enrollment_wiring.go` + `internal/server/enrollment_wiring_channel_test.go`, where godoc quote conversion rewrites a documented code literal: `` `tenantId ?? ''` `` becomes `` `tenantId ?? ”` `` (U+201D).

A `git diff -w --stat`-must-be-empty AC would therefore be **unpassable at HEAD**, i.e. a permanently red box. AC4/AC5 below use a token-level probe instead, and AC6/AC7 handle the comment rewrites explicitly.

## Scope

- In scope:
  - `gofmt -w` over exactly the 30 committed files listed in the Background, and nothing else.
  - Disclosing every non-whitespace, non-import change gofmt makes (comment-text rewrites in 7 files), with a per-file pasted `git diff` hunk and a recorded decision per site.
  - Rewording the two godoc-quote sites so the documented literal is not corrupted, **without** making `gofmt -l` list the files again (AC7).
  - Landing the formatting-only probe that AC4/AC5/AC6 invoke, outside `apps/core` so it is invisible to `gofmt -l .` and `go build ./...` in that module (recommended: `scripts/gofmt-probe/main.go`; see Plan).
  - Recording the internal/db handoff (below) in this file before close.
- Out of scope / non-goals:
  - **Any behaviour change.** No logic, signature, string literal, error path or test expectation may change. The two comment **rewordings** in AC7 are the only edits that are not machine-produced, and both are comment-only.
  - The untracked `internal/openbao/doc.go` — another lane's in-flight file. It is unformatted in the main working tree and stays that way; it is why AC1 is scoped to `git ls-files '*.go'`.
  - The codegen gap: gitignored `proto/*` absent pristine makes `make proto` fail in a detached worktree, so stages 2–3 of the gate remain codegen-blocked there. That is **TKT-191 follow-ups 3+4**; link, do not duplicate.
  - Making `scripts/gate-pristine.sh` exit 0 end-to-end. AC8 asserts stage 1 passes, nothing wider.
  - Style debt beyond `gofmt`: no `goimports` grouping, no `golangci-lint` / `lll` / `wsl` adoption, no import re-grouping by convention.
  - Formatting any file outside the 30, or any file dirty in another lane's tree.
  - Re-running, re-measuring or editing TKT-195's or TKT-211's ACs.

**Named handoff (not an AC):** `internal/db/db_test.go` is database-lead's file to land, per TKT-195:122's owner split. backend-dev formats the other 29 and records the handoff line here; database-lead lands the db file (or records why it declined). AC1's box is checked after both land, by the owner of this ticket, never by the handoff recipient. Rationale in the decision log (2026-10-04, row 5).

## Prerequisites

N/A-with-venue — no live infra is required. Venue is the repo checkout plus the host toolchains: Go 1.27 (`gofmt`, `go build`, `go vet`), and `node`/`pnpm` with the `nx` workspace installed for AC9. No credentials and no PII are involved.

**One hard, measured constraint on WHERE the build/vet/test bars may run.** The generated protobuf packages are gitignored (`apps/core/.gitignore:5`) and the generated `proto/*` sources are gitignored too, so in a **detached pristine worktree**:

```
$ cd apps/core && make proto      # == nx core:proto-generate == buf generate --template buf.gen.yaml
Failure: stat ../../proto: no such file or directory
$ go build ./...
internal/server/auth_grpc.go:11:2: no required module provides package
  github.com/csprng/core/internal/grpc/pb/csprng/auth/v1
```

So **AC2, AC3 and AC9 must run in the main checkout**, where the gitignored `proto/*` and `apps/core/internal/grpc/pb/` already exist (verified present at cut time), and never in a fresh `git worktree`. AC1, AC4, AC5, AC6 and AC7 need no codegen and run anywhere.

**STOP LINE:** if the gitignored codegen is absent from the verification tree, or a toolchain is missing, record the missing path and stop — do not improvise codegen, do not vendor generated files into the repo to make the build pass, and do not substitute a different tree or venue without recording the substitution and its reason. Never claim AC2/AC3 from a tree where codegen is absent: that red is the environment, not the code.

**Ordering constraint (a vacuous-pass trap):** AC4/AC5/AC6 compare the working tree against `git show HEAD:<file>`, so they must be run **after `gofmt -w` and BEFORE the commit**. Run after the commit, the baseline is already formatted and the probe passes trivially. If the commit lands first, re-run against a pinned base (`git show <base-sha>:<path>`) and record the base SHA.

## Plan

1. Baseline: paste the exact 30-file `gofmt -l` output and the commit SHA into Verification.
2. Run the probe's negative controls **before** trusting it (Plan step 3's artifact must be shown to fail on injected non-formatting edits) and paste the results.
3. Land the probe at `scripts/gofmt-probe/main.go` (outside `apps/core`), or paste its source into Verification if the owner prefers no new file. Source and validation record are in Verification.
4. `gofmt -w` the 29 backend-owned files. Hand `internal/db/db_test.go` to database-lead and record the handoff line in this file (Scope).
5. Run AC4/AC5/AC6 — still pre-commit. Disclose every `COMMENT-TEXT-CHANGED` file with a pasted hunk.
6. Resolve the two godoc-quote sites (AC7) by rewording the comment so gofmt is a no-op there; re-run AC1 to prove the files are still clean.
7. Run AC1, AC2, AC3, AC9 in the main checkout (codegen present).
8. Run AC8 (`scripts/gate-pristine.sh`) and paste the stage-1 evidence.
9. `backend-qa` runs `go vet` (AC3) and a second reviewer's eyes go on the AC4 disclosure; QA green before commit, per the house gate. Commit file-scoped, one commit for the sweep, `Refs: TKT-212`; never push.
10. Record the landing SHA here and update the index row.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-10-04 | **Priority P5, provisional, carries `verify` for product-DRI ratification.** | The band table in `docs/tickets/README.md` is the source of truth and P5 is its exact match: "Build, CI, and venue enablement — pipelines, test-runner/`vet`/coverage gates … no product behaviour changes". This ticket changes zero product behaviour and its entire purpose is to unblock stage 1 of a gate. P7 ("reconciliation and hygiene sweeps … preventing future confusion rather than fixing a present error") was the closest rival and loses because there **is** a present error — stage 1/5 is red right now. P6 ("record correctness") loses because formatting is not the ticket/audit trail. Provisional + `verify` because the final band rests with the product DRI per the 2026-10-03 priority directive. | **P4** (suggested in the cut request, "the gate stays red until done"): rejected on the band text and on live precedent. P4 is "Live **security/crypto** hardening … a ruled control, key pin, **structural gate**, or encryption-layer decision that exists and is **unenforced**". gofmt-clean is not a security control, and the stage-1 gate is not unenforced — it is actively failing, which is enforcement working. TKT-211's decision log (2026-10-03, still `done`) rejected P4 for this same artifact family in almost identical words: "P4's structural-gate clause sits inside 'Live security/crypto hardening' … this gate is build/test reproducibility, not a security control". Adopting P4 here would contradict a live sibling ruling and mis-band a hygiene sweep as a security control. **P3** (rejected: nothing is blocked on an accepted decision — no ADR or directive mandates gofmt-clean; TKT-195 routed it as hygiene). **P6/P7** (rejected above). If the DRI ratifies P4, that is a dated decision-log row naming the old level, with the header line retyped in the same commit — never a silent retype. |
| 2026-10-04 | **The whitespace-only bar is a token-level probe (AC4/AC5), NOT `git diff -w --stat`.** | Measured: `git diff -w --stat` after a full sweep is non-empty on 9 of the 30 files, because gofmt is not whitespace-only — it sorts imports within a block and rewrites comment text. A `git diff -w`-must-be-empty AC is therefore unpassable at HEAD, and an AC that cannot pass is a permanently red box that trains readers to ignore red boxes. The probe tokenizes both revisions, drops tokens inside import decls, and requires the remaining token streams to be **byte-identical** — which is the intent of `git diff -w` done correctly, and which does catch a renamed identifier, a changed literal or an added variable. | **`git diff -w --stat` must be empty** (rejected: measurably impossible — it flags gofmt's own import sort and doc-comment rewrite); **`git diff --ignore-all-space` eyeballed** (rejected: same defect, plus unrepeatable); **AST-print comparison** (rejected: `go/printer` output is sensitive to source positions, so comment tokens shift the layout and produce false differences — the token stream is the stable comparison); **`gofmt -d` reviewed by eye** (rejected: exactly the unverifiable-claim failure mode TKT-195 exists to eliminate — 30 files of diff is not a checkable bar). |
| 2026-10-04 | **The probe ships with negative controls, and a bar that cannot fail is not a bar.** | While cutting this ticket the probe's first draft **false-passed 2 of 6 injected non-formatting edits** (an appended `var` and a renamed identifier), because it accepted any file whose import spec *set* was unchanged — which is true of almost every file. It was caught only because controls were run. Fixed by localising the difference inside the import decl. Had that draft been written into an AC unchecked, this ticket would have shipped a bar that rubber-stamps exactly the edits it exists to forbid. All 6 controls plus a 7th (zero files → `NO-FILES` exit 2, never a vacuous pass) are recorded in Verification, and Plan step 2 requires running them before the bar is trusted. | **Ship the probe with a happy-path test only** (rejected: the false-pass above is invisible without controls); **assert on the probe's exit code** (rejected: measured — `xargs` remaps a failing child's exit 1 to **123**, so the bar must assert on the printed `RESULT:` line, not the code); **`for f in $files` loops** (rejected: zsh does not word-split unquoted variables, so such a bar silently probes **zero** files and reports a green — the vacuous-pass trap in shell form). |
| 2026-10-04 | **Comment text MAY change and is disclosed per site (AC6); only code is guaranteed unchanged.** | Go's doc-comment printer rewrites comment text as part of formatting (list indentation, `` `` ``/`''` quote conversion). A "no comment change" AC would be unpassable while `gofmt -l` must be empty — the same unpassable-AC trap as the `git diff -w` bar. Since comments are not behaviour, the honest guarantee is: **code tokens outside import decls are byte-identical** (AC4, machine-checked) and **comment rewrites are enumerated and decided per site** (AC6, disclosed). Refusing to disclose, or silently accepting, would leave a reader unable to tell a doc improvement from an accidental corruption. | **Forbid all comment changes** (rejected: unpassable — gofmt makes these changes itself, so forbidding them means forbidding `gofmt -l` from being clean); **allow comment changes silently** (rejected: the `` `tenantId ?? ”` `` corruption in AC7 is exactly what silence hides — a comment that now misstates the code it documents); **patch the doc-comment printer's output back after gofmt** (rejected: re-listing the file under `gofmt -l`, i.e. it breaks AC1 to satisfy a cosmetic preference). |
| 2026-10-04 | **AC8 asserts the gate passes stage 1 — never that it exits 0 end-to-end.** | Stages 2–3 remain codegen-blocked in a pristine worktree (measured: `make proto` fails with `stat ../../proto: no such file or directory`, so `go vet` there reports `no required module provides package …/pb/…`). That gap is TKT-191 follow-ups 3+4. An AC requiring a green gate would be satisfiable only by another ticket, which AC standard rule 3 forbids. Stage 1 passing is this ticket's whole contribution and is fully checkable: the log shows `stage 2/5` and no `unformatted files:` line. | **AC = full gate exits 0** (rejected: cross-ticket dependency by construction, and it would stay red for reasons outside this lane); **drop the gate AC entirely** (rejected: the stage-1 regression is the deliverable's whole point — a future edit that reintroduces an unformatted file must fail here); **AC = the gate's stage 1 subcommand only** (rejected: that is AC1 restated through a shell wrapper and would not catch a change to the script's own stage ordering). |
| 2026-10-04 | **One ticket, one lane; `internal/db/db_test.go` goes to database-lead as a named handoff, not as a child ticket.** | "One ticket = one lane, one close bar" holds: this is a single mechanical sweep with a single close bar (stage 1 green, code unchanged). The db subset is **one file** of 30, needing the identical `gofmt -w` invocation and producing no independently gateable outcome, so a child ticket would add a ticket and a second close cycle for one `gofmt -w`. TKT-195:122 named database-lead as co-owner of that subset, and this preserves that split as an explicit, recorded handoff with a named owner — which is where AC standard rule 3 requires coordination to live. | **A `TKT-212a` child for `internal/db`** (rejected: one file, no independent close bar, second ceremony for one `gofmt -w`); **backend-dev formats all 30 including the db file** (rejected: TKT-195:122 assigned that subset to database-lead, and editing another lane's db test without its owner risks colliding with the db lane's in-flight work); **drop the db file from scope** (rejected: AC1 would then be unpassable — `gofmt -l` does not care who owns a file). |
| 2026-10-04 | **AC1/AC2/AC3/AC9 run in the main checkout; AC1 is scoped to `git ls-files '*.go'`.** | Measured at cut time: the main working tree's `gofmt -l` lists **31** files — the 30 plus untracked `internal/openbao/doc.go`, another lane's in-flight file. A whole-tree `gofmt -l`-must-be-empty AC would therefore be unpassable for a reason this ticket does not own. Scoping to `git ls-files '*.go'` measures exactly the committed set (30 before, 0 after) and is immune to untracked neighbours. Conversely the build/vet/test bars must run where the gitignored codegen exists, which is the main checkout and not a pristine worktree (Prerequisites). | **`gofmt -l .` whole-tree** (rejected: permanently red on another lane's untracked file); **stage 1 of the gate as the AC1 bar** (rejected: needs the full toolchain chain to reach stage 1's neighbour stages and is slower for a check that is one `gofmt` call); **format the untracked `doc.go` too** (rejected: it is another lane's in-flight work — the exact capture hazard TKT-195 names as its top risk). |
| 2026-10-04 | **Type `patch`.** | The deliverable is a mechanical, non-behavioural repair to committed state with no new capability and no design content — `patch` in the template's vocabulary. TKT-203 (`patch`, decision-log integrity sweep) and TKT-206a-style hygiene work set the precedent for corpus-hygiene edits. | **`bugfix`** (rejected: nothing computes a wrong answer; `bugfix` in this corpus is TKT-195/TKT-211/TKT-194-class defect repair with a failure a caller could observe, and this has no observable failure beyond a red gate line); **`refactor`** (rejected: `refactor` in this corpus means structural reshaping, e.g. TKT-048/TKT-056-style layout work; no structure changes here); **`chore`** (rejected: not in the template's Type vocabulary). |

## Acceptance criteria

<!-- Bars below are measured-at-cut-time baselines, reproduced verbatim from
     Verification. Baseline for AC1 is 30 listed files; after this ticket, 0. -->

- [ ] **AC1 — gofmt clean over the committed Go set.** Bar: `cd apps/core && git ls-files '*.go' | xargs gofmt -l` → prints **nothing** (currently prints 30 lines). Tracked-files scope is deliberate: the whole-tree form also lists another lane's untracked `internal/openbao/doc.go`.
- [ ] **AC2 — build.** Bar: `cd apps/core && go build ./... ; echo "exit=$?"` → no output and `exit=0`. Must run in a tree with the gitignored codegen present (Prerequisites).
- [ ] **AC3 — vet (house QA gate).** Bar: `cd apps/core && go vet ./... ; echo "exit=$?"` → `exit=0`. Run by `backend-qa` as the static-analysis step; QA gates the commit.
- [ ] **AC4 — no code changed (the whitespace-only bar).** Bar: from the repo root, **before committing**, `git diff --name-only -- apps/core | xargs scripts/gofmt-probe/fmtprobe` → the output contains **zero** `FAIL` lines and ends with `RESULT: FORMATTING-ONLY …`. Assert on the `RESULT:` text, not the exit code (`xargs` remaps a child's exit 1 to 123). The probe is the artifact this ticket lands at `scripts/gofmt-probe/main.go` (Scope, Plan step 3), outside `apps/core` so it is invisible to AC1's `gofmt -l` and to AC2's `go build`; it must reproduce the control results recorded in Verification before its verdict is trusted.
- [ ] **AC5 — no import added or removed.** Bar: the same probe run reports no `import spec SET changed` line for any of the 30 files, and its `IMPORT-ORDER` lines are exactly `internal/models/bootstrap_registry_bun.go` and `internal/models/tenants_bun.go`. Paste the `SUMMARY` line.
- [ ] **AC6 — every comment-text rewrite disclosed.** Bar: the probe's reported `comment-text-changed=N` equals the number of rows in the per-file disclosure table pasted into Verification (measured baseline `N=7`), and each listed file has its `git diff` hunk pasted there. Both counts pasted.
- [ ] **AC7 — the godoc-quote sites are reworded, not corrupted.** Bar: `cd apps/core && git grep -n 'tenantId ??' -- internal/server | grep -c '”'` → prints **0**. The two sites must not be left as `` `tenantId ?? ”` ``, and they must not be reverted either — reverting re-lists both files under AC1; the comment is reworded (e.g. the snippet moved into an indented code block, which the doc-comment printer leaves alone).
- [ ] **AC8 — the gate passes stage 1.** Bar: `bash scripts/gate-pristine.sh 2>&1 | tee /tmp/t212-gate.log >/dev/null; grep -q 'unformatted files:' /tmp/t212-gate.log && echo STAGE-1-FAILED || { grep -q 'stage 2/5 go vet' /tmp/t212-gate.log && echo STAGE-1-PASSED || echo STAGE-1-UNKNOWN; }` → prints `STAGE-1-PASSED`. Does **not** require exit 0: stages 2–3 stay codegen-blocked in a pristine worktree (TKT-191 f/u 3+4).
- [ ] **AC9 — the Go suite still passes on the swept tree.** Bar: `pnpm nx run core:test ; echo "exit=$?"` → `exit=0`. This is the only real regression guard for a 30-file edit, and it runs `apps/core/scripts/test.sh`, which provisions its own hermetic venue. Run by `backend-testing`, not by the author of the sweep.

## Verification

**Nothing here is AC evidence.** This is the baseline measurement taken while cutting the ticket (2026-10-04) plus the validation record for the AC4–AC7 probe. Every AC above is unchecked.

**Baseline (cut time, `HEAD f3eff015`).** `apps/core` verified byte-identical between `6dbe0143` and `f3eff015` (`git diff --stat 6dbe0143 HEAD -- apps/core` → empty), so the brief's 30-file figure carries unchanged. Measured on a pristine `git archive HEAD apps/core` export (not the dirty working tree):

```
$ cd apps/core && gofmt -l . | wc -l
30
```

List: `cmd/admin/b1_test.go`, `cmd/core/main.go`, `internal/authz/{authz_test,b1_bootstrap,b1_bootstrap_test,bootstrap,doc,membership_test,tenant_identity_email_integration_test}.go`, `internal/config/config.go`, `internal/db/db_test.go`, `internal/models/{bootstrap_registry_bun,invitation_bun,membership_test,platform_audit,tenants_bun}.go`, `internal/openbao/{email_encrypt,signal_assertion}.go`, `internal/provision/provisioner_test.go`, `internal/resilience/{backoff,backoff_test,breaker,breaker_test,combine_test,doc}.go`, `internal/server/{enrollment_wiring,enrollment_wiring_channel_test,middleware,middleware_test,tenant_channel_wire}.go`.

**File-scope proof (why this sweep cannot capture another lane's work).** None of the 30 is dirty in the main working tree at cut time:

```
$ comm -12 <(gofmt -l list, prefixed apps/core/) <(git status --porcelain=v1 -- apps/core)
(empty)
```

**Full-sweep dry run** on a pristine copy: after `gofmt -w .`, `gofmt -l .` → `0`; re-running `gofmt -w .` changes nothing (idempotent); 30 files changed; all 7 probes OK/IMPORT-ORDER, 0 FAIL.

**Why `git diff -w` is not the bar (measured):**

```
$ gofmt -w . && git diff --no-index -w --stat <orig> <formatted>
 cmd/admin/b1_test.go               | 3 ++-
 cmd/core/main.go                   | 2 --
 internal/db/db_test.go             | 4 +++-
 internal/models/bootstrap_registry_bun.go | 2 +-
 internal/models/tenants_bun.go     | 2 +-
 internal/openbao/email_encrypt.go  | 2 --
 internal/server/enrollment_wiring.go | 2 +-
 internal/server/enrollment_wiring_channel_test.go | 2 +-
 internal/server/tenant_channel_wire.go | 2 +-
 9 files changed, 10 insertions(+), 11 deletions(-)
```

**The comment-rewrite disclosure (baseline for AC6 — 7 files):**

| File | What gofmt's doc-comment printer does |
| ---- | ------------------------------------- |
| `internal/authz/doc.go` | numbered-list indent `//   1.` → `//  1.`, continuation lines re-indented |
| `internal/server/middleware.go` | doc-list indent `//   (a)` → tab-indented `//\t(a)` |
| `internal/server/tenant_channel_wire.go` | stray bare `//` line before a doc comment dropped |
| `internal/models/bootstrap_registry_bun.go` | import sort + struct-tag realignment (`JTI string` → `JTI  string`, all 8 fields) |
| `internal/models/tenants_bun.go` | import sort only |
| `internal/server/enrollment_wiring.go` | **`` `tenantId ?? ''` `` → `` `tenantId ?? ”` ``** (godoc quote conversion) — AC7 |
| `internal/server/enrollment_wiring_channel_test.go` | **same quote conversion** — AC7 |

**Codegen constraint (measured, drives Prerequisites):**

```
$ cd apps/core && make proto        # == nx core:proto-generate
Failure: stat ../../proto: no such file or directory
$ go build ./...
internal/server/auth_grpc.go:11:2: no required module provides package
  github.com/csprng/core/internal/grpc/pb/csprng/auth/v1
$ ls apps/core/internal/grpc/pb      # main checkout: csprng/ grpc/ — present
```

**Probe validation record.** The probe lands at `scripts/gofmt-probe/main.go` (Scope, Plan step 3) and must reproduce every result below before its verdict is trusted — a bar that has not been shown to fail is not a bar. It compares each file against `git show HEAD:<path>`: it tokenizes both revisions (`go/scanner`, comments optional), localises tokens inside top-level import decls (`go/parser` with `ImportsOnly`), and hard-fails when the import spec **set** changes or when any token **outside** the import decls changes. Negative controls, all confirmed **FAIL** (`RESULT: NOT-FORMATTING-ONLY`): appended `var`; renamed identifier (`mustContain` → `mustContainX`); edited string literal; edited numeric literal (`time.Second` → `time.Millisecond`); added import (`"os"`). Confirmed non-vacuous: zero files → `NO-FILES`, exit 2. Positive control: the real 30-file sweep → `SUMMARY files=30 ok-or-import-order=28 import-order=2 comment-text-changed=7 FAIL=0`. Toolchain: Go 1.27.1 — note `go/scanner`'s `Mode` now carries only `ScanComments`, so a port to an older Go must pass all seven controls again. This probe's **first draft false-passed the appended-`var` and renamed-identifier controls** (an unchanged import set was accepted as sufficient) and was fixed to localise the difference inside the import decl; that is recorded in the decision log because it is the exact false-green class this corpus exists to eliminate.

## Risks / open questions

- **gofmt re-aligns comments and struct tags, and its doc-comment printer rewrites comment text.** Every file's diff must be reviewed as formatting-only; a reviewer's eye is the only backstop for "this comment rewrite is acceptable", which is why AC6 requires a per-file pasted hunk rather than a summary count. `internal/models/bootstrap_registry_bun.go` is the densest case: 8 struct fields realign at once, which reads like a data-model change in a `git diff` and is not.
- **Two files document a code literal that gofmt corrupts** (`` `tenantId ?? ''` `` → `` `tenantId ?? ”` ``). Accepting gofmt's output leaves a comment that misstates the code it documents; reverting the hunk re-lists the file under AC1. AC7 resolves it by rewording, and the reworded form must be re-proven gofmt-clean.
- **A vacuous pass is the live risk on AC4/AC5/AC6.** Three ways in, all measured: running the probe after the commit (baseline already formatted); `for f in $files` under zsh (zero files probed); asserting the probe's exit code through `xargs` (a failure surfaces as 123). Plan step 2's negative controls are the guard; do not skip them.
- **`gofmt` version skew.** Measured with Go 1.27.1. A different toolchain version can produce a different canonical form (the doc-comment printer changed across Go releases), which would change the AC4/AC6 baselines. The toolchain is recorded per run in Verification; a version bump may legitimately require re-measuring, not force-editing files.
- **The gate will still exit non-zero after this ticket** in a pristine worktree, because stages 2–3 need codegen that `git worktree` cannot produce (measured above). That is TKT-191 f/u 3+4, and AC8 is scoped so this ticket cannot be blamed for it — but a reader who runs the gate and sees a later-stage failure should be pointed at that ticket, not here.
- **Untracked-file drift.** `gofmt -l` over the whole working tree stays non-empty while another lane's untracked `internal/openbao/doc.go` is in flight, and any new untracked Go file added by another lane during this work repeats the situation. AC1 is therefore scoped to `git ls-files`; do not "fix" AC1 by widening it.
- **Concurrent edits to the same 30 files.** They are clean today, but another lane could start editing one mid-sweep. If any of the 30 becomes dirty in another lane's tree before the commit, stop and record it rather than staging a file that carries foreign changes.
- **Open question for the DRI:** the Priority row above is the one place this ticket departs from the P4 suggested at cut time. If the product DRI reads the red stage-1 gate as a structural gate worth P4, the change is a dated decision-log row naming P5 plus a header retype in the same commit (README rule), not a silent edit.
