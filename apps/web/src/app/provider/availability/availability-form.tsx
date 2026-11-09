'use client';

import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  JourneyApiError,
  providerApi,
  type AvailabilityBlock,
  type AvailabilityOverride,
} from '@/lib/provider-journey/api';
import { mintIdempotencyKey } from '@/lib/booking/idempotency';
import {
  displayBlockWindow,
  displayOverrideWindow,
  providerTimezone,
} from './time-display';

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

/**
 * The engine has no provider bookings read endpoint yet (TKT-155a AC4 — see
 * the ticket Decision log). These constants are the honest label for the
 * read-only region; the region renders them, and a test asserts the region
 * never claims bookings data it could not fetch.
 */
const BOOKINGS_SOURCE_HINT =
  'Booking hold and refund state is not served by an endpoint yet.';

interface BookingsRegionState {
  /** The only state this console can honestly hold: no data source. */
  status: 'unavailable';
}

/**
 * Provider availability console (TKT-331i wizard amendment).
 *
 * Extracted from `availability/page.tsx` so the `/provider/availability`
 * route and the provider-join wizard's final stage render the SAME form.
 * Behaviour is unchanged from the landed availability page: weekly
 * blocks + overrides CRUD through `providerApi`, re-read after every
 * mutation, and the read-only bookings region that honestly states its
 * data source is unavailable (TKT-155a).
 */
export function AvailabilityForm() {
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
  const [bookings] = useState<BookingsRegionState>({ status: 'unavailable' });

  const reload = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const data = await providerApi.listAvailability();
      setBlocks(data.blocks ?? []);
      setOverrides(data.overrides ?? []);
      // AC1/AC2: persistence is evidenced by re-reading the saved rows. The
      // console is not a mock surface — a saved row only reappears because the
      // GET issued after the mutation returned it.
      return data;
    } catch (err) {
      setError(
        err instanceof JourneyApiError
          ? err.message
          : 'Unable to load availability.',
      );
      return null;
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void reload();
  }, [reload]);

  async function onSubmit(event: React.SyntheticEvent<HTMLFormElement>) {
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

  async function onOverrideSubmit(
    event: React.SyntheticEvent<HTMLFormElement>,
  ) {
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

  const blockValidation = useMemo(
    () => displayBlockWindow(form.start_local, form.end_local),
    [form.start_local, form.end_local],
  );

  if (loading) {
    return (
      <main className="mx-auto max-w-3xl p-6">
        <h1 className="text-xl font-semibold">Availability</h1>
        <div
          role="status"
          className="mt-4"
          aria-label="Loading availability"
          aria-busy="true"
        >
          <div className="skeleton" data-testid="skeleton">
            <span className="sr-only">Loading availability…</span>
            <div className="h-4 w-1/2 animate-pulse rounded bg-gray-200" />
            <div className="mt-2 h-4 w-1/3 animate-pulse rounded bg-gray-200" />
          </div>
        </div>
      </main>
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
          {error}{' '}
          <button
            type="button"
            onClick={() => void reload()}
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
            <p>No weekly blocks yet.</p>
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
                data-testid="block-row"
              >
                <span aria-label={`Block ${block.name}`}>
                  {DAYS[block.day_of_week]} {block.start_local}–
                  {block.end_local}{' '}
                  <span className="tz-label">{block.timezone}</span>
                </span>
                <span className="flex gap-2">
                  <button
                    type="button"
                    onClick={() => onEdit(block)}
                    aria-label={`Edit block ${block.name}`}
                  >
                    Edit
                  </button>
                  <button
                    type="button"
                    onClick={() => void onDelete(block.id)}
                    aria-label={`Delete block ${block.name}`}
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
              aria-invalid={blockValidation === null}
              aria-describedby={
                blockValidation === null ? 'block-window-error' : undefined
              }
            />
          </label>
          <label className="block">
            <span>End</span>
            <input
              type="time"
              value={form.end_local}
              onChange={(e) => setForm({ ...form, end_local: e.target.value })}
              aria-label="End time"
              aria-invalid={blockValidation === null}
              aria-describedby={
                blockValidation === null ? 'block-window-error' : undefined
              }
            />
          </label>
          {blockValidation === null ? (
            <p
              id="block-window-error"
              role="alert"
              className="text-sm text-red-600"
            >
              Start and end must be valid 24-hour times (HH:MM).
            </p>
          ) : null}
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
            <p>No overrides yet.</p>
            <button
              type="button"
              onClick={() => setOverrideForm(emptyOverride())}
            >
              Add your first override
            </button>
          </div>
        ) : (
          <ul className="mt-4 space-y-2">
            {overrides.map((ov) => {
              const tz = providerTimezone(ov.timezone);
              const window = displayOverrideWindow(
                {
                  startUtc: ov.start_date as never,
                  endUtc: ov.end_date as never,
                },
                tz,
              );
              return (
                <li
                  key={ov.id}
                  className="flex items-center justify-between border p-2"
                  data-testid="override-row"
                >
                  <span>
                    {ov.is_blocking ? 'Blocking' : 'Non-blocking'} override:{' '}
                    {window ? window.range : (ov.reason ?? 'Override')}{' '}
                    <span className="tz-label">({window?.timezone ?? tz})</span>
                  </span>
                  <span className="flex gap-2">
                    <button
                      type="button"
                      onClick={() => onEditOverride(ov)}
                      aria-label={`Edit override ${ov.id ?? ''}`}
                    >
                      Edit
                    </button>
                    <button
                      type="button"
                      onClick={() => void onDeleteOverride(ov.id)}
                      aria-label={`Delete override ${ov.id ?? ''}`}
                    >
                      Delete
                    </button>
                  </span>
                </li>
              );
            })}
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
          <label className="block">
            <span>Start (UTC)</span>
            <input
              type="text"
              value={overrideForm.start_date}
              onChange={(e) =>
                setOverrideForm({
                  ...overrideForm,
                  start_date: e.target.value,
                })
              }
              aria-label="Override start"
            />
          </label>
          <label className="block">
            <span>End (UTC)</span>
            <input
              type="text"
              value={overrideForm.end_date}
              onChange={(e) =>
                setOverrideForm({
                  ...overrideForm,
                  end_date: e.target.value,
                })
              }
              aria-label="Override end"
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
        {bookings.status === 'unavailable' ? (
          <div
            className="empty-state"
            role="status"
            data-testid="bookings-region"
          >
            <p>{BOOKINGS_SOURCE_HINT}</p>
            <p className="text-sm text-gray-500">
              Booking hold and refund consequences can be shown here once the
              engine exposes a provider bookings read endpoint. Display only —
              this console never transitions booking state.
            </p>
          </div>
        ) : null}
      </section>
    </main>
  );
}
