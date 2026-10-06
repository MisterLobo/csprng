#!/usr/bin/env node
// gate-decision-log-table.mjs — focused read-only gate for decision-log
// table structure (D1 continuity, D2 cell count, D3 row order).
// Source of truth for the rules: scripts/gate-doc-integrity.mjs (TKT-217).

import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { basename, dirname, resolve, join, relative, sep } from 'node:path';
import { fileURLToPath } from 'node:url';

const HERE = dirname(fileURLToPath(import.meta.url));
const ROOT = resolve(HERE, '..');

const RE_DECISION_LOG_HEADING = /^#{2,4}[ \t]+decision log\b/i;
const RE_H2 = /^##\s+/;
const RE_ANY_STAMP =
  /^## (\d{4}-\d{2}-\d{2})T(\d{2}:\d{2}:\d{2})([+-]\d{2}:?\d{2})/;
const RE_DATE_TOKEN = /\b(\d{4}-\d{2}-\d{2})\b/;
const RE_SEPARATOR_ROW = /^\|(?:\s*:?-+:?\s*\|)+$/;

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

function isSeparatorRow(row) {
  return RE_SEPARATOR_ROW.test(row.trim());
}
function isPipeRow(line) {
  return line.trim().startsWith('|');
}
function readLines(path) {
  return readFileSync(path, 'utf8').split('\n');
}

function decisionLogSection(lines) {
  const start = lines.findIndex((l) => RE_DECISION_LOG_HEADING.test(l));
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

function isTableStart(block) {
  if (block.rows.length < 2) return false;
  const head = splitRow(block.rows[0].text).length;
  return (
    isSeparatorRow(block.rows[1].text) &&
    splitRow(block.rows[1].text).length === head
  );
}

function blockDate(block) {
  for (const r of block.rows) {
    const m = RE_DATE_TOKEN.exec(r.text);
    if (m) return m[1];
  }
  return null;
}

function classifyByDate(dateStr) {
  const GATE_ADOPTED_FROM = '2026-10-05';
  if (!dateStr) return 'UNDATED';
  return dateStr < GATE_ADOPTED_FROM ? 'HISTORICAL-DISCLOSED' : 'REGRESSION';
}

const findings = [];
function addFinding(check, file, line, cls, detail) {
  findings.push({ check, file, line, cls, detail });
}

function run() {
  const ticketsDir = resolve(ROOT, 'docs', 'tickets');
  if (!existsSync(ticketsDir)) {
    console.error('error: docs/tickets/ not found');
    process.exit(2);
  }
  const files = readdirSync(ticketsDir)
    .filter((f) => /^TKT-.*\.md$/.test(f))
    .map((f) => resolve(ticketsDir, f));

  for (const abs of files) {
    const all = readLines(abs);
    const section = decisionLogSection(all);
    const relFile = relative(ROOT, abs).split(sep).join('/');
    if (!section) {
      // No decision log section — not a table-structure failure;
      // this is L5/C10 in the full gate, out of scope for this focused gate.
      continue;
    }
    const blocks = pipeBlocks(section.lines, section.start + 1);
    if (blocks.length === 0) continue;

    let headerCells = null;
    let headerLine = 0;
    let splitReported = false;
    let prevRowDate = null;
    let skipRows = 0;

    blocks.forEach((block, bi) => {
      if (isTableStart(block)) {
        skipRows = 2;
        headerCells = splitRow(block.rows[0].text).length;
        headerLine = block.firstLineNo;
        splitReported = false;
        prevRowDate = null;
      } else if (bi === 0) {
        skipRows = 1;
        addFinding(
          'D1',
          relFile,
          block.firstLineNo,
          'REGRESSION',
          'pipe rows with no valid header+separator pair',
        );
        headerCells = splitRow(block.rows[0].text).length;
        headerLine = block.firstLineNo;
        splitReported = false;
        prevRowDate = null;
      } else {
        const from = blocks[bi - 1].firstLineNo + blocks[bi - 1].rows.length;
        const to = block.firstLineNo;
        let intervening = 0;
        for (let ln = from; ln < to; ln += 1) {
          const text = all[ln - 1] ?? '';
          if (text.trim() !== '' && !isPipeRow(text)) intervening += 1;
        }
        if (intervening === 0 && headerCells !== null) {
          if (!splitReported) {
            addFinding(
              'D1',
              relFile,
              block.firstLineNo,
              'REGRESSION',
              'decision-log table split by a blank line',
            );
            splitReported = true;
          }
          skipRows = 0;
          prevRowDate = null;
        } else {
          skipRows = 1;
          addFinding(
            'D1',
            relFile,
            block.firstLineNo,
            'REGRESSION',
            'pipe block with no header+separator pair and prose between it',
          );
          headerCells = splitRow(block.rows[0].text).length;
          headerLine = block.firstLineNo;
          splitReported = false;
          prevRowDate = null;
        }
      }

      for (const row of block.rows.slice(skipRows)) {
        if (isSeparatorRow(row.text)) continue;
        const n = splitRow(row.text).length;
        if (headerCells !== null && n !== headerCells) {
          const d = rowDate(row);
          addFinding(
            'D2',
            relFile,
            row.lineNo,
            classifyByDate(d),
            `malformed row: ${n} cells vs ${headerCells} in header (line ${headerLine})`,
          );
        }
        const d = rowDate(row);
        if (d && prevRowDate && d < prevRowDate) {
          const anchor = d > prevRowDate ? d : prevRowDate;
          addFinding(
            'D3',
            relFile,
            row.lineNo,
            classifyByDate(anchor),
            `decision row dated ${d} follows row dated ${prevRowDate}`,
          );
        }
        if (d) prevRowDate = d;
      }
    });
  }

  const regressions = findings.filter((f) => f.cls === 'REGRESSION');
  console.log(
    `Decision-log table gate — ${findings.length} finding(s), ` +
      `${regressions.length} REGRESSION`,
  );
  for (const f of findings) {
    console.log(`  [${f.check}] ${f.file}:${f.line} [${f.cls}] — ${f.detail}`);
  }
  if (regressions.length > 0) {
    console.log('VERDICT: FAIL');
    process.exit(1);
  }
  console.log('VERDICT: PASS — decision-log table structure intact');
  process.exit(0);
}

function rowDate(row) {
  const m = RE_DATE_TOKEN.exec(row.text);
  return m ? m[1] : null;
}

run();
