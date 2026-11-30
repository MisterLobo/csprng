package main

// admin b1 mint-bootstrap — operator CLI that mints a single-use,
// short-lived bootstrap credential for a b1 admin / founder.
//
// Never exposed over HTTP/gRPC and never product-callable: this is a
// DB-direct operator tool (same trust as the migrate CLI and
// `admin b1 grant`). The mint is asymmetric (ADR-037): when
// CSPRNG_MINT_TRANSIT=1 the credential is signed RS256 via OpenBao
// Transit (transit/sign/core-jwt-bootstrap) and the armed path holds
// no symmetric mint secret at all. In production the command refuses
// to run without CSPRNG_MINT_TRANSIT=1, mirroring the server boot
// gate; outside production the legacy HS256 secret path remains the
// dev default. The token is printed exactly once to stdout and is
// never persisted: no file output, and errors never echo it.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/openbao"
	"github.com/csprng/core/internal/provision"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/spf13/cobra"
)

// ---------------------------------------------------------------------------
// Cobra wiring (child of the existing b1 group in b1.go)
// ---------------------------------------------------------------------------

func newMintBootstrapCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mint-bootstrap",
		Short: "Mint a bootstrap credential for a b1 admin / founder",
		Long: `Mint a single-use bootstrap credential for a b1 admin / founder
(operator-only, DB-direct).

Bootstrap credentials are single-use: one tenant binding, revoked at
SeedOrgAdmin seed. Mint only for the named founder; treat stdout as a
secret.

The mint is asymmetric (ADR-037): with CSPRNG_MINT_TRANSIT=1 the
credential is signed RS256 via OpenBao Transit
(transit/sign/core-jwt-bootstrap) and no symmetric secret is held.
Run grant first (admin b1 grant), then mint: minting does NOT make
the subject a b1 admin. The CLI must reach the same Transit mount
and token as the server (OPENBAO_ADDR / OPENBAO_TOKEN /
OPENBAO_CACERT), or minted credentials will not validate.

Subject resolution is read-only: --email resolves through the same
blind-index lookup admin b1 grant uses; --user-id probes
public.users by id. Exactly one of the two is required. The token is
printed exactly once to stdout (token=... jti=... sub=... exp=...);
it is never written to a file or echoed on an error path.

Examples:
  admin b1 mint-bootstrap --email founder@example.com
  admin b1 mint-bootstrap --user-id <user-uuid> --ttl 1h
  admin b1 mint-bootstrap --user-id <user-uuid> --bound-tenant <tenant-uuid>

--bound-tenant is an operator override: it registers the credential
already bound to an existing tenants.id (own-row PATCH/GET work without
a first create). The tenant must exist; no founder-subject check is
performed — the CLI is DB-direct operator-only, same trust as migrate.`,
		RunE: runMintBootstrap,
	}
	cmd.Flags().String("email", "", "Founder/b1-admin email (resolved through the blind index)")
	cmd.Flags().String("user-id", "", "User UUID, used directly (existence-probed against public.users)")
	cmd.Flags().Duration("ttl", authz.BootstrapSessionTTL, "Credential lifetime (Go duration, > 0 and <= 24h)")
	cmd.Flags().String("bound-tenant", "", "Optional tenant UUID: register the credential already bound to this row")
	return cmd
}

func runMintBootstrap(cmd *cobra.Command, args []string) error {
	email, _ := cmd.Flags().GetString("email")
	userID, _ := cmd.Flags().GetString("user-id")
	ttl, _ := cmd.Flags().GetDuration("ttl")
	boundTenant, _ := cmd.Flags().GetString("bound-tenant")
	opts := mintBootstrapOptions{Email: email, UserID: userID, TTL: ttl, BoundTenant: boundTenant}
	if err := validateMintBootstrapOptions(opts); err != nil {
		return err
	}
	if err := mintBootstrapProductionGate(); err != nil {
		return err
	}
	cfg, err := buildMintBootstrapConfig()
	if err != nil {
		return err
	}
	// The blind-index sealer gates BEFORE the DB dial (same startup
	// order as b1 grant): without OPENBAO_ADDR the command must fail
	// loudly before any query. Only the --email path needs it.
	var blind authz.BlindIndexer
	if strings.TrimSpace(opts.Email) != "" {
		blind, err = mintBootstrapNewBlind()
		if err != nil {
			return fmt.Errorf("mint-bootstrap: blind-index service unavailable: %w", err)
		}
	}
	ctx := context.Background()
	db, closeFn, err := mintBootstrapConnectDB(ctx)
	if err != nil {
		return fmt.Errorf("mint-bootstrap: connect database: %w", err)
	}
	defer closeFn()
	res, err := mintBootstrap(ctx, db, opts, blind, cfg)
	if err != nil {
		return err
	}
	fmt.Fprintln(cmd.ErrOrStderr(), "Bootstrap credentials are single-use: one tenant binding, revoked at SeedOrgAdmin seed. Mint only for the named founder; treat stdout as a secret.")
	fmt.Fprintf(cmd.OutOrStdout(), "token=%s jti=%s sub=%s exp=%s\n",
		res.Token, res.JTI, res.Sub, time.Unix(res.Expiry, 0).UTC().Format(time.RFC3339))
	return nil
}

// ---------------------------------------------------------------------------
// Mint logic (testable against the b1DB seam; *pgx.Conn satisfies it)
// ---------------------------------------------------------------------------

// b1QUserExists is the --user-id existence probe: an explicit column
// list (never a star lookup), read-only.
const b1QUserExists = `SELECT id::text FROM public.users WHERE id = $1`

// b1QTenantExists is the --bound-tenant existence probe (read-only).
const b1QTenantExists = `SELECT id::text FROM public.tenants WHERE id = $1`

// mintBootstrapMaxTTL bounds the --ttl flag: a typo'd long value must
// not silently produce a day-long session.
const mintBootstrapMaxTTL = 24 * time.Hour

type mintBootstrapOptions struct {
	Email       string
	UserID      string
	TTL         time.Duration
	BoundTenant string
}

type mintBootstrapResult struct {
	Token  string
	JTI    string
	Sub    string
	Expiry int64
}

func validateMintBootstrapOptions(opts mintBootstrapOptions) error {
	email := strings.TrimSpace(opts.Email)
	userID := strings.TrimSpace(opts.UserID)
	if (email == "") == (userID == "") {
		return fmt.Errorf("mint-bootstrap: exactly one of --email or --user-id is required")
	}
	if opts.TTL <= 0 || opts.TTL > mintBootstrapMaxTTL {
		return fmt.Errorf("mint-bootstrap: --ttl must be > 0 and <= 24h, got %s", opts.TTL)
	}
	if tid := strings.TrimSpace(opts.BoundTenant); tid != "" {
		if _, err := uuid.Parse(tid); err != nil {
			return fmt.Errorf("mint-bootstrap: invalid --bound-tenant %q: %v", opts.BoundTenant, err)
		}
	}
	return nil
}

// mintBootstrap resolves the subject (blind-index lookup for --email,
// existence probe for --user-id) and mints one bootstrap credential
// with cfg. It performs no writes of any kind.
func mintBootstrap(ctx context.Context, db b1DB, opts mintBootstrapOptions, blind authz.BlindIndexer, cfg authz.BootstrapConfig) (mintBootstrapResult, error) {
	if err := validateMintBootstrapOptions(opts); err != nil {
		return mintBootstrapResult{}, err
	}
	if db == nil {
		return mintBootstrapResult{}, fmt.Errorf("mint-bootstrap: database unavailable")
	}
	var sub string
	if email := strings.TrimSpace(opts.Email); email != "" {
		email = authz.NormalizeEmail(email)
		if !strings.Contains(email, "@") {
			return mintBootstrapResult{}, fmt.Errorf("mint-bootstrap: invalid --email %q: must contain \"@\"", opts.Email)
		}
		if blind == nil {
			return mintBootstrapResult{}, fmt.Errorf("mint-bootstrap: blind-index sealer unavailable")
		}
		tag, err := blind.BlindIndexEmailLookup(ctx, email)
		if err != nil {
			return mintBootstrapResult{}, fmt.Errorf("mint-bootstrap: seal email to blind index: %w", err)
		}
		if tag == "" {
			return mintBootstrapResult{}, fmt.Errorf("mint-bootstrap: blind index returned an empty tag (fail-closed)")
		}
		if err := db.QueryRow(ctx, b1QUserByLookup, tag).Scan(&sub); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return mintBootstrapResult{}, fmt.Errorf("mint-bootstrap: no user for --email %q", email)
			}
			return mintBootstrapResult{}, fmt.Errorf("mint-bootstrap: lookup user: %w", err)
		}
	} else {
		uid, err := uuid.Parse(strings.TrimSpace(opts.UserID))
		if err != nil {
			return mintBootstrapResult{}, fmt.Errorf("mint-bootstrap: invalid --user-id %q: %v", opts.UserID, err)
		}
		sub = uid.String()
		var found string
		if err := db.QueryRow(ctx, b1QUserExists, sub).Scan(&found); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return mintBootstrapResult{}, fmt.Errorf("mint-bootstrap: unknown --user-id %s", sub)
			}
			return mintBootstrapResult{}, fmt.Errorf("mint-bootstrap: check user %s: %w", sub, err)
		}
	}
	boundTenant := ""
	if tid := strings.TrimSpace(opts.BoundTenant); tid != "" {
		boundTenant = tid
		var found string
		if err := db.QueryRow(ctx, b1QTenantExists, boundTenant).Scan(&found); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return mintBootstrapResult{}, fmt.Errorf("mint-bootstrap: unknown --bound-tenant %s", boundTenant)
			}
			return mintBootstrapResult{}, fmt.Errorf("mint-bootstrap: check tenant %s: %w", boundTenant, err)
		}
	}
	// TKT-316z: the validated --ttl must reach the mint. MintBootstrapCredential
	// reads its lifetime from cfg.TTL and falls back to the 30m default when it
	// is unset, so a per-call copy carries the requested TTL — never mutate the
	// caller's config, and never leave the flag silently discarded.
	mintCfg := cfg
	mintCfg.TTL = opts.TTL
	token, jti, err := authz.MintBootstrapCredential(sub, mintCfg)
	if err != nil {
		return mintBootstrapResult{}, err
	}
	exp, err := mintBootstrapExpiry(token)
	if err != nil {
		return mintBootstrapResult{}, err
	}
	// Register the jti at mint time. Fail closed: a credential printed
	// without its row validates by signature but cannot bind to a
	// tenant, so the walk refuses every own-row leg with the uniform
	// class (the observed PATCH /billing 404).
	if err := authz.UpsertBootstrapSession(ctx,
		func(ctx context.Context, q string, args ...any) (any, error) { return db.Exec(ctx, q, args...) },
		jti, sub, boundTenant, exp); err != nil {
		return mintBootstrapResult{}, fmt.Errorf("mint-bootstrap: register session row: %w", err)
	}
	return mintBootstrapResult{Token: token, JTI: jti, Sub: sub, Expiry: exp}, nil
}

// mintBootstrapExpiry reads the exp claim from the minted token
// (unverified — the signature was just produced by MintBootstrapCredential)
// so the printed line reports the credential's own expiry.
func mintBootstrapExpiry(raw string) (int64, error) {
	parser := jwt.NewParser()
	mc := jwt.MapClaims{}
	tok, _, err := parser.ParseUnverified(raw, mc)
	if err != nil || tok == nil {
		return 0, fmt.Errorf("mint-bootstrap: parse minted token: %w", err)
	}
	expTime, err := mc.GetExpirationTime()
	if err != nil || expTime == nil {
		return 0, fmt.Errorf("mint-bootstrap: minted token carries no exp claim")
	}
	return expTime.Unix(), nil
}

// ---------------------------------------------------------------------------
// Environment seams (tests override these; production reads env)
// ---------------------------------------------------------------------------

// mintBootstrapProductionGate refuses the HS256 mint path in
// production: without CSPRNG_MINT_TRANSIT=1 the command errors rather
// than silently minting with a symmetric secret, mirroring the server
// boot gate (bootMintTransitClient).
func mintBootstrapProductionGate() error {
	if config.GetEnv("ENV", "development") == "production" && config.GetEnv("CSPRNG_MINT_TRANSIT", "") != "1" {
		return fmt.Errorf("mint-bootstrap: bootstrap mint requires CSPRNG_MINT_TRANSIT=1 (ADR-037)")
	}
	return nil
}

var (
	// mintBootstrapBuildTransit builds the production Transit client
	// from the standard OpenBao env, through the same constructor the
	// server boot wiring uses.
	mintBootstrapBuildTransit = func() (*openbao.TransitClient, error) {
		addr := config.GetEnv("OPENBAO_ADDR", "https://localhost:8200")
		return provision.NewOpenBaoTransitClient(addr, 30*time.Second)
	}
	// mintBootstrapEnsureKey ensures the bootstrap mint key exists
	// (idempotent) so first-run works; the returned public key is
	// for verifier provisioning and is not needed here.
	mintBootstrapEnsureKey = func(c *openbao.TransitClient) error {
		_, err := c.EnsureAndReadMintPublicKey(openbao.MintBootstrapSigningKeyName)
		return err
	}
	mintBootstrapNewBlind = func() (authz.BlindIndexer, error) {
		return openbao.NewBlindIndexService()
	}
	mintBootstrapConnectDB = func(ctx context.Context) (b1DB, func(), error) {
		url := config.GetEnv("DATABASE_URL", "postgres://csprng:***@postgresql.csprng.svc:5432/csprng")
		conn, err := pgx.Connect(ctx, url)
		if err != nil {
			return nil, nil, err
		}
		return conn, func() { _ = conn.Close(ctx) }, nil
	}
)

// buildMintBootstrapConfig arms the asymmetric mint when
// CSPRNG_MINT_TRANSIT=1 (the config then carries NO symmetric secret);
// otherwise it keeps the dev HS256 secret path, which the production
// gate refuses before this point.
func buildMintBootstrapConfig() (authz.BootstrapConfig, error) {
	if config.GetEnv("CSPRNG_MINT_TRANSIT", "") == "1" {
		client, err := mintBootstrapBuildTransit()
		if err != nil {
			return authz.BootstrapConfig{}, fmt.Errorf("mint-bootstrap: build Transit client: %w", err)
		}
		if client == nil {
			return authz.BootstrapConfig{}, fmt.Errorf("%w: no Transit client configured", authz.ErrBootstrapUnavailable)
		}
		if err := mintBootstrapEnsureKey(client); err != nil {
			return authz.BootstrapConfig{}, fmt.Errorf("%w: ensure bootstrap mint key: %v", authz.ErrBootstrapUnavailable, err)
		}
		return authz.BootstrapConfig{Transit: client}, nil
	}
	secret := []byte(config.GetEnv("CSPRNG_BOOTSTRAP_SECRET", config.GetEnv("CSPRNG_JWT_SECRET", "csprng-dev-secret-do-not-use-in-prod")))
	return authz.BootstrapConfig{Secret: secret}, nil
}
