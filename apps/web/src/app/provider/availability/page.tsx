'use client';

import { useEffect, useState } from 'react';
import {
  JourneyApiError,
  providerApi,
  type AvailabilityBlock,
  type AvailabilityOverride,
} from '@/lib/provider-journey/api';
import { mintIdempotencyKey } from '@/lib/booking/idempotency';

const DAYS = [
  'Monday',
  'Tuesday',
  'Wednesday',
  'Thursday',
  'Friday',
  'Saturday',
  'Sunday',
];
const TIMEZONES = [
  'America/New_York',
  'America/Chicago',
  'America/Denver',
  'America/Los_Angeles',
  'Europe/London',
  'Europe/Paris',
];

const emptyBlock = (): AvailabilityBlock => ({
  name: '',
  day_of_week: 0,
  start_local: '09:00',
  end_local: '17:00',
  timezone: 'America/New_York',
  buffer_minutes: 0,
  is_active: true,
});

const emptyOverride = (): AvailabilityOverride => ({
  start_date: '',
  end_date: '',
  timezone: 'America/New_York',
  is_blocking: true,
  reason: null,
});

export default function ProviderAvailabilityPage() {
  const [blocks, setBlocks] = useState<AvailabilityBlock[]>([]);
  const [overrides, setOverrides] = useState<AvailabilityOverride[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [form, setForm] = useState<AvailabilityBlock>(emptyBlock());
  const [overrideForm, setOverrideForm] =
    useState<AvailabilityOverride>(emptyOverride());
  const [editingOverrideId, setEditingOverrideId] = useState<string | null>(
    null,
  );
  const [savingOverride, setSavingOverride] = useState(false);
  const [heldBookings] = useState<
    { id: string; state: string; refundHint: string }[]
  >([]);

  async function reload() {
    setLoading(true);
    setError(null);
    try {
      const data = await providerApi.listAvailability();
      setBlocks(data.blocks ?? []);
      setOverrides(data.overrides ?? []);
    } catch (err) {
      setError(
        err instanceof JourneyApiError
          ? err.message
          : 'Unable to load availability.',
      );
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    reload();
  }, []);

  async function onSubmit(event: React.FormEvent) {
    event.preventDefault();
    setSaving(true);
    setError(null);
    const key = mintIdempotencyKey();
    try {
      if (editingId) {
        await providerApi.updateBlock(
          editingId,
          { ...form, id: editingId },
          key,
        );
      } else {
        await providerApi.createBlock(form, key);
      }
      setForm(emptyBlock());
      setEditingId(null);
      await reload();
    } catch (err) {
      setError(
        err instanceof JourneyApiError ? err.message : 'Unable to save block.',
      );
    } finally {
      setSaving(false);
    }
  }

  function onEdit(block: AvailabilityBlock) {
    setEditingId(block.id ?? null);
    setForm({ ...block });
  }

  async function onDelete(id?: string) {
    if (!id) return;
    setError(null);
    const key = mintIdempotencyKey();
    try {
      await providerApi.deleteBlock(id, key);
      await reload();
    } catch (err) {
      setError(
        err instanceof JourneyApiError
          ? err.message
          : 'Unable to delete block.',
      );
    }
  }

  async function onOverrideSubmit(event: React.FormEvent) {
    event.preventDefault();
    setSavingOverride(true);
    setError(null);
    const key = mintIdempotencyKey();
    try {
      if (editingOverrideId) {
        await providerApi.updateOverride(
          editingOverrideId,
          { ...overrideForm, id: editingOverrideId },
          key,
        );
      } else {
        await providerApi.createOverride(overrideForm, key);
      }
      setOverrideForm(emptyOverride());
      setEditingOverrideId(null);
      await reload();
    } catch (err) {
      setError(
        err instanceof JourneyApiError
          ? err.message
          : 'Unable to save override.',
      );
    } finally {
      setSavingOverride(false);
    }
  }

  function onEditOverride(ov: AvailabilityOverride) {
    setEditingOverrideId(ov.id ?? null);
    setOverrideForm({ ...ov });
  }

  async function onDeleteOverride(id?: string) {
    if (!id) return;
    setError(null);
    const key = mintIdempotencyKey();
    try {
      await providerApi.deleteOverride(id, key);
      await reload();
    } catch (err) {
      setError(
        err instanceof JourneyApiError
          ? err.message
          : 'Unable to delete override.',
      );
    }
  }

  if (loading) {
    return (
      <div role="status" className="p-6" aria-label="Loading availability">
        <div className="skeleton" data-testid="skeleton">
          Loading availability skeleton
        </div>
      </div>
    );
  }

  return (
    <main
      className="mx-auto max-w-3xl p-6"
      aria-labelledby="availability-heading"
    >
      <h1 id="availability-heading" className="text-xl font-semibold">
        Availability
      </h1>
      {error ? (
        <div role="alert" className="mt-3 text-sm text-red-600">
          {error}
          <button
            type="button"
            onClick={reload}
            aria-label="Retry loading availability"
          >
            Retry
          </button>
        </div>
      ) : null}

      {/* Blocks section */}
      <section aria-labelledby="blocks-heading">
        <h2 id="blocks-heading">Weekly blocks</h2>
        {blocks.length === 0 ? (
          <div className="empty-state" role="status">
            <p>Empty state: no blocks yet.</p>
            <button type="button" onClick={() => setForm(emptyBlock())}>
              Add your first block
            </button>
          </div>
        ) : (
          <ul className="mt-4 space-y-2">
            {blocks.map((block) => (
              <li
                key={block.id}
                className="flex items-center justify-between border p-2"
              >
                <span aria-label={`Block ${block.name}`}>
                  {DAYS[block.day_of_week]} {block.start_local}-
                  {block.end_local}{' '}
                  <span className="tz-label">{block.timezone}</span>
                </span>
                <span className="flex gap-2">
                  <button
                    type="button"
                    onClick={() => onEdit(block)}
                    aria-label="Edit"
                  >
                    Edit
                  </button>
                  <button
                    type="button"
                    onClick={() => onDelete(block.id)}
                    aria-label="Delete"
                  >
                    Delete
                  </button>
                </span>
              </li>
            ))}
          </ul>
        )}

        <form onSubmit={onSubmit} className="mt-6 space-y-4">
          <label className="block">
            <span>Name</span>
            <input
              className="w-full border"
              value={form.name}
              onChange={(e) => setForm({ ...form, name: e.target.value })}
              aria-label="Block name"
            />
          </label>
          <label className="block">
            <span>Day</span>
            <select
              value={form.day_of_week}
              onChange={(e) =>
                setForm({ ...form, day_of_week: Number(e.target.value) })
              }
              aria-label="Day of week"
            >
              {DAYS.map((day, index) => (
                <option key={day} value={index}>
                  {day}
                </option>
              ))}
            </select>
          </label>
          <label className="block">
            <span>Start</span>
            <input
              type="time"
              value={form.start_local}
              onChange={(e) =>
                setForm({ ...form, start_local: e.target.value })
              }
              aria-label="Start time"
            />
          </label>
          <label className="block">
            <span>End</span>
            <input
              type="time"
              value={form.end_local}
              onChange={(e) => setForm({ ...form, end_local: e.target.value })}
              aria-label="End time"
            />
          </label>
          <label className="block">
            <span>Timezone</span>
            <select
              value={form.timezone}
              onChange={(e) => setForm({ ...form, timezone: e.target.value })}
              aria-label="Timezone"
            >
              {TIMEZONES.map((tz) => (
                <option key={tz} value={tz}>
                  {tz}
                </option>
              ))}
            </select>
          </label>
          <label className="block">
            <span>Buffer minutes</span>
            <input
              type="number"
              value={form.buffer_minutes}
              onChange={(e) =>
                setForm({ ...form, buffer_minutes: Number(e.target.value) })
              }
              aria-label="Buffer minutes"
            />
          </label>
          <button
            type="submit"
            disabled={saving}
            className="rounded border px-4 py-2"
            aria-label={editingId ? 'Update block' : 'Add block'}
          >
            {editingId ? 'Update block' : 'Add block'}
          </button>
        </form>
      </section>

      {/* Overrides section */}
      <section aria-labelledby="overrides-heading">
        <h2 id="overrides-heading">Overrides</h2>
        {overrides.length === 0 ? (
          <div className="empty-state" role="status">
            <p>Empty state: no overrides yet.</p>
            <button
              type="button"
              onClick={() => setOverrideForm(emptyOverride())}
            >
              Add your first override
            </button>
          </div>
        ) : (
          <ul className="mt-4 space-y-2">
            {overrides.map((ov) => (
              <li
                key={ov.id}
                className="flex items-center justify-between border p-2"
              >
                <span>
                  {ov.is_blocking ? 'Blocking' : 'Non-blocking'} override:{' '}
                  {ov.reason ?? 'Override'} (
                  {new Intl.DateTimeFormat('en-US', {
                    timeZone: ov.timezone,
                    dateStyle: 'medium',
                  }).format(new Date(ov.start_date))}
                  {' – '}
                  {new Intl.DateTimeFormat('en-US', {
                    timeZone: ov.timezone,
                    dateStyle: 'medium',
                  }).format(new Date(ov.end_date))}
                  )
                </span>
                <span className="flex gap-2">
                  <button
                    type="button"
                    onClick={() => onEditOverride(ov)}
                    aria-label="Edit"
                  >
                    Edit
                  </button>
                  <button
                    type="button"
                    onClick={() => onDeleteOverride(ov.id)}
                    aria-label="Delete"
                  >
                    Delete
                  </button>
                </span>
              </li>
            ))}
          </ul>
        )}

        <form onSubmit={onOverrideSubmit} className="mt-6 space-y-4">
          <label className="block">
            <span>Reason</span>
            <input
              className="w-full border"
              value={overrideForm.reason ?? ''}
              onChange={(e) =>
                setOverrideForm({ ...overrideForm, reason: e.target.value })
              }
              aria-label="Override reason"
            />
          </label>
          <label className="block">
            <span>Blocking</span>
            <input
              type="checkbox"
              checked={overrideForm.is_blocking}
              onChange={(e) =>
                setOverrideForm({
                  ...overrideForm,
                  is_blocking: e.target.checked,
                })
              }
              aria-label="Blocking override"
            />
          </label>
          <button
            type="submit"
            disabled={savingOverride}
            className="rounded border px-4 py-2"
            aria-label={editingOverrideId ? 'Update override' : 'Add override'}
          >
            {editingOverrideId ? 'Update override' : 'Add override'}
          </button>
        </form>
      </section>

      {/* Hold/refund visibility (read-only) */}
      <section aria-labelledby="bookings-heading">
        <h2 id="bookings-heading">Bookings (hold/refund state, read-only)</h2>
        {heldBookings.length === 0 ? (
          <div className="empty-state" role="status">
            <p>Empty state: no bookings yet.</p>
          </div>
        ) : (
          <ul className="mt-4 space-y-2">
            {heldBookings.map((b) => (
              <li key={b.id} className="border p-2">
                <span>{b.state}</span>
                <span className="text-sm text-gray-500">{b.refundHint}</span>
              </li>
            ))}
          </ul>
        )}
      </section>
    </main>
  );
}
