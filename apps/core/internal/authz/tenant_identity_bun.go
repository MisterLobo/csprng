package authz

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/models"
)

// Production Bun adapter for the tenant-scoped identity seams
// (TKT-141 Slice 2, ADR-025 §§4–6).
//
// SCOPE DISCIPLINE
//
// Every identity statement runs on a TENANT-SCOPED handle (a
// models.NewTenantDB pool whose connections carry
// `search_path = tenant_{slug}`), so the tenant tables are addressed
// UNQUALIFIED and the handle is the only thing that decides which
// tenant a statement can touch. The one exception is the
// platform-global pending-invite table, which is addressed explicitly
// as `public.pending_admin_invites` — deliberately, because that table
// is platform-global by construction (ADR-025:51) and must be
// unambiguous on a handle whose search_path points at a tenant.
//
// This adapter holds NO shared/public identity handle on purpose: the
// shared regime (B1/ops + the legacy rows S5 splits) is served by
// BunMembershipRepository through the MembershipRepository contract, and
// giving this store a public handle would make a cross-regime fallback
// possible — the dual-authority + disclosure class ADR-025:111/:35
// forbids. The only public surface here is the pending-invite table,
// which holds no identity, no credential and no `sub`.
//
// TRANSACTIONS
//
// The ceremony and both accept branches run inside ONE transaction on
// the tenant handle (users → ident → memberships, plus the invite
// consume/destroy). Because the pending table is addressed
// schema-qualified, the B1 first-admin branch destroys its global row
// in the same transaction that materializes the tenant identity — the
// crash-safety property ADR-025:51 asks for (commit together or roll
// both back).
//
// HANDLE LIFECYCLE
//
// A tenant handle is opened per operation and closed when the operation
// finishes: models.NewTenantDB OWNS its pool, and pooling one handle
// per live tenant forever would be an unbounded resource leak with no
// eviction story. The cost is one pool per ceremony/exchange. Swapping
// in a bounded, tenant-keyed handle cache is a recorded follow-up
// (measure first: the per-connection startup is the expensive part, and
// the pool is created lazily).
//
// NO RLS WRAPPER: tenant tables carry no RLS policies — the schema IS
// the boundary (architecture.md:93, ADR-004:26) — so these statements
// run on a plain transaction, not db.RunInTxWithRLS.

// TenantDBOpener opens a *bun.DB scoped to one tenant schema. The
// production implementation wraps models.NewTenantDB(dsn, slug); the
// tests inject a fake-driver opener. Implementations MUST return a
// handle whose connections carry the tenant's search_path — that handle
// is the isolation boundary for every unqualified statement below.
type TenantDBOpener func(schema string) (*bun.DB, error)

// SQL fragments. Package-level constants so the tests can diff them
// against the 000025 tenant_template shape and against the models
// (the repo convention from bun_repo.go and enrollment_bun.go).
//
// Every identity statement names a TENANT table (users, ident,
// memberships, invitations) — the schema comes from the handle. The
// pending-invite statements name `public.pending_admin_invites`
// explicitly, because that table is platform-global and must not be
// mistaken for a tenant table by a future reader.
const (
	// selectTenantIdentBySubSQL resolves a presented tenant-local
	// login identifier. Byte-exact: a tenant-local `sub` is a fresh
	// opaque value with no "@" in it, so no email fold can reach it
	// (and none should — the email lives on the anchor, not here).
	selectTenantIdentBySubSQL = `
SELECT sub, user_id, record, created_at, updated_at
FROM ident
WHERE sub = ?
`

	// selectTenantIdentByUserSQL finds the identity a derived user id
	// already owns. This is the convergence read: a re-run ceremony in
	// the same tenant lands here (ident.user_id is UNIQUE, so one
	// identity can hold exactly one credential).
	selectTenantIdentByUserSQL = `
SELECT sub, user_id, record, created_at, updated_at
FROM ident
WHERE user_id = ?
`

	// insertTenantUserSQL materializes the tenant-local identity row.
	// NO display_name column (TKT-208a Q3, TKT-208b): the profile
	// name's home is the PARTY row (consumers.display_name /
	// providers.display_name), written by the enrollment party-row
	// insert in ensureTenantIdentityTx in this same transaction — the
	// shared atomic commit (parent RULING 1b) is what keeps the DROP
	// of tenant.users.display_name (000040) and the replacement write
	// from opening an inter-landing window where the name has no home.
	insertTenantUserSQL = `
INSERT INTO users (id, created_at, updated_at)
VALUES (?, NOW(), NOW())
ON CONFLICT (id) DO NOTHING
`

	// insertConsumerPartyRowSQL / insertProviderPartyRowSQL are the
	// TKT-208c enrollment writer: the party row materializes in the
	// SAME transaction as the identity triple (users → ident →
	// memberships → party row), so a rollback removes all four and a
	// commit lands all four — the umbrella AC's atomicity bar. Both
	// are unqualified tenant tables on the tenant-scoped handle, like
	// every other statement in this file.
	//
	// What the writer carries per row (the ruled field list, parent
	// :106, as far as a ruled storage shape exists — see TKT-208b's
	// 2026-11-04 decision row for the full accounting):
	//   - user_id: the ruled linkage (TKT-208a Q1), logical-only. The
	//     ON CONFLICT (user_id) DO NOTHING keeps a concurrent or
	//     re-run ceremony idempotent at the party leg too (user_id is
	//     UNIQUE on both party tables, so one identity holds at most
	//     one party row per party).
	//   - display_name: the Q3 home. The enrollment request carries
	//     the profile name in flight (TenantEnrollment.DisplayName);
	//     the "pending" placeholder is the same honesty rule the
	//     dropped users.display_name writer used — the column is NOT
	//     NULL, so an unnamed enrollment still lands a row, and the
	//     profile surface replaces the placeholder with the real name.
	//   - provider slug: minted by providerSlugForUser below —
	//     deterministic from the derived tenant-local user id, so a
	//     re-run ceremony derives the same slug and the UNIQUE slug
	//     constraint can never collide with itself.
	//
	// What the writer deliberately does NOT carry: no email /
	// email_lookup (the anchor owns blind-index routing; a per-tenant
	// tag would be a cross-tenant correlator at rest), no L3 column
	// (forbidden as a class on party rows), no sealed blob (nothing
	// may be sealed until the L1 root resolves — TKT-181/TKT-189),
	// and no title/bio/avatar or Terms column (none has a ruled
	// storage shape: signup-fields §6 routes bio to
	// provider_embeddings, avatar to an object reference TBD, and the
	// Terms record is "shape TBD" — no column is cut against an
	// undetermined set).
	insertConsumerPartyRowSQL = `
INSERT INTO consumers (id, user_id, display_name, status, created_at, updated_at)
VALUES (gen_random_uuid(), ?, ?, 'active', NOW(), NOW())
ON CONFLICT (user_id) DO NOTHING
`

	// TKT-103d D6g: the release decision is the ONLY writer of
	// providers.status = 'active'. The enrollment party-row creation
	// therefore creates the row NON-active ('registered'); only the
	// release decision (the auto-release edge / the human approval
	// edge) may write 'active'.
	insertProviderPartyRowSQL = `
INSERT INTO providers (id, user_id, slug, display_name, status, created_at, updated_at)
VALUES (gen_random_uuid(), ?, ?, ?, 'registered', NOW(), NOW())
ON CONFLICT (user_id) DO NOTHING
`

	// updateTenantUserWrappedKeysSQL stores the enrollment ceremony's
	// seven opaque L1 positions onto one tenant.users row (TKT-125k,
	// the StoreWrappedKeys writer; TKT-125r extended it from five to
	// seven). Exactly the read-path positions (the FetchBundle set) —
	// no other column, including updated_at, is touched: the ticket's
	// "exactly the five" pin is literal, and a timestamp bump would be
	// a sixth write no reader needs. Unqualified `users`: the handle
	// carries the tenant search_path (scope discipline above). Every
	// identifier is double-quoted: the mixed-case columns
	// (`wrapped_rootKEK`, `rootKEK_wrap_salt`) are case-sensitive in
	// the reviewed chain (TKT-125f: quoted identifiers preserve the
	// case), and an unquoted reference would fold to lowercase and
	// miss. Column vocabulary lives here and in models (bundle
	// accessors) only — the server transport references rows and
	// bundles, never identifiers.
	//
	// POSITIONS 6-7 ARE CONDITIONAL (TKT-125r, 2026-10-12 store ruling):
	// `wrapped_kek_identity` and `wrapped_kek_identity_nonce` are
	// OPTIONAL on the store leg — an ABSENT (nil/empty) position means
	// "do not write this column", implemented as a COALESCE against the
	// stored value so an absent position can never clobber a sealed
	// one. Why: a client built before TKT-125r posts only positions
	// 1-5, and the TKT-125k empty-position denial stays scoped to
	// those five — a required identity position would refuse every
	// pre-ticket client's birth write outright, which is the failure
	// append-only contract evolution exists to avoid. The converse —
	// an always-overwrite SET — would NULL a sealed identity wrap when
	// an old client re-stores 1-5, which is exactly the clobber the
	// TKT-125k ruling forbids. COALESCE distinguishes "absent" from
	// "clobber" structurally, with no second writer and no separate RPC.
	//
	// NULL semantics of the COALESCE: an absent position arrives as a
	// NULL argument (`?` bound from a nil []byte), so COALESCE keeps
	// stored value. A PRESENT but zero-length position would also
	// bind NULL under pgx — deliberately identical to absent, because
	// the gateway's optionalBytes/empty decoding never forwards a
	// zero-length identity blob (an absent body field decodes to
	// undefined and is simply not sent), so "present but empty" is not
	// a reachable state on this leg.
	//
	// POSITIONS 8-10 ARE ONE PREDICATE (TKT-125u, 2026-10-12, security
	// finding S4): `wrapped_own_data_key`, `wrapped_own_data_key_nonce`
	// and `own_data_kek_salt` are written ALL OR NOTHING. The three are
	// cryptographically inseparable — the KEK is HKDF over the CRK with
	// that salt, so the wrap alone is unopenable — so the per-column
	// COALESCE shape used for 6-7 is deliberately NOT copied here: it
	// could mint a TORN row (a new wrap beside a stale salt, or a new
	// salt beside a stale wrap). A torn row is non-NULL, hence served
	// OUTSIDE the completeness gate, and reads on the fetch leg as a
	// sealed wrap that can never be opened — converting the truthful
	// "enrolled, own-data key not yet wrapped" NULL state into a
	// liveness lie (class: correctness/availability, not
	// confidentiality — the mixed blob fails closed on open). Presence
	// is therefore decided ONCE over the bundle in
	// ownDataBundlePresent and the SQL branches to two shapes at build
	// time: all three present → three unconditional SETs; all three
	// absent → three COALESCE-against-current SETs. A PARTIAL bundle
	// (one or two of the three) matches NEITHER shape and is refused by
	// the writer as ErrEnrollmentInvalid before any statement is built
	// — the same fail-closed shape judgement as an empty position 1-5,
	// never a mixed write.
	updateTenantUserWrappedKeysSQL = `
UPDATE users
SET "wrapped_crk" = ?,
    "wrapped_crk_nonce" = ?,
    "wrapped_rootKEK" = ?,
    "wrapped_rootKEK_nonce" = ?,
    "rootKEK_wrap_salt" = ?,
    "wrapped_kek_identity" = COALESCE(?, "wrapped_kek_identity"),
    "wrapped_kek_identity_nonce" = COALESCE(?, "wrapped_kek_identity_nonce"),
    "wrapped_own_data_key" = COALESCE(?, "wrapped_own_data_key"),
    "wrapped_own_data_key_nonce" = COALESCE(?, "wrapped_own_data_key_nonce"),
    "own_data_kek_salt" = COALESCE(?, "own_data_kek_salt")
WHERE id = ?
`

	// updateTenantUserWrappedKeysPresentSQL is the all-own-data-present
	// branch of the writer: three unconditional SETs, so a store that
	// carries the whole triplet overwrites the stored triplet exactly.
	// Kept as a separate constant rather than a CASE expression so the
	// two shapes are reviewable side by side and the conditional is a
	// plain Go branch on one boolean, not SQL-injected per call.
	updateTenantUserWrappedKeysPresentSQL = `
UPDATE users
SET "wrapped_crk" = ?,
    "wrapped_crk_nonce" = ?,
    "wrapped_rootKEK" = ?,
    "wrapped_rootKEK_nonce" = ?,
    "rootKEK_wrap_salt" = ?,
    "wrapped_kek_identity" = COALESCE(?, "wrapped_kek_identity"),
    "wrapped_kek_identity_nonce" = COALESCE(?, "wrapped_kek_identity_nonce"),
    "wrapped_own_data_key" = ?,
    "wrapped_own_data_key_nonce" = ?,
    "own_data_kek_salt" = ?
WHERE id = ?
`

	// insertTenantIdentSQL carries the verifier envelope for THIS
	// tenant only. ON CONFLICT (sub) DO NOTHING keeps a concurrent
	// ceremony idempotent; the caller re-reads on conflict (the
	// ensureIdentityTx ordering reads before it writes).
	insertTenantIdentSQL = `
INSERT INTO ident (sub, user_id, record, created_at, updated_at)
VALUES (?, ?, ?, NOW(), NOW())
ON CONFLICT (sub) DO NOTHING
`

	// insertTenantMembershipSQL mirrors AssignRole's re-grant
	// semantics (a re-grant after a revocation clears revoked_at)
	// so an offboard/onboard cycle behaves identically tenant-side.
	//
	// TKT-103d AC6c: the ON CONFLICT arm also RESETS the verification
	// state. A revoked-and-re-granted membership must never return
	// with its verified mark intact: the re-grant starts at
	// registered (verification_status = 'registered'), clears the
	// verification fields, and clears the recorded requirement list —
	// the provider must re-prove against the list now in force.
	insertTenantMembershipSQL = `
INSERT INTO memberships (user_id, role, granted_at, revoked_at, revoked_by, verification_status)
VALUES (?, ?, NOW(), NULL, NULL, 'registered')
ON CONFLICT (user_id, role) DO UPDATE
    SET revoked_at = NULL, revoked_by = NULL,
        verification_status = 'registered',
        verified_at = NULL, verification_expires_at = NULL,
        verified_by = NULL, verified_requirement_list = NULL
`

	// revokeTenantMembershipSQL is the TKT-103d AC6c revocation
	// writer: it voids the verification state (verification_status
	// NULL, verification fields cleared) so a revoked membership
	// holds NOTHING bookable. The providers.status = 'inactive'
	// write lives in revokeTenantProviderSQL below (same tx).
	revokeTenantMembershipSQL = `
UPDATE memberships
SET revoked_at = NOW(), revoked_by = ?,
    verification_status = NULL,
    verified_at = NULL, verification_expires_at = NULL,
    verified_by = NULL, verified_requirement_list = NULL
WHERE user_id = ? AND role = ? AND revoked_at IS NULL
`

	// revokeTenantProviderSQL closes the D6g gate on revocation: the
	// provider identity row is located through providers.user_id
	// (000040_party_row_linkage) and written 'inactive', so the
	// booking gate stays closed. It runs in the same transaction as
	// revokeTenantMembershipSQL.
	revokeTenantProviderSQL = `
UPDATE providers
SET status = 'inactive', updated_at = NOW()
WHERE user_id = ?
`

	// selectTenantRolesSQL reads the identity's ACTIVE grants. Revoked
	// rows are invisible at the application boundary (the same rule
	// the shared path applies), and ORDER BY role makes the role list
	// deterministic without a sort in Go.
	selectTenantRolesSQL = `
SELECT user_id, role, granted_at, granted_by, revoked_at, revoked_by
FROM memberships
WHERE user_id = ? AND revoked_at IS NULL
ORDER BY role
`

	// selectTenantInvitationSQL is the tenant-bound accept lookup.
	// FOR UPDATE serializes concurrent acceptors behind the row lock,
	// so the capability cannot be spent twice (the shared path's
	// §3.6 analogue).
	selectTenantInvitationSQL = `
SELECT id, email, email_lookup, encrypted_email, role, token, expires_at, accepted_at, accepted_by, created_by, created_at
FROM invitations
WHERE token = ?
FOR UPDATE
`

	markTenantInvitationSQL = `
UPDATE invitations
SET accepted_at = NOW(), accepted_by = ?
WHERE id = ?
`

	// selectPendingAdminInviteSQL peeks the platform-global pending row
	// (no lock: the peek only learns which tenant the token addresses
	// and authorizes nothing).
	selectPendingAdminInviteSQL = `
SELECT id, tenant_slug, email, email_lookup, encrypted_email, role, token, expires_at, created_by, created_at
FROM public.pending_admin_invites
WHERE token = ?
`

	// selectPendingAdminInviteForUpdateSQL is the authoritative read
	// inside the accept transaction.
	selectPendingAdminInviteForUpdateSQL = `
SELECT id, tenant_slug, email, email_lookup, encrypted_email, role, token, expires_at, created_by, created_at
FROM public.pending_admin_invites
WHERE token = ?
FOR UPDATE
`

	// insertPendingAdminInviteSQL is the B1 provisioning/sales door.
	// It writes an EMAIL-ONLY row: no user id, no credential, no `sub`
	// (ADR-025:51 forbids materializing identity at issuance).
	insertPendingAdminInviteSQL = `
INSERT INTO public.pending_admin_invites (id, tenant_slug, email, email_lookup, encrypted_email, role, token, expires_at, created_by, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NOW())
RETURNING id, tenant_slug, email, email_lookup, encrypted_email, role, token, expires_at, created_by, created_at
`

	// deletePendingAdminInviteSQL is the CONSUME-AND-DESTROY step. The
	// id + token predicate makes it idempotent-by-target: a retry after
	// a successful destroy matches zero rows, which the caller treats
	// as "already consumed" rather than as an error.
	deletePendingAdminInviteSQL = `
DELETE FROM public.pending_admin_invites
WHERE id = ? AND token = ?
`
)

// providerSlugForUser mints the provider row's slug from the derived
// tenant-local user id: `p_` + the first 12 hex digits of the id.
// Deterministic (a re-run ceremony for the same identity derives the
// same slug, and user_id is UNIQUE per tenant, so no two rows in a
// tenant can derive the same slug). The slug is a
// deliberately-published identifier (tenant.go:192-194), never a
// capability — it is not derived from any anchor value, so it carries
// no cross-tenant identity.
func providerSlugForUser(userID uuid.UUID) string {
	const digits = "0123456789abcdef"
	var hex []byte
	for _, b := range userID {
		hex = append(hex, digits[b>>4], digits[b&0x0f])
	}
	return "p_" + string(hex[:12])
}

// UpdateTenantUserWrappedKeys stores the opaque L1 fetch-bundle
// positions onto one tenant.users row (TKT-125k, the StoreWrappedKeys
// writer). db is a tenant-scoped handle (its search_path IS the tenant
// boundary — see the scope discipline above); the bundle travels
// verbatim, never interpreted here (ADR-001 non-unwrap rule,
// ADR-026 §3).
//
// It reports rows affected so the caller can collapse a missing row
// onto its no-oracle denial without a preceding existence read (a
// read-then-write would fork the verdict between absent and present
// rows — the exact oracle the transport must not offer). Any exec
// failure is wrapped as ErrTenancyUnavailable (infra, never a
// verdict); a nil handle or nil user id is caller misuse and fails
// the same closed way.
func UpdateTenantUserWrappedKeys(ctx context.Context, db *bun.DB, userID uuid.UUID, bundle models.UserFetchBundle) (int64, error) {
	if db == nil {
		return 0, fmt.Errorf("%w: wrapped-key store has no tenant handle", ErrTenancyUnavailable)
	}
	if userID == uuid.Nil {
		return 0, fmt.Errorf("%w: wrapped-key store needs a user id", ErrEnrollmentInvalid)
	}
	// TKT-125u: the own-data triplet is ONE artifact in three columns
	// (the KEK is HKDF over the CRK with that salt), so presence is
	// decided ONCE here and applied to all three. A PARTIAL bundle —
	// one or two of the three present — matches neither branch and is
	// refused as a shape failure before any statement is built, exactly
	// as an empty position 1-5 is: a torn row (new wrap beside a stale
	// salt, or a new salt beside a stale wrap) would be non-NULL and
	// therefore served OUTSIDE the completeness gate, reading on the
	// fetch leg as a sealed wrap that can never be opened. ErrEnrollmentInvalid
	// (not ErrTenancyUnavailable) because this is the caller's shape,
	// not the venue's fault — the same classification the transport
	// gives an empty mandatory position.
	ownDataPresent, err := ownDataBundlePresent(bundle)
	if err != nil {
		return 0, err
	}
	var res sql.Result
	if ownDataPresent {
		// All three present: unconditional SETs, so the whole triplet
		// is replaced together. The 6-7 identity pair stays COALESCEd
		// in both branches — it is a pair that always travels
		// together, which is why the per-column shape is safe there.
		res, err = db.NewRaw(updateTenantUserWrappedKeysPresentSQL,
			bundle.Crk, bundle.CrkNonce, bundle.RootKek, bundle.RootKekNonce, bundle.RootKekSalt,
			bundle.KekIdentity, bundle.KekIdentityNonce,
			bundle.OwnDataKey, bundle.OwnDataKeyNonce, bundle.OwnDataKEKSalt,
			userID,
		).Exec(ctx)
	} else {
		// All three absent: COALESCE against the stored values, so a
		// pre-ticket (or own-data-legless) store never clobbers a
		// sealed own-data triplet. An absent position arrives as a nil
		// []byte and binds NULL, which COALESCE keeps the stored value
		// for.
		res, err = db.NewRaw(updateTenantUserWrappedKeysSQL,
			bundle.Crk, bundle.CrkNonce, bundle.RootKek, bundle.RootKekNonce, bundle.RootKekSalt,
			bundle.KekIdentity, bundle.KekIdentityNonce,
			bundle.OwnDataKey, bundle.OwnDataKeyNonce, bundle.OwnDataKEKSalt,
			userID,
		).Exec(ctx)
	}
	if err != nil {
		return 0, fmt.Errorf("%w: store wrapped keys: %v", ErrTenancyUnavailable, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("%w: store wrapped keys count: %v", ErrTenancyUnavailable, err)
	}
	return rows, nil
}

// ownDataBundlePresent decides the ONE presence predicate for the
// three own-data positions (TKT-125u, security finding S4). It reports
// true only when ALL THREE are present; false only when NONE is; and
// ErrEnrollmentInvalid for the mixed cases — one or two of the three.
//
// The predicate is deliberately a single function over the whole bundle
// rather than three independent COALESCEs: the wrap, its nonce and the
// KEK salt are one artifact in three columns (the KEK is HKDF over the
// CRK with that salt, so the wrap alone is unopenable), and a partial
// write would mint a torn row that is served outside the completeness
// gate and reads as a sealed-but-unopenable wrap. Computing it here —
// before the statement is built — is what makes the mixed shape
// unreachable rather than merely discouraged.
//
// "Present" means a non-empty slice. A zero-length position is treated
// as absent for the same reason pgx binds it NULL: the gateway never
// forwards a zero-length blob (an absent body field decodes to
// undefined and is simply omitted), so "present but empty" is not a
// reachable state on this leg, and treating it as absent keeps the
// non-clobbering direction in both branches.
func ownDataBundlePresent(bundle models.UserFetchBundle) (bool, error) {
	key := len(bundle.OwnDataKey) > 0
	nonce := len(bundle.OwnDataKeyNonce) > 0
	salt := len(bundle.OwnDataKEKSalt) > 0
	switch {
	case key && nonce && salt:
		return true, nil
	case !key && !nonce && !salt:
		return false, nil
	default:
		return false, fmt.Errorf(
			"%w: own-data positions travel together — got wrap=%t nonce=%t salt=%t, want all three or none",
			ErrEnrollmentInvalid, key, nonce, salt,
		)
	}
}

// BunTenantIdentityStore is the production TenantIdentityStore +
// PendingAdminInviteStore.
//
// DB is the platform handle used ONLY for the pending-invite table;
// OpenTenant produces the tenant-scoped handles every identity
// statement runs on. A nil DB or a nil opener fails closed
// (ErrTenancyUnavailable) — never a silent denial.
//
// BlindIndex is the HMAC blind-index sealer AcceptPendingAdminInvite
// derives the bound-email tag through (field injection, set
// post-construction by the wiring — the BunMembershipRepository /
// BunUserDirectory precedent; NewBunTenantIdentityStore keeps its
// (db, openTenant) signature). A nil BlindIndex fails closed on
// tagged rows (generic ErrInvitationNotFound); tag-less legacy rows
// keep the EqualFold fallback and never reach the sealer (TKT-318).
type BunTenantIdentityStore struct {
	DB         *bun.DB
	OpenTenant TenantDBOpener
	Now        func() time.Time
	BlindIndex BlindIndexer
}

// NewBunTenantIdentityStore wires the store. db is the platform handle
// (pending invites only) and openTenant produces tenant handles; both
// are required, so a misconfigured Run() fails at startup rather than
// at the first accept.
func NewBunTenantIdentityStore(db *bun.DB, openTenant TenantDBOpener) *BunTenantIdentityStore {
	if db == nil {
		panic("authz: NewBunTenantIdentityStore requires a non-nil *bun.DB")
	}
	if openTenant == nil {
		panic("authz: NewBunTenantIdentityStore requires a non-nil TenantDBOpener")
	}
	return &BunTenantIdentityStore{DB: db, OpenTenant: openTenant}
}

// Compile-time conformance: the Bun store satisfies both S2 seams. A
// signature drift on either interface fails the build here.
var (
	_ TenantIdentityStore     = (*BunTenantIdentityStore)(nil)
	_ PendingAdminInviteStore = (*BunTenantIdentityStore)(nil)
	_ TenantVerifierReader    = (*BunTenantIdentityStore)(nil)
)

func (s *BunTenantIdentityStore) clock() time.Time {
	if s != nil && s.Now != nil {
		return s.Now()
	}
	return time.Now().UTC()
}

// withTenantHandle runs fn against a fresh tenant-scoped handle for
// ch's schema, closing the handle afterwards. It fails closed before
// touching the opener when the store or the channel is unusable.
func (s *BunTenantIdentityStore) withTenantHandle(ctx context.Context, ch TenantChannel, fn func(handle *bun.DB) error) error {
	if s == nil || s.OpenTenant == nil {
		return fmt.Errorf("%w: tenant identity store is not wired", ErrTenancyUnavailable)
	}
	if ch.IsZero() {
		return ErrNoTenantChannel
	}
	handle, err := s.OpenTenant(ch.Schema)
	if err != nil {
		return fmt.Errorf("%w: open tenant handle: %v", ErrTenancyUnavailable, err)
	}
	if handle == nil {
		return fmt.Errorf("%w: open tenant handle returned nil", ErrTenancyUnavailable)
	}
	defer func() { _ = handle.Close() }()
	return fn(handle)
}

// GetTenantVerifier implements TenantVerifierReader: the verifier
// bytes for loginID inside the channel's tenant `ident` table, read
// through withTenantHandle on ch.Schema (so the schema IS the
// boundary — no tenant_id predicate, no shared table), copied across
// the boundary. Byte-exact: a tenant-local `sub` carries no "@", so
// no email fold applies. A miss is ErrTenantIdentityNotFound (the
// resolve layer's dummy path); any other failure is
// ErrTenancyUnavailable (fail closed, never a denial).
func (s *BunTenantIdentityStore) GetTenantVerifier(ctx context.Context, ch TenantChannel, loginID string) ([]byte, error) {
	if loginID == "" {
		return nil, ErrTenantIdentityNotFound
	}
	var record []byte
	err := s.withTenantHandle(ctx, ch, func(handle *bun.DB) error {
		var row models.TenantIdent
		if err := handle.NewRaw(selectTenantIdentBySubSQL, loginID).Scan(ctx, &row); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrTenantIdentityNotFound
			}
			return fmt.Errorf("%w: tenant verifier lookup: %v", ErrTenancyUnavailable, err)
		}
		record = append([]byte(nil), row.Record...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return record, nil
}

// LookupIdentity implements TenantIdentityStore: the presented
// tenant-local identifier resolves to an identity AND its active roles,
// inside one tenant only.
func (s *BunTenantIdentityStore) LookupIdentity(ctx context.Context, ch TenantChannel, loginID string) (TenantIdentity, error) {
	if loginID == "" {
		return TenantIdentity{}, ErrTenantIdentityNotFound
	}
	var out TenantIdentity
	err := s.withTenantHandle(ctx, ch, func(handle *bun.DB) error {
		var row models.TenantIdent
		if err := handle.NewRaw(selectTenantIdentBySubSQL, loginID).Scan(ctx, &row); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrTenantIdentityNotFound
			}
			return fmt.Errorf("%w: tenant ident lookup: %v", ErrTenancyUnavailable, err)
		}
		roles, err := tenantActiveRoles(ctx, handle, row.UserID)
		if err != nil {
			return err
		}
		if len(roles) == 0 {
			// Known identifier, no active grant: no tenancy to mint
			// (the membership-less rule, tenant-side).
			return ErrTenantIdentityNotFound
		}
		out = TenantIdentity{UserID: row.UserID, LoginID: row.Sub, TenantID: ch.TenantID, Roles: roles}
		return nil
	})
	if err != nil {
		return TenantIdentity{}, err
	}
	return out, nil
}

// LookupIdentityByUserID implements TenantIdentityStore: LookupIdentity
// entered by the derived user id instead of the presented login
// identifier. It is the landing step of the email start point — the
// anchor resolves to a `public.users.id`, `DeriveTenantUserID` turns that
// into this tenant's user id, and this read finds the identity it owns.
//
// Same handle discipline as LookupIdentity: read through withTenantHandle
// on ch.Schema, so the schema IS the boundary and no tenant_id predicate
// is needed or wanted. The tenancy gate is the same — `tenantActiveRoles`
// on the resolved user, and no active grant is ErrTenantIdentityNotFound.
func (s *BunTenantIdentityStore) LookupIdentityByUserID(ctx context.Context, ch TenantChannel, userID uuid.UUID) (TenantIdentity, error) {
	if userID == uuid.Nil {
		return TenantIdentity{}, ErrTenantIdentityNotFound
	}
	var out TenantIdentity
	err := s.withTenantHandle(ctx, ch, func(handle *bun.DB) error {
		var row models.TenantIdent
		if err := handle.NewRaw(selectTenantIdentByUserSQL, userID).Scan(ctx, &row); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrTenantIdentityNotFound
			}
			return fmt.Errorf("%w: tenant ident lookup by user: %v", ErrTenancyUnavailable, err)
		}
		roles, err := tenantActiveRoles(ctx, handle, row.UserID)
		if err != nil {
			return err
		}
		if len(roles) == 0 {
			return ErrTenantIdentityNotFound
		}
		out = TenantIdentity{UserID: row.UserID, LoginID: row.Sub, TenantID: ch.TenantID, Roles: roles}
		return nil
	})
	if err != nil {
		return TenantIdentity{}, err
	}
	return out, nil
}

// TenantRolesByUserID implements TenantRolesByUserIDStore: the
// ACTIVE roles for one tenant-local user id inside one channel,
// with NO ident-row requirement — the memberships read alone
// (tenantActiveRoles). The auto-released provider grant has no
// ident row, so this is the only read that can see it
// (tenant_provider_identity.go). No roles is an empty list, not an
// error: the caller decides whether that qualifies.
func (s *BunTenantIdentityStore) TenantRolesByUserID(ctx context.Context, ch TenantChannel, userID uuid.UUID) ([]Role, error) {
	if userID == uuid.Nil {
		return nil, ErrTenantIdentityNotFound
	}
	var roles []Role
	err := s.withTenantHandle(ctx, ch, func(handle *bun.DB) error {
		r, rErr := tenantActiveRoles(ctx, handle, userID)
		if rErr != nil {
			return rErr
		}
		roles = r
		return nil
	})
	if err != nil {
		return nil, err
	}
	return roles, nil
}

// EnsureIdentity implements TenantIdentityStore: the idempotent
// per-tenant ceremony, in one transaction.
func (s *BunTenantIdentityStore) EnsureIdentity(ctx context.Context, req TenantEnrollment) (TenantIdentity, bool, error) {
	if err := validateTenantCeremony(req); err != nil {
		return TenantIdentity{}, false, err
	}
	var (
		out     TenantIdentity
		created bool
	)
	err := s.withTenantHandle(ctx, req.Channel, func(handle *bun.DB) error {
		return handle.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			ident, made, err := ensureTenantIdentityTx(ctx, tx, req, s.clock(), false)
			if err != nil {
				return err
			}
			out, created = ident, made
			return nil
		})
	})
	if err != nil {
		return TenantIdentity{}, false, err
	}
	return out, created, nil
}

// EnsureIdentOnly implements TenantIdentOnlyWriter: the TKT-396
// verified-capability path writes ONLY the ident row; auto-release
// already wrote the users row, the provider-side membership and the
// providers row. Same transaction/scope as EnsureIdentity, with the
// ident-only marker set on the flight-only request.
func (s *BunTenantIdentityStore) EnsureIdentOnly(ctx context.Context, req TenantEnrollment) (TenantIdentity, bool, error) {
	if err := validateTenantCeremony(req); err != nil {
		return TenantIdentity{}, false, err
	}
	req.IdentOnly = true
	var (
		out     TenantIdentity
		created bool
	)
	err := s.withTenantHandle(ctx, req.Channel, func(handle *bun.DB) error {
		return handle.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			ident, made, err := ensureTenantIdentityTx(ctx, tx, req, s.clock(), false)
			if err != nil {
				return err
			}
			out, created = ident, made
			return nil
		})
	})
	if err != nil {
		return TenantIdentity{}, false, err
	}
	return out, created, nil
}

// VerifyAutoReleaseRows implements AutoReleaseRowVerifier on the
// production Bun store: it confirms the exact tuple a signed capability
// claims still exists in the attached tenant schema — a users row with
// id = userID, a providers row with id = providerID AND user_id =
// userID, and an ACTIVE membership whose composite PK is
// (user_id, role = membershipRole). Explicit columns, never SELECT *.
// Any miss, mismatch or error fails closed (false).
func (s *BunTenantIdentityStore) VerifyAutoReleaseRows(ctx context.Context, ch TenantChannel, userID, providerID uuid.UUID, membershipRole string) (bool, error) {
	role := Role(membershipRole)
	if !role.IsValid() || !role.IsProviderSide() {
		return false, nil
	}
	ok := false
	err := s.withTenantHandle(ctx, ch, func(handle *bun.DB) error {
		var one int
		if err := handle.NewRaw(`SELECT 1 FROM users WHERE id = ?`, userID).Scan(ctx, &one); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil // miss → false, fail closed
			}
			return err
		}
		if err := handle.NewRaw(`SELECT 1 FROM providers WHERE id = ? AND user_id = ?`, providerID, userID).Scan(ctx, &one); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		if err := handle.NewRaw(`SELECT 1 FROM memberships WHERE user_id = ? AND role = ? AND revoked_at IS NULL`, userID, membershipRole).Scan(ctx, &one); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		ok = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return ok, nil
}

// AcceptTenantInvitation implements TenantIdentityStore: the
// tenant-bound accept branch (ADR-025:112), one transaction.
//
// The gate here is the ROLE-FREE shape only. The role is the invite
// ROW's: it is read FOR UPDATE, validated (in-matrix, never B1) and
// bound onto the ceremony below, so a caller cannot supply one and a
// malformed request cannot deny an otherwise valid invite. The bound
// role is re-asserted by the ceremony core before the grant is
// written.
func (s *BunTenantIdentityStore) AcceptTenantInvitation(ctx context.Context, ch TenantChannel, token string, req TenantEnrollment, now time.Time) (TenantIdentity, error) {
	if err := validateTenantCeremonyShape(req); err != nil {
		return TenantIdentity{}, err
	}
	if strings.TrimSpace(token) == "" {
		return TenantIdentity{}, ErrInvitationNotFound
	}
	var out TenantIdentity
	err := s.withTenantHandle(ctx, ch, func(handle *bun.DB) error {
		return handle.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			var row models.TenantInvitation
			if err := tx.NewRaw(selectTenantInvitationSQL, token).Scan(ctx, &row); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return ErrInvitationNotFound
				}
				return fmt.Errorf("%w: tenant invitation lookup: %v", ErrTenancyUnavailable, err)
			}
			if row.AcceptedAt != nil {
				return ErrInvitationAlreadyAccepted
			}
			if !now.Before(row.ExpiresAt) {
				return ErrInvitationExpired
			}
			// The invite row's bound email is the authority: the
			// ceremony must be running for THAT address (ADR-025 §3
			// issuer rule; the same binding the TKT-102 path enforced).
			if !strings.EqualFold(strings.TrimSpace(row.Email), req.BoundEmail) {
				return ErrInvitationNotFound
			}
			inviteRole := Role(row.Role)
			if !inviteRole.IsValid() || inviteRole.IsB1Platform() {
				// A tenant invite must never mint a B1 role: operator
				// identity is provisioned by the B1 lane.
				return ErrInvitationNotFound
			}
			// The role comes from the ROW, never the request.
			req.Role = inviteRole
			ident, _, err := ensureTenantIdentityTx(ctx, tx, req, now, false)
			if err != nil {
				return err
			}
			// Identity-then-consume: a crash before the commit rolls
			// both back, so a retry resumes from an unconsumed invite
			// instead of forking a second identity.
			if _, err := tx.NewRaw(markTenantInvitationSQL, ident.UserID, row.ID).Exec(ctx); err != nil {
				return fmt.Errorf("%w: mark tenant invitation accepted: %v", ErrTenancyUnavailable, err)
			}
			out = ident
			return nil
		})
	})
	if err != nil {
		return TenantIdentity{}, err
	}
	return out, nil
}

// AcceptPendingAdminInvite implements TenantIdentityStore: the B1
// first-admin branch (ADR-025:51) — materialize the tenant-scoped
// identity and DESTROY the platform-global pending row in ONE
// transaction.
//
// The gate is the ROLE-FREE shape only, for the same reason as the
// tenant-bound branch: the role belongs to the pending row, and it is
// validated and bound from that row (in-matrix, never B1) inside this
// transaction. The ceremony core re-asserts the bound role before the
// grant is written.
func (s *BunTenantIdentityStore) AcceptPendingAdminInvite(ctx context.Context, ch TenantChannel, token string, req TenantEnrollment, now time.Time) (TenantIdentity, error) {
	if err := validateTenantCeremonyShape(req); err != nil {
		return TenantIdentity{}, err
	}
	if strings.TrimSpace(token) == "" {
		return TenantIdentity{}, ErrInvitationNotFound
	}
	if s == nil || s.DB == nil {
		return TenantIdentity{}, fmt.Errorf("%w: pending-invite store has no platform handle", ErrTenancyUnavailable)
	}
	var out TenantIdentity
	// The transaction runs on the TENANT handle: the pending table is
	// addressed schema-qualified, so one connection sees both sides and
	// the identity + the destroy commit together.
	err := s.withTenantHandle(ctx, ch, func(handle *bun.DB) error {
		return handle.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			var row models.PendingAdminInvite
			if err := tx.NewRaw(selectPendingAdminInviteForUpdateSQL, token).Scan(ctx, &row); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return ErrInvitationNotFound
				}
				return fmt.Errorf("%w: pending invite lookup: %v", ErrTenancyUnavailable, err)
			}
			if !now.Before(row.ExpiresAt) {
				return ErrInvitationExpired
			}
			// The bound email is compared via the blind index
			// (row.EmailLookup) whenever the row carries a tag —
			// CLI-issued rows write email="" (sealed
			// encrypted_email carries the address), so the old
			// plaintext EqualFold could only miss. Tag-less
			// legacy rows keep the plaintext fallback. The rule
			// is shared with the InMemory mirror
			// (matchPendingInviteEmail, pii.go) and fails closed
			// onto the generic miss: no oracle (TKT-318).
			rowTag := ""
			if row.EmailLookup != nil {
				rowTag = *row.EmailLookup
			}
			if !matchPendingInviteEmail(ctx, s.BlindIndex, row.Email, rowTag, req.BoundEmail) {
				return ErrInvitationNotFound
			}
			// The addressed tenant IS the invite's tenant: a channel
			// that resolved elsewhere is not the invitee's tenant.
			if row.TenantSlug != ch.Slug {
				return ErrInvitationNotFound
			}
			pendingRole := Role(row.Role)
			if !pendingRole.IsValid() || pendingRole.IsB1Platform() {
				return ErrInvitationNotFound
			}
			req.Role = pendingRole
			// TKT-316o: a repeat invite for this (email, tenant) carries
			// a genuinely NEW OPAQUE record. Resume the established
			// identity instead of colliding on its verifier — but let
			// the core re-assert the invited role and tenancy before it
			// returns, so this is never an authz bypass.
			ident, _, err := ensureTenantIdentityTx(ctx, tx, req, now, true)
			if err != nil {
				return err
			}
			if _, err := tx.NewRaw(deletePendingAdminInviteSQL, row.ID, token).Exec(ctx); err != nil {
				return fmt.Errorf("%w: destroy pending invite: %v", ErrTenancyUnavailable, err)
			}
			out = ident
			return nil
		})
	})
	if err != nil {
		return TenantIdentity{}, err
	}
	return out, nil
}

// PeekPendingAdminInvite implements PendingAdminInviteStore: reads the
// platform-global row to learn the tenant it addresses. It authorizes
// nothing — the accept transaction re-reads FOR UPDATE.
func (s *BunTenantIdentityStore) PeekPendingAdminInvite(ctx context.Context, token string) (PendingAdminInvite, error) {
	if s == nil || s.DB == nil {
		return PendingAdminInvite{}, fmt.Errorf("%w: pending-invite store is not wired", ErrTenancyUnavailable)
	}
	if strings.TrimSpace(token) == "" {
		return PendingAdminInvite{}, ErrInvitationNotFound
	}
	var row models.PendingAdminInvite
	if err := s.DB.NewRaw(selectPendingAdminInviteSQL, token).Scan(ctx, &row); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PendingAdminInvite{}, ErrInvitationNotFound
		}
		return PendingAdminInvite{}, fmt.Errorf("%w: pending invite peek: %v", ErrTenancyUnavailable, err)
	}
	return pendingInviteToDomain(row), nil
}

// RevokeTenantMembership revokes a tenant-scoped grant (TKT-103d
// AC6c): one transaction voids the verification state (membership
// verification_status NULL, verification fields cleared — the row
// holds nothing bookable) and writes the provider identity row
// 'inactive' through the providers.user_id linkage, so the D6g gate
// stays closed. It is the only tenant-side revocation writer; the
// re-grant (insertTenantMembershipSQL's ON CONFLICT arm) resets a
// revoked row back to registered, never to verified.
func (s *BunTenantIdentityStore) RevokeTenantMembership(ctx context.Context, ch TenantChannel, userID uuid.UUID, role Role, by uuid.UUID) error {
	if !role.IsValid() {
		return fmt.Errorf("%w: %q", ErrInvalidRole, string(role))
	}
	if userID == uuid.Nil {
		return fmt.Errorf("%w: revocation needs a user id", ErrEnrollmentInvalid)
	}
	return s.withTenantHandle(ctx, ch, func(handle *bun.DB) error {
		return handle.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if _, err := tx.NewRaw(revokeTenantMembershipSQL, by, userID, string(role)).Exec(ctx); err != nil {
				return fmt.Errorf("%w: revoke membership: %v", ErrTenancyUnavailable, err)
			}
			if _, err := tx.NewRaw(revokeTenantProviderSQL, userID).Exec(ctx); err != nil {
				return fmt.Errorf("%w: deactivate provider: %v", ErrTenancyUnavailable, err)
			}
			return nil
		})
	})
}

// CreatePendingAdminInvite implements PendingAdminInviteStore: the B1
// provisioning/sales issuance door. It writes an email-only row — no
// user id, no credential, no `sub` (ADR-025:51).
func (s *BunTenantIdentityStore) CreatePendingAdminInvite(ctx context.Context, inv PendingAdminInvite) (PendingAdminInvite, error) {
	if s == nil || s.DB == nil {
		return PendingAdminInvite{}, fmt.Errorf("%w: pending-invite store is not wired", ErrTenancyUnavailable)
	}
	if inv.Email == "" || inv.Token == "" || inv.TenantSlug == "" {
		return PendingAdminInvite{}, fmt.Errorf("%w: pending invite needs a tenant slug, bound email and token", ErrEnrollmentInvalid)
	}
	if !Role(inv.Role).IsValid() || Role(inv.Role).IsB1Platform() {
		// The row addresses a TENANT admin seat, never a B1 platform
		// role — operator identity is provisioned by the B1 lane.
		return PendingAdminInvite{}, fmt.Errorf("%w: %q", ErrInvalidRole, string(inv.Role))
	}
	inv.Email = NormalizeEmail(inv.Email)
	if inv.ID == uuid.Nil {
		inv.ID = uuid.New()
	}
	if inv.ExpiresAt.IsZero() {
		inv.ExpiresAt = s.clock().Add(pendingInviteTTL)
	}
	row := models.PendingAdminInvite{
		ID:             inv.ID,
		TenantSlug:     inv.TenantSlug,
		Email:          inv.Email,
		EncryptedEmail: []byte(inv.EncryptedEmail),
		Role:           string(inv.Role),
		Token:          inv.Token,
		ExpiresAt:      inv.ExpiresAt,
		CreatedBy:      inv.CreatedBy,
	}
	if inv.EmailLookup != "" {
		tag := inv.EmailLookup
		row.EmailLookup = &tag
	}
	var out models.PendingAdminInvite
	if err := s.DB.NewRaw(
		insertPendingAdminInviteSQL,
		row.ID, row.TenantSlug, row.Email, row.EmailLookup, row.EncryptedEmail, row.Role, row.Token, row.ExpiresAt, row.CreatedBy,
	).Scan(ctx, &out); err != nil {
		return PendingAdminInvite{}, fmt.Errorf("%w: create pending invite: %v", ErrTenancyUnavailable, err)
	}
	return pendingInviteToDomain(out), nil
}

// validateTenantCeremony is the SELF-SERVE ceremony's gate: the
// role-free shape (validateTenantCeremonyShape) plus the role, which
// on this path is a server constant chosen by the audience branch
// (RoleConsumer / RoleIndependent).
func validateTenantCeremony(req TenantEnrollment) error {
	if err := validateTenantCeremonyShape(req); err != nil {
		return err
	}
	return validateTenantRole(req.Role)
}

// validateTenantCeremonyShape is the ROLE-FREE half of the ceremony
// gate: a resolved channel, a derived identity id, a fresh login
// identifier, and a verifier envelope inside the storage bound.
//
// The split is load-bearing, and it exists because of the role's
// authority, not its shape. On the invite-accept paths the role is not
// in the request AT ALL: it is bound from the invite ROW inside the
// accept transaction, because the row is the only authority for it
// (TKT-102's "roles never from the client"). A role check on the
// request therefore denies every legitimate accept — the accept paths
// ran this gate with `req.Role == ""` and returned ErrInvalidRole
// before the row was ever read, which made both accept branches dead
// in production while the hermetic in-memory fake stayed green (the
// fake binds the row's role BEFORE it validates, so it never saw the
// defect). The fix is the split, never a caller-supplied role.
//
// The role gate still holds for every entry point, because
// ensureTenantIdentityTx re-asserts it at the only place a role
// becomes a stored grant (see validateTenantRole).
func validateTenantCeremonyShape(req TenantEnrollment) error {
	if req.Channel.IsZero() {
		return ErrNoTenantChannel
	}
	if req.UserID == uuid.Nil || req.LoginID == "" {
		return fmt.Errorf("%w: tenant ceremony needs a derived identity id and a login id", ErrEnrollmentInvalid)
	}
	if len(req.Record) == 0 || len(req.Record) > MaxOpaqueRecordBytes {
		return fmt.Errorf("%w: tenant ceremony needs a verifier envelope", ErrEnrollmentInvalid)
	}
	return nil
}

// validateTenantRole is the SINGLE role gate: a role must be in the
// matrix and must never be a B1 platform role (B1/ops identity is
// provisioned by the B1 lane, never through a tenant ceremony).
//
// It is called from two places on purpose, so the check cannot be
// routed around by choosing a different entry point:
//
//   - validateTenantCeremony, the self-serve pre-check (fails fast,
//     before a tenant handle is even opened), and
//   - ensureTenantIdentityTx, the ceremony core, which every accept
//     path reaches AFTER binding the role from the invite row. The
//     core is the authority: it is the only code that turns a Role
//     into a `memberships` row, so whatever bound the role — a server
//     constant or a stored row — is validated here.
func validateTenantRole(role Role) error {
	if !role.IsValid() || role.IsB1Platform() {
		return fmt.Errorf("%w: %q", ErrInvalidRole, string(role))
	}
	return nil
}

// ensureTenantIdentityTx is the ceremony core inside a caller's
// transaction. The read-before-write order is what makes it idempotent
// and clobber-safe:
//
//  1. `ident` by login id: equal verifier bytes → replay; different →
//     deny (one identity, one credential).
//  2. `ident` by derived user id: the re-run-ceremony case. Equal
//     bytes → resume onto the established identity (its login id is
//     kept); different → ErrEmailAlreadyTaken (TKT-331i: the derived
//     id encodes the presented email's (tenant, blind tag), so a
//     different credential is a different subject claiming the
//     established identity — a named cross-identity conflict, not a
//     silent overwrite and not the generic denial). The ONE exception
//     is the B1 first-admin repeat accept (resumeEstablished, TKT-316o):
//     a genuinely new invite for the same (email, tenant) carries a
//     NEW OPAQUE record, so that path resumes the established identity
//     and keeps its verifier (never adopts the new envelope), but only
//     while the identity still holds the invited role in this tenant.
//  3. Fresh materialization, ordered users → ident → memberships →
//     party row (consumers for RoleConsumer, providers for
//     RoleProvider / RoleIndependent, none otherwise), so the row
//     every other row references exists first.
//
// The role gate lives HERE as well as in the self-serve pre-check: this
// function is the only code that turns a Role into a `memberships`
// row, so it is the authority that "no grant is ever written from an
// unvalidated role" holds for. The accept branches reach it with the
// role they bound from the invite row, never with a caller's.
func ensureTenantIdentityTx(ctx context.Context, tx bun.Tx, req TenantEnrollment, now time.Time, resumeEstablished bool) (TenantIdentity, bool, error) {
	if err := validateTenantRole(req.Role); err != nil {
		return TenantIdentity{}, false, err
	}
	var bySub models.TenantIdent
	err := tx.NewRaw(selectTenantIdentBySubSQL, req.LoginID).Scan(ctx, &bySub)
	switch {
	case err == nil:
		if subtle.ConstantTimeCompare(bySub.Record, req.Record) != 1 {
			return TenantIdentity{}, false, ErrEnrollmentDenied
		}
		roles, rerr := tenantActiveRoles(ctx, tx, bySub.UserID)
		if rerr != nil {
			return TenantIdentity{}, false, rerr
		}
		return TenantIdentity{UserID: bySub.UserID, LoginID: bySub.Sub, TenantID: req.Channel.TenantID, Roles: roles}, false, nil
	case errors.Is(err, sql.ErrNoRows):
		// Fall through to the convergence read.
	default:
		return TenantIdentity{}, false, fmt.Errorf("%w: tenant ident lookup: %v", ErrTenancyUnavailable, err)
	}

	var byUser models.TenantIdent
	err = tx.NewRaw(selectTenantIdentByUserSQL, req.UserID).Scan(ctx, &byUser)
	switch {
	case err == nil:
		recordMatches := subtle.ConstantTimeCompare(byUser.Record, req.Record) == 1
		if !recordMatches && !resumeEstablished {
			// TKT-331i: a different credential claiming an established
			// identity is the named cross-identity conflict on the
			// self-serve and tenant-bound paths — never a silent
			// overwrite. Only the B1 first-admin repeat accept opts in
			// to resuming with a new envelope.
			return TenantIdentity{}, false, ErrEmailAlreadyTaken
		}
		roles, rerr := tenantActiveRoles(ctx, tx, byUser.UserID)
		if rerr != nil {
			return TenantIdentity{}, false, rerr
		}
		if !recordMatches {
			// The new invite's record is NOT adopted — the existing
			// verifier stays authoritative. Fail closed unless the
			// established identity still holds the role the pending
			// invite bound, in this tenant handle.
			if !hasActiveRole(roles, req.Role) {
				return TenantIdentity{}, false, ErrEmailAlreadyTaken
			}
		}
		return TenantIdentity{UserID: byUser.UserID, LoginID: byUser.Sub, TenantID: req.Channel.TenantID, Roles: roles}, false, nil
	case errors.Is(err, sql.ErrNoRows):
		// Fresh identity — fall through to the writes.
	default:
		return TenantIdentity{}, false, fmt.Errorf("%w: tenant ident convergence lookup: %v", ErrTenancyUnavailable, err)
	}

	// The profile name's home is the PARTY row (TKT-208a Q3), so the
	// identity row is written bare: users carries no display_name any
	// more (000040 DROPs it), and the same transaction writes the
	// party row below. A tenant user row's display_name used to be
	// NOT NULL with a "pending" placeholder (the name arrives with
	// the profile surface, TKT-103); that placeholder logic now
	// guards the PARTY row's NOT NULL display_name instead, for the
	// same honesty reason: no authorization or audit decision reads
	// display_name, and the profile write later replaces it.
	// TKT-396 verified-capability path: auto-release already wrote the
	// users row, the c.independent membership and the providers row.
	// Write ONLY the ident row (sub → user_id → verifier), then read
	// back the STORED active grants so the caller reports the real role
	// set. No users/membership/party/consumer insert happens here.
	if req.IdentOnly {
		if _, err := tx.NewRaw(insertTenantIdentSQL, req.LoginID, req.UserID, req.Record).Exec(ctx); err != nil {
			return TenantIdentity{}, false, fmt.Errorf("%w: insert tenant ident: %v", ErrTenancyUnavailable, err)
		}
		roles, err := tenantActiveRoles(ctx, tx, req.UserID)
		if err != nil {
			return TenantIdentity{}, false, err
		}
		return TenantIdentity{
			UserID:   req.UserID,
			LoginID:  req.LoginID,
			TenantID: req.Channel.TenantID,
			Roles:    roles,
		}, true, nil
	}

	displayName := req.DisplayName
	if displayName == "" {
		displayName = "pending"
	}
	if _, err := tx.NewRaw(insertTenantUserSQL, req.UserID).Exec(ctx); err != nil {
		return TenantIdentity{}, false, fmt.Errorf("%w: insert tenant user: %v", ErrTenancyUnavailable, err)
	}
	if _, err := tx.NewRaw(insertTenantIdentSQL, req.LoginID, req.UserID, req.Record).Exec(ctx); err != nil {
		return TenantIdentity{}, false, fmt.Errorf("%w: insert tenant ident: %v", ErrTenancyUnavailable, err)
	}
	if _, err := tx.NewRaw(insertTenantMembershipSQL, req.UserID, string(req.Role)).Exec(ctx); err != nil {
		return TenantIdentity{}, false, fmt.Errorf("%w: insert tenant membership: %v", ErrTenancyUnavailable, err)
	}
	// The party row (TKT-208c, same transaction as the triple): a
	// consumer enrollment materializes a consumers row, a provider
	// enrollment (solo self-serve or org-managed accept — both reach
	// this core with the role bound from the invite row) a providers
	// row, each linked by user_id to the identity just written. Any
	// other role (B2 org_admin / org_member / org_viewer) holds NO
	// party row: org-owned memberships have no single owning party,
	// and a phantom row would be a lie (TKT-208c AC3). The replay
	// arms above return before this point, so a re-run ceremony never
	// double-writes; ON CONFLICT (user_id) DO NOTHING covers the
	// concurrent-ceremony race. A failure here fails the whole
	// transaction — the triple and the party row commit or roll back
	// together (parent RULING 1b: no interval where the dropped
	// users.display_name value has no home).
	var partySQL string
	var partyArgs []any
	switch req.Role {
	case RoleConsumer:
		partySQL, partyArgs = insertConsumerPartyRowSQL, []any{req.UserID, displayName}
	case RoleProvider, RoleIndependent:
		partySQL, partyArgs = insertProviderPartyRowSQL, []any{req.UserID, providerSlugForUser(req.UserID), displayName}
	}
	if partySQL != "" {
		if _, err := tx.NewRaw(partySQL, partyArgs...).Exec(ctx); err != nil {
			return TenantIdentity{}, false, fmt.Errorf("%w: insert party row: %v", ErrTenancyUnavailable, err)
		}
	}
	_ = now
	// Re-read the grants so the caller reports the STORED role set (the
	// stored answer is the authority — TKT-102's "roles never from the
	// client", enforced by reading it back).
	roles, err := tenantActiveRoles(ctx, tx, req.UserID)
	if err != nil {
		return TenantIdentity{}, false, err
	}
	return TenantIdentity{
		UserID:   req.UserID,
		LoginID:  req.LoginID,
		TenantID: req.Channel.TenantID,
		Roles:    roles,
	}, true, nil
}

// rawQuerier is the slice of Bun's surface the tenant ceremony needs:
// NewRaw on either a handle or a transaction. Declared locally so the
// ceremony core serves both without depending on a Bun interface that
// is not a superset of both.
type rawQuerier interface {
	NewRaw(query string, args ...any) *bun.RawQuery
}

// hasActiveRole reports whether want is one of the already-filtered
// ACTIVE grants. The B1 repeat-accept resume uses it to fail closed
// when the established identity no longer holds the invited role.
func hasActiveRole(roles []Role, want Role) bool {
	for _, role := range roles {
		if role == want {
			return true
		}
	}
	return false
}

// tenantActiveRoles reads an identity's ACTIVE grants, sorted by role
// (deterministic without a Go sort). Revoked rows are invisible, the
// same rule the shared path applies.
func tenantActiveRoles(ctx context.Context, q rawQuerier, userID uuid.UUID) ([]Role, error) {
	var rows []models.TenantMembership
	if err := q.NewRaw(selectTenantRolesSQL, userID).Scan(ctx, &rows); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("%w: tenant roles lookup: %v", ErrTenancyUnavailable, err)
	}
	out := make([]Role, 0, len(rows))
	for _, r := range rows {
		if r.RevokedAt != nil {
			continue
		}
		role := Role(r.Role)
		if !role.IsValid() {
			// A role outside the matrix is corrupt data, never served
			// and never guessed (the same fail-closed rule the shared
			// mapping applies).
			return nil, fmt.Errorf("%w: %q", ErrInvalidRole, r.Role)
		}
		out = append(out, role)
	}
	return out, nil
}

// pendingInviteToDomain converts the model row to the domain shape
// (the TKT-053 hexagonal boundary: every ORM scan target is a models
// DTO, and only this mapper touches domain structs).
func pendingInviteToDomain(row models.PendingAdminInvite) PendingAdminInvite {
	out := PendingAdminInvite{
		ID:         row.ID,
		TenantSlug: row.TenantSlug,
		Email:      row.Email,
		Role:       Role(row.Role),
		Token:      row.Token,
		ExpiresAt:  row.ExpiresAt,
		CreatedBy:  row.CreatedBy,
		CreatedAt:  row.CreatedAt,
	}
	if row.EmailLookup != nil {
		out.EmailLookup = *row.EmailLookup
	}
	if len(row.EncryptedEmail) > 0 {
		out.EncryptedEmail = string(row.EncryptedEmail)
	}
	return out
}
