package main

// admin b1 send-invite — operator CLI that ensures a pending B1
// first-admin invite exists for (tenant slug, email) and delivers it.
//
// Never exposed over HTTP/gRPC and never product-callable: this is a
// DB-direct operator tool (same trust as the migrate CLI and
// `admin b1 grant`). Idempotent within the invite lifetime:
//
//   - a pending row that exists and is not expired is REUSED — its
//     existing bearer token is re-delivered, no duplicate row is
//     created (the email_lookup UNIQUE constraint is respected);
//   - a pending row that is expired is DELETED and replaced by a
//     freshly generated invite (new crypto-random token, new expiry);
//   - no pending row at all (never issued, or already accepted —
//     accepted rows are destroyed at accept) results in a fresh
//     invite being created.
//
// The invite row (public.pending_admin_invites) is the B1-issued,
// platform-global, email-only pending state for a B2 tenant admin
// seat (role b2.org_admin). The token travels only inside the email
// body handed to the seed delivery seam (journey.EmailSender); it is
// never printed to stdout/stderr, and neither is the recipient's
// plaintext email. Recipient resolution mirrors the journey SMTP
// boundary (TKT-128): encrypted_email decrypted via the Transit
// pii-email key at the send boundary only, fail-closed when the
// ciphertext is missing or undecryptable — never a plaintext
// fallback. In production the default sender is the env-gated silent
// noop (TKT-099), so a prod send currently delivers nothing until
// real transport lands; the help text says so.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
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

func newSendInviteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "send-invite",
		Short: "Ensure and deliver a b2.org_admin invite email",
		Long: `Ensure a pending B1 first-admin invite exists and deliver it
(operator-only, DB-direct). Idempotent:

  - pending + not expired → REUSED: the existing token is re-delivered,
    no duplicate row is created (email_lookup UNIQUE is respected);
  - pending + expired     → the expired row is deleted and replaced by
    a fresh invite (new token, new expiry);
  - no pending row (never issued, or already accepted — accepted rows
    are destroyed) → a fresh invite is created.

Looks the row up by (--tenant-slug, sealed --email tag, role
b2.org_admin) and sends the invite accept email to the bound
address through the journey EmailSender seam.

The token and the recipient's plaintext email never appear on stdout
or stderr; the token travels only inside the email body. In
production the default sender is the env-gated silent noop, so a
prod send delivers nothing until real email transport lands.

Examples:
  admin b1 send-invite --tenant-slug acme --email admin@acme.example
  admin b1 send-invite --tenant-slug acme --email admin@acme.example --app-base-url https://app.example`,
		RunE: runSendInvite,
	}
	cmd.Flags().String("tenant-slug", "", "Tenant slug the pending invite addresses (required)")
	cmd.Flags().String("email", "", "Invitee email (required; folded, then sealed to the email_lookup blind index)")
	cmd.Flags().String("app-base-url", "", "Accept-link origin (empty: CSPRNG_APP_BASE_URL, then the journey default)")
	return cmd
}

func runSendInvite(cmd *cobra.Command, args []string) error {
	slug, _ := cmd.Flags().GetString("tenant-slug")
	email, _ := cmd.Flags().GetString("email")
	baseURL, _ := cmd.Flags().GetString("app-base-url")
	opts := sendInviteOptions{TenantSlug: slug, Email: email, AppBaseURL: sendAppBaseURL(baseURL)}
	if err := validateSendInviteOptions(opts); err != nil {
		return err
	}
	blind, err := sendNewBlind()
	if err != nil {
		return fmt.Errorf("send-invite: blind-index service unavailable: %w", err)
	}
	ctx := context.Background()
	db, closeFn, err := sendConnectDB(ctx)
	if err != nil {
		return fmt.Errorf("send-invite: connect database: %w", err)
	}
	defer closeFn()
	res, err := sendPendingInvite(ctx, db, opts, blind, sendNewEmailCipher(), sendNewMailer(), time.Now())
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "invite sent: tenant_slug=%s role=%s status=%s expires_at=%s\n",
		res.TenantSlug, res.Role, res.Status, res.ExpiresAt.UTC().Format(time.RFC3339))
	return nil
}

// ---------------------------------------------------------------------------
// Send logic (testable against the b1DB seam; *pgx.Conn satisfies it)
// ---------------------------------------------------------------------------

// sendQPendingInvite is the pending-row lookup: explicit column list
// (never a star), and the b2.org_admin role pinned in the predicate so
// no other role's row can be sent by this tool. The email_lookup
// argument is the blind-index tag of the folded --email.
const sendQPendingInvite = `SELECT id::text, tenant_slug, role, token, expires_at, encrypted_email FROM public.pending_admin_invites WHERE tenant_slug = $1 AND email_lookup = $2 AND role = $3`

// sendQDeletePendingInvite removes one expired pending row by id
// before its replacement is inserted (the email_lookup UNIQUE
// constraint would otherwise reject the fresh row).
const sendQDeletePendingInvite = `DELETE FROM public.pending_admin_invites WHERE id = $1::uuid`

// sendQInsertPendingInvite is the fresh-invite insert, mirroring the
// issuance door's column list (tenant_identity_bun.go
// insertPendingAdminInviteSQL). ON CONFLICT (email_lookup) DO NOTHING
// keeps the insert idempotent under a lookup-to-insert race: a lost
// race inserts no row and the caller re-reads the winner's row.
const sendQInsertPendingInvite = `INSERT INTO public.pending_admin_invites (id, tenant_slug, email, email_lookup, encrypted_email, role, token, expires_at, created_by, created_at) VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, $6, $7, NULL, NOW()) ON CONFLICT (email_lookup) DO NOTHING RETURNING id::text, token, expires_at, encrypted_email`

// sendInviteRole is the only role this tool sends: the B2 org-admin
// seat the pending table addresses.
const sendInviteRole = string(authz.RoleOrgAdmin)

// sendInviteTTL is the lifetime of a freshly created invite,
// mirroring the issuance door's pendingInviteTTL (7 days).
const sendInviteTTL = 7 * 24 * time.Hour

// emailDecryptor is the SMTP-boundary decrypt seam (TKT-128 posture):
// resolves the row's encrypted_email ciphertext to the recipient
// plaintext at the send boundary only. Plaintext is never cached or
// logged by the caller.
type emailDecryptor interface {
	DecryptEmail(ctx context.Context, ciphertext string) (string, error)
}

// emailCipher is the combined Transit seam: encrypt for fresh rows,
// decrypt at the send boundary. *b1TransitEncryptor satisfies it.
type emailCipher interface {
	authz.EmailEncryptor
	emailDecryptor
}

type sendInviteOptions struct {
	TenantSlug string
	Email      string
	AppBaseURL string
}

// sendInviteResult is what the CLI prints. It deliberately carries
// no token and no recipient email, so the handler cannot print either.
type sendInviteResult struct {
	TenantSlug string
	Role       string
	// Status is one of: created, reused, regenerated.
	Status    string
	ExpiresAt time.Time
}

// sendInvite statuses printed by the CLI.
const (
	sendStatusCreated     = "created"
	sendStatusReused      = "reused"
	sendStatusRegenerated = "regenerated"
)

func validateSendInviteOptions(opts sendInviteOptions) error {
	if strings.TrimSpace(opts.TenantSlug) == "" {
		return fmt.Errorf("send-invite: --tenant-slug is required")
	}
	email := authz.NormalizeEmail(opts.Email)
	if email == "" {
		return fmt.Errorf("send-invite: --email is required")
	}
	if !strings.Contains(email, "@") {
		return fmt.Errorf("send-invite: invalid --email %q: must contain \"@\"", opts.Email)
	}
	return nil
}

// newInviteToken returns a 32-byte cryptographically-random token,
// base64-URL-encoded for safe inclusion in URLs — the same shape as
// the membership invitation token (authz.newInvitationToken).
func newInviteToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf[:]), nil
}

// sendPendingInvite ensures a pending b2.org_admin invite exists for
// (tenant slug, sealed email) and sends exactly one invite email
// carrying that invite's token. A live pending row is reused as-is;
// an expired row is deleted and replaced; a missing row (never
// issued, or already accepted and destroyed) is created fresh.
// The email_lookup UNIQUE constraint is respected on every path:
// reuse performs no insert, and the insert carries ON CONFLICT
// DO NOTHING so a lookup-to-insert race reuses the winner's row.
func sendPendingInvite(ctx context.Context, db b1DB, opts sendInviteOptions, blind authz.BlindIndexer, cipher emailCipher, mail journey.EmailSender, now time.Time) (sendInviteResult, error) {
	if err := validateSendInviteOptions(opts); err != nil {
		return sendInviteResult{}, err
	}
	if db == nil {
		return sendInviteResult{}, fmt.Errorf("send-invite: database unavailable")
	}
	if blind == nil {
		return sendInviteResult{}, fmt.Errorf("send-invite: blind-index sealer unavailable (refusing tagless lookup)")
	}
	slug := strings.TrimSpace(opts.TenantSlug)
	email := authz.NormalizeEmail(opts.Email)

	tag, err := blind.BlindIndexEmailLookup(ctx, email)
	if err != nil {
		return sendInviteResult{}, fmt.Errorf("send-invite: seal email to blind index: %w", err)
	}
	if tag == "" {
		return sendInviteResult{}, fmt.Errorf("send-invite: blind index returned an empty tag (fail-closed)")
	}

	row, found, err := lookupPendingInvite(ctx, db, slug, tag)
	if err != nil {
		return sendInviteResult{}, err
	}
	status := sendStatusCreated
	if found {
		if row.Role != sendInviteRole {
			return sendInviteResult{}, fmt.Errorf("send-invite: pending invite role %q is not %s (refusing)", row.Role, sendInviteRole)
		}
		if now.Before(row.ExpiresAt) {
			// Live pending invite: reuse it — no duplicate row,
			// no token rotation, no expiry extension.
			status = sendStatusReused
		} else {
			// Expired: delete the stale row, then fall through
			// to create its replacement.
			if _, err := db.Exec(ctx, sendQDeletePendingInvite, row.ID); err != nil {
				return sendInviteResult{}, fmt.Errorf("send-invite: delete expired pending invite: %w", err)
			}
			status = sendStatusRegenerated
		}
	}
	if status != sendStatusReused {
		fresh, err := createPendingInvite(ctx, db, slug, email, tag, cipher, now)
		if err != nil {
			// A lost insert race (ON CONFLICT) means another
			// writer's live row won — reuse it instead of
			// failing, if it is usable.
			if !errors.Is(err, pgx.ErrNoRows) {
				return sendInviteResult{}, err
			}
			winner, found, lerr := lookupPendingInvite(ctx, db, slug, tag)
			if lerr != nil {
				return sendInviteResult{}, lerr
			}
			if !found || !now.Before(winner.ExpiresAt) {
				return sendInviteResult{}, fmt.Errorf("send-invite: invite insert lost a race and no live pending invite is visible (fail-closed)")
			}
			row, status = winner, sendStatusReused
		} else {
			row = fresh
		}
	}
	if row.Token == "" {
		return sendInviteResult{}, fmt.Errorf("send-invite: pending invite for tenant %q carries no token (fail-closed)", slug)
	}
	if cipher == nil {
		return sendInviteResult{}, fmt.Errorf("send-invite: email decryptor unavailable (refusing plaintext fallback)")
	}
	if len(row.EncryptedEmail) == 0 {
		return sendInviteResult{}, fmt.Errorf("send-invite: encrypted_email missing for invite %s (backfill pending; refusing plaintext fallback)", row.ID)
	}
	recipient, err := cipher.DecryptEmail(ctx, string(row.EncryptedEmail))
	if err != nil {
		return sendInviteResult{}, fmt.Errorf("send-invite: decrypt recipient email: %w", err)
	}
	recipient = authz.NormalizeEmail(recipient)
	if !strings.Contains(recipient, "@") {
		return sendInviteResult{}, fmt.Errorf("send-invite: decrypted recipient is not a valid email (fail-closed)")
	}
	if mail == nil {
		return sendInviteResult{}, fmt.Errorf("send-invite: email sender unavailable")
	}

	acceptURL := journey.InviteAcceptURL(opts.AppBaseURL, row.Token)
	subject := "Invitation to join " + row.Slug
	body := "You have been invited to join " + row.Slug + " as " + row.Role + ".\n\n" +
		"Accept your invitation:\n" + acceptURL + "\n\n" +
		"This link expires on " + row.ExpiresAt.UTC().Format(time.RFC3339) + ".\n"
	if err := mail.Send(ctx, recipient, subject, body); err != nil {
		return sendInviteResult{}, fmt.Errorf("send-invite: send invite email: %w", err)
	}
	return sendInviteResult{TenantSlug: row.Slug, Role: row.Role, Status: status, ExpiresAt: row.ExpiresAt}, nil
}

// pendingInviteRow is one pending_admin_invites row as this tool reads it.
type pendingInviteRow struct {
	ID             string
	Slug           string
	Role           string
	Token          string
	ExpiresAt      time.Time
	EncryptedEmail []byte
}

func lookupPendingInvite(ctx context.Context, db b1DB, slug, tag string) (pendingInviteRow, bool, error) {
	var row pendingInviteRow
	err := db.QueryRow(ctx, sendQPendingInvite, slug, tag, sendInviteRole).
		Scan(&row.ID, &row.Slug, &row.Role, &row.Token, &row.ExpiresAt, &row.EncryptedEmail)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return pendingInviteRow{}, false, nil
	case err != nil:
		return pendingInviteRow{}, false, fmt.Errorf("send-invite: lookup pending invite: %w", err)
	}
	return row, true, nil
}

// createPendingInvite inserts a fresh pending invite (new token,
// expiry now+sendInviteTTL) sealed from the folded email. It returns
// pgx.ErrNoRows when ON CONFLICT suppresses the insert (a racing
// writer already holds the email_lookup UNIQUE slot).
func createPendingInvite(ctx context.Context, db b1DB, slug, email, tag string, cipher emailCipher, now time.Time) (pendingInviteRow, error) {
	if cipher == nil {
		return pendingInviteRow{}, fmt.Errorf("send-invite: email encryptor unavailable (refusing tagless invite create)")
	}
	ciphertext, err := cipher.EncryptEmail(ctx, email)
	if err != nil {
		return pendingInviteRow{}, fmt.Errorf("send-invite: seal email to ciphertext: %w", err)
	}
	if ciphertext == "" {
		return pendingInviteRow{}, fmt.Errorf("send-invite: encryptor returned empty ciphertext (fail-closed)")
	}
	token, err := newInviteToken()
	if err != nil {
		return pendingInviteRow{}, fmt.Errorf("send-invite: mint invite token: %w", err)
	}
	expiresAt := now.Add(sendInviteTTL)
	var row pendingInviteRow
	row.Slug, row.Role = slug, sendInviteRole
	row.Token, row.ExpiresAt = token, expiresAt
	row.EncryptedEmail = []byte(ciphertext)
	err = db.QueryRow(ctx, sendQInsertPendingInvite, slug, email, tag, row.EncryptedEmail, sendInviteRole, token, expiresAt).
		Scan(&row.ID, &row.Token, &row.ExpiresAt, &row.EncryptedEmail)
	if err != nil {
		return pendingInviteRow{}, fmt.Errorf("send-invite: insert pending invite: %w", err)
	}
	return row, nil
}

// ---------------------------------------------------------------------------
// Environment seams (tests override these; production reads env)
// ---------------------------------------------------------------------------

var (
	// sendNewBlind builds the production blind-index sealer from the
	// standard OpenBao env (same constructor as b1 grant).
	sendNewBlind = func() (authz.BlindIndexer, error) {
		return openbao.NewBlindIndexService()
	}
	// sendConnectDB dials the database from DATABASE_URL.
	sendConnectDB = func(ctx context.Context) (b1DB, func(), error) {
		url := config.GetEnv("DATABASE_URL", "postgres://csprng:***@postgresql.csprng.svc:5432/csprng")
		conn, err := pgx.Connect(ctx, url)
		if err != nil {
			return nil, nil, err
		}
		return conn, func() { _ = conn.Close(ctx) }, nil
	}
	// sendNewMailer resolves the production delivery sender behind
	// the journey env gate (dev noop / prod silent).
	sendNewMailer = func() journey.EmailSender {
		return journey.NewNoopEmailSenderFromEnv()
	}
	// sendNewEmailCipher builds the production Transit cipher from
	// the standard OpenBao env. Construction never fails here: a nil
	// client fails closed inside EncryptEmail/DecryptEmail
	// (b1TransitEncryptor).
	sendNewEmailCipher = func() emailCipher {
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

// sendAppBaseURL resolves the accept-link origin for production: the
// --app-base-url flag first, then CSPRNG_APP_BASE_URL, then the journey
// default (journey.InviteAcceptURL's own fallback).
func sendAppBaseURL(flagValue string) string {
	if v := strings.TrimSpace(flagValue); v != "" {
		return v
	}
	return strings.TrimSpace(os.Getenv("CSPRNG_APP_BASE_URL"))
}
