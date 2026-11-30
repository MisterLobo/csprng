package catalogprovision

// TKT-365d — the committed venue suite for the concrete carrier binding
// (postgres_store.go): PostgresStore over the real 000050/000051
// migration pair on the sanctioned scratch venue.
//
// VENUE CONTRACT (house-rules "Test database venues"): pgtest 15432
// only, never 5432. The venue base DSN comes from
// CSPRNG_RLS_TEST_DATABASE_URL when set, else the sanctioned DSN
// literal below — a set DSN without ":15432/" is fatal. The suite runs
// on its own disposable per-package scratch database derived by
// internal/testvenue (TKT-267): pkg "planmanifest_store" ⇒
// csprngtest_planmanifest_store, dropped-and-recreated empty from
// template1 at open (drop-at-start) and dropped again WITH (FORCE) in
// t.Cleanup — including the retired fixture row the no-sellable-skip
// bar plants — so no residue survives the run and no other lane's venue
// can be harmed. The suite is serial-per-package (no t.Parallel).
//
// NO-SKIP-ON-ABSENCE, NEVER A SILENT PASS: when the venue is
// unreachable the suite t.Skipf's by name with the probe output in the
// message — a skipped bar is recorded as NOT RUN, never as green; it
// never t.Fail's on an absent venue, and it never improvises another
// venue. Without the env var and with the venue down the plain
// `go test ./internal/catalogprovision/` stays hermetic (this file's
// every test skips by name).
//
// WHAT IS ASSERTED (the carrier's runtime half, read-only):
//   - ListManifest: byte-exact four-row sentinel match — exactly the
//     four paying-only keys (pro, scale, enterprise-monthly,
//     enterprise-annual), status='unverified' on every row, NULL
//     digest/checked_at/expires_at surfacing as the zero value.
//   - ListSellableKeys: exactly the four active keys, in plan_key
//     order; a planted retired row is skipped, never returned.
//   - Zero writes issued by the store: both tables are dumped to a
//     byte string before and after every call and compared — any row
//     inserted/updated/deleted by the binding fails the byte-identical
//     bar. (Sentinel rows are written ONLY by the migrations; the
//     binding is a reader.)
//   - No DDL from the store: the public-schema table list is dumped
//     before and after every call and compared — the binding may not
//     create, drop, or alter any table.
//   - Zero Stripe constructors on this path: already guarded at the
//     readiness port (the house construction-guard scan greps the
//     readiness path for Stripe client references; postgres_store.go
//     imports no Stripe package — this suite adds no client and asserts
//     nothing new on that arm).

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/csprng/core/internal/testvenue"
)

// sanctionedStoreVenueDSN is the pgtest scratch venue (port 15432).
// Never 5432 — the durable cluster is not a scratch venue.
const sanctionedStoreVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

// storeVenuePackage is this suite's per-package database identifier for
// internal/testvenue (TKT-267): the derived database is
// csprngtest_planmanifest_store.
const storeVenuePackage = "planmanifest_store"

const (
	storeMigration0050 = "000050_plan_registry.up.sql"
	storeMigration0051 = "000051_plan_manifest.up.sql"
)

// storeVenueBaseDSN resolves the armed venue base DSN, asserts the
// 15432 port, and probes it. An unreachable venue skips by name —
// never a silent pass, never a different venue.
func storeVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedStoreVenueDSN
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		t.Fatalf("venue DSN %q is not a parseable postgres URL", storeRedactDSN(base))
	}
	if parsed.Port() != "15432" {
		t.Fatalf("refusing venue: port %q is not 15432 — the scratch venue lives on port 15432 (never 5432)", parsed.Port())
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
		// Named not-run, never a silent pass, never an improvised venue.
		t.Skipf("pgtest venue unreachable (%v) — probe port 15432 before concluding the venue is down; recorded as NOT RUN (%s)", err, storeRedactDSN(base))
		return "", false
	}
	return base, true
}

func storeRedactDSN(dsn string) string {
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

// openStoreScratch recreates the per-package scratch database, drops it
// again in t.Cleanup (WITH (FORCE), including the retired fixture row),
// applies the real 000050/000051 migration pair, and returns the
// scratch DSN.
func openStoreScratch(t *testing.T, ctx context.Context, base string) string {
	t.Helper()

	scratchDSN := testvenue.MustDropAndRecreate(t, base, storeVenuePackage)

	// Drop the scratch database after the proof — including the retired
	// fixture row. Registered before any handle is opened so it runs
	// after the handles' own closes (LIFO).
	name, err := storeScratchDBName(t, base)
	if err != nil {
		t.Fatalf("derive scratch database name: %v", err)
	}
	maint := func() (*sql.DB, error) {
		u, err := url.Parse(base)
		if err != nil {
			return nil, err
		}
		u.Path = "/postgres"
		return sql.Open("pgx", u.String())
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

	// Exec mode (simple protocol) lets one Exec apply each whole pair file.
	execDSN := scratchDSN + "&default_query_exec_mode=exec"
	db, err := sql.Open("pgx", execDSN)
	if err != nil {
		t.Fatalf("open scratch database: %v", err)
	}
	defer func() { _ = db.Close() }()
	for _, m := range []string{storeMigration0050, storeMigration0051} {
		upSQL := storeMigrationSQL(t, m)
		if _, err := db.ExecContext(ctx, upSQL); err != nil {
			t.Fatalf("apply %s: %v", m, err)
		}
	}
	return scratchDSN
}

// storeScratchDBName derives the per-package database name the same way
// internal/testvenue does, via the public DSNForPackage helper — one
// source of truth, greppable.
func storeScratchDBName(t *testing.T, base string) (string, error) {
	t.Helper()
	dsn, err := testvenue.DSNForPackage(base, storeVenuePackage)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	return strings.TrimPrefix(u.Path, "/"), nil
}

func storeMigrationSQL(t *testing.T, name string) string {
	t.Helper()
	path := "../../migrations/" + name
	buf, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v — the suite runs with CWD = the package directory", path, err)
	}
	return string(buf)
}

// dumpStoreTables renders both carrier tables and the public-schema
// table list to a byte-stable string — the before/after witness for the
// zero-writes and no-DDL bars.
func dumpStoreTables(t *testing.T, ctx context.Context, db *sql.DB) string {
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

func TestPlanManifestStoreVenueRoundTrip(t *testing.T) {
	base, ok := storeVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := openStoreScratch(t, ctx, base)

	db, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch database: %v", err)
	}
	defer func() { _ = db.Close() }()

	// Fixture: plant ONE retired registry row (never a sellable key) to
	// prove the skip bar. The four paying-only keys stay active.
	if _, err := db.ExecContext(ctx, `INSERT INTO public.plans (plan_key, status, retired_at, price_present) VALUES ('legacy-retired', 'retired', now(), false) ON CONFLICT (plan_key) DO NOTHING`); err != nil {
		t.Fatalf("plant retired fixture row: %v", err)
	}

	before := dumpStoreTables(t, ctx, db)

	store := NewPostgresStore(scratchDSN)

	// --- ListManifest: byte-exact four-row sentinel match ---
	entries, err := store.ListManifest(ctx)
	if err != nil {
		t.Fatalf("ListManifest: %v", err)
	}
	if got := len(entries); got != 4 {
		t.Fatalf("ListManifest returned %d rows, want exactly 4", got)
	}
	var keys []string
	for _, e := range entries {
		keys = append(keys, e.PlanKey)
		if e.Status != "unverified" {
			t.Errorf("plan_manifest row %q has status %q, want exactly unverified (sentinel)", e.PlanKey, e.Status)
		}
		if e.Digest != "" {
			t.Errorf("plan_manifest row %q carries digest %q, want empty (NULL sentinel)", e.PlanKey, e.Digest)
		}
		if !e.CheckedAt.IsZero() {
			t.Errorf("plan_manifest row %q carries checked_at %v, want zero (NULL sentinel)", e.PlanKey, e.CheckedAt)
		}
		if !e.ExpiresAt.IsZero() {
			t.Errorf("plan_manifest row %q carries expires_at %v, want zero (NULL sentinel)", e.PlanKey, e.ExpiresAt)
		}
	}
	if got, want := strings.Join(keys, ","), "enterprise-annual,enterprise-monthly,pro,scale"; got != want {
		t.Fatalf("ListManifest keys = %q, want byte-equal %q (plan_key ASC)", got, want)
	}
	if after := dumpStoreTables(t, ctx, db); after != before {
		t.Fatalf("ListManifest issued a write or DDL — tables changed:\nbefore:\n%s\nafter:\n%s", before, after)
	}

	// --- ListSellableKeys: exactly the four active keys, retired skipped ---
	planRows, err := store.ListSellableKeys(ctx)
	if err != nil {
		t.Fatalf("ListSellableKeys: %v", err)
	}
	var sellable []string
	for _, r := range planRows {
		sellable = append(sellable, r.PlanKey)
		if r.Status != "active" {
			t.Errorf("ListSellableKeys returned row %q with status %q, want active only", r.PlanKey, r.Status)
		}
	}
	if got, want := strings.Join(sellable, ","), "enterprise-annual,enterprise-monthly,pro,scale"; got != want {
		t.Fatalf("ListSellableKeys keys = %q, want byte-equal %q (exactly the four active keys; legacy-retired skipped)", got, want)
	}
	t.Logf("venue round-trip: ListManifest ⇒ %v (status all unverified, digest NULL); ListSellableKeys ⇒ %v (legacy-retired skipped); scratch database csprngtest_planmanifest_store dropped in cleanup", keys, sellable)
	if after := dumpStoreTables(t, ctx, db); after != before {
		t.Fatalf("ListSellableKeys issued a write or DDL — tables changed:\nbefore:\n%s\nafter:\n%s", before, after)
	}

	// --- Read-after-read stability: a second pair of calls changes nothing ---
	if _, err := store.ListManifest(ctx); err != nil {
		t.Fatalf("ListManifest (second read): %v", err)
	}
	if _, err := store.ListSellableKeys(ctx); err != nil {
		t.Fatalf("ListSellableKeys (second read): %v", err)
	}
	if after := dumpStoreTables(t, ctx, db); after != before {
		t.Fatalf("repeated reads issued a write or DDL — tables changed:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}
