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

// TestSoloRoutingAdapterForwardsAllFields is the TKT-103d AC6 bar
// (adapter half): the availability adapter forwards the vertical /
// requirement / release triple field-for-field onto
// availability.AuditEvent.
func TestSoloRoutingAdapterForwardsAllFields(t *testing.T) {
	recording := &RecordingAuditSink{}
	adapter := SoloAuditAdapter{Sink: recording}

	adapter.Record(authz.SoloRoutingEvent{
		Action:          authz.SoloRoutingAction,
		Reason:          "registered",
		TenantID:        "11111111-2222-3333-4444-555555555555",
		IPHash:          "iph-test-source",
		Vertical:        "healthcare",
		RequirementKeys: []string{"license_number", "certification_body", "license_expiry"},
		ReleaseReason:   "registered",
	})

	events := recording.Events()
	if len(events) != 1 {
		t.Fatalf("forwarded events = %d, want exactly 1", len(events))
	}
	got := events[0]
	if got.Vertical != "healthcare" {
		t.Errorf("Vertical = %q, want %q", got.Vertical, "healthcare")
	}
	wantKeys := []string{"license_number", "certification_body", "license_expiry"}
	if len(got.RequirementKeys) != len(wantKeys) {
		t.Fatalf("RequirementKeys = %v, want %v", got.RequirementKeys, wantKeys)
	}
	for i := range wantKeys {
		if got.RequirementKeys[i] != wantKeys[i] {
			t.Errorf("RequirementKeys[%d] = %q, want %q", i, got.RequirementKeys[i], wantKeys[i])
		}
	}
	if got.ReleaseReason != "registered" {
		t.Errorf("ReleaseReason = %q, want %q", got.ReleaseReason, "registered")
	}
}
