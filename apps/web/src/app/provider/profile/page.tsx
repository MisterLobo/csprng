'use client';

import { useEffect, useState } from 'react';
import {
  JourneyApiError,
  providerApi,
  type ProviderProfile,
} from '@/lib/provider-journey/api';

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
    timezone: 'America/New_York',
  });
  const [serviceTypesText, setServiceTypesText] = useState('');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    let active = true;
    async function load() {
      setLoading(true);
      setError(null);
      try {
        const data = await providerApi.getProfile();
        if (!active) return;
        setProfile(data);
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

  async function onSubmit(event: React.FormEvent) {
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
            className="w-full border"
            value={profile.avatar_url}
            onChange={(e) =>
              setProfile({ ...profile, avatar_url: e.target.value })
            }
          />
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
            {TIMEZONES.map((tz) => (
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
