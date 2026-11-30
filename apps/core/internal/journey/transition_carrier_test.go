// TKT-368g — the eleven named close-bar fixtures for R1–R5. Every fixture
// runs infra-free behind the in-package carrier/seam fakes; no Temporal SDK,
// no Postgres DSN. The AC commands anchor on these exact top-level names.
package journey

import (
	"context"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/config"
)

// testTenantID is declared in provision_workflow_test.go (same package).

// seedWizard inserts a wizard row directly instead of going through
// CreateTenant: that method's pre-existing debug print has no trailing
// newline, which would prefix the anchored top-level "--- PASS:" line the
// AC bars assert on.
func seedWizard(t *testing.T, f *testFixture, slug, id string) {
	t.Helper()
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	if err := f.tn.Insert(context.Background(), &Tenant{
		ID: id, Slug: slug, Subdomain: slug, Name: "Acme",
		SchemaName: "tenant_" + slug, Status: StatusWizardInProgress,
		Plan: "starter", AdminEmail: "admin@" + slug + ".test", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("seed wizard %q: %v", slug, err)
	}
}

func newSeamFor(t *testing.T, id string, from TenantStatus, alerts AlertSink) (*CombinedSeam, *MemTransitionStore) {
	t.Helper()
	store, err := NewMemTransitionStore()
	if err != nil {
		t.Fatalf("NewMemTransitionStore: %v", err)
	}
	store.Seed(id, from)
	return &CombinedSeam{Store: store, Alerts: alerts}, store
}

func mustEncodeCommand(t *testing.T, spec TransitionSpec) TransitionEnvelope {
	t.Helper()
	env, err := EncodeTransitionCommand(spec)
	if err != nil {
		t.Fatalf("EncodeTransitionCommand: %v", err)
	}
	return env
}

// burnedLifecycleCarrier is the hermetic TKT-379/384 poisoned carrier: it hands
// back a cached "transitioned" terminal for an already-completed
// `tenant-lifecycle-<id>` WITHOUT ever applying the seam (no CAS, no row write).
// It proves a /complete status write cannot trust a workflow terminal result.
type burnedLifecycleCarrier struct {
	enqueued int
}

func (c *burnedLifecycleCarrier) Enqueue(_ context.Context, _ TransitionEnvelope) (CarrierReceipt, error) {
	c.enqueued++
	return CarrierReceipt{WorkflowID: "tenant-lifecycle-burned"}, nil
}

func (c *burnedLifecycleCarrier) AwaitTerminal(_ context.Context, _ CarrierReceipt) (TransitionEnvelope, error) {
	return mustEncodeResult(transitionResult{
		Verdict: TerminalTransitioned, Code: "",
		From: string(StatusWizardInProgress), To: string(StatusActive),
	}), nil
}

// TKT-384 reopen — supersedes TKT-368g AC1b (formerly
// TestCompleteTenantRoutesThroughWorkflow). That bar asserted /complete rides
// the lifecycle carrier and writes the row only at the workflow's terminal
// class. That mechanism IS the defect: a `tenant-lifecycle-<id>` can be burned
// by a terminal-success run so the CAS activity never re-runs (TKT-379,
// reproduced live under TKT-384: 202 active while the row stayed
// wizard_in_progress). The bar now asserts the corrected in-process mechanism:
// even with a carrier deliberately poisoned to return a cached "transitioned"
// terminal, /complete reaches the row through the row-writing seam and never
// touches the carrier. The D9 receipt and after-commit event still fire.
func TestCompleteTenant_BurnedWorkflowStillReachesTarget(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := testTenantID
	seedWizard(t, f, "acme", id)
	spy := &NoopProvisionStarter{}
	f.svc.Provisioner = spy
	sink := newCaptureJourneyAudit()
	f.svc.JourneyAudit = sink
	burned := &burnedLifecycleCarrier{}
	f.svc.Carrier = burned

	before, err := f.tn.FindByID(ctx, id)
	if err != nil || before.Status != StatusWizardInProgress {
		t.Fatalf("precondition = %v/%v, want wizard_in_progress", before, err)
	}
	out, code, err := f.svc.CompleteTenant(ctx, faSessForTenant(t, f, id), "acme", "burned-carrier")
	if err != nil || code != 202 || out.Status != StatusActive {
		t.Fatalf("complete under burned carrier = %+v/%d/%v, want active/202", out, code, err)
	}
	after, err := f.tn.FindByID(ctx, id)
	if err != nil || after.Status != StatusActive {
		t.Fatalf("row after burned-carrier complete = %+v/%v, want active (CAS must re-run in-process)", after, err)
	}
	if burned.enqueued != 0 {
		t.Fatalf("burned carrier enqueued %d time(s), want 0 (in-process seam bypasses it)", burned.enqueued)
	}
	if len(spy.Started) != 0 {
		t.Fatalf("FA leg started provisioning %d time(s), want 0", len(spy.Started))
	}
	if rows := sink.snapshot(); len(rows) != 1 || rows[0].action != "tenant.provisioning_completed" {
		t.Fatalf("JourneyStepCompleted rows = %+v, want one provisioning_completed (complete = active)", rows)
	}
}

// TKT-383 regression: a successful /complete from wizard_in_progress must
// re-read the row as active, on the replay leg and on a fresh key alike —
// no burned terminal-success leaving the row in its predecessor state. The
// SaaS lane owns provisioning, so the complete leg starts no provisioning.
func TestCompleteTenant_AdvancesRowToActiveNoBurn(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := testTenantID
	seedWizard(t, f, "acme", id)
	spy := &NoopProvisionStarter{}
	f.svc.Provisioner = spy
	sess := faSessForTenant(t, f, id)

	before, err := f.tn.FindByID(ctx, id)
	if err != nil {
		t.Fatalf("precondition FindByID: %v", err)
	}
	if before.Status != StatusWizardInProgress {
		t.Fatalf("precondition status = %q, want wizard_in_progress", before.Status)
	}

	// First complete: 202, response active, row re-read active.
	first, code, err := f.svc.CompleteTenant(ctx, sess, "acme", "complete-key-1")
	if err != nil || code != 202 || first.Status != StatusActive {
		t.Fatalf("first complete = %+v/%d/%v", first, code, err)
	}
	after, err := f.tn.FindByID(ctx, id)
	if err != nil || after.Status != StatusActive {
		t.Fatalf("row after first complete = %+v/%v, want active", after, err)
	}

	// Same-key replay: 200 original body, row still active (no re-run).
	replay, code, err := f.svc.CompleteTenant(ctx, sess, "acme", "complete-key-1")
	if err != nil || code != 200 || replay.Status != StatusActive || replay != first {
		t.Fatalf("same-key replay = %+v/%d/%v (first %+v)", replay, code, err, first)
	}
	after, err = f.tn.FindByID(ctx, id)
	if err != nil || after.Status != StatusActive {
		t.Fatalf("row after replay = %+v/%v, want active", after, err)
	}

	// Fresh key at active: 200 no-op, row still active, no new work.
	fresh, code, err := f.svc.CompleteTenant(ctx, sess, "acme", "complete-key-2")
	if err != nil || code != 200 || fresh.Status != StatusActive {
		t.Fatalf("fresh-key complete = %+v/%d/%v", fresh, code, err)
	}
	after, err = f.tn.FindByID(ctx, id)
	if err != nil || after.Status != StatusActive {
		t.Fatalf("row after fresh key = %+v/%v, want active", after, err)
	}

	if len(spy.Started) != 0 {
		t.Fatalf("provision starter called %d times, want 0 on the complete leg", len(spy.Started))
	}
}

// AC2 — one tx handle carries the byte-pinned CAS predicate and both writes.
func TestTransitionAndAuditSingleTransaction(t *testing.T) {
	ctx := context.Background()
	seam, store := newSeamFor(t, testTenantID, StatusWizardInProgress, &captureAlertSink{})
	v, err := seam.Apply(ctx, TransitionSpec{
		TenantID: testTenantID, Slug: "acme", From: StatusWizardInProgress,
		To: StatusProvisioning, Class: ClassWizardCompletion, Fact: FactDecided,
	})
	if err != nil || v.Refusal || !v.StatusWritten || v.Terminal != TerminalTransitioned {
		t.Fatalf("Apply = %+v/%v, want committed transition", v, err)
	}
	begins, commits := store.TxCounts()
	if begins != 1 || commits != 1 {
		t.Fatalf("tx counts = (%d,%d), want (1,1)", begins, commits)
	}
	if status, ok := store.Status(testTenantID); !ok || status != StatusProvisioning {
		t.Fatalf("status = %q/%v, want provisioning", status, ok)
	}
	rows := store.AuditRows()
	if len(rows) != 1 {
		t.Fatalf("audit rows = %d, want 1", len(rows))
	}
	r := rows[0]
	if r.TenantID != testTenantID || r.Class != ClassWizardCompletion ||
		r.Effect != string(StatusProvisioning) || r.Verdict != VerdictTransitioned {
		t.Fatalf("audit tuple = %+v", r)
	}
	const pinned = `UPDATE public.tenants SET status = ?, updated_at = now() WHERE id = ? AND status = ?`
	if casStatusSQL != pinned {
		t.Fatalf("CAS predicate drift:\n got %q\nwant %q", casStatusSQL, pinned)
	}
}

// AC4 — the live table is exactly the 14-row ADR-049a D2-R2 closed set.
func TestD2TransitionTableEqualSet(t *testing.T) {
	want := []string{
		"pending->wizard_in_progress",
		"wizard_in_progress->provisioning",
		"wizard_in_progress->abandoned",
		"provisioning->provisioning_failed",
		"provisioning_failed->provisioning",
		"provisioning->pending_accept",
		"pending_accept->waiting_for_payment",
		"waiting_for_payment->wizard_in_progress",
		"waiting_for_payment->payment_failed",
		"waiting_for_payment->past_due",
		"payment_failed->wizard_in_progress",
		"payment_failed->past_due",
		"past_due->suspended",
		"past_due->wizard_in_progress",
		"wizard_in_progress->active",
	}
	if len(D2R2Table) != len(want) {
		t.Fatalf("table has %d rows, want %d", len(D2R2Table), len(want))
	}
	got := make([]string, 0, len(D2R2Table))
	seen := map[string]bool{}
	for i, e := range D2R2Table {
		if e.Row != i+1 {
			t.Errorf("row %d has number %d", i, e.Row)
		}
		key := d2EdgeKey(e.From, e.To)
		if seen[key] {
			t.Errorf("duplicate edge %q", key)
		}
		seen[key] = true
		got = append(got, key)
		if !IsRegisteredTransitionClass(e.Class) {
			t.Errorf("edge %q has unregistered class %q", key, e.Class)
		}
		// Row 1 (first save / step-1, un-gated by TKT-383 — the in-process
		// first-save finalizer) + rows 2,3,4,5 (HEAD-frozen onboarding) +
		// row 6 (provisioning completion, un-gated by TKT-380 — the invite
		// step) + row 7 (invite-accept fact, un-gated by TKT-368b — the core
		// AcceptInvitation RPC) + row 8 (phase-2 payment captured, un-gated
		// by TKT-368b — the core PatchTenant plan-confirm RPC) + row 15
		// (complete = active, un-gated by TKT-383 — the lifecycle seam) all
		// have landed handlers; rows 9-14 stay gated.
		wantGated := !((e.Row >= 1 && e.Row <= 8) || e.Row == 15)
		if e.Gated != wantGated {
			t.Errorf("row %d gated=%v, want %v", e.Row, e.Gated, wantGated)
		}
	}
	sort.Strings(want)
	sort.Strings(got)
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("D2-R2 edge set drift\n want=%v\n got =%v", want, got)
	}
	for _, excluded := range []string{
		"active->deleted", "active->suspended", "suspended->active",
		"past_due->active", "deleted->purge",
	} {
		parts := strings.SplitN(excluded, "->", 2)
		if _, ok := D2EdgeFor(TenantStatus(parts[0]), TenantStatus(parts[1])); ok {
			t.Errorf("excluded edge %q present in closed set", excluded)
		}
	}
}

// AC5 — every row × both directions; a reverse direction succeeds only when
// it is itself a registered, non-gated row (rows 4↔5 are both HEAD-frozen).
func TestGuardExclusionExhaustive(t *testing.T) {
	ctx := context.Background()
	for _, e := range D2R2Table {
		for _, forward := range []bool{true, false} {
			from, to := e.From, e.To
			if !forward {
				from, to = e.To, e.From
			}
			seam, store := newSeamFor(t, testTenantID, from, &captureAlertSink{})
			v, err := seam.Apply(ctx, TransitionSpec{
				TenantID: testTenantID, Slug: "acme", From: from, To: to,
				Class: e.Class, Fact: FactDecided,
			})
			if err != nil {
				t.Fatalf("%s: Apply: %v", d2EdgeKey(from, to), err)
			}
			wantAllowed := D2HandlerRegistered(from, to)
			if v.Refusal == wantAllowed {
				t.Fatalf("%s: refusal=%v, want allowed=%v (code %q)",
					d2EdgeKey(from, to), v.Refusal, wantAllowed, v.Code)
			}
			status, _ := store.Status(testTenantID)
			rows := store.AuditRows()
			if wantAllowed {
				if status != to || len(rows) != 1 || rows[0].Verdict != VerdictTransitioned {
					t.Fatalf("%s: allowed path status=%q rows=%+v", d2EdgeKey(from, to), status, rows)
				}
			} else {
				if v.Code != CodeInvalidTransition || status != from || len(rows) != 1 || rows[0].Verdict != VerdictRefused {
					t.Fatalf("%s: refused path code=%q status=%q rows=%+v",
						d2EdgeKey(from, to), v.Code, status, rows)
				}
			}
		}
	}
}

// AC6 — a parallel CAS race has exactly one winner; the loser writes nothing.
func TestCASParallelWriteSingleWinner(t *testing.T) {
	ctx := context.Background()
	seam, store := newSeamFor(t, testTenantID, StatusWizardInProgress, &captureAlertSink{})

	var wg sync.WaitGroup
	verdicts := make([]TransitionVerdict, 2)
	errs := make([]error, 2)
	for i := range verdicts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			verdicts[i], errs[i] = seam.Apply(ctx, TransitionSpec{
				TenantID: testTenantID, Slug: "acme", From: StatusWizardInProgress,
				To: StatusProvisioning, Class: ClassWizardCompletion, Fact: FactDecided,
			})
		}(i)
	}
	wg.Wait()

	winner, loser := -1, -1
	for i, v := range verdicts {
		if errs[i] != nil {
			t.Fatalf("worker %d: %v", i, errs[i])
		}
		if v.StatusWritten {
			winner = i
		} else {
			loser = i
		}
	}
	if winner < 0 || loser < 0 || verdicts[loser].Code != SeamRefusalCASMiss {
		t.Fatalf("want one winner + one predecessor_mismatch, got %+v/%+v", verdicts[0], verdicts[1])
	}
	if status, _ := store.Status(testTenantID); status != StatusProvisioning {
		t.Fatalf("final status = %q, want provisioning", status)
	}
	rows := store.AuditRows()
	if len(rows) != 2 {
		t.Fatalf("audit rows = %d, want 2 (one transition, one refusal)", len(rows))
	}
	var transitioned, refused int
	for _, r := range rows {
		switch r.Verdict {
		case VerdictTransitioned:
			transitioned++
		case VerdictRefused:
			refused++
		}
	}
	if transitioned != 1 || refused != 1 {
		t.Fatalf("verdicts = %d transitioned / %d refused", transitioned, refused)
	}
}

// AC7 — an unlisted edge refuses 409 invalid_transition with one refusal row
// and zero status writes.
func TestInvalidTransitionReturns409(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := testTenantID
	seedWizard(t, f, "acme", id)
	receipts := &captureReceiptSink{}
	f.svc.TransitionReceipts = receipts

	// wizard_in_progress → suspended is unlisted in the closed D2-R2 set.
	// (TKT-383 registered wizard_in_progress → active as row 15.)
	_, je := f.svc.routeTransition(ctx, TransitionSpec{
		TenantID: id, Slug: "acme", From: StatusWizardInProgress,
		To: StatusSuspended, Class: ClassPaymentCaptured, Fact: FactDecided,
	})
	if je == nil || je.HTTPStatus != 409 || je.Code != CodeInvalidTransition {
		t.Fatalf("wire refusal = %+v, want 409 invalid_transition", je)
	}
	row, err := f.tn.FindByID(ctx, id)
	if err != nil || row.Status != StatusWizardInProgress {
		t.Fatalf("status after refusal = %v/%v, want wizard_in_progress", row, err)
	}
	if len(receipts.rows) != 1 || receipts.rows[0].action != ActionTenantStatusTransitionRefused {
		t.Fatalf("refusal rows = %+v, want one refusal receipt", receipts.rows)
	}
	if got := receipts.rows[0].outbox["effect"]; got != string(StatusWizardInProgress) {
		t.Fatalf("refusal effect = %q, want current state", got)
	}
}

// AC8a — engine down refuses visibly with the ADR-041 D6 affordance and no
// partial advance.
func TestEngineDownRefusesVisible(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := testTenantID
	seedWizard(t, f, "acme", id)
	store := &tenantStoreTransitionStore{tenants: f.tn, receipts: &captureReceiptSink{}}
	carrier, err := NewInMemoryCarrier(LifecycleDeps{Seam: &CombinedSeam{Store: store}}, true)
	if err != nil {
		t.Fatalf("NewInMemoryCarrier: %v", err)
	}
	carrier.SetDown(true)
	f.svc.Carrier = carrier

	_, je := f.svc.routeTransition(ctx, TransitionSpec{
		TenantID: id, Slug: "acme", From: StatusWizardInProgress,
		To: StatusProvisioning, Class: ClassWizardCompletion, Fact: FactDecided,
	})
	if je == nil || je.HTTPStatus != 503 || je.Code != CodeTransitionUnavailable {
		t.Fatalf("engine-down refusal = %+v, want 503 transition_unavailable", je)
	}
	if !strings.Contains(je.Message, "retry") {
		t.Fatalf("refusal message %q lacks the D6 recovery affordance", je.Message)
	}
	row, err := f.tn.FindByID(ctx, id)
	if err != nil || row.Status != StatusWizardInProgress {
		t.Fatalf("partial advance after engine down: %v/%v", row, err)
	}
}

// AC8b — undecidable evidence remains in state, alerts once and writes one
// refusal row.
func TestUndecidableRemains(t *testing.T) {
	ctx := context.Background()
	alerts := &captureAlertSink{}
	seam, store := newSeamFor(t, testTenantID, StatusWizardInProgress, alerts)
	v, err := seam.Apply(ctx, TransitionSpec{
		TenantID: testTenantID, Slug: "acme", From: StatusWizardInProgress,
		To: StatusProvisioning, Class: ClassWizardCompletion, Fact: FactUndecidable,
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !v.Refusal || v.Code != CodeUndecidable {
		t.Fatalf("verdict = %+v, want undecidable refusal", v)
	}
	if status, _ := store.Status(testTenantID); status != StatusWizardInProgress {
		t.Fatalf("status = %q, want unchanged wizard_in_progress", status)
	}
	if len(alerts.classes) != 1 {
		t.Fatalf("alerts = %v, want one", alerts.classes)
	}
	rows := store.AuditRows()
	if len(rows) != 1 || rows[0].Verdict != VerdictRefused || rows[0].Effect != string(StatusWizardInProgress) {
		t.Fatalf("refusal rows = %+v, want one with unchanged effect", rows)
	}
}

// AC9a — the carrier's argument/result types are opaque bytes; the boundary
// validator refuses garbage, and the envelope exposes no named PII field.
func TestOpaqueEnvelopesOnly(t *testing.T) {
	ctx := context.Background()
	spec := TransitionSpec{
		TenantID: testTenantID, Slug: "acme", From: StatusWizardInProgress,
		To: StatusProvisioning, Class: ClassWizardCompletion, Fact: FactDecided,
	}
	env := mustEncodeCommand(t, spec)
	decoded, err := DecodeTransitionCommand(env)
	if err != nil || decoded != spec {
		t.Fatalf("decode = %+v/%v, want %+v", decoded, err, spec)
	}
	for _, bad := range []TransitionEnvelope{
		TransitionEnvelope("not-json"),
		TransitionEnvelope(`{"TenantID":"x"}`),
		TransitionEnvelope(`{"TenantID":"x","From":"wizard_in_progress","To":"provisioning","Class":"not_registered"}`),
	} {
		if _, err := DecodeTransitionCommand(bad); err == nil {
			t.Fatalf("boundary validator admitted %q", bad)
		}
	}
	if got := WorkflowIDForTenant(testTenantID); got != "tenant-provision-"+testTenantID {
		t.Fatalf("workflowID = %q", got)
	}
	if LifecycleNamespace != config.TemporalNamespacePinned {
		t.Fatalf("namespace = %q", LifecycleNamespace)
	}
	// The result envelope is opaque too.
	out := mustEncodeResult(transitionResult{Verdict: TerminalTransitioned, Code: "", From: "a", To: "b"})
	r, err := DecodeTransitionResult(out)
	if err != nil || r.Verdict != TerminalTransitioned {
		t.Fatalf("result decode = %+v/%v", r, err)
	}
	_ = ctx
}

// AC9c — every emitted D9 class is a registered mask-only class; an
// unregistered class is normalized before any row lands.
func TestMaskOnlyAuditClasses(t *testing.T) {
	ctx := context.Background()
	piiFragments := []string{"email", "card", "cvv", "phone", "address", "first_name", "last_name", "dob"}
	for _, e := range D2R2Table {
		if !IsRegisteredTransitionClass(e.Class) {
			t.Errorf("row %d class %q is not registered", e.Row, e.Class)
		}
		lower := strings.ToLower(e.Class)
		for _, frag := range piiFragments {
			if strings.Contains(lower, frag) {
				t.Errorf("row %d class %q carries PII fragment %q", e.Row, e.Class, frag)
			}
		}
	}
	seam, store := newSeamFor(t, testTenantID, StatusWizardInProgress, &captureAlertSink{})
	_, err := seam.Apply(ctx, TransitionSpec{
		TenantID: testTenantID, Slug: "acme", From: StatusWizardInProgress,
		To: StatusActive, Class: "EMAIL_address", Fact: FactDecided, // unlisted + unregistered
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	rows := store.AuditRows()
	if len(rows) != 1 || rows[0].Class != ClassConfirmSeamFailure {
		t.Fatalf("audit classes = %+v, want normalized refusal class", rows)
	}
}

// AC10 — the D9 row is inside the transaction; JourneyStepCompleted is
// emitted strictly after commit, and synchronous reads stay synchronous.
func TestJourneyStepCompletedAfterCommit(t *testing.T) {
	ctx := context.Background()
	f := newFixture()
	id := testTenantID
	seedWizard(t, f, "acme", id)
	receipts := &captureReceiptSink{}
	seam := &CombinedSeam{Store: &tenantStoreTransitionStore{tenants: f.tn, receipts: receipts}}
	sink := newCaptureJourneyAudit()
	var markers []string
	deps := LifecycleDeps{
		Seam: seam, JourneyAudit: sink,
		Recorder: func(m string) { markers = append(markers, m) },
	}
	out := RunLifecycleWorkflow(ctx, mustEncodeCommand(t, TransitionSpec{
		TenantID: id, Slug: "acme", From: StatusWizardInProgress,
		To: StatusProvisioning, Class: ClassWizardCompletion, Fact: FactDecided,
	}), deps)
	result, err := DecodeTransitionResult(out)
	if err != nil || result.Verdict != TerminalTransitioned {
		t.Fatalf("result = %+v/%v, want transitioned", result, err)
	}
	if !reflect.DeepEqual(markers, []string{"commit", "journey_step_completed"}) {
		t.Fatalf("ordering markers = %v, want commit then journey_step_completed", markers)
	}
	if len(receipts.rows) != 1 || receipts.rows[0].action != ActionTenantStatusTransition {
		t.Fatalf("D9 rows = %+v, want one transition receipt inside tx", receipts.rows)
	}
	rows := sink.snapshot()
	if len(rows) != 1 || rows[0].action != "tenant.provisioning_started" || rows[0].actor.Type != audit.ActorTypeSystem {
		t.Fatalf("JourneyStepCompleted rows = %+v", rows)
	}
	// getStatus is a synchronous row read; it never published an event.
	status, err := f.svc.GetStatus(ctx, boundSess(id), "acme")
	if err != nil || status.Status != StatusProvisioning || len(sink.snapshot()) != 1 {
		t.Fatalf("GetStatus = %+v/%v, row read must stay synchronous", status, err)
	}
}
