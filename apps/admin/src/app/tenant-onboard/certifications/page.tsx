'use client';

/**
 * Tenant-admin certifications (TKT-316c Slice C).
 *
 * Configuration-only stub: nothing persisted, nothing transmitted, no
 * backend wired for this page. The verification semantic ("verified vs.
 * unverified") is marked VERIFY everywhere it matters — the corpus does not
 * pin an auditor path, document upload, or the platform check, so every
 * label here names that explicitly instead of promising badges.
 *
 * Display rules (from the mockup, all VERIFY): verified rows render a
 * "Verified" marker; unverified rows render
 * "Unverified — hidden from public surfaces"; unverified claims never
 * render publicly. There is deliberately no claim-submission form and no
 * verification action in this slice.
 */

import { Suspense, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';

import {
  wzAlert,
  wzAlertInfo,
  wzBody,
  wzContainer,
  wzField,
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzLabel,
  wzPage,
  wzHelp,
  wzBtn,
  wzBtnPrimary,
} from '@/app/onboarding/wizard-ui';
import { usePassportRefresh } from '@/lib/use-passport-refresh';

const STUB_NOTICE =
  'Not persisted — backend for this page does not exist yet (TKT-316c).';

type CertStatus = 'verified' | 'unverified';

interface CertClaim {
  name: string;
  status: CertStatus;
  note: string;
}

/**
 * Static mockup corpus (SOC 2, HIPAA). One verified EXAMPLE row is kept so
 * both badge states render; it is labelled as an example, not a tenant
 * attestation. Both rows are component state — this slice mutates nothing,
 * and any future verification ticket replaces this list rather than
 * extending it ad hoc.
 */
const STATIC_CERTS: readonly CertClaim[] = [
  {
    name: 'SOC 2',
    status: 'verified',
    note: 'Example row (mockup state) — the verification mechanism is VERIFY; no auditor path is pinned in the corpus.',
  },
  {
    name: 'HIPAA',
    status: 'unverified',
    note: 'Customer-dependent — verification mechanism undecided (VERIFY).',
  },
];

function CertificationsInner() {
  usePassportRefresh('certifications');
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams?.get('slug')?.trim() ?? 'ggwp';
  const [claims] = useState<readonly CertClaim[]>(STATIC_CERTS);

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Certifications</h1>
          <p className={wzHeaderSub}>
            Certification claims for <code>{slug}</code>. Nothing is verified
            here; anything marked VERIFY is undecided in the corpus.
          </p>
        </div>
        <div className={wzBody}>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            {STUB_NOTICE}
          </div>

          <div className={wzField}>
            <span className={wzLabel}>Claims table</span>
            <ul className="list-disc pl-5 text-sm text-slate-800 dark:text-slate-100">
              {claims.map((c) => (
                <li key={c.name} className="mb-2">
                  <strong>{c.name}</strong> —{' '}
                  {c.status === 'verified' ? (
                    <span className="font-medium text-emerald-700 dark:text-emerald-300">
                      Verified
                    </span>
                  ) : (
                    <span className="font-medium text-amber-700 dark:text-amber-300">
                      Unverified — hidden from public surfaces
                    </span>
                  )}
                  <div className={wzHelp}>{c.note}</div>
                </li>
              ))}
            </ul>
          </div>

          <div className={wzField}>
            <span className={wzLabel}>Display rules (VERIFY)</span>
            <ol className="list-decimal pl-5 text-sm text-slate-800 dark:text-slate-100">
              <li>
                Verified badges only render publicly once verification ships.
              </li>
              <li>
                Unverified claims are shown to admins only, never to the public.
              </li>
              <li>Expiry/renewal cadence: undecided — VERIFY.</li>
            </ol>
          </div>

          {/* TKT-371 — forward affordance; nothing on this page is persisted. */}
          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary}`}
              data-testid="continue-step"
              onClick={() =>
                router.push(
                  `/tenant-onboard/public-directory?slug=${encodeURIComponent(slug)}`,
                )
              }
            >
              Continue to Public directory
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardCertificationsPage() {
  return (
    <Suspense fallback={null}>
      <CertificationsInner />
    </Suspense>
  );
}
