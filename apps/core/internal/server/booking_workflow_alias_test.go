package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/booking"
	"go.temporal.io/sdk/testsuite"
)

// TKT-298 — registration-aliasing mismatch reproduction.
//
// Production wires the booking worker with DisableRegistrationAliasing: true
// (apps/core/internal/server/server.go) and registers the creation workflow
// ONLY under the type string "BookingCreation" (booking.WorkflowTypeCreate,
// booking/workflow.go RegisterBookingCreationWorker). Under such a registry
// the SDK's start-time resolution (GetWorkflowFunctionName, v1.49.0) decrees:
//
//   - a STRING workflow argument → used verbatim → start carries
//     "BookingCreation" → the registered type → executes;
//   - a FUNCTION workflow argument → the runtime fallback name
//     "BookingCreationWorkflow" → NO alias exists under disable-aliasing →
//     the worker looks up an unregistered type and fails with
//     "unable to find workflow type: BookingCreationWorkflow.
//     Supported types: [BookingCreation]" — the observed production failure.
//
// These tests pin both decreed type strings against the SDK itself, using
// the testsuite's SetDisableRegistrationAliasing knob (the same registry
// mode as the production worker). The observed failure-mode error string is
// reproduced verbatim by the suite's registry lookup path.
//
// Empirical SDK facts (v1.49.0) these tests rely on:
//   - SetDisableRegistrationAliasing(true) must be set BEFORE
//     NewTestWorkflowEnvironment; it checks registries created with
//     disableAliasing: true (internal/workflow_testsuite.go:189,
//     internal_workflow_testsuite.go:297).
//   - Executing by function in the testsuite AUTO-REGISTERS the function
//     (internal_workflow_testsuite.go:611), so the in-process env does not
//     reproduce the worker-side failure for a func argument directly; the
//     failure is reproduced on the failure-mode TYPE STRING itself
//     ("BookingCreationWorkflow"), which the real worker's lookup sees when
//     a func-decreed start reaches it — string arguments skip that
//     auto-register and go straight through the registry lookup.

// newAliasFixture builds an in-memory SagaService bound to a fresh
// booking-fixture store plus its env, so each subtest runs the saga hermetically.
func newAliasFixture(t *testing.T, aliasingDisabled bool) (*testsuite.TestWorkflowEnvironment, *booking.SagaService) {
	t.Helper()
	var suite testsuite.WorkflowTestSuite
	if aliasingDisabled {
		suite.SetDisableRegistrationAliasing(true)
	}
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
	return env, svc
}

func aliasFixtureArgs(t *testing.T, now time.Time) booking.CreationArgs {
	t.Helper()
	return booking.CreationArgs{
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
}

// TestWorkflowTypeArg_Decree pins the bridge's decree of the workflow
// argument against the SDK's GetWorkflowFunctionName rules: string →
// verbatim ("BookingCreation" fixes the start type); function → the
// runtime fallback name "BookingCreationWorkflow" (the failure mode's
// type string).
func TestWorkflowTypeArg_Decree(t *testing.T) {
	if got := workflowTypeArg(booking.WorkflowTypeCreate); got != booking.WorkflowTypeCreate {
		t.Fatalf("string decree = %q, want %q verbatim", got, booking.WorkflowTypeCreate)
	}
	const funcFallback = "BookingCreationWorkflow"
	if got := workflowTypeArg(booking.BookingCreationWorkflow); got != funcFallback {
		t.Fatalf("func decree = %q, want %q (SDK getFunctionName fallback)", got, funcFallback)
	}
}

// TestCreationWorkflow_DisableRegistrationAliasing reproduces the TKT-298
// mismatch against a disable-aliased registry — the production worker mode.
func TestCreationWorkflow_DisableRegistrationAliasing(t *testing.T) {
	now := time.Date(2026, 10, 4, 9, 0, 0, 0, time.UTC)

	t.Run("start by type string executes the registered saga", func(t *testing.T) {
		env, svc := newAliasFixture(t, true)
		booking.RegisterBookingCreationWorker(env, svc)

		args := aliasFixtureArgs(t, now)
		env.ExecuteWorkflow(booking.WorkflowTypeCreate, args) // string → decreed "BookingCreation"
		if err := env.GetWorkflowError(); err != nil {
			t.Fatalf("start-by-string workflow failed: %v", err)
		}
		var result booking.CreationResult
		if err := env.GetWorkflowResult(&result); err != nil {
			t.Fatalf("workflow result: %v", err)
		}
		if result.BookingID == "" {
			t.Fatal("workflow returned empty booking id")
		}
	})

	t.Run("start by failed func-decreed type string is unregistered", func(t *testing.T) {
		env, svc := newAliasFixture(t, true)
		booking.RegisterBookingCreationWorker(env, svc)

		// The registry has EXACTLY ONE registered workflow type,
		// "BookingCreation" — no alias is created under disable-aliasing,
		// so the func-fallback type string is unresolvable. Executing the
		// failure-mode type string exercises the suite's registry lookup
		// path (the same lookup the real worker performs) and must fail
		// with the observed production error, verbatim.
		defer func() {
			r := recover()
			if r == nil {
				t.Fatal("start-by-'BookingCreationWorkflow' did not fail the registry lookup")
			}
			msg := ""
			switch v := r.(type) {
			case error:
				msg = v.Error()
			case string:
				msg = v
			default:
				t.Fatalf("registry lookup failure is neither error nor string: %v", r)
			}
			if !strings.HasPrefix(msg, "unable to find workflow type: BookingCreationWorkflow") {
				t.Fatalf("panic %q does not name the failure-mode workflow type", msg)
			}
			if !strings.Contains(msg, "Supported types: [BookingCreation]") {
				t.Fatalf("panic %q does not list exactly the registered type", msg)
			}
		}()
		env.ExecuteWorkflow("BookingCreationWorkflow", aliasFixtureArgs(t, now))
	})

	t.Run("aliasing enabled resolves the function symbol", func(t *testing.T) {
		// Aliasing ENABLED (the testsuite default, and what the pre-fix
		// e2e accidentally ran under): registering "BookingCreation" with
		// aliasing on also maps the function fallback name to it, so a
		// start-by-function resolves and the workflow runs — the exact
		// reason the original e2e asserted nothing about the wire type.
		env, svc := newAliasFixture(t, false)
		booking.RegisterBookingCreationWorker(env, svc)

		args := aliasFixtureArgs(t, now)
		env.ExecuteWorkflow(booking.BookingCreationWorkflow, args)
		if err := env.GetWorkflowError(); err != nil {
			t.Fatalf("start-by-function failed under enabled aliasing: %v", err)
		}
		if !env.IsWorkflowCompleted() {
			t.Fatal("workflow did not complete under enabled aliasing")
		}
	})
}
