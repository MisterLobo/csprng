package journey

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/provision"
)

const (
	testTenantID = "11111111-1111-1111-1111-111111111111"
	testSlug     = "acme"
	testCreator  = "22222222-2222-2222-2222-222222222222"
)

func testInput() ProvisionWorkflowInput {
	return ProvisionWorkflowInput{
		TenantID:       testTenantID,
		Slug:           testSlug,
		CreatorUserID:  testCreator,
		IdempotencyKey: "key-1",
	}
}

func TestWorkflowIDForTenant(t *testing.T) {
	id := WorkflowIDForTenant(testTenantID)
	if id != "tenant-provision-"+testTenantID {
		t.Errorf("WorkflowIDForTenant = %q", id)
	}
	if !strings.HasPrefix(id, "tenant-provision-") {
		t.Errorf("workflowID must carry the tenant-provision- prefix for dedup, got %q", id)
	}
}

// TestWorkflowIDKindsDistinct (TKT-375 AC1) pins the saga-kind component of
// the dedup identity: the provisioning and lifecycle workflows for ONE tenant
// must never collide, or the second ExecuteWorkflow returns the first run and
// the tenant row freezes at provisioning.
func TestWorkflowIDKindsDistinct(t *testing.T) {
	provisionID := WorkflowIDForTenantKind(testTenantID, WorkflowIDKindProvision)
	lifecycleID := WorkflowIDForTenantKind(testTenantID, WorkflowIDKindLifecycle)

	if want := "tenant-provision-" + testTenantID; provisionID != want {
		t.Errorf("provisioning ID = %q, want %q", provisionID, want)
	}
	if want := "tenant-lifecycle-" + testTenantID; lifecycleID != want {
		t.Errorf("lifecycle ID = %q, want %q", lifecycleID, want)
	}
	if provisionID == lifecycleID {
		t.Fatalf("provisioning and lifecycle IDs collide for tenant %s: %q", testTenantID, provisionID)
	}

	// The stable provisioning alias must stay byte-identical for the
	// visibility/dedup contract (RunningCount, retry re-entry).
	if alias := WorkflowIDForTenant(testTenantID); alias != provisionID {
		t.Errorf("WorkflowIDForTenant alias = %q, want provisioning ID %q", alias, provisionID)
	}

	// Deterministic: repeated derivation yields the same ID within each kind.
	if again := WorkflowIDForTenantKind(testTenantID, WorkflowIDKindProvision); again != provisionID {
		t.Errorf("provisioning ID not deterministic: %q then %q", provisionID, again)
	}
	if again := WorkflowIDForTenantKind(testTenantID, WorkflowIDKindLifecycle); again != lifecycleID {
		t.Errorf("lifecycle ID not deterministic: %q then %q", lifecycleID, again)
	}
}

func TestProvisionWorkflowInputValidate(t *testing.T) {
	if err := testInput().Validate(); err != nil {
		t.Errorf("valid input rejected: %v", err)
	}
	if err := (ProvisionWorkflowInput{Slug: testSlug}).Validate(); err == nil {
		t.Error("empty tenant id accepted")
	} else if !strings.Contains(err.Error(), "invalid tenant id") {
		t.Errorf("error should mention tenant id, got: %v", err)
	}
	// Subdomain-shaped id is rejected: canonical identity is the UUID.
	if err := (ProvisionWorkflowInput{TenantID: "acme", Slug: testSlug}).Validate(); err == nil {
		t.Error("subdomain tenant id accepted")
	}
	if err := (ProvisionWorkflowInput{TenantID: testTenantID}).Validate(); err == nil {
		t.Error("empty slug accepted")
	} else if !strings.Contains(err.Error(), "invalid slug") {
		t.Errorf("error should mention slug, got: %v", err)
	}
}

func TestRetryPolicyDefaults(t *testing.T) {
	var zero RetryPolicy
	if got := zero.Backoff(1); got != time.Second {
		t.Errorf("default Backoff(1) = %v, want 1s", got)
	}
	if got := zero.Backoff(2); got != 2*time.Second {
		t.Errorf("default Backoff(2) = %v, want 2s", got)
	}
	if got := zero.Backoff(3); got != 4*time.Second {
		t.Errorf("default Backoff(3) = %v, want 4s", got)
	}
	capped := RetryPolicy{MaxAttempts: 9, InitialInterval: 10 * time.Second, Multiplier: 10, MaxInterval: 25 * time.Second}
	if got := capped.Backoff(4); got != 25*time.Second {
		t.Errorf("capped Backoff(4) = %v, want 25s", got)
	}
	custom := RetryPolicy{MaxAttempts: 2, InitialInterval: 100 * time.Millisecond, Multiplier: 3, MaxInterval: time.Second}
	if got := custom.Backoff(1); got != 100*time.Millisecond {
		t.Errorf("custom Backoff(1) = %v, want 100ms", got)
	}
	if d := DefaultRetryPolicy(); d.MaxAttempts != MaxActivityAttempts || MaxActivityAttempts != 3 {
		t.Errorf("frozen attempt budget changed: %+v", d)
	}
}

func TestRetryPolicyInvokeSuccessFirstTry(t *testing.T) {
	var sleeps []time.Duration
	invoke := DefaultRetryPolicy().Invoke(func(d time.Duration) { sleeps = append(sleeps, d) })
	calls := 0
	out := invoke(context.Background(), ActivityProvisionStep, func(context.Context) error {
		calls++
		return nil
	})
	if out.Err != nil || out.Attempts != 1 {
		t.Errorf("outcome = %+v, want 1 attempt success", out)
	}
	if len(sleeps) != 0 {
		t.Errorf("no backoff may precede the first try, sleeps = %v", sleeps)
	}
}

func TestRetryPolicyInvokeRetriesWithExponentialBackoff(t *testing.T) {
	var sleeps []time.Duration
	invoke := DefaultRetryPolicy().Invoke(func(d time.Duration) { sleeps = append(sleeps, d) })
	calls := 0
	boom := errors.New("boom")
	out := invoke(context.Background(), ActivityProvisionStep, func(context.Context) error {
		calls++
		if calls < 3 {
			return boom
		}
		return nil
	})
	if out.Err != nil || out.Attempts != 3 {
		t.Errorf("outcome = %+v, want success on attempt 3", out)
	}
	if len(sleeps) != 2 || sleeps[0] != time.Second || sleeps[1] != 2*time.Second {
		t.Errorf("backoff = %v, want [1s 2s]", sleeps)
	}
}

func TestRetryPolicyInvokeExhaustsMaxAttempts(t *testing.T) {
	var sleeps int
	invoke := DefaultRetryPolicy().Invoke(func(time.Duration) { sleeps++ })
	boom := errors.New("persistent")
	out := invoke(context.Background(), ActivityProvisionStep, func(context.Context) error { return boom })
	if !errors.Is(out.Err, boom) {
		t.Errorf("outcome err = %v, want the persistent error", out.Err)
	}
	if out.Attempts != MaxActivityAttempts {
		t.Errorf("attempts = %d, want %d", out.Attempts, MaxActivityAttempts)
	}
	if sleeps != MaxActivityAttempts-1 {
		t.Errorf("sleeps = %d, want %d", sleeps, MaxActivityAttempts-1)
	}
}

func TestRetryPolicyInvokeStopsOnCancellation(t *testing.T) {
	var sleeps int
	invoke := DefaultRetryPolicy().Invoke(func(time.Duration) { sleeps++ })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out := invoke(ctx, ActivityProvisionStep, func(context.Context) error { return errors.New("infra down") })
	if !errors.Is(out.Err, context.Canceled) {
		t.Errorf("outcome err = %v, want context.Canceled", out.Err)
	}
	if out.Attempts != 1 || sleeps != 0 {
		t.Errorf("cancelled run must stop after 1 attempt with no sleep, got %+v sleeps=%d", out, sleeps)
	}
}

func TestRetryPolicyInvokeHonoursNonRetryable(t *testing.T) {
	var sleeps int
	policy := DefaultRetryPolicy()
	policy.Retryable = func(error) bool { return false }
	invoke := policy.Invoke(func(time.Duration) { sleeps++ })
	out := invoke(context.Background(), ActivitySeedOrgAdmin, func(context.Context) error { return errors.New("nope") })
	if out.Attempts != 1 || sleeps != 0 {
		t.Errorf("non-retryable error must stop after 1 attempt, got %+v sleeps=%d", out, sleeps)
	}
}

func TestSeedRetryableExcludesDeferral(t *testing.T) {
	if seedRetryable(&provision.SeedDeferredError{Reason: "x"}) {
		t.Error("deferral must not burn retries")
	}
	if !seedRetryable(errors.New("transient")) {
		t.Error("transient seed errors must retry")
	}
}

// scriptDeps builds WorkflowDeps over controllable step/seed funcs and
// records every call. failStep fails the named step failTimes times
// (then succeeds); failAlways forces permanent failure.
type scriptDeps struct {
	deps       WorkflowDeps
	stepCalls  map[provision.StepName]int
	seedCalls  int
	failStep   provision.StepName
	failTimes  int
	failErr    error
	failAlways bool
	seedErr    error
	observed   []StepResult
}

func newScriptDeps() *scriptDeps {
	s := &scriptDeps{stepCalls: make(map[provision.StepName]int)}
	s.deps = WorkflowDeps{
		RunStep: func(_ context.Context, step provision.StepName, _ string) error {
			s.stepCalls[step]++
			if s.failAlways || (step == s.failStep && s.stepCalls[step] <= s.failTimes) {
				return s.failErr
			}
			return nil
		},
		CompleteSeed: func(_ context.Context, _, _, _ string) error {
			s.seedCalls++
			return s.seedErr
		},
		Observe: func(sr StepResult) { s.observed = append(s.observed, sr) },
	}
	return s
}

// okInvoke runs every activity once with no retry (attempt accounting
// still reported) — the orchestration tests' deterministic default.
func okInvoke() InvokeFunc {
	return func(ctx context.Context, _ string, fn func(context.Context) error) ActivityOutcome {
		if err := fn(ctx); err != nil {
			return ActivityOutcome{Attempts: 1, Err: err}
		}
		return ActivityOutcome{Attempts: 1}
	}
}

func TestExecuteWorkflowSuccess(t *testing.T) {
	s := newScriptDeps()
	res := ExecuteProvisioningWorkflow(context.Background(), testInput(), s.deps, okInvoke())
	if !res.Succeeded {
		t.Fatalf("result = %+v, want success", res)
	}
	if res.SeedDeferred {
		t.Error("SeedDeferred must be false on full success")
	}
	// Five infra steps in canonical order, then the seed.
	wantNames := []string{
		"temporal_namespace", "postgres_schema", "openbao_path",
		"valkey_prefix", "tenant_row", SeedStepName,
	}
	if len(res.Steps) != len(wantNames) {
		t.Fatalf("steps = %+v, want %d records", res.Steps, len(wantNames))
	}
	for i, want := range wantNames {
		got := res.Steps[i]
		if got.Name != want || got.Status != StepDone || got.Attempts != 1 {
			t.Errorf("steps[%d] = %+v, want {Name:%q Status:done Attempts:1}", i, got, want)
		}
	}
	if res.Steps[5].Activity != ActivitySeedOrgAdmin {
		t.Errorf("seed activity = %q, want %q", res.Steps[5].Activity, ActivitySeedOrgAdmin)
	}
	if len(s.observed) != len(wantNames) {
		t.Errorf("Observe received %d records, want %d", len(s.observed), len(wantNames))
	}
	if s.seedCalls != 1 {
		t.Errorf("seedCalls = %d, want 1", s.seedCalls)
	}
}

func TestExecuteWorkflowStopsAtFirstFailure(t *testing.T) {
	s := newScriptDeps()
	s.failStep = provision.StepPostgresSchema
	s.failTimes = 99 // permanent under okInvoke's single attempt
	s.failErr = errors.New("schema exists with wrong owner")
	res := ExecuteProvisioningWorkflow(context.Background(), testInput(), s.deps, okInvoke())
	if res.Succeeded {
		t.Fatal("result succeeded despite step failure")
	}
	if len(res.Steps) != 2 {
		t.Fatalf("steps = %+v, want exactly [temporal done, postgres failed]", res.Steps)
	}
	if res.Steps[0].Name != "temporal_namespace" || res.Steps[0].Status != StepDone {
		t.Errorf("steps[0] = %+v", res.Steps[0])
	}
	if res.Steps[1].Name != "postgres_schema" || res.Steps[1].Status != StepFailed {
		t.Errorf("steps[1] = %+v", res.Steps[1])
	}
	if !strings.Contains(res.Steps[1].Error, "wrong owner") {
		t.Errorf("failure record must carry the error, got %+v", res.Steps[1])
	}
	if s.seedCalls != 0 {
		t.Errorf("seed must never run after an infra failure, seedCalls = %d", s.seedCalls)
	}
	for _, step := range provision.OrderedSteps[2:] {
		if s.stepCalls[step] != 0 {
			t.Errorf("later step %q ran after failure", string(step))
		}
	}
}

func TestExecuteWorkflowRetriesThenProceeds(t *testing.T) {
	s := newScriptDeps()
	s.failStep = provision.StepValkeyPrefix
	s.failTimes = 2 // fail twice, succeed on the third attempt
	s.failErr = errors.New("connection refused")
	invoke := RetryPolicy{MaxAttempts: 3, InitialInterval: time.Nanosecond}.Invoke(nil)
	res := ExecuteProvisioningWorkflow(context.Background(), testInput(), s.deps, invoke)
	if !res.Succeeded {
		t.Fatalf("result = %+v, want success after retries", res)
	}
	var valkey *StepResult
	for i := range res.Steps {
		if res.Steps[i].Name == "valkey_prefix" {
			valkey = &res.Steps[i]
		}
	}
	if valkey == nil || valkey.Status != StepDone || valkey.Attempts != 3 {
		t.Errorf("valkey record = %+v, want done with 3 attempts", valkey)
	}
}

func TestExecuteWorkflowSeedDeferredIsRecordedNotFatal(t *testing.T) {
	s := newScriptDeps()
	s.seedErr = &provision.SeedDeferredError{Reason: "grant deferred"}
	res := ExecuteProvisioningWorkflow(context.Background(), testInput(), s.deps, okInvoke())
	if !res.Succeeded {
		t.Fatalf("deferred seed must not fail provisioning, result = %+v", res)
	}
	if !res.SeedDeferred {
		t.Error("SeedDeferred must be true")
	}
	seed := res.Steps[len(res.Steps)-1]
	if seed.Name != SeedStepName || seed.Status != StepDeferred {
		t.Errorf("seed record = %+v, want deferred", seed)
	}
	if !strings.Contains(seed.Error, "grant deferred") {
		t.Errorf("deferral reason must be recorded, got %+v", seed)
	}
}

func TestExecuteWorkflowSeedHardFailureFailsRun(t *testing.T) {
	s := newScriptDeps()
	s.seedErr = errors.New("membership write failed")
	res := ExecuteProvisioningWorkflow(context.Background(), testInput(), s.deps, okInvoke())
	if res.Succeeded {
		t.Fatal("hard seed failure must fail the run")
	}
	if res.SeedDeferred {
		t.Error("hard failure must not set SeedDeferred")
	}
	seed := res.Steps[len(res.Steps)-1]
	if seed.Status != StepFailed || !strings.Contains(seed.Error, "membership write") {
		t.Errorf("seed record = %+v", seed)
	}
}

func TestExecuteWorkflowCancelledBetweenActivities(t *testing.T) {
	s := newScriptDeps()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := ExecuteProvisioningWorkflow(ctx, testInput(), s.deps, okInvoke())
	if res.Succeeded {
		t.Fatal("cancelled run must not succeed")
	}
	if len(res.Steps) != 1 || res.Steps[0].Status != StepFailed || res.Steps[0].Attempts != 0 {
		t.Errorf("steps = %+v, want one zero-attempt cancellation record", res.Steps)
	}
	if s.seedCalls != 0 {
		t.Error("seed must not run on a cancelled workflow")
	}
}

func TestExecuteWorkflowNilInvokeDefaults(t *testing.T) {
	s := newScriptDeps()
	res := ExecuteProvisioningWorkflow(context.Background(), testInput(), s.deps, nil)
	if !res.Succeeded {
		t.Errorf("nil invoke must default to the retry policy, result = %+v", res)
	}
}

func TestInfraStepsProjection(t *testing.T) {
	s := newScriptDeps()
	res := ExecuteProvisioningWorkflow(context.Background(), testInput(), s.deps, okInvoke())
	steps := res.InfraSteps()
	if len(steps) != len(provision.OrderedSteps) {
		t.Fatalf("InfraSteps = %+v, want %d entries", steps, len(provision.OrderedSteps))
	}
	for i, want := range provision.OrderedSteps {
		if steps[i].Name != string(want) || steps[i].Status != StepDone {
			t.Errorf("steps[%d] = %+v", i, steps[i])
		}
	}
	// Failed runs project the failure; unreached steps stay pending.
	s2 := newScriptDeps()
	s2.failStep = provision.StepTemporalNamespace
	s2.failTimes = 99
	s2.failErr = errors.New("namespace api down")
	res2 := ExecuteProvisioningWorkflow(context.Background(), testInput(), s2.deps, okInvoke())
	steps2 := res2.InfraSteps()
	if steps2[0].Status != StepFailed || !strings.Contains(steps2[0].Error, "namespace api down") {
		t.Errorf("failed step must project, got %+v", steps2[0])
	}
	for _, ps := range steps2[1:] {
		if ps.Status != "pending" {
			t.Errorf("unreached step must project pending, got %+v", ps)
		}
	}
}
