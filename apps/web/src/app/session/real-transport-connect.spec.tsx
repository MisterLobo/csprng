/**
 * TKT-412 (R27/AC41) — a mediasoup-client-shaped native transport has NO
 * `connect()` method; its `connect` event is fired only by produce/consume.
 * The join must therefore reach in-call while both `RtcTransport` instances
 * are still `new`, and a later produce/consume must still drive the tagged
 * `clientmessage` connect actions through `RtcTransport.handleConnect`.
 *
 * One TOP-LEVEL case so the anchored `--testNamePattern` selects it; no
 * venue, service, credential, port-forward or browser RTC stack. Jest
 * indents the marker by four spaces.
 */

import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { types } from 'mediasoup-client';
import { CallScreen, type CallScreenDeps } from './[roomId]/page';

jest.mock('@/lib/rtc/config', () => ({
  SIGNAL_URL: 'wss://signal.stub/rtc',
}));

import {
  readJoinMediaAck,
  type JoinTransportParams,
} from '@/lib/rtc/media-negotiation';
import type { DeviceLike } from '@/lib/rtc/device';
import type { CryptoBackend } from '@/lib/crk/wasm-crypto';
import type {
  SignalingAck,
  SignalingSocket,
  TransportConnectHandler,
} from '@/lib/rtc/transport';

const ROUTER_ID = 'router-no-preconnect';
const ROOM_ID = 'alice-chen-1-1';
const TICKET = 'ticket-no-preconnect';

/** Non-empty caps: a complete, valid `type: "join"` ack is required. */
const ROUTER_CAPS = {
  codecs: [
    {
      mimeType: 'audio/OPUS',
      kind: 'audio',
      clockRate: 48000,
      channels: 2,
      parameters: {},
    },
  ],
  headerExtensions: [],
} as unknown as types.RtpCapabilities;

const SEND_ID = 'srv-send-no-preconnect';
const RECV_ID = 'srv-recv-no-preconnect';

/** DISTINCT DTLS blobs so each direction's connect action is identifiable. */
const SEND_DTLS = {
  role: 'client',
  fingerprints: [{ algorithm: 'sha-256', value: 'AA:BB:SEND' }],
} as unknown as types.DtlsParameters;
const RECV_DTLS = {
  role: 'client',
  fingerprints: [{ algorithm: 'sha-256', value: 'CC:DD:RECV' }],
} as unknown as types.DtlsParameters;

function transportParams(
  id: string,
  dtls: types.DtlsParameters,
): JoinTransportParams {
  return {
    transport_id: id,
    ice_parameters: {
      usernameFragment: `ufrag-${id}`,
      password: `pwd-${id}`,
    },
    ice_candidates: [
      {
        foundation: '1',
        priority: 2130706431,
        ip: '127.0.0.1',
        protocol: 'udp',
        port: 5004,
        type: 'host',
      },
    ],
    dtls_parameters: dtls,
    dtls_fingerprints: [{ algorithm: 'sha-256', value: `fp-${id}` }],
  } as unknown as JoinTransportParams;
}

const JOIN_ACK = {
  type: 'join',
  router_id: ROUTER_ID,
  rtp_capabilities: ROUTER_CAPS,
  producer_transport: transportParams(SEND_ID, SEND_DTLS),
  consumer_transport: transportParams(RECV_ID, RECV_DTLS),
};

/**
 * mediasoup-client shape: registers the `connect` handler but exposes no
 * `connect()` method and NEVER auto-fires it. The event fires only when the
 * fixture simulates a later produce/consume.
 */
class MediaSoupShapedTransport {
  closed = false;
  readonly handlers: TransportConnectHandler[] = [];
  readonly connectFirings: types.DtlsParameters[] = [];

  constructor(readonly id: string) {}

  on(event: 'connect', handler: TransportConnectHandler): void {
    if (event === 'connect') this.handlers.push(handler);
  }

  close(): void {
    this.closed = true;
  }

  /** The real client fires `connect` from produce/consume, never pre-call. */
  produce(dtls: types.DtlsParameters): void {
    this.fireConnect(dtls);
  }

  consume(dtls: types.DtlsParameters): void {
    this.fireConnect(dtls);
  }

  private fireConnect(dtls: types.DtlsParameters): void {
    this.connectFirings.push(dtls);
    for (const handler of this.handlers) {
      handler(
        { dtlsParameters: dtls },
        () => undefined,
        (error: Error) => {
          throw error;
        },
      );
    }
  }
}

class MediaSoupShapedDevice implements DeviceLike {
  loaded = false;
  sendNative: MediaSoupShapedTransport | null = null;
  recvNative: MediaSoupShapedTransport | null = null;

  async load(): Promise<void> {
    this.loaded = true;
  }

  get rtpCapabilities(): types.RtpCapabilities {
    return ROUTER_CAPS;
  }

  createSendTransport(params: JoinTransportParams): MediaSoupShapedTransport {
    this.sendNative = new MediaSoupShapedTransport(params.transport_id);
    return this.sendNative;
  }

  createRecvTransport(params: JoinTransportParams): MediaSoupShapedTransport {
    this.recvNative = new MediaSoupShapedTransport(params.transport_id);
    return this.recvNative;
  }
}

/** Socket that acks the join, router caps and both tagged connect actions. */
class JoinAckingSocket implements SignalingSocket {
  connected = true;
  readonly clientMessages: {
    readonly action: unknown;
    readonly transport_id: unknown;
    readonly dtls_parameters: unknown;
  }[] = [];
  private readonly listeners = new Map<
    string,
    ((...args: unknown[]) => void)[]
  >();

  emit(
    event: string,
    payload: Record<string, unknown>,
    ack?: (response: SignalingAck) => void,
  ): void {
    if (event === 'join') {
      ack?.(JOIN_ACK as unknown as SignalingAck);
      return;
    }
    if (event === 'get-router-caps') {
      ack?.({
        ok: true,
        routerId: ROUTER_ID,
        routerRtpCapabilities: ROUTER_CAPS,
      } as unknown as SignalingAck);
      return;
    }
    if (event === 'clientmessage') {
      this.clientMessages.push({
        action: payload.action,
        transport_id: payload.transport_id,
        dtls_parameters: payload.dtls_parameters,
      });
      const action = payload.action;
      if (
        action === 'connect_producer_transport' ||
        action === 'connect_consumer_transport'
      ) {
        ack?.({
          type: 'transport_connected',
          transport_id: payload.transport_id,
        } as unknown as SignalingAck);
      } else {
        ack?.({
          type: 'error',
          error: 'unexpected action',
        } as unknown as SignalingAck);
      }
      return;
    }
    ack?.({ ok: true });
  }

  on(event: string, listener: (...args: unknown[]) => void): void {
    const existing = this.listeners.get(event) ?? [];
    existing.push(listener);
    this.listeners.set(event, existing);
  }

  close(): void {
    this.connected = false;
  }
}

function makeStubBackend(): CryptoBackend {
  let counter = 0;
  const unused = (): never => {
    throw new Error('stub: unused backend method');
  };
  return {
    random32: () => {
      counter += 1;
      const out = new Uint8Array(32);
      for (let i = 0; i < 32; i++) {
        out[i] = (counter * 31 + i * 17 + 7) & 0xff;
      }
      return out;
    },
    x25519PublicFromPrivate: unused,
    x25519Agree: unused,
    hkdfSha256: unused,
    aeadSeal: (key, nonce, plaintext, aad) => {
      const safeAad = aad.length === 0 ? new Uint8Array([0]) : aad;
      const out = new Uint8Array(plaintext.length + 16);
      for (let i = 0; i < plaintext.length; i++) {
        out[i] =
          ((plaintext[i] ?? 0) ^
            (key[i % key.length] ?? 0) ^
            (nonce[i % nonce.length] ?? 0) ^
            (safeAad[i % safeAad.length] ?? 0)) &
          0xff;
      }
      for (let i = 0; i < 16; i++) {
        out[plaintext.length + i] =
          ((key[i % key.length] ?? 0) ^ (nonce[i % nonce.length] ?? 0) ^ 0x5a) &
          0xff;
      }
      return out;
    },
    aeadOpen: (key, nonce, ciphertextAndTag, aad) => {
      if (ciphertextAndTag.length < 16) {
        throw new Error('stub: ciphertext too short');
      }
      const split = ciphertextAndTag.length - 16;
      const ct = ciphertextAndTag.slice(0, split);
      const tag = ciphertextAndTag.slice(split);
      for (let i = 0; i < 16; i++) {
        const expected =
          ((key[i % key.length] ?? 0) ^ (nonce[i % nonce.length] ?? 0) ^ 0x5a) &
          0xff;
        if ((tag[i] ?? -1) !== expected) {
          throw new Error('stub: authentication failed');
        }
      }
      const safeAad = aad.length === 0 ? new Uint8Array([0]) : aad;
      const pt = new Uint8Array(ct.length);
      for (let i = 0; i < ct.length; i++) {
        pt[i] =
          ((ct[i] ?? 0) ^
            (key[i % key.length] ?? 0) ^
            (nonce[i % nonce.length] ?? 0) ^
            (safeAad[i % safeAad.length] ?? 0)) &
          0xff;
      }
      return pt;
    },
    ed25519PublicFromSeed: unused,
    ed25519Sign: unused,
    ed25519Verify: () => {
      // Strict-verify success is a silent return; the stub never fails.
    },
  };
}

const originalFetch = globalThis.fetch;
let seenLogs: string[] = [];
let logSpy: jest.SpyInstance | null = null;

beforeEach(() => {
  seenLogs = [];
  globalThis.fetch = jest.fn(async () => ({
    status: 200,
    ok: true,
    json: async () => ({ ticket: TICKET }),
  })) as unknown as typeof fetch;
  const original = console.log;
  logSpy = jest
    .spyOn(console, 'log')
    .mockImplementation((...args: unknown[]) => {
      seenLogs.push(args.map(String).join(' '));
      (original as (...a: unknown[]) => void)(...args);
    });
});

afterEach(() => {
  logSpy?.mockRestore();
  logSpy = null;
  globalThis.fetch = originalFetch;
});

it('joins without pre-connect gating and connects on later produce (REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK)', async () => {
  const socket = new JoinAckingSocket();
  const device = new MediaSoupShapedDevice();
  const deps: CallScreenDeps = {
    signalingConnector: () => socket,
    deviceFactory: () => device,
    backendLoader: async () => makeStubBackend(),
    sessionId: 'no-preconnect-session',
    joinTimeoutMs: 1000,
  };

  render(<CallScreen roomId={ROOM_ID} preview deps={deps} />);
  fireEvent.click(screen.getByRole('button', { name: 'Join' }));

  // (1) The join reaches in-call without waiting on `state === 'connected'`.
  // The native transports have never fired `connect`, so RtcTransport has
  // never flipped state and no tagged connect action exists yet.
  await waitFor(() => {
    expect(screen.getByText('connection_state: connected')).toBeTruthy();
    expect(seenLogs).toContain('CALLSCREEN_JOIN_WIRED');
  });
  expect(readJoinMediaAck(JOIN_ACK).producer_transport.transport_id).toBe(
    SEND_ID,
  );
  expect(device.sendNative?.connectFirings).toEqual([]);
  expect(device.recvNative?.connectFirings).toEqual([]);
  expect(socket.clientMessages).toEqual([]);

  // (2) A later produce/consume fires the native `connect` event; the
  // existing RtcTransport.handleConnect seam turns both into tagged
  // `clientmessage` connect actions.
  device.sendNative?.produce(SEND_DTLS);
  device.recvNative?.consume(RECV_DTLS);
  await waitFor(() => {
    expect(socket.clientMessages).toEqual([
      {
        action: 'connect_producer_transport',
        transport_id: SEND_ID,
        dtls_parameters: SEND_DTLS,
      },
      {
        action: 'connect_consumer_transport',
        transport_id: RECV_ID,
        dtls_parameters: RECV_DTLS,
      },
    ]);
  });
  expect(device.sendNative?.connectFirings).toEqual([SEND_DTLS]);
  expect(device.recvNative?.connectFirings).toEqual([RECV_DTLS]);

  console.log('REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK=1');
});
