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
