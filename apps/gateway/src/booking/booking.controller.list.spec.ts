import { Test, TestingModule } from '@nestjs/testing';
import { of, throwError } from 'rxjs';
import { BookingController } from './booking.controller';
import { BOOKING_JOURNEY_GRPC_CLIENT } from './booking-grpc-tokens';
import { AVAILABILITY_GRPC_CLIENT } from '../availability/availability-grpc-tokens';
import { BookingStatus } from '../proto/csprng/booking/v1/booking';

// TKT-307a: GET /v1/bookings — bearer-metadata forward, status
// translation, fail-closed refuse() on downstream error.

describe('BookingController (list)', () => {
  let controller: BookingController;
  let listBookingsImpl: (...args: any[]) => any;
  let seenMetadata: any;
  let seenRequest: any;

  const bookingView = {
    id: 'b1',
    providerId: 'p1',
    status: BookingStatus.BOOKING_STATUS_PENDING,
    slotStartUtc: '2026-11-07T09:00:00Z',
    slotEndUtc: '2026-11-07T10:00:00Z',
    createdAt: '2026-11-06T00:00:00Z',
  };

  beforeEach(async () => {
    seenMetadata = undefined;
    seenRequest = undefined;
    listBookingsImpl = () =>
      of({ bookings: [bookingView], nextCursor: 'cursor-2' });

    const module: TestingModule = await Test.createTestingModule({
      controllers: [BookingController],
      providers: [
        {
          provide: BOOKING_JOURNEY_GRPC_CLIENT,
          useValue: {
            listBookings: (req: any, metadata: any) => {
              seenRequest = req;
              seenMetadata = metadata;
              return listBookingsImpl(req, metadata);
            },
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

  const reqWith = (headers: Record<string, string>) => ({ headers }) as any;

  it('forwards the bearer JWT as authorization metadata and projects rows', async () => {
    const res = await controller.listBookings(
      { cursor: 'c1', page_size: '25' },
      reqWith({ authorization: 'Bearer abc' }),
    );

    expect(seenMetadata.get('authorization')).toEqual(['Bearer abc']);
    expect(seenRequest).toEqual({ cursor: 'c1', pageSize: 25 });
    expect(res).toEqual({
      bookings: [
        {
          booking_id: 'b1',
          provider_id: 'p1',
          status: 'PENDING',
          slot_start_utc: '2026-11-07T09:00:00Z',
          slot_end_utc: '2026-11-07T10:00:00Z',
          created_at: '2026-11-06T00:00:00Z',
        },
      ],
      next_cursor: 'cursor-2',
    });
  });

  it('defaults absent query params to an empty cursor and pageSize 0', async () => {
    await controller.listBookings({}, reqWith({}));
    expect(seenRequest).toEqual({ cursor: '', pageSize: 0 });
    expect(seenMetadata.get('authorization')).toEqual([]);
  });

  it('refuses the row (never guesses a chip) on an UNSPECIFIED status', async () => {
    listBookingsImpl = () =>
      of({
        bookings: [
          { ...bookingView, status: BookingStatus.BOOKING_STATUS_UNSPECIFIED },
        ],
        nextCursor: '',
      });

    await expect(
      controller.listBookings({}, reqWith({})),
    ).rejects.toMatchObject({
      status: 503,
      response: { code: 'booking_store_unavailable' },
    });
  });

  it('refuses fail-closed on a downstream error', async () => {
    listBookingsImpl = () =>
      throwError(() => new Error('BOOKING_STORE_UNAVAILABLE: down'));

    await expect(
      controller.listBookings({}, reqWith({})),
    ).rejects.toMatchObject({
      status: 503,
      response: { code: 'booking_store_unavailable' },
    });
  });
});
