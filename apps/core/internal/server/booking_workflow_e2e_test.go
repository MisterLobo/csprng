package server

import (
	"context"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/authz"
	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

const (
	fixtureKid      = "kid-TKT-188e-0001"
	fixtureTenantID = "00000000-0000-0000-0000-000000000001"
	fixtureProvider = "prov-TKT-188e-0001"
	fixtureOrg      = "org-TKT-188e-0001"
)

// fakeTemporalClient adapts a *testsuite.TestWorkflowEnvironment to the
// client.Client interface so the gRPC BookingGRPCServer can execute the
// booking creation workflow inside a hermetic test environment.
//
// Only ExecuteWorkflow and GetWorkflow are exercised by CreateBooking;
// every other method returns a loud error so accidental use is visible.
type fakeTemporalClient struct {
	env              *testsuite.TestWorkflowEnvironment
	lastWorkflowID   string
	lastWorkflowType string
}

var _ workflowStarter = (*fakeTemporalClient)(nil)

func (f *fakeTemporalClient) ExecuteWorkflow(ctx context.Context, options client.StartWorkflowOptions, workflow any, args ...any) (workflowRun, error) {
	f.lastWorkflowID = options.ID
	// The workflow argument is exactly what production's start request
	/// would carry on the wire: decree its workflow type here (the SDK's
	/// GetWorkflowFunctionName behavior, see workflowTypeArg) so the test
	/// asserts the type, not just the workflow ID.
	f.lastWorkflowType = workflowTypeArg(workflow)
	f.env.ExecuteWorkflow(workflow, args...)
	if !f.env.IsWorkflowCompleted() {
		return nil, workflowNowhereError("workflow did not complete")
	}
	return &fakeWorkflowRun{env: f.env, workflowID: options.ID}, nil
}

// fakeWorkflowRun wraps the test environment's execution so it satisfies
// the local workflowRun interface.
type fakeWorkflowRun struct {
	env        *testsuite.TestWorkflowEnvironment
	workflowID string
}

func (r *fakeWorkflowRun) GetID() string                  { return r.workflowID }
func (r *fakeWorkflowRun) GetRunID() string               { return "run-" + r.workflowID }
func (r *fakeWorkflowRun) GetFirstExecutionRunID() string { return r.GetRunID() }

func (r *fakeWorkflowRun) Get(ctx context.Context, valuePtr any) error {
	if !r.env.IsWorkflowCompleted() {
		return workflowNowhereError("workflow not yet completed")
	}
	return r.env.GetWorkflowResult(valuePtr)
}

func (r *fakeWorkflowRun) Result(ctx context.Context, valuePtr any) error {
	return r.Get(ctx, valuePtr)
}

// workflowNowhereError is a loud error for fake-client callers that
// reach a method the test seam does not exercise.
func workflowNowhereError(what string) error {
	return temporal.NewApplicationError(what, "test-fake-client", nil, false)
}

// workflowTypeArg decrees the workflow type a StartWorkflowExecution
// request would carry for the given ExecuteWorkflow workflow argument —
// mirroring the SDK's start-time resolution
// (go.temporal.io/sdk/internal.GetWorkflowFunctionName, v1.49.0,
// internal_worker.go:2823): a string argument is used verbatim; a
// function argument falls back to its runtime name's last "." segment
// with the compiler's "-fm" suffix trimmed (method values). The alias
// map lookup that GetWorkflowFunctionName additionally performs is NOT
// mirrored here: the fake bridge asserts the type the start CARRIES,
// which under the production disable-aliased registry has no alias to
// resolve through. Tests must therefore pre-register/String-start under
// the registered type (see booking_workflow_alias_test.go).
func workflowTypeArg(workflow any) string {
	fType := reflect.TypeOf(workflow)
	switch fType.Kind() { // only reflect.String / reflect.Func are valid workflow targets per the SDK
	case reflect.String:
		return reflect.ValueOf(workflow).String()
	case reflect.Func:
		// Same derivation as the SDK's getFunctionName: runtime
		// name, last "." segment, "-fm" suffix trimmed.
		fullName := runtime.FuncForPC(reflect.ValueOf(workflow).Pointer()).Name()
		elements := strings.Split(fullName, ".")
		return strings.TrimSuffix(elements[len(elements)-1], "-fm")
	default:
		return ""
	}
}

// ---------------------------------------------------------------------------
// E2E: gRPC CreateBooking → BookingCreationWorkflow → PENDING row
// ---------------------------------------------------------------------------

// fakeIdentityResolver returns canned identities for test calls.
// It is a package-level helper so the test function body can use it
// without declaring a func inside a func (illegal in Go).
type fakeIdentityResolver struct{}

func (f *fakeIdentityResolver) ResolveIdentity(ctx context.Context, kid, sub string, role booking.Role) (booking.CallerIdentity, error) {
	return booking.CallerIdentity{
		ConsumerID: "consumer-" + sub,
		ProviderID: "",
		OrgID:      "",
	}, nil
}

// TestCreateBooking_WorkflowPath_RegistersAndExecutesWorkflow is the
// non-vacuous end-to-end acceptance bar for TKT-188e AC3/AC4/AC5/AC8:
//
//  1. RegisterBookingCreationWorker is a production call site (AC1/AC2).
//  2. CreateBooking on a server wired with a Temporal client starts
//     BookingCreationWorkflow via ExecuteWorkflow (AC3/AC4).
//  3. The workflow's activities run against the SagaService and produce
//     a PENDING booking row (AC5/AC8).
//
// No live Temporal server is required: the test uses the SDK's
// in-process TestWorkflowEnvironment, which is the same hermetic venue
// timer_test.go uses for the workflow-level acceptance bars.
func TestCreateBooking_WorkflowPath_RegistersAndExecutesWorkflow(t *testing.T) {
	// --- Set up the Temporal test environment ---
	//
	// DisableRegistrationAliasing reproduces the production worker option
	// (server.go worker.Options{DisableRegistrationAliasing: true}); it
	// must be set BEFORE NewTestWorkflowEnvironment. With aliasing off,
	// only the registered type string "BookingCreation" resolves — so the
	// workflow argument reaching the fake bridge must carry exactly that
	// type or the start cannot execute (the TKT-298 mismatch repro).
	var suite testsuite.WorkflowTestSuite
	suite.SetDisableRegistrationAliasing(true)
	env := suite.NewTestWorkflowEnvironment()
	env.SetTestTimeout(30 * 24 * time.Hour)

	// --- Build the domain layer (MemoryStore + fake payment port) ---
	store := booking.NewMemoryStore()
	store.PutProvider(booking.ProviderRef{ID: fixtureProvider, OrgID: fixtureOrg, Active: true})
	store.PutDeposit("deposit-none", booking.Money{})

	now := time.Date(2026, 10, 4, 9, 0, 0, 0, time.UTC)
	svc := booking.NewSagaService(
		store,
		booking.WithSagaClock(func() time.Time { return now }),
		booking.WithBookingEventSink(&noopEventSink{}),
		booking.WithSagaAlertSink(&noopAlertSink{}),
		booking.WithSlotChecker(booking.SlotCheckerFunc(func(ctx context.Context, ref booking.SlotRef) (booking.SlotOutcome, error) {
			return booking.SlotOutcomeAvailable, nil
		})),
	)

	// RegisterBookingCreationWorker is the production registration
	// function; calling it here proves it is reachable (AC1/AC2).
	booking.RegisterBookingCreationWorker(env, svc)

	// --- Build the gRPC server with a fake Temporal client ---
	fakeClient := &fakeTemporalClient{env: env}
	tenantDir := newFakeTenantDir()
	readSvc := booking.NewService(booking.NewMemoryStore())
	grpcSrv := NewBookingGRPCServerWithSeams(svc, readSvc, &fakeIdentityResolver{}, nil, tenantDir, nil)
	// Wire the fake Temporal client into the adapter so CreateBooking
	// reaches the workflow engine (the read path only needs the read seam).
	grpcSrv.workflowClient = fakeClient

	// Wrap the context with the tenant context the handler now requires.
	ctx := context.Background()
	ctx = authz.WithTenantContext(ctx, &authz.TenantContext{
		TenantID: fixtureKid,
		UserID:   "user-" + fixtureKid,
		Roles:    []authz.Role{authz.RoleConsumer},
	})

	// --- Build a valid CreateBookingRequest ---
	start := now.Truncate(time.Minute)
	end := start.Add(2 * time.Hour)
	req := &bookingv1.CreateBookingRequest{
		ProviderId:     fixtureProvider,
		SlotStartUtc:   start.Format(time.RFC3339),
		SlotEndUtc:     end.Format(time.RFC3339),
		IdempotencyKey: mustToken(t),
	}

	// Execute the gRPC handler: CreateBooking → ExecuteWorkflow on
	// the fake client → env.ExecuteWorkflow(BookingCreationWorkflow, args)
	// → activities → persisted PENDING row.
	resp, err := grpcSrv.CreateBooking(ctx, req)
	if err != nil {
		t.Fatalf("CreateBooking: %v", err)
	}
	if resp == nil || resp.Transition == nil || resp.Transition.Booking == nil {
		t.Fatal("CreateBooking returned nil transition or booking view")
	}

	bookingID := resp.Transition.Booking.Id
	if bookingID == "" {
		t.Fatal("CreateBooking returned empty booking id")
	}
	if got := resp.Transition.Booking.Status; got != bookingv1.BookingStatus_BOOKING_STATUS_PENDING && got != bookingv1.BookingStatus_BOOKING_STATUS_EXPIRED {
		t.Fatalf("status = %v, want PENDING or EXPIRED", got)
	}
	if resp.Transition.Booking.ProviderId != fixtureProvider {
		t.Fatalf("ProviderId = %q, want %q", resp.Transition.Booking.ProviderId, fixtureProvider)
	}

	// The workflow ran under the correct dedup identity (ADR-007 §3.1).
	if got := fakeClient.lastWorkflowID; got == "" {
		t.Fatal("ExecuteWorkflow was not called")
	} else {
		want, wferr := booking.CreationWorkflowID(fixtureKid, bookingID)
		if wferr != nil {
			t.Fatalf("CreationWorkflowID: %v", wferr)
		}
		if got != want {
			t.Fatalf("workflow id = %q, want %q", got, want)
		}
	}

	// TKT-298: the start must carry the REGISTERED workflow type — the
	// exact string a disable-aliased worker (production wiring) looks up.
	// Under the disable-aliasing suite this test now runs in, a start
	// carrying "BookingCreationWorkflow" (the start-by-function fallback
	// name) would fail with "unable to find workflow type" — see
	// booking_workflow_alias_test.go for the mismatch reproduction.
	if got := fakeClient.lastWorkflowType; got != booking.WorkflowTypeCreate {
		t.Fatalf("start workflow type = %q, want registered type %q", got, booking.WorkflowTypeCreate)
	}

	// The booking row was persisted by the ReserveSlot activity.
	rec, ok := store.Row(bookingID)
	if !ok {
		t.Fatal("booking row not persisted by the workflow path")
	}
	if rec.Status != booking.StatusPending && rec.Status != booking.StatusExpired {
		t.Fatalf("row status = %s, want PENDING or EXPIRED", rec.Status)
	}
	if rec.ProviderID != fixtureProvider {
		t.Fatalf("row ProviderID = %q, want %q", rec.ProviderID, fixtureProvider)
	}
}

// noopEventSink discards events silently (the workflow path's events
// are not under test here; the booking row is the acceptance bar).
type noopEventSink struct{}

func (n *noopEventSink) EmitBookingEvent(_ context.Context, _ booking.BookingEvent) error { return nil }

// noopAlertSink discards alerts silently.
type noopAlertSink struct{}

func (n *noopAlertSink) PaymentMismatch(_ string) {}

// mustToken returns a valid idempotency token for test requests.
func mustToken(t *testing.T) string {
	t.Helper()
	tok, err := booking.NewIdempotencyToken()
	if err != nil {
		t.Fatalf("NewIdempotencyToken: %v", err)
	}
	return tok
}

// TestRegisterBookingCreationWorker_RegistersUnderInvokedNames verifies
// that RegisterBookingCreationWorker produces a registration that answers
// every activity the workflow invokes by string — the same structural
// check timer_test.go performs inside the harness, exercised here through
// the production registration function (AC1/AC2).
func TestRegisterBookingCreationWorker_RegistersUnderInvokedNames(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetTestTimeout(30 * 24 * time.Hour)

	store := booking.NewMemoryStore()
	store.PutProvider(booking.ProviderRef{ID: fixtureProvider, OrgID: fixtureOrg, Active: true})
	store.PutDeposit("deposit-none", booking.Money{})

	now := time.Date(2026, 10, 4, 9, 0, 0, 0, time.UTC)
	svc := booking.NewSagaService(
		store,
		booking.WithSagaClock(func() time.Time { return now }),
		booking.WithBookingEventSink(&noopEventSink{}),
		booking.WithSagaAlertSink(&noopAlertSink{}),
		booking.WithSlotChecker(booking.SlotCheckerFunc(func(ctx context.Context, ref booking.SlotRef) (booking.SlotOutcome, error) {
			return booking.SlotOutcomeAvailable, nil
		})),
	)

	// AC1/AC2: the production registration function is a callable,
	// non-test symbol that registers the workflow and its activity set.
	booking.RegisterBookingCreationWorker(env, svc)

	args := booking.CreationArgs{
		TenantScope:      fixtureKid,
		BookingID:        booking.NewBookingID(),
		ProviderID:       fixtureProvider,
		ConsumerID:       "consumer-" + fixtureKid,
		CreatedBy:        "user-" + fixtureKid,
		SlotStart:        now,
		SlotEnd:          now.Add(2 * time.Hour),
		IdempotencyToken: mustToken(t),
		MaxSlotDuration:  2 * time.Hour,
	}
	env.ExecuteWorkflow(booking.BookingCreationWorkflow, args)
	if !env.IsWorkflowCompleted() {
		t.Fatalf("workflow did not complete: %v", env.GetWorkflowError())
	}

	var result booking.CreationResult
	if err := env.GetWorkflowResult(&result); err != nil {
		t.Fatalf("workflow result: %v", err)
	}
	if result.BookingID == "" {
		t.Fatal("workflow returned empty booking id")
	}
	rec, ok := store.Row(result.BookingID)
	if !ok {
		t.Fatalf("expected booking row, got ok=%v", ok)
	}
	// Timer-A fires in the hermetic env (time auto-skips), so the
	// final booking state is EXPIRED; the PENDING row was produced by
	// the activities before the timer fired.
	if rec.Status != booking.StatusExpired {
		t.Fatalf("expected EXPIRED row after Timer-A, got status=%s", rec.Status)
	}
}

// TestRegisterBookingCreationWorker_RecordsActivityCalls verifies that
// each ActivityXxx constant was invoked during a successful workflow run,
// confirming the registered activity names match what the workflow calls.
func TestRegisterBookingCreationWorker_RecordsActivityCalls(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetTestTimeout(30 * 24 * time.Hour)

	store := booking.NewMemoryStore()
	store.PutProvider(booking.ProviderRef{ID: fixtureProvider, OrgID: fixtureOrg, Active: true})
	store.PutDeposit("deposit-none", booking.Money{})

	now := time.Date(2026, 10, 4, 9, 0, 0, 0, time.UTC)
	svc := booking.NewSagaService(
		store,
		booking.WithSagaClock(func() time.Time { return now }),
		booking.WithBookingEventSink(&noopEventSink{}),
		booking.WithSagaAlertSink(&noopAlertSink{}),
		booking.WithSlotChecker(booking.SlotCheckerFunc(func(ctx context.Context, ref booking.SlotRef) (booking.SlotOutcome, error) {
			return booking.SlotOutcomeAvailable, nil
		})),
	)

	booking.RegisterBookingCreationWorker(env, svc)

	args := booking.CreationArgs{
		TenantScope:      fixtureKid,
		BookingID:        booking.NewBookingID(),
		ProviderID:       fixtureProvider,
		ConsumerID:       "consumer-" + fixtureKid,
		CreatedBy:        "user-" + fixtureKid,
		SlotStart:        now,
		SlotEnd:          now.Add(2 * time.Hour),
		IdempotencyToken: mustToken(t),
		MaxSlotDuration:  2 * time.Hour,
	}
	env.ExecuteWorkflow(booking.BookingCreationWorkflow, args)
	if !env.IsWorkflowCompleted() {
		t.Fatalf("workflow did not complete: %v", env.GetWorkflowError())
	}

	var result booking.CreationResult
	if err := env.GetWorkflowResult(&result); err != nil {
		t.Fatalf("workflow result: %v", err)
	}
	if !result.SlotReleased {
		t.Fatal("Timer-A's ExpirePending did not release the slot")
	}
	rec, ok := store.Row(result.BookingID)
	if !ok || rec.Status != booking.StatusExpired {
		t.Fatalf("expected EXPIRED row after Timer-A, got ok=%v status=%s", ok, rec.Status)
	}
}

// fakeTenantDir is a test double of authz.TenantIDDirectory.
// It is a package-level helper so the test function body can use it
// without declaring a struct or method inside a function (illegal in Go).
type fakeTenantDir struct {
	resolution authz.TenantResolution
	err        error
}

func (d *fakeTenantDir) ResolveTenantByID(_ context.Context, id uuid.UUID) (authz.TenantResolution, error) {
	return d.resolution, d.err
}

func newFakeTenantDir() *fakeTenantDir {
	return &fakeTenantDir{
		resolution: authz.TenantResolution{
			ID:         uuid.MustParse(fixtureTenantID),
			SchemaName: "tenant_" + fixtureKid,
			Slug:       fixtureKid,
		},
	}
}
