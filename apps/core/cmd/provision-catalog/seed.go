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
// Flag set (pinned): EMPTY by rule except the operator-only
// `--force` (AC10), gated to flag + env phrase
// CSPRNG_CATALOG_SEED_FORCE_CONFIRM=YES_RESEED. There is no
// --release-mode in any pflag spelling on this command, no
// --catalog-source, no --skip; positional args are refused by
// cobra.NoArgs; any other flag is a parse-time usage refusal.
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
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/csprng/core/internal/catalogprovision"
)

func newSeedCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "seed",
		Short: "Additive idempotent backstop insert of the four pinned plan rows",
		Long: `Explicit operator/deploy-invoked step: INSERT exactly the four
closed-enum keys (pro, scale, enterprise-monthly, enterprise-annual)
into public.plans as status='active', price_present=false, retired_at
NULL — ON CONFLICT (plan_key) DO NOTHING. All postures; DB-only; byte-
equal to the 000050 migration seed; grants nothing, authorises nothing.

Never inferred, never auto-chained, never part of provision. Additive
and idempotent: a re-run is a no-op (RowsAffected=0 ⇒ seed_noop); never
a fifth key; never an update of an existing row; never a flip of
price_present; never DDL; never Stripe or custody of any class.

--force (operator-only, destructive): revive the retired rows of
exactly the four pinned keys to seed-defaults. Requires BOTH argv
--force and CSPRNG_CATALOG_SEED_FORCE_CONFIRM=YES_RESEED; otherwise the
command refuses by class seed_force before any statement, zero writes.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			force, _ := cmd.Flags().GetBool("force")
			confirmed := os.Getenv(catalogprovision.SeedForceConfirmEnv) == catalogprovision.SeedForceConfirmPhrase

			store := catalogprovision.NewPostgresStore(os.Getenv("DATABASE_URL"))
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
