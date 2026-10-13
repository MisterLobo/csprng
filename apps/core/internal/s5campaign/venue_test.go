package s5campaign

// Campaign venue harness (TKT-218c).
//
// WHERE: the dedicated scratch Postgres named by CSPRNG_RLS_TEST_DATABASE_URL
// (armed with CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1 — the armed pair
// the RLS lane and TKT-218b already use, no new env). Port 15432 is
// ASSERTED on the DSN: a venue naming 5432 or a dev database refuses
// before anything runs. 5432 is the durable cluster, and an isolation
// assertion there is void because PostgreSQL never evaluates an RLS
// policy for a superuser or BYPASSRLS role.
//
// NOTE ON inet_server_port(): it reports 5432 here, because 15432 is a
// host-side port-forward to the pgtest pod. The port to disambiguate by
// is the one in the DSN, never that value — which is exactly why the
// guard below reads the DSN.
//
// HOW BUILT: the COMMITTED chain from ../../migrations through the
// production bun/migrate wiring with the production ledger table
// (schema_migrations), never a hand-made schema. The chain is expected
// to be ALREADY applied on this venue; the harness VERIFIES that rather
// than assuming it, and a venue without the 000027 row is a hard stop
// (the STOP LINE: never run the procedure by hand around the
// preflight).
//
// POSTURE: assertVenuePosture fails closed unless the connecting role
// is NOSUPERUSER + NOBYPASSRLS. It runs BEFORE every campaign run and
// again in the suite's cleanup, because a venue whose posture changed
// mid-run would make every isolation claim in this package vacuous.
//
// CLEANUP: every fixture row, tenant schema and tenant-directory row is
// removed afterwards with a zero-residue assertion. The chain-built
// schema is rebuilt per venue open: the suite runs on its own fixed
// per-package database (TKT-267, csprngtest_s5campaign), dropped and
// recreated from template1 at every open, so no rows, no latch and no
// poison survive from a previous run — and a poisoned run blocks only
// this package, never the shared csprngtest database other lanes use.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/migrate"

	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/testvenue"
)

const (
	envVenueDSN = "CSPRNG_RLS_TEST_DATABASE_URL"
	envVenueArm = "CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL"

	campMigrationsDir   = "../../migrations"
	campLedgerTable     = "schema_migrations"
	campChainTenantGUC  = "00000000-0000-0000-0000-000000000000"
	campChainB1AdminGUC = "true"
)

// venueDSN resolves the armed venue DSN, asserts the 15432 port, and
// derives the suite's fixed per-package database from it (TKT-267).
func venueDSN(t *testing.T) string {
	t.Helper()
	raw, set := os.LookupEnv(envVenueDSN)
	if !set || strings.TrimSpace(raw) == "" {
		t.Fatalf("no campaign venue named — set %s and %s=1 (the disposable scratch Postgres on 15432); refusing to run with no venue", envVenueDSN, envVenueArm)
	}
	if os.Getenv(envVenueArm) != "1" {
		t.Fatalf("%s is set but %s != 1 — refusing to run without the explicit arm", envVenueDSN, envVenueArm)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("venue DSN does not parse: %v", err)
	}
	if u.Port() != "15432" {
		t.Fatalf("venue DSN names port %q, want 15432 — refusing (never 5432, never dev data)", u.Port())
	}
	if strings.Trim(u.Path, "/") == "" {
		t.Fatalf("venue DSN names no database — refusing")
	}
	// TKT-267: run the suite on its fixed per-package database, derived
	// from the armed base DSN (only the database path segment is
	// replaced), dropped and recreated from template1 at every open —
	// the same pattern the internal/db pilot uses. Drop-at-start is
	// what makes reruns deterministic; MustDropAndRecreate fails loudly
	// when the venue is unreachable, never falling back to the shared
	// database.
	return testvenue.MustDropAndRecreate(t, raw, "s5campaign")
}

// chainDSN attaches the two RLS GUCs as startup parameters (the RLS
// lane's route: unrecognised query parameters become pgx
// RuntimeParams, in force before the first statement). 000014 and
// 000027 abort without them.
func chainDSN(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse venue DSN: %v", err)
	}
	q := u.Query()
	q.Set("app.current_tenant", campChainTenantGUC)
	q.Set("app.is_b1_admin", campChainB1AdminGUC)
	u.RawQuery = q.Encode()
	return u.String()
}

func openBun(t *testing.T, dsn string) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open %s: %v", redactDSN(dsn), err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(context.Background()); err != nil {
		t.Fatalf("ping %s: %v — is the pgtest pod scheduled on 15432?", redactDSN(dsn), err)
	}
	return db
}

func redactDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		return "unparseable-dsn"
	}
	if u.User != nil {
		if _, has := u.User.Password(); has {
			u.User = url.UserPassword(u.User.Username(), "REDACTED")
		}
	}
	return u.String()
}

// ensureChainApplied verifies the committed chain is applied on this
// venue, applying any catch-up through the production migrator wiring
// (production ledger table, committed files — never hand-written SQL).
//
// It then ASSERTS the 000027 ledger row rather than assuming it: the
// chain being present and the demotion migration having RUN are
// different facts, and the second is the one the procedure's preflight
// gates on.
func ensureChainApplied(t *testing.T, ctx context.Context, db *bun.DB) {
	t.Helper()
	abs, err := filepath.Abs(campMigrationsDir)
	if err != nil {
		t.Fatalf("resolve %s: %v", campMigrationsDir, err)
	}
	ms := migrate.NewMigrations(migrate.WithMigrationsDirectory(abs))
	if err := ms.Discover(os.DirFS(abs)); err != nil {
		t.Fatalf("discover chain in %s: %v", abs, err)
	}
	sorted := ms.Sorted()
	if len(sorted) == 0 {
		t.Fatalf("committed chain in %s is empty", campMigrationsDir)
	}
	m := migrate.NewMigrator(db, ms,
		migrate.WithTableName(campLedgerTable),
		migrate.WithLocksTableName(campLedgerTable+"_locks"),
	)
	if err := m.Init(ctx); err != nil {
		t.Fatalf("init migration ledger: %v", err)
	}
	group, err := m.Migrate(ctx)
	if err != nil {
		t.Fatalf("apply chain catch-up: %v", err)
	}
	if len(group.Migrations) > 0 {
		t.Logf("applied %d catch-up migration(s): %s ... %s", len(group.Migrations), group.Migrations[0].Name, group.Migrations[len(group.Migrations)-1].Name)
	}
	var nLedger int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.schema_migrations WHERE name LIKE '000027%'`).Scan(&nLedger); err != nil {
		t.Fatalf("read 000027 ledger row: %v", err)
	}
	if nLedger == 0 {
		t.Fatalf("venue carries no 000027 ledger row — the demotion migration has not run here, so s5split.Preflight refuses this target permanently. STOP LINE: never run the campaign by hand around the preflight")
	}
	t.Logf("venue chain verified: %d migration(s) applied, 000027 ledger row present", len(sorted))
}

// assertVenuePosture fails closed unless the connecting role is
// NOSUPERUSER + NOBYPASSRLS (000011's strict memberships isolation is
// inert for such a role, so a campaign proved here would prove nothing).
func assertVenuePosture(t *testing.T, ctx context.Context, db *bun.DB) {
	t.Helper()
	var isSuper, canBypass bool
	if err := db.QueryRowContext(ctx, `SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&isSuper, &canBypass); err != nil {
		t.Fatalf("measure venue role posture: %v", err)
	}
	if isSuper || canBypass {
		t.Fatalf("venue role is superuser=%v bypassrls=%v — refusing (isolation evidence from this venue would be vacuous)", isSuper, canBypass)
	}
	t.Logf("venue posture asserted before use: rolsuper=%v rolbypassrls=%v", isSuper, canBypass)
}

// provisionCampTenant inserts the tenant directory row and births its
// schema through the REAL birth path (models.EnsureTenantSchema — the
// same path production uses, never hand-written tenant DDL).
func provisionCampTenant(t *testing.T, ctx context.Context, db *bun.DB, id uuid.UUID, slug, status string) {
	t.Helper()
	row := models.Tenant{
		ID:         id,
		Subdomain:  slug + ".csprng.app",
		Slug:       slug,
		Name:       "S5 campaign " + slug,
		SchemaName: "tenant_" + slug,
		Status:     status,
		Plan:       "starter",
	}
	if _, err := db.NewInsert().Model(&row).Exec(ctx); err != nil {
		t.Fatalf("insert tenant row %q: %v", slug, err)
	}
	if status == "active" {
		if err := models.EnsureTenantSchema(ctx, db, slug); err != nil {
			t.Fatalf("birth tenant schema for %q: %v", slug, err)
		}
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = db.NewRaw(`DELETE FROM public.tenants WHERE slug = ?`, slug).Exec(bg)
		_, _ = db.NewRaw(`DROP SCHEMA IF EXISTS "tenant_` + slug + `" CASCADE`).Exec(bg)
	})
}

// hmacBlindIndexer is a REAL authz.BlindIndexer: an actual
// HMAC-SHA256 over the folded email, keyed by a fixture pepper, rendered
// hex.
//
// It exists to close TKT-218b QA residual N3, whose subject is that
// resolveAnchorByEmail's HMAC branch and the delegated email_lookup /
// encrypted_email fill seams are exercised by NO test — because the
// rehearsal wires no BlindIndexer while the PRODUCTION enrollment
// wiring blind-indexes (internal/server/enrollment_wiring.go:211). A
// campaign that ran only against a nil-indexer directory would take the
// untested branch on every real deployment.
//
// The derivation is HMAC(pepper, "lookup:v1:"+email), which is the
// shape OpenBao's Transit HMAC produces modulo the version prefix: the
// point of the seam is that the directory and the split agree on ONE
// key derivation, and a deterministic real HMAC exercises the branch
// that a nil indexer skips entirely.
type hmacBlindIndexer struct{ pepper []byte }

func newHMACBlindIndexer() *hmacBlindIndexer {
	return &hmacBlindIndexer{pepper: []byte("s5campaign-fixture-pepper-not-a-secret")}
}

func (h *hmacBlindIndexer) BlindIndexEmailLookup(_ context.Context, email string) (string, error) {
	mac := hmac.New(sha256.New, h.pepper)
	mac.Write([]byte("lookup:v1:" + authzNormalize(email)))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// authzNormalize is authz.NormalizeEmail, reimplemented here rather
// than imported so the fixture's derivation is visibly the SAME FOLD
// and not an accidental second one. authz_test.go in this package pins
// the two against each other.
func authzNormalize(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
