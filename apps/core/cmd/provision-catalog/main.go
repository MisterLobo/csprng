// Package main is the entry point for the deploy-time, one-shot SaaS
// catalogue provisioner (TKT-365c).
//
// This binary is the ONLY process that ever creates or verifies the
// platform SaaS Stripe artefacts: it runs pre-serve, once per deploy,
// never per replica, never at boot, never on a request path, against
// the platform ordinary Stripe account only.
//
// Deploy-stop semantics: if the provisioner refuses or fails, the
// catalogue is NOT served and the deploy fails — migration-green +
// provisioner-red means the catalogue is honestly red, never drifted
// green. A mismatch, duplicate or undecidable artefact anywhere stops
// the build and nothing is flipped.
//
// The read-only reconciler (`reconcile`) rides the same binary: it
// never writes Stripe objects, writes verdict-only rows with a TTL,
// and never auto-repairs. Repair is only by an explicit operator act
// plus a provisioner rerun.
//
// prod refuses arbitrary invocation input regardless of env vars,
// flags, or config; prod verifies sha256(input) against the
// release/tag-pinned digest (env CSPRNG_CATALOG_RELEASE_SHA256) and
// exits non-zero BEFORE any Stripe call on mismatch or absence.
//
// The public.plans reader, the manifest carrier and the presence-flip
// binding are wired at process start (TKT-365f): the composition binds
// the durable Postgres store (internal/catalogprovision.PostgresStore)
// once per run — a read-only PlansReader over public.plans exactly
// (active rows sellable, retired skipped, unknown status fail-closed),
// a ManifestStore on the landed 000051_plan_manifest carrier (PutManifest
// persists verified rows only), and a one-way, true-only PresenceWriter
// (price_present flips true ONLY via this binary's post-verify path).
// A zero-config deploy therefore refuses exactly as before — prod with
// no release pin refuses at release_pin_absent before any custody
// construction, and a bound world with an unreadable plans registry
// refuses with the engine's mapped class — never a silent pass.
// An explicit `seed` subcommand (TKT-365g) performs the DB-only, additive, idempotent registry backstop; it is invoked once per deploy before provision, never by provision itself.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/joho/godotenv"
	"github.com/spf13/cobra"

	"github.com/csprng/core/internal/catalogprovision"
	"github.com/csprng/core/internal/config"
)

const (
	exitRefused = 1

	defaultCatalogSource = "infrastructure/catalog/artefacts.json"
	releaseSHA256Env     = "CSPRNG_CATALOG_RELEASE_SHA256"

	defaultVerdictTTLHours = 6
)

func main() {
	// dev-only .env convenience (user ruling 2026-11-15): the shim loads
	// ./.env ONLY when the process is not prod-class by the strictest env
	// signal or an explicit --release-mode in argv. prod posture never
	// reads .env — its custody boundary is Transit, full stop (ADR-012e
	// custody pins, ADR-047a in cut); the loader is a dev ergonomism and
	// may never widen it. Every other signal set must refuse before
	// DetectMode sees the process env (mode.go DetectMode, unchanged).
	if !prodPostureArgs(os.Args[1:], os.Getenv("ENV"), os.Getenv("APP_ENV")) {
		_ = godotenv.Load()
	}
	root := newRootCmd()
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, errSeedTopology) {
			os.Exit(2) // out-of-pair --topology: fail-closed, zero writes; never a store class
		}
		os.Exit(exitRefused)
	}
}

// prodPostureArgs reports whether the process is prod-class by the
// strictest signal in argv or in the process env:
//   - a release-mode flag in argv, in ANY pflag bool spelling
//     (--release-mode, --release-mode=true, --release-mode=1,
//     --release-mode=t, -release-mode=TRUE, ...);
//   - ENV or APP_ENV carrying prod|production|staging (case-insensitive).
//
// argv handling is fail-closed by construction: each entry is split at
// the FIRST '=', leading runs of '-' are stripped from the name part,
// and the remaining name is lowercased and compared to "release-mode".
// The value spelling is irrelevant — including "false":
// --release-mode=false is prod-class here. Over-refusing the prod
// direction is the ruled-safe direction (prod never loads ./.env, and a
// release-posture flag is never a dev marker).
//
// The argv scan is deliberately broader than pflag parsing: pflag
// terminates flag parsing at the first '--' (arguments after it are
// positional) and only recognises the exact flag forms it defines,
// while this scan treats EVERY entry as a potential flag. That is
// intentional — the argv surface must never be narrower than the parser
// surface that sets ReleaseMode, so any spelling pflag could coerce to
// true counts as prod-class here. A false positive only means ./.env is
// not loaded, which is the fail-closed direction. '--' semantics are
// left alone: the scan does not interpret it, it simply keeps matching
// any --release-mode-shaped entry that follows.
//
// Anything else is not prod: .env may load (dev venue) — or the dev
// posture refuses at DetectMode exactly as before, unchanged.
func prodPostureArgs(args []string, env, appEnv string) bool {
	for _, a := range args {
		name := a
		if i := strings.Index(name, "="); i >= 0 {
			name = name[:i]
		}
		name = strings.ToLower(strings.TrimLeft(name, "-"))
		if name == "release-mode" {
			return true
		}
	}
	return prodToken(env) || prodToken(appEnv)
}

func prodToken(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "prod", "production", "staging":
		return true
	default:
		return false
	}
}

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "provision-catalog",
		Short: "Deploy-time one-shot SaaS catalogue provisioner",
		Long: `Deploy-time, one-shot, pre-serve provisioner for the platform SaaS
Stripe catalogue (TKT-365c).

Deploy-stop semantics: if the provisioner refuses or fails, the
catalogue is NOT served and the deploy fails. A mismatch, duplicate,
or undecidable artefact anywhere stops the build. There is no
"best effort", no "warn and serve", no partial provision: every
price_present row stays false on any failure.

Never run this per replica, at boot, or on a request path. It is a
single deploy step, wired by the deploy lane pre-serve (the wiring is
the deploy ruling's act — this binary is the step, not the pipeline).

The policy artefact (CSV/YAML/JSON acceptable to the corpus; JSON is
what this build parses) is the desired-state source. prod verifies
sha256(input) against the release/tag-pinned digest and exits non-zero
before any Stripe call on mismatch or absence. The file is
provisioner+CI+humans only — the app and boot never load it.`,
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	cmd.AddCommand(newProvisionCmd(), newReconcileCmd())
	cmd.AddCommand(newSeedCmd()) // TKT-365g: additive, separate line; the shared composition above is never edited
	return cmd
}

func modeInput(cmd *cobra.Command) catalogprovision.ModeInput {
	releaseMode, _ := cmd.Flags().GetBool("release-mode")
	return catalogprovision.ModeInput{
		Env:         os.Getenv("ENV"),
		AppEnv:      os.Getenv("APP_ENV"),
		ReleaseMode: releaseMode,
	}
}

func resolveMode(cmd *cobra.Command) (catalogprovision.ConstructionMode, error) {
	mode, err := catalogprovision.DetectMode(modeInput(cmd))
	if err != nil {
		reportClass(catalogprovision.ClassOf(err))
		return "", errRefused
	}
	return mode, nil
}

func reportClass(class string) {
	fmt.Fprintf(os.Stderr, "provision-catalog: refused (class: %s)\n", class)
}

func openStripeClient(ctx context.Context, mode catalogprovision.ConstructionMode) (*catalogprovision.StripeCatalogClient, error) {
	custody, err := catalogprovision.ConstructCustody(ctx, catalogprovision.CustodyDeps{
		Mode:        mode,
		OpenBaoAddr: config.GetEnv("OPENBAO_ADDR", "https://localhost:8200"),
	})
	if err != nil {
		return nil, err
	}
	return catalogprovision.NewStripeCatalogClient(custody.APIKey)
}

func newProvisionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "provision",
		Short: "Provision/verify the four catalogue artefacts, persist the manifest, flip price_present",
		Long: `Single pre-serve deploy step: parse the policy artefact (fail-closed,
before any Stripe call) → (prod only) verify sha256(input) against the
release/tag-pinned digest → custody construction (prod: OpenBao Transit
at secret/data/stripe/platform/api-key; dev: dev opt-in + both dev env
names) → lookup-before-create + verify-after-create for exactly four
artefacts → persist value-free manifest rows → flip price_present true
per verified key.

On any failure: exit 1, deploy stops, catalogue not served, zero
price_present rows flip. Deploy-stop semantics documented in the root
help. The public.plans reader, manifest carrier and presence flip are
wired at process start (TKT-365f) from the durable Postgres binding;
a zero-config deploy still refuses exactly as before (prod with no
release pin refuses at release_pin_absent, before any custody).`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			source, _ := cmd.Flags().GetString("catalog-source")
			// Bind the durable deps ONCE at process start: a single lazy
			// PostgresStore value bound to all three seams over the landed
			// carriers (public.plans via 000050; public.plan_manifest via
			// 000051). Construction opens no connection — every access is a
			// read-and-closed handle; an unset DATABASE_URL never dials,
			// it fails closed at first access (the engine maps the failure
			// to plans_undecidable / flip_write), never to a default cluster.
			dsn := os.Getenv("DATABASE_URL")
			store := catalogprovision.NewPostgresStore(dsn)
			mode, err := resolveMode(cmd)
			if err != nil {
				return err
			}
			input, err := readSource(source)
			if err != nil {
				reportClass("catalog_source_missing")
				return errRefused
			}
			// Fail fast before custody construction when the pin fails
			// (RunProvision re-verifies internally as a second barrier).
			if mode == catalogprovision.ModeProd {
				if err := catalogprovision.VerifyReleasePin(input, os.Getenv(releaseSHA256Env)); err != nil {
					reportClass(catalogprovision.ClassOf(err))
					return errRefused
				}
			}
			client, err := openStripeClient(ctx, mode)
			if err != nil {
				reportClass(catalogprovision.ClassOf(err))
				return errRefused
			}
			deps := catalogprovision.Deps{
				Client:   client,
				Plans:    store, // bound: read-only over public.plans
				Manifest: store, // bound: carrier upsert, verified rows only
				Presence: store, // bound: one-way, true-only flip
				Mode:     mode,
			}
			report, err := catalogprovision.RunProvision(ctx, deps, input, mode, os.Getenv(releaseSHA256Env))
			if err != nil {
				reportClass(catalogprovision.ClassOf(err))
				return errRefused
			}
			fmt.Printf("provision-catalog: %d artefacts verified; manifest persisted; price_present flipped\n", len(report.Artefacts))
			return nil
		},
	}
	cmd.Flags().String("catalog-source", defaultCatalogSource, "path of the policy artefact (JSON); prod requires the pinned path + release/tag-pinned sha256 in "+releaseSHA256Env)
	cmd.Flags().Bool("release-mode", false, "explicit release posture: prod semantics everywhere (dev flag inert)")
	return cmd
}

func newReconcileCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reconcile",
		Short: "Read-only reconcile: digest recompute vs manifest; verdict-only writes with TTL",
		Long: `Read-only reconcile: lookup by stable handle → re-read → recompute the
canonical-projection digest → compare against the manifest → write a
per-key verdict row with a TTL (never a Stripe write, never an
auto-repair). Any mismatch/absence/indeterminacy/unrecognised artefact
⇒ the plan is not sellable for new confirms; existing subscriptions are
unaffected; repair is only by explicit operator act + provisioner
rerun.

At this HEAD the manifest carrier is not bound (365b/365d own it); the
command fails closed with class carrier_unbound — never a guess.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			// At this HEAD the manifest/verdict carrier is not bound
			// (365b/365d own it). Refuse before any construction or
			// external contact — never a guess at a store. When the
			// carrier lands, this refusal is replaced by the real
			// binding; the reconcile engine and its suite live in
			// internal/catalogprovision.
			reportClass(catalogprovision.ClassCarrierUnbound)
			return errRefused
		},
	}
	cmd.Flags().Int("verdict-ttl-hours", defaultVerdictTTLHours, "verdict TTL in hours (unsellable once lapsed)")
	cmd.Flags().Bool("release-mode", false, "explicit release posture: prod semantics everywhere (dev flag inert)")
	return cmd
}

func readSource(path string) ([]byte, error) {
	if path == "" {
		return nil, fmt.Errorf("empty source")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return b, nil
}

var errRefused = errors.New("refused")
