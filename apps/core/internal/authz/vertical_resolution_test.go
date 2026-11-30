package authz

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/policy"
)

// fakeIndustryReader is the industryReader test double: one tenancy's
// stored industry, verbatim.
type fakeIndustryReader struct {
	industry string
	err      error
}

func (f fakeIndustryReader) IndustryForTenant(uuid.UUID) (string, error) {
	return f.industry, f.err
}

func genericProofKeys() []string {
	return []string{"business_registration", "registering_authority", "registered_practitioner_name"}
}

func requirementKeys(rs policy.RequirementSet) []string {
	keys := make([]string, 0, len(rs.Requirements))
	for _, r := range rs.Requirements {
		keys = append(keys, r.Key)
	}
	return keys
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestResolveVerticalUnmappableResolvesGenericProof is the AC2
// resolution bar: an unmappable stored value yields the GENERIC PROOF
// set — exactly the three generic-proof keys — NOT the licence triple
// and NOT the empty list, and ReleaseDecision refuses.
func TestResolveVerticalUnmappableResolvesGenericProof(t *testing.T) {
	engine := policy.NewEngine()
	v, rs, err := ResolveVerticalForTenancy(uuid.New(), engine, fakeIndustryReader{industry: "astrology"})
	if err != nil {
		t.Fatalf("unmappable value must floor, not refuse: %v", err)
	}
	if got := requirementKeys(rs); !equalStrings(got, genericProofKeys()) {
		t.Fatalf("unmappable must yield the generic-proof set, got %v (vertical %q)", got, v)
	}
	released, _ := policy.ReleaseDecision(policy.ReleaseInput{Attached: true, Requirements: rs})
	if released {
		t.Fatal("generic-proof set must not release")
	}
}

// TestResolveVerticalRecognisedResolvesItsOwnSet covers the recognised
// branch: healthcare resolves the licence triple through the engine.
func TestResolveVerticalRecognisedResolvesItsOwnSet(t *testing.T) {
	engine := policy.NewEngine()
	v, rs, err := ResolveVerticalForTenancy(uuid.New(), engine, fakeIndustryReader{industry: "healthcare"})
	if err != nil {
		t.Fatalf("recognised value: %v", err)
	}
	if v != policy.VerticalHealthcare {
		t.Fatalf("want healthcare, got %q", v)
	}
	want := []string{"license_number", "certification_body", "license_expiry"}
	if got := requirementKeys(rs); !equalStrings(got, want) {
		t.Fatalf("healthcare must yield the licence triple, got %v", got)
	}
}

// TestResolveVerticalEmptyRefuses covers the fail-closed branch: an
// empty declared value is INVALID — no resolved set, no release.
func TestResolveVerticalEmptyRefuses(t *testing.T) {
	engine := policy.NewEngine()
	if _, _, err := ResolveVerticalForTenancy(uuid.New(), engine, fakeIndustryReader{industry: ""}); !errors.Is(err, ErrVerticalUnresolvable) {
		t.Fatalf("empty industry must refuse with ErrVerticalUnresolvable, got %v", err)
	}
	if _, _, err := ResolveVerticalForTenancy(uuid.New(), engine, fakeIndustryReader{err: errors.New("db down")}); !errors.Is(err, ErrVerticalUnresolvable) {
		t.Fatalf("lookup failure must refuse with ErrVerticalUnresolvable, got %v", err)
	}
}

// recordingVerticalHook records the requirement set it was consulted
// with and answers from policy.ReleaseDecision.
type recordingVerticalHook struct {
	called   int
	lastRS   policy.RequirementSet
	lastRole Role
}

func (h *recordingVerticalHook) InitialState(_ context.Context, _ uuid.UUID, _ Role) (MembershipInitialState, error) {
	return MembershipInitialState{Active: true, Reason: "active"}, nil
}

func (h *recordingVerticalHook) InitialStateForRequirementSet(_ context.Context, _ uuid.UUID, role Role, rs policy.RequirementSet) (MembershipInitialState, error) {
	h.called++
	h.lastRS = rs
	h.lastRole = role
	released, reason := policy.ReleaseDecision(policy.ReleaseInput{Attached: true, Requirements: rs})
	return MembershipInitialState{Active: released, Reason: reason, Vertical: rs.Vertical}, nil
}

// TestVerticalAwareOrgPathConsultsTheSeamBeforeTheGrant is the AC2
// org-path bar (ADR-038 D6d): with Policy wired and a vertical-aware
// hook, a REGULATED tenancy's org enrollment consults the seam with
// the tenancy's resolved set BEFORE any grant is written — the
// non-active answer refuses with ErrEnrollmentPendingApproval and no
// identity materializes.
func TestVerticalAwareOrgPathConsultsTheSeamBeforeTheGrant(t *testing.T) {
	h := newEnrollHarness()
	tid, ch := h.seedTenant("acme")
	h.tenants.SeedIndustry(tid, "healthcare")
	token := h.seedTenantInvite(ch, RoleProvider, "prov@example.com", time.Hour)

	hook := &recordingVerticalHook{}
	h.deps.StatusHook = hook
	h.deps.Policy = policy.NewEngine()

	_, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "prov@example.com", Audience: AudienceOrgProvider, AppSlug: "acme",
		InviteToken: token, Record: testRecordBytes("org-regulated"),
	})
	if !errors.Is(err, ErrEnrollmentPendingApproval) {
		t.Fatalf("regulated org path must pend, got %v", err)
	}
	if hook.called == 0 {
		t.Fatal("org path must consult the vertical-aware seam")
	}
	if hook.lastRS.Vertical != policy.VerticalHealthcare {
		t.Fatalf("seam must resolve the tenancy's vertical, got %q", hook.lastRS.Vertical)
	}
	if hook.lastRole != RoleProvider {
		t.Fatalf("seam consult role must be RoleProvider, got %q", hook.lastRole)
	}
	if got := h.ident.IdentityCount(ch); got != 0 {
		t.Fatalf("no grant may be written without the consultation, identities=%d", got)
	}
}

// TestEnrollmentWithoutPolicyDepIsUnchanged is the AC5 default bar: a
// ceremony with EnrollmentDeps.Policy == nil behaves exactly as
// before — active consumer, active org-provider, pending independent
// under PolicyVerificationHook.
func TestEnrollmentWithoutPolicyDepIsUnchanged(t *testing.T) {
	h := newEnrollHarness()
	h.deps.StatusHook = PolicyVerificationHook{}
	h.deps.Policy = nil

	_, ch := h.seedTenant("acme")
	// Consumer: active.
	if _, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "cons@example.com", Audience: AudienceConsumer, AppSlug: "acme",
		Record: testRecordBytes("consumer-default"),
	}); err != nil {
		t.Fatalf("consumer with nil Policy must enroll: %v", err)
	}
	// Org-provider: active (no vertical branch without Policy).
	token := h.seedTenantInvite(ch, RoleProvider, "org@example.com", time.Hour)
	if _, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "org@example.com", Audience: AudienceOrgProvider, AppSlug: "acme",
		InviteToken: token, Record: testRecordBytes("org-default"),
	}); err != nil {
		t.Fatalf("org-provider with nil Policy must enroll: %v", err)
	}
	// Independent: pending under PolicyVerificationHook.
	if _, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "ind@example.com", Audience: AudienceIndependent,
		Record: testRecordBytes("ind-default"),
	}); !errors.Is(err, ErrEnrollmentPendingApproval) {
		t.Fatalf("independent under PolicyVerificationHook must pend, got %v", err)
	}
}

// TestSoloRoutingEventCarriesVerticalAndRequirements is the AC6 bar:
// the solo-path record carries the resolved vertical, the effective
// requirement keys, and the release reason.
func TestSoloRoutingEventCarriesVerticalAndRequirements(t *testing.T) {
	h := newEnrollHarness()
	h.deps.StatusHook = PolicyVerificationHook{}
	h.deps.Policy = policy.NewEngine()

	// Pre-anchor the user so the independent scope id is derivable,
	// then seed the scope's industry (the attach context).
	u, _, err := h.dir.GetOrCreateUser(h.ctx, "solo@example.com")
	if err != nil {
		t.Fatalf("pre-anchor: %v", err)
	}
	h.tenants.SeedIndustry(scopeForAnchor(u.ID).ScopeID, "healthcare")

	_, err = Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "solo@example.com", Audience: AudienceIndependent,
		Record: testRecordBytes("solo-vertical"),
	})
	if !errors.Is(err, ErrEnrollmentPendingApproval) {
		t.Fatalf("regulated independent must pend, got %v", err)
	}
	events := h.solo.Events()
	if len(events) != 1 {
		t.Fatalf("exactly one routing record per submission, got %d", len(events))
	}
	ev := events[0]
	if ev.Vertical != string(policy.VerticalHealthcare) {
		t.Fatalf("event vertical must be the resolved vertical, got %q", ev.Vertical)
	}
	want := []string{"license_number", "certification_body", "license_expiry"}
	if !equalStrings(ev.RequirementKeys, want) {
		t.Fatalf("event requirement keys = %v, want %v", ev.RequirementKeys, want)
	}
	if ev.ReleaseReason != policy.ReasonRegistered {
		t.Fatalf("event release reason must be the pending note, got %q", ev.ReleaseReason)
	}
}

// TestOrgPathReleaseWritesPerProviderRecord is AC6b Branch A: the org
// path's release writes a per-provider record naming the requirement
// and the release.
func TestOrgPathReleaseWritesPerProviderRecord(t *testing.T) {
	h := newEnrollHarness()
	tid, ch := h.seedTenant("acme")
	h.tenants.SeedIndustry(tid, "tutoring") // empty list → releases
	token := h.seedTenantInvite(ch, RoleProvider, "rel@example.com", time.Hour)
	h.deps.StatusHook = PolicyVerificationHook{}
	h.deps.Policy = policy.NewEngine()

	if _, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "rel@example.com", Audience: AudienceOrgProvider, AppSlug: "acme",
		InviteToken: token, Record: testRecordBytes("org-release"),
	}); err != nil {
		t.Fatalf("unregulated org path must enroll: %v", err)
	}
	events := h.solo.Events()
	if len(events) != 1 {
		t.Fatalf("release must write exactly one per-provider record, got %d", len(events))
	}
	ev := events[0]
	if ev.Action != OrgReleaseAction {
		t.Fatalf("action = %q, want %q", ev.Action, OrgReleaseAction)
	}
	if ev.Vertical != string(policy.VerticalTutoring) {
		t.Fatalf("record vertical = %q, want tutoring", ev.Vertical)
	}
	if ev.ReleaseReason != policy.ReleaseReasonAutoReleaseUnregulated {
		t.Fatalf("record release reason = %q, want %q", ev.ReleaseReason, policy.ReleaseReasonAutoReleaseUnregulated)
	}
}

// TestOrgPathProducesNoReleaseWithoutTheRecord is AC6b Branch B (the
// interim fail-closed rule): while the per-provider release record
// sink is absent, the org path produces NO release at all.
func TestOrgPathProducesNoReleaseWithoutTheRecord(t *testing.T) {
	h := newEnrollHarness()
	tid, ch := h.seedTenant("acme")
	h.tenants.SeedIndustry(tid, "tutoring") // would release
	token := h.seedTenantInvite(ch, RoleProvider, "norel@example.com", time.Hour)
	h.deps.StatusHook = PolicyVerificationHook{}
	h.deps.Policy = policy.NewEngine()
	h.deps.SoloAudit = nil // no per-provider release record exists

	_, err := Enroll(h.ctx, h.deps, EnrollmentRequest{
		Email: "norel@example.com", Audience: AudienceOrgProvider, AppSlug: "acme",
		InviteToken: token, Record: testRecordBytes("org-no-record"),
	})
	if err == nil {
		t.Fatal("org path without the release-record sink must not release")
	}
	if got := h.ident.IdentityCount(ch); got != 0 {
		t.Fatalf("no grant may be written without the record, identities=%d", got)
	}
}

// TestRevokedMembershipVerificationStateIsVoid is the AC6c void bar:
// the revocation writer voids the verification state (NULL status,
// cleared fields) — the rendered SQL must carry the void shape.
func TestRevokedMembershipVerificationStateIsVoid(t *testing.T) {
	got := strings.ToLower(revokeTenantMembershipSQL)
	for _, want := range []string{
		"update memberships",
		"revoked_at = now()",
		"verification_status = null",
		"verified_at = null",
		"verification_expires_at = null",
		"verified_by = null",
		"verified_requirement_list = null",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("revocation SQL missing %q — got:\n%s", want, revokeTenantMembershipSQL)
		}
	}
}

// TestRegrantStartsAtRegistered is the AC6c re-grant bar: the re-grant
// INSERT ... ON CONFLICT arm resets verification_status to
// 'registered' and clears the verified fields — never 'verified'.
func TestRegrantStartsAtRegistered(t *testing.T) {
	got := strings.ToLower(insertTenantMembershipSQL)
	for _, want := range []string{
		"on conflict (user_id, role) do update",
		"verification_status = 'registered'",
		"verified_at = null",
		"verified_by = null",
		"verified_requirement_list = null",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("re-grant SQL missing %q — got:\n%s", want, insertTenantMembershipSQL)
		}
	}
	if strings.Contains(got, "verification_status = 'verified'") {
		t.Errorf("re-grant must never restore 'verified' — got:\n%s", insertTenantMembershipSQL)
	}
}

// TestRevocationWritesProvidersStatusInactive is the AC6c inactive
// bar: the revocation writer writes providers.status = 'inactive'
// through the providers.user_id linkage, keeping the D6g gate closed.
func TestRevocationWritesProvidersStatusInactive(t *testing.T) {
	got := strings.ToLower(revokeTenantProviderSQL)
	for _, want := range []string{
		"update providers",
		"status = 'inactive'",
		"where user_id = ?",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("provider-deactivate SQL missing %q — got:\n%s", want, revokeTenantProviderSQL)
		}
	}
}

// TestProviderStatusIsWrittenOnlyByTheRelease is the AC9 only-writer
// bar: no production source outside the release decision writes
// providers.status = 'active' — a source scan over the touched
// packages must find exactly the released vocabulary: the release
// edge's own vocabulary (policy.ProviderStatusActive is a constant,
// not a write), and the seed fixture (whose override voids its
// exemption — see TestOverriddenSeedProvidersCarryNoTenantScopedVerificationRow).
// The enrollment party-row creation writes 'registered'.
func TestProviderStatusIsWrittenOnlyByTheRelease(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	thisDir := filepath.Dir(thisFile)
	pkgRoot := filepath.Join(thisDir, "..") // internal/
	writers := []string{}
	err := filepath.WalkDir(pkgRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		content, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		// A provider-status WRITE of 'active': an INSERT/UPDATE into
		// providers carrying the active literal.
		lower := strings.ToLower(string(content))
		if !strings.Contains(lower, "providers") {
			return nil
		}
		for _, line := range strings.Split(lower, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.Contains(trimmed, "providers") && (strings.Contains(trimmed, "'active'") || strings.Contains(trimmed, "\"active\"")) {
				if strings.Contains(trimmed, "insert") || strings.Contains(trimmed, "update") || strings.Contains(trimmed, "values") || strings.Contains(trimmed, "set status") {
					rel, _ := filepath.Rel(pkgRoot, path)
					writers = append(writers, rel+": "+trimmed)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	for _, w := range writers {
		// The seed fixture is the bounded exemption (its own guards
		// refuse production; the override voids the exemption).
		if strings.HasPrefix(w, "seed/") {
			continue
		}
		t.Errorf("provider 'active' write outside the release decision: %s", w)
	}
	// The party-row creation writes 'registered' (D6g).
	if !strings.Contains(strings.ToLower(insertProviderPartyRowSQL), "'registered'") {
		t.Errorf("party-row creation must write 'registered', got:\n%s", insertProviderPartyRowSQL)
	}
	if strings.Contains(insertProviderPartyRowSQL, "'active'") {
		t.Errorf("party-row creation must not write 'active', got:\n%s", insertProviderPartyRowSQL)
	}
}
