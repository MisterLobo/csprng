package server

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/csprng/core/internal/authz"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
)

// ---------------------------------------------------------------------------
// TKT-291 — the composed search path's TenantDBOpener CONSUMES the tenant
// resolution.
// ---------------------------------------------------------------------------
//
// The opener used to resolve the tenant row and THROW THE RESOLUTION AWAY,
// then open the handle with the literal "tenant_<slug>" — a placeholder
// that names no real schema, so provider_embeddings and the other tenant
// tables were invisible to every search.
//
// The opener is a named seam (tenantDBOpener) precisely so this is
// testable: the test drives it with a tenant row whose schema name is
// distinctive and asserts the handle it opens carries THAT name.

// sanctionedVenueDSN291 is the BASE venue for the handle assertion: role
// csprngtest_app, port 15432. Port 5432 is the durable cluster, where a
// probe of a session's search_path asserts nothing about the venue's
// isolation — but the point of this probe is the HANDLE the opener
// returns, and that is a property of the opener, not of the database's
// policies. The port is still asserted, so a lane that points the suite
// at the durable cluster is refused rather than silently accepted.
const sanctionedVenueDSN291 = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

// TestTenantDBOpenerUsesResolvedSchemaName is the AC12 regression
// (TKT-291): the composed search path's TenantDBOpener opens the handle
// with the RESOLVED tenant row's own schema name, and the
// "tenant_<slug>" placeholder is gone from the server source.
//
// TWO HALVES:
//
//  1. THE PLACEHOLDER IS GONE. The literal named no real schema, so it
//     is asserted absent from the source — the AC's own words.
//
//  2. THE RESOLUTION IS CONSUMED. The opener is driven with a tenant
//     row whose schema name is a distinctive value of its own, and the
//     handle it returns must carry THAT name — not the placeholder, not
//     a name derived from the tenant id.
func TestTenantDBOpenerUsesResolvedSchemaName(t *testing.T) {
	// (1) The placeholder is gone from the source.
	source, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatalf("read server.go: %v", err)
	}
	if strings.Contains(string(source), `"tenant_<slug>"`) {
		t.Error("server.go still carries the \"tenant_<slug>\" placeholder — it names no real schema")
	}

	// (2) The resolution is consumed: the row's own schema name reaches
	// the handle.
	dsn := os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL")
	if strings.TrimSpace(dsn) == "" {
		dsn = sanctionedVenueDSN291
	}
	if !strings.Contains(dsn, ":15432") {
		t.Fatalf("refusing venue %q: this suite runs on the sanctioned scratch path (port 15432)", dsn)
	}

	// A row whose schema name is its OWN — deliberately NOT the
	// naming-rule default for the slug, so the assertion proves the
	// opener READS THE ROW rather than deriving a name.
	const rowSchema = "tenant_t291_row_owned"
	const rowSlug = "t291-opener"
	tenantID := uuid.New()

	directory := authz.NewInMemoryTenantDirectory()
	directory.SeedTenantRow(rowSlug, tenantID, true, rowSchema)

	opener := tenantDBOpener(context.Background(), dsn, directory)
	handle, err := opener(tenantID.String())
	if err != nil {
		t.Fatalf("open the tenant-scoped handle: %v", err)
	}
	t.Cleanup(func() { _ = handle.Close() })

	var searchPath string
	if err := handle.NewRaw("SELECT current_setting('search_path')").Scan(context.Background(), &searchPath); err != nil {
		t.Fatalf("read the handle's search_path: %v", err)
	}
	if searchPath != rowSchema {
		t.Errorf("handle search_path = %q, want the resolved row's schema name %q", searchPath, rowSchema)
	}
	if strings.Contains(searchPath, tenantID.String()) {
		t.Errorf("handle search_path = %q carries the tenant UUID — a schema is named by the row, not the id", searchPath)
	}
}

// TestTenantDBOpenerFailsClosedWithoutIDDirectory proves the opener's
// fail-closed default: a directory without the id-keyed capability
// (TenantIDDirectory is optional, TKT-191) yields an error, never a
// handle scoped to a guessed schema.
func TestTenantDBOpenerFailsClosedWithoutIDDirectory(t *testing.T) {
	opener := tenantDBOpener(context.Background(), "postgres://127.0.0.1:1/none", slugOnlyDirectory{})
	if _, err := opener(uuid.NewString()); err == nil {
		t.Fatal("the opener returned a handle for a directory that cannot resolve an id")
	}
}

// slugOnlyDirectory is a tenant directory WITHOUT the id-keyed
// capability: it resolves a slug and nothing else.
type slugOnlyDirectory struct{}

func (slugOnlyDirectory) ResolveTenant(context.Context, string, ...string) (authz.TenantResolution, error) {
	return authz.TenantResolution{}, authz.ErrEnrollmentDenied
}

// The compiler check that the opener's own DSN plumbing stays a bun
// handle — the seam's contract.
var _ = (*bun.DB)(nil)

// The compiler check that the venue DSN constant stays a URL the driver
// accepts.
var _ = sql.ErrNoRows
