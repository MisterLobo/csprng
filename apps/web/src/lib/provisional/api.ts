/**
 * Provisional-guest API client (TKT-051e).
 *
 * OTP issue/verify via gateway REST (apps/gateway/src/provisional/,
 * ProvisionalController). The core provisional package (TKT-051c) is a plain
 * Go package with no transport; the gateway REST controller is the exposure
 * this client targets — web never calls core directly (ADR-005).
 */

import {
  gatewayBase,
  JourneyApiError,
  type ErrorEnvelope,
  type RequestOptions,
} from '@/lib/auth/api';

export { JourneyApiError };
export type { RequestOptions };

export interface IssueOtpRequest {
  email: string;
}

export interface IssueOtpResponse {
  challenge_id: string;
  expires_in: number;
}

export interface VerifyOtpRequest {
  challenge_id: string;
  code: string;
}

export interface VerifyOtpResponse {
  session_token: string;
  expires_at: string;
}

export interface ProvisionalSession {
  token: string;
  expiresAt: number;
}

const STORAGE_KEY = 'csprng_provisional_session';

export function readProvisionalSession(): ProvisionalSession | null {
  if (typeof window === 'undefined') return null;
  try {
    const raw = window.sessionStorage.getItem(STORAGE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as ProvisionalSession;
    if (!parsed?.token || !parsed?.expiresAt) return null;
    if (Date.now() >= parsed.expiresAt) {
      window.sessionStorage.removeItem(STORAGE_KEY);
      return null;
    }
    return parsed;
  } catch {
    return null;
  }
}

export function writeProvisionalSession(s: ProvisionalSession): void {
  if (typeof window === 'undefined') return;
  window.sessionStorage.setItem(STORAGE_KEY, JSON.stringify(s));
}

export function clearProvisionalSession(): void {
  if (typeof window === 'undefined') return;
  window.sessionStorage.removeItem(STORAGE_KEY);
}

async function provisionalRequest<T>(
  path: string,
  opts: RequestOptions = {},
): Promise<T> {
  const method = opts.method ?? 'GET';
  const headers: Record<string, string> = {};
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json';
  if (opts.bearer) headers['Authorization'] = `Bearer ${opts.bearer}`;
  if (method === 'POST') {
    if (opts.idempotencyKey) headers['Idempotency-Key'] = opts.idempotencyKey;
  }

  let res: Response;
  try {
    res = await fetch(`${gatewayBase()}/api/v1${path}`, {
      method,
      headers,
      body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
      signal: opts.signal,
    });
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err;
    throw new JourneyApiError(
      'gateway_unreachable',
      'Could not reach the server. Check your connection and try again.',
      0,
    );
  }

  let data: unknown = null;
  try {
    data = await res.json();
  } catch {
    data = null;
  }

  if (!res.ok) {
    const envelope = data as Partial<ErrorEnvelope> | null;
    const code =
      typeof envelope?.code === 'string'
        ? envelope.code
        : res.status === 503
          ? 'upstream_unavailable'
          : 'unexpected_error';
    const message =
      typeof envelope?.message === 'string' && envelope.message.length > 0
        ? envelope.message
        : `Request failed (${res.status}). Please try again.`;
    throw new JourneyApiError(
      code,
      message,
      res.status,
      typeof envelope?.request_id === 'string'
        ? envelope.request_id
        : undefined,
    );
  }
  return data as T;
}

export async function issueOtp(email: string): Promise<IssueOtpResponse> {
  return provisionalRequest<IssueOtpResponse>('/provisional/otp/issue', {
    method: 'POST',
    body: { email },
  });
}

export async function verifyOtp(
  challengeId: string,
  code: string,
): Promise<VerifyOtpResponse> {
  return provisionalRequest<VerifyOtpResponse>('/provisional/otp/verify', {
    method: 'POST',
    body: { challenge_id: challengeId, code },
  });
}
