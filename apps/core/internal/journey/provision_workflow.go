// TenantProvisioning workflow definition (TKT-049 slice B).
//
// Temporal SDK status (verified 2026-09-13, backend-dev): go.temporal.io/sdk
// is NOT in apps/core/go.mod — no worker, client, or test-suite dependency
// is wired. Temporal exists in-repo only as scheduled infrastructure
// (k8s manifests, Tilt) plus the provisioner's HTTP namespace check.
// Per the slice brief, this file therefore implements the
// durable-execution SEAM with workflowID dedup semantics per ADR-011 §6,
// not a half-SDK:
//
//   - WorkflowName + WorkflowIDForTenant fix the identity Temporal will
//     dedupe on (workflowID = "tenant-provision-{tenants.id}"; the UUID
//     keeps the namespace collision-free and stable across retries).
//   - ExecuteProvisioningWorkflow is the deterministic orchestration body:
//     pure sequencing over an injected InvokeFunc, no clocks, no rand, no
//     I/O of its own. The SDK swap wraps this function as the Temporal
//     workflow function verbatim.
//   - InvokeFunc is the activity-invocation port. The in-process executor
//     (provision_workflow_executor.go) supplies RetryPolicy.Invoke —
//     per-activity exponential backoff, max 3 attempts (ADR-011 §6). The
//     SDK swap replaces InvokeFunc with workflow.ExecuteActivity +
//     ActivityOptions carrying the same policy (table in RetryPolicy);
//     the orchestration body does not change.
//   - StepResult.Observe feeds live projection; the SDK swap maps it to
//     activity heartbeats + a query handler serving GET …/status steps[].
//
// Follow-up (SDK swap, separate slice): add go.temporal.io/sdk, register
// ExecuteProvisioningWorkflow as the workflow function with a Temporal
// InvokeFunc adapter, and replace InProcessExecutor.Start with
// client.ExecuteWorkflow(WorkflowID, IDReusePolicy) + ActivityOptions.
// Until then the in-process executor is the runtime: same workflowID
// dedup contract, activities calling provision.Provisioner in-process
// (co-caller with the provision-slug CLI — no logic fork, no exec).
package journey

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/provision"
)

// WorkflowName is the Temporal workflow type for tenant provisioning
// (ADR-011 §6, "TenantProvisioning" workflow).
const WorkflowName = "TenantProvisioning"

// Activity names carried on every StepResult so the T4 projection and
// logs can distinguish infra work from the founder seed grant.
const (
	// ActivityProvisionStep runs one provision.OrderedSteps entry.
	ActivityProvisionStep = "ProvisionStep"
	// ActivitySeedOrgAdmin ran the founder Org-Admin grant + bootstrap
	// revocation (provision.CompleteSeed). Retired by TKT-377: the
	// constant stays for replay/wire compatibility, no caller remains.
	ActivitySeedOrgAdmin = "SeedOrgAdmin"
	// ActivitySendEmail runs the final noop invite-email send. It
	// replaces the retired seed activity as the last recorded step
	// (TKT-377).
	ActivitySendEmail = "SendEmail"
)

// SeedStepName labels the founder-grant step in workflow records. It is
// intentionally NOT part of the frozen T4 steps[] vocabulary (which names
// the five infra artifacts); InfraSteps filters it out for the status
// projection while executor snapshots retain it for audit.
const SeedStepName = "seed_org_admin"

// EmailStepName labels the final invite-email step in workflow records.
// Like SeedStepName it is intentionally NOT part of the frozen T4
// steps[] vocabulary (which names the five infra artifacts); InfraSteps
// filters it out for the status projection.
const EmailStepName = "send_invite_email"

// Step outcome vocabulary for StepResult.Status.
const (
	// StepDone marks an activity that succeeded within its attempts.
	StepDone = "done"
	// StepFailed marks an activity that exhausted its attempts.
	StepFailed = "failed"
	// StepDeferred marks the seed activity skipped via
	// *provision.SeedDeferredError (grant deferred or unaddressable) —
	// recorded, never fatal to provisioning.
	StepDeferred = "deferred"
)

// Saga-kind tokens for WorkflowIDForTenantKind (ADR-049 D3: the dedup
// identity is derived from tenants.id AND the saga kind). Named constants so
// a typo at a call site cannot silently collapse two workflows onto one ID
// again (TKT-375).
const (
	WorkflowIDKindProvision = "provision"
	WorkflowIDKindLifecycle = "lifecycle"
)

// WorkflowIDForTenantKind returns the dedup identity for a tenant's workflow
// of the given saga kind: "tenant-{kind}-{tenants.id}". The kind component
// keeps TenantProvisioning and TenantLifecycle on distinct Temporal workflow
// IDs for the same tenant: with one shared ID the second ExecuteWorkflow
// returns the first run instead of starting a new one, leaving the row frozen
// at provisioning (TKT-375).
func WorkflowIDForTenantKind(tenantID, kind string) string {
	return "tenant-" + kind + "-" + tenantID
}

// WorkflowIDForTenant returns the dedup identity for a tenant's
// provisioning workflow: "tenant-provision-{tenants.id}". It is the
// provision-kind alias of WorkflowIDForTenantKind and is kept stable for the
// visibility/dedup contract (TemporalVisibility.RunningCount,
// StubVisibility.RunningCount, in-process executor and retry re-entry).
// Same tenant + same workflowID = same workflow (ADR-011 §6 workflowID dedup):
// a duplicate POST …/complete while provisioning returns 202 without
// starting new work, and POST …/retry re-enters under the same ID.
func WorkflowIDForTenant(tenantID string) string {
	return WorkflowIDForTenantKind(tenantID, WorkflowIDKindProvision)
}

// ProvisionWorkflowInput is the workflow's (and activities') input. Only
// envelope-safe fields travel here per the Temporal history-privacy rule
// (TKT-008): ids, slug, idempotency key — never PII, secrets, or tokens.
type ProvisionWorkflowInput struct {
	// TenantID is the canonical public.tenants.id UUID (never the slug).
	TenantID string
	// Slug is the validated tenant label naming every infra artifact.
	Slug string
	// CreatorUserID is the wizard founder (JWT actor at POST …/complete)
	// receiving the Org-Admin grant. Empty defers the seed step — the
	// invited-user path (TKT-050) never populates this.
	CreatorUserID string
	// IdempotencyKey is the POST …/complete Idempotency-Key header,
	// carried for audit correlation (dedup itself is by workflowID).
	IdempotencyKey string
}

// Validate checks addressability without I/O: TenantID must be a UUID
// (canonical identity per the TKT-049 freeze) and Slug must pass the
// provision validator.
//
// NOTE (follow-up, recorded in TKT-049): the frozen slug rule is 1–63
// chars starting with a letter (contracts_draft.go SlugPattern, DNS
// label limit RFC 1035) while provision.ValidateSlug still allows 1–64
// with a leading digit. The tightening must land in three places
// together (ValidateSlug + 000002 CHECK follow-up migration + UI
// validation); this slice does not fork the validator unilaterally.
func (in ProvisionWorkflowInput) Validate() error {
	if _, err := uuid.Parse(in.TenantID); err != nil {
		return fmt.Errorf("invalid tenant id: %w", err)
	}
	if err := provision.ValidateSlug(in.Slug); err != nil {
		return fmt.Errorf("invalid slug: %w", err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Retry policy (ADR-011 §6: exponential backoff, max 3 per activity)
// ---------------------------------------------------------------------------

// MaxActivityAttempts is the frozen per-activity attempt budget
// (ADR-011 §6): first try + up to 2 retries.
const MaxActivityAttempts = 3

// RetryPolicy describes per-activity retry. The in-process executor
// enforces it in RetryPolicy.Invoke; the Temporal SDK swap carries the
// same values as ActivityOptions:
//
//	RetryPolicy field        → Temporal ActivityOptions field
//	MaxAttempts (3)          → RetryPolicy.MaximumAttempts = 3
//	InitialInterval          → RetryPolicy.InitialInterval
//	Multiplier               → RetryPolicy.BackoffCoefficient
//	MaxInterval              → RetryPolicy.MaximumInterval
type RetryPolicy struct {
	// MaxAttempts is the total attempt budget including the first try.
	// Values < 1 mean DefaultRetryPolicy (3).
	MaxAttempts int
	// InitialInterval is the pause before the first retry.
	InitialInterval time.Duration
	// Multiplier is the exponential factor per retry (attempt n waits
	// InitialInterval * Multiplier^(n-1), capped at MaxInterval).
	Multiplier float64
	// MaxInterval caps any single backoff pause.
	MaxInterval time.Duration
	// Retryable reports whether err deserves another attempt.
	// Nil retries everything except context cancellation (which always
	// stops the loop). The workflow passes a predicate excluding
	// *provision.SeedDeferredError — a deferred grant must surface
	// immediately as a recorded skip, not burn retries.
	Retryable func(err error) bool
}

// DefaultRetryPolicy returns the frozen policy: 3 attempts, 1s initial,
// ×2 exponential, 30s cap.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxAttempts:     MaxActivityAttempts,
		InitialInterval: time.Second,
		Multiplier:      2,
		MaxInterval:     30 * time.Second,
	}
}

// withDefaults fills unset fields from DefaultRetryPolicy while keeping
// any explicitly set values (including a custom Retryable predicate).
func (r RetryPolicy) withDefaults() RetryPolicy {
	d := DefaultRetryPolicy()
	if r.MaxAttempts < 1 {
		r.MaxAttempts = d.MaxAttempts
	}
	if r.InitialInterval <= 0 {
		r.InitialInterval = d.InitialInterval
	}
	if r.Multiplier <= 1 {
		r.Multiplier = d.Multiplier
	}
	if r.MaxInterval <= 0 {
		r.MaxInterval = d.MaxInterval
	}
	return r
}

// Backoff returns the pause before retry number attempt (1-based: the
// pause after the first failure is Backoff(1) == InitialInterval),
// capped at MaxInterval.
func (r RetryPolicy) Backoff(attempt int) time.Duration {
	r = r.withDefaults()
	if attempt < 1 {
		attempt = 1
	}
	d := float64(r.InitialInterval)
	for i := 1; i < attempt; i++ {
		d *= r.Multiplier
		if d >= float64(r.MaxInterval) {
			return r.MaxInterval
		}
	}
	if d > float64(r.MaxInterval) {
		return r.MaxInterval
	}
	return time.Duration(d)
}

// ActivityOutcome is one activity's settled result under an InvokeFunc.
type ActivityOutcome struct {
	// Attempts is how many tries ran (1 == first try succeeded).
	Attempts int
	// Err is nil on success, else the last attempt's error.
	Err error
}

// InvokeFunc runs one activity (one step or the seed) with the
// executor's retry semantics and reports the settled outcome. Tests
// inject scripted InvokeFuncs; production uses RetryPolicy.Invoke.
type InvokeFunc func(ctx context.Context, activity string, fn func(context.Context) error) ActivityOutcome

// Invoke enforces the policy around fn. sleep pauses between attempts;
// nil means time.Sleep (tests inject a recorder to assert backoff
// without waiting). Context cancellation stops the loop immediately and
// reports ctx.Err — a cancelled provisioning run must not keep burning
// attempts against infrastructure.
func (r RetryPolicy) Invoke(sleep func(time.Duration)) InvokeFunc {
	r = r.withDefaults()
	if sleep == nil {
		sleep = time.Sleep
	}
	return func(ctx context.Context, _ string, fn func(context.Context) error) ActivityOutcome {
		var err error
		for attempt := 1; ; attempt++ {
			err = fn(ctx)
			if err == nil {
				return ActivityOutcome{Attempts: attempt}
			}
			if ctx.Err() != nil {
				return ActivityOutcome{Attempts: attempt, Err: ctx.Err()}
			}
			if r.Retryable != nil && !r.Retryable(err) {
				return ActivityOutcome{Attempts: attempt, Err: err}
			}
			if attempt >= r.MaxAttempts {
				return ActivityOutcome{Attempts: attempt, Err: err}
			}
			sleep(r.Backoff(attempt))
		}
	}
}

// seedRetryable retries every seed error except deferral: a deferred
// grant (or unaddressable request) must surface immediately as a
// recorded skip, never burn the activity budget.
func seedRetryable(err error) bool {
	var deferred *provision.SeedDeferredError
	return !errors.As(err, &deferred)
}

// ---------------------------------------------------------------------------
// Orchestration body (SDK-portable: deterministic sequencing only)
// ---------------------------------------------------------------------------

// WorkflowDeps are the workflow body's collaborators. RunStep and
// CompleteSeed perform the real work (single attempt each — retry lives
// in InvokeFunc so the Temporal swap replaces exactly one layer);
// Observe receives each settled StepResult for live status projection
// (nil-safe; the SDK swap maps it to heartbeats + a query handler).
type WorkflowDeps struct {
	// RunStep runs one infra step once (provisioner in-process).
	RunStep func(ctx context.Context, step provision.StepName, slug string) error
	// CompleteSeed ran the founder grant-then-revoke rule. Retained for
	// replay/wire compatibility; no longer invoked by the workflow body.
	CompleteSeed func(ctx context.Context, tenantID, slug, creatorUserID string) error
	// SendEmail runs the final noop invite-email send once. The
	// dependency re-derives recipient/body from the tenant row
	// process-locally — only tenantID travels in workflow history
	// (AC6). Nil is a silent no-op for legacy constructors.
	SendEmail func(ctx context.Context, tenantID string) error
	// Observe receives each settled step record (live projection).
	Observe func(StepResult)
}

// StepResult is one activity's settled record. Name carries the frozen
// infra vocabulary (provision.StepName values) or SeedStepName.
type StepResult struct {
	// Name is the step (infra vocabulary) or SeedStepName.
	Name string
	// Activity is ActivityProvisionStep, ActivitySendEmail, or the inert
	// ActivitySeedOrgAdmin.
	Activity string
	// Status is StepDone, StepFailed, or StepDeferred (inert seed token).
	Status string
	// Error is the last error text (failed) or deferral reason
	// (deferred); empty on success.
	Error string
	// Attempts counts tries under the InvokeFunc (≤ MaxActivityAttempts).
	Attempts int
}

// WorkflowResult aggregates the run. Succeeded=false means the tenant
// transitions to provisioning_failed (retry re-enters the same
// workflowID); SeedDeferred=true with Succeeded=true means infra is
// live but the founder grant needs the follow-up seed unblock.
type WorkflowResult struct {
	TenantID string
	Slug     string
	Steps    []StepResult
	// SeedDeferred records a SeedDeferred seed outcome (grant deferred
	// or unaddressable). Provisioning still succeeded.
	SeedDeferred bool
	// Succeeded reports overall success (→ active).
	Succeeded bool
}

// InfraSteps projects the five infra step records onto the frozen T4
// polling shape (contracts_draft.go ProvisioningStep). The seed record
// is excluded by design: the frozen steps[] names the five infra
// artifacts, and the seed outcome travels as WorkflowResult.SeedDeferred
// for the handler slice to log/alert on. StepResult has no pending or
// in-progress states (records are emitted settled); the executor's live
// snapshot derives those from position (see Snapshot).
func (r WorkflowResult) InfraSteps() []ProvisioningStep {
	steps := make([]ProvisioningStep, 0, len(provision.OrderedSteps))
	for _, want := range provision.OrderedSteps {
		ps := ProvisioningStep{Name: string(want), Status: "pending"}
		for _, got := range r.Steps {
			if got.Name == string(want) {
				ps.Status = got.Status
				ps.Error = got.Error
				break
			}
		}
		steps = append(steps, ps)
	}
	return steps
}

// ExecuteProvisioningWorkflow is the deterministic orchestration body:
// the five infra activities in OrderedSteps order, then the final noop
// invite-email send (TKT-377). It stops at the first failed activity
// (later steps never run — the tenant lands in provisioning_failed with
// the failure recorded). Cancellation stops the run between activities.
// The retired seed step (TKT-377 / ADR-004a) is no longer invoked:
// first-admin membership arrives through the invite/accept path instead.
//
// invoke carries retry (in-process: RetryPolicy.Invoke; Temporal:
// ExecuteActivity with ActivityOptions). deps carries single-attempt
// work. This split is what makes the SDK swap mechanical: only invoke
// and deps change, never this sequence.
func ExecuteProvisioningWorkflow(ctx context.Context, in ProvisionWorkflowInput, deps WorkflowDeps, invoke InvokeFunc) WorkflowResult {
	res := WorkflowResult{TenantID: in.TenantID, Slug: in.Slug}
	if invoke == nil {
		invoke = DefaultRetryPolicy().Invoke(nil)
	}
	emit := func(sr StepResult) {
		res.Steps = append(res.Steps, sr)
		if deps.Observe != nil {
			deps.Observe(sr)
		}
	}

	for _, step := range provision.OrderedSteps {
		if err := ctx.Err(); err != nil {
			emit(StepResult{
				Name:     string(step),
				Activity: ActivityProvisionStep,
				Status:   StepFailed,
				Error:    "workflow cancelled: " + err.Error(),
				Attempts: 0,
			})
			return res
		}
		out := invoke(ctx, ActivityProvisionStep, func(c context.Context) error {
			return deps.RunStep(c, step, in.Slug)
		})
		sr := StepResult{Name: string(step), Activity: ActivityProvisionStep, Attempts: out.Attempts}
		if out.Err != nil {
			sr.Status = StepFailed
			sr.Error = out.Err.Error()
			emit(sr)
			return res
		}
		sr.Status = StepDone
		emit(sr)
	}

	// Final step (TKT-377): the noop invite-email send replaces the
	// retired seed grant. Recipient/body are re-derived process-locally
	// by the dependency — only tenantID travels in workflow history
	// (AC6). A failure here fails the run, same as an infra step.
	mailOut := invoke(ctx, ActivitySendEmail, func(c context.Context) error {
		if deps.SendEmail == nil {
			return nil
		}
		return deps.SendEmail(c, in.TenantID)
	})
	mail := StepResult{Name: EmailStepName, Activity: ActivitySendEmail, Attempts: mailOut.Attempts}
	if mailOut.Err != nil {
		mail.Status = StepFailed
		mail.Error = mailOut.Err.Error()
		emit(mail)
		return res
	}
	mail.Status = StepDone
	emit(mail)

	res.Succeeded = true
	return res
}
