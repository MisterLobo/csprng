package authz

// TKT-141 S3b (TKT-192 slice 1) pins: the channel-scoped verifier read
// + the `public.opaque_records` demotion.
//
// WHAT THIS FILE PROVES (serve-shape, not call-counting — the
// counting-fake never-touch negatives are S3c-part-2's, TKT-193):
//
//   - AC-169: a channeled request is served from its own tenant's
//     `ident` (fresh-ceremony bytes), and the shared table cannot be
//     authoritative on that path — proven by seeding the shared store
//     with CONFLICTING bytes for the same sub (a dual-authority decoy
//     the read must not serve), and by serving through a nil and a
//     failing shared store (both impossible if the shared table were
//     consulted for the outcome).
//   - AC-170: fresh ceremonies only — a ported/re-wrapped row (shared
//     bytes planted in tenant `ident` with no ceremony-minted grant)
//     and a revoked identity are REFUSED; no migration in this slice
//     inserts into any tenant `ident` (containment: this diff touches
//     no migration — see the diff file list).
//   - AC-172 (records.go arm): a non-B1 subject resolving to a
//     tenant-bound shared row is served found=false; the B1 nil-tenant
//     positive control is re-pinned intact (here for the channel-less
//     OFF arm; the ON-arm control lives in pii_test.go).
//   - The channeled path fails CLOSED (Unavailable) without the
//     TenantVerifierReader capability — never a fallback.
//
// All channeled assertions are by CONSTRUCTED requests
// (WithTenantChannel): no client populates the wire field yet
// (TKT-191 follow-ups 1–2), and production enablement is a separate
// acceptance (TKT-141:137).

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// Compile-time conformance: both repositories carry the S3b
// channel-scoped verifier-read capability (the stores assert theirs
// at their definitions; the F12 structural gate in
// tenant_identity_bun_test.go owns the negative — the tenant store
// must NOT implement the shared seams).
var (
	_ TenantVerifierReader = (*InMemoryMembershipRepository)(nil)
	_ TenantVerifierReader = (*BunMembershipRepository)(nil)
)

// enrollFreshCeremony runs one fresh per-tenant ceremony (the ONLY
// tenant-`ident` writer this slice recognises) and returns the
// tenant-local login identifier plus the verifier bytes.
func enrollFreshCeremony(t *testing.T, h *enrollHarness, ch TenantChannel, tag string) (string, []byte) {
	t.Helper()
	loginID, err := NewTenantLoginID()
	if err != nil {
		t.Fatalf("NewTenantLoginID: %v", err)
	}
	record := testRecordBytes(tag)
	if _, _, err := h.ident.EnsureIdentity(h.ctx, TenantEnrollment{
		Channel:    ch,
		UserID:     uuid.New(),
		LoginID:    loginID,
		Role:       RoleConsumer,
		Record:     record,
		BoundEmail: "ceremony@example.com",
	}); err != nil {
		t.Fatalf("EnsureIdentity: %v", err)
	}
	return loginID, record
}

// requireDummyShape asserts the indistinguishable miss: found=false,
// no bytes, no tenant, not B1, RecordNotFound outcome.
func requireDummyShape(t *testing.T, name string, res *RecordResolution) {
	t.Helper()
	if res.Found || res.Outcome != RecordNotFound || res.IsB1 || res.Tenant != "" || len(res.Record) != 0 {
		t.Errorf("%s: want dummy shape (false/not-found/empty), got Found=%v Outcome=%q IsB1=%v Tenant=%q bytes=%d",
			name, res.Found, res.Outcome, res.IsB1, res.Tenant, len(res.Record))
	}
}

func TestChanneledReadServesTenantIdent(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	loginID, record := enrollFreshCeremony(t, h, ch, "channeled-serve")

	// Dual-authority decoy: the shared table holds DIFFERENT bytes for
	// the SAME sub. If the channeled read consulted the shared table
	// for its outcome, it could not serve the tenant bytes below.
	decoyTenant := uuid.New()
	if err := h.store.PutRecord(h.ctx, OpaqueRecord{
		Sub: loginID, TenantID: &decoyTenant, Record: []byte("shared-table-decoy-bytes"),
	}); err != nil {
		t.Fatalf("PutRecord decoy: %v", err)
	}

	cctx := h.channelCtx(ch)
	res, err := ResolveRecord(cctx, loginID, h.store, h.repo)
	if err != nil {
		t.Fatalf("ResolveRecord channeled: %v", err)
	}
	if !res.Found || res.Outcome != RecordFound {
		t.Fatalf("channeled read not servable: Found=%v Outcome=%q", res.Found, res.Outcome)
	}
	if string(res.Record) != string(record) {
		t.Errorf("channeled read served %q, want the tenant-ident bytes %q", res.Record, record)
	}
	if res.Tenant != ch.TenantID.String() {
		t.Errorf("Tenant=%q, want the channel tenant %q", res.Tenant, ch.TenantID)
	}
	if res.IsB1 {
		t.Errorf("IsB1=true on the channel path (B1 carries no channel)")
	}

	t.Run("nil shared store still serves", func(t *testing.T) {
		// The channel branch never references the shared store — it is
		// not even required non-nil.
		res, err := ResolveRecord(cctx, loginID, nil, h.repo)
		if err != nil {
			t.Fatalf("ResolveRecord channeled with nil store: %v", err)
		}
		if !res.Found || string(res.Record) != string(record) {
			t.Errorf("nil-store channeled read: Found=%v bytes=%q, want tenant bytes", res.Found, res.Record)
		}
	})

	t.Run("failing shared store still serves", func(t *testing.T) {
		// An outage in the shared table cannot move the channeled
		// outcome: the branch never touches it, so its error cannot
		// surface here (serve-shape proof, not a call count).
		failing := &failingRecordStore{err: errors.New("shared outage")}
		res, err := ResolveRecord(cctx, loginID, failing, h.repo)
		if err != nil {
			t.Fatalf("ResolveRecord channeled with failing store: %v", err)
		}
		if !res.Found || string(res.Record) != string(record) {
			t.Errorf("failing-store channeled read: Found=%v bytes=%q, want tenant bytes", res.Found, res.Record)
		}
	})
}

func TestChanneledReadMissIndistinguishable(t *testing.T) {
	h := newEnrollHarness()
	_, chA := h.seedTenant("acme")
	_, chB := h.seedTenant("globex")
	loginB, _ := enrollFreshCeremony(t, h, chB, "other-tenant")

	cases := []struct {
		name  string
		ctx   context.Context
		login string
	}{
		{"unknown identifier in channel", h.channelCtx(chA), "no-such-login-id"},
		{"other tenant's identifier at this door", h.channelCtx(chA), loginB},
		{"email-shaped sub on the channel path", h.channelCtx(chA), "someone@example.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := ResolveRecord(tc.ctx, tc.login, h.store, h.repo)
			if err != nil {
				t.Fatalf("ResolveRecord: error must collapse to found=false, got %v", err)
			}
			requireDummyShape(t, tc.name, res)
		})
	}
}

func TestChanneledReadRefusesPortedFixture(t *testing.T) {
	// AC-170 negative pin: a verifier row that did NOT arrive by a
	// fresh ceremony — shared-table bytes planted in tenant `ident`
	// with no ceremony-minted grant (the port/re-wrap shape
	// ADR-025:67 forbids, and the orphan shape TKT-101 refuses) — is
	// REFUSED even though the bytes exist in the channel's bucket.
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")

	sharedBytes := []byte("shared-table-verifier-bytes")
	otherTenant := uuid.New()
	if err := h.store.PutRecord(h.ctx, OpaqueRecord{
		Sub: "ported-sub", TenantID: &otherTenant, Record: sharedBytes,
	}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}

	t.Run("ported bytes with no grant refused", func(t *testing.T) {
		portedID := uuid.New()
		h.ident.SeedIdentity(ch, "ported-login-id", portedID, append([]byte(nil), sharedBytes...))
		res, err := ResolveRecord(h.channelCtx(ch), "ported-login-id", h.store, h.repo)
		if err != nil {
			t.Fatalf("ResolveRecord: %v", err)
		}
		requireDummyShape(t, "ported fixture", res)
	})

	t.Run("revoked identity stays unservable", func(t *testing.T) {
		loginID, _ := enrollFreshCeremony(t, h, ch, "revoked")
		ident, err := h.ident.LookupIdentity(h.ctx, ch, loginID)
		if err != nil {
			t.Fatalf("LookupIdentity: %v", err)
		}
		if err := h.ident.RevokeRoleForTest(ch, ident.UserID, RoleConsumer); err != nil {
			t.Fatalf("RevokeRoleForTest: %v", err)
		}
		res, err := ResolveRecord(h.channelCtx(ch), loginID, h.store, h.repo)
		if err != nil {
			t.Fatalf("ResolveRecord: %v", err)
		}
		requireDummyShape(t, "revoked identity", res)
	})
}

func TestChanneledReadFailsClosedWithoutCapability(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	loginID, _ := enrollFreshCeremony(t, h, ch, "no-capability")
	cctx := h.channelCtx(ch)

	t.Run("repository without tenant delegate", func(t *testing.T) {
		bare := NewInMemoryMembershipRepository()
		if _, err := ResolveRecord(cctx, loginID, h.store, bare); !errors.Is(err, ErrRecordStoreUnavailable) {
			t.Errorf("want ErrRecordStoreUnavailable, got %v", err)
		}
	})
	t.Run("nil repository", func(t *testing.T) {
		if _, err := ResolveRecord(cctx, loginID, h.store, nil); !errors.Is(err, ErrRecordStoreUnavailable) {
			t.Errorf("want ErrRecordStoreUnavailable, got %v", err)
		}
	})
}

func TestResolveRecordDemotedNonB1TenantMatchedDummy(t *testing.T) {
	// AC-172, records.go arm (switch OFF): demotion serve-shape. A
	// non-B1 subject resolving to a TENANT-MATCHED shared row is
	// served found=false indistinguishably — no bytes, IsB1=false —
	// because `public.opaque_records` serves operator/B1 verifiers
	// only. (This re-points the pre-demotion TestResolveRecordFound:
	// the tenant-matched serve it pinned was the demoted behavior.)
	store, repo, sub, _, _ := seedRecordRepo(t)
	res, err := ResolveRecord(context.Background(), sub, store, repo)
	if err != nil {
		t.Fatalf("ResolveRecord: %v", err)
	}
	requireDummyShape(t, "demoted tenant-matched row", res)
}
