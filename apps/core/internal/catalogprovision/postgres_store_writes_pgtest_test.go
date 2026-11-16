package catalogprovision

// TKT-365f — the committed venue suite for the two write bindings
// (PutManifest / SetPricePresent on PostgresStore) over the real
// 000050/000051 migration pair on the sanctioned scratch venue.
//
// VENUE CONTRACT (house-rules "Test database venues"): pgtest 15432
// only, never 5432. The venue base DSN comes from
// CSPRNG_RLS_TEST_DATABASE_URL when set, else the sanctioned DSN
// literal below — a set DSN without ":15432/" is fatal. The suite runs
// on its own disposable per-package scratch database derived by
// internal/testvenue (TKT-267): pkg "provisionerwrites" ⇒
// csprngtest_provisionerwrites, dropped-and-recreated empty from
// template1 at open and dropped again WITH (FORCE) in t.Cleanup, so no
// residue survives the run. The suite is serial-per-package (no
// t.Parallel).
//
// NO-SKIP-ON-ABSENCE, NEVER A SILENT PASS: when the venue is
// unreachable the suite t.Skipf's by name with the probe output in
// the message — a skipped bar is recorded as NOT RUN, never as green.

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/csprng/core/internal/testvenue"
)

const sanctionedWritesVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

// writesVenuePackage derives csprngtest_provisionerwrites.
const writesVenuePackage = "provisionerwrites"

func writesVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedWritesVenueDSN
	}
	if !strings.Contains(base, ":15432/") {
		t.Fatalf("refusing venue: the scratch venue lives on port 15432 (never 5432); DSN does not name it")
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

func openWritesScratch(t *testing.T, ctx context.Context, base string) (string, *sql.DB) {
	t.Helper()

	scratchDSN := testvenue.MustDropAndRecreate(t, base, writesVenuePackage)

	derived, err := testvenue.DSNForPackage(base, writesVenuePackage)
	if err != nil {
		t.Fatalf("derive scratch database name: %v", err)
	}
	name := strings.TrimPrefix(derived[strings.LastIndex(derived, "/")+1:], "/")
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

	execDSN := scratchDSN + "&default_query_exec_mode=exec"
	db, err := sql.Open("pgx", execDSN)
	if err != nil {
		t.Fatalf("open scratch database: %v", err)
	}
	for _, m := range []string{"000050_plan_registry.up.sql", "000051_plan_manifest.up.sql"} {
		buf, err := os.ReadFile("../../migrations/" + m)
		if err != nil {
			t.Fatalf("read %s: %v", m, err)
		}
		if _, err := db.ExecContext(ctx, string(buf)); err != nil {
			t.Fatalf("apply %s: %v", m, err)
		}
	}
	t.Cleanup(func() { _ = db.Close() })
	return scratchDSN, db
}

func TestWriteBindingsVenueRoundTrip(t *testing.T) {
	base, ok := writesVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN, db := openWritesScratch(t, ctx, base)

	store := NewPostgresStore(scratchDSN)
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)

	// --- PutManifest: sentinel state in, verified state out, upsert replay ---
	before, err := db.QueryContext(ctx, `SELECT plan_key, status, digest FROM public.plan_manifest ORDER BY plan_key`)
	if err != nil {
		t.Fatalf("dump sentinel manifest: %v", err)
	}
	var sentinel []string
	for before.Next() {
		var k, st string
		var d sql.NullString
		if err := before.Scan(&k, &st, &d); err != nil {
			t.Fatalf("scan sentinel row: %v", err)
		}
		sentinel = append(sentinel, k+":"+st)
		if d.Valid {
			t.Errorf("sentinel row %q carries a digest %q, want NULL", k, d.String)
		}
	}
	_ = before.Close()
	if len(sentinel) != 4 {
		t.Fatalf("sentinel rows = %v, want exactly 4", sentinel)
	}
	t.Logf("sentinel manifest before write: %v", sentinel)

	entry := ManifestEntry{
		PlanKey:   PlanKeyPro,
		Digest:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Status:    ManifestStatusVerified,
		CheckedAt: now,
		ExpiresAt: now.Add(24 * time.Hour),
	}
	if err := store.PutManifest(ctx, entry); err != nil {
		t.Fatalf("PutManifest (verified): %v", err)
	}
	// Replay (upsert): same key, new digest/checked_at/expires_at — exactly
	// one row for 'pro', migrated from sentinel to verified.
	entry2 := entry
	entry2.Digest = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	entry2.CheckedAt = now.Add(time.Hour)
	entry2.ExpiresAt = now.Add(25 * time.Hour)
	if err := store.PutManifest(ctx, entry2); err != nil {
		t.Fatalf("PutManifest (upsert replay): %v", err)
	}
	var count int
	var status, digest string
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.plan_manifest WHERE plan_key = 'pro'`).Scan(&count); err != nil {
		t.Fatalf("count pro rows: %v", err)
	}
	if count != 1 {
		t.Fatalf("pro rows after upsert = %d, want exactly 1", count)
	}
	if err := db.QueryRowContext(ctx, `SELECT status, digest FROM public.plan_manifest WHERE plan_key = 'pro'`).Scan(&status, &digest); err != nil {
		t.Fatalf("read pro row: %v", err)
	}
	if status != "verified" || digest != entry2.Digest {
		t.Fatalf("pro row after upsert = (%q, %q), want (verified, %q)", status, digest, entry2.Digest)
	}
	var checkedAt, expiresAt time.Time
	if err := db.QueryRowContext(ctx, `SELECT checked_at, expires_at FROM public.plan_manifest WHERE plan_key = 'pro'`).Scan(&checkedAt, &expiresAt); err != nil {
		t.Fatalf("read pro timestamps: %v", err)
	}
	if !checkedAt.Equal(entry2.CheckedAt) || !expiresAt.Equal(entry2.ExpiresAt) {
		t.Fatalf("pro timestamps after upsert = (%v, %v), want (%v, %v)", checkedAt, expiresAt, entry2.CheckedAt, entry2.ExpiresAt)
	}

	// --- SetPricePresent: one-way, true-only, keyed on the closed enum ---
	present := func(key string) bool {
		t.Helper()
		var p bool
		if err := db.QueryRowContext(ctx, `SELECT price_present FROM public.plans WHERE plan_key = $1`, key).Scan(&p); err != nil {
			t.Fatalf("read price_present for %q: %v", key, err)
		}
		return p
	}
	for _, k := range orderedPlanKeys() {
		if present(k) {
			t.Fatalf("price_present already true for %q before the flip", k)
		}
	}
	// The false edge is refused by class and writes nothing.
	if err := store.SetPricePresent(ctx, PlanKeyScale, false); err == nil {
		t.Fatal("SetPricePresent(false): want class-only error, got nil")
	} else {
		var ce classError
		if !errors.As(err, &ce) || ce.class != ClassFlipWrite {
			t.Fatalf("SetPricePresent(false): class = %v, want flip_write", err)
		}
	}
	if present(PlanKeyScale) {
		t.Fatal("SetPricePresent(false) flipped scale — the flip-down edge must not exist")
	}
	// True flip lands on exactly the key named.
	if err := store.SetPricePresent(ctx, PlanKeyScale, true); err != nil {
		t.Fatalf("SetPricePresent(scale, true): %v", err)
	}
	if !present(PlanKeyScale) {
		t.Fatal("scale did not flip true after the verified flip call")
	}
	for _, k := range []string{PlanKeyPro, PlanKeyEnterpriseMonthly, PlanKeyEnterpriseAnnual} {
		if present(k) {
			t.Fatalf("price_present flipped for %q — the flip crossed rows", k)
		}
	}
	// An off-enum key is refused before any handle is opened.
	if err := store.SetPricePresent(ctx, "enterprise", true); err == nil {
		t.Fatal("SetPricePresent(enterprise, true): want class-only error, got nil")
	} else {
		var ce classError
		if !errors.As(err, &ce) || ce.class != ClassFlipWrite {
			t.Fatalf("SetPricePresent(enterprise, true): class = %v, want flip_write", err)
		}
	}
	// The false edge after a true flip still writes nothing (one-way).
	if err := store.SetPricePresent(ctx, PlanKeyScale, false); err == nil {
		t.Fatal("SetPricePresent(false) after flip: want class-only error, got nil")
	}
	if !present(PlanKeyScale) {
		t.Fatal("SetPricePresent(false) flipped scale DOWN — one-way violated")
	}

	t.Logf("write round-trip: PutManifest sentinel→verified→upsert ok (1 row, digest+timestamps byte-mirrored); SetPricePresent true-only ok (scale flipped; false refused by class with zero writes; off-enum refused)")

	// Final witness: dump both tables for the record.
	rows, err := db.QueryContext(ctx, `SELECT plan_key, price_present FROM public.plans ORDER BY plan_key`)
	if err != nil {
		t.Fatalf("dump plans: %v", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k string
		var p bool
		if err := rows.Scan(&k, &p); err != nil {
			t.Fatalf("scan plans row: %v", err)
		}
		t.Logf("plan row: %s price_present=%v", k, p)
	}
	manifestRows, err := db.QueryContext(ctx, `SELECT plan_key, status FROM public.plan_manifest ORDER BY plan_key`)
	if err != nil {
		t.Fatalf("dump manifest: %v", err)
	}
	defer func() { _ = manifestRows.Close() }()
	for manifestRows.Next() {
		var k, st string
		if err := manifestRows.Scan(&k, &st); err != nil {
			t.Fatalf("scan manifest row: %v", err)
		}
		t.Logf("manifest row: %s status=%s", k, st)
	}
}
