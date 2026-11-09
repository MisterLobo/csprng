/**
 * Gateway CORS allowlist contract (TKT-333).
 *
 * The browser preflights `POST /api/v1/auth/enroll` in direct-gateway dev
 * mode; every non-simple header the web enroll client sends must be in the
 * gateway's `Access-Control-Allow-Headers`, or the preflight fails and the
 * enroll POST is never sent. The web client header set is pinned from
 * `apps/web/src/lib/auth/api.ts` `request()` (Content-Type when a body is
 * present, Idempotency-Key on POST, x-enroll-audience when an audience is
 * passed — the wizard passes 'independent').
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
  it('allows x-enroll-audience so the wizard enroll preflight passes', () => {
    expect(allowedHeaders()).toContain('x-enroll-audience');
  });

  it('covers the full web enroll client header set', () => {
    const allowed = allowedHeaders();
    for (const header of [
      'content-type',
      'idempotency-key',
      'x-enroll-audience',
    ]) {
      expect(allowed).toContain(header);
    }
  });
});
