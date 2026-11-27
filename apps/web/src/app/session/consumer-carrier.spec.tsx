/**
 * TKT-410e — the Consumer's verified booking read carrier, hermetic.
 *
 * The socket, the booking read, the device and the crypto backend are all
 * injected; the signaling config and the mint BFF are faked. No venue, port,
 * credential, real socket or real network is touched. Both cases are TOP-LEVEL
 * `it(...)` calls with the exact ticket names so an anchored
 * `--testNamePattern` selects one case at a time. Each case asserts first and
 * prints exactly one four-space-indented marker after the assertions pass.
 */

import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react';
import type { types } from 'mediasoup-client';
import { CallScreen, type CallScreenDeps } from './[roomId]/page';

jest.mock('@/lib/rtc/config', () => ({
  SIGNAL_URL: 'wss://signal.stub/rtc',
}));

import type { DeviceLike } from '@/lib/rtc/device';
import type { CryptoBackend } from '@/lib/crk/wasm-crypto';
import { JOIN_TICKET_BFF_PATH } from '@/lib/rtc/join-ticket';
import type {
  SignalingAck,
  SignalingConnector,
  SignalingSocket,
} from '@/lib/rtc/transport';

const ROOM_ID = 'consumer-carrier-room';
const STUB_ROUTER_ID = 'router-consumer-carrier';
const STUB_TICKET = 'ticket-consumer-carrier';
const AUTHORITATIVE_CONSUMER_ID = 'cons-410e-authoritative-mint-operand';
const PROVIDER_ID = 'prov-410e-no-carrier';
const REMOTE_ALIAS = '00000000-0000-4000-8000-000000000009';

const EMPTY_CAPS = {
  codecs: [],
  headerExtensions: [],
} as unknown as types.RtpCapabilities;

/* --------------------------- fake socket --------------------------- */

class FakeSocket implements SignalingSocket {
  connected = true;
  closeCalls = 0;
  emitted: { event: string; payload: Record<string, unknown> }[] = [];
  authTicket: { ticket?: string } | null = null;
  private listeners = new Map<string, ((...args: unknown[]) => void)[]>();

  constructor(
    private readonly auth?: (cb: (data: { ticket?: string }) => void) => void,
  ) {}

  emit(
    event: string,
    payload: Record<string, unknown>,
    ack?: (response: SignalingAck) => void,
  ): void {
    this.emitted.push({ event, payload });
    if (event === 'get-router-caps') {
      ack?.({
        ok: true,
        routerId: STUB_ROUTER_ID,
        routerRtpCapabilities: EMPTY_CAPS,
      } as unknown as SignalingAck);
    } else if (event === 'transport-connect') {
      ack?.({ ok: true });
    }
  }

  on(event: string, listener: (...args: unknown[]) => void): void {
    const existing = this.listeners.get(event) ?? [];
    existing.push(listener);
    this.listeners.set(event, existing);
  }

  receive(event: string, payload: unknown): void {
    for (const listener of this.listeners.get(event) ?? []) listener(payload);
  }

  /** socket.io invokes `auth` when its transport opens. */
  openAuth(): void {
    this.auth?.((data) => {
      this.authTicket = data;
    });
  }

  close(): void {
    this.connected = false;
    this.closeCalls += 1;
  }

  count(event: string): number {
    return this.emitted.filter((entry) => entry.event === event).length;
  }
}

class StubDevice implements DeviceLike {
  loaded = false;
  async load(): Promise<void> {
    this.loaded = true;
  }
  get rtpCapabilities(): types.RtpCapabilities {
    return EMPTY_CAPS;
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
    ed25519Verify: () => undefined,
  };
}

interface World {
  deps: CallScreenDeps;
  sockets: FakeSocket[];
  fetchMock: jest.Mock;
  readMock: jest.Mock;
}

/**
 * `carrier` is the verified read's result; `withRead: false` models the old
 * no-carrier seam (no read injected at all). Either way the Consumer never
 * supplies its own participant id.
 */
function makeWorld(carrier: Record<string, unknown>, withRead = true): World {
  const sockets: FakeSocket[] = [];
  const connector: SignalingConnector = (_url, options) => {
    const auth = options?.auth as
      | ((cb: (data: { ticket?: string }) => void) => void)
      | undefined;
    const socket = new FakeSocket(auth);
    sockets.push(socket);
    socket.openAuth();
    return socket;
  };
  const fetchMock = jest.fn(
    async () =>
      ({
        status: 200,
        ok: true,
        json: async () => ({ ticket: STUB_TICKET }),
      }) as unknown as Response,
  );
  globalThis.fetch = fetchMock as unknown as typeof fetch;
  const readMock = jest.fn(async () => carrier);
  const deps: CallScreenDeps = {
    signalingConnector: connector,
    deviceFactory: () => new StubDevice(),
    backendLoader: async () => makeStubBackend(),
    sessionId: 'consumer-carrier-spec',
    sessionRole: 'consumer',
    ...(withRead ? { consumerBookingRead: readMock } : {}),
  };
  return { deps, sockets, fetchMock, readMock };
}

const originalFetch = globalThis.fetch;
let uuidCounter = 0;

beforeEach(() => {
  uuidCounter = 0;
  Object.defineProperty(globalThis.crypto, 'randomUUID', {
    configurable: true,
    writable: true,
    value: () => {
      uuidCounter += 1;
      return `00000000-0000-4000-8000-${String(uuidCounter).padStart(12, '0')}`;
    },
  });
});

afterEach(() => {
  globalThis.fetch = originalFetch;
});

function mintBody(fetchMock: jest.Mock): Record<string, unknown> {
  const [url, init] = fetchMock.mock.calls[0] ?? [];
  expect(String(url)).toBe(JOIN_TICKET_BFF_PATH);
  return JSON.parse(
    String((init as { body?: unknown } | undefined)?.body),
  ) as Record<string, unknown>;
}

it('consumer mints with the authoritative carrier', async () => {
  const world = makeWorld({ consumer_id: AUTHORITATIVE_CONSUMER_ID });
  render(<CallScreen roomId={ROOM_ID} preview deps={world.deps} />);
  fireEvent.click(screen.getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(screen.getByText(`router_id: ${STUB_ROUTER_ID}`)).toBeTruthy();
  });
  await waitFor(() => {
    expect(world.fetchMock).toHaveBeenCalledTimes(1);
  });

  // The read is the ONLY operand source: the exact authoritative bytes are
  // copied into the mint `peer_id`, never the fresh display alias.
  expect(world.readMock).toHaveBeenCalledTimes(1);
  expect(mintBody(world.fetchMock)).toEqual({
    room_id: ROOM_ID,
    peer_id: AUTHORITATIVE_CONSUMER_ID,
  });
  const socket = world.sockets[0];
  expect(socket).toBeDefined();
  const events = socket?.emitted.map((entry) => entry.event) ?? [];
  // The parent's join-before-caps order is unchanged for the Consumer too.
  expect(events[0]).toBe('join');
  expect(events.indexOf('join')).toBeLessThan(
    events.indexOf('get-router-caps'),
  );
  expect(socket?.emitted[0]?.payload).toEqual({
    alias: '00000000-0000-4000-8000-000000000001',
  });
  expect(socket?.authTicket?.ticket).toBe(STUB_TICKET);

  // The parent's room:peers handler is unchanged: no Consumer tile is made
  // from a display alias, even after a successful verified join.
  act(() => {
    socket?.receive('room:peers', {
      room_id: ROOM_ID,
      peers: [{ alias: REMOTE_ALIAS }],
    });
  });
  // The local tile is the only tile: no Consumer tile from a display alias.
  expect(
    document.querySelector(`[data-participant-id="${REMOTE_ALIAS}"]`),
  ).toBeNull();

  console.log('AC410E_CONSUMER_MINT_OK');
});

it('consumer join fails closed without an authoritative carrier', async () => {
  // Phase 1: no carrier read injected at all — refuse before any socket or
  // mint attempt, as in the parent's fail-closed posture.
  const noRead = makeWorld({ provider_id: PROVIDER_ID }, false);
  const first = render(
    <CallScreen roomId={ROOM_ID} preview deps={noRead.deps} />,
  );
  fireEvent.click(screen.getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(screen.getByRole('button', { name: 'Rejoin' })).toBeTruthy();
  });
  expect(noRead.sockets).toHaveLength(0);
  expect(noRead.fetchMock).not.toHaveBeenCalled();
  expect(document.querySelectorAll('[data-participant-id]')).toHaveLength(0);
  first.unmount();

  // Phase 2: the read exists but carries no authoritative ConsumerID (absent
  // or empty) — still no join emit and no mint request with a guessed id.
  for (const carrier of [
    { provider_id: PROVIDER_ID },
    { provider_id: PROVIDER_ID, consumer_id: '' },
  ]) {
    const world = makeWorld(carrier);
    const view = render(
      <CallScreen roomId={ROOM_ID} preview deps={world.deps} />,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Join' }));
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Rejoin' })).toBeTruthy();
    });
    expect(world.readMock).toHaveBeenCalledTimes(1);
    expect(world.sockets).toHaveLength(0);
    expect(world.fetchMock).not.toHaveBeenCalled();
    expect(document.querySelectorAll('[data-participant-id]')).toHaveLength(0);
    view.unmount();
  }

  console.log('AC410E_CONSUMER_REFUSAL_OK');
});
