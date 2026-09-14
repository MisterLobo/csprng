import { Injectable, type NestMiddleware } from '@nestjs/common';
import type { Request, Response, NextFunction } from 'express';

/**
 * Subdomain extractor middleware (TKT-070 Gateway A).
 *
 * Reads the Host header (e.g., acme-corp.brand.com or slug.brand.com),
 * extracts the slug/subdomain, and attaches it to the request object so
 * downstream controllers/services (auth, tenant journey) can derive
 * tenant scope via DeriveTenancy(sub, repo) without inventing new routes.
 *
 * The domain pattern is expected to be `{slug}.{base}` per TKT-047 / ADR-011.
 * If Host does not contain the expected subdomain pattern, slug resolves
 * to empty (no tenant scope) — public/auth routes stay available.
 */
@Injectable()
export class SubdomainMiddleware implements NestMiddleware {
  use(req: Request, res: Response, next: NextFunction): void {
    const host = req.headers.host ?? '';
    // Pattern: {slug}.{base_domain} (e.g., acme-corp.brand.com, tenant-b.example.com)
    // We split on '.' and take the first segment as slug; the rest is base domain.
    // This is a spike-interim extractor — final domain parsing follows TKT-047.
    const parts = host.split(':')[0].split('.'); // strip port
    let slug = '';
    if (parts.length >= 2) {
      // First segment is the slug; remaining segments are base domain
      // Example: ['acme-corp', 'brand', 'com'] -> slug = 'acme-corp'
      slug = parts[0];
    } else if (parts.length === 1 && parts[0].length > 0) {
      // Single-part host: no subdomain detected (development/default)
      slug = parts[0];
    }
    // Attach to request for downstream use (auth controllers, DeriveTenancy hook, cookie isolation B)
    (req as unknown as Record<string, unknown>)['tenantSlug'] = slug;
    // Note: cookie isolation (B) uses this slug to set cookie domain; actual cookie setting is handled at auth/controller layer.
    next();
  }
}
