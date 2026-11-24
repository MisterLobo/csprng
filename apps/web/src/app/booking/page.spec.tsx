/**
 * TKT-051x Plan step 2 — page-level proof that the Flow-2 wiring runs on
 * the booking surface (not only at the library call chain).
 *
 * The ceremony is NOT mocked: the same parser-WASM crypto package
 * (`parser/pkg-crypto-node`) that `create-booking.spec.ts` runs through
 * backs the import override, and the REAL `createBooking` call site (incl.
 * `wrapEphemeralConsumerPrivkey`) is exercised. What this suite adds over
 * the library spec is the PAGE half: the store gate + four length checks
 * (page.tsx), the fetch→ownData/sealCtx pairing and the degrade catch, the
 * page's ownData literal shape, and the empty-v1-payload expression
 * (`piiPlaintext: new Uint8Array(0)` by explicit 2026-11-04 decision —
 * no booking-PII field-set ruling exists anywhere in the corpus).
 *
 * Cases:
 *  (a) populated store + provider pubkey resolves → the bookings POST
 *      carries the sealed-envelope keys (alg/version + ciphertexts);
 *  (b) pubkey fetch rejects (401/404) with a populated store → NO
 *      envelope key on the wire, the booking is still posted Phase-0,
 *      and the degrade `console.warn` fires;
 *  (c) empty store → no pubkey fetch attempted, Phase-0 body.
 */
import { Suspense } from 'react';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';

// ---------------------------------------------------------------------------
// Router mock — next/navigation exists only inside the App Router.
// Hoisting-safe: the factory constructs its own params object; it captures
// no module consts (jest.mock factories run before imports initialise).
// ---------------------------------------------------------------------------

jest.mock('next/navigation', () => {
  // STABLE across renders: page.tsx's carry-slot effect depends on the
  // searchParams object identity. Returning a fresh URLSearchParams on every
  // render re-fires that effect and re-calls setSlots forever (TKT-400 D1).
  const slot = {
    start_utc: '2026-10-12T10:00:00Z',
    end_utc: '2026-10-12T11:00:00Z',
  };
  const stableSearchParams = new URLSearchParams(
    `provider_id=prov-1&slots=${encodeURIComponent(JSON.stringify([slot]))}`,
  );
  return {
    useRouter: () => ({
      push: jest.fn(),
      replace: jest.fn(),
      back: jest.fn(),
      forward: jest.fn(),
      refresh: jest.fn(),
      prefetch: jest.fn(),
    }),
    usePathname: () => '/booking',
    useSearchParams: () => stableSearchParams,
  };
});

import BookingPage from './page';
import {
  __resetCryptoBackendForTests,
  __setCryptoWasmImporterForTests,
  loadCryptoBackend,
  type CryptoBackend,
} from '@/lib/crk/wasm-crypto';
import {
  bytesToBase64,
  deriveOwnDataKek,
  wrapOwnDataKey,
} from '@/lib/crk/ceremony';
import { setCrkStore, clearCrkStore } from '@/lib/stores/crk-store';
import { setCachedToken } from '@/lib/token-store';
import { TextDecoder as NodeTextDecoder } from 'util';

// Same test-only polyfill as the other web suites: the wasm-bindgen nodejs
// glue needs `TextDecoder` at require time; jsdom has none.
const testGlobals = globalThis as unknown as Record<string, unknown>;
if (!testGlobals.TextDecoder) {
  testGlobals.TextDecoder = NodeTextDecoder;
}

// eslint-disable-next-line @nx/enforce-module-boundaries
const nodePkg = require('../../../../parser/pkg-crypto-node/parser.js');

function seq(from: number, n: number): Uint8Array {
  const out = new Uint8Array(n);
  for (let i = 0; i < n; i++) out[i] = (from + i) & 0xff;
  return out;
}

/** A fixed provider long-term PRIVATE; the pubkey is derived by the module. */
const PROVIDER_PRIV = seq(0x5d, 32);
let providerPubkey: Uint8Array;
let backend: CryptoBackend;

/* fetch mock — dispatch by URL (no mock gateway): */
interface Posted {
  url: string;
  init: RequestInit;
}

const BER = 'test-token-125';
let pubkeyStatus: number;
let bookingsPostCalls: Posted[] = [];
let pubkeyFetchCalls: Posted[] = [];

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

function installFetchMock() {
  bookingsPostCalls = [];
  pubkeyFetchCalls = [];
  global.fetch = jest.fn(async (url: string, init?: RequestInit) => {
    const u = String(url);
    if (u.includes('/providers/') && u.includes('/pubkey')) {
      pubkeyFetchCalls.push({ url: u, init: init ?? {} });
      if (pubkeyStatus !== 200) {
        return jsonResponse(pubkeyStatus, {
          code: 'provider_not_found',
          message: 'miss',
        });
      }
      return jsonResponse(200, {
        pubkey: bytesToBase64(providerPubkey),
      });
    }
    if (u.includes('/providers/') && u.includes('/public')) {
      return jsonResponse(200, {
        providerId: 'prov-1',
        displayName: 'Prov One',
        serviceTypes: ['General'],
        avatarUrl: '',
        slotDurationMinutes: 60,
      });
    }
    if (u.includes('/availability/slots')) {
      return jsonResponse(200, { providerId: 'prov-1', slots: [] });
    }
    if (
      u.includes('/api/booking/bookings') &&
      (init?.method ?? 'GET') === 'POST'
    ) {
      bookingsPostCalls.push({ url: u, init: init ?? {} });
      const payload = JSON.parse(String((init as { body?: string }).body));
      return jsonResponse(201, {
        id: 'bkg-051x-1',
        provider_id: 'prov-1',
        consumer_id: 'cons-051x-1',
        slot_start: '2026-10-12T10:00:00Z',
        slot_end: '2026-10-12T11:00:00Z',
        status: 'PENDING',
        created_at: '2026-10-12T10:00:00Z',
        expires_at: '2026-10-12T10:15:00Z',
        booking: payload,
      });
    }
    return jsonResponse(404, { code: 'unexpected', message: 'missing' });
  }) as unknown as typeof fetch;
}

const realFetch = global.fetch;
beforeAll(async () => {
  __resetCryptoBackendForTests();
  __setCryptoWasmImporterForTests(async () => ({
    ...nodePkg,
    default: async () => undefined,
  }));
  backend = await loadCryptoBackend();
  providerPubkey = backend.x25519PublicFromPrivate(PROVIDER_PRIV);
});

afterAll(() => {
  __resetCryptoBackendForTests();
  __setCryptoWasmImporterForTests(null);
});

afterEach(() => {
  global.fetch = realFetch;
  clearCrkStore();
  setCachedToken(null);
  jest.clearAllMocks();
});

function populatedEntry(): void {
  // REAL wrapping material, not arbitrary bytes: the page's sealed path
  // opens this through openOwnDataKey(), which fails closed on a short
  // ciphertext or wrong AAD. The tenantId/sub below are the same ones the
  // page passes as sealCtx, so the ceremony actually succeeds.
  const crk = seq(0x11, 32);
  const kekSalt = seq(0x44, 32);
  const ownDataKek = deriveOwnDataKek(backend, {
    crk,
    salt: kekSalt,
    tenantId: 'tenant-1',
    sub: 'sub-1',
  });
  const { ct, nonce } = wrapOwnDataKey(backend, {
    ownDataKek,
    ownDataKey: seq(0x31, 32),
    tenantId: 'tenant-1',
    sub: 'sub-1',
  });
  setCrkStore({
    crk,
    ephemeralHandle: new Uint8Array(0),
    tenantId: 'tenant-1',
    sub: 'sub-1',
    wrappedKey: ct,
    wrappedNonce: nonce,
    kekSalt,
  });
}

async function driveToBookingPost() {
  render(
    <Suspense fallback={<div role="status">Loading…</div>}>
      <BookingPage />
    </Suspense>,
  );
  const slot = await screen.findByText(/AM|PM/, { exact: false });
  fireEvent.click(slot);
  fireEvent.click(
    await screen.findByRole('button', { name: 'Confirm booking' }),
  );
  await waitFor(() => expect(bookingsPostCalls).toHaveLength(1));
}

function postedBody(post: Posted): Record<string, unknown> {
  return JSON.parse(String((post.init as { body?: string }).body));
}

describe('TKT-051x — booking page ceremony wiring', () => {
  it('(a) populated store + pubkey resolves ⇒ sealed envelope on the wire (not Phase-0)', async () => {
    pubkeyStatus = 200;
    installFetchMock();
    setCachedToken(BER);
    populatedEntry();

    await driveToBookingPost();

    const body = postedBody(bookingsPostCalls[0]!);
    // Surface keys stay exactly the create contract.
    expect(body.provider_id).toBe('prov-1');
    expect(body.slot_start).toBe('2026-10-12T10:00:00Z');
    // Envelope keys — the sealed path was taken.
    expect(body.alg).toBe('AES-256-GCM');
    expect(body.version).toBe(1);
    expect(body.bookingId).toBeDefined();
    expect(body.ciphertextEphemeralB64).toBeDefined();
    expect(body.ciphertextLtB64).toBeDefined();
    expect(body.ephemeralConsumerWrappedPrivkeyB64).toBeDefined();
    expect(body.dhSaltB64).toBeDefined();
    expect(body.ephemeralConsumerPubkeyB64).toBeDefined();
    // Empty v1 payload by explicit decision: GCM tag only, 16 B.
    expect(
      Buffer.from(String(body.ciphertextEphemeralB64!), 'base64'),
    ).toHaveLength(16);
    // One pubkey fetch (the real provider key, never placeholders).
    expect(pubkeyFetchCalls).toHaveLength(1);
    expect(pubkeyFetchCalls[0]!.url).toContain('/providers/prov-1/pubkey');
  });

  it.each([401, 404])(
    '(b) populated store + pubkey fetch %i ⇒ Phase-0 (no envelope keys on the wire)',
    async (status) => {
      pubkeyStatus = status;
      installFetchMock();
      setCachedToken(BER);
      populatedEntry();
      const warn = jest
        .spyOn(console, 'warn')
        .mockImplementation(() => undefined);

      await driveToBookingPost();

      const body = postedBody(bookingsPostCalls[0]!);
      for (const key of [
        'alg',
        'version',
        'bookingId',
        'ciphertextEphemeralB64',
        'ciphertextLtB64',
        'ephemeralConsumerWrappedPrivkeyB64',
        'dhSaltB64',
        'ephemeralConsumerPubkeyB64',
      ]) {
        expect(body).not.toHaveProperty(key);
      }
      // The degrade warn fired (reason class, no bytes logged).
      expect(warn).toHaveBeenCalledWith(
        'booking: sealed path unavailable (provider pubkey fetch or store material failed) — posting Phase-0 booking',
      );
    },
  );

  it('(c) empty store ⇒ no pubkey fetch attempted, Phase-0 body', async () => {
    pubkeyStatus = 200;
    installFetchMock();
    setCachedToken(BER);
    clearCrkStore();

    await driveToBookingPost();

    expect(pubkeyFetchCalls).toHaveLength(0);
    const body = postedBody(bookingsPostCalls[0]!);
    expect(body.provider_id).toBe('prov-1');
    expect(body).not.toHaveProperty('alg');
    expect(body).not.toHaveProperty('ciphertextEphemeralB64');
  });
});
