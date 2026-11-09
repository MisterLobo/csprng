import { HttpException } from '@nestjs/common';
import { status } from '@grpc/grpc-js';
import { BackendError } from './backends';
import { AuthProxyService, authContext } from './auth.service';

/**
 * TKT-331i user ruling — gateway seam: a cross-identity email
 * duplicate must surface as 409 'email is already taken', never the
 * generic denial and never 502 upstream_error. Core answers
 * ALREADY_EXISTS 'email is already taken' (authz.ErrEmailAlreadyTaken
 * → enrollmentGRPCError); the auth translate maps that code onto the
 * named conflict envelope while the cause keeps the backend detail.
 */
describe('auth enroll cross-identity email taken', () => {
  function makeService(fail: BackendError): AuthProxyService {
    const signal = {
      finishRegistration: jest.fn(async () => {
        throw fail;
      }),
    };
    const core = {};
    return new AuthProxyService(signal as never, core as never);
  }

  it('maps ALREADY_EXISTS to 409 email_taken on enroll.finish', async () => {
    const svc = makeService(
      new BackendError(
        status.ALREADY_EXISTS,
        'PutRecord: email is already taken',
      ),
    );
    const ctx = authContext('req-taken-1', {
      bearerToken: undefined,
      hasCredentials: false,
    });
    let caught: unknown;
    try {
      await svc.enrollFinish(
        { sub: 'user@example.com', registrationUpload: Buffer.from('x') },
        ctx,
      );
    } catch (err) {
      caught = err;
    }
    expect(caught).toBeInstanceOf(HttpException);
    const http = caught as HttpException;
    expect(http.getStatus()).toBe(409);
    const body = http.getResponse() as Record<string, unknown>;
    expect(body['code']).toBe('email_taken');
    expect(body['message']).toBe('Email is already taken');
    expect(body['request_id']).toBe('req-taken-1');
    expect(http.message).not.toContain('upstream_error');
  });

  it('keeps the generic denial for UNAUTHENTICATED (no oracle leak)', async () => {
    const svc = makeService(
      new BackendError(status.UNAUTHENTICATED, 'PutRecord: denied'),
    );
    const ctx = authContext('req-denied-1', {
      bearerToken: undefined,
      hasCredentials: false,
    });
    let caught: unknown;
    try {
      await svc.enrollFinish(
        { sub: 'user@example.com', registrationUpload: Buffer.from('x') },
        ctx,
      );
    } catch (err) {
      caught = err;
    }
    expect(caught).toBeInstanceOf(HttpException);
    const http = caught as HttpException;
    expect(http.getStatus()).toBe(401);
    const body = http.getResponse() as Record<string, unknown>;
    expect(body['code']).toBe('invalid_or_expired');
  });
});
