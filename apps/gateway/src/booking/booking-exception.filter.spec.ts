import { ArgumentsHost, HttpException, HttpStatus } from '@nestjs/common';
import { Response } from 'express';
import { BookingHttpExceptionFilter } from './booking-exception.filter';
import { mapBookingMachineCode } from './booking-error-allowlist';

describe('BookingHttpExceptionFilter', () => {
  function makeHost() {
    const res = {
      status: jest.fn().mockReturnThis(),
      json: jest.fn().mockReturnThis(),
    } as unknown as Response;
    const host = {
      switchToHttp: () => ({ getResponse: () => res }),
    } as unknown as ArgumentsHost;
    return { res, host };
  }

  it('renders a documented refusal status for a raw Error carrying a machine code', () => {
    const { res, host } = makeHost();
    const filter = new BookingHttpExceptionFilter();
    filter.catch(new Error('BOOKING_READ_AUDIT_UNAVAILABLE: no sink'), host);
    const expected = mapBookingMachineCode('BOOKING_READ_AUDIT_UNAVAILABLE');
    expect((res as any).status).toHaveBeenCalledWith(expected.status);
    expect((res as any).json).toHaveBeenCalledWith(expected.body);
  });

  it('renders an HttpException envelope verbatim', () => {
    const { res, host } = makeHost();
    const filter = new BookingHttpExceptionFilter();
    const body = {
      code: 'booking_store_unavailable',
      message: 'booking store unavailable',
    };
    filter.catch(new HttpException(body, HttpStatus.SERVICE_UNAVAILABLE), host);
    expect((res as any).status).toHaveBeenCalledWith(
      HttpStatus.SERVICE_UNAVAILABLE,
    );
    expect((res as any).json).toHaveBeenCalledWith(body);
  });

  it('maps an unknown code to the generic upstream_error / 502', () => {
    const { res, host } = makeHost();
    const filter = new BookingHttpExceptionFilter();
    filter.catch(new Error('SOMETHING_NOT_IN_THE_TABLE: raw detail'), host);
    expect((res as any).status).toHaveBeenCalledWith(HttpStatus.BAD_GATEWAY);
  });
});
