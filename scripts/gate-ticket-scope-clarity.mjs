#!/usr/bin/env node
// gate-ticket-scope-clarity.mjs — ticket scope-clarity gate (STRUCTURAL FLOOR).
//
// Owner: devops-qa. Runs from `.husky/pre-commit` (fail-closed) as the
// commit-time assertion behind the ticket-clarity rule adopted
// 2026-10-15.
//
// THE RULE AND ITS HOMES (cited, not restated)
//   The rule is recorded in three canonical places; this gate enforces the
//   structural half of the first and cites the rest:
//     - `docs/house-rules.md` → "Ticket clarity on impl details and scope"
//       (user directive 2026-10-15): a ticket fixes its scope boundaries
//       and its implementation details explicitly. The bullet's
//       "Graded, not merely present" clause names the quality half, the
//       scale, and the audit-the-grade duty.
//     - `AGENTS.md` → QA gate workflow: QA/review also grades the
//       ticket's implementation-detail quality; the pre-commit gate is a
//       structural floor only and never substitutes for the grading.
//     - `.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md`
//       §2b "Grade the ticket's implementation details (quality, not
//       presence)".
//
// STRUCTURAL FLOOR ONLY — WHAT THIS GATE DOES NOT DO
//   The gate proves PRESENCE: the `## Scope` section exists and carries
//   both an In-scope list and an Out-of-scope list, and the
//   `## Implementation details` section exists with a non-placeholder
//   body. It does NOT grade quality. Whether the stated details are
//   sufficient to implement without inventing contract decisions, whether
//   every stated boundary is true of the tree, and whether the ACs and
//   the stated details agree is graded by the QA/review lanes on the
//   scale A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F, with
//   B− the lowest acceptable grade — anything below B− is rejected /
//   request-changes — and the reviewer must AUDIT the grade: the verdict
//   carries the grade plus the per-criterion findings and the executed
//   evidence that set it; a bare letter with no basis is not a grade.
//   The gate encodes no grade and no quality heuristic: a regex cannot
//   judge sufficiency, and a gate that guesses teaches lanes to reach for
//   --no-verify. A structurally clean ticket with vague or wrong impl
//   details still fails review — that failure is a review verdict, never
//   a gate finding.
//
// THE MECHANICAL RULE (the exact rule adopted)
//   For every ticket whose `- **Created:**` date is >= 2026-10-15
//   (RULE_ADOPTED_FROM — anchored to the RULE's adoption date, never to
//   this gate's shipping date):
//     (a) a `## Scope` section exists and contains BOTH an In-scope list
//         and an Out-of-scope list;
//     (b) a `## Implementation details` section exists, its body is
//         non-empty, and it is not unfilled template placeholder text.
//   The gate does NOT look for boundary prose inside the lists — the
//   presence of the two lists is the structural floor; the TRUTH of the
//   stated boundaries is graded by QA/review, never by this gate.
//
// DATE ANCHOR AND GRANDFATHERING
//   Tickets created before RULE_ADOPTED_FROM are HISTORICAL-DISCLOSED:
//   their violations are reported, never block, never rewritten. A
//   ticket with no parseable Created date is classified by number, the
//   same posture as the priority rule's grandfathering: numbered below
//   200 it is grandfathered for the anchor (the template did not bind
//   pre-200 headers — TKT-070 carries `- **Started:**` instead of
//   `- **Created:**`); numbered 200 or up it is GATED, fail-closed —
//   with the anchor broken, the rule is asserted.
//
// GREEN BY MEASUREMENT (not green by suppression)
//   Measured 2026-10-15 against the live corpus: 347 ticket files,
//   ZERO with Created >= 2026-10-15. The gated set is empty at
//   adoption, so the requirement is green by measurement — there is no
//   pin and no suppression. The scan discloses 378 pre-rule violations,
//   all HISTORICAL-DISCLOSED (reported, never rewritten): 347 tickets
//   lack `## Implementation details` (F4); 18 carry no Out-of-scope
//   marker (F3) and 9 no In-scope marker (F2) — TKT-019/TKT-023/
//   TKT-024/TKT-025 carry neither marker; 4 have no `## Scope` section
//   at all (F1: TKT-123, TKT-125, TKT-125q, TKT-260). Every finding
//   was spot-checked against the file: true positives, not regex
//   artifacts.
//
// FINDING TAXONOMY
//   F1 scope-section-missing        no `## Scope` section at all
//   F2 scope-in-scope-missing       `## Scope` carries no In-scope list
//   F3 scope-out-of-scope-missing   `## Scope` carries no Out-of-scope list
//   F4 impl-details-missing         no `## Implementation details` section
//   F5 impl-details-empty           section body has no content outside
//                                   HTML comments and blank lines
//   F6 impl-details-placeholder     body carries a whole-line `<...>`
//                                   template placeholder — ANY leftover
//                                   placeholder line fires; one unfilled
//                                   bullet is a hole, not a near-miss
//
// READ-ONLY BY CONSTRUCTION, outside its own self-test fixtures. On the
// real corpus the only filesystem calls it makes are readdirSync +
// readFileSync, plus one read-only `git diff --cached` in --staged
// mode. It has no --fix flag, no in-place repair path, and no write
// call outside `selfTest()`, which writes throwaway tickets under the OS
// temp dir and removes them (same posture as gate-done-ac-ticked.mjs
// --self-test). A gate that edits the record it audits is worse than no
// gate: it would fabricate the evidence trail the rule exists to
// protect.
//
// EXIT-CODE CONTRACT
//   0  no REGRESSION-class finding (HISTORICAL-DISCLOSED findings may exist)
//   1  at least one REGRESSION-class finding
//   2  usage error or unreadable corpus
//
// SCOPE OF THE SCAN (stated, not hidden)
//   --staged checks the ticket files in the commit
//   (`git diff --cached --name-only --diff-filter=ACM`, filtered to
//   `docs/tickets/TKT-*.md`); with no args it scans the whole corpus.
//   An empty scan is a clean scan and exits 0. A staged pre-rule ticket
//   reports its violations HISTORICAL-DISCLOSED and never blocks — the
//   same posture the sibling gates take toward pre-existing defects.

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
 * The rule-adoption date — the anchor. Per the task: anchored to the
 * RULE (user directive 2026-10-15), never to this gate's shipping date.
 * A pin measured the day the gate shipped would launder every violation
 * written between the rule's adoption and the gate's into "historical".
 */
const RULE_ADOPTED_FROM = '2026-10-15';

const TICKETS_DIR_REL = join('docs', 'tickets');

// ---------------------------------------------------------------------------
// markdown primitives
// ---------------------------------------------------------------------------

const RE_H2 = /^##\s+/;
// Tolerant heading matchers, same shape as gate-done-ac-ticked.mjs /
// gate-audit-placeholder.mjs, so the gates agree about what these
// sections ARE.
const RE_SCOPE_HEADING = /^#{2,4}[ \t]+scope\b/i;
const RE_IMPL_DETAILS_HEADING = /^#{2,4}[ \t]+implementation details\b/i;
/**
 * The Scope section does NOT end at an in-scope / out-of-scope
 * subheading: TKT-026 and TKT-027 carry `## Out of scope` as the
 * sibling heading that holds the out-of-scope list, and the marker must
 * stay visible to the check.
 */
const RE_SCOPE_TERMINATOR = /^##\s+(?!in scope\b|out of scope\b)/i;
/**
 * An In-scope / Out-of-scope list marker: the leading phrase of a line,
 * after an optional heading marker, list marker, or bold decoration.
 * Observed corpus shapes: `- In scope:`, `### In scope:`,
 * `- **In scope:**`, `In scope:`, `- Out of scope / non-goals:`,
 * `## Out of scope`, `- non-goals:`. Mid-line mentions ("the in-scope
 * list above") do NOT match — the marker must lead its line.
 */
const RE_IN_SCOPE_MARKER =
  /^\s*(?:#{1,6}\s+|[-*+]\s+)?(?:\*\*|__)?\s*in scope\b/i;
const RE_OUT_SCOPE_MARKER =
  /^\s*(?:#{1,6}\s+|[-*+]\s+)?(?:\*\*|__)?\s*(?:out of scope|non[- ]?goals?)\b/i;

const RE_CREATED_FIELD = /^-\s+\*\*Created:\*\*\s*(\S+)/;
const RE_DATE = /^\d{4}-\d{2}-\d{2}$/;

// Ticket file name: `TKT-NNN-<slug>.md`, NNN optionally lettered (125a).
const RE_TICKET_FILE = /^TKT-(\d+[a-z]?)-.+\.md$/;

/**
 * A whole-line angle-bracket placeholder: the entire trimmed line (after
 * a list marker is stripped) is `<...>` with no nested angle brackets.
 * Same detector shape as gate-audit-placeholder.mjs — angle brackets
 * inside real prose (`columns named <missing>`) are NOT placeholders.
 */
const RE_PLACEHOLDER = /^<[^<>\n]+>$/;

// List marker whose removal exposes a whole-line placeholder: `- <...>`,
// `* <...>`, `1. <...>` (indented forms included).
const RE_LIST_MARKER = /^\s*(?:[-*+]|\d+\.)\s+/;

function rel(absPath) {
  return relative(ROOT, absPath).split(sep).join('/');
}

/**
 * Slice a `## <heading>` section (tolerant match) out of a line array.
 * `terminator` defaults to the next exactly-`##` heading; the Scope
 * section passes RE_SCOPE_TERMINATOR so an in-scope / out-of-scope
 * subheading does not end the slice.
 */
function sectionLines(lines, re, terminator = RE_H2) {
  const start = lines.findIndex((l) => re.test(l));
  if (start === -1) return null;
  let end = lines.length;
  for (let i = start + 1; i < lines.length; i += 1) {
    if (terminator.test(lines[i])) {
      end = i;
      break;
    }
  }
  return { start, end, lines: lines.slice(start + 1, end) };
}

/**
 * Drop HTML-comment blocks (`<!-- ... -->`, possibly multi-line) from a
 * section's lines. The TEMPLATE.md comment blocks document the rules in
 * place; their illustrative tokens are not content. Same helper as
 * gate-audit-placeholder.mjs.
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
  // The ticket is inferred from the file name rather than threaded
  // through every call site: every finding in this gate is about a
  // ticket file.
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

const counters = {
  tickets: 0,
  gated: 0,
  prerule: 0,
};

// ---------------------------------------------------------------------------
// the scan
// ---------------------------------------------------------------------------

/**
 * Classify a ticket's findings: REGRESSION (gated) or
 * HISTORICAL-DISCLOSED (pre-rule / grandfathered). See DATE ANCHOR AND
 * GRANDFATHERING in the header.
 */
function classification(tid, created) {
  if (created !== null) return created >= RULE_ADOPTED_FROM;
  // No parseable Created: pre-200 grandfathered, 200+ fail-closed.
  const num = parseInt(tid.replace(/^TKT-/, ''), 10);
  return num >= 200;
}

function checkTicket(abs) {
  const name = basename(abs);
  const parsed = RE_TICKET_FILE.exec(name);
  if (!parsed) return; // not a ticket file this gate can assert about
  const tid = `TKT-${parsed[1]}`;

  const lines = readFileSync(abs, 'utf8').split('\n');
  counters.tickets += 1;

  const createdM = lines.find((l) => RE_CREATED_FIELD.test(l));
  const raw = createdM ? RE_CREATED_FIELD.exec(createdM)[1].slice(0, 10) : null;
  const created = raw !== null && RE_DATE.test(raw) ? raw : null;

  const gated = classification(tid, created);
  if (gated) counters.gated += 1;
  else counters.prerule += 1;
  const cls = gated ? 'REGRESSION' : 'HISTORICAL-DISCLOSED';

  // ---- (a) the Scope section and its two lists ----------------------
  const scope = sectionLines(lines, RE_SCOPE_HEADING, RE_SCOPE_TERMINATOR);
  if (!scope) {
    addFinding(
      'F1',
      abs,
      null,
      cls,
      'no `## Scope` section — a ticket fixes its scope boundaries ' +
        'explicitly; the section carries the In-scope and Out-of-scope ' +
        'lists (tolerant `#{2,4}` heading matcher)',
    );
  } else {
    if (!scope.lines.some((l) => RE_IN_SCOPE_MARKER.test(l))) {
      addFinding(
        'F2',
        abs,
        scope.start + 1,
        cls,
        'the `## Scope` section carries no In-scope list — name what ' +
          'this ticket does, as a leading list marker (`- In scope:`, ' +
          '`### In scope:`, …)',
      );
    }
    if (!scope.lines.some((l) => RE_OUT_SCOPE_MARKER.test(l))) {
      addFinding(
        'F3',
        abs,
        scope.start + 1,
        cls,
        'the `## Scope` section carries no Out-of-scope list — naming ' +
          'a dependency is not enough; state which half is this ' +
          "ticket's work and which half belongs to the owning ticket " +
          '(`- Out of scope / non-goals:`, …)',
      );
    }
  }

  // ---- (b) the Implementation details section -------------------------
  const impl = sectionLines(lines, RE_IMPL_DETAILS_HEADING);
  if (!impl) {
    addFinding(
      'F4',
      abs,
      null,
      cls,
      'no `## Implementation details` section — the details this ' +
        'ticket commits to (event names, message shapes, struct layout, ' +
        "protocol variants, the seam's trait boundary) are written in " +
        'the ticket, not left to the implementer',
    );
  } else {
    const content = stripComments(impl.lines).filter((l) => l.trim() !== '');
    if (content.length === 0) {
      addFinding(
        'F5',
        abs,
        impl.start + 1,
        cls,
        '`## Implementation details` section is empty (no content ' +
          'outside HTML comments and blank lines) — write the details ' +
          'the ticket commits to',
      );
    } else {
      const hits = [];
      for (const l of content) {
        const t = l.trim().replace(RE_LIST_MARKER, '').trim();
        if (RE_PLACEHOLDER.test(t)) hits.push(t);
      }
      if (hits.length > 0) {
        addFinding(
          'F6',
          abs,
          impl.start + 1,
          cls,
          '`## Implementation details` body still carries unfilled ' +
            `template placeholder token(s) ${hits.map((h) => `\`${h}\``).join(', ')} — ` +
            'replace every placeholder line with the details this ' +
            'ticket commits to (one leftover placeholder bullet is a ' +
            'hole, not a near-miss)',
        );
      }
    }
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
    `ticket scope-clarity gate — ${counters.tickets} ticket file(s) ` +
      `scanned (${counters.gated} gated [Created >= ${RULE_ADOPTED_FROM}], ` +
      `${counters.prerule} pre-rule/grandfathered)`,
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
        `\nHISTORICAL-DISCLOSED — ${historical.length} (pre-rule / grandfathered, reported, never rewritten)`,
      );
      for (const f of historical.sort(
        (a, b) => a.file.localeCompare(b.file) || (a.line ?? 0) - (b.line ?? 0),
      )) {
        const at = f.line ? `:${f.line}` : '';
        console.log(
          `  [${f.check}] ${rel(f.file)}${at} — pre-rule violation, disclosed`,
        );
      }
    }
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

/**
 * Build a minimal fixture ticket. Defaults are the fully conforming
 * post-rule shape; each case opts into a violation.
 */
function fixture({
  created = '2026-10-15',
  withCreated = true,
  scope = 'full', // 'full' | 'in-only' | 'none'
  impl = 'full', // 'full' | 'empty' | 'placeholder' | 'mixed' | 'none'
} = {}) {
  const lines = [
    '# Ticket: fixture',
    '',
    '- **Type:** patch',
    '- **Priority:** P6',
    '- **Tags:** process',
    '- **Status:** open',
    '- **Responsible agent:** devops-qa',
  ];
  if (withCreated) lines.push(`- **Created:** ${created}`);
  lines.push('');
  if (scope !== 'none') {
    lines.push('## Scope', '');
    if (scope === 'full') {
      lines.push(
        '- In scope:',
        '  - the gate script and its wiring',
        '- Out of scope / non-goals:',
        '  - quality grading, pre-rule retrofit',
      );
    } else if (scope === 'in-only') {
      lines.push('- In scope:', '  - the gate script');
    }
    lines.push('');
  }
  if (impl !== 'none') {
    lines.push('## Implementation details', '');
    if (impl === 'full') {
      lines.push('<!-- guidance comment: the rule and its homes -->');
      lines.push(
        '- Finding taxonomy F1-F6; section matchers for `## Scope` and ' +
          '`## Implementation details`; the Created-date anchor 2026-10-15.',
      );
      lines.push(
        '- Consumed-interface boundary: this ticket owns the gate seam; ' +
          'quality grading belongs to QA/review, never to the gate.',
      );
      lines.push(
        '- The audit row may name columns `<missing>` mid-sentence — ' +
          'angle brackets inside prose are not placeholders.',
      );
    } else if (impl === 'empty') {
      lines.push('<!-- only a comment; no content lines -->');
    } else if (impl === 'placeholder') {
      lines.push(
        '- <event names, message shapes, struct layout, protocol variants, the seam trait boundary>',
        '- <for every consumed interface: where the boundary sits>',
      );
    } else if (impl === 'mixed') {
      lines.push('- Finding taxonomy F1-F6.');
      lines.push('- <leftover placeholder bullet>');
    }
    lines.push('');
  }
  lines.push('## Acceptance criteria', '', '- [ ] AC1 — one', '');
  return lines.join('\n');
}

const CASES = [
  {
    name: 'B1 post-rule ticket with no Scope section -> block (F1)',
    file: 'TKT-901-fixture.md',
    text: fixture({ scope: 'none' }),
    expect: 1,
    expectOut: ['F1', 'no `## Scope` section'],
  },
  {
    name: 'B2 post-rule ticket, Scope without an Out-of-scope list -> block (F3)',
    file: 'TKT-902-fixture.md',
    text: fixture({ scope: 'in-only' }),
    expect: 1,
    expectOut: ['F3', 'no Out-of-scope list'],
  },
  {
    name: 'B3 post-rule ticket without Implementation details -> block (F4)',
    file: 'TKT-903-fixture.md',
    text: fixture({ impl: 'none' }),
    expect: 1,
    expectOut: ['F4', 'no `## Implementation details` section'],
  },
  {
    name: 'B4 post-rule ticket, Implementation details empty -> block (F5)',
    file: 'TKT-904-fixture.md',
    text: fixture({ impl: 'empty' }),
    expect: 1,
    expectOut: ['F5', 'empty'],
  },
  {
    name: 'B5 post-rule ticket, Implementation details all-placeholder -> block (F6, names the tokens)',
    file: 'TKT-905-fixture.md',
    text: fixture({ impl: 'placeholder' }),
    expect: 1,
    expectOut: [
      'F6',
      '<event names, message shapes, struct layout, protocol variants, the seam trait boundary>',
      '<for every consumed interface: where the boundary sits>',
    ],
  },
  {
    name: 'B6 post-rule ticket, one leftover placeholder among real lines -> block (F6)',
    file: 'TKT-906-fixture.md',
    text: fixture({ impl: 'mixed' }),
    expect: 1,
    expectOut: ['F6', '<leftover placeholder bullet>'],
  },
  {
    name: 'X1 post-rule ticket, every legitimate shape -> pass',
    file: 'TKT-907-fixture.md',
    text: fixture({}),
    expect: 0,
  },
  {
    name: 'E1 pre-rule ticket (Created 2026-10-14), full violations -> pass, reported',
    file: 'TKT-908-fixture.md',
    text: fixture({ created: '2026-10-14', scope: 'none', impl: 'none' }),
    expect: 0,
    expectOut: ['HISTORICAL-DISCLOSED'],
  },
  {
    name: 'E2 Created exactly on the rule date (boundary is inclusive) -> block',
    file: 'TKT-909-fixture.md',
    text: fixture({ created: '2026-10-15', scope: 'none' }),
    expect: 1,
    expectOut: ['F1'],
  },
  {
    name: 'E3 pre-200 ticket with no Created field, violations -> pass (grandfathered anchor)',
    file: 'TKT-070-fixture.md',
    text: fixture({ withCreated: false, scope: 'none', impl: 'none' }),
    expect: 0,
    expectOut: ['HISTORICAL-DISCLOSED'],
  },
  {
    name: 'E4 post-200 ticket with no Created field, violations -> block (fail-closed anchor)',
    file: 'TKT-910-fixture.md',
    text: fixture({ withCreated: false, scope: 'none' }),
    expect: 1,
    expectOut: ['F1'],
  },
  {
    name: 'E5 empty scan (fixture root with no ticket files) -> pass',
    file: null,
    text: null,
    expect: 0,
  },
];

function selfTest() {
  const script = fileURLToPath(import.meta.url);
  const base = mkdtempSync(join(tmpdir(), 'gate-ticket-scope-clarity-'));
  let failures = 0;
  console.log(`self-test — ${CASES.length} case(s) under ${base}\n`);
  try {
    CASES.forEach((c, i) => {
      const root = join(base, `case-${i + 1}`);
      const dir = join(root, TICKETS_DIR_REL);
      mkdirSync(dir, { recursive: true });
      if (c.file) writeFileSync(join(dir, c.file), c.text, 'utf8');

      // Run WITHOUT --quiet: the blocking cases must NAME the offending
      // check and tokens in the report, not just exit 1.
      let code = -1;
      let out = '';
      try {
        out = execFileSync(process.execPath, [script, '--root', root], {
          encoding: 'utf8',
          stdio: ['ignore', 'pipe', 'pipe'],
        });
        code = 0;
      } catch (err) {
        code = typeof err.status === 'number' ? err.status : 99;
        out = `${err.stdout ?? ''}${err.stderr ?? ''}`;
      }

      const ok =
        code === c.expect &&
        (c.expectOut === undefined ||
          c.expectOut.every((t) => out.includes(t)));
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
  'gate-ticket-scope-clarity.mjs — READ-ONLY ticket scope-clarity gate (structural floor).',
  '',
  'USAGE:',
  '  node scripts/gate-ticket-scope-clarity.mjs [options]',
  '',
  'OPTIONS:',
  '  --staged       Check only ticket files staged for commit',
  '                 (`git diff --cached --name-only --diff-filter=ACM`,',
  '                 filtered to `docs/tickets/TKT-*.md`).',
  '  --root <dir>   Scan <dir>/docs/tickets instead of the repository.',
  '                 Hermetic: exercises the gate against a throwaway fixture.',
  '  --quiet        Suppress the per-finding listing; keep the summary.',
  '  --self-test    Run the built-in cases under the OS temp dir. Never',
  "                 touches this repository's tickets.",
  '  --help, -h     This text.',
  '',
  'THE RULE (tickets created on/after 2026-10-15):',
  '  (a) a `## Scope` section exists and contains BOTH an In-scope list',
  '      and an Out-of-scope list;',
  '  (b) a `## Implementation details` section exists, its body is',
  '      non-empty, and it is not unfilled template placeholder text.',
  '  Pre-rule tickets are HISTORICAL-DISCLOSED: reported, never block,',
  '  never rewritten. A ticket with no parseable Created date is',
  '  grandfathered below 200 and gated (fail-closed) from 200 up.',
  '',
  'STRUCTURAL FLOOR ONLY:',
  '  The gate proves section presence and a non-placeholder body. It',
  '  encodes no grade and no quality heuristic — whether the stated',
  '  details are sufficient, whether the boundaries are true of the',
  '  tree, and whether the ACs and details agree is graded by QA/review',
  '  (scale A+..F, B− floor), and the reviewer audits the grade. See',
  '  docs/house-rules.md, AGENTS.md, and',
  '  .hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md',
  '  §2b.',
  '',
  'CHECKS:',
  '  F1 scope-section-missing        no `## Scope` section at all',
  '  F2 scope-in-scope-missing       `## Scope` carries no In-scope list',
  '  F3 scope-out-of-scope-missing   `## Scope` carries no Out-of-scope list',
  '  F4 impl-details-missing         no `## Implementation details` section',
  '  F5 impl-details-empty           body has no content outside comments',
  '  F6 impl-details-placeholder     body carries a whole-line `<...>` token',
  '',
  'EXIT:',
  '  0  no REGRESSION-class finding',
  '  1  at least one REGRESSION-class finding',
  '  2  usage error / unreadable corpus',
  '',
  'The gate never writes. It has no --fix flag and no repair path.',
].join('\n');

function parseArgs(argv) {
  const opts = { root: null, quiet: false, selfTest: false, staged: false };
  for (let i = 0; i < argv.length; i += 1) {
    const a = argv[i];
    if (a === '--help' || a === '-h') {
      console.log(USAGE);
      process.exit(0);
    } else if (a === '--self-test') {
      opts.selfTest = true;
    } else if (a === '--quiet') {
      opts.quiet = true;
    } else if (a === '--staged') {
      opts.staged = true;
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

  if (opts.staged) {
    // The commit's ticket files, straight from the index. Read-only.
    let staged;
    try {
      staged = execFileSync(
        'git',
        ['diff', '--cached', '--name-only', '--diff-filter=ACM'],
        { cwd: REPO_ROOT, encoding: 'utf8' },
      );
    } catch (err) {
      console.error(`ERROR: cannot read the staged set: ${err.message}`);
      process.exit(2);
    }
    const files = staged
      .split('\n')
      .map((s) => s.trim())
      .filter(Boolean)
      .filter(
        (p) =>
          p.startsWith(`${TICKETS_DIR_REL}/`) &&
          RE_TICKET_FILE.test(basename(p)),
      )
      .map((p) => resolve(REPO_ROOT, p));
    for (const abs of files) checkTicket(abs);
    process.exit(printReport(opts.quiet));
  }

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
  process.exit(printReport(opts.quiet));
}

main();
