package server

// TKT-403 — hermetic proof that the consumer RPCs scope every Stripe
// idempotency key to its endpoint while the caller key stays the wire value.
// No network, DSN, Stripe credential, env var or subtest is used.

import (
	"strings"
	"testing"

	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/csprng/core/internal/payments"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// savedRequestsForTest is a read-only view of the fake's recorded save calls.
// The assertion scaffolding stays in the test package, not the fake adapter.
func (f *fakeConsumerPaymentPort) savedRequestsForTest() []payments.SavePaymentMethodRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]payments.SavePaymentMethodRequest(nil), f.saved...)
}

func TestConsumerPaymentUsesDistinctStripeIdempotencyKeys(t *testing.T) {
	// One browser-minted key is used for both RPCs; Core must still present
	// a different key to each Stripe endpoint.
	const callerKey = "one-caller-key-for-all-three-endpoints"
	store := booking.NewMemoryStore()
	store.SeedRow(booking.Record{
		ID: "bk-idem", Kid: testTenantUUID, ConsumerID: "cons-alpha",
		ProviderID: "prov-alpha", Status: booking.StatusPending,
	})
	pay := newFakeConsumerPaymentPort()
	srv, err := NewConsumerPaymentGRPCServer(ConsumerPaymentConfig{
		Identity:    &testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		TenantDir:   testTenantDirWithSlug(testTenantUUID),
		Read:        booking.NewService(store),
		Backend:     ConsumerPaymentBackendStripe,
		TenantPorts: tenantResolverFor(pay),
	})
	require.NoError(t, err)

	ctx := consumerPaymentTestContext()
	setupReq := &bookingv1.ConsumerSetupIntentRequest{
		BookingId: "bk-idem", IdempotencyKey: callerKey,
	}
	_, err = srv.CreatePaymentSetupIntent(ctx, setupReq)
	require.NoError(t, err)
	saveReq := &bookingv1.ConsumerSaveMethodRequest{
		BookingId: "bk-idem", PaymentMethodRef: "pm_1AbcXYZ", IdempotencyKey: callerKey,
	}
	_, err = srv.SavePaymentMethod(ctx, saveReq)
	require.NoError(t, err)
	require.Equal(t, callerKey, setupReq.GetIdempotencyKey(), "the caller key is unchanged on the wire")
	require.Equal(t, callerKey, saveReq.GetIdempotencyKey(), "the caller key is unchanged on the wire")

	customerCalls := pay.customerCallsForTest()
	require.Len(t, customerCalls, 2, "each RPC resolves the customer once")
	setupCalls := pay.createSetupIntentsForTest()
	require.Len(t, setupCalls, 1, "one SetupIntent is created")
	saveCalls := pay.savedRequestsForTest()
	require.Len(t, saveCalls, 1, "one method is attached")

	wantCustomer := callerKey + ":customer"
	wantSetup := callerKey + ":setup_intent"
	wantSave := callerKey + ":save_method"
	for i, call := range customerCalls {
		require.Equal(t, wantCustomer, call.Key, "customer resolution %d carries the customer purpose key", i)
	}
	require.Equal(t, wantSetup, setupCalls[0].IdempotencyKey, "SetupIntent carries its own purpose key")
	require.Equal(t, wantSave, saveCalls[0].IdempotencyKey, "save-method carries its own purpose key")

	seen := make(map[string]bool)
	for _, key := range []string{
		customerCalls[0].Key, customerCalls[1].Key,
		setupCalls[0].IdempotencyKey, saveCalls[0].IdempotencyKey,
	} {
		require.NotEqual(t, callerKey, key, "the raw caller key is never forwarded to Stripe")
		require.NoError(t, validPaymentKey(key), "every derived key stays inside the closed key shape")
		seen[key] = true
	}
	require.Len(t, seen, 3, "exactly three endpoint-scoped keys across the four forwards")
	require.True(t, seen[wantCustomer] && seen[wantSetup] && seen[wantSave])
}

func TestDerivedStripeKeyIsStableAndBounded(t *testing.T) {
	// 43-character browser key shape (TKT-307c).
	base := strings.Repeat("k", 43)
	require.Len(t, base, 43)

	first := derivedStripeKey(base, consumerKeyPurposeCustomer)
	second := derivedStripeKey(base, consumerKeyPurposeCustomer)
	require.Equal(t, first, second, "same base and purpose yield the same key on replay")
	require.Equal(t, base+":customer", first)

	setup := derivedStripeKey(base, consumerKeyPurposeSetupIntent)
	save := derivedStripeKey(base, consumerKeyPurposeSaveMethod)
	require.Equal(t, base+":setup_intent", setup)
	require.Equal(t, base+":save_method", save)
	require.NotEqual(t, first, setup, "distinct purposes yield distinct keys")
	require.NotEqual(t, first, save, "distinct purposes yield distinct keys")
	require.NotEqual(t, setup, save, "distinct purposes yield distinct keys")

	for _, key := range []string{first, setup, save} {
		require.NoError(t, validPaymentKey(key), "a derived key stays inside the closed key shape")
		require.LessOrEqual(t, len(key), 200, "a derived key stays inside the 200-char bound")
	}

	// A 200-char caller key passes once, but its derived key exceeds the
	// bound: the RPC refuses with the existing InvalidArgument envelope and
	// reaches neither Stripe port.
	maxBase := strings.Repeat("m", 200)
	require.NoError(t, validPaymentKey(maxBase))
	require.ErrorIs(t, validPaymentKey(derivedStripeKey(maxBase, consumerKeyPurposeSetupIntent)), errConsumerPaymentKey)

	store := booking.NewMemoryStore()
	store.SeedRow(booking.Record{
		ID: "bk-long", Kid: testTenantUUID, ConsumerID: "cons-alpha",
		ProviderID: "prov-alpha", Status: booking.StatusPending,
	})
	pay := newFakeConsumerPaymentPort()
	srv, err := NewConsumerPaymentGRPCServer(ConsumerPaymentConfig{
		Identity:    &testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		TenantDir:   testTenantDirWithSlug(testTenantUUID),
		Read:        booking.NewService(store),
		Backend:     ConsumerPaymentBackendStripe,
		TenantPorts: tenantResolverFor(pay),
	})
	require.NoError(t, err)
	_, err = srv.CreatePaymentSetupIntent(consumerPaymentTestContext(), &bookingv1.ConsumerSetupIntentRequest{
		BookingId: "bk-long", IdempotencyKey: maxBase,
	})
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())
	require.Empty(t, pay.customerCallsForTest(), "no customer call follows a derived-key refusal")
	require.Empty(t, pay.createSetupIntentsForTest(), "no SetupIntent follows a derived-key refusal")
}
