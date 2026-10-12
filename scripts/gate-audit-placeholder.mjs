#!/usr/bin/env node
// gate-audit-placeholder.mjs — done-ticket audit/verification evidence gate.
//
// Owner: devops-qa. Runs from `.husky/pre-commit` (fail-closed) as the
// commit-time assertion behind two rules stated in the canonical ticket
// template (`docs/tickets/TEMPLATE.md`) but never enforced:
//
//   1. The `## Audit` table (TEMPLATE.md:285-291) carries the QA gate rows,
//      the doc-integrity gate row and the close verdict — each row names the
//      owner agent, the exact command, the exit code and the date. A row
//      still carrying its template tokens (`<YYYY-MM-DD>`,
//      `<testing/qa agent>`, `<command>`, `<exit 0 + summary, coverage %>`)
//      is not evidence: it is the unfilled template parked in a `done`
//      ticket, and it reads as a sign-off that never happened.
//   2. The `## Verification` section (TEMPLATE.md:261-263) records the
//      commands run and their evidence. A `done` ticket with a missing,
//      empty, or `<Commands run and their evidence.>`-only Verification
//      section claims a close with nothing behind it.
//
// The violation is created by exactly one act — a commit that flips Status
// to `done` while carrying unfilled template rows — so the gate scans the
// whole `docs/tickets/` corpus (same posture as gate-done-ac-ticked.mjs and
// gate-ticket-uniqueness.mjs): a lane that flips a bad ticket to `done`
// blocks its own next commit, and the finding names the ticket so a blocked
// lane can see the offender is not its own. Scoping to staged paths would
// make the gate blind to any bad ticket in the corpus, which is the hole
// this gate exists to close.
//
// SCOPE: `done` tickets ONLY, per user directive 2026-10-12. `closed`
// tickets are exempt for the same reason gate-done-ac-ticked.mjs exempts
// them (canceled, superseded or merged are legitimate reasons for ACs to go
// unmet — TEMPLATE.md:6), and draft/open/in-progress/qa tickets are expected
// to carry the unfilled template until their gates run. Only the terminal
// `done` state is asserted.
//
// WHAT COUNTS AS A PLACEHOLDER (stated, not hidden)
//   A cell whose ENTIRE trimmed content is an angle-bracket token
//   (`<...>`, no nested angle brackets) — e.g. `<YYYY-MM-DD>`,
//   `<testing/qa agent>`, `<exit 0 + summary, coverage %>`. A cell that
//   merely mentions angle brackets in prose is NOT a placeholder: TKT-125a's
//   audit row legitimately writes `columns named \`<missing>\`` while
//   reporting a real gate run. Whole-cell matching is the line between the
//   unfilled template and honest evidence.
//   A Verification section is a finding when it is missing, when it has no
//   content outside HTML comments and blank lines, or when every content
//   line is a whole-line angle-bracket token (`<Commands run and their
//   evidence.>`, `<Filled by the QA gate at close.>`).
//
// HISTORICAL CUTOFF AND BASELINE (why this gate is green on adoption)
//   The corpus already carried 20 `done` tickets with unfilled audit rows or
//   empty/placeholder Verification sections when the gate was adopted (43
//   findings, measured 2026-10-12). Backfilling those rows now would
//   fabricate gate evidence for runs nobody made, and deleting them would
//   rewrite history — both forbidden — so they are PINNED per ticket by
//   COUNT and reported HISTORICAL-DISCLOSED, exactly as gate-done-ac-ticked.mjs
//   pins its AC boxes. The pin is per ticket, never global: a ticket absent
//   from the baseline gets zero exemptions, and any finding BEYOND a pinned
//   count is a REGRESSION (a new unfilled row added to a pinned ticket is
//   real drift). The pin is additionally guarded by
//   `Created >= GATE_ADOPTED_FROM`, so a pinned number reused or back-filled
//   after adoption cannot inherit the exemption. GATE_ADOPTED_FROM is the
//   day AFTER the measurement (2026-10-13): the rule ships WITH this gate,
//   so there is no pre-rule window to protect, and the guard exists only to
//   stop a later-reused ticket number from inheriting a suppression.
//
// READ-ONLY BY CONSTRUCTION, outside its own self-test fixtures. On the real
// corpus the only filesystem calls it makes are readdirSync + readFileSync.
// It has no --fix flag, no repair path, and no write call outside
// `selfTest()`, which writes throwaway tickets under the OS temp dir and
// removes them (same posture as gate-done-ac-ticked.mjs --self-test). A gate
// that edits the record it audits is worse than no gate.
//
// EXIT-CODE CONTRACT
//   0  no REGRESSION-class finding (HISTORICAL-DISCLOSED findings may exist)
//   1  at least one REGRESSION-class finding
//   2  usage error or unreadable corpus
//
// CHECKS
//   F1 audit-placeholder-row    a data row whose whole cell is `<...>`
//   F2 verification-missing     no `## Verification` section at all
//   F3 verification-empty       section exists, no content outside comments
//   F4 verification-placeholder every content line is a whole-line `<...>`

import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  readdirSync,
  rmSync,
  writeFileSync,
} from 'node:fs';
import { basename, dirname, join, relative, resolve, sep } from 'node:path';
import { tmpdir } from 'node:os';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const HERE = dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = resolve(HERE, '..');
let ROOT = REPO_ROOT;

/**
 * First calendar day this gate is in force. Set to the day AFTER the
 * baseline measurement (2026-10-12): the rule ships with the gate, so every
 * finding measured on adoption day is HISTORICAL-DISCLOSED, and the guard's
 * only remaining job is refusing a pinned number reused from this day on.
 * See HISTORICAL CUTOFF above.
 */
const GATE_ADOPTED_FROM = '2026-10-13';

const TICKETS_DIR_REL = join('docs', 'tickets');

/** TEMPLATE.md:6 status vocabulary; only `done` is checked. */
const STATUS_DONE = 'done';

/**
 * The pinned baseline: every `done` ticket that already carried an unfilled
 * audit row or an empty/placeholder Verification section when this gate was
 * adopted, with the FINDING COUNT measured on 2026-10-12 against the live
 * corpus (audit placeholder rows + verification findings, combined). The
 * first N findings of a pinned ticket, in line order, are
 * HISTORICAL-DISCLOSED; any excess blocks. Amend ONLY via a new dated row in
 * the TKT-264 decision log — the set is the baseline freeze, and silently
 * retuning it would hide a regression (or leave a fixed defect pinned
 * forever). Keyed by ticket NUMBER, never by line: a concurrent lane editing
 * a ticket moves lines but not numbers.
 */
const BASELINE = new Map([
  ['TKT-020', 1],
  ['TKT-022', 1],
  ['TKT-024', 1],
  ['TKT-025', 1],
  ['TKT-040', 1],
  ['TKT-047', 1],
  ['TKT-073', 1],
  ['TKT-124', 1],
  ['TKT-125l', 1],
  ['TKT-125m', 3],
  ['TKT-125r', 4],
  ['TKT-125s', 4],
  ['TKT-208a', 1],
  ['TKT-217', 3],
  ['TKT-253', 4],
  ['TKT-254', 2],
  ['TKT-255', 3],
  ['TKT-256', 4],
  ['TKT-260', 2],
  ['TKT-262', 4],
]);

// ---------------------------------------------------------------------------
// markdown primitives
// ---------------------------------------------------------------------------

const RE_H2 = /^##\s+/;
// Tolerant heading matcher, same shape as gate-doc-integrity.mjs's L4 and
// gate-done-ac-ticked.mjs, so the gates agree about what these sections ARE.
const RE_AUDIT_HEADING = /^#{2,4}[ \t]+audit\b/i;
const RE_VERIFICATION_HEADING = /^#{2,4}[ \t]+verification\b/i;

const RE_STATUS_FIELD = /^-\s+\*\*Status:\*\*\s*(\S+)/;
const RE_CREATED_FIELD = /^-\s+\*\*Created:\*\*\s*(\S+)/;

// Ticket file name: `TKT-NNN-<slug>.md`, NNN optionally lettered (125a).
const RE_TICKET_FILE = /^TKT-(\d+[a-z]?)-.+\.md$/;

// Separator row: `| --- | ------ |`.
const RE_SEPARATOR_ROW = /^\|(?:\s*:?-+:?\s*\|)+$/;

/**
 * A whole-cell / whole-line angle-bracket placeholder: the entire trimmed
 * string is `<...>` with no nested angle brackets. See WHAT COUNTS above.
 */
const RE_PLACEHOLDER = /^<[^<>\n]+>$/;

function isSeparatorRow(row) {
  return RE_SEPARATOR_ROW.test(row.trim());
}
function isPipeRow(line) {
  return line.trim().startsWith('|');
}

/** Split a table row on unescaped pipes only (same rule as the sibling gates). */
function splitRow(row) {
  const s = row.trim();
  const cells = [];
  let cur = '';
  let started = false;
  let leadingDelim = false;
  let trailingDelim = false;
  for (let i = 0; i < s.length; i += 1) {
    const ch = s[i];
    if (ch === '\\' && s[i + 1] === '\\') {
      cur += '\\';
      i += 1;
      started = true;
      trailingDelim = false;
      continue;
    }
    if (ch === '\\' && s[i + 1] === '|') {
      cur += '|';
      i += 1;
      started = true;
      trailingDelim = false;
      continue;
    }
    if (ch === '|') {
      if (!started && cur === '') leadingDelim = true;
      cells.push(cur);
      cur = '';
      started = true;
      trailingDelim = true;
      continue;
    }
    cur += ch;
    started = true;
    trailingDelim = false;
  }
  cells.push(cur);
  if (leadingDelim) cells.shift();
  if (trailingDelim) cells.pop();
  return cells;
}

function rel(absPath) {
  return relative(ROOT, absPath).split(sep).join('/');
}

/** Slice a `## <heading>` section (tolerant match) out of a line array. */
function sectionLines(lines, re) {
  const start = lines.findIndex((l) => re.test(l));
  if (start === -1) return null;
  let end = lines.length;
  for (let i = start + 1; i < lines.length; i += 1) {
    if (RE_H2.test(lines[i])) {
      end = i;
      break;
    }
  }
  return { start, end, lines: lines.slice(start + 1, end) };
}

/**
 * Drop HTML-comment blocks (`<!-- ... -->`, possibly multi-line) from a
 * section's lines. The TEMPLATE.md comment blocks document the rules in
 * place; their illustrative tokens are not content.
 */
function stripComments(sectionLinesArr) {
  const out = [];
  let inComment = false;
  for (const line of sectionLinesArr) {
    if (inComment) {
      if (line.includes('-->')) inComment = false;
      continue;
    }
    if (line.includes('<!--')) {
      if (!line.includes('-->')) inComment = true;
      continue;
    }
    out.push(line);
  }
  return out;
}

// ---------------------------------------------------------------------------
// finding machinery
// ---------------------------------------------------------------------------

const findings = [];

function addFinding(check, file, line, cls, detail) {
  const m = RE_TICKET_FILE.exec(basename(file));
  findings.push({
    check,
    file,
    line,
    cls,
    detail,
    ticket: m ? `TKT-${m[1]}` : null,
  });
}

/** ticketNumber -> { created, count }, for the pin's guards. */
const ticketStats = new Map();

const counters = {
  tickets: 0,
  done: 0,
  auditRows: 0,
  verifSections: 0,
};

// ---------------------------------------------------------------------------
// the scan
// ---------------------------------------------------------------------------

function checkTicket(abs) {
  const name = basename(abs);
  const parsed = RE_TICKET_FILE.exec(name);
  if (!parsed) return; // not a ticket file this gate can assert about
  const tid = `TKT-${parsed[1]}`;

  const lines = readFileSync(abs, 'utf8').split('\n');
  counters.tickets += 1;

  const statusM = lines.find((l) => RE_STATUS_FIELD.test(l));
  const status = statusM
    ? RE_STATUS_FIELD.exec(statusM)[1].replace(/`/g, '').toLowerCase()
    : null;
  const createdM = lines.find((l) => RE_CREATED_FIELD.test(l));
  const created = createdM
    ? RE_CREATED_FIELD.exec(createdM)[1].slice(0, 10)
    : null;

  if (status !== STATUS_DONE) return; // only `done` is checked
  counters.done += 1;

  // ---- F1: unfilled audit rows ------------------------------------------
  const audit = sectionLines(lines, RE_AUDIT_HEADING);
  if (audit) {
    audit.lines.forEach((line, idx) => {
      const trimmed = line.trim();
      if (!isPipeRow(trimmed)) return;
      if (isSeparatorRow(trimmed)) return;
      // A data row must follow a header+separator pair, but a misplaced row
      // is the ticket's table-structure problem (D1/D2 own decision logs;
      // nothing cell-counts Audit tables today) — this gate judges only
      // whether a row's cells still carry template tokens, so it treats any
      // non-separator pipe row as data.
      const cells = splitRow(trimmed).map((c) => c.trim());
      const hits = cells.filter((c) => RE_PLACEHOLDER.test(c));
      if (hits.length > 0) {
        counters.auditRows += 1;
        addFinding(
          'F1',
          abs,
          audit.start + idx + 2,
          'REGRESSION',
          `audit row still carries template placeholder cell(s) ` +
            `${hits.map((h) => `\`${h}\``).join(', ')} — a \`done\` ticket's ` +
            'audit row must name the owner, the exact command, the exit ' +
            'code and the date it was run',
        );
      }
    });
  }

  // ---- F2/F3/F4: Verification section ------------------------------------
  const verif = sectionLines(lines, RE_VERIFICATION_HEADING);
  if (!verif) {
    counters.verifSections += 1;
    addFinding(
      'F2',
      abs,
      null,
      'REGRESSION',
      '`done` ticket has no `## Verification` section — a close with no ' +
        'recorded commands or evidence',
    );
  } else {
    counters.verifSections += 1;
    const content = stripComments(verif.lines).filter((l) => l.trim() !== '');
    if (content.length === 0) {
      addFinding(
        'F3',
        abs,
        verif.start + 1,
        'REGRESSION',
        '`## Verification` section is empty (no content outside comments) — ' +
          'a close with no recorded commands or evidence',
      );
    } else if (content.every((l) => RE_PLACEHOLDER.test(l.trim()))) {
      addFinding(
        'F4',
        abs,
        verif.start + 1,
        'REGRESSION',
        `\`## Verification\` section contains only placeholder text ` +
          `(\`${content[0].trim()}\`) — the commands run and their evidence ` +
          'must be recorded before a ticket is `done`',
      );
    }
  }

  ticketStats.set(tid, { created, count: 0 });
}

// ---------------------------------------------------------------------------
// baseline classification
// ---------------------------------------------------------------------------

/**
 * Reclassify findings against the pinned baseline. Two conjuncts, both
 * required to suppress a finding: the ticket number is pinned, AND its
 * `Created` is before the gated window (so a pinned id reused after adoption
 * cannot inherit the exemption). The first N findings of a pinned ticket, in
 * line order, are HISTORICAL-DISCLOSED; any excess blocks.
 */
const observedBaseline = new Map();

function applyBaseline() {
  const byTicket = new Map();
  for (const f of findings) {
    const tid = f.ticket;
    if (!byTicket.has(tid)) byTicket.set(tid, []);
    byTicket.get(tid).push(f);
  }
  for (const [tid, list] of byTicket) {
    const pin = BASELINE.get(tid);
    if (pin === undefined) continue;
    const created = ticketStats.get(tid)?.created ?? null;
    if (created && created >= GATE_ADOPTED_FROM) continue; // pin guard
    list.sort((a, b) => (a.line ?? 0) - (b.line ?? 0));
    const suppressed = Math.min(pin, list.length);
    for (let i = 0; i < suppressed; i += 1)
      list[i].cls = 'HISTORICAL-DISCLOSED';
    observedBaseline.set(tid, { pinned: pin, suppressed });
  }
}

// ---------------------------------------------------------------------------
// reporting
// ---------------------------------------------------------------------------

function count(cls) {
  return findings.filter((f) => f.cls === cls).length;
}

function printReport(quiet) {
  const regressions = findings.filter((f) => f.cls === 'REGRESSION');
  const historical = findings.filter((f) => f.cls === 'HISTORICAL-DISCLOSED');

  console.log(
    `done-ticket audit/verification gate — ${counters.tickets} ticket files, ` +
      `${counters.done} \`done\`, ${counters.auditRows} audit placeholder ` +
      `row(s), ${counters.verifSections} Verification section(s) examined`,
  );

  if (!quiet) {
    if (regressions.length > 0) {
      console.log(`\nREGRESSION — ${regressions.length}`);
      for (const f of regressions.sort(
        (a, b) => a.file.localeCompare(b.file) || (a.line ?? 0) - (b.line ?? 0),
      )) {
        const at = f.line ? `:${f.line}` : '';
        console.log(`  [${f.check}] ${rel(f.file)}${at} — ${f.detail}`);
      }
    }
    if (historical.length > 0) {
      console.log(
        `\nHISTORICAL-DISCLOSED — ${historical.length} (pinned, reported, never rewritten)`,
      );
      for (const f of historical.sort(
        (a, b) => a.file.localeCompare(b.file) || (a.line ?? 0) - (b.line ?? 0),
      )) {
        const at = f.line ? `:${f.line}` : '';
        console.log(
          `  [${f.check}] ${rel(f.file)}${at} — pinned at adoption (${f.check})`,
        );
      }
    }
  }

  if (observedBaseline.size > 0) {
    const total = [...observedBaseline.values()].reduce(
      (a, v) => a + v.suppressed,
      0,
    );
    console.log(
      `\nPinned baseline — ${observedBaseline.size} ticket(s), ${total} finding(s) ` +
        'HISTORICAL-DISCLOSED (pre-adoption defects, never rewritten):',
    );
    for (const [tid, v] of [...observedBaseline].sort((a, b) =>
      a[0].localeCompare(b[0]),
    )) {
      console.log(`  ${tid} — ${v.suppressed}/${v.pinned} pinned finding(s)`);
    }
  }

  const healed = [...BASELINE.keys()].filter(
    (tid) => !observedBaseline.has(tid),
  );
  if (healed.length > 0) {
    console.log(
      `\nHEALED — ${healed.length} pinned ticket(s) no longer observe the ` +
        'defect (safe to remove from BASELINE):',
    );
    for (const tid of healed) console.log(`  ${tid}`);
  }

  console.log(
    `\nTOTALS REGRESSION=${count('REGRESSION')} ` +
      `HISTORICAL-DISCLOSED=${count('HISTORICAL-DISCLOSED')}`,
  );
  if (regressions.length > 0) {
    console.log('VERDICT: FAIL');
    return 1;
  }
  console.log('VERDICT: PASS');
  return 0;
}

// ---------------------------------------------------------------------------
// self-test — throwaway fixture roots under the OS temp dir, never this repo
// ---------------------------------------------------------------------------

/** Build a minimal fixture ticket. */
function fixture({
  status = 'done',
  created = '2026-09-20',
  audit = null,
  verification = undefined,
}) {
  const lines = [
    '# Ticket: fixture',
    '',
    '- **Type:** patch',
    '- **Priority:** P6',
    '- **Tags:** process',
    `- **Status:** ${status}`,
    '- **Responsible agent:** devops-qa',
    `- **Created:** ${created}`,
    '',
    '## Acceptance criteria',
    '',
    '- [x] AC1 — one',
  ];
  if (audit !== null && audit !== undefined) {
    lines.push('', '## Audit', '', ...audit);
  }
  if (verification !== undefined) {
    lines.push('', '## Verification', '', ...verification);
  }
  lines.push('', '## Risks / open questions', '', '- none');
  return lines.join('\n');
}

const AUDIT_HEADER = [
  '| Date | Owner | Gate / commit | Result + refs |',
  '| ---- | ----- | ------------- | ------------- |',
];
const GOOD_ROW =
  '| 2026-10-12 | devops-qa | `go vet ./...` | exit 0, no findings |';

const CASES = [
  {
    name: 'AC1 clean done ticket (real audit row, real verification) -> pass',
    file: 'TKT-901-fixture.md',
    text: fixture({
      audit: [...AUDIT_HEADER, GOOD_ROW],
      verification: ['`go vet ./...` exit 0, no findings.'],
    }),
    expect: 0,
  },
  {
    name: 'AC2 audit row still carrying <YYYY-MM-DD> -> block',
    file: 'TKT-902-fixture.md',
    text: fixture({
      audit: [
        ...AUDIT_HEADER,
        '| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |',
      ],
      verification: ['`go test ./...` exit 0.'],
    }),
    expect: 1,
  },
  {
    name: 'AC3 placeholder cell inside real prose is NOT a placeholder -> pass',
    file: 'TKT-903-fixture.md',
    text: fixture({
      audit: [
        ...AUDIT_HEADER,
        '| 2026-10-12 | backend-qa | mutation proof | gate names all 12 columns `<missing>` when the line is removed |',
      ],
      verification: ['`go test ./...` exit 0.'],
    }),
    expect: 0,
  },
  {
    name: 'AC4 separator rows are never data rows -> pass',
    file: 'TKT-904-fixture.md',
    text: fixture({
      audit: AUDIT_HEADER,
      verification: ['`go test ./...` exit 0.'],
    }),
    expect: 0,
  },
  {
    name: 'AC5 no Verification section on a done ticket -> block',
    file: 'TKT-905-fixture.md',
    text: fixture({ audit: [...AUDIT_HEADER, GOOD_ROW] }),
    expect: 1,
  },
  {
    name: 'AC6 empty Verification section -> block',
    file: 'TKT-906-fixture.md',
    text: fixture({
      audit: [...AUDIT_HEADER, GOOD_ROW],
      verification: [],
    }),
    expect: 1,
  },
  {
    name: 'AC7 Verification only template placeholder -> block',
    file: 'TKT-907-fixture.md',
    text: fixture({
      audit: [...AUDIT_HEADER, GOOD_ROW],
      verification: ['<Commands run and their evidence.>'],
    }),
    expect: 1,
  },
  {
    name: 'AC8 Verification content inside HTML comment is not content -> block',
    file: 'TKT-908-fixture.md',
    text: fixture({
      audit: [...AUDIT_HEADER, GOOD_ROW],
      verification: ['<!--', '`go vet ./...` exit 0.', '-->'],
    }),
    expect: 1,
  },
  {
    name: 'AC9 Verification with a real table of evidence -> pass',
    file: 'TKT-909-fixture.md',
    text: fixture({
      audit: [...AUDIT_HEADER, GOOD_ROW],
      verification: [
        '| Command | Result |',
        '| ------- | ------ |',
        '| `go test ./...` | exit 0 |',
      ],
    }),
    expect: 0,
  },
  {
    name: 'AC10 open ticket with unfilled template rows -> pass',
    file: 'TKT-910-fixture.md',
    text: fixture({
      status: 'open',
      created: '2026-10-12',
      audit: [
        ...AUDIT_HEADER,
        '| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |',
      ],
      verification: ['<Commands run and their evidence.>'],
    }),
    expect: 0,
  },
  {
    name: 'AC10b closed ticket with unfilled template rows -> pass',
    file: 'TKT-911-fixture.md',
    text: fixture({
      status: 'closed',
      audit: [
        ...AUDIT_HEADER,
        '| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |',
      ],
      verification: [],
    }),
    expect: 0,
  },
  {
    name: 'baseline: pinned ticket, pre-adoption, 2 findings -> pass (reported)',
    file: 'TKT-125m-fixture.md',
    text: fixture({
      created: '2026-10-10',
      audit: [
        ...AUDIT_HEADER,
        '| <YYYY-MM-DD> | frontend-testing | QA gate: `<command>` | <exit 0 + summary, coverage %> |',
        '| <YYYY-MM-DD> | frontend-qa | Static gate: `<command>` | <exit 0, no findings> |',
      ],
    }),
    expect: 0,
  },
  {
    name: 'baseline excess: pinned ticket with a 3rd finding -> block',
    file: 'TKT-125m-fixture.md',
    text: fixture({
      created: '2026-10-10',
      audit: [
        ...AUDIT_HEADER,
        '| <YYYY-MM-DD> | frontend-testing | QA gate: `<command>` | <exit 0 + summary, coverage %> |',
        '| <YYYY-MM-DD> | frontend-qa | Static gate: `<command>` | <exit 0, no findings> |',
        '| <YYYY-MM-DD> | devops-qa | **Doc-integrity gate (FINAL gate, read-only)** | <exit 0; REGRESSION 0> |',
      ],
    }),
    expect: 1,
  },
  {
    name: 'baseline guard: pinned id but Created inside gated window -> block',
    file: 'TKT-125m-fixture.md',
    text: fixture({
      created: '2026-10-13',
      audit: [
        ...AUDIT_HEADER,
        '| <YYYY-MM-DD> | frontend-testing | QA gate: `<command>` | <exit 0 + summary, coverage %> |',
      ],
    }),
    expect: 1,
  },
];

function selfTest() {
  const script = fileURLToPath(import.meta.url);
  const base = mkdtempSync(join(tmpdir(), 'gate-audit-placeholder-'));
  let failures = 0;
  console.log(`self-test — ${CASES.length} case(s) under ${base}\n`);
  try {
    CASES.forEach((c, i) => {
      const root = join(base, `case-${i + 1}`);
      const dir = join(root, TICKETS_DIR_REL);
      mkdirSync(dir, { recursive: true });
      writeFileSync(join(dir, c.file), c.text, 'utf8');

      let code = -1;
      let out = '';
      try {
        out = execFileSync(
          process.execPath,
          [script, '--root', root, '--quiet'],
          { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] },
        );
        code = 0;
      } catch (err) {
        code = typeof err.status === 'number' ? err.status : 99;
        out = `${err.stdout ?? ''}${err.stderr ?? ''}`;
      }

      const ok = code === c.expect;
      if (!ok) failures += 1;
      console.log(
        `  ${ok ? 'PASS' : 'FAIL'}  ${c.name}  (exit ${code}, expected ${c.expect})`,
      );
      if (!ok) {
        console.log(`        fixture: ${c.file}`);
        console.log(
          `        output:  ${out.trim().split('\n').join('\n                 ')}`,
        );
      }
    });
  } finally {
    rmSync(base, { recursive: true, force: true });
  }
  console.log(
    `\nself-test VERDICT: ${failures === 0 ? 'PASS' : 'FAIL'} — ` +
      `${CASES.length - failures}/${CASES.length} case(s)`,
  );
  process.exit(failures === 0 ? 0 : 1);
}

// ---------------------------------------------------------------------------
// cli
// ---------------------------------------------------------------------------

const USAGE = [
  'gate-audit-placeholder.mjs — READ-ONLY done-ticket audit/verification gate.',
  '',
  'USAGE:',
  '  node scripts/gate-audit-placeholder.mjs [options]',
  '',
  'OPTIONS:',
  '  --root <dir>   Scan <dir>/docs/tickets instead of the repository.',
  '                 Hermetic: exercises the gate against a throwaway fixture.',
  '  --quiet        Suppress the per-finding listing; keep the summary.',
  '  --self-test    Run the built-in cases under the OS temp dir. Never',
  "                 touches this repository's tickets.",
  '  --help, -h     This text.',
  '',
  'THE RULE (done tickets only):',
  '  A `done` ticket may not carry an `## Audit` row whose whole cell is a',
  '  template placeholder (`<YYYY-MM-DD>`, `<testing/qa agent>`,',
  '  `<command>`, `<exit 0 + summary, coverage %>` …) — each row must name',
  '  the owner, the exact command, the exit code and the date — and its',
  '  `## Verification` section must be present and carry real content, not',
  '  the template placeholder `<Commands run and their evidence.>`.',
  '',
  '  A placeholder is a cell or line whose ENTIRE trimmed content is an',
  '  angle-bracket token. Angle brackets inside real evidence prose',
  '  (e.g. `columns named <missing>`) are not placeholders.',
  '',
  'CHECKS:',
  '  F1 audit-placeholder-row     audit data row with a `<...>` whole cell',
  '  F2 verification-missing      no `## Verification` section',
  '  F3 verification-empty        section has no content outside comments',
  '  F4 verification-placeholder  every content line is a `<...>` token',
  '',
  'EXIT:',
  '  0  no REGRESSION-class finding',
  '  1  at least one REGRESSION-class finding',
  '  2  usage error / unreadable corpus',
  '',
  'The gate never writes. It has no --fix flag and no repair path.',
].join('\n');

function parseArgs(argv) {
  const opts = { root: null, quiet: false, selfTest: false };
  for (let i = 0; i < argv.length; i += 1) {
    const a = argv[i];
    if (a === '--help' || a === '-h') {
      console.log(USAGE);
      process.exit(0);
    } else if (a === '--self-test') {
      opts.selfTest = true;
    } else if (a === '--quiet') {
      opts.quiet = true;
    } else if (a === '--root') {
      opts.root = argv[i + 1] ?? null;
      i += 1;
      if (!opts.root) {
        console.error('error: --root needs a directory');
        process.exit(2);
      }
    } else {
      console.error(`error: unknown argument: ${a}`);
      process.exit(2);
    }
  }
  return opts;
}

function main() {
  const opts = parseArgs(process.argv.slice(2));
  if (opts.selfTest) selfTest();

  if (opts.root) ROOT = resolve(opts.root);
  const dir = join(ROOT, TICKETS_DIR_REL);
  if (!existsSync(dir)) {
    console.error(`error: ${rel(dir)} not found`);
    process.exit(2);
  }

  const files = readdirSync(dir)
    .filter((f) => RE_TICKET_FILE.test(f))
    .sort()
    .map((f) => join(dir, f));

  for (const abs of files) checkTicket(abs);
  applyBaseline();
  process.exit(printReport(opts.quiet));
}

main();
