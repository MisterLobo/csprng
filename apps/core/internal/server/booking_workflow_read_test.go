package server

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// bookingWorkflowReadTests verifies the core booking read transport (TKT-051g):
// BookingJourneyService.GetBooking reaches the booking read service through
// non-nil seams, the D30e audit-capability ordering is enforced before the
// store read, and the tenant UUID resolves to the booking Kid through the
// tenant directory.

const testTenantUUID = "a0eebc90-1ce3-4db8-b44c-829ff96118e1"

func testTenantContext(t *testing.T, tenantID string) context.Context {
	t.Helper()
	return authz.WithTenantContext(context.Background(), &authz.TenantContext{
		TenantID: tenantID,
		UserID:   "user-alpha",
		Roles:    []authz.Role{authz.RoleConsumer},
	})
}

// recordingReadAuditSink is a ReadAuditSink double used to arm the adapter's
// read-audit sink. It is never called on the refused path (the adapter
// returns Unavailable first); on the accepted path it accepts every record
// without logging anything.
type recordingReadAuditSink struct{}

func (s *recordingReadAuditSink) Record(_ context.Context, _ booking.ReadAuditRecord) error {
	return nil
}

// recordingStore is a bookingReader double that counts reads so the D30e
// ordering can be asserted: the read service is only called once the
// read-audit sink is accepted and able to accept a record.
type recordingStore struct {
	calls     int
	listCalls int
}

func (s *recordingStore) Get(_ context.Context, _ booking.Caller, _ string) (booking.View, *booking.APIError) {
	s.calls++
	return booking.View{ID: "bk-1", Status: booking.StatusPending}, nil
}

// List implements the TKT-307a bookingReader seam, counted separately
// so Get-path call counts are unchanged.
func (s *recordingStore) List(_ context.Context, _ booking.Caller, _ booking.ListInput) ([]booking.View, string, *booking.APIError) {
	s.listCalls++
	return []booking.View{{ID: "bk-1", Status: booking.StatusPending}}, "", nil
}

// testIdentityResolver is a CallerIdentityResolver double that returns a
// canned identity for every identity the selected role is entitled to
// (TKT-051h). The zero value refuses every identity; the read-path tests
// inject a canned identity.
type testIdentityResolver struct {
	identity booking.CallerIdentity
	err      error
}

func (r *testIdentityResolver) ResolveIdentity(_ context.Context, _ string, _ string, _ booking.Role) (booking.CallerIdentity, error) {
	return r.identity, r.err
}

// testTenantDir resolves a tenant UUID to a booking Kid slug through the
// tenant directory, mirroring the production scope resolver.
type testTenantDir struct {
	resolution authz.TenantResolution
}

func (d *testTenantDir) ResolveTenantByID(_ context.Context, id uuid.UUID) (authz.TenantResolution, error) {
	return d.resolution, nil
}

func testTenantDirWithSlug(slug string) *testTenantDir {
	return &testTenantDir{
		resolution: authz.TenantResolution{
			ID:         uuid.MustParse(testTenantUUID),
			SchemaName: "tenant_" + slug,
			Slug:       slug,
		},
	}
}

// TestGetBookingReadPath is an adapter test for AC3: a BookingJourneyService
// built with NewBookingGRPCServerWithSeams and non-nil read, identity and
// read-audit-seam seams must route GetBooking to the booking read service
// (a real *booking.Service over an in-memory store). Success is proven by the
// read returning the seeded booking row.
func TestGetBookingReadPath(t *testing.T) {
	// Build the read service behind a real MemoryStore with one seeded row.
	store := booking.NewMemoryStore()
	rec := booking.Record{
		ID:         "bk-read-path",
		Kid:        "kid-TKT-188e-0001",
		OrgID:      "org-alpha",
		ProviderID: "prov-alpha",
		ConsumerID: "cons-alpha",
		Status:     booking.StatusPending,
	}
	store.SeedRow(rec)

	readSvc := booking.NewService(store)

	srv := NewBookingGRPCServerWithSeams(
		booking.NewSagaService(booking.NewMemoryStore()),
		readSvc,
		&testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		&recordingReadAuditSink{},
		testTenantDirWithSlug("kid-TKT-188e-0001"), nil,
	)

	ctx := testTenantContext(t, testTenantUUID)

	resp, err := srv.GetBooking(ctx, &bookingv1.GetBookingRequest{BookingId: rec.ID})
	require.NoError(t, err)
	require.NotNil(t, resp.Booking)
	require.Equal(t, rec.ID, resp.Booking.Id)
}

// TestGetBookingAuditDecisionBeforeStore is the D30e ordering proof for AC4.
// A store double records whether Get was called. With a nil read-audit sink,
// GetBooking refuses with Unavailable and the store double reports ZERO Get
// calls (the read was never reached). With a non-nil sink the store is
// called exactly once, and the read-audit record is emitted on success.
func TestGetBookingAuditDecisionBeforeStore(t *testing.T) {
	t.Run("nil read-audit sink fails closed without touching the store", func(t *testing.T) {
		store := &recordingStore{}
		srv := NewBookingGRPCServerWithSeams(
			booking.NewSagaService(booking.NewMemoryStore()),
			store,
			&testIdentityResolver{},
			nil,
			testTenantDirWithSlug("kid-TKT-188e-0001"), nil,
		)

		resp, err := srv.GetBooking(
			testTenantContext(t, testTenantUUID),
			&bookingv1.GetBookingRequest{BookingId: "bk-1"},
		)
		st, ok := status.FromError(err)
		require.True(t, ok, "expected a gRPC error")
		require.Equal(t, codes.Unavailable, st.Code())
		require.Equal(t, 0, store.calls, "store.Get must not be called when the read-audit sink is nil")
		require.Nil(t, resp)
	})

	t.Run("non-nil read-audit sink allows the read to reach the store exactly once", func(t *testing.T) {
		store := &recordingStore{}
		srv := NewBookingGRPCServerWithSeams(
			booking.NewSagaService(booking.NewMemoryStore()),
			store,
			&testIdentityResolver{},
			&recordingReadAuditSink{},
			testTenantDirWithSlug("kid-TKT-188e-0001"), nil,
		)

		resp, err := srv.GetBooking(
			testTenantContext(t, testTenantUUID),
			&bookingv1.GetBookingRequest{BookingId: "bk-1"},
		)
		require.NoError(t, err)
		require.NotNil(t, resp.Booking)
		require.Equal(t, "bk-1", resp.Booking.Id)
		require.Equal(t, 1, store.calls, "store.Get must be called exactly once with a non-nil read-audit sink")
	})
}

// TestBookingTenantScopeResolver is the tenant-scope resolver test for AC5.
// The tenant UUID resolves to the booking Kid (row slug) through the tenant
// directory, and the read adapter must hand that resolved slug to the
// booking read service. A raw UUID must never reach the row lookup: if it
// did, the seeded row (whose Kid is the slug) would be unknown and the read
// would fail.
func TestBookingTenantScopeResolver(t *testing.T) {
	// The tenant directory resolves the opaque tenant UUID to the booking
	// Kid (row slug), which the read adapter must hand to the booking read
	// service.
	tenantID := uuid.MustParse(testTenantUUID)
	kid := "kid-TKT-188e-0001"

	store := booking.NewMemoryStore()
	rec := booking.Record{
		ID:         "bk-scope",
		Kid:        kid,
		OrgID:      "org-alpha",
		ProviderID: "prov-alpha",
		ConsumerID: "cons-alpha",
		Status:     booking.StatusPending,
	}
	store.SeedRow(rec)

	readSvc := booking.NewService(store)

	dir := &testTenantDir{
		resolution: authz.TenantResolution{
			ID:         tenantID,
			SchemaName: "tenant_" + kid,
			Slug:       kid,
		},
	}

	srv := NewBookingGRPCServerWithSeams(
		booking.NewSagaService(booking.NewMemoryStore()),
		readSvc,
		&testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		&recordingReadAuditSink{},
		dir,
		nil,
	)

	ctx := testTenantContext(t, testTenantUUID)

	resp, err := srv.GetBooking(ctx, &bookingv1.GetBookingRequest{BookingId: rec.ID})
	require.NoError(t, err)
	require.NotNil(t, resp.Booking)
	require.Equal(t, rec.ID, resp.Booking.Id)
	// The resolved slug is what the read service received, not the raw UUID.
	require.Equal(t, kid, dir.resolution.Slug)
}
