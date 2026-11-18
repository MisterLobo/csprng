'use client';

/**
 * TKT-316o / ADR-004b (2026-11-16 persistent-passport amendment) /
 * M-Refresh-Binding (user ruling 2026-11-18): EVERY authentic wizard
 * render refreshes the passport TTL (sliding). One shared hook, mounted
 * at the top of every `/tenant-onboard/*` page component.
 *
 * Fire-and-forget by contract: on ANY failure — network unreachable,
 * non-2xx response, missing CSRF echo — the hook does nothing. It NEVER
 * blocks rendering, NEVER redirects and NEVER logs tokens or ids.
 *
 * The refresh POST is same-origin and echoes the tenant CSRF cookie
 * (`AdminCsrfMiddleware` requires the echo on state-changing methods;
 * for session-bound renders the cookie mirrors the session token). When
 * the echo cookie is absent there is no authentic session on this
 * origin and the POST would be refused fail-closed, so none is issued.
 *
 * The seam path is defined here exactly once. Ops owns the wire
 * contract; if the landed seam differs, this constant is trued by
 * addition in the same change that lands it.
 */
import { useEffect } from 'react';
import {
  attachCsrfToken,
  newRequestId,
  opsBase,
} from '@/lib/tenant-journey/api';

const PASSPORT_REFRESH_PATH = '/v1/passport/refresh';

export function usePassportRefresh(): void {
  useEffect(() => {
    const headers: Record<string, string> = {
      'x-request-id': newRequestId(),
    };
    if (attachCsrfToken(headers, 'POST') === null) return;
    void fetch(`${opsBase()}${PASSPORT_REFRESH_PATH}`, {
      method: 'POST',
      credentials: 'same-origin',
      headers,
    }).catch(() => undefined);
  }, []);
}
