package s5campaign

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/s5split"
)

// --- the closed vocabularies the record's enum fields draw on --------

// RosterSource is the closed two-value enum naming WHICH tenant-local
// surface a cut's contact list was read from, so tenant-locality is
// auditable from the record alone.
//
// The record must never carry the query text, SQL, a table path or a
// roster snapshot: a stored query naming the shared table with a
// cross-tenant group-by IS the forbidden map in query form, and a
// snapshot IS the map. The enum is the whole of what the record needs
// to be reproducible.
type RosterSource string

const (
	// RosterSourceTenantMembershipsScoped is the shared C-side grant
	// table read under one tenancy's SET LOCAL scope — the brownfield
	// population this migration exists to move.
	RosterSourceTenantMembershipsScoped RosterSource = "tenant_memberships_scoped"

	// RosterSourceTenantLocalDirectory is the tenancy's own already-
	// isolated roster (tenant_<slug>.memberships), for a tenancy whose
	// population arrived by a path other than the legacy grants.
	RosterSourceTenantLocalDirectory RosterSource = "tenant_local_directory"
)

// Valid reports whether the source is one of the two enum values. The
// record writer refuses anything else rather than storing an
// open-ended string.
func (r RosterSource) Valid() bool {
	return r == RosterSourceTenantMembershipsScoped || r == RosterSourceTenantLocalDirectory
}

// TerminalState is the closed three-value enum that makes "no indefinite
// stall" decidable by a rule rather than by an operator's patience.
//
// The record carries the enum ALONE: free-form reason text is where an
// operator names another tenancy, and the record outlives the operator.
// An operator's prose belongs in the tenant-local audit entry.
type TerminalState string

const (
	// TerminalComplete — every member of this tenancy reached a
	// terminal state and every legacy row the cut owns was released.
	TerminalComplete TerminalState = "complete"

	// TerminalCompleteWithRetainedLegacy — every member reached a
	// terminal state but at least one legacy row was NOT released, so
	// the closing census may read non-zero. The field pairing
	// (contacts_unresponsive, legacy_rows_retained) is what makes that
	// census explainable instead of alarming.
	TerminalCompleteWithRetainedLegacy TerminalState = "complete_with_retained_legacy"

	// TerminalBlockedPendingTKT103a — this tenancy's own roster names a
	// provider-kind membership and the approval seam would self-assert
	// an active (therefore bookable) membership. Nothing was contacted,
	// every contacts_* counter and every census field is zero, and the
	// humans in it are exactly where they were (denied by S2, anchor
	// retained, self-serve enrollment open per ADR-025 §4).
	TerminalBlockedPendingTKT103a TerminalState = "blocked_pending_tkt_103a"
)

// Valid reports whether the state is one of the three enum values.
func (t TerminalState) Valid() bool {
	switch t {
	case TerminalComplete, TerminalCompleteWithRetainedLegacy, TerminalBlockedPendingTKT103a:
		return true
	}
	return false
}

// --- the cadence, ruled (product, 2026-10-06) -----------------------

const (
	// NoticeAttemptsMax is the per-member attempt budget inside one
	// window: T+0, T+7, T+14. Three is the smallest count that
	// separates "never received" from "received and deferred" — one is
	// indistinguishable from a bounce, two from one attempt plus a
	// bounce. There is no fourth attempt at any interval and no
	// escalation.
	NoticeAttemptsMax = 3

	// NoticeWindowDays bounds the CAMPAIGN's obligation to chase. It
	// never bounds the human's eligibility to finish: ADR-025 §4 makes
	// registration succeed in every tenancy the participant joins, so
	// a member who enrolls after the window still holds a working
	// per-tenancy enrollment.
	NoticeWindowDays = 21
)

// noticeOffsets are the attempt days inside the window: T+0, T+7, T+14
// within a window that closes at T+21.
var noticeOffsets = [NoticeAttemptsMax]time.Duration{0, 7 * 24 * time.Hour, 14 * 24 * time.Hour}

// --- the cutover record: sixteen fields, no seventeenth -------------

// MultiTenantCensus is AC-6's first measurement — the one that had to be
// REWRITTEN, because the probe it was named after cannot fail on this
// venue (Supervisor DRI, 2026-10-06, on backend-testing's measured
// finding).
//
// The measured defect. The quoted probe
//
//	select user_id, count(distinct tenant_id) from public.memberships
//	group by user_id having count(distinct tenant_id) > 1
//
// returned ZERO ROWS with a known multi-tenant user_id seeded, in every
// session state the venue offers. 000011 gives public.memberships
// `USING (tenant_id = current_setting('app.current_tenant')::uuid)` with
// no is_b1_admin bypass (contrast public.opaque_records, which has one),
// so under isolation every visible row carries the scope's own
// tenant_id and the HAVING is unsatisfiable. Only a BYPASSRLS or superuser
// role could ever see a row — and the venue posture assertion forbids
// both — so the read was STRUCTURALLY ZERO, and a test asserting it zero
// was enforcing a vacuity as an invariant.
//
// What replaces it. The same question, asked per ANCHOR and sampled under
// EACH tenancy's own SET LOCAL, with the union computed OUTSIDE SQL. A
// union computed inside one statement is still one scope, so the sampling
// is genuinely per-scope and the arithmetic is the caller's; each sample
// is one transaction, one scope, read back and asserted (see
// ScopedCensusReader.Census).
//
// Three properties this type must preserve, each of which is why it is a
// struct and not an int:
//
//  1. It must be able to say NOT MEASURED. A tenancy whose window never
//     opened was never censused, and a record that renders that as "0"
//     asserts a measurement nobody took — the deferred tenancy's four
//     zeros were exactly that. `Measured` is therefore false on such a
//     record and finishRecord refuses any record whose measured flag and
//     terminal state disagree, so the two states cannot be confused by a
//     reader (or by a test) reading a zero.
//  2. It must carry a reading that CAN be non-zero, so a zero on a clean
//     fixture is a fact about the fixture. MaxAnchorTenancies is that
//     reading: the deepest tenancy spread any sampled anchor showed. A
//     census reader that regressed to the single-scope probe reports it
//     as 0 forever; the positive control seeds a cross-tenant anchor and
//     reads 2, then removes it and reads 0.
//  3. It must NOT carry the map. No anchor id, no tenancy id, no tenant
//     set — only three integers about a population this tenancy's own
//     inventory names. The union is counted and discarded inside the
//     reader; what survives is how DEEP it went, not who went where.
type MultiTenantCensus struct {
	// Measured is false when the campaign took no census for this
	// tenancy at all — the deferral path, where nothing ran and
	// therefore nothing is known. True means the reader sampled every
	// named anchor under every named scope.
	Measured bool `json:"measured"`

	// AnchorsSampled is how many of this tenancy's NAMED anchors were
	// sampled. It is bound to contacts_planned by finishRecord, so a
	// census claiming to have measured a population the record does not
	// account for is refused.
	AnchorsSampled int `json:"anchors_sampled"`

	// AnchorsMultiTenancy counts the sampled anchors holding grants in
	// MORE THAN ONE tenancy — AC-6's property, measured rather than
	// assumed. Zero on every record in a green campaign, non-zero on the
	// first one that leaves a cross-tenant grant behind.
	AnchorsMultiTenancy int `json:"anchors_multi_tenancy"`

	// MaxAnchorTenancies is the deepest tenancy spread any single
	// sampled anchor showed, saturating at 2 (past which the property is
	// already violated and the exact width buys nothing). It is the field
	// that makes the census falsifiable: the old probe reported 0 for
	// every anchor at every instant, this one reports 2 for an anchor
	// holding grants in two tenancies.
	MaxAnchorTenancies int `json:"max_anchor_tenancies"`
}

// Valid reports whether the measurement is internally coherent: either it
// sampled at least one anchor, or it claims no measurement at all.
func (m MultiTenantCensus) Valid() bool {
	return m.Measured == (m.AnchorsSampled > 0)
}

// CensusDepthLimit is the spread at which an anchor's tenancy count stops
// being interesting: the property AC-6 states is "more than one", and
// carrying the exact width of a wider spread would be carrying a tenancy
// count for no additional evidence.
const CensusDepthLimit = 2

// ClosingCensus is the census of one cut: AC-6's cross-tenant
// measurement plus the three remaining probes, each run under a scope.
//
// The three ints are run inside one tenancy's SET LOCAL, and they are
// intentionally NOT unioned across scopes: they are counts of rows, not of
// tenancies a human holds, and a per-scope reading is the honest scope for
// them. An unscoped public.memberships count reads zero whether or not
// rows survive (TKT-218b F4), which is why MultiTenantUserIDs is a real
// measurement and not a scoped aggregate.
type ClosingCensus struct {
	// MultiTenantUserIDs is AC-6's first probe, re-measured: per anchor,
	// per scope, unioned outside SQL. See MultiTenantCensus for why the
	// quoted global probe could not answer it and what replaced it.
	MultiTenantUserIDs MultiTenantCensus `json:"multi_tenant_user_ids"`

	// SharedSubs is AC-6's second probe, scoped.
	SharedSubs int `json:"shared_subs"`

	// VaultV1Rows is AC-6's third probe, scoped.
	VaultV1Rows int `json:"vault_v1_rows"`

	// TenantBoundUserIDs is the P5 erasure-hold probe, scoped.
	TenantBoundUserIDs int `json:"tenant_bound_user_ids"`
}

// CutoverRecord is the product of AC-1: one record per tenancy,
// written EXACTLY ONCE at that tenancy's terminal event, sixteen fields
// and no seventeenth.
//
// Why no per-member row: a record set that counts the same human twice
// across two tenancies is the human-to-tenancies map verbatim, because
// two records each saying "one of your tenancies has exactly one
// member" let an operator test a hypothesis about that member. Three
// properties kill the join instead: no key repeats across rows (the
// only shared value is the run label); the person key is absent at
// EVERY granularity (no member ids, emails, anchor ids, legacy subs,
// per-person outcomes); and the record is written once, at the terminal
// event, so no mid-window progress number exists to difference into
// per-member timelines. Summing these integers across tenancies counts
// tenancy-membership PAIRS with no person attached — cardinality without
// linkage.
type CutoverRecord struct {
	// CampaignRunID ties the record to a run so a tenancy cut under
	// one procedure build is distinguishable from one cut under
	// another. It is stamped into every tenant's audit_log, so it must
	// stay a bare label: it may not embed any sub, anchor id, email,
	// tenancy slug or tenant id (validateOrder refuses one that does).
	CampaignRunID string `json:"campaign_run_id"`

	// TenantSlug is self-labelling — a reader of the tenancy's own
	// record knows which cutover it is. NOT any other tenancy's slug,
	// id or display name, and NOT a count of other tenancies.
	TenantSlug string `json:"tenant_slug"`

	// RosterSource names which tenant-local surface the contact list
	// was read from.
	RosterSource RosterSource `json:"roster_source"`

	// ProviderMembersPresent is ONE boolean read from this tenancy's
	// own roster role column, feeding the approval gate. NOT the
	// provider count, names, emails, or anything about whether any of
	// them holds another tenancy.
	ProviderMembersPresent bool `json:"provider_members_present"`

	// ContactsPlanned is the denominator that makes every other number
	// interpretable and the anti-vacuity check: a count reading 0 for
	// two opposite reasons asserts nothing. NOT any breakdown of it,
	// by role, by outcome, or finer than "this tenancy's members".
	ContactsPlanned int `json:"contacts_planned"`

	// ContactsAttempted proves the window's contact budget was spent
	// rather than silently skipped. NOT per-person sends, timestamps or
	// outcomes.
	ContactsAttempted int `json:"contacts_attempted"`

	// ContactsCompleted derives from s5split.Result.TriplesCreated for
	// this tenancy's scope: the number of servability confirmations
	// obtained BEFORE any legacy row was released. NOT per-person
	// confirmation rows — those belong to the tenant-local audit trail
	// the procedure already writes.
	ContactsCompleted int `json:"contacts_completed"`

	// ContactsSuppressed is the members whose notice was withheld
	// because the anchor already carried this campaign's window bit.
	// NOT which anchor, how many notices that address received across
	// the campaign, or in what order — one bit, no multiplicity, no
	// tenancy.
	ContactsSuppressed int `json:"contacts_suppressed"`

	// ContactsUnresponsive is the terminal count of members the window
	// closed without. NOT their identities, emails, or subs — pairing
	// a retained row with anything is the correlator.
	ContactsUnresponsive int `json:"contacts_unresponsive"`

	// LegacyRowsRetained is the count of legacy rows the campaign did
	// NOT release at window close. Without it the closing census is
	// unreadable: a non-zero multi-tenant census and a tenancy where
	// nothing needed releasing look identical from the census alone.
	LegacyRowsRetained int `json:"legacy_rows_retained"`

	// CutoverOpenedAt is when this tenancy's window opened. NOT
	// per-attempt times, and NOT granularity fine enough to interleave
	// one human's activity across two tenancies.
	CutoverOpenedAt time.Time `json:"cutover_opened_at"`

	// CutoverClosedAt is when it closed — the terminal event the record
	// is written at.
	CutoverClosedAt time.Time `json:"cutover_closed_at"`

	// NoticeAttemptsMax pins which cadence revision governed this
	// tenancy, the same variant-distinguishability job
	// CampaignRunID does. NOT a per-member schedule.
	NoticeAttemptsMax int `json:"notice_attempts_max"`

	// NoticeWindowDays pins the window length under the same
	// variant-distinguishability job.
	NoticeWindowDays int `json:"notice_window_days"`

	// TerminalState is the closed enum above. NOT free-form reason
	// text, NOT an operator name.
	TerminalState TerminalState `json:"terminal_state"`

	// ClosingCensus is the four scoped ints.
	ClosingCensus ClosingCensus `json:"closing_census"`

	// membersContacted is an IN-MEMORY derivation the record's own
	// consistency check uses, not a seventeenth field: it is
	// unexported, untagged and absent from every serialization, so the
	// record stays at exactly sixteen.
	membersContacted int

	// membersAlreadyDone counts the members that arrived already
	// holding a terminal state, and so were never contacted. Same
	// reasoning: unexported, untagged, absent from every serialization.
	membersAlreadyDone int
}

// RFC3339 renders the record's timestamps the way the record format
// requires — RFC 3339, UTC — so a reader never has to guess the zone
// an instant was recorded in.
func (r CutoverRecord) RFC3339() (opened, closed string) {
	return r.CutoverOpenedAt.UTC().Format(time.RFC3339), r.CutoverClosedAt.UTC().Format(time.RFC3339)
}

// --- refusals -------------------------------------------------------

var (
	// ErrOrderRefused marks a fail-closed refusal on the campaign's own
	// input or gates: an invalid roster source, an unrunnable run id, a
	// roster that disagrees with the named inventory, or an order that
	// names nothing. No write is issued.
	ErrOrderRefused = errors.New("s5campaign: order refused")

	// ErrLegacyReleaseRefused marks the servability interlock refusing
	// to release a legacy row: the ceremony did not confirm, or the
	// procedure refused the plan. It is the property AC-5 exists to
	// prove, and it fires BEFORE the delete, never after.
	ErrLegacyReleaseRefused = errors.New("s5campaign: legacy release refused")
)

// --- the published tenant order --------------------------------------

// MemberSplit is one member of one tenancy's cut: the anchor that
// stays (routing + SMTP per ADR-025 §6), the legacy shared rows that
// go, and — when the member completed the fresh ceremony — the FRESH
// verifier envelope per tenancy.
//
// The verifier bytes arrive as INPUT. The campaign never mints a
// credential: in production they come from the human's own ceremony, in
// the rehearsal from the fixture. A member with no Tenancies completed
// no ceremony, which is exactly what makes them `unresponsive` and
// what routes their legacy rows to the window-close arm instead of the
// procedure's confirmation-gated release.
type MemberSplit struct {
	// AnchorID is the public.users row that survives the cut.
	AnchorID uuid.UUID

	// Email is the anchor's contact key. Normalized (the same fold the
	// ceremony uses) — an unnormalized value is refused rather than
	// repaired, because the procedure binds identity by email and a
	// silent fold here would be a second key derivation.
	Email string

	// Role is this tenancy's own role for this member, from the
	// tenant-local roster. Provider-kind roles feed the approval gate.
	Role string

	// LegacySubs are the shared rows this cut releases. Empty only for
	// a member with nothing to release.
	LegacySubs []string

	// Tenancies are the FRESH ceremonies this member completed. Zero
	// entries means the window closed with the member unresponsive.
	Tenancies []s5split.TenancySplit
}

// ProviderRole reports whether a role string is provider-kind. The two
// provider kinds are the org-member provider and the self-serve
// independent (authz.RoleProvider / authz.RoleIndependent); a consumer,
// a B2 role or a B1 role is not.
func ProviderRole(role string) bool {
	return role == "c.provider" || role == "c.independent"
}

// TenantCut is one tenancy's entry in the published order: the
// tenancy, where its roster is read from, and the named member
// inventory the campaign will cut.
//
// The inventory is NAMED, never discovered: deciding "who is in this
// tenancy" by querying for it would be the discovery read TKT-218b
// ruled is the correlator. The campaign cross-checks the named
// inventory against the tenancy's own scoped roster and refuses on any
// disagreement in either direction.
type TenantCut struct {
	// TenantID is the tenancy's directory id. Rendered by String only,
	// never interpolated raw.
	TenantID uuid.UUID

	// Slug is the tenancy's slug — the channel key the ceremony
	// resolves through.
	Slug string

	// Source names which tenant-local surface the roster is read from.
	Source RosterSource

	// Members is the named inventory, in contact order.
	Members []MemberSplit
}

// Order is the published campaign order: a run label plus the
// tenancies, one fully cut before the next opens.
type Order struct {
	// CampaignRunID is the bare label stamped into every participating
	// tenancy's audit_log. It may not embed a sub, anchor id, email,
	// tenancy slug or tenancy id.
	CampaignRunID string

	// Machine lists are the procedure's P4/P3 inputs, swept in ONE
	// call before any human row moves. They are campaign-owned tenant
	// ids (a public channel enumeration), never a human-to-tenancies
	// map.
	MachineScopes     []uuid.UUID
	VaultPurgeSubs    []string
	SeedDoubleSubs    []string
	SeedDoubleUserIDs []uuid.UUID

	// Tenancies is the published order. PublishOrder places
	// provider-containing tenancies LAST.
	Tenancies []TenantCut
}

// PublishOrder returns the order with provider-containing tenancies
// moved LAST, preserving the given relative order inside each group.
//
// The deferral unit is the TENANCY (product, 2026-10-06): there is no
// representable non-active initial state today, so a single provider
// cannot be parked — a campaign-supplied hook answering non-active
// makes the ceremony refuse with nothing written. Deferring whole
// tenancies keeps a provider-heavy tenancy from blocking every
// consumer-only tenancy's logins, and it is computable WITHOUT the
// forbidden map: "does this tenancy's own roster name a provider" is a
// tenant-local read, whereas deciding that a specific CONSUMER is safe
// to cut would need "is this human a provider elsewhere" — the lookup
// ADR-025 §8 forbids.
func PublishOrder(o Order) (Order, error) {
	out := o
	if err := validateOrder(o); err != nil {
		return Order{}, err
	}
	free := make([]TenantCut, 0, len(o.Tenancies))
	deferred := make([]TenantCut, 0, len(o.Tenancies))
	for _, t := range o.Tenancies {
		if tenantHasProvider(t) {
			deferred = append(deferred, t)
			continue
		}
		free = append(free, t)
	}
	out.Tenancies = append(free, deferred...)
	return out, nil
}

func tenantHasProvider(t TenantCut) bool {
	for _, m := range t.Members {
		if ProviderRole(m.Role) {
			return true
		}
	}
	return false
}

// validateOrder is the pure, DB-free input gate. It fails closed on
// every shape that would make the run prove nothing or record
// something a reader could align.
func validateOrder(o Order) error {
	if o.CampaignRunID == "" {
		return fmt.Errorf("%w: campaign run id is empty", ErrOrderRefused)
	}
	if len(o.Tenancies) == 0 {
		return fmt.Errorf("%w: order names no tenancy — refusing a vacuous campaign", ErrOrderRefused)
	}
	seenSlug := map[string]bool{}
	for i, t := range o.Tenancies {
		if t.TenantID == uuid.Nil {
			return fmt.Errorf("%w: tenancy %d has a nil id", ErrOrderRefused, i)
		}
		if t.Slug == "" {
			return fmt.Errorf("%w: tenancy %d has an empty slug", ErrOrderRefused, i)
		}
		if seenSlug[t.Slug] {
			return fmt.Errorf("%w: tenancy %q appears twice in the order", ErrOrderRefused, t.Slug)
		}
		seenSlug[t.Slug] = true
		if !t.Source.Valid() {
			return fmt.Errorf("%w: tenancy %q names roster source %q, which is outside the closed enum", ErrOrderRefused, t.Slug, t.Source)
		}
		if len(t.Members) == 0 {
			return fmt.Errorf("%w: tenancy %q names no members — refusing a vacuous cut", ErrOrderRefused, t.Slug)
		}
		seenMember := map[uuid.UUID]bool{}
		for j, m := range t.Members {
			if m.AnchorID == uuid.Nil {
				return fmt.Errorf("%w: tenancy %q member %d has a nil anchor id", ErrOrderRefused, t.Slug, j)
			}
			if seenMember[m.AnchorID] {
				return fmt.Errorf("%w: tenancy %q names anchor %s twice", ErrOrderRefused, t.Slug, m.AnchorID)
			}
			seenMember[m.AnchorID] = true
			if m.Email == "" {
				return fmt.Errorf("%w: tenancy %q member %d has no contact email", ErrOrderRefused, t.Slug, j)
			}
		}
	}
	if leak := orderRunIDLeak(o); leak != "" {
		return fmt.Errorf("%w: campaign run id %q embeds %q — a run id is a label and never carries a sub, an anchor id, an email or a tenancy", ErrOrderRefused, o.CampaignRunID, leak)
	}
	return nil
}

// orderRunIDLeak returns the first order-named value the campaign run
// id embeds. The same constraint s5split enforces on its own run id
// transfers verbatim, because the id is stamped into every
// participating tenancy's audit_log: a leaky label plants the exact
// correlator ADR-025 §8 forbids into every tenancy at once.
func orderRunIDLeak(o Order) string {
	values := append([]string(nil), o.VaultPurgeSubs...)
	values = append(values, o.SeedDoubleSubs...)
	for _, id := range o.SeedDoubleUserIDs {
		values = append(values, id.String())
	}
	for _, id := range o.MachineScopes {
		values = append(values, id.String())
	}
	for _, t := range o.Tenancies {
		values = append(values, t.Slug, t.TenantID.String())
		for _, m := range t.Members {
			values = append(values, m.Email, m.AnchorID.String())
			values = append(values, m.LegacySubs...)
			for _, ts := range m.Tenancies {
				values = append(values, ts.Slug)
			}
		}
	}
	for _, v := range values {
		if v == "" {
			continue
		}
		if containsFold(o.CampaignRunID, v) {
			return v
		}
	}
	return ""
}

func containsFold(haystack, needle string) bool {
	return len(needle) > 0 && len(needle) <= len(haystack) &&
		indexFold(haystack, needle) >= 0
}

func indexFold(haystack, needle string) int {
	n := len(needle)
	for i := 0; i+n <= len(haystack); i++ {
		if equalFold(haystack[i:i+n], needle) {
			return i
		}
	}
	return -1
}

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if 'A' <= x && x <= 'Z' {
			x += 'a' - 'A'
		}
		if 'A' <= y && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

// --- the seams the driver runs on ------------------------------------

// SplitRunner is the procedure seam (s5split.Run). It is an interface
// so the servability interlock can be proven against a runner that
// refuses — the negative AC-5 exercises.
type SplitRunner interface {
	Run(ctx context.Context, p s5split.Plan) (*s5split.Result, error)
}

// RosterReader reads ONE tenancy's roster. Implementations MUST pin the
// read to the named tenancy: an implementation that can see another
// tenancy's rows is a human-to-tenancies map wearing a method.
type RosterReader interface {
	Read(ctx context.Context, tenantID uuid.UUID, slug string) ([]RosterMember, error)
}

// CensusRequest names what a census may read: the tenancy the census
// BELONGS to, the anchors this cut's inventory names, and the scopes the
// samples are drawn under.
//
// Both lists are NAMED, never discovered. The anchors come from the
// order's own inventory for the tenancy under test, and the scopes from
// the tenancies the same order names (its cuts plus its machine scopes),
// so a census discovers nothing about a tenancy the campaign was not
// already told about. That is the line TKT-218b drew — "a discovery read
// IS the correlator" — and the census stays on the named side of it.
//
// The scopes are deliberately MORE than one, and that is the whole change
// from the reader's previous single-scope form: a cross-tenant property
// cannot be observed from inside any one tenancy's isolation, so the
// samples have to come from each tenancy's own scope and be joined by the
// caller.
type CensusRequest struct {
	// TenantID is the tenancy this census belongs to — the record's own
	// tenancy, and the scope its three scoped probes run under. It is
	// never taken from the sample list's contents: a census taken under
	// another tenancy's scope is not this tenancy's census.
	TenantID uuid.UUID

	// Slug is that tenancy's slug, carried for error messages that must
	// stay tenancy-local. It is never interpolated into SQL.
	Slug string

	// Anchors are this cut's named members. Empty is REFUSED by the
	// reader rather than reported as a census of nothing: a measurement
	// with no population is a measured zero wearing a suit.
	Anchors []uuid.UUID

	// Scopes are the tenancies to sample under, each in its own
	// transaction. Empty is refused for the same reason. Duplicates are
	// collapsed by the caller; the reader trusts the order it is given
	// and asserts every sampled tenant_id equals the scope it was taken
	// under.
	Scopes []uuid.UUID
}

// CensusReader runs the closing census for ONE tenancy: the cross-tenant
// measurement sampled per scope, plus the three scoped probes.
type CensusReader interface {
	Census(ctx context.Context, req CensusRequest) (ClosingCensus, error)
}

// ApprovalProbe answers TKT-103a's unblock condition for one tenancy:
// is the approval seam wired such that this tenancy's provider
// memberships would NOT be written active on arrival?
type ApprovalProbe interface {
	ProviderApprovalWired(ctx context.Context, tenantID uuid.UUID, roles []string) (bool, error)
}

// LegacyGrantPurger releases the legacy C-side grant rows of members
// who completed no ceremony. See PurgeRequest for the adjudication
// this arm implements and the boundary it must not cross.
type LegacyGrantPurger interface {
	PurgeUnconfirmed(ctx context.Context, req PurgeRequest) (int, error)
}

// Deps wires the driver. Nothing here is a database handle: the driver
// holds no SQL of its own beyond queries.go, and every reader/writer
// it touches is a seam, so the campaign's structure is testable without
// a venue and so an interceptor can refuse any of them.
type Deps struct {
	Split      SplitRunner
	Roster     RosterReader
	Census     CensusReader
	Approval   ApprovalProbe
	Purger     LegacyGrantPurger
	Notifier   Notifier
	Suppressor Suppressor
	Now        func() time.Time
}

func (d Deps) clock() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now().UTC()
}

func (d Deps) check() error {
	switch {
	case d.Split == nil:
		return fmt.Errorf("s5campaign: split runner seam is nil")
	case d.Roster == nil:
		return fmt.Errorf("s5campaign: roster reader seam is nil")
	case d.Census == nil:
		return fmt.Errorf("s5campaign: census reader seam is nil")
	case d.Approval == nil:
		return fmt.Errorf("s5campaign: approval probe seam is nil")
	case d.Purger == nil:
		return fmt.Errorf("s5campaign: legacy grant purger seam is nil")
	case d.Notifier == nil:
		return fmt.Errorf("s5campaign: notifier seam is nil")
	case d.Suppressor == nil:
		return fmt.Errorf("s5campaign: suppressor seam is nil")
	}
	return nil
}

// --- the result ------------------------------------------------------

// TenantResult is the campaign's per-tenancy outcome: the record it
// wrote plus the member terminal states the record deliberately does
// NOT hold. The counts are enough for the record; the per-anchor
// states exist only in memory for the duration of the cut and are
// dropped with the roster.
type TenantResult struct {
	Record  CutoverRecord
	Contact int
}

// Result is the campaign run's structured report.
type Result struct {
	CampaignRunID string
	// Records is one record per tenancy, in the order the campaign cut
	// them — appended to the campaign log AC-1 designates.
	Records []CutoverRecord
	// MachinePurged reports the machine phase's shared row count, so a
	// run that touched no human row is distinguishable from one that
	// touched nothing at all.
	MachinePurged int
	// NoticesSent counts tenancy-silent notices actually emitted. Two
	// notices at ONE anchor inside one window is the disclosure this
	// count exists to bound.
	NoticesSent int
}
