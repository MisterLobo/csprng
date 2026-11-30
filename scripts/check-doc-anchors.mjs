#!/usr/bin/env node
// TKT-287 — heading-anchor checker for docs/ citations.
//
// Use when a doc cites another doc by path + heading anchor and the anchor must be
// shown to resolve. A guessed anchor reads as correct in source and is invisible to
// review, so the slug is DERIVED from the target file's headings, never assumed.
//
//   node scripts/check-doc-anchors.mjs <file.md> [<file.md> ...]
//
// Exit 0 = every cited path exists and every cited anchor resolves.
// Exit 1 = at least one NOFILE / NOANCHOR finding (printed to stdout).
// Exit 2 = usage error.
//
// Scope: `.md` links with a `#anchor`. A link with no anchor is not judged — a plain
// path citation is legal in this corpus and must not be flagged as broken.

import fs from 'node:fs';
import path from 'node:path';

const LINK_RE = /\]\(([^)#\s]+\.md)(#([^)\s]+))?\)/g;

// GitHub-style heading slug: lowercase, strip punctuation, spaces to hyphens.
// Kept in sync with the rule named in docs/tickets/README.md:21.
function slug(heading) {
  return heading
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s-]/gu, '')
    .trim()
    .replace(/\s+/g, '-');
}

function headingsOf(text) {
  return text
    .split('\n')
    .filter((l) => /^#{1,6}\s/.test(l))
    .map((l) => l.replace(/^#{1,6}\s+/, '').trim());
}

function checkFile(file) {
  const base = path.dirname(path.resolve(file));
  const text = fs.readFileSync(file, 'utf8');
  const findings = [];
  for (const m of text.matchAll(LINK_RE)) {
    const [, rel, , anchor] = m;
    const full = path.resolve(base, rel);
    if (!fs.existsSync(full) || !fs.statSync(full).isFile()) {
      findings.push(`NOFILE ${rel}`);
      continue;
    }
    if (!anchor) continue;
    const heads = headingsOf(fs.readFileSync(full, 'utf8'));
    if (!heads.some((h) => slug(h) === anchor)) {
      findings.push(`NOANCHOR ${rel}#${anchor}`);
    }
  }
  return findings;
}

function main(argv) {
  const files = argv.slice(2);
  if (files.length === 0) {
    console.error(
      'usage: node scripts/check-doc-anchors.mjs <file.md> [<file.md> ...]',
    );
    process.exit(2);
  }
  const all = [];
  for (const f of files) {
    if (!fs.existsSync(f)) {
      console.error(`error: no such file: ${f}`);
      process.exit(2);
    }
    all.push(...checkFile(f));
  }
  if (all.length === 0) {
    console.log('ALL ANCHORS RESOLVE');
    return;
  }
  for (const f of all) console.log(f);
  process.exit(1);
}

main(process.argv);
