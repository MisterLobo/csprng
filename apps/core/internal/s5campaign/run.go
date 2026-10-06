package s5campaign

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/s5split"
)

// Run executes the published order: the machine phase in ONE procedure
// call, then each tenancy's human cut — opened, contacted, cut,
// censused, recorded, closed — strictly one tenancy at a time.
//
// "One tenancy fully cut before the next starts" is enforced by the
// loop, not by convention: a tenancy's record is written at its terminal
// event and its roster is dropped before the next iteration begins, so
// the driver never holds two tenancies' member lists at once. That is
// also what makes the no-map property structural rather than
// aspirational — the data that would constitute the map is never
// simultaneously live.
func Run(ctx context.Context, d Deps, o Order) (*Result, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	if err := validateOrder(o); err != nil {
		return nil, err
	}
	res := &Result{CampaignRunID: o.CampaignRunID}

	// --- Machine phase ------------------------------------------------
	// One call, before any human row moves. It is the procedure's own
	// P4/P3 arm: dead-tenant vault rows and synthetic seed doubles go
	// outright, with no ceremony and no human contact. A campaign plan
	// ALWAYS carries machine lists on a real estate, which is exactly
	// why the procedure's "bind anchors before ANY write" ordering is
	// load-bearing here and why QA residual N1 mattered.
	machine := s5split.Plan{
		RunID:             o.CampaignRunID,
		MachineScopes:     o.MachineScopes,
		VaultPurgeSubs:    o.VaultPurgeSubs,
		SeedDoubleSubs:    o.SeedDoubleSubs,
		SeedDoubleUserIDs: o.SeedDoubleUserIDs,
	}
	if hasMachineWork(machine) {
		mres, err := d.Split.Run(ctx, machine)
		if err != nil {
			return nil, fmt.Errorf("s5campaign: machine phase: %w", err)
		}
		if mres != nil {
			res.MachinePurged = mres.LegacyRowsDeleted
		}
	}

	// --- Human phase, tenancy by tenancy -------------------------------
	for _, cut := range o.Tenancies {
		tr, err := runTenantCut(ctx, d, o, cut, res)
		if err != nil {
			// %w, not %v: the caller decides refusal on the SENTINEL
			// (ErrOrderRefused / ErrLegacyReleaseRefused), so a tenancy
			// wrap that breaks the chain would turn every interlock into
			// an unexplained failure.
			return nil, fmt.Errorf("s5campaign: tenancy %q: %w", cut.Slug, err)
		}
		res.Records = append(res.Records, tr.Record)
	}

	// --- SuppressionRelease: the campaign's close ----------------------
	// The bit is scoped to the CAMPAIGN window, so a human cut in two
	// tenancies receives at most ONE notice across the whole run — two
	// tenancy-silent notices at one address are themselves the
	// cross-tenant disclosure, because ADR-025 §2 binds the holder's
	// own observability and not only bystanders'. The price is named in
	// the ticket: the second tenancy's member gets no prompt nudge
	// there and depends on §4's open self-serve door, which is why the
	// window's close is where their campaign obligation ENDS rather
	// than where a lifetime claim on the address begins.
	//
	// Destroying the bits here (and not later) is what keeps the scope
	// honest: a bit that outlived its campaign would silently make every
	// LATER migration unable to reach anyone, which is why a lifetime
	// suppressor was rejected in the first place.
	suppressionRelease(ctx, d, o)
	return res, nil
}

// suppressionRelease destroys every suppression bit this campaign set.
// Best-effort by design: the bits are TTL-bounded ephemeral state, so a
// release failure cannot leave a durable correlator behind — it can at
// worst leave a bit to expire on its own, which is the class's own
// fail-safe. It is therefore never allowed to fail a run whose
// irreversible work already committed.
func suppressionRelease(ctx context.Context, d Deps, o Order) {
	seen := map[uuid.UUID]bool{}
	for _, cut := range o.Tenancies {
		for _, m := range cut.Members {
			if seen[m.AnchorID] {
				continue
			}
			seen[m.AnchorID] = true
			_ = d.Suppressor.Release(ctx, m.AnchorID)
		}
	}
}

func hasMachineWork(p s5split.Plan) bool {
	return len(p.VaultPurgeSubs)+len(p.SeedDoubleSubs)+len(p.SeedDoubleUserIDs) > 0
}

// memberState is one member's terminal state inside ONE tenancy's
// window. It is created at the cut, used to build the record, and
// dropped with the roster — it never leaves runTenantCut.
type memberState int

const (
	// memberPending — no ceremony completed yet. The clock alone never
	// completes a member; it only reaches the window's close.
	memberPending memberState = iota

	// memberReRegistered — the member completed the fresh ceremony and
	// the procedure confirmed servability. Their legacy rows are
	// released by the procedure, behind its own interlock.
	memberReRegistered

	// memberSuppressed — the anchor already carried this campaign's
	// window bit, so no notice was sent from this tenancy. The member
	// still ends `unresponsive` at the window's close: suppression is
	// about the CONTACT, not about the member's state.
	memberSuppressed
)

// runTenantCut opens one tenancy's window, contacts, cuts, censuses,
// records and closes. Every return path writes EXACTLY ONE record — the
// deferral path included — because a tenancy the campaign skipped
// silently is worse than one it closed with a named terminal state.
func runTenantCut(ctx context.Context, d Deps, o Order, cut TenantCut, res *Result) (TenantResult, error) {
	opened := d.clock().UTC()
	closed := opened.Add(NoticeWindowDays * 24 * time.Hour)
	record := CutoverRecord{
		CampaignRunID:     o.CampaignRunID,
		TenantSlug:        cut.Slug,
		RosterSource:      cut.Source,
		CutoverOpenedAt:   opened,
		CutoverClosedAt:   closed,
		NoticeAttemptsMax: NoticeAttemptsMax,
		NoticeWindowDays:  NoticeWindowDays,
	}

	// The roster read is tenant-local by construction and its result
	// dies with this function.
	roster, err := d.Roster.Read(ctx, cut.TenantID, cut.Slug)
	if err != nil {
		return TenantResult{}, err
	}
	record.ContactsPlanned = len(roster)

	providerRoles := providerRolesIn(roster)
	record.ProviderMembersPresent = len(providerRoles) > 0

	// --- The deferral unit is the tenancy ----------------------------
	// A tenancy whose OWN roster names a provider-kind membership is not
	// cut while the approval seam would write that membership active
	// (therefore bookable) with no admin review. Nothing is contacted,
	// every contacts_* counter and every census field stays zero, and
	// the humans in it are exactly where they were: denied by S2, anchor
	// retained as routing plus SMTP, self-serve enrollment open.
	//
	// Note the counters stay zero INCLUDING contacts_planned, and that
	// is not an oversight: "zero planned" would be a second, opposite
	// reason for the zero the record otherwise reports, and the field
	// exists to be unambiguous. The reason is carried by the terminal
	// state enum alone — which is precisely why the format rules reason
	// text out of the record.
	blocked := false
	if record.ProviderMembersPresent {
		wired, err := d.Approval.ProviderApprovalWired(ctx, cut.TenantID, providerRoles)
		if err != nil {
			return TenantResult{}, err
		}
		blocked = !wired
	}
	if blocked {
		record.ContactsPlanned = 0
		record.TerminalState = TerminalBlockedPendingTKT103a
		// The census is NOT MEASURED here, and it says so. The window
		// never opened, so no probe ran; reporting zeros would be a
		// measurement nobody took wearing the same zero as a measured
		// one — the defect the AC-6 vacuity row found, on the one
		// tenancy whose population AC-6 calls zero. MultiTenantCensus's
		// zero value is Measured=false, and finishRecord refuses any
		// record whose measured flag disagrees with its terminal state,
		// so the two states cannot be confused by reading a number.
		if err := finishRecord(d, &record); err != nil {
			return TenantResult{}, err
		}
		return TenantResult{Record: record}, nil
	}

	// --- The named inventory must BE the tenancy's roster -------------
	// The plan names the members; the roster is the tenancy's own truth.
	// Disagreement in either direction refuses: naming someone the
	// tenancy does not have would contact a stranger through this
	// tenancy's campaign, and omitting someone would strand a member in
	// a tenancy that then closes as "complete" — the exact
	// half-migration this order exists to prevent.
	if err := assertInventoryMatchesRoster(cut, roster); err != nil {
		return TenantResult{}, err
	}

	// --- The notice window --------------------------------------------
	states := make(map[uuid.UUID]memberState, len(cut.Members))
	for _, m := range cut.Members {
		if len(m.Tenancies) > 0 {
			states[m.AnchorID] = memberReRegistered
			continue
		}
		states[m.AnchorID] = memberPending
	}
	if err := driveWindow(ctx, d, cut, states, &record, res); err != nil {
		return TenantResult{}, err
	}

	// --- The release, behind the interlock ----------------------------
	// Confirmed members go to the procedure, which confirms servability
	// per tenancy and only then releases their legacy rows. The
	// campaign's own gate is here: a member with no completed ceremony
	// never enters the plan, so nothing can release a legacy row on
	// their behalf inside the confirmation-gated arm.
	confirmed := confirmedMembers(cut)
	sres, err := releaseConfirmed(ctx, d, o, cut, confirmed)
	if err != nil {
		return TenantResult{}, err
	}
	record.ContactsCompleted = sres.triples

	// --- The window-close arm ------------------------------------------
	// Members the window closed without are still members, and their
	// legacy cross-tenant rows are DELETED at window close (the
	// Supervisor's 2026-10-06 adjudication, superseding product's
	// retention on the row-disposition half only). This is the arm the
	// cost of that ruling lands on: the human is left denied by S2's
	// channel-less door, and ADR-025 §4's open self-serve door is their
	// route back. Nothing the campaign does here is reversible, and the
	// ticket records the cost as product's to own.
	// Every member of this tenancy that did NOT complete a ceremony is
	// `unresponsive` at window close — including a member whose notice
	// was WITHHELD. The cadence ruling is explicit that suppression is
	// about the contact and not about the member's state: a suppressed
	// member ends the window like any other non-completer, because the
	// clock alone never completes one.
	//
	// EXCEPT a provider-kind member, whose legacy grants are RETAINED
	// unconditionally. The campaign cannot build the replacement identity
	// that would justify destroying them: the split procedure refuses
	// provider audiences outright (it drives the ceremony with the
	// CONSUMER audience by construction), and the invite/approval door
	// that would create one belongs to TKT-103a's lane, not this one.
	// Deleting a provider's only record of the tenancy's relationship
	// with them, with no replacement identity anywhere, would strand
	// them in a tenancy they were already locked out of — a strictly
	// worse outcome than the lockout this migration exists to end.
	//
	// The residual this leaves is AC-6's first probe, and it is bounded
	// and named: it can read non-zero only if a provider-kind member ALSO
	// holds grants in a second tenancy, and the campaign cannot compute
	// that without the forbidden map. It is recorded on the cutover
	// record as legacy_rows_retained, which is precisely the field the
	// record format added so a non-zero closing census is explainable.
	unresponsive := nonConfirmedMembers(cut)
	releaseable := nonProviderMembers(unresponsive)
	record.ContactsUnresponsive = len(unresponsive)
	if len(releaseable) == 0 {
		record.LegacyRowsRetained = expectedLegacyRows(unresponsive)
	} else {
		retained, err := releaseUnconfirmed(ctx, d, o.CampaignRunID, cut, releaseable)
		if err != nil {
			return TenantResult{}, err
		}
		record.LegacyRowsRetained = retained + expectedLegacyRows(cutOnlyProviders(cut))
	}

	census, err := d.Census.Census(ctx, censusRequest(o, cut))
	if err != nil {
		return TenantResult{}, err
	}
	record.ClosingCensus = census

	switch {
	case record.LegacyRowsRetained > 0:
		record.TerminalState = TerminalCompleteWithRetainedLegacy
	default:
		record.TerminalState = TerminalComplete
	}
	if err := finishRecord(d, &record); err != nil {
		return TenantResult{}, err
	}

	// The suppression bits are NOT released here. They are scoped to the
	// CAMPAIGN window and destroyed at the CAMPAIGN's close — see
	// SuppressionRelease in Run. Releasing at each tenancy's close would
	// hand the second tenancy a notice for an anchor the first tenancy
	// already contacted, which is the disclosure the bit exists to
	// prevent, not a harmless cleanup.
	return TenantResult{Record: record}, nil
}

// driveWindow walks the cadence: T+0, T+7, T+14 inside a window that
// closes at T+21.
//
// THREE rules, each load-bearing, and the interaction between them is
// where this logic is easy to get wrong:
//
//  1. A member already holding a terminal state when the window OPENS is
//     never contacted. A member who completed the fresh ceremony has
//     nothing left to be told, and every extra attempt is another send
//     through the email seam carrying section 2 obligations.
//
//  2. The per-anchor bit is consulted ONCE per member per tenancy — at
//     this tenancy's FIRST attempt, not at each of the three. That is
//     what makes the bit answer the question it exists for ("has some
//     tenancy already contacted this anchor?") rather than a different
//     one ("has this tenancy already contacted itself?"); a member's own
//     T+0/T+7/T+14 are all from the same tenancy and disclose nothing
//     about any other.
//
//  3. A withheld notice is a TERMINAL state for the member, not a
//     skipped attempt. The member ends the window as `unresponsive`
//     like any non-completer, because suppression is about the CONTACT
//     and the campaign is not entitled to keep chasing an address some
//     other tenancy already reached.
func driveWindow(ctx context.Context, d Deps, cut TenantCut, states map[uuid.UUID]memberState, record *CutoverRecord, res *Result) error {
	contacted := 0
	alreadyDone := 0
	for _, m := range cut.Members {
		if states[m.AnchorID] != memberPending {
			alreadyDone++
			continue
		}
		suppressed, err := d.Suppressor.Claim(ctx, m.AnchorID, record.CutoverOpenedAt)
		if err != nil {
			return err
		}
		if suppressed {
			record.ContactsSuppressed++
			states[m.AnchorID] = memberSuppressed
			continue
		}
		contacted++
		for attempt := 0; attempt < NoticeAttemptsMax; attempt++ {
			if err := d.Notifier.Notify(ctx, noticeFor(m.Email, attempt)); err != nil {
				return fmt.Errorf("s5campaign: send notice: %v", err)
			}
			record.ContactsAttempted++
			res.NoticesSent++
		}
	}
	record.membersContacted = contacted
	record.membersAlreadyDone = alreadyDone
	return nil
}

// releaseConfirmed hands the confirmed members to the procedure as this
// tenancy's own plan slice.
//
// The plan names NO machine lists here: the machine phase already ran,
// once, and re-sweeping per tenancy would couple this tenancy's cutover
// to rows belonging to no tenancy at all.
func releaseConfirmed(ctx context.Context, d Deps, o Order, cut TenantCut, confirmed []MemberSplit) (splitOutcome, error) {
	var out splitOutcome
	if len(confirmed) == 0 {
		return out, nil
	}
	plan := s5split.Plan{RunID: o.CampaignRunID}
	for _, m := range confirmed {
		plan.Splits = append(plan.Splits, s5split.PersonSplit{
			Email:      m.Email,
			AnchorID:   m.AnchorID,
			LegacySubs: m.LegacySubs,
			Tenancies:  m.Tenancies,
		})
	}
	sres, err := d.Split.Run(ctx, plan)
	if err != nil {
		// The interlock fired. The legacy rows are untouched and the
		// tenancy does not close — the refusal propagates rather than
		// being logged and stepped over, because a release that failed
		// its confirmation and then closed the window anyway is the
		// irreversible loss this whole package exists to prevent.
		return out, fmt.Errorf("%w: split procedure refused this tenancy's confirmed members: %v", ErrLegacyReleaseRefused, err)
	}
	if sres != nil {
		out.triples = sres.TriplesCreated
		out.deleted = sres.LegacyRowsDeleted
	}
	return out, nil
}

// releaseUnconfirmed runs the window-close arm and returns how many
// legacy rows were NOT released — the value the record's
// legacy_rows_retained carries, and the value that decides between the
// `complete` and `complete_with_retained_legacy` terminal states.
//
// The count is MEASURED, not asserted: the arm reports how many rows it
// released, and the retained figure is the expected total minus that. A
// purger that declines (a refusing seam) therefore drives the retained
// count non-zero and the terminal state to complete_with_retained_legacy
// — which is what makes the field and the enum value load-bearing rather
// than decorative, and what lets the un-retained shape be proved rather
// than assumed.
func releaseUnconfirmed(ctx context.Context, d Deps, runID string, cut TenantCut, unresponsive []MemberSplit) (int, error) {
	if len(unresponsive) == 0 {
		return 0, nil
	}
	req := PurgeRequest{
		CampaignRunID: runID,
		Scopes:        []uuid.UUID{cut.TenantID},
		Slugs:         map[uuid.UUID]string{cut.TenantID: "tenant_" + cut.Slug},
	}
	for _, m := range unresponsive {
		req.Anchors = append(req.Anchors, m.AnchorID)
	}
	released, err := d.Purger.PurgeUnconfirmed(ctx, req)
	if err != nil {
		return 0, err
	}
	return expectedLegacyRows(unresponsive) - released, nil
}

// expectedLegacyRows is the number of legacy grant rows the window-close
// arm is expected to release: one per unresponsive member that holds a
// legacy verifier row. It is the baseline the retained count is measured
// against, so a silently non-releasing arm cannot read as success.
func expectedLegacyRows(unresponsive []MemberSplit) int {
	total := 0
	for _, m := range unresponsive {
		if len(m.LegacySubs) > 0 {
			total++
		}
	}
	return total
}

type splitOutcome struct {
	triples int
	deleted int
}

func providerRolesIn(roster []RosterMember) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range roster {
		if !m.Provider() || seen[m.Role] {
			continue
		}
		seen[m.Role] = true
		out = append(out, m.Role)
	}
	return out
}

// assertInventoryMatchesRoster is the fail-closed cross-check between
// the NAMED inventory and the tenancy's own scoped roster.
func assertInventoryMatchesRoster(cut TenantCut, roster []RosterMember) error {
	inRoster := make(map[uuid.UUID]RosterMember, len(roster))
	for _, m := range roster {
		inRoster[m.AnchorID] = m
	}
	named := make(map[uuid.UUID]bool, len(cut.Members))
	for _, m := range cut.Members {
		named[m.AnchorID] = true
		r, ok := inRoster[m.AnchorID]
		if !ok {
			return fmt.Errorf("%w: tenancy %q names anchor %s, which this tenancy's own roster does not hold — refusing to contact someone this tenancy never had", ErrOrderRefused, cut.Slug, m.AnchorID)
		}
		if r.Role != m.Role {
			return fmt.Errorf("%w: tenancy %q names anchor %s with role %q; its own roster says %q — the inventory is stale", ErrOrderRefused, cut.Slug, m.AnchorID, m.Role, r.Role)
		}
	}
	for _, r := range roster {
		if !named[r.AnchorID] {
			return fmt.Errorf("%w: tenancy %q holds anchor %s in its own roster and the order does not name it — refusing to close a tenancy while a member is uncounted", ErrOrderRefused, cut.Slug, r.AnchorID)
		}
	}
	return nil
}

func confirmedMembers(cut TenantCut) []MemberSplit {
	var out []MemberSplit
	for _, m := range cut.Members {
		if len(m.Tenancies) > 0 {
			out = append(out, m)
		}
	}
	return out
}

// nonConfirmedMembers is every member of a tenancy that completed no
// ceremony — contacted-and-silent and suppressed alike.
func nonConfirmedMembers(cut TenantCut) []MemberSplit {
	var out []MemberSplit
	for _, m := range cut.Members {
		if len(m.Tenancies) == 0 {
			out = append(out, m)
		}
	}
	return out
}

// nonProviderMembers drops the provider-kind members from a release set.
func nonProviderMembers(in []MemberSplit) []MemberSplit {
	var out []MemberSplit
	for _, m := range in {
		if !ProviderRole(m.Role) {
			out = append(out, m)
		}
	}
	return out
}

// cutOnlyProviders returns the provider-kind members of a cut that
// completed no ceremony — the ones the window-close arm must not touch.
func cutOnlyProviders(cut TenantCut) []MemberSplit {
	var out []MemberSplit
	for _, m := range cut.Members {
		if len(m.Tenancies) == 0 && ProviderRole(m.Role) {
			out = append(out, m)
		}
	}
	return out
}

func cutScopes(cut TenantCut) []uuid.UUID {
	return []uuid.UUID{cut.TenantID}
}

// censusRequest is the closing census's explicit inventory: THIS cut's
// named members, sampled under every tenancy the order names.
//
// The scope list is the order's own tenancies plus its machine scopes,
// deduplicated in first-seen order. It is deliberately broader than the
// single tenancy being cut, because the property AC-6 states is
// cross-tenant: a member holding grants in a tenancy the campaign has not
// reached yet is exactly the state the census has to be able to SEE, and a
// census that only sampled the tenancy under test could not distinguish
// "clean" from "blind".
//
// Both lists come from the published order. Nothing here discovers a
// tenancy or a member: an order that named nothing was already refused,
// and a tenancy the order does not name is not sampled, so this read
// cannot become the map ADR-025 §8 forbids.
func censusRequest(o Order, cut TenantCut) CensusRequest {
	return CensusRequest{
		TenantID: cut.TenantID,
		Slug:     cut.Slug,
		Anchors:  anchorIDs(cut.Members),
		Scopes:   censusScopeIDs(o),
	}
}

// anchorIDs is a cut's named inventory as plain ids, in contact order.
func anchorIDs(members []MemberSplit) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(members))
	for _, m := range members {
		out = append(out, m.AnchorID)
	}
	return out
}

// censusScopeIDs is every tenancy the order names — its cuts plus its
// machine scopes — deduplicated, in first-seen order. Machine scopes are
// included because a legacy grant sitting in a tenancy that is machine-only
// is still a cross-tenant holding, and the census that cannot see it
// cannot report it.
func censusScopeIDs(o Order) []uuid.UUID {
	var out []uuid.UUID
	seen := map[uuid.UUID]bool{}
	add := func(ids []uuid.UUID) {
		for _, id := range ids {
			if id == uuid.Nil || seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, id)
		}
	}
	add(o.MachineScopes)
	for _, t := range o.Tenancies {
		add([]uuid.UUID{t.TenantID})
	}
	return out
}

// unresponsiveRows is the number of legacy grant rows the window-close
// arm is expected to release for these members: one per legacy sub they
// hold, doubled for a multi-tenant grant pair. It is the baseline the
// retained count is measured against.
func unresponsiveRows(_ TenantCut, unresponsive []MemberSplit) int {
	total := 0
	for _, m := range unresponsive {
		if len(m.LegacySubs) > 0 {
			total++
		}
	}
	return total
}

// finishRecord is the single write point for a cutover record. It
// validates the shape against the ruled format before the record joins
// the campaign log, because a record that violates its own format is
// worse than a missing one — it looks like evidence.
func finishRecord(_ Deps, r *CutoverRecord) error {
	if !r.RosterSource.Valid() {
		return fmt.Errorf("%w: record for %q carries roster source %q outside the closed enum", ErrOrderRefused, r.TenantSlug, r.RosterSource)
	}
	if !r.TerminalState.Valid() {
		return fmt.Errorf("%w: record for %q carries terminal state %q outside the closed enum", ErrOrderRefused, r.TenantSlug, r.TerminalState)
	}
	if r.CampaignRunID == "" || r.TenantSlug == "" {
		return fmt.Errorf("%w: record for %q is missing its run id or tenancy slug", ErrOrderRefused, r.TenantSlug)
	}
	if !r.CutoverOpenedAt.Before(r.CutoverClosedAt) {
		return fmt.Errorf("%w: record for %q has a window that does not advance", ErrOrderRefused, r.TenantSlug)
	}
	if r.NoticeAttemptsMax != NoticeAttemptsMax || r.NoticeWindowDays != NoticeWindowDays {
		return fmt.Errorf("%w: record for %q pins a cadence the campaign did not run", ErrOrderRefused, r.TenantSlug)
	}
	// The counters must be internally consistent. The identities that
	// matter, because each one catches a distinct bookkeeping bug:
	//
	//   - suppressed + contacted + already-done == planned: every member
	//     of this tenancy is accounted for in EXACTLY ONE of the three
	//     buckets — their notice was withheld, their cadence ran, or
	//     they arrived already holding a terminal state and were never
	//     contacted. Nobody is counted twice and nobody is dropped,
	//     which is what makes contacts_planned a usable denominator.
	//   - attempted <= contacted * attempts: the window's contact
	//     budget cannot exceed what the cadence allows.
	//   - completed and unresponsive <= planned, and they are disjoint:
	//     a member cannot both have completed a ceremony and closed the
	//     window without one.
	if r.ContactsSuppressed+r.membersContacted+r.membersAlreadyDone != r.ContactsPlanned {
		return fmt.Errorf("%w: record for %q counts %d suppressed + %d contacted + %d already-terminal against %d planned — a member is double-counted or dropped",
			ErrOrderRefused, r.TenantSlug, r.ContactsSuppressed, r.membersContacted, r.membersAlreadyDone, r.ContactsPlanned)
	}
	if r.ContactsAttempted > r.membersContacted*NoticeAttemptsMax {
		return fmt.Errorf("%w: record for %q attempted %d contacts for %d contacted member(s) at %d attempts each",
			ErrOrderRefused, r.TenantSlug, r.ContactsAttempted, r.membersContacted, NoticeAttemptsMax)
	}
	if r.ContactsCompleted+r.ContactsUnresponsive > r.ContactsPlanned {
		return fmt.Errorf("%w: record for %q counts %d completed + %d unresponsive against %d planned",
			ErrOrderRefused, r.TenantSlug, r.ContactsCompleted, r.ContactsUnresponsive, r.ContactsPlanned)
	}
	// The census's measured flag must agree with the rest of the record,
	// because "not measured" and "measured zero" are different claims and
	// a record that cannot tell them apart is evidence of nothing. A
	// DEFERRED tenancy ran no window, so nothing is known; every other
	// terminal state closed a window, so a census was taken and its
	// population is this tenancy's own inventory.
	deferred := r.TerminalState == TerminalBlockedPendingTKT103a
	measured := r.ClosingCensus.MultiTenantUserIDs.Measured
	if deferred && measured {
		return fmt.Errorf("%w: record for %q is deferred but reports a measured census — nothing ran, so nothing is measured", ErrOrderRefused, r.TenantSlug)
	}
	if !deferred && !measured {
		return fmt.Errorf("%w: record for %q closes %q with no census measurement — a cut tenancy's closing census is the record's own evidence", ErrOrderRefused, r.TenantSlug, r.TerminalState)
	}
	if !r.ClosingCensus.MultiTenantUserIDs.Valid() {
		return fmt.Errorf("%w: record for %q reports a measured census over %d anchor(s) — a census with no population measures nothing", ErrOrderRefused, r.TenantSlug, r.ClosingCensus.MultiTenantUserIDs.AnchorsSampled)
	}
	// The sampled population IS the named inventory, so the census and the
	// contact counters have to agree. This is what stops a census from
	// quietly measuring a different population than the record accounts
	// for — and, with the AC-6 vacuity in mind, what makes
	// "contacts_planned = 2, anchors sampled = 0" impossible rather than
	// merely unlikely.
	if measured && r.ClosingCensus.MultiTenantUserIDs.AnchorsSampled != r.ContactsPlanned {
		return fmt.Errorf("%w: record for %q sampled %d anchor(s) against %d planned — the census measured a different population than the record accounts for", ErrOrderRefused, r.TenantSlug, r.ClosingCensus.MultiTenantUserIDs.AnchorsSampled, r.ContactsPlanned)
	}
	return nil
}
