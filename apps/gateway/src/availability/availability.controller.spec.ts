import { AvailabilityController } from './availability.controller';
import { of, throwError } from 'rxjs';
import { Metadata } from '@grpc/grpc-js';
import { HttpException, HttpStatus } from '@nestjs/common';
import {
  AVAILABILITY_FORBIDDEN,
  AVAILABILITY_GENERIC_ERROR,
  mapAvailabilityMachineCode,
} from './availability-error-allowlist';

/**
 * AC13 — GET /v1/availability/slots: the CONSUMER projection is the only
 * shape the browser receives. A privileged-view payload is re-projected at
 * the boundary: only provider_id / start_utc / end_utc survive, and
 * hold_id / name / reason are never forwarded (ADR-039 D4a/D28a).
 *
 * NEGATIVE CONTROL is the second case: the same guard must NOT pass a
 * payload that carries the privileged keys.
 */
function makeReq() {
  return { headers: {} } as any;
}

const privilegedSlot = {
  providerId: 'prov-1',
  startUtc: '2026-11-01T09:00:00Z',
  endUtc: '2026-11-01T09:30:00Z',
  holdId: 'hold-must-not-leak',
  name: 'private-provider-name',
  reason: 'internal-reason',
};

function okResponse() {
  return {
    providerId: 'prov-1',
    slots: [privilegedSlot],
    nextCursor: '',
    windowAdjusted: false,
  };
}

/**
 * The installed @grpc/grpc-js exposes no `Metadata.keys()`; the keys of its
 * `getMap()` object are the exact metadata key set on the call.
 */
function metadataKeys(metadata: Metadata | undefined): string[] {
  return Object.keys(metadata?.getMap() ?? {});
}

/** Assert the browser receives exactly the closed availability envelope. */
async function expectBrowserError(
  outcome: Promise<unknown>,
  expected: { status: number; body: { code: string; message: string } },
): Promise<void> {
  try {
    await outcome;
    throw new Error('expected a closed availability refusal');
  } catch (err: unknown) {
    expect(err).toBeInstanceOf(HttpException);
    const httpError = err as HttpException;
    expect(httpError.getStatus()).toBe(expected.status);
    expect(httpError.getResponse()).toEqual(expected.body);
    expect(JSON.stringify(httpError.getResponse())).not.toContain('slots');
  }
}

describe('AvailabilityController (TKT-051a AC13)', () => {
  it('projects only provider_id / start_utc / end_utc, dropping hold_id / name / reason', async () => {
    const client = {
      querySlots: () =>
        of({
          providerId: 'prov-1',
          slots: [privilegedSlot],
          nextCursor: '',
          windowAdjusted: false,
        }),
    } as any;
    const handler = new AvailabilityController(client);

    const out = await handler.querySlots(
      'prov-1',
      '2026-11-01',
      '2026-11-02',
      '',
    );

    expect(out.slots).toHaveLength(1);
    expect(Object.keys(out.slots[0]).sort()).toEqual([
      'end_utc',
      'provider_id',
      'start_utc',
    ]);
    // NEGATIVE CONTROL: none of the privileged keys survived.
    expect(JSON.stringify(out)).not.toContain('hold-must-not-leak');
    expect(JSON.stringify(out)).not.toContain('private-provider-name');
    expect(JSON.stringify(out)).not.toContain('internal-reason');
  });

  it('TKT-407 legacy audit-unavailable case re-pinned to availability envelope R4', async () => {
    const client = {
      querySlots: () =>
        throwError(() => new Error('FORBIDDEN: auth_claim_denied')),
    } as any;
    const handler = new AvailabilityController(client);

    await expectBrowserError(
      handler.querySlots('prov-1', '2026-11-01', '2026-11-02', ''),
      {
        status: HttpStatus.FORBIDDEN,
        body: { code: 'forbidden', message: 'forbidden' },
      },
    );
    expect(HttpStatus.FORBIDDEN).toBe(403);
  });
});

describe('AvailabilityController (TKT-407 bearer forwarding)', () => {
  it('TKT-407 forwards caller bearer verbatim as QuerySlots authorization metadata', async () => {
    const calls: Array<{ metadata?: Metadata }> = [];
    const client = {
      querySlots: jest.fn((_request: unknown, metadata?: Metadata) => {
        calls.push({ metadata });
        return of(okResponse());
      }),
    } as any;
    const handler = new AvailabilityController(client);
    // Deliberately odd suffix: no trimming, scheme rewrite or re-signing.
    const bearer = 'Bearer eyJhbGciOiJIUzI1NiJ9.abc+/==';

    await handler.querySlots('prov-1', '2026-11-01', '2026-11-02', '', bearer);

    expect(client.querySlots).toHaveBeenCalledTimes(1);
    expect(calls).toHaveLength(1);
    expect(calls[0].metadata).toBeInstanceOf(Metadata);
    expect(calls[0].metadata?.get('authorization')).toEqual([bearer]);
  });

  it('TKT-407 sends no derived identity metadata on QuerySlots', async () => {
    let keys: string[] = [];
    const client = {
      querySlots: jest.fn((_request: unknown, metadata?: Metadata) => {
        keys = metadataKeys(metadata);
        return of(okResponse());
      }),
    } as any;
    const handler = new AvailabilityController(client);

    await handler.querySlots(
      'prov-1',
      '2026-11-01',
      '2026-11-02',
      '',
      'Bearer test-jwt',
    );

    expect(keys).toContain('authorization');
    expect(keys).toEqual(['authorization']);
    expect(keys).not.toContain('x-tenant-id');
    expect(keys).not.toContain('x-consumer-id');
    expect(keys).not.toContain('x-app-slug');
  });

  it('TKT-407 denies Core FORBIDDEN with availability 403 envelope', async () => {
    const client = {
      querySlots: () =>
        throwError(() => new Error('FORBIDDEN: auth_claim_denied')),
    } as any;
    const handler = new AvailabilityController(client);

    await expectBrowserError(
      handler.querySlots(
        'prov-1',
        '2026-11-01',
        '2026-11-02',
        '',
        'Bearer test-jwt',
      ),
      AVAILABILITY_FORBIDDEN,
    );
    expect(HttpStatus.FORBIDDEN).toBe(403);
  });

  it('TKT-407 no authorization header sends no authorization metadata', async () => {
    let keys: string[] = [];
    const client = {
      querySlots: jest.fn((_request: unknown, metadata?: Metadata) => {
        keys = metadataKeys(metadata);
        return of(okResponse());
      }),
    } as any;
    const handler = new AvailabilityController(client);

    await handler.querySlots('prov-1', '2026-11-01', '2026-11-02', '');

    expect(client.querySlots).toHaveBeenCalledTimes(1);
    expect(keys).toEqual([]);
    expect(keys).not.toContain('authorization');
  });

  it('TKT-407 unlisted core code maps to generic availability envelope', async () => {
    expect(mapAvailabilityMachineCode('UNKNOWN_CODE: boom')).toEqual(
      AVAILABILITY_GENERIC_ERROR,
    );
    const client = {
      querySlots: () => throwError(() => new Error('UNKNOWN_CODE: boom')),
    } as any;
    const handler = new AvailabilityController(client);

    await expectBrowserError(
      handler.querySlots('prov-1', '2026-11-01', '2026-11-02', ''),
      AVAILABILITY_GENERIC_ERROR,
    );
    expect(HttpStatus.BAD_GATEWAY).toBe(502);
  });
});
