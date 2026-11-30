package models

// TKT-316n Stage A — the value-free gate for the market catalogue
// substrate (ADR-041f Enforcement surfaces, row 2 "value-free CI
// grep"; ADR-012d D-1 lineage). Fail-closed rejection of any
// amount-class column in the four objects the 000052 pair lands,
// exercised on the real DDL, the real seed, and the models, plus
// planted fixtures.
//
// Two halves:
//
//  1. Hermetic (always runs, no infra): the pattern-class matcher, a
//     planted-fixture negative test, the pinned field sets of the four
//     models, a DDL column-cell parse of 000052 (column cells only —
//     table names and comment prose are not cells), and the seed's
//     pinned key set / plan-only / false-presence bars.
//  2. Venue-coupled (pgtest 15432 only, never 5432): applies the real
//     migration pair to a disposable per-package scratch database,
//     introspects information_schema.columns for all four objects,
//     asserts the pinned shape, the seed (twelve rows, byte-equal keys,
//     all type='plan', price_present all false), idempotence, that the
//     gate REJECTs a planted unit_amount cell on the real path — then
//     proves .down.sql reversibility and re-applies up.sql.
//
// The price_present allowlist is deliberate and narrow: the pinned
// presence-only BOOLEAN is the ONE admissible in-class name (the
// 2026-11-17 M-PresenceSemantics ruling pins it constant-false on this
// carrier forever). Everything else matching the class is a violation —
// fail-closed, renames cannot evade it.
//
// Refusal set extension vs the plans_valuefree_test.go class: `floor`
// is refused on this carrier (the TKT-316n dispatch names floor refused;
// floors bind the D3 floor artefact only and never ride a template,
// ledger, or outbox cell). The admission rule stays exact-name
// allowlisted; nothing else is widened.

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

// sanctionedMarketCatalogueVenueDSN is the pgtest scratch venue (port
// 15432). Never 5432 — the durable cluster is not a scratch venue.
const sanctionedMarketCatalogueVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

// marketCatalogueVenuePackage is this suite's per-package database
// identifier for the shared venue helper (TKT-267): the derived
// database is csprngtest_market_catalogue.
const marketCatalogueVenuePackage = "market_catalogue"

// marketAmountClassPattern is the pinned amount-class pattern class
// (plans_valuefree_test.go class, extended with `floor` per TKT-316n):
// price | amount | currency | cadence | interval | period | tier | sku |
// unit_amount | price_id | floor.
var marketAmountClassPattern = regexp.MustCompile(`(?i)(price|amount|currency|cadence|interval|period|tier|sku|unit_amount|price_id|floor)`)

// marketAmountClassAdmissible is the exact-name allowlist: only the pinned
// presence-only boolean. No number-shaped name survives it.
var marketAmountClassAdmissible = map[string]bool{
	"price_present": true,
}

// marketAmountClassAdmissiblePriceChanges is the 000053 carve-out
// (option A, user ruling 2026-11-17, in-session: 'A'): the TENANT-schema
// authoring ledger — never the public carriers — may carry the tenant's
// authored override amounts as tenant business data. The carve-out is
// exact-name and scoped to the PriceChanges model ONLY; every other
// carrier (public.market_template, public.mint_outbox,
// tenant_template.mint_dedup_ledger) keeps the default allowlist
// unchanged and fails closed on the same bytes. Verdict-only rows keep
// the three cells NULL forever; nothing else widens.
var marketAmountClassAdmissiblePriceChanges = map[string]bool{
	"unit_amount_minor": true,
	"currency":          true,
	"interval":          true,
}

// marketAmountClassViolations returns the offending column names, fail-closed.
func marketAmountClassViolations(cols []string) []string {
	return marketAmountClassViolationsAdmissible(cols, marketAmountClassAdmissible)
}

func marketAmountClassViolationsAdmissible(cols []string, admissible map[string]bool) []string {
	var out []string
	for _, c := range cols {
		if admissible[strings.ToLower(c)] {
			continue
		}
		if marketAmountClassPattern.MatchString(c) {
			out = append(out, c)
		}
	}
	return out
}

func TestMarketTemplateValueFree(t *testing.T) {
	tests := []struct {
		name string
		cols []string
		want []string
	}{
		{
			name: "pinned registry shape passes",
			cols: []string{"key", "type", "persona", "lifecycle", "price_present"},
			want: nil,
		},
		{
			name: "pinned price_changes shape passes",
			cols: []string{"id", "snapshot_id", "rung_key", "verdict", "policy_version", "created_at"},
			want: nil,
		},
		{
			name: "000053 authoring cells pass on the PriceChanges carve-out only",
			cols: []string{"id", "snapshot_id", "rung_key", "verdict", "policy_version", "unit_amount_minor", "currency", "interval", "created_at"},
			want: []string{"unit_amount_minor", "currency", "interval"},
		},
		{
			name: "pinned mint_outbox shape passes",
			cols: []string{"id", "subject", "payload", "snapshot_uuid", "pub_at", "created_at"},
			want: nil,
		},
		{
			name: "pinned mint_dedup_ledger shape passes",
			cols: []string{"snapshot_uuid", "kind", "item_token", "digest", "created_at"},
			want: nil,
		},
		{
			name: "planted amount cells are rejected (negative fixture)",
			cols: []string{"key", "type", "unit_amount", "currency"},
			want: []string{"unit_amount", "currency"},
		},
		{
			name: "every pinned class fails closed, floor included",
			cols: []string{"price", "amount", "currency", "cadence", "interval", "interval_count", "period", "tier", "sku", "price_id", "floor", "floor_value"},
			want: []string{"price", "amount", "currency", "cadence", "interval", "interval_count", "period", "tier", "sku", "price_id", "floor", "floor_value"},
		},
		{
			name: "case-insensitive; prefix/suffix renames cannot evade",
			cols: []string{"UnitAmount", "row_price_cents", "amount_of_power"},
			want: []string{"UnitAmount", "row_price_cents", "amount_of_power"},
		},
		{
			name: "price_present is the sole admissible in-class name",
			cols: []string{"price_present", "PRICE_PRESENT"},
			want: nil,
		},
		{
			name: "kind/digest/item_token carry no in-class name",
			cols: []string{"kind", "item_token", "digest"},
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := marketAmountClassViolations(tt.cols)
			if len(got) != len(tt.want) {
				t.Fatalf("marketAmountClassViolations(%v) = %v, want %v", tt.cols, got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("marketAmountClassViolations(%v) = %v, want %v", tt.cols, got, tt.want)
				}
			}
		})
	}
}

// modelBunColumns returns the bun-tag column name of every value-bearing
// field of the model, in declaration order.
func modelBunColumns(t *testing.T, m any) []string {
	t.Helper()
	typ := reflect.TypeOf(m)
	for typ.Kind() == reflect.Ptr {
		typ = typ.Elem()
	}
	var cols []string
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.Anonymous {
			continue // embedded bun.BaseModel — not a value-bearing cell
		}
		tag := strings.Split(f.Tag.Get("bun"), ",")[0]
		if tag == "" {
			t.Fatalf("field %s on %s carries no bun tag — the gate fails closed on unreadable cells", f.Name, typ)
		}
		cols = append(cols, tag)
	}
	return cols
}

func TestMarketTemplateValueFreeModelFieldSets(t *testing.T) {
	for _, m := range []any{(*MarketTemplate)(nil), (*MintOutbox)(nil), (*MintDedupLedger)(nil)} {
		cols := modelBunColumns(t, m)
		if v := marketAmountClassViolations(cols); len(v) != 0 {
			t.Errorf("model %T carries amount-class cells %v — value-free violation (ADR-041f S2, ADR-012d D-1)", m, v)
		}
	}
	// PriceChanges is the one carrier the 2026-11-17 Option A ruling
	// narrows for: the 000053 cells are admissible there ONLY (tenant
	// business data) — and nothing else joins the admissible set.
	pcAdmissible := map[string]bool{
		"unit_amount_minor": true,
		"currency":          true,
		"interval":          true,
	}
	pcCols := modelBunColumns(t, (*PriceChanges)(nil))
	if v := marketAmountClassViolationsAdmissible(pcCols, pcAdmissible); len(v) != 0 {
		t.Errorf("model %T carries amount-class cells %v beyond the 000053 carve-out — value-free violation (ADR-041f S2, ADR-012d D-1; option A 2026-11-17)", (*PriceChanges)(nil), v)
	}
	// The default allowlist must still fail the 000053 cells — the
	// carve-out never leaks into the default gate.
	if v := marketAmountClassViolations(pcCols); len(v) != 3 {
		t.Errorf("default value-free allowlist on PriceChanges = %v, want exactly the three 2026-11-17 000053 cells", v)
	}
}

// stripLineComments removes `--` comments line by line so comment prose
// naming CREATE TABLE never enters a statement scan. This migration's
// comment prose contains no `--` inside string literals; a literal with
// `--` would be a defect in the migration, not something to model here.
func stripLineComments(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if j := strings.Index(line, "--"); j >= 0 {
			lines[i] = line[:j]
		}
	}
	return strings.Join(lines, "\n")
}

// createTableBlocks extracts the parenthesised bodies of CREATE TABLE
// statements in a migration's bytes, one per table. COMMENT/INSERT/REVOKE
// statements never enter a block.
func createTableBlocks(t *testing.T, sqlBytes string) []string {
	t.Helper()
	sqlBytes = stripLineComments(sqlBytes)
	var blocks []string
	rest := sqlBytes
	for {
		i := strings.Index(strings.ToUpper(rest), "CREATE TABLE")
		if i < 0 {
			break
		}
		open := strings.Index(rest[i:], "(")
		if open < 0 {
			t.Fatalf("CREATE TABLE without body in migration bytes")
		}
		depth := 0
		for j := open; j < len(rest[i:]); j++ {
			switch rest[i:][j] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					blocks = append(blocks, rest[i+open+1:i+j])
					rest = rest[i+j+1:]
					goto next
				}
			}
		}
		t.Fatalf("unterminated CREATE TABLE body in migration bytes")
	next:
	}
	return blocks
}

// columnCells returns the leading identifier of every column definition
// in a CREATE TABLE body. Table-constraint lines (CONSTRAINT /
// PRIMARY KEY / FOREIGN KEY / UNIQUE) are cells' boundaries, not cells,
// and are skipped.
func columnCells(body string) []string {
	var cols []string
	depth := 0
	start := 0
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				cols = append(cols, cellName(body[start:i]))
				start = i + 1
			}
		}
	}
	cols = append(cols, cellName(body[start:]))
	out := make([]string, 0, len(cols))
	for _, c := range cols {
		if c != "" {
			out = append(out, c)
		}
	}
	return out
}

func cellName(def string) string {
	def = strings.TrimSpace(def)
	upper := strings.ToUpper(def)
	for _, skip := range []string{"CONSTRAINT", "PRIMARY KEY", "FOREIGN KEY", "UNIQUE", "CHECK"} {
		if strings.HasPrefix(upper, skip) {
			return ""
		}
	}
	fields := strings.Fields(def)
	if len(fields) == 0 {
		return ""
	}
	return strings.Trim(fields[0], `"`)
}

func migrationUpBytes(t *testing.T) string {
	t.Helper()
	buf, err := os.ReadFile("../../migrations/000052_market_catalogue.up.sql")
	if err != nil {
		t.Fatalf("read 000052 up migration: %v — the suite runs with CWD = the package directory", err)
	}
	return string(buf)
}

func TestMarketTemplateValueFreeMigrationDDL(t *testing.T) {
	blocks := createTableBlocks(t, migrationUpBytes(t))
	if len(blocks) != 4 {
		t.Fatalf("000052 carries %d CREATE TABLE blocks, want exactly 4 (public.market_template, public.mint_outbox, tenant_template.price_changes, tenant_template.mint_dedup_ledger)", len(blocks))
	}
	var ddlCols []string
	for _, b := range blocks {
		ddlCols = append(ddlCols, columnCells(b)...)
	}
	if v := marketAmountClassViolations(ddlCols); len(v) != 0 {
		t.Fatalf("value-free gate REJECTED the real DDL: offending cells %v", v)
	}

	// The seed INSERT must carry exactly the ruled twelve byte-equal
	// keys, every row type='plan', zero type='addon' rows, and
	// price_present=false everywhere (ADR-041f 2026-11-17 SUPERSESSION).
	up := migrationUpBytes(t)
	insertStart := strings.Index(strings.ToUpper(up), "INSERT INTO PUBLIC.MARKET_TEMPLATE")
	if insertStart < 0 {
		t.Fatal("000052 carries no seed INSERT INTO public.market_template")
	}
	insertBlock := up[insertStart:]
	if end := strings.Index(insertBlock, ";"); end >= 0 {
		insertBlock = insertBlock[:end]
	}
	wantKeys := []string{
		"free",
		"consumer-basic", "consumer-pro", "consumer-premium",
		"provider-basic", "provider-pro", "provider-premium",
		"guardian-solo", "guardian-family",
		"org-starter", "org-team", "org-scale",
	}
	for _, k := range wantKeys {
		if !strings.Contains(insertBlock, "'"+k+"'") {
			t.Errorf("seed INSERT block is missing ruled key %q", k)
		}
	}
	if strings.Contains(insertBlock, "'addon'") {
		t.Error("seed INSERT block carries a type='addon' literal — zero addon rows may ever be seeded")
	}
	rowCount := strings.Count(insertBlock, "('")
	if rowCount != len(wantKeys) {
		t.Errorf("seed INSERT block carries %d value tuples, want exactly %d", rowCount, len(wantKeys))
	}
	// Every tuple ends with `false` — price_present never true on this carrier.
	for _, line := range strings.Split(insertBlock, "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, "'plan'") {
			continue
		}
		trimmed := strings.TrimSuffix(strings.TrimSuffix(line, ","), ")")
		trimmed = strings.TrimSpace(trimmed)
		if !strings.HasSuffix(trimmed, "false") {
			t.Errorf("seed tuple line %q does not end with price_present=false", line)
		}
	}
	if strings.Contains(insertBlock, "true") {
		t.Error("seed INSERT block carries the literal `true` — price_present is provisioner-only (never seeded true)")
	}
}

func marketCatalogueVenueBaseDSN(t *testing.T) (string, bool) {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL"))
	if base == "" {
		base = sanctionedMarketCatalogueVenueDSN
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		t.Fatalf("venue DSN %q is not a parseable postgres URL", base)
	}
	if parsed.Port() != "15432" {
		t.Fatalf("refusing venue: port %q is not 15432 — the scratch venue lives on port 15432 (never 5432)", parsed.Port())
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
		t.Skipf("pgtest venue unreachable (%v) — probe port 15432 before concluding the venue is down; recorded as NOT RUN", redactMarketCatalogueDSN(base))
		return "", false
	}
	return base, true
}

func redactMarketCatalogueDSN(dsn string) string {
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

func marketCatalogueTableColumns(t *testing.T, ctx context.Context, db *sql.DB, schema, table string) []string {
	t.Helper()
	rows, err := db.QueryContext(ctx, `
		SELECT column_name FROM information_schema.columns
		WHERE table_schema = $1 AND table_name = $2
		ORDER BY ordinal_position`, schema, table)
	if err != nil {
		t.Fatalf("introspect %s.%s columns: %v", schema, table, err)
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

func marketCatalogueMigrationSQL(t *testing.T, name string) string {
	t.Helper()
	path := "../../migrations/" + name
	buf, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v — the suite runs with CWD = the package directory", path, err)
	}
	return string(buf)
}

func TestMarketTemplateValueFreeOnScratchVenue(t *testing.T) {
	base, ok := marketCatalogueVenueBaseDSN(t)
	if !ok {
		return
	}
	ctx := context.Background()
	scratchDSN := testvenue.MustDropAndRecreate(t, base, marketCatalogueVenuePackage)
	// Exec mode (simple protocol) lets one Exec apply the whole pair file.
	scratchDSN += "&default_query_exec_mode=exec"
	db, err := sql.Open("pgx", scratchDSN)
	if err != nil {
		t.Fatalf("open scratch venue: %v", err)
	}
	defer func() { _ = db.Close() }()

	upSQL := marketCatalogueMigrationSQL(t, "000052_market_catalogue.up.sql")
	downSQL := marketCatalogueMigrationSQL(t, "000052_market_catalogue.down.sql")
	extUpSQL := marketCatalogueMigrationSQL(t, "000053_price_overrides_extend.up.sql")
	extDownSQL := marketCatalogueMigrationSQL(t, "000053_price_overrides_extend.down.sql")

	// Apply the up migrations; all four tables must now exist with the pinned shape.
	if _, err := db.ExecContext(ctx, upSQL); err != nil {
		t.Fatalf("apply 000052 up migration: %v", err)
	}
	if _, err := db.ExecContext(ctx, extUpSQL); err != nil {
		t.Fatalf("apply 000053 up migration: %v", err)
	}

	wantCols := map[string][]string{
		"public.market_template":            {"key", "type", "persona", "lifecycle", "price_present"},
		"public.mint_outbox":                {"id", "subject", "payload", "snapshot_uuid", "pub_at", "created_at"},
		"tenant_template.price_changes":     {"id", "snapshot_id", "rung_key", "verdict", "policy_version", "created_at", "unit_amount_minor", "currency", "interval"},
		"tenant_template.mint_dedup_ledger": {"snapshot_uuid", "kind", "item_token", "digest", "created_at"},
	}
	for table, want := range wantCols {
		schema, name := table[:strings.Index(table, ".")], table[strings.Index(table, ".")+1:]
		cols := marketCatalogueTableColumns(t, ctx, db, schema, name)
		if strings.Join(cols, ",") != strings.Join(want, ",") {
			t.Fatalf("%s columns = %v, want exactly %v (value-free pin)", table, cols, want)
		}
		if table == "tenant_template.price_changes" {
			// The 000053 option A carve-out: the tenant-business amount
			// cells are admissible on this carrier ONLY; everything else
			// on it still fails closed under the default-class gate plus
			// this carrier's exact-name carve-out.
			if v := marketAmountClassViolationsAdmissible(cols, marketAmountClassAdmissiblePriceChanges); len(v) != 0 {
				t.Fatalf("value-free gate (option A carve-out) REJECTED the real schema %s: offending cells %v", table, v)
			}
			continue
		}
		if v := marketAmountClassViolations(cols); len(v) != 0 {
			t.Fatalf("value-free gate REJECTED the real schema %s: offending cells %v", table, v)
		}
	}

	// Seed bars: exactly twelve rows, byte-equal keys, all type='plan',
	// price_present=false everywhere.
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.market_template`).Scan(&count); err != nil {
		t.Fatalf("count seed rows: %v", err)
	}
	if count != 12 {
		t.Fatalf("seed row count = %d, want exactly 12", count)
	}
	keyRows, err := db.QueryContext(ctx, `SELECT key FROM public.market_template ORDER BY key`)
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
	wantKeys := "consumer-basic,consumer-premium,consumer-pro,free,guardian-family,guardian-solo,org-scale,org-starter,org-team,provider-basic,provider-premium,provider-pro"
	if got := strings.Join(keys, ","); got != wantKeys {
		t.Fatalf("seed keys = %q, want byte-equal (sorted) %q", got, wantKeys)
	}
	var allPlan bool
	if err := db.QueryRowContext(ctx, `SELECT bool_and(type = 'plan') FROM public.market_template`).Scan(&allPlan); err != nil {
		t.Fatalf("bool_and(type='plan'): %v", err)
	}
	if !allPlan {
		t.Fatal("seed carries a type<>'plan' row — addon rows are never seeded")
	}
	var allFalse bool
	if err := db.QueryRowContext(ctx, `SELECT bool_and(price_present = false) FROM public.market_template`).Scan(&allFalse); err != nil {
		t.Fatalf("bool_and(price_present = false): %v", err)
	}
	if !allFalse {
		t.Fatal("seed minted a price_present=true row — the flip is provisioner-only and never seeded")
	}

	// Idempotence: re-apply up.sql — the count stays exactly twelve.
	if _, err := db.ExecContext(ctx, upSQL); err != nil {
		t.Fatalf("re-apply 000052 up migration (idempotence): %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.market_template`).Scan(&count); err != nil {
		t.Fatalf("count seed rows after idempotent re-apply: %v", err)
	}
	if count != 12 {
		t.Fatalf("seed row count after idempotent re-apply = %d, want exactly 12", count)
	}

	// Fail-closed on the real path: plant an amount-class cell; the gate
	// must REJECT it and name the offender. Then drop it again.
	if _, err := db.ExecContext(ctx, `ALTER TABLE public.market_template ADD COLUMN unit_amount integer`); err != nil {
		t.Fatalf("plant fixture unit_amount: %v", err)
	}
	planted := marketCatalogueTableColumns(t, ctx, db, "public", "market_template")
	violations := marketAmountClassViolations(planted)
	if len(violations) != 1 || violations[0] != "unit_amount" {
		t.Fatalf("value-free gate violations after planting unit_amount = %v, want exactly [unit_amount]", violations)
	}
	if _, err := db.ExecContext(ctx, `ALTER TABLE public.market_template DROP COLUMN unit_amount`); err != nil {
		t.Fatalf("remove planted fixture: %v", err)
	}
	wantTemplate := "key,type,persona,lifecycle,price_present"
	if cols := marketCatalogueTableColumns(t, ctx, db, "public", "market_template"); strings.Join(cols, ",") != wantTemplate {
		t.Fatalf("public.market_template columns after fixture drop = %v, want the pinned shape %q", cols, wantTemplate)
	}

	// Rollback: 000053 down drops the three cells; 000052 down drops the
	// four objects; a full down+up round trip reseeds exactly twelve.
	for _, obj := range []string{"tenant_template.mint_dedup_ledger", "tenant_template.price_changes", "public.mint_outbox", "public.market_template"} {
		var reg *string
		if err := db.QueryRowContext(ctx, `SELECT to_regclass($1)::text`, obj).Scan(&reg); err != nil {
			t.Fatalf("to_regclass(%s): %v", obj, err)
		}
		if reg == nil {
			t.Fatalf("%s missing after up migration", obj)
		}
	}
	if _, err := db.ExecContext(ctx, extDownSQL); err != nil {
		t.Fatalf("apply 000053 down migration: %v", err)
	}
	extCols := marketCatalogueTableColumns(t, ctx, db, "tenant_template", "price_changes")
	if strings.Join(extCols, ",") != "id,snapshot_id,rung_key,verdict,policy_version,created_at" {
		t.Fatalf("tenant_template.price_changes columns after 000053 down = %v, want the pre-000053 six-cell shape", extCols)
	}
	if _, err := db.ExecContext(ctx, extUpSQL); err != nil {
		t.Fatalf("re-apply 000053 up migration: %v", err)
	}
	if _, err := db.ExecContext(ctx, downSQL); err != nil {
		t.Fatalf("apply 000052 down migration: %v", err)
	}
	for _, obj := range []string{"tenant_template.mint_dedup_ledger", "tenant_template.price_changes", "public.mint_outbox", "public.market_template"} {
		var reg *string
		if err := db.QueryRowContext(ctx, `SELECT to_regclass($1)::text`, obj).Scan(&reg); err != nil {
			t.Fatalf("to_regclass(%s) after down: %v", obj, err)
		}
		if reg != nil {
			t.Fatalf("%s still exists after down migration", obj)
		}
	}
	if _, err := db.ExecContext(ctx, upSQL); err != nil {
		t.Fatalf("re-apply 000052 up migration after down: %v", err)
	}
	if _, err := db.ExecContext(ctx, extUpSQL); err != nil {
		t.Fatalf("re-apply 000053 up migration after down+up: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM public.market_template`).Scan(&count); err != nil {
		t.Fatalf("count seed rows after down+up round trip: %v", err)
	}
	if count != 12 {
		t.Fatalf("seed row count after down+up round trip = %d, want exactly 12", count)
	}
}
