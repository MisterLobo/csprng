package journey

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/provision"
)

// fakeExecutor is the WorkflowExecutor test double: Start is scripted,
// snapshots are stubbed.
type fakeExecutor struct {
	mu        sync.Mutex
	starts    []ProvisionWorkflowInput
	startOut  ExecutorStart
	startErr  error
	snapshots map[string]WorkflowSnapshot
}

func (f *fakeExecutor) Start(_ context.Context, in ProvisionWorkflowInput) (ExecutorStart, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts = append(f.starts, in)
	if f.startErr != nil {
		return ExecutorStart{}, f.startErr
	}
	out := f.startOut
	if out.WorkflowID == "" {
		out.WorkflowID = WorkflowIDForTenant(in.TenantID)
	}
	return out, nil
}

func (f *fakeExecutor) Snapshot(workflowID string) (WorkflowSnapshot, bool) {
	snap, ok := f.snapshots[workflowID]
	return snap, ok
}

func (f *fakeExecutor) Wait(_ context.Context, workflowID string) (WorkflowSnapshot, error) {
	snap, ok := f.snapshots[workflowID]
	if !ok {
		return WorkflowSnapshot{}, errors.New("no run")
	}
	return snap, nil
}

func (f *fakeExecutor) startCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.starts)
}

func provisioningTenant(id, slug string) *Tenant {
	return &Tenant{
		ID: id, Slug: slug, Subdomain: slug, Name: "Acme",
		SchemaName: "tenant_" + slug, Status: StatusProvisioning,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
}

func mustInsert(t *testing.T, store *MemTenantStore, tenants ...*Tenant) {
	t.Helper()
	ctx := context.Background()
	for _, tenant := range tenants {
		if err := store.Insert(ctx, tenant); err != nil {
			t.Fatalf("Insert: %v", err)
		}
	}
}

func TestWorkflowProvisionStarterStartsRun(t *testing.T) {
	exec := &fakeExecutor{}
	starter := &WorkflowProvisionStarter{Exec: exec}

	if err := starter.StartProvisioning(context.Background(), TenantRef{ID: testTenantID, Slug: testSlug, SchemaName: "tenant_acme"}); err != nil {
		t.Fatalf("StartProvisioning: %v", err)
	}
	if exec.startCount() != 1 {
		t.Fatalf("starts = %d, want 1", exec.startCount())
	}
	got := exec.starts[0]
	if got.TenantID != testTenantID || got.Slug != testSlug {
		t.Errorf("workflow input = %+v, want tenant id + slug", got)
	}
	if got.CreatorUserID != "" {
		t.Errorf("creator = %q: TenantRef carries no founder yet (recorded follow-up), must be empty", got.CreatorUserID)
	}
}

func TestWorkflowProvisionStarterRejectsBadRef(t *testing.T) {
	exec := &fakeExecutor{}
	starter := &WorkflowProvisionStarter{Exec: exec}
	for _, ref := range []TenantRef{
		{ID: "not-a-uuid", Slug: testSlug},
		{ID: testTenantID},
		{},
	} {
		if err := starter.StartProvisioning(context.Background(), ref); err == nil {
			t.Errorf("ref %+v accepted", ref)
		}
	}
	if exec.startCount() != 0 {
		t.Error("invalid refs must never start a run")
	}
}

func TestWorkflowProvisionStarterPropagatesStartOutcome(t *testing.T) {
	exec := &fakeExecutor{startErr: errors.New("scheduler down")}
	starter := &WorkflowProvisionStarter{Exec: exec}
	if err := starter.StartProvisioning(context.Background(), TenantRef{ID: testTenantID, Slug: testSlug}); err == nil {
		t.Error("expected start error to propagate (Service maps it to 502)")
	}

	var nilStarter *WorkflowProvisionStarter
	if err := nilStarter.StartProvisioning(context.Background(), TenantRef{ID: testTenantID, Slug: testSlug}); err == nil {
		t.Error("nil starter/executor must fail fast, not panic")
	}
	if err := (&WorkflowProvisionStarter{}).StartProvisioning(context.Background(), TenantRef{ID: testTenantID, Slug: testSlug}); err == nil {
		t.Error("nil executor must fail fast, not panic")
	}
}

func TestSettleTenantRowSuccessAndFailure(t *testing.T) {
	ctx := context.Background()
	store := NewMemTenantStore()
	mustInsert(t, store, provisioningTenant(testTenantID, testSlug))

	in := ProvisionWorkflowInput{TenantID: testTenantID, Slug: testSlug}
	if err := SettleTenantRow(ctx, store, in, WorkflowResult{Succeeded: true}); err != nil {
		t.Fatalf("settle success: %v", err)
	}
	row, _ := store.FindByID(ctx, testTenantID)
	// TKT-380: settle no longer writes on success — the invite step owns
	// the single success status write (pending_accept via the lifecycle seam).
	if row.Status != StatusProvisioning {
		t.Errorf("status = %q, want %q (settle must not write on success)", row.Status, StatusProvisioning)
	}

	store2 := NewMemTenantStore()
	mustInsert(t, store2, provisioningTenant(testTenantID, testSlug))
	if err := SettleTenantRow(ctx, store2, in, WorkflowResult{Succeeded: false}); err != nil {
		t.Fatalf("settle failure: %v", err)
	}
	row2, _ := store2.FindByID(ctx, testTenantID)
	if row2.Status != StatusProvisioningFailed {
		t.Errorf("status = %q, want provisioning_failed", row2.Status)
	}
}

// TestLegacyActiveWriteRetired pins AC4: the provisioning finalizer never
// lands the row on legacy `active` on its success leg (the pinned Phase 1
// terminal is pending_accept, written by the invite step — ADR-049 F-TOJ).
func TestLegacyActiveWriteRetired(t *testing.T) {
	ctx := context.Background()
	store := NewMemTenantStore()
	mustInsert(t, store, provisioningTenant(testTenantID, testSlug))
	in := ProvisionWorkflowInput{TenantID: testTenantID, Slug: testSlug}
	if err := SettleTenantRow(ctx, store, in, WorkflowResult{Succeeded: true}); err != nil {
		t.Fatalf("settle success: %v", err)
	}
	row, _ := store.FindByID(ctx, testTenantID)
	if row.Status == StatusActive {
		t.Fatalf("legacy direct active write still present: status = %q", row.Status)
	}
}

func TestSettleTenantRowRedeliveryIsBenign(t *testing.T) {
	ctx := context.Background()
	store := NewMemTenantStore()
	active := provisioningTenant(testTenantID, testSlug)
	active.Status = StatusActive
	mustInsert(t, store, active)

	in := ProvisionWorkflowInput{TenantID: testTenantID, Slug: testSlug}
	// Stale failure delivery after the row already went active.
	if err := SettleTenantRow(ctx, store, in, WorkflowResult{Succeeded: false}); err != nil {
		t.Errorf("redelivery must be benign, got: %v", err)
	}
	row, _ := store.FindByID(ctx, testTenantID)
	if row.Status != StatusActive {
		t.Error("redelivery must not move the settled row")
	}
}

func TestSettleTenantRowMissingRowSurfaces(t *testing.T) {
	ctx := context.Background()
	store := NewMemTenantStore()
	in := ProvisionWorkflowInput{TenantID: testTenantID, Slug: testSlug}
	if err := SettleTenantRow(ctx, store, in, WorkflowResult{Succeeded: true}); err == nil {
		t.Error("missing row must surface for operator visibility")
	}
	if err := SettleTenantRow(ctx, nil, in, WorkflowResult{Succeeded: true}); err == nil {
		t.Error("nil store must fail fast")
	}
}

func TestLiveProvisioningStepsNoRun(t *testing.T) {
	exec := &fakeExecutor{snapshots: map[string]WorkflowSnapshot{}}
	if _, ok := LiveProvisioningSteps(exec, testTenantID); ok {
		t.Error("no run must report no projection (handler keeps row fallback)")
	}
	if _, ok := LiveProvisioningSteps(nil, testTenantID); ok {
		t.Error("nil executor must report no projection")
	}
}

func TestLiveProvisioningStepsLiveRun(t *testing.T) {
	id := WorkflowIDForTenant(testTenantID)
	exec := &fakeExecutor{snapshots: map[string]WorkflowSnapshot{
		id: {
			WorkflowID: id,
			Steps: []StepResult{
				{Name: "temporal_namespace", Activity: ActivityProvisionStep, Status: StepDone, Attempts: 1},
				{Name: "postgres_schema", Activity: ActivityProvisionStep, Status: StepDone, Attempts: 2},
			},
		},
	}}
	steps, ok := LiveProvisioningSteps(exec, testTenantID)
	if !ok {
		t.Fatal("expected live projection")
	}
	if len(steps) != 5 {
		t.Fatalf("steps = %+v, want 5", steps)
	}
	if steps[0].Status != StepDone || steps[1].Status != StepDone {
		t.Errorf("settled steps must project verbatim, got %+v", steps[:2])
	}
	if steps[2].Name != "openbao_path" || steps[2].Status != "in_progress" {
		t.Errorf("frontier step must project in_progress, got %+v", steps[2])
	}
	for _, ps := range steps[3:] {
		if ps.Status != "pending" {
			t.Errorf("unreached step must project pending, got %+v", ps)
		}
	}
}

func TestLiveProvisioningStepsTerminalRun(t *testing.T) {
	id := WorkflowIDForTenant(testTenantID)
	res := WorkflowResult{TenantID: testTenantID, Slug: testSlug, Succeeded: false, Steps: []StepResult{
		{Name: "temporal_namespace", Activity: ActivityProvisionStep, Status: StepDone, Attempts: 1},
		{Name: "postgres_schema", Activity: ActivityProvisionStep, Status: StepFailed, Attempts: 3, Error: "denied"},
	}}
	exec := &fakeExecutor{snapshots: map[string]WorkflowSnapshot{
		id: {WorkflowID: id, Terminal: true, Result: &res, Steps: res.Steps},
	}}
	steps, ok := LiveProvisioningSteps(exec, testTenantID)
	if !ok {
		t.Fatal("expected terminal projection")
	}
	if steps[0].Status != StepDone || steps[1].Status != StepFailed || steps[1].Error != "denied" {
		t.Errorf("terminal run must project InfraSteps, got %+v", steps)
	}
	for _, ps := range steps[2:] {
		if ps.Status != "pending" {
			t.Errorf("unreached step must project pending, got %+v", ps)
		}
	}
}

// TestWireProvisioningEndToEnd proves the Slice A/B joint: the starter
// returned by WireProvisioning feeds Service-style rows, and terminal
// runs settle them with no test-side settle call.
func TestWireProvisioningEndToEnd(t *testing.T) {
	ctx := context.Background()
	store := NewMemTenantStore()
	mustInsert(t, store, provisioningTenant(testTenantID, testSlug))
	// TKT-380: the invite step is the single success writer — wire the
	// service's final-status seam as the email dependency so the end-to-end
	// walk lands on the pinned Phase 1 terminal.
	svc := &Service{Tenants: store, TransitionReceipts: &captureReceiptSink{}}
	s := newExecScript()
	d := s.deps()
	d.SendEmail = func(ctx context.Context, tenantID string) error {
		return svc.ApplyInviteFinalStatus(ctx, tenantID)
	}
	exec := NewInProcessExecutor(d)
	exec.Sleep = func(time.Duration) {} // hermetic: no real backoff waits

	var settleErrs []error
	starter := WireProvisioning(exec, store, func(err error) { settleErrs = append(settleErrs, err) })

	// The starter satisfies Slice A's seam (Service.Provisioner).
	var _ ProvisionStarter = starter
	if err := starter.StartProvisioning(ctx, TenantRef{ID: testTenantID, Slug: testSlug}); err != nil {
		t.Fatalf("StartProvisioning: %v", err)
	}
	snap := waitTerminal(t, exec, WorkflowIDForTenant(testTenantID))
	if !snap.Result.Succeeded {
		t.Fatalf("result = %+v", snap.Result)
	}
	row, _ := store.FindByID(ctx, testTenantID)
	if row.Status != StatusPendingAccept {
		t.Errorf("status = %q, want %q via invite-step final write", row.Status, StatusPendingAccept)
	}
	if len(settleErrs) != 0 {
		t.Errorf("settle errors = %v, want none", settleErrs)
	}
	// TKT-377: the final recorded step is the noop email send.
	if len(snap.Result.Steps) != len(provision.OrderedSteps)+1 {
		t.Errorf("steps = %+v, want %d records (5 infra + email)", snap.Result.Steps, len(provision.OrderedSteps)+1)
	}
	last := snap.Result.Steps[len(snap.Result.Steps)-1]
	if last.Name != EmailStepName || last.Status != StepDone {
		t.Errorf("final step = %+v, want done %s", last, EmailStepName)
	}
}

func TestWireProvisioningFailureSettlesFailed(t *testing.T) {
	ctx := context.Background()
	s := newExecScript()
	s.failFirst = 99 // permanent infra failure under the 3-attempt budget
	s.failErr = errors.New("namespace api down")
	exec := NewInProcessExecutor(s.deps())
	exec.Sleep = func(time.Duration) {}
	store := NewMemTenantStore()
	mustInsert(t, store, provisioningTenant(testTenantID, testSlug))

	starter := WireProvisioning(exec, store, nil)
	if err := starter.StartProvisioning(ctx, TenantRef{ID: testTenantID, Slug: testSlug}); err != nil {
		t.Fatalf("StartProvisioning: %v", err)
	}
	snap := waitTerminal(t, exec, WorkflowIDForTenant(testTenantID))
	if snap.Result.Succeeded {
		t.Fatal("run should fail")
	}
	row, _ := store.FindByID(ctx, testTenantID)
	if row.Status != StatusProvisioningFailed {
		t.Errorf("status = %q, want provisioning_failed (retry re-enters)", row.Status)
	}
}

func TestWireProvisioningSettleErrorHook(t *testing.T) {
	// No row for the run's tenant: settle fails and the hook observes it.
	s := newExecScript()
	exec := NewInProcessExecutor(s.deps())
	exec.Sleep = func(time.Duration) {}
	store := NewMemTenantStore()

	var hooked []error
	starter := WireProvisioning(exec, store, func(err error) { hooked = append(hooked, err) })
	if err := starter.StartProvisioning(context.Background(), TenantRef{ID: testTenantID, Slug: testSlug}); err != nil {
		t.Fatalf("StartProvisioning: %v", err)
	}
	waitTerminal(t, exec, WorkflowIDForTenant(testTenantID))
	if len(hooked) != 1 {
		t.Errorf("settle hook calls = %d, want 1", len(hooked))
	}
}
