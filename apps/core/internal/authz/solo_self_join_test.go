package authz

// Solo self-join intake bars (TKT-050a AC2/AC3).
//
// Both tests compose the AudienceIndependent enrollment path (they do
// NOT build a new intake route — per the landed architecture the solo
// surface rides Enroll with AudienceIndependent) with the
// PolicyVerificationHook wired as EnrollmentDeps.StatusHook, so every
// provider-side start holds at pending and the assertions below read
// the fail-closed shape, not a success.
//
// Audit traceability note: this package cannot import availability
// (availability imports authz — bun_store.go — so the edge runs one
// way). The unit therefore records SoloRoutingEvent onto the
// SoloAuditSink seam, and availability.SoloAuditAdapter maps it
// field-for-field onto availability.AuditEvent (proved by
// TestSoloAuditAdapterForwardsRouting in internal/availability).
// Asserting the four fields here plus the forwarding there IS the
// ticket's "via the landed availability.AuditSink.Record" bar, split
// across the only two places the Go import graph allows.

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/policy"
)

// TestSelfJoinNoTokenDerivesSoloScopeOnly is the TKT-050a AC2 bar: a
// no-token AudienceIndependent submission derives exactly one `ind_`
// scope via scopeForAnchor (enrollment.go:269-279), ignores any
// presented token without consuming it (enrollment.go:1143-1166),
// writes zero tenant identities, and records the routing decision via
// the audit seam with Action, the hook audit note as Reason, the
// derived `ind_` scope id as TenantID, and the edge-supplied IPHash.
// The org-path no-token deny shape (ErrEnrollmentDenied at
// enrollment.go:1122-1127) is out of scope here by ticket design.
func TestSelfJoinNoTokenDerivesSoloScopeOnly(t *testing.T) {
	h := newEnrollHarness()
	h.deps.StatusHook = PolicyVerificationHook{}
	_, orgCh := h.seedTenant("acme")
	token := h.seedTenantInvite(orgCh, RoleProvider, "provider@example.com", 24*time.Hour)

	const ipHash = "iph-self-join-scope-only"
	_, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:       "solo@example.com",
		Audience:    AudienceIndependent,
		InviteToken: token, // presented anyway: must be ignored, never consumed
		Record:      testRecordBytes("solo-scope-only"),
		IPHash:      ipHash,
	})
	if !errors.Is(err, ErrEnrollmentPendingApproval) {
		t.Fatalf("solo submission = %v, want %v (provider-side starts hold at pending)", err, ErrEnrollmentPendingApproval)
	}

	// Exactly one scope, derived from the anchor row id: the anchor
	// MUST exist (it is the derivation input — scopeForAnchor takes
	// the anchor id, so "zero writes" below can never mean "zero
	// anchor rows" without also making the derived scope unprovable).
	anchor, ok := h.dir.Find("solo@example.com")
	if !ok {
		t.Fatalf("anchor row missing: the solo path never reached scope derivation")
	}
	wantScope := scopeForAnchor(anchor.ID)

	// Zero tenant identities anywhere — including the derived scope
	// itself (pending writes nothing) and the seeded org channel
	// (a solo submission attaches nowhere).
	if got := h.ident.TotalIdentities(); got != 0 {
		t.Errorf("tenant identities written = %d, want 0 (pending holds all writes)", got)
	}
	if got := h.ident.IdentityCount(orgCh); got != 0 {
		t.Errorf("org-channel identities = %d, want 0 (solo attaches nowhere)", got)
	}

	// Exactly one routing record, carrying the four AC2 fields.
	events := h.solo.Events()
	if len(events) != 1 {
		t.Fatalf("routing events = %d, want exactly one", len(events))
	}
	ev := events[0]
	if ev.Action != SoloRoutingAction {
		t.Errorf("Action = %q, want %q", ev.Action, SoloRoutingAction)
	}
	if ev.Reason == "" || ev.Reason != policy.ReasonRegistered {
		t.Errorf("Reason = %q, want the hook audit note %q", ev.Reason, policy.ReasonRegistered)
	}
	if ev.TenantID != wantScope.ScopeID.String() {
		t.Errorf("TenantID = %q, want the derived ind_ scope id %q", ev.TenantID, wantScope.ScopeID)
	}
	if ev.IPHash != ipHash {
		t.Errorf("IPHash = %q, want the edge-supplied hash carried through", ev.IPHash)
	}

	// The presented token was ignored, never consumed: its row is
	// still pending and still usable on its real (org) path.
	row, err := h.ident.LookupTenantInvitation(h.ctx, orgCh, token)
	if err != nil {
		t.Fatalf("invite row vanished: %v", err)
	}
	if row.IsAccepted() {
		t.Errorf("solo path consumed the tenant invite token")
	}

	// Retry converges onto the SAME scope (no fork): a second
	// submission re-derives the identical scope id on the record.
	_, err = Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:       "solo@example.com",
		Audience:    AudienceIndependent,
		InviteToken: token,
		Record:      testRecordBytes("solo-scope-only-retry"),
		IPHash:      ipHash,
	})
	if !errors.Is(err, ErrEnrollmentPendingApproval) {
		t.Fatalf("solo retry = %v, want %v", err, ErrEnrollmentPendingApproval)
	}
	events = h.solo.Events()
	if len(events) != 2 {
		t.Fatalf("routing events after retry = %d, want 2 (one per submission)", len(events))
	}
	if events[1].TenantID != events[0].TenantID {
		t.Errorf("retry routed to %q, want the same scope %q (derivation forked)", events[1].TenantID, events[0].TenantID)
	}
	if got := h.ident.TotalIdentities(); got != 0 {
		t.Errorf("tenant identities after retry = %d, want 0", got)
	}
}

// TestSelfJoinVerificationPending is the TKT-050a AC3 bar: with
// PolicyVerificationHook as EnrollmentDeps.StatusHook
// (policy_verification_hook.go:26-30) the solo submission returns
// ErrEnrollmentPendingApproval with zero membership writes and a
// non-empty ReasonRegistered audit note (policy.ReasonRegistered,
// carried on MembershipInitialState.Reason). Evidence is carried as
// policy.VerificationState advanced via SubmitEvidence then
// BeginReview (policy/verification.go:68-85) against typed
// policy.EvidenceRequirement refs (policy/vertical.go:27-34). No
// persisted pending row is created and no opaque evidence reference
// column exists (the negative grep bar in AC3 pins that absence).
func TestSelfJoinVerificationPending(t *testing.T) {
	h := newEnrollHarness()
	h.deps.StatusHook = PolicyVerificationHook{}

	// Typed evidence refs: a regulated vertical demands a non-empty,
	// fully-typed requirement list (Key/Label/Expires per
	// policy/vertical.go:27-34) — never an opaque reference.
	requirements := policy.Requirements(policy.VerticalHealthcare)
	if len(requirements) == 0 {
		t.Fatalf("regulated vertical demands no evidence: typed requirement list is empty")
	}
	for _, req := range requirements {
		if req.Key == "" || req.Label == "" {
			t.Fatalf("untyped evidence requirement: %+v (Key and Label are both required)", req)
		}
	}

	// Evidence carried as VerificationState: registered →
	// evidence_submitted → pending_review. The unit under test never
	// persists this state (no pending row); the transitions prove the
	// evidence half of the bar moves on typed refs alone.
	evidence := policy.VerificationState{TenantID: uuid.New(), Status: policy.VerificationRegistered}
	var err error
	if evidence, err = policy.SubmitEvidence(evidence); err != nil {
		t.Fatalf("SubmitEvidence: %v", err)
	}
	if evidence, err = policy.BeginReview(evidence); err != nil {
		t.Fatalf("BeginReview: %v", err)
	}
	if evidence.Status != policy.VerificationPendingReview {
		t.Fatalf("evidence status = %q, want %q", evidence.Status, policy.VerificationPendingReview)
	}

	_, err = Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email:    "pendingsolo@example.com",
		Audience: AudienceIndependent,
		Record:   testRecordBytes("solo-pending"),
		IPHash:   "iph-self-join-pending",
	})
	if !errors.Is(err, ErrEnrollmentPendingApproval) {
		t.Fatalf("solo submission = %v, want %v", err, ErrEnrollmentPendingApproval)
	}

	// Zero membership writes: no identity in any channel and no
	// persisted pending row. (The anchor row itself DOES exist — it
	// is the scope-derivation input, enrollment.go:1152-1166, which
	// precedes the hook by construction; "zero writes" here is zero
	// tenant-identity/membership/pending writes.)
	if got := h.ident.TotalIdentities(); got != 0 {
		t.Errorf("tenant identities written = %d, want 0", got)
	}
	if got := h.ident.PendingCount(); got != 0 {
		t.Errorf("persisted pending rows = %d, want 0 (pending is a signal, not a row)", got)
	}

	// Non-empty ReasonRegistered note, straight from the hook — and
	// the same note is what the routing record carried.
	anchor, ok := h.dir.Find("pendingsolo@example.com")
	if !ok {
		t.Fatalf("anchor row missing: the solo path never reached the hook")
	}
	scopeID := scopeForAnchor(anchor.ID).ScopeID
	hookState, err := PolicyVerificationHook{}.InitialState(h.ctx, scopeID, RoleIndependent)
	if err != nil {
		t.Fatalf("hook InitialState: %v", err)
	}
	if hookState.Active {
		t.Errorf("hook answers Active for c.independent, want held at pending")
	}
	if hookState.Reason == "" {
		t.Fatalf("hook non-active answer carries no audit reason")
	}
	if hookState.Reason != policy.ReasonRegistered {
		t.Errorf("hook reason = %q, want policy.ReasonRegistered %q", hookState.Reason, policy.ReasonRegistered)
	}
	events := h.solo.Events()
	if len(events) != 1 {
		t.Fatalf("routing events = %d, want exactly one", len(events))
	}
	if events[0].Reason != policy.ReasonRegistered {
		t.Errorf("routing Reason = %q, want %q", events[0].Reason, policy.ReasonRegistered)
	}
}
