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
                  status: 1,
                  createdAt: '2026-01-01T00:00:00Z',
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
      booking_id: 'b1',
      status: expect.any(String),
      created_at: '2026-01-01T00:00:00Z',
    });
  });
});
