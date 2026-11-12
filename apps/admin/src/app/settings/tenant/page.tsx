'use client';

/**
 * Tenant settings (ADR-027 D1, TKT-277e AC5). Tenant-administration work
 * lives on the admin surface; `?slug=` selects the tenant the
 * tenant-scoped session is bound to (ADR-025). Reads/writes go through
 * the frozen tenant-journey client (`getTenant` / `patchTenant`) against
 * `apps/ops` — no new contract is invented here.
 */

import { Suspense, useCallback, useEffect, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import { tenantJourneyApi, type TenantDetail } from '@/lib/tenant-journey/api';
import { handleTenantJourneyError } from '@/lib/session-error';
import {
  resolveSettingsState,
  type SettingsState,
} from '@/lib/tenant-journey/settings-state';
import { PLAN_OPTIONS, type PlanValue } from '@/lib/tenant-journey/validation';
import { PRECONFIGURED_READONLY } from '@/lib/preconfigured';
import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzAlertSuccess,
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
} from '@/app/onboarding/wizard-ui';

function SettingsInner() {
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams.get('slug') ?? '';
  const [tenant, setTenant] = useState<TenantDetail | null>(null);
  const [name, setName] = useState('');
  const [industry, setIndustry] = useState('');
  const [timezone, setTimezone] = useState('');
  const [currency, setCurrency] = useState('');
  const [website, setWebsite] = useState('');
  const [plan, setPlan] = useState<PlanValue>('Free');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  const [loadState, setLoadState] = useState<SettingsState | null>(null);

  const load = useCallback(async () => {
    if (!slug) {
      setError(
        'Missing tenant slug. Open this page from provisioning status or the onboarding wizard.',
      );
      setLoading(false);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      const detail = await tenantJourneyApi.getTenant(slug);
      setLoadState(resolveSettingsState({ ok: true, tenant: detail }));
      setTenant(detail);
      setName(detail.name);
      setIndustry(detail.industry ?? '');
      setTimezone(detail.timezone ?? '');
      setCurrency(detail.currency ?? '');
      setWebsite(detail.website ?? '');
      if ((PLAN_OPTIONS as readonly string[]).includes(detail.plan)) {
        setPlan(detail.plan as PlanValue);
      }
    } catch (err) {
      // TKT-351: the load path resolves through the pure helper. A
      // verified 401 renders the interim state and never reaches the
      // TKT-350 recovery wrapper (it navigates on 401 by design —
      // correct elsewhere, wrong on this branch). Any other failure
      // lands on the HEAD-identical error branch with the helper's
      // resolved message.
      const state = resolveSettingsState({ ok: false, error: err });
      setLoadState(state);
      if (state.kind === 'error') {
        setError(state.message);
      }
    } finally {
      setLoading(false);
    }
  }, [slug]);

  useEffect(() => {
    void load();
  }, [load]);

  // TKT-351 interim state: a verified 401 from the tenant-journey read.
  // Renders ONLY what this page legitimately knows — the slug from the
  // query param — plus the ADR-041 seam-pending statement and the
  // recovery anchor. No tenant field, no role/session claim, no Save
  // control, no input/select, no link other than /accept/invite. The
  // TKT-350 wrapper (handleTenantJourneyError) is deliberately NOT
  // invoked on this branch.
  if (loadState?.kind === 'interim') {
    return (
      <div className={wzPage}>
        <div className={wzContainer}>
          <div className={wzHeader}>
            <h1 className={wzHeaderTitle}>Tenant settings</h1>
            <p className={wzHeaderSub}>Slug: {slug}</p>
          </div>
          <div className={wzBody}>
            <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
              <p>
                Tenant-admin data flows (read and write) are not live yet for
                this tenant.
              </p>
              <p>
                They land with the ADR-041 D3/D4 enforcement seam —
                origin-scoped predicates, a structured session-to-tenant
                binding, and the core-side caller-to-tenant assertion.
              </p>
              <p>
                This page fabricates no tenant field; the read failed and
                nothing was invented in its place.
              </p>
              <a href="/accept/invite">Re-open the accept page</a>
            </div>
          </div>
        </div>
      </div>
    );
  }

  async function onSave() {
    if (!tenant) return;
    setSaving(true);
    setError(null);
    setSaved(false);
    try {
      const updated = await tenantJourneyApi.patchTenant(slug, {
        name,
        industry: industry || undefined,
        timezone: timezone || undefined,
        currency: currency || undefined,
        website: website || undefined,
        plan,
      });
      setTenant(updated);
      setSaved(true);
    } catch (err) {
      const handled = handleTenantJourneyError(err, router);
      if (handled.outcome === 'redirect') return;
      setError(handled.message);
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Tenant settings</h1>
          <p className={wzHeaderSub}>
            {tenant
              ? `${tenant.name} · ${tenant.slug} · status: ${tenant.status}`
              : 'Organization details for your tenant.'}
          </p>
        </div>
        <div className={wzBody}>
          {error ? (
            <div className={`${wzAlert} ${wzAlertError}`} role="alert">
              {error}
            </div>
          ) : null}
          {saved ? (
            <div className={`${wzAlert} ${wzAlertSuccess}`} role="status">
              Settings saved.
            </div>
          ) : null}
          {loading ? (
            <div
              className={`${wzAlert} ${wzAlertInfo}`}
              role="status"
              aria-live="polite"
            >
              Loading tenant settings…
            </div>
          ) : tenant ? (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void onSave();
              }}
            >
              <div className={wzField}>
                <label className={wzLabel} htmlFor="settings-name">
                  Organization name
                </label>
                <input
                  id="settings-name"
                  className={wzInput}
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  required
                  readOnly={PRECONFIGURED_READONLY}
                />
              </div>
              <div className={wzField}>
                <label className={wzLabel} htmlFor="settings-industry">
                  Industry
                </label>
                <input
                  id="settings-industry"
                  className={wzInput}
                  value={industry}
                  onChange={(e) => setIndustry(e.target.value)}
                  readOnly={PRECONFIGURED_READONLY}
                />
              </div>
              <div className={wzField}>
                <label className={wzLabel} htmlFor="settings-timezone">
                  Timezone
                </label>
                <input
                  id="settings-timezone"
                  className={wzInput}
                  value={timezone}
                  onChange={(e) => setTimezone(e.target.value)}
                  placeholder="America/New_York"
                  readOnly={PRECONFIGURED_READONLY}
                />
              </div>
              <div className={wzField}>
                <label className={wzLabel} htmlFor="settings-currency">
                  Currency
                </label>
                <input
                  id="settings-currency"
                  className={wzInput}
                  value={currency}
                  onChange={(e) => setCurrency(e.target.value)}
                  placeholder="USD"
                  readOnly={PRECONFIGURED_READONLY}
                />
              </div>
              <div className={wzField}>
                <label className={wzLabel} htmlFor="settings-website">
                  Website
                </label>
                <input
                  id="settings-website"
                  className={wzInput}
                  value={website}
                  onChange={(e) => setWebsite(e.target.value)}
                  placeholder="https://example.com"
                  readOnly={PRECONFIGURED_READONLY}
                />
              </div>
              <div className={wzField}>
                <label className={wzLabel} htmlFor="settings-plan">
                  Plan
                </label>
                <select
                  id="settings-plan"
                  className={wzInput}
                  value={plan}
                  onChange={(e) => setPlan(e.target.value as PlanValue)}
                  disabled={PRECONFIGURED_READONLY}
                >
                  {PLAN_OPTIONS.map((option) => (
                    <option key={option} value={option}>
                      {option}
                    </option>
                  ))}
                </select>
              </div>
              <p>Pre-configured by your administrator — read-only for now.</p>
              <button
                type="submit"
                className={`${wzBtn} ${wzBtnPrimary}`}
                disabled={PRECONFIGURED_READONLY || saving}
              >
                {saving ? 'Saving…' : 'Save settings'}
              </button>
            </form>
          ) : null}
        </div>
      </div>
    </div>
  );
}

export default function TenantSettingsPage() {
  return (
    <Suspense fallback={null}>
      <SettingsInner />
    </Suspense>
  );
}
