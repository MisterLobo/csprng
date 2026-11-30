/**
 * TKT-207ap dev-only RTP stats measurement seam.
 *
 * The classifier is deliberately shape-agnostic: `getStats()` on a native
 * transport may hand back an array, a Map-like RTCStatsReport, or a plain
 * object keyed by opaque stat id. Every field is read structurally from
 * `unknown`; no mediasoup-client type is imported or assumed. When a field is
 * absent the classifier FAILS CLOSED — it never claims silence from a report
 * it cannot actually read.
 *
 * Nothing here touches signaling, the wire, or media state. The probe only
 * logs booleans and counts (no ids, no error messages, no PII), and only when
 * its `debug` argument is explicitly enabled.
 */

/** Minimal structural view of a transport that can report RTC stats. */
export interface StatsProbeTransport {
  readonly getStats?: () => Promise<unknown>;
}

/** The three diagnostic answers. All false means "no claim". */
export interface RtpStatsClassification {
  readonly sendSilent: boolean;
  readonly recvSilent: boolean;
  readonly dtlsIncomplete: boolean;
}

/** Injectable sink — the hermetic suite spies on this, never on console. */
export type RtpStatsLog = (
  message: string,
  payload: Record<string, unknown>,
) => void;

interface StatFields {
  readonly outbound: number[];
  readonly inbound: number[];
  readonly dtlsStates: string[];
  readonly pairStates: string[];
}

interface StatsSummary {
  readonly classification: RtpStatsClassification;
  readonly outboundSamples: number;
  readonly inboundSamples: number;
  readonly transportSamples: number;
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

/** Flatten any of the common RTCStats-like containers into entry values. */
function statEntries(report: unknown): unknown[] {
  if (Array.isArray(report)) return report;
  if (!isObject(report)) return [];
  // A bare single stat object, not a report container.
  if (typeof report.type === 'string') return [report];
  const values = report.values;
  if (typeof values === 'function') {
    try {
      const iterator = values.call(report) as unknown;
      if (Array.isArray(iterator)) return iterator;
      if (
        isObject(iterator) &&
        typeof (iterator as { next?: unknown }).next === 'function'
      ) {
        return Array.from(iterator as unknown as Iterable<unknown>);
      }
    } catch {
      return [];
    }
  }
  // Plain `{ [opaqueId]: stat }` object.
  return Object.values(report);
}

function numericField(
  stat: Record<string, unknown>,
  key: string,
): number | undefined {
  const value = stat[key];
  return typeof value === 'number' && Number.isFinite(value)
    ? value
    : undefined;
}

function readFields(report: unknown): StatFields {
  const fields: {
    outbound: number[];
    inbound: number[];
    dtlsStates: string[];
    pairStates: string[];
  } = { outbound: [], inbound: [], dtlsStates: [], pairStates: [] };
  for (const entry of statEntries(report)) {
    if (!isObject(entry)) continue;
    switch (entry.type) {
      case 'outbound-rtp':
        for (const key of ['bytesSent', 'packetsSent']) {
          const value = numericField(entry, key);
          if (value !== undefined) fields.outbound.push(value);
        }
        break;
      case 'inbound-rtp':
        for (const key of ['bytesReceived', 'packetsReceived']) {
          const value = numericField(entry, key);
          if (value !== undefined) fields.inbound.push(value);
        }
        break;
      case 'transport': {
        const dtls = entry.dtlsState;
        if (typeof dtls === 'string') fields.dtlsStates.push(dtls);
        const pair = entry.candidatePair;
        if (isObject(pair) && typeof pair.state === 'string') {
          fields.pairStates.push(pair.state);
        } else if (typeof pair === 'string') {
          fields.pairStates.push(pair);
        }
        break;
      }
      case 'candidate-pair': {
        const state = entry.state;
        if (typeof state === 'string') fields.pairStates.push(state);
        break;
      }
      default:
        break;
    }
  }
  return fields;
}

function summarize(sendStats: unknown, recvStats: unknown): StatsSummary {
  const send = readFields(sendStats);
  const recv = readFields(recvStats);
  const outbound = [...send.outbound, ...recv.outbound];
  const inbound = [...send.inbound, ...recv.inbound];
  const dtlsStates = [...send.dtlsStates, ...recv.dtlsStates];
  const pairStates = [...send.pairStates, ...recv.pairStates];
  return {
    classification: {
      // Fail closed: no observed numeric field means no silence claim.
      sendSilent: outbound.length > 0 && outbound.every((n) => n === 0),
      recvSilent: inbound.length > 0 && inbound.every((n) => n === 0),
      dtlsIncomplete:
        dtlsStates.some((state) => state !== 'connected') ||
        pairStates.some((state) => state !== 'succeeded'),
    },
    outboundSamples: outbound.length,
    inboundSamples: inbound.length,
    transportSamples: dtlsStates.length + pairStates.length,
  };
}

/**
 * Pure classifier. A silence answer requires at least one readable numeric
 * counter and every observed counter being zero; a missing field never
 * yields a silence claim. DTLS is only called incomplete when a state field
 * was actually present and named a non-established state.
 */
export function classifyRtpStats(
  sendStats: unknown,
  recvStats: unknown,
): RtpStatsClassification {
  return summarize(sendStats, recvStats).classification;
}

/**
 * Build a dev probe. `debug` defaults to FALSE and the default sink is never
 * called unless it is explicitly enabled — there is no unconditional console
 * call. `sample()` is non-throwing so a diagnostic can never break media.
 */
export function createDevRtpStatsProbe(
  send: StatsProbeTransport,
  recv: StatsProbeTransport,
  debug = false,
  log: RtpStatsLog = console.debug,
): { sample(): Promise<void> } {
  return {
    async sample(): Promise<void> {
      if (!debug) return;
      if (
        typeof send.getStats !== 'function' ||
        typeof recv.getStats !== 'function'
      ) {
        return;
      }
      try {
        const [sendStats, recvStats] = await Promise.all([
          send.getStats(),
          recv.getStats(),
        ]);
        const summary = summarize(sendStats, recvStats);
        log('[rtc-diag] rtp_stats', {
          sendSilent: summary.classification.sendSilent,
          recvSilent: summary.classification.recvSilent,
          dtlsIncomplete: summary.classification.dtlsIncomplete,
          outboundSamples: summary.outboundSamples,
          inboundSamples: summary.inboundSamples,
          transportSamples: summary.transportSamples,
        });
      } catch {
        // Dev-only measurement: a broken getStats() must not reach the media path.
      }
    },
  };
}
