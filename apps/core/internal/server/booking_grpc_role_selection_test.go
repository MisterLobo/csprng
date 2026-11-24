package server

// TKT-396 R12 (2026-11-24 corrective slice): CreateBooking must select the
// caller role with bookingconfig.SelectRole (single bookable role only),
// never the list-order first-match picker. A multi-role claim and a
// provider-only claim are refused before any saga/workflow start, and a
// resolver result with an empty ConsumerID is refused before the saga
// starts — no 201-then-saga-failure and no orphan booking row.
// Hermetic: a real SagaService over an in-memory store, no Temporal server,
// no DSN. Positive and negative assertions, no t.Run subtests.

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

const (
	tkt396Kid      = "kid-tkt396-0001"
	tkt396Provider = "prov-tkt396-0001"
	tkt396Org      = "org-tkt396-0001"
)

var tkt396Now = time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)

// tkt396Identity is a CallerIdentityResolver double: it returns a canned
// identity and records the booking role it was resolved for.
type tkt396Identity struct {
	ident booking.CallerIdentity
	roles []booking.Role
}

func (f *tkt396Identity) ResolveIdentity(_ context.Context, _, _ string, role booking.Role) (booking.CallerIdentity, error) {
	f.roles = append(f.roles, role)
	return f.ident, nil
}

// tkt396Saga wires a real saga over an in-memory store with a provider,
// a zero deposit and an always-available slot checker.
func tkt396Saga() (*booking.SagaService, *booking.MemoryStore) {
	store := booking.NewMemoryStore()
	store.PutProvider(booking.ProviderRef{ID: tkt396Provider, OrgID: tkt396Org, Active: true})
	store.PutDeposit("deposit-none", booking.Money{})
	svc := booking.NewSagaService(
		store,
		booking.WithSagaClock(func() time.Time { return tkt396Now }),
		booking.WithBookingEventSink(booking.EmitBookingEventFunc(func(context.Context, booking.BookingEvent) error { return nil })),
		booking.WithSagaAlertSink(booking.AlertFunc(func(string) {})),
		booking.WithSlotChecker(booking.SlotCheckerFunc(func(context.Context, booking.SlotRef) (booking.SlotOutcome, error) {
			return booking.SlotOutcomeAvailable, nil
		})),
	)
	return svc, store
}

func tkt396Server(svc *booking.SagaService, ident booking.CallerIdentityResolver) *BookingGRPCServer {
	// workflowClient nil → the direct domain path; CreateBooking needs only
	// the saga and identity seams.
	return NewBookingGRPCServerWithSeams(svc, nil, ident, nil, nil, nil)
}

func tkt396Ctx(roles ...authz.Role) context.Context {
	return authz.WithTenantContext(context.Background(), &authz.TenantContext{
		TenantID: tkt396Kid,
		UserID:   "user-tkt396",
		Roles:    roles,
	})
}

func tkt396Req(t *testing.T) *bookingv1.CreateBookingRequest {
	t.Helper()
	tok, err := booking.NewIdempotencyToken()
	require.NoError(t, err)
	start := tkt396Now.Truncate(time.Minute)
	return &bookingv1.CreateBookingRequest{
		ProviderId:     tkt396Provider,
		SlotStartUtc:   start.Format(time.RFC3339),
		SlotEndUtc:     start.Add(2 * time.Hour).Format(time.RFC3339),
		IdempotencyKey: tok,
	}
}

// TestCreateBookingSingleConsumer (AC12 positive): one consumer role
// resolves, a booking is created, and the persisted row carries the
// resolved ConsumerID.
func TestCreateBookingSingleConsumer(t *testing.T) {
	svc, store := tkt396Saga()
	wantConsumer := "consumer-tkt396-single"
	ident := &tkt396Identity{ident: booking.CallerIdentity{ConsumerID: wantConsumer}}
	srv := tkt396Server(svc, ident)

	resp, err := srv.CreateBooking(tkt396Ctx(authz.RoleConsumer), tkt396Req(t))
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Equal(t, []booking.Role{booking.RoleConsumer}, ident.roles)

	bookingID := resp.GetTransition().GetBooking().GetId()
	require.NotEmpty(t, bookingID)
	require.Equal(t, 1, store.Count())
	rec, err := store.Get(context.Background(), tkt396Kid, bookingID)
	require.NoError(t, err)
	require.Equal(t, wantConsumer, rec.ConsumerID)
}

// TestCreateBookingMultiRoleRefusal (AC12): a consumer+independent claim
// is ambiguous; SelectRole refuses before the resolver runs, so no saga
// starts and no booking row is written.
func TestCreateBookingMultiRoleRefusal(t *testing.T) {
	svc, store := tkt396Saga()
	ident := &tkt396Identity{ident: booking.CallerIdentity{ConsumerID: "consumer-tkt396-multi"}}
	srv := tkt396Server(svc, ident)

	resp, err := srv.CreateBooking(
		tkt396Ctx(authz.RoleConsumer, authz.RoleIndependent), tkt396Req(t))
	require.Nil(t, resp)
	require.Equal(t, codes.Unavailable, status.Code(err))
	require.Empty(t, ident.roles) // resolver never reached → no saga, no row
	require.Equal(t, 0, store.Count())
}

// TestCreateBookingProviderOnlyRefusal (AC12): a provider-only claim
// resolves to a provider identity with no ConsumerID; the explicit
// guard refuses before the saga starts (no orphan booking row).
func TestCreateBookingProviderOnlyRefusal(t *testing.T) {
	svc, store := tkt396Saga()
	ident := &tkt396Identity{ident: booking.CallerIdentity{ProviderID: "provider-tkt396"}}
	srv := tkt396Server(svc, ident)

	resp, err := srv.CreateBooking(tkt396Ctx(authz.RoleIndependent), tkt396Req(t))
	require.Nil(t, resp)
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	require.Equal(t, []booking.Role{booking.RoleProvider}, ident.roles)
	require.Equal(t, 0, store.Count()) // no saga start, no booking row
}

// TestCreateBookingEmptyConsumerIDGuard (AC12): a resolver result with an
// empty ConsumerID is refused with FailedPrecondition before ReserveSlot,
// even for a single consumer role.
func TestCreateBookingEmptyConsumerIDGuard(t *testing.T) {
	svc, store := tkt396Saga()
	ident := &tkt396Identity{ident: booking.CallerIdentity{}}
	srv := tkt396Server(svc, ident)

	resp, err := srv.CreateBooking(tkt396Ctx(authz.RoleConsumer), tkt396Req(t))
	require.Nil(t, resp)
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	require.Equal(t, []booking.Role{booking.RoleConsumer}, ident.roles)
	require.Equal(t, 0, store.Count())
}
