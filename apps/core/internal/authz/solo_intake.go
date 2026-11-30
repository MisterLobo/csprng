package authz

import (
	"sync"
)

// Solo self-join intake routing audit (TKT-050a AC2).
//
// The solo (AudienceIndependent) submission derives its own `ind_`
// scope server-side and never attaches to any tenant, so the routing
// decision itself is the auditable security event: which scope a
// no-token submission was routed to, under which hook note, from
// which source-IP hash. It is recorded on the solo path BEFORE the
// approval seam answers, so both the active and the pending outcomes
// leave exactly one routing record.
//
// Layering: availability imports authz (bun_store.go), so authz
// cannot import availability — the sink contract lives HERE and the
// adapter onto the landed availability.AuditSink lives in
// availability (solo_audit_adapter.go). The AC2 test asserts the
// event fields on the recording sink below; the adapter test in
// availability proves the field-for-field forwarding onto
// availability.AuditEvent. Together they are the "via
// availability.AuditSink.Record" bar the ticket names.

// SoloRoutingAction is the audit action recorded for every solo
// intake submission. One value, no per-outcome split: whether the
// submission then enrolled or pended is carried by the enrollment
// result itself, not by a second action.
const SoloRoutingAction = "enrollment.solo.routing"

// OrgReleaseAction is the audit action recorded for an org-path
// per-provider release record (TKT-103d §5 / AC6b): the org path's
// release is recorded per provider, naming the requirement set and
// the release reason, exactly as the solo path's routing record does.
const OrgReleaseAction = "enrollment.org.release"

// SoloRoutingEvent is the auditable routing decision for one solo
// self-join intake submission. Every field is server-derived: the
// hook's audit note (MembershipInitialState.Reason), the derived
// `ind_` scope id, and the edge-supplied source-IP hash. Nothing
// here is caller-presented authority.
//
// The vertical / requirement / release triple (TKT-103d §5) names
// what was required of this provider and why it was released: the
// tenancy's RESOLVED vertical, the effective requirement keys
// demanded, and the release reason. The existing Reason field keeps
// carrying the hook's audit note.
type SoloRoutingEvent struct {
	// Action is always SoloRoutingAction.
	Action string
	// Reason is the hook's audit note (e.g. policy.ReasonRegistered
	// for a provider-side start held at pending).
	Reason string
	// TenantID is the derived `ind_` scope id (string form): the
	// only scope this submission was ever routed to.
	TenantID string
	// IPHash is the edge-supplied source-IP hash (opaque to the
	// unit: carried, never interpreted).
	IPHash string
	// Vertical is the tenancy's RESOLVED vertical (policy.Vertical
	// as a string; empty for non-vertical paths).
	Vertical string
	// RequirementKeys are the tenancy's resolved requirement keys
	// demanded of this applicant (empty for an unregulated tenancy).
	RequirementKeys []string
	// ReleaseReason is the reason from policy.ReleaseDecision.
	ReleaseReason string
}

// SoloAuditSink receives solo-intake routing decisions. Production
// wiring passes the availability adapter; hermetic tests pass the
// recording sink below.
type SoloAuditSink interface {
	Record(SoloRoutingEvent)
}

// RecordingSoloAuditSink is a deterministic test sink (precedent:
// availability.RecordingAuditSink, which likewise lives beside the
// production code so hermetic tests share one construction).
type RecordingSoloAuditSink struct {
	mu     sync.Mutex
	events []SoloRoutingEvent
}

// Record implements SoloAuditSink.
func (s *RecordingSoloAuditSink) Record(event SoloRoutingEvent) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.events = append(s.events, event)
	s.mu.Unlock()
}

// Events returns a copy of the recorded events.
func (s *RecordingSoloAuditSink) Events() []SoloRoutingEvent {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SoloRoutingEvent, len(s.events))
	copy(out, s.events)
	return out
}

// TotalIdentities reports identities across ALL channel buckets
// (test helper; NOT part of TenantIdentityStore). The solo pending
// path must leave this at zero: a held submission materializes no
// identity in any tenancy, including its own derived scope.
func (s *InMemoryTenantIdentityStore) TotalIdentities() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	total := 0
	for _, b := range s.bySchema {
		total += len(b.byLoginID)
	}
	return total
}
