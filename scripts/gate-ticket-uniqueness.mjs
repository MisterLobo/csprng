#!/usr/bin/env node
// gate-ticket-uniqueness.mjs — asserts ticket numbers are unique.
// Lettered subtickets (TKT-125a, TKT-125b, …) are excluded from the
// uniqueness check — they are children of a parent ticket and share
// the parent's numeric ID by design.
//
// Usage:
//   node scripts/gate-ticket-uniqueness.mjs
//
// Exit codes:
//   0  all ticket numbers unique
//   1  at least one duplicate found
//   2  usage error or unreadable input

import { readFileSync, readdirSync } from 'node:fs';
import { join, resolve } from 'node:path';

const TICKETS_DIR = resolve('docs/tickets');

function listTicketFiles(dir) {
  return readdirSync(dir)
    .filter((f) => /^TKT-\d+[a-z]?.*\.md$/.test(f))
    .sort();
}

function extractNumericId(filename) {
  const m = filename.match(/^TKT-(\d+)/);
  return m ? m[1] : null;
}

function main() {
  let files;
  try {
    files = listTicketFiles(TICKETS_DIR);
  } catch (err) {
    console.error(`ERROR: cannot read ${TICKETS_DIR}: ${err.message}`);
    process.exit(2);
  }

  // Group files by numeric ID
  const byId = new Map();
  for (const f of files) {
    const id = extractNumericId(f);
    if (!id) continue;
    if (!byId.has(id)) byId.set(id, []);
    byId.get(id).push(f);
  }

  // Find duplicates: same numeric ID with multiple NON-lettered files
  const duplicates = [];
  for (const [id, group] of byId) {
    // Filter out lettered subtickets — they are children, not duplicates
    const nonLettered = group.filter((f) => !/^TKT-\d+[a-z]/.test(f));
    if (nonLettered.length > 1) {
      duplicates.push({ id, files: nonLettered });
    }
  }

  if (duplicates.length > 0) {
    console.log('FAIL — duplicate ticket numbers found:\n');
    for (const d of duplicates) {
      console.log(`  TKT-${d.id}  (${d.files.length} files):`);
      for (const f of d.files) console.log(`    ${f}`);
    }
    console.log(`\nTOTAL: ${duplicates.length} duplicate(s)`);
    console.log('VERDICT: FAIL');
    process.exit(1);
  }

  const totalIds = byId.size;
  const totalFiles = files.length;
  console.log(
    `PASS — ${totalFiles} ticket files, ${totalIds} unique numeric IDs, 0 duplicates`,
  );
  console.log('VERDICT: PASS');
  process.exit(0);
}

main();
