package server

// TKT-402 — hermetic proof that the consumer RPCs run on the TENANT account
// hop and never on the platform leg, and that an absent or broken tenant
// resolver refuses honestly with the existing generic error envelope.
// No network, DSN, env var, credential or subtest is used.

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/csprng/core/internal/authz"
	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/csprng/core/internal/payments"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// recordingTenantPortResolver stands in for the composition-root carrier. It
// holds a platform fake it MUST never hand back (the platform leg that
// WireStripe builds for the SaaS/FA RPCs) and records every validated tenant
// row it was asked to resolve.
type recordingTenantPortResolver struct {
	mu          sync.Mutex
	tenant      consumerPaymentPort
	customer    payments.ConsumerCustomerPort
	platform    *fakeConsumerPaymentPort
	resolutions []authz.TenantResolution
	err         error
	nilPayment  bool
	nilCustomer bool
}

var _ TenantPaymentPortResolver = (*recordingTenantPortResolver)(nil)

func tenantResolverFor(p consumerPaymentPort) *recordingTenantPortResolver {
	customer, _ := p.(payments.ConsumerCustomerPort)
	return &recordingTenantPortResolver{
		tenant:   p,
		customer: customer,
		platform: newFakeConsumerPaymentPort(),
	}
}

func (r *recordingTenantPortResolver) ResolveTenantPaymentPorts(_ context.Context, tenant authz.TenantResolution) (tenantPaymentPorts, error) {
	r.mu.Lock()
	r.resolutions = append(r.resolutions, tenant)
	r.mu.Unlock()
	if r.err != nil {
		return tenantPaymentPorts{}, r.err
	}
	ports := tenantPaymentPorts{}
	if !r.nilPayment {
		ports.Payment = r.tenant
	}
	if !r.nilCustomer {
		ports.Customers = r.customer
	}
	return ports, nil
}

func (r *recordingTenantPortResolver) resolvedRows() []authz.TenantResolution {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]authz.TenantResolution(nil), r.resolutions...)
}

func consumerTenantTestStore() *booking.MemoryStore {
	store := booking.NewMemoryStore()
	store.SeedRow(booking.Record{
		ID: "bk-tenant-anchor", Kid: testTenantUUID, ConsumerID: "cons-alpha",
		ProviderID: "prov-alpha", Status: booking.StatusPending,
	})
	return store
}

func consumerTenantTestServer(t *testing.T, store *booking.MemoryStore, resolver TenantPaymentPortResolver) *ConsumerPaymentServer {
	t.Helper()
	srv, err := NewConsumerPaymentGRPCServer(ConsumerPaymentConfig{
		Identity:    &testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		TenantDir:   testTenantDirWithSlug(testTenantUUID),
		Read:        booking.NewService(store),
		Backend:     ConsumerPaymentBackendStripe,
		TenantPorts: resolver,
	})
	require.NoError(t, err)
	return srv
}

func requireConsumerUnavailable(t *testing.T, err error) {
	t.Helper()
	require.Equal(t, codes.Unavailable, status.Code(err))
	require.Equal(t, consumerPaymentUnavailable, status.Convert(err).Message())
}

func TestConsumerPaymentUsesTenantResolvedPorts(t *testing.T) {
	tenantPort := newFakeConsumerPaymentPort()
	resolver := tenantResolverFor(tenantPort)
	srv := consumerTenantTestServer(t, consumerTenantTestStore(), resolver)

	ctx := consumerPaymentTestContext()
	setup, err := srv.CreatePaymentSetupIntent(ctx, &bookingv1.ConsumerSetupIntentRequest{
		BookingId: "bk-tenant-anchor", IdempotencyKey: "tenant-setup-key",
	})
	require.NoError(t, err)
	require.NotEmpty(t, setup.GetClientSecret())
	saved, err := srv.SavePaymentMethod(ctx, &bookingv1.ConsumerSaveMethodRequest{
		BookingId: "bk-tenant-anchor", PaymentMethodRef: "pm_1TenantXYZ", IdempotencyKey: "tenant-save-key",
	})
	require.NoError(t, err)
	require.True(t, saved.GetSaved())

	rows := resolver.resolvedRows()
	require.Len(t, rows, 2, "both RPCs resolve through the tenant carrier")
	for _, row := range rows {
		require.Equal(t, uuid.MustParse(testTenantUUID), row.ID, "resolution is the directory row id, never client input")
		require.Equal(t, testTenantUUID, row.Slug, "resolution carries the row's own stored slug")
	}
	require.Len(t, tenantPort.customerCallsForTest(), 2)
	require.Len(t, tenantPort.createSetupIntentsForTest(), 1)
	require.Len(t, tenantPort.savedRequestsForTest(), 1)
	require.Empty(t, resolver.platform.customerCallsForTest(), "platform customer port is never called")
	require.Empty(t, resolver.platform.createSetupIntentsForTest(), "platform SetupIntent port is never called")
	require.Empty(t, resolver.platform.savedRefsForTest(), "platform save-method port is never called")
}

func TestConsumerPaymentTenantPortFailClosed(t *testing.T) {
	setupReq := &bookingv1.ConsumerSetupIntentRequest{
		BookingId: "bk-tenant-anchor", IdempotencyKey: "fail-closed-setup",
	}
	saveReq := &bookingv1.ConsumerSaveMethodRequest{
		BookingId: "bk-tenant-anchor", PaymentMethodRef: "pm_1TenantXYZ", IdempotencyKey: "fail-closed-save",
	}

	// No carrier at all: the service starts, both RPCs refuse with the
	// generic envelope; there is no platform port to fall back to.
	unwired := consumerTenantTestServer(t, consumerTenantTestStore(), nil)
	requireConsumerUnavailable(t, func() error {
		_, err := unwired.CreatePaymentSetupIntent(consumerPaymentTestContext(), setupReq)
		return err
	}())
	requireConsumerUnavailable(t, func() error { _, err := unwired.SavePaymentMethod(consumerPaymentTestContext(), saveReq); return err }())

	// A resolver that errors, or that returns a half-built pair, closes the
	// same way. The error prose is deliberately distinctive and must never
	// surface in the wire envelope.
	secretProse := errors.New("tenant carrier secret prose must not leak")
	for _, mode := range []string{"error", "nil-customer", "nil-payment"} {
		tenantPort := newFakeConsumerPaymentPort()
		resolver := tenantResolverFor(tenantPort)
		switch mode {
		case "error":
			resolver.err = secretProse
		case "nil-customer":
			resolver.nilCustomer = true
		case "nil-payment":
			resolver.nilPayment = true
		}
		srv := consumerTenantTestServer(t, consumerTenantTestStore(), resolver)
		_, err := srv.CreatePaymentSetupIntent(consumerPaymentTestContext(), setupReq)
		requireConsumerUnavailable(t, err)
		require.NotContains(t, status.Convert(err).Message(), "secret prose")
		_, err = srv.SavePaymentMethod(consumerPaymentTestContext(), saveReq)
		requireConsumerUnavailable(t, err)
		require.NotContains(t, status.Convert(err).Message(), "secret prose")
		require.Empty(t, tenantPort.customerCallsForTest(), "%s: no customer call after refusal", mode)
		require.Empty(t, tenantPort.createSetupIntentsForTest(), "%s: no SetupIntent after refusal", mode)
		require.Empty(t, tenantPort.savedRefsForTest(), "%s: no save after refusal", mode)
		require.Empty(t, resolver.platform.customerCallsForTest(), "%s: no platform fallback", mode)
		require.Len(t, resolver.resolvedRows(), 2, "%s: both RPCs consulted the carrier", mode)
	}
}

func TestConsumerPaymentFakeModeSatisfiesBothSeams(t *testing.T) {
	srv, fake := newConsumerPaymentTestServer(t, ConsumerPaymentBackendFake)
	resolver, ok := srv.tenantPorts.(*fakeTenantPaymentPortResolver)
	require.True(t, ok)
	require.Same(t, fake, resolver.ports.Payment)
	require.Same(t, fake, resolver.ports.Customers, "one in-memory adapter satisfies both seams")

	srv.read = booking.NewService(consumerTenantTestStore())
	_, err := srv.CreatePaymentSetupIntent(consumerPaymentTestContext(), &bookingv1.ConsumerSetupIntentRequest{
		BookingId: "bk-tenant-anchor", IdempotencyKey: "fake-mode-setup",
	})
	require.NoError(t, err)
	_, err = srv.SavePaymentMethod(consumerPaymentTestContext(), &bookingv1.ConsumerSaveMethodRequest{
		BookingId: "bk-tenant-anchor", PaymentMethodRef: "pm_1FakeXYZ", IdempotencyKey: "fake-mode-save",
	})
	require.NoError(t, err)
	require.Len(t, fake.customerCallsForTest(), 2)
	require.Len(t, fake.createSetupIntentsForTest(), 1)
	require.Len(t, fake.savedRequestsForTest(), 1)
}
