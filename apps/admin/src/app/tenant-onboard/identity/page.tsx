'use client';

/**
 * Tenant-admin onboard — Identity (TKT-371).
 *
 * Inert stub. Identity verification is pinned (ADR-041g, reviewed
 * 2026-11-16 — acceptance pending the user); no Identity code is wired
 * yet. Renders no verdict, no document upload, no KYC status read.
 * Nothing on this page is collected, transmitted or saved.
 */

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
  wzPage,
} from '@/app/onboarding/wizard-ui';
import { usePassportRefresh } from '@/lib/use-passport-refresh';

const PINNED_BANNER =
  'Identity verification is pinned (ADR-041g, reviewed 2026-11-16 — acceptance pending the user). No Identity code is wired yet. Nothing on this page is collected, transmitted or saved.';

function IdentityInner() {
  usePassportRefresh('identity');
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams?.get('slug')?.trim() ?? '';

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Identity</h1>
          <p className={wzHeaderSub}>
            Identity verification for{' '}
            {slug ? <code>{slug}</code> : 'your tenant'} — inert until the
            ADR-041g build lane.
          </p>
        </div>
        <div className={wzBody}>
          <div
            className={`${wzAlert} ${wzAlertInfo}`}
            role="status"
            data-testid="identity-banner"
          >
            {PINNED_BANNER}
          </div>

          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary}`}
              data-testid="continue-step"
              onClick={() =>
                router.push(
                  `/tenant-onboard/branding?slug=${encodeURIComponent(slug)}`,
                )
              }
            >
              Continue to Branding
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardIdentityPage() {
  return (
    <Suspense fallback={null}>
      <IdentityInner />
    </Suspense>
  );
}
