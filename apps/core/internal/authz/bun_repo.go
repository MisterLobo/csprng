package authz

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/db"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/resilience"
)

// BunMembershipRepository is the SQL-backed implementation of the
// MembershipRepository interface. It is the production repository
// every handler in apps/core/internal/server consumes; the
// InMemoryMembershipRepository and RecordingMembershipRepository in
// membership.go are test-only / transitional.
//
// Scope of this file (TKT-052 step 4):
//
//   - Implements the seven MembershipRepository methods against a
//     *bun.DB. The SQL matches the 000003_rbac_membership.up.sql
//     migration column-for-column so the Bun struct ↔ SQL table
//     alignment is auditable by diffing the two shapes.
//
//   - Lives in internal/authz (NOT internal/models) per the
//     TKT-052 Decision log: the authz package owns the
//     MembershipRepository contract; the models package owns the
//     Bun struct definitions. Splitting the two keeps the
//     repository reusable from authz consumers without forcing
//     them to import the Bun struct side.
//
//   - Takes a *bun.DB directly rather than calling a factory in
//     models.PublicDB. The factory decision is deferred — the
//     constraint recorded in the slice brief is that the step-4
//     changes to public.go are not allowed, so the *bun.DB handle
//     is passed in by the caller (server.Run builds it once at
//     startup).
//
// SQL strategy: every method builds its statement via
// db.NewRaw(query, args...) and either .Exec(ctx) or .Scan(ctx,
// dest). The .NewRaw shape lets the tests render the exact
// SQL via AppendQuery (the same DB-free pattern the TKT-026
// models tests use for CreateTable SQL inspection) and assert
// column-for-column alignment with the migration.
//
// Hexagonal boundary (TKT-053 Seam 2): every .Scan target is a
// models.* DTO (models.Membership / models.Invitation) —
// NEVER a domain struct. The DTO is then converted via
// mapping.go (membershipToDomain / invitationToDomain /
// membershipsToDomain / invitationFromDomain) before the value
// crosses back to callers. This also fixes a latent
// correctness gap: the domain structs carry no bun tags, so
// scanning into them relied on Bun's untagged field mapping;
// scanning into the tagged DTOs makes the column alignment
// explicit and auditable against the migration.
//
// The fake-driver pattern from internal/db/fakedriver_test.go
// is reusable here: tests build a *bun.DB backed by the fake
// driver (registered as "csprngtest" in internal/db), run the
// queries, and assert on the rendered SQL plus the typed-error
// mapping (the fake driver returns an empty Rows, which yields
// sql.ErrNoRows for SELECTs — exactly the "not found" path
// the single-row GetMembership test needs).

// BunMembershipRepository satisfies MembershipRepository against a
// *bun.DB. The DB field is exported so the test file can construct
// a repository on the fake-driver *bun.DB without going through
// any production wiring. The repository itself owns no
// per-connection state; it is safe for concurrent use by virtue of
// the underlying *bun.DB being pool-safe.
type BunMembershipRepository struct {
	DB         *bun.DB
	BlindIndex BlindIndexer
	// TenantIdent is the OPTIONAL tenant-channel identity capability
	// (TKT-141 S2). The channeled exchange path (mint.go's
	// deriveTenancyInChannel) type-asserts the repository to
	// TenantIdentityStore, so the production repository implements that
	// seam by delegation and the wiring sets this field. A nil delegate
	// fails the channel path CLOSED (ErrTenancyUnavailable) — it never
	// falls back to the shared path, because a channel miss that
	// consults shared rows answers "does this human exist elsewhere"
	// and two stores holding one identity is the dual-authority class
	// ADR-025:111 bans.
	//
	// The shared methods below are untouched: they serve the B1/ops +
	// legacy single-scope regime (ADR-025:112's "shared-row creation
	// only for B1/ops"), which is a DIFFERENT regime from the
	// tenant-channel one, not a fallback for it.
	TenantIdent TenantIdentityStore
}

// NewBunMembershipRepository returns a repository that runs its
// queries on db. db is stored as-is; the caller retains ownership
// and is responsible for db.Close. A nil db is rejected so a
// misconfigured Run() fails fast at startup rather than at the
// first request.
func NewBunMembershipRepository(db *bun.DB) *BunMembershipRepository {
	if db == nil {
		panic("authz: NewBunMembershipRepository requires a non-nil *bun.DB")
	}
	return &BunMembershipRepository{DB: db}
}

// Compile-time conformance check: BunMembershipRepository must
// satisfy MembershipRepository. A future signature drift on the
// interface will fail the build here, not at runtime in the
// first handler that consumes the repo.
var _ MembershipRepository = (*BunMembershipRepository)(nil)

// Compile-time conformance: the repository also carries the optional
// tenant-channel identity capability (TKT-141 S2), so the exchange path
// holds ONE repo object across both regimes.
var _ TenantIdentityStore = (*BunMembershipRepository)(nil)

// Compile-time conformance: the repository also carries the S3b
// channel-scoped verifier-read capability, so the resolve path holds
// ONE repo object across both regimes (same delegation shape as
// TenantIdentityStore above).
var _ TenantVerifierReader = (*BunMembershipRepository)(nil)

// LookupIdentity delegates the tenant-channel identity lookup to the
// injected tenant store. A nil delegate fails closed (loud), mirroring
// the pii.go capability precedent: a missing capability is
// misconfiguration, never a reason to fall back to the shared store.
func (r *BunMembershipRepository) LookupIdentity(ctx context.Context, ch TenantChannel, loginID string) (TenantIdentity, error) {
	if r == nil || r.TenantIdent == nil {
		return TenantIdentity{}, fmt.Errorf("%w: repository has no tenant identity store", ErrTenancyUnavailable)
	}
	return r.TenantIdent.LookupIdentity(ctx, ch, loginID)
}

// TenantRolesByUserID implements TenantRolesByUserIDStore by
// delegation to the injected tenant store, when that store carries
// the capability. A delegate without it fails CLOSED
// (ErrTenancyUnavailable) — the provider-identity fallback then
// reports ok=false and the mint keeps today's behaviour.
func (r *BunMembershipRepository) TenantRolesByUserID(ctx context.Context, ch TenantChannel, userID uuid.UUID) ([]Role, error) {
	if r == nil || r.TenantIdent == nil {
		return nil, fmt.Errorf("%w: repository has no tenant identity store", ErrTenancyUnavailable)
	}
	store, ok := r.TenantIdent.(TenantRolesByUserIDStore)
	if !ok || store == nil {
		return nil, fmt.Errorf("%w: repository lacks tenant roles read", ErrTenancyUnavailable)
	}
	return store.TenantRolesByUserID(ctx, ch, userID)
}

// EnsureIdentity delegates the tenant ceremony (see
// TenantIdentityStore.EnsureIdentity).
func (r *BunMembershipRepository) EnsureIdentity(ctx context.Context, req TenantEnrollment) (TenantIdentity, bool, error) {
	if r == nil || r.TenantIdent == nil {
		return TenantIdentity{}, false, fmt.Errorf("%w: repository has no tenant identity store", ErrTenancyUnavailable)
	}
	return r.TenantIdent.EnsureIdentity(ctx, req)
}

// AcceptTenantInvitation delegates the tenant-bound accept branch.
func (r *BunMembershipRepository) AcceptTenantInvitation(ctx context.Context, ch TenantChannel, token string, req TenantEnrollment, now time.Time) (TenantIdentity, error) {
	if r == nil || r.TenantIdent == nil {
		return TenantIdentity{}, fmt.Errorf("%w: repository has no tenant identity store", ErrTenancyUnavailable)
	}
	return r.TenantIdent.AcceptTenantInvitation(ctx, ch, token, req, now)
}

// AcceptPendingAdminInvite delegates the B1 first-admin accept branch.
func (r *BunMembershipRepository) AcceptPendingAdminInvite(ctx context.Context, ch TenantChannel, token string, req TenantEnrollment, now time.Time) (TenantIdentity, error) {
	if r == nil || r.TenantIdent == nil {
		return TenantIdentity{}, fmt.Errorf("%w: repository has no tenant identity store", ErrTenancyUnavailable)
	}
	return r.TenantIdent.AcceptPendingAdminInvite(ctx, ch, token, req, now)
}

// GetTenantVerifier delegates the channel-scoped verifier read
// (TKT-141 S3b) to the injected tenant store. A nil delegate fails
// closed (loud) — see the TenantIdent field comment for the
// no-fallback rule, which applies unchanged: the channeled read must
// never consult the shared rows above.
func (r *BunMembershipRepository) GetTenantVerifier(ctx context.Context, ch TenantChannel, loginID string) ([]byte, error) {
	if r == nil || r.TenantIdent == nil {
		return nil, fmt.Errorf("%w: repository has no tenant verifier store", ErrTenancyUnavailable)
	}
	reader, ok := r.TenantIdent.(TenantVerifierReader)
	if !ok || reader == nil {
		return nil, fmt.Errorf("%w: tenant identity store lacks the verifier read", ErrTenancyUnavailable)
	}
	return reader.GetTenantVerifier(ctx, ch, loginID)
}

// LookupIdentityByUserID delegates the email-start-point identity read
// to the injected tenant store (TKT-202). Same no-fallback rule as
// GetTenantVerifier above: a nil delegate fails closed, and the
// resolution never consults the shared rows — the anchor is used for
// routing only, the identity itself comes from the channel.
func (r *BunMembershipRepository) LookupIdentityByUserID(ctx context.Context, ch TenantChannel, userID uuid.UUID) (TenantIdentity, error) {
	if r == nil || r.TenantIdent == nil {
		return TenantIdentity{}, fmt.Errorf("%w: repository has no tenant identity store", ErrTenancyUnavailable)
	}
	return r.TenantIdent.LookupIdentityByUserID(ctx, ch, userID)
}

// BlindIndexer implements BlindIndexProvider: the HMAC capability the
// email start point needs to turn a presented email into an anchor tag.
// A nil capability is returned as nil (not a stub) so the caller fails
// CLOSED rather than silently resolving nothing.
func (r *BunMembershipRepository) BlindIndexer() BlindIndexer {
	if r == nil {
		return nil
	}
	return r.BlindIndex
}

// SQL fragments. These are intentionally package-level constants
// rather than method-local strings so the tests can diff them
// against the migration file character-for-character and so a
// future schema change updates one place, not seven.
//
// The ON CONFLICT (user_id, tenant_id, role) DO UPDATE SET
// revoked_at = NULL shape mirrors the TKT-052 Decision log
// "OnConflict semantics for role re-grant" rule: re-issuing a
// role clears any prior revoked_at while preserving granted_at
// for the audit trail. RETURNING * is what feeds the single-row
// GetMembership path with the same shape the read paths expect.
//
// All SELECTs against public.memberships filter on
// revoked_at IS NULL so revoked rows are invisible to the
// application boundary; the audit trail lives on the row, not
// in the application view.
const (
	selectMembershipsSQL = `
SELECT user_id, tenant_id, role, granted_at, granted_by, revoked_at, revoked_by
FROM public.memberships
WHERE user_id = ? AND revoked_at IS NULL
ORDER BY tenant_id, role
`

	selectMembershipSQL = `
SELECT user_id, tenant_id, role, granted_at, granted_by, revoked_at, revoked_by
FROM public.memberships
WHERE user_id = ? AND tenant_id = ? AND role = ? AND revoked_at IS NULL
`

	assignRoleSQL = `
INSERT INTO public.memberships (user_id, tenant_id, role, granted_at, granted_by, revoked_at, revoked_by)
VALUES (?, ?, ?, NOW(), NULL, NULL, NULL)
ON CONFLICT (user_id, tenant_id, role) DO UPDATE
    SET revoked_at = NULL, revoked_by = NULL
RETURNING user_id, tenant_id, role, granted_at, granted_by, revoked_at, revoked_by
`

	revokeRoleSQL = `
UPDATE public.memberships
SET revoked_at = NOW(), revoked_by = NULL
WHERE user_id = ? AND tenant_id = ? AND role = ? AND revoked_at IS NULL
RETURNING user_id, tenant_id, role, granted_at, granted_by, revoked_at, revoked_by
`

	selectIsB1AdminSQL = `
SELECT user_id
FROM public.b1_admins
WHERE user_id = ? AND revoked_at IS NULL
LIMIT 1
`

	// selectUserIDByEmailSQL is the TKT-100 email→UUID bridge:
	// web forms identify by email while tokens/memberships are
	// UUID-keyed. The caller folds the email with NormalizeEmail
	// and (when wired) converts it to the TKT-127 Transit HMAC tag
	// via BlindIndex, so the comparison is byte-exact on
	// email_lookup (HMAC tags are deterministic — no fold needed,
	// and folding a tag would be wrong; the plaintext users.email
	// column was dropped in 000014). NULL tags never match by
	// construction. Multiple rows for one tag is corrupt
	// data — the method fails closed on it (never served, never
	// guessed). Column target is 000003_rbac_membership.up.sql's
	// public.users plus 000009's email_lookup; only id is read
	// (the DTO scan fills just the ID field).
	selectUserIDByEmailSQL = `
SELECT id
FROM public.users
WHERE email_lookup = ?
`

	// selectUserIDByBlindIndexSQL is the TKT-127 phase-4
	// counterpart: the tag was computed server-side via Transit,
	// so the comparison is byte-exact on email_lookup (HMAC tags
	// are deterministic — no fold needed, and folding a tag
	// would be wrong). NULL tags never match by construction.
	// Zero rows → ErrUserNotFound (dummy path, no tag oracle);
	// multiple rows → fail-closed (corrupt data, never served).
	selectUserIDByBlindIndexSQL = `
SELECT id
FROM public.users
WHERE email_lookup = ?
`

	insertInvitationSQL = `
INSERT INTO public.invitations (id, tenant_id, email, email_lookup, encrypted_email, role, token, expires_at, accepted_at, accepted_by, created_by, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL, ?, ?)
RETURNING id, tenant_id, email, email_lookup, encrypted_email, role, token, expires_at, accepted_at, accepted_by, created_by, created_at
`

	// AcceptInvitation runs inside a single tx. The token lookup,
	// the membership upsert, and the invitation accept-mark are
	// three statements; the tx boundary is the §3.6 contract
	// analogue for membership — either all three succeed and
	// commit, or any failure rolls back and the caller sees a
	// typed error. The ON CONFLICT (user_id, tenant_id, role) DO
	// UPDATE on the membership insert mirrors AssignRole's
	// re-grant semantics so an invite-accept after a prior
	// revocation clears the revocation cleanly.
	acceptInvitationSelectSQL = `
SELECT id, tenant_id, email, email_lookup, encrypted_email, role, token, expires_at, accepted_at, accepted_by, created_by, created_at
FROM public.invitations
WHERE token = ?
FOR UPDATE
`

	acceptInvitationInsertMembershipSQL = `
INSERT INTO public.memberships (user_id, tenant_id, role, granted_at, granted_by, revoked_at, revoked_by)
VALUES (?, ?, ?, NOW(), NULL, NULL, NULL)
ON CONFLICT (user_id, tenant_id, role) DO UPDATE
    SET revoked_at = NULL, revoked_by = NULL
RETURNING user_id, tenant_id, role, granted_at, granted_by, revoked_at, revoked_by
`

	acceptInvitationMarkSQL = `
UPDATE public.invitations
SET accepted_at = NOW(), accepted_by = ?
WHERE id = ?
`
)

// ---------------------------------------------------------------------
// Read methods
// ---------------------------------------------------------------------

// GetMemberships returns every active membership for userID. The
// result is sorted by (TenantID, Role) for determinism (mirrors
// the InMemoryMembershipRepository contract so consumers don't
// need to re-sort).
//
// Hexagonal boundary: Bun scans into models.Membership DTO rows
// and membershipsToDomain (mapping.go) converts to domain
// before return — the domain TenantMembership struct never
// touches the ORM layer, so its field set can evolve without
// changing the SQL shape and vice versa.
//
// SQL: the SELECT filters on revoked_at IS NULL — a revoked row
// is invisible to the application boundary. The ORDER BY
// guarantees the same slice a second call returns the same
// order even if the storage engine's natural order changes.
func (r *BunMembershipRepository) GetMemberships(ctx context.Context, userID uuid.UUID) ([]TenantMembership, error) {
	if r == nil || r.DB == nil {
		return nil, fmt.Errorf("authz: BunMembershipRepository has no *bun.DB")
	}
	// TKT-129: the SELECT touches public.memberships (RLS-protected),
	// so it runs inside RunInTxWithRLS — the wrapper sets
	// app.current_tenant / app.is_b1_admin first-in-tx and fails
	// closed with ErrNoRLSTenantContext when ctx carries no tenant
	// scope. The resilience retry wraps the whole RLS tx (fresh tx
	// per attempt) rather than retrying statements inside one tx,
	// where a Postgres abort would poison every subsequent attempt.
	result, err := resilience.Do(ctx, nil, &resilience.RetryConfig{
		MaxAttempts:     4,
		InitialInterval: 100 * time.Millisecond,
		MaxInterval:     2 * time.Second,
		Multiplier:      2.0,
	}, func() ([]TenantMembership, error) {
		var rows []models.Membership
		if err := db.RunInTxWithRLS(ctx, r.DB, nil, func(ctx context.Context, tx bun.Tx) error {
			return tx.NewRaw(selectMembershipsSQL, userID).Scan(ctx, &rows)
		}); err != nil {
			return nil, fmt.Errorf("authz: get memberships for user %s: %w", userID, err)
		}
		return membershipsToDomain(rows)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// GetMembership returns the single (user, tenant, role) tuple.
// Returns ErrMembershipNotFound on no row OR a revoked row
// (collapsed to a single typed error per the InMemoryMembershipRepository
// contract — the audit log must not reveal which rows exist).
//
// Errors.Is(err, sql.ErrNoRows) is the canonical "not found"
// signal from database/sql; the wrap preserves it for callers
// that want to distinguish "no row" from "revoked" at the
// diagnostic level.
func (r *BunMembershipRepository) GetMembership(ctx context.Context, userID, tenantID uuid.UUID, role Role) (TenantMembership, error) {
	if r == nil || r.DB == nil {
		return TenantMembership{}, fmt.Errorf("authz: BunMembershipRepository has no *bun.DB")
	}
	if !role.IsValid() {
		return TenantMembership{}, fmt.Errorf("%w: %q", ErrInvalidRole, string(role))
	}
	// TKT-129: RLS wrapper — see GetMemberships for the rationale.
	var row models.Membership
	result, err := resilience.Do(ctx, nil, &resilience.RetryConfig{
		MaxAttempts:     4,
		InitialInterval: 100 * time.Millisecond,
		MaxInterval:     2 * time.Second,
		Multiplier:      2.0,
	}, func() (TenantMembership, error) {
		row = models.Membership{}
		if err := db.RunInTxWithRLS(ctx, r.DB, nil, func(ctx context.Context, tx bun.Tx) error {
			return tx.NewRaw(selectMembershipSQL, userID, tenantID, string(role)).Scan(ctx, &row)
		}); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return TenantMembership{}, ErrMembershipNotFound
			}
			return TenantMembership{}, fmt.Errorf("authz: get membership %s/%s/%s: %w", userID, tenantID, role, err)
		}
		return membershipToDomain(row)
	})
	if err != nil {
		return TenantMembership{}, err
	}
	return result, nil
}

// IsB1Admin reports whether the user has an active b1_admins
// row. The implementation uses a single-row SELECT with the
// revoked_at IS NULL filter and LIMIT 1 — the cheapest shape
// for a hot-path gate; the b1_admins PK is user_id so the
// LIMIT is a safety belt rather than a correctness requirement.
//
// The contract: returns (true, nil) if the row exists and is
// active, (false, nil) if no row or row is revoked, and
// (false, error) on a storage error.
func (r *BunMembershipRepository) IsB1Admin(ctx context.Context, userID uuid.UUID) (bool, error) {
	if r == nil || r.DB == nil {
		return false, fmt.Errorf("authz: BunMembershipRepository has no *bun.DB")
	}
	result, err := resilience.Do(ctx, nil, &resilience.RetryConfig{
		MaxAttempts:     4,
		InitialInterval: 100 * time.Millisecond,
		MaxInterval:     2 * time.Second,
		Multiplier:      2.0,
	}, func() (bool, error) {
		var got uuid.UUID
		err := r.DB.NewRaw(selectIsB1AdminSQL, userID).Scan(ctx, &got)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return false, nil
			}
			return false, fmt.Errorf("authz: is b1 admin %s: %w", userID, err)
		}
		return true, nil
	})
	if err != nil {
		return false, err
	}
	return result, nil
}

// LookupUserIDByEmail resolves a human-presented email to the
// platform user UUID (TKT-100). The email is folded with
// NormalizeEmail and (when a BlindIndex is wired) converted to
// the TKT-127 Transit HMAC tag, so the lookup is byte-exact on
// email_lookup — the SQL expression of the NormalizeEmail rule
// now that the plaintext users.email column is gone (000014).
//
// Hexagonal boundary: Bun scans into models.User DTO rows (only
// id is selected; the remaining DTO fields stay zero) and the
// method returns the ID — the domain User struct never touches
// the ORM layer.
//
// Contract: exactly one row → its id (a Nil id fails closed as
// ErrUserNotFound — a contract violation must mint nothing); zero
// rows → ErrUserNotFound (callers map it onto the dummy path, so
// no email oracle exists); multiple rows → a fail-closed error
// (corrupt data: the UNIQUE index should make this unreachable,
// but a partial-index edge — NULL emails are excluded from
// users_email_uidx — must never serve a guessed row).
func (r *BunMembershipRepository) LookupUserIDByEmail(ctx context.Context, email string) (uuid.UUID, error) {
	if r == nil || r.DB == nil {
		return uuid.Nil, fmt.Errorf("authz: BunMembershipRepository has no *bun.DB")
	}
	normalized := NormalizeEmail(email)
	if normalized == "" {
		return uuid.Nil, ErrUserNotFound
	}
	tag := normalized
	if r.BlindIndex != nil {
		t, err := r.BlindIndex.BlindIndexEmailLookup(ctx, normalized)
		if err != nil {
			return uuid.Nil, fmt.Errorf("authz: lookup user by email: %w", err)
		}
		tag = t
	}
	rows, err := resilience.Do(ctx, nil, &resilience.RetryConfig{
		MaxAttempts:     4,
		InitialInterval: 100 * time.Millisecond,
		MaxInterval:     2 * time.Second,
		Multiplier:      2.0,
	}, func() ([]models.User, error) {
		var out []models.User
		if err := r.DB.NewRaw(selectUserIDByEmailSQL, tag).Scan(ctx, &out); err != nil {
			return nil, fmt.Errorf("authz: lookup user by email: %w", err)
		}
		return out, nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	switch len(rows) {
	case 0:
		return uuid.Nil, ErrUserNotFound
	case 1:
		if rows[0].ID == uuid.Nil {
			return uuid.Nil, ErrUserNotFound
		}
		return rows[0].ID, nil
	default:
		return uuid.Nil, fmt.Errorf("authz: multiple users share one email")
	}
}

// ---------------------------------------------------------------------
// TKT-127 blind-index lookup (phase-4 read path)
// ---------------------------------------------------------------------

// LookupUserIDByBlindIndex resolves a blind-index tag to the
// platform user UUID WITHOUT touching plaintext email (the
// BlindIndexUserResolver seam, see pii.go). Contract mirrors
// LookupUserIDByEmail row-for-row: exactly one row → its id (Nil
// fails closed as ErrUserNotFound); zero rows → ErrUserNotFound
// (dummy path, no tag oracle); multiple rows → fail-closed error
// (corrupt data — the partial unique index should make this
// unreachable, but a tag collision must never serve a guess).
func (r *BunMembershipRepository) LookupUserIDByBlindIndex(ctx context.Context, tag string) (uuid.UUID, error) {
	if r == nil || r.DB == nil {
		return uuid.Nil, fmt.Errorf("authz: BunMembershipRepository has no *bun.DB")
	}
	if tag == "" {
		return uuid.Nil, ErrUserNotFound
	}
	rows, err := resilience.Do(ctx, nil, &resilience.RetryConfig{
		MaxAttempts:     4,
		InitialInterval: 100 * time.Millisecond,
		MaxInterval:     2 * time.Second,
		Multiplier:      2.0,
	}, func() ([]models.User, error) {
		var out []models.User
		if err := r.DB.NewRaw(selectUserIDByBlindIndexSQL, tag).Scan(ctx, &out); err != nil {
			return nil, fmt.Errorf("authz: lookup user by blind index: %w", err)
		}
		return out, nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	switch len(rows) {
	case 0:
		return uuid.Nil, ErrUserNotFound
	case 1:
		if rows[0].ID == uuid.Nil {
			return uuid.Nil, ErrUserNotFound
		}
		return rows[0].ID, nil
	default:
		return uuid.Nil, fmt.Errorf("authz: multiple users share one blind index")
	}
}

// Compile-time conformance: the Bun repository serves the TKT-127
// switched read path (BlindIndexUserResolver seam, see pii.go).
var _ BlindIndexUserResolver = (*BunMembershipRepository)(nil)

// Compile-time conformance: the in-memory repository serves the
// TKT-127 switched read path.
var _ BlindIndexUserResolver = (*InMemoryMembershipRepository)(nil)

// Compile-time conformance: the recording wrapper forwards the
// TKT-127 switched read path.
var _ BlindIndexUserResolver = (*RecordingMembershipRepository)(nil)

// ---------------------------------------------------------------------
// Write methods (membership)
// ---------------------------------------------------------------------

// AssignRole is idempotent: a second call with the same
// (user, tenant, role) clears any prior revoked_at while
// preserving granted_at (the audit-trail invariant recorded in
// the TKT-052 Decision log). The ON CONFLICT clause is the
// SQL-side expression of that rule; the granted_at column is
// intentionally not in the SET list so the original grant
// timestamp survives.
//
// Returns ErrInvalidRole if role is outside the matrix; the
// repository's typed-error surface is stable across the
// in-memory / SQL impls so RequireRole / claims-fallback
// callers don't branch on impl.
func (r *BunMembershipRepository) AssignRole(ctx context.Context, userID, tenantID uuid.UUID, role Role) error {
	if r == nil || r.DB == nil {
		return fmt.Errorf("authz: BunMembershipRepository has no *bun.DB")
	}
	if !role.IsValid() {
		return fmt.Errorf("%w: %q", ErrInvalidRole, string(role))
	}
	// The SQL places NOW() for granted_at and NULL for
	// granted_by, revoked_at, revoked_by on the INSERT path;
	// ON CONFLICT only touches revoked_at and revoked_by.
	// RETURNING * is unused — AssignRole does not surface the
	// row, only signals success — but the clause is included so
	// the single-row GetMembership path can use the same
	// RETURNING shape if it ever needs to round-trip in one
	// statement.
	//
	// TKT-129: the INSERT touches public.memberships
	// (RLS-protected), so it runs inside RunInTxWithRLS — RLS
	// context set first-in-tx, fail-closed without tenant scope.
	if err := db.RunInTxWithRLS(ctx, r.DB, nil, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.NewRaw(assignRoleSQL, userID, tenantID, string(role)).Exec(ctx)
		return err
	}); err != nil {
		return fmt.Errorf("authz: assign role %s/%s/%s: %w", userID, tenantID, role, err)
	}
	return nil
}

// RevokeRole marks the (user, tenant, role) membership as
// revoked. Idempotent: a second call on an already-revoked row
// is a no-op (the WHERE clause filters on revoked_at IS NULL so
// the UPDATE matches no rows). Returns ErrMembershipNotFound if
// the tuple does not exist at all (sql.ErrNoRows on the
// RETURNING clause).
//
// The RETURNING row scans into a models.Membership DTO (never
// into the domain struct — hexagonal boundary) and is then
// discarded: RevokeRole signals success only, like AssignRole.
func (r *BunMembershipRepository) RevokeRole(ctx context.Context, userID, tenantID uuid.UUID, role Role) error {
	if r == nil || r.DB == nil {
		return fmt.Errorf("authz: BunMembershipRepository has no *bun.DB")
	}
	if !role.IsValid() {
		return fmt.Errorf("%w: %q", ErrInvalidRole, string(role))
	}
	var row models.Membership
	// TKT-129: the UPDATE ... RETURNING touches public.memberships
	// (RLS-protected) — RLS wrapper, fail-closed without scope.
	if err := db.RunInTxWithRLS(ctx, r.DB, nil, func(ctx context.Context, tx bun.Tx) error {
		return tx.NewRaw(revokeRoleSQL, userID, tenantID, string(role)).Scan(ctx, &row)
	}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrMembershipNotFound
		}
		return fmt.Errorf("authz: revoke role %s/%s/%s: %w", userID, tenantID, role, err)
	}
	return nil
}

// ---------------------------------------------------------------------
// Invitation lifecycle
// ---------------------------------------------------------------------

// CreateInvitation persists a new pending invitation and returns
// the (possibly auto-populated) row. The implementation MUST
// generate a fresh UUID for the row and a
// cryptographically-random token when the caller leaves them
// blank — same contract as InMemoryMembershipRepository.
//
// Hexagonal boundary: the INSERT args come from the
// invitationFromDomain DTO and the RETURNING row scans into a
// models.Invitation DTO mapped back via invitationToDomain —
// Bun never touches the domain Invitation struct.
//
// Returning the populated Invitation lets the caller read the
// generated id / token / created_at without a separate lookup.
// TKT-049 reads the token out of this return to embed in the
// email/SMS invite link.
func (r *BunMembershipRepository) CreateInvitation(ctx context.Context, inv Invitation) (Invitation, error) {
	if r == nil || r.DB == nil {
		return inv, fmt.Errorf("authz: BunMembershipRepository has no *bun.DB")
	}
	if !inv.Role.IsValid() {
		return inv, fmt.Errorf("%w: %q", ErrInvalidRole, string(inv.Role))
	}
	if inv.ID == uuid.Nil {
		inv.ID = uuid.New()
	}
	if inv.Token == "" {
		tok, err := generateInvitationToken()
		if err != nil {
			return inv, fmt.Errorf("authz: generate invitation token: %w", err)
		}
		inv.Token = tok
	}
	if inv.CreatedAt.IsZero() {
		inv.CreatedAt = time.Now().UTC()
	}
	dto := invitationFromDomain(inv)
	var outRow models.Invitation
	// TKT-129: the INSERT touches public.invitations (RLS-protected)
	// — RLS wrapper, fail-closed without scope. Pure computation
	// (UUID/token/created_at minting, DTO conversion) stays outside
	// the tx; only the statement runs inside.
	if err := db.RunInTxWithRLS(ctx, r.DB, nil, func(ctx context.Context, tx bun.Tx) error {
		return tx.NewRaw(
			insertInvitationSQL,
			dto.ID, dto.TenantID, dto.Email, dto.EmailLookup, dto.EncryptedEmail, dto.Role, dto.Token, dto.ExpiresAt, dto.CreatedBy, dto.CreatedAt,
		).Scan(ctx, &outRow)
	}); err != nil {
		return inv, fmt.Errorf("authz: create invitation: %w", err)
	}
	return invitationToDomain(outRow)
}

// AcceptInvitation consumes a token: SELECTs the invitation FOR
// UPDATE inside a transaction, validates it (unaccepted, not
// expired), inserts/upserts the membership row, marks accepted,
// and commits. The tx boundary is the §3.6 analogue for the
// invite-accept path: either all three statements succeed and
// commit, or any failure rolls back and the caller sees a
// typed error.
//
// Hexagonal boundary: every statement inside the tx scans into
// models DTOs; invitationToDomain / membershipToDomain convert
// to domain before validation / return. The domain structs
// never touch the ORM layer.
//
// Returns the new TenantMembership on success. Idempotency: a
// second call with the same token sees accepted_at != NULL
// and surfaces ErrInvitationAlreadyAccepted (the membership
// row is NOT created twice — the SELECT FOR UPDATE row lock
// means a concurrent accept is serialised).
//
// TKT-141 S2 — THIS IS THE SHARED-REGIME BRANCH ONLY. Per ADR-025:112
// ("shared-row creation only for B1/ops"), this method is the
// audience branch for invitations that DO create shared identity rows:
// the B1/ops door (B1 bootstrap and the `admin b1 grant` CLI mint
// shared identities) plus the legacy public.invitations rows S5
// splits. It is NOT the path for C-side or B2 tenant identities:
// those go through the tenant-bound / B1-pending branches on
// TenantIdentityStore (tenant_identity_bun.go) driven by AcceptInvite,
// which write tenant.users / tenant.ident / tenant.memberships and
// never a shared membership. Routing a tenant invite through this
// method would create a shared grant — the exact cross-tenant
// correlatable row ADR-025:29/:105 removes — so the two are kept
// separate instead of being distinguished by a flag.
func (r *BunMembershipRepository) AcceptInvitation(ctx context.Context, token string, acceptingUserID uuid.UUID) (TenantMembership, error) {
	if r == nil || r.DB == nil {
		return TenantMembership{}, fmt.Errorf("authz: BunMembershipRepository has no *bun.DB")
	}
	if strings.TrimSpace(token) == "" {
		return TenantMembership{}, ErrInvitationNotFound
	}

	var out TenantMembership
	// TKT-129: the tx touches public.invitations + public.memberships
	// (both RLS-protected) — RunInTxWithRLS sets app.current_tenant
	// / app.is_b1_admin first-in-tx and fails closed without tenant
	// scope. Same three-statement shape as before, only the wrapper
	// changed.
	err := db.RunInTxWithRLS(ctx, r.DB, nil, func(ctx context.Context, tx bun.Tx) error {
		// (1) Look up the invitation FOR UPDATE so concurrent
		// acceptors serialise behind us.
		var invRow models.Invitation
		if err := tx.NewRaw(acceptInvitationSelectSQL, token).Scan(ctx, &invRow); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrInvitationNotFound
			}
			return fmt.Errorf("authz: lookup invitation: %w", err)
		}
		inv, err := invitationToDomain(invRow)
		if err != nil {
			return err
		}
		if inv.IsAccepted() {
			return ErrInvitationAlreadyAccepted
		}
		if inv.IsExpired(time.Now().UTC()) {
			return ErrInvitationExpired
		}
		if !inv.Role.IsValid() {
			return fmt.Errorf("%w: %q", ErrInvalidRole, string(inv.Role))
		}

		// (2) Upsert the membership row. The ON CONFLICT
		// clause mirrors AssignRole so a re-grant after a
		// revocation clears cleanly.
		var mRow models.Membership
		if err := tx.NewRaw(
			acceptInvitationInsertMembershipSQL,
			acceptingUserID, inv.TenantID, string(inv.Role),
		).Scan(ctx, &mRow); err != nil {
			return fmt.Errorf("authz: insert membership from invitation: %w", err)
		}
		out, err = membershipToDomain(mRow)
		if err != nil {
			return err
		}

		// (3) Mark the invitation accepted. accepted_by
		// records who consumed the token (the TKT-049 audit
		// story).
		if _, err := tx.NewRaw(acceptInvitationMarkSQL, acceptingUserID, inv.ID).Exec(ctx); err != nil {
			return fmt.Errorf("authz: mark invitation accepted: %w", err)
		}
		return nil
	})
	if err != nil {
		// Wrap typed errors so the caller can errors.Is without
		// unwrapping a tx-error envelope.
		if errors.Is(err, ErrInvitationNotFound) ||
			errors.Is(err, ErrInvitationAlreadyAccepted) ||
			errors.Is(err, ErrInvitationExpired) ||
			errors.Is(err, ErrInvalidRole) {
			return TenantMembership{}, err
		}
		return TenantMembership{}, fmt.Errorf("authz: accept invitation: %w", err)
	}
	return out, nil
}

// ---------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------

// generateInvitationToken returns a 32-byte cryptographically-
// random token, base64-URL-encoded for safe inclusion in URLs.
// Mirrors newInvitationToken in membership.go (same package)
// so the SQL and in-memory implementations produce tokens of
// the same shape (the TKT-049 invite flow embeds the token in
// the email/SMS link).
//
// Defined here (rather than reused from membership.go) so the
// BunMembershipRepository's file is self-contained — the two
// impls could diverge in the future (e.g. the SQL impl might
// delegate token generation to a Postgres pgcrypto call), and
// a single-file helper makes the divergence point explicit.
func generateInvitationToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf[:]), nil
}
