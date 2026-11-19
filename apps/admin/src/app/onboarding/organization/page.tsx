'use client';

import { useCallback, useEffect, useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { slugKeys } from '@/lib/query/keys/slug';
import { useRouter } from 'next/navigation';
import { JourneyApiError } from '@/lib/tenant-journey/api';
import { tenantJourneyApi } from '@/lib/bootstrap-tenant-journey/api';
import {
  isValidSlug,
  slugify,
  suggestSlug,
  validateOrgForm,
  type OrgFormErrors,
  type TenantClassValue,
} from '@/lib/tenant-journey/validation';
import {
  saveWizardDraft,
  stableIdempotencyKey,
} from '@/lib/tenant-journey/wizard-state';
import { WizardShell } from '../WizardShell';
import { clsx } from 'clsx';
import {
  wzAlert,
  wzAlertError,
  wzBtn,
  wzBtnPrimary,
  wzField,
  wzFieldError,
  wzHelp,
  wzIndustryGrid,
  wzIndustryOption,
  wzInput,
  wzInputInvalid,
  wzLabel,
  wzRow,
  wzRowField,
  wzSlugOk,
} from '../wizard-ui';

const INDUSTRIES = [
  'Tutoring',
  'Consulting',
  'Legal',
  'Coaching',
  'Healthcare',
  'Other',
];
const TIMEZONES = [
  'America/New_York',
  'America/Chicago',
  'America/Denver',
  'America/Los_Angeles',
  'Europe/London',
  'Europe/Paris',
];
const CURRENCIES = ['USD', 'EUR', 'GBP', 'CAD'];

type SlugState =
  | { kind: 'idle' }
  | { kind: 'checking' }
  | { kind: 'available' }
  | { kind: 'taken'; suggestion: string }
  | { kind: 'error'; message: string };

function friendlySubmitError(err: unknown): string {
  if (err instanceof JourneyApiError) {
    if (err.isBackendAbsent) {
      return 'The server is unavailable right now (backend not reachable). Your details are kept in this form — try again in a moment. Nothing was created.';
    }
    if (err.code === 'slug_taken') {
      return 'That slug was just taken. Pick the suggestion below or try another.';
    }
    if (err.code === 'invalid_slug') {
      return 'That slug is not valid. Use lowercase letters, numbers, and hyphens, starting with a letter.';
    }
    if (err.code === 'invalid_or_expired') {
      return 'Your session expired. Sign in again, then retry.';
    }
    return err.message;
  }
  return 'Something went wrong. Please try again — nothing was created.';
}

export default function OrganizationStep() {
  const router = useRouter();
  const queryClient = useQueryClient();
  const [name, setName] = useState('');
  const [slugTouched, setSlugTouched] = useState(false);
  const [slug, setSlug] = useState('');
  const [adminEmail, setAdminEmail] = useState('');
  const [industry, setIndustry] = useState('general');
  const [timezone, setTimezone] = useState('America/New_York');
  const [currency, setCurrency] = useState('USD');
  const [website, setWebsite] = useState('');
  const [tenantClass, setTenantClass] = useState<TenantClassValue | null>(null);
  const [errors, setErrors] = useState<OrgFormErrors>({});
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const normalizedSlug = useMemo(() => slug.trim().toLowerCase(), [slug]);

  const onNameChange = useCallback(
    (value: string) => {
      setName(value);
      if (!slugTouched) setSlug(slugify(value));
    },
    [slugTouched],
  );

  // Debounced slug used as the query key (preserves the 400 ms debounce).
  const [debouncedSlug, setDebouncedSlug] = useState('');
  // The platform default is sourced from the catalog endpoint's
  // default_vertical field (TKT-103g AC1b); until it loads, 'general'
  // (the catalog's non-empty default) stands in.
  useEffect(() => {
    let cancelled = false;
    fetch('/v1/policy/catalogue')
      .then((r) => (r.ok ? r.json() : null))
      .then((p) => {
        if (
          !cancelled &&
          p &&
          typeof p.default_vertical === 'string' &&
          p.default_vertical
        )
          setIndustry(p.default_vertical);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, []);
  useEffect(() => {
    const timer = setTimeout(() => setDebouncedSlug(normalizedSlug), 400);
    return () => clearTimeout(timer);
  }, [normalizedSlug]);

  const slugQuery = useQuery({
    queryKey: slugKeys.available(debouncedSlug),
    queryFn: ({ signal }) =>
      tenantJourneyApi.slugAvailable(debouncedSlug, signal),
    enabled: isValidSlug(debouncedSlug),
    retry: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });

  const slugState: SlugState = useMemo(() => {
    if (!isValidSlug(normalizedSlug)) return { kind: 'idle' };
    if (normalizedSlug !== debouncedSlug || slugQuery.isFetching) {
      return { kind: 'checking' };
    }
    if (slugQuery.isError) {
      const err = slugQuery.error;
      if (err instanceof JourneyApiError && err.isBackendAbsent) {
        return {
          kind: 'error',
          message:
            'Could not check availability — server unreachable. You can still continue; the slug is confirmed on submit.',
        };
      }
      return { kind: 'idle' };
    }
    if (slugQuery.data) {
      return slugQuery.data.available
        ? { kind: 'available' }
        : { kind: 'taken', suggestion: suggestSlug(normalizedSlug) };
    }
    return { kind: 'idle' };
  }, [normalizedSlug, debouncedSlug, slugQuery]);

  async function onSubmit(event: React.SyntheticEvent) {
    event.preventDefault();
    setSubmitError(null);
    const fieldErrors = validateOrgForm({
      name,
      slug: normalizedSlug,
      adminEmail,
      industry,
      timezone,
      currency,
      website,
      tenantClass,
    });
    setErrors(fieldErrors);
    if (Object.keys(fieldErrors).length > 0) return;
    if (slugState.kind === 'taken') {
      setErrors((prev) => ({
        ...prev,
        slug: 'This slug is taken. Use the suggestion or try another.',
      }));
      return;
    }

    setSubmitting(true);
    try {
      const res = await tenantJourneyApi.createTenant(
        {
          name: name.trim(),
          slug: normalizedSlug,
          admin_email: adminEmail.trim(),
          industry,
          timezone,
          currency,
          ...(website.trim().length > 0 ? { website: website.trim() } : {}),
          ...(tenantClass !== null ? { class: tenantClass } : {}),
        },
        {
          idempotencyKey: stableIdempotencyKey(normalizedSlug, 'create'),
        },
      );
      saveWizardDraft({
        slug: res.slug,
        tenantId: res.id,
        name: res.name,
        adminEmail: adminEmail.trim(),
      });
      router.push(`/onboarding/team?slug=${encodeURIComponent(res.slug)}`);
    } catch (err) {
      setSubmitError(friendlySubmitError(err));
      if (err instanceof JourneyApiError && err.code === 'slug_taken') {
        queryClient.invalidateQueries({
          queryKey: slugKeys.available(normalizedSlug),
          exact: true,
        });
      }
    } finally {
      setSubmitting(false);
    }
  }

  const slugDescribedBy = [
    'slug-help',
    errors.slug ? 'slug-error' : null,
    slugState.kind === 'available' ? 'slug-ok' : null,
  ]
    .filter(Boolean)
    .join(' ');

  return (
    <WizardShell
      activeStep={1}
      title="Configure Your Organization"
      subtitle="Set up your platform org details"
    >
      <form onSubmit={onSubmit} noValidate>
        {submitError ? (
          <div className={clsx(wzAlert, wzAlertError)} role="alert">
            {submitError}
          </div>
        ) : null}

        <div className={wzField}>
          <label className={wzLabel} htmlFor="org-name">
            Organization Name
          </label>
          <input
            id="org-name"
            className={clsx(wzInput, errors.name && wzInputInvalid)}
            type="text"
            autoComplete="organization"
            placeholder="Acme Tutoring Co."
            value={name}
            onChange={(e) => onNameChange(e.target.value)}
            aria-invalid={Boolean(errors.name)}
            aria-describedby={errors.name ? 'org-name-error' : 'org-name-help'}
          />
          {errors.name ? (
            <div id="org-name-error" className={wzFieldError} role="alert">
              {errors.name}
            </div>
          ) : (
            <div id="org-name-help" className={wzHelp}>
              This will appear on your booking page and invoices
            </div>
          )}
        </div>

        <div className={wzField}>
          <label className={wzLabel} htmlFor="org-slug">
            Organization Slug
          </label>
          <input
            id="org-slug"
            className={clsx(
              wzInput,
              (errors.slug || slugState.kind === 'taken') && wzInputInvalid,
            )}
            type="text"
            inputMode="url"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            placeholder="acme-tutoring"
            value={slug}
            onChange={(e) => {
              setSlugTouched(true);
              setSlug(e.target.value.toLowerCase());
            }}
            aria-invalid={Boolean(errors.slug) || slugState.kind === 'taken'}
            aria-describedby={slugDescribedBy}
          />
          <div id="slug-help" className={wzHelp}>
            Lowercase letters, numbers, and hyphens, starting with a letter.
            Locked after setup.
          </div>
          {errors.slug ? (
            <div id="slug-error" className={wzFieldError} role="alert">
              {errors.slug}
            </div>
          ) : null}
          {slugState.kind === 'checking' ? (
            <div className={wzHelp} role="status" aria-live="polite">
              Checking availability…
            </div>
          ) : null}
          {slugState.kind === 'available' ? (
            <div id="slug-ok" className={wzSlugOk} role="status">
              ✓ “{normalizedSlug}” is available
            </div>
          ) : null}
          {slugState.kind === 'taken' ? (
            <div className={wzFieldError} role="alert">
              “{normalizedSlug}” is already taken.{' '}
              <button
                type="button"
                className="font-medium text-brand underline hover:text-brand-deep"
                onClick={() => {
                  setSlug(slugState.suggestion);
                  setSlugTouched(true);
                }}
              >
                Use {slugState.suggestion}
              </button>
            </div>
          ) : null}
          {slugState.kind === 'error' ? (
            <div className={wzHelp} role="status">
              {slugState.message}
            </div>
          ) : null}
        </div>

        <div className={wzField}>
          <label className={wzLabel} htmlFor="admin-email">
            Admin Email
          </label>
          <input
            id="admin-email"
            className={clsx(wzInput, errors.adminEmail && wzInputInvalid)}
            type="email"
            autoComplete="email"
            placeholder="admin@acmetutoring.com"
            value={adminEmail}
            onChange={(e) => setAdminEmail(e.target.value)}
            aria-invalid={Boolean(errors.adminEmail)}
            aria-describedby={
              errors.adminEmail ? 'admin-email-error' : undefined
            }
          />
          {errors.adminEmail ? (
            <div id="admin-email-error" className={wzFieldError} role="alert">
              {errors.adminEmail}
            </div>
          ) : null}
        </div>

        <div className={wzField}>
          <span className={wzLabel} id="industry-label">
            Industry
          </span>
          <div
            className={wzIndustryGrid}
            role="group"
            aria-labelledby="industry-label"
          >
            {INDUSTRIES.map((option) => (
              <button
                key={option}
                type="button"
                className={wzIndustryOption(industry === option)}
                aria-pressed={industry === option}
                onClick={() => setIndustry(option)}
              >
                {option}
              </button>
            ))}
          </div>
        </div>

        <div className={wzField}>
          <label className={wzLabel} htmlFor="tenant-class">
            Tenant class
          </label>
          <select
            id="tenant-class"
            className={clsx(wzInput, errors.tenantClass && wzInputInvalid)}
            value={tenantClass === null ? '' : String(tenantClass)}
            onChange={(e) => {
              const next = e.target.value;
              setTenantClass(next === '1' ? 1 : next === '2' ? 2 : null);
            }}
            aria-invalid={Boolean(errors.tenantClass)}
            aria-describedby="tenant-class-help tenant-class-error"
          >
            <option value="">Choose…</option>
            <option value="1">
              Tenant-as-org — you operate one organization
            </option>
            <option value="2">
              Tenant-market-operator — you operate a marketplace of providers
            </option>
          </select>
          <div id="tenant-class-help" className={wzHelp}>
            The pin is made at creation — one lane, one mutual-exclusion:
            exactly one of these can describe this tenant.
          </div>
          {errors.tenantClass ? (
            <div id="tenant-class-error" className={wzFieldError} role="alert">
              {errors.tenantClass}
            </div>
          ) : null}
        </div>

        <div className={wzRow}>
          <div className={clsx(wzField, wzRowField)}>
            <label className={wzLabel} htmlFor="timezone">
              Primary Timezone
            </label>
            <select
              id="timezone"
              className={wzInput}
              value={timezone}
              onChange={(e) => setTimezone(e.target.value)}
              aria-invalid={Boolean(errors.timezone)}
            >
              {TIMEZONES.map((tz) => (
                <option key={tz} value={tz}>
                  {tz}
                </option>
              ))}
            </select>
            {errors.timezone ? (
              <div className={wzFieldError} role="alert">
                {errors.timezone}
              </div>
            ) : null}
          </div>
          <div className={clsx(wzField, wzRowField)}>
            <label className={wzLabel} htmlFor="currency">
              Currency
            </label>
            <select
              id="currency"
              className={wzInput}
              value={currency}
              onChange={(e) => setCurrency(e.target.value)}
              aria-invalid={Boolean(errors.currency)}
            >
              {CURRENCIES.map((c) => (
                <option key={c} value={c}>
                  {c}
                </option>
              ))}
            </select>
            {errors.currency ? (
              <div className={wzFieldError} role="alert">
                {errors.currency}
              </div>
            ) : null}
          </div>
        </div>

        <div className={wzField}>
          <label className={wzLabel} htmlFor="website">
            Website <span className={wzHelp}>(optional)</span>
          </label>
          <input
            id="website"
            className={clsx(wzInput, errors.website && wzInputInvalid)}
            type="url"
            inputMode="url"
            autoComplete="url"
            placeholder="https://acmetutoring.com"
            value={website}
            onChange={(e) => setWebsite(e.target.value)}
            aria-invalid={Boolean(errors.website)}
            aria-describedby={errors.website ? 'website-error' : undefined}
          />
          {errors.website ? (
            <div id="website-error" className={wzFieldError} role="alert">
              {errors.website}
            </div>
          ) : null}
        </div>

        <button
          type="submit"
          className={clsx(wzBtn, wzBtnPrimary)}
          disabled={submitting}
        >
          {submitting ? 'Creating organization…' : 'Continue to Team Setup →'}
        </button>
      </form>
    </WizardShell>
  );
}
