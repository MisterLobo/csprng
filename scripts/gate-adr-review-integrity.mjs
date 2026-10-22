#!/usr/bin/env node
// gate-adr-review-integrity.mjs — ADR review-integrity gate.
//
// Owner: supervisor. Runs from `.husky/pre-commit` (fail-closed) as the
// commit-time assertion behind the ADR review rubric.
//
// THE RULE AND ITS HOMES (cited, not restated)
//   - `docs/adr/README.md` → "The review rubric and the round cap (binding,
//     user directive 2026-10-22)": the six criteria, the `A+ … F` scale with
//     a `B−` floor, the HARD 10-round cap, and the per-round CLASS LEDGER
//     (`DESIGN` / `REACH` / `EXPRESS` / `PROPAGATE` / `MECHANIC` / `STALE`).
//   - `AGENTS.md` → the ADR bullet carries the same rule, so an agent that
//     only reads the auto-loaded house rules sees it.
//
// WHAT THIS GATE IS — the MECHANICAL HALF OF THE RUBRIC
//   The rubric's graded criteria (is the decision right? is the context
//   grounded? are the alternatives well judged?) are REVIEW verdicts and are
//   never gate findings: a regex cannot judge sufficiency, and a gate that
//   guesses teaches lanes to reach for `--no-verify`. What a regex CAN judge
//   is the rubric's own reach-and-mechanics classes — the ones the class
//   ledger was invented for:
//
//     F1  every Enforcement-surface bar that states a test bar carries a
//         `**Carrier:**` naming a ticket and an acceptance criterion;
//     F2  that carrier resolves: the ticket exists, and the acceptance
//         criterion exists in it;
//     F3  every test an acceptance criterion's `-run` pattern selects is
//         asserted to EXIST by that same criterion's own assertion — Go
//         exits 0 on a `-run` that matches nothing, so a criterion whose
//         existence assertion names a strict subset closes green with its
//         test never written;
//     F4  an acceptance criterion's `-list` package scope covers its `-run`
//         package scope — a `-list` scoped to one package cannot count a
//         test that lives in another, so its threshold is unreachable;
//     F5  an assertion's threshold does not exceed the size of the
//         alternation it counts;
//     F6  an acceptance criterion's code spans are balanced;
//     F7  a `grep -cE '^Test(...)'` alternation is `$`-anchored, so the
//         assertion counts the named tests and not their prefixes;
//     F8  an ADR at `reviewed` or `accepted` carries a rubric grade and a
//         review record with dated verdicts;
//     F9  an ADR whose review record names more than 10 rounds carries the
//         class ledger the cap requires.
//
// SCOPE AND GRANDFATHERING
//   The gate reads the ADRs still IN the review loop (`draft`, `reviewed`)
//   and the tickets they bind. An ADR at `accepted` or `closed` is finished
//   business and is not re-litigated here. The ticket checks run against the
//   tickets an in-loop ADR binds, because that is where the rubric's
//   `PROPAGATE` and `MECHANIC` classes live. Violations found in an
//   artifact the gate already covered at ADOPTION are HISTORICAL-DISCLOSED:
//   reported, never rewritten, never blocking. The adoption baseline is
//   recorded in ADOPTION below and is measured against the committed tree.
//
// READ-ONLY
//   The gate never writes to the tree, the index, HEAD or any ref. It only
//   reads.
//
// USAGE
//   node scripts/gate-adr-review-integrity.mjs [--staged]
//
//   Exit 0 = no REGRESSION-class finding. Exit 1 = at least one. Exit 2 =
//   usage error.

import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';

const ROOT = execFileSync('git', ['rev-parse', '--show-toplevel'], {
  encoding: 'utf8',
}).trim();
const ADR_DIR = path.join(ROOT, 'docs', 'adr');
const TICKET_DIR = path.join(ROOT, 'docs', 'tickets');

// ADOPTION: the artifacts the gate covered when it landed. A finding inside
// one of these is HISTORICAL-DISCLOSED — reported, never rewritten. Anything
// created or edited after adoption is REGRESSION-class and blocks.
//
// ADOPTION["adr"]   — ADR file names already in the review loop at adoption.
// ADOPTION["tickets"] — ticket file names the in-loop ADRs bound at adoption.
const ADOPTION = {
  // The rule's adoption date. An artifact dated on or before it was already
  // in the corpus when the rubric landed, so its findings are
  // HISTORICAL-DISCLOSED: reported, never rewritten, never blocking. The
  // value of this gate is from ADOPTION forward — it catches NEW drift.
  date: '2026-10-22',
  // Explicit escape hatch for an artifact the date rule cannot classify
  // (no parseable date), named so the decision is greppable.
  adr: new Set([]),
  tickets: new Set([]),
};

function adrDate(doc) {
  const m = doc.match(/^- \*\*Date:\*\*\s*(\d{4}-\d{2}-\d{2})/m);
  return m ? m[1] : null;
}
function ticketCreated(doc) {
  const m = doc.match(/^- \*\*Created:\*\*\s*(\d{4}-\d{2}-\d{2})/m);
  return m ? m[1] : null;
}
// SUBJECT TO THE RULE = the artifact was created ON OR AFTER the rule's
// adoption date (the house anchor: `gate-ticket-scope-clarity.mjs` uses
// `Created >= RULE_ADOPTED_FROM`). Anything older is grandfathered, and an
// artifact with no parseable date is grandfathered too.
function isAdopted(dateStr, explicit, name) {
  // the explicit escape hatch names FILES (an artifact the date rule cannot
  // classify — e.g. created on the adoption date, so it is subject by the
  // date rule but already carried findings at adoption)
  if (explicit && name && explicit.has(name)) return true;
  if (!dateStr) return true;
  return dateStr < ADOPTION.date;
}

const IN_LOOP_STATUS = new Set(['draft', 'reviewed']);

function readDirFiles(dir, re) {
  if (!fs.existsSync(dir)) return [];
  return fs
    .readdirSync(dir)
    .filter((f) => re.test(f))
    .sort();
}

function sectionOf(doc, heading) {
  const lines = doc.split('\n');
  // The heading TEXT is compared, never the whole line: an ADR's sections
  // live at different LEVELS ("### Enforcement surfaces" under Consequences,
  // "## Decision" at the top), and matching the line would resolve to
  // nothing — and a check that sees an empty section checks nothing.
  const norm = (l) => l.replace(/^#+\s*/, '').trim();
  const isHeading = (l) => /^#+\s/.test(l);
  // an EXACT heading wins; a prefix match is the fallback (a heading may
  // carry a parenthetical). Without the exact-first rule, "Review rubric"
  // would resolve to "Review rubric and round ledger".
  let start = lines.findIndex((l) => isHeading(l) && norm(l) === heading);
  if (start === -1)
    start = lines.findIndex((l) => isHeading(l) && norm(l).startsWith(heading));
  if (start === -1) return '';
  // the section ends at the NEXT heading of the SAME OR HIGHER level — a
  // deeper heading (### D1 — ...) is INSIDE the section, not a boundary
  const level = (lines[start].match(/^#+/) || ['##'])[0].length;
  const out = [];
  for (let i = start + 1; i < lines.length; i++) {
    const m = lines[i].match(/^(#+)\s/);
    if (m && m[1].length <= level) break;
    out.push(lines[i]);
  }
  return out.join('\n');
}

// ---- ADR model -------------------------------------------------------------

function parseAdr(file) {
  const doc = fs.readFileSync(path.join(ADR_DIR, file), 'utf8');
  const statusM = doc.match(/^- \*\*Status:\*\*\s*(\S+)/m);
  const status = statusM ? statusM[1].toLowerCase() : null;
  const enforcement = sectionOf(doc, 'Enforcement surfaces');
  const reviewRecord = sectionOf(doc, 'Review record');
  const rubric = sectionOf(doc, 'Review rubric');
  // the tickets this ADR binds
  const bound = new Set();
  for (const m of doc.matchAll(/TKT-\d+[a-z]?/g)) bound.add(m[0]);
  // the acceptance criteria it names as carriers, with their ticket
  const carriers = [];
  for (const m of doc.matchAll(/\*\*Carrier:\*\*\s*`([^`]+)`/g)) {
    carriers.push(m[1]);
  }
  const reviewRows = reviewRecord
    .split('\n')
    .filter((l) => l.startsWith('| 20'));
  return {
    file,
    doc,
    status,
    date: adrDate(doc),
    enforcement,
    reviewRecord,
    reviewRows,
    rubric,
    bound,
    carriers,
  };
}

// ---- ticket model ----------------------------------------------------------

function acBlocks(doc) {
  const lines = doc.split('\n');
  const blocks = [];
  let cur = null;
  for (const line of lines) {
    if (/^- \[ \] \*\*(AC[\w]*)/.test(line)) {
      if (cur) blocks.push(cur);
      cur = {
        ac: line.match(/^- \[ \] \*\*(AC[\w]*)/)[1],
        text: line,
        lineNo: 0,
      };
    } else if (cur) {
      if (/^- \[ \]/.test(line) || /^#{2,4} /.test(line) || /^\| /.test(line)) {
        blocks.push(cur);
        cur = null;
      } else {
        cur.text += '\n' + line;
      }
    }
  }
  if (cur) blocks.push(cur);
  return blocks;
}

function pkgsOf(text, verb) {
  const out = new Set();
  const re = new RegExp(`go test ((?:\\./internal/\\S+/?\\s*)+)-${verb} `, 'g');
  for (const m of text.matchAll(re))
    for (const p of m[1].split(/\s+/)) if (p) out.add(p);
  return out;
}

function checkTicket(file, findings) {
  const doc = fs.readFileSync(path.join(TICKET_DIR, file), 'utf8');
  for (const b of acBlocks(doc)) {
    const t = b.text;
    const where = `${file}:${b.ac}`;

    // The EFFECTIVE asserted set. An assertion is
    //   go test ... -list 'A|B|C' | grep -cE '^Test(a|b|c)$'
    // and it counts the lines the -list PRINTS that the alternation MATCHES.
    // The effective set is therefore the INTERSECTION of the two — a name in
    // the -list that the alternation omits is never counted, and a name in
    // the alternation that the -list omits can never match. Reading either
    // side alone is how a bar ends up counting a test it never asked for.
    const effective = new Set();
    for (const m of t.matchAll(
      /-list '([A-Za-z0-9_|]+)' \| grep -cE '\^Test\(([^']*)\)\$'/g,
    )) {
      const listed = new Set(m[1].split('|'));
      const alternation = new Set(m[2].split('|').map((n) => 'Test' + n));
      for (const n of listed) {
        if (alternation.has(n)) effective.add(n);
        else
          findings.push({
            code: 'F3b',
            where,
            msg: `the -list names '${n}' but the grep alternation omits it — the assertion never counts it`,
          });
      }
      for (const n of alternation) {
        if (!listed.has(n))
          findings.push({
            code: 'F3b',
            where,
            msg: `the grep alternation names '${n}' but the -list omits it — the assertion can never count it`,
          });
      }
    }
    for (const m of t.matchAll(
      /-list '([A-Za-z0-9_]+)' \| grep -c '([A-Za-z0-9_]+)'/g,
    ))
      effective.add(m[2]);

    // F3 — every test a -run pattern selects is asserted to EXIST by this
    // criterion. Go exits 0 on a -run that matches nothing, so without this
    // the criterion closes green with its test never written.
    for (const m of t.matchAll(/-run '([A-Za-z0-9_|]+)'/g)) {
      for (const name of m[1].split('|')) {
        const covered = [...effective].some(
          (a) => a === name || a.startsWith(name) || name.startsWith(a),
        );
        if (!covered)
          findings.push({
            code: 'F3',
            where,
            msg: `-run selects '${name}' but no assertion requires it to exist`,
          });
      }
    }

    // F4 — the -list scope covers the -run scope
    const runPkgs = pkgsOf(t, 'run');
    const listPkgs = pkgsOf(t, 'list');
    if (runPkgs.size && listPkgs.size) {
      for (const p of runPkgs) {
        if (!listPkgs.has(p))
          findings.push({
            code: 'F4',
            where,
            msg: `-run covers ${p} but the existence assertion's -list does not — its threshold is unreachable`,
          });
      }
    }

    // F5 — the threshold does not exceed the alternation it counts
    for (const m of t.matchAll(
      /grep -cE '\^Test\(([^']*)\)\$'` → exit 0, output ≥ (\d+)/g,
    )) {
      const names = m[1].split('|').length;
      if (Number(m[2]) > names)
        findings.push({
          code: 'F5',
          where,
          msg: `threshold ≥ ${m[2]} but the alternation names only ${names} test(s)`,
        });
    }

    // F6 — code spans balanced
    const ticks = (t.match(/`/g) || []).length;
    if (ticks % 2 !== 0)
      findings.push({
        code: 'F6',
        where,
        msg: 'unbalanced code span (odd number of backticks in the criterion block)',
      });

    // F7 — the alternation is $-anchored
    for (const m of t.matchAll(/grep -cE '\^Test\(([^']*)\)(?!\$)/g))
      findings.push({
        code: 'F7',
        where,
        msg: `alternation '${m[1].slice(0, 60)}' is not $-anchored — it counts prefixes, not the named tests`,
      });
  }
}

// ---- main ------------------------------------------------------------------

const staged = process.argv.includes('--staged');
let scopeAdrs = [],
  scopeTickets = [];
if (staged) {
  const out = execFileSync('git', ['diff', '--cached', '--name-only'], {
    encoding: 'utf8',
  });
  for (const f of out.split('\n').filter(Boolean)) {
    if (f.startsWith('docs/adr/ADR-')) scopeAdrs.push(path.basename(f));
    if (f.startsWith('docs/tickets/TKT-')) scopeTickets.push(path.basename(f));
  }
} else {
  scopeAdrs = readDirFiles(ADR_DIR, /^ADR-.*\.md$/);
  scopeTickets = readDirFiles(TICKET_DIR, /^TKT-.*\.md$/);
}

// The ADRs the ADR-level checks run against: the staged ones in --staged mode,
// all of them otherwise. The BOUND set is always computed from EVERY in-loop
// ADR, so a staged ticket is still checked when the ADR that binds it is not
// itself staged — a ticket edit alone must never escape the gate.
const allAdrs = readDirFiles(ADR_DIR, /^ADR-.*\.md$/).map(parseAdr);
const inLoopAdrs = allAdrs.filter(
  (a) => a.status && IN_LOOP_STATUS.has(a.status),
);
const findings = [];
const advisory = []; // reported, never blocking
const adrs = scopeAdrs
  .map(parseAdr)
  .filter((a) => a.status && IN_LOOP_STATUS.has(a.status));

// F1/F2 — bars have carriers, and the carriers resolve
for (const adr of adrs) {
  // a BAR is a BULLET — its title line plus its continuation lines (the
  // `**Carrier:**` sits on the next line). Splitting by LINE checks nothing.
  const bars = adr.enforcement.split(/\n(?=- \*\*)/);
  for (const bar of bars) {
    const title = bar.match(/^- \*\*(.+?)\*\* —/);
    if (!title) continue;
    if (!/\*\*Test bar/.test(bar)) continue;
    if (!/\*\*Carrier:\*\*/.test(bar))
      findings.push({
        code: 'F1',
        where: `${adr.file}:${title[1].slice(0, 50)}`,
        msg: 'an Enforcement-surface bar states a test bar but carries no carrier',
      });
  }
  for (const c of adr.carriers) {
    const m = c.match(/^(TKT-\d+[a-z]?)\s+(AC[\w]*)$/);
    if (!m) {
      findings.push({
        code: 'F2',
        where: `${adr.file}:carrier ${c}`,
        msg: 'a carrier does not name a ticket and an acceptance criterion',
      });
      continue;
    }
    const [, tkt, ac] = m;
    const files = readDirFiles(TICKET_DIR, new RegExp(`^${tkt}-.*\\.md$`));
    if (!files.length) {
      findings.push({
        code: 'F2',
        where: `${adr.file}:carrier ${c}`,
        msg: 'the carrier names a ticket that does not exist',
      });
      continue;
    }
    const tdoc = fs.readFileSync(path.join(TICKET_DIR, files[0]), 'utf8');
    if (!new RegExp(`^- \\[ \\] \\*\\*${ac}\\b`, 'm').test(tdoc))
      findings.push({
        code: 'F2',
        where: `${adr.file}:carrier ${c}`,
        msg: `the carrier names ${ac}, which does not exist in ${files[0]}`,
      });
  }
}

// F8/F10/F11 — a reviewed ADR carries the rubric's RECORD: a graded row per
// criterion, an overall grade, dated verdicts, and a machine-readable class
// token on every round's disposition (the ledger the cap requires).
// The house scale, DESCENDING: A+ is the best and F the worst, and the
// letters are BANDS — B- is the BOTTOM of the B band, so C+ / C / C- all
// sit BELOW the B- floor. (The repo's precedent: ADR-039 graded C+ ->
// REQUEST-CHANGES and B- -> ACCEPT.)
const GRADE_ORDER = [
  'A+',
  'A',
  'A-',
  'A\u2212',
  'B+',
  'B',
  'B-',
  'B\u2212',
  'C+',
  'C',
  'C-',
  'C\u2212',
  'D+',
  'D',
  'D-',
  'D\u2212',
  'F',
];
const FLOOR = 'B-';
function gradeAtOrAboveFloor(grade) {
  const g = String(grade).trim();
  const i = GRADE_ORDER.indexOf(g);
  if (i === -1) return null; // an unknown grade is NOT "clears the floor"
  return i <= GRADE_ORDER.indexOf(FLOOR);
}

const CRITERIA = [
  'A — Context',
  'B — Goal',
  'C — Substance',
  'D — Alternatives',
  'E — Deferred',
  'F — Exposure',
];
const CLASS_TOKEN =
  /^(DESIGN|REACH|EXPRESS|PROPAGATE|MECHANIC|STALE|NONE)(\s*×\s*\d+)?(\s*,\s*(DESIGN|REACH|EXPRESS|PROPAGATE|MECHANIC|STALE)\s*×\s*\d+)*\s*(—|\|)/;
for (const adr of adrs) {
  if (adr.status !== 'reviewed') continue;
  const overallM = adr.rubric.match(/Overall:\s*\*{0,2}([A-F][+−-]?)/);
  if (!overallM) {
    findings.push({
      code: 'F8',
      where: `${adr.file}`,
      msg: 'an ADR at `reviewed` carries no overall rubric grade',
    });
  } else {
    // F14 — the floor is tested on the OVERALL grade, never on a half
    const clears = gradeAtOrAboveFloor(overallM[1]);
    if (clears === null)
      findings.push({
        code: 'F14',
        where: `${adr.file}`,
        msg: `the overall grade '${overallM[1]}' is not on the house scale`,
      });
    else if (!clears)
      findings.push({
        code: 'F14',
        where: `${adr.file}`,
        msg: `the overall grade is ${overallM[1]}, which is BELOW the ${FLOOR} floor — the ADR is not promotable to \`reviewed\``,
      });
  }
  for (const c of CRITERIA) {
    const re = new RegExp(
      `\\|\\s*\\*\\*${c}\\*\\*\\s*\\|\\s*\\*{0,2}[A-F][+−-]?`,
      'm',
    );
    if (!re.test(adr.rubric))
      findings.push({
        code: 'F10',
        where: `${adr.file}`,
        msg: `the rubric table has no graded row for criterion '${c}'`,
      });
  }
  if (!adr.reviewRows.length)
    findings.push({
      code: 'F8',
      where: `${adr.file}`,
      msg: 'an ADR at `reviewed` carries no dated review verdict',
    });
  for (const row of adr.reviewRows) {
    const cells = row.split(' | ');
    // A review record may also carry the ADR's own decision rows ABOUT the
    // review; those are not rounds and carry no class. A round's REVIEWER
    // column is a backticked agent name — that is what identifies the row.
    const reviewer = (cells[1] || '').trim();
    if (!/^`[a-z][a-z-]*`$/.test(reviewer)) continue;
    const disp = (cells[3] || '').trim();
    if (!CLASS_TOKEN.test(disp))
      findings.push({
        code: 'F11',
        where: `${adr.file}`,
        msg: `a review row's disposition does not begin with a class token: ${disp.slice(0, 60)}`,
      });
  }
}

// F9 — more than 10 rounds requires the class ledger
for (const adr of adrs) {
  const rounds = new Set();
  for (const m of adr.reviewRecord.matchAll(/round (\d+)/g))
    rounds.add(Number(m[1]));
  if (rounds.size > 10 && !adr.rubric)
    findings.push({
      code: 'F9',
      where: `${adr.file}`,
      msg: `the review record names ${rounds.size} rounds — past the hard cap of 10 — and carries no class ledger`,
    });
}

// ticket-level checks: the tickets bound by the in-loop ADRs
const boundTickets = new Set();
for (const adr of inLoopAdrs) for (const t of adr.bound) boundTickets.add(t);
const ticketFiles = scopeTickets.filter((f) => {
  const id = f.match(/^(TKT-\d+[a-z]?)/)?.[1];
  return id && boundTickets.has(id);
});
for (const f of ticketFiles) checkTicket(f, findings);

// F12 — a bound ticket must not claim to be UNBLOCKED while the ADR it
// implements is not `accepted`. The ticket's own "Blocked on" line is what a
// dispatcher reads; the ADR's header is not read. `reviewed` is never
// sufficient (`docs/adr/README.md:12-13`).
for (const adr of adrs) {
  if (adr.status === 'accepted') continue;
  for (const t of adr.bound) {
    const files = readDirFiles(TICKET_DIR, new RegExp(`^${t}-.*\\.md$`));
    if (!files.length) continue;
    const tdoc = fs.readFileSync(path.join(TICKET_DIR, files[0]), 'utf8');
    const m = tdoc.match(/^- \*\*Blocked on:\*\*([^\n]*)/m);
    if (!m) continue;
    const claim = m[1].trim();
    if (/^NOTHING\b/.test(claim) && !/\baccepted\b/i.test(claim.slice(0, 40)))
      findings.push({
        code: 'F12',
        where: `${files[0]}`,
        msg: `the ticket says "Blocked on: NOTHING" while ${adr.file} is \`${adr.status}\`, not \`accepted\` — the ADR's acceptance is the user's alone`,
      });
  }
}

// F13 — an OBLIGATION stated in the Decision section must reach a bar. F1
// fires only on an Enforcement-surface bullet that says "**Test bar", so a
// rule stated in the Decision section with NO bar is invisible to it. The
// marker set is deliberately narrow — the strongest obligation words — and a
// bullet that names a carrier in its own text is exempt.
const OBLIGATION =
  /\b(MUST|DROPPED|IS NOT RETURNED|IS NOT PART OF|RECORD(S|ED)? A FALLBACK|IS REFUSED)\b/;
for (const adr of adrs) {
  // an ADR with no Enforcement surfaces section does not use the bar
  // vocabulary at all (it carries its obligations another way) — the REACH
  // class presupposes that bars exist
  if (!/Test bar/.test(adr.enforcement)) continue;
  const decision = sectionOf(adr.doc, 'Decision');
  const bars = adr.enforcement;
  for (const bullet of decision.split('\n')) {
    const t = bullet.trim();
    if (!t.startsWith('- **') && !t.startsWith('- ')) continue;
    if (!OBLIGATION.test(t)) continue;
    if (/\*\*Carrier:\*\*/.test(t)) continue;
    if (/\bAC\d+[a-z]?\b/.test(t)) continue; // names its own criterion
    // a distinctive slice of the obligation must appear in a bar
    const words = t
      .replace(/[^A-Za-z0-9 ]/g, ' ')
      .split(/\s+/)
      .filter((w) => w.length > 4);
    const probe = words.slice(0, 6).join(' ').toLowerCase();
    if (probe && bars.toLowerCase().includes(probe)) continue;
    const alt = words.slice(-6).join(' ').toLowerCase();
    if (alt && bars.toLowerCase().includes(alt)) continue;
    advisory.push({
      code: 'F13',
      where: `${adr.file}:${t.slice(0, 60)}`,
      msg: 'an obligation stated in the Decision section reaches no Enforcement-surface bar — ADVISORY: the probe is a word-slice heuristic and reports false positives on well-carried rules, so it is reported and never blocks',
    });
  }
}

// F15 — the ADR index row's status must match the ADR's own Status. The
// index is what a reader consults; a row that disagrees with the ADR is a
// second, contradictory statement of the same fact.
for (const adr of adrs) {
  const idx = fs.readFileSync(path.join(ADR_DIR, 'README.md'), 'utf8');
  // the index row's LINK TEXT is the short id; the FILE is the href
  const row = idx.split('\n').find((l) => l.includes(`](${adr.file})`));
  if (!row) continue;
  const cells = row.split('|').map((c) => c.trim());
  const idxStatus = cells[cells.length - 2];
  if (idxStatus && idxStatus !== adr.status)
    findings.push({
      code: 'F15',
      where: `docs/adr/README.md:${adr.file}`,
      msg: `the index row says \`${idxStatus}\` but the ADR's Status is \`${adr.status}\``,
    });
}

// F16 — a bare `ADR-NNN:NNN` citation in a bound ticket must resolve to a
// NON-BLANK line. A line-number citation into another document drifts; a
// decision anchor ("ADR-038's D6h") does not.
for (const adr of adrs) {
  for (const t of adr.bound) {
    const files = readDirFiles(TICKET_DIR, new RegExp(`^${t}-.*\\.md$`));
    if (!files.length) continue;
    const lines = fs
      .readFileSync(path.join(TICKET_DIR, files[0]), 'utf8')
      .split('\n');
    for (let i = 0; i < lines.length; i++) {
      // only citations to THIS ADR — a ticket may cite many ADRs
      // the LETTERED suffix is part of the identity: ADR-022a is not ADR-022
      const thisAdrNo = adr.file.match(/^(ADR-\d+[a-z]?)/)?.[1];
      for (const m of lines[i].matchAll(
        new RegExp(`${thisAdrNo}:(\\d+)`, 'g'),
      )) {
        const n = Number(m[1]);
        const target = lines[n - 1];
        if (target === undefined || target.trim() === '')
          findings.push({
            code: 'F16',
            where: `${files[0]}:${i + 1}`,
            msg: `the citation \`${m[0]}\` points at a BLANK or non-existent line of ${adr.file} — use a decision anchor instead`,
          });
      }
    }
  }
}

// ---- classify adoption -----------------------------------------------------

const regression = [];
const historical = [];
for (const f of findings) {
  const adrMatch = f.where.match(/^(ADR-[^:]+)/);
  const tktMatch = f.where.match(/^(TKT-[^:]+)/);
  let adopted = false;
  if (adrMatch) {
    const a = adrs.find((x) => x.file === adrMatch[1]);
    adopted = a ? isAdopted(a.date, ADOPTION.adr, a.file) : true;
  } else if (tktMatch) {
    // `where` carries the FILE name; the ticket ID is its leading token.
    const tktId = tktMatch[1].match(/^(TKT-\d+[a-z]?)/)?.[1];
    const files = tktId
      ? readDirFiles(TICKET_DIR, new RegExp(`^${tktId}-.*\\.md$`))
      : [];
    const f0 = files[0];
    const created = f0
      ? ticketCreated(fs.readFileSync(path.join(TICKET_DIR, f0), 'utf8'))
      : null;
    adopted = isAdopted(created, ADOPTION.tickets, f0);
  }
  (adopted ? historical : regression).push(f);
}

console.log(
  '  check  name                                    scope        scanned  REGRESSION  HIST-DISCL',
);
console.log(
  `  F1-F2  ADR bars carry a resolving carrier      ADR          ${String(adrs.length).padStart(7)}  ${String(regression.filter((f) => f.code === 'F1' || f.code === 'F2').length).padStart(10)}  ${String(historical.filter((f) => f.code === 'F1' || f.code === 'F2').length).padStart(9)}`,
);
console.log(
  `  F3-F7  bound tickets' acceptance bars are real  TICKET       ${String(ticketFiles.length).padStart(7)}  ${String(regression.filter((f) => f.code >= 'F3' && f.code <= 'F7').length).padStart(10)}  ${String(historical.filter((f) => f.code >= 'F3' && f.code <= 'F7').length).padStart(9)}`,
);
console.log(
  `  F8-F9  an in-loop ADR is graded and ledged      ADR          ${String(adrs.length).padStart(7)}  ${String(regression.filter((f) => ['F8', 'F9', 'F10', 'F11', 'F14', 'F15', 'F16'].includes(f.code)).length).padStart(10)}  ${String(historical.filter((f) => ['F8', 'F9', 'F10', 'F11', 'F14', 'F15', 'F16'].includes(f.code)).length).padStart(9)}`,
);

if (historical.length) {
  console.log(
    '\nHISTORICAL-DISCLOSED findings — reported, never rewritten — ' +
      historical.length,
  );
  for (const f of historical.slice(0, 40))
    console.log(`  [${f.code}] ${f.where} — ${f.msg}`);
  if (historical.length > 40) console.log(`  … ${historical.length - 40} more`);
}

if (regression.length) {
  console.log(`\nREGRESSION findings — BLOCK (exit 1) — ${regression.length}`);
  for (const f of regression)
    console.log(`  [${f.code}] ${f.where} — ${f.msg}`);
  console.log(
    `\nTOTALS  REGRESSION=${regression.length}  HISTORICAL-DISCLOSED=${historical.length}  ADVISORY=${advisory.length}`,
  );
  console.log(
    "VERDICT: FAIL — the ADR review rubric's mechanical half is violated.",
  );
  process.exit(1);
}

console.log(
  `\nTOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=${historical.length}  ADVISORY=${advisory.length}`,
);
if (advisory.length) {
  console.log(
    `\nADVISORY findings — reported, never blocking — ${advisory.length}`,
  );
  for (const f of advisory.slice(0, 20))
    console.log(`  [${f.code}] ${f.where} — ${f.msg}`);
  if (advisory.length > 20) console.log(`  … ${advisory.length - 20} more`);
}
console.log(
  "VERDICT: PASS — every in-loop ADR's bars are carried, its acceptance bars are real, and it is graded and ledged.",
);
