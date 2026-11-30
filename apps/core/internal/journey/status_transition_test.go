package journey

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/audit"
)

// ---------------------------------------------------------------------------
// Map fixtures (BA-AC1, BA-AC4, correction fixture, BA-AC14–16)
// ---------------------------------------------------------------------------

func edgeSet(m map[TenantStatus][]TenantStatus) map[string]bool {
	out := make(map[string]bool)
	for from, targets := range m {
		for _, to := range targets {
			out[string(from)+"->"+string(to)] = true
		}
	}
	return out
}

func sortedSet(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// TestAllowedTransitionsEdgeSet is BA-AC1: the map is EXACTLY the nine HEAD
// edges + the ADR-011a D3/D11 extension + ADR-049a's three payment_failed
// edges + D2-R2 row 14. Any extra edge fails.
func TestAllowedTransitionsEdgeSet(t *testing.T) {
	want := []string{
		// nine HEAD edges
		"wizard_in_progress->provisioning",
		"wizard_in_progress->abandoned",
		"provisioning->active",
		"provisioning->provisioning_failed",
		"provisioning_failed->provisioning",
		"active->suspended",
		"active->deleted",
		"suspended->active",
		"suspended->deleted",
		// ADR-011a D3/D11 extensions
		"pending->wizard_in_progress",
		"provisioning->pending_accept",
		"pending_accept->waiting_for_payment",
		"waiting_for_payment->wizard_in_progress",
		"wizard_in_progress->active",
		"waiting_for_payment->past_due",
		"active->past_due",
		"past_due->active",
		"past_due->suspended",
		// ADR-049a D2-R2 new rows
		"waiting_for_payment->payment_failed",
		"payment_failed->wizard_in_progress",
		"payment_failed->past_due",
		"past_due->wizard_in_progress",
	}
	wantSet := make(map[string]bool, len(want))
	for _, e := range want {
		wantSet[e] = true
	}
	got := edgeSet(AllowedTransitions)
	if !reflect.DeepEqual(sortedSet(wantSet), sortedSet(got)) {
		t.Fatalf("AllowedTransitions edge set drift\n want=%v\n got =%v", sortedSet(wantSet), sortedSet(got))
	}
	if len(want) != len(got) {
		t.Fatalf("edge count: want %d, got %d", len(want), len(got))
	}
}

// TestOnboardingSubsetMatchesADR049aD2R2 proves the correction: the onboarding
// subset of the machine is set-equal to accepted ADR-049a's live D2-R2 table
// (14 edges, including row 14 past_due → wizard_in_progress). The three edges
// the ticket's by-addition names are not the whole onboarding machine.
func TestOnboardingSubsetMatchesADR049aD2R2(t *testing.T) {
	// Content anchor: ADR-049a D2-R2 (the live 14-row table), NOT a line number.
	d2r2 := []string{
		"pending->wizard_in_progress",             // 1
		"wizard_in_progress->provisioning",        // 2
		"wizard_in_progress->abandoned",           // 3
		"provisioning->provisioning_failed",       // 4
		"provisioning_failed->provisioning",       // 5
		"provisioning->pending_accept",            // 6
		"pending_accept->waiting_for_payment",     // 7
		"waiting_for_payment->wizard_in_progress", // 8
		"waiting_for_payment->payment_failed",     // 9
		"waiting_for_payment->past_due",           // 10 (no-attempt law, D9/D13)
		"payment_failed->wizard_in_progress",      // 11
		"payment_failed->past_due",                // 12 (exhaustion)
		"past_due->suspended",                     // 13
		"past_due->wizard_in_progress",            // 14
	}
	got := edgeSet(AllowedTransitions)
	for _, edge := range d2r2 {
		if !got[edge] {
			t.Errorf("ADR-049a D2-R2 edge %q missing from AllowedTransitions", edge)
		}
	}

	// Onboarding-only source states must have EXACTLY the D2-R2 target set —
	// no extra edge may creep in, and no D2-R2 edge may be dropped.
	exact := map[TenantStatus][]string{
		StatusPending:            {"wizard_in_progress"},
		StatusPendingAccept:      {"waiting_for_payment"},
		StatusWaitForPayment:     {"wizard_in_progress", "payment_failed", "past_due"},
		StatusPaymentFailed:      {"wizard_in_progress", "past_due"},
		StatusProvisioningFailed: {"provisioning"},
	}
	for from, targets := range exact {
		var gotTargets []string
		for _, to := range AllowedTransitions[from] {
			gotTargets = append(gotTargets, string(to))
		}
		sort.Strings(gotTargets)
		sort.Strings(targets)
		if !reflect.DeepEqual(targets, gotTargets) {
			t.Errorf("%s targets: want %v, got %v", from, targets, gotTargets)
		}
	}

	// Shared states: D2-R2 targets must be present; the only permitted extras
	// are the broader post-onboarding ADR-011a legs (active), which ADR-049a
	// explicitly leaves to ADR-011a.
	for _, tc := range []struct {
		from  TenantStatus
		want  []string
		extra []string
	}{
		{StatusWizardInProgress, []string{"provisioning", "abandoned"}, []string{"active"}},
		{StatusProvisioning, []string{"provisioning_failed", "pending_accept"}, []string{"active"}},
		{StatusPastDue, []string{"suspended", "wizard_in_progress"}, []string{"active"}},
	} {
		gotTargets := make(map[string]bool)
		for _, to := range AllowedTransitions[tc.from] {
			gotTargets[string(to)] = true
		}
		allowed := make(map[string]bool)
		for _, w := range tc.want {
			allowed[w] = true
			if !gotTargets[w] {
				t.Errorf("%s missing D2-R2 target %q", tc.from, w)
			}
		}
		for _, e := range tc.extra {
			allowed[e] = true
		}
		for g := range gotTargets {
			if !allowed[g] {
				t.Errorf("%s has out-of-contract target %q", tc.from, g)
			}
		}
	}
}

func TestSupersededDirectEdgeAbsent(t *testing.T) {
	if TransitionAllowed(StatusWaitForPayment, StatusActive) {
		t.Fatal("superseded direct waiting_for_payment -> active edge must be absent")
	}
	if !TransitionAllowed(StatusWaitForPayment, StatusWizardInProgress) {
		t.Fatal("exit (a) must re-point at phase-2 wizard_in_progress")
	}
}

func TestPaymentFailedConstantPinned(t *testing.T) {
	cases := map[TenantStatus]string{
		StatusPending:        "pending",
		StatusPendingAccept:  "pending_accept",
		StatusWaitForPayment: "waiting_for_payment",
		StatusPastDue:        "past_due",
		StatusPaymentFailed:  "payment_failed",
	}
	for got, want := range cases {
		if string(got) != want {
			t.Errorf("persisted constant byte drift: got %q, want %q", string(got), want)
		}
	}
}

func TestPaymentFailedThreeEdges(t *testing.T) {
	for _, edge := range []struct{ from, to TenantStatus }{
		{StatusWaitForPayment, StatusPaymentFailed},
		{StatusPaymentFailed, StatusWizardInProgress},
		{StatusPaymentFailed, StatusPastDue},
	} {
		if !TransitionAllowed(edge.from, edge.to) {
			t.Errorf("ADR-049a D2-R2 edge %s -> %s missing", edge.from, edge.to)
		}
	}
	var targets []string
	for _, to := range AllowedTransitions[StatusPaymentFailed] {
		targets = append(targets, string(to))
	}
	sort.Strings(targets)
	if !reflect.DeepEqual(targets, []string{"past_due", "wizard_in_progress"}) {
		t.Fatalf("payment_failed exit set: got %v", targets)
	}
	// ADR-049a D9/D13: the past_due law is no-attempt, not dunning exhaustion.
	src, err := os.ReadFile("contracts_draft.go")
	if err != nil {
		t.Fatalf("read contracts_draft.go: %v", err)
	}
	if !strings.Contains(string(src), "NO payment attempt was made") {
		t.Fatal("waiting_for_payment -> past_due must carry ADR-049a D9/D13 no-attempt law")
	}
}

func TestSuspendedActivePreconditionsComment(t *testing.T) {
	src, err := os.ReadFile("contracts_draft.go")
	if err != nil {
		t.Fatalf("read contracts_draft.go: %v", err)
	}
	for _, needle := range []string{
		"ADR-011a D5",
		"STRENGTHENED PRECONDITIONS",
		"payment confirmation PLUS idempotent re-provision",
		"slug and tenant id never change",
		"no re-invite",
		"no fresh wizard",
	} {
		if !strings.Contains(string(src), needle) {
			t.Errorf("suspended -> active comment missing %q", needle)
		}
	}
	// Comment only: no new edge introduced by this ticket.
	var targets []string
	for _, to := range AllowedTransitions[StatusSuspended] {
		targets = append(targets, string(to))
	}
	sort.Strings(targets)
	if !reflect.DeepEqual(targets, []string{"active", "deleted"}) {
		t.Fatalf("suspended target set changed: %v", targets)
	}
}

// ---------------------------------------------------------------------------
// Audit + guard fixtures (BA-AC8, BA-AC10)
// ---------------------------------------------------------------------------

type receiptRow struct {
	action   string
	outbox   map[string]interface{}
	metadata map[string]interface{}
}

type captureReceiptSink struct {
	rows []receiptRow
}

func (c *captureReceiptSink) Log(_ context.Context, action string, _ audit.Actor, _ audit.Resource, opts ...audit.Option) error {
	o := audit.CaptureOptions(opts...)
	c.rows = append(c.rows, receiptRow{action: action, outbox: o.OutboxFields, metadata: o.Metadata})
	return nil
}

func (*captureReceiptSink) Verify(context.Context, uuid.UUID) (bool, error) { return false, nil }

// failReceiptSink models a D9 receipt sink whose Log fails to persist a row.
// It counts emit attempts (so a test can prove the guard DID try to write the
// mandatory receipt) but never appends a row — a failed write lands nothing.
type failReceiptSink struct {
	failErr error
	calls   int
	rows    []receiptRow
}

func (f *failReceiptSink) Log(_ context.Context, action string, _ audit.Actor, _ audit.Resource, opts ...audit.Option) error {
	f.calls++
	if f.failErr != nil {
		return f.failErr // write failed: nothing persisted
	}
	o := audit.CaptureOptions(opts...)
	f.rows = append(f.rows, receiptRow{action: action, outbox: o.OutboxFields, metadata: o.Metadata})
	return nil
}

func (*failReceiptSink) Verify(context.Context, uuid.UUID) (bool, error) { return false, nil }

type captureAlertSink struct{ classes []string }

func (c *captureAlertSink) Alert(_ context.Context, class string) {
	c.classes = append(c.classes, class)
}

func TestOneMaskOnlyAuditRowPerEdge(t *testing.T) {
	ctx := context.Background()
	for from, targets := range AllowedTransitions {
		for _, to := range targets {
			sink := &captureReceiptSink{}
			alerts := &captureAlertSink{}
			res, err := GuardTransition(ctx, GuardInput{
				TenantID: "11111111-1111-1111-1111-111111111111",
				From:     from,
				To:       to,
				Class:    ClassPaymentCaptured,
				Fact:     FactDecided,
			}, sink, alerts)
			if err != nil || !res.Allowed {
				t.Fatalf("%s -> %s: allowed=%+v err=%v", from, to, res, err)
			}
			if len(sink.rows) != 1 {
				t.Fatalf("%s -> %s: want exactly one row, got %d", from, to, len(sink.rows))
			}
			row := sink.rows[0]
			if row.action != ActionTenantStatusTransition {
				t.Errorf("%s -> %s: action %q", from, to, row.action)
			}
			for _, k := range []string{"tenant_id", "class", "effect", "verdict"} {
				if _, ok := row.outbox[k]; !ok {
					t.Errorf("%s -> %s: missing tuple cell %q", from, to, k)
				}
			}
			if len(row.outbox) != 4 {
				t.Errorf("%s -> %s: extra tuple cells: %v", from, to, row.outbox)
			}
			if len(row.metadata) != 0 {
				t.Errorf("%s -> %s: free-form metadata present: %v", from, to, row.metadata)
			}
		}
	}

	// Every refusal class writes exactly one refusal row.
	for _, tc := range []struct {
		name string
		in   GuardInput
	}{
		{"unmapped", GuardInput{From: StatusActive, To: StatusPaymentFailed, Fact: FactDecided}},
		{"undecidable", GuardInput{From: StatusWaitForPayment, To: StatusPaymentFailed, Fact: FactUndecidable}},
		{"refuted", GuardInput{From: StatusPaymentFailed, To: StatusPastDue, Fact: FactRefuted}},
	} {
		sink := &captureReceiptSink{}
		alerts := &captureAlertSink{}
		tc.in.TenantID = "22222222-2222-2222-2222-222222222222"
		tc.in.Class = ClassPaymentAttemptFailed
		res, err := GuardTransition(ctx, tc.in, sink, alerts)
		if err != nil {
			t.Fatalf("%s: err=%v", tc.name, err)
		}
		if res.Allowed {
			t.Errorf("%s: refusal path allowed the edge", tc.name)
		}
		if len(sink.rows) != 1 || sink.rows[0].action != ActionTenantStatusTransitionRefused {
			t.Errorf("%s: want exactly one refusal row, got %+v", tc.name, sink.rows)
		}
		if len(alerts.classes) != 1 {
			t.Errorf("%s: want exactly one alert, got %v", tc.name, alerts.classes)
		}
	}
}

func TestUndecidableRefusesRemainsAndAlerts(t *testing.T) {
	ctx := context.Background()
	// Two ADR-049a edges: attempt-failed entry and exhaustion exit.
	for _, tc := range []struct {
		from, to TenantStatus
		class    string
	}{
		{StatusWaitForPayment, StatusPaymentFailed, ClassPaymentAttemptFailed},
		{StatusPaymentFailed, StatusPastDue, ClassPaymentAttemptsExhausted},
	} {
		sink := &captureReceiptSink{}
		alerts := &captureAlertSink{}
		res, err := GuardTransition(ctx, GuardInput{
			TenantID: "33333333-3333-3333-3333-333333333333",
			From:     tc.from,
			To:       tc.to,
			Class:    tc.class,
			Fact:     FactUndecidable,
		}, sink, alerts)
		if err != nil {
			t.Fatalf("%s -> %s: err=%v", tc.from, tc.to, err)
		}
		if res.Allowed || res.Code != CodeUndecidable {
			t.Errorf("%s -> %s: want refusal/undecidable, got %+v", tc.from, tc.to, res)
		}
		if len(alerts.classes) != 1 {
			t.Errorf("%s -> %s: alert seam not invoked", tc.from, tc.to)
		}
		if len(sink.rows) != 1 || sink.rows[0].outbox["effect"] != string(tc.from) {
			t.Errorf("%s -> %s: prior state not held in refusal row: %+v", tc.from, tc.to, sink.rows)
		}
	}
}

// TestAuditEmitFailureRefusesTransition is the D9 "row is mandatory ⇒ refuse
// the transition" guarantee: when the receipt sink cannot persist the row, the
// guard refuses the edge, surfaces the audit error, alerts exactly once, and
// leaves no transition receipt behind. Covers status_transition_guard.go's
// audit-emit-failure branch (the sink.Log error => CodeAuditFailed return).
func TestAuditEmitFailureRefusesTransition(t *testing.T) {
	ctx := context.Background()
	sinkErr := errors.New("D9 receipt store unavailable")
	sink := &failReceiptSink{failErr: sinkErr}
	alerts := &captureAlertSink{}

	res, err := GuardTransition(ctx, GuardInput{
		TenantID: "44444444-4444-4444-4444-444444444444",
		From:     StatusWaitForPayment,
		To:       StatusPaymentFailed,
		Class:    ClassPaymentAttemptFailed,
		Fact:     FactDecided, // otherwise the guard refuses before the emit
	}, sink, alerts)

	if res.Allowed {
		t.Fatal("audit emit failure must refuse the transition")
	}
	if res.Code != CodeAuditFailed {
		t.Errorf("want refusal code %q, got %q", CodeAuditFailed, res.Code)
	}
	if err == nil {
		t.Fatal("want non-nil audit error, got nil")
	}
	if !errors.Is(err, sinkErr) {
		t.Errorf("want the sink error to propagate unchanged, got %v", err)
	}
	if len(alerts.classes) != 1 {
		t.Fatalf("want exactly one alert on the audit-failure refusal, got %v", alerts.classes)
	}
	if sink.calls != 1 {
		t.Fatalf("want exactly one transition-receipt emit attempt, got %d", sink.calls)
	}
	if len(sink.rows) != 0 {
		t.Fatalf("no transition receipt may be written on emit failure, got %+v", sink.rows)
	}
}

// TestNilReceiptSinkFailsClosed covers the nil-sink hard-error path in
// emitTransitionReceipt (status_transition_audit.go): a missing D9 sink is a
// hard error, never a silent drop of the audit obligation, and the guard must
// refuse the edge with CodeAuditFailed rather than fail open.
func TestNilReceiptSinkFailsClosed(t *testing.T) {
	ctx := context.Background()

	// Direct seam: a nil sink is a hard error, not a silent drop.
	directErr := emitTransitionReceipt(ctx, nil, transitionReceipt{
		TenantID: "55555555-5555-5555-5555-555555555555",
		Class:    ClassPaymentCaptured,
		Effect:   string(StatusActive),
		Verdict:  VerdictTransitioned,
	}, false)
	if directErr == nil {
		t.Fatal("emitTransitionReceipt with a nil sink must return an error")
	}
	if !strings.Contains(directErr.Error(), "no D9 receipt sink wired") {
		t.Errorf("want the nil-sink hard error, got %q", directErr.Error())
	}

	// Guard seam: with no receipt sink wired, the transition is refused.
	alerts := &captureAlertSink{}
	res, err := GuardTransition(ctx, GuardInput{
		TenantID: "66666666-6666-6666-6666-666666666666",
		From:     StatusWaitForPayment,
		To:       StatusPaymentFailed,
		Class:    ClassPaymentAttemptFailed,
		Fact:     FactDecided,
	}, nil, alerts)
	if res.Allowed {
		t.Fatal("nil receipt sink must refuse the transition")
	}
	if res.Code != CodeAuditFailed {
		t.Errorf("want refusal code %q, got %q", CodeAuditFailed, res.Code)
	}
	if err == nil {
		t.Fatal("want non-nil audit error from the nil sink, got nil")
	}
	if !strings.Contains(err.Error(), "no D9 receipt sink wired") {
		t.Errorf("want the nil-sink hard error to propagate, got %q", err.Error())
	}
	if len(alerts.classes) != 1 {
		t.Fatalf("want exactly one alert on the nil-sink refusal, got %v", alerts.classes)
	}
}

// ---------------------------------------------------------------------------
// Migration fixtures (BA-AC6, BA-AC7)
// ---------------------------------------------------------------------------

const (
	wideningUpFile   = "000061_tenant_status_lifecycle_widening.up.sql"
	wideningDownFile = "000061_tenant_status_lifecycle_widening.down.sql"
)

func migrationDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "migrations"))
	if err != nil {
		t.Fatalf("migration dir: %v", err)
	}
	return dir
}

func TestMigrationAdditiveOnly(t *testing.T) {
	dir := migrationDir(t)
	for _, name := range []string{wideningUpFile, wideningDownFile} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		upper := strings.ToUpper(string(b))
		if strings.Contains(upper, "CREATE TABLE") {
			t.Errorf("%s: CREATE TABLE present", name)
		}
		if strings.Contains(upper, "ADD COLUMN") {
			t.Errorf("%s: ADD COLUMN present", name)
		}
	}
	// The HEAD CHECK file is retained verbatim — never edited by this pair.
	orig, err := os.ReadFile(filepath.Join(dir, "000006_tenant_journey_checks.up.sql"))
	if err != nil {
		t.Fatalf("read 000006: %v", err)
	}
	for _, added := range []string{"payment_failed", "pending_accept", "waiting_for_payment", "past_due"} {
		if strings.Contains(string(orig), added) {
			t.Errorf("000006 was edited: contains %q", added)
		}
	}
}

func TestLandTimeMigrationSlot(t *testing.T) {
	if !strings.HasPrefix(wideningUpFile, "000061") {
		t.Fatalf("landed slot must be 000061, got %s", wideningUpFile)
	}
	// Land-time slot must clear the TKT-316h 000048 reservation.
	if "000061" <= "000048" {
		t.Fatal("slot must be greater than the 000048 reservation")
	}
	dir := migrationDir(t)
	for _, name := range []string{wideningUpFile, wideningDownFile} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("landed pair missing %s: %v", name, err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "000061") && e.Name() != wideningUpFile && e.Name() != wideningDownFile {
			t.Fatalf("duplicate 000061 slot: %s", e.Name())
		}
	}
}
