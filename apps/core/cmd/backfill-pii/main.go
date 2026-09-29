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
// RLS (TKT-196): the two opaque_records statements run under the B1
// scope — the one protected table whose policy carries a B1 arm — and
// the two invitations legs run as a PER-TENANT LOOP over
// public.tenants, each statement issued inside the tenant it claims.
// The users leg needs no scope: public.users carries no policy. See
// backfillInvitations for why the invitations loop preserves the write
// set exactly while adding enforcement.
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

	"github.com/google/uuid"

	"github.com/csprng/core/internal/openbao"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// ---------------------------------------------------------------------
// RLS scoping (TKT-196)
// ---------------------------------------------------------------------
//
// # WHY THIS FILE CARRIES ITS OWN SCOPE HELPER
//
// internal/db owns the RLS contract for BUN handles: SetRLSInTx takes a
// bun.Tx (rls.go:79) and RunInTxWithRLS takes a *bun.DB (rls.go:111).
// This CLI is neither — it is a database/sql one-shot, so there is no
// existing contract to call. The statement below is therefore a
// deliberate, statement-for-statement mirror of SetRLSInTx's emitted
// text rather than an independent invention, and the two GUC NAMES are
// load-bearing in a way that makes any drift a loud failure rather than
// a filter: the policies call current_setting WITHOUT missing_ok
// (000011_rls_enforcement.up.sql:62,:95,:134), so an unset or
// misnamed GUC is a 42704 abort.
//
// `true` is the transaction-local flag, so the scope cannot outlive the
// transaction on a pooled connection. That is the whole reason this is
// a transaction and not a bare SET: database/sql hands out arbitrary
// pooled connections, so a session-level set_config would leak one
// tenant's scope into whichever unrelated statement drew that
// connection next.
//
// Measured on the dev venue as csprng_rls_test (the venue's own
// non-superuser, non-BYPASSRLS role), 2026-09-28:
//   - unscoped, every one of these statements aborts with
//     42704 "unrecognized configuration parameter app.current_tenant",
//     INCLUDING the candidate SELECT below whose result set is empty —
//     the policy qualifier is evaluated per physical row during the
//     scan, so an empty candidate set does not save it, and
//     backfillOpaqueRecords returned an error (main() counts it and
//     exits 1);
//   - under this B1 scope the same statement runs and returns 0 rows.
//   - the same B1 scope on public.invitations counts 0 of 170 rows: that
//     table's policy has no B1 arm, so B1 is a VACUOUS scope there and
//     the invitations legs use a per-tenant scope instead. Two scopes,
//     one per policy — the same rule internal/db/rls.go and the seeder
//     apply, restated here because this CLI carries its own helper.
const rlsScopeSQL = `SELECT set_config('app.current_tenant', $1, true), set_config('app.is_b1_admin', $2, true)`

// withRLSScope runs fn inside a transaction whose FIRST statement is
// rlsScopeSQL, then commits (or rolls back on error).
//
// tenantID is emitted unconditionally: uuid.Nil formats as
// 00000000-0000-0000-0000-000000000000, a valid UUID matching no real
// tenant, so a policy arm that reaches the ::UUID cast evaluates cleanly
// instead of failing to parse. Same reasoning as SetRLSInTx
// (rls.go:80-86).
func withRLSScope(ctx context.Context, db *sql.DB, tenantID uuid.UUID, isB1Admin bool, fn func(context.Context, *sql.Tx) error) error {
	if db == nil {
		return fmt.Errorf("withRLSScope: no *sql.DB")
	}
	if fn == nil {
		return fmt.Errorf("withRLSScope: nil fn")
	}
	b1 := "false"
	if isB1Admin {
		b1 = "true"
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin scoped tx: %w", err)
	}
	// The scope must be the transaction's FIRST statement: a query that
	// ran before it would be evaluated by the policy with the GUC unset.
	if _, err := tx.ExecContext(ctx, rlsScopeSQL, tenantID.String(), b1); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("set RLS session variables: %w", err)
	}
	if err := fn(ctx, tx); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			return fmt.Errorf("%w; rollback: %v", err, rbErr)
		}
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit scoped tx: %w", err)
	}
	return nil
}

// b1Scope is the shared-regime scope: platform-level visibility.
//
// public.opaque_records is the ONE protected table whose policy carries
// a B1 arm — `current_setting('app.is_b1_admin', true) = 'true' OR
// tenant_id IS NULL OR tenant_id = current_setting('app.current_tenant')::UUID`
// (000011_rls_enforcement.up.sql:131-135) — so B1 here is a real scope
// and not a vacuous one: measured, it sees 53 of 53 rows on the dev
// venue. It is the same posture migration
// 000027_opaque_records_demotion_erasure.up.sql:55-56 sets for its own
// census, and it is STRICTLY NARROWER than what this CLI had before
// (a superuser connection saw everything, unconditionally), so scoping
// here cannot widen what the backfill can reach.
func b1Scope() (uuid.UUID, bool) { return uuid.Nil, true }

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
//
// TKT-196 — RE-EXPRESSED AS A PER-TENANT LOOP. The accepted refusal that
// used to stand here was CORRECT and was NOT terminal; the sanctioned
// resolution, available today with no policy change and no new privilege,
// is to walk the tenants one at a time under that tenant's scope.
//
// WHY THE REFUSAL WAS CORRECT. These statements genuinely need
// all-tenant reach: the backfill is an operator one-shot over every
// invitation in the database (170 rows across 117 tenants on the dev
// venue, measured as `csprng_rls_test` on 2026-09-28 — a venue artifact
// that will drift again, recorded as a measurement and a role rather
// than as a bare number, because a bare count in this comment is a number
// that goes stale without anything having changed). But
// public.invitations' policy is `tenant_id =
// current_setting('app.current_tenant')::UUID`
// (000011_rls_enforcement.up.sql:94-95) and, unlike
// public.opaque_records' policy, it has NO B1 arm: it never reads
// app.is_b1_admin. Measured on the same venue and date, a B1-scoped
// count of this table is 0 against 170 rows, i.e. B1 scope here is
// VACUOUS, and a tenant scope sees exactly one tenant's. And the
// unscoped statement is not a safe fallback either: it aborts 42704
// "unrecognized configuration parameter app.current_tenant" EVEN THOUGH
// its result set is empty, because the policy qualifier is evaluated
// per physical row during the scan. So there was no scope that both ran
// the statement and preserved what it is for, and scoping it into the
// table's one tenant would have printed "invitations=0/0" — a SUCCESS
// line having backfilled nothing.
//
// WHY THE LOOP IS NOT A NARROWING. The union over tenants of
// {invitations where tenant_id = T} is the WHOLE table: tenant_id is
// NOT NULL and every value names a real tenant (the FK
// 000003_rbac_membership.up.sql adds), so the per-tenant counts partition
// the write set rather than shrink it. Nothing is filtered out; what
// changes is that each statement is now issued INSIDE the tenant it
// claims, which on an enforced venue is the difference between running
// and a hard 42704. Enforcement is ADDED, not traded away, and the
// capability did not shrink either: the tool could always read and write
// every invitation row, and it still can — the capability lives in the
// code, and the credential gets stronger (non-superuser) for it.
//
// The enumeration comes from public.tenants at RUN TIME, not from a
// hard-coded list: public.tenants carries no policy
// (db.ProtectedTables() lists only memberships, invitations and
// opaque_records) and is measured readable unscoped, so a stale list
// cannot silently skip a tenant. An empty tenants table is not a
// silent-zero risk here, for the reason above: with the FK in place, zero
// tenants means zero invitation rows, so the empty write set is PROVED
// rather than assumed.
//
// This is not a capability escalation and it is not a workaround for a
// missing policy. If ops later needs a REPEATABLE all-tenant backfill,
// that is a whole-table-visible ops role with its own grants decision and
// its own blast radius (TKT-129's to own), deliberately not inherited
// from a role-swap ticket — a per-tenant loop is the right shape for a
// bounded one-shot, and this comment exists so nobody "upgrades" it by
// re-granting a bypass.
func backfillInvitations(ctx context.Context, db *sql.DB, blindIndex *openbao.BlindIndexService, dryRun bool, stats *backfillStats) error {
	tenants, err := listBackfillTenants(ctx, db)
	if err != nil {
		return err
	}
	for _, tenantID := range tenants {
		candidates, err := scopedInvitationCandidates(ctx, db, tenantID, invitationEmailLookupLeg)
		if err != nil {
			return err
		}
		for _, c := range candidates {
			stats.InvitationsScanned++

			// Outside every transaction: a Transit round-trip must never
			// hold a scoped transaction open.
			hmacTag, err := blindIndex.BlindIndexEmailLookup(ctx, c.email)
			if err != nil {
				return fmt.Errorf("hmac for invitation %s: %w", c.id, err)
			}

			if dryRun {
				stats.InvitationsUpdated++
				continue
			}

			affected, err := scopedInvitationWrite(ctx, db, tenantID, invitationEmailLookupLeg, hmacTag, c.id)
			if err != nil {
				return fmt.Errorf("update invitation %s: %w", c.id, err)
			}
			// Count what LANDED, on the same terms as
			// backfillOpaqueRecords: a write the scope refused (0 rows) is
			// not an updated row, and reporting it as one is the "a
			// backfill took effect when it did not" claim this ticket
			// exists to prevent. --dry-run counts the candidates, so the
			// two agree unless a write was genuinely refused — which is
			// exactly the case an operator needs to see.
			stats.InvitationsUpdated += affected
		}
	}
	return nil
}

// listBackfillTenants is the enumeration source for the invitations legs.
//
// public.tenants is NOT RLS-protected — it is deliberately absent from
// db.ProtectedTables() because it carries no tenant_id of its own and is
// the platform directory — so this read needs no scope and cannot 42704.
// It is deliberately UNSCOPED for the same reason: scoping it would buy
// nothing and would make the denominator of the loop depend on a tenant
// context that the tool does not otherwise have.
func listBackfillTenants(ctx context.Context, db *sql.DB) ([]uuid.UUID, error) {
	rows, err := db.QueryContext(ctx, `SELECT id FROM public.tenants ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("query tenants: %w", err)
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan tenant id: %w", err)
		}
		if id == uuid.Nil {
			// A nil tenant would scope the loop to a tenant that matches
			// no real row: the candidate SELECT would return 0 and the
			// summary would under-count. Refused rather than inherited.
			return nil, fmt.Errorf("tenants enumeration returned the zero UUID: refusing to scope the invitations backfill to a tenant that cannot exist")
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows tenants: %w", err)
	}
	return out, nil
}

// invitationLeg is one of the two invitations columns this CLI backfills.
// Both the candidate SELECT and the write are literal SQL carried here,
// never interpolated, so a leg cannot be re-targeted by a caller-supplied
// name — the label is for messages only.
type invitationLeg struct {
	label      string
	candidates string
	write      string
}

var (
	// invitationEmailLookupLeg is TKT-128 step 3: the HMAC blind index.
	invitationEmailLookupLeg = invitationLeg{
		label:      "invitations.email_lookup",
		candidates: `SELECT id, email FROM public.invitations WHERE tenant_id = $1 AND email IS NOT NULL AND email_lookup IS NULL`,
		write:      `UPDATE public.invitations SET email_lookup = $1 WHERE id = $2 AND tenant_id = $3`,
	}
	// invitationEncryptedEmailLeg is TKT-128 L3: the AES-GCM envelope.
	invitationEncryptedEmailLeg = invitationLeg{
		label:      "invitations.encrypted_email",
		candidates: `SELECT id, email FROM public.invitations WHERE tenant_id = $1 AND email IS NOT NULL AND encrypted_email IS NULL`,
		write:      `UPDATE public.invitations SET encrypted_email = $1 WHERE id = $2 AND tenant_id = $3`,
	}
)

// invitationCandidate is one row the per-tenant loop must backfill.
type invitationCandidate struct {
	id    string
	email string
}

// scopedInvitationCandidates buffers this tenant's candidate rows inside
// ONE scoped transaction.
//
// `tenant_id = $1` is redundant with the policy and that is the point:
// the predicate states the boundary the scope already enforces, so the
// candidate set is right even if the statement is ever issued on a
// connection whose policy is not evaluated (a bypassed venue), and the
// write below keys on the same value. The row's tenant_id therefore
// EQUALS the scope, which is what makes the per-tenant write set the
// whole table rather than a subset of it.
//
// Buffering is load-bearing, the same reason it is in
// backfillOpaqueRecords: a streamed result set would pin one connection
// for the whole scan, and a nested statement on that connection cannot be
// trusted while its rows are open. Here it additionally keeps the Transit
// round-trips outside every transaction.
func scopedInvitationCandidates(ctx context.Context, db *sql.DB, tenantID uuid.UUID, leg invitationLeg) ([]invitationCandidate, error) {
	var out []invitationCandidate
	err := withRLSScope(ctx, db, tenantID, false, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, leg.candidates, tenantID)
		if err != nil {
			return fmt.Errorf("query %s candidates: %w", leg.label, err)
		}
		defer rows.Close()
		for rows.Next() {
			var c invitationCandidate
			if err := rows.Scan(&c.id, &c.email); err != nil {
				return fmt.Errorf("scan %s candidate: %w", leg.label, err)
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// scopedInvitationWrite issues one invitation write in its OWN scoped
// transaction — the candidate SELECT's transaction is already closed.
//
// The scope is THIS tenant's, and the statement carries `tenant_id = $3`
// for the same boundary reason as the candidate SELECT. A cross-tenant
// id cannot be written even if the id list were ever wrong: the policy
// filters the row out of the UPDATE's scan and the predicate would refuse
// it as well, so the write reports 0 rows rather than landing.
func scopedInvitationWrite(ctx context.Context, db *sql.DB, tenantID uuid.UUID, leg invitationLeg, value, id string) (int64, error) {
	var res sql.Result
	err := withRLSScope(ctx, db, tenantID, false, func(ctx context.Context, tx *sql.Tx) error {
		r, err := tx.ExecContext(ctx, leg.write, value, id, tenantID)
		if err != nil {
			return err
		}
		res = r
		return nil
	})
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// backfillEncryptedEmail populates encrypted_email (TKT-128 L3
// AES-GCM) for users and invitations; idempotent by construction.
//
// TKT-196 — the two legs now have DIFFERENT scopes, and the difference
// is the point:
//
//   - the `users` leg needs no scope (public.users is not an
//     RLS-protected table, see internal/db.ProtectedTables) and in fact
//     cannot run against a post-000014 schema at all: 000014 §3 drops
//     public.users.email, which the statement below names, so this leg
//     42703s on any current-schema database. Its statement text is
//     UNCHANGED by the per-tenant work below.
//   - the `invitations` leg carries the SAME accepted refusal
//     backfillInvitations carried, for the same measured reason: it needs
//     all-tenant reach on a table whose policy has no B1 arm. It is now
//     re-expressed as the per-tenant loop, on the same buffer-then-write
//     shape, so both legs report into the same
//     InvitationsScanned/InvitationsUpdated counters and the summary
//     line stays honest.
//
// The Transit client is built once and shared by both legs, as before:
// the round-trips happen outside every transaction in both shapes.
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

	// ---- users: unscoped, statement text unchanged ----
	rows, err := db.QueryContext(ctx, `SELECT id, email FROM public.users WHERE email IS NOT NULL AND encrypted_email IS NULL`)
	if err != nil {
		return fmt.Errorf("query users encrypted_email: %w", err)
	}
	for rows.Next() {
		var id string
		var email string
		if err := rows.Scan(&id, &email); err != nil {
			rows.Close()
			return fmt.Errorf("scan users encrypted_email: %w", err)
		}
		stats.UsersScanned++

		ciphertext, err := transitClient.EncryptEmail([]byte(email))
		if err != nil {
			rows.Close()
			return fmt.Errorf("encrypt users %s: %w", id, err)
		}
		if ciphertext == "" {
			rows.Close()
			return fmt.Errorf("encrypt users %s: empty ciphertext", id)
		}

		if dryRun {
			stats.UsersUpdated++
			continue
		}

		if _, err := db.ExecContext(ctx, `UPDATE public.users SET encrypted_email = $1 WHERE id = $2`, ciphertext, id); err != nil {
			rows.Close()
			return fmt.Errorf("update users %s encrypted_email: %w", id, err)
		}
		stats.UsersUpdated++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("rows users encrypted_email: %w", err)
	}

	// ---- invitations: per-tenant, under each tenant's own scope ----
	tenants, err := listBackfillTenants(ctx, db)
	if err != nil {
		return err
	}
	for _, tenantID := range tenants {
		candidates, err := scopedInvitationCandidates(ctx, db, tenantID, invitationEncryptedEmailLeg)
		if err != nil {
			return err
		}
		for _, c := range candidates {
			stats.InvitationsScanned++

			// No transaction is open here: the candidate transaction is
			// closed and the write below opens its own.
			ciphertext, err := transitClient.EncryptEmail([]byte(c.email))
			if err != nil {
				return fmt.Errorf("encrypt invitations %s: %w", c.id, err)
			}
			if ciphertext == "" {
				return fmt.Errorf("encrypt invitations %s: empty ciphertext", c.id)
			}

			if dryRun {
				stats.InvitationsUpdated++
				continue
			}

			affected, err := scopedInvitationWrite(ctx, db, tenantID, invitationEncryptedEmailLeg, ciphertext, c.id)
			if err != nil {
				return fmt.Errorf("update invitations %s encrypted_email: %w", c.id, err)
			}
			stats.InvitationsUpdated += affected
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
//
// TKT-196 — RLS SCOPE. Both statements run inside a transaction whose
// first statement is rlsScopeSQL under the B1 scope, which is what
// makes this leg RUNNABLE on an enforced venue rather than a 42704
// (measured: the unscoped candidate SELECT aborts even with an empty
// result set, so the fence's protection currently costs the whole
// function its exit code). The scope does not weaken the fence: it is
// STRICTLY NARROWER than the superuser connection this ran on before,
// the fence predicate is byte-identical and still the only thing
// narrowing the write set, and the candidates are now BUFFERED inside
// the scoped transaction rather than streamed from it, so nothing holds
// a transaction open across a Transit round-trip per row.
func backfillOpaqueRecords(ctx context.Context, db *sql.DB, dryRun bool, stats *backfillStats) error {
	tenantID, isB1Admin := b1Scope()

	// The candidate SELECT, scoped and buffered. Buffering is what lets
	// each write get its own correctly-scoped transaction: a streamed
	// result set would pin one connection for the whole scan, and a
	// nested statement on that same connection cannot be trusted while
	// its rows are open.
	var subs []string
	if err := withRLSScope(ctx, db, tenantID, isB1Admin, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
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
			subs = append(subs, sub)
		}
		return rows.Err()
	}); err != nil {
		return err
	}

	for _, sub := range subs {
		stats.RecordsScanned++

		// Fold email (NormalizeEmail = lowercase + trim)
		email := strings.ToLower(strings.TrimSpace(sub))

		// Resolve to user ID. public.users is NOT an RLS-protected table
		// (internal/db.ProtectedTables() lists only memberships,
		// invitations and opaque_records), so this lookup is deliberately
		// left on the unscoped handle: it must resolve a subject to a
		// platform-global user row from a platform-global operator sub,
		// and scoping it would buy nothing.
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
		//
		// TKT-196: the write carries the same B1 scope as the SELECT, so
		// the row the SELECT admitted is the row the UPDATE can reach.
		// The statement text is UNCHANGED — the TKT-192 fence is pinned
		// byte-for-byte in main_test.go and must stay so.
		res, err := scopedUpdateOpaqueRecordUserID(ctx, db, tenantID, isB1Admin, userID.String, sub)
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
	return nil
}

// scopedUpdateOpaqueRecordUserID is the fenced user_id write, issued
// inside its own scoped transaction (the candidate SELECT's transaction
// is already closed — see backfillOpaqueRecords).
//
// The SQL below is the TKT-192 R1 fence, CHARACTER FOR CHARACTER as it
// was before TKT-196: `AND tenant_id IS NULL` is the fence, and
// main_test.go pins this text against a constant written in the test, so
// a weakening here fails the pin instead of travelling with this diff.
func scopedUpdateOpaqueRecordUserID(ctx context.Context, db *sql.DB, tenantID uuid.UUID, isB1Admin bool, userID, sub string) (sql.Result, error) {
	var res sql.Result
	err := withRLSScope(ctx, db, tenantID, isB1Admin, func(ctx context.Context, tx *sql.Tx) error {
		r, err := tx.ExecContext(ctx, `
			UPDATE public.opaque_records SET user_id = $1
			WHERE sub = $2 AND tenant_id IS NULL AND user_id IS NULL
		`, userID, sub)
		if err != nil {
			return err
		}
		res = r
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}
