package server

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TKT-307a C-side widening (2026-11-23): the adapter resolves a single
// C-side role from the claim — consumer, provider, or independent (which
// RoleFromAuthz maps to the provider booking role) — and forwards the
// server-derived identity into the reader. Ambiguous and non-C-side
// claims fail closed before the reader is touched.

type csideCapturingReader struct {
	called bool
	caller booking.Caller
	views  []booking.View
}

func (r *csideCapturingReader) Get(_ context.Context, _ booking.Caller, _ string) (booking.View, *booking.APIError) {
	return booking.View{}, nil
}

func (r *csideCapturingReader) List(_ context.Context, c booking.Caller, _ booking.ListInput) ([]booking.View, string, *booking.APIError) {
	r.called = true
	r.caller = c
	return r.views, "", nil
}

func csideListContext(roles ...authz.Role) context.Context {
	return authz.WithTenantContext(context.Background(), &authz.TenantContext{
		TenantID: testTenantUUID,
		UserID:   "user-alpha",
		Roles:    roles,
	})
}

func newCSideListServer(reader bookingReader, ident booking.CallerIdentity) *BookingGRPCServer {
	return NewBookingGRPCServerWithSeams(
		booking.NewSagaService(booking.NewMemoryStore()),
		reader,
		&testIdentityResolver{identity: ident},
		&listAuditSink{},
		testTenantDirWithSlug("kid-TKT-188e-0001"), nil,
	)
}

func TestListBookings_CSideRoleDerivation(t *testing.T) {
	cases := []struct {
		name         string
		roles        []authz.Role
		ident        booking.CallerIdentity
		wantRole     booking.Role
		wantProvider string
		wantConsumer string
	}{
		{
			name:         "consumer",
			roles:        []authz.Role{authz.RoleConsumer},
			ident:        booking.CallerIdentity{ConsumerID: "cons-alpha"},
			wantRole:     booking.RoleConsumer,
			wantConsumer: "cons-alpha",
		},
		{
			name:         "provider",
			roles:        []authz.Role{authz.RoleProvider},
			ident:        booking.CallerIdentity{ProviderID: "prov-alpha"},
			wantRole:     booking.RoleProvider,
			wantProvider: "prov-alpha",
		},
		{
			name:         "independent maps to provider role",
			roles:        []authz.Role{authz.RoleIndependent},
			ident:        booking.CallerIdentity{ProviderID: "prov-ind"},
			wantRole:     booking.RoleProvider,
			wantProvider: "prov-ind",
		},
		{
			name:         "provider and independent share one scope",
			roles:        []authz.Role{authz.RoleProvider, authz.RoleIndependent},
			ident:        booking.CallerIdentity{ProviderID: "prov-alpha"},
			wantRole:     booking.RoleProvider,
			wantProvider: "prov-alpha",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader := &csideCapturingReader{views: []booking.View{{ID: "bk-1"}}}
			srv := newCSideListServer(reader, tc.ident)
			_, err := srv.ListBookings(csideListContext(tc.roles...), &bookingv1.ListBookingsRequest{PageSize: 10})
			require.NoError(t, err)
			require.True(t, reader.called, "reader must be reached for a single C-side role")
			require.Equal(t, tc.wantRole, reader.caller.Role)
			require.Equal(t, tc.wantProvider, reader.caller.ProviderID)
			require.Equal(t, tc.wantConsumer, reader.caller.ConsumerID)
			require.Equal(t, "kid-TKT-188e-0001", reader.caller.Kid, "tenant scope is server-derived")
			require.True(t, reader.caller.Authenticated)
		})
	}
}

func TestListBookings_NonCSideAndAmbiguousRolesDenied(t *testing.T) {
	cases := []struct {
		name  string
		roles []authz.Role
	}{
		{"platform admin stays out of scope", []authz.Role{authz.RoleB1PlatformAdmin}},
		{"org admin is B-side", []authz.Role{authz.RoleOrgAdmin}},
		{"two distinct C-side roles are ambiguous", []authz.Role{authz.RoleConsumer, authz.RoleProvider}},
		{"unknown role fails closed", []authz.Role{authz.Role("x.unknown")}},
		{"no role fails closed", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader := &csideCapturingReader{views: []booking.View{{ID: "bk-1"}}}
			srv := newCSideListServer(reader, booking.CallerIdentity{ProviderID: "prov-alpha", ConsumerID: "cons-alpha"})
			_, err := srv.ListBookings(csideListContext(tc.roles...), &bookingv1.ListBookingsRequest{})
			st, ok := status.FromError(err)
			require.True(t, ok)
			require.Equal(t, codes.Unauthenticated, st.Code())
			require.False(t, reader.called, "reader must not be touched on a refused claim")
		})
	}
}

func TestListBookings_ProviderListScopesRows(t *testing.T) {
	mem := booking.NewMemoryStore()
	seed := func(id, provider string) {
		mem.SeedRow(booking.Record{
			ID: id, Kid: "kid-TKT-188e-0001", OrgID: "org-alpha",
			ProviderID: provider, ConsumerID: "cons-x",
			SlotStart: time.Now().Add(24 * time.Hour), SlotEnd: time.Now().Add(25 * time.Hour),
			Status: booking.StatusPending, CreatedAt: time.Now(),
		})
	}
	seed("bk-own", "prov-alpha")
	seed("bk-other", "prov-beta")

	sink := &listAuditSink{}
	srv := NewBookingGRPCServerWithSeams(
		booking.NewSagaService(booking.NewMemoryStore()),
		booking.NewService(mem),
		&testIdentityResolver{identity: booking.CallerIdentity{ProviderID: "prov-alpha"}},
		sink,
		testTenantDirWithSlug("kid-TKT-188e-0001"), nil,
	)
	resp, err := srv.ListBookings(csideListContext(authz.RoleProvider), &bookingv1.ListBookingsRequest{PageSize: 10})
	require.NoError(t, err)
	require.Len(t, resp.Bookings, 1, "only the provider's own rows are returned")
	require.Equal(t, "bk-own", resp.Bookings[0].Id)
	require.Len(t, sink.records, 1)
}
