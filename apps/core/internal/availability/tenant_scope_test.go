package availability

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/testvenue"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// ---------------------------------------------------------------------------
// TKT-291 — the availability store resolves the tenant's SCHEMA NAME from
// the tenant ROW, and fails closed when it cannot.
// ---------------------------------------------------------------------------
//
// THE SHAPE IS THE PRODUCTION SHAPE. The authenticated tenant id on the
// authz context is the tenant's UUID — that is what the JWT interceptor
// puts there — while every tenant-scoped resource is named by the
// tenant's SLUG (tenant_<slug>). Before the fix the store derived the
// schema from the id ("tenant_" + <uuid>), which names no real schema:
// the read failed deep inside PostgreSQL, was folded into
// ErrStoreUnavailable, and the composed pipeline degraded to "return all
// candidates, flagged" on every request.
//
// The availability package had NO live harness before this file, so the
// fixture below is the sanctioned venue (port 15432) with the per-package
// database derived through testvenue — never the durable cluster, where
// an isolation or resolution probe asserts nothing.

// sanctionedVenueDSN is the BASE venue these tests run against: role
// csprngtest_app, port 15432. Per TKT-267 the suite runs on its own
// per-package database derived from this base, never on the shared
// csprngtest database.
//
// Port 5432 is the durable cluster, where a resolution probe asserts
// nothing — PostgreSQL never evaluates an RLS policy for a superuser or a
// BYPASSRLS role, and this role is neither. The guard below fails closed
// on any DSN that is not the 15432 path.
const sanctionedVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

// venuePackage is this suite's package identifier for the shared venue
// helper (TKT-267): the derived database is csprngtest_availability, so
// this suite can never collide with the shared csprngtest database or
// another suite's.
const venuePackage = "availability"

// slugScopeVenueDSN resolves the armed venue BASE DSN, asserts the
// sanctioned port, and returns this suite's per-package database DSN.
//
// The environment is consulted first so a lane that points the suite
// elsewhere is honored — but only if it is still the 15432 path. With no
// environment set the sanctioned DSN is the default.
func slugScopeVenueDSN(t *testing.T) string {
	t.Helper()
	base := os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL")
	if strings.TrimSpace(base) == "" {
		base = sanctionedVenueDSN
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		t.Fatalf("venue DSN %q is not a parseable postgres URL", redactSlugScopeDSN(base))
	}
	if parsed.Port() != "15432" {
		t.Fatalf("refusing venue %s: port %q is not 15432 — a resolution probe outside the sanctioned scratch path asserts nothing (never 5432)",
			redactSlugScopeDSN(base), parsed.Port())
	}
	// Probe before concluding the venue is down: a closed 15432 normally
	// means the pgtest pod is not scheduled, not that the venue is absent.
	sqldb, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open the venue (%s): %v", redactSlugScopeDSN(base), err)
	}
	defer func() { _ = sqldb.Close() }()
	probeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := sqldb.PingContext(probeCtx); err != nil {
		t.Fatalf("ping the venue (%s): %v — probe 15432 first; a closed port means the pgtest pod is not scheduled", redactSlugScopeDSN(base), err)
	}
	return testvenue.MustDropAndRecreate(t, base, venuePackage)
}

// redactSlugScopeDSN strips the password so diagnostics name the host and
// database rather than the secret.
func redactSlugScopeDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		return dsn
	}
	if u.User != nil {
		if _, has := u.User.Password(); has {
			u.User = url.UserPassword(u.User.Username(), "REDACTED")
		}
	}
	return u.String()
}

// slugScopeTenant is one provisioned tenant: the AUTHENTICATED id (a
// UUID), the SLUG the row carries, the schema the row's schema name
// points at, and the provider whose schedule rows the store must read.
type slugScopeTenant struct {
	tenantID   string
	slug       string
	schemaName string
	providerID string
}

// newSlugScopeTenant provisions a tenant whose schema is named by its
// SLUG, and seeds one provider and one weekly availability block.
//
// The tenant id and the slug are DELIBERATELY different: the id is a
// UUID (the authenticated identity), the slug names the resources. A
// fixture where the two coincide is the shape that hid the defect.
func newSlugScopeTenant(t *testing.T, dsn, slug string) *slugScopeTenant {
	t.Helper()
	ctx := t.Context()

	schema, err := models.SchemaName(slug)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", slug, err)
	}
	f := &slugScopeTenant{
		tenantID:   uuid.NewString(),
		slug:       slug,
		schemaName: schema,
		providerID: uuid.NewString(),
	}

	// The tenant's relational tables, in the SLUG-named schema.
	// Provisioning runs on a PLAIN handle because EnsureTenantSchema
	// creates extension-typed tables (provider_embeddings.embedding is a
	// pgvector type living in public) whose types do not resolve under a
	// schema-only search_path.
	plain, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open plain handle: %v", err)
	}
	adminDB := bun.NewDB(plain, pgdialect.New())
	t.Cleanup(func() { _ = adminDB.Close() })
	if err := models.EnsureTenantSchema(ctx, adminDB, slug); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", slug, err)
	}
	t.Cleanup(func() {
		drop, err := sql.Open("pgx", dsn)
		if err != nil {
			t.Logf("teardown: open handle: %v", err)
			return
		}
		defer func() { _ = drop.Close() }()
		if _, err := drop.Exec(`DROP SCHEMA IF EXISTS "` + schema + `" CASCADE`); err != nil {
			t.Logf("teardown: drop schema %q: %v", schema, err)
		}
	})

	seed, err := models.NewSchemaScopedDB(dsn, schema+", public")
	if err != nil {
		t.Fatalf("seed handle for %q: %v", schema, err)
	}
	t.Cleanup(func() { _ = seed.Close() })

	providerID := uuid.MustParse(f.providerID)
	if _, err := seed.NewInsert().Model(&models.Provider{
		ID:          providerID,
		Slug:        "p-" + strings.ReplaceAll(f.providerID, "-", "")[:12],
		DisplayName: "t291 provider " + slug,
		Status:      "active",
	}).Returning("*").Exec(ctx); err != nil {
		t.Fatalf("seed provider for %q: %v", slug, err)
	}
	// A weekly block, so the schedule is not empty.
	if _, err := seed.NewInsert().Model(&models.AvailabilityBlock{
		ProviderID: providerID,
		Name:       "t291 block",
		DayOfWeek:  0,
		StartLocal: "09:00:00",
		EndLocal:   "17:00:00",
		Timezone:   "UTC",
		IsActive:   true,
	}).Returning("*").Exec(ctx); err != nil {
		t.Fatalf("seed availability block for %q: %v", slug, err)
	}
	return f
}

// scopeResolverFor is the tenant-scope seam in the shape the tenant
// directory's own resolver has: the ROW's own schema name and slug,
// never a name derived from the id.
func scopeResolverFor(f *slugScopeTenant) ScopeResolver {
	return func(_ context.Context, tenantID string) (authz.TenantResolution, error) {
		if tenantID != f.tenantID {
			return authz.TenantResolution{}, fmt.Errorf("unknown tenant %q", tenantID)
		}
		return authz.TenantResolution{
			ID:         uuid.MustParse(f.tenantID),
			SchemaName: f.schemaName,
			Slug:       f.slug,
		}, nil
	}
}

// slugScopeHandle opens a plain handle over the venue. The store sets its
// own search_path per transaction, so the handle itself is unscoped.
func slugScopeHandle(t *testing.T, dsn string) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open handle: %v", err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// slugScopeWindow is the read window. It spans TWO calendar days:
// availability.GenerateSlots walks whole calendar dates and returns no
// slots at all when the window opens and closes on one UTC date.
var (
	slugScopeWindowStart = time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	slugScopeWindowEnd   = time.Date(2026, 10, 6, 11, 0, 0, 0, time.UTC)
)

// TestBunStoreResolvesTenantSchemaBySlug is the AC1 live regression
// (TKT-291): the REAL availability.BunStore reads a tenant's schedule
// rows when the authz context carries the tenant's UUID and the tenant's
// schema is slug-named.
//
// It is NON-VACUOUS in both directions:
//
//   - the tenant schema exists under its SLUG name and NOT under the
//     UUID-derived name, so a store that derived the name from the id
//     would read a schema that does not exist;
//   - the fixture seeds real rows, so a store that read the right schema
//     but no rows would fail the row assertions.
func TestBunStoreResolvesTenantSchemaBySlug(t *testing.T) {
	dsn := slugScopeVenueDSN(t)
	f := newSlugScopeTenant(t, dsn, "t291-scope-a")

	// The authenticated tenant id is the tenant's UUID — production's
	// shape.
	if _, err := uuid.Parse(f.tenantID); err != nil {
		t.Fatalf("the fixture's tenant id %q is not a UUID: %v", f.tenantID, err)
	}

	// The schema the row names exists; the UUID-derived one does NOT.
	assertSchemaExists(t, dsn, f.schemaName, true)
	assertSchemaExists(t, dsn, "tenant_"+f.tenantID, false)

	store := NewBunStore(slugScopeHandle(t, dsn), scopeResolverFor(f))
	ctx := authz.WithTenantContext(t.Context(), &authz.TenantContext{
		UserID:   "u-consumer-1",
		TenantID: f.tenantID,
	})

	schedule, err := store.LoadSchedule(ctx, f.providerID, slugScopeWindowStart, slugScopeWindowEnd)
	if err != nil {
		t.Fatalf("LoadSchedule: %v — the store must resolve the tenant's slug-named schema", err)
	}
	if schedule.Provider.ID != f.providerID {
		t.Errorf("provider = %q, want %q", schedule.Provider.ID, f.providerID)
	}
	if schedule.Provider.Kid != f.tenantID {
		t.Errorf("provider kid = %q, want the authenticated tenant id %q (the UUID stays the identity key)", schedule.Provider.Kid, f.tenantID)
	}
	if len(schedule.Blocks) != 1 {
		t.Fatalf("blocks = %d, want the tenant's own 1 (the schedule was not read from the tenant schema)", len(schedule.Blocks))
	}
	if schedule.Blocks[0].ProviderID != f.providerID {
		t.Errorf("block provider = %q, want %q", schedule.Blocks[0].ProviderID, f.providerID)
	}

	// The provider read must succeed through the same seam.
	provider, err := store.ResolveProvider(ctx, f.providerID)
	if err != nil {
		t.Fatalf("ResolveProvider: %v", err)
	}
	if provider.ID != f.providerID {
		t.Errorf("resolved provider = %q, want %q", provider.ID, f.providerID)
	}
}

// assertSchemaExists asserts the presence (or absence) of a schema in
// the venue database.
func assertSchemaExists(t *testing.T, dsn, schema string, want bool) {
	t.Helper()
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open handle: %v", err)
	}
	defer func() { _ = sqldb.Close() }()
	var exists bool
	// The raw handle speaks the driver's own placeholder syntax ($1),
	// not bun's (?).
	if err := sqldb.QueryRowContext(context.Background(),
		"SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = $1)", schema).Scan(&exists); err != nil {
		t.Fatalf("probe schema %q: %v", schema, err)
	}
	if exists != want {
		t.Errorf("schema %q exists = %v, want %v", schema, exists, want)
	}
}

// TestBunStoreFailsClosedWithoutTenantResolution is the AC2 regression
// (TKT-291): the availability consumer fails CLOSED with
// ErrStoreUnavailable when the tenant's scope cannot be resolved — no
// resolver, a resolver that fails, or a row that carries no schema name.
//
// It never falls back to a name derived from the tenant id: there is no
// code path left that could.
func TestBunStoreFailsClosedWithoutTenantResolution(t *testing.T) {
	dsn := slugScopeVenueDSN(t)
	f := newSlugScopeTenant(t, dsn, "t291-scope-b")
	ctx := authz.WithTenantContext(t.Context(), &authz.TenantContext{
		UserID:   "u-consumer-1",
		TenantID: f.tenantID,
	})
	handle := slugScopeHandle(t, dsn)

	failing := func(context.Context, string) (authz.TenantResolution, error) {
		return authz.TenantResolution{}, errors.New("tenant directory unavailable")
	}
	slugless := func(context.Context, string) (authz.TenantResolution, error) {
		return authz.TenantResolution{ID: uuid.MustParse(f.tenantID), Slug: f.slug}, nil
	}

	for name, tc := range map[string]struct {
		resolver ScopeResolver
	}{
		"no resolver":             {resolver: nil},
		"failing resolver":        {resolver: failing},
		"row without schema name": {resolver: slugless},
	} {
		t.Run(name, func(t *testing.T) {
			store := NewBunStore(handle, tc.resolver)
			if _, err := store.LoadSchedule(ctx, f.providerID, slugScopeWindowStart, slugScopeWindowEnd); !errors.Is(err, ErrStoreUnavailable) {
				t.Fatalf("LoadSchedule err = %v, want ErrStoreUnavailable (fail closed)", err)
			}
			if _, err := store.ResolveProvider(ctx, f.providerID); !errors.Is(err, ErrStoreUnavailable) {
				t.Fatalf("ResolveProvider err = %v, want ErrStoreUnavailable (fail closed)", err)
			}
		})
	}
}
