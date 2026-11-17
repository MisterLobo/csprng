package main

// TKT-365g — `provision-catalog seed`: the additive, idempotent
// registry backstop, invoked explicitly ONCE per deploy (or once per
// venue), BEFORE `provision` — never inferred, never auto-chained,
// never folded into any other command, and never a rehearsal
// authorisation. DB-only: no Stripe, no custody, no Transit/OpenBao,
// no release pin, no policy artefact, no manifest carrier, no
// migration files, no DDL of any class, in ANY posture.
//
// Posture discipline (ruling 2026-11-16): the seed is posture-agnostic
// — it reads no posture input at all. Prod admission is carried by the
// unchanged binary-root prodPostureArgs pre-processor (main.go), never
// by this command's flag set; .env still never loads in prod.
//
// TKT-316n Stage A (2026-11-17): the seed's closed topology pair is
// exactly `saas|market` (ADR-041f D2 amendment, 2026-11-16 — "Template
// seed path"; anything else refuses fail-closed BEFORE any statement —
// zero writes, zero dial — and exits 2 via main's sentinel mapping).
//   - saas   : byte-untouched — the TKT-365g path verbatim (the four
//     pinned SaaS keys into public.plans).
//   - market : the TKT-316n additive backstop — exactly the twelve
//     ruled tokens (ADR-041f 2026-11-17 SUPERSESSION) into
//     public.market_template; type='plan' everywhere,
//     price_present=false forever, idempotent ON CONFLICT.
//
// Flag set (pinned): the operator-only `--force` (AC10), gated to flag + env phrase
// CSPRNG_CATALOG_SEED_FORCE_CONFIRM=YES_RESEED, plus `--topology`
// (saas|market, default saas — the pre-TKT-316n invocation shape, byte
// identical in behavior). There is no --release-mode in any pflag
// spelling on this command, no --catalog-source, no --skip;
// positional args are refused by cobra.NoArgs; any other flag is a
// parse-time usage refusal.
//
// The destructive path (AC10): `--force` with the phrase revives
// exactly the retired rows of the four pinned keys to seed-defaults
// (status='active', retired_at=NULL, price_present=FALSE). It never
// un-sells: price_present is FORCED false; the true-flip remains
// provision's post-verify authority alone. `--force` without the
// phrase refuses by class seed_force before any statement — zero
// writes; the venue is byte-identical to its pre-state.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/csprng/core/internal/catalogprovision"
)

// errSeedTopology is the fail-closed sentinel for an out-of-pair
// --topology value (anything but exactly `saas|market`). The command
// returns it before any statement — zero writes, zero dial — and main
// maps it to exit 2. Never a store class, never a value cell.
var errSeedTopology = errors.New("seed: --topology must be exactly saas|market")

func newSeedCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "seed",
		Short: "Additive idempotent backstop insert of the pinned registry rows",
		Long: `Explicit operator/deploy-invoked step. --topology=saas|market
(default saas) selects the closed pair's carrier:

  saas    — INSERT exactly the four closed-enum keys (pro, scale,
            enterprise-monthly, enterprise-annual) into public.plans as
            status='active', price_present=false, retired_at NULL —
            ON CONFLICT (plan_key) DO NOTHING. All postures; DB-only;
            byte-equal to the 000050 migration seed; grants nothing,
            authorises nothing.

  market  — INSERT exactly the twelve ruled tokens (free;
            consumer-basic|pro|premium; provider-basic|pro|premium;
            guardian-solo|guardian-family; org-starter|org-team|org-scale)
            into public.market_template as type='plan',
            price_present=false, lifecycle='active' — ON CONFLICT
            (key) DO NOTHING. All postures; DB-only; byte-equal to the
            000052 migration seed; never a type='addon' row; never a
            price_present=true; grants nothing, authorises nothing.

Never inferred, never auto-chained, never part of provision. Additive
and idempotent: a re-run is a no-op (RowsAffected=0 ⇒ seed_noop); never
a thirteenth key / fifth key; never an update of an existing row; never
a flip of price_present; never DDL; never Stripe or custody of any
class. Any --topology value other than exactly saas|market refuses
fail-closed with exit 2 and zero writes.

--force (operator-only, destructive): revive the retired rows of
exactly the four pinned keys to seed-defaults. Requires BOTH argv
--force and CSPRNG_CATALOG_SEED_FORCE_CONFIRM=YES_RESEED; otherwise the
command refuses by class seed_force before any statement, zero writes.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			// The closed pair is validated BEFORE any store handle is
			// opened — anything else refuses fail-closed (exit 2 via
			// main's sentinel mapping), zero writes, zero dial.
			topology, _ := cmd.Flags().GetString("topology")
			if topology != "saas" && topology != "market" {
				return errSeedTopology
			}

			force, _ := cmd.Flags().GetBool("force")
			confirmed := os.Getenv(catalogprovision.SeedForceConfirmEnv) == catalogprovision.SeedForceConfirmPhrase

			store := catalogprovision.NewPostgresStore(os.Getenv("DATABASE_URL"))

			if topology == "market" {
				res, err := store.SeedMarketTemplate(ctx)
				if err != nil {
					class := catalogprovision.ClassOf(err)
					// Audit emission order pinned at dispatch:
					// market_template_absent → store_error.
					emitSeedAudit(ctx, "refused", catalogprovision.MarketSeedAuditDrift(class))
					reportClass(class)
					return errRefused
				}
				verdict := "seeded"
				if res.Inserted == 0 {
					verdict = "seed_noop" // RowsAffected=0 reported honestly, never as failure
				}
				emitSeedAudit(ctx, verdict, "")
				fmt.Printf("provision-catalog: seed complete (topology=market, rows_inserted=%d)\n", res.Inserted)
				return nil
			}

			res, err := store.SeedRegistry(ctx, force, confirmed)
			if err != nil {
				class := catalogprovision.ClassOf(err)
				// Audit emission order pinned at dispatch:
				// plans_absent → seed_force|store_error.
				emitSeedAudit(ctx, "refused", seedAuditDrift(class))
				reportClass(class)
				return errRefused
			}

			verdict := "seeded"
			if res.Inserted == 0 {
				verdict = "seed_noop" // RowsAffected=0 reported honestly, never as failure
			}
			drift := ""
			if force && confirmed {
				drift = catalogprovision.SeedForceApplied
			}
			emitSeedAudit(ctx, verdict, drift)
			fmt.Printf("provision-catalog: seed complete (rows_inserted=%d, rows_revived=%d)\n", res.Inserted, res.Revived)
			return nil
		},
	}
	cmd.Flags().Bool("force", false, "operator-only destructive revival of retired rows of the four pinned keys (requires "+catalogprovision.SeedForceConfirmEnv+"="+catalogprovision.SeedForceConfirmPhrase+")")
	cmd.Flags().String("topology", "saas", "closed pair saas|market (exactly one of the two; default saas) — anything else refuses fail-closed with exit 2 and zero writes")
	return cmd
}

// seedAuditDrift maps a refusal class to its admitted mask-only
// drift-class token. Never a third token.
func seedAuditDrift(class string) string {
	switch class {
	case catalogprovision.ClassPlansAbsent:
		return catalogprovision.ClassPlansAbsent
	case catalogprovision.ClassSeedForce:
		return catalogprovision.SeedForceRefused
	default:
		return catalogprovision.ClassStoreError
	}
}

// emitSeedAudit writes one mask-only single-line JSON object to stderr.
// plan_key_or_unresolved is "unresolved" (one summary line per run; the
// closed tuple admits a closed-enum key or unresolved — a summary can
// carry neither); drift_class is "" on the healthy default path, else
// the class token. No ids, no digests, no amounts, no PII, never a
// value-class cell. Stdout stays class/count-shaped.
func emitSeedAudit(ctx context.Context, verdict, driftClass string) {
	row := catalogprovision.MaskOnlyAuditRow{
		TenantID:            catalogprovision.AuditTenantPlatform,
		PlanKeyOrUnresolved: "unresolved",
		Verdict:             verdict,
		DriftClass:          driftClass,
		TraceID:             seedTraceID(),
		CheckedAt:           time.Now().UTC().Format(time.RFC3339),
	}
	_ = catalogprovision.StderrAuditSink{W: os.Stderr}.EmitMaskOnly(ctx, row)
}

func seedTraceID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "trace_unavailable"
	}
	return "trace_" + hex.EncodeToString(b[:])
}
