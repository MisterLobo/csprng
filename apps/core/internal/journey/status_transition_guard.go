// TKT-368b / ADR-011a D3/D9, ADR-049 D5, ADR-049a D2-R2 — the fail-closed
// guard over AllowedTransitions. An edge is taken only when BOTH the map
// licenses it AND the caller supplies a DECIDED precondition fact. Anything
// else (an unmapped edge, an unreadable/undecidable fact, a refuted fact) is
// refused: no write, the prior status stands, one alert, one refusal receipt.
// This package mints no payment fact and opens no gate — the fact is supplied
// by the consuming lane at its confirm seam (TKT-316h / 368c/368d).
package journey

import (
	"context"
	"fmt"
	"os"
)

// Fact is the tri-state value a guard consumes. The zero value is
// FactUndecidable so an uninitialized fact always fails closed.
type Fact uint8

const (
	FactUndecidable Fact = iota
	FactDecided
	FactRefuted
)

// Named transition classes (snake_case, minted at the emit site per
// ADR-012a D8). A class is audit vocabulary, never a persisted status token.
const (
	ClassFirstSave                = "first_save"
	ClassWizardCompletion         = "wizard_completion"
	ClassProvisioningCompletion   = "provisioning_completion"
	ClassAcceptFact               = "accept_fact"
	ClassPaymentCaptured          = "payment_captured"
	ClassPaymentAttemptFailed     = "payment_attempt_failed"
	ClassPaymentNoAttempt         = "payment_no_attempt"
	ClassPaymentAttemptsExhausted = "payment_attempts_exhausted"
	ClassFirstInvoicePaid         = "first_invoice_paid"
	ClassConfirmSeamFailure       = "confirm_seam_failure"
	ClassPaymentConfirmed         = "payment_confirmed"
	ClassTThirtySweep             = "t30_sweep"
)

// Guard refusal codes. CodeInvalidTransition is the HEAD wire code
// (errors.go); the other two are this guard's fail-closed classes.
const (
	CodeUndecidable = "undecidable"
	CodeAuditFailed = "audit_failed"
)

// GuardInput is the decision request at a transition seam. TenantID is the
// canonical id — no other identifier enters the audit receipt.
type GuardInput struct {
	TenantID string
	From     TenantStatus
	To       TenantStatus
	Class    string
	Fact     Fact
}

// GuardResult is the verdict. Allowed is false on every refusal path.
type GuardResult struct {
	Allowed bool
	Code    string // "" on the allow path; a refusal code otherwise
}

// AlertSink is the fail-closed alert seam. Production wires a pager/relay
// adapter; the fixtures inject a recorder. A nil sink falls back to stderr.
type AlertSink interface {
	Alert(ctx context.Context, class string)
}

type stderrAlertSink struct{}

func (stderrAlertSink) Alert(_ context.Context, class string) {
	fmt.Fprintf(os.Stderr, "[journey] TKT-368b: fail-closed refusal alert: %s\n", class)
}

// TransitionAllowed reports whether the documented map licenses the edge.
func TransitionAllowed(from, to TenantStatus) bool {
	for _, target := range AllowedTransitions[from] {
		if target == to {
			return true
		}
	}
	return false
}

// GuardTransition decides one edge and writes exactly one D9 receipt either
// way. Fail-closed ordering: the map check and the fact check both precede any
// transition receipt, and a refusal never writes a transition receipt.
func GuardTransition(ctx context.Context, in GuardInput, sink auditSink, alerts AlertSink) (GuardResult, error) {
	if alerts == nil {
		alerts = stderrAlertSink{}
	}
	refuse := func(code string) (GuardResult, error) {
		alerts.Alert(ctx, in.Class)
		err := emitTransitionReceipt(ctx, sink, transitionReceipt{
			TenantID: in.TenantID,
			Class:    in.Class,
			Effect:   string(in.From), // remain in the current state
			Verdict:  VerdictRefused,
		}, true)
		return GuardResult{Allowed: false, Code: code}, err
	}

	if !TransitionAllowed(in.From, in.To) {
		return refuse(CodeInvalidTransition)
	}
	if in.Fact != FactDecided {
		return refuse(CodeUndecidable)
	}

	if err := emitTransitionReceipt(ctx, sink, transitionReceipt{
		TenantID: in.TenantID,
		Class:    in.Class,
		Effect:   string(in.To),
		Verdict:  VerdictTransitioned,
	}, false); err != nil {
		// Audit failure refuses the transition: a row is mandatory (D9).
		alerts.Alert(ctx, in.Class)
		return GuardResult{Allowed: false, Code: CodeAuditFailed}, err
	}
	return GuardResult{Allowed: true}, nil
}
