// TKT-368b / ADR-011a D9 / ADR-012a D8 — the mask-only D9 receipt for one
// guarded status edge or one refusal. The tuple is fixed and closed:
// (tenant_id, class, effect, verdict). The four cells ride the outbox
// payload; free-form metadata stays empty ({}). No other material is carried.
// Action strings mint here, at the emit site, per ADR-012a D8.
package journey

import (
	"context"
	"fmt"

	"github.com/csprng/core/internal/audit"
)

// Receipt action classes minted at this emit site. Distinct classes keep a
// transition receipt distinguishable from a refusal receipt in the log.
const (
	ActionTenantStatusTransition        = "tenant.status_transition"
	ActionTenantStatusTransitionRefused = "tenant.status_transition_refused"
)

// Receipt verdicts — closed vocabulary, never free-form.
const (
	VerdictTransitioned = "transitioned"
	VerdictRefused      = "refused"
)

// transitionReceipt is the complete D9 row payload. No extra field exists.
type transitionReceipt struct {
	TenantID string `json:"tenant_id"`
	Class    string `json:"class"`
	Effect   string `json:"effect"`
	Verdict  string `json:"verdict"`
}

// auditSink is the minimal Log surface this emit site needs. audit.AuditLogger
// satisfies it; the unit fixtures inject a faking recorder so no service and
// no signing key are required (two-mode seam, fail-closed on a nil sink).
type auditSink interface {
	Log(ctx context.Context, action string, actor audit.Actor, resource audit.Resource, opts ...audit.Option) error
}

// emitTransitionReceipt writes exactly one mask-only row for the receipt.
// A nil sink is a hard error — never a silent drop of an audit obligation.
func emitTransitionReceipt(ctx context.Context, sink auditSink, r transitionReceipt, refused bool) error {
	if sink == nil {
		return fmt.Errorf("journey: no D9 receipt sink wired")
	}
	action := ActionTenantStatusTransition
	if refused {
		action = ActionTenantStatusTransitionRefused
	}
	return sink.Log(ctx, action,
		audit.Actor{Type: audit.ActorTypeSystem},
		audit.Resource{Type: "tenant", ID: r.TenantID},
		audit.WithOutboxPayloadFields(map[string]interface{}{
			"tenant_id": r.TenantID,
			"class":     r.Class,
			"effect":    r.Effect,
			"verdict":   r.Verdict,
		}),
	)
}
