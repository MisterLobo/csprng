// TKT-368a — hermetic fixtures for the real Temporal substrate. Everything
// runs on the SDK's in-memory testsuite plus a narrow stub client: no live
// namespace, cluster, port-forward or VPN binds here. The five top-level
// identities named by AC7/AC17 are exactly: TestWorkerRegistration,
// TestRetryPolicyParity, TestActivityOptionsParity, TestDedupOnRestart,
// TestVisibilityCounts.
package journey

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/provision"
	"github.com/stretchr/testify/require"
	"go.temporal.io/api/enums/v1"
	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

// ---------------------------------------------------------------------------
// Stub client (no live Temporal server).
// ---------------------------------------------------------------------------

type startCall struct {
	Options  client.StartWorkflowOptions
	Workflow any
	Args     []any
}

type stubWorkflowRun struct {
	id     string
	runID  string
	result any
	err    error
}

func (r *stubWorkflowRun) GetID() string                  { return r.id }
func (r *stubWorkflowRun) GetRunID() string               { return r.runID }
func (r *stubWorkflowRun) GetFirstExecutionRunID() string { return r.runID }
func (r *stubWorkflowRun) Get(ctx context.Context, ptr any) error {
	return r.GetWithOptions(ctx, ptr, client.WorkflowRunGetOptions{})
}
func (r *stubWorkflowRun) GetWithOptions(_ context.Context, ptr any, _ client.WorkflowRunGetOptions) error {
	if r.err != nil {
		return r.err
	}
	if ptr != nil && r.result != nil {
		v := reflect.ValueOf(ptr)
		if v.Kind() == reflect.Pointer && v.Elem().Type() == reflect.TypeOf(r.result) {
			v.Elem().Set(reflect.ValueOf(r.result))
		}
	}
	return nil
}

type stubTemporalClient struct {
	mu         sync.Mutex
	calls      []startCall
	startErr   error
	awaitErr   error
	awaitValue TransitionEnvelope
	count      int64
	countErr   error
}

var _ temporalClientPort = (*stubTemporalClient)(nil)

func (c *stubTemporalClient) ExecuteWorkflow(_ context.Context, opts client.StartWorkflowOptions, wf any, args ...any) (client.WorkflowRun, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.startErr != nil {
		return nil, c.startErr
	}
	c.calls = append(c.calls, startCall{Options: opts, Workflow: wf, Args: args})
	return &stubWorkflowRun{id: opts.ID, runID: "run-" + opts.ID}, nil
}

func (c *stubTemporalClient) GetWorkflow(_ context.Context, workflowID, runID string) client.WorkflowRun {
	return &stubWorkflowRun{id: workflowID, runID: runID, result: c.awaitValue, err: c.awaitErr}
}

func (c *stubTemporalClient) DescribeWorkflowExecution(context.Context, string, string) (*workflowservice.DescribeWorkflowExecutionResponse, error) {
	return &workflowservice.DescribeWorkflowExecutionResponse{
		WorkflowExecutionInfo: &workflowpb.WorkflowExecutionInfo{
			Status: enums.WORKFLOW_EXECUTION_STATUS_COMPLETED,
		},
	}, nil
}

func (c *stubTemporalClient) CountWorkflow(context.Context, *workflowservice.CountWorkflowExecutionsRequest) (*workflowservice.CountWorkflowExecutionsResponse, error) {
	if c.countErr != nil {
		return nil, c.countErr
	}
	return &workflowservice.CountWorkflowExecutionsResponse{Count: c.count}, nil
}

func stubConfig() TemporalWorkflowConfig {
	return TemporalWorkflowConfig{Namespace: config.TemporalNamespacePinned, TaskQueue: OnboardingTaskQueue, WorkflowType: WorkflowName}
}

// ---------------------------------------------------------------------------
// Recording activities (the real work is injected; no side effects escape).
// ---------------------------------------------------------------------------

type recordedCalls struct {
	steps     []ProvisionActivityInput
	mails     []SendEmailActivityInput
	settles   []SettleInput
	stepErr   error
	settleErr error
}

func newRecordingActivities(rec *recordedCalls) *Activities {
	return &Activities{Deps: ActivityDeps{
		RunStep: func(_ context.Context, tenantID string, step provision.StepName) error {
			rec.steps = append(rec.steps, ProvisionActivityInput{TenantID: tenantID, Step: step})
			return rec.stepErr
		},
		SendEmail: func(_ context.Context, tenantID string) error {
			rec.mails = append(rec.mails, SendEmailActivityInput{TenantID: tenantID})
			return nil
		},
		Settle: func(_ context.Context, in SettleInput) error {
			rec.settles = append(rec.settles, in)
			return rec.settleErr
		},
		ApplyTransition: func(_ context.Context, env TransitionEnvelope) (TransitionEnvelope, error) {
			return env, nil
		},
	}}
}

func runProvisioningFixture(t *testing.T, acts *Activities, in ProvisionEnvelope) (WorkflowResult, error) {
	t.Helper()
	var suite testsuite.WorkflowTestSuite
	suite.SetDisableRegistrationAliasing(true)
	env := suite.NewTestWorkflowEnvironment()
	env.SetTestTimeout(30 * time.Second)
	RegisterOnboardingWorker(env, acts)
	env.ExecuteWorkflow(WorkflowName, in)
	if err := env.GetWorkflowError(); err != nil {
		return WorkflowResult{}, err
	}
	var res WorkflowResult
	if err := env.GetWorkflowResult(&res); err != nil {
		return WorkflowResult{}, err
	}
	return res, nil
}

// ---------------------------------------------------------------------------
// AC7 / AC17 named fixture 1: registration + replay determinism + AC24 both
// legs of the settle-back carrier.
// ---------------------------------------------------------------------------

func TestWorkerRegistration(t *testing.T) {
	// Success leg: five infra steps + final noop email send, no seed
	// (TKT-377); final settle fired as active.
	okRec := &recordedCalls{}
	ok, err := runProvisioningFixture(t, newRecordingActivities(okRec), ProvisionEnvelope{TenantID: testTenantID})
	require.NoError(t, err)
	require.True(t, ok.Succeeded)
	require.Len(t, okRec.steps, len(provision.OrderedSteps))
	require.Len(t, okRec.mails, 1)
	require.Len(t, ok.Steps, len(provision.OrderedSteps)+1)
	require.Equal(t, EmailStepName, ok.Steps[len(ok.Steps)-1].Name)
	require.Len(t, okRec.settles, 1)
	require.True(t, okRec.settles[0].Succeeded)
	require.Equal(t, testTenantID, okRec.settles[0].TenantID)

	// Failure leg: first infra step fails (after the pinned 3 attempts),
	// the body stops, and the SAME final settle carrier still fires —
	// this is the silent-wedge class AC24 exists to catch. TKT-378: the
	// wrapper now also fails the workflow execution (non-nil error) so the
	// run is terminal FAILED and the retry can re-enter under the same ID.
	failRec := &recordedCalls{stepErr: errors.New("infra down")}
	failed, err := runProvisioningFixture(t, newRecordingActivities(failRec), ProvisionEnvelope{TenantID: testTenantID})
	require.Error(t, err, "failed provisioning must end FAILED, not COMPLETED (TKT-378)")
	require.False(t, failed.Succeeded)
	require.Len(t, failRec.settles, 1)
	require.False(t, failRec.settles[0].Succeeded)

	// Replay determinism: a second run with fresh recorded state produces
	// the same step sequence and settle class.
	againRec := &recordedCalls{}
	again, err := runProvisioningFixture(t, newRecordingActivities(againRec), ProvisionEnvelope{TenantID: testTenantID})
	require.NoError(t, err)
	require.Equal(t, ok.Steps, again.Steps)
	require.Equal(t, okRec.steps, againRec.steps)
	require.Equal(t, okRec.settles, againRec.settles)
}

// ---------------------------------------------------------------------------
// AC2 / AC23 / AC17 named fixtures 2-3: retry-policy parity with the frozen
// code table (the contract, not ADR-011's "max 3 retries" prose).
// ---------------------------------------------------------------------------

func TestRetryPolicyParity(t *testing.T) {
	p := DefaultRetryPolicy()
	rp := TemporalRetryPolicy(p)
	require.Equal(t, int32(MaxActivityAttempts), rp.MaximumAttempts)
	require.Equal(t, p.InitialInterval, rp.InitialInterval)
	require.Equal(t, p.Multiplier, rp.BackoffCoefficient)
	require.Equal(t, p.MaxInterval, rp.MaximumInterval)
}

func TestActivityOptionsParity(t *testing.T) {
	opts := TemporalActivityOptions(DefaultRetryPolicy())
	require.NotNil(t, opts.RetryPolicy)
	require.Equal(t, int32(MaxActivityAttempts), opts.RetryPolicy.MaximumAttempts)
	require.Equal(t, time.Second, opts.RetryPolicy.InitialInterval)
	require.Equal(t, float64(2), opts.RetryPolicy.BackoffCoefficient)
	require.Equal(t, 30*time.Second, opts.RetryPolicy.MaximumInterval)
	require.Equal(t, 30*time.Second, opts.StartToCloseTimeout)
}

// TestAttemptsTableParity pins AC23 explicitly: first try + ≤2 retries,
// exponential table byte-equal to DefaultRetryPolicy.
func TestAttemptsTableParity(t *testing.T) {
	p := DefaultRetryPolicy()
	require.Equal(t, 3, MaxActivityAttempts)
	require.Equal(t, time.Second, p.Backoff(1))
	require.Equal(t, 2*time.Second, p.Backoff(2))
	require.Equal(t, 30*time.Second, p.Backoff(10)) // capped at MaxInterval
	rp := TemporalRetryPolicy(p)
	require.Equal(t, int32(3), rp.MaximumAttempts)
}

// ---------------------------------------------------------------------------
// AC3 / AC17 named fixture 4: stub-client invoke pin + dedup on re-start.
// Server-side dedup is TKT-087's property and is NOT asserted here.
// ---------------------------------------------------------------------------

func TestDedupOnRestart(t *testing.T) {
	c := &stubTemporalClient{}
	exec, err := NewTemporalWorkflowExecutor(c, stubConfig())
	require.NoError(t, err)

	in := ProvisionWorkflowInput{TenantID: testTenantID, Slug: "acme", CreatorUserID: "founder"}
	first, err := exec.Start(context.Background(), in)
	require.NoError(t, err)
	second, err := exec.Start(context.Background(), in)
	require.NoError(t, err)
	require.Equal(t, WorkflowIDForTenant(testTenantID), first.WorkflowID)
	require.Equal(t, first.WorkflowID, second.WorkflowID)

	c.mu.Lock()
	defer c.mu.Unlock()
	require.Len(t, c.calls, 2)
	for _, call := range c.calls {
		require.Equal(t, WorkflowIDForTenant(testTenantID), call.Options.ID)
		require.Equal(t, OnboardingTaskQueue, call.Options.TaskQueue)
		require.Equal(t, workflowIDReusePolicy(), call.Options.WorkflowIDReusePolicy)
		require.Equal(t, enums.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE_FAILED_ONLY, call.Options.WorkflowIDReusePolicy)
		env, ok := call.Args[0].(ProvisionEnvelope)
		require.True(t, ok)
		require.Equal(t, testTenantID, env.TenantID)
	}
}

// TestClientInvokePin is AC3's explicit named assertion: the invoke path
// calls ExecuteWorkflow with the pinned workflowID and IDReusePolicy.
func TestClientInvokePin(t *testing.T) {
	c := &stubTemporalClient{}
	exec, err := NewTemporalWorkflowExecutor(c, stubConfig())
	require.NoError(t, err)
	_, err = exec.Start(context.Background(), ProvisionWorkflowInput{TenantID: testTenantID, Slug: "acme"})
	require.NoError(t, err)
	require.Len(t, c.calls, 1)
	require.Equal(t, "tenant-provision-"+testTenantID, c.calls[0].Options.ID)
	require.Equal(t, enums.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE_FAILED_ONLY, c.calls[0].Options.WorkflowIDReusePolicy)
}

// TestHistoryEnvelopePrivacy is AC6: a case-insensitive field-level scan of
// the serialized SDK input envelope finds none of the PII-bearing fields.
func TestHistoryEnvelopePrivacy(t *testing.T) {
	for _, envelope := range []any{
		ProvisionEnvelope{TenantID: testTenantID},
		ProvisionActivityInput{TenantID: testTenantID, Step: provision.OrderedSteps[0]},
		SendEmailActivityInput{TenantID: testTenantID},
		SettleInput{TenantID: testTenantID, Succeeded: true},
	} {
		b, err := json.Marshal(envelope)
		require.NoError(t, err)
		lower := strings.ToLower(string(b))
		for _, forbidden := range []string{"slug", "creatoruserid", "idempotencykey", "adminemail"} {
			require.NotContains(t, lower, forbidden, "history envelope leaked %q: %s", forbidden, string(b))
		}
	}
}

// ---------------------------------------------------------------------------
// AC5 / AC15 / AC16 / AC17 named fixture 5: visibility seam counts and the
// fail-closed refusal (the in-memory testenv cannot serve CountWorkflow).
// ---------------------------------------------------------------------------

func TestVisibilityCounts(t *testing.T) {
	seen := &StubVisibility{Counts: map[string]int64{WorkflowIDForTenant(testTenantID): 1}}
	n, err := seen.RunningCount(context.Background(), testTenantID)
	require.NoError(t, err)
	require.Equal(t, int64(1), n)

	// AC15: count=0 for a tenant with no execution.
	zero := &StubVisibility{}
	z, err := zero.RunningCount(context.Background(), "22222222-2222-2222-2222-222222222222")
	require.NoError(t, err)
	require.Equal(t, int64(0), z)

	// AC16: unreadable visibility refuses — never a zero clean bill.
	down := &StubVisibility{Err: errors.New("visibility store down")}
	_, err = down.RunningCount(context.Background(), testTenantID)
	require.Error(t, err)

	// The real adapter over the stub client returns the same count class.
	v, err := NewTemporalVisibility(&stubTemporalClient{count: 1})
	require.NoError(t, err)
	count, err := v.RunningCount(context.Background(), testTenantID)
	require.NoError(t, err)
	require.Equal(t, int64(1), count)

	_, err = NewTemporalVisibility(nil)
	require.Error(t, err, "nil client must fail closed")
}

// TestCarrierRoundTrip drives the real carrier's Enqueue/AwaitTerminal over
// the stub client: the opaque envelope crosses the wire, the workflowID is
// pinned, and the terminal envelope comes back unchanged.
func TestCarrierRoundTrip(t *testing.T) {
	terminal := mustEncodeResult(transitionResult{Verdict: TerminalTransitioned, Code: "", From: "a", To: "b"})
	spec := TransitionSpec{TenantID: testTenantID, Slug: "acme", From: StatusWizardInProgress, To: StatusProvisioning, Class: ClassProvisionRetry}
	env, err := EncodeTransitionCommand(spec)
	require.NoError(t, err)
	c := &stubTemporalClient{awaitValue: terminal}
	carrier, err := NewTemporalCarrier(c, stubConfig(), OnboardingTaskQueue)
	require.NoError(t, err)

	receipt, err := carrier.Enqueue(context.Background(), env)
	require.NoError(t, err)
	lifecycleID := WorkflowIDForTenantKind(testTenantID, WorkflowIDKindLifecycle)
	require.Equal(t, lifecycleID, receipt.WorkflowID)
	require.Len(t, c.calls, 1)
	require.Equal(t, LifecycleWorkflowName, c.calls[0].Workflow)
	require.Equal(t, lifecycleID, c.calls[0].Options.ID)
	require.Equal(t, workflowIDReusePolicy(), c.calls[0].Options.WorkflowIDReusePolicy)

	out, err := carrier.AwaitTerminal(context.Background(), receipt)
	require.NoError(t, err)
	require.Equal(t, terminal, out)

	// Empty terminal refuses closed.
	c.awaitValue = nil
	_, err = carrier.AwaitTerminal(context.Background(), receipt)
	require.Error(t, err)
}

// TestStartAndEnqueueDistinctIDs is the TKT-375 regression guard at the two
// Temporal start seams: one tenant, two start paths, two workflow IDs. Before
// the fix both used tenant-provision-{id}, so the lifecycle Enqueue and the
// provisioning Start collided and the second ExecuteWorkflow returned the
// first run instead of starting a new one.
func TestStartAndEnqueueDistinctIDs(t *testing.T) {
	c := &stubTemporalClient{}
	exec, err := NewTemporalWorkflowExecutor(c, stubConfig())
	require.NoError(t, err)
	carrier, err := NewTemporalCarrier(c, stubConfig(), OnboardingTaskQueue)
	require.NoError(t, err)

	started, err := exec.Start(context.Background(), ProvisionWorkflowInput{TenantID: testTenantID, Slug: "acme"})
	require.NoError(t, err)
	env, err := EncodeTransitionCommand(TransitionSpec{
		TenantID: testTenantID, Slug: "acme",
		From: StatusWizardInProgress, To: StatusProvisioning, Class: ClassProvisionRetry,
	})
	require.NoError(t, err)
	receipt, err := carrier.Enqueue(context.Background(), env)
	require.NoError(t, err)

	require.Equal(t, "tenant-provision-"+testTenantID, started.WorkflowID)
	require.Equal(t, "tenant-lifecycle-"+testTenantID, receipt.WorkflowID)
	require.NotEqual(t, started.WorkflowID, receipt.WorkflowID)

	c.mu.Lock()
	defer c.mu.Unlock()
	require.Len(t, c.calls, 2)
	require.Equal(t, started.WorkflowID, c.calls[0].Options.ID)
	require.Equal(t, WorkflowName, c.calls[0].Workflow)
	require.Equal(t, receipt.WorkflowID, c.calls[1].Options.ID)
	require.Equal(t, LifecycleWorkflowName, c.calls[1].Workflow)
	for _, call := range c.calls {
		require.Equal(t, enums.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE_FAILED_ONLY, call.Options.WorkflowIDReusePolicy)
	}
}

// TestTemporalLifecycleWorkflow exercises the SDK lifecycle wrapper: the
// opaque envelope goes to the registered activity and its result is returned.
func TestTemporalLifecycleWorkflow(t *testing.T) {
	terminal := mustEncodeResult(transitionResult{Verdict: TerminalTransitioned, From: "a", To: "b"})
	acts := &Activities{Deps: ActivityDeps{
		ApplyTransition: func(_ context.Context, _ TransitionEnvelope) (TransitionEnvelope, error) {
			return terminal, nil
		},
	}}
	var suite testsuite.WorkflowTestSuite
	suite.SetDisableRegistrationAliasing(true)
	e := suite.NewTestWorkflowEnvironment()
	e.SetTestTimeout(15 * time.Second)
	RegisterOnboardingWorker(e, acts)
	e.ExecuteWorkflow(LifecycleWorkflowName, TransitionEnvelope(`{}`))
	require.NoError(t, e.GetWorkflowError())
	var out TransitionEnvelope
	require.NoError(t, e.GetWorkflowResult(&out))
	require.Equal(t, terminal, out)
}

// TestTemporalExecutorObserve covers Snapshot/Wait on the real executor over
// the stub client (no live server, no goroutine fallback).
func TestTemporalExecutorObserve(t *testing.T) {
	c := &stubTemporalClient{}
	exec, err := NewTemporalWorkflowExecutor(c, stubConfig())
	require.NoError(t, err)
	snap, ok := exec.Snapshot(WorkflowIDForTenant(testTenantID))
	require.True(t, ok)
	require.True(t, snap.Terminal)
	waited, err := exec.Wait(context.Background(), WorkflowIDForTenant(testTenantID))
	require.NoError(t, err)
	require.True(t, waited.Terminal)
}

// TestServiceLifecycleApply covers the Service-bound apply helper: a garbage
// envelope is refused at the boundary without touching the tenant store.
func TestServiceLifecycleApply(t *testing.T) {
	svc := &Service{}
	out, err := svc.ApplyLifecycleTransition(context.Background(), TransitionEnvelope("not-json"))
	require.NoError(t, err)
	res, err := DecodeTransitionResult(out)
	require.NoError(t, err)
	require.Equal(t, TerminalRefused, res.Verdict)
}

// TestCarrierFailClosed pins the real carrier and executor constructors:
// no nil-client fallback exists and an unreadable binding is refused.
func TestCarrierFailClosed(t *testing.T) {
	_, err := NewTemporalCarrier(nil, stubConfig(), OnboardingTaskQueue)
	require.Error(t, err)
	_, err = NewTemporalWorkflowExecutor(nil, stubConfig())
	require.Error(t, err)
	_, err = NewTemporalCarrier(&stubTemporalClient{}, TemporalWorkflowConfig{}, OnboardingTaskQueue)
	require.Error(t, err)
}

// ---------------------------------------------------------------------------
// TKT-378 — a failed provisioning run is a terminal FAILED execution, not a
// COMPLETED result with Succeeded:false. ALLOW_DUPLICATE_FAILED_ONLY only
// re-enters the same workflowID after terminal FAILED, so recording success
// permanently wedges the retry edge (ADR-049 D2 row 5 / TKT-368a :149).
// ---------------------------------------------------------------------------

// TestFailedProvisionWorkflowIsFailed is AC1 + AC5: a failed infra step makes
// the wrapper return a non-nil, non-retryable ApplicationError carrying only
// mask-only failure vocabulary (no step error text / PII). AC3: the settle
// activity still runs on the failed leg and records the failed row class.
func TestFailedProvisionWorkflowIsFailed(t *testing.T) {
	const stepErrText = "infra down: slug=acme-corp-founder detail"
	failRec := &recordedCalls{stepErr: errors.New(stepErrText)}
	_, err := runProvisioningFixture(t, newRecordingActivities(failRec), ProvisionEnvelope{TenantID: testTenantID})
	require.Error(t, err, "a failed run must return a workflow error so Temporal marks it FAILED")
	require.Contains(t, err.Error(), "provisioning_failed", "error must carry mask-only failure vocabulary")
	require.NotContains(t, err.Error(), stepErrText, "no step error text / PII in the workflow failure")
	require.NotContains(t, err.Error(), "acme-corp-founder", "no slug/PII in the workflow failure")

	var appErr *temporal.ApplicationError
	require.ErrorAs(t, err, &appErr, "failure must be a typed Temporal ApplicationError")
	require.Equal(t, provisioningFailureErrorType, appErr.Type())
	require.True(t, appErr.NonRetryable(), "activities already retried per policy; do not retry the whole workflow")

	require.Len(t, failRec.settles, 1)
	require.False(t, failRec.settles[0].Succeeded)
	require.Equal(t, "provisioning_failed", failRec.settles[0].FailureReason)
}

// TestFailedRunReusePolicyPin is AC2's hermetic half: the retry of a failed
// provisioning run starts under the same workflowID with
// ALLOW_DUPLICATE_FAILED_ONLY — the policy under which the server creates a
// fresh run (distinct runID) after a terminal FAILED execution. The in-memory
// testsuite and stub client have no workflowID-dedup notion, so the
// distinct-runID observation is the live-venue bar recorded in TKT-378
// ## Verification.
func TestFailedRunReusePolicyPin(t *testing.T) {
	c := &stubTemporalClient{}
	exec, err := NewTemporalWorkflowExecutor(c, stubConfig())
	require.NoError(t, err)
	first, err := exec.Start(context.Background(), ProvisionWorkflowInput{TenantID: testTenantID, Slug: "acme"})
	require.NoError(t, err)
	second, err := exec.Start(context.Background(), ProvisionWorkflowInput{TenantID: testTenantID, Slug: "acme"})
	require.NoError(t, err)
	require.Equal(t, WorkflowIDForTenant(testTenantID), first.WorkflowID)
	require.Equal(t, first.WorkflowID, second.WorkflowID)
	require.Len(t, c.calls, 2)
	for _, call := range c.calls {
		require.Equal(t, enums.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE_FAILED_ONLY, call.Options.WorkflowIDReusePolicy)
	}
}
