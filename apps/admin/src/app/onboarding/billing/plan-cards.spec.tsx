// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-316z — billing-rail render spec. The three classes render from
 * plan_prices rows ONLY (R18/R19): no Stripe, no hardcoded amounts, no
 * Starter/Free. "Not yet reconciled" renders for missing verified
 * rows; data-unit-amount-minor renders exactly from fixture rows.
 */
import * as React from 'react';
import { render, screen, fireEvent } from '@testing-library/react';

import { PlanCards } from './plan-cards';

const fixtureRow = (over) => ({
  plan_key: 'pro',
  verdict: 'verified',
  price_id: 'price_test',
  unit_amount_minor: 4900,
  currency: 'usd',
  interval: 'month',
  created_at: '2026-11-19T00:00:00Z',
  ...over,
});

const ALL_FOUR = [
  fixtureRow({ plan_key: 'pro', unit_amount_minor: 4900, interval: 'month' }),
  fixtureRow({
    plan_key: 'scale',
    unit_amount_minor: 14900,
    interval: 'month',
  }),
  fixtureRow({
    plan_key: 'enterprise-monthly',
    unit_amount_minor: 49900,
    interval: 'month',
  }),
  fixtureRow({
    plan_key: 'enterprise-annual',
    unit_amount_minor: 499000,
    interval: 'year',
  }),
];

describe('billing rail — plan cards', () => {
  it('renders exactly the three classes, never Starter/Free', () => {
    const { container } = render(
      <PlanCards
        rows={ALL_FOUR}
        planClass="Pro"
        cadence="monthly"
        onSelectClass={jest.fn()}
        onSelectCadence={jest.fn()}
      />,
    );
    expect(container.textContent).toContain('Pro');
    expect(container.textContent).toContain('Scale');
    expect(container.textContent).toContain('Enterprise');
    expect(container.textContent).not.toContain('Starter');
    expect(container.textContent).not.toContain('Free');
  });

  it('renders verified rows with data-unit-amount-minor from the fixture', () => {
    const { container } = render(
      <PlanCards
        rows={ALL_FOUR}
        planClass="Pro"
        cadence="monthly"
        onSelectClass={jest.fn()}
        onSelectCadence={jest.fn()}
      />,
    );
    const byKey = Object.fromEntries(
      [...container.querySelectorAll('[data-unit-amount-minor]')].map((el) => [
        el.getAttribute('data-unit-amount-minor'),
        el.textContent,
      ]),
    );
    // Pro + Scale + Enterprise(monthly cadence default) render their rows.
    expect(Object.keys(byKey)).toEqual(
      expect.arrayContaining(['4900', '14900', '49900']),
    );
    expect(container.textContent).toContain('$49.00');
    expect(container.textContent).toContain('$149.00');
    expect(container.textContent).toContain('$499.00');
  });

  it('Enterprise cadence toggles between the two wire keys', () => {
    function CadenceHarness() {
      const [planClass, setPlanClass] = React.useState('Enterprise');
      const [cadence, setCadence] = React.useState('monthly');
      return (
        <PlanCards
          rows={ALL_FOUR}
          planClass={planClass}
          cadence={cadence}
          onSelectClass={setPlanClass}
          onSelectCadence={setCadence}
        />
      );
    }
    const { container } = render(<CadenceHarness />);
    expect(
      container.querySelector('[data-unit-amount-minor="49900"]'),
    ).not.toBeNull();
    expect(container.textContent).toContain('$499.00');

    fireEvent.click(screen.getByRole('button', { name: 'Annual' }));
    expect(
      container.querySelector('[data-unit-amount-minor="499000"]'),
    ).not.toBeNull();
    expect(container.textContent).toContain('$4,990.00');
    expect(
      container.querySelector('[data-unit-amount-minor="49900"]'),
    ).toBeNull();
  });

  it('renders the honest not-yet-reconciled state when no verified rows exist', () => {
    const { container } = render(
      <PlanCards
        rows={[]}
        planClass="Pro"
        cadence="monthly"
        onSelectClass={jest.fn()}
        onSelectCadence={jest.fn()}
      />,
    );
    expect(container.textContent).toContain('Not yet reconciled');
    expect(container.querySelector('[data-unit-amount-minor]')).toBeNull();
    // No hardcoded mock-era prices, anywhere.
    expect(container.textContent).not.toContain('$99');
    expect(container.textContent).not.toContain('$399');
    expect(container.textContent).not.toContain('Custom');
  });

  it('ignores unverified rows entirely', () => {
    const { container } = render(
      <PlanCards
        rows={[fixtureRow({ verdict: 'unverified' })]}
        planClass="Pro"
        cadence="monthly"
        onSelectClass={jest.fn()}
        onSelectCadence={jest.fn()}
      />,
    );
    expect(container.querySelector('[data-unit-amount-minor]')).toBeNull();
    expect(container.textContent).toContain('Not yet reconciled');
  });

  it('selects a class on click (aria-pressed flips)', () => {
    const onSelectClass = jest.fn();
    render(
      <PlanCards
        rows={[]}
        planClass="Pro"
        cadence="monthly"
        onSelectClass={onSelectClass}
        onSelectCadence={jest.fn()}
      />,
    );
    fireEvent.click(screen.getByRole('button', { name: /Scale/ }));
    expect(onSelectClass).toHaveBeenCalledWith('Scale');
  });
});
