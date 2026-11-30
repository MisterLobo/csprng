'use client';

/**
 * Tenant-admin branding (TKT-316c Slice C).
 *
 * Config-preview only: no logo upload leaves the browser, no brand value is
 * persisted, the platform placeholder stays the canonical default until a
 * backend exists (the spec lists this slice as scaffold-only). File input is
 * a mock and the colour pickers are client-only state, both labelled as
 * inert until the backend wires up.
 */

import { Suspense, useEffect, useState } from 'react';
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
  wzInput,
  wzLabel,
  wzPage,
  wzHelp,
} from '@/app/onboarding/wizard-ui';
import { usePassportRefresh } from '@/lib/use-passport-refresh';

const STUB_NOTICE =
  'Not persisted — backend for this page does not exist yet (TKT-316c).';

function BrandingInner() {
  usePassportRefresh('branding');
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams?.get('slug')?.trim() ?? 'ggwp';
  const [logo, setLogo] = useState<string | null>(null);
  const [primary, setPrimary] = useState('#667eea');
  const [secondary, setSecondary] = useState('#764ba2');
  const [notice, setNotice] = useState('Mock preview only.');

  useEffect(() => {
    return () => {
      if (logo) URL.revokeObjectURL(logo);
    };
  }, [logo]);

  function handleLogo(event: React.ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    if (!file) return;
    if (!/^image\/(png|svg\+xml)$/.test(file.type)) {
      setNotice('Only PNG or SVG accepted (mockup rule).');
      return;
    }
    setNotice('Mock preview only — the file never leaves this page.');
    if (logo) URL.revokeObjectURL(logo);
    setLogo(URL.createObjectURL(file));
  }

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Branding</h1>
          <p className={wzHeaderSub}>
            Logo and brand colours for <code>{slug}</code>. Nothing persists; no
            upload leaves the browser.
          </p>
        </div>
        <div className={wzBody}>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            {STUB_NOTICE}
          </div>

          <div className={wzField}>
            <label className={wzLabel} htmlFor="brand-logo">
              Logo file
            </label>
            <input
              id="brand-logo"
              className={wzInput}
              type="file"
              accept="image/png,image/svg+xml"
              onChange={handleLogo}
            />
            <p className={wzHelp}>{notice}</p>
          </div>

          {logo ? (
            <div className={wzField}>
              <span className={wzLabel}>Logo preview</span>
              <div className="flex flex-wrap items-end gap-6">
                <div>
                  <img
                    src={logo}
                    alt="Mock tenant logo preview, 256 by 256 primary display size"
                    width={256}
                    height={256}
                    className="rounded-card border border-slate-200 object-contain dark:border-slate-800"
                  />
                  <p className={wzHelp}>Primary — 256×256</p>
                </div>
                <div>
                  <img
                    src={logo}
                    alt="Mock tenant logo preview, 64 by 64 small display size"
                    width={64}
                    height={64}
                    className="rounded-card border border-slate-200 object-contain dark:border-slate-800"
                  />
                  <p className={wzHelp}>Small — 64×64</p>
                </div>
              </div>
            </div>
          ) : (
            <div className={wzField}>
              <span className={wzLabel}>Current logo</span>
              <div className="rounded-card border border-slate-200 p-4 text-xs text-slate-500 dark:border-slate-800 dark:text-slate-400">
                [ platform placeholder logo — generic monogram ]
                <br />
                <span className="italic">pre-configured by B1/platform</span>
              </div>
            </div>
          )}

          <div className={wzField}>
            <span className={wzLabel}>Platform palette (fallback)</span>
            <ul className="flex gap-4">
              <li>
                <span
                  aria-hidden="true"
                  className="block h-8 w-8 rounded border border-slate-200 dark:border-slate-800"
                  style={{ background: '#667eea' }}
                />
                <code className="mt-1 block text-xs text-slate-500 dark:text-slate-400">
                  #667eea
                </code>
              </li>
              <li>
                <span
                  aria-hidden="true"
                  className="block h-8 w-8 rounded border border-slate-200 dark:border-slate-800"
                  style={{ background: '#764ba2' }}
                />
                <code className="mt-1 block text-xs text-slate-500 dark:text-slate-400">
                  #764ba2
                </code>
              </li>
            </ul>
            <p className={wzHelp}>
              Pre-configured platform palette — the fallback until tenant
              colours are supplied (TKT-316c).
            </p>
          </div>

          <div className={wzField}>
            <label className={wzLabel} htmlFor="brand-primary">
              Primary colour
            </label>
            <input
              id="brand-primary"
              className={wzInput}
              type="color"
              value={primary}
              onChange={(e) => setPrimary(e.target.value)}
            />
          </div>

          <div className={wzField}>
            <label className={wzLabel} htmlFor="brand-secondary">
              Secondary colour
            </label>
            <input
              id="brand-secondary"
              className={wzInput}
              type="color"
              value={secondary}
              onChange={(e) => setSecondary(e.target.value)}
            />
            <p className={wzHelp}>
              Platform palette stays the fallback until backing scaffolding
              lands (TKT-316c).
            </p>
          </div>

          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary}`}
              disabled
              aria-disabled
              title="Nothing to save; no backend wired yet."
            >
              Save branding (stub)
            </button>
            <p className={wzHelp}>
              Save is inert; logo upload and brand colour persistence arrive
              with TKT-316c backend work. Upload contract and persistence
              semantics are VERIFY — undecided in the corpus.
            </p>
          </div>

          {/* TKT-371 — forward affordance; the inert stub save above stays untouched. */}
          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnPrimary}`}
              data-testid="continue-step"
              onClick={() =>
                router.push(
                  `/tenant-onboard/certifications?slug=${encodeURIComponent(slug)}`,
                )
              }
            >
              Continue to Certifications
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardBrandingPage() {
  return (
    <Suspense fallback={null}>
      <BrandingInner />
    </Suspense>
  );
}
