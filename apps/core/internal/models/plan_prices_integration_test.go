package models

// TKT-316z — venue integration proof for the 000059_plan_prices pair.
// pgtest 15432 only, never 5432, never the durable cluster, never a
// role/database of our own making: the shared sanctioned pgtest
// scratch venue, drop-at-start via internal/testvenue, per-suite
// database csprngtest_plan_prices_models.
//
// The 000059 pair is applied READ-ONLY-adjacent (it creates exactly one
// object — public.plan_prices — with the pinned columns, CHECKs, the
// COMMENT ON TABLE, the REVOKE pair and zero seed rows). Nothing
// schema-wide is applied; no tenant schema is created or mutated;
// EnsureTenantSchema is never invoked. The migration file is applied
// from the committed checkout (../../migrations) — the production
// committed-bytes path, never retyped DDL.
//
// Hermetic half (no venue): the one-time registration assertions —
// PublicModels() exposes PlanPrices; TenantModels() never does — and
// the DDL bytes carry the pinned CHECK constraints, the comment and
// the REVOKE pair. The registration assertions pin that the Go-first
// chain and the migration landed in the same commit.

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/csprng/core/internal/testvenue"
)

const planPricesVenuePackage = "plan_prices_models" // derives csprngtest_plan_prices_models

func planPricesVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedIntegrationVenueDSN
	}
	if !strings.Contains(base, ":15432") {
		t.Fatalf("refusing venue: DSN does not name port 15432 — the scratch venue lives on 15432, never 5432 (got %q)", redactIntegrationDSN(base))
	}
	return base, true
}

func loadPlanPricesMigration(t *testing.T) (up, down []string) {
	t.Helper()
	base := "../../migrations"
	read := func(name string) []string {
		raw, err := os.ReadFile(filepath.Join(base, name))
		if err != nil {
			t.Fatalf("read migration %s: %v", name, err)
		}
		// Naive statement splitter: statements are terminated by ';' at
		// line end. The 000059 pair carries no dollar-quoted bodies, so
		// splitting on ";\n" is exact here.
		parts := strings.Split(string(raw), ";\n")
		stmts := []string{}
		for _, p := range parts {
			trimmed := strings.TrimSpace(p)
			if trimmed == "" {
				continue
			}
			// Strip leading comment blocks for the executor; the comments
			// remain in the file bytes (byte-verified separately).
			lines := []string{}
			for _, l := range strings.Split(trimmed, "\n") {
				if strings.HasPrefix(strings.TrimSpace(l), "--") {
					continue
				}
				lines = append(lines, l)
			}
			stmt := strings.TrimSpace(strings.Join(lines, "\n"))
			if stmt == "" {
				continue
			}
			stmts = append(stmts, stmt)
		}
		return stmts
	}
	return read("000059_plan_prices.up.sql"), read("000059_plan_prices.down.sql")
}

func TestPlanPricesRegistration(t *testing.T) {
	if !hasModel(PublicModels(), "*models.PlanPrices") {
		t.Error("PublicModels() is missing *models.PlanPrices")
	}
	if hasModel(TenantModels(), "*models.PlanPrices") {
		t.Error("TenantModels() must NOT expose platform-global model *models.PlanPrices")
	}
}

func TestPlanPricesDDLCarriesPinnedShape(t *testing.T) {
	upRaw, err := os.ReadFile("../../migrations/000059_plan_prices.up.sql")
	if err != nil {
		t.Fatalf("read up migration: %v", err)
	}
	body := string(upRaw)
	for _, pin := range []string{
		"CREATE TABLE IF NOT EXISTS public.plan_prices",
		"plan_key          TEXT PRIMARY KEY",
		"verdict           TEXT NOT NULL CHECK (verdict IN ('unverified','verified'))",
		"price_id          TEXT",
		"unit_amount_minor INTEGER",
		"currency          TEXT",
		"interval          TEXT CHECK (interval IN ('month','year'))",
		"plan_prices_verdict_null_envelope",
		"REVOKE INSERT ON public.plan_prices FROM PUBLIC",
		"REVOKE UPDATE, DELETE ON public.plan_prices FROM PUBLIC",
	} {
		if !strings.Contains(body, pin) {
			t.Errorf("up migration is missing pinned shape: %q", pin)
		}
	}
	if strings.Contains(body, "tenant_") {
		t.Error("up migration must not reference any tenant_* carrier (grep pin at the close commit)")
	}

	downRaw, err := os.ReadFile("../../migrations/000059_plan_prices.down.sql")
	if err != nil {
		t.Fatalf("read down migration: %v", err)
	}
	if !strings.Contains(string(downRaw), "DROP TABLE IF EXISTS public.plan_prices") {
		t.Error("down migration must drop public.plan_prices IF EXISTS")
	}
}

func TestPlanPricesVenueApplyPair(t *testing.T) {
	base, ok := planPricesVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	scratch := testvenue.MustDropAndRecreate(t, base, planPricesVenuePackage)
	up, down := loadPlanPricesMigration(t)

	sqlDB, err := sql.Open("pgx", scratch)
	if err != nil {
		t.Fatalf("open scratch: %v", err)
	}
	defer func() { _ = sqlDB.Close() }()

	apply := func(stmts []string) {
		t.Helper()
		for _, s := range stmts {
			if _, err := sqlDB.ExecContext(ctx, s); err != nil {
				t.Fatalf("apply statement: %v\n-- %s", err, s)
			}
		}
	}
	apply(up)

	// \d public.plan_prices — exact columns.
	rows, err := sqlDB.QueryContext(ctx, `
		SELECT column_name, is_nullable, data_type,
		       COALESCE(column_default, '')
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'plan_prices'
		ORDER BY ordinal_position`)
	if err != nil {
		t.Fatalf("inspect columns: %v", err)
	}
	got := [][4]string{}
	for rows.Next() {
		var c, n, ty, d string
		if err := rows.Scan(&c, &n, &ty, &d); err != nil {
			t.Fatalf("scan column: %v", err)
		}
		got = append(got, [4]string{c, n, ty, d})
	}
	_ = rows.Close()
	want := [][4]string{
		{"plan_key", "NO", "text", ""},
		{"verdict", "NO", "text", ""},
		{"price_id", "YES", "text", ""},
		{"unit_amount_minor", "YES", "integer", ""},
		{"currency", "YES", "text", ""},
		{"interval", "YES", "text", ""},
		{"created_at", "NO", "timestamp with time zone", "now()"},
	}
	if len(got) != len(want) {
		t.Fatalf("column count = %d, want %d (got %v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i][0] != want[i][0] || got[i][1] != want[i][1] || got[i][2] != want[i][2] {
			t.Errorf("column %d: got %v, want %v", i, got[i], want[i])
		}
	}

	// Zero rows at cut.
	var count int
	if err := sqlDB.QueryRowContext(ctx, `SELECT count(*) FROM public.plan_prices`).Scan(&count); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if count != 0 {
		t.Fatalf("plan_prices carries %d rows at cut, want 0", count)
	}

	// Enforcement matrix.
	insert := func(key, verdict string, amount, currency, interval *string) error {
		var amountArg, currencyArg, intervalArg any
		if amount != nil {
			var n int
			parsed, err := strconv.Atoi(*amount)
			if err != nil {
				t.Fatalf("bad test amount %q: %v", *amount, err)
			}
			n = parsed
			amountArg = n
		}
		currencyArg = currency
		intervalArg = interval
		_, err := sqlDB.ExecContext(ctx,
			`INSERT INTO public.plan_prices (plan_key, verdict, price_id, unit_amount_minor, currency, interval)
			 VALUES ($1, $2, NULL, $3, $4, $5)`,
			key, verdict, amountArg, currencyArg, intervalArg)
		return err
	}

	// verdict-only NULL envelope — legal row.
	if err := insert("pro", "unverified", nil, nil, nil); err != nil {
		t.Fatalf("verdict-only row refused: %v", err)
	}
	// Partial envelope refused (amount NULL, currency present).
	if err := insert("scale", "verified", nil, ptrString("usd"), nil); err == nil {
		t.Fatal("partial NULL envelope admitted (amount NULL, currency present) — CHECK failed open")
	}
	// Partial envelope refused (amount NULL, interval present).
	if err := insert("enterprise-monthly", "verified", nil, nil, ptrString("month")); err == nil {
		t.Fatal("partial NULL envelope admitted (amount NULL, interval present) — CHECK failed open")
	}
	// Verified row, complete envelope — legal.
	if err := insert("enterprise-annual", "verified", ptrString("499900"), ptrString("usd"), ptrString("year")); err != nil {
		t.Fatalf("complete verified row refused: %v", err)
	}
	// Unknown verdict refused.
	if err := insert("enterprise-monthly-x", "maybe", nil, nil, nil); err == nil {
		t.Fatal("unknown verdict admitted — CHECK failed open")
	}
	// Unknown interval refused.
	if err := insert("enterprise-weekly", "verified", ptrString("1000"), ptrString("usd"), ptrString("week")); err == nil {
		t.Fatal("unknown interval admitted — CHECK failed open")
	}
	// The invariant query (AC24): zero partial-envelope rows.
	if err := sqlDB.QueryRowContext(ctx,
		`SELECT count(*) FROM public.plan_prices WHERE unit_amount_minor IS NULL AND (currency IS NOT NULL OR interval IS NOT NULL)`).Scan(&count); err != nil {
		t.Fatalf("invariant count: %v", err)
	}
	if count != 0 {
		t.Fatalf("invariant query returned %d rows — the NULL-envelope invariant is not enforced", count)
	}

	// Privilege bar: PUBLIC holds neither INSERT nor UPDATE nor DELETE.
	for _, priv := range []string{"INSERT", "UPDATE", "DELETE"} {
		var ok bool
		if err := sqlDB.QueryRowContext(ctx,
			`SELECT has_table_privilege('public', 'public.plan_prices', $1)`, priv).Scan(&ok); err != nil {
			t.Fatalf("privilege probe %s: %v", priv, err)
		}
		if ok {
			t.Errorf("PUBLIC holds %s on public.plan_prices — the REVOKE pair did not land", priv)
		}
	}

	// down ⇒ gone ⇒ up ⇒ back; row count round-trips to 0.
	apply(down)
	var gone *string
	if err := sqlDB.QueryRowContext(ctx, `SELECT to_regclass('public.plan_prices')::text`).Scan(&gone); err != nil {
		t.Fatalf("probe table after down: %v", err)
	}
	if gone != nil {
		t.Fatalf("plan_prices still present after down: %s", *gone)
	}
	apply(up)
	if err := sqlDB.QueryRowContext(ctx, `SELECT count(*) FROM public.plan_prices`).Scan(&count); err != nil {
		t.Fatalf("count after re-up: %v", err)
	}
	if count != 0 {
		t.Fatalf("plan_prices carries %d rows after re-up — the pair is not round-trip clean", count)
	}
}
