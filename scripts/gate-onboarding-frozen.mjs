#!/usr/bin/env node
// gate-onboarding-frozen.mjs — the tenant-onboarding lane is FROZEN, and its
// removal needs an explicit, corroborated authorization by the USER.
//
// Owner: devops-ci. Runs from `.husky/pre-commit` (report-only, `--advisory`)
// and from `.husky/commit-msg` (fail-closed, `--message "$1"`).
//
// WHY A COMMIT-TIME GATE AND NOT A TICKET
//   The user's directive of 2026-10-22: "277c must be on the last wave.
//   tenant onboarding must be frozen and removed only if the new home in ops
//   proves it preserves the path. no removal without explicit authorization
//   from user".
//   The lane is the ORACLE for TKT-277g's path-preservation proof — the
//   differential comparison of the OLD path against the NEW home — so a stray
//   edit between the re-sequencing and the trim destroys the very thing being
//   measured. A freeze stated in a ticket binds no lane: it is a convention,
//   and conventions are exactly what the directive was written against. A
//   gate that refuses the commit is the only enforcement a lane cannot talk
//   itself out of.
//
// WHAT IS FROZEN — the FIVE path PREFIXES
//   A path is frozen iff it starts with one of FROZEN_PATH_PREFIXES (the
//   trailing slash is normalised away first). The matching is PATH-ANCHORED:
//   the previous matcher tested `p.includes('onboarding')` against the WHOLE
//   path, so ANY staged path merely containing that substring was refused —
//   including the migration's own destination under `apps/admin/`, and even a
//   ticket file whose name mentions the word. That over-match is what this
//   gate exists to fix.
//
//   The FIFTH prefix is the gateway's tenant-journey ORACLE
//   (`apps/gateway/src/tenant-journey/`), added by the user's SECOND
//   directive of 2026-10-22: "oracle in gateway must also be frozen and log
//   with warning everytime a request is received. after the new home is built
//   the old oracle is retired and requests will be responded with a
//   deprecation error". The oracle is frozen for the same reason the
//   `apps/web` lane is: it is the OLD side of TKT-277g's differential
//   path-preservation proof AND the reference oracle the C# port (TKT-277d)
//   is tested against. A change to it invalidates both.
//
//   NOT FROZEN: `apps/gateway/src/oracle-deprecation/` — the instrumentation
//   TKT-277i adds (the warning on every oracle request, and the deprecation
//   error that answers the request once the oracle is retired). It lives
//   OUTSIDE the oracle directory ON PURPOSE: the responder must survive the
//   oracle's eventual deletion, and it must be committable while the oracle
//   is frozen. The self-test proves the exemption — see the
//   `deprecation-responder-exempt` case.
//
// WHY `apps/admin/` IS EXEMPT BY NAME
//   The new home of the wizard pages is `apps/admin/` (TKT-277e's work). A
//   freeze that blocks the migration's DESTINATION is not a freeze, it is a
//   deadlock: the slice that builds the new home could not commit. The
//   exemption is a NAMED constant, not an inference from the prefix list, so
//   the exclusion is visible in the source rather than emergent — and so a
//   future page under `apps/admin/` named `onboarding` is exempt by the same
//   rule rather than by luck.
//
// THE WAIVER — `Onboarding-Unfreeze: user-authorized <YYYY-MM-DD> <TKT-NNN>`
//   Exactly one line, in the commit message BODY. It is accepted only when
//   ALL FOUR parts are present and well-formed: the literal token
//   `Onboarding-Unfreeze`, the literal token `user-authorized`, a real
//   calendar date, and a ticket id. A malformed or partial line is NOT a
//   waiver.
//
// WHY THE WAIVER IS ALSO CORROBORATED BY A TICKET ROW
//   A waiver line is text a lane writes itself, so on its own it authorises
//   exactly what it was meant to prevent. The named ticket must therefore
//   carry a table with an `Authorizer` column and at least one data row
//   whose `Authorizer` cell is EXACTLY `user` — the instance of that table is
//   TKT-277c's `## Removal authorization` section. The check is agnostic
//   about the SECTION NAME (a ticket may name its section as it likes) and
//   strict about the CELL VALUE, so the corroboration is unambiguous and
//   cannot be satisfied by prose.
//
// WHICH PHASE ENFORCES WHAT, AND WHY
//   `.husky/pre-commit` has NO commit message: git writes COMMIT_EDITMSG in
//   prepare-commit-msg, which runs AFTER pre-commit, so during pre-commit
//   that file holds the PREVIOUS commit's message. A message-based waiver is
//   therefore unreachable in that phase, and a fail-closed pre-commit would
//   make the waiver unreachable end-to-end and leave `--no-verify` as the
//   only escape — which skips every hook, commitlint included, and leaves no
//   machine record. So the MESSAGE phase is the fail-closed one and the
//   pre-commit phase is report-only. This is the TKT-219b precedent, for the
//   same reason.
//
// THE FREEZE IS ENFORCED ON THE STAGED SET, IN EVERY MODE
//   The act the freeze stops is a COMMIT that changes a frozen path, so the
//   STAGED SET is where it is enforced. An uncommitted working-tree change
//   under a frozen path is a DIAGNOSTIC: it is REPORTED in every mode and it
//   never refuses. Two reasons, and the second one is live right now:
//
//   - A shared tree has several lanes working at once. One lane's in-flight
//     work inside a frozen path would otherwise block EVERY other lane's
//     commits — a gate that refuses unrelated work is a denial-of-service,
//     not a control.
//   - The oracle directory (`apps/gateway/src/tenant-journey/`) currently
//     carries a live, unowned in-flight change from a lane that is not party
//     to this family. A refusal there would block the whole repository until
//     its owner decided what to do with it. See TKT-277h's `## Risks`.
//
//   The message phase judges the staged set only; the plain invocation judges
//   the staged set too, and reports the working tree in both cases. The
//   `--advisory` phase NEVER refuses — that is its documented contract, and
//   it is also what keeps a foreign lane's dirty tree from stopping every
//   commit in the repository.
//
// THE STAGED SET INCLUDES DELETIONS
//   The removal act this gate governs is the DELETION of
//   `apps/web/src/app/onboarding/…`. The previous filter was
//   `--diff-filter=ACM`, which EXCLUDES deletions — so with it, the removal
//   itself slipped past the staged check. The filter is widened to `ACMD`,
//   and renames are not collapsed (`--no-renames`) so that a rename out of a
//   frozen path still shows the frozen path as a deletion.
//
// EXIT-CODE CONTRACT
//   0  no finding — or findings were reported under `--advisory`, or the gate
//      failed internally (see FAILURE POSTURE)
//   1  at least one finding, in the default fail-closed mode
//   2  usage error
//
// FAILURE POSTURE — fail-CLOSED on findings, fail-OPEN on its own error
//   `core.hooksPath` is `.husky/_`, so this hook is a SHARED resource: a
//   crash inside it would block every lane in this repo from committing, and
//   a gate bug becoming a repo-wide outage is worse than the finding it was
//   chasing. An internal error therefore prints a loud banner and exits 0.
//   A crash can never hide a finding, because findings are produced only by
//   a run that completes. The fault seam (`CSPRNG_ONBOARDING_GATE_FAULT`)
//   sits at the two points where a run could abort and has produced nothing
//   yet.
//
// READ-ONLY BY CONSTRUCTION
//   The only git plumbing it runs is read-only (`rev-parse`, `diff --cached`,
//   `status`), and it opens files for reading only. It never touches the
//   index, the working tree, HEAD or any ref. The `--selftest` mode builds
//   its fixtures under the OS temp dir and removes them when it ends.

import { spawnSync } from 'node:child_process';
import {
  mkdirSync,
  mkdtempSync,
  readFileSync,
  readdirSync,
  rmSync,
  writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';

/** Exit codes. See the EXIT-CODE CONTRACT above. */
const EXIT_OK = 0;
const EXIT_FINDING = 1;
const EXIT_USAGE = 2;

// ---------------------------------------------------------------------------
// the frozen paths
// ---------------------------------------------------------------------------

/**
 * The FIVE frozen path PREFIXES. A path is frozen iff it starts with one of
 * these, after the trailing slash is normalised away. The three design-doc
 * paths keep the coverage they had; `apps/web/src/app/onboarding/` is the
 * app-code lane the trim will eventually remove; and
 * `apps/gateway/src/tenant-journey/` is the gateway's tenant-journey ORACLE,
 * frozen by the user's second directive of 2026-10-22.
 *
 * The oracle is frozen for the same reason the `apps/web` lane is: it is the
 * OLD side of TKT-277g's differential path-preservation proof AND the
 * reference oracle the C# port (TKT-277d) is tested against. A change to it
 * invalidates both.
 *
 * NOT in this list, ON PURPOSE: `apps/gateway/src/oracle-deprecation/` — the
 * instrumentation TKT-277i adds. The responder must survive the oracle's
 * eventual deletion and must be committable while the oracle is frozen, so it
 * lives outside the oracle directory. The self-test proves the exemption.
 */
const FROZEN_PATH_PREFIXES = [
  'apps/web/src/app/onboarding/',
  'apps/gateway/src/tenant-journey/',
  'docs/design/onboarding/',
  'docs/design/auth/provider-invite-accept.html',
  'docs/design/auth/sso-login.html',
];

/**
 * The migration's own destination is EXEMPT, by name. See WHY `apps/admin/` IS
 * EXEMPT BY NAME above. This is a named constant on purpose: the exclusion is
 * visible in the source, not emergent from the prefix list.
 */
const ADMIN_EXEMPT_PREFIX = 'apps/admin/';

// ---------------------------------------------------------------------------
// the waiver
// ---------------------------------------------------------------------------

/** The waiver token, exact spelling. Printed by --help and by every refusal. */
const UNFREEZE_TOKEN = 'Onboarding-Unfreeze';

/** The waiver line, exact spelling. All four parts are required. */
const UNFREEZE_LINE = `${UNFREEZE_TOKEN}: user-authorized <YYYY-MM-DD> <TKT-NNN>`;

/**
 * The waiver line, parsed. The literal token, the literal `user-authorized`,
 * an ISO date and a ticket id (a lettered subticket of up to 5 lowercase
 * letters is allowed, per the ticket-numbering contract).
 */
const RE_UNFREEZE_LINE =
  /^Onboarding-Unfreeze:[ \t]+user-authorized[ \t]+(\d{4}-\d{2}-\d{2})[ \t]+(TKT-[0-9]+[a-z]{0,5})$/;

/** The column the corroboration row must carry, and the value it must hold. */
const AUTHORIZER_COLUMN = 'Authorizer';
const AUTHORIZER_VALUE = 'user';

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

/** Strip a trailing slash — the normalisation the prefix matching relies on. */
function stripTrailingSlash(p) {
  return p.endsWith('/') ? p.slice(0, -1) : p;
}

/** Is this path under the migration's own destination? */
export function isAdminExempt(p) {
  return p.startsWith(ADMIN_EXEMPT_PREFIX);
}

/**
 * Is this path frozen? PATH-ANCHORED: the path must START with one of the
 * frozen prefixes. The old matcher tested `p.includes('onboarding')` against
 * the whole path, which refused any staged path that merely contained the
 * word.
 */
export function isFrozenPath(p) {
  if (isAdminExempt(p)) return false;
  return FROZEN_PATH_PREFIXES.some((prefix) =>
    p.startsWith(stripTrailingSlash(prefix)),
  );
}

/** A real calendar date, not merely four digits and two dashes. */
export function isValidIsoDate(s) {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s);
  if (!m) return false;
  const year = Number(m[1]);
  const month = Number(m[2]);
  const day = Number(m[3]);
  if (month < 1 || month > 12) return false;
  if (day < 1) return false;
  return day <= new Date(Date.UTC(year, month, 0)).getUTCDate();
}

/**
 * Split a markdown table row into cells, escape-aware: a `\|` inside a cell is
 * a literal pipe, not a separator. The doc-integrity gate counts cells the
 * same way, so the two agree on what a cell is.
 */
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

/** Is this line a markdown table row? */
function isTableRow(line) {
  return /^\s*\|.*\|\s*$/.test(line);
}

/** Is this row the `| --- | --- |` separator rather than a data row? */
function isSeparatorRow(cells) {
  return cells.every((c) => /^:?-{2,}:?$/.test(c.trim()));
}

/** Every markdown table in a document, as {header, rows}. */
export function parseMarkdownTables(text) {
  const lines = text.split(/\r?\n/);
  const tables = [];
  let i = 0;
  while (i < lines.length) {
    if (!isTableRow(lines[i])) {
      i += 1;
      continue;
    }
    const block = [];
    while (i < lines.length && isTableRow(lines[i])) {
      block.push(lines[i]);
      i += 1;
    }
    const cells = block.map(splitTableCells);
    const header = cells[0] ?? [];
    let rows = cells.slice(1);
    if (rows.length > 0 && isSeparatorRow(rows[0])) rows = rows.slice(1);
    tables.push({ header, rows });
  }
  return tables;
}

/**
 * The ticket file a waiver names: the file in `docs/tickets/` whose name
 * starts with the ticket id. The id must be the COMPLETE ticket token, so a
 * waiver naming `TKT-277` cannot pick up `TKT-277c-…` — that only ever makes
 * the check stricter, and it keeps a prefix from resolving ambiguously.
 */
export function findTicketFile(ticketsDir, ticketId) {
  let names;
  try {
    names = readdirSync(ticketsDir);
  } catch {
    return { file: null, candidates: [] };
  }
  const candidates = names
    .filter((n) => n.startsWith(`${ticketId}-`) || n === `${ticketId}.md`)
    .sort();
  return {
    file: candidates.length === 1 ? join(ticketsDir, candidates[0]) : null,
    candidates,
  };
}

/**
 * The corroboration check: does the named ticket carry a table with an
 * `Authorizer` column and a data row whose `Authorizer` cell is EXACTLY
 * `user`? The section name is free; the cell value is not.
 */
export function ticketAuthorizes(ticketsDir, ticketId) {
  const found = findTicketFile(ticketsDir, ticketId);
  if (!found.file) {
    return {
      authorized: false,
      reason:
        found.candidates.length > 1
          ? `\`${ticketId}\` resolves to ${found.candidates.length} ticket files ` +
            `(${found.candidates.join(', ')}); the waiver must name one ticket`
          : `no ticket file in docs/tickets/ is named for \`${ticketId}\``,
    };
  }
  const text = readFileSync(found.file, 'utf8');
  for (const table of parseMarkdownTables(text)) {
    const idx = table.header.findIndex((c) => c.trim() === AUTHORIZER_COLUMN);
    if (idx === -1) continue;
    for (const row of table.rows) {
      if (row.length <= idx) continue;
      if (row[idx].trim() === AUTHORIZER_VALUE) {
        return { authorized: true, file: found.file, ticketId };
      }
    }
  }
  return {
    authorized: false,
    reason:
      `\`${found.file}\` carries no table row whose \`${AUTHORIZER_COLUMN}\` cell ` +
      `is exactly \`${AUTHORIZER_VALUE}\` — the user's removal authorization is ` +
      `not recorded there`,
  };
}

// ---------------------------------------------------------------------------
// git access — read-only plumbing only
// ---------------------------------------------------------------------------

/** Run git in `cwd` and return stdout. Throws on a non-zero exit. */
function git(cwd, args, opts = {}) {
  const r = spawnSync('git', args, {
    cwd,
    encoding: 'utf8',
    maxBuffer: 32 * 1024 * 1024,
    ...opts,
  });
  if (r.error) throw new Error(`git ${args[0]}: ${r.error.message}`);
  if (r.status !== 0) {
    throw new Error(
      `git ${args.join(' ')} exited ${r.status}: ${(r.stderr || '').trim()}`,
    );
  }
  return r.stdout ?? '';
}

/**
 * Test-only fault seam. `CSPRNG_ONBOARDING_GATE_FAULT=collect|evaluate`
 * throws at the two points where a run could abort, so the fail-open posture
 * is DEMONSTRATED rather than asserted. Documented in --help; no hook sets it.
 */
function faultPoint(name) {
  if (process.env.CSPRNG_ONBOARDING_GATE_FAULT === name) {
    throw new Error(
      `injected fault at seam '${name}' (CSPRNG_ONBOARDING_GATE_FAULT)`,
    );
  }
}

/**
 * The STAGED set, with each entry's status letter. `--diff-filter=ACMD`
 * includes DELETIONS, because the removal act this gate governs IS a
 * deletion; the previous `ACM` filter let the removal through untouched.
 * `--no-renames` keeps a rename out of a frozen path visible as the deletion
 * it really is.
 */
export function collectStaged(cwd) {
  const out = git(cwd, [
    'diff',
    '--cached',
    '--name-status',
    '-z',
    '--no-renames',
    '--diff-filter=ACMD',
  ]);
  const parts = out.split('\0');
  const entries = [];
  for (let i = 0; i < parts.length; ) {
    const status = parts[i];
    if (!status) {
      i += 1;
      continue;
    }
    const path = parts[i + 1];
    i += 2;
    if (path === undefined) break;
    entries.push({ status: status.trim().charAt(0), path });
  }
  return entries;
}

/**
 * The working-tree modifications under the frozen prefixes. Advisory only in
 * the message phase: a foreign lane's uncommitted work inside a frozen path
 * must not block a commit that does not touch it.
 */
export function collectWorkingTree(cwd) {
  const args = ['status', '--porcelain', '-z', '--no-renames', '--'];
  for (const prefix of FROZEN_PATH_PREFIXES) {
    args.push(stripTrailingSlash(prefix));
  }
  const out = git(cwd, args);
  const entries = [];
  for (const chunk of out.split('\0')) {
    if (!chunk) continue;
    const code = chunk.slice(0, 2);
    const path = chunk.slice(3);
    if (code === '??') continue; // untracked is not a modification
    entries.push({ status: code.trim(), path });
  }
  return entries;
}

/** The repository root, from the cwd the gate was invoked in. */
function repoRoot(cwd) {
  return git(cwd, ['rev-parse', '--show-toplevel']).trim();
}

/** Read the commit-message file. The one file this gate opens for reading. */
export function readMessageFile(path) {
  return readFileSync(resolve(path), 'utf8');
}

// ---------------------------------------------------------------------------
// the waiver parser and the evaluation
// ---------------------------------------------------------------------------

/**
 * Parse the commit message for a waiver. Exactly ONE line may carry the
 * token, it must be in the BODY (the subject is line 0), and it must carry
 * all four parts. Anything else is not a waiver — and a not-a-waiver leaves
 * the change refused.
 */
export function parseWaiver(messageText) {
  if (!messageText) return { present: false, subjectHasToken: false };
  const lines = messageText.split(/\r?\n/);
  const subjectHasToken = (lines[0] ?? '').trim().startsWith(UNFREEZE_TOKEN);
  const candidates = lines
    .slice(1)
    .map((l) => l.trim())
    .filter((l) => l.startsWith(UNFREEZE_TOKEN));
  if (candidates.length === 0) {
    return { present: false, subjectHasToken };
  }
  if (candidates.length > 1) {
    return {
      present: true,
      ok: false,
      malformed:
        `the message carries ${candidates.length} \`${UNFREEZE_TOKEN}\` lines; ` +
        `exactly ONE is required — an ambiguous authorization authorizes nothing`,
    };
  }
  const m = RE_UNFREEZE_LINE.exec(candidates[0]);
  if (!m) {
    return {
      present: true,
      ok: false,
      malformed:
        `the \`${UNFREEZE_TOKEN}\` line is malformed; the required form is ` +
        `\`${UNFREEZE_LINE}\``,
    };
  }
  if (!isValidIsoDate(m[1])) {
    return {
      present: true,
      ok: false,
      malformed: `\`${m[1]}\` is not a real calendar date`,
    };
  }
  return {
    present: true,
    ok: true,
    date: m[1],
    ticketId: m[2],
    line: candidates[0],
  };
}

/**
 * Judge a staged set against the freeze. Pure: it takes the staged entries,
 * the message text and the tickets directory, and returns the verdict. The
 * real modes and the `--selftest` cases all drive THIS function, so the
 * self-test proves the behaviour the hooks get.
 */
export function evaluateStaged(staged, opts) {
  const hits = staged.filter((e) => isFrozenPath(e.path));
  const waiver = opts.message
    ? parseWaiver(opts.message)
    : { present: false, subjectHasToken: false };
  if (hits.length === 0) {
    return { hits, waiver, refused: false, reason: null };
  }
  if (!waiver.present) {
    return {
      hits,
      waiver,
      refused: true,
      reason:
        `the commit message carries no \`${UNFREEZE_TOKEN}\` waiver line. ` +
        `The required form is:\n         ${UNFREEZE_LINE}\n` +
        `       The waiver must be in the message BODY, not the subject line, ` +
        `and it must name a ticket that records the user's authorization ` +
        `(a table row whose \`${AUTHORIZER_COLUMN}\` cell is exactly ` +
        `\`${AUTHORIZER_VALUE}\`).`,
    };
  }
  if (!waiver.ok) {
    return { hits, waiver, refused: true, reason: waiver.malformed };
  }
  const corroboration = ticketAuthorizes(opts.ticketsDir, waiver.ticketId);
  if (!corroboration.authorized) {
    return { hits, waiver, refused: true, reason: corroboration.reason };
  }
  return { hits, waiver, refused: false, reason: null, corroboration };
}

// ---------------------------------------------------------------------------
// reporting
// ---------------------------------------------------------------------------

const PASS_MESSAGE = [
  'GATE-ONBOARDING-FROZEN PASS: the tenant-onboarding lane is frozen (no staged change to a frozen path).',
  '  FROZEN: the tenant-onboarding lane in apps/web (apps/web/src/app/onboarding/)',
  "  AND the gateway's tenant-journey oracle (apps/gateway/src/tenant-journey/).",
  '  The freeze lifts only when the new home has PROVEN it preserves the path AND the',
  '  user has authorized the removal — the migration landing is not the expiry any more.',
  `  A removal needs a commit-message waiver:\n      ${UNFREEZE_LINE}\n` +
    `  naming a ticket that records the user's authorization (a table row whose\n` +
    `  \`${AUTHORIZER_COLUMN}\` cell is exactly \`${AUTHORIZER_VALUE}\`).`,
].join('\n');

function reportHits(hits, label) {
  console.error(`GATE-ONBOARDING-FROZEN: ${label}`);
  for (const h of hits) {
    console.error(`  ${h.path}${h.status ? `  (${h.status})` : ''}`);
  }
}

function reportRefusal(result) {
  console.error('');
  console.error(
    '================================================================',
    'ONBOARDING-FREEZE GATE — BLOCKED (exit 1)',
    '================================================================',
  );
  console.error(
    '  The tenant-onboarding lane is FROZEN. Nothing was written; the',
  );
  console.error(
    '  index, the working tree and HEAD are exactly as you left them.',
  );
  console.error('');
  reportHits(result.hits, 'staged change(s) to a frozen path:');
  console.error('');
  console.error(`  ${result.reason}`);
  console.error('');
  console.error(
    '  The 2026-10-22 directive is NOT the removal authorization. It froze the lane;',
    '  it did not authorize the removal. Until the user authorizes it, and the new',
    '  home has proven it preserves the path, the lane stays as it is.',
  );
  console.error('');
  console.error(
    '================================================================',
  );
  console.error('');
}

// ---------------------------------------------------------------------------
// main
// ---------------------------------------------------------------------------

const USAGE = [
  'gate-onboarding-frozen.mjs — the tenant-onboarding lane is FROZEN (TKT-277h).',
  '',
  'USAGE:',
  '  node scripts/gate-onboarding-frozen.mjs                    # fail-closed on the staged set',
  '  node scripts/gate-onboarding-frozen.mjs --advisory         # report only, never refuses',
  '  node scripts/gate-onboarding-frozen.mjs --message <path>   # fail-closed, staged set only',
  '  node scripts/gate-onboarding-frozen.mjs --selftest         # the six pinned cases',
  '  node scripts/gate-onboarding-frozen.mjs --help',
  '',
  'WHAT IS FROZEN (path PREFIXES, matched from the start of the path):',
  ...FROZEN_PATH_PREFIXES.map((p) => `  ${p}`),
  `  EXEMPT: ${ADMIN_EXEMPT_PREFIX} — the migration's own destination is never blocked.`,
  "  NOT frozen: apps/gateway/src/oracle-deprecation/ — TKT-277i's instrumentation",
  '  lives OUTSIDE the oracle directory on purpose: the deprecation responder must',
  "  survive the oracle's eventual deletion, and it must stay committable while the",
  '  oracle is frozen. The self-test proves the exemption.',
  '',
  'THE WAIVER (exactly one line, in the commit message BODY):',
  `  ${UNFREEZE_LINE}`,
  `  It is accepted only when the literal \`${UNFREEZE_TOKEN}\` token, the literal`,
  '  `user-authorized` token, a real calendar date and a ticket id are ALL present,',
  '  AND the named ticket carries a table with an `Authorizer` column holding a data',
  `  row whose \`${AUTHORIZER_COLUMN}\` cell is exactly \`${AUTHORIZER_VALUE}\`.`,
  '  The waiver is PATH-GENERAL: one waiver naming an authorized ticket lifts the',
  '  freeze for the frozen paths generally — the apps/web lane AND the gateway',
  '  oracle. There is no second waiver vocabulary and no per-path waiver.',
  '',
  'OPTIONS:',
  '  --message <path>  The commit-message file. Supplies the waiver. A hook that',
  '                    receives it as $1 (commit-msg) passes `--message "$1"`.',
  '                    This phase judges the STAGED SET only: the working-tree',
  "                    condition is reported, so another lane's uncommitted work",
  '                    inside a frozen path cannot block an unrelated commit.',
  '  --advisory        Report every finding, exit 0. This is the pre-commit phase:',
  '                    it has no commit message, so it cannot judge a waiver, and',
  '                    refusing there would leave --no-verify as the only escape.',
  '  --selftest        Run the six pinned cases against fixtures built under the OS',
  "                    temp dir. This repository's tickets are never read.",
  '  --help, -h        This text, exit 0.',
  '',
  'TEST-ONLY SEAM (no hook sets it):',
  '  CSPRNG_ONBOARDING_GATE_FAULT=collect    abort before any check runs',
  '  CSPRNG_ONBOARDING_GATE_FAULT=evaluate   abort after the state is read, before',
  '                               any finding is produced',
  '  Both print the fail-open banner and exit 0. They exist so the fail-open',
  '  posture is demonstrated rather than asserted.',
  '',
  'EXIT:',
  '  0  no finding — or findings were reported under --advisory, or the gate failed',
  '     internally, which is also 0 on purpose: core.hooksPath makes this a shared',
  '     resource, so a gate bug must not be able to block the repository.',
  '  1  at least one finding (the default, fail-closed mode). A finding is a STAGED',
  '     change to a frozen path; the working-tree condition is never a finding.',
  '  2  usage error',
].join('\n');

function parseArgs(argv) {
  const opts = {
    message: null,
    cwd: null,
    advisory: false,
    selftest: false,
  };
  for (let i = 0; i < argv.length; i += 1) {
    const a = argv[i];
    if (a === '--help' || a === '-h') {
      console.log(USAGE);
      process.exit(EXIT_OK);
    } else if (a === '--selftest') {
      opts.selftest = true;
    } else if (a === '--advisory') {
      opts.advisory = true;
    } else if (a === '--message' || a === '--cwd') {
      const value = argv[i + 1];
      if (value === undefined) {
        console.error(`error: ${a} requires a value`);
        process.exit(EXIT_USAGE);
      }
      opts[a.slice(2)] = value;
      i += 1;
    } else {
      console.error(`error: unknown argument: ${a}`);
      console.error(USAGE);
      process.exit(EXIT_USAGE);
    }
  }
  return opts;
}

/** The loud fail-open banner. A silent exit 0 would defeat the purpose. */
function failOpen(err) {
  console.error(
    [
      '',
      '================================================================',
      'ONBOARDING-FREEZE GATE — INTERNAL ERROR, FAILING OPEN (exit 0)',
      '================================================================',
      `  ${err && err.message ? err.message : String(err)}`,
      '  The commit is ALLOWED. Deliberate: core.hooksPath makes this hook',
      '  shared by every lane, so a bug in the gate must not be able to block',
      '  the repository. Nothing was written; the index and HEAD are untouched.',
      '  This is a BUG in scripts/gate-onboarding-frozen.mjs. Report it against',
      '  TKT-277h with the commit you were making.',
      '  To see the findings this run would have reported, re-run with the',
      '  fault removed.',
      '================================================================',
      '',
    ].join('\n'),
  );
}

function main(opts) {
  const cwd = resolve(opts.cwd ?? process.cwd());
  faultPoint('collect');
  const root = repoRoot(cwd);
  const ticketsDir = join(root, 'docs', 'tickets');
  const staged = collectStaged(cwd);
  const message = opts.message ? readMessageFile(opts.message) : null;
  const workingTree = collectWorkingTree(cwd);
  faultPoint('evaluate');

  const result = evaluateStaged(staged, { message, ticketsDir });
  const wtHits = workingTree.filter((e) => isFrozenPath(e.path));

  // A frozen change that a corroborated waiver covers: accepted, and the
  // authorization is named so the record shows WHAT let it through.
  if (result.hits.length > 0 && !result.refused) {
    console.log(
      `GATE-ONBOARDING-FROZEN: waiver accepted — \`${result.waiver.ticketId}\` records ` +
        `the user's authorization (${result.corroboration.file}).`,
    );
    console.log(PASS_MESSAGE);
    process.exit(EXIT_OK);
  }

  // The STAGED set touches a frozen path. This is the finding the message
  // phase enforces and the advisory phase reports.
  if (result.refused) {
    if (opts.advisory) {
      reportHits(result.hits, 'ADVISORY — staged change(s) to a frozen path:');
      console.error(`  ${result.reason}`);
      console.log(
        'GATE-ONBOARDING-FROZEN ADVISORY: reported, NOT enforced in this phase — the ' +
          'commit-msg phase enforces it fail-closed.',
      );
      process.exit(EXIT_OK);
    }
    reportRefusal(result);
    process.exit(EXIT_FINDING);
  }

  // The working-tree condition is a DIAGNOSTIC in EVERY mode: it is reported
  // and it never refuses. The freeze is a commit-time control — the act it
  // stops is a commit that changes a frozen path — and in a shared tree a
  // refusal here would block every lane's commits, including the ones that
  // have nothing to do with the frozen path. See the header comment.
  if (wtHits.length > 0) {
    reportHits(
      wtHits,
      'uncommitted working-tree change(s) under a frozen path (reported only):',
    );
    console.error(
      [
        '  (reported only, never a refusal: the freeze is enforced on the STAGED',
        '   set, which is the commit that would change a frozen path. A working-tree',
        '   hit must not block a commit that does not touch it — in a shared tree',
        '   that would stop every lane in the repository.)',
      ].join('\n'),
    );
  }

  if (opts.advisory) {
    console.log(
      'GATE-ONBOARDING-FROZEN ADVISORY: no staged change to a frozen path (the ' +
        'commit-msg phase enforces this fail-closed).',
    );
  }
  console.log(PASS_MESSAGE);
  process.exit(EXIT_OK);
}

// ---------------------------------------------------------------------------
// the self-test — fixtures under the OS temp dir, never this repository
// ---------------------------------------------------------------------------

function assert(cond, msg) {
  if (!cond) throw new Error(msg);
}

const AUTHORIZED_TICKET = [
  '# Ticket: TKT-900 — self-test fixture (authorized)',
  '',
  '## Removal authorization',
  '',
  '| Date | Authorizer | Scope authorized | Evidence |',
  '| --- | --- | --- | --- |',
  '| 2026-10-22 | user | remove the onboarding lane | the fixture row |',
  '',
].join('\n');

const UNAUTHORIZED_TICKET = [
  '# Ticket: TKT-901 — self-test fixture (not authorized)',
  '',
  '## Removal authorization',
  '',
  '| Date | Authorizer | Scope authorized | Evidence |',
  '| --- | --- | --- | --- |',
  '| — | — | — | No authorization has been given yet. |',
  '',
].join('\n');

/**
 * The six pinned cases. They drive the SAME matcher, waiver parser and
 * corroboration check the real modes drive — the staged list, the message
 * file and the ticket files are fixtures this run builds itself, so the
 * self-test passes whether or not any authorization exists in the corpus.
 *
 * The FIRST FOUR are load-bearing: the existing acceptance criteria grep for
 * their exact strings, so they are printed byte-identically and in the same
 * order. The fifth and sixth were added with the gateway oracle freeze: the
 * oracle is refused (modification AND deletion), and the deprecation
 * responder's path — which lives OUTSIDE the oracle directory on purpose — is
 * proven exempt.
 */
const SELF_TEST_CASES = [
  {
    id: 'apps/admin-exempt',
    what: "a change under `apps/admin/` — the migration's own destination — is NOT refused",
    run(fx) {
      const staged = [
        { status: 'A', path: 'apps/admin/src/app/onboarding/page.tsx' },
      ];
      assert(
        isFrozenPath('apps/admin/src/app/onboarding/page.tsx') === false,
        'the admin exemption did not hold',
      );
      assert(
        isAdminExempt('apps/admin/src/app/onboarding/page.tsx'),
        'not admin-exempt',
      );
      const r = evaluateStaged(staged, {
        message: null,
        ticketsDir: fx.ticketsDir,
      });
      assert(
        r.hits.length === 0,
        `the admin path was hit: ${JSON.stringify(r.hits)}`,
      );
      assert(!r.refused, 'the admin path was refused');
      return 'staged=1 frozen-hits=0 refused=false';
    },
  },
  {
    id: 'frozen-blocked',
    what: 'a frozen-path change (MODIFIED and DELETED) is refused with no waiver',
    run(fx) {
      const staged = [
        { status: 'M', path: 'apps/web/src/app/onboarding/page.tsx' },
        { status: 'D', path: 'apps/web/src/app/onboarding/team/page.tsx' },
      ];
      const r = evaluateStaged(staged, {
        message: null,
        ticketsDir: fx.ticketsDir,
      });
      assert(
        r.hits.length === 2,
        `expected 2 frozen hits, got ${r.hits.length}`,
      );
      assert(r.refused, 'the frozen change was NOT refused');
      assert(!r.waiver.present, 'a waiver was found where there is no message');
      const deleted = r.hits.find((h) => h.status === 'D');
      assert(deleted, 'the DELETED frozen path was not among the hits');
      return 'staged=2 frozen-hits=2 (M + D) refused=true';
    },
  },
  {
    id: 'waiver-required',
    what: 'a waiver naming a ticket with NO recorded user authorization is refused',
    run(fx) {
      const message = readMessageFile(fx.messageUnauthorized);
      const r = evaluateStaged(
        [{ status: 'M', path: 'apps/web/src/app/onboarding/page.tsx' }],
        {
          message,
          ticketsDir: fx.ticketsDir,
        },
      );
      assert(r.waiver.present, 'the waiver line was not parsed');
      assert(
        r.waiver.ok,
        `the waiver line was rejected as malformed: ${r.waiver.malformed}`,
      );
      assert(r.refused, 'a waiver without a corroborating row was ACCEPTED');
      assert(
        /TKT-901/.test(r.reason ?? ''),
        `the refusal does not name the ticket: ${r.reason}`,
      );
      return 'waiver=parsed ticket=TKT-901 corroborated=false refused=true';
    },
  },
  {
    id: 'waiver-accepted',
    what: 'a waiver naming a ticket WITH a recorded user authorization is accepted',
    run(fx) {
      const message = readMessageFile(fx.messageAuthorized);
      const r = evaluateStaged(
        [{ status: 'M', path: 'apps/web/src/app/onboarding/page.tsx' }],
        {
          message,
          ticketsDir: fx.ticketsDir,
        },
      );
      assert(r.waiver.present && r.waiver.ok, 'the waiver line was not parsed');
      assert(
        r.waiver.ticketId === 'TKT-900',
        `wrong ticket: ${r.waiver.ticketId}`,
      );
      assert(
        r.corroboration?.authorized === true,
        'the corroboration row was not found',
      );
      assert(!r.refused, 'a properly corroborated waiver was REFUSED');
      assert(
        r.hits.length === 1,
        `expected 1 frozen hit, got ${r.hits.length}`,
      );
      return 'waiver=parsed ticket=TKT-900 corroborated=true refused=false';
    },
  },
  {
    id: 'oracle-frozen',
    what:
      'the gateway tenant-journey ORACLE is frozen: a MODIFIED and a DELETED ' +
      'oracle path are both refused with no waiver',
    run(fx) {
      const staged = [
        { status: 'M', path: 'apps/gateway/src/tenant-journey/jwt-hook.ts' },
        {
          status: 'D',
          path: 'apps/gateway/src/tenant-journey/tenant-journey.service.ts',
        },
      ];
      assert(
        isFrozenPath('apps/gateway/src/tenant-journey/jwt-hook.ts') === true,
        'the oracle path is not frozen',
      );
      const r = evaluateStaged(staged, {
        message: null,
        ticketsDir: fx.ticketsDir,
      });
      assert(
        r.hits.length === 2,
        `expected 2 frozen hits, got ${r.hits.length}`,
      );
      assert(r.refused, 'the ORACLE change was NOT refused');
      assert(!r.waiver.present, 'a waiver was found where there is no message');
      const deleted = r.hits.find((h) => h.status === 'D');
      assert(deleted, 'the DELETED oracle path was not among the hits');
      // The waiver is PATH-GENERAL: the same corroborated waiver that lifts
      // the apps/web freeze lifts the oracle's. There is no second waiver
      // vocabulary and no per-path waiver.
      const waived = evaluateStaged(staged, {
        message: readMessageFile(fx.messageAuthorized),
        ticketsDir: fx.ticketsDir,
      });
      assert(
        waived.waiver.present && waived.waiver.ok,
        'the waiver line was not parsed',
      );
      assert(
        !waived.refused,
        'a corroborated waiver did NOT lift the oracle freeze',
      );
      return 'staged=2 frozen-hits=2 (M + D) refused=true (waiver lifts it)';
    },
  },
  {
    id: 'deprecation-responder-exempt',
    what:
      "TKT-277i's instrumentation path (`apps/gateway/src/oracle-deprecation/`) " +
      'is NOT frozen, so the deprecation responder commits while the oracle is frozen',
    run(fx) {
      const responder =
        'apps/gateway/src/oracle-deprecation/deprecation.responder.ts';
      const staged = [
        { status: 'A', path: responder },
        {
          status: 'M',
          path: 'apps/gateway/src/oracle-deprecation/oracle-deprecation.module.ts',
        },
      ];
      assert(
        isFrozenPath(responder) === false,
        'the deprecation responder path is frozen',
      );
      // The two paths are SIBLINGS under apps/gateway/src/. The oracle is
      // frozen and the responder is not, which is only true if the frozen
      // prefix is the oracle DIRECTORY and not a broad `apps/gateway/` sweep.
      assert(
        isFrozenPath('apps/gateway/src/tenant-journey/dto.ts') === true,
        'the oracle sibling is not frozen',
      );
      const r = evaluateStaged(staged, {
        message: null,
        ticketsDir: fx.ticketsDir,
      });
      assert(
        r.hits.length === 0,
        `the instrumentation path was hit: ${JSON.stringify(r.hits)}`,
      );
      assert(!r.refused, 'the instrumentation path was refused');
      return 'staged=2 frozen-hits=0 refused=false';
    },
  },
];

/**
 * A throwaway git repository under the OS temp dir, used to prove that the
 * REAL staged collector carries DELETIONS — the removal act this gate governs.
 * The fixture carries a deletion of the apps/web lane AND a deletion of the
 * gateway ORACLE, so the collector is proved against both frozen trees.
 * Nothing in this repository's index, working tree, HEAD or refs is touched.
 */
function gitFixture(label) {
  const root = mkdtempSync(join(tmpdir(), 'gate-onboarding-frozen-git-'));
  git(root, ['init', '-q', '-b', 'main', '.']);
  git(root, ['config', 'user.email', 'gate@example.invalid']);
  git(root, ['config', 'user.name', 'onboarding-freeze gate self-test']);
  git(root, ['config', 'commit.gpgsign', 'false']);
  mkdirSync(join(root, 'apps', 'web', 'src', 'app', 'onboarding'), {
    recursive: true,
  });
  writeFileSync(
    join(root, 'apps', 'web', 'src', 'app', 'onboarding', 'page.tsx'),
    'export default function Page() { return null; }\n',
  );
  mkdirSync(join(root, 'apps', 'gateway', 'src', 'tenant-journey'), {
    recursive: true,
  });
  writeFileSync(
    join(root, 'apps', 'gateway', 'src', 'tenant-journey', 'jwt-hook.ts'),
    'export function extractBearerToken(): string { return ""; }\n',
  );
  git(root, ['add', '-A']);
  git(root, ['commit', '-q', '-m', 'chore: fixture baseline']);
  // Stage the REMOVAL: the files leave the index and the working tree.
  git(root, ['rm', '-q', '--cached', 'apps/web/src/app/onboarding/page.tsx']);
  git(root, [
    'rm',
    '-q',
    '--cached',
    'apps/gateway/src/tenant-journey/jwt-hook.ts',
  ]);
  return { root, label };
}

function selfTest() {
  const root = mkdtempSync(join(tmpdir(), 'gate-onboarding-frozen-'));
  const fx = {};
  let gitFx = null;
  try {
    fx.ticketsDir = join(root, 'docs', 'tickets');
    mkdirSync(fx.ticketsDir, { recursive: true });
    writeFileSync(
      join(fx.ticketsDir, 'TKT-900-selftest-authorized.md'),
      AUTHORIZED_TICKET,
    );
    writeFileSync(
      join(fx.ticketsDir, 'TKT-901-selftest-unauthorized.md'),
      UNAUTHORIZED_TICKET,
    );

    fx.messageAuthorized = join(root, 'message-authorized.txt');
    writeFileSync(
      fx.messageAuthorized,
      'feat(web): remove the onboarding lane\n\n' +
        'Onboarding-Unfreeze: user-authorized 2026-10-22 TKT-900\n',
    );
    fx.messageUnauthorized = join(root, 'message-unauthorized.txt');
    writeFileSync(
      fx.messageUnauthorized,
      'feat(web): remove the onboarding lane\n\n' +
        'Onboarding-Unfreeze: user-authorized 2026-10-22 TKT-901\n',
    );

    let failures = 0;
    for (const c of SELF_TEST_CASES) {
      let ok = true;
      let detail = '';
      try {
        detail = c.run(fx);
      } catch (err) {
        ok = false;
        detail = err.message;
      }
      if (ok) {
        console.log(`SELFTEST PASS ${c.id}`);
      } else {
        failures += 1;
        console.error(`SELFTEST FAIL ${c.id}: ${detail}`);
        console.error(`  case: ${c.what}`);
      }
    }

    // The collector must carry DELETIONS — the removal act this gate governs.
    // The old `--diff-filter=ACM` filter excluded them, so the removal itself
    // slipped past the staged check. This runs the REAL collector against a
    // throwaway repo, so it is the shipped behaviour that is proved. The
    // fixture carries a deletion of the apps/web lane AND a deletion of the
    // gateway ORACLE, so both frozen trees are proved against the real
    // collector.
    try {
      gitFx = gitFixture('deletion');
      const staged = collectStaged(gitFx.root);
      const deleted = staged.find(
        (e) =>
          e.status === 'D' && e.path === 'apps/web/src/app/onboarding/page.tsx',
      );
      assert(
        deleted,
        `the collector did not carry the deletion: ${JSON.stringify(staged)}`,
      );
      const r = evaluateStaged(staged, {
        message: null,
        ticketsDir: fx.ticketsDir,
      });
      assert(r.refused, 'the staged deletion was NOT refused');
      console.error(
        'SELFTEST NOTE deletion-coverage: the real collector carried a staged ' +
          'DELETION of a frozen path and the change was refused',
      );
      const deletedOracle = staged.find(
        (e) =>
          e.status === 'D' &&
          e.path === 'apps/gateway/src/tenant-journey/jwt-hook.ts',
      );
      assert(
        deletedOracle,
        `the collector did not carry the oracle deletion: ${JSON.stringify(staged)}`,
      );
      assert(
        r.hits.some((h) => h.path === deletedOracle.path),
        'the staged ORACLE deletion was not among the refused hits',
      );
      console.error(
        'SELFTEST NOTE oracle-deletion-coverage: the real collector carried a ' +
          'staged DELETION of an ORACLE path and the change was refused',
      );
    } catch (err) {
      failures += 1;
      console.error(`SELFTEST FAIL deletion-coverage: ${err.message}`);
    }
    if (failures > 0) {
      console.error(`SELFTEST FAILED: ${failures} case(s) did not hold`);
      process.exitCode = EXIT_FINDING;
    }
  } finally {
    if (gitFx) rmSync(gitFx.root, { recursive: true, force: true });
    rmSync(root, { recursive: true, force: true });
  }
  process.exit(process.exitCode ?? EXIT_OK);
}

// ---------------------------------------------------------------------------
// entry
// ---------------------------------------------------------------------------

// The self-test runs OUTSIDE the fail-open handler on purpose: a broken
// self-test must not be able to report green by exiting 0.
const options = parseArgs(process.argv.slice(2));

if (options.selftest) {
  selfTest();
} else {
  try {
    main(options);
  } catch (err) {
    failOpen(err);
    process.exit(EXIT_OK);
  }
}
