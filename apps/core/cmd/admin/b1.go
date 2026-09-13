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

	"github.com/csprng/core/internal/config"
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

Upserts public.users on the email UNIQUE index (re-running with the same
email returns the existing row — idempotent, never duplicates) and inserts
or revives the public.b1_admins row:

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
	grantCmd.Flags().String("email", "", "User email (upsert key on the users email UNIQUE index)")
	grantCmd.Flags().String("user-id", "", "User id for the users insert when the email is new (UUID; rejected if the email already belongs to a different id)")
	grantCmd.Flags().String("granted-by", "", "Granter user id (UUID of an active b1 admin; omit only for the root bootstrap on an empty table)")
	grantCmd.Flags().String("display-name", "", "Display name for the users insert when the email is new (ignored when the user already exists)")
	b1Cmd.AddCommand(grantCmd)
	return b1Cmd
}

func runAdminB1Grant(cmd *cobra.Command, args []string) {
	email, _ := cmd.Flags().GetString("email")
	userID, _ := cmd.Flags().GetString("user-id")
	grantedBy, _ := cmd.Flags().GetString("granted-by")
	displayName, _ := cmd.Flags().GetString("display-name")

	ctx := context.Background()
	url := config.GetEnv("DATABASE_URL", "postgres://csprng:csprng@postgresql.csprng.svc:5432/csprng")

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect to database: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close(ctx)

	res, err := grantB1Admin(ctx, conn, b1GrantOptions{
		Email:       email,
		UserID:      userID,
		GrantedBy:   grantedBy,
		DisplayName: displayName,
	})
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
const (
	b1QUserByEmail = `SELECT id::text, email FROM public.users WHERE email = $1`
	b1QUserInsert  = `INSERT INTO public.users (id, email, display_name) VALUES (COALESCE($1::uuid, gen_random_uuid()), $2, $3) RETURNING id::text`
	b1QAdminCount  = `SELECT COUNT(*) FROM public.b1_admins`
	b1QAdminByUser = `SELECT granted_by::text, revoked_at FROM public.b1_admins WHERE user_id = $1::uuid`
	b1QGranterLive = `SELECT 1 FROM public.b1_admins WHERE user_id = $1::uuid AND revoked_at IS NULL`
	b1QAdminInsert = `INSERT INTO public.b1_admins (user_id, granted_at, granted_by) VALUES ($1::uuid, NOW(), $2::uuid)`
	b1QAdminRevive = `UPDATE public.b1_admins SET revoked_at = NULL, revoked_by = NULL, granted_by = $2::uuid, granted_at = NOW() WHERE user_id = $1::uuid`
)

// Grant statuses printed by the CLI.
const (
	b1StatusCreated       = "created"
	b1StatusAlreadyActive = "already-active"
	b1StatusRevived       = "revived"
)

// b1GrantOptions carries the --email/--user-id/--granted-by/--display-name
// flag values into grantB1Admin.
type b1GrantOptions struct {
	Email       string
	UserID      string
	GrantedBy   string
	DisplayName string
}

// b1GrantResult is what the CLI prints: the granted user id, the granter
// (empty = NULL root bootstrap), and the row outcome.
type b1GrantResult struct {
	UserID    string
	GrantedBy string
	Status    string
}

// grantB1Admin upserts the users row on email and creates (or revives) the
// b1_admins grant, enforcing the single-root policy. It never prints and
// never touches credentials — there are none on this path.
func grantB1Admin(ctx context.Context, db b1DB, opts b1GrantOptions) (b1GrantResult, error) {
	email := strings.TrimSpace(opts.Email)
	if email == "" {
		return b1GrantResult{}, fmt.Errorf("b1 grant: --email is required")
	}
	if !strings.Contains(email, "@") {
		return b1GrantResult{}, fmt.Errorf("b1 grant: invalid --email %q: must contain \"@\"", email)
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

	// 1. Resolve the user: existing email wins; --user-id is only the id
	// for the insert when the email is new. A clash between the existing
	// row id and the passed id errors loudly — never silently merges.
	var resolvedID string
	var existingEmail string
	err := db.QueryRow(ctx, b1QUserByEmail, email).Scan(&resolvedID, &existingEmail)
	switch {
	case err == nil:
		if userID != "" && !strings.EqualFold(resolvedID, userID) {
			return b1GrantResult{}, fmt.Errorf(
				"b1 grant: email %q already belongs to user %s, which differs from --user-id %s: refusing to merge",
				email, resolvedID, userID,
			)
		}
	case errors.Is(err, pgx.ErrNoRows):
		var idArg any
		if userID != "" {
			idArg = userID
		}
		var nameArg any
		if strings.TrimSpace(opts.DisplayName) != "" {
			nameArg = strings.TrimSpace(opts.DisplayName)
		}
		if err := db.QueryRow(ctx, b1QUserInsert, idArg, email, nameArg).Scan(&resolvedID); err != nil {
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
