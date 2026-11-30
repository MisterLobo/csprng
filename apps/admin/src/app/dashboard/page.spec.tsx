// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-316d Slice D — dashboard shell spec. The page renders static,
 * three-way-labeled MOCK DATA only: no network, no live metrics, every
 * interactive control inert. Assertions cover the three-way labeling,
 * anonymized earnings, inert controls, and MOCK_DATA-derived charts.
 */
import { render, screen } from '@testing-library/react';

import DashboardPage, {
  MOCK_DATA,
  buildAreaPath,
  buildDonutSegments,
} from './page';

describe('tenant-onboard dashboard (TKT-316d)', () => {
  it('renders the dummy banner with the required casing', () => {
    render(<DashboardPage />);
    expect(
      screen.getByText(/Dummy dashboard — no functionality · Mock data/),
    ).toBeTruthy();
  });

  it('renders all four KPI cards from MOCK_DATA', () => {
    render(<DashboardPage />);
    expect(MOCK_DATA.kpis).toHaveLength(4);
    for (const kpi of MOCK_DATA.kpis) {
      expect(screen.getByText(kpi.label)).toBeTruthy();
    }
  });

  it('keeps earnings anonymized — placeholder only, never a digit amount', () => {
    const { container } = render(<DashboardPage />);
    expect(screen.getByText('•••')).toBeTruthy();
    expect(screen.getByText(/See payout page/)).toBeTruthy();
    expect(container.textContent).not.toMatch(/\$\s?\d/);
    expect(container.textContent).not.toMatch(/earnings.*\$\d/i);
  });

  it('labels mock data a third way adjacent to the KPI cards', () => {
    const { container } = render(<DashboardPage />);
    expect(container.textContent).toContain(
      'Mock data — dummy dashboard, no functionality',
    );
  });

  it('shows the MOCK DATA source label in rendered chart tags', () => {
    const { container } = render(<DashboardPage />);
    const occurrences = container.textContent?.match(/MOCK DATA/g) ?? [];
    expect(occurrences.length).toBeGreaterThanOrEqual(1);
  });

  it('renders three inline SVG charts', () => {
    render(<DashboardPage />);
    expect(screen.getAllByRole('img').length).toBeGreaterThanOrEqual(3);
  });

  it('renders five upcoming-booking rows with status chips', () => {
    render(<DashboardPage />);
    expect(MOCK_DATA.upcomingBookings).toHaveLength(5);
    for (const chip of ['Confirmed', 'Pending', 'Held', 'Cancelled']) {
      expect(screen.getAllByText(chip).length).toBeGreaterThanOrEqual(1);
    }
  });

  it('renders five recent-activity rows and three read-only progress bars', () => {
    render(<DashboardPage />);
    expect(MOCK_DATA.activity).toHaveLength(5);
    expect(screen.getAllByRole('progressbar')).toHaveLength(3);
  });

  it('renders the system-health card read-only with the degraded mock row', () => {
    render(<DashboardPage />);
    expect(screen.getByText(/Booking engine/)).toBeTruthy();
    expect(screen.getAllByText(/Calendar sync/).length).toBeGreaterThanOrEqual(
      1,
    );
    expect(
      screen.getByText(/Payment webhooks — degraded \(mock\)/),
    ).toBeTruthy();
  });

  it('keeps every button disabled and the search input readOnly + disabled', () => {
    render(<DashboardPage />);
    for (const button of screen.getAllByRole('button')) {
      expect(button.disabled).toBe(true);
    }
    const search = screen.getByRole('searchbox');
    expect(search.disabled).toBe(true);
    expect(search.hasAttribute('readonly')).toBe(true);
  });

  it('uses href="#" for the only link on the page (See payout page)', () => {
    const { container } = render(<DashboardPage />);
    const hrefs = Array.from(container.querySelectorAll('a')).map((a) =>
      a.getAttribute('href'),
    );
    expect(hrefs.length).toBeGreaterThanOrEqual(1);
    for (const href of hrefs) {
      expect(href).toBe('#');
    }
  });

  it('never calls fetch', () => {
    const fetchMock = jest.fn();
    const realFetch = global.fetch;
    global.fetch = fetchMock as unknown as typeof fetch;
    try {
      render(<DashboardPage />);
      expect(fetchMock).not.toHaveBeenCalled();
    } finally {
      global.fetch = realFetch;
    }
  });

  it('derives the area-chart path and donut segments from MOCK_DATA', () => {
    const path = buildAreaPath(MOCK_DATA.weeklyTrend);
    expect(path.startsWith('M')).toBe(true);
    expect(path).toContain('Z');
    const segments = buildDonutSegments(MOCK_DATA.statusMix);
    expect(segments).toHaveLength(MOCK_DATA.statusMix.length);
    const circumference = 2 * Math.PI * 60;
    const total = MOCK_DATA.statusMix.reduce((sum, s) => sum + s.value, 0);
    expect(total).toBe(100);
    expect(segments[0].offset).toBeCloseTo(0, 5);
    expect(segments[1].offset).toBeCloseTo(-(60 / 100) * circumference, 5);
  });
});
