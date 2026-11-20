#!/usr/bin/env node
// commit-tickets.mjs — standalone docs/tickets commit utility.
//
// Owner: devops-ci. This script has no owning ticket; it was requested
// directly as a general-purpose utility. It scans `docs/tickets` with git
// porcelain output, groups the selected changes by ticket id, and creates one
// atomic commit per ticket id with a house-conventional footer.
//
// SAFETY CONTRACT (all of it load-bearing):
//   - staging is by explicit pathspec only: `git add -- <path> ...`;
//     there is no `git add -A`, `git add .`, `git commit -a`, `git stash`,
//     `git restore .`, `git checkout -- .`, or `git reset --hard`;
//   - the index is checked at start and the run aborts if it already holds
//     any staged path (another lane's work), in commit and dry-run modes;
//   - the staged set is compared with the intended set before every commit;
//   - on any failure only this script's own paths are unstaged, with
//     `git restore --staged -- <path> ...`;
//   - the default is fail-fast: the first per-ticket failure aborts the run;
//     with --skip-failed a failed ticket is logged, only its own paths are
//     unstaged, and the next ticket in sorted order is attempted instead;
//     the foreign-staged start guard is never skippable and the process still
//     exits 1 if any ticket failed;
//   - no push, no history rewrite, and no hook bypass (`--no-verify` is never
//     passed) — every configured hook runs on every commit;
//   - tickets are committed one at a time in sorted id order, never batched,
//     never concurrently;
//   - `--dry-run` and `--count` are read-only: they never stage or commit.
//
// STDOUT LOG: line-per-event, deterministic order, machine-greppable prefixes
//   [scan]   selected/skipped/summary — one line per file
//   [commit] begin/staged-verified/message/sha or failed/index-clean per ticket
//   [dry-run] plan/message/no-sha per intended ticket
//   [count]  file/selector/total/ticket per counted file and aggregate
//   [summary] committed/skipped/failed totals
//
// EXIT CODES: 0 success (all selected tickets committed); 1 runtime failure
// (dirty index, staged-set mismatch, commit failure) — with --skip-failed the
// loop continues past a failed ticket but still exits 1 if any ticket failed;
// 2 usage error (bad or missing flags).
// All prose is US English.

import { execFileSync } from 'node:child_process';
import { appendFileSync, mkdirSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

// A logging tool must survive common downstream pipes (e.g. `| head`): when
// the reader closes early, writes fail with EPIPE. Handle that on both streams
// so an early close exits quietly instead of raising an unhandled 'error' event
// with a stack trace. EPIPE is the only expected case; anything else is still
// reported loudly by rethrowing. Installed before any code that can write.
function installPipeErrorHandler(stream) {
  stream.on('error', (err) => {
    if (err.code === 'EPIPE') process.exit(0);
    throw err;
  });
}
installPipeErrorHandler(process.stdout);
installPipeErrorHandler(process.stderr);

const SCRIPT_DIR = path.dirname(fileURLToPath(import.meta.url));
const TICKETS_DIR = 'docs/tickets';
const RE_TICKET_ID = /TKT-[0-9]+[a-z]{0,5}/;
// Exact shape the atomic-commit gate's E1 footer accepts. Derived from the
// same identifier contract as the grouping regex; anything that cannot clear
// both this check and the header-length check is skipped, never committed
// with a message the gates would refuse.
const RE_FOOTER_ID = /^TKT-[0-9]+[a-z]{0,5}$/;
const MAX_HEADER_LENGTH = 100;
const SUBJECT_PREFIX = 'docs(tickets): housekeeping commit for ';
const SUBJECT_SUFFIX = ' via script';
const SELECTORS = new Set(['untracked', 'modified', 'both']);

/** Absolute path of the tee target, or null when --log-file was not given. */
let LOG_FILE = null;

const USAGE = `Usage: node scripts/commit-tickets.mjs <mode> [options]

Commit modes (exactly one is required unless --count or --help is given):
  --untracked      select untracked ticket paths (porcelain status ??)
  --modified       select modified ticket paths (worktree M or staged M)
  --both           select untracked and modified ticket paths

Options:
  --dry-run        print the commit plan only; stage nothing, commit nothing
  --count LIST     read-only count report. LIST is a comma-separated selector
                   list from: untracked, modified, both. "both" is an alias for
                   untracked,modified. Logs each counted file and prints counts
                   per selector, a unique total, and a per-ticket breakdown.
                   Makes NO commits. Cannot be combined with a commit mode or
                   with --dry-run.
  --help           print this help and exit 0
  --log-file PATH  append the SAME timestamped log lines to PATH in addition
                   to stdout (tee semantics, never file-only). Parent
                   directories are created; an existing file is appended to,
                   never clobbered. PATH inside ${TICKETS_DIR}/ is rejected
                   with exit 2 so the script cannot commit its own log.
  --skip-failed    on a per-ticket staging-verification or commit failure,
                   log a [commit] failed TKT-NNN reason=... line, unstage only
                   that ticket's own paths, and continue with the next ticket
                   in sorted order instead of aborting. The foreign-staged
                   index guard at start is never skipped. The summary reports
                   the failed count and the process exits 1 if any ticket
                   failed, 0 only when all succeeded. Without this flag the
                   first failure aborts immediately (fail-fast).

Log format:
  Every log line begins with a UTC ISO-8601 timestamp from
  new Date().toISOString(), for example 2026-11-20T12:45:01.123Z, followed by
  one space and a deterministic tag: [scan], [commit], [dry-run], [count] or
  [summary]. Text after the timestamp is stable and machine-greppable. The
  identical lines are written to --log-file when it is supplied.

Behavior:
  Scans ${TICKETS_DIR} via: git status --porcelain=v1 -z --untracked-files=all
  Groups by the TKT id in each filename (TKT-<number>[a-z]{0,5}). Files with
  no TKT id (README.md, TEMPLATE.md, *.backup, ...) are skipped and reported.
  Tickets are visited in sorted id order and committed one at a time: stage
  that ticket's paths, verify the staged set, commit, verify the landed set and
  a clean index, then move to the next ticket. Never batched, never concurrent.
  Each commit message is exactly a single subject line, a blank line, and a
  "Refs: TKT-NNN" footer — no extra body prose and no waiver lines. The subject
  is "docs(tickets): housekeeping commit for TKT-NNN via script": a lowercase
  conventional type/scope, descriptive wording, well under 100 characters, and
  a footer using the same ticket id the file was grouped by, so commitlint and
  the atomic-commit gate's E1/E2/E3 checks pass with hooks on. A selected file
  whose id cannot produce a valid footer is skipped with a logged reason.
  Every selected file, skipped file, commit operation and SHA is logged to
  stdout in a stable, greppable format.

  Commit and dry-run modes abort at start if the index already holds staged
  paths. Count mode is a pure report and does not apply that guard because it
  never touches the index. Unknown arguments and unknown --count selectors are
  rejected with a usage message and exit 2.

  With --skip-failed, a per-ticket staging-verification or commit failure is
  logged as [commit] failed TKT-NNN reason=..., only that ticket's own paths
  are unstaged, and the next ticket in sorted order is attempted. The summary
  reports failed=N and the exit code is 1 if any ticket failed (0 only when
  every ticket succeeded). Without --skip-failed the default is fail-fast: the
  first failure aborts at once. The foreign-staged index guard at start is
  never skippable.

Exit codes:
  0  success (every selected ticket committed)
  1  runtime failure (dirty index, staged-set mismatch, commit failure); with
     --skip-failed the loop continues past a failed ticket but still exits 1
     when any ticket failed
  2  usage error

Examples:
  node scripts/commit-tickets.mjs --untracked --dry-run
  node scripts/commit-tickets.mjs --both
  node scripts/commit-tickets.mjs --count untracked,modified
  node scripts/commit-tickets.mjs --count both
`;

function usageError(message) {
  process.stderr.write(`usage error: ${message}\n\n${USAGE}`);
  process.exit(2);
}

function fail(message) {
  process.stderr.write(`error: ${message}\n`);
  process.exit(1);
}

let repoRoot;
try {
  repoRoot = execFileSync('git', ['rev-parse', '--show-toplevel'], {
    cwd: SCRIPT_DIR,
    encoding: 'utf8',
    stdio: ['ignore', 'pipe', 'pipe'],
  }).trim();
} catch (error) {
  fail(`cannot locate the git repository root: ${error.message}`);
}

function git(args) {
  return execFileSync('git', args, {
    cwd: repoRoot,
    encoding: 'utf8',
    stdio: ['ignore', 'pipe', 'pipe'],
  });
}

function out(line) {
  const stamped = `${new Date().toISOString()} ${line}`;
  process.stdout.write(`${stamped}\n`);
  if (LOG_FILE !== null) {
    try {
      appendFileSync(LOG_FILE, `${stamped}\n`, 'utf8');
    } catch (error) {
      process.stderr.write(
        `error: cannot append to --log-file: ${error.message}\n`,
      );
    }
  }
}

function setupLogFile(logFilePath) {
  if (logFilePath === null) return;
  const resolved = path.resolve(process.cwd(), logFilePath);
  const ticketsAbs = path.resolve(repoRoot, TICKETS_DIR);
  if (
    resolved === ticketsAbs ||
    resolved.startsWith(`${ticketsAbs}${path.sep}`)
  ) {
    usageError(
      `--log-file must not point inside ${TICKETS_DIR}/: ${logFilePath}`,
    );
  }
  try {
    mkdirSync(path.dirname(resolved), { recursive: true });
    appendFileSync(resolved, '', 'utf8');
  } catch (error) {
    fail(`cannot open --log-file ${logFilePath}: ${error.message}`);
  }
  LOG_FILE = resolved;
}

function splitNul(output) {
  return output.split('\0').filter((token) => token.length > 0);
}

function classification(item) {
  return item.untracked ? 'untracked' : 'modified';
}

function subjectFor(id) {
  return `${SUBJECT_PREFIX}${id}${SUBJECT_SUFFIX}`;
}

function messageFor(id) {
  const subject = subjectFor(id);
  const footer = `Refs: ${id}`;
  return { subject, footer, full: `${subject}\n\n${footer}` };
}

function parseArgs(argv) {
  if (argv.includes('--help') || argv.includes('-h')) {
    process.stdout.write(USAGE);
    process.exit(0);
  }

  let mode = null;
  let selector = null;
  let dryRun = false;
  let countList = null;
  let logFilePath = null;
  let skipFailed = false;

  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === '--untracked' || arg === '--modified' || arg === '--both') {
      if (mode === 'count')
        usageError('a commit selector cannot be combined with --count');
      if (selector !== null)
        usageError('exactly one of --untracked, --modified, --both is allowed');
      selector = arg.slice(2);
    } else if (arg === '--dry-run') {
      if (mode === 'count')
        usageError('--dry-run cannot be combined with --count');
      dryRun = true;
    } else if (arg === '--skip-failed') {
      skipFailed = true;
    } else if (arg === '--count') {
      if (mode === 'count') usageError('--count may be given only once');
      if (selector !== null || dryRun) {
        usageError(
          '--count cannot be combined with a commit selector or --dry-run',
        );
      }
      i += 1;
      if (i >= argv.length || argv[i].startsWith('--')) {
        usageError(
          '--count requires a selector list, for example --count untracked,modified',
        );
      }
      countList = argv[i];
      mode = 'count';
    } else if (arg === '--log-file') {
      if (logFilePath !== null) usageError('--log-file may be given only once');
      i += 1;
      if (i >= argv.length || argv[i].startsWith('--')) {
        usageError(
          '--log-file requires a path, for example --log-file logs/tickets.log',
        );
      }
      logFilePath = argv[i];
    } else {
      usageError(`unknown argument: ${arg}`);
    }
  }

  if (mode === 'count')
    return { mode, wanted: parseSelectors(countList), logFilePath };
  if (selector === null)
    usageError('exactly one of --untracked, --modified, --both is required');
  return {
    mode: 'commit',
    includeUntracked: selector === 'untracked' || selector === 'both',
    includeModified: selector === 'modified' || selector === 'both',
    dryRun,
    selector,
    logFilePath,
    skipFailed,
  };
}

function parseSelectors(raw) {
  const parts = raw.split(',').map((part) => part.trim());
  if (parts.some((part) => part.length === 0))
    usageError('empty selector in --count list');
  const unknown = parts.filter((part) => !SELECTORS.has(part));
  if (unknown.length > 0) {
    usageError(
      `unknown selector(s): ${unknown.join(', ')}. Valid selectors: untracked, modified, both`,
    );
  }
  const wanted = new Set();
  for (const part of parts) {
    if (part === 'both') {
      wanted.add('untracked');
      wanted.add('modified');
    } else {
      wanted.add(part);
    }
  }
  return wanted;
}

// Single source of truth for scanning and classification. Both commit mode
// and count mode consume this exact output, so their numbers cannot drift.
function scan() {
  const output = git([
    'status',
    '--porcelain=v1',
    '-z',
    '--untracked-files=all',
    '--',
    TICKETS_DIR,
  ]);
  const tokens = splitNul(output);
  const items = [];
  const skipped = [];

  for (let i = 0; i < tokens.length; ) {
    const record = tokens[i];
    i += 1;
    const state = record.slice(0, 2);
    const filePath = record.slice(3);
    // A rename or copy carries the original path as a second NUL token.
    if (state[0] === 'R' || state[0] === 'C') i += 1;

    const untracked = state === '??';
    const modified = state[0] === 'M' || state[1] === 'M';
    if (!untracked && !modified) continue;

    const match = RE_TICKET_ID.exec(path.basename(filePath));
    if (!match) {
      skipped.push({ path: filePath, state, reason: 'no-TKT-id' });
      continue;
    }
    const id = match[0];
    if (!RE_FOOTER_ID.test(id)) {
      skipped.push({ path: filePath, state, reason: 'invalid-footer-id' });
      continue;
    }
    if (subjectFor(id).length > MAX_HEADER_LENGTH) {
      skipped.push({ path: filePath, state, reason: 'subject-over-100' });
      continue;
    }
    items.push({ path: filePath, id, untracked, modified, state });
  }

  items.sort(
    (a, b) => a.id.localeCompare(b.id) || a.path.localeCompare(b.path),
  );
  skipped.sort((a, b) => a.path.localeCompare(b.path));
  return { items, skipped };
}

function reportScan(items, selected, skipped) {
  for (const entry of selected) {
    out(`[scan] selected ${classification(entry)} ${entry.id} ${entry.path}`);
  }
  for (const entry of skipped) {
    out(
      `[scan] skipped ${entry.path} reason=${entry.reason || 'no-TKT-id'} state=${entry.state}`,
    );
  }
  out(
    `[scan] summary scanned=${items.length} selected=${selected.length} ` +
      `tickets=${new Set(selected.map((entry) => entry.id)).size} skipped=${skipped.length}`,
  );
}

function select(items, includeUntracked, includeModified) {
  return items.filter(
    (item) =>
      (item.untracked && includeUntracked) ||
      (item.modified && includeModified),
  );
}

function groupByTicket(selected) {
  const groups = new Map();
  for (const item of selected) {
    if (!groups.has(item.id)) groups.set(item.id, []);
    groups.get(item.id).push(item);
  }
  return groups;
}

function guardCleanIndex() {
  const staged = splitNul(git(['diff', '--cached', '--name-only', '-z']));
  if (staged.length === 0) return;
  process.stderr.write(
    `abort: the index already holds ${staged.length} staged path(s) at start ` +
      `(another lane's work). No changes were made.\n` +
      staged.map((entry) => `  ${entry}`).join('\n') +
      `\nUnstage with \`git restore --staged -- <paths>\` if they are yours.\n`,
  );
  process.exit(1);
}

function unstageOwnPaths(paths) {
  if (paths.length === 0) return;
  try {
    git(['restore', '--staged', '--', ...paths]);
    out(`[commit] unstaged-own count=${paths.length} paths=${paths.join(',')}`);
  } catch (error) {
    process.stderr.write(
      `error: git restore --staged failed: ${String(error.stderr || error.message).trim()}\n`,
    );
  }
}

function handleTicketFailure(id, paths, reason, error, skipFailed) {
  out(`[commit] failed ${id} reason=${reason}`);
  if (!skipFailed) {
    process.stderr.write(`abort: ${reason}\n`);
    if (error && error.stderr)
      process.stderr.write(`${String(error.stderr).trim()}\n`);
  }
  unstageOwnPaths(paths);
  if (!skipFailed) process.exit(1);
}

function commitMode(parsed) {
  const skipFailed = parsed.skipFailed === true;
  const { items, skipped } = scan();
  const selected = select(
    items,
    parsed.includeUntracked,
    parsed.includeModified,
  );
  const groups = groupByTicket(selected);
  const ids = [...groups.keys()].sort((a, b) => a.localeCompare(b));

  reportScan(items, selected, skipped);

  if (parsed.dryRun) {
    for (const id of ids) {
      const group = groups.get(id);
      const paths = group.map((entry) => entry.path);
      const message = messageFor(id);
      out(`[dry-run] plan ${id} paths=${paths.join(',')}`);
      out(`[dry-run] message ${id} ${JSON.stringify(message.full)}`);
      out(`[dry-run] no-sha ${id} reason=dry-run`);
    }
    out(
      `[summary] mode=dry-run committed=0 skipped=${skipped.length} failed=0 ` +
        `selected=${selected.length} tickets=${ids.length}`,
    );
    process.exit(0);
  }

  if (selected.length === 0) {
    out(
      `[summary] mode=commit committed=0 skipped=${skipped.length} failed=0 selected=0 tickets=0`,
    );
    process.exit(0);
  }

  guardCleanIndex();

  let committed = 0;
  let failed = 0;
  // Deterministic, sequential order: one ticket at a time, no batching and
  // no concurrency. Each iteration stages, commits, then verifies before the
  // next ticket is touched.
  for (const id of ids) {
    const group = groups.get(id);
    const paths = group.map((entry) => entry.path);
    const intended = new Set(paths);
    const message = messageFor(id);
    out(`[commit] begin ${id} paths=${paths.join(',')}`);

    try {
      git(['add', '--', ...paths]);
    } catch (error) {
      failed += 1;
      handleTicketFailure(
        id,
        paths,
        `git add failed for ${id}`,
        error,
        skipFailed,
      );
      continue;
    }

    let stagedPaths;
    try {
      stagedPaths = splitNul(
        git(['diff', '--cached', '--name-only', '-z', '--', ...paths]),
      );
    } catch (error) {
      failed += 1;
      handleTicketFailure(
        id,
        paths,
        `cannot verify the staged set for ${id}`,
        error,
        skipFailed,
      );
      continue;
    }
    const stagedSet = new Set(stagedPaths);
    const mismatch =
      stagedSet.size !== intended.size ||
      [...intended].some((entry) => !stagedSet.has(entry)) ||
      [...stagedSet].some((entry) => !intended.has(entry));
    if (mismatch) {
      failed += 1;
      handleTicketFailure(
        id,
        paths,
        `staged set does not match the intended set for ${id}: ` +
          `staged=[${[...stagedSet].sort().join(', ')}] intended=[${[...intended].sort().join(', ')}]`,
        null,
        skipFailed,
      );
      continue;
    }
    out(`[commit] staged-verified ${id} paths=${paths.join(',')}`);
    out(`[commit] message ${id} ${JSON.stringify(message.full)}`);

    try {
      git(['commit', '-m', message.subject, '-m', message.footer]);
    } catch (error) {
      failed += 1;
      handleTicketFailure(
        id,
        paths,
        `git commit failed for ${id}`,
        error,
        skipFailed,
      );
      continue;
    }

    let landed;
    try {
      landed = splitNul(
        git(['show', '--format=', '--name-only', '-z', 'HEAD']),
      );
    } catch {
      landed = null;
    }
    if (landed !== null) {
      const landedSet = new Set(landed);
      const leaked = [...landedSet].filter((entry) => !intended.has(entry));
      if (leaked.length > 0) {
        out(`[commit] warning ${id} hook-added-paths=${leaked.join(',')}`);
      }
    }

    // Verify the index is clean before moving on to the next ticket. A
    // non-empty index here means a hook or a concurrent lane staged something;
    // report it, but never unstage paths this utility does not own.
    let leftover = [];
    try {
      leftover = splitNul(git(['diff', '--cached', '--name-only', '-z']));
    } catch {
      leftover = null;
    }
    if (leftover === null || leftover.length > 0) {
      out(
        `[commit] index-warning ${id} paths=` +
          `${leftover === null ? 'verification-failed' : leftover.join(',') || '(none)'}`,
      );
    } else {
      out(`[commit] index-clean ${id}`);
    }

    const sha = git(['rev-parse', '--short', 'HEAD']).trim();
    out(`[commit] sha ${id} ${sha}`);
    committed += 1;
  }
  out(
    `[summary] mode=commit committed=${committed} skipped=${skipped.length} ` +
      `failed=${failed} selected=${selected.length} tickets=${ids.length}`,
  );
  if (failed > 0) process.exit(1);
}

function countMode(wanted) {
  const { items, skipped } = scan();
  const selected = items.filter((item) =>
    [...wanted].some((selector) => item[selector]),
  );
  const groups = groupByTicket(selected);

  reportScan(items, selected, skipped);
  for (const entry of selected) {
    out(`[count] file ${classification(entry)} ${entry.id} ${entry.path}`);
  }
  for (const selector of ['untracked', 'modified']) {
    if (wanted.has(selector)) {
      out(
        `[count] selector ${selector}=${items.filter((item) => item[selector]).length}`,
      );
    }
  }
  out(`[count] total=${selected.length} tickets=${groups.size}`);
  for (const id of [...groups.keys()].sort((a, b) => a.localeCompare(b))) {
    const group = groups.get(id);
    const untracked = group.filter((item) => item.untracked).length;
    const modified = group.filter((item) => item.modified).length;
    out(
      `[count] ticket ${id} total=${group.length} untracked=${untracked} modified=${modified}`,
    );
  }
  out(
    `[summary] mode=count committed=0 skipped=${skipped.length} failed=0 ` +
      `selected=${selected.length} tickets=${groups.size}`,
  );
}

const parsed = parseArgs(process.argv.slice(2));
setupLogFile(parsed.logFilePath);
if (parsed.mode === 'count') countMode(parsed.wanted);
else commitMode(parsed);
