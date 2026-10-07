#!/usr/bin/env node
// gate-session-stamp-future.mjs — TKT-246 session-stamp future gate.
//
// Owner: devops-qa. Runs from `.husky/pre-commit` (fail-closed). It asserts the
// one shape of non-exact stamp that neither existing gate can see:
//
//   `docs/house-rules.md:36` and `AGENTS.md:138` require a session section to
//   be "stamped with the exact local system clock time at writing (never
//   estimated, never backdated)". A stamp AHEAD of the clock is the violation
//   those rules name but nothing enforces:
//     - `scripts/gate-session-stamp-order.mjs` checks stamps ASCEND within a
//       file. A future stamp in ascending position passes it cleanly — a file
//       stamped 09:00 then 23:00 today is perfectly "ordered" and entirely
//       fictional.
//     - `scripts/gate-doc-integrity.mjs` checks heading conformance (S1),
//       ordering (S2) and stamp-date-vs-file-date (S3), all of which a
//       same-day future stamp satisfies.
//
// ONE RULE, ONE SCRIPT. Ordering stays with `gate-session-stamp-order.mjs`;
// this file asserts only "not ahead of the clock" and deliberately does not
// duplicate anything else.
//
// READ-ONLY BY CONSTRUCTION, outside its own self-test fixtures. On the real
// corpus the only filesystem calls it makes are readdirSync + readFileSync. It
// has no --fix flag, no in-place repair path, and no write call outside
// `selfTest()`, which writes throwaway logs under the OS temp dir and removes
// them (same posture as gate-atomic-commit.mjs --self-test). A gate that edits
// the record it audits is worse than no gate.
//
// EXIT-CODE CONTRACT
//   0  no stamp ahead of the clock
//   1  at least one stamp ahead of the clock
//   2  usage error or unreadable corpus
//
// HOW "AHEAD" IS DECIDED (and why it is NOT Date.parse)
//   The comparison is same-offset and lexicographic on the wall-clock string.
//   `Date.parse` converts to an absolute instant, so a stamp written at a true
//   instant but carrying a mistyped offset (a `+08:00` for a `-08:00`) would
//   read as 16h "ahead" and false-block on an offset bug rather than on a
//   future time. `house-rules.md:36` defines the stamp as "the exact local
//   system clock time" — a same-zone reading — so the honest comparator is the
//   local reading against the local reading. A stamp whose offset differs from
//   the local zone's is NOT compared (it is reported as not-comparable),
//   because comparing across zones is exactly the false positive this rule
//   avoids. In this corpus 625/626 stamps are `+08:00`, matching the local zone.
//
// CLOCK SKEW
//   The comparison is against a live clock read, so a host whose clock trails
//   the writer's by a few seconds would otherwise red an honest stamp. A skew
//   allowance (default 120s, `--skew <seconds>`) absorbs ordinary NTP/container
//   skew while still catching a stamp minutes or hours ahead, which is the
//   actual defect — a fabricated or guessed timestamp.
//
// THE `(est.)` EXEMPTION
//   A stamp whose heading carries the disclosed `(est.)` marker is EXEMPT. The
//   corpus's own template (`docs/sessions/TEMPLATE.md:3`) declares pre-rule
//   stamps as Supervisor ESTIMATES in true occurrence order, not clock
//   readings; a non-reading cannot be "ahead of the clock", and both AGENTS.md
//   and `house-rules.md:36` bar touching a disclosed `(est.)` stamp. The
//   exemption is PRINTED, never silent.
//
// NO BASELINE, NO DATE CUTOFF
//   Unlike the ticket-side gates, the corpus carries 0 stamps ahead of the
//   clock at adoption (626 stamps, measured 2026-10-07T09:44+08:00), so there
//   is nothing to pin and nothing to exempt. The gate therefore blocks from its
//   first run: a baseline here could only ever hide a future stamp. This is the
//   deliberate opposite of `gate-done-ac-ticked.mjs`, which pins pre-existing
//   defects because they exist.
//
// SCOPE OF THE SCAN (stated, not hidden)
//   The gate scans the whole `docs/sessions/` corpus, so a lane that writes a
//   future stamp blocks its OWN next commit, and if it lands first it can block
//   a parallel lane's. That is the same property `gate-session-stamp-order.mjs`
//   already has. The finding names the file and line, so a blocked lane can see
//   the offender is not its own.

import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  readdirSync,
  rmSync,
  writeFileSync,
} from 'node:fs';
import { dirname, join, relative, resolve, sep } from 'node:path';
import { tmpdir } from 'node:os';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const HERE = dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = resolve(HERE, '..');
let ROOT = REPO_ROOT;

const SESSIONS_DIR_REL = join('docs', 'sessions');

/** Default skew allowance in seconds. See CLOCK SKEW above. */
const DEFAULT_SKEW_SECONDS = 120;

const TEMPLATE_FILES = new Set([
  join('docs', 'sessions', 'TEMPLATE.md'),
  join('docs', 'tickets', 'TEMPLATE.md'),
]);

// Canonical session stamp: `## YYYY-MM-DDTHH:MM:SS±HH:MM — topic`.
// Capture groups: 1 = full local timestamp, 2 = offset.
const RE_CANONICAL_STAMP =
  /^## (\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}([+-]\d{2}:\d{2})) — /;

// Disclosed pre-rule estimate marker. See THE `(est.)` EXEMPTION above.
const RE_EST_DISCLOSURE = /\(est\.\)/;

// ---------------------------------------------------------------------------
// clock
// ---------------------------------------------------------------------------

/** Local-zone wall-clock string `YYYY-MM-DDTHH:MM:SS`, from a Date. */
function localStampString(d) {
  const p = (n, w = 2) => String(n).padStart(w, '0');
  return (
    `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}` +
    `T${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
  );
}

/** UTC wall-clock string, for pure arithmetic on an already-UTC-parsed ms. */
function utcStampString(d) {
  const p = (n, w = 2) => String(n).padStart(w, '0');
  return (
    `${d.getUTCFullYear()}-${p(d.getUTCMonth() + 1)}-${p(d.getUTCDate())}` +
    `T${p(d.getUTCHours())}:${p(d.getUTCMinutes())}:${p(d.getUTCSeconds())}`
  );
}

/**
 * Shift a `YYYY-MM-DDTHH:MM:SS` wall-clock string by `seconds` (integer).
 *
 * The wall string is parsed as UTC and re-formatted as UTC, so the shift is
 * pure arithmetic on the clock reading and the local zone never enters. Using
 * `localStampString` here would double-apply the host offset (parse as UTC,
 * format as local = a stamp shifted by the whole zone).
 */
function shiftStamp(stamp, seconds) {
  const ms = Date.parse(`${stamp}Z`) + seconds * 1000;
  return utcStampString(new Date(ms));
}

/** The host's current UTC offset as `±HH:MM`, from a Date. */
function localOffset(d) {
  // getTimezoneOffset() is minutes BEHIND UTC (UTC+8 -> -480), so negate.
  const total = -d.getTimezoneOffset();
  const sign = total < 0 ? '-' : '+';
  const abs = Math.abs(total);
  const p = (n) => String(n).padStart(2, '0');
  return `${sign}${p(Math.floor(abs / 60))}:${p(abs % 60)}`;
}

/**
 * Compare a stamp's wall-clock string against the clock. Both are the same
 * offset (the caller guarantees it), so a lexicographic compare on the
 * `YYYY-MM-DDTHH:MM:SS` string is a correct chronological compare.
 */
function isAhead(stamp, clockStamp) {
  return stamp > clockStamp;
}

// ---------------------------------------------------------------------------
// scan
// ---------------------------------------------------------------------------

const findings = [];
const counters = {
  files: 0,
  stamps: 0,
  comparable: 0,
  exemptEst: 0,
  otherOffset: 0,
};

function rel(absPath) {
  return relative(ROOT, absPath).split(sep).join('/');
}

/**
 * Check one session file. `clock` is `{ stamp, offset }` captured once per run
 * so every file is judged against the same instant.
 */
function checkFile(abs, clock, skewSeconds) {
  const lines = readFileSync(abs, 'utf8').split('\n');
  counters.files += 1;

  lines.forEach((line, idx) => {
    const m = RE_CANONICAL_STAMP.exec(line);
    if (!m) return;
    counters.stamps += 1;
    const at = idx + 1;
    const stamp = m[1].slice(0, 19); // YYYY-MM-DDTHH:MM:SS
    const offset = m[2];

    // Disclosed pre-rule estimate: exempt, printed, never judged.
    if (RE_EST_DISCLOSURE.test(line)) {
      counters.exemptEst += 1;
      findings.push({
        check: 'G0',
        file: rel(abs),
        line: at,
        detail: `\`(est.)\` disclosed estimate stamp ${m[1]} — exempt by design`,
        exempt: true,
      });
      return;
    }

    // A stamp in a different zone is not comparable to the local clock. Report
    // it rather than misjudge it: comparing across zones is the false positive
    // this rule exists to avoid (see HOW "AHEAD" IS DECIDED).
    if (offset !== clock.offset) {
      counters.otherOffset += 1;
      findings.push({
        check: 'G2',
        file: rel(abs),
        line: at,
        detail:
          `stamp ${m[1]} carries offset ${offset}, not the local ${clock.offset} ` +
          '— NOT comparable to the local clock, so not judged here (ordering ' +
          'and heading conformance belong to gate-session-stamp-order.mjs / ' +
          'gate-doc-integrity.mjs S1)',
        exempt: true,
      });
      return;
    }

    counters.comparable += 1;
    if (isAhead(stamp, clock.stamp)) {
      const aheadSeconds = Math.round(
        (Date.parse(`${stamp}Z`) - Date.parse(`${clock.stamp}Z`)) / 1000,
      );
      if (aheadSeconds <= skewSeconds) {
        // Within the skew allowance — honest, not a finding.
        return;
      }
      findings.push({
        check: 'G1',
        file: rel(abs),
        line: at,
        detail:
          `stamp ${m[1]} is ${aheadSeconds}s AHEAD of the local clock ` +
          `(${clock.stamp}${clock.offset}, skew allowance ${skewSeconds}s) — ` +
          'house-rules.md:36 requires the exact local system clock time at ' +
          'writing, never a future time',
      });
    }
  });
}

// ---------------------------------------------------------------------------
// reporting
// ---------------------------------------------------------------------------

function printReport(clock, skewSeconds, quiet) {
  const violations = findings.filter((f) => f.check === 'G1');
  const notes = findings.filter((f) => f.exempt);

  console.log(
    `session-stamp future gate — ${counters.files} file(s), ` +
      `${counters.stamps} stamp(s), ${counters.comparable} comparable, ` +
      `clock ${clock.stamp}${clock.offset}, skew ${skewSeconds}s`,
  );

  if (!quiet) {
    for (const n of notes) {
      console.log(`  [${n.check}] ${n.file}:${n.line} — ${n.detail}`);
    }
    if (violations.length > 0) {
      console.log(`\nAHEAD OF CLOCK — ${violations.length}`);
      for (const v of violations) {
        console.log(`  [${v.check}] ${v.file}:${v.line} — ${v.detail}`);
      }
    }
  }

  if (counters.exemptEst > 0) {
    console.log(
      `\nExempt: ${counters.exemptEst} \`(est.)\` disclosed estimate stamp(s) ` +
        '(declared non-readings, never corrected).',
    );
  }
  if (counters.otherOffset > 0) {
    console.log(
      `Exempt: ${counters.otherOffset} stamp(s) in a non-local offset ` +
        '(not comparable to the local clock).',
    );
  }

  console.log(
    `\nTOTALS AHEAD=${violations.length} COMPARABLE=${counters.comparable} ` +
      `EXEMPT_EST=${counters.exemptEst} EXEMPT_OTHER_OFFSET=${counters.otherOffset}`,
  );
  if (violations.length > 0) {
    console.log('VERDICT: FAIL');
    return 1;
  }
  console.log('VERDICT: PASS');
  return 0;
}

// ---------------------------------------------------------------------------
// self-test — throwaway fixture roots under the OS temp dir, never this repo
// ---------------------------------------------------------------------------

/** Build a fixture session log from stamp specs relative to the live clock. */
function fixture(clock, specs) {
  const lines = ['# Session log — fixture', ''];
  for (const s of specs) {
    const stamp =
      s.ahead === undefined ? s.stamp : shiftStamp(clock.stamp, s.ahead);
    const suffix = s.est ? ' (est.)' : '';
    lines.push(
      `## ${stamp}${clock.offset} — fixture section${suffix}`,
      '',
      'body',
      '',
    );
  }
  return lines.join('\n');
}

function selfTest() {
  const script = fileURLToPath(import.meta.url);
  const base = mkdtempSync(join(tmpdir(), 'gate-stamp-future-'));

  // Case specs are functions of the live clock, so the fixtures are always
  // built relative to "now" and the expectations never rot.
  const CASES = [
    {
      name: 'G1 past stamp -> pass',
      file: '2020-01-01.md',
      specs: [{ ahead: -3600 }],
      args: [],
      expect: 0,
    },
    {
      name: 'G1 stamp 1h ahead -> block',
      file: '2020-01-02.md',
      specs: [{ ahead: 3600 }],
      args: [],
      expect: 1,
    },
    {
      name: 'G1 stamp 5min ahead, default skew 120s -> block',
      file: '2020-01-03.md',
      specs: [{ ahead: 300 }],
      args: [],
      expect: 1,
    },
    {
      name: 'skew: stamp 60s ahead, default 120s allowance -> pass',
      file: '2020-01-04.md',
      specs: [{ ahead: 60 }],
      args: [],
      expect: 0,
    },
    {
      name: 'skew: stamp 60s ahead, --skew 0 -> block',
      file: '2020-01-05.md',
      specs: [{ ahead: 60 }],
      args: ['--skew', '0'],
      expect: 1,
    },
    {
      name: 'G0 (est.) future stamp -> exempt, pass',
      file: '2020-01-06.md',
      specs: [{ ahead: 86400, est: true }],
      args: [],
      expect: 0,
    },
    {
      name: 'G2 non-local offset -> not comparable, pass',
      file: '2020-01-07.md',
      specs: [{ stamp: '2999-01-01T00:00:00' }],
      args: [],
      expect: 0,
      forceOffset: '-08:00',
    },
    {
      name: 'mixed: one past, one 1h ahead -> block',
      file: '2020-01-08.md',
      specs: [{ ahead: -600 }, { ahead: 3600 }],
      args: [],
      expect: 1,
    },
  ];

  let failures = 0;
  console.log(`self-test — ${CASES.length} case(s) under ${base}\n`);
  try {
    CASES.forEach((c, i) => {
      const now = new Date();
      const clock = { stamp: localStampString(now), offset: localOffset(now) };
      const effClock = c.forceOffset
        ? { stamp: clock.stamp, offset: c.forceOffset }
        : clock;

      const root = join(base, `case-${i + 1}`);
      const dir = join(root, SESSIONS_DIR_REL);
      mkdirSync(dir, { recursive: true });
      // The fixture is written with the CLOCK's offset unless the case forces
      // a different one; `fixture()` uses effClock.offset so a G2 case really
      // carries the non-local offset.
      writeFileSync(join(dir, c.file), fixture(effClock, c.specs), 'utf8');

      let code = -1;
      let out = '';
      try {
        out = execFileSync(
          process.execPath,
          [script, '--root', root, '--quiet', ...c.args],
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
  'gate-session-stamp-future.mjs — READ-ONLY session-stamp future gate.',
  '',
  'USAGE:',
  '  node scripts/gate-session-stamp-future.mjs [options]',
  '',
  'OPTIONS:',
  '  --root <dir>      Scan <dir>/docs/sessions instead of the repository.',
  '                    Hermetic: exercises the gate against a throwaway fixture.',
  `  --skew <seconds>  Clock-skew allowance (default ${DEFAULT_SKEW_SECONDS}). A`,
  '                    stamp ahead by at most this many seconds is not a',
  '                    finding, so ordinary NTP/container skew does not red an',
  '                    honest stamp.',
  '  --quiet           Suppress the per-finding listing; keep the summary.',
  '  --self-test       Run the built-in cases under the OS temp dir. Never',
  "                    touches this repository's session logs.",
  '  --help, -h        This text.',
  '',
  'THE RULE:',
  '  `docs/house-rules.md:36` and `AGENTS.md:138` require a session section to',
  '  be stamped with the EXACT local system clock time at writing. A stamp',
  '  AHEAD of the clock is the violation neither existing gate can see:',
  '  gate-session-stamp-order.mjs checks ordering, and gate-doc-integrity.mjs',
  '  S1-S3 check heading conformance, ordering and file date — a same-day',
  '  future stamp satisfies all of them.',
  '',
  '  Exemptions (printed, never silent):',
  '    - a `(est.)` disclosed estimate stamp — a declared non-reading that',
  '      AGENTS.md and house-rules.md:36 bar anyone from correcting;',
  '    - a stamp in a non-local offset — not comparable to the local clock, so',
  '      not judged here (a cross-zone compare is the false positive the',
  '      same-offset rule avoids).',
  '',
  'EXIT:',
  '  0  no stamp ahead of the clock',
  '  1  at least one stamp ahead of the clock',
  '  2  usage error / unreadable corpus',
  '',
  'The gate never writes. It has no --fix flag and no repair path.',
].join('\n');

function parseArgs(argv) {
  const opts = { root: null, quiet: false, selfTest: false, skew: null };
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
    } else if (a === '--skew') {
      const v = argv[i + 1] ?? null;
      i += 1;
      const n = Number(v);
      if (v === null || !Number.isFinite(n) || n < 0) {
        console.error('error: --skew needs a non-negative number of seconds');
        process.exit(2);
      }
      opts.skew = n;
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
  const dir = join(ROOT, SESSIONS_DIR_REL);
  if (!existsSync(dir)) {
    console.error(`error: ${rel(dir)} not found`);
    process.exit(2);
  }

  const skewSeconds = opts.skew ?? DEFAULT_SKEW_SECONDS;
  const now = new Date();
  const clock = { stamp: localStampString(now), offset: localOffset(now) };

  const files = readdirSync(dir)
    .filter((f) => f.endsWith('.md'))
    .sort()
    .map((f) => join(dir, f))
    .filter((abs) => !TEMPLATE_FILES.has(rel(abs)));

  for (const abs of files) checkFile(abs, clock, skewSeconds);
  process.exit(printReport(clock, skewSeconds, opts.quiet));
}

main();
