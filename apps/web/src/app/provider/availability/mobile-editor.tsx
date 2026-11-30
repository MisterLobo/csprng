'use client';

import { useEffect, useState } from 'react';
import {
  JourneyApiError,
  providerApi,
  type AvailabilityBlock,
} from '@/lib/provider-journey/api';
import { mintIdempotencyKey } from '@/lib/booking/idempotency';
import { getCachedToken } from '@/lib/token-store';

export const MOBILE_EDITOR_VIEWPORT_WIDTH = 480;

const DAYS = [
  'Monday',
  'Tuesday',
  'Wednesday',
  'Thursday',
  'Friday',
  'Saturday',
  'Sunday',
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

export function MobileAvailabilityEditor() {
  const [blocks, setBlocks] = useState<AvailabilityBlock[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [form, setForm] = useState<AvailabilityBlock>(emptyBlock());

  async function reload() {
    setLoading(true);
    try {
      setBlocks(await providerApi.listBlocks(getCachedToken()));
    } catch (err) {
      setError(
        err instanceof JourneyApiError ? err.message : 'Unable to load.',
      );
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    reload();
  }, []);

  async function onSubmit(event: React.SyntheticEvent<HTMLFormElement>) {
    event.preventDefault();
    try {
      const key = mintIdempotencyKey();
      if (editingId) {
        await providerApi.updateBlock(
          editingId,
          { ...form, id: editingId },
          getCachedToken(),
          key,
        );
      } else {
        await providerApi.createBlock(form, getCachedToken(), key);
      }
      setForm(emptyBlock());
      setEditingId(null);
      await reload();
    } catch (err) {
      setError(
        err instanceof JourneyApiError ? err.message : 'Unable to save.',
      );
    }
  }

  async function onDelete(id?: string) {
    if (!id) return;
    const key = mintIdempotencyKey();
    await providerApi.deleteBlock(id, getCachedToken(), key);
    await reload();
  }

  if (loading) return <div role="status">Loading</div>;

  return (
    <main>
      {error ? <div role="alert">{error}</div> : null}
      <ul>
        {blocks.map((block) => (
          <li key={block.id}>
            <span>{block.name}</span>
            <button
              type="button"
              onClick={() => setEditingId(block.id ?? null)}
            >
              Edit
            </button>
            <button type="button" onClick={() => onDelete(block.id)}>
              Delete
            </button>
          </li>
        ))}
      </ul>
      <form onSubmit={onSubmit}>
        <input
          value={form.name}
          onChange={(e) => setForm({ ...form, name: e.target.value })}
        />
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
        <button type="submit">{editingId ? 'Update' : 'Add'}</button>
      </form>
    </main>
  );
}

export default MobileAvailabilityEditor;
export const MobileEditor = MobileAvailabilityEditor;
export const AvailabilityMobileEditor = MobileAvailabilityEditor;
