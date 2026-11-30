/**
 * TKT-410d — hermetic `connect_error` failure UX for the session room.
 *
 * Fake sockets only: no Signal server, no venue, no env, no real socket.
 * Jest fake timers keep the 3000 ms `requestRouterCaps` timeout parked, so a
 * case can only pass if the terminal connect_error rejects the pending join
 * through the per-instance seam (never by waiting out the caps timeout).
 *
 * The four cases are TOP-LEVEL `it(...)` calls with the exact ticket names:
 * an anchored `--testNamePattern` skips `describe`-wrapped cases. Each case
 * asserts behaviour first and prints exactly one four-space-indented marker
 * only after the assertions pass (assert-then-print, fail-closed).
 */

import { act, fireEvent, render, screen } from '@testing-library/react';
import { CallScreen, type CallScreenDeps } from './[roomId]/page';

jest.mock('@/lib/rtc/config', () => ({
  SIGNAL_URL: 'wss://signal.stub/rtc',
}));

import type { SignalingConnector, SignalingSocket } from '@/lib/rtc/transport';

const ROOM_ID = 'alice-chen-1-1';
const CONNECT_REFUSED_COPY =
  'The call server refused this join. Ask the host for a fresh invite and try again.';
const GENERIC_JOIN_FAILED =
  "Couldn't join the call. Check your connection and try again.";

/**
 * A refusing fake socket. It records every emit, never acknowledges
 * `get-router-caps` (so the pending promise can only be settled by the
 * connect_error seam), and invokes registered `connect_error` listeners when
 * `refuse()` is called or, optionally, synchronously on the browser's `join`
 * emit.
 */
class RefusingSocket implements SignalingSocket {
  connected = true;
  emitted: { event: string; payload: Record<string, unknown> }[] = [];
  closeCalls = 0;
  refuseError: Error = new Error('unauthorized');
  private listeners = new Map<string, ((...args: unknown[]) => void)[]>();

  constructor(private readonly refuseOnJoin = false) {}

  emit(event: string, payload: Record<string, unknown>): void {
    this.emitted.push({ event, payload });
    if (event === 'join' && this.refuseOnJoin) {
      this.refuse(this.refuseError);
    }
    // `get-router-caps` is deliberately NOT acknowledged: the only way the
    // pending caps promise settles is the terminal-error reject ref.
  }

  on(event: string, listener: (...args: unknown[]) => void): void {
    const existing = this.listeners.get(event) ?? [];
    existing.push(listener);
    this.listeners.set(event, existing);
  }

  refuse(err: Error): void {
    for (const listener of this.listeners.get('connect_error') ?? []) {
      listener(err);
    }
  }

  count(event: string): number {
    return this.emitted.filter((entry) => entry.event === event).length;
  }

  close(): void {
    this.connected = false;
    this.closeCalls += 1;
  }
}

interface World {
  deps: CallScreenDeps;
  socket: RefusingSocket;
}

function makeWorld(options?: {
  refuseOnJoin?: boolean;
  refuseError?: Error;
}): World {
  const socket = new RefusingSocket(options?.refuseOnJoin === true);
  if (options?.refuseError !== undefined)
    socket.refuseError = options.refuseError;
  const connector: SignalingConnector = () => socket;
  return {
    deps: { signalingConnector: connector },
    socket,
  };
}

let seenLogs: string[] = [];
let logSpy: jest.SpyInstance | null = null;
let errorSpy: jest.SpyInstance | null = null;

beforeEach(() => {
  jest.useFakeTimers();
  seenLogs = [];
  const originalLog = console.log.bind(console);
  const originalError = console.error.bind(console);
  logSpy = jest
    .spyOn(console, 'log')
    .mockImplementation((...args: unknown[]) => {
      seenLogs.push(args.map((arg) => String(arg)).join(' '));
      originalLog(...args);
    });
  errorSpy = jest
    .spyOn(console, 'error')
    .mockImplementation((...args: unknown[]) => {
      seenLogs.push(args.map((arg) => String(arg)).join(' '));
      originalError(...args);
    });
});

afterEach(() => {
  logSpy?.mockRestore();
  errorSpy?.mockRestore();
  logSpy = null;
  errorSpy = null;
  jest.useRealTimers();
});

async function clickJoin(): Promise<void> {
  await act(async () => {
    fireEvent.click(screen.getByRole('button', { name: 'Join' }));
  });
}

async function refuse(socket: RefusingSocket, err: Error): Promise<void> {
  await act(async () => {
    socket.refuse(err);
  });
}

it('unauthorized connect error rejects join before the caps timeout', async () => {
  const { deps, socket } = makeWorld();
  render(<CallScreen roomId={ROOM_ID} preview deps={deps} />);

  await clickJoin();
  // The caps request is pending and NOT acknowledged; the 3000 ms timer is
  // parked by the fake clock. Nothing has settled the join yet.
  expect(socket.count('get-router-caps')).toBe(1);
  expect(screen.queryByText(CONNECT_REFUSED_COPY)).toBeNull();

  await refuse(socket, new Error('unauthorized'));
  // The terminal error settles the join immediately — no timer advance.
  expect(screen.getByText(CONNECT_REFUSED_COPY)).toBeTruthy();
  expect(screen.getByRole('button', { name: 'Rejoin' })).toBeTruthy();
  expect(screen.getByText('Back to list')).toBeTruthy();

  console.log('AC410D_SESSION_REJECT_OK');
});

it('no router caps emit after a terminal connect error', async () => {
  // The signal server refuses during the browser's own `join` emit, before
  // the caps request can start.
  const { deps, socket } = makeWorld({ refuseOnJoin: true });
  render(<CallScreen roomId={ROOM_ID} preview deps={deps} />);

  await clickJoin();

  // The parent's join emit and room:peers listener are intact...
  expect(socket.count('join')).toBe(1);
  // ...but the terminal refusal suppresses every get-router-caps emit.
  expect(socket.count('get-router-caps')).toBe(0);
  expect(screen.getByText(CONNECT_REFUSED_COPY)).toBeTruthy();
  expect(socket.closeCalls).toBe(1);

  console.log('AC410D_SESSION_NO_CAPS_EMIT_OK');
});

it('connect error copy is actionable and distinct from the generic failure', async () => {
  const { deps } = makeWorld({ refuseOnJoin: true });
  render(<CallScreen roomId={ROOM_ID} preview deps={deps} />);

  await clickJoin();

  expect(screen.getByText(CONNECT_REFUSED_COPY)).toBeTruthy();
  expect(CONNECT_REFUSED_COPY).toContain('Ask the host for a fresh invite');
  expect(CONNECT_REFUSED_COPY).not.toBe(GENERIC_JOIN_FAILED);
  expect(CONNECT_REFUSED_COPY).not.toContain('Check your connection');
  // The generic join-failed detail is not the actionable refusal copy.
  expect(screen.queryByText('Invalid room id')).toBeNull();

  console.log('AC410D_COPY_DISTINCT_OK');
});

it('connect error copy and logs carry no token claim or PII', async () => {
  const markers = [
    'eyJhbGciOi.secret-claim',
    'tenant=acme-corp',
    'alice@example.com',
  ];
  const rawServerError = new Error(`unauthorized: ${markers.join(' ')}`);
  const { deps } = makeWorld({
    refuseOnJoin: true,
    refuseError: rawServerError,
  });
  render(<CallScreen roomId={ROOM_ID} preview deps={deps} />);

  await clickJoin();

  expect(screen.getByText(CONNECT_REFUSED_COPY)).toBeTruthy();
  const renderedText = document.body.textContent ?? '';
  for (const marker of markers) {
    expect(renderedText).not.toContain(marker);
  }
  // No added log contains the raw server string, a token, a claim or PII.
  // Only the boolean error class is recorded by the connect_error listener.
  expect(
    seenLogs.some((line) => line.includes('[session socket connect_error]')),
  ).toBe(true);
  for (const line of seenLogs) {
    for (const marker of markers) {
      expect(line).not.toContain(marker);
    }
  }

  console.log('AC410D_NO_SECRET_LEAK_OK');
});
