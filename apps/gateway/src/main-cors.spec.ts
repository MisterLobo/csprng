/**
 * Gateway CORS allowlist contract (TKT-333, amended by TKT-335).
 *
 * The browser preflights `POST /api/v1/auth/enroll` in direct-gateway dev
 * mode; every non-simple header the web enroll client sends must be in the
 * gateway's `Access-Control-Allow-Headers`, or the preflight fails and the
 * enroll POST is never sent. The web client header set is pinned from
 * `apps/web/src/lib/auth/api.ts` `request()` (Content-Type when a body is
 * present, Idempotency-Key on POST). The former `x-enroll-audience`
 * header was removed entirely by TKT-335 (user ruling: the audience is
 * derived server-side from the tenant-local membership row, never
 * trusted from a client-presented hint), so it must NOT reappear here.
 */
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

const mainSource = readFileSync(join(__dirname, 'main.ts'), 'utf8');

function allowedHeaders(): string[] {
  const match = mainSource.match(/allowedHeaders:\s*'([^']+)'/);
  if (!match) throw new Error('allowedHeaders not found in main.ts');
  return match[1].split(',').map((h) => h.trim().toLowerCase());
}

describe('gateway CORS allowlist (TKT-333)', () => {
  it('does not allow x-enroll-audience (removed by TKT-335)', () => {
    expect(allowedHeaders()).not.toContain('x-enroll-audience');
  });

  it('covers the full web enroll client header set', () => {
    const allowed = allowedHeaders();
    // x-invite-token is the optional capability header added by TKT-396:
    // the browser preflights it, so the gateway must allow it or the
    // enroll POST is never sent.
    for (const header of [
      'content-type',
      'idempotency-key',
      'x-invite-token',
    ]) {
      expect(allowed).toContain(header);
    }
  });
});
