'use client';

import { useEffect, useState } from 'react';
import {
  JourneyApiError,
  providerApi,
  type AvailabilityBlock,
} from '@/lib/provider-journey/api';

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

export default function ProviderAvailabilityPage() {
  const [blocks, setBlocks] = useState<AvailabilityBlock[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [form, setForm] = useState<AvailabilityBlock>(emptyBlock());

  async function reload() {
    setLoading(true);
    setError(null);
    try {
      const data = await providerApi.listBlocks();
      setBlocks(data);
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
    try {
      if (editingId) {
        await providerApi.updateBlock(editingId, { ...form, id: editingId });
      } else {
        await providerApi.createBlock(form);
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
    try {
      await providerApi.deleteBlock(id);
      await reload();
    } catch (err) {
      setError(
        err instanceof JourneyApiError
          ? err.message
          : 'Unable to delete block.',
      );
    }
  }

  if (loading) {
    return (
      <div role="status" className="p-6">
        Loading availability
      </div>
    );
  }

  return (
    <main className="mx-auto max-w-3xl p-6">
      <h1 className="text-xl font-semibold">Availability</h1>
      {error ? (
        <div role="alert" className="mt-3 text-sm text-red-600">
          {error}
        </div>
      ) : null}
      <ul className="mt-4 space-y-2">
        {blocks.map((block) => (
          <li
            key={block.id}
            className="flex items-center justify-between border p-2"
          >
            <span>
              {DAYS[block.day_of_week]} {block.start_local}-{block.end_local}
            </span>
            <span className="flex gap-2">
              <button type="button" onClick={() => onEdit(block)}>
                Edit
              </button>
              <button type="button" onClick={() => onDelete(block.id)}>
                Delete
              </button>
            </span>
          </li>
        ))}
      </ul>
      <form onSubmit={onSubmit} className="mt-6 space-y-4">
        <label className="block">
          <span>Name</span>
          <input
            className="w-full border"
            value={form.name}
            onChange={(e) => setForm({ ...form, name: e.target.value })}
          />
        </label>
        <label className="block">
          <span>Day</span>
          <select
            value={form.day_of_week}
            onChange={(e) =>
              setForm({ ...form, day_of_week: Number(e.target.value) })
            }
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
            onChange={(e) => setForm({ ...form, start_local: e.target.value })}
          />
        </label>
        <label className="block">
          <span>End</span>
          <input
            type="time"
            value={form.end_local}
            onChange={(e) => setForm({ ...form, end_local: e.target.value })}
          />
        </label>
        <label className="block">
          <span>Timezone</span>
          <select
            value={form.timezone}
            onChange={(e) => setForm({ ...form, timezone: e.target.value })}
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
          />
        </label>
        <button
          type="submit"
          disabled={saving}
          className="rounded border px-4 py-2"
        >
          {editingId ? 'Update block' : 'Add block'}
        </button>
      </form>
    </main>
  );
}
