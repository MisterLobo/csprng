/**
 * TKT-351 — tenant settings honest interim (ADR-041 D3/D4 not built at HEAD).
 *
 * Pins the pure helper's verdicts: any success ⇒ live; a verified 401
 * (`JourneyApiError` with numeric `status === 401`) ⇒ interim; anything
 * else — `JourneyApiError` 503, a bare `Error`, an error with no numeric
 * status — ⇒ error with a resolved message.
 */
import { JourneyApiError, type TenantDetail } from '@/lib/tenant-journey/api';
import {
  resolveSettingsState,
  type SettingsLoadOutcome,
} from './settings-state';

const TENANT: TenantDetail = {
  id: 'tenant-1',
  slug: 'ggwp',
  name: 'GG WP',
  status: 'active',
  plan: 'Free',
  schema_name: 'tenant_ggwp',
  created_at: '2026-11-11T00:00:00Z',
  updated_at: '2026-11-11T00:00:00Z',
};

describe('resolveSettingsState', () => {
  it('maps a successful load to live', () => {
    const outcome: SettingsLoadOutcome = { ok: true, tenant: TENANT };
    expect(resolveSettingsState(outcome)).toEqual({ kind: 'live' });
  });

  it('maps a JourneyApiError 401 to interim', () => {
    const outcome: SettingsLoadOutcome = {
      ok: false,
      error: new JourneyApiError(
        'invalid_or_expired',
        'Authentication failed',
        401,
      ),
    };
    expect(resolveSettingsState(outcome)).toEqual({ kind: 'interim' });
  });

  it('maps a JourneyApiError 503 to error with the original message', () => {
    const outcome: SettingsLoadOutcome = {
      ok: false,
      error: new JourneyApiError(
        'upstream_unavailable',
        'Service unavailable.',
        503,
      ),
    };
    expect(resolveSettingsState(outcome)).toEqual({
      kind: 'error',
      message: 'Service unavailable.',
    });
  });

  it('maps a bare Error to error with the original message', () => {
    const outcome: SettingsLoadOutcome = {
      ok: false,
      error: new Error('boom'),
    };
    expect(resolveSettingsState(outcome)).toEqual({
      kind: 'error',
      message: 'boom',
    });
  });

  it('maps a plain object with numeric status 401 to interim', () => {
    const outcome: SettingsLoadOutcome = {
      ok: false,
      error: { status: 401, message: 'Authentication failed' },
    };
    expect(resolveSettingsState(outcome)).toEqual({ kind: 'interim' });
  });

  it('maps an error with no numeric status to error (never interim)', () => {
    const outcome: SettingsLoadOutcome = {
      ok: false,
      error: { status: '401', message: 'not numeric' },
    };
    expect(resolveSettingsState(outcome)).toEqual({
      kind: 'error',
      message: 'not numeric',
    });
  });
});
