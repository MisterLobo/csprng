/**
 * Payment-step UI store (ADR-034 D1): one instance-scoped store for the
 * mask-only `payment_method_present` projection read from the admin API
 * client. Bounded ephemeral state only — it never holds a pm reference, a
 * client_secret, a plan, a token, or any server-response body; it is never
 * persisted, never serialized, never transmitted (D6). Created per component
 * instance and dies with it.
 */
import { createStore } from 'zustand';

export interface PaymentUiState {
  /** Mask-only projection: a payment method is on file, or not known yet. */
  paymentMethodPresent: boolean | null;
  setPaymentMethodPresent: (value: boolean | null) => void;
  reset: () => void;
}

export const createPaymentUiStore = () =>
  createStore<PaymentUiState>((set) => ({
    paymentMethodPresent: null,
    setPaymentMethodPresent: (value) => set({ paymentMethodPresent: value }),
    reset: () => set({ paymentMethodPresent: null }),
  }));
