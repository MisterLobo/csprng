package server

// TKT-307c — hermetic C-side consumer payment RPC bars. Every test runs
// against an in-memory booking store and the fake credentialing port behind
// the same seam as the live Stripe adapter: no DSN, no Stripe account, no
// network call. No provider secret literal appears in this file.

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/csprng/core/internal/payments"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Read-only views of the fake's recorded calls. Test-only methods keep the
// production adapter free of assertion scaffolding.
func (f *fakeConsumerPaymentPort) createSetupIntentsForTest() []payments.CreateSetupIntentRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]payments.CreateSetupIntentRequest(nil), f.setupRequests...)
}

func (f *fakeConsumerPaymentPort) customerAnchorsForTest() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	keys := make([]string, 0, len(f.customers))
	for k := range f.customers {
		keys = append(keys, k)
	}
	return keys
}

func (f *fakeConsumerPaymentPort) savedRefsForTest() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.saved))
	for _, r := range f.saved {
		out = append(out, r.PaymentMethodRef)
	}
	return out
}

func consumerPaymentTestContext() context.Context {
	return authz.WithTenantContext(context.Background(), &authz.TenantContext{
		TenantID: testTenantUUID,
		UserID:   "user-alpha",
		Roles:    []authz.Role{authz.RoleConsumer},
	})
}

func newConsumerPaymentTestServer(t *testing.T, backend string) (*ConsumerPaymentServer, *fakeConsumerPaymentPort) {
	t.Helper()
	srv, err := NewConsumerPaymentGRPCServer(ConsumerPaymentConfig{
		Identity:  &testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		TenantDir: testTenantDirWithSlug(testTenantUUID),
		Read:      booking.NewService(booking.NewMemoryStore()),
		Backend:   backend,
	})
	require.NoError(t, err)
	// Fake mode constructs its own adapter behind the seam; inspect that one.
	fake, ok := srv.port.(*fakeConsumerPaymentPort)
	require.True(t, ok)
	return srv, fake
}

func TestConsumerCreatePaymentSetupIntentHermetic(t *testing.T) {
	store := booking.NewMemoryStore()
	store.SeedRow(booking.Record{
		ID: "bk-pay", Kid: testTenantUUID, ConsumerID: "cons-alpha",
		ProviderID: "prov-alpha", Status: booking.StatusPending,
	})
	srv, fake := newConsumerPaymentTestServer(t, ConsumerPaymentBackendFake)
	srv.read = booking.NewService(store)

	resp, err := srv.CreatePaymentSetupIntent(consumerPaymentTestContext(), &bookingv1.ConsumerSetupIntentRequest{
		BookingId:      "bk-pay",
		IdempotencyKey: "setup-intent-key-001",
	})
	require.NoError(t, err)
	require.NotEmpty(t, resp.GetClientSecret())
	require.Len(t, fake.createSetupIntentsForTest(), 1)
	require.Equal(t, "cons-alpha", fake.customerAnchorsForTest()[0])
}

func TestConsumerPaymentOwnBookingPendingOnly(t *testing.T) {
	store := booking.NewMemoryStore()
	store.SeedRow(booking.Record{ID: "bk-own", Kid: testTenantUUID, ConsumerID: "cons-alpha", Status: booking.StatusPending})
	store.SeedRow(booking.Record{ID: "bk-other", Kid: testTenantUUID, ConsumerID: "cons-beta", Status: booking.StatusPending})
	store.SeedRow(booking.Record{ID: "bk-held", Kid: testTenantUUID, ConsumerID: "cons-alpha", Status: booking.StatusHeld})
	srv, fake := newConsumerPaymentTestServer(t, ConsumerPaymentBackendFake)
	srv.read = booking.NewService(store)

	_, err := srv.CreatePaymentSetupIntent(consumerPaymentTestContext(), &bookingv1.ConsumerSetupIntentRequest{
		BookingId: "bk-other", IdempotencyKey: "key-other",
	})
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.PermissionDenied, st.Code())
	require.Equal(t, consumerPaymentRefusal, st.Message())

	_, err = srv.CreatePaymentSetupIntent(consumerPaymentTestContext(), &bookingv1.ConsumerSetupIntentRequest{
		BookingId: "bk-held", IdempotencyKey: "key-held",
	})
	st, ok = status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.PermissionDenied, st.Code())
	require.Equal(t, consumerPaymentRefusal, st.Message())

	_, err = srv.SavePaymentMethod(consumerPaymentTestContext(), &bookingv1.ConsumerSaveMethodRequest{
		BookingId: "bk-other", PaymentMethodRef: "pm_1AbcXYZ", IdempotencyKey: "key-save-other",
	})
	st, ok = status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.PermissionDenied, st.Code())
	require.Equal(t, consumerPaymentRefusal, st.Message())

	require.Empty(t, fake.createSetupIntentsForTest(), "no port call follows a refused booking")
	require.Empty(t, fake.savedRefsForTest(), "no save follows a refused booking")
}

func TestConsumerSavePaymentMethodMaskOnly(t *testing.T) {
	store := booking.NewMemoryStore()
	store.SeedRow(booking.Record{
		ID: "bk-pay", Kid: testTenantUUID, ConsumerID: "cons-alpha", Status: booking.StatusPending,
	})
	srv, fake := newConsumerPaymentTestServer(t, ConsumerPaymentBackendFake)
	srv.read = booking.NewService(store)

	resp, err := srv.SavePaymentMethod(consumerPaymentTestContext(), &bookingv1.ConsumerSaveMethodRequest{
		BookingId: "bk-pay", PaymentMethodRef: "pm_1AbcXYZ", IdempotencyKey: "save-key-001",
	})
	require.NoError(t, err)
	require.True(t, resp.GetSaved())
	require.Equal(t, []string{"pm_1AbcXYZ"}, fake.savedRefsForTest())

	// PAN-shaped input (Luhn-valid 16-digit run) is refused by the same
	// RejectPAN class the live credentialing port applies at its boundary.
	_, err = srv.SavePaymentMethod(consumerPaymentTestContext(), &bookingv1.ConsumerSaveMethodRequest{
		BookingId: "bk-pay", PaymentMethodRef: "4111111111111111", IdempotencyKey: "save-key-002",
	})
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())

	_, err = srv.SavePaymentMethod(consumerPaymentTestContext(), &bookingv1.ConsumerSaveMethodRequest{
		BookingId: "bk-pay", PaymentMethodRef: "ctoken_abc123", IdempotencyKey: "save-key-003",
	})
	st, ok = status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())
	require.Equal(t, []string{"pm_1AbcXYZ"}, fake.savedRefsForTest(), "only a mask-only ref reaches the port")
}

func TestConsumerPaymentTwoModes(t *testing.T) {
	t.Setenv("CSPRNG_ENV", "development")
	t.Setenv("ENV", "development")
	t.Setenv("APP_ENV", "dev")

	// The real Stripe adapter satisfies the same seam the fake sits behind.
	require.Implements(t, (*consumerPaymentPort)(nil), &payments.StripeCredentialingPort{})

	fakeSrv, _ := newConsumerPaymentTestServer(t, ConsumerPaymentBackendFake)
	require.NotNil(t, fakeSrv.port, "no-infra fake mode is available behind the seam")

	live := newFakeConsumerPaymentPort()
	liveSrv, err := NewConsumerPaymentGRPCServer(ConsumerPaymentConfig{
		Identity:  &testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		TenantDir: testTenantDirWithSlug(testTenantUUID),
		Read:      booking.NewService(booking.NewMemoryStore()),
		Backend:   ConsumerPaymentBackendStripe,
		Port:      live,
	})
	require.NoError(t, err)
	require.Same(t, live, liveSrv.port, "the wired adapter is the port the handlers call")

	_, err = NewConsumerPaymentGRPCServer(ConsumerPaymentConfig{
		Identity:  &testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		TenantDir: testTenantDirWithSlug(testTenantUUID),
		Read:      booking.NewService(booking.NewMemoryStore()),
		Backend:   ConsumerPaymentBackendStripe,
	})
	require.Error(t, err, "the live mode refuses to boot without an adapter")
	require.ErrorIs(t, err, errConsumerPaymentBackendEmpty)

	t.Setenv("CSPRNG_ENV", "production")
	_, err = NewConsumerPaymentGRPCServer(ConsumerPaymentConfig{
		Identity:  &testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		TenantDir: testTenantDirWithSlug(testTenantUUID),
		Read:      booking.NewService(booking.NewMemoryStore()),
		Backend:   ConsumerPaymentBackendFake,
	})
	require.ErrorIs(t, err, errConsumerPaymentFakeInProd, "fake mode is fail-closed against production")
}
