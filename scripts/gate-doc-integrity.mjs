#!/usr/bin/env node
// gate-doc-integrity.mjs — TKT-217 documentation-integrity verification gate.
//
// Owner: devops-qa.  Runs as the FINAL gate of the QA pipeline
// (dev -> test -> static -> doc integrity -> lead close; AGENTS.md
// `### QA gate workflow`).
//
// READ-ONLY BY CONSTRUCTION. This process opens every file O_RDONLY and
// never writes under docs/. It has no --fix flag, no in-place repair path,
// and no code path that opens any file for writing except an explicitly
// requested --report path that is refused if it resolves under docs/.
// A gate that edits history is worse than no gate: it would violate
// AGENTS.md:136 and would mutate an append-only record.
//
// EXIT-CODE CONTRACT
//   0  no REGRESSION-class finding (HISTORICAL-DISCLOSED findings may exist)
//   1  at least one REGRESSION-class finding
//   2  usage error or unreadable corpus
//
// CLASSIFICATION
//   REGRESSION           blocks (exit 1)
//   HISTORICAL-DISCLOSED reported, never blocks, never rewritten
//   PLACEHOLDER          template placeholder; not a violation
//   UNDATED              reported loudly; classified HISTORICAL-DISCLOSED
//                        because the finding carries no date to anchor it
//
// HISTORICAL CUTOFF
//   GATE_ADOPTED_FROM is the first calendar day this gate is in force.
//   A finding dated before it is pre-gate baseline -> HISTORICAL-DISCLOSED.
//   A finding dated on/after it is gated. Change this constant ONLY via a
//   new dated row in the TKT-217 decision log; it is the gate's baseline
//   freeze and silently retuning it would hide regressions.
//
// REPORT-ONLY PROBE (TKT-222) — NOT one of the checks below
//   Session-log COVERAGE, appended after the gate was already in force. S1-S3
//   ask whether a section that EXISTS is well-formed; coverage asks whether
//   one exists at all, and "missing" is not a format defect, so no tuning of
//   S1-S3 can reach it. It enumerates committed `Refs: TKT-NNN` commits via
//   `git log` (committed history only — never the dirty working tree) and
//   reports counts plus a bounded sample of uncovered slices, grouped by
//   ticket. It calls NO finding machinery: no addFinding, no class, no
//   baseline, no exit-code contribution, so it cannot move TOTALS and cannot
//   block on a historical commit. Its own output states the blindness — the
//   corpus proves ticket reference + date proximity, never that a section
//   DESCRIBES a commit.
//
// WHAT THIS FILE CHECKS (14 checks, two families, ONE command)
//   Log-history structure  S1 session-heading-conformance
//                         S2 session-stamp-ordering
//                         S3 session-stamp-vs-file-date
//                         D1 decision-log-table-continuity
//                         D2 decision-log-row-cell-count (escape-aware)
//                         D3 decision-log-row-order
//   Ticket lifecycle       L1 ticket-status-present-and-in-vocabulary   (C2 C3)
//                         L2 index-row-resolves-and-no-orphan-ticket   (C4 C5 C6
//                                                                    C15 C16)
//                         L3 agents-in-lifecycle-field-present         (C7 C8)
//                         L4 acceptance-criteria-section-present       (C9)
//                         L5 decision-log-section-present              (C10)
//                         L6 priority-present-or-grandfathered         (C11 C14)
//                         L7 audit-section-present                     (C12)
//                         L8 done-ticket-code-review-record-present    (C13)
//
//   The `Cnn` labels are the project-manager lane's check ids (TKT-217
//   decision row 18), extended by TKT-297 for C13. They are carried in the
//   output so the ticket's audit table reconciles against the gate's, and
//   both id systems are stable.
//
// MERGED, NOT DELEGATED (decision row: "one gate command")
//   The two lanes are merged: L1-L8 were implemented in THIS file, under
//   this file's addFinding / class / exit-code machinery, rather than in a
//   second parser. Two parsers of one corpus drift, and a drift between a
//   green and a red answer is unactionable because nobody can say which is
//   right. DELEGATED_CHECKS below is therefore EMPTY; the seam is kept only
//   so the next out-of-scope assertion has an obvious, reported home.
//   L8 follows the same merge: the code-review record is a ticket-lifecycle
//   fact (does a `done` ticket carry its review?), checked in this file.
//
// THE QA-STAGE CODE REVIEW — WHAT ADOPTION BUYS (L8, TKT-297)
//   L8 is green BY CONSTRUCTION at adoption: at cut time no ticket in the
//   corpus was `Created` on or after 2026-10-25, so every one of the `done`
//   tickets predates CODE_REVIEW_RULE_ADOPTED_FROM and is grandfather. A
//   pre-anchor `done` ticket emits NO per-ticket finding; it is disclosed once,
//   as a counted aggregate line in the summary, so the grandfathering is
//   visible rather than silent. A `done` ticket created ON OR AFTER the anchor
//   with no code-review record is a REGRESSION and blocks — the hard gate the
//   user directive requires. No LIFECYCLE_BASELINE pin is needed: the anchor
//   IS the pin, and it never covers a ticket the rule binds.
//
// LIFECYCLE BASELINE (fingerprint pin — stronger than the date freeze)
//   S/D findings classify by the date stamp on the offending row. A
//   lifecycle finding often has no such row ("TKT-105 has no
//   acceptance-criteria section"), so L1-L7 classify against
//   LIFECYCLE_BASELINE instead: a finding whose key is pinned is
//   HISTORICAL-DISCLOSED, and only a key that is NOT pinned blocks. A pin
//   never covers a ticket whose `- **Created:**` is on/after
//   GATE_ADOPTED_FROM, so a post-gate ticket cannot inherit an exemption.
//   Two classes do not use the pin at all:
//     forward-only  fields the 2026-10-04 directive introduced
//                   (`**Agents (lifecycle):**`, `## Audit`, and the retained
//                   dispatch-pointer `**Responsible agent:**`). 235
//                   identical "field absent" fingerprints would be an
//                   absurd pin, so absence on a PRE-gate ticket is baseline
//                   (reported as a coverage count) and absence on a
//                   POST-gate ticket is a REGRESSION.
//     report-only   a class whose only remedy is a human ruling — currently
//                   C11c, a pre-200 ticket carrying a `Priority:` line the
//                   grandfathering rule forbids. It is reported per ticket
//                   and NEVER blocks, because blocking would hold the gate
//                   red until someone re-levels history, which the same rule
//                   forbids.
//
// BE HONEST ABOUT WHAT ADOPTION BUYS
//   Every lifecycle violation present when this gate was adopted is
//   pinned, so today's run is green BY CONSTRUCTION. That is correct for
//   adoption — a gate that is red on its first run is a gate that gets
//   switched off — and it means the entire value of L1-L7 from here is
//   catching NEW drift: a new ticket that breaks the template, or a
//   pre-existing ticket that breaks it after adoption.

import {
  existsSync,
  mkdirSync,
  readFileSync,
  readdirSync,
  statSync,
  writeFileSync,
} from 'node:fs';
import { basename, dirname, resolve, join, relative, sep } from 'node:path';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const HERE = dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = resolve(HERE, '..');
let ROOT = REPO_ROOT;

/** First calendar day this gate is in force. See HISTORICAL CUTOFF above. */
const GATE_ADOPTED_FROM = '2026-10-05';

/**
 * First calendar day the QA-stage code review (user directive 2026-10-26,
 * TKT-297) is in force — L8's OWN anchor, deliberately NOT GATE_ADOPTED_FROM.
 *
 * L1-L7 classify against GATE_ADOPTED_FROM because their defects predate the
 * corpus they were adopted into. L8 is a rule that did not exist until
 * 2026-10-26, so the date that matters is when the RULE was adopted, not when
 * this file was. Reusing GATE_ADOPTED_FROM would apply L8 to every ticket
 * created on or after 2026-10-05 and light the gate red on adoption — the exact
 * failure the adoption anchor exists to prevent. Compare
 * gate-ticket-scope-clarity.mjs's RULE_ADOPTED_FROM for the same discipline.
 */
const CODE_REVIEW_RULE_ADOPTED_FROM = '2026-10-26';

const SESSIONS_DIR_REL = join('docs', 'sessions');
const TICKETS_DIR_REL = join('docs', 'tickets');

const TEMPLATE_FILES = new Set([
  join('docs', 'sessions', 'TEMPLATE.md'),
  join('docs', 'tickets', 'TEMPLATE.md'),
]);

/**
 * Checks this file does NOT implement, reported rather than silently absent.
 *
 * EMPTY as of the L1-L7 merge. It previously named L1-L7 as delegated to the
 * project-manager lane; those checks are implemented below, so keeping them
 * listed would claim an ownership split that no longer exists and would invite
 * a second parser of the same corpus. An entry added here MUST carry a
 * `reason` saying why it cannot live in this file, and `owner` + `ac`.
 */
const DELEGATED_CHECKS = [];

// ---------------------------------------------------------------------------
// ticket-lifecycle vocabulary and baseline (L1..L7)
// ---------------------------------------------------------------------------

/** TEMPLATE.md:6 declares exactly this status vocabulary. */
const STATUS_VOCABULARY = new Set([
  'draft',
  'open',
  'in-progress',
  'qa',
  'done',
  'closed',
]);

/**
 * Grandfathering boundary. Tickets numbered BELOW this predate the
 * 2026-10-03 Priority directive and are exempt from `**Priority:**`
 * (README.md "Grandfathering"). Letter subtickets (106a..106i, 188a..188d)
 * inherit their parent's number.
 */
const GRANDFATHER_BELOW = 200;

const INDEX_FILE_REL = join('docs', 'tickets', 'README.md');

/**
 * The pinned lifecycle baseline: every lifecycle finding this gate was
 * adopted with, keyed `<check>/<C-id>:<subject>`. A key in this set is
 * HISTORICAL-DISCLOSED (reported, never blocks, never rewritten); a key NOT
 * in this set is a REGRESSION and blocks. Measured 2026-10-04 against the
 * 236-file working-tree corpus.
 *
 * Pinned entries, by class:
 *   C3  1  status outside the declared vocabulary (TKT-016 `superseded` —
 *          reported, NEVER normalised; re-mapping a status is out of scope)
 *   C9c 4  tickets with no acceptance-criteria section under the tolerant
 *          matcher (TKT-105, TKT-106i, TKT-117, TKT-141)
 *   C10 11 tickets with no `## Decision log` section
 *
 * Amend this set ONLY via a new dated row in the TKT-217 decision log. An
 * entry removed here without the underlying corpus being fixed would let a
 * pre-existing defect block the gate forever; an entry added here for a NEW
 * defect would hide a real regression.
 */
const LIFECYCLE_BASELINE = new Set([
  'L1/C3:TKT-016=superseded',
  'L4/C9c:TKT-105',
  'L4/C9c:TKT-106i',
  'L4/C9c:TKT-117',
  'L4/C9c:TKT-141',
  'L5/C10:TKT-023',
  'L5/C10:TKT-024',
  'L5/C10:TKT-025',
  'L5/C10:TKT-106',
  'L5/C10:TKT-106b',
  'L5/C10:TKT-106c',
  'L5/C10:TKT-106d',
  'L5/C10:TKT-106e',
  'L5/C10:TKT-106f',
  'L5/C10:TKT-106g',
  'L5/C10:TKT-106i',
]);

// ---------------------------------------------------------------------------
// markdown primitives
// ---------------------------------------------------------------------------

// Canonical session stamp: `## YYYY-MM-DDTHH:MM:SS±HH:MM — topic`.
// The em-dash (U+2014) with single spaces is what AGENTS.md specifies.
const RE_CANONICAL_STAMP =
  /^## (\d{4}-\d{2}-\d{2})T(\d{2}:\d{2}:\d{2})([+-]\d{2}:\d{2}) — /;
const RE_ANY_STAMP =
  /^## (\d{4}-\d{2}-\d{2})T(\d{2}:\d{2}:\d{2})([+-]\d{2}:?\d{2})/;
const RE_EST_DISCLOSURE = /\(est\.\)/;
// GFM accepts one or more dashes in a header delimiter row.
const RE_SEPARATOR_ROW = /^\|(?:\s*:?-+:?\s*\|)+$/;
const RE_H2 = /^##\s+/;
const RE_DATE_TOKEN = /\b(\d{4}-\d{2}-\d{2})\b/;

// Ticket-header fields. Anchored per line, deliberately NOT multi-line: a
// per-line scan cannot be fooled by a field name appearing mid-prose, and it
// yields the line number every finding is cited by for free.
const RE_STATUS_FIELD = /^-\s+\*\*Status:\*\*\s*(\S+)/;
const RE_RESPONSIBLE_FIELD = /^-\s+\*\*Responsible agent:\*\*/;
const RE_LIFECYCLE_FIELD = /^-\s+\*\*Agents \(lifecycle\):\*\*/;
const RE_PRIORITY_FIELD = /^-\s+\*\*Priority:\*\*\s*(\S+)/;
const RE_CREATED_FIELD = /^-\s+\*\*Created:\*\*\s*(\S+)/;

// Acceptance-criteria matcher, three tiers, per TKT-217 decision row 7
// ("heading-tolerant, or the gate manufactures false violations"). Real
// headings vary: `## Acceptance Criteria`, `## Acceptance criteria (per
// phase):`, `## Acceptance criteria (design-level — …)`. TIER3 is
// authoritative; tiers 1 and 2 are reported as raw counts so a reviewer can
// see what the tolerance hid.
const RE_AC_TIER1 = /^##[ \t]+Acceptance criteria[ \t]*$/;
const RE_AC_TIER2 = /^##[ \t]+Acceptance criteria/;
const RE_AC_TIER3 = /^#{2,4}[ \t]+acceptance criteria\b/i;

const RE_DECISION_LOG_HEADING = /^#{2,4}[ \t]+decision log\b/i;
const RE_AUDIT_HEADING = /^#{2,4}[ \t]+audit\b/i;

// Ticket file name: `TKT-NNN-<slug>.md`, where NNN is digits optionally
// followed by up to 5 lowercase letters for a subticket (106a, 199abc,
// 199abcde). The 5-letter bound is the contract; a longer or uppercase run is
// not a ticket file and is reported as unnameable (L2/C4) instead of being
// silently accepted.
const RE_TICKET_FILE = /^TKT-(\d+[a-z]{0,5})-.+\.md$/;

// Index row: `| [TKT-NNN](target.md) | Title | Type | Tags | Status | Priority |`
const RE_INDEX_ROW = /^\|\s*\[(TKT-[0-9]+[a-z]{0,5})\]\(([^)]+)\)/;

/**
 * Split a markdown table row into cells, counting ONLY unescaped pipes.
 *
 * This is the defect class that bit TKT-214: a naive `count('|')` flags
 * rows that already contain a correctly escaped `\|`. Measured on the live
 * corpus, 49 rows have escape-aware != naive cell counts; a naive counter
 * manufactures false violations on all of them.
 *
 * Two-char escapes are consumed as units so that `\\|` (escaped backslash
 * followed by a REAL cell delimiter) splits the cell, while `\|` does not.
 */
function splitRow(row) {
  const s = row.trim();
  const cells = [];
  let cur = '';
  let started = false;
  let leadingDelim = false;
  let trailingDelim = false;
  let inCodeSpan = false;
  for (let i = 0; i < s.length; i += 1) {
    const ch = s[i];
    // Code span: consume everything between backticks verbatim
    if (ch === '`') {
      inCodeSpan = !inCodeSpan;
      cur += ch;
      started = true;
      trailingDelim = false;
      continue;
    }
    if (inCodeSpan) {
      cur += ch;
      started = true;
      trailingDelim = false;
      continue;
    }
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

function isSeparatorRow(row) {
  return RE_SEPARATOR_ROW.test(row.trim());
}

function isPipeRow(line) {
  return line.trim().startsWith('|');
}

const lineCache = new Map();

/**
 * Read a file's lines, memoised. Every check in this file sees the same bytes
 * for the same path within a run, so a file a parallel lane rewrites
 * mid-scan cannot make two checks disagree about one corpus.
 */
function readLines(absPath) {
  let cached = lineCache.get(absPath);
  if (!cached) {
    cached = readFileSync(absPath, 'utf8').split('\n');
    lineCache.set(absPath, cached);
  }
  return cached;
}

function listFiles(dir, filter) {
  return readdirSync(dir)
    .filter(filter)
    .sort()
    .map((f) => join(dir, f));
}

function rel(absPath) {
  return relative(ROOT, absPath).split(sep).join('/');
}

// ---------------------------------------------------------------------------
// finding machinery
// ---------------------------------------------------------------------------

const CLASSES = [
  'REGRESSION',
  'HISTORICAL-DISCLOSED',
  'PLACEHOLDER',
  'UNDATED',
];

const findings = [];

/**
 * Record one finding.
 *
 * `check` is the id printed in the per-finding listing. `group` is the id the
 * per-check summary table counts under; it defaults to `check` so the
 * single-id checks (S1..S3, D1..D3) are unaffected. A lifecycle finding sets
 * `group` to its `L` id and passes `check` as `L4/C9c`, so the summary table
 * reports one row per `L` check while every finding line still carries the
 * `C` id the project-manager lane's audit table uses.
 */
function addFinding(check, file, line, cls, detail, group) {
  findings.push({
    check,
    group: group ?? check,
    file: rel(file),
    line,
    cls,
    detail,
    key: `${rel(file)}:${line}`,
  });
}

/**
 * Classify a dated finding against the gate's baseline freeze.
 * Pre-gate -> HISTORICAL-DISCLOSED. On/after GATE_ADOPTED_FROM -> REGRESSION.
 */
function classifyByDate(dateStr) {
  if (!dateStr) return 'UNDATED';
  return dateStr < GATE_ADOPTED_FROM ? 'HISTORICAL-DISCLOSED' : 'REGRESSION';
}

/** Anchor a finding to the earliest YYYY-MM-DD token on the offending row. */
function rowDate(line) {
  const m = RE_DATE_TOKEN.exec(line);
  return m ? m[1] : null;
}

// ---------------------------------------------------------------------------
// S1 — session heading conformance
// ---------------------------------------------------------------------------

const s1 = { examined: 0, conforming: 0 };

function checkSessionHeadings(files) {
  for (const abs of files) {
    const lines = readLines(abs);
    lines.forEach((line, idx) => {
      if (!line.startsWith('## ')) return;
      s1.examined += 1;
      const at = idx + 1;
      const body = line.slice(3);

      if (TEMPLATE_FILES.has(rel(abs))) {
        addFinding(
          'S1',
          abs,
          at,
          'PLACEHOLDER',
          'template placeholder line, not a violation: ' + body.slice(0, 60),
        );
        return;
      }

      if (RE_CANONICAL_STAMP.test(line)) {
        s1.conforming += 1;
        return;
      }

      // Disclosed pre-rule stamps. AGENTS.md and house-rules.md:36 both bar
      // touching these; the gate must never propose a correction for them.
      if (RE_EST_DISCLOSURE.test(body)) {
        addFinding(
          'S1',
          abs,
          at,
          'HISTORICAL-DISCLOSED',
          'pre-rule `(est.)` disclosed stamp — immutable, never corrected',
        );
        return;
      }

      const anyStamp = RE_ANY_STAMP.exec(line);
      if (anyStamp && !/^\d{2}:\d{2}:\d{2}[+-]\d{2}:\d{2} /.test(body)) {
        const offset = anyStamp[3];
        if (/^[+-]\d{4}$/.test(offset)) {
          addFinding(
            'S1',
            abs,
            at,
            classifyByDate(anyStamp[1]),
            `non-canonical UTC offset \`${offset}\` (missing colon; ` +
              'AGENTS.md requires ±HH:MM)',
          );
          return;
        }
        addFinding(
          'S1',
          abs,
          at,
          classifyByDate(anyStamp[1]),
          'non-canonical separator between stamp and topic (em-dash ' +
            'with single spaces required)',
        );
        return;
      }

      if (anyStamp) {
        // Stamp present and offset canonical, but the separator is wrong.
        addFinding(
          'S1',
          abs,
          at,
          classifyByDate(anyStamp[1]),
          'non-canonical separator between stamp and topic (em-dash ' +
            'with single spaces required)',
        );
        return;
      }

      // No timestamp at all. Two shapes reach here: a date-only stamp (a
      // real format violation, dated by its own date token — classify it
      // against GATE_ADOPTED_FROM like every other dated finding) and a
      // structural sub-heading carrying no date at all (not a stamp defect).
      const dateOnly = /^(\d{4}-\d{2}-\d{2})\b/.exec(body);
      if (dateOnly) {
        addFinding(
          'S1',
          abs,
          at,
          classifyByDate(dateOnly[1]),
          'heading carries a date-only stamp — no `THH:MM:SS±HH:MM` part ' +
            '(canonical form: `## YYYY-MM-DDTHH:MM:SS±HH:MM — topic`)',
        );
        return;
      }
      addFinding(
        'S1',
        abs,
        at,
        'HISTORICAL-DISCLOSED',
        'heading carries no session stamp — structural sub-heading, ' +
          'not a stamp violation',
      );
    });
  }
}

// ---------------------------------------------------------------------------
// S2 — session stamp ordering (ascending, no duplicates) + S3 — stamp vs file date
// ---------------------------------------------------------------------------

const s2 = { files: 0, pairs: 0, stamps: 0 };
const s3 = { examined: 0 };

function toComparableStamp(m) {
  const offset = m[3].includes(':')
    ? m[3]
    : `${m[3].slice(0, 3)}:${m[3].slice(3)}`;
  return `${m[1]}T${m[2]}${offset}`;
}

function checkSessionOrdering(files) {
  for (const abs of files) {
    if (TEMPLATE_FILES.has(rel(abs))) continue;
    s2.files += 1;
    const lines = readLines(abs);
    const fileDate = (rel(abs).match(/(\d{4}-\d{2}-\d{2})/) || [])[1] || null;
    let prev = null;
    let prevLine = 0;

    lines.forEach((line, idx) => {
      const m = RE_ANY_STAMP.exec(line);
      if (!m) return;
      const at = idx + 1;
      s2.stamps += 1;
      const stamp = toComparableStamp(m);
      const disclosed = RE_EST_DISCLOSURE.test(line);

      if (prev !== null) {
        s2.pairs += 1;
        if (stamp === prev) {
          addFinding(
            'S2',
            abs,
            at,
            'REGRESSION',
            `duplicate stamp \`${stamp}\` (first seen at line ${prevLine}) — ` +
              'house-rules.md:36 requires no duplicates',
          );
        } else if (stamp < prev) {
          // A disclosed pre-rule stamp is never reordered by the gate; an
          // undisclosed out-of-order insert is a REGRESSION wherever it sits.
          addFinding(
            'S2',
            abs,
            at,
            disclosed ? 'HISTORICAL-DISCLOSED' : classifyByDate(m[1]),
            `out-of-order stamp \`${stamp}\` follows \`${prev}\` ` +
              `(line ${prevLine}) — sections must ascend down the file`,
          );
        }
      }
      prev = stamp;
      prevLine = at;

      if (fileDate && m[1] !== fileDate) {
        s3.examined += 1;
        addFinding(
          'S3',
          abs,
          at,
          classifyByDate(m[1]),
          `stamp date ${m[1]} differs from file date ${fileDate} ` +
            '(pre-rule shape: section filed under the day it started)',
        );
      }
    });
  }
}

// ---------------------------------------------------------------------------
// decision-log table structure (D1 continuity, D2 cell count, D3 row order)
// ---------------------------------------------------------------------------

const d1 = { examined: 0, tables: 0, noSection: 0 };
const d2 = { examined: 0, rows: 0, naiveWouldBeWrong: 0 };
const d3 = { examined: 0 };

/**
 * Slice the `## Decision log` section (tolerant heading match) out of a
 * ticket. Sub-headings (###) stay inside the section.
 */
function decisionLogSection(lines) {
  const start = lines.findIndex((l) => /^##\s+decision log/i.test(l));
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
 * Group pipe rows of a section into blocks separated by non-pipe lines.
 * Returns [{ firstLineNo, rows: [{ lineNo, text }] }].
 */
function pipeBlocks(sectionLines, offset) {
  const blocks = [];
  let cur = null;
  sectionLines.forEach((line, idx) => {
    if (isPipeRow(line)) {
      if (!cur) {
        cur = { firstLineNo: offset + idx + 1, rows: [] };
        blocks.push(cur);
      }
      cur.rows.push({ lineNo: offset + idx + 1, text: line });
    } else {
      cur = null;
    }
  });
  return blocks;
}

/** A block opens a real table iff row[1] is a separator matching row[0]. */
function isTableStart(block) {
  if (block.rows.length < 2) return false;
  const head = splitRow(block.rows[0].text).length;
  return (
    isSeparatorRow(block.rows[1].text) &&
    splitRow(block.rows[1].text).length === head
  );
}

/** Anchor a finding to the first YYYY-MM-DD token in the block's rows. */
function blockDate(block) {
  for (const r of block.rows) {
    const d = rowDate(r.text);
    if (d) return d;
  }
  return null;
}

function checkDecisionLogs(files) {
  for (const abs of files) {
    const all = readLines(abs);
    const section = decisionLogSection(all);
    if (!section) {
      d1.noSection += 1;
      continue;
    }
    d1.examined += 1;
    const isTemplate = TEMPLATE_FILES.has(rel(abs));
    const cls = (date) => (isTemplate ? 'PLACEHOLDER' : classifyByDate(date));

    const blocks = pipeBlocks(section.lines, section.start + 1);

    if (blocks.length === 0) {
      // Documented alternative shape: one subsection per decision (TKT-074).
      addFinding(
        'D1',
        abs,
        section.start + 1,
        isTemplate ? 'PLACEHOLDER' : 'HISTORICAL-DISCLOSED',
        'decision log uses the documented per-decision subsection shape ' +
          '(no table) — a format variant, not a defect',
      );
      continue;
    }

    // `intervening[i]` = count of non-blank, non-pipe lines between the end
    // of block i-1 and the start of block i. Zero intervening lines means the
    // two blocks were meant to be ONE table: that is the split defect class.
    const intervening = [];
    for (let i = 1; i < blocks.length; i += 1) {
      const from = blocks[i - 1].firstLineNo + blocks[i - 1].rows.length;
      const to = blocks[i].firstLineNo;
      let n = 0;
      for (let ln = from; ln < to; ln += 1) {
        const text = all[ln - 1] ?? '';
        if (text.trim() !== '' && !isPipeRow(text)) n += 1;
      }
      intervening.push(n);
    }

    let headerCells = null;
    let headerLine = 0;
    let splitReported = false;
    let prevRowDate = null;
    // How many leading rows of the current block are header/separator rather
    // than data. A blank-line-split continuation has NO header of its own,
    // so every one of its rows is data (skipRows = 0).
    let skipRows = 0;

    blocks.forEach((block, bi) => {
      if (isTableStart(block)) {
        skipRows = 2;
        d1.tables += 1;
        headerCells = splitRow(block.rows[0].text).length;
        headerLine = block.firstLineNo;
        splitReported = false;
        prevRowDate = null;
      } else if (bi === 0) {
        skipRows = 1;
        // First block has no valid header+separator pair: either the
        // separator row is missing, or it carries more cells than the
        // header (an unescaped `|` inside the separator itself).
        addFinding(
          'D1',
          abs,
          block.firstLineNo,
          cls(blockDate(block)),
          'pipe rows with no valid header+separator pair — the separator ' +
            'row is missing or has a different cell count than the header',
        );
        headerCells = splitRow(block.rows[0].text).length;
        headerLine = block.firstLineNo;
        splitReported = false;
        prevRowDate = null;
      } else if (intervening[bi - 1] === 0 && headerCells !== null) {
        // Contiguous pipe rows after a blank line, with no heading or prose
        // between them: one logical table rendered as two.
        if (!splitReported) {
          addFinding(
            'D1',
            abs,
            block.firstLineNo,
            cls(blockDate(block)),
            'decision-log table split by a blank line — rendered markdown ' +
              'shows two tables; a table must be contiguous',
          );
          splitReported = true;
        }
        // Continuation rows: none of them is a header.
        skipRows = 0;
        prevRowDate = null;
      } else {
        skipRows = 1;
        addFinding(
          'D1',
          abs,
          block.firstLineNo,
          cls(blockDate(block)),
          'pipe block with no header+separator pair and prose between it ' +
            'and the previous block — malformed table',
        );
        headerCells = splitRow(block.rows[0].text).length;
        headerLine = block.firstLineNo;
        splitReported = false;
        prevRowDate = null;
      }

      // D2 / D3 over this block's data rows, against its own header.
      for (const row of block.rows.slice(skipRows)) {
        if (isSeparatorRow(row.text)) continue;
        const n = splitRow(row.text).length;
        d2.rows += 1;
        // How many of these rows a NAIVE character count would have got
        // wrong. Measured, never hardcoded: a corpus statistic written into
        // a gate's own output rots and then becomes a false claim.
        if (n !== row.text.split('|').length - 2) d2.naiveWouldBeWrong += 1;
        if (headerCells !== null && n !== headerCells) {
          d2.examined += 1;
          addFinding(
            'D2',
            abs,
            row.lineNo,
            cls(rowDate(row.text)),
            `malformed row: ${n} cells vs ${headerCells} in the header ` +
              `(header at :${headerLine}) — unescaped literal \`|\` in a ` +
              'cell, or a short row',
          );
        }
        const d = rowDate(row.text);
        if (d && prevRowDate && d < prevRowDate) {
          d3.examined += 1;
          // Classify by the LATER of the two rows: the disorder cannot have
          // been introduced before the later row existed, so a pair that is
          // entirely pre-gate is baseline, and a pair touching the gated
          // window is a regression wherever the offending row is dated.
          const anchor = d > prevRowDate ? d : prevRowDate;
          addFinding(
            'D3',
            abs,
            row.lineNo,
            cls(anchor),
            `decision row dated ${d} follows a row dated ${prevRowDate} — ` +
              'append-only rows must not be reordered',
          );
        }
        if (d) prevRowDate = d;
      }
    });
  }
}

// ---------------------------------------------------------------------------
// ticket lifecycle (L1..L8) — merged from the project-manager lane
// ---------------------------------------------------------------------------

/**
 * Population and per-file facts for one scan. Every counter here is reported
 * so a reviewer can see the denominator a count was taken over, which is what
 * makes a lifecycle number comparable to the project-manager lane's audit
 * table rather than merely plausible.
 */
const l = {
  tickets: 0,
  postGate: 0,
  indexRows: 0,
  indexPresent: 0,
  statusPresent: 0,
  statusVocab: 0,
  resolvedLinks: 0,
  brokenLinks: 0,
  nonOrphan: 0,
  orphan: 0,
  mirroredStatus: 0,
  mirroredPriority: 0,
  priorityMirrorsChecked: 0,
  uniformRows: 0,
  rawCellRows: 0,
  duplicateNums: 0,
  uniqueNums: 0,
  responsible: 0,
  lifecycle: 0,
  acTier1: 0,
  acTier2: 0,
  acTier3: 0,
  decisionLog: 0,
  priorityCarriers: 0,
  post200: 0,
  post200WithPriority: 0,
  pre200: 0,
  pre200WithPriority: 0,
  audit: 0,
  done: 0,
  codeReviewRecord: 0,
  preAnchorDone: 0,
};

/** Pin keys observed this run, so an unobserved pin can be reported HEALED. */
const observedBaseline = new Set();

/** ticketNumber -> inventory record, for the pin's date guard. */
const ticketByNum = new Map();

/** Ticket files whose name carries no parseable `TKT-NNN` number. */
const unnameableTickets = [];

/**
 * Classify a lifecycle finding.
 *
 * Two conjuncts, both required to suppress a finding:
 *   1. its key is in the pinned baseline (LIFECYCLE_BASELINE), AND
 *   2. the subject ticket's `- **Created:**` is not inside the gated window,
 *      so a post-gate ticket can never inherit an exemption.
 * Anything else is a REGRESSION and blocks.
 */
function classifyLifecycle(pinKey, ticketNum) {
  if (!LIFECYCLE_BASELINE.has(pinKey)) return 'REGRESSION';
  const created = ticketByNum.get(ticketNum)?.created ?? null;
  if (created && created >= GATE_ADOPTED_FROM) return 'REGRESSION';
  observedBaseline.add(pinKey);
  return 'HISTORICAL-DISCLOSED';
}

/**
 * Record one lifecycle finding.
 *
 * `ticketNum` drives the pin's date guard. `disposition` is either
 *   undefined      pin decides (the normal case),
 *   'report-only'  this class is disclosed but NEVER blocks, whatever the pin
 *                  says — used where the only remedy is a human ruling and
 *                  blocking would be red until someone re-rules history,
 *   'forward-only' the field was introduced by a directive that binds NEW
 *                  tickets: absent on a pre-gate ticket is baseline by
 *                  construction (and reported as a coverage COUNT in the
 *                  notes, not as one finding per ticket), absent on a
 *                  post-gate ticket is a REGRESSION.
 */
function addLifecycle(
  check,
  group,
  abs,
  line,
  pinKey,
  ticketNum,
  detail,
  disposition,
) {
  let cls;
  if (disposition === 'report-only') {
    cls = 'HISTORICAL-DISCLOSED';
    if (LIFECYCLE_BASELINE.has(pinKey)) observedBaseline.add(pinKey);
  } else {
    cls = classifyLifecycle(pinKey, ticketNum);
    if (cls === 'REGRESSION' && disposition === 'forward-only') {
      const t = ticketByNum.get(ticketNum);
      if (!t?.postGate) cls = 'HISTORICAL-DISCLOSED';
    }
  }
  addFinding(`${group}/${check}`, abs, line, cls, detail, group);
}

/** Per-line scan for the first line matching `re`, returning line + capture. */
function scanField(lines, re) {
  for (let i = 0; i < lines.length; i += 1) {
    const m = re.exec(lines[i]);
    if (m) return { line: i + 1, value: m[1] };
  }
  return null;
}

function scanHeading(lines, re) {
  for (let i = 0; i < lines.length; i += 1) {
    if (re.test(lines[i])) return { line: i + 1 };
  }
  return null;
}

/**
 * Build the inventory: one record per ticket file, plus the index rows.
 *
 * Status and Priority are read as the FIRST whitespace-delimited token after
 * the label, because this corpus writes qualifying prose in the value —
 * `- **Status:** done (supervisor close-out 2026-09-23: …)`, and
 * `` `in-progress` (Phase 1 — …) ``. The token is the field's value; the
 * prose is not part of it.
 */
function inventoryTickets(ticketFiles) {
  const tickets = [];
  for (const abs of ticketFiles) {
    const name = basename(abs);
    const parsed = RE_TICKET_FILE.exec(name);
    if (!parsed) {
      // The file is still scanned by D1/D2/D3 (they take the same list), but
      // it carries no parseable ticket number, so no lifecycle assertion can
      // be made about it. Reported once, never a crash: one stray filename
      // must not take the whole gate down with an opaque exit 2.
      unnameableTickets.push({ abs, name });
      continue;
    }
    const num = parsed[1];
    const lines = readLines(abs);
    const status = scanField(lines, RE_STATUS_FIELD);
    const priority = scanField(lines, RE_PRIORITY_FIELD);
    const created = scanField(lines, RE_CREATED_FIELD);
    const responsible = scanHeading(lines, RE_RESPONSIBLE_FIELD);
    const lifecycle = scanHeading(lines, RE_LIFECYCLE_FIELD);
    const acT1 = scanHeading(lines, RE_AC_TIER1);
    const acT2 = scanHeading(lines, RE_AC_TIER2);
    const acT3 = scanHeading(lines, RE_AC_TIER3);
    const decision = scanHeading(lines, RE_DECISION_LOG_HEADING);
    const audit = scanHeading(lines, RE_AUDIT_HEADING);
    const firstField = lines.findIndex((x) => /^-\s+\*\*/.test(x));
    const rec = {
      abs,
      name,
      num,
      tid: `TKT-${num}`,
      lines,
      status,
      priority,
      created: created ? created.value.slice(0, 10) : null,
      statusLine: status ? status.line : null,
      responsible,
      lifecycle,
      ac: { t1: acT1, t2: acT2, t3: acT3 },
      decision,
      audit,
      firstFieldLine: firstField === -1 ? 1 : firstField + 1,
      numeric: parseInt(num, 10),
      post200: parseInt(num, 10) >= GRANDFATHER_BELOW,
    };
    rec.postGate = !!rec.created && rec.created >= GATE_ADOPTED_FROM;
    tickets.push(rec);
    ticketByNum.set(rec.tid, rec);
  }
  l.tickets = tickets.length;
  l.postGate = tickets.filter((t) => t.postGate).length;
  return tickets;
}

/**
 * Parse `docs/tickets/README.md`.
 *
 * Rows carry an unescaped-pipe hazard inside titles, so the link supplies the
 * ticket number and target, and the LAST FIVE cells are read from the right
 * (Title|Type|Tags|Status|Priority): a title containing a literal pipe then
 * costs a title fragment, not a shifted status column. Cell COUNT for C15 is
 * taken escape-aware from the whole row, so a correctly escaped `\|` is not
 * mistaken for a delimiter — the same rule D2 applies.
 */
function parseIndex(abs) {
  const rows = [];
  readLines(abs).forEach((line, idx) => {
    const m = RE_INDEX_ROW.exec(line);
    if (!m) return;
    const cells = splitRow(line);
    const tail = cells.length >= 5 ? cells.slice(-5) : cells;
    rows.push({
      line: idx + 1,
      tid: m[1],
      target: m[2],
      cells: cells.length,
      rawCells: line.split('|').length - 2,
      status: tail.length >= 4 ? tail[3].trim() : '?',
      priority: tail.length >= 5 ? tail[4].trim() : '?',
    });
  });
  l.indexRows = rows.length;
  return rows;
}

/** Strip backticks and case-fold a status token for vocabulary comparison. */
function normalizeStatus(token) {
  return token.trim().replace(/`/g, '').toLowerCase();
}

/**
 * Does a ticket's `## Audit` section carry a code-review row?
 *
 * A row SATISFIES the check only when it carries ALL THREE conjuncts, on the
 * same row — not scattered across the section, because the rule is one
 * reviewer, one grade, one row:
 *   (a) the token `Code review` (case-insensitive) — the row is a code-review
 *       record, not some other audit row (a close verdict, a gate row);
 *   (b) a `-lead` owner token in the Owner cell — the reviewer-independence
 *       carrier, `/\b[a-z]+-lead\b/`;
 *   (c) a passing grade token — `/\bgrade\s*A(?:\+)?(?![−-])/i`, i.e. `grade A`
 *       or `grade A+` and NOT `grade A−` / `grade A-`.
 *
 * (c) is anchored on the literal word `grade` on purpose. A row reading
 * `Code review: grade A− (below the A floor) — reopened` contains a bare `A`
 * in "the `A` floor"; a matcher that did not require the keyword would read
 * that as a pass and let a FAILED review close a ticket. The negative
 * lookahead (`−` U+2212 and `-`) rejects the failing grades the floor exists to
 * catch, including the ASCII-hyphen spelling.
 *
 * The section is sliced from the `## Audit` heading to the next `##` heading
 * (same boundary rule D1 uses), then scanned with the escape-aware splitRow
 * D2 uses: a verdict cell holding an escaped `\|` is ONE cell, so it cannot
 * shift the Owner cell out from under the `-lead` test. The owner test is run
 * on the SECOND escape-aware cell only (cell 0 is the date, per the TEMPLATE's
 * row shape `| date | owner | gate/commit | result |`).
 */
const RE_CODE_REVIEW_TOKEN = /code review/i;
const RE_LEAD_OWNER = /\b[a-z]+-lead\b/;
const RE_PASSING_GRADE = /\bgrade\s*A(?:\+)?(?![−-])/i;
const AUDIT_OWNER_CELL = 1;

function auditSection(lines) {
  const start = lines.findIndex((x) => RE_AUDIT_HEADING.test(x));
  if (start === -1) return null;
  let end = lines.length;
  for (let i = start + 1; i < lines.length; i += 1) {
    if (RE_H2.test(lines[i])) {
      end = i;
      break;
    }
  }
  return lines.slice(start + 1, end);
}

function codeReviewRecord(lines) {
  const section = auditSection(lines);
  if (!section) return false;
  for (const row of section) {
    if (!isPipeRow(row)) continue;
    const cells = splitRow(row);
    const owner =
      cells.length > AUDIT_OWNER_CELL ? cells[AUDIT_OWNER_CELL] : '';
    if (
      RE_CODE_REVIEW_TOKEN.test(row) &&
      RE_LEAD_OWNER.test(owner) &&
      RE_PASSING_GRADE.test(row)
    ) {
      return true;
    }
  }
  return false;
}

function checkTicketLifecycle(ticketFiles) {
  const tickets = inventoryTickets(ticketFiles);
  const indexAbs = join(ROOT, INDEX_FILE_REL);
  const rows = existsSync(indexAbs) ? parseIndex(indexAbs) : [];

  // A missing index makes every index assertion UNVERIFIABLE, which is a
  // failure, not a pass: a gate that cannot check must not report green.
  if (!existsSync(indexAbs)) {
    addLifecycle(
      'C0',
      'L2',
      indexAbs,
      1,
      'L2/C0:index-absent',
      null,
      'ticket index docs/tickets/README.md is absent — every index ' +
        'assertion (link resolution, orphan, mirror, cell count) is ' +
        'unverified, so no lifecycle claim can be made',
    );
  }

  // Duplicate ticket numbers: one index row cannot resolve two files, so the
  // mirror checks below are skipped for a duplicated number rather than
  // comparing both files against the same row and reporting a phantom
  // mismatch. The duplication itself is reported once, under C16.
  const filesByTid = new Map();
  for (const t of tickets) {
    if (!filesByTid.has(t.tid)) filesByTid.set(t.tid, []);
    filesByTid.get(t.tid).push(t);
  }
  l.uniqueNums = filesByTid.size;
  const duplicated = [...filesByTid.entries()].filter(([, v]) => v.length > 1);

  // ---- L1 — status present and in the declared vocabulary (C2, C3) -------
  for (const t of tickets) {
    if (t.status) {
      l.statusPresent += 1;
    } else {
      addLifecycle(
        'C2',
        'L1',
        t.abs,
        t.firstFieldLine,
        `L1/C2:${t.tid}`,
        t.tid,
        'no `- **Status:**` header field — every ticket carries one',
      );
    }
    if (!t.status) continue;
    const value = normalizeStatus(t.status.value);
    if (STATUS_VOCABULARY.has(value)) {
      l.statusVocab += 1;
    } else {
      addLifecycle(
        'C3',
        'L1',
        t.abs,
        t.status.line,
        `L1/C3:${t.tid}=${t.status.value}`,
        t.tid,
        `status \`${t.status.value}\` is outside the vocabulary declared at ` +
          'TEMPLATE.md:6 (`draft | open | in-progress | qa | done | closed`) ' +
          '— REPORTED, NEVER NORMALISED: re-mapping a status value is out of ' +
          'scope for this gate and for TKT-217',
      );
    }
  }

  // ---- L2 — the index (C4, C5, C6, C13, C15, C16) ------------------------
  const rowByTid = new Map();
  for (const r of rows) {
    if (!rowByTid.has(r.tid)) rowByTid.set(r.tid, []);
    rowByTid.get(r.tid).push(r);
  }
  const dupTids = new Set(duplicated.map(([tid]) => tid));
  const targets = new Set(rows.map((r) => r.target));

  for (const t of tickets) {
    const row = rowByTid.get(t.tid);
    if (row) {
      l.indexPresent += 1;
    } else {
      addLifecycle(
        'C4',
        'L2',
        t.abs,
        1,
        `L2/C4:${t.tid}`,
        t.tid,
        `ticket file has no row in ${INDEX_FILE_REL} — the index is the ` +
          'ticket’s only discoverable entry, so an unindexed ticket is ' +
          'invisible to every reader who starts from the index',
      );
    }

    // C13: the index status column must mirror the ticket header. Both
    // sides are read as a bare token, so qualifying prose in either cell
    // (there is plenty) is not read as a mismatch.
    const want = t.status ? normalizeStatus(t.status.value) : null;
    if (want && row && !dupTids.has(t.tid)) {
      if (row[0].status.toLowerCase() === want) {
        l.mirroredStatus += 1;
      } else {
        addLifecycle(
          'C13',
          'L2',
          indexAbs,
          row[0].line,
          `L2/C13:${t.tid}`,
          t.tid,
          `index status \`${row[0].status}\` does not mirror the ticket ` +
            `header \`${t.status.value}\``,
        );
      }
    }
  }

  for (const r of rows) {
    const targetAbs = join(ROOT, TICKETS_DIR_REL, r.target);
    if (existsSync(targetAbs)) {
      l.resolvedLinks += 1;
    } else {
      l.brokenLinks += 1;
      addLifecycle(
        'C5',
        'L2',
        indexAbs,
        r.line,
        `L2/C5:${r.target}`,
        null,
        `index row \`${r.tid}\` points at \`${r.target}\`, which does not ` +
          'exist — GREEN BASELINE is 0 broken links, so any non-zero is a ' +
          'regression',
      );
    }
  }

  for (const t of tickets) {
    if (targets.has(t.name)) {
      l.nonOrphan += 1;
    } else {
      l.orphan += 1;
      addLifecycle(
        'C6',
        'L2',
        t.abs,
        1,
        `L2/C6:${t.name}`,
        t.tid,
        `ticket file is orphaned: no ${INDEX_FILE_REL} row links ` +
          `\`${t.name}\` — GREEN BASELINE is 0 orphans`,
      );
    }
  }

  for (const [tid, files] of duplicated) {
    l.duplicateNums += 1;
    for (const t of files) {
      addLifecycle(
        'C16',
        'L2',
        t.abs,
        1,
        `L2/C16:${tid}`,
        tid,
        `ticket number \`${tid}\` is used by ${files.length} files (` +
          `${files.map((f) => f.name).join(', ')}) — one index row cannot ` +
          'resolve two files, and the index-mirror assertions are skipped ' +
          'for this number rather than reported twice',
      );
    }
  }

  for (const r of rows) {
    if (r.cells === 6) {
      l.uniformRows += 1;
    } else {
      addLifecycle(
        'C15',
        'L2',
        indexAbs,
        r.line,
        `L2/C15:${r.tid}`,
        null,
        `index row carries ${r.cells} cells, not 6 — every index row is ` +
          '`Ticket | Title | Type | Tags | Status | Priority`',
      );
    }
    if (r.cells !== r.rawCells) l.rawCellRows += 1;
  }

  // ---- L3 — agents in the ticket's lifecycle (C7, C8) --------------------
  for (const t of tickets) {
    if (t.responsible) {
      l.responsible += 1;
    } else {
      addLifecycle(
        'C7',
        'L3',
        t.abs,
        t.firstFieldLine,
        `L3/C7:${t.tid}`,
        t.tid,
        'no `- **Responsible agent:**` field — the field is KEPT as the ' +
          'dispatch pointer (it is what six `.opencode/agents/*-doc.md` ' +
          'definitions select ownership by), so absence is drift; ' +
          'FORWARD-ONLY, never backfilled',
        'forward-only',
      );
    }
    // C8 coverage is a COUNT in the notes, not one finding per ticket: 239
    // identical "field absent" lines would bury the finding that matters,
    // which is a POST-gate ticket filed without it. That one does block.
    if (t.lifecycle) l.lifecycle += 1;
    else if (t.postGate) {
      addLifecycle(
        'C8',
        'L3',
        t.abs,
        t.firstFieldLine,
        `L3/C8:${t.tid}`,
        t.tid,
        'no `- **Agents (lifecycle):**` list on a ticket created inside the ' +
          'gated window — the 2026-10-04 directive requires NEW tickets to ' +
          'list EVERY agent in the lifecycle (author, implementer(s), ' +
          'testing, QA, closer); backfilling it into older tickets would ' +
          'fabricate attribution for historical work',
      );
    }
  }

  // ---- L4 — acceptance-criteria section (C9a/C9b/C9c) --------------------
  for (const t of tickets) {
    if (t.ac.t1) l.acTier1 += 1;
    if (t.ac.t2) l.acTier2 += 1;
    if (t.ac.t3) {
      l.acTier3 += 1;
    } else {
      addLifecycle(
        'C9c',
        'L4',
        t.abs,
        t.firstFieldLine,
        `L4/C9c:${t.tid}`,
        t.tid,
        'no acceptance-criteria section under the TOLERANT matcher ' +
          '(`#{2,4}` + case-insensitive + `\\b`) — a ticket with no runnable ' +
          'ACs has no close bar',
      );
    }
  }

  // ---- L5 — decision-log section (C10) -----------------------------------
  for (const t of tickets) {
    if (t.decision) {
      l.decisionLog += 1;
    } else {
      addLifecycle(
        'C10',
        'L5',
        t.abs,
        t.firstFieldLine,
        `L5/C10:${t.tid}`,
        t.tid,
        'no `## Decision log` section — a decision with no recorded ' +
          'reasoning is indistinguishable from a decision nobody made; ' +
          'NOTE: D1 cannot see this absence, it only reports on tables ' +
          'that exist',
      );
    }
  }

  // ---- L6 — priority present-or-grandfathered (C11a/b/c, C14) ------------
  for (const t of tickets) {
    if (t.priority) {
      l.priorityCarriers += 1;
      if (t.post200) l.post200WithPriority += 1;
      else {
        l.pre200WithPriority += 1;
        addLifecycle(
          'C11c',
          'L6',
          t.abs,
          t.priority.line,
          `L6/C11c:${t.tid}`,
          t.tid,
          `pre-${GRANDFATHER_BELOW} ticket carries \`- **Priority:** ` +
            `${t.priority.value}\`, which README.md’s Grandfathering rule ` +
            'says it MUST NOT have — REPORTED, NEVER FIXED: re-levelling a ' +
            'historical record is forbidden and AC7 forbids modification. ' +
            'This class NEVER blocks: the rule-versus-corpus contradiction ' +
            'needs a user or PM ruling, and blocking would hold the gate red ' +
            'until someone re-levels history, which the same rule forbids',
          'report-only',
        );
      }
    }
    if (t.post200) {
      l.post200 += 1;
      if (!t.priority) {
        addLifecycle(
          'C11a',
          'L6',
          t.abs,
          t.firstFieldLine,
          `L6/C11a:${t.tid}`,
          t.tid,
          `no \`- **Priority:**\` field on a ticket numbered ${t.tid}, ` +
            'which the 2026-10-03 directive requires of every ticket from ' +
            `${GRANDFATHER_BELOW} forward — 0 expected`,
        );
      }
    } else {
      l.pre200 += 1;
    }
  }

  for (const t of tickets) {
    if (!t.priority) continue;
    const row = rowByTid.get(t.tid);
    if (!row || dupTids.has(t.tid)) continue;
    l.priorityMirrorsChecked += 1;
    if (row[0].priority === t.priority.value) {
      l.mirroredPriority += 1;
    } else {
      addLifecycle(
        'C14',
        'L6',
        indexAbs,
        row[0].line,
        `L6/C14:${t.tid}`,
        t.tid,
        `index Priority \`${row[0].priority}\` does not mirror the ticket ` +
          `header \`- **Priority:** ${t.priority.value}\` (the header line is ` +
          'the single source of truth; `—` means grandfathered, NOT P10)',
      );
    }
  }

  // ---- L7 — Audit section (C12) ------------------------------------------
  // Coverage is a COUNT in the notes (the field is new as of 2026-04 and
  // 233 tickets predate it, so one finding per ticket would be pure noise).
  // A post-gate ticket filed without it IS a finding and does block: that is
  // the whole forward-only obligation.
  for (const t of tickets) {
    if (t.audit) {
      l.audit += 1;
    } else if (t.postGate) {
      addLifecycle(
        'C12',
        'L7',
        t.abs,
        t.firstFieldLine,
        `L7/C12:${t.tid}`,
        t.tid,
        'no `## Audit` section on a ticket created inside the gated ' +
          'window, so no QA result, gate row or commit SHA is recorded on ' +
          'it — the section is mandatory on new tickets; older tickets are ' +
          'never backfilled into it (a backfilled QA row would be a false ' +
          'audit record)',
      );
    }
  }

  // ---- L8 — code-review record (C13) --------------------------------------
  // The QA-stage code review (user directive 2026-10-26, TKT-297). A `done`
  // ticket created on or after CODE_REVIEW_RULE_ADOPTED_FROM MUST carry a
  // `## Audit` row that records ALL THREE of:
  //   (a) the `Code review` token (case-insensitive) — the row exists;
  //   (b) a `-lead` owner in the Owner cell — the reviewer-independence
  //       carrier: the reviewer is the team lead or the owning lane's lead,
  //       never the implementer and never the dev agent that wrote the change;
  //   (c) a passing grade token `grade A` or `grade A+`, and NOT `grade A−`
  //       or `grade A-`. The literal keyword `grade` is mandatory, so a prose
  //       mention of "the `A` floor" cannot satisfy the check.
  //
  // The row is read escape-aware with the SAME splitter D2 uses, so a
  // correctly escaped `\|` inside a verdict cell is one cell and does not
  // shift the Owner cell out from under the `-lead` test.
  //
  // Exempt: `closed` tickets (canceled/superseded/merged — a legitimate close
  // with no review) and every non-`done` state. The gate never flags in-flight
  // work, and `done` is the only state the closure rule binds.
  //
  // Classification: pre-anchor `done` tickets are GRANDFATHERED — no
  // per-ticket finding, ever. They are disclosed once, as a counted aggregate
  // line in the summary (`l.preAnchorDone`), so the grandfathering is visible
  // and reconcilable rather than silent. A post-anchor `done` ticket without
  // the record is a REGRESSION and blocks. No LIFECYCLE_BASELINE pin applies:
  // the anchor is L8's own pin and it never covers a ticket the rule binds.
  for (const t of tickets) {
    const status = t.status ? normalizeStatus(t.status.value) : null;
    if (status !== 'done') continue;
    l.done += 1;
    // GRANDFATHERED: a pre-anchor `Created:` date, OR no parseable date at all.
    // The no-date case is deliberate (TKT-297 decision log, 2026-10-26): a
    // missing `Created:` header is a defect no gate owns — no L1-L7 check reads
    // it — and fail-closing on it emits a factually FALSE REGRESSION against a
    // ticket that demonstrably closed before this rule existed. Measured:
    // TKT-106r and TKT-272 are `done` with no `Created:` line, and their own
    // `- **Status:**` lines record closure on 2026-10-18, eight days before the
    // 2026-10-26 anchor. L8's rule is "a ticket CLOSED after adoption must carry
    // a review"; a ticket that cannot be SHOWN to have closed after adoption
    // must not be treated as having done so.
    if (!t.created || t.created < CODE_REVIEW_RULE_ADOPTED_FROM) {
      l.preAnchorDone += 1;
      continue;
    }
    if (codeReviewRecord(t.lines)) {
      l.codeReviewRecord += 1;
      continue;
    }
    addLifecycle(
      'C13',
      'L8',
      t.abs,
      t.statusLine ?? t.firstFieldLine,
      `L8/C13:${t.tid}`,
      t.tid,
      `\`done\` ticket created ${t.created ?? '(no date)'} — on/after the ` +
        `${CODE_REVIEW_RULE_ADOPTED_FROM} code-review rule — carries no ` +
        '`## Audit` row recording the QA-stage code review: the row must ' +
        'carry the `Code review` token, a `-lead` owner (the reviewer is ' +
        'the team lead, NEVER the implementer), and a `grade A`/`grade A+` ' +
        'token. `A−` and below FAIL the review and cannot satisfy it — ' +
        'No row, no close (TKT-297, house-rules.md)',
    );
  }

  // ---- L2 — unnameable ticket files (reported, never a crash) ------------
  for (const bad of unnameableTickets) {
    addLifecycle(
      'C4',
      'L2',
      bad.abs,
      1,
      `L2/C4:${bad.name}`,
      null,
      `ticket file name \`${bad.name}\` does not match \`TKT-NNN-<slug>.md\` ` +
        '(letters allowed on NNN for subtickets), so it has no ticket number ' +
        'and cannot be linked from the index by number — its decision log is ' +
        'still checked by D1/D2/D3',
    );
  }

  return tickets;
}

/** Pin entries this run did not observe — reported, never a violation. */
function healedBaseline() {
  return [...LIFECYCLE_BASELINE].filter((k) => !observedBaseline.has(k));
}

// ---------------------------------------------------------------------------
// session-log COVERAGE probe (TKT-222) — REPORTS ONLY, never blocks
// ---------------------------------------------------------------------------
//
// WHY A SEPARATE PROBE AND NOT ANOTHER S/L CHECK
//   S1/S2/S3 ask whether a section that EXISTS is well-formed and in order.
//   Coverage asks whether a section exists at all, and "missing" is not a
//   format defect, so no amount of tuning S1-S3 can surface it. TKT-222's
//   background records three real slices that closed with no section, each
//   lost at the delegation layer.
//
// WHAT IT MEASURES
//   Population: every COMMITTED non-merge commit whose message carries a
//   `Refs: TKT-NNN` or `Refs: ADR-NNN` footer — the work-carrying commits the
//   commit-time gate already requires (user ruling 2026-11-19 extends the
//   Refs targets to ADRs). Read from `git log`, so the uncommitted work of
//   every parallel lane in this shared tree is out of scope by construction;
//   the working tree is never consulted for history.
//   A commit counts COVERED when some session section (a) names its ticket or
//   ADR — a `TKT-NNN`/`ADR-NNN` mention or a `Refs:` line in the section
//   body — and (b) carries
//   a stamp date on or after the commit's date, the weakest honest reading of
//   "this section could be about that work".
//
// REPORT-ONLY BY CONSTRUCTION
//   This probe touches none of the finding machinery: it never calls
//   addFinding, never classifies, never reads a baseline, and cannot move
//   TOTALS or the exit code. Historical coverage is a fact about the past that
//   no lane may rewrite, so a measure that blocked would be red on the whole
//   pre-existing corpus and would be switched off — the exact failure TKT-222
//   exists to prevent.

/** How many uncovered commits to name individually (most recent first). */
const COVERAGE_COMMIT_SAMPLE = 10;
/** How many uncovered TICKETS to roll up (highest uncovered count first). */
const COVERAGE_TICKET_SAMPLE = 10;

const RE_REFS_TICKET = /Refs:\s*((?:TKT|ADR)-\d+[a-z]{0,5})/g;
const RE_TICKET_TOKEN = /(?:TKT|ADR)-\d+[a-z]{0,5}/g;

/** Short SHA + ticket + date + subject for every work-carrying commit. */
function readCommittedRefsCommits() {
  const raw = execFileSync(
    'git',
    [
      'log',
      '--no-merges',
      '--date=short',
      '--pretty=format:%H%x1f%ad%x1f%s%x1f%b%x1e',
    ],
    { cwd: ROOT, encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 },
  );
  const commits = [];
  for (const record of raw.split('\x1e')) {
    const trimmed = record.replace(/^\n+/, '');
    if (!trimmed.trim()) continue;
    const [sha, date, subject, body = ''] = trimmed.split('\x1f');
    const tickets = new Set();
    for (const m of `${body}\n${subject}`.matchAll(RE_REFS_TICKET)) {
      tickets.add(m[1]);
    }
    if (tickets.size === 0) continue;
    commits.push({ sha: sha.slice(0, 9), date, subject, tickets });
  }
  return commits;
}

/**
 * Split the session corpus into `## `-headed sections, each with the ticket ids
 * its body names and the stamp date on its heading. A heading with no stamp
 * yields `date: null` — usable for a ticket reference, but never for the date
 * comparison, so a structural sub-heading cannot manufacture coverage.
 */
function indexSessionSections(sessionFiles) {
  const sections = [];
  for (const abs of sessionFiles) {
    if (TEMPLATE_FILES.has(rel(abs))) continue;
    const lines = readLines(abs);
    let cur = null;
    lines.forEach((line, idx) => {
      if (line.startsWith('## ')) {
        const m = RE_ANY_STAMP.exec(line);
        cur = {
          file: abs,
          line: idx + 1,
          date: m ? m[1] : null,
          tickets: new Set(),
        };
        sections.push(cur);
      }
      if (!cur) return;
      for (const t of line.matchAll(RE_TICKET_TOKEN)) cur.tickets.add(t[0]);
    });
  }
  return sections;
}

/**
 * Run the measure. Returns a result object in every case — an unavailable
 * corpus yields `available: false` with a reason, never a throw, because a
 * missing git history must not take the blocking checks down with it.
 */
function probeSessionCoverage(sessionFiles) {
  const base = {
    available: false,
    reason: null,
    sessionFiles: 0,
    sections: 0,
    datedSections: 0,
    tickets: 0,
    commits: 0,
    covered: 0,
    uncovered: [],
    ticketsClean: 0,
    ticketsUncovered: [],
  };
  if (ROOT !== REPO_ROOT) {
    base.reason =
      'skipped: --root fixture mode scans a corpus that is not this ' +
      'repository, so `git log` would report the wrong history';
    return base;
  }
  let commits;
  try {
    commits = readCommittedRefsCommits();
  } catch (err) {
    base.reason = `unavailable: git history unreadable (${err.message})`;
    return base;
  }

  const sections = indexSessionSections(sessionFiles);
  const ticketsInCorpus = [...new Set(sections.flatMap((s) => [...s.tickets]))];
  const ticketSet = new Set(ticketsInCorpus);

  const uncovered = [];
  const uncoveredTickets = new Map();
  let covered = 0;

  for (const c of commits) {
    // A commit is covered when AT LEAST ONE of its tickets has a section
    // naming it with a stamp on/after the commit date. Every ticket that
    // fails that test is tallied under, so a multi-ticket commit is visible
    // under each ticket it left unlogged.
    const failing = [];
    for (const t of [...c.tickets]) {
      const mentioned = sections.some((s) => s.tickets.has(t));
      const compatible = sections.some(
        (s) => s.date && s.date >= c.date && s.tickets.has(t),
      );
      if (!compatible) failing.push({ tid: t, mentioned });
    }
    if (failing.length === 0) {
      covered += 1;
      continue;
    }
    for (const f of failing) {
      const rec = uncoveredTickets.get(f.tid) ?? {
        tid: f.tid,
        commits: 0,
        latest: null,
      };
      rec.commits += 1;
      if (!rec.latest || c.date > rec.latest) rec.latest = c.date;
      uncoveredTickets.set(f.tid, rec);
    }
    uncovered.push({
      sha: c.sha,
      date: c.date,
      subject: c.subject,
      tickets: failing.map((f) => f.tid).join(' '),
      reason: failing.every((f) => !f.mentioned)
        ? 'no session section names the ticket'
        : 'no section naming the ticket is dated on/after the commit',
    });
  }

  return {
    ...base,
    available: true,
    // Measured, not assumed as `sessionFiles.length - 1`: only the files that
    // actually contributed a section count toward the denominator.
    sessionFiles: new Set(sections.map((s) => rel(s.file))).size,
    sections: sections.length,
    datedSections: sections.filter((s) => s.date).length,
    tickets: ticketsInCorpus.length,
    commits: commits.length,
    covered,
    uncovered,
    // Tickets with NO uncovered commit — not "fully covered": the per-ticket
    // measure is the same lower bound as the per-commit one.
    ticketsClean: [...ticketSet].filter((t) => !uncoveredTickets.has(t)).length,
    ticketsUncovered: [...uncoveredTickets.values()].sort(
      (a, b) => b.commits - a.commits || (a.tid < b.tid ? -1 : 1),
    ),
  };
}

/**
 * Render the TKT-222 coverage measure.
 *
 * Deliberately NOT one of the `checks` rows and NOT a note: the per-check
 * table carries a `blocks` column, and a probe that can never block must not
 * appear in a table whose reader scans for YES under that heading.
 */
function printCoverage(c, out = console.log) {
  out('\nSESSION-LOG COVERAGE PROBE (TKT-222) — reports only, never blocks');
  if (!c.available) {
    out(`  ${c.reason}`);
    return;
  }
  out(
    `  population: ${c.commits} committed non-merge commits carrying a ` +
      `\`Refs: TKT-NNN\` or \`Refs: ADR-NNN\` footer, read from \`git log\` (COMMITTED history ` +
      'only — the uncommitted work of parallel lanes in this shared tree is ' +
      'out of scope by construction)',
  );
  out(
    `  corpus:     ${c.sections} session sections across ${c.sessionFiles} ` +
      `files (${c.datedSections} carry a date stamp), naming ${c.tickets} ` +
      'distinct tickets',
  );
  out(
    `  counts:     ${c.commits} committed slices · ${c.covered} with a ` +
      `section naming the ticket on/after the commit · ${c.uncovered.length} ` +
      `without`,
  );
  out(
    `  by ticket:  ${c.ticketsClean}/${c.tickets} session-named tickets have ` +
      'no uncovered commit (the same lower bound per ticket, not a claim of ' +
      'full coverage)',
  );

  // ---- the blindness, stated where the number is read ---------------------
  out('  BLINDNESS — read the numbers as a lower bound, not a proof:');
  out('    the corpus cannot show that a section DESCRIBES a given commit. It');
  out(
    '    can only show that some section mentions the same ticket on the same',
  );
  out(
    '    day or later. So a false "covered" is possible (one section naming a',
  );
  out(
    '    ticket covers every commit of it), and so is a false "uncovered" (a',
  );
  out('    section that names the work without naming the ticket id). Neither');
  out("    number is evidence about a slice's actual log; it is a pointer to");
  out(
    '    where to look. Note the asymmetry it inherits, stated so the number is',
  );
  out(
    '    not over-read in EITHER direction: commits come from COMMITTED history',
  );
  out(
    '    (a slice whose commit has not landed is outside the population), while',
  );
  out('    session sections are read from the WORKING TREE (a section not yet');
  out(
    '    committed already counts, and counts towards an earlier commit). So a',
  );
  out('    slice can read as covered before its work is committed at all.');

  if (c.uncovered.length === 0) {
    out('  uncovered commits (most recent first): none');
  } else {
    const sample = c.uncovered.slice(0, COVERAGE_COMMIT_SAMPLE);
    out(
      `  uncovered commits — most recent ${sample.length} of ${c.uncovered.length} ` +
        '(git log order, newest first):',
    );
    for (const u of sample) {
      out(`    ${u.date} ${u.sha} ${u.tickets} — ${u.reason} :: ${u.subject}`);
    }
    if (c.uncovered.length > sample.length) {
      out(`    ...${c.uncovered.length - sample.length} older, not named`);
    }
  }

  if (c.ticketsUncovered.length > 0) {
    const tsample = c.ticketsUncovered.slice(0, COVERAGE_TICKET_SAMPLE);
    out(
      `  uncovered tickets — highest count first, ${tsample.length} of ` +
        `${c.ticketsUncovered.length}:`,
    );
    for (const t of tsample) {
      out(`    ${t.tid} — ${t.commits} commit(s), latest ${t.latest}`);
    }
    if (c.ticketsUncovered.length > tsample.length) {
      out(
        `    ...${c.ticketsUncovered.length - tsample.length} more, not named`,
      );
    }
  }
  out(
    '  no write, no baseline, no classification: this probe cannot move TOTALS',
  );
  out('  or the exit code. Back-filling historical sections is out of scope.');
}

// ---------------------------------------------------------------------------
// reporting
// ---------------------------------------------------------------------------

function pad(s, n) {
  // Visible width is enough here: all our cells are ASCII except the em-dash.
  const w = [...s].reduce(
    (a, ch) => a + (ch.codePointAt(0) > 0x2e80 ? 2 : 1),
    0,
  );
  return s + ' '.repeat(Math.max(0, n - w));
}

function countFor(check, cls) {
  return findings.filter((f) => f.group === check && f.cls === cls).length;
}

function printSummary(checks, notes) {
  const rows = [
    [
      'check',
      'name',
      'scope',
      'scanned',
      'REGRESSION',
      'HIST-DISCL',
      'PLACEHLD',
      'UNDATED',
      'blocks',
    ],
  ];
  for (const c of checks) {
    rows.push([
      c.id,
      c.name,
      c.scope,
      String(c.scanned),
      String(countFor(c.id, 'REGRESSION')),
      String(countFor(c.id, 'HISTORICAL-DISCLOSED')),
      String(countFor(c.id, 'PLACEHOLDER')),
      String(countFor(c.id, 'UNDATED')),
      countFor(c.id, 'REGRESSION') > 0 ? 'YES' : 'no',
    ]);
  }
  const w = rows[0].map((_, i) =>
    Math.max(...rows.map((r) => [...r[i]].length)),
  );
  const line = (r) =>
    '  ' +
    r
      .map((cell, i) => pad(cell, w[i]))
      .join('  ')
      .trimEnd();
  console.log('Per-check summary');
  console.log(line(rows[0]));
  console.log('  ' + w.map((n) => '-'.repeat(n)).join('  '));
  for (const r of rows.slice(1)) console.log(line(r));
  for (const n of notes) console.log(`  note: ${n}`);
}

function printFindings(cls, title, cap) {
  const list = findings
    .filter((f) => f.cls === cls)
    .sort(
      (a, b) => a.check.localeCompare(b.check) || a.key.localeCompare(b.key),
    );
  const undated = findings.filter((f) => f.cls === 'UNDATED');
  const shown = cls === 'UNDATED' ? undated : list;
  console.log(`\n${title} — ${shown.length}`);
  if (shown.length === 0) {
    console.log('  (none)');
    return;
  }
  const capNote = cap ? ` (first ${cap} of ${shown.length})` : '';
  for (const f of shown.slice(0, cap ?? shown.length)) {
    console.log(`  [${f.check}] ${f.file}:${f.line} — ${f.detail}`);
  }
  if (cap && shown.length > cap) console.log(`  ...${capNote}`);
}

function printDelegated() {
  if (DELEGATED_CHECKS.length === 0) {
    console.log(
      '\nDelegated checks: NONE — L1..L8 are implemented in this file',
    );
    console.log('  (one gate command, one exit code, one baseline. The seam');
    console.log('   stays only so a genuinely out-of-scope assertion has a');
    console.log('   reported home instead of being quietly omitted.)');
    return;
  }
  console.log('\nDelegated out of this file — NAMED, not implemented here');
  for (const c of DELEGATED_CHECKS) {
    console.log(
      `  [${c.id}] ${c.name} — owner ${c.owner}, ${c.ac}, ${c.source}`,
    );
    if (c.reason) console.log(`         reason: ${c.reason}`);
  }
}

function printHealed() {
  const healed = healedBaseline();
  console.log(
    `\nHEALED — pinned baseline entries no longer observed — ${healed.length}`,
  );
  if (healed.length === 0) {
    console.log('  (none)');
    return;
  }
  for (const k of healed) {
    console.log(`  ${k} — the defect this pin covered is no longer present`);
  }
}

// Resolved-rule notice (TKT-221). This printed an unresolved contradiction
// on every run: two canonical docs, opposite instructions, no ruling. The
// user ruled on 2026-10-05 and the split is now law — FORMAT defects go to
// house-rules.md:36, CONTENT corrections stay with AGENTS.md:136 — so the
// gate states the rule it walks instead of reporting a conflict it no
// longer has. Classification, baselines and exit codes are untouched.
function printRuling() {
  console.log(
    '\nRESOLVED BY USER RULING 2026-10-05 (TKT-221) — no conflict remains',
  );
  console.log(
    '  FORMAT defects (wrong or out-of-order stamp, duplicate stamp,',
  );
  console.log(
    '    malformed section) -> docs/house-rules.md:36 wins: append-only',
  );
  console.log(
    '    does not bind — correct in place, content preserved byte-for-byte,',
  );
  console.log('    and append the action line.');
  console.log('  CONTENT corrections -> AGENTS.md:136 governs: a NEW appended');
  console.log('    section, never a rewrite.');
  console.log('  This gate classifies and reports; it never edits docs/.');
}

// ---------------------------------------------------------------------------
// main
// ---------------------------------------------------------------------------

function parseArgs(argv) {
  const opts = { report: null, quiet: false, root: null };
  for (let i = 0; i < argv.length; i += 1) {
    const a = argv[i];
    if (a === '--help' || a === '-h') {
      console.log(
        [
          'gate-doc-integrity.mjs — READ-ONLY documentation-integrity gate.',
          '',
          'USAGE:',
          '  node scripts/gate-doc-integrity.mjs [options]',
          '',
          'OPTIONS:',
          '  --root <dir>    Scan <dir>/docs/{sessions,tickets} instead of the',
          '                  repository. Hermetic: used to exercise the gate',
          '                  against a throwaway fixture without touching the',
          '                  repo, so a fire-proof cannot be polluted by a',
          '                  parallel lane writing docs/ at the same time.',
          '  --report <path> Also write the report to <path>. REFUSED if the',
          '                  path resolves under <root>/docs/.',
          '  --quiet         Suppress the per-finding listing; keep the',
          '                  summary table and the verdict.',
          '',
          'CHECKS:',
          '  S1 session-heading-conformance      D1 decision-log-table-continuity',
          '  S2 session-stamp-ordering           D2 decision-log-row-cell-count',
          '  S3 session-stamp-vs-file-date       D3 decision-log-row-order',
          '  L1 ticket-status-present-and-in-vocabulary   (C2 C3)',
          '  L2 index-row-resolves-and-no-orphan-ticket   (C4 C5 C6 C15 C16)',
          '  L3 agents-in-lifecycle-field-present         (C7 C8)',
          '  L4 acceptance-criteria-section-present       (C9)',
          '  L5 decision-log-section-present              (C10)',
          '  L6 priority-present-or-grandfathered         (C11 C14)',
          '  L7 audit-section-present                     (C12)',
          '  L8 done-ticket-code-review-record-present    (C13)',
          '',
          'REPORT-ONLY (cannot block, not a finding class):',
          '  session-log coverage probe (TKT-222) — enumerates committed',
          '  `Refs: TKT-NNN`/`Refs: ADR-NNN` commits from `git log` and reports how many have',
          '  a session section naming the ticket on/after the commit date. It',
          '  states its own blindness in the output: the corpus cannot prove a',
          '  section describes a commit, only that both name the same ticket.',
          '  It is skipped under --root fixture mode and never moves TOTALS.',
          '',
          '  Nothing is delegated: one script, one command, one exit code.',
          '',
          'EXIT:',
          '  0  no REGRESSION-class finding',
          '  1  at least one REGRESSION-class finding',
          '  2  usage error / unreadable corpus',
          '',
          'The gate never writes under docs/. --report is its only write path.',
        ].join('\n'),
      );
      process.exit(0);
    } else if (a === '--report') {
      opts.report = argv[i + 1] ?? null;
      i += 1;
    } else if (a === '--root') {
      opts.root = argv[i + 1] ?? null;
      i += 1;
    } else if (a === '--quiet') {
      opts.quiet = true;
    } else {
      console.error(`error: unknown argument: ${a}`);
      process.exit(2);
    }
  }
  return opts;
}

function main() {
  const opts = parseArgs(process.argv.slice(2));

  if (opts.root) {
    ROOT = resolve(opts.root);
    if (!existsSync(join(ROOT, SESSIONS_DIR_REL))) {
      console.error(
        `error: --root ${ROOT} has no ${SESSIONS_DIR_REL}/ directory`,
      );
      process.exit(2);
    }
  }

  const docsRoot = resolve(ROOT, 'docs');
  if (opts.report) {
    const target = resolve(opts.report);
    if (target === docsRoot || target.startsWith(docsRoot + sep)) {
      console.error(
        'error: refusing to write inside docs/ — this gate is read-only ' +
          'and its report is the only thing it may ever produce',
      );
      process.exit(2);
    }
  }

  // Resolved against the ACTIVE root so --root genuinely retargets the scan.
  const sessionFiles = listFiles(join(ROOT, SESSIONS_DIR_REL), (f) =>
    f.endsWith('.md'),
  );
  const ticketFiles = listFiles(join(ROOT, TICKETS_DIR_REL), (f) =>
    /^TKT-.*\.md$/.test(f),
  );

  checkSessionHeadings(sessionFiles);
  checkSessionOrdering(sessionFiles);
  checkDecisionLogs(ticketFiles);
  checkTicketLifecycle(ticketFiles);
  // Report-only. It calls no finding machinery, so running it here — before
  // any summary is rendered — is what keeps it out of TOTALS.
  const coverage = probeSessionCoverage(sessionFiles);

  const checks = [
    {
      id: 'S1',
      name: 'session-heading-conformance',
      scope: `${sessionFiles.length} files`,
      scanned: s1.examined,
    },
    {
      id: 'S2',
      name: 'session-stamp-ordering',
      scope: `${s2.pairs} ordered pairs`,
      scanned: s2.stamps,
    },
    {
      id: 'S3',
      name: 'session-stamp-vs-file-date',
      scope: `files: ${sessionFiles.length - 1} dated`,
      scanned: s3.examined,
    },
    {
      id: 'D1',
      name: 'decision-log-table-continuity',
      scope: `${ticketFiles.length} tickets`,
      scanned: d1.examined,
    },
    {
      id: 'D2',
      name: 'decision-log-row-cell-count',
      scope: 'escape-aware `\\|`',
      scanned: d2.rows,
    },
    {
      id: 'D3',
      name: 'decision-log-row-order',
      scope: `${ticketFiles.length} tickets`,
      scanned: d3.examined,
    },
    {
      id: 'L1',
      name: 'ticket-status-present-and-in-vocabulary (C2 C3)',
      scope: `${l.tickets} ticket headers`,
      scanned: l.tickets,
    },
    {
      id: 'L2',
      name: 'index-row-resolves-and-no-orphan-ticket (C4 C5 C6 C13 C15 C16)',
      scope: `${l.indexRows} index rows`,
      scanned: l.indexRows + l.tickets,
    },
    {
      id: 'L3',
      name: 'agents-in-lifecycle-field-present (C7 C8)',
      scope: `${l.tickets} ticket headers`,
      scanned: l.tickets,
    },
    {
      id: 'L4',
      name: 'acceptance-criteria-section-present (C9a C9b C9c)',
      scope: `${l.tickets} tickets, tolerant`,
      scanned: l.tickets,
    },
    {
      id: 'L5',
      name: 'decision-log-section-present (C10)',
      scope: `${l.tickets} tickets`,
      scanned: l.tickets,
    },
    {
      id: 'L6',
      name: 'priority-present-or-grandfathered (C11a C11b C11c C14)',
      scope: `${l.post200} post-${GRANDFATHER_BELOW} / ${l.pre200} pre-`,
      scanned: l.tickets,
    },
    {
      id: 'L7',
      name: 'audit-section-present (C12)',
      scope: `${l.tickets} tickets`,
      scanned: l.tickets,
    },
  ];

  const healed = healedBaseline();
  const notes = [
    `S1: ${s1.conforming} of ${s1.examined} session headings are canonical ` +
      '`## YYYY-MM-DDTHH:MM:SS±HH:MM — topic`; the rest are classified below.',
    `D1: ${d1.noSection} ticket file(s) carry no \`## Decision log\` section — ` +
      'each one is now reported by L5/C10 below rather than noted here.',
    `D1: ${d1.tables} decision-log tables parsed across ${d1.examined} tickets.`,
    'D2 counts UNESCAPED pipes only: a correctly escaped `\\|` is one cell, ' +
      'so a naive character count would raise ' +
      `${d2.naiveWouldBeWrong} false violation(s) on this corpus (measured ` +
      'this run, not hardcoded).',
    `L1: ${l.statusPresent}/${l.tickets} carry \`**Status:**\`; ` +
      `${l.statusVocab}/${l.tickets} values are inside the TEMPLATE.md:6 ` +
      'vocabulary. An out-of-vocabulary value is REPORTED, NEVER NORMALISED.',
    `L2 GREEN BASELINES (must not regress): broken index links ` +
      `${l.brokenLinks} · orphaned ticket files ${l.orphan} · duplicate ` +
      `ticket numbers ${l.duplicateNums} · index rows with ${l.uniformRows}/` +
      `${l.indexRows} at exactly 6 escape-aware cells.`,
    `L2 coverage: ${l.indexPresent}/${l.tickets} ticket files have an index ` +
      `row, and the index status column mirrors the ticket header on ` +
      `${l.mirroredStatus} of the ${l.mirroredStatus} rows comparable (a ` +
      'duplicated ticket number is skipped rather than compared twice).',
    `L2: ${l.rawCellRows} index row(s) where an escape-aware cell count ` +
      'differs from a naive one — reported so the tolerance stays visible, ' +
      'per the same reasoning as the D2 note.',
    `L3: the agents-in-lifecycle list is present on ${l.lifecycle}/${l.tickets} ` +
      `and the retained dispatch-pointer field on ${l.responsible}/${l.tickets}. ` +
      'Both are FORWARD-ONLY: absent on a pre-gate ticket is baseline, absent ' +
      `on a post-gate ticket (${l.postGate} today) is a REGRESSION.`,
    `L4 RAW-VS-TOLERANT ladder: tier-1 exact ${l.acTier1}/${l.tickets}, ` +
      `tier-2 prefix ${l.acTier2}/${l.tickets}, tier-3 tolerant ` +
      `${l.acTier3}/${l.tickets} (AUTHORITATIVE). The ladder exists because ` +
      'an exact matcher miscounts real headings such as ' +
      '`## Acceptance Criteria` and `## Acceptance criteria (per phase):`.',
    `L6: ${l.post200WithPriority}/${l.post200} post-${GRANDFATHER_BELOW} ` +
      `tickets carry a level; ${l.pre200 - l.pre200WithPriority}/${l.pre200} ` +
      `pre-${GRANDFATHER_BELOW} tickets are grandfathered with no level and ` +
      'are NEVER modified by this gate; index Priority mirrors the header ' +
      `line on ${l.mirroredPriority}/${l.priorityMirrorsChecked} carriers.`,
    `L7: \`## Audit\` present on ${l.audit}/${l.tickets} — new as of ` +
      '2026-10-04, forward-only, never backfilled into historical tickets.',
    `L8: ${l.preAnchorDone} pre-anchor done tickets grandfathered ` +
      '(no code-review row required) — a `done` ticket created on or after ' +
      `${CODE_REVIEW_RULE_ADOPTED_FROM} without a \`## Audit\` code-review row ` +
      `is a REGRESSION; ${l.codeReviewRecord} done ticket(s) carry the row.`,
    `L1-L7 baseline: ${LIFECYCLE_BASELINE.size} lifecycle findings are pinned ` +
      `in LIFECYCLE_BASELINE and classify HISTORICAL-DISCLOSED, so ${healed.length} ` +
      'pin entries are unobserved (HEALED). Only an UNPINNED finding blocks.',
    'L1-L7 ARE GREEN BY CONSTRUCTION TODAY: every lifecycle defect present ' +
      'at adoption is pinned. That is what makes adoption possible on a dirty ' +
      'corpus, and it means the value of L1-L7 from here is catching NEW ' +
      'drift — not re-reporting what is already disclosed.',
  ];

  const regressions = findings.filter((f) => f.cls === 'REGRESSION');
  const historical = findings.filter((f) => f.cls === 'HISTORICAL-DISCLOSED');
  const placeholders = findings.filter((f) => f.cls === 'PLACEHOLDER');

  // Everything printed is also captured into the report buffer, so --report
  // always yields the same text the console showed.
  const report = [];
  const emit = (s) => {
    report.push(s);
    console.log(s);
  };

  emit('Documentation-integrity gate — READ-ONLY (never writes docs/)');
  emit(
    `corpus root: ${ROOT}${ROOT === REPO_ROOT ? '' : '  (--root fixture mode)'}  |  ` +
      `gate in force from: ${GATE_ADOPTED_FROM}  |  ` +
      `sessions: ${sessionFiles.length} files  |  tickets: ${ticketFiles.length} files`,
  );
  emit('');

  // Capture printSummary's own console output into the report buffer.
  const buf = [];
  const realLog = console.log;
  console.log = (...a) => buf.push(a.join(' '));
  printSummary(checks, notes);
  console.log = realLog;
  emit(buf.join('\n'));

  if (!opts.quiet) {
    printFindings('REGRESSION', 'REGRESSION findings — BLOCK (exit 1)');
    printFindings(
      'HISTORICAL-DISCLOSED',
      'HISTORICAL-DISCLOSED findings — reported, never rewritten',
    );
    printFindings('PLACEHOLDER', 'PLACEHOLDER — not a violation');
    printFindings(
      'UNDATED',
      'UNDATED findings — could not be date-anchored, review by hand',
    );
    printHealed();
    printDelegated();
    printRuling();
  }

  // The coverage probe prints under --quiet too. --quiet suppresses the
  // PER-FINDING LISTING; a measure is not a finding, and a number a reviewer
  // can switch off is a number nobody reads. It is emitted outside the
  // per-check table and outside every finding class, so it cannot be counted
  // in TOTALS.
  emit('');
  printCoverage(coverage, emit);

  emit('');
  emit(
    `TOTALS  REGRESSION=${regressions.length}  ` +
      `HISTORICAL-DISCLOSED=${historical.length}  ` +
      `PLACEHOLDER=${placeholders.length}  ` +
      `UNDATED=${findings.length - regressions.length - historical.length - placeholders.length}`,
  );
  emit(
    regressions.length === 0
      ? 'VERDICT: PASS — no REGRESSION-class finding. Historical findings ' +
          'are reported only; nothing under docs/ was modified.'
      : `VERDICT: FAIL — ${regressions.length} REGRESSION-class finding(s).`,
  );

  if (opts.report) {
    const target = resolve(opts.report);
    mkdirSync(dirname(target), { recursive: true });
    writeFileSync(target, report.join('\n') + '\n', 'utf8');
    const shown = target.startsWith(REPO_ROOT + sep) ? rel(target) : target;
    console.log(`\nreport written: ${shown}`);
  }

  process.exit(regressions.length === 0 ? 0 : 1);
}

try {
  statSync(ROOT);
  main();
} catch (err) {
  console.error(`error: ${err.message}`);
  process.exit(2);
}
