/**
 * TKT-207ap — hermetic RTP stats diagnostic (no venue, no service, no
 * getUserMedia). Every report is a plain scripted object with opaque ids that
 * must never reach the log. The log is an injected spy, never console.
 */

import {
  classifyRtpStats,
  createDevRtpStatsProbe,
  type StatsProbeTransport,
} from './rtp-stats-probe';

const emittedMarkers: string[] = [];

/** Print one four-space marker, guarded to be emitted EXACTLY once. */
function emitMarkerOnce(marker: string): void {
  const line = `    ${marker}=1\n`;
  expect(emittedMarkers.filter((entry) => entry === line)).toHaveLength(0);
  emittedMarkers.push(line);
  process.stdout.write(line);
  expect(emittedMarkers.filter((entry) => entry === line)).toHaveLength(1);
}

function outboundReport(bytesSent: number, packetsSent: number): unknown {
  return [
    {
      type: 'outbound-rtp',
      id: 'opaque-outbound-id',
      bytesSent,
      packetsSent,
    },
  ];
}

function inboundReport(
  bytesReceived: number,
  packetsReceived: number,
): unknown {
  return [
    {
      type: 'inbound-rtp',
      id: 'opaque-inbound-id',
      bytesReceived,
      packetsReceived,
    },
  ];
}

function transportReport(dtlsState: string): unknown {
  return [
    {
      type: 'transport',
      id: 'opaque-transport-id',
      dtlsState,
      candidatePair: { state: 'succeeded' },
    },
  ];
}

function fakeTransport(report: unknown): StatsProbeTransport {
  return { getStats: async () => report };
}

/** Drive the probe through BOTH injected fakes; return its logged payload. */
async function sampleWith(
  sendReport: unknown,
  recvReport: unknown,
): Promise<Record<string, unknown>> {
  const log: jest.Mock = jest.fn();
  const probe = createDevRtpStatsProbe(
    fakeTransport(sendReport),
    fakeTransport(recvReport),
    true,
    log,
  );
  await probe.sample();
  expect(log).toHaveBeenCalledTimes(1);
  expect(log).toHaveBeenCalledWith('[rtc-diag] rtp_stats', expect.any(Object));
  const payload = log.mock.calls[0][1] as Record<string, unknown>;
  expect(JSON.stringify(payload)).not.toContain('opaque-');
  expect(
    Object.values(payload).every(
      (value) => typeof value === 'number' || typeof value === 'boolean',
    ),
  ).toBe(true);
  return payload;
}

const ALL_QUIET = {
  sendSilent: false,
  recvSilent: false,
  dtlsIncomplete: false,
};

describe('RTP stats diagnostic probe (TKT-207ap)', () => {
  it('classifies why a receiver sees no RTP (RTP_STATS_PROBE)', async () => {
    // 1. Outbound counters present and zero -> the SENDER is silent.
    const sendSide = await sampleWith(outboundReport(0, 0), {});
    expect(sendSide).toEqual(
      expect.objectContaining({
        sendSilent: true,
        recvSilent: false,
        dtlsIncomplete: false,
      }),
    );
    emitMarkerOnce('RTP_SILENT_SEND_SIDE');

    // 2. Outbound carries traffic, inbound counters are zero -> RECEIVER side.
    const recvSide = await sampleWith(
      outboundReport(120, 3),
      inboundReport(0, 0),
    );
    expect(recvSide).toEqual(
      expect.objectContaining({
        sendSilent: false,
        recvSilent: true,
        dtlsIncomplete: false,
      }),
    );
    emitMarkerOnce('RTP_SILENT_RECV_SIDE');

    // 3. A closed DTLS state is an incomplete transport, not a media verdict.
    const dtlsSide = await sampleWith(
      outboundReport(120, 3),
      transportReport('closed'),
    );
    expect(dtlsSide).toEqual(
      expect.objectContaining({
        sendSilent: false,
        recvSilent: false,
        dtlsIncomplete: true,
      }),
    );
    emitMarkerOnce('DTLS_INCOMPLETE');

    // 4. No stats shape -> fail closed, no false silence/DTLS claim.
    expect(classifyRtpStats(null, {})).toEqual(ALL_QUIET);
    expect(classifyRtpStats({ unrelated: 1 }, [1, 'not-a-stat'])).toEqual(
      ALL_QUIET,
    );

    // Default debug=false: no call to the sink at all.
    const quietLog: jest.Mock = jest.fn();
    const quiet = createDevRtpStatsProbe(
      fakeTransport(outboundReport(0, 0)),
      fakeTransport(inboundReport(0, 0)),
      false,
      quietLog,
    );
    await quiet.sample();
    expect(quietLog).not.toHaveBeenCalled();

    emitMarkerOnce('RTP_STATS_PROBE');
  });
});
