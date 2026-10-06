package s5campaign

// TKT-218b QA residual N3, closed from this lane: the HMAC branch.
//
// QA's finding was that resolveAnchorByEmail's HMAC branch and the
// delegated SetEmailLookup / SetEncryptedEmail fill seams are exercised
// by NO test, because the rehearsal wires no BlindIndexer while the
// PRODUCTION enrollment wiring blind-indexes
// (internal/server/enrollment_wiring.go:211). A campaign run only
// against a nil-indexer directory would therefore take the untested
// branch on every real deployment — and it is the branch that decides
// WHICH anchor row a person resolves to.
//
// This test wires a real authz.BlindIndexer (an actual HMAC-SHA256, not
// a stub that returns a constant) and runs the campaign against a
// fixture whose anchor rows carry DERIVED tags rather than plaintext
// addresses. Two things are proven:
//
//  1. THE BRANCH IS TAKEN. The procedure resolves the anchor through the
//     HMAC tag, so the split binds identity and retires grants against
//     the row the tag names — and the campaign's census reads zero only
//     because the ceremony and the retirement agreed on one derivation.
//     Anti-vacuity first: the fixture really does store tags, so a
//     plaintext-shaped fixture could not have exercised the branch.
//  2. THE BRANCH FAILS CLOSED ON A TAG MISMATCH. When the indexer hands
//     the procedure a derivation the fixture did not store, the binding
//     refuses and NOTHING is released. That is the property the branch
//     has to carry — a wrong key must not resolve a wrong human — and it
//     is the reason the branch is worth testing at all.
//
// The residual half of N3 — the delegated email_lookup / encrypted_email
// FILL seams — is reported rather than closed here: they are reachable
// only when the ceremony's own EnrollmentDeps carries a BlindIndexer or
// Encryptor, and the procedure deliberately constructs a minimal one, so
// no caller outside internal/s5split can reach them. See the ticket's
// Decision log.

import (
	"context"
	"errors"
	"testing"

	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
)

// wrongKeyIndexer is a real HMAC under the WRONG key. It exists to prove
// the branch fails closed rather than silently resolving somebody else.
type wrongKeyIndexer struct{}

func (wrongKeyIndexer) BlindIndexEmailLookup(ctx context.Context, email string) (string, error) {
	return newHMACBlindIndexer().BlindIndexEmailLookup(ctx, "wrong-key-prefix:"+email)
}

// anchorRowIsTagged reports whether the anchor row for an email is stored
// under a DERIVED tag rather than the folded address.
func anchorRowIsTagged(t *testing.T, ctx context.Context, db *bun.DB, email, tag string) bool {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.users WHERE email_lookup = ?`, tag).Scan(&n); err != nil {
		t.Fatalf("probe anchor row for tag: %v", err)
	}
	if n != 1 {
		return false
	}
	var plain int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.users WHERE email_lookup = ?`, authz.NormalizeEmail(email)).Scan(&plain); err != nil {
		t.Fatalf("probe anchor row for folded address: %v", err)
	}
	return plain == 0
}

func TestS5CampaignBlindIndexerBranch(t *testing.T) {
	ctx := context.Background()
	rawDSN := venueDSN(t)
	platform := openBun(t, chainDSN(t, rawDSN))
	assertVenuePosture(t, ctx, platform)
	ensureChainApplied(t, ctx, platform)

	kp, err := audit.GenerateKeypair()
	if err != nil {
		t.Fatalf("generate audit keypair: %v", err)
	}
	opener := func(schema string) (*bun.DB, error) {
		h, err := newSchemaDB(rawDSN, schema)
		if err != nil {
			return nil, err
		}
		t.Cleanup(func() { _ = h.Close() })
		return h, err
	}

	index := newHMACBlindIndexer()

	// --- 1. THE BRANCH IS TAKEN ----------------------------------------
	t.Run("a real blind indexer drives the anchor resolution", func(t *testing.T) {
		seedCampaign(t, ctx, platform, index)
		defer func() {
			wipeCampaign(t, context.Background(), platform)
			assertZeroCampaignResidue(t, context.Background(), platform)
		}()
		// Anti-vacuity: the fixture stores DERIVED tags, so a
		// plaintext-keyed lookup would miss and the HMAC branch is the
		// only way this run can succeed.
		tag, err := index.BlindIndexEmailLookup(ctx, fxBretEmail)
		if err != nil {
			t.Fatalf("derive tag: %v", err)
		}
		if !anchorRowIsTagged(t, ctx, platform, fxBretEmail, tag) {
			t.Fatalf("anti-vacuity: anchor row for %s is not stored under its derived tag — the HMAC branch would not be the only way this run succeeds", fxBretEmail)
		}
		var plaintext int
		if err := platform.QueryRowContext(ctx, `SELECT count(*) FROM public.users WHERE email_lookup = ?`, authz.NormalizeEmail(fxBretEmail)).Scan(&plaintext); err != nil {
			t.Fatalf("probe plaintext address: %v", err)
		}
		if plaintext != 0 {
			t.Fatalf("anti-vacuity: %d anchor rows store the folded address in plaintext — the fixture is not in blind-index shape", plaintext)
		}

		purger := NewScopedPurger(platform, opener, audit.NewSigner(kp))
		deps, users, _ := campaignDeps(t, rawDSN, platform, kp, nil, purger)
		users.BlindIndex = index
		if users.BlindIndex == nil {
			t.Fatal("the wired user directory carries no blind index — the HMAC branch would be skipped")
		}

		published, err := PublishOrder(campaignOrder())
		if err != nil {
			t.Fatalf("PublishOrder: %v", err)
		}
		res, err := Run(ctx, deps, published)
		if err != nil {
			t.Fatalf("Run against the blind-indexed fixture: %v", err)
		}
		bySlug := map[string]CutoverRecord{}
		for _, r := range res.Records {
			bySlug[r.TenantSlug] = r
		}
		if bySlug[fxAlphaSlug].ContactsCompleted != 1 {
			t.Errorf("alpha contacts_completed = %d, want 1 — the ceremony bound the anchor through the HMAC tag", bySlug[fxAlphaSlug].ContactsCompleted)
		}
		if bySlug[fxBetaSlug].ContactsCompleted != 1 {
			t.Errorf("beta contacts_completed = %d, want 1", bySlug[fxBetaSlug].ContactsCompleted)
		}
		// The cross-tenant property still reads zero — the branch is
		// taken AND it agrees with the retirement. The census itself is
		// pasted verbatim in campaign_cutover_test.go; this leg only
		// asserts the blind-indexed run reaches the same zero.
		if n := agnostCount(t, ctx, platform, `SELECT count(*) FROM public.opaque_records WHERE sub like 'vault:v1:%'`); n != 0 {
			t.Errorf("vault:v1 census = %d, want 0 after the blind-indexed run", n)
		}
		t.Logf("N3 half 1: the HMAC branch drove anchor resolution for %d confirmed member(s) against tag-stored anchors; the tag and the retirement agreed", bySlug[fxAlphaSlug].ContactsCompleted+bySlug[fxBetaSlug].ContactsCompleted)
	})

	// --- 2. THE BRANCH FAILS CLOSED -------------------------------------
	t.Run("a wrong derivation releases nothing", func(t *testing.T) {
		seedCampaign(t, ctx, platform, index)
		defer func() {
			wipeCampaign(t, context.Background(), platform)
			assertZeroCampaignResidue(t, context.Background(), platform)
		}()
		purger := NewScopedPurger(platform, opener, audit.NewSigner(kp))
		deps, users, _ := campaignDeps(t, rawDSN, platform, kp, nil, purger)
		users.BlindIndex = wrongKeyIndexer{}

		before := map[string]int{}
		for _, sub := range []string{fxBretSub} {
			before[sub] = agnostCount(t, ctx, platform, `SELECT count(*) FROM public.opaque_records WHERE sub = ?`, sub)
		}
		if before[fxBretSub] != 1 {
			t.Fatalf("anti-vacuity: the legacy row %q reads %d, want 1 — a wrong-key run that released nothing would prove nothing", fxBretSub, before[fxBretSub])
		}
		grantsBefore := scopedCount(t, ctx, platform, fxAlphaID, `SELECT count(*) FROM public.memberships WHERE user_id = ?`, fxBretID)

		published, err := PublishOrder(campaignOrderWithAlphaOnly())
		if err != nil {
			t.Fatalf("PublishOrder: %v", err)
		}
		if _, err := Run(ctx, deps, published); err == nil {
			t.Fatal("a wrong blind-index derivation was accepted — the branch resolves a human by tag, so a wrong key must refuse, not pick someone")
		} else if !errors.Is(err, ErrLegacyReleaseRefused) {
			t.Errorf("wrong-key refusal is not ErrLegacyReleaseRefused: %v", err)
		} else {
			t.Logf("wrong derivation refused as the branch requires: %v", err)
		}
		if after := agnostCount(t, ctx, platform, `SELECT count(*) FROM public.opaque_records WHERE sub = ?`, fxBretSub); after != before[fxBretSub] {
			t.Errorf("a refused wrong-key run released the legacy row anyway (%d -> %d)", before[fxBretSub], after)
		}
		if after := scopedCount(t, ctx, platform, fxAlphaID, `SELECT count(*) FROM public.memberships WHERE user_id = ?`, fxBretID); after != grantsBefore {
			t.Errorf("a refused wrong-key run changed grant rows (%d -> %d)", grantsBefore, after)
		}
		t.Logf("N3 half 2: a wrong-key derivation released nothing — legacy row %d row(s) and %d grant row(s) unchanged", before[fxBretSub], grantsBefore)
	})
}
