# Reviewing a ticket for promotion (draft -> open)

The user says "review <ticket> for promotion" / "is this promotable?". This is a request
for a **judgement**, not an instruction to flip a status. This reference is the procedure
for reaching that judgement and for landing the verdict.

## 0. The pre-flight rule (mandatory, before any draft ticket is picked up)

**User directive, standing:** the promotion review-loop in this reference is a PRE-FLIGHT
GATE that runs FIRST whenever a draft ticket is about to be picked up (promoted, dispatched,
or implementation started). No dev lane is dispatched against a draft ticket until this
loop has passed. The bar is not "the ticket looks fine" — the loop executes (section 2).

**The loop, capped at 10 passes:**

1. Run the two read-only review lanes (section 1).
2. Verdict ACCEPT → the ticket may be promoted/opened and dispatched.
3. Verdict HOLD → land the numbered fix set, then re-run the whole loop. That is pass 2.
4. Repeat fix → re-review until ACCEPT.
5. **Maximum 10 passes.** Count every completed review cycle, including the first.
6. **If all 10 passes end in HOLD, the ticket is closed permanently** — status `closed`,
   never reopened, never re-cut under the same number — with the rejection reasoning
   recorded in the ticket's decision log (each pass's blockers, why they were unmeetable)
   and the close mirrored in `docs/tickets/README.md`. A permanently closed ticket needs a
   fresh ticket number if the scope ever returns.

A ticket that burns all 10 passes is not "slow" — it is a scope or close-bar defect the
ticket cannot survive, and holding it open only generates more failing lanes. Close it with
the reasoning and move on.

## 1. Two read-only review lanes, then re-verify

Dispatch exactly two parallel review lanes, both explicitly read-only (no file may be
edited):

- **technical lane** — is every AC satisfiable as written, is the close bar coherent, is
  every Depends/Linked/Agents/References claim true of the current tree?
- **lifecycle lane** — TEMPLATE/README compliance (section set, header order, status
  vocabulary, priority, tags), AC shape, metadata freshness.

Respect the repo's concurrent-lane cap. Brief both lanes with the same background facts,
marked as _claims to verify, not facts to adopt_ — a lane contradicting a brief fact is the
most valuable line in its report.

**Re-verify every load-bearing claim yourself with executed commands.** Subagent reports are
self-reports. The shared blockers get re-run before the verdict is written. The one claim
that cannot be confirmed (e.g. an exit-0 fixture outside the repo) is correctly excluded.

## 2. The core technique: RUN every AC pass bar

A promotion review is not a read-through — every AC's pass bar is executed, and the bar is
judged against what it _claims_, not what it happens to return. The defect taxonomy that
matters (each is a bar that is red or vacuous by construction):

1. **Bar names a file that does not exist.** Plans rename between authoring and landing
   (a script lands as a different extension than the bar names). `ls` the exact path.
2. **Bar uses the wrong CLI form.** A positional argument passed to a flag-only interface,
   or flags the tool does not accept. Run the bar once as written.
3. **Bar demands an outcome no artifact produces.** Sweep every candidate in the corpus
   (e.g. every file in the scanned directory) and count how many exit as the bar requires;
   zero means the bar is unmeetable, not the work incomplete.
4. **Escaped-quote bar — verify the FILE BYTES before calling it red by construction.** A bar
   _reported_ as `grep -n \"token\"` may be an artifact of how the report itself was
   transported (JSON-escaping turns a plain `"` into `\"` in tool output). The controlled
   test "escaped exits 1, unescaped exits 0" proves nothing about the file — it compares two
   commands whose only difference is the shell's own quote handling. Check the bytes first:
   `od -c` the bar's line, or `grep -cF 'grep -n "token"' <file>` vs
   `grep -cF 'grep -n \\\"token\\\"' <file>`. Only if the file literally contains backslash-quote
   is the bar red by construction. Recording this defect without the byte check burns a whole
   review cycle — a fix lane then discovers the premise was false, lands no edit (a
   diff-shaped no-op), and owes a correction row in the ticket AND a correction section in
   the session log. Corollary: any claim about what a file's bytes contain is verified at
   byte level before it is recorded as a blocker.
5. **Vacuous bar iterates an empty list.** A bar scoped to "every landing SHA in the Audit
   section" passes while checking nothing when the Audit holds no SHAs. Check what the bar
   iterates over before trusting its green.
6. **Existence bar ticks while its stated claim is false.** A `test -f` bar ticks while the
   AC's own text claims the file _names_ something (a flag, a fixture) — grep the file for
   the claimed naming and report the mismatch.
7. **Vacuous-green via test-runner regex path args.** A positional path passed to a runner
   is a REGEX: `jest src/app/discovery` matches any spec under that directory, including
   already-committed ones, so the bar is green before any implementer work exists. Scope
   bars to implementer-created FILENAMES, and require POSITIVE assertions — a negative
   assertion passing ("no notice without the flag") proves the wrong thing. A `-t`/`-k`
   filter that selects nothing must exit non-zero, or an absent test passes silently.
8. **Consumed contract mis-pinned.** Read the actual source interface at review time. A
   ticket pinning a field set that disagrees with the compiled module hands the implementer
   a wrong contract; pin the landed code and flag the upstream contradiction in its owner's
   ticket instead of inheriting either number. A serialization shape the wire bar rewards
   wrongly (e.g. `JSON.stringify` of a typed array emitting an object map) is the same class
   of defect one level down.
9. **Grounding falsified by same-day landed code.** A cut-time "no such file exists" claim
   is falsified by any commit landing that day — verify with `git ls-tree -r HEAD -- <path>`
   and check for commits carrying the ticket's own Refs footer. If landed work exists under
   the ticket's refs but no Scope/AC/Audit row covers it, that unrecorded slice is itself a
   blocker.

A HOLD verdict with five of six bars ungreenable-by-construction is a correct review: the
ticket is not promotable because promoting would dispatch a lane whose close bar is a
lottery, not because work is missing.

## 3. Metadata census — every pointer checked against the tree

- **Linked sessions**: the file(s) named vs where the work actually landed. Count the
  ticket's sections in each candidate session file.
- **Agents (lifecycle)**: every "pending" marker vs landed commits for that slice.
- **Depends**: grep the cited file for the decision the line names — a citation of a
  decision the named file does not contain is false of the tree.
- **Audit**: "SHA pending" rows after the work landed; bars scoped to Audit SHAs are
  vacuous until the SHAs are filed.
- **Refs-footer census**: for claims of the form "no commit touches path X", count commits
  carrying the ticket's Refs footer that do touch X. A claim false of the tree is a
  blocker even when its literal bar passes.

## 4. Match the QA gate to the ticket class

A docs/process ticket carrying `go test`/`go vet` bars has the wrong gate class. Check
precedent tickets of the same Type for the gate they used, and whether an exemption
decision row exists. A missing exemption row is itself a finding.

## 5. "Queued for a later landing" rows need an enforcement point

A decision row recording that a change is "queued as an addition to" some other pending
landing — and not landed in this slice — is droppable unless an AC, Scope, Plan, or Risks
line requires it when that landing happens. Grep the ticket for the cap/rule itself; if
only the decision row mentions it, record that as a blocker.

## 6. Verdict shape and the promotion commit

- **HOLD**: numbered blocker list, each with its evidence command and output; the fix list
  ends with "then Status draft -> open plus index mirror in one commit, `Refs: TKT-NNN`" —
  the fix set is what makes the ticket dispatchable, so promotion rides in the same commit
  as the fixes, never a separate one.
- Fix dispatch after a HOLD is deferred to the user's go-ahead (repo precedent).
- The reviewed ticket stays byte-identical through the review — no lane edits it.
- **Pre-settle the rulings before dispatching the fix lane.** Convert the review's own
  re-verified evidence into numbered rulings handed to the fixer — that turns multi-round
  ticket ping-pong into a single pass. Record each ruling as a dated decision row in the
  ticket; mark them settled/adopted rather than leaving them open for relitigation.
- **One fix lane, not two, when the fix set has internal dependencies.** If one AC bar
  references a fixture the same lane also creates, splitting technical and lifecycle fixes
  across parallel lanes creates a path-dependency between them. A coherent fix set is one
  lane's slice.
- **Split along scope-root boundaries rather than reaching for a waiver.** Two single-root
  commits (e.g. runbook+fixture, then ticket+index) need no `Gate-Override`; a multi-root
  stage trips the atomic-commit gate. Name the paths the fix lane must NOT touch —
  supervisor-owned slices awaiting user-approved text, foreign uncommitted work — and tell
  it to write no session section (the supervisor owns that).

## 6b. Shared-tree commit hygiene when appending to a log

Committing an appended log file in a shared working tree is a hazard, not a formality:

- **A whole-file commit sweeps other lanes' uncommitted sections into your SHA.** Diff your
  commit against HEAD before it lands; if foreign hunks rode along, soft-reset, restore
  the file from HEAD, re-append only your section, recommit, then restore their sections
  to the worktree in correct chronological position. The stamp-order gate must stay green
  throughout the recovery.
- **Pre-commit lint-staged/prettier rewrites staged files.** After the hook runs, verify
  pre-existing content is byte-identical (`git show HEAD:<file> | head -N` diff) — a
  formatting pass that reflows an earlier line violates the log's immutability rule. Restore
  any reworded line byte-for-byte, including backtick-only edits.
- **Anchor the append at EOF, never mid-file.** A patch/edit anchored on a sentence that
  sits above the file's last section lands the new section out of stamp order and trips
  `gate-session-stamp-order.mjs` corpus-wide. Before appending, read the file's current last
  stamp: `grep -oE '^## [0-9T:+-]+' docs/sessions/$(date +%F).md | tail -1`. If a section
  lands misordered anyway, repair by moving the block to EOF with a sha256 before/after
  proof for every surrounding region and appending the action line — zero deletions outside
  the move, gate green throughout.

## 7. Recording the review

Supervisor-owned session section, appended when the verdict lands:

- Stamp from the wall clock at write time (`date '+%Y-%m-%dT%H:%M:%S%:z'`), ascending after
  the file's last stamp, same date as the file.
- Shape: Tickets touched / What was delegated / Decisions made (with reasoning) /
  Verification evidence (verbatim gate output) / Follow-ups (numbered fix list).
- Run the stamp gates and the doc-integrity gate BEFORE appending; commit by explicit
  pathspec with the `Refs:` footer; confirm the diff contains only your section (no foreign
  hunks) before staging.
- **Decision-log rationale falsified by landed code is an append-only repair.** A
  "status stays draft because work cannot land yet" row contradicted by a landed commit
  gets a new dated superseding row — never an edit, reorder, or reword of the old one.
  Verify the old rows survived byte-identical by diffing the pre-change range of the file
  against HEAD.
