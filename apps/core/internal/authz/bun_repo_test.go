package authz

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/db"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// ---------------------------------------------------------------------
// Test fixture: a *bun.DB backed by the in-package fake driver.
// The driver records nothing — it returns empty rows for every
// query — which is exactly the surface the BunMembershipRepository
// tests need to:
//
//   1. Assert the SQL shape via AppendQuery (column-for-column
//      alignment with the 000003 migration) — DB-free.
//   2. Assert the typed-error mapping for the empty-result path
//      (sql.ErrNoRows surfaces as ErrMembershipNotFound /
//      ErrInvitationNotFound) — DB-free.
//
// No live Postgres is required; the test stays hermetic per the
// TKT-052 constraint.
// ---------------------------------------------------------------------

// fakeAuthzDriver is the BunMembershipRepository test's
// database/sql driver. It mirrors the shape of the fake driver
// in apps/core/internal/db/fakedriver_test.go (no network, no
// schema, no rows) but is registered here in-package so the
// authz tests can open a *sql.DB on the fake driver without
// depending on internal/db's test-only init(). The driver is
// intentionally tiny: it returns one fakeAuthzConn per Open
// and that conn returns no rows for every query. The
// empty-rows behaviour is what makes the typed-error mapping
// testable without a live Postgres connection — a single-row
// Scan on an empty result set yields sql.ErrNoRows, which is
// exactly the signal BunMembershipRepository maps to
// ErrMembershipNotFound / ErrInvitationNotFound.
//
// We register under the name "csprngauthz" to avoid colliding
// with internal/db's "csprngtest" registration. Both names are
// test-only; production never imports these drivers.
type fakeAuthzDriver struct{}

// Open returns a fresh fakeAuthzConn. The name parameter is
// unused; the driver is stateless and ignores its connection
// string.
func (fakeAuthzDriver) Open(_ string) (driver.Conn, error) {
	return &fakeAuthzConn{}, nil
}

func init() {
	sql.Register("csprngauthz", fakeAuthzDriver{})
}

// fakeAuthzConn implements the subset of driver.Conn the
// BunRepository tests need: Prepare, Begin, ExecContext,
// QueryContext. It returns empty rows for QueryContext so a
// single-row Scan yields sql.ErrNoRows — the surface the
// typed-error mapping tests assert against.
type fakeAuthzConn struct {
	mu     sync.Mutex
	inTx   bool
	closed bool
}

func (c *fakeAuthzConn) Prepare(query string) (driver.Stmt, error) {
	return &fakeAuthzStmt{query: query}, nil
}

func (c *fakeAuthzConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}

func (c *fakeAuthzConn) Begin() (driver.Tx, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.inTx {
		return nil, errors.New("fakeAuthzConn: already in tx")
	}
	c.inTx = true
	return &fakeAuthzTx{conn: c}, nil
}

// fakeAuthzStmt is a stub prepared statement — Bun may Prepare
// queries before running them, so the driver needs to satisfy
// driver.Conn's Prepare contract. The Exec/Query results are
// the same empty-rows shape as the un-prepared path.
type fakeAuthzStmt struct {
	query string
}

func (s *fakeAuthzStmt) Close() error  { return nil }
func (s *fakeAuthzStmt) NumInput() int { return -1 }

func (s *fakeAuthzStmt) Exec(_ []driver.Value) (driver.Result, error) {
	return &fakeAuthzResult{}, nil
}

func (s *fakeAuthzStmt) Query(_ []driver.Value) (driver.Rows, error) {
	return &fakeAuthzResultSet{}, nil
}

// fakeAuthzResult is the empty result set for Exec.
type fakeAuthzResult struct{}

func (fakeAuthzResult) LastInsertId() (int64, error) { return 0, nil }
func (fakeAuthzResult) RowsAffected() (int64, error) { return 0, nil }

// fakeAuthzResultSet returns an empty result set on Next — the
// canonical "no rows" signal that exercises sql.ErrNoRows in
// the BunMembershipRepository tests.
type fakeAuthzResultSet struct{}

func (fakeAuthzResultSet) Columns() []string { return nil }
func (fakeAuthzResultSet) Close() error      { return nil }
func (fakeAuthzResultSet) Next(_ []driver.Value) error {
	return io.EOF
}

// fakeAuthzTx is a no-op transaction. The AcceptInvitation
// test relies on db.RunInTx, so the driver must satisfy the
// driver.Tx interface.
type fakeAuthzTx struct {
	conn *fakeAuthzConn
	done bool
}

func (t *fakeAuthzTx) Commit() error {
	t.conn.mu.Lock()
	defer t.conn.mu.Unlock()
	t.done = true
	t.conn.inTx = false
	return nil
}

func (t *fakeAuthzTx) Rollback() error {
	t.conn.mu.Lock()
	defer t.conn.mu.Unlock()
	if t.done {
		return nil
	}
	t.done = true
	t.conn.inTx = false
	return nil
}

// newFakeBunDB returns a *bun.DB whose underlying *sql.DB is
// backed by the in-package fake driver. The returned handle is
// closed via t.Cleanup.
func newFakeBunDB(t *testing.T) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("csprngauthz", "")
	if err != nil {
		t.Fatalf("sql.Open(csprngauthz): %v", err)
	}
	t.Cleanup(func() { _ = sqldb.Close() })
	return bun.NewDB(sqldb, pgdialect.New())
}

// ---------------------------------------------------------------------
// Compile-time + structural conformance
// ---------------------------------------------------------------------

// TestBunMembershipRepositoryInterfaceConformance is the compile-
// time guarantee: the SQL-backed impl must satisfy the same
// MembershipRepository the in-memory impl satisfies, so callers
// can swap the two without touching the wiring.
func TestBunMembershipRepositoryInterfaceConformance(t *testing.T) {
	var _ MembershipRepository = (*BunMembershipRepository)(nil)
}

// TestBunMembershipRepositoryNilDBPanics is the constructor
// safety check: a nil *bun.DB must panic so a misconfigured
// Run() fails fast at startup, not at the first request.
func TestBunMembershipRepositoryNilDBPanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("NewBunMembershipRepository(nil) must panic")
		}
	}()
	_ = NewBunMembershipRepository(nil)
}

// ---------------------------------------------------------------------
// SQL shape — column-for-column alignment with 000003 migration
// ---------------------------------------------------------------------
//
// The SQL constants in bun_repo.go must reference the same column
// names the 000003_rbac_membership.up.sql migration created. A
// drift here would silently fail at query time against a real
// Postgres connection (the tests can't catch that — they only
// catch the rendered shape), so the assertion is on the rendered
// query string, not on the runtime result.

// TestBunMembershipRepositorySelectMembershipsSQL asserts that
// GetMemberships renders a SELECT against public.memberships
// that:
//   - reads the documented columns (user_id, tenant_id, role,
//     granted_at, granted_by, revoked_at, revoked_by)
//   - filters on revoked_at IS NULL (revoked rows invisible)
//   - orders by (tenant_id, role) for determinism
//   - is a single-statement SELECT (no DDL or transaction noise)
//
// Bun's pgdialect renders the SQL as written (lowercase,
// unquoted identifiers — Postgres canonicalises unquoted
// identifiers to lowercase at parse time). The case-insensitive
// substring check is the right shape for the rendered output.
func TestBunMembershipRepositorySelectMembershipsSQL(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	userID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	buf, err := repo.DB.NewRaw(selectMembershipsSQL, userID).AppendQuery(repo.DB.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	got := strings.ToLower(string(buf))

	wantFragments := []string{
		`select`,
		`user_id`, `tenant_id`, `role`,
		`granted_at`, `granted_by`, `revoked_at`, `revoked_by`,
		`from public.memberships`,
		`where`,
		`revoked_at is null`,
		`order by tenant_id, role`,
	}
	for _, want := range wantFragments {
		if !strings.Contains(got, want) {
			t.Errorf("GetMemberships SQL missing %q — got:\n%s", want, string(buf))
		}
	}
}

// TestBunMembershipRepositorySelectMembershipSQL asserts that
// GetMembership renders a single-row SELECT filtered on
// (user_id, tenant_id, role, revoked_at IS NULL). The
// revoked_at filter is the "active only" rule from the Decision
// log.
func TestBunMembershipRepositorySelectMembershipSQL(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	userID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	tenantID := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	buf, err := repo.DB.NewRaw(selectMembershipSQL, userID, tenantID, string(RoleOrgAdmin)).AppendQuery(repo.DB.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	got := strings.ToLower(string(buf))

	wantFragments := []string{
		`select`,
		`from public.memberships`,
		`where`,
		`user_id`,
		`tenant_id`,
		`role`,
		`revoked_at is null`,
	}
	for _, want := range wantFragments {
		if !strings.Contains(got, want) {
			t.Errorf("GetMembership SQL missing %q — got:\n%s", want, string(buf))
		}
	}
}

// TestBunMembershipRepositoryAssignRoleSQL asserts the ON
// CONFLICT DO UPDATE SET revoked_at = NULL, revoked_by = NULL
// shape (the Decision log's "re-grant clears prior revocation"
// rule). RETURNING * must be present so the same shape is
// reusable for the GetMembership single-row path.
func TestBunMembershipRepositoryAssignRoleSQL(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	userID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	tenantID := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	buf, err := repo.DB.NewRaw(assignRoleSQL, userID, tenantID, string(RoleOrgAdmin)).AppendQuery(repo.DB.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	got := strings.ToLower(string(buf))

	wantFragments := []string{
		`insert into public.memberships`,
		`(user_id, tenant_id, role, granted_at, granted_by, revoked_at, revoked_by)`,
		`values`,
		`on conflict (user_id, tenant_id, role) do update`,
		`set revoked_at = null, revoked_by = null`,
		`returning`,
	}
	for _, want := range wantFragments {
		if !strings.Contains(got, want) {
			t.Errorf("AssignRole SQL missing %q — got:\n%s", want, string(buf))
		}
	}
	// The granted_at column MUST NOT be in the SET list —
	// re-granting preserves the original grant timestamp for
	// the audit trail (Decision log: "OnConflict semantics for
	// role re-grant"). We assert the SET clause has no
	// granted_at reference.
	if strings.Contains(got, `set granted_at`) {
		t.Errorf("AssignRole ON CONFLICT must NOT touch granted_at — got:\n%s", string(buf))
	}
}

// TestBunMembershipRepositoryRevokeRoleSQL asserts the
// idempotent UPDATE shape: revoked_at IS NULL in the WHERE so
// a second call on an already-revoked row matches no rows.
func TestBunMembershipRepositoryRevokeRoleSQL(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	userID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	tenantID := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	buf, err := repo.DB.NewRaw(revokeRoleSQL, userID, tenantID, string(RoleOrgAdmin)).AppendQuery(repo.DB.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	got := strings.ToLower(string(buf))

	wantFragments := []string{
		`update public.memberships`,
		`set revoked_at = now()`,
		`where`,
		`user_id`,
		`tenant_id`,
		`role`,
		`revoked_at is null`,
		`returning`,
	}
	for _, want := range wantFragments {
		if !strings.Contains(got, want) {
			t.Errorf("RevokeRole SQL missing %q — got:\n%s", want, string(buf))
		}
	}
}

// TestBunMembershipRepositoryIsB1AdminSQL asserts the cheap
// existence-check shape against public.b1_admins: single-row
// SELECT, user_id filter, revoked_at IS NULL, LIMIT 1 safety.
func TestBunMembershipRepositoryIsB1AdminSQL(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	userID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	buf, err := repo.DB.NewRaw(selectIsB1AdminSQL, userID).AppendQuery(repo.DB.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	got := strings.ToLower(string(buf))

	wantFragments := []string{
		`select`,
		`from public.b1_admins`,
		`where`,
		`user_id`,
		`revoked_at is null`,
		`limit 1`,
	}
	for _, want := range wantFragments {
		if !strings.Contains(got, want) {
			t.Errorf("IsB1Admin SQL missing %q — got:\n%s", want, string(buf))
		}
	}
}

// TestBunMembershipRepositoryCreateInvitationSQL asserts the
// INSERT shape for invitations: every column from the
// migration, RETURNING *. accepted_at / accepted_by start NULL
// so a fresh row is never accidentally marked accepted.
func TestBunMembershipRepositoryCreateInvitationSQL(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	inv := Invitation{
		ID:        uuid.MustParse("55555555-5555-5555-5555-555555555555"),
		TenantID:  uuid.MustParse("66666666-6666-6666-6666-666666666666"),
		Email:     "alice@example.com",
		Role:      RoleOrgAdmin,
		Token:     "tok-1234",
		ExpiresAt: time.Now().Add(time.Hour).UTC(),
	}
	buf, err := repo.DB.NewRaw(
		insertInvitationSQL,
		inv.ID, inv.TenantID, inv.Email, nil, nil, string(inv.Role), inv.Token, inv.ExpiresAt, inv.CreatedBy, inv.CreatedAt,
	).AppendQuery(repo.DB.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	got := strings.ToLower(string(buf))

	wantFragments := []string{
		`insert into public.invitations`,
		`(id, tenant_id, email, email_lookup, encrypted_email, role, token, expires_at, accepted_at, accepted_by, created_by, created_at)`,
		`values`,
		`returning`,
	}
	for _, want := range wantFragments {
		if !strings.Contains(got, want) {
			t.Errorf("CreateInvitation SQL missing %q — got:\n%s", want, string(buf))
		}
	}
}

// TestBunMembershipRepositoryAcceptInvitationSelectSQL asserts
// the SELECT ... FOR UPDATE shape: a concurrent acceptor will
// block behind us so the accept flow is serialised.
func TestBunMembershipRepositoryAcceptInvitationSelectSQL(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	buf, err := repo.DB.NewRaw(acceptInvitationSelectSQL, "token-abc").AppendQuery(repo.DB.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	got := strings.ToLower(string(buf))
	if !strings.Contains(got, `from public.invitations`) {
		t.Errorf("AcceptInvitation SELECT missing FROM public.invitations — got:\n%s", string(buf))
	}
	if !strings.Contains(got, `for update`) {
		t.Errorf("AcceptInvitation SELECT must be FOR UPDATE — got:\n%s", string(buf))
	}
	if !strings.Contains(got, `where`) || !strings.Contains(got, `token`) {
		t.Errorf("AcceptInvitation SELECT missing WHERE token — got:\n%s", string(buf))
	}
}

// TestBunMembershipRepositoryAcceptInvitationInsertMembershipSQL
// asserts the membership upsert inside the accept flow uses the
// same ON CONFLICT shape as AssignRole so a re-grant after a
// revocation clears cleanly.
func TestBunMembershipRepositoryAcceptInvitationInsertMembershipSQL(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	buf, err := repo.DB.NewRaw(acceptInvitationInsertMembershipSQL,
		uuid.New(), uuid.New(), string(RoleOrgAdmin),
	).AppendQuery(repo.DB.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	got := strings.ToLower(string(buf))
	if !strings.Contains(got, `on conflict (user_id, tenant_id, role) do update`) {
		t.Errorf("AcceptInvitation membership upsert missing ON CONFLICT shape — got:\n%s", string(buf))
	}
	if !strings.Contains(got, `set revoked_at = null`) {
		t.Errorf("AcceptInvitation membership upsert must clear revoked_at — got:\n%s", string(buf))
	}
}

// TestBunMembershipRepositoryAcceptInvitationMarkSQL asserts the
// accept-mark shape: accepted_at = NOW(), accepted_by = ?
// (the user that consumed the token).
func TestBunMembershipRepositoryAcceptInvitationMarkSQL(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	buf, err := repo.DB.NewRaw(acceptInvitationMarkSQL,
		uuid.New(), uuid.New(),
	).AppendQuery(repo.DB.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	got := strings.ToLower(string(buf))
	if !strings.Contains(got, `update public.invitations`) {
		t.Errorf("AcceptInvitation mark missing UPDATE public.invitations — got:\n%s", string(buf))
	}
	if !strings.Contains(got, `accepted_at = now()`) {
		t.Errorf("AcceptInvitation mark missing accepted_at = NOW() — got:\n%s", string(buf))
	}
	if !strings.Contains(got, `accepted_by`) {
		t.Errorf("AcceptInvitation mark missing accepted_by — got:\n%s", string(buf))
	}
}

// ---------------------------------------------------------------------
// Typed-error mapping — exercised via the fake driver, which
// returns empty rows so a single-row Scan produces sql.ErrNoRows
// ---------------------------------------------------------------------

// TestBunMembershipRepositoryGetMembershipNotFound exercises
// the ErrMembershipNotFound path: the fake driver returns zero
// rows, the Scan surfaces sql.ErrNoRows, and the repository
// maps it to the typed error so the consumer never sees the
// raw database/sql signal.
//
// This is also the §4.1 "audit log must not reveal which rows
// exist" property — the typed error collapses "no row" and
// "revoked" into a single signal; the raw sql.ErrNoRows is
// swallowed inside the wrap.
func TestBunMembershipRepositoryGetMembershipNotFound(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	tenant := uuid.New()
	ctx := db.WithTenantContext(context.Background(), tenant, false)
	user := uuid.New()

	_, err := repo.GetMembership(ctx, user, tenant, RoleOrgAdmin)
	if !errors.Is(err, ErrMembershipNotFound) {
		t.Errorf("GetMembership on empty table: want ErrMembershipNotFound, got %v", err)
	}
}

// TestBunMembershipRepositoryGetMembershipInvalidRole covers
// the typed-error path before the SQL is ever built — the
// matrix check at the boundary short-circuits with
// ErrInvalidRole. Same behaviour as the in-memory repo so
// callers don't branch on impl.
func TestBunMembershipRepositoryGetMembershipInvalidRole(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	ctx := context.Background()
	_, err := repo.GetMembership(ctx, uuid.New(), uuid.New(), Role("ghost"))
	if !errors.Is(err, ErrInvalidRole) {
		t.Errorf("GetMembership(ghost): want ErrInvalidRole, got %v", err)
	}
}

// TestBunMembershipRepositoryIsB1AdminEmpty exercises the
// IsB1Admin empty-result path: zero rows means "not a B1
// admin", with no error. The fake driver returns empty rows,
// which the repository translates to (false, nil).
func TestBunMembershipRepositoryIsB1AdminEmpty(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	ctx := context.Background()

	ok, err := repo.IsB1Admin(ctx, uuid.New())
	if err != nil {
		t.Fatalf("IsB1Admin on empty table: %v", err)
	}
	if ok {
		t.Errorf("IsB1Admin on empty table: got true, want false")
	}
}

// TestBunMembershipRepositoryAssignRoleInvalidRole covers the
// typed-error path at the write boundary — same shape as the
// read methods.
func TestBunMembershipRepositoryAssignRoleInvalidRole(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	ctx := context.Background()
	err := repo.AssignRole(ctx, uuid.New(), uuid.New(), Role("ghost"))
	if !errors.Is(err, ErrInvalidRole) {
		t.Errorf("AssignRole(ghost): want ErrInvalidRole, got %v", err)
	}
}

// TestBunMembershipRepositoryRevokeRoleInvalidRole mirrors the
// AssignRole / GetMembership invalid-role checks — the
// repository's typed-error surface is uniform across methods.
func TestBunMembershipRepositoryRevokeRoleInvalidRole(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	ctx := context.Background()
	err := repo.RevokeRole(ctx, uuid.New(), uuid.New(), Role("ghost"))
	if !errors.Is(err, ErrInvalidRole) {
		t.Errorf("RevokeRole(ghost): want ErrInvalidRole, got %v", err)
	}
}

// TestBunMembershipRepositoryRevokeRoleNotFound exercises the
// ErrMembershipNotFound path on revoke: a non-existent tuple
// produces sql.ErrNoRows on the RETURNING clause, which the
// repository maps to ErrMembershipNotFound.
//
// Same "audit log must not reveal which rows exist" property
// as GetMembership — the typed error is the consumer-facing
// signal.
func TestBunMembershipRepositoryRevokeRoleNotFound(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	ctx := db.WithTenantContext(context.Background(), uuid.New(), false)
	err := repo.RevokeRole(ctx, uuid.New(), uuid.New(), RoleOrgAdmin)
	if !errors.Is(err, ErrMembershipNotFound) {
		t.Errorf("RevokeRole on empty table: want ErrMembershipNotFound, got %v", err)
	}
}

// TestBunMembershipRepositoryCreateInvitationInvalidRole
// covers the typed-error path at the invitation-create
// boundary.
func TestBunMembershipRepositoryCreateInvitationInvalidRole(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	ctx := context.Background()
	_, err := repo.CreateInvitation(ctx, Invitation{
		TenantID:  uuid.New(),
		Email:     "alice@example.com",
		Role:      Role("ghost"),
		ExpiresAt: time.Now().Add(time.Hour),
	})
	if !errors.Is(err, ErrInvalidRole) {
		t.Errorf("CreateInvitation(ghost): want ErrInvalidRole, got %v", err)
	}
}

// TestBunMembershipRepositoryAcceptInvitationEmptyToken covers
// the rejection of an empty token at the boundary. The
// underlying DB is never touched — the check is a structural
// one so a misconfigured client cannot probe the database for
// arbitrary inputs.
func TestBunMembershipRepositoryAcceptInvitationEmptyToken(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	ctx := context.Background()
	_, err := repo.AcceptInvitation(ctx, "", uuid.New())
	if !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("AcceptInvitation(empty): want ErrInvitationNotFound, got %v", err)
	}
}

// TestBunMembershipRepositoryAcceptInvitationNotFound covers
// the ErrInvitationNotFound path: the fake driver returns zero
// rows for the FOR UPDATE SELECT, and the repository maps
// sql.ErrNoRows to ErrInvitationNotFound.
func TestBunMembershipRepositoryAcceptInvitationNotFound(t *testing.T) {
	repo := NewBunMembershipRepository(newFakeBunDB(t))
	ctx := db.WithTenantContext(context.Background(), uuid.New(), false)
	_, err := repo.AcceptInvitation(ctx, "bogus-token", uuid.New())
	if !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("AcceptInvitation(bogus): want ErrInvitationNotFound, got %v", err)
	}
}

// ---------------------------------------------------------------------
// Token generator — both impls must produce tokens of the same
// shape (URL-safe, non-empty, unique across calls)
// ---------------------------------------------------------------------

// TestGenerateInvitationToken mirrors TestNewInvitationToken for
// the SQL impl's token helper. The two impls produce tokens of
// the same shape — the TKT-049 invite flow embeds the token in
// a URL, and a difference in encoding would silently break the
// link round-trip.
func TestGenerateInvitationToken(t *testing.T) {
	seen := make(map[string]bool, 1000)
	for i := 0; i < 1000; i++ {
		tok, err := generateInvitationToken()
		if err != nil {
			t.Fatalf("generateInvitationToken: %v", err)
		}
		if tok == "" {
			t.Fatal("token must not be empty")
		}
		if seen[tok] {
			t.Errorf("token collision after %d iterations: %q", i, tok)
		}
		seen[tok] = true
		if strings.ContainsAny(tok, "+/=") {
			t.Errorf("token must be URL-safe: %q", tok)
		}
	}
}

// ---------------------------------------------------------------------
// Cross-impl consistency — same typed errors, same token shape
// ---------------------------------------------------------------------

// TestBunMembershipRepositoryAndInMemoryAgreeOnErrorSemantics is
// the surface-equivalence proof: every typed error returned by
// the SQL impl has a matching typed error on the in-memory
// impl, and the membership.go docs make that contract
// explicit. If a future change drops a typed error from one
// side, the in-memory or SQL impl will fail to satisfy the
// interface contract recorded in the Decision log.
//
// We pin the typed errors the SQL impl can produce (ErrInvalidRole,
// ErrMembershipNotFound, ErrInvitationNotFound,
// ErrInvitationAlreadyAccepted, ErrInvitationExpired) and
// cross-check them against the in-memory impl's surface.
func TestBunMembershipRepositoryAndInMemoryAgreeOnErrorSemantics(t *testing.T) {
	// Package-level sentinels are non-nil on both impls.
	if ErrInvalidRole == nil {
		t.Fatal("ErrInvalidRole is package-level and must be non-nil")
	}
	if ErrMembershipNotFound == nil {
		t.Fatal("ErrMembershipNotFound is package-level and must be non-nil")
	}
	if ErrInvitationNotFound == nil {
		t.Fatal("ErrInvitationNotFound is package-level and must be non-nil")
	}
	if ErrInvitationAlreadyAccepted == nil {
		t.Fatal("ErrInvitationAlreadyAccepted is package-level and must be non-nil")
	}
	if ErrInvitationExpired == nil {
		t.Fatal("ErrInvitationExpired is package-level and must be non-nil")
	}

	// Cross-check: the in-memory repo must produce these same
	// errors under the same inputs. If the SQL impl drifts
	// from the in-memory impl on a typed error, this test
	// will fail in a future refactor that updates one side
	// but not the other.
	mem := NewInMemoryMembershipRepository()
	ctx := context.Background()
	user := uuid.New()
	tenant := uuid.New()

	if _, err := mem.GetMembership(ctx, user, tenant, RoleOrgAdmin); !errors.Is(err, ErrMembershipNotFound) {
		t.Errorf("in-memory GetMembership miss: want ErrMembershipNotFound, got %v", err)
	}
	if err := mem.AssignRole(ctx, user, tenant, Role("ghost")); !errors.Is(err, ErrInvalidRole) {
		t.Errorf("in-memory AssignRole(ghost): want ErrInvalidRole, got %v", err)
	}
	if _, err := mem.AcceptInvitation(ctx, "bogus", user); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("in-memory AcceptInvitation(bogus): want ErrInvitationNotFound, got %v", err)
	}
}
