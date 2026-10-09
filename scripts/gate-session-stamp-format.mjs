#!/usr/bin/env node
// gate-session-stamp-format.mjs — asserts session-log stamp headings match the
// canonical format exactly.
//
// CANONICAL FORMAT (house-rules.md:36; the AGENTS.md session-log rule; the
// shape `docs/sessions/TEMPLATE.md:5` declares):
//
//     ## YYYY-MM-DDTHH:MM:SS±HH:MM — <topic>
//
// A stamp heading is any H2 whose first character after `## ` is a digit. It
// must carry, in this order: a four-digit date, `T`, `HH:MM:SS`, a UTC offset
// `±HH:MM` WITH the colon, the separator ` — ` (space, em-dash U+2014, space),
// and a non-empty topic. Everything else is a violation.
//
// WHAT THIS GATE ASSERTS (one rule, one script — the sibling gates own their
// own rules and none of them is duplicated here):
//   F1 NO-SEPARATOR    a canonical timestamp with nothing after it
//   F2 BAD-SEPARATOR   something follows the timestamp, but not ` — `
//                      (hyphen, en-dash, double space, no leading space, …)
//   F3 EMPTY-TOPIC     ` — ` present but the topic is blank
//   F4 BAD-OFFSET      date+time present, offset missing, or `+0800` without
//                      the colon
//   F5 DATE-ONLY       a `YYYY-MM-DD` stamp with no `THH:MM:SS±HH:MM` part
//                      (e.g. `## 2026-10-09 — topic`, `## 2026-09-14 (cont.)`)
//   F6 INVALID-DATE    structurally canonical but calendar-invalid
//                      (month 13, Feb 30, hour 25, offset hour 99, …)
//   F7 MALFORMED       starts with a digit but is not a recognisable stamp
//   NOT asserted here (owned elsewhere):
//     ordering        → gate-session-stamp-order.mjs
//     future-ness     → gate-session-stamp-future.mjs
//     same-date       → gate-session-stamp-same-date.mjs
//     date vs file    → gate-doc-integrity.mjs (S3)
//
// THE `(est.)` EXEMPTION. A heading carrying the disclosed `(est.)` marker is
// EXEMPT, exactly as in gate-session-stamp-future.mjs. The corpus's own
// template (`docs/sessions/TEMPLATE.md:3`) declares pre-rule stamps as
// Supervisor ESTIMATES in true occurrence order, not clock readings; both
// AGENTS.md and house-rules.md:36 bar touching a disclosed `(est.)` stamp.
// The exemption is PRINTED in the totals, never silent.
//
// READ-ONLY BY CONSTRUCTION. On the real corpus the only filesystem calls are
// readdirSync + readFileSync. It has no --fix flag, no in-place repair path,
// and no write call anywhere — a gate that edits the record it audits is worse
// than no gate.
//
// EXIT-CODE CONTRACT
//   0  no REGRESSION-class finding (HISTORICAL-DISCLOSED may exist and are
//      listed)
//   1  at least one REGRESSION-class finding
//   2  usage error or unreadable corpus
//
// USAGE
//   node scripts/gate-session-stamp-format.mjs              # scan all session files
//   node scripts/gate-session-stamp-format.mjs --staged     # only staged session files (pre-commit)
//   node scripts/gate-session-stamp-format.mjs --quiet      # summary only
//   node scripts/gate-session-stamp-format.mjs --self-test  # run the classifier fixtures
//   node scripts/gate-session-stamp-format.mjs <file.md>    # specific file(s)
//
// THE HISTORICAL-DISCLOSED BASELINE. The corpus is NOT clean at adoption:
// measured 2026-10-09, 107 stamp-like headings in 7 files were already
// non-canonical — the `+0800` offset form (2026-09-29 through 2026-10-03), a
// hyphen separator (2026-09-21), and date-only stamps (2026-09-14).
// `gate-doc-integrity.mjs` already classifies those same heading
// forms as HISTORICAL-DISCLOSED, and both AGENTS.md and house-rules.md:36 bar
// rewriting history to satisfy a new gate. So the adoption-day snapshot is
// pinned per file (FORMAT_BASELINE below): the first N violations of a pinned
// file, by line order, are HISTORICAL-DISCLOSED; any EXCESS is REGRESSION.
// This mirrors `gate-done-ac-ticked.mjs`'s AC baseline exactly, including its
// accepted trade-off: repairing a pinned defect shifts the window, so the
// next historical violation inherits the exemption. Silently retuning the pin
// would hide a regression (or leave a fixed defect pinned forever), so the
// counts are the adoption measurement and stay frozen unless the gate itself
// is amended.
//
// CURRENT-DATE STRICTNESS (user directive 2026-10-09). A session file is only
// ever written while its date is current, so every heading in TODAY's file
// was written under the canonical rule — there is no adoption-era excuse for
// it, and the pin must never cover it. The current date's file therefore gets
// ZERO exemptions: every violation in it is REGRESSION. This also retires the
// one case the baseline could never handle honestly: the 2026-10-09.md pin
// covered three date-only headings written 2026-10-09 02:56 (commit
// aa8aad40), three days AFTER house-rules.md:36 fixed the canonical shape
// (commit 30454711, 2026-10-06) — post-rule violations laundered into
// "historical" by a pin measured at GATE adoption rather than RULE adoption.
// That file's pin is removed outright: the current-date rule governs it
// today, and from tomorrow its three unfixed violations are REGRESSION in
// their own right — the pressure house-rules.md:36 / TKT-221 (in-place
// correction, content byte-preserved) intends.
//
// WHY `--staged` MATTERS. `.husky/pre-commit` runs this gate with `--staged`,
// so a commit that touches no session file is never blocked by a historical
// violation in a file it does not stage. Run the full scan manually to see
// every finding.

import { readFileSync, readdirSync, statSync } from 'node:fs';
import { basename, extname, join, resolve } from 'node:path';
import { execFileSync } from 'node:child_process';

const SESSIONS_DIR = resolve('docs/sessions');
const TEMPLATE_FILE = 'TEMPLATE.md';

// The adoption snapshot: every session file that already carried
// non-canonical stamp headings on 2026-10-09, with the count measured that
// day. FROZEN — see the header. Totals: 7 files, 107 headings. There is
// deliberately no date guard on these pins: the historical files carry
// violations that predate this gate, and a file-date guard would un-pin
// exactly the defects the snapshot exists to disclose. The current date's
// file is handled by a stricter rule instead — see CURRENT-DATE STRICTNESS in
// the header — so the adoption-day file (2026-10-09.md) carries no pin at
// all.
const FORMAT_BASELINE = new Map([
  ['2026-09-14.md', 3],
  ['2026-09-21.md', 1],
  ['2026-09-29.md', 9],
  ['2026-09-30.md', 36],
  ['2026-10-01.md', 11],
  ['2026-10-02.md', 28],
  ['2026-10-03.md', 19],
]);

// A stamp-like heading: an H2 whose first character after '## ' is a digit.
const RE_STAMP_LIKE = /^## \d/;

// The disclosed pre-rule estimate marker. Exempt — see THE `(est.)` EXEMPTION.
const RE_EST = /\(est\.\)/;

// The current local date, `YYYY-MM-DD`. Session logs are append-only and a
// day's file is only ever written while that day is current, so strictness
// on the current date costs nothing historically: every heading in today's
// file was written under the canonical rule.
const TODAY = (() => {
  const d = new Date();
  const p = (n) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
})();

// ---------------------------------------------------------------------------
// classifier
// ---------------------------------------------------------------------------

/**
 * Classify one heading line. Returns null when the line is canonical, or
 * { check, detail } naming the violation. The cascade is ordered so the
 * most specific diagnosis wins: a date-only stamp never reaches the
 * separator checks, and a missing-colon offset never reaches the calendar
 * check.
 */
function classifyHeading(line) {
  const body = line.replace(/^##\s+/, '');

  // 1. The date part — mandatory for anything stamp-like.
  const dateM = body.match(/^(\d{4})-(\d{2})-(\d{2})/);
  if (!dateM) {
    return {
      check: 'F7',
      detail: 'stamp-like heading does not begin with a YYYY-MM-DD date',
    };
  }
  const [, y, mo, d] = dateM;
  let rest = body.slice(dateM[0].length);

  // 2. The time part.
  const timeM = rest.match(/^T(\d{2}):(\d{2}):(\d{2})/);
  if (!timeM) {
    return {
      check: 'F5',
      detail: `date-only stamp \`${y}-${mo}-${d}\` — missing \`THH:MM:SS±HH:MM\``,
    };
  }
  const [, hh, mi, ss] = timeM;
  rest = rest.slice(timeM[0].length);

  // 3. The UTC offset, colon required.
  const offM = rest.match(/^([+-]\d{2}):?(\d{2})/);
  if (!offM) {
    return {
      check: 'F4',
      detail: `timestamp \`${y}-${mo}-${d}T${hh}:${mi}:${ss}\` carries no UTC offset (±HH:MM)`,
    };
  }
  const offsetRaw = offM[0];
  rest = rest.slice(offsetRaw.length);
  if (!offsetRaw.includes(':')) {
    return {
      check: 'F4',
      detail: `offset \`${offsetRaw}\` is not \`±HH:MM\` — missing colon (\`${offM[1]}:${offM[2]}\` expected)`,
    };
  }
  const sign = offsetRaw[0];
  const oh = offsetRaw.slice(1, 3);
  const om = offsetRaw.slice(4, 6);

  // 4. The separator and the topic.
  if (rest.length === 0 || /^\s*$/.test(rest)) {
    return {
      check: 'F1',
      detail: 'no ` — ` separator and no topic after the timestamp',
    };
  }
  if (!rest.startsWith(' — ')) {
    return {
      check: 'F2',
      detail: `separator after the timestamp is not \` — \` (em-dash with single spaces); found ${JSON.stringify(rest.slice(0, 16))}`,
    };
  }
  const topic = rest.slice(3);
  if (topic.trim().length === 0) {
    return { check: 'F3', detail: 'empty topic after the ` — ` separator' };
  }

  // 5. Calendar validity of the now-canonical stamp.
  const why = calendarWhy(y, mo, d, hh, mi, ss, sign, oh, om);
  if (why) {
    return {
      check: 'F6',
      detail: `invalid calendar timestamp \`${y}-${mo}-${d}T${hh}:${mi}:${ss}${sign}${oh}:${om}\` — ${why}`,
    };
  }

  return null;
}

/**
 * Why a structurally canonical timestamp is calendar-invalid, or null. The
 * `\d{2}` regexes above accept 99 in every slot, so the ranges are checked
 * explicitly rather than trusted to Date.parse.
 */
function calendarWhy(y, mo, d, hh, mi, ss, sign, oh, om) {
  const month = Number(mo);
  const day = Number(d);
  const hour = Number(hh);
  const min = Number(mi);
  const sec = Number(ss);
  const offHour = Number(oh);
  const offMin = Number(om);
  if (month < 1 || month > 12) return `month \`${mo}\` out of range 01-12`;
  if (hour > 23) return `hour \`${hh}\` out of range 00-23`;
  if (min > 59) return `minute \`${mi}\` out of range 00-59`;
  if (sec > 59) return `second \`${ss}\` out of range 00-59`;
  if (offHour > 23) return `offset hours \`${oh}\` out of range 00-23`;
  if (offMin > 59) return `offset minutes \`${om}\` out of range 00-59`;
  const dim = new Date(Date.UTC(Number(y), month, 0)).getUTCDate();
  if (day < 1 || day > dim) {
    return `day \`${d}\` out of range for ${y}-${mo} (01-${String(dim).padStart(2, '0')})`;
  }
  return null;
}

// ---------------------------------------------------------------------------
// scan
// ---------------------------------------------------------------------------

function scanText(text, fileName) {
  const findings = [];
  const lines = text.split('\n');
  let stampLike = 0;
  let exempt = 0;
  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i];
    if (!RE_STAMP_LIKE.test(line)) continue;
    stampLike += 1;
    if (RE_EST.test(line)) {
      exempt += 1;
      continue;
    }
    const verdict = classifyHeading(line);
    if (verdict) {
      findings.push({
        file: fileName,
        line: i + 1,
        check: verdict.check,
        detail: verdict.detail,
        cls: 'REGRESSION', // provisional; the baseline may demote it
      });
    }
  }
  return { findings, stampLike, exempt };
}

function checkFile(filePath) {
  const text = readFileSync(filePath, 'utf8');
  return scanText(text, filePath);
}

function listSessionFiles(dir) {
  return readdirSync(dir)
    .filter((f) => f !== TEMPLATE_FILE && extname(f) === '.md')
    .sort()
    .map((f) => join(dir, f));
}

// ---------------------------------------------------------------------------
// baseline classification
// ---------------------------------------------------------------------------

/**
 * Demote the first N findings of a pinned file, by line order, to
 * HISTORICAL-DISCLOSED; any excess stays REGRESSION. Files absent from the
 * baseline are never pinned — a NEW non-canonical heading in a clean file is
 * a real regression, which is the whole point of the gate. The CURRENT
 * date's file is never pinned either: today's headings were all written
 * under the canonical rule, so every violation in them is REGRESSION.
 */
function applyBaseline(findings) {
  const byFile = new Map();
  for (const f of findings) {
    if (!byFile.has(f.file)) byFile.set(f.file, []);
    byFile.get(f.file).push(f);
  }
  const observed = new Map();
  for (const [file, list] of byFile) {
    list.sort((a, b) => a.line - b.line);
    const name = basename(file);
    if (name === `${TODAY}.md`) continue;
    const pin = FORMAT_BASELINE.get(name);
    if (pin === undefined) continue;
    const suppressed = Math.min(pin, list.length);
    for (let i = 0; i < suppressed; i += 1) {
      list[i].cls = 'HISTORICAL-DISCLOSED';
    }
    observed.set(name, { pinned: pin, suppressed });
  }
  return observed;
}

// ---------------------------------------------------------------------------
// reporting
// ---------------------------------------------------------------------------

function rel(file) {
  return file.replace(resolve('.') + '/', '');
}

function printReport(findings, observed, counters, quiet) {
  const regressions = findings.filter((f) => f.cls === 'REGRESSION');
  const historical = findings.filter((f) => f.cls === 'HISTORICAL-DISCLOSED');

  console.log(
    `session-stamp format gate — ${counters.files} file(s), ` +
      `${counters.stampLike} stamp-like heading(s), ` +
      `${findings.length} violation(s), ` +
      `${counters.exempt} (est.) exempt`,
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
          `  [${f.check}] ${rel(f.file)}:${f.line} — stamp pinned at adoption`,
        );
      }
    }
    if (observed.size > 0) {
      console.log(
        `\nPinned baseline — ${observed.size} file(s), ${historical.length} heading(s) HISTORICAL-DISCLOSED (pre-adoption defects, never rewritten):`,
      );
      for (const [name, { pinned, suppressed }] of [...observed].sort()) {
        console.log(`  ${name} — ${suppressed}/${pinned} pinned heading(s)`);
      }
    }
  }

  console.log(
    `\nTOTALS REGRESSION=${regressions.length} ` +
      `HISTORICAL-DISCLOSED=${historical.length} ` +
      `EXEMPT_EST=${counters.exempt}`,
  );
  console.log(
    regressions.length === 0
      ? 'VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.'
      : 'VERDICT: FAIL — new non-canonical stamp heading(s) must be fixed or waived before commit.',
  );
}

// ---------------------------------------------------------------------------
// self-test
// ---------------------------------------------------------------------------

/**
 * Classifier fixtures. Every case names its expected check (or null for
 * canonical). Run with --self-test; no filesystem involvement.
 */
const SELF_TEST_CASES = [
  // canonical
  ['## 2026-10-09T04:38:19+08:00 — TKT-251 cut (supervisor)', null],
  ['## 2026-10-09T04:38:19+08:00 — topic with — em-dashes inside', null],
  ['## 2026-09-05T17:30:00+08:00 (est.) — disclosed pre-rule estimate', null],
  ['## 2026-10-09T00:00:00-08:00 — negative offset is canonical', null],
  // F1 no separator
  ['## 2026-10-09T04:38:19+08:00', 'F1'],
  ['## 2026-10-09T04:38:19+08:00   ', 'F1'],
  // F2 bad separator
  ['## 2026-09-21T18:46:00+08:00 - hyphen instead of em-dash', 'F2'],
  ['## 2026-10-09T04:38:19+08:00 – en-dash U+2013', 'F2'],
  ['## 2026-10-09T04:38:19+08:00  — double space before em-dash', 'F2'],
  ['## 2026-10-09T04:38:19+08:00 (append) — paren marker', 'F2'],
  // F3 empty topic
  ['## 2026-10-09T04:38:19+08:00 — ', 'F3'],
  ['## 2026-10-09T04:38:19+08:00 —    ', 'F3'],
  // F4 bad offset
  ['## 2026-09-29T18:33:33+0800 — offset without colon', 'F4'],
  ['## 2026-10-09T04:38:19 — no offset at all', 'F4'],
  ['## 2026-10-09T04:38:19+08 — short offset', 'F4'],
  // F5 date only
  ['## 2026-10-09 — date only', 'F5'],
  ['## 2026-09-14 (cont.) — date-only with marker', 'F5'],
  ['## 2026-10-09', 'F5'],
  // F6 invalid calendar
  ['## 2026-13-01T00:00:00+08:00 — month 13', 'F6'],
  ['## 2026-02-30T00:00:00+08:00 — Feb 30', 'F6'],
  ['## 2026-10-09T25:00:00+08:00 — hour 25', 'F6'],
  ['## 2026-10-09T04:60:00+08:00 — minute 60', 'F6'],
  ['## 2026-10-09T04:38:19+99:00 — offset hour 99', 'F6'],
  ['## 2024-02-29T00:00:00+08:00 — leap day is VALID', null],
  ['## 2026-02-29T00:00:00+08:00 — non-leap Feb 29', 'F6'],
  // F7 malformed
  ['## 123 not a date at all', 'F7'],
  ['## 2026-1-9T04:38:19+08:00 — unpadded components', 'F7'],
  // non-stamp headings are not examined at all
  ['## Open items', null],
  ['## Notes', null],
];

function selfTest() {
  let pass = 0;
  let fail = 0;
  for (const [line, expected] of SELF_TEST_CASES) {
    const stampLike = RE_STAMP_LIKE.test(line);
    if (!stampLike) {
      if (expected === null) {
        pass += 1;
      } else {
        fail += 1;
        console.log(`FAIL (not stamp-like): ${line}`);
      }
      continue;
    }
    if (RE_EST.test(line)) {
      // (est.) headings are exempt from classification entirely.
      if (expected === null) pass += 1;
      else {
        fail += 1;
        console.log(`FAIL (est should be exempt): ${line}`);
      }
      continue;
    }
    const verdict = classifyHeading(line);
    const got = verdict ? verdict.check : null;
    if (got === expected) {
      pass += 1;
    } else {
      fail += 1;
      console.log(
        `FAIL: ${line}\n  expected ${expected ?? 'null'}, got ${got ?? 'null'}` +
          (verdict ? ` (${verdict.detail})` : ''),
      );
    }
  }
  console.log(
    `self-test: ${pass} pass, ${fail} fail, ${SELF_TEST_CASES.length} cases`,
  );
  process.exit(fail === 0 ? 0 : 1);
}

// ---------------------------------------------------------------------------
// main
// ---------------------------------------------------------------------------

function main() {
  const args = process.argv.slice(2);

  if (args.includes('--help') || args.includes('-h')) {
    console.log(
      'Usage:\n' +
        '  node scripts/gate-session-stamp-format.mjs            # scan all session files\n' +
        '  node scripts/gate-session-stamp-format.mjs --staged   # only staged session files (pre-commit)\n' +
        '  node scripts/gate-session-stamp-format.mjs --quiet    # summary only\n' +
        '  node scripts/gate-session-stamp-format.mjs --self-test\n' +
        '  node scripts/gate-session-stamp-format.mjs <file.md>  # specific file(s)\n' +
        '\nExit: 0 pass · 1 REGRESSION finding · 2 usage/unreadable',
    );
    process.exit(0);
  }

  if (args.includes('--self-test')) {
    selfTest();
    return;
  }

  const quiet = args.includes('--quiet');
  const positional = args.filter((a) => !a.startsWith('--'));
  let filesToCheck = [];

  if (args.includes('--staged')) {
    try {
      const output = execFileSync(
        'git',
        ['diff', '--cached', '--name-only', '--diff-filter=ACM'],
        { encoding: 'utf8' },
      );
      filesToCheck = output
        .trim()
        .split('\n')
        .filter(Boolean)
        .filter((f) => f.startsWith('docs/sessions/') && f.endsWith('.md'))
        .filter((f) => basename(f) !== TEMPLATE_FILE)
        .map((f) => resolve(f));
    } catch (err) {
      console.error(`ERROR: cannot get staged files: ${err.message}`);
      process.exit(2);
    }
  } else if (positional.length > 0) {
    for (const arg of positional) {
      const p = resolve(arg);
      try {
        if (!statSync(p).isFile()) {
          console.error(`ERROR: not a file: ${p}`);
          process.exit(2);
        }
        filesToCheck.push(p);
      } catch (err) {
        console.error(`ERROR: cannot read ${p}: ${err.message}`);
        process.exit(2);
      }
    }
  } else {
    try {
      filesToCheck = listSessionFiles(SESSIONS_DIR);
    } catch (err) {
      console.error(`ERROR: cannot read ${SESSIONS_DIR}: ${err.message}`);
      process.exit(2);
    }
  }

  if (filesToCheck.length === 0) {
    console.log('No session files found.');
    process.exit(0);
  }

  const counters = { files: 0, stampLike: 0, exempt: 0 };
  const findings = [];
  for (const file of filesToCheck) {
    let result;
    try {
      result = checkFile(file);
    } catch (err) {
      console.error(`ERROR: cannot read ${file}: ${err.message}`);
      process.exit(2);
    }
    counters.files += 1;
    counters.stampLike += result.stampLike;
    counters.exempt += result.exempt;
    findings.push(...result.findings);
  }

  const observed = applyBaseline(findings);
  printReport(findings, observed, counters, quiet);
  process.exit(findings.some((f) => f.cls === 'REGRESSION') ? 1 : 0);
}

main();
