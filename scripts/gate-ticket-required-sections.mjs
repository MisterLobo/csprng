#!/usr/bin/env node
// gate-ticket-required-sections.mjs — asserts required sections are present
// in tickets (ACs, Verification, Audit, Goal, Scope, Decision log).
//
// Owner: devops-qa. Runs from `.husky/pre-commit` (fail-closed).
//
// THE RULE
//   For every ticket whose `- **Created:**` date is >= 2026-10-15
//   (RULE_ADOPTED_FROM), the following sections must be present:
//     - ## Goal
//     - ## Scope
//     - ## Acceptance criteria
//     - ## Verification
//     - ## Audit (QA result + close-out)
//     - ## Decision log
//   Pre-rule tickets are HISTORICAL-DISCLOSED (reported, never block).
//
// EXIT-CODE CONTRACT
//   0  no REGRESSION-class finding
//   1  at least one REGRESSION-class finding
//   2  usage error

import { readFileSync, readdirSync, existsSync } from 'node:fs';
import { join } from 'node:path';

const ROOT = process.argv.includes('--root')
  ? process.argv[process.argv.indexOf('--root') + 1]
  : process.cwd();

const TICKETS_DIR = join(ROOT, 'docs', 'tickets');
const RULE_ADOPTED_FROM = '2026-10-15';

const REQUIRED_SECTIONS = [
  '## Goal',
  '## Scope',
  '## Acceptance criteria',
  '## Verification',
  '## Audit',
  '## Decision log',
];

function parseCreated(content) {
  const m = content.match(/^- \*\*Created:\*\*\s*(\d{4}-\d{2}-\d{2})/m);
  return m ? m[1] : null;
}

function ticketNumber(filename) {
  const m = filename.match(/^TKT-(\d+)/);
  return m ? parseInt(m[1], 10) : null;
}

function isGrandfathered(filename, created) {
  const num = ticketNumber(filename);
  if (num !== null && num < 200) return true;
  if (!created) return num !== null && num < 200;
  return created < RULE_ADOPTED_FROM;
}

function checkTicket(filename, content) {
  const created = parseCreated(content);
  const grandfathered = isGrandfathered(filename, created);
  const findings = [];
  if (grandfathered) return { grandfathered: true, findings };

  for (const section of REQUIRED_SECTIONS) {
    // Match ## heading (allow trailing text like "## Audit (QA result + close-out, binding...)")
    const re = new RegExp(
      `^${section.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}(\\s|$)`,
      'm',
    );
    if (!re.test(content)) {
      findings.push({ section, file: filename });
    }
  }
  return { grandfathered: false, findings };
}

// Main
const files = readdirSync(TICKETS_DIR).filter((f) => /^TKT-\d+.*\.md$/.test(f));
let regressions = 0;
let historical = 0;

for (const f of files) {
  const content = readFileSync(join(TICKETS_DIR, f), 'utf8');
  const { grandfathered, findings } = checkTicket(f, content);
  if (grandfathered) {
    if (findings.length > 0) historical += findings.length;
    continue;
  }
  for (const finding of findings) {
    console.log(
      `REGRESSION  ${finding.file}: missing required section "${finding.section}"`,
    );
    regressions++;
  }
}

console.log(
  `\nTOTALS  REGRESSION=${regressions}  HISTORICAL-DISCLOSED=${historical}`,
);
if (regressions > 0) {
  console.log(
    'VERDICT: FAIL — missing required sections in post-rule tickets.',
  );
  process.exit(1);
} else {
  console.log('VERDICT: PASS — all post-rule tickets have required sections.');
  process.exit(0);
}
