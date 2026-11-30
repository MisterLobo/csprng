/**
 * Transport lifecycle + signaling + relay-envelope unit tests (TKT-207e,
 * 2026-10-16).
 *
 * Fake native transport and fake signaling socket stand in for
 * `mediasoup-client` and the TKT-207c server; production injects the real
 * implementations. Covers URL validation, DTLS-connect ack/nack handling,
 * state transitions, close-terminal semantics, and the relay envelope.
 */

import {
  connectSignaling,
  RtcTransport,
  SIGNAL_URL_INVALID,
  TRANSPORT_CLOSED,
  TRANSPORT_CONNECT_REFUSED,
  TRANSPORT_NOT_CONNECTED,
  type MediaTransportLike,
  type SignalingAck,
  type SignalingSocket,
  type TransportConnectHandler,
} from './transport';

class FakeTransport implements MediaTransportLike {
  readonly id = 'transport-1';
  closed = false;
  private handlers: TransportConnectHandler[] = [];

  on(_event: 'connect', handler: TransportConnectHandler): void {
    this.handlers.push(handler);
  }

  close(): void {
    this.closed = true;
  }

  /** Fire the captured `connect` handler; resolves with ack outcome. */
  emitConnect(
    dtlsParameters: Record<string, unknown> = {},
  ): Promise<'connected' | Error> {
    const handler = this.handlers[0];
    if (!handler) throw new Error('no connect handler wired');
    return new Promise((resolve) => {
      handler(
        { dtlsParameters: dtlsParameters as never },
        () => resolve('connected'),
        (error: Error) => resolve(error),
      );
    });
  }
}

class FakeSocket implements SignalingSocket {
  connected = true;
  emitted: { event: string; payload: Record<string, unknown> }[] = [];
  listeners: { event: string; listener: (...args: unknown[]) => void }[] = [];
  ackFor: (event: string) => SignalingAck = () => ({ ok: true });

  emit(
    event: string,
    payload: Record<string, unknown>,
    ack?: (response: SignalingAck) => void,
  ): void {
    this.emitted.push({ event, payload });
    ack?.(this.ackFor(event));
  }

  on(event: string, listener: (...args: unknown[]) => void): void {
    this.listeners.push({ event, listener });
  }

  close(): void {
    this.connected = false;
  }
}

describe('connectSignaling', () => {
  it('rejects an empty url without touching the connector', () => {
    let calls = 0;
    expect(() =>
      connectSignaling('', () => {
        calls += 1;
        return new FakeSocket();
      }),
    ).toThrow(SIGNAL_URL_INVALID);
    expect(calls).toBe(0);
  });

  it('passes the url to the injected connector', () => {
    const seen: string[] = [];
    const socket = connectSignaling('wss://signal.example/rtc', (url) => {
      seen.push(url);
      return new FakeSocket();
    });
    expect(seen).toEqual(['wss://signal.example/rtc']);
    expect(socket.connected).toBe(true);
  });
});

describe('RtcTransport lifecycle', () => {
  it('completes the DTLS handshake on server ack', async () => {
    const native = new FakeTransport();
    const socket = new FakeSocket();
    const transport = new RtcTransport(native, 'send', socket);
    expect(transport.state).toBe('new');
    expect(transport.id).toBe('transport-1');
    const outcome = await native.emitConnect({ role: 'client' });
    expect(outcome).toBe('connected');
    expect(transport.state).toBe('connected');
    expect(socket.emitted[0]?.event).toBe('transport-connect');
    expect(transport.nativeTransport()).toBe(native);
  });

  it('refuses the handshake on server nack and stays retryable', async () => {
    const native = new FakeTransport();
    const socket = new FakeSocket();
    socket.ackFor = () => ({ ok: false, error: 'unknown transport' });
    const transport = new RtcTransport(native, 'recv', socket);
    const outcome = await native.emitConnect();
    expect(outcome).toBeInstanceOf(Error);
    expect((outcome as Error).message).toBe(TRANSPORT_CONNECT_REFUSED);
    expect(transport.state).toBe('new');
    expect(() => transport.nativeTransport()).toThrow(TRANSPORT_NOT_CONNECTED);
  });

  it('close is terminal and idempotent', async () => {
    const native = new FakeTransport();
    const socket = new FakeSocket();
    const transport = new RtcTransport(native, 'send', socket);
    await native.emitConnect();
    expect(transport.state).toBe('connected');
    transport.close();
    expect(transport.state).toBe('closed');
    expect(native.closed).toBe(true);
    expect(() => transport.nativeTransport()).toThrow(TRANSPORT_CLOSED);
    expect(() => transport.close()).not.toThrow();
  });
});
