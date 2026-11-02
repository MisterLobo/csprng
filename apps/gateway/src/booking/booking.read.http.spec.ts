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
              status: 1,
              createdAt: '2026-01-01T00:00:00Z',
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
      booking_id: 'b1',
      status: expect.any(String),
      created_at: '2026-01-01T00:00:00Z',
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
