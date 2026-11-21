package authz

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Production adapter gates (TKT-102): SQL shape + hermetic miss paths
// for the Bun user/tenant directories. Full create/read round-trips
// need live Postgres; the hermetic contract (seam semantics,
// idempotent convergence) is pinned by enrollment_test.go against the
// in-memory fakes, which satisfy the same interfaces (conformance
// vars below fail the build on drift).

func TestBunEnrollmentDirectoryConformance(t *testing.T) {
	var _ UserDirectory = (*BunUserDirectory)(nil)
	var _ TenantDirectory = (*BunTenantDirectory)(nil)
	// TKT-191: the production directory must be able to OPEN an
	// id-keyed channel. The interface is optional by design (a
	// directory without it fails closed), so this conformance line —
	// not the type system — is what keeps the production build from
	// silently denying every channeled login.
	var _ TenantIDDirectory = (*BunTenantDirectory)(nil)
	var _ TenantIDDirectory = (*InMemoryTenantDirectory)(nil)
}

func TestBunEnrollmentConstructorsPanicOnNil(t *testing.T) {
	for name, fn := range map[string]func(){
		"user":   func() { _ = NewBunUserDirectory(nil) },
		"tenant": func() { _ = NewBunTenantDirectory(nil) },
	} {
		func() {
			defer func() {
				if r := recover(); r == nil {
					t.Errorf("NewBun%sDirectory(nil) must panic", name)
				}
			}()
			fn()
		}()
	}
}

// The user lookup matches byte-exact on the email_lookup blind
// index (NormalizeEmail fold + TKT-127 Transit HMAC tag computed
// caller-side; the plaintext users.email column was dropped in
// 000014); the insert carries the lookup tag with a
// conflict-tolerant upsert; the tenant resolution gates slug AND a
// bound allowed-status set (default {'active'}) in one predicate
// (no-oracle at the SQL layer).
func TestBunEnrollmentSQLShapes(t *testing.T) {
	db := newFakeBunDB(t)
	render := func(raw string, args ...any) string {
		buf, err := db.NewRaw(raw, args...).AppendQuery(db.QueryGen(), nil)
		if err != nil {
			t.Fatalf("AppendQuery: %v", err)
		}
		return strings.ToLower(string(buf))
	}
	userLookup := render(selectUserByFoldedEmailSQL, "alice@example.com")
	for _, want := range []string{"select", "from public.users", "email_lookup"} {
		if !strings.Contains(userLookup, want) {
			t.Errorf("user lookup SQL missing %q:\n%s", want, userLookup)
		}
	}
	userInsert := render(insertUserSQL, "00000000-0000-0000-0000-000000000000", "alice@example.com")
	for _, want := range []string{"into public.users", "on conflict do nothing"} {
		if !strings.Contains(userInsert, want) {
			t.Errorf("user insert SQL missing %q:\n%s", want, userInsert)
		}
	}
	tenantResolve := render(selectActiveTenantBySlugSQL, "acme", bun.List([]string{enrollmentActiveTenantStatus}))
	for _, want := range []string{"select", "from public.tenants", "slug", "'active'"} {
		if !strings.Contains(tenantResolve, want) {
			t.Errorf("tenant resolve SQL missing %q:\n%s", want, tenantResolve)
		}
	}
	// TKT-141 F3: the resolution must READ the row's stored schema_name.
	// The cross-check in ResolveTenantChannel is only meaningful if the
	// seam reports the row instead of a recomputation of the slug, so the
	// column is part of the contract now — this assertion is what makes a
	// future "optimisation" that drops it fail here instead of silently
	// disabling the isolation assertion in production.
	if !strings.Contains(tenantResolve, "schema_name") {
		t.Errorf("tenant resolve SQL must select the row's schema_name (TKT-141 F3):\n%s", tenantResolve)
	}
	// Never SELECT * (house rule): the columns stay named, so adding a
	// column to public.tenants cannot silently widen this read.
	if strings.Contains(tenantResolve, "select *") {
		t.Errorf("tenant resolve SQL must not use SELECT *:\n%s", tenantResolve)
	}
	if enrollmentActiveTenantStatus != "active" {
		t.Errorf("active-status literal %q drifted from the frozen journey vocabulary", enrollmentActiveTenantStatus)
	}
	// TKT-191: the id-keyed channel door runs the SAME resolution keyed
	// on the primary key — same projection, same frozen 'active' gate in
	// the predicate (so unknown and inactive stay indistinguishable, i.e.
	// presenting a tenant id is not a tenant-existence oracle), and named
	// columns like every other statement here.
	tenantResolveByID := render(selectActiveTenantByIDSQL, "00000000-0000-0000-0000-000000000000")
	for _, want := range []string{"select", "from public.tenants", "where id =", "'active'", "schema_name", "slug"} {
		if !strings.Contains(tenantResolveByID, want) {
			t.Errorf("tenant-by-id resolve SQL missing %q:\n%s", want, tenantResolveByID)
		}
	}
	if strings.Contains(tenantResolveByID, "select *") {
		t.Errorf("tenant-by-id resolve SQL must not use SELECT *:\n%s", tenantResolveByID)
	}
}

// Hermetic miss paths on the fake driver (empty rows): unknown slug
// denies (indistinguishable from inactive — the predicate cannot tell
// them apart by construction); user create fails closed past the
// insert (no rows to converge on without live Postgres).
func TestBunTenantDirectoryMissDenies(t *testing.T) {
	ctx := context.Background()
	d := NewBunTenantDirectory(newFakeBunDB(t))
	if _, err := d.ResolveTenant(ctx, "no-such-app"); !errors.Is(err, ErrEnrollmentDenied) {
		t.Errorf("miss: want denied, got %v", err)
	}
	if _, err := d.ResolveTenant(ctx, ""); !errors.Is(err, ErrEnrollmentDenied) {
		t.Errorf("empty slug: want denied without a query, got %v", err)
	}
	broken := &BunTenantDirectory{DB: nil}
	if _, err := broken.ResolveTenant(ctx, "acme"); errors.Is(err, ErrEnrollmentDenied) || err == nil {
		t.Errorf("nil DB: want fail-closed non-denial, got %v", err)
	}
	// TKT-191, id-keyed door: the same three fail-closed shapes, and the
	// same "unknown and inactive are indistinguishable" property (the
	// predicate cannot tell them apart, so neither can a caller holding
	// a tenant id).
	if _, err := d.ResolveTenantByID(ctx, uuid.New()); !errors.Is(err, ErrEnrollmentDenied) {
		t.Errorf("by id miss: want denied, got %v", err)
	}
	if _, err := d.ResolveTenantByID(ctx, uuid.Nil); !errors.Is(err, ErrEnrollmentDenied) {
		t.Errorf("by id nil uuid: want denied without a query, got %v", err)
	}
	if _, err := broken.ResolveTenantByID(ctx, uuid.New()); errors.Is(err, ErrEnrollmentDenied) || err == nil {
		t.Errorf("by id nil DB: want fail-closed non-denial, got %v", err)
	}
}

func TestBunUserDirectoryContracts(t *testing.T) {
	ctx := context.Background()
	d := NewBunUserDirectory(newFakeBunDB(t))
	// Contract enforcement before any query: non-normalized input is
	// a caller bug (the unit always normalizes).
	if _, _, err := d.GetOrCreateUser(ctx, "Alice@Example.com"); !errors.Is(err, ErrEnrollmentInvalid) {
		t.Errorf("non-normalized: want invalid, got %v", err)
	}
	// Empty fake result: insert executes against the stub, re-read
	// finds nothing — fail-closed, never a silent new user.
	if _, _, err := d.GetOrCreateUser(ctx, "alice@example.com"); err == nil || errors.Is(err, ErrEnrollmentInvalid) {
		t.Errorf("empty store: want fail-closed error, got %v", err)
	}
	broken := &BunUserDirectory{DB: nil}
	if _, _, err := broken.GetOrCreateUser(ctx, "alice@example.com"); err == nil {
		t.Errorf("nil DB: want fail-closed error, got nil")
	}
}
