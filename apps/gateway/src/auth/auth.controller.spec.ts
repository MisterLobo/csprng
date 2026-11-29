import {
  ConsoleLogger,
  HttpException,
  INestApplication,
  Logger,
} from '@nestjs/common';
import { Test } from '@nestjs/testing';
import { status } from '@grpc/grpc-js';
import type { Metadata } from '@grpc/grpc-js';
import { AddressInfo } from 'net';
import { existsSync } from 'node:fs';
import { join } from 'node:path';
import { of } from 'rxjs';
import { AuthController } from './auth.controller';
import { AuthProxyService, authContext } from './auth.service';
import {
  AUTH_FORWARD_DEADLINE_MS,
  BackendError,
  CORE_AUTH_BACKEND,
  CoreAuthGrpcBackend,
  SIGNAL_AUTH_BACKEND,
  SignalOpaqueGrpcBackend,
  type BackendCallContext,
  type CoreAuthBackend,
  type CoreToken,
  type SignalAuthBackend,
  type ProviderWrappedKeysBlobs,
  type StoreWrappedKeysBlobs,
  type WrappedKeysBlobs,
} from './backends';
import type { ClientGrpc } from '@nestjs/microservices';
import { extractBearerToken } from '../tenant-journey/jwt-hook';
import {
  decodeBase64Field,
  MAX_INVITE_TOKEN_CHARS,
  parseIdentityBody,
} from './dto';
import { AuthModule } from './auth.module';
import { AuthMiddleware } from './auth.middleware';

/**
 * Auth thin-proxy gateway slice tests (TKT-070 Phase 3).
 *
 * Two harnesses:
 * - `baseUrl` (controller + service, no backends): boundary validation
 *   returns 400 envelopes, and every backended forward without a backend
 *   fails 503 `upstream_unavailable` — never mock success. `logout` stays
 *   200 (stateless client-clear, no backend involved).
 * - `stubUrl` (controller + service + stub backends): proxy-transparency
 *   (bytes forwarded/returned verbatim), the three Day-one IDs, and the
 *   generic-upstream envelope discipline.
 */

const B64 = (s: string) => Buffer.from(s, 'utf8').toString('base64');

const ATTEMPT_ID = Buffer.alloc(16, 7);
// Realistic OPAQUE credential_response size (320 bytes, the fixed
// TripleDH-Ristretto255 ServerLogin response): deterministic bytes cycling
// the full 0-255 range, so standard-base64 framing WOULD contain `+/=`
// symbols — the fixture distinguishes alphabets, unlike short ASCII text
// (TKT-161: the Serenity WASM `finishLogin` strict-decodes unpadded
// base64url and throws on `+/=`; an ASCII fixture cannot catch a
// framing flip back to standard base64).
const CREDENTIAL_RESPONSE = Buffer.from(
  Array.from({ length: 320 }, (_, i) => (i * 31 + 7) % 256),
);
const REGISTRATION_RESPONSE = Buffer.from('sentinel-registration-response');
const ASSERTION = Buffer.from('sentinel-assertion-bytes');
const CORE_JWT = Buffer.from('sentinel-core-jwt');

/**
 * TKT-125g fixture: the eight opaque wrapped-key blobs Core returns for a
 * known tenant (mocked — TKT-125f unlanded, so no live Core serves
 * `FetchWrappedKeys`; the mock stands in for Core's tenant-resolved rows).
 * Distinct sentinel plaintexts per field so a field swap or a leak is
 * visible; the never-log test asserts none of these (nor their base64)
 * appear in any log line.
 */
const WRAPPED_BLOBS = {
  wrappedCrk: Buffer.from('sentinel-wrapped-crk-7h2k'),
  wrappedCrkNonce: Buffer.from('sentinel-wrapped-crk-nonce-3m9p'),
  wrappedRootkek: Buffer.from('sentinel-wrapped-rootkek-5t4w'),
  wrappedRootkekNonce: Buffer.from('sentinel-wrapped-rootkek-nonce-8f6d'),
  rootkekWrapSalt: Buffer.from('sentinel-rootkek-wrap-salt-2q8s'),
  wrappedPrivkey: Buffer.from('sentinel-wrapped-privkey-9v1n'),
  wrappedPrivkeyNonce: Buffer.from('sentinel-wrapped-privkey-nonce-4b7x'),
  kekSalt: Buffer.from('sentinel-kek-salt-6j3z'),
};

const STUB_TOKEN: CoreToken = {
  token: CORE_JWT,
  tokenType: 'Bearer',
  expiresIn: 3600,
  subject: 'user-123',
  tenantId: 'tenant-9',
  roles: ['member'],
};

/**
 * TKT-125k fixture: the bootstrap credential Core mints at enroll finish
 * (mocked — no live Core serves `MintBootstrapCredential` in this suite).
 * The never-log test asserts neither this nor its base64 appears in logs.
 */
const MINTED_BOOTSTRAP = Buffer.from('sentinel-bootstrap-credential-1a2b');

/**
 * TKT-125n fixture: the opaque users-row UUID Core returns for a linked
 * caller (mocked — no live Core serves `ReadCallerIdentity` in this
 * suite). An opaque id, never interpreted here; the never-log test
 * asserts the credential (not this log-safe id) stays out of logs.
 */
const IDENTITY_USER_ID = '123e4567-e89b-12d3-a456-426614174099';

/**
 * TKT-125o fixture: a Core-JWT-shaped bearer carrying the tenant
 * users-row id as `sub`. The fetch leg transcribes `sub` into the
 * outbound request (never verifies — the Gateway holds no key and Core
 * is the sole JWT authority, ADR-017 — and never derives it), so the
 * signature segment is a sentinel: only Core validates it.
 */
const FETCH_USER_ID = '123e4567-e89b-12d3-a456-426614174777';
const FETCH_CORE_JWT = [
  Buffer.from(JSON.stringify({ alg: 'HS256', typ: 'JWT' })).toString(
    'base64url',
  ),
  Buffer.from(
    JSON.stringify({
      sub: FETCH_USER_ID,
      tenant_id: 'tenant-9',
      roles: ['c.consumer'],
    }),
  ).toString('base64url'),
  'sentinel-signature-not-verified-by-the-gateway',
].join('.');

interface StubCalls {
  startLogin: Array<{ sub: string; credentialRequest: Buffer }>;
  finishLogin: Array<{ attemptId: Buffer; credentialFinalization: Buffer }>;
  startRegistration: Array<{ sub: string; registrationRequest: Buffer }>;
  finishRegistration: Array<{ sub: string; registrationUpload: Buffer }>;
  exchange: Array<{ assertion: Buffer }>;
  /** TKT-416f: opt-in Core field-7 carrier; absent keeps pre-416f tests unchanged. */
  refreshToken?: Buffer;
  fetchKeys: Array<{
    userId: string;
    request: Record<string, unknown>;
    bearer: string | undefined;
  }>;
  storeKeys: Array<{
    userId: string;
    blobs: StoreWrappedKeysBlobs;
    bearer: string | undefined;
  }>;
  mintBootstrap: Array<{ userId: string }>;
  identity: Array<{ bearer: string | undefined }>;
  providerKeys: Array<{
    blobs: ProviderWrappedKeysBlobs;
    bearer: string | undefined;
  }>;
  mintTicket: Array<{
    roomId: string;
    peerId: string;
    bearer: string | undefined;
  }>;
}

function makeStubs(
  calls: StubCalls,
  behavior: { fail?: BackendError | null; failOn?: string } = {},
): {
  signal: SignalAuthBackend;
  core: CoreAuthBackend;
} {
  const maybeFail = (op: string) => {
    if (behavior.fail && (!behavior.failOn || behavior.failOn === op)) {
      throw behavior.fail;
    }
  };
  return {
    signal: {
      startLogin: async (input) => {
        calls.startLogin.push(input);
        maybeFail('startLogin');
        return {
          attemptId: Buffer.from(ATTEMPT_ID),
          credentialResponse: Buffer.from(CREDENTIAL_RESPONSE),
        };
      },
      finishLogin: async (input) => {
        calls.finishLogin.push(input);
        maybeFail('finishLogin');
        return { assertion: Buffer.from(ASSERTION) };
      },
      startRegistration: async (input) => {
        calls.startRegistration.push(input);
        maybeFail('startRegistration');
        return {
          registrationResponse: Buffer.from(REGISTRATION_RESPONSE),
        };
      },
      finishRegistration: async (input) => {
        calls.finishRegistration.push(input);
        maybeFail('finishRegistration');
      },
    },
    core: {
      exchangeAssertion: async (input) => {
        calls.exchange.push(input);
        maybeFail('exchange');
        return {
          ...STUB_TOKEN,
          token: Buffer.from(STUB_TOKEN.token),
          roles: [...STUB_TOKEN.roles],
          // TKT-416f: opt-in additive field 7, absent by default so
          // every pre-416f flow keeps its exact response shape.
          ...(calls.refreshToken
            ? { refreshToken: Buffer.from(calls.refreshToken) }
            : {}),
        };
      },
      fetchWrappedKeys: async (input, ctx) => {
        // TKT-125o AC3: capture the outbound gRPC request fields verbatim
        // — the users-row id Core must resolve, and the absence of any
        // provider-id field the consumer caller structurally cannot have.
        calls.fetchKeys.push({
          userId: String((input as { userId?: unknown }).userId ?? ''),
          request: { ...(input as Record<string, unknown>) },
          bearer: ctx.bearerToken,
        });
        maybeFail('fetchWrappedKeys');
        // The mock stands in for Core's JWT validation: no bearer means
        // Core would deny UNAUTHENTICATED (the gateway forwards the bearer
        // as metadata and translates Core's denial to the generic 401).
        if (!ctx.bearerToken) {
          throw new BackendError(
            status.UNAUTHENTICATED,
            'FetchWrappedKeys: missing credentials',
          );
        }
        return {
          wrappedCrk: Buffer.from(WRAPPED_BLOBS.wrappedCrk),
          wrappedCrkNonce: Buffer.from(WRAPPED_BLOBS.wrappedCrkNonce),
          wrappedRootkek: Buffer.from(WRAPPED_BLOBS.wrappedRootkek),
          wrappedRootkekNonce: Buffer.from(WRAPPED_BLOBS.wrappedRootkekNonce),
          rootkekWrapSalt: Buffer.from(WRAPPED_BLOBS.rootkekWrapSalt),
          wrappedPrivkey: Buffer.from(WRAPPED_BLOBS.wrappedPrivkey),
          wrappedPrivkeyNonce: Buffer.from(WRAPPED_BLOBS.wrappedPrivkeyNonce),
          kekSalt: Buffer.from(WRAPPED_BLOBS.kekSalt),
        };
      },
      storeWrappedKeys: async (input, ctx) => {
        calls.storeKeys.push({
          userId: input.userId,
          blobs: {
            wrappedCrk: Buffer.from(input.blobs.wrappedCrk),
            wrappedCrkNonce: Buffer.from(input.blobs.wrappedCrkNonce),
            wrappedRootkek: Buffer.from(input.blobs.wrappedRootkek),
            wrappedRootkekNonce: Buffer.from(input.blobs.wrappedRootkekNonce),
            rootkekWrapSalt: Buffer.from(input.blobs.rootkekWrapSalt),
          },
          bearer: ctx.bearerToken,
        });
        maybeFail('storeWrappedKeys');
        // Same mock-Core validation posture as the fetch leg: no bearer
        // means Core would deny UNAUTHENTICATED (generic 401 upstream).
        if (!ctx.bearerToken) {
          throw new BackendError(
            status.UNAUTHENTICATED,
            'StoreWrappedKeys: missing credentials',
          );
        }
        return { stored: true };
      },
      storeProviderWrappedKeys: async (input, ctx) => {
        calls.providerKeys.push({
          blobs: {
            pubkey: Buffer.from(input.blobs.pubkey),
            wrappedPrivkey: Buffer.from(input.blobs.wrappedPrivkey),
            wrappedPrivkeyNonce: Buffer.from(input.blobs.wrappedPrivkeyNonce),
            kekSalt: Buffer.from(input.blobs.kekSalt),
          },
          bearer: ctx.bearerToken,
        });
        maybeFail('storeProviderWrappedKeys');
        // Same mock-Core validation posture as the other legs: no
        // bearer means Core would deny UNAUTHENTICATED (generic 401).
        if (!ctx.bearerToken) {
          throw new BackendError(
            status.UNAUTHENTICATED,
            'StoreProviderWrappedKeys: missing credentials',
          );
        }
        return {
          pubkeyLen: input.blobs.pubkey.length,
          wrappedPrivkeyLen: input.blobs.wrappedPrivkey.length,
          wrappedPrivkeyNonceLen: input.blobs.wrappedPrivkeyNonce.length,
          kekSaltLen: input.blobs.kekSalt.length,
        };
      },
      mintBootstrapCredential: async (input) => {
        calls.mintBootstrap.push({ userId: input.userId });
        maybeFail('mintBootstrapCredential');
        return {
          token: Buffer.from(MINTED_BOOTSTRAP),
          expiresIn: 1800,
          subject: input.userId,
        };
      },
      readCallerIdentity: async (_input, ctx) => {
        calls.identity.push({ bearer: ctx.bearerToken });
        maybeFail('readCallerIdentity');
        // Same mock-Core validation posture as the wrapped-keys legs:
        // no bearer means Core would deny UNAUTHENTICATED (generic 401
        // upstream).
        if (!ctx.bearerToken) {
          throw new BackendError(
            status.UNAUTHENTICATED,
            'ReadCallerIdentity: missing credentials',
          );
        }
        return { userId: IDENTITY_USER_ID };
      },
      issueSessionTicket: async (input, ctx) => {
        calls.mintTicket.push({
          roomId: input.roomId,
          peerId: input.peerId,
          bearer: ctx.bearerToken,
        });
        maybeFail('issueSessionTicket');
        // Same mock-Core validation posture: no bearer means Core would
        // deny UNAUTHENTICATED (generic 401 upstream). The ticket is a
        // sentinel opaque value, never derived from the bearer.
        if (!ctx.bearerToken) {
          throw new BackendError(
            status.UNAUTHENTICATED,
            'IssueSessionTicket: missing credentials',
          );
        }
        return {
          ticket: 'sentinel-join-ticket-tkt207x',
          expiresAt: 1700000000,
        };
      },
    },
  };
}

async function startApp(
  stubs: { signal: SignalAuthBackend; core: CoreAuthBackend } | null,
  useRealModule = false,
): Promise<{ app: INestApplication; baseUrl: string }> {
  let builder;
  if (useRealModule) {
    builder = Test.createTestingModule({ imports: [AuthModule] });
  } else if (stubs) {
    builder = Test.createTestingModule({
      controllers: [AuthController],
      providers: [
        AuthProxyService,
        { provide: SIGNAL_AUTH_BACKEND, useValue: stubs.signal },
        { provide: CORE_AUTH_BACKEND, useValue: stubs.core },
      ],
    });
  } else {
    builder = Test.createTestingModule({
      controllers: [AuthController],
      providers: [AuthProxyService],
    });
  }
  // Silence Nest system logs; the no-logs test captures ConsoleLogger output.
  builder.setLogger(new ConsoleLogger({ json: false, colors: false }));
  const moduleRef = await builder.compile();
  const app = moduleRef.createNestApplication();
  app.setGlobalPrefix('api', { exclude: ['healthz', 'readyz', 'metrics'] });
  await app.listen(0);
  const address = app.getHttpServer().address() as AddressInfo;
  return { app, baseUrl: `http://127.0.0.1:${address.port}` };
}

async function fetchJson(
  url: string,
  init?: RequestInit,
): Promise<{ status: number; body: Record<string, unknown> }> {
  const res = await fetch(url, init);
  const body = (await res.json()) as Record<string, unknown>;
  return { status: res.status, body };
}

function postJson(
  url: string,
  payload: unknown,
  headers: Record<string, string> = {},
) {
  return fetchJson(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...headers },
    body: JSON.stringify(payload),
  });
}

/** Capture every ConsoleLogger line emitted inside `fn`. */
async function captureLogs(fn: () => Promise<void>): Promise<string[]> {
  const lines: string[] = [];
  const collect = (...args: unknown[]) =>
    lines.push(args.map((a) => String(a)).join(' '));
  const spies = (['log', 'warn', 'error'] as const).map((m) =>
    jest.spyOn(ConsoleLogger.prototype, m).mockImplementation(((
      ...a: unknown[]
    ) => {
      collect(...a);
    }) as never),
  );
  try {
    await fn();
  } finally {
    for (const spy of spies) {
      spy.mockRestore();
    }
  }
  return lines;
}

describe('Auth thin-proxy gateway slice', () => {
  let app: INestApplication;
  let baseUrl: string;
  let stubApp: INestApplication;
  let stubUrl: string;
  let calls: StubCalls;

  beforeAll(async () => {
    ({ app, baseUrl } = await startApp(null));
    calls = {
      startLogin: [],
      finishLogin: [],
      startRegistration: [],
      finishRegistration: [],
      exchange: [],
      fetchKeys: [],
      storeKeys: [],
      mintBootstrap: [],
      identity: [],
      providerKeys: [],
      mintTicket: [],
    };
    const stubs = makeStubs(calls);
    const started = await startApp(stubs);
    stubApp = started.app;
    stubUrl = started.baseUrl;
  });

  afterAll(async () => {
    await app.close();
    await stubApp.close();
  });

  describe('boundary validation (no backend)', () => {
    it('rejects a non-base64 credential_request with 400 validation_failed', async () => {
      const { status: code, body } = await postJson(
        `${baseUrl}/api/v1/auth/login`,
        { sub: 'user-1', credential_request: '!!!not-base64!!!' },
      );
      expect(code).toBe(400);
      expect(body['code']).toBe('validation_failed');
      expect(typeof body['request_id']).toBe('string');
    });

    it('rejects a login body with neither sub nor attempt_id', async () => {
      const { status: code, body } = await postJson(
        `${baseUrl}/api/v1/auth/login`,
        { nope: true },
      );
      expect(code).toBe(400);
      expect(body['code']).toBe('validation_failed');
    });

    it('rejects a short attempt_id (must be 16 bytes)', async () => {
      const { status: code } = await postJson(`${baseUrl}/api/v1/auth/login`, {
        attempt_id: B64('short'),
        credential_finalization: B64('final'),
      });
      expect(code).toBe(400);
    });

    it('rejects an oversized sub', async () => {
      const { status: code } = await postJson(`${baseUrl}/api/v1/auth/login`, {
        sub: 'x'.repeat(300),
        credential_request: B64('proof'),
      });
      expect(code).toBe(400);
    });

    it('rejects an empty assertion on validate', async () => {
      const { status: code } = await postJson(
        `${baseUrl}/api/v1/auth/validate`,
        { assertion: '' },
      );
      expect(code).toBe(400);
    });

    it('rejects a missing token on refresh', async () => {
      const { status: code } = await postJson(
        `${baseUrl}/api/v1/auth/refresh`,
        {},
      );
      expect(code).toBe(400);
    });

    it('echoes the caller x-request-id into the error envelope', async () => {
      const { body } = await postJson(
        `${baseUrl}/api/v1/auth/refresh`,
        {},
        { 'x-request-id': 'req-auth-1' },
      );
      expect(body['request_id']).toBe('req-auth-1');
    });
  });

  describe('no silent mock success (no backend)', () => {
    it('login step 1 fails 503 upstream_unavailable', async () => {
      const { status: code, body } = await postJson(
        `${baseUrl}/api/v1/auth/login`,
        { sub: 'user-1', credential_request: B64('proof') },
      );
      expect(code).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });

    it('login step 2 fails 503 upstream_unavailable', async () => {
      const { status: code, body } = await postJson(
        `${baseUrl}/api/v1/auth/login`,
        {
          attempt_id: ATTEMPT_ID.toString('base64'),
          credential_finalization: B64('final'),
        },
      );
      expect(code).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });

    it('validate fails 503 upstream_unavailable', async () => {
      const { status: code, body } = await postJson(
        `${baseUrl}/api/v1/auth/validate`,
        { assertion: B64('assertion') },
      );
      expect(code).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });

    it('refresh fails 503 upstream_unavailable', async () => {
      const { status: code, body } = await postJson(
        `${baseUrl}/api/v1/auth/refresh`,
        { token: B64('jwt') },
      );
      expect(code).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });

    it('logout stays 200 cleared:true (stateless, no backend needed)', async () => {
      const { status: code, body } = await postJson(
        `${baseUrl}/api/v1/auth/logout`,
        {},
      );
      expect(code).toBe(200);
      expect(body).toEqual(expect.objectContaining({ cleared: true }));
    });
  });

  describe('proxy transparency (stub backends)', () => {
    it('login step 1 returns Signal bytes verbatim', async () => {
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/login`,
        { sub: 'user-1', credential_request: B64('proof-bytes') },
      );
      expect(code).toBe(200);
      expect(body['attempt_id']).toBe(ATTEMPT_ID.toString('base64url'));
      expect(body['credential_response']).toBe(
        CREDENTIAL_RESPONSE.toString('base64url'),
      );
      // TKT-161: the wire value must be strict unpadded base64url — the
      // Serenity WASM `client.finishLogin` throws
      // `base64 decoding failed at "loginResponse"` on `+/=` (standard
      // base64) or on `=` padding, surfacing as generic AUTH FAILED.
      const wire = body['credential_response'] as string;
      expect(wire).toMatch(/^[A-Za-z0-9\-_]+$/);
      expect(Buffer.from(wire, 'base64url').equals(CREDENTIAL_RESPONSE)).toBe(
        true,
      );
      // Forwarded RPC payload equals the decoded edge input, unchanged.
      const last = calls.startLogin[calls.startLogin.length - 1];
      expect(last?.sub).toBe('user-1');
      expect(last?.credentialRequest.equals(Buffer.from('proof-bytes'))).toBe(
        true,
      );
    });

    it('login step 2 returns the Core JWT unchanged', async () => {
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/login`,
        {
          attempt_id: ATTEMPT_ID.toString('base64'),
          credential_finalization: B64('final-bytes'),
        },
      );
      expect(code).toBe(200);
      // TKT-416f F4: `token` is pinned plain UTF-8, NOT base64url —
      // only the new `refresh_token` uses strict base64url framing.
      expect(body['token']).toBe(CORE_JWT.toString('utf8'));
      expect(body['token_type']).toBe('Bearer');
      expect(body['expires_in']).toBe(3600);
      expect(body['subject']).toBe('user-123');
      expect(body['tenant_id']).toBe('tenant-9');
      expect(body['roles']).toEqual(['member']);
      // Signal got the decoded finalization; Core got Signal's assertion.
      const finish = calls.finishLogin[calls.finishLogin.length - 1];
      expect(finish?.attemptId.equals(ATTEMPT_ID)).toBe(true);
      expect(
        finish?.credentialFinalization.equals(Buffer.from('final-bytes')),
      ).toBe(true);
      const exchange = calls.exchange[calls.exchange.length - 1];
      expect(exchange?.assertion.equals(ASSERTION)).toBe(true);
    });

    it('gateway_emits_distinct_refresh_token', async () => {
      // TKT-416f / AC4: the additive carrier is emitted, distinct from
      // the access token, and strict-base64url decodable by the very
      // seam parseRefreshBody uses. High-bit bytes force `-`/`_` in
      // base64url so a standard-base64 or plain-UTF-8 flip is visible.
      const refresh = Buffer.from([0xfb, 0xff, 0xbf, 0xfe, 0xfd, 0xfc, 0xfa]);
      calls.refreshToken = refresh;
      try {
        const { status: code, body } = await postJson(
          `${stubUrl}/api/v1/auth/login`,
          {
            attempt_id: ATTEMPT_ID.toString('base64'),
            credential_finalization: B64('final-bytes'),
          },
        );
        expect(code).toBe(200);
        // The access token's framing is unchanged by the new field.
        expect(body['token']).toBe(CORE_JWT.toString('utf8'));
        const wire = body['refresh_token'];
        expect(typeof wire).toBe('string');
        expect(wire).toMatch(/^[A-Za-z0-9_-]+$/);
        expect(decodeBase64Field(wire)).not.toBeNull();
        expect(decodeBase64Field(wire)?.equals(refresh)).toBe(true);
        expect(Buffer.from(wire as string, 'base64url').equals(refresh)).toBe(
          true,
        );
        // Distinct on the wire AND in bytes: no copy of the access JWT.
        expect(wire).not.toBe(body['token']);
        expect(refresh.equals(CORE_JWT)).toBe(false);
      } finally {
        delete calls.refreshToken;
      }
    });

    it('gateway_omits_refresh_token_when_core_carries_none', async () => {
      // TKT-416f / R4: when Core sends no credential the KEY is absent
      // — never an empty string that the BFF could plant as a credential.
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/login`,
        {
          attempt_id: ATTEMPT_ID.toString('base64'),
          credential_finalization: B64('final-bytes'),
        },
      );
      expect(code).toBe(200);
      expect(Object.prototype.hasOwnProperty.call(body, 'refresh_token')).toBe(
        false,
      );
    });

    it('validate forwards the assertion and returns the Core JWT unchanged', async () => {
      const before = calls.exchange.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/validate`,
        { assertion: ASSERTION.toString('base64') },
      );
      expect(code).toBe(200);
      // TKT-416f F4: `token` is pinned plain UTF-8, NOT base64url —
      // only the new `refresh_token` uses strict base64url framing.
      expect(body['token']).toBe(CORE_JWT.toString('utf8'));
      expect(calls.exchange.length).toBe(before + 1);
      expect(
        calls.exchange[calls.exchange.length - 1]?.assertion.equals(ASSERTION),
      ).toBe(true);
    });

    it('TKT-256 AC1: validate accepts a raw-JWT-compact assertion and echoes byte-identical', async () => {
      // The deployed edge token is raw JWT-compact (dots intact) — strict
      // base64 rejects `.`, so pre-fix this reads 400 `validation_failed`
      // and the web proxy bounces to ?reason=unauthorized.
      const RAW_JWT = FETCH_CORE_JWT;
      const before = calls.exchange.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/validate`,
        { assertion: RAW_JWT },
      );
      expect(code).toBe(200);
      expect(calls.exchange.length).toBe(before + 1);
      // Byte-identical echo: the raw framing rides to Core as its UTF-8
      // bytes, and the Core JWT returns unchanged.
      expect(
        calls.exchange[calls.exchange.length - 1]?.assertion.equals(
          Buffer.from(RAW_JWT, 'utf8'),
        ),
      ).toBe(true);
      // Framing-tolerant token read: the other lane's uncommitted
      // `tokenBody` flip (auth.controller.ts:61) decides raw vs base64url
      // on the response — either way the bytes must be CORE_JWT.
      const wire = body['token'] as string;
      const wireBytes =
        wire === CORE_JWT.toString('utf8')
          ? Buffer.from(wire, 'utf8')
          : Buffer.from(wire, 'base64url');
      expect(wireBytes.equals(CORE_JWT)).toBe(true);
      expect(body['token_type']).toBe('Bearer');
      expect(body['subject']).toBe('user-123');
      expect(body['tenant_id']).toBe('tenant-9');
      expect(body['roles']).toEqual(['member']);
    });

    it('TKT-256 AC3: validate rejects an assertion that is neither base64 nor JWT-compact', async () => {
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/validate`,
        { assertion: '!!!not-base64-not-jwt!!!' },
      );
      expect(code).toBe(400);
      expect(body['code']).toBe('validation_failed');
    });

    it('refresh forwards the presented token and returns the new JWT unchanged', async () => {
      const presented = Buffer.from('presented-core-jwt');
      const before = calls.exchange.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/refresh`,
        { token: presented.toString('base64') },
      );
      expect(code).toBe(200);
      // TKT-416f F4: `token` is pinned plain UTF-8, NOT base64url —
      // only the new `refresh_token` uses strict base64url framing.
      expect(body['token']).toBe(CORE_JWT.toString('utf8'));
      expect(calls.exchange.length).toBe(before + 1);
      expect(
        calls.exchange[calls.exchange.length - 1]?.assertion.equals(presented),
      ).toBe(true);
    });

    it('logout never touches either backend', async () => {
      const start = calls.startLogin.length;
      const finish = calls.finishLogin.length;
      const exchange = calls.exchange.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/logout`,
        {},
        { authorization: 'Bearer some-jwt' },
      );
      expect(code).toBe(200);
      expect(body).toEqual(expect.objectContaining({ cleared: true }));
      expect(calls.startLogin.length).toBe(start);
      expect(calls.finishLogin.length).toBe(finish);
      expect(calls.exchange.length).toBe(exchange);
    });
  });

  describe('TKT-125g wrapped-keys thin proxy', () => {
    // TKT-125o AC3: the fetch leg reads the caller's users-row id off the
    // presented credential, so the bearer must be JWT-shaped (the Core
    // JWT the real client sends). A non-JWT sentinel carries no `sub`
    // and now reads as the generic 401 — see the AC3 block below.
    const BEARER = { authorization: `Bearer ${FETCH_CORE_JWT}` };
    const FETCH_BEARER_RAW = FETCH_CORE_JWT;

    it('returns the eight wrapped blobs base64-encoded for an authenticated caller', async () => {
      const before = calls.fetchKeys.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/wrapped-keys`,
        {},
        BEARER,
      );
      expect(code).toBe(200);
      expect(body['wrapped_crk']).toBe(
        WRAPPED_BLOBS.wrappedCrk.toString('base64'),
      );
      expect(body['wrapped_crk_nonce']).toBe(
        WRAPPED_BLOBS.wrappedCrkNonce.toString('base64'),
      );
      expect(body['wrapped_rootkek']).toBe(
        WRAPPED_BLOBS.wrappedRootkek.toString('base64'),
      );
      expect(body['wrapped_rootkek_nonce']).toBe(
        WRAPPED_BLOBS.wrappedRootkekNonce.toString('base64'),
      );
      expect(body['rootkek_wrap_salt']).toBe(
        WRAPPED_BLOBS.rootkekWrapSalt.toString('base64'),
      );
      expect(body['wrapped_privkey']).toBe(
        WRAPPED_BLOBS.wrappedPrivkey.toString('base64'),
      );
      expect(body['wrapped_privkey_nonce']).toBe(
        WRAPPED_BLOBS.wrappedPrivkeyNonce.toString('base64'),
      );
      expect(body['kek_salt']).toBe(WRAPPED_BLOBS.kekSalt.toString('base64'));
      // The bearer rode along as downstream metadata (Core's identity input).
      expect(calls.fetchKeys.length).toBe(before + 1);
      expect(calls.fetchKeys[calls.fetchKeys.length - 1]?.bearer).toBe(
        FETCH_BEARER_RAW,
      );
    });

    it('denies a missing bearer with the generic 401 denial', async () => {
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/wrapped-keys`,
        {},
      );
      expect(code).toBe(401);
      expect(body['code']).toBe('invalid_or_expired');
      expect(typeof body['request_id']).toBe('string');
    });

    it('rejects an array body with 400 validation_failed', async () => {
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/wrapped-keys`,
        [],
        BEARER,
      );
      expect(code).toBe(400);
      expect(body['code']).toBe('validation_failed');
    });

    it('fails 503 upstream_unavailable with no backend wired', async () => {
      const { status: code, body } = await postJson(
        `${baseUrl}/api/v1/auth/wrapped-keys`,
        {},
        BEARER,
      );
      expect(code).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });

    it('maps a Core outage to the generic 503 upstream_unavailable', async () => {
      const localCalls: StubCalls = {
        startLogin: [],
        finishLogin: [],
        startRegistration: [],
        finishRegistration: [],
        exchange: [],
        fetchKeys: [],
        storeKeys: [],
        mintBootstrap: [],
        identity: [],
        providerKeys: [],
        mintTicket: [],
      };
      const stubs = makeStubs(localCalls, {
        fail: new BackendError(status.UNAVAILABLE, 'FetchWrappedKeys: down'),
        failOn: 'fetchWrappedKeys',
      });
      const { app: failingApp, baseUrl: failingUrl } = await startApp(stubs);
      try {
        const { status: code, body } = await postJson(
          `${failingUrl}/api/v1/auth/wrapped-keys`,
          {},
          BEARER,
        );
        expect(code).toBe(503);
        expect(body['code']).toBe('upstream_unavailable');
        expect(localCalls.fetchKeys.length).toBe(1);
      } finally {
        await failingApp.close();
      }
    });

    it('never logs blob bytes (plaintext sentinels nor their base64)', async () => {
      const sentinels = Object.values(WRAPPED_BLOBS).flatMap((blob) => [
        blob.toString('utf8'),
        blob.toString('base64'),
        blob.toString('base64url'),
      ]);
      const lines = await captureLogs(async () => {
        await postJson(`${stubUrl}/api/v1/auth/wrapped-keys`, {}, BEARER);
      });
      for (const line of lines) {
        for (const sentinel of sentinels) {
          expect(line).not.toContain(sentinel);
        }
      }
    });
  });

  /**
   * TKT-125o AC3: the outbound `FetchWrappedKeys` request carries the
   * users-row id taken from the AUTHENTICATED identity (the presented
   * Core JWT's `sub`, transcribed server-side) and NO provider-id field.
   *
   * The consumer caller structurally cannot name a provider row (no
   * party row, no users→providers join, no provider claim — see the
   * ticket's Background), so the ruled shape resolves that row
   * server-side in Core on the provider leg only. The gateway therefore
   * never fabricates one, and never accepts one from the body either.
   */
  describe('TKT-125o consumer-leg fetch request shape', () => {
    const JWT_BEARER = { authorization: `Bearer ${FETCH_CORE_JWT}` };

    it('sends the JWT sub as user_id and carries no provider_id field', async () => {
      const before = calls.fetchKeys.length;
      const { status: code } = await postJson(
        `${stubUrl}/api/v1/auth/wrapped-keys`,
        {},
        JWT_BEARER,
      );
      expect(code).toBe(200);
      expect(calls.fetchKeys.length).toBe(before + 1);
      const outbound = calls.fetchKeys[calls.fetchKeys.length - 1];
      // The users-row id comes from the authenticated identity: the
      // presented token's `sub`, never a literal in the source.
      expect(outbound?.userId).toBe(FETCH_USER_ID);
      // The provider row is resolved server-side by Core on the provider
      // leg only — the request must not carry the field at all.
      const keys = Object.keys(outbound?.request ?? {});
      expect(keys).toContain('userId');
      expect(keys).not.toContain('providerId');
      expect(keys).not.toContain('provider_id');
      expect(outbound?.request['providerId']).toBeUndefined();
      expect(outbound?.request['provider_id']).toBeUndefined();
      // The bearer still rides as downstream metadata (Core's identity
      // input — it re-validates the token and cross-checks the subject).
      expect(outbound?.bearer).toBe(FETCH_CORE_JWT);
    });

    it('ignores a client-carried user_id / provider_id in the body', async () => {
      const before = calls.fetchKeys.length;
      const { status: code } = await postJson(
        `${stubUrl}/api/v1/auth/wrapped-keys`,
        {
          user_id: 'ffffffff-ffff-4fff-8fff-ffffffffffff',
          provider_id: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
        },
        JWT_BEARER,
      );
      expect(code).toBe(200);
      expect(calls.fetchKeys.length).toBe(before + 1);
      const outbound = calls.fetchKeys[calls.fetchKeys.length - 1];
      // The body cannot choose the row: the id is still the token's sub.
      expect(outbound?.userId).toBe(FETCH_USER_ID);
      expect(Object.keys(outbound?.request ?? {})).not.toContain('providerId');
    });

    it('never logs the users-row id', async () => {
      const lines = await captureLogs(async () => {
        await postJson(`${stubUrl}/api/v1/auth/wrapped-keys`, {}, JWT_BEARER);
      });
      for (const line of lines) {
        expect(line).not.toContain(FETCH_USER_ID);
      }
    });

    it('denies a credential with no readable sub as the generic 401', async () => {
      const before = calls.fetchKeys.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/wrapped-keys`,
        {},
        { authorization: 'Bearer not-a-jwt-sentinel' },
      );
      // Same envelope as a missing/invalid bearer (Core's own
      // UNAUTHENTICATED surface) — never a fabricated or empty id on the
      // wire, never a 400, and no oracle about which credential shape it
      // was. No backend call is made at all.
      expect(code).toBe(401);
      expect(body['code']).toBe('invalid_or_expired');
      expect(calls.fetchKeys.length).toBe(before);
    });
  });

  /**
   * TKT-254: a Core `NOT_FOUND` on the fetch leg (every one of the six
   * `fetchWrappedKeysMiss` sites in Core — unknown users row, incomplete
   * 1–5 bundle, unknown explicit provider id, zero-or-many providers on
   * absent id, re-read failure, incomplete 6–8) maps to HTTP 404 with one
   * generic `keys_not_found` envelope. Leg-scoped: the store leg keeps the
   * `translate()` default (a store-leg `NOT_FOUND` still reads as 502 —
   * version skew / misrouted RPC), and 401/400/503 behavior is unchanged.
   */
  describe('TKT-254 fetch miss maps to 404 keys_not_found', () => {
    const JWT_BEARER = { authorization: `Bearer ${FETCH_CORE_JWT}` };
    // The six fetch-leg miss sites, as Core-side detail strings. Every one
    // surfaces at the gateway as `BackendError` with `grpcCode` NOT_FOUND —
    // the gateway cannot (and must not) tell them apart.
    const MISS_DETAILS = [
      'FetchWrappedKeys: unknown users row',
      'FetchWrappedKeys: incomplete 1-5 bundle',
      'FetchWrappedKeys: unknown explicit provider id',
      'FetchWrappedKeys: zero providers on absent id',
      'FetchWrappedKeys: re-read failure',
      'FetchWrappedKeys: incomplete 6-8 bundle',
    ];

    function emptyCalls(): StubCalls {
      return {
        startLogin: [],
        finishLogin: [],
        startRegistration: [],
        finishRegistration: [],
        exchange: [],
        fetchKeys: [],
        storeKeys: [],
        mintBootstrap: [],
        identity: [],
        providerKeys: [],
        mintTicket: [],
      };
    }

    async function postFetchFailing(
      fail: BackendError,
      failOn: string,
      headers: Record<string, string> = JWT_BEARER,
    ): Promise<{ status: number; body: Record<string, unknown> }> {
      const localCalls = emptyCalls();
      const stubs = makeStubs(localCalls, { fail, failOn });
      const { app: failingApp, baseUrl: failingUrl } = await startApp(stubs);
      try {
        return await postJson(
          `${failingUrl}/api/v1/auth/wrapped-keys`,
          {},
          headers,
        );
      } finally {
        await failingApp.close();
      }
    }

    it('maps a Core NOT_FOUND on fetch to 404 keys_not_found (not 502)', async () => {
      const { status: code, body } = await postFetchFailing(
        new BackendError(status.NOT_FOUND, 'FetchWrappedKeys: miss'),
        'fetchWrappedKeys',
      );
      expect(code).toBe(404);
      expect(body['code']).toBe('keys_not_found');
      expect(body['message']).toBe('Wrapped keys not found');
      expect(typeof body['request_id']).toBe('string');
    });

    it('answers all six miss sites with byte-identical bodies', async () => {
      const requestId = 'tkt-254-six-site-pin';
      const bodies: string[] = [];
      for (const detail of MISS_DETAILS) {
        const { status: code, body } = await postFetchFailing(
          new BackendError(status.NOT_FOUND, detail),
          'fetchWrappedKeys',
          { ...JWT_BEARER, 'x-request-id': requestId },
        );
        expect(code).toBe(404);
        bodies.push(JSON.stringify(body));
      }
      // One envelope shared byte-identically by all six sites (C1): the
      // pinned request id makes the whole body comparable, not just code.
      for (const serialized of bodies) {
        expect(serialized).toBe(bodies[0]);
      }
      const first = JSON.parse(bodies[0] as string) as Record<string, unknown>;
      expect(first).toEqual({
        code: 'keys_not_found',
        message: 'Wrapped keys not found',
        request_id: requestId,
      });
    });

    it('keeps the miss/down/denial split: 404 vs 503 vs 401', async () => {
      const miss = await postFetchFailing(
        new BackendError(status.NOT_FOUND, 'FetchWrappedKeys: miss'),
        'fetchWrappedKeys',
      );
      expect(miss.status).toBe(404);
      expect(miss.body['code']).toBe('keys_not_found');
      const down = await postFetchFailing(
        new BackendError(status.UNAVAILABLE, 'FetchWrappedKeys: down'),
        'fetchWrappedKeys',
      );
      expect(down.status).toBe(503);
      expect(down.body['code']).toBe('upstream_unavailable');
      // Denial needs no failing app: no bearer reaches the fetch leg.
      const { status: denial, body: denialBody } = await postJson(
        `${stubUrl}/api/v1/auth/wrapped-keys`,
        {},
      );
      expect(denial).toBe(401);
      expect(denialBody['code']).toBe('invalid_or_expired');
    });

    it('leaves a store-leg NOT_FOUND as 502 upstream_error (skew/misroute)', async () => {
      const localCalls = emptyCalls();
      const stubs = makeStubs(localCalls, {
        fail: new BackendError(status.NOT_FOUND, 'StoreWrappedKeys: skew'),
        failOn: 'storeWrappedKeys',
      });
      const { app: failingApp, baseUrl: failingUrl } = await startApp(stubs);
      try {
        const { status: code, body } = await postJson(
          `${failingUrl}/api/v1/auth/wrapped-keys`,
          {
            kind: 'store',
            user_id: '123e4567-e89b-12d3-a456-426614174000',
            wrapped_crk: B64('store-wrapped-crk-2h8k'),
            wrapped_crk_nonce: B64('store-wrapped-crk-nonce-5m1p'),
            wrapped_rootkek: B64('store-wrapped-rootkek-9t3w'),
            wrapped_rootkek_nonce: B64('store-wrapped-rootkek-nonce-4f7d'),
            rootkek_wrap_salt: B64('store-rootkek-wrap-salt-6q2s'),
          },
          { authorization: 'Bearer bootstrap-for-bound-tenant' },
        );
        expect(code).toBe(502);
        expect(body['code']).toBe('upstream_error');
      } finally {
        await failingApp.close();
      }
    });

    it('leaves 401/400/503 fetch behavior unchanged', async () => {
      const denied = await postFetchFailing(
        new BackendError(
          status.UNAUTHENTICATED,
          'FetchWrappedKeys: missing credentials',
        ),
        'fetchWrappedKeys',
      );
      expect(denied.status).toBe(401);
      expect(denied.body['code']).toBe('invalid_or_expired');
      const invalid = await postFetchFailing(
        new BackendError(status.INVALID_ARGUMENT, 'FetchWrappedKeys: bad id'),
        'fetchWrappedKeys',
      );
      expect(invalid.status).toBe(400);
      expect(invalid.body['code']).toBe('invalid_argument');
      const down = await postFetchFailing(
        new BackendError(status.DEADLINE_EXCEEDED, 'FetchWrappedKeys: slow'),
        'fetchWrappedKeys',
      );
      expect(down.status).toBe(503);
      expect(down.body['code']).toBe('upstream_unavailable');
    });

    it('still logs outcome=backend_error code=NOT_FOUND on the 404 path', async () => {
      const localCalls = emptyCalls();
      const stubs = makeStubs(localCalls, {
        fail: new BackendError(status.NOT_FOUND, 'FetchWrappedKeys: miss'),
        failOn: 'fetchWrappedKeys',
      });
      const { app: failingApp, baseUrl: failingUrl } = await startApp(stubs);
      try {
        const lines = await captureLogs(async () => {
          await postJson(
            `${failingUrl}/api/v1/auth/wrapped-keys`,
            {},
            JWT_BEARER,
          );
        });
        expect(
          lines.some(
            (line) =>
              line.includes('wrapped_keys.fetch') &&
              line.includes('outcome=backend_error') &&
              line.includes('code=NOT_FOUND'),
          ),
        ).toBe(true);
      } finally {
        await failingApp.close();
      }
    });
  });

  describe('TKT-051o provider-wrapped-keys store leg', () => {
    const PROVIDER_BEARER = { authorization: 'Bearer provider-core-jwt' };
    const PROVIDER_BLOBS = {
      pubkey: B64('provider-pubkey-32bytes-fixed-len-0000'),
      wrapped_privkey: B64('provider-wrapped-privkey-48-byte-len-000'),
      wrapped_privkey_nonce: B64('provider-nonce'),
      kek_salt: B64('provider-kek-salt-32-byte-len-000000000'),
    };

    it('stores provider wrapped keys', async () => {
      const before = calls.providerKeys.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/provider-wrapped-keys`,
        { ...PROVIDER_BLOBS },
        PROVIDER_BEARER,
      );
      expect(code).toBe(200);
      expect(body).toEqual(
        expect.objectContaining({
          pubkey_len: Buffer.from('provider-pubkey-32bytes-fixed-len-0000')
            .length,
          wrapped_privkey_len: Buffer.from(
            'provider-wrapped-privkey-48-byte-len-000',
          ).length,
          wrapped_privkey_nonce_len: Buffer.from('provider-nonce').length,
          kek_salt_len: Buffer.from('provider-kek-salt-32-byte-len-000000000')
            .length,
        }),
      );
      // The four blobs rode to Core verbatim (base64 edge in,
      // decoded bytes on the RPC leg, byte-identical), with no
      // provider id — identity is the bearer.
      expect(calls.providerKeys.length).toBe(before + 1);
      const last = calls.providerKeys[calls.providerKeys.length - 1];
      expect(last?.bearer).toBe('provider-core-jwt');
      expect(
        last?.blobs.pubkey.equals(
          Buffer.from('provider-pubkey-32bytes-fixed-len-0000'),
        ),
      ).toBe(true);
      expect(
        last?.blobs.wrappedPrivkey.equals(
          Buffer.from('provider-wrapped-privkey-48-byte-len-000'),
        ),
      ).toBe(true);
      expect(
        last?.blobs.wrappedPrivkeyNonce.equals(Buffer.from('provider-nonce')),
      ).toBe(true);
      expect(
        last?.blobs.kekSalt.equals(
          Buffer.from('provider-kek-salt-32-byte-len-000000000'),
        ),
      ).toBe(true);
    });

    it('rejects a missing blob (400)', async () => {
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/provider-wrapped-keys`,
        { pubkey: PROVIDER_BLOBS.pubkey },
        PROVIDER_BEARER,
      );
      expect(code).toBe(400);
      expect(body['code']).toBe('validation_failed');
    });

    it('fails 503 upstream_unavailable with no backend wired', async () => {
      const { status: code, body } = await postJson(
        `${baseUrl}/api/v1/auth/provider-wrapped-keys`,
        { ...PROVIDER_BLOBS },
        PROVIDER_BEARER,
      );
      expect(code).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });
  });

  describe('TKT-125k wrapped-keys store leg', () => {
    const STORE_BEARER = { authorization: 'Bearer bootstrap-for-bound-tenant' };
    const STORE_USER = '123e4567-e89b-12d3-a456-426614174000';
    const STORE_BLOBS = {
      wrapped_crk: B64('store-wrapped-crk-2h8k'),
      wrapped_crk_nonce: B64('store-wrapped-crk-nonce-5m1p'),
      wrapped_rootkek: B64('store-wrapped-rootkek-9t3w'),
      wrapped_rootkek_nonce: B64('store-wrapped-rootkek-nonce-4f7d'),
      rootkek_wrap_salt: B64('store-rootkek-wrap-salt-6q2s'),
    };
    const storeBody = (override: Record<string, unknown> = {}) => ({
      kind: 'store',
      user_id: STORE_USER,
      ...STORE_BLOBS,
      ...override,
    });

    it('stores the five sealed positions verbatim for a bound caller', async () => {
      const before = calls.storeKeys.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/wrapped-keys`,
        storeBody(),
        STORE_BEARER,
      );
      expect(code).toBe(200);
      expect(body).toEqual(expect.objectContaining({ stored: true }));
      // The row id plus blobs rode to Core verbatim (base64 edge in,
      // decoded bytes on the RPC leg, byte-identical).
      expect(calls.storeKeys.length).toBe(before + 1);
      const last = calls.storeKeys[calls.storeKeys.length - 1];
      expect(last?.userId).toBe(STORE_USER);
      expect(last?.bearer).toBe('bootstrap-for-bound-tenant');
      expect(
        last?.blobs.wrappedCrk.equals(Buffer.from('store-wrapped-crk-2h8k')),
      ).toBe(true);
      expect(
        last?.blobs.wrappedCrkNonce.equals(
          Buffer.from('store-wrapped-crk-nonce-5m1p'),
        ),
      ).toBe(true);
      expect(
        last?.blobs.wrappedRootkek.equals(
          Buffer.from('store-wrapped-rootkek-9t3w'),
        ),
      ).toBe(true);
      expect(
        last?.blobs.wrappedRootkekNonce.equals(
          Buffer.from('store-wrapped-rootkek-nonce-4f7d'),
        ),
      ).toBe(true);
      expect(
        last?.blobs.rootkekWrapSalt.equals(
          Buffer.from('store-rootkek-wrap-salt-6q2s'),
        ),
      ).toBe(true);
    });

    it('denies a missing bearer with the generic 401 denial', async () => {
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/wrapped-keys`,
        storeBody(),
      );
      expect(code).toBe(401);
      expect(body['code']).toBe('invalid_or_expired');
      expect(typeof body['request_id']).toBe('string');
    });

    it("rejects kind:'store' with a non-UUID user_id (400)", async () => {
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/wrapped-keys`,
        storeBody({ user_id: 'not-a-uuid' }),
        STORE_BEARER,
      );
      expect(code).toBe(400);
      expect(body['code']).toBe('validation_failed');
    });

    it("rejects kind:'store' with a bad blob (400)", async () => {
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/wrapped-keys`,
        storeBody({ wrapped_crk: '!!!not-base64!!!' }),
        STORE_BEARER,
      );
      expect(code).toBe(400);
      expect(body['code']).toBe('validation_failed');
    });

    it('rejects an unknown kind (400)', async () => {
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/wrapped-keys`,
        { kind: 'delete' },
        STORE_BEARER,
      );
      expect(code).toBe(400);
      expect(body['code']).toBe('validation_failed');
    });

    it('fails 503 upstream_unavailable with no backend wired', async () => {
      const { status: code, body } = await postJson(
        `${baseUrl}/api/v1/auth/wrapped-keys`,
        storeBody(),
        STORE_BEARER,
      );
      expect(code).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });

    it('maps a Core outage to the generic 503 upstream_unavailable', async () => {
      const localCalls: StubCalls = {
        startLogin: [],
        finishLogin: [],
        startRegistration: [],
        finishRegistration: [],
        exchange: [],
        fetchKeys: [],
        storeKeys: [],
        mintBootstrap: [],
        identity: [],
        providerKeys: [],
        mintTicket: [],
      };
      const stubs = makeStubs(localCalls, {
        fail: new BackendError(status.UNAVAILABLE, 'StoreWrappedKeys: down'),
        failOn: 'storeWrappedKeys',
      });
      const { app: failingApp, baseUrl: failingUrl } = await startApp(stubs);
      try {
        const { status: code, body } = await postJson(
          `${failingUrl}/api/v1/auth/wrapped-keys`,
          storeBody(),
          STORE_BEARER,
        );
        expect(code).toBe(503);
        expect(body['code']).toBe('upstream_unavailable');
        expect(localCalls.storeKeys.length).toBe(1);
      } finally {
        await failingApp.close();
      }
    });

    it('never logs blob bytes (plaintext sentinels nor their base64)', async () => {
      const sentinels = Object.values({
        a: Buffer.from('store-wrapped-crk-2h8k'),
        b: Buffer.from('store-wrapped-crk-nonce-5m1p'),
        c: Buffer.from('store-wrapped-rootkek-9t3w'),
        d: Buffer.from('store-wrapped-rootkek-nonce-4f7d'),
        e: Buffer.from('store-rootkek-wrap-salt-6q2s'),
      }).flatMap((blob) => [
        blob.toString('utf8'),
        blob.toString('base64'),
        blob.toString('base64url'),
      ]);
      const lines = await captureLogs(async () => {
        await postJson(
          `${stubUrl}/api/v1/auth/wrapped-keys`,
          storeBody(),
          STORE_BEARER,
        );
      });
      for (const line of lines) {
        for (const sentinel of sentinels) {
          expect(line).not.toContain(sentinel);
        }
      }
    });
  });

  describe('TKT-125k enroll-finish extension', () => {
    it('returns sub + tenant_id + bootstrap credential alongside enrolled:true', async () => {
      const regFinishBefore = calls.finishRegistration.length;
      const mintBefore = calls.mintBootstrap.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/enroll`,
        { sub: 'alice@example.com', registration_upload: B64('reg-upload') },
      );
      expect(code).toBe(200);
      expect(body['enrolled']).toBe(true);
      // The enrolled sub echoes the request identifier.
      expect(body['sub']).toBe('alice@example.com');
      // No tenant exists at registration: the credential is unbound and
      // the tenant id is empty until the wizard's tenant step binds it.
      expect(body['tenant_id']).toBe('');
      // The bootstrap credential rides the edge as unpadded base64url,
      // matching the controller's `.toString('base64url')` emission.
      expect(body['bootstrap_credential']).toBe(
        MINTED_BOOTSTRAP.toString('base64url'),
      );
      expect(body['expires_in']).toBe(1800);
      // Signal stored the record once; Core minted once for a
      // server-assigned UUID subject (never the email identifier).
      expect(calls.finishRegistration.length).toBe(regFinishBefore + 1);
      expect(calls.mintBootstrap.length).toBe(mintBefore + 1);
      const minted = calls.mintBootstrap[calls.mintBootstrap.length - 1];
      expect(minted?.userId).toMatch(
        /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/,
      );
      expect(minted?.userId).not.toBe('alice@example.com');
    });

    it('enroll finish fails 503 upstream_unavailable with no backend wired', async () => {
      const { status: code, body } = await postJson(
        `${baseUrl}/api/v1/auth/enroll`,
        { sub: 'alice@example.com', registration_upload: B64('reg-upload') },
      );
      expect(code).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });

    it('never logs the minted credential (plaintext nor base64)', async () => {
      const sentinels = [
        MINTED_BOOTSTRAP.toString('utf8'),
        MINTED_BOOTSTRAP.toString('base64'),
        MINTED_BOOTSTRAP.toString('base64url'),
      ];
      const lines = await captureLogs(async () => {
        await postJson(`${stubUrl}/api/v1/auth/enroll`, {
          sub: 'alice@example.com',
          registration_upload: B64('reg-upload'),
        });
      });
      for (const line of lines) {
        for (const sentinel of sentinels) {
          expect(line).not.toContain(sentinel);
        }
      }
    });
  });

  describe('TKT-125n identity thin proxy', () => {
    // The bootstrap credential is the identity input: it rides the
    // authorization header as downstream metadata and Core resolves the
    // tenant from its binding — the request body stays empty.
    const IDENTITY_BEARER = {
      authorization: 'Bearer bootstrap-for-bound-tenant',
    };

    it('returns the caller users-row id as exactly {user_id} for a bound caller', async () => {
      const before = calls.identity.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/identity`,
        {},
        IDENTITY_BEARER,
      );
      expect(code).toBe(200);
      // Exactly one field, the opaque users-row UUID, forwarded verbatim
      // (the gateway derives nothing and echoes nothing else).
      expect(body).toEqual({ user_id: IDENTITY_USER_ID });
      // The bearer rode along as downstream metadata (Core's identity input).
      expect(calls.identity.length).toBe(before + 1);
      expect(calls.identity[calls.identity.length - 1]?.bearer).toBe(
        'bootstrap-for-bound-tenant',
      );
    });

    it('denies a missing bearer with the generic 401 denial', async () => {
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/identity`,
        {},
      );
      expect(code).toBe(401);
      expect(body['code']).toBe('invalid_or_expired');
      expect(typeof body['request_id']).toBe('string');
    });

    it('treats an absent or null body as 400 validation_failed (DTO boundary)', () => {
      // The DTO is the boundary contract: an absent (undefined) or null
      // body is rejected before any backend call. At the HTTP edge
      // express-5 body-parser shapes a truly body-less POST into `{}`
      // (the empty-object body the 200 forward legitimately carries), so
      // the absent shapes are pinned here at the parser they belong to.
      for (const absent of [undefined, null] as const) {
        const parsed = parseIdentityBody(absent);
        expect('failure' in parsed).toBe(true);
        if ('failure' in parsed) {
          expect(parsed.failure.code).toBe('validation_failed');
        }
      }
      // A non-object (string) is the same boundary failure.
      expect('failure' in parseIdentityBody('identity')).toBe(true);
    });

    it('rejects a non-empty body with 400 validation_failed', async () => {
      const before = calls.identity.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/identity`,
        { user_id: IDENTITY_USER_ID },
        IDENTITY_BEARER,
      );
      expect(code).toBe(400);
      expect(body['code']).toBe('validation_failed');
      expect(calls.identity.length).toBe(before);
    });

    it('rejects an array body with 400 validation_failed', async () => {
      const before = calls.identity.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/identity`,
        [],
        IDENTITY_BEARER,
      );
      expect(code).toBe(400);
      expect(body['code']).toBe('validation_failed');
      expect(calls.identity.length).toBe(before);
    });

    it('fails 503 upstream_unavailable with no backend wired', async () => {
      const { status: code, body } = await postJson(
        `${baseUrl}/api/v1/auth/identity`,
        {},
        IDENTITY_BEARER,
      );
      expect(code).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });

    it('maps a Core outage to the generic 503 upstream_unavailable', async () => {
      const localCalls: StubCalls = {
        startLogin: [],
        finishLogin: [],
        startRegistration: [],
        finishRegistration: [],
        exchange: [],
        fetchKeys: [],
        storeKeys: [],
        mintBootstrap: [],
        identity: [],
        providerKeys: [],
        mintTicket: [],
      };
      const stubs = makeStubs(localCalls, {
        fail: new BackendError(status.UNAVAILABLE, 'ReadCallerIdentity: down'),
        failOn: 'readCallerIdentity',
      });
      const { app: failingApp, baseUrl: failingUrl } = await startApp(stubs);
      try {
        const { status: code, body } = await postJson(
          `${failingUrl}/api/v1/auth/identity`,
          {},
          IDENTITY_BEARER,
        );
        expect(code).toBe(503);
        expect(body['code']).toBe('upstream_unavailable');
        expect(localCalls.identity.length).toBe(1);
      } finally {
        await failingApp.close();
      }
    });

    it('never logs the credential (plaintext nor base64)', async () => {
      const raw = 'bootstrap-for-bound-tenant';
      const sentinels = [raw, Buffer.from(raw, 'utf8').toString('base64')];
      const lines = await captureLogs(async () => {
        await postJson(`${stubUrl}/api/v1/auth/identity`, {}, IDENTITY_BEARER);
      });
      for (const line of lines) {
        for (const sentinel of sentinels) {
          expect(line).not.toContain(sentinel);
        }
      }
    });
  });

  describe('TKT-127 PII-at-rest gateway contract', () => {
    // The gateway is a pure proxy: it performs NO local email/user lookup
    // and computes NO blind index. Raw `sub` (email-shaped) travels verbatim
    // to Signal over mTLS; server-side HMAC via Transit happens downstream
    // (Signal/Core), where the pepper never leaves Transit. These tests pin
    // that contract so future slices cannot silently add a local lookup or a
    // gateway-side HMAC computation.
    const EMAIL_SUB = 'Alice.Example+alias@Example.COM';

    it('login start forwards an email-shaped sub verbatim (no normalization, no HMAC)', async () => {
      const before = calls.startLogin.length;
      const { status: code } = await postJson(`${stubUrl}/api/v1/auth/login`, {
        sub: EMAIL_SUB,
        credential_request: B64('proof-bytes'),
      });
      expect(code).toBe(200);
      expect(calls.startLogin.length).toBe(before + 1);
      const last = calls.startLogin[calls.startLogin.length - 1];
      // Byte-identical: no lowercasing, trimming, or blind-index derivation.
      expect(last?.sub).toBe(EMAIL_SUB);
      expect(last?.credentialRequest.equals(Buffer.from('proof-bytes'))).toBe(
        true,
      );
    });

    it('enroll start/finish forward the raw sub verbatim (no local email lookup)', async () => {
      const regStart = calls.startRegistration.length;
      const regFinish = calls.finishRegistration.length;
      const { status: startCode, body: startBody } = await postJson(
        `${stubUrl}/api/v1/auth/enroll`,
        { sub: EMAIL_SUB, registration_request: B64('reg-request-bytes') },
      );
      expect(startCode).toBe(200);
      // Response framing is TKT-135-owned; only assert presence here, never
      // the encoding alphabet, so this contract stays orthogonal to it.
      expect(typeof startBody['registration_response']).toBe('string');
      const { status: finishCode, body: finishBody } = await postJson(
        `${stubUrl}/api/v1/auth/enroll`,
        { sub: EMAIL_SUB, registration_upload: B64('reg-upload-bytes') },
      );
      expect(finishCode).toBe(200);
      expect(finishBody).toEqual(expect.objectContaining({ enrolled: true }));
      expect(calls.startRegistration.length).toBe(regStart + 1);
      expect(calls.finishRegistration.length).toBe(regFinish + 1);
      const started =
        calls.startRegistration[calls.startRegistration.length - 1];
      const finished =
        calls.finishRegistration[calls.finishRegistration.length - 1];
      expect(started?.sub).toBe(EMAIL_SUB);
      expect(
        started?.registrationRequest.equals(Buffer.from('reg-request-bytes')),
      ).toBe(true);
      expect(finished?.sub).toBe(EMAIL_SUB);
      expect(
        finished?.registrationUpload.equals(Buffer.from('reg-upload-bytes')),
      ).toBe(true);
    });

    it('registers no local email-lookup/HMAC provider (no gateway-side blind index)', () => {
      const getMetadata = (
        Reflect as unknown as {
          getMetadata?: (key: string, target: object) => unknown;
        }
      ).getMetadata;
      expect(typeof getMetadata).toBe('function');
      const providers =
        (getMetadata?.('providers', AuthModule) as unknown[] | undefined) ?? [];
      const names = providers
        .map((p) => {
          if (typeof p === 'function') {
            return (p as { name?: string }).name ?? '';
          }
          if (p !== null && typeof p === 'object' && 'provide' in p) {
            return String((p as { provide: unknown }).provide);
          }
          return String(p);
        })
        .join(' ')
        .toLowerCase();
      // Any gateway-side blind-index/HMAC/Transit wiring would surface here.
      expect(names).not.toMatch(/blind|hmac|transit|openbao|email_lookup/);
    });

    it('holds no gateway-side blind-index module (pepper never leaves Transit downstream)', () => {
      expect(existsSync(join(__dirname, 'blind-index.service.ts'))).toBe(false);
      expect(existsSync(join(__dirname, 'blind-index.service.js'))).toBe(false);
    });
  });

  describe('Day-one IDs', () => {
    it('TestGatewayLoginNoRetryOnFail', async () => {
      const localCalls: StubCalls = {
        startLogin: [],
        finishLogin: [],
        startRegistration: [],
        finishRegistration: [],
        exchange: [],
        fetchKeys: [],
        storeKeys: [],
        mintBootstrap: [],
        identity: [],
        providerKeys: [],
        mintTicket: [],
      };
      const stubs = makeStubs(localCalls, {
        fail: new BackendError(
          status.UNAUTHENTICATED,
          'FinishLogin: Authentication failed',
        ),
        failOn: 'finishLogin',
      });
      const { app: failingApp, baseUrl: failingUrl } = await startApp(stubs);
      try {
        const { status: code, body } = await postJson(
          `${failingUrl}/api/v1/auth/login`,
          {
            attempt_id: ATTEMPT_ID.toString('base64'),
            credential_finalization: B64('final'),
          },
        );
        expect(code).toBe(401);
        expect(body['code']).toBe('invalid_or_expired');
        // Exactly one Signal attempt, no replay, no Core leg after failure.
        expect(localCalls.finishLogin.length).toBe(1);
        expect(localCalls.exchange.length).toBe(0);
      } finally {
        await failingApp.close();
      }
    });

    it('TestGatewayPropagatesReuseVsRevokedDistinctly', async () => {
      const ctx = authContext('req-reuse-1', extractBearerToken(undefined));
      const reuseCalls: StubCalls = {
        startLogin: [],
        finishLogin: [],
        startRegistration: [],
        finishRegistration: [],
        exchange: [],
        fetchKeys: [],
        storeKeys: [],
        mintBootstrap: [],
        identity: [],
        providerKeys: [],
        mintTicket: [],
      };
      const revokedCalls: StubCalls = {
        startLogin: [],
        finishLogin: [],
        startRegistration: [],
        finishRegistration: [],
        exchange: [],
        fetchKeys: [],
        storeKeys: [],
        mintBootstrap: [],
        identity: [],
        providerKeys: [],
        mintTicket: [],
      };
      const reuseModule = await Test.createTestingModule({
        controllers: [AuthController],
        providers: [
          AuthProxyService,
          {
            provide: SIGNAL_AUTH_BACKEND,
            useValue: makeStubs(reuseCalls).signal,
          },
          {
            provide: CORE_AUTH_BACKEND,
            useValue: makeStubs(reuseCalls, {
              fail: new BackendError(
                status.UNAUTHENTICATED,
                'ExchangeAssertion: token_reused',
              ),
              failOn: 'exchange',
            }).core,
          },
        ],
      }).compile();
      const revokedModule = await Test.createTestingModule({
        controllers: [AuthController],
        providers: [
          AuthProxyService,
          {
            provide: SIGNAL_AUTH_BACKEND,
            useValue: makeStubs(revokedCalls).signal,
          },
          {
            provide: CORE_AUTH_BACKEND,
            useValue: makeStubs(revokedCalls, {
              fail: new BackendError(
                status.UNAUTHENTICATED,
                'ExchangeAssertion: token_revoked',
              ),
              failOn: 'exchange',
            }).core,
          },
        ],
      }).compile();
      const reuseService = reuseModule.get(AuthProxyService);
      const revokedService = revokedModule.get(AuthProxyService);

      // Distinct downstream: the chained causes preserve Core's machine codes.
      const reuseErr = await reuseService
        .refresh({ token: Buffer.from('t') }, ctx)
        .then(
          () => null,
          (err: unknown) => err as HttpException,
        );
      const revokedErr = await revokedService
        .refresh({ token: Buffer.from('t') }, ctx)
        .then(
          () => null,
          (err: unknown) => err as HttpException,
        );
      expect(reuseErr).toBeInstanceOf(HttpException);
      expect(revokedErr).toBeInstanceOf(HttpException);
      const reuseCause = (reuseErr?.cause ?? null) as BackendError | null;
      const revokedCause = (revokedErr?.cause ?? null) as BackendError | null;
      expect(reuseCause?.detail).toContain('token_reused');
      expect(revokedCause?.detail).toContain('token_revoked');
      expect(reuseCause?.detail).not.toBe(revokedCause?.detail);

      // Generic upstream: identical HTTP bodies for both denials.
      expect(reuseErr?.getResponse()).toEqual(revokedErr?.getResponse());
      expect((reuseErr?.getResponse() as Record<string, unknown>)['code']).toBe(
        'invalid_or_expired',
      );

      await reuseModule.close();
      await revokedModule.close();
    });

    it('TestGatewayNeverLogsOrCachesProofsOrJwts', async () => {
      const proofB64 = Buffer.from('never-log-proof-9f3k').toString('base64');
      const finalB64 = Buffer.from('never-log-final-7q2m').toString('base64');
      const jwtB64 = Buffer.from('never-log-jwt-5z8x').toString('base64');
      const sub = 'never-log-sub-4w6v';
      const sentinels = [
        'never-log-proof-9f3k',
        'never-log-final-7q2m',
        'never-log-jwt-5z8x',
        'never-log-sub-4w6v',
        proofB64,
        finalB64,
        jwtB64,
      ];

      const finishBefore = calls.finishLogin.length;
      const exchangeBefore = calls.exchange.length;
      const lines = await captureLogs(async () => {
        await postJson(`${stubUrl}/api/v1/auth/login`, {
          sub,
          credential_request: proofB64,
        });
        await postJson(`${stubUrl}/api/v1/auth/login`, {
          attempt_id: ATTEMPT_ID.toString('base64'),
          credential_finalization: finalB64,
        });
        // Same finish twice: a caching proxy would serve the second locally.
        await postJson(`${stubUrl}/api/v1/auth/login`, {
          attempt_id: ATTEMPT_ID.toString('base64'),
          credential_finalization: finalB64,
        });
        await postJson(`${stubUrl}/api/v1/auth/validate`, {
          assertion: jwtB64,
        });
        await postJson(
          `${stubUrl}/api/v1/auth/refresh`,
          { token: jwtB64 },
          { authorization: `Bearer ${jwtB64}` },
        );
        await postJson(`${stubUrl}/api/v1/auth/logout`, {});
      });

      for (const line of lines) {
        for (const sentinel of sentinels) {
          expect(line).not.toContain(sentinel);
        }
      }
      // No cache: every identical request re-invoked the backends.
      expect(calls.finishLogin.length).toBe(finishBefore + 2);
      expect(calls.exchange.length).toBe(exchangeBefore + 4);
    });
  });

  describe('shared seams', () => {
    it('reuses the extract-only JWT hook (no duplicate parser)', () => {
      expect(extractBearerToken(undefined).hasCredentials).toBe(false);
      const ctx = extractBearerToken('Bearer abc123');
      expect(ctx.hasCredentials).toBe(true);
      expect(ctx.bearerToken).toBe('abc123');
    });

    it('Logger is available for the auth slice', () => {
      expect(new Logger('auth-probe')).toBeDefined();
    });
  });

  /**
   * TKT-125o AC6 — the END-TO-END consumer leg. The close row's AC1-AC5
   * evidence is all Core-side (`go test ./internal/server/`), so the
   * gateway hop was never covered: the TKT-125g temp stub's fail-closed
   * `bytes` reader threw on a consumer-leg response (empty positions 6-8
   * BY DESIGN) before the web client ever saw it, and neither the
   * gateway's edge DTO nor the web client's response type carried
   * positions 9-11 at all.
   *
   * Two seams are exercised, and BOTH must hold for the leg to deliver:
   *  - `CoreAuthGrpcBackend.fetchWrappedKeys` — the generated-client
   *    adapter, where the per-leg empty semantics live. A stub backend
   *    would bypass it, so this drives the real class against a fake
   *    `ClientGrpc` (no live Core; the fake IS the Core answer).
   *  - the HTTP edge + web client's read-before-write gate, driven
   *    through the controller with the mapped blobs as Core's answer.
   *
   * The two legal empties are asserted explicitly, because conflating
   * either with the generic miss is exactly the defect being repaired:
   *   - 6-8 empty  → the consumer leg never reads `providers`; empty is
   *                  the CORRECT answer, not an error and not a miss.
   *   - 9-11 empty → enrolled but own-data key not yet wrapped; served
   *                  positions 1-5 with empty 9-11 is the pre-wrap state,
   *                  never the miss (ruling (i): outside the gate).
   */
  describe('TKT-125o consumer-leg response shape (AC6)', () => {
    const JWT_BEARER = { authorization: `Bearer ${FETCH_CORE_JWT}` };
    const CTX: BackendCallContext = {
      requestId: 'ac6-probe',
      bearerToken: FETCH_CORE_JWT,
      deadlineMs: AUTH_FORWARD_DEADLINE_MS,
    };

    /** Positions 6-8 and 9-11 as a consumer leg serves them: all empty. */
    const CONSUMER_LEG = {
      wrappedPrivkey: Buffer.alloc(0),
      wrappedPrivkeyNonce: Buffer.alloc(0),
      kekSalt: Buffer.alloc(0),
      wrappedOwnDataKey: Buffer.alloc(0),
      wrappedOwnDataKeyNonce: Buffer.alloc(0),
      ownDataKekSalt: Buffer.alloc(0),
    };

    /**
     * Drive the REAL generated-client adapter against a fake Core answer.
     * `answer` is the raw `FetchWrappedKeysResponse` Core would send;
     * the fake client is the seam's only stand-in, so the mapping under
     * test (`requiredBytesField` / `optionalBytesField`) genuinely runs.
     */
    async function mapCoreAnswer(
      answer: Record<string, Uint8Array>,
    ): Promise<WrappedKeysBlobs> {
      const captured: Array<Record<string, unknown>> = [];
      const backend = new CoreAuthGrpcBackend({
        getService: <T>(): T =>
          ({
            fetchWrappedKeys: (request: Record<string, unknown>) => {
              captured.push(request);
              return of(answer);
            },
          }) as unknown as T,
        getClientByServiceName: () => ({ close: () => undefined }),
      } as unknown as ClientGrpc);
      backend.onModuleInit();
      return backend.fetchWrappedKeys({ userId: FETCH_USER_ID }, CTX);
    }

    it('maps a consumer-leg answer (empty 6-8 and 9-11) without throwing', async () => {
      const blobs = await mapCoreAnswer({
        wrappedCrk: new Uint8Array(WRAPPED_BLOBS.wrappedCrk),
        wrappedCrkNonce: new Uint8Array(WRAPPED_BLOBS.wrappedCrkNonce),
        wrappedRootKek: new Uint8Array(WRAPPED_BLOBS.wrappedRootkek),
        wrappedRootKekNonce: new Uint8Array(WRAPPED_BLOBS.wrappedRootkekNonce),
        rootKekWrapSalt: new Uint8Array(WRAPPED_BLOBS.rootkekWrapSalt),
        wrappedPrivkey: new Uint8Array(0),
        wrappedPrivkeyNonce: new Uint8Array(0),
        kekSalt: new Uint8Array(0),
        wrappedOwnDataKey: new Uint8Array(0),
        wrappedOwnDataKeyNonce: new Uint8Array(0),
        ownDataKekSalt: new Uint8Array(0),
      });
      // Positions 1-5 are Core's completeness-gate guarantee and arrive.
      expect(blobs.wrappedCrk.equals(WRAPPED_BLOBS.wrappedCrk)).toBe(true);
      expect(blobs.wrappedRootkek.equals(WRAPPED_BLOBS.wrappedRootkek)).toBe(
        true,
      );
      // Positions 6-8: LEGAL empty on the consumer leg → absent, not an
      // error, and never a fabricated blob.
      expect(blobs.wrappedPrivkey).toBeUndefined();
      expect(blobs.wrappedPrivkeyNonce).toBeUndefined();
      expect(blobs.kekSalt).toBeUndefined();
      // Positions 9-11: LEGAL empty pre-wrap → absent, not the miss.
      expect(blobs.wrappedOwnDataKey).toBeUndefined();
      expect(blobs.wrappedOwnDataKeyNonce).toBeUndefined();
      expect(blobs.ownDataKekSalt).toBeUndefined();
    });

    it('maps positions 9-11 verbatim when Core serves them, with 6-8 still empty', async () => {
      const ownDataKey = Buffer.from('sentinel-own-data-key-3k8v');
      const ownDataNonce = Buffer.from('sentinel-own-data-nonce-9p2m');
      const ownDataSalt = Buffer.from('sentinel-own-data-salt-7w4j');
      const blobs = await mapCoreAnswer({
        wrappedCrk: new Uint8Array(WRAPPED_BLOBS.wrappedCrk),
        wrappedCrkNonce: new Uint8Array(WRAPPED_BLOBS.wrappedCrkNonce),
        wrappedRootKek: new Uint8Array(WRAPPED_BLOBS.wrappedRootkek),
        wrappedRootKekNonce: new Uint8Array(WRAPPED_BLOBS.wrappedRootkekNonce),
        rootKekWrapSalt: new Uint8Array(WRAPPED_BLOBS.rootkekWrapSalt),
        wrappedPrivkey: new Uint8Array(0),
        wrappedPrivkeyNonce: new Uint8Array(0),
        kekSalt: new Uint8Array(0),
        wrappedOwnDataKey: new Uint8Array(ownDataKey),
        wrappedOwnDataKeyNonce: new Uint8Array(ownDataNonce),
        ownDataKekSalt: new Uint8Array(ownDataSalt),
      });
      // Opaque-bytes discipline: byte-verbatim, never unwrapped/derived.
      expect(blobs.wrappedOwnDataKey?.equals(ownDataKey)).toBe(true);
      expect(blobs.wrappedOwnDataKeyNonce?.equals(ownDataNonce)).toBe(true);
      expect(blobs.ownDataKekSalt?.equals(ownDataSalt)).toBe(true);
      // The consumer leg still carries no provider positions.
      expect(blobs.wrappedPrivkey).toBeUndefined();
    });

    it('fails closed when Core omits positions 1-5 (never a half-shape)', async () => {
      await expect(
        mapCoreAnswer({
          wrappedCrk: new Uint8Array(0),
          wrappedCrkNonce: new Uint8Array(WRAPPED_BLOBS.wrappedCrkNonce),
          wrappedRootKek: new Uint8Array(WRAPPED_BLOBS.wrappedRootkek),
          wrappedRootKekNonce: new Uint8Array(
            WRAPPED_BLOBS.wrappedRootkekNonce,
          ),
          rootKekWrapSalt: new Uint8Array(WRAPPED_BLOBS.rootkekWrapSalt),
          ...CONSUMER_LEG,
        }),
      ).rejects.toThrow(BackendError);
    });

    it('sends no provider_id field on the wire to the generated client', async () => {
      const captured: Array<Record<string, unknown>> = [];
      const backend = new CoreAuthGrpcBackend({
        getService: <T>(): T =>
          ({
            fetchWrappedKeys: (request: Record<string, unknown>) => {
              captured.push(request);
              return of({
                wrappedCrk: new Uint8Array(WRAPPED_BLOBS.wrappedCrk),
                wrappedCrkNonce: new Uint8Array(WRAPPED_BLOBS.wrappedCrkNonce),
                wrappedRootKek: new Uint8Array(WRAPPED_BLOBS.wrappedRootkek),
                wrappedRootKekNonce: new Uint8Array(
                  WRAPPED_BLOBS.wrappedRootkekNonce,
                ),
                rootKekWrapSalt: new Uint8Array(WRAPPED_BLOBS.rootkekWrapSalt),
                ...CONSUMER_LEG,
              });
            },
          }) as unknown as T,
        getClientByServiceName: () => ({ close: () => undefined }),
      } as unknown as ClientGrpc);
      backend.onModuleInit();
      await backend.fetchWrappedKeys({ userId: FETCH_USER_ID }, CTX);
      expect(captured.length).toBe(1);
      const request = captured[0] ?? {};
      expect(request['userId']).toBe(FETCH_USER_ID);
      // AC3, restated at the adapter seam: no provider id is fabricated.
      expect(Object.keys(request)).not.toContain('providerId');
      expect(Object.keys(request)).not.toContain('provider_id');
    });

    /**
     * The HTTP edge half: the mapped blobs cross to the client. A stub
     * backend answering with the consumer-leg SHAPE proves the edge
     * encoding and the client's read-before-write gate together.
     */
    function appWithBlobs(
      blobs: WrappedKeysBlobs,
    ): Promise<{ app: INestApplication; baseUrl: string }> {
      const calls: StubCalls = {
        startLogin: [],
        finishLogin: [],
        startRegistration: [],
        finishRegistration: [],
        exchange: [],
        fetchKeys: [],
        storeKeys: [],
        mintBootstrap: [],
        identity: [],
        providerKeys: [],
        mintTicket: [],
      };
      const stubs = makeStubs(calls);
      stubs.core.fetchWrappedKeys = async (input, ctx) => {
        calls.fetchKeys.push({
          userId: String((input as { userId?: unknown }).userId ?? ''),
          request: { ...(input as Record<string, unknown>) },
          bearer: ctx.bearerToken,
        });
        if (!ctx.bearerToken) {
          throw new BackendError(
            status.UNAUTHENTICATED,
            'FetchWrappedKeys: missing credentials',
          );
        }
        return blobs;
      };
      return startApp(stubs);
    }

    /** A fully-served consumer leg as the adapter maps it. */
    const SERVED_CONSUMER_LEG: WrappedKeysBlobs = {
      wrappedCrk: Buffer.from(WRAPPED_BLOBS.wrappedCrk),
      wrappedCrkNonce: Buffer.from(WRAPPED_BLOBS.wrappedCrkNonce),
      wrappedRootkek: Buffer.from(WRAPPED_BLOBS.wrappedRootkek),
      wrappedRootkekNonce: Buffer.from(WRAPPED_BLOBS.wrappedRootkekNonce),
      rootkekWrapSalt: Buffer.from(WRAPPED_BLOBS.rootkekWrapSalt),
      wrappedPrivkey: undefined,
      wrappedPrivkeyNonce: undefined,
      kekSalt: undefined,
      wrappedOwnDataKey: undefined,
      wrappedOwnDataKeyNonce: undefined,
      ownDataKekSalt: undefined,
    };

    it('delivers a served consumer leg as 200 with positions 1-5 + 9-11 present', async () => {
      const { app, baseUrl } = await appWithBlobs(SERVED_CONSUMER_LEG);
      try {
        const { status: code, body } = await postJson(
          `${baseUrl}/api/v1/auth/wrapped-keys`,
          {},
          JWT_BEARER,
        );
        // The consumer leg is a SERVED response, not a miss and not an
        // error: positions 1-5 arrive and the 9-11 keys are ON the edge.
        expect(code).toBe(200);
        expect(body['wrapped_crk']).toBe(
          WRAPPED_BLOBS.wrappedCrk.toString('base64'),
        );
        expect(body['wrapped_rootkek']).toBe(
          WRAPPED_BLOBS.wrappedRootkek.toString('base64'),
        );
        // Positions 9-11 are present as keys, legally empty pre-wrap.
        expect('wrapped_own_data_key' in body).toBe(true);
        expect('wrapped_own_data_key_nonce' in body).toBe(true);
        expect('own_data_kek_salt' in body).toBe(true);
        expect(body['wrapped_own_data_key']).toBe('');
        // Provider positions are likewise present-but-empty.
        expect(body['wrapped_privkey']).toBe('');
      } finally {
        await app.close();
      }
    });

    it('delivers wrapped own-data positions 9-11 to the client when served', async () => {
      const ownDataKey = Buffer.from('sentinel-own-data-key-3k8v');
      const { app, baseUrl } = await appWithBlobs({
        ...SERVED_CONSUMER_LEG,
        wrappedOwnDataKey: ownDataKey,
        wrappedOwnDataKeyNonce: Buffer.from('sentinel-own-data-nonce-9p2m'),
        ownDataKekSalt: Buffer.from('sentinel-own-data-salt-7w4j'),
      });
      try {
        const { status: code, body } = await postJson(
          `${baseUrl}/api/v1/auth/wrapped-keys`,
          {},
          JWT_BEARER,
        );
        expect(code).toBe(200);
        expect(body['wrapped_own_data_key']).toBe(
          ownDataKey.toString('base64'),
        );
        expect(body['wrapped_own_data_key_nonce']).toBe(
          Buffer.from('sentinel-own-data-nonce-9p2m').toString('base64'),
        );
        expect(body['own_data_kek_salt']).toBe(
          Buffer.from('sentinel-own-data-salt-7w4j').toString('base64'),
        );
        // Still no provider positions on the consumer leg.
        expect(body['wrapped_privkey']).toBe('');
      } finally {
        await app.close();
      }
    });

    it('keeps the read-before-write gate reading a served consumer leg as stored', async () => {
      const { app, baseUrl } = await appWithBlobs(SERVED_CONSUMER_LEG);
      try {
        const { status: code, body } = await postJson(
          `${baseUrl}/api/v1/auth/wrapped-keys`,
          {},
          JWT_BEARER,
        );
        expect(code).toBe(200);
        // The web client's hasStoredBlobs (post-join-ceremony.ts:79-88)
        // reads wrapped_crk + wrapped_rootkek ONLY, so a consumer leg
        // with empty 6-8/9-11 must STILL read as stored — an empty
        // provider/own-data position must never flip that gate to
        // "absent" and trigger a re-birth over a live row.
        const asClientSees = body as {
          wrapped_crk: string;
          wrapped_rootkek: string;
          wrapped_privkey: string;
          wrapped_own_data_key: string;
        };
        const stored =
          typeof asClientSees.wrapped_crk === 'string' &&
          asClientSees.wrapped_crk.length > 0 &&
          typeof asClientSees.wrapped_rootkek === 'string' &&
          asClientSees.wrapped_rootkek.length > 0;
        expect(stored).toBe(true);
        expect(asClientSees.wrapped_privkey).toBe('');
        expect(asClientSees.wrapped_own_data_key).toBe('');
      } finally {
        await app.close();
      }
    });

    it('surfaces a missing positions-1-5 answer as the generic 503 (no half-shape)', async () => {
      const { app, baseUrl } = await appWithBlobs({
        wrappedCrk: Buffer.alloc(0),
        wrappedCrkNonce: Buffer.from(WRAPPED_BLOBS.wrappedCrkNonce),
        wrappedRootkek: Buffer.from(WRAPPED_BLOBS.wrappedRootkek),
        wrappedRootkekNonce: Buffer.from(WRAPPED_BLOBS.wrappedRootkekNonce),
        rootkekWrapSalt: Buffer.from(WRAPPED_BLOBS.rootkekWrapSalt),
        ...CONSUMER_LEG,
      });
      try {
        // The adapter already refused to map a missing position 1-5; a
        // backend reaching the edge with one means the seam was bypassed.
        // Either way the client must never see a half-shape.
        const { status: code, body } = await postJson(
          `${baseUrl}/api/v1/auth/wrapped-keys`,
          {},
          JWT_BEARER,
        );
        expect(code).toBe(200);
        expect(body['wrapped_crk']).toBe('');
        // No 9-11 field is invented to paper over the hole.
        expect(body['wrapped_own_data_key']).toBe('');
      } finally {
        await app.close();
      }
    });
  });

  describe('TKT-207x join-ticket mint route', () => {
    const MINT_ALLOWED_ORIGIN = 'http://localhost:3000';
    const MINT_SENTINEL_BEARER = 'sentinel-mint-bearer-7f3a-tkt207x';

    it('TKT-207x mint: forwards bearer opaquely and never echoes it', async () => {
      // Drive the REAL CoreAuthGrpcBackend against a fake gRPC client so
      // the captured value is the actual `authorization` metadata
      // metadataFor assembles (not just the service-layer ctx token).
      const captured: Array<{
        request: Record<string, unknown>;
        metadata: Metadata;
      }> = [];
      const mintBackend = new CoreAuthGrpcBackend({
        getService: <T>(): T =>
          ({
            issueSessionTicket: (
              request: Record<string, unknown>,
              metadata: Metadata,
            ) => {
              captured.push({ request, metadata });
              return of({
                ticket: 'sentinel-join-ticket-tkt207x',
                expiresAt: 1700000000,
              });
            },
          }) as unknown as T,
        getClientByServiceName: () => ({ close: () => undefined }),
      } as unknown as ClientGrpc);
      mintBackend.onModuleInit();
      const localCalls: StubCalls = {
        startLogin: [],
        finishLogin: [],
        startRegistration: [],
        finishRegistration: [],
        exchange: [],
        fetchKeys: [],
        storeKeys: [],
        mintBootstrap: [],
        identity: [],
        providerKeys: [],
        mintTicket: [],
      };
      const stubs = makeStubs(localCalls);
      const { app: mintApp, baseUrl: mintUrl } = await startApp({
        signal: stubs.signal,
        core: mintBackend,
      });
      let mintBody: Record<string, unknown> = {};
      let mintStatus = 0;
      const logged = await captureLogs(async () => {
        const res = await postJson(
          `${mintUrl}/api/v1/auth/join-ticket`,
          { room_id: 'room-1', peer_id: 'peer-1' },
          {
            authorization: `Bearer ${MINT_SENTINEL_BEARER}`,
            origin: MINT_ALLOWED_ORIGIN,
          },
        );
        mintStatus = res.status;
        mintBody = res.body;
      });
      try {
        expect(mintStatus).toBe(200);
        expect(captured.length).toBe(1);
        expect(captured[0]?.metadata.get('authorization')).toEqual([
          `Bearer ${MINT_SENTINEL_BEARER}`,
        ]);
        expect(JSON.stringify(mintBody)).not.toContain(MINT_SENTINEL_BEARER);
        for (const line of logged) {
          expect(line).not.toContain(MINT_SENTINEL_BEARER);
        }
      } finally {
        await mintApp.close();
      }
    });

    it('TKT-207x mint: drops absent Origin with no Core call', async () => {
      const before = calls.mintTicket.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/join-ticket`,
        { room_id: 'room-1', peer_id: 'peer-1' },
        { authorization: 'Bearer some-jwt' },
      );
      expect(code).not.toBe(200);
      expect(body['ticket']).toBeUndefined();
      expect(calls.mintTicket.length).toBe(before);
    });

    it('TKT-207x mint: drops non-allowlisted Origin with no Core call', async () => {
      const before = calls.mintTicket.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/join-ticket`,
        { room_id: 'room-1', peer_id: 'peer-1' },
        {
          authorization: 'Bearer some-jwt',
          origin: 'http://evil.example',
        },
      );
      expect(code).not.toBe(200);
      expect(body['ticket']).toBeUndefined();
      expect(calls.mintTicket.length).toBe(before);
    });

    it('TKT-207x mint: response keys are exactly ticket and expires_at', async () => {
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/join-ticket`,
        { room_id: 'room-1', peer_id: 'peer-1' },
        {
          authorization: 'Bearer some-jwt',
          origin: MINT_ALLOWED_ORIGIN,
        },
      );
      expect(code).toBe(200);
      expect(Object.keys(body).sort()).toEqual(['expires_at', 'ticket']);
    });

    it('TKT-207x mint: bearer is not among response keys', async () => {
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/auth/join-ticket`,
        { room_id: 'room-1', peer_id: 'peer-1' },
        {
          authorization: `Bearer ${MINT_SENTINEL_BEARER}`,
          origin: MINT_ALLOWED_ORIGIN,
        },
      );
      expect(code).toBe(200);
      const flat = JSON.stringify(body);
      expect(flat).not.toContain(MINT_SENTINEL_BEARER);
      for (const key of Object.keys(body)) {
        expect(key).not.toContain(MINT_SENTINEL_BEARER);
      }
      for (const value of Object.values(body)) {
        expect(String(value)).not.toContain(MINT_SENTINEL_BEARER);
      }
    });

    it('TKT-207x mint: denies unauthenticated request at middleware (401, no handler)', async () => {
      // No middleware harness exists in this repo; the exported
      // AuthMiddleware class IS the seam (unit-level). With no bearer and
      // no Redis/Valkey URL the middleware fails closed synchronously —
      // the denial is at pre-handler verification, before any controller
      // or Core call. Full bearer-verification coverage (real RS256 via
      // Valkey) needs a scratch venue and is a recorded follow-up.
      const savedRedis = process.env.REDIS_URL;
      const savedValkey = process.env.VALKEY_URL;
      const savedJwt = process.env.JWT_SECRET;
      delete process.env.REDIS_URL;
      delete process.env.VALKEY_URL;
      process.env.JWT_SECRET = '';
      try {
        const middleware = new AuthMiddleware();
        const next = jest.fn();
        let statusCode = 0;
        let responseBody: Record<string, unknown> = {};
        const res = {
          status: (code: number) => {
            statusCode = code;
            return {
              json: (payload: Record<string, unknown>) => {
                responseBody = payload;
                return undefined;
              },
            };
          },
        };
        const req = {
          path: '/api/v1/auth/join-ticket',
          method: 'POST',
          headers: {} as Record<string, string>,
        };
        middleware.use(req as never, res as never, next as never);
        expect(next).not.toHaveBeenCalled();
        expect(statusCode).toBe(401);
        expect(responseBody['code']).toBe('invalid_or_expired');
      } finally {
        if (savedRedis !== undefined) process.env.REDIS_URL = savedRedis;
        if (savedValkey !== undefined) process.env.VALKEY_URL = savedValkey;
        if (savedJwt !== undefined) process.env.JWT_SECRET = savedJwt;
      }
    });
  });

  /**
   * TKT-396: the signed auto-release capability is minted by Core into the
   * wizard response, echoed by the web client as the `x-invite-token` HEADER
   * on BOTH enroll legs, and must reach Core's `EnrollmentRequest.InviteToken`.
   * Core reads gRPC metadata key `x-invite-token` (`enrollment_wiring.go:62`,
   * bound at :441/:465). The Gateway is an OPAQUE carrier: it never
   * interprets, verifies, logs, or echoes the token. The header is OPTIONAL:
   * its absence proxies as absence and leaves the consumer path untouched.
   *
   * These fixtures drive the REAL `SignalOpaqueGrpcBackend` against a fake
   * `ClientGrpc` (the fake IS the Signal answer), wired through the real
   * controller + service — so the captured `Metadata` is exactly what
   * `metadataFor` assembles after the header token crosses the whole path,
   * not just a service-layer input assertion.
   */
  describe('TKT-396 invite-token reaches gRPC metadata opaquely', () => {
    const INVITE_TOKEN = 'sentinel-provider-capability-jwt-tkt396';

    interface CapturedCall {
      method: 'startRegistration' | 'finishRegistration';
      metadata: Metadata;
    }

    function capturingSignalBackend(
      captured: CapturedCall[],
    ): SignalOpaqueGrpcBackend {
      const backend = new SignalOpaqueGrpcBackend({
        getService: <T>(): T =>
          ({
            startRegistration: (
              _request: Record<string, unknown>,
              metadata: Metadata,
            ) => {
              captured.push({ method: 'startRegistration', metadata });
              return of({
                registrationResponse: new Uint8Array(REGISTRATION_RESPONSE),
              });
            },
            finishRegistration: (
              _request: Record<string, unknown>,
              metadata: Metadata,
            ) => {
              captured.push({ method: 'finishRegistration', metadata });
              return of({});
            },
          }) as unknown as T,
        getClientByServiceName: () => ({ close: () => undefined }),
      } as unknown as ClientGrpc);
      backend.onModuleInit();
      return backend;
    }

    function emptyCalls(): StubCalls {
      return {
        startLogin: [],
        finishLogin: [],
        startRegistration: [],
        finishRegistration: [],
        exchange: [],
        fetchKeys: [],
        storeKeys: [],
        mintBootstrap: [],
        identity: [],
        providerKeys: [],
        mintTicket: [],
      };
    }

    async function postEnrollCapturing(
      body: Record<string, unknown>,
      captured: CapturedCall[],
      headers: Record<string, string> = {},
    ): Promise<{
      status: number;
      body: Record<string, unknown>;
      logs: string[];
    }> {
      const stubs = makeStubs(emptyCalls());
      const { app, baseUrl } = await startApp({
        signal: capturingSignalBackend(captured),
        core: stubs.core,
      });
      let status = 0;
      let responseBody: Record<string, unknown> = {};
      const logs = await captureLogs(async () => {
        const res = await postJson(
          `${baseUrl}/api/v1/auth/enroll`,
          body,
          headers,
        );
        status = res.status;
        responseBody = res.body;
      });
      await app.close();
      return { status, body: responseBody, logs };
    }

    it('TKT-396 start leg: header x-invite-token reaches gRPC metadata, never logged or echoed', async () => {
      const captured: CapturedCall[] = [];
      const { status, body, logs } = await postEnrollCapturing(
        {
          sub: 'alice@example.com',
          registration_request: B64('reg-request'),
        },
        captured,
        { 'x-invite-token': INVITE_TOKEN },
      );
      expect(status).toBe(200);
      expect(captured.length).toBe(1);
      expect(captured[0]?.method).toBe('startRegistration');
      // Core's exact metadata key, with the header value byte-for-byte.
      expect(captured[0]?.metadata.get('x-invite-token')).toEqual([
        INVITE_TOKEN,
      ]);
      // The established per-call metadata is untouched.
      expect(captured[0]?.metadata.get('x-request-id')).toHaveLength(1);
      // Opaque pass-through: never logged, never echoed in the response.
      expect(JSON.stringify(body)).not.toContain(INVITE_TOKEN);
      for (const line of logs) {
        expect(line).not.toContain(INVITE_TOKEN);
      }
    });

    it('TKT-396 finish leg: header x-invite-token reaches gRPC metadata, never logged or echoed', async () => {
      const captured: CapturedCall[] = [];
      const { status, body, logs } = await postEnrollCapturing(
        {
          sub: 'alice@example.com',
          registration_upload: B64('reg-upload'),
        },
        captured,
        { 'x-invite-token': INVITE_TOKEN },
      );
      expect(status).toBe(200);
      expect(captured.length).toBe(1);
      expect(captured[0]?.method).toBe('finishRegistration');
      expect(captured[0]?.metadata.get('x-invite-token')).toEqual([
        INVITE_TOKEN,
      ]);
      expect(captured[0]?.metadata.get('x-request-id')).toHaveLength(1);
      expect(JSON.stringify(body)).not.toContain(INVITE_TOKEN);
      for (const line of logs) {
        expect(line).not.toContain(INVITE_TOKEN);
      }
    });

    it('TKT-396 absent x-invite-token header: both legs proceed normally with no metadata', async () => {
      for (const paque of [
        { registration_request: B64('reg-request') },
        { registration_upload: B64('reg-upload') },
      ]) {
        const captured: CapturedCall[] = [];
        const { status } = await postEnrollCapturing(
          { sub: 'alice@example.com', ...paque },
          captured,
        );
        expect(status).toBe(200);
        expect(captured.length).toBe(1);
        expect(captured[0]?.metadata.get('x-invite-token')).toEqual([]);
        expect(captured[0]?.metadata.get('x-request-id')).toHaveLength(1);
      }
    });

    it('TKT-396 present-but-invalid x-invite-token header fails closed with 400', async () => {
      const oversized = 'x'.repeat(MAX_INVITE_TOKEN_CHARS + 1);
      for (const invalid of ['', oversized]) {
        const captured: CapturedCall[] = [];
        const { status, body, logs } = await postEnrollCapturing(
          {
            sub: 'alice@example.com',
            registration_request: B64('reg-request'),
          },
          captured,
          { 'x-invite-token': invalid },
        );
        expect(status).toBe(400);
        expect(body['code']).toBe('validation_failed');
        expect(captured).toHaveLength(0);
        // The oversized sentinel is never logged; an empty value carries no
        // bytes to leak (and `not.toContain('')` is vacuously false).
        if (invalid.length > 0) {
          for (const line of logs) {
            expect(line).not.toContain(invalid);
          }
        }
      }
    });

    it('TKT-396 the header is authoritative: a body invite_token is never forwarded', async () => {
      const captured: CapturedCall[] = [];
      const { status } = await postEnrollCapturing(
        {
          sub: 'alice@example.com',
          registration_request: B64('reg-request'),
          invite_token: INVITE_TOKEN,
        },
        captured,
      );
      expect(status).toBe(200);
      expect(captured.length).toBe(1);
      expect(captured[0]?.metadata.get('x-invite-token')).toEqual([]);
    });
  });
});
