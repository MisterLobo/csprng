package authz

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TKT-318: pending-admin invite accept must compare the bound email
// via the blind index (email_lookup), because CLI-issued rows write
// email="" — the old plaintext EqualFold could only miss and every
// CLI-issued invite failed accept with ErrInvitationNotFound.
//
// The fixtures are CLI-shaped: email="", encrypted_email ciphertext,
// populated email_lookup tag (AC1/AC2), and the tag-less CLI shape
// (AC3). The InMemory mirror is exercised here because it shares
// the comparison rule (matchPendingInviteEmail) with the Bun store.

// countingBlindIndexer records how many times the sealer runs, so
// AC3 can pin that a tag-less row never reaches the sealer (no
// oracle into an unavailable dependency).
type countingBlindIndexer struct {
	inner *fakeBlindIndexer
	calls int
}

func (c *countingBlindIndexer) BlindIndexEmailLookup(ctx context.Context, email string) (string, error) {
	c.calls++
	return c.inner.BlindIndexEmailLookup(ctx, email)
}

// seedCLIPendingInvite registers one CLI-shaped pending row: empty
// plaintext email, sealed ciphertext, blind-index tag.
func seedCLIPendingInvite(store *InMemoryTenantIdentityStore, token, slug, email, tag string, now time.Time) {
	store.SeedPendingAdminInvite(token, PendingAdminInvite{
		TenantSlug:     slug,
		Email:          "",
		EmailLookup:    tag,
		EncryptedEmail: "ciphertext-fixture",
		Role:           RoleOrgAdmin,
		ExpiresAt:      now.Add(time.Hour),
	})
}

// TestAcceptPendingAdminInviteBlindIndex (AC1): a CLI-shaped row
// (email="", tag set) accepts via the blind-index comparison, and
// the row is destroyed.
func TestAcceptPendingAdminInviteBlindIndex(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, time.September, 27, 12, 0, 0, 0, time.UTC)
	store := NewInMemoryTenantIdentityStore()
	store.BlindIndex = &fakeBlindIndexer{}
	ch := testChannel("acme")
	anchor := uuid.New()
	email := "founder@example.com"
	token := "cli-token-" + uuid.NewString()
	seedCLIPendingInvite(store, token, "acme", email, fakeTag(email), now)

	ceremony, err := prepTenantCeremony(ch, anchor, email, testRecordBytes("founder"), "Founder")
	if err != nil {
		t.Fatalf("prep ceremony: %v", err)
	}
	ident, err := store.AcceptPendingAdminInvite(ctx, ch, token, ceremony, now)
	if err != nil {
		t.Fatalf("accept CLI-shaped invite: %v", err)
	}
	if ident.Role(0) != RoleOrgAdmin {
		t.Errorf("role = %q, want the pending row's b2.org_admin", ident.Role(0))
	}
	if got := store.PendingCount(); got != 0 {
		t.Errorf("pending rows after accept = %d, want 0 (consumed AND destroyed)", got)
	}
}

// TestAcceptPendingAdminInviteWrongEmailGenericMiss (AC2): the same
// CLI-shaped row presented with a non-bound email returns the
// generic ErrInvitationNotFound — no distinguishable variant — and
// the row survives.
func TestAcceptPendingAdminInviteWrongEmailGenericMiss(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, time.September, 27, 12, 0, 0, 0, time.UTC)
	store := NewInMemoryTenantIdentityStore()
	store.BlindIndex = &fakeBlindIndexer{}
	ch := testChannel("acme")
	anchor := uuid.New()
	email := "founder@example.com"
	token := "cli-token-" + uuid.NewString()
	seedCLIPendingInvite(store, token, "acme", email, fakeTag(email), now)

	ceremony, err := prepTenantCeremony(ch, anchor, "intruder@example.com", testRecordBytes("intruder"), "Intruder")
	if err != nil {
		t.Fatalf("prep ceremony: %v", err)
	}
	if _, err := store.AcceptPendingAdminInvite(ctx, ch, token, ceremony, now); !errors.Is(err, ErrInvitationNotFound) {
		t.Fatalf("wrong-email accept: want ErrInvitationNotFound, got %v", err)
	}
	if got := store.PendingCount(); got != 1 {
		t.Errorf("denied accept destroyed the row: pending=%d, want 1", got)
	}
}

// TestAcceptPendingAdminInviteTaglessFailsClosed (AC3): a CLI-shaped
// row with an empty email_lookup tag fails closed with the generic
// miss, and the sealer is never invoked (no oracle into an
// unavailable dependency).
func TestAcceptPendingAdminInviteTaglessFailsClosed(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, time.September, 27, 12, 0, 0, 0, time.UTC)
	store := NewInMemoryTenantIdentityStore()
	counting := &countingBlindIndexer{inner: &fakeBlindIndexer{}}
	store.BlindIndex = counting
	ch := testChannel("acme")
	anchor := uuid.New()
	email := "founder@example.com"
	token := "cli-token-" + uuid.NewString()
	seedCLIPendingInvite(store, token, "acme", email, "", now)

	ceremony, err := prepTenantCeremony(ch, anchor, email, testRecordBytes("founder"), "Founder")
	if err != nil {
		t.Fatalf("prep ceremony: %v", err)
	}
	if _, err := store.AcceptPendingAdminInvite(ctx, ch, token, ceremony, now); !errors.Is(err, ErrInvitationNotFound) {
		t.Fatalf("tag-less accept: want ErrInvitationNotFound, got %v", err)
	}
	if counting.calls != 0 {
		t.Errorf("sealer invoked %d times for a tag-less row, want 0 (fail closed without the sealer)", counting.calls)
	}
	if got := store.PendingCount(); got != 1 {
		t.Errorf("denied accept destroyed the row: pending=%d, want 1", got)
	}
}

// TestAcceptPendingAdminInviteNilIndexerFailsClosed pins the
// fail-closed half of the blind-index rule: a tagged row with no
// sealer wired returns the generic miss (never a plaintext rescue,
// never an outage error), and the row survives.
func TestAcceptPendingAdminInviteNilIndexerFailsClosed(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, time.September, 27, 12, 0, 0, 0, time.UTC)
	store := NewInMemoryTenantIdentityStore()
	// BlindIndex deliberately left nil.
	ch := testChannel("acme")
	anchor := uuid.New()
	email := "founder@example.com"
	token := "cli-token-" + uuid.NewString()
	seedCLIPendingInvite(store, token, "acme", email, fakeTag(email), now)

	ceremony, err := prepTenantCeremony(ch, anchor, email, testRecordBytes("founder"), "Founder")
	if err != nil {
		t.Fatalf("prep ceremony: %v", err)
	}
	if _, err := store.AcceptPendingAdminInvite(ctx, ch, token, ceremony, now); !errors.Is(err, ErrInvitationNotFound) {
		t.Fatalf("nil-indexer accept: want ErrInvitationNotFound, got %v", err)
	}
	if got := store.PendingCount(); got != 1 {
		t.Errorf("denied accept destroyed the row: pending=%d, want 1", got)
	}
}

// TestAcceptPendingAdminInviteLegacyPlaintextFallback pins the
// backfill decision (TKT-318 Decision log): a tag-less legacy
// provisioning-door row (plaintext email, no tag) keeps its accept
// path via the EqualFold fallback, without a sealer.
func TestAcceptPendingAdminInviteLegacyPlaintextFallback(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, time.September, 27, 12, 0, 0, 0, time.UTC)
	store := NewInMemoryTenantIdentityStore()
	// BlindIndex deliberately left nil: the fallback needs no sealer.
	ch := testChannel("acme")
	anchor := uuid.New()
	email := "founder@example.com"
	token := "legacy-token-" + uuid.NewString()
	store.SeedPendingAdminInvite(token, PendingAdminInvite{
		TenantSlug: "acme",
		Email:      email,
		Role:       RoleOrgAdmin,
		ExpiresAt:  now.Add(time.Hour),
	})

	ceremony, err := prepTenantCeremony(ch, anchor, email, testRecordBytes("founder"), "Founder")
	if err != nil {
		t.Fatalf("prep ceremony: %v", err)
	}
	ident, err := store.AcceptPendingAdminInvite(ctx, ch, token, ceremony, now)
	if err != nil {
		t.Fatalf("accept legacy tag-less invite: %v", err)
	}
	if ident.Role(0) != RoleOrgAdmin {
		t.Errorf("role = %q, want the pending row's b2.org_admin", ident.Role(0))
	}
	if got := store.PendingCount(); got != 0 {
		t.Errorf("pending rows after accept = %d, want 0 (consumed AND destroyed)", got)
	}
}
