package journey

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/csprng/core/internal/provision"
)

// execScript holds controllable executor work funcs with call counts.
// The seed path mirrors production: unless seedErr is scripted, it
// routes through provision.CompleteSeed with the wired seeder so
// deferral/notify semantics match the live provisioner.
type execScript struct {
	mu        sync.Mutex
	stepCalls map[provision.StepName]int
	runs      atomic.Int32
	failFirst int // fail the first N RunStep CALLS overall, then succeed
	failErr   error
	seedErr   error
	seeder    provision.Seeder
	block     chan struct{} // when non-nil, first temporal call blocks until closed
	blocked   atomic.Bool
}

func newExecScript() *execScript {
	return &execScript{stepCalls: make(map[provision.StepName]int)}
}

func (s *execScript) deps() ExecutorDeps {
	return ExecutorDeps{
		RunStep: func(_ context.Context, step provision.StepName, _ string) error {
			if step == provision.StepTemporalNamespace && s.block != nil && s.blocked.CompareAndSwap(false, true) {
				<-s.block
			}
			s.mu.Lock()
			s.stepCalls[step]++
			n := 0
			for _, c := range s.stepCalls {
				n += c
			}
			s.mu.Unlock()
			if n <= s.failFirst {
				return s.failErr
			}
			return nil
		},
		CompleteSeed: func(ctx context.Context, tenantID, _ string, creator string) error {
			if s.seedErr != nil {
				return s.seedErr
			}
			if s.seeder != nil {
				return provision.CompleteSeed(ctx, s.seeder, provision.SeedRequest{TenantID: tenantID, UserID: creator})
			}
			return nil
		},
		Retry: RetryPolicy{MaxAttempts: 3, InitialInterval: time.Nanosecond},
	}
}

func newTestExecutor(s *execScript) *InProcessExecutor {
	e := NewInProcessExecutor(s.deps())
	e.Sleep = func(time.Duration) {} // hermetic: no real backoff waits
	return e
}

func waitTerminal(t *testing.T, e *InProcessExecutor, workflowID string) WorkflowSnapshot {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	snap, err := e.Wait(ctx, workflowID)
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if !snap.Terminal || snap.Result == nil {
		t.Fatalf("snapshot = %+v, want terminal result", snap)
	}
	return snap
}

func TestExecutorStartValidatesInput(t *testing.T) {
	s := newExecScript()
	e := newTestExecutor(s)
	if _, err := e.Start(context.Background(), ProvisionWorkflowInput{Slug: testSlug}); err == nil {
		t.Error("expected validation error for missing tenant id")
	}
	if _, ok := e.Snapshot(WorkflowIDForTenant("")); !ok {
		// No run recorded — validation precedes registration.
	} else {
		t.Error("invalid input must not register a run")
	}
}

func TestExecutorStartRejectsCancelledContext(t *testing.T) {
	s := newExecScript()
	e := newTestExecutor(s)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.Start(ctx, testInput()); err == nil {
		t.Error("expected error for cancelled start context")
	}
}

func TestExecutorRunSucceedsEndToEnd(t *testing.T) {
	s := newExecScript()
	e := newTestExecutor(s)
	var completed *WorkflowResult
	e.OnComplete = func(_ ProvisionWorkflowInput, res WorkflowResult) { completed = &res }

	start, err := e.Start(context.Background(), testInput())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if start.WorkflowID != WorkflowIDForTenant(testTenantID) || start.Deduped {
		t.Errorf("start = %+v, want fresh run under the tenant workflowID", start)
	}

	snap := waitTerminal(t, e, start.WorkflowID)
	if !snap.Result.Succeeded {
		t.Fatalf("result = %+v, want success", snap.Result)
	}
	if len(snap.Steps) != len(provision.OrderedSteps)+1 {
		t.Errorf("steps = %+v, want 5 infra + final email step (seed retired, TKT-377)", snap.Steps)
	}
	if snap.FinishedAt == nil || snap.StartedAt.IsZero() {
		t.Error("run must record start/finish times")
	}
	if completed == nil || !completed.Succeeded {
		t.Errorf("OnComplete = %+v, want terminal success", completed)
	}
}

func TestExecutorDedupesInflightRun(t *testing.T) {
	s := newExecScript()
	s.block = make(chan struct{})
	e := newTestExecutor(s)

	first, err := e.Start(context.Background(), testInput())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	// Give the run a moment to enter the blocking activity.
	time.Sleep(50 * time.Millisecond)
	second, err := e.Start(context.Background(), testInput())
	if err != nil {
		t.Fatalf("second Start: %v", err)
	}
	if !second.Deduped || second.WorkflowID != first.WorkflowID {
		t.Errorf("second start = %+v, want dedup onto the in-flight run", second)
	}
	close(s.block)
	waitTerminal(t, e, first.WorkflowID)

	s.mu.Lock()
	total := 0
	for _, c := range s.stepCalls {
		total += c
	}
	s.mu.Unlock()
	// One run only: temporal once (blocked call), then the rest once each.
	if total != len(provision.OrderedSteps) {
		t.Errorf("total step calls = %d, want %d (single run)", total, len(provision.OrderedSteps))
	}
}

func TestExecutorDedupesTerminalSuccess(t *testing.T) {
	s := newExecScript()
	e := newTestExecutor(s)
	start, err := e.Start(context.Background(), testInput())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitTerminal(t, e, start.WorkflowID)

	again, err := e.Start(context.Background(), testInput())
	if err != nil {
		t.Fatalf("second Start: %v", err)
	}
	if !again.Deduped {
		t.Error("completed-success workflow must dedup, not re-run")
	}
}

func TestExecutorTerminalFailureAllowsRetryReentry(t *testing.T) {
	s := newExecScript()
	s.failFirst = MaxActivityAttempts // exhaust the first run's budget…
	s.failErr = errors.New("namespace api down")
	e := newTestExecutor(s)

	start, err := e.Start(context.Background(), testInput())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	first := waitTerminal(t, e, start.WorkflowID)
	if first.Result.Succeeded {
		t.Fatal("first run should fail")
	}
	if first.Result.Steps[0].Attempts != MaxActivityAttempts {
		t.Errorf("failed activity attempts = %d, want %d", first.Result.Steps[0].Attempts, MaxActivityAttempts)
	}

	// …then the same workflowID re-enters (POST …/retry) and succeeds.
	retry, err := e.Start(context.Background(), testInput())
	if err != nil {
		t.Fatalf("retry Start: %v", err)
	}
	if retry.Deduped || retry.WorkflowID != start.WorkflowID {
		t.Errorf("retry start = %+v, want a fresh run under the SAME workflowID", retry)
	}
	second := waitTerminal(t, e, retry.WorkflowID)
	if !second.Result.Succeeded {
		t.Errorf("retry result = %+v, want success", second.Result)
	}
}

func TestExecutorPerActivityRetryThenSuccess(t *testing.T) {
	s := newExecScript()
	s.failFirst = 2 // two transient failures, then healthy
	s.failErr = errors.New("connection refused")
	e := newTestExecutor(s)
	start, err := e.Start(context.Background(), testInput())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	snap := waitTerminal(t, e, start.WorkflowID)
	if !snap.Result.Succeeded {
		t.Fatalf("result = %+v, want success after retries", snap.Result)
	}
	if snap.Result.Steps[0].Attempts != 3 {
		t.Errorf("first activity attempts = %d, want 3", snap.Result.Steps[0].Attempts)
	}
}

// TestExecutorNoSeedGrantSettlesSuccess (TKT-377) pins the executor
// path: a scripted seeder error/deferral cannot fail provisioning because
// the seed step is no longer part of the workflow.
func TestExecutorNoSeedGrantSettlesSuccess(t *testing.T) {
	s := newExecScript()
	s.seedErr = &provision.SeedDeferredError{Reason: "grant deferred"}
	e := newTestExecutor(s)
	start, err := e.Start(context.Background(), testInput())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	snap := waitTerminal(t, e, start.WorkflowID)
	if !snap.Result.Succeeded || snap.Result.SeedDeferred {
		t.Errorf("result = %+v, want success with no seed step", snap.Result)
	}
	if len(snap.Result.Steps) != len(provision.OrderedSteps)+1 {
		t.Errorf("steps = %+v, want %d records (5 infra + email)", snap.Result.Steps, len(provision.OrderedSteps)+1)
	}
	last := snap.Result.Steps[len(snap.Result.Steps)-1]
	if last.Name != EmailStepName || last.Status != StepDone {
		t.Errorf("final step = %+v, want done %s", last, EmailStepName)
	}
}

func TestExecutorSnapshotLiveRun(t *testing.T) {
	s := newExecScript()
	s.block = make(chan struct{})
	e := newTestExecutor(s)
	start, err := e.Start(context.Background(), testInput())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	snap, ok := e.Snapshot(start.WorkflowID)
	if !ok {
		t.Fatal("expected snapshot for the live run")
	}
	if snap.Terminal {
		t.Error("live run must not report terminal")
	}
	if snap.FinishedAt != nil {
		t.Error("live run must have no finish time")
	}
	close(s.block)
	waitTerminal(t, e, start.WorkflowID)
}

func TestExecutorWaitUnknownWorkflow(t *testing.T) {
	s := newExecScript()
	e := newTestExecutor(s)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := e.Wait(ctx, "tenant-provision-nope"); err == nil {
		t.Error("expected error waiting on an unknown workflow")
	}
	if _, ok := e.Snapshot("tenant-provision-nope"); ok {
		t.Error("unknown workflow must have no snapshot")
	}
}

func TestExecutorMiswiredFailsFast(t *testing.T) {
	e := NewInProcessExecutor(ExecutorDeps{})
	e.Sleep = func(time.Duration) {}
	start, err := e.Start(context.Background(), testInput())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	snap := waitTerminal(t, e, start.WorkflowID)
	if snap.Result.Succeeded {
		t.Fatal("miswired executor must fail the run")
	}
	if !strings.Contains(snap.Result.Steps[0].Error, "miswired") {
		t.Errorf("failure must name the miswiring, got %+v", snap.Result.Steps[0])
	}
}

func TestExecutorDepsFromProvisioner(t *testing.T) {
	runner := &stubRunner{}
	seeder := &stubProvisionSeeder{err: provision.ErrSeedDeferred}
	deps := ExecutorDepsFromProvisioner(runner, seeder, RetryPolicy{})
	if deps.RunStep == nil || deps.CompleteSeed == nil {
		t.Fatal("adapter must wire both funcs")
	}
	if err := deps.RunStep(context.Background(), provision.StepTenantRow, "acme"); err != nil {
		t.Errorf("RunStep: %v", err)
	}
	// Deferred grant surfaces as *SeedDeferredError through the adapter.
	err := deps.CompleteSeed(context.Background(), testTenantID, "acme", testCreator)
	var deferred *provision.SeedDeferredError
	if !errors.As(err, &deferred) {
		t.Errorf("CompleteSeed err = %v, want *SeedDeferredError", err)
	}
	if len(seeder.notified) != 0 {
		t.Errorf("no revocation on deferred grant, notified = %v", seeder.notified)
	}
}

// stubRunner is the minimal RunStep collaborator for the adapter test.
type stubRunner struct{}

func (stubRunner) RunStep(_ context.Context, _ provision.StepName, _ string) error { return nil }

// stubProvisionSeeder scripts the grant and records revocation.
type stubProvisionSeeder struct {
	err      error
	notified []provision.SeedRequest
}

func (f *stubProvisionSeeder) SeedOrgAdmin(_ context.Context, _ provision.SeedRequest) error {
	return f.err
}

func (f *stubProvisionSeeder) NotifyOrgAdminSeeded(_ context.Context, req provision.SeedRequest) {
	f.notified = append(f.notified, req)
}
