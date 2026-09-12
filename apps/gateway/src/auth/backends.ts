import { Injectable, Logger, OnModuleDestroy } from '@nestjs/common';
import {
  ChannelCredentials,
  Metadata,
  ServiceError,
  status,
} from '@grpc/grpc-js';
import {
  AuthServiceClient,
  type ExchangeAssertionResponse,
} from '../proto/csprng/auth/v1/auth';
import {
  OpaqueAuthServiceClient,
  type FinishLoginResponse,
  type StartLoginResponse,
} from '../proto/csprng/signal/v1/opaque';

/**
 * Auth backend seams (TKT-070 Phase 3, Gateway thin proxy).
 *
 * Mirrors the TKT-049 `TENANT_JOURNEY_BACKEND` pattern: one injectable seam
 * per backend runtime, grpc-js adapters built on the generated stubs
 * (`ChannelCredentials`, per-call deadline, Metadata, code-preserving error
 * mapping). No silent mocks — unreachable backends surface as UNAVAILABLE
 * and the service translates that to 503 (never fabricated success).
 */

/** DI token for the Signal `OpaqueAuthService` grpc-js backend. */
export const SIGNAL_AUTH_BACKEND = 'SIGNAL_AUTH_BACKEND';

/** DI token for the Core `AuthService` grpc-js backend. */
export const CORE_AUTH_BACKEND = 'CORE_AUTH_BACKEND';

/** Per-call deadline for auth forwards (fail fast, don't hang callers). */
export const AUTH_FORWARD_DEADLINE_MS = 5000;

/** Default Core endpoint (Core `AuthService` on core `:50051`). */
export const DEFAULT_CORE_AUTH_GRPC_URL = 'localhost:50051';

/** Default Signal endpoint (mirrors the Signal-proxy default). */
export const DEFAULT_SIGNAL_AUTH_GRPC_URL = 'localhost:50051';

/** Forward context attached to every backend invocation. */
export interface BackendCallContext {
  requestId: string;
  /** Raw bearer token, forwarded as downstream metadata only when present. */
  bearerToken: string | undefined;
  deadlineMs: number;
}

/**
 * Downstream backend failure with the gRPC canonical code and the backend's
 * machine-code detail preserved distinctly (e.g. Core reuse-vs-revoked
 * machine codes stay distinguishable downstream). The service chains this
 * as the `cause` of the generic upstream HTTP error, so HTTP bodies stay
 * generic while the downstream distinction is never collapsed.
 */
export class BackendError extends Error {
  readonly grpcCode: status;
  readonly detail: string;

  constructor(grpcCode: status, detail: string) {
    super(`auth backend failed (code=${status[grpcCode] ?? grpcCode})`);
    this.name = 'BackendError';
    this.grpcCode = grpcCode;
    this.detail = detail;
  }
}

/** Signal `OpaqueAuthService` seam (PAKE steps only; no enrollment here). */
export interface SignalAuthBackend {
  startLogin(
    input: { sub: string; credentialRequest: Buffer },
    ctx: BackendCallContext,
  ): Promise<{ attemptId: Buffer; credentialResponse: Buffer }>;
  finishLogin(
    input: { attemptId: Buffer; credentialFinalization: Buffer },
    ctx: BackendCallContext,
  ): Promise<{ assertion: Buffer }>;
  /** Server public key / salt fetch — the client derives locally. No secret
   *  material crosses the wire; the bytes are purely the server's long-term
   *  public key (raw serialization), safe to cache client-side. */
  getPublicInfo(
    input: unknown,
    ctx: BackendCallContext,
  ): Promise<{ publicInfo: Buffer }>;
}

/** Core `AuthService` seam (exchange only; Core owns mint/rotation/revoke). */
export interface CoreAuthBackend {
  exchangeAssertion(
    input: { assertion: Buffer },
    ctx: BackendCallContext,
  ): Promise<CoreToken>;
  /** Core RevokeToken: mark a presented JWT as revoked in the Core denylist.
   *  Idempotent — re-presenting a revoked token still returns `revoked: true`.
   *  Generic 503 while upstream unavailable; generic error envelope on other
   *  failures; the denylist key is a fingerprint of the token bytes, never
   *  the raw JWT string (which is never logged or stored). */
  revokeToken(
    input: { token: Buffer },
    ctx: BackendCallContext,
  ): Promise<{ revoked: boolean }>;
}

/** Core `ExchangeAssertion` result, forwarded to the client unchanged. */
export interface CoreToken {
  token: Buffer;
  tokenType: string;
  expiresIn: number;
  subject: string;
  tenantId: string;
  roles: string[];
}

function metadataFor(ctx: BackendCallContext): Metadata {
  const metadata = new Metadata();
  metadata.set('x-request-id', ctx.requestId);
  if (ctx.bearerToken) {
    metadata.set('authorization', `Bearer ${ctx.bearerToken}`);
  }
  return metadata;
}

function deadlineFor(ctx: BackendCallContext): Date {
  return new Date(Date.now() + ctx.deadlineMs);
}

function toBackendError(method: string, err: ServiceError): BackendError {
  // Transport failures may carry no code — fail closed as UNAVAILABLE.
  const code = typeof err.code === 'number' ? err.code : status.UNAVAILABLE;
  const raw = typeof err.message === 'string' ? err.message : 'unknown error';
  return new BackendError(code, `${method}: ${raw}`);
}

/**
 * grpc-js adapter for Signal `OpaqueAuthService` (TKT-049 adapter pattern:
 * insecure mesh-internal credentials, per-call deadline, request-id/bearer
 * metadata, code-preserving errors, client closed on module destroy).
 */
@Injectable()
export class SignalOpaqueGrpcBackend
  implements SignalAuthBackend, OnModuleDestroy
{
  private readonly logger = new Logger(SignalOpaqueGrpcBackend.name);
  private readonly client: OpaqueAuthServiceClient;

  constructor() {
    const endpoint =
      process.env.SIGNAL_GRPC_URL || DEFAULT_SIGNAL_AUTH_GRPC_URL;
    this.logger.log(`Signal OpaqueAuth backend target: ${endpoint}`);
    this.client = new OpaqueAuthServiceClient(
      endpoint,
      ChannelCredentials.createInsecure(),
    );
  }

  onModuleDestroy() {
    this.client.close();
  }

  startLogin(
    input: { sub: string; credentialRequest: Buffer },
    ctx: BackendCallContext,
  ): Promise<{ attemptId: Buffer; credentialResponse: Buffer }> {
    return new Promise((resolve, reject) => {
      this.client.startLogin(
        { sub: input.sub, credentialRequest: input.credentialRequest },
        metadataFor(ctx),
        { deadline: deadlineFor(ctx) },
        (err: ServiceError | null, response: StartLoginResponse) => {
          if (err) {
            reject(toBackendError('StartLogin', err));
            return;
          }
          resolve({
            attemptId: Buffer.from(response.attemptId),
            credentialResponse: Buffer.from(response.credentialResponse),
          });
        },
      );
    });
  }

  finishLogin(
    input: { attemptId: Buffer; credentialFinalization: Buffer },
    ctx: BackendCallContext,
  ): Promise<{ assertion: Buffer }> {
    return new Promise((resolve, reject) => {
      this.client.finishLogin(
        {
          attemptId: input.attemptId,
          credentialFinalization: input.credentialFinalization,
        },
        metadataFor(ctx),
        { deadline: deadlineFor(ctx) },
        (err: ServiceError | null, response: FinishLoginResponse) => {
          if (err) {
            reject(toBackendError('FinishLogin', err));
            return;
          }
          resolve({ assertion: Buffer.from(response.assertion) });
        },
      );
    });
  }

  /** Signal GetPublicInfo: return the server's long-term public key bytes. */
  getPublicInfo(
    input: unknown,
    ctx: BackendCallContext,
  ): Promise<{ publicInfo: Buffer }> {
    return new Promise((resolve, reject) => {
      this.client.getPublicInfo(
        {},
        metadataFor(ctx),
        { deadline: deadlineFor(ctx) },
        (err: ServiceError | null, response: GetPublicInfoResponse) => {
          if (err) {
            reject(toBackendError('GetPublicInfo', err));
            return;
          }
          resolve({ publicInfo: Buffer.from(response.publicInfo) });
        },
      );
    });
  }

  /** Core RevokeToken: mark a presented JWT as revoked in the Core denylist. */
  revokeToken(
    input: { token: Buffer },
    ctx: BackendCallContext,
  ): Promise<{ revoked: boolean }> {
    return new Promise((resolve, reject) => {
      this.client.revokeToken(
        { token: input.token },
        metadataFor(ctx),
        { deadline: deadlineFor(ctx) },
        (err: ServiceError | null, response: RevokeTokenResponse) => {
          if (err) {
            reject(toBackendError('RevokeToken', err));
            return;
          }
          resolve({ revoked: response.revoked });
        },
      );
    });
  }
}

/**
 * grpc-js adapter for Signal `OpaqueAuthService` (same pattern: insecure
 * mesh-internal credentials, per-call deadline, request-id/bearer
 * metadata, code-preserving errors, client closed on module destroy).
 */
@Injectable()
export class CoreAuthGrpcBackend implements CoreAuthBackend, OnModuleDestroy {
  private readonly logger = new Logger(CoreAuthGrpcBackend.name);
  private readonly client: AuthServiceClient;

  constructor() {
    const endpoint = process.env.CORE_GRPC_URL || DEFAULT_CORE_AUTH_GRPC_URL;
    this.logger.log(`Core Auth backend target: ${endpoint}`);
    this.client = new AuthServiceClient(
      endpoint,
      ChannelCredentials.createInsecure(),
    );
  }

  onModuleDestroy() {
    this.client.close();
  }

  exchangeAssertion(
    input: { assertion: Buffer },
    ctx: BackendCallContext,
  ): Promise<CoreToken> {
    return new Promise((resolve, reject) => {
      this.client.exchangeAssertion(
        {
          assertion: input.assertion,
          pakeProof: Buffer.alloc(0),
          pakeRecord: Buffer.alloc(0),
        },
        metadataFor(ctx),
        { deadline: deadlineFor(ctx) },
        (err: ServiceError | null, response: ExchangeAssertionResponse) => {
          if (err) {
            reject(toBackendError('ExchangeAssertion', err));
            return;
          }
          resolve({
            token: Buffer.from(response.token),
            tokenType: response.tokenType,
            expiresIn: response.expiresIn,
            subject: response.subject,
            tenantId: response.tenantId,
            roles: [...response.roles],
          });
        },
      );
    });
  }
}
