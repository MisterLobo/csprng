#!/usr/bin/env node
// gate-fee-ac-minor-literals.mjs — ADR-012f F2.4 mechanical bar.
//
// SCOPE: TKT-316f's `## Acceptance criteria` section ONLY. The ticket is
// append-only, so superseded decimal-string readings legitimately survive
// in R1 and the decision log; this bar does not touch them. It checks the
// LIVE acceptance bars, where a stale literal would close green with the
// wrong contract (the PROPAGATE class the ADR fold names).
//
// ASSERTS (both halves, non-vacuous):
//   1. the ADR-012f integer minor-unit literals are present in the fee AC
//      lines (10001, 100000000000, 99999999999, 2500, 250);
//   2. no superseded decimal-string fee literal remains in those lines
//      (999999999.99, 2.50, 25.100, "101 when kind=percent", "decimal string").
//
// EXIT 0 = both halves pass; 1 = at least one finding; 2 = usage/read error.
// READ-ONLY: opens one ticket file for reading and writes nothing.
import { readFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const HERE = dirname(fileURLToPath(import.meta.url));
const ROOT = resolve(HERE, '..', '..', '..'); // apps/core/scripts -> repo root
const TICKET = join(
  ROOT,
  'docs/tickets/TKT-316f-booking-fee-schema-and-live.md',
);

const REQUIRED = [
  [/10001/, '10001 (percent bound refusal)'],
  [/100000000000/, '100000000000 (fixed bound refusal)'],
  [/99999999999/, '99999999999 (fixed max accepted)'],
  [/\b2500\b/, '2500 (percent 25.00%)'],
  [/\b250\b/, '250 (fixed 2.50)'],
];

const BANNED = [
  [/999999999\.99/, '999999999.99 (superseded fixed max)'],
  [/\b2\.50\b/, '2.50 (superseded fixed sample)'],
  [/\b25\.100\b/, '25.100 (superseded malformed decimal)'],
  [/101\s+when\s+kind=percent/i, '101 when kind=percent (now legal 1.01%)'],
  [/decimal[- ]strings?/i, 'decimal-string wire form'],
];

let text;
try {
  text = readFileSync(TICKET, 'utf8');
} catch (err) {
  console.error(`fee-ac-minor-literals: cannot read ${TICKET}: ${err.message}`);
  process.exit(2);
}

const start = text.indexOf('## Acceptance criteria');
const end = text.indexOf('## Verification', start);
if (start < 0 || end < 0) {
  console.error('fee-ac-minor-literals: acceptance-criteria section not found');
  process.exit(2);
}
const acSection = text.slice(start, end);

// "Fee AC lines" = bullets in that section that name a fee concept.
const feeLines = acSection
  .split('\n')
  .filter(
    (line) =>
      /^- \[./.test(line) &&
      /fee|percent|fixed|commission|surcharge/i.test(line),
  );

console.log('fee-ac-minor-literals — ADR-012f F2.4, scoped to TKT-316f ACs');
console.log(
  `  ${feeLines.length} fee AC lines scanned in ${TICKET.replace(ROOT + '/', '')}`,
);

const findings = [];
for (const [re, label] of REQUIRED) {
  const hits = feeLines.filter((line) => re.test(line)).length;
  console.log(`  required ${label}: ${hits}`);
  if (hits === 0) findings.push(`missing required literal: ${label}`);
}
for (const [re, label] of BANNED) {
  const hits = feeLines.filter((line) => re.test(line)).length;
  console.log(`  banned   ${label}: ${hits}`);
  if (hits > 0)
    findings.push(`stale decimal-string literal: ${label} (${hits} line(s))`);
}
if (feeLines.length === 0)
  findings.push('vacuous check: no fee AC lines were scanned');

console.log(`TOTALS  FINDINGS=${findings.length}`);
for (const f of findings) console.error(`  - ${f}`);
console.log(findings.length === 0 ? 'VERDICT: PASS' : 'VERDICT: FAIL');
process.exit(findings.length === 0 ? 0 : 1);
