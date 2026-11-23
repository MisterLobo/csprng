'use client';

import { useEffect, useRef, useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import {
  JourneyApiError,
  providerApi,
  type ProviderProfile,
} from '@/lib/provider-journey/api';
import { getCachedToken } from '@/lib/token-store';

const TIMEZONES = [
  'America/New_York',
  'America/Chicago',
  'America/Denver',
  'America/Los_Angeles',
  'Europe/London',
  'Europe/Paris',
];

/** Upper bound on the stored int32 minor amount (TKT-293k). */
const MAX_MINOR = 2147483647n;

/**
 * TKT-293k: parse a major-unit decimal string into integer minor units
 * (exponent 2, disclosed ISO-4217 default). Empty = explicit unset (null).
 * Refuses negatives, more than 2 fraction digits, non-numeric input, and
 * values above int32 max rather than rounding or silently wrapping.
 * Integer-string math (BigInt) avoids floating-point drift on the ×100.
 */
function majorToMinor(
  raw: string,
): { ok: true; minor: number | null } | { ok: false; error: string } {
  const text = raw.trim();
  if (text === '') return { ok: true, minor: null };
  if (!/^\d+(\.\d{1,2})?$/.test(text)) {
    return {
      ok: false,
      error:
        'Session price must be non-negative with at most 2 decimal places.',
    };
  }
  const [whole, frac = ''] = text.split('.');
  const minor = BigInt(whole) * 100n + BigInt(frac.padEnd(2, '0'));
  if (minor > MAX_MINOR) {
    return { ok: false, error: 'Session price is too large.' };
  }
  return { ok: true, minor: Number(minor) };
}

/** Format a stored minor amount for the major-unit input (2 fraction digits). */
function minorToMajor(minor: number | null | undefined): string {
  if (minor === null || minor === undefined) return '';
  const whole = Math.trunc(minor / 100);
  const frac = Math.abs(minor) % 100;
  return `${whole}.${String(frac).padStart(2, '0')}`;
}

/**
 * Provider profile form (TKT-331i wizard amendment).
 *
 * Extracted from `profile/page.tsx` so the `/provider/profile` route and
 * the provider-join wizard's final stage render the SAME form. Behaviour
 * is unchanged from the landed profile page: avatar is a file input with
 * a local object-URL preview only (`avatar_url` is never overwritten with
 * a blob: URL and the file is not sent on save — no storage upload
 * transport exists at HEAD), and the timezone defaults to the detected
 * local zone until a saved zone loads.
 */
export function ProfileForm({
  onSaved,
}: {
  /**
   * Fired after a successful save. The provider-join wizard uses it to
   * mark the profile stage done and enable the availability stage;
   * the standalone `/provider/profile` route omits it.
   */
  onSaved?: () => void;
}) {
  const [profile, setProfile] = useState<ProviderProfile>({
    display_name: '',
    bio: '',
    avatar_url: '',
    service_types: [],
    // Default to the detected local zone (booking-page pattern,
    // booking/page.tsx) until the saved profile loads; the load below
    // preserves a saved timezone and only falls back to this when the
    // server value is empty.
    timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
  });
  const [serviceTypesText, setServiceTypesText] = useState('');
  // TKT-293k: the price is edited in MAJOR units as text; the wire carries
  // integer minor units. Empty text = explicit unset (null on the PUT).
  const [priceText, setPriceText] = useState('');
  const [priceError, setPriceError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  // No storage upload transport (object store / signed URL) exists at HEAD
  // for avatar files, and `providerApi.saveProfile` only accepts the JSON
  // ProviderProfile. A chosen file is therefore previewed locally via an
  // object URL only; `avatar_url` is never overwritten with a blob: URL and
  // the file is not sent on save (see the deferred-save note in the form).
  const [avatarPreview, setAvatarPreview] = useState<string | null>(null);
  const [avatarFileName, setAvatarFileName] = useState<string | null>(null);
  const avatarPreviewRef = useRef<string | null>(null);

  // Server state (TanStack Query, TKT-331i zustand finish): the profile
  // GET/PUT. The bearer lives only in the in-memory token cache; after a
  // hard refresh it is null and the route redirects to the wizard
  // (profile/page.tsx) — never send an unauthenticated profile request,
  // it can only 401 (hence `enabled`).
  const bearer = getCachedToken();
  const profileQuery = useQuery({
    queryKey: ['provider', 'profile'],
    queryFn: () => providerApi.getProfile(bearer),
    enabled: Boolean(bearer),
  });
  const saveMutation = useMutation({
    mutationFn: (next: ProviderProfile) =>
      providerApi.saveProfile(next, bearer),
    onSuccess: (out) => {
      setProfile(out);
      setServiceTypesText((out.service_types ?? []).join(', '));
      setPriceText(minorToMajor(out.session_price_minor));
      setSaved(true);
      onSaved?.();
    },
  });
  const loading = profileQuery.isPending;
  const saving = saveMutation.isPending;
  const error = profileQuery.isError
    ? profileQuery.error instanceof JourneyApiError
      ? profileQuery.error.message
      : 'Unable to load profile.'
    : saveMutation.isError
      ? saveMutation.error instanceof JourneyApiError
        ? saveMutation.error.message
        : 'Unable to save profile.'
      : null;

  // Seed the form values from the server profile (once per load). The
  // saved timezone is preserved; the detected zone is only the fallback
  // when the server has none.
  const profileData = profileQuery.data;
  useEffect(() => {
    if (!profileData) return;
    setProfile({
      ...profileData,
      timezone:
        profileData.timezone ||
        Intl.DateTimeFormat().resolvedOptions().timeZone ||
        'UTC',
    });
    setServiceTypesText((profileData.service_types ?? []).join(', '));
    setPriceText(minorToMajor(profileData.session_price_minor));
  }, [profileData]);

  useEffect(() => {
    return () => {
      if (
        avatarPreviewRef.current &&
        typeof URL.revokeObjectURL === 'function'
      ) {
        URL.revokeObjectURL(avatarPreviewRef.current);
      }
    };
  }, []);

  function onAvatarChange(event: React.ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    if (!file) return;
    if (avatarPreviewRef.current && typeof URL.revokeObjectURL === 'function') {
      URL.revokeObjectURL(avatarPreviewRef.current);
    }
    const preview = URL.createObjectURL(file);
    avatarPreviewRef.current = preview;
    setAvatarPreview(preview);
    setAvatarFileName(file.name);
  }

  async function onSubmit(event: React.SyntheticEvent<HTMLFormElement>) {
    event.preventDefault();
    setSaved(false);
    setPriceError(null);
    const parsed = majorToMinor(priceText);
    if (!parsed.ok) {
      // Fail closed: a refused price makes NO save call.
      setPriceError(parsed.error);
      return;
    }
    const next: ProviderProfile = {
      ...profile,
      session_price_minor: parsed.minor,
      service_types: serviceTypesText
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean),
    };
    if (!bearer) {
      saveMutation.reset();
      return;
    }
    try {
      await saveMutation.mutateAsync(next);
    } catch {
      // Surfaced via `error` (from saveMutation) above.
    }
  }

  // The detected/saved zone may fall outside the curated list; include
  // it so the select always shows the current value.
  const timezoneOptions = TIMEZONES.includes(profile.timezone)
    ? TIMEZONES
    : [...TIMEZONES, profile.timezone];

  if (loading) {
    return (
      <div role="status" className="p-6">
        Loading profile
      </div>
    );
  }

  return (
    <main className="mx-auto max-w-2xl p-6">
      <h1 className="text-xl font-semibold">Provider Profile</h1>
      {error ? (
        <div role="alert" className="mt-3 text-sm text-red-600">
          {error}
        </div>
      ) : null}
      {saved ? (
        <div role="status" className="mt-3 text-sm text-green-600">
          Saved
        </div>
      ) : null}
      <form onSubmit={onSubmit} className="mt-4 space-y-4">
        <label className="block">
          <span>Display name</span>
          <input
            className="w-full border"
            value={profile.display_name}
            onChange={(e) =>
              setProfile({ ...profile, display_name: e.target.value })
            }
          />
        </label>
        <label className="block">
          <span>Bio</span>
          <textarea
            className="w-full border"
            value={profile.bio}
            onChange={(e) => setProfile({ ...profile, bio: e.target.value })}
          />
        </label>
        <label className="block">
          <span>Avatar</span>
          <input
            type="file"
            accept="image/*"
            className="w-full border"
            onChange={onAvatarChange}
          />
          {(avatarPreview ?? profile.avatar_url) ? (
            <img
              src={avatarPreview ?? profile.avatar_url}
              alt="Avatar preview"
              className="mt-2 h-16 w-16 object-cover"
            />
          ) : null}
          {avatarFileName ? <span>{avatarFileName}</span> : null}
          <span className="text-sm text-gray-500">
            Avatar upload is deferred — the chosen file is previewed locally
            only and is not saved yet.
          </span>
        </label>
        <label className="block">
          <span>Service types</span>
          <input
            className="w-full border"
            value={serviceTypesText}
            onChange={(e) => setServiceTypesText(e.target.value)}
          />
        </label>
        <label className="block">
          <span>Timezone</span>
          <select
            className="w-full border"
            value={profile.timezone}
            onChange={(e) =>
              setProfile({ ...profile, timezone: e.target.value })
            }
          >
            {timezoneOptions.map((tz) => (
              <option key={tz} value={tz}>
                {tz}
              </option>
            ))}
          </select>
        </label>
        <label className="block">
          <span>Session price</span>
          <input
            type="text"
            inputMode="decimal"
            className="w-full border"
            value={priceText}
            onChange={(e) => {
              setPriceText(e.target.value);
              setPriceError(null);
            }}
            aria-describedby={priceError ? 'session-price-error' : undefined}
          />
          <span className="text-sm text-gray-500">
            Major units (e.g. 12.50). Leave empty to unset; 0 is a free session.
          </span>
          {priceError ? (
            <span
              id="session-price-error"
              role="alert"
              className="mt-1 block text-sm text-red-600"
            >
              {priceError}
            </span>
          ) : null}
        </label>
        <button
          type="submit"
          disabled={saving}
          className="rounded border px-4 py-2"
        >
          {saving ? 'Saving' : 'Save profile'}
        </button>
      </form>
    </main>
  );
}
