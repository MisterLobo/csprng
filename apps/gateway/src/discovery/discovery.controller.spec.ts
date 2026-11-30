import { ConsoleLogger, INestApplication, HttpException } from '@nestjs/common';
import { Test } from '@nestjs/testing';
import { status } from '@grpc/grpc-js';
import { AddressInfo } from 'net';
import { of, throwError } from 'rxjs';
import type { ClientGrpc } from '@nestjs/microservices';
import { DiscoveryController } from './discovery.controller';
import {
  DiscoveryService,
  SEARCH_BACKEND,
  SearchBackendError,
  SearchGrpcBackend,
  type SearchBackend,
  type SearchCallContext,
} from './backends';
import {
  AvailabilityState,
  type SearchRequest,
  type SearchResponse,
} from '../proto/csprng/search/v1/search';
import { readCallerTenantId } from './backends';
import { readCallerSubject } from '../tenant-journey/jwt-hook';
import {
  validateRankedPayload,
  toSearchRequest,
  toProviderCard,
  DEFAULT_WINDOW_DAYS,
} from './dto';

/**
 * Discovery thin-proxy gateway slice tests (TKT-106o).
 *
 * Three harnesses, all offline (no live core):
 * - `baseUrl` (controller + service, no backend): boundary validation
 *   returns 400 envelopes, and every ranked forward fails 503
 *   `upstream_unavailable` — never mock success.
 * - `stubUrl` (controller + service + stub backend): the happy path, the
 *   privacy contract (PIIFilteredText never forwarded), and tenant
 *   binding from the verified session.
 * - a failing app per error case: the gRPC seam rejecting UNAVAILABLE /
 *   other codes maps to the right HTTP status.
 *
 * A Core-JWT-shaped bearer carries `tenant_id`; the gateway transcribes it
 * (never verifies — core is the sole JWT authority) exactly like
 * `readCallerSubject` transcribes `sub`.
 */

const SESSION_TENANT = 'tenant-session-42';
const SESSION_SUB = 'user-77';
const CORE_JWT = [
  Buffer.from(JSON.stringify({ alg: 'HS256', typ: 'JWT' })).toString(
    'base64url',
  ),
  Buffer.from(
    JSON.stringify({
      sub: SESSION_SUB,
      tenant_id: SESSION_TENANT,
      roles: ['c.consumer'],
    }),
  ).toString('base64url'),
  'sentinel-signature-not-verified-by-the-gateway',
].join('.');
const BEARER = { authorization: `Bearer ${CORE_JWT}` };

/** The PII-filtered text the web slice posts — must never reach core. */
const PII_TEXT = 'sentinel-pii-filtered-text-must-not-cross-the-wire';

interface StubCalls {
  search: Array<{ request: SearchRequest; ctx: SearchCallContext }>;
}

function makeStubBackend(
  calls: StubCalls,
  behavior: { fail?: SearchBackendError; answer?: () => never } = {},
): SearchBackend {
  return {
    search: async (request, ctx) => {
      calls.search.push({ request, ctx });
      if (behavior.fail) throw behavior.fail;
      return {
        ranked: [
          {
            providerId: 'prov-1',
            displayName: 'Math Tutors Inc',
            finalScore: 0.91,
            semanticScore: 0.85,
            rank: 1,
            slots: [
              {
                startUtc: '2026-10-21T09:00:00Z',
                endUtc: '2026-10-21T10:00:00Z',
              },
            ],
            availabilityState: AvailabilityState.AVAILABILITY_STATE_AVAILABLE,
            slotCount: 1,
          },
          {
            providerId: 'prov-2',
            displayName: 'Language Hub',
            finalScore: 0.73,
            semanticScore: 0.68,
            rank: 2,
            slots: [],
            availabilityState: AvailabilityState.AVAILABILITY_STATE_UNAVAILABLE,
            slotCount: 0,
          },
        ],
        candidateCountIn: 2,
        candidateCountOut: 2,
        rubricVersion: 'default',
        degraded: false,
        graphFallback: false,
      };
    },
  };
}

async function startApp(
  stub: SearchBackend | null,
): Promise<{ app: INestApplication; baseUrl: string }> {
  const builder = stub
    ? Test.createTestingModule({
        controllers: [DiscoveryController],
        providers: [
          DiscoveryService,
          { provide: SEARCH_BACKEND, useValue: stub },
        ],
      })
    : Test.createTestingModule({
        controllers: [DiscoveryController],
        providers: [DiscoveryService],
      });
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

const VALID_PAYLOAD = {
  PIIFilteredText: PII_TEXT,
  structuredEnvelope: {
    serviceType: 'math_tutoring',
    subject: 'algebra',
    language: 'en',
    audience: 'adults',
    urgency: 'immediate',
  },
  modelVersion: 'parser-wasm-qwen3-hash-384-v1',
};

describe('Discovery thin-proxy gateway slice', () => {
  let app: INestApplication;
  let baseUrl: string;
  let stubApp: INestApplication;
  let stubUrl: string;
  let calls: StubCalls;

  beforeAll(async () => {
    ({ app, baseUrl } = await startApp(null));
    calls = { search: [] };
    const started = await startApp(makeStubBackend(calls));
    stubApp = started.app;
    stubUrl = started.baseUrl;
  });

  afterAll(async () => {
    await app.close();
    await stubApp.close();
  });

  describe('AC1: happy path forwards the privacy-contracted RetrieveRequest', () => {
    it('maps a ranked POST to a RetrieveRequest and returns the candidate list', async () => {
      const before = calls.search.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/discovery/ranked`,
        VALID_PAYLOAD,
        BEARER,
      );
      expect(code).toBe(200);
      // The C2 card shape the web slice renders (TKT-106m), with the
      // bookable availability the row carries (TKT-290b).
      expect(body['providers']).toEqual([
        {
          name: 'Math Tutors Inc',
          provider_id: 'prov-1',
          score: 0.91,
          availability: {
            state: 'available',
            slot_count: 1,
            slots: [
              {
                start_utc: '2026-10-21T09:00:00Z',
                end_utc: '2026-10-21T10:00:00Z',
              },
            ],
          },
        },
        {
          name: 'Language Hub',
          provider_id: 'prov-2',
          score: 0.73,
          availability: { state: 'unavailable', slot_count: 0, slots: [] },
        },
      ]);
      expect(calls.search.length).toBe(before + 1);
      const forwarded = calls.search[calls.search.length - 1]?.request;
      expect(forwarded?.envelope?.serviceType).toBe('math_tutoring');
      expect(forwarded?.envelope?.subjectTags).toEqual(['algebra']);
      expect(forwarded?.embedding).toEqual([]);
      expect(forwarded?.modelVersion).toBe('parser-wasm-qwen3-hash-384-v1');
      expect(forwarded?.topN).toBe(10);
      // The bearer rides as downstream metadata (core's identity input).
      expect(calls.search[calls.search.length - 1]?.ctx.bearerToken).toBe(
        CORE_JWT,
      );
    });

    /**
     * TKT-275 AC3: the outbound message a real controller POST produces
     * carries a `time_window`, which is exactly what was missing when every
     * composed search failed Gate 3 (`envelope carries no time window`).
     */
    it('forwards a SearchRequest whose envelope carries a usable time window', async () => {
      const before = calls.search.length;
      const { status: code } = await postJson(
        `${stubUrl}/api/v1/discovery/ranked`,
        VALID_PAYLOAD,
        BEARER,
      );
      expect(code).toBe(200);
      expect(calls.search.length).toBe(before + 1);
      const window =
        calls.search[calls.search.length - 1]?.request.envelope.timeWindow;
      expect(window).toBeDefined();
      if (!window) return;
      expect(window.start).not.toBe('');
      expect(window.end).not.toBe('');
      expect(new Date(window.end).getTime()).toBeGreaterThan(
        new Date(window.start).getTime(),
      );
      // More than one UTC date, so GenerateSlots does not return zero slots.
      expect(new Date(window.end).toISOString().slice(0, 10)).not.toBe(
        new Date(window.start).toISOString().slice(0, 10),
      );
    });
  });

  describe('AC2: privacy — PIIFilteredText never reaches the gRPC client', () => {
    it('privacy: the forwarded RetrieveRequest carries no text field derived from PIIFilteredText', async () => {
      const before = calls.search.length;
      const { status: code } = await postJson(
        `${stubUrl}/api/v1/discovery/ranked`,
        VALID_PAYLOAD,
        BEARER,
      );
      expect(code).toBe(200);
      const forwarded = calls.search[calls.search.length - 1]?.request;
      expect(calls.search.length).toBe(before + 1);
      // No key anywhere in the outbound message is text-derived, and the
      // sentinel plaintext appears nowhere in the serialized request.
      const serialized = JSON.stringify(forwarded);
      expect(serialized).not.toContain(PII_TEXT);
      expect(serialized).not.toContain('PIIFilteredText');
      const keys = Object.keys(forwarded ?? {}).map((k) => k.toLowerCase());
      for (const banned of ['piifilteredtext', 'text', 'query', 'rawtext']) {
        expect(keys).not.toContain(banned);
      }
      // The envelope is typed-only: every leaf is a bounded string or a
      // list of bounded strings, never the filtered prose.
      expect(JSON.stringify(forwarded?.envelope)).not.toContain(PII_TEXT);
    });
  });

  describe('AC3: malformed body → 400 error envelope', () => {
    it('rejects an empty body with 400 validation_failed', async () => {
      const before = calls.search.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/discovery/ranked`,
        {},
        BEARER,
      );
      expect(code).toBe(400);
      expect(body['code']).toBe('validation_failed');
      expect(typeof body['message']).toBe('string');
      expect(typeof body['request_id']).toBe('string');
      expect(calls.search.length).toBe(before);
    });

    it('forwards an empty embedding (P computes the real embedding server-side)', async () => {
      const { status: code } = await postJson(
        `${stubUrl}/api/v1/discovery/ranked`,
        VALID_PAYLOAD,
        BEARER,
      );
      expect(code).toBe(200);
      const forwarded = calls.search[calls.search.length - 1]?.request;
      expect(forwarded?.embedding).toEqual([]);
    });

    it('rejects a non-object body with 400 (express JSON parse rejects it)', async () => {
      // A JSON string body fails at express's JSON parser (double-encoded
      // string), so the edge returns a bare 400 before the DTO sees it.
      const res = await fetch(`${stubUrl}/api/v1/discovery/ranked`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', ...BEARER },
        body: JSON.stringify('not-an-object'),
      });
      expect(res.status).toBe(400);
    });

    it('rejects an array body with 400 validation_failed', async () => {
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/discovery/ranked`,
        [],
        BEARER,
      );
      expect(code).toBe(400);
      expect(body['code']).toBe('validation_failed');
    });

    it('echoes the caller x-request-id into the error envelope', async () => {
      const { body } = await postJson(
        `${stubUrl}/api/v1/discovery/ranked`,
        {},
        { ...BEARER, 'x-request-id': 'req-discovery-1' },
      );
      expect(body['request_id']).toBe('req-discovery-1');
    });
  });

  describe('AC4: core unreachable → mapped error, never fabricated candidates', () => {
    it('maps a gRPC UNAVAILABLE rejection to 503 upstream_unavailable', async () => {
      const localCalls: StubCalls = { search: [] };
      const failing = makeStubBackend(localCalls, {
        fail: new SearchBackendError(status.UNAVAILABLE, 'Retrieve: down'),
      });
      const { app: failingApp, baseUrl: failingUrl } = await startApp(failing);
      try {
        const { status: code, body } = await postJson(
          `${failingUrl}/api/v1/discovery/ranked`,
          VALID_PAYLOAD,
          BEARER,
        );
        expect(code).toBe(503);
        expect(body['code']).toBe('upstream_unavailable');
        // The failure is never masked as a 200 with invented candidates.
        expect(body['providers']).toBeUndefined();
        expect(localCalls.search.length).toBe(1);
      } finally {
        await failingApp.close();
      }
    });

    it('fails 503 upstream_unavailable with no backend wired', async () => {
      const { status: code, body } = await postJson(
        `${baseUrl}/api/v1/discovery/ranked`,
        VALID_PAYLOAD,
        BEARER,
      );
      expect(code).toBe(503);
      expect(body['code']).toBe('upstream_unavailable');
    });

    it('maps DEADLINE_EXCEEDED to 503 and other codes to 502', async () => {
      const deadlineCalls: StubCalls = { search: [] };
      const deadlineApp = await startApp(
        makeStubBackend(deadlineCalls, {
          fail: new SearchBackendError(
            status.DEADLINE_EXCEEDED,
            'Retrieve: deadline exceeded',
          ),
        }),
      );
      try {
        const { status: code, body } = await postJson(
          `${deadlineApp.baseUrl}/api/v1/discovery/ranked`,
          VALID_PAYLOAD,
          BEARER,
        );
        expect(code).toBe(503);
        expect(body['code']).toBe('upstream_unavailable');
      } finally {
        await deadlineApp.app.close();
      }

      const otherCalls: StubCalls = { search: [] };
      const otherApp = await startApp(
        makeStubBackend(otherCalls, {
          fail: new SearchBackendError(status.INTERNAL, 'Retrieve: boom'),
        }),
      );
      try {
        const { status: code, body } = await postJson(
          `${otherApp.baseUrl}/api/v1/discovery/ranked`,
          VALID_PAYLOAD,
          BEARER,
        );
        expect(code).toBe(502);
        expect(body['code']).toBe('upstream_error');
      } finally {
        await otherApp.app.close();
      }
    });
  });

  describe('AC5: GET providers serves the direct-supply fallback list', () => {
    it('returns 200 with a providers list for the fallback render', async () => {
      const res = await fetch(`${stubUrl}/api/v1/discovery/providers`);
      expect(res.status).toBe(200);
      const body = (await res.json()) as Record<string, unknown>;
      expect(Array.isArray(body['providers'])).toBe(true);
      // The page's toProviderCards adopts the shape directly: an empty
      // list renders the page's own empty state, never a fabricated card.
      expect(body['providers']).toEqual([]);
    });
  });

  describe('AC6: tenant comes from the verified session, never the body', () => {
    it('tenant: ignores a foreign tenant_id in the body and forwards the session tenant', async () => {
      const before = calls.search.length;
      const { status: code } = await postJson(
        `${stubUrl}/api/v1/discovery/ranked`,
        {
          ...VALID_PAYLOAD,
          tenant_id: 'tenant-attacker-666',
          tenantId: 'tenant-attacker-666',
        },
        BEARER,
      );
      expect(code).toBe(200);
      const forwarded = calls.search[calls.search.length - 1]?.request;
      expect(calls.search.length).toBe(before + 1);
      // Neither tenant nor consumer identity is set on the request body —
      // both come from the JWT via the gRPC interceptor on the G side.
      expect(forwarded?.consumerId).toBeUndefined();
    });

    it('denies a credential with no readable tenant_id as the generic 401', async () => {
      const before = calls.search.length;
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/discovery/ranked`,
        VALID_PAYLOAD,
        { authorization: 'Bearer not-a-jwt-sentinel' },
      );
      expect(code).toBe(401);
      expect(body['code']).toBe('invalid_or_expired');
      // No backend call is made at all — the denial precedes the forward.
      expect(calls.search.length).toBe(before);
    });

    it('denies a missing bearer as the generic 401', async () => {
      const { status: code, body } = await postJson(
        `${stubUrl}/api/v1/discovery/ranked`,
        VALID_PAYLOAD,
      );
      expect(code).toBe(401);
      expect(body['code']).toBe('invalid_or_expired');
    });
  });

  describe('pure mappers', () => {
    it('toSearchRequest carries no text field and defaults topN to 10', () => {
      const parsed = validateRankedPayload(VALID_PAYLOAD);
      expect('input' in parsed).toBe(true);
      if (!('input' in parsed)) return;
      const request = toSearchRequest(parsed.input);
      expect(request.topN).toBe(10);
      expect(JSON.stringify(request)).not.toContain(PII_TEXT);
    });

    /**
     * TKT-275: the window the gateway composes is the whole unblock — before
     * it, G's Gate 3 rejected every composed request with
     * `envelope carries no time window`. These assertions mirror the three
     * landed-code facts the composed shape must satisfy:
     *   - present, with both bounds non-empty (`engine.go:126` parses both);
     *   - `end > start`, which `ParseTimeWindow` requires;
     *   - spanning more than one UTC date, else `availability.GenerateSlots`
     *     returns structurally zero slots (`slots.go:34-38`).
     * The RFC 3339 shape is asserted by the `Z`-suffixed, millisecond-precise
     * ISO form that `time.Parse(time.RFC3339, …)` round-trips.
     */
    it('toSearchRequest composes a 7-day window Gate 3 can accept', () => {
      const parsed = validateRankedPayload(VALID_PAYLOAD);
      expect('input' in parsed).toBe(true);
      if (!('input' in parsed)) return;
      const window = toSearchRequest(parsed.input).envelope.timeWindow;
      expect(window).toBeDefined();
      if (!window) return;
      // Present with non-empty bounds.
      expect(typeof window.start).toBe('string');
      expect(typeof window.end).toBe('string');
      expect(window.start.length).toBeGreaterThan(0);
      expect(window.end.length).toBeGreaterThan(0);
      // RFC 3339 in the offset-qualified form Go's time.Parse(time.RFC3339)
      // accepts: 2026-10-19T00:00:00.000Z.
      expect(window.start).toMatch(
        /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$/,
      );
      expect(window.end).toMatch(
        /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$/,
      );
      expect(Number.isNaN(new Date(window.start).getTime())).toBe(false);
      expect(Number.isNaN(new Date(window.end).getTime())).toBe(false);
      // `end.After(start)` — ParseTimeWindow rejects anything else.
      expect(new Date(window.end).getTime()).toBeGreaterThan(
        new Date(window.start).getTime(),
      );
      // Spans more than one UTC calendar date (the slots.go:34-38 zero-slot
      // precondition). A same-day window would fail this and silently return
      // no candidates.
      const startDay = new Date(window.start).toISOString().slice(0, 10);
      const endDay = new Date(window.end).toISOString().slice(0, 10);
      expect(endDay > startDay).toBe(true);
      // Day-granular start pinned to 00:00:00.000Z — a rolling per-second
      // `now` would churn the query embedding P derives from this window.
      expect(window.start.endsWith('T00:00:00.000Z')).toBe(true);
      // Length is the named constant, and under the TKT-147 30-day ceiling.
      const days =
        new Date(window.end).getTime() / 86_400_000 -
        new Date(window.start).getTime() / 86_400_000;
      expect(days).toBe(DEFAULT_WINDOW_DAYS);
      expect(DEFAULT_WINDOW_DAYS).toBeLessThan(30);
      // The window is envelope metadata, not consumer text (ADR-018 D2).
      expect(
        JSON.stringify(toSearchRequest(parsed.input).envelope),
      ).not.toContain(PII_TEXT);
    });

    it('toProviderCard maps RankedCandidate to the C2 card shape', () => {
      expect(
        toProviderCard({
          providerId: 'p-1',
          displayName: 'A',
          finalScore: 0.5,
          semanticScore: 0.4,
          rank: 1,
          slots: [
            {
              startUtc: '2026-10-21T09:00:00Z',
              endUtc: '2026-10-21T10:00:00Z',
            },
            {
              startUtc: '2026-10-22T11:00:00Z',
              endUtc: '2026-10-22T12:00:00Z',
            },
          ],
          availabilityState: AvailabilityState.AVAILABILITY_STATE_AVAILABLE,
          slotCount: 2,
        }),
      ).toEqual({
        name: 'A',
        provider_id: 'p-1',
        score: 0.5,
        availability: {
          state: 'available',
          slot_count: 2,
          slots: [
            {
              start_utc: '2026-10-21T09:00:00Z',
              end_utc: '2026-10-21T10:00:00Z',
            },
            {
              start_utc: '2026-10-22T11:00:00Z',
              end_utc: '2026-10-22T12:00:00Z',
            },
          ],
        },
      });
    });

    it('toProviderCard maps an UNAVAILABLE row to the unavailable state', () => {
      const card = toProviderCard({
        providerId: 'p-2',
        displayName: 'B',
        finalScore: 0.4,
        semanticScore: 0.3,
        rank: 1,
        slots: [],
        availabilityState: AvailabilityState.AVAILABILITY_STATE_UNAVAILABLE,
        slotCount: 0,
      });
      expect(card.availability.state).toBe('unavailable');
      expect(card.availability.slot_count).toBe(0);
      expect(card.availability.slots).toEqual([]);
    });

    it('toProviderCard is FAIL-SAFE on an unset or unknown state', () => {
      // An UNSPECIFIED state — a core that omits the field — must never
      // read as 'available'. It is 'unknown'.
      const unspecified = toProviderCard({
        providerId: 'p-3',
        displayName: 'C',
        finalScore: 0.3,
        semanticScore: 0.2,
        rank: 1,
        slots: [],
        availabilityState: AvailabilityState.AVAILABILITY_STATE_UNSPECIFIED,
        slotCount: 0,
      });
      expect(unspecified.availability.state).toBe('unknown');

      // A state this gateway has never seen also falls back to 'unknown'.
      const unknown = toProviderCard({
        providerId: 'p-4',
        displayName: 'D',
        finalScore: 0.2,
        semanticScore: 0.1,
        rank: 1,
        slots: [],
        availabilityState: AvailabilityState.AVAILABILITY_STATE_UNKNOWN,
        slotCount: 0,
      });
      expect(unknown.availability.state).toBe('unknown');
    });

    it('readCallerTenantId transcribes tenant_id and fails closed otherwise', () => {
      expect(readCallerTenantId(CORE_JWT)).toBe(SESSION_TENANT);
      expect(readCallerTenantId(undefined)).toBeUndefined();
      expect(readCallerTenantId('not-a-jwt')).toBeUndefined();
      const noTenant = [
        Buffer.from(JSON.stringify({ alg: 'HS256' })).toString('base64url'),
        Buffer.from(JSON.stringify({ sub: 'u' })).toString('base64url'),
        'sig',
      ].join('.');
      expect(readCallerTenantId(noTenant)).toBeUndefined();
    });

    it('readCallerSubject transcribes sub and fails closed otherwise', () => {
      expect(readCallerSubject(CORE_JWT)).toBe(SESSION_SUB);
      expect(readCallerSubject(undefined)).toBeUndefined();
      expect(readCallerSubject('not-a-jwt')).toBeUndefined();
      const noSub = [
        Buffer.from(JSON.stringify({ alg: 'HS256' })).toString('base64url'),
        Buffer.from(JSON.stringify({ tenant_id: 't' })).toString('base64url'),
        'sig',
      ].join('.');
      expect(readCallerSubject(noSub)).toBeUndefined();
    });

    it('toSearchRequest carries no identity field', () => {
      const parsed = validateRankedPayload(VALID_PAYLOAD);
      expect('input' in parsed).toBe(true);
      if (!('input' in parsed)) return;
      const request = toSearchRequest(parsed.input);
      expect(request.consumerId).toBeUndefined();
      expect(JSON.stringify(request)).not.toContain('consumerId');
    });
  });

  describe('gRPC adapter seam (real class, fake ClientGrpc)', () => {
    /**
     * Drive the REAL `SearchGrpcBackend` against a fake `ClientGrpc`: the
     * fake IS the P answer, so the request that reaches the generated
     * client is captured verbatim — no live P required.
     */
    function adapterWith(
      answer: unknown,
      captured: Array<Record<string, unknown>>,
    ): SearchGrpcBackend {
      const backend = new SearchGrpcBackend({
        getService: <T>(): T =>
          ({
            search: (request: Record<string, unknown>) => {
              captured.push(request);
              return of(answer);
            },
          }) as unknown as T,
        getClientByServiceName: () => ({ close: () => undefined }),
      } as unknown as ClientGrpc);
      backend.onModuleInit();
      return backend;
    }

    const CTX: SearchCallContext = {
      requestId: 'adapter-probe',
      bearerToken: CORE_JWT,
      deadlineMs: 5000,
    };

    it('forwards the SearchRequest to the generated client and maps the response', async () => {
      const captured: Array<Record<string, unknown>> = [];
      const backend = adapterWith(
        {
          ranked: [
            {
              providerId: 'p-9',
              displayName: 'Zed',
              finalScore: 0.4,
              semanticScore: 0.35,
              rank: 1,
              slots: [],
              availabilityState: AvailabilityState.AVAILABILITY_STATE_UNKNOWN,
              slotCount: 0,
            },
          ],
          candidateCountIn: 1,
          candidateCountOut: 1,
          rubricVersion: 'default',
          degraded: false,
          graphFallback: false,
        },
        captured,
      );
      const parsed = validateRankedPayload(VALID_PAYLOAD);
      if (!('input' in parsed)) throw new Error('unreachable');
      const request = toSearchRequest(parsed.input);
      const out = await backend.search(request, CTX);
      expect(captured.length).toBe(1);
      expect(captured[0]?.['topN']).toBe(10);
      expect(JSON.stringify(captured[0])).not.toContain(PII_TEXT);
      expect(out.ranked).toHaveLength(1);
      expect(out.ranked[0]?.providerId).toBe('p-9');
    });

    it('maps a client-side UNAVAILABLE rejection to SearchBackendError', async () => {
      const captured: Array<Record<string, unknown>> = [];
      const backend = new SearchGrpcBackend({
        getService: <T>(): T =>
          ({
            search: () =>
              throwError(() =>
                Object.assign(new Error('14 UNAVAILABLE'), {
                  code: status.UNAVAILABLE,
                }),
              ),
          }) as unknown as T,
        getClientByServiceName: () => ({ close: () => undefined }),
      } as unknown as ClientGrpc);
      backend.onModuleInit();
      const parsed = validateRankedPayload(VALID_PAYLOAD);
      if (!('input' in parsed)) throw new Error('unreachable');
      await expect(
        backend.search(toSearchRequest(parsed.input), CTX),
      ).rejects.toBeInstanceOf(SearchBackendError);
      const err = await backend.search(toSearchRequest(parsed.input), CTX).then(
        () => null,
        (e: unknown) => e as SearchBackendError,
      );
      expect(err?.grpcCode).toBe(status.UNAVAILABLE);
      expect(captured.length).toBe(0);
    });
  });

  describe('boundary validation (no backend)', () => {
    it('rejects a malformed body with 400 before any forward attempt', async () => {
      const { status: code, body } = await postJson(
        `${baseUrl}/api/v1/discovery/ranked`,
        { structuredEnvelope: 'nope' },
        BEARER,
      );
      expect(code).toBe(400);
      expect(body['code']).toBe('validation_failed');
    });
  });

  describe('HttpException pass-through', () => {
    it('the service surfaces the generic 401 as an HttpException', () => {
      const service = new DiscoveryService(null);
      const caller = { bearerToken: undefined, hasCredentials: false };
      expect(() => service.tenantFor(caller, 'req-x')).toThrow(HttpException);
    });
  });
});
