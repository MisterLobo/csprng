package server

// TKT-402 — hermetic proof that both consumer RPCs resolve the customer
// through the consumer-only port with the two server-derived anchors:
// the identity-resolved consumer id and the validated tenant claim. No
// network, DSN, env var or live credential is used. No subtests.

import (
	"testing"

	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/stretchr/testify/require"
)

func (f *fakeConsumerPaymentPort) customerCallsForTest() []consumerCustomerCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]consumerCustomerCall(nil), f.customerCalls...)
}

func TestConsumerPaymentPassesBothAnchors(t *testing.T) {
	store := booking.NewMemoryStore()
	store.SeedRow(booking.Record{
		ID: "bk-anchor", Kid: testTenantUUID, ConsumerID: "cons-alpha",
		ProviderID: "prov-alpha", Status: booking.StatusPending,
	})
	pay := newFakeConsumerPaymentPort()
	resolver := tenantResolverFor(pay)
	srv, err := NewConsumerPaymentGRPCServer(ConsumerPaymentConfig{
		Identity:    &testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		TenantDir:   testTenantDirWithSlug(testTenantUUID),
		Read:        booking.NewService(store),
		Backend:     ConsumerPaymentBackendStripe,
		TenantPorts: resolver,
	})
	require.NoError(t, err)

	ctx := consumerPaymentTestContext()
	setup, err := srv.CreatePaymentSetupIntent(ctx, &bookingv1.ConsumerSetupIntentRequest{
		BookingId: "bk-anchor", IdempotencyKey: "anchor-setup-key",
	})
	require.NoError(t, err)
	require.NotEmpty(t, setup.GetClientSecret())
	saved, err := srv.SavePaymentMethod(ctx, &bookingv1.ConsumerSaveMethodRequest{
		BookingId: "bk-anchor", PaymentMethodRef: "pm_1AbcXYZ", IdempotencyKey: "anchor-save-key",
	})
	require.NoError(t, err)
	require.True(t, saved.GetSaved())

	calls := pay.customerCallsForTest()
	require.Len(t, calls, 2, "each RPC resolves one customer")
	for i, call := range calls {
		require.Equal(t, "cons-alpha", call.ConsumerID, "RPC %d carries the identity-resolved consumer id", i)
		require.Equal(t, testTenantUUID, call.TenantID, "RPC %d carries the validated tenant claim", i)
		require.NotEqual(t, call.ConsumerID, call.TenantID, "consumer id never stands in for tenant id")
	}
	require.Equal(t, "anchor-setup-key:customer", calls[0].Key, "customer key is endpoint-scoped (TKT-403)")
	require.Equal(t, "anchor-save-key:customer", calls[1].Key, "customer key is endpoint-scoped (TKT-403)")
}
