package models

// TKT-365b AC7 — the value-free gate (ADR-012d D1 / Enforcement surfaces,
// D-1): fail-closed rejection of any amount-class column in a
// plan-carrying table, exercised on the real DDL and on planted
// fixtures.
//
// Two halves:
//
//  1. Hermetic (always runs, no infra): the pattern-class matcher, a
//     planted-fixture negative test, and the model's pinned field set.
//  2. Venue-coupled (pgtest 15432 only, never 5432): applies the real
//     migration pair to a disposable per-package scratch database,
//     introspects information_schema.columns, asserts the pinned shape,
//     the seed, idempotence, and that the gate REJECTs a planted
//     unit_amount cell on the real path — then proves .down.sql
//     reversibility and re-applies up.sql.
//
// The price_present allowlist is deliberate and narrow: the pinned
// presence-only BOOLEAN (ADR-012d D1) is the ONE admissible in-class
// name. Everything else matching the class is a violation — fail-closed,
// renames cannot evade it, and no other in-class name is admissible.

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/csprng/core/internal/testvenue"
)

// sanctionedPlansVenueDSN is the pgtest scratch venue (port 15432). Never
// 5432 — the durable cluster is not a scratch venue.
const sanctionedPlansVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

// plansVenuePackage is this suite's per-package database identifier for
// the shared venue helper (TKT-267): the derived database is
// csprngtest_plans.
const plansVenuePackage = "plans"

// amountClassPattern is the pinned amount-class pattern class
// (TKT-365b Implementation details / AC7): price | amount | currency |
// cadence | interval | period | tier | sku | unit_amount | price_id.
var amountClassPattern = regexp.MustCompile(`(?i)(price|amount|currency|cadence|interval|period|tier|sku|unit_amount|price_id)`)

// amountClassAdmissible is the exact-name allowlist: only the pinned
// presence-only boolean (ADR-012d D1). No number-shaped name survives it.
var amountClassAdmissible = map[string]bool{
	"price_present": true,
}

// amountClassViolations returns the offending column names, fail-closed.
func amountClassViolations(cols []string) []string {
	var out []string
	for _, c := range cols {
		if amountClassAdmissible[strings.ToLower(c)] {
			continue
		}
		if amountClassPattern.MatchString(c) {
			out = append(out, c)
		}
	}
	return out
}

func TestAmountClassViolationsDetectsPlantedCells(t *testing.T) {
	tests := []struct {
		name string
		cols []string
		want []string
	}{
		{
			name: "pinned registry shape passes",
			cols: []string{"plan_key", "status", "retired_at", "price_present"},
			want: nil,
		},
		{
			name: "planted amount cells are rejected (negative fixture)",
			cols: []string{"plan_key", "status", "unit_amount", "currency"},
			want: []string{"unit_amount", "currency"},
		},
		{
			name: "every pinned class fails closed",
			cols: []string{"price", "amount", "currency", "cadence", "interval", "interval_count", "period", "tier", "sku", "price_id"},
			want: []string{"price", "amount", "currency", "cadence", "interval", "interval_count", "period", "tier", "sku", "price_id"},
		},
		{
			name: "case-insensitive; prefix/suffix renames cannot evade",
			cols: []string{"UnitAmount", "plan_price_cents", "amount_of_power"},
			want: []string{"UnitAmount", "plan_price_cents", "amount_of_power"},
		},
		{
			name: "price_present is the sole admissible in-class name",
			cols: []string{"price_present", "PRICE_PRESENT"},
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := amountClassViolations(tt.cols)
			if len(got) != len(tt.want) {
				t.Fatalf("amountClassViolations(%v) = %v, want %v", tt.cols, got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("amountClassViolations(%v) = %v, want %v", tt.cols, got, tt.want)
				}
			}
		})
	}
}

func TestPlanModelPinnedFieldSet(t *testing.T) {
	type wantField struct {
		goName string
		tag    string
	}
	want := []wantField{
		{"PlanKey", "plan_key"},
		{"Status", "status"},
		{"RetiredAt", "retired_at"},
		{"PricePresent", "price_present"},
	}
	typ := reflect.TypeOf((*Plan)(nil)).Elem()
	var fields []reflect.StructField
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.Anonymous {
			continue // embedded bun.BaseModel — not a value-bearing cell
		}
		fields = append(fields, f)
	}
	if len(fields) != len(want) {
		t.Fatalf("Plan declares %d value-bearing fields, want exactly %d (value-free contract)", len(fields), len(want))
	}
	for i, w := range want {
		f := fields[i]
		if f.Name != w.goName {
			t.Errorf("field %d = %s, want %s", i, f.Name, w.goName)
		}
		tag := strings.Split(f.Tag.Get("bun"), ",")[0]
		if tag != w.tag {
			t.Errorf("field %s bun tag column = %q, want %q", f.Name, tag, w.tag)
		}
	}
}

func plansVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedPlansVenueDSN
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		t.Fatalf("venue DSN %q is not a parseable postgres URL", base)
	}
	if parsed.Port() != "15432" {
		t.Fatalf("refusing venue: port %q is not 15432 — the scratch venue lives on port 15432 (never 5432)", parsed.Port())
	}
	// Probe before concluding the venue is down.
	probe, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open the venue: %v", err)
	}
	defer func() { _ = probe.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := probe.PingContext(ctx); err != nil {
		// Named not-run, never a silent pass, never an improvised venue.
		t.Skipf("pgtest venue unreachable (%v) — probe port 15432 before concluding the venue is down; recorded as NOT RUN", redactPlansDSN(base))
		return "", false
	}
	return base, true
}

func redactPlansDSN(dsn string) string {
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

func plansMigrationSQL(t *testing.T, name string) string {
	t.Helper()
	path := "../../migrations/" + name
	buf, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v — the suite runs with CWD = the package directory", path, err)
	}
	return string(buf)
}

func plansTableColumns(t *testing.T, ctx context.Context, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(ctx, `
		SELECT column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'plans'
		ORDER BY ordinal_position`)
	if err != nil {
		t.Fatalf("introspect public.plans columns: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatalf("scan column_name: %v", err)
		}
		cols = append(cols, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("introspect rows: %v", err)
	}
	return cols
}

func plansTableExists(t *testing.T, ctx context.Context, db *sql.DB) bool {
	t.Helper()
	var reg *string
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('public.plans')::text`).Scan(&reg); err != nil {
		t.Fatalf("to_regclass('public.plans'): %v", err)
	}
	return reg != nil
}

func TestPlansTableValueFreeOnScratchVenue(t *testing.T) {
	base, ok := plansVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, plansVenuePackage)
	// Exec mode (simple protocol) lets one Exec apply the whole pair file.
	scratchDSN += "&default_query_exec_mode=exec"
	db, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	defer func() { _ = db.Close() }()

	upSQL := plansMigrationSQL(t, "000050_plan_registry.up.sql")
	downSQL := plansMigrationSQL(t, "000050_plan_registry.down.sql")

	// Apply the up migration; the table must now exist with the pinned shape.
	if _, err := db.ExecContext(ctx, upSQL); err != nil {
		t.Fatalf("apply 000050 up migration: %v", err)
	}
	cols := plansTableColumns(t, ctx, db)
	wantCols := []string{"plan_key", "status", "retired_at", "price_present"}
	if strings.Join(cols, ",") != strings.Join(wantCols, ",") {
		t.Fatalf("public.plans columns = %v, want exactly %v (value-free pin)", cols, wantCols)
	}
	if v := amountClassViolations(cols); len(v) != 0 {
		t.Fatalf("value-free gate REJECTED the real schema: offending cells %v", v)
	}

	// No tenant_id / tenant_template coupling anywhere in the shape.
	for _, c := range cols {
		if strings.Contains(strings.ToLower(c), "tenant") {
			t.Fatalf("public.plans carries tenant-coupled column %q — value-free, platform-global pin", c)
		}
	}
	const fkSQL = `
		SELECT count(*) FROM information_schema.table_constraints
		WHERE constraint_type = 'FOREIGN KEY'
		  AND table_schema = 'public' AND table_name = 'plans'`
	var fkCount int
	if err := db.QueryRowContext(ctx, fkSQL).Scan(&fkCount); err != nil {
		t.Fatalf("count FK constraints on public.plans: %v", err)
	}
	if fkCount != 0 {
		t.Fatalf("public.plans carries %d FOREIGN KEY constraint(s) — platform-global, no FK pin", fkCount)
	}

	// Seed bars: exactly four rows, byte-equal keys, price_present=false everywhere.
	const countSQL = `SELECT count(*) FROM public.plans`
	var count int
	if err := db.QueryRowContext(ctx, countSQL).Scan(&count); err != nil {
		t.Fatalf("count seed rows: %v", err)
	}
	if count != 4 {
		t.Fatalf("seed row count = %d, want exactly 4", count)
	}
	keyRows, err := db.QueryContext(ctx, `SELECT plan_key FROM public.plans ORDER BY plan_key`)
	if err != nil {
		t.Fatalf("read seed keys: %v", err)
	}
	var keys []string
	for keyRows.Next() {
		var k string
		if err := keyRows.Scan(&k); err != nil {
			_ = keyRows.Close()
			t.Fatalf("scan seed key: %v", err)
		}
		keys = append(keys, k)
	}
	_ = keyRows.Close()
	if err := keyRows.Err(); err != nil {
		t.Fatalf("iterate seed keys: %v", err)
	}
	wantKeys := "enterprise-annual,enterprise-monthly,pro,scale"
	if got := strings.Join(keys, ","); got != wantKeys {
		t.Fatalf("seed keys = %q, want byte-equal %q", got, wantKeys)
	}
	var allFalse bool
	if err := db.QueryRowContext(ctx, `SELECT bool_and(price_present = false) FROM public.plans`).Scan(&allFalse); err != nil {
		t.Fatalf("bool_and(price_present = false): %v", err)
	}
	if !allFalse {
		t.Fatal("seed minted a price_present=true row — the flip is provisioner-only (ADR-012d D3)")
	}

	// Idempotence: re-apply up.sql — the count stays exactly four.
	if _, err := db.ExecContext(ctx, upSQL); err != nil {
		t.Fatalf("re-apply 000050 up migration (idempotence): %v", err)
	}
	if err := db.QueryRowContext(ctx, countSQL).Scan(&count); err != nil {
		t.Fatalf("count seed rows after idempotent re-apply: %v", err)
	}
	if count != 4 {
		t.Fatalf("seed row count after idempotent re-apply = %d, want exactly 4", count)
	}

	// Fail-closed on the real path: plant an amount-class cell; the gate
	// must REJECT it and name the offender. Then drop it again.
	if _, err := db.ExecContext(ctx, `ALTER TABLE public.plans ADD COLUMN unit_amount integer`); err != nil {
		t.Fatalf("plant fixture unit_amount: %v", err)
	}
	planted := plansTableColumns(t, ctx, db)
	violations := amountClassViolations(planted)
	if len(violations) != 1 || violations[0] != "unit_amount" {
		t.Fatalf("value-free gate violations after planting unit_amount = %v, want exactly [unit_amount]", violations)
	}
	if _, err := db.ExecContext(ctx, `ALTER TABLE public.plans DROP COLUMN unit_amount`); err != nil {
		t.Fatalf("remove planted fixture: %v", err)
	}
	if cols := plansTableColumns(t, ctx, db); strings.Join(cols, ",") != strings.Join(wantCols, ",") {
		t.Fatalf("public.plans columns after fixture drop = %v, want the pinned shape %v", cols, wantCols)
	}

	// Rollback: down.sql drops the table; up.sql re-creates and re-seeds.
	if _, err := db.ExecContext(ctx, downSQL); err != nil {
		t.Fatalf("apply 000050 down migration: %v", err)
	}
	if plansTableExists(t, ctx, db) {
		t.Fatal("public.plans still exists after down migration")
	}
	if _, err := db.ExecContext(ctx, upSQL); err != nil {
		t.Fatalf("re-apply 000050 up migration after down: %v", err)
	}
	if err := db.QueryRowContext(ctx, countSQL).Scan(&count); err != nil {
		t.Fatalf("count seed rows after down+up round trip: %v", err)
	}
	if count != 4 {
		t.Fatalf("seed row count after down+up round trip = %d, want exactly 4", count)
	}
}
