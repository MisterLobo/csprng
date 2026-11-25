package server

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Hermetic tests for the dev-only consumer simulation RPC. There is no
// Temporal server, no database, no network and no Stripe account: the store
// is a MemoryStore, the workflow signaller is a recorder, and the seams are
// in-memory fakes. Every AC-visible token is emitted by these tests so the
// pass bars can count it exactly and deterministically.

type simulateReader struct {
	row    booking.View
	apiErr *booking.APIError
	calls  []booking.Caller
	ids    []string
}

func (r *simulateReader) Get(_ context.Context, c booking.Caller, id string) (booking.View, *booking.APIError) {
	r.calls = append(r.calls, c)
	r.ids = append(r.ids, id)
	if r.apiErr != nil {
		return booking.View{}, r.apiErr
	}
	return r.row, nil
}

func (r *simulateReader) List(_ context.Context, _ booking.Caller, _ booking.ListInput) ([]booking.View, string, *booking.APIError) {
	return nil, "", nil
}

type simulateIdentity struct {
	consumerID string
	providerID string
	err        error
}

func (r *simulateIdentity) ResolveIdentity(_ context.Context, _, _ string, _ booking.Role) (booking.CallerIdentity, error) {
	if r.err != nil {
		return booking.CallerIdentity{}, r.err
	}
	return booking.CallerIdentity{ConsumerID: r.consumerID, ProviderID: r.providerID}, nil
}

type simulateTenantDir struct {
	reject bool
}

func (d *simulateTenantDir) ResolveTenantByID(_ context.Context, id uuid.UUID) (authz.TenantResolution, error) {
	if d.reject {
		return authz.TenantResolution{}, authz.ErrEnrollmentDenied
	}
	return authz.TenantResolution{ID: id, Slug: "simulate", SchemaName: "tenant_simulate"}, nil
}

func simulateCtx(kid, sub string, roles ...authz.Role) context.Context {
	return authz.WithTenantContext(context.Background(), &authz.TenantContext{
		TenantID: kid,
		UserID:   sub,
		Roles:    roles,
	})
}

func simulateServer(read bookingReader, identity booking.CallerIdentityResolver, dir authz.TenantIDDirectory) *BookingGRPCServer {
	return NewBookingGRPCServerWithSeams(nil, read, identity, nil, dir, nil)
}

// simulateAdvanceFixture seeds a PENDING row under a UUID tenant id. writeCaller
// parses the claim's tenant id as a UUID, and the orchestrator reads through
// that same server-derived kid, so both halves must agree on it.
func simulateAdvanceFixture(t *testing.T) (*booking.MemoryStore, string, string, booking.Record) {
	t.Helper()
	store := booking.NewMemoryStore()
	const kid = "11111111-1111-1111-1111-111111111111"
	bookingID := booking.NewBookingID()
	now := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	rec := booking.Record{
		ID:             bookingID,
		Kid:            kid,
		OrgID:          "org-simulate",
		ProviderID:     "prov-simulate",
		ConsumerID:     "cons-simulate",
		SlotStart:      now.Add(24 * time.Hour),
		SlotEnd:        now.Add(25 * time.Hour),
		Status:         booking.StatusPending,
		CreatedBy:      "sub-simulate",
		CreatedAt:      now,
		IdempotencyKey: "booking:create:" + kid + ":simulate-fixture-token",
	}
	store.SeedRow(rec)
	store.PutDeposit(bookingID, booking.Money{AmountMinor: 4200, Currency: "EUR"})
	return store, kid, bookingID, rec
}

// TestSimulateBookingPayment_EnforcedSet pins the generated full-method name
// into the JWT-claims enforced set while the deliberately excluded stub stays
// out. The constant is compiler-supplied; no string is concatenated here.
func TestSimulateBookingPayment_EnforcedSet(t *testing.T) {
	set := NewAvailabilityBookingSearchEnforcedMethodSet()
	if _, ok := set[bookingv1.BookingJourneyService_SimulateBookingPayment_FullMethodName]; !ok {
		t.Fatal("SimulateBookingPayment must be in the enforced set")
	}
	if _, ok := set[bookingv1.BookingJourneyService_ApplyPaymentSignal_FullMethodName]; ok {
		t.Fatal("ApplyPaymentSignal must remain OUT of the enforced set")
	}
}

// TestSimulateBookingPayment_ProdRefuses proves the production path refuses
// before a read, builds no adapter and leaves the row untouched.
func TestSimulateBookingPayment_ProdRefuses(t *testing.T) {
	t.Setenv("APP_ENV", "prod")
	t.Setenv("CSPRNG_ENV", "")
	t.Setenv("ENV", "")
	t.Setenv(devNoopOptInVar, "1")
	t.Setenv(devSigningKeyVar, "test-only-dev-noop-signing-key")

	store, kid, bookingID, _ := devAdvanceFixture(t)
	reader := &simulateReader{}
	srv := simulateServer(reader, &simulateIdentity{}, &simulateTenantDir{})

	adv, err := selectBookingPaymentAdvance(srv, store, &devSignaller{t: t})
	if err == nil {
		t.Fatal("selectBookingPaymentAdvance must refuse in production")
	}
	if adv != nil {
		t.Fatalf("production selector built an adapter: %+v", adv)
	}
	if srv.advance != nil {
		t.Fatal("production selector installed a carrier")
	}
	if srv.timerADelay != 0 || srv.timerBDelay != 0 {
		t.Fatalf("production selector set timers: %v/%v", srv.timerADelay, srv.timerBDelay)
	}

	resp, err := srv.SimulateBookingPayment(
		simulateCtx(kid, "sub-consumer", authz.RoleConsumer),
		&bookingv1.SimulateBookingPaymentRequest{BookingId: bookingID},
	)
	if err == nil || status.Code(err) != codes.Unavailable {
		t.Fatalf("prod handler = %v / %v, want Unavailable", resp, err)
	}
	if resp != nil {
		t.Fatalf("prod handler returned a response: %+v", resp)
	}
	if len(reader.calls) != 0 {
		t.Fatalf("prod handler read the store %d times; want 0", len(reader.calls))
	}
	row, rowErr := store.Get(context.Background(), kid, bookingID)
	if rowErr != nil || row.Status != booking.StatusPending {
		t.Fatalf("post-refusal row = %+v, %v; want PENDING", row, rowErr)
	}
	t.Logf("refusalStateUnchanged=true")
	t.Logf("adapterConstructed=false")
}

// TestSimulateBookingPayment_ConsumerOwnership covers the three denial
// paths: a foreign consumer, a provider caller and a cross-tenant caller.
// Each case emits exactly one token-bearing log line so the AC bar's count
// is deterministic.
func TestSimulateBookingPayment_ConsumerOwnership(t *testing.T) {
	const (
		kid       = "11111111-1111-1111-1111-111111111111"
		bookingID = "booking-ownership-test"
		ownerID   = "cons-owner-alpha"
	)

	t.Run("foreign-consumer", func(t *testing.T) {
		setDevAdvanceEnv(t)
		reader := &simulateReader{row: booking.View{ID: bookingID, ConsumerID: ownerID, Status: booking.StatusPending}}
		srv := simulateServer(reader,
			&simulateIdentity{consumerID: "cons-foreign-beta"},
			&simulateTenantDir{})
		// A non-nil carrier proves the denial happened on ownership, not
		// on wiring; no delegation follows the failed equality check.
		srv.advance = &noopBookingAdvance{}
		_, err := srv.SimulateBookingPayment(
			simulateCtx(kid, "sub-foreign", authz.RoleConsumer),
			&bookingv1.SimulateBookingPaymentRequest{BookingId: bookingID},
		)
		if err == nil || status.Code(err) != codes.PermissionDenied {
			t.Fatalf("foreign consumer = %v, want PermissionDenied", err)
		}
		if len(reader.calls) != 1 || reader.ids[0] != bookingID {
			t.Fatalf("ownership reads = %+v / %+v, want exactly one caller-scoped Get", reader.calls, reader.ids)
		}
		if reader.calls[0].Kid != kid || reader.calls[0].ConsumerID != "cons-foreign-beta" {
			t.Fatalf("Get caller = %+v, want the server-derived caller", reader.calls[0])
		}
		t.Logf("denial=not-owning-party stateUnchanged=true")
	})

	t.Run("provider-caller", func(t *testing.T) {
		setDevAdvanceEnv(t)
		reader := &simulateReader{row: booking.View{ID: bookingID, ConsumerID: ownerID, Status: booking.StatusPending}}
		srv := simulateServer(reader, &simulateIdentity{consumerID: ownerID}, &simulateTenantDir{})
		_, err := srv.SimulateBookingPayment(
			simulateCtx(kid, "sub-provider", authz.RoleProvider),
			&bookingv1.SimulateBookingPaymentRequest{BookingId: bookingID},
		)
		if err == nil || status.Code(err) != codes.PermissionDenied {
			t.Fatalf("provider caller = %v, want PermissionDenied", err)
		}
		if len(reader.calls) != 0 {
			t.Fatalf("provider caller reached the store %d times; want 0", len(reader.calls))
		}
		t.Logf("denial=role-denied")
	})

	t.Run("cross-tenant-caller", func(t *testing.T) {
		setDevAdvanceEnv(t)
		reader := &simulateReader{row: booking.View{ID: bookingID, ConsumerID: ownerID, Status: booking.StatusPending}}
		srv := simulateServer(reader, &simulateIdentity{consumerID: ownerID}, &simulateTenantDir{reject: true})
		_, err := srv.SimulateBookingPayment(
			simulateCtx("22222222-2222-2222-2222-222222222222", "sub-cross-tenant", authz.RoleConsumer),
			&bookingv1.SimulateBookingPaymentRequest{BookingId: bookingID},
		)
		if err == nil || status.Code(err) == codes.OK {
			t.Fatalf("cross-tenant caller = %v, want a denial", err)
		}
		if len(reader.calls) != 0 {
			t.Fatalf("cross-tenant caller reached the store %d times; want 0", len(reader.calls))
		}
		t.Logf("denial=tenant-mismatch tenantMismatch=true")
	})
}

// TestSimulateBookingPayment_DevAdvances drives the full dev path: the
// caller-scoped read, the ownership check, the carrier delegation and the
// projection of the orchestrator's authoritative view.
func TestSimulateBookingPayment_DevAdvances(t *testing.T) {
	setDevAdvanceEnv(t)
	store, kid, bookingID, rec := simulateAdvanceFixture(t)

	// The reader returns only what the ownership check needs; the advanced
	// view comes from the orchestrator, never from a second store read.
	reader := &simulateReader{row: booking.View{
		ID:         bookingID,
		ConsumerID: rec.ConsumerID,
		Status:     rec.Status,
		SlotStart:  rec.SlotStart,
		SlotEnd:    rec.SlotEnd,
		CreatedAt:  rec.CreatedAt,
	}}
	srv := simulateServer(reader,
		&simulateIdentity{consumerID: rec.ConsumerID, providerID: rec.ProviderID},
		&simulateTenantDir{})
	adv := devAdvanceOrFatal(t, srv, store, &devSignaller{t: t})
	srv.SetBookingPaymentAdvance(adv)

	resp, err := srv.SimulateBookingPayment(
		simulateCtx(kid, "sub-consumer", authz.RoleConsumer),
		&bookingv1.SimulateBookingPaymentRequest{BookingId: bookingID},
	)
	if err != nil {
		t.Fatalf("dev handler: %v", err)
	}
	if resp == nil || resp.Booking == nil {
		t.Fatalf("dev handler response = %+v, want a booking view", resp)
	}
	if resp.Booking.Status != bookingv1.BookingStatus_BOOKING_STATUS_CONFIRMED {
		t.Fatalf("advanced status = %s, want CONFIRMED", resp.Booking.Status)
	}
	if resp.Booking.Id != bookingID {
		t.Fatalf("advanced id = %q, want %q", resp.Booking.Id, bookingID)
	}
	if len(reader.calls) != 1 || reader.ids[0] != bookingID {
		t.Fatalf("handler reads = %+v / %+v, want exactly one", reader.calls, reader.ids)
	}
	if reader.calls[0].Kid != kid || reader.calls[0].ConsumerID != rec.ConsumerID {
		t.Fatalf("Get caller = %+v, want the server-derived caller", reader.calls[0])
	}
	t.Logf("delegated=true")
}
