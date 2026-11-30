// TKT-368a — real Temporal client adapters for the tenant journey.
//
// Two seams are implemented here:
//   - TemporalWorkflowExecutor replaces InProcessExecutor.Start behind the
//     WorkflowExecutor port: ExecuteWorkflow with the pinned workflowID and
//     IDReusePolicy (AC3). No in-process goroutine fallback exists.
//   - TemporalCarrier implements the TKT-368g LifecycleCarrier port so
//     Service.Carrier runs every /complete / retry / reap transition inside a
//     durable workflow instead of the in-process fallback.
//
// Both consume a narrow client port so the suite drives a hermetic stub — no
// live namespace, cluster, port-forward or VPN binds at test time. The real
// client (go.temporal.io/sdk/client.Client) satisfies the port unchanged.
package journey

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.temporal.io/api/enums/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
)

// temporalClientPort is the slice of client.Client this ticket uses. Keeping
// it narrow is what makes the invoke/visibility contracts stub-testable and
// keeps the in-memory testenv honest (no live namespace is ever dialed).
type temporalClientPort interface {
	ExecuteWorkflow(ctx context.Context, options client.StartWorkflowOptions, workflow any, args ...any) (client.WorkflowRun, error)
	GetWorkflow(ctx context.Context, workflowID, runID string) client.WorkflowRun
	DescribeWorkflowExecution(ctx context.Context, workflowID, runID string) (*workflowservice.DescribeWorkflowExecutionResponse, error)
	CountWorkflow(ctx context.Context, request *workflowservice.CountWorkflowExecutionsRequest) (*workflowservice.CountWorkflowExecutionsResponse, error)
}

// TemporalWorkflowConfig is the immutable binding a real adapter needs. It is
// built from the config seam; an empty namespace/task queue is a wiring error
// and the constructor refuses it (fail closed — no silent default runtime).
type TemporalWorkflowConfig struct {
	Namespace    string
	TaskQueue    string
	WorkflowType string
}

// Validate fails closed on an unreadable/partial binding.
func (c TemporalWorkflowConfig) Validate() error {
	if strings.TrimSpace(c.Namespace) == "" {
		return fmt.Errorf("journey: Temporal namespace unconfigured")
	}
	if strings.TrimSpace(c.TaskQueue) == "" {
		return fmt.Errorf("journey: Temporal task queue unconfigured")
	}
	if strings.TrimSpace(c.WorkflowType) == "" {
		return fmt.Errorf("journey: Temporal workflow type unconfigured")
	}
	return nil
}

// TemporalWorkflowExecutor implements WorkflowExecutor over Temporal. Start
// is the 202-immediately enqueue: ExecuteWorkflow registers the run and
// returns; it never blocks on completion and dedup/IDReusePolicy are pinned
// by the server under the deterministic workflowID.
type TemporalWorkflowExecutor struct {
	Client temporalClientPort
	Cfg    TemporalWorkflowConfig
}

var _ WorkflowExecutor = (*TemporalWorkflowExecutor)(nil)
var _ TerminalResultReader = (*TemporalWorkflowExecutor)(nil)

// NewTemporalWorkflowExecutor builds the executor, refusing an incomplete
// binding (nil client or unreadable namespace/task queue). No fallback.
func NewTemporalWorkflowExecutor(c temporalClientPort, cfg TemporalWorkflowConfig) (*TemporalWorkflowExecutor, error) {
	if c == nil {
		return nil, fmt.Errorf("journey: refusing Temporal executor with nil client")
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &TemporalWorkflowExecutor{Client: c, Cfg: cfg}, nil
}

// Start implements WorkflowExecutor. The workflowID is the provision-kind
// identity WorkflowIDForTenantKind(tenantID, provision); IDReusePolicy is the
// dispatch ruling (AllowDuplicateFailedOnly). Only the reduced envelope
// crosses the wire. Keeping this distinct from the lifecycle carrier's ID is
// what lets both workflow types start for the same tenant (TKT-375).
func (e *TemporalWorkflowExecutor) Start(ctx context.Context, in ProvisionWorkflowInput) (ExecutorStart, error) {
	if e == nil || e.Client == nil {
		return ExecutorStart{}, fmt.Errorf("journey: Temporal executor miswired: nil client")
	}
	if err := in.Validate(); err != nil {
		return ExecutorStart{}, err
	}
	wid := WorkflowIDForTenantKind(in.TenantID, WorkflowIDKindProvision)
	_, err := e.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:                       wid,
		TaskQueue:                e.Cfg.TaskQueue,
		WorkflowIDReusePolicy:    workflowIDReusePolicy(),
		WorkflowExecutionTimeout: 0,
	}, e.Cfg.WorkflowType, ProvisionEnvelope{TenantID: in.TenantID})
	if err != nil {
		return ExecutorStart{}, fmt.Errorf("journey: start workflow %s: %w", wid, err)
	}
	return ExecutorStart{WorkflowID: wid}, nil
}

// Snapshot implements WorkflowExecutor via DescribeWorkflowExecution. It is
// best-effort: an unreadable description fails closed with ok=false rather
// than presenting a zero run as a clean bill.
func (e *TemporalWorkflowExecutor) Snapshot(workflowID string) (WorkflowSnapshot, bool) {
	if e == nil || e.Client == nil {
		return WorkflowSnapshot{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), statusDescribeTimeout)
	defer cancel()
	desc, err := e.Client.DescribeWorkflowExecution(ctx, workflowID, "")
	if err != nil || desc == nil || desc.WorkflowExecutionInfo == nil {
		return WorkflowSnapshot{}, false
	}
	info := desc.WorkflowExecutionInfo
	snap := WorkflowSnapshot{WorkflowID: workflowID, Terminal: info.Status != enums.WORKFLOW_EXECUTION_STATUS_RUNNING}
	if info.StartTime != nil {
		snap.StartedAt = info.StartTime.AsTime()
	}
	if snap.Terminal && info.CloseTime != nil {
		closeAt := info.CloseTime.AsTime()
		snap.FinishedAt = &closeAt
	}
	return snap, true
}

// Wait implements WorkflowExecutor: Get blocks until terminal or ctx ends.
func (e *TemporalWorkflowExecutor) Wait(ctx context.Context, workflowID string) (WorkflowSnapshot, error) {
	if e == nil || e.Client == nil {
		return WorkflowSnapshot{}, fmt.Errorf("journey: Temporal executor miswired: nil client")
	}
	var res WorkflowResult
	if err := e.Client.GetWorkflow(ctx, workflowID, "").Get(ctx, &res); err != nil {
		return WorkflowSnapshot{}, fmt.Errorf("journey: wait workflow %s: %w", workflowID, err)
	}
	snap := WorkflowSnapshot{WorkflowID: workflowID, Terminal: true, Result: &res}
	return snap, nil
}

// TerminalResult implements TerminalResultReader for TKT-379's retry
// reconciliation. It reads the settled WorkflowResult of the provision-kind
// workflow through the same GetWorkflow(..., "").Get(ctx,&res) seam as Wait —
// verified to work for COMPLETED and FAILED runs alike (retention 1728h), so
// the two historical rows remain readable. It fails closed on a miswired
// client, an unreadable result, or a result with no step records: never a
// fabricated "infra settled" projection.
func (e *TemporalWorkflowExecutor) TerminalResult(ctx context.Context, tenantID string) (WorkflowResult, error) {
	if e == nil || e.Client == nil {
		return WorkflowResult{}, fmt.Errorf("journey: Temporal executor miswired: nil client")
	}
	wid := WorkflowIDForTenantKind(tenantID, WorkflowIDKindProvision)
	var res WorkflowResult
	if err := e.Client.GetWorkflow(ctx, wid, "").Get(ctx, &res); err != nil {
		return WorkflowResult{}, fmt.Errorf("journey: read terminal workflow %s: %w", wid, err)
	}
	if len(res.Steps) == 0 {
		return WorkflowResult{}, fmt.Errorf("journey: terminal workflow %s has no step records", wid)
	}
	return res, nil
}

// statusDescribeTimeout bounds the non-blocking status describe so a degraded
// Temporal frontend cannot stall GET …/status.
const statusDescribeTimeout = 2 * time.Second

// TemporalCarrier implements the TKT-368g LifecycleCarrier with a durable
// workflow. Enqueue starts the lifecycle workflow with the opaque envelope;
// AwaitTerminal bound-polls its result using the caller's ctx (the request
// path supplies Config.TransitionPollTimeout). No in-process fallback exists
// behind this adapter — a failed enqueue/await is a fail-closed refusal.
type TemporalCarrier struct {
	Client    temporalClientPort
	Cfg       TemporalWorkflowConfig
	TaskQueue string
}

var _ LifecycleCarrier = (*TemporalCarrier)(nil)

// NewTemporalCarrier builds the real carrier, refusing a nil client or an
// incomplete binding. Production boot must fail closed when this errors.
func NewTemporalCarrier(c temporalClientPort, cfg TemporalWorkflowConfig, taskQueue string) (*TemporalCarrier, error) {
	if c == nil {
		return nil, fmt.Errorf("journey: refusing Temporal carrier with nil client")
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(taskQueue) == "" {
		return nil, fmt.Errorf("journey: Temporal carrier task queue unconfigured")
	}
	return &TemporalCarrier{Client: c, Cfg: cfg, TaskQueue: taskQueue}, nil
}

// Enqueue starts the lifecycle workflow under the lifecycle-kind identity
// WorkflowIDForTenantKind(tenantID, lifecycle) — distinct from the
// provisioning executor's ID so both types run for one tenant (TKT-375).
func (c *TemporalCarrier) Enqueue(ctx context.Context, envelope TransitionEnvelope) (CarrierReceipt, error) {
	if c == nil || c.Client == nil {
		return CarrierReceipt{}, ErrEngineDown
	}
	spec, err := DecodeTransitionCommand(envelope)
	if err != nil {
		return CarrierReceipt{}, err
	}
	wid := WorkflowIDForTenantKind(spec.TenantID, WorkflowIDKindLifecycle)
	run, err := c.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:                       wid,
		TaskQueue:                c.TaskQueue,
		WorkflowIDReusePolicy:    workflowIDReusePolicy(),
		WorkflowExecutionTimeout: 0,
	}, LifecycleWorkflowName, envelope)
	if err != nil {
		return CarrierReceipt{}, fmt.Errorf("journey: enqueue lifecycle workflow %s: %w", wid, err)
	}
	return CarrierReceipt{WorkflowID: wid, RunID: run.GetRunID()}, nil
}

// AwaitTerminal blocks on the workflow result, bounded by ctx. An error or a
// zero/unknown terminal class refuses closed — never a fabricated zero.
func (c *TemporalCarrier) AwaitTerminal(ctx context.Context, receipt CarrierReceipt) (TransitionEnvelope, error) {
	if c == nil || c.Client == nil {
		return nil, ErrEngineDown
	}
	if receipt.WorkflowID == "" {
		return nil, fmt.Errorf("journey: empty lifecycle workflow id")
	}
	var out TransitionEnvelope
	if err := c.Client.GetWorkflow(ctx, receipt.WorkflowID, receipt.RunID).Get(ctx, &out); err != nil {
		return nil, fmt.Errorf("journey: await lifecycle workflow %s: %w", receipt.WorkflowID, err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("journey: lifecycle workflow %s returned empty terminal", receipt.WorkflowID)
	}
	return out, nil
}

// ApplyLifecycleTransition runs the TKT-368g workflow body with this
// Service's process-local seam and audit deps. It is the function the
// registered ApplyLifecycleTransition activity calls — the only place the
// durable workflow touches the CombinedSeam commit, never the workflow
// history itself. The 368g method body never leaves the process.
func (s *Service) ApplyLifecycleTransition(ctx context.Context, env TransitionEnvelope) (TransitionEnvelope, error) {
	if s == nil {
		return nil, fmt.Errorf("journey: nil service in lifecycle apply")
	}
	receipts := s.TransitionReceipts
	if receipts == nil {
		receipts = stderrReceiptSink{}
	}
	seam := &CombinedSeam{
		Store:  &tenantStoreTransitionStore{tenants: s.Tenants, receipts: receipts},
		Alerts: s.TransitionAlerts,
	}
	return RunLifecycleWorkflow(ctx, env, LifecycleDeps{
		Seam:         seam,
		JourneyAudit: s.JourneyAudit,
		Now:          s.ClockNow,
	}), nil
}

// ---------------------------------------------------------------------------
// Visibility seam (368f's precondition read class).
// ---------------------------------------------------------------------------

// ExecutionVisibility is the tenant-tagged prefix read the 368f purge
// precondition consumes: the count of Running/Open executions for
// "tenant-provision-{id}". It returns counts only (never PII) and refuses
// on an unreadable backend — never a zero presented as a clean bill.
type ExecutionVisibility interface {
	RunningCount(ctx context.Context, tenantID string) (int64, error)
}

// TemporalVisibility implements ExecutionVisibility with CountWorkflow. The
// query is prefix-scoped to the opaque tenant-provision-{id} workflowID.
type TemporalVisibility struct {
	Client temporalClientPort
}

var _ ExecutionVisibility = (*TemporalVisibility)(nil)

// NewTemporalVisibility refuses a nil client (fail-closed).
func NewTemporalVisibility(c temporalClientPort) (*TemporalVisibility, error) {
	if c == nil {
		return nil, fmt.Errorf("journey: refusing visibility seam with nil client")
	}
	return &TemporalVisibility{Client: c}, nil
}

func (v *TemporalVisibility) RunningCount(ctx context.Context, tenantID string) (int64, error) {
	if v == nil || v.Client == nil {
		return 0, fmt.Errorf("journey: visibility miswired: nil client")
	}
	query := fmt.Sprintf("WorkflowType = '%s' AND WorkflowId = '%s' AND ExecutionStatus = 'Running'",
		WorkflowName, WorkflowIDForTenant(tenantID))
	resp, err := v.Client.CountWorkflow(ctx, &workflowservice.CountWorkflowExecutionsRequest{Query: query})
	if err != nil {
		return 0, fmt.Errorf("journey: visibility count for tenant %s: %w", tenantID, err)
	}
	if resp == nil {
		return 0, fmt.Errorf("journey: visibility count for tenant %s: nil response", tenantID)
	}
	return resp.Count, nil
}

// StubVisibility is the hermetic fake behind the seam. The Temporal in-memory
// testenv cannot serve CountWorkflowExecutions, so AC5/AC15/AC16 drive this
// fake: it answers a pinned count, or refuses with Err when unreadable.
type StubVisibility struct {
	Counts map[string]int64
	Err    error
}

var _ ExecutionVisibility = (*StubVisibility)(nil)

func (s *StubVisibility) RunningCount(_ context.Context, tenantID string) (int64, error) {
	if s == nil {
		return 0, fmt.Errorf("journey: stub visibility nil")
	}
	if s.Err != nil {
		return 0, s.Err
	}
	id := WorkflowIDForTenant(tenantID)
	if s.Counts == nil {
		return 0, nil
	}
	return s.Counts[id], nil
}
