'use client';

/**
 * Tenant-admin onboard settings (TKT-316a Slice A). Mirrors the
 * tenant settings continuation surface: only the fields this page
 * owns are written here.
 */

import { Suspense, useCallback, useEffect, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import { tenantJourneyApi, type TenantDetail } from '@/lib/tenant-journey/api';
import { handleTenantJourneyError } from '@/lib/session-error';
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

async function saveSettings(
  key: string,
  timezone: string,
  currency: string,
  website: string,
) {
  return tenantJourneyApi.patchTenant(key, { timezone, currency, website });
}

function SettingsInner() {
  const searchParams = useSearchParams();
  const router = useRouter();
  const key = searchParams.get('slug') ?? '';
  const [tenant, setTenant] = useState<TenantDetail | null>(null);
  const [timezone, setTimezone] = useState('');
  const [currency, setCurrency] = useState('');
  const [website, setWebsite] = useState('');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);

  const load = useCallback(async () => {
    if (!key) {
      setError(
        'Missing tenant slug. Open this page from provisioning status or the tenant settings page.',
      );
      setLoading(false);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      const detail = await tenantJourneyApi.getTenant(key);
      setTenant(detail);
      setTimezone(detail.timezone ?? '');
      setCurrency(detail.currency ?? '');
      setWebsite(detail.website ?? '');
    } catch (err) {
      const handled = handleTenantJourneyError(err, router);
      if (handled.outcome === 'redirect') return;
      setError(handled.message);
    } finally {
      setLoading(false);
    }
  }, [key, router]);

  useEffect(() => {
    void load();
  }, [load]);

  async function onSave() {
    if (!tenant) return;
    setSaving(true);
    setError(null);
    setSaved(false);
    try {
      const updated = await saveSettings(key, timezone, currency, website);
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
          <h1 className={wzHeaderTitle}>Settings</h1>
          <p className={wzHeaderSub}>
            {tenant
              ? `${tenant.name} · ${tenant.slug} · status: ${tenant.status}`
              : 'Confirm or override your settings.'}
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
                <label className={wzLabel} htmlFor="onboard-timezone">
                  Timezone
                </label>
                <input
                  id="onboard-timezone"
                  className={wzInput}
                  value={timezone}
                  onChange={(e) => setTimezone(e.target.value)}
                  placeholder="America/New_York"
                  readOnly={PRECONFIGURED_READONLY}
                />
              </div>
              <div className={wzField}>
                <label className={wzLabel} htmlFor="onboard-currency">
                  Currency
                </label>
                <input
                  id="onboard-currency"
                  className={wzInput}
                  value={currency}
                  onChange={(e) => setCurrency(e.target.value)}
                  placeholder="USD"
                  readOnly={PRECONFIGURED_READONLY}
                />
              </div>
              <div className={wzField}>
                <label className={wzLabel} htmlFor="onboard-website">
                  Website
                </label>
                <input
                  id="onboard-website"
                  className={wzInput}
                  value={website}
                  onChange={(e) => setWebsite(e.target.value)}
                  placeholder="https://your-organization.example"
                  readOnly={PRECONFIGURED_READONLY}
                />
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

export default function TenantOnboardSettingsPage() {
  return (
    <Suspense fallback={null}>
      <SettingsInner />
    </Suspense>
  );
}
