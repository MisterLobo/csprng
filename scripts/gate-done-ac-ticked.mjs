#!/usr/bin/env node
// gate-done-ac-ticked.mjs — TKT-244 done-ticket acceptance-criteria gate.
//
// Owner: devops-qa. Runs from `.husky/pre-commit` (fail-closed) as the
// commit-time assertion behind the rule stated in three canonical places:
// `docs/house-rules.md` hard rule 3 ("No ticket done with unchecked ACs —
// 100% ACs required"), the house-rules forbidden-rules table ("Never mark a
// ticket done until all ACs are checked"), and `docs/dos-and-donts.md:100`
// ("Don't leave unchecked ACs on done tickets"). None of them was enforced.
//
// READ-ONLY BY CONSTRUCTION, outside its own self-test fixtures. On the real
// corpus the only filesystem calls it makes are readdirSync + readFileSync. It
// has no --fix flag, no in-place repair path, and no write call outside
// `selfTest()`, which writes throwaway tickets under the OS temp dir and
// removes them (same posture as gate-atomic-commit.mjs --self-test). AC11
// asserts this mechanically. A gate that edits the record it audits is worse
// than no gate: it would fabricate the evidence trail the rule exists to
// protect.
//
// EXIT-CODE CONTRACT
//   0  no REGRESSION-class finding (HISTORICAL-DISCLOSED findings may exist)
//   1  at least one REGRESSION-class finding
//   2  usage error or unreadable corpus
//
// WHAT IT CHECKS
//   A ticket whose `- **Status:**` is `done` may not carry an unticked AC box
//   (`- [ ]`) in its acceptance-criteria section unless that box is waived. A
//   waiver is recorded TWICE and both halves are required:
//     (1) an inline token `WAIVED` or `DEFERRED` on the AC line itself, and
//     (2) a row in the ticket's `## AC waivers` section naming that AC, with a
//         reason, an approver and a date.
//   The inline token is what a reader scanning the AC list sees; the row is
//   what carries the accountability (who approved, why, when). Each half alone
//   is weaker than both, which is why the gate refuses a half.
//
//   F1  done-ac-unticked           an unticked box with neither half
//   F2  waivers-inline-without-row unticked box marked inline, no row
//   F3  waivers-row-without-inline row names an unticked box, box unmarked
//   F4  waivers-orphan-row         row names no unticked box in this ticket
//   F5  waivers-bad-row            row is not the declared 4-column shape
//   F6  waivers-bad-reason         row's Reason cell is empty
//   F7  waivers-bad-approver       row's Approver cell is empty
//   F8  waivers-bad-date           row's Date cell is not YYYY-MM-DD
//
// WHY THE INLINE TOKEN IS UPPERCASE-ONLY
//   Lowercase `waived` / `deferred` occurs in ordinary AC prose ("the ruling is
//   deferred to the follow-up"), so a case-insensitive match would manufacture
//   a waiver out of a sentence that never waived anything. Uppercase is a
//   deliberate, greppable signal with no false positives.
//
// HISTORICAL CUTOFF AND BASELINE (why this gate is green on adoption)
//   GATE_ADOPTED_FROM is the first calendar day this gate is in force. The
//   corpus already carried 9 `done` tickets with unticked ACs when it was
//   adopted (59 boxes, measured 2026-10-07). Ticking those boxes now would
//   fabricate an evidence trail for work nobody re-ran, and adding waiver rows
//   retroactively would fabricate an approver — both forbidden — so they are
//   PINNED and reported, never rewritten. This mirrors the adoption posture
//   `scripts/gate-doc-integrity.mjs` already uses (GATE_ADOPTED_FROM +
//   LIFECYCLE_BASELINE): every pre-existing violation is HISTORICAL-DISCLOSED,
//   so the gate is green at adoption and its whole value from here is catching
//   NEW drift — a ticket that flips to `done` with an unticked box.
//
//   The pin is a per-ticket COUNT, not just a ticket number. A bare
//   per-ticket pin would also suppress a NEW unticked box added to a pinned
//   ticket after adoption, which is a real regression; with the count, the
//   first N boxes are pinned and any excess blocks. The pin is additionally
//   guarded by `Created < GATE_ADOPTED_FROM`, so a pinned id reused or
//   back-filled after adoption cannot inherit the exemption.
//
//   The pin is keyed by TICKET NUMBER, never by line number. That is not
//   hypothetical: during this gate's own reconnaissance, TKT-125c and TKT-125d
//   were ticked by a parallel lane (commit db3fadf0) and the offender count
//   moved 11 -> 9 between two reads. A line-keyed baseline would have been
//   invalidated by that commit; a ticket-keyed one is unaffected.
//
// SCOPE OF THE SCAN (stated, not hidden)
//   The gate scans the whole `docs/tickets/` corpus, so a lane that flips a
//   ticket to `done` with unticked ACs blocks its OWN next commit, and if it
//   lands first it can block a parallel lane's commit too. That is the same
//   property `scripts/gate-ticket-uniqueness.mjs` already has. The finding
//   names the ticket, so a blocked lane can see the offender is not its own.
//   Scoping to staged paths instead would make the gate blind to any bad
//   ticket in the corpus, which is the hole this gate exists to close.
//
//   `closed` tickets are exempt. `closed` means canceled, superseded or
//   merged — all legitimate reasons for ACs to go unmet, as the status
//   vocabulary at `docs/tickets/TEMPLATE.md:6` states. Only `done` is checked.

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

/** First calendar day this gate is in force. See HISTORICAL CUTOFF above. */
const GATE_ADOPTED_FROM = '2026-10-07';

const TICKETS_DIR_REL = join('docs', 'tickets');

/** TEMPLATE.md:6 declares exactly this status vocabulary; only `done` is checked. */
const STATUS_DONE = 'done';

/** Inline waiver tokens. UPPERCASE only — see WHY above. */
const WAIVER_TOKENS = ['WAIVED', 'DEFERRED'];

/**
 * The pinned baseline: every `done` ticket that already carried unticked ACs
 * when this gate was adopted, with the count measured on 2026-10-07 against
 * the live corpus. First N unticked boxes are HISTORICAL-DISCLOSED; any excess
 * is a REGRESSION. Amend ONLY via a new dated row in the TKT-244 decision log
 * — the set is the baseline freeze, and silently retuning it would hide a
 * regression (or leave a fixed defect pinned forever).
 */
const AC_BASELINE = new Map([
  ['TKT-011', 13],
  ['TKT-046', 2],
  ['TKT-047', 9],
  ['TKT-070', 13],
  ['TKT-098', 4],
  ['TKT-109', 4],
  ['TKT-114', 5],
  ['TKT-125a', 1],
  ['TKT-214', 8],
]);

// ---------------------------------------------------------------------------
// markdown primitives
// ---------------------------------------------------------------------------

const RE_H2 = /^##\s+/;
// Acceptance-criteria matcher: the tolerant form borrowed from
// gate-doc-integrity.mjs's L4 (`#{2,4}` + case-insensitive + `\b`), so the two
// gates agree about what an AC section IS.
const RE_AC_HEADING = /^#{2,4}[ \t]+acceptance criteria\b/i;
const RE_WAIVERS_HEADING = /^#{2,4}[ \t]+ac waivers\b/i;

// Task-list box: `- [ ]`, `- [x]`, `* [X]`, optionally indented.
const RE_BOX = /^\s*[-*]\s+\[([ xX])\]\s?(.*)$/;

const RE_STATUS_FIELD = /^-\s+\*\*Status:\*\*\s*(\S+)/;
const RE_CREATED_FIELD = /^-\s+\*\*Created:\*\*\s*(\S+)/;

// Ticket file name: `TKT-NNN-<slug>.md`, NNN optionally lettered (125a).
const RE_TICKET_FILE = /^TKT-(\d+[a-z]?)-.+\.md$/;

// AC id token, e.g. `AC2`, `AC1.1`, `AC12c`. Used to match a waiver row to its
// box. The optional trailing letter mirrors `RE_TICKET_FILE`'s `\d+[a-z]?`: the
// AC standard in `docs/tickets/TEMPLATE.md` says a compound AC must be split,
// and splitting a numbered AC yields lettered children (AC12a/AC12b/AC12c).
// Without it a correctly-waived lettered AC is unparseable and the gate reports
// a false F2/F4/F5, so no such ticket could ever close `done`. (TKT-106f.)
const RE_AC_ID = /\bAC\s?(\d+(?:\.\d+)*[a-z]?)\b/;

// Inline waiver token: uppercase, standalone (not glued to other letters).
// Built from WAIVER_TOKENS so the token list has exactly one definition.
const RE_INLINE_TOKEN = new RegExp(
  `(?:^|[^A-Za-z])(${WAIVER_TOKENS.join('|')})(?![A-Za-z])`,
);

const RE_SEPARATOR_ROW = /^\|(?:\s*:?-+:?\s*\|)+$/;
const RE_DATE = /^\d{4}-\d{2}-\d{2}$/;

/**
 * Split a markdown table row into cells, counting ONLY unescaped pipes. Same
 * escape-aware rule as gate-doc-integrity.mjs / gate-decision-log-table.mjs,
 * so a correctly escaped `\|` inside a reason is not mistaken for a delimiter.
 */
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

const isSeparatorRow = (row) => RE_SEPARATOR_ROW.test(row.trim());
const isPipeRow = (line) => line.trim().startsWith('|');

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

/** Extract the AC id token from a box line or a waiver-row AC cell. */
function acId(text) {
  const m = RE_AC_ID.exec(text);
  return m ? `AC${m[1]}` : null;
}

/** The inline waiver token on a box line, or null. Uppercase only. */
function inlineToken(text) {
  const m = RE_INLINE_TOKEN.exec(text);
  return m ? m[1] : null;
}

// ---------------------------------------------------------------------------
// finding machinery
// ---------------------------------------------------------------------------

const findings = [];

function addFinding(check, file, line, cls, detail) {
  // The ticket is inferred from the file name rather than threaded through
  // every call site: every finding in this gate is about a ticket file, so a
  // per-call `ticket` argument would be one more thing to get wrong.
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

/** ticketNumber -> { created, unticked: [lineNo...] }, for the pin's guards. */
const ticketStats = new Map();

const counters = {
  tickets: 0,
  done: 0,
  doneWithUnticked: 0,
  unticked: 0,
  waived: 0,
  waiverRows: 0,
};

// ---------------------------------------------------------------------------
// the scan
// ---------------------------------------------------------------------------

/**
 * Parse the `## AC waivers` section into rows, with the header/separator
 * validation that the declared 4-column shape (AC | Reason | Approver | Date)
 * requires. A malformed row is reported and does NOT count as naming an AC.
 */
function parseWaivers(abs, lines, section) {
  const rows = [];
  const blocks = [];
  let cur = null;
  section.lines.forEach((line, idx) => {
    if (isPipeRow(line)) {
      if (!cur) {
        cur = { firstLineNo: section.start + idx + 2, rows: [] };
        blocks.push(cur);
      }
      cur.rows.push({ lineNo: section.start + idx + 2, text: line });
    } else {
      cur = null;
    }
  });
  if (blocks.length === 0) return { rows, ok: true };

  const block = blocks[0];
  const headerCells = block.rows[0] ? splitRow(block.rows[0].text).length : 0;
  const hasHeader =
    block.rows.length >= 2 &&
    isSeparatorRow(block.rows[1].text) &&
    splitRow(block.rows[1].text).length === headerCells;

  if (!hasHeader) {
    addFinding(
      'F5',
      abs,
      block.firstLineNo,
      'REGRESSION',
      'waivers table has no valid header+separator pair — the declared shape ' +
        'is `| AC | Reason | Approver | Date |`',
    );
    return { rows, ok: false };
  }
  if (headerCells !== 4) {
    addFinding(
      'F5',
      abs,
      block.firstLineNo,
      'REGRESSION',
      `waivers table header carries ${headerCells} cells, not 4 — the ` +
        'declared shape is `| AC | Reason | Approver | Date |`',
    );
    return { rows, ok: false };
  }

  for (const row of block.rows.slice(2)) {
    if (isSeparatorRow(row.text)) continue;
    counters.waiverRows += 1;
    const cells = splitRow(row.text);
    if (cells.length !== 4) {
      addFinding(
        'F5',
        abs,
        row.lineNo,
        'REGRESSION',
        `waiver row carries ${cells.length} cells, not 4`,
      );
      continue;
    }
    const [acCell, reasonCell, approverCell, dateCell] = cells.map((c) =>
      c.trim(),
    );
    const id = acId(acCell);
    let valid = true;
    if (!id) {
      addFinding(
        'F5',
        abs,
        row.lineNo,
        'REGRESSION',
        `waiver row's AC cell \`${acCell}\` carries no \`AC<n>\` id — a row ` +
          "must name the box it waives by that box's AC id",
      );
      valid = false;
    }
    if (reasonCell === '') {
      addFinding(
        'F6',
        abs,
        row.lineNo,
        'REGRESSION',
        'waiver row has an empty Reason cell — a waiver with no reason is an ' +
          'unexplained hole, not a record',
      );
      valid = false;
    }
    if (approverCell === '') {
      addFinding(
        'F7',
        abs,
        row.lineNo,
        'REGRESSION',
        'waiver row has an empty Approver cell — no one is accountable for ' +
          'the waiver',
      );
      valid = false;
    }
    if (!RE_DATE.test(dateCell)) {
      addFinding(
        'F8',
        abs,
        row.lineNo,
        'REGRESSION',
        `waiver row's Date cell \`${dateCell}\` is not \`YYYY-MM-DD\``,
      );
      valid = false;
    }
    rows.push({ id, lineNo: row.lineNo, valid });
  }
  return { rows, ok: true };
}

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

  const ac = sectionLines(lines, RE_AC_HEADING);
  if (!ac) return; // L4/C9c in gate-doc-integrity owns "no AC section"

  // Collect unticked boxes with their line numbers and AC ids.
  const unticked = [];
  ac.lines.forEach((line, idx) => {
    const m = RE_BOX.exec(line);
    if (!m || m[1] !== ' ') return;
    unticked.push({
      lineNo: ac.start + idx + 2,
      text: m[2],
      id: acId(m[2]),
      inline: inlineToken(m[2]),
    });
  });
  counters.unticked += unticked.length;
  ticketStats.set(tid, { created, unticked: unticked.map((u) => u.lineNo) });

  const waiversSection = sectionLines(lines, RE_WAIVERS_HEADING);
  const { rows } = waiversSection
    ? parseWaivers(abs, lines, waiversSection)
    : { rows: [] };

  // Pair each unticked box with its inline token and its waiver row.
  const namedByRow = new Set();
  for (const row of rows) {
    if (!row.id) continue;
    const match = unticked.find((u) => u.id === row.id);
    if (match) namedByRow.add(row.id);
  }

  for (const u of unticked) {
    const hasRow = u.id !== null && namedByRow.has(u.id);
    if (u.inline && hasRow) {
      counters.waived += 1;
      continue;
    }
    if (u.inline && !hasRow) {
      addFinding(
        'F2',
        abs,
        u.lineNo,
        'REGRESSION',
        `unticked AC marked \`${u.inline}\` inline but no \`## AC waivers\` ` +
          'row names it — a waiver needs both halves (inline token AND a row ' +
          'with reason, approver, date)',
      );
      continue;
    }
    if (!u.inline && hasRow) {
      addFinding(
        'F3',
        abs,
        u.lineNo,
        'REGRESSION',
        `unticked AC has a \`## AC waivers\` row but carries no inline ` +
          '`WAIVED`/`DEFERRED` token — a reader scanning the AC list cannot ' +
          'tell it is waived',
      );
      continue;
    }
    addFinding(
      'F1',
      abs,
      u.lineNo,
      'REGRESSION',
      'unticked AC on a `done` ticket with no waiver — the box is either ' +
        'unfinished work or an unrecorded waiver; tick it, or mark it ' +
        '`WAIVED`/`DEFERRED` inline and record it in `## AC waivers`',
    );
  }

  // Orphan rows: a waiver row naming no unticked box in this ticket.
  for (const row of rows) {
    if (row.id && namedByRow.has(row.id)) continue;
    addFinding(
      'F4',
      abs,
      row.lineNo,
      'REGRESSION',
      `waiver row names \`${row.id ?? '(no id)'}\`, which is not an unticked ` +
        'AC in this ticket — a waiver must name the box it waives',
    );
  }
}

// ---------------------------------------------------------------------------
// baseline classification
// ---------------------------------------------------------------------------

/**
 * Reclassify F1 findings against the pinned baseline.
 *
 * Two conjuncts, both required to suppress a finding: the ticket number is
 * pinned, AND its `Created` is not inside the gated window (so a pinned id
 * reused after adoption cannot inherit the exemption). The first N unticked
 * boxes of a pinned ticket are HISTORICAL-DISCLOSED; any excess blocks.
 * F2-F8 are never pinned — they are the new convention, and no pre-existing
 * ticket carries an `## AC waivers` section to violate it.
 */
const observedBaseline = new Map();

function applyBaseline() {
  const byTicket = new Map();
  for (const f of findings) {
    if (f.check !== 'F1') continue;
    const tid = f.ticket;
    if (!byTicket.has(tid)) byTicket.set(tid, []);
    byTicket.get(tid).push(f);
  }
  for (const [tid, list] of byTicket) {
    const pin = AC_BASELINE.get(tid);
    if (pin === undefined) continue;
    const created = ticketStats.get(tid)?.created ?? null;
    if (created && created >= GATE_ADOPTED_FROM) continue; // pin guard
    list.sort((a, b) => a.line - b.line);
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
    `done-ticket AC gate — ${counters.tickets} ticket files, ` +
      `${counters.done} \`done\`, ${counters.unticked} unticked AC box(es)`,
  );

  if (!quiet) {
    if (regressions.length > 0) {
      console.log(`\nREGRESSION — ${regressions.length}`);
      for (const f of regressions.sort(
        (a, b) => a.file.localeCompare(b.file) || a.line - b.line,
      )) {
        console.log(`  [${f.check}] ${rel(f.file)}:${f.line} — ${f.detail}`);
      }
    }
    if (historical.length > 0) {
      console.log(
        `\nHISTORICAL-DISCLOSED — ${historical.length} (pinned, reported, never rewritten)`,
      );
      for (const f of historical.sort(
        (a, b) => a.file.localeCompare(b.file) || a.line - b.line,
      )) {
        console.log(
          `  [${f.check}] ${rel(f.file)}:${f.line} — unticked AC pinned at adoption`,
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
      `\nPinned baseline — ${observedBaseline.size} ticket(s), ${total} box(es) ` +
        'HISTORICAL-DISCLOSED (pre-adoption defects, never rewritten):',
    );
    for (const [tid, v] of [...observedBaseline].sort((a, b) =>
      a[0].localeCompare(b[0]),
    )) {
      console.log(`  ${tid} — ${v.suppressed}/${v.pinned} pinned box(es)`);
    }
  }

  const healed = [...AC_BASELINE.keys()].filter(
    (tid) => !observedBaseline.has(tid),
  );
  if (healed.length > 0) {
    console.log(
      `\nHEALED — ${healed.length} pinned ticket(s) no longer observe the ` +
        'defect (safe to remove from AC_BASELINE):',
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
  created = '2026-10-07',
  acs = [],
  waivers = null,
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
    ...acs,
  ];
  if (waivers) lines.push('', '## AC waivers', '', ...waivers);
  lines.push('');
  return lines.join('\n');
}

const box = (mark, text) => `- [${mark}] ${text}`;
const WAIVER_HEADER = [
  '| AC | Reason | Approver | Date |',
  '| --- | ------ | -------- | ---- |',
];

const CASES = [
  {
    name: 'AC1 clean done ticket, all ticked -> pass',
    file: 'TKT-901-fixture.md',
    text: fixture({ acs: [box('x', 'AC1 — one'), box('x', 'AC2 — two')] }),
    expect: 0,
  },
  {
    name: 'AC4 unticked AC, no waiver -> block',
    file: 'TKT-902-fixture.md',
    text: fixture({ acs: [box('x', 'AC1 — one'), box(' ', 'AC2 — two')] }),
    expect: 1,
  },
  {
    name: 'AC5 inline token, no row -> block',
    file: 'TKT-903-fixture.md',
    text: fixture({
      acs: [
        box('x', 'AC1 — one'),
        box(' ', 'AC2 — two. — WAIVED (superseded)'),
      ],
    }),
    expect: 1,
  },
  {
    name: 'AC6 row present, no inline token -> block',
    file: 'TKT-904-fixture.md',
    text: fixture({
      acs: [box('x', 'AC1 — one'), box(' ', 'AC2 — two')],
      waivers: [...WAIVER_HEADER, '| AC2 | superseded | user | 2026-10-07 |'],
    }),
    expect: 1,
  },
  {
    name: 'AC7 waiver row with empty Reason -> block',
    file: 'TKT-905-fixture.md',
    text: fixture({
      acs: [box('x', 'AC1 — one'), box(' ', 'AC2 — two — WAIVED')],
      waivers: [...WAIVER_HEADER, '| AC2 |  | user | 2026-10-07 |'],
    }),
    expect: 1,
  },
  {
    name: 'AC7b waiver row with empty Approver -> block',
    file: 'TKT-906-fixture.md',
    text: fixture({
      acs: [box('x', 'AC1 — one'), box(' ', 'AC2 — two — DEFERRED')],
      waivers: [...WAIVER_HEADER, '| AC2 | moved to TKT-999 |  | 2026-10-07 |'],
    }),
    expect: 1,
  },
  {
    name: 'AC8 waiver row naming no unticked AC -> block',
    file: 'TKT-907-fixture.md',
    text: fixture({
      acs: [box('x', 'AC1 — one'), box('x', 'AC2 — two')],
      waivers: [...WAIVER_HEADER, '| AC9 | nope | user | 2026-10-07 |'],
    }),
    expect: 1,
  },
  {
    name: 'AC9 fully waived (inline + row) -> pass',
    file: 'TKT-908-fixture.md',
    text: fixture({
      acs: [box('x', 'AC1 — one'), box(' ', 'AC2 — two — WAIVED')],
      waivers: [
        ...WAIVER_HEADER,
        '| AC2 | superseded by TKT-999 | user | 2026-10-07 |',
      ],
    }),
    expect: 0,
  },
  {
    name: 'AC10 unticked ACs on an open ticket -> pass',
    file: 'TKT-909-fixture.md',
    text: fixture({
      status: 'open',
      acs: [box(' ', 'AC1 — one'), box(' ', 'AC2 — two')],
    }),
    expect: 0,
  },
  {
    name: 'AC10b lowercase prose "deferred" is not a waiver -> block',
    file: 'TKT-910-fixture.md',
    text: fixture({
      acs: [
        box('x', 'AC1 — one'),
        box(' ', 'AC2 — two; the ruling is deferred to TKT-999'),
      ],
    }),
    expect: 1,
  },
  {
    name: 'baseline: pinned ticket, pre-adoption, 1 unticked -> pass (reported)',
    file: 'TKT-011-fixture.md',
    text: fixture({ created: '2026-09-05', acs: [box(' ', 'AC1 — one')] }),
    expect: 0,
  },
  {
    name: 'baseline guard: pinned id but Created inside gated window -> block',
    file: 'TKT-011-fixture.md',
    text: fixture({ created: '2026-10-07', acs: [box(' ', 'AC1 — one')] }),
    expect: 1,
  },
  {
    name: 'AC11 lettered unticked AC fully waived -> pass (AC12c regression)',
    file: 'TKT-911-fixture.md',
    text: fixture({
      acs: [box('x', 'AC1a — one'), box(' ', 'AC12c — two. — WAIVED')],
      waivers: [
        ...WAIVER_HEADER,
        '| AC12c | superseded by TKT-999 | user | 2026-10-07 |',
      ],
    }),
    expect: 0,
  },
  {
    name: 'AC11b lettered inline token, no row -> block',
    file: 'TKT-912-fixture.md',
    text: fixture({
      acs: [box('x', 'AC1a — one'), box(' ', 'AC12c — two. — WAIVED')],
    }),
    expect: 1,
  },
];

function selfTest() {
  const script = fileURLToPath(import.meta.url);
  const base = mkdtempSync(join(tmpdir(), 'gate-done-ac-'));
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
  'gate-done-ac-ticked.mjs — READ-ONLY done-ticket acceptance-criteria gate.',
  '',
  'USAGE:',
  '  node scripts/gate-done-ac-ticked.mjs [options]',
  '',
  'OPTIONS:',
  '  --root <dir>   Scan <dir>/docs/tickets instead of the repository.',
  '                 Hermetic: exercises the gate against a throwaway fixture.',
  '  --quiet        Suppress the per-finding listing; keep the summary.',
  '  --self-test    Run the built-in cases under the OS temp dir. Never',
  "                 touches this repository's tickets.",
  '  --help, -h     This text.',
  '',
  'THE RULE:',
  '  A ticket whose Status is `done` may not carry an unticked AC box',
  '  (`- [ ]`) unless the box is waived. A waiver is recorded TWICE:',
  '    (1) an inline UPPERCASE token on the AC line — `WAIVED` or `DEFERRED`',
  '        (`WAIVED` = the criterion is not required for this ticket;',
  '         `DEFERRED` = the criterion is real but verification moved to a',
  '         named follow-up);',
  "    (2) a row in the ticket's `## AC waivers` section:",
  '          | AC | Reason | Approver | Date |',
  '          | --- | ------ | -------- | ---- |',
  '          | AC3 | superseded by TKT-999 | user | 2026-10-07 |',
  '  Both halves are required. `closed` tickets are exempt (canceled,',
  '  superseded or merged are legitimate reasons for ACs to go unmet).',
  '',
  'CHECKS:',
  '  F1 done-ac-unticked            unticked box with neither half',
  '  F2 waivers-inline-without-row  inline token, no waivers row',
  '  F3 waivers-row-without-inline  waivers row, no inline token',
  '  F4 waivers-orphan-row          row names no unticked box',
  '  F5 waivers-bad-row             row is not the 4-column shape',
  '  F6 waivers-bad-reason          row Reason cell is empty',
  '  F7 waivers-bad-approver        row Approver cell is empty',
  '  F8 waivers-bad-date            row Date cell is not YYYY-MM-DD',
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
