// Command backfill_pii — TKT-128 Phase 2 backfill: populate email_lookup
// and user_id columns from existing plaintext data.
//
// Usage:
//   go run ./cmd/backfill-pii -database-url postgres://...
//   CSPRNG_BACKFILL_DRYRUN=1 go run ./cmd/backfill-pii ...
//
// The backfill:
//   1. Computes HMAC(email) for every row in public.users that has
//      a non-null email but null email_lookup.
//   2. Updates email_lookup with the HMAC tag (computed via OpenBao
//      Transit — pepper never leaves Transit).
//   3. For public.invitations: same HMAC backfill for email_lookup.
//   4. For public.opaque_records: resolves email-shaped subs to
//      public.users.id via LOWER(email) lookup, populates user_id.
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

// backfillOpaqueRecords populates user_id for email-shaped subs by
// resolving them to public.users.id via LOWER(email) lookup.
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

func backfillOpaqueRecords(ctx context.Context, db *sql.DB, dryRun bool, stats *backfillStats) error {
	rows, err := db.QueryContext(ctx, `
		SELECT sub FROM public.opaque_records
		WHERE user_id IS NULL AND sub LIKE '%@%'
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

		_, err = db.ExecContext(ctx, `
			UPDATE public.opaque_records SET user_id = $1 WHERE sub = $2
		`, userID.String, sub)
		if err != nil {
			return fmt.Errorf("update opaque_record %s: %w", sub, err)
		}
		stats.RecordsUpdated++
	}
	return rows.Err()
}
