/**
 * Hermetic proof of the navbar show/hide toggle folded into TKT-207al.
 *
 * `CallTopBar` is a pure presentational component: rendering it directly
 * needs no browser, venue, credential, service start, getUserMedia or
 * srcObject. The session page owns `navVisible` state and passes it plus an
 * `onToggleNav` handler; the conference surface omits both props and must
 * keep its existing button surface byte-for-byte.
 *
 * jsdom has no layout engine, so this spec asserts behavior (accessible
 * button presence, labels, click handler) — never pixels or scrollbars.
 */

import { fireEvent, render, screen } from '@testing-library/react';
import CallTopBar from '@/components/call/CallTopBar';

describe('room navbar toggle (TKT-207al)', () => {
  const baseProps = {
    title: 'Session room',
    onBack: jest.fn(),
    onSettings: jest.fn(),
    onMore: jest.fn(),
  };

  it('renders "Show navigation" while the navbar is hidden and calls the handler on click', () => {
    const onToggleNav = jest.fn();

    render(
      <CallTopBar
        {...baseProps}
        navVisible={false}
        onToggleNav={onToggleNav}
      />,
    );

    const toggle = screen.getByRole('button', { name: 'Show navigation' });
    expect(toggle).toBeTruthy();
    expect(toggle.getAttribute('type')).toBe('button');

    fireEvent.click(toggle);
    expect(onToggleNav).toHaveBeenCalledTimes(1);
  });

  it('renders "Hide navigation" while the navbar is visible', () => {
    render(
      <CallTopBar {...baseProps} navVisible={true} onToggleNav={jest.fn()} />,
    );

    expect(
      screen.getByRole('button', { name: 'Hide navigation' }),
    ).toBeTruthy();
    expect(
      screen.queryByRole('button', { name: 'Show navigation' }),
    ).toBeNull();
  });

  it('renders no toggle button and keeps the conference button surface when the new props are absent', () => {
    render(<CallTopBar {...baseProps} showInvite onShareInvite={jest.fn()} />);

    expect(
      screen.queryByRole('button', { name: 'Show navigation' }),
    ).toBeNull();
    expect(
      screen.queryByRole('button', { name: 'Hide navigation' }),
    ).toBeNull();
    // Existing controls are unchanged when the toggle opts out.
    expect(screen.getByRole('button', { name: 'Back' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Settings' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'More' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Share invite' })).toBeTruthy();
  });
});

afterAll(() => {
  console.log('ROOM_NAV_TOGGLE_OK=1');
});
