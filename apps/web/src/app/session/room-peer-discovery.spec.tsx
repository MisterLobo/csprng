/**
 * TKT-410 — session room peer discovery, hermetic (no venue, no network).
 *
 * The socket, the booking read, the device and the crypto backend are all
 * injected or stubbed; the signaling config and the mint BFF are mocked.
 * The fake socket records the browser's emit order and invokes the auth
 * callback exactly as socket.io does on transport open, so the mint operand
 * is observable without a server.
 *
 * Every case prints ONE distinctive marker AFTER its assertions. Jest's
 * default reporter indents console.log output by four spaces, which is what
 * the ticket's AC bars grep for.
 */

import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react';
import type { types } from 'mediasoup-client';
import {
  CallScreen,
  type CallScreenDeps,
  type SessionRole,
} from './[roomId]/page';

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

const ROOM_ID = 'peer-discovery-room';
const ROOM_PEERS_EVENT = 'room:peers';
const STUB_ROUTER_ID = 'router-peer-discovery';
const STUB_TICKET = 'ticket-peer-discovery';
const PROVIDER_ID = 'provider-authoritative-410';
const LOCAL_ALIAS = '00000000-0000-4000-8000-000000000001';
const REMOTE_ALIAS = '00000000-0000-4000-8000-000000000002';
const SECOND_REMOTE_ALIAS = '00000000-0000-4000-8000-000000000003';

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

  /** Server-initiated push, delivered to every registered listener. */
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
  bookingRead: jest.Mock;
}

function makeWorld(role: SessionRole = 'provider'): World {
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
  // A VERIFIED Provider-side read. There is no `consumer_id` anywhere:
  // the TypeScript cast in BookingView is not a carrier (TKT-410 PASS-2).
  const bookingRead = jest.fn(async () => ({ provider_id: PROVIDER_ID }));
  const deps: CallScreenDeps = {
    signalingConnector: connector,
    deviceFactory: () => new StubDevice(),
    backendLoader: async () => makeStubBackend(),
    sessionId: 'peer-discovery-spec',
    bookingRead,
    sessionRole: role,
  };
  return { deps, sockets, fetchMock, bookingRead };
}

async function join(world: World): Promise<void> {
  render(<CallScreen roomId={ROOM_ID} preview deps={world.deps} />);
  fireEvent.click(screen.getByRole('button', { name: 'Join' }));
  await waitFor(() => {
    expect(screen.getByText(`router_id: ${STUB_ROUTER_ID}`)).toBeTruthy();
  });
}

function emitPeers(world: World, aliases: string[]): void {
  const socket = world.sockets[0];
  expect(socket).toBeDefined();
  act(() => {
    socket?.receive(ROOM_PEERS_EVENT, {
      room_id: ROOM_ID,
      peers: aliases.map((alias) => ({ alias })),
    });
  });
}

function tileIds(): string[] {
  return Array.from(document.querySelectorAll('[data-participant-id]')).map(
    (element) => element.getAttribute('data-participant-id') ?? '',
  );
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

describe('session room peer discovery (TKT-410)', () => {
  it('emits join before requesting router caps', async () => {
    const world = makeWorld();
    await join(world);
    const socket = world.sockets[0];
    expect(socket).toBeDefined();
    const events = socket?.emitted.map((entry) => entry.event) ?? [];
    expect(events[0]).toBe('join');
    expect(events.indexOf('join')).toBeLessThan(
      events.indexOf('get-router-caps'),
    );
    // A fresh crypto UUID, not the booking-authoritative participant id.
    expect(socket?.emitted[0]?.payload).toEqual({ alias: LOCAL_ALIAS });
    expect(LOCAL_ALIAS).not.toBe(PROVIDER_ID);
    expect(uuidCounter).toBe(1);

    console.log('AC1_PEER_JOIN_EMIT_OK');
  });

  it('populates remote participants from room peers', async () => {
    const world = makeWorld();
    await join(world);
    // No peer fact yet ⇒ no fabricated remote tile.
    expect(tileIds()).toEqual(['local']);
    emitPeers(world, [REMOTE_ALIAS, SECOND_REMOTE_ALIAS]);
    await waitFor(() => {
      expect(tileIds()).toEqual(['local', REMOTE_ALIAS, SECOND_REMOTE_ALIAS]);
    });

    console.log('AC2_PEER_SET_APPLIED_OK');
  });

  it('filters the local alias out of the remote list', async () => {
    const world = makeWorld();
    await join(world);
    emitPeers(world, [LOCAL_ALIAS, REMOTE_ALIAS]);
    await waitFor(() => {
      expect(tileIds()).toEqual(['local', REMOTE_ALIAS]);
    });
    expect(tileIds().filter((id) => id === LOCAL_ALIAS)).toEqual([]);

    console.log('AC3_LOCAL_ALIAS_FILTERED_OK');
  });

  it('renders the provider tile from the server peer set', async () => {
    const world = makeWorld();
    await join(world);
    expect(tileIds()).toEqual(['local']);
    emitPeers(world, [REMOTE_ALIAS]);
    await waitFor(() => {
      expect(tileIds()).toEqual(['local', REMOTE_ALIAS]);
      const remote = document.querySelector(
        `[data-participant-id="${REMOTE_ALIAS}"]`,
      );
      expect(remote?.textContent).toContain('Remote participant');
    });

    console.log('AC4_PROVIDER_TILE_OK');
  });

  it('supplies the booking participant id as the join ticket peer id', async () => {
    const world = makeWorld();
    await join(world);
    expect(world.bookingRead).toHaveBeenCalledTimes(1);
    expect(world.fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = world.fetchMock.mock.calls[0] ?? [];
    expect(String(url)).toBe(JOIN_TICKET_BFF_PATH);
    const body = JSON.parse(
      String((init as { body?: unknown } | undefined)?.body),
    ) as Record<string, unknown>;
    expect(body).toEqual({ room_id: ROOM_ID, peer_id: PROVIDER_ID });
    // The mint operand is the booking fact, never the fresh display alias.
    expect(body.peer_id).not.toBe(LOCAL_ALIAS);

    console.log('AC5_AUTHORITATIVE_PEER_ID_OK');
  });

  it('consumer join fails closed without an authoritative participant id carrier', async () => {
    const world = makeWorld('consumer');
    render(<CallScreen roomId={ROOM_ID} preview deps={world.deps} />);
    fireEvent.click(screen.getByRole('button', { name: 'Join' }));
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Rejoin' })).toBeTruthy();
    });
    // Refusal is BEFORE any socket, mint request or tile: no random or
    // unverified participant id is ever presented as an operand.
    expect(world.sockets).toHaveLength(0);
    expect(world.fetchMock).not.toHaveBeenCalled();
    expect(world.bookingRead).not.toHaveBeenCalled();
    expect(document.querySelectorAll('[data-participant-id]')).toHaveLength(0);

    console.log('AC24_CONSUMER_REFUSAL_OK');
  });
});
