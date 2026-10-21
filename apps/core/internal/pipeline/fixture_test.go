package pipeline

import (
	"context"
	"database/sql"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/authz"
	"github.com/google/uuid"
)

// fixtureScopeResolver resolves the authenticated tenant id into the
// tenant ROW the enrichment stage reads (TKT-291).
//
// The hermetic fixtures use SLUG-shaped tenant ids, so the row's slug
// equals the id the context carries and the traversal assertions stay
// readable. The UUID→slug divergence — the shape production carries — is
// exercised by the live suites, which provision a UUID id and a
// slug-named schema.
func fixtureScopeResolver(_ context.Context, tenantID string) (authz.TenantResolution, error) {
	// The fixtures' ids are slug-shaped, so the parse yields the zero
	// UUID; the row's own slug is what the stage reads.
	id, _ := uuid.Parse(tenantID)
	return authz.TenantResolution{
		ID:         id,
		SchemaName: "tenant_" + tenantID,
		Slug:       tenantID,
	}, nil
}

// lazyBunDB returns a *bun.DB over a lazy pgx pool pointing at an address
// that is never dialled.
//
// The composed path hands this handle to the enrichment stage, which
// passes it to the traversal seam. Every test in this package substitutes
// that seam with a fake Querier, so the handle is never queried — it
// exists because the enrichment module's contract distinguishes "no graph
// handle" (nil → in-band rubric-only fallback) from "a handle whose
// traversal failed" (an error), and the tests need both sides of that
// distinction. A lazy handle is what exercises the second.
//
// It is NOT a zero-value &bun.DB{}: bun.DB.Close dereferences the
// embedded pool, so a zero value panics on the orchestrator's deferred
// Close. This is a real handle with a real (never-dialled) pool.
func lazyBunDB() *bun.DB {
	sqldb, err := sql.Open("pgx", "postgres://unused:unused@127.0.0.1:1/unused?sslmode=disable")
	if err != nil {
		// sql.Open validates nothing but the driver name, so this is
		// unreachable with the pgx stdlib driver registered above.
		panic(err)
	}
	return bun.NewDB(sqldb, pgdialect.New())
}

// fixtureOpener returns a TenantDBOpener that mints a fresh lazy handle
// per call and records every tenant id it was asked for.
func fixtureOpener(opened *[]string) func(string) (*bun.DB, error) {
	return func(tenantID string) (*bun.DB, error) {
		if opened != nil {
			*opened = append(*opened, tenantID)
		}
		return lazyBunDB(), nil
	}
}

// dbClosed reports whether db's pool has been closed. It is how the
// close-the-handle test proves the orchestrator released the handle it
// opened rather than leaking it.
func dbClosed(t *testing.T, db *bun.DB) bool {
	t.Helper()
	if db == nil || db.DB == nil {
		t.Fatal("db has no pool")
	}
	err := db.DB.Ping()
	return err == sql.ErrConnDone || err != nil
}
