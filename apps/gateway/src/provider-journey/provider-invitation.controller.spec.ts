import { INestApplication } from '@nestjs/common';
import { Test } from '@nestjs/testing';
import { status } from '@grpc/grpc-js';
import { AddressInfo } from 'node:net';
import {
  TenantInvitationBackendError,
  TenantInvitationGrpcBackend,
} from './tenant-invitation-backend';
import { ProviderInvitationController } from './provider-invitation.controller';
import { ProviderInvitationService } from './provider-invitation.service';
import type { ProviderJourneyCallContext } from './provider-journey.service';

/**
 * Token-scoped invitation forwarder specs (TKT-331j wave-2 transport).
 *
 * The controller delegates to ProviderInvitationService over a stub
 * TenantInvitationGrpcBackend that records every call, so the tests
 * pin the adaptation: context maps the resolved tenant name + role +
 * optional expiry (never tenant_id, never the slug, never the
 * email); accept forwards the client `{ record }` with the bound
 * email from ResolvePendingInvite (never client-asserted) and
 * collapses RPC denial to the generic envelope; decline forwards
 * `{ token, email }` and maps `{ declined }` back.
 */

interface RecordedCall {
  method: string;
  args: unknown[];
}

async function startApp(
  backend: Partial<TenantInvitationGrpcBackend>,
): Promise<{ app: INestApplication; baseUrl: string }> {
  const builder = Test.createTestingModule({
    controllers: [ProviderInvitationController],
    providers: [
      ProviderInvitationService,
      {
        provide: TenantInvitationGrpcBackend,
        useValue: backend as TenantInvitationGrpcBackend,
      },
    ],
  });
  const moduleRef = await builder.compile();
  const app = moduleRef.createNestApplication();
  app.setGlobalPrefix('api');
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

const RESOLVED = {
  tenantId: 'tenant-1',
  tenantName: 'Acme Corp',
  role: 'b2.org_admin',
  email: 'bob@acme.example',
  expiresAt: '2026-11-16T00:00:00.000Z',
};

void 0 as unknown as ProviderJourneyCallContext;

describe('provider invitation forwarder (TKT-331j)', () => {
  it('context maps the resolved tenant name, role and optional expiry without leaking email', async () => {
    const calls: RecordedCall[] = [];
    const backend: Partial<TenantInvitationGrpcBackend> = {
      resolvePendingInvite: async (token: string) => {
        calls.push({ method: 'ResolvePendingInvite', args: [token] });
        return RESOLVED;
      },
    };
    const { app, baseUrl } = await startApp(backend);
    try {
      const { status, body } = await fetchJson(
        `${baseUrl}/api/v1/invitations/raw-token-abc`,
      );
      expect(status).toBe(200);
      expect(body).toEqual({
        tenant_name: 'Acme Corp',
        role: 'b2.org_admin',
        expires_at: '2026-11-16T00:00:00.000Z',
      });
      // tenant_name is the server-side name — never tenant_id, never
      // the slug, and the bound email never appears.
      expect(body['tenant_name']).not.toBe('tenant-1');
      expect(body).not.toHaveProperty('email');
      expect(calls).toEqual([
        { method: 'ResolvePendingInvite', args: ['raw-token-abc'] },
      ]);
    } finally {
      await app.close();
    }
  });

  it('accept forwards the client record with the bound email and collapses denial to the generic shape', async () => {
    const record = Buffer.from('opaque-record-bytes').toString('base64');
    const calls: RecordedCall[] = [];
    let deny = false;
    const backend: Partial<TenantInvitationGrpcBackend> = {
      resolvePendingInvite: async (token: string) => {
        calls.push({ method: 'ResolvePendingInvite', args: [token] });
        return RESOLVED;
      },
      acceptInvitation: async (token: string, email: string, rec: string) => {
        calls.push({ method: 'AcceptInvitation', args: [token, email, rec] });
        if (deny) {
          throw new TenantInvitationBackendError(
            status.INVALID_ARGUMENT,
            'AcceptInvitation: invite not accepted (token=raw-token-abc)',
          );
        }
        return { accepted: true };
      },
    };
    const { app, baseUrl } = await startApp(backend);
    try {
      const ok = await fetchJson(
        `${baseUrl}/api/v1/invitations/raw-token-abc/accept`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ record }),
        },
      );
      expect(ok.status).toBe(200);
      expect(ok.body).toEqual({ accepted: true });
      expect(calls).toEqual([
        { method: 'ResolvePendingInvite', args: ['raw-token-abc'] },
        {
          method: 'AcceptInvitation',
          args: ['raw-token-abc', 'bob@acme.example', record],
        },
      ]);

      // Denial collapses to the generic envelope — the downstream
      // detail (and the token inside it) never reaches the body.
      deny = true;
      const denied = await fetchJson(
        `${baseUrl}/api/v1/invitations/raw-token-abc/accept`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ record }),
        },
      );
      expect(denied.status).toBe(400);
      expect(denied.body['code']).toBe('invalid_argument');
      expect(JSON.stringify(denied.body)).not.toContain('raw-token-abc');
    } finally {
      await app.close();
    }
  });

  it('decline forwards token plus bound email and maps declined back', async () => {
    const calls: RecordedCall[] = [];
    const backend: Partial<TenantInvitationGrpcBackend> = {
      resolvePendingInvite: async (token: string) => {
        calls.push({ method: 'ResolvePendingInvite', args: [token] });
        return RESOLVED;
      },
      declineInvitation: async (token: string, email: string) => {
        calls.push({ method: 'DeclineInvitation', args: [token, email] });
        return { declined: true };
      },
    };
    const { app, baseUrl } = await startApp(backend);
    try {
      const { status, body } = await fetchJson(
        `${baseUrl}/api/v1/invitations/raw-token-abc/decline`,
        { method: 'POST', headers: { 'Content-Type': 'application/json' } },
      );
      expect(status).toBe(200);
      expect(body).toEqual({ declined: true });
      expect(calls).toEqual([
        { method: 'ResolvePendingInvite', args: ['raw-token-abc'] },
        {
          method: 'DeclineInvitation',
          args: ['raw-token-abc', 'bob@acme.example'],
        },
      ]);
    } finally {
      await app.close();
    }
  });
});
