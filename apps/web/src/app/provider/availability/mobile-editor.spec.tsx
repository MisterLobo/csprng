import { render, screen, waitFor, fireEvent } from '@testing-library/react';

/* eslint-disable @typescript-eslint/no-explicit-any --
 * `init` is the untyped DOM `RequestInit` the API client passes through; the
 * test asserts on its `method` and `body`. */

import MobileAvailabilityEditor, {
  MOBILE_EDITOR_VIEWPORT_WIDTH,
} from './mobile-editor';

describe('availability mobile', () => {
  beforeEach(() => {
    (window as any).innerWidth = MOBILE_EDITOR_VIEWPORT_WIDTH;
  });
  afterEach(() => jest.resetAllMocks());

  it('imports viewport constant <= 480', () => {
    expect(MOBILE_EDITOR_VIEWPORT_WIDTH).toBeLessThanOrEqual(480);
    expect(MOBILE_EDITOR_VIEWPORT_WIDTH).toBe(480);
  });

  it('add, edit, and delete persist through API client', async () => {
    const block = {
      id: 'm-1',
      name: 'Mobile Block',
      day_of_week: 1,
      start_local: '10:00',
      end_local: '12:00',
      timezone: 'America/New_York',
      buffer_minutes: 5,
      is_active: true,
    };
    const fetchMock = jest
      .fn()
      .mockImplementation(async (url: string, init?: any) => {
        const method = init?.method ?? 'GET';
        if (
          method === 'POST' &&
          String(url).includes('/provider/availability/blocks')
        ) {
          return { ok: true, json: async () => ({ ...block, name: 'Added' }) };
        }
        if (
          method === 'PATCH' &&
          String(url).includes('/provider/availability/blocks/m-1')
        ) {
          return { ok: true, json: async () => ({ ...block, name: 'Edited' }) };
        }
        if (
          method === 'DELETE' &&
          String(url).includes('/provider/availability/blocks/m-1')
        ) {
          return { ok: true, json: async () => ({ deleted: true }) };
        }
        return { ok: true, json: async () => ({ blocks: [block] }) };
      });
    (global as any).fetch = fetchMock;

    render(<MobileAvailabilityEditor />);
    await waitFor(() => expect(screen.getByText('Mobile Block')).toBeTruthy());

    // Edit
    fireEvent.click(screen.getByRole('button', { name: /^edit$/i }));
    fireEvent.click(screen.getByRole('button', { name: /update/i }));
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining('/provider/availability/blocks/m-1'),
        expect.objectContaining({ method: 'PATCH' }),
      ),
    );

    // Delete
    fetchMock.mockImplementation(async (url: string, init?: any) => {
      const method = init?.method ?? 'GET';
      if (
        method === 'DELETE' &&
        String(url).includes('/provider/availability/blocks/m-1')
      ) {
        return { ok: true, json: async () => ({ deleted: true }) };
      }
      return { ok: true, json: async () => ({ blocks: [block] }) };
    });
    fireEvent.click(screen.getByRole('button', { name: /^delete$/i }));
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining('/provider/availability/blocks/m-1'),
        expect.objectContaining({ method: 'DELETE' }),
      ),
    );

    // Add
    fetchMock.mockImplementation(async (url: string, init?: any) => {
      const method = init?.method ?? 'GET';
      if (
        method === 'POST' &&
        String(url).includes('/provider/availability/blocks')
      ) {
        return {
          ok: true,
          json: async () => ({ ...block, id: 'm-2', name: 'Added' }),
        };
      }
      return { ok: true, json: async () => ({ blocks: [] }) };
    });
    fireEvent.change(screen.getByRole('textbox'), {
      target: { value: 'Added' },
    });
    fireEvent.click(screen.getByRole('button', { name: /^add$/i }));
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining('/provider/availability/blocks'),
        expect.objectContaining({ method: 'POST' }),
      ),
    );
  });
});
