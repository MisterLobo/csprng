'use client';

/**
 * Tenant-admin onboard integrations index (TKT-316b Slice B).
 * Config UI only: every status below is static mock state labeled stub;
 * no integration backend is wired in this slice. TKT-371 adds the
 * forward affordance (Continue to Consent); external doc links and the
 * static mock statuses are unchanged.
 */

import Link from 'next/link';
import { Suspense } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';

import {
  wzAlert,
  wzAlertInfo,
  wzBody,
  wzBtn,
  wzBtnPrimary,
  wzContainer,
  wzField,
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzHelp,
  wzInviteCard,
  wzInviteCardTitle,
  wzPage,
  wzRoleBadge,
} from '@/app/onboarding/wizard-ui';
import { usePassportRefresh } from '@/lib/use-passport-refresh';

const STUB_NOTICE =
  'Not connected — backend wiring is out of scope for this slice (TKT-316b)';

const INTEGRATIONS = [
  {
    title: 'Stripe — payments',
    href: '/tenant-onboard/integrations/stripe',
    linkText: 'Configure Stripe',
    blurb:
      'Deposit capture, refunds, payouts. The decided payment provider (ADR-008). Config UI only in this slice.',
  },
  {
    title: 'Calendar — availability',
    href: '/tenant-onboard/integrations/calendar',
    linkText: 'Configure Calendar',
    blurb:
      'Add to Calendar (Google / Apple / Outlook) and public availability slots. Display-only in this slice.',
  },
  {
    title: 'Generic — pattern (email/SMTP, analytics)',
    href: '/tenant-onboard/integrations/generic',
    linkText: 'Configure (pattern)',
    blurb:
      'Pattern example for future integrations. No provider is selected and nothing is stored.',
  },
] as const;

function IntegrationsInner() {
  usePassportRefresh('integrations');
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams?.get('slug')?.trim() ?? '';

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Integrations</h1>
          <p className={wzHeaderSub}>
            Payments, calendar, and future providers for your tenant.
          </p>
        </div>
        <div className={wzBody}>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            {STUB_NOTICE}.
          </div>
          {INTEGRATIONS.map((integration) => (
            <section key={integration.href} className={wzInviteCard}>
              <h2 className={wzInviteCardTitle}>
                {integration.title}{' '}
                <span className={wzRoleBadge}>NOT CONNECTED</span>
              </h2>
              <p className={wzHelp}>{integration.blurb}</p>
              <p className={wzHelp}>
                Status: not connected (static mock state — stub, not derived
                from any API).
              </p>
              <Link
                className={wzHelp}
                href={`${integration.href}?slug=${encodeURIComponent(slug)}`}
              >
                {integration.linkText}
              </Link>
            </section>
          ))}

          {/* TKT-371 — forward affordance; the static mock statuses and
              external doc links above are unchanged. */}
          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary}`}
              data-testid="continue-step"
              onClick={() =>
                router.push(
                  `/tenant-onboard/consent?slug=${encodeURIComponent(slug)}`,
                )
              }
            >
              Continue to Consent
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardIntegrationsPage() {
  return (
    <Suspense fallback={null}>
      <IntegrationsInner />
    </Suspense>
  );
}
