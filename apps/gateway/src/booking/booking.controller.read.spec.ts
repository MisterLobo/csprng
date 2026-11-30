import { Test, TestingModule } from '@nestjs/testing';
import { of } from 'rxjs';
import { BookingController } from './booking.controller';
import { BOOKING_JOURNEY_GRPC_CLIENT } from './booking-grpc-tokens';
import { AVAILABILITY_GRPC_CLIENT } from '../availability/availability-grpc-tokens';

describe('BookingController (read)', () => {
  let controller: BookingController;

  beforeEach(async () => {
    const module: TestingModule = await Test.createTestingModule({
      controllers: [BookingController],
      providers: [
        {
          provide: BOOKING_JOURNEY_GRPC_CLIENT,
          useValue: {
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
          },
        },
        {
          provide: AVAILABILITY_GRPC_CLIENT,
          useValue: {},
        },
      ],
    }).compile();
    controller = module.get<BookingController>(BookingController);
  });

  it('calls getBooking with the booking id and projects the body', async () => {
    const res = await controller.readBooking('b1');
    expect(res).toEqual({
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
});
