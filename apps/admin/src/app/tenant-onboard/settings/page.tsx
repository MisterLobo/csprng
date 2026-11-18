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
import { useJourneyStore } from '@/lib/journey-store';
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
import { usePassportRefresh } from '@/lib/use-passport-refresh';

async function saveSettings(
  key: string,
  timezone: string,
  currency: string,
  website: string,
) {
  return tenantJourneyApi.patchTenant(key, { timezone, currency, website });
}

function SettingsInner() {
  usePassportRefresh('settings');
  const searchParams = useSearchParams();
  const router = useRouter();
  const key = searchParams.get('slug') ?? '';
  const [tenant, setTenant] = useState<TenantDetail | null>(null);
  // Journey-scoped live form state (TKT-371): the timezone/currency/website
  // restatement lives in the shared memory-only store; hydration at mount
  // reconciles those server-truth cells (server wins).
  const settingsDraft = useJourneyStore((s) => s.settings);
  const setSettingsDraft = useJourneyStore((s) => s.setSettingsDraft);
  const timezone = settingsDraft.timezone;
  const currency = settingsDraft.currency;
  const website = settingsDraft.website;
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
      useJourneyStore.getState().hydrateFromTenant(detail);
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
                  onChange={(e) =>
                    setSettingsDraft({ timezone: e.target.value })
                  }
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
                  onChange={(e) =>
                    setSettingsDraft({ currency: e.target.value })
                  }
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
                  onChange={(e) =>
                    setSettingsDraft({ website: e.target.value })
                  }
                  placeholder="https://your-organization.example"
                  readOnly={PRECONFIGURED_READONLY}
                />
              </div>
              <p>Pre-configured by your administrator — read-only for now.</p>
              {PRECONFIGURED_READONLY ? (
                <div className={wzField}>
                  <button
                    type="button"
                    className={`${wzBtn} ${wzBtnPrimary}`}
                    data-testid="continue-step"
                    onClick={() =>
                      router.push(
                        `/tenant-onboard/complete?slug=${encodeURIComponent(key)}`,
                      )
                    }
                  >
                    Continue to Complete
                  </button>
                </div>
              ) : (
                <button
                  type="submit"
                  className={`${wzBtn} ${wzBtnPrimary}`}
                  disabled={PRECONFIGURED_READONLY || saving}
                >
                  {saving ? 'Saving…' : 'Save settings'}
                </button>
              )}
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
