import { of } from 'rxjs';
import type { ClientGrpc } from '@nestjs/microservices';
import { ProviderJourneyGrpcBackend } from './backends';
import { FORWARD_DEADLINE_MS } from './provider-journey.service';

/**
 * SubmitEvidence adapter forwarding (user ruling, TKT-331 parent):
 * the proto `redemptionToken` (minted at auto-release) becomes the
 * REST `redemption_token` DTO field; an empty proto token omits the
 * field so the general pending_review response is unchanged.
 */
function fakeBackend(response: Record<string, unknown>) {
  const service = {
    submitEvidence: () => of(response),
  };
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
  deadlineMs: FORWARD_DEADLINE_MS,
};

describe('ProviderJourneyGrpcBackend SubmitEvidence', () => {
  it('forwards redemption_token when the proto response carries it', async () => {
    const backend = fakeBackend({
      submissionId: 's-1',
      redemptionToken: 'minted-token-auto-1',
    });
    const out = await backend.invoke<{
      submission_id: string;
      redemption_token?: string;
    }>('SubmitEvidence', { email: 'a@b.co', evidence: {} }, ctx);
    expect(out).toEqual({
      submission_id: 's-1',
      redemption_token: 'minted-token-auto-1',
    });
  });

  it('omits redemption_token when the proto response carries none', async () => {
    const backend = fakeBackend({ submissionId: 's-1', redemptionToken: '' });
    const out = await backend.invoke<Record<string, unknown>>(
      'SubmitEvidence',
      { email: 'a@b.co', evidence: { k: 'v' } },
      ctx,
    );
    expect(out).toEqual({ submission_id: 's-1' });
    expect(out).not.toHaveProperty('redemption_token');
  });
});

/**
 * TKT-293k AC15: the typed-request / response mapping seam at backends.ts.
 * `saveProviderProfile` (:730) reads the two presence signals off the
 * normalized payload; `toRestProfile` (:224) maps the response price with
 * `?? null` (absent = unset, present 0 = free).
 */
interface ProfileRequestCapture {
  method: string;
  request: Record<string, unknown>;
}

function fakeProfileBackend(response: Record<string, unknown>) {
  const captured: ProfileRequestCapture[] = [];
  const service = {
    getProviderProfile: (request: Record<string, unknown>) => {
      captured.push({ method: 'GetProviderProfile', request });
      return of(response);
    },
    saveProviderProfile: (request: Record<string, unknown>) => {
      captured.push({ method: 'SaveProviderProfile', request });
      return of(response);
    },
  };
  const grpc = {
    getService: () => service,
    getClientByServiceName: () => ({ close: () => undefined }),
  } as unknown as ClientGrpc;
  const backend = new ProviderJourneyGrpcBackend(grpc);
  backend.onModuleInit();
  return { backend, captured };
}

const PROTO_PROFILE = {
  displayName: 'Dr. Ada',
  bio: 'Math tutor',
  avatarUrl: 'https://cdn.example/a.png',
  serviceTypes: ['Math'],
  timezone: 'America/New_York',
};

describe('ProviderJourneyGrpcBackend profile session price (TKT-293k)', () => {
  const baseBody = {
    display_name: 'Dr. Ada',
    bio: 'Math tutor',
    avatar_url: 'https://cdn.example/a.png',
    service_types: ['Math'],
    timezone: 'America/New_York',
  };

  it('toRestProfile maps a present sessionPriceMinor through unchanged', async () => {
    const { backend } = fakeProfileBackend({
      ...PROTO_PROFILE,
      sessionPriceMinor: 12345,
    });
    const out = await backend.invoke<Record<string, unknown>>(
      'GetProviderProfile',
      {},
      ctx,
    );
    expect(out.session_price_minor).toBe(12345);
  });

  it('toRestProfile maps an absent response price to null (unset) and 0 to free', async () => {
    const absent = fakeProfileBackend({ ...PROTO_PROFILE });
    const outAbsent = await absent.backend.invoke<Record<string, unknown>>(
      'GetProviderProfile',
      {},
      ctx,
    );
    expect(outAbsent.session_price_minor).toBeNull();

    const free = fakeProfileBackend({ ...PROTO_PROFILE, sessionPriceMinor: 0 });
    const outFree = await free.backend.invoke<Record<string, unknown>>(
      'GetProviderProfile',
      {},
      ctx,
    );
    expect(outFree.session_price_minor).toBe(0);
  });

  it('saveProviderProfile reads session_price_minor into the typed request', async () => {
    const { backend, captured } = fakeProfileBackend({
      ...PROTO_PROFILE,
      sessionPriceMinor: 12345,
    });
    await backend.invoke(
      'SaveProviderProfile',
      {
        ...baseBody,
        session_price_minor: 12345,
      },
      ctx,
    );
    expect(captured).toHaveLength(1);
    expect(captured[0].method).toBe('SaveProviderProfile');
    expect(captured[0].request.sessionPriceMinor).toBe(12345);
    expect(captured[0].request).not.toHaveProperty('unsetSessionPrice');
  });

  it('saveProviderProfile maps the clear flag with the price key omitted', async () => {
    const { backend, captured } = fakeProfileBackend({ ...PROTO_PROFILE });
    await backend.invoke(
      'SaveProviderProfile',
      {
        ...baseBody,
        unset_session_price: true,
      },
      ctx,
    );
    expect(captured).toHaveLength(1);
    expect(captured[0].request.unsetSessionPrice).toBe(true);
    expect(captured[0].request).not.toHaveProperty('sessionPriceMinor');
  });

  it('saveProviderProfile sends neither signal when the price is absent', async () => {
    const { backend, captured } = fakeProfileBackend({ ...PROTO_PROFILE });
    await backend.invoke('SaveProviderProfile', { ...baseBody }, ctx);
    expect(captured).toHaveLength(1);
    expect(captured[0].request).not.toHaveProperty('sessionPriceMinor');
    expect(captured[0].request).not.toHaveProperty('unsetSessionPrice');
  });
});
