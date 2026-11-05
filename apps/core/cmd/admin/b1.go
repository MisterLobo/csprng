package main

// admin b1 grant — operator CLI for granting B1 platform-admin status.
//
// Never exposed over HTTP/gRPC and never product-callable: this is a
// DB-direct operator tool (same trust as the migrate CLI). The single-root
// policy is enforced here in code — granted_by NULL is accepted only when
// public.b1_admins holds zero rows — so the first-admin bootstrap can never
// be repeated by accident.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/openbao"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/spf13/cobra"
)

// ---------------------------------------------------------------------------
// Cobra wiring (mirrors the key/tenant/db groups in admin.go)
// ---------------------------------------------------------------------------

func newB1Cmd() *cobra.Command {
	b1Cmd := &cobra.Command{
		Use:   "b1",
		Short: "B1 platform administration",
		Long:  "Operator commands for B1 platform admins.",
	}
	grantCmd := &cobra.Command{
		Use:   "grant",
		Short: "Grant B1 platform admin to a user",
		Long: `Grant B1 platform admin to a user (operator-only, DB-direct).

Seals the --email through the TKT-127 blind index (folded, then
HMAC tag) and the TKT-128 L3 ciphertext, then upserts public.users
on the email_lookup UNIQUE index (re-running with the same email
returns the existing row — idempotent, never duplicates) and
inserts or revives the public.b1_admins row:

  created        no b1_admins row existed — a fresh grant was inserted
  already-active an active (non-revoked) row already exists — no-op success
  revived        a revoked row existed — revoked_at was cleared and the new
                 granter recorded

Single-root policy: --granted-by may be omitted (granted_by NULL, the root
bootstrap) ONLY when public.b1_admins holds zero rows. Once any row exists
— active or revoked — --granted-by is required, must reference an active
(non-revoked) admin, and must differ from the grantee (no self-grant). A
second root grant is impossible via this tool.

Revocation is out of scope for this tool: revoking a B1 admin remains a
direct SQL UPDATE of revoked_at by design (follow-up slice).

Examples:
  admin b1 grant --email root@example.com
  admin b1 grant --email alice@example.com --granted-by <root-user-id>`,
		Run: runAdminB1Grant,
	}
	grantCmd.Flags().String("email", "", "User email (folded, then sealed to the users email_lookup blind index)")
	grantCmd.Flags().String("user-id", "", "User id for the users insert when the email is new (UUID; rejected if the email already belongs to a different id)")
	grantCmd.Flags().String("granted-by", "", "Granter user id (UUID of an active b1 admin; omit only for the root bootstrap on an empty table)")
	b1Cmd.AddCommand(grantCmd)
	b1Cmd.AddCommand(newMintBootstrapCmd())
	b1Cmd.AddCommand(newResendInviteCmd())
	return b1Cmd
}

func runAdminB1Grant(cmd *cobra.Command, args []string) {
	email, _ := cmd.Flags().GetString("email")
	userID, _ := cmd.Flags().GetString("user-id")
	grantedBy, _ := cmd.Flags().GetString("granted-by")

	// Slice 0 anchor reconciliation (TKT-141): public.users holds no
	// plaintext email (000014 dropped it), so the grant seals the
	// email to its blind-index tag + L3 ciphertext before touching
	// the DB. An operator tool fails LOUD here (exit before dial),
	// never soft-warns like the server's dual-write posture — a
	// half-sealed grant must not exist.
	blind, err := openbao.NewBlindIndexService()
	if err != nil {
		fmt.Fprintf(os.Stderr, "b1 grant: blind-index service unavailable: %v\n", err)
		os.Exit(1)
	}
	enc, err := newB1EmailEncryptor()
	if err != nil {
		fmt.Fprintf(os.Stderr, "b1 grant: email encryptor unavailable: %v\n", err)
		os.Exit(1)
	}

	ctx := context.Background()
	url := config.GetEnv("DATABASE_URL", "postgres://csprng:csprng@postgresql.csprng.svc:5432/csprng")

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect to database: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close(ctx)

	res, err := grantB1Admin(ctx, conn, b1GrantOptions{
		Email:     email,
		UserID:    userID,
		GrantedBy: grantedBy,
	}, blind, enc)
	if err != nil {
		fmt.Fprintf(os.Stderr, "b1 grant failed: %v\n", err)
		os.Exit(1)
	}

	granter := res.GrantedBy
	if granter == "" {
		granter = "NULL (root bootstrap)"
	}
	fmt.Printf("b1 admin granted: user_id=%s granted_by=%s status=%s\n", res.UserID, granter, res.Status)
}

// ---------------------------------------------------------------------------
// Grant logic (testable against the b1DB seam; *pgx.Conn satisfies it)
// ---------------------------------------------------------------------------

// b1DB is the minimal query surface grantB1Admin needs. *pgx.Conn satisfies
// it directly, so the handler passes the live connection while tests pass a
// hermetic in-memory fake — no live infra required in tests.
type b1DB interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Query shapes, shared between grantB1Admin and the test fake so the fake
// dispatches on exact constants rather than brittle string matching.
//
// Slice 0 anchor reconciliation (TKT-141): the stale `SELECT
// id::text, email ... WHERE email = $1` read a column 000014
// dropped, and the insert wrote `email` + `display_name` columns
// that no longer exist. Both now go through the sealed anchor
// (email_lookup tag + encrypted_email ciphertext).
const (
	b1QUserByLookup = `SELECT id::text FROM public.users WHERE email_lookup = $1`
	b1QUserInsert   = `INSERT INTO public.users (id, email_lookup, encrypted_email) VALUES (COALESCE($1::uuid, gen_random_uuid()), $2, $3) RETURNING id::text`
	b1QAdminCount   = `SELECT COUNT(*) FROM public.b1_admins`
	b1QAdminByUser  = `SELECT granted_by::text, revoked_at FROM public.b1_admins WHERE user_id = $1::uuid`
	b1QGranterLive  = `SELECT 1 FROM public.b1_admins WHERE user_id = $1::uuid AND revoked_at IS NULL`
	b1QAdminInsert  = `INSERT INTO public.b1_admins (user_id, granted_at, granted_by) VALUES ($1::uuid, NOW(), $2::uuid)`
	b1QAdminRevive  = `UPDATE public.b1_admins SET revoked_at = NULL, revoked_by = NULL, granted_by = $2::uuid, granted_at = NOW() WHERE user_id = $1::uuid`
)

// Grant statuses printed by the CLI.
const (
	b1StatusCreated       = "created"
	b1StatusAlreadyActive = "already-active"
	b1StatusRevived       = "revived"
)

// b1GrantOptions carries the --email/--user-id/--granted-by flag
// values into grantB1Admin. Slice 0 (TKT-141) dropped
// --display-name: profile names live tenant-side, never on the
// shared anchor.
type b1GrantOptions struct {
	Email     string
	UserID    string
	GrantedBy string
}

// b1GrantResult is what the CLI prints: the granted user id, the granter
// (empty = NULL root bootstrap), and the row outcome.
type b1GrantResult struct {
	UserID    string
	GrantedBy string
	Status    string
}

// b1TransitEncryptor adapts the OpenBao Transit client to the
// authz.EmailEncryptor seam (server/enrollment_wiring.go's impl is
// unexported there, so the operator CLI carries its own thin
// adapter over the same client).
type b1TransitEncryptor struct {
	client *openbao.TransitClient
}

// EncryptEmail seals the folded email to L3 AES-GCM ciphertext via
// the pii-email Transit key.
func (e *b1TransitEncryptor) EncryptEmail(_ context.Context, email string) (string, error) {
	if e == nil || e.client == nil {
		return "", fmt.Errorf("b1 grant: email encryptor has no Transit client")
	}
	return e.client.EncryptEmail([]byte(email))
}

// DecryptEmail opens L3 ciphertext back to plaintext via the same
// pii-email Transit key (the SMTP-boundary direction, TKT-128). It
// satisfies the resend-invite emailDecryptor seam; callers must pass
// ciphertext only and never log or cache the plaintext.
func (e *b1TransitEncryptor) DecryptEmail(_ context.Context, ciphertext string) (string, error) {
	if e == nil || e.client == nil {
		return "", fmt.Errorf("resend-invite: email decryptor has no Transit client")
	}
	pt, err := e.client.DecryptEmail(ciphertext)
	if err != nil {
		return "", fmt.Errorf("resend-invite: decrypt email: %w", err)
	}
	return string(pt), nil
}

// newB1EmailEncryptor builds the production L3 email encryptor from
// the standard OpenBao env (same posture as the server wiring).
// Unlike the server's soft-warn fallback, construction failure is a
// hard error: the grant cannot seal its users row without it, and
// an operator tool must refuse rather than write a tagless row.
func newB1EmailEncryptor() (authz.EmailEncryptor, error) {
	cfg := openbao.TransitClientConfig{
		Addr:       strings.TrimSpace(config.GetEnv("OPENBAO_ADDR", "")),
		Token:      strings.TrimSpace(config.GetEnv("OPENBAO_TOKEN", "")),
		CACertPath: strings.TrimSpace(config.GetEnv("OPENBAO_CACERT", "")),
		Timeout:    10 * time.Second,
	}
	client, err := openbao.NewTransitClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("build Transit client: %w", err)
	}
	return &b1TransitEncryptor{client: client}, nil
}

// grantB1Admin seals the --email to its anchor form (folded, then
// blind-index tag + L3 ciphertext), upserts the users row on the
// email_lookup UNIQUE index, and creates (or revives) the
// b1_admins grant, enforcing the single-root policy. It never
// prints and never touches credentials — there are none on this
// path. A nil blind/enc fails closed before any query: post-000014
// the users row cannot be keyed or written without its seal.
func grantB1Admin(ctx context.Context, db b1DB, opts b1GrantOptions, blind authz.BlindIndexer, enc authz.EmailEncryptor) (b1GrantResult, error) {
	email := authz.NormalizeEmail(opts.Email)
	if email == "" {
		return b1GrantResult{}, fmt.Errorf("b1 grant: --email is required")
	}
	if !strings.Contains(email, "@") {
		return b1GrantResult{}, fmt.Errorf("b1 grant: invalid --email %q: must contain \"@\"", opts.Email)
	}

	userID := strings.TrimSpace(opts.UserID)
	if userID != "" {
		uid, err := uuid.Parse(userID)
		if err != nil {
			return b1GrantResult{}, fmt.Errorf("b1 grant: invalid --user-id %q: %v", userID, err)
		}
		userID = uid.String()
	}
	grantedBy := strings.TrimSpace(opts.GrantedBy)
	if grantedBy != "" {
		gid, err := uuid.Parse(grantedBy)
		if err != nil {
			return b1GrantResult{}, fmt.Errorf("b1 grant: invalid --granted-by %q: %v", grantedBy, err)
		}
		grantedBy = gid.String()
	}

	// 1. Seal the email, then resolve the user: an existing sealed
	// row wins; --user-id is only the id for the insert when the
	// email is new. A clash between the existing row id and the
	// passed id errors loudly — never silently merges.
	//
	// Fold-then-seal (not raw): the production read path folds
	// before tagging, so the grant converges on the same row
	// enrollment wrote. Pre-000014 rows keyed by raw-case email
	// are plaintext history, not lookup keys.
	if blind == nil || enc == nil {
		return b1GrantResult{}, fmt.Errorf("b1 grant: blind-index sealer unavailable (refusing tagless users write)")
	}
	tag, err := blind.BlindIndexEmailLookup(ctx, email)
	if err != nil {
		return b1GrantResult{}, fmt.Errorf("b1 grant: seal email to blind index: %w", err)
	}
	if tag == "" {
		return b1GrantResult{}, fmt.Errorf("b1 grant: blind index returned an empty tag (fail-closed)")
	}
	var resolvedID string
	err = db.QueryRow(ctx, b1QUserByLookup, tag).Scan(&resolvedID)
	switch {
	case err == nil:
		if userID != "" && !strings.EqualFold(resolvedID, userID) {
			return b1GrantResult{}, fmt.Errorf(
				"b1 grant: email %q already belongs to user %s, which differs from --user-id %s: refusing to merge",
				email, resolvedID, userID,
			)
		}
	case errors.Is(err, pgx.ErrNoRows):
		ciphertext, err := enc.EncryptEmail(ctx, email)
		if err != nil {
			return b1GrantResult{}, fmt.Errorf("b1 grant: seal email to ciphertext: %w", err)
		}
		if ciphertext == "" {
			return b1GrantResult{}, fmt.Errorf("b1 grant: encryptor returned empty ciphertext (fail-closed)")
		}
		var idArg any
		if userID != "" {
			idArg = userID
		}
		if err := db.QueryRow(ctx, b1QUserInsert, idArg, tag, ciphertext).Scan(&resolvedID); err != nil {
			return b1GrantResult{}, fmt.Errorf("b1 grant: insert user %q: %w", email, err)
		}
	default:
		return b1GrantResult{}, fmt.Errorf("b1 grant: lookup user %q: %w", email, err)
	}

	// 2. Root guard: NULL granter accepted only on an empty table. The
	// count covers revoked rows too — a table that holds only revoked
	// rows is NOT empty, so a second root is still refused.
	var adminCount int64
	if err := db.QueryRow(ctx, b1QAdminCount).Scan(&adminCount); err != nil {
		return b1GrantResult{}, fmt.Errorf("b1 grant: count b1_admins: %w", err)
	}
	if grantedBy == "" {
		if adminCount > 0 {
			return b1GrantResult{}, fmt.Errorf(
				"b1 grant: refusing second root grant: b1_admins already holds %d row(s); pass --granted-by with an active admin",
				adminCount,
			)
		}
	} else {
		if strings.EqualFold(grantedBy, resolvedID) {
			return b1GrantResult{}, fmt.Errorf("b1 grant: self-grant refused: --granted-by must differ from the grantee")
		}
		var one int
		if err := db.QueryRow(ctx, b1QGranterLive, grantedBy).Scan(&one); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return b1GrantResult{}, fmt.Errorf("b1 grant: --granted-by %s is not an active b1 admin (unknown or revoked)", grantedBy)
			}
			return b1GrantResult{}, fmt.Errorf("b1 grant: check granter %s: %w", grantedBy, err)
		}
	}

	// 3. Grant: insert, no-op, or revive.
	var rowGrantedBy, rowRevokedAt any
	err = db.QueryRow(ctx, b1QAdminByUser, resolvedID).Scan(&rowGrantedBy, &rowRevokedAt)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		var granterArg any
		if grantedBy != "" {
			granterArg = grantedBy
		}
		if _, err := db.Exec(ctx, b1QAdminInsert, resolvedID, granterArg); err != nil {
			return b1GrantResult{}, fmt.Errorf("b1 grant: insert b1_admins for user %s: %w", resolvedID, err)
		}
		return b1GrantResult{UserID: resolvedID, GrantedBy: grantedBy, Status: b1StatusCreated}, nil
	case err != nil:
		return b1GrantResult{}, fmt.Errorf("b1 grant: lookup b1_admins for user %s: %w", resolvedID, err)
	}
	if rowRevokedAt == nil {
		return b1GrantResult{UserID: resolvedID, GrantedBy: grantedBy, Status: b1StatusAlreadyActive}, nil
	}
	var granterArg any
	if grantedBy != "" {
		granterArg = grantedBy
	}
	if _, err := db.Exec(ctx, b1QAdminRevive, resolvedID, granterArg); err != nil {
		return b1GrantResult{}, fmt.Errorf("b1 grant: revive b1_admins for user %s: %w", resolvedID, err)
	}
	return b1GrantResult{UserID: resolvedID, GrantedBy: grantedBy, Status: b1StatusRevived}, nil
}
