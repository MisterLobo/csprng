import { BadRequestException, HttpException, Logger } from '@nestjs/common';
import { Metadata } from '@grpc/grpc-js';
import { BookingController } from './booking.controller';
import { of, throwError } from 'rxjs';

/**
 * AC14 / AC20 / AC24 — the booking leg fails closed.
 *
 * The consumer-identity seam and the tri-state slot checker are PORTs
 * whose production wiring is unpopulated; tests inject DOUBLES
 * (ADR-039 D19c/D20a/D32a). A double is the sanctioned way to exercise
 * the refused path — a production substitute is forbidden.
 */

function reqWith(headers: Record<string, string> = {}) {
  return { headers } as any;
}

function rejectingClient(message: string) {
  return {
    querySlots: () => throwError(() => new Error(message)),
  } as any;
}

describe('BookingController (TKT-051a AC14/AC20/AC24)', () => {
  const availabilityOk = {
    querySlots: () =>
      of({
        providerId: 'prov-1',
        slots: [
          {
            startUtc: '2026-11-01T09:00:00Z',
            endUtc: '2026-11-01T09:30:00Z',
          },
        ],
        nextCursor: '',
        windowAdjusted: false,
      }),
  } as any;

  const availabilityEmpty = {
    querySlots: () =>
      of({
        providerId: 'prov-1',
        slots: [],
        nextCursor: '',
        windowAdjusted: false,
      }),
  } as any;

  const bookingOk = {
    createBooking: () =>
      of({
        transition: {
          booking: {
            id: 'bk-1',
            status: 'HELD',
            createdAt: '2026-11-01T08:00:00Z',
          },
        },
      }),
    getBooking: () =>
      of({
        booking: {
          id: 'bk-1',
          status: 'HELD',
          createdAt: '2026-11-01T08:00:00Z',
        },
      }),
    cancelBooking: () => of({}),
  } as any;

  describe('POST /v1/bookings (AC14)', () => {
    it('refuses with CONSUMER_IDENTITY_UNAVAILABLE when x-consumer-id is absent', async () => {
      const handler = new BookingController(bookingOk, availabilityOk);
      await expect(
        handler.createBooking({}, reqWith({ 'idempotency-key': 'k1' })),
      ).rejects.toThrow('CONSUMER_IDENTITY_UNAVAILABLE');
    });

    it('refuses with IDEMPOTENCY_KEY_REQUIRED when the key is absent', async () => {
      const handler = new BookingController(bookingOk, availabilityOk);
      await expect(
        handler.createBooking({}, reqWith({ 'x-consumer-id': 'c-1' })),
      ).rejects.toThrow('IDEMPOTENCY_KEY_REQUIRED');
    });

    it('returns the 422 off-schedule class when no bookable slot exists in the window', async () => {
      const handler = new BookingController(bookingOk, availabilityEmpty);
      await expect(
        handler.createBooking(
          { providerId: 'prov-1', slotStartUtc: 'x', slotEndUtc: 'y' } as any,
          reqWith({ 'x-consumer-id': 'c-1', 'idempotency-key': 'k1' }),
        ),
      ).rejects.toThrow('SLOT_UNAVAILABLE');
    });

    it('returns the 409 occupied class when the saga answers occupied', async () => {
      const occupied = {
        createBooking: () => throwError(() => new Error('SLOT_OCCUPIED')),
        cancelBooking: () => of({}),
      } as any;
      const handler = new BookingController(occupied, availabilityOk);
      await expect(
        handler.createBooking(
          { providerId: 'prov-1', slotStartUtc: 'x', slotEndUtc: 'y' } as any,
          reqWith({ 'x-consumer-id': 'c-1', 'idempotency-key': 'k1' }),
        ),
      ).rejects.toBeInstanceOf(BadRequestException);
    });

    it('returns only booking_id / status / created_at on success (no consumer_id / tenant_id / money)', async () => {
      const handler = new BookingController(bookingOk, availabilityOk);
      const out = await handler.createBooking(
        { providerId: 'prov-1', slotStartUtc: 'x', slotEndUtc: 'y' },
        reqWith({ 'x-consumer-id': 'c-1', 'idempotency-key': 'k1' }),
      );
      expect(Object.keys(out as any).sort()).toEqual([
        'booking_id',
        'created_at',
        'status',
      ]);
    });

    it('resolves snake_case body keys (provider_id/slot_start/slot_end) for the web payload', async () => {
      // TKT-051u: the web layer sends snake_case keys (provider_id, slot_start,
      // slot_end) per its CreateBookingRequest (api.ts BookingCreateFields).
      // The gateway must read those keys and forward them as the proto's
      // camelCase providerId/slotStartUtc/slotEndUtc to core.
      const bookingCalls: Array<{ request: any; metadata: Metadata }> = [];
      const queryCalls: Array<{ request: any; metadata: Metadata }> = [];
      const capturedClient = {
        createBooking: (request: any, metadata: Metadata) => {
          bookingCalls.push({ request, metadata });
          return of({
            transition: {
              booking: {
                id: 'bk-1',
                status: 'HELD',
                createdAt: '2026-11-01T08:00:00Z',
              },
            },
          });
        },
        cancelBooking: () => of({}),
      } as any;
      const capturedAvailability = {
        querySlots: (request: any, metadata: Metadata) => {
          queryCalls.push({ request, metadata });
          return availabilityOk.querySlots();
        },
      } as any;
      const handler = new BookingController(
        capturedClient,
        capturedAvailability,
      );
      const out = await handler.createBooking(
        {
          provider_id: 'prov-1',
          slot_start: '2026-11-01T09:00:00Z',
          slot_end: '2026-11-01T10:00:00Z',
        } as any,
        reqWith({
          'x-consumer-id': 'c-1',
          'idempotency-key': 'k1',
          authorization: 'Bearer test-jwt',
        }),
      );

      // snake_case provider_id is resolved and forwarded as camelCase
      expect(queryCalls).toHaveLength(1);
      expect(queryCalls[0].request.providerId).toBe('prov-1');
      expect(queryCalls[0].request.startDate).toBe('2026-10-31');
      expect(queryCalls[0].request.endDate).toBe('2026-11-02');

      // the create RPC carries the resolved camelCase fields
      expect(bookingCalls).toHaveLength(1);
      expect(bookingCalls[0].request.providerId).toBe('prov-1');
      expect(bookingCalls[0].request.slotStartUtc).toBe('2026-11-01T09:00:00Z');
      expect(bookingCalls[0].request.slotEndUtc).toBe('2026-11-01T10:00:00Z');

      // success envelope is still stripped to booking_id / status / created_at
      expect(Object.keys(out as any).sort()).toEqual([
        'booking_id',
        'created_at',
        'status',
      ]);
    });

    it('forwards the bearer token as gRPC authorization metadata on createBooking', async () => {
      const bookingCalls: Array<{ request: any; metadata: Metadata }> = [];
      const queryCalls: Array<{ request: any; metadata: Metadata }> = [];
      const capturedClient = {
        createBooking: (request: any, metadata: Metadata) => {
          bookingCalls.push({ request, metadata });
          return of({
            transition: {
              booking: {
                id: 'bk-1',
                status: 'HELD',
                createdAt: '2026-11-01T08:00:00Z',
              },
            },
          });
        },
        cancelBooking: () => of({}),
      } as any;
      const capturedAvailability = {
        querySlots: (request: any, metadata: Metadata) => {
          queryCalls.push({ request, metadata });
          return availabilityOk.querySlots();
        },
      } as any;
      const handler = new BookingController(
        capturedClient,
        capturedAvailability,
      );
      const out = await handler.createBooking(
        {
          providerId: 'prov-1',
          slotStartUtc: '2026-11-01T09:00:00Z',
          slotEndUtc: '2026-11-01T10:00:00Z',
        },
        reqWith({
          'x-consumer-id': 'c-1',
          'idempotency-key': 'k1',
          authorization: 'Bearer test-jwt',
        }),
      );

      // availabilityReq dates are derived from the body's RFC3339 window,
      // converted to YYYY-MM-DD (proto google.type.Date), not left empty.
      expect(queryCalls).toHaveLength(1);
      expect(queryCalls[0].request.providerId).toBe('prov-1');
      expect(queryCalls[0].request.startDate).toBe('2026-10-31');
      expect(queryCalls[0].request.endDate).toBe('2026-11-02');

      // Bearer rides BOTH gRPC hops — availability (querySlots) AND booking
      // (createBooking). Core's interceptor enforces bearer on both.
      expect(queryCalls[0].metadata.get('authorization')).toEqual([
        'Bearer test-jwt',
      ]);

      // The bearer rides the gRPC hop as `authorization` metadata; x-consumer-id
      // is NOT forwarded — Core resolves identity from the bearer's `sub` claim.
      expect(bookingCalls).toHaveLength(1);
      expect(bookingCalls[0].metadata.get('authorization')).toEqual([
        'Bearer test-jwt',
      ]);
      expect(bookingCalls[0].metadata.get('x-consumer-id')).toEqual([]);

      // Success still returns the stripped envelope (no consumer_id/tenant_id/money).
      expect(Object.keys(out as any).sort()).toEqual([
        'booking_id',
        'created_at',
        'status',
      ]);
    });

    it('forwards the booking envelope', async () => {
      const bookingCalls: Array<{ request: any; metadata: Metadata }> = [];
      const capturedClient = {
        createBooking: (request: any, metadata: Metadata) => {
          bookingCalls.push({ request, metadata });
          return of({
            transition: {
              booking: {
                id: 'bk-1',
                status: 'HELD',
                createdAt: '2026-11-01T08:00:00Z',
              },
            },
          });
        },
        cancelBooking: () => of({}),
      } as any;
      const capturedAvailability = {
        querySlots: () => availabilityOk.querySlots(),
      } as any;
      const handler = new BookingController(
        capturedClient,
        capturedAvailability,
      );
      const envelope = {
        alg: 'AES-256-GCM',
        version: 1,
        bookingId: 'client-bk-1',
        ciphertextEphemeralB64: 'AAAA',
      };
      await handler.createBooking(
        {
          providerId: 'prov-1',
          slotStartUtc: '2026-11-01T09:00:00Z',
          slotEndUtc: '2026-11-01T10:00:00Z',
          bookingEnvelope: envelope,
        } as any,
        reqWith({ 'x-consumer-id': 'c-1', 'idempotency-key': 'k1' }),
      );
      expect(bookingCalls).toHaveLength(1);
      expect(bookingCalls[0].request.bookingEnvelope).toEqual(envelope);
    });

    it('Bookings create forwards flat web envelope to gRPC', async () => {
      // TKT-155f: the exact body shape built by create-booking.ts:202-222
      // (web bookingRequestBody). Every envelope key is FLAT at the top
      // level; the gateway must map it into the nested gRPC envelope.
      const bookingCalls: Array<{ request: any; metadata: Metadata }> = [];
      const capturedClient = {
        createBooking: (request: any, metadata: Metadata) => {
          bookingCalls.push({ request, metadata });
          return of({
            transition: {
              booking: {
                id: 'bk-1',
                status: 'HELD',
                createdAt: '2026-11-01T08:00:00Z',
              },
            },
          });
        },
        cancelBooking: () => of({}),
      } as any;
      const capturedAvailability = {
        querySlots: () => availabilityOk.querySlots(),
      } as any;
      const handler = new BookingController(
        capturedClient,
        capturedAvailability,
      );

      const expectedEnvelope = {
        alg: 'AES-256-GCM',
        version: 1,
        bookingId: 'client-bk-1',
        ciphertextEphemeralB64: 'AAAA',
        ciphertextEphemeralNonceB64: 'BBBB',
        ciphertextLtB64: 'CCCC',
        ciphertextLtNonceB64: 'DDDD',
        dhSaltB64: 'EEEE',
        ephemeralConsumerPubkeyB64: 'FFFF',
        ephemeralConsumerWrappedPrivkeyB64: 'GGGG',
        ephemeralConsumerWrappedPrivkeyNonceB64: 'HHHH',
      };

      await handler.createBooking(
        {
          provider_id: 'prov-1',
          slot_start: '2026-11-01T09:00:00Z',
          slot_end: '2026-11-01T10:00:00Z',
          alg: 'AES-256-GCM',
          version: 1,
          bookingId: 'client-bk-1',
          ciphertextEphemeralB64: 'AAAA',
          ciphertextEphemeralNonceB64: 'BBBB',
          ciphertextLtB64: 'CCCC',
          ciphertextLtNonceB64: 'DDDD',
          dhSaltB64: 'EEEE',
          ephemeralConsumerPubkeyB64: 'FFFF',
          ephemeralConsumerWrappedPrivkeyB64: 'GGGG',
          ephemeralConsumerWrappedPrivkeyNonceB64: 'HHHH',
        } as any,
        reqWith({ 'x-consumer-id': 'c-1', 'idempotency-key': 'k1' }),
      );

      expect(bookingCalls).toHaveLength(1);
      expect(bookingCalls[0].request.bookingEnvelope).toEqual(expectedEnvelope);
    });

    it('Bookings create forwards no envelope as undefined', async () => {
      const bookingCalls: Array<{ request: any; metadata: Metadata }> = [];
      const capturedClient = {
        createBooking: (request: any, metadata: Metadata) => {
          bookingCalls.push({ request, metadata });
          return of({
            transition: {
              booking: {
                id: 'bk-1',
                status: 'HELD',
                createdAt: '2026-11-01T08:00:00Z',
              },
            },
          });
        },
        cancelBooking: () => of({}),
      } as any;
      const capturedAvailability = {
        querySlots: () => availabilityOk.querySlots(),
      } as any;
      const handler = new BookingController(
        capturedClient,
        capturedAvailability,
      );

      await handler.createBooking(
        {
          provider_id: 'prov-1',
          slot_start: '2026-11-01T09:00:00Z',
          slot_end: '2026-11-01T10:00:00Z',
        } as any,
        reqWith({ 'x-consumer-id': 'c-1', 'idempotency-key': 'k1' }),
      );

      expect(bookingCalls).toHaveLength(1);
      expect(bookingCalls[0].request.bookingEnvelope).toBeUndefined();
    });

    it('Bookings create prefers flat envelope over nested on a mixed body', async () => {
      // TKT-155f: flat wins; the nested form is a fallback, never merged.
      const bookingCalls: Array<{ request: any; metadata: Metadata }> = [];
      const capturedClient = {
        createBooking: (request: any, metadata: Metadata) => {
          bookingCalls.push({ request, metadata });
          return of({
            transition: {
              booking: {
                id: 'bk-1',
                status: 'HELD',
                createdAt: '2026-11-01T08:00:00Z',
              },
            },
          });
        },
        cancelBooking: () => of({}),
      } as any;
      const capturedAvailability = {
        querySlots: () => availabilityOk.querySlots(),
      } as any;
      const handler = new BookingController(
        capturedClient,
        capturedAvailability,
      );

      await handler.createBooking(
        {
          provider_id: 'prov-1',
          slot_start: '2026-11-01T09:00:00Z',
          slot_end: '2026-11-01T10:00:00Z',
          alg: 'AES-256-GCM',
          version: 1,
          bookingId: 'flat-bk',
          bookingEnvelope: { alg: 'nested-only', bookingId: 'nested-bk' },
        } as any,
        reqWith({ 'x-consumer-id': 'c-1', 'idempotency-key': 'k1' }),
      );

      expect(bookingCalls).toHaveLength(1);
      expect(bookingCalls[0].request.bookingEnvelope).toEqual({
        alg: 'AES-256-GCM',
        version: 1,
        bookingId: 'flat-bk',
      });
    });
  });

  describe('POST /v1/bookings/:id/cancel (AC24)', () => {
    it('refuses with CONSUMER_IDENTITY_UNAVAILABLE when x-consumer-id is absent', async () => {
      const handler = new BookingController(bookingOk, availabilityOk);
      await expect(handler.cancelBooking('bk-1', reqWith({}))).rejects.toThrow(
        'CONSUMER_IDENTITY_UNAVAILABLE',
      );
    });

    it('returns {} on a successful cancel', async () => {
      const handler = new BookingController(bookingOk, availabilityOk);
      await expect(
        handler.cancelBooking('bk-1', reqWith({ 'x-consumer-id': 'c-1' })),
      ).resolves.toEqual({});
    });
  });

  describe('expires_at (hold expiry forwarding)', () => {
    const bookingWithExpiry = {
      createBooking: () =>
        of({
          transition: {
            booking: {
              id: 'bk-1',
              status: 'PENDING',
              createdAt: '2026-11-04T10:00:00Z',
              holdExpiresAt: '2026-11-04T10:15:00Z',
            },
          },
        }),
      cancelBooking: () => of({}),
    } as any;

    it('includes expires_at verbatim when the immediate response carries hold_expires_at', async () => {
      const handler = new BookingController(bookingWithExpiry, availabilityOk);
      const out = (await handler.createBooking(
        { providerId: 'prov-1', slotStartUtc: 'x', slotEndUtc: 'y' } as any,
        reqWith({ 'x-consumer-id': 'c-1', 'idempotency-key': 'k1' }),
      )) as any;
      expect(out.expires_at).toBe('2026-11-04T10:15:00Z');
    });

    it('omits expires_at entirely when the immediate response carries no hold_expires_at', async () => {
      const handler = new BookingController(bookingOk, availabilityOk);
      const out = (await handler.createBooking(
        { providerId: 'prov-1', slotStartUtc: 'x', slotEndUtc: 'y' } as any,
        reqWith({ 'x-consumer-id': 'c-1', 'idempotency-key': 'k1' }),
      )) as any;
      expect('expires_at' in out).toBe(false);
    });
  });

  describe('TKT-394 structured failure logging (AC6)', () => {
    it('TKT-394 refuse logs one structured error record', async () => {
      const records: unknown[][] = [];
      const spy = jest
        .spyOn(Logger.prototype, 'error')
        .mockImplementation((...args: unknown[]) => {
          records.push(args);
        });

      // A raw downstream failure carrying PII/SQL-shaped prose must be
      // masked to the generic 502 envelope and reduced to a closed class.
      const downstream = {
        listBookings: () =>
          throwError(
            () =>
              new Error(
                'resolve tenant scope for kid ggwp: invalid UUID length: 4',
              ),
          ),
      } as any;

      let thrown: unknown;
      try {
        const handler = new BookingController(downstream, availabilityOk);
        await handler.listBookings({}, reqWith({}));
      } catch (err) {
        thrown = err;
      } finally {
        spy.mockRestore();
      }

      // Envelope byte-identical: generic allowlisted 502 / upstream_error.
      expect(thrown).toBeInstanceOf(HttpException);
      expect((thrown as HttpException).getStatus()).toBe(502);
      expect((thrown as HttpException).getResponse()).toEqual({
        code: 'upstream_error',
        message: 'upstream error',
      });

      // Exactly one structured error record per masked failure.
      expect(records).toHaveLength(1);
      const payload = records[0][0] as {
        event: string;
        code: string;
        cause_class: string;
        request_id?: string;
      };
      expect(payload.code).toBe('upstream_error');
      expect([
        'identity_not_found',
        'scope_uuid_parse_failed',
        'tenant_resolve_failed',
        'grpc_downstream_unavailable',
        'other',
      ]).toContain(payload.cause_class);
      // No request_id is threaded to refuse(); the dispatch ruling omits it
      // rather than inventing cross-handler threading.
      expect(payload).not.toHaveProperty('request_id');
      // The raw downstream prose must never reach the log record.
      expect(JSON.stringify(payload)).not.toContain('invalid UUID');
      expect(JSON.stringify(payload)).not.toContain('ggwp');

      // Render the captured record to stdout in the pinned space-delimited
      // form the AC8 closed-set grep reads.
      process.stdout.write(
        `TKT-394 structured record: code=${payload.code} cause_class=${payload.cause_class}\n`,
      );
    });
  });
});
