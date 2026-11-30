import { INestApplication } from '@nestjs/common';
import { Test } from '@nestjs/testing';
import { AddressInfo } from 'node:net';
import { TenantInvitationGrpcBackend } from './tenant-invitation-backend';
import { ProviderInvitationController } from './provider-invitation.controller';
import { ProviderInvitationService } from './provider-invitation.service';

/**
 * Token-scoped invitation forwarder specs (TKT-331j wave-2 transport).
 *
 * The controller delegates to ProviderInvitationService over a stub
 * TenantInvitationGrpcBackend that records every call, so the tests
 * pin the adaptation: context maps the resolved tenant name + role +
 * optional expiry (never tenant_id, never the slug, never the
 * email); decline forwards `{ token, email }` and maps `{ declined }`
 * back. (Accept's transport is TKT-331i's redemption route on the
 * same path — this controller never double-registers it.)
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
