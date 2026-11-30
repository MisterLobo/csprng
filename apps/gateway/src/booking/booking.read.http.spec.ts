import { INestApplication } from '@nestjs/common';
import { Test } from '@nestjs/testing';
import { AddressInfo } from 'net';
import { of } from 'rxjs';
import { BookingModule } from './booking.module';
import { BOOKING_JOURNEY_GRPC_CLIENT } from './booking-grpc-tokens';

describe('Booking read HTTP', () => {
  let app: INestApplication;
  let baseUrl: string;

  beforeAll(async () => {
    const moduleRef = await Test.createTestingModule({
      imports: [BookingModule],
    })
      .overrideProvider(BOOKING_JOURNEY_GRPC_CLIENT)
      .useValue({
        getBooking: (req: any) =>
          of({
            booking: {
              id: req.bookingId,
              providerId: 'prov-read-1',
              slotStartUtc: '2026-11-05T10:00:00Z',
              slotEndUtc: '2026-11-05T11:00:00Z',
              status: 1,
              createdAt: '2026-01-01T00:00:00Z',
              bookingEnvelope: {
                alg: 'AES-256-GCM',
                version: 1,
                bookingId: 'b1',
                ciphertextEphemeralB64: 'Y2lwaGVy',
                ciphertextEphemeralNonceB64: 'bm9uY2UtaWM',
                ciphertextLtB64: 'Y2lwaGVyLWx0',
                ciphertextLtNonceB64: 'bm9uY2UtbHQ',
                dhSaltB64: 'c2FsdA',
                ephemeralConsumerPubkeyB64: 'cHVi',
                ephemeralConsumerWrappedPrivkeyB64: 'd3JhcHBlZA',
                ephemeralConsumerWrappedPrivkeyNonceB64: 'bm9uY2Utd3JhcA',
              },
            },
          }),
      })
      .compile();
    app = moduleRef.createNestApplication();
    app.setGlobalPrefix('api', { exclude: ['healthz', 'readyz', 'metrics'] });
    await app.listen(0);
    const address = app.getHttpServer().address() as AddressInfo;
    baseUrl = `http://127.0.0.1:${address.port}`;
  });

  afterAll(async () => {
    await app.close();
  });

  it('returns the projected booking body', async () => {
    const res = await fetch(`${baseUrl}/api/v1/bookings/b1`);
    const body = await res.json();
    expect(res.status).toBe(200);
    expect(body).toEqual({
      id: 'b1',
      booking_id: 'b1',
      provider_id: 'prov-read-1',
      slot_start: '2026-11-05T10:00:00Z',
      slot_end: '2026-11-05T11:00:00Z',
      status: expect.any(String),
      created_at: '2026-01-01T00:00:00Z',
      booking_envelope: {
        alg: 'AES-256-GCM',
        version: 1,
        booking_id: 'b1',
        ciphertext_ephemeral_b64: 'Y2lwaGVy',
        ciphertext_ephemeral_nonce_b64: 'bm9uY2UtaWM',
        ciphertext_lt_b64: 'Y2lwaGVyLWx0',
        ciphertext_lt_nonce_b64: 'bm9uY2UtbHQ',
        dh_salt_b64: 'c2FsdA',
        ephemeral_consumer_pubkey_b64: 'cHVi',
        ephemeral_consumer_wrapped_privkey_b64: 'd3JhcHBlZA',
        ephemeral_consumer_wrapped_privkey_nonce_b64: 'bm9uY2Utd3JhcA',
      },
    });
  });

  it('renders the documented 503', async () => {
    const moduleRef = await Test.createTestingModule({
      imports: [BookingModule],
    })
      .overrideProvider(BOOKING_JOURNEY_GRPC_CLIENT)
      .useValue({
        getBooking: () => {
          throw new Error('BOOKING_READ_AUDIT_UNAVAILABLE: no sink');
        },
      })
      .compile();
    const a = moduleRef.createNestApplication();
    a.setGlobalPrefix('api', { exclude: ['healthz', 'readyz', 'metrics'] });
    await a.listen(0);
    const addr = a.getHttpServer().address() as AddressInfo;
    const url = `http://127.0.0.1:${addr.port}`;
    const res = await fetch(`${url}/api/v1/bookings/b1`);
    expect(res.status).toBe(503);
    await a.close();
  });
});
