package s5campaign

// AC-4's gate: re-registered providers land in approval states with zero
// self-asserted bookable supply — and, for the campaign, the ABLER
// question: a provider tenancy is DEFERRED until the approval seam is
// wired.
//
// The rule is forced by measured code, not by preference:
//
//   - EnrollmentDeps.hook() returns ActiveMembershipHook{} when
//     StatusHook is nil (authz/enrollment.go:950-953).
//   - ActiveMembershipHook.InitialState always answers active, and
//     enrollment records that as MembershipStatusActive on every written
//     membership (enrollment.go:322).
//   - A non-active answer makes Enroll fail with
//     ErrEnrollmentPendingApproval and write NOTHING
//     (enrollment.go:149-153) — there is no representable pending state
//     today, so "active" and "refuse" are the only reachable outcomes.
//   - The booking path refuses an unbookable target
//     (booking/workflow.go:652), which means an ACTIVE membership IS
//     bookable supply — granted by a migration, with no admin review.
//
// That last step is the one that matters. Without the deferral, a
// provider tenancy cut under the default hook would put bookable supply
// on the marketplace that no tenant admin ever approved, and AC-4's
// zero-supply bar would be unprovable in the OPPOSITE direction:
// supply self-asserted by a default hook rather than by the campaign.
//
// The test walks the whole decision as a table, so every arm of the
// unblock condition is exercised rather than the happy one:
//
//	StatusHook = nil                          -> defer
//	StatusHook = ActiveMembershipHook{}        -> defer (the default)
//	StatusHook = a hook answering Active=true  -> defer (self-asserts)
//	StatusHook = a hook answering Active=false -> PROCEED
//	StatusHook = a hook that ERRORS            -> defer (fail closed)
//
// and then the negative that matters most: under the deferral, NOT ONE
// membership is written in the provider tenancy — the refusal is
// observable as an empty store, not merely as a record field.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
)

// activeHook is a WOUND approval seam: it answers active, which is what
// a policy engine that had not implemented the approval states would do.
// It is not a strawman — it is the behaviour AC-4 must refuse.
type activeHook struct{}

func (activeHook) InitialState(context.Context, uuid.UUID, authz.Role) (authz.MembershipInitialState, error) {
	return authz.MembershipInitialState{Active: true, Reason: "active"}, nil
}

// approvedHook is the unblock condition: wired, not the default, and
// non-active for the provider role. It represents TKT-103a merged and
// proven.
type approvedHook struct{ failWith error }

func (h approvedHook) InitialState(_ context.Context, _ uuid.UUID, _ authz.Role) (authz.MembershipInitialState, error) {
	if h.failWith != nil {
		return authz.MembershipInitialState{}, h.failWith
	}
	return authz.MembershipInitialState{Active: false, Reason: "pending tenant-admin approval"}, nil
}

func TestS5CampaignProviderApproval(t *testing.T) {
	ctx := context.Background()
	rawDSN := venueDSN(t)
	platform := openBun(t, chainDSN(t, rawDSN))
	assertVenuePosture(t, ctx, platform)
	ensureChainApplied(t, ctx, platform)

	kp, err := audit.GenerateKeypair()
	if err != nil {
		t.Fatalf("generate audit keypair: %v", err)
	}

	// --- The decision table, over the real enrollment seam -------------
	cases := []struct {
		name     string
		hook     authz.MembershipStatusHook
		provWant bool
		why      string
	}{
		{"nil seam (TKT-103a unbuilt)", nil, false, "a nil StatusHook resolves to ActiveMembershipHook, which writes active — bookable supply with no review"},
		{"the default hook itself", authz.ActiveMembershipHook{}, false, "the default hook's InitialState always answers active"},
		{"a hook that answers active", activeHook{}, false, "a self-asserting hook is exactly the interim bookability the ticket's Risks forbid"},
		{"a hook that answers non-active", approvedHook{}, true, "TKT-103a merged and proven: the tenancy may be cut"},
		{"a hook that errors", approvedHook{failWith: errors.New("policy engine unavailable")}, false, "a probe that cannot answer must fail closed — an approval engine that errors must never read as safe to cut"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			probe := NewStatusHookApprovalProbe(tc.hook)
			got, err := probe.ProviderApprovalWired(ctx, fxProvID, []string{string(authz.RoleProvider)})
			if err != nil {
				t.Fatalf("probe: %v", err)
			}
			if got != tc.provWant {
				t.Errorf("ProviderApprovalWired = %v, want %v (%s)", got, tc.provWant, tc.why)
			}
			t.Logf("%-32s -> wired=%v (%s)", tc.name, got, tc.why)
		})
	}
	// The probe must also refuse to run outside a tenancy, so a caller
	// cannot obtain a tenancy-less "safe to cut".
	if _, err := NewStatusHookApprovalProbe(approvedHook{}).ProviderApprovalWired(ctx, uuid.Nil, []string{string(authz.RoleProvider)}); err == nil {
		t.Error("the approval probe answered outside a tenancy — a scopeless probe cannot be scoped to a roster")
	}

	// --- The whole campaign under each arm ------------------------------
	// Two arms on the real venue, because the two halves of AC-4 are
	// different claims: the DEFERRAL writes nothing into the provider
	// tenancy, and the PROCEED arm refuses at the ceremony rather than
	// landing an active (bookable) membership.
	for _, arm := range []struct {
		name       string
		hook       authz.MembershipStatusHook
		wantState  TerminalState
		wantWrites bool
		why        string
	}{
		{"deferred under the default hook", nil, TerminalBlockedPendingTKT103a, false, "TKT-103a is unbuilt, so a provider tenancy is not cut at all"},
		{"deferred under a self-asserting hook", activeHook{}, TerminalBlockedPendingTKT103a, false, "a hook that answers active would write bookable supply"},
		{"cut with retained provider legacy under a non-active hook", approvedHook{}, TerminalCompleteWithRetainedLegacy, false, "with the seam wired the tenancy is cut, but a provider-kind member's legacy grants are RETAINED — this lane cannot create the replacement identity that would justify destroying them"},
	} {
		t.Run(arm.name, func(t *testing.T) {
			seedCampaign(t, ctx, platform, nil)
			defer func() {
				wipeCampaign(t, context.Background(), platform)
				assertZeroCampaignResidue(t, context.Background(), platform)
			}()
			opener := func(schema string) (*bun.DB, error) {
				h, err := newSchemaDB(rawDSN, schema)
				if err != nil {
					return nil, err
				}
				t.Cleanup(func() { _ = h.Close() })
				return h, err
			}
			purger := NewScopedPurger(platform, opener, audit.NewSigner(kp))
			deps, _, _ := campaignDeps(t, rawDSN, platform, kp, arm.hook, purger)
			published, err := PublishOrder(campaignOrder())
			if err != nil {
				t.Fatalf("PublishOrder: %v", err)
			}
			// The provider tenancy's own roster must be non-empty or the
			// arm proves nothing.
			provRoster, err := deps.Roster.Read(ctx, fxProvID, fxProvSlug)
			if err != nil {
				t.Fatalf("read prov roster: %v", err)
			}
			if len(provRoster) == 0 {
				t.Fatal("anti-vacuity: prov's roster is empty, so its deferral or refusal proves nothing")
			}

			var provRecord *CutoverRecord
			runErr := func() (err error) {
				defer func() {
					// The refuse-at-the-ceremony arm surfaces the
					// procedure's refusal through the campaign; capture
					// the records the earlier tenancies produced before
					// deciding how to read it.
					if r := recover(); r != nil {
						err = fmt.Errorf("panic: %v", r)
					}
				}()
				res, runErr := Run(ctx, deps, published)
				if runErr != nil {
					return runErr
				}
				for i := range res.Records {
					if res.Records[i].TenantSlug == fxProvSlug {
						provRecord = &res.Records[i]
					}
				}
				return nil
			}()

			// The negative that matters: NOT ONE membership exists in the
			// provider tenancy after any arm. Observable as an empty
			// store, not as a record field.
			if n := tenantIdentityRows(t, ctx, platform, fxProvSlug); n != 0 {
				t.Errorf("provider tenancy %s holds %d identity rows after the campaign — supply was self-asserted", fxProvSlug, n)
			}
			// The provider's legacy grant SURVIVES in every arm. Under the
			// deferral because the tenancy was never cut; under the cut
			// because the campaign cannot build the replacement identity
			// that would justify destroying it.
			if n := scopedCount(t, ctx, platform, fxProvID, `SELECT count(*) FROM public.memberships`); n != 1 {
				t.Errorf("provider tenancy %s holds %d public.memberships rows, want 1 — the provider's legacy grant must survive in every arm", fxProvSlug, n)
			}
			// A DEFERRED tenancy contacts nobody. A CUT one does contact
			// its members — the notice is tenancy-silent and carries no
			// tenancy count, so contacting a provider breaches nothing;
			// what the deferral buys is that nothing is RELEASED.
			if arm.wantState == TerminalBlockedPendingTKT103a {
				if n := notifierFor(t, deps).SentTo(fxPiaEmail); len(n) != 0 {
					t.Errorf("a deferred provider tenancy contacted its member %d time(s) — a deferred tenancy must contact nobody", len(n))
				}
			}

			if runErr != nil {
				// The refusal arm: the error must be the interlock, and it
				// must be the CAMPAIGN's own wrapped refusal.
				if !errors.Is(runErr, ErrLegacyReleaseRefused) {
					t.Errorf("run refused with %v, want an ErrLegacyReleaseRefused — a refusal that is not the interlock is an unexplained failure", runErr)
				}
				t.Logf("%s: refused as expected — %v (%s)", arm.name, runErr, arm.why)
				return
			}
			if provRecord == nil {
				t.Fatalf("%s: the campaign wrote no cutover record for the provider tenancy", arm.name)
			}
			if provRecord.TerminalState != arm.wantState {
				t.Errorf("%s: provider terminal_state = %q, want %q", arm.name, provRecord.TerminalState, arm.wantState)
			}
			if arm.wantState == TerminalCompleteWithRetainedLegacy && provRecord.LegacyRowsRetained == 0 {
				t.Errorf("%s: terminal_state says legacy rows were retained but legacy_rows_retained = 0 — the field the record format added so a non-zero census is explainable reads empty", arm.name)
			}
			t.Logf("%s: provider tenancy closed as %q with %d contacts and %d membership rows written (%s)",
				arm.name, provRecord.TerminalState, provRecord.ContactsAttempted+provRecord.ContactsCompleted+provRecord.ContactsSuppressed,
				tenantIdentityRows(t, ctx, platform, fxProvSlug), arm.why)
		})
	}
}

// TestS5CampaignProcedureCannotSelfAssertProviderSupply pins the
// structural half of AC-4 from the OTHER side: the campaign's release
// path cannot produce a provider membership at all, because the split
// procedure drives the ceremony with the CONSUMER audience by
// construction.
//
// This is why the provider rule is a DEFER rather than a "mark the
// member non-bookable" workaround: there is no code path in this lane
// where a provider membership could be written active, so the only
// remaining question is whether the tenancy is cut at all. The pin is a
// source read for the same reason TKT-218c's N1 ordering pin is: the
// property is a property of the call site, and the venue cannot observe
// a path that is not taken.
func TestS5CampaignProcedureCannotSelfAssertProviderSupply(t *testing.T) {
	body, err := os.ReadFile("../s5split/split.go")
	if err != nil {
		t.Fatalf("read the procedure source for the audience pin: %v", err)
	}
	if !strings.Contains(string(body), "Audience: authz.AudienceConsumer") {
		t.Error("the procedure no longer drives the ceremony with AudienceConsumer — if it can now enroll a provider audience, the campaign's provider deferral is no longer the only barrier and AC-4's zero-supply bar must be re-derived")
	}
	// And the campaign's own release path must never hand the procedure a
	// provider role for a ceremony: the campaign builds PersonSplits from
	// MemberSplit.Tenancies, and the ROLE it records is only used to feed
	// the provider gate, never to be written.
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package directory: %v", err)
	}
	scanned := 0
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadDir(name)
		_ = src
		b, err := os.ReadFile(filepath.Clean(name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if strings.Contains(string(b), "s5split.PersonSplit{") && strings.Contains(string(b), "Role:") {
			t.Errorf("%s builds a PersonSplit carrying a Role — the procedure takes no role input, and passing one would be a silent second authority over what the ceremony writes", name)
		}
		scanned++
	}
	if scanned == 0 {
		t.Fatal("anti-vacuity: the audience pin scanned no source files")
	}
	t.Logf("AC-4 structural: the procedure drives the ceremony with AudienceConsumer, and %d campaign source file(s) build PersonSplits without a role input — no provider membership is reachable through this lane's release path", scanned)
}

func notifierFor(t *testing.T, d Deps) *RecordingNotifier {
	t.Helper()
	n, ok := d.Notifier.(*RecordingNotifier)
	if !ok {
		t.Fatalf("campaign deps carry no RecordingNotifier (got %T)", d.Notifier)
	}
	return n
}
