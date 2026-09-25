package authz

import (
	"context"
	"errors"
	"strings"
	"testing"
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
// conflict-tolerant upsert; the tenant resolution gates slug AND the
// frozen 'active' status in one predicate (no-oracle at the SQL
// layer).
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
	tenantResolve := render(selectActiveTenantBySlugSQL, "acme")
	for _, want := range []string{"select", "from public.tenants", "slug", "'active'"} {
		if !strings.Contains(tenantResolve, want) {
			t.Errorf("tenant resolve SQL missing %q:\n%s", want, tenantResolve)
		}
	}
	if enrollmentActiveTenantStatus != "active" {
		t.Errorf("active-status literal %q drifted from the frozen journey vocabulary", enrollmentActiveTenantStatus)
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
