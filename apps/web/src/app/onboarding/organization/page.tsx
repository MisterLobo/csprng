'use client';

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useRouter } from 'next/navigation';
import { JourneyApiError, tenantJourneyApi } from '@/lib/tenant-journey/api';
import { getBootstrapCredential } from '@/lib/tenant-journey/bootstrap-credential';
import { authApi } from '@/lib/auth/api';
import { loadCryptoBackend } from '@/lib/crk/wasm-crypto';
import { bytesToBase64, runPostEnrollmentCeremony } from '@/lib/crk/ceremony';
import {
  isWrappedBlobHandoff,
  stageCrkHandoff,
  takeEnrollmentExportKey,
  takeStagedCrkHandoff,
} from '@/lib/crk/handoff';
import {
  isValidSlug,
  slugify,
  suggestSlug,
  validateOrgForm,
  type OrgFormErrors,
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

/**
 * Placeholder `rootKEK` for the enrollment ceremony (TKT-125l).
 *
 * The OPAQUE-export → `rootKEK` construction is still UNPINNED
 * (TKT-070 / ADR-017; `deriveRootKekFromOpaqueExport` throws
 * `CRK_ROOTKEK_UNPINNED`), so the caller passes a placeholder and the
 * server stores the resulting wrap opaquely. A placeholder-rootKEK wrap
 * is harmless to the server; the login unwrap failing on it is
 * TKT-125e/i's concern once the pin lands (ticket decision log,
 * 2026-10-09). Gating the wiring on the pin would strand it again.
 */
const PLACEHOLDER_ROOT_KEK = new Uint8Array(32);

/**
 * TKT-125l: run the CRK ceremony with the REAL tenant context and store
 * the wrapped bundle, after `CreateTenant` resolves.
 *
 * WHY here and not on the register page: at enroll-finish the bootstrap
 * credential is UNBOUND, the response carries `tenant_id: ''`, and no
 * tenant `users` row exists — the ceremony throws on empty context, a
 * store on an unbound credential reads as the generic denial, and the
 * writer is UPDATE-only so a missing row denies (TKT-125k RISK-1). The
 * real tenantId exists only after the wizard's tenant step
 * (`createTenant` → `res.id`), and by then the credential is bound
 * (`jti → tenants.id`, TKT-080).
 *
 * Every failure — missing staged export key, absent credential, identity
 * read, ceremony, store, network — is swallowed: the organization step's
 * success never depends on the write, and the user proceeds to the team
 * step. A failed write leaves the user able to log in and re-run later.
 */
async function runPostTenantCeremonyAndStore(tenantId: string): Promise<void> {
  try {
    // The export key + `sub` staged at registration (in-memory only).
    // Absent (reload, or enroll-finish carried no export key) → skip.
    const stagedExportKey = takeEnrollmentExportKey();
    if (!stagedExportKey) return;

    const bearer = getBootstrapCredential();
    if (!bearer) return;

    // `user_id` comes from the named identity-read surface (TKT-125n) —
    // never a literal, never derivable client-side (it is a server-side
    // v5 over the anchor id + tenant scope).
    const identity = await authApi.fetchCallerIdentity(bearer);

    const backend = await loadCryptoBackend();

    // Fresh 32 B CSPRNG salt per tenant (non-secret). The SAME value must
    // reach the ceremony and the store — a different salt produces a
    // `wrapped_rootkek` blob that cannot unwrap.
    const rootKekWrapSalt = backend.random32();

    await runPostEnrollmentCeremony(
      backend,
      stagedExportKey.exportKey,
      PLACEHOLDER_ROOT_KEK,
      { tenantId, sub: stagedExportKey.sub },
      rootKekWrapSalt,
    );

    // The ceremony staged the handoff WITHOUT the salt (ceremony.ts is
    // another lane's file). Compose the salt in and re-stage so
    // `takeStagedCrkHandoff()` carries it to the store.
    const handoff = takeStagedCrkHandoff();
    if (!handoff) return;
    stageCrkHandoff({
      ...handoff,
      rootKekWrapSalt: bytesToBase64(rootKekWrapSalt),
    });

    // Re-read the re-staged handoff so the POST carries the ceremony's
    // blobs and the salt it actually consumed.
    const salted = takeStagedCrkHandoff();
    if (!salted?.rootKekWrapSalt) return;
    // `wrappedCrk` is a union: a produced blob, or a `PendingPinHandoff`
    // marker for a wrap whose AAD purpose token is still UNPINNED. A
    // pending-pin slot carries no bytes — there is nothing storable, so
    // the write is skipped rather than fabricated.
    if (!isWrappedBlobHandoff(salted.wrappedCrk)) return;

    await authApi.storeWrappedKeys(
      {
        user_id: identity.user_id,
        wrapped_crk: salted.wrappedCrk.ctB64,
        wrapped_crk_nonce: salted.wrappedCrk.nonceB64,
        wrapped_rootkek: salted.wrappedRootKek.ctB64,
        wrapped_rootkek_nonce: salted.wrappedRootKek.nonceB64,
        rootkek_wrap_salt: salted.rootKekWrapSalt,
      },
      bearer,
    );
  } catch {
    // Deferred: the write is best-effort until the rootKEK pin lands.
    // The wizard continues to the team step regardless.
  }
}

export default function OrganizationStep() {
  const router = useRouter();
  const [name, setName] = useState('');
  const [slugTouched, setSlugTouched] = useState(false);
  const [slug, setSlug] = useState('');
  const [adminEmail, setAdminEmail] = useState('');
  const [industry, setIndustry] = useState('Tutoring');
  const [timezone, setTimezone] = useState('America/New_York');
  const [currency, setCurrency] = useState('USD');
  const [website, setWebsite] = useState('');
  const [errors, setErrors] = useState<OrgFormErrors>({});
  const [slugState, setSlugState] = useState<SlugState>({ kind: 'idle' });
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const checkSeq = useRef(0);

  const normalizedSlug = useMemo(() => slug.trim().toLowerCase(), [slug]);

  const onNameChange = useCallback(
    (value: string) => {
      setName(value);
      if (!slugTouched) setSlug(slugify(value));
    },
    [slugTouched],
  );

  // Live availability check (debounced; local rule gates the request).
  useEffect(() => {
    if (!isValidSlug(normalizedSlug)) {
      setSlugState({ kind: 'idle' });
      return;
    }
    const seq = ++checkSeq.current;
    setSlugState({ kind: 'checking' });
    const timer = setTimeout(async () => {
      const controller = new AbortController();
      try {
        const res = await tenantJourneyApi.slugAvailable(
          normalizedSlug,
          controller.signal,
        );
        if (checkSeq.current !== seq) return;
        setSlugState(
          res.available
            ? { kind: 'available' }
            : { kind: 'taken', suggestion: suggestSlug(normalizedSlug) },
        );
      } catch (err) {
        if (checkSeq.current !== seq) return;
        if (err instanceof DOMException && err.name === 'AbortError') return;
        if (err instanceof JourneyApiError && err.isBackendAbsent) {
          setSlugState({
            kind: 'error',
            message:
              'Could not check availability — server unreachable. You can still continue; the slug is confirmed on submit.',
          });
        } else {
          setSlugState({ kind: 'idle' });
        }
      }
    }, 400);
    return () => clearTimeout(timer);
  }, [normalizedSlug]);

  async function onSubmit(event: React.FormEvent) {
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
        },
        {
          bearer: getBootstrapCredential(),
          idempotencyKey: stableIdempotencyKey(normalizedSlug, 'create'),
        },
      );
      saveWizardDraft({
        slug: res.slug,
        tenantId: res.id,
        name: res.name,
        adminEmail: adminEmail.trim(),
      });
      // TKT-125l: the CRK ceremony + wrapped-key store run here, with
      // the real tenantId from `CreateTenant` and the bound bootstrap
      // credential. Best-effort — every failure is swallowed inside, so
      // the organization step's success never depends on the write and
      // the wizard continues to the team step either way.
      await runPostTenantCeremonyAndStore(res.id);
      router.push(`/onboarding/team?slug=${encodeURIComponent(res.slug)}`);
    } catch (err) {
      setSubmitError(friendlySubmitError(err));
      if (err instanceof JourneyApiError && err.code === 'slug_taken') {
        setSlugState({
          kind: 'taken',
          suggestion: suggestSlug(normalizedSlug),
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
