/**
 * TKT-207ai — R4/AC24 narrowing (single outcome, hermetic).
 *
 * A carrier-derived Consumer with a matching `room:peers` alias and a real
 * remote track renders a tile. An alias-only `?role=consumer` tree (verified
 * read, but NO closed `room:producers` carrier) stays suppressed. The R4
 * suppression is asserted from the source itself; since TKT-207aj D7a
 * consolidated the page-level room:peers listeners into one, it is located
 * by content inside that single listener rather than by a fixed line number.
 */

import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import {
  act,
  fireEvent,
  render,
  waitFor,
  within,
} from '@testing-library/react';
import type { types } from 'mediasoup-client';
import { CallScreen, type CallScreenDeps } from './[roomId]/page';

jest.mock('@/lib/rtc/config', () => ({
  SIGNAL_URL: 'wss://signal.stub/rtc',
}));

import type { DeviceLike } from '@/lib/rtc/device';
import type { CryptoBackend } from '@/lib/crk/wasm-crypto';
import type {
  MediaTransportLike,
  NativeConsumeParams,
  NativeMediaHandler,
  NativeProduceParams,
  NativeTrackHandle,
  SignalingAck,
  SignalingConnector,
  SignalingSocket,
  TransportConnectHandler,
} from '@/lib/rtc/transport';

const ROOM_ID = 'r4-narrowing-room';
const ROUTER_ID = 'router-r4-narrowing';
const TICKET = 'ticket-r4-narrowing';
const CARRIER_REMOTE_ALIAS = '00000000-0000-4000-8000-000000000002';
const ALIAS_ONLY_REMOTE_ALIAS = '00000000-0000-4000-8000-000000000003';
const CARRIER_PRODUCER_ID = 'producer-carrier-video';

const CAPS = {
  codecs: [
    { mimeType: 'video/VP8', kind: 'video', clockRate: 90000, parameters: {} },
  ],
  headerExtensions: [],
} as unknown as types.RtpCapabilities;

interface Track {
  readonly id: string;
  readonly kind: 'audio' | 'video';
  stop(): void;
}

const REMOTE_TRACK: Track = {
  id: 'carrier-remote-video-track',
  kind: 'video',
  stop: () => undefined,
};
const LOCAL_TRACK: Track = {
  id: 'carrier-local-video-track',
  kind: 'video',
  stop: () => undefined,
};

function fakeStream(track: Track): MediaStream {
  return { getTracks: () => [track] } as unknown as MediaStream;
}

function transportParams(id: string): Record<string, unknown> {
  return {
    transport_id: id,
    ice_parameters: { usernameFragment: `u-${id}`, password: `p-${id}` },
    ice_candidates: [],
    dtls_parameters: { role: 'client', fingerprints: [] },
    dtls_fingerprints: [],
  };
}

class FakeNativeTransport implements MediaTransportLike {
  closed = false;
  private readonly handlers = new Map<string, NativeMediaHandler>();

  constructor(
    readonly id: string,
    private readonly remoteTrack: Track,
  ) {}

  on(event: 'connect', handler: TransportConnectHandler): void {
    void event;
    void handler;
  }

  onMediaEvent(event: string, handler: NativeMediaHandler): void {
    this.handlers.set(event, handler);
  }

  async produce({
    kind,
    track,
  }: NativeProduceParams): Promise<NativeTrackHandle> {
    const handler = this.handlers.get('produce');
    if (handler === undefined) throw new Error('no native produce listener');
    await new Promise<void>((resolve, reject) => {
      handler({ kind, rtpParameters: { track } }, () => resolve(), reject);
    });
    return {
      id: CARRIER_PRODUCER_ID,
      kind,
      track: track as unknown as MediaStreamTrack,
    };
  }

  async consume(params: NativeConsumeParams): Promise<NativeTrackHandle> {
    const handler = this.handlers.get('consume');
    if (handler === undefined) throw new Error('no native consume listener');
    await new Promise<void>((resolve, reject) => {
      handler(
        {
          producerId: params.producerId ?? '',
          kind: params.kind,
          rtpParameters: params.rtpParameters,
        },
        () => resolve(),
        reject,
      );
    });
    return {
      id: `consumer-${this.id}`,
      kind: params.kind,
      track: this.remoteTrack as unknown as MediaStreamTrack,
    };
  }

  close(): void {
    this.closed = true;
  }
}

class FakeDevice implements DeviceLike {
  loaded = false;

  constructor(private readonly remoteTrack: Track) {}

  async load(): Promise<void> {
    this.loaded = true;
  }

  get rtpCapabilities(): types.RtpCapabilities {
    return CAPS;
  }

  createSendTransport(): MediaTransportLike {
    return new FakeNativeTransport('send-r4', this.remoteTrack);
  }

  createRecvTransport(): MediaTransportLike {
    return new FakeNativeTransport('recv-r4', this.remoteTrack);
  }
}

class FakeSocket implements SignalingSocket {
  connected = true;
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
      ack?.({
        type: 'join',
        router_id: ROUTER_ID,
        rtp_capabilities: CAPS,
        producer_transport: transportParams('send-r4'),
        consumer_transport: transportParams('recv-r4'),
      } as unknown as SignalingAck);
    } else if (event === 'get-router-caps') {
      ack?.({
        ok: true,
        routerId: ROUTER_ID,
        routerRtpCapabilities: CAPS,
      } as unknown as SignalingAck);
    } else if (event === 'clientmessage') {
      switch (payload.action) {
        case 'connect_producer_transport':
        case 'connect_consumer_transport':
          ack?.({
            type: 'transport_connected',
            transport_id: payload.transport_id,
          } as unknown as SignalingAck);
          break;
        case 'produce':
          ack?.({
            type: 'produce',
            producer_id: CARRIER_PRODUCER_ID,
            kind: payload.kind,
          } as unknown as SignalingAck);
          break;
        case 'consume':
          ack?.({
            type: 'consume',
            consumer_id: 'consumer-r4',
            producer_id: payload.producer_id,
            kind: 'video',
            rtp_parameters: {
              codecs: [
                { mimeType: 'video/VP8', payloadType: 96, clockRate: 90000 },
              ],
            },
          } as unknown as SignalingAck);
          break;
        default:
          ack?.({
            type: 'error',
            error: 'unexpected action',
          } as unknown as SignalingAck);
      }
    }
  }

  on(event: string, listener: (...args: unknown[]) => void): void {
    const existing = this.listeners.get(event) ?? [];
    existing.push(listener);
    this.listeners.set(event, existing);
  }

  receive(event: string, payload: unknown): void {
    act(() => {
      for (const listener of this.listeners.get(event) ?? []) listener(payload);
    });
  }

  close(): void {
    this.connected = false;
  }
}

function makeBackend(): CryptoBackend {
  let counter = 0;
  const unused = (): never => {
    throw new Error('stub: unused backend method');
  };
  return {
    random32: () => {
      counter += 1;
      const out = new Uint8Array(32);
      for (let i = 0; i < 32; i++) out[i] = (counter * 31 + i * 17 + 7) & 0xff;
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
      const split = ciphertextAndTag.length - 16;
      const ct = ciphertextAndTag.slice(0, split);
      const tag = ciphertextAndTag.slice(split);
      for (let i = 0; i < 16; i++) {
        const expected =
          ((key[i % key.length] ?? 0) ^ (nonce[i % nonce.length] ?? 0) ^ 0x5a) &
          0xff;
        if ((tag[i] ?? -1) !== expected) throw new Error('stub: auth failed');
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
    ed25519Verify: () => undefined,
  };
}

function depsFor(socket: SignalingSocket): CallScreenDeps {
  const connector: SignalingConnector = () => socket;
  return {
    signalingConnector: connector,
    deviceFactory: () => new FakeDevice(REMOTE_TRACK),
    backendLoader: async () => makeBackend(),
    sessionId: 'r4-narrowing-spec',
    mediaStreamFactory: (track: MediaStreamTrack) =>
      fakeStream(track as unknown as Track),
    consumerBookingRead: async () => ({
      consumer_id: 'consumer-r4-authoritative',
    }),
    sessionRole: 'consumer',
  } as unknown as CallScreenDeps;
}

const originalFetch = globalThis.fetch;
let seenLogs: unknown[][] = [];
let logSpy: jest.SpyInstance | null = null;
let uuidCounter = 0;

beforeEach(() => {
  seenLogs = [];
  const originalLog = console.log.bind(console);
  logSpy = jest
    .spyOn(console, 'log')
    .mockImplementation((...args: unknown[]) => {
      seenLogs.push(args);
      originalLog(...args);
    });
  uuidCounter = 0;
  Object.defineProperty(globalThis.crypto, 'randomUUID', {
    configurable: true,
    writable: true,
    value: () => {
      uuidCounter += 1;
      return `00000000-0000-4000-8000-${String(uuidCounter).padStart(12, '0')}`;
    },
  });
  Object.defineProperty(navigator, 'mediaDevices', {
    configurable: true,
    writable: true,
    value: {
      enumerateDevices: async () => [],
      getUserMedia: async () => fakeStream(LOCAL_TRACK),
    },
  });
  globalThis.fetch = jest.fn(async () => {
    return {
      status: 200,
      ok: true,
      json: async () => ({ ticket: TICKET }),
    } as unknown as Response;
  }) as unknown as typeof fetch;
});

afterEach(() => {
  logSpy?.mockRestore();
  logSpy = null;
  globalThis.fetch = originalFetch;
});

it('carrier Consumer renders a real tile while an alias-only consumer stays suppressed (R4_NARROWING_OK)', async () => {
  // The R4 suppression is asserted from the source itself. With the two
  // page-level room:peers listeners consolidated into one, the suppression
  // is located by its exact text (exactly once) rather than by line number.
  const source = readFileSync(join(__dirname, '[roomId]/page.tsx'), 'utf8');
  expect(
    source
      .split('\n')
      .filter((line) => line === "        if (role !== 'provider') return;"),
  ).toHaveLength(1);

  const carrierSocket = new FakeSocket();
  const aliasOnlySocket = new FakeSocket();
  const carrier = render(
    <CallScreen roomId={ROOM_ID} preview deps={depsFor(carrierSocket)} />,
  );
  fireEvent.click(
    within(carrier.container).getByRole('button', { name: 'Join' }),
  );
  await waitFor(() => {
    expect(
      within(carrier.container).getByText(`router_id: ${ROUTER_ID}`),
    ).toBeTruthy();
  });

  const aliasOnly = render(
    <CallScreen roomId={ROOM_ID} preview deps={depsFor(aliasOnlySocket)} />,
  );
  fireEvent.click(
    within(aliasOnly.container).getByRole('button', { name: 'Join' }),
  );
  await waitFor(() => {
    expect(
      within(aliasOnly.container).getByText(`router_id: ${ROUTER_ID}`),
    ).toBeTruthy();
  });
  await waitFor(() => {
    expect(
      seenLogs.filter((args) => args[0] === 'CALLSCREEN_JOIN_WIRED').length,
    ).toBe(2);
  });

  carrierSocket.receive('room:peers', {
    room_id: ROOM_ID,
    peers: [{ alias: CARRIER_REMOTE_ALIAS }],
  });
  aliasOnlySocket.receive('room:peers', {
    room_id: ROOM_ID,
    peers: [{ alias: ALIAS_ONLY_REMOTE_ALIAS }],
  });
  // Only the first Consumer carries the closed producer-id carrier.
  carrierSocket.receive('room:producers', {
    room_id: ROOM_ID,
    producers: [
      {
        alias: CARRIER_REMOTE_ALIAS,
        producer_id: CARRIER_PRODUCER_ID,
        kind: 'video',
      },
    ],
  });

  const carrierTile = await waitFor(() => {
    const element = carrier.container.querySelector(
      `[data-participant-id="${CARRIER_REMOTE_ALIAS}"]`,
    );
    expect(element).not.toBeNull();
    const video = element?.querySelector('video') as
      | (HTMLVideoElement & { srcObject: unknown })
      | null;
    expect(video).not.toBeNull();
    expect(
      (
        video?.srcObject as { getTracks(): unknown[] } | undefined
      )?.getTracks()[0],
    ).toBe(REMOTE_TRACK);
    return element;
  });
  expect(carrierTile).not.toBeNull();
  expect(
    aliasOnly.container.querySelector(
      `[data-participant-id="${ALIAS_ONLY_REMOTE_ALIAS}"]`,
    ),
  ).toBeNull();

  process.stdout.write('    R4_NARROWING_OK=1\n');
});
