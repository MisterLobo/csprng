package openbao

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/openbao/openbao/api/v2"
)

// fakePurposeTransitClient extends fakeLogical to support purpose-key operations
// via the TransitClient wrapper.
func newPurposeTestClient() (*TransitClient, *fakeLogical) {
	f := &fakeLogical{}
	c := newTestClient(f)
	return c, f
}

func TestRotationServiceRotateTRKWithPurposeKeys(t *testing.T) {
	f := &fakeLogical{}
	c := newTestClient(f)
	var rewrapCalled bool
	svc := NewRotationService(c, func(ctx context.Context, slug string, from, to uint32) (int, error) {
		rewrapCalled = true
		return 3, nil
	})
	if err := svc.RotateTRK(context.Background(), "acme"); err != nil {
		t.Fatalf("RotationService.RotateTRK() error = %v", err)
	}
	if !f.rotated {
		t.Error("RotateTRK did not call Transit rotate")
	}
	if !rewrapCalled {
		t.Error("RotateTRK did not call rewrapFunc")
	}
}

func TestOffboardCeremonyDualControl(t *testing.T) {
	c, f := newPurposeTestClient()

	// Escrow callback: simulates storage-layer re-wrap under recovery KEK.
	escrowCalled := false
	escrowFn := func(ctx context.Context, slug string) error {
		escrowCalled = true
		return nil
	}

	ceremony, err := NewOffboardCeremony(c, "acme", []string{"alice", "bob"})
	if err != nil {
		t.Fatalf("NewOffboardCeremony: %v", err)
	}
	if err := ceremony.Execute(context.Background(), escrowFn); err != nil {
		t.Fatalf("OffboardCeremony.Execute() error = %v", err)
	}
	if !f.destroyed {
		t.Error("OffboardCeremony did not destroy TRK")
	}
	if !escrowCalled {
		t.Error("OffboardCeremony did not call escrow function")
	}
	// Approvers recorded for audit.
	if len(ceremony.Approvers()) != 2 {
		t.Errorf("Approvers() = %v, want 2", ceremony.Approvers())
	}
}

func TestOffboardCeremonyRejectsSingleApprover(t *testing.T) {
	c, _ := newPurposeTestClient()
	if _, err := NewOffboardCeremony(c, "acme", []string{"alice"}); err == nil {
		t.Error("NewOffboardCeremony should reject single approver")
	}
}

func TestOffboardCeremonyRejectsEmptyApprover(t *testing.T) {
	c, _ := newPurposeTestClient()
	if _, err := NewOffboardCeremony(c, "acme", []string{"alice", ""}); err == nil {
		t.Error("NewOffboardCeremony should reject empty approver")
	}
}

func TestOffboardCeremonyEscrowFailurePreservesKeys(t *testing.T) {
	c, f := newPurposeTestClient()

	escrowFn := func(ctx context.Context, slug string) error {
		return fmt.Errorf("escrow failed: storage unavailable")
	}

	ceremony, err := NewOffboardCeremony(c, "acme", []string{"alice", "bob"})
	if err != nil {
		t.Fatalf("NewOffboardCeremony: %v", err)
	}
	err = ceremony.Execute(context.Background(), escrowFn)
	if err == nil {
		t.Fatal("expected escrow failure to abort ceremony")
	}
	if !strings.Contains(err.Error(), "escrow") {
		t.Errorf("error should mention escrow, got: %v", err)
	}
	// TRK must NOT be destroyed when escrow fails.
	if f.destroyed {
		t.Error("TRK destroyed despite escrow failure — ceremony is not atomic")
	}
}

// failWriteLogical injects a Write error on paths containing failOn and
// delegates everything else to the embedded fake.
type failWriteLogical struct {
	*fakeLogical
	failOn string
	err    error
}

func (f *failWriteLogical) Write(path string, data map[string]interface{}) (*api.Secret, error) {
	if strings.Contains(path, f.failOn) {
		f.calls = append(f.calls, "WRITE "+path)
		return nil, f.err
	}
	return f.fakeLogical.Write(path, data)
}

// trkVersionReadLogical serves canned TRK metadata in Read-call order
// (first Read → reads[0], second → reads[1], …). A nil entry serves a
// nil secret (key does not exist). When readErr is set with errOnRead ==
// the 1-indexed Read count, that Read fails instead.
type trkVersionReadLogical struct {
	*fakeLogical
	reads     []map[string]interface{}
	readErr   error
	errOnRead int
	n         int
}

func (f *trkVersionReadLogical) Read(path string) (*api.Secret, error) {
	f.calls = append(f.calls, "READ "+path)
	f.n++
	if f.readErr != nil && f.n == f.errOnRead {
		return nil, f.readErr
	}
	var data map[string]interface{}
	if f.n-1 < len(f.reads) {
		data = f.reads[f.n-1]
	}
	if data == nil {
		return nil, nil
	}
	return &api.Secret{Data: data}, nil
}

// newRotationTestClient builds a TransitClient around an arbitrary
// logicalClient fake (the shared newTestClient only accepts *fakeLogical).
func newRotationTestClient(logical logicalClient) *TransitClient {
	return &TransitClient{
		addr:    "https://test",
		token:   "test",
		logical: logical,
		sysMount: func(path string, input *api.MountInput) error {
			return nil
		},
		sysUnmount: func(path string) error {
			return nil
		},
	}
}

func testRotateDEKKid() Kid {
	return Kid{TenantID: "t_9f3k", OrgID: "o_7q2m", Purpose: PurposeIdentity, Version: 1}
}

func TestRotateDEKHappyPath(t *testing.T) {
	f := &fakeLogical{}
	c := newTestClient(f)
	svc := NewRotationService(c, nil)
	kid := testRotateDEKKid()
	oldPlain := []byte("0123456789abcdef0123456789abcdef")
	// Seed the stored envelope: wrap the old DEK under kid v1.
	wrappedOld, err := c.WrapDEKForPurpose("acme", kid, oldPlain)
	if err != nil {
		t.Fatalf("WrapDEKForPurpose seed: %v", err)
	}
	var gotOld, gotNew, gotWrapped []byte
	rewrapFn := func(ctx context.Context, oldDEK, newDEK, wrappedNewDEK []byte) error {
		gotOld, gotNew, gotWrapped = oldDEK, newDEK, wrappedNewDEK
		return nil
	}
	if err := svc.RotateDEK(context.Background(), "acme", kid, wrappedOld, rewrapFn); err != nil {
		t.Fatalf("RotateDEK() error = %v", err)
	}
	if string(gotOld) != string(oldPlain) {
		t.Errorf("rewrapFn oldDEK = %q, want the stored DEK", gotOld)
	}
	if len(gotNew) != 32 {
		t.Errorf("rewrapFn newDEK len = %d, want 32", len(gotNew))
	}
	if string(gotNew) == string(oldPlain) {
		t.Error("rewrapFn newDEK must differ from oldDEK")
	}
	if len(gotWrapped) == 0 {
		t.Fatal("rewrapFn wrappedNewDEK is empty")
	}
	// The wrapped new DEK must unwrap under kid at Version+1 to the new DEK.
	newKid := kid
	newKid.Version++
	plain, err := c.UnwrapDEKForPurpose("acme", newKid, gotWrapped)
	if err != nil {
		t.Fatalf("UnwrapDEKForPurpose(new kid) error = %v", err)
	}
	if string(plain) != string(gotNew) {
		t.Error("wrappedNewDEK does not unwrap to newDEK under kid v2")
	}
}

func TestRotateDEKValidationErrors(t *testing.T) {
	c := newTestClient(&fakeLogical{})
	svc := NewRotationService(c, nil)
	ok := func(ctx context.Context, oldDEK, newDEK, wrappedNewDEK []byte) error { return nil }
	tests := []struct {
		name    string
		kid     Kid
		wrapped []byte
		rewrap  func(ctx context.Context, oldDEK, newDEK, wrappedNewDEK []byte) error
		want    string
	}{
		{"invalid kid", Kid{}, []byte("wrapped:x"), ok, "invalid kid"},
		{"empty wrapped DEK", testRotateDEKKid(), nil, ok, "wrapped DEK is empty"},
		{"nil rewrap callback", testRotateDEKKid(), []byte("wrapped:x"), nil, "rewrap callback is nil"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := svc.RotateDEK(context.Background(), "acme", tt.kid, tt.wrapped, tt.rewrap)
			if err == nil {
				t.Fatal("RotateDEK() expected error, got nil")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("RotateDEK() error = %v, want substring %q", err, tt.want)
			}
		})
	}
}

func TestRotateDEKUnwrapFailure(t *testing.T) {
	f := &failWriteLogical{
		fakeLogical: &fakeLogical{},
		failOn:      "/unwrap/",
		err:         fmt.Errorf("transit unavailable"),
	}
	svc := NewRotationService(newRotationTestClient(f), nil)
	ok := func(ctx context.Context, oldDEK, newDEK, wrappedNewDEK []byte) error { return nil }
	err := svc.RotateDEK(context.Background(), "acme", testRotateDEKKid(), []byte("wrapped:abc"), ok)
	if err == nil || !strings.Contains(err.Error(), "unwrap old") {
		t.Errorf("RotateDEK() error = %v, want unwrap-old failure", err)
	}
}

func TestRotateDEKWrapNewFailure(t *testing.T) {
	f := &failWriteLogical{
		fakeLogical: &fakeLogical{},
		// "/wrap/" matches the wrap path but not "/unwrap/".
		failOn: "/wrap/",
		err:    fmt.Errorf("transit unavailable"),
	}
	c := newRotationTestClient(f)
	svc := NewRotationService(c, nil)
	kid := testRotateDEKKid()
	// Seed the stored envelope with a healthy client (same fake unwrap
	// shape), then run the ceremony on the failing client: its delegate
	// fake unwraps fine, but the wrap-new call fails.
	healthy := newTestClient(&fakeLogical{})
	wrappedOld, err := healthy.WrapDEKForPurpose("acme", kid, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("seed wrap: %v", err)
	}
	ok := func(ctx context.Context, oldDEK, newDEK, wrappedNewDEK []byte) error { return nil }
	err = svc.RotateDEK(context.Background(), "acme", kid, wrappedOld, ok)
	if err == nil || !strings.Contains(err.Error(), "wrap new") {
		t.Errorf("RotateDEK() error = %v, want wrap-new failure", err)
	}
}

func TestRotateDEKRewrapFailure(t *testing.T) {
	c := newTestClient(&fakeLogical{})
	svc := NewRotationService(c, nil)
	kid := testRotateDEKKid()
	wrappedOld, err := c.WrapDEKForPurpose("acme", kid, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("seed wrap: %v", err)
	}
	fail := func(ctx context.Context, oldDEK, newDEK, wrappedNewDEK []byte) error {
		return fmt.Errorf("storage unavailable")
	}
	err = svc.RotateDEK(context.Background(), "acme", kid, wrappedOld, fail)
	if err == nil || !strings.Contains(err.Error(), "re-encrypt") {
		t.Errorf("RotateDEK() error = %v, want re-encrypt failure", err)
	}
}

func TestRotateTRKThreadsRealVersions(t *testing.T) {
	f := &trkVersionReadLogical{
		fakeLogical: &fakeLogical{},
		reads: []map[string]interface{}{
			{"latest_version": float64(2)},
			{"latest_version": float64(3)},
		},
	}
	svc := NewRotationService(newRotationTestClient(f), func(ctx context.Context, slug string, from, to uint32) (int, error) {
		if from != 2 || to != 3 {
			t.Errorf("rewrapFunc got from=%d to=%d, want from=2 to=3", from, to)
		}
		return 5, nil
	})
	if err := svc.RotateTRK(context.Background(), "acme"); err != nil {
		t.Fatalf("RotateTRK() error = %v", err)
	}
	// The ceremony must rotate the per-purpose KEKs (previously orphaned).
	for _, purpose := range AllPurposes {
		found := false
		want := "/keys/acme-" + string(purpose) + "/rotate"
		for _, call := range f.calls {
			if strings.Contains(call, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("RotateTRK did not rotate purpose key %s, calls=%v", purpose, f.calls)
		}
	}
}

func TestRotateTRKReadBeforeFailure(t *testing.T) {
	f := &trkVersionReadLogical{
		fakeLogical: &fakeLogical{},
		readErr:     fmt.Errorf("transit unavailable"),
		errOnRead:   1,
	}
	svc := NewRotationService(newRotationTestClient(f), nil)
	err := svc.RotateTRK(context.Background(), "acme")
	if err == nil || !strings.Contains(err.Error(), "read before") {
		t.Errorf("RotateTRK() error = %v, want read-before failure", err)
	}
	if f.rotated {
		t.Error("RotateTRK must not rotate after a pre-read failure")
	}
}

func TestRotateTRKReadAfterFailure(t *testing.T) {
	f := &trkVersionReadLogical{
		fakeLogical: &fakeLogical{},
		reads: []map[string]interface{}{
			{"latest_version": float64(2)},
		},
		readErr:   fmt.Errorf("transit unavailable"),
		errOnRead: 2,
	}
	rewrapCalled := false
	svc := NewRotationService(newRotationTestClient(f), func(ctx context.Context, slug string, from, to uint32) (int, error) {
		rewrapCalled = true
		return 0, nil
	})
	err := svc.RotateTRK(context.Background(), "acme")
	if err == nil || !strings.Contains(err.Error(), "read after") {
		t.Errorf("RotateTRK() error = %v, want read-after failure", err)
	}
	if rewrapCalled {
		t.Error("RotateTRK must not re-wrap after a post-read failure")
	}
}

func TestRotateTRKPurposeRotateFailure(t *testing.T) {
	f := &failWriteLogical{
		fakeLogical: &fakeLogical{},
		failOn:      "acme-identity/rotate",
		err:         fmt.Errorf("transit unavailable"),
	}
	rewrapCalled := false
	svc := NewRotationService(newRotationTestClient(f), func(ctx context.Context, slug string, from, to uint32) (int, error) {
		rewrapCalled = true
		return 0, nil
	})
	err := svc.RotateTRK(context.Background(), "acme")
	if err == nil || !strings.Contains(err.Error(), "purpose keys") {
		t.Errorf("RotateTRK() error = %v, want purpose-keys failure", err)
	}
	if rewrapCalled {
		t.Error("RotateTRK must not re-wrap when purpose-key rotation fails")
	}
}

func TestRotateTRKRewrapFailure(t *testing.T) {
	c := newTestClient(&fakeLogical{})
	svc := NewRotationService(c, func(ctx context.Context, slug string, from, to uint32) (int, error) {
		return 0, fmt.Errorf("storage unavailable")
	})
	err := svc.RotateTRK(context.Background(), "acme")
	if err == nil || !strings.Contains(err.Error(), "re-wrap") {
		t.Errorf("RotateTRK() error = %v, want re-wrap failure", err)
	}
}
