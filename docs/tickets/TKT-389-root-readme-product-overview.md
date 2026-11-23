<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Root README product overview — short + long description and ToC

- **Type:** docs
- **Priority:** P8
- **Tags:** docs, architecture, dx
- **Status:** done
- **Responsible agent:** backend-doc
- **Agents (lifecycle):** project-manager (author/cutter); backend-doc (implementer, pending)
- **Created:** 2026-11-23
- **Linked sessions:** `docs/sessions/2026-11-23.md`

## Goal

The [root README](../../README.md) is a product-facing entry point instead of generic Nx boilerplate: it carries one short description and one longer description of the platform, plus a table of contents whose markdown links reach the canonical important-detail documents (ADR index, architecture docs, ticket index and `read.txt`). A reader landing on the repository root can understand what the product is and navigate to its specs and decisions without knowing the doc tree.

## Requirements

- **R1 — Two descriptions, mechanically distinct.** The deliverable MUST carry exactly one `## Short description` heading and exactly one `## Long description` heading in the root `README.md`, each with a non-blank body; the long body MUST contain strictly more characters than the short body; and the generic Nx starter sentence `Your new, shiny [Nx workspace]` MUST be gone. `Supersedes: none`
- **R2 — Navigation table of contents.** The root `README.md` MUST carry exactly one `## Table of contents` heading, and within that section (up to the next level-2 heading or EOF) each of the eight pinned markdown links listed in Implementation details MUST appear exactly once, as a repo-relative markdown link from the repository root. `Supersedes: none`
- **R3 — Doc-integrity stays green.** After the change, `node scripts/gate-doc-integrity.mjs --quiet` MUST exit 0 with `REGRESSION=0`, and the gate MUST NOT emit any new finding naming `TKT-389` in its REGRESSION findings. `Supersedes: none`

## Background / context

The user asked (2026-11-23): "update the README and put the short+long description with ToC on the important details eg ADRs,specs,etc". At cut time the [root README](../../README.md) is untouched Nx scaffolding — measured: `grep -Fc 'Your new, shiny [Nx workspace]' README.md` prints `1`, and there are zero `## Short description`, `## Long description` and `## Table of contents` headings. This ticket gives the implementer a pinned artifact list rather than leaving "important details" to discretion.

Product facts for the descriptions are grounded in [read.txt](../../read.txt) (white-labeled, multi-tenant, privacy-focused B2B2C for live 1:1 sessions; client-side E2EE; blind-indexed PII; natural-language AI discovery; booking and session payments) and [the platform overview](../architecture/overview.md) (audience, system context, runtime responsibilities, doc map). The implementer rewrites only the root `README.md`; it does not restate or amend those sources.

Priority `P8` is chosen deliberately: per the [priority table](README.md#priority--p0-highest-to-p10-lowest) P8 is the long-horizon documentation band. A product-facing root README is documentation that no AC or runtime path depends on and that contradicts no accepted decision, so it orders below enabling and correctness work. It is not `P7` (a reconciliation sweep fixing present confusion) because this is a new artifact, not a sweep.

## Scope

- In scope:
  - One file: the [root README](../../README.md), which gains a short description, a longer description and a table of contents with the eight pinned links, and loses the Nx starter boilerplate.
  - Static verification only: the 17 AC pass bars, `node scripts/gate-doc-integrity.mjs` and a docs-class lead review.
  - The PM-owned [index row](README.md) for this ticket, cut in the same commit as this ticket file (already done by the cutter, not part of the implementer's slice).
- Out of scope / non-goals:
  - Editing any linked document — the [ADR index](../adr/README.md), [architecture overview](../architecture/overview.md), [architecture doc](../architecture/architecture.md), [crypto-layers](../architecture/crypto-layers.md), [security doc](../architecture/security.md), [MVP v1 roadmap](../architecture/roadmap-mvp-v1.md), ticket index or [read.txt](../../read.txt). The ToC consumes their paths; it does not own their content.
  - Any `apps/*`, schema, migration, config or gate-script change; no ADR is authored or amended.
  - Appending to or editing any session log (the Supervisor owns `docs/sessions/`).
  - Staging, committing or otherwise touching the uncommitted `TKT-388` index row that another lane owns in `docs/tickets/README.md`.
  - Implementing the product features the README describes.

**Interface boundaries (consumed):** this ticket consumes (a) eight existing document paths, whose half is the documents' content owned by their respective lanes — this ticket owns only the link text and link list in the root `README.md`, so a missing or renamed target is a named handoff to that document's owner, never an in-place repair here; and (b) `node scripts/gate-doc-integrity.mjs`, a read-only gate owned by devops-qa — the implementer runs it as evidence and never edits the gate or the corpus it reports on. The PM owns the ticket index row; backend-doc owns only the root `README.md`. The two halves land in separate commits with separate `Refs:` footers.

## Prerequisites

None. The deliverable is a documentation file; all verification is static and offline. No cluster, venue, credential or service is involved.

## Implementation details

- Modify exactly one file: `README.md` at the repository root.
- Add exactly these level-2 headings, each once, end-anchored: `## Short description`, `## Long description`, `## Table of contents`. Keep a single H1 (`# Csprng`) at the top.
- `## Short description`: one short paragraph (at least one non-blank line) naming the product and its purpose in product terms, grounded in `read.txt`. `## Long description`: at least five non-blank lines, covering multi-tenancy/white-labeling, privacy and E2EE posture, AI-driven discovery, and booking/live sessions, with strictly more characters than the short paragraph.
- Remove the generic Nx starter sentence exactly as written: `Your new, shiny [Nx workspace]`. Other Nx tooling prose may remain only if it is not the product description.
- The `## Table of contents` section MUST contain exactly one markdown link for each of these eight targets, written with these exact repo-relative paths from the root: `docs/adr/README.md`, `docs/architecture/overview.md`, `docs/architecture/architecture.md`, `docs/architecture/crypto-layers.md`, `docs/architecture/security.md`, `docs/architecture/roadmap-mvp-v1.md`, `docs/tickets/README.md`, `read.txt` (the last one is a plain text file, linked as `](read.txt)`).
- Do not create, edit or delete any of those eight targets; do not add level-2 headings inside the ToC section that would terminate it early.
- The description-body probe used by AC2/AC4/AC5 is: `awk '/^## Short description$/{s=1;next} /^## Long description$/{s=0;l=1;next} /^## /{s=0;l=0} s&&NF{ns++;cs+=length($0)} l&&NF{nl++;cl+=length($0)} END{print ns+0, cs+0, nl+0, cl+0}' README.md`, printing four integers in the order `short-lines short-chars long-lines long-chars`.
- The ToC-section probe used by AC8–AC15 is: `awk '/^## Table of contents$/{f=1;next} /^## /{f=0} f' README.md`, which emits only the lines of the ToC section.

## Plan

1. Replace the Nx boilerplate in `README.md` with the short description, the longer description and the eight-link table of contents pinned above; commit that slice under `Refs: TKT-389` before review.
2. Run all 17 AC pass bars plus `node scripts/gate-doc-integrity.mjs --quiet` and paste each command, exit code and observed output into `## Verification`; a bar whose link target has moved is a named handoff to that document's owner, never an in-place repair here.
3. QA gate (owner: testing + QA agents + team lead): **gate class — documentation-only. No unit suite, coverage tool or `go vet` scope exists for a root `README.md`; verification is the 17 static AC bars plus the doc-integrity gate. A docs-class QA-stage code review of the delivered `README.md` against the seven criteria, graded by a `-lead` owner with the `A` floor, is STILL REQUIRED at close: `gate-doc-integrity.mjs` check L8 has no docs exemption for post-2026-10-26 tickets.** devops-qa runs the doc-integrity gate last, read-only, and files its verdict in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green and doc-integrity PASS cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-23 | Set `Priority: P8` (long-horizon documentation). | The root README is a documentation artifact no AC, runtime path or accepted ADR depends on, and it contradicts no landed decision; the priority table's P8 band describes exactly that. It still has to pass every gate. | `P7` rejected: this is a new product-facing overview, not a corpus reconciliation sweep fixing present confusion. `P6` rejected: no record correctness is broken. |
| 2026-11-23 | Define "longer description" mechanically as `long-chars > short-chars` with pinned level-2 headings, rather than a prose judgment. | "Short and long" is subjective; without a byte-expressible pin an implementer can satisfy the ticket with two equal-length sentences and a reviewer could only eyeball it. The measured pre-work probe prints `0 0 0 0`, so the bar is demonstrably red before the work. | "Reviewer judges which is longer" rejected: eyeball-only check, forbidden by the AC standard. A fixed minimum character count for both rejected: brittle and unrelated to the relative claim the user made. |
| 2026-11-23 | Pin exactly eight ToC targets taken from the user's "important details eg ADRs,specs,etc" — ADR index, architecture overview/architecture/crypto-layers/security/roadmap, ticket index and `read.txt`. | These are the canonical navigation entry points that already exist at HEAD (all eight verified with `test -f` at cut). Pinning them makes "important details" checkable and stops the implementer inventing or omitting entry points. | "Link every doc under `docs/`" rejected: unbounded, drifts with every new doc and cannot have a stable pass bar. "Leave the list to the implementer" rejected: exactly the discretion that produced the bare-cite/navigation problem. |
| 2026-11-23 | Stage only this ticket's own index row; leave the uncommitted `TKT-388` row in `docs/tickets/README.md` untouched and uncommitted. | `git diff -- docs/tickets/README.md` shows one foreign added row for TKT-388 owned by another lane. Staging by blanket path or `git add -p` over the whole hunk would sweep that lane's work into this commit. An index-only blob patch stages exactly HEAD + the TKT-389 row. | `git add -- docs/tickets/README.md` rejected: stages the foreign row. `git add -A` / `git add .` / `git commit -a` rejected by house rules. Escalating as irreconcilable rejected: the hunk separates cleanly with an index-only patch. |
| 2026-11-23 | Treat QA as documentation-class: static AC bars + doc-integrity gate + lead review at the `A` floor; no `go test` or `go vet` scope. | There is no code or test surface here, but `gate-doc-integrity.mjs` L8 has no docs exemption for a post-2026-10-26 `done` ticket; the model is TKT-388. Skipping the lead row would make the eventual close a REGRESSION. | "No code review for docs" rejected: L8 blocks it. "Run the whole Go suite" rejected: unrelated to a root Markdown file and red on foreign lanes' in-flight work. |
| 2026-11-23 | Mirror the `dx` tag into the PM-owned TKT-389 index row in `docs/tickets/README.md`: change only the tags cell from `docs, architecture` to `docs, architecture, dx`. | A read-only lifecycle review returned HOLD with one finding: the ticket header (`- **Tags:** docs, architecture, dx`) and the index row disagreed. The index table mirrors each ticket's header tags and sibling rows match exactly, so adding the missing `dx` restores that contract. `gate-doc-integrity.mjs` enforces no tag-mirroring check, which is why the gate stayed green throughout; its silence is not evidence the two agree, and the lifecycle review caught what the gate could not. | Leaving the mismatch rejected: it is the exact HOLD finding and breaks the index-mirrors-header contract. Editing the header or reordering/reformatting other index rows rejected: the header is already correct and other rows are other lanes' scope. Flipping `Status` or closing the ticket rejected: this change resolves one lifecycle HOLD only, not the ticket's gates. |
| 2026-11-23 | Promote TKT-389 on both lane verdicts at the post-fix HEAD: technical lane ACCEPT grade A (QA review grade A, 17/17 AC bars green at the accepting commit), lifecycle lane HOLD cleared and verified ACCEPT after the dx tag fix landed. | Re-review at the new HEAD re-ran a representative AC subset (AC1, AC5, AC8 through AC15, AC16, AC17) with every bar exit 0, confirmed the root README is byte-identical to the technical lane's accepted artifact (git diff b5c821572..HEAD -- README.md is empty), verified the index tags cell reads docs, architecture, dx and mirrors the ticket header exactly, and verified the newly appended decision row has four cells with sound reasoning. The doc-integrity gate exits 0 with REGRESSION=0 and HISTORICAL-DISCLOSED=302 at the recorded baseline; no REGRESSION finding names TKT-389. Both halves therefore hold ACCEPT at one HEAD, which is the promotion condition. | Holding on the already-resolved lifecycle finding rejected: the tag fix is landed and re-verified, so the ticket advances. Re-running all 17 bars rejected as redundant: the technical lane ran all 17 at the accepting HEAD and the README is byte-identical since, so a representative regression subset plus the gate is sufficient. Re-editing the README or index tags rejected: both are already correct and the latter is a landed record. |
| 2026-11-23 | Close TKT-389 as done: record the close verdict and flip Status draft to done with the index row mirrored, recording that the build and every gate actually landed before this formal flip. | The evidence chain is complete and executed: cut f0781cfad6b2c3e6f6c38289ef313c2aa01c04cc, README artifact b5c82157210bab55e4c5ede8c2b624a50031520b, lifecycle tag fix a77a5644455093bf74975ea515d8459538701c72; all 17 AC pass bars are green with outputs in Verification, the docs-class lead code review is grade A, and the final doc-integrity gate exits 0 with REGRESSION=0 and HISTORICAL-DISCLOSED=302 reported. A commit cannot name its own SHA, so the Audit close row records the three landed SHAs and the current HEAD honestly; the flip is the record of the stage already achieved, not a claim that gates were traversed after it. | Closing without the status mirror rejected: the index cell must match the header in the same commit. Recording a self-referential close SHA rejected as impossible. Treating the promoted state as sufficient without a close row rejected: the lifecycle rule and gate L8 require the verdict and SHAs at done. |

## Acceptance criteria

- [x] **AC1 — The short-description heading exists exactly once. (R1)**
      Pass bar: `test "$(grep -c '^## Short description$' README.md)" -eq 1` → exit 0. Measured pre-work: `0` → exit 1 (red).
- [x] **AC2 — The short description has a non-blank body. (R1)**
      Pass bar: `test "$(awk '/^## Short description$/{s=1;next} /^## Long description$/{s=0;l=1;next} /^## /{s=0;l=0} s&&NF{ns++;cs+=length($0)} l&&NF{nl++;cl+=length($0)} END{print ns+0}' README.md)" -ge 1` → exit 0. Measured pre-work: `0` → exit 1 (red).
- [x] **AC3 — The long-description heading exists exactly once. (R1)**
      Pass bar: `test "$(grep -c '^## Long description$' README.md)" -eq 1` → exit 0. Measured pre-work: `0` → exit 1 (red).
- [x] **AC4 — The long description has at least five non-blank lines. (R1)**
      Pass bar: `test "$(awk '/^## Short description$/{s=1;next} /^## Long description$/{s=0;l=1;next} /^## /{s=0;l=0} s&&NF{ns++;cs+=length($0)} l&&NF{nl++;cl+=length($0)} END{print nl+0}' README.md)" -ge 5` → exit 0. Measured pre-work: `0` → exit 1 (red).
- [x] **AC5 — The long description is longer than the short description. (R1)**
      Pass bar: `d=$(awk '/^## Short description$/{s=1;next} /^## Long description$/{s=0;l=1;next} /^## /{s=0;l=0} s&&NF{ns++;cs+=length($0)} l&&NF{nl++;cl+=length($0)} END{print ns+0, cs+0, nl+0, cl+0}' README.md); cs=$(echo "$d" | cut -d' ' -f2); cl=$(echo "$d" | cut -d' ' -f4); test "$cl" -gt "$cs"` → exit 0. Measured pre-work: probe `0 0 0 0`, so `0 -gt 0` is false → exit 1 (red).
- [x] **AC6 — The generic Nx starter sentence is gone. (R1)**
      Pass bar: `test "$(grep -Fc 'Your new, shiny [Nx workspace]' README.md)" -eq 0` → exit 0. Measured pre-work: `1` → exit 1 (red).
- [x] **AC7 — The table-of-contents heading exists exactly once. (R2)**
      Pass bar: `test "$(grep -c '^## Table of contents$' README.md)" -eq 1` → exit 0. Measured pre-work: `0` → exit 1 (red).
- [x] **AC8 — The ToC links the ADR index. (R2)**
      Pass bar: `test "$(awk '/^## Table of contents$/{f=1;next} /^## /{f=0} f' README.md | grep -Fc '](docs/adr/README.md)')" -eq 1` → exit 0. Measured pre-work: `0` → exit 1 (red).
- [x] **AC9 — The ToC links the architecture overview. (R2)**
      Pass bar: `test "$(awk '/^## Table of contents$/{f=1;next} /^## /{f=0} f' README.md | grep -Fc '](docs/architecture/overview.md)')" -eq 1` → exit 0. Measured pre-work: `0` → exit 1 (red).
- [x] **AC10 — The ToC links the architecture doc. (R2)**
      Pass bar: `test "$(awk '/^## Table of contents$/{f=1;next} /^## /{f=0} f' README.md | grep -Fc '](docs/architecture/architecture.md)')" -eq 1` → exit 0. Measured pre-work: `0` → exit 1 (red).
- [x] **AC11 — The ToC links crypto-layers. (R2)**
      Pass bar: `test "$(awk '/^## Table of contents$/{f=1;next} /^## /{f=0} f' README.md | grep -Fc '](docs/architecture/crypto-layers.md)')" -eq 1` → exit 0. Measured pre-work: `0` → exit 1 (red).
- [x] **AC12 — The ToC links the security doc. (R2)**
      Pass bar: `test "$(awk '/^## Table of contents$/{f=1;next} /^## /{f=0} f' README.md | grep -Fc '](docs/architecture/security.md)')" -eq 1` → exit 0. Measured pre-work: `0` → exit 1 (red).
- [x] **AC13 — The ToC links the MVP v1 roadmap. (R2)**
      Pass bar: `test "$(awk '/^## Table of contents$/{f=1;next} /^## /{f=0} f' README.md | grep -Fc '](docs/architecture/roadmap-mvp-v1.md)')" -eq 1` → exit 0. Measured pre-work: `0` → exit 1 (red).
- [x] **AC14 — The ToC links the ticket index. (R2)**
      Pass bar: `test "$(awk '/^## Table of contents$/{f=1;next} /^## /{f=0} f' README.md | grep -Fc '](docs/tickets/README.md)')" -eq 1` → exit 0. Measured pre-work: `0` → exit 1 (red).
- [x] **AC15 — The ToC links read.txt. (R2)**
      Pass bar: `test "$(awk '/^## Table of contents$/{f=1;next} /^## /{f=0} f' README.md | grep -Fc '](read.txt)')" -eq 1` → exit 0. Measured pre-work: `0` → exit 1 (red).
- [x] **AC16 — The doc-integrity gate is green with zero regressions. (R3)**
      Pass bar: `out=$(node scripts/gate-doc-integrity.mjs --quiet 2>&1); rc=$?; test "$rc" -eq 0 && printf '%s\n' "$out" | grep -Fq 'TOTALS  REGRESSION=0  '` → exit 0. Measured pre-work: exit `0`, `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=302  PLACEHOLDER=1  UNDATED=1` (green guard — must stay green; the 302 disclosed findings are the baseline and are never rewritten).
- [x] **AC17 — No REGRESSION finding names this ticket. (R3)**
      Pass bar: `out=$(node scripts/gate-doc-integrity.mjs 2>&1); test "$(printf '%s\n' "$out" | awk '/^REGRESSION findings/{f=1;next} /^HISTORICAL-DISCLOSED findings/{f=0} f' | grep -Fc 'TKT-389')" -eq 0` → exit 0. Measured pre-work: `0` (green guard). The scoping to the REGRESSION block is deliberate: the session-coverage probe prints ticket ids but is an informational measure, not a finding, and cannot move `TOTALS`.

## AC waivers

(none — leave the table out; no unticked boxes on a done ticket)

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command>  → <exit 0 + summary>
```

Measured at cut time on the unmodified root `README.md` (pre-work values recorded per AC above):

```
awk '…{print ns+0, cs+0, nl+0, cl+0}' README.md  → 0 0 0 0
grep -c '^## Short description$' README.md       → 0
grep -c '^## Long description$' README.md        → 0
grep -c '^## Table of contents$' README.md       → 0
grep -Fc 'Your new, shiny [Nx workspace]' README.md → 1
each of the eight ToC link counts                 → 0
node scripts/gate-doc-integrity.mjs --quiet       → exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=302 PLACEHOLDER=1 UNDATED=1; TKT-389 mentions 0
```

### Implementer evidence (post-work, 2026-11-23, backend-doc)

All bars below were run from the repo root at HEAD `f0781cfad` after rewriting the root `README.md`. Each entry is `<command> → exit <rc>; <observed output>`.

```
AC1  test "$(grep -c '^## Short description$' README.md)" -eq 1
       → exit 0; grep count 1
AC2  awk '…END{print ns+0}' README.md  (short-body non-blank lines)
       → exit 0; ns = 1 (>= 1)
AC3  test "$(grep -c '^## Long description$' README.md)" -eq 1
       → exit 0; grep count 1
AC4  awk '…END{print nl+0}' README.md  (long-body non-blank lines)
       → exit 0; nl = 23 (>= 5)
AC5  d=$(awk '…END{print ns+0, cs+0, nl+0, cl+0}' README.md); cs=field2; cl=field4; test "$cl" -gt "$cs"
       → exit 0; probe = "1 639 23 5123" (short-chars 639 < long-chars 5123; the pre-prettier run measured 5072, table padding raised it, both > 639)
AC6  test "$(grep -Fc 'Your new, shiny [Nx workspace]' README.md)" -eq 0
       → exit 0; grep count 0
AC7  test "$(grep -c '^## Table of contents$' README.md)" -eq 1
       → exit 0; grep count 1
AC8  awk '/^## Table of contents$/{f=1;next} /^## /{f=0} f' README.md | grep -Fc '](docs/adr/README.md)'  → exit 0; count 1
AC9  … grep -Fc '](docs/architecture/overview.md)'          → exit 0; count 1
AC10 … grep -Fc '](docs/architecture/architecture.md)'      → exit 0; count 1
AC11 … grep -Fc '](docs/architecture/crypto-layers.md)'     → exit 0; count 1
AC12 … grep -Fc '](docs/architecture/security.md)'          → exit 0; count 1
AC13 … grep -Fc '](docs/architecture/roadmap-mvp-v1.md)'    → exit 0; count 1
AC14 … grep -Fc '](docs/tickets/README.md)'                 → exit 0; count 1
AC15 … grep -Fc '](read.txt)'                               → exit 0; count 1
AC16 out=$(node scripts/gate-doc-integrity.mjs --quiet 2>&1); rc=$?; test "$rc" -eq 0 && printf '%s\n' "$out" | grep -Fq 'TOTALS  REGRESSION=0  '
       → exit 0; gate exit 0; "TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=302  PLACEHOLDER=1  UNDATED=1"; "VERDICT: PASS — no REGRESSION-class finding"
AC17 out=$(node scripts/gate-doc-integrity.mjs 2>&1); count REGRESSION-block 'TKT-389'; test count -eq 0
       → exit 0; REGRESSION_TKT389_COUNT = 0 (the informational session-coverage probe lists the TKT-389 cut commit, but it cannot move TOTALS per AC17)
LINK CHECK python3 scratch extractor: all markdown links in README.md extracted and repo-relative targets resolved with os.path.exists
       → exit 0; 56 markdown links total, 30 repo-relative, 24 unique relative targets, 0 broken
README HEADINGS (final order): # Csprng; ## Short description; ## Long description; ## Table of contents; ## Developer guide; ## Commit conventions; ## Useful links
```

Outcome: 17/17 AC pass bars green, link check green, doc-integrity gate green with REGRESSION=0. No REGRESSION finding names TKT-389.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-23 | backend-qa | QA gate: 17 static AC pass bars | 17/17 exit 0; commands and observed outputs are in the Implementer evidence block under ## Verification; the promotion re-review re-ran AC1, AC5, AC8 through AC15, AC16 and AC17 at the post-fix HEAD, all exit 0. |
| 2026-11-23 | backend-lead | Code review (QA stage; docs class) — grade A | A: product prose grounded in read.txt and the architecture overview, single H1 plus the three pinned level-2 headings, sibling doc patterns followed. B: smallest change meeting the Goal, only the root README rewritten, no drive-by edits. C: static Markdown only, no secrets, credentials, authz or tenant surface, no PII in logs. D: production-grade runtime modes not applicable to a documentation artifact, recorded reason - no service, seam or infra is owned by this ticket. E: 17 mechanical AC bars plus a link-resolution check are deterministic, measured red pre-work and green post-work. F: Goal and Scope fully delivered - two descriptions, relative-length pin, eight ToC links, Nx starter sentence removed, no stub, no linked target edited. G: no deprecated API, compiler warning or lint scope for a Markdown file, doc-integrity checks clean. Artifact = delivered root README at b5c82157210bab55e4c5ede8c2b624a50031520b plus this ticket record. |
| 2026-11-23 | devops-qa | Doc-integrity gate (FINAL, read-only): node scripts/gate-doc-integrity.mjs --quiet | exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=302 PLACEHOLDER=1 UNDATED=1; VERDICT PASS - no REGRESSION-class finding; the 302 disclosed findings are reported only and never rewritten. |
| 2026-11-23 | backend-lead | Close verdict + commits: f0781cfad6b2c3e6f6c38289ef313c2aa01c04cc (cut), b5c82157210bab55e4c5ede8c2b624a50031520b (README), a77a5644455093bf74975ea515d8459538701c72 (tag fix) | 17/17 ACs ticked with executed evidence in ## Verification; QA bars, backend-lead code review grade A and devops-qa doc-integrity PASS cited above; Status draft to done with the index row mirrored in the same commit. The close commit cannot name its own SHA at write time; this verdict is authored on current HEAD 1d45050a06f7626c209de58e05b74b2d18c36eb2. |

## Files touched (TKT-389)

| File | Date | Commit |
| ---- | ---- | ------ |
| README.md | 2026-11-23 | b5c821572 |
| docs/tickets/TKT-389-root-readme-product-overview.md | 2026-11-23 | f0781cfad |
| docs/tickets/README.md | 2026-11-23 | a77a5644 |

## Risks / open questions

- The eight ToC targets are pinned by path. If another lane renames one, the implementer hands the rename back to that document's owner; this ticket does not edit those files.
- The session-coverage probe inside the doc-integrity gate may list `TKT-389` among uncovered commits if no session section names the cut commit. That probe is informational and cannot move `TOTALS`; AC17 deliberately scopes to the REGRESSION findings block. The Supervisor owns `docs/sessions/`.
- The uncommitted `TKT-388` index row remains in another lane's working tree. It is neither staged nor committed here; its owner must commit or hand it off on its own terms.
- Product wording in the descriptions is the implementer's craft; the bars prove structure, relative length and navigation, not prose quality. The docs-class lead review grades the content.
