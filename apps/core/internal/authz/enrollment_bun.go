package authz

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/tenantstatus"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Production Bun adapters for the enrollment seams (TKT-102).
//
// Scope: UserDirectory + TenantDirectory only. Both are single-table,
// single-statement ops against frozen vocabularies (public.users, and
// public.tenants slug + the journey-frozen 'active' status), so they
// are buildable today with SQL-shape tests on the fake driver — the
// same hermetic pattern as bun_repo.go.
//
// Deliberately NOT here: the InviteDirectory production adapter.
// Invites are B2-admin-issued and always tenant-attaching, and the
// kind column for tenant-attach invite validation is TKT-103's;
// building a Bun adapter against today's invitations shape would
// either fork the table or ship half a capability. The
// InMemoryInviteDirectory covers the unit's tests; TKT-103 wires the
// production invite store alongside the kind column.
//
// All three enrollment rows (users, memberships, opaque_records) live
// in `public` on one Postgres, so the production caller can wrap the
// unit's steps in a single DB transaction later without changing these
// adapters (every method takes ctx; no ambient state).

// SQL fragments. Package-level constants so tests can diff them
// against the migrations (000001 tenants shape, 000003 users shape,
// 000006 status CHECK) and so a future schema change updates one
// place.
const (
	// selectUserByFoldedEmailSQL is the enrollment read: exactly one
	// row per folded email. The caller folds with NormalizeEmail
	// and (when wired) converts to the TKT-127 Transit HMAC tag,
	// so the comparison is byte-exact on email_lookup
	// (mirrors selectUserIDByEmailSQL); NULL tags never match, so
	// tag-less rows are excluded by construction.
	selectUserByFoldedEmailSQL = `
SELECT id, email_lookup, encrypted_email, created_at, updated_at
FROM public.users
WHERE email_lookup = ?
`

	// insertUserSQL is the enrollment user write. The row carries the
	// NORMALIZED email (the unit guarantees the fold), so concurrent
	// same-email inserts arbitrate on the users_email_uidx UNIQUE
	// index as identical strings. ON CONFLICT DO NOTHING (no
	// arbiter) keeps the statement immune to the partial-index
	// predicate edge (NULL emails excluded from the index): a
	// conflict does nothing and the caller re-reads — first-claim
	// wins, losers converge on the winner's row.
	insertUserSQL = `
INSERT INTO public.users (id, email_lookup, encrypted_email, created_at, updated_at)
VALUES (?, ?, ?, NOW(), NOW())
ON CONFLICT DO NOTHING
`

	// selectActiveTenantBySlugSQL is the entry-channel resolution:
	// slug (client routing hint) → the row, gated on the allowed status
	// set passed by the caller (frozen journey statuses; 000006
	// tenants_status_journey_chk). Existence and servability resolve
	// in ONE predicate so unknown and non-allowed statuses are
	// indistinguishable downstream — the no-oracle rule holds at the
	// SQL layer, not just in Go. Default callers pass no set and get
	// {'active'}; only AcceptInvite's B1 branch widens it to
	// {'active','pending_accept'} (the tenant awaits first-admin
	// acceptance at that point, ADR-011a D2 row 7). This is ONE
	// resolver and ONE predicate — no parallel invite-only door.
	// bun.List expands the []string into the IN list; a bare slice would
	// be formatted as a quoted JSON literal. bun.In is deprecated in
	// Bun v1.2.18 (SA1019) — List is its nondeprecated equivalent.
	//
	// `schema_name` is selected because the isolation boundary IS the
	// schema (architecture.md:93) and TKT-141 F3 makes the row the
	// authority for it: ResolveTenantChannel cross-checks the returned
	// value against the naming rule and denies on disagreement, instead
	// of re-deriving the schema from the client-presented slug and
	// never reading the indexed column (000001_init.up.sql:32,41).
	// Columns are named explicitly (house rule: never SELECT *).
	//
	// TKT-191 adds `slug` to the projection: the id-keyed channel door
	// (ResolveTenantChannelByID) needs the ROW's own slug to build a
	// channel and to run the same F3 cross-check, and reporting it from
	// this query keeps one projection for both doors.
	// `status` is projected for the log-only core.accept.resolve_row
	// diagnostic (TKT-316o); the servability gate stays in WHERE, so a
	// denied resolve still returns no row and discloses no status.
	selectActiveTenantBySlugSQL = `
SELECT id, slug, schema_name, status
FROM public.tenants
WHERE slug = ? AND status IN (?)
`

	// selectActiveTenantByIDSQL is the TKT-191 id-keyed twin: the wire
	// channel names a tenant by its opaque id, so the same one-predicate
	// no-oracle resolution runs keyed on `id` (the primary key) instead
	// of the slug. Same projection, same frozen 'active' gate, same
	// "unknown and inactive are indistinguishable" property — a client
	// holding an id learns nothing about tenants it does not hold.
	// Columns stay named (house rule: never SELECT *).
	selectActiveTenantByIDSQL = `
SELECT id, slug, schema_name, status
FROM public.tenants
WHERE id = ? AND status = 'active'
`

	// selectTenantIndustrySQL is the TKT-103d industryReader read: the
	// tenancy's stored industry, verbatim, behind the same frozen
	// 'active' gate. Unknown and inactive collapse onto the same
	// refusal — the caller learns nothing about tenants it cannot
	// already resolve.
	selectTenantIndustrySQL = `
SELECT industry
FROM public.tenants
WHERE id = ? AND status = 'active'
`

	// updateUserLookupSQL is the TKT-127 dual-write tag fill:
	// stores the Transit HMAC tag on an existing users row. The
	// enrollment insert stays plaintext-only (source of truth);
	// this UPDATE converges the tag idempotently — rewriting the
	// same tag is a no-op success, and a crash between insert and
	// fill heals on retry or via the idempotent backfill CLI.
	updateUserLookupSQL = `
UPDATE public.users
SET email_lookup = ?, updated_at = NOW()
WHERE id = ?
`

	// updateEncryptedEmailSQL is the TKT-128 dual-write ciphertext
	// fill: stores the L3 AES-GCM ciphertext on an existing users row.
	// Empty ciphertext is never written (encrypt failure must abort,
	// not leave a blank column — fail-closed).
	updateEncryptedEmailSQL = `
UPDATE public.users
SET encrypted_email = ?, updated_at = NOW()
WHERE id = ?
`
)

// enrollmentActiveTenantStatus is the frozen servability gate for
// entry-channel resolution. authz cannot import journey (journey imports
// authz — sharing would cycle), so both name the SAME byte through the
// leaf package apps/core/internal/tenantstatus: journey.StatusActive is
// an alias of tenantstatus.StatusActive, and this constant is that
// constant too. No literal is duplicated; the SQL-shape test still pins
// the persisted byte in the SQL text.
const enrollmentActiveTenantStatus = string(tenantstatus.StatusActive)

// inviteAcceptTenantStatus is the TKT-368b status the B1 first-admin
// invite-accept edge owns: the tenant has been provisioned but the
// first admin has not accepted yet (ADR-011a D2 row 7 / D11's
// provisioning → pending_accept → waiting_for_payment fact). It is the
// leaf constant tenantstatus.StatusPendingAccept, which
// journey.StatusPendingAccept also aliases — the cycle reason above
// applies, but the byte is no longer mirrored as a literal.
const inviteAcceptTenantStatus = string(tenantstatus.StatusPendingAccept)

// resolveTenantStatuses applies the active-only default. Every existing
// caller of ResolveTenant / ResolveTenantChannel passes no statuses and
// is therefore byte-identical in behavior; only the B1 invite-accept
// call site opts in to {active, pending_accept}.
func resolveTenantStatuses(statuses []string) []string {
	if len(statuses) == 0 {
		return []string{enrollmentActiveTenantStatus}
	}
	return statuses
}

// BunUserDirectory is the SQL-backed UserDirectory. The DB handle is
// caller-owned (server.Run builds it once at startup); a nil handle
// fails every call closed rather than panicking at the first request.
type BunUserDirectory struct {
	DB         *bun.DB
	BlindIndex BlindIndexer
	Encryptor  EmailEncryptor
}

// NewBunUserDirectory returns a directory on db. A nil db panics
// (fail-fast at wiring, mirroring NewBunMembershipRepository) so a
// misconfigured server never enrolls against a missing users table.
func NewBunUserDirectory(db *bun.DB) *BunUserDirectory {
	if db == nil {
		panic("authz: NewBunUserDirectory requires a non-nil *bun.DB")
	}
	return &BunUserDirectory{DB: db}
}

// Compile-time conformance: the Bun directory must satisfy the same
// UserDirectory the in-memory fake satisfies.
var _ UserDirectory = (*BunUserDirectory)(nil)

// Compile-time conformance: the Bun directory persists the TKT-127
// dual-write tag (UserLookupWriter seam, see pii.go).
var _ UserLookupWriter = (*BunUserDirectory)(nil)

// GetOrCreateUser implements UserDirectory: folded lookup, then
// insert-on-miss with conflict re-read. Non-normalized input is
// rejected before any query (contract enforcement — the unit always
// normalizes, so this fires only on direct misuse).
//
// Contract: exactly one folded row → it (created=false); zero rows →
// insert normalized + re-read (created = row id == attempted id, so a
// lost race reports created=false and converges); multiple rows →
// fail-closed error (corrupt folded duplicate — never served, never
// guessed; mirrors the ambiguous-email rule).
func (d *BunUserDirectory) GetOrCreateUser(ctx context.Context, email string) (User, bool, error) {
	if d == nil || d.DB == nil {
		return User{}, false, fmt.Errorf("authz: BunUserDirectory has no *bun.DB")
	}
	if email == "" || email != NormalizeEmail(email) {
		return User{}, false, fmt.Errorf("%w: email must be normalized", ErrEnrollmentInvalid)
	}
	rows, err := recordRetry(ctx, func() ([]models.User, error) {
		var out []models.User
		tag := email
		if d.BlindIndex != nil {
			t, err := d.BlindIndex.BlindIndexEmailLookup(ctx, email)
			if err != nil {
				return nil, fmt.Errorf("authz: blind index lookup: %w", err)
			}
			tag = t
		}
		if err := d.DB.NewRaw(selectUserByFoldedEmailSQL, tag).Scan(ctx, &out); err != nil {
			return nil, fmt.Errorf("authz: lookup user by email: %w", err)
		}
		return out, nil
	})
	if err != nil {
		return User{}, false, err
	}
	switch len(rows) {
	case 1:
		return userToDomain(rows[0]), false, nil
	case 0:
		// miss → insert, then re-read (conflict re-read converges
		// races onto the winner's row).
	default:
		return User{}, false, fmt.Errorf("authz: multiple users share one email")
	}
	tag := email
	ciphertext := ""
	if d.BlindIndex != nil {
		t, err := d.BlindIndex.BlindIndexEmailLookup(ctx, email)
		if err != nil {
			return User{}, false, fmt.Errorf("authz: blind index lookup: %w", err)
		}
		tag = t
	}
	if d.Encryptor != nil {
		c, err := d.Encryptor.EncryptEmail(ctx, email)
		if err != nil {
			return User{}, false, fmt.Errorf("authz: encrypt email: %w", err)
		}
		ciphertext = c
	}
	id := uuid.New()
	if _, err := recordRetry(ctx, func() (struct{}, error) {
		if _, err := d.DB.NewRaw(insertUserSQL, id, tag, ciphertext).Exec(ctx); err != nil {
			return struct{}{}, fmt.Errorf("authz: insert user: %w", err)
		}
		return struct{}{}, nil
	}); err != nil {
		return User{}, false, err
	}
	rows, err = recordRetry(ctx, func() ([]models.User, error) {
		var out []models.User
		reReadTag := tag
		if reReadTag == "" {
			reReadTag = email
		}
		if err := d.DB.NewRaw(selectUserByFoldedEmailSQL, reReadTag).Scan(ctx, &out); err != nil {
			return nil, fmt.Errorf("authz: re-read user by email: %w", err)
		}
		return out, nil
	})
	if err != nil {
		return User{}, false, err
	}
	if len(rows) != 1 {
		return User{}, false, fmt.Errorf("authz: user row missing after insert")
	}
	return userToDomain(rows[0]), rows[0].ID == id, nil
}

// SetEmailLookup implements UserLookupWriter: stores the TKT-127
// Transit HMAC tag on the users row for userID. Empty tags and
// nil handles fail closed (a tag must never be blanked —
// clearing is a migration's job, not enrollment's). Unknown IDs
// surface the update error (fail-closed, never a denial —
// callers map it onto Unavailable so a lost tag fill retries
// instead of denying the user).
func (d *BunUserDirectory) SetEmailLookup(ctx context.Context, userID uuid.UUID, tag string) error {
	if d == nil || d.DB == nil {
		return fmt.Errorf("authz: BunUserDirectory has no *bun.DB")
	}
	if userID == uuid.Nil || tag == "" {
		return fmt.Errorf("authz: SetEmailLookup requires a user id and a non-empty tag")
	}
	_, err := recordRetry(ctx, func() (struct{}, error) {
		if _, err := d.DB.NewRaw(updateUserLookupSQL, tag, userID).Exec(ctx); err != nil {
			return struct{}{}, fmt.Errorf("authz: update user email_lookup: %w", err)
		}
		return struct{}{}, nil
	})
	return err
}

func (d *BunUserDirectory) SetEncryptedEmail(ctx context.Context, userID uuid.UUID, ciphertext string) error {
	if d == nil || d.DB == nil {
		return fmt.Errorf("authz: BunUserDirectory has no *bun.DB")
	}
	if userID == uuid.Nil || ciphertext == "" {
		return fmt.Errorf("authz: SetEncryptedEmail requires a user id and non-empty ciphertext")
	}
	_, err := recordRetry(ctx, func() (struct{}, error) {
		if _, err := d.DB.NewRaw(updateEncryptedEmailSQL, ciphertext, userID).Exec(ctx); err != nil {
			return struct{}{}, fmt.Errorf("authz: update user encrypted_email: %w", err)
		}
		return struct{}{}, nil
	})
	return err
}

// Compile-time conformance: the Bun directory persists the TKT-128
// dual-write ciphertext (EncryptedEmailWriter seam).
var _ EncryptedEmailWriter = (*BunUserDirectory)(nil)

// BunTenantDirectory is the SQL-backed TenantDirectory.
type BunTenantDirectory struct {
	DB *bun.DB
}

// NewBunTenantDirectory returns a directory on db. A nil db panics
// (fail-fast at wiring, mirroring NewBunUserDirectory).
func NewBunTenantDirectory(db *bun.DB) *BunTenantDirectory {
	if db == nil {
		panic("authz: NewBunTenantDirectory requires a non-nil *bun.DB")
	}
	return &BunTenantDirectory{DB: db}
}

// Compile-time conformance.
var _ TenantDirectory = (*BunTenantDirectory)(nil)

// Compile-time conformance: the id-keyed channel door (TKT-191) is
// OPEN on the production directory, so a request that presents a tenant
// channel can be resolved. The optional interface means a build that
// lacks it fails closed at runtime instead of silently serving the
// shared regime.
var _ TenantIDDirectory = (*BunTenantDirectory)(nil)

// ResolveTenant implements TenantDirectory. The optional statuses
// argument defaults to {'active'}; passing {'active','pending_accept'}
// is the invite-accept-only widening (see selectActiveTenantBySlugSQL).
// Zero rows (unknown slug or a non-allowed status — the SQL predicate
// does not distinguish) collapse onto ErrEnrollmentDenied with the
// single generic message: the no-oracle rule holds at the storage
// layer. Multiple rows is corrupt data (slug UNIQUE should make it
// unreachable) and fails closed loud. A nil handle fails closed
// non-Denied (never "unknown tenant" on outage).
//
// The returned SchemaName is the ROW's stored value, read in the same
// query as the id — not a value recomputed from the slug. That is the
// whole point of TKT-141 F3: the resolver's cross-check is only
// meaningful if this seam reports the row.
func (d *BunTenantDirectory) ResolveTenant(ctx context.Context, slug string, statuses ...string) (TenantResolution, error) {
	if d == nil || d.DB == nil {
		return TenantResolution{}, fmt.Errorf("authz: BunTenantDirectory has no *bun.DB")
	}
	if slug == "" {
		return TenantResolution{}, ErrEnrollmentDenied
	}
	allowed := bun.List(resolveTenantStatuses(statuses))
	rows, err := recordRetry(ctx, func() ([]models.Tenant, error) {
		var out []models.Tenant
		if err := d.DB.NewRaw(selectActiveTenantBySlugSQL, slug, allowed).Scan(ctx, &out); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil
			}
			return nil, fmt.Errorf("authz: resolve tenant by slug: %w", err)
		}
		return out, nil
	})
	if err != nil {
		return TenantResolution{}, err
	}
	switch len(rows) {
	case 0:
		return TenantResolution{}, ErrEnrollmentDenied
	case 1:
		if rows[0].ID == uuid.Nil {
			return TenantResolution{}, fmt.Errorf("authz: tenant row has nil id")
		}
		return TenantResolution{ID: rows[0].ID, SchemaName: rows[0].SchemaName, Slug: rows[0].Slug, Status: rows[0].Status}, nil
	default:
		return TenantResolution{}, fmt.Errorf("authz: multiple tenants share one slug")
	}
}

// ResolveTenantByID implements the optional TenantIDDirectory seam
// (TKT-191). The id-keyed twin of ResolveTenant, and deliberately the
// same shape of resolution rather than a second policy:
//
//   - the frozen 'active' gate lives in the query, so unknown and
//     inactive collapse onto the single ErrEnrollmentDenied message —
//     presenting an id is not a tenant-existence oracle;
//   - the row's own slug AND schema_name are reported verbatim, which is
//     what makes ResolveTenantChannelByID's F3 cross-check meaningful;
//   - a nil uuid denies before any query (an absent channel never
//     reaches here, and uuid.Nil is never a tenant);
//   - a nil handle or a genuine failure fails closed non-Denied.
//
// The multi-row arm is unreachable (id is the primary key) and fails
// closed loud, same as the slug arm.
func (d *BunTenantDirectory) ResolveTenantByID(ctx context.Context, id uuid.UUID) (TenantResolution, error) {
	if d == nil || d.DB == nil {
		return TenantResolution{}, fmt.Errorf("authz: BunTenantDirectory has no *bun.DB")
	}
	if id == uuid.Nil {
		return TenantResolution{}, ErrEnrollmentDenied
	}
	rows, err := recordRetry(ctx, func() ([]models.Tenant, error) {
		var out []models.Tenant
		if err := d.DB.NewRaw(selectActiveTenantByIDSQL, id).Scan(ctx, &out); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil
			}
			return nil, fmt.Errorf("authz: resolve tenant by id: %w", err)
		}
		return out, nil
	})
	if err != nil {
		return TenantResolution{}, err
	}
	switch len(rows) {
	case 0:
		return TenantResolution{}, ErrEnrollmentDenied
	case 1:
		if rows[0].ID == uuid.Nil || rows[0].ID != id {
			// The row that came back is not the row that was asked for:
			// a directory that cannot honour its own key contract is a
			// misconfiguration, and a channel built on it would address
			// a tenant the caller never named.
			return TenantResolution{}, fmt.Errorf("authz: tenant row does not match the requested id")
		}
		return TenantResolution{ID: rows[0].ID, SchemaName: rows[0].SchemaName, Slug: rows[0].Slug, Status: rows[0].Status}, nil
	default:
		return TenantResolution{}, fmt.Errorf("authz: multiple tenants share one id")
	}
}

// IndustryForTenant implements industryReader (TKT-103d): it returns
// the tenancy's stored industry verbatim, behind the frozen 'active'
// gate. Unknown and inactive collapse onto the same generic refusal.
// The industryReader method set carries no ctx (pinned signature), so
// the read runs on context.Background().
func (d *BunTenantDirectory) IndustryForTenant(id uuid.UUID) (string, error) {
	if d == nil || d.DB == nil {
		return "", fmt.Errorf("authz: BunTenantDirectory has no *bun.DB")
	}
	if id == uuid.Nil {
		return "", ErrEnrollmentDenied
	}
	var industry string
	_, err := recordRetry(context.Background(), func() (struct{}, error) {
		if err := d.DB.NewRaw(selectTenantIndustrySQL, id).Scan(context.Background(), &industry); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return struct{}{}, ErrEnrollmentDenied
			}
			return struct{}{}, fmt.Errorf("authz: read tenant industry: %w", err)
		}
		if industry == "" {
			return struct{}{}, ErrEnrollmentDenied
		}
		return struct{}{}, nil
	})
	if err != nil {
		return "", err
	}
	return industry, nil
}
