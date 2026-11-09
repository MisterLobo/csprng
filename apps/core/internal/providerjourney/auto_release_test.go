package providerjourney

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/uptrace/bun"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// fakeAutoRelease is the hermetic AutoReleaseWriter: it records
// every release call, converges membership/provider state by the
// derived user id (mirroring the production ON CONFLICT +
// idempotent-active semantics), and consumes the pending row
// from the shared fake pending store — so "pending absent" is a
// real assertion on the store, not a recorded intention.
type fakeAutoRelease struct {
	store       *fakePendingDriver
	calls       []AutoReleaseInput
	memberships map[string]fakeAutoMembership
	providers   map[string]string
	err         error
}

type fakeAutoMembership struct {
	verificationStatus      string
	verifiedRequirementList string
}

func newFakeAutoRelease(store *fakePendingDriver) *fakeAutoRelease {
	return &fakeAutoRelease{
		store:       store,
		memberships: map[string]fakeAutoMembership{},
		providers:   map[string]string{},
	}
}

func (f *fakeAutoRelease) AutoRelease(_ context.Context, _ *bun.DB, in AutoReleaseInput) error {
	f.calls = append(f.calls, in)
	if f.err != nil {
		return f.err
	}
	uid := DeriveAutoReleaseUserID(in.TenantID, in.EmailLookup).String()
	if _, ok := f.memberships[uid]; !ok {
		f.memberships[uid] = fakeAutoMembership{
			verificationStatus:      "verified",
			verifiedRequirementList: in.RequirementSetKey,
		}
	}
	f.providers[uid] = "active"
	delete(f.store.rows, in.SubmissionKey)
	return nil
}

// fakeRedemptionStore is the in-memory authz.RedemptionTokenStore
// for the accept-seam assertion: it serves the hash the
// approval-send would have committed and consumes it once.
type fakeRedemptionStore struct {
	rows map[string]*authz.RedemptionTokenRecord
}

func (f *fakeRedemptionStore) FindTokenByHash(_ context.Context, hash string) (*authz.RedemptionTokenRecord, error) {
	rec, ok := f.rows[hash]
	if !ok {
		return nil, nil
	}
	cp := *rec
	return &cp, nil
}

func (f *fakeRedemptionStore) ConsumeToken(_ context.Context, hash string, now time.Time) error {
	rec, ok := f.rows[hash]
	if !ok {
		return errors.New("fake: unknown hash")
	}
	rec.ConsumedAt = &now
	return nil
}

// TestSubmitEvidenceTutoringAutoReleases — unregulated (empty
// tutoring) POST auto-releases inline: membership verified with
// the requirement-set key copied, provider active (the bookable
// status booking's ResolveProvider reads), pending row consumed
// (absent), approval-send invoked once before the release.
func TestSubmitEvidenceTutoringAutoReleases(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	seal := &fakeSeal{}
	reader := &fakeIndustryReader{industry: "tutoring"}
	s := evidenceSvcSealIndustry(f, v, opener, seal, reader)
	rel := newFakeAutoRelease(store)
	s.deps.AutoRelease = rel
	var sends []string
	s.deps.SendApprovalLink = func(_ context.Context, key string) (string, error) {
		sends = append(sends, key)
		return "minted-token-auto-1", nil
	}

	resp, err := s.SubmitEvidence(anonymousCtx(anonTenantA), &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: map[string]string{}})
	if err != nil {
		t.Fatalf("SubmitEvidence tutoring: %v", err)
	}
	if resp.GetSubmissionId() == "" {
		t.Fatal("response id is empty, want the consumed record id")
	}
	// The minted redemption token rides the SAME response (user
	// ruling): it is the bare token the approval-send committed
	// as a hash, valid exactly once at the accept seam.
	if got := resp.GetRedemptionToken(); got != "minted-token-auto-1" {
		t.Fatalf("redemption_token = %q, want the minted token", got)
	}
	sum := sha256.Sum256([]byte("minted-token-auto-1"))
	hash := hex.EncodeToString(sum[:])
	redeemStore := &fakeRedemptionStore{rows: map[string]*authz.RedemptionTokenRecord{
		hash: {TokenHash: hash, EmailLookup: "tag-auto-1", ExpiresAt: time.Now().Add(time.Hour)},
	}}
	prev := authz.ProviderRedemptionStore
	authz.ProviderRedemptionStore = redeemStore
	defer func() { authz.ProviderRedemptionStore = prev }()
	if err := authz.RedeemProviderSubmission(context.Background(), hash); err != nil {
		t.Fatalf("first redeem of the response token: %v", err)
	}
	if err := authz.RedeemProviderSubmission(context.Background(), hash); err == nil {
		t.Fatal("second redeem succeeded, want the token valid exactly once")
	}
	if len(rel.calls) != 1 {
		t.Fatalf("auto-release calls = %d, want exactly 1", len(rel.calls))
	}
	if len(rel.memberships) != 1 {
		t.Fatalf("memberships = %d, want exactly 1", len(rel.memberships))
	}
	for _, m := range rel.memberships {
		if m.verificationStatus != "verified" {
			t.Errorf("verification_status = %q, want verified", m.verificationStatus)
		}
		if m.verifiedRequirementList == "" {
			t.Error("verified_requirement_list is empty, want the requirement_set_key copied")
		}
	}
	if len(rel.providers) != 1 {
		t.Fatalf("providers = %d, want exactly 1", len(rel.providers))
	}
	for _, st := range rel.providers {
		if st != "active" {
			t.Errorf("provider status = %q, want active (the bookable gate reads providers.status='active')", st)
		}
	}
	if len(store.rows) != 0 {
		t.Errorf("pending rows = %d, want 0 (consumed by the release)", len(store.rows))
	}
	if len(sends) != 1 {
		t.Errorf("approval-send calls = %d, want exactly 1 (before the release)", len(sends))
	}
	if len(seal.calls) != 1 || seal.calls[0] != testEmailNormalized {
		t.Fatalf("seal calls = %v, want exactly [%q]", seal.calls, testEmailNormalized)
	}
}

// TestSubmitEvidenceGeneralStaysPending — a NON-empty set keeps
// pending_review exactly as before: the auto-release writer and
// the approval-send hook are never touched.
func TestSubmitEvidenceGeneralStaysPending(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	s := evidenceSvc(f, v, opener)
	rel := newFakeAutoRelease(store)
	s.deps.AutoRelease = rel
	sends := 0
	s.deps.SendApprovalLink = func(_ context.Context, _ string) (string, error) { sends++; return "should-not-be-used", nil }

	genResp, err := s.SubmitEvidence(anonymousCtx(anonTenantA), &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: validBundle()})
	if err != nil {
		t.Fatalf("SubmitEvidence general: %v", err)
	}
	// General path response unchanged: no token field populated.
	if tok := genResp.GetRedemptionToken(); tok != "" {
		t.Errorf("redemption_token = %q, want empty on the pending_review path", tok)
	}
	if len(rel.calls) != 0 {
		t.Errorf("auto-release calls = %d, want 0 on a non-empty set", len(rel.calls))
	}
	if sends != 0 {
		t.Errorf("approval-send calls = %d, want 0 on a non-empty set", sends)
	}
	if len(store.rows) != 1 {
		t.Fatalf("pending rows = %d, want 1 (pending_review as before)", len(store.rows))
	}
	for _, rec := range store.rows {
		if rec.status != "pending_review" {
			t.Errorf("pending status = %q, want pending_review", rec.status)
		}
	}
}

// TestSubmitEvidenceAutoDuplicateIdempotent — a keyed duplicate
// on the auto path converges: no double membership, no double
// provider, pending still absent.
func TestSubmitEvidenceAutoDuplicateIdempotent(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	s := evidenceSvcSealIndustry(f, v, opener, &fakeSeal{}, &fakeIndustryReader{industry: "tutoring"})
	rel := newFakeAutoRelease(store)
	s.deps.AutoRelease = rel

	ctx := anonymousCtx(anonTenantA, "x-idempotency-key", "key-auto-1")
	if _, err := s.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: map[string]string{}}); err != nil {
		t.Fatalf("first SubmitEvidence: %v", err)
	}
	if _, err := s.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: map[string]string{}}); err != nil {
		t.Fatalf("second SubmitEvidence: %v", err)
	}
	if len(rel.memberships) != 1 {
		t.Errorf("memberships = %d, want exactly 1 (duplicate must not double-mint)", len(rel.memberships))
	}
	if len(rel.providers) != 1 {
		t.Errorf("providers = %d, want exactly 1 (duplicate must not double-mint)", len(rel.providers))
	}
	if len(store.rows) != 0 {
		t.Errorf("pending rows = %d, want 0 after both releases", len(store.rows))
	}
}

// TestSubmitEvidenceAutoNilWriterFailsClosed — an unwired
// auto-release writer fails the empty-set path UNAVAILABLE
// before any pending insert: no lingering pending_review row.
func TestSubmitEvidenceAutoNilWriterFailsClosed(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	s := evidenceSvcSealIndustry(f, v, opener, &fakeSeal{}, &fakeIndustryReader{industry: "tutoring"})
	// s.deps.AutoRelease stays nil.

	_, err := s.SubmitEvidence(anonymousCtx(anonTenantA), &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: map[string]string{}})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("nil-writer code = %v, want Unavailable", status.Code(err))
	}
	if store.inserts != 0 {
		t.Errorf("inserts = %d, want zero writes with nil AutoRelease", store.inserts)
	}
}

// TestSubmitEvidenceAutoSendFailureLeavesPending — an
// approval-send failure fails closed before the release: no
// grant, pending row intact and reviewable.
func TestSubmitEvidenceAutoSendFailureLeavesPending(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	store, opener, _ := newFakePending(t)
	s := evidenceSvcSealIndustry(f, v, opener, &fakeSeal{}, &fakeIndustryReader{industry: "tutoring"})
	rel := newFakeAutoRelease(store)
	s.deps.AutoRelease = rel
	s.deps.SendApprovalLink = func(_ context.Context, _ string) (string, error) {
		return "", errors.New("fake: smtp down")
	}

	_, err := s.SubmitEvidence(anonymousCtx(anonTenantA), &providerv1.SubmitEvidenceRequest{Email: testEmail, Evidence: map[string]string{}})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("send-failure code = %v, want Unavailable", status.Code(err))
	}
	if len(rel.calls) != 0 {
		t.Errorf("auto-release calls = %d, want 0 after a send failure", len(rel.calls))
	}
	if len(store.rows) != 1 {
		t.Fatalf("pending rows = %d, want 1 (survives a send failure)", len(store.rows))
	}
	for _, rec := range store.rows {
		if rec.status != "pending_review" {
			t.Errorf("pending status = %q, want pending_review", rec.status)
		}
	}
	if len(rel.memberships) != 0 || len(rel.providers) != 0 {
		t.Errorf("memberships=%d providers=%d, want zero grants after a send failure", len(rel.memberships), len(rel.providers))
	}
}

// TestDeriveAutoReleaseUserIDDeterministic — same (tenant, tag)
// derives the same user id (duplicate convergence); a different
// tag derives a different one (distinct providers).
func TestDeriveAutoReleaseUserIDDeterministic(t *testing.T) {
	a := DeriveAutoReleaseUserID(anonTenantA, "hmac-tag")
	b := DeriveAutoReleaseUserID(anonTenantA, "hmac-tag")
	c := DeriveAutoReleaseUserID(anonTenantA, "other-tag")
	if a != b {
		t.Errorf("same inputs derived %s and %s, want identical", a, b)
	}
	if a == c {
		t.Errorf("different tags derived the same id %s, want distinct", a)
	}
}
