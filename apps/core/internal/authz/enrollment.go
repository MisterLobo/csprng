package authz

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/policy"
)

// Enrollment completion (TKT-102; behavior switched to per-tenant
// identity by TKT-141 Slice 2 / ADR-025): every signup path yields a
// tenant-scoped identity + membership/role + OPAQUE verifier, inside
// the server-resolved tenant channel (or the Independent's own `ind_`
// scope).
//
// Background: TKT-101 proved the orphan class — a self-enrolled
// customer carried a nil-tenant OPAQUE record plus zero users/membership
// rows, so every login denied at the tenant gate before any verifier
// check. The root cause was structural: OPAQUE enroll was the ONLY
// write, and no unit ever created the identity. This file is that unit:
// resolution precedes credential (the scope determines keys, roles, and
// gating), and the triple is written through idempotent steps so
// crash-retry resumes instead of forking.
//
// TKT-141 S2 — WHAT CHANGED, AND WHY (the full reasoning is in the
// ticket's Decision log, 2026-09-27 rows):
//
//  1. The cross-attach deny is GONE. The same email enrolling in a
//     second tenant is an ordinary success with a DISTINCT identity,
//     credential, `sub` and user id (ADR-025:105, :115 — "no
//     cross-tenant 'user already exists' denial for C-side enrollment").
//     This is the rule TKT-102 was reopened for. What survives is the
//     per-TENANT guard: one identity in one tenant has one credential,
//     so re-presenting different verifier bytes for an established
//     tenant identity is still a clobber denial (see
//     TenantIdentityStore.EnsureIdentity).
//  2. The triple is written TENANT-SIDE (tenant.users / tenant.ident /
//     tenant.memberships, the Slice 1 tables), not into public. The
//     C-side path therefore no longer writes `public.opaque_records`:
//     a global record keyed by the email/tag would be the shared `sub`
//     ADR-025 forbids, and writing both stores would be the
//     dual-authority class :111 bans. `deps.Records` / `deps.Members`
//     are NOT consulted on this path any more (the shared regime keeps
//     them for B1/ops + the legacy rows S5 splits).
//  3. The ANCHOR write stays (public.users `email_lookup` /
//     `encrypted_email`) because the anchor is the routing + SMTP key
//     (ADR-025 §6). It is keyed by email, so the same human's second
//     tenant converges on ONE anchor row with no denial — which is what
//     makes the removed cross-attach deny a non-event instead of a new
//     "already anchored" oracle. The anchor row is no longer the
//     identity: see EnrollmentOutcome.TenantUserID.
//  4. Every audience resolves a TenantChannel first (consumer: app
//     slug; org_provider: app slug + invite token; independent: the
//     deterministic `ind_` scope). Tenancy is always server-derived
//     and server-resolved; UUIDs never cross the client boundary.
//
// Audience table (TKT-102, still enforced):
//   - consumer     → `c.consumer` membership in the app-slug-resolved tid.
//   - independent  → new `ind_` scope + `c.independent` membership +
//     individual-subscription shape (per
//     docs/architecture/independent-provider-model.md).
//   - org_provider → invite token only (TKT-044/050 invite-only stands);
//     without a valid token the submission attaches nowhere. The token
//     is a TENANT invitation (ADR-025:69) consumed through
//     TenantIdentityStore.AcceptTenantInvitation.
//
// Boundary rules (structural, pinned by test):
//   - Roles never come from the client: EnrollmentRequest carries no
//     role field, and every role in the outcome is a server constant
//     (RoleConsumer / RoleIndependent) or the server-stored tenant
//     invite row's role. A reflect test pins the absence of role/tenant
//     fields on the request struct.
//   - Slug outside / tid inside: the client sends an app slug; the
//     server resolves slug→tid; UUIDs never cross the boundary. The
//     outcome's TenantID is server-side only (audit/wiring), never a
//     client input.
//   - No enumeration: unknown slug, inactive slug, unknown/expired/
//     consumed/mismatched invite, credential-bytes conflicts, and
//     clobber attempts ALL collapse onto ErrEnrollmentDenied with a
//     single message — a probe learns nothing beyond "denied", and in
//     particular nothing about the subject's OTHER tenants
//     (ADR-025:35 unlinkability). The ONE distinct exception is
//     ErrEmailAlreadyTaken (TKT-331i user ruling): a second,
//     different-credential identity presenting an email whose
//     (tenant, blind tag) identity is already established in THIS
//     tenant is refused with that named shape instead of the generic
//     denial, so the legitimate second attempt is visible as a
//     conflict rather than hidden as a miss. Same-credential repeats
//     stay idempotent successes and are never this error.
//
// Normalization (TKT-102's rule, unchanged): the unit stores
// NormalizeEmail(email) (TrimSpace+ToLower) as the anchor's lookup key
// input and as the invite-row binding value. The tenant-local
// identifier is a FRESH random value per ceremony (NewTenantLoginID),
// so the email fold never applies to it and the TKT-100 email-shaped
// fold in the record path cannot reach a tenant identity.
//
// Transactionality: the tenant ceremony is ONE store call
// (EnsureIdentity / AcceptTenantInvitation) whose implementation owns
// its transaction (the Bun adapter runs users → ident → memberships in
// one tx; see tenant_identity_bun.go). The anchor write is a separate
// step because it targets a different schema and is idempotent on its
// own (routing + SMTP, not identity). Rejected: a compensating saga
// (all rows share one Postgres, so idempotent retry covers the failure
// mode a single tx plus retry already handles).
//
// Out of scope (explicitly NOT here): vertical policy engine, approval
// workflow, admin-console inbox (TKT-103 — this file exposes only the
// MembershipStatusHook seam); backfilling TKT-101's orphan rows
// (separate one-off re-enrollment, never auto-backfill); the
// channel-scoped VERIFIER READ and the `public.opaque_records`
// demotion (S3, security DRI — ADR-025:109, :111); per-tenant
// password rotation/recovery (ADR-025:119, Deferred); real
// SMTP/vendor email delivery.
//
// Residual — no email-ownership proof: enrollment does not prove the
// presenter controls the email (no verification loop until TKT-099).
// The unit therefore guards ESTABLISHED identities per tenant against
// credential clobber, while a first ceremony in a tenant is first-claim.
// Invite-email binding constrains the provider paths; the consumer
// path stays self-serve per the audience table.

// Enrollment errors. Handlers map these onto the enrollment surface;
// the messages are deliberately generic — they carry no email, slug,
// token, tenant, or reason-site information, so every deny path is
// indistinguishable on the wire. ErrEmailAlreadyTaken is the one
// named exception: its message names the conflict class only, never
// the address or the tenant.
var (
	// ErrEnrollmentDenied is the single generic denial every deny
	// path collapses onto (unknown/inactive slug, missing/invalid
	// invite, credential-bytes conflict, clobber attempt).
	// A probe learns nothing beyond "denied" (no tenant or token
	// oracle) — and, since S2, nothing about the subject's OTHER
	// tenancies either: the same email in another tenant is an
	// ordinary success, so no deny here can mean "you exist
	// elsewhere" (ADR-025:35).
	ErrEnrollmentDenied = errors.New("authz: enrollment denied")

	// ErrEnrollmentInvalid marks public-shape violations (malformed
	// email, empty/overlong record bytes, unknown audience, missing
	// consumer slug). The shape is public knowledge, so rejecting it
	// leaks nothing — mirroring ErrInvalidSub's contract.
	ErrEnrollmentInvalid = errors.New("authz: invalid enrollment request")

	// ErrEnrollmentUnavailable marks store outages (fail-closed).
	// An outage must never masquerade as a denial — mirroring
	// ErrRecordStoreUnavailable's contract.
	ErrEnrollmentUnavailable = errors.New("authz: enrollment unavailable")

	// ErrEnrollmentPendingApproval is the TKT-103 seam signal: the
	// MembershipStatusHook returned a non-active initial state and
	// the approval engine that would drive it is not wired yet.
	// Nothing is written when this fires. TKT-103 owns its wire
	// mapping and the pending-state storage/transitions.
	ErrEnrollmentPendingApproval = errors.New("authz: enrollment pending approval")

	// ErrEmailAlreadyTaken is the distinct cross-identity refusal
	// (TKT-331i user ruling): the presented email's (tenant, blind
	// tag) identity is ALREADY established in this tenant under a
	// DIFFERENT credential (subject), so this second identity is
	// refused with a named conflict instead of the generic denial —
	// never silent success (converging onto the first identity) and
	// never the generic invite miss (which would hide the duplicate
	// from the legitimate second attempt). Same-credential repeats
	// of the same identity are idempotent resumes and never return
	// this. Scoped per tenant: the same email in ANOTHER tenant is
	// an ordinary fresh success (ADR-025:105), never this error.
	// No invite/token row is consumed when this fires (the ceremony
	// refuses before any consume step). Handlers map it onto gRPC
	// AlreadyExists ("email is already taken") → HTTP 409.
	ErrEmailAlreadyTaken = errors.New("authz: email is already taken")
)

// MaxOpaqueRecordBytes mirrors the migration's
// opaque_records_record_len_chk (000005: octet_length(record) BETWEEN
// 1 AND 8192, spike-interim storage guard per ADR-017). Enrollment
// rejects empty/overlong envelopes fail-fast as ErrEnrollmentInvalid
// so the unit, the in-memory double, and the SQL CHECK agree without
// a round trip.
const MaxOpaqueRecordBytes = 8192

// MaxEnrollmentEmailLen mirrors journey.ValidateEmail's 254-char cap.
// The check lives here (rather than reusing journey's) because
// journey imports authz — sharing would be an import cycle. The two
// rules are intentionally identical in effect; if journey's changes,
// this comment's pointer (and the table test below) must be revisited.
const MaxEnrollmentEmailLen = 254

// EnrollmentAudience is the server-resolved signup class. The value
// arrives from server-side entry context (which app/form/route
// accepted the submission) — NEVER from a client field. Unknown
// values deny as ErrEnrollmentInvalid.
type EnrollmentAudience string

const (
	// AudienceConsumer is the self-serve consumer path: app slug →
	// tid, `c.consumer` membership.
	AudienceConsumer EnrollmentAudience = "consumer"
	// AudienceIndependent is the Independent-provider path:
	// self-serve only (unregulated); `c.independent` membership in a
	// new `ind_` scope. Invites are B2-admin-issued and always
	// tenant-attaching, so no invite kind exists for this path — a
	// token presented here is ignored (never consumed), exactly like
	// the consumer path.
	AudienceIndependent EnrollmentAudience = "independent"
	// AudienceOrgProvider is the org-managed provider path: invite
	// token only; no token attaches nowhere.
	AudienceOrgProvider EnrollmentAudience = "org_provider"
)

// IsValid reports whether a is a known audience.
func (a EnrollmentAudience) IsValid() bool {
	switch a {
	case AudienceConsumer, AudienceIndependent, AudienceOrgProvider:
		return true
	default:
		return false
	}
}

// InviteEntitlement is the server-side reading of a valid invite
// token. Invites are B2-admin-issued and ALWAYS tenant-attaching:
// every entitlement binds the enrollee into the inviting tenant
// with the invite row's role — there is no platform-issued
// entitlement kind (the superseded tenant-attach vs
// independent-creation generalization is collapsed; TKT-103 owns
// the kind column for tenant-attach invite validation). Every
// field is server-stored (invite row) — nothing here is
// caller-presented. Email is the bound address under the
// NormalizeEmail fold; enrollment denies on mismatch.
type InviteEntitlement struct {
	TenantID uuid.UUID // the inviting tenant; never Nil
	Role     Role      // server-stored invite role
	Email    string    // bound email, normalized
}

// IndependentScope is the minted `ind_` scope descriptor for an
// Independent enrollment (per independent-provider-model.md §§2–4):
// one schema per solo provider, disjoint `provider:`-namespaced scope
// id, same envelope shape as an org without a second key hierarchy.
type IndependentScope struct {
	// ProviderID is the server-minted opaque provider id (p_…).
	// Deterministic per human (see scopeForAnchor) so retries and
	// replays converge instead of minting parallel scopes.
	ProviderID string
	// ScopeID is the membership/record TenantID: a v5 UUID over the
	// disjoint namespace, so it can never collide with a random v4
	// tenant UUID (collision ≈ 2⁻¹²²) and needs no central allocator.
	ScopeID uuid.UUID
	// SchemaName is the `ind_<providerID>` schema the provider owns.
	SchemaName string
	// SubscriptionKind is the individual-subscription shape marker
	// ("individual") the billing/monetization layer drives. The
	// subscription provisioning itself is out of scope; this field
	// is the seam it reads.
	SubscriptionKind string
}

// IndependentSubscriptionIndividual is the only subscription kind
// enrollment emits (per monetization.md: independents take the
// individual tier, 0% session fee).
const IndependentSubscriptionIndividual = "individual"

// independentScopeNamespace is the v5 purpose string partitioning
// independent scope ids from every other UUID use. Changing it forks
// every existing scope — it is frozen by the same rule as claim
// names.
const independentScopeNamespace = "csprng-independent-scope:"

// scopeForAnchor derives the deterministic Independent scope for one
// human: provider id from the sha256 of the namespaced ANCHOR row id
// (12 base64url chars, opaque), scope id as v5 over the same
// namespace, schema ind_<providerID>.
//
// TKT-141 S2: the input used to be the shared identity id; the shared
// identity is gone for C-side, so the ceremony keys on the ANCHOR row
// id instead — the pre-existing per-email key that predates every
// identity model and is exactly as stable. Determinism is
// load-bearing for the same reason as before: a retry after a partial
// failure must re-derive the SAME scope, not mint a second one (the
// orphan class TKT-101 closed). The scope is a function of the human
// and nothing else, so it carries no cross-tenant signal.
//
// Constraint (unchanged, still recorded): one human owns one
// independent scope; a human with two independent practices uses two
// logins (two emails) until multi-practice lands (future).
func scopeForAnchor(anchorID uuid.UUID) IndependentScope {
	sum := sha256.Sum256([]byte(independentScopeNamespace + anchorID.String()))
	providerID := "p_" + base64.RawURLEncoding.EncodeToString(sum[:9])
	scopeID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(independentScopeNamespace+anchorID.String()))
	return IndependentScope{
		ProviderID:       providerID,
		ScopeID:          scopeID,
		SchemaName:       "ind_" + providerID,
		SubscriptionKind: IndependentSubscriptionIndividual,
	}
}

// IndependentChannel returns the deterministic Independent tenant
// channel for one anchor row id (TKT-335): the same channel shape
// Enroll builds for the AudienceIndependent path (enrollment.go:1260),
// exported so the login legs — which derive their channel server-side
// and never receive it from the client — can address the `ind_` scope
// an independent enrollment created. Pure function of the anchor id:
// the scope derivation is deterministic per human (scopeForAnchor), so
// no directory row is needed and none is consulted.
func IndependentChannel(anchorID uuid.UUID) TenantChannel {
	sc := scopeForAnchor(anchorID)
	return TenantChannel{Slug: sc.SchemaName, TenantID: sc.ScopeID, Schema: sc.SchemaName}
}

// IndependentScopeIDForTest returns the deterministic Independent
// scope id for an ANCHOR row id (TEST HELPER, so a server-layer test can
// address the `ind_` channel a ceremony derived without duplicating the
// derivation).
func IndependentScopeIDForTest(anchorID uuid.UUID) uuid.UUID {
	return scopeForAnchor(anchorID).ScopeID
}

// IndependentProviderIDForTest returns the `p_…` provider id for an
// ANCHOR row id (TEST HELPER; see IndependentScopeIDForTest).
func IndependentProviderIDForTest(anchorID uuid.UUID) string {
	return scopeForAnchor(anchorID).ProviderID
}

// MembershipInitialState is the TKT-103 approval seam: the policy
// engine's answer to "in what state does this membership start?".
// Today the only wired state is active; TKT-103 will return
// non-active states with pending/rejected storage + transitions.
type MembershipInitialState struct {
	Active bool
	Reason string // audit note, e.g. "active"
	// Vertical is the tenancy's RESOLVED vertical when the
	// vertical-aware extension answered (TKT-103d); empty on the
	// default path. It is carried, never client-presented.
	Vertical policy.Vertical
}

// MembershipStatusHook is the seam TKT-103 drives: industry defaults,
// tenant-admin overrides, and B1 presets resolve here. Enrollment
// consults it after channel resolution and before any write; a
// non-active answer fails closed with ErrEnrollmentPendingApproval
// (nothing written) until TKT-103 wires the pending states.
type MembershipStatusHook interface {
	InitialState(ctx context.Context, tenantID uuid.UUID, role Role) (MembershipInitialState, error)
}

// VerticalAwareStatusHook is the opt-in extension of MembershipStatusHook:
// it resolves the membership's initial state from the EFFECTIVE requirement
// set rather than from the role alone. When EnrollmentDeps.Policy is
// non-nil AND the hook implements this interface, the org-provider path
// resolves the tenancy's requirement set (ResolveVerticalForTenancy)
// and consults this extension BEFORE the grant is written; otherwise
// the existing InitialState path is used unchanged.
type VerticalAwareStatusHook interface {
	InitialStateForRequirementSet(ctx context.Context, tenantID uuid.UUID, role Role, rs policy.RequirementSet) (MembershipInitialState, error)
}

// ActiveMembershipHook is the default hook: every membership starts
// active per current rules. Memberships are written active; pending
// states belong to TKT-103.
type ActiveMembershipHook struct{}

// InitialState always returns active. It never errors.
func (ActiveMembershipHook) InitialState(_ context.Context, _ uuid.UUID, _ Role) (MembershipInitialState, error) {
	return MembershipInitialState{Active: true, Reason: "active"}, nil
}

// MembershipStatusActive is the visibility value enrollment records
// on every written membership. TKT-103's discovery gating reads this
// vocabulary (bookable derives from approval, never self-asserted);
// no other value is produced by this slice.
const MembershipStatusActive = "active"

// ---------------------------------------------------------------------
// Store seams
// ---------------------------------------------------------------------

// UserDirectory is the enrollment-time user-row seam. It is deliberately
// SEPARATE from MembershipRepository: the repository is the read/grant
// contract the hot auth paths (mint/resolve) consume, and widening it
// with writes would couple every future repo impl (cached,
// read-replica) to provisioning. The directory owns creation only;
// tenancy reads stay on the repository. Production Bun adapters hit
// the same public.users table, so the two seams converge on one row.
type UserDirectory interface {
	// GetOrCreateUser returns the user row for the NORMALIZED email,
	// creating it when absent. created reports which happened.
	// Idempotent: concurrent/repeated calls for one folded email
	// converge on one row (UNIQUE on the normalized form + conflict
	// re-read in the Bun impl). Implementations MUST reject
	// non-normalized input (email != NormalizeEmail(email))
	// fail-closed — the fold must match enrollment or logins flap
	// per typed case (the TKT-100 rule).
	GetOrCreateUser(ctx context.Context, email string) (user User, created bool, err error)
}

// TenantResolution is ONE resolved directory row: the server-side
// tenant id AND the schema the row itself claims.
//
// Both halves are returned together on purpose (TKT-141 F3). The id is
// what a session is minted from; `schema_name` is what the row says
// its identity tables live in. The tenant isolation boundary is the
// SCHEMA (architecture.md:93), so a resolution that carries only the
// id forces every consumer to re-derive the schema from the
// client-presented slug — and never to notice that the stored row
// disagrees. `public.tenants.schema_name` is stored and indexed
// (000001_init.up.sql:32,41) precisely so the directory can be the
// authority; carrying it here is what lets ResolveTenantChannel
// cross-check instead of trust.
type TenantResolution struct {
	// ID is public.tenants.id for a tenant channel.
	ID uuid.UUID
	// SchemaName is the row's OWN schema_name, verbatim — never
	// recomputed. Empty is allowed here and only here: the resolver
	// compares it against the naming rule and denies on any
	// disagreement, including absence.
	SchemaName string
	// Slug is the row's OWN slug, verbatim (TKT-191). The slug-keyed
	// resolver does not read it — it already holds the routing hint and
	// cross-checks the schema against it — but the ID-keyed half of the
	// seam needs the row's slug to build a channel, and it must be the
	// row's value rather than anything a client presented.
	Slug string
	// Status is the row's OWN stored status, reported only for the
	// log-only `core.accept.resolve_row` diagnostic on the invite-accept
	// path (TKT-316o). It is NEVER used in an authorization decision —
	// the servability gate stays in the directory's status predicate —
	// and it is empty on a denied resolve (no row is disclosed).
	Status string
}

// TenantDirectory is the entry-channel slug seam: app slug (client
// routing hint) → the resolved row (tid + schema). Existence AND
// active status are checked together so unknown and inactive slugs
// deny indistinguishably — NO tenant-enumeration oracle. UUIDs never
// cross the boundary in either direction: input is a slug string,
// output a server-side UUID plus the row's own schema name.
type TenantDirectory interface {
	// ResolveTenant maps slug to its active tenant row. Unknown slug,
	// inactive (non-'active') status, and lookup failures that mean
	// "no such servable tenant" ALL surface as ErrEnrollmentDenied
	// with one message. Genuine outages surface as a non-Denied
	// error (fail-closed, never "unknown tenant").
	//
	// Implementations MUST return the row's stored `schema_name` in
	// TenantResolution.SchemaName, not a value derived from the slug:
	// the cross-check against the naming rule is the caller's, and it
	// is only meaningful if the directory reports the row, not a
	// recomputation of it (TKT-141 F3).
	//
	// `statuses` is optional and defaults to {'active'} — every
	// existing caller keeps the no-oracle active-only gate. Only
	// AcceptInvite's B1 branch passes {'active','pending_accept'} for
	// a tenant that still awaits first-admin acceptance (TKT-368b).
	ResolveTenant(ctx context.Context, slug string, statuses ...string) (TenantResolution, error)
}

// TenantIDDirectory is the ID-keyed half of the entry-channel seam:
// `tenants.id` → the resolved row, with the SAME no-oracle contract as
// TenantDirectory (unknown and inactive collapse onto the single generic
// ErrEnrollmentDenied, so presenting an id cannot enumerate tenants).
//
// It is an OPTIONAL capability, not a second method on TenantDirectory
// (the pii.go optional-capability pattern), for two reasons. Widening
// TenantDirectory would couple every existing directory implementation —
// and every test fake — to a door the slug-keyed enrollment paths never
// open. And a missing capability must fail CLOSED (ErrEnrollmentUnavailable,
// "this build cannot open an id-keyed channel") rather than fall back to
// the shared regime, which is the cross-regime fallback ADR-025:111 bans.
//
// TKT-191: this is what lets the transport carry a channel. The wire field
// is the opaque tenant id; the row behind it — slug and schema_name
// together — is what the channel is built from, so a client can name WHICH
// tenant and never WHAT schema.
type TenantIDDirectory interface {
	// ResolveTenantByID maps a tenant id to its active tenant row.
	// Implementations MUST report the row's own slug and schema_name
	// (same rule as ResolveTenant), and MUST gate on the frozen 'active'
	// status in the same query.
	ResolveTenantByID(ctx context.Context, id uuid.UUID) (TenantResolution, error)
}

// InviteDirectory is the invite-capability seam: token → entitlement.
// Invites are B2-admin-issued and always tenant-attaching — Consume
// is validate+mark in one atomic step (no lookup/consume TOCTOU): unknown, expired, consumed-by-other, and bound-email
// mismatch ALL collapse onto ErrEnrollmentDenied (no account/org
// enumeration — the TKT-050 safe-error rule). Consume is idempotent
// per (token, user): a retry by the same user replays the same
// entitlement (crash-retry resumes); any other user sees denied.
// The MEMBERSHIP write stays with the enrollment unit via
// Members.AssignRole (one writer, idempotent) — Consume only burns
// the capability.
type InviteDirectory interface {
	ConsumeInvite(ctx context.Context, token, email string, userID uuid.UUID, now time.Time) (InviteEntitlement, error)
}

// EnrollmentIdempotency is the double-submit guard seam: keyed replay
// of enrollment outcomes. Only SUCCESSES are stored — denials always
// recompute (state may have changed: a fresh token, a newly active
// tenant). Saves are best-effort (a lost save only loses replay, it
// never blocks enrollment — mirroring journey.storeOutcome).
type EnrollmentIdempotency interface {
	Load(ctx context.Context, op, key string) (*EnrollmentOutcome, error)
	Save(ctx context.Context, op, key string, out *EnrollmentOutcome) error
}

// ---------------------------------------------------------------------
// In-memory fakes (hermetic tests; production Bun adapters live in
// enrollment_bun.go — invites production wiring lands with TKT-103's
// token generalization, which owns the kind column)
// ---------------------------------------------------------------------

// InMemoryUserDirectory is the hermetic UserDirectory: folded-email →
// row, deterministic ids via NewID (default uuid.New), fakeable clock
// via Now (default time.Now UTC). Extra assertion helpers (Find,
// Count) live on the struct, NOT the interface, so production impls
// stay narrow.
type InMemoryUserDirectory struct {
	mu    sync.Mutex
	users map[string]User // NormalizeEmail(email) → row
	Now   func() time.Time
	NewID func() uuid.UUID
}

// NewInMemoryUserDirectory returns an empty directory.
func NewInMemoryUserDirectory() *InMemoryUserDirectory {
	return &InMemoryUserDirectory{users: make(map[string]User)}
}

func (d *InMemoryUserDirectory) clock() time.Time {
	if d != nil && d.Now != nil {
		return d.Now()
	}
	return time.Now().UTC()
}

func (d *InMemoryUserDirectory) mintID() uuid.UUID {
	if d != nil && d.NewID != nil {
		return d.NewID()
	}
	return uuid.New()
}

// GetOrCreateUser implements UserDirectory. Non-normalized input is
// rejected (contract enforcement); a folded email claimed twice
// returns the first row (first-claim wins — the pre-verification
// residual recorded in the file header).
func (d *InMemoryUserDirectory) GetOrCreateUser(_ context.Context, email string) (User, bool, error) {
	if d == nil {
		return User{}, false, fmt.Errorf("%w: no user directory", ErrEnrollmentUnavailable)
	}
	if email == "" || email != NormalizeEmail(email) {
		return User{}, false, fmt.Errorf("%w: email must be normalized", ErrEnrollmentInvalid)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if u, ok := d.users[email]; ok {
		return u, false, nil
	}
	now := d.clock()
	u := User{ID: d.mintID(), Email: email, CreatedAt: now, UpdatedAt: now}
	if d.users == nil {
		d.users = make(map[string]User)
	}
	d.users[email] = u
	return u, true, nil
}

// Find returns the row for the folded email (test assertion helper;
// NOT part of UserDirectory).
func (d *InMemoryUserDirectory) Find(email string) (User, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	u, ok := d.users[NormalizeEmail(email)]
	return u, ok
}

// SetEmailLookup implements UserLookupWriter: stores the TKT-127
// Transit HMAC tag on the row for userID. Idempotent (same tag
// rewrites cleanly). Unknown IDs and empty tags fail closed —
// the enrollment unit maps them onto Unavailable so a lost tag
// fill retries instead of denying the user.
func (d *InMemoryUserDirectory) SetEmailLookup(_ context.Context, userID uuid.UUID, tag string) error {
	if d == nil {
		return fmt.Errorf("%w: no user directory", ErrEnrollmentUnavailable)
	}
	if userID == uuid.Nil || tag == "" {
		return fmt.Errorf("%w: SetEmailLookup requires a user id and a non-empty tag", ErrEnrollmentInvalid)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for email, u := range d.users {
		if u.ID == userID {
			u.EmailLookup = tag
			d.users[email] = u
			return nil
		}
	}
	return fmt.Errorf("%w: unknown user for email_lookup fill", ErrEnrollmentUnavailable)
}

// SetEncryptedEmail implements EncryptedEmailWriter: stores the L3
// AES-GCM ciphertext on the row for userID. Fail-closed: empty
// ciphertext is never written (encrypt failure must abort, not
// leave an empty column).
func (d *InMemoryUserDirectory) SetEncryptedEmail(_ context.Context, userID uuid.UUID, ciphertext string) error {
	if d == nil {
		return fmt.Errorf("%w: no user directory", ErrEnrollmentUnavailable)
	}
	if userID == uuid.Nil || ciphertext == "" {
		return fmt.Errorf("%w: SetEncryptedEmail requires a user id and non-empty ciphertext", ErrEnrollmentInvalid)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for email, u := range d.users {
		if u.ID == userID {
			u.EncryptedEmail = ciphertext
			d.users[email] = u
			return nil
		}
	}
	return fmt.Errorf("%w: unknown user for encrypted_email fill", ErrEnrollmentUnavailable)
}

// Compile-time conformance: the in-memory directory persists the
// TKT-128 dual-write ciphertext (EncryptedEmailWriter seam).
var _ EncryptedEmailWriter = (*InMemoryUserDirectory)(nil)

// Compile-time conformance: the in-memory directory persists the
// TKT-127 dual-write tag (UserLookupWriter seam, see pii.go).
var _ UserLookupWriter = (*InMemoryUserDirectory)(nil)

// Count reports the row count (test assertion helper).
func (d *InMemoryUserDirectory) Count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.users)
}

// InMemoryTenantDirectory is the hermetic TenantDirectory: slug →
// {id, schema, active}. Resolve denies unknown and inactive
// identically.
type InMemoryTenantDirectory struct {
	mu            sync.Mutex
	ids           map[string]uuid.UUID
	schemas       map[string]string // the schema the ROW claims (TKT-141 F3)
	active        map[string]bool
	pendingAccept map[string]bool // status 'pending_accept' (invite-issued, not yet accepted)
	industries    map[uuid.UUID]string
	failAll       error
}

// NewInMemoryTenantDirectory returns an empty directory.
func NewInMemoryTenantDirectory() *InMemoryTenantDirectory {
	return &InMemoryTenantDirectory{
		ids:           make(map[string]uuid.UUID),
		schemas:       make(map[string]string),
		active:        make(map[string]bool),
		pendingAccept: make(map[string]bool),
	}
}

// SeedTenant registers slug → id with its active flag (active means
// servable: status 'active' in production terms) and the schema the
// naming rule gives that slug, so the fake agrees with a healthy
// production row by default.
//
// That agreement is a DEFAULT, not a tautology: SeedTenantRow is how
// a test states a row that DISAGREES with the rule (TKT-141 F3) — the
// only way the resolver's cross-check can be falsified hermetically.
func (d *InMemoryTenantDirectory) SeedTenant(slug string, id uuid.UUID, active bool) {
	d.SeedTenantRow(slug, id, active, ChannelSchemaName(slug))
}

// SeedTenantRow registers slug → the row exactly as stored, including
// the schema the row CLAIMS (test helper). A `schemaName` that
// disagrees with ChannelSchemaName(slug) is the F3 divergence: a
// hand-edited row, a legacy row, a provisioning bug, or a slug
// reassigned after a tenant deletion.
func (d *InMemoryTenantDirectory) SeedTenantRow(slug string, id uuid.UUID, active bool, schemaName string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ids == nil {
		d.ids = make(map[string]uuid.UUID)
		d.schemas = make(map[string]string)
		d.active = make(map[string]bool)
		d.pendingAccept = make(map[string]bool)
	}
	if d.pendingAccept == nil {
		d.pendingAccept = make(map[string]bool)
	}
	d.ids[slug] = id
	d.schemas[slug] = schemaName
	d.active[slug] = active
}

// SeedPendingAcceptTenant registers slug → id at status 'pending_accept'
// (provisioned, first-admin invite not yet accepted). It is the
// in-memory mirror of the B1 resolver's widened status set; the default
// ResolveTenant call still denies this row (TKT-368b).
func (d *InMemoryTenantDirectory) SeedPendingAcceptTenant(slug string, id uuid.UUID) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ids == nil {
		d.ids = make(map[string]uuid.UUID)
		d.schemas = make(map[string]string)
		d.active = make(map[string]bool)
		d.pendingAccept = make(map[string]bool)
	}
	if d.pendingAccept == nil {
		d.pendingAccept = make(map[string]bool)
	}
	d.ids[slug] = id
	d.schemas[slug] = ChannelSchemaName(slug)
	d.active[slug] = false
	d.pendingAccept[slug] = true
}

// FailAll arms a fail-closed outage (test helper).
func (d *InMemoryTenantDirectory) FailAll(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failAll = err
}

// SeedIndustry records the stored industry text for a tenancy id
// (test helper; the TKT-103d industryReader seam).
func (d *InMemoryTenantDirectory) SeedIndustry(id uuid.UUID, industry string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.industries == nil {
		d.industries = map[uuid.UUID]string{}
	}
	d.industries[id] = industry
}

// IndustryForTenant implements industryReader: it returns the seeded
// stored industry for the tenancy, or an error when the tenancy is
// unknown (unresolvable → refusal, never an empty list).
func (d *InMemoryTenantDirectory) IndustryForTenant(id uuid.UUID) (string, error) {
	if d == nil {
		return "", fmt.Errorf("%w: no tenant directory", ErrEnrollmentUnavailable)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.failAll != nil {
		return "", d.failAll
	}
	industry, ok := d.industries[id]
	if !ok {
		return "", fmt.Errorf("%w: unknown tenancy", ErrEnrollmentDenied)
	}
	return industry, nil
}

// ResolveTenant implements TenantDirectory. Unknown and non-allowed
// statuses collapse onto the single generic denial; the returned
// SchemaName is the seeded row's own value, never a recomputation.
func (d *InMemoryTenantDirectory) ResolveTenant(_ context.Context, slug string, statuses ...string) (TenantResolution, error) {
	if d == nil {
		return TenantResolution{}, fmt.Errorf("%w: no tenant directory", ErrEnrollmentUnavailable)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.failAll != nil {
		return TenantResolution{}, d.failAll
	}
	id, ok := d.ids[slug]
	if !ok {
		return TenantResolution{}, ErrEnrollmentDenied
	}
	status := "inactive"
	if d.active[slug] {
		status = enrollmentActiveTenantStatus
	} else if d.pendingAccept[slug] {
		status = inviteAcceptTenantStatus
	}
	permitted := false
	for _, s := range resolveTenantStatuses(statuses) {
		if s == status {
			permitted = true
			break
		}
	}
	if !permitted {
		return TenantResolution{}, ErrEnrollmentDenied
	}
	return TenantResolution{ID: id, SchemaName: d.schemas[slug], Slug: slug, Status: status}, nil
}

// ResolveTenantByID implements the optional TenantIDDirectory seam
// (TKT-191). Same no-oracle contract as ResolveTenant: an unknown id and
// an inactive row collapse onto the single generic denial, and the
// reported slug + schema are the ROW's own seeded values — the id-keyed
// resolver's F3 cross-check is only meaningful if the fake reports the
// row, exactly as the slug-keyed one.
func (d *InMemoryTenantDirectory) ResolveTenantByID(_ context.Context, id uuid.UUID) (TenantResolution, error) {
	if d == nil {
		return TenantResolution{}, fmt.Errorf("%w: no tenant directory", ErrEnrollmentUnavailable)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.failAll != nil {
		return TenantResolution{}, d.failAll
	}
	if id == uuid.Nil {
		return TenantResolution{}, ErrEnrollmentDenied
	}
	for slug, rowID := range d.ids {
		if rowID == id && d.active[slug] {
			return TenantResolution{ID: rowID, SchemaName: d.schemas[slug], Slug: slug}, nil
		}
	}
	return TenantResolution{}, ErrEnrollmentDenied
}

// InMemoryInviteDirectory is the hermetic InviteDirectory: token →
// {entitlement, expiresAt, consumedBy}. Times compare against the
// caller-passed now (fakeable, no clock field needed).
type InMemoryInviteDirectory struct {
	mu         sync.Mutex
	entitle    map[string]InviteEntitlement
	expires    map[string]time.Time
	consumedBy map[string]*uuid.UUID
}

// NewInMemoryInviteDirectory returns an empty directory.
func NewInMemoryInviteDirectory() *InMemoryInviteDirectory {
	return &InMemoryInviteDirectory{
		entitle:    make(map[string]InviteEntitlement),
		expires:    make(map[string]time.Time),
		consumedBy: make(map[string]*uuid.UUID),
	}
}

// SeedInvite registers a token with its entitlement and expiry. The
// bound email is normalized at seed so the store speaks the same
// fold as enrollment (contract: impls store/compare normalized).
func (d *InMemoryInviteDirectory) SeedInvite(token string, ent InviteEntitlement, expiresAt time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.entitle == nil {
		d.entitle = make(map[string]InviteEntitlement)
		d.expires = make(map[string]time.Time)
		d.consumedBy = make(map[string]*uuid.UUID)
	}
	ent.Email = NormalizeEmail(ent.Email)
	d.entitle[token] = ent
	d.expires[token] = expiresAt
}

// ConsumeInvite implements InviteDirectory: unknown, expired,
// consumed-by-other, and bound-email mismatch all deny identically.
// Consumed-by-me replays the entitlement (idempotent retry).
func (d *InMemoryInviteDirectory) ConsumeInvite(_ context.Context, token, email string, userID uuid.UUID, now time.Time) (InviteEntitlement, error) {
	if d == nil {
		return InviteEntitlement{}, fmt.Errorf("%w: no invite directory", ErrEnrollmentUnavailable)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	ent, ok := d.entitle[token]
	if !ok {
		return InviteEntitlement{}, ErrEnrollmentDenied
	}
	if !now.Before(d.expires[token]) {
		return InviteEntitlement{}, ErrEnrollmentDenied
	}
	if by := d.consumedBy[token]; by != nil {
		if *by != userID {
			return InviteEntitlement{}, ErrEnrollmentDenied
		}
		return ent, nil
	}
	if ent.Email != NormalizeEmail(email) {
		return InviteEntitlement{}, ErrEnrollmentDenied
	}
	uid := userID
	d.consumedBy[token] = &uid
	return ent, nil
}

// ConsumedBy reports which user consumed the token, if any (test
// helper; NOT part of InviteDirectory).
func (d *InMemoryInviteDirectory) ConsumedBy(token string) (*uuid.UUID, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	by, ok := d.consumedBy[token]
	if !ok || by == nil {
		return nil, false
	}
	uid := *by
	return &uid, true
}

// InMemoryEnrollmentIdempotency is the hermetic double-submit guard:
// (op, key) → outcome copy. Load-miss returns (nil, nil) like the
// journey replay (miss means first-time, never an error to the
// caller); Save is first-write-wins.
type InMemoryEnrollmentIdempotency struct {
	mu      sync.Mutex
	records map[string]*EnrollmentOutcome
}

// NewInMemoryEnrollmentIdempotency returns an empty guard.
func NewInMemoryEnrollmentIdempotency() *InMemoryEnrollmentIdempotency {
	return &InMemoryEnrollmentIdempotency{records: make(map[string]*EnrollmentOutcome)}
}

// Load implements EnrollmentIdempotency.
func (d *InMemoryEnrollmentIdempotency) Load(_ context.Context, op, key string) (*EnrollmentOutcome, error) {
	if d == nil {
		return nil, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if out, ok := d.records[op+"\x00"+key]; ok {
		return out.copy(), nil
	}
	return nil, nil
}

// Save implements EnrollmentIdempotency (first-write-wins).
func (d *InMemoryEnrollmentIdempotency) Save(_ context.Context, op, key string, out *EnrollmentOutcome) error {
	if d == nil || out == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	k := op + "\x00" + key
	if _, ok := d.records[k]; ok {
		return nil
	}
	if d.records == nil {
		d.records = make(map[string]*EnrollmentOutcome)
	}
	d.records[k] = out.copy()
	return nil
}

// ---------------------------------------------------------------------
// Request / outcome / deps
// ---------------------------------------------------------------------

// EnrollmentRequest is the enrollment input. NOTE the absent fields:
// no role, no tenant id — roles resolve server-side (constants or the
// invite row) and tenants resolve from the slug. A reflect test pins
// this absence so a future field cannot smuggle client authority in.
type EnrollmentRequest struct {
	// Email is the raw human-presented address; the unit normalizes
	// it (NormalizeEmail) and stores/keys the normalized form on
	// both sides.
	Email string
	// Audience is the SERVER-RESOLVED signup class (which entry
	// accepted the submission), never a client field value.
	Audience EnrollmentAudience
	// AppSlug is the client routing hint (slug outside); the server
	// resolves it to a tid and a tenant schema (tid inside). Consumer
	// and org-provider paths; the Independent path derives its own
	// synthetic `ind_` scope instead.
	AppSlug string
	// InviteToken is the bearer capability. Provider paths consume
	// it; the consumer path ignores it (never burns a capability on
	// the wrong path — the token stays valid for its real use).
	InviteToken string
	// Record is the OPAQUE envelope bytes (opaque to Core: stored +
	// served, never interpreted).
	Record []byte
	// IPHash is the server-derived source-IP hash for the anonymous
	// intake edge (TKT-050a). Opaque to the unit: carried onto the
	// solo routing audit event, never interpreted and never a routing
	// input — exactly like Record. Empty when the edge saw no source
	// (the edge limiter already denied the truly sourceless flood).
	IPHash string
	// IdempotencyKey is the optional client double-submit guard.
	IdempotencyKey string
}

// EnrollmentOutcome is the completed (or replayed) enrollment.
// TenantID/Scope are server-side wiring/audit values — the client
// receives only what the handler layer projects (never the UUID,
// per slug-outside/tid-inside).
//
// TKT-141 S2 SPLIT: the anchor key and the identity are now different
// things and this type says so.
//
//   - UserID is the ANCHOR row id (public.users) — the routing + SMTP
//     key (ADR-025 §6). It is per EMAIL, so it is identical across the
//     same human's tenancies and MUST NOT be used as a session
//     identity: doing so is the shared-identity bug this model
//     removes.
//   - TenantUserID is the TENANT-LOCAL identity id
//     (`tenant.users.id`) — the thing a session is minted from, and
//     distinct per tenant by construction (DeriveTenantUserID).
//   - LoginID is the fresh per-tenant `sub` (`tenant.ident.sub`)
//     presented on this tenant's door. It is the tenant's login
//     identifier and is never shared across tenants.
type EnrollmentOutcome struct {
	// UserID is the anchor row id — routing + SMTP, not identity.
	UserID uuid.UUID
	// TenantUserID is the tenant-local identity id for Channel's
	// tenant. Distinct from UserID and distinct across tenants.
	TenantUserID uuid.UUID
	// LoginID is the fresh tenant-local login identifier (the
	// per-tenant `sub`).
	LoginID string
	// Channel is the server-resolved tenant channel the identity was
	// materialized in. The caller (audit/wiring) may read it; it is
	// never echoed to the client as an authority.
	Channel          TenantChannel
	Email            string // normalized (the anchor key, never tenant-side)
	TenantID         uuid.UUID
	Role             Role
	MembershipStatus string // MembershipStatusActive (visibility hook TKT-103 reads)
	Independent      *IndependentScope
	Created          bool // false on idempotent replay/resume
}

// copy deep-copies the outcome (record-adjacent hygiene: callers can
// never retain the stored guard copy).
func (o *EnrollmentOutcome) copy() *EnrollmentOutcome {
	if o == nil {
		return nil
	}
	out := *o
	if o.Independent != nil {
		sc := *o.Independent
		out.Independent = &sc
	}
	return &out
}

// EnrollmentDeps wires the unit. Nil stores fail closed
// (ErrEnrollmentUnavailable — a missing seam must never read as a
// denial). Nil StatusHook selects ActiveMembershipHook. Nil Now
// selects time.Now UTC (tests pin it). Nil Idempotency disables
// keyed replay (natural replay still applies). Nil BlindIndex
// disables the TKT-127 dual-write (legacy plaintext-only rows —
// the pre-phase-3 behavior, byte-identical); non-nil enables it
// (tags computed via Transit BEFORE any write, fail-closed on
// HMAC error — never a row without its tag).
//
// TKT-141 S2 SEAM ROLES:
//
//   - TenantIdent is REQUIRED on every C-side path: it owns the
//     tenant ceremony (users + ident + memberships) and the
//     tenant-bound invite accept. Nil fails closed.
//   - Tenants resolves the channel (slug → tid + schema); the
//     consumer and org-provider paths require it.
//   - Invites (the GLOBAL InviteDirectory) is NOT consulted on the
//     C-side path any more: tenant-bound invites live in
//     `tenant.invitations` (ADR-025:69) and are consumed through
//     TenantIdent. The field stays because the shared/legacy wiring
//     (B1/ops + the rows S5 splits) still owns that store and TKT-103
//     owns its production adapter; leaving it out of the struct would
//     force a signature change on wiring this slice does not own.
//   - Members / Records are NOT consulted on the C-side path any more
//     (the tenant store owns both, and a global verifier record for a
//     C-side identity is the shared `sub` ADR-025:115 forbids). They
//     are retained for the shared regime and may be nil here.
type EnrollmentDeps struct {
	Users       UserDirectory
	Members     MembershipRepository
	Records     OpaqueRecordStore
	Tenants     TenantDirectory
	Invites     InviteDirectory
	TenantIdent TenantIdentityStore
	// Pending is the platform-global pending-invite store for the B1
	// first-admin accept branch (ADR-025:51). Required by AcceptInvite
	// (it decides the branch when no channel is presented); the
	// self-serve Enroll path does not read it.
	Pending    PendingAdminInviteStore
	StatusHook MembershipStatusHook
	// Policy is the OPTIONAL tenancy-bound policy engine (TKT-103d).
	// When non-nil AND StatusHook implements VerticalAwareStatusHook,
	// the org-provider path resolves the tenancy's requirement set and
	// consults the extension before the grant is written. When nil,
	// the ceremony behaves exactly as today (the existing InitialState
	// path, no vertical branch) — opt-in wiring, not a default change.
	Policy *policy.Engine
	// SoloAudit receives the routing decision for every
	// AudienceIndependent (solo) submission (TKT-050a AC2).
	// REQUIRED on the solo path: nil fails closed with
	// ErrEnrollmentUnavailable — a solo submission must never route
	// silently, and the consumer/org paths are unaffected (they never
	// consult this seam). The contract lives in solo_intake.go; the
	// adapter onto the landed availability.AuditSink lives in
	// availability (which imports authz, so the direction cannot be
	// reversed here).
	SoloAudit       SoloAuditSink
	Idempotency     EnrollmentIdempotency
	Now             func() time.Time
	BlindIndex      BlindIndexer
	EncryptedWriter EncryptedEmailWriter // TKT-128: L3 AES-GCM ciphertext dual-write
	Encryptor       EmailEncryptor       // TKT-128: L3 AES-GCM encryption (SMTP-boundary-only)
	// TKT-396 signed capability: EnrollmentCapability verifies the
	// auto-release token carried on req.InviteToken; CapabilityConsumer
	// enforces single-use. Both nil (the zero value in every existing
	// caller/test) keeps the ceremony byte-identical — the anchor
	// derivation below is the sole authority. A missing or failing seam
	// never creates a new denial class: it simply declines token
	// authority and keeps DeriveTenantUserID (fail closed).
	EnrollmentCapability CapabilityCodec
	CapabilityConsumer   CapabilityConsumer
}

func (d EnrollmentDeps) clock() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now().UTC()
}

func (d EnrollmentDeps) hook() MembershipStatusHook {
	if d.StatusHook != nil {
		return d.StatusHook
	}
	return ActiveMembershipHook{}
}

// validateEnrollmentEmail is the local email shape check. Local (not
// journey.ValidateEmail) because journey imports authz — sharing
// would cycle. Same effect by construction: trimmed input (the unit
// normalizes first), non-empty, ≤254 chars, no spaces, one @ with a
// dot past it. Deliverability is the mailer's job (TKT-099), not the
// unit's.
func validateEnrollmentEmail(email string) error {
	if email == "" || len(email) > MaxEnrollmentEmailLen || strings.Contains(email, " ") {
		return ErrEnrollmentInvalid
	}
	at := strings.Index(email, "@")
	if at < 1 || at == len(email)-1 || !strings.Contains(email[at+1:], ".") {
		return ErrEnrollmentInvalid
	}
	return nil
}

// validateEnrollmentSlug checks the consumer slug is a plausible
// routing hint before resolution. It deliberately does NOT enforce
// journey's frozen regex (owned by TKT-049 — forking it risks drift);
// the directory + DB CHECK own the canonical shape. Malformed here
// means "never a tenant" (empty/overlong/whitespace/uppercase), so
// ErrEnrollmentInvalid leaks nothing.
func validateEnrollmentSlug(slug string) error {
	if slug == "" || len(slug) > 64 {
		return ErrEnrollmentInvalid
	}
	for _, r := range slug {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
		case r == '-':
		default:
			return ErrEnrollmentInvalid
		}
	}
	return nil
}

// ---------------------------------------------------------------------
// Enroll — the unit
// ---------------------------------------------------------------------

// enrollmentIdemOp is the idempotency namespace for keyed replays.
const enrollmentIdemOp = "enrollment"

// Enroll completes one enrollment: resolve the entry channel → consult
// the approval seam → materialize the TENANT-scoped identity triple.
//
// Step order is load-bearing:
//  1. Validate shape (audience, email, record bytes) — public-shape
//     rejections (ErrEnrollmentInvalid) before any store touch.
//  2. Keyed replay: a stored success for the idempotency key
//     re-serves the identical outcome (double-submit safe).
//  3. Resolve the entry channel. The consumer and org-provider paths
//     resolve the channel FIRST (slug→tid + schema), so an
//     unknown/inactive slug denies having written nothing at all. The
//     Independent path needs its ANCHOR row first (its synthetic
//     `ind_` scope derives from the anchor id) and resolves its own
//     channel from that scope.
//  4. Approval seam: non-active initial states fail closed with
//     ErrEnrollmentPendingApproval (nothing further written).
//  5. Anchor row (idempotent GetOrCreateUser on the folded email) plus
//     the TKT-127 tag / TKT-128 ciphertext fills. The anchor is the
//     routing + SMTP key (ADR-025 §6) — NOT the identity.
//  6. Derive the tenant-local identity id from (anchor id, channel) and
//     mint a FRESH tenant-local login identifier.
//  7. Materialize the tenant ceremony: users + ident + memberships, in
//     that order, inside TenantIdentityStore (one transaction in the
//     Bun adapter). The org-provider path runs the tenant-bound INVITE
//     ACCEPT instead (validate + materialize + consume in one step),
//     which is also where its role comes from.
//
// Replay/resume rules (TKT-141 S2 — per TENANT, not per email):
//   - Established identity in THIS tenant, presented verifier bytes
//     equal: replay success (the same envelope resumes).
//   - Established identity in THIS tenant, different bytes: deny
//     (credential clobber — one identity, one credential).
//   - Re-run ceremony for the same human in this tenant (a fresh login
//     identifier, same derived id): equal bytes resume onto the
//     established identity; different bytes deny, because per-tenant
//     rotation/recovery is a separate surface (ADR-025:119) and must
//     not arrive as a silent overwrite of a live credential.
//   - The same email in ANOTHER tenant: an ordinary fresh success with
//     a distinct identity. There is no cross-attach deny and no
//     "established memberships elsewhere" heuristic — that rule
//     (enrollment.go's old step 6) is exactly what ADR-025:105/:115
//     reverses and TKT-102 was reopened for.
//
// Known residual (unchanged by S2): enrollment does not prove email
// ownership (no verification loop until TKT-099), so within a tenant
// the first ceremony is first-claim. The revoked-vs-absent distinction
// and per-tenant offboard/erasure (AC5) arrive with TKT-103's status
// model and S5's re-registration campaign, not here.
func Enroll(ctx context.Context, deps EnrollmentDeps, req EnrollmentRequest) (*EnrollmentOutcome, error) {
	now := deps.clock()

	if !req.Audience.IsValid() {
		return nil, ErrEnrollmentInvalid
	}
	email := NormalizeEmail(req.Email)
	if err := validateEnrollmentEmail(email); err != nil {
		return nil, err
	}
	if len(req.Record) == 0 || len(req.Record) > MaxOpaqueRecordBytes {
		return nil, ErrEnrollmentInvalid
	}
	if deps.Users == nil || deps.TenantIdent == nil {
		return nil, fmt.Errorf("%w: missing enrollment stores", ErrEnrollmentUnavailable)
	}

	if req.IdempotencyKey != "" && deps.Idempotency != nil {
		if hit, err := deps.Idempotency.Load(ctx, enrollmentIdemOp, req.IdempotencyKey); err == nil && hit != nil {
			out := hit.copy()
			out.Created = false
			return out, nil
		}
		// Load errors (or miss) mean first-time: never propagate a
		// guard failure as a denial (mirrors journey.replay).
	}

	// ---- TKT-127 dual-write pre-computation. ----
	// When a BlindIndexer is wired, the HMAC tag is computed FIRST
	// — before ANY store write — so a Transit failure aborts with
	// ErrEnrollmentUnavailable while nothing is written (never a row
	// without its tag: the fail-closed rule). The tag fills the
	// ANCHOR row's `email_lookup` (step 5b) — post-ADR-025 the anchor
	// owns blind-index routing, and NO tenant table carries a tag (a
	// per-tenant copy of the same HMAC would plant one value in N
	// schemas: a cross-tenant correlator at rest, ADR-025 §8). The
	// input is the already-normalized email — the same NormalizeEmail
	// fold the backfill CLI uses — so enrollment tags, backfill tags,
	// and login tags agree.
	var blindTag string
	if deps.BlindIndex != nil {
		tag, err := deps.BlindIndex.BlindIndexEmailLookup(ctx, email)
		if err != nil {
			return nil, fmt.Errorf("%w: blind index hmac: %v", ErrEnrollmentUnavailable, err)
		}
		if tag == "" {
			return nil, fmt.Errorf("%w: blind index returned empty tag", ErrEnrollmentUnavailable)
		}
		blindTag = tag
	}

	// ---- 3. Resolve the entry channel. ----
	var (
		ch   TenantChannel
		role Role
		ind  *IndependentScope
		uid  uuid.UUID
		user *User
	)
	needAnchorFirst := false
	switch req.Audience {
	case AudienceConsumer:
		resolved, err := ResolveTenantChannel(ctx, deps.Tenants, req.AppSlug)
		if err != nil {
			return nil, err
		}
		ch, role = resolved, RoleConsumer
		// A token on the consumer path is IGNORED, never consumed:
		// burning a capability on the wrong path would destroy its
		// real use. The token stays valid for the provider path.
	case AudienceOrgProvider:
		// TKT-050 09-12 rule: no token → queue/reject, never attach.
		// The denial is generic (identical to bad-token) and writes
		// nothing.
		if strings.TrimSpace(req.InviteToken) == "" {
			return nil, ErrEnrollmentDenied
		}
		// The org path is a TENANT channel too: the invite lives in
		// that tenant's `invitations` table and the role comes from
		// that row, so the channel must resolve before the consume.
		//
		// `role` STAYS ZERO on this branch, deliberately. The ceremony
		// below is handed to AcceptTenantInvitation, which binds the
		// invite row's role inside its own transaction — the row is the
		// only authority for it. Assigning a role here would be a
		// server guess at an authority the store owns, and a caller
		// who passed one would reintroduce client-supplied roles.
		resolved, err := ResolveTenantChannel(ctx, deps.Tenants, req.AppSlug)
		if err != nil {
			return nil, err
		}
		ch = resolved
	case AudienceIndependent:
		// Self-serve only: a token presented on this path is
		// IGNORED, never consumed (same wrong-path rule as the
		// consumer path — the capability stays valid for its real
		// tenant-attach use). The ANCHOR row is still needed first:
		// the deterministic per-human scope derives from the anchor
		// id, so it must exist before scope derivation below.
		needAnchorFirst = true
	}
	if needAnchorFirst {
		u, _, err := deps.Users.GetOrCreateUser(ctx, email)
		if err != nil {
			return nil, mapEnrollmentStoreError(err)
		}
		uid, user = u.ID, &u
		// Regulated vs unregulated is vertical policy (TKT-103) —
		// enrollment lands every Independent in the same `ind_` scope
		// discipline. The scope IS this path's tenant channel: its
		// schema is `ind_<providerID>` (rbac-rls.md §3.4).
		sc := scopeForAnchor(uid)
		ind = &sc
		ch = TenantChannel{Slug: sc.SchemaName, TenantID: sc.ScopeID, Schema: sc.SchemaName}
		role = RoleIndependent
	}

	// ---- 4. Approval seam (TKT-103 hook; active-only today). ----
	// The org path's role is unknown until its invite row is read, so
	// the seam is consulted here for the consumer and independent
	// paths; the org path consults the vertical-aware extension in
	// step 6/7, BEFORE AcceptTenantInvitation writes any grant (the
	// invite row's role is bound inside that transaction — the seam
	// consults with RoleProvider, the path's defining role, and a
	// non-active answer refuses with nothing written). The consumer
	// never resolves a requirement set (provider paths only), and the
	// independent path does not consult the seam for a release
	// decision: it has no tenancy, and its release happens at attach.
	if req.Audience != AudienceOrgProvider {
		st, err := deps.hook().InitialState(ctx, ch.TenantID, role)
		if err != nil {
			return nil, fmt.Errorf("%w: status hook: %v", ErrEnrollmentUnavailable, err)
		}
		if req.Audience == AudienceIndependent {
			// TKT-050a AC2: the solo routing decision is auditable —
			// exactly one record per submission, before the seam
			// answers, so both the active and the pending outcomes
			// are routed on the record. A missing sink fails closed:
			// the scope derivation above already ran, but nothing is
			// written and nothing is returned until the route is
			// recorded.
			//
			// TKT-103d §5: the record carries the tenancy's resolved
			// vertical, the effective requirement keys, and the
			// release reason. The independent path has no tenancy of
			// its own, so resolution runs only when the directory can
			// resolve this scope (the attach context); a resolution
			// failure records the no-tenancy refusal, never a release.
			if deps.SoloAudit == nil {
				return nil, fmt.Errorf("%w: solo audit sink is required", ErrEnrollmentUnavailable)
			}
			event := SoloRoutingEvent{
				Action:        SoloRoutingAction,
				Reason:        st.Reason,
				TenantID:      ch.TenantID.String(),
				IPHash:        req.IPHash,
				ReleaseReason: policy.ReleaseReasonNoTenancy,
			}
			if deps.Policy != nil {
				if reader, ok := deps.Tenants.(industryReader); ok {
					if v, rs, rerr := ResolveVerticalForTenancy(ch.TenantID, deps.Policy, reader); rerr == nil {
						event.Vertical = string(v)
						for _, req := range rs.Requirements {
							event.RequirementKeys = append(event.RequirementKeys, req.Key)
						}
						_, event.ReleaseReason = policy.ReleaseDecision(policy.ReleaseInput{Attached: true, Requirements: rs})
					}
				}
			}
			deps.SoloAudit.Record(event)
		}
		if !st.Active {
			return nil, ErrEnrollmentPendingApproval
		}
	}

	// ---- 5. Anchor row (consumer/org paths create here — AFTER
	// channel resolution, so unknown-slug denials write nothing). ----
	created := false
	if user == nil {
		u, wasCreated, err := deps.Users.GetOrCreateUser(ctx, email)
		if err != nil {
			return nil, mapEnrollmentStoreError(err)
		}
		uid, user, created = u.ID, &u, wasCreated
	}

	// ---- 5b. TKT-127 dual-write tag fill (ANCHOR only). ----
	// Single convergence point for both creation branches above: the
	// anchor row exists here (fresh or resumed), so the tag fill is
	// idempotent — a crash between creation and fill heals on retry
	// (existing row → fill), or via the idempotent backfill CLI. A
	// missing UserLookupWriter capability or a fill error fails closed
	// Unavailable (loud): the anchor is the routing key, and a routing
	// key without its tag is a row nobody can look up.
	if blindTag != "" {
		writer, ok := deps.Users.(UserLookupWriter)
		if !ok {
			return nil, fmt.Errorf("%w: user directory lacks email_lookup fill", ErrEnrollmentUnavailable)
		}
		if err := writer.SetEmailLookup(ctx, uid, blindTag); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrEnrollmentUnavailable, err)
		}
	}

	// ---- 5c. TKT-128 dual-write ciphertext fill. ----
	// Fail-closed: encrypt failure aborts the enrollment (never a
	// row with empty ciphertext); DB write failure logs the error
	// but still aborts so the caller knows the write did not converge.
	// The encryptor is separate from the blind-index service (L3 key
	// `pii-email`, separate rotation/audit); a nil encryptor selects
	// legacy plaintext-only behavior byte-for-byte.
	if deps.Encryptor != nil {
		ciphertext, err := deps.Encryptor.EncryptEmail(ctx, email)
		if err != nil {
			return nil, fmt.Errorf("%w: encrypted_email encrypt: %v", ErrEnrollmentUnavailable, err)
		}
		if ciphertext == "" {
			return nil, fmt.Errorf("%w: encrypted_email empty ciphertext", ErrEnrollmentUnavailable)
		}
		if writer, ok := deps.Users.(EncryptedEmailWriter); ok {
			if err := writer.SetEncryptedEmail(ctx, uid, ciphertext); err != nil {
				return nil, fmt.Errorf("%w: encrypted_email write: %v", ErrEnrollmentUnavailable, err)
			}
		} else if deps.EncryptedWriter != nil {
			if err := deps.EncryptedWriter.SetEncryptedEmail(ctx, uid, ciphertext); err != nil {
				return nil, fmt.Errorf("%w: encrypted_email write: %v", ErrEnrollmentUnavailable, err)
			}
		} else {
			return nil, fmt.Errorf("%w: user directory lacks encrypted_email fill", ErrEnrollmentUnavailable)
		}
	}

	// ---- 6/7. The tenant ceremony. ----
	// The tenant-local id is BOUND by the write-path helper: the sha
	// derivation of (tenant, blind tag) for a plain consumer, so every
	// new row shares ONE id with the auto-release row; the v5 (anchor,
	// channel) derivation survives only as its no-tag legacy fallback.
	// The login identifier is FRESH per ceremony so two tenancies of
	// the same human share nothing (ADR-025:29, :67).
	tenantUserID, err := bindEnrollmentUserID(uid, ch, blindTag)
	if err != nil {
		return nil, err
	}
	// TKT-396 signed-capability redesign (supersedes the blind-tag
	// convergence, by addition): a valid, single-use signed provider
	// capability whose claimed (users, providers, memberships) tuple
	// still exists in THIS tenant is the authority for the ident write.
	// No blind tag, audience gate or consumer fork is involved. All
	// checks are fail-closed: any absence, mismatch or failure keeps
	// the anchor derivation and the ordinary ceremony byte-identical
	// (no new denial class).
	var (
		capabilityAdopted bool
		identOnlyWriter   TenantIdentOnlyWriter
	)
	if strings.TrimSpace(req.InviteToken) != "" && deps.EnrollmentCapability != nil && deps.CapabilityConsumer != nil {
		if cap, verr := deps.EnrollmentCapability.VerifyCapability(ctx, req.InviteToken); verr == nil &&
			cap.Kind == CapabilityKindProvider &&
			cap.TenantID == ch.TenantID.String() &&
			cap.UserID != uuid.Nil {
			// Single-use first: a replay is refused before any row check
			// or write, and burns nothing further.
			// TKT-396: ch.Schema is the server-resolved tenant schema
			// (never a client hint). Thread it on ctx so the production
			// single-use store opens the tenant-scoped handle; the
			// CapabilityConsumer interface stays (ctx, tokenHash).
			if consumed, cerr := deps.CapabilityConsumer.Consume(WithCapabilityConsumeSchema(ctx, ch.Schema), cap.Nonce); cerr == nil && consumed {
				// Both capabilities ride on TenantIdent (the production
				// Bun store and the in-memory store implement them). A
				// store without either declines token authority.
				if rows, ok := deps.TenantIdent.(AutoReleaseRowVerifier); ok {
					if present, rerr := rows.VerifyAutoReleaseRows(ctx, ch, cap.UserID, cap.ProviderID, cap.MembershipRole); rerr == nil && present {
						if writer, wok := deps.TenantIdent.(TenantIdentOnlyWriter); wok {
							tenantUserID = cap.UserID
							// The OrgProvider branch deliberately leaves role ZERO
							// (the invite row owns it), but a verified capability's
							// membership role is server-side already: VerifyCapability
							// and VerifyAutoReleaseRows both enforce valid +
							// provider-side. The production ident-only writer validates
							// req.Role, so the ceremony must carry this role. The
							// outcome role is still read back from the stored grant.
							role = Role(cap.MembershipRole)
							capabilityAdopted = true
							identOnlyWriter = writer
						}
					}
				}
			}
		}
	}
	loginID, err := NewTenantLoginID()
	if err != nil {
		return nil, fmt.Errorf("%w: mint tenant login id: %v", ErrEnrollmentUnavailable, err)
	}
	ceremony := TenantEnrollment{
		Channel:    ch,
		UserID:     tenantUserID,
		LoginID:    loginID,
		Role:       role,
		Record:     append([]byte(nil), req.Record...),
		BoundEmail: email,
	}

	var (
		ident  TenantIdentity
		madeIt bool
	)
	if capabilityAdopted {
		// Provider onboarding: the only write is the ident row
		// (sub → user_id → verifier). Auto-release already wrote the
		// users row, the provider-side membership and the providers
		// row; no consumer membership or party row is created. The
		// capability itself is the approval, so the consumer status
		// hook is not re-run here.
		ident, madeIt, err = identOnlyWriter.EnsureIdentOnly(ctx, ceremony)
		if err != nil {
			return nil, mapTenantCeremonyError(err)
		}
	} else if req.Audience == AudienceOrgProvider {
		// The tenant-bound INVITE ACCEPT is the org path's ceremony:
		// it validates the token in this tenant's invitations table,
		// takes the role from that row (never from the request), and
		// consumes the capability — one store call, one transaction
		// (ADR-025:112; TKT-050 invite-only).
		//
		// TKT-103d §3 (D6d): the org path MUST consult the vertical-
		// aware seam BEFORE the grant is written. The invite row's
		// role is bound inside the accept transaction, so the seam
		// consults with RoleProvider, the path's defining role; a
		// non-active answer refuses with ErrEnrollmentPendingApproval
		// and no grant is ever written. Without Policy (or without
		// the extension) the ceremony behaves exactly as before.
		if deps.Policy != nil {
			if vaHook, ok := deps.hook().(VerticalAwareStatusHook); ok {
				reader, ok := deps.Tenants.(industryReader)
				if !ok {
					return nil, fmt.Errorf("%w: no tenancy industry reader wired", ErrEnrollmentUnavailable)
				}
				_, rs, rerr := ResolveVerticalForTenancy(ch.TenantID, deps.Policy, reader)
				if rerr != nil {
					return nil, fmt.Errorf("%w: vertical resolution: %v", ErrEnrollmentUnavailable, rerr)
				}
				st2, hookErr := vaHook.InitialStateForRequirementSet(ctx, ch.TenantID, RoleProvider, rs)
				if hookErr != nil {
					return nil, fmt.Errorf("%w: status hook: %v", ErrEnrollmentUnavailable, hookErr)
				}
				if !st2.Active {
					return nil, ErrEnrollmentPendingApproval
				}
				// TKT-103d §5 / AC6b: every path that produces a
				// release must produce a per-provider release
				// record — until the record exists, the path may
				// produce no release (interim fail-closed rule).
				if deps.SoloAudit == nil {
					return nil, fmt.Errorf("%w: per-provider release record sink is required", ErrEnrollmentUnavailable)
				}
				event := SoloRoutingEvent{
					Action:        OrgReleaseAction,
					Reason:        st2.Reason,
					TenantID:      ch.TenantID.String(),
					Vertical:      string(rs.Vertical),
					ReleaseReason: st2.Reason,
				}
				for _, req := range rs.Requirements {
					event.RequirementKeys = append(event.RequirementKeys, req.Key)
				}
				deps.SoloAudit.Record(event)
			}
		}
		ident, err = deps.TenantIdent.AcceptTenantInvitation(ctx, ch, strings.TrimSpace(req.InviteToken), ceremony, now)
		if err != nil {
			return nil, mapTenantCeremonyError(err)
		}
	} else {
		st, hookErr := deps.hook().InitialState(ctx, ch.TenantID, role)
		if hookErr != nil {
			return nil, fmt.Errorf("%w: status hook: %v", ErrEnrollmentUnavailable, hookErr)
		}
		if !st.Active {
			return nil, ErrEnrollmentPendingApproval
		}
		ident, madeIt, err = deps.TenantIdent.EnsureIdentity(ctx, ceremony)
		if err != nil {
			return nil, mapTenantCeremonyError(err)
		}
	}

	// A ceremony that produced no ACTIVE grant did not enroll anyone.
	// This is where the old "revoked reads as inert → self-service
	// re-enrollment re-activates the membership" residual DIES: the
	// ceremony converges onto the established identity without
	// re-granting, so an offboarded human cannot walk back in through
	// the signup form. Re-entry is an admin grant or a fresh invite
	// (TKT-103's status model / S5's re-registration campaign own
	// those). The denial is the generic one, so it reveals nothing
	// about whether an identity exists.
	activeRole, roleErr := requireActiveIdentity(ident)
	if roleErr != nil {
		return nil, roleErr
	}

	out := &EnrollmentOutcome{
		UserID:           uid,
		TenantUserID:     ident.UserID,
		LoginID:          ident.LoginID,
		Channel:          ch,
		Email:            email,
		TenantID:         ch.TenantID,
		Role:             activeRole,
		MembershipStatus: MembershipStatusActive,
		Independent:      ind,
		Created:          madeIt || created,
	}
	if req.IdempotencyKey != "" && deps.Idempotency != nil {
		_ = deps.Idempotency.Save(ctx, enrollmentIdemOp, req.IdempotencyKey, out)
	}
	return out, nil
}

// requireActiveIdentity is the "did this ceremony enroll anyone?"
// gate, and it is also where the outcome's role comes from: the STORED
// role, never the request's expectation (TKT-102's "roles never from the
// client" rule, now enforced by reading the stored answer back).
//
// An identity with no active grant denies generically. That covers the
// offboarded case (revoked membership → converged ceremony with no
// grant → deny, so a signup form cannot undo an offboard) and a store
// that recorded no role at all (a misconfiguration, surfaced as a
// denial rather than an outcome that claims authority nobody granted).
func requireActiveIdentity(ident TenantIdentity) (Role, error) {
	if len(ident.Roles) == 0 {
		return "", ErrEnrollmentDenied
	}
	return ident.Roles[0], nil
}

// mapTenantCeremonyError maps the tenant ceremony's failures onto the
// unit's vocabulary: a denial stays the single generic denial (so an
// invite failure, a credential conflict and an established identity in
// another tenant are indistinguishable on the wire); a REQUEST
// violation stays invalid; ErrEmailAlreadyTaken is PRESERVED distinct
// (TKT-331i user ruling — the cross-identity duplicate must stay a
// named conflict, never collapse onto the generic denial or the
// invite miss); everything else — including a lookup
// failure — is an outage (fail-closed, never a denial). Mirrors
// mapEnrollmentStoreError for the anchor directory.
func mapTenantCeremonyError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrEmailAlreadyTaken):
		return err
	case errors.Is(err, ErrEnrollmentDenied):
		return ErrEnrollmentDenied
	case errors.Is(err, ErrEnrollmentInvalid):
		return err
	case errors.Is(err, ErrNoTenantChannel):
		return fmt.Errorf("%w: %v", ErrEnrollmentUnavailable, err)
	case errors.Is(err, ErrInvitationNotFound),
		errors.Is(err, ErrInvitationExpired),
		errors.Is(err, ErrInvitationAlreadyAccepted),
		errors.Is(err, ErrInvalidRole):
		// Every invite-shape failure collapses onto the one generic
		// denial: a probe must not learn whether a token exists, was
		// expired, or was already spent (TKT-102's no-enumeration rule,
		// unchanged by the move to tenant tables).
		return ErrEnrollmentDenied
	default:
		return fmt.Errorf("%w: %v", ErrEnrollmentUnavailable, err)
	}
}

// mapEnrollmentStoreError maps UserDirectory failures onto the unit's
// vocabulary: contract violations (non-normalized input — a caller
// bug, since Enroll always normalizes) surface as Invalid; everything
// else is an outage (fail-closed, never a denial).
func mapEnrollmentStoreError(err error) error {
	if errors.Is(err, ErrEnrollmentInvalid) {
		return err
	}
	if errors.Is(err, ErrEnrollmentDenied) {
		return ErrEnrollmentDenied
	}
	return fmt.Errorf("%w: %v", ErrEnrollmentUnavailable, err)
}
