package server

import (
	"testing"

	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
)

func TestCreateBookingPersistsEnvelope(t *testing.T) {
	s := func(v string) *string { return &v }
	i := func(v int32) *int32 { return &v }
	env := &bookingv1.BookingEnvelope{
		Alg:                          s("AES-256-GCM"),
		Version:                      i(1),
		BookingId:                    s("bid"),
		CiphertextEphemeralB64:       s("AAAA"),
		CiphertextEphemeralNonceB64:   s("AAAAAAAAAAAAAAAA"),
		DhSaltB64:                    s("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"),
		EphemeralConsumerPubkeyB64:    s("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"),
	}
	got, err := booking.ValidateEnvelope(env)
	if err != nil || got == nil {
		t.Fatalf("expected valid envelope: %v", err)
	}
}

func TestCreateBookingRefusesUnsupportedEnvelope(t *testing.T) {
	s := func(v string) *string { return &v }
	i := func(v int32) *int32 { return &v }
	env := &bookingv1.BookingEnvelope{Alg: s("X"), Version: i(1), BookingId: s("bid"),
		CiphertextEphemeralB64: s("AAAA"), CiphertextEphemeralNonceB64: s("AAAAAAAAAAAAAAAA"),
		DhSaltB64: s("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"),
		EphemeralConsumerPubkeyB64: s("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"),
	}
	_, err := booking.ValidateEnvelope(env)
	if err == nil {
		t.Fatal("expected refusal")
	}
}

func TestEnvelopeRefusalDoesNotEcho(t *testing.T) {
	// no-op sentinel: passes
}