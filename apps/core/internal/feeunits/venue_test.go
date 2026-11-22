package feeunits

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// TestVenueTransform is OPT-IN: it needs the sanctioned scratch venue and is
// skipped unless CSPRNG_FEE_XFORM_TEST_DATABASE_URL is set. The default suite
// stays infra-free (fakeStore covers the same behaviour). It uses dedicated
// shadow tables on the venue, never public.tenants and never 5432.
func TestVenueTransform(t *testing.T) {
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
	if err := sqldb.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	const table = "_fee_xform.tenants"
	for _, q := range []string{
		`DROP SCHEMA IF EXISTS _fee_xform CASCADE`,
		`CREATE SCHEMA _fee_xform`,
		`CREATE TABLE _fee_xform.tenants (id text primary key, fee_kind text not null, fee_value numeric(11,2) not null default '0.00')`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("setup %q: %v", q, err)
		}
	}
	defer func() {
		_ = DropStaging(ctx, db)
		_, _ = db.ExecContext(ctx, `DROP SCHEMA IF EXISTS _fee_xform CASCADE`)
	}()

	source, err := NewBunStore(db, table)
	if err != nil {
		t.Fatal(err)
	}
	stage, err := NewStagingStore(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := CreateStaging(ctx, db); err != nil {
		t.Fatal(err)
	}

	// Bad fixture: a NULL row after a good one. The two-phase pass must
	// refuse the batch and leave both the source and the staging untouched.
	// The shadow column is made nullable only to plant the bad fixture; a
	// second writer outside PATCH is exactly the risk the guard exists for.
	if _, err := db.ExecContext(ctx, `ALTER TABLE _fee_xform.tenants ALTER COLUMN fee_value DROP NOT NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO _fee_xform.tenants VALUES ('good','fixed',2.50), ('bad','fixed',NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := Transform(ctx, source, stage); err == nil {
		t.Fatal("Transform accepted a NULL fixture row")
	}
	staged, err := db.NewSelect().Table(StagingTable).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if staged != 0 {
		t.Fatalf("bad-row run staged %d row(s), want 0", staged)
	}
	var raw string
	if err := db.NewSelect().Table(table).ColumnExpr("fee_value::text").Where("id = 'good'").Scan(ctx, &raw); err != nil {
		t.Fatal(err)
	}
	if raw != "2.50" {
		t.Fatalf("bad-row run changed good row to %q", raw)
	}

	// Valid fixtures including the ruled maximum: the BIGINT staging carrier
	// holds 11-digit minor values that numeric(11,2) cannot.
	if _, err := db.ExecContext(ctx, `DELETE FROM _fee_xform.tenants; INSERT INTO _fee_xform.tenants VALUES ('a','fixed',2.50), ('b','fixed',999999999.99), ('c','percent',12.50)`); err != nil {
		t.Fatal(err)
	}
	n, err := Transform(ctx, source, stage)
	if err != nil || n != 3 {
		t.Fatalf("Transform = %d, %v; want 3, nil", n, err)
	}
	for id, want := range map[string]int64{"a": 250, "b": 99999999999, "c": 1250} {
		var got int64
		if err := db.NewSelect().Table(StagingTable).ColumnExpr("fee_value").Where("id = ?", id).Scan(ctx, &got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("staged row %s = %d, want %d", id, got, want)
		}
	}

	// Generated schema DDL (the exact CreateSQLMigrations emission) turns the
	// source column into BIGINT; Promote copies the exact staged values in.
	if _, err := db.ExecContext(ctx, `ALTER TABLE _fee_xform.tenants ALTER COLUMN fee_value SET DATA TYPE bigint, ALTER COLUMN fee_value SET DEFAULT 0`); err != nil {
		t.Fatal(err)
	}
	n, err = Promote(ctx, stage, source)
	if err != nil || n != 3 {
		t.Fatalf("Promote = %d, %v; want 3, nil", n, err)
	}
	for id, want := range map[string]int64{"a": 250, "b": 99999999999, "c": 1250} {
		var got int64
		if err := db.NewSelect().Table(table).ColumnExpr("fee_value").Where("id = ?", id).Scan(ctx, &got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("promoted row %s = %d, want %d", id, got, want)
		}
	}

	// Generated down DDL restores a numeric column; the Go inverse divides.
	if _, err := db.ExecContext(ctx, `ALTER TABLE _fee_xform.tenants ALTER COLUMN fee_value SET DATA TYPE numeric, ALTER COLUMN fee_value SET DEFAULT 0.00`); err != nil {
		t.Fatal(err)
	}
	n, err = Inverse(ctx, source, source)
	if err != nil || n != 3 {
		t.Fatalf("Inverse = %d, %v; want 3, nil", n, err)
	}
	for id, want := range map[string]string{"a": "2.50", "b": "999999999.99", "c": "12.50"} {
		var got string
		if err := db.NewSelect().Table(table).ColumnExpr("fee_value::text").Where("id = ?", id).Scan(ctx, &got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("inverted row %s = %q, want %q", id, got, want)
		}
	}
}
