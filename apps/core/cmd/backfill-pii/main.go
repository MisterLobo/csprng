// Command backfill_pii — TKT-128 Phase 2 backfill: populate email_lookup
// and user_id columns from existing plaintext data.
//
// Usage:
//
//	go run ./cmd/backfill-pii -database-url postgres://...
//	CSPRNG_BACKFILL_DRYRUN=1 go run ./cmd/backfill-pii ...
//
// The backfill:
//  1. Computes HMAC(email) for every row in public.users that has
//     a non-null email but null email_lookup.
//  2. Updates email_lookup with the HMAC tag (computed via OpenBao
//     Transit — pepper never leaves Transit).
//  3. For public.invitations: same HMAC backfill for email_lookup.
//  4. For public.opaque_records: resolves email-shaped subs to
//     public.users.id via LOWER(email) lookup, populates user_id on
//     operator (tenant-less) rows only — see the TKT-192 demotion
//     fence on backfillOpaqueRecords.
//
// Dry-run mode (CSPRNG_BACKFILL_DRYRUN=1) counts rows that would be
// updated without writing anything.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/csprng/core/internal/openbao"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type backfillStats struct {
	UsersScanned       int64
	UsersUpdated       int64
	InvitationsScanned int64
	InvitationsUpdated int64
	RecordsScanned     int64
	RecordsUpdated     int64
	Errors             int64
}

func main() {
	var databaseURL string
	var dryRun bool
	flag.StringVar(&databaseURL, "database-url", "", "Postgres connection string (required)")
	flag.BoolVar(&dryRun, "dry-run", false, "Count rows without writing")
	flag.Parse()

	if databaseURL == "" {
		databaseURL = os.Getenv("DATABASE_URL")
	}
	if databaseURL == "" {
		log.Fatal("backfill_pii: -database-url or DATABASE_URL required")
	}
	if os.Getenv("CSPRNG_BACKFILL_DRYRUN") == "1" {
		dryRun = true
	}

	ctx := context.Background()

	// Open DB
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		log.Fatalf("backfill_pii: open db: %v", err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		log.Fatalf("backfill_pii: ping db: %v", err)
	}

	// Build BlindIndexService for HMAC computation
	blindIndex, err := openbao.NewBlindIndexService()
	if err != nil {
		log.Fatalf("backfill_pii: BlindIndexService: %v", err)
	}

	stats := backfillStats{}

	// Backfill public.users.email_lookup
	if err := backfillUsers(ctx, db, blindIndex, dryRun, &stats); err != nil {
		log.Printf("backfill_pii: users backfill error: %v", err)
		stats.Errors++
	}

	// Backfill public.invitations.email_lookup
	if err := backfillInvitations(ctx, db, blindIndex, dryRun, &stats); err != nil {
		log.Printf("backfill_pii: invitations backfill error: %v", err)
		stats.Errors++
	}

	// Backfill encrypted_email (TKT-128 L3 AES-GCM) for users + invitations.
	// Independent of email_lookup; idempotent (skip rows where ciphertext exists).
	if err := backfillEncryptedEmail(ctx, db, dryRun, &stats); err != nil {
		log.Printf("backfill_pii: encrypted_email backfill error: %v", err)
		stats.Errors++
	}

	// Backfill public.opaque_records.user_id
	if err := backfillOpaqueRecords(ctx, db, dryRun, &stats); err != nil {
		log.Printf("backfill_pii: opaque_records backfill error: %v", err)
		stats.Errors++
	}

	mode := "LIVE"
	if dryRun {
		mode = "DRY-RUN"
	}
	log.Printf("backfill_pii complete [%s]: users=%d/%d invitations=%d/%d records=%d/%d errors=%d",
		mode,
		stats.UsersUpdated, stats.UsersScanned,
		stats.InvitationsUpdated, stats.InvitationsScanned,
		stats.RecordsUpdated, stats.RecordsScanned,
		stats.Errors,
	)

	if stats.Errors > 0 {
		os.Exit(1)
	}
}

// backfillUsers populates email_lookup for rows where email IS NOT NULL
// AND email_lookup IS NULL.
func backfillUsers(ctx context.Context, db *sql.DB, blindIndex *openbao.BlindIndexService, dryRun bool, stats *backfillStats) error {
	rows, err := db.QueryContext(ctx, `
		SELECT id, email FROM public.users
		WHERE email IS NOT NULL AND email_lookup IS NULL
	`)
	if err != nil {
		return fmt.Errorf("query users: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var id string
		var email string
		if err := rows.Scan(&id, &email); err != nil {
			return fmt.Errorf("scan user: %w", err)
		}
		stats.UsersScanned++

		// Compute HMAC via OpenBao Transit
		hmacTag, err := blindIndex.BlindIndexEmailLookup(ctx, email)
		if err != nil {
			return fmt.Errorf("hmac for user %s: %w", id, err)
		}

		if dryRun {
			stats.UsersUpdated++
			continue
		}

		_, err = db.ExecContext(ctx, `
			UPDATE public.users SET email_lookup = $1 WHERE id = $2
		`, hmacTag, id)
		if err != nil {
			return fmt.Errorf("update user %s: %w", id, err)
		}
		stats.UsersUpdated++
	}
	return rows.Err()
}

// backfillInvitations populates email_lookup for invitation rows.
func backfillInvitations(ctx context.Context, db *sql.DB, blindIndex *openbao.BlindIndexService, dryRun bool, stats *backfillStats) error {
	rows, err := db.QueryContext(ctx, `
		SELECT id, email FROM public.invitations
		WHERE email IS NOT NULL AND email_lookup IS NULL
	`)
	if err != nil {
		return fmt.Errorf("query invitations: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var id string
		var email string
		if err := rows.Scan(&id, &email); err != nil {
			return fmt.Errorf("scan invitation: %w", err)
		}
		stats.InvitationsScanned++

		hmacTag, err := blindIndex.BlindIndexEmailLookup(ctx, email)
		if err != nil {
			return fmt.Errorf("hmac for invitation %s: %w", id, err)
		}

		if dryRun {
			stats.InvitationsUpdated++
			continue
		}

		_, err = db.ExecContext(ctx, `
			UPDATE public.invitations SET email_lookup = $1 WHERE id = $2
		`, hmacTag, id)
		if err != nil {
			return fmt.Errorf("update invitation %s: %w", id, err)
		}
		stats.InvitationsUpdated++
	}
	return rows.Err()
}

// backfillEncryptedEmail populates encrypted_email (TKT-128 L3
// AES-GCM) for users and invitations; idempotent by construction.
func backfillEncryptedEmail(ctx context.Context, db *sql.DB, dryRun bool, stats *backfillStats) error {
	cfg := openbao.TransitClientConfig{
		Addr:       os.Getenv("OPENBAO_ADDR"),
		Token:      os.Getenv("OPENBAO_TOKEN"),
		CACertPath: os.Getenv("OPENBAO_CACERT"),
		Timeout:    10 * time.Second,
	}
	transitClient, err := openbao.NewTransitClient(cfg)
	if err != nil {
		return fmt.Errorf("build transit client for encrypt: %w", err)
	}

	for _, query := range []struct {
		label string
		sql   string
	}{
		{"users", `SELECT id, email FROM public.users WHERE email IS NOT NULL AND encrypted_email IS NULL`},
		{"invitations", `SELECT id, email FROM public.invitations WHERE email IS NOT NULL AND encrypted_email IS NULL`},
	} {
		rows, err := db.QueryContext(ctx, query.sql)
		if err != nil {
			return fmt.Errorf("query %s encrypted_email: %w", query.label, err)
		}
		for rows.Next() {
			var id string
			var email string
			if err := rows.Scan(&id, &email); err != nil {
				rows.Close()
				return fmt.Errorf("scan %s encrypted_email: %w", query.label, err)
			}
			if query.label == "users" {
				stats.UsersScanned++
			} else {
				stats.InvitationsScanned++
			}

			ciphertext, err := transitClient.EncryptEmail([]byte(email))
			if err != nil {
				rows.Close()
				return fmt.Errorf("encrypt %s %s: %w", query.label, id, err)
			}
			if ciphertext == "" {
				rows.Close()
				return fmt.Errorf("encrypt %s %s: empty ciphertext", query.label, id)
			}

			if dryRun {
				if query.label == "users" {
					stats.UsersUpdated++
				} else {
					stats.InvitationsUpdated++
				}
				continue
			}

			_, err = db.ExecContext(ctx, fmt.Sprintf(`UPDATE public.%s SET encrypted_email = $1 WHERE id = $2`, query.label), ciphertext, id)
			if err != nil {
				rows.Close()
				return fmt.Errorf("update %s %s encrypted_email: %w", query.label, id, err)
			}
			if query.label == "users" {
				stats.UsersUpdated++
			} else {
				stats.InvitationsUpdated++
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("rows %s encrypted_email: %w", query.label, err)
		}
	}
	return nil
}

// backfillOpaqueRecords populates user_id for email-shaped subs by
// resolving them to public.users.id via LOWER(email) lookup.
//
// TKT-192 (S3b) DEMOTION FENCE — ruling 1c + the 42→0 census. The
// demotion migration 000027_opaque_records_demotion_erasure erased
// user_id on every tenant-bound row
// (`UPDATE ... SET user_id = NULL WHERE tenant_id IS NOT NULL`) and its
// own post-erasure assertion holds that shape: a tenant-bound row must
// carry a NULL user_id, or the "operator verifiers only" claim is a lie
// (ADR-025:67 — a C-side identity stays reachable by anchor-keyed read).
// The pre-fence `WHERE sub = $2` was TENANT-BLIND: it matched rows by
// sub alone, so a re-run of this CLI re-populated exactly the population
// the migration had just erased, silently invalidating the erasure, the
// census and AC-187's "nothing else in the tree rewrites those values".
//
// The fence is the SAME predicate as the erasure, which is what makes a
// re-run a provable no-op on the erased population: the erased rows are
// by definition `tenant_id IS NOT NULL`, and the guarded statement
// cannot match them. Only the operator (tenant-less) shape — the one
// population the demotion left writable, and the one the census retains
// its user_id on — can be populated here.
//
// Scope change, stated rather than hidden: on a PRE-000027 database this
// statement no longer populates the tenant-bound legacy rows it was
// originally written for. That is the demotion's requirement, not a
// preference, and it is not a new operating mode — the CLI keeps its
// flags, its dry-run contract and its exit codes, and only the write set
// narrows, to the rows 000027 forbids. (The resolution step is itself
// already inert on any post-000014 schema, where public.users.email was
// dropped; the fence is what keeps the write from becoming live again if
// that column is ever restored.)
//
// The predicate is carried in BOTH statements deliberately. In the
// UPDATE it is the load-bearing fence: it holds for any caller and
// closes the SELECT→UPDATE window in which a concurrent writer could
// make the scanned row ineligible. In the SELECT it keeps --dry-run's
// count equal to what a live run would actually write, so the summary
// line cannot advertise a backfill the fence then declines to perform.
func backfillOpaqueRecords(ctx context.Context, db *sql.DB, dryRun bool, stats *backfillStats) error {
	rows, err := db.QueryContext(ctx, `
		SELECT sub FROM public.opaque_records
		WHERE tenant_id IS NULL AND user_id IS NULL AND sub LIKE '%@%'
	`)
	if err != nil {
		return fmt.Errorf("query opaque_records: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var sub string
		if err := rows.Scan(&sub); err != nil {
			return fmt.Errorf("scan opaque_record: %w", err)
		}
		stats.RecordsScanned++

		// Fold email (NormalizeEmail = lowercase + trim)
		email := strings.ToLower(strings.TrimSpace(sub))

		// Resolve to user ID
		var userID sql.NullString
		err := db.QueryRowContext(ctx, `
			SELECT id FROM public.users WHERE LOWER(email) = $1
		`, email).Scan(&userID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				// No matching user — skip (orphan record)
				continue
			}
			return fmt.Errorf("resolve user for sub %s: %w", sub, err)
		}
		if !userID.Valid {
			continue
		}

		if dryRun {
			stats.RecordsUpdated++
			continue
		}

		// The fence above is load-bearing HERE, not only in the SELECT
		// above: without it this statement re-populates the demoted
		// tenant-bound rows. `user_id IS NULL` rides along so the write
		// can only ever land in a NULL slot, never clobber an existing
		// anchor link.
		res, err := db.ExecContext(ctx, `
			UPDATE public.opaque_records SET user_id = $1
			WHERE sub = $2 AND tenant_id IS NULL AND user_id IS NULL
		`, userID.String, sub)
		if err != nil {
			return fmt.Errorf("update opaque_record %s: %w", sub, err)
		}
		// Count what LANDED, not what was attempted. With the fence in
		// place a guarded no-op is a legal outcome (a demoted row reached
		// the resolution step before the write's predicate rejected it),
		// and an unconditional increment would report it as an updated
		// row — the exact "a backfill took effect when it did not" claim
		// the fence exists to prevent.
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("rows affected for opaque_record %s: %w", sub, err)
		}
		stats.RecordsUpdated += affected
	}
	return rows.Err()
}
