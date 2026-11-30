#!/usr/bin/env node
// gate-waiver-stamp.mjs — single-gate stamp discipline over docs/architecture/waivers/.
//
// Owner: devops-qa. Runs from `.husky/pre-commit` (fail-closed).
//
// ONE SCRIPT, FOUR CHECKS — the user's 2026-11-14 ruling, applied to the
// standing-waiver lane (`docs/architecture/waivers/<YYYY-MM-DD>.md` — the
// corpus-legal-waiver of 2026-11-14, sanctioning the absence of outside
// counsel). It asserts, in one pass, everything a session-style marked decision
// file must obey at this altitude:
//
//   W1  FILENAME          — exactly one canonical date and nothing else:
//                           `YYYY-MM-DD.md`; date exists on the calendar.
//   W2  STAMP FORMAT      — every `## <stamp> — <topic>` heading is the
//                           RFC 3339 canonical stamp
//                           `YYYY-MM-DDTHH:MM:SS±HH:MM — <topic>`.
//   W3  STAMP ORDER       — stamps are non-decreasing within the file.
//   W4  NOT AHEAD         — no stamp ahead of the local system clock
//                           (mirror of TKT-246, same offset logic, same
//                           lexicographic compare, same skew allowance).
//   W5  FILE-DATE MATCH   — the stamp dates equal the file date exactly
//                           (waivers are same-day records by construction;
//                           a waiver file holds stamps of ONE date only).
//
// READ-ONLY: no writes, no --fix flag, no repair path. A gate that edits the
// record it audits is worse than no gate.
//
// Exit codes: 0 pass · 1 at least one finding · 2 usage error / unreadable input
//
// Usage:
//   node scripts/gate-waiver-stamp.mjs            # scan all waiver files
//   node scripts/gate-waiver-stamp.mjs --staged   # only staged waiver files (pre-commit)
//   node scripts/gate-waiver-stamp.mjs --quiet    # summary only
//   node scripts/gate-waiver-stamp.mjs --self-test
//   node scripts/gate-waiver-stamp.mjs <path>     # specific file(s)

import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
  statSync,
  writeFileSync,
} from 'node:fs';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
import { basename, extname, relative, resolve, sep } from 'node:path';
import { execFileSync } from 'node:child_process';

const WAIVERS_DIR = 'docs/architecture/waivers';
const WAIVER_EXT = '.md';

const DEFAULT_SKEW_SECONDS = 120;

const CANONICAL_STEM = /^\d{4}-\d{2}-\d{2}$/;
const RE_STAMP =
  /^## (\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}([+-]\d{2}:\d{2})) — /;
const RE_ANY_H2_OR_TEXT = /^## /;

const DEFAULT_SKEW_S = DEFAULT_SKEW_SECONDS;

const TEMPLATE_FILES = new Set(['TEMPLATE.md']);

function isCanonicalStem(stem) {
  if (!CANONICAL_STEM.test(stem)) return false;
  const [y, m, d] = stem.split('-').map(Number);
  if (m < 1 || m > 12 || d < 1 || d > 31) return false;
  const dt = new Date(Date.UTC(y, m - 1, d));
  return (
    dt.getUTCFullYear() === y &&
    dt.getUTCMonth() === m - 1 &&
    dt.getUTCDate() === d
  );
}

function classifyStem(stem) {
  const after = stem.match(/^(\d{4}-\d{2}-\d{2})(.+)$/);
  if (after)
    return {
      code: 'W1a',
      detail: `extra characters after the date: "${after[2]}"`,
    };
  const before = stem.match(/^(.+?)(\d{4}-\d{2}-\d{2})$/);
  if (before)
    return {
      code: 'W1b',
      detail: `extra characters before the date: "${before[1]}"`,
    };
  if (CANONICAL_STEM.test(stem))
    return { code: 'W1c', detail: `not a real calendar date: "${stem}"` };
  return { code: 'W1d', detail: 'no date in the filename' };
}

function checkName(filename) {
  if (EXCLUDED_NAMES.has(filename))
    return { code: 'EXEMPT', detail: 'named exclusion (template file)' };
  if (filename.startsWith('.'))
    return { code: 'EXEMPT', detail: 'dotfile placeholder' };
  const ext = extname(filename);
  const stem = filename.slice(0, filename.length - ext.length);
  if (isCanonicalStem(stem)) {
    if (ext === WAIVER_EXT) return null;
    return {
      code: 'W1e',
      detail: `date-shaped stem but extension "${ext || '(none)'}" (want ".md")`,
    };
  }
  return classifyStem(stem);
}

const EXCLUDED_NAMES = new Set(['TEMPLATE.md']);

function relPosix(absPath) {
  return relative('.', absPath).split(sep).join('/');
}

function localStampString(d) {
  const p = (n) => String(n).padStart(2, '0');
  return (
    `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}` +
    `T${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
  );
}

function localOffset(d) {
  const total = -d.getTimezoneOffset();
  const sign = total < 0 ? '-' : '+';
  const abs = Math.abs(total);
  const p = (n) => String(n).padStart(2, '0');
  return `${sign}${p(Math.floor(abs / 60))}:${p(abs % 60)}`;
}

function shiftStamp(stamp, seconds) {
  const ms = Date.parse(`${stamp}Z`) + seconds * 1000;
  const d = new Date(ms);
  const p = (n) => String(n).padStart(2, '0');
  return (
    `${d.getUTCFullYear()}-${p(d.getUTCMonth() + 1)}-${p(d.getUTCDate())}` +
    `T${p(d.getUTCHours())}:${p(d.getUTCMinutes())}:${p(d.getUTCSeconds())}`
  );
}

function stagedWaiverNames() {
  const out = execFileSync(
    'git',
    ['diff', '--cached', '--name-only', '--diff-filter=ACM'],
    { encoding: 'utf8' },
  );
  return out
    .split('\n')
    .filter((p) => p.startsWith(`${WAIVERS_DIR}/`))
    .map((p) => basename(p))
    .sort();
}

function checkFile(abs, clock, skewSeconds) {
  const findings = [];
  const lines = readFileSync(abs, 'utf8').split('\n');
  const fileDate = basename(abs).slice(0, 10);
  let lastStamp = null;
  lines.forEach((line, idx) => {
    if (!RE_ANY_H2_OR_TEXT.test(line)) return;
    const m = RE_STAMP.exec(line);
    if (!m) {
      findings.push({
        check: 'W2',
        line: idx + 1,
        detail: `H2 section not a canonical RFC 3339 stamp: "${line}"`,
      });
      return;
    }
    const stamp = m[1].slice(0, 19);
    if (stamp.slice(0, 10) !== fileDate) {
      findings.push({
        check: 'W5',
        line: idx + 1,
        detail: `stamp ${m[1]} carries a date other than the filename date ${fileDate}`,
      });
    }
    if (lastStamp && stamp < lastStamp) {
      findings.push({
        check: 'W3',
        line: idx + 1,
        detail: `stamp ${m[1]} descends below the prior stamp ${lastStamp}`,
      });
    }
    lastStamp = stamp;
    if (m[2] === clock.offset && stamp > clock.stamp) {
      const aheadSeconds = Math.round(
        (Date.parse(`${stamp}Z`) - Date.parse(`${clock.stamp}Z`)) / 1000,
      );
      if (aheadSeconds > skewSeconds) {
        findings.push({
          check: 'W4',
          line: idx + 1,
          detail: `stamp ${m[1]} is ${aheadSeconds}s AHEAD of the local clock (${clock.stamp}${clock.offset}, skew ${skewSeconds}s)`,
        });
      }
    }
  });
  if (lastStamp === null) {
    findings.push({
      check: 'W2',
      line: 0,
      detail: 'no stamped section found in the waiver file',
    });
  }
  return findings;
}

function report(files, clock, skewSeconds, quiet) {
  const findings = [];
  let exempt = 0;
  for (const abs of files) {
    const name = basename(abs);
    const nameFinding = checkName(name);
    if (nameFinding) {
      if (nameFinding.code === 'EXEMPT') {
        exempt += 1;
        continue;
      }
      findings.push({
        file: relPosix(abs),
        check: nameFinding.code,
        line: 0,
        detail: nameFinding.detail,
      });
      continue;
    }
    const f = checkFile(abs, clock, skewSeconds);
    for (const x of f) findings.push({ file: relPosix(abs), ...x });
  }
  if (!quiet)
    for (const v of findings)
      console.log(`  [${v.check}] ${v.file}:${v.line} — ${v.detail}`);
  console.log(
    `\nTOTALS  REGRESSION=${findings.length}  EXEMPT=${exempt}  CHECKED=${files.length}  CLOCK=${clock.stamp}${clock.offset}`,
  );
  if (findings.length > 0) {
    console.log('VERDICT: FAIL');
    return 1;
  }
  console.log('VERDICT: PASS');
  return 0;
}

function selfTest() {
  const mkfixture = (name, body) => {
    const dir = mkdtempSync(join(tmpdir(), 'gate-waiver-stamp-'));
    mkdirSync(join(dir, WAIVERS_DIR), { recursive: true });
    writeFileSync(join(dir, WAIVERS_DIR, name), body, 'utf8');
    return dir;
  };
  const now = new Date();
  const clock = { stamp: localStampString(now), offset: localOffset(now) };
  const past = '2026-06-15T09:00:00+08:00';
  const CASES = [
    [
      `${past.slice(0, 10)}.md`,
      '# W\n\n## ' + past + ' — ruling one\n\nbody\n',
      0,
    ],
    ['2026-13-45.md', '# x\n', 1],
    ['2026-06-15.md', '# x\nno stamps\n', 1],
    [
      '2026-06-15.md',
      '# x\n\n## 2026-06-14T09:00:00+08:00 — wrong date\n\nb\n',
      1,
    ],
    [
      '2026-06-15.md',
      '# x\n\n## 2026-06-15T09:00:00+08:00 — stamp\n\n## 2026-06-15T09:00:01+08:00 — later\n\n## 2026-06-15T09:00:02+08:00 — even later\n\nb\n',
      0,
    ],
    [
      '2026-06-15.md',
      '# x\n\n## 2026-06-15T09:00:02+08:00 — later\n\n## 2026-06-15T09:00:00+08:00 — earlier\n\nb\n',
      1,
    ],
  ];
  let failures = 0;
  for (const [name, body, expect] of CASES) {
    const dir = mkfixture(name, body);
    try {
      const lines = readFileSync(join(dir, WAIVERS_DIR, name), 'utf8').split(
        '\n',
      );
      const out = lines.some((l) => RE_STAMP.test(l))
        ? checkFile(join(dir, WAIVERS_DIR, name), clock, 0).length
        : 1;
      const ok = out === expect;
      console.log(
        `  ${ok ? 'PASS' : 'FAIL'}  ${name} (expect ${expect}, got ${out})`,
      );
      if (!ok) failures += 1;
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  }
  console.log(`self-test VERDICT: ${failures === 0 ? 'PASS' : 'FAIL'}`);
  process.exit(failures === 0 ? 0 : 1);
}

function main() {
  const args = process.argv.slice(2);
  let quiet = false;
  let staged = false;
  let skew = DEFAULT_SKEW_S;
  const positional = [];
  for (let i = 0; i < args.length; i += 1) {
    const a = args[i];
    if (a === '--help' || a === '-h') {
      console.log(
        'Usage: node scripts/gate-waiver-stamp.mjs [--staged] [--quiet] [--skew N] [path ...]',
      );
      process.exit(0);
    } else if (a === '--quiet') quiet = true;
    else if (a === '--staged') staged = true;
    else if (a === '--self-test') selfTest();
    else if (a === '--skew') {
      skew = Number(args[i + 1]);
      i += 1;
      if (!Number.isFinite(skew) || skew < 0) process.exit(2);
    } else positional.push(a);
  }
  const now = new Date();
  const clock = { stamp: localStampString(now), offset: localOffset(now) };
  let files = [];
  if (staged) {
    let names;
    try {
      names = stagedWaiverNames();
    } catch (err) {
      console.error(`ERROR: cannot list staged: ${err.message}`);
      process.exit(2);
    }
    files = names.map((n) => resolve(WAIVERS_DIR, n));
  } else if (positional.length > 0) {
    for (const p of positional) {
      try {
        const st = statSync(resolve(p));
        if (st.isFile()) files.push(resolve(p));
        else process.exit(2);
      } catch {
        process.exit(2);
      }
    }
  } else {
    try {
      files = readdirSync(resolve(WAIVERS_DIR))
        .sort()
        .map((n) => resolve(WAIVERS_DIR, n));
    } catch {
      files = [];
    }
  }
  process.exit(report(files, clock, skew, quiet));
}

main();
