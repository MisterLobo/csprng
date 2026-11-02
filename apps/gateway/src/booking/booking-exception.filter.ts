import {
  ArgumentsHost,
  Catch,
  ExceptionFilter,
  HttpException,
} from '@nestjs/common';
import { Response } from 'express';
import { mapBookingMachineCode } from './booking-error-allowlist';

@Catch()
export class BookingHttpExceptionFilter implements ExceptionFilter {
  catch(exception: unknown, host: ArgumentsHost): void {
    const response = host.switchToHttp().getResponse<Response>();
    let code: string | undefined;

    if (exception instanceof HttpException) {
      // `refuse()` / `toHttpException()` already mapped the downstream code
      // through `mapBookingMachineCode` (single renderer). Re-mapping the
      // (lowercase) browser body code would collapse every refusal to the
      // generic 502, so render the mapped envelope verbatim.
      const status = exception.getStatus();
      const body = exception.getResponse();
      response.status(status).json(body);
      return;
    } else if (exception instanceof Error) {
      try {
        const parsed = JSON.parse(exception.message);
        if (parsed && typeof parsed === 'object') {
          code = (parsed as Record<string, unknown>).code as string | undefined;
        }
      } catch {
        code = exception.message;
      }
    }

    const mapped = mapBookingMachineCode(code);
    response.status(mapped.status).json(mapped.body);
  }
}
