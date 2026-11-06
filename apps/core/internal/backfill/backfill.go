// Package backfill implements the tenant-schema backfill loop behind
// `admin tenant backfill-columns` (TKT-262a).
//
// Both operator entry points — the admin CLI and the core dev boot
// auto-backfill — converge tenant schemas through the models
// passes (models.EnsureTenantMissingTables for absent tables,
// models.EnsureTenantColumns for missing columns, with the
// models probes for dry-run; TKT-262b). This package
// is only the loop around those calls: slug resolution, the --all
// listing from public.tenants, per-slug output lines, and the
// exit-code mapping. It contains no table/column logic of its
// own — no table/column rendering, no catalog diff,
// no column-catalog reader.
package backfill

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/csprng/core/internal/models"
	"github.com/uptrace/bun"
)

// ErrUsage marks a usage error: neither or both of --slug/--all, or
// an invalid/unresolvable slug. The CLI maps it to exit code 2;
// every other error maps to exit code 1.
var ErrUsage = errors.New("backfill: usage error")

// Options are the parsed flags for one backfill run. Slug addresses
// one tenant; All sweeps every slug in public.tenants. DryRun probes
// and prints without writing.
type Options struct {
	Slug   string
	All    bool
	DryRun bool
}

// Summary counts one run. Dry-runs report Converged=0 (nothing was
// applied); apply runs report NeedsConvergence=0. A dry-run
// missing-schema tenant counts toward NeedsConvergence: it is a
// determinate state that needs work, not a probe failure.
type Summary struct {
	Tenants          int
	AlreadyConverged int
	Converged        int
	NeedsConvergence int
	Failed           int
}

// String renders the summary line exactly as printed at end of run.
func (s Summary) String() string {
	return fmt.Sprintf("backfill done: tenants=%d already-converged=%d converged=%d needs-convergence=%d failed=%d",
		s.Tenants, s.AlreadyConverged, s.Converged, s.NeedsConvergence, s.Failed)
}

// Validate checks the flag combination before any I/O: exactly one
// of Slug/All, and a slug must be a well-formed tenant identifier.
func Validate(opts Options) error {
	if opts.Slug != "" && opts.All {
		return fmt.Errorf("%w: --slug and --all are mutually exclusive", ErrUsage)
	}
	if opts.Slug == "" && !opts.All {
		return fmt.Errorf("%w: one of --slug or --all is required", ErrUsage)
	}
	if opts.Slug != "" {
		if _, err := models.SchemaName(opts.Slug); err != nil {
			return fmt.Errorf("%w: invalid slug %q: %v", ErrUsage, opts.Slug, err)
		}
	}
	return nil
}

// Run executes the backfill loop over the addressed slugs, printing
// one result line per slug plus the summary line. Single-slug mode
// returns its failure immediately; --all mode continues past a
// failing tenant and returns a non-nil error if any tenant failed.
// It returns the summary and the run error (usage errors wrap
// ErrUsage; a --all run with failures returns a plain error).
func Run(ctx context.Context, db *bun.DB, opts Options, out io.Writer) (Summary, error) {
	if out == nil {
		out = io.Discard
	}
	if err := Validate(opts); err != nil {
		return Summary{}, err
	}
	slugs, err := resolveSlugs(ctx, db, opts)
	if err != nil {
		return Summary{}, err
	}
	return runSlugs(ctx, db, slugs, opts.All, opts.DryRun, out)
}

// runSlugs executes the per-slug loop over an explicit slug list:
// one result line per slug plus the summary line. Single-slug mode
// (all=false) returns the first failure immediately; fleet mode
// continues past failures and returns a non-nil error if any slug
// failed. Run resolves slugs then delegates here, so tests can
// drive the loop over a scoped list without sweeping the venue.
func runSlugs(ctx context.Context, db *bun.DB, slugs []string, all, dryRun bool, out io.Writer) (Summary, error) {
	var sum Summary
	sum.Tenants = len(slugs)
	for _, slug := range slugs {
		if err := processSlug(ctx, db, slug, dryRun, out, &sum); err != nil {
			// processSlug already printed the failed line and
			// counted it. Single-slug mode stops here; fleet
			// mode continues through the rest.
			if !all {
				fmt.Fprintln(out, sum.String())
				return sum, err
			}
		}
	}
	fmt.Fprintln(out, sum.String())
	if sum.Failed > 0 {
		return sum, fmt.Errorf("backfill: %d of %d tenant(s) failed", sum.Failed, sum.Tenants)
	}
	return sum, nil
}

// resolveSlugs returns the ordered slug list: the single addressed
// slug (resolved against public.tenants first) or every slug in
// public.tenants ordered by slug.
func resolveSlugs(ctx context.Context, db *bun.DB, opts Options) ([]string, error) {
	if opts.All {
		var tenants []models.Tenant
		if err := db.NewSelect().Model(&tenants).Order("slug").Scan(ctx); err != nil {
			return nil, fmt.Errorf("backfill: list tenants: %w", err)
		}
		slugs := make([]string, 0, len(tenants))
		for _, t := range tenants {
			slugs = append(slugs, t.Slug)
		}
		return slugs, nil
	}
	var tenant models.Tenant
	if err := db.NewSelect().Model(&tenant).Where("slug = ?", opts.Slug).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: tenant with slug %q not found", ErrUsage, opts.Slug)
		}
		return nil, fmt.Errorf("backfill: resolve tenant %q: %w", opts.Slug, err)
	}
	return []string{tenant.Slug}, nil
}

// processSlug runs one tenant through the models pass. It returns
// the processing error (already printed and counted) so the caller
// can stop (single-slug) or continue (--all).
func processSlug(ctx context.Context, db *bun.DB, slug string, dryRun bool, out io.Writer, sum *Summary) error {
	schema, err := models.SchemaName(slug)
	if err != nil {
		// Slugs from public.tenants were written by the
		// provisioner, so this is unreachable in practice;
		// fail loud rather than guess a schema name.
		fmt.Fprintf(out, "slug=%s result=failed err=%v\n", slug, err)
		sum.Failed++
		return err
	}
	if dryRun {
		return probeSlug(ctx, db, slug, schema, out, sum)
	}
	return applySlug(ctx, db, slug, schema, out, sum)
}

// probeSlug prints the dry-run verdict for one slug: probe the
// models passes (write nothing) and report needs-convergence,
// converged, or missing-schema. Needs-convergence covers BOTH
// drift shapes (TKT-262b): missing TenantModels() tables
// (named in the line, sorted) and missing model columns on
// present tables — a tenant with only missing tables reports
// needs-convergence here, never converged.
func probeSlug(ctx context.Context, db *bun.DB, slug, schema string, out io.Writer, sum *Summary) error {
	exists, err := schemaExists(ctx, db, schema)
	if err != nil {
		fmt.Fprintf(out, "slug=%s result=failed err=%v\n", slug, err)
		sum.Failed++
		return err
	}
	if !exists {
		fmt.Fprintf(out, "slug=%s result=missing-schema\n", slug)
		sum.NeedsConvergence++
		return nil
	}
	missingTables, err := models.TenantMissingTables(ctx, db, schema)
	if err != nil {
		fmt.Fprintf(out, "slug=%s result=failed err=%v\n", slug, err)
		sum.Failed++
		return err
	}
	needsColumns, err := models.TenantSchemaNeedsColumnConvergence(ctx, db, schema)
	if err != nil {
		fmt.Fprintf(out, "slug=%s result=failed err=%v\n", slug, err)
		sum.Failed++
		return err
	}
	if len(missingTables) > 0 || needsColumns {
		if len(missingTables) > 0 {
			fmt.Fprintf(out, "slug=%s result=needs-convergence missing-tables=%s\n", slug, strings.Join(missingTables, ","))
		} else {
			fmt.Fprintf(out, "slug=%s result=needs-convergence\n", slug)
		}
		sum.NeedsConvergence++
		return nil
	}
	fmt.Fprintf(out, "slug=%s result=converged\n", slug)
	sum.AlreadyConverged++
	return nil
}

// applySlug converges one slug through the two models passes,
// composed (TKT-262b): EnsureTenantMissingTables first (creates
// absent TenantModels() tables + registries), then
// EnsureTenantColumns (adds missing columns to present tables).
// The probes run first only to count already-converged versus
// newly-converged; the passes are the only writers. A missing
// schema is checked first: an apply against it reports failed
// via the table pass's schema-naming error, never converged.
func applySlug(ctx context.Context, db *bun.DB, slug, schema string, out io.Writer, sum *Summary) error {
	exists, err := schemaExists(ctx, db, schema)
	if err != nil {
		fmt.Fprintf(out, "slug=%s result=failed err=%v\n", slug, err)
		sum.Failed++
		return err
	}
	if !exists {
		// Let the models pass produce the error so the failure
		// line carries the real cause, not a paraphrase.
		applyErr := models.EnsureTenantMissingTables(ctx, db, slug)
		if applyErr == nil {
			applyErr = fmt.Errorf("backfill: schema %q missing", schema)
		}
		fmt.Fprintf(out, "slug=%s result=failed err=%v\n", slug, applyErr)
		sum.Failed++
		return applyErr
	}
	missingTables, err := models.TenantMissingTables(ctx, db, schema)
	if err != nil {
		fmt.Fprintf(out, "slug=%s result=failed err=%v\n", slug, err)
		sum.Failed++
		return err
	}
	needsColumns, err := models.TenantSchemaNeedsColumnConvergence(ctx, db, schema)
	if err != nil {
		fmt.Fprintf(out, "slug=%s result=failed err=%v\n", slug, err)
		sum.Failed++
		return err
	}
	if len(missingTables) == 0 && !needsColumns {
		fmt.Fprintf(out, "slug=%s result=converged\n", slug)
		sum.AlreadyConverged++
		return nil
	}
	if err := models.EnsureTenantMissingTables(ctx, db, slug); err != nil {
		fmt.Fprintf(out, "slug=%s result=failed err=%v\n", slug, err)
		sum.Failed++
		return err
	}
	if err := models.EnsureTenantColumns(ctx, db, slug); err != nil {
		fmt.Fprintf(out, "slug=%s result=failed err=%v\n", slug, err)
		sum.Failed++
		return err
	}
	fmt.Fprintf(out, "slug=%s result=converged\n", slug)
	sum.Converged++
	return nil
}

// schemaExists reports whether schema is present in the database.
// Only presence is probed here; column drift belongs to the models
// probe, which is why this reads information_schema.schemata and
// never the column catalog.
func schemaExists(ctx context.Context, db *bun.DB, schema string) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM information_schema.schemata WHERE schema_name = ?`, schema).Scan(&n); err != nil {
		return false, fmt.Errorf("backfill: probe schema %q: %w", schema, err)
	}
	return n > 0, nil
}
