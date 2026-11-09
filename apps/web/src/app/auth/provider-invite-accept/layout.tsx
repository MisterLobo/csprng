import type { Metadata } from 'next';

// URL-exposure posture for the provider link page (ADR-040 D7
// Step 1, TKT-331f): the token rides in ?token=, so the page is
// served with Referrer-Policy: no-referrer and X-Robots-Tag:
// noindex, nofollow (mirrored as real HTTP headers in
// apps/web/next.config.js headers() for this route), plus the meta
// equivalents below so the token URL is never emitted as a Referer
// and never indexed.
export const metadata: Metadata = {
  referrer: 'no-referrer',
  robots: {
    index: false,
    follow: false,
  },
};

export default function AuthProviderInviteAcceptLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  return <>{children}</>;
}
