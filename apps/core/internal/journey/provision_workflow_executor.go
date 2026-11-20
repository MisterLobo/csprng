// In-process TenantProvisioning executor (TKT-049 slice B).
//
// This is the runtime half of the durable-execution seam defined in
// provision_workflow.go: same workflowID dedup contract ADR-011 §6
// requires of Temporal (same workflowID ⇒ same workflow — duplicates
// return the existing run, never start new work), with activities
// running the provision.Provisioner in-process under RetryPolicy.
//
// Crash-recovery note (why this stand-in is sound, not just
// convenient): every activity is idempotent (CREATE SCHEMA IF NOT
// EXISTS, namespace-exists check, mount-in-use tolerance, subdomain
// upsert) and the workflow replays from the first step, so a process
// crash mid-run is recovered by re-entry under the same workflowID —
// the exact guarantee the Temporal swap formalises with history replay.
// What the swap ADDS (and this file does not pretend to): cross-process
// durability, worker failover, and UI visibility. That swap is a
// recorded follow-up; POST …/complete's 202-immediately contract and
// the workflowID scheme survive it unchanged.
package journey

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/csprng/core/internal/provision"
)

// ExecutorStart reports a Start call: WorkflowID is always the
// WorkflowIDForTenant value; Deduped reports an existing run was
// returned (in-flight or terminal-success) instead of starting new work.
type ExecutorStart struct {
	WorkflowID string
	Deduped    bool
}

// WorkflowSnapshot is the observable run state feeding GET …/status.
// Steps holds settled records in activity order; live (in-flight)
// steps derive "in_progress" from position — len(Steps) indexes the
// currently running activity in the canonical sequence (infra steps
// then the final email send), which the handler slice maps onto steps[].
type WorkflowSnapshot struct {
	WorkflowID string
	Input      ProvisionWorkflowInput
	Steps      []StepResult
	StartedAt  time.Time
	// FinishedAt is nil while the run is in flight.
	FinishedAt *time.Time
	Terminal   bool
	// Result is non-nil once Terminal.
	Result *WorkflowResult
}

// WorkflowExecutor is the start/observe port. The completer
// (provision_workflow_complete.go) depends on this interface — never on
// *InProcessExecutor — so the Temporal client adapter slots in without
// touching completion wiring. Slice A tests fake this interface.
type WorkflowExecutor interface {
	// Start validates input and starts (or dedupes) the run for
	// WorkflowIDForTenant(in.TenantID). It never blocks on workflow
	// completion — POST …/complete returns 202 immediately.
	Start(ctx context.Context, in ProvisionWorkflowInput) (ExecutorStart, error)
	// Snapshot returns the current run state; false when no run exists
	// for workflowID.
	Snapshot(workflowID string) (WorkflowSnapshot, bool)
	// Wait blocks until the run is terminal or ctx ends. Test and admin
	// use; the request path never waits.
	Wait(ctx context.Context, workflowID string) (WorkflowSnapshot, error)
}

// ExecutorDeps wires an InProcessExecutor to real work.
type ExecutorDeps struct {
	// RunStep runs one infra step once (single attempt; retry wraps it).
	// Nil means a provisioner must be supplied via ExecutorDepsFromProvisioner.
	RunStep func(ctx context.Context, step provision.StepName, slug string) error
	// CompleteSeed ran the founder grant-then-revoke rule. Retained for
	// replay/wire compatibility; no longer invoked by the workflow body.
	CompleteSeed func(ctx context.Context, tenantID, slug, creatorUserID string) error
	// SendEmail runs the final noop invite-email send once. The
	// composition root injects the TKT-099 EmailSender seam; nil is a
	// silent no-op for legacy/test constructors.
	SendEmail func(ctx context.Context, tenantID string) error
	// Retry is the per-activity policy; zero value means DefaultRetryPolicy.
	Retry RetryPolicy
}

// ExecutorDepsFromProvisioner adapts one *provision.DefaultProvisioner
// (or any Seeder + step runner) to ExecutorDeps: infra activities call
// RunStep in-process — the CLI's co-caller per the TKT-049 provisioner
// clarification — and the seed activity enforces the TKT-080
// grant-before-revoke rule via provision.CompleteSeed.
func ExecutorDepsFromProvisioner(
	runner interface {
		RunStep(ctx context.Context, step provision.StepName, slug string) error
	},
	seeder provision.Seeder,
	retry RetryPolicy,
) ExecutorDeps {
	return ExecutorDeps{
		RunStep: runner.RunStep,
		CompleteSeed: func(ctx context.Context, tenantID, slug, creatorUserID string) error {
			return provision.CompleteSeed(ctx, seeder, provision.SeedRequest{
				TenantID: tenantID,
				UserID:   creatorUserID,
			})
		},
		Retry: retry,
	}
}

// InProcessExecutor runs TenantProvisioning workflows on detached
// goroutines with workflowID-keyed dedup. It is safe for concurrent use.
type InProcessExecutor struct {
	mu   sync.Mutex
	runs map[string]*execRun
	deps ExecutorDeps

	// Sleep pauses between activity retries; nil means time.Sleep.
	// Tests inject a recorder to assert backoff without waiting.
	Sleep func(time.Duration)

	// OnComplete fires once per terminal run (after the run is marked
	// terminal, without holding the executor lock — the callback may
	// call Snapshot/Wait safely). The completer constructor wires this
	// to HandleWorkflowComplete. Nil-safe: runs still settle.
	OnComplete func(in ProvisionWorkflowInput, res WorkflowResult)
}

// execRun is one workflow run's mutable state. done closes on terminal.
type execRun struct {
	input      ProvisionWorkflowInput
	steps      []StepResult
	startedAt  time.Time
	finishedAt *time.Time
	terminal   bool
	result     *WorkflowResult
	done       chan struct{}
}

// NewInProcessExecutor builds the executor. deps.Retry zero value means
// DefaultRetryPolicy with the seed deferral short-circuit.
func NewInProcessExecutor(deps ExecutorDeps) *InProcessExecutor {
	return &InProcessExecutor{runs: make(map[string]*execRun), deps: deps}
}

// Start implements WorkflowExecutor.
func (e *InProcessExecutor) Start(ctx context.Context, in ProvisionWorkflowInput) (ExecutorStart, error) {
	if err := ctx.Err(); err != nil {
		return ExecutorStart{}, fmt.Errorf("provisioning start: %w", err)
	}
	if err := in.Validate(); err != nil {
		return ExecutorStart{}, err
	}
	id := WorkflowIDForTenant(in.TenantID)

	e.mu.Lock()
	if r, ok := e.runs[id]; ok {
		rTerminalFailed := r.terminal && r.result != nil && !r.result.Succeeded
		if !rTerminalFailed {
			// In-flight or terminal-success: dedup — return the
			// existing run, start nothing new.
			e.mu.Unlock()
			return ExecutorStart{WorkflowID: id, Deduped: true}, nil
		}
		// Terminal failure: retry re-entry replaces the record under
		// the SAME workflowID (mirrors Temporal's
		// ALLOW_DUPLICATE_FAILED_ONLY reuse policy).
	}
	run := &execRun{input: in, startedAt: time.Now(), done: make(chan struct{})}
	e.runs[id] = run
	e.mu.Unlock()

	go e.execute(id, run)
	return ExecutorStart{WorkflowID: id}, nil
}

// Snapshot implements WorkflowExecutor.
func (e *InProcessExecutor) Snapshot(workflowID string) (WorkflowSnapshot, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, ok := e.runs[workflowID]
	if !ok {
		return WorkflowSnapshot{}, false
	}
	return e.snapshotLocked(workflowID, r), true
}

// Wait implements WorkflowExecutor.
func (e *InProcessExecutor) Wait(ctx context.Context, workflowID string) (WorkflowSnapshot, error) {
	e.mu.Lock()
	r, ok := e.runs[workflowID]
	if !ok {
		e.mu.Unlock()
		return WorkflowSnapshot{}, fmt.Errorf("no provisioning run for workflow %q", workflowID)
	}
	done := r.done
	e.mu.Unlock()

	select {
	case <-ctx.Done():
		return WorkflowSnapshot{}, ctx.Err()
	case <-done:
		snap, ok := e.Snapshot(workflowID)
		if !ok {
			return WorkflowSnapshot{}, fmt.Errorf("provisioning run for workflow %q vanished", workflowID)
		}
		return snap, nil
	}
}

// execute runs the orchestration body on a detached context (the
// request's 202 already returned; cancellation of the HTTP request must
// not cancel provisioning) and settles the record.
func (e *InProcessExecutor) execute(id string, run *execRun) {
	retry := e.deps.Retry.withDefaults()
	if retry.Retryable == nil {
		// Default still retries infra errors; the seed layer
		// short-circuits deferral per-activity (see below).
		r := retry
		outer := r.Retryable
		r.Retryable = func(err error) bool {
			if outer != nil && !outer(err) {
				return false
			}
			return seedRetryable(err)
		}
		retry = r
	}
	invoke := retry.Invoke(e.Sleep)

	deps := WorkflowDeps{
		RunStep:      e.deps.RunStep,
		CompleteSeed: e.deps.CompleteSeed,
		SendEmail:    e.deps.SendEmail,
		Observe: func(sr StepResult) {
			e.mu.Lock()
			run.steps = append(run.steps, sr)
			e.mu.Unlock()
		},
	}

	// Guard against nil work funcs (miswired executor): fail fast with a
	// recorded step instead of panicking the goroutine.
	if deps.RunStep == nil || deps.CompleteSeed == nil {
		e.settle(id, run, WorkflowResult{
			TenantID: run.input.TenantID,
			Slug:     run.input.Slug,
			Steps: []StepResult{{
				Name:     string(provision.OrderedSteps[0]),
				Activity: ActivityProvisionStep,
				Status:   StepFailed,
				Error:    "executor miswired: nil RunStep or CompleteSeed",
			}},
		})
		return
	}

	res := ExecuteProvisioningWorkflow(context.WithoutCancel(context.Background()), run.input, deps, invoke)
	e.settle(id, run, res)
}

// settle marks the run terminal, wakes Waiters, then fires OnComplete
// without holding the lock.
func (e *InProcessExecutor) settle(id string, run *execRun, res WorkflowResult) {
	e.mu.Lock()
	now := time.Now()
	run.finishedAt = &now
	run.terminal = true
	cp := res
	run.result = &cp
	run.steps = append([]StepResult(nil), res.Steps...)
	close(run.done)
	onComplete := e.OnComplete
	in := run.input
	e.mu.Unlock()

	if onComplete != nil {
		onComplete(in, res)
	}
}

func (e *InProcessExecutor) snapshotLocked(workflowID string, r *execRun) WorkflowSnapshot {
	snap := WorkflowSnapshot{
		WorkflowID: workflowID,
		Input:      r.input,
		Steps:      append([]StepResult(nil), r.steps...),
		StartedAt:  r.startedAt,
		Terminal:   r.terminal,
	}
	if r.finishedAt != nil {
		cp := *r.finishedAt
		snap.FinishedAt = &cp
	}
	if r.result != nil {
		cp := *r.result
		cp.Steps = append([]StepResult(nil), r.result.Steps...)
		snap.Result = &cp
	}
	return snap
}
