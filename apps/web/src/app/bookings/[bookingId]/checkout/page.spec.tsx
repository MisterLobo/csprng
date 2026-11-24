// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: spec files mock Stripe structurally (TKT-307c, mirrors TKT-316g).
// @ts-nocheck — the Stripe mocks below are structural fakes, not SDK values;
// app typings are not needed here and jest globals are supplied at runtime.
/**
 * TKT-307c — consumer checkout page specs. Stripe is mocked end to end (no
 * network, no Stripe SDK, no wall clock) and the seam is stubbed at its own
 * boundary with the hermetic fake adapter — `global.fetch` is NEVER touched.
 * Asserts the pinned Payment Element mount, the in-page confirm → mask-only
 * `pm_` save chain, and the honest role=alert refusal on a seam rejection.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createElement } from 'react';

let mockParams = { bookingId: 'booking-1' };

jest.mock('next/navigation', () => ({
  useParams: () => mockParams,
}));

const mockConfirmSetup = jest.fn();
const mockCreateConfirmationToken = jest.fn();
const mockSubmit = jest.fn();
const mockLoadStripe = jest.fn(() => Promise.resolve({}));
const mockElementsOptions = jest.fn();
const mockElements = { submit: (...args) => mockSubmit(...args) };

jest.mock('@stripe/stripe-js', () => ({
  loadStripe: (...args) => mockLoadStripe(...args),
}));

jest.mock('@stripe/react-stripe-js', () => ({
  Elements: ({ children, options }) => {
    mockElementsOptions(options);
    return createElement('div', null, children);
  },
  PaymentElement: () => null,
  useStripe: () => ({
    confirmSetup: mockConfirmSetup,
    createConfirmationToken: mockCreateConfirmationToken,
  }),
  useElements: () => mockElements,
}));

import CheckoutPage from './page';
import {
  createFakeCheckoutAdapter,
  resetCheckoutAdapter,
  setCheckoutAdapter,
  type FakeCheckoutAdapter,
} from '@/lib/booking/checkout';

let fake: FakeCheckoutAdapter;

beforeEach(() => {
  process.env.NEXT_PUBLIC_STRIPE_PUBLISHABLE_KEY = 'pk_test_synthetic';
  mockParams = { bookingId: 'booking-1' };
  mockLoadStripe.mockClear();
  mockConfirmSetup.mockReset();
  mockCreateConfirmationToken.mockReset();
  mockSubmit.mockReset();
  mockElementsOptions.mockReset();
  mockSubmit.mockResolvedValue({ selectedPaymentMethod: 'card' });
  mockCreateConfirmationToken.mockResolvedValue({
    confirmationToken: { id: 'ctoken_synthetic' },
  });
  mockConfirmSetup.mockResolvedValue({
    setupIntent: { payment_method: 'pm_synthetic_card' },
  });
  fake = createFakeCheckoutAdapter();
  setCheckoutAdapter(fake);
});

afterEach(() => {
  resetCheckoutAdapter();
  delete process.env.NEXT_PUBLIC_STRIPE_PUBLISHABLE_KEY;
  jest.restoreAllMocks();
});

describe('TKT-307c — consumer checkout page', () => {
  it('mounts the Payment Element with the fetched clientSecret and authors no inputs', async () => {
    const { container } = render(<CheckoutPage />);
    expect(
      await screen.findByRole('button', { name: 'Save payment method' }),
    ).toBeTruthy();

    expect(screen.getByTestId('payment-element')).toBeTruthy();
    expect(container.querySelector('input')).toBeNull();
    expect(mockLoadStripe).toHaveBeenCalledWith('pk_test_synthetic');
    expect(mockElementsOptions).toHaveBeenCalledWith({
      clientSecret: 'seti_fake_client_secret',
    });
    // The seam got the dynamic route param — never a query string.
    expect(fake.setupIntents).toHaveLength(1);
    expect(fake.setupIntents[0]?.bookingId).toBe('booking-1');
  });

  it('confirms in-page and saves only the mask-only pm reference', async () => {
    render(<CheckoutPage />);
    fireEvent.click(
      await screen.findByRole('button', { name: 'Save payment method' }),
    );

    await waitFor(() => expect(fake.savedMethods).toHaveLength(1));
    expect(mockSubmit).toHaveBeenCalledTimes(1);
    expect(mockCreateConfirmationToken).toHaveBeenCalledWith({
      elements: mockElements,
    });
    expect(mockConfirmSetup).toHaveBeenCalledWith({
      clientSecret: 'seti_fake_client_secret',
      confirmParams: {
        confirmation_token: 'ctoken_synthetic',
        return_url: `${window.location.origin}/bookings/booking-1/checkout`,
      },
      redirect: 'if_required',
    });
    expect(fake.savedMethods[0]?.pmRef).toBe('pm_synthetic_card');
    expect(fake.savedMethods[0]?.pmRef).toMatch(/^pm_/);
    // One stable key minted at intent creation, reused on the save.
    expect(fake.savedMethods[0]?.idempotencyKey).toBe(
      fake.setupIntents[0]?.idempotencyKey,
    );
    expect(await screen.findByRole('status')).toBeTruthy();
  });

  it('shows role=alert when the seam rejects the setup-intent', async () => {
    setCheckoutAdapter(
      createFakeCheckoutAdapter({
        createSetupIntent: async () => {
          throw new Error('synthetic seam refusal');
        },
      }),
    );
    const { container } = render(<CheckoutPage />);

    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Try again' })).toBeTruthy();
    expect(
      container.querySelector('[data-testid="payment-element"]'),
    ).toBeNull();
  });

  it('renders the server-computed amount with no placeholder figure', async () => {
    render(<CheckoutPage />);
    const amount = await screen.findByTestId('checkout-amount');
    expect(amount.textContent).toContain('25.00');
    expect(amount.textContent?.toLowerCase()).not.toContain('pending');
  });

  it('fails closed with role=alert when the publishable key is absent', async () => {
    delete process.env.NEXT_PUBLIC_STRIPE_PUBLISHABLE_KEY;
    const { container } = render(<CheckoutPage />);
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(
      container.querySelector('[data-testid="payment-element"]'),
    ).toBeNull();
    expect(fake.setupIntents).toHaveLength(0);
  });

  it('recognizes the already-succeeded SetupIntent only with every pinned member', async () => {
    mockConfirmSetup.mockResolvedValue({
      error: {
        code: 'setup_intent_unexpected_state',
        setup_intent: {
          status: 'succeeded',
          payment_method: 'pm_synthetic_echo',
        },
      },
    });
    render(<CheckoutPage />);
    fireEvent.click(
      await screen.findByRole('button', { name: 'Save payment method' }),
    );
    await waitFor(() => expect(fake.savedMethods).toHaveLength(1));
    expect(fake.savedMethods[0]?.pmRef).toBe('pm_synthetic_echo');
  });

  it('keeps the refusal when the already-succeeded echo is incomplete', async () => {
    mockConfirmSetup.mockResolvedValue({
      error: {
        code: 'setup_intent_unexpected_state',
        setup_intent: { status: 'requires_payment_method' },
      },
    });
    render(<CheckoutPage />);
    fireEvent.click(
      await screen.findByRole('button', { name: 'Save payment method' }),
    );
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(fake.savedMethods).toHaveLength(0);
  });

  it('refuses honestly when elements.submit reports an error', async () => {
    mockSubmit.mockResolvedValue({ error: { message: 'synthetic' } });
    render(<CheckoutPage />);
    fireEvent.click(
      await screen.findByRole('button', { name: 'Save payment method' }),
    );
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(mockCreateConfirmationToken).not.toHaveBeenCalled();
    expect(fake.savedMethods).toHaveLength(0);
  });

  it('never writes the client secret or the pm reference to the console', async () => {
    const lines: string[] = [];
    const spy = jest.spyOn(console, 'log').mockImplementation((...args) => {
      lines.push(args.map(String).join(' '));
    });
    render(<CheckoutPage />);
    fireEvent.click(
      await screen.findByRole('button', { name: 'Save payment method' }),
    );
    await waitFor(() => expect(fake.savedMethods).toHaveLength(1));
    for (const line of lines) {
      expect(line).not.toContain('seti_fake_client_secret');
      expect(line).not.toContain('pm_synthetic_card');
    }
    spy.mockRestore();
  });
});
