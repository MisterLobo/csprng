// TKT-368a — the real Temporal execution substrate for the tenant journey.
//
// This file owns the SDK-facing half the TKT-049 seam left open: a wrapper
// workflow registered as `TenantProvisioning` whose orchestration body is the
// in-journey ExecuteProvisioningWorkflow, a lifecycle wrapper that carries a
// TKT-368g opaque transition envelope, and the string-named activities both
// invoke. ExecuteProvisioningWorkflow itself is NEVER registered: it is
// context.Context-typed and carries unserializable func arguments (deps,
// invoke), so registering it would panic at worker start.
//
// History privacy (ADR-002 `:26-29`): only the reduced ProvisionEnvelope
// {TenantID} and tiny opaque activity inputs cross the wire. Slug and
// CreatorUserID are re-derived inside the registered activity from the tenant
// row — the dispatch ruling that makes AC6's field-level scan pass. No PII,
// no idempotency key, no closure ever crosses the serialization boundary.
package journey

import (
	"context"
	"fmt"
	"time"

	"github.com/csprng/core/internal/provision"
	"go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

// OnboardingTaskQueue is the single task queue both registered workflows and
// activities are served on. It follows the booking precedent (the task queue
// is the workflow type name — booking uses WorkflowTypeCreate), so there is
// no second name to drift and no namespace literal outside the config seam.
const OnboardingTaskQueue = WorkflowName

// LifecycleWorkflowName is the SDK type name of the TKT-368g lifecycle
// transition wrapper. It is deliberately distinct from WorkflowName: the
// provisioning wrapper and the lifecycle carrier share one worker but run on
// distinct dedup identities — "tenant-provision-{id}" vs
// "tenant-lifecycle-{id}" (WorkflowIDForTenantKind, TKT-375). Sharing one ID
// would make the second ExecuteWorkflow return the first run, so the
// provisioning run would never start and the row would freeze at provisioning.
const LifecycleWorkflowName = "TenantLifecycle"

// ActivityApplyLifecycle is the activity that runs the 368g workflow body
// (which owns the CombinedSeam commit) inside durable execution.
const ActivityApplyLifecycle = "ApplyLifecycleTransition"

// ActivitySettleTenant is the final settle activity — the F3/AC24 carrier
// ruling. It fires on BOTH legs (success and failure) after the orchestration
// body returns. On failure it moves provisioning → provisioning_failed
// fail-closed; on success it writes NO status (TKT-380: the invite step owns
// the single success write, provisioning → pending_accept via the lifecycle
// seam). Under the in-process executor this landed via OnComplete; that
// goroutine hook does not exist under Temporal, so the settle is an explicit
// final registered activity.
const ActivitySettleTenant = "SettleTenant"

// ProvisionEnvelope is the ONLY workflow input for the SDK path. It is a
// reduced struct: the full ProvisionWorkflowInput (Slug, CreatorUserID,
// IdempotencyKey) must never ride workflow history (AC6). The tenant id is
// the platform's opaque tenants.id UUID, never a slug/email/name.
type ProvisionEnvelope struct {
	TenantID string
}

// ProvisionActivityInput is the serialized argument for ActivityProvisionStep.
type ProvisionActivityInput struct {
	TenantID string
	Step     provision.StepName
}

// SendEmailActivityInput is the serialized argument for ActivitySendEmail.
// Recipient/body are re-derived inside the activity from the tenant row —
// only the tenant id crosses the wire (AC6 history privacy).
type SendEmailActivityInput struct {
	TenantID string
}

// SettleInput is the final-settle activity argument.
type SettleInput struct {
	TenantID string
	// Succeeded mirrors WorkflowResult.Succeeded; failure reason is a
	// closed vocabulary code, never a PII value.
	Succeeded bool
	// FailureReason is short, mask-only failure vocabulary for the audit row.
	FailureReason string
}

// ActivityDeps are the process-local collaborators the registered activities
// close over at worker construction. They are injected at the composition
// root (never serialized into workflow history): the step/seed closures
// re-derive Slug and CreatorUserID from the tenants row, and the settle
// closure applies SettleTenantRow. Nil functions fail the activity closed.
type ActivityDeps struct {
	RunStep func(ctx context.Context, tenantID string, step provision.StepName) error
	// SendEmail runs the final noop invite-email send; nil fails the
	// activity closed (see Activities.SendEmail).
	SendEmail func(ctx context.Context, tenantID string) error
	Settle    func(ctx context.Context, in SettleInput) error
	// ApplyTransition runs the 368g workflow body with the process-local
	// seam/audit deps. It is supplied by the composition root; nil fails
	// the lifecycle workflow closed.
	ApplyTransition func(ctx context.Context, env TransitionEnvelope) (TransitionEnvelope, error)
}

// Activities holds the registered activity implementations. Each method is
// registered individually by its exact string name (RegisterActivityWithOptions
// with Name set on a function value uses that name verbatim); registering the
// struct as a whole would prefix the method name and break the wire contract.
type Activities struct {
	Deps ActivityDeps
}

// ProvisionStep implements ActivityProvisionStep.
func (a *Activities) ProvisionStep(ctx context.Context, in ProvisionActivityInput) error {
	if a == nil || a.Deps.RunStep == nil {
		return fmt.Errorf("journey: activity %s miswired: nil RunStep", ActivityProvisionStep)
	}
	return a.Deps.RunStep(ctx, in.TenantID, in.Step)
}

// SendEmail implements ActivitySendEmail (TKT-377). It calls the
// process-local noop EmailSender seam; the tenant id is the only
// serialized argument.
func (a *Activities) SendEmail(ctx context.Context, in SendEmailActivityInput) error {
	if a == nil || a.Deps.SendEmail == nil {
		return fmt.Errorf("journey: activity %s miswired: nil SendEmail", ActivitySendEmail)
	}
	return a.Deps.SendEmail(ctx, in.TenantID)
}

// SettleTenant implements ActivitySettleTenant (the AC24 final settle carrier).
func (a *Activities) SettleTenant(ctx context.Context, in SettleInput) error {
	if a == nil || a.Deps.Settle == nil {
		return fmt.Errorf("journey: activity %s miswired: nil Settle", ActivitySettleTenant)
	}
	return a.Deps.Settle(ctx, in)
}

// ApplyLifecycleTransition implements ActivityApplyLifecycle.
func (a *Activities) ApplyLifecycleTransition(ctx context.Context, env TransitionEnvelope) (TransitionEnvelope, error) {
	if a == nil || a.Deps.ApplyTransition == nil {
		return nil, fmt.Errorf("journey: activity %s miswired: nil ApplyTransition", ActivityApplyLifecycle)
	}
	return a.Deps.ApplyTransition(ctx, env)
}

// TemporalRetryPolicy mirrors the frozen RetryPolicy table (ADR-011 §6 / the
// code table at provision_workflow.go:138-143) onto the SDK type. The code
// table is the contract the parity fixtures assert; ADR-011's "max 3 retries"
// prose is cited, never used to widen attempts to 4.
func TemporalRetryPolicy(p RetryPolicy) *temporal.RetryPolicy {
	p = p.withDefaults()
	return &temporal.RetryPolicy{
		InitialInterval:    p.InitialInterval,
		BackoffCoefficient: p.Multiplier,
		MaximumInterval:    p.MaxInterval,
		MaximumAttempts:    int32(p.MaxAttempts),
	}
}

// TemporalActivityOptions is the invocation-side options the wrapper places
// on the context at the ExecuteActivity call site. StartToCloseTimeout is
// required by the SDK; retry lives here, never on activity registration.
func TemporalActivityOptions(p RetryPolicy) workflow.ActivityOptions {
	return workflow.ActivityOptions{
		StartToCloseTimeout: 30 * time.Second,
		RetryPolicy:         TemporalRetryPolicy(p),
	}
}

// RegisterOnboardingWorker registers the wrapper workflows and the four
// string-named activities on any SDK registry (a real worker.Registry in
// production; testsuite's environment in tests). DisableRegistrationAliasing
// is required on the real worker so the string name is the only binding.
func RegisterOnboardingWorker(w onboardingRegistry, acts *Activities) {
	if acts == nil {
		acts = &Activities{}
	}
	w.RegisterWorkflowWithOptions(ProvisioningWorkflow, workflow.RegisterOptions{Name: WorkflowName})
	w.RegisterWorkflowWithOptions(LifecycleWorkflow, workflow.RegisterOptions{Name: LifecycleWorkflowName})
	w.RegisterActivityWithOptions(acts.ProvisionStep, activity.RegisterOptions{Name: ActivityProvisionStep})
	w.RegisterActivityWithOptions(acts.SendEmail, activity.RegisterOptions{Name: ActivitySendEmail})
	w.RegisterActivityWithOptions(acts.SettleTenant, activity.RegisterOptions{Name: ActivitySettleTenant})
	w.RegisterActivityWithOptions(acts.ApplyLifecycleTransition, activity.RegisterOptions{Name: ActivityApplyLifecycle})
}

// onboardingRegistry is the narrow seam shared by worker.Registry and the
// Temporal testsuite environment. It keeps the registration function
// testable without a live worker or namespace.
type onboardingRegistry interface {
	RegisterWorkflowWithOptions(any, workflow.RegisterOptions)
	RegisterActivityWithOptions(any, activity.RegisterOptions)
}

// ProvisioningWorkflow is the SDK-registered wrapper. It never calls the SDK
// from the orchestration body directly: the InvokeFunc adapter below maps
// each activity call to workflow.ExecuteActivity by string name, carrying
// only the reduced envelope. The body receives a minted context.Background()
// bridge (workflow.Context is not context.Context; its Done() is a
// workflow.Channel) — body-side ctx.Err() is inert under Temporal, and
// cancellation surfaces through the activity future's error instead.
func ProvisioningWorkflow(ctx workflow.Context, in ProvisionEnvelope) (WorkflowResult, error) {
	if err := validateEnvelope(in); err != nil {
		return WorkflowResult{}, err
	}
	actCtx := workflow.WithActivityOptions(ctx, TemporalActivityOptions(DefaultRetryPolicy()))

	stepIdx := 0
	invoke := func(_ context.Context, activityName string, _ func(context.Context) error) ActivityOutcome {
		switch activityName {
		case ActivitySendEmail:
			if err := workflow.ExecuteActivity(actCtx, ActivitySendEmail, SendEmailActivityInput{TenantID: in.TenantID}).Get(actCtx, nil); err != nil {
				return ActivityOutcome{Attempts: MaxActivityAttempts, Err: err}
			}
			return ActivityOutcome{Attempts: 1}
		case ActivityProvisionStep:
			// ExecuteProvisioningWorkflow calls steps in OrderedSteps order;
			// the counter is workflow state and replays deterministically.
			if stepIdx >= len(provision.OrderedSteps) {
				return ActivityOutcome{Attempts: 0, Err: fmt.Errorf("journey: extra provision step at index %d", stepIdx)}
			}
			step := provision.OrderedSteps[stepIdx]
			stepIdx++
			if err := workflow.ExecuteActivity(actCtx, ActivityProvisionStep, ProvisionActivityInput{TenantID: in.TenantID, Step: step}).Get(actCtx, nil); err != nil {
				return ActivityOutcome{Attempts: MaxActivityAttempts, Err: err}
			}
			return ActivityOutcome{Attempts: 1}
		default:
			return ActivityOutcome{Attempts: 0, Err: fmt.Errorf("journey: unknown activity %q", activityName)}
		}
	}

	// The closures' captured Slug/CreatorUserID are intentionally NOT used by
	// the SDK invoke adapter; the registered activities re-derive them from
	// the tenant row. The body still needs a Slug for its result projection.
	deps := WorkflowDeps{
		RunStep: func(context.Context, provision.StepName, string) error { return nil },
		// The invoke adapter executes ActivitySendEmail above; this
		// closure is intentionally inert, like RunStep.
		SendEmail: func(context.Context, string) error { return nil },
	}
	res := ExecuteProvisioningWorkflow(context.Background(), ProvisionWorkflowInput{TenantID: in.TenantID}, deps, invoke)

	// AC24 / F3 settle-back carrier: the final settle activity fires on both
	// legs so no tenant is left wedged at `provisioning`. Its failure is a
	// workflow error (visible, replayable), never a silent row write.
	settleCtx := workflow.WithActivityOptions(ctx, TemporalActivityOptions(DefaultRetryPolicy()))
	reason := ""
	if !res.Succeeded {
		reason = settleFailureVocabulary(res)
	}
	if err := workflow.ExecuteActivity(settleCtx, ActivitySettleTenant, SettleInput{
		TenantID: in.TenantID, Succeeded: res.Succeeded, FailureReason: reason,
	}).Get(settleCtx, nil); err != nil {
		return res, fmt.Errorf("journey: final settle: %w", err)
	}
	// TKT-378: a failed business result must be a terminal FAILED execution,
	// not COMPLETED-with-Succeeded:false. The reuse policy
	// (ALLOW_DUPLICATE_FAILED_ONLY) only re-enters after terminal failure —
	// recording success makes the retry a permanent no-op. The message is
	// mask-only vocabulary (AC5/AC9: no step error text or PII). NonRetryable
	// keeps the whole workflow from being retried on top of the per-activity
	// retries already applied by TemporalActivityOptions.
	if !res.Succeeded {
		return res, temporal.NewApplicationErrorWithOptions(
			"journey: provisioning run failed ("+settleFailureVocabulary(res)+")",
			provisioningFailureErrorType,
			temporal.ApplicationErrorOptions{NonRetryable: true},
		)
	}
	return res, nil
}

// provisioningFailureErrorType is the stable ApplicationError type carried by
// a failed provisioning run (TKT-378). It is closed vocabulary: no PII, no
// tenant data, no step error text.
const provisioningFailureErrorType = "ProvisioningFailed"

// settleFailureVocabulary reduces a failed WorkflowResult to a mask-only code
// (never the error text) for the settle activity's audit row.
func settleFailureVocabulary(res WorkflowResult) string {
	for _, st := range res.Steps {
		if st.Status == StepFailed {
			return "provisioning_failed"
		}
	}
	return "provisioning_failed"
}

func validateEnvelope(in ProvisionEnvelope) error {
	if in.TenantID == "" {
		return fmt.Errorf("journey: provision envelope missing tenant id")
	}
	return nil
}

// LifecycleWorkflow is the SDK-registered wrapper for the TKT-368g transition
// body. The opaque envelope is the only argument; the registered activity
// re-applies the CombinedSeam with process-local deps and returns the opaque
// terminal envelope (ADR-002 history privacy; no PII on the wire).
func LifecycleWorkflow(ctx workflow.Context, env TransitionEnvelope) (TransitionEnvelope, error) {
	if len(env) == 0 {
		return nil, fmt.Errorf("journey: lifecycle workflow empty envelope")
	}
	actCtx := workflow.WithActivityOptions(ctx, TemporalActivityOptions(DefaultRetryPolicy()))
	var out TransitionEnvelope
	if err := workflow.ExecuteActivity(actCtx, ActivityApplyLifecycle, env).Get(actCtx, &out); err != nil {
		return nil, fmt.Errorf("journey: lifecycle apply activity: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("journey: lifecycle workflow empty terminal envelope")
	}
	return out, nil
}

// workflowIDReusePolicy is the dispatch ruling (Verify item 3): allow a new
// run only after a terminal FAILED run, matching InProcessExecutor.Start's
// dedup contract (in-flight or terminal-success dedupes; terminal failure
// re-enters under the same workflowID). The enum is the API naming; the SDK
// StartWorkflowOptions field is WorkflowIDReusePolicy.
func workflowIDReusePolicy() enums.WorkflowIdReusePolicy {
	return enums.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE_FAILED_ONLY
}
