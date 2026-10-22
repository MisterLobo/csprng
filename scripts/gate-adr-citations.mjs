#!/usr/bin/env node
// gate-adr-citations.mjs — the CLAIM-CHECKING half of the ADR review rubric.
//
// WHY THIS SCRIPT EXISTS (cited, not restated)
//   `docs/adr/README.md` → "The review rubric and the round cap (binding,
//   user directive 2026-10-22)" says, of a review round:
//
//     "A round dominated by `PROPAGATE`/`MECHANIC`/`STALE` is a signal that
//      the propagation is MANUAL. Fixing it by hand and resubmitting is what
//      turns a 3-round review into a 12-round review: each hand-derived edit
//      creates the next round's findings. Build the check that would have
//      caught it (a script or a gate), run it, and only then resubmit."
//
//   The ADR-022b review loop ran FOUR rounds, and rounds 2-4 were dominated
//   by `MECHANIC` and `STALE`. Every one of those findings was found BY HAND,
//   in a round, by a human reviewer — which is exactly the manual propagation
//   the rubric says to replace with a check. This script IS that check.
//
// WHAT THIS SCRIPT CHECKS — four checks, each serving one rubric class
//
//   C1  CITATION RESOLUTION  (rubric class: `STALE`)
//       Every `file:line` and `file:line-line` citation in an ADR's body must
//       resolve against the tree: the path must exist relative to the repo
//       root and the line number must be within the file's line count (and
//       `n <= m` for a range). A citation that no longer resolves is a STALE
//       WITNESS — the ADR points at something the tree no longer has, and the
//       next reader is sent looking for it. This is the class that caught
//       `apps/gateway/src/auth/auth.module.ts:42-47` and `backends.ts:488-503`
//       (the ADR asserted the tree had no HTTP edge to Core's gRPC surface;
//       it does) and the `file:line` anchors that drifted by a line between
//       commits.
//
//   C2  STATUS CLAIMS  (rubric class: `STALE`)
//       A claim of the form `ADR-0NNN` ... `accepted` / `reviewed` / `draft`
//       must agree with that ADR's own `- **Status:**` line. A false status
//       label is a false witness about the corpus. This is the check that
//       would have caught ADR-022b calling `ADR-022a` "accepted" when
//       ADR-022a's status line reads `reviewed`.
//
//   C3  INTERNAL COUNT CONSISTENCY  (rubric class: `MECHANIC`)
//       Where an ADR's prose asserts the size of its Deferred BUILD set
//       ("SIX BUILDS", "the build set is six"), the claim must be checkable
//       against the `## Deferred` table in the SAME document. The check is
//       deliberately narrow and explicit (see C3 below); where the mapping
//       is ambiguous the gate REPORTS THE AMBIGUITY rather than guessing —
//       a false positive is worse than no check here.
//
//   C4  CROSS-REFERENCE RESOLUTION  (rubric class: `MECHANIC`)
//       Every `Deferred row N` / `row N` citation in the prose must resolve
//       to a row `N` in the ADR's own `## Deferred` table. A dangling row
//       reference is a witness that points at nothing.
//
// WHAT THIS SCRIPT IS NOT — the GRADED half of the rubric is never a finding
//   The rubric's GRADED criteria (is the decision right? is the context
//   grounded? are the alternatives well judged? — the `A+ … F` scale with a
//   `B-` floor) are REVIEW VERDICTS and are never gate findings. A regex
//   cannot judge sufficiency; a gate that guesses teaches lanes to reach for
//   `--no-verify`. This script only judges what a regex CAN judge: whether a
//   claim about the tree, the corpus or the document's own table still holds.
//   A green run of this gate is NOT an ACCEPT — it is the floor under one.
//
// READ-ONLY
//   The gate never writes to `docs/`, to the tree, the index, HEAD or any
//   ref. It only reads. Its `--selftest` writes its OWN fixtures under the
//   OS temp dir and removes them when it ends; it never reads this
//   repository's ADRs, because a self-test that reads the real corpus
//   proves nothing and lets a lane make the gate green by authoring an ADR.
//
// EXIT-CODE CONTRACT
//   0  no finding of any class
//   1  at least one finding of any class
//   2  usage error (bad flag, missing path)
//
// FINDING CLASSES
//   Every finding is classified exactly one of two ways, and the split is
//   about FIXABILITY, not about severity:
//     REGRESSION           — the finding is in a LIVE section of the ADR and
//                            the owner can fix it in place.
//     HISTORICAL-DISCLOSED — the finding is inside an append-only section
//                            (`## Decision log`, `## Review record`), which
//                            the ADR's own rules forbid rewriting. It is
//                            reported, never rewritten, and never a target
//                            of a fix — the same treatment the
//                            documentation-integrity gate gives it.
//
// USAGE
//   node scripts/gate-adr-citations.mjs                 # every ADR in docs/adr/
//   node scripts/gate-adr-citations.mjs --adr <path>    # one ADR
//   node scripts/gate-adr-citations.mjs --quiet          # totals + verdict only
//   node scripts/gate-adr-citations.mjs --selftest       # the pinned cases
//   node scripts/gate-adr-citations.mjs --help
//
// NOT WIRED INTO `.husky/` (yet)
//   The hook wiring is deliberately NOT done here: `.husky/pre-commit` and
//   `.husky/commit-msg` carry another lane's uncommitted changes, and touching
//   them is out of this script's slice. Follow-up: wire this gate into the
//   ADR-touching path once the ADR lane's own findings are cleared.
//
// MEASURED AGAINST THE WORKING TREE
//   The path and line-count checks read the WORKING TREE, because that is
//   what a reader of the ADR sees. A citation can therefore pass here and
//   fail at HEAD (or the reverse) while other lanes have files in flight.
//   The finding text says which path was resolved, so the drift is visible.

import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { tmpdir } from 'node:os';
import { fileURLToPath } from 'node:url';

const HERE = fileURLToPath(new URL('.', import.meta.url));

/** Exit codes. See the EXIT-CODE CONTRACT above. */
const EXIT_OK = 0;
const EXIT_FINDING = 1;
const EXIT_USAGE = 2;

/** The status vocabulary the rubric and the ADR template use. */
const STATUS_VOCAB = ['accepted', 'reviewed', 'draft'];

/** Number words, for the count check. Digits are handled separately. */
const NUMBER_WORDS = {
  one: 1,
  two: 2,
  three: 3,
  four: 4,
  five: 5,
  six: 6,
  seven: 7,
  eight: 8,
  nine: 9,
  ten: 10,
  eleven: 11,
  twelve: 12,
  thirteen: 13,
  fourteen: 14,
  fifteen: 15,
  sixteen: 16,
  seventeen: 17,
  eighteen: 18,
  nineteen: 19,
  twenty: 20,
};

const NUMBER_WORD_ALT = Object.keys(NUMBER_WORDS).join('|');

/** Directories excluded from the file index (build output, not source). */
const INDEX_EXCLUDED_DIRS = new Set([
  '.git',
  '.next',
  '.turbo',
  '.cache',
  '__pycache__',
  'bin',
  'build',
  'coverage',
  'dist',
  'node_modules',
  'target',
  'tmp',
  'vendor',
]);

// ---------------------------------------------------------------------------
// context — the tree the checks read
// ---------------------------------------------------------------------------

/**
 * The file index: every source file in the tree, keyed by its repo-relative
 * path. It backs the C1 suffix resolution — a citation that names a path
 * relative to some subdirectory (`internal/authz/mint.go:54`) is resolved by
 * matching the tail of the tree, and ONLY when the match is unique. A unique
 * match is a resolved citation; no match is a missing file; several matches
 * are reported as ambiguous rather than guessed.
 */
function buildFileIndex(root) {
  const index = new Set();
  const walk = (dir) => {
    let entries;
    try {
      entries = fs.readdirSync(dir, { withFileTypes: true });
    } catch {
      return;
    }
    for (const e of entries) {
      if (e.name.startsWith('.') && e.name !== '.husky') {
        if (e.isDirectory()) continue;
      }
      if (e.isDirectory()) {
        if (INDEX_EXCLUDED_DIRS.has(e.name)) continue;
        walk(path.join(dir, e.name));
      } else if (e.isFile()) {
        index.add(
          path.relative(root, path.join(dir, e.name)).split(path.sep).join('/'),
        );
      }
    }
  };
  walk(root);
  return index;
}

/**
 * The context the checks run against. `root` is the repository root for a
 * real run and a throwaway temp directory for the self-test — the SAME code
 * path serves both, so the self-test proves the shipped behaviour.
 */
function makeContext(root) {
  const adrDir = path.join(root, 'docs', 'adr');
  let adrFiles = [];
  try {
    adrFiles = fs
      .readdirSync(adrDir)
      .filter((f) => /^ADR-.*\.md$/.test(f))
      .sort();
  } catch {
    adrFiles = [];
  }
  return { root, adrDir, adrFiles, index: buildFileIndex(root) };
}

/** Resolve a repo-relative path, refusing anything that escapes the root. */
function resolveInRoot(root, rel) {
  const abs = path.resolve(root, rel);
  const rootAbs = path.resolve(root);
  if (abs !== rootAbs && !abs.startsWith(rootAbs + path.sep)) return null;
  return abs;
}

/** The number of lines in a file (a trailing newline does not add a line). */
function lineCount(abs) {
  const text = fs.readFileSync(abs, 'utf8');
  if (text === '') return 0;
  const parts = text.split('\n');
  return text.endsWith('\n') ? parts.length - 1 : parts.length;
}

/** The ADR id (`ADR-022b`) of an ADR file name, or null. */
function adrIdOf(fileName) {
  const m = /^ADR-\d+[a-z]?/.exec(fileName);
  return m ? m[0] : null;
}

// ---------------------------------------------------------------------------
// document model
// ---------------------------------------------------------------------------

/** Is this heading an append-only history section? */
function isHistorySection(section) {
  return /^(decision log|review record)/i.test(section.trim());
}

/**
 * The document split into blocks. A block is a blank-line-separated chunk,
 * further split at list-item and table-row boundaries, because a markdown
 * list is not one paragraph and a claim in one bullet is not a claim in the
 * next. Each block carries its starting line and its section heading.
 */
function blocksOf(text) {
  const lines = text.split('\n');
  const blocks = [];
  let section = '(preamble)';
  let buf = [];
  let bufStart = 1;
  const flush = () => {
    if (buf.length) {
      blocks.push({
        startLine: bufStart,
        section,
        text: buf.join('\n'),
        isTable: /^\s*\|/.test(buf[0]),
      });
      buf = [];
    }
  };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    const heading = /^#{2,4}\s+(.*)$/.exec(line);
    if (heading) {
      flush();
      section = heading[1].trim();
      bufStart = i + 2;
      buf.push(line);
      continue;
    }
    if (line.trim() === '') {
      flush();
      bufStart = i + 2;
      continue;
    }
    const startsItem = /^\s*([-*+]\s|\d+[.)]\s|\|)/.test(line);
    const prevWasRow = buf.length ? /^\s*\|/.test(buf[buf.length - 1]) : false;
    if (startsItem && buf.length && !prevWasRow) {
      flush();
      bufStart = i + 1;
    }
    buf.push(line);
  }
  flush();
  return blocks;
}

/**
 * Every line of a document with the section heading it belongs to. The
 * per-line scope is deliberate: a claim is a claim about what one line says,
 * and a table's rows are separate statements — a row that calls a set of
 * ADRs "accepted" does not thereby claim that every ADR named in another
 * row of the same table is accepted.
 */
function linesWithSections(text) {
  const lines = text.split('\n');
  const out = [];
  let section = '(preamble)';
  lines.forEach((line, i) => {
    const heading = /^#{2,4}\s+(.*)$/.exec(line);
    if (heading) section = heading[1].trim();
    out.push({ line: i + 1, section, text: line });
  });
  return out;
}

/** The line number of a character offset inside a block. */
function lineOfOffset(block, offset) {
  return block.startLine + block.text.slice(0, offset).split('\n').length - 1;
}

/** Split a markdown table row into cells, escape-aware (`\|` is a literal). */
function splitTableCells(line) {
  const trimmed = line.trim();
  const body = trimmed.startsWith('|') ? trimmed.slice(1) : trimmed;
  const inner = body.endsWith('|') ? body.slice(0, -1) : body;
  const cells = [];
  let cur = '';
  for (let i = 0; i < inner.length; i += 1) {
    const ch = inner[i];
    if (ch === '\\' && inner[i + 1] === '|') {
      cur += '|';
      i += 1;
      continue;
    }
    if (ch === '|') {
      cells.push(cur);
      cur = '';
      continue;
    }
    cur += ch;
  }
  cells.push(cur);
  return cells.map((c) => c.trim());
}

/**
 * The ADR's `## Deferred` table, as {header, rows:[{n, item, line}]}.
 * Returns null when the ADR has no Deferred table.
 */
function deferredTable(text) {
  const lines = text.split('\n');
  let start = -1;
  let section = '';
  for (let i = 0; i < lines.length; i++) {
    const h = /^#{2,4}\s+(.*)$/.exec(lines[i]);
    if (h && /^deferred\b/i.test(h[1].trim())) {
      start = i;
      section = h[1].trim();
      break;
    }
  }
  if (start === -1) return null;
  const rows = [];
  let header = null;
  for (let i = start + 1; i < lines.length; i++) {
    if (/^#{2,4}\s/.test(lines[i])) break;
    const line = lines[i];
    if (!/^\s*\|/.test(line)) continue;
    const cells = splitTableCells(line);
    if (cells.every((c) => /^:?-{2,}:?$/.test(c))) continue;
    if (!header) {
      header = cells;
      continue;
    }
    const n = Number(cells[0]);
    if (!Number.isInteger(n)) continue;
    rows.push({ n, item: cells[1] ?? '', line: i + 1 });
  }
  return { header, rows, section };
}

/**
 * How a Deferred row declares itself. Three outcomes, and the third is the
 * honest one:
 *   BUILD     — the row's own title declares a build;
 *   NOT       — the row's own cell declares it is NOT a build ("NOT
 *               REQUIRED", "a DECISION, not a build", ...);
 *   UNDECIDED — the row does not say. A count claim against the table cannot
 *               be checked while rows are undecided, and the gate says so
 *               rather than counting the undecided rows either way.
 */
function classifyDeferredRow(item) {
  const titleMatch = /^\*\*([^*]+)\*\*/.exec(item.trim());
  const title = titleMatch ? titleMatch[1] : item.trim().slice(0, 160);
  if (/not a build/i.test(item)) return 'NOT';
  if (/NOT REQUIRED/i.test(item)) return 'NOT';
  if (/\bno build\b/i.test(item)) return 'NOT';
  if (/\ba DECISION\b/i.test(item)) return 'NOT';
  if (/\bbuild\b/i.test(title)) return 'BUILD';
  return 'UNDECIDED';
}

// ---------------------------------------------------------------------------
// C1 — citation resolution
// ---------------------------------------------------------------------------

/**
 * A citation is `<path>:<n>` or `<path>:<n>-<m>`. The path part must LOOK
 * like a path (it carries a `/` and its last segment carries an extension),
 * which is what keeps a bare `N:` — a line count, a table index, a year —
 * out of the citation set, and what keeps the shorthand `auth.rs:101` (no
 * directory) out of it too: a bare file name is not a repo-relative path.
 */
const CITATION_RE =
  /(?<![\w.\-/])([A-Za-z0-9_@.[\]-]+(?:\/[A-Za-z0-9_@.[\]-]+)*):(\d+)(?:\s*[-–—]\s*(\d+))?/g;

function extractCitations(text) {
  const out = [];
  for (const m of text.matchAll(CITATION_RE)) {
    let p = m[1];
    // a markdown link's bracket is not part of the path
    p = p.replace(/^\[+/, '').replace(/\]+$/, '');
    if (!p.includes('/')) continue;
    const last = p.split('/').pop();
    if (!/\.[A-Za-z0-9]+$/.test(last)) continue;
    const n = Number(m[2]);
    const to = m[3] === undefined ? null : Number(m[3]);
    out.push({ path: p, n, to, raw: m[0] });
  }
  return out;
}

/**
 * Resolve a cited path against the tree.
 *   {kind:'ok', rel, abs}         — the path resolves to a file
 *   {kind:'missing', rel}         — nothing in the tree matches it
 *   {kind:'ambiguous', rel, hits} — several files match it; not a guess
 */
function resolveCitation(ctx, citedPath, adrRelDir) {
  const rel =
    citedPath.startsWith('../') || citedPath.startsWith('./')
      ? path
          .normalize(path.join(adrRelDir, citedPath))
          .split(path.sep)
          .join('/')
      : citedPath;
  const abs = resolveInRoot(ctx.root, rel);
  if (abs && fs.existsSync(abs) && fs.statSync(abs).isFile()) {
    return { kind: 'ok', rel, abs };
  }
  const hits = [...ctx.index].filter((f) => f.endsWith('/' + citedPath));
  if (hits.length === 1) {
    const hitAbs = resolveInRoot(ctx.root, hits[0]);
    if (hitAbs && fs.existsSync(hitAbs)) {
      return { kind: 'ok', rel: hits[0], abs: hitAbs, viaSuffix: true };
    }
  }
  if (hits.length > 1) return { kind: 'ambiguous', rel, hits };
  return { kind: 'missing', rel };
}

function checkCitations(ctx, adr, findings) {
  const adrRelDir = path.posix.dirname(`docs/adr/${adr.file}`);
  const seen = new Map();
  const lineCounts = new Map();
  for (const { line, section, text } of linesWithSections(adr.text)) {
    for (const c of extractCitations(text)) {
      const resolved = resolveCitation(ctx, c.path, adrRelDir);
      const cls = isHistorySection(section)
        ? 'HISTORICAL-DISCLOSED'
        : 'REGRESSION';

      let kind = null;
      let detail = null;
      if (resolved.kind === 'missing') {
        kind = 'C1-MISSING';
        detail = `the cited path \`${c.path}\` does not exist in the tree (no file matches it)`;
      } else if (resolved.kind === 'ambiguous') {
        kind = 'C1-AMBIGUOUS';
        detail =
          `the cited path \`${c.path}\` matches ${resolved.hits.length} files ` +
          `(${resolved.hits.slice(0, 3).join(', ')}); the citation does not resolve to one`;
      } else {
        if (!lineCounts.has(resolved.abs))
          lineCounts.set(resolved.abs, lineCount(resolved.abs));
        const lc = lineCounts.get(resolved.abs);
        if (c.n === 0) {
          kind = 'C1-OUT-OF-RANGE';
          detail = `\`${c.path}:${c.n}\` — line 0 does not exist`;
        } else if (c.to !== null && c.n > c.to) {
          kind = 'C1-BAD-RANGE';
          detail = `\`${c.path}:${c.n}-${c.to}\` — the range is malformed (the start is after the end)`;
        } else if (c.n > lc || (c.to !== null && c.to > lc)) {
          kind = 'C1-OUT-OF-RANGE';
          detail =
            `\`${c.path}:${c.n}${c.to !== null ? '-' + c.to : ''}\` — the file has ` +
            `${lc} line(s); the cited line is out of range`;
        }
      }
      if (!kind) continue;
      const key = `${kind}|${resolved.rel || c.path}|${c.n}|${c.to}`;
      const prior = seen.get(key);
      if (prior) {
        if (!prior.lines.includes(line)) prior.lines.push(line);
        continue;
      }
      seen.set(key, {
        code: kind,
        cls,
        adr: adr.file,
        line,
        lines: [line],
        section,
        detail: `${detail}${resolved.viaSuffix ? ` (resolved by suffix to \`${resolved.rel}\`)` : ''}`,
      });
    }
  }
  for (const f of seen.values()) findings.push(f);
}

// ---------------------------------------------------------------------------
// C2 — status claims
// ---------------------------------------------------------------------------

/**
 * The claim shapes. Each is deliberately narrow: a status word must sit in a
 * CLAIM POSITION relative to the identifier, or the match is not a status
 * claim at all.
 *
 *   P1  possessive   — `ADR-037`'s accepted decision
 *   P2  status key   — `ADR-037` (Status `accepted`)
 *   P3  copula       — `ADR-037` is `accepted`
 *   P4  bare         — `ADR-037` `accepted` (2026-10-22) — MET
 */
const CLAIM_PATTERNS = [
  { kind: 'possessive', re: /^\W{0,3}s\W{0,8}(accepted|reviewed|draft)\b/i },
  {
    kind: 'status-kw',
    re: /^([^.\n]{0,30}?)\bstatus\b([^.\n]{0,12})(accepted|reviewed|draft)\b/i,
  },
  {
    kind: 'copula',
    re: /^\W{0,6}(?:is|was|remains|became|are|were)\W{0,8}(accepted|reviewed|draft)\b/i,
  },
  { kind: 'bare', re: /^\W{0,8}(accepted|reviewed|draft)\b/i },
];

function matchStatusClaim(after) {
  for (const { kind, re } of CLAIM_PATTERNS) {
    const m = re.exec(after);
    if (!m) continue;
    const claimed = m[m.length - 1].toLowerCase();
    if (!STATUS_VOCAB.includes(claimed)) continue;
    const gap = after.slice(0, m.index + m[0].length - claimed.length);
    return {
      claimed,
      kind,
      gap,
      tail: after.slice(m.index + m[0].length, m.index + m[0].length + 24),
    };
  }
  return null;
}

/**
 * A status claim whose surroundings name a TICKET's priority or id is a
 * claim about the ticket, not about the ADR: "`ADR-037` (Status `draft`, P4)"
 * describes the ticket that follows it, and the ADR it names is the ticket's
 * PARENT. Those are skipped — the check judges ADR status claims only.
 */
function isTicketStatusClaim(claim) {
  const around = `${claim.gap}${claim.tail}`;
  if (/\bP\d{1,2}\b/.test(around)) return true;
  if (/TKT-\d/.test(around)) return true;
  return false;
}

function checkStatusClaims(adr, statuses, findings) {
  const selfId = adrIdOf(adr.file);
  const found = new Map();

  const record = (id, claimed, kind, line, section) => {
    if (selfId && id === selfId) return; // a draft's own future status is not a claim
    const target = statuses.get(id);
    if (!target) return;
    if (!target.status) return;
    if (target.status === claimed) return;
    const cls = isHistorySection(section)
      ? 'HISTORICAL-DISCLOSED'
      : 'REGRESSION';
    const how =
      kind === 'collective'
        ? `the passage calls a SET of ADRs **${claimed}**, and it names \`${id}\``
        : `the ADR calls \`${id}\` **${claimed}**`;
    const detail = `${how}, but \`${target.file}\` reads - **Status:** ${target.status}`;
    // One finding per defect: the same false witness reached through two
    // claim shapes is ONE finding, with every line it appears on.
    const key = `${id}|${claimed}|${cls}|${detail}`;
    const prior = found.get(key);
    if (prior) {
      if (!prior.lines.includes(line)) prior.lines.push(line);
      return;
    }
    found.set(key, {
      code: 'C2-STATUS',
      cls,
      adr: adr.file,
      line,
      lines: [line],
      section,
      detail,
    });
  };

  for (const { line, section, text } of linesWithSections(adr.text)) {
    // adjacency claims: an identifier followed by a status word
    for (const m of text.matchAll(/ADR-\d{3}[a-z]?/g)) {
      const id = m[0];
      const after = text.slice(m.index + id.length, m.index + id.length + 60);
      const claim = matchStatusClaim(after);
      if (!claim) continue;
      if (isTicketStatusClaim(claim)) continue;
      record(id, claim.claimed, claim.kind, line, section);
    }
    // collective claims: "<status> ADRs" names a SET of ADRs, so every ADR
    // the same line names is claimed to carry that status.
    for (const m of text.matchAll(/\b(accepted|reviewed|draft)\s+ADRs?\b/gi)) {
      const claimed = m[1].toLowerCase();
      for (const idm of text.matchAll(/ADR-\d{3}[a-z]?/g)) {
        record(idm[0], claimed, 'collective', line, section);
      }
    }
  }
  for (const f of found.values()) findings.push(f);
}

// ---------------------------------------------------------------------------
// C3 — internal count consistency
// ---------------------------------------------------------------------------

/** A prose count of builds: `SIX BUILDS`, `six builds`, `2 build`. */
const COUNT_RE = new RegExp(
  `\\b(${NUMBER_WORD_ALT}|\\d{1,2})\\s+builds?\\b`,
  'gi',
);

/** The set-size reference that ties a count claim to the Deferred table. */
const SET_RE =
  /build set|set of\b[^.]{0,60}\bbuilds?\b|deferred build|each a deferred row|each deferred row|each a Deferred row/i;

/** A negation right after the claim means the count is of EXCLUDED items. */
const NEGATION_RE =
  /\b(?:are|is|were|was)\s+not\b|\bnot\b|\bexcluded\b|\bamong them\b|\bnot required\b/i;

function checkCounts(adr, findings) {
  const table = deferredTable(adr.text);
  if (!table || !table.rows.length) return;
  const blocks = blocksOf(adr.text).filter((b) => !b.isTable);
  const declared = table.rows.map((r) => ({
    n: r.n,
    cls: classifyDeferredRow(r.item),
  }));
  const buildRows = declared.filter((d) => d.cls === 'BUILD').map((d) => d.n);
  const undecided = declared
    .filter((d) => d.cls === 'UNDECIDED')
    .map((d) => d.n);

  const reported = new Set();
  for (const block of blocks) {
    if (!/\bdeferred\b|\brows?[-\s]+\d+/i.test(block.text)) continue; // not about this table
    for (const m of block.text.matchAll(COUNT_RE)) {
      const raw = m[1].toLowerCase();
      const claimed = NUMBER_WORDS[raw] ?? Number(raw);
      const after = block.text.slice(
        m.index + m[0].length,
        m.index + m[0].length + 60,
      );
      if (NEGATION_RE.test(after.slice(0, 24))) continue; // a complement, not the set size
      if (!SET_RE.test(block.text)) continue; // the collection is not this table's build set
      const key = `${block.startLine}|${claimed}`;
      if (reported.has(key)) continue;
      reported.add(key);
      const line = lineOfOffset(block, m.index);
      const section = block.section;
      const cls = isHistorySection(section)
        ? 'HISTORICAL-DISCLOSED'
        : 'REGRESSION';
      // The rows the block enumerates as the set, for the reader.
      const enumerated = [
        ...new Set(
          [...block.text.matchAll(/\(row (\d+)\b|\brow (\d+) —/g)]
            .map((x) => Number(x[1] ?? x[2]))
            .filter((n) => table.rows.some((r) => r.n === n)),
        ),
      ].sort((a, b) => a - b);
      const setNote = enumerated.length
        ? ` The same passage enumerates rows ${enumerated.join(', ')}.`
        : '';
      const declaredNote = buildRows.length
        ? ` The rows that declare themselves builds are ${buildRows.join(', ')}` +
          (enumerated.length
            ? ` — ${enumerated.filter((n) => !buildRows.includes(n)).length ? 'none of which is' : 'some of which is'} among the enumerated set.`
            : '.')
        : ' No row declares itself a build.';
      if (undecided.length) {
        findings.push({
          code: 'C3-AMBIGUOUS',
          cls,
          adr: adr.file,
          line,
          lines: [line],
          section,
          detail:
            `the prose asserts **${claimed} build${claimed === 1 ? '' : 's'}**, but the ` +
            `\`## Deferred\` table does not say which of its ${table.rows.length} rows ARE ` +
            `builds — ${undecided.length} row(s) are undecided (${undecided.join(', ')}).` +
            `${declaredNote}${setNote} The count cannot be verified mechanically until every ` +
            `Deferred row declares itself.`,
        });
        continue;
      }
      if (buildRows.length !== claimed) {
        findings.push({
          code: 'C3-MISMATCH',
          cls,
          adr: adr.file,
          line,
          lines: [line],
          section,
          detail:
            `the prose asserts **${claimed} build${claimed === 1 ? '' : 's'}**, but the ` +
            `\`## Deferred\` table declares ${buildRows.length} build row(s) ` +
            `(${buildRows.join(', ')}).${setNote}`,
        });
      }
    }
  }
}

// ---------------------------------------------------------------------------
// C4 — cross-reference resolution
// ---------------------------------------------------------------------------

/**
 * `row 11`, `rows 1, 3`, `row-2`, `Deferred row 5`.
 *
 * The number must be CLOSE to the word ("row 11", not "rows      753" — a
 * table cell that happens to end in a count), and it must not be the head of
 * a date ("decision-log rows 2026-10-07").
 */
const ROW_REF_RE = /\brows?[- ]{1,3}(\d+)\b(?![-\d])/gi;

/**
 * A `row N` mention qualified by ANOTHER document's identifier refers to
 * that document's table, not this one's — "ADR-022a Deferred row 5" and
 * "TKT-207 decision-log row 10" are both other documents' rows.
 */
function isOtherDocumentRowRef(before) {
  const adr = /ADR-\d{3}[a-z]?/i.exec(before);
  if (adr) return adr[0];
  const tkt = /TKT-\d+[a-z]?/i.exec(before);
  if (tkt) return tkt[0];
  return null;
}

function checkRowRefs(adr, findings) {
  const table = deferredTable(adr.text);
  if (!table || !table.rows.length) return;
  const rowNums = new Set(table.rows.map((r) => r.n));
  const tableLines = new Set(table.rows.map((r) => r.line));
  const seen = new Set();
  for (const { line: lineNo, section, text: line } of linesWithSections(
    adr.text,
  )) {
    if (tableLines.has(lineNo)) continue;
    for (const m of line.matchAll(ROW_REF_RE)) {
      const before = line.slice(Math.max(0, m.index - 45), m.index);
      const other = isOtherDocumentRowRef(before);
      if (other) continue; // another document's row
      const n = Number(m[1]);
      if (rowNums.has(n)) continue;
      const cls = isHistorySection(section)
        ? 'HISTORICAL-DISCLOSED'
        : 'REGRESSION';
      const key = `${n}|${cls}`;
      if (seen.has(key)) continue;
      seen.add(key);
      findings.push({
        code: 'C4-DANGLING-ROW',
        cls,
        adr: adr.file,
        line: lineNo,
        lines: [lineNo],
        section,
        detail:
          `the prose cites \`row ${n}\`, but the \`## Deferred\` table has no row ${n} ` +
          `(it has rows ${[...rowNums].sort((a, b) => a - b).join(', ')})`,
      });
    }
  }
}

// ---------------------------------------------------------------------------
// the ADR statuses the C2 check compares against
// ---------------------------------------------------------------------------

function readStatuses(ctx) {
  const statuses = new Map();
  for (const file of ctx.adrFiles) {
    const text = fs.readFileSync(path.join(ctx.adrDir, file), 'utf8');
    const m = /^- \*\*Status:\*\*\s*`?([A-Za-z]+)`?/m.exec(text);
    statuses.set(adrIdOf(file), {
      file,
      status: m ? m[1].toLowerCase() : null,
    });
  }
  return statuses;
}

// ---------------------------------------------------------------------------
// the run
// ---------------------------------------------------------------------------

const CHECK_NAMES = {
  'C1-MISSING': 'a cited path exists in the tree',
  'C1-OUT-OF-RANGE': 'a cited line is inside the file',
  'C1-BAD-RANGE': 'a cited range is well formed',
  'C1-AMBIGUOUS': 'a cited path resolves to one file',
  'C2-STATUS': "an ADR's status claim matches its status line",
  'C3-MISMATCH': "a prose count matches the Deferred table's build rows",
  'C3-AMBIGUOUS': 'the Deferred table declares which rows are builds',
  'C4-DANGLING-ROW': 'a `row N` reference resolves to a Deferred row',
};

function runChecks(ctx, adrFiles) {
  const statuses = readStatuses(ctx);
  const findings = [];
  const adrs = [];
  for (const file of adrFiles) {
    const adr = {
      file,
      text: fs.readFileSync(path.join(ctx.adrDir, file), 'utf8'),
    };
    adrs.push(adr);
    checkCitations(ctx, adr, findings);
    checkStatusClaims(adr, statuses, findings);
    checkCounts(adr, findings);
    checkRowRefs(adr, findings);
  }
  findings.sort((a, b) =>
    a.adr === b.adr ? a.line - b.line : a.adr < b.adr ? -1 : 1,
  );
  return { findings, adrs };
}

// ---------------------------------------------------------------------------
// reporting
// ---------------------------------------------------------------------------

function formatFinding(f) {
  const lines =
    f.lines.length > 1
      ? ` (also lines ${f.lines.slice(1, 6).join(', ')}${f.lines.length > 6 ? ', …' : ''})`
      : '';
  return `  [${f.code}] ${f.adr}:${f.line}${lines} — ${f.detail}`;
}

function report(findings, adrCount, quiet) {
  const regression = findings.filter((f) => f.cls === 'REGRESSION');
  const historical = findings.filter((f) => f.cls === 'HISTORICAL-DISCLOSED');

  console.log(
    '  check  name                                         scope   scanned  FINDINGS',
  );
  const codes = Object.keys(CHECK_NAMES);
  for (const code of codes) {
    const hits = findings.filter((f) => f.code === code);
    if (!hits.length) continue;
    console.log(
      `  ${code.padEnd(6)} ${CHECK_NAMES[code].padEnd(44)} ADR ${String(adrCount).padStart(7)}  ${String(hits.length).padStart(8)}`,
    );
  }
  console.log(
    `  ${'TOTAL'.padEnd(6)} ${'findings of any class'.padEnd(44)} ADR ${String(adrCount).padStart(7)}  ${String(findings.length).padStart(8)}`,
  );

  if (!quiet) {
    if (regression.length) {
      console.log(
        `\nREGRESSION findings — live sections, fixable in place — ${regression.length}`,
      );
      for (const f of regression) console.log(formatFinding(f));
    }
    if (historical.length) {
      console.log(
        `\nHISTORICAL-DISCLOSED findings — append-only sections, reported, never rewritten — ${historical.length}`,
      );
      for (const f of historical) console.log(formatFinding(f));
    }
  }

  console.log(
    `\nTOTALS  REGRESSION=${regression.length}  HISTORICAL-DISCLOSED=${historical.length}  ` +
      `SCANNED-ADRS=${adrCount}`,
  );
  if (findings.length) {
    console.log(
      `VERDICT: FAIL — ${findings.length} finding(s): an ADR's own claims do not hold against the tree, the corpus, or the document's own tables.`,
    );
    return EXIT_FINDING;
  }
  console.log(
    'VERDICT: PASS — every citation resolves, every status claim matches, every count and row reference holds. (The GRADED half of the rubric is not a gate finding; this is the floor under a review, not an ACCEPT.)',
  );
  return EXIT_OK;
}

// ---------------------------------------------------------------------------
// the self-test — fixtures under the OS temp dir, never this repository
// ---------------------------------------------------------------------------

const FIXTURE_ADR_900 = [
  '# ADR-900 — self-test fixture (the deliberately wrong one)',
  '',
  '- **Status:** draft',
  '- **Tags:** architecture',
  '- **Date:** 2026-10-22',
  '',
  '## Context',
  '',
  'The seam lives at `apps/core/internal/example.go:3`, and the span at `apps/core/internal/example.go:2-4`.',
  'A citation to a file that is not in the tree: `apps/core/internal/missing.go:12`.',
  'A citation past the end of the file: `apps/core/internal/example.go:9999`.',
  'A malformed range: `apps/core/internal/example.go:8-3`.',
  '',
  '## Decision',
  '',
  'The sibling ADR-901 is `accepted` — it is not: its own status line reads `reviewed`.',
  '',
  '## Deferred',
  '',
  '| # | Item | Owner | Blocks | Revisit trigger |',
  '| --- | --- | --- | --- | --- |',
  '| 1 | **First build** — the thing itself | backend-dev | — | the trigger |',
  '| 2 | **Second build** — the other thing | backend-dev | — | the trigger |',
  '| 3 | **Third item — a DECISION, not a build** | backend-lead | — | the trigger |',
  '',
  'The build set is **FIVE BUILDS**. Row 9 is cited below and does not exist: row 9.',
  '',
].join('\n');

const FIXTURE_ADR_901 = [
  '# ADR-901 — self-test fixture (the status that is claimed wrongly)',
  '',
  '- **Status:** reviewed',
  '- **Tags:** architecture',
  '- **Date:** 2026-10-22',
  '',
  '## Context',
  '',
  'A fixture that exists so the C2 check has a target ADR whose status differs',
  'from the status another ADR claims for it.',
  '',
].join('\n');

const FIXTURE_ADR_902 = [
  '# ADR-902 — self-test fixture (the clean one)',
  '',
  '- **Status:** draft',
  '- **Tags:** architecture',
  '- **Date:** 2026-10-22',
  '',
  '## Context',
  '',
  'The seam lives at `apps/core/internal/example.go:3`, and the span at `apps/core/internal/example.go:2-4`.',
  '',
  '## Decision',
  '',
  'The sibling ADR-901 is `reviewed`, which is what its status line says.',
  '',
  '## Deferred',
  '',
  '| # | Item | Owner | Blocks | Revisit trigger |',
  '| --- | --- | --- | --- | --- |',
  '| 1 | **First build** — the thing itself | backend-dev | — | the trigger |',
  '| 2 | **Second build** — the other thing | backend-dev | — | the trigger |',
  '| 3 | **Third item — a DECISION, not a build** | backend-lead | — | the trigger |',
  '',
  'The build set is **TWO BUILDS**. Row 2 is cited: row 2.',
  '',
].join('\n');

const FIXTURE_EXAMPLE = [
  'package internal',
  '',
  '// The fixture file the citations point at.',
  'func Example() {}',
  '',
  '// line 6',
  '// line 7',
  '// line 8',
  '// line 9',
  '// line 10',
  '',
].join('\n');

function assert(cond, msg) {
  if (!cond) throw new Error(msg);
}

const SELF_TEST_CASES = [
  {
    id: 'citation-missing',
    what: 'a citation to a path that is not in the tree is caught',
    run(fx) {
      const { findings } = runChecks(fx.ctx, ['ADR-900-selftest-fixture.md']);
      const hit = findings.find((f) => f.code === 'C1-MISSING');
      assert(hit, 'the missing-file citation was NOT caught');
      assert(
        hit.detail.includes('apps/core/internal/missing.go'),
        `the finding does not name the path: ${hit.detail}`,
      );
      return `caught: ${hit.detail}`;
    },
  },
  {
    id: 'citation-out-of-range',
    what: 'a citation past the end of the file is caught',
    run(fx) {
      const { findings } = runChecks(fx.ctx, ['ADR-900-selftest-fixture.md']);
      const hit = findings.find((f) => f.code === 'C1-OUT-OF-RANGE');
      assert(hit, 'the out-of-range citation was NOT caught');
      return `caught: ${hit.detail}`;
    },
  },
  {
    id: 'citation-bad-range',
    what: 'a malformed range (start after end) is caught',
    run(fx) {
      const { findings } = runChecks(fx.ctx, ['ADR-900-selftest-fixture.md']);
      const hit = findings.find((f) => f.code === 'C1-BAD-RANGE');
      assert(hit, 'the malformed range was NOT caught');
      return `caught: ${hit.detail}`;
    },
  },
  {
    id: 'status-claim',
    what: 'a false status claim (`accepted` against a `reviewed` ADR) is caught',
    run(fx) {
      const { findings } = runChecks(fx.ctx, ['ADR-900-selftest-fixture.md']);
      const hit = findings.find((f) => f.code === 'C2-STATUS');
      assert(hit, 'the false status claim was NOT caught');
      assert(
        hit.detail.includes('ADR-901'),
        `the finding does not name the ADR: ${hit.detail}`,
      );
      assert(
        hit.detail.includes('accepted') && hit.detail.includes('reviewed'),
        `the finding does not state both statuses: ${hit.detail}`,
      );
      return `caught: ${hit.detail}`;
    },
  },
  {
    id: 'count-mismatch',
    what: 'a prose count that the Deferred table contradicts is caught',
    run(fx) {
      const { findings } = runChecks(fx.ctx, ['ADR-900-selftest-fixture.md']);
      const hit = findings.find((f) => f.code === 'C3-MISMATCH');
      assert(hit, 'the wrong count was NOT caught');
      assert(
        hit.detail.includes('5 build') && hit.detail.includes('2 build'),
        `the finding does not state both counts: ${hit.detail}`,
      );
      return `caught: ${hit.detail}`;
    },
  },
  {
    id: 'dangling-row',
    what: 'a `row N` reference with no row N in the table is caught',
    run(fx) {
      const { findings } = runChecks(fx.ctx, ['ADR-900-selftest-fixture.md']);
      const hit = findings.find((f) => f.code === 'C4-DANGLING-ROW');
      assert(hit, 'the dangling row reference was NOT caught');
      assert(
        hit.detail.includes('row 9'),
        `the finding does not name the row: ${hit.detail}`,
      );
      return `caught: ${hit.detail}`;
    },
  },
  {
    id: 'clean-adr-is-silent',
    what: 'a well-formed ADR produces NO finding (no false positives)',
    run(fx) {
      const { findings } = runChecks(fx.ctx, ['ADR-902-selftest-fixture.md']);
      assert(
        findings.length === 0,
        `a clean ADR produced findings: ${JSON.stringify(findings, null, 2)}`,
      );
      return 'findings=0 on the clean fixture';
    },
  },
  {
    id: 'corpus-is-not-read',
    what: 'the self-test never reads this repository’s ADRs',
    run(fx) {
      assert(
        fx.ctx.root.startsWith(tmpdir()),
        `the fixture root is not a temp dir: ${fx.ctx.root}`,
      );
      assert(
        fx.ctx.root !== fx.repoRoot,
        'the self-test context points at the repository root',
      );
      assert(
        fx.ctx.adrFiles.length === 3,
        `the fixture ADR count is ${fx.ctx.adrFiles.length}, expected 3`,
      );
      assert(
        fx.ctx.adrFiles.every((f) => f.includes('selftest-fixture')),
        `the fixture ADR list carries a non-fixture file: ${fx.ctx.adrFiles.join(', ')}`,
      );
      return `the fixture context is a temp dir (${fx.ctx.root}); the repository's ADRs are never read`;
    },
  },
];

function selfTest() {
  const root = fs.mkdtempSync(path.join(tmpdir(), 'gate-adr-citations-'));
  let failures = 0;
  try {
    const adrDir = path.join(root, 'docs', 'adr');
    fs.mkdirSync(adrDir, { recursive: true });
    const exampleDir = path.join(root, 'apps', 'core', 'internal');
    fs.mkdirSync(exampleDir, { recursive: true });
    fs.writeFileSync(path.join(exampleDir, 'example.go'), FIXTURE_EXAMPLE);
    fs.writeFileSync(
      path.join(adrDir, 'ADR-900-selftest-fixture.md'),
      FIXTURE_ADR_900,
    );
    fs.writeFileSync(
      path.join(adrDir, 'ADR-901-selftest-fixture.md'),
      FIXTURE_ADR_901,
    );
    fs.writeFileSync(
      path.join(adrDir, 'ADR-902-selftest-fixture.md'),
      FIXTURE_ADR_902,
    );

    const fx = { ctx: makeContext(root), repoRoot: repoRootOf(HERE) };

    for (const c of SELF_TEST_CASES) {
      try {
        const detail = c.run(fx);
        console.log(`SELFTEST PASS ${c.id}`);
        console.log(`           ${detail}`);
      } catch (err) {
        failures += 1;
        console.error(`SELFTEST FAIL ${c.id}: ${err.message}`);
        console.error(`           case: ${c.what}`);
      }
    }
    if (failures > 0) {
      console.error(`SELFTEST FAILED: ${failures} case(s) did not hold`);
      process.exit(EXIT_FINDING);
    }
    console.log(`SELFTEST OK: ${SELF_TEST_CASES.length} case(s) held`);
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
  process.exit(EXIT_OK);
}

// ---------------------------------------------------------------------------
// entry
// ---------------------------------------------------------------------------

const USAGE = [
  'gate-adr-citations.mjs — an ADR’s own claims, checked against the tree, the',
  'corpus and the document’s own tables. The mechanical half of the ADR review',
  'rubric (`docs/adr/README.md` → "The review rubric and the round cap").',
  '',
  'USAGE:',
  '  node scripts/gate-adr-citations.mjs                # every ADR in docs/adr/',
  '  node scripts/gate-adr-citations.mjs --adr <path>   # one ADR (repo-relative or absolute)',
  '  node scripts/gate-adr-citations.mjs --quiet         # the totals and the verdict only',
  '  node scripts/gate-adr-citations.mjs --selftest      # the pinned cases, own fixtures',
  '  node scripts/gate-adr-citations.mjs --help',
  '',
  'CHECKS:',
  '  C1  every `file:line` / `file:line-line` citation resolves: the path exists',
  '      relative to the repo root and the line is inside the file   [STALE]',
  '  C2  every `ADR-0NNN … accepted|reviewed|draft` claim matches that ADR’s',
  '      own `- **Status:**` line                                       [STALE]',
  '  C3  a prose count of the Deferred BUILD set matches the `## Deferred`',
  '      table; an undecidable mapping is reported, never guessed   [MECHANIC]',
  '  C4  every `Deferred row N` reference resolves to a row N       [MECHANIC]',
  '',
  'The GRADED half of the rubric is never a gate finding. A green run is the',
  'floor under a review, not an ACCEPT.',
  '',
  'EXIT:',
  '  0  no finding of any class',
  '  1  at least one finding of any class',
  '  2  usage error',
].join('\n');

function repoRootOf(cwd) {
  return execFileSync('git', ['rev-parse', '--show-toplevel'], {
    cwd,
    encoding: 'utf8',
  }).trim();
}

function parseArgs(argv) {
  const opts = { adr: null, quiet: false, selftest: false };
  for (let i = 0; i < argv.length; i += 1) {
    const a = argv[i];
    if (a === '--help' || a === '-h') {
      console.log(USAGE);
      process.exit(EXIT_OK);
    } else if (a === '--selftest') {
      opts.selftest = true;
    } else if (a === '--quiet') {
      opts.quiet = true;
    } else if (a === '--adr') {
      const value = argv[i + 1];
      if (value === undefined) {
        console.error('error: --adr requires a path');
        console.error(USAGE);
        process.exit(EXIT_USAGE);
      }
      opts.adr = value;
      i += 1;
    } else {
      console.error(`error: unknown argument: ${a}`);
      console.error(USAGE);
      process.exit(EXIT_USAGE);
    }
  }
  return opts;
}

function main(opts) {
  const root = repoRootOf(HERE);
  const ctx = makeContext(root);

  let adrFiles = ctx.adrFiles;
  if (opts.adr) {
    const abs = path.isAbsolute(opts.adr)
      ? opts.adr
      : path.resolve(root, opts.adr);
    if (!fs.existsSync(abs) || !fs.statSync(abs).isFile()) {
      console.error(`error: no such ADR file: ${opts.adr}`);
      process.exit(EXIT_USAGE);
    }
    const rel = path.relative(root, abs).split(path.sep).join('/');
    if (!rel.startsWith('docs/adr/')) {
      console.error(
        `error: --adr must name an ADR under docs/adr/: ${opts.adr}`,
      );
      process.exit(EXIT_USAGE);
    }
    adrFiles = [path.basename(rel)];
  }
  if (!adrFiles.length) {
    console.error('error: no ADRs found under docs/adr/');
    process.exit(EXIT_USAGE);
  }

  const { findings } = runChecks(ctx, adrFiles);
  process.exit(report(findings, adrFiles.length, opts.quiet));
}

const options = parseArgs(process.argv.slice(2));
if (options.selftest) selfTest();
else main(options);
