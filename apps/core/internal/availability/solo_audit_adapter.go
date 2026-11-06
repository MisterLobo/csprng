package availability

import (
	"github.com/csprng/core/internal/authz"
)

// SoloRoutingOutcome is the AuditEvent.Outcome vocabulary for a
// forwarded solo-intake routing record. It is informational
// ("routed"), never "success": a routed submission may still halt at
// pending approval, and claiming success here would overstate the
// enrollment result. It is deliberately not "denied"/"rejected" so
// the async sink treats it as allowed-hit volume, not a required
// security outcome.
const SoloRoutingOutcome = "routed"

// SoloAuditAdapter bridges authz solo-intake routing decisions onto
// the landed AuditSink contract (TKT-050a AC2). It is an adapter, not
// a second audit schema (precedent: DenialSinkAdapter in audit.go):
// the four routing fields map 1:1 onto AuditEvent, and the outcome
// is pinned to SoloRoutingOutcome above. ActorID/Kid stay empty —
// the solo edge has no authenticated identity, and the source is
// carried as IPHash only — so SanitizeAuditEvent passes the event
// through untouched (no raw identity exists to fingerprint here).
type SoloAuditAdapter struct {
	Sink AuditSink
}

// Record implements authz.SoloAuditSink.
func (a SoloAuditAdapter) Record(event authz.SoloRoutingEvent) {
	if a.Sink == nil {
		return
	}
	a.Sink.Record(SanitizeAuditEvent(AuditEvent{
		Action:          event.Action,
		Reason:          event.Reason,
		TenantID:        event.TenantID,
		IPHash:          event.IPHash,
		Outcome:         SoloRoutingOutcome,
		Vertical:        event.Vertical,
		RequirementKeys: event.RequirementKeys,
		ReleaseReason:   event.ReleaseReason,
	}))
}

// Compile-time conformance: the adapter satisfies the unit-side seam,
// which is what lets the AC2 bar run the enrollment unit straight
// into a RecordingAuditSink with no test-only glue.
var _ authz.SoloAuditSink = SoloAuditAdapter{}
