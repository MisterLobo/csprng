/**
 * Provider redemption gateway spec (TKT-331i).
 *
 * Offline only: the Core gRPC client is a stub, so no Core is
 * reached. What is asserted is the transport contract on both
 * seams: the controller forwards the bare path token + body
 * record with Host-derived tenancy and a cleared bearer
 * (token-as-credential), and the gRPC adapter calls
 * `AcceptRedemption` with the bare token and the record decoded
 * from base64 to bytes.
 */
import { of } from 'rxjs';
import type { ClientGrpc } from '@nestjs/microservices';
import { ProviderJourneyGrpcBackend } from './backends';
import { ProviderRedemptionController } from './provider-redemption.controller';
import {
  FORWARD_DEADLINE_MS,
  ProviderJourneyService,
} from './provider-journey.service';

describe('ProviderRedemptionController', () => {
  it('forwards the bare path token and body record with Host tenancy and no bearer', async () => {
    const acceptRedemption = jest.fn().mockResolvedValue({ accepted: true });
    const journey = { acceptRedemption } as unknown as ProviderJourneyService;
    const controller = new ProviderRedemptionController(journey);
    const req = { tenantSlug: 'acme-org' } as unknown as Parameters<
      typeof controller.acceptRedemption
    >[3];

    const out = await controller.acceptRedemption(
      'bare-token-1',
      { record: 'cmVjb3Jk' },
      { 'x-request-id': 'req-accept-1' },
      req,
    );

    expect(out).toEqual({ accepted: true });
    expect(acceptRedemption).toHaveBeenCalledTimes(1);
    const [token, record, ctx] = acceptRedemption.mock.calls[0] as [
      string,
      string,
      Record<string, unknown>,
    ];
    expect(token).toBe('bare-token-1');
    expect(record).toBe('cmVjb3Jk');
    expect(ctx['requestId']).toBe('req-accept-1');
    expect(ctx['bearerToken']).toBeUndefined();
    expect(ctx['tenantSlug']).toBe('acme-org');
    expect(ctx['deadlineMs']).toBe(FORWARD_DEADLINE_MS);
  });

  it('generates a request id and tolerates an absent tenant slug', async () => {
    const acceptRedemption = jest.fn().mockResolvedValue({ accepted: true });
    const journey = { acceptRedemption } as unknown as ProviderJourneyService;
    const controller = new ProviderRedemptionController(journey);
    const req = {} as unknown as Parameters<
      typeof controller.acceptRedemption
    >[3];

    await controller.acceptRedemption('bare-token-2', { record: '' }, {}, req);

    const ctx = acceptRedemption.mock.calls[0][2] as Record<string, unknown>;
    expect(typeof ctx['requestId']).toBe('string');
    expect((ctx['requestId'] as string).length).toBeGreaterThan(0);
    expect(ctx['tenantSlug']).toBeUndefined();
  });
});

describe('ProviderJourneyGrpcBackend AcceptRedemption', () => {
  function fakeBackend(acceptRedemption: jest.Mock) {
    const service = { acceptRedemption };
    const grpc = {
      getService: () => service,
      getClientByServiceName: () => ({ close: () => undefined }),
    } as unknown as ClientGrpc;
    const backend = new ProviderJourneyGrpcBackend(grpc);
    backend.onModuleInit();
    return backend;
  }

  const ctx = {
    requestId: 'req-1',
    bearerToken: undefined,
    tenantSlug: 'acme-org',
    deadlineMs: FORWARD_DEADLINE_MS,
  };

  it('calls AcceptRedemption with the bare token and the base64-decoded record bytes', async () => {
    const acceptRedemption = jest.fn().mockReturnValue(of({ accepted: true }));
    const backend = fakeBackend(acceptRedemption);

    const out = await backend.invoke<{ accepted: boolean }>(
      'AcceptRedemption',
      { token: 'bare-token-1', record: 'cmVjb3Jk' },
      ctx,
    );

    expect(out).toEqual({ accepted: true });
    expect(acceptRedemption).toHaveBeenCalledTimes(1);
    const [request] = acceptRedemption.mock.calls[0] as [
      { redemptionToken: string; record: Uint8Array },
    ];
    expect(request.redemptionToken).toBe('bare-token-1');
    expect(Buffer.from(request.record).toString('utf8')).toBe('record');
  });

  it('maps an absent record to zero bytes so the Core record-less refusal applies', async () => {
    const acceptRedemption = jest.fn().mockReturnValue(of({ accepted: false }));
    const backend = fakeBackend(acceptRedemption);

    const out = await backend.invoke<{ accepted: boolean }>(
      'AcceptRedemption',
      { token: 'bare-token-1', record: '' },
      ctx,
    );

    expect(out).toEqual({ accepted: false });
    const [request] = acceptRedemption.mock.calls[0] as [
      { redemptionToken: string; record: Uint8Array },
    ];
    expect(request.record).toHaveLength(0);
  });
});
