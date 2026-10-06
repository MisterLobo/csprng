package s5campaign

// AC-3's gate: every campaign notice keeps unlinkability.
//
// The pass bar is behavioural negatives (`go test ./internal/... -run
// S5CampaignUnlinkability -count=1`) exercising notice, error and
// recovery flows with no tenancy disclosure. Per the record format's own
// ruling these are BEHAVIOURAL negatives, not pinned message strings:
// the property is the silence, not the wording, and a test that pinned
// wording would break every time product edits copy.
//
// Four surfaces are exercised, because "no tenancy disclosure" is a
// claim about the whole campaign and not about one message:
//
//	1. NOTICE CONTENT — every delivered notice names no tenancy, no
//	   tenancy id, no tenancy count, no foreign tenancy, and carries no
//	   differentiated wording. Scanned against the corpus of every
//	   tenancy in the order, so the scan is over a non-empty corpus.
//	2. NOTICE MULTIPLICITY — the load-bearing half. Two tenancy-silent
//	   notices at ONE address tell their recipient they hold more than
//	   one tenancy, and ADR-025 §2 binds the holder's own observability
//	   and not only bystanders'. The campaign's notice COUNT at one
//	   anchor must therefore come from exactly ONE tenancy's window, and
//	   the per-anchor bit's store must hold exactly one entry for that
//	   anchor however many claims it received.
//	3. ERROR FLOWS — the two errors a member can actually observe (the
//	   ceremony's single generic denial, and the cross-tenant identity
//	   miss) disclose nothing, and the operator-facing refusals the
//	   campaign raises name their own tenancy and never a foreign one,
//	   an address, an anchor id or a count.
//	4. RECOVERY — a member who does not re-register gets NO
//	   member-facing message about it. Their terminal state is carried by
//	   a closed enum, never by prose, because operator prose is the
//	   natural place another tenancy's name gets written and the record
//   outlives the operator.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
)

func TestS5CampaignUnlinkability(t *testing.T) {
	ctx := context.Background()
	rawDSN := venueDSN(t)
	platform := openBun(t, chainDSN(t, rawDSN))
	assertVenuePosture(t, ctx, platform)
	ensureChainApplied(t, ctx, platform)

	kp, err := audit.GenerateKeypair()
	if err != nil {
		t.Fatalf("generate audit keypair: %v", err)
	}
	seedCampaign(t, ctx, platform, nil)
	t.Cleanup(func() {
		wipeCampaign(t, context.Background(), platform)
		assertZeroCampaignResidue(t, context.Background(), platform)
		assertVenuePosture(t, context.Background(), platform)
	})
	opener := func(schema string) (*bun.DB, error) {
		h, err := newSchemaDB(rawDSN, schema)
		if err != nil {
			return nil, err
		}
		t.Cleanup(func() { _ = h.Close() })
		return h, err
	}
	purger := NewScopedPurger(platform, opener, audit.NewSigner(kp))
	deps, _, _ := campaignDeps(t, rawDSN, platform, kp, nil, purger)
	notifier := deps.Notifier.(*RecordingNotifier)

	published, err := PublishOrder(campaignOrder())
	if err != nil {
		t.Fatalf("PublishOrder: %v", err)
	}
	res, err := Run(ctx, deps, published)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(notifier.Sent) == 0 {
		t.Fatal("anti-vacuity: the campaign sent no notice, so the notice-content scan would run over an empty corpus")
	}

	// The corpus every notice is scanned against: every tenancy's slug,
	// id, schema name and display name in the order. Non-empty by
	// construction, and asserted so a refactor cannot silently empty it.
	var corpus []string
	seenSlug := map[string]bool{}
	for _, cut := range published.Tenancies {
		for _, v := range []string{cut.Slug, cut.TenantID.String(), "tenant_" + cut.Slug} {
			if v != "" && !seenSlug[v] {
				seenSlug[v] = true
				corpus = append(corpus, v)
			}
		}
	}
	if len(corpus) == 0 {
		t.Fatal("anti-vacuity: the tenancy corpus is empty — the disclosure scan would pass on anything")
	}

	// --- 1. NOTICE CONTENT ---------------------------------------------
	// The same words at every attempt: differentiated wording is itself a
	// disclosure ("you have been chased" tells the recipient they are
	// being chased, which is the section 2 class).
	firstMessage := notifier.Sent[0]
	if strings.TrimSpace(firstMessage.Body) == "" || strings.TrimSpace(firstMessage.Subject) == "" {
		t.Fatal("anti-vacuity: a delivered notice has an empty subject or body — a silence scan over an empty message proves nothing")
	}
	for i, n := range notifier.Sent {
		msg := n.Subject + "\n" + n.Body
		low := strings.ToLower(msg)
		for _, term := range corpus {
			if strings.Contains(low, strings.ToLower(term)) {
				t.Errorf("notice %d to %s names a tenancy (%q) — a tenancy-naming sentence is a sentence whose truth differs per tenancy", i, n.To, term)
			}
		}
		for _, banned := range []string{"last chance", "final notice", "deadline", "expires", "your access ends", "tenancy", "tenant", "workspace", "switch"} {
			if strings.Contains(low, banned) {
				t.Errorf("notice %d to %s carries the banned phrase %q", i, n.To, banned)
			}
		}
		if n.Subject != firstMessage.Subject || n.Body != firstMessage.Body {
			t.Errorf("notice %d to %s differs in wording from the first — the cadence must not differentiate messages", i, n.To)
		}
		// The recipient is named by their own address only; nothing in a
		// notice points at a tenancy-specific endpoint, because a slug in
		// a URL is a tenancy name in another encoding.
		if strings.Contains(low, "http://") || strings.Contains(low, "https://") {
			t.Errorf("notice %d to %s carries a link — a per-tenant link is a tenancy name in another encoding", i, n.To)
		}
	}
	t.Logf("surface 1 notice content: %d notice(s) scanned against a %d-term tenancy corpus; none names a tenancy, a link or a differentiated phrase", len(notifier.Sent), len(corpus))

	// --- 2. NOTICE MULTIPLICITY ----------------------------------------
	// The recipient-observable property: at ONE address, notices come from
	// exactly ONE tenancy's window.
	danaNotices := notifier.SentTo(fxDanaEmail)
	if len(danaNotices) != NoticeAttemptsMax {
		t.Errorf("the multi-tenant anchor received %d notices, want %d — all from ONE tenancy's window; a second tenancy's notices at one address are themselves the cross-tenant disclosure", len(danaNotices), NoticeAttemptsMax)
	}
	bySlug := map[string]CutoverRecord{}
	for _, r := range res.Records {
		bySlug[r.TenantSlug] = r
	}
	if bySlug[fxAlphaSlug].ContactsAttempted != NoticeAttemptsMax {
		t.Errorf("alpha contacts_attempted = %d, want %d — the tenancy that reached her is the one that sends", bySlug[fxAlphaSlug].ContactsAttempted, NoticeAttemptsMax)
	}
	if bySlug[fxBetaSlug].ContactsSuppressed != 1 {
		t.Errorf("beta contacts_suppressed = %d, want 1 — the tenancy she also belongs to sends her NOTHING", bySlug[fxBetaSlug].ContactsSuppressed)
	}
	// No notice carries a tenancy, so no notice can be attributed to one
	// by the recipient. With one tenancy's cadence suppressed, the count
	// itself is the only signal, and it names one window.
	t.Logf("surface 2 multiplicity: %d notice(s) delivered, all at one anchor from a single tenancy's window; the second tenancy recorded contacts_suppressed=%d and emitted nothing",
		res.NoticesSent, bySlug[fxBetaSlug].ContactsSuppressed)

	// --- 2b. the bit's store: multiplicity destroyed at WRITE -----------
	sup := NewMemorySuppressor(NoticeWindowDays*24*time.Hour, SuppressionGrace)
	for i := 0; i < 5; i++ {
		claimed, err := sup.Claim(ctx, fxDanaID, fixedNow)
		if err != nil {
			t.Fatalf("claim %d: %v", i, err)
		}
		if i == 0 && claimed {
			t.Fatal("the first claim inside a window reported suppressed — the bit does not gate anything")
		}
		if i > 0 && !claimed {
			t.Fatalf("claim %d inside the same window was allowed — the bit admits multiplicity", i)
		}
	}
	occupancyAfterFive := sup.Bits()
	if occupancyAfterFive != 1 {
		t.Errorf("five claims at one anchor left %d bits in the store, want 1 — multiplicity must be destroyed at write, not counted", occupancyAfterFive)
	}
	// The bit's value is a deadline and nothing else: no tenancy, no
	// count, no ordering, no per-tenant record.
	exp, ok := sup.BitExpiry(fxDanaID)
	if !ok {
		t.Fatal("no bit recorded for the claimed anchor")
	}
	if !exp.Equal(fixedNow.Add(NoticeWindowDays*24*time.Hour + SuppressionGrace)) {
		t.Errorf("bit expiry = %s, want the window plus the grace tail = %s", exp, fixedNow.Add(NoticeWindowDays*24*time.Hour+SuppressionGrace))
	}
	// A second anchor gets its own bit — the key is the anchor alone.
	if claimed, _ := sup.Claim(ctx, fxCaraID, fixedNow); claimed {
		t.Error("a different anchor was suppressed by the first anchor's bit — the key carries more than the anchor")
	}
	if got := sup.Bits(); got != 2 {
		t.Errorf("two anchors left %d bits, want 2 — one bit per anchor", got)
	}
	// The bit is destroyed at the campaign's close, so a later campaign
	// can still reach anyone.
	if err := sup.Release(ctx, fxDanaID); err != nil {
		t.Fatalf("release: %v", err)
	}
	if claimed, _ := sup.Claim(ctx, fxDanaID, fixedNow.Add(30*24*time.Hour)); claimed {
		t.Error("the bit outlived the campaign — a lifetime suppressor would silently make every later migration unable to reach anyone")
	}
	t.Logf("surface 2b the bit: 5 claims at one anchor left %d bit (two anchors, 2 bits); each value is a bare deadline = window + %d-day grace; released at the campaign's close, after which a fresh claim is allowed",
		occupancyAfterFive, int(SuppressionGrace/(24*time.Hour)))

	// --- 3. ERROR FLOWS -------------------------------------------------
	// 3a. The two errors a MEMBER can observe. Both are the single
	// generic denial / the indistinguishable miss.
	if _, err := authz.Enroll(ctx, authz.EnrollmentDeps{}, authz.EnrollmentRequest{
		Email:    fxDanaEmail,
		Audience: authz.AudienceConsumer,
		AppSlug:  fxAlphaSlug,
		Record:   []byte("x"),
	}); !errors.Is(err, authz.ErrEnrollmentDenied) && !errors.Is(err, authz.ErrEnrollmentUnavailable) {
		t.Errorf("a ceremony with no stores denied as %v — the single generic denial is the only member-visible outcome", err)
	}
	// The cross-tenant identity miss is indistinguishable from an unknown
	// subject, and names nothing.
	tenants := authz.NewBunTenantDirectory(platform)
	ident := authz.NewBunTenantIdentityStore(platform, opener)
	betaCh, err := authz.ResolveTenantChannel(ctx, tenants, fxBetaSlug)
	if err != nil {
		t.Fatalf("resolve channel %s: %v", fxBetaSlug, err)
	}
	_, missErr := ident.LookupIdentity(authz.WithTenantChannel(ctx, betaCh), betaCh, "not-a-real-sub")
	if missErr == nil {
		t.Fatal("an unknown sub resolved in a tenancy")
	}
	if !errors.Is(missErr, authz.ErrTenantIdentityNotFound) {
		t.Errorf("cross-tenant miss surfaced as %v, want ErrTenantIdentityNotFound — a miss must be indistinguishable from an unknown subject", missErr)
	}
	for _, term := range corpus {
		if strings.Contains(strings.ToLower(missErr.Error()), strings.ToLower(term)) {
			t.Errorf("the identity miss names a tenancy (%q): %v", term, missErr)
		}
	}

	// 3b. The operator-facing refusals the campaign raises name their own
	// tenancy — operability needs that — and never a foreign tenancy, an
	// address, an anchor id or a count.
	refusals := []struct {
		what string
		err  error
	}{
		{"order refused: a tenancy whose named inventory is empty", errWith(validateOrder(Order{CampaignRunID: "r1", Tenancies: []TenantCut{{TenantID: fxAlphaID, Slug: fxAlphaSlug, Source: RosterSourceTenantMembershipsScoped}}}))},
		{"order refused: a roster source outside the closed enum", errWith(validateOrder(campaignOrderWithSource(fxAlphaSlug, RosterSource("invented_source"))))},
		{"legacy release refused: the procedure refuses the plan", errWith(func() error {
			d := deps
			d.Split = refusingSplitRunner{err: errors.New("procedure refused")}
			_, err := Run(ctx, d, campaignOrderWithAlphaOnly())
			return err
		}())},
	}
	for _, r := range refusals {
		if r.err == nil {
			t.Errorf("%s produced no refusal", r.what)
			continue
		}
		low := strings.ToLower(r.err.Error())
		// A count of tenancies is "the correlator in a single integer".
		for _, banned := range []string{"tenancies:", "tenants:", "count:", "other tenancy", "also holds", " in addition to "} {
			if strings.Contains(low, banned) {
				t.Errorf("%s: the refusal text carries %q: %v", r.what, banned, r.err)
			}
		}
		for _, cut := range published.Tenancies {
			for _, m := range cut.Members {
				if strings.Contains(low, strings.ToLower(m.Email)) {
					t.Errorf("%s: the refusal text carries a member's address: %v", r.what, r.err)
				}
			}
		}
	}
	t.Logf("surface 3 error flows: the ceremony denial, the cross-tenant identity miss and %d campaign refusals all disclose no tenancy beyond the one being operated on, no address and no tenancy count", len(refusals))

	// --- 4. RECOVERY ----------------------------------------------------
	// A member who does not re-register gets no member-facing message at
	// all: their terminal state is a closed enum on the record, and the
	// recovery route is ADR-025 §4's open self-serve door rather than a
	// campaign message that would have to explain something.
	beta := bySlug[fxBetaSlug]
	if beta.TerminalState != TerminalComplete {
		t.Errorf("beta terminal_state = %q, want %q — the record's enum, not prose, is what explains a non-completer", beta.TerminalState, TerminalComplete)
	}
	if beta.ContactsUnresponsive != 2 {
		t.Errorf("beta contacts_unresponsive = %d, want 2", beta.ContactsUnresponsive)
	}
	// The only messages cara received are her own tenancy's cadence, and
	// the only thing distinguishing them is a count she already knew.
	if got := len(notifier.SentTo(fxCaraEmail)); got != NoticeAttemptsMax {
		t.Errorf("the non-completing single-tenant member received %d notices, want %d", got, NoticeAttemptsMax)
	}
	t.Logf("surface 4 recovery: the window closed with %d unresponsive members in %s, recorded as the enum %q with no prose and no message beyond the tenancy's own cadence",
		beta.ContactsUnresponsive, fxBetaSlug, beta.TerminalState)
}

func errWith(err error) error { return err }

// campaignOrderWithSource returns the fixture order with one tenancy's
// roster source replaced, for the closed-enum refusal case.
func campaignOrderWithSource(slug string, src RosterSource) Order {
	o := campaignOrder()
	for i := range o.Tenancies {
		if o.Tenancies[i].Slug == slug {
			o.Tenancies[i].Source = src
		}
	}
	return o
}

// campaignOrderWithAlphaOnly runs just the alpha tenancy, so a
// procedure refusal is reached without the later tenancies' own
// bookkeeping masking it.
func campaignOrderWithAlphaOnly() Order {
	o := campaignOrder()
	keep := o.Tenancies[:1]
	return Order{
		CampaignRunID:     o.CampaignRunID,
		MachineScopes:     o.MachineScopes,
		VaultPurgeSubs:    o.VaultPurgeSubs,
		SeedDoubleSubs:    o.SeedDoubleSubs,
		SeedDoubleUserIDs: o.SeedDoubleUserIDs,
		Tenancies:         keep,
	}
}
