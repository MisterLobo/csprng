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
	"net/url"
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

Look the row up by (--tenant-slug, sealed --email tag, role)
and sends the invite accept email to the bound
address through the journey EmailSender seam.
The email body links to /accept/invite on the admin surface:
<base>/accept/invite?token=<url-escaped token> (the admin
accept page, not the TKT-050 provider path
/providers/invite/accept).

Accept-link origin precedence: an explicit --app-base-url
wins; otherwise the origin is derived at send time from the
tenant record (public.tenants, resolved by --tenant-slug
only) — the tenant subdomain joined with the platform
domain (the host of CSPRNG_APP_BASE_URL, the only
deployment-configured host in this CLI's seams) as
<subdomain>.<platform-domain> over HTTPS (http only for a
localhost platform domain), falling back to the tenant
website origin when set and parseable. When neither the
tenant record nor an explicit override yields an origin,
the command fails closed: non-zero exit, no pending row
written, no email sent (never a localhost link).

The --role flag (default b2.org_admin) selects the invite role.
It is validated fail-closed against a b2-admin-only allowlist
containing exactly {b2.org_admin}: any other value, including
c.provider, c.consumer, c.independent, b1.platform_admin, and
any unknown value, is refused with a non-zero exit, no pending
row written, and no email sent.

The token and the recipient's plaintext email never appear on stdout
or stderr; the token travels only inside the email body. In
production the default sender is the env-gated silent noop, so a
prod send delivers nothing until real email transport lands.

Examples:
  admin b1 send-invite --tenant-slug acme --email admin@acme.example
  admin b1 send-invite --tenant-slug acme --email admin@acme.example --role b2.org_admin
  admin b1 send-invite --tenant-slug acme --email admin@acme.example --app-base-url https://app.example`,
		RunE: runSendInvite,
	}
	cmd.Flags().String("tenant-slug", "", "Tenant slug the pending invite addresses (required)")
	cmd.Flags().String("email", "", "Invitee email (required; folded, then sealed to the email_lookup blind index)")
	cmd.Flags().String("role", sendInviteRole, "Invite role; only b2.org_admin is allowed (default b2.org_admin)")
	cmd.Flags().String("app-base-url", "", "Accept-link origin override (empty: derived from the tenant record; CSPRNG_APP_BASE_URL supplies only the platform domain)")
	return cmd
}

func runSendInvite(cmd *cobra.Command, args []string) error {
	slug, _ := cmd.Flags().GetString("tenant-slug")
	email, _ := cmd.Flags().GetString("email")
	role, _ := cmd.Flags().GetString("role")
	baseURL, _ := cmd.Flags().GetString("app-base-url")
	opts := sendInviteOptions{TenantSlug: slug, Email: email, Role: role, AppBaseURL: strings.TrimSpace(baseURL)}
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

// sendQTenantsOrigin reads only the two tenant columns the
// accept-link origin is derived from. The tenant row is
// resolved by slug alone (the operator's --tenant-slug), never
// from a client-supplied tenant id; no other tenant column is
// read.
const sendQTenantsOrigin = `SELECT subdomain, website FROM public.tenants WHERE slug = $1`

// sendQDeletePendingInvite removes one expired pending row by id
// before its replacement is inserted (the email_lookup UNIQUE
// constraint would otherwise reject the fresh row).
const sendQDeletePendingInvite = `DELETE FROM public.pending_admin_invites WHERE id = $1::uuid`

// sendQInsertPendingInvite is the fresh-invite insert, mirroring the
// issuance door's column list (tenant_identity_bun.go
// insertPendingAdminInviteSQL), except the plaintext email column
// ($2) is always written as the empty string: plaintext email is
// never stored by this CLI. The empty value satisfies NOT NULL; the
// accept flow resolves the recipient from encrypted_email (decrypted
// at the send boundary), never from email. email_lookup,
// encrypted_email, and all other columns are carried as-is.
// ON CONFLICT (email_lookup) DO NOTHING keeps the insert idempotent
// under a lookup-to-insert race: a lost race inserts no row and the
// caller re-reads the winner's row.
const sendQInsertPendingInvite = `INSERT INTO public.pending_admin_invites (id, tenant_slug, email, email_lookup, encrypted_email, role, token, expires_at, created_by, created_at) VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, $6, $7, NULL, NOW()) ON CONFLICT (email_lookup) DO NOTHING RETURNING id::text, token, expires_at, encrypted_email`

// sendInviteRole is the only role this tool sends: the B2 org-admin
// seat the pending table addresses. It is also the default for
// --role and the sole entry in the fail-closed allowlist.
const sendInviteRole = string(authz.RoleOrgAdmin)

// sendInviteAllowedRoles is the b2-admin-only allowlist for --role:
// exactly {b2.org_admin}. Deliberately excludes b2.org_member and
// b2.org_viewer (non-admin seats) and every other role.
var sendInviteAllowedRoles = map[string]bool{sendInviteRole: true}

// validatedSendInviteRole returns the effective role for opts:
// empty means the default, any other value must be on the allowlist.
func validatedSendInviteRole(opts sendInviteOptions) (string, error) {
	role := strings.TrimSpace(opts.Role)
	if role == "" {
		return sendInviteRole, nil
	}
	if !sendInviteAllowedRoles[role] {
		return "", fmt.Errorf("send-invite: --role %q is not allowed: only %s is permitted (refusing)", role, sendInviteRole)
	}
	return role, nil
}

// sendInviteTTL is the lifetime of a freshly created invite,
// mirroring the issuance door's pendingInviteTTL (7 days).
const sendInviteTTL = 7 * 24 * time.Hour

// sendInviteAcceptPath is the admin-surface landing for B2-admin
// invites (apps/admin/src/app/accept/invite/page.tsx, TKT-277e).
// It MUST NOT be journey.DefaultInviteAcceptPath: that is the
// TKT-050 provider path (/providers/invite/accept) for journey
// org-member invites (internal/journey/service.go), which is
// untouched by this CLI.
const sendInviteAcceptPath = "/accept/invite"

// sendInviteAcceptURL builds the token-bearing admin accept link:
// <base>/accept/invite?token=<url-escaped token>. The base is the
// resolved origin (resolveSendInviteBaseURL); it is never empty
// on the send path and there is deliberately no localhost
// fallback — journey.DefaultInviteAppBaseURL is not used here.
func sendInviteAcceptURL(baseURL, token string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return base + sendInviteAcceptPath + "?token=" + url.QueryEscape(token)
}

// tenantOriginRow is the slice of public.tenants the origin
// derivation reads: the unique subdomain label and the website.
// Website is nullable (000006), so it is scanned as *string.
type tenantOriginRow struct {
	Subdomain string
	Website   *string
}

// resolveSendInviteBaseURL resolves the accept-link origin with
// the tenant-derived precedence: (1) an explicit override
// (--app-base-url) wins; (2) otherwise the tenant origin is
// derived from the public.tenants row read at send time —
// subdomain joined with the platform domain as
// <subdomain>.<platform-domain> over HTTPS (http only when the
// platform domain is localhost); (3) tenants.website is the
// fallback when set and parseable; (4) fail closed. A subdomain
// that is already dotted (a full host label, e.g.
// acme.csprng.app) is used as the host as-is.
// The platform domain is the host of CSPRNG_APP_BASE_URL — the
// only deployment-configured host in this CLI's seams
// (sendPlatformDomain); no new config surface is invented.
func resolveSendInviteBaseURL(ctx context.Context, db b1DB, slug, override string) (string, error) {
	if v := strings.TrimSpace(override); v != "" {
		if origin, ok := parseSendOrigin(v); ok {
			return origin, nil
		}
		return "", fmt.Errorf("send-invite: --app-base-url %q is not a valid origin (fail-closed)", v)
	}
	var row tenantOriginRow
	err := db.QueryRow(ctx, sendQTenantsOrigin, slug).Scan(&row.Subdomain, &row.Website)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", fmt.Errorf("send-invite: tenant %q not found in public.tenants (fail-closed: no tenant-derived origin and no --app-base-url override)", slug)
	case err != nil:
		return "", fmt.Errorf("send-invite: lookup tenant %q: %w", slug, err)
	}
	if sub := strings.TrimSpace(row.Subdomain); sub != "" {
		if platform := sendPlatformDomain(); platform != "" {
			host := sub
			if !strings.Contains(sub, ".") {
				host = sub + "." + platform
			}
			scheme := "https"
			if isSendLocalhost(platform) {
				scheme = "http"
			}
			return scheme + "://" + host, nil
		}
	}
	if row.Website != nil {
		if origin, ok := parseSendOrigin(strings.TrimSpace(*row.Website)); ok {
			return origin, nil
		}
	}
	return "", fmt.Errorf("send-invite: tenant %q has no usable subdomain base or website and no --app-base-url override given (fail-closed: refusing to send a localhost link)", slug)
}

// parseSendOrigin parses a free-text value (override or
// tenants.website) into a bare origin (scheme://host[:port]),
// dropping any path/query/fragment. A missing scheme is treated
// as https. ok is false when no http/https host is present.
func parseSendOrigin(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", false
	}
	if !strings.Contains(v, "://") {
		v = "https://" + v
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	return u.Scheme + "://" + u.Host, true
}

// isSendLocalhost reports whether a platform-domain host is a
// localhost dev host, where http is permitted; production
// derivation is https-only.
func isSendLocalhost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	return host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		host == "127.0.0.1" || host == "::1" || host == "[::1]"
}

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
	Role       string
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
	if _, err := validatedSendInviteRole(opts); err != nil {
		return err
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
	role, err := validatedSendInviteRole(opts)
	if err != nil {
		return sendInviteResult{}, err
	}

	// Resolve the accept-link origin BEFORE any pending-row
	// lookup, delete, or insert: a fail-closed origin refusal
	// must write zero rows and send nothing.
	baseURL, err := resolveSendInviteBaseURL(ctx, db, slug, opts.AppBaseURL)
	if err != nil {
		return sendInviteResult{}, err
	}

	tag, err := blind.BlindIndexEmailLookup(ctx, email)
	if err != nil {
		return sendInviteResult{}, fmt.Errorf("send-invite: seal email to blind index: %w", err)
	}
	if tag == "" {
		return sendInviteResult{}, fmt.Errorf("send-invite: blind index returned an empty tag (fail-closed)")
	}

	row, found, err := lookupPendingInvite(ctx, db, slug, tag, role)
	if err != nil {
		return sendInviteResult{}, err
	}
	status := sendStatusCreated
	if found {
		if row.Role != role {
			return sendInviteResult{}, fmt.Errorf("send-invite: pending invite role %q is not %s (refusing)", row.Role, role)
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
		fresh, err := createPendingInvite(ctx, db, slug, email, tag, role, cipher, now)
		if err != nil {
			// A lost insert race (ON CONFLICT) means another
			// writer's live row won — reuse it instead of
			// failing, if it is usable.
			if !errors.Is(err, pgx.ErrNoRows) {
				return sendInviteResult{}, err
			}
			winner, found, lerr := lookupPendingInvite(ctx, db, slug, tag, role)
			if lerr != nil {
				return sendInviteResult{}, lerr
			}
			if !found || !now.Before(winner.ExpiresAt) || winner.Role != role {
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

	acceptURL := sendInviteAcceptURL(baseURL, row.Token)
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

func lookupPendingInvite(ctx context.Context, db b1DB, slug, tag, role string) (pendingInviteRow, bool, error) {
	var row pendingInviteRow
	err := db.QueryRow(ctx, sendQPendingInvite, slug, tag, role).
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
func createPendingInvite(ctx context.Context, db b1DB, slug, email, tag, role string, cipher emailCipher, now time.Time) (pendingInviteRow, error) {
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
	row.Slug, row.Role = slug, role
	row.Token, row.ExpiresAt = token, expiresAt
	row.EncryptedEmail = []byte(ciphertext)
	// $2 (plaintext email column) is intentionally empty: plaintext
	// is never stored; encrypted_email carries the recipient.
	err = db.QueryRow(ctx, sendQInsertPendingInvite, slug, "", tag, row.EncryptedEmail, role, token, expiresAt).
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
	// sendPlatformDomain returns the platform domain the tenant
	// subdomain is joined with: the host of CSPRNG_APP_BASE_URL,
	// the only deployment-configured host in this CLI's seams.
	// Empty when the env value is unset/unparseable (subdomain
	// derivation then falls through to tenants.website).
	// Tests override it for hermetic runs.
	sendPlatformDomain = func() string {
		v := strings.TrimSpace(os.Getenv("CSPRNG_APP_BASE_URL"))
		if v == "" {
			return ""
		}
		u, err := url.Parse(v)
		if err != nil {
			return ""
		}
		if u.Host == "" {
			// Schemeless env value (e.g. a bare host).
			if u2, err2 := url.Parse("https://" + v); err2 == nil {
				return u2.Hostname()
			}
			return ""
		}
		return u.Hostname()
	}
)
