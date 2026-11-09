'use client';

import { useEffect, useRef, useState } from 'react';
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

export default function ProviderProfilePage() {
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
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  // No storage upload transport (object store / signed URL) exists at HEAD
  // for avatar files, and `providerApi.saveProfile` only accepts the JSON
  // ProviderProfile. A chosen file is therefore previewed locally via an
  // object URL only; `avatar_url` is never overwritten with a blob: URL and
  // the file is not sent on save (see the deferred-save note in the form).
  const [avatarPreview, setAvatarPreview] = useState<string | null>(null);
  const [avatarFileName, setAvatarFileName] = useState<string | null>(null);
  const avatarPreviewRef = useRef<string | null>(null);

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

  useEffect(() => {
    let active = true;
    async function load() {
      setLoading(true);
      setError(null);
      try {
        const data = await providerApi.getProfile();
        if (!active) return;
        // Preserve the saved timezone; the detected zone is only the
        // fallback when the server has none.
        setProfile({
          ...data,
          timezone:
            data.timezone ||
            Intl.DateTimeFormat().resolvedOptions().timeZone ||
            'UTC',
        });
        setServiceTypesText((data.service_types ?? []).join(', '));
      } catch (err) {
        if (!active) return;
        setError(
          err instanceof JourneyApiError
            ? err.message
            : 'Unable to load profile.',
        );
      } finally {
        if (active) setLoading(false);
      }
    }
    load();
    return () => {
      active = false;
    };
  }, []);

  // TKT-051o (Plan step 3): one-time provider long-term key provisioning.
  //
  // The provider client generates the keypair and posts the wrapped
  // material via `provisionProviderKeys`
  // (`apps/web/src/lib/crk/provision-provider-keys.ts`), which the
  // post-join ceremony surface invokes once the CRK is available.
  // The one-time check is `isProviderKeyProvisioned` there — skip ONLY on a
  // valid 32 B pubkey; the two-byte `'[]'` default is NOT provisioned.
  //
  // Best-effort and fail-closed BY CONSTRUCTION (mirrors the post-join
  // ceremony gate): this surface holds no CRK handle — the CRK exists only
  // inside the identity ceremony's call frame and is dropped after the
  // birth — and no own-row pubkey source (the gateway pubkey reads need a
  // caller-named provider id, which this request must never carry). So the
  // trigger defers rather than minting a CRK on the side (ticket Risk:
  // CRK availability). A hard refresh wipes the in-memory bearer the same
  // way the post-join gate does; the provisioning then stays deferred,
  // exactly as a deferred store write does. The decision and its reasoning
  // are recorded in the TKT-051o decision log (2026-11-04).
  useEffect(() => {
    if (!getCachedToken()) return;
  }, []);

  async function onSubmit(event: React.SyntheticEvent<HTMLFormElement>) {
    event.preventDefault();
    setSaving(true);
    setError(null);
    setSaved(false);
    const next: ProviderProfile = {
      ...profile,
      service_types: serviceTypesText
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean),
    };
    try {
      const out = await providerApi.saveProfile(next);
      setProfile(out);
      setServiceTypesText((out.service_types ?? []).join(', '));
      setSaved(true);
    } catch (err) {
      setError(
        err instanceof JourneyApiError
          ? err.message
          : 'Unable to save profile.',
      );
    } finally {
      setSaving(false);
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
