package availability

import (
	"testing"

	"github.com/csprng/core/internal/authz"
)

// TestSoloAuditAdapterForwardsRouting proves the TKT-050a AC2
// composition half that lives in this package: the unit-side
// SoloRoutingEvent maps field-for-field onto AuditEvent (Action,
// Reason, TenantID, IPHash) with the pinned "routed" outcome, and
// lands in the recording sink. The unit-side half (the event IS
// emitted, exactly once, with the derived scope id) is proved by
// TestSelfJoinNoTokenDerivesSoloScopeOnly in internal/authz, which
// cannot import this package (availability imports authz — the
// adapter exists precisely because that edge cannot be reversed).
func TestSoloAuditAdapterForwardsRouting(t *testing.T) {
	recording := &RecordingAuditSink{}
	adapter := SoloAuditAdapter{Sink: recording}

	adapter.Record(authz.SoloRoutingEvent{
		Action:   authz.SoloRoutingAction,
		Reason:   "registered",
		TenantID: "11111111-2222-3333-4444-555555555555",
		IPHash:   "iph-test-source",
	})

	events := recording.Events()
	if len(events) != 1 {
		t.Fatalf("forwarded events = %d, want exactly 1", len(events))
	}
	got := events[0]
	if got.Action != authz.SoloRoutingAction {
		t.Errorf("Action = %q, want %q", got.Action, authz.SoloRoutingAction)
	}
	if got.Reason != "registered" {
		t.Errorf("Reason = %q, want the hook audit note", got.Reason)
	}
	if got.TenantID != "11111111-2222-3333-4444-555555555555" {
		t.Errorf("TenantID = %q, want the derived ind_ scope id", got.TenantID)
	}
	if got.IPHash != "iph-test-source" {
		t.Errorf("IPHash = %q, want the edge-supplied hash carried through", got.IPHash)
	}
	if got.Outcome != SoloRoutingOutcome {
		t.Errorf("Outcome = %q, want %q (informational routing, never success)", got.Outcome, SoloRoutingOutcome)
	}
	if got.ActorID != "" || got.Kid != "" {
		t.Errorf("identity fields = %q/%q, want empty (no authenticated identity on the solo edge)", got.ActorID, got.Kid)
	}
}

func TestSoloAuditAdapterNilSinkNeverPanics(t *testing.T) {
	SoloAuditAdapter{}.Record(authz.SoloRoutingEvent{Action: authz.SoloRoutingAction})
}
