import './global.css';
import type { ReactNode } from 'react';
import { QueryProvider } from '../components/QueryProvider';

export const metadata = {
  title: 'CSPRNG Admin',
  description:
    'Tenant administration: onboarding wizard, tenant settings, provisioning status.',
};

/**
 * Single root layout for both admin-surface origins (ADR-027 D8): the one
 * Next.js deployment is served from the operator origin and the tenant
 * origin. Origin classification happens in `src/middleware.ts`; this layout
 * only mounts the shared client providers. Origin-aware chrome (if any) is
 * rendered per-page from `src/lib/origin.ts`, not by forking the layout.
 */
export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="en">
      <body>
        <QueryProvider>{children}</QueryProvider>
      </body>
    </html>
  );
}
