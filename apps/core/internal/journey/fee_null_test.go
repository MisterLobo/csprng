package journey

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/csprng/core/internal/feetypes"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// TestFeeDefaultsInMemory pins the no-fee defaults WITHOUT infrastructure:
// a fresh/legacy zero-value Tenant projects the closed-set defaults and the
// integer zero, and orDefault maps a NULL-scanned empty cell to its default.
func TestFeeDefaultsInMemory(t *testing.T) {
	var fresh Tenant
	d := fresh.Detail()
	if d.FeeApplication != defaultFeeApplication || d.FeeKind != defaultFeeKind || d.FeeValue != 0 {
		t.Fatalf("fresh tenant detail = %q/%q/%d, want %q/%q/0",
			d.FeeApplication, d.FeeKind, d.FeeValue, defaultFeeApplication, defaultFeeKind)
	}
	if orDefault("", defaultFeeApplication) != defaultFeeApplication || orDefault("", defaultFeeKind) != defaultFeeKind {
		t.Fatal("orDefault did not map an empty (NULL-scanned) cell to its default")
	}
}

// nullScanRow mirrors the canonical model's typed fee tag set (public.go).
type nullScanRow struct {
	FeeApplication feetypes.FeeApplication `bun:"fee_application,type:text"`
	FeeKind        feetypes.FeeKind        `bun:"fee_kind,type:text"`
	FeeValue       int64                   `bun:"fee_value,nullzero,type:bigint"`
}

// embeddedRow exercises the canonical embed tag end-to-end through Bun.
type embeddedRow struct {
	bun.BaseModel `bun:"table:_embedcells.tenants"`
	Fee           feetypes.FeeConfig `bun:"embed:fee_"`
}

// TestFeeConfigEmbedScan is OPT-IN (needs the scratch venue). It proves the
// embedded struct flattens to the SAME three columns and scans both NULL and
// non-NULL rows into the typed carriers.
func TestFeeConfigEmbedScan(t *testing.T) {
	dsn := os.Getenv("CSPRNG_FEE_XFORM_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CSPRNG_FEE_XFORM_TEST_DATABASE_URL not set (infra-free default)")
	}
	ctx := context.Background()
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	for _, q := range []string{
		`DROP SCHEMA IF EXISTS _embedcells CASCADE`,
		`CREATE SCHEMA _embedcells`,
		`CREATE TABLE _embedcells.tenants (id text primary key, fee_application text, fee_kind text, fee_value bigint)`,
		`INSERT INTO _embedcells.tenants VALUES ('a', NULL, NULL, NULL), ('b', 'commission', 'fixed', 250)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("setup %q: %v", q, err)
		}
	}
	defer func() { _, _ = db.ExecContext(ctx, `DROP SCHEMA IF EXISTS _embedcells CASCADE`) }()

	var rows []embeddedRow
	if err := db.NewSelect().Model(&rows).Scan(ctx); err != nil {
		t.Fatalf("scan via embed: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("embed scan returned %d rows, want 2", len(rows))
	}
	a := rows[0] // id='a': all three cells NULL
	if a.Fee.Application != "" || a.Fee.Kind != "" || a.Fee.Value != 0 {
		t.Fatalf("embed NULL scan = %q/%q/%d, want empty/empty/0", a.Fee.Application, a.Fee.Kind, a.Fee.Value)
	}
	b := rows[1] // id='b': typed non-NULL values
	if b.Fee.Application != feetypes.FeeApplicationCommission ||
		b.Fee.Kind != feetypes.FeeKindFixed || b.Fee.Value != 250 {
		t.Fatalf("embed typed scan = %q/%q/%d, want commission/fixed/250", b.Fee.Application, b.Fee.Kind, b.Fee.Value)
	}
}

// TestFeeNullCellsScan is OPT-IN (needs the scratch venue). It plants a row
// with SQL NULL in all three fee cells and proves Bun scans NULL -> "" for
// the TEXT fields (so orDefault supplies the closed-set defaults) and NULL
// -> 0 for the nullzero BIGINT (so zero remains the effective default).
func TestFeeNullCellsScan(t *testing.T) {
	dsn := os.Getenv("CSPRNG_FEE_XFORM_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CSPRNG_FEE_XFORM_TEST_DATABASE_URL not set (infra-free default)")
	}
	ctx := context.Background()
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	for _, q := range []string{
		`DROP SCHEMA IF EXISTS _nullcells CASCADE`,
		`CREATE SCHEMA _nullcells`,
		`CREATE TABLE _nullcells.tenants (id text primary key, fee_application text, fee_kind text, fee_value bigint)`,
		`INSERT INTO _nullcells.tenants VALUES ('a', NULL, NULL, NULL), ('b', 'commission', 'fixed', 250)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("setup %q: %v", q, err)
		}
	}
	defer func() { _, _ = db.ExecContext(ctx, `DROP SCHEMA IF EXISTS _nullcells CASCADE`) }()

	var row nullScanRow
	if err := db.NewSelect().Table("_nullcells.tenants").
		ColumnExpr("fee_application AS fee_application").
		ColumnExpr("fee_kind AS fee_kind").
		ColumnExpr("fee_value AS fee_value").
		Where("id = 'a'").Scan(ctx, &row); err != nil {
		t.Fatalf("scan NULL cells: %v", err)
	}
	if row.FeeApplication != "" || row.FeeKind != "" || row.FeeValue != 0 {
		t.Fatalf("NULL scan = %q/%q/%d, want empty/empty/0", row.FeeApplication, row.FeeKind, row.FeeValue)
	}
	// The service layer turns those scanned zeros into the no-fee defaults.
	got := orDefault(string(row.FeeApplication), defaultFeeApplication)
	if got != defaultFeeApplication {
		t.Fatalf("NULL fee_application via orDefault = %q, want %q", got, defaultFeeApplication)
	}
	got = orDefault(string(row.FeeKind), defaultFeeKind)
	if got != defaultFeeKind {
		t.Fatalf("NULL fee_kind via orDefault = %q, want %q", got, defaultFeeKind)
	}
	if row.FeeValue != 0 {
		t.Fatalf("NULL fee_value scanned as %d, want 0", row.FeeValue)
	}

	// A non-NULL row proves Bun scans/serializes the NAMED string types
	// (not just plain string) with the exact wire bytes.
	var typed nullScanRow
	if err := db.NewSelect().Table("_nullcells.tenants").
		ColumnExpr("fee_application AS fee_application").
		ColumnExpr("fee_kind AS fee_kind").
		ColumnExpr("fee_value AS fee_value").
		Where("id = 'b'").Scan(ctx, &typed); err != nil {
		t.Fatalf("scan typed cells: %v", err)
	}
	if typed.FeeApplication != feetypes.FeeApplicationCommission ||
		typed.FeeKind != feetypes.FeeKindFixed || typed.FeeValue != 250 {
		t.Fatalf("typed scan = %q/%q/%d, want commission/fixed/250",
			typed.FeeApplication, typed.FeeKind, typed.FeeValue)
	}
}
