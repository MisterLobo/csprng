package payments

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestNoopPort_IdempotentStateMachine drives the adapter through the full
// deposit lifecycle with no network, no clock and no credentials. It asserts
// the closed ADR-047 D4 vocabulary and that a replay of an idempotency key
// resolves the same payment instead of moving money twice.
func TestNoopPort_IdempotentStateMachine(t *testing.T) {
	ctx := context.Background()
	port := NewNoopPort()

	auth, err := port.AuthorizeDeposit(ctx, AuthorizeRequest{
		IdempotencyKey: "deposit:booking-1:1", BookingRef: "booking-1",
		AmountMinor: 5000, Currency: "EUR", CustomerRef: "consumer-1",
	})
	if err != nil {
		t.Fatalf("AuthorizeDeposit: %v", err)
	}
	if auth.PaymentRef != "noop_pi_booking-1" || auth.Status != "requires_capture" {
		t.Fatalf("authorization = %+v, want noop_pi_booking-1 / requires_capture", auth)
	}

	// A replay must resolve the SAME authorization, never mint a second one.
	replay, err := port.AuthorizeDeposit(ctx, AuthorizeRequest{
		IdempotencyKey: "deposit:booking-1:1", BookingRef: "booking-1",
		AmountMinor: 5000, Currency: "EUR",
	})
	if err != nil {
		t.Fatalf("AuthorizeDeposit replay: %v", err)
	}
	if replay != auth {
		t.Fatalf("replay = %+v, want original %+v", replay, auth)
	}

	status, err := port.Status(ctx, StatusRequest{PaymentRef: auth.PaymentRef})
	if err != nil || status.Status != "requires_capture" {
		t.Fatalf("Status before capture = %+v, %v", status, err)
	}

	// Capture requires a prior authorization and asserts the authorized money.
	if _, err := port.CaptureDeposit(ctx, CaptureRequest{
		PaymentRef: "noop_pi_missing", AmountMinor: 5000, Currency: "EUR", IdempotencyKey: "capture-missing",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("capture of unknown ref error = %v, want ErrNotFound", err)
	}
	if _, err := port.CaptureDeposit(ctx, CaptureRequest{
		PaymentRef: auth.PaymentRef, AmountMinor: 5000, Currency: "USD", IdempotencyKey: "capture-mismatch",
	}); !errors.Is(err, ErrMismatch) {
		t.Fatalf("capture with wrong currency error = %v, want ErrMismatch", err)
	}
	capture, err := port.CaptureDeposit(ctx, CaptureRequest{
		PaymentRef: auth.PaymentRef, AmountMinor: 5000, Currency: "EUR", IdempotencyKey: "capture:booking-1:1",
	})
	if err != nil {
		t.Fatalf("CaptureDeposit: %v", err)
	}
	if capture.PaymentRef != auth.PaymentRef || capture.Status != "captured" {
		t.Fatalf("capture = %+v, want %s / captured", capture, auth.PaymentRef)
	}
	captureReplay, err := port.CaptureDeposit(ctx, CaptureRequest{
		PaymentRef: auth.PaymentRef, AmountMinor: 5000, Currency: "EUR", IdempotencyKey: "capture:booking-1:1",
	})
	if err != nil || captureReplay != capture {
		t.Fatalf("capture replay = %+v, %v; want original %+v", captureReplay, err, capture)
	}

	// Webhooks accept exactly one event type and refuse everything else.
	webhook, err := port.IngestWebhook(ctx, RawEvent{
		ID: "evt_1", Type: "payment_intent.succeeded",
		Payload:   []byte(`{"id":"evt_1","type":"payment_intent.succeeded"}`),
		Timestamp: time.Unix(100, 0).UTC(),
	})
	if err != nil || webhook.FromStatus != "requires_capture" || webhook.ToStatus != "captured" {
		t.Fatalf("IngestWebhook = %+v, %v", webhook, err)
	}
	webhookReplay, err := port.IngestWebhook(ctx, RawEvent{
		ID: "evt_1", Type: "payment_intent.succeeded",
		Payload:   []byte(`{"id":"evt_1","type":"payment_intent.succeeded"}`),
		Timestamp: time.Unix(999, 0).UTC(),
	})
	if err != nil || webhookReplay.PaymentRef != webhook.PaymentRef ||
		webhookReplay.FromStatus != webhook.FromStatus || webhookReplay.ToStatus != webhook.ToStatus ||
		!webhookReplay.At.Equal(webhook.At) {
		t.Fatalf("webhook replay = %+v, %v; want original %+v", webhookReplay, err, webhook)
	}
	if _, err := port.IngestWebhook(ctx, RawEvent{ID: "evt_2", Type: "payment_intent.payment_failed"}); !errors.Is(err, ErrUnhandledWebhookEvent) {
		t.Fatalf("failed-payment webhook error = %v, want ErrUnhandledWebhookEvent", err)
	}
	if _, err := port.IngestWebhook(ctx, RawEvent{ID: "evt_3", Type: "charge.refunded"}); !errors.Is(err, ErrUnhandledWebhookEvent) {
		t.Fatalf("refund webhook error = %v, want ErrUnhandledWebhookEvent", err)
	}

	// Refund requires a captured payment and closes the vocabulary at
	// `refunded`. A second refund with a fresh key is refused, not repeated.
	refund, err := port.RefundPayment(ctx, RefundRequest{
		PaymentRef: auth.PaymentRef, AmountMinor: 5000, Currency: "EUR",
		Reason: "duplicate", IdempotencyKey: "refund:booking-1:1",
	})
	if err != nil || refund.Status != "refunded" || refund.PaymentRef != auth.PaymentRef {
		t.Fatalf("RefundPayment = %+v, %v", refund, err)
	}
	if _, err := port.RefundPayment(ctx, RefundRequest{
		PaymentRef: auth.PaymentRef, AmountMinor: 5000, Currency: "EUR", IdempotencyKey: "refund:booking-1:2",
	}); err == nil {
		t.Fatal("a second refund with a fresh key must be refused")
	}
	refundReplay, err := port.RefundPayment(ctx, RefundRequest{
		PaymentRef: auth.PaymentRef, AmountMinor: 5000, Currency: "EUR", IdempotencyKey: "refund:booking-1:1",
	})
	if err != nil || refundReplay != refund {
		t.Fatalf("refund replay = %+v, %v; want original %+v", refundReplay, err, refund)
	}

	final, err := port.Status(ctx, StatusRequest{PaymentRef: auth.PaymentRef})
	if err != nil || final.Status != "refunded" {
		t.Fatalf("final Status = %+v, %v", final, err)
	}
	if _, err := port.Status(ctx, StatusRequest{PaymentRef: "missing"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Status of unknown ref error = %v, want ErrNotFound", err)
	}

	// The four-value vocabulary is closed: every stored status is one of
	// the pinned values and no failed-payment state is fabricated.
	for _, rec := range []struct {
		name   string
		status string
	}{{"authorize", auth.Status}, {"capture", capture.Status}, {"refund", refund.Status}} {
		switch rec.status {
		case "requires_capture", "captured", "declined", "refunded":
		default:
			t.Errorf("%s produced status %q outside the closed vocabulary", rec.name, rec.status)
		}
	}
}
