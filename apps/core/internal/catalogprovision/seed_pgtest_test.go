package catalogprovision

// TKT-365g — the committed venue suite for the additive registry
// backstop seed (SeedRegistry on PostgresStore), over the real
// 000050/000051 migration pair on the sanctioned scratch venue.
//
// VENUE CONTRACT (house-rules "Test database venues"): pgtest 15432
// only, never 5432, never the shared csprngtest database. The venue
// base DSN comes from CSPRNG_RLS_TEST_DATABASE_URL when set, else the
// sanctioned DSN literal below — a DSN without ":15432/" is fatal. The
// suite runs on its own disposable per-package scratch databases
// derived by internal/testvenue (TKT-267):
//
//	pkg "seed_subcommand" ⇒ csprngtest_seed_subcommand (chain applied)
//	pkg "seed_absent"     ⇒ csprngtest_seed_absent (chain NOT applied — AC4 backstop)
//
// Both are dropped-and-recreated empty from template1 at open (drop-at-
// start) and dropped again WITH (FORCE) in t.Cleanup, so no residue
// survives the run. Serial-per-package (no t.Parallel).
//
// NO-SKIP-ON-ABSENCE, NEVER A SILENT PASS: when the venue is
// unreachable the suite t.Skipf's by name with the probe output in the
// message — a skipped bar is recorded as NOT RUN, never as green; it
// never t.Fail's on an absent venue, and it never improvises another
// venue.
//
// WHAT IS ASSERTED (the seed, on the durable substrate):
//   - First run (after the four rows are fixture-deleted) inserts
//     exactly the four byte-equal keys — status='active',
//     price_present=false, retired_at NULL.
//   - Second run is a no-op: RowsAffected=0, tables byte-identical.
//   - AC8: any pre-existing retired row (in-enum
//     enterprise-annual, and off-enum legacy-retired) is byte-untouched
//     on the default path; a non-key retired row never moves; never a
//     fifth row exists after any number of runs.
//   - AC10: the revival path needs BOTH guards; without the confirmed
//     phrase it refuses by class seed_force with zero writes (tables
//     byte-identical); with it, exactly the retired in-enum rows are
//     re-lifted to seed-defaults; never price_present=true survives.
//   - No DDL from the seed: the public-schema table list is dumped
//     before and after every call and compared — the seed may not
//     create, drop, or alter any table; public.plan_manifest is
//     dumped byte-equal across every call.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/csprng/core/internal/testvenue"
)

const sanctionedSeedVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

const (
	seedVenuePackage  = "seed_subcommand" // derives csprngtest_seed_subcommand
	seedAbsentPackage = "seed_absent"     // derives csprngtest_seed_absent
)

func seedVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedSeedVenueDSN
	}
	if !strings.Contains(base, ":15432/") {
		t.Fatalf("refusing venue: the scratch venue lives on port 15432 (never 5432); DSN does not name it")
	}
	if strings.Contains(base, ":5432/") {
		t.Fatalf("refusing venue: DSN names the 5432 durable cluster — never a scratch venue")
	}
	probe, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open the venue: %v", err)
	}
	defer func() { _ = probe.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := probe.PingContext(ctx); err != nil {
		t.Skipf("pgtest venue unreachable (%v) — probe port 15432 first; recorded as NOT RUN", err)
		return "", false
	}
	return base, true
}

// openSeedScratch derives, drops-and-recreates, and registers the
// FORCE-drop cleanup for a per-package scratch database. When
// applyChain is false no migration file is applied (the DDL-absent
// fixture).
func openSeedScratch(t *testing.T, base, pkg string, applyChain bool) string {
	t.Helper()

	scratchDSN := testvenue.MustDropAndRecreate(t, base, pkg)

	derived, err := testvenue.DSNForPackage(base, pkg)
	if err != nil {
		t.Fatalf("derive scratch database name: %v", err)
	}
	name := derived[strings.LastIndex(derived, "/")+1:]
	if i := strings.Index(name, "?"); i >= 0 {
		name = name[:i]
	}
	maint := func() (*sql.DB, error) {
		u := base
		if i := strings.LastIndex(u, "/"); i >= 0 {
			if j := strings.Index(u[i:], "?"); j >= 0 {
				u = u[:i] + "/postgres" + u[i+j:]
			} else {
				u = u[:i] + "/postgres"
			}
		}
		return sql.Open("pgx", u)
	}
	t.Cleanup(func() {
		m, err := maint()
		if err != nil {
			t.Errorf("open maintenance handle for scratch drop: %v", err)
			return
		}
		defer func() { _ = m.Close() }()
		cctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := m.ExecContext(cctx, `DROP DATABASE IF EXISTS "`+strings.ReplaceAll(name, `"`, `""`)+`" WITH (FORCE)`); err != nil {
			t.Errorf("drop scratch database %q: %v", name, err)
		}
	})

	if !applyChain {
		return scratchDSN
	}

	execDSN := scratchDSN + "&default_query_exec_mode=exec"
	db, err := sql.Open("pgx", execDSN)
	if err != nil {
		t.Fatalf("open scratch database: %v", err)
	}
	defer func() { _ = db.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, m := range []string{"000050_plan_registry.up.sql", "000051_plan_manifest.up.sql"} {
		buf, err := os.ReadFile("../../migrations/" + m)
		if err != nil {
			t.Fatalf("read %s: %v — the suite runs with CWD = the package directory", m, err)
		}
		if _, err := db.ExecContext(ctx, string(buf)); err != nil {
			t.Fatalf("apply %s: %v", m, err)
		}
	}
	return scratchDSN
}

// dumpSeedTables renders all three witness sections to a byte-stable
// string — the before/after witness for the zero-write and no-DDL bars.
func dumpSeedTables(t *testing.T, ctx context.Context, db *sql.DB) string {
	t.Helper()
	var b strings.Builder
	dump := func(label, query string, cols int) {
		b.WriteString(label)
		b.WriteString("\n")
		rows, err := db.QueryContext(ctx, query)
		if err != nil {
			t.Fatalf("dump %s: %v", label, err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			cells := make([]any, cols)
			ptrs := make([]any, cols)
			for i := range cells {
				ptrs[i] = &cells[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatalf("scan %s row: %v", label, err)
			}
			fmt.Fprintf(&b, "%v\n", cells)
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("iterate %s rows: %v", label, err)
		}
	}
	dump("public.plan_manifest", `SELECT plan_key, digest, status, checked_at, expires_at FROM public.plan_manifest ORDER BY plan_key`, 5)
	dump("public.plans", `SELECT plan_key, status, retired_at, price_present FROM public.plans ORDER BY plan_key`, 4)
	dump("public-schema-tables", `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' ORDER BY table_name`, 1)
	return b.String()
}

// dumpSeedSchemaTables renders only the public-schema table list —
// the no-DDL witness across the whole test.
func dumpSeedSchemaTables(t *testing.T, ctx context.Context, db *sql.DB) string {
	t.Helper()
	rows, err := db.QueryContext(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' ORDER BY table_name`)
	if err != nil {
		t.Fatalf("dump schema tables: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var b strings.Builder
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan schema table: %v", err)
		}
		b.WriteString(name)
		b.WriteString("\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate schema tables: %v", err)
	}
	return b.String()
}

// dumpSeedManifest renders only public.plan_manifest — the
// plan_manifest-untouched witness across the whole test.
func dumpSeedManifest(t *testing.T, ctx context.Context, db *sql.DB) string {
	t.Helper()
	rows, err := db.QueryContext(ctx, `SELECT plan_key, digest, status, checked_at, expires_at FROM public.plan_manifest ORDER BY plan_key`)
	if err != nil {
		t.Fatalf("dump manifest: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var b strings.Builder
	for rows.Next() {
		var key, status string
		var digest sql.NullString
		var checkedAt, expiresAt sql.NullTime
		if err := rows.Scan(&key, &digest, &status, &checkedAt, &expiresAt); err != nil {
			t.Fatalf("scan manifest: %v", err)
		}
		fmt.Fprintf(&b, "%s|%s|%s|%v|%v\n", key, digest.String, status, checkedAt.Valid, expiresAt.Valid)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate manifest: %v", err)
	}
	return b.String()
}

func mustPlansRow(t *testing.T, ctx context.Context, db *sql.DB, key string) (string, sql.NullTime, bool) {
	t.Helper()
	var status string
	var retiredAt sql.NullTime
	var pricePresent bool
	if err := db.QueryRowContext(ctx, `SELECT status, retired_at, price_present FROM public.plans WHERE plan_key = $1`, key).Scan(&status, &retiredAt, &pricePresent); err != nil {
		t.Fatalf("read plan_key %q: %v", key, err)
	}
	return status, retiredAt, pricePresent
}

func TestSeedRegistryVenueRoundTrip(t *testing.T) {
	base, ok := seedVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := openSeedScratch(t, base, seedVenuePackage, true)

	db, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch database: %v", err)
	}
	defer func() { _ = db.Close() }()

	// Fixture: delete the four chain-seeded rows (never DDL — a fixture
	// delete), then plant one in-enum RETIRED row (enterprise-annual,
	// fixed retired_at) and one off-enum non-key retired row.
	fixedRetired := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	if _, err := db.ExecContext(ctx, `DELETE FROM public.plans WHERE plan_key IN ('pro','scale','enterprise-monthly','enterprise-annual')`); err != nil {
		t.Fatalf("fixture delete: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO public.plans (plan_key, status, retired_at, price_present) VALUES ('enterprise-annual', 'retired', $1, false)`, fixedRetired); err != nil {
		t.Fatalf("plant in-enum retired fixture: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO public.plans (plan_key, status, retired_at, price_present) VALUES ('legacy-retired', 'retired', $1, false)`, fixedRetired); err != nil {
		t.Fatalf("plant off-enum retired fixture: %v", err)
	}

	schemaBefore := dumpSeedSchemaTables(t, ctx, db)
	manifestBefore := dumpSeedManifest(t, ctx, db)
	store := NewPostgresStore(scratchDSN)

	// --- First run: three inserts (in-enum retired row is
	// ON CONFLICT-skipped), byte-equal cells ---
	res, err := store.SeedRegistry(ctx, false, false)
	if err != nil {
		t.Fatalf("SeedRegistry (first run): %v", err)
	}
	if res.Inserted != 3 || res.Revived != 0 {
		t.Fatalf("first run = inserted=%d revived=%d, want inserted=3 revived=0 (enterprise-annual retired row is ON CONFLICT-skipped)", res.Inserted, res.Revived)
	}
	for _, key := range []string{"pro", "scale", "enterprise-monthly"} {
		status, retiredAt, pricePresent := mustPlansRow(t, ctx, db, key)
		if status != "active" || retiredAt.Valid || pricePresent {
			t.Errorf("seeded row %q = (status=%q, retired_at valid=%v, price_present=%v), want (active, NULL, false)", key, status, retiredAt.Valid, pricePresent)
		}
	}
	// AC8: the pre-existing in-enum retired row is byte-untouched
	// (same status, same retired_at, same price_present).
	status, retiredAt, pricePresent := mustPlansRow(t, ctx, db, "enterprise-annual")
	if status != "retired" || !retiredAt.Valid || !retiredAt.Time.Equal(fixedRetired) || pricePresent {
		t.Errorf("in-enum retired row drifted: status=%q retired_at=%v price_present=%v — the default path must byte-touch nothing", status, retiredAt.Time, pricePresent)
	}
	// AC8: the off-enum non-key retired row is byte-untouched.
	status, retiredAt, pricePresent = mustPlansRow(t, ctx, db, "legacy-retired")
	if status != "retired" || !retiredAt.Valid || !retiredAt.Time.Equal(fixedRetired) || pricePresent {
		t.Errorf("off-enum retired row drifted: status=%q retired_at=%v price_present=%v", status, retiredAt.Time, pricePresent)
	}
	// Exactly the four keys exist for the enum — never a fifth.
	var enumCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.plans WHERE plan_key IN ('pro','scale','enterprise-monthly','enterprise-annual')`).Scan(&enumCount); err != nil {
		t.Fatalf("count enum rows: %v", err)
	}
	if enumCount != 4 {
		t.Fatalf("enum rows = %d, want exactly 4", enumCount)
	}

	// --- Second run: honest no-op ---
	beforeSecond := dumpSeedTables(t, ctx, db)
	res, err = store.SeedRegistry(ctx, false, false)
	if err != nil {
		t.Fatalf("SeedRegistry (second run): %v", err)
	}
	if res.Inserted != 0 || res.Revived != 0 {
		t.Fatalf("second run = inserted=%d revived=%d, want zero (no-op)", res.Inserted, res.Revived)
	}
	if afterSecond := dumpSeedTables(t, ctx, db); afterSecond != beforeSecond {
		t.Fatalf("second run issued a write or DDL — tables changed:\nbefore:\n%s\nafter:\n%s", beforeSecond, afterSecond)
	}

	// --- AC10: --force without the confirmed phrase refuses, zero writes ---
	beforeForce := dumpSeedTables(t, ctx, db)
	res, err = store.SeedRegistry(ctx, true, false)
	var ce classError
	if !errors.As(err, &ce) || ce.class != ClassSeedForce {
		t.Fatalf("force-without-phrase class = %v, want classError{seed_force}", err)
	}
	if res.Inserted != 0 || res.Revived != 0 {
		t.Fatalf("force-without-phrase wrote rows: %+v", res)
	}
	if afterForce := dumpSeedTables(t, ctx, db); afterForce != beforeForce {
		t.Fatalf("force-without-phrase issued a write — tables changed:\nbefore:\n%s\nafter:\n%s", beforeForce, afterForce)
	}

	// --- AC10: --force with the phrase revives exactly the retired
	// in-enum rows to seed-defaults; never price_present=true ---
	res, err = store.SeedRegistry(ctx, true, true)
	if err != nil {
		t.Fatalf("SeedRegistry (confirmed force): %v", err)
	}
	if res.Revived != 1 {
		t.Fatalf("confirmed force revived = %d, want exactly 1 (enterprise-annual)", res.Revived)
	}
	status, retiredAt, pricePresent = mustPlansRow(t, ctx, db, "enterprise-annual")
	if status != "active" || retiredAt.Valid || pricePresent {
		t.Errorf("revived row = (status=%q, retired_at valid=%v, price_present=%v), want (active, NULL, false)", status, retiredAt.Valid, pricePresent)
	}
	var trueCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.plans WHERE price_present = true`).Scan(&trueCount); err != nil {
		t.Fatalf("count price_present=true: %v", err)
	}
	if trueCount != 0 {
		t.Fatalf("price_present=true rows = %d after the revival, want exactly 0", trueCount)
	}
	// The off-enum retired row is STILL byte-untouched (never a wider key set).
	status, retiredAt, pricePresent = mustPlansRow(t, ctx, db, "legacy-retired")
	if status != "retired" || !retiredAt.Valid || !retiredAt.Time.Equal(fixedRetired) || pricePresent {
		t.Errorf("off-enum retired row moved under the revival: status=%q retired_at=%v price_present=%v", status, retiredAt.Time, pricePresent)
	}

	// No DDL anywhere on any path taken; plan_manifest byte-identical.
	if schemaAfter := dumpSeedSchemaTables(t, ctx, db); schemaAfter != schemaBefore {
		t.Fatalf("public-schema table list changed — the seed performed DDL:\nbefore:\n%s\nafter:\n%s", schemaBefore, schemaAfter)
	}
	if manifestAfter := dumpSeedManifest(t, ctx, db); manifestAfter != manifestBefore {
		t.Fatalf("public.plan_manifest changed — the seed touched the manifest carrier:\nbefore:\n%s\nafter:\n%s", manifestBefore, manifestAfter)
	}
	t.Logf("venue round-trip: first-run inserted=3 (enterprise-annual ON CONFLICT-skipped), second run no-op, force-without-phrase refused (seed_force, byte-identical), confirmed force revived=1 (active/NULL/false); scratch database csprngtest_seed_subcommand dropped in cleanup")
}

// AC4 backstop (in-suite): with the chain NOT applied, public.plans is
// absent — the seed fails closed by class plans_absent, zero writes,
// and the relation is still absent afterwards (never DDL).
func TestSeedRegistryVenuePlansAbsent(t *testing.T) {
	base, ok := seedVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := openSeedScratch(t, base, seedAbsentPackage, false)

	db, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch database: %v", err)
	}
	defer func() { _ = db.Close() }()

	var absent bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('public.plans') IS NULL`).Scan(&absent); err != nil {
		t.Fatalf("probe: %v", err)
	}
	if !absent {
		t.Fatal("fixture broken: public.plans unexpectedly exists in a chain-less scratch")
	}

	store := NewPostgresStore(scratchDSN)
	res, err := store.SeedRegistry(ctx, false, false)
	var ce classError
	if !errors.As(err, &ce) || ce.class != ClassPlansAbsent {
		t.Fatalf("class = %v, want classError{plans_absent}", err)
	}
	if res.Inserted != 0 || res.Revived != 0 {
		t.Fatalf("plans_absent wrote rows: %+v", res)
	}
	// Still absent afterwards — the seed never mints a relation.
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('public.plans') IS NULL`).Scan(&absent); err != nil {
		t.Fatalf("re-probe: %v", err)
	}
	if !absent {
		t.Fatal("public.plans appeared on the plans_absent path — the seed attempted DDL")
	}
	t.Logf("DDL-absent backstop: plans_absent fail-closed, zero writes, relation still absent; scratch database csprngtest_seed_absent dropped in cleanup")
}
