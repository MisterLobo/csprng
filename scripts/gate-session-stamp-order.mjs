#!/usr/bin/env node
// gate-session-stamp-order.mjs — asserts session-log section stamps are in
// chronological order within each session file.
//
// Usage:
//   node scripts/gate-session-stamp-order.mjs              # check all session files
//   node scripts/gate-session-stamp-order.mjs <file.md>    # check specific file(s)
//
// Exit codes:
//   0  all stamps in non-decreasing order
//   1  at least one out-of-order stamp found
//   2  usage error or unreadable input
//
// This script is READ-ONLY. It never writes, edits, or normalises any file.
// It is designed to be run by any agent BEFORE appending a new section to a
// session log, as a pre-append sanity check.
//
// Stamp format:  ## YYYY-MM-DDTHH:MM:SS±HH:MM — <agent>: <topic>
// The regex matches the RFC 3339 local timestamp at the start of an H2 heading.

import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, extname, resolve } from 'node:path';

const SESSIONS_DIR = resolve('docs/sessions');

// ── helpers ──────────────────────────────────────────────────────────────────

function extractStamps(text) {
  const stamps = [];
  const lines = text.split('\n');
  for (let i = 0; i < lines.length; i++) {
    const m = lines[i].match(
      /^## (\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}[+-]\d{2}:\d{2}) — /,
    );
    if (m) {
      const ts = Date.parse(m[1]);
      if (!Number.isNaN(ts)) {
        stamps.push({ line: i + 1, raw: m[1], ts });
      }
    }
  }
  return stamps;
}

function checkFile(filePath) {
  const text = readFileSync(filePath, 'utf8');
  const stamps = extractStamps(text);
  const violations = [];

  for (let i = 1; i < stamps.length; i++) {
    if (stamps[i].ts < stamps[i - 1].ts) {
      violations.push({
        line: stamps[i].line,
        raw: stamps[i].raw,
        ts: stamps[i].ts,
        prevLine: stamps[i - 1].line,
        prevRaw: stamps[i - 1].raw,
        prevTs: stamps[i - 1].ts,
      });
    }
  }

  return { stamps, violations };
}

function listSessionFiles(dir) {
  return readdirSync(dir)
    .filter((f) => extname(f) === '.md')
    .sort()
    .map((f) => join(dir, f));
}

// ── main ─────────────────────────────────────────────────────────────────────

function main() {
  const args = process.argv.slice(2);
  let filesToCheck = [];

  if (args.length === 0) {
    // Default: all session files
    try {
      filesToCheck = listSessionFiles(SESSIONS_DIR);
    } catch (err) {
      console.error(`ERROR: cannot read ${SESSIONS_DIR}: ${err.message}`);
      process.exit(2);
    }
  } else {
    // Specific files
    for (const arg of args) {
      const p = resolve(arg);
      try {
        const st = statSync(p);
        if (!st.isFile()) {
          console.error(`ERROR: not a file: ${p}`);
          process.exit(2);
        }
        filesToCheck.push(p);
      } catch (err) {
        console.error(`ERROR: cannot read ${p}: ${err.message}`);
        process.exit(2);
      }
    }
  }

  if (filesToCheck.length === 0) {
    console.log('No session files found.');
    process.exit(0);
  }

  let totalViolations = 0;
  let totalStamps = 0;

  for (const file of filesToCheck) {
    const { stamps, violations } = checkFile(file);
    totalStamps += stamps.length;

    if (violations.length > 0) {
      totalViolations += violations.length;
      const rel = file.replace(resolve('.') + '/', '');
      console.log(
        `\nFAIL  ${rel}  (${stamps.length} stamps, ${violations.length} violation(s))`,
      );
      for (const v of violations) {
        console.log(
          `  line ${v.line}: ${v.raw}  <  line ${v.prevLine}: ${v.prevRaw}  ` +
            `(backdated by ${Math.round((v.prevTs - v.ts) / 1000)}s)`,
        );
      }
    } else {
      const rel = file.replace(resolve('.') + '/', '');
      console.log(`PASS  ${rel}  (${stamps.length} stamps, ordered)`);
    }
  }

  console.log(
    `\nTOTAL: ${totalStamps} stamps across ${filesToCheck.length} file(s), ${totalViolations} violation(s)`,
  );

  if (totalViolations > 0) {
    console.log(
      'VERDICT: FAIL — session stamps are NOT in chronological order.',
    );
    process.exit(1);
  } else {
    console.log(
      'VERDICT: PASS — all session stamps are in chronological order.',
    );
    process.exit(0);
  }
}

main();
