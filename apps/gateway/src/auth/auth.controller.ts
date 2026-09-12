import {
  Body,
  Controller,
  Headers,
  HttpCode,
  HttpException,
  HttpStatus,
  Logger,
  Post,
} from '@nestjs/common';
import { randomUUID } from 'node:crypto';
import { AuthProxyService, authContext } from './auth.service';
import type { CoreToken } from './backends';
import {
  parseLoginBody,
  parseRefreshBody,
  parseValidateBody,
  toAuthEnvelope,
  type AuthErrorEnvelope,
} from './dto';
import { extractBearerToken } from '../tenant-journey/jwt-hook';

/**
 * Browser-facing auth REST surface (TKT-070 Phase 3, proxy only).
 *
 * Mounted at `v1/auth` so the served paths are `/api/v1/auth/*` under the
 * gateway's global `api` prefix (see `main.ts`), matching the ticket's
 * public surface (`/login`, `/validate`, `/logout`, `/refresh`).
 *
 * Thin-controller discipline: boundary validation only (400), request
 * context via the shared TKT-052 JWT hook seam (`extractBearerToken` —
 * extract-only, reused here for downstream metadata, never trusted for
 * authorization), everything else delegated to `AuthProxyService`. The
 * Gateway holds no JWT state: `logout` is a stateless client-clear ack and
 * revocation itself is Core-side (`AuthService.RevokeToken`).
 */
@Controller('v1/auth')
export class AuthController {
  private readonly logger = new Logger(AuthController.name);

  constructor(private readonly auth: AuthProxyService) {}

  private fail(
    code: string,
    message: string,
    requestId: string,
    status: HttpStatus,
  ): never {
    this.logger.warn(`${code} request_id=${requestId}`);
    const body: AuthErrorEnvelope = toAuthEnvelope(code, message, requestId);
    throw new HttpException(body, status);
  }

  /** Core JWT bytes → edge JSON (base64 framing, payloads verbatim). */
  private tokenBody(token: CoreToken): Record<string, unknown> {
    return {
      token: token.token.toString('base64'),
      token_type: token.tokenType,
      expires_in: token.expiresIn,
      subject: token.subject,
      tenant_id: token.tenantId,
      roles: [...token.roles],
    };
  }

  @Post('login')
  @HttpCode(200)
  async login(
    @Body() body: unknown,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<Record<string, unknown>> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const ctx = authContext(requestId, extractBearerToken(authorization));
    const parsed = parseLoginBody(body);
    if ('failure' in parsed) {
      this.fail(
        parsed.failure.code,
        parsed.failure.message,
        requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    if (parsed.input.kind === 'start') {
      const out = await this.auth.loginStart(
        {
          sub: parsed.input.sub,
          credentialRequest: parsed.input.credentialRequest,
        },
        ctx,
      );
      return {
        attempt_id: out.attemptId.toString('base64'),
        credential_response: out.credentialResponse.toString('base64'),
      };
    }
    const token = await this.auth.loginFinish(
      {
        attemptId: parsed.input.attemptId,
        credentialFinalization: parsed.input.credentialFinalization,
      },
      ctx,
    );
    return this.tokenBody(token);
  }

  @Post('validate')
  @HttpCode(200)
  async validate(
    @Body() body: unknown,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<Record<string, unknown>> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const ctx = authContext(requestId, extractBearerToken(authorization));
    const parsed = parseValidateBody(body);
    if ('failure' in parsed) {
      this.fail(
        parsed.failure.code,
        parsed.failure.message,
        requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    const token = await this.auth.validate(
      { assertion: parsed.assertion },
      ctx,
    );
    return this.tokenBody(token);
  }

  @Post('logout')
  @HttpCode(200)
  logout(
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Record<string, unknown> {
    // Stateless client-clear: the Gateway holds no JWT state, so there is
    // nothing to revoke here — revocation is Core-side (`RevokeToken`).
    // The bearer hook is reused for presence-only observability (never the
    // token value).
    const requestId = requestIdHeader?.trim() || randomUUID();
    const caller = extractBearerToken(authorization);
    this.logger.log(
      `logout request_id=${requestId} outcome=ok ` +
        `auth=${caller.hasCredentials ? 'bearer' : 'none'}`,
    );
    return { cleared: true };
  }

  @Post('refresh')
  @HttpCode(200)
  async refresh(
    @Body() body: unknown,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<Record<string, unknown>> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const ctx = authContext(requestId, extractBearerToken(authorization));
    const parsed = parseRefreshBody(body);
    if ('failure' in parsed) {
      this.fail(
        parsed.failure.code,
        parsed.failure.message,
        requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    const token = await this.auth.refresh({ token: parsed.token }, ctx);
    return this.tokenBody(token);
  }

  @Post('public-info')
  @HttpCode(200)
  async publicInfo(
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<Record<string, unknown>> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const ctx = authContext(requestId, extractBearerToken(authorization));
    const out = await this.auth.getPublicInfo(ctx);
    return { publicInfo: out.publicInfo };
  }

  @Post('revoke')
  @HttpCode(200)
  async revoke(
    @Body() body: { token: string },
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<Record<string, unknown>> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const out = await this.auth.revokeToken(body, requestId, authorization);
    return { revoked: out.revoked };
  }
}
