#!/usr/bin/env node
// TKT-365c / ADR-012e §Ratified pin — the amount-class diff gate v1.
// Ratified 2026-11-15 (user — "adopt"); implemented at the 365c build.
//
// What it does: greps the diff between the last release tag and HEAD
// against the policy artefact, matching amount-class cells ONLY
// (unit_amount / currency / interval / interval_count / metadata
// plan_key). Any hit blocks the pipeline until a product + lead
// ratification pair attaches to the artefact file ("product proposes,
// user ratifies" made enforceable).
//
// FAIL-CLOSED, ALWAYS: no git tag exists (or no tagged baseline
// resolves) at the time the gate runs ⇒ exit 1, never a green pass.
// This is the named at-dispatch obligation from backend-lead's review
// of ADR-012e (promotion record 2026-11-15T16:45:07+08:00; acceptance
// 34f9de52; ADR-012e Deferred D-5). The demonstration of the block is
// owed at the wiring commit — it is recorded in TKT-365c, not papered
// over.
//
// Not wired into .husky/pre-commit: at a zero-tag HEAD it would red
// every commit regardless of content. CI/release-path wiring is the
// deploy ruling's act (not-decided #4).
//
// Read-only. Never writes the tree. Never green-passes without a
// tagged baseline. Exit codes: 0 = clean · 1 = blocked · 2 = usage.
import { execFileSync } from 'node:child_process';

const argv = process.argv.slice(2);
let path = 'infrastructure/catalogue/artefacts.json';
let idx = 0;
while (idx < argv.length) {
  if (argv[idx] === '--path') {
    path = argv[idx + 1];
    if (!path) usage('--path requires a value');
    idx += 2;
    continue;
  }
  if (argv[idx] === '--help' || argv[idx] === '-h') {
    usage('');
  }
  usage(`unknown flag: ${argv[idx]}`);
}

function usage(msg) {
  if (msg) console.error(`gate-amount-class-diff: ${msg}`);
  console.error(
    'usage: node scripts/gate-amount-class-diff.mjs [--path <artefact>]',
  );
  process.exit(2);
}

function git(args) {
  return execFileSync('git', args, {
    encoding: 'utf8',
    maxBuffer: 64 * 1024 * 1024,
  });
}

// 1. Resolve the tagged baseline — the most recent ref tag by creation date.
let tags = [];
try {
  tags = git([
    'tag',
    '--list',
    '--sort=-creatordate',
    '--format=%(refname:strip=2)',
  ])
    .split('\n')
    .map((s) => s.trim())
    .filter(Boolean);
} catch {
  tags = [];
}
if (tags.length === 0) {
  console.error(
    'gate-amount-class-diff: BLOCKED — no git tag baseline exists; the amount-class diff gate cannot certify anything.',
  );
  console.error(
    '  (fail-closed by design: backend-lead at-dispatch condition, 2026-11-15; ADR-012e Deferred D-5)',
  );
  console.error('  A missing baseline is a block, never a green pass.');
  process.exit(1);
}
const baseline = tags[0];

// 2. The amount-class cells under guard (JSON carrier; the corpus also
// admits CSV/YAML — the regex class covers the key tokens in all three).
const amountClass = /(unit_amount|currency|interval_count|interval|plan_key)/i;

let diff = '';
try {
  diff = git(['diff', `${baseline}..HEAD`, '--', path]);
} catch (e) {
  console.error(
    `gate-amount-class-diff: BLOCKED — cannot compute the diff against baseline ${baseline}: ${e.message}`,
  );
  process.exit(1);
}

const hits = [];
let lineNo = 0;
for (const raw of diff.split('\n')) {
  lineNo += 1;
  if (!raw.startsWith('+') && !raw.startsWith('-')) continue;
  if (raw.startsWith('+++') || raw.startsWith('---')) continue; // file headers
  if (amountClass.test(raw)) hits.push(`${lineNo}: ${raw}`);
}

if (hits.length > 0) {
  console.error(
    `gate-amount-class-diff: BLOCKED — amount-class cells changed between ${baseline} and HEAD in ${path}:`,
  );
  for (const h of hits) console.error(`  ${h}`);
  console.error(
    '  A product + lead ratification pair must attach to the artefact file before this lands (CODEOWNERS-style;',
  );
  console.error(
    '  "product proposes, user ratifies" made enforceable — ADR-012e §Ratified pin).',
  );
  console.error(
    '  Out-of-band operator changes stay bound to the human change path (ADR-012d D6).',
  );
  process.exit(1);
}

console.log(
  `gate-amount-class-diff: clean — no amount-class cells changed between ${baseline} and HEAD in ${path}`,
);
process.exit(0);
