#!/usr/bin/env node
// gate-atomic-commit.mjs — TKT-219b commit-time enforcement gate.
//
// Owner: devops-ci. Runs from `.husky/pre-commit` (index-decidable checks, in
// `--advisory` mode) and from a message-bearing hook (`commit-msg`, which
// passes the message path as $1) where it is the fail-closed enforcer.
//
// READ-ONLY BY CONSTRUCTION. The only git plumbing it runs is read-only
// (`rev-parse`, `diff --cached`, `diff`, `ls-files`), it opens exactly one
// file for reading (the commit message), and it has no repair flag and no
// repair path. It never touches the index, the working tree, HEAD or any ref
// — which is the point in a tree carrying 111 dirty paths belonging to other
// lanes (TKT-219, measured at filing).
//
// WHICH PHASE ENFORCES WHAT, AND WHY `--advisory` EXISTS
//   `.husky/pre-commit` has no commit message (see below), so it cannot judge
//   whether a documented `Gate-Override: <reason>` waiver applies. When the
//   same gate refused E2/E3 there it refused them FOR GOOD: pre-commit aborts
//   the commit, the message phase never runs, the waiver is never seen, and the
//   only escape left was `--no-verify` — which skips every hook, including
//   commitlint, and leaves no machine record. An enforcement gate whose only
//   escape hatch is skipping the hooks is not enforcing anything.
//   So the fail-closed binding point for E2/E3 is `commit-msg`, the only phase
//   that has the message, and `pre-commit` runs `--advisory`: same findings,
//   same text, exit 0. Judging where the waiver is visible is strictly stronger
//   than judging early and unrecoverably, because it converts an unresolvable
//   block into a documented, greppable exception.
//   Nothing is at stake in the window between the phases: both hooks abort
//   BEFORE the commit object is created, and this gate is read-only — it never
//   writes the index, the tree, HEAD or any ref. Early feedback is still worth
//   having, so pre-commit keeps running the gate and still PRINTS every finding.
//   The default (bare invocation) is unchanged and still fail-closed, so every
//   self-test case and `commit-msg` keep their current verdicts.
//
// EXIT-CODE CONTRACT
//   0  no finding, or an override was accepted (an override is a decision,
//      not a pass), or findings were reported under `--advisory`, OR the gate
//      failed internally — see FAILURE POSTURE
//   1  at least one finding, in the default fail-closed mode
//   2  usage error
//
// FAILURE POSTURE — fail-CLOSED on findings, fail-OPEN on its own error
//   `core.hooksPath` is `.husky/_`, so this hook is a SHARED resource: a
//   crash inside it would block every lane in this repo from committing, and
//   a gate bug becoming a repo-wide outage is worse than the finding it was
//   chasing. An internal error therefore prints a loud banner and exits 0.
//   A crash can never hide a finding, because findings are produced only by
//   a run that completes: the fault seam (`CSPRNG_GATE_FAULT`) sits at the two
//   points where a run could abort and has produced nothing yet. Cases
//   AC6-FAULT-COLLECT-FAIL-OPEN and AC6-FAULT-EVALUATE-FAIL-OPEN prove both
//   halves — the faulted run exits 0 with the banner and emits NO finding
//   line, and the same fixture without the fault exits 1.
//
// WHY THE MESSAGE IS AN EXPLICIT ARGUMENT AND NEVER A DEFAULT
//   git writes `.git/COMMIT_EDITMSG` in `prepare-commit-msg`, which runs
//   AFTER `pre-commit`. Measured on git 2.55.0: during the pre-commit hook
//   that file exists and holds the PREVIOUS commit's message (a repo holding
//   `chore: first`, committing `feat: second`, shows the hook reading
//   `chore: first`). A gate defaulting to that file would judge E1 and E4
//   against the last commit — silently, and in the wrong direction.
//   So there is no default: no `--message` means "no message was made
//   available here", and E1/E4 are reported UNEVALUATED rather than answered
//   from stale bytes.
//
// THE FOUR CHECKS
//   E1 traceability  the message carries a `Refs: TKT-NNN` or `Refs: ADR-NNN`
//                     footer. Needs a message.
//   E2 atomicity     the staged set resolves to at most ONE scope root.
//                     Needs only the index, so it is EVALUATED in every phase;
//                     only `--advisory` decides whether a phase blocks on it.
//   E3 blanket-add   the staged set swept EVERY tracked modification in the
//                     tree while unrelated untracked paths exist — the
//                     `git add -A` / `git commit -a` / `git add .` shape.
//   E4 override      one documented token in the message BODY waives
//                     E1/E2/E3. Needs a message.
//
// NOT A FINDING, REPORTED ONLY
//   Other lanes' dirty paths. 111 dirty paths with 0 staged is this repo's
//   normal concurrent state, so blocking on dirt would wedge the repository
//   permanently. The committing lane is shown what it is NOT sweeping; the
//   dirt itself never changes the exit code.
//
// SCOPE ROOTS — GENERIC ON PURPOSE (measured 2026-10-05)
//   root(p) = TOP                    a repo-root file (AGENTS.md,
//                                    package.json, .prettierignore, ...)
//           = apps/<app>             one deployable is one area
//           = docs/<section>         one document corpus is one area
//           = <first path segment>   everything else
//   COMPANION roots ride along with ONE scope root without counting as a
//   second one: TOP, docs/tickets, docs/sessions. Rationale: AGENTS.md's
//   ticket-first workflow makes a ticket update part of the SAME logical
//   change as the code it records, so `apps/core/x.go` +
//   `docs/tickets/TKT-NNN.md` is the EXPECTED shape, not a batch.
//   Measured over the last 60 commits with this function: 59 pass, 1 is
//   refused (07abb540, which really did span three areas), and a `git add -A`
//   of the tree dirty at filing resolves to 19 scope roots and is refused.
//   No per-lane table exists here on purpose: a table rots, and every lane it
//   fails to name is either blocked wrongly or exempted silently.

import { spawnSync } from 'node:child_process';
import {
  chmodSync,
  closeSync,
  mkdtempSync,
  openSync,
  readFileSync,
  realpathSync,
  rmSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';

const HERE = dirname(fileURLToPath(import.meta.url));
const SELF = fileURLToPath(import.meta.url);

/** Exit codes. See the EXIT-CODE CONTRACT above. */
const EXIT_OK = 0;
const EXIT_FINDING = 1;
const EXIT_USAGE = 2;

/**
 * The advisory-phase flag, exact spelling. `.husky/pre-commit` passes it; every
 * other caller does not. See WHICH PHASE ENFORCES WHAT above for why the
 * message-bearing phase is the fail-closed one.
 */
const ADVISORY_FLAG = '--advisory';

/**
 * The override token, exact spelling. Printed by --help and by every
 * refusal, and carried in the commit message BODY so every use is greppable
 * with `git log --grep=Gate-Override`. Never an env var (invisible in
 * history, and sticky for every later commit in that shell) and never a repo
 * config file (state, drift, and its own commit).
 */
const OVERRIDE_TOKEN = 'Gate-Override:';

/** A bare token with no reason is NOT an override: the reason is the audit. */
const RE_OVERRIDE = /^Gate-Override:[ \t]+(\S.*)$/m;

/** The house commit-message footer; a lettered subticket suffix of up to 5
 *  lowercase letters is allowed (`TKT-199abc`, `TKT-199abcde`) — 219b set one
 *  letter, the numbering contract allows five. Lettered ADR siblings ride the
 *  same contract (`ADR-041h`, `ADR-022a`) — user ruling 2026-11-19: ADRs are
 *  Refs-eligible traceability targets, mirroring lettered ticket siblings. */
const RE_REFS_FOOTER = /^Refs:[ \t]+(?:TKT|ADR)-[0-9]+[a-z]{0,5}[ \t]*$/m;

// ---------------------------------------------------------------------------
// scope roots
// ---------------------------------------------------------------------------

const TOP_ROOT = '(top-level files)';

/** Roots that may ride along with ONE scope root without counting as one. */
const COMPANION_ROOTS = new Set([TOP_ROOT, 'docs/tickets', 'docs/sessions']);

function scopeRoot(relPath) {
  const segs = relPath.split('/');
  if (segs.length === 1) return TOP_ROOT;
  if (segs[0] === 'apps') return `apps/${segs[1]}`;
  if (segs[0] === 'docs') return `docs/${segs[1]}`;
  return segs[0];
}

/** Distinct roots in a staged set, sorted so the message is stable. */
function rootsOf(paths) {
  return [...new Set(paths.map(scopeRoot))].sort();
}

/** Roots that actually count against the one-root rule. */
function scopeRootsOf(paths) {
  return rootsOf(paths).filter((r) => !COMPANION_ROOTS.has(r));
}

// ---------------------------------------------------------------------------
// finding machinery
// ---------------------------------------------------------------------------

const findings = [];
const advisories = [];

function addFinding(check, detail) {
  findings.push({ check, detail });
}

function advise(id, detail) {
  advisories.push({ id, detail });
}

/**
 * Test-only fault seam. `CSPRNG_GATE_FAULT=collect|evaluate` throws at the
 * two points where a run could abort, so the fail-open posture is DEMONSTRATED
 * rather than asserted — the same shape as `gate-pristine.sh --gate <cmd>`.
 * Documented in --help; nothing in the hook sets it.
 */
function faultPoint(name) {
  if (process.env.CSPRNG_GATE_FAULT === name) {
    throw new Error(`injected fault at seam '${name}' (CSPRNG_GATE_FAULT)`);
  }
}

// ---------------------------------------------------------------------------
// git access — read-only plumbing only
// ---------------------------------------------------------------------------

/** Run git in `cwd` and return stdout. Throws on a non-zero exit. */
function git(cwd, args, opts = {}) {
  const r = spawnSync('git', args, {
    cwd,
    encoding: 'utf8',
    maxBuffer: 32 * 1024 * 1024,
    ...opts,
  });
  if (r.error) throw new Error(`git ${args[0]}: ${r.error.message}`);
  if (r.status !== 0) {
    throw new Error(
      `git ${args.join(' ')} exited ${r.status}: ${(r.stderr || '').trim()}`,
    );
  }
  return r.stdout ?? '';
}

/** NUL-separated git path output -> array of paths. */
function gitPaths(cwd, args) {
  return git(cwd, args)
    .split('\0')
    .filter((s) => s.length > 0);
}

/**
 * Everything the checks may look at, read in one place so every check judges
 * the same bytes even if a parallel lane commits mid-run.
 */
function collectState(cwd, messagePath) {
  faultPoint('collect');
  const staged = gitPaths(cwd, ['diff', '--cached', '--name-only', '-z']);
  const unstagedTracked = gitPaths(cwd, ['diff', '--name-only', '-z']);
  const untracked = gitPaths(cwd, [
    'ls-files',
    '--others',
    '--exclude-standard',
    '-z',
  ]);
  const message = messagePath
    ? readFileSync(resolve(messagePath), 'utf8')
    : null;
  return { staged, unstagedTracked, untracked, message };
}

/**
 * The four checks. Every finding this file can ever report is produced here,
 * so an abort above this function cannot have produced one.
 */
function evaluate(state, hasMessage) {
  faultPoint('evaluate');
  const { staged, unstagedTracked, untracked, message } = state;

  // Nothing staged means there is no commit to judge (git refuses it itself
  // with "nothing to commit"), so no check is asked a question it cannot
  // answer. A finding here would invent a defect in a commit that cannot
  // exist.
  if (staged.length === 0) {
    advise('NOSTAGED', 'nothing is staged — there is no commit to judge');
    return;
  }

  // ---- E1 traceability ---------------------------------------------------
  if (!hasMessage) {
    advise(
      'E1-UNEVALUATED',
      'E1 (the `Refs: TKT-NNN`/`ADR-NNN` footer) and E4 (the override) need the ' +
        'commit message, and this run was not given one. A pre-commit hook ' +
        'cannot supply it: git writes COMMIT_EDITMSG in prepare-commit-msg, ' +
        'which runs AFTER pre-commit. Wire the same script into the ' +
        'commit-msg hook as `--message "$1"` to enforce both.',
    );
  } else if (!RE_REFS_FOOTER.test(message)) {
    addFinding(
      'E1',
      'the commit message carries no `Refs: TKT-NNN` or `Refs: ADR-NNN` ' +
        'footer. Required form, on its own line in the message body:\n' +
        '         Refs: TKT-NNN\n' +
        '         Refs: ADR-NNN\n' +
        '   ADRs are traceable targets too (user ruling 2026-11-19). It is ' +
        'what makes the commit traceable to the ticket or ADR whose ' +
        'scope it belongs to, which is the only attribution left once ' +
        'several lanes share one tree.',
    );
  }

  // ---- E2 atomicity ------------------------------------------------------
  const allRoots = rootsOf(staged);
  const realRoots = scopeRootsOf(staged);
  if (realRoots.length > 1) {
    addFinding(
      'E2',
      `the staged set spans ${realRoots.length} scope roots: ` +
        `${realRoots.join(' · ')}\n` +
        `       All ${staged.length} staged path(s): ${staged.join(', ')}\n` +
        '       One commit carries ONE logical change, so it resolves to ' +
        'one scope root. Companion roots (repo-root files, docs/tickets, ' +
        'docs/sessions) ride along with one root and do not count.',
    );
  }

  // ---- E3 blanket-add refusal --------------------------------------------
  // Three conjuncts, each load-bearing, and no magic threshold anywhere:
  //   1. no tracked modification left unstaged — this is what separates a
  //      pathspec add (other lanes' edits survive in the working tree) from
  //      a sweep (`git add -A`, `git commit -a`, `git add .`);
  //   2. unrelated untracked paths exist, so the commit is passing over work
  //      that is sitting right there. With a clean residue there is nothing
  //      to have swept past, so no finding is raised;
  //   3. more than one real scope root, so a narrow-but-total sweep still
  //      shows breadth. Without this conjunct a one-file commit into a tree
  //      whose only dirt is untracked would be refused — and a gate that
  //      cries wolf on the simplest possible commit gets switched off.
  if (
    unstagedTracked.length === 0 &&
    untracked.length > 0 &&
    realRoots.length > 1
  ) {
    addFinding(
      'E3',
      'the staged set swept EVERY tracked modification in the tree (0 left ' +
        `unstaged) while ${untracked.length} untracked path(s) exist\n` +
        `       Staged: ${staged.join(', ')}\n` +
        '       Untracked residue NOT in this commit: ' +
        `${untracked.slice(0, 6).join(', ')}` +
        `${untracked.length > 6 ? `, ... +${untracked.length - 6} more` : ''}\n` +
        '       Stage by explicit pathspec (`git add -- <paths>`, and ' +
        "`git add -p` for a file carrying another lane's hunks). The " +
        "forbidden class reaches into other lanes' work: `git add -A`, " +
        '`git add .`, `git commit -a`.',
    );
  }

  // ---- E4 override -------------------------------------------------------
  const override = hasMessage ? RE_OVERRIDE.exec(message ?? '') : null;
  if (override) {
    findings.length = 0;
    advisories.length = 0;
    advisories.push({
      id: 'OVERRIDE',
      detail:
        `${OVERRIDE_TOKEN} accepted — E1, E2 and E3 waived.\n` +
        `       Reason recorded in the commit: ${override[1].trim()}\n` +
        `       Staged (${staged.length}): ${staged.join(', ')}\n` +
        `       Scope roots: ${allRoots.join(' · ')}\n` +
        '       Every use is greppable (`git log --grep=Gate-Override`), so ' +
        'a lane that reaches for it habitually is visible without new ' +
        'tooling. It is a recorded decision, not a pass.',
    });
    return;
  }

  // ---- advisory: other lanes' dirty paths (never a finding) --------------
  const dirty = unstagedTracked.length + untracked.length;
  if (dirty > 0) {
    const sample = [
      ...unstagedTracked.map((p) => `${p} (modified, not staged)`),
      ...untracked.map((p) => `${p} (untracked)`),
    ];
    const shown = sample.slice(0, 8);
    advise(
      'DIRTY',
      `${dirty} path(s) in the tree are NOT in this commit and are NOT a ` +
        'finding — other lanes are working in it.\n' +
        shown.map((s) => `         - ${s}`).join('\n') +
        (sample.length > shown.length
          ? `\n         ... and ${sample.length - shown.length} more`
          : ''),
    );
  }
}

// ---------------------------------------------------------------------------
// reporting
// ---------------------------------------------------------------------------

function pad(s, n) {
  return s + ' '.repeat(Math.max(0, n - s.length));
}

/**
 * Per-check state table. An unevaluated check is a ROW, never silence: the
 * value of this table is that a reader can see which checks actually spoke.
 */
function checkTable() {
  const has = (check) => findings.some((f) => f.check === check);
  const unevaluated = advisories.some((a) => a.id === 'E1-UNEVALUATED');
  const waived = advisories.some((a) => a.id === 'OVERRIDE');
  const verdict = (check) => {
    if (has(check)) return 'FINDING';
    if (unevaluated) return 'unevaluated';
    return 'ok';
  };
  const rows = [
    ['check', 'name', 'needs', 'verdict'],
    ['E1', 'traceability (Refs: TKT-NNN or ADR-NNN)', 'message', verdict('E1')],
    ['E2', 'atomicity (single scope root)', 'index', verdict('E2')],
    ['E3', 'blanket-add refusal', 'index', verdict('E3')],
    [
      'E4',
      'override (waives E1/E2/E3)',
      'message',
      waived ? 'waived' : unevaluated ? 'unevaluated' : 'n/a',
    ],
  ];
  const w = rows[0].map((_, i) => Math.max(...rows.map((r) => r[i].length)));
  const line = (r) =>
    '  ' +
    r
      .map((cell, i) => pad(cell, w[i]))
      .join('  ')
      .trimEnd();
  return [
    line(rows[0]),
    '  ' + w.map((n) => '-'.repeat(n)).join('  '),
    ...rows.slice(1).map(line),
  ].join('\n');
}

// ---------------------------------------------------------------------------
// main
// ---------------------------------------------------------------------------

const USAGE = [
  'gate-atomic-commit.mjs — READ-ONLY atomic-commit gate (TKT-219b).',
  '',
  'USAGE:',
  '  node scripts/gate-atomic-commit.mjs [--message <path>] [--cwd <dir>] [--quiet]',
  `  node scripts/gate-atomic-commit.mjs ${ADVISORY_FLAG}          # report findings, exit 0`,
  '  node scripts/gate-atomic-commit.mjs --self-test',
  '  node scripts/gate-atomic-commit.mjs --help',
  '',
  'WHAT IT ENFORCES (fail-CLOSED on a finding, exit 1; see --advisory below):',
  '  E1 traceability  the message body carries a `Refs: TKT-NNN` or `Refs: ADR-NNN` footer.',
  '  E2 atomicity     the staged set resolves to ONE scope root. Generic',
  '                   root function: repo-root files are one root,',
  '                   apps/<app> is one root, docs/<section> is one root,',
  '                   otherwise the first path segment. Repo-root files and',
  '                   docs/tickets + docs/sessions are COMPANION roots and',
  '                   do not count as a second one. No per-lane table.',
  '  E3 blanket-add   the staged set swept every tracked modification in',
  '                   the tree while unrelated untracked paths exist — the',
  '                   `git add -A` / `git commit -a` shape. Never fires on a',
  '                   path-scoped commit in a dirty tree.',
  '',
  'WHAT IT REPORTS BUT NEVER BLOCKS ON:',
  "  other lanes' dirty paths. They are this repo's normal concurrent state",
  '  (over a hundred whenever a second lane is active), so blocking on dirt',
  '  would wedge it permanently. They are printed so the committing lane SEES',
  '  what it is not sweeping.',
  '',
  'OVERRIDE (E4) — exact spelling, carried in the commit message BODY:',
  `      ${OVERRIDE_TOKEN} <reason>`,
  '  It waives E1, E2 and E3 for a genuinely cross-cutting commit, and every',
  '  use is greppable: `git log --grep=Gate-Override`. The reason is the',
  '  audit trail, so a bare token with no reason is NOT an override. There',
  '  is deliberately no env var and no repo config file: both are invisible',
  '  in history, and both disable the gate for every later commit.',
  '',
  'OPTIONS:',
  '  --message <path>  The commit-message file. Supplies E1 and E4. A hook',
  '                    that receives it as $1 (commit-msg,',
  '                    prepare-commit-msg) passes `--message "$1"`. There',
  '                    is NO default, on purpose: git writes COMMIT_EDITMSG',
  '                    in prepare-commit-msg, which runs after pre-commit,',
  '                    so during a pre-commit hook that file holds the',
  "                    PREVIOUS commit's message. Reading it would judge E1",
  '                    against the last commit. Without --message, E1 and E4',
  '                    are reported UNEVALUATED and E2/E3 still enforce.',
  '  --cwd <dir>       Repository to judge. Default: the current directory.',
  `  ${ADVISORY_FLAG}        ADVISORY phase: every finding is still found, still`,
  '                    printed in full (the same check table and the same',
  '                    [E1]/[E2]/[E3] lines) and still counted — but the run',
  '                    exits 0 and the commit is ALLOWED. Set ONLY by the hook',
  '                    phase that has no commit message (pre-commit), which',
  '                    therefore cannot judge whether a documented',
  '                    `Gate-Override: <reason>` waiver applies. Refusing a',
  '                    finding there refuses it for good: the commit aborts,',
  '                    the message phase never runs, the waiver is never seen,',
  '                    and the only escape left is --no-verify — which skips',
  '                    every hook including commitlint and leaves no record.',
  '                    The fail-closed binding point for E2/E3 is therefore',
  '                    commit-msg, the only phase with the message, and it',
  '                    refuses the same finding a moment later when no waiver',
  '                    was supplied. Nothing is at stake in between: both hooks',
  '                    abort before the commit object exists and this gate is',
  '                    read-only. The default (no flag) is unchanged and still',
  '                    fail-closed.',
  '  --quiet           Suppress the advisories. Findings and the verdict are',
  '                    printed either way.',
  '  --self-test       Run the built-in cases in throwaway repos under the OS',
  "                    temp dir. Never touches this repository's index,",
  '                    working tree, HEAD or any ref.',
  '  --help, -h        This text, exit 0.',
  '',
  'TEST-ONLY SEAM (the same shape as `gate-pristine.sh --gate <cmd>`; the',
  'hook never sets it):',
  '  CSPRNG_GATE_FAULT=collect    abort before any check runs',
  '  CSPRNG_GATE_FAULT=evaluate   abort after the state is read, before any',
  '                               finding is produced',
  '  Both print the fail-open banner and exit 0. They exist so the fail-open',
  '  posture is demonstrated rather than asserted.',
  '',
  'EXIT:',
  '  0  no finding — or findings were reported under --advisory, or the gate',
  '     failed internally, which is also 0 on purpose: core.hooksPath makes',
  '     this a shared resource, so a gate bug must not be able to block the',
  '     repository.',
  '  1  at least one finding (the default, fail-closed mode)',
  '  2  usage error',
  '',
  'The gate never writes, never modifies the index or any ref, and reaches no',
  'network. Imports are `node:` builtins plus `node:child_process` for git.',
].join('\n');

function parseArgs(argv) {
  const opts = {
    message: null,
    cwd: null,
    quiet: false,
    selfTest: false,
    advisory: false,
  };
  for (let i = 0; i < argv.length; i += 1) {
    const a = argv[i];
    if (a === '--help' || a === '-h') {
      console.log(USAGE);
      process.exit(EXIT_OK);
    } else if (a === '--self-test') {
      opts.selfTest = true;
    } else if (a === '--quiet') {
      opts.quiet = true;
    } else if (a === ADVISORY_FLAG) {
      opts.advisory = true;
    } else if (a === '--message' || a === '--cwd') {
      const value = argv[i + 1];
      if (value === undefined) {
        console.error(`error: ${a} requires a value`);
        process.exit(EXIT_USAGE);
      }
      opts[a.slice(2)] = value;
      i += 1;
    } else {
      console.error(`error: unknown argument: ${a}`);
      console.error(USAGE);
      process.exit(EXIT_USAGE);
    }
  }
  return opts;
}

/** The loud fail-open banner. A silent exit 0 would defeat the purpose. */
function failOpen(err) {
  console.error(
    [
      '',
      '================================================================',
      'ATOMIC-COMMIT GATE — INTERNAL ERROR, FAILING OPEN (exit 0)',
      '================================================================',
      `  ${err && err.message ? err.message : String(err)}`,
      '  The commit is ALLOWED. Deliberate: core.hooksPath makes this hook',
      '  shared by every lane, so a bug in the gate must not be able to block',
      '  the repository. Nothing was written; the index and HEAD are',
      '  untouched.',
      '  This is a BUG in scripts/gate-atomic-commit.mjs. Report it against',
      '  TKT-219b with the commit you were making.',
      '  To see the findings this run would have reported, re-run with the',
      '  fault removed.',
      '================================================================',
      '',
    ].join('\n'),
  );
}

/**
 * The finding report on stderr. Identical content in both modes — the check
 * table, the `[E*]` lines and the totals are the real ones — so a lane reading
 * an advisory run sees exactly the finding the enforcing phase would refuse.
 * Only the banner, the verdict line and the remedy differ, because only those
 * are claims about what happens next.
 */
function findingReport(state, roots, opts) {
  const n = findings.length;
  const scope =
    `on a staged set of ${state.staged.length} path(s) across ${roots.length} ` +
    `scope root(s): ${roots.join(' · ')}`;

  console.error(
    [
      '',
      ...(opts.advisory
        ? [
            `atomic-commit gate — ADVISORY (${ADVISORY_FLAG}): ${n} finding(s) ` +
              'REPORTED, NOT ENFORCED in this phase.',
            'The commit is ALLOWED here. This phase has no commit message and',
            'so cannot judge whether a documented `Gate-Override: <reason>`',
            'waiver applies; refusing now would refuse for good, with the',
            'message phase never reached and --no-verify as the only escape.',
            'The same checks are fail-CLOSED in the commit-msg phase, which',
            'receives the message: a finding printed below is either waived',
            'there, with the reason greppable in history, or refused there.',
          ]
        : [
            'atomic-commit gate — BLOCKED (exit 1). Nothing was written; the index,',
            'the working tree and HEAD are exactly as you left them.',
          ]),
      '',
      checkTable(),
      '',
      ...findings.map((f) => `  [${f.check}] ${f.detail}\n`),
      `TOTALS  FINDING=${n}`,
      opts.advisory
        ? `VERDICT: ADVISORY — ${n} finding(s) ${scope}. Reported here, ` +
          'enforced by the commit-msg phase.'
        : `VERDICT: FAIL — ${n} finding(s) ${scope}`,
      '',
    ].join('\n'),
  );

  console.error(
    [
      '  To waive E1/E2/E3 deliberately, put this exact line in the commit',
      '  message BODY with a reason — the gate override token:',
      `      ${OVERRIDE_TOKEN} <reason>`,
      '  It is greppable in history (`git log --grep=Gate-Override`) and the',
      '  reason is the audit trail. There is no env var and no config file,',
      '  both of which are invisible in history.',
      '',
      ...(opts.message
        ? [
            '  This run WAS given a message and did not accept an override, so',
            '  this shape needs one before the commit can go through.',
            '',
          ]
        : [
            '  NEEDS A MESSAGE? This run was given no commit message, so the',
            '  override token above cannot be applied here: git writes',
            '  COMMIT_EDITMSG in prepare-commit-msg, which runs after pre-commit,',
            "  and during pre-commit that file holds the PREVIOUS commit's message.",
            ...(opts.advisory
              ? [
                  `  That is exactly what ${ADVISORY_FLAG} is for: print the`,
                  '  finding here, enforce it in the commit-msg phase, and let a',
                  '  real `Gate-Override: <reason>` waive it where the message is',
                  '  readable. Do NOT reach for `git commit --no-verify` to get',
                  '  past it — that skips every hook, commitlint included, and',
                  '  leaves no record that a waiver was intended.',
                ]
              : [
                  '  The commit-msg phase is where a waiver is applied. In a',
                  '  fail-closed no-message run there is no way to waive here, so',
                  '  the only escape is to skip every hook:',
                  '      git commit --no-verify     # skips lint-staged and',
                  '                                 # commitlint too; put',
                  '                                 # `Gate-Override: <reason>` in',
                  '                                 # the body so the waiver is',
                  '                                 # still greppable in history',
                ]),
            '',
          ]),
    ].join('\n'),
  );
}

function main(opts) {
  const cwd = resolve(opts.cwd ?? process.cwd());
  const state = collectState(cwd, opts.message);
  evaluate(state, Boolean(opts.message));

  const dirty = state.unstagedTracked.length + state.untracked.length;
  const roots = rootsOf(state.staged);

  if (!opts.quiet) {
    for (const a of advisories) console.error(`note [${a.id}] ${a.detail}`);
  }

  if (findings.length === 0) {
    console.log(
      'atomic-commit gate — PASS  ' +
        `staged=${state.staged.length}  ` +
        `roots=${roots.length === 0 ? 'n/a' : roots.join('|')}  ` +
        `dirty=${dirty} (reported, not a finding)`,
    );
    process.exit(EXIT_OK);
  }

  findingReport(state, roots, opts);

  if (opts.advisory) {
    console.log(
      'atomic-commit gate — ADVISORY  ' +
        `staged=${state.staged.length}  ` +
        `roots=${roots.length === 0 ? 'n/a' : roots.join('|')}  ` +
        `FINDING=${findings.length} (reported, NOT enforced: ${ADVISORY_FLAG}; ` +
        'the commit-msg phase enforces these fail-closed)',
    );
    process.exit(EXIT_OK);
  }

  process.exit(EXIT_FINDING);
}

// ---------------------------------------------------------------------------
// self-test — throwaway repos under the OS temp dir, never this repository
// ---------------------------------------------------------------------------

const TMP_ROOT = resolve(tmpdir());
const fixtures = [];

function insideTmp(dir) {
  const here = realpathSync(resolve(dir));
  return here === TMP_ROOT || here.startsWith(TMP_ROOT + sep);
}

/**
 * Every git invocation the self-test makes is guarded to a fixture root. This
 * is why the self-test cannot reach another lane's staged work: the
 * constraint is enforced at the only call sites, not merely intended by the
 * callers. `scripts/gate-pristine.sh` is the same "never touch the caller's
 * tree" principle.
 */
function fxGit(cwd, args, opts) {
  if (!insideTmp(cwd)) {
    throw new Error(
      `self-test tried to run git outside the temp dir: ${cwd} (fixtures ` +
        `live under ${TMP_ROOT})`,
    );
  }
  return git(cwd, args, opts);
}

/** Hash content into a fixture's object store. */
function fxHash(root, content) {
  return fxGit(root, ['hash-object', '-w', '--stdin'], {
    input: content,
  }).trim();
}

/**
 * Stream a blob's content into an absolute path. Used for files outside the
 * work tree (`.git/COMMIT_EDITMSG`, a hook script). This file uses no write
 * API anywhere — content always travels through git plumbing, which keeps
 * the fixtures honest because the index is exactly what the gate reads.
 */
function fxWriteAbsolute(root, absPath, content) {
  const sha = fxHash(root, content);
  const fd = openSync(absPath, 'w');
  try {
    fxGit(root, ['cat-file', 'blob', sha], { stdio: ['ignore', fd, 'pipe'] });
  } finally {
    closeSync(fd);
  }
}

/** Put content on disk AND in the index, via a temporary index entry. */
function fxMaterialise(root, relPath, sha) {
  fxGit(root, [
    'update-index',
    '--add',
    '--cacheinfo',
    `100644,${sha},${relPath}`,
  ]);
  fxGit(root, ['checkout-index', '-f', '--', relPath]);
}

/** Another lane's UNSTAGED edit to a tracked file. */
function fxDirtyTracked(root, relPath, content) {
  const before = fxGit(root, ['ls-files', '-s', '--', relPath]).trim();
  if (!before) throw new Error(`fxDirtyTracked: ${relPath} is not tracked`);
  const [, beforeSha] = before.split(' ');
  fxMaterialise(root, relPath, fxHash(root, content));
  fxGit(root, [
    'update-index',
    '--cacheinfo',
    `100644,${beforeSha},${relPath}`,
  ]);
}

/** Another lane's brand-new UNTRACKED file. */
function fxDirtyUntracked(root, relPath, content) {
  fxMaterialise(root, relPath, fxHash(root, content));
  fxGit(root, ['rm', '-q', '-f', '--cached', '--', relPath]);
}

/** Write a file and stage it, the way `git add -- <path>` would. */
function fxWrite(root, relPath, content) {
  fxMaterialise(root, relPath, fxHash(root, content));
}

/** A fresh throwaway repo with one baseline commit and no inherited hooks. */
function newFixture(label) {
  const root = realpathSync(mkdtempSync(join(tmpdir(), 'gate-atomic-commit-')));
  fixtures.push(root);
  fxGit(root, ['init', '-q', '-b', 'main', '.']);
  fxGit(root, ['config', 'commit.gpgsign', 'false']);
  fxGit(root, ['config', 'core.hooksPath', join(root, '.no-hooks')]);
  fxGit(root, ['config', 'user.email', 'gate@example.invalid']);
  fxGit(root, ['config', 'user.name', 'atomic-commit gate self-test']);
  fxWrite(root, 'README.md', `# fixture ${label}\n`);
  fxGit(root, ['commit', '-q', '-m', 'chore: fixture baseline']);
  return root;
}

/**
 * Install a pre-commit hook whose body is the gate's DEFAULT (fail-closed)
 * invocation — i.e. what `commit-msg` and any bare call use. `.husky/pre-commit`
 * passes `--advisory`; the live two-phase harness is `fxHooksLive`.
 */
function fxHook(root) {
  const hook = join(root, '.git', 'hooks', 'pre-commit');
  fxWriteAbsolute(root, hook, `#!/bin/sh\nnode "${SELF}"\n`);
  // git skips a hook without the exec bit, which would make the end-to-end
  // case pass vacuously — the strongest case in the table must not be hollow.
  chmodSync(hook, 0o755);
  fxGit(root, ['config', 'core.hooksPath', join(root, '.git', 'hooks')]);
}

/**
 * Install BOTH hooks exactly as `.husky/pre-commit` and `.husky/commit-msg` are
 * really wired: pre-commit in `--advisory` mode (it has no message), commit-msg
 * fail-closed with `--message "$1"` (it has the message). This is the harness
 * the waiver's reach is proved on — one phase reports, the other decides.
 * `.git/hooks` rather than husky's generated stubs, so git runs each file
 * directly and honours its exit code.
 */
function fxHooksLive(root) {
  const dir = join(root, '.git', 'hooks');
  const pre = join(dir, 'pre-commit');
  const cm = join(dir, 'commit-msg');
  fxWriteAbsolute(root, pre, `#!/bin/sh\nnode "${SELF}" ${ADVISORY_FLAG}\n`);
  fxWriteAbsolute(root, cm, `#!/bin/sh\nnode "${SELF}" --message "$1"\n`);
  chmodSync(pre, 0o755);
  chmodSync(cm, 0o755);
  fxGit(root, ['config', 'core.hooksPath', dir]);
}

/** Land whatever is currently staged as a committed baseline. */
function fxCommitAll(root, msg) {
  fxGit(root, ['add', '-A']);
  fxGit(root, ['commit', '-q', '-m', msg]);
}

/** Write the pending commit message the way git would, before a hook runs. */
function fxMessage(root, body) {
  const p = join(root, '.git', 'COMMIT_EDITMSG');
  fxWriteAbsolute(root, p, body);
  return p;
}

/** Run this very script against a fixture, the way the hook would. */
function runGate(cwd, args = [], env = {}) {
  const clean = { ...process.env };
  delete clean.CSPRNG_GATE_FAULT;
  const r = spawnSync(process.execPath, [SELF, ...args], {
    cwd,
    encoding: 'utf8',
    env: { ...clean, ...env },
  });
  if (r.error) throw new Error(`gate spawn failed: ${r.error.message}`);
  return { code: r.status, out: r.stdout ?? '', err: r.stderr ?? '' };
}

/** A real `git commit` inside a fixture (hook runs for real). */
function fxCommit(root, args) {
  if (!insideTmp(root)) {
    throw new Error(`self-test tried to commit outside ${TMP_ROOT}: ${root}`);
  }
  return spawnSync('git', args, { cwd: root, encoding: 'utf8' });
}

function assert(cond, msg) {
  if (!cond) throw new Error(msg);
}

const MSG_OK = 'feat(core): example\n\nRefs: TKT-001\n';
const MSG_NO_REFS = 'feat(core): example with no footer\n';

const MSG_OF = (root) => join(root, '.git', 'COMMIT_EDITMSG');

/**
 * The case table. Ids are STABLE and are cited by the ticket's acceptance
 * criteria — add new ones, never renumber.
 */
const SELF_TEST_CASES = [
  {
    id: 'AC1-E1-BLOCK',
    what: 'a message with no `Refs: TKT-NNN` footer is refused (E1)',
    run() {
      const f = newFixture('e1');
      fxWrite(f, 'apps/core/a.go', 'package core\n');
      fxMessage(f, MSG_NO_REFS);
      const r = runGate(f, ['--cwd', f, '--message', MSG_OF(f)]);
      assert(r.code === 1, `expected exit 1, got ${r.code}`);
      assert(r.err.includes('[E1]'), 'stderr does not name E1');
      assert(
        r.err.includes('Refs: TKT-NNN'),
        'stderr does not print the required footer form',
      );
      return 'exit=1 finding=E1';
    },
  },
  {
    id: 'AC1-E2-BLOCK',
    what: 'a staged set spanning two scope roots is refused (E2), naming both',
    run() {
      const f = newFixture('e2');
      fxWrite(f, 'scripts/gate.mjs', 'export const x = 1;\n');
      fxWrite(f, 'apps/web/page.tsx', 'export const p = 1;\n');
      fxMessage(f, MSG_OK);
      const r = runGate(f, ['--cwd', f, '--message', MSG_OF(f)]);
      assert(r.code === 1, `expected exit 1, got ${r.code}`);
      assert(r.err.includes('[E2]'), 'stderr does not name E2');
      for (const root of ['scripts', 'apps/web']) {
        assert(r.err.includes(root), `stderr does not name the root ${root}`);
      }
      return 'exit=1 finding=E2 roots=scripts|apps/web';
    },
  },
  {
    id: 'AC1-E3-BLOCK',
    what: 'a blanket add over a dirty tree is refused (E3)',
    run() {
      const f = newFixture('e3');
      fxWrite(f, 'scripts/a.mjs', 'a\n');
      fxWrite(f, 'apps/web/b.tsx', 'b\n');
      fxGit(f, ['add', '-A']);
      fxDirtyUntracked(f, 'docs/tickets/TKT-900-other-lane.md', 'foreign\n');
      fxMessage(f, MSG_OK);
      const r = runGate(f, ['--cwd', f, '--message', MSG_OF(f)]);
      assert(r.code === 1, `expected exit 1, got ${r.code}`);
      assert(r.err.includes('[E3]'), 'stderr does not name E3');
      assert(
        r.err.includes('TKT-900-other-lane'),
        'stderr does not show the untracked residue the commit passed over',
      );
      return 'exit=1 finding=E3 untracked-residue=1';
    },
  },
  {
    id: 'AC1-E1-ADR-PASS',
    what: 'a message carrying a `Refs: ADR-NNN` footer passes E1 (ADR letters ride)',
    run() {
      const f = newFixture('e1-adr');
      fxWrite(f, 'apps/core/a.go', 'package core\n');
      fxMessage(f, 'feat(core): example\n\nRefs: ADR-041h\n');
      const r = runGate(f, ['--cwd', f, '--message', MSG_OF(f)]);
      assert(r.code === 0, `expected exit 0, got ${r.code}: ${r.err}`);
      fxMessage(f, 'feat(core): example\n\nRefs: ADR-022a\n');
      const r2 = runGate(f, ['--cwd', f, '--message', MSG_OF(f)]);
      assert(r2.code === 0, `expected exit 0, got ${r2.code}: ${r2.err}`);
      fxMessage(f, 'feat(core): example\n\nRefs: ADR-999\n');
      const r3 = runGate(f, ['--cwd', f, '--message', MSG_OF(f)]);
      assert(r3.code === 0, `expected exit 0, got ${r3.code}: ${r3.err}`);
      return 'exit=0 Refs=ADR-041h|ADR-022a|ADR-999';
    },
  },
  {
    id: 'AC1-E4-OVERRIDE-PASS',
    what: 'the documented token in the message body waives E2 (E4)',
    run() {
      const f = newFixture('e4');
      fxWrite(f, 'scripts/gate.mjs', 'export const x = 1;\n');
      fxWrite(f, 'apps/web/page.tsx', 'export const p = 1;\n');
      fxMessage(
        f,
        `${MSG_OK}\n${OVERRIDE_TOKEN} repo-wide baseline adoption, no single ` +
          'scope root\n',
      );
      const r = runGate(f, ['--cwd', f, '--message', MSG_OF(f)]);
      assert(r.code === 0, `expected exit 0, got ${r.code}: ${r.err}`);
      assert(
        r.err.includes('Gate-Override'),
        'the accepted override is not announced on stderr',
      );
      assert(
        r.err.includes('repo-wide baseline adoption'),
        'the override reason is not echoed for the audit trail',
      );
      return `exit=0 override="${OVERRIDE_TOKEN}" waived=E1|E2|E3`;
    },
  },
  {
    id: 'AC2-HELP-NAMES-CHECKS',
    what: '--help exits 0 and names every check and the override token',
    run() {
      const r = runGate(HERE, ['--help']);
      assert(r.code === 0, `expected exit 0, got ${r.code}`);
      for (const id of ['E1', 'E2', 'E3', 'E4']) {
        assert(r.out.includes(id), `--help does not name ${id}`);
      }
      assert(
        r.out.includes(OVERRIDE_TOKEN),
        '--help does not print the override token',
      );
      return `exit=0 names=E1|E2|E3|E4 token="${OVERRIDE_TOKEN}"`;
    },
  },
  {
    id: 'AC3-SINGLE-ROOT-PASS',
    what: 'twelve files in ONE scope root pass — breadth alone is not a batch',
    run() {
      const f = newFixture('one-root');
      for (let i = 0; i < 12; i += 1) {
        fxWrite(f, `apps/web/mod-${i}.ts`, `export const m${i} = 1;\n`);
      }
      fxMessage(f, MSG_OK);
      const r = runGate(f, ['--cwd', f, '--message', MSG_OF(f)]);
      assert(r.code === 0, `expected exit 0, got ${r.code}: ${r.err}`);
      return 'exit=0 staged=12 scope-roots=1';
    },
  },
  {
    id: 'AC3-COMPANION-PASS',
    what: 'the repo-root + ticket + session + one area shape passes',
    run() {
      const f = newFixture('companion');
      fxWrite(f, 'AGENTS.md', '# agents\n');
      fxWrite(f, 'docs/tickets/TKT-141-work.md', 'ticket\n');
      fxWrite(f, 'docs/sessions/2026-10-05.md', 'session\n');
      fxWrite(f, 'apps/core/x.go', 'package core\n');
      fxMessage(f, MSG_OK);
      const r = runGate(f, ['--cwd', f, '--message', MSG_OF(f)]);
      assert(r.code === 0, `expected exit 0, got ${r.code}: ${r.err}`);
      return 'exit=0 roots=TOP+docs/tickets+docs/sessions+apps/core (1 real)';
    },
  },
  {
    id: 'AC4-HOOK-E2-BLOCK-END2END',
    what: 'a real `git commit` through a hook running this script is refused',
    run() {
      const f = newFixture('hook-block');
      fxWrite(f, 'scripts/gate.mjs', 'export const x = 1;\n');
      fxWrite(f, 'apps/web/page.tsx', 'export const p = 1;\n');
      fxHook(f);
      const r = fxCommit(f, ['commit', '-q', '-m', MSG_OK]);
      assert(r.status !== 0, 'the commit was NOT refused by the hook');
      const err = r.stderr ?? '';
      assert(err.includes('[E2]'), `hook stderr does not name E2: ${err}`);
      assert(
        err.includes('scripts') && err.includes('apps/web'),
        `hook stderr does not name both roots: ${err}`,
      );
      const head = fxGit(f, ['rev-list', '--count', 'HEAD']).trim();
      assert(head === '1', `HEAD moved despite the refusal (${head})`);
      return `git-commit-exit=${r.status} finding=E2 HEAD-unchanged=${head}`;
    },
  },
  {
    id: 'AC4-HOOK-COMPANION-PASS-END2END',
    what: 'the same hook lets a companion-shaped commit through',
    run() {
      const f = newFixture('hook-pass');
      fxWrite(f, 'apps/core/x.go', 'package core\n');
      fxWrite(f, 'docs/tickets/TKT-141-work.md', 'ticket\n');
      fxHook(f);
      const r = fxCommit(f, ['commit', '-q', '-m', MSG_OK]);
      assert(r.status === 0, `the commit was refused: ${r.stderr}`);
      const head = fxGit(f, ['rev-list', '--count', 'HEAD']).trim();
      assert(head === '2', `HEAD did not advance (${head})`);
      return `git-commit-exit=0 HEAD=${head}`;
    },
  },
  {
    id: 'AC5-DIRTY-TREE-PASS',
    what: 'a path-scoped commit in a heavily dirty tree is allowed (anti-wedge)',
    run() {
      const f = newFixture('dirty');
      // Another lane's work: 6 tracked files already COMMITTED and then
      // modified in the working tree — so unstaged, i.e. NOT in my commit —
      // plus 4 brand-new untracked files. This is the 111-dirty-paths /
      // 0-staged shape the gate must not react to.
      for (let i = 0; i < 6; i += 1) {
        fxWrite(f, `apps/web/other-${i}.ts`, 'base\n');
      }
      fxCommitAll(f, 'chore: other lane baseline');
      for (let i = 0; i < 6; i += 1) {
        fxDirtyTracked(f, `apps/web/other-${i}.ts`, `foreign edit ${i}\n`);
      }
      for (let i = 0; i < 4; i += 1) {
        fxDirtyUntracked(
          f,
          `docs/tickets/TKT-9${i}0-other-lane.md`,
          'foreign\n',
        );
      }
      // My slice: one file in one scope root, plus its ticket record.
      fxWrite(f, 'apps/core/handler.go', 'package core\n');
      fxWrite(f, 'docs/tickets/TKT-002-my-slice.md', 'mine\n');
      fxMessage(f, MSG_OK);
      const r = runGate(f, ['--cwd', f, '--message', MSG_OF(f)]);
      assert(r.code === 0, `expected exit 0, got ${r.code}: ${r.err}`);
      assert(r.err.includes('10 path(s)'), `dirt was not reported: ${r.err}`);
      assert(
        r.err.includes('TKT-900-other-lane'),
        'the foreign untracked path was not shown to the lane',
      );
      return 'exit=0 dirty=10 reported-not-blocking';
    },
  },
  {
    id: 'AC5-E3-NARROW-SWEEP-PASS',
    what: 'a total but NARROW sweep (one scope root) is not an E3 finding',
    run() {
      const f = newFixture('narrow-sweep');
      fxWrite(f, 'scripts/a.mjs', 'a\n');
      fxWrite(f, 'scripts/b.mjs', 'b\n');
      // Every tracked modification is staged — conjunct 1 of E3 ...
      fxGit(f, ['add', '-A']);
      // ... and unrelated untracked paths exist — conjunct 2 of E3 ...
      fxDirtyUntracked(f, 'docs/tickets/TKT-950-other-lane.md', 'foreign\n');
      fxMessage(f, MSG_OK);
      const r = runGate(f, ['--cwd', f, '--message', MSG_OF(f)]);
      assert(r.code === 0, `expected exit 0, got ${r.code}: ${r.err}`);
      assert(!r.err.includes('[E3]'), 'E3 fired on a single-scope-root sweep');
      return 'exit=0 conjunct-3 (scope roots > 1) withheld, dirt reported';
    },
  },
  {
    id: 'AC5-E3-RESIDUE-PRESENT-PASS',
    what: 'two scope roots with tracked residue left unstaged is E2, not E3',
    run() {
      const f = newFixture('residue-present');
      fxWrite(f, 'scripts/a.mjs', 'a\n');
      fxWrite(f, 'apps/web/b.tsx', 'b\n');
      // Another lane still has an unstaged tracked edit, so this WAS a
      // pathspec add and not a sweep: conjunct 1 of E3 is false.
      fxWrite(f, 'apps/web/base.ts', 'base\n');
      fxDirtyTracked(f, 'apps/web/base.ts', 'foreign edit\n');
      fxMessage(f, MSG_OK);
      const r = runGate(f, ['--cwd', f, '--message', MSG_OF(f)]);
      assert(r.code === 1, `expected exit 1, got ${r.code}`);
      assert(r.err.includes('[E2]'), 'E2 did not fire');
      assert(
        !r.err.includes('[E3]'),
        'E3 fired although a tracked modification was left unstaged',
      );
      return 'exit=1 finding=E2 only; E3 correctly withheld';
    },
  },
  {
    id: 'AC6-FAULT-COLLECT-FAIL-OPEN',
    what: 'an internal error before any check fails OPEN, loudly',
    run() {
      const f = newFixture('fault-collect');
      fxWrite(f, 'scripts/a.mjs', 'a\n');
      fxWrite(f, 'apps/web/b.tsx', 'b\n');
      fxMessage(f, MSG_OK);
      const args = ['--cwd', f, '--message', MSG_OF(f)];
      // The same fixture WITHOUT the fault is refused, so the fault is what
      // let it through and the fixture really was a finding.
      const clean = runGate(f, args);
      assert(clean.code === 1, 'the un-faulted fixture should be refused');
      const r = runGate(f, args, { CSPRNG_GATE_FAULT: 'collect' });
      assert(r.code === 0, `expected a fail-open exit 0, got ${r.code}`);
      assert(
        r.err.includes('INTERNAL ERROR, FAILING OPEN'),
        `no fail-open banner: ${r.err}`,
      );
      assert(
        !r.err.includes('[E2]') && !r.err.includes('[E1]'),
        'a finding survived an aborted run',
      );
      assert(
        r.err.includes('TKT-219b'),
        'the banner does not say which ticket to report the bug against',
      );
      return 'exit=0 banner=yes findings-emitted=0 (same fixture: exit 1 clean)';
    },
  },
  {
    id: 'AC6-FAULT-EVALUATE-FAIL-OPEN',
    what: 'an internal error after the read, before any finding, fails OPEN',
    run() {
      const f = newFixture('fault-evaluate');
      fxWrite(f, 'scripts/a.mjs', 'a\n');
      fxWrite(f, 'apps/web/b.tsx', 'b\n');
      fxMessage(f, MSG_NO_REFS);
      const args = ['--cwd', f, '--message', MSG_OF(f)];
      const clean = runGate(f, args);
      assert(clean.code === 1, 'the un-faulted fixture should be refused');
      const r = runGate(f, args, { CSPRNG_GATE_FAULT: 'evaluate' });
      assert(r.code === 0, `expected a fail-open exit 0, got ${r.code}`);
      assert(
        r.err.includes('INTERNAL ERROR, FAILING OPEN'),
        `no fail-open banner: ${r.err}`,
      );
      assert(
        !r.err.includes('[E1]') && !r.err.includes('[E2]'),
        'a finding survived an aborted run',
      );
      return 'exit=0 banner=yes findings-emitted=0 (same fixture: exit 1 clean)';
    },
  },
  {
    id: 'AC7-E4-BARE-REASON-BLOCKED',
    what: 'a bare token with no reason is NOT an override',
    run() {
      const f = newFixture('bare-override');
      fxWrite(f, 'scripts/a.mjs', 'a\n');
      fxWrite(f, 'apps/web/b.tsx', 'b\n');
      fxMessage(f, `${MSG_OK}\n${OVERRIDE_TOKEN}\n`);
      const r = runGate(f, ['--cwd', f, '--message', MSG_OF(f)]);
      assert(
        r.code === 1,
        `a reasonless override was accepted (exit ${r.code})`,
      );
      assert(r.err.includes('[E2]'), 'E2 was waived by a reasonless token');
      return 'exit=1 bare token refused; E2 stands';
    },
  },
  {
    id: 'AC8-NO-STAGED-PASS',
    what: 'nothing staged is not a finding — git refuses the commit itself',
    run() {
      const f = newFixture('nothing-staged');
      fxMessage(f, MSG_NO_REFS);
      const r = runGate(f, ['--cwd', f, '--message', MSG_OF(f)]);
      assert(r.code === 0, `expected exit 0, got ${r.code}: ${r.err}`);
      assert(
        r.err.includes('nothing is staged'),
        'the reason was not reported',
      );
      return 'exit=0 no-commit-to-judge';
    },
  },
  {
    id: 'AC9-NO-MESSAGE-UNEVALUATED',
    what: 'a pre-commit run (no message) still enforces E2 and admits E1 is unevaluated',
    run() {
      const f = newFixture('pre-commit-phase');
      fxWrite(f, 'scripts/a.mjs', 'a\n');
      fxWrite(f, 'apps/web/b.tsx', 'b\n');
      const r = runGate(f, ['--cwd', f]);
      assert(r.code === 1, `expected exit 1, got ${r.code}`);
      assert(r.err.includes('[E2]'), 'E2 did not fire without a message');
      assert(
        r.err.includes('E1-UNEVALUATED'),
        'E1 was not reported as unevaluated',
      );
      assert(
        r.err.includes('prepare-commit-msg'),
        'the reason E1 is unevaluated was not explained',
      );
      return 'exit=1 finding=E2; E1+E4 reported unevaluated, not guessed';
    },
  },
  {
    id: 'AC10-ADVISORY-REPORTS-NOT-BLOCKS',
    what: '--advisory prints the same finding and still exits 0 (the pre-commit phase)',
    run() {
      const f = newFixture('advisory-unit');
      fxWrite(f, 'scripts/a.mjs', 'a\n');
      fxWrite(f, 'apps/web/b.tsx', 'b\n');
      // The DEFAULT is asserted on the identical fixture first: --advisory must
      // not have quietly become the only behaviour.
      const strict = runGate(f, ['--cwd', f]);
      assert(
        strict.code === 1,
        `the default mode is no longer fail-closed (exit ${strict.code})`,
      );
      assert(strict.err.includes('[E2]'), 'default mode did not name E2');
      assert(
        strict.err.includes('BLOCKED (exit 1)'),
        'default mode no longer announces that it blocked',
      );
      const r = runGate(f, ['--cwd', f, '--advisory']);
      assert(r.code === 0, `expected exit 0, got ${r.code}`);
      assert(r.err.includes('[E2]'), 'advisory mode HID the E2 finding');
      assert(
        r.err.includes('ADVISORY'),
        'advisory mode did not label its own report',
      );
      assert(
        !r.err.includes('BLOCKED (exit 1)'),
        'advisory mode claimed the commit was blocked',
      );
      assert(
        r.out.includes('ADVISORY') && r.out.includes('FINDING=1'),
        'advisory mode did not report the count on stdout',
      );
      return 'default=exit 1 [E2] BLOCKED; --advisory=exit 0 [E2] printed';
    },
  },
  {
    id: 'AC11-ADVISORY-BOTH-HOOKS-OVERRIDE-LANDS',
    what: 'both hooks live: a two-root commit + Gate-Override LANDS (E4 reaches E2/E3)',
    run() {
      const f = newFixture('advisory-override');
      // Another lane's untracked residue, so E3 is armed alongside E2.
      fxDirtyUntracked(f, 'docs/tickets/TKT-900-other-lane.md', 'foreign\n');
      fxWrite(f, 'apps/core/x.go', 'package core\n');
      fxWrite(f, 'scripts/a.mjs', 'a\n');
      fxHooksLive(f);
      const msg =
        `${MSG_OK}\n${OVERRIDE_TOKEN} cross-cutting adoption, no single ` +
        'scope root\n';
      const r = fxCommit(f, ['commit', '-q', '-m', msg]);
      assert(r.status === 0, `the commit was refused: ${r.stderr ?? ''}`);
      const err = r.stderr ?? '';
      assert(err.includes('[OVERRIDE]'), `the waiver was not echoed: ${err}`);
      assert(
        err.includes('cross-cutting adoption, no single scope root'),
        'the recorded reason was not echoed for the audit trail',
      );
      const head = fxGit(f, ['rev-list', '--count', 'HEAD']).trim();
      assert(head === '2', `HEAD did not advance (${head})`);
      return `git-commit-exit=0 HEAD=${head} [OVERRIDE] echoed; pre-commit advisory`;
    },
  },
  {
    id: 'AC12-ADVISORY-BOTH-HOOKS-NO-OVERRIDE-BLOCKS',
    what: 'both hooks live: the same two-root commit with NO override is still refused',
    run() {
      const f = newFixture('advisory-no-waiver');
      fxDirtyUntracked(f, 'docs/tickets/TKT-900-other-lane.md', 'foreign\n');
      fxWrite(f, 'apps/core/x.go', 'package core\n');
      fxWrite(f, 'scripts/a.mjs', 'a\n');
      fxHooksLive(f);
      const r = fxCommit(f, ['commit', '-q', '-m', MSG_OK]);
      assert(
        r.status !== 0,
        'the commit was NOT refused — moving the binding point weakened it',
      );
      const err = r.stderr ?? '';
      // Both halves are asserted, so this cannot pass by the advisory phase
      // blocking (it cannot) or by the enforcing phase never running (it must).
      assert(
        err.includes('ADVISORY'),
        `the advisory pre-commit phase never reported: ${err}`,
      );
      assert(
        err.includes('BLOCKED (exit 1)'),
        `the refusal did not come from the commit-msg phase: ${err}`,
      );
      assert(err.includes('[E2]'), `no E2 finding was named: ${err}`);
      const head = fxGit(f, ['rev-list', '--count', 'HEAD']).trim();
      assert(head === '1', `HEAD moved despite the refusal (${head})`);
      return (
        `git-commit-exit=${r.status} [E2] refused-in=commit-msg ` +
        `HEAD-unchanged=${head}`
      );
    },
  },
  {
    id: 'AC13-HELP-NAMES-ADVISORY-FLAG',
    what: '--help documents --advisory and names the phase that enforces',
    run() {
      const r = runGate(HERE, ['--help']);
      assert(r.code === 0, `expected exit 0, got ${r.code}`);
      assert(
        r.out.includes(ADVISORY_FLAG),
        '--help does not document the flag',
      );
      assert(
        r.out.includes('commit-msg'),
        '--help does not name the phase that enforces fail-closed',
      );
      assert(
        r.out.includes(OVERRIDE_TOKEN),
        '--help does not tie the flag to the override token',
      );
      assert(
        r.out.includes('--no-verify'),
        '--help does not say what --advisory exists to avoid',
      );
      return 'exit=0 documents=--advisory enforcing-phase=commit-msg';
    },
  },
];

function selfTest() {
  const started = process.hrtime.bigint();
  console.log(
    [
      'atomic-commit gate — self-test',
      `  ${SELF_TEST_CASES.length} cases, each in a throwaway repo under ${TMP_ROOT}`,
      "  This repository's index, working tree, HEAD and refs are never touched:",
      '  every git invocation is guarded to a fixture root, and every fixture is',
      '  removed when the run ends.',
      '',
    ].join('\n'),
  );

  const results = [];
  for (const c of SELF_TEST_CASES) {
    let ok = true;
    let detail = '';
    try {
      detail = c.run();
    } catch (err) {
      ok = false;
      detail = err.message;
    }
    results.push({ id: c.id, ok });
    console.log(`  ${ok ? 'PASS' : 'FAIL'}  ${pad(c.id, 34)} ${detail}`);
    if (!ok) console.log(`  ${pad('', 38)}case: ${c.what}`);
  }

  const failed = results.filter((r) => !r.ok);
  for (const root of fixtures) rmSync(root, { recursive: true, force: true });

  const ms = Number(process.hrtime.bigint() - started) / 1e6;
  console.log('');
  console.log(
    `TOTALS  cases=${results.length}  passed=${results.length - failed.length}` +
      `  failed=${failed.length}  fixtures-removed=${fixtures.length}  ` +
      `${ms.toFixed(0)}ms`,
  );
  console.log(
    failed.length === 0
      ? 'VERDICT: PASS — every blocked case blocked, every allowed shape ' +
          'passed, and no fixture outlived the run.'
      : `VERDICT: FAIL — ${failed.map((f) => f.id).join(', ')}`,
  );
  return failed.length === 0 ? EXIT_OK : EXIT_FINDING;
}

// ---------------------------------------------------------------------------
// entry
// ---------------------------------------------------------------------------

// The self-test runs OUTSIDE the fail-open handler on purpose: a broken
// self-test must not be able to report green by exiting 0.
const options = parseArgs(process.argv.slice(2));

if (options.selfTest) {
  process.exit(selfTest());
}

try {
  main(options);
} catch (err) {
  failOpen(err);
  process.exit(EXIT_OK);
}
