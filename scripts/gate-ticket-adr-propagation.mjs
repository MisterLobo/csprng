#!/usr/bin/env node
// gate-ticket-adr-propagation.mjs — the mechanical check the ADR review rubric
// asks for when a round is dominated by PROPAGATE/MECHANIC/STALE.
//
// WHY THIS EXISTS (docs/adr/README.md -> "The review rubric and the round cap"):
//   "A round dominated by PROPAGATE/MECHANIC/STALE is a signal that the
//    propagation is MANUAL. Fixing it by hand and resubmitting is what turns a
//    3-round review into a 12-round review: each hand-derived edit creates the
//    next round's findings. Build the check that would have caught it (a
//    script or a gate), run it, and only then resubmit."
//
//   ADR-039's rounds 3 and 4 were dominated by exactly those classes: a bar
//   whose `-run` regex named a test the AC's prose never declared (so the
//   bar's subject was not the AC's subject), a bar that failed a CORRECT
//   implementation, prose that overstated its own command, a decision in the
//   ADR with no carrier in the ticket, and ticket text that still claimed a
//   retired path. Every one of those is MECHANICAL: a script sees them.
//
// WHAT IT CHECKS (per ADR/ticket pair):
//   P1  PROPAGATE — every decision the ADR's map publishes is CARRIED by the
//       ticket (a decision nobody cites in the ticket is a rule with no
//       carrier). A sub-decision reference (D12a) satisfies its parent (D12).
//   P2  MECHANIC  — for an AC whose bar names a test that DOES NOT EXIST in
//       the tree (an implementer-created subject), the AC's PROSE must
//       declare that test. A bar over an EXISTING test needs no re-declaration
//       (the reader can find it) — that is the substrate-bar exemption.
//   P3  MECHANIC  — the `## Verification` block's command for an AC carries
//       the same test names / file paths as the AC's own bar.
//   P4  MECHANIC  — a `test -f <path>` bar over a path that ALREADY EXISTS
//       in the tree is green at HEAD: a bar that cannot fail.
//   P5  STALE     — the ticket's LIVE sections (the decision log is history
//       and is exempt) do not still claim a path the ADR retired.
//   P6  REACH     — every test name the ADR names as an enforcement surface
//       has a carrier in the ticket.
//
// USAGE:
//   node scripts/gate-ticket-adr-propagation.mjs [--adr <adr.md>] [--ticket <tkt.md>]
//                                                  [--all] [--strict]
//
// READ-ONLY. It never writes to the tree, never stages, never commits.
// Exit 0 = no finding; --strict exits 1 on any finding.

import { readFileSync, existsSync, readdirSync, statSync } from 'node:fs';
import path from 'node:path';

const ROOT = path.resolve(
  path.dirname(new URL(import.meta.url).pathname),
  '..',
);
const argv = process.argv.slice(2);
const has = (f) => argv.includes(f);
const val = (f, d) => {
  const i = argv.indexOf(f);
  return i >= 0 && argv[i + 1] ? argv[i + 1] : d;
};
const strict = has('--strict');

const DEFAULT_PAIRS = [
  {
    adr: 'docs/adr/ADR-039-client-journey-booking-slots-transport.md',
    ticket: 'docs/tickets/TKT-051a-backend-apis.md',
  },
];

const read = (p) =>
  readFileSync(path.isAbsolute(p) ? p : path.join(ROOT, p), 'utf8');
const exists = (p) => existsSync(path.isAbsolute(p) ? p : path.join(ROOT, p));
const findings = [];
const add = (cls, where, msg) => findings.push({ cls, where, msg });

// ---------------------------------------------------------------- tree scan
let TEST_INDEX = null;
function buildTestIndex() {
  if (TEST_INDEX) return TEST_INDEX;
  const idx = new Map();
  const walk = (dir) => {
    let entries;
    try {
      entries = readdirSync(dir, { withFileTypes: true });
    } catch {
      return;
    }
    for (const e of entries) {
      if (
        e.name === 'node_modules' ||
        e.name === '.git' ||
        e.name === 'dist' ||
        e.name === 'coverage'
      )
        continue;
      const full = path.join(dir, e.name);
      if (e.isDirectory()) {
        walk(full);
        continue;
      }
      if (!/\.(go|ts|tsx)$/.test(e.name)) continue;
      if (!/(_test\.go|\.spec\.tsx?|\.test\.tsx?)$/.test(e.name)) continue;
      let src;
      try {
        src = readFileSync(full, 'utf8');
      } catch {
        continue;
      }
      for (const m of src.matchAll(/\b(Test[A-Z][A-Za-z0-9_]*)\b/g)) {
        if (!idx.has(m[1])) idx.set(m[1], path.relative(ROOT, full));
      }
    }
  };
  walk(path.join(ROOT, 'apps'));
  TEST_INDEX = idx;
  return idx;
}

// ---------------------------------------------------------------- helpers
function sectionOf(doc, heading) {
  // The heading must be a WHOLE line: a decision-log row may mention a
  // section name inline (e.g. "the \`## Verification\` block"), and a
  // first-match search would splice the wrong region.
  const re = new RegExp(
    '^' + heading.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '\\s*$',
    'm',
  );
  const m = re.exec(doc);
  if (!m) return null;
  const rest = doc.slice(m.index + m[0].length);
  const n = rest.search(/\n## /);
  return n < 0 ? rest : rest.slice(0, n);
}

function acLines(doc) {
  const sec = sectionOf(doc, '## Acceptance criteria');
  if (!sec) return [];
  return sec
    .split('\n')
    .filter((l) => l.startsWith('- [ ] AC'))
    .map((l) => {
      const id = l.match(/^- \[ \] (AC\d+[a-z]?):/)?.[1] ?? 'AC?';
      const text = l.slice(l.indexOf(']:') + 2);
      return {
        id,
        text,
        prose: text.split('Pass bar:')[0],
        bar: text.split('Pass bar:')[1] ?? '',
      };
    });
}

const TEST_RE = /\b(Test[A-Z][A-Za-z0-9_]*)\b/g;
const namesIn = (text) => new Set([...text.matchAll(TEST_RE)].map((m) => m[1]));
const runRegexes = (text) =>
  [...text.matchAll(/-run '([^']+)'/g)].map((m) => m[1]);
const filePathsIn = (text) =>
  [...text.matchAll(/test -f ([^\s&|]+)/g)].map((m) =>
    m[1].replace(/^['"]|['"]$/g, ''),
  );
const barTestNames = (text) => {
  const out = new Set();
  for (const r of runRegexes(text))
    for (const m of r.matchAll(TEST_RE)) out.add(m[1]);
  return out;
};

// ---------------------------------------------------------------- checks
function checkPair(adrPath, ticketPath) {
  const adr = read(adrPath);
  const tkt = read(ticketPath);
  const where = path.basename(ticketPath);
  const idx = buildTestIndex();

  // --- P1: the ADR's decisions are carried by the ticket ---------------
  const map = sectionOf(adr, '## Decision-number map');
  if (map) {
    const mapped = [
      ...new Set([...map.matchAll(/\bD(\d+)\b/g)].map((m) => `D${m[1]}`)),
    ];
    const cited = new Set(
      [...tkt.matchAll(/\bD(\d+)([a-z]?)\b/g)].map((m) => `D${m[1]}${m[2]}`),
    );
    const citedBase = new Set([...cited].map((c) => c.replace(/[a-z]+$/, '')));
    for (const d of mapped) {
      const base = d.replace(/[a-z]+$/, '');
      const carried =
        cited.has(d) ||
        citedBase.has(base) ||
        [...cited].some((c) => c.startsWith(base));
      if (!carried) {
        add(
          'PROPAGATE',
          where,
          `the ADR's decision map publishes ${d}, but the ticket never cites it — a rule with no carrier in the ticket`,
        );
      }
    }
  }

  // --- P2/P3/P4: per-AC mechanics -------------------------------------
  const acs = acLines(tkt);
  const verif = sectionOf(tkt, '## Verification') ?? '';
  const verifLines = verif.split('\n');
  for (const ac of acs) {
    const proseTests = namesIn(ac.prose);
    const barTests = barTestNames(ac.bar);

    // P2: an implementer-created subject must be declared in the prose
    for (const t of barTests) {
      if (proseTests.has(t)) continue;
      if (idx.has(t)) continue; // a substrate bar: the test exists, the reader can find it
      add(
        'MECHANIC',
        where,
        `${ac.id}: the bar's -run pattern names ${t}, which does not exist in the tree and which the AC's prose never declares — the bar's subject is not the AC's subject`,
      );
    }

    // P3: the Verification block carries the same subject as the bar
    const marker = verifLines.findIndex((l) =>
      l.trim().startsWith(`# ${ac.id} `),
    );
    if (marker < 0) {
      add(
        'MECHANIC',
        where,
        `${ac.id}: the \`## Verification\` block has no command line for this AC`,
      );
    } else {
      const vCmd = verifLines[marker + 1] ?? '';
      const vTests = barTestNames(vCmd);
      const vFiles = new Set(filePathsIn(vCmd));
      const barFiles = filePathsIn(ac.bar);
      for (const t of barTests) {
        if (!vTests.has(t)) {
          add(
            'MECHANIC',
            where,
            `${ac.id}: the Verification command does not carry ${t}, which the AC's bar names`,
          );
        }
      }
      for (const f of barFiles) {
        if (!vFiles.has(f)) {
          add(
            'MECHANIC',
            where,
            `${ac.id}: the Verification command does not carry the file assertion \`test -f ${f}\``,
          );
        }
      }
    }

    // P4: a `test -f` bar over an existing path is green at HEAD
    for (const f of filePathsIn(ac.bar)) {
      if (!f.includes('/')) continue;
      if (exists(f)) {
        add(
          'MECHANIC',
          where,
          `${ac.id}: the bar asserts \`test -f ${f}\`, and that path ALREADY EXISTS in the tree — the bar is green at HEAD and cannot fail`,
        );
      }
    }
  }

  // --- P5: the LIVE sections do not claim a retired path --------------
  const live = tkt
    .split('\n')
    .filter((l) => !/^\| 20\d\d-/.test(l)) // the decision log is history
    .join('\n');
  const retired = [
    {
      needle: 'booking_handler.go',
      why: 'ADR-039 D13/D14 retire the Fiber booking handler',
    },
    {
      needle: 'discovery_handler.go',
      why: 'the discovery leg was withdrawn on 2026-10-22',
    },
  ];
  for (const r of retired) {
    for (const line of live.split('\n')) {
      if (!line.includes(r.needle)) continue;
      if (
        /MUST NOT|quarantin|retired|WITHDRAWN|withdraw|never be committed/i.test(
          line,
        )
      )
        continue;
      add(
        'STALE',
        where,
        `a live section still mentions ${r.needle} outside a retirement/quarantine statement — ${r.why}`,
      );
    }
  }

  // --- P7: a NUMBERED claim repeated in both documents must agree ------
  // (round-4 residual: the ticket said "exactly six entries" where the
  // ADR's enumeration yields seven — the same class as a restatement that
  // drifted, so it is a STALE-class finding, not a review round.)
  const sizeClaim = (text) => {
    // a WORD number, and the word "entries" within a short window — a digit
    // would match a `file:line` citation.
    const m = text.match(
      /enforced set\b[^.]{0,200}?\b(one|two|three|four|five|six|seven|eight|nine|ten)\b(?=[^.]{0,80}?\bentr)/i,
    );
    return m ? m[1].toLowerCase() : null;
  };
  const adrSize = sizeClaim(adr);
  const tktSize = sizeClaim(tkt);
  if (adrSize && tktSize && adrSize !== tktSize) {
    add(
      'STALE',
      where,
      `claims the enforced set has "${tktSize}" entries, where the ADR's enumeration yields "${adrSize}" — a repeated claim that drifted`,
    );
  }

  // --- P8: a "pending round" claim that the record has overtaken --------
  const reviewedRounds = [...adr.matchAll(/round (\d+)/g)].map((m) =>
    Number(m[1]),
  );
  const maxRound = reviewedRounds.length ? Math.max(...reviewedRounds) : 0;
  if (maxRound) {
    for (const m of tkt.matchAll(/(?:pass|round) (\d+) pending/g)) {
      const claimed = Number(m[1]);
      if (claimed <= maxRound) {
        add(
          'STALE',
          where,
          `says "pass ${claimed} pending", but the ADR's review record has already reached round ${maxRound} — a stale status claim`,
        );
      }
    }
  }

  // --- P6: the ADR's enforcement surfaces have a carrier ---------------
  const enforced = sectionOf(adr, '## Enforcement surfaces');
  if (enforced) {
    const named = namesIn(enforced);
    const carried = namesIn(tkt);
    for (const n of named) {
      if (!carried.has(n)) {
        add(
          'REACH',
          where,
          `the ADR names the enforcement surface ${n}, and the ticket has no AC that carries it`,
        );
      }
    }
  }
}

// ---------------------------------------------------------------- main
const pairs = has('--all')
  ? DEFAULT_PAIRS
  : [
      {
        adr: val('--adr', DEFAULT_PAIRS[0].adr),
        ticket: val('--ticket', DEFAULT_PAIRS[0].ticket),
      },
    ];

for (const p of pairs) {
  if (!exists(p.adr)) {
    add('PROPAGATE', p.adr, 'the ADR file does not exist');
    continue;
  }
  if (!exists(p.ticket)) {
    add('PROPAGATE', p.ticket, 'the ticket file does not exist');
    continue;
  }
  checkPair(p.adr, p.ticket);
}

const byClass = {};
for (const f of findings) byClass[f.cls] = (byClass[f.cls] ?? 0) + 1;

console.log('ADR -> ticket propagation check (read-only)');
console.log(`  pairs checked: ${pairs.length}`);
console.log(
  '  ' +
    (Object.keys(byClass)
      .sort()
      .map((c) => `${c} ${byClass[c]}`)
      .join('  ') || 'no findings'),
);
for (const f of findings) console.log(`  [${f.cls}] ${f.where} — ${f.msg}`);

if (findings.length === 0) {
  console.log(
    'VERDICT: PASS — the ticket carries the ADR and its bars are mechanical.',
  );
} else {
  console.log(
    `VERDICT: ${strict ? 'FAIL' : 'REPORT'} — ${findings.length} finding(s)${strict ? '' : ' (advisory; --strict to fail)'}.`,
  );
}
process.exit(strict && findings.length > 0 ? 1 : 0);
