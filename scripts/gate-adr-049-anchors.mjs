#!/usr/bin/env node
// gate-adr-049-anchors.mjs — READ-ONLY anchor gate for ADR-049's 2026-11-20
// F-REPIN fold (pinned at HEAD 35d6e61f2202acacda042c4246220f6e3f9fc0ee).
//
// Owner: architect (ADR authoring lane). This is the MECHANIC / PROPAGATE
// remedy required by docs/adr/README.md -> "The class ledger" ("a script,
// not a review round"): both 2026-11-20 review halves reported drifted code
// anchors, and the same wrong number propagated to several citation sites.
// Fixing by hand and resubmitting is what creates the next round. This gate
// makes the pins mechanically checkable instead.
//
// WHAT IT CHECKS
//   1. Each pin in PINS still resolves to its expected token in the named
//      source file at the pinned line (the code half of the contract).
//   2. The ADR still carries the F-REPIN by-addition ledger marker AND every
//      pin's `file:line` cite (the doc half — catches a site forgotten during
//      propagation).
//
// SCOPE: read-only. No writes, no `--fix`, no hook wiring. This is deliberately
// NOT added to .husky/pre-commit — a repo-wide hook change needs its own
// ruling; ADR-049's F-REPIN decision row records that explicitly.
//
// Exit 0 = all pins and the ledger resolve. Exit 1 = at least one drift.
// Exit 2 = usage / unreadable corpus.

import fs from 'node:fs';
import path from 'node:path';

const ROOT = process.cwd();
const ADR_REL =
  'docs/adr/ADR-049-tenant-journey-temporal-transition-carrier.md';
const JOURNEY_REL = 'apps/core/internal/journey';
const HEAD = '35d6e61f2';
const LEDGER_MARKER = 'F-REPIN — anchor re-pin ledger @ HEAD `35d6e61f2`';

// { cite, file, line, token } — cite is the literal string that must appear
// in the ADR's F-REPIN ledger; line/token are read from the source file.
const PINS = [
  // status write + paired Tenants.Update (D1, D2 row 2, D7(8), Deferred:126)
  {
    cite: 'service.go:825',
    file: 'service.go',
    line: 825,
    token: 't.Status = StatusProvisioning',
  },
  {
    cite: 'service.go:827',
    file: 'service.go',
    line: 827,
    token: 's.Tenants.Update(ctx, t)',
  },
  // fail write
  {
    cite: 'service.go:833',
    file: 'service.go',
    line: 833,
    token: 't.Status = StatusProvisioningFailed',
  },
  {
    cite: 'service.go:835',
    file: 'service.go',
    line: 835,
    token: 'uerr := s.Tenants.Update(ctx, t)',
  },
  // retry re-enter
  {
    cite: 'service.go:871',
    file: 'service.go',
    line: 871,
    token: 't.Status = StatusProvisioning',
  },
  {
    cite: 'service.go:873',
    file: 'service.go',
    line: 873,
    token: 's.Tenants.Update(ctx, t)',
  },
  // retry fail
  {
    cite: 'service.go:879',
    file: 'service.go',
    line: 879,
    token: 't.Status = StatusProvisioningFailed',
  },
  {
    cite: 'service.go:881',
    file: 'service.go',
    line: 881,
    token: 'uerr := s.Tenants.Update(ctx, t)',
  },
  // abandon
  {
    cite: 'service.go:908',
    file: 'service.go',
    line: 908,
    token: 't.Status = StatusAbandoned',
  },
  {
    cite: 'service.go:910',
    file: 'service.go',
    line: 910,
    token: 's.Tenants.Update(ctx, t)',
  },
  // D5(v) 409 invalid_transition guards
  {
    cite: 'service.go:822',
    file: 'service.go',
    line: 822,
    token: 'cannot complete from status',
  },
  {
    cite: 'service.go:861',
    file: 'service.go',
    line: 861,
    token: 'retry is only valid from provisioning_failed',
  },
  // D5(v) wire-answer doc + test
  {
    cite: 'contracts_draft.go:240',
    file: 'contracts_draft.go',
    line: 240,
    token: '{"code":"invalid_transition"}',
  },
  {
    cite: 'service_test.go:405',
    file: 'service_test.go',
    line: 405,
    token: 'complete from abandoned/suspended is 409 invalid_transition',
  },
  // provision_workflow.go dedup locus: WorkflowIDForTenant at :81-87; :104+ is Validate/RetryPolicy
  {
    cite: 'provision_workflow.go:86',
    file: 'provision_workflow.go',
    line: 86,
    token: 'func WorkflowIDForTenant(tenantID string) string',
  },
  {
    cite: 'provision_workflow.go:107',
    file: 'provision_workflow.go',
    line: 107,
    token: 'Validate checks addressability',
  },
];

let adr;
try {
  adr = fs.readFileSync(path.join(ROOT, ADR_REL), 'utf8');
} catch (e) {
  console.error(`USAGE ERROR: cannot read ${ADR_REL}: ${e.message}`);
  process.exit(2);
}

const lines = [];
let failures = 0;

lines.push(`ADR-049 anchor gate — pinned HEAD ${HEAD}`);
lines.push(`  source dir: ${JOURNEY_REL}/`);
lines.push('');

const cache = new Map();
function sourceLines(file) {
  if (!cache.has(file)) {
    const abs = path.join(ROOT, JOURNEY_REL, file);
    try {
      cache.set(file, fs.readFileSync(abs, 'utf8').split('\n'));
    } catch (e) {
      console.error(
        `USAGE ERROR: cannot read ${JOURNEY_REL}/${file}: ${e.message}`,
      );
      process.exit(2);
    }
  }
  return cache.get(file);
}

for (const pin of PINS) {
  const src = sourceLines(pin.file);
  const actual = src[pin.line - 1];
  const ok = typeof actual === 'string' && actual.includes(pin.token);
  if (!ok) failures++;
  lines.push(
    `  ${ok ? 'PASS' : 'FAIL'} ${pin.cite.padEnd(30)} token: ${pin.token}` +
      (ok
        ? ''
        : `\n         actual: ${JSON.stringify(actual ?? '<out of range>')}`),
  );
}

// Doc half: the by-addition ledger must exist and carry every pin.
const markerOk = adr.includes(LEDGER_MARKER);
if (!markerOk) failures++;
lines.push('');
lines.push(`  ${markerOk ? 'PASS' : 'FAIL'} ledger marker: ${LEDGER_MARKER}`);
let citesFound = 0;
for (const pin of PINS) {
  const found = adr.includes(pin.cite);
  if (found) citesFound++;
  else failures++;
  lines.push(`  ${found ? 'PASS' : 'FAIL'} ledger cite: ${pin.cite}`);
}
lines.push(`  ledger cites present: ${citesFound}/${PINS.length}`);
lines.push('');

if (failures === 0) {
  lines.push(
    `RESULT: PASS — ${PINS.length} source pins + ledger marker + ${PINS.length} cites resolve at HEAD ${HEAD}`,
  );
  console.log(lines.join('\n'));
  process.exit(0);
} else {
  lines.push(
    `RESULT: FAIL — ${failures} finding(s); re-pin by addition at the current HEAD and re-run.`,
  );
  console.log(lines.join('\n'));
  process.exit(1);
}
