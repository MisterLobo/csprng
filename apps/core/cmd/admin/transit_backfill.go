// admin transit-backfill — operator one-shot sweep that installs the
// `market`-purpose per-purpose Transit keys (`<slug>-market` and its
// wrap-only RSA sibling `<slug>-market-pub`) for every existing active
// tenant (or exactly one with --slug), through the existing
// EnsurePerPurposeKeys ergonomic. Never a migration side
// effect, never wired into any boot path, never a sweep-on-every-start.
//
// The handler here is thin by design (flag parsing, hermetic
// validation, dial, exit codes, output lines) — the sweep itself lives
// in internal/backfill/market_transit.go and the ledger write
// (single-slot compare-and-skip upsert) rides
// internal/backfill.UpsertTransitVerdict. No Transit error text, no
// database error text, and no hostnames ever reach the output —
// refusals render as the closed `refused` class token only.
//
// Flags (exactly these; nothing else grows):
//
//	--dry-run     probe and print the expected verdict per tenant;
//	              zero Transit writes, zero pg writes
//	--slug=<slug> target exactly one tenant (combine with --dry-run to
//	              probe only it)
//
// Exit codes: 0 = complete (refused == 0); 1 = any refused, or a
// runtime failure; 2 = usage error (invalid slug, or --slug naming a
// tenant that does not exist in public.tenants).
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/backfill"
	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/openbao"
)

// transitBackfillCaller is the actor label the sweep carries in its
// error context — mask-safe, fixed, never a user or host value.
const transitBackfillCaller = "transit-backfill"

// errTransitBackfillSlugNotFound marks the usage-class failure: the
// addressed --slug resolves to no public.tenants row.
var errTransitBackfillSlugNotFound = errors.New("transit-backfill: tenant not found")

// newTransitBackfillCmd builds the root-level `admin transit-backfill`
// command.
func newTransitBackfillCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "transit-backfill",
		Short: "Ensure the <slug>-market and <slug>-market-pub Transit purpose keys for existing tenants",
		Long: `Ensure the <slug>-market and <slug>-market-pub Transit purpose keys for existing tenants.

One-shot operator sweep for the per-purpose KEK hierarchy (ADR-026):
the market purpose keys (<slug>-market, type aes256-gcm96 derived; and
<slug>-market-pub, type rsa-2048 non-derived — both as created by the
existing EnsurePerPurposeKeys ergonomic) are created inside each
tenant's TRK mount when absent, and one verdict row per tenant is
single-slot upserted into public.market_transit_verdicts (compare-and-
skip: an unchanged repeat sweep writes nothing; a state transition —
backfilled observing provisioned — flips status and refreshes
checked_at). Refusals persist only the closed transit_unreachable
class token; no audit row of any class is emitted.

Three forms, nothing else:

  admin transit-backfill                  Sweep every active tenant in public.tenants
  admin transit-backfill --dry-run        Probe and print the expected verdict per tenant;
                                          zero Transit writes, zero pg writes
  admin transit-backfill --slug=<slug>    Target exactly one tenant (respects --dry-run)

Per-tenant line: tenant=<slug> expected=provisioned|backfilled|refused
(dry-run) or tenant=<slug> result=provisioned|backfilled|refused
(live). Live mode then prints one summary line:
tenants_checked=N provisioned=N backfilled=N refused=N
Output is mask-safe: refusals carry the refused class token only.

Exit codes: 0 = complete (refused == 0); 1 = any refused, or runtime
failure; 2 = usage error.

Examples:
  admin transit-backfill --dry-run
  admin transit-backfill --slug=acme
  admin transit-backfill`,
		Run: runAdminTransitBackfill,
	}
	cmd.Flags().Bool("dry-run", false, "Probe and print the expected verdict per tenant without writing anything")
	cmd.Flags().String("slug", "", "Target exactly one tenant slug (combine with --dry-run)")
	return cmd
}

func runAdminTransitBackfill(cmd *cobra.Command, _ []string) {
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	slug, _ := cmd.Flags().GetString("slug")
	slug = strings.TrimSpace(slug)

	// Hermetic validation first: slug shape before any I/O.
	if slug != "" {
		if _, err := models.SchemaName(slug); err != nil {
			fmt.Fprintf(os.Stderr, "transit-backfill: invalid slug %q\n", slug)
			transitBackfillExit(2)
		}
	}

	ctx := context.Background()
	cfg := config.LoadConfig()
	db, err := openBackfillDB(ctx, cfg.DatabaseURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "transit-backfill: database unavailable\n")
		transitBackfillExit(1)
	}
	defer func() { _ = db.Close() }()

	transitClient, err := newTransitBackfillTransitClient()
	if err != nil {
		// Mask-safe: no construction error text (it can carry the
		// address); the operator sees only that the client refused.
		fmt.Fprintf(os.Stderr, "transit-backfill: transit client unavailable\n")
		transitBackfillExit(1)
	}

	tenants, err := resolveTransitBackfillTenants(ctx, db, slug)
	if errors.Is(err, errTransitBackfillSlugNotFound) {
		fmt.Fprintf(os.Stderr, "transit-backfill: tenant with slug %q not found\n", slug)
		transitBackfillExit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "transit-backfill: tenant enumeration failed\n")
		transitBackfillExit(1)
	}

	var tenantsChecked, provisioned, backfilled, refused int
	for _, t := range tenants {
		tenantsChecked++
		if dryRun {
			expected := "refused"
			if present, probeErr := backfill.ProbeMarketKEK(ctx, t.Slug, transitClient); probeErr == nil {
				if present {
					expected = "provisioned"
				} else {
					expected = "backfilled"
				}
			}
			fmt.Printf("tenant=%s expected=%s\n", t.Slug, expected)
			switch expected {
			case "provisioned":
				provisioned++
			case "backfilled":
				backfilled++
			default:
				refused++
			}
			continue
		}
		pro, sweepErr := backfill.EnsureMarketKEK(ctx, t.Slug, transitClient, transitBackfillCaller)
		status, detail := backfill.VerdictStatusForSweep(pro, sweepErr)
		if _, upsertErr := backfill.UpsertTransitVerdict(ctx, db, backfill.TransitVerdict{
			TenantID:    t.ID,
			MountSlug:   t.Slug,
			Status:      status,
			DetailJSONB: detail,
		}); upsertErr != nil {
			// Abort the sweep: the run cannot honor its one-row-per-
			// tenant ledger contract. Mask-safe line only; no raw
			// database error text.
			fmt.Fprintf(os.Stderr, "transit-backfill: ledger write failed for tenant=%s\n", t.Slug)
			transitBackfillExit(1)
		}
		fmt.Printf("tenant=%s result=%s\n", t.Slug, status)
		switch status {
		case "provisioned":
			provisioned++
		case "backfilled":
			backfilled++
		default:
			refused++
		}
	}

	if dryRun {
		if refused > 0 {
			transitBackfillExit(1)
		}
		transitBackfillExit(0)
	}
	fmt.Printf("tenants_checked=%d provisioned=%d backfilled=%d refused=%d\n",
		tenantsChecked, provisioned, backfilled, refused)
	if refused > 0 {
		transitBackfillExit(1)
	}
	transitBackfillExit(0)
}

// resolveTransitBackfillTenants lists the sweep's targets: exactly the
// addressed slug, or every status='active' row in public.tenants
// (ordered by slug) — the same source the `admin tenant backfill-columns`
// verb enumerates. An explicit --slug is operator intent and is not
// narrowed by status.
func resolveTransitBackfillTenants(ctx context.Context, db *bun.DB, slug string) ([]models.Tenant, error) {
	var tenants []models.Tenant
	q := db.NewSelect().Model(&tenants).Order("slug")
	if slug != "" {
		q = q.Where("slug = ?", slug)
		if err := q.Scan(ctx); err != nil {
			return nil, fmt.Errorf("transit-backfill: resolve tenant: %w", err)
		}
		if len(tenants) == 0 {
			return nil, errTransitBackfillSlugNotFound
		}
		return tenants, nil
	}
	q = q.Where("status = ?", "active")
	if err := q.Scan(ctx); err != nil {
		return nil, fmt.Errorf("transit-backfill: list tenants: %w", err)
	}
	return tenants, nil
}

// newTransitBackfillTransitClient builds the Transit client from the
// standard OpenBao env (same posture as the B1 admin paths). Construction
// failure is a hard error: this is a one-shot operator sweep and a
// half-built client is never usable. Package-level var (the house
// sendConnectDB/sendNewMailer seam idiom) so hermetic tests can inject a
// fake MarketKEKClient; the production value is unchanged. The seam
// returns the interface the sweep consumes, never a concrete client.
var newTransitBackfillTransitClient = func() (backfill.MarketKEKClient, error) {
	cfg := openbao.TransitClientConfig{
		Addr:       strings.TrimSpace(config.GetEnv("OPENBAO_ADDR", "")),
		Token:      strings.TrimSpace(config.GetEnv("OPENBAO_TOKEN", "")),
		CACertPath: strings.TrimSpace(config.GetEnv("OPENBAO_CACERT", "")),
		Timeout:    10 * time.Second,
	}
	return openbao.NewTransitClient(cfg)
}

// transitBackfillExit is the exit seam for the verb's terminal exit-code
// paths (the house constructor-var idiom applied to os.Exit). Production
// never rebinds it; tests rebind it to a panicking sentinel so the
// handler's exit codes can be pinned in-process.
var transitBackfillExit = os.Exit
