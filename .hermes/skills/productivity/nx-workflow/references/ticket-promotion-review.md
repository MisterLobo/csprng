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

**Implementation already landed under a draft ticket.** When a ticket is still `draft` but
implementation commits already exist under its `Refs:` footer (e.g. the slice was built
before promotion was run), the loop does NOT treat those commits as "deliverable absent" —
it verifies them against the ACs and grades them. A bar that is red because the code is
wrong is a real blocker, not a "deliverable absent" one, and the fix pass must land against
the existing implementation rather than greenfield. Record each landed commit SHA in the
Audit section during the fix pass so the next loop has a baseline.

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

10. **Contract drift (implementation bypasses the established client).** A component
   hand-rolls `fetch` instead of consuming the established API client module (e.g.
   `querySlots`/`createBooking` from `api.ts`), producing a local response type whose
   field casing (snake_case) disagrees with the client's types (camelCase). The AC bars
   pass because the component renders, but the consumed contract ≠ compiled source — a
   real blocker even when tests are green. Verify: grep the component for imports from the
   established client module; if it imports only types (not functions), it is bypassing
   the client and re-implementing transport.

11. **Client-fabricated value (server-authority violation).** A component invents a value
   the server should own (e.g. `new Date(Date.now() + 15*60*1000)` for a hold expiry)
   instead of consuming a server-issued field. The AC bar passes because the UI renders
   a countdown, but the value is client-authoritative, violating the ticket's stated
   decision. Verify: grep for `Date.now()` arithmetic in expiry/countdown logic; check
   whether the consumed type carries the corresponding server field (e.g. `expires_at`).
   If the field is absent from the type, that is a contract gap, not a feature.

12. **Stub passes mechanical bars ("prod not stubs").** A ticket is closed as `done`
   with all ACs ticked, but the shipped code is a UI shell with no real logic or API
   calls — hardcoded data, no fetch, comments saying "stubbed"/"unwired". The AC bars
   (grep/existence/render-based) pass on the stub. Verify: read the shipped file; if it
   contains "stubbed", "unwired", "TODO", or hardcoded sample data with no fetch call,
   the ACs are vacuous regardless of test green. This is a class-level pitfall: mechanical
   bars + a stub = a false `done`.

A HOLD verdict with five of six bars ungreenable-by-construction is a correct review: the
ticket is not promotable because promoting would dispatch a lane whose close bar is a
lottery, not because work is missing.

## 2a. Red at HEAD is not the same as unpromotable

A draft ticket's AC bars are expected to be RED at HEAD — no implementation exists yet.
The promotion gate verifies that bars are **sound and checkable**, not that deliverables
pre-exist. A technical lane that reports HOLD solely because AC1–AC5 are red (deliverable
absent) has conflated "work not done" with "ticket not promotable." Override such a HOLD
when: (a) every bar is executable as written, (b) no bar is vacuous by construction,
and (c) the only red bars are "deliverable absent at HEAD." Record the override as a dated
decision row in the ticket's decision log, naming the technical lane's blockers and why they
were overridden. The one bar that IS a hard stop for promotion is a dependency on an
unaccepted ADR (user-owned) — that is a genuine blocker, not a "deliverable absent" one.

## 2b. Grade the ticket's implementation details (quality, not presence)

Structural presence is the floor, not the bar (user directive 2026-10-15). The review lanes
grade whether the ticket's `## Implementation details` section is _sufficient_: the event
names, message shapes, struct layouts, protocol variants and seam boundaries it commits to
must let an implementer build without inventing contract decisions, and every stated boundary
must be true of the current tree — grep it. Two failure classes to report as blockers:

1. **Detail drift from the ticket's own ACs.** The ACs pin one shape and the implementation
   details describe another, or the details are silent where an AC is specific. A detail the
   ticket does not fix is free to drift from the ACs that will grade it.
2. **Boundary asserted, not stated.** A Scope that names a dependency ticket without saying
   which half of the interface this ticket drives — the defect that left TKT-207c's media
   plane unbuilt under 16 green ACs.

The mechanical gate (`gate-ticket-scope-clarity.mjs`) proves only that the section exists and
is non-placeholder; it never substitutes for this grading. A structurally clean ticket with
vague or wrong impl details still fails review.

**Scale (user directive 2026-10-15):** grade impl-detail quality on the standard scale
`A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`.
**B− is the lowest acceptable grade** — B− and above accept the ticket and it may be promoted;
anything below B− is **REJECTED / request-changes**, and the ticket does not pass the loop.
**The reviewer must audit the resulting grade (user directive 2026-10-15).** The verdict
carries the grade, the per-criterion findings that set it — each with the executed evidence
behind it — and enough of the audit trail that a reader can reconstruct why the grade is what
it is and challenge it. A bare letter with no basis is not a grade; the grade is a finding
like any other and is only as strong as the evidence recorded with it.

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

**Verdicts must be recorded in the repo, not just in the Hermes cache transcript.** A review that lands only in a cache transcript is untraceable — the next session cannot find it. At minimum, append the verdict (HOLD/PROMOTE, numbered blockers, fix list, grade) to the ticket's decision log as dated rows. If the review also warrants a session section, append that too (section 6b rules apply).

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
