'use client';

/**
 * Tenant-admin onboard organization (TKT-316a Slice A). Edits only
 * the fields this page owns; the tenant identifier is locked and
 * rendered read-only.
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

async function saveOrganization(key: string, name: string, industry: string) {
  const ind = industry || undefined;
  return tenantJourneyApi.patchTenant(key, { name, industry: ind });
}

function OrganizationInner() {
  usePassportRefresh('organization');
  const searchParams = useSearchParams();
  const router = useRouter();
  const key = searchParams.get('slug') ?? '';
  const [tenant, setTenant] = useState<TenantDetail | null>(null);
  // Journey-scoped live form state (TKT-371): name/industry drafts live in
  // the shared memory-only store; hydration at mount reconciles the
  // server-truth cells (name) and seeds industry while untouched.
  const orgDraft = useJourneyStore((s) => s.org);
  const setOrgDraft = useJourneyStore((s) => s.setOrgDraft);
  const name = orgDraft.name;
  const industry = orgDraft.industry;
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
      const updated = await saveOrganization(key, name, industry);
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
          <h1 className={wzHeaderTitle}>Organization</h1>
          <p className={wzHeaderSub}>
            {tenant
              ? `${tenant.name} · ${tenant.slug} · status: ${tenant.status}`
              : 'Confirm or override your organization details.'}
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
              Organization saved.
            </div>
          ) : null}
          {loading ? (
            <div
              className={`${wzAlert} ${wzAlertInfo}`}
              role="status"
              aria-live="polite"
            >
              Loading your tenant…
            </div>
          ) : tenant ? (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void onSave();
              }}
            >
              <div className={wzField}>
                <label className={wzLabel} htmlFor="org-slug">
                  Tenant slug (locked)
                </label>
                <input
                  id="org-slug"
                  className={wzInput}
                  value={tenant.slug}
                  readOnly
                  disabled
                />
              </div>
              <div className={wzField}>
                <label className={wzLabel} htmlFor="org-name">
                  Organization name
                </label>
                <input
                  id="org-name"
                  className={wzInput}
                  value={name}
                  onChange={(e) => setOrgDraft({ name: e.target.value })}
                  required
                  readOnly={PRECONFIGURED_READONLY}
                />
              </div>
              <div className={wzField}>
                <label className={wzLabel} htmlFor="org-industry">
                  Industry
                </label>
                <input
                  id="org-industry"
                  className={wzInput}
                  value={industry}
                  onChange={(e) => setOrgDraft({ industry: e.target.value })}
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
                        `/tenant-onboard/team?slug=${encodeURIComponent(key)}`,
                      )
                    }
                  >
                    Continue to Team
                  </button>
                </div>
              ) : (
                <button
                  type="submit"
                  className={`${wzBtn} ${wzBtnPrimary}`}
                  disabled={PRECONFIGURED_READONLY || saving}
                >
                  {saving ? 'Saving…' : 'Save organization'}
                </button>
              )}
            </form>
          ) : null}
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardOrganizationPage() {
  return (
    <Suspense fallback={null}>
      <OrganizationInner />
    </Suspense>
  );
}
