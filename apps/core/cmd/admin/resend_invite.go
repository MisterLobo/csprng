package main

// admin b1 resend-invite — operator CLI that re-delivers an existing,
// still-valid pending B1 first-admin invite to its bound email.
//
// Never exposed over HTTP/gRPC and never product-callable: this is a
// DB-direct operator tool (same trust as the migrate CLI and
// `admin b1 grant`). The invite row (public.pending_admin_invites) is
// the B1-issued, platform-global, email-only pending state for a B2
// tenant admin seat (role b2.org_admin); the row is consumed AND
// DESTROYED at accept, so a missing row covers both "never issued"
// and "already accepted". Resend re-delivers the SAME bearer token —
// it never rotates the token and never extends expiry; re-issuance
// belongs to the B1 provisioning door (CreatePendingAdminInvite).
// The token travels only inside the email body handed to the seed
// delivery seam (journey.EmailSender); it is never printed to
// stdout/stderr by this command, and neither is the recipient's
// plaintext email. Recipient resolution mirrors the journey SMTP
// boundary (TKT-128): encrypted_email decrypted via the Transit
// pii-email key at the send boundary only, fail-closed when the
// ciphertext is missing or undecryptable — never a plaintext
// fallback. In production the default sender is the env-gated
// silent noop (TKT-099), so a prod resend currently delivers
// nothing until real transport lands; the help text says so.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/journey"
	"github.com/csprng/core/internal/openbao"
	"github.com/jackc/pgx/v5"
	"github.com/spf13/cobra"
)

// ---------------------------------------------------------------------------
// Cobra wiring (child of the existing b1 group in b1.go)
// ---------------------------------------------------------------------------

func newResendInviteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "resend-invite",
		Short: "Re-deliver a pending b2.org_admin invite email",
		Long: `Re-deliver a pending B1 first-admin invite (operator-only, DB-direct).

Looks up public.pending_admin_invites by (--tenant-slug, sealed --email
tag, role b2.org_admin) and re-sends the invite accept email to the
bound address through the journey EmailSender seam, reusing the row's
existing bearer token — the token is NOT rotated and expiry is NOT
extended. Fails closed (no send) when the invite is missing, already
accepted (accepted rows are destroyed), expired, or undeliverable.

The token and the recipient's plaintext email never appear on stdout
or stderr; the token travels only inside the email body. In
production the default sender is the env-gated silent noop, so a
prod resend delivers nothing until real email transport lands.

Examples:
  admin b1 resend-invite --tenant-slug acme --email admin@acme.example
  admin b1 resend-invite --tenant-slug acme --email admin@acme.example --app-base-url https://app.example`,
		RunE: runResendInvite,
	}
	cmd.Flags().String("tenant-slug", "", "Tenant slug the pending invite addresses (required)")
	cmd.Flags().String("email", "", "Invitee email (required; folded, then sealed to the email_lookup blind index)")
	cmd.Flags().String("app-base-url", "", "Accept-link origin (empty: CSPRNG_APP_BASE_URL, then the journey default)")
	return cmd
}

func runResendInvite(cmd *cobra.Command, args []string) error {
	slug, _ := cmd.Flags().GetString("tenant-slug")
	email, _ := cmd.Flags().GetString("email")
	baseURL, _ := cmd.Flags().GetString("app-base-url")
	opts := resendInviteOptions{TenantSlug: slug, Email: email, AppBaseURL: resendAppBaseURL(baseURL)}
	if err := validateResendInviteOptions(opts); err != nil {
		return err
	}
	blind, err := resendNewBlind()
	if err != nil {
		return fmt.Errorf("resend-invite: blind-index service unavailable: %w", err)
	}
	ctx := context.Background()
	db, closeFn, err := resendConnectDB(ctx)
	if err != nil {
		return fmt.Errorf("resend-invite: connect database: %w", err)
	}
	defer closeFn()
	res, err := resendPendingInvite(ctx, db, opts, blind, resendNewDecryptor(), resendNewMailer(), time.Now())
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "invite resent: tenant_slug=%s role=%s expires_at=%s\n",
		res.TenantSlug, res.Role, res.ExpiresAt.UTC().Format(time.RFC3339))
	return nil
}

// ---------------------------------------------------------------------------
// Resend logic (testable against the b1DB seam; *pgx.Conn satisfies it)
// ---------------------------------------------------------------------------

// resendQPendingInvite is the pending-row lookup: explicit column list
// (never a star), and the b2.org_admin role pinned in the predicate so
// no other role's row can be resent by this tool. The email_lookup
// argument is the blind-index tag of the folded --email.
const resendQPendingInvite = `SELECT id::text, tenant_slug, role, token, expires_at, encrypted_email FROM public.pending_admin_invites WHERE tenant_slug = $1 AND email_lookup = $2 AND role = $3`

// resendInviteRole is the only role this tool resends: the B2 org-admin
// seat the pending table addresses.
const resendInviteRole = string(authz.RoleOrgAdmin)

// emailDecryptor is the SMTP-boundary decrypt seam (TKT-128 posture):
// resolves the row's encrypted_email ciphertext to the recipient
// plaintext at the send boundary only. Plaintext is never cached or
// logged by the caller.
type emailDecryptor interface {
	DecryptEmail(ctx context.Context, ciphertext string) (string, error)
}

type resendInviteOptions struct {
	TenantSlug string
	Email      string
	AppBaseURL string
}

// resendInviteResult is what the CLI prints. It deliberately carries
// no token and no recipient email, so the handler cannot print either.
type resendInviteResult struct {
	TenantSlug string
	Role       string
	ExpiresAt  time.Time
}

func validateResendInviteOptions(opts resendInviteOptions) error {
	if strings.TrimSpace(opts.TenantSlug) == "" {
		return fmt.Errorf("resend-invite: --tenant-slug is required")
	}
	email := authz.NormalizeEmail(opts.Email)
	if email == "" {
		return fmt.Errorf("resend-invite: --email is required")
	}
	if !strings.Contains(email, "@") {
		return fmt.Errorf("resend-invite: invalid --email %q: must contain \"@\"", opts.Email)
	}
	return nil
}

// resendPendingInvite looks up the pending b2.org_admin invite for
// (tenant slug, sealed email), refuses it when missing, expired, or
// undeliverable, and otherwise sends exactly one invite email carrying
// the row's existing token. It performs no writes of any kind.
func resendPendingInvite(ctx context.Context, db b1DB, opts resendInviteOptions, blind authz.BlindIndexer, dec emailDecryptor, mail journey.EmailSender, now time.Time) (resendInviteResult, error) {
	if err := validateResendInviteOptions(opts); err != nil {
		return resendInviteResult{}, err
	}
	if db == nil {
		return resendInviteResult{}, fmt.Errorf("resend-invite: database unavailable")
	}
	if blind == nil {
		return resendInviteResult{}, fmt.Errorf("resend-invite: blind-index sealer unavailable (refusing tagless lookup)")
	}
	slug := strings.TrimSpace(opts.TenantSlug)
	email := authz.NormalizeEmail(opts.Email)

	tag, err := blind.BlindIndexEmailLookup(ctx, email)
	if err != nil {
		return resendInviteResult{}, fmt.Errorf("resend-invite: seal email to blind index: %w", err)
	}
	if tag == "" {
		return resendInviteResult{}, fmt.Errorf("resend-invite: blind index returned an empty tag (fail-closed)")
	}

	var id, rowSlug, role, token string
	var expiresAt time.Time
	var encryptedEmail []byte
	err = db.QueryRow(ctx, resendQPendingInvite, slug, tag, resendInviteRole).
		Scan(&id, &rowSlug, &role, &token, &expiresAt, &encryptedEmail)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// Missing OR already accepted: accepted rows are destroyed at
		// accept, so both collapse onto the same fail-closed refusal.
		return resendInviteResult{}, fmt.Errorf("resend-invite: no pending %s invite for tenant %q (missing or already accepted)", resendInviteRole, slug)
	case err != nil:
		return resendInviteResult{}, fmt.Errorf("resend-invite: lookup pending invite: %w", err)
	}
	if role != resendInviteRole {
		return resendInviteResult{}, fmt.Errorf("resend-invite: pending invite role %q is not %s (refusing)", role, resendInviteRole)
	}
	if !now.Before(expiresAt) {
		return resendInviteResult{}, fmt.Errorf("resend-invite: pending invite for tenant %q expired at %s (re-issue via the B1 provisioning door)", slug, expiresAt.UTC().Format(time.RFC3339))
	}
	if token == "" {
		return resendInviteResult{}, fmt.Errorf("resend-invite: pending invite for tenant %q carries no token (fail-closed)", slug)
	}
	if dec == nil {
		return resendInviteResult{}, fmt.Errorf("resend-invite: email decryptor unavailable (refusing plaintext fallback)")
	}
	if len(encryptedEmail) == 0 {
		return resendInviteResult{}, fmt.Errorf("resend-invite: encrypted_email missing for invite %s (backfill pending; refusing plaintext fallback)", id)
	}
	recipient, err := dec.DecryptEmail(ctx, string(encryptedEmail))
	if err != nil {
		return resendInviteResult{}, fmt.Errorf("resend-invite: decrypt recipient email: %w", err)
	}
	recipient = authz.NormalizeEmail(recipient)
	if !strings.Contains(recipient, "@") {
		return resendInviteResult{}, fmt.Errorf("resend-invite: decrypted recipient is not a valid email (fail-closed)")
	}
	if mail == nil {
		return resendInviteResult{}, fmt.Errorf("resend-invite: email sender unavailable")
	}

	acceptURL := journey.InviteAcceptURL(opts.AppBaseURL, token)
	subject := "Invitation to join " + rowSlug
	body := "You have been invited to join " + rowSlug + " as " + role + ".\n\n" +
		"Accept your invitation:\n" + acceptURL + "\n\n" +
		"This link expires on " + expiresAt.UTC().Format(time.RFC3339) + ".\n"
	if err := mail.Send(ctx, recipient, subject, body); err != nil {
		return resendInviteResult{}, fmt.Errorf("resend-invite: send invite email: %w", err)
	}
	return resendInviteResult{TenantSlug: rowSlug, Role: role, ExpiresAt: expiresAt}, nil
}

// ---------------------------------------------------------------------------
// Environment seams (tests override these; production reads env)
// ---------------------------------------------------------------------------

var (
	// resendNewBlind builds the production blind-index sealer from the
	// standard OpenBao env (same constructor as b1 grant).
	resendNewBlind = func() (authz.BlindIndexer, error) {
		return openbao.NewBlindIndexService()
	}
	// resendConnectDB dials the database from DATABASE_URL.
	resendConnectDB = func(ctx context.Context) (b1DB, func(), error) {
		url := config.GetEnv("DATABASE_URL", "postgres://csprng:***@postgresql.csprng.svc:5432/csprng")
		conn, err := pgx.Connect(ctx, url)
		if err != nil {
			return nil, nil, err
		}
		return conn, func() { _ = conn.Close(ctx) }, nil
	}
	// resendNewMailer resolves the production delivery sender behind
	// the journey env gate (dev noop / prod silent).
	resendNewMailer = func() journey.EmailSender {
		return journey.NewNoopEmailSenderFromEnv()
	}
	// resendNewDecryptor builds the production Transit decryptor from
	// the standard OpenBao env. Construction never fails here: a nil
	// client fails closed inside DecryptEmail (b1TransitEncryptor).
	resendNewDecryptor = func() emailDecryptor {
		cfg := openbao.TransitClientConfig{
			Addr:       strings.TrimSpace(config.GetEnv("OPENBAO_ADDR", "")),
			Token:      strings.TrimSpace(config.GetEnv("OPENBAO_TOKEN", "")),
			CACertPath: strings.TrimSpace(config.GetEnv("OPENBAO_CACERT", "")),
			Timeout:    10 * time.Second,
		}
		client, err := openbao.NewTransitClient(cfg)
		if err != nil {
			return &b1TransitEncryptor{client: nil}
		}
		return &b1TransitEncryptor{client: client}
	}
)

// resendAppBaseURL resolves the accept-link origin for production: the
// --app-base-url flag first, then CSPRNG_APP_BASE_URL, then the journey
// default (journey.InviteAcceptURL's own fallback).
func resendAppBaseURL(flagValue string) string {
	if v := strings.TrimSpace(flagValue); v != "" {
		return v
	}
	return strings.TrimSpace(os.Getenv("CSPRNG_APP_BASE_URL"))
}
