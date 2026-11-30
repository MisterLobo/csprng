/**
 * 1-1 loop close, direct path (TKT-207g AC1 + AC2, 2026-10-16).
 *
 * Run: `npx nx run @csprng/web-e2e:e2e --skip-nx-cache --grep=rtc-session`
 * on the live single-replica venue (STOP LINE: user authorization required
 * to run services; without the venue this file lists and typechecks but
 * its tests record NOT-RUN).
 *
 * Shape (per the ticket `## Implementation details`): two chromium
 * contexts drive the TKT-207e client against the 207c signaling ingress.
 * Peer A joins first (create-or-get) and peer B joins the same room; both
 * assert the same `router_id`, run real two-way media with inline E2EE,
 * then leave (last leave tears the room down). AC2 re-joins with fresh
 * single-use tickets and proves teardown behaviorally: a different
 * router_id, a fresh TURN mint, and media re-convergence.
 *
 * Tickets are Core-issued, single-use, short-TTL, `(tenant, room, peer)`-
 * bound JWTs consumed from the env (issuance is Core's work, not this
 * file's): `RTC_TICKET_A/B` (room R, first join) and `RTC_TICKET_A2/B2`
 * (room R, re-join — same room, fresh `jti`s). Absent env or an
 * unreachable/refusing venue records NOT-RUN and stops — never a false
 * green, never a false red.
 */

import { test, expect } from '@playwright/test';
import {
  bootPeer,
  browserMissingNotRunReason,
  consumePeer,
  emitMarker,
  ensurePeerDriverBundle,
  freshMediaKeyB64,
  launchPeerPages,
  leavePeer,
  pageErrorNotRunReason,
  readLoopEnv,
  type PeerPages,
} from './rtc-driver/loop-harness';
import {
  MARK_RTP_COUNTERS_NONZERO_BOTH_PEERS,
  MARK_TEARDOWN_FRESH_MINT_ON_REJOIN,
  MARK_TEARDOWN_NO_ORPHANED_WORKER,
  MARK_TEARDOWN_REJOIN_NEW_ROUTER,
  MARK_TWO_PEERS_ONE_ROUTER,
} from './rtc-driver/protocol';

const NEEDED = [
  'RTC_SIGNAL_URL',
  'RTC_TURN_URLS',
  'RTC_TICKET_A',
  'RTC_TICKET_B',
  'RTC_TICKET_A2',
  'RTC_TICKET_B2',
];

test.describe('rtc-session 1-1 loop (TKT-207g AC1/AC2)', () => {
  test.skip(
    ({ browserName }) => browserName !== 'chromium',
    'loop driver runs on chromium only (fake media + encoded streams)',
  );

  // AC1 baseline shared with AC2 in the same serial run (same worker).
  let baselineRouterId = '';
  let baselineTurnDigest = '';
  let baselineSkipped = false;

  async function setup(): Promise<
    | { skipped: true }
    | {
        skipped: false;
        opTimeoutMs: number;
        signalUrl: string;
        turnUrls: string[];
        pages: PeerPages;
      }
  > {
    const { env, missing } = readLoopEnv();
    const own = missing.filter((v) => NEEDED.includes(v));
    if (env === null || own.length > 0) {
      test.skip(
        true,
        `NOT-RUN: no venue authorization or issuance path — missing ${own.length > 0 ? own.join(', ') : missing.join(', ')}`,
      );
      return { skipped: true };
    }
    let bundle: string;
    try {
      bundle = await ensurePeerDriverBundle();
    } catch (e) {
      test.skip(true, `NOT-RUN: driver bundle cannot build — ${String(e)}`);
      return { skipped: true };
    }
    try {
      const pages = await launchPeerPages(bundle);
      return {
        skipped: false,
        opTimeoutMs: env.opTimeoutMs,
        signalUrl: env.signalUrl,
        turnUrls: env.turnUrls,
        pages,
      };
    } catch (e) {
      const reason = browserMissingNotRunReason(e);
      if (reason !== null) {
        test.skip(true, reason);
        return { skipped: true };
      }
      throw e;
    }
  }

  /** Page errors split fail vs NOT-RUN per the STOP LINE. */
  function notRunOrThrow(e: unknown): never {
    const reason = pageErrorNotRunReason(e);
    if (reason !== null) test.skip(true, reason);
    throw e;
  }

  test('AC1: two peers join one router; media flows both ways', async () => {
    test.setTimeout(300_000);
    const s = await setup();
    if (s.skipped) {
      baselineSkipped = true;
      return;
    }
    const { env } = readLoopEnv();
    if (env === null) throw new Error('env vanished after setup gate');
    const keyA2B = freshMediaKeyB64();
    const keyB2A = freshMediaKeyB64();
    const { pages, opTimeoutMs, signalUrl, turnUrls } = s;
    try {
      const [bootA, bootB] = await Promise.all([
        bootPeer(pages.pageA, {
          signalUrl,
          ticket: env.ticketA,
          turnUrls,
          iceTransportPolicy: 'all',
          e2eeSendKeyB64: keyA2B,
          e2eeRecvKeyB64: keyB2A,
          opTimeoutMs,
          label: 'peer-a',
        }).catch((e: unknown) => {
          notRunOrThrow(e);
        }),
        bootPeer(pages.pageB, {
          signalUrl,
          ticket: env.ticketB,
          turnUrls,
          iceTransportPolicy: 'all',
          e2eeSendKeyB64: keyB2A,
          e2eeRecvKeyB64: keyA2B,
          opTimeoutMs,
          label: 'peer-b',
        }).catch((e: unknown) => {
          notRunOrThrow(e);
        }),
      ]);

      // AC1 bar 1: one room, one Router (207c AC7, asserted in-test).
      expect(bootA.routerId).toBeTruthy();
      expect(bootB.routerId).toEqual(bootA.routerId);
      expect(bootA.turnCredentialPresent).toBe(true);
      expect(bootB.turnCredentialPresent).toBe(true);
      expect(bootA.e2eeProbeCiphertext).toBe(true);
      expect(bootB.e2eeProbeCiphertext).toBe(true);
      emitMarker(MARK_TWO_PEERS_ONE_ROUTER);
      baselineRouterId = bootA.routerId;
      baselineTurnDigest = bootA.turnCredentialDigest;

      const [mediaA, mediaB] = await Promise.all([
        consumePeer(pages.pageA, {
          remoteProducerId: bootB.producerId,
          opTimeoutMs,
        }).catch((e: unknown) => {
          notRunOrThrow(e);
        }),
        consumePeer(pages.pageB, {
          remoteProducerId: bootA.producerId,
          opTimeoutMs,
        }).catch((e: unknown) => {
          notRunOrThrow(e);
        }),
      ]);

      // AC1 bar 2: inbound AND outbound RTP non-zero on BOTH peers
      // (207c AC17/AC19 + 207e AC2/AC4, asserted in-test).
      expect(mediaA.outboundBytesSent).toBeGreaterThan(0);
      expect(mediaA.inboundBytesReceived).toBeGreaterThan(0);
      expect(mediaB.outboundBytesSent).toBeGreaterThan(0);
      expect(mediaB.inboundBytesReceived).toBeGreaterThan(0);
      emitMarker(MARK_RTP_COUNTERS_NONZERO_BOTH_PEERS);

      // Leave sequentially for deterministic `remaining` (207c AC8/AC20):
      // first leave keeps the room (revoked false), last destroys it.
      const leaveA = await leavePeer(pages.pageA, opTimeoutMs).catch(
        (e: unknown) => {
          notRunOrThrow(e);
        },
      );
      expect(leaveA.revoked).toBe(false);
      expect(leaveA.remaining).toEqual(1);
      expect(leaveA.transportsDisposed).toEqual(2);
      const leaveB = await leavePeer(pages.pageB, opTimeoutMs).catch(
        (e: unknown) => {
          notRunOrThrow(e);
        },
      );
      expect(leaveB.revoked).toBe(true);
      expect(leaveB.remaining).toEqual(0);
      expect(leaveB.transportsDisposed).toEqual(2);
    } finally {
      await pages.browser.close();
    }
  });

  test('AC2: teardown leaves nothing; rejoin converges on a new router', async () => {
    test.setTimeout(300_000);
    if (baselineSkipped) {
      test.skip(true, 'NOT-RUN: AC1 not-run, no baseline to tear down');
      return;
    }
    if (baselineRouterId === '' || baselineTurnDigest === '')
      throw new Error(
        'AC1 baseline absent (AC1 failed) — cannot evaluate teardown against an unknown router',
      );
    const s = await setup();
    if (s.skipped) return;
    const { env } = readLoopEnv();
    if (env === null) throw new Error('env vanished after setup gate');
    const keyA2B = freshMediaKeyB64();
    const keyB2A = freshMediaKeyB64();
    const { pages, opTimeoutMs, signalUrl, turnUrls } = s;
    try {
      const [bootA, bootB] = await Promise.all([
        bootPeer(pages.pageA, {
          signalUrl,
          ticket: env.ticketA2,
          turnUrls,
          iceTransportPolicy: 'all',
          e2eeSendKeyB64: keyA2B,
          e2eeRecvKeyB64: keyB2A,
          opTimeoutMs,
          label: 'peer-a-rejoin',
        }).catch((e: unknown) => {
          notRunOrThrow(e);
        }),
        bootPeer(pages.pageB, {
          signalUrl,
          ticket: env.ticketB2,
          turnUrls,
          iceTransportPolicy: 'all',
          e2eeSendKeyB64: keyB2A,
          e2eeRecvKeyB64: keyA2B,
          opTimeoutMs,
          label: 'peer-b-rejoin',
        }).catch((e: unknown) => {
          notRunOrThrow(e);
        }),
      ]);

      // AC2 bar 1: the re-join create-or-gets a DIFFERENT router — the old
      // room and Router were destroyed (207c AC8, asserted in-test).
      expect(bootA.routerId).toBeTruthy();
      expect(bootA.routerId).not.toEqual(baselineRouterId);
      expect(bootB.routerId).toEqual(bootA.routerId);
      emitMarker(MARK_TEARDOWN_REJOIN_NEW_ROUTER);

      // AC2 bar 2: the re-join's TURN credential is a fresh mint for the new
      // room — the dead room mints nothing further (207c AC12).
      expect(bootA.turnCredentialDigest).toBeTruthy();
      expect(bootA.turnCredentialDigest).not.toEqual(baselineTurnDigest);
      emitMarker(MARK_TEARDOWN_FRESH_MINT_ON_REJOIN);

      // AC2 bar 3: media re-converges on the new Router with no stale
      // transport or producer state (207c AC20 — behavioral proof; no
      // admin endpoint exists to introspect workers, so convergence IS
      // the no-orphan observation).
      const [mediaA, mediaB] = await Promise.all([
        consumePeer(pages.pageA, {
          remoteProducerId: bootB.producerId,
          opTimeoutMs,
        }).catch((e: unknown) => {
          notRunOrThrow(e);
        }),
        consumePeer(pages.pageB, {
          remoteProducerId: bootA.producerId,
          opTimeoutMs,
        }).catch((e: unknown) => {
          notRunOrThrow(e);
        }),
      ]);
      expect(mediaA.outboundBytesSent).toBeGreaterThan(0);
      expect(mediaA.inboundBytesReceived).toBeGreaterThan(0);
      expect(mediaB.outboundBytesSent).toBeGreaterThan(0);
      expect(mediaB.inboundBytesReceived).toBeGreaterThan(0);
      emitMarker(MARK_TEARDOWN_NO_ORPHANED_WORKER);

      const leaveA = await leavePeer(pages.pageA, opTimeoutMs).catch(
        (e: unknown) => {
          notRunOrThrow(e);
        },
      );
      expect(leaveA.remaining).toEqual(1);
      const leaveB = await leavePeer(pages.pageB, opTimeoutMs).catch(
        (e: unknown) => {
          notRunOrThrow(e);
        },
      );
      expect(leaveB.revoked).toBe(true);
      expect(leaveB.remaining).toEqual(0);
    } finally {
      await pages.browser.close();
    }
  });
});
