'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useMemo, useState } from 'react';
import {
  JourneyApiError,
  providerApi,
  type AvailabilityBlock,
  type AvailabilityOverride,
} from '@/lib/provider-journey/api';
import { mintIdempotencyKey } from '@/lib/booking/idempotency';
import { getCachedToken } from '@/lib/token-store';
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
  const queryClient = useQueryClient();
  // Server state (TanStack Query, TKT-331i zustand finish): the
  // availability list. Writes invalidate the query, so a saved row only
  // reappears because the re-read after the mutation returned it.
  // The bearer lives only in the in-memory token cache; after a hard
  // refresh it is null and the route redirects to the wizard — never
  // send an unauthenticated availability request, it can only 401
  // (hence `enabled`, same discipline as ProfileForm).
  const bearer = getCachedToken();
  const availabilityQuery = useQuery({
    queryKey: ['provider', 'availability'],
    queryFn: () => providerApi.listAvailability(bearer),
    enabled: Boolean(bearer),
  });
  const blocks = availabilityQuery.data?.blocks ?? [];
  const overrides = availabilityQuery.data?.overrides ?? [];
  const loading = availabilityQuery.isPending;
  const reload = () => availabilityQuery.refetch();
  const invalidate = () =>
    queryClient.invalidateQueries({ queryKey: ['provider', 'availability'] });

  const blockMutation = useMutation({
    mutationFn: async (
      args:
        | { kind: 'create'; block: AvailabilityBlock }
        | { kind: 'update'; id: string; block: AvailabilityBlock }
        | { kind: 'delete'; id: string },
    ) => {
      const key = mintIdempotencyKey();
      if (args.kind === 'create')
        return providerApi.createBlock(args.block, bearer, key);
      if (args.kind === 'update')
        return providerApi.updateBlock(args.id, args.block, bearer, key);
      return providerApi.deleteBlock(args.id, bearer, key);
    },
    onSuccess: invalidate,
  });
  const overrideMutation = useMutation({
    mutationFn: async (
      args:
        | { kind: 'create'; override: AvailabilityOverride }
        | { kind: 'update'; id: string; override: AvailabilityOverride }
        | { kind: 'delete'; id: string },
    ) => {
      const key = mintIdempotencyKey();
      if (args.kind === 'create')
        return providerApi.createOverride(args.override, bearer, key);
      if (args.kind === 'update')
        return providerApi.updateOverride(args.id, args.override, bearer, key);
      return providerApi.deleteOverride(args.id, bearer, key);
    },
    onSuccess: invalidate,
  });
  const saving = blockMutation.isPending;
  const savingOverride = overrideMutation.isPending;
  const mutationError = blockMutation.error ?? overrideMutation.error;
  const error = availabilityQuery.isError
    ? availabilityQuery.error instanceof JourneyApiError
      ? availabilityQuery.error.message
      : 'Unable to load availability.'
    : mutationError
      ? mutationError instanceof JourneyApiError
        ? mutationError.message
        : 'Unable to save.'
      : null;

  const [editingId, setEditingId] = useState<string | null>(null);
  const [form, setForm] = useState<AvailabilityBlock>(emptyBlock());
  const [overrideForm, setOverrideForm] =
    useState<AvailabilityOverride>(emptyOverride());
  const [editingOverrideId, setEditingOverrideId] = useState<string | null>(
    null,
  );
  const [bookings] = useState<BookingsRegionState>({ status: 'unavailable' });

  async function onSubmit(event: React.SyntheticEvent<HTMLFormElement>) {
    event.preventDefault();
    try {
      if (editingId) {
        await blockMutation.mutateAsync({
          kind: 'update',
          id: editingId,
          block: { ...form, id: editingId },
        });
      } else {
        await blockMutation.mutateAsync({ kind: 'create', block: form });
      }
      setForm(emptyBlock());
      setEditingId(null);
    } catch {
      // Surfaced via `error` (from blockMutation) above; invalidation
      // (onSuccess) performs the re-read.
    }
  }

  function onEdit(block: AvailabilityBlock) {
    setEditingId(block.id ?? null);
    setForm({ ...block });
  }

  async function onDelete(id?: string) {
    if (!id) return;
    try {
      await blockMutation.mutateAsync({ kind: 'delete', id });
    } catch {
      // Surfaced via `error` (from blockMutation) above.
    }
  }

  async function onOverrideSubmit(
    event: React.SyntheticEvent<HTMLFormElement>,
  ) {
    event.preventDefault();
    try {
      if (editingOverrideId) {
        await overrideMutation.mutateAsync({
          kind: 'update',
          id: editingOverrideId,
          override: { ...overrideForm, id: editingOverrideId },
        });
      } else {
        await overrideMutation.mutateAsync({
          kind: 'create',
          override: overrideForm,
        });
      }
      setOverrideForm(emptyOverride());
      setEditingOverrideId(null);
    } catch {
      // Surfaced via `error` (from overrideMutation) above; invalidation
      // (onSuccess) performs the re-read.
    }
  }

  function onEditOverride(ov: AvailabilityOverride) {
    setEditingOverrideId(ov.id ?? null);
    setOverrideForm({ ...ov });
  }

  async function onDeleteOverride(id?: string) {
    if (!id) return;
    try {
      await overrideMutation.mutateAsync({ kind: 'delete', id });
    } catch {
      // Surfaced via `error` (from overrideMutation) above.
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
