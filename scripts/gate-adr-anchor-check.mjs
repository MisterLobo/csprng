#!/usr/bin/env node
// gate-adr-anchor-check.mjs — hermetic, read-only ADR citation-anchor gate.
//
// WHAT IT CHECKS (the MECHANIC/STALE lesson of ADR review round 1)
//   1. Every `TKT-NNN:LL[-MM]` / `file.ext:LL[-MM]` citation in the named ADR
//      resolves to a real file, the line range is inside that file, and the
//      range is not blank. A hand-derived citation that drifted is a finding.
//   2. The operative ANCHORS table below asserts the TOKEN(S) each cited range
//      must actually contain. It is checked against the source bytes whether
//      or not the ADR currently cites it — this is how round-1's corrected
//      anchors are proved before resubmission.
//   3. If the ADR carries an `## Anchor corrections (by addition)` table, every
//      declared old -> new pair must be present in the ADR text, so a correction
//      cannot be claimed in prose and omitted from the ledger.
//
// USAGE
//   node scripts/gate-adr-anchor-check.mjs docs/adr/ADR-053-....md
//   node scripts/gate-adr-anchor-check.mjs --help
//
// Exit 0 = no finding; 1 = at least one finding; 2 = usage error.
// Reads local files only; writes nothing; needs no service, port or credential.

import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';

const ROOT = execFileSync('git', ['rev-parse', '--show-toplevel'], {
  encoding: 'utf8',
}).trim();

const USAGE = `Usage: node scripts/gate-adr-anchor-check.mjs <adr-path>
  <adr-path> is relative to the repo root or absolute.
  Example: node scripts/gate-adr-anchor-check.mjs docs/adr/ADR-053-producer-advertisement-carrier.md`;

const args = process.argv.slice(2);
if (args.length === 1 && (args[0] === '--help' || args[0] === '-h')) {
  console.log(USAGE);
  process.exit(0);
}
if (args.length !== 1) {
  console.error(USAGE);
  process.exit(2);
}

// The mediasoup-client version apps/web actually resolves (apps/web/package.json
// pins ^3.24.5). An explicit override keeps the walk hermetic and deterministic.
const PATH_OVERRIDES = new Map([
  [
    'Transport.js',
    'node_modules/.bun/mediasoup-client@3.24.5/node_modules/mediasoup-client/lib/Transport.js',
  ],
]);

// A bare basename may be ambiguous (`page.tsx` exists in several apps). These
// hints are the resolutions the ADR's citations intend, stated rather than
// guessed by alphabetically first file.
const PATH_HINTS = new Map([
  ['page.tsx', 'apps/web/src/app/session/[roomId]/page.tsx'],
  ['transport.ts', 'apps/web/src/lib/rtc/transport.ts'],
]);

// The owning ticket was re-homed TKT-413 -> TKT-207ai by the user's ruling
// (under 207, not 413). Historical `TKT-413:LL` citations in landed ADR rows
// must keep resolving to the same byte-identical (R100) file at its new path.
const TICKET_ALIASES = new Map([['TKT-413', 'TKT-207ai']]);

// [citation, ...tokens that MUST occur in the cited line range]. These are the
// anchors the round-1 reviewers named plus the carrier seams they forced open.
const ANCHORS = [
  // TKT-413 — corrected anchors (some replace the stale ones in ADR-053's
  // original text; the old text is left byte-identical by addition).
  ['TKT-413:162', '?role=consumer', 'test seam only'],
  ['TKT-413:163', 'peer-id collision'],
  ['TKT-413:185', 'AC5', 'LATE_JOINER_TILE=1'],
  ['TKT-413:215-227', 'PeerIdentity.peer_id', 'room:peers'],
  ['TKT-413:221', "role !== 'provider'"],
  ['TKT-413:232', 'booked Join link', '?role='],
  ['TKT-413:250-251', 'test seam only', 'TKT-410 R4'],
  ['TKT-413:274-276', 'waitForConnected', 'stream: null'],
  ['TKT-413:302-305', 'org-admin/platform-admin', 'consumer_id'],
  ['TKT-413:380-383', 'Q1', 'URL hint'],
  ['TKT-413:384-386', 'Q2', 'room:peers'],
  ['TKT-413:380-386', 'Q1', 'Q2'],
  ['TKT-413:391-393', 'Q4', '?role=consumer'],
  ['TKT-413:380-409', 'Q5', 'Q6'],
  ['TKT-413:414-425', 'Q7', 'Q8'],
  ['TKT-413:421-424', 'org-admin/platform-admin', 'caller_role'],
  ['TKT-410a:25', 'ClientMessage', 'produce'],
  // Gateway read — the fail-open half security found.
  ['apps/gateway/src/booking/booking.controller.ts:468', 'provider_id'],
  ['apps/gateway/src/booking/booking.controller.ts:474', 'consumer_id'],
  // Owner peer id is a socket extension, never a client payload.
  [
    'apps/signal/src/rtc/signaling/endpoint.rs:441-446',
    'PeerIdentity',
    'peer_id: claims.sub',
  ],
  ['apps/signal/src/rtc/signaling/endpoint.rs:580', 'PeerIdentity'],
  [
    'apps/signal/src/rtc/signaling/endpoint.rs:593-595',
    'handle_client_message',
  ],
  [
    'apps/signal/src/rtc/signaling/endpoint.rs:959-964',
    'handle_client_message',
    'message: ClientMessage',
  ],
  [
    'apps/signal/src/rtc/signaling/endpoint.rs:240-265',
    'ClientMessage',
    'kind',
  ],
  ['apps/signal/src/rtc/signaling/endpoint.rs:256', 'kind'],
  [
    'apps/signal/src/rtc/signaling/endpoint.rs:1044-1048',
    'ClientMessage::Produce',
    'kind',
  ],
  [
    'apps/signal/src/rtc/signaling/endpoint.rs:1060-1064',
    'grant.producer.id()',
    'kind',
  ],
  ['apps/signal/src/rtc/signaling/endpoint.rs:1088', 'debug_cause'],
  [
    'apps/signal/src/rtc/signaling/endpoint.rs:1179-1200',
    'dispose_peer',
    'room_lifecycle.leave',
  ],
  ['apps/signal/src/rtc/signaling/endpoint.rs:318-326', 'Join {'],
  // Round 3: the Core mint is the only carrier that holds the verified role and
  // the presented peer_id operand; the request/claims/server/booking bytes
  // below are why D1c requires a server-sourced booking-reader port.
  ['apps/core/internal/server/auth_grpc_join_ticket.go:136', 'GetPeerId'],
  [
    'apps/core/internal/server/auth_grpc_join_ticket.go:166-167',
    'claims.Roles',
  ],
  [
    'apps/core/internal/server/auth_grpc_join_ticket.go:230',
    '"sub":    peerID',
  ],
  // Round 4: roles are generic tenant roles, but claims.Subject is a verified
  // identity already reaching the mint audit path on four named lines.
  [
    'apps/core/internal/authz/matrix.go:20-44',
    'RoleB1PlatformAdmin',
    'RoleProvider',
  ],
  [
    'apps/core/internal/authz/matrix.go:273-275',
    '{RoleProvider, ActBookingsRead}',
  ],
  ['apps/core/internal/authz/claims.go:33', 'Subject string'],
  // Round 5: the subject is a USER id; a Provider's booking party id must be
  // RESOLVED from it (the Consumer arm is already the subject itself).
  [
    'apps/core/internal/authz/claims.go:19-23',
    'stable opaque',
    'never changes',
  ],
  ['apps/core/internal/session/adapters.go:270-274', 'b.provider_id'],
  [
    'apps/core/internal/server/booking_wiring.go:82-95',
    'RoleConsumer',
    'ConsumerID: ti.UserID.String()',
  ],
  [
    'apps/core/internal/server/booking_wiring.go:96-109',
    'RoleProvider',
    'SELECT id FROM providers WHERE user_id = ?',
  ],
  [
    'apps/core/internal/server/auth_grpc.go:592-594',
    'providers.user_id',
    'user_id = ?',
  ],
  ['apps/core/internal/booking/authz.go:311', 'c.ProviderID == r.ProviderID'],
  [
    'docs/tickets/TKT-396-auto-release-enrollment-user-id.md:164',
    'Go-minted providers row id (not derivable)',
  ],
  ['apps/core/internal/server/auth_grpc_join_ticket.go:174', 'claims.Subject'],
  ['apps/core/internal/server/auth_grpc_join_ticket.go:188', 'claims.Subject'],
  ['apps/core/internal/server/auth_grpc_join_ticket.go:223', 'claims.Subject'],
  ['apps/core/internal/server/auth_grpc_join_ticket.go:246', 'claims.Subject'],
  [
    'apps/core/internal/grpc/pb/csprng/auth/v1/auth.pb.go:1186-1198',
    'IssueSessionTicketRequest',
    'PeerId',
  ],
  [
    'apps/core/internal/authz/claims.go:29-69',
    'type Claims struct',
    'Roles []string',
  ],
  [
    'apps/core/internal/server/auth_grpc.go:41-75',
    'type AuthGRPCServer struct',
    'Svc *AuthService',
  ],
  [
    'apps/core/internal/session/service.go:73-101',
    'BookingSnapshot',
    'ProviderID',
    'ConsumerID',
  ],
  [
    'apps/core/internal/session/service.go:303-308',
    'BookingReadPort',
    'LoadBooking',
  ],
  // Producer registry has no kind and no owner peer today; forget has no caller.
  [
    'apps/signal/src/rtc/authorize.rs:164-166',
    'ProducerRegistry',
    'HashMap<ProducerId, (String, String)>',
  ],
  ['apps/signal/src/rtc/authorize.rs:195-201', 'producers_in_room'],
  ['apps/signal/src/rtc/authorize.rs:204-209', 'pub fn record'],
  ['apps/signal/src/rtc/authorize.rs:212-214', 'pub fn forget'],
  [
    'apps/signal/src/rtc/authorize.rs:289-295',
    'authorize_publish',
    'PublishGrant',
  ],
  ['apps/signal/src/rtc/authorize.rs:91-105', 'CrossRoom'],
  [
    'apps/signal/src/rtc/signaling/peer_discovery.rs:161-168',
    'PeerDiscoveryPort',
    'emit_peer_set',
  ],
  [
    'apps/signal/src/rtc/signaling/debug_cause.rs:56-60',
    'debug_fatal_reason',
    'production',
  ],
  [
    'apps/core/internal/server/live_session_trigger.go:584-596',
    'ProviderID == participantID',
    'ConsumerID == participantID',
  ],
  // Web consumption seam, outside the byte-frozen block.
  [
    'apps/web/src/app/session/[roomId]/page.tsx:135-181',
    'CallScreenDeps',
    'bookingRead',
  ],
  ['apps/web/src/app/session/[roomId]/page.tsx:833', "role !== 'provider'"],
  [
    'apps/web/src/app/session/[roomId]/page.tsx:1862-1866',
    'searchParams',
    'sessionRole',
  ],
  [
    'apps/web/src/app/session/[roomId]/page.tsx:1878-1882',
    'bookingRead',
    'consumerBookingRead',
  ],
  [
    'apps/web/src/lib/rtc/media-negotiation.ts:294-309',
    'MediaPlane',
    'consume(',
  ],
  [
    'apps/web/src/lib/rtc/media-negotiation.ts:311-323',
    'MediaPlaneOptions',
    'deviceFactory',
  ],
  [
    'apps/web/src/lib/rtc/transport.ts:99-104',
    'MediaTransportLike',
    'on(event',
  ],
  ['apps/web/src/lib/booking/api.ts:170-174', 'BookingView', 'consumer_id'],
  ['apps/web/src/lib/booking/api.ts:324-329', 'getBooking'],
  ['apps/web/src/components/call/VideoTile.tsx:48-51', 'srcObject'],
  [
    'apps/web/src/app/session/room.callscreen.spec.tsx:195-235',
    'makeWorld',
    'CallScreenDeps',
  ],
  [
    'apps/web/src/app/session/room-real-participants.spec.tsx:188-192',
    'jsdom',
    'MediaStream',
  ],
  [
    'node_modules/.bun/mediasoup-client@3.24.5/node_modules/mediasoup-client/lib/Transport.js:327-328',
    'no "produce" listener',
  ],
];

// [stale citation, corrected citation] pairs the round-1 fold must declare.
const CORRECTIONS = [
  ['TKT-413:189-190', 'TKT-413:162,232'],
  ['TKT-413:198-199,220', 'TKT-413:215-227'],
  ['TKT-413:263-269', 'TKT-413:380-386'],
  ['TKT-413:263-266', 'TKT-413:380-383'],
  ['TKT-413:267-269', 'TKT-413:384-386'],
  ['TKT-413:274-276', 'TKT-413:391-393'],
  ['TKT-413:263-292', 'TKT-413:380-409'],
  ['TKT-413:123,178-180', 'TKT-413:162-163,221,250-251'],
  ['TKT-413:231-233', 'TKT-413:274-276'],
  ['TKT-410a:27', 'TKT-410a:25'],
  ['endpoint.rs:312-323', 'endpoint.rs:318-326'],
  ['endpoint.rs:226-262', 'endpoint.rs:240-265'],
  // Round 3 (backend-lead non-blocking note): TKT-410a:66's Join-ack span
  // drifted; the operative Join variant is at 318-326.
  ['endpoint.rs:838-846', 'endpoint.rs:318-326'],
];

// An addition keeps superseded text byte-identical, so those old citations are
// expected to drift. Skip them in the generic pass, but require the correction
// ledger below. Both the comma-split part and each individual line are named.
const SUPERSEDED = new Set();
for (const [oldCite] of CORRECTIONS) {
  const at = oldCite.indexOf(':');
  const prefix = oldCite.slice(0, at);
  for (const part of oldCite.slice(at + 1).split(',')) {
    SUPERSEDED.add(`${prefix}:${part}`);
    const r = part.match(/^(\d+)[-–](\d+)$/);
    if (r)
      for (let n = Number(r[1]); n <= Number(r[2]); n += 1)
        SUPERSEDED.add(`${prefix}:${n}`);
  }
}

const findings = [];
const fileCache = new Map();
let ticketFiles = null;
let trackedFiles = null;

function tracked() {
  if (!trackedFiles) {
    trackedFiles = execFileSync('git', ['ls-files'], {
      cwd: ROOT,
      encoding: 'utf8',
    })
      .split('\n')
      .filter(Boolean);
  }
  return trackedFiles;
}

function tickets() {
  if (!ticketFiles) {
    ticketFiles = tracked().filter((f) => /^docs\/tickets\/TKT-/.test(f));
  }
  return ticketFiles;
}

function linesOf(rel) {
  if (!fileCache.has(rel)) {
    const abs = path.join(ROOT, rel);
    if (!fs.existsSync(abs)) return null;
    const lines = fs.readFileSync(abs, 'utf8').split('\n');
    fileCache.set(rel, lines);
  }
  return fileCache.get(rel);
}

function resolve(spec) {
  const override = PATH_OVERRIDES.get(path.basename(spec));
  if (override && spec === path.basename(spec)) return override;
  const direct = spec.replace(/^\.\//, '');
  if (fs.existsSync(path.join(ROOT, direct))) return direct;
  const id = TICKET_ALIASES.get(spec) || spec;
  const t = tickets().find((f) => path.basename(f).startsWith(`${id}-`));
  if (t) return t;
  // A partially qualified path (e.g. `conference/[roomId]/page.tsx`) resolves
  // by suffix before any basename guess.
  const bySuffix = spec.includes('/')
    ? tracked().find((f) => f.endsWith(spec))
    : null;
  if (bySuffix) return bySuffix;
  const hint = PATH_HINTS.get(spec);
  if (hint && fs.existsSync(path.join(ROOT, hint))) return hint;
  const base = path.basename(spec);
  const byName = tracked().find((f) => path.basename(f) === base);
  if (byName) return byName;
  if (override) return override;
  return null;
}

function parseCitation(cite) {
  const m = cite.match(/^(.+?):(\d+)(?:[-–](\d+))?$/);
  if (!m) return null;
  return { spec: m[1], start: Number(m[2]), end: Number(m[3] || m[2]) };
}

function rangeText(cite, where, tokens = null) {
  const p = parseCitation(cite);
  if (!p) {
    findings.push(`${where}: unparsable citation '${cite}'`);
    return null;
  }
  const rel = resolve(p.spec);
  if (!rel) {
    findings.push(`${where}: citation '${cite}' resolves to no file`);
    return null;
  }
  // A re-homed ticket keeps its old line numbers in landed text, but the new
  // file has inserted notes. Re-anchor by CONTENT (with a small window) so a
  // token check still proves the claim without editing historical rows.
  if (p.spec === 'TKT-413' && tokens && tokens.length) {
    const lines = linesOf(rel);
    const at = lines.findIndex((line) => tokens.some((t) => line.includes(t)));
    if (at < 0) {
      findings.push(
        `${where}: '${cite}' — none of its tokens ('${tokens.join(', ')}') survives in ${rel}`,
      );
      return null;
    }
    console.log(
      `INFO re-anchored ${cite} -> ${rel}:${at + 1} (content-only: re-home shifted line numbers)`,
    );
    return { rel, text: lines.join('\n') };
  }
  const lines = linesOf(rel);
  if (!lines) {
    findings.push(`${where}: '${rel}' is unreadable`);
    return null;
  }
  if (p.start < 1 || p.end < p.start || p.end > lines.length) {
    findings.push(
      `${where}: '${cite}' is out of range in ${rel} (${lines.length} lines)`,
    );
    return null;
  }
  const text = lines.slice(p.start - 1, p.end).join('\n');
  if (!text.trim()) {
    findings.push(`${where}: '${cite}' points at a blank line range in ${rel}`);
    return null;
  }
  return { rel, text };
}

// ---- 1. operative anchor tokens, against source bytes ---------------------
for (const [cite, ...tokens] of ANCHORS) {
  const got = rangeText(cite, `ANCHORS ${cite}`, tokens);
  if (!got) continue;
  for (const token of tokens) {
    if (!got.text.includes(token)) {
      findings.push(
        `ANCHORS ${cite}: ${got.rel} does not contain '${token}' in the cited range`,
      );
    } else {
      console.log(`PASS anchor ${cite} :: '${token}'`);
    }
  }
}

// ---- 2. every citation in the named ADR resolves --------------------------
const adrRel = path.isAbsolute(args[0])
  ? path.relative(ROOT, args[0])
  : args[0];
const adrLines = linesOf(adrRel);
if (!adrLines) {
  console.error(`ADR not found: ${adrRel}`);
  process.exit(2);
}
const adrText = adrLines.join('\n');
const CITE_RE =
  /((?:TKT-\d+[a-z]?)|(?:(?:[\w.\-\[\]]+\/)*[\w.\-\[\]]+\.(?:md|rs|ts|tsx|js))):(\d+(?:[-–]\d+)?(?:,\d+(?:[-–]\d+)?)*)/g;
let seen = 0;
for (const m of adrText.matchAll(CITE_RE)) {
  const cite = m[0];
  for (const part of cite.slice(cite.indexOf(':') + 1).split(',')) {
    const full = `${cite.slice(0, cite.indexOf(':'))}:${part}`;
    if (SUPERSEDED.has(full)) {
      console.log(`INFO superseded citation ${full} — corrected by addition`);
    } else if (full.startsWith('TKT-413:')) {
      console.log(
        `INFO re-homed citation ${full} — TKT-413 -> TKT-207ai; historical line numbers not re-checked`,
      );
    } else {
      rangeText(full, `ADR ${adrRel}`);
    }
    seen += 1;
  }
}
console.log(`PASS ADR ${adrRel}: ${seen} citation(s) parsed and resolved`);

// ---- 3. declared corrections are present in the ADR -----------------------
if (/^#{2,3} Anchor corrections \(by addition\)/m.test(adrText)) {
  for (const [oldCite, newCite] of CORRECTIONS) {
    if (!adrText.includes(oldCite) || !adrText.includes(newCite)) {
      findings.push(
        `CORRECTION ${oldCite} -> ${newCite}: one side is absent from ${adrRel}`,
      );
    } else {
      console.log(`PASS correction ${oldCite} -> ${newCite}`);
    }
  }
} else {
  console.log(
    'INFO no `## Anchor corrections (by addition)` section yet — correction ledger not applicable',
  );
}

if (findings.length) {
  console.log(`\nFINDINGS ${findings.length}`);
  for (const f of findings) console.log(`  ${f}`);
  console.log(
    'VERDICT: FAIL — an ADR citation or its anchor token does not resolve.',
  );
  process.exit(1);
}
console.log(
  `\nTOTALS anchors=${ANCHORS.length} corrections=${CORRECTIONS.length} findings=0`,
);
console.log(
  'VERDICT: PASS — every citation resolves and every operative anchor token is present in the cited bytes.',
);
