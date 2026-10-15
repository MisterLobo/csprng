import { render, screen, waitFor, fireEvent } from '@testing-library/react';

import ProviderAvailabilityPage from './page';

describe('provider availability page', () => {
  afterEach(() => jest.resetAllMocks());

  it('add, edit, and delete each round trip through API client', async () => {
    const fetchMock = jest.fn();
    (global as any).fetch = fetchMock;

    const block = {
      id: 'block-1',
      name: 'Mon AM',
      day_of_week: 0,
      start_local: '09:00',
      end_local: '17:00',
      timezone: 'America/New_York',
      buffer_minutes: 10,
      is_active: true,
    };

    // Initial list empty.
    fetchMock.mockImplementation(async (url: string, init?: any) => {
      const method = init?.method ?? 'GET';
      if (
        method === 'POST' &&
        String(url).includes('/provider/availability/blocks')
      ) {
        return {
          ok: true,
          json: async () => ({ ...block, name: 'New Block' }),
        };
      }
      if (
        method === 'PATCH' &&
        String(url).includes('/provider/availability/blocks/block-1')
      ) {
        return {
          ok: true,
          json: async () => ({ ...block, name: 'Edited Block' }),
        };
      }
      if (
        method === 'DELETE' &&
        String(url).includes('/provider/availability/blocks/block-1')
      ) {
        return { ok: true, json: async () => ({ deleted: true }) };
      }
      return { ok: true, json: async () => ({ blocks: [block] }) };
    });

    render(<ProviderAvailabilityPage />);

    // Make initial list show existing block by returning it on first load.
    // The implementation above returns [block] for GET, so wait for it.
    await waitFor(() =>
      expect(screen.getByText(/monday 09:00-17:00/i)).toBeTruthy(),
    );

    // Edit existing block.
    fireEvent.click(screen.getByRole('button', { name: /^edit$/i }));
    fireEvent.change(screen.getByLabelText(/name/i), {
      target: { value: 'Edited Block' },
    });
    fireEvent.click(screen.getByRole('button', { name: /update block/i }));
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining('/provider/availability/blocks/block-1'),
        expect.objectContaining({ method: 'PATCH' }),
      ),
    );

    // Delete.
    fireEvent.click(screen.getByRole('button', { name: /^delete$/i }));
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining('/provider/availability/blocks/block-1'),
        expect.objectContaining({ method: 'DELETE' }),
      ),
    );

    // Add a new block (list empty state handled by reloading empty after delete).
    fetchMock.mockImplementation(async (url: string, init?: any) => {
      const method = init?.method ?? 'GET';
      if (
        method === 'POST' &&
        String(url).includes('/provider/availability/blocks')
      ) {
        return {
          ok: true,
          json: async () => ({ ...block, id: 'block-2', name: 'New Block' }),
        };
      }
      return { ok: true, json: async () => ({ blocks: [] }) };
    });
    fireEvent.change(screen.getByLabelText(/name/i), {
      target: { value: 'New Block' },
    });
    fireEvent.click(screen.getByRole('button', { name: /add block/i }));
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining('/provider/availability/blocks'),
        expect.objectContaining({ method: 'POST' }),
      ),
    );
  });
});
