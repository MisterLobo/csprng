#!/usr/bin/env node
// gate-ticket-index-order.mjs — asserts ticket rows in docs/tickets/README.md
// are listed in ascending order by ticket ID.
//
// Sort key: numeric ID first, then the suffix pair (length, string). A row with
// no suffix (the parent) sorts before its lettered children, and (length,
// string) gives a…z, aa, ab without a hardcoded alphabet.
//
// One violation class blocks: F1, an adjacent pair where the earlier row's key
// is greater than the later row's — the later row is named with both IDs and
// its line number. Repeated full IDs are not this gate's rule; a separate gate
// owns uniqueness. Non-row lines are counted as SKIPPED, never as violations.
//
// Adoption measurement (full scan): 654 rows recognized, 0 descending
// adjacencies — the strict check is green on its first run, so every later
// finding is a regression.
//
// Read-only: the gate reports and exits; it never rewrites the index.
//
// Usage:
//   node scripts/gate-ticket-index-order.mjs [--staged] [--quiet]
//   node scripts/gate-ticket-index-order.mjs --self-test
//   node scripts/gate-ticket-index-order.mjs --help
//
// Exit codes:
//   0  no out-of-order adjacency (including an empty scan)
//   1  at least one out-of-order adjacency
//   2  usage error or unreadable input

import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const README = resolve('docs/tickets/README.md');

/** A row: `| [TKT-<digits><letters>](...) | ... |`, ignoring the rest. */
const RE_ROW = /^\| \[TKT-(\d+)([a-z]*)\]/;

/**
 * Parse a line into `{ num, suffix, id }`, or `null` when it is not a ticket
 * row. The ID is rebuilt from the captures so diagnostics name the row exactly
 * as written.
 */
function parseRow(line) {
  const m = RE_ROW.exec(line);
  if (!m) return null;
  return {
    num: Number(m[1]),
    suffix: m[2],
    id: `TKT-${m[1]}${m[2]}`,
  };
}

/** Compare two parsed rows by the fixed key; negative means a sorts first. */
function compareRows(a, b) {
  if (a.num !== b.num) return a.num - b.num;
  if (a.suffix.length !== b.suffix.length) {
    return a.suffix.length - b.suffix.length;
  }
  if (a.suffix < b.suffix) return -1;
  if (a.suffix > b.suffix) return 1;
  return 0;
}

/**
 * Classify a set of lines: recognized rows in file order, a SKIPPED count for
 * every non-row line, and the F1 findings. Duplicate full IDs are deliberately
 * NOT a finding here (uniqueness belongs to another gate), so an equal-key
 * adjacency stays clean in the corpus scan.
 */
function scanLines(lines) {
  const rows = [];
  let skipped = 0;
  for (let i = 0; i < lines.length; i += 1) {
    const parsed = parseRow(lines[i]);
    if (parsed === null) {
      skipped += 1;
      continue;
    }
    rows.push({ ...parsed, line: i + 1 });
  }

  const findings = [];
  for (let i = 1; i < rows.length; i += 1) {
    const prev = rows[i - 1];
    const curr = rows[i];
    if (compareRows(prev, curr) > 0) {
      findings.push({
        cls: 'F1',
        message:
          `F1 out-of-order row: ${curr.id} at line ${curr.line} follows ` +
          `${prev.id} at line ${prev.line}`,
      });
    }
  }
  return { rows, skipped, findings };
}

/**
 * Group rows by their full key and return the groups holding more than one
 * row. Used only by the self-test to classify a repeated ID as F2; the corpus
 * scan never calls it.
 */
function findRepeatedIds(rows) {
  const groups = new Map();
  for (const row of rows) {
    if (!groups.has(row.id)) groups.set(row.id, []);
    groups.get(row.id).push(row);
  }
  return [...groups.values()].filter((group) => group.length > 1);
}

// ---------------------------------------------------------------------------
// self-test — in-process fixtures, no filesystem
// ---------------------------------------------------------------------------

function selfTest() {
  let failures = 0;
  const check = (token, ok) => {
    if (ok) {
      console.log(`  ok  ${token}`);
    } else {
      failures += 1;
      console.error(`  FAIL ${token}`);
    }
  };
  const line = (id) => `| [${id}](${id}.md) | draft |`;

  // Ascending pairs: each token is also the AC-visible fixture name.
  const ascending = [
    ['TKT-9<TKT-10', 'TKT-9', 'TKT-10'],
    ['TKT-100<TKT-100a', 'TKT-100', 'TKT-100a'],
    ['TKT-100z<TKT-100aa', 'TKT-100z', 'TKT-100aa'],
    ['TKT-100aa<TKT-100ab', 'TKT-100aa', 'TKT-100ab'],
  ];
  for (const [token, first, second] of ascending) {
    const result = scanLines([line(first), line(second)]);
    check(token, result.rows.length === 2 && result.findings.length === 0);
  }

  // A descending pair is classified F1 and names both IDs.
  const descending = scanLines([line('TKT-10'), line('TKT-9')]);
  check(
    'F1',
    descending.findings.length === 1 &&
      descending.findings[0].cls === 'F1' &&
      descending.findings[0].message.includes('TKT-9') &&
      descending.findings[0].message.includes('TKT-10'),
  );

  // A repeated full ID is F2 in this fixture only, never a corpus blocker.
  const repeated = scanLines([line('TKT-100a'), line('TKT-100a')]);
  check(
    'F2',
    findRepeatedIds(repeated.rows).length === 1 &&
      repeated.findings.length === 0,
  );

  // A malformed row is skipped and counted, never a finding.
  const malformed = scanLines(['| not-a-ticket | draft |']);
  check(
    'malformed row skipped',
    malformed.skipped === 1 &&
      malformed.rows.length === 0 &&
      malformed.findings.length === 0,
  );

  // An empty scan (header and separator only) is clean.
  const empty = scanLines(['| Ticket | Status |', '| --- | --- |']);
  check(
    'empty scan clean',
    empty.rows.length === 0 && empty.findings.length === 0,
  );

  if (failures > 0) {
    console.error(`SELF-TEST: FAIL — ${failures} fixture(s) wrong`);
    process.exit(1);
  }
  console.log(
    'SELF-TEST PASS — 8 fixtures (4 ascending, F1, F2, skipped, empty)',
  );
  process.exit(0);
}

// ---------------------------------------------------------------------------
// scan
// ---------------------------------------------------------------------------

/** True when the index is among the added/copied/modified staged paths. */
function readmeIsStaged() {
  const out = execFileSync(
    'git',
    ['diff', '--cached', '--name-only', '--diff-filter=ACM'],
    { encoding: 'utf8' },
  );
  return out
    .split('\n')
    .map((path) => path.trim())
    .filter(Boolean)
    .includes('docs/tickets/README.md');
}

function printReport(result, quiet) {
  if (!quiet) {
    for (const finding of result.findings) console.log(finding.message);
  }
  console.log(
    `TOTALS SCANNED=${result.rows.length} SKIPPED=${result.skipped} ` +
      `VIOLATIONS=${result.findings.length}`,
  );
  if (result.findings.length > 0) {
    console.log('VERDICT: FAIL');
    process.exit(1);
  }
  console.log('VERDICT: PASS');
  process.exit(0);
}

function main(staged, quiet) {
  if (staged) {
    let present;
    try {
      present = readmeIsStaged();
    } catch (err) {
      console.error(`ERROR: cannot list staged paths: ${err.message}`);
      process.exit(2);
    }
    if (!present) {
      // Nothing to judge: an empty staged scan is a clean scan.
      printReport({ rows: [], skipped: 0, findings: [] }, quiet);
    }
  }

  let text;
  try {
    text = readFileSync(README, 'utf8');
  } catch (err) {
    console.error(`ERROR: cannot read ${README}: ${err.message}`);
    process.exit(2);
  }
  printReport(scanLines(text.split('\n')), quiet);
}

// ---------------------------------------------------------------------------
// argument dispatch
// ---------------------------------------------------------------------------

const args = process.argv.slice(2);
if (args.includes('--help')) {
  console.log(
    'usage: node scripts/gate-ticket-index-order.mjs ' +
      '[--staged] [--quiet] | --self-test | --help\n\n' +
      'Asserts the ticket rows in docs/tickets/README.md ascend by ticket ID: ' +
      'numeric ID first, then (suffix length, suffix string) with the parent ' +
      'before its children. F1 names an out-of-order row and its line number. ' +
      'Read-only: reports and exits, never rewrites the index.\n\n' +
      '--staged  check working-tree bytes only when the index is staged\n' +
      '--quiet   suppress per-finding lines; always print the totals\n' +
      'Exit 0 = pass (including an empty scan), 1 = violation, 2 = usage error.',
  );
  process.exit(0);
} else if (args.includes('--self-test')) {
  selfTest();
} else {
  const unknown = args.filter((arg) => arg !== '--staged' && arg !== '--quiet');
  if (unknown.length > 0) {
    console.error(`ERROR: unknown argument(s): ${unknown.join(' ')}`);
    console.error(
      'usage: node scripts/gate-ticket-index-order.mjs ' +
        '[--staged] [--quiet] | --self-test | --help',
    );
    process.exit(2);
  }
  main(args.includes('--staged'), args.includes('--quiet'));
}
