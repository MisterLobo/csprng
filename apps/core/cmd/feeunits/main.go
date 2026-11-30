// feeunits is the Go-first data-transform step of the ADR-012f booking-fee
// revision. It runs around the generated schema migration:
//
//	feeunits transform                 # numeric(11,2) -> staging BIGINT (validate all, fail-closed)
//	<generated 000063 DDL applies: numeric -> bigint>
//	feeunits promote                   # staging -> fee_value (BIGINT), then drop staging
//	feeunits inverse                   # after generated down DDL: divide by 100, restore 2dp
//
// DATABASE_URL is REQUIRED (no implicit dev-cluster default): this is a
// money-path write, so an operator must name the venue. Every failure exits
// non-zero so an orchestrating deploy stops.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/csprng/core/internal/feeunits"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "feeunits: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	flags := flag.NewFlagSet("feeunits", flag.ContinueOnError)
	table := flags.String("table", "public.tenants", "qualified source/target table")
	if err := flags.Parse(os.Args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("usage: feeunits [-table NAME] transform|promote|inverse|rollback-staging")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required (no implicit default on a money path)")
	}
	ctx := context.Background()
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer sqldb.Close()
	if err := sqldb.PingContext(ctx); err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	source, err := feeunits.NewBunStore(db, *table)
	if err != nil {
		return err
	}
	stage, err := feeunits.NewStagingStore(db)
	if err != nil {
		return err
	}

	switch flags.Arg(0) {
	case "transform":
		if err := feeunits.CreateStaging(ctx, db); err != nil {
			return err
		}
		n, err := feeunits.Transform(ctx, source, stage)
		if err != nil {
			_ = feeunits.DropStaging(ctx, db)
			return err
		}
		fmt.Printf("feeunits: staged %d row(s) to integer minor units\n", n)
	case "promote":
		n, err := feeunits.Promote(ctx, stage, source)
		if err != nil {
			return err
		}
		if err := feeunits.DropStaging(ctx, db); err != nil {
			return err
		}
		fmt.Printf("feeunits: promoted %d row(s) into BIGINT fee_value\n", n)
	case "inverse":
		n, err := feeunits.Inverse(ctx, source, source)
		if err != nil {
			return err
		}
		fmt.Printf("feeunits: inverted %d row(s) to two-decimal fee_value\n", n)
	case "rollback-staging":
		if err := feeunits.DropStaging(ctx, db); err != nil {
			return err
		}
		fmt.Println("feeunits: staging carrier dropped")
	default:
		return fmt.Errorf("unknown direction %q (want transform|promote|inverse|rollback-staging)", flags.Arg(0))
	}
	return nil
}
