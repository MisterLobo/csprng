package journey

import (
	"context"
	"errors"
	"testing"

	"github.com/csprng/core/internal/provision"
	"go.temporal.io/sdk/client"
)

// stubTerminalResults is the reconciliation read seam for tests. It answers
// one scripted terminal result (or an unreadable error) and records calls so
// the tests can assert that retry actually consulted it.
type stubTerminalResults struct {
	res   WorkflowResult
	err   error
	calls int
}

func (s *stubTerminalResults) TerminalResult(_ context.Context, _ string) (WorkflowResult, error) {
	s.calls++
	if s.err != nil {
		return WorkflowResult{}, s.err
	}
	return s.res, nil
}

// settledInfraResult models the two historical rows: all five infra steps
// done, the retired seed failed, no final email record, Succeeded=false.
// Only the five infra steps belong to the reconciliation predicate.
func settledInfraResult() WorkflowResult {
	res := WorkflowResult{Succeeded: false}
	for _, step := range provision.OrderedSteps {
		res.Steps = append(res.Steps, StepResult{Name: string(step), Status: StepDone})
	}
	res.Steps = append(res.Steps, StepResult{Name: "seed_org_admin", Status: StepFailed})
	return res
}

// TestRetryReconcileSettled is the TKT-379 AC1-AC4 bar. Each subcase drives
// RetryTenant through the existing fixture (mem stores + NoopProvisionStarter)
// with a scripted terminal result.
func TestRetryReconcileSettled(t *testing.T) {
	ctx := context.Background()

	t.Run("all infra steps done transitions without re-provisioning", func(t *testing.T) {
		f := newFixture()
		id, sess := seedFailedRetry(t, f, "")
		reader := &stubTerminalResults{res: settledInfraResult()}
		f.svc.TerminalResults = reader

		out, code, err := f.svc.RetryTenant(ctx, sess, "acme", "")
		if err != nil || code != 202 || out.Status != StatusProvisioning {
			t.Fatalf("RetryTenant = %+v/%d/%v, want 202/provisioning", out, code, err)
		}
		if reader.calls != 1 {
			t.Fatalf("terminal result reads = %d, want 1", reader.calls)
		}
		if n := len(f.svc.Provisioner.(*NoopProvisionStarter).Started); n != 0 {
			t.Fatalf("StartProvisioning called %d times, want 0 (infra settled)", n)
		}
		row, err := f.tn.FindByID(ctx, id)
		if err != nil || row.Status != StatusProvisioning {
			t.Fatalf("row = %v/%v, want status provisioning (row-5 carrier edge)", row, err)
		}
	})

	t.Run("a failed infra step re-enters provisioning", func(t *testing.T) {
		f := newFixture()
		id, sess := seedFailedRetry(t, f, "")
		res := settledInfraResult()
		res.Steps[1].Status = StepFailed // an infra step, NOT the retired seed
		f.svc.TerminalResults = &stubTerminalResults{res: res}

		out, code, err := f.svc.RetryTenant(ctx, sess, "acme", "")
		if err != nil || code != 202 || out.Status != StatusProvisioning {
			t.Fatalf("RetryTenant = %+v/%d/%v, want 202/provisioning (re-entry)", out, code, err)
		}
		started := f.svc.Provisioner.(*NoopProvisionStarter).Started
		if len(started) != 1 || started[0].ID != id {
			t.Fatalf("StartProvisioning calls = %+v, want exactly one for %s", started, id)
		}
		row, _ := f.tn.FindByID(ctx, id)
		if row.Status != StatusProvisioning {
			t.Fatalf("row status = %q, want provisioning after re-entry", row.Status)
		}
	})

	t.Run("a missing infra step re-enters provisioning", func(t *testing.T) {
		f := newFixture()
		id, sess := seedFailedRetry(t, f, "")
		res := settledInfraResult()
		res.Steps = res.Steps[:len(res.Steps)-2] // drop one infra record
		f.svc.TerminalResults = &stubTerminalResults{res: res}

		if _, code, err := f.svc.RetryTenant(ctx, sess, "acme", ""); err != nil || code != 202 {
			t.Fatalf("RetryTenant = %d/%v, want 202 (re-entry)", code, err)
		}
		if n := len(f.svc.Provisioner.(*NoopProvisionStarter).Started); n != 1 {
			t.Fatalf("StartProvisioning calls = %d, want 1", n)
		}
		row, _ := f.tn.FindByID(ctx, id)
		if row.Status != StatusProvisioning {
			t.Fatalf("row status = %q, want provisioning after re-entry", row.Status)
		}
	})

	t.Run("unreadable result refuses visibly", func(t *testing.T) {
		f := newFixture()
		id, sess := seedFailedRetry(t, f, "")
		f.svc.TerminalResults = &stubTerminalResults{err: errors.New("temporal unavailable")}

		_, _, err := f.svc.RetryTenant(ctx, sess, "acme", "")
		je := AsJourneyError(err)
		if je == nil || je.Code != CodeTransitionUnavailable || je.HTTPStatus != 503 {
			t.Fatalf("refusal = %v, want %s/503", je, CodeTransitionUnavailable)
		}
		if n := len(f.svc.Provisioner.(*NoopProvisionStarter).Started); n != 0 {
			t.Fatalf("StartProvisioning called %d times, want 0 on unreadable result", n)
		}
		row, _ := f.tn.FindByID(ctx, id)
		if row.Status != StatusProvisioningFailed {
			t.Fatalf("row status = %q, want unchanged provisioning_failed", row.Status)
		}
	})
}

// resultStubClient adapts the shared Temporal stub so GetWorkflow(...).Get
// serves a WorkflowResult — the exact seam TerminalResult reads. It records
// the workflow ID to prove the provision-kind identity is used.
type resultStubClient struct {
	stubTemporalClient
	result WorkflowResult
	err    error
	gotID  string
}

func (c *resultStubClient) GetWorkflow(_ context.Context, workflowID, runID string) client.WorkflowRun {
	c.gotID = workflowID
	return &stubWorkflowRun{id: workflowID, runID: runID, result: c.result, err: c.err}
}

// TestTerminalResultReadSeam exercises the production read method against the
// hermetic stub: the provision-kind ID, the returned result, and the three
// fail-closed shapes (miswired client, unreadable result, no step records).
func TestTerminalResultReadSeam(t *testing.T) {
	ctx := context.Background()

	c := &resultStubClient{result: settledInfraResult()}
	exec, err := NewTemporalWorkflowExecutor(c, stubConfig())
	if err != nil {
		t.Fatalf("NewTemporalWorkflowExecutor: %v", err)
	}
	res, err := exec.TerminalResult(ctx, "id-1")
	if err != nil {
		t.Fatalf("TerminalResult: %v", err)
	}
	if !infraSettled(res) {
		t.Fatalf("TerminalResult = %+v, want all five infra steps done", res)
	}
	wantID := WorkflowIDForTenantKind("id-1", WorkflowIDKindProvision)
	if c.gotID != wantID {
		t.Fatalf("workflow id = %q, want %q", c.gotID, wantID)
	}

	if _, err := (&TemporalWorkflowExecutor{}).TerminalResult(ctx, "id-1"); err == nil {
		t.Fatal("nil client should fail closed")
	}
	c.err = errors.New("temporal unavailable")
	if _, err := exec.TerminalResult(ctx, "id-1"); err == nil {
		t.Fatal("unreadable result should fail closed")
	}
	c.err = nil
	c.result = WorkflowResult{}
	if _, err := exec.TerminalResult(ctx, "id-1"); err == nil {
		t.Fatal("result with no step records should fail closed")
	}
}
