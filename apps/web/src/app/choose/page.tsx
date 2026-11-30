/**
 * TKT-308 — Platform acquisition landing (`/choose`).
 *
 * Server-component wrapper: the static marketing layer (hero + footer)
 * renders here; the route-local acquisition CTA block (header variants
 * + the four acquisition CTAs) is the client component in
 * `./acquisition-ctas`. The consumer-discovery surface at `/` and the
 * shared auth pages are untouched by this route.
 */

import { AcquisitionCtas } from './acquisition-ctas';

export default function ChoosePage() {
  return (
    <div className="min-h-screen bg-slate-100 dark:bg-slate-950">
      <AcquisitionCtas />

      <footer className="bg-slate-900 px-6 py-10 text-center text-white dark:bg-slate-950">
        <p className="text-sm text-slate-400">
          © 2026 CSPRNG. All rights reserved.
        </p>
      </footer>
    </div>
  );
}
