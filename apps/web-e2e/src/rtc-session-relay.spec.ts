/**
 * 1-1 loop close, relay-only path (TKT-207g AC5, 2026-10-16).
 *
 * Run: `npx nx run @csprng/web-e2e:e2e --skip-nx-cache --grep=rtc-session-relay`
 * on the live single-replica venue (STOP LINE: user authorization required
 * to run services; without the venue this file lists and typechecks but
 * its test records NOT-RUN).
 *
 * Shape (per the ticket `## Implementation details`): the same two-peer
 * loop as `rtc-session.spec.ts`, but both peers set
 * `iceTransportPolicy: "relay"`. The spec reads each peer's selected ICE
 * candidate pair and asserts the local type is `relay` — a direct path
 * cannot satisfy that marker, so coturn's acceptance of the
 * signaling-minted credential (207c AC9/AC11 hermetic; 207f AC2/AC8 venue
 * coturn) is a mechanical observation needing no pod exec.
 *
 * Tickets are Core-issued, single-use, `(tenant, room, peer)`-bound JWTs
 * for a dedicated relay room: `RTC_RELAY_TICKET_A/B`. Absent env or an
 * unreachable/refusing venue records NOT-RUN and stops.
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
} from './rtc-driver/loop-harness';
import {
  MARK_RELAY_PAIR_TYPE_RELAY_BOTH_PEERS,
  MARK_RELAY_RTP_COUNTERS_NONZERO_BOTH_PEERS,
} from './rtc-driver/protocol';

const NEEDED = [
  'RTC_SIGNAL_URL',
  'RTC_TURN_URLS',
  'RTC_RELAY_TICKET_A',
  'RTC_RELAY_TICKET_B',
];

test.describe('rtc-session-relay 1-1 loop (TKT-207g AC5)', () => {
  test.skip(
    ({ browserName }) => browserName !== 'chromium',
    'loop driver runs on chromium only (fake media + encoded streams)',
  );

  test('AC5: relay-only session carries media through coturn', async () => {
    test.setTimeout(300_000);
    const { env, missing } = readLoopEnv();
    const own = missing.filter((v) => NEEDED.includes(v));
    if (env === null || own.length > 0) {
      test.skip(
        true,
        `NOT-RUN: no venue authorization or issuance path — missing ${own.length > 0 ? own.join(', ') : missing.join(', ')}`,
      );
      return;
    }

    function notRunOrThrow(e: unknown): never {
      const reason = pageErrorNotRunReason(e);
      if (reason !== null) test.skip(true, reason);
      throw e;
    }

    let bundle: string;
    try {
      bundle = await ensurePeerDriverBundle();
    } catch (e) {
      test.skip(true, `NOT-RUN: driver bundle cannot build — ${String(e)}`);
      return;
    }
    let pages;
    try {
      pages = await launchPeerPages(bundle);
    } catch (e) {
      const reason = browserMissingNotRunReason(e);
      if (reason !== null) {
        test.skip(true, reason);
        return;
      }
      throw e;
    }

    const keyA2B = freshMediaKeyB64();
    const keyB2A = freshMediaKeyB64();
    const { opTimeoutMs, signalUrl, turnUrls } = env;
    try {
      const [bootA, bootB] = await Promise.all([
        bootPeer(pages.pageA, {
          signalUrl,
          ticket: env.relayTicketA,
          turnUrls,
          iceTransportPolicy: 'relay',
          e2eeSendKeyB64: keyA2B,
          e2eeRecvKeyB64: keyB2A,
          opTimeoutMs,
          label: 'relay-a',
        }).catch((e: unknown) => {
          notRunOrThrow(e);
        }),
        bootPeer(pages.pageB, {
          signalUrl,
          ticket: env.relayTicketB,
          turnUrls,
          iceTransportPolicy: 'relay',
          e2eeSendKeyB64: keyB2A,
          e2eeRecvKeyB64: keyA2B,
          opTimeoutMs,
          label: 'relay-b',
        }).catch((e: unknown) => {
          notRunOrThrow(e);
        }),
      ]);

      // Precondition (no marker): both relay peers share one room/Router.
      expect(bootA.routerId).toBeTruthy();
      expect(bootB.routerId).toEqual(bootA.routerId);
      expect(bootA.turnCredentialPresent).toBe(true);
      expect(bootB.turnCredentialPresent).toBe(true);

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

      // AC5 bar 1: selected ICE pair is `relay` on BOTH peers (local type —
      // each peer's send path traverses its own TURN allocation, so this
      // observes coturn acceptance of the signaling-minted credential).
      expect(mediaA.selectedLocalCandidateType).toEqual('relay');
      expect(mediaB.selectedLocalCandidateType).toEqual('relay');
      emitMarker(MARK_RELAY_PAIR_TYPE_RELAY_BOTH_PEERS);

      // AC5 bar 2: the relayed session carries media both ways.
      expect(mediaA.outboundBytesSent).toBeGreaterThan(0);
      expect(mediaA.inboundBytesReceived).toBeGreaterThan(0);
      expect(mediaB.outboundBytesSent).toBeGreaterThan(0);
      expect(mediaB.inboundBytesReceived).toBeGreaterThan(0);
      emitMarker(MARK_RELAY_RTP_COUNTERS_NONZERO_BOTH_PEERS);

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
